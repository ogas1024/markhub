package raindrop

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
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

const (
	DefaultBaseURL      = "https://api.raindrop.io/rest/v1"
	defaultPerPage      = 50
	defaultMaxPages     = 2000
	defaultMaxRespBytes = 16 << 20 // 16 MiB per API page
	raindropTrashCollID = -99
	raindropUnsortedID  = -1
	raindropUserAgent   = "MarkHub/0.1 (+https://github.com/ogas1024/markhub)"
)

// Options configures the Raindrop API client and export parser.
type Options struct {
	HTTP             *proxyhttp.Client
	BaseURL          string
	PerPage          int
	MaxPages         int
	MaxResponseBytes int64
}

// Adapter implements Raindrop official REST API fetching and HTML/CSV/JSON export parsing.
type Adapter struct {
	httpClient   *proxyhttp.Client
	baseURL      string
	perPage      int
	maxPages     int
	maxRespBytes int64
}

// New constructs a Raindrop Adapter.
func New(opts Options) *Adapter {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	perPage := opts.PerPage
	if perPage <= 0 || perPage > 50 {
		perPage = defaultPerPage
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
		baseURL:      baseURL,
		perPage:      perPage,
		maxPages:     maxPages,
		maxRespBytes: maxResp,
	}
}

// Highlight represents a Raindrop web highlight attached to a bookmark.
type Highlight struct {
	Text    string `json:"text"`
	Note    string `json:"note,omitempty"`
	Color   string `json:"color,omitempty"`
	Created string `json:"created,omitempty"`
}

type apiCollectionRef struct {
	ID int64 `json:"$id"`
}

type apiCollection struct {
	ID     int64             `json:"_id"`
	Title  string            `json:"title"`
	Parent *apiCollectionRef `json:"parent,omitempty"`
}

type apiCollectionsResponse struct {
	Result bool            `json:"result"`
	Items  []apiCollection `json:"items"`
}

type apiRaindropItem struct {
	ID           int64             `json:"_id"`
	Link         string            `json:"link"`
	Title        string            `json:"title"`
	Excerpt      string            `json:"excerpt"`
	Note         string            `json:"note"`
	Type         string            `json:"type"`
	Cover        string            `json:"cover"`
	Tags         []string          `json:"tags"`
	Created      string            `json:"created"`
	Domain       string            `json:"domain"`
	CollectionID int64             `json:"collectionId"`
	Collection   *apiCollectionRef `json:"collection,omitempty"`
	Highlights   []Highlight       `json:"highlights"`
}

type apiRaindropsResponse struct {
	Result bool              `json:"result"`
	Count  int64             `json:"count"`
	Items  []apiRaindropItem `json:"items"`
}

// FetchAPI fetches bookmarks and nested collection paths from the Raindrop REST API.
// collectionID=0 fetches all non-trash bookmarks across every collection.
func (a *Adapter) FetchAPI(ctx context.Context, token string, collectionID int64, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error) {
	if a.httpClient == nil {
		return nil, fmt.Errorf("%w: outbound http client is not configured", domain.ErrPermanent)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("%w: raindrop api token is required", domain.ErrPermanent)
	}

	collPaths, err := a.fetchCollectionPaths(ctx, token)
	if err != nil {
		return nil, err
	}

	var (
		entries []domain.ImportEntry
		total   int64
	)

	for page := 0; page < a.maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		endpoint := fmt.Sprintf("%s/raindrops/%d?perpage=%d&page=%d", a.baseURL, collectionID, a.perPage, page)
		var resp apiRaindropsResponse
		if err := a.doJSON(ctx, endpoint, token, &resp); err != nil {
			return nil, err
		}
		if resp.Count > total {
			total = resp.Count
		}
		if len(resp.Items) == 0 {
			break
		}

		for _, item := range resp.Items {
			cid := item.CollectionID
			if item.Collection != nil && item.Collection.ID != 0 {
				cid = item.Collection.ID
			}
			// Skip Raindrop Trash when pulling "All" (collectionId == 0).
			if collectionID == 0 && cid == raindropTrashCollID {
				continue
			}
			link := strings.TrimSpace(item.Link)
			if link == "" {
				continue
			}

			var folderPath []string
			if cid != 0 && cid != raindropUnsortedID && cid != raindropTrashCollID {
				if p, ok := collPaths[cid]; ok {
					folderPath = append([]string(nil), p...)
				}
			}

			entries = append(entries, buildRaindropEntry(raindropRecord{
				ID:         strconv.FormatInt(item.ID, 10),
				URL:        link,
				Title:      item.Title,
				Excerpt:    item.Excerpt,
				Note:       item.Note,
				Type:       item.Type,
				Cover:      item.Cover,
				Domain:     item.Domain,
				Tags:       item.Tags,
				FolderPath: folderPath,
				Created:    item.Created,
				Highlights: item.Highlights,
			}))
		}

		if onProgress != nil {
			onProgress(int64(len(entries)), total)
		}
		if len(resp.Items) < a.perPage {
			break
		}
	}

	return entries, nil
}

