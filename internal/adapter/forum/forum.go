package forum

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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
	DefaultDiscourseBaseURL = "https://linux.do"
	DefaultRedditAPIBaseURL = "https://oauth.reddit.com"
	defaultMaxPages         = 100
	defaultMaxRespBytes     = 8 << 20 // 8 MiB
	forumUserAgent          = "MarkHub/0.1 (+https://github.com/ogas1024/markhub)"
)

var htmlTagRegexp = regexp.MustCompile(`<[^>]+>`)

// Options configures the Forum importer adapter (Discourse/Linux.DO, Reddit, NodeSeek/NGA generic JSON).
type Options struct {
	HTTP             *proxyhttp.Client
	RedditBaseURL    string
	MaxPages         int
	MaxResponseBytes int64
}

// Adapter fetches or parses saved forum posts/topics from Discourse (Linux.DO), Reddit,
// NodeSeek, NGA, and generic forum JSON/CSV exports.
type Adapter struct {
	httpClient    *proxyhttp.Client
	redditBaseURL string
	maxPages      int
	maxRespBytes  int64
}

// New constructs a Forum Adapter.
func New(opts Options) *Adapter {
	redditBase := strings.TrimRight(strings.TrimSpace(opts.RedditBaseURL), "/")
	if redditBase == "" {
		redditBase = DefaultRedditAPIBaseURL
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
		httpClient:    opts.HTTP,
		redditBaseURL: redditBase,
		maxPages:      maxPages,
		maxRespBytes:  maxResp,
	}
}

// ---------- Discourse / Linux.DO API & JSON ----------

type discourseBookmarksEnvelope struct {
	UserBookmarkList *struct {
		MoreBookmarksURL string              `json:"more_bookmarks_url"`
		Bookmarks        []discourseBookmark `json:"bookmarks"`
	} `json:"user_bookmark_list"`
	Bookmarks []discourseBookmark `json:"bookmarks"`
	TopicList *struct {
		Topics []discourseTopic `json:"topics"`
	} `json:"topic_list"`
}

type discourseBookmark struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	TopicID         int64    `json:"topic_id"`
	PostNumber      int64    `json:"post_number"`
	Title           string   `json:"title"`
	FancyTitle      string   `json:"fancy_title"`
	Slug            string   `json:"slug"`
	BookmarkableURL string   `json:"bookmarkable_url"`
	Excerpt         string   `json:"excerpt"`
	CreatedAt       string   `json:"created_at"`
	CategoryID      int64    `json:"category_id"`
	CategoryName    string   `json:"category_name"`
	Tags            []string `json:"tags"`
	User            *struct {
		Username string `json:"username"`
		Name     string `json:"name"`
	} `json:"user"`
}

type discourseTopic struct {
	ID         int64    `json:"id"`
	Title      string   `json:"title"`
	FancyTitle string   `json:"fancy_title"`
	Slug       string   `json:"slug"`
	Excerpt    string   `json:"excerpt"`
	CreatedAt  string   `json:"created_at"`
	Tags       []string `json:"tags"`
	PostsCount int64    `json:"posts_count"`
}

