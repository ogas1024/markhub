package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPTimeout    = 60 * time.Second
	maxExportResponseSize = 64 << 20 // 64 MiB for large digest / structure.yaml exports
	maxJSONResponseSize   = 32 << 20 // 32 MiB for JSON payloads
	maxErrorBodySize      = 64 << 10 // 64 KiB for error responses
)

// ClientConfig configures a remote MarkHub REST API client.
type ClientConfig struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	UserAgent  string
}

// Client talks to a remote MarkHub server over HTTP/HTTPS using a Bearer API Token.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	userAgent  string
}

// APIError captures non-2xx HTTP responses returned by MarkHub (RFC 9457 Problem Details).
type APIError struct {
	StatusCode int
	Title      string
	Detail     string
	Errors     []string
}

func (e *APIError) Error() string {
	var parts []string
	if e.Title != "" {
		parts = append(parts, e.Title)
	}
	if e.Detail != "" && !strings.EqualFold(e.Detail, e.Title) {
		parts = append(parts, e.Detail)
	}
	if len(e.Errors) > 0 {
		parts = append(parts, strings.Join(e.Errors, "; "))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("HTTP %d %s", e.StatusCode, http.StatusText(e.StatusCode))
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, strings.Join(parts, ": "))
}

// IsStatus reports whether err wraps an APIError with the given HTTP status code.
func IsStatus(err error, code int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == code
}

// NewClient validates BaseURL + Token and returns a configured remote MarkHub API client.
func NewClient(cfg ClientConfig) (*Client, error) {
	rawURL := strings.TrimSpace(cfg.BaseURL)
	if rawURL == "" {
		return nil, errors.New("MARKHUB_URL is required (set MARKHUB_URL or pass --url)")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid MARKHUB_URL %q: must be an http:// or https:// URL", rawURL)
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, errors.New("MARKHUB_TOKEN is required (set MARKHUB_TOKEN or pass --token)")
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultHTTPTimeout}
	}
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "markhub-cli"
	}
	return &Client{
		baseURL:    strings.TrimRight(rawURL, "/"),
		token:      token,
		httpClient: hc,
		userAgent:  ua,
	}, nil
}

// BaseURL returns the normalized server base URL without trailing slash.
func (c *Client) BaseURL() string {
	return c.baseURL
}

// PreviewURL resolves a relative Web preview path (e.g. "/plans/pln_...") against BaseURL.
func (c *Client) PreviewURL(previewPath string) string {
	if previewPath == "" {
		return c.baseURL
	}
	if strings.HasPrefix(previewPath, "http://") || strings.HasPrefix(previewPath, "https://") {
		return previewPath
	}
	if !strings.HasPrefix(previewPath, "/") {
		previewPath = "/" + previewPath
	}
	return c.baseURL + previewPath
}

// ---------- Remote API Wire DTOs ----------

type AuthMeResponse struct {
	Actor       string `json:"actor"`
	AuthMethod  string `json:"auth_method"`
	Scope       string `json:"scope"`
	TOTPEnabled bool   `json:"totp_enabled"`
}

type GuideResponse struct {
	Markdown  string     `json:"markdown"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

type StartPageConfigResponse struct {
	SchemaVersion   int               `json:"schema_version"`
	DefaultPresetID string            `json:"default_preset_id"`
	Presets         []json.RawMessage `json:"presets"`
	UpdatedAt       *time.Time        `json:"updated_at,omitempty"`
}

type DigestQuery struct {
	FolderID          string
	IncludeSubfolders *bool
	Inbox             bool
	TagID             string
	Platform          string
	Kind              string
}

type TextRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type SearchMatch struct {
	Field   string      `json:"field"`
	Snippet string      `json:"snippet"`
	Ranges  []TextRange `json:"ranges,omitempty"`
}

type Tag struct {
	ID             string    `json:"id"`
	ParentID       *string   `json:"parent_id,omitempty"`
	Name           string    `json:"name"`
	Aliases        []string  `json:"aliases"`
	Status         string    `json:"status"`
	Description    string    `json:"description"`
	ItemCount      int64     `json:"item_count,omitempty"`
	TotalItemCount int64     `json:"total_item_count,omitempty"`
	MatchedBy      string    `json:"matched_by,omitempty"`
	MatchedAliases []string  `json:"matched_aliases,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type DraftTagStats struct {
	FormalCount       int64      `json:"formal_count"`
	DraftCount        int64      `json:"draft_count"`
	OverdueDraftCount int64      `json:"overdue_draft_count"`
	NeedsCleanup      bool       `json:"needs_cleanup"`
	OldestDraftAt     *time.Time `json:"oldest_draft_at,omitempty"`
}