func (a *Adapter) fetchCollectionPaths(ctx context.Context, token string) (map[int64][]string, error) {
	var roots apiCollectionsResponse
	if err := a.doJSON(ctx, a.baseURL+"/collections", token, &roots); err != nil {
		return nil, fmt.Errorf("fetch raindrop root collections: %w", err)
	}
	var children apiCollectionsResponse
	if err := a.doJSON(ctx, a.baseURL+"/collections/childrens", token, &children); err != nil {
		return nil, fmt.Errorf("fetch raindrop child collections: %w", err)
	}

	byID := make(map[int64]apiCollection, len(roots.Items)+len(children.Items))
	for _, c := range roots.Items {
		byID[c.ID] = c
	}
	for _, c := range children.Items {
		byID[c.ID] = c
	}

	paths := make(map[int64][]string, len(byID))
	var resolve func(id int64, seen map[int64]struct{}) []string
	resolve = func(id int64, seen map[int64]struct{}) []string {
		if p, ok := paths[id]; ok {
			return p
		}
		c, ok := byID[id]
		if !ok {
			return nil
		}
		if _, loop := seen[id]; loop {
			return nil
		}
		seen[id] = struct{}{}
		title := strings.TrimSpace(c.Title)
		var parentPath []string
		if c.Parent != nil && c.Parent.ID != 0 && c.Parent.ID != id {
			parentPath = resolve(c.Parent.ID, seen)
		}
		var full []string
		if len(parentPath) > 0 {
			full = append(full, parentPath...)
		}
		if title != "" {
			full = append(full, title)
		}
		paths[id] = full
		return full
	}

	for id := range byID {
		resolve(id, make(map[int64]struct{}))
	}
	return paths, nil
}

func (a *Adapter) doJSON(ctx context.Context, endpoint, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build raindrop request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", raindropUserAgent)

	resp, err := a.httpClient.DoWithFallback(ctx, domain.ScopeRaindrop, req, true)
	if err != nil {
		return fmt.Errorf("raindrop request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := proxyhttp.ReadBodyLimited(resp.Body, a.maxRespBytes)
	if err != nil {
		return fmt.Errorf("read raindrop response: %w", err)
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: raindrop API rejected credentials (HTTP %d)", domain.ErrPermanent, resp.StatusCode)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: raindrop resource not found (HTTP 404)", domain.ErrPermanent)
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("raindrop API temporary error (HTTP %d)", resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("%w: raindrop API error (HTTP %d)", domain.ErrPermanent, resp.StatusCode)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode raindrop API json: %w", err)
	}
	return nil
}

// ParseExport parses Raindrop HTML (Netscape bookmarks), CSV, or JSON export files.
// If format is empty, the format is auto-detected from content.
func (a *Adapter) ParseExport(format string, data []byte) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}) // strip UTF-8 BOM
	trimmed := bytes.TrimSpace(cleaned)
	if len(trimmed) == 0 {
		return nil, errors.New("export file is empty")
	}

	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		fmtNorm = detectExportFormat(trimmed)
	}

	switch fmtNorm {
	case "html", "htm":
		return parseRaindropHTML(trimmed)
	case "csv":
		return parseRaindropCSV(trimmed)
	case "json":
		return parseRaindropJSON(trimmed)
	default:
		return nil, fmt.Errorf("unsupported raindrop export format %q (expected html, csv, or json)", format)
	}
}

