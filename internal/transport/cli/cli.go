package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
)

// Runner executes remote MarkHub CLI subcommands against a VPS REST API.
type Runner struct {
	In         io.Reader
	Out        io.Writer
	Err        io.Writer
	Env        func(string) string
	HTTPClient *http.Client
	Version    string
}

// NewRunner creates a Runner with sensible OS defaults for nil fields.
func NewRunner(r Runner) *Runner {
	if r.In == nil {
		r.In = os.Stdin
	}
	if r.Out == nil {
		r.Out = os.Stdout
	}
	if r.Err == nil {
		r.Err = os.Stderr
	}
	if r.Env == nil {
		r.Env = os.Getenv
	}
	return &r
}

// RemoteCommands returns the set of top-level subcommands handled by Runner.
func IsRemoteCommand(cmd string) bool {
	switch cmd {
	case "digest", "export-structure", "guide", "start-page", "plan", "apply", "snapshots", "snapshot", "tags", "search", "item", "items", "whoami":
		return true
	default:
		return false
	}
}

type connFlags struct {
	url   string
	token string
}

func (r *Runner) bindConnFlags(fs *flag.FlagSet, defaults connFlags) *connFlags {
	cf := &connFlags{
		url:   defaults.url,
		token: defaults.token,
	}
	if cf.url == "" {
		cf.url = r.Env("MARKHUB_URL")
	}
	if cf.token == "" {
		cf.token = r.Env("MARKHUB_TOKEN")
	}
	fs.StringVar(&cf.url, "url", cf.url, "MarkHub server URL (defaults to MARKHUB_URL)")
	fs.StringVar(&cf.token, "token", cf.token, "MarkHub Bearer API Token (defaults to MARKHUB_TOKEN)")
	return cf
}

func (r *Runner) newClient(cf *connFlags) (*Client, error) {
	ua := "markhub-cli"
	if r.Version != "" {
		ua = "markhub-cli/" + r.Version
	}
	return NewClient(ClientConfig{
		BaseURL:    cf.url,
		Token:      cf.token,
		HTTPClient: r.HTTPClient,
		UserAgent:  ua,
	})
}