type ListTagsResponse struct {
	Tags  []Tag         `json:"tags"`
	Stats DraftTagStats `json:"stats"`
}

type CreateTagRequest struct {
	ParentID    *string
	Name        string
	Aliases     []string
	Status      string
	Description string
}

type UpdateTagRequest struct {
	ParentIDSet        bool
	ParentID           *string
	Name               *string
	KeepOldNameAsAlias bool
	AliasesSet         bool
	Aliases            []string
	AddAliases         []string
	RemoveAliases      []string
	PromoteAlias       *string
	Status             *string
	Description        *string
}

type MergeTagRequest struct {
	TargetTagID string
	AddAsAlias  bool
}

type Item struct {
	ID                 string         `json:"id"`
	URL                string         `json:"url"`
	CanonicalKey       string         `json:"canonical_key"`
	Platform           string         `json:"platform"`
	Kind               string         `json:"kind"`
	ExternalID         *string        `json:"external_id,omitempty"`
	Title              string         `json:"title"`
	OriginalTitle      string         `json:"original_title"`
	Note               string         `json:"note"`
	FolderID           *string        `json:"folder_id,omitempty"`
	FolderName         string         `json:"folder_name,omitempty"`
	ThumbnailPath      string         `json:"thumbnail_path,omitempty"`
	ThumbnailSourceURL string         `json:"thumbnail_source_url,omitempty"`
	AISummary          string         `json:"ai_summary,omitempty"`
	Keywords           string         `json:"keywords,omitempty"`
	Meta               map[string]any `json:"meta"`
	CaptureChannel     string         `json:"capture_channel"`
	SourceCreatedAt    *time.Time     `json:"source_created_at,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          *time.Time     `json:"deleted_at,omitempty"`
	Tags               []Tag          `json:"tags"`
	Matches            []SearchMatch  `json:"matches,omitempty"`
}

type SearchItemsQuery struct {
	FolderID          string
	IncludeSubfolders *bool
	Inbox             bool
	Trash             bool
	TagID             string
	Platform          string
	Kind              string
	Query             string
	SortBy            string
	SortDir           string
	Limit             int
	Offset            int
}

type ListItemsResponse struct {
	Items  []Item `json:"items"`
	Total  int64  `json:"total"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

type PlanDiffSummary struct {
	FoldersCreated int `json:"folders_created"`
	FoldersUpdated int `json:"folders_updated"`
	FoldersDeleted int `json:"folders_deleted"`
	TagsCreated    int `json:"tags_created"`
	TagsPromoted   int `json:"tags_promoted"`
	TagsUpdated    int `json:"tags_updated"`
	TagsMerged     int `json:"tags_merged"`
	TagsDeleted    int `json:"tags_deleted"`
	ItemsMoved     int `json:"items_moved"`
	ItemsRetagged  int `json:"items_retagged"`
	TotalItemOps   int `json:"total_item_ops"`
}

type DiffFolderNode struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Icon      string           `json:"icon,omitempty"`
	IsPrivate bool             `json:"is_private,omitempty"`
	ItemCount int              `json:"item_count"`
	Change    string           `json:"change,omitempty"`
	Children  []DiffFolderNode `json:"children,omitempty"`
}

type FolderChange struct {
	Action  string `json:"action"`
	ID      string `json:"id"`
	OldPath string `json:"old_path,omitempty"`
	NewPath string `json:"new_path,omitempty"`
	OldName string `json:"old_name,omitempty"`
	NewName string `json:"new_name,omitempty"`
}

