package bilibili

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
)

// Parser parses unified Bilibili JSON exports into platform-agnostic ImportEntry records.
// Compatible with:
//   - MarkHub unified format (local browser export script & M2 Zen extension push): {folders, followings, items}
//   - BiliShelf JSON exports (flat arrays, {folders, medias/videos}, {data: {folders, videos}})
//   - Raw Bilibili Web API payloads ({code: 0, data: {info, medias}} and {code: 0, data: {list}})
//
// Cookies are never accepted or processed by this parser.
type Parser struct{}

// New constructs a Bilibili unified JSON Parser.
func New() *Parser {
	return &Parser{}
}

type rawEnvelope struct {
	SchemaVersion int             `json:"schema_version"`
	Folders       []rawFolder     `json:"folders"`
	Collections   []rawFolder     `json:"collections"`
	Favorites     []rawFolder     `json:"favorites"`
	Items         []rawMedia      `json:"items"`
	Videos        []rawMedia      `json:"videos"`
	Medias        []rawMedia      `json:"medias"`
	Resources     []rawMedia      `json:"resources"`
	Followings    []rawFollowing  `json:"followings"`
	Accounts      []rawFollowing  `json:"accounts"`
	Uppers        []rawFollowing  `json:"uppers"`
	Subscriptions []rawFollowing  `json:"subscriptions"`
	Data          json.RawMessage `json:"data"`
}

type rawBiliData struct {
	Info       *rawFolderInfo  `json:"info"`
	Folders    []rawFolder     `json:"folders"`
	Medias     []rawMedia      `json:"medias"`
	Videos     []rawMedia      `json:"videos"`
	Items      []rawMedia      `json:"items"`
	List       json.RawMessage `json:"list"`
	Followings []rawFollowing  `json:"followings"`
}

type rawFolderInfo struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type rawFolder struct {
	ID        int64      `json:"id"`
	FID       int64      `json:"fid"`
	Title     string     `json:"title"`
	Name      string     `json:"name"`
	Items     []rawMedia `json:"items"`
	Medias    []rawMedia `json:"medias"`
	Videos    []rawMedia `json:"videos"`
	Resources []rawMedia `json:"resources"`
	List      []rawMedia `json:"list"`
}

type rawUpper struct {
	Mid  int64  `json:"mid"`
	Name string `json:"name"`
	Face string `json:"face"`
}

type rawMedia struct {
	ID          int64     `json:"id"`
	AID         int64     `json:"aid"`
	BVID        string    `json:"bvid"`
	BVIDAlt     string    `json:"bv_id"`
	Title       string    `json:"title"`
	Intro       string    `json:"intro"`
	Description string    `json:"description"`
	Desc        string    `json:"desc"`
	Cover       string    `json:"cover"`
	Pic         string    `json:"pic"`
	Duration    int64     `json:"duration"`
	Attr        int64     `json:"attr"`
	IsInvalid   bool      `json:"is_invalid"`
	Link        string    `json:"link"`
	URL         string    `json:"url"`
	Upper       *rawUpper `json:"upper"`
	Uploader    string    `json:"uploader"`
	Author      string    `json:"author"`
	UpperMid    int64     `json:"upper_mid"`
	PubTime     any       `json:"pubtime"`
	PubDate     any       `json:"pubdate"`
	CTime       any       `json:"ctime"`
	FavTime     any       `json:"fav_time"`
	FolderTitle string    `json:"folder_title"`
	FolderName  string    `json:"folderName"`
	Folder      string    `json:"folder"`
	Folders     []string  `json:"folders"`
	FolderID    int64     `json:"folder_id"`
	FolderIDs   []int64   `json:"folder_ids"`
	Tags        []string  `json:"tags"`
	Note        string    `json:"note"`
}

