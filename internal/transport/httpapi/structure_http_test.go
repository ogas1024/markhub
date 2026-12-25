package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
)

func setupStructureHTTPServer(t *testing.T) (http.Handler, []*http.Cookie, map[string]string, map[string]string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "s4a_http.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, _ := crypto.GenerateKeyHex()
	key, _ := crypto.ParseKey(keyHex)
	box, _ := crypto.NewSecretBox(key)

	auth := core.NewAuth(st, box, core.AuthOptions{
		MaxLoginFailures:  10,
		RateLimitWindow:   10 * time.Minute,
		RateLimitBaseLock: time.Minute,
		RateLimitMaxLock:  5 * time.Minute,
	})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "super-secret-password"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}

	lib := core.NewLibrary(st, core.LibraryOptions{})
	structSvc := core.NewStructure(st, core.StructureOptions{})
	srv := httpapi.NewServer(auth, lib, httpapi.Config{
		SecureCookie: true,
		Structure:    structSvc,
	})
	h := srv.Handler()

	// Web Session login
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login: code=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()

	// Mint read_only and read_write API tokens
	mint := func(name, scope string) map[string]string {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]string{
			"name":  name,
			"scope": scope,
		}, nil, cookies)
		if rec.Code != http.StatusCreated {
			t.Fatalf("mint %s token: code=%d body=%s", scope, rec.Code, rec.Body.String())
		}
		var out struct {
			RawToken string `json:"raw_token"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal token: %v", err)
		}
		return map[string]string{"Authorization": "Bearer " + out.RawToken}
	}

	return h, cookies, mint("ro-agent", "read_only"), mint("rw-agent", "read_write")
}

func TestA06AgentStructurePlanAndAuthGuardrails(t *testing.T) {
	t.Parallel()
	h, cookies, roHdr, rwHdr := setupStructureHTTPServer(t)

	// 1. Unauthenticated requests to all S4a endpoints return 401.
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/guide"},
		{http.MethodPut, "/api/v1/guide"},
		{http.MethodGet, "/api/v1/export/digest"},
		{http.MethodGet, "/api/v1/export/structure"},
		{http.MethodGet, "/api/v1/plans"},
		{http.MethodPost, "/api/v1/plans"},
		{http.MethodGet, "/api/v1/snapshots"},
		{http.MethodPost, "/api/v1/snapshots"},
		{http.MethodPost, "/api/v1/items/batch"},
	} {
		rec := doJSON(t, h, ep.method, ep.path, nil, nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s unauthenticated: got %d, want 401", ep.method, ep.path, rec.Code)
		}
	}

	// Seed a Folder, a Draft Tag, and an Item with personal Note.
	fRec := doJSON(t, h, http.MethodPost, "/api/v1/folders", map[string]any{"name": "待整理"}, nil, cookies)
	if fRec.Code != http.StatusCreated {
		t.Fatalf("create folder: %d %s", fRec.Code, fRec.Body.String())
	}
	var folder struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(fRec.Body.Bytes(), &folder)

	itemRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":       "https://github.com/openwrt/openwrt",
		"title":     "OpenWrt",
		"note":      "Personal router checklist",
		"folder_id": folder.ID,
		"tag_names": []string{"raw-router"},
	}, nil, cookies)
	if itemRec.Code != http.StatusCreated {
		t.Fatalf("create item: %d %s", itemRec.Code, itemRec.Body.String())
	}
	var createdItem struct {
		Item struct {
			ID   string `json:"id"`
			Tags []struct {
				ID string `json:"id"`
			} `json:"tags"`
		} `json:"item"`
	}
	_ = json.Unmarshal(itemRec.Body.Bytes(), &createdItem)
	draftTagID := createdItem.Item.Tags[0].ID

	// 2. read_only Token can read Guide, NDJSON Digest, structure.yaml, Plans, Snapshots...
	if r := doJSON(t, h, http.MethodGet, "/api/v1/guide", nil, roHdr, nil); r.Code != http.StatusOK {
		t.Fatalf("RO GET /guide: %d %s", r.Code, r.Body.String())
	}
	digRec := doJSON(t, h, http.MethodGet, "/api/v1/export/digest?platform=github", nil, roHdr, nil)
	if digRec.Code != http.StatusOK || !strings.Contains(digRec.Header().Get("Content-Type"), "application/x-ndjson") || digRec.Header().Get("X-Item-Count") != "1" {
		t.Fatalf("RO GET /export/digest: code=%d ct=%q count=%q body=%s", digRec.Code, digRec.Header().Get("Content-Type"), digRec.Header().Get("X-Item-Count"), digRec.Body.String())
	}
	expRec := doJSON(t, h, http.MethodGet, "/api/v1/export/structure", nil, roHdr, nil)
	if expRec.Code != http.StatusOK || !strings.Contains(expRec.Header().Get("Content-Type"), "application/yaml") || expRec.Header().Get("X-Structure-Version") == "" {
		t.Fatalf("RO GET /export/structure: code=%d ct=%q ver=%q", expRec.Code, expRec.Header().Get("Content-Type"), expRec.Header().Get("X-Structure-Version"))
	}
	structVer := expRec.Header().Get("X-Structure-Version")

	// ...but read_only Token is REJECTED (403) on ALL write endpoints!
	for _, ep := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, "/api/v1/guide", map[string]any{"markdown": "# nope"}},
		{http.MethodPost, "/api/v1/plans", map[string]any{"yaml": expRec.Body.String()}},
		{http.MethodPost, "/api/v1/snapshots", map[string]any{"label": "nope"}},
		{http.MethodPost, "/api/v1/items/batch", map[string]any{"item_ids": []string{createdItem.Item.ID}, "folder_id": nil}},
	} {
		r := doJSON(t, h, ep.method, ep.path, ep.body, roHdr, nil)
		if r.Code != http.StatusForbidden {
			t.Fatalf("RO %s %s: got %d, want 403 body=%s", ep.method, ep.path, r.Code, r.Body.String())
		}
	}

	// 3. read_write Token CANNOT overwrite Note or delete Items via YAML Plan OR batch endpoint OR purge!
	evilYAML := fmt.Sprintf(`schema_version: 1
base_version: %s
folders:
  - id: %s
    name: 待整理
tags:
  - id: %s
    name: raw-router
    status: draft
items:
  %s:
    folder: %s
    note: "attempt overwrite"
`, structVer, folder.ID, draftTagID, createdItem.Item.ID, folder.ID)
	evilPlanRec := doJSON(t, h, http.MethodPost, "/api/v1/plans", map[string]any{"yaml": evilYAML}, rwHdr, nil)
	if evilPlanRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("YAML with note field: got %d, want 422 body=%s", evilPlanRec.Code, evilPlanRec.Body.String())
	}

	evilBatchRec := doJSON(t, h, http.MethodPost, "/api/v1/items/batch", map[string]any{
		"item_ids":  []string{createdItem.Item.ID},
		"folder_id": nil,
		"note":      "attempt overwrite",
	}, rwHdr, nil)
	if evilBatchRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("batch with note field: got %d, want 422 body=%s", evilBatchRec.Code, evilBatchRec.Body.String())
	}

	evilBatchDel := doJSON(t, h, http.MethodPost, "/api/v1/items/batch", map[string]any{
		"item_ids": []string{createdItem.Item.ID},
		"delete":   true,
	}, rwHdr, nil)
	if evilBatchDel.Code != http.StatusUnprocessableEntity {
		t.Fatalf("batch with delete field: got %d, want 422 body=%s", evilBatchDel.Code, evilBatchDel.Body.String())
	}

	// read_write Token is still forbidden from hard-deleting (purge).
	purgeRec := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+createdItem.Item.ID+"/purge", nil, rwHdr, nil)
	if purgeRec.Code != http.StatusForbidden {
		t.Fatalf("RW purge: got %d, want 403", purgeRec.Code)
	}

	// 4. read_write Token submits a valid dry-run PendingPlan and inspects /plans/{id} preview data.
	validYAML := fmt.Sprintf(`schema_version: 1
base_version: %s
intent: "整理网络目录并升格软路由标签"
folders:
  - id: %s
    name: 技术
    children:
      - id: new:home-net
        name: 家庭网络
tags:
  - id: %s
    name: tech/soft-router
    aliases: [软路由, openwrt, raw-router]
    status: formal
item_mode: partial
items:
  %s:
    folder: new:home-net
`, structVer, folder.ID, draftTagID, createdItem.Item.ID)

	planRec := doJSON(t, h, http.MethodPost, "/api/v1/plans", map[string]any{"yaml": validYAML}, rwHdr, nil)
	if planRec.Code != http.StatusCreated {
		t.Fatalf("RW POST /plans: got %d body=%s", planRec.Code, planRec.Body.String())
	}
	var planResp struct {
		ID          string `json:"id"`
		PreviewPath string `json:"preview_path"`
		Status      string `json:"status"`
		Diff        struct {
			Summary struct {
				FoldersCreated int `json:"folders_created"`
				TagsPromoted   int `json:"tags_promoted"`
				ItemsMoved     int `json:"items_moved"`
			} `json:"summary"`
			BeforeTree []any `json:"before_tree"`
			AfterTree  []any `json:"after_tree"`
			ItemMoves  []struct {
				FromFolderPath string `json:"from_folder_path"`
				ToFolderPath   string `json:"to_folder_path"`
				Count          int    `json:"count"`
				Samples        []struct {
					ItemID string `json:"item_id"`
					Title  string `json:"title"`
				} `json:"samples"`
			} `json:"item_moves"`
		} `json:"diff"`
	}
	if err := json.Unmarshal(planRec.Body.Bytes(), &planResp); err != nil {
		t.Fatalf("unmarshal planResp: %v", err)
	}
	if planResp.PreviewPath != "/plans/"+planResp.ID || planResp.Status != "pending" {
		t.Fatalf("unexpected planResp header: %+v", planResp)
	}
	if planResp.Diff.Summary.FoldersCreated != 1 || planResp.Diff.Summary.TagsPromoted != 1 || planResp.Diff.Summary.ItemsMoved != 1 {
		t.Fatalf("unexpected planResp summary: %+v", planResp.Diff.Summary)
	}
	if len(planResp.Diff.ItemMoves) != 1 || planResp.Diff.ItemMoves[0].ToFolderPath != "技术/家庭网络" || len(planResp.Diff.ItemMoves[0].Samples) != 1 || planResp.Diff.ItemMoves[0].Samples[0].Title != "OpenWrt" {
		t.Fatalf("unexpected item moves preview: %+v", planResp.Diff.ItemMoves)
	}

	// RO token can inspect /plans and /plans/{id}, but cannot apply or discard!
	if r := doJSON(t, h, http.MethodGet, "/api/v1/plans/"+planResp.ID, nil, roHdr, nil); r.Code != http.StatusOK {
		t.Fatalf("RO GET /plans/{id}: %d %s", r.Code, r.Body.String())
	}
	if r := doJSON(t, h, http.MethodPost, "/api/v1/plans/"+planResp.ID+"/apply", nil, roHdr, nil); r.Code != http.StatusForbidden {
		t.Fatalf("RO apply plan: got %d, want 403", r.Code)
	}
	if r := doJSON(t, h, http.MethodPost, "/api/v1/plans/"+planResp.ID+"/discard", nil, roHdr, nil); r.Code != http.StatusForbidden {
		t.Fatalf("RO discard plan: got %d, want 403", r.Code)
	}

	// Lightweight batch endpoint dry_run works with RW token.
	batchDry := doJSON(t, h, http.MethodPost, "/api/v1/items/batch", map[string]any{
		"item_ids":  []string{createdItem.Item.ID},
		"folder_id": nil,
		"dry_run":   true,
	}, rwHdr, nil)
	if batchDry.Code != http.StatusOK || !strings.Contains(batchDry.Body.String(), `"dry_run":true`) || !strings.Contains(batchDry.Body.String(), `"to_folder_path":"Inbox"`) {
		t.Fatalf("batch dry_run: code=%d body=%s", batchDry.Code, batchDry.Body.String())
	}
}

func TestA07ApplyPlanAndSnapshotRollbackHTTP(t *testing.T) {
	t.Parallel()
	h, cookies, _, rwHdr := setupStructureHTTPServer(t)

	// Set Guide + seed folder & item with initial note.
	if r := doJSON(t, h, http.MethodPut, "/api/v1/guide", map[string]any{"markdown": "# Rules v1"}, rwHdr, nil); r.Code != http.StatusOK {
		t.Fatalf("PUT /guide: %d %s", r.Code, r.Body.String())
	}
	fRec := doJSON(t, h, http.MethodPost, "/api/v1/folders", map[string]any{"name": "原始目录"}, nil, cookies)
	var folder struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(fRec.Body.Bytes(), &folder)

	itemRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":       "https://www.bilibili.com/video/BV1Q5411W7bH",
		"title":     "测试视频",
		"note":      "Note before refactor",
		"folder_id": folder.ID,
		"tag_names": []string{"old-tag"},
	}, nil, cookies)
	var itemOut struct {
		Item struct {
			ID   string `json:"id"`
			Tags []struct {
				ID string `json:"id"`
			} `json:"tags"`
		} `json:"item"`
	}
	_ = json.Unmarshal(itemRec.Body.Bytes(), &itemOut)

	expRec := doJSON(t, h, http.MethodGet, "/api/v1/export/structure", nil, rwHdr, nil)
	ver := expRec.Header().Get("X-Structure-Version")

	// Submit and apply restructuring plan.
	planYAML := fmt.Sprintf(`schema_version: 1
base_version: %s
intent: "Move video to 新目录 and promote tag"
folders:
  - id: %s
    name: 原始目录
  - id: new:dest
    name: 新目录
tags:
  - id: %s
    name: media/video
    aliases: [视频]
    status: formal
items:
  %s:
    folder: new:dest
`, ver, folder.ID, itemOut.Item.Tags[0].ID, itemOut.Item.ID)

	createPlan := doJSON(t, h, http.MethodPost, "/api/v1/plans", map[string]any{"yaml": planYAML}, rwHdr, nil)
	if createPlan.Code != http.StatusCreated {
		t.Fatalf("createPlan: %d %s", createPlan.Code, createPlan.Body.String())
	}
	var p struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(createPlan.Body.Bytes(), &p)

	applyRec := doJSON(t, h, http.MethodPost, "/api/v1/plans/"+p.ID+"/apply", nil, rwHdr, nil)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("applyPlan: %d %s", applyRec.Code, applyRec.Body.String())
	}
	var applyOut struct {
		Snapshot struct {
			ID      string `json:"id"`
			Trigger string `json:"trigger"`
		} `json:"snapshot"`
	}
	_ = json.Unmarshal(applyRec.Body.Bytes(), &applyOut)
	if applyOut.Snapshot.ID == "" || applyOut.Snapshot.Trigger != "plan_apply" {
		t.Fatalf("expected automatic plan_apply snapshot, got %+v", applyOut.Snapshot)
	}

	// Modify Item Note AFTER refactor!
	updatedNote := "Brand new personal note written AFTER refactor!"
	patchRec := doJSON(t, h, http.MethodPatch, "/api/v1/items/"+itemOut.Item.ID, map[string]any{
		"note": updatedNote,
	}, nil, cookies)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch note: %d %s", patchRec.Code, patchRec.Body.String())
	}

	// Inspect snapshot list & diff.
	listSnaps := doJSON(t, h, http.MethodGet, "/api/v1/snapshots", nil, rwHdr, nil)
	if listSnaps.Code != http.StatusOK || !strings.Contains(listSnaps.Body.String(), applyOut.Snapshot.ID) {
		t.Fatalf("GET /snapshots: %d %s", listSnaps.Code, listSnaps.Body.String())
	}
	diffRec := doJSON(t, h, http.MethodGet, "/api/v1/snapshots/"+applyOut.Snapshot.ID+"/diff", nil, rwHdr, nil)
	if diffRec.Code != http.StatusOK || !strings.Contains(diffRec.Body.String(), `"items_moved":1`) {
		t.Fatalf("GET /snapshots/{id}/diff: %d %s", diffRec.Code, diffRec.Body.String())
	}

	// One-click rollback!
	restoreRec := doJSON(t, h, http.MethodPost, "/api/v1/snapshots/"+applyOut.Snapshot.ID+"/restore", map[string]any{}, rwHdr, nil)
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("POST /snapshots/{id}/restore: %d %s", restoreRec.Code, restoreRec.Body.String())
	}
	var restoreOut struct {
		PreRollbackSnapshot struct {
			ID      string `json:"id"`
			Trigger string `json:"trigger"`
		} `json:"pre_rollback_snapshot"`
	}
	_ = json.Unmarshal(restoreRec.Body.Bytes(), &restoreOut)
	if restoreOut.PreRollbackSnapshot.Trigger != "pre_rollback" {
		t.Fatalf("expected pre_rollback snapshot, got %+v", restoreOut.PreRollbackSnapshot)
	}

	// Verify Item rolled back to 原始目录 + old-tag AND kept updatedNote!
	getItem := doJSON(t, h, http.MethodGet, "/api/v1/items/"+itemOut.Item.ID, nil, rwHdr, nil)
	if getItem.Code != http.StatusOK {
		t.Fatalf("GET /items/{id}: %d %s", getItem.Code, getItem.Body.String())
	}
	var got struct {
		FolderID   *string `json:"folder_id"`
		FolderName string  `json:"folder_name"`
		Note       string  `json:"note"`
		Tags       []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"tags"`
	}
	_ = json.Unmarshal(getItem.Body.Bytes(), &got)
	if got.FolderID == nil || *got.FolderID != folder.ID || got.FolderName != "原始目录" {
		t.Fatalf("expected rolled back folder 原始目录, got %+v", got)
	}
	if len(got.Tags) != 1 || got.Tags[0].Name != "old-tag" || got.Tags[0].Status != "draft" {
		t.Fatalf("expected rolled back draft tag old-tag, got %+v", got.Tags)
	}
	if got.Note != updatedNote {
		t.Fatalf("A07 FAILURE: updated Note was overwritten on rollback! got=%q want=%q", got.Note, updatedNote)
	}
}

