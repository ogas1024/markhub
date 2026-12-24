package core_test

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/urlnorm"
	"github.com/ogas1024/markhub/internal/worker"
)

type fakeWebDAVClient struct {
	mu           sync.Mutex
	files        map[string][]byte
	modTimes     map[string]time.Time
	deleted      []string
	ensureDirCnt int
}

func newFakeWebDAVClient() *fakeWebDAVClient {
	return &fakeWebDAVClient{
		files:    make(map[string][]byte),
		modTimes: make(map[string]time.Time),
	}
}

func (f *fakeWebDAVClient) EnsureDir(_ context.Context, _ domain.WebDAVConfig) error {
	f.mu.Lock()
	f.ensureDirCnt++
	f.mu.Unlock()
	return nil
}

func (f *fakeWebDAVClient) UploadFile(_ context.Context, _ domain.WebDAVConfig, filename, filePath string) error {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.files[filename] = raw
	f.modTimes[filename] = time.Now().UTC()
	f.mu.Unlock()
	return nil
}

func (f *fakeWebDAVClient) List(_ context.Context, _ domain.WebDAVConfig) ([]domain.WebDAVFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.WebDAVFile, 0, len(f.files))
	for name, data := range f.files {
		out = append(out, domain.WebDAVFile{
			Name:    name,
			Size:    int64(len(data)),
			ModTime: f.modTimes[name],
		})
	}
	return out, nil
}

func (f *fakeWebDAVClient) Delete(_ context.Context, _ domain.WebDAVConfig, filename string) error {
	f.mu.Lock()
	delete(f.files, filename)
	delete(f.modTimes, filename)
	f.deleted = append(f.deleted, filename)
	f.mu.Unlock()
	return nil
}

type fakeReloader struct {
	mu    sync.Mutex
	count int
}

func (r *fakeReloader) ReloadSchedules() {
	r.mu.Lock()
	r.count++
	r.mu.Unlock()
}

func newTestSecretBox(t *testing.T) *crypto.SecretBox {
	t.Helper()
	hexKey, err := crypto.GenerateKeyHex()
	if err != nil {
		t.Fatalf("GenerateKeyHex: %v", err)
	}
	key, err := crypto.ParseKey(hexKey)
	if err != nil {
		t.Fatalf("ParseKey: %v", err)
	}
	box, err := crypto.NewSecretBox(key)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}
	return box
}

