-- name: ListFolders :many
SELECT id, parent_id, name, icon, sort_order, is_private, created_at, updated_at
FROM folders
ORDER BY sort_order ASC, name COLLATE NOCASE ASC, created_at ASC;

-- name: GetFolderByID :one
SELECT id, parent_id, name, icon, sort_order, is_private, created_at, updated_at
FROM folders
WHERE id = ?;

-- name: CountChildFolders :one
SELECT COUNT(*) FROM folders WHERE parent_id = ?;

-- name: ListChildFolders :many
SELECT id, parent_id, name, icon, sort_order, is_private, created_at, updated_at
FROM folders
WHERE parent_id = ?;

-- name: InsertFolder :exec
INSERT INTO folders (id, parent_id, name, icon, sort_order, is_private, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateFolder :execrows
UPDATE folders
SET parent_id = ?, name = ?, icon = ?, sort_order = ?, is_private = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateFolderParentAndOrder :execrows
UPDATE folders
SET parent_id = ?, sort_order = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteFolder :execrows
DELETE FROM folders WHERE id = ?;

-- name: ClearFolderFromItems :exec
UPDATE items
SET folder_id = NULL, updated_at = ?
WHERE folder_id = ?;

-- name: MoveItemsBetweenFolders :exec
UPDATE items
SET folder_id = sqlc.arg(target_folder_id), updated_at = sqlc.arg(updated_at)
WHERE folder_id = sqlc.arg(source_folder_id);

-- name: ReparentChildFolders :exec
UPDATE folders
SET parent_id = sqlc.arg(target_parent_id), updated_at = sqlc.arg(updated_at)
WHERE parent_id = sqlc.arg(source_parent_id);

-- name: CountActiveItemsByFolder :many
SELECT folder_id, COUNT(*) AS item_count
FROM items
WHERE deleted_at IS NULL AND folder_id IS NOT NULL
GROUP BY folder_id;

-- name: CountInboxItems :one
SELECT COUNT(*) FROM items WHERE deleted_at IS NULL AND folder_id IS NULL;

-- name: CountTrashedItems :one
SELECT COUNT(*) FROM items WHERE deleted_at IS NOT NULL;

-- name: ListSmartLists :many
SELECT id, query_ast_json FROM smartlists;

-- name: UpdateSmartListQueryAST :exec
UPDATE smartlists SET query_ast_json = ?, updated_at = ? WHERE id = ?;
