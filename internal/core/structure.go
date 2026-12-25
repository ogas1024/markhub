package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	maxGuideMarkdownBytes = 512 << 10 // 512 KiB
	maxBatchItemsLimit    = 500
	defaultPlansLimit     = 50
	maxPlansLimit         = 200
)

// StructureStore is the persistence seam required by the Structure core module.
type StructureStore interface {
	GetStructureVersion(ctx context.Context) (int64, error)
	GetGuide(ctx context.Context) (domain.Guide, error)
	SaveGuide(ctx context.Context, markdown string, updatedAt time.Time) (domain.Guide, error)
	LoadStructureState(ctx context.Context) (domain.StructureState, error)

	InsertPendingPlan(ctx context.Context, plan domain.PendingPlan) error
	GetPendingPlanByID(ctx context.Context, id string) (domain.PendingPlan, error)
	ListPendingPlans(ctx context.Context, status domain.PlanStatus, limit, offset int) ([]domain.PendingPlan, int64, error)
	DiscardPendingPlan(ctx context.Context, id string) (domain.PendingPlan, error)

	InsertStructureSnapshot(ctx context.Context, snap domain.StructureSnapshot) error
	GetStructureSnapshotByID(ctx context.Context, id string) (domain.StructureSnapshot, error)
	ListStructureSnapshots(ctx context.Context, limit, offset int) ([]domain.StructureSnapshot, int64, error)

	ApplyStructurePlan(
		ctx context.Context,
		planID string,
		now time.Time,
		prepare func(live domain.StructureState, plan domain.PendingPlan) (domain.StructureApplyMutation, error),
	) (domain.ApplyPlanResult, error)

	RestoreStructureSnapshot(
		ctx context.Context,
		snapshotID string,
		now time.Time,
		prepare func(live domain.StructureState, target domain.StructureSnapshot) (domain.StructureRestoreMutation, error),
	) (preRollback domain.StructureSnapshot, restored domain.StructureSnapshot, newVer int64, err error)

	BatchUpdateItemStructure(ctx context.Context, now time.Time, mutation domain.BatchItemMutation) (int64, error)
}

// StructureOptions configures Structure dependencies.
type StructureOptions struct {
	Now func() time.Time
}

// Structure is the deep core module owning Guide, compact NDJSON digest export,
// structure.yaml export/validation/diff, PendingPlan lifecycle, automatic
// StructureSnapshot capture & rollback, and safe lightweight batch updates.
type Structure struct {
	store StructureStore
	now   func() time.Time
}

func NewStructure(store StructureStore, opts StructureOptions) *Structure {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Structure{
		store: store,
		now:   nowFn,
	}
}

// ---------- Guide ----------

func (s *Structure) GetGuide(ctx context.Context, principal domain.Principal) (domain.Guide, error) {
	if !principal.CanRead() {
		return domain.Guide{}, domain.ErrForbidden
	}
	return s.store.GetGuide(ctx)
}

func (s *Structure) UpdateGuide(ctx context.Context, principal domain.Principal, markdown string) (domain.Guide, error) {
	if !principal.CanWrite() {
		return domain.Guide{}, domain.ErrForbidden
	}
	if len(markdown) > maxGuideMarkdownBytes {
		return domain.Guide{}, fmt.Errorf("%w: guide markdown exceeds %d bytes", domain.ErrInvalidInput, maxGuideMarkdownBytes)
	}
	return s.store.SaveGuide(ctx, markdown, s.now())
}

// ---------- Compact NDJSON Digest Export ----------

