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

const guideSettingKey = "guide_markdown"

// GetGuide reads the personal Markdown organization guide from app_settings.
func (s *Store) GetGuide(ctx context.Context) (domain.Guide, error) {
	row, err := s.readQ.GetAppSetting(ctx, guideSettingKey)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Guide{Markdown: ""}, nil
		}
		return domain.Guide{}, fmt.Errorf("get guide_markdown: %w", err)
	}
	md, err := decodeGuideValue(row.ValueJson)
	if err != nil {
		return domain.Guide{}, err
	}
	t, err := parseTime(row.UpdatedAt)
	if err != nil {
		return domain.Guide{}, err
	}
	return domain.Guide{
		Markdown:  md,
		UpdatedAt: &t,
	}, nil
}

// SaveGuide persists the personal Markdown organization guide to app_settings.
func (s *Store) SaveGuide(ctx context.Context, markdown string, updatedAt time.Time) (domain.Guide, error) {
	encoded, err := json.Marshal(markdown)
	if err != nil {
		return domain.Guide{}, fmt.Errorf("encode guide_markdown: %w", err)
	}
	if err := s.writeQ.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
		Key:       guideSettingKey,
		ValueJson: string(encoded),
		UpdatedAt: formatTime(updatedAt),
	}); err != nil {
		return domain.Guide{}, fmt.Errorf("save guide_markdown: %w", err)
	}
	ts := updatedAt.UTC()
	return domain.Guide{
		Markdown:  markdown,
		UpdatedAt: &ts,
	}, nil
}

