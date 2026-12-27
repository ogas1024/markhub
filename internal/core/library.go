package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

const (
	defaultDraftCountAlert    int64         = 10
	defaultDraftOverdueAfter  time.Duration = 14 * 24 * time.Hour
	defaultPageLimit                        = 50
	maxPageLimit                            = 200
	maxThumbnailUploadBytes   int64         = 10 << 20 // 10 MiB cap for manual/extension thumbnail uploads
	defaultTitleProbeTimeout  time.Duration = 4 * time.Second
	backgroundTitleProbeLimit time.Duration = 8 * time.Second
)

// LibraryStore is the persistence seam required by Library.
type LibraryStore interface {
	GetStructureVersion(ctx context.Context) (int64, error)

	// Folders
	ListFolders(ctx context.Context) ([]domain.Folder, error)
	GetFolderByID(ctx context.Context, id string) (domain.Folder, error)
	CountActiveItemsByFolder(ctx context.Context) (map[string]int64, error)
	CountInboxItems(ctx context.Context) (int64, error)
	CountTrashedItems(ctx context.Context) (int64, error)
	CreateFolder(ctx context.Context, folder domain.Folder) error
	UpdateFolder(ctx context.Context, folder domain.Folder) error
	ReorderFolders(ctx context.Context, updates []domain.FolderOrderUpdate, updatedAt time.Time) error
	DeleteFolder(ctx context.Context, id string, updatedAt time.Time) error
	MergeFolder(ctx context.Context, sourceID, targetID string, updatedAt time.Time) error

	// Bilingual Tags
	ListTags(ctx context.Context) ([]domain.Tag, error)
	GetTagByID(ctx context.Context, id string) (domain.Tag, error)
	FindTagByNameOrAlias(ctx context.Context, query string) (domain.Tag, error)
	CountChildTags(ctx context.Context, parentID string) (int64, error)
	CountActiveItemsByTag(ctx context.Context) (direct map[string]int64, rollup map[string]int64, err error)
	CreateTag(ctx context.Context, tag domain.Tag) error
	UpdateTag(ctx context.Context, tag domain.Tag) error
	DeleteTag(ctx context.Context, id string, updatedAt time.Time) error
	MergeTag(ctx context.Context, sourceID, targetID string, candidateAliases []string, reparentTo *string, updatedAt time.Time) (domain.Tag, error)

	// Items
	GetItemByID(ctx context.Context, id string) (domain.Item, error)
	FindActiveItemByDuplicateKey(ctx context.Context, platform, externalID, canonicalKey string) (domain.Item, error)
	SearchItems(ctx context.Context, filter domain.ItemFilter) ([]domain.Item, int64, error)
	ReindexSearch(ctx context.Context) (int64, error)
	CreateItem(ctx context.Context, item domain.Item, tagIDs []string, clearMatchingTombstone bool) error
	UpdateItem(ctx context.Context, item domain.Item, tagIDs []string, replaceTags bool) error
	UpdateItemThumbnail(ctx context.Context, itemID string, stored domain.StoredThumbnail, updatedAt time.Time) error
	BackfillItemTitleIfUnchanged(ctx context.Context, itemID, expectedTitle, newTitle string, updatedAt time.Time) (bool, error)
	SoftDeleteItem(ctx context.Context, id string, deletedAt time.Time) error
	RestoreItem(ctx context.Context, id string, restoredAt time.Time) error
	PurgeItemAndCreateTombstone(ctx context.Context, itemID string, tomb domain.Tombstone) (domain.Tombstone, error)
	ListActiveCanonicalKeys(ctx context.Context) ([]domain.CanonicalKeyEntry, error)
	ListAllItemsForReclassify(ctx context.Context) ([]domain.ItemClassificationRecord, error)
	UpdateItemClassification(ctx context.Context, rec domain.ItemClassificationRecord, updatedAt time.Time) error

	// Tombstones
	FindTombstone(ctx context.Context, platform, externalID, canonicalKey string) (domain.Tombstone, error)
	ListTombstones(ctx context.Context, platform string, limit, offset int) ([]domain.Tombstone, int64, error)
	DeleteTombstone(ctx context.Context, id string) error

	// SmartLists
	ListSmartListsFull(ctx context.Context) ([]domain.SmartList, error)
	GetSmartListByID(ctx context.Context, id string) (domain.SmartList, error)
	CreateSmartList(ctx context.Context, sl domain.SmartList) error
	UpdateSmartList(ctx context.Context, sl domain.SmartList) error
	DeleteSmartList(ctx context.Context, id string) error
	QuerySmartListItems(ctx context.Context, ast domain.SmartListNode, opts domain.SmartListQueryOptions, now time.Time) ([]domain.Item, int64, error)
	CountSmartListItems(ctx context.Context, ast domain.SmartListNode, now time.Time) (int64, error)
}

// ThumbnailService is the outbound cover-fetch, page-probe, and local WebP persistence seam for Library.
type ThumbnailService interface {
	FetchAndStore(ctx context.Context, itemID, sourceURL, platform string) (domain.StoredThumbnail, error)
	ProbeAndStore(ctx context.Context, itemID, pageURL, platform string) (domain.StoredThumbnail, error)
	SaveBytes(ctx context.Context, itemID string, raw []byte) (domain.StoredThumbnail, error)
	Read(ctx context.Context, relPath string) (domain.ThumbnailData, error)
	Delete(ctx context.Context, relPath string) error
}

// TitleProber extracts a webpage title from bounded HTML <head> metadata.
type TitleProber interface {
	ProbeTitle(ctx context.Context, pageURL string) (domain.ProbedTitle, error)
}

// JobEnqueuer submits asynchronous background jobs from Library write paths.
type JobEnqueuer interface {
	EnqueueThumbnail(ctx context.Context, payload domain.FetchThumbnailPayload) (string, error)
	EnqueueTitle(ctx context.Context, payload domain.FetchTitlePayload) (string, error)
}

// LibraryOptions configures Library dependencies and thresholds.
type LibraryOptions struct {
	Now               func() time.Time
	Normalizer        *urlnorm.Normalizer
	RedirectResolver  urlnorm.RedirectResolver
	Thumbnails        ThumbnailService
	TitleProber       TitleProber
	TitleProbeTimeout time.Duration
	Jobs              JobEnqueuer
	AIEnrich          AIEnrichScheduler
	DraftCountAlert   int64
	DraftOverdueAfter time.Duration
}

// Library is the deep core module owning Folders, bilingual Tags, Items,
// exact URL deduplication, hybrid search highlighting, local thumbnails, Trash,
// Tombstones, and full-library URL reclassification.
type Library struct {
	store             LibraryStore
	norm              *urlnorm.Normalizer
	resolver          urlnorm.RedirectResolver
	thumbs            ThumbnailService
	titleProber       TitleProber
	titleProbeTimeout time.Duration
	jobs              JobEnqueuer
	aiEnrich          AIEnrichScheduler
	now               func() time.Time
	draftCountAlert   int64
	draftOverdueAfter time.Duration
}

func NewLibrary(store LibraryStore, opts LibraryOptions) *Library {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	norm := opts.Normalizer
	if norm == nil {
		norm = urlnorm.MustDefault()
	}
	draftAlert := opts.DraftCountAlert
	if draftAlert <= 0 {
		draftAlert = defaultDraftCountAlert
	}
	draftOverdue := opts.DraftOverdueAfter
	if draftOverdue <= 0 {
		draftOverdue = defaultDraftOverdueAfter
	}
	titleTimeout := opts.TitleProbeTimeout
	if titleTimeout <= 0 {
		titleTimeout = defaultTitleProbeTimeout
	}
	return &Library{
		store:             store,
		norm:              norm,
		resolver:          opts.RedirectResolver,
		thumbs:            opts.Thumbnails,
		titleProber:       opts.TitleProber,
		titleProbeTimeout: titleTimeout,
		jobs:              opts.Jobs,
		aiEnrich:          opts.AIEnrich,
		now:               nowFn,
		draftCountAlert:   draftAlert,
		draftOverdueAfter: draftOverdue,
	}
}

// ---------- Folders ----------

type CreateFolderInput struct {
	ParentID  *string
	Name      string
	Icon      string
	SortOrder int64
	IsPrivate bool
}

type UpdateFolderInput struct {
	ParentIDSet bool
	ParentID    *string
	Name        *string
	Icon        *string
	SortOrder   *int64
	IsPrivate   *bool
}

type ReorderFoldersInput struct {
	ParentID   *string
	OrderedIDs []string
}

