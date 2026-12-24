package core_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

func TestHybridSearchCJKShortLongTermsAndHighlighting(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	lib, st := newTestLibrary(t, core.LibraryOptions{})
	admin := webSessionPrincipal()

	// Create Folder hierarchy: 技术 -> 家庭网络
	techFolder, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "技术"})
	if err != nil {
		t.Fatalf("create tech folder: %v", err)
	}
	netFolder, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{ParentID: &techFolder.ID, Name: "家庭网络"})
	if err != nil {
		t.Fatalf("create net folder: %v", err)
	}

	// Create 2-level Tag hierarchy: tech -> tech/soft-router (aliases: 软路由, openwrt, 旁路由)
	techTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		Name:    "tech",
		Aliases: []string{"技术"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("create tech tag: %v", err)
	}
	routerTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		ParentID: &techTag.ID,
		Name:     "tech/soft-router",
		Aliases:  []string{"软路由", "openwrt", "旁路由"},
		Status:   domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("create router tag: %v", err)
	}

	// Item 1: GitHub repo with truncated README, bilingual tag, note, and C++ / Go / AI terms.
	repoMeta, _ := json.Marshal(map[string]any{
		"owner":       "ogas1024",
		"language":    "Go",
		"description": "Home AI gateway toolkit",
		"readme":      "这是一份详细的指南，帮助你在低功耗小主机上一键部署 OpenWrt 旁路由网关与 mihomo 透明代理，支持 C++ 和 Go 扩展。",
	})
	repoItem, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:      "https://github.com/ogas1024/home-gateway",
		Title:    "家庭网关项目",
		Note:     "记一个要点：B站视频里提到的 AI 助手配置放这里",
		FolderID: &netFolder.ID,
		TagIDs:   []string{routerTag.ID},
		Keywords: "networking,nas,homelab",
		MetaJSON: string(repoMeta),
	})
	if err != nil {
		t.Fatalf("create repo item: %v", err)
	}

	// Item 2: Bilibili video in Inbox.
	biliMeta, _ := json.Marshal(map[string]any{
		"uploader":    "极客湾Geekerwan",
		"description": "硬核拆解评测",
	})
	biliItem, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:      "https://www.bilibili.com/video/BV17x411w7KC",
		Title:    "NAS 装机避坑指南",
		Note:     "第 3 分钟讲了功耗对比",
		MetaJSON: string(biliMeta),
	})
	if err != nil {
		t.Fatalf("create bili item: %v", err)
	}

	assertMatchField := func(t *testing.T, item domain.Item, wantField, wantSubstr string) {
		t.Helper()
		for _, m := range item.Matches {
			if m.Field != wantField {
				continue
			}
			if !strings.Contains(strings.ToLower(m.Snippet), strings.ToLower(wantSubstr)) {
				continue
			}
			if len(m.Ranges) == 0 {
				t.Fatalf("expected non-empty highlight ranges for field %q snippet %q", m.Field, m.Snippet)
			}
			runes := []rune(m.Snippet)
			for _, r := range m.Ranges {
				if r.Start < 0 || r.End <= r.Start || r.End > len(runes) {
					t.Fatalf("invalid rune range %+v for snippet %q (len=%d)", r, m.Snippet, len(runes))
				}
			}
			return
		}
		t.Fatalf("expected match field=%q containing %q, got matches=%+v", wantField, wantSubstr, item.Matches)
	}

	// 1. Single Chinese character ("软") -> 1-rune LIKE fallback hits repoItem via tag alias.
	res, err := lib.ListItems(ctx, admin, domain.ItemFilter{Query: "软"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("1-char CJK search '软': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "tag_alias", "tech/soft-router (软路由)")

	// 2. Two-char ASCII ("AI", case-insensitive "ai") and mixed ("b站") -> 2-rune LIKE fallback.
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "ai"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("2-char ASCII search 'ai': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "note", "AI")

	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "b站"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("2-char mixed search 'b站': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "note", "B站")

	// 3. >=3-char FTS5 trigram search on GitHub README ("旁路由网关").
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "旁路由网关"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("trigram README search '旁路由网关': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "readme", "旁路由网关")

	// 4. Hybrid multi-term AND intersection: 2-char "AI" (LIKE) + 3-char "软路由" (FTS5 trigram).
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "AI 软路由"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("hybrid multi-term 'AI 软路由': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "tag_alias", "tech/soft-router (软路由)")
	assertMatchField(t, res.Items[0], "note", "AI")

	// Non-matching second term in AND must return 0.
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "AI 极客湾"})
	if err != nil || res.Total != 0 {
		t.Fatalf("hybrid AND mismatch expected 0, got total=%d err=%v", res.Total, err)
	}

	// 5. Tag alias search ("openwrt") -> highlights as "tag_alias" with parentheses AND "readme".
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "openwrt"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("alias search 'openwrt': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "tag_alias", "tech/soft-router (openwrt)")
	assertMatchField(t, res.Items[0], "readme", "OpenWrt")

	// 6. Special FTS5 syntax characters ("tech/soft-router", "C++", "AND", "foo:bar") must not break SQLite FTS5!
	for _, q := range []string{"tech/soft-router", "C++"} {
		res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: q})
		if err != nil || res.Total != 1 {
			t.Fatalf("special char query %q: total=%d err=%v", q, res.Total, err)
		}
	}
	for _, q := range []string{"AND", "NOT", "foo:bar", `"quoted"`, "(parens)", "star*"} {
		if _, err := lib.ListItems(ctx, admin, domain.ItemFilter{Query: q}); err != nil {
			t.Fatalf("FTS5 special syntax query %q should not error: %v", q, err)
		}
	}

	// 7. Meta uploader search ("极客湾") hits biliItem with field="meta".
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "极客湾"})
	if err != nil || res.Total != 1 || res.Items[0].ID != biliItem.Item.ID {
		t.Fatalf("meta uploader search '极客湾': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "meta", "极客湾")

	// 8. Combined filters: hybrid query + Folder subtree + 2-level parent Tag rollup + Platform + Kind.
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{
		FolderID:          techFolder.ID,
		IncludeSubfolders: true,
		TagID:             techTag.ID,
		Platform:          "github",
		Kind:              domain.KindRepo,
		Query:             "Go 软路由",
	})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("combined filter search: total=%d err=%v", res.Total, err)
	}
	// Direct folder without IncludeSubfolders excludes child folder item.
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{
		FolderID:          techFolder.ID,
		IncludeSubfolders: false,
		Query:             "Go 软路由",
	})
	if err != nil || res.Total != 0 {
		t.Fatalf("direct folder exclusion: total=%d err=%v", res.Total, err)
	}

	// 9. Transactional search index sync: updating Tag aliases & Item note immediately reflects in search!
	if _, err := lib.UpdateTag(ctx, admin, routerTag.ID, core.UpdateTagInput{
		Aliases:    []string{"软路由", "openwrt", "旁路由", "immortalwrt"},
		AliasesSet: true,
	}); err != nil {
		t.Fatalf("UpdateTag add alias: %v", err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "immortalwrt"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("search newly added tag alias 'immortalwrt': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "tag_alias", "immortalwrt")

	// Updating Item note updates search index.
	newNote := "替换成全新笔记关键词：零信任组网"
	if _, err := lib.UpdateItem(ctx, admin, biliItem.Item.ID, core.UpdateItemInput{Note: &newNote}); err != nil {
		t.Fatalf("UpdateItem note: %v", err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "零信任组网"})
	if err != nil || res.Total != 1 || res.Items[0].ID != biliItem.Item.ID {
		t.Fatalf("search updated note: total=%d err=%v", res.Total, err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "功耗对比"})
	if err != nil || res.Total != 0 {
		t.Fatalf("old note text should no longer match after UpdateItem: total=%d err=%v", res.Total, err)
	}

	// 10. MergeTag + DeleteTag keep items_search & items_fts in sync!
	draftTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		Name:   "草稿标签词",
		Status: domain.TagStatusDraft,
	})
	if err != nil {
		t.Fatalf("create draft tag: %v", err)
	}
	if _, err := lib.UpdateItem(ctx, admin, biliItem.Item.ID, core.UpdateItemInput{
		AddTagIDs: []string{draftTag.ID},
	}); err != nil {
		t.Fatalf("attach draft tag: %v", err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "草稿标签词"})
	if err != nil || res.Total != 1 || res.Items[0].ID != biliItem.Item.ID {
		t.Fatalf("search newly attached draft tag: total=%d err=%v", res.Total, err)
	}
	// Merge draftTag into routerTag with add_as_alias=true -> searching old draft word now finds BOTH items via alias!
	if _, err := lib.MergeTag(ctx, admin, draftTag.ID, core.MergeTagInput{
		TargetTagID: routerTag.ID,
		AddAsAlias:  true,
	}); err != nil {
		t.Fatalf("MergeTag: %v", err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "草稿标签词"})
	if err != nil || res.Total != 2 {
		t.Fatalf("expected both items searchable by merged alias '草稿标签词', got total=%d err=%v", res.Total, err)
	}
	// Delete routerTag -> items are re-synced and no longer match "immortalwrt".
	if err := lib.DeleteTag(ctx, admin, routerTag.ID); err != nil {
		t.Fatalf("DeleteTag: %v", err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "immortalwrt"})
	if err != nil || res.Total != 0 {
		t.Fatalf("expected 0 hits after deleting tag, got total=%d err=%v", res.Total, err)
	}

	// Verify keywords and URL highlighting directly.
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "homelab"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("keywords search 'homelab': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "keywords", "homelab")

	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "home-gateway"})
	if err != nil || res.Total != 1 || res.Items[0].ID != repoItem.Item.ID {
		t.Fatalf("url search 'home-gateway': total=%d err=%v", res.Total, err)
	}
	assertMatchField(t, res.Items[0], "url", "home-gateway")

	// 11. Full ReindexSearch rebuilds all entries cleanly.
	indexed, err := lib.ReindexSearch(ctx)
	if err != nil || indexed != 2 {
		t.Fatalf("ReindexSearch: indexed=%d err=%v", indexed, err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Query: "旁路由网关"})
	if err != nil || res.Total != 1 {
		t.Fatalf("post-reindex search failed: total=%d err=%v", res.Total, err)
	}

	// 11. Purging an Item removes it from both items_search and items_fts.
	if err := lib.SoftDeleteItem(ctx, admin, biliItem.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem: %v", err)
	}
	// While in Trash, searching with Trash=true still finds it!
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Trash: true, Query: "零信任组网"})
	if err != nil || res.Total != 1 {
		t.Fatalf("search inside trash: total=%d err=%v", res.Total, err)
	}
	if _, err := lib.PurgeItem(ctx, admin, biliItem.Item.ID); err != nil {
		t.Fatalf("PurgeItem: %v", err)
	}
	res, err = lib.ListItems(ctx, admin, domain.ItemFilter{Trash: true, Query: "零信任组网"})
	if err != nil || res.Total != 0 {
		t.Fatalf("purged item must not match trash search: total=%d err=%v", res.Total, err)
	}
	// Verify ReindexSearch count is now 1.
	indexedAfterPurge, err := st.ReindexSearch(ctx)
	if err != nil || indexedAfterPurge != 1 {
		t.Fatalf("expected 1 indexed item after purge, got %d err=%v", indexedAfterPurge, err)
	}
}
