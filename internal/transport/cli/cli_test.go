package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/cli"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
)

type cliTestEnv struct {
	server  *httptest.Server
	lib     *core.Library
	adminP  domain.Principal
	roToken string
	rwToken string
	folder  domain.Folder
	item    domain.Item
	item2   domain.Item
	tagID   string
}

func setupCLITestEnv(t *testing.T) *cliTestEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "s4b_cli.db"))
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
	startPageSvc := core.NewStartPage(st, core.StartPageOptions{SmartLists: lib})
	srv := httpapi.NewServer(auth, lib, httpapi.Config{
		Structure: structSvc,
		StartPage: startPageSvc,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	adminP := domain.Principal{Method: domain.AuthMethodSession, Actor: "ogas"}
	roCreated, err := auth.CreateAPIToken(ctx, adminP, "cli-ro", domain.ScopeReadOnly)
	if err != nil {
		t.Fatalf("CreateAPIToken ro: %v", err)
	}
	rwCreated, err := auth.CreateAPIToken(ctx, adminP, "cli-rw", domain.ScopeReadWrite)
	if err != nil {
		t.Fatalf("CreateAPIToken rw: %v", err)
	}

	folder, err := lib.CreateFolder(ctx, adminP, core.CreateFolderInput{Name: "待整理"})
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}

	res1, err := lib.CreateItem(ctx, adminP, core.CreateItemInput{
		URL:            "https://github.com/openwrt/openwrt",
		Title:          "OpenWrt Firmware",
		Note:           "Home gateway router checklist",
		FolderID:       &folder.ID,
		TagNames:       []string{"raw-router"},
		MetaJSON:       `{"language":"C","readme":"OpenWrt is a Linux distribution for embedded devices and home routers."}`,
		CaptureChannel: domain.ChannelImport,
	})
	if err != nil {
		t.Fatalf("CreateItem 1: %v", err)
	}

	res2, err := lib.CreateItem(ctx, adminP, core.CreateItemInput{
		URL:            "https://www.bilibili.com/video/BV1Q5411W7bH",
		Title:          "软路由折腾实战",
		Note:           "P2 讲旁路由网关设置",
		TagNames:       []string{"raw-router", "bili-temp"},
		CaptureChannel: domain.ChannelWeb,
	})
	if err != nil {
		t.Fatalf("CreateItem 2: %v", err)
	}

	return &cliTestEnv{
		server:  ts,
		lib:     lib,
		adminP:  adminP,
		roToken: roCreated.RawToken,
		rwToken: rwCreated.RawToken,
		folder:  folder,
		item:    res1.Item,
		item2:   res2.Item,
		tagID:   res1.Item.Tags[0].ID,
	}
}

func runCLI(t *testing.T, serverURL, token, stdin string, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	envMap := map[string]string{
		"MARKHUB_URL":   serverURL,
		"MARKHUB_TOKEN": token,
	}
	runner := cli.NewRunner(cli.Runner{
		In:      strings.NewReader(stdin),
		Out:     &stdout,
		Err:     &stderr,
		Env:     func(k string) string { return envMap[k] },
		Version: "test",
	})
	err := runner.Run(context.Background(), args)
	return stdout.String(), stderr.String(), err
}

