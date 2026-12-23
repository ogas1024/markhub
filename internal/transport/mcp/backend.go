package mcp

import (
	"context"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/transport/cli"
)

type principalCtxKey struct{}
type requestBaseURLCtxKey struct{}

// WithPrincipal attaches an authenticated Principal to ctx for in-process MCP handlers.
func WithPrincipal(ctx context.Context, p domain.Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

func principalFromCtx(ctx context.Context) (domain.Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(domain.Principal)
	return p, ok
}

func withRequestBaseURL(ctx context.Context, baseURL string) context.Context {
	return context.WithValue(ctx, requestBaseURLCtxKey{}, strings.TrimRight(strings.TrimSpace(baseURL), "/"))
}

func requestBaseURLFromCtx(ctx context.Context) string {
	v, _ := ctx.Value(requestBaseURLCtxKey{}).(string)
	return v
}

// Backend is the thin seam shared by both in-process /mcp (core) and local --stdio (remote REST).
type Backend interface {
	GetGuide(ctx context.Context) (GuideOutput, error)
	UpdateGuide(ctx context.Context, markdown string) (GuideOutput, error)
	ExportLibraryDigest(ctx context.Context, in ExportDigestInput) (ExportDigestOutput, error)
	ExportStructureYAML(ctx context.Context, includeItems bool) (ExportStructureOutput, error)
	SearchItems(ctx context.Context, in SearchItemsInput) (SearchItemsOutput, error)
	GetItemDetail(ctx context.Context, itemID string) (ItemDetailOutput, error)
	ListDraftTags(ctx context.Context, in ListDraftTagsInput) (ListDraftTagsOutput, error)
	ProposeStructurePlan(ctx context.Context, in ProposePlanInput) (ProposePlanOutput, cli.PendingPlan, error)
	ApplyPlan(ctx context.Context, planID string) (ApplyPlanOutput, error)
	ListSnapshots(ctx context.Context, limit, offset int) (ListSnapshotsOutput, error)
	RestoreSnapshot(ctx context.Context, in RestoreSnapshotInput) (RestoreSnapshotOutput, error)
	BatchUpdateItems(ctx context.Context, in BatchUpdateResolvedInput) (BatchUpdateOutput, error)
}

// ---------- Tool Input & Output Types ----------

type EmptyInput struct{}

type GuideOutput struct {
	Markdown  string     `json:"markdown" jsonschema:"Personal organization Guide in Markdown format"`
	UpdatedAt *time.Time `json:"updated_at,omitempty" jsonschema:"Last update timestamp (RFC3339)"`
}

type UpdateGuideInput struct {
	Markdown string `json:"markdown" jsonschema:"Full replacement Markdown content for the personal organization Guide"`
}

type ExportDigestInput struct {
	FolderID          string `json:"folder_id,omitempty" jsonschema:"Optional Folder ID to scope the digest"`
	IncludeSubfolders *bool  `json:"include_subfolders,omitempty" jsonschema:"Include nested child folders when folder_id is set (default true)"`
	Inbox             bool   `json:"inbox,omitempty" jsonschema:"When true, only export Inbox items (items without a Folder)"`
	TagID             string `json:"tag_id,omitempty" jsonschema:"Optional Tag ID filter (includes 2-level child tags)"`
	Platform          string `json:"platform,omitempty" jsonschema:"Optional Platform filter (e.g. github, bilibili, youtube, x, linuxdo, web)"`
	Kind              string `json:"kind,omitempty" jsonschema:"Optional Kind filter: video, repo, account, or link"`
}

type ExportDigestOutput struct {
	ItemCount int    `json:"item_count" jsonschema:"Number of active Items included in the digest"`
	NDJSON    string `json:"ndjson" jsonschema:"Compact newline-delimited JSON (NDJSON) library digest"`
}

type ExportStructureInput struct {
	IncludeItems *bool `json:"include_items,omitempty" jsonschema:"Include active Item folder/tag assignments in structure.yaml (default true)"`
}

type ExportStructureOutput struct {
	StructureVersion int64  `json:"structure_version" jsonschema:"Current monotonic structure_version (use as base_version in structure.yaml)"`
	YAML             string `json:"yaml" jsonschema:"Current declarative structure.yaml"`
}

type SearchItemsInput struct {
	Query             string `json:"query,omitempty" jsonschema:"Metadata search query (matches title, URL, Note, bilingual tags/aliases, keywords, README, AI summary)"`
	FolderID          string `json:"folder_id,omitempty" jsonschema:"Optional Folder ID filter"`
	IncludeSubfolders *bool  `json:"include_subfolders,omitempty" jsonschema:"Include nested child folders when folder_id is set (default true)"`
	Inbox             bool   `json:"inbox,omitempty" jsonschema:"When true, only search Inbox items"`
	Trash             bool   `json:"trash,omitempty" jsonschema:"When true, search trashed items instead of active items"`
	TagID             string `json:"tag_id,omitempty" jsonschema:"Optional Tag ID filter (includes 2-level child tags)"`
	Platform          string `json:"platform,omitempty" jsonschema:"Optional Platform filter"`
	Kind              string `json:"kind,omitempty" jsonschema:"Optional Kind filter: video, repo, account, or link"`
	SortBy            string `json:"sort_by,omitempty" jsonschema:"Sort field: created_at, updated_at, title, or source_created_at"`
	SortDir           string `json:"sort_dir,omitempty" jsonschema:"Sort direction: asc or desc"`
	Limit             int    `json:"limit,omitempty" jsonschema:"Page size (default 20, max 200)"`
	Offset            int    `json:"offset,omitempty" jsonschema:"Pagination offset (default 0)"`
}

type SearchItemHit struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	URL        string            `json:"url"`
	Platform   string            `json:"platform"`
	Kind       string            `json:"kind"`
	FolderID   *string           `json:"folder_id,omitempty"`
	FolderName string            `json:"folder_name,omitempty"`
	Tags       []string          `json:"tags"`
	AISummary  string            `json:"ai_summary,omitempty"`
	HasNote    bool              `json:"has_note"`
	Matches    []cli.SearchMatch `json:"matches,omitempty"`
}

