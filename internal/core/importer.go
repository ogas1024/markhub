package core

import (
	"bytes"
	"context"
	"encoding/base64"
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
	defaultImportJobMaxAttempts = 3
	maxImportErrorSamples       = 50
	importProgressBatchInterval = 25
	importProgressTimeInterval  = 250 * time.Millisecond
	maxImportedTitleRunes       = 512
	maxImportedNameRunes        = 128
	importJobKindPrefix         = "import_"
)

// ImportStore is the persistence seam required by Importer.
type ImportStore interface {
	ListFolders(ctx context.Context) ([]domain.Folder, error)
	GetFolderByID(ctx context.Context, id string) (domain.Folder, error)
	CreateFolderWithoutVersionBump(ctx context.Context, folder domain.Folder) error

	FindTagByNameOrAlias(ctx context.Context, query string) (domain.Tag, error)
	CreateTagWithoutVersionBump(ctx context.Context, tag domain.Tag) error

	BumpStructureVersion(ctx context.Context, now time.Time) (int64, error)

	GetItemByID(ctx context.Context, id string) (domain.Item, error)
	FindActiveItemByDuplicateKey(ctx context.Context, platform, externalID, canonicalKey string) (domain.Item, error)
	CreateItem(ctx context.Context, item domain.Item, tagIDs []string, clearMatchingTombstone bool) error
	UpdateItem(ctx context.Context, item domain.Item, tagIDs []string, replaceTags bool) error

	FindTombstone(ctx context.Context, platform, externalID, canonicalKey string) (domain.Tombstone, error)

	GetJobByID(ctx context.Context, id string) (domain.Job, error)
	ListJobsByKindPrefix(ctx context.Context, kindPrefix string, limit, offset int) ([]domain.Job, int64, error)
	UpdateJobResult(ctx context.Context, id, resultJSON string, now time.Time) error
	UpdateJobPayload(ctx context.Context, id, payloadJSON string, now time.Time) error
}

// ImportJobEnqueuer submits async import and thumbnail jobs to the background queue.
type ImportJobEnqueuer interface {
	Enqueue(ctx context.Context, kind string, payload any, maxAttempts int64) (domain.Job, error)
	EnqueueThumbnail(ctx context.Context, payload domain.FetchThumbnailPayload) (string, error)
}

// RaindropProvider fetches bookmarks from Raindrop API or parses HTML/CSV/JSON export files.
type RaindropProvider interface {
	FetchAPI(ctx context.Context, token string, collectionID int64, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error)
	ParseExport(format string, data []byte) ([]domain.ImportEntry, error)
}

// GitHubProvider fetches starred repositories, Star Lists, and truncated READMEs via GraphQL.
type GitHubProvider interface {
	FetchStars(ctx context.Context, token string, opts domain.GitHubFetchOptions, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error)
}

// BilibiliParser parses unified Bilibili JSON (BiliShelf exports, local scripts, Zen extension pushes).
type BilibiliParser interface {
	ParseJSON(data []byte) ([]domain.ImportEntry, error)
}

// YouTubeProvider imports YouTube playlists/likes/subscriptions via OAuth, Takeout CSV, or extension JSON.
type YouTubeProvider interface {
	FetchOAuth(ctx context.Context, accessToken string, opts domain.YouTubeFetchOptions, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error)
	ParseTakeoutCSV(data []byte, playlistName string) ([]domain.ImportEntry, error)
	ParseJSON(data []byte, defaultPlaylist string) ([]domain.ImportEntry, error)
}

// XParser parses client-extracted X / Twitter JSON (twitter-web-exporter or extension push).
type XParser interface {
	ParseJSON(data []byte) ([]domain.ImportEntry, error)
}

// ForumProvider fetches or parses Discourse (Linux.DO), Reddit, NodeSeek, NGA, and generic forum exports.
type ForumProvider interface {
	FetchDiscourseAPI(ctx context.Context, baseURL, username, apiKey string, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error)
	FetchRedditAPI(ctx context.Context, username, accessToken string, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error)
	ParseExport(forumType, baseURL string, data []byte) ([]domain.ImportEntry, error)
}

// ImporterOptions configures Importer dependencies.
type ImporterOptions struct {
	Now              func() time.Time
	Normalizer       *urlnorm.Normalizer
	RedirectResolver urlnorm.RedirectResolver
	Cipher           SecretCipher
	Jobs             ImportJobEnqueuer
	AIEnrich         AIEnrichScheduler
	Raindrop         RaindropProvider
	GitHub           GitHubProvider
	Bilibili         BilibiliParser
	YouTube          YouTubeProvider
	X                XParser
	Forum            ForumProvider
}

// Importer is the deep core module orchestrating idempotent multi-platform imports
// (Raindrop, GitHub Stars, Bilibili, YouTube, X, Forums) with Tombstone blocking,
// personal-field preservation, optional one-shot Draft Tag conversion, cover thumbnail queueing,
// and live job progress.
type Importer struct {
	store    ImportStore
	norm     *urlnorm.Normalizer
	resolver urlnorm.RedirectResolver
	cipher   SecretCipher
	jobs     ImportJobEnqueuer
	aiEnrich AIEnrichScheduler
	raindrop RaindropProvider
	github   GitHubProvider
	bilibili BilibiliParser
	youtube  YouTubeProvider
	x        XParser
	forum    ForumProvider
	now      func() time.Time
}

// NewImporter constructs an Importer over store and platform adapter ports.
func NewImporter(store ImportStore, opts ImporterOptions) *Importer {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	norm := opts.Normalizer
	if norm == nil {
		norm = urlnorm.MustDefault()
	}
	return &Importer{
		store:    store,
		norm:     norm,
		resolver: opts.RedirectResolver,
		cipher:   opts.Cipher,
		jobs:     opts.Jobs,
		aiEnrich: opts.AIEnrich,
		raindrop: opts.Raindrop,
		github:   opts.GitHub,
		bilibili: opts.Bilibili,
		youtube:  opts.YouTube,
		x:        opts.X,
		forum:    opts.Forum,
		now:      nowFn,
	}
}

// RaindropImportInput configures a Raindrop API or export-file import.
type RaindropImportInput struct {
	Mode         string // "api" | "file" (inferred when omitted)
	APIToken     string
	CollectionID int64
	Format       string // "html" | "csv" | "json" | "" (auto-detect)
	Content      string
	Options      domain.ImportOptions
}

// GitHubImportInput configures a GitHub Stars GraphQL import.
type GitHubImportInput struct {
	Token   string
	Fetch   domain.GitHubFetchOptions
	Options domain.ImportOptions
}

// BilibiliImportInput configures a client-extracted Bilibili JSON import (Cookie never touches server).
type BilibiliImportInput struct {
	RawJSON []byte
	Options domain.ImportOptions
}

