package core_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

var _ core.LibraryStore = (*store.Store)(nil)

type fakeRedirectResolver struct {
	redirects map[string]string
}

func (f fakeRedirectResolver) Resolve(_ context.Context, rawURL string) (string, error) {
	if target, ok := f.redirects[rawURL]; ok {
		return target, nil
	}
	return rawURL, nil
}

func newTestLibrary(t *testing.T, opts core.LibraryOptions) (*core.Library, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return core.NewLibrary(st, opts), st
}

func webSessionPrincipal() domain.Principal {
	return domain.Principal{
		Method:    domain.AuthMethodSession,
		Actor:     "ogas",
		UserID:    "adm_test",
		SessionID: "sess_test",
	}
}

func rwTokenPrincipal() domain.Principal {
	return domain.Principal{
		Method:     domain.AuthMethodToken,
		Actor:      "claude-code",
		TokenID:    "tok_rw",
		TokenScope: domain.ScopeReadWrite,
	}
}

func roTokenPrincipal() domain.Principal {
	return domain.Principal{
		Method:     domain.AuthMethodToken,
		Actor:      "reader",
		TokenID:    "tok_ro",
		TokenScope: domain.ScopeReadOnly,
	}
}

func strPtr(s string) *string { return &s }

func TestFoldersNestedTreeCyclePreventionAndMerge(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	lib, _ := newTestLibrary(t, core.LibraryOptions{})
	admin := webSessionPrincipal()
	ro := roTokenPrincipal()

	// Read-only token cannot create folders.
	if _, err := lib.CreateFolder(ctx, ro, core.CreateFolderInput{Name: "Blocked"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for RO CreateFolder, got %v", err)
	}

	// Build 3-level nested folder tree: Tech -> Networking -> SoftRouter.
	tech, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "技术", Icon: "cpu", SortOrder: 1})
	if err != nil {
		t.Fatalf("create tech folder: %v", err)
	}
	netFolder, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{ParentID: &tech.ID, Name: "家庭网络", SortOrder: 1})
	if err != nil {
		t.Fatalf("create net folder: %v", err)
	}
	routerFolder, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{ParentID: &netFolder.ID, Name: "软路由", SortOrder: 1})
	if err != nil {
		t.Fatalf("create router folder: %v", err)
	}
	archiveFolder, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "归档", SortOrder: 2})
	if err != nil {
		t.Fatalf("create archive folder: %v", err)
	}

	// Sibling duplicate name rejected, same name under another parent allowed.
	if _, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "技术"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for sibling duplicate folder name, got %v", err)
	}
	if _, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{ParentID: &archiveFolder.ID, Name: "技术"}); err != nil {
		t.Fatalf("same folder name under different parent should succeed: %v", err)
	}

	// Cycle detection: cannot move Tech into itself or into grandchild SoftRouter.
	if _, err := lib.UpdateFolder(ctx, admin, tech.ID, core.UpdateFolderInput{ParentIDSet: true, ParentID: &tech.ID}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for self-parent, got %v", err)
	}
	if _, err := lib.UpdateFolder(ctx, admin, tech.ID, core.UpdateFolderInput{ParentIDSet: true, ParentID: &routerFolder.ID}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for circular folder move, got %v", err)
	}

	// Place items in Inbox, Networking, and SoftRouter; verify tree counts & subtree queries.
	if _, err := lib.CreateItem(ctx, admin, core.CreateItemInput{URL: "https://example.com/inbox"}); err != nil {
		t.Fatalf("create inbox item: %v", err)
	}
	if _, err := lib.CreateItem(ctx, admin, core.CreateItemInput{URL: "https://example.com/net", FolderID: &netFolder.ID}); err != nil {
		t.Fatalf("create net item: %v", err)
	}
	if _, err := lib.CreateItem(ctx, admin, core.CreateItemInput{URL: "https://example.com/router", FolderID: &routerFolder.ID}); err != nil {
		t.Fatalf("create router item: %v", err)
	}

	treeRes, err := lib.GetFolderTree(ctx, ro)
	if err != nil {
		t.Fatalf("GetFolderTree: %v", err)
	}
	if treeRes.StructureVersion <= 1 {
		t.Fatalf("expected structure_version > 1 after folder edits, got %d", treeRes.StructureVersion)
	}
	if treeRes.InboxCount != 1 {
		t.Fatalf("expected InboxCount=1, got %d", treeRes.InboxCount)
	}
	var techSummary domain.FolderSummary
	for _, f := range treeRes.Folders {
		if f.ID == tech.ID {
			techSummary = f
		}
	}
	if techSummary.ItemCount != 0 || techSummary.SubtreeItemCount != 2 {
		t.Fatalf("tech counts: direct=%d subtree=%d, want 0 and 2", techSummary.ItemCount, techSummary.SubtreeItemCount)
	}

	// Subtree query under Tech returns both items; direct-only returns 0.
	subItems, err := lib.ListItems(ctx, ro, domain.ItemFilter{FolderID: tech.ID, IncludeSubfolders: true})
	if err != nil || subItems.Total != 2 {
		t.Fatalf("subtree ListItems: total=%d err=%v", subItems.Total, err)
	}
	directItems, err := lib.ListItems(ctx, ro, domain.ItemFilter{FolderID: tech.ID, IncludeSubfolders: false})
	if err != nil || directItems.Total != 0 {
		t.Fatalf("direct ListItems: total=%d err=%v", directItems.Total, err)
	}

	// Cannot delete non-leaf folder.
	if err := lib.DeleteFolder(ctx, admin, tech.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict deleting folder with children, got %v", err)
	}

	// Cannot merge folder into its own descendant.
	if _, err := lib.MergeFolder(ctx, admin, tech.ID, routerFolder.ID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput merging folder into descendant, got %v", err)
	}

	// Merge Networking into Tech: items move to Tech, SoftRouter reparented directly under Tech.
	prevVer := treeRes.StructureVersion
	if _, err := lib.MergeFolder(ctx, admin, netFolder.ID, tech.ID); err != nil {
		t.Fatalf("MergeFolder: %v", err)
	}
	afterMerge, err := lib.GetFolderTree(ctx, admin)
	if err != nil {
		t.Fatalf("GetFolderTree after merge: %v", err)
	}
	if afterMerge.StructureVersion != prevVer+1 {
		t.Fatalf("expected structure_version %d, got %d", prevVer+1, afterMerge.StructureVersion)
	}

	// Deleting leaf SoftRouter moves its item to Inbox (InboxCount becomes 2).
	if err := lib.DeleteFolder(ctx, admin, routerFolder.ID); err != nil {
		t.Fatalf("DeleteFolder leaf: %v", err)
	}
	afterDel, err := lib.GetFolderTree(ctx, admin)
	if err != nil {
		t.Fatalf("GetFolderTree after delete: %v", err)
	}
	if afterDel.InboxCount != 2 {
		t.Fatalf("expected InboxCount=2 after deleting leaf folder, got %d", afterDel.InboxCount)
	}
}