type rawFollowing struct {
	Mid        int64    `json:"mid"`
	ID         int64    `json:"id"`
	UName      string   `json:"uname"`
	Name       string   `json:"name"`
	Nickname   string   `json:"nickname"`
	Sign       string   `json:"sign"`
	Bio        string   `json:"bio"`
	Face       string   `json:"face"`
	Avatar     string   `json:"avatar"`
	MTime      any      `json:"mtime"`
	FollowTime any      `json:"follow_time"`
	URL        string   `json:"url"`
	Tags       []string `json:"tags"`
	Groups     []string `json:"groups"`
	GroupNames []string `json:"group_names"`
	Official   *struct {
		Title string `json:"title"`
	} `json:"official_verify"`
}

// ParseJSON parses Bilibili JSON (MarkHub unified, BiliShelf export, or raw Web API dump)
// and merges duplicate videos/accounts within the payload while preserving all folder/group names.
func (p *Parser) ParseJSON(data []byte) ([]domain.ImportEntry, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(cleaned) == 0 {
		return nil, errors.New("bilibili json payload is empty")
	}

	acc := newAccumulator()

	switch cleaned[0] {
	case '[':
		if err := p.parseTopLevelArray(cleaned, acc); err != nil {
			return nil, err
		}
	case '{':
		if err := p.parseTopLevelObject(cleaned, acc); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("bilibili payload must be a JSON object or array")
	}

	return acc.entries(), nil
}

func (p *Parser) parseTopLevelArray(data []byte, acc *accumulator) error {
	var rawElems []json.RawMessage
	if err := json.Unmarshal(data, &rawElems); err != nil {
		return fmt.Errorf("decode bilibili json array: %w", err)
	}
	for _, elem := range rawElems {
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(elem, &probe); err != nil {
			return fmt.Errorf("decode bilibili array element: %w", err)
		}
		// Distinguish followed UP accounts vs videos.
		_, hasBVID := probe["bvid"]
		_, hasBVAlt := probe["bv_id"]
		_, hasAID := probe["aid"]
		_, hasUName := probe["uname"]
		_, hasMid := probe["mid"]
		if !hasBVID && !hasBVAlt && !hasAID && (hasUName || hasMid) {
			var f rawFollowing
			if err := json.Unmarshal(elem, &f); err != nil {
				return fmt.Errorf("decode bilibili following item: %w", err)
			}
			acc.addFollowing(f)
			continue
		}
		var m rawMedia
		if err := json.Unmarshal(elem, &m); err != nil {
			return fmt.Errorf("decode bilibili media item: %w", err)
		}
		acc.addMedia(m, "")
	}
	return nil
}

