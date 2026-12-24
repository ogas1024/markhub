package domain

import "time"

// ImportSource identifies one of the supported platform importers.
type ImportSource string

const (
	ImportSourceRaindrop ImportSource = "raindrop"
	ImportSourceGitHub   ImportSource = "github"
	ImportSourceBilibili ImportSource = "bilibili"
	ImportSourceYouTube  ImportSource = "youtube"
	ImportSourceX        ImportSource = "x"
	ImportSourceForum    ImportSource = "forum"
)

func (s ImportSource) Valid() bool {
	switch s {
	case ImportSourceRaindrop, ImportSourceGitHub, ImportSourceBilibili,
		ImportSourceYouTube, ImportSourceX, ImportSourceForum:
		return true
	default:
		return false
	}
}

// JobKind returns the SQLite worker job kind for this import source.
func (s ImportSource) JobKind() string {
	switch s {
	case ImportSourceRaindrop:
		return JobKindImportRaindrop
	case ImportSourceGitHub:
		return JobKindImportGitHub
	case ImportSourceBilibili:
		return JobKindImportBilibili
	case ImportSourceYouTube:
		return JobKindImportYouTube
	case ImportSourceX:
		return JobKindImportX
	case ImportSourceForum:
		return JobKindImportForum
	default:
		return ""
	}
}

// ImportSourceFromJobKind maps an import job kind back to its ImportSource.
func ImportSourceFromJobKind(kind string) ImportSource {
	switch kind {
	case JobKindImportRaindrop:
		return ImportSourceRaindrop
	case JobKindImportGitHub:
		return ImportSourceGitHub
	case JobKindImportBilibili:
		return ImportSourceBilibili
	case JobKindImportYouTube:
		return ImportSourceYouTube
	case JobKindImportX:
		return ImportSourceX
	case JobKindImportForum:
		return ImportSourceForum
	default:
		return ""
	}
}

// ImportPhase describes the live stage of an asynchronous import job.
type ImportPhase string

const (
	ImportPhaseQueued    ImportPhase = "queued"
	ImportPhaseFetching  ImportPhase = "fetching"
	ImportPhaseImporting ImportPhase = "importing"
	ImportPhaseDone      ImportPhase = "done"
	ImportPhaseFailed    ImportPhase = "failed"
)

// ImportEntry is the platform-agnostic normalized record yielded by every importer adapter.
type ImportEntry struct {
	URL                string         `json:"url"`
	Title              string         `json:"title,omitempty"`
	OriginalTitle      string         `json:"original_title,omitempty"`
	ExternalID         string         `json:"external_id,omitempty"`
	Note               string         `json:"note,omitempty"`
	FolderPath         []string       `json:"folder_path,omitempty"`
	TagNames           []string       `json:"tag_names,omitempty"`
	GroupNames         []string       `json:"group_names,omitempty"`
	ThumbnailSourceURL string         `json:"thumbnail_source_url,omitempty"`
	Keywords           string         `json:"keywords,omitempty"`
	Meta               map[string]any `json:"meta,omitempty"`
	SourceCreatedAt    *time.Time     `json:"source_created_at,omitempty"`
	ContentHash        string         `json:"content_hash,omitempty"`
}

// ImportOptions controls shared idempotent import behavior across all platforms.
type ImportOptions struct {
	PreserveFolders bool    `json:"preserve_folders,omitempty"`
	GroupAsDraftTag bool    `json:"group_as_draft_tag,omitempty"`
	DraftTagPrefix  string  `json:"draft_tag_prefix,omitempty"`
	TargetFolderID  *string `json:"target_folder_id,omitempty"`
	SkipThumbnails  bool    `json:"skip_thumbnails,omitempty"`
}

// GitHubFetchOptions tunes optional fields fetched from the GitHub GraphQL API.
type GitHubFetchOptions struct {
	IncludeReadme bool `json:"include_readme"`
	IncludeLists  bool `json:"include_lists"`
}

// YouTubeFetchOptions tunes optional data fetched from the YouTube Data API v3.
type YouTubeFetchOptions struct {
	IncludePlaylists     bool `json:"include_playlists"`
	IncludeLiked         bool `json:"include_liked"`
	IncludeSubscriptions bool `json:"include_subscriptions"`
	EnrichVideos         bool `json:"enrich_videos"`
}

// ForumFetchOptions configures remote forum API fetching (Discourse / Linux.DO or Reddit).
type ForumFetchOptions struct {
	ForumType string `json:"forum_type"` // "discourse" | "reddit" | "json"
	BaseURL   string `json:"base_url,omitempty"`
	Username  string `json:"username,omitempty"`
}

// ImportErrorItem records a bounded per-entry failure detail inside ImportReport.
type ImportErrorItem struct {
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
	Reason string `json:"reason"`
}

// ImportReport captures live progress and final statistics for an import run.
type ImportReport struct {
	Source           ImportSource      `json:"source"`
	Phase            ImportPhase       `json:"phase"`
	Total            int64             `json:"total"`
	Processed        int64             `json:"processed"`
	Created          int64             `json:"created"`
	Updated          int64             `json:"updated"`
	Skipped          int64             `json:"skipped"`
	Tombstoned       int64             `json:"tombstoned"`
	Failed           int64             `json:"failed"`
	ThumbnailsQueued int64             `json:"thumbnails_queued"`
	FoldersCreated   int64             `json:"folders_created"`
	DraftTagsCreated int64             `json:"draft_tags_created"`
	Errors           []ImportErrorItem `json:"errors,omitempty"`
}

// ImportJob represents an import job and its structured progress/report view.
type ImportJob struct {
	ID          string
	Kind        string
	Source      ImportSource
	Status      JobStatus
	Attempts    int64
	MaxAttempts int64
	LastError   string
	Report      ImportReport
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
