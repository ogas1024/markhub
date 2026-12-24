package youtube

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

const (
	DefaultBaseURL         = "https://www.googleapis.com/youtube/v3"
	defaultMaxPages        = 120
	maxLikedVideosCap      = 5000 // YouTube LL playlist hard cap
	videoEnrichBatchSize   = 50
	defaultMaxRespBytes    = 8 << 20 // 8 MiB
	youtubeUserAgent       = "MarkHub/0.1 (+https://github.com/ogas1024/markhub)"
	defaultLikedGroupTitle = "Liked Videos"
	defaultWatchLaterTitle = "Watch Later"
)

var (
	isoDurationRegexp = regexp.MustCompile(`^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)
	youtubeIDRegexp   = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
)

// Options configures the YouTube importer adapter.
type Options struct {
	HTTP             *proxyhttp.Client
	BaseURL          string
	MaxPages         int
	MaxResponseBytes int64
}

// Adapter imports YouTube playlists, liked videos, subscribed channels (kind=account),
// Google Takeout CSV exports, and client/extension-collected Watch Later JSON.
type Adapter struct {
	httpClient   *proxyhttp.Client
	baseURL      string
	maxPages     int
	maxRespBytes int64
}

// New constructs a YouTube Adapter.
func New(opts Options) *Adapter {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	maxPages := opts.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	maxResp := opts.MaxResponseBytes
	if maxResp <= 0 {
		maxResp = defaultMaxRespBytes
	}
	return &Adapter{
		httpClient:   opts.HTTP,
		baseURL:      base,
		maxPages:     maxPages,
		maxRespBytes: maxResp,
	}
}

// ---------- OAuth Data API v3 ----------

type ytPageInfo struct {
	TotalResults int64 `json:"totalResults"`
}

type ytThumb struct {
	URL string `json:"url"`
}

type ytThumbnails struct {
	MaxRes   *ytThumb `json:"maxres"`
	Standard *ytThumb `json:"standard"`
	High     *ytThumb `json:"high"`
	Medium   *ytThumb `json:"medium"`
	Default  *ytThumb `json:"default"`
}

func (t ytThumbnails) bestURL() string {
	for _, c := range []*ytThumb{t.High, t.Standard, t.MaxRes, t.Medium, t.Default} {
		if c != nil && strings.TrimSpace(c.URL) != "" {
			return strings.TrimSpace(c.URL)
		}
	}
	return ""
}

type ytPlaylistsResponse struct {
	NextPageToken string     `json:"nextPageToken"`
	PageInfo      ytPageInfo `json:"pageInfo"`
	Items         []struct {
		ID      string `json:"id"`
		Snippet struct {
			Title string `json:"title"`
		} `json:"snippet"`
	} `json:"items"`
}

type ytPlaylistItemsResponse struct {
	NextPageToken string     `json:"nextPageToken"`
	PageInfo      ytPageInfo `json:"pageInfo"`
	Items         []struct {
		Snippet struct {
			PublishedAt            string       `json:"publishedAt"`
			Title                  string       `json:"title"`
			Description            string       `json:"description"`
			Thumbnails             ytThumbnails `json:"thumbnails"`
			VideoOwnerChannelTitle string       `json:"videoOwnerChannelTitle"`
			VideoOwnerChannelID    string       `json:"videoOwnerChannelId"`
			ChannelTitle           string       `json:"channelTitle"`
			ResourceID             struct {
				Kind    string `json:"kind"`
				VideoID string `json:"videoId"`
			} `json:"resourceId"`
		} `json:"snippet"`
		ContentDetails struct {
			VideoID          string `json:"videoId"`
			VideoPublishedAt string `json:"videoPublishedAt"`
		} `json:"contentDetails"`
	} `json:"items"`
}

type ytSubscriptionsResponse struct {
	NextPageToken string     `json:"nextPageToken"`
	PageInfo      ytPageInfo `json:"pageInfo"`
	Items         []struct {
		Snippet struct {
			PublishedAt string       `json:"publishedAt"`
			Title       string       `json:"title"`
			Description string       `json:"description"`
			Thumbnails  ytThumbnails `json:"thumbnails"`
			ResourceID  struct {
				ChannelID string `json:"channelId"`
			} `json:"resourceId"`
		} `json:"snippet"`
	} `json:"items"`
}

type ytVideosResponse struct {
	Items []struct {
		ID      string `json:"id"`
		Snippet struct {
			PublishedAt  string       `json:"publishedAt"`
			Title        string       `json:"title"`
			Description  string       `json:"description"`
			ChannelTitle string       `json:"channelTitle"`
			ChannelID    string       `json:"channelId"`
			Tags         []string     `json:"tags"`
			Thumbnails   ytThumbnails `json:"thumbnails"`
		} `json:"snippet"`
		ContentDetails struct {
			Duration string `json:"duration"`
		} `json:"contentDetails"`
	} `json:"items"`
}

// FetchOAuth queries user playlists, liked videos (LL), and subscribed channels via YouTube Data API v3.
// Uses configured ScopeYouTube outbound proxy with direct fallback.
func (a *Adapter) FetchOAuth(
	ctx context.Context,
	accessToken string,
	opts domain.YouTubeFetchOptions,
	onProgress func(fetched, total int64),
) ([]domain.ImportEntry, error) {
	if a.httpClient == nil {
		return nil, fmt.Errorf("%w: outbound http client is not configured", domain.ErrPermanent)
	}
	token := strings.TrimSpace(accessToken)
	if token == "" {
		return nil, fmt.Errorf("%w: youtube OAuth access token is required", domain.ErrPermanent)
	}
	if !opts.IncludePlaylists && !opts.IncludeLiked && !opts.IncludeSubscriptions {
		return nil, fmt.Errorf("%w: select at least one YouTube source (playlists, liked, or subscriptions)", domain.ErrPermanent)
	}

	acc := newAccumulator()
	var totalHint int64
	emit := func() {
		if onProgress != nil {
			n := int64(len(acc.order))
			tot := totalHint
			if n > tot {
				tot = n
			}
			onProgress(n, tot)
		}
	}

	if opts.IncludePlaylists {
		playlists, err := a.fetchUserPlaylists(ctx, token)
		if err != nil {
			return nil, err
		}
		for _, pl := range playlists {
			if err := a.fetchPlaylistItems(ctx, token, pl.id, pl.title, 0, acc, &totalHint, emit); err != nil {
				return nil, err
			}
		}
	}

	if opts.IncludeLiked {
		if err := a.fetchPlaylistItems(ctx, token, "LL", defaultLikedGroupTitle, maxLikedVideosCap, acc, &totalHint, emit); err != nil {
			return nil, err
		}
	}

	if opts.IncludeSubscriptions {
		if err := a.fetchSubscriptions(ctx, token, acc, &totalHint, emit); err != nil {
			return nil, err
		}
	}

	if opts.EnrichVideos {
		videoIDs := acc.videoIDs()
		if len(videoIDs) > 0 {
			if err := a.enrichVideosMetadata(ctx, token, videoIDs, acc); err != nil {
				// Propagate auth/quota/network failures so transient retries work; ignore empty results.
				return nil, err
			}
		}
	}

	emit()
	return acc.entries(), nil
}

type playlistRef struct {
	id    string
	title string
}

func (a *Adapter) fetchUserPlaylists(ctx context.Context, token string) ([]playlistRef, error) {
	var out []playlistRef
	pageToken := ""
	for page := 0; page < a.maxPages; page++ {
		params := url.Values{
			"part":       {"snippet,contentDetails"},
			"mine":       {"true"},
			"maxResults": {"50"},
		}
		if pageToken != "" {
			params.Set("pageToken", pageToken)
		}
		var resp ytPlaylistsResponse
		if err := a.doGET(ctx, token, "/playlists", params, &resp); err != nil {
			return nil, err
		}
		for _, item := range resp.Items {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				continue
			}
			title := strings.TrimSpace(item.Snippet.Title)
			if title == "" {
				title = id
			}
			out = append(out, playlistRef{id: id, title: title})
		}
		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}
	return out, nil
}

func (a *Adapter) fetchPlaylistItems(
	ctx context.Context,
	token, playlistID, playlistTitle string,
	maxItems int,
	acc *accumulator,
	totalHint *int64,
	emit func(),
) error {
	pageToken := ""
	collected := 0
	addedHint := false

	for page := 0; page < a.maxPages; page++ {
		params := url.Values{
			"part":       {"snippet,contentDetails"},
			"playlistId": {playlistID},
			"maxResults": {"50"},
		}
		if pageToken != "" {
			params.Set("pageToken", pageToken)
		}
		var resp ytPlaylistItemsResponse
		if err := a.doGET(ctx, token, "/playlistItems", params, &resp); err != nil {
			// Liked playlist LL returns 404 when empty/disabled on brand accounts; skip cleanly.
			if playlistID == "LL" && errors.Is(err, errYouTubeNotFound) {
				return nil
			}
			return err
		}
		if !addedHint && resp.PageInfo.TotalResults > 0 {
			est := resp.PageInfo.TotalResults
			if maxItems > 0 && est > int64(maxItems) {
				est = int64(maxItems)
			}
			*totalHint += est
			addedHint = true
		}

		for _, it := range resp.Items {
			vid := strings.TrimSpace(firstNonEmpty(it.ContentDetails.VideoID, it.Snippet.ResourceID.VideoID))
			if vid == "" {
				continue
			}
			title := strings.TrimSpace(it.Snippet.Title)
			isInvalid := title == "Deleted video" || title == "Private video"
			channel := strings.TrimSpace(firstNonEmpty(it.Snippet.VideoOwnerChannelTitle, it.Snippet.ChannelTitle))
			thumb := it.Snippet.Thumbnails.bestURL()
			if thumb == "" && !isInvalid {
				thumb = defaultYouTubeThumb(vid)
			}

			meta := map[string]any{
				"video_id":   vid,
				"is_invalid": isInvalid,
			}
			if channel != "" {
				meta["channel"] = channel
				meta["uploader"] = channel
			}
			if it.Snippet.VideoOwnerChannelID != "" {
				meta["channel_id"] = strings.TrimSpace(it.Snippet.VideoOwnerChannelID)
			}
			if desc := strings.TrimSpace(it.Snippet.Description); desc != "" {
				meta["description"] = desc
			}
			if pub := parseYouTubeTime(it.ContentDetails.VideoPublishedAt); pub != nil {
				meta["published_at"] = pub.Format(time.RFC3339)
			}
			var groups []string
			var folderPath []string
			if playlistTitle != "" {
				groups = []string{playlistTitle}
				folderPath = []string{playlistTitle}
				meta["playlists"] = []string{playlistTitle}
			}

			acc.addVideo(vid, domain.ImportEntry{
				URL:                "https://www.youtube.com/watch?v=" + vid,
				Title:              firstNonEmpty(title, vid),
				OriginalTitle:      firstNonEmpty(title, vid),
				ExternalID:         vid,
				FolderPath:         folderPath,
				GroupNames:         groups,
				ThumbnailSourceURL: thumb,
				Meta:               meta,
				SourceCreatedAt:    parseYouTubeTime(it.Snippet.PublishedAt),
			})
			collected++
			if maxItems > 0 && collected >= maxItems {
				emit()
				return nil
			}
		}
		emit()
		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}
	return nil
}

func (a *Adapter) fetchSubscriptions(
	ctx context.Context,
	token string,
	acc *accumulator,
	totalHint *int64,
	emit func(),
) error {
	pageToken := ""
	addedHint := false

	for page := 0; page < a.maxPages; page++ {
		params := url.Values{
			"part":       {"snippet"},
			"mine":       {"true"},
			"maxResults": {"50"},
		}
		if pageToken != "" {
			params.Set("pageToken", pageToken)
		}
		var resp ytSubscriptionsResponse
		if err := a.doGET(ctx, token, "/subscriptions", params, &resp); err != nil {
			return err
		}
		if !addedHint && resp.PageInfo.TotalResults > 0 {
			*totalHint += resp.PageInfo.TotalResults
			addedHint = true
		}

		for _, sub := range resp.Items {
			channelID := strings.TrimSpace(sub.Snippet.ResourceID.ChannelID)
			if channelID == "" {
				continue
			}
			title := firstNonEmpty(sub.Snippet.Title, channelID)
			meta := map[string]any{
				"channel_id": channelID,
				"channel":    title,
				"nickname":   title,
			}
			if desc := strings.TrimSpace(sub.Snippet.Description); desc != "" {
				meta["description"] = desc
			}
			acc.addChannel(channelID, domain.ImportEntry{
				URL:                "https://www.youtube.com/channel/" + channelID,
				Title:              title,
				OriginalTitle:      title,
				ExternalID:         channelID,
				GroupNames:         []string{"YouTube Subscriptions"},
				ThumbnailSourceURL: sub.Snippet.Thumbnails.bestURL(),
				Meta:               meta,
				SourceCreatedAt:    parseYouTubeTime(sub.Snippet.PublishedAt),
			})
		}
		emit()
		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}
	return nil
}

func (a *Adapter) enrichVideosMetadata(ctx context.Context, token string, videoIDs []string, acc *accumulator) error {
	for start := 0; start < len(videoIDs); start += videoEnrichBatchSize {
		end := min(start+videoEnrichBatchSize, len(videoIDs))
		batch := videoIDs[start:end]
		params := url.Values{
			"part": {"snippet,contentDetails"},
			"id":   {strings.Join(batch, ",")},
		}
		var resp ytVideosResponse
		if err := a.doGET(ctx, token, "/videos", params, &resp); err != nil {
			return err
		}
		for _, v := range resp.Items {
			entry, ok := acc.byKey["vid:"+v.ID]
			if !ok {
				continue
			}
			if entry.Meta == nil {
				entry.Meta = map[string]any{}
			}
			if title := strings.TrimSpace(v.Snippet.Title); title != "" &&
				(entry.Title == "" || entry.Title == v.ID) {
				entry.Title = title
				entry.OriginalTitle = title
			}
			if ch := strings.TrimSpace(v.Snippet.ChannelTitle); ch != "" {
				entry.Meta["channel"] = ch
				entry.Meta["uploader"] = ch
			}
			if v.Snippet.ChannelID != "" {
				entry.Meta["channel_id"] = strings.TrimSpace(v.Snippet.ChannelID)
			}
			if desc := strings.TrimSpace(v.Snippet.Description); desc != "" {
				entry.Meta["description"] = desc
			}
			if dur := ParseDurationSeconds(v.ContentDetails.Duration); dur > 0 {
				entry.Meta["duration"] = dur
			}
			if pub := parseYouTubeTime(v.Snippet.PublishedAt); pub != nil {
				entry.Meta["published_at"] = pub.Format(time.RFC3339)
			}
			if len(v.Snippet.Tags) > 0 && entry.Keywords == "" {
				entry.Keywords = strings.Join(cleanStrings(v.Snippet.Tags), " ")
			}
			if thumb := v.Snippet.Thumbnails.bestURL(); thumb != "" {
				entry.ThumbnailSourceURL = thumb
			}
		}
	}
	return nil
}

var errYouTubeNotFound = errors.New("youtube resource not found")

func (a *Adapter) doGET(ctx context.Context, token, endpointPath string, params url.Values, out any) error {
	u := a.baseURL + endpointPath
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("build youtube request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", youtubeUserAgent)

	resp, err := a.httpClient.DoWithFallback(ctx, domain.ScopeYouTube, req, true)
	if err != nil {
		return fmt.Errorf("youtube API request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := proxyhttp.ReadBodyLimited(resp.Body, a.maxRespBytes)
	if err != nil {
		return fmt.Errorf("read youtube API response: %w", err)
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%w: youtube OAuth token unauthorized (HTTP 401)", domain.ErrPermanent)
	case resp.StatusCode == http.StatusNotFound:
		return errYouTubeNotFound
	case resp.StatusCode == http.StatusForbidden:
		lower := strings.ToLower(string(body))
		if strings.Contains(lower, "quotaexceeded") || strings.Contains(lower, "ratelimitexceeded") {
			return fmt.Errorf("youtube API quota or rate limit exceeded (HTTP 403)")
		}
		return fmt.Errorf("%w: youtube API forbidden (HTTP 403)", domain.ErrPermanent)
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("youtube API temporary error (HTTP %d)", resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("%w: youtube API error (HTTP %d)", domain.ErrPermanent, resp.StatusCode)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode youtube API response: %w", err)
	}
	return nil
}

// ---------- Google Takeout CSV Parser ----------

// ParseTakeoutCSV parses Google Takeout YouTube CSV files:
//   - Liked videos / Playlist / Watch Later CSV (with or without Takeout metadata preamble)
//   - Subscriptions CSV (Channel Id, Channel Url, Channel Title -> kind=account)
func (a *Adapter) ParseTakeoutCSV(data []byte, playlistName string) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(cleaned) == 0 {
		return nil, errors.New("youtube takeout csv is empty")
	}

	r := csv.NewReader(bytes.NewReader(cleaned))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	var rows [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse youtube takeout csv: %w", err)
		}
		rows = append(rows, rec)
	}
	if len(rows) == 0 {
		return nil, errors.New("youtube takeout csv has no rows")
	}

	acc := newAccumulator()
	inferredPlaylist := strings.TrimSpace(playlistName)

	// Detect header row (Takeout playlist exports often include a 2-row playlist metadata table
	// above the actual "Video ID,Playlist Video Creation Timestamp" table).
	videoHeaderIdx := -1
	subHeaderIdx := -1
	for i, rec := range rows {
		normCols := normalizeCSVHeaders(rec)
		if hasAnyCol(normCols, "playlist id") && hasAnyCol(normCols, "title") && i+1 < len(rows) {
			titleIdx := findColIdx(normCols, "title")
			if inferredPlaylist == "" && titleIdx >= 0 && titleIdx < len(rows[i+1]) {
				inferredPlaylist = strings.TrimSpace(rows[i+1][titleIdx])
			}
			continue
		}
		if hasAnyCol(normCols, "video id", "videoid", "video_id") {
			videoHeaderIdx = i
			break
		}
		if hasAnyCol(normCols, "channel id", "channel_id") && hasAnyCol(normCols, "channel url", "channel_url", "channel title", "channel_title") {
			subHeaderIdx = i
			break
		}
	}

	if subHeaderIdx >= 0 {
		hdr := normalizeCSVHeaders(rows[subHeaderIdx])
		idIdx := findColIdx(hdr, "channel id", "channel_id")
		urlIdx := findColIdx(hdr, "channel url", "channel_url")
		titleIdx := findColIdx(hdr, "channel title", "channel_title", "title")
		for _, rec := range rows[subHeaderIdx+1:] {
			cid := cellAt(rec, idIdx)
			curl := cellAt(rec, urlIdx)
			ctitle := cellAt(rec, titleIdx)
			if cid == "" && curl == "" {
				continue
			}
			if curl == "" && cid != "" {
				curl = "https://www.youtube.com/channel/" + cid
			}
			if strings.HasPrefix(strings.ToLower(curl), "http://www.youtube.com/") {
				curl = "https://" + curl[len("http://"):]
			}
			title := firstNonEmpty(ctitle, cid, curl)
			meta := map[string]any{"channel": title, "nickname": title}
			if cid != "" {
				meta["channel_id"] = cid
			}
			acc.addChannel(firstNonEmpty(cid, curl), domain.ImportEntry{
				URL:           curl,
				Title:         title,
				OriginalTitle: title,
				ExternalID:    cid,
				GroupNames:    []string{"YouTube Subscriptions"},
				Meta:          meta,
			})
		}
		if len(acc.order) == 0 {
			return nil, errors.New("no YouTube subscriptions found in Takeout CSV")
		}
		return acc.entries(), nil
	}

	if videoHeaderIdx < 0 {
		return nil, errors.New("unrecognized YouTube Takeout CSV headers (expected Video ID or Channel Id)")
	}

	hdr := normalizeCSVHeaders(rows[videoHeaderIdx])
	vidIdx := findColIdx(hdr, "video id", "videoid", "video_id")
	timeIdx := findColIdx(hdr, "playlist video creation timestamp", "time added", "timestamp", "added_at", "created_at")
	titleIdx := findColIdx(hdr, "title", "video title")
	channelIdx := findColIdx(hdr, "channel", "channel title", "uploader")

	group := inferredPlaylist
	for _, rec := range rows[videoHeaderIdx+1:] {
		vid := extractVideoID(cellAt(rec, vidIdx))
		if vid == "" {
			continue
		}
		title := cellAt(rec, titleIdx)
		if title == "" {
			title = "YouTube Video (" + vid + ")"
		}
		ch := cellAt(rec, channelIdx)
		meta := map[string]any{"video_id": vid}
		if ch != "" {
			meta["channel"] = ch
			meta["uploader"] = ch
		}
		var groups, folderPath []string
		if group != "" {
			groups = []string{group}
			folderPath = []string{group}
			meta["playlists"] = []string{group}
		}
		acc.addVideo(vid, domain.ImportEntry{
			URL:                "https://www.youtube.com/watch?v=" + vid,
			Title:              title,
			OriginalTitle:      title,
			ExternalID:         vid,
			FolderPath:         folderPath,
			GroupNames:         groups,
			ThumbnailSourceURL: defaultYouTubeThumb(vid),
			Meta:               meta,
			SourceCreatedAt:    parseYouTubeTime(cellAt(rec, timeIdx)),
		})
	}
	if len(acc.order) == 0 {
		return nil, errors.New("no YouTube videos found in Takeout CSV")
	}
	return acc.entries(), nil
}

// ---------- Unified Client / Extension JSON Parser (Watch Later, Playlists, Channels) ----------

type rawYTEnvelope struct {
	SchemaVersion int             `json:"schema_version"`
	PlaylistTitle string          `json:"playlist_title"`
	Playlists     []rawYTPlaylist `json:"playlists"`
	Videos        []rawYTVideo    `json:"videos"`
	Items         []rawYTVideo    `json:"items"`
	WatchLater    []rawYTVideo    `json:"watch_later"`
	Channels      []rawYTChannel  `json:"channels"`
	Subscriptions []rawYTChannel  `json:"subscriptions"`
}

type rawYTPlaylist struct {
	ID     string       `json:"id"`
	Title  string       `json:"title"`
	Name   string       `json:"name"`
	Items  []rawYTVideo `json:"items"`
	Videos []rawYTVideo `json:"videos"`
}

type rawYTVideo struct {
	VideoID       string   `json:"video_id"`
	ID            string   `json:"id"`
	URL           string   `json:"url"`
	Title         string   `json:"title"`
	Channel       string   `json:"channel"`
	ChannelTitle  string   `json:"channel_title"`
	Uploader      string   `json:"uploader"`
	ChannelID     string   `json:"channel_id"`
	Description   string   `json:"description"`
	Thumbnail     string   `json:"thumbnail"`
	ThumbnailURL  string   `json:"thumbnail_url"`
	Duration      any      `json:"duration"`
	PublishedAt   string   `json:"published_at"`
	AddedAt       string   `json:"added_at"`
	Playlist      string   `json:"playlist"`
	PlaylistTitle string   `json:"playlist_title"`
	Playlists     []string `json:"playlists"`
	Tags          []string `json:"tags"`
	Note          string   `json:"note"`
}

type rawYTChannel struct {
	ChannelID   string   `json:"channel_id"`
	ID          string   `json:"id"`
	Handle      string   `json:"handle"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Avatar      string   `json:"avatar"`
	Thumbnail   string   `json:"thumbnail"`
	Groups      []string `json:"groups"`
	Tags        []string `json:"tags"`
	AddedAt     string   `json:"added_at"`
}

// ParseJSON parses client/extension-pushed YouTube JSON (Watch Later DOM scrapes, playlists, channels).
func (a *Adapter) ParseJSON(data []byte, defaultPlaylist string) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(cleaned) == 0 {
		return nil, errors.New("youtube json payload is empty")
	}

	acc := newAccumulator()
	fallbackGroup := strings.TrimSpace(defaultPlaylist)

	switch cleaned[0] {
	case '[':
		var elems []json.RawMessage
		if err := json.Unmarshal(cleaned, &elems); err != nil {
			return nil, fmt.Errorf("decode youtube json array: %w", err)
		}
		for _, elem := range elems {
			var probe map[string]json.RawMessage
			if err := json.Unmarshal(elem, &probe); err != nil {
				return nil, fmt.Errorf("decode youtube array item: %w", err)
			}
			_, hasVid := probe["video_id"]
			_, hasChan := probe["channel_id"]
			_, hasHandle := probe["handle"]
			if !hasVid && (hasChan || hasHandle) {
				var ch rawYTChannel
				if err := json.Unmarshal(elem, &ch); err != nil {
					return nil, fmt.Errorf("decode youtube channel item: %w", err)
				}
				addRawChannel(acc, ch)
				continue
			}
			var v rawYTVideo
			if err := json.Unmarshal(elem, &v); err != nil {
				return nil, fmt.Errorf("decode youtube video item: %w", err)
			}
			addRawVideo(acc, v, fallbackGroup)
		}
	case '{':
		var env rawYTEnvelope
		if err := json.Unmarshal(cleaned, &env); err != nil {
			return nil, fmt.Errorf("decode youtube json object: %w", err)
		}
		if fallbackGroup == "" {
			fallbackGroup = strings.TrimSpace(env.PlaylistTitle)
		}
		for _, pl := range env.Playlists {
			plTitle := firstNonEmpty(pl.Title, pl.Name, fallbackGroup)
			for _, v := range pl.Items {
				addRawVideo(acc, v, plTitle)
			}
			for _, v := range pl.Videos {
				addRawVideo(acc, v, plTitle)
			}
		}
		for _, v := range env.WatchLater {
			addRawVideo(acc, v, firstNonEmpty(fallbackGroup, defaultWatchLaterTitle))
		}
		for _, v := range env.Videos {
			addRawVideo(acc, v, fallbackGroup)
		}
		for _, v := range env.Items {
			addRawVideo(acc, v, fallbackGroup)
		}
		for _, ch := range env.Channels {
			addRawChannel(acc, ch)
		}
		for _, ch := range env.Subscriptions {
			addRawChannel(acc, ch)
		}
	default:
		return nil, errors.New("youtube payload must be a JSON object or array")
	}

	if len(acc.order) == 0 {
		return nil, errors.New("no YouTube videos or channels found in JSON payload")
	}
	return acc.entries(), nil
}

