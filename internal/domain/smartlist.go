package domain

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// SmartListViewMode controls the default presentation layout for a SmartList.
type SmartListViewMode string

const (
	ViewModeList  SmartListViewMode = "list"
	ViewModeCard  SmartListViewMode = "card"
	ViewModeTable SmartListViewMode = "table"
)

func (m SmartListViewMode) Valid() bool {
	switch m {
	case ViewModeList, ViewModeCard, ViewModeTable:
		return true
	default:
		return false
	}
}

// ValidSmartListSortBy reports whether sortBy is a supported SmartList sort field.
func ValidSmartListSortBy(sortBy string) bool {
	switch sortBy {
	case "created_at", "updated_at", "source_created_at", "title", "stars", "duration":
		return true
	default:
		return false
	}
}

// SmartListNode is the recursive boolean query AST persisted in smartlists.query_ast_json.
// An empty node (no group and empty Field) matches all active Items.
// Otherwise exactly one of And, Or, Not, or a leaf Predicate (Field + Op + Value) is active.
type SmartListNode struct {
	And []*SmartListNode `json:"and,omitempty"`
	Or  []*SmartListNode `json:"or,omitempty"`
	Not *SmartListNode   `json:"not,omitempty"`

	Field string `json:"field,omitempty"`
	Op    string `json:"op,omitempty"`
	Value any    `json:"value,omitempty"`

	IncludeSubfolders *bool `json:"include_subfolders,omitempty"`
	IncludeChildTags  *bool `json:"include_child_tags,omitempty"`
}

// IsEmpty reports whether the AST node has no constraints (matches all active Items).
func (n *SmartListNode) IsEmpty() bool {
	if n == nil {
		return true
	}
	return len(n.And) == 0 && len(n.Or) == 0 && n.Not == nil && strings.TrimSpace(n.Field) == ""
}

// Clone returns a deep copy of the AST node.
func (n *SmartListNode) Clone() *SmartListNode {
	if n == nil {
		return nil
	}
	cp := &SmartListNode{
		Field: n.Field,
		Op:    n.Op,
		Value: cloneASTValue(n.Value),
	}
	if n.IncludeSubfolders != nil {
		v := *n.IncludeSubfolders
		cp.IncludeSubfolders = &v
	}
	if n.IncludeChildTags != nil {
		v := *n.IncludeChildTags
		cp.IncludeChildTags = &v
	}
	if len(n.And) > 0 {
		cp.And = make([]*SmartListNode, len(n.And))
		for i, c := range n.And {
			cp.And[i] = c.Clone()
		}
	}
	if len(n.Or) > 0 {
		cp.Or = make([]*SmartListNode, len(n.Or))
		for i, c := range n.Or {
			cp.Or[i] = c.Clone()
		}
	}
	if n.Not != nil {
		cp.Not = n.Not.Clone()
	}
	return cp
}

func cloneASTValue(v any) any {
	switch typed := v.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]any, len(typed))
		copy(out, typed)
		return out
	default:
		return v
	}
}

// CombineSmartListNodes combines one or more AST nodes with logical AND,
// flattening top-level AND lists and skipping empty nodes.
func CombineSmartListNodes(nodes ...*SmartListNode) SmartListNode {
	parts := make([]*SmartListNode, 0, len(nodes))
	for _, n := range nodes {
		if n == nil || n.IsEmpty() {
			continue
		}
		if len(n.And) > 0 {
			for _, child := range n.And {
				if child != nil && !child.IsEmpty() {
					parts = append(parts, child.Clone())
				}
			}
			continue
		}
		parts = append(parts, n.Clone())
	}
	switch len(parts) {
	case 0:
		return SmartListNode{}
	case 1:
		return *parts[0]
	default:
		return SmartListNode{And: parts}
	}
}

// InferSmartListViewMode derives the default display layout from an effective AST:
// kind=video -> card, kind=repo -> table, everything else -> list.
func InferSmartListViewMode(effective *SmartListNode) SmartListViewMode {
	if effective == nil || effective.IsEmpty() {
		return ViewModeList
	}
	kinds := collectTopLevelPositiveKinds(effective)
	if len(kinds) == 1 {
		switch ItemKind(kinds[0]) {
		case KindVideo:
			return ViewModeCard
		case KindRepo:
			return ViewModeTable
		}
	}
	return ViewModeList
}