func (s *Structure) ExportDigest(ctx context.Context, principal domain.Principal, filter domain.DigestFilter) ([]domain.DigestEntry, error) {
	if !principal.CanRead() {
		return nil, domain.ErrForbidden
	}
	if filter.Kind != "" && !filter.Kind.Valid() {
		return nil, fmt.Errorf("%w: invalid item kind %q", domain.ErrInvalidInput, filter.Kind)
	}
	filter.FolderID = strings.TrimSpace(filter.FolderID)
	filter.TagID = strings.TrimSpace(filter.TagID)
	filter.Platform = strings.ToLower(strings.TrimSpace(filter.Platform))

	if filter.FolderID != "" && filter.Inbox {
		return nil, fmt.Errorf("%w: folder_id and inbox cannot be combined", domain.ErrInvalidInput)
	}

	state, err := s.store.LoadStructureState(ctx)
	if err != nil {
		return nil, err
	}

	folderPaths := buildFolderPaths(state.Folders)

	// Build allowed folder set when filtering by folder_id (+ optional subtree).
	var allowedFolders map[string]struct{}
	if filter.FolderID != "" {
		folderExists := false
		childrenByParent := make(map[string][]string, len(state.Folders))
		for _, f := range state.Folders {
			if f.ID == filter.FolderID {
				folderExists = true
			}
			if f.ParentID != nil {
				childrenByParent[*f.ParentID] = append(childrenByParent[*f.ParentID], f.ID)
			}
		}
		if !folderExists {
			return nil, fmt.Errorf("%w: folder %q not found", domain.ErrNotFound, filter.FolderID)
		}
		allowedFolders = map[string]struct{}{filter.FolderID: {}}
		if filter.IncludeSubfolders {
			queue := []string{filter.FolderID}
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				for _, kid := range childrenByParent[cur] {
					if _, seen := allowedFolders[kid]; !seen {
						allowedFolders[kid] = struct{}{}
						queue = append(queue, kid)
					}
				}
			}
		}
	}

	// Build allowed tag set (with shallow 2-level parent rollup) when filtering by tag_id.
	tagNameByID := make(map[string]string, len(state.Tags))
	var allowedTags map[string]struct{}
	if filter.TagID != "" {
		tagExists := false
		for _, t := range state.Tags {
			if t.ID == filter.TagID {
				tagExists = true
			}
		}
		if !tagExists {
			return nil, fmt.Errorf("%w: tag %q not found", domain.ErrNotFound, filter.TagID)
		}
		allowedTags = map[string]struct{}{filter.TagID: {}}
		for _, t := range state.Tags {
			if t.ParentID != nil && *t.ParentID == filter.TagID {
				allowedTags[t.ID] = struct{}{}
			}
		}
	}
	for _, t := range state.Tags {
		tagNameByID[t.ID] = t.Name
	}

	entries := make([]domain.DigestEntry, 0, len(state.ActiveItems))
	for _, it := range state.ActiveItems {
		if filter.Inbox && it.FolderID != nil {
			continue
		}
		if allowedFolders != nil {
			if it.FolderID == nil {
				continue
			}
			if _, ok := allowedFolders[*it.FolderID]; !ok {
				continue
			}
		}
		if filter.Platform != "" && strings.ToLower(it.Platform) != filter.Platform {
			continue
		}
		if filter.Kind != "" && it.Kind != filter.Kind {
			continue
		}

		itemTagIDs := state.ItemTags[it.ID]
		if allowedTags != nil {
			matched := false
			for _, tid := range itemTagIDs {
				if _, ok := allowedTags[tid]; ok {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}

		tagNames := make([]string, 0, len(itemTagIDs))
		for _, tid := range itemTagIDs {
			if name, ok := tagNameByID[tid]; ok {
				tagNames = append(tagNames, name)
			}
		}
		slices.SortFunc(tagNames, func(a, b string) int {
			return strings.Compare(strings.ToLower(a), strings.ToLower(b))
		})

		folderPath := ""
		if it.FolderID != nil {
			folderPath = folderPaths[*it.FolderID]
		}

		entries = append(entries, domain.DigestEntry{
			ID:         it.ID,
			Title:      it.Title,
			URL:        it.URL,
			Platform:   it.Platform,
			Kind:       it.Kind,
			FolderID:   cloneStringPtr(it.FolderID),
			FolderPath: folderPath,
			Tags:       tagNames,
			AISummary:  it.AISummary,
			HasNote:    it.HasNote,
		})
	}
	return entries, nil
}

// ExportDigestNDJSON encodes the filtered library digest as newline-delimited JSON.
func (s *Structure) ExportDigestNDJSON(ctx context.Context, principal domain.Principal, filter domain.DigestFilter) ([]byte, int, error) {
	entries, err := s.ExportDigest(ctx, principal, filter)
	if err != nil {
		return nil, 0, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	for _, entry := range entries {
		if err := enc.Encode(entry); err != nil {
			return nil, 0, fmt.Errorf("encode digest line for %s: %w", entry.ID, err)
		}
	}
	return buf.Bytes(), len(entries), nil
}

// ---------- Structure YAML Export ----------

func (s *Structure) ExportStructureYAML(ctx context.Context, principal domain.Principal, includeItems bool) (domain.StructureExport, error) {
	if !principal.CanRead() {
		return domain.StructureExport{}, domain.ErrForbidden
	}
	state, err := s.store.LoadStructureState(ctx)
	if err != nil {
		return domain.StructureExport{}, err
	}
	yml, err := renderStructureYAML(state, includeItems)
	if err != nil {
		return domain.StructureExport{}, err
	}
	itemCount := 0
	if includeItems {
		itemCount = len(state.ActiveItems)
	}
	return domain.StructureExport{
		SchemaVersion:    domain.StructureSchemaVersion,
		StructureVersion: state.StructureVersion,
		YAML:             yml,
		FolderCount:      len(state.Folders),
		TagCount:         len(state.Tags),
		ItemCount:        itemCount,
	}, nil
}

// ---------- PendingPlan Lifecycle ----------

type ProposePlanInput struct {
	YAML  string
	Title string
}

type ListPlansInput struct {
	Status string
	Limit  int
	Offset int
}

type ListPlansResult struct {
	Plans                   []domain.PendingPlan
	Total                   int64
	Limit                   int
	Offset                  int
	CurrentStructureVersion int64
}

func (s *Structure) ProposePlan(ctx context.Context, principal domain.Principal, in ProposePlanInput) (domain.PendingPlan, error) {
	if !principal.CanWrite() {
		return domain.PendingPlan{}, domain.ErrForbidden
	}
	doc, err := parseStructureYAML(in.YAML)
	if err != nil {
		return domain.PendingPlan{}, err
	}
	live, err := s.store.LoadStructureState(ctx)
	if err != nil {
		return domain.PendingPlan{}, err
	}

	now := s.now()
	compiled, err := compileStructurePlan(live, doc, compilePlanOptions{
		GenerateRealIDs:    false,
		ReconcileMidFlight: false,
		Now:                now,
	})
	if err != nil {
		return domain.PendingPlan{}, err
	}

	baselineIDs := make([]string, 0, len(live.ActiveItems))
	for _, it := range live.ActiveItems {
		baselineIDs = append(baselineIDs, it.ID)
	}
	compiled.Diff.BaselineItemIDs = &baselineIDs

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = compiled.Intent
	}
	if title == "" {
		title = fmt.Sprintf("Structure plan (v%d)", live.StructureVersion)
	}
	if len(title) > 256 {
		title = title[:256]
	}

	actor := strings.TrimSpace(principal.Actor)
	if actor == "" {
		actor = "admin"
	}

	id := domain.NewID("pln")
	plan := domain.PendingPlan{
		ID:                      id,
		Title:                   title,
		Actor:                   actor,
		Status:                  domain.PlanStatusPending,
		BaseVersion:             compiled.BaseVersion,
		CurrentStructureVersion: live.StructureVersion,
		IsStale:                 false,
		PlanYAML:                in.YAML,
		Diff:                    compiled.Diff,
		PreviewPath:             "/plans/" + id,
		CreatedAt:               now,
	}
	if err := s.store.InsertPendingPlan(ctx, plan); err != nil {
		return domain.PendingPlan{}, err
	}
	return plan, nil
}

func (s *Structure) ListPlans(ctx context.Context, principal domain.Principal, in ListPlansInput) (ListPlansResult, error) {
	if !principal.CanRead() {
		return ListPlansResult{}, domain.ErrForbidden
	}
	status := domain.PlanStatus(strings.TrimSpace(in.Status))
	if status != "" && !status.Valid() {
		return ListPlansResult{}, fmt.Errorf("%w: invalid plan status %q", domain.ErrInvalidInput, in.Status)
	}
	limit := clampLimit(in.Limit, defaultPlansLimit, maxPlansLimit)
	offset := max(in.Offset, 0)

	curVer, err := s.store.GetStructureVersion(ctx)
	if err != nil {
		return ListPlansResult{}, err
	}
	plans, total, err := s.store.ListPendingPlans(ctx, status, limit, offset)
	if err != nil {
		return ListPlansResult{}, err
	}
	for i := range plans {
		plans[i].CurrentStructureVersion = curVer
		plans[i].IsStale = plans[i].Status == domain.PlanStatusPending && plans[i].BaseVersion != curVer
	}
	return ListPlansResult{
		Plans:                   plans,
		Total:                   total,
		Limit:                   limit,
		Offset:                  offset,
		CurrentStructureVersion: curVer,
	}, nil
}

func (s *Structure) GetPlan(ctx context.Context, principal domain.Principal, planID string) (domain.PendingPlan, error) {
	if !principal.CanRead() {
		return domain.PendingPlan{}, domain.ErrForbidden
	}
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return domain.PendingPlan{}, fmt.Errorf("%w: plan id is required", domain.ErrInvalidInput)
	}
	plan, err := s.store.GetPendingPlanByID(ctx, planID)
	if err != nil {
		return domain.PendingPlan{}, err
	}
	if plan.Status == domain.PlanStatusPending {
		live, err := s.store.LoadStructureState(ctx)
		if err != nil {
			return domain.PendingPlan{}, err
		}
		plan.CurrentStructureVersion = live.StructureVersion
		plan.IsStale = plan.BaseVersion != live.StructureVersion
		if !plan.IsStale {
			if doc, err := parseStructureYAML(plan.PlanYAML); err == nil {
				if compiled, err := compileStructurePlan(live, doc, compilePlanOptions{
					GenerateRealIDs:    false,
					ReconcileMidFlight: true,
					BaselineItemIDs:    plan.Diff.BaselineItemIDs,
					PlanCreatedAt:      plan.CreatedAt,
					Now:                s.now(),
				}); err == nil {
					compiled.Diff.BaselineItemIDs = plan.Diff.BaselineItemIDs
					plan.Diff = compiled.Diff
				}
			}
		}
		return plan, nil
	}

	curVer, err := s.store.GetStructureVersion(ctx)
	if err != nil {
		return domain.PendingPlan{}, err
	}
	plan.CurrentStructureVersion = curVer
	plan.IsStale = false
	return plan, nil
}