func addRawVideo(acc *accumulator, v rawYTVideo, parentPlaylist string) {
	vid := extractVideoID(firstNonEmpty(v.VideoID, v.ID, v.URL))
	rawURL := strings.TrimSpace(v.URL)
	if vid != "" {
		rawURL = "https://www.youtube.com/watch?v=" + vid
	} else if !strings.HasPrefix(strings.ToLower(rawURL), "http://") && !strings.HasPrefix(strings.ToLower(rawURL), "https://") {
		return
	}

	title := firstNonEmpty(v.Title, vid, rawURL)
	channel := firstNonEmpty(v.Channel, v.ChannelTitle, v.Uploader)
	thumb := normalizeHTTPURL(firstNonEmpty(v.Thumbnail, v.ThumbnailURL))
	if thumb == "" && vid != "" {
		thumb = defaultYouTubeThumb(vid)
	}

	var groups []string
	if parentPlaylist != "" {
		groups = mergeUnique(groups, []string{parentPlaylist})
	}
	for _, g := range []string{v.PlaylistTitle, v.Playlist} {
		if strings.TrimSpace(g) != "" {
			groups = mergeUnique(groups, []string{g})
		}
	}
	groups = mergeUnique(groups, v.Playlists)

	var folderPath []string
	if len(groups) > 0 {
		folderPath = []string{groups[0]}
	}

	meta := map[string]any{}
	if vid != "" {
		meta["video_id"] = vid
	}
	if channel != "" {
		meta["channel"] = channel
		meta["uploader"] = channel
	}
	if cid := strings.TrimSpace(v.ChannelID); cid != "" {
		meta["channel_id"] = cid
	}
	if desc := strings.TrimSpace(v.Description); desc != "" {
		meta["description"] = desc
	}
	if dur := parseAnyDuration(v.Duration); dur > 0 {
		meta["duration"] = dur
	}
	if pub := parseYouTubeTime(v.PublishedAt); pub != nil {
		meta["published_at"] = pub.Format(time.RFC3339)
	}
	if len(groups) > 0 {
		meta["playlists"] = append([]string(nil), groups...)
	}

	key := vid
	if key == "" {
		key = strings.ToLower(rawURL)
	}
	acc.addVideo(key, domain.ImportEntry{
		URL:                rawURL,
		Title:              title,
		OriginalTitle:      title,
		ExternalID:         vid,
		Note:               strings.TrimSpace(v.Note),
		FolderPath:         folderPath,
		TagNames:           cleanStrings(v.Tags),
		GroupNames:         groups,
		ThumbnailSourceURL: thumb,
		Meta:               meta,
		SourceCreatedAt:    parseYouTubeTime(firstNonEmpty(v.AddedAt, v.PublishedAt)),
	})
}

