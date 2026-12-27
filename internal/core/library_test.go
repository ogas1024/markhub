package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	// Create 2-level formal taxonomy: tech -> tech/soft-router (aliases: 软路由, openwrt, 旁路由).
	techTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		Name:    "tech",
		Aliases: []string{"技术"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("create parent formal tag: %v", err)
	}
	routerTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		ParentID:    &techTag.ID,
		Name:        "tech/soft-router",
		Aliases:     []string{"软路由", "openwrt", "旁路由"},
		Status:      domain.TagStatusFormal,
		Description: "软路由与家庭网关",
	})
	if err != nil {
		t.Fatalf("create child formal tag: %v", err)
	}

	// Depth > 2 must be rejected.
	if _, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		ParentID: &routerTag.ID,
		Name:     "tech/soft-router/mihomo",
		Status:   domain.TagStatusFormal,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for depth-3 tag, got %v", err)
	}

	// Alias uniqueness enforced across tags, identifying colliding tag name.
	if _, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		Name:    "network/gateway",
		Aliases: []string{"OpenWrt"},
		Status:  domain.TagStatusFormal,
	}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "tech/soft-router") {
		t.Fatalf("expected ErrConflict naming tech/soft-router for duplicate tag alias, got %v", err)
	}

	// A05: Search by Chinese alias "软路由" and alias "openwrt" both hit tech/soft-router with matched_aliases.
	zhSearch, err := lib.ListTags(ctx, admin, core.ListTagsInput{Query: "软路由"})
	if err != nil || len(zhSearch.Tags) != 1 || zhSearch.Tags[0].ID != routerTag.ID || zhSearch.Tags[0].MatchedBy != "alias" || len(zhSearch.Tags[0].MatchedAliases) != 1 || zhSearch.Tags[0].MatchedAliases[0] != "软路由" {
		t.Fatalf("Chinese alias tag search mismatch: res=%+v err=%v", zhSearch, err)
	}
	aliasSearch, err := lib.ListTags(ctx, admin, core.ListTagsInput{Query: "openwrt"})
	if err != nil || len(aliasSearch.Tags) != 1 || aliasSearch.Tags[0].ID != routerTag.ID || aliasSearch.Tags[0].MatchedBy != "alias" || len(aliasSearch.Tags[0].MatchedAliases) != 1 || aliasSearch.Tags[0].MatchedAliases[0] != "openwrt" {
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

func TestTagSimplifyUpdatePromoteAliasesAndSearch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lib, _ := newTestLibrary(t, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})
	rw := rwTokenPrincipal()
	ro := roTokenPrincipal()

	// Create formal tag + second tag + item attached to formal tag.
	router, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "tech/soft-router",
		Aliases: []string{"软路由", "openwrt", "旁路由"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag router: %v", err)
	}
	other, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "lang/ai",
		Aliases: []string{"llm"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag other: %v", err)
	}
	itemRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:    "https://example.com/router-guide",
		Title:  "Router Guide",
		TagIDs: []string{router.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	// 1. Search by primary name vs alias returns matched_by and ordered matched_aliases.
	nameList, err := lib.ListTags(ctx, ro, core.ListTagsInput{Query: "soft-router"})
	if err != nil || len(nameList.Tags) != 1 {
		t.Fatalf("ListTags primary query: got %+v err=%v", nameList.Tags, err)
	}
	if nameList.Tags[0].MatchedBy != "name" || len(nameList.Tags[0].MatchedAliases) != 0 {
		t.Fatalf("expected matched_by=name with no matched_aliases, got %+v", nameList.Tags[0])
	}

	aliasList, err := lib.ListTags(ctx, ro, core.ListTagsInput{Query: "路由"})
	if err != nil || len(aliasList.Tags) != 1 {
		t.Fatalf("ListTags alias query: got %+v err=%v", aliasList.Tags, err)
	}
	if aliasList.Tags[0].MatchedBy != "alias" || len(aliasList.Tags[0].MatchedAliases) != 2 {
		t.Fatalf("expected matched_by=alias with 2 matched_aliases, got %+v", aliasList.Tags[0])
	}

	// 2. Atomic promote_alias moves alias -> name and old primary -> aliases[0], keeping search in sync!
	promoteVal := "软路由"
	promoted, err := lib.UpdateTag(ctx, rw, router.ID, core.UpdateTagInput{
		PromoteAlias: &promoteVal,
	})
	if err != nil {
		t.Fatalf("UpdateTag PromoteAlias: %v", err)
	}
	if promoted.Name != "软路由" || len(promoted.Aliases) != 3 || promoted.Aliases[0] != "tech/soft-router" {
		t.Fatalf("unexpected promoted tag: %+v", promoted)
	}
	// Item must be searchable by both new primary "软路由" and demoted alias "tech/soft-router".
	if foundNew, err := lib.ListItems(ctx, ro, domain.ItemFilter{Query: "软路由"}); err != nil || len(foundNew.Items) != 1 || foundNew.Items[0].ID != itemRes.Item.ID {
		t.Fatalf("search by promoted name failed: len=%d err=%v", len(foundNew.Items), err)
	}
	if foundOld, err := lib.ListItems(ctx, ro, domain.ItemFilter{Query: "soft-router"}); err != nil || len(foundOld.Items) != 1 || foundOld.Items[0].ID != itemRes.Item.ID {
		t.Fatalf("search by demoted alias failed: len=%d err=%v", len(foundOld.Items), err)
	}

	// PromoteAlias combined with Name or unknown alias must fail with ErrInvalidInput.
	badName := "x"
	if _, err := lib.UpdateTag(ctx, rw, router.ID, core.UpdateTagInput{
		PromoteAlias: &promoteVal,
		Name:         &badName,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("promote_alias + name: got %v, want ErrInvalidInput", err)
	}
	missingAlias := "nonexistent-alias"
	if _, err := lib.UpdateTag(ctx, rw, router.ID, core.UpdateTagInput{
		PromoteAlias: &missingAlias,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("promote_alias missing: got %v, want ErrInvalidInput", err)
	}

	// 3. Rename with keep_old_name_as_alias=false (default) vs true.
	rename1 := "家庭软路由"
	renamedDrop, err := lib.UpdateTag(ctx, rw, router.ID, core.UpdateTagInput{
		Name: &rename1,
	})
	if err != nil {
		t.Fatalf("rename drop old: %v", err)
	}
	if renamedDrop.Name != "家庭软路由" {
		t.Fatalf("unexpected name: %+v", renamedDrop)
	}
	for _, a := range renamedDrop.Aliases {
		if a == "软路由" {
			t.Fatalf("expected old name dropped when keep_old_name_as_alias=false, got %v", renamedDrop.Aliases)
		}
	}

	rename2 := "路由器"
	renamedKeep, err := lib.UpdateTag(ctx, rw, router.ID, core.UpdateTagInput{
		Name:               &rename2,
		KeepOldNameAsAlias: true,
	})
	if err != nil {
		t.Fatalf("rename keep old: %v", err)
	}
	if renamedKeep.Name != "路由器" || len(renamedKeep.Aliases) == 0 || renamedKeep.Aliases[0] != "家庭软路由" {
		t.Fatalf("expected old name prepended to aliases[0], got %+v", renamedKeep)
	}

	// 4. Case-only edits on name and aliases succeed without self-collision.
	upperName := "LANG/AI"
	caseUpdated, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{
		Name:       &upperName,
		Aliases:    []string{"LLM"},
		AliasesSet: true,
	})
	if err != nil {
		t.Fatalf("case-only edit failed: %v", err)
	}
	if caseUpdated.Name != "LANG/AI" || len(caseUpdated.Aliases) != 1 || caseUpdated.Aliases[0] != "LLM" {
		t.Fatalf("unexpected case-only edit result: %+v", caseUpdated)
	}

	// 5. Incremental add_aliases / remove_aliases & mutual exclusivity with aliases.
	incUpdated, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{
		AddAliases:    []string{"大模型", "Agent"},
		RemoveAliases: []string{"llm"}, // case-insensitive remove
	})
	if err != nil {
		t.Fatalf("incremental add/remove aliases: %v", err)
	}
	if len(incUpdated.Aliases) != 2 || incUpdated.Aliases[0] != "大模型" || incUpdated.Aliases[1] != "Agent" {
		t.Fatalf("unexpected incremental aliases: %v", incUpdated.Aliases)
	}
	if _, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{
		Aliases:    []string{"foo"},
		AliasesSet: true,
		AddAliases: []string{"bar"},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("aliases + add_aliases: got %v, want ErrInvalidInput", err)
	}

	// 6. Per-alias length validation (1..128 runes).
	tooLong := strings.Repeat("a", 129)
	if _, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{
		AddAliases: []string{tooLong},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("129-char alias: got %v, want ErrInvalidInput", err)
	}

	// 7. 4-way collision detection names colliding tag in ErrConflict message.
	// 7a. name vs other's name
	dupName := "路由器"
	if _, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{Name: &dupName}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "路由器") {
		t.Fatalf("name vs name collision: got %v, want ErrConflict mentioning 路由器", err)
	}
	// 7b. name vs other's alias
	dupAliasAsName := "openwrt"
	if _, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{Name: &dupAliasAsName}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "路由器") {
		t.Fatalf("name vs alias collision: got %v, want ErrConflict mentioning 路由器", err)
	}
	// 7c. alias vs other's name
	if _, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{AddAliases: []string{"路由器"}}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "路由器") {
		t.Fatalf("alias vs name collision: got %v, want ErrConflict mentioning 路由器", err)
	}
	// 7d. alias vs other's alias
	if _, err := lib.UpdateTag(ctx, rw, other.ID, core.UpdateTagInput{AddAliases: []string{"OpenWrt"}}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "路由器") {
		t.Fatalf("alias vs alias collision: got %v, want ErrConflict mentioning 路由器", err)
	}
}