// LoadStructureState returns a consistent read of Folders, Tags, active/all Item assignments,
// SmartLists, Guide, and current structure_version.
func (s *Store) LoadStructureState(ctx context.Context) (domain.StructureState, error) {
	tx, err := s.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.StructureState{}, fmt.Errorf("begin structure read tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()
	return loadStructureStateWithQ(ctx, sqlcgen.New(tx))
}

func loadStructureStateWithQ(ctx context.Context, q *sqlcgen.Queries) (domain.StructureState, error) {
	var ver int64 = 1
	if setting, err := q.GetAppSetting(ctx, "structure_version"); err == nil {
		parsed, parseErr := strconv.ParseInt(strings.TrimSpace(setting.ValueJson), 10, 64)
		if parseErr != nil {
			return domain.StructureState{}, fmt.Errorf("parse structure_version %q: %w", setting.ValueJson, parseErr)
		}
		ver = parsed
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.StructureState{}, fmt.Errorf("read structure_version: %w", err)
	}

	var guideMD string
	if guideRow, err := q.GetAppSetting(ctx, guideSettingKey); err == nil {
		guideMD, err = decodeGuideValue(guideRow.ValueJson)
		if err != nil {
			return domain.StructureState{}, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.StructureState{}, fmt.Errorf("read guide_markdown: %w", err)
	}

	folderRows, err := q.ListFolders(ctx)
	if err != nil {
		return domain.StructureState{}, fmt.Errorf("list folders: %w", err)
	}
	folders := make([]domain.Folder, 0, len(folderRows))
	for _, fr := range folderRows {
		f, err := mapFolder(fr)
		if err != nil {
			return domain.StructureState{}, err
		}
		folders = append(folders, f)
	}

	tagRows, err := q.ListTags(ctx)
	if err != nil {
		return domain.StructureState{}, fmt.Errorf("list tags: %w", err)
	}
	tags := make([]domain.Tag, 0, len(tagRows))
	for _, tr := range tagRows {
		t, err := mapTag(tr)
		if err != nil {
			return domain.StructureState{}, err
		}
		tags = append(tags, t)
	}

	activeRows, err := q.ListActiveItemSummaries(ctx)
	if err != nil {
		return domain.StructureState{}, fmt.Errorf("list active item summaries: %w", err)
	}
	activeItems := make([]domain.StructureItemSummary, 0, len(activeRows))
	for _, ar := range activeRows {
		createdAt, err := parseTime(ar.CreatedAt)
		if err != nil {
			return domain.StructureState{}, err
		}
		activeItems = append(activeItems, domain.StructureItemSummary{
			ID:        ar.ID,
			URL:       ar.Url,
			Platform:  ar.Platform,
			Kind:      domain.ItemKind(ar.Kind),
			Title:     ar.Title,
			FolderID:  nullStringPtr(ar.FolderID),
			AISummary: ar.AiSummary,
			HasNote:   strings.TrimSpace(ar.Note) != "",
			CreatedAt: createdAt,
		})
	}

	allRows, err := q.ListAllItemAssignments(ctx)
	if err != nil {
		return domain.StructureState{}, fmt.Errorf("list all item assignments: %w", err)
	}
	allItems := make([]domain.ItemAssignmentRow, 0, len(allRows))
	for _, r := range allRows {
		allItems = append(allItems, domain.ItemAssignmentRow{
			ID:        r.ID,
			Title:     r.Title,
			FolderID:  nullStringPtr(r.FolderID),
			IsTrashed: r.DeletedAt.Valid,
		})
	}

	itemTagRows, err := q.ListAllItemTags(ctx)
	if err != nil {
		return domain.StructureState{}, fmt.Errorf("list all item tags: %w", err)
	}
	itemTags := make(map[string][]string, len(allItems))
	for _, itr := range itemTagRows {
		itemTags[itr.ItemID] = append(itemTags[itr.ItemID], itr.TagID)
	}

	slRows, err := q.ListSmartLists(ctx)
	if err != nil {
		return domain.StructureState{}, fmt.Errorf("list smartlists: %w", err)
	}
	smartLists := make([]domain.SnapshotSmartList, 0, len(slRows))
	for _, sl := range slRows {
		smartLists = append(smartLists, domain.SnapshotSmartList{
			ID:           sl.ID,
			QueryASTJSON: sl.QueryAstJson,
		})
	}

	return domain.StructureState{
		StructureVersion: ver,
		GuideMarkdown:    guideMD,
		Folders:          folders,
		Tags:             tags,
		ActiveItems:      activeItems,
		AllItems:         allItems,
		ItemTags:         itemTags,
		SmartLists:       smartLists,
	}, nil
}

// InsertPendingPlan atomically supersedes any existing unapplied pending plans
// (marking them discarded) and persists the newly validated PendingPlan so at most
// one active pending draft exists at any time.
func (s *Store) InsertPendingPlan(ctx context.Context, plan domain.PendingPlan) error {
	diffBytes, err := json.Marshal(plan.Diff)
	if err != nil {
		return fmt.Errorf("marshal plan diff: %w", err)
	}
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		if _, err := q.DiscardAllPendingPlans(ctx); err != nil {
			return fmt.Errorf("supersede prior pending plans: %w", err)
		}
		if err := q.InsertPendingPlan(ctx, sqlcgen.InsertPendingPlanParams{
			ID:          plan.ID,
			Title:       plan.Title,
			Actor:       plan.Actor,
			Status:      string(plan.Status),
			BaseVersion: plan.BaseVersion,
			PlanYaml:    plan.PlanYAML,
			DiffJson:    string(diffBytes),
			SnapshotID:  nullString(plan.SnapshotID),
			CreatedAt:   formatTime(plan.CreatedAt),
			AppliedAt:   nullTimeString(plan.AppliedAt),
		}); err != nil {
			return fmt.Errorf("insert pending plan: %w", err)
		}
		return nil
	})
}

// GetPendingPlanByID retrieves one PendingPlan by ID.
func (s *Store) GetPendingPlanByID(ctx context.Context, id string) (domain.PendingPlan, error) {
	row, err := s.readQ.GetPendingPlanByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.PendingPlan{}, domain.ErrNotFound
		}
		return domain.PendingPlan{}, fmt.Errorf("get pending plan %s: %w", id, err)
	}
	return mapPendingPlan(row)
}

