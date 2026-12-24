package core

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	maxSmartListASTDepth = 16
	maxSmartListASTNodes = 128
)

var validMetaKeyPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)

// ValidateAndNormalizeSmartListNode strictly validates a SmartList query AST, normalizes
// field names, operators, and values, and returns the canonical node + deterministic JSON string.
func ValidateAndNormalizeSmartListNode(in domain.SmartListNode) (domain.SmartListNode, string, error) {
	nodeCount := 0
	norm, err := normalizeASTNode(&in, 0, &nodeCount, true)
	if err != nil {
		return domain.SmartListNode{}, "", err
	}
	raw, err := json.Marshal(norm)
	if err != nil {
		return domain.SmartListNode{}, "", fmt.Errorf("marshal smartlist query_ast: %w", err)
	}
	return norm, string(raw), nil
}

func normalizeASTNode(n *domain.SmartListNode, depth int, count *int, isRoot bool) (domain.SmartListNode, error) {
	if n == nil || n.IsEmpty() {
		if isRoot {
			return domain.SmartListNode{}, nil
		}
		return domain.SmartListNode{}, fmt.Errorf("%w: empty condition node inside logical group", domain.ErrInvalidInput)
	}
	if depth > maxSmartListASTDepth {
		return domain.SmartListNode{}, fmt.Errorf("%w: query AST exceeds max nesting depth %d", domain.ErrInvalidInput, maxSmartListASTDepth)
	}
	*count++
	if *count > maxSmartListASTNodes {
		return domain.SmartListNode{}, fmt.Errorf("%w: query AST exceeds max node count %d", domain.ErrInvalidInput, maxSmartListASTNodes)
	}

	hasAnd := n.And != nil
	hasOr := n.Or != nil
	hasNot := n.Not != nil
	hasField := strings.TrimSpace(n.Field) != ""

	activeKinds := 0
	if hasAnd {
		activeKinds++
	}
	if hasOr {
		activeKinds++
	}
	if hasNot {
		activeKinds++
	}
	if hasField {
		activeKinds++
	}
	if activeKinds > 1 {
		return domain.SmartListNode{}, fmt.Errorf("%w: query AST node must specify only one of and, or, not, or field predicate", domain.ErrInvalidInput)
	}

	if hasAnd {
		if len(n.And) == 0 {
			if isRoot {
				return domain.SmartListNode{}, nil
			}
			return domain.SmartListNode{}, fmt.Errorf("%w: logical AND group cannot be empty", domain.ErrInvalidInput)
		}
		children := make([]*domain.SmartListNode, 0, len(n.And))
		for _, c := range n.And {
			normChild, err := normalizeASTNode(c, depth+1, count, false)
			if err != nil {
				return domain.SmartListNode{}, err
			}
			children = append(children, &normChild)
		}
		if len(children) == 1 {
			return *children[0], nil
		}
		return domain.SmartListNode{And: children}, nil
	}

	if hasOr {
		if len(n.Or) == 0 {
			if isRoot {
				return domain.SmartListNode{}, nil
			}
			return domain.SmartListNode{}, fmt.Errorf("%w: logical OR group cannot be empty", domain.ErrInvalidInput)
		}
		children := make([]*domain.SmartListNode, 0, len(n.Or))
		for _, c := range n.Or {
			normChild, err := normalizeASTNode(c, depth+1, count, false)
			if err != nil {
				return domain.SmartListNode{}, err
			}
			children = append(children, &normChild)
		}
		if len(children) == 1 {
			return *children[0], nil
		}
		return domain.SmartListNode{Or: children}, nil
	}

	if hasNot {
		normChild, err := normalizeASTNode(n.Not, depth+1, count, false)
		if err != nil {
			return domain.SmartListNode{}, err
		}
		return domain.SmartListNode{Not: &normChild}, nil
	}

	return normalizePredicate(n)
}

