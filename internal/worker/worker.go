package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	defaultConcurrency     = 2
	defaultPollInterval    = 1 * time.Second
	defaultBaseBackoff     = 5 * time.Second
	defaultMaxBackoff      = 5 * time.Minute
	defaultStaleJobTimeout = 10 * time.Minute
	defaultMaxAttempts     = 3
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

// Options tunes worker concurrency, polling cadence, retry backoff, and clock injection.
type Options struct {
	Concurrency     int
	PollInterval    time.Duration
	BaseBackoff     time.Duration
	MaxBackoff      time.Duration
	StaleJobTimeout time.Duration
	Now             func() time.Time
	Logger          *slog.Logger
}

// Runner is a lightweight in-process background job worker backed by SQLite jobs.
type Runner struct {
	store           JobStore
	concurrency     int
	pollInterval    time.Duration
	baseBackoff     time.Duration
	maxBackoff      time.Duration
	staleJobTimeout time.Duration
	now             func() time.Time
	logger          *slog.Logger

	mu       sync.RWMutex
	handlers map[string]HandlerFunc
	wakeCh   chan struct{}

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
		store:           store,
		concurrency:     concurrency,
		pollInterval:    pollInterval,
		baseBackoff:     baseBackoff,
		maxBackoff:      maxBackoff,
		staleJobTimeout: staleTimeout,
		now:             nowFn,
		logger:          logger,
		handlers:        make(map[string]HandlerFunc),
		wakeCh:          make(chan struct{}, 1),
	}
}

// Register binds a handler for a specific job kind (e.g. domain.JobKindFetchThumbnail).
func (r *Runner) Register(kind string, handler HandlerFunc) {
	r.mu.Lock()
	r.handlers[kind] = handler
	r.mu.Unlock()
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

// Notify signals an idle worker goroutine to poll immediately instead of waiting for PollInterval.
func (r *Runner) Notify() {
	select {
	case r.wakeCh <- struct{}{}:
	default:
	}
}

// Start recovers interrupted running jobs and launches background worker goroutines.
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
