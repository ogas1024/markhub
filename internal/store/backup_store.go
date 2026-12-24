package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

// GetAppSettingRaw loads a raw JSON value from app_settings by key.
func (s *Store) GetAppSettingRaw(ctx context.Context, key string) (valueJSON string, updatedAt time.Time, found bool, err error) {
	row, err := s.readQ.GetAppSetting(ctx, key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", time.Time{}, false, nil
		}
		return "", time.Time{}, false, fmt.Errorf("get app_setting %q: %w", key, err)
	}
	t, err := parseTime(row.UpdatedAt)
	if err != nil {
		return "", time.Time{}, false, err
	}
	return row.ValueJson, t, true, nil
}

// UpsertAppSettingRaw persists a raw JSON value into app_settings by key.
func (s *Store) UpsertAppSettingRaw(ctx context.Context, key, valueJSON string, updatedAt time.Time) error {
	if err := s.writeQ.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
		Key:       key,
		ValueJson: valueJSON,
		UpdatedAt: formatTime(updatedAt),
	}); err != nil {
		return fmt.Errorf("upsert app_setting %q: %w", key, err)
	}
	return nil
}

// VacuumInto writes an atomic, consistent online SQLite backup copy to destPath.
// destPath must not already exist.
func (s *Store) VacuumInto(ctx context.Context, destPath string) error {
	clean := strings.TrimSpace(destPath)
	if clean == "" {
		return fmt.Errorf("%w: backup destination path is required", domain.ErrInvalidInput)
	}
	if _, err := s.writeDB.ExecContext(ctx, "VACUUM INTO ?", clean); err != nil {
		return fmt.Errorf("sqlite vacuum into: %w", err)
	}
	return nil
}