func (l *Library) GetFolderTree(ctx context.Context, principal domain.Principal) (domain.FolderTreeResponse, error) {
	if !principal.CanRead() {
		return domain.FolderTreeResponse{}, domain.ErrForbidden
	}
	ver, err := l.store.GetStructureVersion(ctx)
	if err != nil {
		return domain.FolderTreeResponse{}, err
	}
	folders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.FolderTreeResponse{}, err
	}
	directCounts, err := l.store.CountActiveItemsByFolder(ctx)
	if err != nil {
		return domain.FolderTreeResponse{}, err
	}
	inboxCount, err := l.store.CountInboxItems(ctx)
	if err != nil {
		return domain.FolderTreeResponse{}, err
	}
	trashCount, err := l.store.CountTrashedItems(ctx)
	if err != nil {
		return domain.FolderTreeResponse{}, err
	}

	childrenByParent := make(map[string][]domain.Folder, len(folders))
	for _, f := range folders {
		parentKey := ""
		if f.ParentID != nil {
			parentKey = *f.ParentID
		}
		childrenByParent[parentKey] = append(childrenByParent[parentKey], f)
	}

	subtreeCounts := make(map[string]int64, len(folders))
	var buildNodes func(parentKey string) []domain.FolderTreeNode
	buildNodes = func(parentKey string) []domain.FolderTreeNode {
		kids := childrenByParent[parentKey]
		nodes := make([]domain.FolderTreeNode, 0, len(kids))
		for _, f := range kids {
			childNodes := buildNodes(f.ID)
			subTotal := directCounts[f.ID]
			for _, cn := range childNodes {
				subTotal += cn.SubtreeItemCount
			}
			subtreeCounts[f.ID] = subTotal
			nodes = append(nodes, domain.FolderTreeNode{
				FolderSummary: domain.FolderSummary{
					Folder:           f,
					ItemCount:        directCounts[f.ID],
					SubtreeItemCount: subTotal,
				},
				Children: childNodes,
			})
		}
		return nodes
	}

	tree := buildNodes("")
	flat := make([]domain.FolderSummary, 0, len(folders))
	for _, f := range folders {
		flat = append(flat, domain.FolderSummary{
			Folder:           f,
			ItemCount:        directCounts[f.ID],
			SubtreeItemCount: subtreeCounts[f.ID],
		})
	}

	return domain.FolderTreeResponse{
		StructureVersion: ver,
		InboxCount:       inboxCount,
		TrashCount:       trashCount,
		Folders:          flat,
		Tree:             tree,
	}, nil
}

func (l *Library) CreateFolder(ctx context.Context, principal domain.Principal, in CreateFolderInput) (domain.Folder, error) {
	if !principal.CanWrite() {
		return domain.Folder{}, domain.ErrForbidden
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 128 {
		return domain.Folder{}, fmt.Errorf("%w: folder name must be 1..128 characters", domain.ErrInvalidInput)
	}
	parentID := trimOptionalString(in.ParentID)
	if parentID != nil {
		if _, err := l.store.GetFolderByID(ctx, *parentID); err != nil {
			return domain.Folder{}, err
		}
	}

	now := l.now()
	folder := domain.Folder{
		ID:        domain.NewID("fld"),
		ParentID:  parentID,
		Name:      name,
		Icon:      strings.TrimSpace(in.Icon),
		SortOrder: in.SortOrder,
		IsPrivate: in.IsPrivate,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := l.store.CreateFolder(ctx, folder); err != nil {
		return domain.Folder{}, err
	}
	return folder, nil
}

func (l *Library) UpdateFolder(ctx context.Context, principal domain.Principal, folderID string, in UpdateFolderInput) (domain.Folder, error) {
	if !principal.CanWrite() {
		return domain.Folder{}, domain.ErrForbidden
	}
	folderID = strings.TrimSpace(folderID)
	folder, err := l.store.GetFolderByID(ctx, folderID)
	if err != nil {
		return domain.Folder{}, err
	}

	if in.ParentIDSet {
		newParent := trimOptionalString(in.ParentID)
		if newParent != nil {
			if *newParent == folder.ID {
				return domain.Folder{}, fmt.Errorf("%w: folder cannot be its own parent", domain.ErrInvalidInput)
			}
			allFolders, err := l.store.ListFolders(ctx)
			if err != nil {
				return domain.Folder{}, err
			}
			byID := make(map[string]domain.Folder, len(allFolders))
			for _, f := range allFolders {
				byID[f.ID] = f
			}
			if _, ok := byID[*newParent]; !ok {
				return domain.Folder{}, fmt.Errorf("%w: parent folder not found", domain.ErrNotFound)
			}
			if isFolderDescendant(byID, folder.ID, *newParent) {
				return domain.Folder{}, fmt.Errorf("%w: cannot move folder into its own descendant", domain.ErrInvalidInput)
			}
		}
		folder.ParentID = newParent
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 128 {
			return domain.Folder{}, fmt.Errorf("%w: folder name must be 1..128 characters", domain.ErrInvalidInput)
		}
		folder.Name = name
	}
	if in.Icon != nil {
		folder.Icon = strings.TrimSpace(*in.Icon)
	}
	if in.SortOrder != nil {
		folder.SortOrder = *in.SortOrder
	}
	if in.IsPrivate != nil {
		folder.IsPrivate = *in.IsPrivate
	}

	folder.UpdatedAt = l.now()
	if err := l.store.UpdateFolder(ctx, folder); err != nil {
		return domain.Folder{}, err
	}
	return folder, nil
}

// ReorderFolders atomically moves/reparents and reorders sibling Folders under target ParentID
// in a single transaction, normalizing sort_order (0, 1, 2, ...) and bumping structure_version once.
func (l *Library) ReorderFolders(ctx context.Context, principal domain.Principal, in ReorderFoldersInput) (domain.FolderTreeResponse, error) {
	if !principal.CanWrite() {
		return domain.FolderTreeResponse{}, domain.ErrForbidden
	}
	if len(in.OrderedIDs) == 0 {
		return domain.FolderTreeResponse{}, fmt.Errorf("%w: ordered_ids must contain at least one folder id", domain.ErrInvalidInput)
	}

	targetParentID := trimOptionalString(in.ParentID)
	orderedIDs := make([]string, 0, len(in.OrderedIDs))
	seenIDs := make(map[string]struct{}, len(in.OrderedIDs))
	for _, rawID := range in.OrderedIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return domain.FolderTreeResponse{}, fmt.Errorf("%w: ordered_ids cannot contain empty folder ids", domain.ErrInvalidInput)
		}
		if _, dup := seenIDs[id]; dup {
			return domain.FolderTreeResponse{}, fmt.Errorf("%w: duplicate folder id %q in ordered_ids", domain.ErrInvalidInput, id)
		}
		seenIDs[id] = struct{}{}
		orderedIDs = append(orderedIDs, id)
	}

	allFolders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.FolderTreeResponse{}, err
	}
	byID := make(map[string]domain.Folder, len(allFolders))
	for _, f := range allFolders {
		byID[f.ID] = f
	}

	if targetParentID != nil {
		if _, ok := byID[*targetParentID]; !ok {
			return domain.FolderTreeResponse{}, fmt.Errorf("%w: parent folder not found", domain.ErrNotFound)
		}
	}

	for _, id := range orderedIDs {
		if _, ok := byID[id]; !ok {
			return domain.FolderTreeResponse{}, fmt.Errorf("%w: folder %q not found", domain.ErrNotFound, id)
		}
		if targetParentID != nil {
			if id == *targetParentID {
				return domain.FolderTreeResponse{}, fmt.Errorf("%w: folder cannot be its own parent", domain.ErrInvalidInput)
			}
			if isFolderDescendant(byID, id, *targetParentID) {
				return domain.FolderTreeResponse{}, fmt.Errorf("%w: cannot move folder into its own descendant", domain.ErrInvalidInput)
			}
		}
	}

	// Build final sibling list: explicitly ordered folders first, followed by any
	// existing children of targetParentID that were not listed (preserving relative order).
	finalOrder := make([]string, 0, len(orderedIDs))
	finalOrder = append(finalOrder, orderedIDs...)
	for _, f := range allFolders {
		if !sameOptionalString(f.ParentID, targetParentID) {
			continue
		}
		if _, listed := seenIDs[f.ID]; listed {
			continue
		}
		finalOrder = append(finalOrder, f.ID)
	}

	// Validate sibling name uniqueness across all resulting siblings under targetParentID.
	seenNames := make(map[string]struct{}, len(finalOrder))
	updates := make([]domain.FolderOrderUpdate, 0, len(finalOrder))
	changed := false
	for idx, id := range finalOrder {
		f := byID[id]
		if _, dup := seenNames[f.Name]; dup {
			return domain.FolderTreeResponse{}, fmt.Errorf("%w: sibling folder with name %q already exists", domain.ErrConflict, f.Name)
		}
		seenNames[f.Name] = struct{}{}

		nextOrder := int64(idx)
		if !sameOptionalString(f.ParentID, targetParentID) || f.SortOrder != nextOrder {
			changed = true
		}
		updates = append(updates, domain.FolderOrderUpdate{
			ID:        id,
			ParentID:  targetParentID,
			SortOrder: nextOrder,
		})
	}

	if changed {
		if err := l.store.ReorderFolders(ctx, updates, l.now()); err != nil {
			return domain.FolderTreeResponse{}, err
		}
	}
	return l.GetFolderTree(ctx, principal)
}