func (p *Parser) parseTopLevelObject(data []byte, acc *accumulator) error {
	var env rawEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("decode bilibili json object: %w", err)
	}

	allFolders := make([]rawFolder, 0, len(env.Folders)+len(env.Collections)+len(env.Favorites))
	allFolders = append(allFolders, env.Folders...)
	allFolders = append(allFolders, env.Collections...)
	allFolders = append(allFolders, env.Favorites...)

	for _, f := range allFolders {
		acc.registerFolder(f)
	}
	for _, f := range allFolders {
		acc.addFolderContents(f)
	}
	for _, m := range env.Items {
		acc.addMedia(m, "")
	}
	for _, m := range env.Videos {
		acc.addMedia(m, "")
	}
	for _, m := range env.Medias {
		acc.addMedia(m, "")
	}
	for _, m := range env.Resources {
		acc.addMedia(m, "")
	}
	for _, f := range env.Followings {
		acc.addFollowing(f)
	}
	for _, f := range env.Accounts {
		acc.addFollowing(f)
	}
	for _, f := range env.Uppers {
		acc.addFollowing(f)
	}
	for _, f := range env.Subscriptions {
		acc.addFollowing(f)
	}

	// Support wrapped { "data": ... } from raw Bilibili Web API or BiliShelf backups.
	if trimmedData := bytes.TrimSpace(env.Data); len(trimmedData) > 0 && !bytes.Equal(trimmedData, []byte("null")) {
		switch trimmedData[0] {
		case '[':
			if err := p.parseTopLevelArray(trimmedData, acc); err != nil {
				return err
			}
		case '{':
			var bd rawBiliData
			if err := json.Unmarshal(trimmedData, &bd); err != nil {
				return fmt.Errorf("decode bilibili data envelope: %w", err)
			}
			folderTitle := ""
			if bd.Info != nil {
				folderTitle = strings.TrimSpace(bd.Info.Title)
				if bd.Info.ID != 0 && folderTitle != "" {
					acc.folderByID[bd.Info.ID] = folderTitle
				}
			}
			for _, f := range bd.Folders {
				acc.registerFolder(f)
			}
			for _, f := range bd.Folders {
				acc.addFolderContents(f)
			}
			for _, m := range bd.Medias {
				acc.addMedia(m, folderTitle)
			}
			for _, m := range bd.Videos {
				acc.addMedia(m, folderTitle)
			}
			for _, m := range bd.Items {
				acc.addMedia(m, folderTitle)
			}
			for _, f := range bd.Followings {
				acc.addFollowing(f)
			}
			if listBytes := bytes.TrimSpace(bd.List); len(listBytes) > 0 && listBytes[0] == '[' {
				if err := p.parseTopLevelArray(listBytes, acc); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// accumulator deduplicates repeated Bilibili videos/accounts across folders within a single JSON payload,
// merging all favorite folder names so every folder can become a Draft Tag on first import.
type accumulator struct {
	folderByID map[int64]string
	order      []string
	byKey      map[string]*domain.ImportEntry
}

func newAccumulator() *accumulator {
	return &accumulator{
		folderByID: make(map[int64]string),
		byKey:      make(map[string]*domain.ImportEntry),
	}
}

func (a *accumulator) registerFolder(f rawFolder) {
	title := firstNonEmpty(f.Title, f.Name)
	if title == "" {
		return
	}
	if f.ID != 0 {
		a.folderByID[f.ID] = title
	}
	if f.FID != 0 {
		a.folderByID[f.FID] = title
	}
}

func (a *accumulator) addFolderContents(f rawFolder) {
	title := firstNonEmpty(f.Title, f.Name)
	for _, m := range f.Items {
		a.addMedia(m, title)
	}
	for _, m := range f.Medias {
		a.addMedia(m, title)
	}
	for _, m := range f.Videos {
		a.addMedia(m, title)
	}
	for _, m := range f.Resources {
		a.addMedia(m, title)
	}
	for _, m := range f.List {
		a.addMedia(m, title)
	}
}

func (a *accumulator) addMedia(m rawMedia, parentFolder string) {
	bvid := strings.TrimSpace(firstNonEmpty(m.BVID, m.BVIDAlt))
	aid := m.AID
	if aid == 0 && bvid == "" && m.ID > 0 {
		aid = m.ID
	}

	videoURL := buildBilibiliVideoURL(bvid, aid, firstNonEmpty(m.URL, m.Link))
	if videoURL == "" {
		return
	}

	isInvalid := m.IsInvalid || m.Attr != 0 || strings.TrimSpace(m.Title) == "已失效视频"
	title := strings.TrimSpace(m.Title)
	if title == "" {
		if isInvalid && bvid != "" {
			title = "已失效视频 (" + bvid + ")"
		} else if bvid != "" {
			title = bvid
		}
	}

	groups := a.collectMediaFolders(m, parentFolder)
	var folderPath []string
	if len(groups) > 0 {
		folderPath = []string{groups[0]}
	}

	uploader := firstNonEmpty(m.Uploader, m.Author)
	uploaderMid := m.UpperMid
	if m.Upper != nil {
		if name := strings.TrimSpace(m.Upper.Name); name != "" {
			uploader = name
		}
		if m.Upper.Mid != 0 {
			uploaderMid = m.Upper.Mid
		}
	}
	desc := firstNonEmpty(m.Intro, m.Description, m.Desc)
	cover := normalizeBiliURL(firstNonEmpty(m.Cover, m.Pic))

	meta := map[string]any{
		"is_invalid": isInvalid,
	}
	if bvid != "" {
		meta["bvid"] = bvid
	}
	if aid > 0 {
		meta["aid"] = aid
	}
	if m.Attr != 0 {
		meta["attr"] = m.Attr
	}
	if uploader != "" {
		meta["uploader"] = uploader
	}
	if uploaderMid > 0 {
		meta["uploader_mid"] = uploaderMid
	}
	if desc != "" {
		meta["description"] = desc
	}
	if m.Duration > 0 {
		meta["duration"] = m.Duration
	}
	if pub := parseBiliTime(firstNonNil(m.PubTime, m.PubDate)); pub != nil {
		meta["pubtime"] = pub.Format(time.RFC3339)
	}
	if len(groups) > 0 {
		meta["fav_folders"] = append([]string(nil), groups...)
	}

	favTime := parseBiliTime(firstNonNil(m.FavTime, m.CTime, m.PubTime, m.PubDate))

	extID := bvid
	key := "url:" + strings.ToLower(videoURL)
	if bvid != "" {
		key = "bvid:" + bvid
	} else if aid > 0 {
		key = fmt.Sprintf("aid:%d", aid)
	}

	entry := domain.ImportEntry{
		URL:                videoURL,
		Title:              title,
		OriginalTitle:      title,
		ExternalID:         extID,
		Note:               strings.TrimSpace(m.Note),
		FolderPath:         folderPath,
		TagNames:           cleanStrings(m.Tags),
		GroupNames:         groups,
		ThumbnailSourceURL: cover,
		Meta:               meta,
		SourceCreatedAt:    favTime,
	}
	a.merge(key, entry)
}

func (a *accumulator) addFollowing(f rawFollowing) {
	mid := f.Mid
	if mid == 0 {
		mid = f.ID
	}
	accountURL := ""
	if mid > 0 {
		accountURL = fmt.Sprintf("https://space.bilibili.com/%d", mid)
	} else if raw := normalizeBiliURL(f.URL); raw != "" {
		accountURL = raw
	}
	if accountURL == "" {
		return
	}

	name := firstNonEmpty(f.UName, f.Name, f.Nickname)
	if name == "" && mid > 0 {
		name = fmt.Sprintf("UP %d", mid)
	}
	bio := firstNonEmpty(f.Sign, f.Bio)
	face := normalizeBiliURL(firstNonEmpty(f.Face, f.Avatar))

	groups := mergeUniqueStrings(nil, f.Groups)
	groups = mergeUniqueStrings(groups, f.GroupNames)
	groups = mergeUniqueStrings(groups, f.Tags)

	meta := map[string]any{}
	if mid > 0 {
		meta["mid"] = mid
	}
	if name != "" {
		meta["nickname"] = name
	}
	if bio != "" {
		meta["bio"] = bio
	}
	if f.Official != nil && strings.TrimSpace(f.Official.Title) != "" {
		meta["official_verify"] = strings.TrimSpace(f.Official.Title)
	}
	if len(groups) > 0 {
		meta["following_groups"] = append([]string(nil), groups...)
	}

	extID := ""
	key := "url:" + strings.ToLower(accountURL)
	if mid > 0 {
		extID = strconv.FormatInt(mid, 10)
		key = "mid:" + extID
	}

	entry := domain.ImportEntry{
		URL:                accountURL,
		Title:              name,
		OriginalTitle:      name,
		ExternalID:         extID,
		GroupNames:         groups,
		ThumbnailSourceURL: face,
		Meta:               meta,
		SourceCreatedAt:    parseBiliTime(firstNonNil(f.MTime, f.FollowTime)),
	}
	a.merge(key, entry)
}

func (a *accumulator) merge(key string, incoming domain.ImportEntry) {
	existing, ok := a.byKey[key]
	if !ok {
		cp := incoming
		a.byKey[key] = &cp
		a.order = append(a.order, key)
		return
	}

	// Merge folder/group names and tags across duplicate occurrences in the same export.
	existing.GroupNames = mergeUniqueStrings(existing.GroupNames, incoming.GroupNames)
	existing.TagNames = mergeUniqueStrings(existing.TagNames, incoming.TagNames)
	if len(existing.FolderPath) == 0 && len(incoming.FolderPath) > 0 {
		existing.FolderPath = incoming.FolderPath
	}

	// Prefer a valid title / cover / non-empty note over an invalidated or blank one.
	if (existing.Title == "" || strings.HasPrefix(existing.Title, "已失效视频")) &&
		incoming.Title != "" && !strings.HasPrefix(incoming.Title, "已失效视频") {
		existing.Title = incoming.Title
		existing.OriginalTitle = incoming.OriginalTitle
	}
	if existing.ThumbnailSourceURL == "" && incoming.ThumbnailSourceURL != "" {
		existing.ThumbnailSourceURL = incoming.ThumbnailSourceURL
	}
	if existing.Note == "" && incoming.Note != "" {
		existing.Note = incoming.Note
	}
	if existing.SourceCreatedAt == nil {
		existing.SourceCreatedAt = incoming.SourceCreatedAt
	} else if incoming.SourceCreatedAt != nil && incoming.SourceCreatedAt.Before(*existing.SourceCreatedAt) {
		// Keep earliest favorite timestamp across multiple folders.
		t := *incoming.SourceCreatedAt
		existing.SourceCreatedAt = &t
	}

	// Merge metadata maps, unioning fav_folders / following_groups.
	if existing.Meta == nil && incoming.Meta != nil {
		existing.Meta = make(map[string]any, len(incoming.Meta))
	}
	for k, v := range incoming.Meta {
		switch k {
		case "fav_folders", "following_groups":
			cur, _ := existing.Meta[k].([]string)
			inc, _ := v.([]string)
			existing.Meta[k] = mergeUniqueStrings(cur, inc)
		case "is_invalid":
			// If either occurrence has valid info, prefer false.
			if curBool, ok := existing.Meta[k].(bool); ok && curBool {
				if incBool, ok2 := v.(bool); ok2 && !incBool {
					existing.Meta[k] = false
				}
			}
		default:
			if _, exists := existing.Meta[k]; !exists {
				existing.Meta[k] = v
			}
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

func (a *accumulator) collectMediaFolders(m rawMedia, parentFolder string) []string {
	var groups []string
	if parentFolder != "" {
		groups = mergeUniqueStrings(groups, []string{parentFolder})
	}
	for _, cand := range []string{m.FolderTitle, m.FolderName, m.Folder} {
		if strings.TrimSpace(cand) != "" {
			groups = mergeUniqueStrings(groups, []string{cand})
		}
	}
	groups = mergeUniqueStrings(groups, m.Folders)
	if m.FolderID != 0 {
		if name := a.folderByID[m.FolderID]; name != "" {
			groups = mergeUniqueStrings(groups, []string{name})
		}
	}
	for _, fid := range m.FolderIDs {
		if name := a.folderByID[fid]; name != "" {
			groups = mergeUniqueStrings(groups, []string{name})
		}
	}
	return groups
}

func buildBilibiliVideoURL(bvid string, aid int64, rawLink string) string {
	if bvid != "" {
		return "https://www.bilibili.com/video/" + bvid
	}
	if aid > 0 {
		return fmt.Sprintf("https://www.bilibili.com/video/av%d", aid)
	}
	// Only accept http(s) links; discard app deep links like "bilibili://video/123".
	if u := normalizeBiliURL(rawLink); u != "" {
		return u
	}
	return ""
}

func normalizeBiliURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") {
		// Upgrade hdslb / bilibili image URLs to HTTPS when safe.
		if strings.Contains(lower, "hdslb.com/") || strings.Contains(lower, "bilibili.com/") {
			return "https://" + s[len("http://"):]
		}
		return s
	}
	if strings.HasPrefix(lower, "https://") {
		return s
	}
	return ""
}

func parseBiliTime(v any) *time.Time {
	switch typed := v.(type) {
	case nil:
		return nil
	case float64:
		n := int64(typed)
		return unixToTime(n)
	case int64:
		return unixToTime(typed)
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return unixToTime(n)
		}
		return nil
	case string:
		s := strings.TrimSpace(typed)
		if s == "" || s == "0" {
			return nil
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return unixToTime(n)
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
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

func firstNonNil(vals ...any) any {
	for _, v := range vals {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		if f, ok := v.(float64); ok && f == 0 {
			continue
		}
		return v
	}
	return nil
}

func cleanStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeUniqueStrings(base, extra []string) []string {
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