// ListPendingPlans lists PendingPlans optionally filtered by status.
func (s *Store) ListPendingPlans(ctx context.Context, status domain.PlanStatus, limit, offset int) ([]domain.PendingPlan, int64, error) {
	var (
		rows  []sqlcgen.PendingPlan
		total int64
		err   error
	)
	if status != "" {
		total, err = s.readQ.CountPendingPlansByStatus(ctx, string(status))
		if err != nil {
			return nil, 0, fmt.Errorf("count pending plans by status: %w", err)
		}
		rows, err = s.readQ.ListPendingPlansByStatus(ctx, sqlcgen.ListPendingPlansByStatusParams{
			Status: string(status),
			Limit:  int64(limit),
			Offset: int64(offset),
		})
	} else {
		total, err = s.readQ.CountPendingPlans(ctx)
		if err != nil {
			return nil, 0, fmt.Errorf("count pending plans: %w", err)
		}
		rows, err = s.readQ.ListPendingPlans(ctx, sqlcgen.ListPendingPlansParams{
			Limit:  int64(limit),
			Offset: int64(offset),
		})
	}
	if err != nil {
		return nil, 0, fmt.Errorf("list pending plans: %w", err)
	}
	out := make([]domain.PendingPlan, 0, len(rows))
	for _, r := range rows {
		p, err := mapPendingPlan(r)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, nil
}

// DiscardPendingPlan marks a pending plan as discarded.
func (s *Store) DiscardPendingPlan(ctx context.Context, id string) (domain.PendingPlan, error) {
	var discarded domain.PendingPlan
	err := s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		row, err := q.GetPendingPlanByID(ctx, id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("get plan before discard: %w", err)
		}
		if row.Status != string(domain.PlanStatusPending) {
			return fmt.Errorf("%w: plan %s is already %s", domain.ErrConflict, id, row.Status)
		}
		n, err := q.MarkPendingPlanDiscarded(ctx, id)
		if err != nil {
			return fmt.Errorf("discard plan: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: plan %s is no longer pending", domain.ErrConflict, id)
		}
		updated, err := q.GetPendingPlanByID(ctx, id)
		if err != nil {
			return fmt.Errorf("reload discarded plan: %w", err)
		}
		discarded, err = mapPendingPlan(updated)
		return err
	})
	if err != nil {
		return domain.PendingPlan{}, err
	}
	return discarded, nil
}

// InsertStructureSnapshot stores a StructureSnapshot (used for manual snapshots).
func (s *Store) InsertStructureSnapshot(ctx context.Context, snap domain.StructureSnapshot) error {
	return insertStructureSnapshotTx(ctx, s.writeQ, snap)
}

// GetStructureSnapshotByID loads a full StructureSnapshot including gzipped payload and Guide copy.
func (s *Store) GetStructureSnapshotByID(ctx context.Context, id string) (domain.StructureSnapshot, error) {
	row, err := s.readQ.GetStructureSnapshotByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.StructureSnapshot{}, domain.ErrNotFound
		}
		return domain.StructureSnapshot{}, fmt.Errorf("get structure snapshot %s: %w", id, err)
	}
	return mapStructureSnapshot(row)
}