func sameOptionalString(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (l *Library) DeleteFolder(ctx context.Context, principal domain.Principal, folderID string) error {
	if !principal.CanWrite() {
		return domain.ErrForbidden
	}
	return l.store.DeleteFolder(ctx, strings.TrimSpace(folderID), l.now())
}

func (l *Library) MergeFolder(ctx context.Context, principal domain.Principal, sourceID, targetID string) (domain.Folder, error) {
	if !principal.CanWrite() {
		return domain.Folder{}, domain.ErrForbidden
	}
	sourceID = strings.TrimSpace(sourceID)
	targetID = strings.TrimSpace(targetID)
	if sourceID == "" || targetID == "" {
		return domain.Folder{}, fmt.Errorf("%w: source and target folder ids are required", domain.ErrInvalidInput)
	}
	if sourceID == targetID {
		return domain.Folder{}, fmt.Errorf("%w: cannot merge folder into itself", domain.ErrInvalidInput)
	}

	allFolders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.Folder{}, err
	}
	byID := make(map[string]domain.Folder, len(allFolders))
	for _, f := range allFolders {
		byID[f.ID] = f
	}
	if _, ok := byID[sourceID]; !ok {
		return domain.Folder{}, domain.ErrNotFound
	}
	if _, ok := byID[targetID]; !ok {
		return domain.Folder{}, domain.ErrNotFound
	}
	if isFolderDescendant(byID, sourceID, targetID) {
		return domain.Folder{}, fmt.Errorf("%w: cannot merge folder into its own descendant", domain.ErrInvalidInput)
	}

	if err := l.store.MergeFolder(ctx, sourceID, targetID, l.now()); err != nil {
		return domain.Folder{}, err
	}
	return l.store.GetFolderByID(ctx, targetID)
}

func isFolderDescendant(byID map[string]domain.Folder, ancestorID, candidateID string) bool {
	seen := make(map[string]struct{})
	cur := candidateID
	for cur != "" {
		if cur == ancestorID {
			return true
		}
		if _, visited := seen[cur]; visited {
			return false
		}
		seen[cur] = struct{}{}
		f, ok := byID[cur]
		if !ok || f.ParentID == nil {
			return false
		}
		cur = *f.ParentID
	}
	return false
}

// ---------- Tags ----------

type ListTagsInput struct {
	Query  string
	Status string
}

type CreateTagInput struct {
	ParentID    *string
	Name        string
	Aliases     []string
	Status      domain.TagStatus
	Description string
}

type UpdateTagInput struct {
	ParentIDSet        bool
	ParentID           *string
	Name               *string
	KeepOldNameAsAlias bool
	Aliases            []string
	AliasesSet         bool
	AddAliases         []string
	RemoveAliases      []string
	PromoteAlias       *string
	Status             *domain.TagStatus
	Description        *string
}

type MergeTagInput struct {
	TargetTagID string
	AddAsAlias  bool
}

func (l *Library) ListTags(ctx context.Context, principal domain.Principal, in ListTagsInput) (domain.TagListResult, error) {
	if !principal.CanRead() {
		return domain.TagListResult{}, domain.ErrForbidden
	}
	statusFilter := strings.TrimSpace(in.Status)
	if statusFilter != "" && !domain.TagStatus(statusFilter).Valid() {
		return domain.TagListResult{}, fmt.Errorf("%w: invalid tag status %q", domain.ErrInvalidInput, statusFilter)
	}

	tags, err := l.store.ListTags(ctx)
	if err != nil {
		return domain.TagListResult{}, err
	}
	directCounts, rollupCounts, err := l.store.CountActiveItemsByTag(ctx)
	if err != nil {
		return domain.TagListResult{}, err
	}

	now := l.now()
	stats := computeDraftStats(tags, now, l.draftCountAlert, l.draftOverdueAfter)

	query := strings.ToLower(strings.TrimSpace(in.Query))

	type scoredTag struct {
		summary domain.TagSummary
		tier    int
		quality int
	}
	scored := make([]scoredTag, 0, len(tags))

	for _, t := range tags {
		if statusFilter != "" && string(t.Status) != statusFilter {
			continue
		}
		summary := domain.TagSummary{
			Tag:            t,
			ItemCount:      directCounts[t.ID],
			TotalItemCount: rollupCounts[t.ID],
		}
		if query == "" {
			scored = append(scored, scoredTag{summary: summary})
			continue
		}

		matchedBy, matchedAliases, tier, quality, ok := matchTag(t, query)
		if !ok {
			continue
		}
		summary.MatchedBy = matchedBy
		summary.MatchedAliases = matchedAliases
		scored = append(scored, scoredTag{
			summary: summary,
			tier:    tier,
			quality: quality,
		})
	}

	if query != "" {
		slices.SortFunc(scored, func(a, b scoredTag) int {
			if a.tier != b.tier {
				return a.tier - b.tier
			}
			if a.quality != b.quality {
				return a.quality - b.quality
			}
			if a.summary.TotalItemCount != b.summary.TotalItemCount {
				if a.summary.TotalItemCount > b.summary.TotalItemCount {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.ToLower(a.summary.Name), strings.ToLower(b.summary.Name))
		})
	}

	out := make([]domain.TagSummary, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.summary)
	}
	return domain.TagListResult{
		Tags:  out,
		Stats: stats,
	}, nil
}

func (l *Library) CreateTag(ctx context.Context, principal domain.Principal, in CreateTagInput) (domain.Tag, error) {
	if !principal.CanWrite() {
		return domain.Tag{}, domain.ErrForbidden
	}
	status := in.Status
	if status == "" {
		status = domain.TagStatusDraft
	}
	if !status.Valid() {
		return domain.Tag{}, fmt.Errorf("%w: invalid tag status %q", domain.ErrInvalidInput, status)
	}

	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 128 {
		return domain.Tag{}, fmt.Errorf("%w: tag name must be 1..128 characters", domain.ErrInvalidInput)
	}

	parentID := trimOptionalString(in.ParentID)
	if parentID != nil {
		parent, err := l.store.GetTagByID(ctx, *parentID)
		if err != nil {
			return domain.Tag{}, err
		}
		if parent.ParentID != nil {
			return domain.Tag{}, fmt.Errorf("%w: tags support at most 2 levels of hierarchy", domain.ErrInvalidInput)
		}
	}

	aliases, err := validateAndNormalizeAliases(in.Aliases, name)
	if err != nil {
		return domain.Tag{}, err
	}
	now := l.now()
	tag := domain.Tag{
		ID:          domain.NewID("tag"),
		ParentID:    parentID,
		Name:        name,
		Aliases:     aliases,
		Status:      status,
		Description: strings.TrimSpace(in.Description),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := l.store.CreateTag(ctx, tag); err != nil {
		return domain.Tag{}, err
	}
	return tag, nil
}

func (l *Library) UpdateTag(ctx context.Context, principal domain.Principal, tagID string, in UpdateTagInput) (domain.Tag, error) {
	if !principal.CanWrite() {
		return domain.Tag{}, domain.ErrForbidden
	}
	if in.AliasesSet && (len(in.AddAliases) > 0 || len(in.RemoveAliases) > 0) {
		return domain.Tag{}, fmt.Errorf("%w: aliases cannot be combined with add_aliases or remove_aliases", domain.ErrInvalidInput)
	}
	if in.PromoteAlias != nil && (in.Name != nil || in.KeepOldNameAsAlias || in.AliasesSet || len(in.AddAliases) > 0 || len(in.RemoveAliases) > 0) {
		return domain.Tag{}, fmt.Errorf("%w: promote_alias cannot be combined with name, keep_old_name_as_alias, aliases, add_aliases, or remove_aliases", domain.ErrInvalidInput)
	}

	tag, err := l.store.GetTagByID(ctx, strings.TrimSpace(tagID))
	if err != nil {
		return domain.Tag{}, err
	}

	if in.Status != nil {
		if !in.Status.Valid() {
			return domain.Tag{}, fmt.Errorf("%w: invalid tag status %q", domain.ErrInvalidInput, *in.Status)
		}
		tag.Status = *in.Status
	}
	if in.Description != nil {
		tag.Description = strings.TrimSpace(*in.Description)
	}

	if in.PromoteAlias != nil {
		target := strings.TrimSpace(*in.PromoteAlias)
		if target == "" || utf8.RuneCountInString(target) > 128 {
			return domain.Tag{}, fmt.Errorf("%w: promote_alias must be 1..128 characters", domain.ErrInvalidInput)
		}
		matchIdx := -1
		for i, a := range tag.Aliases {
			if strings.EqualFold(a, target) {
				matchIdx = i
				break
			}
		}
		if matchIdx < 0 {
			return domain.Tag{}, fmt.Errorf("%w: alias %q does not exist on tag %q", domain.ErrInvalidInput, target, tag.Name)
		}
		oldName := tag.Name
		promotedName := tag.Aliases[matchIdx]
		nextAliases := make([]string, 0, len(tag.Aliases))
		if !strings.EqualFold(oldName, promotedName) {
			nextAliases = append(nextAliases, oldName)
		}
		for i, a := range tag.Aliases {
			if i == matchIdx {
				continue
			}
			if strings.EqualFold(a, promotedName) || strings.EqualFold(a, oldName) {
				continue
			}
			nextAliases = append(nextAliases, a)
		}
		tag.Name = promotedName
		tag.Aliases = nextAliases
	} else {
		oldName := tag.Name
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name == "" || utf8.RuneCountInString(name) > 128 {
				return domain.Tag{}, fmt.Errorf("%w: tag name must be 1..128 characters", domain.ErrInvalidInput)
			}
			tag.Name = name
		}

		switch {
		case in.AliasesSet:
			cleaned, err := validateAndNormalizeAliases(in.Aliases, tag.Name)
			if err != nil {
				return domain.Tag{}, err
			}
			tag.Aliases = cleaned

		case len(in.AddAliases) > 0 || len(in.RemoveAliases) > 0:
			removeSet := make(map[string]struct{}, len(in.RemoveAliases))
			for _, raw := range in.RemoveAliases {
				r := strings.TrimSpace(raw)
				if r == "" {
					continue
				}
				removeSet[strings.ToLower(r)] = struct{}{}
			}
			cur := make([]string, 0, len(tag.Aliases)+len(in.AddAliases))
			indexByNorm := make(map[string]int, len(tag.Aliases)+len(in.AddAliases))
			selfNorm := strings.ToLower(strings.TrimSpace(tag.Name))
			for _, existing := range tag.Aliases {
				a := strings.TrimSpace(existing)
				if a == "" {
					continue
				}
				norm := strings.ToLower(a)
				if norm == selfNorm {
					continue
				}
				if _, drop := removeSet[norm]; drop {
					continue
				}
				if _, dup := indexByNorm[norm]; dup {
					continue
				}
				indexByNorm[norm] = len(cur)
				cur = append(cur, a)
			}
			for _, raw := range in.AddAliases {
				a := strings.TrimSpace(raw)
				if a == "" || utf8.RuneCountInString(a) > 128 {
					return domain.Tag{}, fmt.Errorf("%w: each alias must be 1..128 characters", domain.ErrInvalidInput)
				}
				norm := strings.ToLower(a)
				if norm == selfNorm {
					continue
				}
				if idx, exists := indexByNorm[norm]; exists {
					// Support case-only updates on existing aliases cleanly.
					cur[idx] = a
					continue
				}
				indexByNorm[norm] = len(cur)
				cur = append(cur, a)
			}
			tag.Aliases = cur

		default:
			// Re-normalize in case Name changed to match one of its own old aliases.
			tag.Aliases = normalizeAliases(tag.Aliases, tag.Name)
		}

		if in.KeepOldNameAsAlias && in.Name != nil && !strings.EqualFold(oldName, tag.Name) {
			withOld := make([]string, 0, len(tag.Aliases)+1)
			withOld = append(withOld, oldName)
			withOld = append(withOld, tag.Aliases...)
			tag.Aliases = normalizeAliases(withOld, tag.Name)
		}
	}

	if in.ParentIDSet {
		newParent := trimOptionalString(in.ParentID)
		if newParent != nil {
			if *newParent == tag.ID {
				return domain.Tag{}, fmt.Errorf("%w: tag cannot be its own parent", domain.ErrInvalidInput)
			}
			parent, err := l.store.GetTagByID(ctx, *newParent)
			if err != nil {
				return domain.Tag{}, err
			}
			if parent.ParentID != nil {
				return domain.Tag{}, fmt.Errorf("%w: tags support at most 2 levels of hierarchy", domain.ErrInvalidInput)
			}
			childCount, err := l.store.CountChildTags(ctx, tag.ID)
			if err != nil {
				return domain.Tag{}, err
			}
			if childCount > 0 {
				return domain.Tag{}, fmt.Errorf("%w: cannot nest a tag that already has child tags (max depth 2)", domain.ErrInvalidInput)
			}
		}
		tag.ParentID = newParent
	}

	tag.UpdatedAt = l.now()
	if err := l.store.UpdateTag(ctx, tag); err != nil {
		return domain.Tag{}, err
	}
	return tag, nil
}