func normalizePredicate(n *domain.SmartListNode) (domain.SmartListNode, error) {
	field := canonicalizeSmartListField(n.Field)
	op := strings.ToLower(strings.TrimSpace(n.Op))
	if op == "" {
		if field == "keyword" {
			op = "contains"
		} else {
			op = "eq"
		}
	}

	switch field {
	case "platform":
		val, err := normalizeStringOrSlice(op, n.Value, true, "platform")
		if err != nil {
			return domain.SmartListNode{}, err
		}
		return domain.SmartListNode{Field: "platform", Op: op, Value: val}, nil

	case "kind":
		val, err := normalizeStringOrSlice(op, n.Value, true, "kind")
		if err != nil {
			return domain.SmartListNode{}, err
		}
		for _, k := range domain.ExtractStringSlice(val) {
			if !domain.ItemKind(k).Valid() {
				return domain.SmartListNode{}, fmt.Errorf("%w: invalid kind %q", domain.ErrInvalidInput, k)
			}
		}
		return domain.SmartListNode{Field: "kind", Op: op, Value: val}, nil

	case "capture_channel":
		val, err := normalizeStringOrSlice(op, n.Value, true, "capture_channel")
		if err != nil {
			return domain.SmartListNode{}, err
		}
		for _, ch := range domain.ExtractStringSlice(val) {
			if !domain.CaptureChannel(ch).Valid() {
				return domain.SmartListNode{}, fmt.Errorf("%w: invalid capture_channel %q", domain.ErrInvalidInput, ch)
			}
		}
		return domain.SmartListNode{Field: "capture_channel", Op: op, Value: val}, nil

	case "folder_id":
		val, err := normalizeStringOrSlice(op, n.Value, false, "folder_id")
		if err != nil {
			return domain.SmartListNode{}, err
		}
		out := domain.SmartListNode{Field: "folder_id", Op: op, Value: val}
		if n.IncludeSubfolders != nil && !*n.IncludeSubfolders {
			v := false
			out.IncludeSubfolders = &v
		}
		return out, nil

	case "tag_id":
		val, err := normalizeStringOrSlice(op, n.Value, false, "tag_id")
		if err != nil {
			return domain.SmartListNode{}, err
		}
		out := domain.SmartListNode{Field: "tag_id", Op: op, Value: val}
		if n.IncludeChildTags != nil && !*n.IncludeChildTags {
			v := false
			out.IncludeChildTags = &v
		}
		return out, nil

	case "tag_status":
		if op != "eq" && op != "neq" {
			return domain.SmartListNode{}, fmt.Errorf("%w: tag_status supports eq or neq", domain.ErrInvalidInput)
		}
		s, ok := asTrimmedString(n.Value)
		if !ok {
			return domain.SmartListNode{}, fmt.Errorf("%w: tag_status requires formal or draft", domain.ErrInvalidInput)
		}
		s = strings.ToLower(s)
		if !domain.TagStatus(s).Valid() {
			return domain.SmartListNode{}, fmt.Errorf("%w: invalid tag_status %q", domain.ErrInvalidInput, s)
		}
		return domain.SmartListNode{Field: "tag_status", Op: op, Value: s}, nil

	case "inbox", "has_note", "has_tags", "meta.archived", "meta.is_invalid":
		if op != "eq" {
			return domain.SmartListNode{}, fmt.Errorf("%w: %s only supports eq", domain.ErrInvalidInput, field)
		}
		b, ok := coerceBool(n.Value)
		if !ok {
			return domain.SmartListNode{}, fmt.Errorf("%w: %s requires boolean value", domain.ErrInvalidInput, field)
		}
		return domain.SmartListNode{Field: field, Op: "eq", Value: b}, nil

	case "created_at", "updated_at", "source_created_at":
		if op == "within_days" {
			num, ok := coerceFiniteNumber(n.Value)
			if !ok || num <= 0 || num > 36500 {
				return domain.SmartListNode{}, fmt.Errorf("%w: %s within_days requires a number in 1..36500", domain.ErrInvalidInput, field)
			}
			return domain.SmartListNode{Field: field, Op: "within_days", Value: math.Round(num)}, nil
		}
		if op != "gt" && op != "gte" && op != "lt" && op != "lte" {
			return domain.SmartListNode{}, fmt.Errorf("%w: unsupported operator %q for %s", domain.ErrInvalidInput, op, field)
		}
		s, ok := asTrimmedString(n.Value)
		if !ok {
			return domain.SmartListNode{}, fmt.Errorf("%w: %s requires RFC3339 or YYYY-MM-DD timestamp", domain.ErrInvalidInput, field)
		}
		if err := validateTimestampString(s); err != nil {
			return domain.SmartListNode{}, err
		}
		return domain.SmartListNode{Field: field, Op: op, Value: s}, nil

	case "keyword":
		if op != "contains" && op != "eq" {
			return domain.SmartListNode{}, fmt.Errorf("%w: keyword only supports contains", domain.ErrInvalidInput)
		}
		s, ok := asTrimmedString(n.Value)
		if !ok || len(s) > 512 {
			return domain.SmartListNode{}, fmt.Errorf("%w: keyword must be 1..512 characters", domain.ErrInvalidInput)
		}
		return domain.SmartListNode{Field: "keyword", Op: "contains", Value: s}, nil

	case "meta.uploader":
		if op != "eq" && op != "neq" && op != "contains" {
			return domain.SmartListNode{}, fmt.Errorf("%w: meta.uploader supports eq, neq, or contains", domain.ErrInvalidInput)
		}
		s, ok := asTrimmedString(n.Value)
		if !ok || len(s) > 256 {
			return domain.SmartListNode{}, fmt.Errorf("%w: meta.uploader requires non-empty string", domain.ErrInvalidInput)
		}
		return domain.SmartListNode{Field: "meta.uploader", Op: op, Value: s}, nil

	case "meta.lang":
		switch op {
		case "eq", "neq", "contains":
			s, ok := asTrimmedString(n.Value)
			if !ok || len(s) > 128 {
				return domain.SmartListNode{}, fmt.Errorf("%w: meta.lang requires non-empty string", domain.ErrInvalidInput)
			}
			return domain.SmartListNode{Field: "meta.lang", Op: op, Value: s}, nil
		case "in":
			val, err := normalizeStringOrSlice("in", n.Value, false, "meta.lang")
			if err != nil {
				return domain.SmartListNode{}, err
			}
			return domain.SmartListNode{Field: "meta.lang", Op: "in", Value: val}, nil
		default:
			return domain.SmartListNode{}, fmt.Errorf("%w: meta.lang supports eq, neq, in, or contains", domain.ErrInvalidInput)
		}

	case "meta.stars", "meta.duration":
		if op != "eq" && op != "neq" && op != "gt" && op != "gte" && op != "lt" && op != "lte" {
			return domain.SmartListNode{}, fmt.Errorf("%w: unsupported operator %q for %s", domain.ErrInvalidInput, op, field)
		}
		num, ok := coerceFiniteNumber(n.Value)
		if !ok || (field == "meta.duration" && num < 0) {
			return domain.SmartListNode{}, fmt.Errorf("%w: %s requires a valid number", domain.ErrInvalidInput, field)
		}
		return domain.SmartListNode{Field: field, Op: op, Value: num}, nil

	default:
		if key, ok := strings.CutPrefix(field, "meta."); ok {
			if !validMetaKeyPattern.MatchString(key) {
				return domain.SmartListNode{}, fmt.Errorf("%w: invalid meta key %q", domain.ErrInvalidInput, key)
			}
			switch op {
			case "exists":
				b, ok := coerceBool(n.Value)
				if !ok {
					return domain.SmartListNode{}, fmt.Errorf("%w: meta.%s exists requires boolean", domain.ErrInvalidInput, key)
				}
				return domain.SmartListNode{Field: field, Op: "exists", Value: b}, nil
			case "gt", "gte", "lt", "lte":
				num, ok := coerceFiniteNumber(n.Value)
				if !ok {
					return domain.SmartListNode{}, fmt.Errorf("%w: meta.%s %s requires number", domain.ErrInvalidInput, key, op)
				}
				return domain.SmartListNode{Field: field, Op: op, Value: num}, nil
			case "contains":
				s, ok := asTrimmedString(n.Value)
				if !ok {
					return domain.SmartListNode{}, fmt.Errorf("%w: meta.%s contains requires string", domain.ErrInvalidInput, key)
				}
				return domain.SmartListNode{Field: field, Op: "contains", Value: s}, nil
			case "eq", "neq":
				if b, ok := n.Value.(bool); ok {
					return domain.SmartListNode{Field: field, Op: op, Value: b}, nil
				}
				if num, ok := coerceFiniteNumber(n.Value); ok {
					return domain.SmartListNode{Field: field, Op: op, Value: num}, nil
				}
				if s, ok := asTrimmedString(n.Value); ok {
					return domain.SmartListNode{Field: field, Op: op, Value: s}, nil
				}
				return domain.SmartListNode{}, fmt.Errorf("%w: meta.%s %s requires string, number, or boolean", domain.ErrInvalidInput, key, op)
			default:
				return domain.SmartListNode{}, fmt.Errorf("%w: unsupported operator %q for meta.%s", domain.ErrInvalidInput, op, key)
			}
		}
		return domain.SmartListNode{}, fmt.Errorf("%w: unsupported query field %q", domain.ErrInvalidInput, n.Field)
	}
}

