package core_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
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
	_ "modernc.org/sqlite"
)

func setupStructureTest(t *testing.T) (*core.Structure, *core.Library, *store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "structure.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		now = now.Add(time.Second)
		return now
	}
	lib := core.NewLibrary(st, core.LibraryOptions{Now: clock})
	svc := core.NewStructure(st, core.StructureOptions{Now: clock})
	return svc, lib, st, dbPath
}

func readOnlyPrincipal() domain.Principal {
	return domain.Principal{
		Method:     domain.AuthMethodToken,
		Actor:      "reader-agent",
		TokenID:    "tok_ro",
		TokenScope: domain.ScopeReadOnly,
	}
}

func readWritePrincipal() domain.Principal {
	return domain.Principal{
		Method:     domain.AuthMethodToken,
		Actor:      "claude-code",
		TokenID:    "tok_rw",
		TokenScope: domain.ScopeReadWrite,
	}
}

func TestGuideAndDigestExportFilters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, _, _ := setupStructureTest(t)
	rw := readWritePrincipal()
	ro := readOnlyPrincipal()

	// Guide defaults to empty, RO cannot update, RW can update and RO can read.
	g0, err := svc.GetGuide(ctx, ro)
	if err != nil || g0.Markdown != "" || g0.UpdatedAt != nil {
		t.Fatalf("initial GetGuide: g=%+v err=%v", g0, err)
	}
	if _, err := svc.UpdateGuide(ctx, ro, "# blocked"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("RO UpdateGuide: got %v, want ErrForbidden", err)
	}
	g1, err := svc.UpdateGuide(ctx, rw, "# Organization Guide\n\n- Keep AI tools under 技术/AI")
	if err != nil || !strings.Contains(g1.Markdown, "Organization Guide") || g1.UpdatedAt == nil {
		t.Fatalf("RW UpdateGuide: g=%+v err=%v", g1, err)
	}
	gRead, err := svc.GetGuide(ctx, ro)
	if err != nil || gRead.Markdown != g1.Markdown {
		t.Fatalf("RO GetGuide after update: g=%+v err=%v", gRead, err)
	}

	// Seed folders (parent + child), 2-level bilingual tags, and items.
	fTech, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "技术"})
	if err != nil {
		t.Fatalf("CreateFolder tech: %v", err)
	}
	fNet, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{ParentID: &fTech.ID, Name: "家庭网络"})
	if err != nil {
		t.Fatalf("CreateFolder net: %v", err)
	}
	tParent, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "tech",
		Aliases: []string{"技术"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag parent: %v", err)
	}
	tChild, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		ParentID: &tParent.ID,
		Name:     "tech/soft-router",
		Aliases:  []string{"软路由", "openwrt"},
		Status:   domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag child: %v", err)
	}

	res1, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://www.bilibili.com/video/BV1xx411c7mD",
		Title:    "OpenWrt 旁路由配置",
		Note:     "12:30 DNS 设置",
		FolderID: &fNet.ID,
		TagIDs:   []string{tChild.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}
	res2, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:    "https://github.com/openwrt/openwrt",
		Title:  "openwrt/openwrt",
		TagIDs: []string{tParent.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}
	// Soft-deleted item must not appear in digest.
	resTrash, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:   "https://example.com/trashed",
		Title: "Trashed Item",
	})
	if err != nil {
		t.Fatalf("CreateItem trash: %v", err)
	}
	if err := lib.SoftDeleteItem(ctx, rw, resTrash.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem: %v", err)
	}

	// Full NDJSON digest has 2 active items.
	raw, count, err := svc.ExportDigestNDJSON(ctx, ro, domain.DigestFilter{})
	if err != nil || count != 2 {
		t.Fatalf("ExportDigestNDJSON all: count=%d err=%v", count, err)
	}
	entries := parseNDJSONEntries(t, raw)
	if len(entries) != 2 {
		t.Fatalf("expected 2 NDJSON lines, got %d", len(entries))
	}
	byID := make(map[string]domain.DigestEntry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	if byID[res1.Item.ID].FolderPath != "技术/家庭网络" || !byID[res1.Item.ID].HasNote {
		t.Fatalf("unexpected digest entry 1: %+v", byID[res1.Item.ID])
	}
	if byID[res2.Item.ID].FolderPath != "" || byID[res2.Item.ID].HasNote {
		t.Fatalf("unexpected digest entry 2: %+v", byID[res2.Item.ID])
	}

	// Subfolder filter: tech with include_subfolders=true finds item 1; false finds 0.
	subEntries, err := svc.ExportDigest(ctx, ro, domain.DigestFilter{FolderID: fTech.ID, IncludeSubfolders: true})
	if err != nil || len(subEntries) != 1 || subEntries[0].ID != res1.Item.ID {
		t.Fatalf("subtree filter: got %+v err=%v", subEntries, err)
	}
	directEntries, err := svc.ExportDigest(ctx, ro, domain.DigestFilter{FolderID: fTech.ID, IncludeSubfolders: false})
	if err != nil || len(directEntries) != 0 {
		t.Fatalf("direct folder filter: got %+v err=%v", directEntries, err)
	}

	// Inbox filter finds item 2.
	inboxEntries, err := svc.ExportDigest(ctx, ro, domain.DigestFilter{Inbox: true})
	if err != nil || len(inboxEntries) != 1 || inboxEntries[0].ID != res2.Item.ID {
		t.Fatalf("inbox filter: got %+v err=%v", inboxEntries, err)
	}

	// Tag parent rollup filter finds BOTH item 1 (child tag) and item 2 (parent tag).
	tagEntries, err := svc.ExportDigest(ctx, ro, domain.DigestFilter{TagID: tParent.ID})
	if err != nil || len(tagEntries) != 2 {
		t.Fatalf("tag rollup filter: got %d entries err=%v", len(tagEntries), err)
	}

	// Platform + Kind filter.
	ghEntries, err := svc.ExportDigest(ctx, ro, domain.DigestFilter{Platform: "github", Kind: domain.KindRepo})
	if err != nil || len(ghEntries) != 1 || ghEntries[0].ID != res2.Item.ID {
		t.Fatalf("platform+kind filter: got %+v err=%v", ghEntries, err)
	}
}

func TestExportStructureYAMLRoundTripIsZeroDiff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, _, _ := setupStructureTest(t)
	rw := readWritePrincipal()

	fRoot, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{
		Name:      "技术",
		Icon:      "cpu",
		SortOrder: 5,
		IsPrivate: true,
	})
	if err != nil {
		t.Fatalf("CreateFolder root: %v", err)
	}
	fChild, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{
		ParentID: &fRoot.ID,
		Name:     "AI",
	})
	if err != nil {
		t.Fatalf("CreateFolder child: %v", err)
	}
	tRoot, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:        "lang",
		Aliases:     []string{"编程语言"},
		Status:      domain.TagStatusFormal,
		Description: "Programming languages",
	})
	if err != nil {
		t.Fatalf("CreateTag root: %v", err)
	}
	tGo, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		ParentID: &tRoot.ID,
		Name:     "lang/go",
		Aliases:  []string{"Go语言", "golang"},
		Status:   domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag go: %v", err)
	}
	if _, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://go.dev/doc/",
		Title:    "Go Docs",
		FolderID: &fChild.ID,
		TagIDs:   []string{tGo.ID},
	}); err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}
	if _, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:   "https://example.com/inbox",
		Title: "Inbox Item",
	}); err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}

	exp, err := svc.ExportStructureYAML(ctx, rw, true)
	if err != nil {
		t.Fatalf("ExportStructureYAML: %v", err)
	}
	if exp.FolderCount != 2 || exp.TagCount != 2 || exp.ItemCount != 2 {
		t.Fatalf("unexpected export counts: %+v", exp)
	}

	plan, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: exp.YAML})
	if err != nil {
		t.Fatalf("ProposePlan on exported YAML: %v\nYAML:\n%s", err, exp.YAML)
	}
	wantZero := domain.PlanDiffSummary{}
	if plan.Diff.Summary != wantZero {
		t.Fatalf("expected zero-diff round-trip, got summary=%+v\nfolderChanges=%+v\ntagChanges=%+v\nmoves=%+v",
			plan.Diff.Summary, plan.Diff.FolderChanges, plan.Diff.TagChanges, plan.Diff.ItemMoves)
	}
}