type TagChange struct {
	Action        string   `json:"action"`
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	OldName       string   `json:"old_name,omitempty"`
	OldStatus     string   `json:"old_status,omitempty"`
	NewStatus     string   `json:"new_status,omitempty"`
	IntoID        string   `json:"into_id,omitempty"`
	IntoName      string   `json:"into_name,omitempty"`
	AddAsAlias    bool     `json:"add_as_alias,omitempty"`
	AffectedItems int      `json:"affected_items,omitempty"`
	Details       []string `json:"details,omitempty"`
}

type ItemMoveSample struct {
	ItemID   string `json:"item_id"`
	Title    string `json:"title"`
	Platform string `json:"platform"`
	Kind     string `json:"kind"`
}

type ItemMoveGroup struct {
	FromFolderID   *string          `json:"from_folder_id,omitempty"`
	FromFolderPath string           `json:"from_folder_path"`
	ToFolderID     *string          `json:"to_folder_id,omitempty"`
	ToFolderPath   string           `json:"to_folder_path"`
	Count          int              `json:"count"`
	Samples        []ItemMoveSample `json:"samples"`
}

type ItemRetagSample struct {
	ItemID      string   `json:"item_id"`
	Title       string   `json:"title"`
	AddedTags   []string `json:"added_tags,omitempty"`
	RemovedTags []string `json:"removed_tags,omitempty"`
}

type PlanWarning struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	ItemID     string `json:"item_id,omitempty"`
	ItemTitle  string `json:"item_title,omitempty"`
	FolderID   string `json:"folder_id,omitempty"`
	FolderName string `json:"folder_name,omitempty"`
}

type PlanDiff struct {
	Intent           string            `json:"intent,omitempty"`
	ItemMode         string            `json:"item_mode"`
	Summary          PlanDiffSummary   `json:"summary"`
	BeforeTree       []DiffFolderNode  `json:"before_tree"`
	AfterTree        []DiffFolderNode  `json:"after_tree"`
	FolderChanges    []FolderChange    `json:"folder_changes"`
	TagChanges       []TagChange       `json:"tag_changes"`
	ItemMoves        []ItemMoveGroup   `json:"item_moves"`
	ItemRetagSamples []ItemRetagSample `json:"item_retag_samples,omitempty"`
	Warnings         []PlanWarning     `json:"warnings,omitempty"`
}

type PendingPlanSummary struct {
	ID                      string          `json:"id"`
	Title                   string          `json:"title"`
	Actor                   string          `json:"actor"`
	Status                  string          `json:"status"`
	BaseVersion             int64           `json:"base_version"`
	CurrentStructureVersion int64           `json:"current_structure_version"`
	IsStale                 bool            `json:"is_stale"`
	SnapshotID              *string         `json:"snapshot_id,omitempty"`
	PreviewPath             string          `json:"preview_path"`
	Summary                 PlanDiffSummary `json:"summary"`
	CreatedAt               time.Time       `json:"created_at"`
	AppliedAt               *time.Time      `json:"applied_at,omitempty"`
}

type PendingPlan struct {
	ID                      string     `json:"id"`
	Title                   string     `json:"title"`
	Actor                   string     `json:"actor"`
	Status                  string     `json:"status"`
	BaseVersion             int64      `json:"base_version"`
	CurrentStructureVersion int64      `json:"current_structure_version"`
	IsStale                 bool       `json:"is_stale"`
	PlanYAML                string     `json:"plan_yaml"`
	Diff                    PlanDiff   `json:"diff"`
	SnapshotID              *string    `json:"snapshot_id,omitempty"`
	PreviewPath             string     `json:"preview_path"`
	CreatedAt               time.Time  `json:"created_at"`
	AppliedAt               *time.Time `json:"applied_at,omitempty"`
}

type ListPlansResponse struct {
	Plans                   []PendingPlanSummary `json:"plans"`
	Total                   int64                `json:"total"`
	Limit                   int                  `json:"limit"`
	Offset                  int                  `json:"offset"`
	CurrentStructureVersion int64                `json:"current_structure_version"`
}

