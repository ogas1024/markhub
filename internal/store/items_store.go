package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
	return s.SearchItems(ctx, filter)
}

func (s *Store) CreateItem(ctx context.Context, item domain.Item, tagIDs []string, clearMatchingTombstone bool) error {
	return s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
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
		return syncItemSearchTx(ctx, tx, q, item.ID)
	})
}

func (s *Store) UpdateItem(ctx context.Context, item domain.Item, tagIDs []string, replaceTags bool) error {
	return s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		nowStr := formatTime(item.UpdatedAt)
		n, err := q.UpdateItem(ctx, sqlcgen.UpdateItemParams{
			Url:                item.URL,
			CanonicalKey:       item.CanonicalKey,
			Platform:           item.Platform,
			Kind:               string(item.Kind),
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
				if strings.Contains(err.Error(), "canonical_key") || strings.Contains(err.Error(), "idx_items_canonical_active") {
					return fmt.Errorf("%w: another active item already uses this URL", domain.ErrConflict)
				}
				return fmt.Errorf("%w: another active item already uses this URL or platform external_id", domain.ErrConflict)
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
		return syncItemSearchTx(ctx, tx, q, item.ID)
	})
}

func (s *Store) UpdateItemThumbnailPath(ctx context.Context, itemID, thumbnailPath string, updatedAt time.Time) error {
	n, err := s.writeQ.UpdateItemThumbnailPath(ctx, sqlcgen.UpdateItemThumbnailPathParams{
		ThumbnailPath: thumbnailPath,
		UpdatedAt:     formatTime(updatedAt),
		ID:            itemID,
	})
	if err != nil {
		return fmt.Errorf("update item thumbnail path: %w", err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateItemThumbnail atomically updates thumbnail_path, merges thumbnail presentation metadata
// into meta_json while preserving all existing keys, and bumps updated_at.
func (s *Store) UpdateItemThumbnail(ctx context.Context, itemID string, stored domain.StoredThumbnail, updatedAt time.Time) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := q.GetItemByID(ctx, itemID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("get item before thumbnail update: %w", err)
		}
		metaJSON, err := mergeThumbnailMetaJSON(row.MetaJson, stored)
		if err != nil {
			return fmt.Errorf("merge thumbnail meta: %w", err)
		}
		n, err := q.UpdateItemThumbnailAndMeta(ctx, sqlcgen.UpdateItemThumbnailAndMetaParams{
			ThumbnailPath: stored.RelPath,
			MetaJson:      metaJSON,
			UpdatedAt:     formatTime(updatedAt),
			ID:            itemID,
		})
		if err != nil {
			return fmt.Errorf("update item thumbnail: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

func mergeThumbnailMetaJSON(existingMetaJSON string, stored domain.StoredThumbnail) (string, error) {
	meta := map[string]any{}
	trimmed := strings.TrimSpace(existingMetaJSON)
	if trimmed != "" && trimmed != "{}" {
		_ = json.Unmarshal([]byte(trimmed), &meta)
		if meta == nil {
			meta = map[string]any{}
		}
	}
	kind := stored.Kind
	if kind == "" {
		kind = domain.ThumbnailKindCover
	}
	meta["thumbnail_kind"] = string(kind)
	if stored.Width > 0 {
		meta["thumbnail_width"] = stored.Width
	}
	if stored.Height > 0 {
		meta["thumbnail_height"] = stored.Height
	}
	if stored.Source != "" {
		meta["thumbnail_source"] = stored.Source
	}
	out, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// BackfillItemTitleIfUnchanged atomically updates title and original_title only when
// the active item still holds expectedTitle, and refreshes the FTS5 search index.
func (s *Store) BackfillItemTitleIfUnchanged(ctx context.Context, itemID, expectedTitle, newTitle string, updatedAt time.Time) (bool, error) {
	var updated bool
	err := s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		n, err := q.BackfillItemTitleIfUnchanged(ctx, sqlcgen.BackfillItemTitleIfUnchangedParams{
			Title:         newTitle,
			OriginalTitle: newTitle,
			UpdatedAt:     formatTime(updatedAt),
			ID:            itemID,
			Title_2:       expectedTitle,
		})
		if err != nil {
			return fmt.Errorf("backfill item title: %w", err)
		}
		if n == 0 {
			return nil
		}
		updated = true
		return syncItemSearchTx(ctx, tx, q, itemID)
	})
	return updated, err
}

// UpdateItemAIEnrichment atomically updates ai_summary, keywords, and content_hash on an Item
// and refreshes its items_search and FTS5 trigram entries without touching personal fields.
func (s *Store) UpdateItemAIEnrichment(ctx context.Context, itemID, aiSummary, keywords, contentHash string, updatedAt time.Time) error {
	return s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		n, err := q.UpdateItemAIEnrichment(ctx, sqlcgen.UpdateItemAIEnrichmentParams{
			AiSummary:   aiSummary,
			Keywords:    keywords,
			ContentHash: contentHash,
			UpdatedAt:   formatTime(updatedAt),
			ID:          itemID,
		})
		if err != nil {
			return fmt.Errorf("update item ai enrichment: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return syncItemSearchTx(ctx, tx, q, itemID)
	})
}

// ListActiveItemsForAIEnrich lists all non-deleted items for AI status accounting and backfill scans.
func (s *Store) ListActiveItemsForAIEnrich(ctx context.Context) ([]domain.Item, error) {
	rows, err := s.readQ.ListActiveItemsFull(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active items for ai enrich: %w", err)
	}
	out := make([]domain.Item, 0, len(rows))
	for _, r := range rows {
		item, err := mapItem(r)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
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
	err := s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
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
		if err := deleteItemSearchFTSTx(ctx, tx, itemID); err != nil {
			return err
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
			HasThumbnail: strings.TrimSpace(r.ThumbnailPath) != "",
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
	return s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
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
		return syncItemSearchTx(ctx, tx, q, rec.ID)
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
	queryBuf.WriteString(`SELECT it.item_id, t.id, t.parent_id, t.name, t.aliases_json, t.status, t.description, t.created_at, t.updated_at
		FROM item_tags it
		JOIN tags t ON t.id = it.tag_id
		WHERE it.item_id IN (`)
	queryBuf.WriteString(strings.Join(placeholders, ","))
	queryBuf.WriteString(`)
		ORDER BY CASE WHEN t.status = 'formal' THEN 0 ELSE 1 END, t.name COLLATE NOCASE ASC`)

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
			&tr.ID, &tr.ParentID, &tr.Name, &tr.AliasesJson,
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
