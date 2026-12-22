package urlnorm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/shared"
)

// RedirectResolver resolves short-link redirects (e.g., b23.tv) before normalization.
// Implementations live in adapters or tests so urlnorm itself remains pure and offline.
type RedirectResolver interface {
	Resolve(ctx context.Context, rawURL string) (string, error)
}

// Ruleset mirrors shared/url-rules.json.
type Ruleset struct {
	Version          int      `json:"version"`
	ShortLinkHosts   []string `json:"short_link_hosts"`
	StripQueryParams []string `json:"strip_query_params"`
	Rules            []Rule   `json:"rules"`
}

// Rule is a single declarative URL classification/canonicalization rule.
type Rule struct {
	ID                  string         `json:"id"`
	Platform            string         `json:"platform"`
	Kind                string         `json:"kind"`
	Hosts               []string       `json:"hosts"`
	PathRegex           string         `json:"path_regex,omitempty"`
	Extract             string         `json:"extract,omitempty"`
	QueryIDParam        string         `json:"query_id_param,omitempty"`
	ExcludeFirstSegment []string       `json:"exclude_first_segment,omitempty"`
	CanonicalTemplate   string         `json:"canonical_template,omitempty"`
	ExternalIDTemplate  string         `json:"external_id_template,omitempty"`
	PreserveHintParams  []string       `json:"preserve_hint_params,omitempty"`
	HintGroups          map[string]int `json:"hint_groups,omitempty"`
}

// Result holds the deterministic output of URL normalization and classification.
type Result struct {
	NormalizedURL string
	CanonicalKey  string
	Platform      string
	Kind          domain.ItemKind
	ExternalID    string
	RuleID        string
	Hints         map[string]string
	IsShortLink   bool
}

type compiledRule struct {
	rule            Rule
	hosts           map[string]struct{}
	excludeFirst    map[string]struct{}
	preserveHints   map[string]struct{}
	pathRe          *regexp.Regexp
	compiledKind    domain.ItemKind
	hintGroupSorted []hintGroupEntry
}

type hintGroupEntry struct {
	name  string
	index int
}

type stripPattern struct {
	prefix bool
	value  string
}

// Normalizer applies a compiled shared/url-rules.json ruleset.
type Normalizer struct {
	version        int
	shortLinkHosts map[string]struct{}
	stripPatterns  []stripPattern
	rules          []compiledRule
}

var (
	ytIDPattern       = regexp.MustCompile(`^[0-9A-Za-z_-]{6,32}$`)
	ytPathPattern     = regexp.MustCompile(`^/(?:shorts|embed|live|v)/([0-9A-Za-z_-]{6,32})(?:/|$)`)
	templateVarRegexp = regexp.MustCompile(`\{([0-9A-Za-z_]+)(?:\|(lower))?\}`)
)

// Default returns a Normalizer compiled from the embedded shared/url-rules.json.
func Default() (*Normalizer, error) {
	return Parse(shared.URLRulesJSON)
}

// MustDefault returns the embedded Normalizer or panics if shared/url-rules.json is invalid.
func MustDefault() *Normalizer {
	n, err := Default()
	if err != nil {
		panic(fmt.Sprintf("urlnorm: invalid embedded rules: %v", err))
	}
	return n
}