type SnapshotStats struct {
	FolderCount    int `json:"folder_count"`
	TagCount       int `json:"tag_count"`
	FormalTagCount int `json:"formal_tag_count"`
	DraftTagCount  int `json:"draft_tag_count"`
	ItemCount      int `json:"item_count"`
	InboxItemCount int `json:"inbox_item_count"`
	SmartListCount int `json:"smartlist_count"`
}

type SnapshotSummary struct {
	ID               string        `json:"id"`
	Label            string        `json:"label"`
	Trigger          string        `json:"trigger"`
	PlanID           *string       `json:"plan_id,omitempty"`
	StructureVersion int64         `json:"structure_version"`
	Stats            SnapshotStats `json:"stats"`
	CreatedAt        time.Time     `json:"created_at"`
}

type SnapshotDetail struct {
	SnapshotSummary
	GuideMarkdown string `json:"guide_markdown"`
}

type ListSnapshotsResponse struct {
	Snapshots []SnapshotSummary `json:"snapshots"`
	Total     int64             `json:"total"`
	Limit     int               `json:"limit"`
	Offset    int               `json:"offset"`
}

type ApplyPlanResponse struct {
	Plan             PendingPlan     `json:"plan"`
	Snapshot         SnapshotSummary `json:"snapshot"`
	StructureVersion int64           `json:"structure_version"`
	Warnings         []PlanWarning   `json:"warnings,omitempty"`
}

type SnapshotDiffResponse struct {
	Snapshot                SnapshotDetail `json:"snapshot"`
	CurrentStructureVersion int64          `json:"current_structure_version"`
	GuideChanged            bool           `json:"guide_changed"`
	ItemsMissingCount       int            `json:"items_missing_count"`
	ItemsAddedSinceCount    int            `json:"items_added_since_count"`
	Diff                    PlanDiff       `json:"diff"`
}

type RestoreSnapshotResponse struct {
	RestoredSnapshot    SnapshotSummary `json:"restored_snapshot"`
	PreRollbackSnapshot SnapshotSummary `json:"pre_rollback_snapshot"`
	StructureVersion    int64           `json:"structure_version"`
	Summary             PlanDiffSummary `json:"summary"`
	GuideRestored       bool            `json:"guide_restored"`
	ItemsMissingCount   int             `json:"items_missing_count"`
	ItemsPreservedCount int             `json:"items_preserved_count"`
}