func (l *Library) DeleteTag(ctx context.Context, principal domain.Principal, tagID string) error {
	if !principal.CanWrite() {
		return domain.ErrForbidden
	}
	return l.store.DeleteTag(ctx, strings.TrimSpace(tagID), l.now())
}

func (l *Library) MergeTag(ctx context.Context, principal domain.Principal, sourceID string, in MergeTagInput) (domain.Tag, error) {
	if !principal.CanWrite() {
		return domain.Tag{}, domain.ErrForbidden
	}
	sourceID = strings.TrimSpace(sourceID)
	targetID := strings.TrimSpace(in.TargetTagID)
	if sourceID == "" || targetID == "" {
		return domain.Tag{}, fmt.Errorf("%w: source and target tag ids are required", domain.ErrInvalidInput)
	}
	if sourceID == targetID {
		return domain.Tag{}, fmt.Errorf("%w: cannot merge tag into itself", domain.ErrInvalidInput)
	}

	source, err := l.store.GetTagByID(ctx, sourceID)
	if err != nil {
		return domain.Tag{}, err
	}
	target, err := l.store.GetTagByID(ctx, targetID)
	if err != nil {
		return domain.Tag{}, err
	}

	// Preserve shallow 2-level hierarchy invariant when reparenting children of source.
	var reparentTo *string
	if target.ParentID == nil {
		reparentTo = &target.ID
	}

	candidates := make([]string, 0, len(target.Aliases)+len(source.Aliases)+1)
	candidates = append(candidates, target.Aliases...)
	candidates = append(candidates, source.Aliases...)
	if in.AddAsAlias {
		candidates = append(candidates, source.Name)
	}

	return l.store.MergeTag(ctx, sourceID, targetID, candidates, reparentTo, l.now())
}

func computeDraftStats(tags []domain.Tag, now time.Time, countAlert int64, overdueAfter time.Duration) domain.DraftTagStats {
	var stats domain.DraftTagStats
	for _, t := range tags {
		if t.Status == domain.TagStatusFormal {
			stats.FormalCount++
			continue
		}
		stats.DraftCount++
		if now.Sub(t.CreatedAt) >= overdueAfter {
			stats.OverdueDraftCount++
		}
		if stats.OldestDraftAt == nil || t.CreatedAt.Before(*stats.OldestDraftAt) {
			ts := t.CreatedAt
			stats.OldestDraftAt = &ts
		}
	}
	stats.NeedsCleanup = stats.DraftCount >= countAlert || stats.OverdueDraftCount > 0
	return stats
}

// matchTag implements F-TAG-2 autocomplete priority:
// formal (primary name) -> formal (aliases) -> draft (aliases) -> draft (primary name).
func matchTag(t domain.Tag, lowerQuery string) (matchedBy string, matchedAliases []string, tier int, quality int, ok bool) {
	nameQuality, nameHit := matchQuality(strings.ToLower(t.Name), lowerQuery)

	type aliasHit struct {
		alias   string
		quality int
		index   int
	}
	var aliasHits []aliasHit
	for idx, a := range t.Aliases {
		if q, hit := matchQuality(strings.ToLower(a), lowerQuery); hit {
			aliasHits = append(aliasHits, aliasHit{alias: a, quality: q, index: idx})
		}
	}
	slices.SortFunc(aliasHits, func(a, b aliasHit) int {
		if a.quality != b.quality {
			return a.quality - b.quality
		}
		return a.index - b.index
	})
	if len(aliasHits) > 0 {
		matchedAliases = make([]string, len(aliasHits))
		for i, ah := range aliasHits {
			matchedAliases[i] = ah.alias
		}
	}

	bestAliasQuality := 99
	if len(aliasHits) > 0 {
		bestAliasQuality = aliasHits[0].quality
	}

	if !nameHit && bestAliasQuality == 99 {
		return "", nil, 0, 0, false
	}

	if t.Status == domain.TagStatusFormal {
		if nameHit {
			return "name", matchedAliases, 0, nameQuality, true
		}
		return "alias", matchedAliases, 1, bestAliasQuality, true
	}
	if bestAliasQuality < 99 && (!nameHit || bestAliasQuality <= nameQuality) {
		return "alias", matchedAliases, 2, bestAliasQuality, true
	}
	return "name", matchedAliases, 3, nameQuality, true
}

func matchQuality(haystack, needle string) (int, bool) {
	if haystack == needle {
		return 0, true
	}
	if strings.HasPrefix(haystack, needle) {
		return 1, true
	}
	if strings.Contains(haystack, needle) {
		return 2, true
	}
	return 99, false
}

func validateAndNormalizeAliases(aliases []string, selfName string) ([]string, error) {
	selfNorm := strings.ToLower(strings.TrimSpace(selfName))
	seen := make(map[string]struct{}, len(aliases))
	out := make([]string, 0, len(aliases))
	for _, raw := range aliases {
		a := strings.TrimSpace(raw)
		if a == "" || utf8.RuneCountInString(a) > 128 {
			return nil, fmt.Errorf("%w: each alias must be 1..128 characters", domain.ErrInvalidInput)
		}
		norm := strings.ToLower(a)
		if norm == selfNorm {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, a)
	}
	return out, nil
}

func normalizeAliases(aliases []string, selfName string) []string {
	selfNorm := strings.ToLower(strings.TrimSpace(selfName))
	seen := make(map[string]struct{}, len(aliases))
	out := make([]string, 0, len(aliases))
	for _, raw := range aliases {
		a := strings.TrimSpace(raw)
		if a == "" {
			continue
		}
		norm := strings.ToLower(a)
		if norm == selfNorm {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, a)
	}
	return out
}

// ---------- Items, Deduplication, Trash & Tombstones ----------

