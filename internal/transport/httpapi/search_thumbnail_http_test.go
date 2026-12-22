package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/thumbnail"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	"github.com/ogas1024/markhub/internal/worker"
)

func TestS2bSearchMatchesAndAuthenticatedThumbnailEndpoint(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tmpDir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmpDir, "s2b_http.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Create a valid PNG cover served by a local mock cover CDN.
	img := image.NewNRGBA(image.Rect(0, 0, 800, 450))
	for y := range 450 {
		for x := range 800 {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	coverSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://www.bilibili.com/" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBuf.Bytes())
	}))
	defer coverSrv.Close()

	outboundHTTP := proxyhttp.New(proxyhttp.Options{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, coverSrv.Listener.Addr().String())
		},
	})
	defer outboundHTTP.CloseIdleConnections()

	thumbSvc, err := thumbnail.New(thumbnail.Options{
		Dir:  filepath.Join(tmpDir, "thumbnails"),
		HTTP: outboundHTTP,
	})
	if err != nil {
		t.Fatalf("thumbnail.New: %v", err)
	}

	jobWorker := worker.New(st, worker.Options{
		Concurrency:  1,
		PollInterval: 20 * time.Millisecond,
	})

	keyHex, _ := crypto.GenerateKeyHex()
	key, _ := crypto.ParseKey(keyHex)
	box, _ := crypto.NewSecretBox(key)
	auth := core.NewAuth(st, box, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "super-secret-password"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}
	lib := core.NewLibrary(st, core.LibraryOptions{
		Thumbnails: thumbSvc,
		Jobs:       jobWorker,
	})
	jobWorker.Register(domain.JobKindFetchThumbnail, func(jobCtx context.Context, job domain.Job) (string, error) {
		var payload domain.FetchThumbnailPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return "", worker.Permanent(err)
		}
		return lib.ProcessThumbnailJob(jobCtx, payload)
	})
	if err := jobWorker.Start(ctx); err != nil {
		t.Fatalf("jobWorker.Start: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = jobWorker.Stop(shutCtx)
	})

	srv := httpapi.NewServer(auth, lib, httpapi.Config{SecureCookie: true})
	h := srv.Handler()

	// Login + mint RO & RW tokens.
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	cookies := loginRec.Result().Cookies()

	mintToken := func(name, scope string) map[string]string {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]string{"name": name, "scope": scope}, nil, cookies)
		if rec.Code != http.StatusCreated {
			t.Fatalf("mint %s token: %d", scope, rec.Code)
		}
		var out struct {
			RawToken string `json:"raw_token"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return map[string]string{"Authorization": "Bearer " + out.RawToken}
	}
	roHeader := mintToken("ro", "read_only")
	rwHeader := mintToken("rw", "read_write")

	// Create bilingual formal tag + save Bilibili item with thumbnail_source_url + note + readme-like meta.
	tagRec := doJSON(t, h, http.MethodPost, "/api/v1/tags", map[string]any{
		"name_en": "tech/soft-router",
		"name_zh": "软路由",
		"aliases": []string{"openwrt"},
		"status":  "formal",
	}, rwHeader, nil)
	if tagRec.Code != http.StatusCreated {
		t.Fatalf("POST /tags: %d %s", tagRec.Code, tagRec.Body.String())
	}

	itemRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":                  "https://www.bilibili.com/video/BV17x411w7KC",
		"title":                "软路由实操",
		"note":                 "重点看 AI 代理配置段落",
		"tag_names":            []string{"软路由"},
		"thumbnail_source_url": "http://i0.hdslb.com/bfs/archive/demo.png",
		"meta": map[string]any{
			"readme": "一键部署 OpenWrt 旁路由网关与家庭实验室",
		},
	}, rwHeader, nil)
	if itemRec.Code != http.StatusCreated {
		t.Fatalf("POST /items: %d %s", itemRec.Code, itemRec.Body.String())
	}
	var created struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	_ = json.Unmarshal(itemRec.Body.Bytes(), &created)
	itemID := created.Item.ID

	// 1. Search with mixed short + long terms ("AI 旁路由网关") and verify structured matches in HTTP JSON.
	searchRec := doJSON(t, h, http.MethodGet, "/api/v1/items?q=AI+%E6%97%81%E8%B7%AF%E7%94%B1%E7%BD%91%E5%85%B3", nil, roHeader, nil)
	if searchRec.Code != http.StatusOK {
		t.Fatalf("GET /items?q=...: %d %s", searchRec.Code, searchRec.Body.String())
	}
	var searchBody struct {
		Total int64 `json:"total"`
		Items []struct {
			ID      string `json:"id"`
			Matches []struct {
				Field   string `json:"field"`
				Snippet string `json:"snippet"`
				Ranges  []struct {
					Start int `json:"start"`
					End   int `json:"end"`
				} `json:"ranges"`
			} `json:"matches"`
		} `json:"items"`
	}
	if err := json.Unmarshal(searchRec.Body.Bytes(), &searchBody); err != nil {
		t.Fatalf("unmarshal search response: %v", err)
	}
	if searchBody.Total != 1 || len(searchBody.Items) != 1 || searchBody.Items[0].ID != itemID {
		t.Fatalf("unexpected search body: %s", searchRec.Body.String())
	}
	foundNote, foundReadme := false, false
	for _, m := range searchBody.Items[0].Matches {
		if m.Field == "note" && strings.Contains(m.Snippet, "AI") && len(m.Ranges) > 0 {
			foundNote = true
		}
		if m.Field == "readme" && strings.Contains(m.Snippet, "旁路由网关") && len(m.Ranges) > 0 {
			foundReadme = true
		}
	}
	if !foundNote || !foundReadme {
		t.Fatalf("expected note and readme matches, got %+v", searchBody.Items[0].Matches)
	}

	// 2. Wait for background worker to fetch & transcode the WebP thumbnail.
	deadline := time.Now().Add(5 * time.Second)
	var thumbPath string
	for time.Now().Before(deadline) {
		getRec := doJSON(t, h, http.MethodGet, "/api/v1/items/"+itemID, nil, roHeader, nil)
		var itemOut struct {
			ThumbnailPath string `json:"thumbnail_path"`
		}
		_ = json.Unmarshal(getRec.Body.Bytes(), &itemOut)
		if itemOut.ThumbnailPath != "" {
			thumbPath = itemOut.ThumbnailPath
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if thumbPath == "" {
		t.Fatalf("timed out waiting for worker to persist thumbnail_path")
	}

	// 3. GET /api/v1/thumbnails/{item_id}: anonymous MUST get 401!
	anonThumb := doJSON(t, h, http.MethodGet, "/api/v1/thumbnails/"+itemID, nil, nil, nil)
	if anonThumb.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET /thumbnails: got %d, want 401", anonThumb.Code)
	}

	// 4. Authenticated GET /api/v1/thumbnails/{item_id} returns 200 image/webp + ETag.
	okThumb := doJSON(t, h, http.MethodGet, "/api/v1/thumbnails/"+itemID, nil, roHeader, nil)
	if okThumb.Code != http.StatusOK {
		t.Fatalf("authenticated GET /thumbnails: got %d body=%s", okThumb.Code, okThumb.Body.String())
	}
	if ct := okThumb.Header().Get("Content-Type"); ct != "image/webp" {
		t.Fatalf("Content-Type: got %q, want image/webp", ct)
	}
	etag := okThumb.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected non-empty ETag header")
	}
	if cc := okThumb.Header().Get("Cache-Control"); !strings.Contains(cc, "private") {
		t.Fatalf("expected private Cache-Control, got %q", cc)
	}
	rawWebP := okThumb.Body.Bytes()
	if len(rawWebP) < 12 || string(rawWebP[:4]) != "RIFF" || string(rawWebP[8:12]) != "WEBP" {
		t.Fatalf("expected RIFF/WEBP payload, got %d bytes", len(rawWebP))
	}

	// 5. Conditional GET with matching If-None-Match returns 304 Not Modified and empty body!
	condHeaders := map[string]string{
		"Authorization": roHeader["Authorization"],
		"If-None-Match": etag,
	}
	notMod := doJSON(t, h, http.MethodGet, "/api/v1/thumbnails/"+itemID, nil, condHeaders, nil)
	if notMod.Code != http.StatusNotModified {
		t.Fatalf("conditional GET /thumbnails: got %d, want 304", notMod.Code)
	}
	if notMod.Body.Len() != 0 {
		t.Fatalf("expected empty body on 304 Not Modified, got %d bytes", notMod.Body.Len())
	}

	// 6. Unknown item returns 404.
	missingThumb := doJSON(t, h, http.MethodGet, "/api/v1/thumbnails/itm_does_not_exist", nil, roHeader, nil)
	if missingThumb.Code != http.StatusNotFound {
		t.Fatalf("missing item thumbnail: got %d, want 404", missingThumb.Code)
	}

	// 7. Soft delete -> Purge deletes the local WebP file from disk too!
	if rec := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+itemID, nil, rwHeader, nil); rec.Code != http.StatusOK {
		t.Fatalf("soft delete: %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+itemID+"/purge", nil, nil, cookies); rec.Code != http.StatusOK {
		t.Fatalf("purge: %d", rec.Code)
	}
	if _, err := thumbSvc.Read(ctx, thumbPath); err == nil {
		t.Fatalf("expected cached thumbnail %q to be deleted after purge", thumbPath)
	}
}