func TestSingleActivePlanSupersedeAndMidFlightWarningsHTTP(t *testing.T) {
	t.Parallel()
	h, cookies, _, rwHdr := setupStructureHTTPServer(t)

	// Seed two folders and one item.
	fKeepRec := doJSON(t, h, http.MethodPost, "/api/v1/folders", map[string]any{"name": "保留目录"}, nil, cookies)
	var fKeep struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(fKeepRec.Body.Bytes(), &fKeep)

	fDelRec := doJSON(t, h, http.MethodPost, "/api/v1/folders", map[string]any{"name": "待删目录"}, nil, cookies)
	var fDel struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(fDelRec.Body.Bytes(), &fDel)

	itemRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":       "https://example.com/trashed-midflight",
		"title":     "将被丢进回收站",
		"folder_id": fDel.ID,
	}, nil, cookies)
	var itemOut struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	_ = json.Unmarshal(itemRec.Body.Bytes(), &itemOut)

	expRec := doJSON(t, h, http.MethodGet, "/api/v1/export/structure", nil, rwHdr, nil)
	ver := expRec.Header().Get("X-Structure-Version")

	planYAML1 := fmt.Sprintf(`schema_version: 1
base_version: %s
intent: "First draft"
folders:
  - id: %s
    name: 保留目录
  - id: %s
    name: 待删目录
tags: []
`, ver, fKeep.ID, fDel.ID)

	planYAML2 := fmt.Sprintf(`schema_version: 1
base_version: %s
intent: "Second draft superseding first"
folders:
  - id: %s
    name: 保留目录
tags: []
items:
  %s:
    folder: %s
`, ver, fKeep.ID, itemOut.Item.ID, fKeep.ID)

	p1Rec := doJSON(t, h, http.MethodPost, "/api/v1/plans", map[string]any{"yaml": planYAML1}, rwHdr, nil)
	if p1Rec.Code != http.StatusCreated {
		t.Fatalf("POST /plans 1: %d %s", p1Rec.Code, p1Rec.Body.String())
	}
	var p1 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(p1Rec.Body.Bytes(), &p1)

	// Second proposal atomically supersedes the first pending plan.
	p2Rec := doJSON(t, h, http.MethodPost, "/api/v1/plans", map[string]any{"yaml": planYAML2}, rwHdr, nil)
	if p2Rec.Code != http.StatusCreated {
		t.Fatalf("POST /plans 2: %d %s", p2Rec.Code, p2Rec.Body.String())
	}
	var p2 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(p2Rec.Body.Bytes(), &p2)

	p1Get := doJSON(t, h, http.MethodGet, "/api/v1/plans/"+p1.ID, nil, rwHdr, nil)
	if p1Get.Code != http.StatusOK || !strings.Contains(p1Get.Body.String(), `"status":"discarded"`) {
		t.Fatalf("expected p1 discarded after supersede: %d %s", p1Get.Code, p1Get.Body.String())
	}
	pendingList := doJSON(t, h, http.MethodGet, "/api/v1/plans?status=pending", nil, rwHdr, nil)
	if pendingList.Code != http.StatusOK || !strings.Contains(pendingList.Body.String(), p2.ID) || strings.Contains(pendingList.Body.String(), p1.ID) {
		t.Fatalf("expected only p2 pending: %d %s", pendingList.Code, pendingList.Body.String())
	}

	// Mid-flight: trash itemOut AND save a late item into fDel.
	if delRec := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+itemOut.Item.ID, nil, nil, cookies); delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /items/{id}: %d %s", delRec.Code, delRec.Body.String())
	}
	lateRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":       "https://example.com/late-in-deleted",
		"title":     "迟到条目",
		"folder_id": fDel.ID,
	}, nil, cookies)
	if lateRec.Code != http.StatusCreated {
		t.Fatalf("POST /items late: %d %s", lateRec.Code, lateRec.Body.String())
	}

	// GET /plans/{p2.ID} surfaces both mid-flight warnings before apply.
	p2Get := doJSON(t, h, http.MethodGet, "/api/v1/plans/"+p2.ID, nil, rwHdr, nil)
	if p2Get.Code != http.StatusOK ||
		!strings.Contains(p2Get.Body.String(), `"item_trashed_skipped"`) ||
		!strings.Contains(p2Get.Body.String(), `"item_moved_to_inbox_deleted_folder"`) {
		t.Fatalf("expected mid-flight warnings in GET /plans/{id}: %d %s", p2Get.Code, p2Get.Body.String())
	}

	// POST /plans/{p2.ID}/apply succeeds with 200 OK and returns both warnings!
	applyRec := doJSON(t, h, http.MethodPost, "/api/v1/plans/"+p2.ID+"/apply", nil, rwHdr, nil)
	if applyRec.Code != http.StatusOK ||
		!strings.Contains(applyRec.Body.String(), `"item_trashed_skipped"`) ||
		!strings.Contains(applyRec.Body.String(), `"item_moved_to_inbox_deleted_folder"`) {
		t.Fatalf("expected 200 OK with warnings on apply: %d %s", applyRec.Code, applyRec.Body.String())
	}
}
