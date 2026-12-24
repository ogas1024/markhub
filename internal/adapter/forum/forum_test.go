package forum_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/forum"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
)

func TestForumDiscourseAPIAndJSON(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Api-Key") != "disc-key" || r.Header.Get("Api-Username") != "ogas" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte(`{
				"user_bookmark_list": {
					"bookmarks": [{
						"id": 2,
						"topic_id": 222222,
						"post_number": 1,
						"title": "Page 2 Topic",
						"slug": "page-2-topic",
						"created_at": "2026-02-02T00:00:00Z"
					}]
				}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"user_bookmark_list": {
				"more_bookmarks_url": "/u/ogas/bookmarks?page=1",
				"bookmarks": [{
					"id": 1,
					"name": "回看配置参数",
					"topic_id": 123456,
					"post_number": 28,
					"title": "家庭软路由 &amp; Docker 方案",
					"slug": "homelab-guide",
					"excerpt": "<p>使用 <b>OpenWrt</b> + Caddy 反代</p>",
					"category_name": "搞七捻三",
					"tags": ["openwrt", "docker"],
					"user": {"username": "alice"},
					"created_at": "2026-02-01T12:00:00Z"
				}]
			}
		}`))
	}))
	defer srv.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	ad := forum.New(forum.Options{HTTP: httpClient})

	entries, err := ad.FetchDiscourseAPI(context.Background(), srv.URL, "ogas", "disc-key", nil)
	if err != nil {
		t.Fatalf("FetchDiscourseAPI: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 paginated Discourse bookmarks, got %d", len(entries))
	}
	first := entries[0]
	if first.ExternalID != "123456" || !strings.HasSuffix(first.URL, "/t/homelab-guide/123456") {
		t.Fatalf("unexpected Discourse entry: %+v", first)
	}
	if first.Title != "家庭软路由 & Docker 方案" {
		t.Fatalf("expected HTML-unescaped title, got %q", first.Title)
	}
	if desc, _ := first.Meta["description"].(string); desc != "使用 OpenWrt + Caddy 反代" {
		t.Fatalf("expected stripped HTML excerpt, got %q", desc)
	}
	if !strings.Contains(first.Note, "回看配置参数") || !strings.Contains(first.Note, "#28") {
		t.Fatalf("expected bookmark note + floor hint, got %q", first.Note)
	}
	if !slices.Contains(first.GroupNames, "搞七捻三") {
		t.Fatalf("expected category group, got %v", first.GroupNames)
	}
}

func TestForumRedditAPIAndAutoDetectExports(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer reddit-oauth" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"kind": "Listing",
			"data": {
				"after": "",
				"children": [{
					"kind": "t3",
					"data": {
						"id": "1AbCdEf",
						"title": "Self-hosted Go bookmark manager",
						"subreddit": "selfhosted",
						"author": "ogas_dev",
						"permalink": "/r/selfhosted/comments/1AbCdEf/self_hosted_go/",
						"selftext": "SQLite WAL + FTS5",
						"thumbnail": "https://b.thumbs.redditmedia.com/x.jpg",
						"score": 180,
						"created_utc": 1767225600
					}
				}]
			}
		}`))
	}))
	defer srv.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	ad := forum.New(forum.Options{HTTP: httpClient, RedditBaseURL: srv.URL})

	entries, err := ad.FetchRedditAPI(context.Background(), "ogas_dev", "reddit-oauth", nil)
	if err != nil {
		t.Fatalf("FetchRedditAPI: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 Reddit entry, got %d", len(entries))
	}
	if entries[0].URL != "https://www.reddit.com/r/selfhosted/comments/1AbCdEf/self_hosted_go/" ||
		entries[0].ExternalID != "1abcdef" ||
		!slices.Contains(entries[0].GroupNames, "r/selfhosted") {
		t.Fatalf("unexpected Reddit entry: %+v", entries[0])
	}

	// Auto-detect Reddit GDPR CSV
	csvRaw := "id,permalink\n1xyz99,https://www.reddit.com/r/golang/comments/1xyz99/clean_seams/\n"
	csvEntries, err := ad.ParseExport("", "", []byte(csvRaw))
	if err != nil || len(csvEntries) != 1 || csvEntries[0].ExternalID != "1xyz99" {
		t.Fatalf("ParseExport Reddit CSV failed: entries=%+v err=%v", csvEntries, err)
	}

	// Auto-detect NodeSeek / NGA generic forum JSON
	genericRaw := `{
		"forum": "NodeSeek",
		"items": [
			{"url": "https://www.nodeseek.com/post-298765-1", "title": "VPS 线路评测", "board": "测评", "author": "alice"},
			{"url": "https://bbs.nga.cn/read.php?tid=41234567", "title": "NAS 硬盘选购", "board": "硬件"}
		]
	}`
	genEntries, err := ad.ParseExport("json", "", []byte(genericRaw))
	if err != nil || len(genEntries) != 2 {
		t.Fatalf("ParseExport generic forum JSON failed: entries=%+v err=%v", genEntries, err)
	}
	if !slices.Contains(genEntries[0].GroupNames, "测评") || !slices.Contains(genEntries[1].GroupNames, "硬件") {
		t.Fatalf("unexpected forum board groups: %+v", genEntries)
	}
}
