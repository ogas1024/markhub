package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/transport/cli"
)

const serverInstructions = `MarkHub personal bookmark library MCP server.
Recommended structural refactoring loop:
1. Call get_guide to read personal Folder boundaries and Tag conventions.
2. Call export_library_digest and/or export_structure_yaml (or list_draft_tags / search_items) to inspect the library.
3. Submit modified structure.yaml via propose_structure_plan for dry-run validation, diff summary, and Web preview (/plans/:id).
4. After review/confirmation, call apply_plan (which automatically captures a pre-apply StructureSnapshot).
5. Use list_snapshots and restore_snapshot to roll back structure at any time without affecting personal Item Notes.
Safety redlines: MCP tools never hard-delete (purge) Items, never overwrite personal Item Notes in bulk refactoring, and never expose admin credential/token administration.`

// ServerOptions configures the MarkHub MCP Server instance.
type ServerOptions struct {
	PublicURL string
	Version   string
	Logger    *slog.Logger
}

// NewServer constructs an official go-sdk MCP Server backed directly by internal/core.
func NewServer(lib *core.Library, structure *core.Structure, opts ServerOptions) *sdkmcp.Server {
	backend := newCoreBackend(lib, structure, opts.PublicURL)
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "markhub",
		Version: ver,
	}, &sdkmcp.ServerOptions{
		Instructions: serverInstructions,
		Logger:       opts.Logger,
		SchemaCache:  sdkmcp.NewSchemaCache(),
	})

	boolPtr := func(v bool) *bool { return &v }
	roAnnot := func(title string) *sdkmcp.ToolAnnotations {
		return &sdkmcp.ToolAnnotations{
			Title:         title,
			ReadOnlyHint:  true,
			OpenWorldHint: boolPtr(false),
		}
	}
	rwAnnot := func(title string, idempotent bool) *sdkmcp.ToolAnnotations {
		return &sdkmcp.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  idempotent,
			OpenWorldHint:   boolPtr(false),
		}
	}

	// 1a. get_guide (RO)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "get_guide",
		Title:       "Get Guide",
		Description: "Read the personal Markdown organization Guide describing Folder boundaries, Tag conventions, and exceptions.",
		Annotations: roAnnot("Get Guide"),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ EmptyInput) (*sdkmcp.CallToolResult, GuideOutput, error) {
		out, err := backend.GetGuide(ctx)
		if err != nil {
			return nil, GuideOutput{}, err
		}
		return nil, out, nil
	})

	// 1b. update_guide (RW)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "update_guide",
		Title:       "Update Guide",
		Description: "Update the personal Markdown organization Guide (requires a read_write API token).",
		Annotations: rwAnnot("Update Guide", true),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in UpdateGuideInput) (*sdkmcp.CallToolResult, GuideOutput, error) {
		out, err := backend.UpdateGuide(ctx, in.Markdown)
		if err != nil {
			return nil, GuideOutput{}, err
		}
		return nil, out, nil
	})

	// 2. export_library_digest (RO)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "export_library_digest",
		Title:       "Export Library Digest",
		Description: "Export a compact NDJSON library digest (ID, title, URL, platform, kind, folder path, tags, AI summary, has_note), optionally filtered by Folder, Inbox, Platform, Kind, or Tag.",
		Annotations: roAnnot("Export Library Digest"),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ExportDigestInput) (*sdkmcp.CallToolResult, ExportDigestOutput, error) {
		out, err := backend.ExportLibraryDigest(ctx, in)
		if err != nil {
			return nil, ExportDigestOutput{}, err
		}
		return nil, out, nil
	})

	// 3. export_structure_yaml (RO)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "export_structure_yaml",
		Title:       "Export Structure YAML",
		Description: "Export the current declarative structure.yaml (Folders, Tags, and optional active Item assignments) together with the current structure_version.",
		Annotations: roAnnot("Export Structure YAML"),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ExportStructureInput) (*sdkmcp.CallToolResult, ExportStructureOutput, error) {
		includeItems := true
		if in.IncludeItems != nil {
			includeItems = *in.IncludeItems
		}
		out, err := backend.ExportStructureYAML(ctx, includeItems)
		if err != nil {
			return nil, ExportStructureOutput{}, err
		}
		return nil, out, nil
	})

	// 4. search_items (RO)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "search_items",
		Title:       "Search Items",
		Description: "Search Items across metadata (titles, URLs, personal Notes, Tags & aliases, keywords, GitHub README, AI summary) with highlighted match snippets and Folder/Tag/Platform/Kind filters.",
		Annotations: roAnnot("Search Items"),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in SearchItemsInput) (*sdkmcp.CallToolResult, SearchItemsOutput, error) {
		out, err := backend.SearchItems(ctx, in)
		if err != nil {
			return nil, SearchItemsOutput{}, err
		}
		return nil, out, nil
	})

	// 5a. get_item_detail (RO)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "get_item_detail",
		Title:       "Get Item Detail",
		Description: "Read full details of a single Item including personal Markdown Note, Tags, Folder, platform metadata, and truncated GitHub README.",
		Annotations: roAnnot("Get Item Detail"),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in GetItemDetailInput) (*sdkmcp.CallToolResult, ItemDetailOutput, error) {
		if strings.TrimSpace(in.ItemID) == "" {
			return nil, ItemDetailOutput{}, errors.New("item_id is required")
		}
		out, err := backend.GetItemDetail(ctx, in.ItemID)
		if err != nil {
			return nil, ItemDetailOutput{}, err
		}
		return nil, out, nil
	})

	// 5b. update_item_title (RW)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "update_item_title",
		Title:       "Update Item Title",
		Description: "Safely update only an Item's title (e.g. replacing a placeholder or hostname-only title discovered during local inspection). Structurally forbids modifying personal Notes, Folder, Tags, URL, or deleting Items. Requires a read_write API token.",
		Annotations: rwAnnot("Update Item Title", true),
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in UpdateItemTitleInput) (*sdkmcp.CallToolResult, ItemDetailOutput, error) {
		if err := validateUpdateItemTitleArgs(req, in); err != nil {
			return nil, ItemDetailOutput{}, err
		}
		out, err := backend.UpdateItemTitle(ctx, in.ItemID, in.Title)
		if err != nil {
			return nil, ItemDetailOutput{}, err
		}
		return nil, out, nil
	})

	// 6. list_draft_tags (RO)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "list_draft_tags",
		Title:       "List Draft Tags",
		Description: "List pending Draft Tags with backlog stats, usage counts, and representative sample Items to help promote, merge, or clean up tags.",
		Annotations: roAnnot("List Draft Tags"),
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in ListDraftTagsInput) (*sdkmcp.CallToolResult, ListDraftTagsOutput, error) {
		hasSampleLimit := rawArgHasKey(req, "sample_limit")
		in.SampleLimit = clampSampleLimit(in.SampleLimit, hasSampleLimit)
		out, err := backend.ListDraftTags(ctx, in)
		if err != nil {
			return nil, ListDraftTagsOutput{}, err
		}
		return nil, out, nil
	})

	// 7. propose_structure_plan (RW)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "propose_structure_plan",
		Title:       "Propose Structure Plan",
		Description: "Validate a modified structure.yaml and create the active dry-run PendingPlan (atomically superseding any prior unapplied pending draft) with before/after tree diff, tag changes, move samples, and a Web preview link (/plans/:id). Cannot overwrite Notes or delete Items. Requires a read_write API token.",
		Annotations: rwAnnot("Propose Structure Plan", false),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ProposePlanInput) (*sdkmcp.CallToolResult, ProposePlanOutput, error) {
		if strings.TrimSpace(in.YAML) == "" {
			return nil, ProposePlanOutput{}, errors.New("yaml is required")
		}
		out, cliPlan, err := backend.ProposeStructurePlan(ctx, in)
		if err != nil {
			return nil, ProposePlanOutput{}, err
		}
		text := cli.FormatPlanPreview(cliPlan, out.PreviewURL)
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: text},
			},
		}, out, nil
	})

	// 8. apply_plan (RW)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "apply_plan",
		Title:       "Apply Pending Plan",
		Description: "Atomically capture a pre-apply StructureSnapshot and apply a validated PendingPlan (requires a read_write API token).",
		Annotations: rwAnnot("Apply Pending Plan", false),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ApplyPlanInput) (*sdkmcp.CallToolResult, ApplyPlanOutput, error) {
		if strings.TrimSpace(in.PlanID) == "" {
			return nil, ApplyPlanOutput{}, errors.New("plan_id is required")
		}
		out, err := backend.ApplyPlan(ctx, in.PlanID)
		if err != nil {
			return nil, ApplyPlanOutput{}, err
		}
		return nil, out, nil
	})

	// 9a. list_snapshots (RO)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "list_snapshots",
		Title:       "List Structure Snapshots",
		Description: "List saved StructureSnapshots (plan_apply, manual, pre_rollback) with organizational counts and versions.",
		Annotations: roAnnot("List Structure Snapshots"),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ListSnapshotsInput) (*sdkmcp.CallToolResult, ListSnapshotsOutput, error) {
		out, err := backend.ListSnapshots(ctx, in.Limit, in.Offset)
		if err != nil {
			return nil, ListSnapshotsOutput{}, err
		}
		return nil, out, nil
	})

	// 9b. restore_snapshot (RW)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "restore_snapshot",
		Title:       "Restore Structure Snapshot",
		Description: "Restore Folders, Tags, and Item assignments from a StructureSnapshot after saving a pre_rollback snapshot. Never modifies Item Notes or metadata. Requires a read_write API token.",
		Annotations: rwAnnot("Restore Structure Snapshot", false),
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in RestoreSnapshotInput) (*sdkmcp.CallToolResult, RestoreSnapshotOutput, error) {
		if strings.TrimSpace(in.SnapshotID) == "" {
			return nil, RestoreSnapshotOutput{}, errors.New("snapshot_id is required")
		}
		out, err := backend.RestoreSnapshot(ctx, in)
		if err != nil {
			return nil, RestoreSnapshotOutput{}, err
		}
		return nil, out, nil
	})

	// 10. batch_update_items (RW)
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:        "batch_update_items",
		Title:       "Batch Update Items",
		Description: "Lightweight batch Folder move and Tag update for up to 500 Items (supports dry_run). Structurally forbids overwriting personal Notes or deleting Items. Requires a read_write API token.",
		Annotations: rwAnnot("Batch Update Items", false),
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in BatchUpdateInput) (*sdkmcp.CallToolResult, BatchUpdateOutput, error) {
		resolved, err := resolveBatchUpdateInput(req, in)
		if err != nil {
			return nil, BatchUpdateOutput{}, err
		}
		out, err := backend.BatchUpdateItems(ctx, resolved)
		if err != nil {
			return nil, BatchUpdateOutput{}, err
		}
		return nil, out, nil
	})

	return srv
}