// ListStructureSnapshots returns paginated StructureSnapshot metadata (without payload blobs).
func (s *Store) ListStructureSnapshots(ctx context.Context, limit, offset int) ([]domain.StructureSnapshot, int64, error) {
	total, err := s.readQ.CountStructureSnapshots(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count structure snapshots: %w", err)
	}
	rows, err := s.readQ.ListStructureSnapshots(ctx, sqlcgen.ListStructureSnapshotsParams{
		Limit:  int64(limit),
		Offset: int64(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list structure snapshots: %w", err)
	}
	out := make([]domain.StructureSnapshot, 0, len(rows))
	for _, r := range rows {
		createdAt, err := parseTime(r.CreatedAt)
		if err != nil {
			return nil, 0, err
		}
		var stats domain.SnapshotStats
		if strings.TrimSpace(r.StatsJson) != "" {
			if err := json.Unmarshal([]byte(r.StatsJson), &stats); err != nil {
				return nil, 0, fmt.Errorf("unmarshal snapshot stats for %s: %w", r.ID, err)
			}
		}
		out = append(out, domain.StructureSnapshot{
			ID:               r.ID,
			Label:            r.Label,
			Trigger:          domain.SnapshotTrigger(r.Trigger),
			PlanID:           nullStringPtr(r.PlanID),
			StructureVersion: r.StructureVer,
			Stats:            stats,
			CreatedAt:        createdAt,
		})
	}
	return out, total, nil
}

// ApplyStructurePlan executes plan validation, automatic pre-apply StructureSnapshot capture,
// folder/tag/item structure mutations, search index sync, plan status update, and structure_version
// increment inside one atomic BEGIN IMMEDIATE transaction.
func (s *Store) ApplyStructurePlan(
	ctx context.Context,
	planID string,
	now time.Time,
	prepare func(live domain.StructureState, plan domain.PendingPlan) (domain.StructureApplyMutation, error),
) (domain.ApplyPlanResult, error) {
	var result domain.ApplyPlanResult
	err := s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		planRow, err := q.GetPendingPlanByID(ctx, planID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load plan %s: %w", planID, err)
		}
		plan, err := mapPendingPlan(planRow)
		if err != nil {
			return err
		}
		live, err := loadStructureStateWithQ(ctx, q)
		if err != nil {
			return err
		}
		mutation, err := prepare(live, plan)
		if err != nil {
			return err
		}

		// 1. Capture pre-apply StructureSnapshot before mutating any structure table.
		if err := insertStructureSnapshotTx(ctx, q, mutation.PreSnapshot); err != nil {
			return err
		}

		ts := formatTime(now)

		// 2. Apply Folders (neutralize -> delete removed -> upsert top-down).
		if err := applyTargetFoldersTx(ctx, q, live.Folders, mutation.TargetFolders, ts); err != nil {
			return err
		}

		// 3. Apply Tags & Tag Merges (neutralize -> insert new -> merge item_tags & SmartLists -> delete removed -> update -> rebuild aliases).
		if err := applyTargetTagsTx(ctx, q, live.Tags, mutation.TargetTags, mutation.TagMerges, ts); err != nil {
			return err
		}

		// 4. Apply Item folder_id updates ONLY (never touches Note, title, or metadata).
		if err := applyItemFolderUpdatesTx(ctx, q, mutation.FolderUpdates, ts); err != nil {
			return err
		}

		// 5. Apply Item tag updates.
		if err := applyItemTagUpdatesTx(ctx, q, mutation.TagUpdates, ts); err != nil {
			return err
		}

		// 6. Sync hybrid search index for items whose tags or tag texts changed.
		if err := syncItemsSearchTx(ctx, tx, q, mutation.SearchSyncItems); err != nil {
			return err
		}

		// 7. Persist reconciled applied diff (without pending baseline IDs), mark plan applied, and bump structure_version.
		appliedDiff := mutation.AppliedDiff
		appliedDiff.BaselineItemIDs = nil
		appliedDiffBytes, err := json.Marshal(appliedDiff)
		if err != nil {
			return fmt.Errorf("marshal applied plan diff: %w", err)
		}
		n, err := q.MarkPendingPlanApplied(ctx, sqlcgen.MarkPendingPlanAppliedParams{
			SnapshotID: sql.NullString{String: mutation.PreSnapshot.ID, Valid: true},
			AppliedAt:  sql.NullString{String: ts, Valid: true},
			DiffJson:   string(appliedDiffBytes),
			ID:         planID,
		})
		if err != nil {
			return fmt.Errorf("mark plan applied: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: plan %s is no longer pending", domain.ErrConflict, planID)
		}

		newVer, err := bumpStructureVersionTx(ctx, q, now)
		if err != nil {
			return err
		}

		updatedPlanRow, err := q.GetPendingPlanByID(ctx, planID)
		if err != nil {
			return fmt.Errorf("reload applied plan: %w", err)
		}
		updatedPlan, err := mapPendingPlan(updatedPlanRow)
		if err != nil {
			return err
		}
		updatedPlan.CurrentStructureVersion = newVer

		result = domain.ApplyPlanResult{
			Plan:             updatedPlan,
			Snapshot:         mutation.PreSnapshot,
			StructureVersion: newVer,
			Warnings:         slices.Clone(appliedDiff.Warnings),
		}
		return nil
	})
	if err != nil {
		return domain.ApplyPlanResult{}, err
	}
	return result, nil
}