// Run parses optional leading connection flags (--url/--token) and dispatches the remote subcommand.
func (r *Runner) Run(ctx context.Context, args []string) error {
	defaults, rest, err := peelLeadingConnFlags(args)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		r.PrintUsage()
		return errors.New("subcommand required")
	}

	cmd, subArgs := rest[0], rest[1:]
	switch cmd {
	case "digest":
		return r.runDigest(ctx, defaults, subArgs)
	case "export-structure":
		return r.runExportStructure(ctx, defaults, subArgs)
	case "guide":
		return r.runGuide(ctx, defaults, subArgs)
	case "start-page":
		return r.runStartPage(ctx, defaults, subArgs)
	case "plan":
		return r.runPlan(ctx, defaults, subArgs)
	case "apply":
		return r.runApply(ctx, defaults, subArgs)
	case "snapshots", "snapshot":
		return r.runSnapshots(ctx, defaults, subArgs)
	case "tags":
		return r.runTags(ctx, defaults, subArgs)
	case "search":
		return r.runSearch(ctx, defaults, subArgs)
	case "item", "items":
		return r.runItem(ctx, defaults, subArgs)
	case "whoami":
		return r.runWhoami(ctx, defaults, subArgs)
	default:
		r.PrintUsage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// PrintUsage writes the remote CLI command summary to Err.
func (r *Runner) PrintUsage() {
	_, _ = fmt.Fprintln(r.Err, `Remote CLI commands (configure via MARKHUB_URL + MARKHUB_TOKEN, or --url / --token):
  markhub digest [--folder ID] [--inbox] [--tag ID] [--platform P] [--kind K] [-o FILE]
  markhub export-structure [--include-items=true|false] [-o FILE]
  markhub guide get [-o FILE] [--json]
  markhub guide set [FILE|-] [--file FILE] [--markdown TEXT] [--json]
  markhub start-page get [-o FILE]
  markhub start-page set [FILE|-] [--file FILE] [--json]
  markhub plan apply <file.yaml|-> [--title TITLE] [--json]
  markhub plan list [--status pending|applied|discarded] [--json]
  markhub plan show <plan_id> [--json]
  markhub plan discard <plan_id> [--json]
  markhub apply <plan_id> [--json]
  markhub snapshots list [--limit N] [--offset N] [--json]
  markhub snapshots diff <snapshot_id> [--json]
  markhub snapshots restore <snapshot_id> [--label TEXT] [--restore-guide] [--json]
  markhub snapshots create [--label TEXT] [--json]
  markhub tags list [--draft] [--formal] [--status formal|draft] [-q QUERY] [--json]
  markhub search <query> [--folder ID] [--inbox] [--tag ID] [--platform P] [--kind K] [--json]
  markhub item get <item_id> [--json]
  markhub whoami [--json]`)
}

// ---------- Subcommand Handlers ----------

func (r *Runner) runDigest(ctx context.Context, defaults connFlags, args []string) error {
	fs := r.newFlagSet("digest")
	cf := r.bindConnFlags(fs, defaults)
	folderID := fs.String("folder", "", "Filter by Folder ID")
	includeSub := fs.Bool("include-subfolders", true, "Include nested child folders when --folder is set")
	inbox := fs.Bool("inbox", false, "Only export Inbox items (no Folder)")
	tagID := fs.String("tag", "", "Filter by Tag ID (includes 2-level child tags)")
	platform := fs.String("platform", "", "Filter by Platform (e.g. github, bilibili, youtube)")
	kind := fs.String("kind", "", "Filter by Kind (video, repo, account, link)")
	outPath := fs.String("out", "", "Write NDJSON output to file instead of stdout")
	fs.StringVar(outPath, "o", "", "Alias for --out")

	if err := parseFlexibleFlags(fs, args); err != nil {
		return err
	}
	client, err := r.newClient(cf)
	if err != nil {
		return err
	}
	inc := *includeSub
	raw, _, err := client.ExportDigest(ctx, DigestQuery{
		FolderID:          *folderID,
		IncludeSubfolders: &inc,
		Inbox:             *inbox,
		TagID:             *tagID,
		Platform:          *platform,
		Kind:              *kind,
	})
	if err != nil {
		return err
	}
	return r.writeBytesOutput(*outPath, raw)
}

func (r *Runner) runExportStructure(ctx context.Context, defaults connFlags, args []string) error {
	fs := r.newFlagSet("export-structure")
	cf := r.bindConnFlags(fs, defaults)
	includeItems := fs.Bool("include-items", true, "Include active item assignments in structure.yaml")
	outPath := fs.String("out", "", "Write structure.yaml to file instead of stdout")
	fs.StringVar(outPath, "o", "", "Alias for --out")

	if err := parseFlexibleFlags(fs, args); err != nil {
		return err
	}
	client, err := r.newClient(cf)
	if err != nil {
		return err
	}
	yml, _, err := client.ExportStructure(ctx, *includeItems)
	if err != nil {
		return err
	}
	return r.writeBytesOutput(*outPath, []byte(yml))
}

func (r *Runner) runGuide(ctx context.Context, defaults connFlags, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: markhub guide <get|set> [flags]")
	}
	switch args[0] {
	case "get":
		fs := r.newFlagSet("guide get")
		cf := r.bindConnFlags(fs, defaults)
		asJSON := fs.Bool("json", false, "Output raw JSON")
		outPath := fs.String("out", "", "Write Guide Markdown to file")
		fs.StringVar(outPath, "o", "", "Alias for --out")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		res, err := client.GetGuide(ctx)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(res)
		}
		if *outPath != "" {
			return r.writeBytesOutput(*outPath, []byte(res.Markdown))
		}
		_, err = io.WriteString(r.Out, res.Markdown)
		if err == nil && res.Markdown != "" && !strings.HasSuffix(res.Markdown, "\n") {
			_, err = io.WriteString(r.Out, "\n")
		}
		return err

	case "set":
		fs := r.newFlagSet("guide set")
		cf := r.bindConnFlags(fs, defaults)
		filePath := fs.String("file", "", "Read Guide Markdown from file path (or '-' for stdin)")
		fs.StringVar(filePath, "f", "", "Alias for --file")
		inlineMD := fs.String("markdown", "", "Set Guide Markdown inline")
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}

		var md string
		var err error
		switch {
		case flagWasSet(fs, "markdown"):
			md = *inlineMD
		case *filePath != "":
			md, err = r.readTextSource(*filePath)
		case fs.NArg() > 0:
			md, err = r.readTextSource(fs.Arg(0))
		default:
			md, err = r.readTextSource("-")
		}
		if err != nil {
			return err
		}

		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		res, err := client.UpdateGuide(ctx, md)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(res)
		}
		updated := "-"
		if res.UpdatedAt != nil {
			updated = formatTime(*res.UpdatedAt)
		}
		_, err = fmt.Fprintf(r.Out, "Guide updated (%d bytes, updated_at=%s)\n", len(res.Markdown), updated)
		return err

	default:
		return fmt.Errorf("unknown guide subcommand %q (expected: get, set)", args[0])
	}
}

