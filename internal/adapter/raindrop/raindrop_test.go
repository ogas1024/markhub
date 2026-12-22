package raindrop_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/raindrop"
	"github.com/ogas1024/markhub/internal/domain"
)

func TestFetchAPI_NestedCollectionsPaginationHighlightsAndTrashFilter(t *testing.T) {
	t.Parallel()

	const expectedToken = "rd_test_token_123"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+expectedToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/collections":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": true,
				"items": []map[string]any{
					{"_id": 100, "title": "Tech"},
				},
			})
		case "/collections/childrens":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": true,
				"items": []map[string]any{
					{"_id": 101, "title": "Networking", "parent": map[string]any{"$id": 100}},
				},
			})
		case "/raindrops/0":
			page := r.URL.Query().Get("page")
			switch page {
			case "0":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"result": true,
					"count":  3,
					"items": []map[string]any{
						{
							"_id":          1,
							"link":         "https://openwrt.org/docs/start",
							"title":        "OpenWrt Docs",
							"excerpt":      "Official documentation for OpenWrt",
							"note":         "Great home router reference",
							"cover":        "https://openwrt.org/cover.png",
							"tags":         []string{"openwrt", "软路由"},
							"created":      "2025-05-01T10:00:00Z",
							"domain":       "openwrt.org",
							"collectionId": 101,
							"highlights": []map[string]any{
								{
									"text": "Use VLANs to isolate IoT devices",
									"note": "Check switch config",
								},
							},
						},
						{
							"_id":          2,
							"link":         "https://example.com/trashed",
							"title":        "Trashed Bookmark",
							"collectionId": -99,
						},
					},
				})
			case "1":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"result": true,
					"count":  3,
					"items": []map[string]any{
						{
							"_id":          3,
							"link":         "https://example.com/unsorted",
							"title":        "Unsorted Article",
							"collectionId": -1,
							"tags":         []string{"reading"},
						},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"result": true, "count": 3, "items": []any{}})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	adapter := raindrop.New(raindrop.Options{
		HTTP:    httpClient,
		BaseURL: srv.URL,
		PerPage: 2,
	})

	var progressCalls int
	entries, err := adapter.FetchAPI(context.Background(), expectedToken, 0, func(_, _ int64) {
		progressCalls++
	})
	if err != nil {
		t.Fatalf("FetchAPI: %v", err)
	}
	if progressCalls < 2 {
		t.Fatalf("expected progress callback across pages, got %d", progressCalls)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 non-trash entries, got %d: %+v", len(entries), entries)
	}

	first := entries[0]
	if !slices.Equal(first.FolderPath, []string{"Tech", "Networking"}) {
		t.Fatalf("FolderPath = %v, want [Tech Networking]", first.FolderPath)
	}
	if !slices.Equal(first.GroupNames, []string{"Tech/Networking"}) {
		t.Fatalf("GroupNames = %v, want [Tech/Networking]", first.GroupNames)
	}
	if !strings.Contains(first.Note, "Great home router reference") ||
		!strings.Contains(first.Note, "### Highlights") ||
		!strings.Contains(first.Note, "> Use VLANs to isolate IoT devices") ||
		!strings.Contains(first.Note, "- Note: Check switch config") {
		t.Fatalf("unexpected formatted note with highlights:\n%s", first.Note)
	}
	if first.Meta["description"] != "Official documentation for OpenWrt" {
		t.Fatalf("expected excerpt in meta.description, got %+v", first.Meta)
	}
	if first.SourceCreatedAt == nil || first.SourceCreatedAt.Year() != 2025 {
		t.Fatalf("unexpected SourceCreatedAt: %v", first.SourceCreatedAt)
	}

	second := entries[1]
	if len(second.FolderPath) != 0 {
		t.Fatalf("expected Unsorted (-1) item to have empty FolderPath (Inbox), got %v", second.FolderPath)
	}
}

func TestFetchAPI_UnauthorizedReturnsPermanentError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "invalid token", http.StatusUnauthorized)
	}))
	defer srv.Close()

	adapter := raindrop.New(raindrop.Options{
		HTTP:    proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true}),
		BaseURL: srv.URL,
	})
	_, err := adapter.FetchAPI(context.Background(), "bad-token", 0, nil)
	if !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected domain.ErrPermanent on 401, got %v", err)
	}
}