func TestA05BilingualTagsHierarchyRollupDraftStatsAndMerge(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cur := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	lib, _ := newTestLibrary(t, core.LibraryOptions{
		Now: func() time.Time { return cur },
	})
	admin := webSessionPrincipal()

	// Create 2-level formal taxonomy: tech -> tech/soft-router (软路由, aliases: openwrt, 旁路由).
	techTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		NameEN: "tech",
		NameZH: "技术",
		Status: domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("create parent formal tag: %v", err)
	}
	routerTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		ParentID:    &techTag.ID,
		NameEN:      "tech/soft-router",
		NameZH:      "软路由",
		Aliases:     []string{"openwrt", "旁路由"},
		Status:      domain.TagStatusFormal,
		Description: "软路由与家庭网关",
	})
	if err != nil {
		t.Fatalf("create child formal tag: %v", err)
	}

	// Depth > 2 must be rejected.
	if _, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		ParentID: &routerTag.ID,
		NameEN:   "tech/soft-router/mihomo",
		Status:   domain.TagStatusFormal,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for depth-3 tag, got %v", err)
	}

	// Alias uniqueness enforced across tags.
	if _, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		NameEN:  "network/gateway",
		Aliases: []string{"OpenWrt"},
		Status:  domain.TagStatusFormal,
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate tag alias, got %v", err)
	}

	// A05: Search by Chinese name "软路由" and alias "openwrt" both hit tech/soft-router.
	zhSearch, err := lib.ListTags(ctx, admin, core.ListTagsInput{Query: "软路由"})
	if err != nil || len(zhSearch.Tags) != 1 || zhSearch.Tags[0].ID != routerTag.ID || zhSearch.Tags[0].MatchedBy != "name_zh" {
		t.Fatalf("Chinese tag search mismatch: res=%+v err=%v", zhSearch, err)
	}
	aliasSearch, err := lib.ListTags(ctx, admin, core.ListTagsInput{Query: "openwrt"})
	if err != nil || len(aliasSearch.Tags) != 1 || aliasSearch.Tags[0].ID != routerTag.ID || aliasSearch.Tags[0].MatchedBy != "alias" {
		t.Fatalf("alias tag search mismatch: res=%+v err=%v", aliasSearch, err)
	}

	// A05: Save item using existing Chinese/alias + brand new unknown word ->
	// attaches existing formal tag and creates a Draft Tag without increasing FormalCount!
	itemRes, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:      "https://example.com/openwrt-guide",
		Title:    "OpenWrt 旁路由折腾笔记",
		TagNames: []string{"软路由", "openwrt", "家庭实验室"},
	})
	if err != nil {
		t.Fatalf("CreateItem with tag_names: %v", err)
	}
	if len(itemRes.Item.Tags) != 2 {
		t.Fatalf("expected 2 deduplicated tags (formal + new draft), got %+v", itemRes.Item.Tags)
	}

	// Verify 2-level parent rollup: querying parent tag "tech" finds the item tagged with "tech/soft-router".
	rollupItems, err := lib.ListItems(ctx, admin, domain.ItemFilter{TagID: techTag.ID})
	if err != nil || rollupItems.Total != 1 {
		t.Fatalf("expected 1 item via 2-level parent tag rollup, got total=%d err=%v", rollupItems.Total, err)
	}

	// Check draft stats before and after 15 days overdue window.
	allTags, err := lib.ListTags(ctx, admin, core.ListTagsInput{})
	if err != nil {
		t.Fatalf("ListTags: %v", err)
	}
	if allTags.Stats.FormalCount != 2 || allTags.Stats.DraftCount != 1 || allTags.Stats.NeedsCleanup {
		t.Fatalf("unexpected initial draft stats: %+v", allTags.Stats)
	}

	// Verify parent tag TotalItemCount rollup == 1 while direct ItemCount == 0.
	for _, ts := range allTags.Tags {
		if ts.ID == techTag.ID && (ts.ItemCount != 0 || ts.TotalItemCount != 1) {
			t.Fatalf("parent tag rollup counts mismatch: direct=%d total=%d", ts.ItemCount, ts.TotalItemCount)
		}
	}

	// Advance clock by 15 days -> overdue draft triggers NeedsCleanup alert!
	cur = cur.Add(15 * 24 * time.Hour)
	overdueTags, err := lib.ListTags(ctx, admin, core.ListTagsInput{})
	if err != nil {
		t.Fatalf("ListTags overdue: %v", err)
	}
	if overdueTags.Stats.OverdueDraftCount != 1 || !overdueTags.Stats.NeedsCleanup {
		t.Fatalf("expected overdue draft cleanup alert, got %+v", overdueTags.Stats)
	}

	// Find the auto-created draft tag and merge it into routerTag with add_as_alias=true.
	var draftID string
	for _, ts := range overdueTags.Tags {
		if ts.Status == domain.TagStatusDraft {
			draftID = ts.ID
		}
	}
	merged, err := lib.MergeTag(ctx, admin, draftID, core.MergeTagInput{
		TargetTagID: routerTag.ID,
		AddAsAlias:  true,
	})
	if err != nil {
		t.Fatalf("MergeTag: %v", err)
	}
	if !strings.Contains(strings.Join(merged.Aliases, ","), "家庭实验室") {
		t.Fatalf("expected merged tag aliases to contain source name, got %v", merged.Aliases)
	}

	// Searching the old draft name now hits the formal tag via alias!
	afterMergeSearch, err := lib.ListTags(ctx, admin, core.ListTagsInput{Query: "家庭实验室"})
	if err != nil || len(afterMergeSearch.Tags) != 1 || afterMergeSearch.Tags[0].ID != routerTag.ID {
		t.Fatalf("expected merged alias search to hit formal tag, got %+v err=%v", afterMergeSearch, err)
	}
}