// RestoreStructureSnapshot captures an automatic pre_rollback snapshot and restores Folders,
// bilingual Tags, Item folder/tag assignments, and SmartList bindings inside one atomic
// transaction without ever touching Item Notes or content metadata.
func (s *Store) RestoreStructureSnapshot(
	ctx context.Context,
	snapshotID string,
	now time.Time,
	prepare func(live domain.StructureState, target domain.StructureSnapshot) (domain.StructureRestoreMutation, error),
) (preRollback domain.StructureSnapshot, restored domain.StructureSnapshot, newVer int64, err error) {
	err = s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		snapRow, err := q.GetStructureSnapshotByID(ctx, snapshotID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load snapshot %s: %w", snapshotID, err)
		}
		targetSnap, err := mapStructureSnapshot(snapRow)
		if err != nil {
			return err
		}
		live, err := loadStructureStateWithQ(ctx, q)
		if err != nil {
			return err
		}
		mutation, err := prepare(live, targetSnap)
		if err != nil {
			return err
		}

		// 1. Always capture a pre_rollback snapshot first so rollback itself is reversible.
		if err := insertStructureSnapshotTx(ctx, q, mutation.PreRollbackSnapshot); err != nil {
			return err
		}

		ts := formatTime(now)

		// 2. Restore Folders (never deletes Items; post-snapshot items in removed folders fall back to Inbox).
		if err := applyTargetFoldersTx(ctx, q, live.Folders, mutation.TargetFolders, ts); err != nil {
			return err
		}

		// 3. Restore Tags and aliases.
		if err := applyTargetTagsTx(ctx, q, live.Tags, mutation.TargetTags, nil, ts); err != nil {
			return err
		}

		// 4. Restore Item folder assignments ONLY (never touches Note or item metadata).
		if err := applyItemFolderUpdatesTx(ctx, q, mutation.FolderUpdates, ts); err != nil {
			return err
		}

		// 5. Restore Item tag assignments.
		if err := applyItemTagUpdatesTx(ctx, q, mutation.TagUpdates, ts); err != nil {
			return err
		}

		// 6. Restore SmartList query AST ID bindings for SmartLists that still exist.
		existingSL := make(map[string]struct{}, len(live.SmartLists))
		for _, sl := range live.SmartLists {
			existingSL[sl.ID] = struct{}{}
		}
		for _, sl := range mutation.SmartLists {
			if _, ok := existingSL[sl.ID]; !ok {
				continue
			}
			if err := q.UpdateSmartListQueryAST(ctx, sqlcgen.UpdateSmartListQueryASTParams{
				QueryAstJson: sl.QueryASTJSON,
				UpdatedAt:    ts,
				ID:           sl.ID,
			}); err != nil {
				return fmt.Errorf("restore smartlist %s: %w", sl.ID, err)
			}
		}

		// 7. Optionally restore Guide Markdown.
		if mutation.RestoreGuide {
			encoded, err := json.Marshal(mutation.GuideMarkdown)
			if err != nil {
				return fmt.Errorf("encode restored guide: %w", err)
			}
			if err := q.UpsertAppSetting(ctx, sqlcgen.UpsertAppSettingParams{
				Key:       guideSettingKey,
				ValueJson: string(encoded),
				UpdatedAt: ts,
			}); err != nil {
				return fmt.Errorf("restore guide_markdown: %w", err)
			}
		}

		// 8. Sync hybrid search index for affected items.
		if err := syncItemsSearchTx(ctx, tx, q, mutation.SearchSyncItems); err != nil {
			return err
		}

		// 9. Bump structure_version.
		ver, err := bumpStructureVersionTx(ctx, q, now)
		if err != nil {
			return err
		}

		preRollback = mutation.PreRollbackSnapshot
		restored = targetSnap
		newVer = ver
		return nil
	})
	return preRollback, restored, newVer, err
}

// BatchUpdateItemStructure atomically applies lightweight Folder/Tag updates across multiple Items
// without touching Note or any other Item content column.
func (s *Store) BatchUpdateItemStructure(ctx context.Context, now time.Time, mutation domain.BatchItemMutation) (int64, error) {
	var newVer int64
	err := s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		ts := formatTime(now)
		for _, tag := range mutation.NewTags {
			aliasesJSON, err := marshalAliases(tag.Aliases)
			if err != nil {
				return err
			}
			if err := ensureNoTagNameAliasCollisionTx(ctx, q, "", tag.Name, tag.Aliases); err != nil {
				return err
			}
			if err := q.InsertTag(ctx, sqlcgen.InsertTagParams{
				ID:          tag.ID,
				ParentID:    nullString(tag.ParentID),
				Name:        tag.Name,
				AliasesJson: aliasesJSON,
				Status:      string(tag.Status),
				Description: tag.Description,
				CreatedAt:   formatTime(tag.CreatedAt),
				UpdatedAt:   formatTime(tag.UpdatedAt),
			}); err != nil {
				if isUniqueConstraintErr(err) {
					return fmt.Errorf("%w: tag %q already exists", domain.ErrConflict, tag.Name)
				}
				return fmt.Errorf("insert batch draft tag %q: %w", tag.Name, err)
			}
			if err := syncTagAliasesTx(ctx, q, tag.ID, tag.Aliases); err != nil {
				return err
			}
		}

		if err := applyItemFolderUpdatesTx(ctx, q, mutation.FolderUpdates, ts); err != nil {
			return err
		}
		if err := applyItemTagUpdatesTx(ctx, q, mutation.TagUpdates, ts); err != nil {
			return err
		}
		if err := syncItemsSearchTx(ctx, tx, q, mutation.SearchSyncItems); err != nil {
			return err
		}

		if len(mutation.NewTags) > 0 || len(mutation.FolderUpdates) > 0 || len(mutation.TagUpdates) > 0 {
			ver, err := bumpStructureVersionTx(ctx, q, now)
			if err != nil {
				return err
			}
			newVer = ver
			return nil
		}

		setting, err := q.GetAppSetting(ctx, "structure_version")
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				newVer = 1
				return nil
			}
			return fmt.Errorf("read structure_version: %w", err)
		}
		parsed, err := strconv.ParseInt(strings.TrimSpace(setting.ValueJson), 10, 64)
		if err != nil {
			return fmt.Errorf("parse structure_version: %w", err)
		}
		newVer = parsed
		return nil
	})
	if err != nil {
		return 0, err
	}
	return newVer, nil
}

