package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

func (s *Store) GetItemByID(ctx context.Context, id string) (domain.Item, error) {
	row, err := s.readQ.GetItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Item{}, domain.ErrNotFound
		}
		return domain.Item{}, fmt.Errorf("get item by id: %w", err)
	}
	return s.hydrateItem(ctx, row)
}

func (s *Store) FindActiveItemByDuplicateKey(ctx context.Context, platform, externalID, canonicalKey string) (domain.Item, error) {
	if platform != "" && externalID != "" {
		row, err := s.readQ.GetActiveItemByPlatformExternalID(ctx, sqlcgen.GetActiveItemByPlatformExternalIDParams{
			Platform:   platform,
			ExternalID: sql.NullString{String: externalID, Valid: true},
		})
		if err == nil {
			return s.hydrateItem(ctx, row)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return domain.Item{}, fmt.Errorf("find active item by platform+external_id: %w", err)
		}
	}
	if canonicalKey != "" {
		row, err := s.readQ.GetActiveItemByCanonicalKey(ctx, canonicalKey)
		if err == nil {
			return s.hydrateItem(ctx, row)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return domain.Item{}, fmt.Errorf("find active item by canonical_key: %w", err)
		}
	}
	return domain.Item{}, domain.ErrNotFound
}

func (s *Store) ListItems(ctx context.Context, filter domain.ItemFilter) ([]domain.Item, int64, error) {
	var (
		cteSQL     string
		whereParts []string
		args       []any
	)

	if filter.FolderID != "" && filter.IncludeSubfolders {
		cteSQL = "WITH RECURSIVE folder_tree(id) AS (SELECT ? UNION ALL SELECT f.id FROM folders f JOIN folder_tree ft ON f.parent_id = ft.id) "
		args = append(args, filter.FolderID)
		whereParts = append(whereParts, "i.folder_id IN (SELECT id FROM folder_tree)")
	} else if filter.FolderID != "" {
		whereParts = append(whereParts, "i.folder_id = ?")
		args = append(args, filter.FolderID)
	}

	if filter.Trash {
		whereParts = append(whereParts, "i.deleted_at IS NOT NULL")
	} else {
		whereParts = append(whereParts, "i.deleted_at IS NULL")
	}

	if filter.Inbox {
		whereParts = append(whereParts, "i.folder_id IS NULL")
	}
	if filter.TagID != "" {
		whereParts = append(whereParts, "EXISTS (SELECT 1 FROM item_tags it JOIN tags t ON t.id = it.tag_id WHERE it.item_id = i.id AND (t.id = ? OR t.parent_id = ?))")
		args = append(args, filter.TagID, filter.TagID)
	}
	if filter.Platform != "" {
		whereParts = append(whereParts, "i.platform = ?")
		args = append(args, filter.Platform)
	}
	if filter.Kind != "" {
		whereParts = append(whereParts, "i.kind = ?")
		args = append(args, string(filter.Kind))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		pat := "%" + escapeLike(strings.ToLower(q)) + "%"
		whereParts = append(whereParts, `(
			LOWER(i.title) LIKE ? ESCAPE '\' OR
			LOWER(i.original_title) LIKE ? ESCAPE '\' OR
			LOWER(i.url) LIKE ? ESCAPE '\' OR
			LOWER(i.note) LIKE ? ESCAPE '\' OR
			LOWER(i.keywords) LIKE ? ESCAPE '\' OR
			EXISTS (
				SELECT 1 FROM item_tags it
				JOIN tags t ON t.id = it.tag_id
				LEFT JOIN tag_aliases ta ON ta.tag_id = t.id
				WHERE it.item_id = i.id AND (
					LOWER(t.name_en) LIKE ? ESCAPE '\' OR
					LOWER(t.name_zh) LIKE ? ESCAPE '\' OR
					ta.alias_norm LIKE ? ESCAPE '\'
				)
			)
		)`)
		args = append(args, pat, pat, pat, pat, pat, pat, pat, pat)
	}

	whereClause := "WHERE " + strings.Join(whereParts, " AND ")

	countSQL := cteSQL + "SELECT COUNT(*) FROM items i " + whereClause
	var total int64
	if err := s.readDB.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count filtered items: %w", err)
	}
	if total == 0 {
		return []domain.Item{}, 0, nil
	}

	orderClause := buildItemOrderClause(filter.SortBy, filter.SortDir)
	var selectBuf strings.Builder
	selectBuf.WriteString(cteSQL)
	selectBuf.WriteString(`SELECT i.id, i.url, i.canonical_key, i.platform, i.kind, i.external_id,
		i.title, i.original_title, i.note, i.folder_id, COALESCE(f.name, ''),
		i.thumbnail_path, i.thumbnail_source_url, i.ai_summary, i.keywords, i.meta_json,
		i.capture_channel, i.source_created_at, i.content_hash,
		i.created_at, i.updated_at, i.deleted_at
		FROM items i
		LEFT JOIN folders f ON f.id = i.folder_id `)
	selectBuf.WriteString(whereClause)
	selectBuf.WriteByte(' ')
	selectBuf.WriteString(orderClause)
	selectBuf.WriteString(" LIMIT ? OFFSET ?")
	selectSQL := selectBuf.String()

	pageArgs := make([]any, 0, len(args)+2)
	pageArgs = append(pageArgs, args...)
	pageArgs = append(pageArgs, filter.Limit, filter.Offset)

	rows, err := s.readDB.QueryContext(ctx, selectSQL, pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("query filtered items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.Item, 0, min(filter.Limit, int(total)))
	itemIDs := make([]string, 0, min(filter.Limit, int(total)))
	for rows.Next() {
		var (
			r          sqlcgen.Item
			folderName string
		)
		if err := rows.Scan(
			&r.ID, &r.Url, &r.CanonicalKey, &r.Platform, &r.Kind, &r.ExternalID,
			&r.Title, &r.OriginalTitle, &r.Note, &r.FolderID, &folderName,
			&r.ThumbnailPath, &r.ThumbnailSourceUrl, &r.AiSummary, &r.Keywords, &r.MetaJson,
			&r.CaptureChannel, &r.SourceCreatedAt, &r.ContentHash,
			&r.CreatedAt, &r.UpdatedAt, &r.DeletedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan filtered item: %w", err)
		}
		item, err := mapItem(r)
		if err != nil {
			return nil, 0, err
		}
		item.FolderName = folderName
		items = append(items, item)
		itemIDs = append(itemIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate filtered items: %w", err)
	}

	tagsByItem, err := s.loadTagsForItems(ctx, itemIDs)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		if t := tagsByItem[items[i].ID]; t != nil {
			items[i].Tags = t
		} else {
			items[i].Tags = []domain.Tag{}
		}
	}

	return items, total, nil
}

func (s *Store) CreateItem(ctx context.Context, item domain.Item, tagIDs []string, clearMatchingTombstone bool) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		nowStr := formatTime(item.CreatedAt)
		if err := q.InsertItem(ctx, sqlcgen.InsertItemParams{
			ID:                 item.ID,
			Url:                item.URL,
			CanonicalKey:       item.CanonicalKey,
			Platform:           item.Platform,
			Kind:               string(item.Kind),
			ExternalID:         nullString(item.ExternalID),
			Title:              item.Title,
			OriginalTitle:      item.OriginalTitle,
			Note:               item.Note,
			FolderID:           nullString(item.FolderID),
			ThumbnailPath:      item.ThumbnailPath,
			ThumbnailSourceUrl: item.ThumbnailSourceURL,
			AiSummary:          item.AISummary,
			Keywords:           item.Keywords,
			MetaJson:           item.MetaJSON,
			CaptureChannel:     string(item.CaptureChannel),
			SourceCreatedAt:    nullTimeString(item.SourceCreatedAt),
			ContentHash:        item.ContentHash,
			CreatedAt:          nowStr,
			UpdatedAt:          formatTime(item.UpdatedAt),
		}); err != nil {
			if isUniqueConstraintErr(err) {
				return domain.ErrAlreadyExists
			}
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: referenced folder not found", domain.ErrNotFound)
			}
			return fmt.Errorf("insert item: %w", err)
		}
		for _, tagID := range tagIDs {
			if err := q.InsertItemTag(ctx, sqlcgen.InsertItemTagParams{
				ItemID:    item.ID,
				TagID:     tagID,
				CreatedAt: nowStr,
			}); err != nil {
				if isForeignKeyConstraintErr(err) {
					return fmt.Errorf("%w: tag %s not found", domain.ErrNotFound, tagID)
				}
				return fmt.Errorf("attach item tag: %w", err)
			}
		}
		if clearMatchingTombstone {
			if err := q.DeleteTombstoneByCanonicalKey(ctx, item.CanonicalKey); err != nil {
				return fmt.Errorf("clear tombstone by canonical key: %w", err)
			}
			if item.ExternalID != nil && *item.ExternalID != "" {
				if err := q.DeleteTombstoneByPlatformExternalID(ctx, sqlcgen.DeleteTombstoneByPlatformExternalIDParams{
					Platform:   item.Platform,
					ExternalID: sql.NullString{String: *item.ExternalID, Valid: true},
				}); err != nil {
					return fmt.Errorf("clear tombstone by external_id: %w", err)
				}
			}
		}
		return nil
	})
}

