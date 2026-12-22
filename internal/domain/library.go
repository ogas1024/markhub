package domain

import "time"

// ItemKind is the canonical structural classification derived from an Item's URL.
type ItemKind string

const (
	KindVideo   ItemKind = "video"
	KindRepo    ItemKind = "repo"
	KindAccount ItemKind = "account"
	KindLink    ItemKind = "link"
)

func (k ItemKind) Valid() bool {
	switch k {
	case KindVideo, KindRepo, KindAccount, KindLink:
		return true
	default:
		return false
	}
}

// TagStatus distinguishes Formal Tags from Draft Tags.
type TagStatus string

const (
	TagStatusFormal TagStatus = "formal"
	TagStatusDraft  TagStatus = "draft"
)

func (s TagStatus) Valid() bool {
	return s == TagStatusFormal || s == TagStatusDraft
}

// CaptureChannel records how an Item entered MarkHub.
type CaptureChannel string

const (
	ChannelWeb       CaptureChannel = "web"
	ChannelExtension CaptureChannel = "extension"
	ChannelImport    CaptureChannel = "import"
	ChannelTGBot     CaptureChannel = "tg_bot"
	ChannelAPI       CaptureChannel = "api"
)

func (c CaptureChannel) Valid() bool {
	switch c {
	case ChannelWeb, ChannelExtension, ChannelImport, ChannelTGBot, ChannelAPI:
		return true
	default:
		return false
	}
}

// Folder is a node in the unlimited nested Folder tree. Each Item belongs to at most one Folder (or Inbox when nil).
type Folder struct {
	ID        string
	ParentID  *string
	Name      string
	Icon      string
	SortOrder int64
	IsPrivate bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FolderSummary enriches a Folder with active item counts for sidebar tree display.
type FolderSummary struct {
	Folder
	ItemCount        int64
	SubtreeItemCount int64
}

// FolderTreeNode is a recursive view of the Folder hierarchy with active item counts.
type FolderTreeNode struct {
	FolderSummary
	Children []FolderTreeNode
}

// FolderTreeResponse bundles the Folder hierarchy, flat list, Inbox/Trash counts, and structure version.
type FolderTreeResponse struct {
	StructureVersion int64
	InboxCount       int64
	TrashCount       int64
	Folders          []FolderSummary
	Tree             []FolderTreeNode
}

// Tag is an independent bilingual taxonomy entry supporting shallow 2-level faceting and formal/draft states.
type Tag struct {
	ID          string
	ParentID    *string
	NameEN      string
	NameZH      string
	Aliases     []string
	Status      TagStatus
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TagSummary enriches a Tag with direct and 2-level rollup active item counts plus search match reason.
type TagSummary struct {
	Tag
	ItemCount      int64
	TotalItemCount int64
	MatchedBy      string
}

// DraftTagStats summarizes Draft Tag backlog for sidebar reminder badges.
type DraftTagStats struct {
	FormalCount       int64
	DraftCount        int64
	OverdueDraftCount int64
	NeedsCleanup      bool
	OldestDraftAt     *time.Time
}

// TagListResult bundles matched tags and current Formal/Draft statistics.
type TagListResult struct {
	Tags  []TagSummary
	Stats DraftTagStats
}

// Item is a bookmarked URL record with personal Note, derived Platform/Kind, Folder, and Tags.
type Item struct {
	ID                 string
	URL                string
	CanonicalKey       string
	Platform           string
	Kind               ItemKind
	ExternalID         *string
	Title              string
	OriginalTitle      string
	Note               string
	FolderID           *string
	FolderName         string
	ThumbnailPath      string
	ThumbnailSourceURL string
	AISummary          string
	Keywords           string
	MetaJSON           string
	CaptureChannel     CaptureChannel
	SourceCreatedAt    *time.Time
	ContentHash        string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	DeletedAt          *time.Time
	Tags               []Tag
}

// CanonicalKeyEntry is a compact active-item key entry for client/extension local cache sync.
type CanonicalKeyEntry struct {
	ItemID       string
	CanonicalKey string
	Platform     string
	Kind         ItemKind
	FolderID     *string
}

// Tombstone records a permanently purged Item to prevent future platform imports from resurrecting it.
type Tombstone struct {
	ID            string
	CanonicalKey  string
	Platform      string
	ExternalID    *string
	TitleSnapshot string
	URLSnapshot   string
	DeletedAt     time.Time
}

// ReclassifyConflict captures an item whose new canonical key collided with another active item during reclassify.
type ReclassifyConflict struct {
	ItemID          string
	URL             string
	NewCanonicalKey string
	Reason          string
}

// ReclassifyReport summarizes a full-library URL rule reclassification pass.
type ReclassifyReport struct {
	Scanned   int64
	Updated   int64
	Unchanged int64
	DryRun    bool
	Conflicts []ReclassifyConflict
}

// ItemFilter describes query filters and pagination for listing Items.
type ItemFilter struct {
	FolderID          string
	IncludeSubfolders bool
	Inbox             bool
	Trash             bool
	TagID             string
	Platform          string
	Kind              ItemKind
	Query             string
	SortBy            string
	SortDir           string
	Limit             int
	Offset            int
}

// ItemClassificationRecord is the minimal projection needed for full-library URL reclassification.
type ItemClassificationRecord struct {
	ID           string
	URL          string
	CanonicalKey string
	Platform     string
	Kind         ItemKind
	ExternalID   *string
	IsTrashed    bool
}
