package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

const (
	DefaultEndpoint       = "https://api.github.com/graphql"
	defaultPageSize       = 50
	defaultMaxPages       = 500
	DefaultMaxReadmeBytes = 16 * 1024 // 16 KiB truncated README
	defaultMaxRespBytes   = 16 << 20  // 16 MiB per GraphQL response
	githubUserAgent       = "MarkHub/0.1 (+https://github.com/ogas1024/markhub)"
)

// Options configures the GitHub GraphQL Stars importer adapter.
type Options struct {
	HTTP             *proxyhttp.Client
	Endpoint         string
	PageSize         int
	MaxPages         int
	MaxReadmeBytes   int
	MaxResponseBytes int64
}

// Adapter fetches GitHub starred repositories, Star Lists, and truncated READMEs via GraphQL v4.
// Outbound requests default to the configured proxy with automatic direct fallback.
type Adapter struct {
	httpClient     *proxyhttp.Client
	endpoint       string
	pageSize       int
	maxPages       int
	maxReadmeBytes int
	maxRespBytes   int64
}

// New constructs a GitHub GraphQL Adapter.
func New(opts Options) *Adapter {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	pageSize := opts.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = defaultPageSize
	}
	maxPages := opts.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	maxReadme := opts.MaxReadmeBytes
	if maxReadme <= 0 {
		maxReadme = DefaultMaxReadmeBytes
	}
	maxResp := opts.MaxResponseBytes
	if maxResp <= 0 {
		maxResp = defaultMaxRespBytes
	}
	return &Adapter{
		httpClient:     opts.HTTP,
		endpoint:       endpoint,
		pageSize:       pageSize,
		maxPages:       maxPages,
		maxReadmeBytes: maxReadme,
		maxRespBytes:   maxResp,
	}
}

type graphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

type graphQLError struct {
	Message string `json:"message"`
	Type    string `json:"type,omitempty"`
}

type graphQLPageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type listsQueryResponse struct {
	Data struct {
		Viewer struct {
			Lists struct {
				PageInfo graphQLPageInfo `json:"pageInfo"`
				Nodes    []struct {
					ID    string `json:"id"`
					Name  string `json:"name"`
					Items struct {
						PageInfo graphQLPageInfo `json:"pageInfo"`
						Nodes    []struct {
							ID string `json:"id"`
						} `json:"nodes"`
					} `json:"items"`
				} `json:"nodes"`
			} `json:"lists"`
		} `json:"viewer"`
	} `json:"data"`
	Errors []graphQLError `json:"errors,omitempty"`
}

type listItemsQueryResponse struct {
	Data struct {
		Node struct {
			Items struct {
				PageInfo graphQLPageInfo `json:"pageInfo"`
				Nodes    []struct {
					ID string `json:"id"`
				} `json:"nodes"`
			} `json:"items"`
		} `json:"node"`
	} `json:"data"`
	Errors []graphQLError `json:"errors,omitempty"`
}

type blobObject struct {
	Text     string `json:"text"`
	ByteSize int64  `json:"byteSize"`
	IsBinary bool   `json:"isBinary"`
}

type starredRepoNode struct {
	ID                       string `json:"id"`
	NameWithOwner            string `json:"nameWithOwner"`
	URL                      string `json:"url"`
	Description              string `json:"description"`
	StargazerCount           int64  `json:"stargazerCount"`
	IsArchived               bool   `json:"isArchived"`
	IsFork                   bool   `json:"isFork"`
	PushedAt                 string `json:"pushedAt"`
	HomepageURL              string `json:"homepageUrl"`
	OpenGraphImageURL        string `json:"openGraphImageUrl"`
	UsesCustomOpenGraphImage bool   `json:"usesCustomOpenGraphImage"`
	Owner                    *struct {
		Login     string `json:"login"`
		AvatarURL string `json:"avatarUrl"`
	} `json:"owner"`
	PrimaryLanguage *struct {
		Name string `json:"name"`
	} `json:"primaryLanguage"`
	RepositoryTopics struct {
		Nodes []struct {
			Topic struct {
				Name string `json:"name"`
			} `json:"topic"`
		} `json:"nodes"`
	} `json:"repositoryTopics"`
	Readme      *blobObject `json:"readme"`
	ReadmeUpper *blobObject `json:"readmeUpper"`
	ReadmeLower *blobObject `json:"readmeLower"`
	ReadmeCap   *blobObject `json:"readmeCap"`
	ReadmePlain *blobObject `json:"readmePlain"`
	ReadmeRst   *blobObject `json:"readmeRst"`
}