func canonicalizeSmartListField(raw string) string {
	f := strings.ToLower(strings.TrimSpace(raw))
	switch f {
	case "folder":
		return "folder_id"
	case "tag":
		return "tag_id"
	case "channel":
		return "capture_channel"
	case "q", "text":
		return "keyword"
	case "created":
		return "created_at"
	case "updated":
		return "updated_at"
	case "source_created", "starred_at":
		return "source_created_at"
	case "uploader", "author":
		return "meta.uploader"
	case "lang", "language", "meta.language", "meta.primary_language":
		return "meta.lang"
	case "stars":
		return "meta.stars"
	case "duration":
		return "meta.duration"
	case "archived":
		return "meta.archived"
	case "is_invalid", "invalid":
		return "meta.is_invalid"
	default:
		return f
	}
}

func normalizeStringOrSlice(op string, raw any, lowercase bool, field string) (any, error) {
	switch op {
	case "eq", "neq":
		s, ok := asTrimmedString(raw)
		if !ok {
			return nil, fmt.Errorf("%w: %s requires a non-empty string", domain.ErrInvalidInput, field)
		}
		if lowercase {
			s = strings.ToLower(s)
		}
		return s, nil
	case "in":
		rawSlice := domain.ExtractStringSlice(raw)
		out := make([]string, 0, len(rawSlice))
		for _, elem := range rawSlice {
			s := strings.TrimSpace(elem)
			if s == "" {
				continue
			}
			if lowercase {
				s = strings.ToLower(s)
			}
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("%w: %s in requires at least one non-empty string", domain.ErrInvalidInput, field)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: unsupported operator %q for %s", domain.ErrInvalidInput, op, field)
	}
}

func asTrimmedString(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	return s, s != ""
}

func coerceBool(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		switch strings.ToLower(strings.TrimSpace(b)) {
		case "true", "1", "yes":
			return true, true
		case "false", "0", "no":
			return false, true
		}
	}
	return false, false
}

func coerceFiniteNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func validateTimestampString(s string) error {
	if _, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, s); err == nil {
		return nil
	}
	if _, err := time.Parse("2006-01-02", s); err == nil {
		return nil
	}
	return fmt.Errorf("%w: invalid timestamp %q (expected RFC3339 or YYYY-MM-DD)", domain.ErrInvalidInput, s)
}

// ---------- Human-Readable Query Expression Parser & Formatter ----------

type smartListRefResolver struct {
	foldersByID   map[string]domain.Folder
	folderPaths   map[string]string // id -> full path e.g. "技术/家庭网络"
	foldersByPath map[string]string // lower(path) -> id
	foldersByName map[string][]string
	tagsByID      map[string]domain.Tag
	tagsByKey     map[string]string // lower(name_en/name_zh/alias) -> id
}

func newSmartListRefResolver(folders []domain.Folder, tags []domain.Tag) smartListRefResolver {
	r := smartListRefResolver{
		foldersByID:   make(map[string]domain.Folder, len(folders)),
		folderPaths:   make(map[string]string, len(folders)),
		foldersByPath: make(map[string]string, len(folders)),
		foldersByName: make(map[string][]string, len(folders)),
		tagsByID:      make(map[string]domain.Tag, len(tags)),
		tagsByKey:     make(map[string]string, len(tags)*3),
	}
	for _, f := range folders {
		r.foldersByID[f.ID] = f
		lowName := strings.ToLower(strings.TrimSpace(f.Name))
		r.foldersByName[lowName] = append(r.foldersByName[lowName], f.ID)
	}
	for _, f := range folders {
		path := computeFolderPath(f.ID, r.foldersByID)
		r.folderPaths[f.ID] = path
		r.foldersByPath[strings.ToLower(path)] = f.ID
	}
	for _, t := range tags {
		r.tagsByID[t.ID] = t
	}
	// Populate name_en first, then aliases, then name_zh so canonical names take priority.
	for _, t := range tags {
		if k := strings.ToLower(strings.TrimSpace(t.NameEN)); k != "" {
			r.tagsByKey[k] = t.ID
		}
	}
	for _, t := range tags {
		for _, a := range t.Aliases {
			if k := strings.ToLower(strings.TrimSpace(a)); k != "" {
				if _, exists := r.tagsByKey[k]; !exists {
					r.tagsByKey[k] = t.ID
				}
			}
		}
	}
	for _, t := range tags {
		if k := strings.ToLower(strings.TrimSpace(t.NameZH)); k != "" {
			if _, exists := r.tagsByKey[k]; !exists {
				r.tagsByKey[k] = t.ID
			}
		}
	}
	return r
}

func computeFolderPath(id string, byID map[string]domain.Folder) string {
	var parts []string
	seen := make(map[string]struct{})
	cur := id
	for cur != "" {
		if _, dup := seen[cur]; dup {
			break
		}
		seen[cur] = struct{}{}
		f, ok := byID[cur]
		if !ok {
			break
		}
		parts = append(parts, f.Name)
		if f.ParentID == nil {
			break
		}
		cur = *f.ParentID
	}
	slices.Reverse(parts)
	return strings.Join(parts, "/")
}

func (r smartListRefResolver) resolveFolder(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%w: folder reference is empty", domain.ErrInvalidInput)
	}
	if _, ok := r.foldersByID[s]; ok {
		return s, nil
	}
	low := strings.ToLower(strings.Trim(s, "/"))
	if id, ok := r.foldersByPath[low]; ok {
		return id, nil
	}
	if matches := r.foldersByName[low]; len(matches) == 1 {
		return matches[0], nil
	} else if len(matches) > 1 {
		return "", fmt.Errorf("%w: ambiguous folder name %q; use full path (e.g. Parent/Child) or folder ID", domain.ErrInvalidInput, raw)
	}
	return "", fmt.Errorf("%w: folder %q not found", domain.ErrNotFound, raw)
}