func (s *Store) UpdateItem(ctx context.Context, item domain.Item, tagIDs []string, replaceTags bool) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		nowStr := formatTime(item.UpdatedAt)
		n, err := q.UpdateItem(ctx, sqlcgen.UpdateItemParams{
			Title:              item.Title,
			Note:               item.Note,
			FolderID:           nullString(item.FolderID),
			ExternalID:         nullString(item.ExternalID),
			ThumbnailSourceUrl: item.ThumbnailSourceURL,
			Keywords:           item.Keywords,
			MetaJson:           item.MetaJSON,
			UpdatedAt:          nowStr,
			ID:                 item.ID,
		})
		if err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: duplicate external_id for platform", domain.ErrConflict)
			}
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: referenced folder not found", domain.ErrNotFound)
			}
			return fmt.Errorf("update item: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		if replaceTags {
			if err := q.DeleteItemTagsByItemID(ctx, item.ID); err != nil {
				return fmt.Errorf("clear item tags: %w", err)
			}
			for _, tagID := range tagIDs {
				if err := q.InsertItemTag(ctx, sqlcgen.InsertItemTagParams{
					ItemID:    item.ID,
					TagID:     tagID,
					CreatedAt: nowStr,
				}); err != nil {
					if isForeignKeyConstraintErr(err) {
						return fmt.Errorf("%w: tag %s not found", domain.ErrNotFound, tagID)
					}
					return fmt.Errorf("attach item tag: %w", err)
				}
			}
		}
		return nil
	})
}