func addRawChannel(acc *accumulator, ch rawYTChannel) {
	cid := strings.TrimSpace(firstNonEmpty(ch.ChannelID, ch.ID))
	handle := strings.TrimSpace(ch.Handle)
	rawURL := normalizeHTTPURL(ch.URL)
	if rawURL == "" {
		switch {
		case cid != "":
			rawURL = "https://www.youtube.com/channel/" + cid
		case handle != "":
			if !strings.HasPrefix(handle, "@") {
				handle = "@" + handle
			}
			rawURL = "https://www.youtube.com/" + handle
		default:
			return
		}
	}
	title := firstNonEmpty(ch.Title, ch.Name, handle, cid, rawURL)
	meta := map[string]any{
		"channel":  title,
		"nickname": title,
	}
	if cid != "" {
		meta["channel_id"] = cid
	}
	if desc := strings.TrimSpace(ch.Description); desc != "" {
		meta["description"] = desc
	}
	groups := mergeUnique(nil, ch.Groups)
	if len(groups) == 0 {
		groups = []string{"YouTube Subscriptions"}
	}
	acc.addChannel(firstNonEmpty(cid, handle, strings.ToLower(rawURL)), domain.ImportEntry{
		URL:                rawURL,
		Title:              title,
		OriginalTitle:      title,
		ExternalID:         cid,
		TagNames:           cleanStrings(ch.Tags),
		GroupNames:         groups,
		ThumbnailSourceURL: normalizeHTTPURL(firstNonEmpty(ch.Avatar, ch.Thumbnail)),
		Meta:               meta,
		SourceCreatedAt:    parseYouTubeTime(ch.AddedAt),
	})
}