type fakeThumbService struct {
	fetchFn func(ctx context.Context, itemID, sourceURL, platform string) (domain.StoredThumbnail, error)
	probeFn func(ctx context.Context, itemID, pageURL, platform string) (domain.StoredThumbnail, error)
	saveFn  func(ctx context.Context, itemID string, raw []byte) (domain.StoredThumbnail, error)
	deleted []string
}

func (f *fakeThumbService) FetchAndStore(ctx context.Context, itemID, sourceURL, platform string) (domain.StoredThumbnail, error) {
	if f.fetchFn != nil {
		return f.fetchFn(ctx, itemID, sourceURL, platform)
	}
	return domain.StoredThumbnail{}, domain.ErrPermanent
}

func (f *fakeThumbService) ProbeAndStore(ctx context.Context, itemID, pageURL, platform string) (domain.StoredThumbnail, error) {
	if f.probeFn != nil {
		return f.probeFn(ctx, itemID, pageURL, platform)
	}
	return domain.StoredThumbnail{}, domain.ErrPermanent
}

func (f *fakeThumbService) SaveBytes(ctx context.Context, itemID string, raw []byte) (domain.StoredThumbnail, error) {
	if f.saveFn != nil {
		return f.saveFn(ctx, itemID, raw)
	}
	return domain.StoredThumbnail{}, domain.ErrPermanent
}