func TestStructureYAMLValidationInvariants(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, st, _ := setupStructureTest(t)
	rw := readWritePrincipal()

	f1, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "Alpha"})
	f2, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "Beta"})
	tRoot, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{Name: "tech", Status: domain.TagStatusFormal})
	tChild, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{ParentID: &tRoot.ID, Name: "tech/go", Status: domain.TagStatusFormal})
	it1, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/1",
		Title:    "Item 1",
		Note:     "Keep me safe",
		FolderID: &f1.ID,
		TagIDs:   []string{tChild.ID},
	})
	ver, _ := st.GetStructureVersion(ctx)

	cases := []struct {
		name    string
		yaml    string
		wantErr error
		substr  string
	}{
		{
			name: "forbid note modification at syntax level",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Alpha
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
items:
  %s:
    folder: %s
    note: "hacked"
`, ver, f1.ID, f2.ID, tRoot.ID, tChild.ID, tRoot.ID, it1.Item.ID, f2.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "forbids modifying item notes",
		},
		{
			name: "forbid delete field at syntax level",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Alpha
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
items:
  %s:
    delete: true
`, ver, f1.ID, f2.ID, tRoot.ID, tChild.ID, tRoot.ID, it1.Item.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "deleting items",
		},
		{
			name: "reject stale base_version optimistic lock",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Alpha
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
`, ver+99, f1.ID, f2.ID, tRoot.ID, tChild.ID, tRoot.ID),
			wantErr: domain.ErrConflict,
			substr:  "base_version",
		},
		{
			name: "reject deleting non-empty folder without reassigning active item",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
`, ver, f2.ID, tRoot.ID, tChild.ID, tRoot.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "cannot delete non-empty folder",
		},
		{
			name: "reject tag depth greater than 2",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Alpha
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
  - id: new:grandchild
    parent_id: %s
    name: tech/go/generics
    status: formal
`, ver, f1.ID, f2.ID, tRoot.ID, tChild.ID, tRoot.ID, tChild.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "max 2-level tag depth",
		},
		{
			name: "reject duplicate case-insensitive tag name",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Alpha
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    name: TECH
    status: formal
`, ver, f1.ID, f2.ID, tRoot.ID, tChild.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "duplicate tag name",
		},
		{
			name: "reject duplicate sibling folder names",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Same
  - id: %s
    name: Same
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
`, ver, f1.ID, f2.ID, tRoot.ID, tChild.ID, tRoot.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "duplicate sibling folder name",
		},
		{
			name: "reject omitting folders section when folders exist",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
tags:
  - id: %s
    name: tech
    status: formal
`, ver, tRoot.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "folders section is required",
		},
		{
			name: "reject combining tags and add_tags on same item",
			yaml: fmt.Sprintf(`schema_version: 1
base_version: %d
folders:
  - id: %s
    name: Alpha
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
items:
  %s:
    tags: [tech]
    add_tags: [tech/go]
`, ver, f1.ID, f2.ID, tRoot.ID, tChild.ID, tRoot.ID, it1.Item.ID),
			wantErr: domain.ErrInvalidInput,
			substr:  "cannot combine",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: tc.yaml})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v, want %v", err, tc.wantErr)
			}
			if tc.substr != "" && !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.substr)) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.substr)
			}
		})
	}

	// Verify deleting a non-empty folder SUCCEEDS when active item is explicitly moved to Inbox (folder: null).
	okDeleteYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "Retire Alpha and move item to Inbox"
folders:
  - id: %s
    name: Beta
tags:
  - id: %s
    name: tech
    status: formal
  - id: %s
    parent_id: %s
    name: tech/go
    status: formal
items:
  %s:
    folder: null
