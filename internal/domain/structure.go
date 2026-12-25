package domain

import (
	"encoding/json"
	"strings"
	"time"
)

// StructureSchemaVersion is the supported schema_version for structure.yaml and snapshot payloads.
const StructureSchemaVersion = 1

// Guide holds the personal Markdown organization rules read/updated by the user and external Agents.
type Guide struct {
	Markdown  string
	UpdatedAt *time.Time
}

// DigestFilter scopes the compact NDJSON library digest export.
type DigestFilter struct {
	FolderID          string
	IncludeSubfolders bool
	Inbox             bool
	Platform          string
	Kind              ItemKind
	TagID             string
}

// DigestEntry is a single compact JSON line emitted by the NDJSON digest exporter.
type DigestEntry struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Platform   string   `json:"platform"`
	Kind       ItemKind `json:"kind"`
	FolderID   *string  `json:"folder_id,omitempty"`
	FolderPath string   `json:"folder_path,omitempty"`
	Tags       []string `json:"tags"`
	AISummary  string   `json:"ai_summary,omitempty"`
	HasNote    bool     `json:"has_note,omitempty"`
}

// StructureExport bundles the rendered structure.yaml and metadata.
type StructureExport struct {
	SchemaVersion    int
	StructureVersion int64
	YAML             string
	FolderCount      int
	TagCount         int
	ItemCount        int
}

// PlanStatus tracks the lifecycle of a PendingPlan.
type PlanStatus string

const (
	PlanStatusPending   PlanStatus = "pending"
	PlanStatusApplied   PlanStatus = "applied"
	PlanStatusDiscarded PlanStatus = "discarded"
)

func (s PlanStatus) Valid() bool {
	return s == PlanStatusPending || s == PlanStatusApplied || s == PlanStatusDiscarded
}

// SnapshotTrigger records why a StructureSnapshot was captured.
type SnapshotTrigger string

const (
	SnapshotTriggerPlanApply   SnapshotTrigger = "plan_apply"
	SnapshotTriggerManual      SnapshotTrigger = "manual"
	SnapshotTriggerPreRollback SnapshotTrigger = "pre_rollback"
)

func (t SnapshotTrigger) Valid() bool {
	return t == SnapshotTriggerPlanApply || t == SnapshotTriggerManual || t == SnapshotTriggerPreRollback
}

// PlanDiffSummary holds high-level counts for terminal and Web Plan/Snapshot previews.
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

// DiffFolderNode represents one node in a before/after folder tree comparison.
type DiffFolderNode struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Icon      string           `json:"icon,omitempty"`
	IsPrivate bool             `json:"is_private,omitempty"`
	ItemCount int              `json:"item_count"`
	Change    string           `json:"change,omitempty"`
	Children  []DiffFolderNode `json:"children,omitempty"`
}

// FolderChange records one folder-level mutation in a structure diff.
type FolderChange struct {
	Action  string `json:"action"` // created, renamed, moved, updated, deleted
	ID      string `json:"id"`
	OldPath string `json:"old_path,omitempty"`
	NewPath string `json:"new_path,omitempty"`
	OldName string `json:"old_name,omitempty"`
	NewName string `json:"new_name,omitempty"`
}