func (f *fakeThumbService) Read(_ context.Context, _ string) (domain.ThumbnailData, error) {
	return domain.ThumbnailData{}, domain.ErrNotFound
}

func (f *fakeThumbService) Delete(_ context.Context, relPath string) error {
	f.deleted = append(f.deleted, relPath)
	return nil
}

type fakeThumbEnqueuer struct {
	payloads      []domain.FetchThumbnailPayload
	titlePayloads []domain.FetchTitlePayload
}

func (f *fakeThumbEnqueuer) EnqueueThumbnail(_ context.Context, payload domain.FetchThumbnailPayload) (string, error) {
	f.payloads = append(f.payloads, payload)
	return "job_fake_" + payload.ItemID, nil
}

func (f *fakeThumbEnqueuer) EnqueueTitle(_ context.Context, payload domain.FetchTitlePayload) (string, error) {
	f.titlePayloads = append(f.titlePayloads, payload)
	return "job_fake_title_" + payload.ItemID, nil
}

func TestThumbnailRefreshProbeFallbackAndUploadPreservesMeta(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	thumbs := &fakeThumbService{
		fetchFn: func(_ context.Context, _ string, _ string, _ string) (domain.StoredThumbnail, error) {
			return domain.StoredThumbnail{}, domain.ErrPermanent
		},
		probeFn: func(_ context.Context, itemID, pageURL, _ string) (domain.StoredThumbnail, error) {
			return domain.StoredThumbnail{
				RelPath:   "ab/" + itemID + ".webp",
				Width:     180,
				Height:    180,
				Kind:      domain.ThumbnailKindIcon,
				Source:    "apple-touch-icon",
				SourceURL: pageURL + "/apple-touch-icon.png",
			}, nil
		},
		saveFn: func(_ context.Context, itemID string, raw []byte) (domain.StoredThumbnail, error) {
			if string(raw) == "bad" {
				return domain.StoredThumbnail{}, domain.ErrPermanent
			}
			return domain.StoredThumbnail{
				RelPath: "ab/" + itemID + ".webp",
				Width:   640,
				Height:  360,
				Kind:    domain.ThumbnailKindCover,
				Source:  "upload",
			}, nil
		},
	}
	jobs := &fakeThumbEnqueuer{}
	lib, _ := newTestLibrary(t, core.LibraryOptions{
		Now:        clock,
		Thumbnails: thumbs,
		Jobs:       jobs,
	})

	rw := rwTokenPrincipal()
	ro := roTokenPrincipal()

	created, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:                "https://example.com/article",
		Title:              "Example Article",
		ThumbnailSourceURL: "https://cdn.example.com/dead.png",
		MetaJSON:           `{"description":"keep me","stars":42}`,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	item := created.Item
	// Clear enqueue from CreateItem to test RefreshItemThumbnail cleanly.
	jobs.payloads = nil

	// 1. RO token cannot refresh or upload thumbnails.
	if _, err := lib.RefreshItemThumbnail(ctx, ro, item.ID, false); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("RO RefreshItemThumbnail: got %v, want ErrForbidden", err)
	}
	if _, err := lib.UploadItemThumbnail(ctx, ro, item.ID, []byte("ok")); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("RO UploadItemThumbnail: got %v, want ErrForbidden", err)
	}

	// Canonical keys report has_thumbnail=false before thumbnail is persisted.
	keysBefore, err := lib.ListCanonicalKeys(ctx, ro)
	if err != nil {
		t.Fatalf("ListCanonicalKeys before thumbnail: %v", err)
	}
	if len(keysBefore) != 1 || keysBefore[0].ItemID != item.ID || keysBefore[0].HasThumbnail {
		t.Fatalf("expected has_thumbnail=false before probe, got %+v", keysBefore)
	}

	// 2. Refresh when thumbnail is missing enqueues job with PageURL and Force=false.
	refRes, err := lib.RefreshItemThumbnail(ctx, rw, item.ID, false)
	if err != nil {
		t.Fatalf("RefreshItemThumbnail (missing): %v", err)
	}
	if refRes.Status != domain.ThumbnailRefreshStatusQueued || refRes.JobID == "" || len(jobs.payloads) != 1 {
		t.Fatalf("expected queued job, got res=%+v payloads=%+v", refRes, jobs.payloads)
	}

	// 3. ProcessThumbnailJob falls back from dead source_url to ProbeAndStore, preserves meta keys, and records icon kind.
	now = now.Add(time.Minute)
	if _, err := lib.ProcessThumbnailJob(ctx, jobs.payloads[0]); err != nil {
		t.Fatalf("ProcessThumbnailJob: %v", err)
	}
	afterProbe, err := lib.GetItem(ctx, ro, item.ID)
	if err != nil {
		t.Fatalf("GetItem after probe: %v", err)
	}
	if afterProbe.ThumbnailPath != "ab/"+item.ID+".webp" || !afterProbe.UpdatedAt.Equal(now) {
		t.Fatalf("unexpected item after probe: path=%q updated=%v", afterProbe.ThumbnailPath, afterProbe.UpdatedAt)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(afterProbe.MetaJSON), &meta); err != nil {
		t.Fatalf("unmarshal meta: %v", err)
	}
	if meta["description"] != "keep me" || meta["stars"] != float64(42) || meta["thumbnail_kind"] != "icon" || meta["thumbnail_source"] != "apple-touch-icon" {
		t.Fatalf("meta keys not preserved/merged properly: %+v", meta)
	}

	// 4. D21 guard: RefreshItemThumbnail with force=false returns already_present without enqueueing.
	jobs.payloads = nil
	noopRes, err := lib.RefreshItemThumbnail(ctx, rw, item.ID, false)
	if err != nil {
		t.Fatalf("RefreshItemThumbnail (existing, force=false): %v", err)
	}
	if noopRes.Status != domain.ThumbnailRefreshStatusAlreadyPresent || len(jobs.payloads) != 0 {
		t.Fatalf("expected already_present no-op, got res=%+v payloads=%+v", noopRes, jobs.payloads)
	}

	// 5. D21 guard inside ProcessThumbnailJob also skips non-force job if thumbnail already exists.
	skipJSON, err := lib.ProcessThumbnailJob(ctx, domain.FetchThumbnailPayload{ItemID: item.ID, PageURL: item.URL, Force: false})
	if err != nil || !strings.Contains(skipJSON, "already_present") {
		t.Fatalf("expected already_present skip in worker, got json=%q err=%v", skipJSON, err)
	}

	// 6. RefreshItemThumbnail with force=true enqueues force job.
	forceRes, err := lib.RefreshItemThumbnail(ctx, rw, item.ID, true)
	if err != nil {
		t.Fatalf("RefreshItemThumbnail (force=true): %v", err)
	}
	if forceRes.Status != domain.ThumbnailRefreshStatusQueued || len(jobs.payloads) != 1 || !jobs.payloads[0].Force {
		t.Fatalf("expected queued force job, got res=%+v payloads=%+v", forceRes, jobs.payloads)
	}

	// 7. UploadItemThumbnail maps corrupt payload to ErrInvalidInput and updates cover meta cleanly on valid upload.
	if _, err := lib.UploadItemThumbnail(ctx, rw, item.ID, []byte("bad")); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("corrupt UploadItemThumbnail: got %v, want ErrInvalidInput", err)
	}
	now = now.Add(time.Minute)
	uploaded, err := lib.UploadItemThumbnail(ctx, rw, item.ID, []byte("good-cover"))
	if err != nil {
		t.Fatalf("valid UploadItemThumbnail: %v", err)
	}
	if !uploaded.UpdatedAt.Equal(now) {
		t.Fatalf("expected updated_at bumped to %v, got %v", now, uploaded.UpdatedAt)
	}
	meta = map[string]any{}
	_ = json.Unmarshal([]byte(uploaded.MetaJSON), &meta)
	if meta["description"] != "keep me" || meta["thumbnail_kind"] != "cover" || meta["thumbnail_source"] != "upload" {
		t.Fatalf("unexpected meta after upload: %+v", meta)
	}

	// Canonical keys report has_thumbnail=true once thumbnail_path is populated.
	keysAfter, err := lib.ListCanonicalKeys(ctx, ro)
	if err != nil {
		t.Fatalf("ListCanonicalKeys after thumbnail: %v", err)
	}
	if len(keysAfter) != 1 || keysAfter[0].ItemID != item.ID || !keysAfter[0].HasThumbnail {
		t.Fatalf("expected has_thumbnail=true after upload, got %+v", keysAfter)
	}
}