func (s *Structure) DiscardPlan(ctx context.Context, principal domain.Principal, planID string) (domain.PendingPlan, error) {
	if !principal.CanWrite() {
		return domain.PendingPlan{}, domain.ErrForbidden
	}
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return domain.PendingPlan{}, fmt.Errorf("%w: plan id is required", domain.ErrInvalidInput)
	}
	curVer, err := s.store.GetStructureVersion(ctx)
	if err != nil {
		return domain.PendingPlan{}, err
	}
	plan, err := s.store.DiscardPendingPlan(ctx, planID)
	if err != nil {
		return domain.PendingPlan{}, err
	}
	plan.CurrentStructureVersion = curVer
	plan.IsStale = false
	return plan, nil
}

func (s *Structure) ApplyPlan(ctx context.Context, principal domain.Principal, planID string) (domain.ApplyPlanResult, error) {
	if !principal.CanWrite() {
		return domain.ApplyPlanResult{}, domain.ErrForbidden
	}
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return domain.ApplyPlanResult{}, fmt.Errorf("%w: plan id is required", domain.ErrInvalidInput)
	}

	now := s.now()
	return s.store.ApplyStructurePlan(ctx, planID, now, func(live domain.StructureState, plan domain.PendingPlan) (domain.StructureApplyMutation, error) {
		if plan.Status != domain.PlanStatusPending {
			return domain.StructureApplyMutation{}, fmt.Errorf("%w: plan %s is already %s", domain.ErrConflict, plan.ID, plan.Status)
		}
		if plan.BaseVersion != live.StructureVersion {
			return domain.StructureApplyMutation{}, fmt.Errorf(
				"%w: plan base_version %d is stale (current structure_version is %d); re-export structure.yaml and propose a new plan",
				domain.ErrConflict, plan.BaseVersion, live.StructureVersion,
			)
		}

		doc, err := parseStructureYAML(plan.PlanYAML)
		if err != nil {
			return domain.StructureApplyMutation{}, err
		}
		compiled, err := compileStructurePlan(live, doc, compilePlanOptions{
			GenerateRealIDs:    true,
			ReconcileMidFlight: true,
			BaselineItemIDs:    plan.Diff.BaselineItemIDs,
			PlanCreatedAt:      plan.CreatedAt,
			Now:                now,
		})
		if err != nil {
			return domain.StructureApplyMutation{}, err
		}

		pid := plan.ID
		snapLabel := fmt.Sprintf("Before applying plan: %s", plan.Title)
		preSnap, err := buildSnapshotFromState(live, domain.SnapshotTriggerPlanApply, snapLabel, &pid, now)
		if err != nil {
			return domain.StructureApplyMutation{}, err
		}

		merges := make([]domain.TagMergeInstruction, 0, len(compiled.TagMerges))
		for _, m := range compiled.TagMerges {
			merges = append(merges, domain.TagMergeInstruction{
				FromID: m.FromTag.ID,
				IntoID: m.IntoID,
			})
		}

		return domain.StructureApplyMutation{
			PreSnapshot:     preSnap,
			TargetFolders:   compiled.TargetFolders,
			TargetTags:      compiled.TargetTags,
			TagMerges:       merges,
			FolderUpdates:   compiled.FolderUpdates,
			TagUpdates:      compiled.TagUpdates,
			SearchSyncItems: compiled.SearchSyncIDs,
			AppliedDiff:     compiled.Diff,
		}, nil
	})
}

