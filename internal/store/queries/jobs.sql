-- name: InsertJob :exec
INSERT INTO jobs (
    id, kind, payload_json, result_json, status,
    attempts, max_attempts, run_after, last_error,
    created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?
);

-- name: GetJobByID :one
SELECT id, kind, payload_json, result_json, status,
       attempts, max_attempts, run_after, last_error,
       created_at, updated_at
FROM jobs
WHERE id = ?;

-- name: FindPendingJobByKindAndPayload :one
SELECT id, kind, payload_json, result_json, status,
       attempts, max_attempts, run_after, last_error,
       created_at, updated_at
FROM jobs
WHERE kind = ? AND payload_json = ? AND status IN ('queued', 'running')
ORDER BY created_at ASC
LIMIT 1;

-- name: GetNextRunnableJob :one
SELECT id, kind, payload_json, result_json, status,
       attempts, max_attempts, run_after, last_error,
       created_at, updated_at
FROM jobs
WHERE status = 'queued' AND run_after <= ?
ORDER BY run_after ASC, created_at ASC
LIMIT 1;

-- name: MarkJobRunning :execrows
UPDATE jobs
SET status = 'running', attempts = attempts + 1, updated_at = ?
WHERE id = ? AND status = 'queued';

-- name: CompleteJob :execrows
UPDATE jobs
SET status = 'done', result_json = ?, last_error = '', updated_at = ?
WHERE id = ?;

-- name: UpdateJobResult :execrows
UPDATE jobs
SET result_json = ?, updated_at = ?
WHERE id = ?;

-- name: RequeueJobAfterError :execrows
UPDATE jobs
SET status = 'queued', run_after = ?, last_error = ?, updated_at = ?
WHERE id = ?;

-- name: FailJobPermanent :execrows
UPDATE jobs
SET status = 'failed', last_error = ?, updated_at = ?
WHERE id = ?;

-- name: ListRunningJobsBefore :many
SELECT id, kind, payload_json, result_json, status,
       attempts, max_attempts, run_after, last_error,
       created_at, updated_at
FROM jobs
WHERE status = 'running' AND updated_at <= ?
ORDER BY updated_at ASC;