func TestUpdateItemURLRenormalizeReclassifyExternalIDCleanupAndConflicts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	resolver := fakeRedirectResolver{
		redirects: map[string]string{
			"https://b23.tv/move123": "https://www.bilibili.com/video/BV17x411w7KC?spm_id_from=333.1007",
		},
	}
	lib, _ := newTestLibrary(t, core.LibraryOptions{
		RedirectResolver: resolver,
	})
	rw := rwTokenPrincipal()
	ro := roTokenPrincipal()

	folder, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "文档"})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	tag, err := lib.CreateTag(ctx, rw, core.CreateTagInput{Name: "tech/docs", Status: domain.TagStatusFormal})
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}

	// Seed a GitHub repo Item with an explicit GraphQL node_id and personal fields.
	ghRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:           "https://github.com/ogas1024/old-repo",
		Title:         "自定义仓库标题",
		OriginalTitle: "ogas1024/old-repo",
		Note:          "保留我的个人笔记",
		FolderID:      &folder.ID,
		TagIDs:        []string{tag.ID},
		ExternalID:    strPtr("R_kgDOStaleNodeID"),
	})
	if err != nil {
		t.Fatalf("CreateItem github repo: %v", err)
	}

	// Seed a second active Item for collision testing.
	otherRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:   "https://docs.example.com/existing-guide",
		Title: "已有冲突文档",
	})
	if err != nil {
		t.Fatalf("CreateItem other: %v", err)
	}

	// 1. Editing URL with tracking params that normalize to the SAME canonical_key preserves GitHub external_id.
	sameKeyUpdated, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("https://github.com/ogas1024/old-repo?utm_source=newsletter"),
	})
	if err != nil {
		t.Fatalf("UpdateItem same canonical_key: %v", err)
	}
	if sameKeyUpdated.URL != "https://github.com/ogas1024/old-repo" ||
		sameKeyUpdated.ExternalID == nil || *sameKeyUpdated.ExternalID != "R_kgDOStaleNodeID" {
		t.Fatalf("expected external_id preserved when canonical_key unchanged, got %+v", sameKeyUpdated)
	}

	// 2. Editing URL to a DIFFERENT GitHub repo (no derived external_id) clears stale node_id
	//    and keeps title/original_title/folder/tags/note untouched.
	movedRepo, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("https://github.com/ogas1024/moved-repo?utm_medium=email"),
	})
	if err != nil {
		t.Fatalf("UpdateItem moved github repo: %v", err)
	}
	if movedRepo.URL != "https://github.com/ogas1024/moved-repo" ||
		movedRepo.CanonicalKey != "github:repo:ogas1024/moved-repo" ||
		movedRepo.Platform != "github" || movedRepo.Kind != domain.KindRepo {
		t.Fatalf("unexpected moved repo classification: %+v", movedRepo)
	}
	if movedRepo.ExternalID != nil {
		t.Fatalf("expected stale GitHub external_id cleared, got %q", *movedRepo.ExternalID)
	}
	if movedRepo.Title != "自定义仓库标题" || movedRepo.OriginalTitle != "ogas1024/old-repo" ||
		movedRepo.Note != "保留我的个人笔记" || movedRepo.FolderID == nil || *movedRepo.FolderID != folder.ID ||
		len(movedRepo.Tags) != 1 || movedRepo.Tags[0].ID != tag.ID {
		t.Fatalf("personal fields were unexpectedly modified: %+v", movedRepo)
	}

	// Search index must find item by new URL and no longer match old URL.
	foundNew, err := lib.ListItems(ctx, ro, domain.ItemFilter{Query: "moved-repo"})
	if err != nil || foundNew.Total != 1 || foundNew.Items[0].ID != ghRes.Item.ID {
		t.Fatalf("search by new URL failed: total=%d err=%v", foundNew.Total, err)
	}
	foundOld, err := lib.ListItems(ctx, ro, domain.ItemFilter{Query: "old-repo"})
	if err != nil {
		t.Fatalf("search by old URL: %v", err)
	}
	// Note: OriginalTitle still contains "old-repo", so test URL-only domain token below.
	_ = foundOld

	// 3. Cross-platform reclassification via b23.tv redirect: github/repo -> bilibili/video + derived external_id.
	reclassified, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("https://b23.tv/move123"),
	})
	if err != nil {
		t.Fatalf("UpdateItem cross-platform to bilibili: %v", err)
	}
	if reclassified.URL != "https://www.bilibili.com/video/BV17x411w7KC" ||
		reclassified.CanonicalKey != "bilibili:video:BV17x411w7KC" ||
		reclassified.Platform != "bilibili" || reclassified.Kind != domain.KindVideo {
		t.Fatalf("unexpected cross-platform classification: %+v", reclassified)
	}
	if reclassified.ExternalID == nil || *reclassified.ExternalID != "BV17x411w7KC" {
		t.Fatalf("expected derived bilibili external_id BV17x411w7KC, got %v", reclassified.ExternalID)
	}

	// 4. Cross-platform edit to plain web link clears bilibili external_id and updates FTS URL index.
	webUpdated, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("http://fresh-domain-xyz.example.org/manual?utm_campaign=fix"),
	})
	if err != nil {
		t.Fatalf("UpdateItem to web link: %v", err)
	}
	if webUpdated.URL != "http://fresh-domain-xyz.example.org/manual" ||
		webUpdated.CanonicalKey != "url:fresh-domain-xyz.example.org/manual" ||
		webUpdated.Platform != "web" || webUpdated.Kind != domain.KindLink ||
		webUpdated.ExternalID != nil {
		t.Fatalf("unexpected web link after update: %+v", webUpdated)
	}
	// Verify http -> https upgrade on same canonical_key succeeds without self-conflict.
	httpsUpgraded, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("https://fresh-domain-xyz.example.org/manual"),
	})
	if err != nil || httpsUpgraded.URL != "https://fresh-domain-xyz.example.org/manual" {
		t.Fatalf("http->https upgrade failed: item=%+v err=%v", httpsUpgraded, err)
	}
	// Search by new URL succeeds, search by previous BV ID no longer matches.
	if res, err := lib.ListItems(ctx, ro, domain.ItemFilter{Query: "fresh-domain-xyz"}); err != nil || res.Total != 1 {
		t.Fatalf("search by new web domain failed: total=%d err=%v", res.Total, err)
	}
	if res, err := lib.ListItems(ctx, ro, domain.ItemFilter{Query: "BV17x411w7KC"}); err != nil || res.Total != 0 {
		t.Fatalf("stale BV URL should be removed from search index: total=%d err=%v", res.Total, err)
	}

	// 5. Invalid URLs return ErrInvalidInput.
	for _, bad := range []string{"", "   ", "not-a-url", "ftp://example.com/file", "javascript:alert(1)"} {
		if _, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{URL: strPtr(bad)}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("UpdateItem bad URL %q: got %v, want ErrInvalidInput", bad, err)
		}
	}

	// 6. Colliding with another active Item's canonical_key returns ErrConflict naming the colliding Item.
	if _, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("https://docs.example.com/existing-guide?utm_source=dup"),
	}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), otherRes.Item.Title) || !strings.Contains(err.Error(), otherRes.Item.ID) {
		t.Fatalf("canonical_key collision: got %v, want ErrConflict naming %q (%s)", err, otherRes.Item.Title, otherRes.Item.ID)
	}

	// 7. Colliding with another active Item's (platform, external_id) also returns ErrConflict.
	biliOther, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:   "https://www.bilibili.com/video/BV1Q541167Qg",
		Title: "已有 B 站视频",
	})
	if err != nil {
		t.Fatalf("CreateItem biliOther: %v", err)
	}
	if _, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("https://m.bilibili.com/video/BV1Q541167Qg?p=2"),
	}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), biliOther.Item.Title) {
		t.Fatalf("bilibili duplicate collision: got %v, want ErrConflict naming %q", err, biliOther.Item.Title)
	}

	// 8. Soft-deleted (trashed) item does NOT block active URL edit.
	if err := lib.SoftDeleteItem(ctx, rw, otherRes.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem other: %v", err)
	}
	if reused, err := lib.UpdateItem(ctx, rw, ghRes.Item.ID, core.UpdateItemInput{
		URL: strPtr("https://docs.example.com/existing-guide"),
	}); err != nil || reused.CanonicalKey != "url:docs.example.com/existing-guide" {
		t.Fatalf("expected URL reuse after other item trashed, got item=%+v err=%v", reused, err)
	}
}