// ---------- Structure Snapshots & Rollback ----------

type ListSnapshotsResult struct {
	Snapshots []domain.StructureSnapshot
	Total     int64
	Limit     int
	Offset    int
}

type RestoreSnapshotInput struct {
	Label        string
	RestoreGuide bool
}

func (s *Structure) CreateManualSnapshot(ctx context.Context, principal domain.Principal, label string) (domain.StructureSnapshot, error) {
	if !principal.CanWrite() {
		return domain.StructureSnapshot{}, domain.ErrForbidden
	}
	live, err := s.store.LoadStructureState(ctx)
	if err != nil {
		return domain.StructureSnapshot{}, err
	}
	now := s.now()
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		trimmed = fmt.Sprintf("Manual snapshot (v%d)", live.StructureVersion)
	}
	if len(trimmed) > 256 {
		trimmed = trimmed[:256]
	}
	snap, err := buildSnapshotFromState(live, domain.SnapshotTriggerManual, trimmed, nil, now)
	if err != nil {
		return domain.StructureSnapshot{}, err
	}
	if err := s.store.InsertStructureSnapshot(ctx, snap); err != nil {
		return domain.StructureSnapshot{}, err
	}
	return snap, nil
}

func (s *Structure) ListSnapshots(ctx context.Context, principal domain.Principal, limit, offset int) (ListSnapshotsResult, error) {
	if !principal.CanRead() {
		return ListSnapshotsResult{}, domain.ErrForbidden
	}
	limit = clampLimit(limit, defaultPlansLimit, maxPlansLimit)
	offset = max(offset, 0)
	snaps, total, err := s.store.ListStructureSnapshots(ctx, limit, offset)
	if err != nil {
		return ListSnapshotsResult{}, err
	}
	return ListSnapshotsResult{
		Snapshots: snaps,
		Total:     total,
		Limit:     limit,
		Offset:    offset,
	}, nil
}

func (s *Structure) GetSnapshot(ctx context.Context, principal domain.Principal, snapshotID string) (domain.StructureSnapshot, error) {
	if !principal.CanRead() {
		return domain.StructureSnapshot{}, domain.ErrForbidden
	}
	snapshotID = strings.TrimSpace(snapshotID)
	if snapshotID == "" {
		return domain.StructureSnapshot{}, fmt.Errorf("%w: snapshot id is required", domain.ErrInvalidInput)
	}
	return s.store.GetStructureSnapshotByID(ctx, snapshotID)
}

