package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

func setupSmartListHTTPTest(t *testing.T) (http.Handler, string, string, *core.Library) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "smartlists_http.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, _ := crypto.GenerateKeyHex()
	key, _ := crypto.ParseKey(keyHex)
	box, _ := crypto.NewSecretBox(key)
	auth := core.NewAuth(st, box, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "super-secret-pass"); err != nil {
		t.Fatalf("init admin: %v", err)
	}
	adminP := domain.Principal{Actor: "ogas", Method: domain.AuthMethodSession}
	roCreated, err := auth.CreateAPIToken(ctx, adminP, "ro-agent", domain.ScopeReadOnly)
	if err != nil {
		t.Fatalf("create ro token: %v", err)
	}
	rwCreated, err := auth.CreateAPIToken(ctx, adminP, "rw-agent", domain.ScopeReadWrite)
	if err != nil {
		t.Fatalf("create rw token: %v", err)
	}

	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})
	srv := httpapi.NewServer(auth, lib, httpapi.Config{SecureCookie: true})
	return srv.Handler(), roCreated.RawToken, rwCreated.RawToken, lib
}

func doJSONReq(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode req: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSmartListsHTTPCRUDPreviewAndAuthMatrix(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, roTok, rwTok, lib := setupSmartListHTTPTest(t)
	admin := domain.Principal{Actor: "ogas", Method: domain.AuthMethodSession}

	fTech, _ := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "技术"})
	tRouter, _ := lib.CreateTag(ctx, admin, core.CreateTagInput{Name: "tech/soft-router", Aliases: []string{"软路由"}, Status: domain.TagStatusFormal})
	itVid, err := lib.CreateItem(ctx, admin, core.CreateItemInput{
		URL:      "https://www.bilibili.com/video/BV1httpTest01",
		Title:    "B站软路由实操",
		FolderID: &fTech.ID,
		TagIDs:   []string{tRouter.ID},
		MetaJSON: `{"uploader":"极客君","duration":520}`,
	})
	if err != nil {
		t.Fatalf("create video: %v", err)
	}

	// Anonymous -> 401.
	if rec := doJSONReq(t, h, http.MethodGet, "/api/v1/smartlists", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET /smartlists: got %d, want 401", rec.Code)
	}

	// read_only Token cannot create SmartList -> 403.
	if rec := doJSONReq(t, h, http.MethodPost, "/api/v1/smartlists", roTok, map[string]any{
		"name":       "Denied",
		"query_text": "kind=video",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("read_only POST /smartlists: got %d, want 403", rec.Code)
	}

	// read_only Token CAN preview SmartList -> 200.
	prevRec := doJSONReq(t, h, http.MethodPost, "/api/v1/smartlists/preview", roTok, map[string]any{
		"query_text": "platform=bilibili AND kind=video AND tag=软路由",
	})
	if prevRec.Code != http.StatusOK {
		t.Fatalf("POST /smartlists/preview: got %d body=%s", prevRec.Code, prevRec.Body.String())
	}
	var prevResp struct {
		InferredViewMode string `json:"inferred_view_mode"`
		Total            int64  `json:"total"`
	}
	if err := json.Unmarshal(prevRec.Body.Bytes(), &prevResp); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if prevResp.InferredViewMode != "card" || prevResp.Total != 1 {
		t.Fatalf("unexpected preview response: %+v", prevResp)
	}

	// read_write Token creates parent + child SmartLists -> 201.
	parentRec := doJSONReq(t, h, http.MethodPost, "/api/v1/smartlists", rwTok, map[string]any{
		"name":       "B站收藏",
		"query_text": "platform=bilibili",
	})
	if parentRec.Code != http.StatusCreated {
		t.Fatalf("create parent smartlist: got %d body=%s", parentRec.Code, parentRec.Body.String())
	}
	var parentSL struct {
		ID       string `json:"id"`
		ViewMode string `json:"view_mode"`
	}
	_ = json.Unmarshal(parentRec.Body.Bytes(), &parentSL)

	childRec := doJSONReq(t, h, http.MethodPost, "/api/v1/smartlists", rwTok, map[string]any{
		"parent_id":  parentSL.ID,
		"name":       "软路由视频",
		"query_text": "kind=video AND tag=tech/soft-router",
	})
	if childRec.Code != http.StatusCreated {
		t.Fatalf("create child smartlist: got %d body=%s", childRec.Code, childRec.Body.String())
	}
	var childSL struct {
		ID       string `json:"id"`
		ViewMode string `json:"view_mode"`
	}
	_ = json.Unmarshal(childRec.Body.Bytes(), &childSL)
	if childSL.ViewMode != "card" {
		t.Fatalf("expected inferred card view_mode on child, got %q", childSL.ViewMode)
	}

	// Execute child SmartList via read_only Token -> 200 with matched item!
	execRec := doJSONReq(t, h, http.MethodGet, "/api/v1/smartlists/"+childSL.ID+"/items", roTok, nil)
	if execRec.Code != http.StatusOK {
		t.Fatalf("GET /smartlists/{id}/items: got %d body=%s", execRec.Code, execRec.Body.String())
	}
	var execResp struct {
		Total int64 `json:"total"`
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(execRec.Body.Bytes(), &execResp)
	if execResp.Total != 1 || len(execResp.Items) != 1 || execResp.Items[0].ID != itVid.Item.ID {
		t.Fatalf("unexpected execute response: %+v", execResp)
	}

	// PATCH child SmartList: reparent to root (parent_id: null) + rename.
	patchRec := doJSONReq(t, h, http.MethodPatch, "/api/v1/smartlists/"+childSL.ID, rwTok, map[string]any{
		"parent_id": nil,
		"name":      "全部软路由视频",
		"view_mode": "list",
	})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /smartlists/{id}: got %d body=%s", patchRec.Code, patchRec.Body.String())
	}
	var patched struct {
		ParentID *string `json:"parent_id"`
		Name     string  `json:"name"`
		ViewMode string  `json:"view_mode"`
	}
	_ = json.Unmarshal(patchRec.Body.Bytes(), &patched)
	if patched.ParentID != nil || patched.Name != "全部软路由视频" || patched.ViewMode != "list" {
		t.Fatalf("unexpected patched smartlist: %+v", patched)
	}

	// GET /api/v1/smartlists returns both as roots now.
	listRec := doJSONReq(t, h, http.MethodGet, "/api/v1/smartlists", roTok, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /smartlists: got %d", listRec.Code)
	}
	var listResp struct {
		Tree []any `json:"tree"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listResp)
	if len(listResp.Tree) != 2 {
		t.Fatalf("expected 2 root smartlists after reparenting to null, got %d", len(listResp.Tree))
	}

	// read_only Token cannot delete -> 403; read_write Token deletes -> 200.
	if rec := doJSONReq(t, h, http.MethodDelete, "/api/v1/smartlists/"+parentSL.ID, roTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("ro DELETE smartlist: got %d, want 403", rec.Code)
	}
	if rec := doJSONReq(t, h, http.MethodDelete, "/api/v1/smartlists/"+parentSL.ID, rwTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("rw DELETE smartlist: got %d body=%s", rec.Code, rec.Body.String())
	}
}
