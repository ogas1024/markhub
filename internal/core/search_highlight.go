package core

import (
	"slices"
	"strings"
	"unicode"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	snippetLeadRunes = 28
	snippetMaxRunes  = 110
)

// ComputeSearchMatches builds field-level highlight snippets and exact rune ranges for a single Item
// against the user's whitespace-separated search query (architecture.md §3.3 / F-SEARCH-2).
func ComputeSearchMatches(item domain.Item, rawQuery string) []domain.SearchMatch {
	terms := parseHighlightTerms(rawQuery)
	if len(terms) == 0 {
		return nil
	}

	matches := make([]domain.SearchMatch, 0, 4)

	// 1. Title (and OriginalTitle when distinct)
	if m, ok := buildTextFieldMatch("title", item.Title, terms); ok {
		matches = append(matches, m)
	} else if item.OriginalTitle != "" && item.OriginalTitle != item.Title {
		if m, ok := buildTextFieldMatch("title", item.OriginalTitle, terms); ok {
			matches = append(matches, m)
		}
	}

	// 2. Bilingual Tags (name_en / name_zh -> "tags"; alias-only -> "tag_alias")
	matches = append(matches, buildTagMatches(item.Tags, terms)...)

	// 3. Personal Note
	if m, ok := buildTextFieldMatch("note", item.Note, terms); ok {
		matches = append(matches, m)
	}

	// 4. Keywords
	if m, ok := buildTextFieldMatch("keywords", item.Keywords, terms); ok {
		matches = append(matches, m)
	}

	// 5. GitHub truncated README & other platform metadata
	meta := domain.ExtractSearchableMeta(item.MetaJSON)
	if m, ok := buildTextFieldMatch("readme", meta.Readme, terms); ok {
		matches = append(matches, m)
	}

	// 6. AI Chinese summary
	if m, ok := buildTextFieldMatch("ai_summary", item.AISummary, terms); ok {
		matches = append(matches, m)
	}

	// 7. Other searchable metadata (uploader/author/description/language/topics)
	if m, ok := buildTextFieldMatch("meta", meta.MetaSummaryText(), terms); ok {
		matches = append(matches, m)
	}

	// 8. URL
	if m, ok := buildTextFieldMatch("url", item.URL, terms); ok {
		matches = append(matches, m)
	}

	return matches
}

func buildTagMatches(tags []domain.Tag, terms [][]rune) []domain.SearchMatch {
	if len(tags) == 0 {
		return nil
	}
	var out []domain.SearchMatch
	for _, t := range tags {
		directLabel := formatTagLabel(t)
		directHit := hasAnyTermMatch([]rune(directLabel), terms)

		var matchedAliases []string
		for _, alias := range t.Aliases {
			if hasAnyTermMatch([]rune(alias), terms) {
				matchedAliases = append(matchedAliases, alias)
			}
		}

		if directHit {
			snippet := directLabel
			if len(matchedAliases) > 0 {
				snippet += " [" + strings.Join(matchedAliases, ", ") + "]"
			}
			ranges := findAllRuneRanges([]rune(snippet), terms)
			out = append(out, domain.SearchMatch{
				Field:   "tags",
				Snippet: snippet,
				Ranges:  ranges,
			})
			continue
		}
		if len(matchedAliases) > 0 {
			snippet := directLabel + " [" + strings.Join(matchedAliases, ", ") + "]"
			ranges := findAllRuneRanges([]rune(snippet), terms)
			out = append(out, domain.SearchMatch{
				Field:   "tag_alias",
				Snippet: snippet,
				Ranges:  ranges,
			})
		}
	}
	return out
}

func formatTagLabel(t domain.Tag) string {
	if t.NameZH != "" && !strings.EqualFold(t.NameZH, t.NameEN) {
		return t.NameEN + " (" + t.NameZH + ")"
	}
	return t.NameEN
}