// ---------- Deduplicating Accumulator & Helpers ----------

type accumulator struct {
	order []string
	byKey map[string]*domain.ImportEntry
}

func newAccumulator() *accumulator {
	return &accumulator{
		byKey: make(map[string]*domain.ImportEntry),
	}
}

func (a *accumulator) addVideo(idKey string, entry domain.ImportEntry) {
	a.merge("vid:"+idKey, entry)
}

func (a *accumulator) addChannel(idKey string, entry domain.ImportEntry) {
	a.merge("ch:"+idKey, entry)
}

func (a *accumulator) videoIDs() []string {
	var ids []string
	for _, k := range a.order {
		if vid, ok := strings.CutPrefix(k, "vid:"); ok && youtubeIDRegexp.MatchString(vid) {
			ids = append(ids, vid)
		}
	}
	return ids
}

func (a *accumulator) merge(key string, incoming domain.ImportEntry) {
	existing, ok := a.byKey[key]
	if !ok {
		cp := incoming
		a.byKey[key] = &cp
		a.order = append(a.order, key)
		return
	}
	existing.GroupNames = mergeUnique(existing.GroupNames, incoming.GroupNames)
	existing.TagNames = mergeUnique(existing.TagNames, incoming.TagNames)
	if len(existing.FolderPath) == 0 && len(incoming.FolderPath) > 0 {
		existing.FolderPath = incoming.FolderPath
	}
	if existing.ThumbnailSourceURL == "" && incoming.ThumbnailSourceURL != "" {
		existing.ThumbnailSourceURL = incoming.ThumbnailSourceURL
	}
	if existing.Note == "" && incoming.Note != "" {
		existing.Note = incoming.Note
	}
	if existing.Meta == nil && incoming.Meta != nil {
		existing.Meta = make(map[string]any, len(incoming.Meta))
	}
	for mk, mv := range incoming.Meta {
		if mk == "playlists" {
			cur, _ := existing.Meta[mk].([]string)
			inc, _ := mv.([]string)
			existing.Meta[mk] = mergeUnique(cur, inc)
			continue
		}
		if _, exists := existing.Meta[mk]; !exists {
			existing.Meta[mk] = mv
		}
	}
}

