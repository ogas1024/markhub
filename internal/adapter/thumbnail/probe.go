package thumbnail

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

const (
	maxProbeHTMLBytes   int64 = 128 << 10 // 128 KiB bounded <head> probe read
	maxProbeCandidates        = 8
	maxProbedTitleRunes       = 512
)

type probeCandidate struct {
	URL        string
	Source     string
	Priority   int // lower is higher priority: 1=og:image, 2=twitter:image, 3=apple-touch-icon, 4=icon, 5=favicon
	SizeScore  int
	FormatRank int
	Order      int
}

type pageProbeResult struct {
	baseURL     *url.URL
	statusCode  int
	headBytes   []byte
	directThumb *domain.StoredThumbnail
}

func (s *Service) fetchPageProbe(ctx context.Context, itemID string, parsed *url.URL) (pageProbeResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return pageProbeResult{}, fmt.Errorf("%w: build probe request: %w", domain.ErrPermanent, err)
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,image/webp,image/png,*/*;q=0.1")

	preferProxy := !isBilibiliImageHost(parsed.Hostname())
	resp, err := s.httpClient.DoWithFallback(ctx, domain.ScopeThumbnail, req, preferProxy)
	if err != nil {
		if errors.Is(err, proxyhttp.ErrSSRFBlocked) || errors.Is(err, proxyhttp.ErrTooManyRedirects) {
			return pageProbeResult{}, fmt.Errorf("%w: %w", domain.ErrPermanent, err)
		}
		return pageProbeResult{}, fmt.Errorf("probe page %s: %w", parsed.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	baseURL := parsed
	if resp.Request != nil && resp.Request.URL != nil {
		baseURL = resp.Request.URL
	}
	mediaType := parseMediaType(resp.Header.Get("Content-Type"))

	// Direct image bookmark: read & save directly without HTML parsing.
	if resp.StatusCode == http.StatusOK && strings.HasPrefix(mediaType, "image/") && mediaType != "image/svg+xml" {
		raw, readErr := s.httpClient.ReadBodyLimited(resp.Body, s.maxBytes)
		if readErr != nil {
			if errors.Is(readErr, proxyhttp.ErrResponseTooLarge) {
				return pageProbeResult{}, fmt.Errorf("%w: %w", domain.ErrPermanent, readErr)
			}
			return pageProbeResult{}, fmt.Errorf("read direct image body: %w", readErr)
		}
		stored, saveErr := s.saveBytesWithMeta(ctx, itemID, raw, "source_url", baseURL.String())
		if saveErr != nil {
			return pageProbeResult{}, saveErr
		}
		return pageProbeResult{
			baseURL:     baseURL,
			statusCode:  resp.StatusCode,
			directThumb: &stored,
		}, nil
	}

	var headBytes []byte
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && (mediaType == "" || mediaType == "text/html" || mediaType == "application/xhtml+xml") {
		headBytes, _ = io.ReadAll(io.LimitReader(resp.Body, maxProbeHTMLBytes))
	}
	return pageProbeResult{
		baseURL:    baseURL,
		statusCode: resp.StatusCode,
		headBytes:  headBytes,
	}, nil
}

// ProbeAndStore performs a lightweight, SSRF-safe HTML <head> probe (<= 128 KiB) of pageURL,
// extracts cover/icon candidates in priority order (og:image -> twitter:image -> apple-touch-icon
// -> high-res <link rel="icon"> -> /favicon.ico), downloads the first valid raster image with
// fallback, transcodes it to local WebP atomically, and classifies it as cover vs icon.
func (s *Service) ProbeAndStore(ctx context.Context, itemID, pageURL, platform string) (domain.StoredThumbnail, error) {
	if !isSafeItemID(itemID) {
		return domain.StoredThumbnail{}, fmt.Errorf("%w: invalid item id %q", domain.ErrPermanent, itemID)
	}
	parsed, err := url.Parse(strings.TrimSpace(pageURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return domain.StoredThumbnail{}, fmt.Errorf("%w: invalid page URL %q", domain.ErrPermanent, pageURL)
	}

	pageRes, err := s.fetchPageProbe(ctx, itemID, parsed)
	if err != nil {
		return domain.StoredThumbnail{}, err
	}
	if pageRes.directThumb != nil {
		return *pageRes.directThumb, nil
	}

	baseURL := pageRes.baseURL
	pageStatus := pageRes.statusCode
	candidates := extractHeadCandidates(pageRes.headBytes, baseURL)
	if len(candidates) > maxProbeCandidates {
		candidates = candidates[:maxProbeCandidates]
	}

	var (
		lastErr          error
		lastRetryableErr error
	)
	for _, cand := range candidates {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return domain.StoredThumbnail{}, ctxErr
		}
		stored, fetchErr := s.fetchAndStoreWithSource(ctx, itemID, cand.URL, platform, cand.Source)
		if fetchErr == nil {
			return stored, nil
		}
		lastErr = fetchErr
		if !errors.Is(fetchErr, domain.ErrPermanent) {
			lastRetryableErr = fetchErr
		}
	}

	if lastRetryableErr != nil {
		return domain.StoredThumbnail{}, lastRetryableErr
	}
	if pageStatus >= 500 && !isPermanentHTTPStatus(pageStatus) {
		return domain.StoredThumbnail{}, fmt.Errorf("probe page %s returned HTTP %d", baseURL.Host, pageStatus)
	}
	if lastErr != nil {
		return domain.StoredThumbnail{}, fmt.Errorf("%w: probe %s: %w", domain.ErrPermanent, baseURL.Host, lastErr)
	}
	return domain.StoredThumbnail{}, fmt.Errorf("%w: no thumbnail candidates found for %s", domain.ErrPermanent, baseURL.Host)
}

type rawCandidate struct {
	rawURL    string
	source    string
	priority  int
	sizeScore int
	mimeType  string
	order     int
}

// extractHeadCandidates scans the HTML <head> section and returns deduplicated absolute HTTP(S)
// cover/icon candidates ordered by priority:
// 1) og:image  2) twitter:image  3) apple-touch-icon  4) high-res <link rel="icon">  5) /favicon.ico
func extractHeadCandidates(htmlBytes []byte, pageURL *url.URL) []probeCandidate {
	var (
		raws     []rawCandidate
		baseHref string
	)

	if len(htmlBytes) > 0 {
		baseHref, raws = scanHeadTags(string(htmlBytes))
	}

	effectiveBase := pageURL
	if baseHref != "" && pageURL != nil {
		if resolvedBase, err := pageURL.Parse(baseHref); err == nil &&
			(resolvedBase.Scheme == "http" || resolvedBase.Scheme == "https") &&
			resolvedBase.Host != "" {
			effectiveBase = resolvedBase
		}
	}

	candidates := make([]probeCandidate, 0, len(raws)+1)
	for _, rc := range raws {
		resolved, ok := resolveHTTPURL(effectiveBase, rc.rawURL)
		if !ok {
			continue
		}
		if isSVGCandidate(rc.mimeType, resolved.Path) {
			continue
		}
		candidates = append(candidates, probeCandidate{
			URL:        resolved.String(),
			Source:     rc.source,
			Priority:   rc.priority,
			SizeScore:  rc.sizeScore,
			FormatRank: iconFormatRank(rc.mimeType, resolved.Path),
			Order:      rc.order,
		})
	}

	slices.SortStableFunc(candidates, func(a, b probeCandidate) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		if a.SizeScore != b.SizeScore {
			if a.SizeScore > b.SizeScore {
				return -1
			}
			return 1
		}
		if a.FormatRank != b.FormatRank {
			if a.FormatRank > b.FormatRank {
				return -1
			}
			return 1
		}
		return a.Order - b.Order
	})

	deduped := make([]probeCandidate, 0, len(candidates)+1)
	seen := make(map[string]struct{}, len(candidates)+1)
	for _, c := range candidates {
		if _, exists := seen[c.URL]; exists {
			continue
		}
		seen[c.URL] = struct{}{}
		deduped = append(deduped, c)
	}

	if pageURL != nil && (pageURL.Scheme == "http" || pageURL.Scheme == "https") && pageURL.Host != "" {
		favURL := (&url.URL{
			Scheme: pageURL.Scheme,
			Host:   pageURL.Host,
			Path:   "/favicon.ico",
		}).String()
		if _, exists := seen[favURL]; !exists {
			deduped = append(deduped, probeCandidate{
				URL:      favURL,
				Source:   "favicon",
				Priority: 5,
				Order:    len(deduped),
			})
		}
	}
	return deduped
}

// scanHeadTags performs a lightweight, allocation-minimal scan of HTML <head> tags,
// skipping HTML comments as well as <script> and <style> raw text blocks, and stops at </head> or <body>.
func scanHeadTags(doc string) (baseHref string, out []rawCandidate) {
	n := len(doc)
	i := 0
	order := 0

	for i < n {
		lt := strings.IndexByte(doc[i:], '<')
		if lt < 0 {
			break
		}
		i += lt
		if i+1 >= n {
			break
		}

		// HTML comment: <!-- ... -->
		if strings.HasPrefix(doc[i:], "<!--") {
			end := strings.Index(doc[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}

		// Doctype / declaration / CDATA / processing instruction
		next := doc[i+1]
		if next == '!' || next == '?' {
			gt := strings.IndexByte(doc[i+2:], '>')
			if gt < 0 {
				break
			}
			i += 2 + gt + 1
			continue
		}

		// Closing tag
		if next == '/' {
			tagStart := i + 2
			gt := strings.IndexByte(doc[tagStart:], '>')
			if gt < 0 {
				break
			}
			closeName := strings.ToLower(strings.TrimSpace(doc[tagStart : tagStart+gt]))
			i = tagStart + gt + 1
			if closeName == "head" {
				break
			}
			continue
		}

		// Opening tag: read ASCII tag name
		nameStart := i + 1
		p := nameStart
		for p < n && isTagNameByte(doc[p]) {
			p++
		}
		if p == nameStart {
			i++
			continue
		}
		tagName := strings.ToLower(doc[nameStart:p])

		attrs, tagEnd, closed := parseTagAttributes(doc, p)
		i = tagEnd
		if !closed {
			break
		}

		switch tagName {
		case "body":
			return baseHref, out
		case "script", "style", "noscript", "template":
			// Skip raw content until matching closing tag so inline JS/CSS strings aren't parsed as tags.
			i = skipRawElement(doc, i, tagName)
		case "base":
			if baseHref == "" {
				if href := strings.TrimSpace(attrs["href"]); href != "" {
					baseHref = href
				}
			}
		case "meta":
			content := strings.TrimSpace(attrs["content"])
			if content == "" {
				continue
			}
			prop := strings.ToLower(strings.TrimSpace(attrs["property"]))
			name := strings.ToLower(strings.TrimSpace(attrs["name"]))
			switch {
			case isOGImageKey(prop) || isOGImageKey(name):
				order++
				out = append(out, rawCandidate{
					rawURL:   content,
					source:   "og:image",
					priority: 1,
					order:    order,
				})
			case isTwitterImageKey(name) || isTwitterImageKey(prop):
				order++
				out = append(out, rawCandidate{
					rawURL:   content,
					source:   "twitter:image",
					priority: 2,
					order:    order,
				})
			}
		case "link":
			href := strings.TrimSpace(attrs["href"])
			if href == "" {
				continue
			}
			relTokens := strings.Fields(strings.ToLower(attrs["rel"]))
			if len(relTokens) == 0 {
				continue
			}
			mimeType := strings.ToLower(strings.TrimSpace(attrs["type"]))
			sizeScore := parseMaxIconSize(attrs["sizes"])

			if hasRelToken(relTokens, "apple-touch-icon") || hasRelToken(relTokens, "apple-touch-icon-precomposed") {
				order++
				out = append(out, rawCandidate{
					rawURL:    href,
					source:    "apple-touch-icon",
					priority:  3,
					sizeScore: sizeScore,
					mimeType:  mimeType,
					order:     order,
				})
			} else if hasRelToken(relTokens, "icon") {
				order++
				out = append(out, rawCandidate{
					rawURL:    href,
					source:    "icon",
					priority:  4,
					sizeScore: sizeScore,
					mimeType:  mimeType,
					order:     order,
				})
			}
		}
	}
	return baseHref, out
}

func parseTagAttributes(doc string, start int) (attrs map[string]string, nextPos int, closed bool) {
	n := len(doc)
	i := start

	for i < n {
		// Skip whitespace
		for i < n && isHTMLSpace(doc[i]) {
			i++
		}
		if i >= n {
			return attrs, n, false
		}
		if doc[i] == '>' {
			return attrs, i + 1, true
		}
		if doc[i] == '/' {
			i++
			if i < n && doc[i] == '>' {
				return attrs, i + 1, true
			}
			continue
		}

		// Attribute name
		keyStart := i
		for i < n && !isHTMLSpace(doc[i]) && doc[i] != '=' && doc[i] != '>' && doc[i] != '/' {
			i++
		}
		if i == keyStart {
			i++
			continue
		}
		key := strings.ToLower(doc[keyStart:i])

		for i < n && isHTMLSpace(doc[i]) {
			i++
		}

		val := ""
		if i < n && doc[i] == '=' {
			i++
			for i < n && isHTMLSpace(doc[i]) {
				i++
			}
			if i >= n {
				return attrs, n, false
			}
			switch doc[i] {
			case '"', '\'':
				quote := doc[i]
				i++
				valStart := i
				for i < n && doc[i] != quote {
					i++
				}
				val = html.UnescapeString(doc[valStart:i])
				if i < n && doc[i] == quote {
					i++
				}
			default:
				valStart := i
				for i < n && !isHTMLSpace(doc[i]) && doc[i] != '>' {
					i++
				}
				val = html.UnescapeString(doc[valStart:i])
			}
		}

		if attrs == nil {
			attrs = make(map[string]string, 4)
		}
		if _, exists := attrs[key]; !exists {
			attrs[key] = val
		}
	}
	return attrs, n, false
}

func skipRawElement(doc string, start int, tagName string) int {
	needle := "</" + tagName
	lowerDoc := strings.ToLower(doc[start:])
	pos := 0
	for {
		idx := strings.Index(lowerDoc[pos:], needle)
		if idx < 0 {
			return len(doc)
		}
		abs := start + pos + idx
		after := abs + len(needle)
		if after < len(doc) && (doc[after] == '>' || isHTMLSpace(doc[after])) {
			gt := strings.IndexByte(doc[after:], '>')
			if gt < 0 {
				return len(doc)
			}
			return after + gt + 1
		}
		pos += idx + len(needle)
	}
}

func isOGImageKey(k string) bool {
	return k == "og:image" || k == "og:image:secure_url" || k == "og:image:url"
}

func isTwitterImageKey(k string) bool {
	return k == "twitter:image" || k == "twitter:image:src"
}

func hasRelToken(tokens []string, want string) bool {
	return slices.Contains(tokens, want)
}

func isTagNameByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-' || b == ':'
}

func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func parseMaxIconSize(sizesAttr string) int {
	best := 0
	for token := range strings.FieldsSeq(strings.ToLower(strings.TrimSpace(sizesAttr))) {
		wStr, hStr, ok := strings.Cut(token, "x")
		if !ok {
			continue
		}
		w, errW := strconv.Atoi(wStr)
		h, errH := strconv.Atoi(hStr)
		if errW != nil || errH != nil || w <= 0 || h <= 0 {
			continue
		}
		dim := max(w, h)
		if dim > best {
			best = dim
		}
	}
	return best
}

func resolveHTTPURL(base *url.URL, raw string) (*url.URL, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, false
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return nil, false
	}
	u.Fragment = ""
	return u, true
}

func isSVGCandidate(mimeType, urlPath string) bool {
	if strings.Contains(strings.ToLower(mimeType), "svg") {
		return true
	}
	return strings.EqualFold(path.Ext(urlPath), ".svg")
}

func iconFormatRank(mimeType, urlPath string) int {
	mt := strings.ToLower(mimeType)
	ext := strings.ToLower(path.Ext(urlPath))
	switch {
	case strings.Contains(mt, "png") || ext == ".png":
		return 4
	case strings.Contains(mt, "webp") || ext == ".webp":
		return 3
	case strings.Contains(mt, "jpeg") || strings.Contains(mt, "jpg") || strings.Contains(mt, "gif") || ext == ".jpg" || ext == ".jpeg" || ext == ".gif":
		return 2
	case strings.Contains(mt, "icon") || ext == ".ico":
		return 1
	default:
		return 2
	}
}

// ProbeTitle performs a lightweight, SSRF-safe & proxy-aware HTML <head> probe (<= 128 KiB)
// of pageURL and extracts the webpage title in priority order: og:title -> twitter:title -> <title>.
func (s *Service) ProbeTitle(ctx context.Context, pageURL string) (domain.ProbedTitle, error) {
	parsed, err := url.Parse(strings.TrimSpace(pageURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return domain.ProbedTitle{}, fmt.Errorf("%w: invalid page URL %q", domain.ErrPermanent, pageURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return domain.ProbedTitle{}, fmt.Errorf("%w: build title probe request: %w", domain.ErrPermanent, err)
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	preferProxy := !isBilibiliImageHost(parsed.Hostname())
	resp, err := s.httpClient.DoWithFallback(ctx, domain.ScopeThumbnail, req, preferProxy)
	if err != nil {
		if errors.Is(err, proxyhttp.ErrSSRFBlocked) || errors.Is(err, proxyhttp.ErrTooManyRedirects) {
			return domain.ProbedTitle{}, fmt.Errorf("%w: %w", domain.ErrPermanent, err)
		}
		return domain.ProbedTitle{}, fmt.Errorf("probe title %s: %w", parsed.Host, err)
	}
	defer func() { _ = resp.Body.Close() }()

	baseURL := parsed
	if resp.Request != nil && resp.Request.URL != nil {
		baseURL = resp.Request.URL
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if isPermanentHTTPStatus(resp.StatusCode) {
			return domain.ProbedTitle{}, fmt.Errorf("%w: probe title %s returned HTTP %d", domain.ErrPermanent, baseURL.Host, resp.StatusCode)
		}
		return domain.ProbedTitle{}, fmt.Errorf("probe title %s returned HTTP %d", baseURL.Host, resp.StatusCode)
	}

	contentType := resp.Header.Get("Content-Type")
	mediaType := parseMediaType(contentType)
	if mediaType != "" && mediaType != "text/html" && mediaType != "application/xhtml+xml" {
		return domain.ProbedTitle{}, fmt.Errorf("%w: unsupported content type %q for title probe", domain.ErrPermanent, mediaType)
	}

	headBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxProbeHTMLBytes))
	if readErr != nil && len(headBytes) == 0 {
		return domain.ProbedTitle{}, fmt.Errorf("read probe head %s: %w", baseURL.Host, readErr)
	}

	doc := decodeHTMLHead(headBytes, contentType)
	title, source := extractHeadTitle(doc)
	if title == "" {
		return domain.ProbedTitle{}, fmt.Errorf("%w: no title found in page head for %s", domain.ErrPermanent, baseURL.Host)
	}
	return domain.ProbedTitle{
		Title:  title,
		Source: source,
	}, nil
}

// decodeHTMLHead normalizes bounded HTML <head> bytes into valid UTF-8 text.
// It strips UTF-8 BOMs, respects UTF-8 directly, decodes single-byte Latin-1/Windows-1252
// when declared on non-UTF-8 bytes, and strips invalid trailing/corrupt byte sequences.
func decodeHTMLHead(raw []byte, contentType string) string {
	// Strip UTF-8 BOM if present.
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	if len(raw) == 0 {
		return ""
	}
	if utf8.Valid(raw) {
		return string(raw)
	}

	charset := parseCharsetFromHeader(contentType)
	if charset == "" {
		charset = sniffCharsetFromMeta(raw)
	}
	switch charset {
	case "iso-8859-1", "latin1", "latin-1", "iso8859-1", "iso88591", "windows-1252", "cp1252":
		return decodeLatin1(raw)
	default:
		// Trim any trailing incomplete UTF-8 sequence caused by the 128 KiB limit,
		// and strip any other invalid byte sequences safely.
		return strings.ToValidUTF8(string(raw), "")
	}
}

func parseCharsetFromHeader(contentType string) string {
	lower := strings.ToLower(contentType)
	_, rest, ok := strings.Cut(lower, "charset=")
	if !ok {
		return ""
	}
	rest = strings.TrimSpace(rest)
	if semi := strings.IndexByte(rest, ';'); semi >= 0 {
		rest = rest[:semi]
	}
	return strings.Trim(strings.TrimSpace(rest), `"'`)
}

func sniffCharsetFromMeta(raw []byte) string {
	limit := min(len(raw), 4096)
	head := strings.ToLower(string(raw[:limit]))
	idx := strings.Index(head, "charset=")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(head[idx+len("charset="):])
	if len(rest) == 0 {
		return ""
	}
	if rest[0] == '"' || rest[0] == '\'' {
		quote := rest[0]
		rest = rest[1:]
		if end := strings.IndexByte(rest, quote); end >= 0 {
			rest = rest[:end]
		}
	} else {
		end := strings.IndexAny(rest, " \t\r\n;/>\"'")
		if end >= 0 {
			rest = rest[:end]
		}
	}
	return strings.TrimSpace(rest)
}

func decodeLatin1(raw []byte) string {
	var b strings.Builder
	b.Grow(len(raw) * 2)
	for _, ch := range raw {
		b.WriteRune(rune(ch))
	}
	return b.String()
}

// extractHeadTitle scans the HTML <head> section and returns the highest-priority
// non-empty title among: 1) og:title, 2) twitter:title, 3) <title>.
func extractHeadTitle(doc string) (string, string) {
	n := len(doc)
	i := 0

	var (
		ogTitle      string
		twitterTitle string
		pageTitle    string
	)

	for i < n {
		lt := strings.IndexByte(doc[i:], '<')
		if lt < 0 {
			break
		}
		i += lt
		if i+1 >= n {
			break
		}

		// HTML comment: <!-- ... -->
		if strings.HasPrefix(doc[i:], "<!--") {
			end := strings.Index(doc[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}

		// Doctype / declaration / CDATA / processing instruction
		next := doc[i+1]
		if next == '!' || next == '?' {
			gt := strings.IndexByte(doc[i+2:], '>')
			if gt < 0 {
				break
			}
			i += 2 + gt + 1
			continue
		}

		// Closing tag
		if next == '/' {
			tagStart := i + 2
			gt := strings.IndexByte(doc[tagStart:], '>')
			if gt < 0 {
				break
			}
			closeName := strings.ToLower(strings.TrimSpace(doc[tagStart : tagStart+gt]))
			i = tagStart + gt + 1
			if closeName == "head" {
				break
			}
			continue
		}

		// Opening tag: read ASCII tag name
		nameStart := i + 1
		p := nameStart
		for p < n && isTagNameByte(doc[p]) {
			p++
		}
		if p == nameStart {
			i++
			continue
		}
		tagName := strings.ToLower(doc[nameStart:p])

		attrs, tagEnd, closed := parseTagAttributes(doc, p)
		i = tagEnd
		if !closed {
			break
		}

		switch tagName {
		case "body":
			i = n
		case "script", "style", "noscript", "template":
			i = skipRawElement(doc, i, tagName)
		case "title":
			rawText, nextPos := readRawElementText(doc, i, "title")
			i = nextPos
			if pageTitle == "" {
				pageTitle = normalizeTitleText(html.UnescapeString(rawText))
			}
		case "meta":
			content := normalizeTitleText(attrs["content"])
			if content == "" {
				continue
			}
			prop := strings.ToLower(strings.TrimSpace(attrs["property"]))
			name := strings.ToLower(strings.TrimSpace(attrs["name"]))
			switch {
			case ogTitle == "" && (prop == "og:title" || name == "og:title"):
				ogTitle = content
			case twitterTitle == "" && (name == "twitter:title" || prop == "twitter:title"):
				twitterTitle = content
			}
		}
	}

	switch {
	case ogTitle != "":
		return ogTitle, "og:title"
	case twitterTitle != "":
		return twitterTitle, "twitter:title"
	case pageTitle != "":
		return pageTitle, "title"
	default:
		return "", ""
	}
}

func readRawElementText(doc string, start int, tagName string) (string, int) {
	needle := "</" + tagName
	lowerDoc := strings.ToLower(doc[start:])
	pos := 0
	for {
		idx := strings.Index(lowerDoc[pos:], needle)
		if idx < 0 {
			return doc[start:], len(doc)
		}
		abs := start + pos + idx
		after := abs + len(needle)
		if after < len(doc) && (doc[after] == '>' || isHTMLSpace(doc[after])) {
			gt := strings.IndexByte(doc[after:], '>')
			if gt < 0 {
				return doc[start:abs], len(doc)
			}
			return doc[start:abs], after + gt + 1
		}
		pos += idx + len(needle)
	}
}

func normalizeTitleText(raw string) string {
	cleaned := strings.Join(strings.Fields(raw), " ")
	if cleaned == "" {
		return ""
	}
	if utf8.RuneCountInString(cleaned) <= maxProbedTitleRunes {
		return cleaned
	}
	var b strings.Builder
	b.Grow(maxProbedTitleRunes)
	count := 0
	for _, r := range cleaned {
		if count >= maxProbedTitleRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}

func parseMediaType(header string) string {
	ct := strings.ToLower(strings.TrimSpace(header))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	return ct
}