// FetchDiscourseAPI fetches Discourse / Linux.DO user bookmarks via /u/{username}/bookmarks.json.
func (a *Adapter) FetchDiscourseAPI(
	ctx context.Context,
	baseURL, username, apiKey string,
	onProgress func(fetched, total int64),
) ([]domain.ImportEntry, error) {
	if a.httpClient == nil {
		return nil, fmt.Errorf("%w: outbound http client is not configured", domain.ErrPermanent)
	}
	base, err := normalizeBaseURL(baseURL, DefaultDiscourseBaseURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrPermanent, err)
	}
	user := strings.TrimSpace(username)
	if user == "" {
		return nil, fmt.Errorf("%w: discourse username is required", domain.ErrPermanent)
	}

	nextPath := fmt.Sprintf("/u/%s/bookmarks.json", url.PathEscape(user))
	acc := newAccumulator()

	for page := 0; page < a.maxPages && nextPath != ""; page++ {
		endpoint := nextPath
		if !strings.HasPrefix(strings.ToLower(endpoint), "http://") && !strings.HasPrefix(strings.ToLower(endpoint), "https://") {
			if !strings.HasPrefix(endpoint, "/") {
				endpoint = "/" + endpoint
			}
			endpoint = base + endpoint
		}
		if !strings.Contains(endpoint, ".json") {
			if qIdx := strings.Index(endpoint, "?"); qIdx >= 0 {
				endpoint = endpoint[:qIdx] + ".json" + endpoint[qIdx:]
			} else {
				endpoint += ".json"
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("build discourse request: %w", err)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", forumUserAgent)
		if key := strings.TrimSpace(apiKey); key != "" {
			req.Header.Set("Api-Key", key)
			req.Header.Set("Api-Username", user)
		}

		body, err := a.doRequest(ctx, req, "discourse")
		if err != nil {
			return nil, err
		}

		var env discourseBookmarksEnvelope
		if err := json.Unmarshal(body, &env); err != nil {
			return nil, fmt.Errorf("decode discourse bookmarks response: %w", err)
		}
		moreURL := ""
		if env.UserBookmarkList != nil {
			for _, bm := range env.UserBookmarkList.Bookmarks {
				addDiscourseBookmark(acc, bm, base)
			}
			moreURL = strings.TrimSpace(env.UserBookmarkList.MoreBookmarksURL)
		}
		for _, bm := range env.Bookmarks {
			addDiscourseBookmark(acc, bm, base)
		}

		if onProgress != nil {
			n := int64(len(acc.order))
			onProgress(n, n)
		}
		if moreURL == "" || moreURL == nextPath {
			break
		}
		nextPath = moreURL
	}

	return acc.entries(), nil
}

// ParseDiscourseJSON parses exported Discourse / Linux.DO bookmarks.json or topic_list JSON.
func (a *Adapter) ParseDiscourseJSON(data []byte, baseURL string) ([]domain.ImportEntry, error) {
	base, err := normalizeBaseURL(baseURL, DefaultDiscourseBaseURL)
	if err != nil {
		return nil, err
	}
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	acc := newAccumulator()

	if len(cleaned) > 0 && cleaned[0] == '[' {
		var list []discourseBookmark
		if err := json.Unmarshal(cleaned, &list); err != nil {
			return nil, fmt.Errorf("decode discourse bookmarks array: %w", err)
		}
		for _, bm := range list {
			addDiscourseBookmark(acc, bm, base)
		}
	} else {
		var env discourseBookmarksEnvelope
		if err := json.Unmarshal(cleaned, &env); err != nil {
			return nil, fmt.Errorf("decode discourse json: %w", err)
		}
		if env.UserBookmarkList != nil {
			for _, bm := range env.UserBookmarkList.Bookmarks {
				addDiscourseBookmark(acc, bm, base)
			}
		}
		for _, bm := range env.Bookmarks {
			addDiscourseBookmark(acc, bm, base)
		}
		if env.TopicList != nil {
			for _, tp := range env.TopicList.Topics {
				addDiscourseTopic(acc, tp, base)
			}
		}
	}

	if len(acc.order) == 0 {
		return nil, errors.New("no Discourse bookmarks or topics found in JSON")
	}
	return acc.entries(), nil
}

func addDiscourseBookmark(acc *accumulator, bm discourseBookmark, baseURL string) {
	topicURL := ""
	switch {
	case strings.HasPrefix(strings.ToLower(strings.TrimSpace(bm.BookmarkableURL)), "http://") ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(bm.BookmarkableURL)), "https://"):
		topicURL = strings.TrimSpace(bm.BookmarkableURL)
	case strings.HasPrefix(strings.TrimSpace(bm.BookmarkableURL), "/"):
		topicURL = baseURL + strings.TrimSpace(bm.BookmarkableURL)
	case bm.TopicID > 0:
		slug := strings.TrimSpace(bm.Slug)
		if slug == "" {
			slug = "topic"
		}
		topicURL = fmt.Sprintf("%s/t/%s/%d", baseURL, slug, bm.TopicID)
	}
	if topicURL == "" {
		return
	}

	title := cleanHTMLText(firstNonEmpty(bm.Title, bm.FancyTitle))
	if title == "" && bm.TopicID > 0 {
		title = fmt.Sprintf("Topic #%d", bm.TopicID)
	}
	excerpt := cleanHTMLText(bm.Excerpt)

	meta := map[string]any{
		"site_name": hostFromURL(baseURL),
	}
	if bm.TopicID > 0 {
		meta["topic_id"] = bm.TopicID
	}
	if bm.PostNumber > 0 {
		meta["post_number"] = bm.PostNumber
	}
	if excerpt != "" {
		meta["description"] = excerpt
	}
	if bm.User != nil {
		if author := firstNonEmpty(bm.User.Username, bm.User.Name); author != "" {
			meta["author"] = author
		}
	}

	var groups []string
	if cat := strings.TrimSpace(bm.CategoryName); cat != "" {
		groups = append(groups, cat)
		meta["category"] = cat
	}
	note := strings.TrimSpace(bm.Name)
	if bm.PostNumber > 1 && !strings.Contains(note, fmt.Sprintf("#%d", bm.PostNumber)) {
		floorHint := fmt.Sprintf("定位楼层 #%d (%s/%d)", bm.PostNumber, strings.TrimRight(topicURL, "/"), bm.PostNumber)
		if note == "" {
			note = floorHint
		} else {
			note += "\n" + floorHint
		}
	}

	extID := ""
	key := "url:" + strings.ToLower(topicURL)
	if bm.TopicID > 0 {
		extID = strconv.FormatInt(bm.TopicID, 10)
		key = hostFromURL(baseURL) + ":topic:" + extID
	}
	acc.merge(key, domain.ImportEntry{
		URL:             topicURL,
		Title:           title,
		OriginalTitle:   title,
		ExternalID:      extID,
		Note:            note,
		TagNames:        cleanStrings(bm.Tags),
		GroupNames:      groups,
		Meta:            meta,
		SourceCreatedAt: parseFlexibleTime(bm.CreatedAt),
	})
}