// YouTubeImportInput configures a YouTube OAuth API, Takeout CSV, or client/extension JSON import.
type YouTubeImportInput struct {
	Mode         string // "oauth" | "takeout" | "json" (inferred when omitted)
	AccessToken  string
	Fetch        domain.YouTubeFetchOptions
	Content      string
	RawJSON      []byte
	PlaylistName string
	Options      domain.ImportOptions
}

// XImportInput configures a client-extracted X / Twitter JSON import (Cookie never touches server).
type XImportInput struct {
	RawJSON []byte
	Options domain.ImportOptions
}

// ForumImportInput configures a Discourse (Linux.DO), Reddit, or generic NodeSeek/NGA forum import.
type ForumImportInput struct {
	Mode        string // "api" | "file" (inferred when omitted)
	ForumType   string // "discourse" | "reddit" | "json"
	BaseURL     string
	Username    string
	APIKey      string
	AccessToken string
	Content     string
	RawJSON     []byte
	Options     domain.ImportOptions
}

type raindropJobPayload struct {
	Mode         string               `json:"mode"`
	TokenEnc     string               `json:"token_enc,omitempty"`
	CollectionID int64                `json:"collection_id,omitempty"`
	Entries      []domain.ImportEntry `json:"entries,omitempty"`
	Options      domain.ImportOptions `json:"options"`
}

type githubJobPayload struct {
	TokenEnc string                    `json:"token_enc,omitempty"`
	Fetch    domain.GitHubFetchOptions `json:"fetch"`
	Options  domain.ImportOptions      `json:"options"`
}

type bilibiliJobPayload struct {
	Entries []domain.ImportEntry `json:"entries,omitempty"`
	Options domain.ImportOptions `json:"options"`
}

type youtubeJobPayload struct {
	Mode     string                     `json:"mode"`
	TokenEnc string                     `json:"token_enc,omitempty"`
	Fetch    domain.YouTubeFetchOptions `json:"fetch"`
	Entries  []domain.ImportEntry       `json:"entries,omitempty"`
	Options  domain.ImportOptions       `json:"options"`
}

type xJobPayload struct {
	Entries []domain.ImportEntry `json:"entries,omitempty"`
	Options domain.ImportOptions `json:"options"`
}

type forumJobPayload struct {
	Mode      string                   `json:"mode"`
	Fetch     domain.ForumFetchOptions `json:"fetch"`
	SecretEnc string                   `json:"secret_enc,omitempty"`
	Entries   []domain.ImportEntry     `json:"entries,omitempty"`
	Options   domain.ImportOptions     `json:"options"`
}

// StartRaindropImport validates input, encrypts API tokens (or pre-parses export files),
// and enqueues an asynchronous Raindrop import job.
func (im *Importer) StartRaindropImport(ctx context.Context, principal domain.Principal, in RaindropImportInput) (domain.ImportJob, error) {
	if !principal.CanWrite() {
		return domain.ImportJob{}, domain.ErrForbidden
	}
	if im.jobs == nil || im.raindrop == nil {
		return domain.ImportJob{}, fmt.Errorf("%w: raindrop importer is not configured", domain.ErrInvalidInput)
	}
	opts, err := im.validateOptions(ctx, in.Options)
	if err != nil {
		return domain.ImportJob{}, err
	}

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	token := strings.TrimSpace(in.APIToken)
	content := strings.TrimSpace(in.Content)
	if mode == "" {
		switch {
		case token != "" && content == "":
			mode = "api"
		case content != "" && token == "":
			mode = "file"
		case token != "" && content != "":
			return domain.ImportJob{}, fmt.Errorf("%w: provide either api_token or content, not both", domain.ErrInvalidInput)
		default:
			return domain.ImportJob{}, fmt.Errorf("%w: api_token or export content is required", domain.ErrInvalidInput)
		}
	}

	var payload raindropJobPayload
	var initialTotal int64
	switch mode {
	case "api":
		if token == "" {
			return domain.ImportJob{}, fmt.Errorf("%w: api_token is required for Raindrop API mode", domain.ErrInvalidInput)
		}
		enc, err := im.encryptSecret(token)
		if err != nil {
			return domain.ImportJob{}, err
		}
		payload = raindropJobPayload{
			Mode:         "api",
			TokenEnc:     enc,
			CollectionID: in.CollectionID,
			Options:      opts,
		}
	case "file":
		if content == "" {
			return domain.ImportJob{}, fmt.Errorf("%w: content is required for Raindrop file mode", domain.ErrInvalidInput)
		}
		entries, err := im.raindrop.ParseExport(strings.TrimSpace(in.Format), []byte(in.Content))
		if err != nil {
			return domain.ImportJob{}, fmt.Errorf("%w: parse raindrop export: %w", domain.ErrInvalidInput, err)
		}
		initialTotal = int64(len(entries))
		payload = raindropJobPayload{
			Mode:    "entries",
			Entries: entries,
			Options: opts,
		}
	default:
		return domain.ImportJob{}, fmt.Errorf("%w: unsupported raindrop import mode %q (use api or file)", domain.ErrInvalidInput, mode)
	}

	return im.enqueueImportJob(ctx, domain.ImportSourceRaindrop, payload, initialTotal)
}

// StartGitHubImport validates input, encrypts the PAT with AES-256-GCM, and enqueues an async GitHub Stars job.
func (im *Importer) StartGitHubImport(ctx context.Context, principal domain.Principal, in GitHubImportInput) (domain.ImportJob, error) {
	if !principal.CanWrite() {
		return domain.ImportJob{}, domain.ErrForbidden
	}
	if im.jobs == nil || im.github == nil {
		return domain.ImportJob{}, fmt.Errorf("%w: github importer is not configured", domain.ErrInvalidInput)
	}
	token := strings.TrimSpace(in.Token)
	if token == "" {
		return domain.ImportJob{}, fmt.Errorf("%w: github token is required", domain.ErrInvalidInput)
	}
	opts, err := im.validateOptions(ctx, in.Options)
	if err != nil {
		return domain.ImportJob{}, err
	}
	enc, err := im.encryptSecret(token)
	if err != nil {
		return domain.ImportJob{}, err
	}
	payload := githubJobPayload{
		TokenEnc: enc,
		Fetch:    in.Fetch,
		Options:  opts,
	}
	return im.enqueueImportJob(ctx, domain.ImportSourceGitHub, payload, 0)
}

// StartBilibiliImport synchronously validates and parses client-extracted Bilibili JSON (BiliShelf or Zen push)
// and enqueues an asynchronous import job. Cookies are never accepted or stored.
func (im *Importer) StartBilibiliImport(ctx context.Context, principal domain.Principal, in BilibiliImportInput) (domain.ImportJob, error) {
	if !principal.CanWrite() {
		return domain.ImportJob{}, domain.ErrForbidden
	}
	if im.jobs == nil || im.bilibili == nil {
		return domain.ImportJob{}, fmt.Errorf("%w: bilibili importer is not configured", domain.ErrInvalidInput)
	}
	if len(strings.TrimSpace(string(in.RawJSON))) == 0 {
		return domain.ImportJob{}, fmt.Errorf("%w: bilibili json payload is required", domain.ErrInvalidInput)
	}
	opts, err := im.validateOptions(ctx, in.Options)
	if err != nil {
		return domain.ImportJob{}, err
	}
	entries, err := im.bilibili.ParseJSON(in.RawJSON)
	if err != nil {
		return domain.ImportJob{}, fmt.Errorf("%w: parse bilibili json: %w", domain.ErrInvalidInput, err)
	}
	payload := bilibiliJobPayload{
		Entries: entries,
		Options: opts,
	}
	return im.enqueueImportJob(ctx, domain.ImportSourceBilibili, payload, int64(len(entries)))
}