// ExportFullData captures a consistent, secret-free snapshot of all portable library entities
// (Folders, bilingual Tags, Items + Tag associations, SmartLists, Guide, StructureSnapshots, Tombstones)
// inside one read-only SQLite transaction. Strictly excludes admin_users, sessions, api_tokens,
// and encrypted/plaintext third-party credentials.
func (s *Store) ExportFullData(ctx context.Context) (domain.FullExport, error) {
	tx, err := s.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("begin export read tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()
	q := sqlcgen.New(tx)

	var structVer int64 = 1
	if setting, err := q.GetAppSetting(ctx, "structure_version"); err == nil {
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(setting.ValueJson), 10, 64)
		if parseErr != nil {
			return domain.FullExport{}, fmt.Errorf("parse structure_version: %w", parseErr)
		}
		structVer = parsed
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.FullExport{}, fmt.Errorf("read structure_version: %w", err)
	}

	var guide domain.GuideExport
	if guideRow, err := q.GetAppSetting(ctx, guideSettingKey); err == nil {
		md, decErr := decodeGuideValue(guideRow.ValueJson)
		if decErr != nil {
			return domain.FullExport{}, decErr
		}
		ts, parseErr := parseTime(guideRow.UpdatedAt)
		if parseErr != nil {
			return domain.FullExport{}, parseErr
		}
		guide = domain.GuideExport{
			Markdown:  md,
			UpdatedAt: &ts,
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.FullExport{}, fmt.Errorf("read guide_markdown: %w", err)
	}

	folderRows, err := q.ListFolders(ctx)
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("export folders: %w", err)
	}
	folders := make([]domain.ExportFolder, 0, len(folderRows))
	for _, fr := range folderRows {
		f, mapErr := mapFolder(fr)
		if mapErr != nil {
			return domain.FullExport{}, mapErr
		}
		folders = append(folders, domain.ExportFolder(f))
	}

	tagRows, err := q.ListTags(ctx)
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("export tags: %w", err)
	}
	tags := make([]domain.ExportTag, 0, len(tagRows))
	for _, tr := range tagRows {
		t, mapErr := mapTag(tr)
		if mapErr != nil {
			return domain.FullExport{}, mapErr
		}
		tags = append(tags, domain.ExportTag{
			ID:          t.ID,
			ParentID:    t.ParentID,
			Name:        t.Name,
			Aliases:     t.Aliases,
			Status:      t.Status,
			Description: t.Description,
			CreatedAt:   t.CreatedAt,
			UpdatedAt:   t.UpdatedAt,
		})
	}

	itemTagRows, err := q.ListAllItemTags(ctx)
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("export item_tags: %w", err)
	}
	tagsByItem := make(map[string][]string)
	for _, itr := range itemTagRows {
		tagsByItem[itr.ItemID] = append(tagsByItem[itr.ItemID], itr.TagID)
	}

	itemRows, err := q.ListAllItemsFull(ctx)
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("export items: %w", err)
	}
	items := make([]domain.ExportItem, 0, len(itemRows))
	for _, ir := range itemRows {
		it, mapErr := mapItem(ir)
		if mapErr != nil {
			return domain.FullExport{}, mapErr
		}
		tagIDs := tagsByItem[it.ID]
		if tagIDs == nil {
			tagIDs = []string{}
		}
		items = append(items, domain.ExportItem{
			ID:                 it.ID,
			URL:                it.URL,
			CanonicalKey:       it.CanonicalKey,
			Platform:           it.Platform,
			Kind:               it.Kind,
			ExternalID:         it.ExternalID,
			Title:              it.Title,
			OriginalTitle:      it.OriginalTitle,
			Note:               it.Note,
			FolderID:           it.FolderID,
			TagIDs:             tagIDs,
			ThumbnailPath:      it.ThumbnailPath,
			ThumbnailSourceURL: it.ThumbnailSourceURL,
			AISummary:          it.AISummary,
			Keywords:           it.Keywords,
			MetaJSON:           it.MetaJSON,
			CaptureChannel:     it.CaptureChannel,
			SourceCreatedAt:    it.SourceCreatedAt,
			ContentHash:        it.ContentHash,
			CreatedAt:          it.CreatedAt,
			UpdatedAt:          it.UpdatedAt,
			DeletedAt:          it.DeletedAt,
		})
	}

	slRows, err := q.ListAllSmartListsFull(ctx)
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("export smartlists: %w", err)
	}
	smartlists := make([]domain.ExportSmartList, 0, len(slRows))
	for _, sr := range slRows {
		createdAt, parseErr := parseTime(sr.CreatedAt)
		if parseErr != nil {
			return domain.FullExport{}, parseErr
		}
		updatedAt, parseErr := parseTime(sr.UpdatedAt)
		if parseErr != nil {
			return domain.FullExport{}, parseErr
		}
		smartlists = append(smartlists, domain.ExportSmartList{
			ID:           sr.ID,
			ParentID:     nullStringPtr(sr.ParentID),
			Name:         sr.Name,
			Icon:         sr.Icon,
			QueryASTJSON: sr.QueryAstJson,
			ViewMode:     sr.ViewMode,
			SortBy:       sr.SortBy,
			SortDir:      sr.SortDir,
			SortOrder:    sr.SortOrder,
			CreatedAt:    createdAt,
			UpdatedAt:    updatedAt,
		})
	}

	snapRows, err := q.ListAllStructureSnapshotsFull(ctx)
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("export structure_snapshots: %w", err)
	}
	snapshots := make([]domain.ExportStructureSnapshot, 0, len(snapRows))
	for _, snr := range snapRows {
		sn, mapErr := mapStructureSnapshot(snr)
		if mapErr != nil {
			return domain.FullExport{}, mapErr
		}
		snapshots = append(snapshots, domain.ExportStructureSnapshot(sn))
	}

	tombRows, err := q.ListAllTombstonesFull(ctx)
	if err != nil {
		return domain.FullExport{}, fmt.Errorf("export tombstones: %w", err)
	}
	tombstones := make([]domain.ExportTombstone, 0, len(tombRows))
	for _, tr := range tombRows {
		tb, mapErr := mapTombstone(tr)
		if mapErr != nil {
			return domain.FullExport{}, mapErr
		}
		tombstones = append(tombstones, domain.ExportTombstone(tb))
	}

	var startPage *domain.StartPageConfig
	if spRow, err := q.GetAppSetting(ctx, domain.StartPageSettingKey); err == nil {
		if strings.TrimSpace(spRow.ValueJson) != "" {
			var sp domain.StartPageConfig
			if decErr := json.Unmarshal([]byte(spRow.ValueJson), &sp); decErr != nil {
				return domain.FullExport{}, fmt.Errorf("decode start_page_config for export: %w", decErr)
			}
			if ts, parseErr := parseTime(spRow.UpdatedAt); parseErr == nil && !ts.IsZero() {
				utc := ts.UTC()
				sp.UpdatedAt = &utc
			}
			startPage = &sp
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.FullExport{}, fmt.Errorf("read start_page_config: %w", err)
	}

	return domain.FullExport{
		SchemaVersion:      domain.FullExportSchemaVersion,
		StructureVersion:   structVer,
		Guide:              guide,
		Folders:            folders,
		Tags:               tags,
		Items:              items,
		SmartLists:         smartlists,
		StructureSnapshots: snapshots,
		Tombstones:         tombstones,
		StartPage:          startPage,
	}, nil
}