func detectExportFormat(trimmed []byte) string {
	switch trimmed[0] {
	case '{', '[':
		return "json"
	case '<':
		return "html"
	}
	upperHead := strings.ToUpper(string(trimmed[:min(len(trimmed), 256)]))
	if strings.Contains(upperHead, "NETSCAPE-BOOKMARK-FILE") || strings.Contains(upperHead, "<DL") {
		return "html"
	}
	return "csv"
}

// ---------- HTML (Netscape Bookmark File) Parser ----------

func parseRaindropHTML(data []byte) ([]domain.ImportEntry, error) {
	src := string(data)
	var (
		entries       []domain.ImportEntry
		folderStack   []string
		dlDepth       int
		dlHasFolder   []bool
		pendingFolder string
		lastIdx       = -1
	)

	i := 0
	n := len(src)
	for i < n {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			break
		}
		i += lt
		gt := findTagEnd(src, i)
		if gt < 0 {
			break
		}
		rawTag := strings.TrimSpace(src[i+1 : gt])
		i = gt + 1
		if rawTag == "" || strings.HasPrefix(rawTag, "!") || strings.HasPrefix(rawTag, "?") {
			continue
		}

		isClose := strings.HasPrefix(rawTag, "/")
		if isClose {
			tagName := strings.ToLower(strings.TrimSpace(rawTag[1:]))
			if tagName == "dl" && dlDepth > 0 {
				dlDepth--
				if len(dlHasFolder) > 0 {
					pushed := dlHasFolder[len(dlHasFolder)-1]
					dlHasFolder = dlHasFolder[:len(dlHasFolder)-1]
					if pushed && len(folderStack) > 0 {
						folderStack = folderStack[:len(folderStack)-1]
					}
				}
			}
			continue
		}

		tagName, attrStr := splitTagNameAndAttrs(rawTag)
		switch tagName {
		case "dl":
			dlDepth++
			if pendingFolder != "" {
				folderStack = append(folderStack, pendingFolder)
				dlHasFolder = append(dlHasFolder, true)
				pendingFolder = ""
			} else {
				dlHasFolder = append(dlHasFolder, false)
			}

		case "h3":
			inner, nextPos := readUntilClosingTag(src, i, "h3")
			i = nextPos
			pendingFolder = strings.TrimSpace(html.UnescapeString(stripHTMLTags(inner)))
			lastIdx = -1

		case "a":
			attrs := parseHTMLAttributes(attrStr)
			inner, nextPos := readUntilClosingTag(src, i, "a")
			i = nextPos
			href := strings.TrimSpace(html.UnescapeString(attrs["href"]))
			if href == "" {
				lastIdx = -1
				continue
			}
			title := strings.TrimSpace(html.UnescapeString(stripHTMLTags(inner)))
			tags := splitCommaValues(html.UnescapeString(attrs["tags"]))
			addDate := strings.TrimSpace(attrs["add_date"])
			cover := strings.TrimSpace(html.UnescapeString(attrs["cover"]))
			folderPath := cleanRaindropFolderPath(folderStack)

			entries = append(entries, buildRaindropEntry(raindropRecord{
				URL:        href,
				Title:      title,
				Cover:      cover,
				Tags:       tags,
				FolderPath: folderPath,
				Created:    addDate,
			}))
			lastIdx = len(entries) - 1

		case "dd":
			// <DD> in Netscape bookmark format is usually unclosed and ends at the next block tag (<DT>, <DL>, </DL>, <DD>).
			text, nextPos := readDDText(src, i)
			i = nextPos
			if lastIdx >= 0 && text != "" {
				if entries[lastIdx].Note == "" {
					entries[lastIdx].Note = text
				} else {
					entries[lastIdx].Note = entries[lastIdx].Note + "\n" + text
				}
			}
		}
	}

	if len(entries) == 0 && !strings.Contains(strings.ToUpper(src), "<DL") {
		return nil, errors.New("no bookmarks found in HTML export")
	}
	return entries, nil
}