// StartYouTubeImport validates input and enqueues an idempotent YouTube import job
// supporting OAuth Data API v3, Google Takeout CSV, and client/extension Watch Later JSON.
func (im *Importer) StartYouTubeImport(ctx context.Context, principal domain.Principal, in YouTubeImportInput) (domain.ImportJob, error) {
	if !principal.CanWrite() {
		return domain.ImportJob{}, domain.ErrForbidden
	}
	if im.jobs == nil || im.youtube == nil {
		return domain.ImportJob{}, fmt.Errorf("%w: youtube importer is not configured", domain.ErrInvalidInput)
	}
	opts, err := im.validateOptions(ctx, in.Options)
	if err != nil {
		return domain.ImportJob{}, err
	}

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	token := strings.TrimSpace(in.AccessToken)
	content := strings.TrimSpace(in.Content)
	rawJSON := bytesTrimSpace(in.RawJSON)

	if mode == "" {
		switch {
		case token != "" && content == "" && len(rawJSON) == 0:
			mode = "oauth"
		case len(rawJSON) > 0:
			mode = "json"
		case content != "":
			if strings.HasPrefix(content, "{") || strings.HasPrefix(content, "[") {
				mode = "json"
			} else {
				mode = "takeout"
			}
		default:
			return domain.ImportJob{}, fmt.Errorf("%w: provide access_token, takeout CSV content, or youtube JSON", domain.ErrInvalidInput)
		}
	}

	var payload youtubeJobPayload
	var initialTotal int64

	switch mode {
	case "oauth":
		if token == "" {
			return domain.ImportJob{}, fmt.Errorf("%w: access_token is required for YouTube OAuth mode", domain.ErrInvalidInput)
		}
		if !in.Fetch.IncludePlaylists && !in.Fetch.IncludeLiked && !in.Fetch.IncludeSubscriptions {
			return domain.ImportJob{}, fmt.Errorf("%w: select at least one YouTube OAuth source (playlists, liked, or subscriptions)", domain.ErrInvalidInput)
		}
		enc, err := im.encryptSecret(token)
		if err != nil {
			return domain.ImportJob{}, err
		}
		payload = youtubeJobPayload{
			Mode:     "oauth",
			TokenEnc: enc,
			Fetch:    in.Fetch,
			Options:  opts,
		}
	case "takeout":
		if content == "" {
			return domain.ImportJob{}, fmt.Errorf("%w: content is required for YouTube Takeout CSV mode", domain.ErrInvalidInput)
		}
		entries, err := im.youtube.ParseTakeoutCSV([]byte(in.Content), in.PlaylistName)
		if err != nil {
			return domain.ImportJob{}, fmt.Errorf("%w: parse youtube takeout csv: %w", domain.ErrInvalidInput, err)
		}
		initialTotal = int64(len(entries))
		payload = youtubeJobPayload{
			Mode:    "entries",
			Entries: entries,
			Options: opts,
		}
	case "json":
		src := rawJSON
		if len(src) == 0 {
			src = []byte(in.Content)
		}
		if len(bytesTrimSpace(src)) == 0 {
			return domain.ImportJob{}, fmt.Errorf("%w: youtube json payload is required", domain.ErrInvalidInput)
		}
		entries, err := im.youtube.ParseJSON(src, in.PlaylistName)
		if err != nil {
			return domain.ImportJob{}, fmt.Errorf("%w: parse youtube json: %w", domain.ErrInvalidInput, err)
		}
		initialTotal = int64(len(entries))
		payload = youtubeJobPayload{
			Mode:    "entries",
			Entries: entries,
			Options: opts,
		}
	default:
		return domain.ImportJob{}, fmt.Errorf("%w: unsupported youtube import mode %q (use oauth, takeout, or json)", domain.ErrInvalidInput, mode)
	}

	return im.enqueueImportJob(ctx, domain.ImportSourceYouTube, payload, initialTotal)
}

// StartXImport synchronously parses client-extracted X / Twitter JSON (twitter-web-exporter or
// extension push; cookies never touch the server) and enqueues an async import job.
func (im *Importer) StartXImport(ctx context.Context, principal domain.Principal, in XImportInput) (domain.ImportJob, error) {
	if !principal.CanWrite() {
		return domain.ImportJob{}, domain.ErrForbidden
	}
	if im.jobs == nil || im.x == nil {
		return domain.ImportJob{}, fmt.Errorf("%w: x importer is not configured", domain.ErrInvalidInput)
	}
	if len(bytesTrimSpace(in.RawJSON)) == 0 {
		return domain.ImportJob{}, fmt.Errorf("%w: x json payload is required", domain.ErrInvalidInput)
	}
	opts, err := im.validateOptions(ctx, in.Options)
	if err != nil {
		return domain.ImportJob{}, err
	}
	entries, err := im.x.ParseJSON(in.RawJSON)
	if err != nil {
		return domain.ImportJob{}, fmt.Errorf("%w: parse x json: %w", domain.ErrInvalidInput, err)
	}
	payload := xJobPayload{
		Entries: entries,
		Options: opts,
	}
	return im.enqueueImportJob(ctx, domain.ImportSourceX, payload, int64(len(entries)))
}

