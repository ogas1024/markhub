package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

func setupStartPageHTTP(t *testing.T) (*Server, []*http.Cookie, string, string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "startpage-http.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, _ := crypto.GenerateKeyHex()
	key, _ := crypto.ParseKey(keyHex)
	box, _ := crypto.NewSecretBox(key)

	auth := core.NewAuth(st, box, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "super-secret-password"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}

	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})
	sp := core.NewStartPage(st, core.StartPageOptions{SmartLists: lib})
	srv := NewServer(auth, lib, Config{SecureCookie: true, StartPage: sp})

	// Login for Web session cookies.
	body, _ := json.Marshal(map[string]string{"username": "ogas", "password": "super-secret-password"})
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()

	mint := func(name, scope string) string {
		rawBody, _ := json.Marshal(map[string]string{"name": name, "scope": scope})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tokens", bytes.NewReader(rawBody))
		req.Header.Set("Content-Type", "application/json")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("mint token %s: %d %s", scope, rec.Code, rec.Body.String())
		}
		var out struct {
			RawToken string `json:"raw_token"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode token: %v", err)
		}
		return out.RawToken
	}

	return srv, cookies, mint("agent-ro", "read_only"), mint("agent-rw", "read_write")
}

func TestStartPageHTTPAuthAndEndpoints(t *testing.T) {
	t.Parallel()
	srv, cookies, roToken, rwToken := setupStartPageHTTP(t)
	h := srv.Handler()

	// 1. Unauthenticated requests MUST receive 401.
	for _, path := range []string{"/api/v1/start-page", "/api/v1/start-page/view"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET %s: got %d, want 401", path, rec.Code)
		}
	}

	// 2. Seed an item + SmartList via Web Session.
	itemBody, _ := json.Marshal(map[string]any{
		"url":   "https://github.com/ogas1024/markhub",
		"title": "MarkHub Repo",
	})
	itemReq := httptest.NewRequest(http.MethodPost, "/api/v1/items", bytes.NewReader(itemBody))
	itemReq.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		itemReq.AddCookie(c)
	}
	itemRec := httptest.NewRecorder()
	h.ServeHTTP(itemRec, itemReq)
	if itemRec.Code != http.StatusCreated {
		t.Fatalf("create item: %d %s", itemRec.Code, itemRec.Body.String())
	}

	slBody, _ := json.Marshal(map[string]any{
		"name":       "GitHub 仓库",
		"query_text": "platform=github AND kind=repo",
	})
	slReq := httptest.NewRequest(http.MethodPost, "/api/v1/smartlists", bytes.NewReader(slBody))
	slReq.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		slReq.AddCookie(c)
	}
	slRec := httptest.NewRecorder()
	h.ServeHTTP(slRec, slReq)
	if slRec.Code != http.StatusCreated {
		t.Fatalf("create smartlist: %d %s", slRec.Code, slRec.Body.String())
	}
	var createdSL struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(slRec.Body.Bytes(), &createdSL); err != nil {
		t.Fatalf("decode smartlist: %v", err)
	}

	// 3. Read-only token can GET /api/v1/start-page, but gets 403 on PUT.
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/start-page", nil)
	getReq.Header.Set("Authorization", "Bearer "+roToken)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("RO GET /start-page: %d %s", getRec.Code, getRec.Body.String())
	}

	updatePayload, _ := json.Marshal(map[string]any{
		"schema_version":    1,
		"default_preset_id": "work",
		"presets": []map[string]any{
			{
				"id":   "work",
				"name": "工作",
				"modules": map[string]any{
					"search": map[string]any{"enabled": true, "autofocus": true},
					"quick_links": map[string]any{
						"enabled": true,
						"columns": 2,
						"groups": []map[string]any{
							{
								"id":    "core",
								"title": "常用",
								"links": []map[string]any{
									{"title": "工作台", "url": "/"},
								},
							},
						},
					},
					"smartlists": map[string]any{
						"enabled": true,
						"columns": 1,
						"sections": []map[string]any{
							{"smartlist_id": createdSL.ID, "limit": 6},
						},
					},
				},
				"custom_css": ".mh-start-page { --mh-start-max-width: 1000px; }",
			},
		},
	})

	roPutReq := httptest.NewRequest(http.MethodPut, "/api/v1/start-page", bytes.NewReader(updatePayload))
	roPutReq.Header.Set("Content-Type", "application/json")
	roPutReq.Header.Set("Authorization", "Bearer "+roToken)
	roPutRec := httptest.NewRecorder()
	h.ServeHTTP(roPutRec, roPutReq)
	if roPutRec.Code != http.StatusForbidden {
		t.Fatalf("RO PUT /start-page: got %d, want 403", roPutRec.Code)
	}

	// 4. Read-write token can PUT /api/v1/start-page.
	rwPutReq := httptest.NewRequest(http.MethodPut, "/api/v1/start-page", bytes.NewReader(updatePayload))
	rwPutReq.Header.Set("Content-Type", "application/json")
	rwPutReq.Header.Set("Authorization", "Bearer "+rwToken)
	rwPutRec := httptest.NewRecorder()
	h.ServeHTTP(rwPutRec, rwPutReq)
	if rwPutRec.Code != http.StatusOK {
		t.Fatalf("RW PUT /start-page: %d %s", rwPutRec.Code, rwPutRec.Body.String())
	}

	// 5. GET /api/v1/start-page/view returns active preset and hydrated SmartList items.
	viewReq := httptest.NewRequest(http.MethodGet, "/api/v1/start-page/view?preset=work", nil)
	for _, c := range cookies {
		viewReq.AddCookie(c)
	}
	viewRec := httptest.NewRecorder()
	h.ServeHTTP(viewRec, viewReq)
	if viewRec.Code != http.StatusOK {
		t.Fatalf("GET /start-page/view: %d %s", viewRec.Code, viewRec.Body.String())
	}
	var viewBody struct {
		ActivePreset struct {
			ID        string `json:"id"`
			CustomCSS string `json:"custom_css"`
		} `json:"active_preset"`
		SmartListSections []struct {
			SmartListID string `json:"smartlist_id"`
			Title       string `json:"title"`
			Total       int64  `json:"total"`
			Items       []struct {
				Title string `json:"title"`
			} `json:"items"`
		} `json:"smartlist_sections"`
	}
	if err := json.Unmarshal(viewRec.Body.Bytes(), &viewBody); err != nil {
		t.Fatalf("decode view: %v", err)
	}
	if viewBody.ActivePreset.ID != "work" || !strings.Contains(viewBody.ActivePreset.CustomCSS, "1000px") {
		t.Fatalf("unexpected active preset: %+v", viewBody.ActivePreset)
	}
	if len(viewBody.SmartListSections) != 1 || viewBody.SmartListSections[0].Total != 1 || viewBody.SmartListSections[0].Items[0].Title != "MarkHub Repo" {
		t.Fatalf("unexpected smartlist sections: %+v", viewBody.SmartListSections)
	}

	// 6. Invalid CSS payload returns 422.
	badCSS, _ := json.Marshal(map[string]any{
		"schema_version": 1,
		"presets": []map[string]any{
			{
				"id":   "work",
				"name": "工作",
				"modules": map[string]any{
					"search":      map[string]any{"enabled": true},
					"quick_links": map[string]any{"enabled": true, "columns": 2, "groups": []any{}},
					"smartlists":  map[string]any{"enabled": true, "columns": 2, "sections": []any{}},
				},
				"custom_css": `@import url("https://evil.example/a.css");`,
			},
		},
	})
	badReq := httptest.NewRequest(http.MethodPut, "/api/v1/start-page", bytes.NewReader(badCSS))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("Authorization", "Bearer "+rwToken)
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unsafe CSS PUT: got %d, want 422 (%s)", badRec.Code, badRec.Body.String())
	}
}

func TestSPAPWAStaticHeadersAndFallback(t *testing.T) {
	t.Parallel()
	memFS := fstest.MapFS{
		"webdist/index.html":           {Data: []byte("<!doctype html><html><body>ok</body></html>")},
		"webdist/manifest.webmanifest": {Data: []byte(`{"name":"MarkHub"}`)},
		"webdist/sw.js":                {Data: []byte(`self.addEventListener("fetch",()=>{});`)},
		"webdist/assets/app-abc123.js": {Data: []byte(`console.log("ok")`)},
	}
	h := newSPAHandlerFromFS(memFS, "webdist")

	// manifest.webmanifest serves explicit manifest MIME + no-cache.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/manifest+json") || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("manifest headers: code=%d ct=%q cc=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
	}

	// sw.js serves explicit JS MIME + no-cache.
	recSW := httptest.NewRecorder()
	h.ServeHTTP(recSW, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
	if recSW.Code != http.StatusOK || !strings.Contains(recSW.Header().Get("Content-Type"), "javascript") || recSW.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js headers: code=%d ct=%q cc=%q", recSW.Code, recSW.Header().Get("Content-Type"), recSW.Header().Get("Cache-Control"))
	}

	// Hashed Vite assets serve long-lived immutable cache header.
	recAsset := httptest.NewRecorder()
	h.ServeHTTP(recAsset, httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil))
	if recAsset.Code != http.StatusOK || !strings.Contains(recAsset.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset headers: code=%d cc=%q", recAsset.Code, recAsset.Header().Get("Cache-Control"))
	}

	// SPA routes (/start, /share) fall back to index.html with no-store.
	for _, route := range []string{"/start", "/share?url=https://example.com"} {
		recRoute := httptest.NewRecorder()
		h.ServeHTTP(recRoute, httptest.NewRequest(http.MethodGet, route, nil))
		if recRoute.Code != http.StatusOK || recRoute.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("SPA route %s: code=%d cc=%q", route, recRoute.Code, recRoute.Header().Get("Cache-Control"))
		}
	}
}
