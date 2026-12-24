-- +goose Up

-- 1. Fold distinct, non-colliding legacy name_zh values into tag_aliases (formal tags first, then oldest first).
INSERT OR IGNORE INTO tag_aliases (alias_norm, tag_id)
SELECT LOWER(TRIM(t.name_zh)), t.id
FROM tags t
WHERE TRIM(t.name_zh) != ''
  AND LENGTH(TRIM(t.name_zh)) <= 128
  AND LOWER(TRIM(t.name_zh)) != LOWER(TRIM(t.name_en))
  AND NOT EXISTS (
      SELECT 1 FROM tags o
      WHERE LOWER(TRIM(o.name_en)) = LOWER(TRIM(t.name_zh))
  )
ORDER BY CASE WHEN t.status = 'formal' THEN 0 ELSE 1 END, t.created_at ASC, t.id ASC;

-- 2. Append newly claimed name_zh aliases into tags.aliases_json when not already present.
UPDATE tags
SET aliases_json = json_insert(
    CASE
        WHEN json_valid(aliases_json) AND json_type(aliases_json) = 'array' THEN aliases_json
        ELSE '[]'
    END,
    '$[#]',
    TRIM(name_zh)
)
WHERE TRIM(name_zh) != ''
  AND LENGTH(TRIM(name_zh)) <= 128
  AND LOWER(TRIM(name_zh)) != LOWER(TRIM(name_en))
  AND EXISTS (
      SELECT 1 FROM tag_aliases a
      WHERE a.tag_id = tags.id
        AND a.alias_norm = LOWER(TRIM(tags.name_zh))
  )
  AND NOT EXISTS (
      SELECT 1 FROM json_each(
          CASE
              WHEN json_valid(tags.aliases_json) AND json_type(tags.aliases_json) = 'array' THEN tags.aliases_json
              ELSE '[]'
          END
      ) je
      WHERE LOWER(TRIM(CAST(je.value AS TEXT))) = LOWER(TRIM(tags.name_zh))
  );

-- 3. Simplify tags schema: rename name_en -> name and drop name_zh.
ALTER TABLE tags RENAME COLUMN name_en TO name;
ALTER TABLE tags DROP COLUMN name_zh;

-- 4. Remove deprecated ui.tag_display preference from app_settings.
UPDATE app_settings
SET value_json = json_remove(value_json, '$.tag_display')
WHERE key = 'ui_prefs' AND json_valid(value_json);

DELETE FROM app_settings WHERE key = 'ui.tag_display';

-- 5. Invalidate materialized search rows so store.Open rebuilds items_search and items_fts cleanly.
DELETE FROM items_search;