// StartForumImport validates input and enqueues an idempotent forum import job supporting
// Discourse (Linux.DO) API/JSON, Reddit Saved API/JSON/CSV, and NodeSeek/NGA generic JSON.
func (im *Importer) StartForumImport(ctx context.Context, principal domain.Principal, in ForumImportInput) (domain.ImportJob, error) {
	if !principal.CanWrite() {
		return domain.ImportJob{}, domain.ErrForbidden
	}
	if im.jobs == nil || im.forum == nil {
		return domain.ImportJob{}, fmt.Errorf("%w: forum importer is not configured", domain.ErrInvalidInput)
	}
	opts, err := im.validateOptions(ctx, in.Options)
	if err != nil {
		return domain.ImportJob{}, err
	}

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	forumType := strings.ToLower(strings.TrimSpace(in.ForumType))
	username := strings.TrimSpace(in.Username)
	secret := strings.TrimSpace(in.APIKey)
	if secret == "" {
		secret = strings.TrimSpace(in.AccessToken)
	}
	rawExport := bytesTrimSpace(in.RawJSON)
	if len(rawExport) == 0 && strings.TrimSpace(in.Content) != "" {
		rawExport = []byte(in.Content)
	}

	if mode == "" {
		if len(rawExport) > 0 {
			mode = "file"
		} else if username != "" || secret != "" {
			mode = "api"
		} else {
			return domain.ImportJob{}, fmt.Errorf("%w: provide forum export content or API credentials/username", domain.ErrInvalidInput)
		}
	}

	var payload forumJobPayload
	var initialTotal int64

	switch mode {
	case "api":
		if forumType == "" {
			if strings.TrimSpace(in.AccessToken) != "" && strings.TrimSpace(in.APIKey) == "" {
				forumType = "reddit"
			} else {
				forumType = "discourse"
			}
		}
		if username == "" {
			return domain.ImportJob{}, fmt.Errorf("%w: username is required for forum API mode", domain.ErrInvalidInput)
		}
		if forumType != "discourse" && forumType != "reddit" {
			return domain.ImportJob{}, fmt.Errorf("%w: forum API mode supports discourse or reddit, got %q", domain.ErrInvalidInput, forumType)
		}
		if forumType == "reddit" && secret == "" {
			return domain.ImportJob{}, fmt.Errorf("%w: access_token is required for Reddit API mode", domain.ErrInvalidInput)
		}
		var secretEnc string
		if secret != "" {
			enc, err := im.encryptSecret(secret)
			if err != nil {
				return domain.ImportJob{}, err
			}
			secretEnc = enc
		}
		payload = forumJobPayload{
			Mode: "api",
			Fetch: domain.ForumFetchOptions{
				ForumType: forumType,
				BaseURL:   strings.TrimSpace(in.BaseURL),
				Username:  username,
			},
			SecretEnc: secretEnc,
			Options:   opts,
		}
	case "file":
		if len(bytesTrimSpace(rawExport)) == 0 {
			return domain.ImportJob{}, fmt.Errorf("%w: forum export content is required for file mode", domain.ErrInvalidInput)
		}
		entries, err := im.forum.ParseExport(forumType, strings.TrimSpace(in.BaseURL), rawExport)
		if err != nil {
			return domain.ImportJob{}, fmt.Errorf("%w: parse forum export: %w", domain.ErrInvalidInput, err)
		}
		initialTotal = int64(len(entries))
		payload = forumJobPayload{
			Mode:    "entries",
			Entries: entries,
			Options: opts,
		}
	default:
		return domain.ImportJob{}, fmt.Errorf("%w: unsupported forum import mode %q (use api or file)", domain.ErrInvalidInput, mode)
	}

	return im.enqueueImportJob(ctx, domain.ImportSourceForum, payload, initialTotal)
}

// GetImportJob returns the current status and live progress report for a single import job.
func (im *Importer) GetImportJob(ctx context.Context, principal domain.Principal, jobID string) (domain.ImportJob, error) {
	if !principal.CanRead() {
		return domain.ImportJob{}, domain.ErrForbidden
	}
	job, err := im.store.GetJobByID(ctx, strings.TrimSpace(jobID))
	if err != nil {
		return domain.ImportJob{}, err
	}
	if !domain.IsImportJobKind(job.Kind) {
		return domain.ImportJob{}, domain.ErrNotFound
	}
	return buildImportJob(job), nil
}