// ---------- Atomic transaction helpers ----------

func insertStructureSnapshotTx(ctx context.Context, q *sqlcgen.Queries, snap domain.StructureSnapshot) error {
	statsBytes, err := json.Marshal(snap.Stats)
	if err != nil {
		return fmt.Errorf("marshal snapshot stats: %w", err)
	}
	if err := q.InsertStructureSnapshot(ctx, sqlcgen.InsertStructureSnapshotParams{
		ID:            snap.ID,
		Label:         snap.Label,
		Trigger:       string(snap.Trigger),
		PlanID:        nullString(snap.PlanID),
		StructureVer:  snap.StructureVersion,
		GuideMarkdown: snap.GuideMarkdown,
		PayloadGzip:   snap.PayloadGzip,
		StatsJson:     string(statsBytes),
		CreatedAt:     formatTime(snap.CreatedAt),
	}); err != nil {
		return fmt.Errorf("insert structure snapshot: %w", err)
	}
	return nil
}

func applyTargetFoldersTx(ctx context.Context, q *sqlcgen.Queries, existing []domain.Folder, target []domain.Folder, ts string) error {
	existingByID := make(map[string]domain.Folder, len(existing))
	for _, f := range existing {
		existingByID[f.ID] = f
	}
	targetIDs := make(map[string]struct{}, len(target))
	for _, f := range target {
		targetIDs[f.ID] = struct{}{}
	}

	// Phase 1: Neutralize parent links and sibling names to prevent transient ON DELETE RESTRICT or UNIQUE collisions.
	if len(existing) > 0 {
		if err := q.NeutralizeAllFolders(ctx); err != nil {
			return fmt.Errorf("neutralize folders: %w", err)
		}
	}

	// Phase 2: Delete removed folders (items.folder_id has ON DELETE SET NULL for trashed/post-snapshot items).
	for _, f := range existing {
		if _, keep := targetIDs[f.ID]; keep {
			continue
		}
		if _, err := q.DeleteFolder(ctx, f.ID); err != nil {
			return fmt.Errorf("delete folder %s: %w", f.ID, err)
		}
	}

	// Phase 3: Upsert target folders in topological order (parents before children).
	for _, f := range target {
		isPrivate := int64(0)
		if f.IsPrivate {
			isPrivate = 1
		}
		if _, exists := existingByID[f.ID]; exists {
			if _, err := q.UpdateFolder(ctx, sqlcgen.UpdateFolderParams{
				ParentID:  nullString(f.ParentID),
				Name:      f.Name,
				Icon:      f.Icon,
				SortOrder: f.SortOrder,
				IsPrivate: isPrivate,
				UpdatedAt: ts,
				ID:        f.ID,
			}); err != nil {
				if isUniqueConstraintErr(err) {
					return fmt.Errorf("%w: sibling folder name collision for %q", domain.ErrConflict, f.Name)
				}
				return fmt.Errorf("update folder %s: %w", f.ID, err)
			}
			continue
		}
		createdAt := ts
		if !f.CreatedAt.IsZero() {
			createdAt = formatTime(f.CreatedAt)
		}
		updatedAt := ts
		if !f.UpdatedAt.IsZero() {
			updatedAt = formatTime(f.UpdatedAt)
		}
		if err := q.InsertFolder(ctx, sqlcgen.InsertFolderParams{
			ID:        f.ID,
			ParentID:  nullString(f.ParentID),
			Name:      f.Name,
			Icon:      f.Icon,
			SortOrder: f.SortOrder,
			IsPrivate: isPrivate,
			CreatedAt: createdAt,
			UpdatedAt: updatedAt,
		}); err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: sibling folder name collision for %q", domain.ErrConflict, f.Name)
			}
			return fmt.Errorf("insert folder %s: %w", f.ID, err)
		}
	}
	return nil
}