`, ver, f2.ID, tRoot.ID, tChild.ID, tRoot.ID, it1.Item.ID)
	plan, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: okDeleteYAML})
	if err != nil {
		t.Fatalf("expected valid delete with explicit Inbox reassignment, got: %v", err)
	}
	if plan.Diff.Summary.FoldersDeleted != 1 || plan.Diff.Summary.ItemsMoved != 1 {
		t.Fatalf("unexpected summary: %+v", plan.Diff.Summary)
	}
	if len(plan.Diff.ItemMoves) != 1 || plan.Diff.ItemMoves[0].FromFolderPath != "Alpha" || plan.Diff.ItemMoves[0].ToFolderPath != "Inbox" {
		t.Fatalf("unexpected item moves: %+v", plan.Diff.ItemMoves)
	}
}

func TestApplyPlanSmartListCascadeFolderSwapAndA07Rollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, st, dbPath := setupStructureTest(t)
	rw := readWritePrincipal()

	// Set initial Guide.
	if _, err := svc.UpdateGuide(ctx, rw, "# Guide v1"); err != nil {
		t.Fatalf("UpdateGuide v1: %v", err)
	}

	// Seed folders A, B (will swap names!), and Parent->Child (Parent will be deleted while Child moves to root!).
	fA, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "FolderA"})
	fB, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "FolderB"})
	fOldParent, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "OldParent"})
	fChild, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{ParentID: &fOldParent.ID, Name: "PromotedChild"})

	// Seed tags: formal target + draft tag to merge into formal + draft tag to promote + draft tag to delete.
	tFormal, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "tech/soft-router",
		Aliases: []string{"软路由", "openwrt"},
		Status:  domain.TagStatusFormal,
	})
	tMergeSrc, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "draft-gateway",
		Aliases: []string{"旁路由草稿"},
		Status:  domain.TagStatusDraft,
	})
	tPromote, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:   "ai-draft",
		Status: domain.TagStatusDraft,
	})
	tUnused, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:   "junk-tag",
		Status: domain.TagStatusDraft,
	})

	// Seed a SmartList referencing tMergeSrc.ID so we verify ID cascade on apply AND restore on rollback!
	seedSmartList(t, dbPath, "smt_01TEST", fmt.Sprintf(`{"tag_id":"%s"}`, tMergeSrc.ID))

	// Seed items with personal Notes.
	itRouter, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/router",
		Title:    "旁路由实战",
		Note:     "Original personal note 1",
		FolderID: &fA.ID,
		TagIDs:   []string{tMergeSrc.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem router: %v", err)
	}
	itInbox, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:    "https://example.com/ai-agent",
		Title:  "AI Agent 指南",
		Note:   "Original personal note 2",
		TagIDs: []string{tPromote.ID, tUnused.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem inbox: %v", err)
	}

	verBefore, err := st.GetStructureVersion(ctx)
	if err != nil {
		t.Fatalf("GetStructureVersion: %v", err)
	}

	// Propose comprehensive refactoring YAML.
	planYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "Swap A/B, promote child folder, create new:ai-agents, merge draft-gateway, promote ai-draft"
folders:
  - id: %s
    name: FolderB
    children:
      - id: new:ai-agents
        name: AI Agents
  - id: %s
    name: FolderA
  - id: %s
    name: PromotedChild
tags:
  - id: %s
    name: tech/soft-router
    aliases: [软路由, openwrt]
    status: formal
  - id: %s
    name: topic/ai
    aliases: [人工智能, llm]
    status: formal
  - id: new:format-guide
    name: format/guide
    aliases: [指南]
    status: formal
tag_merges:
  - from: %s
    into: %s
    add_as_alias: true
item_mode: partial
items:
  %s:
    folder: new:ai-agents
    add_tags: [format/guide]
`, verBefore, fA.ID, fB.ID, fChild.ID, tFormal.ID, tPromote.ID, tMergeSrc.ID, tFormal.ID, itInbox.Item.ID)

	plan, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: planYAML})
	if err != nil {
		t.Fatalf("ProposePlan: %v", err)
	}
	if plan.Status != domain.PlanStatusPending || plan.PreviewPath != "/plans/"+plan.ID {
		t.Fatalf("unexpected plan metadata: %+v", plan)
	}
	if plan.Diff.Summary.FoldersCreated != 1 || plan.Diff.Summary.FoldersDeleted != 1 || plan.Diff.Summary.FoldersUpdated != 3 {
		t.Fatalf("unexpected folder diff summary: %+v\nchanges=%+v", plan.Diff.Summary, plan.Diff.FolderChanges)
	}
	if plan.Diff.Summary.TagsCreated != 1 || plan.Diff.Summary.TagsPromoted != 1 || plan.Diff.Summary.TagsMerged != 1 || plan.Diff.Summary.TagsDeleted != 1 {
		t.Fatalf("unexpected tag diff summary: %+v\nchanges=%+v", plan.Diff.Summary, plan.Diff.TagChanges)
	}
	if plan.Diff.Summary.ItemsMoved != 1 || len(plan.Diff.ItemMoves) != 1 {
		t.Fatalf("unexpected move summary: %+v moves=%+v", plan.Diff.Summary, plan.Diff.ItemMoves)
	}
	if plan.Diff.ItemMoves[0].FromFolderPath != "Inbox" || plan.Diff.ItemMoves[0].ToFolderPath != "FolderB/AI Agents" {
		t.Fatalf("unexpected move paths: %+v", plan.Diff.ItemMoves[0])
	}

	// Apply Plan 1!
	applied, err := svc.ApplyPlan(ctx, rw, plan.ID)
	if err != nil {
		t.Fatalf("ApplyPlan: %v", err)
	}
	if applied.Plan.Status != domain.PlanStatusApplied || applied.Plan.SnapshotID == nil {
		t.Fatalf("expected applied plan with snapshot_id, got %+v", applied.Plan)
	}
	if applied.Snapshot.Trigger != domain.SnapshotTriggerPlanApply || applied.Snapshot.GuideMarkdown != "# Guide v1" {
		t.Fatalf("unexpected pre-apply snapshot: %+v", applied.Snapshot)
	}
	if applied.StructureVersion != verBefore+1 {
		t.Fatalf("expected structure_version %d, got %d", verBefore+1, applied.StructureVersion)
	}

	// Re-applying Plan 1 must fail with ErrConflict.
	if _, err := svc.ApplyPlan(ctx, rw, plan.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("re-applying plan: got %v, want ErrConflict", err)
	}

	// Verify post-apply state: SmartList cascaded, merged tag alias added, Notes untouched, search works!
	if gotAST := readSmartListAST(t, dbPath, "smt_01TEST"); !strings.Contains(gotAST, tFormal.ID) || strings.Contains(gotAST, tMergeSrc.ID) {
		t.Fatalf("SmartList ID did not cascade to %s: %s", tFormal.ID, gotAST)
	}
	routerAfter, err := lib.GetItem(ctx, rw, itRouter.Item.ID)
	if err != nil {
		t.Fatalf("GetItem routerAfter: %v", err)
	}
	if routerAfter.Note != "Original personal note 1" {
		t.Fatalf("router Note was mutated: %q", routerAfter.Note)
	}
	if len(routerAfter.Tags) != 1 || routerAfter.Tags[0].ID != tFormal.ID {
		t.Fatalf("expected router item to hold merged tag %s, got %+v", tFormal.ID, routerAfter.Tags)
	}
	inboxAfter, err := lib.GetItem(ctx, rw, itInbox.Item.ID)
	if err != nil {
		t.Fatalf("GetItem inboxAfter: %v", err)
	}
	if inboxAfter.FolderID == nil || inboxAfter.FolderName != "AI Agents" {
		t.Fatalf("expected inbox item moved into AI Agents, got folder=%v name=%q", inboxAfter.FolderID, inboxAfter.FolderName)
	}
	if inboxAfter.Note != "Original personal note 2" {
		t.Fatalf("inbox Note was mutated: %q", inboxAfter.Note)
	}
	// Hybrid search should find router item via merged alias "draft-gateway" AND inbox item via promoted Chinese name "人工智能"!
	searchMerged, err := lib.ListItems(ctx, rw, domain.ItemFilter{Query: "draft-gateway"})
	if err != nil || len(searchMerged.Items) != 1 || searchMerged.Items[0].ID != itRouter.Item.ID {
		t.Fatalf("search by merged alias failed: items=%+v err=%v", searchMerged.Items, err)
	}
	searchPromoted, err := lib.ListItems(ctx, rw, domain.ItemFilter{Query: "人工智能"})
	if err != nil || len(searchPromoted.Items) != 1 || searchPromoted.Items[0].ID != itInbox.Item.ID {
		t.Fatalf("search by promoted zh name failed: items=%+v err=%v", searchPromoted.Items, err)
	}

	// ---------- A07: Edit Note & Add New Item AFTER Refactor, then Roll Back Snapshot ----------
	newNote := "Post-refactor personal note — MUST SURVIVE ROLLBACK!"
	if _, err := lib.UpdateItem(ctx, rw, itInbox.Item.ID, core.UpdateItemInput{Note: &newNote}); err != nil {
		t.Fatalf("UpdateItem note after apply: %v", err)
	}
	postItem, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/added-after-refactor",
		Title:    "Added After Refactor",
		Note:     "Keep post-refactor item intact",
		FolderID: inboxAfter.FolderID, // inside new:ai-agents folder which didn't exist in pre-apply snapshot!
	})
	if err != nil {
		t.Fatalf("CreateItem postItem: %v", err)
	}
	if _, err := svc.UpdateGuide(ctx, rw, "# Guide v2"); err != nil {
		t.Fatalf("UpdateGuide v2: %v", err)
	}

	// DiffSnapshot shows what rolling back to pre-apply snapshot will change.
	snapDiff, err := svc.DiffSnapshot(ctx, rw, applied.Snapshot.ID)
	if err != nil {
		t.Fatalf("DiffSnapshot: %v", err)
	}
	if !snapDiff.GuideChanged || snapDiff.ItemsAddedSinceCount != 1 || snapDiff.ItemsMissingCount != 0 {
		t.Fatalf("unexpected snapshot diff meta: guideChanged=%v addedSince=%d missing=%d",
			snapDiff.GuideChanged, snapDiff.ItemsAddedSinceCount, snapDiff.ItemsMissingCount)
	}
	if snapDiff.Diff.Summary.ItemsMoved < 1 || snapDiff.Diff.Summary.FoldersCreated != 1 || snapDiff.Diff.Summary.FoldersDeleted != 1 {
		t.Fatalf("unexpected snapshot diff summary: %+v", snapDiff.Diff.Summary)
	}

	// Restore pre-apply snapshot (RestoreGuide: false by default).
	restored, err := svc.RestoreSnapshot(ctx, rw, applied.Snapshot.ID, core.RestoreSnapshotInput{})
	if err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	if restored.PreRollbackSnapshot.Trigger != domain.SnapshotTriggerPreRollback {
		t.Fatalf("expected pre_rollback snapshot, got %+v", restored.PreRollbackSnapshot)
	}
	if restored.ItemsPreservedCount != 1 {
		t.Fatalf("expected 1 preserved post-snapshot item, got %d", restored.ItemsPreservedCount)
	}

	// Verify A07 invariants after rollback:
	// 1) itInbox returned to Inbox, original tags restored, AND newly written Note is 100% preserved!
	inboxRolled, err := lib.GetItem(ctx, rw, itInbox.Item.ID)
	if err != nil {
		t.Fatalf("GetItem inboxRolled: %v", err)
	}
	if inboxRolled.FolderID != nil {
		t.Fatalf("expected inbox item rolled back to Inbox, got folder=%v", *inboxRolled.FolderID)
	}
	if inboxRolled.Note != newNote {
		t.Fatalf("A07 VIOLATION: Note was lost on rollback! got=%q want=%q", inboxRolled.Note, newNote)
	}
	if len(inboxRolled.Tags) != 2 {
		t.Fatalf("expected 2 original draft tags restored on inbox item, got %+v", inboxRolled.Tags)
	}

	// 2) Router item back to tMergeSrc tag, SmartList restored to tMergeSrc.ID!
	routerRolled, err := lib.GetItem(ctx, rw, itRouter.Item.ID)
	if err != nil {
		t.Fatalf("GetItem routerRolled: %v", err)
	}
	if routerRolled.FolderID == nil || *routerRolled.FolderID != fA.ID || routerRolled.FolderName != "FolderA" {
		t.Fatalf("expected router item back in FolderA, got %v (%q)", routerRolled.FolderID, routerRolled.FolderName)
	}
	if len(routerRolled.Tags) != 1 || routerRolled.Tags[0].ID != tMergeSrc.ID {
		t.Fatalf("expected router item back on tag %s, got %+v", tMergeSrc.ID, routerRolled.Tags)
	}
	if gotAST := readSmartListAST(t, dbPath, "smt_01TEST"); !strings.Contains(gotAST, tMergeSrc.ID) {
		t.Fatalf("expected SmartList AST restored to %s, got %s", tMergeSrc.ID, gotAST)
	}

	// 3) Post-refactor item still exists with its Note intact, safely placed in Inbox.
	postRolled, err := lib.GetItem(ctx, rw, postItem.Item.ID)
	if err != nil {
		t.Fatalf("GetItem postRolled: %v", err)
	}
	if postRolled.Note != "Keep post-refactor item intact" || postRolled.FolderID != nil {
		t.Fatalf("post-refactor item damaged on rollback: note=%q folder=%v", postRolled.Note, postRolled.FolderID)
	}

	// 4) Guide stayed v2 (RestoreGuide was false); restoring pre_rollback with RestoreGuide=false or restoring appliedSnap with RestoreGuide=true works!
	gNow, _ := svc.GetGuide(ctx, rw)
	if gNow.Markdown != "# Guide v2" {
		t.Fatalf("expected Guide v2 preserved when RestoreGuide=false, got %q", gNow.Markdown)
	}
	if _, err := svc.RestoreSnapshot(ctx, rw, applied.Snapshot.ID, core.RestoreSnapshotInput{RestoreGuide: true}); err != nil {
		t.Fatalf("RestoreSnapshot with RestoreGuide=true: %v", err)
	}
	gRestored, _ := svc.GetGuide(ctx, rw)
	if gRestored.Markdown != "# Guide v1" {
		t.Fatalf("expected Guide v1 restored when RestoreGuide=true, got %q", gRestored.Markdown)
	}
}

