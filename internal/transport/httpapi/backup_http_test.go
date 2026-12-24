package httpapi_test

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/webdav"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	"github.com/ogas1024/markhub/internal/urlnorm"
	"github.com/ogas1024/markhub/internal/worker"
)

type httpMockDAV struct {
	mu      sync.Mutex
	user    string
	pass    string
	dirs    map[string]bool
	files   map[string][]byte
	deleted []string
}

func newHTTPMockDAV(user, pass string) *httpMockDAV {
	return &httpMockDAV{
		user:  user,
		pass:  pass,
		dirs:  map[string]bool{"/dav": true},
		files: make(map[string][]byte),
	}
}

func (m *httpMockDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u, p, ok := r.BasicAuth()
	if !ok || u != m.user || p != m.pass {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	clean := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
	m.mu.Lock()
	defer m.mu.Unlock()

	switch r.Method {
	case "MKCOL":
		if m.dirs[clean] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !m.dirs[path.Dir(clean)] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		m.dirs[clean] = true
		w.WriteHeader(http.StatusCreated)

	case http.MethodPut:
		if !m.dirs[path.Dir(clean)] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		m.files[clean] = data
		w.WriteHeader(http.StatusCreated)

	case "PROPFIND":
		if !m.dirs[clean] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
		fmt.Fprintf(&sb, `<d:response><d:href>%s/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, clean)
		var keys []string
		for k := range m.files {
			if path.Dir(k) == clean {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&sb,
				`<d:response><d:href>%s</d:href><d:propstat><d:prop><d:getcontentlength>%d</d:getcontentlength><d:getlastmodified>%s</d:getlastmodified><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`,
				k, len(m.files[k]), time.Now().UTC().Format(http.TimeFormat),
			)
		}
		sb.WriteString(`</d:multistatus>`)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = io.WriteString(w, sb.String())

	case http.MethodDelete:
		if _, exists := m.files[clean]; !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(m.files, clean)
		m.deleted = append(m.deleted, path.Base(clean))
		w.WriteHeader(http.StatusNoContent)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newS5aTestStack(t *testing.T, davHandler http.Handler, nowFn func() time.Time) (http.Handler, *worker.Runner, *http.Cookie, string, string) {
	t.Helper()
	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "s5a.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hexKey, err := crypto.GenerateKeyHex()
	if err != nil {
		t.Fatal(err)
	}
	key, err := crypto.ParseKey(hexKey)
	if err != nil {
		t.Fatal(err)
	}
	box, err := crypto.NewSecretBox(key)
	if err != nil {
		t.Fatal(err)
	}

	jobWorker := worker.New(st, worker.Options{
		PollInterval:      10 * time.Millisecond,
		CronCheckInterval: 50 * time.Millisecond,
		CronLocation:      time.UTC,
		Now:               nowFn,
	})

	hc := proxyhttp.New(proxyhttp.Options{
		ConfigProvider:      st.GetProxyConfig,
		AllowPrivateTargets: true,
	})
	t.Cleanup(hc.CloseIdleConnections)

	var davClient core.WebDAVClient
	if davHandler != nil {
		davClient = webdav.New(webdav.Options{HTTP: hc})
	} else {
		davClient = webdav.New(webdav.Options{HTTP: hc})
	}

	auth := core.NewAuth(st, box, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "super-secret-password"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}
	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault(), Now: nowFn})
	structSvc := core.NewStructure(st, core.StructureOptions{Now: nowFn})
	backupSvc := core.NewBackup(st, core.BackupOptions{
		Now:          nowFn,
		CronLocation: time.UTC,
		Cipher:       box,
		WebDAV:       davClient,
		Jobs:         jobWorker,
		Scheduler:    jobWorker,
	})
	jobWorker.Register(domain.JobKindBackupWebDAV, backupSvc.ProcessWebDAVBackupJob)
	jobWorker.RegisterCron("webdav_backup", backupSvc.WebDAVCronSpec, func(cronCtx context.Context, scheduledAt time.Time) error {
		_, err := backupSvc.EnqueueScheduledWebDAVBackup(cronCtx, scheduledAt)
		return err
	})

	srv := httpapi.NewServer(auth, lib, httpapi.Config{
		Structure: structSvc,
		Backup:    backupSvc,
	})
	h := srv.Handler()

	// Login Web Session & mint RO/RW tokens.
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	sessCookie := loginRec.Result().Cookies()[0]

	roRec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]any{
		"name": "ro-cli", "scope": "read_only",
	}, nil, []*http.Cookie{sessCookie})
	var roResp struct {
		RawToken string `json:"raw_token"`
	}
	_ = json.Unmarshal(roRec.Body.Bytes(), &roResp)

	rwRec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]any{
		"name": "rw-cli", "scope": "read_write",
	}, nil, []*http.Cookie{sessCookie})
	var rwResp struct {
		RawToken string `json:"raw_token"`
	}
	_ = json.Unmarshal(rwRec.Body.Bytes(), &rwResp)

	return h, jobWorker, sessCookie, roResp.RawToken, rwResp.RawToken
}

func TestS5aHTTPAuthMatrixExportRestoreAndWebDAVEndToEndA08(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	mockDAV := newHTTPMockDAV("user@example.com", "jy-app-pass-42")
	davSrv := httptest.NewServer(mockDAV)
	defer davSrv.Close()

	var clockMu sync.Mutex
	curTime := time.Date(2026, 12, 23, 3, 59, 0, 0, time.UTC)
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}

	h, jobWorker, sessCookie, roToken, rwToken := newS5aTestStack(t, mockDAV, getNow)
	roHdr := map[string]string{"Authorization": "Bearer " + roToken}
	rwHdr := map[string]string{"Authorization": "Bearer " + rwToken}
	sessCookies := []*http.Cookie{sessCookie}

	// 1. Auth matrix checks (A01/A08 security invariants).
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/settings", nil},
		{http.MethodPut, "/api/v1/settings", map[string]any{"ui": map[string]any{"language": "en"}}},
		{http.MethodPost, "/api/v1/import/restore", map[string]any{"schema_version": 1}},
		{http.MethodPost, "/api/v1/backups/webdav/run", nil},
		{http.MethodGet, "/api/v1/backups/webdav/history", nil},
	} {
		if rec := doJSON(t, h, tc.method, tc.path, tc.body, nil, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s: got %d want 401", tc.method, tc.path, rec.Code)
		}
		if rec := doJSON(t, h, tc.method, tc.path, tc.body, roHdr, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("read_only token %s %s: got %d want 403", tc.method, tc.path, rec.Code)
		}
		if rec := doJSON(t, h, tc.method, tc.path, tc.body, rwHdr, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("read_write token %s %s: got %d want 403", tc.method, tc.path, rec.Code)
		}
	}
	// Anonymous export/full -> 401; read_only token export/full -> 200.
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/export/full", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET /export/full: got %d want 401", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/export/full", nil, roHdr, nil); rec.Code != http.StatusOK {
		t.Fatalf("read_only GET /export/full: got %d want 200 body=%s", rec.Code, rec.Body.String())
	}

	// 2. Seed library data via HTTP APIs (folder, tag, item, guide, snapshot).
	fRec := doJSON(t, h, http.MethodPost, "/api/v1/folders", map[string]any{"name": "网络", "icon": "globe"}, nil, sessCookies)
	if fRec.Code != http.StatusCreated {
		t.Fatalf("create folder: %d %s", fRec.Code, fRec.Body.String())
	}
	var folderDTO struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(fRec.Body.Bytes(), &folderDTO)

	tRec := doJSON(t, h, http.MethodPost, "/api/v1/tags", map[string]any{
		"name": "tech/proxy", "aliases": []string{"代理", "mihomo"}, "status": "formal",
	}, nil, sessCookies)
	if tRec.Code != http.StatusCreated {
		t.Fatalf("create tag: %d %s", tRec.Code, tRec.Body.String())
	}
	var tagDTO struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(tRec.Body.Bytes(), &tagDTO)

	iRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":       "https://github.com/MetaCubeX/mihomo",
		"title":     "Mihomo Proxy",
		"note":      "家用代理核心",
		"folder_id": folderDTO.ID,
		"tag_ids":   []string{tagDTO.ID},
	}, nil, sessCookies)
	if iRec.Code != http.StatusCreated {
		t.Fatalf("create item: %d %s", iRec.Code, iRec.Body.String())
	}

	if rec := doJSON(t, h, http.MethodPut, "/api/v1/guide", map[string]any{"markdown": "# 我的规则"}, nil, sessCookies); rec.Code != http.StatusOK {
		t.Fatalf("put guide: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/snapshots", map[string]any{"label": "baseline"}, nil, sessCookies); rec.Code != http.StatusCreated {
		t.Fatalf("create snapshot: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Configure Settings (Proxy + WebDAV pointing to local Mock WebDAV server + UI prefs) and verify masked GET.
	setRec := doJSON(t, h, http.MethodPut, "/api/v1/settings", map[string]any{
		"proxy": map[string]any{
			"default_url": "http://127.0.0.1:7890",
			"scopes":      map[string]string{"webdav": "direct"},
			"no_proxy":    []string{"hdslb.com"},
		},
		"webdav": map[string]any{
			"enabled":         true,
			"url":             davSrv.URL + "/dav/",
			"username":        "user@example.com",
			"password":        "jy-app-pass-42",
			"remote_path":     "/MarkHub/backups",
			"cron":            "0 4 * * *",
			"retention_count": 2,
		},
		"ui": map[string]any{
			"language": "zh-CN",
			"theme":    "dark",
		},
	}, nil, sessCookies)
	if setRec.Code != http.StatusOK {
		t.Fatalf("PUT /settings: %d %s", setRec.Code, setRec.Body.String())
	}
	if strings.Contains(setRec.Body.String(), "jy-app-pass-42") {
		t.Fatalf("PUT /settings response leaked plaintext password: %s", setRec.Body.String())
	}

	getSetRec := doJSON(t, h, http.MethodGet, "/api/v1/settings", nil, nil, sessCookies)
	if getSetRec.Code != http.StatusOK {
		t.Fatalf("GET /settings: %d %s", getSetRec.Code, getSetRec.Body.String())
	}
	if strings.Contains(getSetRec.Body.String(), "jy-app-pass-42") {
		t.Fatalf("GET /settings leaked plaintext password")
	}
	var settingsDTO httpapi.SettingsDTO
	if err := json.Unmarshal(getSetRec.Body.Bytes(), &settingsDTO); err != nil {
		t.Fatalf("unmarshal settings: %v", err)
	}
	if !settingsDTO.WebDAV.PasswordSet || !settingsDTO.WebDAV.Enabled || settingsDTO.WebDAV.RetentionCount != 2 || settingsDTO.UI.Language != "zh-CN" {
		t.Fatalf("unexpected settings DTO: %+v", settingsDTO)
	}

	// 4. Test scheduled cron backup (03:59 init -> advance to 04:00 -> fires scheduled job!) + 2 manual backups
	//    with retention_count=2, verifying automatic pruning of the oldest archive on Mock WebDAV Server!
	fired, _ := jobWorker.TickSchedules(ctx)
	if fired != 0 {
		t.Fatalf("expected 0 cron triggers at 03:59, got %d", fired)
	}
	clockMu.Lock()
	curTime = time.Date(2026, 12, 23, 4, 0, 0, 0, time.UTC)
	clockMu.Unlock()
	fired, _ = jobWorker.TickSchedules(ctx)
	if fired != 1 {
		t.Fatalf("expected 1 cron trigger at 04:00, got %d", fired)
	}
	if ok, err := jobWorker.ProcessOne(ctx); err != nil || !ok {
		t.Fatalf("ProcessOne scheduled backup: ok=%v err=%v", ok, err)
	}

	// Two more manual backups at +1h and +2h (total 3 uploads -> retention=2 prunes the first 04:00 archive).
	for _, hour := range []int{5, 6} {
		clockMu.Lock()
		curTime = time.Date(2026, 12, 23, hour, 0, 0, 0, time.UTC)
		clockMu.Unlock()

		runRec := doJSON(t, h, http.MethodPost, "/api/v1/backups/webdav/run", nil, nil, sessCookies)
		if runRec.Code != http.StatusAccepted {
			t.Fatalf("POST /backups/webdav/run hour=%d: %d %s", hour, runRec.Code, runRec.Body.String())
		}
		if ok, err := jobWorker.ProcessOne(ctx); err != nil || !ok {
			t.Fatalf("ProcessOne manual backup hour=%d: ok=%v err=%v", hour, ok, err)
		}
	}

	histRec := doJSON(t, h, http.MethodGet, "/api/v1/backups/webdav/history", nil, nil, sessCookies)
	if histRec.Code != http.StatusOK {
		t.Fatalf("GET /backups/webdav/history: %d %s", histRec.Code, histRec.Body.String())
	}
	var histResp struct {
		Runs           []httpapi.WebDAVBackupRunDTO `json:"runs"`
		Total          int64                        `json:"total"`
		Enabled        bool                         `json:"enabled"`
		RetentionCount int                          `json:"retention_count"`
	}
	if err := json.Unmarshal(histRec.Body.Bytes(), &histResp); err != nil {
		t.Fatalf("unmarshal history: %v", err)
	}
	if histResp.Total != 3 || len(histResp.Runs) != 3 || histResp.RetentionCount != 2 {
		t.Fatalf("unexpected history response: %+v", histResp)
	}
	if histResp.Runs[2].Trigger != "scheduled" || histResp.Runs[0].Trigger != "manual" || histResp.Runs[0].Status != "done" {
		t.Fatalf("unexpected run triggers/statuses: newest=%+v oldest=%+v", histResp.Runs[0], histResp.Runs[2])
	}
	if len(histResp.Runs[0].Result.PrunedFiles) != 1 || histResp.Runs[0].Result.PrunedFiles[0] != "markhub-backup-20261223-040000.tar.gz" {
		t.Fatalf("expected oldest backup pruned, got: %+v", histResp.Runs[0].Result.PrunedFiles)
	}

	// Verify Mock WebDAV Server holds exactly 2 retained .tar.gz archives, and extract export.json from the latest archive!
	mockDAV.mu.Lock()
	if len(mockDAV.files) != 2 {
		t.Fatalf("expected 2 files on mock WebDAV after retention=2 pruning, got %d", len(mockDAV.files))
	}
	latestKey := "/dav/MarkHub/backups/markhub-backup-20261223-060000.tar.gz"
	archiveBytes, ok := mockDAV.files[latestKey]
	mockDAV.mu.Unlock()
	if !ok {
		t.Fatalf("missing latest archive %s on mock WebDAV", latestKey)
	}

	gzr, err := gzip.NewReader(strings.NewReader(string(archiveBytes)))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer func() { _ = gzr.Close() }()
	tr := tar.NewReader(gzr)
	var archiveExportJSON []byte
	var foundDB bool
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		if strings.Contains(hdr.Name, "thumbnail") {
			t.Fatalf("archive must not include thumbnails: %s", hdr.Name)
		}
		if hdr.Name == "export.json" {
			archiveExportJSON, err = io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
		}
		if hdr.Name == "markhub.db" && hdr.Size > 0 {
			foundDB = true
		}
	}
	if !foundDB || len(archiveExportJSON) == 0 {
		t.Fatalf("archive missing markhub.db or export.json (foundDB=%v len=%d)", foundDB, len(archiveExportJSON))
	}
	if strings.Contains(string(archiveExportJSON), "jy-app-pass-42") || strings.Contains(string(archiveExportJSON), roToken) {
		t.Fatalf("archive export.json leaked secrets!")
	}

	// 5. Full HTTP Export (json/html/csv) + Restore export.json into a completely fresh MarkHub HTTP instance!
	expJSONRec := doJSON(t, h, http.MethodGet, "/api/v1/export/full?format=json", nil, nil, sessCookies)
	if expJSONRec.Code != http.StatusOK || !strings.Contains(expJSONRec.Header().Get("Content-Disposition"), ".json") {
		t.Fatalf("GET /export/full?format=json: %d hdr=%v", expJSONRec.Code, expJSONRec.Header())
	}
	expHTMLRec := doJSON(t, h, http.MethodGet, "/api/v1/export/full?format=html", nil, nil, sessCookies)
	if expHTMLRec.Code != http.StatusOK || !strings.Contains(expHTMLRec.Body.String(), "NETSCAPE-Bookmark-file-1") {
		t.Fatalf("GET /export/full?format=html: %d", expHTMLRec.Code)
	}
	expCSVRec := doJSON(t, h, http.MethodGet, "/api/v1/export/full?format=csv", nil, nil, sessCookies)
	if expCSVRec.Code != http.StatusOK || !strings.Contains(expCSVRec.Body.String(), "Mihomo Proxy") {
		t.Fatalf("GET /export/full?format=csv: %d", expCSVRec.Code)
	}

	// Spin up fresh empty server and POST /api/v1/import/restore with the exported JSON.
	freshH, _, freshSess, _, _ := newS5aTestStack(t, nil, getNow)
	freshCookies := []*http.Cookie{freshSess}

	var restorePayload any
	if err := json.Unmarshal(expJSONRec.Body.Bytes(), &restorePayload); err != nil {
		t.Fatalf("unmarshal export json: %v", err)
	}
	restoreRec := doJSON(t, freshH, http.MethodPost, "/api/v1/import/restore", restorePayload, nil, freshCookies)
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("POST /import/restore on empty DB: %d %s", restoreRec.Code, restoreRec.Body.String())
	}
	var restoreResp httpapi.RestoreReportDTO
	if err := json.Unmarshal(restoreRec.Body.Bytes(), &restoreResp); err != nil {
		t.Fatalf("unmarshal restore report: %v", err)
	}
	if restoreResp.ItemsRestored != 1 || restoreResp.FoldersRestored != 1 || restoreResp.TagsRestored != 1 ||
		restoreResp.SnapshotsRestored != 1 || restoreResp.SearchIndexed != 1 || !restoreResp.GuideRestored {
		t.Fatalf("unexpected restore report: %+v", restoreResp)
	}

	// Verify restored item is immediately searchable via hybrid search (tag alias "mihomo" & CJK "代理").
	searchRec := doJSON(t, freshH, http.MethodGet, "/api/v1/items?q=%E4%BB%A3%E7%90%86", nil, nil, freshCookies)
	if searchRec.Code != http.StatusOK || !strings.Contains(searchRec.Body.String(), "Mihomo Proxy") {
		t.Fatalf("post-restore CJK search failed: %d %s", searchRec.Code, searchRec.Body.String())
	}

	// Second restore attempt into now-populated DB returns 409 Conflict.
	conflictRec := doJSON(t, freshH, http.MethodPost, "/api/v1/import/restore", restorePayload, nil, freshCookies)
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on non-empty restore, got %d %s", conflictRec.Code, conflictRec.Body.String())
	}
}

func TestRestoreLegacyPreV04ExportJSONHTTP(t *testing.T) {
	t.Parallel()
	now := func() time.Time { return time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC) }
	h, _, sess, _, _ := newS5aTestStack(t, nil, now)
	cookies := []*http.Cookie{sess}

	legacyBody := map[string]any{
		"schema_version":    1,
		"exported_at":       "2026-12-20T00:00:00Z",
		"structure_version": 3,
		"guide":             map[string]any{"markdown": "# Legacy"},
		"tags": []map[string]any{
			{
				"id":         "tag_01LEGACYHTTP",
				"name_en":    "tech/proxy",
				"name_zh":    "代理工具",
				"aliases":    []string{"mihomo"},
				"status":     "formal",
				"created_at": "2026-12-01T00:00:00Z",
				"updated_at": "2026-12-01T00:00:00Z",
			},
		},
		"items": []map[string]any{
			{
				"id":              "itm_01LEGACYHTTP",
				"url":             "https://github.com/MetaCubeX/mihomo",
				"canonical_key":   "github:repo:MetaCubeX/mihomo",
				"platform":        "github",
				"kind":            "repo",
				"title":           "Mihomo",
				"original_title":  "Mihomo",
				"note":            "Legacy note",
				"capture_channel": "web",
				"tag_ids":         []string{"tag_01LEGACYHTTP"},
				"created_at":      "2026-12-01T00:00:00Z",
				"updated_at":      "2026-12-01T00:00:00Z",
			},
		},
	}

	rec := doJSON(t, h, http.MethodPost, "/api/v1/import/restore", legacyBody, nil, cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /import/restore legacy pre-v0.4 payload: %d %s", rec.Code, rec.Body.String())
	}

	// Verify restored tag folded name_zh into aliases and item is searchable by it.
	searchRec := doJSON(t, h, http.MethodGet, "/api/v1/items?q=%E4%BB%A3%E7%90%86%E5%B7%A5%E5%85%B7", nil, nil, cookies)
	if searchRec.Code != http.StatusOK || !strings.Contains(searchRec.Body.String(), "Mihomo") {
		t.Fatalf("search by folded legacy name_zh over HTTP failed: %d %s", searchRec.Code, searchRec.Body.String())
	}
}