type CheckURLResult struct {
	NormalizedURL       string
	CanonicalKey        string
	Platform            string
	Kind                domain.ItemKind
	ExternalID          string
	Hints               map[string]string
	SuggestedNoteAppend string
	Exists              bool
	ExistingItem        *domain.Item
	Tombstoned          bool
	Tombstone           *domain.Tombstone
}

type CreateItemInput struct {
	URL                string
	Title              string
	OriginalTitle      string
	Note               string
	FolderID           *string
	TagIDs             []string
	TagNames           []string
	ExternalID         *string
	ThumbnailSourceURL string
	Keywords           string
	MetaJSON           string
	CaptureChannel     domain.CaptureChannel
	SourceCreatedAt    *time.Time
	AppendHintToNote   bool
}

type CreateItemResult struct {
	Duplicate           bool
	Item                domain.Item
	Hints               map[string]string
	SuggestedNoteAppend string
}

type ListItemsResult struct {
	Items  []domain.Item
	Total  int64
	Limit  int
	Offset int
}

type UpdateItemInput struct {
	URL                *string
	Title              *string
	Note               *string
	AppendNote         *string
	FolderIDSet        bool
	FolderID           *string
	ExternalIDSet      bool
	ExternalID         *string
	ThumbnailSourceURL *string
	Keywords           *string
	MetaJSON           *string
	ReplaceTags        bool
	TagIDs             []string
	TagNames           []string
	AddTagIDs          []string
	AddTagNames        []string
	RemoveTagIDs       []string
}

type ProbeTitleResult struct {
	NormalizedURL string
	Available     bool
	Title         string
	Source        string
	Reason        string
}

// ProbeURLTitle performs a lightweight, non-mutating HTML <head> title probe for rawURL
// with a short interactive timeout and graceful degradation when sites block probing.
func (l *Library) ProbeURLTitle(ctx context.Context, principal domain.Principal, rawURL string) (ProbeTitleResult, error) {
	if !principal.CanRead() {
		return ProbeTitleResult{}, domain.ErrForbidden
	}
	res, err := l.resolveAndNormalize(ctx, rawURL)
	if err != nil {
		return ProbeTitleResult{}, err
	}
	if l.titleProber == nil {
		return ProbeTitleResult{
			NormalizedURL: res.NormalizedURL,
			Available:     false,
			Reason:        "not_configured",
		}, nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, l.titleProbeTimeout)
	defer cancel()

	probed, probeErr := l.titleProber.ProbeTitle(probeCtx, res.NormalizedURL)
	if probeErr != nil {
		return ProbeTitleResult{
			NormalizedURL: res.NormalizedURL,
			Available:     false,
			Reason:        classifyTitleProbeError(probeErr),
		}, nil
	}
	return ProbeTitleResult{
		NormalizedURL: res.NormalizedURL,
		Available:     true,
		Title:         probed.Title,
		Source:        probed.Source,
	}, nil
}

func classifyTitleProbeError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "SSRF"):
		return "blocked"
	case strings.Contains(msg, "no title found"):
		return "no_title"
	case strings.Contains(msg, "unsupported content type"):
		return "unsupported_content_type"
	case strings.Contains(msg, "returned HTTP"):
		return "http_error"
	default:
		return "unreachable"
	}
}

func (l *Library) CheckURL(ctx context.Context, principal domain.Principal, rawURL string, externalID string) (CheckURLResult, error) {
	if !principal.CanRead() {
		return CheckURLResult{}, domain.ErrForbidden
	}
	res, err := l.resolveAndNormalize(ctx, rawURL)
	if err != nil {
		return CheckURLResult{}, err
	}
	effExtID := strings.TrimSpace(externalID)
	if effExtID == "" {
		effExtID = res.ExternalID
	}

	out := CheckURLResult{
		NormalizedURL:       res.NormalizedURL,
		CanonicalKey:        res.CanonicalKey,
		Platform:            res.Platform,
		Kind:                res.Kind,
		ExternalID:          effExtID,
		Hints:               res.Hints,
		SuggestedNoteAppend: urlnorm.FormatHintNote(res.Hints, res.NormalizedURL),
	}

	if existing, err := l.store.FindActiveItemByDuplicateKey(ctx, res.Platform, effExtID, res.CanonicalKey); err == nil {
		out.Exists = true
		out.ExistingItem = &existing
	} else if !errors.Is(err, domain.ErrNotFound) {
		return CheckURLResult{}, err
	}

	if tomb, err := l.store.FindTombstone(ctx, res.Platform, effExtID, res.CanonicalKey); err == nil {
		out.Tombstoned = true
		out.Tombstone = &tomb
	} else if !errors.Is(err, domain.ErrNotFound) {
		return CheckURLResult{}, err
	}

	return out, nil
}

func (l *Library) CreateItem(ctx context.Context, principal domain.Principal, in CreateItemInput) (CreateItemResult, error) {
	if !principal.CanWrite() {
		return CreateItemResult{}, domain.ErrForbidden
	}

	res, err := l.resolveAndNormalize(ctx, in.URL)
	if err != nil {
		return CreateItemResult{}, err
	}

	var extIDPtr *string
	if in.ExternalID != nil && strings.TrimSpace(*in.ExternalID) != "" {
		v := strings.TrimSpace(*in.ExternalID)
		extIDPtr = &v
	} else if res.ExternalID != "" {
		v := res.ExternalID
		extIDPtr = &v
	}
	effExtID := ""
	if extIDPtr != nil {
		effExtID = *extIDPtr
	}

	suggested := urlnorm.FormatHintNote(res.Hints, res.NormalizedURL)

	// Exact deduplication check against active items.
	if existing, err := l.store.FindActiveItemByDuplicateKey(ctx, res.Platform, effExtID, res.CanonicalKey); err == nil {
		if in.AppendHintToNote {
			addition := buildNoteAddition(suggested, strings.TrimSpace(in.Note))
			if addition != "" {
				existing.Note = appendMarkdownLine(existing.Note, addition)
				existing.UpdatedAt = l.now()
				if err := l.store.UpdateItem(ctx, existing, nil, false); err != nil {
					return CreateItemResult{}, err
				}
				if refreshed, err := l.store.GetItemByID(ctx, existing.ID); err == nil {
					existing = refreshed
				}
			}
		}
		return CreateItemResult{
			Duplicate:           true,
			Item:                existing,
			Hints:               res.Hints,
			SuggestedNoteAppend: suggested,
		}, nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return CreateItemResult{}, err
	}

	folderID := trimOptionalString(in.FolderID)
	if folderID != nil {
		if _, err := l.store.GetFolderByID(ctx, *folderID); err != nil {
			return CreateItemResult{}, err
		}
	}

	channel := in.CaptureChannel
	if channel == "" {
		if principal.IsWebSession() {
			channel = domain.ChannelWeb
		} else {
			channel = domain.ChannelAPI
		}
	}
	if !channel.Valid() {
		return CreateItemResult{}, fmt.Errorf("%w: invalid capture_channel %q", domain.ErrInvalidInput, channel)
	}

	metaJSON := strings.TrimSpace(in.MetaJSON)
	if metaJSON == "" {
		metaJSON = "{}"
	}
	if !isJSONObject(metaJSON) {
		return CreateItemResult{}, fmt.Errorf("%w: meta must be a valid JSON object", domain.ErrInvalidInput)
	}

	tagIDs, err := l.resolveOrCreateTags(ctx, in.TagIDs, in.TagNames)
	if err != nil {
		return CreateItemResult{}, err
	}

	rawTitle := strings.TrimSpace(in.Title)
	titleWasOmitted := rawTitle == ""
	title := rawTitle
	if titleWasOmitted {
		title = fallbackTitleFromURL(res.NormalizedURL)
	}
	origTitle := strings.TrimSpace(in.OriginalTitle)
	if origTitle == "" {
		origTitle = title
	}

	now := l.now()
	item := domain.Item{
		ID:                 domain.NewID("itm"),
		URL:                res.NormalizedURL,
		CanonicalKey:       res.CanonicalKey,
		Platform:           res.Platform,
		Kind:               res.Kind,
		ExternalID:         extIDPtr,
		Title:              title,
		OriginalTitle:      origTitle,
		Note:               in.Note,
		FolderID:           folderID,
		ThumbnailSourceURL: strings.TrimSpace(in.ThumbnailSourceURL),
		Keywords:           strings.TrimSpace(in.Keywords),
		MetaJSON:           metaJSON,
		CaptureChannel:     channel,
		SourceCreatedAt:    in.SourceCreatedAt,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	// Explicit manual save clears any prior Tombstone for the same item.
	if err := l.store.CreateItem(ctx, item, tagIDs, true); err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			// Concurrent race created the same item; return canonical duplicate response.
			if existing, findErr := l.store.FindActiveItemByDuplicateKey(ctx, res.Platform, effExtID, res.CanonicalKey); findErr == nil {
				return CreateItemResult{
					Duplicate:           true,
					Item:                existing,
					Hints:               res.Hints,
					SuggestedNoteAppend: suggested,
				}, nil
			}
		}
		return CreateItemResult{}, err
	}

	hydrated, err := l.store.GetItemByID(ctx, item.ID)
	if err != nil {
		return CreateItemResult{}, err
	}
	if hydrated.ThumbnailSourceURL != "" && l.jobs != nil {
		_, _ = l.jobs.EnqueueThumbnail(ctx, domain.FetchThumbnailPayload{
			ItemID:    hydrated.ID,
			SourceURL: hydrated.ThumbnailSourceURL,
			Platform:  hydrated.Platform,
		})
	}
	if titleWasOmitted && l.jobs != nil {
		_, _ = l.jobs.EnqueueTitle(ctx, domain.FetchTitlePayload{
			ItemID:        hydrated.ID,
			PageURL:       hydrated.URL,
			ExpectedTitle: title,
		})
	}
	if l.aiEnrich != nil {
		_, _ = l.aiEnrich.ScheduleItemEnrich(ctx, hydrated)
	}
	return CreateItemResult{
		Duplicate:           false,
		Item:                hydrated,
		Hints:               res.Hints,
		SuggestedNoteAppend: suggested,
	}, nil
}

