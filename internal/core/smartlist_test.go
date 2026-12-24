package core_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

func setupSmartListFixture(t *testing.T) (*core.Library, *core.Structure, *store.Store, time.Time) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "smartlist_test.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	fixedNow := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return fixedNow }

	lib := core.NewLibrary(st, core.LibraryOptions{
		Normalizer: urlnorm.MustDefault(),
		Now:        clock,
	})
	svc := core.NewStructure(st, core.StructureOptions{Now: clock})
	return lib, svc, st, fixedNow
}

func TestSmartListQueryEngineNestingAndPredicates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lib, _, _, now := setupSmartListFixture(t)
	rw := webSessionPrincipal()

	// Build Folder hierarchy: 技术 -> 家庭网络, and 生活.
	fTech, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "技术"})
	if err != nil {
		t.Fatalf("create folder 技术: %v", err)
	}
	fNet, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{ParentID: &fTech.ID, Name: "家庭网络"})
	if err != nil {
		t.Fatalf("create folder 家庭网络: %v", err)
	}
	fLife, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "生活"})
	if err != nil {
		t.Fatalf("create folder 生活: %v", err)
	}

	// Build 2-level bilingual Tags: tech -> tech/soft-router (软路由 / openwrt), topic/ai (人工智能), status/active, draft-temp.
	tTech, err := lib.CreateTag(ctx, rw, core.CreateTagInput{NameEN: "tech", NameZH: "技术", Status: domain.TagStatusFormal})
	if err != nil {
		t.Fatalf("create parent tag tech: %v", err)
	}
	tRouter, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		ParentID: &tTech.ID,
		NameEN:   "tech/soft-router",
		NameZH:   "软路由",
		Aliases:  []string{"openwrt", "旁路由"},
		Status:   domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("create child tag tech/soft-router: %v", err)
	}
	tAI, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		NameEN: "topic/ai",
		NameZH: "人工智能",
		Status: domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("create tag topic/ai: %v", err)
	}
	tDraft, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		NameEN: "inbox-todo",
		Status: domain.TagStatusDraft,
	})
	if err != nil {
		t.Fatalf("create draft tag: %v", err)
	}

	tOld := now.Add(-40 * 24 * time.Hour)
	tRecent := now.Add(-3 * 24 * time.Hour)

	// 1. Bilibili video in 家庭网络, tagged tech/soft-router, with note, duration=480s.
	itBiliVid, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:             "https://www.bilibili.com/video/BV1xx411c7mD",
		Title:           "OpenWrt 家庭软路由实战",
		Note:            "重点看 P2 旁路由网关配置",
		FolderID:        &fNet.ID,
		TagIDs:          []string{tRouter.ID},
		MetaJSON:        `{"uploader":"折腾实验室","duration":480,"is_invalid":false}`,
		CaptureChannel:  domain.ChannelImport,
		SourceCreatedAt: &tRecent,
	})
	if err != nil {
		t.Fatalf("create bili video: %v", err)
	}

	// 2. Bilibili account (UP主) in 技术, tagged topic/ai, no note.
	itBiliUP, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:             "https://space.bilibili.com/539418077",
		Title:           "AI 架构师频道",
		FolderID:        &fTech.ID,
		TagIDs:          []string{tAI.ID},
		MetaJSON:        `{"nickname":"AI 架构师","bio":"专注大模型"}`,
		CaptureChannel:  domain.ChannelImport,
		SourceCreatedAt: &tOld,
	})
	if err != nil {
		t.Fatalf("create bili account: %v", err)
	}

	// 3. GitHub repo in 技术, Go, 1500 stars, not archived, with README.
	itRepoGo, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:             "https://github.com/ogas1024/router-go",
		Title:           "ogas1024/router-go",
		Note:            "Go 写的软路由工具",
		FolderID:        &fTech.ID,
		TagIDs:          []string{tRouter.ID},
		MetaJSON:        `{"primary_language":"Go","stars":1500,"archived":false,"owner":"ogas1024","readme":"Fast Go mesh gateway for home labs"}`,
		CaptureChannel:  domain.ChannelImport,
		SourceCreatedAt: &tRecent,
	})
	if err != nil {
		t.Fatalf("create go repo: %v", err)
	}

	// 4. GitHub archived Rust repo in Inbox (no folder), 300 stars, draft tag.
	itRepoRust, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:             "https://github.com/example/old-rust-cli",
		Title:           "example/old-rust-cli",
		TagIDs:          []string{tDraft.ID},
		MetaJSON:        `{"primary_language":"Rust","stars":300,"archived":true,"owner":"example"}`,
		CaptureChannel:  domain.ChannelWeb,
		SourceCreatedAt: &tOld,
	})
	if err != nil {
		t.Fatalf("create rust repo: %v", err)
	}

	// 5. YouTube long video in 生活, duration=1800s, no tags.
	itYT, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:             "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		Title:           "咖啡冲煮完整指南",
		FolderID:        &fLife.ID,
		MetaJSON:        `{"channel":"Coffee Lab","duration":1800}`,
		CaptureChannel:  domain.ChannelExtension,
		SourceCreatedAt: &tRecent,
	})
	if err != nil {
		t.Fatalf("create youtube video: %v", err)
	}

	// 6. Trashed Bilibili video — MUST NEVER appear in any SmartList!
	itTrashed, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://www.bilibili.com/video/BV1yy411c7mE",
		Title:    "已删除的软路由视频",
		FolderID: &fNet.ID,
		TagIDs:   []string{tRouter.ID},
		MetaJSON: `{"uploader":"折腾实验室","duration":300}`,
	})
	if err != nil {
		t.Fatalf("create trashed video: %v", err)
	}
	if err := lib.SoftDeleteItem(ctx, rw, itTrashed.Item.ID); err != nil {
		t.Fatalf("soft delete video: %v", err)
	}

	// --- Test 1: Create parent SmartList "B站内容" via query_text & child SmartList "B站软路由视频" ---
	// Verify default view_mode inference: parent has no kind -> list; child has kind=video -> card!
	slBiliRoot, err := lib.CreateSmartList(ctx, rw, core.CreateSmartListInput{
		Name:      "B站内容",
		QueryText: "platform=bilibili",
		SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("CreateSmartList B站内容: %v", err)
	}
	if slBiliRoot.ViewMode != domain.ViewModeList {
		t.Fatalf("expected inferred view_mode=list, got %s", slBiliRoot.ViewMode)
	}
	if slBiliRoot.ItemCount != 2 { // itBiliVid + itBiliUP (trashed excluded!)
		t.Fatalf("expected B站内容 count=2, got %d", slBiliRoot.ItemCount)
	}

	// Child SmartList inherits platform=bilibili AND adds kind=video AND tag=软路由 (resolved via Chinese name to tag_id!).
	slBiliRouter, err := lib.CreateSmartList(ctx, rw, core.CreateSmartListInput{
		ParentID:  &slBiliRoot.ID,
		Name:      "B站软路由视频",
		QueryText: "kind=video AND tag=软路由 AND duration<600",
		SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("CreateSmartList child: %v", err)
	}
	if slBiliRouter.ViewMode != domain.ViewModeCard {
		t.Fatalf("expected inferred view_mode=card for kind=video, got %s", slBiliRouter.ViewMode)
	}
	if slBiliRouter.ItemCount != 1 {
		t.Fatalf("expected B站软路由视频 count=1, got %d", slBiliRouter.ItemCount)
	}
	// Verify QueryAST stored stable internal tag ID (not the Chinese label!).
	if !strings.Contains(slBiliRouter.QueryASTJSON, tRouter.ID) {
		t.Fatalf("expected stable tag ID %s in query_ast_json, got %s", tRouter.ID, slBiliRouter.QueryASTJSON)
	}
	resChild, err := lib.ExecuteSmartList(ctx, rw, slBiliRouter.ID, domain.SmartListQueryOptions{})
	if err != nil {
		t.Fatalf("ExecuteSmartList child: %v", err)
	}
	if resChild.Total != 1 || resChild.Items[0].ID != itBiliVid.Item.ID {
		t.Fatalf("unexpected child SmartList items: %+v", resChild.Items)
	}

	// --- Test 2: Repo SmartList infers table view_mode + sorts by stars ---
	slRepos, err := lib.CreateSmartList(ctx, rw, core.CreateSmartListInput{
		Name:      "活跃 GitHub 仓库",
		QueryText: "kind=repo AND NOT archived=true AND stars>=500 AND lang=Go",
		SortBy:    "stars",
		SortDir:   "desc",
	})
	if err != nil {
		t.Fatalf("CreateSmartList repos: %v", err)
	}
	if slRepos.ViewMode != domain.ViewModeTable {
		t.Fatalf("expected inferred view_mode=table for kind=repo, got %s", slRepos.ViewMode)
	}
	resRepos, err := lib.ExecuteSmartList(ctx, rw, slRepos.ID, domain.SmartListQueryOptions{})
	if err != nil {
		t.Fatalf("ExecuteSmartList repos: %v", err)
	}
	if resRepos.Total != 1 || resRepos.Items[0].ID != itRepoGo.Item.ID {
		t.Fatalf("expected only router-go, got %+v", resRepos.Items)
	}

	// --- Test 3: 2-level Tag rollup (parent tag #tech matches items tagged with child #tech/soft-router) ---
	prevTechTag, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryText: "tag=tech",
	})
	if err != nil {
		t.Fatalf("PreviewSmartList tag=tech: %v", err)
	}
	if prevTechTag.Total != 2 { // itBiliVid + itRepoGo
		t.Fatalf("expected 2-level tag rollup count=2, got %d", prevTechTag.Total)
	}

	// --- Test 4: Folder subtree + NOT 2-valued SQLite logic (Inbox items must match NOT folder=技术!) ---
	prevTechFolder, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryText: `folder="技术"`,
	})
	if err != nil {
		t.Fatalf("PreviewSmartList folder=技术: %v", err)
	}
	if prevTechFolder.Total != 3 { // itBiliVid (in 家庭网络 child!) + itBiliUP + itRepoGo
		t.Fatalf("expected folder subtree count=3, got %d", prevTechFolder.Total)
	}

	prevNotTechFolder, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryText: `NOT folder="技术"`,
	})
	if err != nil {
		t.Fatalf("PreviewSmartList NOT folder=技术: %v", err)
	}
	// Must include BOTH itLife (folder=生活) AND itRepoRust (folder_id IS NULL / Inbox)!
	if prevNotTechFolder.Total != 2 {
		t.Fatalf("expected NOT folder=技术 count=2 (including Inbox item), got %d", prevNotTechFolder.Total)
	}
	gotNotTechIDs := []string{prevNotTechFolder.Items[0].ID, prevNotTechFolder.Items[1].ID}
	if !slices.Contains(gotNotTechIDs, itRepoRust.Item.ID) || !slices.Contains(gotNotTechIDs, itYT.Item.ID) {
		t.Fatalf("expected Inbox + 生活 items in NOT folder=技术, got %v", gotNotTechIDs)
	}

	// Direct folder match (include_subfolders=false) should exclude itBiliVid in child 家庭网络.
	includeSubFalse := false
	prevDirectTech, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryAST: &domain.SmartListNode{
			Field:             "folder_id",
			Op:                "eq",
			Value:             fTech.ID,
			IncludeSubfolders: &includeSubFalse,
		},
	})
	if err != nil {
		t.Fatalf("PreviewSmartList direct folder: %v", err)
	}
	if prevDirectTech.Total != 2 {
		t.Fatalf("expected direct folder 技术 count=2, got %d", prevDirectTech.Total)
	}

	// --- Test 5: Complex OR + parentheses + has:note + meta.uploader + source_created_at within_days ---
	prevComplex, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryText: `(platform=bilibili OR platform=youtube) AND kind=video AND source_created_at=7d`,
		SortBy:    "duration",
		SortDir:   "asc",
	})
	if err != nil {
		t.Fatalf("PreviewSmartList complex: %v", err)
	}
	if prevComplex.Total != 2 || prevComplex.Items[0].ID != itBiliVid.Item.ID || prevComplex.Items[1].ID != itYT.Item.ID {
		t.Fatalf("expected [bili(480s), yt(1800s)], got total=%d items=%+v", prevComplex.Total, prevComplex.Items)
	}

	prevNoteAndUploader, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryText: `has:note AND uploader~"折腾"`,
	})
	if err != nil {
		t.Fatalf("PreviewSmartList has:note + uploader: %v", err)
	}
	if prevNoteAndUploader.Total != 1 || prevNoteAndUploader.Items[0].ID != itBiliVid.Item.ID {
		t.Fatalf("expected itBiliVid, got %+v", prevNoteAndUploader.Items)
	}

	prevDraftInbox, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryText: `is:inbox AND tag_status=draft`,
	})
	if err != nil {
		t.Fatalf("PreviewSmartList inbox + draft: %v", err)
	}
	if prevDraftInbox.Total != 1 || prevDraftInbox.Items[0].ID != itRepoRust.Item.ID {
		t.Fatalf("expected itRepoRust, got %+v", prevDraftInbox.Items)
	}

	// --- Test 6: Hybrid CJK/ASCII keyword search inside SmartList + highlight matches ---
	prevKeyword, err := lib.PreviewSmartList(ctx, rw, core.PreviewSmartListInput{
		QueryText: `Go AND mesh`,
	})
	if err != nil {
		t.Fatalf("PreviewSmartList keyword: %v", err)
	}
	if prevKeyword.Total != 1 || prevKeyword.Items[0].ID != itRepoGo.Item.ID {
		t.Fatalf("expected itRepoGo via hybrid keyword search, got %+v", prevKeyword.Items)
	}
	if len(prevKeyword.Items[0].Matches) == 0 {
		t.Fatalf("expected highlight matches on keyword SmartList result")
	}

	// Extra ad-hoc search layered on ExecuteSmartList.
	resLayered, err := lib.ExecuteSmartList(ctx, rw, slBiliRoot.ID, domain.SmartListQueryOptions{
		ExtraQuery: "大模型",
	})
	if err != nil {
		t.Fatalf("ExecuteSmartList layered extra query: %v", err)
	}
	if resLayered.Total != 1 || resLayered.Items[0].ID != itBiliUP.Item.ID || len(resLayered.Items[0].Matches) == 0 {
		t.Fatalf("expected itBiliUP with highlight matches, got total=%d items=%+v", resLayered.Total, resLayered.Items)
	}

	// --- Test 7: Hierarchy tree & cycle prevention ---
	treeResp, err := lib.ListSmartLists(ctx, rw)
	if err != nil {
		t.Fatalf("ListSmartLists: %v", err)
	}
	if len(treeResp.SmartLists) != 3 || len(treeResp.Tree) != 2 {
		t.Fatalf("expected 3 flat smartlists and 2 roots, got flat=%d roots=%d", len(treeResp.SmartLists), len(treeResp.Tree))
	}
	// slRepos has default sort_order=0, slBiliRoot has sort_order=1.
	if treeResp.Tree[0].ID != slRepos.ID || treeResp.Tree[1].ID != slBiliRoot.ID {
		t.Fatalf("expected roots ordered by sort_order [slRepos, slBiliRoot], got [%s, %s]", treeResp.Tree[0].ID, treeResp.Tree[1].ID)
	}
	if len(treeResp.Tree[1].Children) != 1 || treeResp.Tree[1].Children[0].ID != slBiliRouter.ID {
		t.Fatalf("expected nested child under B站内容, got %+v", treeResp.Tree[1].Children)
	}

	// Moving slBiliRoot under its own child slBiliRouter must fail with ErrInvalidInput.
	if _, err := lib.UpdateSmartList(ctx, rw, slBiliRoot.ID, core.UpdateSmartListInput{
		ParentIDSet: true,
		ParentID:    &slBiliRouter.ID,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput on cycle move, got %v", err)
	}

	// Cascade deleting slBiliRoot removes slBiliRouter too, without touching any Items!
	if err := lib.DeleteSmartList(ctx, rw, slBiliRoot.ID); err != nil {
		t.Fatalf("DeleteSmartList root: %v", err)
	}
	if _, err := lib.GetSmartList(ctx, rw, slBiliRouter.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected child SmartList cascade-deleted, got %v", err)
	}
	if _, err := lib.GetItem(ctx, rw, itBiliVid.Item.ID); err != nil {
		t.Fatalf("deleting SmartList must never delete Items: %v", err)
	}
}