func TestA04URLDedupHintsTrashPurgeTombstoneAndReclassify(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	resolver := fakeRedirectResolver{
		redirects: map[string]string{
			"https://b23.tv/short123": "https://www.bilibili.com/video/BV17x411w7KC?spm_id_from=333.1007",
		},
	}
	lib, _ := newTestLibrary(t, core.LibraryOptions{RedirectResolver: resolver})
	admin := webSessionPrincipal()
	rwTok := rwTokenPrincipal()

	// 1. A04: b23.tv short link resolves -> bilibili + video + BV canonical key.
	biliRes, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:   "https://b23.tv/short123",
		Title: "经典鬼畜",
		Note:  "初次收藏",
	})
	if err != nil {
		t.Fatalf("create b23 item: %v", err)
	}
	if biliRes.Duplicate || biliRes.Item.Platform != "bilibili" || biliRes.Item.Kind != domain.KindVideo || biliRes.Item.CanonicalKey != "bilibili:video:BV17x411w7KC" {
		t.Fatalf("unexpected b23 item result: %+v", biliRes)
	}

	// 2. A04: Re-saving the same video via av170001 with ?p=2&t=120 hits exact duplicate
	// and can append part/timestamp hint directly to note without overwriting prior note!
	dupRes, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:              "https://m.bilibili.com/video/av170001?p=2&t=120&share_source=copy_web",
		Note:             "看这段讲解",
		AppendHintToNote: true,
	})
	if err != nil {
		t.Fatalf("duplicate av170001 create: %v", err)
	}
	if !dupRes.Duplicate || dupRes.Item.ID != biliRes.Item.ID {
		t.Fatalf("expected duplicate hit on %s, got %+v", biliRes.Item.ID, dupRes)
	}
	if dupRes.Hints["p"] != "2" || dupRes.Hints["t"] != "120" {
		t.Fatalf("expected p=2 and t=120 hints, got %+v", dupRes.Hints)
	}
	if !strings.Contains(dupRes.Item.Note, "初次收藏") || !strings.Contains(dupRes.Item.Note, "P2 · t=120") || !strings.Contains(dupRes.Item.Note, "看这段讲解") {
		t.Fatalf("expected non-destructive note append, got %q", dupRes.Item.Note)
	}

	// 3. A04: Bilibili UP account -> bilibili + account.
	upRes, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL: "https://space.bilibili.com/539418077/video",
	})
	if err != nil || upRes.Item.Platform != "bilibili" || upRes.Item.Kind != domain.KindAccount {
		t.Fatalf("unexpected bilibili account item: %+v err=%v", upRes, err)
	}

	// 4. A04: GitHub repo dedup by GraphQL node_id across rename, while Issue is a separate link Item.
	ghRepo, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:        "https://github.com/Ogas1024/OldRepoName",
		ExternalID: strPtr("R_kgDOExampleNodeID"),
		Title:      "OldRepoName",
	})
	if err != nil || ghRepo.Item.Platform != "github" || ghRepo.Item.Kind != domain.KindRepo {
		t.Fatalf("unexpected github repo item: %+v err=%v", ghRepo, err)
	}
	ghRenamed, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:        "https://github.com/Ogas1024/NewRepoName",
		ExternalID: strPtr("R_kgDOExampleNodeID"),
	})
	if err != nil || !ghRenamed.Duplicate || ghRenamed.Item.ID != ghRepo.Item.ID {
		t.Fatalf("expected GitHub repo dedup by node_id across rename, got %+v err=%v", ghRenamed, err)
	}
	ghIssue, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL: "https://github.com/Ogas1024/OldRepoName/issues/42",
	})
	if err != nil || ghIssue.Duplicate || ghIssue.Item.Platform != "github" || ghIssue.Item.Kind != domain.KindLink {
		t.Fatalf("expected GitHub issue as separate link item, got %+v err=%v", ghIssue, err)
	}

	// 5. Trash, Purge (Web Session ONLY!), Tombstone, and lifting Tombstone.
	// Active item cannot be purged directly.
	if _, err := lib.PurgeItem(ctx, admin, ghRepo.Item.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict purging active item, got %v", err)
	}
	// Soft delete via read_write token is allowed.
	if err := lib.SoftDeleteItem(ctx, rwTok, ghRepo.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem via RW token: %v", err)
	}
	// Purge via read_write token MUST be forbidden (Agent safety redline).
	if _, err := lib.PurgeItem(ctx, rwTok, ghRepo.Item.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden purging with read_write API token, got %v", err)
	}
	// Purge via Web Session succeeds and writes a Tombstone.
	tomb, err := lib.PurgeItem(ctx, admin, ghRepo.Item.ID)
	if err != nil {
		t.Fatalf("PurgeItem via Web Session: %v", err)
	}
	if tomb.CanonicalKey != "github:repo:ogas1024/oldreponame" || tomb.ExternalID == nil || *tomb.ExternalID != "R_kgDOExampleNodeID" {
		t.Fatalf("unexpected tombstone: %+v", tomb)
	}

	// CheckURL detects Tombstone by external_id even for renamed URL.
	chk, err := lib.CheckURL(ctx, admin, "https://github.com/Ogas1024/NewRepoName", "R_kgDOExampleNodeID")
	if err != nil || !chk.Tombstoned || chk.Exists {
		t.Fatalf("expected tombstoned=true exists=false, got %+v err=%v", chk, err)
	}

	// List and delete Tombstone.
	tombs, total, err := lib.ListTombstones(ctx, admin, "github", 50, 0)
	if err != nil || total != 1 || len(tombs) != 1 {
		t.Fatalf("ListTombstones: len=%d total=%d err=%v", len(tombs), total, err)
	}
	if err := lib.DeleteTombstone(ctx, admin, tomb.ID); err != nil {
		t.Fatalf("DeleteTombstone: %v", err)
	}
	chkAfter, err := lib.CheckURL(ctx, admin, "https://github.com/Ogas1024/NewRepoName", "R_kgDOExampleNodeID")
	if err != nil || chkAfter.Tombstoned {
		t.Fatalf("expected tombstoned=false after DeleteTombstone, got %+v err=%v", chkAfter, err)
	}
}