type BatchUpdateItemsRequest struct {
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

type BatchItemChange struct {
	ItemID         string   `json:"item_id"`
	Title          string   `json:"title"`
	FromFolderID   *string  `json:"from_folder_id,omitempty"`
	FromFolderPath string   `json:"from_folder_path"`
	ToFolderID     *string  `json:"to_folder_id,omitempty"`
	ToFolderPath   string   `json:"to_folder_path"`
	AddedTags      []string `json:"added_tags,omitempty"`
	RemovedTags    []string `json:"removed_tags,omitempty"`
}

type BatchUpdateItemsResponse struct {
	DryRun           bool              `json:"dry_run"`
	MatchedCount     int               `json:"matched_count"`
	UpdatedCount     int               `json:"updated_count"`
	ItemsMoved       int               `json:"items_moved"`
	ItemsRetagged    int               `json:"items_retagged"`
	CreatedDraftTags []string          `json:"created_draft_tags,omitempty"`
	StructureVersion int64             `json:"structure_version"`
	Changes          []BatchItemChange `json:"changes"`
}

// ---------- Endpoint Methods ----------

func (c *Client) AuthMe(ctx context.Context) (AuthMeResponse, error) {
	var out AuthMeResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/auth/me", nil, nil, &out)
	return out, err
}

func (c *Client) GetGuide(ctx context.Context) (GuideResponse, error) {
	var out GuideResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/guide", nil, nil, &out)
	return out, err
}

func (c *Client) UpdateGuide(ctx context.Context, markdown string) (GuideResponse, error) {
	var out GuideResponse
	err := c.doJSON(ctx, http.MethodPut, "/api/v1/guide", nil, map[string]string{
		"markdown": markdown,
	}, &out)
	return out, err
}

func (c *Client) ExportDigest(ctx context.Context, q DigestQuery) ([]byte, int, error) {
	params := url.Values{}
	if q.FolderID != "" {
		params.Set("folder_id", q.FolderID)
	}
	if q.IncludeSubfolders != nil {
		params.Set("include_subfolders", strconv.FormatBool(*q.IncludeSubfolders))
	}
	if q.Inbox {
		params.Set("inbox", "true")
	}
	if q.TagID != "" {
		params.Set("tag_id", q.TagID)
	}
	if q.Platform != "" {
		params.Set("platform", q.Platform)
	}
	if q.Kind != "" {
		params.Set("kind", q.Kind)
	}
	raw, hdr, err := c.doRaw(ctx, http.MethodGet, "/api/v1/export/digest", params, "application/x-ndjson", maxExportResponseSize)
	if err != nil {
		return nil, 0, err
	}
	count, _ := strconv.Atoi(strings.TrimSpace(hdr.Get("X-Item-Count")))
	return raw, count, nil
}

func (c *Client) ExportStructure(ctx context.Context, includeItems bool) (string, int64, error) {
	params := url.Values{}
	params.Set("include_items", strconv.FormatBool(includeItems))
	raw, hdr, err := c.doRaw(ctx, http.MethodGet, "/api/v1/export/structure", params, "application/yaml", maxExportResponseSize)
	if err != nil {
		return "", 0, err
	}
	ver, _ := strconv.ParseInt(strings.TrimSpace(hdr.Get("X-Structure-Version")), 10, 64)
	return string(raw), ver, nil
}

func (c *Client) ListItems(ctx context.Context, q SearchItemsQuery) (ListItemsResponse, error) {
	params := url.Values{}
	if q.FolderID != "" {
		params.Set("folder_id", q.FolderID)
	}
	if q.IncludeSubfolders != nil {
		params.Set("include_subfolders", strconv.FormatBool(*q.IncludeSubfolders))
	}
	if q.Inbox {
		params.Set("inbox", "true")
	}
	if q.Trash {
		params.Set("trash", "true")
	}
	if q.TagID != "" {
		params.Set("tag_id", q.TagID)
	}
	if q.Platform != "" {
		params.Set("platform", q.Platform)
	}
	if q.Kind != "" {
		params.Set("kind", q.Kind)
	}
	if q.Query != "" {
		params.Set("q", q.Query)
	}
	if q.SortBy != "" {
		params.Set("sort_by", q.SortBy)
	}
	if q.SortDir != "" {
		params.Set("sort_dir", q.SortDir)
	}
	if q.Limit > 0 {
		params.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Offset > 0 {
		params.Set("offset", strconv.Itoa(q.Offset))
	}
	var out ListItemsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/items", params, nil, &out)
	return out, err
}

func (c *Client) GetItem(ctx context.Context, id string) (Item, error) {
	var out Item
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/items/"+url.PathEscape(strings.TrimSpace(id)), nil, nil, &out)
	return out, err
}

// UpdateItemTitle updates only an Item's title via PATCH /api/v1/items/{id}.
// It intentionally sends only the "title" field so personal Note, Folder, Tags, and URL are never modified.
func (c *Client) UpdateItemTitle(ctx context.Context, id, title string) (Item, error) {
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return Item{}, errors.New("item id is required")
	}
	trimmedTitle := strings.TrimSpace(title)
	if trimmedTitle == "" {
		return Item{}, errors.New("title cannot be empty")
	}
	var out Item
	err := c.doJSON(ctx, http.MethodPatch, "/api/v1/items/"+url.PathEscape(trimmedID), nil, map[string]string{
		"title": trimmedTitle,
	}, &out)
	return out, err
}

func (c *Client) ListTags(ctx context.Context, query, status string) (ListTagsResponse, error) {
	params := url.Values{}
	if strings.TrimSpace(query) != "" {
		params.Set("q", strings.TrimSpace(query))
	}
	if strings.TrimSpace(status) != "" {
		params.Set("status", strings.TrimSpace(status))
	}
	var out ListTagsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/tags", params, nil, &out)
	return out, err
}

func (c *Client) CreateTag(ctx context.Context, in CreateTagRequest) (Tag, error) {
	body := map[string]any{
		"name": strings.TrimSpace(in.Name),
	}
	if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		body["parent_id"] = strings.TrimSpace(*in.ParentID)
	}
	if len(in.Aliases) > 0 {
		body["aliases"] = in.Aliases
	}
	if strings.TrimSpace(in.Status) != "" {
		body["status"] = strings.TrimSpace(in.Status)
	}
	if strings.TrimSpace(in.Description) != "" {
		body["description"] = strings.TrimSpace(in.Description)
	}
	var out Tag
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/tags", nil, body, &out)
	return out, err
}

