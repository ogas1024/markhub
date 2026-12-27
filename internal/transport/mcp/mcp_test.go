package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	mcptransport "github.com/ogas1024/markhub/internal/transport/mcp"
)

type mcpTestEnv struct {
	server     *httptest.Server
	auth       *core.Auth
	lib        *core.Library
	structSvc  *core.Structure
	adminP     domain.Principal
	cookies    []*http.Cookie
	roToken    string
	rwToken    string
	roTokenID  string
	folder     domain.Folder
	item1      domain.Item
	item2      domain.Item
	draftTagID string
}

func setupMCPTestEnv(t *testing.T, publicURL string) *mcpTestEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "s4b_mcp.db"))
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
	mcpHandler := mcptransport.NewHTTPHandler(auth, lib, structSvc, mcptransport.HTTPOptions{
		PublicURL:  publicURL,
		TrustProxy: true,
		Version:    "0.1.0-test",
	})
	srv := httpapi.NewServer(auth, lib, httpapi.Config{
		TrustProxy: true,
		Structure:  structSvc,
		MCPHandler: mcpHandler,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// Log in via Web Session to verify session cookies cannot access /mcp.
	loginBody, _ := json.Marshal(map[string]string{"username": "ogas", "password": "super-secret-password"})
	resp, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed: err=%v status=%v", err, resp)
	}
	cookies := resp.Cookies()
	_ = resp.Body.Close()

	adminP := domain.Principal{Method: domain.AuthMethodSession, Actor: "ogas"}
	roCreated, err := auth.CreateAPIToken(ctx, adminP, "mcp-ro", domain.ScopeReadOnly)
	if err != nil {
		t.Fatalf("CreateAPIToken ro: %v", err)
	}
	rwCreated, err := auth.CreateAPIToken(ctx, adminP, "mcp-rw", domain.ScopeReadWrite)
	if err != nil {
		t.Fatalf("CreateAPIToken rw: %v", err)
	}

	folder, err := lib.CreateFolder(ctx, adminP, core.CreateFolderInput{Name: "待整理"})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}

	it1, err := lib.CreateItem(ctx, adminP, core.CreateItemInput{
		URL:            "https://github.com/openwrt/openwrt",
		Title:          "OpenWrt",
		Note:           "Initial router note",
		FolderID:       &folder.ID,
		TagNames:       []string{"raw-router"},
		MetaJSON:       `{"language":"C","stars":21000,"readme":"OpenWrt embedded Linux for home soft routers and gateways."}`,
		CaptureChannel: domain.ChannelImport,
	})
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}

	it2, err := lib.CreateItem(ctx, adminP, core.CreateItemInput{
		URL:            "https://www.bilibili.com/video/BV1Q5411W7bH",
		Title:          "软路由配置教程",
		Note:           "分 P2 讲解旁路由 DNS",
		TagNames:       []string{"raw-router", "temp-video"},
		CaptureChannel: domain.ChannelWeb,
	})
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}

	return &mcpTestEnv{
		server:     ts,
		auth:       auth,
		lib:        lib,
		structSvc:  structSvc,
		adminP:     adminP,
		cookies:    cookies,
		roToken:    roCreated.RawToken,
		rwToken:    rwCreated.RawToken,
		roTokenID:  roCreated.Token.ID,
		folder:     folder,
		item1:      it1.Item,
		item2:      it2.Item,
		draftTagID: it1.Item.Tags[0].ID,
	}
}

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
	host  string
}