// TestSmartListRefactoringCascadeA12 validates Acceptance Case A12 end-to-end:
// Folder rename/move/merge, Tag rename/merge, YAML Plan apply + tag_merges,
// Snapshot rollback, and graceful broken-reference reporting after hard deletion.
func TestSmartListRefactoringCascadeA12(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lib, structSvc, st, _ := setupSmartListFixture(t)
	rw := webSessionPrincipal()

	// Setup Folders & Tags.
	fRoot, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "网络"})
	fSub, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{ParentID: &fRoot.ID, Name: "旁路由"})
	fTarget, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "基础设施"})
	fLeafDel, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "临时目录"})

	tFormal, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{NameEN: "tech/router", NameZH: "路由器", Status: domain.TagStatusFormal})
	tDraft1, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{NameEN: "draft-openwrt", Status: domain.TagStatusDraft})
	tDraft2, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{NameEN: "draft-gateway", Status: domain.TagStatusDraft})

	it1, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://www.bilibili.com/video/BV1A12TEST01",
		Title:    "旁路由实战 A12",
		FolderID: &fSub.ID,
		TagIDs:   []string{tDraft1.ID},
	})
	if err != nil {
		t.Fatalf("create it1: %v", err)
	}
	it2, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://www.bilibili.com/video/BV1A12TEST02",
		Title:    "网关优化 A12",
		FolderID: &fTarget.ID,
		TagIDs:   []string{tDraft2.ID},
	})
	if err != nil {
		t.Fatalf("create it2: %v", err)
	}

	// Create SmartList referencing fSub + tDraft1 (and also an AST with a keyword literally containing tDraft1.ID to prove AST-aware rewrite doesn't corrupt keyword!).
	slFolderAndTag, err := lib.CreateSmartList(ctx, rw, core.CreateSmartListInput{
		Name:      "网络视频视图",
		QueryText: `folder="网络/旁路由" AND tag=draft-openwrt`,
	})
	if err != nil {
		t.Fatalf("create slFolderAndTag: %v", err)
	}
	slForPlanMerge, err := lib.CreateSmartList(ctx, rw, core.CreateSmartListInput{
		Name: "待YAML合并视图",
		QueryAST: &domain.SmartListNode{
			And: []*domain.SmartListNode{
				{Field: "tag_id", Op: "eq", Value: tDraft2.ID},
				{Field: "keyword", Op: "contains", Value: "A12"},
			},
		},
	})
	if err != nil {
		t.Fatalf("create slForPlanMerge: %v", err)
	}
	slDangling, err := lib.CreateSmartList(ctx, rw, core.CreateSmartListInput{
		Name:      "临时目录视图",
		QueryText: `folder="临时目录"`,
	})
	if err != nil {
		t.Fatalf("create slDangling: %v", err)
	}

	// 1. Rename folder 旁路由 -> 家庭网关 & rename tag draft-openwrt -> openwrt-guide: SmartList keeps matching!
	renamedFolder := "家庭网关"
	if _, err := lib.UpdateFolder(ctx, rw, fSub.ID, core.UpdateFolderInput{Name: &renamedFolder}); err != nil {
		t.Fatalf("rename folder: %v", err)
	}
	renamedTag := "openwrt-guide"
	if _, err := lib.UpdateTag(ctx, rw, tDraft1.ID, core.UpdateTagInput{NameEN: &renamedTag}); err != nil {
		t.Fatalf("rename tag: %v", err)
	}
	resAfterRename, err := lib.ExecuteSmartList(ctx, rw, slFolderAndTag.ID, domain.SmartListQueryOptions{})
	if err != nil {
		t.Fatalf("execute after rename: %v", err)
	}
	if resAfterRename.Total != 1 || resAfterRename.Items[0].ID != it1.Item.ID {
		t.Fatalf("A12: SmartList broke after rename: total=%d", resAfterRename.Total)
	}
	if !strings.Contains(resAfterRename.SmartList.QueryText, "网络/家庭网关") ||
		!strings.Contains(resAfterRename.SmartList.QueryText, "openwrt-guide") {
		t.Fatalf("expected QueryText to reflect live renamed folder & tag, got %q", resAfterRename.SmartList.QueryText)
	}

	// 2. Merge folder fSub -> fTarget AND merge tag tDraft1 -> tFormal!
	if _, err := lib.MergeFolder(ctx, rw, fSub.ID, fTarget.ID); err != nil {
		t.Fatalf("MergeFolder: %v", err)
	}
	if _, err := lib.MergeTag(ctx, rw, tDraft1.ID, core.MergeTagInput{TargetTagID: tFormal.ID, AddAsAlias: true}); err != nil {
		t.Fatalf("MergeTag: %v", err)
	}

	resAfterMerge, err := lib.ExecuteSmartList(ctx, rw, slFolderAndTag.ID, domain.SmartListQueryOptions{})
	if err != nil {
		t.Fatalf("execute after merge: %v", err)
	}
	if resAfterMerge.Total != 1 || resAfterMerge.Items[0].ID != it1.Item.ID {
		t.Fatalf("A12: SmartList broke after folder+tag merge: total=%d ast=%s", resAfterMerge.Total, resAfterMerge.SmartList.QueryASTJSON)
	}
	if !strings.Contains(resAfterMerge.SmartList.QueryASTJSON, fTarget.ID) ||
		!strings.Contains(resAfterMerge.SmartList.QueryASTJSON, tFormal.ID) {
		t.Fatalf("A12: expected SmartList AST cascaded to folder=%s tag=%s, got %s", fTarget.ID, tFormal.ID, resAfterMerge.SmartList.QueryASTJSON)
	}

	// 3. External Agent YAML Plan apply with tag_merges (tDraft2 -> tFormal) + folder rename, then Snapshot rollback!
	ver, _ := st.GetStructureVersion(ctx)
	planYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "A12 refactor folders and merge draft-gateway into tech/router"
