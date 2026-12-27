package domain

import "time"

// JobStatus tracks the lifecycle state of an in-process asynchronous job.
type JobStatus string

const (
	JobStatusQueued  JobStatus = "queued"
	JobStatusRunning JobStatus = "running"
	JobStatusDone    JobStatus = "done"
	JobStatusFailed  JobStatus = "failed"
)

func (s JobStatus) Valid() bool {
	switch s {
	case JobStatusQueued, JobStatusRunning, JobStatusDone, JobStatusFailed:
		return true
	default:
		return false
	}
}

const (
	// JobKindFetchThumbnail fetches a remote cover image, transcodes it to local WebP, and updates items.thumbnail_path.
	JobKindFetchThumbnail = "fetch_thumbnail"
	// JobKindFetchTitle probes a remote page's bounded HTML <head> and backfills an untouched fallback title.
	JobKindFetchTitle = "fetch_title"
	// JobKindImportRaindrop executes an idempotent Raindrop API or export-file import.
	JobKindImportRaindrop = "import_raindrop"
	// JobKindImportGitHub executes an idempotent GitHub Stars GraphQL import.
	JobKindImportGitHub = "import_github"
	// JobKindImportBilibili executes an idempotent Bilibili unified JSON import.
	JobKindImportBilibili = "import_bilibili"
	// JobKindImportYouTube executes an idempotent YouTube OAuth / Takeout CSV / extension JSON import.
	JobKindImportYouTube = "import_youtube"
	// JobKindImportX executes an idempotent client-extracted X / Twitter JSON import.
	JobKindImportX = "import_x"
	// JobKindImportForum executes an idempotent Discourse (Linux.DO) / Reddit / NodeSeek / NGA forum import.
	JobKindImportForum = "import_forum"
	// JobKindBackupWebDAV executes an online SQLite + full JSON backup archive upload and retention prune via WebDAV.
	JobKindBackupWebDAV = "backup_webdav" //nolint:gosec // Job kind identifier, not a credential.
	// JobKindAIEnrich generates a Chinese purpose summary and retrieval keywords for an eligible non-private Item.
	JobKindAIEnrich = "ai_enrich"
)

// IsImportJobKind reports whether kind is one of the supported platform import job kinds.
func IsImportJobKind(kind string) bool {
	switch kind {
	case JobKindImportRaindrop, JobKindImportGitHub, JobKindImportBilibili,
		JobKindImportYouTube, JobKindImportX, JobKindImportForum:
		return true
	default:
		return false
	}
}

// Job is a persisted asynchronous work unit stored in the SQLite jobs table.
type Job struct {
	ID          string
	Kind        string
	PayloadJSON string
	ResultJSON  string
	Status      JobStatus
	Attempts    int64
	MaxAttempts int64
	RunAfter    time.Time
	LastError   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// FetchThumbnailPayload is the JSON payload for JobKindFetchThumbnail jobs.
type FetchThumbnailPayload struct {
	ItemID    string `json:"item_id"`
	SourceURL string `json:"source_url,omitempty"`
	PageURL   string `json:"page_url,omitempty"`
	Platform  string `json:"platform,omitempty"`
	Force     bool   `json:"force,omitempty"`
}

// FetchTitlePayload is the JSON payload for JobKindFetchTitle jobs.
type FetchTitlePayload struct {
	ItemID        string `json:"item_id"`
	PageURL       string `json:"page_url,omitempty"`
	ExpectedTitle string `json:"expected_title"`
}

// ProbedTitle holds the webpage title extracted from bounded HTML <head> metadata.
type ProbedTitle struct {
	Title  string
	Source string // "og:title", "twitter:title", or "title"
}

// AIEnrichPayload is the JSON payload for JobKindAIEnrich jobs.
type AIEnrichPayload struct {
	ItemID string `json:"item_id"`
	Force  bool   `json:"force,omitempty"`
}

// ThumbnailKind distinguishes full cover imagery from small square site icons/favicons.
type ThumbnailKind string

const (
	ThumbnailKindCover ThumbnailKind = "cover"
	ThumbnailKindIcon  ThumbnailKind = "icon"
)

// StoredThumbnail describes a locally persisted WebP thumbnail and its presentation metadata.
type StoredThumbnail struct {
	RelPath   string
	Width     int
	Height    int
	Kind      ThumbnailKind
	Source    string
	SourceURL string
}

// ThumbnailRefreshStatus reports the outcome of a thumbnail refresh request.
type ThumbnailRefreshStatus string

const (
	ThumbnailRefreshStatusQueued         ThumbnailRefreshStatus = "queued"
	ThumbnailRefreshStatusAlreadyPresent ThumbnailRefreshStatus = "already_present"
)

// RefreshThumbnailResult summarizes POST /api/v1/items/{id}/thumbnail/refresh.
type RefreshThumbnailResult struct {
	ItemID        string
	Status        ThumbnailRefreshStatus
	JobID         string
	ThumbnailPath string
}

// ThumbnailData holds a locally cached WebP thumbnail and HTTP cache validators.
type ThumbnailData struct {
	Data        []byte
	ContentType string
	ETag        string
	ModTime     time.Time
}
