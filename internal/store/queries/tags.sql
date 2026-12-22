-- name: ListTags :many
SELECT id, parent_id, name_en, name_zh, aliases_json, status, description, created_at, updated_at
FROM tags
ORDER BY CASE WHEN status = 'formal' THEN 0 ELSE 1 END, name_en COLLATE NOCASE ASC;

-- name: GetTagByID :one
SELECT id, parent_id, name_en, name_zh, aliases_json, status, description, created_at, updated_at
FROM tags
WHERE id = ?;

-- name: GetTagByNameEN :one
SELECT id, parent_id, name_en, name_zh, aliases_json, status, description, created_at, updated_at
FROM tags
WHERE name_en = ? COLLATE NOCASE;

-- name: GetTagByNameZH :one
SELECT id, parent_id, name_en, name_zh, aliases_json, status, description, created_at, updated_at
FROM tags
WHERE name_zh != '' AND LOWER(name_zh) = LOWER(?)
ORDER BY CASE WHEN status = 'formal' THEN 0 ELSE 1 END, created_at ASC
LIMIT 1;

-- name: GetTagByAliasNorm :one
SELECT t.id, t.parent_id, t.name_en, t.name_zh, t.aliases_json, t.status, t.description, t.created_at, t.updated_at
FROM tag_aliases a
JOIN tags t ON t.id = a.tag_id
WHERE a.alias_norm = ?;

-- name: CountChildTags :one
SELECT COUNT(*) FROM tags WHERE parent_id = ?;

-- name: ListChildTags :many
SELECT id, parent_id, name_en, name_zh, aliases_json, status, description, created_at, updated_at
FROM tags
WHERE parent_id = ?;

-- name: InsertTag :exec
INSERT INTO tags (id, parent_id, name_en, name_zh, aliases_json, status, description, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateTag :execrows
UPDATE tags
SET parent_id = ?, name_en = ?, name_zh = ?, aliases_json = ?, status = ?, description = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteTag :execrows
DELETE FROM tags WHERE id = ?;

-- name: DeleteTagAliasesByTagID :exec
DELETE FROM tag_aliases WHERE tag_id = ?;

-- name: InsertTagAlias :exec
INSERT INTO tag_aliases (alias_norm, tag_id) VALUES (?, ?);

-- name: MergeItemTags :exec
INSERT OR IGNORE INTO item_tags (item_id, tag_id, created_at)
SELECT src.item_id, sqlc.arg(target_tag_id), src.created_at
FROM item_tags AS src
WHERE src.tag_id = sqlc.arg(source_tag_id);

-- name: DeleteItemTagsByTagID :exec
DELETE FROM item_tags WHERE tag_id = ?;

-- name: ReparentChildTags :exec
UPDATE tags
SET parent_id = sqlc.narg(new_parent_id), updated_at = sqlc.arg(updated_at)
WHERE parent_id = sqlc.arg(old_parent_id) AND id != sqlc.arg(exclude_id);

-- name: CountActiveItemsByTag :many
SELECT it.tag_id, COUNT(DISTINCT it.item_id) AS item_count
FROM item_tags it
JOIN items i ON i.id = it.item_id
WHERE i.deleted_at IS NULL
GROUP BY it.tag_id;

-- name: CountActiveItemsByTagRollup :many
SELECT parent_or_self.root_id AS tag_id, COUNT(DISTINCT it.item_id) AS total_item_count
FROM (
    SELECT id AS root_id, id AS member_id FROM tags
    UNION ALL
    SELECT parent_id AS root_id, id AS member_id FROM tags WHERE parent_id IS NOT NULL
) AS parent_or_self
JOIN item_tags it ON it.tag_id = parent_or_self.member_id
JOIN items i ON i.id = it.item_id
WHERE i.deleted_at IS NULL
GROUP BY parent_or_self.root_id;