folders:
  - id: %s
    name: 网络核心
  - id: %s
    name: 家庭基础设施
  - id: %s
    name: 临时目录
tags:
  - id: %s
    name_en: tech/soft-router
    name_zh: 软路由
    aliases: [openwrt-guide]
    status: formal
tag_merges:
  - from: %s
    into: %s
    add_as_alias: true
item_mode: partial
`, ver, fRoot.ID, fTarget.ID, fLeafDel.ID, tFormal.ID, tDraft2.ID, tFormal.ID)

	plan, err := structSvc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: planYAML})
	if err != nil {
		t.Fatalf("ProposePlan: %v", err)
	}
	applied, err := structSvc.ApplyPlan(ctx, rw, plan.ID)
	if err != nil {
		t.Fatalf("ApplyPlan: %v", err)
	}

	// After YAML plan apply: slForPlanMerge cascaded from tDraft2 -> tFormal, so now BOTH it1 and it2 match (both have tFormal + "A12")!
	resAfterPlan, err := lib.ExecuteSmartList(ctx, rw, slForPlanMerge.ID, domain.SmartListQueryOptions{})
	if err != nil {
		t.Fatalf("execute slForPlanMerge after plan: %v", err)
	}
	if resAfterPlan.Total != 2 {
		t.Fatalf("A12: expected 2 items after YAML tag_merge cascade, got %d (ast=%s)", resAfterPlan.Total, resAfterPlan.SmartList.QueryASTJSON)
	}
	if !strings.Contains(resAfterPlan.SmartList.QueryASTJSON, tFormal.ID) {
		t.Fatalf("A12: expected tFormal ID in AST after YAML merge, got %s", resAfterPlan.SmartList.QueryASTJSON)
	}

	// Roll back snapshot -> slForPlanMerge reverts cleanly to tDraft2 and matches only it2 again!
	if _, err := structSvc.RestoreSnapshot(ctx, rw, applied.Snapshot.ID, core.RestoreSnapshotInput{}); err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	resAfterRollback, err := lib.ExecuteSmartList(ctx, rw, slForPlanMerge.ID, domain.SmartListQueryOptions{})
	if err != nil {
		t.Fatalf("execute slForPlanMerge after rollback: %v", err)
	}
	if resAfterRollback.Total != 1 || resAfterRollback.Items[0].ID != it2.Item.ID {
		t.Fatalf("A12: expected 1 item (it2) after snapshot rollback, got total=%d ast=%s", resAfterRollback.Total, resAfterRollback.SmartList.QueryASTJSON)
	}

	// 4. Hard-deleting a referenced leaf folder does not crash SmartList; returns 0 items and surfaces MissingFolderIDs!
	if err := lib.DeleteFolder(ctx, rw, fLeafDel.ID); err != nil {
		t.Fatalf("DeleteFolder fLeafDel: %v", err)
	}
	resDangling, err := lib.ExecuteSmartList(ctx, rw, slDangling.ID, domain.SmartListQueryOptions{})
	if err != nil {
		t.Fatalf("execute dangling SmartList must not fail: %v", err)
	}
	if resDangling.Total != 0 {
		t.Fatalf("expected 0 items for deleted folder SmartList, got %d", resDangling.Total)
	}
	if !slices.Contains(resDangling.SmartList.MissingFolderIDs, fLeafDel.ID) {
		t.Fatalf("expected MissingFolderIDs to contain %s, got %v", fLeafDel.ID, resDangling.SmartList.MissingFolderIDs)
	}
}

func TestSmartListValidationRejectsBadAST(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lib, _, _, _ := setupSmartListFixture(t)
	rw := webSessionPrincipal()

	cases := []struct {
		name string
		in   core.CreateSmartListInput
	}{
		{
			name: "invalid kind",
			in: core.CreateSmartListInput{
				Name:     "bad",
				QueryAST: &domain.SmartListNode{Field: "kind", Op: "eq", Value: "podcast"},
			},
		},
		{
			name: "SQL injection attempt in meta key",
			in: core.CreateSmartListInput{
				Name:     "bad-meta",
				QueryAST: &domain.SmartListNode{Field: "meta.stars') OR 1=1 --", Op: "gt", Value: 10},
			},
		},
		{
			name: "mixed group and leaf",
			in: core.CreateSmartListInput{
				Name: "mixed",
				QueryAST: &domain.SmartListNode{
					And:   []*domain.SmartListNode{{Field: "platform", Op: "eq", Value: "github"}},
					Field: "kind",
					Op:    "eq",
					Value: "repo",
				},
			},
		},
		{
			name: "unknown folder ID",
			in: core.CreateSmartListInput{
				Name:     "unknown-folder",
				QueryAST: &domain.SmartListNode{Field: "folder_id", Op: "eq", Value: "fld_DOESNOTEXIST"},
			},
		},
		{
			name: "unknown tag ID",
			in: core.CreateSmartListInput{
				Name:     "unknown-tag",
				QueryAST: &domain.SmartListNode{Field: "tag_id", Op: "eq", Value: "tag_DOESNOTEXIST"},
			},
		},
		{
			name: "unterminated quote in query_text",
			in: core.CreateSmartListInput{
				Name:      "bad-expr",
				QueryText: `folder="unterminated`,
			},
		},
		{
			name: "both query_ast and query_text",
			in: core.CreateSmartListInput{
				Name:      "both",
				QueryAST:  &domain.SmartListNode{Field: "kind", Op: "eq", Value: "video"},
				QueryText: "kind=video",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := lib.CreateSmartList(ctx, rw, tc.in); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
