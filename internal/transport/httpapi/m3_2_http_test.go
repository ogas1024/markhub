package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/adapter/forum"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/telegram"
	"github.com/ogas1024/markhub/internal/adapter/ximport"
	"github.com/ogas1024/markhub/internal/adapter/youtube"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	"github.com/ogas1024/markhub/internal/worker"
)

func TestM32TelegramAndExtendedImportsHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Mock Telegram Bot API server
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":555,"username":"markhub_live_bot","first_name":"MarkHub"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
	}))
	defer tgSrv.Close()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "markhub.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	box, err := crypto.NewSecretBox(make([]byte, 32))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	jobWorker := worker.New(st, worker.Options{PollInterval: 10 * time.Millisecond})
	auth := core.NewAuth(st, box, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "admin", "strong-pass-123"); err != nil {
		t.Fatalf("init admin: %v", err)
	}
	lib := core.NewLibrary(st, core.LibraryOptions{Jobs: jobWorker})
	imp := core.NewImporter(st, core.ImporterOptions{
		Cipher:  box,
		Jobs:    jobWorker,
		YouTube: youtube.New(youtube.Options{HTTP: httpClient}),
		X:       ximport.New(),
		Forum:   forum.New(forum.Options{HTTP: httpClient}),
	})
	for _, kind := range []string{
		domain.JobKindImportYouTube,
		domain.JobKindImportX,
		domain.JobKindImportForum,
	} {
		jobWorker.Register(kind, imp.ProcessImportJob)
	}
	if err := jobWorker.Start(ctx); err != nil {
		t.Fatalf("start worker: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = jobWorker.Stop(shutCtx)
	}()

	tgSvc := core.NewTelegram(st, core.TelegramOptions{
		Cipher:  box,
		Client:  telegram.New(telegram.Options{HTTP: httpClient}),
		Library: lib,
	})
	backupSvc := core.NewBackup(st, core.BackupOptions{
		Cipher:           box,
		TelegramReloader: tgSvc,
	})

	srv := httpapi.NewServer(auth, lib, httpapi.Config{
		Importer: imp,
		Backup:   backupSvc,
		Telegram: tgSvc,
	})
	h := srv.Handler()

	// Log in via Web Session and mint read_only + read_write tokens
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "admin",
		"password": "strong-pass-123",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	sessionCookies := loginRec.Result().Cookies()

	mintToken := func(scope string) string {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]any{
			"name":  "tok-" + scope,
			"scope": scope,
		}, nil, sessionCookies)
		if rec.Code != http.StatusCreated {
			t.Fatalf("mint %s token: %d %s", scope, rec.Code, rec.Body.String())
		}
		var out struct {
			RawToken string `json:"raw_token"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.RawToken
	}
	roHeaders := map[string]string{"Authorization": "Bearer " + mintToken("read_only")}
	rwHeaders := map[string]string{"Authorization": "Bearer " + mintToken("read_write")}

	// --- 1. Telegram Settings, Status & Test RBAC ---
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/telegram/status", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 anonymous on telegram status, got %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/telegram/status", nil, rwHeaders, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 token on telegram status, got %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/telegram/test", map[string]any{}, rwHeaders, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 token on telegram test, got %d", rec.Code)
	}

	// Test unsaved token before saving via Web Session
	testRec := doJSON(t, h, http.MethodPost, "/api/v1/telegram/test", map[string]any{
		"bot_token":    "987654:test-secret-token",
		"api_base_url": tgSrv.URL,
	}, nil, sessionCookies)
	if testRec.Code != http.StatusOK {
		t.Fatalf("telegram test failed: %d %s", testRec.Code, testRec.Body.String())
	}
	var testOut struct {
		OK          bool   `json:"ok"`
		BotUsername string `json:"bot_username"`
	}
	_ = json.Unmarshal(testRec.Body.Bytes(), &testOut)
	if !testOut.OK || testOut.BotUsername != "markhub_live_bot" {
		t.Fatalf("unexpected telegram test output: %+v", testOut)
	}

	// Save Telegram settings + new proxy scopes (youtube, forum) via PUT /api/v1/settings
	const rawBotToken = "987654:secret-do-not-expose"
	putRec := doJSON(t, h, http.MethodPut, "/api/v1/settings", map[string]any{
		"proxy": map[string]any{
			"scopes": map[string]string{
				"telegram": "direct",
				"youtube":  "direct",
				"forum":    "direct",
			},
		},
		"telegram": map[string]any{
			"enabled":              true,
			"bot_token":            rawBotToken,
			"allowed_chat_ids":     []int64{12345678},
			"poll_timeout_seconds": 25,
			"ai_recommend_enabled": true,
			"api_base_url":         tgSrv.URL,
		},
	}, nil, sessionCookies)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT settings failed: %d %s", putRec.Code, putRec.Body.String())
	}
	if strings.Contains(putRec.Body.String(), rawBotToken) {
		t.Fatal("bot token leaked in PUT /api/v1/settings response")
	}

	statusRec := doJSON(t, h, http.MethodGet, "/api/v1/telegram/status", nil, nil, sessionCookies)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("GET telegram status failed: %d %s", statusRec.Code, statusRec.Body.String())
	}
	var statusOut httpapi.TelegramStatusDTO
	_ = json.Unmarshal(statusRec.Body.Bytes(), &statusOut)
	if !statusOut.Enabled || !statusOut.Configured || statusOut.AllowedChatCount != 1 {
		t.Fatalf("unexpected telegram status DTO: %+v", statusOut)
	}

	// --- 2. Extended Importers Auth & End-to-End ---
	for _, path := range []string{"/api/v1/imports/youtube", "/api/v1/imports/x", "/api/v1/imports/forum"} {
		if rec := doJSON(t, h, http.MethodPost, path, map[string]any{}, roHeaders, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 read_only token on %s, got %d", path, rec.Code)
		}
	}

	// YouTube Watch Later extension JSON push via read_write token
	ytRec := doJSON(t, h, http.MethodPost, "/api/v1/imports/youtube", map[string]any{
		"mode": "json",
		"data": map[string]any{
			"playlists": []map[string]any{
				{
					"title": "Watch Later",
					"items": []map[string]any{
						{"video_id": "dQw4w9WgXcQ", "title": "Watch Later Demo", "channel": "DemoChannel", "duration": "04:20"},
					},
				},
			},
		},
		"group_as_draft_tag": true,
		"skip_thumbnails":    true,
	}, rwHeaders, nil)
	if ytRec.Code != http.StatusAccepted {
		t.Fatalf("POST /imports/youtube: got %d %s", ytRec.Code, ytRec.Body.String())
	}
	var ytJob httpapi.ImportJobDTO
	_ = json.Unmarshal(ytRec.Body.Bytes(), &ytJob)
	ytDone := waitForImportJobDone(t, h, ytJob.ID, rwHeaders)
	if ytDone.Status != "done" || ytDone.Report.Created != 1 {
		t.Fatalf("unexpected youtube job result: %+v", ytDone)
	}

	// X twitter-web-exporter JSON push via read_write token
	xRec := doJSON(t, h, http.MethodPost, "/api/v1/imports/x", map[string]any{
		"data": []map[string]any{
			{"id": "1900000000000000001", "screen_name": "karpathy", "full_text": "Hello from X bookmarks", "bookmark_folder": "AI"},
		},
		"group_as_draft_tag": true,
		"skip_thumbnails":    true,
	}, rwHeaders, nil)
	if xRec.Code != http.StatusAccepted {
		t.Fatalf("POST /imports/x: got %d %s", xRec.Code, xRec.Body.String())
	}
	var xJob httpapi.ImportJobDTO
	_ = json.Unmarshal(xRec.Body.Bytes(), &xJob)
	xDone := waitForImportJobDone(t, h, xJob.ID, rwHeaders)
	if xDone.Status != "done" || xDone.Report.Created != 1 {
		t.Fatalf("unexpected x job result: %+v", xDone)
	}

	// Forum Discourse bookmarks JSON + NodeSeek push
	forumRec := doJSON(t, h, http.MethodPost, "/api/v1/imports/forum", map[string]any{
		"mode":       "file",
		"forum_type": "discourse",
		"base_url":   "https://linux.do",
		"data": map[string]any{
			"user_bookmark_list": map[string]any{
				"bookmarks": []map[string]any{
					{"id": 1, "topic_id": 999001, "post_number": 5, "title": "Linux.DO Topic", "slug": "demo", "category_name": "资源荟萃"},
				},
			},
		},
		"group_as_draft_tag": true,
		"skip_thumbnails":    true,
	}, rwHeaders, nil)
	if forumRec.Code != http.StatusAccepted {
		t.Fatalf("POST /imports/forum: got %d %s", forumRec.Code, forumRec.Body.String())
	}
	var forumJob httpapi.ImportJobDTO
	_ = json.Unmarshal(forumRec.Body.Bytes(), &forumJob)
	forumDone := waitForImportJobDone(t, h, forumJob.ID, rwHeaders)
	if forumDone.Status != "done" || forumDone.Report.Created != 1 {
		t.Fatalf("unexpected forum job result: %+v", forumDone)
	}
}