func TestBatchUpdateItemsDryRunAndApply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, st, _ := setupStructureTest(t)
	rw := readWritePrincipal()
	ro := readOnlyPrincipal()

	fDest, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "归档"})
	tGo, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "lang/go",
		Aliases: []string{"Go语言", "golang"},
		Status:  domain.TagStatusFormal,
	})
	tOld, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:   "draft-old",
		Status: domain.TagStatusDraft,
	})
	it1, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:    "https://example.com/a",
		Title:  "Item A",
		Note:   "Sacred Note A",
		TagIDs: []string{tOld.ID},
	})
	it2, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:   "https://example.com/b",
		Title: "Item B",
		Note:  "Sacred Note B",
	})
	ver0, _ := st.GetStructureVersion(ctx)

	// Read-only principal rejected.
	if _, err := svc.BatchUpdateItems(ctx, ro, core.BatchUpdateItemsInput{
		ItemIDs:     []string{it1.Item.ID},
		FolderIDSet: true,
		FolderID:    &fDest.ID,
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("RO BatchUpdateItems: got %v, want ErrForbidden", err)
	}

	// Unknown tag rejected by default (create_draft_tags=false).
	if _, err := svc.BatchUpdateItems(ctx, rw, core.BatchUpdateItemsInput{
		ItemIDs: []string{it1.Item.ID},
		AddTags: []string{"nonexistent-tag"},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("unknown tag should fail by default, got %v", err)
	}

	// Dry-run previews moves + bilingual alias tag resolution + draft tag creation without writing!
	dry, err := svc.BatchUpdateItems(ctx, rw, core.BatchUpdateItemsInput{
		ItemIDs:         []string{it1.Item.ID, it2.Item.ID},
		FolderIDSet:     true,
		FolderID:        &fDest.ID,
		AddTags:         []string{"golang", "batch-new-draft"},
		RemoveTags:      []string{"draft-old"},
		CreateDraftTags: true,
		DryRun:          true,
	})
	if err != nil {
		t.Fatalf("dry-run BatchUpdateItems: %v", err)
	}
	if !dry.DryRun || dry.MatchedCount != 2 || dry.UpdatedCount != 2 || dry.ItemsMoved != 2 || dry.ItemsRetagged != 2 {
		t.Fatalf("unexpected dry-run result: %+v", dry)
	}
	if len(dry.CreatedDraftTags) != 1 || dry.CreatedDraftTags[0] != "batch-new-draft" {
		t.Fatalf("expected 1 previewed draft tag, got %+v", dry.CreatedDraftTags)
	}
	// DB must be completely untouched after dry-run.
	verAfterDry, _ := st.GetStructureVersion(ctx)
	if verAfterDry != ver0 {
		t.Fatalf("dry-run bumped structure_version: %d -> %d", ver0, verAfterDry)
	}
	check1, _ := lib.GetItem(ctx, rw, it1.Item.ID)
	if check1.FolderID != nil {
		t.Fatalf("dry-run mutated folder_id!")
	}

	// Real apply!
	applied, err := svc.BatchUpdateItems(ctx, rw, core.BatchUpdateItemsInput{
		ItemIDs:         []string{it1.Item.ID, it2.Item.ID},
		FolderIDSet:     true,
		FolderID:        &fDest.ID,
		AddTags:         []string{"Go语言", "batch-new-draft"},
		RemoveTags:      []string{tOld.ID},
		CreateDraftTags: true,
		DryRun:          false,
	})
	if err != nil {
		t.Fatalf("apply BatchUpdateItems: %v", err)
	}
	if applied.DryRun || applied.UpdatedCount != 2 || applied.StructureVersion != ver0+1 {
		t.Fatalf("unexpected applied result: %+v", applied)
	}

	got1, _ := lib.GetItem(ctx, rw, it1.Item.ID)
	got2, _ := lib.GetItem(ctx, rw, it2.Item.ID)
	if got1.FolderID == nil || *got1.FolderID != fDest.ID || got1.Note != "Sacred Note A" {
		t.Fatalf("unexpected item 1 after batch: folder=%v note=%q", got1.FolderID, got1.Note)
	}
	if got2.FolderID == nil || *got2.FolderID != fDest.ID || got2.Note != "Sacred Note B" {
		t.Fatalf("unexpected item 2 after batch: folder=%v note=%q", got2.FolderID, got2.Note)
	}
	if len(got1.Tags) != 2 || !hasTagID(got1.Tags, tGo.ID) {
		t.Fatalf("unexpected item 1 tags after batch: %+v", got1.Tags)
	}

	// Search index must find item 2 by new draft tag immediately.
	found, err := lib.ListItems(ctx, rw, domain.ItemFilter{Query: "batch-new-draft"})
	if err != nil || len(found.Items) != 2 {
		t.Fatalf("search after batch update failed: got %d err=%v", len(found.Items), err)
	}
}

func TestFullItemModeManualSnapshotPurgedItemRollbackAndDriftRevalidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, st, _ := setupStructureTest(t)
	webSession := domain.Principal{
		Method: domain.AuthMethodSession,
		Actor:  "ogas",
		UserID: "usr_admin",
	}
	rw := readWritePrincipal()

	fOld, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "OldFolder"})
	fKeep, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "KeepFolder"})
	itKeep, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/keep",
		Title:    "Keep Me",
		Note:     "Keep note",
		FolderID: &fOld.ID,
	})
	itUnlisted, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/unlisted",
		Title:    "Goes To Inbox",
		Note:     "Unlisted note",
		FolderID: &fOld.ID,
	})
	itWillPurge, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/will-purge",
		Title:    "Will Be Purged",
		FolderID: &fKeep.ID,
	})

	// Capture manual snapshot before changes.
	manualSnap, err := svc.CreateManualSnapshot(ctx, rw, "Baseline checkpoint")
	if err != nil {
		t.Fatalf("CreateManualSnapshot: %v", err)
	}
	if manualSnap.Trigger != domain.SnapshotTriggerManual || manualSnap.Stats.ItemCount != 3 {
		t.Fatalf("unexpected manual snapshot: %+v", manualSnap)
	}

	// item_mode: full allows deleting fOld while unlisted active items return to Inbox.
	ver, _ := st.GetStructureVersion(ctx)
	fullYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "Full-mode reorganize"