func (a *accumulator) entries() []domain.ImportEntry {
	out := make([]domain.ImportEntry, 0, len(a.order))
	for _, k := range a.order {
		out = append(out, *a.byKey[k])
	}
	return out
}

// ParseDurationSeconds converts YouTube ISO-8601 ("PT1H2M3S") or "HH:MM:SS"/"MM:SS" strings into seconds.
func ParseDurationSeconds(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		return n
	}
	if m := isoDurationRegexp.FindStringSubmatch(strings.ToUpper(s)); m != nil {
		var total int64
		if m[1] != "" {
			d, _ := strconv.ParseInt(m[1], 10, 64)
			total += d * 86400
		}
		if m[2] != "" {
			h, _ := strconv.ParseInt(m[2], 10, 64)
			total += h * 3600
		}
		if m[3] != "" {
			mins, _ := strconv.ParseInt(m[3], 10, 64)
			total += mins * 60
		}
		if m[4] != "" {
			sec, _ := strconv.ParseInt(m[4], 10, 64)
			total += sec
		}
		return total
	}
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		var total int64
		for _, p := range parts {
			n, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64)
			if err != nil || n < 0 {
				return 0
			}
			total = total*60 + n
		}
		return total
	}
	return 0
}

func parseAnyDuration(v any) int64 {
	switch typed := v.(type) {
	case float64:
		if typed > 0 {
			return int64(typed)
		}
	case int64:
		if typed > 0 {
			return typed
		}
	case string:
		return ParseDurationSeconds(typed)
	}
	return 0
}

