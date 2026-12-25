package core_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/bilibili"
	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/adapter/raindrop"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/worker"
)

type fakeGitHubProvider struct {
	fn func(ctx context.Context, token string, opts domain.GitHubFetchOptions, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error)
}

func (f fakeGitHubProvider) FetchStars(ctx context.Context, token string, opts domain.GitHubFetchOptions, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error) {
	return f.fn(ctx, token, opts, onProgress)
}

type fakeRaindropProvider struct {
	apiFn func(ctx context.Context, token string, collectionID int64, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error)
	real  *raindrop.Adapter
}

func (f fakeRaindropProvider) FetchAPI(ctx context.Context, token string, collectionID int64, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error) {
	return f.apiFn(ctx, token, collectionID, onProgress)
}

func (f fakeRaindropProvider) ParseExport(format string, data []byte) ([]domain.ImportEntry, error) {
	return f.real.ParseExport(format, data)
}

func newTestImporterEnv(t *testing.T, rd core.RaindropProvider, gh core.GitHubProvider) (*store.Store, *core.Library, *core.Importer, *worker.Runner) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "importer.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, _ := crypto.GenerateKeyHex()
	key, _ := crypto.ParseKey(keyHex)
	box, _ := crypto.NewSecretBox(key)

	w := worker.New(st, worker.Options{
		Concurrency:  1,
		BaseBackoff:  1 * time.Millisecond,
		MaxBackoff:   5 * time.Millisecond,
		PollInterval: 10 * time.Millisecond,
	})
	lib := core.NewLibrary(st, core.LibraryOptions{Jobs: w})
	if rd == nil {
		rd = raindrop.New(raindrop.Options{})
	}
	imp := core.NewImporter(st, core.ImporterOptions{
		Cipher:   box,
		Jobs:     w,
		Raindrop: rd,
		GitHub:   gh,
		Bilibili: bilibili.New(),
	})
	for _, kind := range []string{
		domain.JobKindImportRaindrop,
		domain.JobKindImportGitHub,
		domain.JobKindImportBilibili,
	} {
		w.Register(kind, imp.ProcessImportJob)
	}
	return st, lib, imp, w
}