func (s *Store) SoftDeleteItem(ctx context.Context, id string, deletedAt time.Time) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := q.GetItemByID(ctx, id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("get item before soft delete: %w", err)
		}
		if row.DeletedAt.Valid {
			return nil
		}
		ts := formatTime(deletedAt)
		if _, err := q.SoftDeleteItem(ctx, sqlcgen.SoftDeleteItemParams{
			DeletedAt: sql.NullString{String: ts, Valid: true},
			UpdatedAt: ts,
			ID:        id,
		}); err != nil {
			return fmt.Errorf("soft delete item: %w", err)
		}
		return nil
	})
}

func (s *Store) RestoreItem(ctx context.Context, id string, restoredAt time.Time) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := q.GetItemByID(ctx, id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("get item before restore: %w", err)
		}
		if !row.DeletedAt.Valid {
			return fmt.Errorf("%w: item is not in trash", domain.ErrConflict)
		}
		if _, err := q.RestoreItem(ctx, sqlcgen.RestoreItemParams{
			UpdatedAt: formatTime(restoredAt),
			ID:        id,
		}); err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: an active item with the same URL already exists", domain.ErrConflict)
			}
			return fmt.Errorf("restore item: %w", err)
		}
		return nil
	})
}

func (s *Store) PurgeItemAndCreateTombstone(ctx context.Context, itemID string, tomb domain.Tombstone) (domain.Tombstone, error) {
	var persisted domain.Tombstone
	err := s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := q.GetItemByID(ctx, itemID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("get item before purge: %w", err)
		}
		if !row.DeletedAt.Valid {
			return fmt.Errorf("%w: item must be moved to trash before purging", domain.ErrConflict)
		}
		if tomb.ExternalID != nil && *tomb.ExternalID != "" {
			if err := q.DeleteTombstoneByPlatformExternalID(ctx, sqlcgen.DeleteTombstoneByPlatformExternalIDParams{
				Platform:   tomb.Platform,
				ExternalID: sql.NullString{String: *tomb.ExternalID, Valid: true},
			}); err != nil {
				return fmt.Errorf("clear conflicting tombstone by external_id: %w", err)
			}
		}
		if err := q.UpsertTombstone(ctx, sqlcgen.UpsertTombstoneParams{
			ID:            tomb.ID,
			CanonicalKey:  tomb.CanonicalKey,
			Platform:      tomb.Platform,
			ExternalID:    nullString(tomb.ExternalID),
			TitleSnapshot: tomb.TitleSnapshot,
			UrlSnapshot:   tomb.URLSnapshot,
			DeletedAt:     formatTime(tomb.DeletedAt),
		}); err != nil {
			return fmt.Errorf("upsert tombstone: %w", err)
		}
		n, err := q.HardDeleteItem(ctx, itemID)
		if err != nil {
			return fmt.Errorf("hard delete item: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		tRow, err := q.GetTombstoneByCanonicalKey(ctx, tomb.CanonicalKey)
		if err != nil {
			return fmt.Errorf("reload tombstone: %w", err)
		}
		persisted, err = mapTombstone(tRow)
		return err
	})
	if err != nil {
		return domain.Tombstone{}, err
	}
	return persisted, nil
}