// Parse compiles a JSON ruleset conforming to shared/url-rules.json.
func Parse(raw []byte) (*Normalizer, error) {
	var rs Ruleset
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, fmt.Errorf("parse url rules json: %w", err)
	}
	n := &Normalizer{
		version:        rs.Version,
		shortLinkHosts: make(map[string]struct{}, len(rs.ShortLinkHosts)),
		stripPatterns:  make([]stripPattern, 0, len(rs.StripQueryParams)),
		rules:          make([]compiledRule, 0, len(rs.Rules)),
	}
	for _, h := range rs.ShortLinkHosts {
		if lh := strings.ToLower(strings.TrimSpace(h)); lh != "" {
			n.shortLinkHosts[lh] = struct{}{}
		}
	}
	for _, p := range rs.StripQueryParams {
		lp := strings.ToLower(strings.TrimSpace(p))
		if lp == "" {
			continue
		}
		if prefix, ok := strings.CutSuffix(lp, "*"); ok {
			n.stripPatterns = append(n.stripPatterns, stripPattern{prefix: true, value: prefix})
		} else {
			n.stripPatterns = append(n.stripPatterns, stripPattern{prefix: false, value: lp})
		}
	}
	for _, r := range rs.Rules {
		kind := domain.ItemKind(r.Kind)
		if !kind.Valid() {
			return nil, fmt.Errorf("rule %q: invalid kind %q", r.ID, r.Kind)
		}
		cr := compiledRule{
			rule:          r,
			hosts:         make(map[string]struct{}, len(r.Hosts)),
			excludeFirst:  make(map[string]struct{}, len(r.ExcludeFirstSegment)),
			preserveHints: make(map[string]struct{}, len(r.PreserveHintParams)),
			compiledKind:  kind,
		}
		for _, h := range r.Hosts {
			cr.hosts[strings.ToLower(strings.TrimSpace(h))] = struct{}{}
		}
		for _, seg := range r.ExcludeFirstSegment {
			cr.excludeFirst[strings.ToLower(strings.TrimSpace(seg))] = struct{}{}
		}
		for _, hp := range r.PreserveHintParams {
			cr.preserveHints[strings.ToLower(strings.TrimSpace(hp))] = struct{}{}
		}
		if r.PathRegex != "" {
			re, err := regexp.Compile(r.PathRegex)
			if err != nil {
				return nil, fmt.Errorf("rule %q: compile path_regex: %w", r.ID, err)
			}
			cr.pathRe = re
		}
		for name, idx := range r.HintGroups {
			cr.hintGroupSorted = append(cr.hintGroupSorted, hintGroupEntry{name: name, index: idx})
		}
		slices.SortFunc(cr.hintGroupSorted, func(a, b hintGroupEntry) int {
			return strings.Compare(a.name, b.name)
		})
		n.rules = append(n.rules, cr)
	}
	return n, nil
}

// IsShortLinkHost reports whether rawURL's host is configured as a short-link host (e.g. b23.tv).
func (n *Normalizer) IsShortLinkHost(rawURL string) bool {
	u, err := parseHTTPURL(rawURL)
	if err != nil {
		return false
	}
	_, ok := n.shortLinkHosts[strings.ToLower(u.Hostname())]
	return ok
}