var allowedUpdateTitleArgKeys = map[string]struct{}{
	"item_id": {},
	"title":   {},
}

func validateUpdateItemTitleArgs(req *sdkmcp.CallToolRequest, in UpdateItemTitleInput) error {
	// Defense-in-depth guardrail: explicitly reject any unknown/forbidden fields such as note or delete.
	if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
		rawArgs := map[string]json.RawMessage{}
		if err := json.Unmarshal(req.Params.Arguments, &rawArgs); err != nil {
			return fmt.Errorf("invalid arguments: %w", err)
		}
		for k := range rawArgs {
			if _, ok := allowedUpdateTitleArgKeys[k]; !ok {
				return fmt.Errorf("forbidden or unknown field %q: update_item_title only permits item_id and title (never Note overwrites or Item deletion)", k)
			}
		}
	}
	if strings.TrimSpace(in.ItemID) == "" {
		return errors.New("item_id is required")
	}
	if strings.TrimSpace(in.Title) == "" {
		return errors.New("title cannot be empty")
	}
	return nil
}

var allowedBatchArgKeys = map[string]struct{}{
	"item_ids":          {},
	"folder_id":         {},
	"move_to_inbox":     {},
	"set_tags":          {},
	"clear_tags":        {},
	"add_tags":          {},
	"remove_tags":       {},
	"create_draft_tags": {},
	"dry_run":           {},
}