func TestParseExport_HTML(t *testing.T) {
	t.Parallel()

	htmlDoc := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
  <DT><H3 ADD_DATE="1700000000">Tech</H3>
  <DL><p>
    <DT><H3 ADD_DATE="1700000001">HomeLab &amp; Network</H3>
    <DL><p>
      <DT><A HREF="https://openwrt.org/?utm_source=test" ADD_DATE="1700000010" TAGS="openwrt, 软路由" COVER="https://openwrt.org/logo.png">OpenWrt &amp; Guide</A>
      <DD>Router setup notes
    </DL><p>
  </DL><p>
  <DT><H3>Unsorted</H3>
  <DL><p>
    <DT><A HREF="https://go.dev" ADD_DATE="1700000020">Go Dev</A>
  </DL><p>
</DL><p>`

	adapter := raindrop.New(raindrop.Options{})
	entries, err := adapter.ParseExport("", []byte(htmlDoc)) // auto-detect HTML
	if err != nil {
		t.Fatalf("ParseExport HTML: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].Title != "OpenWrt & Guide" {
		t.Fatalf("Title = %q, want unescaped title", entries[0].Title)
	}
	if !slices.Equal(entries[0].FolderPath, []string{"Tech", "HomeLab & Network"}) {
		t.Fatalf("FolderPath = %v", entries[0].FolderPath)
	}
	if !slices.Equal(entries[0].TagNames, []string{"openwrt", "软路由"}) {
		t.Fatalf("TagNames = %v", entries[0].TagNames)
	}
	if entries[0].Note != "Router setup notes" {
		t.Fatalf("Note = %q", entries[0].Note)
	}
	if entries[0].ThumbnailSourceURL != "https://openwrt.org/logo.png" {
		t.Fatalf("Cover = %q", entries[0].ThumbnailSourceURL)
	}
	if len(entries[1].FolderPath) != 0 {
		t.Fatalf("expected Unsorted folder to map to Inbox, got %v", entries[1].FolderPath)
	}
}

func TestParseExport_CSV(t *testing.T) {
	t.Parallel()

	csvDoc := "\xEF\xBB\xBFid,title,note,excerpt,url,folder,tags,created,cover,highlights\n" +
		"42,SQLite FTS5,Fast search,Full text search docs,https://sqlite.org/fts5.html,Tech / Databases,\"sqlite, fts5\",2025-01-15T08:00:00Z,https://sqlite.org/thumb.png,\"Trigram tokenizer supports substring search\"\n" +
		"43,Unsorted Link,,Brief summary,https://example.org,Unsorted,,2025-01-16T08:00:00Z,,\n"

	adapter := raindrop.New(raindrop.Options{})
	entries, err := adapter.ParseExport("", []byte(csvDoc)) // auto-detect CSV + BOM strip
	if err != nil {
		t.Fatalf("ParseExport CSV: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 CSV entries, got %d", len(entries))
	}
	if !slices.Equal(entries[0].FolderPath, []string{"Tech", "Databases"}) {
		t.Fatalf("FolderPath = %v", entries[0].FolderPath)
	}
	if !slices.Equal(entries[0].TagNames, []string{"sqlite", "fts5"}) {
		t.Fatalf("TagNames = %v", entries[0].TagNames)
	}
	if !strings.Contains(entries[0].Note, "Fast search") || !strings.Contains(entries[0].Note, "> Trigram tokenizer supports substring search") {
		t.Fatalf("expected note + highlights, got:\n%s", entries[0].Note)
	}
	if len(entries[1].FolderPath) != 0 {
		t.Fatalf("expected Unsorted to map to Inbox, got %v", entries[1].FolderPath)
	}
}

func TestParseExport_JSON(t *testing.T) {
	t.Parallel()

	jsonDoc := `{
		"collections": [
			{"_id": 10, "title": "AI"},
			{"_id": 11, "title": "Agents", "parent": {"$id": 10}}
		],
		"items": [
			{
				"_id": 501,
				"link": "https://modelcontextprotocol.io",
				"title": "MCP",
				"note": "Protocol spec",
				"excerpt": "Open standard for connecting AI assistants",
				"collection": {"$id": 11},
				"tags": ["mcp", "agent"],
				"highlights": [{"text": "Tools expose actions", "note": "Keep toolset small"}]
			}
		]
	}`

	adapter := raindrop.New(raindrop.Options{})
	entries, err := adapter.ParseExport("", []byte(jsonDoc))
	if err != nil {
		t.Fatalf("ParseExport JSON: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if !slices.Equal(entries[0].FolderPath, []string{"AI", "Agents"}) {
		t.Fatalf("FolderPath = %v", entries[0].FolderPath)
	}
	if !strings.Contains(entries[0].Note, "> Tools expose actions") || !strings.Contains(entries[0].Note, "- Note: Keep toolset small") {
		t.Fatalf("unexpected note:\n%s", entries[0].Note)
	}
}