folders:
  - id: %s
    name: KeepFolder
tags: []
item_mode: full
items:
  %s:
    folder: %s
`, ver, fKeep.ID, itKeep.Item.ID, fKeep.ID)

	plan, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: fullYAML})
	if err != nil {
		t.Fatalf("ProposePlan item_mode=full: %v", err)
	}
	if plan.Diff.Summary.FoldersDeleted != 1 || plan.Diff.Summary.ItemsMoved != 3 {
		t.Fatalf("expected 1 deleted folder and 3 item moves (itKeep->KeepFolder, itUnlisted->Inbox, itWillPurge->Inbox), got %+v", plan.Diff.Summary)
	}
	if _, err := svc.ApplyPlan(ctx, rw, plan.ID); err != nil {
		t.Fatalf("ApplyPlan full mode: %v", err)
	}

	gotUnlisted, _ := lib.GetItem(ctx, rw, itUnlisted.Item.ID)
	if gotUnlisted.FolderID != nil || gotUnlisted.Note != "Unlisted note" {
		t.Fatalf("unlisted item should be in Inbox with intact note, got folder=%v note=%q", gotUnlisted.FolderID, gotUnlisted.Note)
	}

	// Soft-delete + permanently purge itWillPurge, then restore manualSnap: rollback must succeed and report ItemsMissingCount=1!
	if err := lib.SoftDeleteItem(ctx, webSession, itWillPurge.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem: %v", err)
	}
	if _, err := lib.PurgeItem(ctx, webSession, itWillPurge.Item.ID); err != nil {
		t.Fatalf("PurgeItem: %v", err)
	}
	res, err := svc.RestoreSnapshot(ctx, rw, manualSnap.ID, core.RestoreSnapshotInput{})
	if err != nil {
		t.Fatalf("RestoreSnapshot with purged item: %v", err)
	}
	if res.ItemsMissingCount != 1 {
		t.Fatalf("expected ItemsMissingCount=1, got %d", res.ItemsMissingCount)
	}

	// Verify mid-flight late arrival into a folder slated for deletion:
	// instead of crashing ApplyPlan with 422, GetPlan surfaces a clear warning and ApplyPlan safely moves it to Inbox!
	fEmpty, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "TempEmpty"})
	verNow, _ := st.GetStructureVersion(ctx)
	delEmptyYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "Delete empty folder"
folders:
  - id: %s
    name: OldFolder
  - id: %s
    name: KeepFolder
tags: []
`, verNow, fOld.ID, fKeep.ID)
	delPlan, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: delEmptyYAML})
	if err != nil {
		t.Fatalf("ProposePlan delete empty folder: %v", err)
	}
	// Now save a brand-new item into fEmpty (CreateItem does not bump structure_version).
	lateRes, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/late-arrival",
		Title:    "Late Arrival",
		Note:     "Keep late note",
		FolderID: &fEmpty.ID,
	})
	if err != nil {
		t.Fatalf("CreateItem late arrival: %v", err)
	}
	// Inspecting the pending plan BEFORE apply surfaces the warning clearly.
	inspectedDel, err := svc.GetPlan(ctx, rw, delPlan.ID)
	if err != nil {
		t.Fatalf("GetPlan before apply: %v", err)
	}
	if len(inspectedDel.Diff.Warnings) != 1 || inspectedDel.Diff.Warnings[0].Code != domain.PlanWarningItemMovedToInboxDeletedDir {
		t.Fatalf("expected pre-apply deleted-folder warning, got %+v", inspectedDel.Diff.Warnings)
	}

	// ApplyPlan succeeds cleanly, moves Late Arrival safely to Inbox, and preserves its Note.
	appliedDel, err := svc.ApplyPlan(ctx, rw, delPlan.ID)
	if err != nil {
		t.Fatalf("ApplyPlan after live item arrival into deleted folder: got %v, want nil", err)
	}
	if len(appliedDel.Warnings) != 1 || appliedDel.Warnings[0].Code != domain.PlanWarningItemMovedToInboxDeletedDir || appliedDel.Warnings[0].ItemID != lateRes.Item.ID {
		t.Fatalf("expected deleted-folder warning on apply result, got %+v", appliedDel.Warnings)
	}
	gotLate, err := lib.GetItem(ctx, rw, lateRes.Item.ID)
	if err != nil {
		t.Fatalf("GetItem late arrival after apply: %v", err)
	}
	if gotLate.FolderID != nil || gotLate.Note != "Keep late note" {
		t.Fatalf("expected Late Arrival moved safely to Inbox with Note intact, got folder=%v note=%q", gotLate.FolderID, gotLate.Note)
	}

	// ListPlans filtered by status works cleanly.
	pendingList, err := svc.ListPlans(ctx, rw, core.ListPlansInput{Status: "pending"})
	if err != nil || pendingList.Total != 0 {
		t.Fatalf("ListPlans pending: got %+v err=%v", pendingList, err)
	}
	appliedList, err := svc.ListPlans(ctx, rw, core.ListPlansInput{Status: "applied"})
	if err != nil || appliedList.Total != 2 {
		t.Fatalf("ListPlans applied: got %+v err=%v", appliedList, err)
	}
}