func findTagEnd(s string, start int) int {
	var quote byte
	for i := start + 1; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '>' {
			return i
		}
	}
	return -1
}

func splitTagNameAndAttrs(rawTag string) (string, string) {
	rawTag = strings.TrimRight(rawTag, "/")
	for i := 0; i < len(rawTag); i++ {
		c := rawTag[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			return strings.ToLower(rawTag[:i]), strings.TrimSpace(rawTag[i+1:])
		}
	}
	return strings.ToLower(rawTag), ""
}

func parseHTMLAttributes(s string) map[string]string {
	attrs := make(map[string]string)
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
			i++
		}
		if i >= n {
			break
		}
		kStart := i
		for i < n && s[i] != '=' && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' {
			i++
		}
		key := strings.ToLower(s[kStart:i])
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n || s[i] != '=' {
			if key != "" {
				attrs[key] = ""
			}
			continue
		}
		i++ // skip '='
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		var val string
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			i++
			vStart := i
			for i < n && s[i] != q {
				i++
			}
			val = s[vStart:i]
			if i < n {
				i++
			}
		} else {
			vStart := i
			for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' {
				i++
			}
			val = s[vStart:i]
		}
		if key != "" {
			attrs[key] = val
		}
	}
	return attrs
}

func readUntilClosingTag(src string, start int, tagName string) (string, int) {
	lower := strings.ToLower(src[start:])
	needle := "</" + tagName
	idx := strings.Index(lower, needle)
	if idx < 0 {
		return src[start:], len(src)
	}
	endGt := strings.IndexByte(src[start+idx:], '>')
	if endGt < 0 {
		return src[start : start+idx], len(src)
	}
	return src[start : start+idx], start + idx + endGt + 1
}

func readDDText(src string, start int) (string, int) {
	n := len(src)
	i := start
	for i < n {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			i = n
			break
		}
		tagPos := i + lt
		gt := findTagEnd(src, tagPos)
		if gt < 0 {
			i = n
			break
		}
		raw := strings.TrimSpace(src[tagPos+1 : gt])
		name, _ := splitTagNameAndAttrs(strings.TrimPrefix(raw, "/"))
		switch name {
		case "dt", "dl", "dd", "h3", "p":
			return strings.TrimSpace(html.UnescapeString(stripHTMLTags(src[start:tagPos]))), tagPos
		}
		i = gt + 1
	}
	return strings.TrimSpace(html.UnescapeString(stripHTMLTags(src[start:i]))), i
}