func TestA02_IdempotentImportsPreservePersonalFieldsAndResumeAfterInterruption(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rw := domain.Principal{Method: domain.AuthMethodToken, TokenScope: domain.ScopeReadWrite}

	// Simulate transient network failure on attempt 1 after fetching partial results (or before completing),
	// then full success on retry!
	var ghCalls atomic.Int32
	ghEntries := []domain.ImportEntry{
		{
			URL:                "https://github.com/ogas1024/markhub",
			Title:              "ogas1024/markhub",
			ExternalID:         "R_kgDO_markhub",
			GroupNames:         []string{"My-Projects"},
			Keywords:           "bookmarks agent sqlite",
			ThumbnailSourceURL: "https://opengraph.githubassets.com/1/ogas1024/markhub",
			Meta: map[string]any{
				"full_name":        "ogas1024/markhub",
				"primary_language": "Go",
				"stars":            128,
				"readme":           "MarkHub 个人私有书签库支持外部 Agent 结构重构",
			},
		},
		{
			URL:        "https://github.com/openwrt/openwrt",
			Title:      "openwrt/openwrt",
			ExternalID: "R_kgDO_openwrt",
			GroupNames: []string{"Networking"},
			Keywords:   "router linux",
			Meta: map[string]any{
				"full_name":        "openwrt/openwrt",
				"primary_language": "C",
				"stars":            21000,
				"readme":           "OpenWrt 开源软路由固件",
			},
		},
	}

	gh := fakeGitHubProvider{
		fn: func(_ context.Context, _ string, _ domain.GitHubFetchOptions, _ func(int64, int64)) ([]domain.ImportEntry, error) {
			if ghCalls.Add(1) == 1 {
				return nil, errors.New("temporary upstream timeout")
			}
			return ghEntries, nil
		},
	}

	_, lib, imp, w := newTestImporterEnv(t, nil, gh)

	// Pre-create one manual GitHub bookmark WITHOUT external_id or README to test alignment & enrichment!
	manualFolder, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "自研项目"})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	formalTag, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "status/active",
		Aliases: []string{"进行中"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	manualRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://github.com/ogas1024/markhub",
		Title:    "我的 MarkHub 主仓库",
		Note:     "绝对不能被导入覆盖的个人笔记",
		FolderID: &manualFolder.ID,
		TagIDs:   []string{formalTag.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem manual: %v", err)
	}

	// Enqueue GitHub import job (attempt 1 fails transiently -> requeued -> attempt 2 succeeds).
	job1, err := imp.StartGitHubImport(ctx, rw, core.GitHubImportInput{
		Token:   "ghp_secret_for_test",
		Fetch:   domain.GitHubFetchOptions{IncludeReadme: true, IncludeLists: true},
		Options: domain.ImportOptions{GroupAsDraftTag: true},
	})
	if err != nil {
		t.Fatalf("StartGitHubImport: %v", err)
	}

	// Attempt 1 (transient failure -> requeued).
	if ok, err := w.ProcessOne(ctx); err != nil || !ok {
		t.Fatalf("ProcessOne attempt 1: ok=%v err=%v", ok, err)
	}
	afterFail, err := imp.GetImportJob(ctx, rw, job1.ID)
	if err != nil {
		t.Fatalf("GetImportJob after transient error: %v", err)
	}
	if afterFail.Status != domain.JobStatusQueued || afterFail.Attempts != 1 {
		t.Fatalf("expected job requeued after transient error, got status=%s attempts=%d", afterFail.Status, afterFail.Attempts)
	}

	// Wait tiny backoff and execute Attempt 2 (succeeds!).
	time.Sleep(10 * time.Millisecond)
	if ok, err := w.ProcessOne(ctx); err != nil || !ok {
		t.Fatalf("ProcessOne attempt 2: ok=%v err=%v", ok, err)
	}
	done1, err := imp.GetImportJob(ctx, rw, job1.ID)
	if err != nil {
		t.Fatalf("GetImportJob done: %v", err)
	}
	if done1.Status != domain.JobStatusDone || done1.Report.Created != 1 || done1.Report.Updated != 1 || done1.Report.Failed != 0 {
		t.Fatalf("unexpected run 1 report: status=%s report=%+v", done1.Status, done1.Report)
	}

	// Verify the pre-existing manual item was enriched (node_id + readme + keywords) WITHOUT overwriting Title/Folder/Note/Formal Tag!
	enriched, err := lib.GetItem(ctx, rw, manualRes.Item.ID)
	if err != nil {
		t.Fatalf("GetItem enriched: %v", err)
	}
	if enriched.Title != "我的 MarkHub 主仓库" {
		t.Fatalf("custom title overwritten: got %q", enriched.Title)
	}
	if enriched.Note != "绝对不能被导入覆盖的个人笔记" {
		t.Fatalf("personal note overwritten: got %q", enriched.Note)
	}
	if enriched.FolderID == nil || *enriched.FolderID != manualFolder.ID {
		t.Fatalf("personal folder overwritten: got %v", enriched.FolderID)
	}
	if len(enriched.Tags) != 1 || enriched.Tags[0].ID != formalTag.ID {
		t.Fatalf("formal tag altered on existing item: got %+v", enriched.Tags)
	}
	if enriched.ExternalID == nil || *enriched.ExternalID != "R_kgDO_markhub" {
		t.Fatalf("expected GraphQL node_id aligned on existing manual repo, got %v", enriched.ExternalID)
	}
	if !strings.Contains(enriched.MetaJSON, "结构重构") {
		t.Fatalf("expected README backfilled into meta_json, got %s", enriched.MetaJSON)
	}

	// Verify the newly imported openwrt item received one-shot draft tag "Networking".
	openwrtList, err := lib.ListItems(ctx, rw, domain.ItemFilter{Query: "开源软路由固件"})
	if err != nil || openwrtList.Total != 1 {
		t.Fatalf("expected FTS5 search on imported README to match openwrt, total=%d err=%v", openwrtList.Total, err)
	}
	openwrtItem := openwrtList.Items[0]
	if len(openwrtItem.Tags) != 1 || openwrtItem.Tags[0].Name != "Networking" || openwrtItem.Tags[0].Status != domain.TagStatusDraft {
		t.Fatalf("expected one-shot draft tag Networking, got %+v", openwrtItem.Tags)
	}

	// User customizes openwrt item (custom title, moves to folder, writes note, removes draft tag).
	customTitle := "OpenWrt 官方主库"
	customNote := "自定义编译固件参考"
	_, err = lib.UpdateItem(ctx, rw, openwrtItem.ID, core.UpdateItemInput{
		Title:        &customTitle,
		Note:         &customNote,
		FolderIDSet:  true,
		FolderID:     &manualFolder.ID,
		RemoveTagIDs: []string{openwrtItem.Tags[0].ID},
	})
	if err != nil {
		t.Fatalf("UpdateItem openwrt: %v", err)
	}

	// Run 2 (A02): Exact same import again -> 0 created, 0 updated, 2 skipped, personal edits intact, deleted draft tag does NOT resurrect!
	job2, err := imp.StartGitHubImport(ctx, rw, core.GitHubImportInput{
		Token:   "ghp_secret_for_test",
		Fetch:   domain.GitHubFetchOptions{IncludeReadme: true, IncludeLists: true},
		Options: domain.ImportOptions{GroupAsDraftTag: true},
	})
	if err != nil {
		t.Fatalf("StartGitHubImport run 2: %v", err)
	}
	// Drain any queued thumbnail jobs until job2 completes.
	for range 10 {
		processed, err := w.ProcessOne(ctx)
		if err != nil {
			t.Fatalf("ProcessOne drain: %v", err)
		}
		if !processed {
			break
		}
	}
	done2, err := imp.GetImportJob(ctx, rw, job2.ID)
	if err != nil {
		t.Fatalf("GetImportJob run 2: %v", err)
	}
	if done2.Status != domain.JobStatusDone || done2.Report.Created != 0 || done2.Report.Updated != 0 || done2.Report.Skipped != 2 {
		t.Fatalf("A02 failed on second identical run: status=%s report=%+v", done2.Status, done2.Report)
	}

	// Confirm personal edits on openwrt stayed intact and removed draft tag did NOT come back.
	reloadedOpenWrt, err := lib.GetItem(ctx, rw, openwrtItem.ID)
	if err != nil {
		t.Fatalf("GetItem openwrt: %v", err)
	}
	if reloadedOpenWrt.Title != customTitle || reloadedOpenWrt.Note != customNote || reloadedOpenWrt.FolderID == nil || *reloadedOpenWrt.FolderID != manualFolder.ID {
		t.Fatalf("A02 personal fields overwritten: %+v", reloadedOpenWrt)
	}
	if len(reloadedOpenWrt.Tags) != 0 {
		t.Fatalf("expected removed one-shot draft tag NOT to resurrect on re-import, got %+v", reloadedOpenWrt.Tags)
	}

	// Bonus: Simulate repo rename on GitHub (new URL, same GraphQL node_id) -> still zero duplicate!
	renamedReport, err := imp.ImportEntries(ctx, domain.ImportSourceGitHub, []domain.ImportEntry{
		{
			URL:        "https://github.com/openwrt-org/openwrt-next",
			Title:      "openwrt-org/openwrt-next",
			ExternalID: "R_kgDO_openwrt",
		},
	}, domain.ImportOptions{}, nil)
	if err != nil {
		t.Fatalf("ImportEntries renamed repo: %v", err)
	}
	if renamedReport.Created != 0 {
		t.Fatalf("renamed repo with same node_id should NOT create duplicate, got %+v", renamedReport)
	}
	allItems, err := lib.ListItems(ctx, rw, domain.ItemFilter{})
	if err != nil || allItems.Total != 2 {
		t.Fatalf("expected total 2 items after all re-imports, got %d (err=%v)", allItems.Total, err)
	}
}

