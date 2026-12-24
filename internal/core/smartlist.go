package core

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ogas1024/markhub/internal/domain"
)

// CreateSmartListInput creates a new stateless SmartList query view.
type CreateSmartListInput struct {
	ParentID  *string
	Name      string
	Icon      string
	QueryAST  *domain.SmartListNode
	QueryText string
	ViewMode  domain.SmartListViewMode // optional: inferred from effective AST when empty
	SortBy    string
	SortDir   string
	SortOrder int64
}

// UpdateSmartListInput partially updates a SmartList's hierarchy, metadata, query, or layout.
type UpdateSmartListInput struct {
	ParentIDSet bool
	ParentID    *string
	Name        *string
	Icon        *string
	QueryAST    *domain.SmartListNode
	QueryText   *string
	ViewMode    *domain.SmartListViewMode
	SortBy      *string
	SortDir     *string
	SortOrder   *int64
}

// PreviewSmartListInput evaluates a draft query AST or query expression without persisting anything.
type PreviewSmartListInput struct {
	ParentID  *string
	QueryAST  *domain.SmartListNode
	QueryText string
	SortBy    string
	SortDir   string
	Limit     int
	Offset    int
}

// ListSmartLists returns the full SmartList flat list and nested tree with live active Item counts,
// effective inherited queries, human-readable query text, and broken reference diagnostics.
func (l *Library) ListSmartLists(ctx context.Context, principal domain.Principal) (domain.SmartListTreeResponse, error) {
	if !principal.CanRead() {
		return domain.SmartListTreeResponse{}, domain.ErrForbidden
	}
	lists, err := l.store.ListSmartListsFull(ctx)
	if err != nil {
		return domain.SmartListTreeResponse{}, err
	}
	folders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.SmartListTreeResponse{}, err
	}
	tags, err := l.store.ListTags(ctx)
	if err != nil {
		return domain.SmartListTreeResponse{}, err
	}

	summaries, byID, err := l.buildSmartListSummaries(ctx, lists, folders, tags)
	if err != nil {
		return domain.SmartListTreeResponse{}, err
	}

	childrenByParent := make(map[string][]domain.SmartListSummary, len(summaries))
	for _, sm := range summaries {
		parentKey := ""
		if sm.ParentID != nil {
			if _, ok := byID[*sm.ParentID]; ok {
				parentKey = *sm.ParentID
			}
		}
		childrenByParent[parentKey] = append(childrenByParent[parentKey], sm)
	}

	var buildTree func(parentKey string) []domain.SmartListTreeNode
	buildTree = func(parentKey string) []domain.SmartListTreeNode {
		kids := childrenByParent[parentKey]
		nodes := make([]domain.SmartListTreeNode, 0, len(kids))
		for _, sm := range kids {
			nodes = append(nodes, domain.SmartListTreeNode{
				SmartListSummary: sm,
				Children:         buildTree(sm.ID),
			})
		}
		return nodes
	}

	return domain.SmartListTreeResponse{
		SmartLists: summaries,
		Tree:       buildTree(""),
	}, nil
}

