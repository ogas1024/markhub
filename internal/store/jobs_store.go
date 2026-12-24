package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

// EnqueueJob persists a new queued job in SQLite.
func (s *Store) EnqueueJob(ctx context.Context, job domain.Job) error {
	if job.PayloadJSON == "" {
		job.PayloadJSON = "{}"
	}
	if job.ResultJSON == "" {
		job.ResultJSON = "{}"
	}
	if job.Status == "" {
		job.Status = domain.JobStatusQueued
	}
	if job.MaxAttempts <= 0 {
		job.MaxAttempts = 3
	}
	if job.RunAfter.IsZero() {
		job.RunAfter = job.CreatedAt
	}
	return s.writeQ.InsertJob(ctx, sqlcgen.InsertJobParams{
		ID:          job.ID,
		Kind:        job.Kind,
		PayloadJson: job.PayloadJSON,
		ResultJson:  job.ResultJSON,
		Status:      string(job.Status),
		Attempts:    job.Attempts,
		MaxAttempts: job.MaxAttempts,
		RunAfter:    formatTime(job.RunAfter),
		LastError:   job.LastError,
		CreatedAt:   formatTime(job.CreatedAt),
		UpdatedAt:   formatTime(job.UpdatedAt),
	})
}

// EnqueueJobIfNotPending inserts a job only if no queued/running job with the exact same
// kind and payload already exists. Returns the existing or newly created job ID and whether it was newly created.
func (s *Store) EnqueueJobIfNotPending(ctx context.Context, job domain.Job) (string, bool, error) {
	if job.PayloadJSON == "" {
		job.PayloadJSON = "{}"
	}
	if job.ResultJSON == "" {
		job.ResultJSON = "{}"
	}
	if job.Status == "" {
		job.Status = domain.JobStatusQueued
	}
	if job.MaxAttempts <= 0 {
		job.MaxAttempts = 3
	}
	if job.RunAfter.IsZero() {
		job.RunAfter = job.CreatedAt
	}

	var (
		jobID   string
		created bool
	)
	err := s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		existing, err := q.FindPendingJobByKindAndPayload(ctx, sqlcgen.FindPendingJobByKindAndPayloadParams{
			Kind:        job.Kind,
			PayloadJson: job.PayloadJSON,
		})
		if err == nil {
			jobID = existing.ID
			created = false
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check pending job: %w", err)
		}
		if err := q.InsertJob(ctx, sqlcgen.InsertJobParams{
			ID:          job.ID,
			Kind:        job.Kind,
			PayloadJson: job.PayloadJSON,
			ResultJson:  job.ResultJSON,
			Status:      string(job.Status),
			Attempts:    job.Attempts,
			MaxAttempts: job.MaxAttempts,
			RunAfter:    formatTime(job.RunAfter),
			LastError:   job.LastError,
			CreatedAt:   formatTime(job.CreatedAt),
			UpdatedAt:   formatTime(job.UpdatedAt),
		}); err != nil {
			return fmt.Errorf("insert deduped job: %w", err)
		}
		jobID = job.ID
		created = true
		return nil
	})
	if err != nil {
		return "", false, err
	}
	return jobID, created, nil
}

// GetJobByID retrieves a single job by ID.
func (s *Store) GetJobByID(ctx context.Context, id string) (domain.Job, error) {
	row, err := s.readQ.GetJobByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Job{}, domain.ErrNotFound
		}
		return domain.Job{}, fmt.Errorf("get job by id: %w", err)
	}
	return mapJob(row)
}

// ClaimNextJob atomically claims the earliest due queued job (run_after <= now),
// transitioning it to status='running' and incrementing attempts.
func (s *Store) ClaimNextJob(ctx context.Context, now time.Time) (domain.Job, bool, error) {
	var (
		claimed domain.Job
		found   bool
	)
	err := s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		nowStr := formatTime(now)
		row, err := q.GetNextRunnableJob(ctx, nowStr)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("poll runnable job: %w", err)
		}
		n, err := q.MarkJobRunning(ctx, sqlcgen.MarkJobRunningParams{
			UpdatedAt: nowStr,
			ID:        row.ID,
		})
		if err != nil {
			return fmt.Errorf("claim job %s: %w", row.ID, err)
		}
		if n == 0 {
			return nil
		}
		row.Status = string(domain.JobStatusRunning)
		row.Attempts++
		row.UpdatedAt = nowStr
		claimed, err = mapJob(row)
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		return domain.Job{}, false, err
	}
	return claimed, found, nil
}