func buildTextFieldMatch(field, rawText string, terms [][]rune) (domain.SearchMatch, bool) {
	normalized := collapseWhitespace(rawText)
	if normalized == "" {
		return domain.SearchMatch{}, false
	}
	runes := []rune(normalized)
	allRanges := findAllRuneRanges(runes, terms)
	if len(allRanges) == 0 {
		return domain.SearchMatch{}, false
	}

	firstStart := allRanges[0].Start
	winStart := 0
	if firstStart > snippetLeadRunes {
		winStart = firstStart - snippetLeadRunes
	}
	winEnd := min(winStart+snippetMaxRunes, len(runes))
	if winEnd-winStart < snippetMaxRunes && winStart > 0 {
		winStart = max(0, winEnd-snippetMaxRunes)
	}

	prefix := ""
	prefixRunes := 0
	if winStart > 0 {
		prefix = "..."
		prefixRunes = 3
	}
	suffix := ""
	if winEnd < len(runes) {
		suffix = "..."
	}

	snippet := prefix + string(runes[winStart:winEnd]) + suffix

	// Re-map matching ranges within the visible window into snippet rune coordinates.
	clipped := make([]domain.TextRange, 0, len(allRanges))
	for _, r := range allRanges {
		if r.End <= winStart || r.Start >= winEnd {
			continue
		}
		s := max(r.Start, winStart) - winStart + prefixRunes
		e := min(r.End, winEnd) - winStart + prefixRunes
		if s < e {
			clipped = append(clipped, domain.TextRange{Start: s, End: e})
		}
	}

	return domain.SearchMatch{
		Field:   field,
		Snippet: snippet,
		Ranges:  clipped,
	}, true
}

func parseHighlightTerms(raw string) [][]rune {
	clean := strings.ReplaceAll(raw, "\x00", " ")
	fields := strings.Fields(clean)
	seen := make(map[string]struct{}, len(fields))
	terms := make([][]rune, 0, len(fields))
	for _, f := range fields {
		lower := strings.ToLower(f)
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		r := toLowerRunes([]rune(f))
		if len(r) > 0 {
			terms = append(terms, r)
		}
	}
	return terms
}

func hasAnyTermMatch(haystack []rune, lowerTerms [][]rune) bool {
	if len(haystack) == 0 || len(lowerTerms) == 0 {
		return false
	}
	lowerHay := toLowerRunes(haystack)
	for _, term := range lowerTerms {
		if indexRunes(lowerHay, term, 0) >= 0 {
			return true
		}
	}
	return false
}

// findAllRuneRanges locates every case-insensitive occurrence of any query term in haystack
// and merges overlapping/adjacent ranges in sorted order.
func findAllRuneRanges(haystack []rune, lowerTerms [][]rune) []domain.TextRange {
	if len(haystack) == 0 || len(lowerTerms) == 0 {
		return nil
	}
	lowerHay := toLowerRunes(haystack)
	var raw []domain.TextRange
	for _, term := range lowerTerms {
		if len(term) == 0 {
			continue
		}
		pos := 0
		for pos <= len(lowerHay)-len(term) {
			idx := indexRunes(lowerHay, term, pos)
			if idx < 0 {
				break
			}
			raw = append(raw, domain.TextRange{Start: idx, End: idx + len(term)})
			pos = idx + len(term)
		}
	}
	if len(raw) == 0 {
		return nil
	}
	slices.SortFunc(raw, func(a, b domain.TextRange) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return a.End - b.End
	})

	merged := make([]domain.TextRange, 0, len(raw))
	cur := raw[0]
	for _, next := range raw[1:] {
		if next.Start <= cur.End {
			if next.End > cur.End {
				cur.End = next.End
			}
			continue
		}
		merged = append(merged, cur)
		cur = next
	}
	merged = append(merged, cur)
	return merged
}

func toLowerRunes(in []rune) []rune {
	out := make([]rune, len(in))
	for i, r := range in {
		out[i] = unicode.ToLower(r)
	}
	return out
}

func indexRunes(haystack, needle []rune, start int) int {
	nLen := len(needle)
	if nLen == 0 {
		return start
	}
	limit := len(haystack) - nLen
	for i := start; i <= limit; i++ {
		match := true
		for j := range nLen {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