func (r *Runner) runStartPage(ctx context.Context, defaults connFlags, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: markhub start-page <get|set> [flags]")
	}
	switch args[0] {
	case "get":
		fs := r.newFlagSet("start-page get")
		cf := r.bindConnFlags(fs, defaults)
		outPath := fs.String("out", "", "Write start page JSON to file instead of stdout")
		fs.StringVar(outPath, "o", "", "Alias for --out")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		cfg, err := client.GetStartPage(ctx)
		if err != nil {
			return err
		}
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		raw = append(raw, '\n')
		return r.writeBytesOutput(*outPath, raw)

	case "set":
		fs := r.newFlagSet("start-page set")
		cf := r.bindConnFlags(fs, defaults)
		filePath := fs.String("file", "", "Read start page JSON from file path (or '-' for stdin)")
		fs.StringVar(filePath, "f", "", "Alias for --file")
		asJSON := fs.Bool("json", false, "Output updated start page JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		var rawText string
		var err error
		switch {
		case *filePath != "":
			rawText, err = r.readTextSource(*filePath)
		case fs.NArg() > 0:
			rawText, err = r.readTextSource(fs.Arg(0))
		default:
			rawText, err = r.readTextSource("-")
		}
		if err != nil {
			return err
		}
		var payload json.RawMessage
		if err := json.Unmarshal([]byte(rawText), &payload); err != nil {
			return fmt.Errorf("invalid start page JSON: %w", err)
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		updated, err := client.UpdateStartPage(ctx, payload)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(updated)
		}
		_, err = fmt.Fprintf(r.Out, "Start page updated (%d presets, default=%s)\n", len(updated.Presets), updated.DefaultPresetID)
		return err

	default:
		return fmt.Errorf("unknown start-page subcommand %q (expected: get, set)", args[0])
	}
}