// RestoreFullData atomically restores a validated, topologically sorted FullExport into an empty library,
// preserving all original IDs/timestamps and rebuilding items_search + items_fts inside the same transaction.
// Returns domain.ErrConflict if any library table is non-empty.
func (s *Store) RestoreFullData(ctx context.Context, exp domain.FullExport, now time.Time) (domain.RestoreReport, error) {
	var report domain.RestoreReport
	err := s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		if err := ensureLibraryEmptyTx(ctx, q); err != nil {
			return err
		}

		// 1. Folders (parents before children).
		for _, f := range exp.Folders {
			isPrivate := int64(0)
			if f.IsPrivate {
				isPrivate = 1
			}
			if err := q.InsertFolder(ctx, sqlcgen.InsertFolderParams{
				ID:        f.ID,
				ParentID:  nullString(f.ParentID),
				Name:      f.Name,
				Icon:      f.Icon,
				SortOrder: f.SortOrder,
				IsPrivate: isPrivate,
				CreatedAt: formatTime(f.CreatedAt),
				UpdatedAt: formatTime(f.UpdatedAt),
			}); err != nil {
				return mapRestoreInsertErr("folder", f.ID, err)
			}
		}

		// 2. Tags (roots before children) + tag_aliases lookup table.
		for _, t := range exp.Tags {
			aliasesJSON, err := marshalAliases(t.Aliases)
			if err != nil {
				return err
			}
			if err := q.InsertTag(ctx, sqlcgen.InsertTagParams{
				ID:          t.ID,
				ParentID:    nullString(t.ParentID),
				Name:        t.Name,
				AliasesJson: aliasesJSON,
				Status:      string(t.Status),
				Description: t.Description,
				CreatedAt:   formatTime(t.CreatedAt),
				UpdatedAt:   formatTime(t.UpdatedAt),
			}); err != nil {
				return mapRestoreInsertErr("tag", t.ID, err)
			}
			if err := syncTagAliasesTx(ctx, q, t.ID, t.Aliases); err != nil {
				return err
			}
		}

		// 3. Items (active and trashed) + item_tags.
		trashedCount := 0
		for _, it := range exp.Items {
			metaJSON := strings.TrimSpace(it.MetaJSON)
			if metaJSON == "" {
				metaJSON = "{}"
			}
			if err := q.InsertItemFull(ctx, sqlcgen.InsertItemFullParams{
				ID:                 it.ID,
				Url:                it.URL,
				CanonicalKey:       it.CanonicalKey,
				Platform:           it.Platform,
				Kind:               string(it.Kind),
				ExternalID:         nullString(it.ExternalID),
				Title:              it.Title,
				OriginalTitle:      it.OriginalTitle,
				Note:               it.Note,
				FolderID:           nullString(it.FolderID),
				ThumbnailPath:      it.ThumbnailPath,
				ThumbnailSourceUrl: it.ThumbnailSourceURL,
				AiSummary:          it.AISummary,
				Keywords:           it.Keywords,
				MetaJson:           metaJSON,
				CaptureChannel:     string(it.CaptureChannel),
				SourceCreatedAt:    nullTimeString(it.SourceCreatedAt),
				ContentHash:        it.ContentHash,
				CreatedAt:          formatTime(it.CreatedAt),
				UpdatedAt:          formatTime(it.UpdatedAt),
				DeletedAt:          nullTimeString(it.DeletedAt),
			}); err != nil {
				return mapRestoreInsertErr("item", it.ID, err)
			}
			if it.DeletedAt != nil {
				trashedCount++
			}
			tagIDs := slices.Clone(it.TagIDs)
			slices.Sort(tagIDs)
			tagIDs = slices.Compact(tagIDs)
			tagLinkTS := formatTime(it.CreatedAt)
			for _, tagID := range tagIDs {
				if err := q.InsertItemTag(ctx, sqlcgen.InsertItemTagParams{
					ItemID:    it.ID,
					TagID:     tagID,
					CreatedAt: tagLinkTS,
				}); err != nil {
					return mapRestoreInsertErr("item_tag", it.ID+":"+tagID, err)
				}
			}
		}

		// 4. Tombstones.
		for _, tb := range exp.Tombstones {
			if err := q.InsertTombstone(ctx, sqlcgen.InsertTombstoneParams{
				ID:            tb.ID,
				CanonicalKey:  tb.CanonicalKey,
				Platform:      tb.Platform,
				ExternalID:    nullString(tb.ExternalID),
				TitleSnapshot: tb.TitleSnapshot,
				UrlSnapshot:   tb.URLSnapshot,
				DeletedAt:     formatTime(tb.DeletedAt),
			}); err != nil {
				return mapRestoreInsertErr("tombstone", tb.ID, err)
			}
		}

		// 5. StructureSnapshots.
		for _, sn := range exp.StructureSnapshots {
			if err := insertStructureSnapshotTx(ctx, q, domain.StructureSnapshot(sn)); err != nil {
				return mapRestoreInsertErr("structure_snapshot", sn.ID, err)
			}
		}

		// 6. SmartLists (parents before children).
		for _, sl := range exp.SmartLists {
			if err := q.InsertSmartList(ctx, sqlcgen.InsertSmartListParams{
				ID:           sl.ID,
				ParentID:     nullString(sl.ParentID),
				Name:         sl.Name,
				Icon:         sl.Icon,
				QueryAstJson: sl.QueryASTJSON,
				ViewMode:     sl.ViewMode,
				SortBy:       sl.SortBy,
				SortDir:      sl.SortDir,
				SortOrder:    sl.SortOrder,
				CreatedAt:    formatTime(sl.CreatedAt),
				UpdatedAt:    formatTime(sl.UpdatedAt),
			}); err != nil {
				return mapRestoreInsertErr("smartlist", sl.ID, err)
			}
		}

		// 7. Structure version & Guide.
		structVer := exp.StructureVersion
		if structVer < 1 {
			structVer = 1
		}
		if err := q.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
			Key:       "structure_version",
			ValueJson: strconv.FormatInt(structVer, 10),
			UpdatedAt: formatTime(now),
		}); err != nil {
			return fmt.Errorf("restore structure_version: %w", err)
		}

		guideRestored := false
		if exp.Guide.Markdown != "" || exp.Guide.UpdatedAt != nil {
			encoded, err := json.Marshal(exp.Guide.Markdown)
			if err != nil {
				return fmt.Errorf("encode restored guide: %w", err)
			}
			guideTS := now
			if exp.Guide.UpdatedAt != nil && !exp.Guide.UpdatedAt.IsZero() {
				guideTS = *exp.Guide.UpdatedAt
			}
			if err := q.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
				Key:       guideSettingKey,
				ValueJson: string(encoded),
				UpdatedAt: formatTime(guideTS),
			}); err != nil {
				return fmt.Errorf("restore guide_markdown: %w", err)
			}
			guideRestored = true
		}

		startPageRestored := false
		if exp.StartPage != nil {
			storedSP := *exp.StartPage
			spTS := now
			if storedSP.UpdatedAt != nil && !storedSP.UpdatedAt.IsZero() {
				spTS = storedSP.UpdatedAt.UTC()
			}
			storedSP.UpdatedAt = nil
			spRaw, err := json.Marshal(storedSP)
			if err != nil {
				return fmt.Errorf("encode restored start_page_config: %w", err)
			}
			if err := q.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
				Key:       domain.StartPageSettingKey,
				ValueJson: string(spRaw),
				UpdatedAt: formatTime(spTS),
			}); err != nil {
				return fmt.Errorf("restore start_page_config: %w", err)
			}
			startPageRestored = true
		}

		// 8. Rebuild materialized items_search and FTS5 trigram index inside the restore transaction.
		if err := q.DeleteAllItemSearch(ctx); err != nil {
			return fmt.Errorf("clear items_search before restore rebuild: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM items_fts"); err != nil {
			return fmt.Errorf("clear items_fts before restore rebuild: %w", err)
		}
		var indexed int64
		for _, it := range exp.Items {
			if err := syncItemSearchTx(ctx, tx, q, it.ID); err != nil {
				return err
			}
			indexed++
		}

		report = domain.RestoreReport{
			SchemaVersion:        exp.SchemaVersion,
			StructureVersion:     structVer,
			FoldersRestored:      len(exp.Folders),
			TagsRestored:         len(exp.Tags),
			ItemsRestored:        len(exp.Items),
			TrashedItemsRestored: trashedCount,
			SmartListsRestored:   len(exp.SmartLists),
			SnapshotsRestored:    len(exp.StructureSnapshots),
			TombstonesRestored:   len(exp.Tombstones),
			SearchIndexed:        indexed,
			GuideRestored:        guideRestored,
			StartPageRestored:    startPageRestored,
		}
		return nil
	})
	if err != nil {
		return domain.RestoreReport{}, err
	}
	return report, nil
}