func addDiscourseTopic(acc *accumulator, tp discourseTopic, baseURL string) {
	if tp.ID <= 0 {
		return
	}
	slug := firstNonEmpty(tp.Slug, "topic")
	topicURL := fmt.Sprintf("%s/t/%s/%d", baseURL, slug, tp.ID)
	title := cleanHTMLText(firstNonEmpty(tp.Title, tp.FancyTitle, fmt.Sprintf("Topic #%d", tp.ID)))
	meta := map[string]any{
		"site_name": hostFromURL(baseURL),
		"topic_id":  tp.ID,
	}
	if ex := cleanHTMLText(tp.Excerpt); ex != "" {
		meta["description"] = ex
	}
	extID := strconv.FormatInt(tp.ID, 10)
	acc.merge(hostFromURL(baseURL)+":topic:"+extID, domain.ImportEntry{
		URL:             topicURL,
		Title:           title,
		OriginalTitle:   title,
		ExternalID:      extID,
		TagNames:        cleanStrings(tp.Tags),
		Meta:            meta,
		SourceCreatedAt: parseFlexibleTime(tp.CreatedAt),
	})
}

// ---------- Reddit Saved API, Listing JSON & GDPR CSV ----------

type redditListing struct {
	Kind string `json:"kind"`
	Data struct {
		After    string `json:"after"`
		Children []struct {
			Kind string          `json:"kind"`
			Data redditChildData `json:"data"`
		} `json:"children"`
	} `json:"data"`
}

type redditChildData struct {
	ID         string  `json:"id"`
	LinkID     string  `json:"link_id"`
	Title      string  `json:"title"`
	LinkTitle  string  `json:"link_title"`
	Subreddit  string  `json:"subreddit"`
	Author     string  `json:"author"`
	Permalink  string  `json:"permalink"`
	URL        string  `json:"url"`
	SelfText   string  `json:"selftext"`
	Body       string  `json:"body"`
	Thumbnail  string  `json:"thumbnail"`
	Score      int64   `json:"score"`
	CreatedUTC float64 `json:"created_utc"`
}

// FetchRedditAPI fetches saved Reddit posts/comments via OAuth GET /user/{username}/saved.
func (a *Adapter) FetchRedditAPI(
	ctx context.Context,
	username, accessToken string,
	onProgress func(fetched, total int64),
) ([]domain.ImportEntry, error) {
	if a.httpClient == nil {
		return nil, fmt.Errorf("%w: outbound http client is not configured", domain.ErrPermanent)
	}
	user := strings.TrimSpace(username)
	if user == "" {
		return nil, fmt.Errorf("%w: reddit username is required", domain.ErrPermanent)
	}
	token := strings.TrimSpace(accessToken)
	if token == "" {
		return nil, fmt.Errorf("%w: reddit OAuth access token is required", domain.ErrPermanent)
	}

	acc := newAccumulator()
	after := ""

	for page := 0; page < a.maxPages; page++ {
		params := url.Values{
			"limit":    {"100"},
			"raw_json": {"1"},
		}
		if after != "" {
			params.Set("after", after)
		}
		endpoint := fmt.Sprintf("%s/user/%s/saved?%s", a.redditBaseURL, url.PathEscape(user), params.Encode())
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("build reddit request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", forumUserAgent)

		body, err := a.doRequest(ctx, req, "reddit")
		if err != nil {
			return nil, err
		}

		var listing redditListing
		if err := json.Unmarshal(body, &listing); err != nil {
			return nil, fmt.Errorf("decode reddit saved listing: %w", err)
		}
		for _, ch := range listing.Data.Children {
			addRedditChild(acc, ch.Kind, ch.Data)
		}

		if onProgress != nil {
			n := int64(len(acc.order))
			onProgress(n, n)
		}
		if listing.Data.After == "" {
			break
		}
		after = listing.Data.After
	}

	return acc.entries(), nil
}