func extractVideoID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if youtubeIDRegexp.MatchString(s) {
		return s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "youtu.be" {
		seg := strings.Trim(strings.Split(strings.TrimPrefix(u.Path, "/"), "/")[0], "/")
		if youtubeIDRegexp.MatchString(seg) {
			return seg
		}
	}
	if strings.HasSuffix(host, "youtube.com") {
		if v := strings.TrimSpace(u.Query().Get("v")); youtubeIDRegexp.MatchString(v) {
			return v
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) >= 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") {
			if youtubeIDRegexp.MatchString(parts[1]) {
				return parts[1]
			}
		}
	}
	return ""
}

func defaultYouTubeThumb(videoID string) string {
	return "https://i.ytimg.com/vi/" + videoID + "/hqdefault.jpg"
}

func parseYouTubeTime(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05 UTC",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05-0700",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func normalizeCSVHeaders(rec []string) []string {
	out := make([]string, len(rec))
	for i, c := range rec {
		out[i] = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(c, "\uFEFF")))
	}
	return out
}

func hasAnyCol(cols []string, names ...string) bool {
	return findColIdx(cols, names...) >= 0
}

func findColIdx(cols []string, names ...string) int {
	for i, c := range cols {
		for _, n := range names {
			if c == n {
				return i
			}
		}
	}
	return -1
}

func cellAt(rec []string, idx int) string {
	if idx < 0 || idx >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[idx])
}

func normalizeHTTPURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return s
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func cleanStrings(in []string) []string {
	var out []string
	for _, s := range in {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func mergeUnique(base, extra []string) []string {
	out := base
	for _, raw := range extra {
		s := strings.TrimSpace(raw)
		if s == "" || slices.Contains(out, s) {
			continue
		}
		out = append(out, s)
	}
	return out
}