func stripHTMLTags(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inTag := false
	for i := 0; i < len(s); i++ {
		if s[i] == '<' {
			inTag = true
			continue
		}
		if s[i] == '>' {
			inTag = false
			continue
		}
		if !inTag {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// ---------- CSV Parser ----------

func parseRaindropCSV(data []byte) ([]domain.ImportEntry, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read csv header: %w", err)
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		key := strings.ToLower(strings.TrimSpace(h))
		if key != "" {
			colIdx[key] = i
		}
	}
	urlCol := firstExistingCol(colIdx, "url", "link", "href")
	if urlCol < 0 {
		return nil, errors.New("raindrop csv missing required 'url' or 'link' column")
	}

	field := func(row []string, names ...string) string {
		for _, name := range names {
			if idx, ok := colIdx[name]; ok && idx < len(row) {
				if v := strings.TrimSpace(row[idx]); v != "" {
					return v
				}
			}
		}
		return ""
	}

	var entries []domain.ImportEntry
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read csv row: %w", err)
		}
		link := field(row, "url", "link", "href")
		if link == "" {
			continue
		}
		folderRaw := field(row, "folder", "collection", "collections")
		folderPath := splitRaindropFolderString(folderRaw)
		tags := splitCommaValues(field(row, "tags", "tag"))
		highlights := parseCSVHighlights(field(row, "highlights"))

		entries = append(entries, buildRaindropEntry(raindropRecord{
			ID:         field(row, "id", "_id"),
			URL:        link,
			Title:      field(row, "title", "name"),
			Excerpt:    field(row, "excerpt", "description"),
			Note:       field(row, "note", "notes"),
			Cover:      field(row, "cover", "thumbnail"),
			Tags:       tags,
			FolderPath: folderPath,
			Created:    field(row, "created", "date", "add_date"),
			Highlights: highlights,
		}))
	}
	return entries, nil
}

func firstExistingCol(colIdx map[string]int, names ...string) int {
	for _, n := range names {
		if idx, ok := colIdx[n]; ok {
			return idx
		}
	}
	return -1
}

func parseCSVHighlights(raw string) []Highlight {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		var structured []Highlight
		if err := json.Unmarshal([]byte(raw), &structured); err == nil && len(structured) > 0 {
			return structured
		}
		var plain []string
		if err := json.Unmarshal([]byte(raw), &plain); err == nil && len(plain) > 0 {
			out := make([]Highlight, 0, len(plain))
			for _, s := range plain {
				if s = strings.TrimSpace(s); s != "" {
					out = append(out, Highlight{Text: s})
				}
			}
			return out
		}
	}
	lines := strings.Split(raw, "\n")
	out := make([]Highlight, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, Highlight{Text: line})
		}
	}
	return out
}

// ---------- JSON Export Parser ----------

type jsonExportEnvelope struct {
	Items       []json.RawMessage `json:"items"`
	Raindrops   []json.RawMessage `json:"raindrops"`
	Bookmarks   []json.RawMessage `json:"bookmarks"`
	Collections []apiCollection   `json:"collections"`
}

type jsonExportItem struct {
	ID           any               `json:"_id"`
	AltID        any               `json:"id"`
	Link         string            `json:"link"`
	URL          string            `json:"url"`
	Title        string            `json:"title"`
	Excerpt      string            `json:"excerpt"`
	Description  string            `json:"description"`
	Note         string            `json:"note"`
	Type         string            `json:"type"`
	Cover        string            `json:"cover"`
	Thumbnail    string            `json:"thumbnail"`
	Domain       string            `json:"domain"`
	Folder       string            `json:"folder"`
	FolderPath   []string          `json:"folder_path"`
	CollectionID int64             `json:"collectionId"`
	Collection   *apiCollectionRef `json:"collection"`
	Tags         json.RawMessage   `json:"tags"`
	Created      any               `json:"created"`
	Highlights   json.RawMessage   `json:"highlights"`
}