func (b *bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if b.token != "" {
		clone.Header.Set("Authorization", "Bearer "+b.token)
	}
	if b.host != "" {
		clone.Host = b.host
	}
	base := b.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func connectStreamableMCP(t *testing.T, endpoint, token, customHost string) *sdkmcp.ClientSession {
	t.Helper()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-agent", Version: "1.0.0"}, nil)
	httpClient := &http.Client{
		Transport: &bearerRoundTripper{
			token: token,
			host:  customHost,
		},
	}
	session, err := client.Connect(context.Background(), &sdkmcp.StreamableClientTransport{
		Endpoint:   endpoint,
		HTTPClient: httpClient,
	}, nil)
	if err != nil {
		t.Fatalf("Connect StreamableHTTP MCP (%s): %v", endpoint, err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func connectStdioBridgeMCP(t *testing.T, serverURL, token string) *sdkmcp.ClientSession {
	t.Helper()

	// Wire an in-process io.Pipe pair simulating stdin/stdout for `markhub mcp --stdio`
	// bridging transparently to the remote Streamable HTTP /mcp endpoint.
	c2sReader, c2sWriter := io.Pipe()
	s2cReader, s2cWriter := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	bridgeDone := make(chan error, 1)
	go func() {
		bridgeDone <- mcptransport.BridgeTransports(ctx, &sdkmcp.IOTransport{
			Reader: c2sReader,
			Writer: s2cWriter,
		}, mcptransport.BridgeConfig{
			BaseURL:   serverURL,
			Token:     token,
			UserAgent: "markhub-mcp-stdio/test",
		})
	}()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-stdio-agent", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.IOTransport{
		Reader: s2cReader,
		Writer: c2sWriter,
	}, nil)
	if err != nil {
		cancel()
		_ = c2sWriter.Close()
		_ = s2cReader.Close()
		bridgeErr := <-bridgeDone
		t.Fatalf("Connect stdio bridge MCP: %v (bridgeErr=%v)", err, bridgeErr)
	}
	t.Cleanup(func() {
		_ = session.Close()
		cancel()
		_ = c2sWriter.Close()
		_ = s2cReader.Close()
		if runErr := <-bridgeDone; runErr != nil && ctx.Err() == nil {
			t.Errorf("stdio bridge exited unexpectedly: %v", runErr)
		}
	})
	return session
}

func decodeStructured[T any](t *testing.T, res *sdkmcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("expected tool success, got tool error: %s", extractResultText(res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal StructuredContent: %v", err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal StructuredContent into %T: %v (raw=%s)", out, err, string(raw))
	}
	return out
}

func extractResultText(res *sdkmcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdkmcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func TestStreamableHTTPMCPAuthAndReverseProxyHost(t *testing.T) {
	t.Parallel()
	env := setupMCPTestEnv(t, "https://markhub.example.com")
	mcpURL := env.server.URL + "/mcp"

	postMCP := func(headers map[string]string, cookies []*http.Cookie) *http.Response {
		body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}`
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, mcpURL, strings.NewReader(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		return resp
	}

	// 1. Anonymous request -> 401 Unauthorized (A01).
	r := postMCP(nil, nil)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous /mcp: got %d, want 401", r.StatusCode)
	}

	// 2. Web Session Cookie without Bearer Token -> 401 Unauthorized (/mcp requires Bearer Token).
	r = postMCP(nil, env.cookies)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("cookie-only /mcp: got %d, want 401", r.StatusCode)
	}

	// 3. Invalid Bearer Token -> 401 Unauthorized.
	r = postMCP(map[string]string{"Authorization": "Bearer mh_invalid_token"}, nil)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid bearer /mcp: got %d, want 401", r.StatusCode)
	}

	// 4. Reverse-proxied public Host header over 127.0.0.1 succeeds (no 403 DNS rebinding false positive).
	session := connectStreamableMCP(t, mcpURL, env.roToken, "markhub.example.com")
	toolsRes, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools via reverse-proxy Host: %v", err)
	}
	if len(toolsRes.Tools) != 13 {
		t.Fatalf("expected 13 MCP tools (10 §6.3 entries), got %d", len(toolsRes.Tools))
	}

	// 5. Revoking the token takes effect IMMEDIATELY on stateless /mcp!
	if err := env.auth.RevokeAPIToken(context.Background(), env.adminP, env.roTokenID); err != nil {
		t.Fatalf("RevokeAPIToken: %v", err)
	}
	r = postMCP(map[string]string{"Authorization": "Bearer " + env.roToken}, nil)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token /mcp: got %d, want 401", r.StatusCode)
	}
}

func TestStreamableHTTPMCPConcurrentPrincipalIsolation(t *testing.T) {
	t.Parallel()
	env := setupMCPTestEnv(t, "")
	mcpURL := env.server.URL + "/mcp"

	roSess := connectStreamableMCP(t, mcpURL, env.roToken, "")
	rwSess := connectStreamableMCP(t, mcpURL, env.rwToken, "")

	const workers = 6
	errCh := make(chan error, workers*2)

	for i := range workers {
		go func(idx int) {
			res, err := roSess.CallTool(context.Background(), &sdkmcp.CallToolParams{
				Name:      "update_guide",
				Arguments: map[string]any{"markdown": fmt.Sprintf("# ro attempt %d", idx)},
			})
			if err != nil {
				errCh <- fmt.Errorf("ro worker %d protocol error: %w", idx, err)
				return
			}
			if !res.IsError || !strings.Contains(strings.ToLower(extractResultText(res)), "forbidden") {
				errCh <- fmt.Errorf("ro worker %d was NOT rejected: isError=%v text=%q", idx, res.IsError, extractResultText(res))
				return
			}
			errCh <- nil
		}(i)

		go func(idx int) {
			res, err := rwSess.CallTool(context.Background(), &sdkmcp.CallToolParams{
				Name:      "update_guide",
				Arguments: map[string]any{"markdown": fmt.Sprintf("# rw update %d", idx)},
			})
			if err != nil {
				errCh <- fmt.Errorf("rw worker %d protocol error: %w", idx, err)
				return
			}
			if res.IsError {
				errCh <- fmt.Errorf("rw worker %d unexpectedly failed: %s", idx, extractResultText(res))
				return
			}
			errCh <- nil
		}(i)
	}

	for range workers * 2 {
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
	}

	// Verify list_draft_tags with sample_limit=0 omits sample_items and default sample_limit populates samples.
	zeroRes, err := roSess.CallTool(context.Background(), &sdkmcp.CallToolParams{
		Name:      "list_draft_tags",
		Arguments: map[string]any{"sample_limit": 0},
	})
	if err != nil {
		t.Fatalf("list_draft_tags sample_limit=0: %v", err)
	}
	zeroOut := decodeStructured[mcptransport.ListDraftTagsOutput](t, zeroRes)
	for _, dt := range zeroOut.DraftTags {
		if len(dt.SampleItems) != 0 {
			t.Fatalf("expected 0 samples when sample_limit=0, got %+v", dt)
		}
	}

	defRes, err := roSess.CallTool(context.Background(), &sdkmcp.CallToolParams{
		Name:      "list_draft_tags",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("list_draft_tags default: %v", err)
	}
	defOut := decodeStructured[mcptransport.ListDraftTagsOutput](t, defRes)
	var sawSamples bool
	for _, dt := range defOut.DraftTags {
		if len(dt.SampleItems) > 0 {
			sawSamples = true
		}
	}
	if !sawSamples {
		t.Fatalf("expected default sample_limit to populate sample_items, got %+v", defOut)
	}
}

func TestStdioBridgeConfigAndAuthFailure(t *testing.T) {
	t.Parallel()
	env := setupMCPTestEnv(t, "https://markhub.example.com")

	// Endpoint resolution handles both root URL and explicit /mcp URL.
	if got, err := mcptransport.ResolveEndpoint("https://markhub.example.com/"); err != nil || got != "https://markhub.example.com/mcp" {
		t.Fatalf("ResolveEndpoint root: got %q err=%v", got, err)
	}
	if got, err := mcptransport.ResolveEndpoint("https://markhub.example.com/mcp"); err != nil || got != "https://markhub.example.com/mcp" {
		t.Fatalf("ResolveEndpoint /mcp: got %q err=%v", got, err)
	}
	if _, err := mcptransport.ResolveEndpoint("ftp://invalid"); err == nil {
		t.Fatal("expected error for non-http URL")
	}

	// Missing URL or token fails fast before blocking on stdio.
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	defer func() {
		_ = c2sR.Close()
		_ = c2sW.Close()
		_ = s2cR.Close()
		_ = s2cW.Close()
	}()
	if err := mcptransport.BridgeTransports(context.Background(), &sdkmcp.IOTransport{Reader: c2sR, Writer: s2cW}, mcptransport.BridgeConfig{BaseURL: env.server.URL}); err == nil {
		t.Fatal("expected error when token is missing")
	}

	// Invalid Bearer token surfaces failure promptly instead of hanging.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bridgeErrCh := make(chan error, 1)
	go func() {
		bridgeErrCh <- mcptransport.BridgeTransports(ctx, &sdkmcp.IOTransport{
			Reader: c2sR,
			Writer: s2cW,
		}, mcptransport.BridgeConfig{
			BaseURL: env.server.URL,
			Token:   "mh_invalid_token",
		})
	}()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "bad-token-agent", Version: "1.0.0"}, nil)
	if _, err := client.Connect(ctx, &sdkmcp.IOTransport{Reader: s2cR, Writer: c2sW}, nil); err == nil {
		t.Fatal("expected stdio bridge connect to fail with invalid token")
	}
	_ = c2sW.Close()
	if err := <-bridgeErrCh; err == nil || !strings.Contains(strings.ToLower(err.Error()), "unauthorized") {
		t.Fatalf("expected bridge to report Unauthorized auth failure, got %v", err)
	}
}

func TestMCPEndToEndBothTransports(t *testing.T) {
	t.Parallel()

	expectedTools := []string{
		"get_guide",
		"update_guide",
		"export_library_digest",
		"export_structure_yaml",
		"search_items",
		"get_item_detail",
		"update_item_title",
		"list_draft_tags",
		"propose_structure_plan",
		"apply_plan",
		"list_snapshots",
		"restore_snapshot",
		"batch_update_items",
	}
	slices.Sort(expectedTools)

	modes := []struct {
		name      string
		publicURL string
		connect   func(t *testing.T, env *mcpTestEnv, token string) *sdkmcp.ClientSession
	}{
		{
			name:      "streamable_http",
			publicURL: "https://markhub.example.com",
			connect: func(t *testing.T, env *mcpTestEnv, token string) *sdkmcp.ClientSession {
				return connectStreamableMCP(t, env.server.URL+"/mcp", token, "markhub.example.com")
			},
		},
		{
			name:      "stdio_remote_bridge",
			publicURL: "",
			connect: func(t *testing.T, env *mcpTestEnv, token string) *sdkmcp.ClientSession {
				return connectStdioBridgeMCP(t, env.server.URL, token)
			},
		},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			env := setupMCPTestEnv(t, mode.publicURL)

			roSess := mode.connect(t, env, env.roToken)
			rwSess := mode.connect(t, env, env.rwToken)

			// 1. Verify exact tool surface & ReadOnlyHint annotations.
			toolsRes, err := roSess.ListTools(ctx, nil)
			if err != nil {
				t.Fatalf("ListTools: %v", err)
			}
			gotNames := make([]string, 0, len(toolsRes.Tools))
			readOnlyByName := make(map[string]bool, len(toolsRes.Tools))
			for _, tool := range toolsRes.Tools {
				gotNames = append(gotNames, tool.Name)
				if tool.Annotations != nil {
					readOnlyByName[tool.Name] = tool.Annotations.ReadOnlyHint
				}
			}
			slices.Sort(gotNames)
			if !slices.Equal(gotNames, expectedTools) {
				t.Fatalf("tools mismatch:\ngot:  %v\nwant: %v", gotNames, expectedTools)
			}
			for _, roTool := range []string{"get_guide", "export_library_digest", "export_structure_yaml", "search_items", "get_item_detail", "list_draft_tags", "list_snapshots"} {
				if !readOnlyByName[roTool] {
					t.Fatalf("expected ReadOnlyHint=true on %s", roTool)
				}
			}
			for _, rwTool := range []string{"update_guide", "update_item_title", "propose_structure_plan", "apply_plan", "restore_snapshot", "batch_update_items"} {
				if readOnlyByName[rwTool] {
					t.Fatalf("expected ReadOnlyHint=false on %s", rwTool)
				}
			}

			// 2. RO token succeeds on ALL read tools.
			res, err := roSess.CallTool(ctx, &sdkmcp.CallToolParams{Name: "get_guide", Arguments: map[string]any{}})
			if err != nil {
				t.Fatalf("RO get_guide call err: %v", err)
			}
			_ = decodeStructured[mcptransport.GuideOutput](t, res)

			res, err = roSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "export_library_digest",
				Arguments: map[string]any{"platform": "github"},
			})
			if err != nil {
				t.Fatalf("RO export_library_digest: %v", err)
			}
			digOut := decodeStructured[mcptransport.ExportDigestOutput](t, res)
			if digOut.ItemCount != 1 || !strings.Contains(digOut.NDJSON, env.item1.ID) {
				t.Fatalf("unexpected digest output: %+v", digOut)
			}

			res, err = roSess.CallTool(ctx, &sdkmcp.CallToolParams{Name: "export_structure_yaml", Arguments: map[string]any{}})
			if err != nil {
				t.Fatalf("RO export_structure_yaml: %v", err)
			}
			expOut := decodeStructured[mcptransport.ExportStructureOutput](t, res)
			if expOut.StructureVersion <= 0 || !strings.Contains(expOut.YAML, env.folder.ID) {
				t.Fatalf("unexpected structure export: %+v", expOut)
			}

			res, err = roSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "search_items",
				Arguments: map[string]any{"query": "软路由"},
			})
			if err != nil {
				t.Fatalf("RO search_items: %v", err)
			}
			searchOut := decodeStructured[mcptransport.SearchItemsOutput](t, res)
			if searchOut.Total != 1 || len(searchOut.Items) != 1 || searchOut.Items[0].ID != env.item2.ID || len(searchOut.Items[0].Matches) == 0 {
				t.Fatalf("unexpected search_items output: %+v", searchOut)
			}

			res, err = roSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "get_item_detail",
				Arguments: map[string]any{"item_id": env.item1.ID},
			})
			if err != nil {
				t.Fatalf("RO get_item_detail: %v", err)
			}
			detailOut := decodeStructured[mcptransport.ItemDetailOutput](t, res)
			if detailOut.Item.Note != "Initial router note" || !strings.Contains(fmt.Sprint(detailOut.Item.Meta["readme"]), "OpenWrt") {
				t.Fatalf("unexpected get_item_detail output: %+v", detailOut)
			}

			res, err = roSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "list_draft_tags",
				Arguments: map[string]any{"sample_limit": 2},
			})
			if err != nil {
				t.Fatalf("RO list_draft_tags: %v", err)
			}
			draftOut := decodeStructured[mcptransport.ListDraftTagsOutput](t, res)
			if draftOut.Stats.DraftCount != 2 || len(draftOut.DraftTags) != 2 {
				t.Fatalf("unexpected list_draft_tags output: %+v", draftOut)
			}
			var foundRawRouter bool
			for _, dt := range draftOut.DraftTags {
				if dt.Name == "raw-router" {
					foundRawRouter = true
					if dt.TotalItemCount != 2 || len(dt.SampleItems) != 2 {
						t.Fatalf("expected raw-router count=2 and 2 sample_items, got %+v", dt)
					}
				}
			}
			if !foundRawRouter {
				t.Fatalf("missing raw-router in draft tags: %+v", draftOut.DraftTags)
			}

			res, err = roSess.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list_snapshots", Arguments: map[string]any{}})
			if err != nil {
				t.Fatalf("RO list_snapshots: %v", err)
			}
			_ = decodeStructured[mcptransport.ListSnapshotsOutput](t, res)

			// 3. RO token is STRICTLY REJECTED on ALL 6 write tools!
			roWriteAttempts := []struct {
				name string
				args map[string]any
			}{
				{"update_guide", map[string]any{"markdown": "# forbidden"}},
				{"update_item_title", map[string]any{"item_id": env.item1.ID, "title": "Forbidden Title"}},
				{"propose_structure_plan", map[string]any{"yaml": expOut.YAML}},
				{"apply_plan", map[string]any{"plan_id": "pln_nonexistent"}},
				{"restore_snapshot", map[string]any{"snapshot_id": "snp_nonexistent"}},
				{"batch_update_items", map[string]any{"item_ids": []string{env.item1.ID}, "move_to_inbox": true}},
			}
			for _, attempt := range roWriteAttempts {
				r, err := roSess.CallTool(ctx, &sdkmcp.CallToolParams{Name: attempt.name, Arguments: attempt.args})
				if err != nil {
					t.Fatalf("RO %s returned protocol error instead of tool error: %v", attempt.name, err)
				}
				if !r.IsError || !strings.Contains(strings.ToLower(extractResultText(r)), "forbidden") {
					t.Fatalf("RO %s MUST be rejected with forbidden tool error; got IsError=%v text=%q", attempt.name, r.IsError, extractResultText(r))
				}
			}

			// 4. RW token updates Guide and verifies readback.
			res, err = rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "update_guide",
				Arguments: map[string]any{"markdown": "# Rules v1\nUse tech/* namespace."},
			})
			if err != nil {
				t.Fatalf("RW update_guide: %v", err)
			}
			gOut := decodeStructured[mcptransport.GuideOutput](t, res)
			if !strings.Contains(gOut.Markdown, "# Rules v1") {
				t.Fatalf("unexpected guide output: %+v", gOut)
			}

			// 5. A06 safety guardrails: RW token CANNOT overwrite Note or delete Items via YAML or batch_update_items!
			evilYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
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
`, expOut.StructureVersion, env.folder.ID, env.draftTagID, env.item1.ID, env.folder.ID)
			evilPlanRes, err := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "propose_structure_plan",
				Arguments: map[string]any{"yaml": evilYAML},
			})
			if err != nil {
				t.Fatalf("evil propose_structure_plan protocol err: %v", err)
			}
			if !evilPlanRes.IsError {
				t.Fatalf("A06 FAILURE: propose_structure_plan allowed note field in YAML!")
			}

			for _, badField := range []map[string]any{
				{"item_ids": []string{env.item1.ID}, "move_to_inbox": true, "note": "overwrite"},
				{"item_ids": []string{env.item1.ID}, "delete": true},
			} {
				badBatchRes, callErr := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
					Name:      "batch_update_items",
					Arguments: badField,
				})
				// Either schema validation returns a protocol error OR tool handler returns IsError=true; BOTH reject the call.
				if callErr == nil && !badBatchRes.IsError {
					t.Fatalf("A06 FAILURE: batch_update_items accepted forbidden field %v", badField)
				}
			}

			// 6. Full A06 + A07 refactoring cycle via MCP: propose -> apply -> edit Note -> list_snapshots -> restore_snapshot!
			validYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "MCP 重构：建立家庭网络目录并升格软路由标签"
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
  %s:
    folder: new:home-net
    tags: [tech/soft-router]