func (r *Runner) runPlan(ctx context.Context, defaults connFlags, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: markhub plan <apply|list|show|discard> [args]")
	}
	switch args[0] {
	case "apply", "propose":
		fs := r.newFlagSet("plan apply")
		cf := r.bindConnFlags(fs, defaults)
		title := fs.String("title", "", "Optional plan title override (defaults to YAML intent)")
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: markhub plan apply <file.yaml|-> [--title TITLE]")
		}
		yamlText, err := r.readTextSource(fs.Arg(0))
		if err != nil {
			return err
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		plan, err := client.CreatePlan(ctx, yamlText, *title)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(struct {
				PendingPlan
				PreviewURL string `json:"preview_url"`
			}{
				PendingPlan: plan,
				PreviewURL:  client.PreviewURL(plan.PreviewPath),
			})
		}
		_, err = io.WriteString(r.Out, FormatPlanPreview(plan, client.PreviewURL(plan.PreviewPath)))
		return err

	case "list":
		fs := r.newFlagSet("plan list")
		cf := r.bindConnFlags(fs, defaults)
		status := fs.String("status", "", "Filter by status (pending, applied, discarded)")
		limit := fs.Int("limit", 50, "Maximum plans to list")
		offset := fs.Int("offset", 0, "Pagination offset")
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		res, err := client.ListPlans(ctx, *status, *limit, *offset)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(res)
		}
		_, err = io.WriteString(r.Out, FormatPlanList(res))
		return err

	case "show", "get":
		fs := r.newFlagSet("plan show")
		cf := r.bindConnFlags(fs, defaults)
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: markhub plan show <plan_id>")
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		plan, err := client.GetPlan(ctx, fs.Arg(0))
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(plan)
		}
		_, err = io.WriteString(r.Out, FormatPlanPreview(plan, client.PreviewURL(plan.PreviewPath)))
		return err

	case "discard":
		fs := r.newFlagSet("plan discard")
		cf := r.bindConnFlags(fs, defaults)
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: markhub plan discard <plan_id>")
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		plan, err := client.DiscardPlan(ctx, fs.Arg(0))
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(plan)
		}
		_, err = fmt.Fprintf(r.Out, "Discarded Plan: %s (%s)\n", plan.ID, plan.Title)
		return err

	default:
		return fmt.Errorf("unknown plan subcommand %q (expected: apply, list, show, discard)", args[0])
	}
}

func (r *Runner) runApply(ctx context.Context, defaults connFlags, args []string) error {
	fs := r.newFlagSet("apply")
	cf := r.bindConnFlags(fs, defaults)
	asJSON := fs.Bool("json", false, "Output raw JSON")
	if err := parseFlexibleFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: markhub apply <plan_id>")
	}
	client, err := r.newClient(cf)
	if err != nil {
		return err
	}
	res, err := client.ApplyPlan(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return r.writeJSON(res)
	}
	_, err = io.WriteString(r.Out, FormatApplyPlanResult(res))
	return err
}

func (r *Runner) runSnapshots(ctx context.Context, defaults connFlags, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: markhub snapshots <list|diff|restore|create> [args]")
	}
	switch args[0] {
	case "list":
		fs := r.newFlagSet("snapshots list")
		cf := r.bindConnFlags(fs, defaults)
		limit := fs.Int("limit", 50, "Maximum snapshots to list")
		offset := fs.Int("offset", 0, "Pagination offset")
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		res, err := client.ListSnapshots(ctx, *limit, *offset)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(res)
		}
		_, err = io.WriteString(r.Out, FormatSnapshotList(res))
		return err

	case "diff":
		fs := r.newFlagSet("snapshots diff")
		cf := r.bindConnFlags(fs, defaults)
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: markhub snapshots diff <snapshot_id>")
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		res, err := client.DiffSnapshot(ctx, fs.Arg(0))
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(res)
		}
		_, err = io.WriteString(r.Out, FormatSnapshotDiff(res))
		return err

	case "restore":
		fs := r.newFlagSet("snapshots restore")
		cf := r.bindConnFlags(fs, defaults)
		label := fs.String("label", "", "Optional label for the automatic pre_rollback snapshot")
		restoreGuide := fs.Bool("restore-guide", false, "Also restore the snapshot's archived Guide Markdown")
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: markhub snapshots restore <snapshot_id> [--label TEXT] [--restore-guide]")
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		res, err := client.RestoreSnapshot(ctx, fs.Arg(0), *label, *restoreGuide)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(res)
		}
		_, err = io.WriteString(r.Out, FormatRestoreSnapshotResult(res))
		return err

	case "create":
		fs := r.newFlagSet("snapshots create")
		cf := r.bindConnFlags(fs, defaults)
		label := fs.String("label", "", "Label for the manual snapshot")
		asJSON := fs.Bool("json", false, "Output raw JSON")
		if err := parseFlexibleFlags(fs, args[1:]); err != nil {
			return err
		}
		client, err := r.newClient(cf)
		if err != nil {
			return err
		}
		snap, err := client.CreateSnapshot(ctx, *label)
		if err != nil {
			return err
		}
		if *asJSON {
			return r.writeJSON(snap)
		}
		_, err = fmt.Fprintf(r.Out, "Created Snapshot: %s (v%d, %s)\n", snap.ID, snap.StructureVersion, snap.Label)
		return err

	default:
		return fmt.Errorf("unknown snapshots subcommand %q (expected: list, diff, restore, create)", args[0])
	}
}