func (r smartListRefResolver) resolveTag(raw string) (string, error) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if s == "" {
		return "", fmt.Errorf("%w: tag reference is empty", domain.ErrInvalidInput)
	}
	if _, ok := r.tagsByID[s]; ok {
		return s, nil
	}
	if id, ok := r.tagsByKey[strings.ToLower(s)]; ok {
		return id, nil
	}
	return "", fmt.Errorf("%w: tag %q not found", domain.ErrNotFound, raw)
}

// ParseSmartListQueryExpression parses a human-friendly SmartList query expression such as
// `platform=bilibili AND kind=video AND tag=tech/soft-router AND duration<600 AND NOT archived=true`
// into a canonical ID-bound SmartListNode.
func ParseSmartListQueryExpression(expr string, folders []domain.Folder, tags []domain.Tag) (domain.SmartListNode, error) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return domain.SmartListNode{}, nil
	}
	tokens, err := tokenizeQueryExpr(trimmed)
	if err != nil {
		return domain.SmartListNode{}, err
	}
	if len(tokens) == 0 {
		return domain.SmartListNode{}, nil
	}
	p := &queryExprParser{
		tokens:   tokens,
		resolver: newSmartListRefResolver(folders, tags),
	}
	node, err := p.parseOr()
	if err != nil {
		return domain.SmartListNode{}, err
	}
	if p.pos < len(p.tokens) {
		return domain.SmartListNode{}, fmt.Errorf("%w: unexpected token %q in query expression", domain.ErrInvalidInput, p.tokens[p.pos].text)
	}
	norm, _, err := ValidateAndNormalizeSmartListNode(node)
	if err != nil {
		return domain.SmartListNode{}, err
	}
	return norm, nil
}

type queryTokenKind int

const (
	tokWord queryTokenKind = iota
	tokQuoted
	tokLParen
	tokRParen
	tokOp // =, !=, >=, <=, >, <, ~, :
)

type queryToken struct {
	kind queryTokenKind
	text string
}

func tokenizeQueryExpr(s string) ([]queryToken, error) {
	var tokens []queryToken
	runes := []rune(s)
	i := 0
	for i < len(runes) {
		r := runes[i]
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			i++
			continue
		}
		if r == '(' {
			tokens = append(tokens, queryToken{kind: tokLParen, text: "("})
			i++
			continue
		}
		if r == ')' {
			tokens = append(tokens, queryToken{kind: tokRParen, text: ")"})
			i++
			continue
		}
		if r == '"' || r == '\'' {
			quote := r
			i++
			var buf strings.Builder
			closed := false
			for i < len(runes) {
				if runes[i] == '\\' && i+1 < len(runes) {
					buf.WriteRune(runes[i+1])
					i += 2
					continue
				}
				if runes[i] == quote {
					i++
					closed = true
					break
				}
				buf.WriteRune(runes[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("%w: unterminated quoted string in query expression", domain.ErrInvalidInput)
			}
			tokens = append(tokens, queryToken{kind: tokQuoted, text: buf.String()})
			continue
		}
		// Two-character comparison operators.
		if i+1 < len(runes) {
			two := string(runes[i : i+2])
			if two == "!=" || two == ">=" || two == "<=" {
				tokens = append(tokens, queryToken{kind: tokOp, text: two})
				i += 2
				continue
			}
		}
		if r == '=' || r == '>' || r == '<' || r == '~' {
			tokens = append(tokens, queryToken{kind: tokOp, text: string(r)})
			i++
			continue
		}
		// Scan a word token (may contain ':', '/', '.', '-', '_', '#', CJK, etc.).
		// Stop before whitespace, parens, quotes, or comparison operators (=, !=, <, >, ~).
		start := i
		for i < len(runes) {
			c := runes[i]
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '(' || c == ')' || c == '"' || c == '\'' ||
				c == '=' || c == '>' || c == '<' || c == '~' {
				break
			}
			if c == '!' && i+1 < len(runes) && runes[i+1] == '=' {
				break
			}
			i++
		}
		word := string(runes[start:i])
		if word == "" {
			return nil, fmt.Errorf("%w: unexpected character %q in query expression", domain.ErrInvalidInput, string(r))
		}
		tokens = append(tokens, queryToken{kind: tokWord, text: word})
	}
	return tokens, nil
}

type queryExprParser struct {
	tokens   []queryToken
	pos      int
	resolver smartListRefResolver
}

func (p *queryExprParser) peek() (queryToken, bool) {
	if p.pos >= len(p.tokens) {
		return queryToken{}, false
	}
	return p.tokens[p.pos], true
}

func (p *queryExprParser) next() queryToken {
	tok := p.tokens[p.pos]
	p.pos++
	return tok
}

func (p *queryExprParser) parseOr() (domain.SmartListNode, error) {
	left, err := p.parseAnd()
	if err != nil {
		return domain.SmartListNode{}, err
	}
	parts := []*domain.SmartListNode{&left}
	for {
		tok, ok := p.peek()
		if !ok || tok.kind != tokWord || !strings.EqualFold(tok.text, "OR") {
			break
		}
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return domain.SmartListNode{}, err
		}
		parts = append(parts, &right)
	}
	if len(parts) == 1 {
		return *parts[0], nil
	}
	return domain.SmartListNode{Or: parts}, nil
}