func (s *Store) ListActiveCanonicalKeys(ctx context.Context) ([]domain.CanonicalKeyEntry, error) {
	rows, err := s.readQ.ListActiveCanonicalKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active canonical keys: %w", err)
	}
	out := make([]domain.CanonicalKeyEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.CanonicalKeyEntry{
			ItemID:       r.ID,
			CanonicalKey: r.CanonicalKey,
			Platform:     r.Platform,
			Kind:         domain.ItemKind(r.Kind),
			FolderID:     nullStringPtr(r.FolderID),
		})
	}
	return out, nil
}

func (s *Store) ListAllItemsForReclassify(ctx context.Context) ([]domain.ItemClassificationRecord, error) {
	rows, err := s.readQ.ListAllItemsForReclassify(ctx)
	if err != nil {
		return nil, fmt.Errorf("list items for reclassify: %w", err)
	}
	out := make([]domain.ItemClassificationRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.ItemClassificationRecord{
			ID:           r.ID,
			URL:          r.Url,
			CanonicalKey: r.CanonicalKey,
			Platform:     r.Platform,
			Kind:         domain.ItemKind(r.Kind),
			ExternalID:   nullStringPtr(r.ExternalID),
			IsTrashed:    r.DeletedAt.Valid,
		})
	}
	return out, nil
}

