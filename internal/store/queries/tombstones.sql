-- name: UpsertTombstone :exec
INSERT INTO tombstones (id, canonical_key, platform, external_id, title_snapshot, url_snapshot, deleted_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(canonical_key) DO UPDATE SET
    platform = excluded.platform,
    external_id = COALESCE(excluded.external_id, tombstones.external_id),
    title_snapshot = excluded.title_snapshot,
    url_snapshot = excluded.url_snapshot,
    deleted_at = excluded.deleted_at;

-- name: GetTombstoneByID :one
SELECT id, canonical_key, platform, external_id, title_snapshot, url_snapshot, deleted_at
FROM tombstones
WHERE id = ?;

-- name: GetTombstoneByCanonicalKey :one
SELECT id, canonical_key, platform, external_id, title_snapshot, url_snapshot, deleted_at
FROM tombstones
WHERE canonical_key = ?;

-- name: GetTombstoneByPlatformExternalID :one
SELECT id, canonical_key, platform, external_id, title_snapshot, url_snapshot, deleted_at
FROM tombstones
WHERE platform = ? AND external_id = ?;

-- name: ListTombstones :many
SELECT id, canonical_key, platform, external_id, title_snapshot, url_snapshot, deleted_at
FROM tombstones
WHERE (sqlc.arg(platform) = '' OR platform = sqlc.arg(platform))
ORDER BY deleted_at DESC
LIMIT sqlc.arg(limit_val) OFFSET sqlc.arg(offset_val);

-- name: CountTombstones :one
SELECT COUNT(*)
FROM tombstones
WHERE (sqlc.arg(platform) = '' OR platform = sqlc.arg(platform));

-- name: DeleteTombstoneByID :execrows
DELETE FROM tombstones WHERE id = ?;

-- name: DeleteTombstoneByCanonicalKey :exec
DELETE FROM tombstones WHERE canonical_key = ?;

-- name: DeleteTombstoneByPlatformExternalID :exec
DELETE FROM tombstones WHERE platform = ? AND external_id = ?;
