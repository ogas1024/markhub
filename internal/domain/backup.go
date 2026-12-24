package domain

import (
	"encoding/json"
	"strings"
	"time"
)

// FullExportSchemaVersion is the current versioned schema for full JSON library export/restore.
const FullExportSchemaVersion = 1

// FullExport is the complete, secret-free portable library export format.
// Strictly excludes admin_users, sessions, api_tokens, and third-party credentials/secrets.
type FullExport struct {
	SchemaVersion      int                       `json:"schema_version"`
	ExportedAt         time.Time                 `json:"exported_at"`
	StructureVersion   int64                     `json:"structure_version"`
	Guide              GuideExport               `json:"guide"`
	Folders            []ExportFolder            `json:"folders"`
	Tags               []ExportTag               `json:"tags"`
	Items              []ExportItem              `json:"items"`
	SmartLists         []ExportSmartList         `json:"smartlists"`
	StructureSnapshots []ExportStructureSnapshot `json:"structure_snapshots"`
	Tombstones         []ExportTombstone         `json:"tombstones"`
	StartPage          *StartPageConfig          `json:"start_page,omitempty"`
}

// GuideExport carries the personal Markdown Guide and its last update time.
type GuideExport struct {
	Markdown  string     `json:"markdown"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// ExportFolder is the portable representation of a Folder row.
type ExportFolder struct {
	ID        string    `json:"id"`
	ParentID  *string   `json:"parent_id,omitempty"`
	Name      string    `json:"name"`
	Icon      string    `json:"icon,omitempty"`
	SortOrder int64     `json:"sort_order"`
	IsPrivate bool      `json:"is_private,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ExportTag is the portable representation of a Tag row.
type ExportTag struct {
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

// UnmarshalJSON accepts both current (name) and pre-v0.4 (name_en/name_zh) export.json tags.
func (et *ExportTag) UnmarshalJSON(data []byte) error {
	type alias ExportTag
	var raw struct {
		alias
		LegacyNameEN string `json:"name_en"`
		LegacyNameZH string `json:"name_zh"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*et = ExportTag(raw.alias)
	if strings.TrimSpace(et.Name) == "" {
		et.Name = strings.TrimSpace(raw.LegacyNameEN)
	}
	et.LegacyNameZH = strings.TrimSpace(raw.LegacyNameZH)
	return nil
}

// ExportItem is the portable representation of an Item row (active or trashed) and its Tag IDs.
type ExportItem struct {
	ID                 string         `json:"id"`
	URL                string         `json:"url"`
	CanonicalKey       string         `json:"canonical_key"`
	Platform           string         `json:"platform"`
	Kind               ItemKind       `json:"kind"`
	ExternalID         *string        `json:"external_id,omitempty"`
	Title              string         `json:"title"`
	OriginalTitle      string         `json:"original_title"`
	Note               string         `json:"note,omitempty"`
	FolderID           *string        `json:"folder_id,omitempty"`
	TagIDs             []string       `json:"tag_ids,omitempty"`
	ThumbnailPath      string         `json:"thumbnail_path,omitempty"`
	ThumbnailSourceURL string         `json:"thumbnail_source_url,omitempty"`
	AISummary          string         `json:"ai_summary,omitempty"`
	Keywords           string         `json:"keywords,omitempty"`
	MetaJSON           string         `json:"meta_json,omitempty"`
	CaptureChannel     CaptureChannel `json:"capture_channel"`
	SourceCreatedAt    *time.Time     `json:"source_created_at,omitempty"`
	ContentHash        string         `json:"content_hash,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          *time.Time     `json:"deleted_at,omitempty"`
}

// ExportSmartList is the portable representation of a SmartList row.
type ExportSmartList struct {
	ID           string    `json:"id"`
	ParentID     *string   `json:"parent_id,omitempty"`
	Name         string    `json:"name"`
	Icon         string    `json:"icon,omitempty"`
	QueryASTJSON string    `json:"query_ast_json"`
	ViewMode     string    `json:"view_mode"`
	SortBy       string    `json:"sort_by"`
	SortDir      string    `json:"sort_dir"`
	SortOrder    int64     `json:"sort_order"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ExportStructureSnapshot is the portable representation of a StructureSnapshot row.
type ExportStructureSnapshot struct {
	ID               string          `json:"id"`
	Label            string          `json:"label"`
	Trigger          SnapshotTrigger `json:"trigger"`
	PlanID           *string         `json:"plan_id,omitempty"`
	StructureVersion int64           `json:"structure_version"`
	GuideMarkdown    string          `json:"guide_markdown,omitempty"`
	PayloadGzip      []byte          `json:"payload_gzip"`
	Stats            SnapshotStats   `json:"stats"`
	CreatedAt        time.Time       `json:"created_at"`
}

// ExportTombstone is the portable representation of a Tombstone row.
type ExportTombstone struct {
	ID            string    `json:"id"`
	CanonicalKey  string    `json:"canonical_key"`
	Platform      string    `json:"platform"`
	ExternalID    *string   `json:"external_id,omitempty"`
	TitleSnapshot string    `json:"title_snapshot"`
	URLSnapshot   string    `json:"url_snapshot"`
	DeletedAt     time.Time `json:"deleted_at"`
}

// RestoreReport summarizes an atomic empty-DB restore from a versioned FullExport JSON.
type RestoreReport struct {
	SchemaVersion        int
	StructureVersion     int64
	FoldersRestored      int
	TagsRestored         int
	ItemsRestored        int
	TrashedItemsRestored int
	SmartListsRestored   int
	SnapshotsRestored    int
	TombstonesRestored   int
	SearchIndexed        int64
	GuideRestored        bool
	StartPageRestored    bool
}

// BackupTrigger identifies whether a WebDAV backup was triggered manually or by schedule.
type BackupTrigger string

const (
	BackupTriggerManual    BackupTrigger = "manual"
	BackupTriggerScheduled BackupTrigger = "scheduled"
)

// WebDAVBackupPayload is the secret-free job payload stored in jobs.payload_json for backup_webdav.
type WebDAVBackupPayload struct {
	Trigger     BackupTrigger `json:"trigger"`
	ScheduledAt *time.Time    `json:"scheduled_at,omitempty"`
}

// BackupArchiveManifest is bundled as manifest.json inside each WebDAV .tar.gz archive.
type BackupArchiveManifest struct {
	SchemaVersion       int       `json:"schema_version"`
	CreatedAt           time.Time `json:"created_at"`
	StructureVersion    int64     `json:"structure_version"`
	ItemCount           int       `json:"item_count"`
	FolderCount         int       `json:"folder_count"`
	TagCount            int       `json:"tag_count"`
	SmartListCount      int       `json:"smartlist_count"`
	SnapshotCount       int       `json:"snapshot_count"`
	TombstoneCount      int       `json:"tombstone_count"`
	DBSizeBytes         int64     `json:"db_size_bytes"`
	ExportJSONSizeBytes int64     `json:"export_json_size_bytes"`
	IncludesThumbnails  bool      `json:"includes_thumbnails"`
}

// WebDAVBackupResult is stored in jobs.result_json for completed/failed backup_webdav jobs.
type WebDAVBackupResult struct {
	Trigger             BackupTrigger `json:"trigger"`
	Filename            string        `json:"filename,omitempty"`
	RemotePath          string        `json:"remote_path,omitempty"`
	SizeBytes           int64         `json:"size_bytes,omitempty"`
	DBSizeBytes         int64         `json:"db_size_bytes,omitempty"`
	ExportJSONSizeBytes int64         `json:"export_json_size_bytes,omitempty"`
	ItemCount           int           `json:"item_count,omitempty"`
	FolderCount         int           `json:"folder_count,omitempty"`
	TagCount            int           `json:"tag_count,omitempty"`
	SnapshotCount       int           `json:"snapshot_count,omitempty"`
	TombstoneCount      int           `json:"tombstone_count,omitempty"`
	PrunedFiles         []string      `json:"pruned_files,omitempty"`
	RetainedCount       int           `json:"retained_count,omitempty"`
	DurationMS          int64         `json:"duration_ms,omitempty"`
	CompletedAt         *time.Time    `json:"completed_at,omitempty"`
}

// WebDAVBackupRun represents a single WebDAV backup execution in history.
type WebDAVBackupRun struct {
	ID          string
	Status      JobStatus
	Trigger     BackupTrigger
	Attempts    int64
	MaxAttempts int64
	LastError   string
	Result      WebDAVBackupResult
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// WebDAVBackupHistory bundles paginated WebDAV backup runs with current schedule metadata.
type WebDAVBackupHistory struct {
	Runs           []WebDAVBackupRun
	Total          int64
	Limit          int
	Offset         int
	Enabled        bool
	Cron           string
	RetentionCount int
	NextRunAt      *time.Time
}
