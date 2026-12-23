package worker_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/worker"
)

var _ worker.JobStore = (*store.Store)(nil)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestWorkerExponentialBackoffRetryAndPermanentFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st := openTestStore(t)

	var clockMu sync.Mutex
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	r := worker.New(st, worker.Options{
		BaseBackoff: 5 * time.Second,
		MaxBackoff:  30 * time.Second,
		Now:         getNow,
	})

	var calls int
	r.Register("flaky", func(_ context.Context, _ domain.Job) (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("temporary upstream 503")
		}
		return `{"ok":true}`, nil
	})
	r.Register("perm_fail", func(_ context.Context, _ domain.Job) (string, error) {
		return "", worker.Permanent(errors.New("404 not found"))
	})
	r.Register("panic_job", func(_ context.Context, _ domain.Job) (string, error) {
		panic("boom")
	})

	// 1. Flaky job retries with 5s, then 10s exponential backoff, then succeeds on attempt 3.
	job, err := r.Enqueue(ctx, "flaky", map[string]string{"k": "v"}, 3)
	if err != nil {
		t.Fatalf("Enqueue flaky: %v", err)
	}

	processed, err := r.ProcessOne(ctx)
	if err != nil || !processed {
		t.Fatalf("attempt 1 ProcessOne: processed=%v err=%v", processed, err)
	}
	j1, err := st.GetJobByID(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJobByID after attempt 1: %v", err)
	}
	if j1.Status != domain.JobStatusQueued || j1.Attempts != 1 || !j1.RunAfter.Equal(getNow().Add(5*time.Second)) {
		t.Fatalf("unexpected state after attempt 1: %+v", j1)
	}

	// Before backoff elapses, job must not be claimed.
	advance(4 * time.Second)
	if processed, err := r.ProcessOne(ctx); err != nil || processed {
		t.Fatalf("job should not run before run_after: processed=%v err=%v", processed, err)
	}

	// After 5s total, attempt 2 runs and schedules +10s backoff (2 * BaseBackoff).
	advance(1 * time.Second)
	if processed, err := r.ProcessOne(ctx); err != nil || !processed {
		t.Fatalf("attempt 2 ProcessOne: processed=%v err=%v", processed, err)
	}
	j2, _ := st.GetJobByID(ctx, job.ID)
	if j2.Status != domain.JobStatusQueued || j2.Attempts != 2 || !j2.RunAfter.Equal(getNow().Add(10*time.Second)) {
		t.Fatalf("unexpected state after attempt 2: %+v", j2)
	}

	// After 10s, attempt 3 succeeds!
	advance(10 * time.Second)
	if processed, err := r.ProcessOne(ctx); err != nil || !processed {
		t.Fatalf("attempt 3 ProcessOne: processed=%v err=%v", processed, err)
	}
	j3, _ := st.GetJobByID(ctx, job.ID)
	if j3.Status != domain.JobStatusDone || j3.Attempts != 3 || j3.ResultJSON != `{"ok":true}` || j3.LastError != "" {
		t.Fatalf("unexpected state after attempt 3: %+v", j3)
	}

	// 2. Permanent failure fails immediately on attempt 1 without requeueing.
	permJob, err := r.Enqueue(ctx, "perm_fail", nil, 3)
	if err != nil {
		t.Fatalf("Enqueue perm_fail: %v", err)
	}
	if processed, err := r.ProcessOne(ctx); err != nil || !processed {
		t.Fatalf("perm_fail ProcessOne: processed=%v err=%v", processed, err)
	}
	pj, _ := st.GetJobByID(ctx, permJob.ID)
	if pj.Status != domain.JobStatusFailed || pj.Attempts != 1 {
		t.Fatalf("expected immediate permanent failure, got %+v", pj)
	}

	// 3. Panic inside handler is recovered cleanly without crashing the process.
	panicJob, err := r.Enqueue(ctx, "panic_job", nil, 1)
	if err != nil {
		t.Fatalf("Enqueue panic_job: %v", err)
	}
	if processed, err := r.ProcessOne(ctx); err != nil || !processed {
		t.Fatalf("panic_job ProcessOne: processed=%v err=%v", processed, err)
	}
	pk, _ := st.GetJobByID(ctx, panicJob.ID)
	if pk.Status != domain.JobStatusFailed || pk.LastError == "" {
		t.Fatalf("expected failed panic job with error message, got %+v", pk)
	}
}

