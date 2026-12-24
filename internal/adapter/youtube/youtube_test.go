package youtube_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/youtube"
	"github.com/ogas1024/markhub/internal/domain"
)

func TestAdapterFetchOAuthPlaylistsLikedSubsAndEnrich(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer yt-access-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/playlists":
			_, _ = w.Write([]byte(`{
				"items": [{"id": "PL_TECH", "snippet": {"title": "HomeLab & Networking"}}]
			}`))
		case "/playlistItems":
			plID := r.URL.Query().Get("playlistId")
			if plID == "PL_TECH" {
				_, _ = w.Write([]byte(`{
					"pageInfo": {"totalResults": 1},
					"items": [{
						"snippet": {
							"publishedAt": "2026-01-10T10:00:00Z",
							"title": "OpenWrt Complete Guide",
							"description": "Router setup",
							"videoOwnerChannelTitle": "NetworkChuck",
							"resourceId": {"videoId": "dQw4w9WgXcQ"}
						},
						"contentDetails": {"videoId": "dQw4w9WgXcQ", "videoPublishedAt": "2025-12-01T00:00:00Z"}
					}]
				}`))
				return
			}
			if plID == "LL" {
				_, _ = w.Write([]byte(`{
					"pageInfo": {"totalResults": 1},
					"items": [{
						"snippet": {
							"publishedAt": "2026-01-11T10:00:00Z",
							"title": "OpenWrt Complete Guide",
							"resourceId": {"videoId": "dQw4w9WgXcQ"}
						},
						"contentDetails": {"videoId": "dQw4w9WgXcQ"}
					}]
				}`))
				return
			}
		case "/subscriptions":
			_, _ = w.Write([]byte(`{
				"pageInfo": {"totalResults": 1},
				"items": [{
					"snippet": {
						"publishedAt": "2025-05-01T00:00:00Z",
						"title": "3Blue1Brown",
						"description": "Math animations",
						"thumbnails": {"high": {"url": "https://yt3.ggpht.com/3b1b.jpg"}},
						"resourceId": {"channelId": "UCYO_jab_esuFRV4b17AJtAw"}
					}
				}]
			}`))
		case "/videos":
			_, _ = w.Write([]byte(`{
				"items": [{
					"id": "dQw4w9WgXcQ",
					"snippet": {
						"title": "OpenWrt Complete Guide",
						"channelTitle": "NetworkChuck",
						"description": "Full guide to OpenWrt routers",
						"tags": ["openwrt", "homelab"]
					},
					"contentDetails": {"duration": "PT15M42S"}
				}]
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	ad := youtube.New(youtube.Options{HTTP: httpClient, BaseURL: srv.URL})

	entries, err := ad.FetchOAuth(context.Background(), "yt-access-token", domain.YouTubeFetchOptions{
		IncludePlaylists:     true,
		IncludeLiked:         true,
		IncludeSubscriptions: true,
		EnrichVideos:         true,
	}, nil)
	if err != nil {
		t.Fatalf("FetchOAuth: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 merged entries (1 deduped video + 1 channel), got %d", len(entries))
	}

	video := entries[0]
	if video.ExternalID != "dQw4w9WgXcQ" {
		t.Fatalf("unexpected video external_id: %q", video.ExternalID)
	}
	if !slices.Contains(video.GroupNames, "HomeLab & Networking") || !slices.Contains(video.GroupNames, "Liked Videos") {
		t.Fatalf("expected merged playlist + Liked Videos groups, got %v", video.GroupNames)
	}
	if dur, _ := video.Meta["duration"].(int64); dur != 942 {
		t.Fatalf("expected enriched duration 942s, got %v", video.Meta["duration"])
	}
	if !strings.Contains(video.Keywords, "openwrt") {
		t.Fatalf("expected enriched keywords, got %q", video.Keywords)
	}

	sub := entries[1]
	if sub.URL != "https://www.youtube.com/channel/UCYO_jab_esuFRV4b17AJtAw" || sub.Title != "3Blue1Brown" {
		t.Fatalf("unexpected subscription entry: %+v", sub)
	}
}

func TestParseTakeoutCSVPlaylistsAndSubscriptions(t *testing.T) {
	t.Parallel()

	ad := youtube.New(youtube.Options{})

	// Google Takeout playlist CSV with metadata preamble + blank line.
	playlistCSV := "\uFEFFPlaylist Id,Channel Id,Time Created,Time Updated,Title,Description,Visibility\n" +
		"WL,UC123,2024-01-01T00:00:00Z,2026-01-01T00:00:00Z,Watch Later,,Private\n\n" +
		"Video Id,Time Added\n" +
		"dQw4w9WgXcQ,2026-02-03T12:34:56Z\n" +
		"9bZkp7q19f0,2026-02-04 08:00:00 UTC\n"

	vids, err := ad.ParseTakeoutCSV([]byte(playlistCSV), "")
	if err != nil {
		t.Fatalf("ParseTakeoutCSV playlist: %v", err)
	}
	if len(vids) != 2 {
		t.Fatalf("expected 2 videos, got %d", len(vids))
	}
	if vids[0].URL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" || !slices.Contains(vids[0].GroupNames, "Watch Later") {
		t.Fatalf("unexpected parsed takeout video: %+v", vids[0])
	}
	if vids[0].ThumbnailSourceURL == "" {
		t.Fatal("expected fallback ytimg thumbnail URL")
	}

	subsCSV := "Channel Id,Channel Url,Channel Title\n" +
		"UCYO_jab_esuFRV4b17AJtAw,http://www.youtube.com/channel/UCYO_jab_esuFRV4b17AJtAw,3Blue1Brown\n"
	subs, err := ad.ParseTakeoutCSV([]byte(subsCSV), "")
	if err != nil {
		t.Fatalf("ParseTakeoutCSV subscriptions: %v", err)
	}
	if len(subs) != 1 || subs[0].URL != "https://www.youtube.com/channel/UCYO_jab_esuFRV4b17AJtAw" {
		t.Fatalf("unexpected parsed subscription: %+v", subs)
	}
}

func TestParseJSONWatchLaterAndDuration(t *testing.T) {
	t.Parallel()

	ad := youtube.New(youtube.Options{})
	raw := `{
		"playlists": [{
			"title": "Watch Later",
			"items": [
				{"video_id": "dQw4w9WgXcQ", "title": "Go Concurrency Patterns", "channel": "Google", "duration": "12:34"},
				{"url": "https://youtu.be/dQw4w9WgXcQ", "playlist": "Backend"}
			]
		}],
		"channels": [
			{"handle": "@3blue1brown", "title": "3Blue1Brown"}
		]
	}`
	entries, err := ad.ParseJSON([]byte(raw), "")
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if dur, _ := entries[0].Meta["duration"].(int64); dur != 754 {
		t.Fatalf("expected 754s duration, got %v", entries[0].Meta["duration"])
	}
	if !slices.Contains(entries[0].GroupNames, "Watch Later") || !slices.Contains(entries[0].GroupNames, "Backend") {
		t.Fatalf("expected unioned playlist groups, got %v", entries[0].GroupNames)
	}
	if entries[1].URL != "https://www.youtube.com/@3blue1brown" {
		t.Fatalf("unexpected channel URL: %q", entries[1].URL)
	}
}
