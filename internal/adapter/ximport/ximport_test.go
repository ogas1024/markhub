package ximport_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/ximport"
)

func TestParseTwitterWebExporterAndUnifiedExtensionJSON(t *testing.T) {
	t.Parallel()

	parser := ximport.New()

	// 1. twitter-web-exporter flat + nested GraphQL array
	exporterJSON := `[
		{
			"id": "1899999999999999999",
			"url": "https://x.com/karpathy/status/1899999999999999999",
			"full_text": "LLM training recipe notes with great benchmarks.",
			"screen_name": "karpathy",
			"name": "Andrej Karpathy",
			"created_at": "Mon Jan 05 14:22:10 +0000 2026",
			"favorite_count": 4200,
			"bookmark_folder": "AI Research",
			"media": [{"thumbnail": "https://pbs.twimg.com/media/abc.jpg"}]
		},
		{
			"rest_id": "1899999999999999999",
			"bookmark_folder": "Reading",
			"legacy": {"full_text": "LLM training recipe notes"}
		},
		{
			"rest_id": "1888888888888888888",
			"legacy": {
				"id_str": "1888888888888888888",
				"full_text": "Deep dive into SQLite WAL internals",
				"created_at": "Tue Feb 03 10:00:00 +0000 2026",
				"favorite_count": 310
			},
			"core": {
				"user_results": {
					"result": {
						"legacy": {"screen_name": "sqlite_dev", "name": "SQLite Dev"}
					}
				}
			}
		},
		{
			"id": "42",
			"screen_name": "golang",
			"name": "Go",
			"description": "The Go programming language",
			"followers_count": 500000
		}
	]`

	entries, err := parser.ParseJSON([]byte(exporterJSON))
	if err != nil {
		t.Fatalf("ParseJSON exporter: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries (2 deduped posts + 1 account), got %d", len(entries))
	}

	first := entries[0]
	if first.URL != "https://x.com/karpathy/status/1899999999999999999" || first.ExternalID != "1899999999999999999" {
		t.Fatalf("unexpected first tweet: %+v", first)
	}
	if !strings.HasPrefix(first.Title, "@karpathy:") {
		t.Fatalf("expected @handle prefix in tweet title, got %q", first.Title)
	}
	if !slices.Contains(first.GroupNames, "AI Research") || !slices.Contains(first.GroupNames, "Reading") {
		t.Fatalf("expected merged bookmark folders, got %v", first.GroupNames)
	}
	if first.ThumbnailSourceURL != "https://pbs.twimg.com/media/abc.jpg" {
		t.Fatalf("unexpected media thumb: %q", first.ThumbnailSourceURL)
	}
	if first.SourceCreatedAt == nil {
		t.Fatal("expected parsed Twitter RubyDate timestamp")
	}

	second := entries[1]
	if second.URL != "https://x.com/sqlite_dev/status/1888888888888888888" {
		t.Fatalf("unexpected nested GraphQL tweet URL: %q", second.URL)
	}

	acct := entries[2]
	if acct.URL != "https://x.com/golang" || acct.Title != "Go (@golang)" {
		t.Fatalf("unexpected account entry: %+v", acct)
	}

	// 2. Unified extension push object
	extPush := `{
		"schema_version": 1,
		"folders": [{"name": "X Bookmarks", "items": [{"url": "https://x.com/rustlang/status/1777777777777777777", "text": "Rust 1.90 released"}]}],
		"accounts": [{"username": "@zen_browser", "name": "Zen Browser", "bio": "Calm browser"}]
	}`
	extEntries, err := parser.ParseJSON([]byte(extPush))
	if err != nil {
		t.Fatalf("ParseJSON ext push: %v", err)
	}
	if len(extEntries) != 2 || extEntries[0].ExternalID != "1777777777777777777" || extEntries[1].URL != "https://x.com/zen_browser" {
		t.Fatalf("unexpected ext entries: %+v", extEntries)
	}
}