type starsQueryResponse struct {
	Data struct {
		Viewer struct {
			StarredRepositories struct {
				TotalCount int64           `json:"totalCount"`
				PageInfo   graphQLPageInfo `json:"pageInfo"`
				Edges      []struct {
					StarredAt string          `json:"starredAt"`
					Node      starredRepoNode `json:"node"`
				} `json:"edges"`
			} `json:"starredRepositories"`
		} `json:"viewer"`
	} `json:"data"`
	Errors []graphQLError `json:"errors,omitempty"`
}

const viewerListsQuery = `
query($cursor: String) {
  viewer {
    lists(first: 100, after: $cursor) {
      pageInfo {
        hasNextPage
        endCursor
      }
      nodes {
        id
        name
        items(first: 100) {
          pageInfo {
            hasNextPage
            endCursor
          }
          nodes {
            ... on Repository {
              id
            }
          }
        }
      }
    }
  }
}`

const listItemsPageQuery = `
query($listId: ID!, $cursor: String) {
  node(id: $listId) {
    ... on UserList {
      items(first: 100, after: $cursor) {
        pageInfo {
          hasNextPage
          endCursor
        }
        nodes {
          ... on Repository {
            id
          }
        }
      }
    }
  }
}`

const starsQueryBase = `
query($cursor: String, $pageSize: Int!) {
  viewer {
    starredRepositories(first: $pageSize, after: $cursor, orderBy: {field: STARRED_AT, direction: DESC}) {
      totalCount
      pageInfo {
        hasNextPage
        endCursor
      }
      edges {
        starredAt
        node {
          id
          nameWithOwner
          url
          description
          stargazerCount
          isArchived
          isFork
          pushedAt
          homepageUrl
          openGraphImageUrl
          usesCustomOpenGraphImage
          owner {
            login
            avatarUrl
          }
          primaryLanguage {
            name
          }
          repositoryTopics(first: 20) {
            nodes {
              topic {
                name
              }
            }
          }%s
        }
      }
    }
  }
}`

const readmeSelectionFragment = `
          readmeUpper: object(expression: "HEAD:README.md") {
            ... on Blob { text byteSize isBinary }
          }
          readmeLower: object(expression: "HEAD:readme.md") {
            ... on Blob { text byteSize isBinary }
          }
          readmeCap: object(expression: "HEAD:Readme.md") {
            ... on Blob { text byteSize isBinary }
          }
          readmePlain: object(expression: "HEAD:README") {
            ... on Blob { text byteSize isBinary }
          }
          readmeRst: object(expression: "HEAD:README.rst") {
            ... on Blob { text byteSize isBinary }
          }`

// FetchStars queries all starred repositories via GitHub GraphQL v4, optionally including
// Star Lists names and UTF-8 truncated (<=16KB) README text.
func (a *Adapter) FetchStars(ctx context.Context, token string, opts domain.GitHubFetchOptions, onProgress func(fetched, total int64)) ([]domain.ImportEntry, error) {
	if a.httpClient == nil {
		return nil, fmt.Errorf("%w: outbound http client is not configured", domain.ErrPermanent)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("%w: github personal access token is required", domain.ErrPermanent)
	}

	var listsByRepo map[string][]string
	if opts.IncludeLists {
		var err error
		listsByRepo, err = a.fetchStarLists(ctx, token)
		if err != nil {
			// Propagate HTTP/network/auth errors so bad creds fail permanently and transient errors retry;
			// degrade gracefully only on GraphQL field/schema errors (e.g. token missing lists access).
			var gqlErr *graphQLResponseError
			if !errors.As(err, &gqlErr) {
				return nil, err
			}
			listsByRepo = nil
		}
	}

	readmeFrag := ""
	if opts.IncludeReadme {
		readmeFrag = readmeSelectionFragment
	}
	query := fmt.Sprintf(starsQueryBase, readmeFrag)

	var (
		entries []domain.ImportEntry
		cursor  *string
		total   int64
	)

	for page := 0; page < a.maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		vars := map[string]any{
			"pageSize": a.pageSize,
		}
		if cursor != nil && *cursor != "" {
			vars["cursor"] = *cursor
		}

		var resp starsQueryResponse
		if err := a.doGraphQL(ctx, token, query, vars, &resp); err != nil {
			return nil, err
		}
		if len(resp.Errors) > 0 && len(resp.Data.Viewer.StarredRepositories.Edges) == 0 {
			return nil, formatGraphQLErrors("github starredRepositories", resp.Errors)
		}

		starred := resp.Data.Viewer.StarredRepositories
		if starred.TotalCount > total {
			total = starred.TotalCount
		}

		for _, edge := range starred.Edges {
			node := edge.Node
			repoURL := strings.TrimSpace(node.URL)
			if repoURL == "" {
				continue
			}
			entries = append(entries, a.mapStarredRepo(node, edge.StarredAt, listsByRepo[node.ID], opts.IncludeReadme))
		}

		if onProgress != nil {
			onProgress(int64(len(entries)), total)
		}
		if !starred.PageInfo.HasNextPage || starred.PageInfo.EndCursor == "" {
			break
		}
		next := starred.PageInfo.EndCursor
		cursor = &next
	}

	return entries, nil
}