func (l *Library) ListItems(ctx context.Context, principal domain.Principal, filter domain.ItemFilter) (ListItemsResult, error) {
	if !principal.CanRead() {
		return ListItemsResult{}, domain.ErrForbidden
	}
	if filter.Kind != "" && !filter.Kind.Valid() {
		return ListItemsResult{}, fmt.Errorf("%w: invalid kind %q", domain.ErrInvalidInput, filter.Kind)
	}
	if filter.Limit <= 0 {
		filter.Limit = defaultPageLimit
	}
	if filter.Limit > maxPageLimit {
		filter.Limit = maxPageLimit
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}

	items, total, err := l.store.SearchItems(ctx, filter)
	if err != nil {
		return ListItemsResult{}, err
	}
	if strings.TrimSpace(filter.Query) != "" {
		for i := range items {
			items[i].Matches = ComputeSearchMatches(items[i], filter.Query)
		}
	}
	return ListItemsResult{
		Items:  items,
		Total:  total,
		Limit:  filter.Limit,
		Offset: filter.Offset,
	}, nil
}

// ReindexSearch rebuilds the SQLite items_search and FTS5 trigram index across all Items.
func (l *Library) ReindexSearch(ctx context.Context) (int64, error) {
	return l.store.ReindexSearch(ctx)
}

// GetItemThumbnail reads the cached local WebP thumbnail for an Item (authenticated).
func (l *Library) GetItemThumbnail(ctx context.Context, principal domain.Principal, itemID string) (domain.ThumbnailData, error) {
	if !principal.CanRead() {
		return domain.ThumbnailData{}, domain.ErrForbidden
	}
	if l.thumbs == nil {
		return domain.ThumbnailData{}, domain.ErrNotFound
	}
	item, err := l.store.GetItemByID(ctx, strings.TrimSpace(itemID))
	if err != nil {
		return domain.ThumbnailData{}, err
	}
	if strings.TrimSpace(item.ThumbnailPath) == "" {
		return domain.ThumbnailData{}, domain.ErrNotFound
	}
	return l.thumbs.Read(ctx, item.ThumbnailPath)
}

// RefreshItemThumbnail triggers background thumbnail fetch/probe for an Item.
// When force is false and a local thumbnail is already stored, it returns an immediate
// no-op response to preserve existing archived covers (D21).
func (l *Library) RefreshItemThumbnail(ctx context.Context, principal domain.Principal, itemID string, force bool) (domain.RefreshThumbnailResult, error) {
	if !principal.CanWrite() {
		return domain.RefreshThumbnailResult{}, domain.ErrForbidden
	}
	item, err := l.store.GetItemByID(ctx, strings.TrimSpace(itemID))
	if err != nil {
		return domain.RefreshThumbnailResult{}, err
	}
	if !force && strings.TrimSpace(item.ThumbnailPath) != "" {
		return domain.RefreshThumbnailResult{
			ItemID:        item.ID,
			Status:        domain.ThumbnailRefreshStatusAlreadyPresent,
			ThumbnailPath: item.ThumbnailPath,
		}, nil
	}
	if l.jobs == nil {
		return domain.RefreshThumbnailResult{}, fmt.Errorf("%w: background job queue is not configured", domain.ErrInvalidInput)
	}
	jobID, err := l.jobs.EnqueueThumbnail(ctx, domain.FetchThumbnailPayload{
		ItemID:    item.ID,
		SourceURL: strings.TrimSpace(item.ThumbnailSourceURL),
		PageURL:   strings.TrimSpace(item.URL),
		Platform:  item.Platform,
		Force:     force,
	})
	if err != nil {
		return domain.RefreshThumbnailResult{}, err
	}
	return domain.RefreshThumbnailResult{
		ItemID:        item.ID,
		Status:        domain.ThumbnailRefreshStatusQueued,
		JobID:         jobID,
		ThumbnailPath: item.ThumbnailPath,
	}, nil
}

// UploadItemThumbnail validates, transcodes to local WebP, and atomically replaces an Item's thumbnail
// from raw uploaded image bytes (supporting manual uploads and browser extension captures).
func (l *Library) UploadItemThumbnail(ctx context.Context, principal domain.Principal, itemID string, raw []byte) (domain.Item, error) {
	if !principal.CanWrite() {
		return domain.Item{}, domain.ErrForbidden
	}
	if l.thumbs == nil {
		return domain.Item{}, fmt.Errorf("%w: thumbnail service is not configured", domain.ErrInvalidInput)
	}
	if len(raw) == 0 {
		return domain.Item{}, fmt.Errorf("%w: thumbnail image payload is required", domain.ErrInvalidInput)
	}
	if int64(len(raw)) > maxThumbnailUploadBytes {
		return domain.Item{}, fmt.Errorf("%w: thumbnail payload exceeds %d bytes", domain.ErrInvalidInput, maxThumbnailUploadBytes)
	}

	item, err := l.store.GetItemByID(ctx, strings.TrimSpace(itemID))
	if err != nil {
		return domain.Item{}, err
	}

	stored, err := l.thumbs.SaveBytes(ctx, item.ID, raw)
	if err != nil {
		if errors.Is(err, domain.ErrPermanent) {
			return domain.Item{}, fmt.Errorf("%w: %w", domain.ErrInvalidInput, err)
		}
		return domain.Item{}, err
	}

	if err := l.store.UpdateItemThumbnail(ctx, item.ID, stored, l.now()); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			_ = l.thumbs.Delete(ctx, stored.RelPath)
			return domain.Item{}, domain.ErrNotFound
		}
		return domain.Item{}, err
	}
	if item.ThumbnailPath != "" && item.ThumbnailPath != stored.RelPath {
		_ = l.thumbs.Delete(ctx, item.ThumbnailPath)
	}
	return l.store.GetItemByID(ctx, item.ID)
}

// ProcessThumbnailJob downloads or probes an Item's cover/icon, persists it as local WebP,
// and atomically records thumbnail_path and cover/icon presentation metadata on the Item.
func (l *Library) ProcessThumbnailJob(ctx context.Context, payload domain.FetchThumbnailPayload) (string, error) {
	if l.thumbs == nil {
		return "", fmt.Errorf("%w: thumbnail service is not configured", domain.ErrInvalidInput)
	}
	itemID := strings.TrimSpace(payload.ItemID)
	if itemID == "" {
		return "", fmt.Errorf("%w: item_id is required", domain.ErrInvalidInput)
	}
	item, err := l.store.GetItemByID(ctx, itemID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return `{"skipped":"item_not_found"}`, nil
		}
		return "", err
	}
	if !payload.Force && strings.TrimSpace(item.ThumbnailPath) != "" {
		return `{"skipped":"already_present"}`, nil
	}

	sourceURL := strings.TrimSpace(payload.SourceURL)
	if sourceURL == "" {
		sourceURL = strings.TrimSpace(item.ThumbnailSourceURL)
	}
	pageURL := strings.TrimSpace(payload.PageURL)
	if pageURL == "" {
		pageURL = strings.TrimSpace(item.URL)
	}
	platform := strings.TrimSpace(payload.Platform)
	if platform == "" {
		platform = item.Platform
	}

	var (
		stored    domain.StoredThumbnail
		fetchErr  error
		hasStored bool
	)

	if sourceURL != "" {
		stored, fetchErr = l.thumbs.FetchAndStore(ctx, item.ID, sourceURL, platform)
		if fetchErr == nil {
			hasStored = true
		}
	}

	if !hasStored {
		shouldProbe := pageURL != "" && (sourceURL == "" || payload.Force || strings.TrimSpace(payload.PageURL) != "" || errors.Is(fetchErr, domain.ErrPermanent))
		if shouldProbe {
			probed, probeErr := l.thumbs.ProbeAndStore(ctx, item.ID, pageURL, platform)
			if probeErr == nil {
				stored = probed
			} else if fetchErr != nil && !errors.Is(fetchErr, domain.ErrPermanent) {
				// Preserve retryability if the explicit source URL failed transiently.
				return "", fetchErr
			} else {
				return "", probeErr
			}
		} else if fetchErr != nil {
			return "", fetchErr
		} else {
			return `{"skipped":"empty_source_url"}`, nil
		}
	}

	if err := l.store.UpdateItemThumbnail(ctx, item.ID, stored, l.now()); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			_ = l.thumbs.Delete(ctx, stored.RelPath)
			return `{"skipped":"item_deleted"}`, nil
		}
		return "", err
	}
	if item.ThumbnailPath != "" && item.ThumbnailPath != stored.RelPath {
		_ = l.thumbs.Delete(ctx, item.ThumbnailPath)
	}

	resBytes, err := json.Marshal(map[string]any{
		"item_id":          item.ID,
		"thumbnail_path":   stored.RelPath,
		"thumbnail_kind":   string(stored.Kind),
		"thumbnail_source": stored.Source,
		"width":            stored.Width,
		"height":           stored.Height,
	})
	if err != nil {
		return "", err
	}
	return string(resBytes), nil
}