func (r *Runner) runTags(ctx context.Context, defaults connFlags, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: markhub tags list [--draft|--formal|--status S] [-q QUERY] [--json]")
	}
	if args[0] != "list" {
		return fmt.Errorf("unknown tags subcommand %q (expected: list)", args[0])
	}
	fs := r.newFlagSet("tags list")
	cf := r.bindConnFlags(fs, defaults)
	draft := fs.Bool("draft", false, "Only list Draft Tags")
	formal := fs.Bool("formal", false, "Only list Formal Tags")
	status := fs.String("status", "", "Filter by tag status (formal, draft)")
	query := fs.String("query", "", "Bilingual tag search (matches name_en, name_zh, aliases)")
	fs.StringVar(query, "q", "", "Alias for --query")
	asJSON := fs.Bool("json", false, "Output raw JSON")

	if err := parseFlexibleFlags(fs, args[1:]); err != nil {
		return err
	}
	if *draft && *formal {
		return errors.New("--draft and --formal cannot be combined")
	}
	st := strings.TrimSpace(*status)
	if *draft {
		if st != "" && st != "draft" {
			return errors.New("--draft conflicts with --status=" + st)
		}
		st = "draft"
	} else if *formal {
		if st != "" && st != "formal" {
			return errors.New("--formal conflicts with --status=" + st)
		}
		st = "formal"
	}

	client, err := r.newClient(cf)
	if err != nil {
		return err
	}
	res, err := client.ListTags(ctx, *query, st)
	if err != nil {
		return err
	}
	if *asJSON {
		return r.writeJSON(res)
	}
	_, err = io.WriteString(r.Out, FormatTagList(res))
	return err
}

func (r *Runner) runSearch(ctx context.Context, defaults connFlags, args []string) error {
	fs := r.newFlagSet("search")
	cf := r.bindConnFlags(fs, defaults)
	queryFlag := fs.String("query", "", "Search query text")
	fs.StringVar(queryFlag, "q", "", "Alias for --query")
	folderID := fs.String("folder", "", "Filter by Folder ID")
	includeSub := fs.Bool("include-subfolders", true, "Include child folders when --folder is set")
	inbox := fs.Bool("inbox", false, "Only search Inbox items")
	trash := fs.Bool("trash", false, "Search trashed items")
	tagID := fs.String("tag", "", "Filter by Tag ID (includes 2-level child tags)")
	platform := fs.String("platform", "", "Filter by Platform")
	kind := fs.String("kind", "", "Filter by Kind (video, repo, account, link)")
	sortBy := fs.String("sort-by", "created_at", "Sort column (created_at, updated_at, title, source_created_at)")
	sortDir := fs.String("sort-dir", "desc", "Sort direction (asc, desc)")
	limit := fs.Int("limit", 20, "Maximum results per page (1..200)")
	offset := fs.Int("offset", 0, "Pagination offset")
	asJSON := fs.Bool("json", false, "Output raw JSON")

	if err := parseFlexibleFlags(fs, args); err != nil {
		return err
	}
	q := strings.TrimSpace(*queryFlag)
	if q == "" && fs.NArg() > 0 {
		q = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}

	client, err := r.newClient(cf)
	if err != nil {
		return err
	}
	inc := *includeSub
	res, err := client.ListItems(ctx, SearchItemsQuery{
		FolderID:          *folderID,
		IncludeSubfolders: &inc,
		Inbox:             *inbox,
		Trash:             *trash,
		TagID:             *tagID,
		Platform:          *platform,
		Kind:              *kind,
		Query:             q,
		SortBy:            *sortBy,
		SortDir:           *sortDir,
		Limit:             *limit,
		Offset:            *offset,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return r.writeJSON(res)
	}
	_, err = io.WriteString(r.Out, FormatSearchResults(res, q))
	return err
}

func (r *Runner) runItem(ctx context.Context, defaults connFlags, args []string) error {
	if len(args) == 0 || args[0] != "get" {
		return errors.New("usage: markhub item get <item_id> [--json]")
	}
	fs := r.newFlagSet("item get")
	cf := r.bindConnFlags(fs, defaults)
	asJSON := fs.Bool("json", false, "Output raw JSON")
	if err := parseFlexibleFlags(fs, args[1:]); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: markhub item get <item_id>")
	}
	client, err := r.newClient(cf)
	if err != nil {
		return err
	}
	item, err := client.GetItem(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return r.writeJSON(item)
	}
	_, err = io.WriteString(r.Out, FormatItemDetail(item))
	return err
}

