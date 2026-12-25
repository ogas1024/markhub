package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
)

type mapRedirectResolver map[string]string

func (m mapRedirectResolver) Resolve(_ context.Context, rawURL string) (string, error) {
	if target, ok := m[rawURL]; ok {
		return target, nil
	}
	return rawURL, nil
}

func setupLibraryTestServer(t *testing.T, redirects map[string]string) (http.Handler, []*http.Cookie, map[string]string, map[string]string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "http_lib.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, _ := crypto.GenerateKeyHex()
	key, _ := crypto.ParseKey(keyHex)
	box, _ := crypto.NewSecretBox(key)

	auth := core.NewAuth(st, box, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "super-secret-password"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}
	lib := core.NewLibrary(st, core.LibraryOptions{
		RedirectResolver: mapRedirectResolver(redirects),
	})
	srv := httpapi.NewServer(auth, lib, httpapi.Config{SecureCookie: true})
	h := srv.Handler()

	// Web Session login.
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()

	// Mint read_only and read_write API tokens.
	mintToken := func(name, scope string) map[string]string {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]string{
			"name":  name,
			"scope": scope,
		}, nil, cookies)
		if rec.Code != http.StatusCreated {
			t.Fatalf("mint %s token failed: %d %s", scope, rec.Code, rec.Body.String())
		}
		var body struct {
			RawToken string `json:"raw_token"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal token: %v", err)
		}
		return map[string]string{"Authorization": "Bearer " + body.RawToken}
	}

	roHeader := mintToken("ro-agent", "read_only")
	rwHeader := mintToken("rw-agent", "read_write")
	return h, cookies, roHeader, rwHeader
}

func TestS2aHTTPAuthMatrixAndA04A05EndToEnd(t *testing.T) {
	t.Parallel()

	h, cookies, roHeader, rwHeader := setupLibraryTestServer(t, map[string]string{
		"https://b23.tv/demo123": "https://www.bilibili.com/video/BV17x411w7KC?spm_id_from=333",
	})

	// 1. Anonymous access to library endpoints must return 401.
	for _, p := range []string{"/api/v1/folders", "/api/v1/tags", "/api/v1/items", "/api/v1/tombstones", "/api/v1/items/canonical-keys"} {
		rec := doJSON(t, h, http.MethodGet, p, nil, nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s unauthenticated: got %d, want 401", p, rec.Code)
		}
	}

	// 2. Read-only token can read, but gets 403 on all mutating endpoints.
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/folders", nil, roHeader, nil); rec.Code != http.StatusOK {
		t.Fatalf("RO GET /folders: got %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/folders", map[string]any{"name": "Denied"}, roHeader, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("RO POST /folders: got %d, want 403", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/tags", map[string]any{"name": "denied"}, roHeader, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("RO POST /tags: got %d, want 403", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{"url": "https://example.com"}, roHeader, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("RO POST /items: got %d, want 403", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/ingest", map[string]any{"url": "https://example.com"}, roHeader, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("RO POST /ingest: got %d, want 403", rec.Code)
	}

	// 3. Create nested folders via RW token & verify tri-state PATCH folder_id = null later.
	fldRec := doJSON(t, h, http.MethodPost, "/api/v1/folders", map[string]any{"name": "技术", "icon": "cpu"}, rwHeader, nil)
	if fldRec.Code != http.StatusCreated {
		t.Fatalf("POST /folders: got %d body=%s", fldRec.Code, fldRec.Body.String())
	}
	var techFolder struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(fldRec.Body.Bytes(), &techFolder); err != nil {
		t.Fatalf("unmarshal folder: %v", err)
	}

	// 4. A05 over HTTP: create formal bilingual tag, search ZH & alias, zero-friction draft tag on item save.
	tagRec := doJSON(t, h, http.MethodPost, "/api/v1/tags", map[string]any{
		"name":    "tech/soft-router",
		"aliases": []string{"软路由", "openwrt", "旁路由"},
		"status":  "formal",
	}, rwHeader, nil)
	if tagRec.Code != http.StatusCreated {
		t.Fatalf("POST /tags: got %d body=%s", tagRec.Code, tagRec.Body.String())
	}
	var formalTag struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(tagRec.Body.Bytes(), &formalTag); err != nil {
		t.Fatalf("unmarshal tag: %v", err)
	}

	zhRec := doJSON(t, h, http.MethodGet, "/api/v1/tags?q=%E8%BD%AF%E8%B7%AF%E7%94%B1", nil, roHeader, nil)
	if zhRec.Code != http.StatusOK || !strings.Contains(zhRec.Body.String(), "tech/soft-router") {
		t.Fatalf("GET /tags?q=软路由: code=%d body=%s", zhRec.Code, zhRec.Body.String())
	}
	aliasRec := doJSON(t, h, http.MethodGet, "/api/v1/tags?q=openwrt", nil, roHeader, nil)
	if aliasRec.Code != http.StatusOK || !strings.Contains(aliasRec.Body.String(), "tech/soft-router") {
		t.Fatalf("GET /tags?q=openwrt: code=%d body=%s", aliasRec.Code, aliasRec.Body.String())
	}

	// 5. A04 over HTTP: save b23.tv link with folder + existing bilingual tag + unknown draft tag -> 201 Created.
	itemRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":       "https://b23.tv/demo123",
		"title":     "软路由教程",
		"note":      "原始笔记",
		"folder_id": techFolder.ID,
		"tag_names": []string{"软路由", "家庭网关草稿"},
	}, rwHeader, nil)
	if itemRec.Code != http.StatusCreated {
		t.Fatalf("POST /items b23: got %d body=%s", itemRec.Code, itemRec.Body.String())
	}
	var createdItem struct {
		Duplicate bool `json:"duplicate"`
		Item      struct {
			ID           string `json:"id"`
			Platform     string `json:"platform"`
			Kind         string `json:"kind"`
			CanonicalKey string `json:"canonical_key"`
			FolderName   string `json:"folder_name"`
			Tags         []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"tags"`
		} `json:"item"`
	}
	if err := json.Unmarshal(itemRec.Body.Bytes(), &createdItem); err != nil {
		t.Fatalf("unmarshal createItem: %v", err)
	}
	if createdItem.Duplicate || createdItem.Item.Platform != "bilibili" || createdItem.Item.Kind != "video" || createdItem.Item.CanonicalKey != "bilibili:video:BV17x411w7KC" {
		t.Fatalf("unexpected created b23 item: %+v", createdItem)
	}
	if len(createdItem.Item.Tags) != 2 {
		t.Fatalf("expected 2 tags attached, got %+v", createdItem.Item.Tags)
	}

	// Verify A05 stats: FormalCount still 1, DraftCount == 1.
	statsRec := doJSON(t, h, http.MethodGet, "/api/v1/tags", nil, roHeader, nil)
	var tagList struct {
		Stats struct {
			FormalCount int64 `json:"formal_count"`
			DraftCount  int64 `json:"draft_count"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(statsRec.Body.Bytes(), &tagList); err != nil {
		t.Fatalf("unmarshal tagList: %v", err)
	}
	if tagList.Stats.FormalCount != 1 || tagList.Stats.DraftCount != 1 {
		t.Fatalf("expected formal=1 draft=1, got %+v", tagList.Stats)
	}

	// 6. A04 duplicate check via POST /api/v1/items (av170001?p=2&t=120) -> 200 OK with duplicate=true & note append!
	dupRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":                 "https://www.bilibili.com/video/av170001?p=2&t=120&spm_id_from=333",
		"append_hint_to_note": true,
	}, rwHeader, nil)
	if dupRec.Code != http.StatusOK {
		t.Fatalf("duplicate POST /items: got %d, want 200; body=%s", dupRec.Code, dupRec.Body.String())
	}
	if !strings.Contains(dupRec.Body.String(), `"duplicate":true`) || !strings.Contains(dupRec.Body.String(), `P2 · t=120`) {
		t.Fatalf("expected duplicate=true and P2 hint appended, body=%s", dupRec.Body.String())
	}

	// 7. POST /api/v1/ingest works and also deduplicates (200 on same canonical URL, 201 on new URL).
	ingestDup := doJSON(t, h, http.MethodPost, "/api/v1/ingest", map[string]any{
		"url": "https://www.bilibili.com/video/BV17x411w7KC",
	}, rwHeader, nil)
	if ingestDup.Code != http.StatusOK || !strings.Contains(ingestDup.Body.String(), `"duplicate":true`) {
		t.Fatalf("duplicate POST /ingest: code=%d body=%s", ingestDup.Code, ingestDup.Body.String())
	}
	ingestNew := doJSON(t, h, http.MethodPost, "/api/v1/ingest", map[string]any{
		"url":   "https://github.com/ogas1024/markhub/issues/2",
		"title": "S2a Issue",
		"tags":  []string{"openwrt"},
	}, rwHeader, nil)
	if ingestNew.Code != http.StatusCreated || !strings.Contains(ingestNew.Body.String(), `"kind":"link"`) {
		t.Fatalf("new POST /ingest: code=%d body=%s", ingestNew.Code, ingestNew.Body.String())
	}

	// 8. PATCH /items/{id} with folder_id: null moves item back to Inbox!
	patchRec := doJSON(t, h, http.MethodPatch, "/api/v1/items/"+createdItem.Item.ID, map[string]any{
		"folder_id":   nil,
		"append_note": "补充一行笔记",
	}, rwHeader, nil)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /items: got %d body=%s", patchRec.Code, patchRec.Body.String())
	}
	var patchedItem struct {
		FolderID *string `json:"folder_id"`
		Note     string  `json:"note"`
	}
	if err := json.Unmarshal(patchRec.Body.Bytes(), &patchedItem); err != nil {
		t.Fatalf("unmarshal patchedItem: %v", err)
	}
	if patchedItem.FolderID != nil || !strings.Contains(patchedItem.Note, "补充一行笔记") {
		t.Fatalf("expected folder_id=nil and appended note, got %+v", patchedItem)
	}

	// 9. Canonical keys export & check-url endpoint.
	keysRec := doJSON(t, h, http.MethodGet, "/api/v1/items/canonical-keys", nil, roHeader, nil)
	if keysRec.Code != http.StatusOK || !strings.Contains(keysRec.Body.String(), "bilibili:video:BV17x411w7KC") {
		t.Fatalf("GET /items/canonical-keys: code=%d body=%s", keysRec.Code, keysRec.Body.String())
	}
	chkRec := doJSON(t, h, http.MethodPost, "/api/v1/items/check-url", map[string]any{
		"url": "https://www.bilibili.com/video/av170001?p=3",
	}, roHeader, nil)
	if chkRec.Code != http.StatusOK || !strings.Contains(chkRec.Body.String(), `"exists":true`) {
		t.Fatalf("POST /items/check-url: code=%d body=%s", chkRec.Code, chkRec.Body.String())
	}

	// 10. Soft delete -> Purge redline: RW token MUST get 403, Web Session succeeds and creates Tombstone!
	delRec := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+createdItem.Item.ID, nil, rwHeader, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /items: got %d body=%s", delRec.Code, delRec.Body.String())
	}
	purgeDenied := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+createdItem.Item.ID+"/purge", nil, rwHeader, nil)
	if purgeDenied.Code != http.StatusForbidden {
		t.Fatalf("RW token DELETE /purge: got %d, want 403; body=%s", purgeDenied.Code, purgeDenied.Body.String())
	}
	purgeOK := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+createdItem.Item.ID+"/purge", nil, nil, cookies)
	if purgeOK.Code != http.StatusOK {
		t.Fatalf("Web Session DELETE /purge: got %d body=%s", purgeOK.Code, purgeOK.Body.String())
	}
	var tomb struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(purgeOK.Body.Bytes(), &tomb); err != nil {
		t.Fatalf("unmarshal tombstone: %v", err)
	}
	if !strings.HasPrefix(tomb.ID, "tmb_") {
		t.Fatalf("expected tmb_ prefix, got %q", tomb.ID)
	}

	// List tombstones & lift tombstone.
	tombList := doJSON(t, h, http.MethodGet, "/api/v1/tombstones", nil, roHeader, nil)
	if tombList.Code != http.StatusOK || !strings.Contains(tombList.Body.String(), tomb.ID) {
		t.Fatalf("GET /tombstones: code=%d body=%s", tombList.Code, tombList.Body.String())
	}
	tombDel := doJSON(t, h, http.MethodDelete, "/api/v1/tombstones/"+tomb.ID, nil, rwHeader, nil)
	if tombDel.Code != http.StatusOK {
		t.Fatalf("DELETE /tombstones: code=%d body=%s", tombDel.Code, tombDel.Body.String())
	}
}

func TestTagPatchPromoteAliasValidationAndConflictsHTTP(t *testing.T) {
	t.Parallel()

	h, _, roHeader, rwHeader := setupLibraryTestServer(t, nil)

	// Create two tags.
	t1Rec := doJSON(t, h, http.MethodPost, "/api/v1/tags", map[string]any{
		"name":    "tech/soft-router",
		"aliases": []string{"软路由", "openwrt", "旁路由"},
		"status":  "formal",
	}, rwHeader, nil)
	if t1Rec.Code != http.StatusCreated {
		t.Fatalf("POST /tags t1: %d %s", t1Rec.Code, t1Rec.Body.String())
	}
	var t1 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(t1Rec.Body.Bytes(), &t1)

	t2Rec := doJSON(t, h, http.MethodPost, "/api/v1/tags", map[string]any{
		"name":    "lang/go",
		"aliases": []string{"golang"},
		"status":  "formal",
	}, rwHeader, nil)
	if t2Rec.Code != http.StatusCreated {
		t.Fatalf("POST /tags t2: %d %s", t2Rec.Code, t2Rec.Body.String())
	}
	var t2 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(t2Rec.Body.Bytes(), &t2)

	// GET /tags?q=... returns matched_by and matched_aliases.
	aliasSearch := doJSON(t, h, http.MethodGet, "/api/v1/tags?q=openwrt", nil, roHeader, nil)
	if aliasSearch.Code != http.StatusOK {
		t.Fatalf("GET /tags?q=openwrt: %d %s", aliasSearch.Code, aliasSearch.Body.String())
	}
	var aliasList struct {
		Tags []httpapi.TagDTO `json:"tags"`
	}
	if err := json.Unmarshal(aliasSearch.Body.Bytes(), &aliasList); err != nil {
		t.Fatalf("unmarshal aliasList: %v", err)
	}
	if len(aliasList.Tags) != 1 || aliasList.Tags[0].MatchedBy != "alias" || len(aliasList.Tags[0].MatchedAliases) != 1 || aliasList.Tags[0].MatchedAliases[0] != "openwrt" {
		t.Fatalf("unexpected alias search response: %+v", aliasList.Tags)
	}

	nameSearch := doJSON(t, h, http.MethodGet, "/api/v1/tags?q=soft-router", nil, roHeader, nil)
	var nameList struct {
		Tags []httpapi.TagDTO `json:"tags"`
	}
	_ = json.Unmarshal(nameSearch.Body.Bytes(), &nameList)
	if len(nameList.Tags) != 1 || nameList.Tags[0].MatchedBy != "name" || len(nameList.Tags[0].MatchedAliases) != 0 {
		t.Fatalf("unexpected primary search response: %+v", nameList.Tags)
	}

	// PATCH promote_alias swaps primary & moves old primary to aliases[0].
	promRec := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+t1.ID, map[string]any{
		"promote_alias": "软路由",
	}, rwHeader, nil)
	if promRec.Code != http.StatusOK {
		t.Fatalf("PATCH promote_alias: %d %s", promRec.Code, promRec.Body.String())
	}
	var promoted httpapi.TagDTO
	_ = json.Unmarshal(promRec.Body.Bytes(), &promoted)
	if promoted.Name != "软路由" || len(promoted.Aliases) != 3 || promoted.Aliases[0] != "tech/soft-router" {
		t.Fatalf("unexpected promoted DTO: %+v", promoted)
	}

	// PATCH add_aliases + remove_aliases + case-only name update.
	incRec := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+t2.ID, map[string]any{
		"name":           "Lang/Go",
		"add_aliases":    []string{"Go语言"},
		"remove_aliases": []string{"GOLANG"},
	}, rwHeader, nil)
	if incRec.Code != http.StatusOK {
		t.Fatalf("PATCH incremental: %d %s", incRec.Code, incRec.Body.String())
	}
	var incDTO httpapi.TagDTO
	_ = json.Unmarshal(incRec.Body.Bytes(), &incDTO)
	if incDTO.Name != "Lang/Go" || len(incDTO.Aliases) != 1 || incDTO.Aliases[0] != "Go语言" {
		t.Fatalf("unexpected incremental DTO: %+v", incDTO)
	}

	// PATCH name with keep_old_name_as_alias=true.
	renameRec := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+t2.ID, map[string]any{
		"name":                   "go",
		"keep_old_name_as_alias": true,
	}, rwHeader, nil)
	if renameRec.Code != http.StatusOK {
		t.Fatalf("PATCH keep_old_name_as_alias: %d %s", renameRec.Code, renameRec.Body.String())
	}
	var renamedDTO httpapi.TagDTO
	_ = json.Unmarshal(renameRec.Body.Bytes(), &renamedDTO)
	if renamedDTO.Name != "go" || len(renamedDTO.Aliases) != 2 || renamedDTO.Aliases[0] != "Lang/Go" {
		t.Fatalf("unexpected renamed DTO: %+v", renamedDTO)
	}

	// Validation: 129-char alias -> 422; aliases + add_aliases -> 422.
	tooLongRec := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+t2.ID, map[string]any{
		"add_aliases": []string{strings.Repeat("x", 129)},
	}, rwHeader, nil)
	if tooLongRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("129-char alias: got %d, want 422 body=%s", tooLongRec.Code, tooLongRec.Body.String())
	}
	mutexRec := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+t2.ID, map[string]any{
		"aliases":     []string{"a"},
		"add_aliases": []string{"b"},
	}, rwHeader, nil)
	if mutexRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("aliases + add_aliases: got %d, want 422 body=%s", mutexRec.Code, mutexRec.Body.String())
	}

	// 409 Conflict naming colliding tag for both name and alias collisions.
	conflictName := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+t2.ID, map[string]any{
		"name": "openwrt",
	}, rwHeader, nil)
	if conflictName.Code != http.StatusConflict || !strings.Contains(conflictName.Body.String(), "软路由") {
		t.Fatalf("name vs alias conflict: got %d body=%s", conflictName.Code, conflictName.Body.String())
	}
	conflictAlias := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+t2.ID, map[string]any{
		"add_aliases": []string{"软路由"},
	}, rwHeader, nil)
	if conflictAlias.Code != http.StatusConflict || !strings.Contains(conflictAlias.Body.String(), "软路由") {
		t.Fatalf("alias vs name conflict: got %d body=%s", conflictAlias.Code, conflictAlias.Body.String())
	}
}

func TestPatchItemURLEditReclassifyValidationAndConflictHTTP(t *testing.T) {
	t.Parallel()

	h, _, roHeader, rwHeader := setupLibraryTestServer(t, nil)

	// Create two active items: a GitHub repo with explicit external_id and a plain link.
	ghRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":         "https://github.com/ogas1024/markhub",
		"title":       "MarkHub 主仓",
		"note":        "重要个人笔记",
		"external_id": "R_kgDOHTTPNode",
		"tag_names":   []string{"self-host"},
	}, rwHeader, nil)
	if ghRec.Code != http.StatusCreated {
		t.Fatalf("POST /items gh: %d %s", ghRec.Code, ghRec.Body.String())
	}
	var ghCreated struct {
		Item httpapi.ItemDTO `json:"item"`
	}
	if err := json.Unmarshal(ghRec.Body.Bytes(), &ghCreated); err != nil {
		t.Fatalf("unmarshal ghCreated: %v", err)
	}

	otherRec := doJSON(t, h, http.MethodPost, "/api/v1/items", map[string]any{
		"url":   "https://example.com/occupied-page",
		"title": "已占用页面",
	}, rwHeader, nil)
	if otherRec.Code != http.StatusCreated {
		t.Fatalf("POST /items other: %d %s", otherRec.Code, otherRec.Body.String())
	}

	// 1. Valid cross-platform URL edit re-normalizes URL, reclassifies platform/kind, sets derived external_id,
	//    and preserves title/original_title/note/tags.
	reclassRec := doJSON(t, h, http.MethodPatch, "/api/v1/items/"+ghCreated.Item.ID, map[string]any{
		"url": "https://www.bilibili.com/video/BV17x411w7KC?spm_id_from=333.1007",
	}, rwHeader, nil)
	if reclassRec.Code != http.StatusOK {
		t.Fatalf("PATCH /items url reclassify: %d %s", reclassRec.Code, reclassRec.Body.String())
	}
	var updated httpapi.ItemDTO
	if err := json.Unmarshal(reclassRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal updated: %v", err)
	}
	if updated.URL != "https://www.bilibili.com/video/BV17x411w7KC" ||
		updated.CanonicalKey != "bilibili:video:BV17x411w7KC" ||
		updated.Platform != "bilibili" ||
		updated.Kind != "video" ||
		updated.ExternalID == nil || *updated.ExternalID != "BV17x411w7KC" {
		t.Fatalf("unexpected reclassified item DTO: %+v", updated)
	}
	if updated.Title != "MarkHub 主仓" || updated.Note != "重要个人笔记" || len(updated.Tags) != 1 {
		t.Fatalf("expected title/note/tags preserved, got %+v", updated)
	}

	// 2. Edit to plain web URL clears stale bilibili external_id and updates search index.
	webRec := doJSON(t, h, http.MethodPatch, "/api/v1/items/"+ghCreated.Item.ID, map[string]any{
		"url": "https://docs.markhub.test/guide?utm_source=share",
	}, rwHeader, nil)
	if webRec.Code != http.StatusOK {
		t.Fatalf("PATCH /items url to web: %d %s", webRec.Code, webRec.Body.String())
	}
	var webUpdated httpapi.ItemDTO
	_ = json.Unmarshal(webRec.Body.Bytes(), &webUpdated)
	if webUpdated.URL != "https://docs.markhub.test/guide" ||
		webUpdated.CanonicalKey != "url:docs.markhub.test/guide" ||
		webUpdated.Platform != "web" || webUpdated.Kind != "link" ||
		webUpdated.ExternalID != nil {
		t.Fatalf("expected web reclassification & external_id cleared, got %+v", webUpdated)
	}
	searchRec := doJSON(t, h, http.MethodGet, "/api/v1/items?q=docs.markhub.test", nil, roHeader, nil)
	if searchRec.Code != http.StatusOK || !strings.Contains(searchRec.Body.String(), ghCreated.Item.ID) {
		t.Fatalf("expected search index updated for new URL: code=%d body=%s", searchRec.Code, searchRec.Body.String())
	}

	// 3. Invalid URLs return 422 Unprocessable Entity.
	for _, bad := range []string{"", "   ", "not-a-url", "ftp://example.com/x"} {
		badRec := doJSON(t, h, http.MethodPatch, "/api/v1/items/"+ghCreated.Item.ID, map[string]any{
			"url": bad,
		}, rwHeader, nil)
		if badRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("PATCH invalid url %q: got %d, want 422; body=%s", bad, badRec.Code, badRec.Body.String())
		}
	}

	// 4. Duplicate URL collision returns 409 Conflict naming the colliding Item.
	dupRec := doJSON(t, h, http.MethodPatch, "/api/v1/items/"+ghCreated.Item.ID, map[string]any{
		"url": "https://example.com/occupied-page?utm_medium=dup",
	}, rwHeader, nil)
	if dupRec.Code != http.StatusConflict || !strings.Contains(dupRec.Body.String(), "已占用页面") {
		t.Fatalf("PATCH duplicate url: got %d, want 409 naming 已占用页面; body=%s", dupRec.Code, dupRec.Body.String())
	}
}

func TestReorderFoldersHTTP(t *testing.T) {
	t.Parallel()

	h, _, roHeader, rwHeader := setupLibraryTestServer(t, nil)

	createFolder := func(name string, parentID *string) string {
		t.Helper()
		payload := map[string]any{"name": name}
		if parentID != nil {
			payload["parent_id"] = *parentID
		}
		rec := doJSON(t, h, http.MethodPost, "/api/v1/folders", payload, rwHeader, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST /folders %q: %d %s", name, rec.Code, rec.Body.String())
		}
		var out httpapi.FolderDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal folder: %v", err)
		}
		return out.ID
	}

	fA := createFolder("Alpha", nil)
	fB := createFolder("Beta", nil)
	fC := createFolder("Gamma", nil)
	fAChild := createFolder("Child", &fA)
	_ = createFolder("Gamma", &fB) // collides with root Gamma if moved into Beta

	// Anonymous -> 401, RO -> 403.
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/folders/reorder", map[string]any{
		"parent_id":   nil,
		"ordered_ids": []string{fC, fB, fA},
	}, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon reorder: got %d, want 401", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/folders/reorder", map[string]any{
		"parent_id":   nil,
		"ordered_ids": []string{fC, fB, fA},
	}, roHeader, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("RO reorder: got %d, want 403", rec.Code)
	}

	// Capture baseline structure_version.
	initRec := doJSON(t, h, http.MethodGet, "/api/v1/folders", nil, roHeader, nil)
	var initTree struct {
		StructureVersion int64                       `json:"structure_version"`
		Tree             []httpapi.FolderTreeNodeDTO `json:"tree"`
	}
	_ = json.Unmarshal(initRec.Body.Bytes(), &initTree)

	// 1. Cycle rejection -> 422.
	cycleRec := doJSON(t, h, http.MethodPost, "/api/v1/folders/reorder", map[string]any{
		"parent_id":   fAChild,
		"ordered_ids": []string{fA},
	}, rwHeader, nil)
	if cycleRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("cycle reorder: got %d, want 422; body=%s", cycleRec.Code, cycleRec.Body.String())
	}

	// 2. Sibling duplicate name conflict -> 409.
	conflictRec := doJSON(t, h, http.MethodPost, "/api/v1/folders/reorder", map[string]any{
		"parent_id":   fB,
		"ordered_ids": []string{fC},
	}, rwHeader, nil)
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("conflict reorder: got %d, want 409; body=%s", conflictRec.Code, conflictRec.Body.String())
	}

	// 3. Reorder root siblings atomically -> 200 with single version bump and persisted order.
	reorderRec := doJSON(t, h, http.MethodPost, "/api/v1/folders/reorder", map[string]any{
		"parent_id":   nil,
		"ordered_ids": []string{fC, fB, fA},
	}, rwHeader, nil)
	if reorderRec.Code != http.StatusOK {
		t.Fatalf("POST /folders/reorder root: got %d body=%s", reorderRec.Code, reorderRec.Body.String())
	}
	var afterReorder struct {
		StructureVersion int64                       `json:"structure_version"`
		Tree             []httpapi.FolderTreeNodeDTO `json:"tree"`
	}
	_ = json.Unmarshal(reorderRec.Body.Bytes(), &afterReorder)
	if afterReorder.StructureVersion != initTree.StructureVersion+1 {
		t.Fatalf("expected structure_version=%d, got %d", initTree.StructureVersion+1, afterReorder.StructureVersion)
	}
	if len(afterReorder.Tree) != 3 || afterReorder.Tree[0].ID != fC || afterReorder.Tree[1].ID != fB || afterReorder.Tree[2].ID != fA {
		t.Fatalf("unexpected root tree order: %+v", afterReorder.Tree)
	}

	// 4. Nest fB into fA before fAChild, then pull fAChild back to root (parent_id: null).
	nestRec := doJSON(t, h, http.MethodPost, "/api/v1/folders/reorder", map[string]any{
		"parent_id":   fA,
		"ordered_ids": []string{fB, fAChild},
	}, rwHeader, nil)
	if nestRec.Code != http.StatusOK {
		t.Fatalf("POST /folders/reorder nest: got %d body=%s", nestRec.Code, nestRec.Body.String())
	}
	pullRec := doJSON(t, h, http.MethodPost, "/api/v1/folders/reorder", map[string]any{
		"parent_id":   nil,
		"ordered_ids": []string{fC, fA, fAChild},
	}, rwHeader, nil)
	if pullRec.Code != http.StatusOK {
		t.Fatalf("POST /folders/reorder pull to root: got %d body=%s", pullRec.Code, pullRec.Body.String())
	}

	// Verify persisted via GET /api/v1/folders.
	finalRec := doJSON(t, h, http.MethodGet, "/api/v1/folders", nil, roHeader, nil)
	var finalTree struct {
		StructureVersion int64                       `json:"structure_version"`
		Tree             []httpapi.FolderTreeNodeDTO `json:"tree"`
	}
	_ = json.Unmarshal(finalRec.Body.Bytes(), &finalTree)
	if finalTree.StructureVersion != initTree.StructureVersion+3 {
		t.Fatalf("expected structure_version=%d, got %d", initTree.StructureVersion+3, finalTree.StructureVersion)
	}
	if len(finalTree.Tree) != 3 || finalTree.Tree[0].ID != fC || finalTree.Tree[1].ID != fA || finalTree.Tree[2].ID != fAChild {
		t.Fatalf("unexpected persisted tree: %+v", finalTree.Tree)
	}
	if len(finalTree.Tree[1].Children) != 1 || finalTree.Tree[1].Children[0].ID != fB {
		t.Fatalf("expected fB nested under fA, got %+v", finalTree.Tree[1].Children)
	}
}