// ListJobsByKind lists persisted jobs matching kind exactly, newest first.
func (s *Store) ListJobsByKind(ctx context.Context, kind string, limit, offset int) ([]domain.Job, int64, error) {
	total, err := s.readQ.CountJobsByKind(ctx, kind)
	if err != nil {
		return nil, 0, fmt.Errorf("count jobs by kind %q: %w", kind, err)
	}
	if total == 0 {
		return []domain.Job{}, 0, nil
	}
	rows, err := s.readQ.ListJobsByKind(ctx, sqlcgen.ListJobsByKindParams{
		Kind:   kind,
		Limit:  int64(limit),
		Offset: int64(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list jobs by kind %q: %w", kind, err)
	}
	out := make([]domain.Job, 0, len(rows))
	for _, r := range rows {
		j, mapErr := mapJob(r)
		if mapErr != nil {
			return nil, 0, mapErr
		}
		out = append(out, j)
	}
	return out, total, nil
}

// FindPendingJobByKind returns an active queued or running job of the given kind, if any.
func (s *Store) FindPendingJobByKind(ctx context.Context, kind string) (domain.Job, bool, error) {
	row, err := s.readQ.FindPendingJobByKind(ctx, kind)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Job{}, false, nil
		}
		return domain.Job{}, false, fmt.Errorf("find pending job by kind %q: %w", kind, err)
	}
	j, err := mapJob(row)
	if err != nil {
		return domain.Job{}, false, err
	}
	return j, true, nil
}