func (p *queryExprParser) parseAnd() (domain.SmartListNode, error) {
	left, err := p.parseUnary()
	if err != nil {
		return domain.SmartListNode{}, err
	}
	parts := []*domain.SmartListNode{&left}
	for {
		tok, ok := p.peek()
		if !ok || tok.kind == tokRParen {
			break
		}
		if tok.kind == tokWord && strings.EqualFold(tok.text, "OR") {
			break
		}
		if tok.kind == tokWord && strings.EqualFold(tok.text, "AND") {
			p.next()
		}
		right, err := p.parseUnary()
		if err != nil {
			return domain.SmartListNode{}, err
		}
		parts = append(parts, &right)
	}
	if len(parts) == 1 {
		return *parts[0], nil
	}
	return domain.SmartListNode{And: parts}, nil
}

func (p *queryExprParser) parseUnary() (domain.SmartListNode, error) {
	tok, ok := p.peek()
	if !ok {
		return domain.SmartListNode{}, fmt.Errorf("%w: unexpected end of query expression", domain.ErrInvalidInput)
	}
	if tok.kind == tokWord && strings.EqualFold(tok.text, "NOT") {
		p.next()
		child, err := p.parseUnary()
		if err != nil {
			return domain.SmartListNode{}, err
		}
		return domain.SmartListNode{Not: &child}, nil
	}
	if tok.kind == tokWord && strings.HasPrefix(tok.text, "-") && len(tok.text) > 1 {
		// Negated shorthand like -has:note or -archived=true
		p.tokens[p.pos].text = strings.TrimPrefix(tok.text, "-")
		child, err := p.parsePrimary()
		if err != nil {
			return domain.SmartListNode{}, err
		}
		return domain.SmartListNode{Not: &child}, nil
	}
	return p.parsePrimary()
}

func (p *queryExprParser) parsePrimary() (domain.SmartListNode, error) {
	tok, ok := p.peek()
	if !ok {
		return domain.SmartListNode{}, fmt.Errorf("%w: unexpected end of query expression", domain.ErrInvalidInput)
	}
	if tok.kind == tokLParen {
		p.next()
		inner, err := p.parseOr()
		if err != nil {
			return domain.SmartListNode{}, err
		}
		closeTok, ok := p.peek()
		if !ok || closeTok.kind != tokRParen {
			return domain.SmartListNode{}, fmt.Errorf("%w: missing closing ')' in query expression", domain.ErrInvalidInput)
		}
		p.next()
		return inner, nil
	}
	if tok.kind == tokQuoted {
		p.next()
		return domain.SmartListNode{Field: "keyword", Op: "contains", Value: tok.text}, nil
	}
	if tok.kind != tokWord {
		return domain.SmartListNode{}, fmt.Errorf("%w: unexpected token %q in query expression", domain.ErrInvalidInput, tok.text)
	}

	p.next()

	// Check for `field op value` where op is one of =, !=, >, >=, <, <=, ~.
	if nextTok, hasNext := p.peek(); hasNext && nextTok.kind == tokOp {
		p.next()
		valTok, hasVal := p.peek()
		if !hasVal || (valTok.kind != tokWord && valTok.kind != tokQuoted) {
			return domain.SmartListNode{}, fmt.Errorf("%w: missing value after %s%s", domain.ErrInvalidInput, tok.text, nextTok.text)
		}
		p.next()
		return p.buildParsedPredicate(tok.text, nextTok.text, valTok.text)
	}

	// Check colon shorthand inside word: has:note, has:tags, is:inbox, platform:bilibili, tag:tech/soft-router, etc.
	if left, right, hasColon := strings.Cut(tok.text, ":"); hasColon && right != "" {
		lowLeft := strings.ToLower(left)
		lowRight := strings.ToLower(right)
		switch {
		case lowLeft == "has" && lowRight == "note":
			return domain.SmartListNode{Field: "has_note", Op: "eq", Value: true}, nil
		case lowLeft == "has" && (lowRight == "tags" || lowRight == "tag"):
			return domain.SmartListNode{Field: "has_tags", Op: "eq", Value: true}, nil
		case lowLeft == "is" && lowRight == "inbox":
			return domain.SmartListNode{Field: "inbox", Op: "eq", Value: true}, nil
		case lowLeft == "is" && lowRight == "archived":
			return domain.SmartListNode{Field: "meta.archived", Op: "eq", Value: true}, nil
		case lowLeft == "is" && lowRight == "invalid":
			return domain.SmartListNode{Field: "meta.is_invalid", Op: "eq", Value: true}, nil
		case isKnownExpressionField(lowLeft):
			return p.buildParsedPredicate(left, "=", right)
		}
	}

	// Otherwise treat as a bare metadata keyword search term.
	return domain.SmartListNode{Field: "keyword", Op: "contains", Value: tok.text}, nil
}

