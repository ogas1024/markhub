-- name: ListAllItemsFull :many
SELECT id, url, canonical_key, platform, kind, external_id,
       title, original_title, note, folder_id,
       thumbnail_path, thumbnail_source_url, ai_summary, keywords, meta_json,
       capture_channel, source_created_at, content_hash,
       created_at, updated_at, deleted_at
FROM items
ORDER BY created_at ASC, id ASC;

-- name: InsertItemFull :exec
INSERT INTO items (
    id, url, canonical_key, platform, kind, external_id,
    title, original_title, note, folder_id,
    thumbnail_path, thumbnail_source_url, ai_summary, keywords, meta_json,
    capture_channel, source_created_at, content_hash,
    created_at, updated_at, deleted_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?,
    ?, ?, ?
);

-- name: ListAllTombstonesFull :many
SELECT id, canonical_key, platform, external_id, title_snapshot, url_snapshot, deleted_at
FROM tombstones
ORDER BY deleted_at ASC, id ASC;

-- name: InsertTombstone :exec
INSERT INTO tombstones (id, canonical_key, platform, external_id, title_snapshot, url_snapshot, deleted_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: ListAllStructureSnapshotsFull :many
SELECT id, label, trigger, plan_id, structure_ver, guide_markdown, payload_gzip, stats_json, created_at
FROM structure_snapshots
ORDER BY created_at ASC, id ASC;

-- name: ListAllSmartListsFull :many
SELECT id, parent_id, name, icon, query_ast_json, view_mode, sort_by, sort_dir, sort_order, created_at, updated_at
FROM smartlists
ORDER BY sort_order ASC, created_at ASC, id ASC;

-- name: InsertSmartList :exec
INSERT INTO smartlists (
    id, parent_id, name, icon, query_ast_json, view_mode,
    sort_by, sort_dir, sort_order, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?
);

-- name: CountAllFolders :one
SELECT COUNT(*) FROM folders;

-- name: CountAllTags :one
SELECT COUNT(*) FROM tags;

-- name: CountAllTombstones :one
SELECT COUNT(*) FROM tombstones;

-- name: CountAllSmartLists :one
SELECT COUNT(*) FROM smartlists;

-- name: CountJobsByKind :one
SELECT COUNT(*)
FROM jobs
WHERE kind = ?;

-- name: ListJobsByKind :many
SELECT id, kind, payload_json, result_json, status,
       attempts, max_attempts, run_after, last_error,
       created_at, updated_at
FROM jobs
WHERE kind = ?
ORDER BY created_at DESC, id DESC
LIMIT ? OFFSET ?;

-- name: FindPendingJobByKind :one
SELECT id, kind, payload_json, result_json, status,
       attempts, max_attempts, run_after, last_error,
       created_at, updated_at
FROM jobs
WHERE kind = ? AND status IN ('queued', 'running')
ORDER BY created_at ASC
LIMIT 1;