func TestCLIEndToEndRefactorAndPermissions(t *testing.T) {
	t.Parallel()
	env := setupCLITestEnv(t)

	// 1. Missing config fails cleanly.
	if _, _, err := runCLI(t, "", "", "", "whoami"); err == nil || !strings.Contains(err.Error(), "MARKHUB_URL") {
		t.Fatalf("expected missing MARKHUB_URL error, got %v", err)
	}
	if _, _, err := runCLI(t, env.server.URL, "", "", "whoami"); err == nil || !strings.Contains(err.Error(), "MARKHUB_TOKEN") {
		t.Fatalf("expected missing MARKHUB_TOKEN error, got %v", err)
	}

	// 2. Leading --url / --token override works on whoami.
	out, _, err := runCLI(t, "", "", "", "--url", env.server.URL, "--token", env.roToken, "whoami")
	if err != nil {
		t.Fatalf("whoami with leading flags: %v", err)
	}
	if !strings.Contains(out, "Actor:  cli-ro") || !strings.Contains(out, "Scope:  read_only") {
		t.Fatalf("unexpected whoami output:\n%s", out)
	}

	// 3. RO token can read digest, export-structure, guide, tags --draft, search, item get, snapshots list.
	digestOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "digest", "--platform", "github")
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(digestOut), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], env.item.ID) {
		t.Fatalf("expected 1 github digest line, got:\n%s", digestOut)
	}

	inboxDigest, _, err := runCLI(t, env.server.URL, env.roToken, "", "digest", "--inbox")
	if err != nil {
		t.Fatalf("digest --inbox: %v", err)
	}
	if !strings.Contains(inboxDigest, env.item2.ID) || strings.Contains(inboxDigest, env.item.ID) {
		t.Fatalf("expected only inbox item in digest --inbox, got:\n%s", inboxDigest)
	}

	yamlOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "export-structure")
	if err != nil {
		t.Fatalf("export-structure: %v", err)
	}
	if !strings.Contains(yamlOut, "schema_version: 1") || !strings.Contains(yamlOut, env.folder.ID) || !strings.Contains(yamlOut, env.item.ID) {
		t.Fatalf("unexpected export-structure:\n%s", yamlOut)
	}

	tagsOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "tags", "list", "--draft")
	if err != nil {
		t.Fatalf("tags list --draft: %v", err)
	}
	if !strings.Contains(tagsOut, "raw-router") || !strings.Contains(tagsOut, "bili-temp") || !strings.Contains(tagsOut, "Draft: 2") {
		t.Fatalf("unexpected tags list --draft:\n%s", tagsOut)
	}

	// Flexible flags: positional query BEFORE flags!
	searchOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "search", "软路由", "--platform", "bilibili")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !strings.Contains(searchOut, env.item2.ID) || !strings.Contains(searchOut, "<<软路由>>") {
		t.Fatalf("expected highlighted search match, got:\n%s", searchOut)
	}

	itemOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "item", "get", env.item.ID)
	if err != nil {
		t.Fatalf("item get: %v", err)
	}
	if !strings.Contains(itemOut, "Home gateway router checklist") {
		t.Fatalf("expected full note in item get, got:\n%s", itemOut)
	}

	// 4. RO token is STRICTLY REJECTED (HTTP 403) on ALL write CLI commands.
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "guide", "set", "--markdown", "# nope"); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO guide set: got %v, want HTTP 403", err)
	}
	if _, _, err := runCLI(t, env.server.URL, env.roToken, yamlOut, "plan", "apply", "-"); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO plan apply: got %v, want HTTP 403", err)
	}
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "snapshots", "create", "--label", "nope"); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO snapshots create: got %v, want HTTP 403", err)
	}

	// 5. RW token updates and reads Guide via stdin and file.
	guideSetOut, _, err := runCLI(t, env.server.URL, env.rwToken, "# MarkHub Guide v1\n- Keep folders shallow\n", "guide", "set", "-")
	if err != nil || !strings.Contains(guideSetOut, "Guide updated") {
		t.Fatalf("RW guide set: err=%v out=%s", err, guideSetOut)
	}
	guideGetOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "guide", "get")
	if err != nil || !strings.Contains(guideGetOut, "# MarkHub Guide v1") {
		t.Fatalf("RO guide get: err=%v out=%s", err, guideGetOut)
	}

	// 6. Export structure.yaml to file, verify base_version, and test A06 YAML safety rejection (note field forbidden).
	structFile := filepath.Join(t.TempDir(), "structure.yaml")
	if _, _, err := runCLI(t, env.server.URL, env.rwToken, "", "export-structure", "-o", structFile); err != nil {
		t.Fatalf("export-structure -o: %v", err)
	}
	exportedBytes, err := os.ReadFile(structFile)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	var parsedVer struct {
		BaseVersion int64 `json:"base_version"`
	}
	// Extract base_version from exported YAML header line.
	var baseVer int64
	for line := range strings.SplitSeq(string(exportedBytes), "\n") {
		if strings.HasPrefix(line, "base_version:") {
			_, _ = fmt.Sscanf(line, "base_version: %d", &baseVer)
		}
	}
	_ = parsedVer
	if baseVer <= 0 {
		t.Fatalf("failed to parse base_version from:\n%s", string(exportedBytes))
	}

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
    note: "overwrite attempt"