func (s *Store) UpdateItemClassification(ctx context.Context, rec domain.ItemClassificationRecord, updatedAt time.Time) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		n, err := q.UpdateItemClassification(ctx, sqlcgen.UpdateItemClassificationParams{
			Url:          rec.URL,
			CanonicalKey: rec.CanonicalKey,
			Platform:     rec.Platform,
			Kind:         string(rec.Kind),
			ExternalID:   nullString(rec.ExternalID),
			UpdatedAt:    formatTime(updatedAt),
			ID:           rec.ID,
		})
		if err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: canonical key %q collides with another active item", domain.ErrConflict, rec.CanonicalKey)
			}
			return fmt.Errorf("update item classification: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

func (s *Store) hydrateItem(ctx context.Context, row sqlcgen.Item) (domain.Item, error) {
	item, err := mapItem(row)
	if err != nil {
		return domain.Item{}, err
	}
	if item.FolderID != nil {
		if f, err := s.readQ.GetFolderByID(ctx, *item.FolderID); err == nil {
			item.FolderName = f.Name
		}
	}
	tagRows, err := s.readQ.ListTagsByItemID(ctx, item.ID)
	if err != nil {
		return domain.Item{}, fmt.Errorf("list tags for item %s: %w", item.ID, err)
	}
	item.Tags = make([]domain.Tag, 0, len(tagRows))
	for _, tr := range tagRows {
		t, err := mapTag(tr)
		if err != nil {
			return domain.Item{}, err
		}
		item.Tags = append(item.Tags, t)
	}
	return item, nil
}

func (s *Store) loadTagsForItems(ctx context.Context, itemIDs []string) (map[string][]domain.Tag, error) {
	if len(itemIDs) == 0 {
		return map[string][]domain.Tag{}, nil
	}
	placeholders := make([]string, len(itemIDs))
	args := make([]any, len(itemIDs))
	for i, id := range itemIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	var queryBuf strings.Builder
	queryBuf.WriteString(`SELECT it.item_id, t.id, t.parent_id, t.name_en, t.name_zh, t.aliases_json, t.status, t.description, t.created_at, t.updated_at
		FROM item_tags it
		JOIN tags t ON t.id = it.tag_id
		WHERE it.item_id IN (`)
	queryBuf.WriteString(strings.Join(placeholders, ","))
	queryBuf.WriteString(`)
		ORDER BY CASE WHEN t.status = 'formal' THEN 0 ELSE 1 END, t.name_en COLLATE NOCASE ASC`)

	rows, err := s.readDB.QueryContext(ctx, queryBuf.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("batch load item tags: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string][]domain.Tag, len(itemIDs))
	for rows.Next() {
		var (
			itemID string
			tr     sqlcgen.Tag
		)
		if err := rows.Scan(
			&itemID,
			&tr.ID, &tr.ParentID, &tr.NameEn, &tr.NameZh, &tr.AliasesJson,
			&tr.Status, &tr.Description, &tr.CreatedAt, &tr.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan item tag: %w", err)
		}
		tag, err := mapTag(tr)
		if err != nil {
			return nil, err
		}
		out[itemID] = append(out[itemID], tag)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate item tags: %w", err)
	}
	return out, nil
}

func mapItem(row sqlcgen.Item) (domain.Item, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.Item{}, err
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return domain.Item{}, err
	}
	sourceCreatedAt, err := parseNullTime(row.SourceCreatedAt)
	if err != nil {
		return domain.Item{}, err
	}
	deletedAt, err := parseNullTime(row.DeletedAt)
	if err != nil {
		return domain.Item{}, err
	}
	return domain.Item{
		ID:                 row.ID,
		URL:                row.Url,
		CanonicalKey:       row.CanonicalKey,
		Platform:           row.Platform,
		Kind:               domain.ItemKind(row.Kind),
		ExternalID:         nullStringPtr(row.ExternalID),
		Title:              row.Title,
		OriginalTitle:      row.OriginalTitle,
		Note:               row.Note,
		FolderID:           nullStringPtr(row.FolderID),
		ThumbnailPath:      row.ThumbnailPath,
		ThumbnailSourceURL: row.ThumbnailSourceUrl,
		AISummary:          row.AiSummary,
		Keywords:           row.Keywords,
		MetaJSON:           row.MetaJson,
		CaptureChannel:     domain.CaptureChannel(row.CaptureChannel),
		SourceCreatedAt:    sourceCreatedAt,
		ContentHash:        row.ContentHash,
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
		DeletedAt:          deletedAt,
		Tags:               []domain.Tag{},
	}, nil
}

func buildItemOrderClause(sortBy, sortDir string) string {
	dir := "DESC"
	if strings.EqualFold(sortDir, "asc") {
		dir = "ASC"
	}
	switch sortBy {
	case "updated_at":
		return "ORDER BY i.updated_at " + dir + ", i.id " + dir
	case "title":
		return "ORDER BY i.title COLLATE NOCASE " + dir + ", i.id " + dir
	case "source_created_at":
		return "ORDER BY COALESCE(i.source_created_at, i.created_at) " + dir + ", i.id " + dir
	default:
		return "ORDER BY i.created_at " + dir + ", i.id " + dir
	}
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