func TestReclassifyAllUpdatesItemsAndPreservesExternalID(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	emptyNorm, err := urlnorm.Parse([]byte(`{"version":1,"strip_query_params":[],"rules":[]}`))
	if err != nil {
		t.Fatalf("parse empty ruleset: %v", err)
	}
	libOld, st := newTestLibrary(t, core.LibraryOptions{Normalizer: emptyNorm})
	admin := webSessionPrincipal()

	// Seed items under old/empty rules -> classified as web/link.
	vItem, err := libOld.CreateItem(ctx, admin, core.CreateItemInput{
		URL: "https://www.bilibili.com/video/BV1Q541167Qg?spm_id_from=333",
	})
	if err != nil || vItem.Item.Platform != "web" || vItem.Item.Kind != domain.KindLink {
		t.Fatalf("seed with empty rules failed: %+v err=%v", vItem, err)
	}
	ghItem, err := libOld.CreateItem(ctx, admin, core.CreateItemInput{
		URL:        "https://github.com/ogas1024/markhub",
		ExternalID: strPtr("R_kgDOKeepMe"),
	})
	if err != nil {
		t.Fatalf("seed github with empty rules: %v", err)
	}

	// Now run ReclassifyAll with the full shared/url-rules.json normalizer.
	libNew := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})

	dryReport, err := libNew.ReclassifyAll(ctx, true)
	if err != nil {
		t.Fatalf("ReclassifyAll dry-run: %v", err)
	}
	if dryReport.Scanned != 2 || dryReport.Updated != 2 || len(dryReport.Conflicts) != 0 {
		t.Fatalf("unexpected dry-run report: %+v", dryReport)
	}

	applyReport, err := libNew.ReclassifyAll(ctx, false)
	if err != nil {
		t.Fatalf("ReclassifyAll apply: %v", err)
	}
	if applyReport.Scanned != 2 || applyReport.Updated != 2 || len(applyReport.Conflicts) != 0 {
		t.Fatalf("unexpected apply report: %+v", applyReport)
	}

	reloadedBili, err := libNew.GetItem(ctx, admin, vItem.Item.ID)
	if err != nil {
		t.Fatalf("GetItem bili: %v", err)
	}
	if reloadedBili.Platform != "bilibili" || reloadedBili.Kind != domain.KindVideo || reloadedBili.CanonicalKey != "bilibili:video:BV1Q541167Qg" {
		t.Fatalf("reclassified bilibili item mismatch: %+v", reloadedBili)
	}

	reloadedGH, err := libNew.GetItem(ctx, admin, ghItem.Item.ID)
	if err != nil {
		t.Fatalf("GetItem github: %v", err)
	}
	if reloadedGH.Platform != "github" || reloadedGH.Kind != domain.KindRepo || reloadedGH.CanonicalKey != "github:repo:ogas1024/markhub" {
		t.Fatalf("reclassified github item mismatch: %+v", reloadedGH)
	}
	// Second run must be completely idempotent.
	secondReport, err := libNew.ReclassifyAll(ctx, false)
	if err != nil || secondReport.Updated != 0 || secondReport.Unchanged != 2 {
		t.Fatalf("expected idempotent reclassify, got %+v err=%v", secondReport, err)
	}
}