// CompleteJob marks a job done and persists its JSON result payload.
func (s *Store) CompleteJob(ctx context.Context, id, resultJSON string, now time.Time) error {
	if strings.TrimSpace(resultJSON) == "" {
		resultJSON = "{}"
	}
	n, err := s.writeQ.CompleteJob(ctx, sqlcgen.CompleteJobParams{
		ResultJson: resultJSON,
		UpdatedAt:  formatTime(now),
		ID:         id,
	})
	if err != nil {
		return fmt.Errorf("complete job %s: %w", id, err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateJobResult records intermediate progress into result_json while a job is running.
func (s *Store) UpdateJobResult(ctx context.Context, id, resultJSON string, now time.Time) error {
	if strings.TrimSpace(resultJSON) == "" {
		resultJSON = "{}"
	}
	n, err := s.writeQ.UpdateJobResult(ctx, sqlcgen.UpdateJobResultParams{
		ResultJson: resultJSON,
		UpdatedAt:  formatTime(now),
		ID:         id,
	})
	if err != nil {
		return fmt.Errorf("update job result %s: %w", id, err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateJobPayload updates payload_json for a persisted job (e.g. to scrub encrypted credentials or bulky import data once terminal).
func (s *Store) UpdateJobPayload(ctx context.Context, id, payloadJSON string, now time.Time) error {
	if strings.TrimSpace(payloadJSON) == "" {
		payloadJSON = "{}"
	}
	n, err := s.writeQ.UpdateJobPayload(ctx, sqlcgen.UpdateJobPayloadParams{
		PayloadJson: payloadJSON,
		UpdatedAt:   formatTime(now),
		ID:          id,
	})
	if err != nil {
		return fmt.Errorf("update job payload %s: %w", id, err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ListJobsByKindPrefix lists persisted jobs whose kind matches prefix (e.g. "import_"), newest first.
func (s *Store) ListJobsByKindPrefix(ctx context.Context, kindPrefix string, limit, offset int) ([]domain.Job, int64, error) {
	pattern := kindPrefix + "%"
	total, err := s.readQ.CountJobsByKindPrefix(ctx, pattern)
	if err != nil {
		return nil, 0, fmt.Errorf("count jobs by prefix %q: %w", kindPrefix, err)
	}
	if total == 0 {
		return []domain.Job{}, 0, nil
	}
	rows, err := s.readQ.ListJobsByKindPrefix(ctx, sqlcgen.ListJobsByKindPrefixParams{
		Kind:   pattern,
		Limit:  int64(limit),
		Offset: int64(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list jobs by prefix %q: %w", kindPrefix, err)
	}
	out := make([]domain.Job, 0, len(rows))
	for _, r := range rows {
		j, err := mapJob(r)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, j)
	}
	return out, total, nil
}

// FailJob records an execution error and either requeues the job at retryAt or marks it failed permanently.
func (s *Store) FailJob(ctx context.Context, id, errMsg string, retryAt *time.Time, now time.Time) error {
	nowStr := formatTime(now)
	if retryAt != nil {
		n, err := s.writeQ.RequeueJobAfterError(ctx, sqlcgen.RequeueJobAfterErrorParams{
			RunAfter:  formatTime(*retryAt),
			LastError: errMsg,
			UpdatedAt: nowStr,
			ID:        id,
		})
		if err != nil {
			return fmt.Errorf("requeue job %s: %w", id, err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	}
	n, err := s.writeQ.FailJobPermanent(ctx, sqlcgen.FailJobPermanentParams{
		LastError: errMsg,
		UpdatedAt: nowStr,
		ID:        id,
	})
	if err != nil {
		return fmt.Errorf("fail job %s: %w", id, err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RecoverStaleRunningJobs resets jobs left in 'running' state (e.g. after an ungraceful process crash)
// back to 'queued' if attempts remain, or marks them 'failed' if max_attempts was already reached.
func (s *Store) RecoverStaleRunningJobs(ctx context.Context, staleBefore, now time.Time) (int64, error) {
	var recovered int64
	err := s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		rows, err := q.ListRunningJobsBefore(ctx, formatTime(staleBefore))
		if err != nil {
			return fmt.Errorf("list stale running jobs: %w", err)
		}
		nowStr := formatTime(now)
		for _, r := range rows {
			if r.Attempts < r.MaxAttempts {
				if _, err := q.RequeueJobAfterError(ctx, sqlcgen.RequeueJobAfterErrorParams{
					RunAfter:  nowStr,
					LastError: "recovered after interrupted worker run",
					UpdatedAt: nowStr,
					ID:        r.ID,
				}); err != nil {
					return fmt.Errorf("requeue stale job %s: %w", r.ID, err)
				}
			} else {
				if _, err := q.FailJobPermanent(ctx, sqlcgen.FailJobPermanentParams{
					LastError: "interrupted after reaching max attempts",
					UpdatedAt: nowStr,
					ID:        r.ID,
				}); err != nil {
					return fmt.Errorf("fail stale job %s: %w", r.ID, err)
				}
			}
			recovered++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return recovered, nil
}

// CountJobsByKindAndStatus returns persisted job counts grouped by status for a single job kind.
func (s *Store) CountJobsByKindAndStatus(ctx context.Context, kind string) (map[domain.JobStatus]int64, error) {
	rows, err := s.readQ.CountJobsByKindGroupedStatus(ctx, kind)
	if err != nil {
		return nil, fmt.Errorf("count jobs by kind %q grouped by status: %w", kind, err)
	}
	out := make(map[domain.JobStatus]int64, len(rows))
	for _, r := range rows {
		out[domain.JobStatus(r.Status)] = r.Cnt
	}
	return out, nil
}

func mapJob(row sqlcgen.Job) (domain.Job, error) {
	runAfter, err := parseTime(row.RunAfter)
	if err != nil {
		return domain.Job{}, err
	}
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.Job{}, err
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return domain.Job{}, err
	}
	return domain.Job{
		ID:          row.ID,
		Kind:        row.Kind,
		PayloadJSON: row.PayloadJson,
		ResultJSON:  row.ResultJson,
		Status:      domain.JobStatus(row.Status),
		Attempts:    row.Attempts,
		MaxAttempts: row.MaxAttempts,
		RunAfter:    runAfter,
		LastError:   row.LastError,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}
