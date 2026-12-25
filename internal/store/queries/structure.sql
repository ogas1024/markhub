-- name: InsertPendingPlan :exec
INSERT INTO pending_plans (
    id, title, actor, status, base_version, plan_yaml, diff_json, snapshot_id, created_at, applied_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetPendingPlanByID :one
SELECT id, title, actor, status, base_version, plan_yaml, diff_json, snapshot_id, created_at, applied_at
FROM pending_plans
WHERE id = ?;

-- name: ListPendingPlans :many
SELECT id, title, actor, status, base_version, plan_yaml, diff_json, snapshot_id, created_at, applied_at
FROM pending_plans
ORDER BY created_at DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountPendingPlans :one
SELECT COUNT(*) FROM pending_plans;

-- name: ListPendingPlansByStatus :many
SELECT id, title, actor, status, base_version, plan_yaml, diff_json, snapshot_id, created_at, applied_at
FROM pending_plans
WHERE status = ?
ORDER BY created_at DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountPendingPlansByStatus :one
SELECT COUNT(*) FROM pending_plans WHERE status = ?;

-- name: MarkPendingPlanApplied :execrows
UPDATE pending_plans
SET status = 'applied', snapshot_id = ?, applied_at = ?, diff_json = ?
WHERE id = ? AND status = 'pending';

-- name: MarkPendingPlanDiscarded :execrows
UPDATE pending_plans
SET status = 'discarded'
WHERE id = ? AND status = 'pending';

-- name: DiscardAllPendingPlans :execrows
UPDATE pending_plans
SET status = 'discarded'
WHERE status = 'pending';

-- name: InsertStructureSnapshot :exec
INSERT INTO structure_snapshots (
    id, label, trigger, plan_id, structure_ver, guide_markdown, payload_gzip, stats_json, created_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: GetStructureSnapshotByID :one
SELECT id, label, trigger, plan_id, structure_ver, guide_markdown, payload_gzip, stats_json, created_at
FROM structure_snapshots
WHERE id = ?;

-- name: ListStructureSnapshots :many
SELECT id, label, trigger, plan_id, structure_ver, stats_json, created_at
FROM structure_snapshots
ORDER BY created_at DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountStructureSnapshots :one
SELECT COUNT(*) FROM structure_snapshots;

-- name: ListActiveItemSummaries :many
SELECT id, url, platform, kind, title, folder_id, ai_summary, note, created_at
FROM items
WHERE deleted_at IS NULL
ORDER BY id ASC;

-- name: ListAllItemAssignments :many
SELECT id, title, folder_id, deleted_at
FROM items
ORDER BY id ASC;

-- name: ListAllItemTags :many
SELECT item_id, tag_id
FROM item_tags
ORDER BY item_id ASC, tag_id ASC;

-- name: UpdateItemFolderOnly :execrows
UPDATE items
SET folder_id = ?, updated_at = ?
WHERE id = ?;

-- name: NeutralizeAllFolders :exec
UPDATE folders
SET parent_id = NULL, name = '__mh_tmp_' || id;

-- name: NeutralizeAllTags :exec
UPDATE tags
SET parent_id = NULL, name = '__mh_tmp_' || id;

-- name: DeleteAllTagAliases :exec
DELETE FROM tag_aliases;