// ParseRedditJSON parses a Reddit Listing JSON response or flat array of saved Reddit posts.
func (a *Adapter) ParseRedditJSON(data []byte) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	acc := newAccumulator()

	if len(cleaned) > 0 && cleaned[0] == '[' {
		var items []redditChildData
		if err := json.Unmarshal(cleaned, &items); err != nil {
			return nil, fmt.Errorf("decode reddit array: %w", err)
		}
		for _, d := range items {
			addRedditChild(acc, "t3", d)
		}
	} else {
		var listing redditListing
		if err := json.Unmarshal(cleaned, &listing); err != nil {
			return nil, fmt.Errorf("decode reddit listing json: %w", err)
		}
		for _, ch := range listing.Data.Children {
			addRedditChild(acc, ch.Kind, ch.Data)
		}
	}

	if len(acc.order) == 0 {
		return nil, errors.New("no Reddit saved posts found in JSON")
	}
	return acc.entries(), nil
}

// ParseRedditCSV parses Reddit GDPR saved_posts.csv / saved_comments.csv (id,permalink).
func (a *Adapter) ParseRedditCSV(data []byte) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	r := csv.NewReader(bytes.NewReader(cleaned))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	hdr, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read reddit csv header: %w", err)
	}
	cols := make([]string, len(hdr))
	for i, c := range hdr {
		cols[i] = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(c, "\uFEFF")))
	}
	permIdx := slices.Index(cols, "permalink")
	if permIdx < 0 {
		permIdx = slices.Index(cols, "url")
	}
	idIdx := slices.Index(cols, "id")
	titleIdx := slices.Index(cols, "title")
	subIdx := slices.Index(cols, "subreddit")
	if permIdx < 0 {
		return nil, errors.New("reddit csv missing permalink/url column")
	}

	acc := newAccumulator()
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read reddit csv row: %w", err)
		}
		perm := cellAt(rec, permIdx)
		if perm == "" {
			continue
		}
		addRedditChild(acc, "t3", redditChildData{
			ID:        cellAt(rec, idIdx),
			Title:     cellAt(rec, titleIdx),
			Subreddit: cellAt(rec, subIdx),
			Permalink: perm,
		})
	}
	if len(acc.order) == 0 {
		return nil, errors.New("no Reddit rows found in CSV")
	}
	return acc.entries(), nil
}

func addRedditChild(acc *accumulator, kind string, d redditChildData) {
	postURL := ""
	perm := strings.TrimSpace(d.Permalink)
	switch {
	case strings.HasPrefix(strings.ToLower(perm), "http://") || strings.HasPrefix(strings.ToLower(perm), "https://"):
		postURL = perm
	case strings.HasPrefix(perm, "/"):
		postURL = "https://www.reddit.com" + perm
	default:
		postURL = normalizeHTTPURL(d.URL)
	}
	if postURL == "" {
		return
	}

	postID := strings.ToLower(strings.TrimSpace(d.ID))
	if kind == "t1" && strings.HasPrefix(strings.ToLower(d.LinkID), "t3_") {
		postID = strings.ToLower(strings.TrimPrefix(d.LinkID, "t3_"))
	}

	title := firstNonEmpty(d.Title, d.LinkTitle, "Reddit post "+postID)
	desc := firstNonEmpty(d.SelfText, d.Body)
	sub := strings.TrimPrefix(strings.TrimSpace(d.Subreddit), "r/")

	meta := map[string]any{
		"site_name": "reddit.com",
	}
	if d.Author != "" && d.Author != "[deleted]" {
		meta["author"] = "u/" + strings.TrimSpace(d.Author)
	}
	if sub != "" {
		meta["subreddit"] = sub
	}
	if desc != "" {
		meta["description"] = desc
	}
	if d.Score != 0 {
		meta["score"] = d.Score
	}

	var groups []string
	var folderPath []string
	if sub != "" {
		g := "r/" + sub
		groups = []string{g}
		folderPath = []string{g}
	}

	thumb := ""
	if t := normalizeHTTPURL(d.Thumbnail); t != "" {
		thumb = t
	}

	var createdAt *time.Time
	if d.CreatedUTC > 0 {
		t := time.Unix(int64(d.CreatedUTC), 0).UTC()
		createdAt = &t
	}

	key := "url:" + strings.ToLower(postURL)
	if postID != "" {
		key = "reddit:" + postID
	}
	acc.merge(key, domain.ImportEntry{
		URL:                postURL,
		Title:              title,
		OriginalTitle:      title,
		ExternalID:         postID,
		FolderPath:         folderPath,
		GroupNames:         groups,
		ThumbnailSourceURL: thumb,
		Meta:               meta,
		SourceCreatedAt:    createdAt,
	})
}