func (c *Client) UpdateTag(ctx context.Context, id string, in UpdateTagRequest) (Tag, error) {
	body := map[string]any{}
	if in.ParentIDSet {
		body["parent_id"] = in.ParentID
	}
	if in.Name != nil {
		body["name"] = *in.Name
	}
	if in.KeepOldNameAsAlias {
		body["keep_old_name_as_alias"] = true
	}
	if in.AliasesSet {
		aliases := in.Aliases
		if aliases == nil {
			aliases = []string{}
		}
		body["aliases"] = aliases
	}
	if len(in.AddAliases) > 0 {
		body["add_aliases"] = in.AddAliases
	}
	if len(in.RemoveAliases) > 0 {
		body["remove_aliases"] = in.RemoveAliases
	}
	if in.PromoteAlias != nil {
		body["promote_alias"] = *in.PromoteAlias
	}
	if in.Status != nil {
		body["status"] = *in.Status
	}
	if in.Description != nil {
		body["description"] = *in.Description
	}
	var out Tag
	err := c.doJSON(ctx, http.MethodPatch, "/api/v1/tags/"+url.PathEscape(strings.TrimSpace(id)), nil, body, &out)
	return out, err
}

func (c *Client) MergeTag(ctx context.Context, sourceID string, in MergeTagRequest) (Tag, error) {
	body := map[string]any{
		"target_tag_id": strings.TrimSpace(in.TargetTagID),
		"add_as_alias":  in.AddAsAlias,
	}
	var out Tag
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/tags/"+url.PathEscape(strings.TrimSpace(sourceID))+"/merge", nil, body, &out)
	return out, err
}

func (c *Client) DeleteTag(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/v1/tags/"+url.PathEscape(strings.TrimSpace(id)), nil, nil, nil)
}

func (c *Client) CreatePlan(ctx context.Context, yamlText, title string) (PendingPlan, error) {
	body := map[string]any{
		"yaml": yamlText,
	}
	if strings.TrimSpace(title) != "" {
		body["title"] = strings.TrimSpace(title)
	}
	var out PendingPlan
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/plans", nil, body, &out)
	return out, err
}

func (c *Client) GetStartPage(ctx context.Context) (StartPageConfigResponse, error) {
	var out StartPageConfigResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/start-page", nil, nil, &out)
	return out, err
}

func (c *Client) UpdateStartPage(ctx context.Context, rawConfig json.RawMessage) (StartPageConfigResponse, error) {
	var out StartPageConfigResponse
	err := c.doJSON(ctx, http.MethodPut, "/api/v1/start-page", nil, rawConfig, &out)
	return out, err
}

func (c *Client) ListPlans(ctx context.Context, status string, limit, offset int) (ListPlansResponse, error) {
	params := url.Values{}
	if strings.TrimSpace(status) != "" {
		params.Set("status", strings.TrimSpace(status))
	}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		params.Set("offset", strconv.Itoa(offset))
	}
	var out ListPlansResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/plans", params, nil, &out)
	return out, err
}

func (c *Client) GetPlan(ctx context.Context, planID string) (PendingPlan, error) {
	var out PendingPlan
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/plans/"+url.PathEscape(strings.TrimSpace(planID)), nil, nil, &out)
	return out, err
}

func (c *Client) ApplyPlan(ctx context.Context, planID string) (ApplyPlanResponse, error) {
	var out ApplyPlanResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/plans/"+url.PathEscape(strings.TrimSpace(planID))+"/apply", nil, nil, &out)
	return out, err
}