func TestWorkerAsyncProcessingDedupCrashRecoveryAndGracefulStop(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st := openTestStore(t)

	// Seed a stale "running" job as if a previous server instance crashed mid-flight.
	staleTime := time.Now().UTC().Add(-30 * time.Minute)
	staleJob := domain.Job{
		ID:          domain.NewID("job"),
		Kind:        "recovered",
		PayloadJSON: `{"item":"stale"}`,
		ResultJSON:  "{}",
		Status:      domain.JobStatusRunning,
		Attempts:    1,
		MaxAttempts: 3,
		RunAfter:    staleTime,
		CreatedAt:   staleTime,
		UpdatedAt:   staleTime,
	}
	if err := st.EnqueueJob(ctx, staleJob); err != nil {
		t.Fatalf("seed stale running job: %v", err)
	}

	r := worker.New(st, worker.Options{
		Concurrency:     2,
		PollInterval:    50 * time.Millisecond,
		StaleJobTimeout: 5 * time.Minute,
	})

	recoveredDone := make(chan struct{})
	r.Register("recovered", func(_ context.Context, _ domain.Job) (string, error) {
		close(recoveredDone)
		return `{"recovered":true}`, nil
	})

	inFlightStarted := make(chan struct{})
	releaseInFlight := make(chan struct{})
	var slowCalls atomic.Int32
	r.Register("slow", func(_ context.Context, _ domain.Job) (string, error) {
		if slowCalls.Add(1) == 1 {
			close(inFlightStarted)
			<-releaseInFlight
		}
		return `{"finished":true}`, nil
	})

	// Test EnqueueUnique deduplication before starting.
	id1, created1, err := r.EnqueueUnique(ctx, "slow", map[string]string{"id": "same"}, 3)
	if err != nil || !created1 {
		t.Fatalf("first EnqueueUnique: id=%s created=%v err=%v", id1, created1, err)
	}
	id2, created2, err := r.EnqueueUnique(ctx, "slow", map[string]string{"id": "same"}, 3)
	if err != nil || created2 || id2 != id1 {
		t.Fatalf("second EnqueueUnique should dedupe: id2=%s created2=%v err=%v (want %s)", id2, created2, err, id1)
	}

	if err := r.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Wait for stale job recovery + execution.
	select {
	case <-recoveredDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for recovered stale job")
	}

	// Wait for slow job to be actively in-flight, then trigger graceful Stop.
	select {
	case <-inFlightStarted:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for slow job to start")
	}

	stopDone := make(chan error, 1)
	go func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		stopDone <- r.Stop(shutCtx)
	}()

	// Let the in-flight handler finish cleanly during graceful shutdown.
	time.Sleep(50 * time.Millisecond)
	close(releaseInFlight)

	if err := <-stopDone; err != nil {
		t.Fatalf("graceful Stop returned error: %v", err)
	}

	slowAfter, err := st.GetJobByID(ctx, id1)
	if err != nil || slowAfter.Status != domain.JobStatusDone {
		t.Fatalf("expected in-flight slow job to complete during Stop, got %+v err=%v", slowAfter, err)
	}
	recAfter, err := st.GetJobByID(ctx, staleJob.ID)
	if err != nil || recAfter.Status != domain.JobStatusDone {
		t.Fatalf("expected recovered job done, got %+v err=%v", recAfter, err)
	}
}

func TestWorkerDynamicCronSchedulingAndReload(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openTestStore(t)

	var (
		mu      sync.Mutex
		now     = time.Date(2026, 12, 23, 3, 55, 0, 0, time.UTC)
		enabled = true
		expr    = "0 4 * * *"
		firedAt []time.Time
	)
	getNow := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	r := worker.New(st, worker.Options{
		CronLocation: time.UTC,
		Now:          getNow,
	})
	r.RegisterCron("webdav_backup", func(_ context.Context) (bool, string, error) {
		mu.Lock()
		defer mu.Unlock()
		return enabled, expr, nil
	}, func(_ context.Context, scheduledAt time.Time) error {
		mu.Lock()
		firedAt = append(firedAt, scheduledAt)
		mu.Unlock()
		return nil
	})

	// Initial tick at 03:55 sets nextRun=04:00 without firing.
	if n, _ := r.TickSchedules(ctx); n != 0 {
		t.Fatalf("expected 0 fired at 03:55, got %d", n)
	}
	// Still 03:59 -> no fire.
	advance(4 * time.Minute)
	if n, _ := r.TickSchedules(ctx); n != 0 {
		t.Fatalf("expected 0 fired at 03:59, got %d", n)
	}
	// Reach 04:00 -> fires once.
	advance(1 * time.Minute)
	if n, _ := r.TickSchedules(ctx); n != 1 {
		t.Fatalf("expected 1 fired at 04:00, got %d", n)
	}
	// Re-tick at 04:00:30 -> must not double fire.
	advance(30 * time.Second)
	if n, _ := r.TickSchedules(ctx); n != 0 {
		t.Fatalf("expected 0 fired at 04:00:30, got %d", n)
	}

	// Dynamically change cron to 04:15 at 04:01 -> recomputes nextRun to 04:15 and fires when reached.
	advance(30 * time.Second) // 04:01
	mu.Lock()
	expr = "15 4 * * *"
	mu.Unlock()
	r.ReloadSchedules()
	if n, _ := r.TickSchedules(ctx); n != 0 {
		t.Fatalf("expected 0 fired immediately after changing cron to 04:15, got %d", n)
	}
	advance(14 * time.Minute) // 04:15
	if n, _ := r.TickSchedules(ctx); n != 1 {
		t.Fatalf("expected 1 fired at 04:15 after dynamic reload, got %d", n)
	}

	// Disable schedule -> must not fire even after advancing 24h.
	mu.Lock()
	enabled = false
	mu.Unlock()
	advance(24 * time.Hour)
	if n, _ := r.TickSchedules(ctx); n != 0 {
		t.Fatalf("expected 0 fired when disabled, got %d", n)
	}

	if len(firedAt) != 2 ||
		!firedAt[0].Equal(time.Date(2026, 12, 23, 4, 0, 0, 0, time.UTC)) ||
		!firedAt[1].Equal(time.Date(2026, 12, 23, 4, 15, 0, 0, time.UTC)) {
		t.Fatalf("unexpected fired timestamps: %v", firedAt)
	}
}