func TestA08FullExportRestoreRoundTripAndSecretExclusion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	srcDir := t.TempDir()
	srcStore, err := store.Open(ctx, filepath.Join(srcDir, "source.db"))
	if err != nil {
		t.Fatalf("open source store: %v", err)
	}
	t.Cleanup(func() { _ = srcStore.Close() })

	box := newTestSecretBox(t)
	now := time.Date(2026, 12, 23, 8, 30, 0, 0, time.UTC)
	fixedNow := func() time.Time { return now }

	authSvc := core.NewAuth(srcStore, box, core.AuthOptions{Now: fixedNow})
	if _, err := authSvc.EnsureInitialAdmin(ctx, "ogas", "super-secret-admin-pass-123"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}
	loginRes, err := authSvc.Login(ctx, core.LoginInput{Username: "ogas", Password: "super-secret-admin-pass-123"})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	sessionPrincipal := domain.Principal{
		Method:    domain.AuthMethodSession,
		UserID:    loginRes.User.ID,
		Actor:     loginRes.User.Username,
		SessionID: loginRes.Session.ID,
	}
	rwTok, err := authSvc.CreateAPIToken(ctx, sessionPrincipal, "agent-rw", domain.ScopeReadWrite)
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	roPrincipal := roTokenPrincipal()
	rwPrincipal := rwTokenPrincipal()

	lib := core.NewLibrary(srcStore, core.LibraryOptions{Normalizer: urlnorm.MustDefault(), Now: fixedNow})
	structSvc := core.NewStructure(srcStore, core.StructureOptions{Now: fixedNow})
	backupSvc := core.NewBackup(srcStore, core.BackupOptions{
		Now:          fixedNow,
		CronLocation: time.UTC,
		Cipher:       box,
	})

	// Configure WebDAV secret & proxy so we can prove they are NEVER exported in full JSON/HTML/CSV.
	davPass := "jianguoyun-ultra-secret-password-999"
	if _, err := backupSvc.UpdateSettings(ctx, sessionPrincipal, core.UpdateSettingsInput{
		Proxy: &domain.ProxyConfig{
			DefaultURL: "http://127.0.0.1:7890",
			Scopes:     map[string]string{"webdav": "direct"},
		},
		WebDAV: &core.UpdateWebDAVSettingsInput{
			Enabled:        true,
			URL:            "https://dav.jianguoyun.com/dav/",
			Username:       "ogas@example.com",
			Password:       &davPass,
			RemotePath:     "/MarkHub/backups",
			Cron:           "0 4 * * *",
			RetentionCount: 15,
		},
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	// Seed Guide, nested Folders, 2-level bilingual Tags, active + trashed Items, Tombstone, SmartList, Snapshot.
	if _, err := structSvc.UpdateGuide(ctx, sessionPrincipal, "# MarkHub 整理指南\n- 家庭网络归入 技术/家庭网络"); err != nil {
		t.Fatalf("UpdateGuide: %v", err)
	}

	rootFolder, err := lib.CreateFolder(ctx, sessionPrincipal, core.CreateFolderInput{
		Name: "技术", Icon: "cpu", SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("CreateFolder root: %v", err)
	}
	childFolder, err := lib.CreateFolder(ctx, sessionPrincipal, core.CreateFolderInput{
		ParentID: &rootFolder.ID, Name: "家庭网络", Icon: "router", SortOrder: 2, IsPrivate: true,
	})
	if err != nil {
		t.Fatalf("CreateFolder child: %v", err)
	}

	parentTag, err := lib.CreateTag(ctx, sessionPrincipal, core.CreateTagInput{
		Name: "tech", Aliases: []string{"技术栈"}, Status: domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag parent: %v", err)
	}
	childTag, err := lib.CreateTag(ctx, sessionPrincipal, core.CreateTagInput{
		ParentID:    &parentTag.ID,
		Name:        "tech/soft-router",
		Aliases:     []string{"软路由", "openwrt", "旁路由"},
		Status:      domain.TagStatusFormal,
		Description: "家庭网关与路由配置",
	})
	if err != nil {
		t.Fatalf("CreateTag child: %v", err)
	}
	draftTag, err := lib.CreateTag(ctx, sessionPrincipal, core.CreateTagInput{
		Name: "draft-ai", Aliases: []string{"草稿AI"}, Status: domain.TagStatusDraft,
	})
	if err != nil {
		t.Fatalf("CreateTag draft: %v", err)
	}

	active1Res, err := lib.CreateItem(ctx, sessionPrincipal, core.CreateItemInput{
		URL:            "https://github.com/immortalwrt/immortalwrt",
		Title:          "ImmortalWrt 固件",
		Note:           "主力软路由系统，支持 <script>alert(1)</script> 转义测试",
		FolderID:       &childFolder.ID,
		TagIDs:         []string{childTag.ID, draftTag.ID},
		Keywords:       "router openwrt gateway",
		MetaJSON:       `{"language":"C","stars":9000,"readme":"一键部署 OpenWrt 旁路由网关与 Go 工具链"}`,
		CaptureChannel: domain.ChannelImport,
	})
	if err != nil {
		t.Fatalf("CreateItem active1: %v", err)
	}
	active1 := active1Res.Item

	inboxItemRes, err := lib.CreateItem(ctx, sessionPrincipal, core.CreateItemInput{
		URL:            "https://www.bilibili.com/video/BV1xx411c7mD?p=2",
		Title:          "B站软路由教程",
		Note:           "分 P2 讲 DHCP",
		TagIDs:         []string{childTag.ID},
		CaptureChannel: domain.ChannelWeb,
	})
	if err != nil {
		t.Fatalf("CreateItem inboxItem: %v", err)
	}
	inboxItem := inboxItemRes.Item

	trashedItemRes, err := lib.CreateItem(ctx, sessionPrincipal, core.CreateItemInput{
		URL:            "https://example.com/in-trash",
		Title:          "Trashed Bookmark",
		CaptureChannel: domain.ChannelWeb,
	})
	if err != nil {
		t.Fatalf("CreateItem trashedItem: %v", err)
	}
	trashedItem := trashedItemRes.Item
	if err := lib.SoftDeleteItem(ctx, sessionPrincipal, trashedItem.ID); err != nil {
		t.Fatalf("SoftDeleteItem: %v", err)
	}

	purgedItemRes, err := lib.CreateItem(ctx, sessionPrincipal, core.CreateItemInput{
		URL:            "https://github.com/example/purged-repo",
		Title:          "Purged Repo",
		CaptureChannel: domain.ChannelImport,
	})
	if err != nil {
		t.Fatalf("CreateItem purgedItem: %v", err)
	}
	purgedItem := purgedItemRes.Item
	if err := lib.SoftDeleteItem(ctx, sessionPrincipal, purgedItem.ID); err != nil {
		t.Fatalf("SoftDeleteItem purged: %v", err)
	}
	if _, err := lib.PurgeItem(ctx, sessionPrincipal, purgedItem.ID); err != nil {
		t.Fatalf("PurgeItem: %v", err)
	}

	if _, err := structSvc.CreateManualSnapshot(ctx, sessionPrincipal, "pre-export snapshot"); err != nil {
		t.Fatalf("CreateManualSnapshot: %v", err)
	}

	// Export JSON (allowed for RO token as well as Web Session).
	jsonArt, err := backupSvc.ExportFull(ctx, roPrincipal, "json")
	if err != nil {
		t.Fatalf("ExportFull json: %v", err)
	}
	rawStr := string(jsonArt.Data)
	for _, forbidden := range []string{
		"super-secret-admin-pass-123",
		loginRes.RawSessionToken,
		loginRes.Session.ID,
		rwTok.RawToken,
		rwTok.Token.ID,
		davPass,
		"127.0.0.1:7890",
		"webdav_config_enc",
	} {
		if strings.Contains(rawStr, forbidden) {
			t.Fatalf("full JSON export leaked sensitive string %q", forbidden)
		}
	}

	// Verify HTML and CSV exports exclude trashed items, escape HTML, and contain active bookmarks.
	htmlArt, err := backupSvc.ExportFull(ctx, sessionPrincipal, "html")
	if err != nil {
		t.Fatalf("ExportFull html: %v", err)
	}
	htmlStr := string(htmlArt.Data)
	if !strings.Contains(htmlStr, "<!DOCTYPE NETSCAPE-Bookmark-file-1>") ||
		!strings.Contains(htmlStr, "ImmortalWrt 固件") ||
		!strings.Contains(htmlStr, "&lt;script&gt;alert(1)&lt;/script&gt;") ||
		!strings.Contains(htmlStr, "B站软路由教程") ||
		strings.Contains(htmlStr, "Trashed Bookmark") ||
		strings.Contains(htmlStr, davPass) {
		t.Fatalf("unexpected HTML export contents:\n%s", htmlStr)
	}

	csvArt, err := backupSvc.ExportFull(ctx, sessionPrincipal, "csv")
	if err != nil {
		t.Fatalf("ExportFull csv: %v", err)
	}
	csvRows, err := csv.NewReader(strings.NewReader(string(csvArt.Data))).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV export: %v", err)
	}
	// Header + 2 active items (trashed excluded).
	if len(csvRows) != 3 {
		t.Fatalf("expected 3 CSV rows (header + 2 active items), got %d", len(csvRows))
	}
	if csvRows[1][6] != "技术/家庭网络" {
		t.Fatalf("expected nested folder_path 技术/家庭网络, got %q", csvRows[1][6])
	}

	// Guard: API tokens (even read_write) MUST be forbidden from restoring.
	if _, err := backupSvc.RestoreFullJSON(ctx, rwPrincipal, jsonArt.Data); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for token restore, got %v", err)
	}
	// Guard: restoring into non-empty DB returns ErrConflict.
	if _, err := backupSvc.RestoreFullJSON(ctx, sessionPrincipal, jsonArt.Data); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for non-empty DB restore, got %v", err)
	}

	// Restore into a brand-new empty DB (with an admin session already present, simulating a fresh VPS).
	// Also test nested SmartList round-trip by injecting a parent/child SmartList pair into the export payload.
	var withSL domain.FullExport
	if err := json.Unmarshal(jsonArt.Data, &withSL); err != nil {
		t.Fatalf("unmarshal export for smartlist injection: %v", err)
	}
	parentSLID := domain.NewID("smt")
	childSLID := domain.NewID("smt")
	// Put child BEFORE parent intentionally to prove restore topological sorting works!
	withSL.SmartLists = []domain.ExportSmartList{
		{
			ID:           childSLID,
			ParentID:     &parentSLID,
			Name:         "B站软路由视频",
			Icon:         "video",
			QueryASTJSON: `{"and":[{"field":"platform","op":"eq","value":"bilibili"},{"field":"tag_id","op":"eq","value":"` + childTag.ID + `"}]}`,
			ViewMode:     "card",
			SortBy:       "created_at",
			SortDir:      "desc",
			SortOrder:    2,
			CreatedAt:    now,
			UpdatedAt:    now,
		},
		{
			ID:           parentSLID,
			Name:         "B站视频",
			Icon:         "tv",
			QueryASTJSON: `{"field":"kind","op":"eq","value":"video"}`,
			ViewMode:     "card",
			SortBy:       "created_at",
			SortDir:      "desc",
			SortOrder:    1,
			CreatedAt:    now,
			UpdatedAt:    now,
		},
	}
	withSLBytes, err := json.Marshal(withSL)
	if err != nil {
		t.Fatalf("marshal withSL: %v", err)
	}

	dstDir := t.TempDir()
	dstStore, err := store.Open(ctx, filepath.Join(dstDir, "restored.db"))
	if err != nil {
		t.Fatalf("open dst store: %v", err)
	}
	t.Cleanup(func() { _ = dstStore.Close() })

	dstBackup := core.NewBackup(dstStore, core.BackupOptions{Now: fixedNow, Cipher: box})
	dstLib := core.NewLibrary(dstStore, core.LibraryOptions{Normalizer: urlnorm.MustDefault(), Now: fixedNow})

	report, err := dstBackup.RestoreFullJSON(ctx, sessionPrincipal, withSLBytes)
	if err != nil {
		t.Fatalf("RestoreFullJSON into empty DB: %v", err)
	}
	if report.FoldersRestored != 2 || report.TagsRestored != 3 || report.ItemsRestored != 3 ||
		report.TrashedItemsRestored != 1 || report.SmartListsRestored != 2 ||
		report.SnapshotsRestored != 1 || report.TombstonesRestored != 1 ||
		report.SearchIndexed != 3 || !report.GuideRestored {
		t.Fatalf("unexpected restore report: %+v", report)
	}

	// Re-export from restored DB and verify exact item-for-item equality (including nested SmartLists)!
	reExportArt, err := dstBackup.ExportFull(ctx, sessionPrincipal, "json")
	if err != nil {
		t.Fatalf("ExportFull from restored DB: %v", err)
	}
	var dstExp domain.FullExport
	if err := json.Unmarshal(reExportArt.Data, &dstExp); err != nil {
		t.Fatalf("unmarshal dst export: %v", err)
	}
	// Normalize SmartList order (parent sort_order=1 before child sort_order=2) for exact DeepEqual check.
	withSL.SmartLists = []domain.ExportSmartList{withSL.SmartLists[1], withSL.SmartLists[0]}
	if !reflect.DeepEqual(withSL, dstExp) {
		t.Fatalf("restored DB export differs from source export!\nsrc=%+v\ndst=%+v", withSL, dstExp)
	}

	// Verify hybrid search (short 2-char token + >=3-char CJK trigram + tag alias) works immediately after restore!
	shortSearch, err := dstLib.ListItems(ctx, sessionPrincipal, domain.ItemFilter{Query: "Go"})
	if err != nil || len(shortSearch.Items) != 1 || shortSearch.Items[0].ID != active1.ID {
		t.Fatalf("post-restore short-term search 'Go': len=%d err=%v", len(shortSearch.Items), err)
	}
	aliasSearch, err := dstLib.ListItems(ctx, sessionPrincipal, domain.ItemFilter{Query: "openwrt"})
	if err != nil || len(aliasSearch.Items) != 2 {
		t.Fatalf("post-restore trigram alias search 'openwrt': len=%d err=%v", len(aliasSearch.Items), err)
	}
	inboxRes, err := dstLib.ListItems(ctx, sessionPrincipal, domain.ItemFilter{Inbox: true})
	if err != nil || len(inboxRes.Items) != 1 || inboxRes.Items[0].ID != inboxItem.ID {
		t.Fatalf("post-restore inbox lookup: len=%d err=%v", len(inboxRes.Items), err)
	}

	// Validation: unsupported schema_version rejected cleanly.
	if _, err := dstBackup.RestoreFullJSON(ctx, sessionPrincipal, []byte(`{"schema_version": 99}`)); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for schema_version=99, got %v", err)
	}
}

func TestSettingsEncryptionMaskingAndValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	box := newTestSecretBox(t)
	reloader := &fakeReloader{}
	now := time.Date(2026, 12, 23, 3, 30, 0, 0, time.UTC)
	svc := core.NewBackup(st, core.BackupOptions{
		Now:          func() time.Time { return now },
		CronLocation: time.UTC,
		Cipher:       box,
		Scheduler:    reloader,
	})

	webSess := webSessionPrincipal()
	rwToken := rwTokenPrincipal()

	// API tokens forbidden from reading or writing settings.
	if _, err := svc.GetSettings(ctx, rwToken); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for token GetSettings, got %v", err)
	}
	if _, err := svc.UpdateSettings(ctx, rwToken, core.UpdateSettingsInput{UI: &domain.UIPrefs{Language: "en"}}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for token UpdateSettings, got %v", err)
	}

	// Save encrypted WebDAV + proxy + UI settings.
	secret := "app-password-xyz-987"
	got, err := svc.UpdateSettings(ctx, webSess, core.UpdateSettingsInput{
		Proxy: &domain.ProxyConfig{
			DefaultURL: "socks5://127.0.0.1:7890",
			Scopes:     map[string]string{"github": "http://127.0.0.1:7890", "webdav": "direct"},
			NoProxy:    []string{"hdslb.com", ".bilibili.com"},
		},
		WebDAV: &core.UpdateWebDAVSettingsInput{
			Enabled:        true,
			URL:            "https://dav.jianguoyun.com/dav/",
			Username:       "ogas@example.com",
			Password:       &secret,
			RemotePath:     "MarkHub/backups/",
			Cron:           "0 4 * * *",
			RetentionCount: 14,
		},
		UI: &domain.UIPrefs{
			Language: "zh-CN",
			Theme:    "dark",
		},
	})
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if !got.WebDAV.PasswordSet || got.WebDAV.RemotePath != "/MarkHub/backups" || got.WebDAV.RetentionCount != 14 {
		t.Fatalf("unexpected masked webdav settings: %+v", got.WebDAV)
	}
	if got.WebDAV.NextRunAt == nil || !got.WebDAV.NextRunAt.Equal(time.Date(2026, 12, 23, 4, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected NextRunAt: %v", got.WebDAV.NextRunAt)
	}
	if reloader.count != 1 {
		t.Fatalf("expected scheduler ReloadSchedules to be called once, got %d", reloader.count)
	}

	// Verify DB row app_settings["webdav_config_enc"] is encrypted (no plaintext password or username).
	rawEnc, _, found, err := st.GetAppSettingRaw(ctx, "webdav_config_enc")
	if err != nil || !found {
		t.Fatalf("GetAppSettingRaw webdav_config_enc: found=%v err=%v", found, err)
	}
	if strings.Contains(rawEnc, secret) || strings.Contains(rawEnc, "ogas@example.com") {
		t.Fatalf("webdav_config_enc stored plaintext credentials: %s", rawEnc)
	}

	// Updating retention/cron without resending password preserves existing password!
	got2, err := svc.UpdateSettings(ctx, webSess, core.UpdateSettingsInput{
		WebDAV: &core.UpdateWebDAVSettingsInput{
			Enabled:        true,
			URL:            "https://dav.jianguoyun.com/dav/",
			Username:       "ogas@example.com",
			RemotePath:     "/MarkHub/backups",
			Cron:           "30 5 * * *",
			RetentionCount: 7,
		},
	})
	if err != nil {
		t.Fatalf("UpdateSettings preserving password: %v", err)
	}
	if !got2.WebDAV.PasswordSet || got2.WebDAV.RetentionCount != 7 || got2.WebDAV.Cron != "30 5 * * *" {
		t.Fatalf("unexpected webdav after update: %+v", got2.WebDAV)
	}

	// Partial UI update preserves existing theme.
	got3, err := svc.UpdateSettings(ctx, webSess, core.UpdateSettingsInput{
		UI: &domain.UIPrefs{Language: "en"},
	})
	if err != nil {
		t.Fatalf("partial UI update: %v", err)
	}
	if got3.UI.Language != "en" || got3.UI.Theme != "dark" {
		t.Fatalf("partial UI update clobbered fields: %+v", got3.UI)
	}

	// Validation checks: bad cron, embedded userinfo in WebDAV URL, bad proxy scope.
	if _, err := svc.UpdateSettings(ctx, webSess, core.UpdateSettingsInput{
		WebDAV: &core.UpdateWebDAVSettingsInput{Enabled: false, Cron: "bad cron"},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input for bad cron, got %v", err)
	}
	if _, err := svc.UpdateSettings(ctx, webSess, core.UpdateSettingsInput{
		WebDAV: &core.UpdateWebDAVSettingsInput{Enabled: false, URL: "https://user:pass@dav.jianguoyun.com/dav/"},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input for embedded credentials in URL, got %v", err)
	}
	if _, err := svc.UpdateSettings(ctx, webSess, core.UpdateSettingsInput{
		Proxy: &domain.ProxyConfig{Scopes: map[string]string{"unknown_scope": "http://127.0.0.1:7890"}},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected invalid input for unknown proxy scope, got %v", err)
	}
}

func TestArchiveContentsAndWebDAVRetentionPruning(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	dataDir := t.TempDir()
	// Put a dummy thumbnail file next to DB to ensure archives NEVER include thumbnails.
	thumbDir := filepath.Join(dataDir, "thumbnails")
	if err := os.MkdirAll(thumbDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(thumbDir, "itm_fake.webp"), []byte("fake-webp-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(ctx, filepath.Join(dataDir, "markhub.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	box := newTestSecretBox(t)
	fakeDAV := newFakeWebDAVClient()
	// Pre-seed an unrelated user file in the WebDAV dir to ensure pruning ONLY touches markhub-backup-*.tar.gz.
	fakeDAV.files["README.txt"] = []byte("do not delete")

	var clockMu sync.Mutex
	curTime := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}

	jobWorker := worker.New(st, worker.Options{Now: getNow})
	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault(), Now: getNow})
	backupSvc := core.NewBackup(st, core.BackupOptions{
		Now:          getNow,
		CronLocation: time.UTC,
		Cipher:       box,
		WebDAV:       fakeDAV,
		Jobs:         jobWorker,
		Scheduler:    jobWorker,
	})
	jobWorker.Register(domain.JobKindBackupWebDAV, backupSvc.ProcessWebDAVBackupJob)

	webSess := webSessionPrincipal()
	if _, err := lib.CreateItem(ctx, webSess, core.CreateItemInput{
		URL: "https://github.com/ogas1024/markhub", Title: "MarkHub", CaptureChannel: domain.ChannelWeb,
	}); err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	pass := "dav-secret"
	if _, err := backupSvc.UpdateSettings(ctx, webSess, core.UpdateSettingsInput{
		WebDAV: &core.UpdateWebDAVSettingsInput{
			Enabled:        true,
			URL:            "https://dav.jianguoyun.com/dav/",
			Username:       "ogas@example.com",
			Password:       &pass,
			RemotePath:     "/MarkHub/backups",
			Cron:           "0 4 * * *",
			RetentionCount: 3,
		},
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	// Execute 5 daily backups via worker queue; retention=3 must keep newest 3 and prune oldest 2.
	var lastFilename string
	for i := range 5 {
		clockMu.Lock()
		curTime = time.Date(2026, 12, 20+i, 4, 0, 0, 0, time.UTC)
		clockMu.Unlock()

		run, err := backupSvc.EnqueueManualWebDAVBackup(ctx, webSess)
		if err != nil {
			t.Fatalf("EnqueueManualWebDAVBackup #%d: %v", i+1, err)
		}
		if run.Status != domain.JobStatusQueued {
			t.Fatalf("expected queued job, got %+v", run)
		}
		processed, err := jobWorker.ProcessOne(ctx)
		if err != nil || !processed {
			t.Fatalf("ProcessOne #%d: processed=%v err=%v", i+1, processed, err)
		}
		lastFilename = "markhub-backup-" + curTime.Format("20060102-150405") + ".tar.gz"
	}

	// Inspect remote files: 3 newest backups + unrelated README.txt.
	if len(fakeDAV.files) != 4 {
		t.Fatalf("expected 4 remote files (3 retained + README.txt), got %d: %v", len(fakeDAV.files), fakeDAV.files)
	}
	if _, ok := fakeDAV.files["README.txt"]; !ok {
		t.Fatalf("unrelated README.txt should never be pruned")
	}
	if len(fakeDAV.deleted) != 2 ||
		fakeDAV.deleted[0] != "markhub-backup-20261220-040000.tar.gz" ||
		fakeDAV.deleted[1] != "markhub-backup-20261221-040000.tar.gz" {
		t.Fatalf("unexpected pruned files: %v", fakeDAV.deleted)
	}

	// Unpack the latest .tar.gz and verify markhub.db opens cleanly, export.json is valid, and NO thumbnails exist.
	archiveBytes := fakeDAV.files[lastFilename]
	gzr, err := gzip.NewReader(strings.NewReader(string(archiveBytes)))
	if err != nil {
		t.Fatalf("open gzip archive: %v", err)
	}
	defer func() { _ = gzr.Close() }()

	tr := tar.NewReader(gzr)
	entries := make(map[string][]byte)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read tar entry: %v", err)
		}
		if strings.Contains(hdr.Name, "thumbnail") {
			t.Fatalf("backup archive must NOT contain thumbnails, found %q", hdr.Name)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read tar body %s: %v", hdr.Name, err)
		}
		entries[hdr.Name] = b
	}
	for _, want := range []string{"manifest.json", "export.json", "markhub.db"} {
		if len(entries[want]) == 0 {
			t.Fatalf("backup archive missing %s", want)
		}
	}

	// Open extracted SQLite DB to verify VACUUM INTO produced a valid standalone SQLite database.
	extractedDB := filepath.Join(t.TempDir(), "extracted.db")
	if err := os.WriteFile(extractedDB, entries["markhub.db"], 0o600); err != nil {
		t.Fatal(err)
	}
	checkStore, err := store.Open(ctx, extractedDB)
	if err != nil {
		t.Fatalf("open extracted markhub.db: %v", err)
	}
	defer func() { _ = checkStore.Close() }()
	expFromDB, err := checkStore.ExportFullData(ctx)
	if err != nil || len(expFromDB.Items) != 1 || expFromDB.Items[0].Title != "MarkHub" {
		t.Fatalf("extracted markhub.db content mismatch: len=%d err=%v", len(expFromDB.Items), err)
	}

	// Verify backup history API returns all 5 completed runs newest-first.
	hist, err := backupSvc.ListWebDAVBackupHistory(ctx, webSess, 10, 0)
	if err != nil {
		t.Fatalf("ListWebDAVBackupHistory: %v", err)
	}
	if hist.Total != 5 || len(hist.Runs) != 5 || hist.Runs[0].Result.Filename != lastFilename || len(hist.Runs[0].Result.PrunedFiles) != 1 {
		t.Fatalf("unexpected backup history: %+v", hist)
	}
}

func TestRestoreLegacyPreV04ExportJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "legacy_restore.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	box := newTestSecretBox(t)
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	fixedNow := func() time.Time { return now }
	backupSvc := core.NewBackup(st, core.BackupOptions{Now: fixedNow, Cipher: box})
	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault(), Now: fixedNow})
	webSess := webSessionPrincipal()

	// Pre-v0.4 export.json using name_en/name_zh (including colliding duplicate name_zh).
	legacyPayload := []byte(`{
		"schema_version": 1,
		"exported_at": "2026-12-20T00:00:00Z",
		"structure_version": 5,
		"guide": {"markdown": "# Legacy Guide"},
		"folders": [],
		"tags": [
			{
				"id": "tag_01FORMAL",
				"name_en": "tech/soft-router",
				"name_zh": "软路由",
				"aliases": ["OpenWrt"],
				"status": "formal",
				"description": "",
				"created_at": "2026-12-01T00:00:00Z",
				"updated_at": "2026-12-01T00:00:00Z"
			},
			{
				"id": "tag_01DRAFTDUP",
				"name_en": "router-draft",
				"name_zh": "软路由",
				"aliases": [],
				"status": "draft",
				"description": "",
				"created_at": "2026-12-02T00:00:00Z",
				"updated_at": "2026-12-02T00:00:00Z"
			},
			{
				"id": "tag_01CJKSAME",
				"name_en": "人工智能",
				"name_zh": "人工智能",
				"aliases": [],
				"status": "draft",
				"description": "",
				"created_at": "2026-12-03T00:00:00Z",
				"updated_at": "2026-12-03T00:00:00Z"
			}
		],
		"items": [
			{
				"id": "itm_01LEGACY",
				"url": "https://example.com/openwrt",
				"canonical_key": "url:example.com/openwrt",
				"platform": "web",
				"kind": "link",
				"title": "Router Setup",
				"original_title": "Router Setup",
				"note": "Keep this note",
				"meta": {},
				"capture_channel": "web",
				"tag_ids": ["tag_01FORMAL"],
				"created_at": "2026-12-10T00:00:00Z",
				"updated_at": "2026-12-10T00:00:00Z"
			}
		],
		"smartlists": [],
		"structure_snapshots": [],
		"tombstones": []
	}`)

	report, err := backupSvc.RestoreFullJSON(ctx, webSess, legacyPayload)
	if err != nil {
		t.Fatalf("RestoreFullJSON legacy: %v", err)
	}
	if report.TagsRestored != 3 || report.ItemsRestored != 1 || report.SearchIndexed != 1 {
		t.Fatalf("unexpected legacy restore report: %+v", report)
	}

	tagFormal, err := st.GetTagByID(ctx, "tag_01FORMAL")
	if err != nil {
		t.Fatalf("GetTagByID formal: %v", err)
	}
	if tagFormal.Name != "tech/soft-router" || !reflect.DeepEqual(tagFormal.Aliases, []string{"OpenWrt", "软路由"}) {
		t.Fatalf("expected name_zh folded into formal aliases, got %+v", tagFormal)
	}

	tagDup, err := st.GetTagByID(ctx, "tag_01DRAFTDUP")
	if err != nil {
		t.Fatalf("GetTagByID draft dup: %v", err)
	}
	if tagDup.Name != "router-draft" || len(tagDup.Aliases) != 0 {
		t.Fatalf("expected colliding draft name_zh skipped safely, got %+v", tagDup)
	}

	tagSame, err := st.GetTagByID(ctx, "tag_01CJKSAME")
	if err != nil {
		t.Fatalf("GetTagByID cjk same: %v", err)
	}
	if tagSame.Name != "人工智能" || len(tagSame.Aliases) != 0 {
		t.Fatalf("expected identical name_en==name_zh not duplicated into aliases, got %+v", tagSame)
	}

	// Folded alias must be searchable immediately after restore.
	found, err := lib.ListItems(ctx, webSess, domain.ItemFilter{Query: "软路由"})
	if err != nil || len(found.Items) != 1 || found.Items[0].ID != "itm_01LEGACY" {
		t.Fatalf("search by folded legacy name_zh failed: len=%d err=%v", len(found.Items), err)
	}

	// Legacy stored ui_prefs containing deprecated tag_display loads cleanly while keeping language/theme.
	if err := st.UpsertAppSettingRaw(ctx, "ui_prefs", `{"language":"zh-CN","tag_display":"zh","theme":"dark"}`, now); err != nil {
		t.Fatalf("UpsertAppSettingRaw ui_prefs: %v", err)
	}
	gotSettings, err := backupSvc.GetSettings(ctx, webSess)
	if err != nil || gotSettings.UI.Language != "zh-CN" || gotSettings.UI.Theme != "dark" {
		t.Fatalf("unexpected restored UI settings: %+v err=%v", gotSettings.UI, err)
	}
}