type SearchItemsOutput struct {
	Items  []SearchItemHit `json:"items"`
	Total  int64           `json:"total"`
	Limit  int             `json:"limit"`
	Offset int             `json:"offset"`
}

type GetItemDetailInput struct {
	ItemID string `json:"item_id" jsonschema:"Item ID (e.g. itm_01J...)"`
}

type ItemDetailOutput struct {
	Item cli.Item `json:"item"`
}

type ListDraftTagsInput struct {
	Query       string `json:"query,omitempty" jsonschema:"Optional bilingual search filter across name_en, name_zh, and aliases"`
	Limit       int    `json:"limit,omitempty" jsonschema:"Maximum number of Draft Tags to return (default 50, max 200)"`
	SampleLimit int    `json:"sample_limit,omitempty" jsonschema:"Number of sample Items to include per Draft Tag (default 3, 0 to omit, max 10)"`
}

type DraftTagSampleItem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Platform   string `json:"platform"`
	Kind       string `json:"kind"`
	FolderName string `json:"folder_name,omitempty"`
	URL        string `json:"url"`
}

type DraftTagEntry struct {
	ID             string               `json:"id"`
	ParentID       *string              `json:"parent_id,omitempty"`
	NameEN         string               `json:"name_en"`
	NameZH         string               `json:"name_zh,omitempty"`
	Aliases        []string             `json:"aliases"`
	Description    string               `json:"description,omitempty"`
	ItemCount      int64                `json:"item_count"`
	TotalItemCount int64                `json:"total_item_count"`
	CreatedAt      time.Time            `json:"created_at"`
	SampleItems    []DraftTagSampleItem `json:"sample_items"`
}

type ListDraftTagsOutput struct {
	Stats     cli.DraftTagStats `json:"stats"`
	DraftTags []DraftTagEntry   `json:"draft_tags"`
	Total     int               `json:"total"`
}

type ProposePlanInput struct {
	YAML  string `json:"yaml" jsonschema:"Target structure.yaml content (must match current base_version; note and delete fields are forbidden)"`
	Title string `json:"title,omitempty" jsonschema:"Optional plan title override (defaults to YAML intent)"`
}

type ProposePlanOutput struct {
	PlanID                  string                `json:"plan_id"`
	Title                   string                `json:"title"`
	Status                  string                `json:"status"`
	BaseVersion             int64                 `json:"base_version"`
	CurrentStructureVersion int64                 `json:"current_structure_version"`
	Intent                  string                `json:"intent,omitempty"`
	ItemMode                string                `json:"item_mode"`
	PreviewPath             string                `json:"preview_path"`
	PreviewURL              string                `json:"preview_url"`
	Summary                 cli.PlanDiffSummary   `json:"summary"`
	FolderChanges           []cli.FolderChange    `json:"folder_changes"`
	TagChanges              []cli.TagChange       `json:"tag_changes"`
	ItemMoves               []cli.ItemMoveGroup   `json:"item_moves"`
	ItemRetagSamples        []cli.ItemRetagSample `json:"item_retag_samples,omitempty"`
}

type ApplyPlanInput struct {
	PlanID string `json:"plan_id" jsonschema:"PendingPlan ID (e.g. pln_01J...) to apply atomically"`
}