// ---------- Generic Forum JSON (Linux.DO / NodeSeek / NGA / Reddit / Extension push) ----------

type genericForumEnvelope struct {
	Forum     string             `json:"forum"`
	Site      string             `json:"site"`
	Items     []genericForumItem `json:"items"`
	Posts     []genericForumItem `json:"posts"`
	Threads   []genericForumItem `json:"threads"`
	Bookmarks []genericForumItem `json:"bookmarks"`
}

type genericForumItem struct {
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Author      string   `json:"author"`
	Board       string   `json:"board"`
	Category    string   `json:"category"`
	Forum       string   `json:"forum"`
	Subreddit   string   `json:"subreddit"`
	Group       string   `json:"group"`
	Groups      []string `json:"groups"`
	Excerpt     string   `json:"excerpt"`
	Description string   `json:"description"`
	Note        string   `json:"note"`
	Tags        []string `json:"tags"`
	Thumbnail   string   `json:"thumbnail"`
	CreatedAt   string   `json:"created_at"`
}

// ParseExport auto-detects and parses Discourse JSON, Reddit Listing JSON / GDPR CSV,
// or MarkHub generic forum JSON (covering Linux.DO, NodeSeek, NGA, Reddit).
func (a *Adapter) ParseExport(forumType, baseURL string, data []byte) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(cleaned) == 0 {
		return nil, errors.New("forum export payload is empty")
	}

	ft := strings.ToLower(strings.TrimSpace(forumType))
	if ft == "reddit" && cleaned[0] != '{' && cleaned[0] != '[' {
		return a.ParseRedditCSV(cleaned)
	}
	if cleaned[0] != '{' && cleaned[0] != '[' {
		// CSV fallback (e.g. Reddit GDPR saved_posts.csv without explicit forumType).
		return a.ParseRedditCSV(cleaned)
	}

	if ft == "discourse" || ft == "linuxdo" {
		if entries, err := a.ParseDiscourseJSON(cleaned, baseURL); err == nil {
			return entries, nil
		}
	}
	if ft == "reddit" {
		if entries, err := a.ParseRedditJSON(cleaned); err == nil {
			return entries, nil
		}
	}

	// Auto-detect JSON envelope shape.
	if cleaned[0] == '{' {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(cleaned, &probe); err == nil {
			if _, ok := probe["user_bookmark_list"]; ok {
				return a.ParseDiscourseJSON(cleaned, baseURL)
			}
			if _, ok := probe["topic_list"]; ok {
				return a.ParseDiscourseJSON(cleaned, baseURL)
			}
			if rawKind, ok := probe["kind"]; ok && strings.Contains(string(rawKind), "Listing") {
				return a.ParseRedditJSON(cleaned)
			}
		}
	}

	return a.parseGenericJSON(cleaned)
}