func (s *Structure) DiffSnapshot(ctx context.Context, principal domain.Principal, snapshotID string) (domain.SnapshotDiff, error) {
	if !principal.CanRead() {
		return domain.SnapshotDiff{}, domain.ErrForbidden
	}
	snapshotID = strings.TrimSpace(snapshotID)
	if snapshotID == "" {
		return domain.SnapshotDiff{}, fmt.Errorf("%w: snapshot id is required", domain.ErrInvalidInput)
	}
	snap, err := s.store.GetStructureSnapshotByID(ctx, snapshotID)
	if err != nil {
		return domain.SnapshotDiff{}, err
	}
	live, err := s.store.LoadStructureState(ctx)
	if err != nil {
		return domain.SnapshotDiff{}, err
	}
	computed, err := computeRestoreTransition(live, snap)
	if err != nil {
		return domain.SnapshotDiff{}, err
	}

	return domain.SnapshotDiff{
		Snapshot:                snap,
		CurrentStructureVersion: live.StructureVersion,
		GuideChanged:            live.GuideMarkdown != snap.GuideMarkdown,
		ItemsMissingCount:       computed.itemsMissing,
		ItemsAddedSinceCount:    computed.itemsAddedSince,
		Diff:                    computed.diff,
	}, nil
}

func (s *Structure) RestoreSnapshot(ctx context.Context, principal domain.Principal, snapshotID string, in RestoreSnapshotInput) (domain.RestoreSnapshotResult, error) {
	if !principal.CanWrite() {
		return domain.RestoreSnapshotResult{}, domain.ErrForbidden
	}
	snapshotID = strings.TrimSpace(snapshotID)
	if snapshotID == "" {
		return domain.RestoreSnapshotResult{}, fmt.Errorf("%w: snapshot id is required", domain.ErrInvalidInput)
	}

	now := s.now()
	var (
		computedSummary domain.PlanDiffSummary
		missingCount    int
		preservedCount  int
	)

	preRollback, restored, newVer, err := s.store.RestoreStructureSnapshot(ctx, snapshotID, now, func(live domain.StructureState, target domain.StructureSnapshot) (domain.StructureRestoreMutation, error) {
		computed, err := computeRestoreTransition(live, target)
		if err != nil {
			return domain.StructureRestoreMutation{}, err
		}
		computedSummary = computed.diff.Summary
		missingCount = computed.itemsMissing
		preservedCount = computed.itemsAddedSince

		preLabel := strings.TrimSpace(in.Label)
		if preLabel == "" {
			preLabel = fmt.Sprintf("Before restoring snapshot %s (v%d)", target.ID, target.StructureVersion)
		}
		if len(preLabel) > 256 {
			preLabel = preLabel[:256]
		}
		preSnap, err := buildSnapshotFromState(live, domain.SnapshotTriggerPreRollback, preLabel, nil, now)
		if err != nil {
			return domain.StructureRestoreMutation{}, err
		}

		return domain.StructureRestoreMutation{
			PreRollbackSnapshot: preSnap,
			TargetFolders:       computed.targetFolders,
			TargetTags:          computed.targetTags,
			FolderUpdates:       computed.folderUpdates,
			TagUpdates:          computed.tagUpdates,
			SmartLists:          computed.smartLists,
			RestoreGuide:        in.RestoreGuide,
			GuideMarkdown:       target.GuideMarkdown,
			SearchSyncItems:     computed.searchSyncIDs,
		}, nil
	})
	if err != nil {
		return domain.RestoreSnapshotResult{}, err
	}

	return domain.RestoreSnapshotResult{
		RestoredSnapshot:    restored,
		PreRollbackSnapshot: preRollback,
		StructureVersion:    newVer,
		Summary:             computedSummary,
		GuideRestored:       in.RestoreGuide,
		ItemsMissingCount:   missingCount,
		ItemsPreservedCount: preservedCount,
	}, nil
}

type restoreTransition struct {
	targetFolders   []domain.Folder
	targetTags      []domain.Tag
	folderUpdates   []domain.ItemFolderUpdate
	tagUpdates      []domain.ItemTagsUpdate
	smartLists      []domain.SnapshotSmartList
	searchSyncIDs   []string
	itemsMissing    int
	itemsAddedSince int
	diff            domain.PlanDiff
}