func applyTargetTagsTx(
	ctx context.Context,
	q *sqlcgen.Queries,
	existing []domain.Tag,
	target []domain.Tag,
	merges []domain.TagMergeInstruction,
	ts string,
) error {
	existingByID := make(map[string]domain.Tag, len(existing))
	for _, t := range existing {
		existingByID[t.ID] = t
	}
	targetIDs := make(map[string]struct{}, len(target))
	for _, t := range target {
		targetIDs[t.ID] = struct{}{}
	}

	// Phase 1: Clear aliases and neutralize existing tag names/parents to prevent transient collisions.
	if err := q.DeleteAllTagAliases(ctx); err != nil {
		return fmt.Errorf("clear all tag aliases: %w", err)
	}
	if len(existing) > 0 {
		if err := q.NeutralizeAllTags(ctx); err != nil {
			return fmt.Errorf("neutralize tags: %w", err)
		}
	}

	// Phase 2: Insert brand-new (or restored) tags with temporary unique name so merges can target them.
	for _, t := range target {
		if _, exists := existingByID[t.ID]; exists {
			continue
		}
		createdAt := ts
		if !t.CreatedAt.IsZero() {
			createdAt = formatTime(t.CreatedAt)
		}
		updatedAt := ts
		if !t.UpdatedAt.IsZero() {
			updatedAt = formatTime(t.UpdatedAt)
		}
		if err := q.InsertTag(ctx, sqlcgen.InsertTagParams{
			ID:          t.ID,
			ParentID:    sql.NullString{},
			Name:        "__mh_tmp_" + t.ID,
			AliasesJson: "[]",
			Status:      string(t.Status),
			Description: t.Description,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		}); err != nil {
			return fmt.Errorf("pre-insert tag %s: %w", t.ID, err)
		}
	}

	// Phase 3: Execute tag merges (migrate item_tags and cascade SmartList ID bindings).
	for _, m := range merges {
		if err := q.MergeItemTags(ctx, sqlcgen.MergeItemTagsParams{
			TargetTagID: m.IntoID,
			SourceTagID: m.FromID,
		}); err != nil {
			return fmt.Errorf("merge item_tags %s -> %s: %w", m.FromID, m.IntoID, err)
		}
		if err := q.DeleteItemTagsByTagID(ctx, m.FromID); err != nil {
			return fmt.Errorf("delete merged source item_tags %s: %w", m.FromID, err)
		}
		if err := replaceSmartListIDTx(ctx, q, "tag_id", m.FromID, m.IntoID, ts); err != nil {
			return err
		}
	}

	// Phase 4: Delete removed and merged-away tags.
	for _, t := range existing {
		if _, keep := targetIDs[t.ID]; keep {
			continue
		}
		if _, err := q.DeleteTag(ctx, t.ID); err != nil {
			return fmt.Errorf("delete tag %s: %w", t.ID, err)
		}
	}

	// Phase 5: Update all target tags (roots before children) with final metadata and rebuild aliases.
	for _, t := range target {
		aliasesJSON, err := marshalAliases(t.Aliases)
		if err != nil {
			return err
		}
		updatedAt := ts
		if !t.UpdatedAt.IsZero() && existingByID[t.ID].ID == "" {
			updatedAt = formatTime(t.UpdatedAt)
		}
		if _, err := q.UpdateTag(ctx, sqlcgen.UpdateTagParams{
			ParentID:    nullString(t.ParentID),
			Name:        t.Name,
			AliasesJson: aliasesJSON,
			Status:      string(t.Status),
			Description: t.Description,
			UpdatedAt:   updatedAt,
			ID:          t.ID,
		}); err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: duplicate tag name %q", domain.ErrConflict, t.Name)
			}
			return fmt.Errorf("finalize tag %s: %w", t.ID, err)
		}
		if err := syncTagAliasesTx(ctx, q, t.ID, t.Aliases); err != nil {
			return err
		}
	}
	return nil
}