// ListImportJobs lists recent import jobs (newest first) with structured reports.
func (im *Importer) ListImportJobs(ctx context.Context, principal domain.Principal, limit, offset int) ([]domain.ImportJob, int64, error) {
	if !principal.CanRead() {
		return nil, 0, domain.ErrForbidden
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	jobs, total, err := im.store.ListJobsByKindPrefix(ctx, importJobKindPrefix, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.ImportJob, 0, len(jobs))
	for _, j := range jobs {
		if domain.IsImportJobKind(j.Kind) {
			out = append(out, buildImportJob(j))
		}
	}
	return out, total, nil
}

// ProcessImportJob is the worker handler entrypoint for import_raindrop, import_github, and import_bilibili jobs.
func (im *Importer) ProcessImportJob(ctx context.Context, job domain.Job) (string, error) {
	source := domain.ImportSourceFromJobKind(job.Kind)
	if !source.Valid() {
		return "", fmt.Errorf("%w: unsupported import job kind %q", domain.ErrPermanent, job.Kind)
	}

	report := domain.ImportReport{
		Source: source,
		Phase:  domain.ImportPhaseFetching,
	}
	persistProgress := func(r domain.ImportReport) {
		raw, err := json.Marshal(r)
		if err != nil {
			return
		}
		_ = im.store.UpdateJobResult(context.WithoutCancel(ctx), job.ID, string(raw), im.now())
	}
	scrubPayload := func(summary string) {
		_ = im.store.UpdateJobPayload(context.WithoutCancel(ctx), job.ID, summary, im.now())
	}

	var (
		entries []domain.ImportEntry
		opts    domain.ImportOptions
		err     error
	)

	switch job.Kind {
	case domain.JobKindImportRaindrop:
		if im.raindrop == nil {
			return "", fmt.Errorf("%w: raindrop provider not configured", domain.ErrPermanent)
		}
		var payload raindropJobPayload
		if decErr := json.Unmarshal([]byte(job.PayloadJSON), &payload); decErr != nil {
			return "", fmt.Errorf("%w: decode raindrop job payload: %w", domain.ErrPermanent, decErr)
		}
		opts = payload.Options
		switch payload.Mode {
		case "api":
			persistProgress(report)
			token, decErr := im.decryptSecret(payload.TokenEnc)
			if decErr != nil {
				report.Phase = domain.ImportPhaseFailed
				persistProgress(report)
				scrubPayload(`{"mode":"api","scrubbed":true}`)
				return "", fmt.Errorf("%w: decrypt raindrop token: %w", domain.ErrPermanent, decErr)
			}
			lastEmit := im.now()
			entries, err = im.raindrop.FetchAPI(ctx, token, payload.CollectionID, func(fetched, total int64) {
				if total > 0 {
					report.Total = total
				} else if fetched > report.Total {
					report.Total = fetched
				}
				now := im.now()
				if now.Sub(lastEmit) >= importProgressTimeInterval {
					persistProgress(report)
					lastEmit = now
				}
			})
		case "entries":
			entries = payload.Entries
		default:
			return "", fmt.Errorf("%w: unknown raindrop payload mode %q", domain.ErrPermanent, payload.Mode)
		}

	case domain.JobKindImportGitHub:
		if im.github == nil {
			return "", fmt.Errorf("%w: github provider not configured", domain.ErrPermanent)
		}
		var payload githubJobPayload
		if decErr := json.Unmarshal([]byte(job.PayloadJSON), &payload); decErr != nil {
			return "", fmt.Errorf("%w: decode github job payload: %w", domain.ErrPermanent, decErr)
		}
		opts = payload.Options
		persistProgress(report)
		token, decErr := im.decryptSecret(payload.TokenEnc)
		if decErr != nil {
			report.Phase = domain.ImportPhaseFailed
			persistProgress(report)
			scrubPayload(`{"scrubbed":true}`)
			return "", fmt.Errorf("%w: decrypt github token: %w", domain.ErrPermanent, decErr)
		}
		lastEmit := im.now()
		entries, err = im.github.FetchStars(ctx, token, payload.Fetch, func(fetched, total int64) {
			if total > 0 {
				report.Total = total
			} else if fetched > report.Total {
				report.Total = fetched
			}
			now := im.now()
			if now.Sub(lastEmit) >= importProgressTimeInterval {
				persistProgress(report)
				lastEmit = now
			}
		})

	case domain.JobKindImportBilibili:
		var payload bilibiliJobPayload
		if decErr := json.Unmarshal([]byte(job.PayloadJSON), &payload); decErr != nil {
			return "", fmt.Errorf("%w: decode bilibili job payload: %w", domain.ErrPermanent, decErr)
		}
		opts = payload.Options
		entries = payload.Entries

	case domain.JobKindImportYouTube:
		if im.youtube == nil {
			return "", fmt.Errorf("%w: youtube provider not configured", domain.ErrPermanent)
		}
		var payload youtubeJobPayload
		if decErr := json.Unmarshal([]byte(job.PayloadJSON), &payload); decErr != nil {
			return "", fmt.Errorf("%w: decode youtube job payload: %w", domain.ErrPermanent, decErr)
		}
		opts = payload.Options
		switch payload.Mode {
		case "oauth":
			persistProgress(report)
			token, decErr := im.decryptSecret(payload.TokenEnc)
			if decErr != nil {
				report.Phase = domain.ImportPhaseFailed
				persistProgress(report)
				scrubPayload(`{"mode":"oauth","scrubbed":true}`)
				return "", fmt.Errorf("%w: decrypt youtube token: %w", domain.ErrPermanent, decErr)
			}
			lastEmit := im.now()
			entries, err = im.youtube.FetchOAuth(ctx, token, payload.Fetch, func(fetched, total int64) {
				if total > 0 {
					report.Total = total
				} else if fetched > report.Total {
					report.Total = fetched
				}
				now := im.now()
				if now.Sub(lastEmit) >= importProgressTimeInterval {
					persistProgress(report)
					lastEmit = now
				}
			})
		case "entries":
			entries = payload.Entries
		default:
			return "", fmt.Errorf("%w: unknown youtube payload mode %q", domain.ErrPermanent, payload.Mode)
		}

	case domain.JobKindImportX:
		var payload xJobPayload
		if decErr := json.Unmarshal([]byte(job.PayloadJSON), &payload); decErr != nil {
			return "", fmt.Errorf("%w: decode x job payload: %w", domain.ErrPermanent, decErr)
		}
		opts = payload.Options
		entries = payload.Entries

	case domain.JobKindImportForum:
		if im.forum == nil {
			return "", fmt.Errorf("%w: forum provider not configured", domain.ErrPermanent)
		}
		var payload forumJobPayload
		if decErr := json.Unmarshal([]byte(job.PayloadJSON), &payload); decErr != nil {
			return "", fmt.Errorf("%w: decode forum job payload: %w", domain.ErrPermanent, decErr)
		}
		opts = payload.Options
		switch payload.Mode {
		case "api":
			persistProgress(report)
			var secret string
			if payload.SecretEnc != "" {
				dec, decErr := im.decryptSecret(payload.SecretEnc)
				if decErr != nil {
					report.Phase = domain.ImportPhaseFailed
					persistProgress(report)
					scrubPayload(`{"mode":"api","scrubbed":true}`)
					return "", fmt.Errorf("%w: decrypt forum credential: %w", domain.ErrPermanent, decErr)
				}
				secret = dec
			}
			lastEmit := im.now()
			onProg := func(fetched, total int64) {
				if total > 0 {
					report.Total = total
				} else if fetched > report.Total {
					report.Total = fetched
				}
				now := im.now()
				if now.Sub(lastEmit) >= importProgressTimeInterval {
					persistProgress(report)
					lastEmit = now
				}
			}
			switch payload.Fetch.ForumType {
			case "discourse":
				entries, err = im.forum.FetchDiscourseAPI(ctx, payload.Fetch.BaseURL, payload.Fetch.Username, secret, onProg)
			case "reddit":
				entries, err = im.forum.FetchRedditAPI(ctx, payload.Fetch.Username, secret, onProg)
			default:
				return "", fmt.Errorf("%w: unsupported forum api type %q", domain.ErrPermanent, payload.Fetch.ForumType)
			}
		case "entries":
			entries = payload.Entries
		default:
			return "", fmt.Errorf("%w: unknown forum payload mode %q", domain.ErrPermanent, payload.Mode)
		}
	}

	if err != nil {
		report.Phase = domain.ImportPhaseFailed
		persistProgress(report)
		if errors.Is(err, domain.ErrPermanent) || job.Attempts >= job.MaxAttempts {
			scrubPayload(`{"scrubbed":true}`)
		}
		return "", err
	}

	finalReport, runErr := im.ImportEntries(ctx, source, entries, opts, persistProgress)
	if runErr != nil {
		finalReport.Phase = domain.ImportPhaseFailed
		persistProgress(finalReport)
		if errors.Is(runErr, domain.ErrPermanent) || job.Attempts >= job.MaxAttempts {
			scrubPayload(`{"scrubbed":true}`)
		}
		return "", runErr
	}

	// Scrub encrypted credentials / bulky pre-parsed entries once the job succeeds.
	scrubPayload(`{"scrubbed":true}`)
	raw, err := json.Marshal(finalReport)
	if err != nil {
		return "", fmt.Errorf("marshal final import report: %w", err)
	}
	return string(raw), nil
}

// ImportEntries executes the core idempotent import loop over normalized entries:
//  1. Normalize URL (and resolve short links when configured) to derive platform, kind, canonical_key.
//  2. Check Tombstone first: purged items are skipped and never resurrected (A03).
//  3. Check active duplicate by (platform, external_id) or canonical_key: existing items keep their
//     custom Title, Folder, Tags, and Note untouched, only backfilling missing platform metadata (A02).
//  4. Insert new Items with optional nested Folder creation, Draft Tag resolution (including optional
//     one-shot conversion of source GroupNames into Draft Tags), and cover thumbnail job queueing.
func (im *Importer) ImportEntries(
	ctx context.Context,
	source domain.ImportSource,
	entries []domain.ImportEntry,
	opts domain.ImportOptions,
	onProgress func(domain.ImportReport),
) (domain.ImportReport, error) {
	opts, err := im.validateOptions(ctx, opts)
	if err != nil {
		return domain.ImportReport{}, fmt.Errorf("%w: %w", domain.ErrPermanent, err)
	}

	report := domain.ImportReport{
		Source: source,
		Phase:  domain.ImportPhaseImporting,
		Total:  int64(len(entries)),
	}
	if onProgress != nil {
		onProgress(report)
	}

	folderCache, err := im.loadFolderCache(ctx)
	if err != nil {
		return report, err
	}
	tagCache := make(map[string]string)

	// Avoid bumping structure_version per-folder/per-tag inside a batch import:
	// bump at most once if this import actually created any folders or tags.
	versionBumped := false
	bumpIfStructureChanged := func(bumpCtx context.Context) error {
		if versionBumped || (report.FoldersCreated == 0 && report.DraftTagsCreated == 0) {
			return nil
		}
		if _, bumpErr := im.store.BumpStructureVersion(bumpCtx, im.now()); bumpErr != nil {
			return bumpErr
		}
		versionBumped = true
		return nil
	}
	defer func() {
		_ = bumpIfStructureChanged(context.WithoutCancel(ctx))
	}()

	lastEmit := im.now()
	emitIfDue := func(idx int) {
		if onProgress == nil {
			return
		}
		now := im.now()
		if (idx+1)%importProgressBatchInterval == 0 || now.Sub(lastEmit) >= importProgressTimeInterval {
			onProgress(report)
			lastEmit = now
		}
	}

	for idx, entry := range entries {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		if err := im.importSingleEntry(ctx, entry, opts, folderCache, tagCache, &report); err != nil {
			report.Failed++
			if len(report.Errors) < maxImportErrorSamples {
				report.Errors = append(report.Errors, domain.ImportErrorItem{
					URL:    strings.TrimSpace(entry.URL),
					Title:  truncateRunes(strings.TrimSpace(entry.Title), 120),
					Reason: err.Error(),
				})
			}
		}
		report.Processed++
		emitIfDue(idx)
	}

	if err := bumpIfStructureChanged(ctx); err != nil {
		return report, fmt.Errorf("bump structure version: %w", err)
	}

	report.Phase = domain.ImportPhaseDone
	if onProgress != nil {
		onProgress(report)
	}
	return report, nil
}

func (im *Importer) importSingleEntry(
	ctx context.Context,
	entry domain.ImportEntry,
	opts domain.ImportOptions,
	folderCache *folderPathCache,
	tagCache map[string]string,
	report *domain.ImportReport,
) error {
	rawURL := strings.TrimSpace(entry.URL)
	if rawURL == "" {
		return fmt.Errorf("%w: empty url", domain.ErrInvalidInput)
	}

	res, err := im.resolveAndNormalize(ctx, rawURL)
	if err != nil {
		return err
	}

	var extIDPtr *string
	if ext := strings.TrimSpace(entry.ExternalID); ext != "" {
		extIDPtr = &ext
	} else if res.ExternalID != "" {
		ext := res.ExternalID
		extIDPtr = &ext
	}
	effExtID := ""
	if extIDPtr != nil {
		effExtID = *extIDPtr
	}

	// 1. Check Tombstone FIRST (A03): never resurrect manually purged Items.
	if _, err := im.store.FindTombstone(ctx, res.Platform, effExtID, res.CanonicalKey); err == nil {
		report.Tombstoned++
		return nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("check tombstone: %w", err)
	}

	// 2. Check existing active Item by (platform, external_id) or canonical_key (A02).
	if existing, err := im.store.FindActiveItemByDuplicateKey(ctx, res.Platform, effExtID, res.CanonicalKey); err == nil {
		return im.enrichExistingItem(ctx, existing, res, extIDPtr, entry, opts, report)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("check duplicate item: %w", err)
	}

	// 3. Resolve Folder placement (optional preserved folder tree, target folder, or Inbox).
	var folderID *string
	if opts.PreserveFolders && len(entry.FolderPath) > 0 {
		fid, createdCount, err := im.ensureFolderPath(ctx, folderCache, entry.FolderPath)
		report.FoldersCreated += createdCount
		if err != nil {
			return fmt.Errorf("resolve folder path: %w", err)
		}
		folderID = fid
	} else if opts.TargetFolderID != nil {
		folderID = opts.TargetFolderID
	}

	// 4. Resolve source tags + optional one-shot GroupNames -> Draft Tags.
	tagCandidates := collectImportTagCandidates(entry, opts)
	tagIDs, createdDrafts, err := im.resolveImportTags(ctx, tagCache, tagCandidates)
	report.DraftTagsCreated += createdDrafts
	if err != nil {
		return fmt.Errorf("resolve tags: %w", err)
	}

	title := truncateRunes(strings.TrimSpace(entry.Title), maxImportedTitleRunes)
	if title == "" {
		title = fallbackTitleFromURL(res.NormalizedURL)
	}
	origTitle := truncateRunes(strings.TrimSpace(entry.OriginalTitle), maxImportedTitleRunes)
	if origTitle == "" {
		origTitle = title
	}

	metaJSON, err := marshalImportMeta(entry.Meta)
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}

	now := im.now()
	item := domain.Item{
		ID:                 domain.NewID("itm"),
		URL:                res.NormalizedURL,
		CanonicalKey:       res.CanonicalKey,
		Platform:           res.Platform,
		Kind:               res.Kind,
		ExternalID:         extIDPtr,
		Title:              title,
		OriginalTitle:      origTitle,
		Note:               strings.TrimSpace(entry.Note),
		FolderID:           folderID,
		ThumbnailSourceURL: strings.TrimSpace(entry.ThumbnailSourceURL),
		Keywords:           strings.TrimSpace(entry.Keywords),
		MetaJSON:           metaJSON,
		CaptureChannel:     domain.ChannelImport,
		SourceCreatedAt:    entry.SourceCreatedAt,
		ContentHash:        strings.TrimSpace(entry.ContentHash),
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	// clearMatchingTombstone is strictly FALSE on import paths.
	if err := im.store.CreateItem(ctx, item, tagIDs, false); err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			// Concurrent or intra-batch duplicate: fall back to non-destructive existing-item handling.
			if existing, findErr := im.store.FindActiveItemByDuplicateKey(ctx, res.Platform, effExtID, res.CanonicalKey); findErr == nil {
				return im.enrichExistingItem(ctx, existing, res, extIDPtr, entry, opts, report)
			}
		}
		return fmt.Errorf("create imported item: %w", err)
	}

	report.Created++
	if item.ThumbnailSourceURL != "" && !opts.SkipThumbnails && im.jobs != nil {
		if _, err := im.jobs.EnqueueThumbnail(ctx, domain.FetchThumbnailPayload{
			ItemID:    item.ID,
			SourceURL: item.ThumbnailSourceURL,
			Platform:  item.Platform,
		}); err == nil {
			report.ThumbnailsQueued++
		}
	}
	if im.aiEnrich != nil {
		_, _ = im.aiEnrich.ScheduleItemEnrich(ctx, item)
	}
	return nil
}