func TestSingleActivePendingPlanSupersedeAndStaleDetection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, st, _ := setupStructureTest(t)
	rw := readWritePrincipal()

	f1, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "Alpha"})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	ver1, err := st.GetStructureVersion(ctx)
	if err != nil {
		t.Fatalf("GetStructureVersion: %v", err)
	}

	makeYAML := func(baseVer int64, intent, folderName string) string {
		return fmt.Sprintf(`schema_version: 1
base_version: %d
intent: %q
folders:
  - id: %s
    name: %s
tags: []
`, baseVer, intent, f1.ID, folderName)
	}

	// 1. Propose Plan 1 -> single active pending plan.
	plan1, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: makeYAML(ver1, "Draft 1", "Alpha-1")})
	if err != nil {
		t.Fatalf("ProposePlan 1: %v", err)
	}
	pendingList, err := svc.ListPlans(ctx, rw, core.ListPlansInput{Status: "pending"})
	if err != nil || pendingList.Total != 1 || pendingList.Plans[0].ID != plan1.ID {
		t.Fatalf("expected only plan1 pending, got %+v err=%v", pendingList, err)
	}

	// 2. An invalid second proposal MUST NOT discard Plan 1!
	if _, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: makeYAML(ver1+99, "Bad version", "Broken")}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on stale base_version proposal, got %v", err)
	}
	plan1StillPending, err := svc.GetPlan(ctx, rw, plan1.ID)
	if err != nil || plan1StillPending.Status != domain.PlanStatusPending {
		t.Fatalf("failed proposal must leave plan1 pending, got %+v err=%v", plan1StillPending, err)
	}

	// 3. Proposing a valid Plan 2 atomically supersedes Plan 1 (marks it discarded).
	plan2, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: makeYAML(ver1, "Draft 2", "Alpha-2")})
	if err != nil {
		t.Fatalf("ProposePlan 2: %v", err)
	}
	plan1After, err := svc.GetPlan(ctx, rw, plan1.ID)
	if err != nil || plan1After.Status != domain.PlanStatusDiscarded {
		t.Fatalf("expected plan1 superseded to discarded, got %+v err=%v", plan1After, err)
	}
	if _, err := svc.ApplyPlan(ctx, rw, plan1.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("applying superseded plan1: got %v, want ErrConflict", err)
	}
	pendingList, err = svc.ListPlans(ctx, rw, core.ListPlansInput{Status: "pending"})
	if err != nil || pendingList.Total != 1 || pendingList.Plans[0].ID != plan2.ID {
		t.Fatalf("expected at most 1 pending plan (plan2), got %+v err=%v", pendingList, err)
	}

	// 4. Manual structural edit bumps structure_version -> Plan 2 turns stale, ApplyPlan rejects, DiscardPlan cleans up.
	f2, err := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "ManualFolder"})
	if err != nil {
		t.Fatalf("CreateFolder ManualFolder: %v", err)
	}
	plan2Stale, err := svc.GetPlan(ctx, rw, plan2.ID)
	if err != nil || !plan2Stale.IsStale || plan2Stale.CurrentStructureVersion != ver1+1 {
		t.Fatalf("expected plan2 stale at v%d, got %+v err=%v", ver1+1, plan2Stale, err)
	}
	if _, err := svc.ApplyPlan(ctx, rw, plan2.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("applying stale plan2: got %v, want ErrConflict", err)
	}

	// 5. Proposing Plan 3 at the new structure_version supersedes the stale Plan 2 cleanly.
	ver2, _ := st.GetStructureVersion(ctx)
	plan3YAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "Fresh Draft 3"
folders:
  - id: %s
    name: Alpha-3
  - id: %s
    name: ManualFolder