func collectTopLevelPositiveKinds(node *SmartListNode) []string {
	if node == nil || node.IsEmpty() {
		return nil
	}
	if len(node.And) > 0 {
		var resolved []string
		for _, child := range node.And {
			sub := collectTopLevelPositiveKinds(child)
			if len(sub) == 0 {
				continue
			}
			if len(resolved) == 0 {
				resolved = sub
				continue
			}
			// Intersect allowed kinds across AND clauses.
			inter := make([]string, 0, len(resolved))
			for _, k := range resolved {
				if slices.Contains(sub, k) {
					inter = append(inter, k)
				}
			}
			resolved = inter
		}
		return resolved
	}
	if node.Field == "kind" {
		switch node.Op {
		case "eq", "":
			if s, ok := node.Value.(string); ok && s != "" {
				return []string{strings.ToLower(s)}
			}
		case "in":
			vals := ExtractStringSlice(node.Value)
			if len(vals) > 0 {
				out := make([]string, 0, len(vals))
				for _, v := range vals {
					low := strings.ToLower(strings.TrimSpace(v))
					if low != "" && !slices.Contains(out, low) {
						out = append(out, low)
					}
				}
				return out
			}
		}
	}
	return nil
}

// CollectSmartListPositiveKeywords extracts all positive (non-negated) keyword search strings
// from an AST so the highlight engine can produce field-level match snippets.
func CollectSmartListPositiveKeywords(node *SmartListNode) []string {
	var out []string
	var walk func(n *SmartListNode, negated bool)
	walk = func(n *SmartListNode, negated bool) {
		if n == nil || n.IsEmpty() {
			return
		}
		if len(n.And) > 0 {
			for _, c := range n.And {
				walk(c, negated)
			}
			return
		}
		if len(n.Or) > 0 {
			for _, c := range n.Or {
				walk(c, negated)
			}
			return
		}
		if n.Not != nil {
			walk(n.Not, !negated)
			return
		}
		if !negated && n.Field == "keyword" {
			if s, ok := n.Value.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
	}
	walk(node, false)
	return out
}

// CollectSmartListReferencedIDs extracts unique Folder IDs and Tag IDs referenced anywhere in an AST.
func CollectSmartListReferencedIDs(node *SmartListNode) (folderIDs []string, tagIDs []string) {
	seenFolders := make(map[string]struct{})
	seenTags := make(map[string]struct{})
	var walk func(n *SmartListNode)
	walk = func(n *SmartListNode) {
		if n == nil || n.IsEmpty() {
			return
		}
		for _, c := range n.And {
			walk(c)
		}
		for _, c := range n.Or {
			walk(c)
		}
		if n.Not != nil {
			walk(n.Not)
		}
		switch n.Field {
		case "folder_id":
			for _, id := range ExtractStringSlice(n.Value) {
				if id != "" {
					if _, dup := seenFolders[id]; !dup {
						seenFolders[id] = struct{}{}
						folderIDs = append(folderIDs, id)
					}
				}
			}
		case "tag_id":
			for _, id := range ExtractStringSlice(n.Value) {
				if id != "" {
					if _, dup := seenTags[id]; !dup {
						seenTags[id] = struct{}{}
						tagIDs = append(tagIDs, id)
					}
				}
			}
		}
	}
	walk(node)
	return folderIDs, tagIDs
}

// RewriteSmartListASTID rewrites references to oldID -> newID inside a persisted SmartList query_ast_json.
// For canonical SmartListNode payloads, only predicates whose Field matches fieldName ("folder_id" or "tag_id")
// are updated (with array deduplication). For legacy/non-canonical JSON payloads (e.g. minimal fixtures),
// it falls back to exact JSON string literal replacement so existing snapshots/merges stay intact.
func RewriteSmartListASTID(rawJSON, fieldName, oldID, newID string) (string, bool) {
	if oldID == "" || newID == "" || oldID == newID {
		return rawJSON, false
	}
	needle := `"` + oldID + `"`
	if !strings.Contains(rawJSON, needle) {
		return rawJSON, false
	}

	var node SmartListNode
	if err := json.Unmarshal([]byte(rawJSON), &node); err == nil && !node.IsEmpty() {
		changed := rewriteNodeID(&node, fieldName, oldID, newID)
		if !changed {
			return rawJSON, false
		}
		encoded, err := json.Marshal(node)
		if err != nil {
			return rawJSON, false
		}
		return string(encoded), true
	}

	// Fallback for non-canonical raw JSON payloads.
	updated := strings.ReplaceAll(rawJSON, needle, `"`+newID+`"`)
	return updated, updated != rawJSON
}

func rewriteNodeID(n *SmartListNode, fieldName, oldID, newID string) bool {
	if n == nil {
		return false
	}
	changed := false
	for _, c := range n.And {
		if rewriteNodeID(c, fieldName, oldID, newID) {
			changed = true
		}
	}
	for _, c := range n.Or {
		if rewriteNodeID(c, fieldName, oldID, newID) {
			changed = true
		}
	}
	if n.Not != nil && rewriteNodeID(n.Not, fieldName, oldID, newID) {
		changed = true
	}
	if n.Field != fieldName {
		return changed
	}
	switch typed := n.Value.(type) {
	case string:
		if typed == oldID {
			n.Value = newID
			return true
		}
	case []string:
		var out []string
		seen := make(map[string]struct{}, len(typed))
		localChanged := false
		for _, v := range typed {
			if v == oldID {
				v = newID
				localChanged = true
			}
			if _, dup := seen[v]; !dup {
				seen[v] = struct{}{}
				out = append(out, v)
			}
		}
		if localChanged {
			n.Value = out
			return true
		}
	case []any:
		out := make([]any, 0, len(typed))
		seen := make(map[string]struct{}, len(typed))
		localChanged := false
		for _, elem := range typed {
			if s, ok := elem.(string); ok {
				if s == oldID {
					s = newID
					localChanged = true
				}
				if _, dup := seen[s]; !dup {
					seen[s] = struct{}{}
					out = append(out, s)
				}
			} else {
				out = append(out, elem)
			}
		}
		if localChanged {
			n.Value = out
			return true
		}
	}
	return changed
}

// ExtractStringSlice converts a string, []string, or []any of strings into a []string slice.
func ExtractStringSlice(v any) []string {
	switch typed := v.(type) {
	case string:
		return []string{typed}
	case []string:
		return append([]string(nil), typed...)
	case []any:
		out := make([]string, 0, len(typed))
		for _, elem := range typed {
			if s, ok := elem.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// SmartList is a 100% stateless saved query view with parent-child nesting and layout preferences.
type SmartList struct {
	ID           string
	ParentID     *string
	Name         string
	Icon         string
	QueryAST     SmartListNode
	QueryASTJSON string
	ViewMode     SmartListViewMode
	SortBy       string
	SortDir      string
	SortOrder    int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// SmartListSummary enriches a SmartList with its inherited effective query, human-readable text,
// live active item count, and any dangling Folder/Tag references (if deleted outside merge).
type SmartListSummary struct {
	SmartList
	EffectiveQueryAST SmartListNode
	QueryText         string
	EffectiveText     string
	ItemCount         int64
	MissingFolderIDs  []string
	MissingTagIDs     []string
}

// SmartListTreeNode is a recursive node in the sidebar SmartList hierarchy.
type SmartListTreeNode struct {
	SmartListSummary
	Children []SmartListTreeNode
}

// SmartListTreeResponse bundles the flat and nested SmartList hierarchy.
type SmartListTreeResponse struct {
	SmartLists []SmartListSummary
	Tree       []SmartListTreeNode
}

// SmartListQueryOptions controls ad-hoc search layering, sort overrides, and pagination
// when executing a SmartList query.
type SmartListQueryOptions struct {
	ExtraQuery string
	SortBy     string
	SortDir    string
	Limit      int
	Offset     int
}

// SmartListPreviewResult holds the stateless evaluation result for a draft SmartList query.
type SmartListPreviewResult struct {
	QueryAST          SmartListNode
	EffectiveQueryAST SmartListNode
	QueryText         string
	EffectiveText     string
	InferredViewMode  SmartListViewMode
	Items             []Item
	Total             int64
	Limit             int
	Offset            int
}

// SmartListItemsResult bundles a resolved SmartList summary and its paginated matched Items.
type SmartListItemsResult struct {
	SmartList SmartListSummary
	Items     []Item
	Total     int64
	Limit     int
	Offset    int
}