// enrichExistingItem backfills only missing platform metadata on an existing active Item.
// It NEVER overwrites Title, FolderID, Tags (formal or draft), or personal Note.
func (im *Importer) enrichExistingItem(
	ctx context.Context,
	existing domain.Item,
	res urlnorm.Result,
	incomingExtID *string,
	entry domain.ImportEntry,
	opts domain.ImportOptions,
	report *domain.ImportReport,
) error {
	changed := false
	queueThumb := false

	// Align platform-stable external_id (e.g. manual GitHub link -> GraphQL node_id).
	if (existing.ExternalID == nil || strings.TrimSpace(*existing.ExternalID) == "") && incomingExtID != nil && *incomingExtID != "" {
		v := *incomingExtID
		existing.ExternalID = &v
		changed = true
	}

	// Backfill missing cover URL and schedule WebP caching if no local thumbnail exists yet.
	incomingThumb := strings.TrimSpace(entry.ThumbnailSourceURL)
	if existing.ThumbnailSourceURL == "" && incomingThumb != "" {
		existing.ThumbnailSourceURL = incomingThumb
		changed = true
		if existing.ThumbnailPath == "" {
			queueThumb = true
		}
	}

	// Backfill missing search keywords (platform topics).
	incomingKeywords := strings.TrimSpace(entry.Keywords)
	if existing.Keywords == "" && incomingKeywords != "" {
		existing.Keywords = incomingKeywords
		changed = true
	}

	// Merge missing platform metadata keys without overwriting existing values.
	incomingMeta := cloneMetaMap(entry.Meta)
	if res.NormalizedURL != "" && existing.URL != "" && res.NormalizedURL != existing.URL {
		// Repository/page URL changed while matching by stable external_id (e.g. GitHub rename).
		// Record alias URL inside meta without mutating personal fields.
		incomingMeta["latest_url"] = res.NormalizedURL
		if _, exists := incomingMeta["previous_urls"]; !exists {
			incomingMeta["previous_urls"] = []string{existing.URL}
		}
	}
	if mergedMeta, metaChanged, err := mergeMissingMetaJSON(existing.MetaJSON, incomingMeta); err == nil && metaChanged {
		existing.MetaJSON = mergedMeta
		changed = true
	}

	if !changed {
		report.Skipped++
		return nil
	}

	existing.UpdatedAt = im.now()
	if err := im.store.UpdateItem(ctx, existing, nil, false); err != nil {
		// Rare case: external_id collided with another active item; leave personal item intact and skip.
		if errors.Is(err, domain.ErrConflict) {
			report.Skipped++
			return nil
		}
		return fmt.Errorf("enrich existing item %s: %w", existing.ID, err)
	}
	report.Updated++

	if queueThumb && !opts.SkipThumbnails && im.jobs != nil {
		if _, err := im.jobs.EnqueueThumbnail(ctx, domain.FetchThumbnailPayload{
			ItemID:    existing.ID,
			SourceURL: existing.ThumbnailSourceURL,
			Platform:  existing.Platform,
		}); err == nil {
			report.ThumbnailsQueued++
		}
	}
	if im.aiEnrich != nil {
		_, _ = im.aiEnrich.ScheduleItemEnrich(ctx, existing)
	}
	return nil
}