func (a *Adapter) fetchStarLists(ctx context.Context, token string) (map[string][]string, error) {
	listsByRepo := make(map[string][]string)
	var cursor *string

	for page := 0; page < a.maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		vars := map[string]any{}
		if cursor != nil && *cursor != "" {
			vars["cursor"] = *cursor
		}

		var resp listsQueryResponse
		if err := a.doGraphQL(ctx, token, viewerListsQuery, vars, &resp); err != nil {
			return nil, err
		}
		if len(resp.Errors) > 0 && len(resp.Data.Viewer.Lists.Nodes) == 0 {
			return nil, formatGraphQLErrors("github viewer.lists", resp.Errors)
		}

		for _, list := range resp.Data.Viewer.Lists.Nodes {
			listName := strings.TrimSpace(list.Name)
			if listName == "" {
				continue
			}
			for _, repo := range list.Items.Nodes {
				appendUniqueListName(listsByRepo, repo.ID, listName)
			}
			// Paginate remaining repos inside large Star Lists (>100 repos).
			if list.Items.PageInfo.HasNextPage && list.Items.PageInfo.EndCursor != "" && list.ID != "" {
				if err := a.fetchRemainingListItems(ctx, token, list.ID, listName, list.Items.PageInfo.EndCursor, listsByRepo); err != nil {
					var gqlErr *graphQLResponseError
					if !errors.As(err, &gqlErr) {
						return nil, err
					}
				}
			}
		}

		if !resp.Data.Viewer.Lists.PageInfo.HasNextPage || resp.Data.Viewer.Lists.PageInfo.EndCursor == "" {
			break
		}
		next := resp.Data.Viewer.Lists.PageInfo.EndCursor
		cursor = &next
	}
	return listsByRepo, nil
}

func (a *Adapter) fetchRemainingListItems(ctx context.Context, token, listID, listName, startCursor string, listsByRepo map[string][]string) error {
	cursor := startCursor
	for page := 0; page < a.maxPages && cursor != ""; page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var resp listItemsQueryResponse
		if err := a.doGraphQL(ctx, token, listItemsPageQuery, map[string]any{
			"listId": listID,
			"cursor": cursor,
		}, &resp); err != nil {
			return err
		}
		if len(resp.Errors) > 0 && len(resp.Data.Node.Items.Nodes) == 0 {
			return formatGraphQLErrors("github list items", resp.Errors)
		}
		for _, repo := range resp.Data.Node.Items.Nodes {
			appendUniqueListName(listsByRepo, repo.ID, listName)
		}
		if !resp.Data.Node.Items.PageInfo.HasNextPage || resp.Data.Node.Items.PageInfo.EndCursor == "" {
			break
		}
		cursor = resp.Data.Node.Items.PageInfo.EndCursor
	}
	return nil
}