// TagChange records one tag mutation (create/promote/update/merge/delete).
type TagChange struct {
	Action        string   `json:"action"` // created, promoted, updated, merged, deleted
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

// UnmarshalJSON accepts both current (name/old_name/into_name) and pre-v0.4
// (name_en/old_name_en/into_name_en) TagChange JSON payloads stored in historical plans.
func (tc *TagChange) UnmarshalJSON(data []byte) error {
	type alias TagChange
	var raw struct {
		alias
		LegacyNameEN     string `json:"name_en"`
		LegacyOldNameEN  string `json:"old_name_en"`
		LegacyIntoNameEN string `json:"into_name_en"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*tc = TagChange(raw.alias)
	if strings.TrimSpace(tc.Name) == "" {
		tc.Name = strings.TrimSpace(raw.LegacyNameEN)
	}
	if strings.TrimSpace(tc.OldName) == "" {
		tc.OldName = strings.TrimSpace(raw.LegacyOldNameEN)
	}
	if strings.TrimSpace(tc.IntoName) == "" {
		tc.IntoName = strings.TrimSpace(raw.LegacyIntoNameEN)
	}
	return nil
}

// ItemMoveSample is a representative item shown under a folder-to-folder move group.
type ItemMoveSample struct {
	ItemID   string   `json:"item_id"`
	Title    string   `json:"title"`
	Platform string   `json:"platform"`
	Kind     ItemKind `json:"kind"`
}

// ItemMoveGroup aggregates items moving from one folder (or Inbox) to another.
type ItemMoveGroup struct {
	FromFolderID   *string          `json:"from_folder_id,omitempty"`
	FromFolderPath string           `json:"from_folder_path"`
	ToFolderID     *string          `json:"to_folder_id,omitempty"`
	ToFolderPath   string           `json:"to_folder_path"`
	Count          int              `json:"count"`
	Samples        []ItemMoveSample `json:"samples"`
}

// ItemRetagSample shows a representative item whose tag list changes.
type ItemRetagSample struct {
	ItemID      string   `json:"item_id"`
	Title       string   `json:"title"`
	AddedTags   []string `json:"added_tags,omitempty"`
	RemovedTags []string `json:"removed_tags,omitempty"`
}

// PlanWarningCode categorizes non-fatal mid-flight reconciliation adjustments on a PendingPlan.
const (
	PlanWarningItemTrashedSkipped         = "item_trashed_skipped"
	PlanWarningItemMissingSkipped         = "item_missing_skipped"
	PlanWarningItemMovedToInboxDeletedDir = "item_moved_to_inbox_deleted_folder"
	PlanWarningPostPlanItemPreserved      = "post_plan_item_preserved"
)

// PlanWarning reports a non-fatal mid-flight adjustment detected before or during ApplyPlan.
type PlanWarning struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	ItemID     string `json:"item_id,omitempty"`
	ItemTitle  string `json:"item_title,omitempty"`
	FolderID   string `json:"folder_id,omitempty"`
	FolderName string `json:"folder_name,omitempty"`
}

// PlanDiff is the precomputed, serializable dry-run preview of a structure transition.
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
	// BaselineItemIDs records the exact active Item IDs present when the plan was proposed so
	// GetPlan and ApplyPlan can reliably distinguish post-plan additions/restorations.
	// Stored internally in diff_json while pending and omitted from public API DTOs.
	BaselineItemIDs *[]string `json:"baseline_item_ids,omitempty"`
}

// PendingPlan is a validated dry-run structure refactoring plan awaiting confirmation.
type PendingPlan struct {
	ID                      string
	Title                   string
	Actor                   string
	Status                  PlanStatus
	BaseVersion             int64
	CurrentStructureVersion int64
	IsStale                 bool
	PlanYAML                string
	Diff                    PlanDiff
	SnapshotID              *string
	PreviewPath             string
	CreatedAt               time.Time
	AppliedAt               *time.Time
}

// SnapshotStats summarizes the contents of a StructureSnapshot for fast list display.
type SnapshotStats struct {
	FolderCount    int `json:"folder_count"`
	TagCount       int `json:"tag_count"`
	FormalTagCount int `json:"formal_tag_count"`
	DraftTagCount  int `json:"draft_tag_count"`
	ItemCount      int `json:"item_count"`
	InboxItemCount int `json:"inbox_item_count"`
	SmartListCount int `json:"smartlist_count"`
}

// SnapshotFolder is the serialized representation of a Folder inside a StructureSnapshot.
type SnapshotFolder struct {
	ID        string    `json:"id"`
	ParentID  *string   `json:"parent_id,omitempty"`
	Name      string    `json:"name"`
	Icon      string    `json:"icon,omitempty"`
	SortOrder int64     `json:"sort_order"`
	IsPrivate bool      `json:"is_private,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SnapshotTag is the serialized representation of a Tag inside a StructureSnapshot.
type SnapshotTag struct {
	ID           string    `json:"id"`
	ParentID     *string   `json:"parent_id,omitempty"`
	Name         string    `json:"name"`
	LegacyNameZH string    `json:"-"`
	Aliases      []string  `json:"aliases,omitempty"`
	Status       TagStatus `json:"status"`
	Description  string    `json:"description,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// UnmarshalJSON accepts both current (name) and pre-v0.4 (name_en/name_zh) snapshot tags.
func (st *SnapshotTag) UnmarshalJSON(data []byte) error {
	type alias SnapshotTag
	var raw struct {
		alias
		LegacyNameEN string `json:"name_en"`
		LegacyNameZH string `json:"name_zh"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*st = SnapshotTag(raw.alias)
	if strings.TrimSpace(st.Name) == "" {
		st.Name = strings.TrimSpace(raw.LegacyNameEN)
	}
	st.LegacyNameZH = strings.TrimSpace(raw.LegacyNameZH)
	return nil
}

// SnapshotItemAssignment captures an Item's organizational placement (never its Note or content).
type SnapshotItemAssignment struct {
	ItemID   string   `json:"item_id"`
	FolderID *string  `json:"folder_id,omitempty"`
	TagIDs   []string `json:"tag_ids,omitempty"`
}

// SnapshotSmartList preserves SmartList ID bindings for rollback consistency.
type SnapshotSmartList struct {
	ID           string `json:"id"`
	QueryASTJSON string `json:"query_ast_json"`
}

// SnapshotPayload is the JSON structure stored gzip-compressed in structure_snapshots.payload_gzip.
type SnapshotPayload struct {
	SchemaVersion int                      `json:"schema_version"`
	Folders       []SnapshotFolder         `json:"folders"`
	Tags          []SnapshotTag            `json:"tags"`
	Items         []SnapshotItemAssignment `json:"items"`
	SmartLists    []SnapshotSmartList      `json:"smartlists,omitempty"`
}

// StructureSnapshot represents a stored point-in-time organizational snapshot.
type StructureSnapshot struct {
	ID               string
	Label            string
	Trigger          SnapshotTrigger
	PlanID           *string
	StructureVersion int64
	GuideMarkdown    string
	PayloadGzip      []byte
	Stats            SnapshotStats
	CreatedAt        time.Time
}

// SnapshotDiff compares the current live library structure against a target StructureSnapshot.
type SnapshotDiff struct {
	Snapshot                StructureSnapshot
	CurrentStructureVersion int64
	GuideChanged            bool
	ItemsMissingCount       int
	ItemsAddedSinceCount    int
	Diff                    PlanDiff
}

// ApplyPlanResult reports the outcome of atomically applying a PendingPlan.
type ApplyPlanResult struct {
	Plan             PendingPlan
	Snapshot         StructureSnapshot
	StructureVersion int64
	Warnings         []PlanWarning
}

// RestoreSnapshotResult reports the outcome of rolling back to a StructureSnapshot.
type RestoreSnapshotResult struct {
	RestoredSnapshot    StructureSnapshot
	PreRollbackSnapshot StructureSnapshot
	StructureVersion    int64
	Summary             PlanDiffSummary
	GuideRestored       bool
	ItemsMissingCount   int
	ItemsPreservedCount int
}

// BatchItemChange summarizes one Item's folder/tag transition in a batch update.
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

// BatchUpdateItemsResult reports the dry-run or applied outcome of a lightweight batch update.
type BatchUpdateItemsResult struct {
	DryRun           bool
	MatchedCount     int
	UpdatedCount     int
	ItemsMoved       int
	ItemsRetagged    int
	CreatedDraftTags []string
	StructureVersion int64
	Changes          []BatchItemChange
}

// ---------- Persistence seam projections ----------

// StructureItemSummary is the lightweight active-item projection used for digest, YAML export, and diffing.
type StructureItemSummary struct {
	ID        string
	URL       string
	Platform  string
	Kind      ItemKind
	Title     string
	FolderID  *string
	AISummary string
	HasNote   bool
	CreatedAt time.Time
}

// ItemAssignmentRow captures folder assignment across all items (including trashed) for snapshots.
type ItemAssignmentRow struct {
	ID        string
	Title     string
	FolderID  *string
	IsTrashed bool
}

// StructureState is a consistent point-in-time read of all organizational tables.
type StructureState struct {
	StructureVersion int64
	GuideMarkdown    string
	Folders          []Folder
	Tags             []Tag
	ActiveItems      []StructureItemSummary
	AllItems         []ItemAssignmentRow
	ItemTags         map[string][]string // itemID -> sorted tagIDs
	SmartLists       []SnapshotSmartList
}

// TagMergeInstruction describes one tag merge inside a structure apply transaction.
type TagMergeInstruction struct {
	FromID string
	IntoID string
}

// ItemFolderUpdate sets an Item's folder_id without touching Note or any other content column.
type ItemFolderUpdate struct {
	ItemID   string
	FolderID *string
}

// ItemTagsUpdate replaces an Item's tag associations inside a structure transaction.
type ItemTagsUpdate struct {
	ItemID string
	TagIDs []string
}

// StructureApplyMutation is the fully resolved, validated write plan executed atomically by Store.
type StructureApplyMutation struct {
	PreSnapshot     StructureSnapshot
	TargetFolders   []Folder // ordered topologically (parents before children)
	TargetTags      []Tag    // ordered topologically (roots before children)
	TagMerges       []TagMergeInstruction
	FolderUpdates   []ItemFolderUpdate
	TagUpdates      []ItemTagsUpdate
	SearchSyncItems []string
	AppliedDiff     PlanDiff
}

// StructureRestoreMutation is the fully resolved rollback plan executed atomically by Store.
type StructureRestoreMutation struct {
	PreRollbackSnapshot StructureSnapshot
	TargetFolders       []Folder
	TargetTags          []Tag
	FolderUpdates       []ItemFolderUpdate
	TagUpdates          []ItemTagsUpdate
	SmartLists          []SnapshotSmartList
	RestoreGuide        bool
	GuideMarkdown       string
	SearchSyncItems     []string
}

// BatchItemMutation is the validated write set for lightweight batch folder/tag updates.
type BatchItemMutation struct {
	NewTags         []Tag
	FolderUpdates   []ItemFolderUpdate
	TagUpdates      []ItemTagsUpdate
	SearchSyncItems []string
}