func applyItemFolderUpdatesTx(ctx context.Context, q *sqlcgen.Queries, updates []domain.ItemFolderUpdate, ts string) error {
	for _, u := range updates {
		if _, err := q.UpdateItemFolderOnly(ctx, sqlcgen.UpdateItemFolderOnlyParams{
			FolderID:  nullString(u.FolderID),
			UpdatedAt: ts,
			ID:        u.ItemID,
		}); err != nil {
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: target folder not found for item %s", domain.ErrNotFound, u.ItemID)
			}
			return fmt.Errorf("update folder for item %s: %w", u.ItemID, err)
		}
	}
	return nil
}

func applyItemTagUpdatesTx(ctx context.Context, q *sqlcgen.Queries, updates []domain.ItemTagsUpdate, ts string) error {
	for _, u := range updates {
		if err := q.DeleteItemTagsByItemID(ctx, u.ItemID); err != nil {
			return fmt.Errorf("clear tags for item %s: %w", u.ItemID, err)
		}
		sorted := slices.Clone(u.TagIDs)
		slices.Sort(sorted)
		sorted = slices.Compact(sorted)
		for _, tagID := range sorted {
			if err := q.InsertItemTag(ctx, sqlcgen.InsertItemTagParams{
				ItemID:    u.ItemID,
				TagID:     tagID,
				CreatedAt: ts,
			}); err != nil {
				if isForeignKeyConstraintErr(err) {
					return fmt.Errorf("%w: tag %s not found for item %s", domain.ErrNotFound, tagID, u.ItemID)
				}
				return fmt.Errorf("insert tag %s for item %s: %w", tagID, u.ItemID, err)
			}
		}
	}
	return nil
}

// ---------- Mappers ----------

func decodeGuideValue(valueJSON string) (string, error) {
	trimmed := strings.TrimSpace(valueJSON)
	if trimmed == "" {
		return "", nil
	}
	var md string
	if err := json.Unmarshal([]byte(trimmed), &md); err != nil {
		return "", fmt.Errorf("unmarshal guide_markdown: %w", err)
	}
	return md, nil
}

func mapPendingPlan(row sqlcgen.PendingPlan) (domain.PendingPlan, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.PendingPlan{}, err
	}
	appliedAt, err := parseNullTime(row.AppliedAt)
	if err != nil {
		return domain.PendingPlan{}, err
	}
	var diff domain.PlanDiff
	if strings.TrimSpace(row.DiffJson) != "" {
		if err := json.Unmarshal([]byte(row.DiffJson), &diff); err != nil {
			return domain.PendingPlan{}, fmt.Errorf("unmarshal diff_json for plan %s: %w", row.ID, err)
		}
	}
	return domain.PendingPlan{
		ID:          row.ID,
		Title:       row.Title,
		Actor:       row.Actor,
		Status:      domain.PlanStatus(row.Status),
		BaseVersion: row.BaseVersion,
		PlanYAML:    row.PlanYaml,
		Diff:        diff,
		SnapshotID:  nullStringPtr(row.SnapshotID),
		PreviewPath: "/plans/" + row.ID,
		CreatedAt:   createdAt,
		AppliedAt:   appliedAt,
	}, nil
}

func mapStructureSnapshot(row sqlcgen.StructureSnapshot) (domain.StructureSnapshot, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.StructureSnapshot{}, err
	}
	var stats domain.SnapshotStats
	if strings.TrimSpace(row.StatsJson) != "" {
		if err := json.Unmarshal([]byte(row.StatsJson), &stats); err != nil {
			return domain.StructureSnapshot{}, fmt.Errorf("unmarshal stats_json for snapshot %s: %w", row.ID, err)
		}
	}
	return domain.StructureSnapshot{
		ID:               row.ID,
		Label:            row.Label,
		Trigger:          domain.SnapshotTrigger(row.Trigger),
		PlanID:           nullStringPtr(row.PlanID),
		StructureVersion: row.StructureVer,
		GuideMarkdown:    row.GuideMarkdown,
		PayloadGzip:      row.PayloadGzip,
		Stats:            stats,
		CreatedAt:        createdAt,
	}, nil
}