func TestA03_TombstoneBlocksResurrectionUntilRemoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	session := domain.Principal{Method: domain.AuthMethodSession, UserID: "adm_1", Actor: "ogas"}

	ghEntries := []domain.ImportEntry{
		{
			URL:        "https://github.com/foo/bar",
			Title:      "foo/bar",
			ExternalID: "R_kgDO_foobar",
			Meta:       map[string]any{"primary_language": "Go"},
		},
		{
			URL:        "https://github.com/foo/keep",
			Title:      "foo/keep",
			ExternalID: "R_kgDO_keep",
		},
	}

	_, lib, imp, _ := newTestImporterEnv(t, nil, nil)

	// 1. Initial GitHub import creates 2 items.
	r1, err := imp.ImportEntries(ctx, domain.ImportSourceGitHub, ghEntries, domain.ImportOptions{SkipThumbnails: true}, nil)
	if err != nil || r1.Created != 2 {
		t.Fatalf("initial import: r=%+v err=%v", r1, err)
	}

	// 2. Soft-delete and permanently purge foo/bar -> creates Tombstone with canonical_key & node_id.
	items, err := lib.ListItems(ctx, session, domain.ItemFilter{Query: "foo/bar"})
	if err != nil || len(items.Items) != 1 {
		t.Fatalf("find foo/bar: len=%d err=%v", len(items.Items), err)
	}
	barID := items.Items[0].ID
	if err := lib.SoftDeleteItem(ctx, session, barID); err != nil {
		t.Fatalf("SoftDeleteItem: %v", err)
	}
	tomb, err := lib.PurgeItem(ctx, session, barID)
	if err != nil {
		t.Fatalf("PurgeItem: %v", err)
	}

	// 3. Re-import GitHub Stars (even if foo/bar was renamed on GitHub while keeping the same node_id!).
	ghEntriesRenamed := []domain.ImportEntry{
		{
			URL:        "https://github.com/foo/bar-renamed",
			Title:      "foo/bar-renamed",
			ExternalID: "R_kgDO_foobar",
		},
		ghEntries[1],
	}
	r2, err := imp.ImportEntries(ctx, domain.ImportSourceGitHub, ghEntriesRenamed, domain.ImportOptions{SkipThumbnails: true}, nil)
	if err != nil {
		t.Fatalf("re-import after purge: %v", err)
	}
	if r2.Created != 0 || r2.Tombstoned != 1 || r2.Skipped != 1 {
		t.Fatalf("A03 failed: expected created=0 tombstoned=1 skipped=1, got %+v", r2)
	}

	// 4. List & delete the Tombstone -> re-import now succeeds and restores the item!
	tombs, total, err := lib.ListTombstones(ctx, session, "github", 50, 0)
	if err != nil || total != 1 || tombs[0].ID != tomb.ID {
		t.Fatalf("ListTombstones: total=%d tombs=%+v err=%v", total, tombs, err)
	}
	if err := lib.DeleteTombstone(ctx, session, tomb.ID); err != nil {
		t.Fatalf("DeleteTombstone: %v", err)
	}

	r3, err := imp.ImportEntries(ctx, domain.ImportSourceGitHub, ghEntries, domain.ImportOptions{SkipThumbnails: true}, nil)
	if err != nil {
		t.Fatalf("re-import after tombstone removal: %v", err)
	}
	if r3.Created != 1 || r3.Tombstoned != 0 || r3.Skipped != 1 {
		t.Fatalf("expected item to import cleanly after tombstone removal, got %+v", r3)
	}
}