// ProcessTitleJob probes an Item's page <head> and asynchronously backfills title/original_title
// only if the Item still holds its untouched fallback title (never overwriting user edits).
func (l *Library) ProcessTitleJob(ctx context.Context, payload domain.FetchTitlePayload) (string, error) {
	if l.titleProber == nil {
		return "", fmt.Errorf("%w: title prober is not configured", domain.ErrPermanent)
	}
	itemID := strings.TrimSpace(payload.ItemID)
	expectedTitle := strings.TrimSpace(payload.ExpectedTitle)
	if itemID == "" || expectedTitle == "" {
		return "", fmt.Errorf("%w: item_id and expected_title are required", domain.ErrPermanent)
	}

	item, err := l.store.GetItemByID(ctx, itemID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return `{"skipped":"item_not_found"}`, nil
		}
		return "", err
	}
	if item.DeletedAt != nil {
		return `{"skipped":"item_deleted"}`, nil
	}
	if item.Title != expectedTitle {
		return `{"skipped":"title_already_edited"}`, nil
	}

	pageURL := strings.TrimSpace(payload.PageURL)
	if pageURL == "" {
		pageURL = strings.TrimSpace(item.URL)
	}
	if pageURL == "" {
		return `{"skipped":"empty_url"}`, nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, backgroundTitleProbeLimit)
	defer cancel()

	probed, err := l.titleProber.ProbeTitle(probeCtx, pageURL)
	if err != nil {
		return "", err
	}

	updated, err := l.store.BackfillItemTitleIfUnchanged(ctx, item.ID, expectedTitle, probed.Title, l.now())
	if err != nil {
		return "", err
	}
	if updated && l.aiEnrich != nil {
		if refreshed, getErr := l.store.GetItemByID(ctx, item.ID); getErr == nil {
			_, _ = l.aiEnrich.ScheduleItemEnrich(ctx, refreshed)
		}
	}

	resBytes, err := json.Marshal(map[string]any{
		"item_id": item.ID,
		"title":   probed.Title,
		"source":  probed.Source,
		"updated": updated,
	})
	if err != nil {
		return "", err
	}
	return string(resBytes), nil
}

func (l *Library) GetItem(ctx context.Context, principal domain.Principal, id string) (domain.Item, error) {
	if !principal.CanRead() {
		return domain.Item{}, domain.ErrForbidden
	}
	return l.store.GetItemByID(ctx, strings.TrimSpace(id))
}

func (l *Library) UpdateItem(ctx context.Context, principal domain.Principal, id string, in UpdateItemInput) (domain.Item, error) {
	if !principal.CanWrite() {
		return domain.Item{}, domain.ErrForbidden
	}
	item, err := l.store.GetItemByID(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.Item{}, err
	}

	prevURL := item.URL
	prevPlatform := item.Platform
	prevCanonicalKey := item.CanonicalKey
	prevExternalID := item.ExternalID
	urlChanged := false

	if in.ExternalIDSet {
		item.ExternalID = trimOptionalString(in.ExternalID)
	}

	if in.URL != nil {
		rawURL := strings.TrimSpace(*in.URL)
		if rawURL == "" || len(rawURL) > 4096 {
			return domain.Item{}, fmt.Errorf("%w: url must be 1..4096 characters", domain.ErrInvalidInput)
		}
		if rawURL != prevURL {
			res, err := l.resolveAndNormalize(ctx, rawURL)
			if err != nil {
				return domain.Item{}, err
			}
			item.URL = res.NormalizedURL
			item.CanonicalKey = res.CanonicalKey
			item.Platform = res.Platform
			item.Kind = res.Kind
			urlChanged = item.URL != prevURL || item.CanonicalKey != prevCanonicalKey || item.Platform != prevPlatform

			if !in.ExternalIDSet {
				if res.ExternalID != "" {
					v := res.ExternalID
					item.ExternalID = &v
				} else if res.Platform != prevPlatform || res.CanonicalKey != prevCanonicalKey {
					item.ExternalID = nil
				}
			}
		}
	}

	externalIDChanged := !equalStringPtr(prevExternalID, item.ExternalID)
	if urlChanged || in.ExternalIDSet || externalIDChanged {
		if existing, err := l.store.FindActiveItemByDuplicateKey(ctx, "", "", item.CanonicalKey); err == nil && existing.ID != item.ID {
			return domain.Item{}, fmt.Errorf("%w: URL already exists on active item %q (%s)", domain.ErrConflict, existing.Title, existing.ID)
		} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return domain.Item{}, err
		}
		if item.ExternalID != nil && *item.ExternalID != "" {
			if existing, err := l.store.FindActiveItemByDuplicateKey(ctx, item.Platform, *item.ExternalID, ""); err == nil && existing.ID != item.ID {
				return domain.Item{}, fmt.Errorf("%w: URL already exists on active item %q (%s)", domain.ErrConflict, existing.Title, existing.ID)
			} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
				return domain.Item{}, err
			}
		}
	}

	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return domain.Item{}, fmt.Errorf("%w: title cannot be empty", domain.ErrInvalidInput)
		}
		item.Title = title
	}
	if in.Note != nil {
		item.Note = *in.Note
	}
	if in.AppendNote != nil && strings.TrimSpace(*in.AppendNote) != "" {
		item.Note = appendMarkdownLine(item.Note, strings.TrimSpace(*in.AppendNote))
	}
	if in.FolderIDSet {
		folderID := trimOptionalString(in.FolderID)
		if folderID != nil {
			if _, err := l.store.GetFolderByID(ctx, *folderID); err != nil {
				return domain.Item{}, err
			}
		}
		item.FolderID = folderID
	}
	prevThumbSource := item.ThumbnailSourceURL
	if in.ThumbnailSourceURL != nil {
		item.ThumbnailSourceURL = strings.TrimSpace(*in.ThumbnailSourceURL)
	}
	if in.Keywords != nil {
		item.Keywords = strings.TrimSpace(*in.Keywords)
	}
	if in.MetaJSON != nil {
		meta := strings.TrimSpace(*in.MetaJSON)
		if meta == "" {
			meta = "{}"
		}
		if !isJSONObject(meta) {
			return domain.Item{}, fmt.Errorf("%w: meta must be a valid JSON object", domain.ErrInvalidInput)
		}
		item.MetaJSON = meta
	}

	replaceTags := in.ReplaceTags
	var finalTagIDs []string
	if replaceTags {
		finalTagIDs, err = l.resolveOrCreateTags(ctx, in.TagIDs, in.TagNames)
		if err != nil {
			return domain.Item{}, err
		}
	} else if len(in.AddTagIDs) > 0 || len(in.AddTagNames) > 0 || len(in.RemoveTagIDs) > 0 {
		replaceTags = true
		existingIDs := make([]string, 0, len(item.Tags)+len(in.AddTagIDs)+len(in.AddTagNames))
		removeSet := make(map[string]struct{}, len(in.RemoveTagIDs))
		for _, rid := range in.RemoveTagIDs {
			removeSet[strings.TrimSpace(rid)] = struct{}{}
		}
		for _, t := range item.Tags {
			if _, drop := removeSet[t.ID]; !drop {
				existingIDs = append(existingIDs, t.ID)
			}
		}
		addedIDs, err := l.resolveOrCreateTags(ctx, in.AddTagIDs, in.AddTagNames)
		if err != nil {
			return domain.Item{}, err
		}
		finalTagIDs = dedupeStrings(append(existingIDs, addedIDs...))
	}

	item.UpdatedAt = l.now()
	if err := l.store.UpdateItem(ctx, item, finalTagIDs, replaceTags); err != nil {
		return domain.Item{}, err
	}
	updated, err := l.store.GetItemByID(ctx, item.ID)
	if err != nil {
		return domain.Item{}, err
	}
	if in.ThumbnailSourceURL != nil && updated.ThumbnailSourceURL != "" && updated.ThumbnailSourceURL != prevThumbSource && l.jobs != nil {
		_, _ = l.jobs.EnqueueThumbnail(ctx, domain.FetchThumbnailPayload{
			ItemID:    updated.ID,
			SourceURL: updated.ThumbnailSourceURL,
			Platform:  updated.Platform,
		})
	}
	if l.aiEnrich != nil && (in.Title != nil || in.MetaJSON != nil || in.FolderIDSet || urlChanged) {
		_, _ = l.aiEnrich.ScheduleItemEnrich(ctx, updated)
	}
	return updated, nil
}