tags: []
`, ver2, f1.ID, f2.ID)
	plan3, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: plan3YAML})
	if err != nil {
		t.Fatalf("ProposePlan 3: %v", err)
	}
	plan2After, err := svc.GetPlan(ctx, rw, plan2.ID)
	if err != nil || plan2After.Status != domain.PlanStatusDiscarded {
		t.Fatalf("expected stale plan2 superseded to discarded, got %+v err=%v", plan2After, err)
	}
	pendingList, err = svc.ListPlans(ctx, rw, core.ListPlansInput{Status: "pending"})
	if err != nil || pendingList.Total != 1 || pendingList.Plans[0].ID != plan3.ID || pendingList.Plans[0].IsStale {
		t.Fatalf("expected only healthy plan3 pending, got %+v err=%v", pendingList, err)
	}
	if discarded, err := svc.DiscardPlan(ctx, rw, plan3.ID); err != nil || discarded.Status != domain.PlanStatusDiscarded {
		t.Fatalf("DiscardPlan plan3: got %+v err=%v", discarded, err)
	}
}

func TestApplyPlanMidFlightItemEdits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "midflight.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Use a FIXED timestamp to prove post-plan detection does NOT misclassify items created in the same millisecond!
	fixedNow := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	fixedClock := func() time.Time { return fixedNow }
	lib := core.NewLibrary(st, core.LibraryOptions{Now: fixedClock})
	svc := core.NewStructure(st, core.StructureOptions{Now: fixedClock})

	rw := readWritePrincipal()
	admin := domain.Principal{Method: domain.AuthMethodSession, Actor: "ogas", UserID: "usr_admin"}

	fKeep, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "Surviving"})
	fDelete, _ := lib.CreateFolder(ctx, rw, core.CreateFolderInput{Name: "ToDelete"})
	tKeep, _ := lib.CreateTag(ctx, rw, core.CreateTagInput{Name: "tech/go", Status: domain.TagStatusFormal})

	itTrash, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/will-trash",
		Title:    "Will Be Trashed",
		FolderID: &fDelete.ID,
	})
	itPurge, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/will-purge",
		Title:    "Will Be Purged",
		FolderID: &fDelete.ID,
	})
	itBaselineListed, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/baseline-listed",
		Title:    "Baseline Listed",
		FolderID: &fDelete.ID,
	})
	itBaselineOmitted, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/baseline-omitted",
		Title:    "Baseline Omitted",
		FolderID: &fKeep.ID,
	})
	// Item created BEFORE plan and already in Trash at proposal time -> later restored mid-flight!
	itRestoredLater, _ := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/restored-midflight",
		Title:    "Restored Mid-Flight",
		FolderID: &fKeep.ID,
	})
	if err := lib.SoftDeleteItem(ctx, rw, itRestoredLater.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem pre-plan: %v", err)
	}

	ver, _ := st.GetStructureVersion(ctx)
	fullYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "Full-mode reorganize with mid-flight resilience"
folders:
  - id: %s
    name: SurvivingRenamed
tags:
  - id: %s
    name: tech/go
    status: formal
item_mode: full
items:
  %s:
    folder: %s
    add_tags: [tech/go]
  %s:
    folder: %s
  %s:
    folder: %s
`, ver, fKeep.ID, tKeep.ID, itTrash.Item.ID, fKeep.ID, itPurge.Item.ID, fKeep.ID, itBaselineListed.Item.ID, fKeep.ID)

	plan, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: fullYAML})
	if err != nil {
		t.Fatalf("ProposePlan: %v", err)
	}

	// Simulate mid-flight user activity at the EXACT SAME timestamp (no structure_version bump):
	// 1. Trash itTrash (referenced in plan.items).
	if err := lib.SoftDeleteItem(ctx, rw, itTrash.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem itTrash: %v", err)
	}
	// 2. Trash & purge itPurge (referenced in plan.items).
	if err := lib.SoftDeleteItem(ctx, admin, itPurge.Item.ID); err != nil {
		t.Fatalf("SoftDeleteItem itPurge: %v", err)
	}
	if _, err := lib.PurgeItem(ctx, admin, itPurge.Item.ID); err != nil {
		t.Fatalf("PurgeItem itPurge: %v", err)
	}
	// 3. Create new post-plan item in surviving folder (MUST be preserved under item_mode: full!).
	itNewSurviving, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/new-surviving",
		Title:    "New In Surviving",
		Note:     "Must stay in SurvivingRenamed",
		FolderID: &fKeep.ID,
		TagIDs:   []string{tKeep.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem itNewSurviving: %v", err)
	}
	// 4. Create new post-plan item in folder slated for deletion (MUST move to Inbox with warning!).
	itNewDeleted, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:      "https://example.com/new-deleted",
		Title:    "New In Deleted",
		Note:     "Must safely go to Inbox",
		FolderID: &fDelete.ID,
	})
	if err != nil {
		t.Fatalf("CreateItem itNewDeleted: %v", err)
	}
	// 5. Restore previously trashed item back into fKeep (same/older created_at, MUST be treated as post-plan and preserved!).
	if _, err := lib.RestoreItem(ctx, rw, itRestoredLater.Item.ID); err != nil {
		t.Fatalf("RestoreItem itRestoredLater: %v", err)
	}

	// Preview via GetPlan BEFORE apply must surface all 5 mid-flight warnings cleanly.
	preview, err := svc.GetPlan(ctx, rw, plan.ID)
	if err != nil {
		t.Fatalf("GetPlan mid-flight preview: %v", err)
	}
	warningByItem := make(map[string]domain.PlanWarning, len(preview.Diff.Warnings))
	for _, w := range preview.Diff.Warnings {
		warningByItem[w.ItemID] = w
	}
	if warningByItem[itTrash.Item.ID].Code != domain.PlanWarningItemTrashedSkipped {
		t.Fatalf("expected item_trashed_skipped for %s, got %+v", itTrash.Item.ID, preview.Diff.Warnings)
	}
	if warningByItem[itPurge.Item.ID].Code != domain.PlanWarningItemMissingSkipped {
		t.Fatalf("expected item_missing_skipped for %s, got %+v", itPurge.Item.ID, preview.Diff.Warnings)
	}
	if warningByItem[itNewSurviving.Item.ID].Code != domain.PlanWarningPostPlanItemPreserved {
		t.Fatalf("expected post_plan_item_preserved for %s, got %+v", itNewSurviving.Item.ID, preview.Diff.Warnings)
	}
	if warningByItem[itRestoredLater.Item.ID].Code != domain.PlanWarningPostPlanItemPreserved {
		t.Fatalf("expected post_plan_item_preserved for restored item %s, got %+v", itRestoredLater.Item.ID, preview.Diff.Warnings)
	}
	if warningByItem[itNewDeleted.Item.ID].Code != domain.PlanWarningItemMovedToInboxDeletedDir {
		t.Fatalf("expected item_moved_to_inbox_deleted_folder for %s, got %+v", itNewDeleted.Item.ID, preview.Diff.Warnings)
	}

	// ApplyPlan MUST succeed cleanly without 422!
	applied, err := svc.ApplyPlan(ctx, rw, plan.ID)
	if err != nil {
		t.Fatalf("ApplyPlan with mid-flight edits failed: %v", err)
	}
	if len(applied.Warnings) != 5 {
		t.Fatalf("expected 5 apply warnings, got %d: %+v", len(applied.Warnings), applied.Warnings)
	}

	// Verify final DB state for every single item:
	gotListed, err := lib.GetItem(ctx, rw, itBaselineListed.Item.ID)
	if err != nil || gotListed.FolderID == nil || *gotListed.FolderID != fKeep.ID || gotListed.FolderName != "SurvivingRenamed" {
		t.Fatalf("baseline listed item should be in SurvivingRenamed, got %+v err=%v", gotListed, err)
	}
	gotOmitted, err := lib.GetItem(ctx, rw, itBaselineOmitted.Item.ID)
	if err != nil || gotOmitted.FolderID != nil {
		t.Fatalf("baseline omitted item under item_mode=full should move to Inbox, got folder=%v err=%v", gotOmitted.FolderID, err)
	}
	gotNewSurviving, err := lib.GetItem(ctx, rw, itNewSurviving.Item.ID)
	if err != nil || gotNewSurviving.FolderID == nil || *gotNewSurviving.FolderID != fKeep.ID || gotNewSurviving.Note != "Must stay in SurvivingRenamed" {
		t.Fatalf("post-plan item in surviving folder MUST be preserved under item_mode=full, got %+v err=%v", gotNewSurviving, err)
	}
	gotRestored, err := lib.GetItem(ctx, rw, itRestoredLater.Item.ID)
	if err != nil || gotRestored.FolderID == nil || *gotRestored.FolderID != fKeep.ID {
		t.Fatalf("post-plan restored item in surviving folder MUST be preserved under item_mode=full, got %+v err=%v", gotRestored, err)
	}
	gotNewDeleted, err := lib.GetItem(ctx, rw, itNewDeleted.Item.ID)
	if err != nil || gotNewDeleted.FolderID != nil || gotNewDeleted.Note != "Must safely go to Inbox" {
		t.Fatalf("post-plan item in deleted folder MUST safely move to Inbox, got %+v err=%v", gotNewDeleted, err)
	}
	gotTrashed, err := lib.GetItem(ctx, rw, itTrash.Item.ID)
	if err != nil || gotTrashed.DeletedAt == nil {
		t.Fatalf("trashed item should remain in Trash, got %+v err=%v", gotTrashed, err)
	}

	// Reloading the applied plan via GetPlan preserves the recorded apply warnings.
	reloadedPlan, err := svc.GetPlan(ctx, rw, plan.ID)
	if err != nil || reloadedPlan.Status != domain.PlanStatusApplied || len(reloadedPlan.Diff.Warnings) != 5 {
		t.Fatalf("expected applied plan to retain 5 warnings, got %+v err=%v", reloadedPlan.Diff.Warnings, err)
	}
}