func TestImporter_EncryptsAndScrubsCredentialsInSQLiteJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rw := domain.Principal{Method: domain.AuthMethodToken, TokenScope: domain.ScopeReadWrite}

	const rawPAT = "ghp_super_sensitive_token_987654321"
	const rawRD = "rd_super_sensitive_token_123456789"

	var sawPAT, sawRD string
	gh := fakeGitHubProvider{
		fn: func(_ context.Context, token string, _ domain.GitHubFetchOptions, _ func(int64, int64)) ([]domain.ImportEntry, error) {
			sawPAT = token
			return nil, nil
		},
	}
	rd := fakeRaindropProvider{
		real: raindrop.New(raindrop.Options{}),
		apiFn: func(_ context.Context, token string, _ int64, _ func(int64, int64)) ([]domain.ImportEntry, error) {
			sawRD = token
			return nil, nil
		},
	}

	st, _, imp, w := newTestImporterEnv(t, rd, gh)

	ghJob, err := imp.StartGitHubImport(ctx, rw, core.GitHubImportInput{Token: rawPAT})
	if err != nil {
		t.Fatalf("StartGitHubImport: %v", err)
	}
	rdJob, err := imp.StartRaindropImport(ctx, rw, core.RaindropImportInput{Mode: "api", APIToken: rawRD})
	if err != nil {
		t.Fatalf("StartRaindropImport: %v", err)
	}

	// Inspect raw SQLite jobs rows BEFORE execution: plaintext tokens MUST NOT exist in DB!
	rawGHJob, err := st.GetJobByID(ctx, ghJob.ID)
	if err != nil {
		t.Fatalf("GetJobByID gh: %v", err)
	}
	if strings.Contains(rawGHJob.PayloadJSON, rawPAT) {
		t.Fatalf("SECURITY VIOLATION: plaintext GitHub PAT stored in jobs.payload_json!")
	}
	if !strings.Contains(rawGHJob.PayloadJSON, "token_enc") {
		t.Fatalf("expected encrypted token_enc in payload_json, got %s", rawGHJob.PayloadJSON)
	}

	rawRDJob, err := st.GetJobByID(ctx, rdJob.ID)
	if err != nil {
		t.Fatalf("GetJobByID rd: %v", err)
	}
	if strings.Contains(rawRDJob.PayloadJSON, rawRD) {
		t.Fatalf("SECURITY VIOLATION: plaintext Raindrop token stored in jobs.payload_json!")
	}

	// Process both jobs -> verify adapters received decrypted tokens AND payloads were scrubbed afterward!
	for range 2 {
		if ok, err := w.ProcessOne(ctx); err != nil || !ok {
			t.Fatalf("ProcessOne: ok=%v err=%v", ok, err)
		}
	}
	if sawPAT != rawPAT || sawRD != rawRD {
		t.Fatalf("adapters did not receive decrypted tokens: sawPAT=%q sawRD=%q", sawPAT, sawRD)
	}
	afterGH, _ := st.GetJobByID(ctx, ghJob.ID)
	afterRD, _ := st.GetJobByID(ctx, rdJob.ID)
	if strings.Contains(afterGH.PayloadJSON, "token_enc") || strings.Contains(afterRD.PayloadJSON, "token_enc") {
		t.Fatalf("expected encrypted credentials to be scrubbed after completion: gh=%s rd=%s", afterGH.PayloadJSON, afterRD.PayloadJSON)
	}
}