func computeRestoreTransition(live domain.StructureState, target domain.StructureSnapshot) (restoreTransition, error) {
	payload, err := decodeSnapshotPayload(target.PayloadGzip)
	if err != nil {
		return restoreTransition{}, err
	}

	targetFolders := snapshotFoldersToDomain(payload.Folders)
	targetTags := snapshotTagsToDomain(payload.Tags)

	targetFolderSet := make(map[string]struct{}, len(targetFolders))
	for _, f := range targetFolders {
		targetFolderSet[f.ID] = struct{}{}
	}
	targetTagByID := make(map[string]domain.Tag, len(targetTags))
	for _, t := range targetTags {
		targetTagByID[t.ID] = t
	}
	liveTagByID := make(map[string]domain.Tag, len(live.Tags))
	for _, t := range live.Tags {
		liveTagByID[t.ID] = t
	}

	snapItemByID := make(map[string]domain.SnapshotItemAssignment, len(payload.Items))
	for _, entry := range payload.Items {
		snapItemByID[entry.ItemID] = entry
	}
	liveAllByID := make(map[string]domain.ItemAssignmentRow, len(live.AllItems))
	for _, row := range live.AllItems {
		liveAllByID[row.ID] = row
	}

	itemsMissing := 0
	for _, entry := range payload.Items {
		if _, exists := liveAllByID[entry.ItemID]; !exists {
			itemsMissing++
		}
	}

	folderUpdates := make([]domain.ItemFolderUpdate, 0)
	tagUpdates := make([]domain.ItemTagsUpdate, 0)
	searchSyncSet := make(map[string]struct{})

	// Identify tags whose text changed or were restored so search index stays accurate.
	textChangedTagIDs := make(map[string]struct{})
	for _, nt := range targetTags {
		old, existed := liveTagByID[nt.ID]
		if !existed || old.Name != nt.Name || !slices.Equal(old.Aliases, nt.Aliases) {
			textChangedTagIDs[nt.ID] = struct{}{}
		}
	}

	// Compute mutations across all surviving items (active + trashed).
	finalFolderByItem := make(map[string]*string, len(live.AllItems))
	finalTagsByItem := make(map[string][]string, len(live.AllItems))
	itemsAddedSince := 0

	for _, row := range live.AllItems {
		curTags := sortedUniqueStrings(live.ItemTags[row.ID])
		snapEntry, inSnap := snapItemByID[row.ID]

		if inSnap {
			var desiredFolder *string
			if snapEntry.FolderID != nil {
				if _, ok := targetFolderSet[*snapEntry.FolderID]; ok {
					desiredFolder = cloneStringPtr(snapEntry.FolderID)
				}
			}
			desiredTags := make([]string, 0, len(snapEntry.TagIDs))
			for _, tid := range snapEntry.TagIDs {
				if _, ok := targetTagByID[tid]; ok {
					desiredTags = append(desiredTags, tid)
				}
			}
			desiredTags = sortedUniqueStrings(desiredTags)

			finalFolderByItem[row.ID] = desiredFolder
			finalTagsByItem[row.ID] = desiredTags

			if !equalStringPtr(row.FolderID, desiredFolder) {
				folderUpdates = append(folderUpdates, domain.ItemFolderUpdate{
					ItemID:   row.ID,
					FolderID: desiredFolder,
				})
			}
			if !slices.Equal(curTags, desiredTags) {
				tagUpdates = append(tagUpdates, domain.ItemTagsUpdate{
					ItemID: row.ID,
					TagIDs: desiredTags,
				})
				searchSyncSet[row.ID] = struct{}{}
			}
		} else {
			// Item created after snapshot: preserve its Note/metadata, keep folder/tags that still exist in snapshot.
			if !row.IsTrashed {
				itemsAddedSince++
			}
			var desiredFolder *string
			if row.FolderID != nil {
				if _, ok := targetFolderSet[*row.FolderID]; ok {
					desiredFolder = cloneStringPtr(row.FolderID)
				}
			}
			desiredTags := make([]string, 0, len(curTags))
			for _, tid := range curTags {
				if _, ok := targetTagByID[tid]; ok {
					desiredTags = append(desiredTags, tid)
				}
			}
			desiredTags = sortedUniqueStrings(desiredTags)

			finalFolderByItem[row.ID] = desiredFolder
			finalTagsByItem[row.ID] = desiredTags

			if !equalStringPtr(row.FolderID, desiredFolder) {
				folderUpdates = append(folderUpdates, domain.ItemFolderUpdate{
					ItemID:   row.ID,
					FolderID: desiredFolder,
				})
			}
			if !slices.Equal(curTags, desiredTags) {
				// Surviving tag removals cascade automatically on tag delete, but sync search index.
				searchSyncSet[row.ID] = struct{}{}
			}
		}

		for _, tid := range finalTagsByItem[row.ID] {
			if _, changed := textChangedTagIDs[tid]; changed {
				searchSyncSet[row.ID] = struct{}{}
				break
			}
		}
	}

	beforeItemFolder := make(map[string]*string, len(live.ActiveItems))
	afterItemFolder := make(map[string]*string, len(live.ActiveItems))
	beforeItemTags := make(map[string][]string, len(live.ActiveItems))
	afterItemTags := make(map[string][]string, len(live.ActiveItems))
	for _, it := range live.ActiveItems {
		beforeItemFolder[it.ID] = it.FolderID
		afterItemFolder[it.ID] = finalFolderByItem[it.ID]
		beforeItemTags[it.ID] = sortedUniqueStrings(live.ItemTags[it.ID])
		afterItemTags[it.ID] = finalTagsByItem[it.ID]
	}

	diff := computeStructureDiff(
		fmt.Sprintf("Restore snapshot %s (%s)", target.ID, target.Label),
		"full",
		live.Folders,
		targetFolders,
		live.Tags,
		targetTags,
		nil,
		live.ActiveItems,
		beforeItemFolder,
		afterItemFolder,
		beforeItemTags,
		afterItemTags,
	)

	return restoreTransition{
		targetFolders:   targetFolders,
		targetTags:      targetTags,
		folderUpdates:   folderUpdates,
		tagUpdates:      tagUpdates,
		smartLists:      payload.SmartLists,
		searchSyncIDs:   mapKeysSorted(searchSyncSet),
		itemsMissing:    itemsMissing,
		itemsAddedSince: itemsAddedSince,
		diff:            diff,
	}, nil
}