func parseNDJSONEntries(t *testing.T, raw []byte) []domain.DigestEntry {
	t.Helper()
	var out []domain.DigestEntry
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e domain.DigestEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("unmarshal NDJSON line %q: %v", line, err)
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan NDJSON: %v", err)
	}
	return out
}

func seedSmartList(t *testing.T, dbPath, id, queryAST string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for smartlist seed: %v", err)
	}
	defer func() { _ = db.Close() }()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(
		`INSERT INTO smartlists (id, name, query_ast_json, view_mode, sort_by, sort_dir, sort_order, created_at, updated_at)
		 VALUES (?, 'Test List', ?, 'list', 'created_at', 'desc', 0, ?, ?)`,
		id, queryAST, now, now,
	); err != nil {
		t.Fatalf("insert smartlist: %v", err)
	}
}

func readSmartListAST(t *testing.T, dbPath, id string) string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for smartlist read: %v", err)
	}
	defer func() { _ = db.Close() }()
	var ast string
	if err := db.QueryRow(`SELECT query_ast_json FROM smartlists WHERE id = ?`, id).Scan(&ast); err != nil {
		t.Fatalf("read smartlist %s: %v", id, err)
	}
	return ast
}

func hasTagID(tags []domain.Tag, id string) bool {
	for _, t := range tags {
		if t.ID == id {
			return true
		}
	}
	return false
}

func TestStructureSameTagSwapAndLegacySnapshotRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, lib, st, dbPath := setupStructureTest(t)
	rw := readWritePrincipal()

	tag, err := lib.CreateTag(ctx, rw, core.CreateTagInput{
		Name:    "tech/soft-router",
		Aliases: []string{"软路由", "openwrt"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	item, err := lib.CreateItem(ctx, rw, core.CreateItemInput{
		URL:    "https://example.com/swap-test",
		Title:  "Swap Test",
		Note:   "Sacred note",
		TagIDs: []string{tag.ID},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	// 1. Same-tag atomic name <-> alias swap via structure.yaml.
	ver, _ := st.GetStructureVersion(ctx)
	swapYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "Swap tag primary name and alias atomically"
folders: []
tags:
  - id: %s
    name: 软路由
    aliases: [tech/soft-router, openwrt]
    status: formal
`, ver, tag.ID)

	plan, err := svc.ProposePlan(ctx, rw, core.ProposePlanInput{YAML: swapYAML})
	if err != nil {
		t.Fatalf("ProposePlan swap: %v", err)
	}
	if plan.Diff.Summary.TagsUpdated != 1 {
		t.Fatalf("expected 1 tag update in diff, got %+v", plan.Diff.Summary)
	}
	if _, err := svc.ApplyPlan(ctx, rw, plan.ID); err != nil {
		t.Fatalf("ApplyPlan swap: %v", err)
	}

	swapped, err := st.GetTagByID(ctx, tag.ID)
	if err != nil {
		t.Fatalf("GetTagByID after swap: %v", err)
	}
	if swapped.Name != "软路由" || len(swapped.Aliases) != 2 || swapped.Aliases[0] != "tech/soft-router" {
		t.Fatalf("unexpected swapped tag: %+v", swapped)
	}
	if found, err := lib.ListItems(ctx, rw, domain.ItemFilter{Query: "soft-router"}); err != nil || len(found.Items) != 1 || found.Items[0].ID != item.Item.ID {
		t.Fatalf("search by swapped alias failed: len=%d err=%v", len(found.Items), err)
	}

	// 2. Restore a pre-v0.4 StructureSnapshot whose gzipped JSON payload contains name_en/name_zh.
	legacySnapJSON := fmt.Sprintf(`{
		"schema_version": 1,
		"folders": [],
		"tags": [
			{
				"id": %q,
				"name_en": "tech/soft-router",
				"name_zh": "软路由",
				"aliases": ["openwrt"],
				"status": "formal"
			},
			{
				"id": "tag_01LEGACY_DUP",
				"name_en": "router-dup",
				"name_zh": "软路由",
				"aliases": [],
				"status": "draft"
			}
		],
		"item_assignments": [
			{"item_id": %q, "tag_ids": [%q]}
		],
		"smartlist_asts": []
	}`, tag.ID, item.Item.ID, tag.ID)

	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	if _, err := gzw.Write([]byte(legacySnapJSON)); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite for legacy snapshot seed: %v", err)
	}
	defer func() { _ = db.Close() }()
	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(
		`INSERT INTO structure_snapshots (id, label, trigger, structure_ver, payload_gzip, guide_markdown, stats_json, created_at)
		 VALUES ('snp_01LEGACYV03', 'Pre-v0.4 Snapshot', 'manual', 1, ?, '', '{}', ?)`,
		gzBuf.Bytes(), nowStr,
	); err != nil {
		t.Fatalf("insert legacy snapshot: %v", err)
	}

	diffRes, err := svc.DiffSnapshot(ctx, rw, "snp_01LEGACYV03")
	if err != nil {
		t.Fatalf("DiffSnapshot legacy: %v", err)
	}
	if diffRes.Snapshot.ID != "snp_01LEGACYV03" {
		t.Fatalf("unexpected diff snapshot ID: %+v", diffRes.Snapshot)
	}

	if _, err := svc.RestoreSnapshot(ctx, rw, "snp_01LEGACYV03", core.RestoreSnapshotInput{}); err != nil {
		t.Fatalf("RestoreSnapshot legacy: %v", err)
	}

	restoredTag, err := st.GetTagByID(ctx, tag.ID)
	if err != nil {
		t.Fatalf("GetTagByID restored legacy tag: %v", err)
	}
	if restoredTag.Name != "tech/soft-router" || len(restoredTag.Aliases) != 2 || restoredTag.Aliases[0] != "openwrt" || restoredTag.Aliases[1] != "软路由" {
		t.Fatalf("expected legacy snapshot name_zh folded into aliases, got %+v", restoredTag)
	}
	dupTag, err := st.GetTagByID(ctx, "tag_01LEGACY_DUP")
	if err != nil {
		t.Fatalf("GetTagByID restored legacy dup tag: %v", err)
	}
	if dupTag.Name != "router-dup" || len(dupTag.Aliases) != 0 {
		t.Fatalf("expected colliding legacy snapshot name_zh skipped safely, got %+v", dupTag)
	}
	restoredItem, err := lib.GetItem(ctx, rw, item.Item.ID)
	if err != nil || restoredItem.Note != "Sacred note" {
		t.Fatalf("restored item note damaged: %+v err=%v", restoredItem, err)
	}
}