func TestReorderFoldersAtomicMoveOrderCyclesAndConflicts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	lib, _ := newTestLibrary(t, core.LibraryOptions{})
	admin := webSessionPrincipal()
	ro := roTokenPrincipal()

	// Create three root folders all with default sort_order = 0, plus a nested chain under alpha.
	alpha, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "Alpha"})
	if err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	beta, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "Beta"})
	if err != nil {
		t.Fatalf("create beta: %v", err)
	}
	gamma, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "Gamma"})
	if err != nil {
		t.Fatalf("create gamma: %v", err)
	}
	child, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{ParentID: &alpha.ID, Name: "Child"})
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	grandchild, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{ParentID: &child.ID, Name: "Grandchild"})
	if err != nil {
		t.Fatalf("create grandchild: %v", err)
	}
	// Another folder named "Gamma" under Beta to test sibling conflict on reparent.
	betaGamma, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{ParentID: &beta.ID, Name: "Gamma"})
	if err != nil {
		t.Fatalf("create betaGamma: %v", err)
	}

	// Read-only token rejected.
	if _, err := lib.ReorderFolders(ctx, ro, core.ReorderFoldersInput{
		OrderedIDs: []string{gamma.ID, beta.ID, alpha.ID},
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for RO ReorderFolders, got %v", err)
	}

	// Empty / duplicate / blank / nonexistent IDs rejected.
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty ordered_ids, got %v", err)
	}
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		OrderedIDs: []string{alpha.ID, alpha.ID},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for duplicate ordered_ids, got %v", err)
	}
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		OrderedIDs: []string{"fld_missing"},
	}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing folder, got %v", err)
	}
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   strPtr("fld_missing_parent"),
		OrderedIDs: []string{alpha.ID},
	}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing parent, got %v", err)
	}

	// Cycle detection: self-parent, direct child, deep grandchild.
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   &alpha.ID,
		OrderedIDs: []string{alpha.ID},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for self-parent, got %v", err)
	}
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   &child.ID,
		OrderedIDs: []string{alpha.ID},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for moving into direct child, got %v", err)
	}
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   &grandchild.ID,
		OrderedIDs: []string{alpha.ID},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for moving into grandchild, got %v", err)
	}

	// Sibling name conflict: moving root "Gamma" into Beta (which already has "Gamma") fails with ErrConflict and leaves version untouched.
	beforeTree, err := lib.GetFolderTree(ctx, admin)
	if err != nil {
		t.Fatalf("GetFolderTree before: %v", err)
	}
	if _, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   &beta.ID,
		OrderedIDs: []string{betaGamma.ID, gamma.ID},
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate sibling name under Beta, got %v", err)
	}
	afterConflictTree, err := lib.GetFolderTree(ctx, admin)
	if err != nil {
		t.Fatalf("GetFolderTree after conflict: %v", err)
	}
	if afterConflictTree.StructureVersion != beforeTree.StructureVersion {
		t.Fatalf("expected structure_version unchanged (%d) on conflict, got %d", beforeTree.StructureVersion, afterConflictTree.StructureVersion)
	}

	// 1. Reorder root siblings [Gamma, Beta, Alpha] -> single structure_version bump and normalized sort_order 0, 1, 2.
	reordered, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   nil,
		OrderedIDs: []string{gamma.ID, beta.ID, alpha.ID},
	})
	if err != nil {
		t.Fatalf("ReorderFolders root: %v", err)
	}
	if reordered.StructureVersion != beforeTree.StructureVersion+1 {
		t.Fatalf("expected structure_version=%d, got %d", beforeTree.StructureVersion+1, reordered.StructureVersion)
	}
	if len(reordered.Tree) != 3 || reordered.Tree[0].ID != gamma.ID || reordered.Tree[1].ID != beta.ID || reordered.Tree[2].ID != alpha.ID {
		t.Fatalf("unexpected root order: %+v", reordered.Tree)
	}
	if reordered.Tree[0].SortOrder != 0 || reordered.Tree[1].SortOrder != 1 || reordered.Tree[2].SortOrder != 2 {
		t.Fatalf("expected normalized sort_order 0,1,2, got %d,%d,%d", reordered.Tree[0].SortOrder, reordered.Tree[1].SortOrder, reordered.Tree[2].SortOrder)
	}

	// Idempotent no-op reorder does not bump structure_version again.
	noopRes, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   nil,
		OrderedIDs: []string{gamma.ID, beta.ID, alpha.ID},
	})
	if err != nil {
		t.Fatalf("ReorderFolders noop: %v", err)
	}
	if noopRes.StructureVersion != reordered.StructureVersion {
		t.Fatalf("expected no version bump on idempotent reorder: want %d, got %d", reordered.StructureVersion, noopRes.StructureVersion)
	}

	// 2. Nest Beta as first child under Alpha (before existing Child) atomically in one transaction.
	nested, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   &alpha.ID,
		OrderedIDs: []string{beta.ID, child.ID},
	})
	if err != nil {
		t.Fatalf("ReorderFolders nest beta under alpha: %v", err)
	}
	if nested.StructureVersion != reordered.StructureVersion+1 {
		t.Fatalf("expected single structure_version bump to %d, got %d", reordered.StructureVersion+1, nested.StructureVersion)
	}
	if len(nested.Tree) != 2 || nested.Tree[0].ID != gamma.ID || nested.Tree[1].ID != alpha.ID {
		t.Fatalf("expected roots [Gamma, Alpha], got %+v", nested.Tree)
	}
	alphaNode := nested.Tree[1]
	if len(alphaNode.Children) != 2 || alphaNode.Children[0].ID != beta.ID || alphaNode.Children[1].ID != child.ID {
		t.Fatalf("expected Alpha children [Beta, Child], got %+v", alphaNode.Children)
	}

	// 3. Pull Grandchild all the way back to root at position 0 (unlisted roots Gamma & Alpha preserved in order after it).
	pulled, err := lib.ReorderFolders(ctx, admin, core.ReorderFoldersInput{
		ParentID:   nil,
		OrderedIDs: []string{grandchild.ID},
	})
	if err != nil {
		t.Fatalf("ReorderFolders pull grandchild to root: %v", err)
	}
	if pulled.StructureVersion != nested.StructureVersion+1 {
		t.Fatalf("expected structure_version=%d, got %d", nested.StructureVersion+1, pulled.StructureVersion)
	}
	if len(pulled.Tree) != 3 || pulled.Tree[0].ID != grandchild.ID || pulled.Tree[1].ID != gamma.ID || pulled.Tree[2].ID != alpha.ID {
		t.Fatalf("expected roots [Grandchild, Gamma, Alpha], got %+v", pulled.Tree)
	}
	if pulled.Tree[0].ParentID != nil {
		t.Fatalf("expected grandchild parent_id=nil, got %v", *pulled.Tree[0].ParentID)
	}
}

