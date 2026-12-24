package ximport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
)

var statusURLRegexp = regexp.MustCompile(`(?i)https?://(?:www\.|mobile\.)?(?:x|twitter)\.com/([^/]+)/status/(\d+)`)

// Parser parses client-extracted X / Twitter JSON exports into platform-agnostic ImportEntry records.
// Compatible with:
//   - twitter-web-exporter JSON exports (bookmarks, likes, tweets, following/users)
//   - Raw GraphQL-nested tweet objects (legacy / core.user_results)
//   - MarkHub unified extension DOM push JSON ({bookmarks/tweets/items, accounts/following, folders})
//
// Cookies are never accepted or processed on the server (D20).
type Parser struct{}

// New constructs an X / Twitter JSON Parser.
func New() *Parser {
	return &Parser{}
}

type rawEnvelope struct {
	SchemaVersion int             `json:"schema_version"`
	Folders       []rawFolder     `json:"folders"`
	Bookmarks     []rawTweet      `json:"bookmarks"`
	Tweets        []rawTweet      `json:"tweets"`
	Items         []rawTweet      `json:"items"`
	Posts         []rawTweet      `json:"posts"`
	Accounts      []rawAccount    `json:"accounts"`
	Users         []rawAccount    `json:"users"`
	Following     []rawAccount    `json:"following"`
	Data          json.RawMessage `json:"data"`
}

type rawFolder struct {
	Name      string     `json:"name"`
	Title     string     `json:"title"`
	Items     []rawTweet `json:"items"`
	Bookmarks []rawTweet `json:"bookmarks"`
	Tweets    []rawTweet `json:"tweets"`
}

type rawMediaItem struct {
	URL           string `json:"url"`
	Original      string `json:"original"`
	Thumbnail     string `json:"thumbnail"`
	MediaURLHTTPS string `json:"media_url_https"`
}

type rawTweet struct {
	ID             string          `json:"id"`
	RestID         string          `json:"rest_id"`
	TweetID        string          `json:"tweet_id"`
	URL            string          `json:"url"`
	FullText       string          `json:"full_text"`
	Text           string          `json:"text"`
	Title          string          `json:"title"`
	ScreenName     string          `json:"screen_name"`
	Username       string          `json:"username"`
	Author         string          `json:"author"`
	Name           string          `json:"name"`
	Avatar         string          `json:"avatar"`
	ProfileImage   string          `json:"profile_image_url_https"`
	Thumbnail      string          `json:"thumbnail"`
	CreatedAt      any             `json:"created_at"`
	BookmarkFolder string          `json:"bookmark_folder"`
	Folder         string          `json:"folder"`
	Folders        []string        `json:"folders"`
	Tags           []string        `json:"tags"`
	Note           string          `json:"note"`
	FavoriteCount  int64           `json:"favorite_count"`
	LikeCount      int64           `json:"like_count"`
	RetweetCount   int64           `json:"retweet_count"`
	BookmarkCount  int64           `json:"bookmark_count"`
	ViewsCount     any             `json:"views_count"`
	Media          []rawMediaItem  `json:"media"`
	Legacy         *rawTweetLegacy `json:"legacy"`
	Core           *rawTweetCore   `json:"core"`
	User           *rawAccount     `json:"user"`
}

type rawTweetLegacy struct {
	IDStr            string `json:"id_str"`
	FullText         string `json:"full_text"`
	CreatedAt        string `json:"created_at"`
	FavoriteCount    int64  `json:"favorite_count"`
	RetweetCount     int64  `json:"retweet_count"`
	BookmarkCount    int64  `json:"bookmark_count"`
	ExtendedEntities *struct {
		Media []rawMediaItem `json:"media"`
	} `json:"extended_entities"`
}

type rawTweetCore struct {
	UserResults *struct {
		Result *struct {
			Legacy *struct {
				ScreenName   string `json:"screen_name"`
				Name         string `json:"name"`
				ProfileImage string `json:"profile_image_url_https"`
			} `json:"legacy"`
		} `json:"result"`
	} `json:"user_results"`
}