`, expOut.StructureVersion, env.folder.ID, env.draftTagID, env.item1.ID, env.item2.ID)

			propRes, err := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "propose_structure_plan",
				Arguments: map[string]any{"yaml": validYAML},
			})
			if err != nil {
				t.Fatalf("RW propose_structure_plan: %v", err)
			}
			propOut := decodeStructured[mcptransport.ProposePlanOutput](t, propRes)
			expectedBaseURL := mode.publicURL
			if expectedBaseURL == "" {
				expectedBaseURL = env.server.URL
			}
			wantPreviewURL := expectedBaseURL + "/plans/" + propOut.PlanID
			if propOut.PreviewPath != "/plans/"+propOut.PlanID || propOut.PreviewURL != wantPreviewURL {
				t.Fatalf("unexpected preview URLs: path=%q url=%q want=%q", propOut.PreviewPath, propOut.PreviewURL, wantPreviewURL)
			}
			if propOut.Summary.FoldersCreated != 1 || propOut.Summary.TagsPromoted != 1 || propOut.Summary.ItemsMoved != 2 {
				t.Fatalf("unexpected plan summary: %+v", propOut.Summary)
			}
			if !strings.Contains(extractResultText(propRes), wantPreviewURL) {
				t.Fatalf("expected Web preview URL in TextContent summary, got:\n%s", extractResultText(propRes))
			}

			// Apply plan!
			applyRes, err := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "apply_plan",
				Arguments: map[string]any{"plan_id": propOut.PlanID},
			})
			if err != nil {
				t.Fatalf("RW apply_plan: %v", err)
			}
			applyOut := decodeStructured[mcptransport.ApplyPlanOutput](t, applyRes)
			if applyOut.Status != "applied" || applyOut.SnapshotID == "" || applyOut.SnapshotTrigger != "plan_apply" {
				t.Fatalf("unexpected apply_plan output: %+v", applyOut)
			}

			// Edit Item Note AFTER refactor to prove A07!
			newNote := "Post-refactor personal insight via " + mode.name
			if _, err := env.lib.UpdateItem(ctx, env.adminP, env.item1.ID, core.UpdateItemInput{
				Note: &newNote,
			}); err != nil {
				t.Fatalf("UpdateItem note: %v", err)
			}

			// List snapshots via MCP and verify plan_apply snapshot appears.
			snapsRes, err := roSess.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list_snapshots", Arguments: map[string]any{}})
			if err != nil {
				t.Fatalf("RO list_snapshots: %v", err)
			}
			snapsOut := decodeStructured[mcptransport.ListSnapshotsOutput](t, snapsRes)
			if snapsOut.Total != 1 || snapsOut.Snapshots[0].ID != applyOut.SnapshotID {
				t.Fatalf("unexpected list_snapshots: %+v", snapsOut)
			}

			// Restore snapshot via MCP!
			restoreRes, err := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name: "restore_snapshot",
				Arguments: map[string]any{
					"snapshot_id":   applyOut.SnapshotID,
					"restore_guide": true,
				},
			})
			if err != nil {
				t.Fatalf("RW restore_snapshot: %v", err)
			}
			restoreOut := decodeStructured[mcptransport.RestoreSnapshotOutput](t, restoreRes)
			if restoreOut.RestoredSnapshotID != applyOut.SnapshotID || restoreOut.PreRollbackSnapshotID == "" || !restoreOut.GuideRestored {
				t.Fatalf("unexpected restore_snapshot output: %+v", restoreOut)
			}

			// Verify A07 via get_item_detail: original folder + draft tag restored AND newNote preserved!
			afterRes, err := roSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "get_item_detail",
				Arguments: map[string]any{"item_id": env.item1.ID},
			})
			if err != nil {
				t.Fatalf("get_item_detail after rollback: %v", err)
			}
			afterDetail := decodeStructured[mcptransport.ItemDetailOutput](t, afterRes)
			if afterDetail.Item.FolderName != "待整理" {
				t.Fatalf("expected folder rolled back to 待整理, got %q", afterDetail.Item.FolderName)
			}
			if len(afterDetail.Item.Tags) != 1 || afterDetail.Item.Tags[0].Name != "raw-router" || afterDetail.Item.Tags[0].Status != "draft" {
				t.Fatalf("expected draft tag raw-router restored, got %+v", afterDetail.Item.Tags)
			}
			if afterDetail.Item.Note != newNote {
				t.Fatalf("A07 FAILURE (%s): post-refactor Note lost! got=%q want=%q", mode.name, afterDetail.Item.Note, newNote)
			}

			// 7. Lightweight batch_update_items dry_run + real mutation.
			dryBatchRes, err := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name: "batch_update_items",
				Arguments: map[string]any{
					"item_ids":          []string{env.item1.ID},
					"move_to_inbox":     true,
					"add_tags":          []string{"quick-draft"},
					"create_draft_tags": true,
					"dry_run":           true,
				},
			})
			if err != nil {
				t.Fatalf("RW batch_update_items dry_run: %v", err)
			}
			dryBatchOut := decodeStructured[mcptransport.BatchUpdateOutput](t, dryBatchRes)
			if !dryBatchOut.DryRun || dryBatchOut.ItemsMoved != 1 || dryBatchOut.ItemsRetagged != 1 {
				t.Fatalf("unexpected dry_run batch output: %+v", dryBatchOut)
			}

			realBatchRes, err := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name: "batch_update_items",
				Arguments: map[string]any{
					"item_ids":          []string{env.item1.ID},
					"move_to_inbox":     true,
					"add_tags":          []string{"quick-draft"},
					"create_draft_tags": true,
					"dry_run":           false,
				},
			})
			if err != nil {
				t.Fatalf("RW batch_update_items apply: %v", err)
			}
			realBatchOut := decodeStructured[mcptransport.BatchUpdateOutput](t, realBatchRes)
			if realBatchOut.DryRun || realBatchOut.ItemsMoved != 1 || !slices.Contains(realBatchOut.CreatedDraftTags, "quick-draft") {
				t.Fatalf("unexpected real batch output: %+v", realBatchOut)
			}

			// Verify batch update moved item1 to Inbox, added quick-draft, and NEVER touched Note!
			finalDetailRes, err := roSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "get_item_detail",
				Arguments: map[string]any{"item_id": env.item1.ID},
			})
			if err != nil {
				t.Fatalf("get_item_detail after batch: %v", err)
			}
			finalDetail := decodeStructured[mcptransport.ItemDetailOutput](t, finalDetailRes)
			if finalDetail.Item.FolderID != nil || finalDetail.Item.Note != newNote {
				t.Fatalf("expected item1 in Inbox with preserved Note, got folder=%v note=%q", finalDetail.Item.FolderID, finalDetail.Item.Note)
			}

			// 8. Safe update_item_title: rejects forbidden fields (note/delete) and blank titles, succeeds for RW while preserving Note & OriginalTitle.
			for _, badTitleArgs := range []map[string]any{
				{"item_id": env.item1.ID, "title": "Good Title", "note": "overwrite attempt"},
				{"item_id": env.item1.ID, "title": "Good Title", "delete": true},
				{"item_id": env.item1.ID, "title": "   "},
			} {
				badRes, callErr := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
					Name:      "update_item_title",
					Arguments: badTitleArgs,
				})
				if callErr == nil && !badRes.IsError {
					t.Fatalf("update_item_title MUST reject invalid/forbidden args %v", badTitleArgs)
				}
			}

			titleRes, err := rwSess.CallTool(ctx, &sdkmcp.CallToolParams{
				Name: "update_item_title",
				Arguments: map[string]any{
					"item_id": env.item1.ID,
					"title":   "OpenWrt — Embedded Linux Router OS",
				},
			})
			if err != nil {
				t.Fatalf("RW update_item_title: %v", err)
			}
			titleOut := decodeStructured[mcptransport.ItemDetailOutput](t, titleRes)
			if titleOut.Item.Title != "OpenWrt — Embedded Linux Router OS" {
				t.Fatalf("expected updated title, got %q", titleOut.Item.Title)
			}
			if titleOut.Item.OriginalTitle != env.item1.OriginalTitle {
				t.Fatalf("expected OriginalTitle preserved (%q), got %q", env.item1.OriginalTitle, titleOut.Item.OriginalTitle)
			}
			if titleOut.Item.Note != newNote {
				t.Fatalf("SAFETY REDLINE (%s): update_item_title altered Note! got=%q want=%q", mode.name, titleOut.Item.Note, newNote)
			}
		})
	}
}