type folderPathCache struct {
	byParentAndName map[string]string
}

func folderCacheKey(parentID *string, name string) string {
	p := ""
	if parentID != nil {
		p = *parentID
	}
	return p + "\x00" + name
}

func (im *Importer) loadFolderCache(ctx context.Context) (*folderPathCache, error) {
	folders, err := im.store.ListFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	c := &folderPathCache{
		byParentAndName: make(map[string]string, len(folders)),
	}
	for _, f := range folders {
		c.byParentAndName[folderCacheKey(f.ParentID, f.Name)] = f.ID
	}
	return c, nil
}

func (im *Importer) ensureFolderPath(ctx context.Context, cache *folderPathCache, rawSegments []string) (*string, int64, error) {
	var (
		parentID *string
		created  int64
	)
	for _, raw := range rawSegments {
		seg := truncateRunes(strings.TrimSpace(raw), maxImportedNameRunes)
		if seg == "" {
			continue
		}
		key := folderCacheKey(parentID, seg)
		if id, ok := cache.byParentAndName[key]; ok {
			next := id
			parentID = &next
			continue
		}

		now := im.now()
		f := domain.Folder{
			ID:        domain.NewID("fld"),
			ParentID:  parentID,
			Name:      seg,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := im.store.CreateFolderWithoutVersionBump(ctx, f); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				reloaded, loadErr := im.loadFolderCache(ctx)
				if loadErr != nil {
					return nil, created, loadErr
				}
				cache.byParentAndName = reloaded.byParentAndName
				if id, ok := cache.byParentAndName[key]; ok {
					next := id
					parentID = &next
					continue
				}
			}
			return nil, created, err
		}
		cache.byParentAndName[key] = f.ID
		next := f.ID
		parentID = &next
		created++
	}
	return parentID, created, nil
}

func collectImportTagCandidates(entry domain.ImportEntry, opts domain.ImportOptions) []string {
	if len(entry.TagNames) == 0 && (!opts.GroupAsDraftTag || len(entry.GroupNames) == 0) {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(raw string) {
		name := truncateRunes(strings.TrimSpace(raw), maxImportedNameRunes)
		if name == "" {
			return
		}
		norm := strings.ToLower(name)
		if _, dup := seen[norm]; dup {
			return
		}
		seen[norm] = struct{}{}
		out = append(out, name)
	}
	for _, t := range entry.TagNames {
		add(t)
	}
	if opts.GroupAsDraftTag {
		prefix := strings.TrimSpace(opts.DraftTagPrefix)
		for _, g := range entry.GroupNames {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}
			if prefix != "" {
				add(prefix + g)
			} else {
				add(g)
			}
		}
	}
	return out
}

func (im *Importer) resolveImportTags(ctx context.Context, cache map[string]string, names []string) ([]string, int64, error) {
	if len(names) == 0 {
		return nil, 0, nil
	}
	tagIDs := make([]string, 0, len(names))
	seenIDs := make(map[string]struct{}, len(names))
	var createdDrafts int64

	for _, rawName := range names {
		name := truncateRunes(strings.TrimSpace(rawName), maxImportedNameRunes)
		if name == "" {
			continue
		}
		normKey := strings.ToLower(name)
		if cachedID, ok := cache[normKey]; ok {
			if _, dup := seenIDs[cachedID]; !dup {
				seenIDs[cachedID] = struct{}{}
				tagIDs = append(tagIDs, cachedID)
			}
			continue
		}

		existing, err := im.store.FindTagByNameOrAlias(ctx, name)
		if err == nil {
			cache[normKey] = existing.ID
			if _, dup := seenIDs[existing.ID]; !dup {
				seenIDs[existing.ID] = struct{}{}
				tagIDs = append(tagIDs, existing.ID)
			}
			continue
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return nil, createdDrafts, err
		}

		now := im.now()
		draft := domain.Tag{
			ID:        domain.NewID("tag"),
			Name:      name,
			Aliases:   []string{},
			Status:    domain.TagStatusDraft,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := im.store.CreateTagWithoutVersionBump(ctx, draft); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				if raced, findErr := im.store.FindTagByNameOrAlias(ctx, name); findErr == nil {
					cache[normKey] = raced.ID
					if _, dup := seenIDs[raced.ID]; !dup {
						seenIDs[raced.ID] = struct{}{}
						tagIDs = append(tagIDs, raced.ID)
					}
					continue
				}
			}
			return nil, createdDrafts, err
		}
		createdDrafts++
		cache[normKey] = draft.ID
		seenIDs[draft.ID] = struct{}{}
		tagIDs = append(tagIDs, draft.ID)
	}
	return tagIDs, createdDrafts, nil
}

