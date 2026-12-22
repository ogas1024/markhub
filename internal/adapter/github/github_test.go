package github_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	ghadapter "github.com/ogas1024/markhub/internal/adapter/github"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

func TestFetchStars_PaginationListsAnd16KBUTF8Readme(t *testing.T) {
	t.Parallel()

	// Build a Chinese UTF-8 README well over 16KB to verify valid rune-boundary truncation.
	longChineseReadme := strings.Repeat("家庭软路由与自托管指南OpenWrt配置教程！", 600) // > 30KB
	if len(longChineseReadme) <= ghadapter.DefaultMaxReadmeBytes {
		t.Fatalf("test fixture readme should exceed 16KB")
	}

	const pat = "ghp_test_secret_token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+pat {
			http.Error(w, "bad credentials", http.StatusUnauthorized)
			return
		}
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(req.Query, "lists(first: 100"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"viewer": map[string]any{
						"lists": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes": []map[string]any{
								{
									"id":   "UL_list1",
									"name": "Self-Hosted",
									"items": map[string]any{
										"pageInfo": map[string]any{"hasNextPage": true, "endCursor": "item_c1"},
										"nodes":    []map[string]any{{"id": "R_repo1"}},
									},
								},
								{
									"id":   "UL_list2",
									"name": "Go Tools",
									"items": map[string]any{
										"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
										"nodes":    []map[string]any{{"id": "R_repo1"}},
									},
								},
							},
						},
					},
				},
			})

		case strings.Contains(req.Query, "node(id: $listId)"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"node": map[string]any{
						"items": map[string]any{
							"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
							"nodes":    []map[string]any{{"id": "R_repo2"}},
						},
					},
				},
			})

		case strings.Contains(req.Query, "starredRepositories"):
			cursor, _ := req.Variables["cursor"].(string)
			if cursor == "" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"viewer": map[string]any{
							"starredRepositories": map[string]any{
								"totalCount": 2,
								"pageInfo":   map[string]any{"hasNextPage": true, "endCursor": "star_c1"},
								"edges": []map[string]any{
									{
										"starredAt": "2026-01-10T12:00:00Z",
										"node": map[string]any{
											"id":                "R_repo1",
											"nameWithOwner":     "ogas1024/markhub",
											"url":               "https://github.com/ogas1024/markhub",
											"description":       "Personal bookmark library for AI agents",
											"stargazerCount":    256,
											"isArchived":        false,
											"isFork":            false,
											"pushedAt":          "2026-12-20T00:00:00Z",
											"openGraphImageUrl": "https://opengraph.githubassets.com/1/ogas1024/markhub",
											"owner":             map[string]any{"login": "ogas1024", "avatarUrl": "https://avatars.githubusercontent.com/u/1"},
											"primaryLanguage":   map[string]any{"name": "Go"},
											"repositoryTopics": map[string]any{
												"nodes": []map[string]any{
													{"topic": map[string]any{"name": "bookmarks"}},
													{"topic": map[string]any{"name": "sqlite"}},
												},
											},
											"readmeUpper": map[string]any{
												"text":     longChineseReadme,
												"byteSize": len(longChineseReadme),
												"isBinary": false,
											},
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
							"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
							"edges": []map[string]any{
								{
									"starredAt": "2025-11-05T08:30:00Z",
									"node": map[string]any{
										"id":             "R_repo2",
										"nameWithOwner":  "example/legacy-tool",
										"url":            "https://github.com/example/legacy-tool",
										"description":    "Archived utility",
										"stargazerCount": 42,
										"isArchived":     true,
										"owner":          map[string]any{"login": "example", "avatarUrl": "https://avatars.githubusercontent.com/u/2"},
										"readmeLower": map[string]any{
											"text":     "# Lowercase readme fallback",
											"byteSize": 27,
											"isBinary": false,
										},
									},
								},
							},
						},
					},
				},
			})
		default:
			http.Error(w, "unexpected query", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	adapter := ghadapter.New(ghadapter.Options{
		HTTP:     proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true}),
		Endpoint: srv.URL,
		PageSize: 1,
	})

	var pagesSeen int
	entries, err := adapter.FetchStars(context.Background(), pat, domain.GitHubFetchOptions{
		IncludeReadme: true,
		IncludeLists:  true,
	}, func(_, _ int64) {
		pagesSeen++
	})
	if err != nil {
		t.Fatalf("FetchStars: %v", err)
	}
	if pagesSeen != 2 {
		t.Fatalf("expected 2 progress updates, got %d", pagesSeen)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 repos, got %d", len(entries))
	}

	r1 := entries[0]
	if r1.ExternalID != "R_repo1" {
		t.Fatalf("ExternalID = %q, want R_repo1", r1.ExternalID)
	}
	if r1.Keywords != "bookmarks sqlite" {
		t.Fatalf("Keywords = %q, want 'bookmarks sqlite'", r1.Keywords)
	}
	if !slices.Contains(r1.GroupNames, "Self-Hosted") || !slices.Contains(r1.GroupNames, "Go Tools") {
		t.Fatalf("expected both Star Lists in GroupNames, got %v", r1.GroupNames)
	}
	readme, _ := r1.Meta["readme"].(string)
	if len(readme) == 0 || len(readme) > ghadapter.DefaultMaxReadmeBytes {
		t.Fatalf("README byte length = %d, want (0..%d]", len(readme), ghadapter.DefaultMaxReadmeBytes)
	}
	if !utf8.ValidString(readme) {
		t.Fatalf("truncated README is not valid UTF-8")
	}
	if r1.Meta["primary_language"] != "Go" || r1.Meta["stars"] != int64(256) {
		t.Fatalf("unexpected repo1 meta: %+v", r1.Meta)
	}

	r2 := entries[1]
	if !slices.Equal(r2.GroupNames, []string{"Self-Hosted"}) {
		t.Fatalf("expected paginated list item R_repo2 in Self-Hosted, got %v", r2.GroupNames)
	}
	if r2.Meta["archived"] != true {
		t.Fatalf("expected archived=true on repo2, got %+v", r2.Meta)
	}
	if r2.Meta["readme"] != "# Lowercase readme fallback" {
		t.Fatalf("expected readmeLower fallback, got %+v", r2.Meta["readme"])
	}
	if r2.ThumbnailSourceURL != "https://avatars.githubusercontent.com/u/2" {
		t.Fatalf("expected avatar fallback when openGraphImageUrl is empty, got %q", r2.ThumbnailSourceURL)
	}
}