// Normalize parses, strips tracking parameters, derives (platform, kind, canonical_key, external_id),
// and extracts location hints (such as video part p, timestamp t, or forum floor).
func (n *Normalizer) Normalize(rawURL string) (Result, error) {
	u, err := parseHTTPURL(rawURL)
	if err != nil {
		return Result{}, err
	}

	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	hostPort := host
	if port != "" {
		hostPort = host + ":" + port
	}

	rawPath := u.Path
	if rawPath == "" {
		rawPath = "/"
	}
	cleanPath := rawPath
	if len(cleanPath) > 1 {
		cleanPath = strings.TrimRight(cleanPath, "/")
		if cleanPath == "" {
			cleanPath = "/"
		}
	}

	origQuery := parseQueryPairs(u.RawQuery)

	var (
		matched     *compiledRule
		matchedVars map[string]string
	)
	for i := range n.rules {
		cr := &n.rules[i]
		if vars, ok := cr.match(host, rawPath, origQuery); ok {
			matched = cr
			matchedVars = vars
			break
		}
	}

	hints := make(map[string]string)
	keptQuery := make([]queryPair, 0, len(origQuery))
	for _, qp := range origQuery {
		lk := strings.ToLower(qp.key)
		if matched != nil {
			if _, keepHint := matched.preserveHints[lk]; keepHint {
				if qp.val != "" {
					if _, exists := hints[lk]; !exists {
						hints[lk] = qp.val
					}
				}
				keptQuery = append(keptQuery, qp)
				continue
			}
		}
		if n.shouldStripParam(lk) {
			continue
		}
		keptQuery = append(keptQuery, qp)
	}

	if matched != nil {
		for _, hg := range matched.hintGroupSorted {
			if val := matchedVars[strconv.Itoa(hg.index)]; val != "" {
				hints[hg.name] = val
			}
		}
	}

	slices.SortFunc(keptQuery, func(a, b queryPair) int {
		if c := strings.Compare(a.key, b.key); c != 0 {
			return c
		}
		return strings.Compare(a.val, b.val)
	})

	encodedQuery := encodeQueryPairs(keptQuery)
	normalizedURL := scheme + "://" + hostPort + cleanPath
	if encodedQuery != "" {
		normalizedURL += "?" + encodedQuery
	}

	fallbackCanonical := "url:" + hostPort + cleanPath
	if encodedQuery != "" {
		fallbackCanonical += "?" + encodedQuery
	}

	res := Result{
		NormalizedURL: normalizedURL,
		CanonicalKey:  fallbackCanonical,
		Platform:      "web",
		Kind:          domain.KindLink,
		Hints:         hints,
	}
	if len(res.Hints) == 0 {
		res.Hints = nil
	}

	if matched != nil {
		res.RuleID = matched.rule.ID
		res.Platform = matched.rule.Platform
		res.Kind = matched.compiledKind
		if matched.rule.CanonicalTemplate != "" {
			res.CanonicalKey = renderTemplate(matched.rule.CanonicalTemplate, matchedVars)
		}
		if matched.rule.ExternalIDTemplate != "" {
			res.ExternalID = renderTemplate(matched.rule.ExternalIDTemplate, matchedVars)
		}
	} else {
		_, res.IsShortLink = n.shortLinkHosts[host]
	}

	return res, nil
}

// FormatHintNote builds a concise single-line note suggestion when a duplicate URL carries hints
// (e.g., Bilibili part p, timestamp t, or forum floor).
func FormatHintNote(hints map[string]string, normalizedURL string) string {
	if len(hints) == 0 {
		return ""
	}
	priority := []string{"p", "t", "floor"}
	seen := make(map[string]struct{}, len(hints))
	parts := make([]string, 0, len(hints))

	appendPart := func(k string) {
		v, ok := hints[k]
		if !ok || v == "" {
			return
		}
		seen[k] = struct{}{}
		switch k {
		case "p":
			parts = append(parts, "P"+v)
		case "t":
			parts = append(parts, "t="+v)
		case "floor":
			parts = append(parts, "#"+v)
		default:
			parts = append(parts, k+"="+v)
		}
	}
	for _, k := range priority {
		appendPart(k)
	}
	var extras []string
	for k := range hints {
		if _, ok := seen[k]; !ok {
			extras = append(extras, k)
		}
	}
	slices.Sort(extras)
	for _, k := range extras {
		appendPart(k)
	}
	if len(parts) == 0 {
		return ""
	}
	if normalizedURL != "" {
		return strings.Join(parts, " · ") + " (" + normalizedURL + ")"
	}
	return strings.Join(parts, " · ")
}

func (n *Normalizer) shouldStripParam(lowerKey string) bool {
	for _, pat := range n.stripPatterns {
		if pat.prefix {
			if strings.HasPrefix(lowerKey, pat.value) {
				return true
			}
		} else if lowerKey == pat.value {
			return true
		}
	}
	return false
}