`, baseVer, env.folder.ID, env.tagID, env.item.ID, env.folder.ID)
	if _, _, err := runCLI(t, env.server.URL, env.rwToken, evilYAML, "plan", "apply", "-"); !cli.IsStatus(err, http.StatusUnprocessableEntity) {
		t.Fatalf("A06 YAML note overwrite via CLI: got %v, want HTTP 422", err)
	}

	// 7. Submit valid structure.yaml via `markhub plan apply <file.yaml>` -> dry-run diff summary + Web preview link.
	planYAML := fmt.Sprintf(`schema_version: 1
base_version: %d
intent: "整理技术目录并升格软路由标签"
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
`, baseVer, env.folder.ID, env.tagID, env.item.ID, env.item2.ID)
	planFile := filepath.Join(t.TempDir(), "plan.yaml")
	if err := os.WriteFile(planFile, []byte(planYAML), 0o600); err != nil {
		t.Fatalf("write plan file: %v", err)
	}

	planOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "plan", "apply", planFile)
	if err != nil {
		t.Fatalf("plan apply: %v", err)
	}
	if !strings.Contains(planOut, "Pending Plan: pln_") ||
		!strings.Contains(planOut, "Web Preview:  "+env.server.URL+"/plans/pln_") ||
		!strings.Contains(planOut, "技术/家庭网络") ||
		!strings.Contains(planOut, "OpenWrt Firmware") {
		t.Fatalf("unexpected plan apply output:\n%s", planOut)
	}

	// Also fetch JSON via `plan list --status pending --json` to get plan ID cleanly.
	planListJSON, _, err := runCLI(t, env.server.URL, env.roToken, "", "plan", "list", "--status", "pending", "--json")
	if err != nil {
		t.Fatalf("plan list --json: %v", err)
	}
	var listedPlans cli.ListPlansResponse
	if err := json.Unmarshal([]byte(planListJSON), &listedPlans); err != nil || len(listedPlans.Plans) != 1 {
		t.Fatalf("unexpected plan list JSON: err=%v out=%s", err, planListJSON)
	}
	planID := listedPlans.Plans[0].ID

	// RO token cannot apply or discard the plan!
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "apply", planID); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO apply plan: got %v, want HTTP 403", err)
	}
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "plan", "discard", planID); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO discard plan: got %v, want HTTP 403", err)
	}

	// 8. Apply plan via `markhub apply <plan_id>` (auto-creates StructureSnapshot).
	applyOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "apply", planID)
	if err != nil {
		t.Fatalf("apply plan: %v", err)
	}
	if !strings.Contains(applyOut, "Applied Plan:      "+planID) || !strings.Contains(applyOut, "plan_apply") {
		t.Fatalf("unexpected apply output:\n%s", applyOut)
	}

	// Update Guide AND modify Item Note AFTER refactor to verify A07 rollback preserves Note!
	if _, _, err := runCLI(t, env.server.URL, env.rwToken, "", "guide", "set", "--markdown", "# MarkHub Guide v2"); err != nil {
		t.Fatalf("guide set v2: %v", err)
	}
	postRefactorNote := "Personal note written AFTER CLI refactor - must survive rollback!"
	if _, err := env.lib.UpdateItem(context.Background(), env.adminP, env.item.ID, core.UpdateItemInput{
		Note: &postRefactorNote,
	}); err != nil {
		t.Fatalf("UpdateItem note: %v", err)
	}

	// 9. Inspect snapshots list & diff, then restore snapshot!
	snapListJSON, _, err := runCLI(t, env.server.URL, env.roToken, "", "snapshots", "list", "--json")
	if err != nil {
		t.Fatalf("snapshots list: %v", err)
	}
	var snaps cli.ListSnapshotsResponse
	if err := json.Unmarshal([]byte(snapListJSON), &snaps); err != nil || len(snaps.Snapshots) != 1 {
		t.Fatalf("expected 1 snapshot, err=%v out=%s", err, snapListJSON)
	}
	snapID := snaps.Snapshots[0].ID

	diffOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "snapshots", "diff", snapID)
	if err != nil {
		t.Fatalf("snapshots diff: %v", err)
	}
	if !strings.Contains(diffOut, "Guide Changed:   true") || !strings.Contains(diffOut, "2 moved") {
		t.Fatalf("unexpected snapshots diff output:\n%s", diffOut)
	}

	// RO token cannot restore snapshot.
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "snapshots", "restore", snapID); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO snapshots restore: got %v, want HTTP 403", err)
	}

	// RW token restores snapshot (including Guide) and auto-creates pre_rollback snapshot.
	restoreOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "snapshots", "restore", snapID, "--restore-guide")
	if err != nil {
		t.Fatalf("snapshots restore: %v", err)
	}
	if !strings.Contains(restoreOut, "Restored Snapshot:    "+snapID) ||
		!strings.Contains(restoreOut, "pre_rollback") ||
		!strings.Contains(restoreOut, "Guide Restored:       true") {
		t.Fatalf("unexpected snapshots restore output:\n%s", restoreOut)
	}

	// Verify A07: folder & tag rolled back, Guide restored to v1, AND postRefactorNote preserved intact!
	itemAfter, err := env.lib.GetItem(context.Background(), env.adminP, env.item.ID)
	if err != nil {
		t.Fatalf("GetItem after rollback: %v", err)
	}
	if itemAfter.FolderID == nil || *itemAfter.FolderID != env.folder.ID || itemAfter.FolderName != "待整理" {
		t.Fatalf("expected folder rolled back to 待整理, got %+v", itemAfter)
	}
	if len(itemAfter.Tags) != 1 || itemAfter.Tags[0].Name != "raw-router" || itemAfter.Tags[0].Status != domain.TagStatusDraft {
		t.Fatalf("expected tag rolled back to draft raw-router, got %+v", itemAfter.Tags)
	}
	if itemAfter.Note != postRefactorNote {
		t.Fatalf("A07 FAILURE: Note overwritten on CLI snapshot restore: got %q want %q", itemAfter.Note, postRefactorNote)
	}
	guideAfter, _, err := runCLI(t, env.server.URL, env.roToken, "", "guide", "get")
	if err != nil || !strings.Contains(guideAfter, "# MarkHub Guide v1") {
		t.Fatalf("expected Guide restored to v1, got err=%v out=%s", err, guideAfter)
	}

	// 10. Additional CLI subcommand coverage: plan show/discard, export-structure --include-items=false, digest -o, snapshots create, tags -q.
	noItemsYAML, _, err := runCLI(t, env.server.URL, env.roToken, "", "export-structure", "--include-items=false")
	if err != nil || strings.Contains(noItemsYAML, env.item.ID) || !strings.Contains(noItemsYAML, env.folder.ID) {
		t.Fatalf("export-structure --include-items=false unexpected:\nerr=%v\n%s", err, noItemsYAML)
	}

	digestFile := filepath.Join(t.TempDir(), "digest.ndjson")
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "digest", "-o", digestFile); err != nil {
		t.Fatalf("digest -o: %v", err)
	}
	digBytes, err := os.ReadFile(digestFile)
	if err != nil || !strings.Contains(string(digBytes), env.item.ID) || !strings.Contains(string(digBytes), env.item2.ID) {
		t.Fatalf("unexpected digest file: err=%v content=%s", err, string(digBytes))
	}

	var curVer int64
	for line := range strings.SplitSeq(noItemsYAML, "\n") {
		if strings.HasPrefix(line, "base_version:") {
			_, _ = fmt.Sscanf(line, "base_version: %d", &curVer)
		}
	}
	discardYAML := fmt.Sprintf("schema_version: 1\nbase_version: %d\nintent: \"temp plan to discard\"\nfolders:\n  - id: %s\n    name: 待整理\ntags:\n  - id: %s\n    name: raw-router\n    status: draft\n", curVer, env.folder.ID, env.tagID)
	propJSON, _, err := runCLI(t, env.server.URL, env.rwToken, discardYAML, "plan", "apply", "-", "--json")
	if err != nil {
		t.Fatalf("plan apply --json: %v", err)
	}
	var propRes struct {
		ID         string `json:"id"`
		PreviewURL string `json:"preview_url"`
	}
	if err := json.Unmarshal([]byte(propJSON), &propRes); err != nil || propRes.ID == "" || propRes.PreviewURL != env.server.URL+"/plans/"+propRes.ID {
		t.Fatalf("unexpected plan apply --json: err=%v out=%s", err, propJSON)
	}
	showOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "plan", "show", propRes.ID)
	if err != nil || !strings.Contains(showOut, "temp plan to discard") {
		t.Fatalf("plan show: err=%v out=%s", err, showOut)
	}
	discardOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "plan", "discard", propRes.ID)
	if err != nil || !strings.Contains(discardOut, "Discarded Plan: "+propRes.ID) {
		t.Fatalf("plan discard: err=%v out=%s", err, discardOut)
	}

	manualSnapOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "snapshots", "create", "--label", "manual-checkpoint")
	if err != nil || !strings.Contains(manualSnapOut, "manual-checkpoint") {
		t.Fatalf("snapshots create: err=%v out=%s", err, manualSnapOut)
	}

	tagQueryOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "tags", "list", "-q", "raw-router")
	if err != nil || !strings.Contains(tagQueryOut, "raw-router") || strings.Contains(tagQueryOut, "bili-temp") {
		t.Fatalf("tags list -q: err=%v out=%s", err, tagQueryOut)
	}

	// 11. /start page config get/set via remote CLI (RO read ok, RO write rejected, RW write persists).
	spDefault, _, err := runCLI(t, env.server.URL, env.roToken, "", "start-page", "get")
	if err != nil || !strings.Contains(spDefault, `"default_preset_id": "work"`) {
		t.Fatalf("start-page get: err=%v out=%s", err, spDefault)
	}
	spUpdateJSON := `{"schema_version":1,"default_preset_id":"focus","presets":[{"id":"focus","name":"Focus","modules":{"search":{"enabled":true,"autofocus":true},"quick_links":{"enabled":true,"columns":2,"groups":[]},"smartlists":{"enabled":true,"columns":2,"sections":[]}},"custom_css":".mh-start-page { --mh-start-max-width: 900px; }"}]}`
	if _, _, err := runCLI(t, env.server.URL, env.roToken, spUpdateJSON, "start-page", "set", "-"); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("expected 403 for RO start-page set, got %v", err)
	}
	spSetOut, _, err := runCLI(t, env.server.URL, env.rwToken, spUpdateJSON, "start-page", "set", "-")
	if err != nil || !strings.Contains(spSetOut, "default=focus") {
		t.Fatalf("RW start-page set: err=%v out=%s", err, spSetOut)
	}
	spAfter, _, err := runCLI(t, env.server.URL, env.roToken, "", "start-page", "get")
	if err != nil || !strings.Contains(spAfter, `"default_preset_id": "focus"`) || !strings.Contains(spAfter, "900px") {
		t.Fatalf("start-page get after set: err=%v out=%s", err, spAfter)
	}
}

func TestCLITagsCRUDAndAliasWorkflow(t *testing.T) {
	t.Parallel()
	env := setupCLITestEnv(t)

	// 1. RO token cannot mutate tags.
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "tags", "create", "--name", "tech", "--status", "formal"); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO tags create: got %v, want 403", err)
	}
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "tags", "update", env.tagID, "--status", "formal"); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO tags update: got %v, want 403", err)
	}
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "tags", "merge", "bili-temp", "--into", env.tagID); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO tags merge: got %v, want 403", err)
	}
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "tags", "delete", env.tagID); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO tags delete: got %v, want 403", err)
	}

	// 2. Create parent + child formal tags with repeatable --alias, --parent, --description, and --json.
	parentJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "create",
		"--name", "tech",
		"--status", "formal",
		"--description", "Technology umbrella",
		"--json",
	)
	if err != nil {
		t.Fatalf("tags create parent: %v", err)
	}
	var parentTag cli.Tag
	if err := json.Unmarshal([]byte(parentJSON), &parentTag); err != nil || parentTag.ID == "" || parentTag.Name != "tech" || parentTag.Status != "formal" {
		t.Fatalf("unexpected parent tag JSON: err=%v out=%s", err, parentJSON)
	}

	childOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "create",
		"--name", "tech/soft-router",
		"--alias", "软路由",
		"--alias", "openwrt",
		"--status", "formal",
		"--parent", "tech",
		"--description", "Home gateway and proxy routers",
	)
	if err != nil {
		t.Fatalf("tags create child: %v", err)
	}
	if !strings.Contains(childOut, "Created Tag: tag_") ||
		!strings.Contains(childOut, "tech/soft-router [formal]") ||
		!strings.Contains(childOut, "Parent:  "+parentTag.ID) ||
		!strings.Contains(childOut, "Aliases: 软路由, openwrt") {
		t.Fatalf("unexpected create output:\n%s", childOut)
	}

	// 3. List with -q matching alias shows primary (matched_alias) and highlights matched alias.
	listAliasOut, _, err := runCLI(t, env.server.URL, env.roToken, "", "tags", "list", "--formal", "-q", "软路由")
	if err != nil {
		t.Fatalf("tags list -q 软路由: %v", err)
	}
	if !strings.Contains(listAliasOut, "tech/soft-router (软路由)") || !strings.Contains(listAliasOut, "<<软路由>>") {
		t.Fatalf("expected matched alias annotation and highlight, got:\n%s", listAliasOut)
	}

	// 4. Incremental --add-alias & --remove-alias by tag name, plus 409 conflict on colliding alias.
	updateAddJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "update", "tech/soft-router",
		"--add-alias", "旁路由",
		"--add-alias", "homelab-gw",
		"--remove-alias", "openwrt",
		"--json",
	)
	if err != nil {
		t.Fatalf("tags update add/remove alias: %v", err)
	}
	var updatedTag cli.Tag
	if err := json.Unmarshal([]byte(updateAddJSON), &updatedTag); err != nil {
		t.Fatalf("decode updatedTag: %v", err)
	}
	if strings.Join(updatedTag.Aliases, ",") != "软路由,旁路由,homelab-gw" {
		t.Fatalf("unexpected aliases after add/remove: %v", updatedTag.Aliases)
	}

	// Conflict 409 when another tag tries to claim an existing alias.
	if _, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "update", "raw-router", "--add-alias", "软路由"); !cli.IsStatus(err, http.StatusConflict) || !strings.Contains(err.Error(), "tech/soft-router") {
		t.Fatalf("expected 409 naming colliding tag, got: %v", err)
	}

	// 5. Full --aliases replacement preserving order.
	reorderJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "update", updatedTag.ID,
		"--aliases", "旁路由, 软路由, openwrt",
		"--json",
	)
	if err != nil {
		t.Fatalf("tags update --aliases: %v", err)
	}
	if err := json.Unmarshal([]byte(reorderJSON), &updatedTag); err != nil {
		t.Fatalf("decode reordered tag: %v", err)
	}
	if strings.Join(updatedTag.Aliases, ",") != "旁路由,软路由,openwrt" {
		t.Fatalf("expected exact alias order preserved, got: %v", updatedTag.Aliases)
	}

	// 6. Atomic 1-click --promote-alias swap: alias <-> primary name, old primary moves to aliases[0].
	promoteJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "update", "tech/soft-router",
		"--promote-alias", "软路由",
		"--json",
	)
	if err != nil {
		t.Fatalf("tags update --promote-alias: %v", err)
	}
	if err := json.Unmarshal([]byte(promoteJSON), &updatedTag); err != nil {
		t.Fatalf("decode promoted tag: %v", err)
	}
	if updatedTag.Name != "软路由" || strings.Join(updatedTag.Aliases, ",") != "tech/soft-router,旁路由,openwrt" {
		t.Fatalf("unexpected promote-alias result: name=%q aliases=%v", updatedTag.Name, updatedTag.Aliases)
	}

	// 7. Rename without --keep-old-name (default: does NOT add old name to aliases).
	renameNoKeepJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "update", updatedTag.ID,
		"--name", "软路由网关",
		"--json",
	)
	if err != nil {
		t.Fatalf("tags update --name (no keep): %v", err)
	}
	if err := json.Unmarshal([]byte(renameNoKeepJSON), &updatedTag); err != nil {
		t.Fatalf("decode renameNoKeep: %v", err)
	}
	if updatedTag.Name != "软路由网关" || strings.Join(updatedTag.Aliases, ",") != "tech/soft-router,旁路由,openwrt" {
		t.Fatalf("expected old name NOT added as alias by default, got name=%q aliases=%v", updatedTag.Name, updatedTag.Aliases)
	}

	// 8. Rename WITH --keep-old-name (preserves old primary name at aliases[0]) + --clear-parent + --description.
	renameKeepJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "update", "软路由网关",
		"--name", "tech/router",
		"--keep-old-name",
		"--clear-parent",
		"--description", "Updated router desc",
		"--json",
	)
	if err != nil {
		t.Fatalf("tags update --name --keep-old-name --clear-parent: %v", err)
	}
	var renamedKeep cli.Tag
	if err := json.Unmarshal([]byte(renameKeepJSON), &renamedKeep); err != nil {
		t.Fatalf("decode renameKeep: %v", err)
	}
	updatedTag = renamedKeep
	if updatedTag.Name != "tech/router" || updatedTag.ParentID != nil || updatedTag.Description != "Updated router desc" {
		t.Fatalf("unexpected updatedTag fields: %+v", updatedTag)
	}
	if len(updatedTag.Aliases) == 0 || updatedTag.Aliases[0] != "软路由网关" {
		t.Fatalf("expected old primary at aliases[0], got %v", updatedTag.Aliases)
	}

	// 9. Merge draft tag raw-router into tech/router (default --add-as-alias=true).
	mergeOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "merge", "raw-router", "--into", "tech/router")
	if err != nil {
		t.Fatalf("tags merge default add-as-alias: %v", err)
	}
	if !strings.Contains(mergeOut, "Merged into Tag: "+updatedTag.ID) || !strings.Contains(mergeOut, "raw-router") {
		t.Fatalf("unexpected merge output:\n%s", mergeOut)
	}

	// 10. Merge bili-temp into tech/router with --add-as-alias=false.
	mergeNoAliasJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "merge", "bili-temp", "--into", updatedTag.ID, "--add-as-alias=false", "--json")
	if err != nil {
		t.Fatalf("tags merge --add-as-alias=false: %v", err)
	}
	var mergedNoAlias cli.Tag
	if err := json.Unmarshal([]byte(mergeNoAliasJSON), &mergedNoAlias); err != nil {
		t.Fatalf("decode mergedNoAlias: %v", err)
	}
	for _, a := range mergedNoAlias.Aliases {
		if a == "bili-temp" {
			t.Fatalf("did not expect bili-temp in aliases when --add-as-alias=false, got %v", mergedNoAlias.Aliases)
		}
	}

	// 11. Clear aliases via --aliases "" and delete tag by name.
	clearAliasJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "update", "tech/router", "--aliases", "", "--json")
	if err != nil {
		t.Fatalf("tags update --aliases '': %v", err)
	}
	var cleared cli.Tag
	if err := json.Unmarshal([]byte(clearAliasJSON), &cleared); err != nil || len(cleared.Aliases) != 0 {
		t.Fatalf("expected empty aliases after --aliases '', err=%v aliases=%v", err, cleared.Aliases)
	}

	delOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "delete", "tech")
	if err != nil {
		t.Fatalf("tags delete by name: %v", err)
	}
	if !strings.Contains(delOut, "Deleted Tag: "+parentTag.ID) {
		t.Fatalf("unexpected delete output:\n%s", delOut)
	}

	delJSON, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "delete", updatedTag.ID, "--json")
	if err != nil {
		t.Fatalf("tags delete --json: %v", err)
	}
	if !strings.Contains(delJSON, `"ok": true`) || !strings.Contains(delJSON, updatedTag.ID) {
		t.Fatalf("unexpected delete --json output:\n%s", delJSON)
	}

	// Deleting missing tag returns error.
	if _, _, err := runCLI(t, env.server.URL, env.rwToken, "", "tags", "delete", "nonexistent-tag"); err == nil {
		t.Fatal("expected error deleting nonexistent tag")
	}
}

func TestCLIItemUpdateTitleAndPermissions(t *testing.T) {
	t.Parallel()
	env := setupCLITestEnv(t)

	// 1. Missing --title or empty --title fails cleanly before hitting server.
	if _, _, err := runCLI(t, env.server.URL, env.rwToken, "", "item", "update", env.item.ID); err == nil {
		t.Fatal("expected error when --title is omitted")
	}
	if _, _, err := runCLI(t, env.server.URL, env.rwToken, "", "item", "update", env.item.ID, "--title", "   "); err == nil {
		t.Fatal("expected error when --title is blank")
	}

	// 2. read_only token is strictly rejected with HTTP 403.
	if _, _, err := runCLI(t, env.server.URL, env.roToken, "", "item", "update", env.item.ID, "--title", "Should Fail"); !cli.IsStatus(err, http.StatusForbidden) {
		t.Fatalf("RO item update: got %v, want HTTP 403", err)
	}

	// 3. read_write token updates title cleanly (text output) while preserving Note, OriginalTitle, Folder, and Tags.
	out, _, err := runCLI(t, env.server.URL, env.rwToken, "", "item", "update", env.item.ID, "--title", "OpenWrt — Linux OS for Routers")
	if err != nil {
		t.Fatalf("RW item update: %v", err)
	}
	if !strings.Contains(out, "Updated Item: "+env.item.ID) || !strings.Contains(out, "OpenWrt — Linux OS for Routers") {
		t.Fatalf("unexpected item update output:\n%s", out)
	}

	// 4. --json output returns updated Item and verifies Note / OriginalTitle / Folder / Tags are untouched.
	jsonOut, _, err := runCLI(t, env.server.URL, env.rwToken, "", "item", "update", env.item.ID, "--title", "OpenWrt Official Project", "--json")
	if err != nil {
		t.Fatalf("RW item update --json: %v", err)
	}
	var updated cli.Item
	if err := json.Unmarshal([]byte(jsonOut), &updated); err != nil {
		t.Fatalf("decode item update JSON: %v (raw=%s)", err, jsonOut)
	}
	if updated.Title != "OpenWrt Official Project" {
		t.Fatalf("expected updated title, got %q", updated.Title)
	}
	if updated.OriginalTitle != env.item.OriginalTitle {
		t.Fatalf("expected OriginalTitle preserved (%q), got %q", env.item.OriginalTitle, updated.OriginalTitle)
	}
	if updated.Note != env.item.Note {
		t.Fatalf("SAFETY REDLINE: Note was altered! got=%q want=%q", updated.Note, env.item.Note)
	}
	if updated.FolderID == nil || *updated.FolderID != env.folder.ID {
		t.Fatalf("expected FolderID preserved (%s), got %v", env.folder.ID, updated.FolderID)
	}
	if len(updated.Tags) != 1 || updated.Tags[0].ID != env.tagID {
		t.Fatalf("expected Tags preserved, got %+v", updated.Tags)
	}
}