func (a *Adapter) parseGenericJSON(cleaned []byte) ([]domain.ImportEntry, error) {
	acc := newAccumulator()
	var items []genericForumItem
	defaultGroup := ""

	if cleaned[0] == '[' {
		if err := json.Unmarshal(cleaned, &items); err != nil {
			return nil, fmt.Errorf("decode forum json array: %w", err)
		}
	} else {
		var env genericForumEnvelope
		if err := json.Unmarshal(cleaned, &env); err != nil {
			return nil, fmt.Errorf("decode forum json object: %w", err)
		}
		defaultGroup = firstNonEmpty(env.Forum, env.Site)
		items = append(items, env.Items...)
		items = append(items, env.Posts...)
		items = append(items, env.Threads...)
		items = append(items, env.Bookmarks...)
	}

	for _, it := range items {
		rawURL := normalizeHTTPURL(it.URL)
		if rawURL == "" {
			continue
		}
		title := firstNonEmpty(it.Title, rawURL)
		var groups []string
		for _, g := range []string{it.Board, it.Category, it.Subreddit, it.Group, it.Forum} {
			if strings.TrimSpace(g) != "" {
				groups = mergeUnique(groups, []string{g})
			}
		}
		groups = mergeUnique(groups, it.Groups)
		if len(groups) == 0 && defaultGroup != "" {
			groups = []string{defaultGroup}
		}
		var folderPath []string
		if len(groups) > 0 {
			folderPath = []string{groups[0]}
		}
		meta := map[string]any{
			"site_name": hostFromURL(rawURL),
		}
		if author := strings.TrimSpace(it.Author); author != "" {
			meta["author"] = author
		}
		if desc := cleanHTMLText(firstNonEmpty(it.Description, it.Excerpt)); desc != "" {
			meta["description"] = desc
		}
		if len(groups) > 0 {
			meta["forum_groups"] = append([]string(nil), groups...)
		}

		acc.merge("url:"+strings.ToLower(rawURL), domain.ImportEntry{
			URL:                rawURL,
			Title:              title,
			OriginalTitle:      title,
			Note:               strings.TrimSpace(it.Note),
			FolderPath:         folderPath,
			TagNames:           cleanStrings(it.Tags),
			GroupNames:         groups,
			ThumbnailSourceURL: normalizeHTTPURL(it.Thumbnail),
			Meta:               meta,
			SourceCreatedAt:    parseFlexibleTime(it.CreatedAt),
		})
	}

	if len(acc.order) == 0 {
		return nil, errors.New("no valid forum items found in payload")
	}
	return acc.entries(), nil
}

// ---------- Shared HTTP & Helpers ----------

func (a *Adapter) doRequest(ctx context.Context, req *http.Request, label string) ([]byte, error) {
	resp, err := a.httpClient.DoWithFallback(ctx, domain.ScopeForum, req, true)
	if err != nil {
		return nil, fmt.Errorf("%s request failed: %w", label, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := proxyhttp.ReadBodyLimited(resp.Body, a.maxRespBytes)
	if err != nil {
		return nil, fmt.Errorf("read %s response: %w", label, err)
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%w: %s API unauthorized/forbidden (HTTP %d)", domain.ErrPermanent, label, resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return nil, fmt.Errorf("%s API temporary error (HTTP %d)", label, resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, fmt.Errorf("%w: %s API error (HTTP %d)", domain.ErrPermanent, label, resp.StatusCode)
	}
	return body, nil
}

type accumulator struct {
	order []string
	byKey map[string]*domain.ImportEntry
}

func newAccumulator() *accumulator {
	return &accumulator{byKey: make(map[string]*domain.ImportEntry)}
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
	if existing.Note == "" && incoming.Note != "" {
		existing.Note = incoming.Note
	}
	if existing.ThumbnailSourceURL == "" && incoming.ThumbnailSourceURL != "" {
		existing.ThumbnailSourceURL = incoming.ThumbnailSourceURL
	}
}

func (a *accumulator) entries() []domain.ImportEntry {
	out := make([]domain.ImportEntry, 0, len(a.order))
	for _, k := range a.order {
		out = append(out, *a.byKey[k])
	}
	return out
}

func normalizeBaseURL(raw, fallback string) (string, error) {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	if s == "" {
		s = fallback
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("invalid forum base_url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", errors.New("forum base_url must be a valid http or https URL")
	}
	if u.User != nil {
		return "", errors.New("forum base_url must not embed credentials")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func hostFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func cleanHTMLText(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = htmlTagRegexp.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func normalizeHTTPURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return s
	}
	return ""
}

func parseFlexibleTime(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n > 1_000_000_000_000 {
			t := time.UnixMilli(n).UTC()
			return &t
		}
		t := time.Unix(n, 0).UTC()
		return &t
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func cellAt(rec []string, idx int) string {
	if idx < 0 || idx >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[idx])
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
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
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