func (cr *compiledRule) match(host, rawPath string, query []queryPair) (map[string]string, bool) {
	if _, ok := cr.hosts[host]; !ok {
		return nil, false
	}
	if len(cr.excludeFirst) > 0 {
		seg := firstPathSegment(rawPath)
		if _, excluded := cr.excludeFirst[strings.ToLower(seg)]; excluded {
			return nil, false
		}
	}

	vars := make(map[string]string)

	switch {
	case cr.rule.Extract == "youtube_video_id":
		id := extractYouTubeVideoID(host, rawPath, query)
		if id == "" {
			return nil, false
		}
		vars["id"] = id
		return vars, true

	case cr.rule.QueryIDParam != "":
		val := firstQueryValue(query, cr.rule.QueryIDParam)
		if val == "" {
			return nil, false
		}
		vars[cr.rule.QueryIDParam] = val
		return vars, true

	case cr.pathRe != nil:
		m := cr.pathRe.FindStringSubmatch(rawPath)
		if m == nil {
			return nil, false
		}
		for i := 1; i < len(m); i++ {
			vars[strconv.Itoa(i)] = m[i]
		}
		if cr.rule.Platform == "bilibili" && cr.compiledKind == domain.KindVideo && vars["1"] != "" {
			bvid, err := normalizeBilibiliVideoID(vars["1"])
			if err != nil {
				return nil, false
			}
			vars["bvid"] = bvid
		}
		return vars, true

	default:
		return vars, true
	}
}

func parseHTTPURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: url is required", domain.ErrInvalidInput)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid url: %w", domain.ErrInvalidInput, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: url scheme must be http or https", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(u.Hostname()) == "" {
		return nil, fmt.Errorf("%w: url host is required", domain.ErrInvalidInput)
	}
	return u, nil
}

func firstPathSegment(p string) string {
	trimmed := strings.TrimPrefix(p, "/")
	if idx := strings.IndexByte(trimmed, '/'); idx >= 0 {
		return trimmed[:idx]
	}
	return trimmed
}

func extractYouTubeVideoID(host, rawPath string, query []queryPair) string {
	if host == "youtu.be" {
		seg := firstPathSegment(rawPath)
		if ytIDPattern.MatchString(seg) {
			return seg
		}
		return ""
	}
	clean := strings.TrimRight(rawPath, "/")
	if clean == "/watch" {
		v := firstQueryValue(query, "v")
		if ytIDPattern.MatchString(v) {
			return v
		}
		return ""
	}
	if m := ytPathPattern.FindStringSubmatch(rawPath); len(m) >= 2 {
		return m[1]
	}
	return ""
}

func renderTemplate(tmpl string, vars map[string]string) string {
	return templateVarRegexp.ReplaceAllStringFunc(tmpl, func(token string) string {
		m := templateVarRegexp.FindStringSubmatch(token)
		if len(m) < 2 {
			return token
		}
		val := vars[m[1]]
		if len(m) >= 3 && m[2] == "lower" {
			val = strings.ToLower(val)
		}
		return val
	})
}

type queryPair struct {
	key string
	val string
}

func parseQueryPairs(rawQuery string) []queryPair {
	if rawQuery == "" {
		return nil
	}
	parts := strings.Split(rawQuery, "&")
	out := make([]queryPair, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		rawK, rawV, hasEq := strings.Cut(part, "=")
		k, err := url.QueryUnescape(rawK)
		if err != nil {
			k = rawK
		}
		var v string
		if hasEq {
			v, err = url.QueryUnescape(rawV)
			if err != nil {
				v = rawV
			}
		}
		out = append(out, queryPair{key: k, val: v})
	}
	return out
}

func firstQueryValue(pairs []queryPair, key string) string {
	for _, p := range pairs {
		if p.key == key && p.val != "" {
			return p.val
		}
	}
	return ""
}

func encodeQueryPairs(pairs []queryPair) string {
	if len(pairs) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(encodeRFC3986(p.key))
		b.WriteByte('=')
		b.WriteString(encodeRFC3986(p.val))
	}
	return b.String()
}

// encodeRFC3986 encodes s identically to JavaScript's RFC3986 percent-encoding
// (leaving only ALPHA / DIGIT / "-" / "." / "_" / "~" unescaped).
func encodeRFC3986(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0F])
		}
	}
	return b.String()
}