func TestFetchStars_ProxyFirstDirectFallback(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"viewer": map[string]any{
					"starredRepositories": map[string]any{
						"totalCount": 1,
						"pageInfo":   map[string]any{"hasNextPage": false, "endCursor": ""},
						"edges": []map[string]any{
							{
								"starredAt": "2026-02-01T00:00:00Z",
								"node": map[string]any{
									"id":            "R_fallback",
									"nameWithOwner": "org/direct-fallback",
									"url":           "https://github.com/org/direct-fallback",
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	// Point github scope at a closed local proxy port so proxy fails and DoWithFallback falls back to direct!
	deadProxy := httptest.NewServer(http.NotFoundHandler())
	deadProxyURL := deadProxy.URL
	deadProxy.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{
		AllowPrivateTargets: true,
		StaticConfig: &domain.ProxyConfig{
			Scopes: map[string]string{
				string(domain.ScopeGitHub): deadProxyURL,
			},
		},
	})
	defer httpClient.CloseIdleConnections()

	adapter := ghadapter.New(ghadapter.Options{
		HTTP:     httpClient,
		Endpoint: srv.URL,
	})
	entries, err := adapter.FetchStars(context.Background(), "ghp_valid", domain.GitHubFetchOptions{
		IncludeReadme: false,
		IncludeLists:  false,
	}, nil)
	if err != nil {
		t.Fatalf("expected direct fallback to succeed when proxy is unreachable, got %v", err)
	}
	if len(entries) != 1 || entries[0].ExternalID != "R_fallback" {
		t.Fatalf("unexpected fallback entries: %+v", entries)
	}
}

func TestFetchStars_UnauthorizedPermanentAndListsDegradeGracefully(t *testing.T) {
	t.Parallel()

	unauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Bad credentials", http.StatusUnauthorized)
	}))
	defer unauthSrv.Close()

	unauthAdapter := ghadapter.New(ghadapter.Options{
		HTTP:     proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true}),
		Endpoint: unauthSrv.URL,
	})
	_, err := unauthAdapter.FetchStars(context.Background(), "bad-pat", domain.GitHubFetchOptions{IncludeLists: true}, nil)
	if !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected domain.ErrPermanent on 401, got %v", err)
	}

	// Simulate GraphQL error on viewer.lists (e.g. token missing lists scope) while starredRepositories succeeds.
	partialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.Query, "lists(first: 100") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errors": []map[string]any{{"message": "Field 'lists' doesn't exist on type 'User'"}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"viewer": map[string]any{
					"starredRepositories": map[string]any{
						"totalCount": 1,
						"pageInfo":   map[string]any{"hasNextPage": false},
						"edges": []map[string]any{
							{
								"starredAt": "2026-03-01T00:00:00Z",
								"node": map[string]any{
									"id":            "R_only_stars",
									"nameWithOwner": "org/still-works",
									"url":           "https://github.com/org/still-works",
								},
							},
						},
					},
				},
			},
		})
	}))
	defer partialSrv.Close()

	partialAdapter := ghadapter.New(ghadapter.Options{
		HTTP:     proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true}),
		Endpoint: partialSrv.URL,
	})
	entries, err := partialAdapter.FetchStars(context.Background(), "pat", domain.GitHubFetchOptions{
		IncludeLists:  true,
		IncludeReadme: false,
	}, nil)
	if err != nil {
		t.Fatalf("expected graceful degradation when lists field fails, got %v", err)
	}
	if len(entries) != 1 || entries[0].ExternalID != "R_only_stars" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}