func (im *Importer) validateOptions(ctx context.Context, opts domain.ImportOptions) (domain.ImportOptions, error) {
	opts.DraftTagPrefix = strings.TrimSpace(opts.DraftTagPrefix)
	if len([]rune(opts.DraftTagPrefix)) > 32 {
		return opts, fmt.Errorf("%w: draft_tag_prefix must be at most 32 characters", domain.ErrInvalidInput)
	}
	opts.TargetFolderID = trimOptionalString(opts.TargetFolderID)
	if opts.TargetFolderID != nil {
		if _, err := im.store.GetFolderByID(ctx, *opts.TargetFolderID); err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func (im *Importer) enqueueImportJob(ctx context.Context, source domain.ImportSource, payload any, initialTotal int64) (domain.ImportJob, error) {
	job, err := im.jobs.Enqueue(ctx, source.JobKind(), payload, defaultImportJobMaxAttempts)
	if err != nil {
		return domain.ImportJob{}, err
	}
	ij := buildImportJob(job)
	if ij.Report.Total == 0 && initialTotal > 0 {
		ij.Report.Total = initialTotal
	}
	return ij, nil
}

func (im *Importer) resolveAndNormalize(ctx context.Context, rawURL string) (urlnorm.Result, error) {
	res, err := im.norm.Normalize(rawURL)
	if err != nil {
		return urlnorm.Result{}, err
	}
	if res.IsShortLink && im.resolver != nil {
		resolved, err := im.resolver.Resolve(ctx, res.NormalizedURL)
		if err == nil && strings.TrimSpace(resolved) != "" && resolved != res.NormalizedURL {
			if next, normErr := im.norm.Normalize(resolved); normErr == nil {
				return next, nil
			}
		}
	}
	return res, nil
}

func (im *Importer) encryptSecret(plaintext string) (string, error) {
	if im.cipher == nil {
		return "", fmt.Errorf("%w: secret cipher is required to protect third-party tokens", domain.ErrInvalidInput)
	}
	ct, err := im.cipher.Encrypt([]byte(plaintext))
	if err != nil {
		return "", fmt.Errorf("encrypt credential: %w", err)
	}
	return base64.StdEncoding.EncodeToString(ct), nil
}

func (im *Importer) decryptSecret(encoded string) (string, error) {
	if im.cipher == nil {
		return "", errors.New("secret cipher is not configured")
	}
	ct, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", fmt.Errorf("decode encrypted credential: %w", err)
	}
	plain, err := im.cipher.Decrypt(ct)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func buildImportJob(job domain.Job) domain.ImportJob {
	source := domain.ImportSourceFromJobKind(job.Kind)
	report := domain.ImportReport{
		Source: source,
		Phase:  phaseFromJobStatus(job.Status),
	}
	if trimmed := strings.TrimSpace(job.ResultJSON); trimmed != "" && trimmed != "{}" {
		var parsed domain.ImportReport
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
			if parsed.Source == "" {
				parsed.Source = source
			}
			if parsed.Phase == "" {
				parsed.Phase = phaseFromJobStatus(job.Status)
			}
			report = parsed
		}
	}
	// Ensure terminal job status is reflected consistently in report.Phase.
	switch job.Status {
	case domain.JobStatusDone:
		report.Phase = domain.ImportPhaseDone
	case domain.JobStatusFailed:
		report.Phase = domain.ImportPhaseFailed
	}
	return domain.ImportJob{
		ID:          job.ID,
		Kind:        job.Kind,
		Source:      source,
		Status:      job.Status,
		Attempts:    job.Attempts,
		MaxAttempts: job.MaxAttempts,
		LastError:   job.LastError,
		Report:      report,
		CreatedAt:   job.CreatedAt,
		UpdatedAt:   job.UpdatedAt,
	}
}

func phaseFromJobStatus(status domain.JobStatus) domain.ImportPhase {
	switch status {
	case domain.JobStatusRunning:
		return domain.ImportPhaseImporting
	case domain.JobStatusDone:
		return domain.ImportPhaseDone
	case domain.JobStatusFailed:
		return domain.ImportPhaseFailed
	default:
		return domain.ImportPhaseQueued
	}
}

func marshalImportMeta(meta map[string]any) (string, error) {
	if len(meta) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func cloneMetaMap(src map[string]any) map[string]any {
	if len(src) == 0 {
		return map[string]any{}
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func mergeMissingMetaJSON(existingJSON string, incoming map[string]any) (string, bool, error) {
	if len(incoming) == 0 {
		return existingJSON, false, nil
	}
	existing := map[string]any{}
	if trimmed := strings.TrimSpace(existingJSON); trimmed != "" && trimmed != "{}" {
		if err := json.Unmarshal([]byte(trimmed), &existing); err != nil {
			existing = map[string]any{}
		}
	}

	changed := false
	for k, v := range incoming {
		if isEmptyMetaValue(v) {
			continue
		}
		if k == "previous_urls" {
			if merged, ok := mergeStringSliceMeta(existing[k], v); ok {
				existing[k] = merged
				changed = true
			}
			continue
		}
		cur, exists := existing[k]
		if !exists || isEmptyMetaValue(cur) {
			existing[k] = v
			changed = true
		}
	}
	if !changed {
		return existingJSON, false, nil
	}
	b, err := json.Marshal(existing)
	if err != nil {
		return existingJSON, false, err
	}
	return string(b), true, nil
}

func mergeStringSliceMeta(existingVal, incomingVal any) ([]string, bool) {
	cur := toStringSlice(existingVal)
	inc := toStringSlice(incomingVal)
	if len(inc) == 0 {
		return cur, false
	}
	added := false
	for _, s := range inc {
		if s == "" || slices.Contains(cur, s) {
			continue
		}
		cur = append(cur, s)
		added = true
	}
	return cur, added
}

func toStringSlice(v any) []string {
	switch typed := v.(type) {
	case []string:
		out := make([]string, 0, len(typed))
		for _, s := range typed {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(typed))
		for _, elem := range typed {
			if s, ok := elem.(string); ok {
				if s = strings.TrimSpace(s); s != "" {
					out = append(out, s)
				}
			}
		}
		return out
	default:
		return nil
	}
}

func isEmptyMetaValue(v any) bool {
	if v == nil {
		return true
	}
	switch typed := v.(type) {
	case string:
		return strings.TrimSpace(typed) == ""
	case []string:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	n := 0
	for _, r := range s {
		if n >= maxRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func bytesTrimSpace(b []byte) []byte {
	return bytes.TrimSpace(b)
}
