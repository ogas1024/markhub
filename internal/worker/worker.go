package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	defaultConcurrency       = 2
	defaultPollInterval      = 1 * time.Second
	defaultBaseBackoff       = 5 * time.Second
	defaultMaxBackoff        = 5 * time.Minute
	defaultStaleJobTimeout   = 10 * time.Minute
	defaultMaxAttempts       = 3
	defaultCronCheckInterval = 30 * time.Second
)

// JobStore is the persistence seam required by the in-process worker runner.
type JobStore interface {
	EnqueueJob(ctx context.Context, job domain.Job) error
	EnqueueJobIfNotPending(ctx context.Context, job domain.Job) (string, bool, error)
	GetJobByID(ctx context.Context, id string) (domain.Job, error)
	ClaimNextJob(ctx context.Context, now time.Time) (domain.Job, bool, error)
	CompleteJob(ctx context.Context, id, resultJSON string, now time.Time) error
	UpdateJobResult(ctx context.Context, id, resultJSON string, now time.Time) error
	FailJob(ctx context.Context, id, errMsg string, retryAt *time.Time, now time.Time) error
	RecoverStaleRunningJobs(ctx context.Context, staleBefore, now time.Time) (int64, error)
}

// HandlerFunc processes a single claimed job and returns an optional JSON result string.
type HandlerFunc func(ctx context.Context, job domain.Job) (resultJSON string, err error)

// CronScheduleProvider dynamically supplies whether a cron job is enabled and its 5-field expression.
type CronScheduleProvider func(ctx context.Context) (enabled bool, expr string, err error)

// CronTriggerFunc runs when a registered cron schedule reaches its scheduled time.
type CronTriggerFunc func(ctx context.Context, scheduledAt time.Time) error

type cronRegistration struct {
	name     string
	provider CronScheduleProvider
	trigger  CronTriggerFunc
	enabled  bool
	lastExpr string
	nextRun  time.Time
	hasNext  bool
}

// Permanent wraps err to instruct the worker not to retry the job.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", domain.ErrPermanent, err)
}

// IsPermanent reports whether err represents a non-retryable job failure.
func IsPermanent(err error) bool {
	return errors.Is(err, domain.ErrPermanent)
}

// Options tunes worker concurrency, polling cadence, retry backoff, cron timezone, and clock injection.
type Options struct {
	Concurrency       int
	PollInterval      time.Duration
	CronCheckInterval time.Duration
	CronLocation      *time.Location
	BaseBackoff       time.Duration
	MaxBackoff        time.Duration
	StaleJobTimeout   time.Duration
	Now               func() time.Time
	Logger            *slog.Logger
}

// Runner is a lightweight in-process background job worker and dynamic cron scheduler backed by SQLite jobs.
type Runner struct {
	store             JobStore
	concurrency       int
	pollInterval      time.Duration
	cronCheckInterval time.Duration
	cronLoc           *time.Location
	baseBackoff       time.Duration
	maxBackoff        time.Duration
	staleJobTimeout   time.Duration
	now               func() time.Time
	logger            *slog.Logger

	mu             sync.RWMutex
	handlers       map[string]HandlerFunc
	wakeCh         chan struct{}
	scheduleWakeCh chan struct{}

	cronMu sync.Mutex
	crons  []*cronRegistration

	runMu       sync.Mutex
	started     bool
	cancelClaim context.CancelFunc
	cancelExec  context.CancelFunc
	wg          sync.WaitGroup
}