// ---------- Lightweight Batch Item Updates (No Note Overwrite / No Delete) ----------

type BatchUpdateItemsInput struct {
	ItemIDs         []string
	FolderIDSet     bool
	FolderID        *string
	SetTagsSet      bool
	SetTags         []string
	AddTags         []string
	RemoveTags      []string
	CreateDraftTags bool
	DryRun          bool
}

func (s *Structure) BatchUpdateItems(ctx context.Context, principal domain.Principal, in BatchUpdateItemsInput) (domain.BatchUpdateItemsResult, error) {
	if !principal.CanWrite() {
		return domain.BatchUpdateItemsResult{}, domain.ErrForbidden
	}

	// Validate & deduplicate item IDs preserving order.
	seenItems := make(map[string]struct{}, len(in.ItemIDs))
	itemIDs := make([]string, 0, len(in.ItemIDs))
	for _, raw := range in.ItemIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seenItems[id]; dup {
			continue
		}
		seenItems[id] = struct{}{}
		itemIDs = append(itemIDs, id)
	}
	if len(itemIDs) == 0 {
		return domain.BatchUpdateItemsResult{}, fmt.Errorf("%w: item_ids must contain at least one item id", domain.ErrInvalidInput)
	}
	if len(itemIDs) > maxBatchItemsLimit {
		return domain.BatchUpdateItemsResult{}, fmt.Errorf("%w: batch update supports at most %d items per call (use a structure.yaml plan for larger refactors)", domain.ErrInvalidInput, maxBatchItemsLimit)
	}

	hasTagOp := in.SetTagsSet || len(in.AddTags) > 0 || len(in.RemoveTags) > 0
	if !in.FolderIDSet && !hasTagOp {
		return domain.BatchUpdateItemsResult{}, fmt.Errorf("%w: specify folder_id, set_tags, add_tags, or remove_tags", domain.ErrInvalidInput)
	}
	if in.SetTagsSet && (len(in.AddTags) > 0 || len(in.RemoveTags) > 0) {
		return domain.BatchUpdateItemsResult{}, fmt.Errorf("%w: set_tags cannot be combined with add_tags or remove_tags", domain.ErrInvalidInput)
	}

	live, err := s.store.LoadStructureState(ctx)
	if err != nil {
		return domain.BatchUpdateItemsResult{}, err
	}

	activeByID := make(map[string]domain.StructureItemSummary, len(live.ActiveItems))
	for _, it := range live.ActiveItems {
		activeByID[it.ID] = it
	}
	allByID := make(map[string]domain.ItemAssignmentRow, len(live.AllItems))
	for _, row := range live.AllItems {
		allByID[row.ID] = row
	}
	for _, id := range itemIDs {
		if _, ok := activeByID[id]; !ok {
			if row, exists := allByID[id]; exists && row.IsTrashed {
				return domain.BatchUpdateItemsResult{}, fmt.Errorf("%w: item %s is in trash", domain.ErrConflict, id)
			}
			return domain.BatchUpdateItemsResult{}, fmt.Errorf("%w: item %s not found", domain.ErrNotFound, id)
		}
	}

	folderPaths := buildFolderPaths(live.Folders)
	var targetFolderID *string
	if in.FolderIDSet {
		targetFolderID = trimOptionalString(in.FolderID)
		if targetFolderID != nil {
			if _, ok := folderPaths[*targetFolderID]; !ok {
				return domain.BatchUpdateItemsResult{}, fmt.Errorf("%w: folder %s not found", domain.ErrNotFound, *targetFolderID)
			}
		}
	}

	// Build tag resolver (id -> name -> alias).
	tagByID := make(map[string]domain.Tag, len(live.Tags))
	tagByLowerName := make(map[string]domain.Tag, len(live.Tags))
	tagByLowerAlias := make(map[string]domain.Tag)
	for _, t := range live.Tags {
		tagByID[t.ID] = t
		tagByLowerName[strings.ToLower(t.Name)] = t
		for _, a := range t.Aliases {
			tagByLowerAlias[strings.ToLower(a)] = t
		}
	}

	now := s.now()
	newDraftTags := make([]domain.Tag, 0)
	newDraftByLowerName := make(map[string]domain.Tag)

	resolveTag := func(raw string, allowCreate bool) (domain.Tag, error) {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			return domain.Tag{}, fmt.Errorf("%w: empty tag reference", domain.ErrInvalidInput)
		}
		if t, ok := tagByID[ref]; ok {
			return t, nil
		}
		lower := strings.ToLower(ref)
		if t, ok := tagByLowerName[lower]; ok {
			return t, nil
		}
		if t, ok := tagByLowerAlias[lower]; ok {
			return t, nil
		}
		if t, ok := newDraftByLowerName[lower]; ok {
			return t, nil
		}
		if !allowCreate {
			return domain.Tag{}, fmt.Errorf("%w: tag %q not found (set create_draft_tags=true to auto-create Draft Tags)", domain.ErrInvalidInput, ref)
		}
		if utf8.RuneCountInString(ref) > 128 {
			return domain.Tag{}, fmt.Errorf("%w: tag name %q exceeds 128 characters", domain.ErrInvalidInput, ref)
		}
		draft := domain.Tag{
			ID:        domain.NewID("tag"),
			Name:      ref,
			Aliases:   []string{},
			Status:    domain.TagStatusDraft,
			CreatedAt: now,
			UpdatedAt: now,
		}
		newDraftTags = append(newDraftTags, draft)
		newDraftByLowerName[lower] = draft
		tagByID[draft.ID] = draft
		return draft, nil
	}

	var setTagIDs, addTagIDs, removeTagIDs []string
	if in.SetTagsSet {
		setTagIDs = make([]string, 0, len(in.SetTags))
		for _, raw := range in.SetTags {
			t, err := resolveTag(raw, in.CreateDraftTags)
			if err != nil {
				return domain.BatchUpdateItemsResult{}, err
			}
			setTagIDs = append(setTagIDs, t.ID)
		}
		setTagIDs = sortedUniqueStrings(setTagIDs)
	}
	for _, raw := range in.AddTags {
		t, err := resolveTag(raw, in.CreateDraftTags)
		if err != nil {
			return domain.BatchUpdateItemsResult{}, err
		}
		addTagIDs = append(addTagIDs, t.ID)
	}
	for _, raw := range in.RemoveTags {
		t, err := resolveTag(raw, false)
		if err != nil {
			return domain.BatchUpdateItemsResult{}, err
		}
		removeTagIDs = append(removeTagIDs, t.ID)
	}

	folderUpdates := make([]domain.ItemFolderUpdate, 0)
	tagUpdates := make([]domain.ItemTagsUpdate, 0)
	searchSyncIDs := make([]string, 0)
	changes := make([]domain.BatchItemChange, 0, len(itemIDs))
	itemsMoved := 0
	itemsRetagged := 0

	for _, id := range itemIDs {
		it := activeByID[id]
		curFolder := it.FolderID
		nextFolder := curFolder
		if in.FolderIDSet {
			nextFolder = targetFolderID
		}
		moved := !equalStringPtr(curFolder, nextFolder)

		curTags := sortedUniqueStrings(live.ItemTags[id])
		nextTags := curTags
		if in.SetTagsSet {
			nextTags = setTagIDs
		} else if len(addTagIDs) > 0 || len(removeTagIDs) > 0 {
			set := make(map[string]struct{}, len(curTags))
			for _, tid := range curTags {
				set[tid] = struct{}{}
			}
			for _, tid := range addTagIDs {
				set[tid] = struct{}{}
			}
			for _, tid := range removeTagIDs {
				delete(set, tid)
			}
			nextTags = mapKeysSorted(set)
		}
		retagged := !slices.Equal(curTags, nextTags)

		if !moved && !retagged {
			continue
		}
		if moved {
			itemsMoved++
			folderUpdates = append(folderUpdates, domain.ItemFolderUpdate{
				ItemID:   id,
				FolderID: nextFolder,
			})
		}
		if retagged {
			itemsRetagged++
			tagUpdates = append(tagUpdates, domain.ItemTagsUpdate{
				ItemID: id,
				TagIDs: nextTags,
			})
			searchSyncIDs = append(searchSyncIDs, id)
		}

		addedNames, removedNames := diffTagSetsToNames(curTags, nextTags, tagByID, tagByID)
		changes = append(changes, domain.BatchItemChange{
			ItemID:         id,
			Title:          it.Title,
			FromFolderID:   cloneStringPtr(curFolder),
			FromFolderPath: folderPathOrInbox(curFolder, folderPaths),
			ToFolderID:     cloneStringPtr(nextFolder),
			ToFolderPath:   folderPathOrInbox(nextFolder, folderPaths),
			AddedTags:      addedNames,
			RemovedTags:    removedNames,
		})
	}

	createdDraftNames := make([]string, 0, len(newDraftTags))
	for _, dt := range newDraftTags {
		createdDraftNames = append(createdDraftNames, dt.Name)
	}

	resultVer := live.StructureVersion
	if !in.DryRun && (len(newDraftTags) > 0 || len(folderUpdates) > 0 || len(tagUpdates) > 0) {
		newVer, err := s.store.BatchUpdateItemStructure(ctx, now, domain.BatchItemMutation{
			NewTags:         newDraftTags,
			FolderUpdates:   folderUpdates,
			TagUpdates:      tagUpdates,
			SearchSyncItems: searchSyncIDs,
		})
		if err != nil {
			return domain.BatchUpdateItemsResult{}, err
		}
		resultVer = newVer
	}

	return domain.BatchUpdateItemsResult{
		DryRun:           in.DryRun,
		MatchedCount:     len(itemIDs),
		UpdatedCount:     len(changes),
		ItemsMoved:       itemsMoved,
		ItemsRetagged:    itemsRetagged,
		CreatedDraftTags: createdDraftNames,
		StructureVersion: resultVer,
		Changes:          changes,
	}, nil
}

func clampLimit(val, def, maxVal int) int {
	if val <= 0 {
		return def
	}
	if val > maxVal {
		return maxVal
	}
	return val
}