func (l *Library) SoftDeleteItem(ctx context.Context, principal domain.Principal, id string) error {
	if !principal.CanWrite() {
		return domain.ErrForbidden
	}
	return l.store.SoftDeleteItem(ctx, strings.TrimSpace(id), l.now())
}

func (l *Library) RestoreItem(ctx context.Context, principal domain.Principal, id string) (domain.Item, error) {
	if !principal.CanWrite() {
		return domain.Item{}, domain.ErrForbidden
	}
	id = strings.TrimSpace(id)
	if err := l.store.RestoreItem(ctx, id, l.now()); err != nil {
		return domain.Item{}, err
	}
	return l.store.GetItemByID(ctx, id)
}

// PurgeItem permanently removes a trashed Item and records a Tombstone.
// Strictly restricted to Web Session authentication (Agent safety redline).
func (l *Library) PurgeItem(ctx context.Context, principal domain.Principal, id string) (domain.Tombstone, error) {
	if !principal.IsWebSession() {
		return domain.Tombstone{}, domain.ErrForbidden
	}
	item, err := l.store.GetItemByID(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.Tombstone{}, err
	}
	if item.DeletedAt == nil {
		return domain.Tombstone{}, fmt.Errorf("%w: item must be moved to trash before purging", domain.ErrConflict)
	}
	tomb := domain.Tombstone{
		ID:            domain.NewID("tmb"),
		CanonicalKey:  item.CanonicalKey,
		Platform:      item.Platform,
		ExternalID:    item.ExternalID,
		TitleSnapshot: item.Title,
		URLSnapshot:   item.URL,
		DeletedAt:     l.now(),
	}
	persisted, err := l.store.PurgeItemAndCreateTombstone(ctx, item.ID, tomb)
	if err != nil {
		return domain.Tombstone{}, err
	}
	if item.ThumbnailPath != "" && l.thumbs != nil {
		_ = l.thumbs.Delete(ctx, item.ThumbnailPath)
	}
	return persisted, nil
}

func (l *Library) ListCanonicalKeys(ctx context.Context, principal domain.Principal) ([]domain.CanonicalKeyEntry, error) {
	if !principal.CanRead() {
		return nil, domain.ErrForbidden
	}
	return l.store.ListActiveCanonicalKeys(ctx)
}

func (l *Library) ListTombstones(ctx context.Context, principal domain.Principal, platform string, limit, offset int) ([]domain.Tombstone, int64, error) {
	if !principal.CanRead() {
		return nil, 0, domain.ErrForbidden
	}
	if limit <= 0 {
		limit = defaultPageLimit
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	return l.store.ListTombstones(ctx, strings.TrimSpace(platform), limit, offset)
}

func (l *Library) DeleteTombstone(ctx context.Context, principal domain.Principal, id string) error {
	if !principal.CanWrite() {
		return domain.ErrForbidden
	}
	return l.store.DeleteTombstone(ctx, strings.TrimSpace(id))
}

// ReclassifyAll re-runs shared/url-rules.json across every Item in the library
// (intended for `markhub admin reclassify` after updating URL rules).
func (l *Library) ReclassifyAll(ctx context.Context, dryRun bool) (domain.ReclassifyReport, error) {
	records, err := l.store.ListAllItemsForReclassify(ctx)
	if err != nil {
		return domain.ReclassifyReport{}, err
	}
	report := domain.ReclassifyReport{
		Scanned:   int64(len(records)),
		DryRun:    dryRun,
		Conflicts: []domain.ReclassifyConflict{},
	}

	// Track prospective active keys when running in dry-run mode.
	activeKeys := make(map[string]string, len(records))
	for _, r := range records {
		if !r.IsTrashed {
			activeKeys[r.CanonicalKey] = r.ID
		}
	}

	now := l.now()
	for _, rec := range records {
		res, err := l.norm.Normalize(rec.URL)
		if err != nil {
			report.Conflicts = append(report.Conflicts, domain.ReclassifyConflict{
				ItemID: rec.ID,
				URL:    rec.URL,
				Reason: err.Error(),
			})
			continue
		}

		newExtID := rec.ExternalID
		// Preserve platform-supplied external_id (e.g. GitHub GraphQL node_id) when platform is unchanged.
		if (newExtID == nil || *newExtID == "" || rec.Platform != res.Platform) && res.ExternalID != "" {
			v := res.ExternalID
			newExtID = &v
		} else if rec.Platform != res.Platform && res.ExternalID == "" {
			newExtID = nil
		}

		sameExt := (rec.ExternalID == nil && newExtID == nil) ||
			(rec.ExternalID != nil && newExtID != nil && *rec.ExternalID == *newExtID)
		if rec.Platform == res.Platform &&
			rec.Kind == res.Kind &&
			rec.CanonicalKey == res.CanonicalKey &&
			rec.URL == res.NormalizedURL &&
			sameExt {
			report.Unchanged++
			continue
		}

		updatedRec := domain.ItemClassificationRecord{
			ID:           rec.ID,
			URL:          res.NormalizedURL,
			CanonicalKey: res.CanonicalKey,
			Platform:     res.Platform,
			Kind:         res.Kind,
			ExternalID:   newExtID,
			IsTrashed:    rec.IsTrashed,
		}

		if dryRun {
			if !rec.IsTrashed {
				if owner, exists := activeKeys[res.CanonicalKey]; exists && owner != rec.ID {
					report.Conflicts = append(report.Conflicts, domain.ReclassifyConflict{
						ItemID:          rec.ID,
						URL:             rec.URL,
						NewCanonicalKey: res.CanonicalKey,
						Reason:          "canonical key collides with active item " + owner,
					})
					continue
				}
				delete(activeKeys, rec.CanonicalKey)
				activeKeys[res.CanonicalKey] = rec.ID
			}
			report.Updated++
			continue
		}

		if err := l.store.UpdateItemClassification(ctx, updatedRec, now); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				report.Conflicts = append(report.Conflicts, domain.ReclassifyConflict{
					ItemID:          rec.ID,
					URL:             rec.URL,
					NewCanonicalKey: res.CanonicalKey,
					Reason:          err.Error(),
				})
				continue
			}
			return report, err
		}
		report.Updated++
	}
	return report, nil
}

// ---------- Helpers ----------

func (l *Library) resolveAndNormalize(ctx context.Context, rawURL string) (urlnorm.Result, error) {
	res, err := l.norm.Normalize(rawURL)
	if err != nil {
		return urlnorm.Result{}, err
	}
	if res.IsShortLink && l.resolver != nil {
		resolved, err := l.resolver.Resolve(ctx, res.NormalizedURL)
		if err == nil && strings.TrimSpace(resolved) != "" && resolved != res.NormalizedURL {
			if next, normErr := l.norm.Normalize(resolved); normErr == nil {
				return next, nil
			}
		}
	}
	return res, nil
}

func (l *Library) resolveOrCreateTags(ctx context.Context, tagIDs []string, tagNames []string) ([]string, error) {
	resolved := make([]string, 0, len(tagIDs)+len(tagNames))
	seen := make(map[string]struct{}, len(tagIDs)+len(tagNames))

	for _, rawID := range tagIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		if _, err := l.store.GetTagByID(ctx, id); err != nil {
			return nil, fmt.Errorf("%w: tag %s", err, id)
		}
		seen[id] = struct{}{}
		resolved = append(resolved, id)
	}

	for _, rawName := range tagNames {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		existing, err := l.store.FindTagByNameOrAlias(ctx, name)
		if err == nil {
			if _, dup := seen[existing.ID]; !dup {
				seen[existing.ID] = struct{}{}
				resolved = append(resolved, existing.ID)
			}
			continue
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}

		// Zero-friction Draft Tag creation (F-TAG-2 / A05).
		now := l.now()
		draft := domain.Tag{
			ID:        domain.NewID("tag"),
			Name:      name,
			Aliases:   []string{},
			Status:    domain.TagStatusDraft,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := l.store.CreateTag(ctx, draft); err != nil {
			// Handle rare concurrent draft creation gracefully.
			if errors.Is(err, domain.ErrConflict) {
				if raced, findErr := l.store.FindTagByNameOrAlias(ctx, name); findErr == nil {
					if _, dup := seen[raced.ID]; !dup {
						seen[raced.ID] = struct{}{}
						resolved = append(resolved, raced.ID)
					}
					continue
				}
			}
			return nil, err
		}
		seen[draft.ID] = struct{}{}
		resolved = append(resolved, draft.ID)
	}

	return resolved, nil
}

func trimOptionalString(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func isJSONObject(raw string) bool {
	var m map[string]any
	return json.Unmarshal([]byte(raw), &m) == nil && m != nil
}

func fallbackTitleFromURL(normalizedURL string) string {
	s := strings.TrimPrefix(normalizedURL, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimSuffix(s, "/")
	if s == "" {
		return normalizedURL
	}
	return s
}

func buildNoteAddition(suggestedHint, extraNote string) string {
	switch {
	case suggestedHint != "" && extraNote != "":
		return suggestedHint + " — " + extraNote
	case suggestedHint != "":
		return suggestedHint
	default:
		return extraNote
	}
}

func appendMarkdownLine(existing, addition string) string {
	if strings.TrimSpace(existing) == "" {
		return addition
	}
	return strings.TrimRight(existing, "\n") + "\n" + addition
}