// New creates a Runner over store with sensible production defaults.
func New(store JobStore, opts Options) *Runner {
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	cronInterval := opts.CronCheckInterval
	if cronInterval <= 0 {
		cronInterval = defaultCronCheckInterval
	}
	cronLoc := opts.CronLocation
	if cronLoc == nil {
		cronLoc = time.Local
	}
	baseBackoff := opts.BaseBackoff
	if baseBackoff <= 0 {
		baseBackoff = defaultBaseBackoff
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = defaultMaxBackoff
	}
	if maxBackoff < baseBackoff {
		maxBackoff = baseBackoff
	}
	staleTimeout := opts.StaleJobTimeout
	if staleTimeout <= 0 {
		staleTimeout = defaultStaleJobTimeout
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	return &Runner{
		store:             store,
		concurrency:       concurrency,
		pollInterval:      pollInterval,
		cronCheckInterval: cronInterval,
		cronLoc:           cronLoc,
		baseBackoff:       baseBackoff,
		maxBackoff:        maxBackoff,
		staleJobTimeout:   staleTimeout,
		now:               nowFn,
		logger:            logger,
		handlers:          make(map[string]HandlerFunc),
		wakeCh:            make(chan struct{}, 1),
		scheduleWakeCh:    make(chan struct{}, 1),
	}
}

// Register binds a handler for a specific job kind (e.g. domain.JobKindFetchThumbnail).
func (r *Runner) Register(kind string, handler HandlerFunc) {
	r.mu.Lock()
	r.handlers[kind] = handler
	r.mu.Unlock()
}

// RegisterCron registers a dynamically configured recurring cron job.
// Calling ReloadSchedules wakes the scheduler immediately when settings change.
func (r *Runner) RegisterCron(name string, provider CronScheduleProvider, trigger CronTriggerFunc) {
	if provider == nil || trigger == nil {
		return
	}
	r.cronMu.Lock()
	r.crons = append(r.crons, &cronRegistration{
		name:     name,
		provider: provider,
		trigger:  trigger,
	})
	r.cronMu.Unlock()
	r.ReloadSchedules()
}

// ReloadSchedules wakes the cron scheduler loop to re-evaluate dynamic schedules immediately.
func (r *Runner) ReloadSchedules() {
	select {
	case r.scheduleWakeCh <- struct{}{}:
	default:
	}
}

// Enqueue persists a new job and wakes up an idle worker immediately.
func (r *Runner) Enqueue(ctx context.Context, kind string, payload any, maxAttempts int64) (domain.Job, error) {
	payloadJSON, err := marshalPayload(payload)
	if err != nil {
		return domain.Job{}, err
	}
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	now := r.now()
	job := domain.Job{
		ID:          domain.NewID("job"),
		Kind:        kind,
		PayloadJSON: payloadJSON,
		ResultJSON:  "{}",
		Status:      domain.JobStatusQueued,
		Attempts:    0,
		MaxAttempts: maxAttempts,
		RunAfter:    now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := r.store.EnqueueJob(ctx, job); err != nil {
		return domain.Job{}, err
	}
	r.Notify()
	return job, nil
}

// EnqueueUnique persists a job only if no queued/running job with the same kind and payload exists.
func (r *Runner) EnqueueUnique(ctx context.Context, kind string, payload any, maxAttempts int64) (string, bool, error) {
	payloadJSON, err := marshalPayload(payload)
	if err != nil {
		return "", false, err
	}
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	now := r.now()
	job := domain.Job{
		ID:          domain.NewID("job"),
		Kind:        kind,
		PayloadJSON: payloadJSON,
		ResultJSON:  "{}",
		Status:      domain.JobStatusQueued,
		Attempts:    0,
		MaxAttempts: maxAttempts,
		RunAfter:    now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	id, created, err := r.store.EnqueueJobIfNotPending(ctx, job)
	if err != nil {
		return "", false, err
	}
	if created {
		r.Notify()
	}
	return id, created, nil
}

// EnqueueThumbnail satisfies core.JobEnqueuer by deduplicating pending cover fetch jobs per payload.
func (r *Runner) EnqueueThumbnail(ctx context.Context, payload domain.FetchThumbnailPayload) (string, error) {
	id, _, err := r.EnqueueUnique(ctx, domain.JobKindFetchThumbnail, payload, defaultMaxAttempts)
	return id, err
}

// EnqueueTitle satisfies core.JobEnqueuer by deduplicating pending title backfill jobs per payload.
func (r *Runner) EnqueueTitle(ctx context.Context, payload domain.FetchTitlePayload) (string, error) {
	id, _, err := r.EnqueueUnique(ctx, domain.JobKindFetchTitle, payload, defaultMaxAttempts)
	return id, err
}

// Notify signals an idle worker goroutine to poll immediately instead of waiting for PollInterval.
func (r *Runner) Notify() {
	select {
	case r.wakeCh <- struct{}{}:
	default:
	}
}

// Start recovers interrupted running jobs and launches background worker and cron scheduler goroutines.
// Call Stop to perform a graceful shutdown waiting for in-flight jobs to complete.
func (r *Runner) Start(ctx context.Context) error {
	r.runMu.Lock()
	defer r.runMu.Unlock()
	if r.started {
		return nil
	}

	now := r.now()
	recovered, err := r.store.RecoverStaleRunningJobs(ctx, now.Add(-r.staleJobTimeout), now)
	if err != nil {
		return fmt.Errorf("recover stale jobs: %w", err)
	}
	if recovered > 0 {
		r.logger.Info("recovered stale running jobs", "count", recovered)
	}

	claimCtx, cancelClaim := context.WithCancel(ctx)
	execCtx, cancelExec := context.WithCancel(context.Background())

	r.started = true
	r.cancelClaim = cancelClaim
	r.cancelExec = cancelExec

	for i := range r.concurrency {
		r.wg.Add(1)
		go r.loop(claimCtx, execCtx, i)
	}
	r.wg.Add(1)
	go r.cronLoop(claimCtx, execCtx)
	return nil
}

// Stop stops claiming new jobs and waits for in-flight jobs to finish until shutdownCtx expires.
func (r *Runner) Stop(shutdownCtx context.Context) error {
	r.runMu.Lock()
	if !r.started {
		r.runMu.Unlock()
		return nil
	}
	cancelClaim := r.cancelClaim
	cancelExec := r.cancelExec
	r.started = false
	r.cancelClaim = nil
	r.cancelExec = nil
	r.runMu.Unlock()

	// Stop claiming new jobs immediately while allowing running handlers to finish gracefully.
	cancelClaim()

	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		cancelExec()
		return nil
	case <-shutdownCtx.Done():
		cancelExec()
		<-done
		return shutdownCtx.Err()
	}
}

// ProcessOne claims and executes at most one due job synchronously.
// Returns processed=true if a job was claimed and processed.
func (r *Runner) ProcessOne(ctx context.Context) (bool, error) {
	job, ok, err := r.store.ClaimNextJob(ctx, r.now())
	if err != nil || !ok {
		return false, err
	}
	r.executeJob(ctx, job)
	return true, nil
}

// TickSchedules evaluates all registered dynamic cron schedules once against r.now()
// and triggers any due schedules. Returns how many schedules fired and the delay until
// the next check. Useful for deterministic unit/integration testing without sleeping.
func (r *Runner) TickSchedules(ctx context.Context) (int, time.Duration) {
	r.cronMu.Lock()
	defer r.cronMu.Unlock()

	now := r.now().In(r.cronLoc)
	fired := 0
	nextWait := r.cronCheckInterval

	for _, entry := range r.crons {
		if ctx.Err() != nil {
			break
		}
		enabled, rawExpr, err := entry.provider(ctx)
		if err != nil {
			r.logger.Error("cron schedule provider failed", "schedule", entry.name, "err", err)
			continue
		}
		expr := strings.TrimSpace(rawExpr)
		if !enabled || expr == "" {
			entry.enabled = false
			entry.lastExpr = ""
			entry.hasNext = false
			entry.nextRun = time.Time{}
			continue
		}

		sched, err := domain.ParseCron(expr)
		if err != nil {
			r.logger.Error("invalid cron schedule expression", "schedule", entry.name, "expr", expr, "err", err)
			entry.enabled = false
			entry.hasNext = false
			continue
		}

		if !entry.enabled || entry.lastExpr != expr || !entry.hasNext {
			next, ok := sched.Next(now)
			entry.enabled = true
			entry.lastExpr = expr
			entry.nextRun = next
			entry.hasNext = ok
		}

		if entry.hasNext && !now.Before(entry.nextRun) {
			scheduledAt := entry.nextRun
			next, ok := sched.Next(now)
			entry.nextRun = next
			entry.hasNext = ok

			if err := entry.trigger(ctx, scheduledAt); err != nil {
				r.logger.Error("cron trigger failed", "schedule", entry.name, "scheduled_at", scheduledAt, "err", err)
			} else {
				fired++
				r.logger.Info("cron schedule triggered", "schedule", entry.name, "scheduled_at", scheduledAt)
			}
		}

		if entry.hasNext {
			delta := entry.nextRun.Sub(now)
			if delta < 0 {
				delta = 0
			}
			if delta < nextWait {
				nextWait = delta
			}
		}
	}

	if nextWait < 100*time.Millisecond {
		nextWait = 100 * time.Millisecond
	}
	return fired, nextWait
}

func (r *Runner) cronLoop(claimCtx, execCtx context.Context) {
	defer r.wg.Done()

	for {
		if claimCtx.Err() != nil {
			return
		}
		_, wait := r.TickSchedules(execCtx)
		timer := time.NewTimer(wait)
		select {
		case <-claimCtx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-r.scheduleWakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
	}
}

func (r *Runner) loop(claimCtx, execCtx context.Context, workerIdx int) {
	defer r.wg.Done()

	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	for {
		if claimCtx.Err() != nil {
			return
		}
		job, ok, err := r.store.ClaimNextJob(claimCtx, r.now())
		if err != nil {
			if claimCtx.Err() != nil {
				return
			}
			r.logger.Error("worker claim job failed", "worker", workerIdx, "err", err)
		} else if ok {
			r.executeJob(execCtx, job)
			continue
		}

		select {
		case <-claimCtx.Done():
			return
		case <-r.wakeCh:
		case <-ticker.C:
		}
	}
}

func (r *Runner) executeJob(ctx context.Context, job domain.Job) {
	r.mu.RLock()
	handler, exists := r.handlers[job.Kind]
	r.mu.RUnlock()

	if !exists {
		errMsg := fmt.Sprintf("no worker handler registered for job kind %q", job.Kind)
		r.logger.Error("job handler missing", "job_id", job.ID, "kind", job.Kind)
		if err := r.store.FailJob(context.WithoutCancel(ctx), job.ID, errMsg, nil, r.now()); err != nil {
			r.logger.Error("failed marking unhandled job", "job_id", job.ID, "err", err)
		}
		return
	}

	resultJSON, runErr := safeInvoke(ctx, handler, job)
	persistCtx := context.WithoutCancel(ctx)
	now := r.now()

	if runErr == nil {
		if err := r.store.CompleteJob(persistCtx, job.ID, resultJSON, now); err != nil {
			r.logger.Error("complete job failed", "job_id", job.ID, "kind", job.Kind, "err", err)
		}
		return
	}

	var retryAt *time.Time
	if !IsPermanent(runErr) && job.Attempts < job.MaxAttempts {
		delay := r.backoffForAttempt(job.Attempts)
		next := now.Add(delay)
		retryAt = &next
		r.logger.Warn("job attempt failed; scheduling retry",
			"job_id", job.ID, "kind", job.Kind,
			"attempt", job.Attempts, "max_attempts", job.MaxAttempts,
			"retry_in", delay.String(), "err", runErr)
	} else {
		r.logger.Error("job failed permanently",
			"job_id", job.ID, "kind", job.Kind,
			"attempt", job.Attempts, "max_attempts", job.MaxAttempts,
			"err", runErr)
	}

	if err := r.store.FailJob(persistCtx, job.ID, runErr.Error(), retryAt, now); err != nil {
		r.logger.Error("persist job failure failed", "job_id", job.ID, "kind", job.Kind, "err", err)
	}
}

func (r *Runner) backoffForAttempt(attempt int64) time.Duration {
	if attempt <= 1 {
		return r.baseBackoff
	}
	delay := r.baseBackoff
	for i := int64(1); i < attempt; i++ {
		if delay >= r.maxBackoff/2 {
			return r.maxBackoff
		}
		delay *= 2
	}
	if delay > r.maxBackoff {
		return r.maxBackoff
	}
	return delay
}

func safeInvoke(ctx context.Context, handler HandlerFunc, job domain.Job) (res string, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("worker panic: %v", rec)
		}
	}()
	return handler(ctx, job)
}

func marshalPayload(payload any) (string, error) {
	if payload == nil {
		return "{}", nil
	}
	if s, ok := payload.(string); ok {
		if s == "" {
			return "{}", nil
		}
		return s, nil
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal job payload: %w", err)
	}
	return string(b), nil
}