func parseRaindropJSON(data []byte) ([]domain.ImportEntry, error) {
	var (
		rawItems  []json.RawMessage
		collPaths map[int64][]string
	)

	if data[0] == '[' {
		if err := json.Unmarshal(data, &rawItems); err != nil {
			return nil, fmt.Errorf("decode raindrop json array: %w", err)
		}
	} else {
		var env jsonExportEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			return nil, fmt.Errorf("decode raindrop json object: %w", err)
		}
		switch {
		case len(env.Items) > 0:
			rawItems = env.Items
		case len(env.Raindrops) > 0:
			rawItems = env.Raindrops
		case len(env.Bookmarks) > 0:
			rawItems = env.Bookmarks
		}
		if len(env.Collections) > 0 {
			collPaths = buildCollectionPathsFromSlice(env.Collections)
		}
	}

	entries := make([]domain.ImportEntry, 0, len(rawItems))
	for _, raw := range rawItems {
		var it jsonExportItem
		if err := json.Unmarshal(raw, &it); err != nil {
			return nil, fmt.Errorf("decode raindrop json item: %w", err)
		}
		link := strings.TrimSpace(it.Link)
		if link == "" {
			link = strings.TrimSpace(it.URL)
		}
		if link == "" {
			continue
		}
		excerpt := strings.TrimSpace(it.Excerpt)
		if excerpt == "" {
			excerpt = strings.TrimSpace(it.Description)
		}
		cover := strings.TrimSpace(it.Cover)
		if cover == "" {
			cover = strings.TrimSpace(it.Thumbnail)
		}

		var folderPath []string
		switch {
		case len(it.FolderPath) > 0:
			folderPath = cleanRaindropFolderPath(it.FolderPath)
		case strings.TrimSpace(it.Folder) != "":
			folderPath = splitRaindropFolderString(it.Folder)
		case collPaths != nil:
			cid := it.CollectionID
			if it.Collection != nil && it.Collection.ID != 0 {
				cid = it.Collection.ID
			}
			if p, ok := collPaths[cid]; ok {
				folderPath = append([]string(nil), p...)
			}
		}

		entries = append(entries, buildRaindropEntry(raindropRecord{
			ID:         anyToString(firstNonNil(it.ID, it.AltID)),
			URL:        link,
			Title:      it.Title,
			Excerpt:    excerpt,
			Note:       it.Note,
			Type:       it.Type,
			Cover:      cover,
			Domain:     it.Domain,
			Tags:       parseFlexibleTags(it.Tags),
			FolderPath: folderPath,
			Created:    anyToString(it.Created),
			Highlights: parseFlexibleHighlights(it.Highlights),
		}))
	}
	return entries, nil
}

func buildCollectionPathsFromSlice(colls []apiCollection) map[int64][]string {
	byID := make(map[int64]apiCollection, len(colls))
	for _, c := range colls {
		byID[c.ID] = c
	}
	paths := make(map[int64][]string, len(byID))
	var resolve func(id int64, seen map[int64]struct{}) []string
	resolve = func(id int64, seen map[int64]struct{}) []string {
		if p, ok := paths[id]; ok {
			return p
		}
		c, ok := byID[id]
		if !ok {
			return nil
		}
		if _, loop := seen[id]; loop {
			return nil
		}
		seen[id] = struct{}{}
		var full []string
		if c.Parent != nil && c.Parent.ID != 0 && c.Parent.ID != id {
			full = append(full, resolve(c.Parent.ID, seen)...)
		}
		if t := strings.TrimSpace(c.Title); t != "" {
			full = append(full, t)
		}
		paths[id] = full
		return full
	}
	for id := range byID {
		resolve(id, make(map[int64]struct{}))
	}
	return paths
}

// ---------- Shared Record Mapping & Highlights Formatting ----------

type raindropRecord struct {
	ID         string
	URL        string
	Title      string
	Excerpt    string
	Note       string
	Type       string
	Cover      string
	Domain     string
	Tags       []string
	FolderPath []string
	Created    string
	Highlights []Highlight
}

