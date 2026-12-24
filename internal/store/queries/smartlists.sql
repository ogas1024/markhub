-- name: GetSmartListByID :one
SELECT id, parent_id, name, icon, query_ast_json, view_mode, sort_by, sort_dir, sort_order, created_at, updated_at
FROM smartlists
WHERE id = ?;

-- name: UpdateSmartList :execrows
UPDATE smartlists
SET parent_id = ?, name = ?, icon = ?, query_ast_json = ?, view_mode = ?, sort_by = ?, sort_dir = ?, sort_order = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteSmartList :execrows
DELETE FROM smartlists WHERE id = ?;