func ensureLibraryEmptyTx(ctx context.Context, q *sqlcgen.Queries) error {
	checks := []struct {
		name string
		fn   func(context.Context) (int64, error)
	}{
		{"items", q.CountAllItems},
		{"folders", q.CountAllFolders},
		{"tags", q.CountAllTags},
		{"tombstones", q.CountAllTombstones},
		{"structure_snapshots", q.CountStructureSnapshots},
		{"smartlists", q.CountAllSmartLists},
		{"pending_plans", q.CountPendingPlans},
	}
	for _, c := range checks {
		cnt, err := c.fn(ctx)
		if err != nil {
			return fmt.Errorf("check empty %s: %w", c.name, err)
		}
		if cnt > 0 {
			return fmt.Errorf("%w: library must be empty before restore (%s has %d rows)", domain.ErrConflict, c.name, cnt)
		}
	}
	return nil
}

func mapRestoreInsertErr(entity, id string, err error) error {
	if isUniqueConstraintErr(err) {
		return fmt.Errorf("%w: duplicate %s constraint for %s: %w", domain.ErrInvalidInput, entity, id, err)
	}
	if isForeignKeyConstraintErr(err) {
		return fmt.Errorf("%w: broken reference in %s %s: %w", domain.ErrInvalidInput, entity, id, err)
	}
	return fmt.Errorf("restore %s %s: %w", entity, id, err)
}