func buildRaindropEntry(rec raindropRecord) domain.ImportEntry {
	folderPath := cleanRaindropFolderPath(rec.FolderPath)
	var groupNames []string
	if len(folderPath) > 0 {
		groupNames = []string{strings.Join(folderPath, "/")}
	}
	meta := map[string]any{}
	if rec.ID != "" && rec.ID != "0" {
		meta["raindrop_id"] = rec.ID
	}
	if exc := strings.TrimSpace(rec.Excerpt); exc != "" {
		meta["description"] = exc
	}
	if dom := strings.TrimSpace(rec.Domain); dom != "" {
		meta["site_name"] = dom
	}
	if typ := strings.TrimSpace(rec.Type); typ != "" {
		meta["raindrop_type"] = typ
	}
	if len(folderPath) > 0 {
		meta["raindrop_collection"] = strings.Join(folderPath, " / ")
	}
	if len(meta) == 0 {
		meta = nil
	}

	cover := strings.TrimSpace(rec.Cover)
	if cover != "" && !strings.HasPrefix(strings.ToLower(cover), "http://") && !strings.HasPrefix(strings.ToLower(cover), "https://") {
		cover = ""
	}

	return domain.ImportEntry{
		URL:                strings.TrimSpace(rec.URL),
		Title:              strings.TrimSpace(rec.Title),
		OriginalTitle:      strings.TrimSpace(rec.Title),
		Note:               FormatNoteWithHighlights(rec.Note, rec.Highlights),
		FolderPath:         folderPath,
		TagNames:           cleanStrings(rec.Tags),
		GroupNames:         groupNames,
		ThumbnailSourceURL: cover,
		Meta:               meta,
		SourceCreatedAt:    parseFlexibleTime(rec.Created),
	}
}

// FormatNoteWithHighlights merges a Raindrop bookmark note and its Highlights into clean Markdown.
func FormatNoteWithHighlights(note string, highlights []Highlight) string {
	base := strings.TrimSpace(note)
	blocks := make([]string, 0, len(highlights))
	for _, hl := range highlights {
		text := strings.TrimSpace(hl.Text)
		hlNote := strings.TrimSpace(hl.Note)
		if text == "" && hlNote == "" {
			continue
		}
		var b strings.Builder
		if text != "" {
			lines := strings.Split(text, "\n")
			for idx, line := range lines {
				if idx > 0 {
					b.WriteByte('\n')
				}
				b.WriteString("> ")
				b.WriteString(strings.TrimSpace(line))
			}
		}
		if hlNote != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("- Note: ")
			b.WriteString(hlNote)
		}
		blocks = append(blocks, b.String())
	}
	if len(blocks) == 0 {
		return base
	}
	hlSection := "### Highlights\n" + strings.Join(blocks, "\n\n")
	if base == "" {
		return hlSection
	}
	return base + "\n\n" + hlSection
}

func cleanRaindropFolderPath(segments []string) []string {
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		s := strings.TrimSpace(seg)
		if s == "" {
			continue
		}
		if len(out) == 0 && strings.EqualFold(s, "unsorted") {
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func splitRaindropFolderString(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var parts []string
	if strings.Contains(raw, " / ") {
		parts = strings.Split(raw, " / ")
	} else {
		parts = strings.Split(raw, "/")
	}
	return cleanRaindropFolderPath(parts)
}

func splitCommaValues(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return cleanStrings(strings.Split(raw, ","))
}

func cleanStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseFlexibleTags(raw json.RawMessage) []string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		return cleanStrings(arr)
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return splitCommaValues(str)
	}
	return nil
}

func parseFlexibleHighlights(raw json.RawMessage) []Highlight {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var structured []Highlight
	if err := json.Unmarshal(trimmed, &structured); err == nil {
		return structured
	}
	var plain []string
	if err := json.Unmarshal(trimmed, &plain); err == nil {
		out := make([]Highlight, 0, len(plain))
		for _, s := range plain {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, Highlight{Text: s})
			}
		}
		return out
	}
	return nil
}

func parseFlexibleTime(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n > 1_000_000_000_000 { // milliseconds
			t := time.UnixMilli(n).UTC()
			return &t
		}
		t := time.Unix(n, 0).UTC()
		return &t
	}
	return nil
}

func firstNonNil(a, b any) any {
	if a != nil {
		return a
	}
	return b
}

func anyToString(v any) string {
	switch typed := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return fmt.Sprint(typed)
	}
}
