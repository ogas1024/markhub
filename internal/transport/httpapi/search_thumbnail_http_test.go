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
	"sync/atomic"
	"testing"
	"time"

	"github.com/deepteams/webp"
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
		"name":    "tech/soft-router",
		"aliases": []string{"软路由", "openwrt"},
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

func TestThumbnailRefreshProbeAndUploadHTTPEndpoints(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tmpDir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmpDir, "thumb_refresh_http.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Generate WebP OG cover, 32x32 PNG icon, and 800x450 PNG upload payload.
	makePNG := func(w, h int, c color.NRGBA) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				img.SetNRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatalf("encode png: %v", err)
		}
		return b.Bytes()
	}
	makeWebP := func(w, h int, c color.NRGBA) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				img.SetNRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := webp.Encode(&b, img, webp.DefaultOptions()); err != nil {
			t.Fatalf("encode webp: %v", err)
		}
		return b.Bytes()
	}

	ogWebP := makeWebP(960, 540, color.NRGBA{R: 30, G: 150, B: 220, A: 255})
	iconPNG := makePNG(48, 48, color.NRGBA{R: 220, G: 80, B: 60, A: 255})
	uploadCoverPNG := makePNG(800, 450, color.NRGBA{R: 20, G: 180, B: 100, A: 255})

	var mode atomic.Int32 // 0 = serves og:image webp, 1 = serves only apple-touch-icon png
	originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/post":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if mode.Load() == 0 {
				_, _ = w.Write([]byte(`<html><head><meta property="og:image" content="/og-cover.webp"></head></html>`))
			} else {
				_, _ = w.Write([]byte(`<html><head><link rel="apple-touch-icon" sizes="48x48" href="/icon.png"></head></html>`))
			}
		case "/og-cover.webp":
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write(ogWebP)
		case "/icon.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(iconPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer originSrv.Close()

	outboundHTTP := proxyhttp.New(proxyhttp.Options{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, originSrv.Listener.Addr().String())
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
		PollInterval: 15 * time.Millisecond,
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

	// Create ordinary web bookmark WITHOUT thumbnail_source_url.
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":   "http://blog.example.com/post",
		"title": "Ordinary Web Bookmark",
		"meta":  map[string]any{"description": "preserved description"},
	}, nil, cookies)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /items: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Item struct {
			ID            string `json:"id"`
			ThumbnailPath string `json:"thumbnail_path"`
			UpdatedAt     string `json:"updated_at"`
		} `json:"item"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	itemID := created.Item.ID
	if created.Item.ThumbnailPath != "" {
		t.Fatalf("expected empty thumbnail_path initially, got %q", created.Item.ThumbnailPath)
	}

	// Canonical keys initially reports has_thumbnail=false for the newly created item.
	keysInitRec := doJSON(t, h, http.MethodGet, "/api/v1/items/canonical-keys", nil, roHeader, nil)
	if keysInitRec.Code != http.StatusOK {
		t.Fatalf("GET /items/canonical-keys (initial): got %d body=%s", keysInitRec.Code, keysInitRec.Body.String())
	}
	var keysInit struct {
		Keys []struct {
			ItemID       string `json:"item_id"`
			HasThumbnail bool   `json:"has_thumbnail"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(keysInitRec.Body.Bytes(), &keysInit); err != nil {
		t.Fatalf("unmarshal canonical-keys (initial): %v", err)
	}
	if len(keysInit.Keys) != 1 || keysInit.Keys[0].ItemID != itemID || keysInit.Keys[0].HasThumbnail {
		t.Fatalf("expected has_thumbnail=false initially, got %s", keysInitRec.Body.String())
	}

	// 1. Auth checks on refresh & upload endpoints.
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/items/"+itemID+"/thumbnail/refresh", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon refresh: got %d, want 401", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/items/"+itemID+"/thumbnail/refresh", map[string]any{}, roHeader, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("RO refresh: got %d, want 403", rec.Code)
	}

	// 2. Refresh with empty body queues probe job and fetches remote WebP og:image!
	emptyRefreshReq := httptest.NewRequest(http.MethodPost, "/api/v1/items/"+itemID+"/thumbnail/refresh", nil)
	for _, c := range cookies {
		emptyRefreshReq.AddCookie(c)
	}
	refRec := httptest.NewRecorder()
	h.ServeHTTP(refRec, emptyRefreshReq)
	if refRec.Code != http.StatusOK {
		t.Fatalf("POST /thumbnail/refresh (empty body): got %d body=%s", refRec.Code, refRec.Body.String())
	}
	var refBody struct {
		Status string `json:"status"`
		JobID  string `json:"job_id"`
	}
	_ = json.Unmarshal(refRec.Body.Bytes(), &refBody)
	if refBody.Status != "queued" || refBody.JobID == "" {
		t.Fatalf("expected queued status with job_id, got %s", refRec.Body.String())
	}

	type itemState struct {
		ThumbnailPath string         `json:"thumbnail_path"`
		UpdatedAt     string         `json:"updated_at"`
		Meta          map[string]any `json:"meta"`
	}
	waitForItem := func(cond func(itemState) bool) itemState {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			rec := doJSON(t, h, http.MethodGet, "/api/v1/items/"+itemID, nil, roHeader, nil)
			var st itemState
			_ = json.Unmarshal(rec.Body.Bytes(), &st)
			if cond(st) {
				return st
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for item state condition")
		return itemState{}
	}

	afterProbe := waitForItem(func(s itemState) bool { return s.ThumbnailPath != "" })
	if afterProbe.Meta["thumbnail_kind"] != "cover" || afterProbe.Meta["thumbnail_source"] != "og:image" || afterProbe.Meta["description"] != "preserved description" {
		t.Fatalf("unexpected meta after og:image probe: %+v", afterProbe.Meta)
	}
	thumb1 := doJSON(t, h, http.MethodGet, "/api/v1/thumbnails/"+itemID, nil, roHeader, nil)
	if thumb1.Code != http.StatusOK || thumb1.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("GET /thumbnails after probe: %d %q", thumb1.Code, thumb1.Header().Get("Content-Type"))
	}
	etag1 := thumb1.Header().Get("ETag")

	// 3. Subsequent refresh with force=false returns already_present no-op and preserves existing cover.
	mode.Store(1) // origin now only serves small icon
	noopRec := doJSON(t, h, http.MethodPost, "/api/v1/items/"+itemID+"/thumbnail/refresh", map[string]any{"force": false}, rwHeader, nil)
	if noopRec.Code != http.StatusOK {
		t.Fatalf("force=false refresh: got %d %s", noopRec.Code, noopRec.Body.String())
	}
	var noopBody struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(noopRec.Body.Bytes(), &noopBody)
	if noopBody.Status != "already_present" {
		t.Fatalf("expected already_present, got %s", noopRec.Body.String())
	}

	// 4. Refresh with force=true overwrites existing cover with the new icon & bumps updated_at + ETag.
	forceRec := doJSON(t, h, http.MethodPost, "/api/v1/items/"+itemID+"/thumbnail/refresh", map[string]any{"force": true}, nil, cookies)
	if forceRec.Code != http.StatusOK {
		t.Fatalf("force=true refresh: got %d %s", forceRec.Code, forceRec.Body.String())
	}
	afterForce := waitForItem(func(s itemState) bool {
		return s.Meta["thumbnail_kind"] == "icon" && s.UpdatedAt != afterProbe.UpdatedAt
	})
	if afterForce.Meta["thumbnail_source"] != "apple-touch-icon" || afterForce.Meta["description"] != "preserved description" {
		t.Fatalf("unexpected meta after force refresh: %+v", afterForce.Meta)
	}
	thumb2 := doJSON(t, h, http.MethodGet, "/api/v1/thumbnails/"+itemID, nil, roHeader, nil)
	if thumb2.Code != http.StatusOK || thumb2.Header().Get("ETag") == etag1 {
		t.Fatalf("expected refreshed WebP with new ETag, got code=%d etag=%q vs %q", thumb2.Code, thumb2.Header().Get("ETag"), etag1)
	}

	// 5. PUT /api/v1/items/{id}/thumbnail: auth, validation, and both Web Session & RW Bearer Token uploads.
	doRawPut := func(path string, body []byte, contentType string, headers map[string]string, cks []*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		for _, c := range cks {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := doRawPut("/api/v1/items/"+itemID+"/thumbnail", uploadCoverPNG, "image/png", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon PUT thumbnail: got %d, want 401", rec.Code)
	}
	if rec := doRawPut("/api/v1/items/"+itemID+"/thumbnail", uploadCoverPNG, "image/png", roHeader, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("RO PUT thumbnail: got %d, want 403", rec.Code)
	}
	if rec := doRawPut("/api/v1/items/"+itemID+"/thumbnail", []byte("corrupt-bytes"), "application/octet-stream", rwHeader, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("corrupt PUT thumbnail: got %d, want 422 body=%s", rec.Code, rec.Body.String())
	}
	if rec := doRawPut("/api/v1/items/"+itemID+"/thumbnail", make([]byte, (10<<20)+1), "application/octet-stream", rwHeader, nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized PUT thumbnail: got %d, want 413", rec.Code)
	}

	// Upload cover via RW Bearer Token (simulating Zen Extension #64)
	upTokenRec := doRawPut("/api/v1/items/"+itemID+"/thumbnail", uploadCoverPNG, "image/png", rwHeader, nil)
	if upTokenRec.Code != http.StatusOK {
		t.Fatalf("RW token PUT thumbnail: got %d body=%s", upTokenRec.Code, upTokenRec.Body.String())
	}
	var upTokenItem itemState
	_ = json.Unmarshal(upTokenRec.Body.Bytes(), &upTokenItem)
	if upTokenItem.ThumbnailPath == "" || upTokenItem.Meta["thumbnail_kind"] != "cover" || upTokenItem.Meta["thumbnail_source"] != "upload" || upTokenItem.Meta["description"] != "preserved description" {
		t.Fatalf("unexpected item after RW token upload: %+v", upTokenItem)
	}

	// Upload icon via Web Session Cookie
	upSessRec := doRawPut("/api/v1/items/"+itemID+"/thumbnail", iconPNG, "image/png", nil, cookies)
	if upSessRec.Code != http.StatusOK {
		t.Fatalf("session PUT thumbnail: got %d body=%s", upSessRec.Code, upSessRec.Body.String())
	}
	var upSessItem itemState
	_ = json.Unmarshal(upSessRec.Body.Bytes(), &upSessItem)
	if upSessItem.Meta["thumbnail_kind"] != "icon" || upSessItem.Meta["thumbnail_source"] != "upload" {
		t.Fatalf("unexpected item after session icon upload: %+v", upSessItem)
	}

	// Canonical keys now reports has_thumbnail=true after thumbnail persistence/upload.
	keysAfterRec := doJSON(t, h, http.MethodGet, "/api/v1/items/canonical-keys", nil, roHeader, nil)
	if keysAfterRec.Code != http.StatusOK {
		t.Fatalf("GET /items/canonical-keys (after upload): got %d body=%s", keysAfterRec.Code, keysAfterRec.Body.String())
	}
	var keysAfter struct {
		Keys []struct {
			ItemID       string `json:"item_id"`
			HasThumbnail bool   `json:"has_thumbnail"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(keysAfterRec.Body.Bytes(), &keysAfter); err != nil {
		t.Fatalf("unmarshal canonical-keys (after upload): %v", err)
	}
	if len(keysAfter.Keys) != 1 || keysAfter.Keys[0].ItemID != itemID || !keysAfter.Keys[0].HasThumbnail {
		t.Fatalf("expected has_thumbnail=true after upload, got %s", keysAfterRec.Body.String())
	}
}

func TestProbeTitleEndpointAndAsyncBackfill(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tmpDir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmpDir, "probe_title_http.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/post":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><meta property="og:title" content="MarkHub 网页标题测试"></head><body>ok</body></html>`))
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<html><head><title>Just a moment...</title></head></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer webSrv.Close()

	outboundHTTP := proxyhttp.New(proxyhttp.Options{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, webSrv.Listener.Addr().String())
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
		Thumbnails:  thumbSvc,
		TitleProber: thumbSvc,
		Jobs:        jobWorker,
	})
	jobWorker.Register(domain.JobKindFetchTitle, func(jobCtx context.Context, job domain.Job) (string, error) {
		var payload domain.FetchTitlePayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return "", worker.Permanent(err)
		}
		return lib.ProcessTitleJob(jobCtx, payload)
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

	// Unauthenticated probe is rejected.
	unauthRec := doJSON(t, h, http.MethodPost, "/api/v1/items/probe-title", map[string]string{
		"url": "http://example.com/post",
	}, nil, nil)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth, got %d", unauthRec.Code)
	}

	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	cookies := loginRec.Result().Cookies()

	// 1. Authenticated probe extracts title cleanly without mutating DB.
	probeRec := doJSON(t, h, http.MethodPost, "/api/v1/items/probe-title", map[string]string{
		"url": "http://example.com/post?utm_medium=social",
	}, nil, cookies)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("POST /probe-title: got %d body=%s", probeRec.Code, probeRec.Body.String())
	}
	var probeOut struct {
		NormalizedURL string `json:"normalized_url"`
		Available     bool   `json:"available"`
		Title         string `json:"title"`
		Source        string `json:"source"`
		Reason        string `json:"reason"`
	}
	if err := json.Unmarshal(probeRec.Body.Bytes(), &probeOut); err != nil {
		t.Fatalf("unmarshal probeOut: %v", err)
	}
	if !probeOut.Available || probeOut.Title != "MarkHub 网页标题测试" || probeOut.Source != "og:title" || probeOut.NormalizedURL != "http://example.com/post" {
		t.Fatalf("unexpected probeOut: %+v", probeOut)
	}

	// 2. Cloudflare 403 degrades gracefully with available=false.
	blockedRec := doJSON(t, h, http.MethodPost, "/api/v1/items/probe-title", map[string]string{
		"url": "http://example.com/blocked",
	}, nil, cookies)
	if blockedRec.Code != http.StatusOK {
		t.Fatalf("POST /probe-title blocked: got %d body=%s", blockedRec.Code, blockedRec.Body.String())
	}
	var blockedOut struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
	}
	_ = json.Unmarshal(blockedRec.Body.Bytes(), &blockedOut)
	if blockedOut.Available || blockedOut.Reason != "http_error" {
		t.Fatalf("expected graceful http_error degradation, got %+v", blockedOut)
	}

	// 3. Creating an item without title returns promptly and worker asynchronously backfills the real title.
	createRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url": "http://example.com/post",
	}, nil, cookies)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /items: got %d body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Item struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"item"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	if created.Item.Title != "example.com/post" {
		t.Fatalf("expected immediate fallback title, got %q", created.Item.Title)
	}

	deadline := time.Now().Add(3 * time.Second)
	var latestTitle string
	for time.Now().Before(deadline) {
		getRec := doJSON(t, h, http.MethodGet, "/api/v1/items/"+created.Item.ID, nil, nil, cookies)
		var fetched struct {
			Title string `json:"title"`
		}
		_ = json.Unmarshal(getRec.Body.Bytes(), &fetched)
		latestTitle = fetched.Title
		if latestTitle == "MarkHub 网页标题测试" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if latestTitle != "MarkHub 网页标题测试" {
		t.Fatalf("expected async title backfill to update item title, got %q", latestTitle)
	}
}