// GetSmartList returns one SmartList with its effective inherited query and live active Item count.
func (l *Library) GetSmartList(ctx context.Context, principal domain.Principal, id string) (domain.SmartListSummary, error) {
	if !principal.CanRead() {
		return domain.SmartListSummary{}, domain.ErrForbidden
	}
	id = strings.TrimSpace(id)
	lists, err := l.store.ListSmartListsFull(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	byID := indexSmartLists(lists)
	sl, ok := byID[id]
	if !ok {
		return domain.SmartListSummary{}, domain.ErrNotFound
	}
	folders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	tags, err := l.store.ListTags(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	return l.summarizeOneSmartList(ctx, sl, byID, folders, tags)
}

// CreateSmartList validates and persists a stateless SmartList query view.
// When ViewMode is omitted, it is automatically inferred from the effective query (video -> card, repo -> table, else list).
func (l *Library) CreateSmartList(ctx context.Context, principal domain.Principal, in CreateSmartListInput) (domain.SmartListSummary, error) {
	if !principal.CanWrite() {
		return domain.SmartListSummary{}, domain.ErrForbidden
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 128 {
		return domain.SmartListSummary{}, fmt.Errorf("%w: smartlist name must be 1..128 characters", domain.ErrInvalidInput)
	}
	if in.QueryAST != nil && strings.TrimSpace(in.QueryText) != "" {
		return domain.SmartListSummary{}, fmt.Errorf("%w: specify either query_ast or query_text, not both", domain.ErrInvalidInput)
	}

	allLists, err := l.store.ListSmartListsFull(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	byID := indexSmartLists(allLists)

	parentID := trimOptionalString(in.ParentID)
	if parentID != nil {
		if _, ok := byID[*parentID]; !ok {
			return domain.SmartListSummary{}, fmt.Errorf("%w: parent smartlist %q not found", domain.ErrNotFound, *parentID)
		}
	}

	folders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	tags, err := l.store.ListTags(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}

	var rawNode domain.SmartListNode
	if strings.TrimSpace(in.QueryText) != "" {
		parsed, err := ParseSmartListQueryExpression(in.QueryText, folders, tags)
		if err != nil {
			return domain.SmartListSummary{}, err
		}
		rawNode = parsed
	} else if in.QueryAST != nil {
		rawNode = *in.QueryAST
	}

	normAST, astJSON, err := ValidateAndNormalizeSmartListNode(rawNode)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	if err := validateSmartListReferencesExist(&normAST, folders, tags, nil, nil); err != nil {
		return domain.SmartListSummary{}, err
	}

	effective := computeEffectiveSmartListAST(parentID, normAST, byID)
	viewMode := in.ViewMode
	if viewMode == "" {
		viewMode = domain.InferSmartListViewMode(&effective)
	} else if !viewMode.Valid() {
		return domain.SmartListSummary{}, fmt.Errorf("%w: invalid view_mode %q", domain.ErrInvalidInput, viewMode)
	}

	sortBy, sortDir, err := normalizeSmartListSort(in.SortBy, in.SortDir)
	if err != nil {
		return domain.SmartListSummary{}, err
	}

	now := l.now()
	sl := domain.SmartList{
		ID:           domain.NewID("smt"),
		ParentID:     parentID,
		Name:         name,
		Icon:         strings.TrimSpace(in.Icon),
		QueryAST:     normAST,
		QueryASTJSON: astJSON,
		ViewMode:     viewMode,
		SortBy:       sortBy,
		SortDir:      sortDir,
		SortOrder:    in.SortOrder,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := l.store.CreateSmartList(ctx, sl); err != nil {
		return domain.SmartListSummary{}, err
	}

	byID[sl.ID] = sl
	return l.summarizeOneSmartList(ctx, sl, byID, folders, tags)
}

// UpdateSmartList updates a SmartList's hierarchy, metadata, query, or layout preferences.
func (l *Library) UpdateSmartList(ctx context.Context, principal domain.Principal, id string, in UpdateSmartListInput) (domain.SmartListSummary, error) {
	if !principal.CanWrite() {
		return domain.SmartListSummary{}, domain.ErrForbidden
	}
	id = strings.TrimSpace(id)
	if in.QueryAST != nil && in.QueryText != nil {
		return domain.SmartListSummary{}, fmt.Errorf("%w: specify either query_ast or query_text, not both", domain.ErrInvalidInput)
	}

	allLists, err := l.store.ListSmartListsFull(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	byID := indexSmartLists(allLists)
	sl, ok := byID[id]
	if !ok {
		return domain.SmartListSummary{}, domain.ErrNotFound
	}

	folders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	tags, err := l.store.ListTags(ctx)
	if err != nil {
		return domain.SmartListSummary{}, err
	}

	if in.ParentIDSet {
		newParent := trimOptionalString(in.ParentID)
		if newParent != nil {
			if *newParent == sl.ID {
				return domain.SmartListSummary{}, fmt.Errorf("%w: smartlist cannot be its own parent", domain.ErrInvalidInput)
			}
			if _, exists := byID[*newParent]; !exists {
				return domain.SmartListSummary{}, fmt.Errorf("%w: parent smartlist %q not found", domain.ErrNotFound, *newParent)
			}
			if isSmartListDescendant(byID, sl.ID, *newParent) {
				return domain.SmartListSummary{}, fmt.Errorf("%w: cannot move smartlist into its own descendant", domain.ErrInvalidInput)
			}
		}
		sl.ParentID = newParent
	}

	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 128 {
			return domain.SmartListSummary{}, fmt.Errorf("%w: smartlist name must be 1..128 characters", domain.ErrInvalidInput)
		}
		sl.Name = name
	}
	if in.Icon != nil {
		sl.Icon = strings.TrimSpace(*in.Icon)
	}
	if in.SortOrder != nil {
		sl.SortOrder = *in.SortOrder
	}

	if in.QueryAST != nil || in.QueryText != nil {
		oldFolderIDs, oldTagIDs := domain.CollectSmartListReferencedIDs(&sl.QueryAST)
		var candidate domain.SmartListNode
		if in.QueryText != nil {
			parsed, err := ParseSmartListQueryExpression(*in.QueryText, folders, tags)
			if err != nil {
				return domain.SmartListSummary{}, err
			}
			candidate = parsed
		} else {
			candidate = *in.QueryAST
		}
		normAST, astJSON, err := ValidateAndNormalizeSmartListNode(candidate)
		if err != nil {
			return domain.SmartListSummary{}, err
		}
		// Allow existing previously-dangling refs to remain if untouched, while rejecting newly-introduced invalid IDs.
		if err := validateSmartListReferencesExist(&normAST, folders, tags, oldFolderIDs, oldTagIDs); err != nil {
			return domain.SmartListSummary{}, err
		}
		sl.QueryAST = normAST
		sl.QueryASTJSON = astJSON
	}

	if in.ViewMode != nil {
		if !in.ViewMode.Valid() {
			return domain.SmartListSummary{}, fmt.Errorf("%w: invalid view_mode %q", domain.ErrInvalidInput, *in.ViewMode)
		}
		sl.ViewMode = *in.ViewMode
	}

	if in.SortBy != nil || in.SortDir != nil {
		nextSortBy := sl.SortBy
		nextSortDir := sl.SortDir
		if in.SortBy != nil {
			nextSortBy = *in.SortBy
		}
		if in.SortDir != nil {
			nextSortDir = *in.SortDir
		}
		sortBy, sortDir, err := normalizeSmartListSort(nextSortBy, nextSortDir)
		if err != nil {
			return domain.SmartListSummary{}, err
		}
		sl.SortBy = sortBy
		sl.SortDir = sortDir
	}

	sl.UpdatedAt = l.now()
	if err := l.store.UpdateSmartList(ctx, sl); err != nil {
		return domain.SmartListSummary{}, err
	}

	byID[sl.ID] = sl
	return l.summarizeOneSmartList(ctx, sl, byID, folders, tags)
}

// DeleteSmartList deletes a SmartList (cascading to child SmartLists). Items are never affected.
func (l *Library) DeleteSmartList(ctx context.Context, principal domain.Principal, id string) error {
	if !principal.CanWrite() {
		return domain.ErrForbidden
	}
	return l.store.DeleteSmartList(ctx, strings.TrimSpace(id))
}

// ExecuteSmartList runs a SmartList's effective inherited query (parent chain AND self, plus optional
// extra ad-hoc search query) and returns hydrated, highlight-annotated Items.
func (l *Library) ExecuteSmartList(ctx context.Context, principal domain.Principal, id string, opts domain.SmartListQueryOptions) (domain.SmartListItemsResult, error) {
	if !principal.CanRead() {
		return domain.SmartListItemsResult{}, domain.ErrForbidden
	}
	id = strings.TrimSpace(id)
	allLists, err := l.store.ListSmartListsFull(ctx)
	if err != nil {
		return domain.SmartListItemsResult{}, err
	}
	byID := indexSmartLists(allLists)
	sl, ok := byID[id]
	if !ok {
		return domain.SmartListItemsResult{}, domain.ErrNotFound
	}
	folders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.SmartListItemsResult{}, err
	}
	tags, err := l.store.ListTags(ctx)
	if err != nil {
		return domain.SmartListItemsResult{}, err
	}

	summary, err := l.summarizeOneSmartList(ctx, sl, byID, folders, tags)
	if err != nil {
		return domain.SmartListItemsResult{}, err
	}

	sortBy := strings.TrimSpace(opts.SortBy)
	sortDir := strings.TrimSpace(opts.SortDir)
	if sortBy == "" {
		sortBy = sl.SortBy
		if sortDir == "" {
			sortDir = sl.SortDir
		}
	}
	sortBy, sortDir, err = normalizeSmartListSort(sortBy, sortDir)
	if err != nil {
		return domain.SmartListItemsResult{}, err
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = defaultPageLimit
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	offset := max(opts.Offset, 0)

	execOpts := domain.SmartListQueryOptions{
		ExtraQuery: strings.TrimSpace(opts.ExtraQuery),
		SortBy:     sortBy,
		SortDir:    sortDir,
		Limit:      limit,
		Offset:     offset,
	}
	items, total, err := l.store.QuerySmartListItems(ctx, summary.EffectiveQueryAST, execOpts, l.now())
	if err != nil {
		return domain.SmartListItemsResult{}, err
	}

	attachSmartListHighlights(items, &summary.EffectiveQueryAST, execOpts.ExtraQuery)

	return domain.SmartListItemsResult{
		SmartList: summary,
		Items:     items,
		Total:     total,
		Limit:     limit,
		Offset:    offset,
	}, nil
}

// PreviewSmartList evaluates a draft SmartList query (AST or text expression, optionally under a parent)
// without persisting anything, returning matched Items, total count, canonical AST, and inferred view_mode.
func (l *Library) PreviewSmartList(ctx context.Context, principal domain.Principal, in PreviewSmartListInput) (domain.SmartListPreviewResult, error) {
	if !principal.CanRead() {
		return domain.SmartListPreviewResult{}, domain.ErrForbidden
	}
	if in.QueryAST != nil && strings.TrimSpace(in.QueryText) != "" {
		return domain.SmartListPreviewResult{}, fmt.Errorf("%w: specify either query_ast or query_text, not both", domain.ErrInvalidInput)
	}

	folders, err := l.store.ListFolders(ctx)
	if err != nil {
		return domain.SmartListPreviewResult{}, err
	}
	tags, err := l.store.ListTags(ctx)
	if err != nil {
		return domain.SmartListPreviewResult{}, err
	}

	var byID map[string]domain.SmartList
	parentID := trimOptionalString(in.ParentID)
	if parentID != nil {
		allLists, err := l.store.ListSmartListsFull(ctx)
		if err != nil {
			return domain.SmartListPreviewResult{}, err
		}
		byID = indexSmartLists(allLists)
		if _, ok := byID[*parentID]; !ok {
			return domain.SmartListPreviewResult{}, fmt.Errorf("%w: parent smartlist %q not found", domain.ErrNotFound, *parentID)
		}
	}

	var rawNode domain.SmartListNode
	if strings.TrimSpace(in.QueryText) != "" {
		parsed, err := ParseSmartListQueryExpression(in.QueryText, folders, tags)
		if err != nil {
			return domain.SmartListPreviewResult{}, err
		}
		rawNode = parsed
	} else if in.QueryAST != nil {
		rawNode = *in.QueryAST
	}

	normAST, _, err := ValidateAndNormalizeSmartListNode(rawNode)
	if err != nil {
		return domain.SmartListPreviewResult{}, err
	}

	effective := computeEffectiveSmartListAST(parentID, normAST, byID)
	sortBy, sortDir, err := normalizeSmartListSort(in.SortBy, in.SortDir)
	if err != nil {
		return domain.SmartListPreviewResult{}, err
	}

	limit := in.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	offset := max(in.Offset, 0)

	items, total, err := l.store.QuerySmartListItems(ctx, effective, domain.SmartListQueryOptions{
		SortBy:  sortBy,
		SortDir: sortDir,
		Limit:   limit,
		Offset:  offset,
	}, l.now())
	if err != nil {
		return domain.SmartListPreviewResult{}, err
	}

	attachSmartListHighlights(items, &effective, "")

	return domain.SmartListPreviewResult{
		QueryAST:          normAST,
		EffectiveQueryAST: effective,
		QueryText:         FormatSmartListQuery(&normAST, folders, tags),
		EffectiveText:     FormatSmartListQuery(&effective, folders, tags),
		InferredViewMode:  domain.InferSmartListViewMode(&effective),
		Items:             items,
		Total:             total,
		Limit:             limit,
		Offset:            offset,
	}, nil
}

// ---------- Helpers ----------

func (l *Library) buildSmartListSummaries(
	ctx context.Context,
	lists []domain.SmartList,
	folders []domain.Folder,
	tags []domain.Tag,
) ([]domain.SmartListSummary, map[string]domain.SmartList, error) {
	byID := indexSmartLists(lists)
	out := make([]domain.SmartListSummary, 0, len(lists))
	for _, sl := range lists {
		sm, err := l.summarizeOneSmartList(ctx, sl, byID, folders, tags)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, sm)
	}
	return out, byID, nil
}

func (l *Library) summarizeOneSmartList(
	ctx context.Context,
	sl domain.SmartList,
	byID map[string]domain.SmartList,
	folders []domain.Folder,
	tags []domain.Tag,
) (domain.SmartListSummary, error) {
	effective := computeEffectiveSmartListAST(sl.ParentID, sl.QueryAST, byID)
	count, err := l.store.CountSmartListItems(ctx, effective, l.now())
	if err != nil {
		return domain.SmartListSummary{}, err
	}
	missingFolders, missingTags := findMissingSmartListRefs(&effective, folders, tags)
	return domain.SmartListSummary{
		SmartList:         sl,
		EffectiveQueryAST: effective,
		QueryText:         FormatSmartListQuery(&sl.QueryAST, folders, tags),
		EffectiveText:     FormatSmartListQuery(&effective, folders, tags),
		ItemCount:         count,
		MissingFolderIDs:  missingFolders,
		MissingTagIDs:     missingTags,
	}, nil
}

func indexSmartLists(lists []domain.SmartList) map[string]domain.SmartList {
	byID := make(map[string]domain.SmartList, len(lists))
	for _, sl := range lists {
		byID[sl.ID] = sl
	}
	return byID
}

// computeEffectiveSmartListAST builds root -> ... -> parent -> self combined with logical AND.
func computeEffectiveSmartListAST(parentID *string, selfAST domain.SmartListNode, byID map[string]domain.SmartList) domain.SmartListNode {
	var chain []*domain.SmartListNode
	seen := make(map[string]struct{})
	cur := parentID
	for cur != nil && *cur != "" {
		if _, dup := seen[*cur]; dup {
			break
		}
		seen[*cur] = struct{}{}
		parent, ok := byID[*cur]
		if !ok {
			break
		}
		astCopy := parent.QueryAST.Clone()
		chain = append(chain, astCopy)
		cur = parent.ParentID
	}
	slices.Reverse(chain)
	chain = append(chain, selfAST.Clone())
	return domain.CombineSmartListNodes(chain...)
}

func isSmartListDescendant(byID map[string]domain.SmartList, ancestorID, candidateID string) bool {
	seen := make(map[string]struct{})
	cur := candidateID
	for cur != "" {
		if cur == ancestorID {
			return true
		}
		if _, dup := seen[cur]; dup {
			return false
		}
		seen[cur] = struct{}{}
		sl, ok := byID[cur]
		if !ok || sl.ParentID == nil {
			return false
		}
		cur = *sl.ParentID
	}
	return false
}

func validateSmartListReferencesExist(
	ast *domain.SmartListNode,
	folders []domain.Folder,
	tags []domain.Tag,
	allowExistingFolders []string,
	allowExistingTags []string,
) error {
	folderSet := make(map[string]struct{}, len(folders)+len(allowExistingFolders))
	for _, f := range folders {
		folderSet[f.ID] = struct{}{}
	}
	for _, id := range allowExistingFolders {
		folderSet[id] = struct{}{}
	}
	tagSet := make(map[string]struct{}, len(tags)+len(allowExistingTags))
	for _, t := range tags {
		tagSet[t.ID] = struct{}{}
	}
	for _, id := range allowExistingTags {
		tagSet[id] = struct{}{}
	}

	refFolders, refTags := domain.CollectSmartListReferencedIDs(ast)
	for _, fid := range refFolders {
		if _, ok := folderSet[fid]; !ok {
			return fmt.Errorf("%w: referenced folder %q not found", domain.ErrNotFound, fid)
		}
	}
	for _, tid := range refTags {
		if _, ok := tagSet[tid]; !ok {
			return fmt.Errorf("%w: referenced tag %q not found", domain.ErrNotFound, tid)
		}
	}
	return nil
}

func findMissingSmartListRefs(ast *domain.SmartListNode, folders []domain.Folder, tags []domain.Tag) ([]string, []string) {
	folderSet := make(map[string]struct{}, len(folders))
	for _, f := range folders {
		folderSet[f.ID] = struct{}{}
	}
	tagSet := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		tagSet[t.ID] = struct{}{}
	}
	refFolders, refTags := domain.CollectSmartListReferencedIDs(ast)
	var missingFolders, missingTags []string
	for _, fid := range refFolders {
		if _, ok := folderSet[fid]; !ok {
			missingFolders = append(missingFolders, fid)
		}
	}
	for _, tid := range refTags {
		if _, ok := tagSet[tid]; !ok {
			missingTags = append(missingTags, tid)
		}
	}
	return missingFolders, missingTags
}

func normalizeSmartListSort(sortBy, sortDir string) (string, string, error) {
	sb := strings.ToLower(strings.TrimSpace(sortBy))
	if sb == "" {
		sb = "created_at"
	}
	if !domain.ValidSmartListSortBy(sb) {
		return "", "", fmt.Errorf("%w: invalid sort_by %q", domain.ErrInvalidInput, sortBy)
	}
	sd := strings.ToLower(strings.TrimSpace(sortDir))
	if sd == "" {
		if sb == "title" {
			sd = "asc"
		} else {
			sd = "desc"
		}
	}
	if sd != "asc" && sd != "desc" {
		return "", "", fmt.Errorf("%w: invalid sort_dir %q", domain.ErrInvalidInput, sortDir)
	}
	return sb, sd, nil
}

func attachSmartListHighlights(items []domain.Item, effective *domain.SmartListNode, extraQuery string) {
	keywords := domain.CollectSmartListPositiveKeywords(effective)
	if strings.TrimSpace(extraQuery) != "" {
		keywords = append(keywords, strings.TrimSpace(extraQuery))
	}
	combined := strings.TrimSpace(strings.Join(keywords, " "))
	if combined == "" {
		return
	}
	for i := range items {
		items[i].Matches = ComputeSearchMatches(items[i], combined)
	}
}