type fakeTitleProber struct {
	probeFn func(ctx context.Context, pageURL string) (domain.ProbedTitle, error)
}

func (f *fakeTitleProber) ProbeTitle(ctx context.Context, pageURL string) (domain.ProbedTitle, error) {
	if f.probeFn != nil {
		return f.probeFn(ctx, pageURL)
	}
	return domain.ProbedTitle{}, domain.ErrPermanent
}

func TestProbeURLTitleAndAsyncTitleBackfill(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	prober := &fakeTitleProber{
		probeFn: func(_ context.Context, pageURL string) (domain.ProbedTitle, error) {
			switch pageURL {
			case "https://example.com/article":
				return domain.ProbedTitle{Title: "Real Article Title", Source: "og:title"}, nil
			case "https://example.com/edited":
				return domain.ProbedTitle{Title: "Fetched Too Late", Source: "title"}, nil
			case "https://example.com/timeout":
				return domain.ProbedTitle{}, context.DeadlineExceeded
			case "https://example.com/blocked":
				return domain.ProbedTitle{}, fmt.Errorf("%w: probe title returned HTTP 403", domain.ErrPermanent)
			default:
				return domain.ProbedTitle{}, fmt.Errorf("%w: no title found in page head", domain.ErrPermanent)
			}
		},
	}
	jobs := &fakeThumbEnqueuer{}
	lib, _ := newTestLibrary(t, core.LibraryOptions{
		Now:         clock,
		TitleProber: prober,
		Jobs:        jobs,
	})

	rw := rwTokenPrincipal()
	ro := roTokenPrincipal()

	// 1. ProbeURLTitle succeeds for RO principal without mutating DB.
	probed, err := lib.ProbeURLTitle(ctx, ro, "https://example.com/article?utm_source=test")
	if err != nil {
		t.Fatalf("ProbeURLTitle: %v", err)
	}
	if !probed.Available || probed.Title != "Real Article Title" || probed.Source != "og:title" || probed.NormalizedURL != "https://example.com/article" {
		t.Fatalf("unexpected ProbeURLTitle result: %+v", probed)
	}

	// 2. Graceful degradation on timeout & HTTP 403.
	timedOut, err := lib.ProbeURLTitle(ctx, ro, "https://example.com/timeout")
	if err != nil || timedOut.Available || timedOut.Reason != "timeout" {
		t.Fatalf("expected graceful timeout degradation, got res=%+v err=%v", timedOut, err)
	}
	blocked, err := lib.ProbeURLTitle(ctx, ro, "https://example.com/blocked")
	if err != nil || blocked.Available || blocked.Reason != "http_error" {
		t.Fatalf("expected graceful http_error degradation, got res=%+v err=%v", blocked, err)
	}

	// 3. CreateItem with explicit title does NOT enqueue fetch_title.
	explicitRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:   "https://example.com/explicit",
		Title: "User Provided Title",
	})
	if err != nil {
		t.Fatalf("CreateItem explicit: %v", err)
	}
	if explicitRes.Item.Title != "User Provided Title" || len(jobs.titlePayloads) != 0 {
		t.Fatalf("expected no title backfill job when title provided, got payloads=%+v", jobs.titlePayloads)
	}

	// 4. CreateItem with empty title returns promptly with fallback title and enqueues async backfill.
	headlessRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:            "https://example.com/article",
		CaptureChannel: domain.ChannelTGBot,
	})
	if err != nil {
		t.Fatalf("CreateItem headless: %v", err)
	}
	if headlessRes.Item.Title != "example.com/article" {
		t.Fatalf("expected fallback title, got %q", headlessRes.Item.Title)
	}
	if len(jobs.titlePayloads) != 1 || jobs.titlePayloads[0].ItemID != headlessRes.Item.ID || jobs.titlePayloads[0].ExpectedTitle != "example.com/article" {
		t.Fatalf("expected 1 FetchTitlePayload, got %+v", jobs.titlePayloads)
	}

	// ProcessTitleJob backfills untouched fallback title and updates FTS5 search index.
	now = now.Add(time.Minute)
	if _, err := lib.ProcessTitleJob(ctx, jobs.titlePayloads[0]); err != nil {
		t.Fatalf("ProcessTitleJob: %v", err)
	}
	afterBackfill, err := lib.GetItem(ctx, ro, headlessRes.Item.ID)
	if err != nil {
		t.Fatalf("GetItem after backfill: %v", err)
	}
	if afterBackfill.Title != "Real Article Title" || afterBackfill.OriginalTitle != "Real Article Title" {
		t.Fatalf("expected backfilled title & original_title, got title=%q orig=%q", afterBackfill.Title, afterBackfill.OriginalTitle)
	}
	found, err := lib.ListItems(ctx, ro, domain.ItemFilter{Query: "Real Article"})
	if err != nil {
		t.Fatalf("ListItems search after backfill: %v", err)
	}
	if found.Total != 1 || found.Items[0].ID != headlessRes.Item.ID {
		t.Fatalf("expected FTS5 search to find backfilled title, got total=%d", found.Total)
	}

	// 5. ProcessTitleJob NEVER overwrites a title manually edited by the user before the job runs.
	jobs.titlePayloads = nil
	editedRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL: "https://example.com/edited",
	})
	if err != nil {
		t.Fatalf("CreateItem edited: %v", err)
	}
	if len(jobs.titlePayloads) != 1 {
		t.Fatalf("expected queued title job, got %+v", jobs.titlePayloads)
	}
	customTitle := "My Manual Title"
	if _, err := lib.UpdateItem(ctx, rw, editedRes.Item.ID, core.UpdateItemInput{Title: &customTitle}); err != nil {
		t.Fatalf("UpdateItem manual title: %v", err)
	}
	jobOut, err := lib.ProcessTitleJob(ctx, jobs.titlePayloads[0])
	if err != nil {
		t.Fatalf("ProcessTitleJob on edited item: %v", err)
	}
	if !strings.Contains(jobOut, "title_already_edited") {
		t.Fatalf("expected skipped title_already_edited, got %s", jobOut)
	}
	afterSkip, err := lib.GetItem(ctx, ro, editedRes.Item.ID)
	if err != nil {
		t.Fatalf("GetItem after skip: %v", err)
	}
	if afterSkip.Title != "My Manual Title" {
		t.Fatalf("manual title was overwritten: got %q", afterSkip.Title)
	}
}