func isKnownExpressionField(f string) bool {
	switch f {
	case "platform", "kind", "folder", "folder_id", "inbox", "tag", "tag_id", "tag_status",
		"has_note", "has_tags", "channel", "capture_channel", "q", "keyword",
		"created", "created_at", "updated", "updated_at", "source_created", "source_created_at", "starred_at",
		"uploader", "author", "lang", "language", "stars", "duration", "archived", "is_invalid", "invalid":
		return true
	default:
		return strings.HasPrefix(f, "meta.")
	}
}

func (p *queryExprParser) buildParsedPredicate(rawField, rawOp, rawVal string) (domain.SmartListNode, error) {
	field := canonicalizeSmartListField(rawField)
	op := mapExprOp(rawOp)

	switch field {
	case "folder_id":
		if op != "eq" && op != "neq" {
			return domain.SmartListNode{}, fmt.Errorf("%w: folder only supports = or !=", domain.ErrInvalidInput)
		}
		id, err := p.resolver.resolveFolder(rawVal)
		if err != nil {
			return domain.SmartListNode{}, err
		}
		return domain.SmartListNode{Field: "folder_id", Op: op, Value: id}, nil

	case "tag_id":
		if op != "eq" && op != "neq" {
			return domain.SmartListNode{}, fmt.Errorf("%w: tag only supports = or !=", domain.ErrInvalidInput)
		}
		id, err := p.resolver.resolveTag(rawVal)
		if err != nil {
			return domain.SmartListNode{}, err
		}
		return domain.SmartListNode{Field: "tag_id", Op: op, Value: id}, nil

	case "created_at", "updated_at", "source_created_at":
		// Support shorthand like created_at=30d or created_at:7d -> within_days.
		lowVal := strings.ToLower(strings.TrimSpace(rawVal))
		if op == "eq" && strings.HasSuffix(lowVal, "d") {
			if days, err := strconv.Atoi(strings.TrimSuffix(lowVal, "d")); err == nil && days > 0 {
				return domain.SmartListNode{Field: field, Op: "within_days", Value: float64(days)}, nil
			}
		}
		return domain.SmartListNode{Field: field, Op: op, Value: rawVal}, nil

	case "keyword":
		if op == "eq" {
			op = "contains"
		}
		return domain.SmartListNode{Field: "keyword", Op: op, Value: rawVal}, nil

	case "inbox", "has_note", "has_tags", "meta.archived", "meta.is_invalid":
		b, ok := coerceBool(rawVal)
		if !ok {
			return domain.SmartListNode{}, fmt.Errorf("%w: %s expects true or false", domain.ErrInvalidInput, rawField)
		}
		if op == "neq" {
			b = !b
			op = "eq"
		}
		return domain.SmartListNode{Field: field, Op: op, Value: b}, nil

	case "meta.stars", "meta.duration":
		num, err := strconv.ParseFloat(strings.TrimSpace(rawVal), 64)
		if err != nil {
			return domain.SmartListNode{}, fmt.Errorf("%w: %s expects numeric value, got %q", domain.ErrInvalidInput, rawField, rawVal)
		}
		return domain.SmartListNode{Field: field, Op: op, Value: num}, nil

	default:
		return domain.SmartListNode{Field: field, Op: op, Value: rawVal}, nil
	}
}

func mapExprOp(op string) string {
	switch op {
	case "=":
		return "eq"
	case "!=":
		return "neq"
	case ">":
		return "gt"
	case ">=":
		return "gte"
	case "<":
		return "lt"
	case "<=":
		return "lte"
	case "~":
		return "contains"
	default:
		return op
	}
}

// FormatSmartListQuery renders a SmartListNode into a clean, human-readable query expression,
// resolving folder_id and tag_id references against current Folders and Tags.
func FormatSmartListQuery(node *domain.SmartListNode, folders []domain.Folder, tags []domain.Tag) string {
	if node == nil || node.IsEmpty() {
		return ""
	}
	res := newSmartListRefResolver(folders, tags)
	return formatASTNode(node, res, false)
}