type rawAccount struct {
	ID             string   `json:"id"`
	RestID         string   `json:"rest_id"`
	ScreenName     string   `json:"screen_name"`
	Username       string   `json:"username"`
	Handle         string   `json:"handle"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Bio            string   `json:"bio"`
	Avatar         string   `json:"avatar"`
	ProfileImage   string   `json:"profile_image_url_https"`
	URL            string   `json:"url"`
	FollowersCount int64    `json:"followers_count"`
	CreatedAt      any      `json:"created_at"`
	Groups         []string `json:"groups"`
	Tags           []string `json:"tags"`
	Legacy         *struct {
		ScreenName     string `json:"screen_name"`
		Name           string `json:"name"`
		Description    string `json:"description"`
		ProfileImage   string `json:"profile_image_url_https"`
		FollowersCount int64  `json:"followers_count"`
	} `json:"legacy"`
}

// ParseJSON parses twitter-web-exporter JSON or MarkHub extension X push JSON.
func (p *Parser) ParseJSON(data []byte) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(cleaned) == 0 {
		return nil, errors.New("x json payload is empty")
	}

	acc := newAccumulator()
	switch cleaned[0] {
	case '[':
		if err := p.parseArray(cleaned, acc); err != nil {
			return nil, err
		}
	case '{':
		if err := p.parseObject(cleaned, acc); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("x payload must be a JSON object or array")
	}

	if len(acc.order) == 0 {
		return nil, errors.New("no X posts or accounts found in JSON payload")
	}
	return acc.entries(), nil
}

func (p *Parser) parseArray(data []byte, acc *accumulator) error {
	var elems []json.RawMessage
	if err := json.Unmarshal(data, &elems); err != nil {
		return fmt.Errorf("decode x json array: %w", err)
	}
	for _, elem := range elems {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(elem, &probe); err != nil {
			return fmt.Errorf("decode x array element: %w", err)
		}
		if looksLikeAccount(probe) {
			var a rawAccount
			if err := json.Unmarshal(elem, &a); err != nil {
				return fmt.Errorf("decode x account item: %w", err)
			}
			acc.addAccount(a)
			continue
		}
		var tw rawTweet
		if err := json.Unmarshal(elem, &tw); err != nil {
			return fmt.Errorf("decode x tweet item: %w", err)
		}
		acc.addTweet(tw, "")
	}
	return nil
}

func (p *Parser) parseObject(data []byte, acc *accumulator) error {
	var env rawEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("decode x json object: %w", err)
	}
	for _, f := range env.Folders {
		name := firstNonEmpty(f.Name, f.Title)
		for _, tw := range f.Items {
			acc.addTweet(tw, name)
		}
		for _, tw := range f.Bookmarks {
			acc.addTweet(tw, name)
		}
		for _, tw := range f.Tweets {
			acc.addTweet(tw, name)
		}
	}
	for _, tw := range env.Bookmarks {
		acc.addTweet(tw, "")
	}
	for _, tw := range env.Tweets {
		acc.addTweet(tw, "")
	}
	for _, tw := range env.Items {
		acc.addTweet(tw, "")
	}
	for _, tw := range env.Posts {
		acc.addTweet(tw, "")
	}
	for _, a := range env.Accounts {
		acc.addAccount(a)
	}
	for _, a := range env.Users {
		acc.addAccount(a)
	}
	for _, a := range env.Following {
		acc.addAccount(a)
	}
	if d := bytes.TrimSpace(env.Data); len(d) > 0 && d[0] == '[' {
		if err := p.parseArray(d, acc); err != nil {
			return err
		}
	}
	return nil
}

func looksLikeAccount(probe map[string]json.RawMessage) bool {
	if _, hasFullText := probe["full_text"]; hasFullText {
		return false
	}
	if _, hasText := probe["text"]; hasText {
		return false
	}
	if _, hasTweetID := probe["tweet_id"]; hasTweetID {
		return false
	}
	if rawURL, ok := probe["url"]; ok {
		if strings.Contains(strings.ToLower(string(rawURL)), "/status/") {
			return false
		}
	}
	_, hasFollowers := probe["followers_count"]
	_, hasBio := probe["bio"]
	_, hasDesc := probe["description"]
	_, hasHandle := probe["screen_name"]
	_, hasUser := probe["username"]
	return (hasHandle || hasUser) && (hasFollowers || hasBio || hasDesc)
}

type accumulator struct {
	order []string
	byKey map[string]*domain.ImportEntry
}

func newAccumulator() *accumulator {
	return &accumulator{byKey: make(map[string]*domain.ImportEntry)}
}

func (a *accumulator) addTweet(tw rawTweet, parentFolder string) {
	id := strings.TrimSpace(firstNonEmpty(tw.ID, tw.RestID, tw.TweetID))
	fullText := strings.TrimSpace(firstNonEmpty(tw.FullText, tw.Text))
	screenName := cleanHandle(firstNonEmpty(tw.ScreenName, tw.Username, tw.Author))
	displayName := strings.TrimSpace(tw.Name)
	avatar := normalizeURL(firstNonEmpty(tw.Avatar, tw.ProfileImage))
	createdAt := tw.CreatedAt
	likes := max(tw.FavoriteCount, tw.LikeCount)
	retweets := tw.RetweetCount
	bookmarks := tw.BookmarkCount
	media := tw.Media

	if tw.Legacy != nil {
		if id == "" {
			id = strings.TrimSpace(tw.Legacy.IDStr)
		}
		if fullText == "" {
			fullText = strings.TrimSpace(tw.Legacy.FullText)
		}
		if createdAt == nil && tw.Legacy.CreatedAt != "" {
			createdAt = tw.Legacy.CreatedAt
		}
		if likes == 0 {
			likes = tw.Legacy.FavoriteCount
		}
		if retweets == 0 {
			retweets = tw.Legacy.RetweetCount
		}
		if bookmarks == 0 {
			bookmarks = tw.Legacy.BookmarkCount
		}
		if len(media) == 0 && tw.Legacy.ExtendedEntities != nil {
			media = tw.Legacy.ExtendedEntities.Media
		}
	}
	if tw.Core != nil && tw.Core.UserResults != nil && tw.Core.UserResults.Result != nil && tw.Core.UserResults.Result.Legacy != nil {
		ul := tw.Core.UserResults.Result.Legacy
		if screenName == "" {
			screenName = cleanHandle(ul.ScreenName)
		}
		if displayName == "" {
			displayName = strings.TrimSpace(ul.Name)
		}
		if avatar == "" {
			avatar = normalizeURL(ul.ProfileImage)
		}
	}
	if tw.User != nil {
		if screenName == "" {
			screenName = cleanHandle(firstNonEmpty(tw.User.ScreenName, tw.User.Username, tw.User.Handle))
		}
		if displayName == "" {
			displayName = strings.TrimSpace(tw.User.Name)
		}
		if avatar == "" {
			avatar = normalizeURL(firstNonEmpty(tw.User.Avatar, tw.User.ProfileImage))
		}
	}

	// Extract handle & status ID from URL if missing.
	if m := statusURLRegexp.FindStringSubmatch(tw.URL); m != nil {
		if screenName == "" && !strings.EqualFold(m[1], "i") {
			screenName = cleanHandle(m[1])
		}
		if id == "" {
			id = m[2]
		}
	}

	postURL := ""
	switch {
	case id != "" && screenName != "":
		postURL = fmt.Sprintf("https://x.com/%s/status/%s", screenName, id)
	case id != "":
		postURL = fmt.Sprintf("https://x.com/i/status/%s", id)
	default:
		postURL = normalizeURL(tw.URL)
	}
	if postURL == "" {
		return
	}

	title := strings.TrimSpace(tw.Title)
	if title == "" {
		title = buildTweetTitle(screenName, displayName, fullText, id)
	}

	thumb := normalizeURL(tw.Thumbnail)
	if thumb == "" {
		for _, m := range media {
			if u := normalizeURL(firstNonEmpty(m.Thumbnail, m.Original, m.MediaURLHTTPS, m.URL)); u != "" {
				thumb = u
				break
			}
		}
	}
	if thumb == "" {
		thumb = avatar
	}

	var groups []string
	if parentFolder != "" {
		groups = mergeUnique(groups, []string{parentFolder})
	}
	for _, g := range []string{tw.BookmarkFolder, tw.Folder} {
		if strings.TrimSpace(g) != "" {
			groups = mergeUnique(groups, []string{g})
		}
	}
	groups = mergeUnique(groups, tw.Folders)

	var folderPath []string
	if len(groups) > 0 {
		folderPath = []string{groups[0]}
	}

	meta := map[string]any{}
	if id != "" {
		meta["tweet_id"] = id
	}
	if screenName != "" {
		meta["screen_name"] = screenName
		author := "@" + screenName
		if displayName != "" && !strings.EqualFold(displayName, screenName) {
			author = displayName + " (@" + screenName + ")"
		}
		meta["author"] = author
	} else if displayName != "" {
		meta["author"] = displayName
	}
	if fullText != "" {
		meta["description"] = fullText
	}
	if likes > 0 {
		meta["likes"] = likes
	}
	if retweets > 0 {
		meta["retweets"] = retweets
	}
	if bookmarks > 0 {
		meta["bookmarks"] = bookmarks
	}
	if views := parseAnyInt64(tw.ViewsCount); views > 0 {
		meta["views"] = views
	}
	if len(groups) > 0 {
		meta["bookmark_folders"] = append([]string(nil), groups...)
	}

	key := "url:" + strings.ToLower(postURL)
	if id != "" {
		key = "post:" + id
	}

	a.merge(key, domain.ImportEntry{
		URL:                postURL,
		Title:              title,
		OriginalTitle:      title,
		ExternalID:         id,
		Note:               strings.TrimSpace(tw.Note),
		FolderPath:         folderPath,
		TagNames:           cleanStrings(tw.Tags),
		GroupNames:         groups,
		ThumbnailSourceURL: thumb,
		Meta:               meta,
		SourceCreatedAt:    parseXTime(createdAt),
	})
}

func (a *accumulator) addAccount(u rawAccount) {
	handle := cleanHandle(firstNonEmpty(u.ScreenName, u.Username, u.Handle))
	name := strings.TrimSpace(u.Name)
	bio := strings.TrimSpace(firstNonEmpty(u.Description, u.Bio))
	avatar := normalizeURL(firstNonEmpty(u.Avatar, u.ProfileImage))
	followers := u.FollowersCount

	if u.Legacy != nil {
		if handle == "" {
			handle = cleanHandle(u.Legacy.ScreenName)
		}
		if name == "" {
			name = strings.TrimSpace(u.Legacy.Name)
		}
		if bio == "" {
			bio = strings.TrimSpace(u.Legacy.Description)
		}
		if avatar == "" {
			avatar = normalizeURL(u.Legacy.ProfileImage)
		}
		if followers == 0 {
			followers = u.Legacy.FollowersCount
		}
	}

	if handle == "" {
		return
	}

	profileURL := "https://x.com/" + handle
	title := "@" + handle
	if name != "" && !strings.EqualFold(name, handle) {
		title = fmt.Sprintf("%s (@%s)", name, handle)
	}

	meta := map[string]any{
		"screen_name": handle,
		"nickname":    firstNonEmpty(name, handle),
		"author":      "@" + handle,
	}
	if bio != "" {
		meta["bio"] = bio
	}
	if followers > 0 {
		meta["followers_count"] = followers
	}

	extID := strings.TrimSpace(firstNonEmpty(u.ID, u.RestID))
	a.merge("acct:"+strings.ToLower(handle), domain.ImportEntry{
		URL:                profileURL,
		Title:              title,
		OriginalTitle:      title,
		ExternalID:         extID,
		TagNames:           cleanStrings(u.Tags),
		GroupNames:         cleanStrings(u.Groups),
		ThumbnailSourceURL: avatar,
		Meta:               meta,
		SourceCreatedAt:    parseXTime(u.CreatedAt),
	})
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
		if mk == "bookmark_folders" {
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

func buildTweetTitle(screenName, displayName, fullText, id string) string {
	prefix := ""
	if screenName != "" {
		prefix = "@" + screenName
	} else if displayName != "" {
		prefix = displayName
	}
	snippet := strings.Join(strings.Fields(fullText), " ")
	runes := []rune(snippet)
	if len(runes) > 96 {
		snippet = strings.TrimSpace(string(runes[:96])) + "…"
	}
	switch {
	case prefix != "" && snippet != "":
		return prefix + ": " + snippet
	case snippet != "":
		return snippet
	case prefix != "" && id != "":
		return prefix + " status " + id
	case id != "":
		return "X post " + id
	default:
		return "X post"
	}
}

func cleanHandle(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	if idx := strings.IndexAny(s, " /\t\n?"); idx > 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func normalizeURL(raw string) string {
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

func parseAnyInt64(v any) int64 {
	switch typed := v.(type) {
	case float64:
		return int64(typed)
	case int64:
		return typed
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return n
	default:
		return 0
	}
}

func parseXTime(v any) *time.Time {
	switch typed := v.(type) {
	case nil:
		return nil
	case float64:
		return unixToTime(int64(typed))
	case int64:
		return unixToTime(typed)
	case string:
		s := strings.TrimSpace(typed)
		if s == "" {
			return nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return unixToTime(n)
		}
		for _, layout := range []string{
			time.RFC3339Nano,
			time.RFC3339,
			time.RubyDate, // "Mon Jan 02 15:04:05 -0700 2006" (Twitter API / twitter-web-exporter)
			"2006-01-02 15:04:05",
			"2006-01-02",
		} {
			if t, err := time.Parse(layout, s); err == nil {
				u := t.UTC()
				return &u
			}
		}
		return nil
	default:
		return nil
	}
}

func unixToTime(n int64) *time.Time {
	if n <= 0 {
		return nil
	}
	if n > 1_000_000_000_000 {
		t := time.UnixMilli(n).UTC()
		return &t
	}
	t := time.Unix(n, 0).UTC()
	return &t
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