func (r *Runner) runWhoami(ctx context.Context, defaults connFlags, args []string) error {
	fs := r.newFlagSet("whoami")
	cf := r.bindConnFlags(fs, defaults)
	asJSON := fs.Bool("json", false, "Output raw JSON")
	if err := parseFlexibleFlags(fs, args); err != nil {
		return err
	}
	client, err := r.newClient(cf)
	if err != nil {
		return err
	}
	me, err := client.AuthMe(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return r.writeJSON(me)
	}
	_, err = fmt.Fprintf(r.Out, "Server: %s\nActor:  %s\nMethod: %s\nScope:  %s\n",
		client.BaseURL(), me.Actor, me.AuthMethod, me.Scope)
	return err
}

// ---------- IO & Flag Helpers ----------

func (r *Runner) newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("markhub "+name, flag.ContinueOnError)
	fs.SetOutput(r.Err)
	return fs
}

func (r *Runner) readTextSource(path string) (string, error) {
	if path == "-" {
		data, err := io.ReadAll(io.LimitReader(r.In, maxExportResponseSize))
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // User-specified CLI input file path.
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), nil
}

func (r *Runner) writeBytesOutput(outPath string, data []byte) error {
	if strings.TrimSpace(outPath) != "" {
		if err := os.WriteFile(outPath, data, 0o600); err != nil { //nolint:gosec // User-specified CLI output file path.
			return fmt.Errorf("write %s: %w", outPath, err)
		}
		return nil
	}
	_, err := r.Out.Write(data)
	return err
}

func (r *Runner) writeJSON(v any) error {
	enc := json.NewEncoder(r.Out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func flagWasSet(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// peelLeadingConnFlags extracts optional --url / --token flags placed before the subcommand.
func peelLeadingConnFlags(args []string) (connFlags, []string, error) {
	var cf connFlags
	i := 0
	for i < len(args) {
		arg := args[i]
		switch {
		case arg == "--url":
			if i+1 >= len(args) {
				return cf, nil, errors.New("--url requires a value")
			}
			cf.url = args[i+1]
			i += 2
		case strings.HasPrefix(arg, "--url="):
			cf.url = strings.TrimPrefix(arg, "--url=")
			i++
		case arg == "--token":
			if i+1 >= len(args) {
				return cf, nil, errors.New("--token requires a value")
			}
			cf.token = args[i+1]
			i += 2
		case strings.HasPrefix(arg, "--token="):
			cf.token = strings.TrimPrefix(arg, "--token=")
			i++
		default:
			return cf, args[i:], nil
		}
	}
	return cf, nil, nil
}

type boolFlag interface {
	IsBoolFlag() bool
}

// parseFlexibleFlags parses flags placed either before or after positional arguments.
func parseFlexibleFlags(fs *flag.FlagSet, args []string) error {
	flags := make([]string, 0, len(args))
	pos := make([]string, 0)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if strings.Contains(name, "=") {
				continue
			}
			f := fs.Lookup(name)
			if f != nil {
				if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) {
					i++
					flags = append(flags, args[i])
				}
			}
			continue
		}
		pos = append(pos, a)
	}
	reordered := slices.Clone(flags)
	if len(pos) > 0 {
		reordered = append(reordered, "--")
		reordered = append(reordered, pos...)
	}
	return fs.Parse(reordered)
}
