-- name: UpsertItemSearch :exec
INSERT INTO items_search (
    item_id, title_text, url_text, note_text,
    tags_text, keywords_text, meta_text, ai_summary_text
) VALUES (
    ?, ?, ?, ?,
    ?, ?, ?, ?
)
ON CONFLICT(item_id) DO UPDATE SET
    title_text = excluded.title_text,
    url_text = excluded.url_text,
    note_text = excluded.note_text,
    tags_text = excluded.tags_text,
    keywords_text = excluded.keywords_text,
    meta_text = excluded.meta_text,
    ai_summary_text = excluded.ai_summary_text;

-- name: DeleteItemSearch :exec
DELETE FROM items_search WHERE item_id = ?;

-- name: DeleteAllItemSearch :exec
DELETE FROM items_search;

-- name: ListItemIDsByTagID :many
SELECT item_id
FROM item_tags
WHERE tag_id = ?;

-- name: ListAllItemIDs :many
SELECT id
FROM items
ORDER BY created_at ASC;

-- name: CountAllItems :one
SELECT COUNT(*) FROM items;

-- name: CountItemSearchRows :one
SELECT COUNT(*) FROM items_search;