func formatASTNode(n *domain.SmartListNode, res smartListRefResolver, wrapGroup bool) string {
	if n == nil || n.IsEmpty() {
		return ""
	}
	if len(n.And) > 0 {
		parts := make([]string, 0, len(n.And))
		for _, c := range n.And {
			parts = append(parts, formatASTNode(c, res, len(c.Or) > 0))
		}
		joined := strings.Join(parts, " AND ")
		if wrapGroup {
			return "(" + joined + ")"
		}
		return joined
	}
	if len(n.Or) > 0 {
		parts := make([]string, 0, len(n.Or))
		for _, c := range n.Or {
			parts = append(parts, formatASTNode(c, res, len(c.And) > 0))
		}
		joined := strings.Join(parts, " OR ")
		if wrapGroup {
			return "(" + joined + ")"
		}
		return joined
	}
	if n.Not != nil {
		inner := formatASTNode(n.Not, res, len(n.Not.And) > 0 || len(n.Not.Or) > 0)
		return "NOT " + inner
	}

	field := n.Field
	op := n.Op
	switch field {
	case "has_note":
		if b, ok := coerceBool(n.Value); ok {
			if b {
				return "has:note"
			}
			return "has_note=false"
		}
	case "has_tags":
		if b, ok := coerceBool(n.Value); ok {
			if b {
				return "has:tags"
			}
			return "has_tags=false"
		}
	case "inbox":
		if b, ok := coerceBool(n.Value); ok {
			if b {
				return "is:inbox"
			}
			return "inbox=false"
		}
	case "folder_id":
		vals := domain.ExtractStringSlice(n.Value)
		labels := make([]string, 0, len(vals))
		for _, id := range vals {
			if path, ok := res.folderPaths[id]; ok && path != "" {
				labels = append(labels, quoteExprValue(path))
			} else {
				labels = append(labels, quoteExprValue(id))
			}
		}
		if op == "in" && len(labels) > 1 {
			parts := make([]string, 0, len(labels))
			for _, lbl := range labels {
				parts = append(parts, "folder="+lbl)
			}
			return "(" + strings.Join(parts, " OR ") + ")"
		}
		if len(labels) > 0 {
			return "folder" + formatExprOp(op) + labels[0]
		}
	case "tag_id":
		vals := domain.ExtractStringSlice(n.Value)
		labels := make([]string, 0, len(vals))
		for _, id := range vals {
			if t, ok := res.tagsByID[id]; ok && t.NameEN != "" {
				labels = append(labels, quoteExprValue(t.NameEN))
			} else {
				labels = append(labels, quoteExprValue(id))
			}
		}
		if op == "in" && len(labels) > 1 {
			parts := make([]string, 0, len(labels))
			for _, lbl := range labels {
				parts = append(parts, "tag="+lbl)
			}
			return "(" + strings.Join(parts, " OR ") + ")"
		}
		if len(labels) > 0 {
			return "tag" + formatExprOp(op) + labels[0]
		}
	case "keyword":
		if s, ok := n.Value.(string); ok {
			return "q=" + quoteExprValue(s)
		}
	case "created_at", "updated_at", "source_created_at":
		if op == "within_days" {
			if num, ok := coerceFiniteNumber(n.Value); ok {
				return fmt.Sprintf("%s=%dd", field, int(num))
			}
		}
	}

	displayField := strings.TrimPrefix(field, "meta.")
	if !isShortMetaDisplay(field) {
		displayField = field
	}
	if op == "in" {
		vals := domain.ExtractStringSlice(n.Value)
		if len(vals) > 1 {
			parts := make([]string, 0, len(vals))
			for _, v := range vals {
				parts = append(parts, displayField+"="+quoteExprValue(v))
			}
			return "(" + strings.Join(parts, " OR ") + ")"
		}
		if len(vals) == 1 {
			return displayField + "=" + quoteExprValue(vals[0])
		}
	}
	return displayField + formatExprOp(op) + formatExprScalar(n.Value)
}

func isShortMetaDisplay(field string) bool {
	switch field {
	case "meta.uploader", "meta.lang", "meta.stars", "meta.duration", "meta.archived", "meta.is_invalid":
		return true
	default:
		return false
	}
}

func formatExprOp(op string) string {
	switch op {
	case "eq", "":
		return "="
	case "neq":
		return "!="
	case "gt":
		return ">"
	case "gte":
		return ">="
	case "lt":
		return "<"
	case "lte":
		return "<="
	case "contains":
		return "~"
	default:
		return "="
	}
}

func formatExprScalar(v any) string {
	switch typed := v.(type) {
	case string:
		return quoteExprValue(typed)
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return quoteExprValue(fmt.Sprint(v))
	}
}

func quoteExprValue(s string) string {
	if s == "" {
		return `""`
	}
	needsQuote := strings.ContainsAny(s, " \t\n()\"'=<>!~")
	if !needsQuote {
		return s
	}
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}