func resolveBatchUpdateInput(req *sdkmcp.CallToolRequest, in BatchUpdateInput) (BatchUpdateResolvedInput, error) {
	// Defense-in-depth guardrail: explicitly reject any unknown/forbidden fields such as note or delete.
	rawArgs := map[string]json.RawMessage{}
	if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
		if err := json.Unmarshal(req.Params.Arguments, &rawArgs); err != nil {
			return BatchUpdateResolvedInput{}, fmt.Errorf("invalid arguments: %w", err)
		}
		for k := range rawArgs {
			if _, ok := allowedBatchArgKeys[k]; !ok {
				return BatchUpdateResolvedInput{}, fmt.Errorf("forbidden or unknown field %q: batch_update_items only permits folder and tag updates (never Note overwrites or Item deletion)", k)
			}
		}
	}

	if len(in.ItemIDs) == 0 {
		return BatchUpdateResolvedInput{}, errors.New("item_ids must contain at least one Item ID")
	}

	var out BatchUpdateResolvedInput
	out.ItemIDs = in.ItemIDs
	out.AddTags = in.AddTags
	out.RemoveTags = in.RemoveTags
	out.CreateDraftTags = in.CreateDraftTags
	out.DryRun = in.DryRun

	_, hasFolderID := rawArgs["folder_id"]
	if in.MoveToInbox {
		if in.FolderID != nil && strings.TrimSpace(*in.FolderID) != "" {
			return BatchUpdateResolvedInput{}, errors.New("move_to_inbox and folder_id cannot be combined")
		}
		out.FolderIDSet = true
		out.FolderID = nil
	} else if hasFolderID || in.FolderID != nil {
		out.FolderIDSet = true
		if in.FolderID != nil && strings.TrimSpace(*in.FolderID) != "" {
			v := strings.TrimSpace(*in.FolderID)
			out.FolderID = &v
		} else {
			out.FolderID = nil
		}
	}

	_, hasSetTags := rawArgs["set_tags"]
	if in.ClearTags {
		if len(in.SetTags) > 0 || len(in.AddTags) > 0 || len(in.RemoveTags) > 0 {
			return BatchUpdateResolvedInput{}, errors.New("clear_tags cannot be combined with set_tags, add_tags, or remove_tags")
		}
		out.SetTagsSet = true
		out.SetTags = []string{}
	} else if hasSetTags || in.SetTags != nil {
		out.SetTagsSet = true
		if in.SetTags == nil {
			out.SetTags = []string{}
		} else {
			out.SetTags = in.SetTags
		}
	}

	return out, nil
}

func rawArgHasKey(req *sdkmcp.CallToolRequest, key string) bool {
	if req == nil || req.Params == nil || len(req.Params.Arguments) == 0 {
		return false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(req.Params.Arguments, &m); err != nil {
		return false
	}
	_, ok := m[key]
	return ok
}
