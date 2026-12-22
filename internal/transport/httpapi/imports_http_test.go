package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/bilibili"
	"github.com/ogas1024/markhub/internal/adapter/crypto"
	ghadapter "github.com/ogas1024/markhub/internal/adapter/github"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/raindrop"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	"github.com/ogas1024/markhub/internal/worker"
)

func waitForImportJobDone(t *testing.T, h http.Handler, jobID string, headers map[string]string) httpapi.ImportJobDTO {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := doJSON(t, h, http.MethodGet, "/api/v1/imports/jobs/"+jobID, nil, headers, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /imports/jobs/%s: got %d body=%s", jobID, rec.Code, rec.Body.String())
		}
		var job httpapi.ImportJobDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil {
			t.Fatalf("unmarshal import job: %v", err)
		}
		if job.Status == "done" || job.Status == "failed" {
			return job
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for import job %s to finish", jobID)
	return httpapi.ImportJobDTO{}
}

func TestS3ImportsHTTPAuthMatrixAndA02A03EndToEnd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Offline Mock Raindrop REST API
	rdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer rd_valid_token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/collections":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": true,
				"items":  []map[string]any{{"_id": 10, "title": "Reading"}},
			})
		case "/collections/childrens":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": true, "items": []any{}})
		case "/raindrops/0":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"result": true,
				"count":  1,
				"items": []map[string]any{
					{
						"_id":          900,
						"link":         "https://example.com/raindrop-api-article",
						"title":        "Raindrop API Article",
						"note":         "Initial Raindrop note",
						"collectionId": 10,
						"tags":         []string{"reading-list"},
						"highlights":   []map[string]any{{"text": "Highlighted sentence"}},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer rdSrv.Close()

	// Offline Mock GitHub GraphQL API
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ghp_valid_token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.Query, "lists(first: 100") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"viewer": map[string]any{
						"lists": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false},
							"nodes": []map[string]any{
								{
									"id":   "UL_1",
									"name": "Bookmarks",
									"items": map[string]any{
										"pageInfo": map[string]any{"hasNextPage": false},
										"nodes":    []map[string]any{{"id": "R_kgDO_demo1"}},
									},
								},
							},
						},
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"viewer": map[string]any{
					"starredRepositories": map[string]any{
						"totalCount": 2,
						"pageInfo":   map[string]any{"hasNextPage": false},
						"edges": []map[string]any{
							{
								"starredAt": "2026-01-01T00:00:00Z",
								"node": map[string]any{
									"id":              "R_kgDO_demo1",
									"nameWithOwner":   "demo/repo-one",
									"url":             "https://github.com/demo/repo-one",
									"description":     "Demo repository one",
									"stargazerCount":  100,
									"primaryLanguage": map[string]any{"name": "Go"},
									"readmeUpper": map[string]any{
										"text":     "UniqueReadmeTokenForHTTPTest",
										"byteSize": 28,
										"isBinary": false,
									},
								},
							},
							{
								"starredAt": "2026-01-02T00:00:00Z",
								"node": map[string]any{
									"id":            "R_kgDO_demo2",
									"nameWithOwner": "demo/repo-two",
									"url":           "https://github.com/demo/repo-two",
								},
							},
						},
					},
				},
			},
		})
	}))
	defer ghSrv.Close()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "s3_http.db"))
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

	outbound := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	defer outbound.CloseIdleConnections()

	jobWorker := worker.New(st, worker.Options{
		Concurrency:  2,
		PollInterval: 15 * time.Millisecond,
	})
	lib := core.NewLibrary(st, core.LibraryOptions{Jobs: jobWorker})
	imp := core.NewImporter(st, core.ImporterOptions{
		Cipher:   box,
		Jobs:     jobWorker,
		Raindrop: raindrop.New(raindrop.Options{HTTP: outbound, BaseURL: rdSrv.URL}),
		GitHub:   ghadapter.New(ghadapter.Options{HTTP: outbound, Endpoint: ghSrv.URL}),
		Bilibili: bilibili.New(),
	})
	for _, kind := range []string{
		domain.JobKindImportRaindrop,
		domain.JobKindImportGitHub,
		domain.JobKindImportBilibili,
	} {
		jobWorker.Register(kind, imp.ProcessImportJob)
	}
	// Register a no-op thumbnail handler so background worker drains thumbnail jobs without hitting external hosts.
	jobWorker.Register(domain.JobKindFetchThumbnail, func(_ context.Context, _ domain.Job) (string, error) {
		return `{"ok":true}`, nil
	})
	if err := jobWorker.Start(ctx); err != nil {
		t.Fatalf("jobWorker.Start: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = jobWorker.Stop(shutCtx)
	})

	srv := httpapi.NewServer(auth, lib, httpapi.Config{
		SecureCookie: true,
		Importer:     imp,
	})
	h := srv.Handler()

	// Authenticate Web Session + mint read_only and read_write tokens.
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	cookies := loginRec.Result().Cookies()

	mint := func(name, scope string) map[string]string {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]string{"name": name, "scope": scope}, nil, cookies)
		var out struct {
			RawToken string `json:"raw_token"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return map[string]string{"Authorization": "Bearer " + out.RawToken}
	}
	roHeader := mint("ro", "read_only")
	rwHeader := mint("rw", "read_write")

	// 1. Auth matrix checks.
	for _, ep := range []string{"/api/v1/imports/raindrop", "/api/v1/imports/github", "/api/v1/imports/bilibili"} {
		if rec := doJSON(t, h, http.MethodPost, ep, map[string]any{}, nil, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("anon POST %s: got %d, want 401", ep, rec.Code)
		}
		if rec := doJSON(t, h, http.MethodPost, ep, map[string]any{}, roHeader, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("RO POST %s: got %d, want 403", ep, rec.Code)
		}
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/imports/jobs", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon GET /imports/jobs: got %d, want 401", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/imports/jobs", nil, roHeader, nil); rec.Code != http.StatusOK {
		t.Fatalf("RO GET /imports/jobs: got %d, want 200", rec.Code)
	}

	// 2. Raindrop API import (preserve_folders=true, highlights into note).
	rdRec := doJSON(t, h, http.MethodPost, "/api/v1/imports/raindrop", map[string]any{
		"api_token":        "rd_valid_token",
		"preserve_folders": true,
		"skip_thumbnails":  true,
	}, rwHeader, nil)
	if rdRec.Code != http.StatusAccepted {
		t.Fatalf("POST /imports/raindrop: got %d body=%s", rdRec.Code, rdRec.Body.String())
	}
	var rdAccepted httpapi.ImportJobDTO
	_ = json.Unmarshal(rdRec.Body.Bytes(), &rdAccepted)
	rdFinished := waitForImportJobDone(t, h, rdAccepted.ID, roHeader)
	if rdFinished.Status != "done" || rdFinished.Report.Created != 1 || rdFinished.Report.FoldersCreated != 1 {
		t.Fatalf("raindrop job failed: %+v", rdFinished)
	}

	// 3. GitHub Stars import -> A02 (idempotent second run) + A03 (purge + tombstone + unblock).
	ghStart := func() httpapi.ImportJobDTO {
		rec := doJSON(t, h, http.MethodPost, "/api/v1/imports/github", map[string]any{
			"token":              "ghp_valid_token",
			"group_as_draft_tag": true,
			"skip_thumbnails":    true,
		}, rwHeader, nil)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("POST /imports/github: got %d body=%s", rec.Code, rec.Body.String())
		}
		var j httpapi.ImportJobDTO
		_ = json.Unmarshal(rec.Body.Bytes(), &j)
		return waitForImportJobDone(t, h, j.ID, roHeader)
	}

	gh1 := ghStart()
	if gh1.Status != "done" || gh1.Report.Created != 2 {
		t.Fatalf("github run 1: %+v", gh1)
	}

	// Search by imported README text!
	searchRec := doJSON(t, h, http.MethodGet, "/api/v1/items?q=UniqueReadmeTokenForHTTPTest", nil, roHeader, nil)
	var searchOut struct {
		Total int64 `json:"total"`
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(searchRec.Body.Bytes(), &searchOut)
	if searchOut.Total != 1 || len(searchOut.Items) != 1 {
		t.Fatalf("expected README search hit, got %s", searchRec.Body.String())
	}
	repo1ID := searchOut.Items[0].ID

	// Customize repo1 title & note before A02 second run.
	patchRec := doJSON(t, h, http.MethodPatch, "/api/v1/items/"+repo1ID, map[string]any{
		"title": "My Custom Repo Title",
		"note":  "Personal note untouched by re-import",
	}, rwHeader, nil)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH repo1: %d %s", patchRec.Code, patchRec.Body.String())
	}

	// A02: Re-run GitHub import -> 0 created, 2 skipped, custom title & note preserved.
	gh2 := ghStart()
	if gh2.Status != "done" || gh2.Report.Created != 0 || gh2.Report.Skipped != 2 {
		t.Fatalf("A02 HTTP github run 2 failed: %+v", gh2)
	}
	itemRec := doJSON(t, h, http.MethodGet, "/api/v1/items/"+repo1ID, nil, roHeader, nil)
	var repo1DTO httpapi.ItemDTO
	_ = json.Unmarshal(itemRec.Body.Bytes(), &repo1DTO)
	if repo1DTO.Title != "My Custom Repo Title" || repo1DTO.Note != "Personal note untouched by re-import" {
		t.Fatalf("A02 HTTP personal fields overwritten: %+v", repo1DTO)
	}

	// A03: Soft-delete + Purge repo1 (Web Session only) -> re-import -> tombstoned=1, created=0!
	if rec := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+repo1ID, nil, rwHeader, nil); rec.Code != http.StatusOK {
		t.Fatalf("soft delete repo1: %d", rec.Code)
	}
	purgeRec := doJSON(t, h, http.MethodDelete, "/api/v1/items/"+repo1ID+"/purge", nil, nil, cookies)
	if purgeRec.Code != http.StatusOK {
		t.Fatalf("purge repo1: %d %s", purgeRec.Code, purgeRec.Body.String())
	}
	var tomb httpapi.TombstoneDTO
	_ = json.Unmarshal(purgeRec.Body.Bytes(), &tomb)

	gh3 := ghStart()
	if gh3.Status != "done" || gh3.Report.Created != 0 || gh3.Report.Tombstoned != 1 || gh3.Report.Skipped != 1 {
		t.Fatalf("A03 HTTP tombstone did not block resurrection: %+v", gh3)
	}

	// Remove tombstone -> re-import succeeds!
	if rec := doJSON(t, h, http.MethodDelete, "/api/v1/tombstones/"+tomb.ID, nil, rwHeader, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete tombstone: %d", rec.Code)
	}
	gh4 := ghStart()
	if gh4.Status != "done" || gh4.Report.Created != 1 || gh4.Report.Tombstoned != 0 || gh4.Report.Skipped != 1 {
		t.Fatalf("A03 HTTP re-import after deleting tombstone failed: %+v", gh4)
	}

	// 4. Bilibili unified push format (Zen extension style) + idempotent re-run.
	biliRec := doJSON(t, h, http.MethodPost, "/api/v1/imports/bilibili", map[string]any{
		"folders": []map[string]any{
			{
				"title": "默认收藏夹",
				"items": []map[string]any{
					{
						"bvid":  "BV17x411w7KC",
						"title": "B站测试视频",
						"cover": "https://i0.hdslb.com/bfs/archive/test.jpg",
						"upper": map[string]any{"mid": 42, "name": "测试UP"},
					},
				},
			},
		},
		"followings": []map[string]any{
			{"mid": 42, "uname": "测试UP", "sign": "简介"},
		},
		"group_as_draft_tag": true,
		"skip_thumbnails":    true,
	}, rwHeader, nil)
	if biliRec.Code != http.StatusAccepted {
		t.Fatalf("POST /imports/bilibili: got %d body=%s", biliRec.Code, biliRec.Body.String())
	}
	var biliAccepted httpapi.ImportJobDTO
	_ = json.Unmarshal(biliRec.Body.Bytes(), &biliAccepted)
	biliDone := waitForImportJobDone(t, h, biliAccepted.ID, roHeader)
	if biliDone.Status != "done" || biliDone.Report.Created != 2 {
		t.Fatalf("bilibili import failed: %+v", biliDone)
	}

	// 5. Invalid Bilibili JSON returns 422 synchronously before enqueuing a job.
	badBili := doJSON(t, h, http.MethodPost, "/api/v1/imports/bilibili", map[string]any{
		"content": "{not valid json",
	}, rwHeader, nil)
	if badBili.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on invalid bilibili JSON, got %d body=%s", badBili.Code, badBili.Body.String())
	}

	// 6. List recent import jobs returns all 6 jobs we ran.
	listJobsRec := doJSON(t, h, http.MethodGet, "/api/v1/imports/jobs?limit=20", nil, roHeader, nil)
	if listJobsRec.Code != http.StatusOK {
		t.Fatalf("GET /imports/jobs: got %d", listJobsRec.Code)
	}
	var jobsOut struct {
		Total int64                  `json:"total"`
		Jobs  []httpapi.ImportJobDTO `json:"jobs"`
	}
	_ = json.Unmarshal(listJobsRec.Body.Bytes(), &jobsOut)
	if jobsOut.Total != 6 || len(jobsOut.Jobs) != 6 {
		t.Fatalf("expected 6 import jobs, got total=%d len=%d", jobsOut.Total, len(jobsOut.Jobs))
	}

	// 7. Non-import job ID (e.g. fetch_thumbnail) must NOT be exposed by /api/v1/imports/jobs/{id}.
	thumbJobID, err := jobWorker.EnqueueThumbnail(ctx, domain.FetchThumbnailPayload{
		ItemID:    "itm_dummy",
		SourceURL: "https://example.com/a.png",
	})
	if err != nil {
		t.Fatalf("EnqueueThumbnail: %v", err)
	}
	nonImpRec := doJSON(t, h, http.MethodGet, "/api/v1/imports/jobs/"+thumbJobID, nil, roHeader, nil)
	if nonImpRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-import job id on /imports/jobs/{id}, got %d", nonImpRec.Code)
	}
}