func (c *Client) DiscardPlan(ctx context.Context, planID string) (PendingPlan, error) {
	var out PendingPlan
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/plans/"+url.PathEscape(strings.TrimSpace(planID))+"/discard", nil, nil, &out)
	return out, err
}

func (c *Client) ListSnapshots(ctx context.Context, limit, offset int) (ListSnapshotsResponse, error) {
	params := url.Values{}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		params.Set("offset", strconv.Itoa(offset))
	}
	var out ListSnapshotsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/snapshots", params, nil, &out)
	return out, err
}

func (c *Client) CreateSnapshot(ctx context.Context, label string) (SnapshotDetail, error) {
	body := map[string]any{}
	if strings.TrimSpace(label) != "" {
		body["label"] = strings.TrimSpace(label)
	}
	var out SnapshotDetail
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/snapshots", nil, body, &out)
	return out, err
}

func (c *Client) DiffSnapshot(ctx context.Context, snapshotID string) (SnapshotDiffResponse, error) {
	var out SnapshotDiffResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/snapshots/"+url.PathEscape(strings.TrimSpace(snapshotID))+"/diff", nil, nil, &out)
	return out, err
}

func (c *Client) RestoreSnapshot(ctx context.Context, snapshotID, label string, restoreGuide bool) (RestoreSnapshotResponse, error) {
	body := map[string]any{}
	if strings.TrimSpace(label) != "" {
		body["label"] = strings.TrimSpace(label)
	}
	if restoreGuide {
		body["restore_guide"] = true
	}
	var out RestoreSnapshotResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/snapshots/"+url.PathEscape(strings.TrimSpace(snapshotID))+"/restore", nil, body, &out)
	return out, err
}

func (c *Client) BatchUpdateItems(ctx context.Context, in BatchUpdateItemsRequest) (BatchUpdateItemsResponse, error) {
	body := map[string]any{
		"item_ids": in.ItemIDs,
	}
	if in.FolderIDSet {
		body["folder_id"] = in.FolderID
	}
	if in.SetTagsSet {
		tags := in.SetTags
		if tags == nil {
			tags = []string{}
		}
		body["set_tags"] = tags
	}
	if len(in.AddTags) > 0 {
		body["add_tags"] = in.AddTags
	}
	if len(in.RemoveTags) > 0 {
		body["remove_tags"] = in.RemoveTags
	}
	if in.CreateDraftTags {
		body["create_draft_tags"] = true
	}
	if in.DryRun {
		body["dry_run"] = true
	}
	var out BatchUpdateItemsResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/items/batch", nil, body, &out)
	return out, err
}

// ---------- Low-level HTTP helpers ----------

func (c *Client) buildURL(path string, query url.Values) string {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

func (c *Client) doJSON(ctx context.Context, method, path string, query url.Values, reqBody any, dst any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.buildURL(path, query), bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp)
	}
	if dst == nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseSize+1))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if len(data) > maxJSONResponseSize {
		return fmt.Errorf("response body exceeds %d bytes", maxJSONResponseSize)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *Client) doRaw(ctx context.Context, method, path string, query url.Values, accept string, limit int64) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.buildURL(path, query), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, parseAPIError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read response: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return data, resp.Header.Clone(), nil
}

func parseAPIError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))
	apiErr := &APIError{StatusCode: resp.StatusCode}

	var problem struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
		Errors []struct {
			Location string `json:"location"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &problem); err == nil && (problem.Title != "" || problem.Detail != "" || len(problem.Errors) > 0) {
		apiErr.Title = strings.TrimSpace(problem.Title)
		apiErr.Detail = strings.TrimSpace(problem.Detail)
		for _, fe := range problem.Errors {
			msg := strings.TrimSpace(fe.Message)
			if fe.Location != "" && msg != "" {
				apiErr.Errors = append(apiErr.Errors, fe.Location+": "+msg)
			} else if msg != "" {
				apiErr.Errors = append(apiErr.Errors, msg)
			}
		}
		return apiErr
	}

	if txt := strings.TrimSpace(string(raw)); txt != "" {
		apiErr.Detail = txt
	}
	return apiErr
}
