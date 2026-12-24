package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/adapter/llm"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	"github.com/ogas1024/markhub/internal/urlnorm"
	"github.com/ogas1024/markhub/internal/worker"
)

type aiHTTPEnv struct {
	server *httptest.Server
	cookie *http.Cookie
	roTok  string
	rwTok  string
	runner *worker.Runner
}

func setupAIHTTPTest(t *testing.T) *aiHTTPEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ai_http.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, err := crypto.GenerateKeyHex()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	key, err := crypto.ParseKey(keyHex)
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	box, err := crypto.NewSecretBox(key)
	if err != nil {
		t.Fatalf("new box: %v", err)
	}

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	runner := worker.New(st, worker.Options{})
	norm := urlnorm.MustDefault()

	auth := core.NewAuth(st, box, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "admin", "strong-password-123"); err != nil {
		t.Fatalf("init admin: %v", err)
	}

	aiSvc := core.NewAI(st, core.AIOptions{
		Normalizer: norm,
		Cipher:     box,
		LLM:        llm.New(llm.Options{HTTP: httpClient}),
		Jobs:       runner,
	})
	lib := core.NewLibrary(st, core.LibraryOptions{
		Normalizer: norm,
		Jobs:       runner,
		AIEnrich:   aiSvc,
	})
	backupSvc := core.NewBackup(st, core.BackupOptions{
		Cipher:    box,
		Jobs:      runner,
		Scheduler: runner,
		AIResumer: aiSvc,
	})
	runner.Register(domain.JobKindAIEnrich, aiSvc.ProcessEnrichJob)

	apiSrv := httpapi.NewServer(auth, lib, httpapi.Config{
		Backup: backupSvc,
		AI:     aiSvc,
	})
	ts := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(ts.Close)

	// Log in via Web Session
	loginReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"strong-password-123"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginResp, err := http.DefaultClient.Do(loginReq)
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("login failed: status=%d err=%v", loginResp.StatusCode, err)
	}
	_ = loginResp.Body.Close()

	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == "markhub_session" {
			sessCookie = c
			break
		}
	}
	if sessCookie == nil {
		t.Fatalf("missing session cookie")
	}

	mintToken := func(name, scope string) string {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tokens",
			strings.NewReader(`{"name":"`+name+`","scope":"`+scope+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(sessCookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusCreated {
			t.Fatalf("mint token %s failed: err=%v", name, err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body struct {
			RawToken string `json:"raw_token"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return body.RawToken
	}

	return &aiHTTPEnv{
		server: ts,
		cookie: sessCookie,
		roTok:  mintToken("ro-agent", "read_only"),
		rwTok:  mintToken("rw-ext", "read_write"),
		runner: runner,
	}
}

func (e *aiHTTPEnv) doJSON(t *testing.T, authMode, method, path string, payload any) (*http.Response, []byte) {
	t.Helper()
	var bodyReader *bytes.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		bodyReader = bytes.NewReader(b)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, e.server.URL+path, bodyReader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	switch authMode {
	case "session":
		req.AddCookie(e.cookie)
	case "ro":
		req.Header.Set("Authorization", "Bearer "+e.roTok)
	case "rw":
		req.Header.Set("Authorization", "Bearer "+e.rwTok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp, buf.Bytes()
}

func TestAIHTTP_AuthMatrixSettingsRecommendEnrichAndFailover(t *testing.T) {
	env := setupAIHTTPTest(t)

	// 1. Auth matrix checks
	resp, _ := env.doJSON(t, "none", http.MethodGet, "/api/v1/ai/status", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 anonymous /ai/status, got %d", resp.StatusCode)
	}
	resp, _ = env.doJSON(t, "ro", http.MethodGet, "/api/v1/ai/status", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 ro /ai/status, got %d", resp.StatusCode)
	}
	resp, _ = env.doJSON(t, "ro", http.MethodPost, "/api/v1/ai/recommend", map[string]any{"url": "https://example.com"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 ro /ai/recommend, got %d", resp.StatusCode)
	}
	resp, _ = env.doJSON(t, "rw", http.MethodPost, "/api/v1/ai/test", map[string]any{"slot": "auto"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 rw /ai/test (Web session only), got %d", resp.StatusCode)
	}
	resp, _ = env.doJSON(t, "rw", http.MethodPost, "/api/v1/ai/enrichment/backfill", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 rw /ai/enrichment/backfill (Web session only), got %d", resp.StatusCode)
	}
	resp, _ = env.doJSON(t, "rw", http.MethodPost, "/api/v1/ai/enrichment/pause", map[string]any{"paused": true})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 rw /ai/enrichment/pause (Web session only), got %d", resp.StatusCode)
	}

	// Create 1 public folder + 1 private folder + 1 formal tag + 1 draft tag.
	_, pubFolderRaw := env.doJSON(t, "session", http.MethodPost, "/api/v1/folders", map[string]any{"name": "网络工具"})
	var pubFolder struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(pubFolderRaw, &pubFolder)

	_, privFolderRaw := env.doJSON(t, "session", http.MethodPost, "/api/v1/folders", map[string]any{"name": "私密账本", "is_private": true})
	var privFolder struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(privFolderRaw, &privFolder)

	_, formalTagRaw := env.doJSON(t, "session", http.MethodPost, "/api/v1/tags", map[string]any{
		"name":    "tech/proxy",
		"aliases": []string{"代理"},
		"status":  "formal",
	})
	var formalTag struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(formalTagRaw, &formalTag)

	_, draftTagRaw := env.doJSON(t, "session", http.MethodPost, "/api/v1/tags", map[string]any{
		"name":   "temp-draft",
		"status": "draft",
	})
	var draftTag struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(draftTagRaw, &draftTag)

	// 2. Mock primary (fails with 429) + fallback (succeeds).
	var primaryHits, fallbackHits atomic.Int32
	primaryMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		primaryHits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit"}}`))
	}))
	defer primaryMock.Close()

	fallbackMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		userMsg := ""
		if len(req.Messages) > 1 {
			userMsg = req.Messages[1].Content
		}

		var content string
		switch {
		case userMsg == "ping":
			content = `{"ok":true}`
		case strings.Contains(userMsg, `"formal_tags"`):
			b, _ := json.Marshal(map[string]any{
				"folder_id":     pubFolder.ID,
				"folder_reason": "网络代理相关工具",
				"tag_ids":       []string{formalTag.ID, draftTag.ID}, // draftTag MUST be filtered out!
			})
			content = string(b)
		default:
			content = `{"summary_zh":"开源自托管网络反向代理工具","keywords":["反向代理","HTTPS","VPS"]}`
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": content}}},
		})
	}))
	defer fallbackMock.Close()

	// 3. Configure AI via PUT /api/v1/settings.
	resp, settingsBody := env.doJSON(t, "session", http.MethodPut, "/api/v1/settings", map[string]any{
		"ai": map[string]any{
			"enabled":           true,
			"recommend_enabled": true,
			"enrich_enabled":    true,
			"primary": map[string]any{
				"base_url": primaryMock.URL + "/v1",
				"model":    "primary-mini",
				"api_key":  "sk-primary-test",
			},
			"fallback": map[string]any{
				"base_url": fallbackMock.URL + "/v1",
				"model":    "fallback-chat",
				"api_key":  "sk-fallback-test",
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /settings failed (%d): %s", resp.StatusCode, string(settingsBody))
	}
	if strings.Contains(string(settingsBody), "sk-primary-test") || strings.Contains(string(settingsBody), "sk-fallback-test") {
		t.Fatalf("PUT /settings leaked plaintext AI API key in response")
	}

	// 4. Test connection with auto failover (primary 429 -> fallback 200).
	resp, testBody := env.doJSON(t, "session", http.MethodPost, "/api/v1/ai/test", map[string]any{"slot": "auto"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /ai/test failed (%d): %s", resp.StatusCode, string(testBody))
	}
	var testRes struct {
		OK           bool   `json:"ok"`
		ProviderUsed string `json:"provider_used"`
		ModelUsed    string `json:"model_used"`
	}
	_ = json.Unmarshal(testBody, &testRes)
	if !testRes.OK || testRes.ProviderUsed != "fallback" || testRes.ModelUsed != "fallback-chat" {
		t.Fatalf("expected failover test OK via fallback-chat, got %+v", testRes)
	}

	// 5. Real-time recommend via RW token -> fallback succeeds, draftTag filtered out!
	resp, recBody := env.doJSON(t, "rw", http.MethodPost, "/api/v1/ai/recommend", map[string]any{
		"url":   "https://github.com/caddyserver/caddy",
		"title": "caddyserver/caddy",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /ai/recommend failed (%d): %s", resp.StatusCode, string(recBody))
	}
	var recRes struct {
		Available    bool   `json:"available"`
		ProviderUsed string `json:"provider_used"`
		Folder       *struct {
			ID string `json:"id"`
		} `json:"folder"`
		Tags []struct {
			ID string `json:"id"`
		} `json:"tags"`
	}
	_ = json.Unmarshal(recBody, &recRes)
	if !recRes.Available || recRes.ProviderUsed != "fallback" || recRes.Folder == nil || recRes.Folder.ID != pubFolder.ID {
		t.Fatalf("unexpected recommend response: %s", string(recBody))
	}
	if len(recRes.Tags) != 1 || recRes.Tags[0].ID != formalTag.ID {
		t.Fatalf("expected only formal tag returned, got %s", string(recBody))
	}

	// 6. Create public repo + private repo, test single-item enrich and private skip!
	_, pubItemRaw := env.doJSON(t, "session", http.MethodPost, "/api/v1/items", map[string]any{
		"url":   "https://github.com/caddyserver/caddy",
		"title": "caddyserver/caddy",
	})
	var pubCreated struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	_ = json.Unmarshal(pubItemRaw, &pubCreated)

	_, privItemRaw := env.doJSON(t, "session", http.MethodPost, "/api/v1/items", map[string]any{
		"url":       "https://github.com/private/vault",
		"title":     "private/vault",
		"folder_id": privFolder.ID,
	})
	var privCreated struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	_ = json.Unmarshal(privItemRaw, &privCreated)

	// Drain queued background enrichment job.
	for {
		ok, err := env.runner.ProcessOne(context.Background())
		if err != nil {
			t.Fatalf("ProcessOne: %v", err)
		}
		if !ok {
			break
		}
	}

	// Verify item got Chinese summary and is searchable via HTTP /api/v1/items?q=...
	resp, searchRaw := env.doJSON(t, "session", http.MethodGet, "/api/v1/items?q=%E5%8F%8D%E5%90%91%E4%BB%A3%E7%90%86", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(searchRaw), pubCreated.Item.ID) {
		t.Fatalf("expected enriched item in Chinese purpose search, status=%d body=%s", resp.StatusCode, string(searchRaw))
	}

	// Verify private item returns skipped_private on explicit /enrich!
	beforeCalls := fallbackHits.Load()
	resp, privEnrichRaw := env.doJSON(t, "session", http.MethodPost, "/api/v1/ai/items/"+privCreated.Item.ID+"/enrich", map[string]any{"force": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 skipped_private, got %d: %s", resp.StatusCode, string(privEnrichRaw))
	}
	if !strings.Contains(string(privEnrichRaw), `"skipped_private"`) {
		t.Fatalf("expected skipped_private status, got %s", string(privEnrichRaw))
	}
	if fallbackHits.Load() != beforeCalls {
		t.Fatalf("private item must never hit upstream LLM")
	}

	// Verify /ai/status reports enriched & private counts accurately.
	resp, statusRaw := env.doJSON(t, "ro", http.MethodGet, "/api/v1/ai/status", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /ai/status failed: %d", resp.StatusCode)
	}
	var st struct {
		Enabled             bool  `json:"enabled"`
		HasFallback         bool  `json:"has_fallback"`
		EnrichedItems       int64 `json:"enriched_items"`
		PrivateSkippedItems int64 `json:"private_skipped_items"`
	}
	_ = json.Unmarshal(statusRaw, &st)
	if !st.Enabled || !st.HasFallback || st.EnrichedItems != 1 || st.PrivateSkippedItems != 1 {
		t.Fatalf("unexpected /ai/status payload: %+v (%s)", st, string(statusRaw))
	}
	if primaryHits.Load() == 0 {
		t.Fatalf("expected primary to be attempted before fallback")
	}
}