type ApplyPlanOutput struct {
	PlanID           string              `json:"plan_id"`
	Title            string              `json:"title"`
	Status           string              `json:"status"`
	StructureVersion int64               `json:"structure_version"`
	SnapshotID       string              `json:"snapshot_id"`
	SnapshotTrigger  string              `json:"snapshot_trigger"`
	Summary          cli.PlanDiffSummary `json:"summary"`
}

type ListSnapshotsInput struct {
	Limit  int `json:"limit,omitempty" jsonschema:"Maximum number of snapshots to return (default 20, max 200)"`
	Offset int `json:"offset,omitempty" jsonschema:"Pagination offset (default 0)"`
}

type ListSnapshotsOutput struct {
	Snapshots []cli.SnapshotSummary `json:"snapshots"`
	Total     int64                 `json:"total"`
	Limit     int                   `json:"limit"`
	Offset    int                   `json:"offset"`
}

type RestoreSnapshotInput struct {
	SnapshotID   string `json:"snapshot_id" jsonschema:"StructureSnapshot ID (e.g. snp_01J...) to restore"`
	Label        string `json:"label,omitempty" jsonschema:"Optional label for the automatic pre_rollback snapshot"`
	RestoreGuide bool   `json:"restore_guide,omitempty" jsonschema:"When true, also restore the snapshot's archived Guide Markdown"`
}

type RestoreSnapshotOutput struct {
	RestoredSnapshotID    string              `json:"restored_snapshot_id"`
	PreRollbackSnapshotID string              `json:"pre_rollback_snapshot_id"`
	StructureVersion      int64               `json:"structure_version"`
	Summary               cli.PlanDiffSummary `json:"summary"`
	GuideRestored         bool                `json:"guide_restored"`
	ItemsMissingCount     int                 `json:"items_missing_count"`
	ItemsPreservedCount   int                 `json:"items_preserved_count"`
}

// BatchUpdateInput is the MCP tool input schema for batch_update_items.
// It intentionally contains NO note, title, or delete fields (Agent safety redline).
type BatchUpdateInput struct {
	ItemIDs         []string `json:"item_ids" jsonschema:"Item IDs to update (1..500 items)"`
	FolderID        *string  `json:"folder_id,omitempty" jsonschema:"Target Folder ID (omit to leave Folder unchanged; use move_to_inbox=true to move to Inbox)"`
	MoveToInbox     bool     `json:"move_to_inbox,omitempty" jsonschema:"When true, moves all matched Items to Inbox (folder_id = null); mutually exclusive with folder_id"`
	SetTags         []string `json:"set_tags,omitempty" jsonschema:"Replace Tags on matched Items (IDs, name_en, name_zh, or aliases); mutually exclusive with add_tags/remove_tags"`
	ClearTags       bool     `json:"clear_tags,omitempty" jsonschema:"When true, clears all Tags on matched Items; mutually exclusive with set_tags/add_tags/remove_tags"`
	AddTags         []string `json:"add_tags,omitempty" jsonschema:"Tags to add to matched Items"`
	RemoveTags      []string `json:"remove_tags,omitempty" jsonschema:"Tags to remove from matched Items"`
	CreateDraftTags bool     `json:"create_draft_tags,omitempty" jsonschema:"When true, unknown tag names in set_tags/add_tags auto-create Draft Tags"`
	DryRun          bool     `json:"dry_run,omitempty" jsonschema:"When true, validates and previews changes without mutating the database"`
}

type BatchUpdateResolvedInput struct {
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

type BatchUpdateOutput struct {
	DryRun           bool                  `json:"dry_run"`
	MatchedCount     int                   `json:"matched_count"`
	UpdatedCount     int                   `json:"updated_count"`
	ItemsMoved       int                   `json:"items_moved"`
	ItemsRetagged    int                   `json:"items_retagged"`
	CreatedDraftTags []string              `json:"created_draft_tags,omitempty"`
	StructureVersion int64                 `json:"structure_version"`
	Changes          []cli.BatchItemChange `json:"changes"`
}

func resolvePreviewURL(baseURL, previewPath string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return previewPath
	}
	if strings.HasPrefix(previewPath, "http://") || strings.HasPrefix(previewPath, "https://") {
		return previewPath
	}
	if !strings.HasPrefix(previewPath, "/") {
		previewPath = "/" + previewPath
	}
	return base + previewPath
}

func clampSampleLimit(v int, explicit bool) int {
	if !explicit {
		return 3
	}
	if v < 0 {
		return 0
	}
	if v > 10 {
		return 10
	}
	return v
}

func clampLimit(v, def, maxVal int) int {
	if v <= 0 {
		return def
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