func TestImporter_RaindropPreserveFoldersAndBilibiliUnifiedJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rw := domain.Principal{Method: domain.AuthMethodToken, TokenScope: domain.ScopeReadWrite}

	_, lib, imp, w := newTestImporterEnv(t, nil, nil)

	// 1. Raindrop HTML export with PreserveFolders: true
	raindropHTML := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
  <DT><H3>Tech</H3>
  <DL><p>
    <DT><H3>Linux</H3>
    <DL><p>
      <DT><A HREF="https://kernel.org" TAGS="linux,kernel">Linux Kernel</A>
      <DD>Mainline repo
    </DL><p>
  </DL><p>
</DL><p>`

	rdJob, err := imp.StartRaindropImport(ctx, rw, core.RaindropImportInput{
		Content: raindropHTML,
		Options: domain.ImportOptions{PreserveFolders: true, SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartRaindropImport: %v", err)
	}
	if ok, err := w.ProcessOne(ctx); err != nil || !ok {
		t.Fatalf("ProcessOne raindrop: ok=%v err=%v", ok, err)
	}
	rdDone, err := imp.GetImportJob(ctx, rw, rdJob.ID)
	if err != nil {
		t.Fatalf("GetImportJob raindrop: %v", err)
	}
	if rdDone.Status != domain.JobStatusDone || rdDone.Report.Created != 1 || rdDone.Report.FoldersCreated != 2 || rdDone.Report.DraftTagsCreated != 2 {
		t.Fatalf("unexpected raindrop report: %+v", rdDone.Report)
	}

	// Verify nested Tech -> Linux folder tree was created.
	tree, err := lib.GetFolderTree(ctx, rw)
	if err != nil {
		t.Fatalf("GetFolderTree: %v", err)
	}
	if len(tree.Tree) != 1 || tree.Tree[0].Name != "Tech" || len(tree.Tree[0].Children) != 1 || tree.Tree[0].Children[0].Name != "Linux" {
		t.Fatalf("expected nested Tech/Linux folder tree, got %+v", tree.Tree)
	}

	// 2. Bilibili unified JSON (favorite folder video + followed UP account) with GroupAsDraftTag: true
	biliJSON := `{
		"schema_version": 1,
		"folders": [
			{
				"title": "家庭网络",
				"items": [
					{
						"bvid": "BV17x411w7KC",
						"title": "软路由教程",
						"cover": "https://i0.hdslb.com/bfs/archive/demo.jpg",
						"upper": {"mid": 539418077, "name": "网络UP"}
					}
				]
			}
		],
		"followings": [
			{
				"mid": 539418077,
				"uname": "网络UP",
				"sign": "分享家庭网络",
				"face": "https://i0.hdslb.com/bfs/face/demo.jpg"
			}
		]
	}`

	biliJob, err := imp.StartBilibiliImport(ctx, rw, core.BilibiliImportInput{
		RawJSON: []byte(biliJSON),
		Options: domain.ImportOptions{GroupAsDraftTag: true},
	})
	if err != nil {
		t.Fatalf("StartBilibiliImport: %v", err)
	}
	if ok, err := w.ProcessOne(ctx); err != nil || !ok {
		t.Fatalf("ProcessOne bilibili: ok=%v err=%v", ok, err)
	}
	biliDone, err := imp.GetImportJob(ctx, rw, biliJob.ID)
	if err != nil {
		t.Fatalf("GetImportJob bilibili: %v", err)
	}
	if biliDone.Status != domain.JobStatusDone || biliDone.Report.Created != 2 || biliDone.Report.ThumbnailsQueued != 2 {
		t.Fatalf("unexpected bilibili report: %+v", biliDone.Report)
	}

	// Verify 1 video + 1 account + uploader searchability!
	videos, err := lib.ListItems(ctx, rw, domain.ItemFilter{Platform: "bilibili", Kind: domain.KindVideo, Query: "网络UP"})
	if err != nil || videos.Total != 1 {
		t.Fatalf("expected 1 searchable bilibili video, total=%d err=%v", videos.Total, err)
	}
	accounts, err := lib.ListItems(ctx, rw, domain.ItemFilter{Platform: "bilibili", Kind: domain.KindAccount})
	if err != nil || accounts.Total != 1 {
		t.Fatalf("expected 1 bilibili account, total=%d err=%v", accounts.Total, err)
	}
}

func TestImporter_BatchStructureVersionBump(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rw := domain.Principal{Method: domain.AuthMethodToken, TokenScope: domain.ScopeReadWrite}

	st, lib, imp, _ := newTestImporterEnv(t, nil, nil)

	v0, err := st.GetStructureVersion(ctx)
	if err != nil {
		t.Fatalf("GetStructureVersion initial: %v", err)
	}

	// 1. Batch import creating multiple nested folders (5) and draft tags (8) bumps structure_version AT MOST ONCE (+1, not +13).
	batchEntries := []domain.ImportEntry{
		{
			URL:        "https://example.com/a",
			Title:      "Item A",
			FolderPath: []string{"Tech", "Networking", "OpenWrt"},
			TagNames:   []string{"router", "linux", "gateway", "vpn"},
		},
		{
			URL:        "https://example.com/b",
			Title:      "Item B",
			FolderPath: []string{"Tech", "AI"},
			TagNames:   []string{"llm", "agents", "go", "sqlite"},
		},
		{
			URL:        "https://example.com/c",
			Title:      "Item C",
			FolderPath: []string{"Reading"},
			TagNames:   []string{"router", "llm"}, // already created in same batch
		},
	}

	r1, err := imp.ImportEntries(ctx, domain.ImportSourceRaindrop, batchEntries, domain.ImportOptions{
		PreserveFolders: true,
		SkipThumbnails:  true,
	}, nil)
	if err != nil {
		t.Fatalf("ImportEntries batch 1: %v", err)
	}
	if r1.Created != 3 || r1.FoldersCreated != 5 || r1.DraftTagsCreated != 8 {
		t.Fatalf("unexpected batch 1 counts: %+v", r1)
	}
	v1, err := st.GetStructureVersion(ctx)
	if err != nil {
		t.Fatalf("GetStructureVersion after batch 1: %v", err)
	}
	if v1 != v0+1 {
		t.Fatalf("expected single structure_version bump (%d -> %d) for 5 folders + 8 tags, got %d", v0, v0+1, v1)
	}

	// 2. Re-importing identical entries creates 0 folders/tags -> 0 bumps!
	r2, err := imp.ImportEntries(ctx, domain.ImportSourceRaindrop, batchEntries, domain.ImportOptions{
		PreserveFolders: true,
		SkipThumbnails:  true,
	}, nil)
	if err != nil {
		t.Fatalf("ImportEntries batch 2: %v", err)
	}
	if r2.FoldersCreated != 0 || r2.DraftTagsCreated != 0 {
		t.Fatalf("expected 0 folders/tags created on re-import, got %+v", r2)
	}
	v2, err := st.GetStructureVersion(ctx)
	if err != nil {
		t.Fatalf("GetStructureVersion after batch 2: %v", err)
	}
	if v2 != v1 {
		t.Fatalf("expected 0 structure_version bumps on idempotent re-import, got %d -> %d", v1, v2)
	}

	// 3. Importing new items into Inbox with no new folders/tags -> 0 bumps!
	r3, err := imp.ImportEntries(ctx, domain.ImportSourceRaindrop, []domain.ImportEntry{
		{URL: "https://example.com/d", Title: "Inbox Only Item"},
	}, domain.ImportOptions{SkipThumbnails: true}, nil)
	if err != nil || r3.Created != 1 || r3.FoldersCreated != 0 || r3.DraftTagsCreated != 0 {
		t.Fatalf("ImportEntries inbox-only: r=%+v err=%v", r3, err)
	}
	v3, err := st.GetStructureVersion(ctx)
	if err != nil {
		t.Fatalf("GetStructureVersion after batch 3: %v", err)
	}
	if v3 != v2 {
		t.Fatalf("expected 0 structure_version bumps when no folders/tags created, got %d -> %d", v2, v3)
	}

	// 4. Normal non-import CreateFolder and CreateTag calls still bump structure_version as before.
	if _, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "ManualDir"}); err != nil {
		t.Fatalf("CreateFolder manual: %v", err)
	}
	v4, _ := st.GetStructureVersion(ctx)
	if v4 != v3+1 {
		t.Fatalf("manual CreateFolder must still bump structure_version: got %d -> %d", v3, v4)
	}
	if _, err := lib.CreateTag(ctx, rw, core.CreateTagInput{Name: "manual-tag", Status: domain.TagStatusFormal}); err != nil {
		t.Fatalf("CreateTag manual: %v", err)
	}
	v5, _ := st.GetStructureVersion(ctx)
	if v5 != v4+1 {
		t.Fatalf("manual CreateTag must still bump structure_version: got %d -> %d", v4, v5)
	}
}