func (a *Adapter) mapStarredRepo(node starredRepoNode, starredAt string, starLists []string, includeReadme bool) domain.ImportEntry {
	topics := make([]string, 0, len(node.RepositoryTopics.Nodes))
	for _, tn := range node.RepositoryTopics.Nodes {
		if name := strings.TrimSpace(tn.Topic.Name); name != "" && !slices.Contains(topics, name) {
			topics = append(topics, name)
		}
	}

	meta := map[string]any{
		"stars":    node.StargazerCount,
		"archived": node.IsArchived,
		"is_fork":  node.IsFork,
	}
	if fullName := strings.TrimSpace(node.NameWithOwner); fullName != "" {
		meta["full_name"] = fullName
	}
	if node.Owner != nil && strings.TrimSpace(node.Owner.Login) != "" {
		meta["owner"] = strings.TrimSpace(node.Owner.Login)
	}
	if desc := strings.TrimSpace(node.Description); desc != "" {
		meta["description"] = desc
	}
	if node.PrimaryLanguage != nil && strings.TrimSpace(node.PrimaryLanguage.Name) != "" {
		meta["primary_language"] = strings.TrimSpace(node.PrimaryLanguage.Name)
	}
	if len(topics) > 0 {
		meta["topics"] = topics
	}
	if pushed := strings.TrimSpace(node.PushedAt); pushed != "" {
		meta["pushed_at"] = pushed
	}
	if homepage := strings.TrimSpace(node.HomepageURL); homepage != "" {
		meta["homepage_url"] = homepage
	}
	if len(starLists) > 0 {
		sortedLists := append([]string(nil), starLists...)
		slices.Sort(sortedLists)
		meta["star_lists"] = sortedLists
	}
	if includeReadme {
		if readme := extractReadmeText(node, a.maxReadmeBytes); readme != "" {
			meta["readme"] = readme
		}
	}

	thumb := strings.TrimSpace(node.OpenGraphImageURL)
	if thumb == "" && node.Owner != nil {
		thumb = strings.TrimSpace(node.Owner.AvatarURL)
	}

	var starredTime *time.Time
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(starredAt)); err == nil {
		u := t.UTC()
		starredTime = &u
	}

	title := strings.TrimSpace(node.NameWithOwner)
	return domain.ImportEntry{
		URL:                strings.TrimSpace(node.URL),
		Title:              title,
		OriginalTitle:      title,
		ExternalID:         strings.TrimSpace(node.ID), // Stable GraphQL node_id
		GroupNames:         starLists,
		ThumbnailSourceURL: thumb,
		Keywords:           strings.Join(topics, " "),
		Meta:               meta,
		SourceCreatedAt:    starredTime,
	}
}

func (a *Adapter) doGraphQL(ctx context.Context, token, query string, variables map[string]any, out any) error {
	payload, err := json.Marshal(graphQLRequest{
		Query:     query,
		Variables: variables,
	})
	if err != nil {
		return fmt.Errorf("marshal github graphql request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build github graphql request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", githubUserAgent)

	// Default via configured outbound proxy; automatically fall back to direct if proxy fails.
	resp, err := a.httpClient.DoWithFallback(ctx, domain.ScopeGitHub, req, true)
	if err != nil {
		return fmt.Errorf("github graphql request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := proxyhttp.ReadBodyLimited(resp.Body, a.maxRespBytes)
	if err != nil {
		return fmt.Errorf("read github graphql response: %w", err)
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%w: github API unauthorized (HTTP 401): check personal access token", domain.ErrPermanent)
	case resp.StatusCode == http.StatusForbidden:
		// Distinguish rate-limit 403 (retryable) from bad credentials / missing scopes (permanent).
		if strings.EqualFold(resp.Header.Get("X-RateLimit-Remaining"), "0") || strings.Contains(strings.ToLower(string(body)), "rate limit") {
			return fmt.Errorf("github API rate limited (HTTP 403)")
		}
		return fmt.Errorf("%w: github API forbidden (HTTP 403)", domain.ErrPermanent)
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("github API temporary error (HTTP %d)", resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("%w: github API error (HTTP %d)", domain.ErrPermanent, resp.StatusCode)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode github graphql response: %w", err)
	}
	return nil
}

func extractReadmeText(node starredRepoNode, maxBytes int) string {
	candidates := []*blobObject{
		node.ReadmeUpper,
		node.ReadmeLower,
		node.ReadmeCap,
		node.ReadmePlain,
		node.ReadmeRst,
		node.Readme,
	}
	for _, c := range candidates {
		if c == nil || c.IsBinary {
			continue
		}
		txt := strings.TrimSpace(c.Text)
		if txt == "" {
			continue
		}
		return TruncateUTF8Bytes(txt, maxBytes)
	}
	return ""
}

// TruncateUTF8Bytes truncates s to at most maxBytes without splitting multi-byte UTF-8 runes.
func TruncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut])
}

func appendUniqueListName(m map[string][]string, repoID, listName string) {
	repoID = strings.TrimSpace(repoID)
	if repoID == "" || listName == "" {
		return
	}
	if slices.Contains(m[repoID], listName) {
		return
	}
	m[repoID] = append(m[repoID], listName)
}

type graphQLResponseError struct {
	prefix string
	detail string
}

func (e *graphQLResponseError) Error() string {
	return fmt.Sprintf("%s: %s", e.prefix, e.detail)
}

func formatGraphQLErrors(prefix string, errs []graphQLError) error {
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		if m := strings.TrimSpace(e.Message); m != "" {
			msgs = append(msgs, m)
		}
	}
	if len(msgs) == 0 {
		return &graphQLResponseError{prefix: prefix, detail: "unknown graphql error"}
	}
	return &graphQLResponseError{prefix: prefix, detail: strings.Join(msgs, "; ")}
}
