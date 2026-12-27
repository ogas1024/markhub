-- name: InsertItem :exec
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
    ?, ?, NULL
);

-- name: GetItemByID :one
SELECT id, url, canonical_key, platform, kind, external_id,
       title, original_title, note, folder_id,
       thumbnail_path, thumbnail_source_url, ai_summary, keywords, meta_json,
       capture_channel, source_created_at, content_hash,
       created_at, updated_at, deleted_at
FROM items
WHERE id = ?;

-- name: GetActiveItemByCanonicalKey :one
SELECT id, url, canonical_key, platform, kind, external_id,
       title, original_title, note, folder_id,
       thumbnail_path, thumbnail_source_url, ai_summary, keywords, meta_json,
       capture_channel, source_created_at, content_hash,
       created_at, updated_at, deleted_at
FROM items
WHERE canonical_key = ? AND deleted_at IS NULL;

-- name: GetActiveItemByPlatformExternalID :one
SELECT id, url, canonical_key, platform, kind, external_id,
       title, original_title, note, folder_id,
       thumbnail_path, thumbnail_source_url, ai_summary, keywords, meta_json,
       capture_channel, source_created_at, content_hash,
       created_at, updated_at, deleted_at
FROM items
WHERE platform = ? AND external_id = ? AND deleted_at IS NULL;

-- name: UpdateItem :execrows
UPDATE items
SET url = ?, canonical_key = ?, platform = ?, kind = ?,
    title = ?, note = ?, folder_id = ?, external_id = ?,
    thumbnail_source_url = ?, keywords = ?, meta_json = ?,
    updated_at = ?
WHERE id = ?;

-- name: UpdateItemClassification :execrows
UPDATE items
SET url = ?, canonical_key = ?, platform = ?, kind = ?, external_id = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateItemThumbnailPath :execrows
UPDATE items
SET thumbnail_path = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateItemThumbnailAndMeta :execrows
UPDATE items
SET thumbnail_path = ?, meta_json = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateItemAIEnrichment :execrows
UPDATE items
SET ai_summary = ?, keywords = ?, content_hash = ?, updated_at = ?
WHERE id = ?;

-- name: BackfillItemTitleIfUnchanged :execrows
UPDATE items
SET title = ?, original_title = ?, updated_at = ?
WHERE id = ? AND deleted_at IS NULL AND title = ?;

-- name: ListActiveItemsFull :many
SELECT id, url, canonical_key, platform, kind, external_id,
       title, original_title, note, folder_id,
       thumbnail_path, thumbnail_source_url, ai_summary, keywords, meta_json,
       capture_channel, source_created_at, content_hash,
       created_at, updated_at, deleted_at
FROM items
WHERE deleted_at IS NULL
ORDER BY created_at DESC, id DESC;

-- name: SoftDeleteItem :execrows
UPDATE items
SET deleted_at = ?, updated_at = ?
WHERE id = ? AND deleted_at IS NULL;

-- name: RestoreItem :execrows
UPDATE items
SET deleted_at = NULL, updated_at = ?
WHERE id = ? AND deleted_at IS NOT NULL;

-- name: HardDeleteItem :execrows
DELETE FROM items WHERE id = ?;

-- name: ListAllItemsForReclassify :many
SELECT id, url, canonical_key, platform, kind, external_id, deleted_at
FROM items
ORDER BY created_at ASC;

-- name: ListActiveCanonicalKeys :many
SELECT id, canonical_key, platform, kind, folder_id, thumbnail_path
FROM items
WHERE deleted_at IS NULL
ORDER BY created_at DESC;

-- name: InsertItemTag :exec
INSERT OR IGNORE INTO item_tags (item_id, tag_id, created_at)
VALUES (?, ?, ?);

-- name: DeleteItemTagsByItemID :exec
DELETE FROM item_tags WHERE item_id = ?;

-- name: DeleteItemTag :exec
DELETE FROM item_tags WHERE item_id = ? AND tag_id = ?;

-- name: ListTagsByItemID :many
SELECT t.id, t.parent_id, t.name, t.aliases_json, t.status, t.description, t.created_at, t.updated_at
FROM item_tags it
JOIN tags t ON t.id = it.tag_id
WHERE it.item_id = ?
ORDER BY CASE WHEN t.status = 'formal' THEN 0 ELSE 1 END, t.name COLLATE NOCASE ASC;
