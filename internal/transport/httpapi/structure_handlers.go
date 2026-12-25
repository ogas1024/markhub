package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

const maxPlanRequestBodyBytes int64 = 16 << 20 // 16 MiB for large structure.yaml submissions

// ---------- Guide DTOs ----------

type GuideDTO struct {
	Markdown  string     `json:"markdown"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

type GuideOutput struct {
	Body GuideDTO
}

type UpdateGuideInput struct {
	Body struct {
		Markdown string `json:"markdown" doc:"Personal organization Guide in Markdown format."`
	}
}

// ---------- Export DTOs ----------

type ExportDigestInput struct {
	FolderID          string `query:"folder_id"`
	IncludeSubfolders bool   `query:"include_subfolders" default:"true"`
	Inbox             bool   `query:"inbox"`
	TagID             string `query:"tag_id"`
	Platform          string `query:"platform"`
	Kind              string `query:"kind" enum:"video,repo,account,link"`
}

type ExportDigestOutput struct {
	ContentType string `header:"Content-Type"`
	XItemCount  string `header:"X-Item-Count"`
	Body        []byte
}

type ExportStructureInput struct {
	IncludeItems bool `query:"include_items" default:"true"`
}

type ExportStructureOutput struct {
	ContentType       string `header:"Content-Type"`
	XStructureVersion string `header:"X-Structure-Version"`
	Body              []byte
}

// ---------- Plan & Diff DTOs ----------

type PlanDiffSummaryDTO struct {
	FoldersCreated int `json:"folders_created"`
	FoldersUpdated int `json:"folders_updated"`
	FoldersDeleted int `json:"folders_deleted"`
	TagsCreated    int `json:"tags_created"`
	TagsPromoted   int `json:"tags_promoted"`
	TagsUpdated    int `json:"tags_updated"`
	TagsMerged     int `json:"tags_merged"`
	TagsDeleted    int `json:"tags_deleted"`
	ItemsMoved     int `json:"items_moved"`
	ItemsRetagged  int `json:"items_retagged"`
	TotalItemOps   int `json:"total_item_ops"`
}

type DiffFolderNodeDTO struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Icon      string              `json:"icon,omitempty"`
	IsPrivate bool                `json:"is_private,omitempty"`
	ItemCount int                 `json:"item_count"`
	Change    string              `json:"change,omitempty" enum:"added,removed,renamed,moved,updated"`
	Children  []DiffFolderNodeDTO `json:"children,omitempty"`
}

type FolderChangeDTO struct {
	Action  string `json:"action" enum:"created,renamed,moved,updated,deleted"`
	ID      string `json:"id"`
	OldPath string `json:"old_path,omitempty"`
	NewPath string `json:"new_path,omitempty"`
	OldName string `json:"old_name,omitempty"`
	NewName string `json:"new_name,omitempty"`
}

type TagChangeDTO struct {
	Action        string   `json:"action" enum:"created,promoted,updated,merged,deleted"`
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	OldName       string   `json:"old_name,omitempty"`
	OldStatus     string   `json:"old_status,omitempty"`
	NewStatus     string   `json:"new_status,omitempty"`
	IntoID        string   `json:"into_id,omitempty"`
	IntoName      string   `json:"into_name,omitempty"`
	AddAsAlias    bool     `json:"add_as_alias,omitempty"`
	AffectedItems int      `json:"affected_items,omitempty"`
	Details       []string `json:"details,omitempty"`
}

type ItemMoveSampleDTO struct {
	ItemID   string `json:"item_id"`
	Title    string `json:"title"`
	Platform string `json:"platform"`
	Kind     string `json:"kind" enum:"video,repo,account,link"`
}

type ItemMoveGroupDTO struct {
	FromFolderID   *string             `json:"from_folder_id,omitempty"`
	FromFolderPath string              `json:"from_folder_path"`
	ToFolderID     *string             `json:"to_folder_id,omitempty"`
	ToFolderPath   string              `json:"to_folder_path"`
	Count          int                 `json:"count"`
	Samples        []ItemMoveSampleDTO `json:"samples"`
}

type ItemRetagSampleDTO struct {
	ItemID      string   `json:"item_id"`
	Title       string   `json:"title"`
	AddedTags   []string `json:"added_tags,omitempty"`
	RemovedTags []string `json:"removed_tags,omitempty"`
}

type PlanWarningDTO struct {
	Code       string `json:"code" enum:"item_trashed_skipped,item_missing_skipped,item_moved_to_inbox_deleted_folder,post_plan_item_preserved"`
	Message    string `json:"message"`
	ItemID     string `json:"item_id,omitempty"`
	ItemTitle  string `json:"item_title,omitempty"`
	FolderID   string `json:"folder_id,omitempty"`
	FolderName string `json:"folder_name,omitempty"`
}

type PlanDiffDTO struct {
	Intent           string               `json:"intent,omitempty"`
	ItemMode         string               `json:"item_mode" enum:"partial,full"`
	Summary          PlanDiffSummaryDTO   `json:"summary"`
	BeforeTree       []DiffFolderNodeDTO  `json:"before_tree"`
	AfterTree        []DiffFolderNodeDTO  `json:"after_tree"`
	FolderChanges    []FolderChangeDTO    `json:"folder_changes"`
	TagChanges       []TagChangeDTO       `json:"tag_changes"`
	ItemMoves        []ItemMoveGroupDTO   `json:"item_moves"`
	ItemRetagSamples []ItemRetagSampleDTO `json:"item_retag_samples,omitempty"`
	Warnings         []PlanWarningDTO     `json:"warnings,omitempty"`
}

type PendingPlanSummaryDTO struct {
	ID                      string             `json:"id"`
	Title                   string             `json:"title"`
	Actor                   string             `json:"actor"`
	Status                  string             `json:"status" enum:"pending,applied,discarded"`
	BaseVersion             int64              `json:"base_version"`
	CurrentStructureVersion int64              `json:"current_structure_version"`
	IsStale                 bool               `json:"is_stale"`
	SnapshotID              *string            `json:"snapshot_id,omitempty"`
	PreviewPath             string             `json:"preview_path"`
	Summary                 PlanDiffSummaryDTO `json:"summary"`
	CreatedAt               time.Time          `json:"created_at"`
	AppliedAt               *time.Time         `json:"applied_at,omitempty"`
}

type PendingPlanDTO struct {
	ID                      string      `json:"id"`
	Title                   string      `json:"title"`
	Actor                   string      `json:"actor"`
	Status                  string      `json:"status" enum:"pending,applied,discarded"`
	BaseVersion             int64       `json:"base_version"`
	CurrentStructureVersion int64       `json:"current_structure_version"`
	IsStale                 bool        `json:"is_stale"`
	PlanYAML                string      `json:"plan_yaml"`
	Diff                    PlanDiffDTO `json:"diff"`
	SnapshotID              *string     `json:"snapshot_id,omitempty"`
	PreviewPath             string      `json:"preview_path"`
	CreatedAt               time.Time   `json:"created_at"`
	AppliedAt               *time.Time  `json:"applied_at,omitempty"`
}

type CreatePlanInput struct {
	Body struct {
		YAML  string `json:"yaml" minLength:"1" doc:"Target structure.yaml content."`
		Title string `json:"title,omitempty" maxLength:"256" doc:"Optional plan title override; defaults to YAML intent."`
	}
}

type PendingPlanOutput struct {
	Body PendingPlanDTO
}

type ListPlansInput struct {
	Status string `query:"status" enum:"pending,applied,discarded"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
	Offset int    `query:"offset" default:"0" minimum:"0"`
}

type ListPlansOutput struct {
	Body struct {
		Plans                   []PendingPlanSummaryDTO `json:"plans"`
		Total                   int64                   `json:"total"`
		Limit                   int                     `json:"limit"`
		Offset                  int                     `json:"offset"`
		CurrentStructureVersion int64                   `json:"current_structure_version"`
	}
}

type PlanIDInput struct {
	ID string `path:"id" minLength:"1"`
}

type ApplyPlanOutput struct {
	Body struct {
		Plan             PendingPlanDTO     `json:"plan"`
		Snapshot         SnapshotSummaryDTO `json:"snapshot"`
		StructureVersion int64              `json:"structure_version"`
		Warnings         []PlanWarningDTO   `json:"warnings,omitempty"`
	}
}

// ---------- Snapshot DTOs ----------

type SnapshotStatsDTO struct {
	FolderCount    int `json:"folder_count"`
	TagCount       int `json:"tag_count"`
	FormalTagCount int `json:"formal_tag_count"`
	DraftTagCount  int `json:"draft_tag_count"`
	ItemCount      int `json:"item_count"`
	InboxItemCount int `json:"inbox_item_count"`
	SmartListCount int `json:"smartlist_count"`
}

type SnapshotSummaryDTO struct {
	ID               string           `json:"id"`
	Label            string           `json:"label"`
	Trigger          string           `json:"trigger" enum:"plan_apply,manual,pre_rollback"`
	PlanID           *string          `json:"plan_id,omitempty"`
	StructureVersion int64            `json:"structure_version"`
	Stats            SnapshotStatsDTO `json:"stats"`
	CreatedAt        time.Time        `json:"created_at"`
}

type SnapshotDetailDTO struct {
	SnapshotSummaryDTO
	GuideMarkdown string `json:"guide_markdown"`
}

type ListSnapshotsInput struct {
	Limit  int `query:"limit" default:"50" minimum:"1" maximum:"200"`
	Offset int `query:"offset" default:"0" minimum:"0"`
}

type ListSnapshotsOutput struct {
	Body struct {
		Snapshots []SnapshotSummaryDTO `json:"snapshots"`
		Total     int64                `json:"total"`
		Limit     int                  `json:"limit"`
		Offset    int                  `json:"offset"`
	}
}

type CreateSnapshotInput struct {
	Body struct {
		Label string `json:"label,omitempty" maxLength:"256"`
	}
}

type SnapshotDetailOutput struct {
	Body SnapshotDetailDTO
}

type SnapshotIDInput struct {
	ID string `path:"id" minLength:"1"`
}

type SnapshotDiffOutput struct {
	Body struct {
		Snapshot                SnapshotDetailDTO `json:"snapshot"`
		CurrentStructureVersion int64             `json:"current_structure_version"`
		GuideChanged            bool              `json:"guide_changed"`
		ItemsMissingCount       int               `json:"items_missing_count"`
		ItemsAddedSinceCount    int               `json:"items_added_since_count"`
		Diff                    PlanDiffDTO       `json:"diff"`
	}
}

type RestoreSnapshotInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		Label        string `json:"label,omitempty" maxLength:"256" doc:"Optional label for the automatic pre_rollback snapshot."`
		RestoreGuide bool   `json:"restore_guide,omitempty" doc:"When true, also restores the snapshot's archived Guide Markdown."`
	}
}

type RestoreSnapshotOutput struct {
	Body struct {
		RestoredSnapshot    SnapshotSummaryDTO `json:"restored_snapshot"`
		PreRollbackSnapshot SnapshotSummaryDTO `json:"pre_rollback_snapshot"`
		StructureVersion    int64              `json:"structure_version"`
		Summary             PlanDiffSummaryDTO `json:"summary"`
		GuideRestored       bool               `json:"guide_restored"`
		ItemsMissingCount   int                `json:"items_missing_count"`
		ItemsPreservedCount int                `json:"items_preserved_count"`
	}
}

// ---------- Batch Update DTOs ----------

type BatchUpdateItemsInput struct {
	Body struct {
		ItemIDs         []string         `json:"item_ids" minItems:"1" maxItems:"500"`
		FolderID        PatchString      `json:"folder_id,omitempty" required:"false" doc:"Target Folder ID, null for Inbox, or omit to keep Folder unchanged."`
		SetTags         PatchStringSlice `json:"set_tags,omitempty" required:"false" doc:"Replace Tags on matched Items (IDs, primary names, or aliases). Mutually exclusive with add_tags/remove_tags."`
		AddTags         []string         `json:"add_tags,omitempty" doc:"Add Tags to matched Items."`
		RemoveTags      []string         `json:"remove_tags,omitempty" doc:"Remove Tags from matched Items."`
		CreateDraftTags bool             `json:"create_draft_tags,omitempty" doc:"When true, unknown tag names in set_tags/add_tags auto-create Draft Tags."`
		DryRun          bool             `json:"dry_run,omitempty" doc:"Validate and preview changes without mutating the database."`
	}
}

type BatchItemChangeDTO struct {
	ItemID         string   `json:"item_id"`
	Title          string   `json:"title"`
	FromFolderID   *string  `json:"from_folder_id,omitempty"`
	FromFolderPath string   `json:"from_folder_path"`
	ToFolderID     *string  `json:"to_folder_id,omitempty"`
	ToFolderPath   string   `json:"to_folder_path"`
	AddedTags      []string `json:"added_tags,omitempty"`
	RemovedTags    []string `json:"removed_tags,omitempty"`
}

type BatchUpdateItemsOutput struct {
	Body struct {
		DryRun           bool                 `json:"dry_run"`
		MatchedCount     int                  `json:"matched_count"`
		UpdatedCount     int                  `json:"updated_count"`
		ItemsMoved       int                  `json:"items_moved"`
		ItemsRetagged    int                  `json:"items_retagged"`
		CreatedDraftTags []string             `json:"created_draft_tags,omitempty"`
		StructureVersion int64                `json:"structure_version"`
		Changes          []BatchItemChangeDTO `json:"changes"`
	}
}

// ---------- Route Registration ----------

func (s *Server) registerStructureRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}

	// Guide
	huma.Register(s.api, huma.Operation{
		OperationID: "getGuide",
		Method:      http.MethodGet,
		Path:        "/api/v1/guide",
		Summary:     "Read the personal Markdown organization Guide",
		Tags:        []string{"Structure"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*GuideOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		g, err := s.structure.GetGuide(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &GuideOutput{Body: GuideDTO{Markdown: g.Markdown, UpdatedAt: g.UpdatedAt}}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "updateGuide",
		Method:      http.MethodPut,
		Path:        "/api/v1/guide",
		Summary:     "Update the personal Markdown organization Guide",
		Tags:        []string{"Structure"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *UpdateGuideInput) (*GuideOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		g, err := s.structure.UpdateGuide(ctx, principalFromCtx(ctx), in.Body.Markdown)
		if err != nil {
			return nil, mapError(err)
		}
		return &GuideOutput{Body: GuideDTO{Markdown: g.Markdown, UpdatedAt: g.UpdatedAt}}, nil
	})

	// Exports (NDJSON digest & structure.yaml)
	huma.Register(s.api, huma.Operation{
		OperationID: "exportDigest",
		Method:      http.MethodGet,
		Path:        "/api/v1/export/digest",
		Summary:     "Export compact library digest as NDJSON (filterable by Folder, Inbox, Platform, Kind, or Tag)",
		Tags:        []string{"Structure"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "Newline-delimited JSON (NDJSON) library digest",
				Content: map[string]*huma.MediaType{
					"application/x-ndjson": {
						Schema: &huma.Schema{Type: "string"},
					},
				},
			},
		},
	}, func(ctx context.Context, in *ExportDigestInput) (*ExportDigestOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		raw, count, err := s.structure.ExportDigestNDJSON(ctx, principalFromCtx(ctx), domain.DigestFilter{
			FolderID:          in.FolderID,
			IncludeSubfolders: in.IncludeSubfolders,
			Inbox:             in.Inbox,
			TagID:             in.TagID,
			Platform:          in.Platform,
			Kind:              domain.ItemKind(in.Kind),
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ExportDigestOutput{
			ContentType: "application/x-ndjson; charset=utf-8",
			XItemCount:  strconv.Itoa(count),
			Body:        raw,
		}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "exportStructure",
		Method:      http.MethodGet,
		Path:        "/api/v1/export/structure",
		Summary:     "Export current Folders, Tags, and active Item assignments as structure.yaml",
		Tags:        []string{"Structure"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "Declarative structure.yaml snapshot of the current library",
				Content: map[string]*huma.MediaType{
					"application/yaml": {
						Schema: &huma.Schema{Type: "string"},
					},
				},
			},
		},
	}, func(ctx context.Context, in *ExportStructureInput) (*ExportStructureOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		exp, err := s.structure.ExportStructureYAML(ctx, principalFromCtx(ctx), in.IncludeItems)
		if err != nil {
			return nil, mapError(err)
		}
		return &ExportStructureOutput{
			ContentType:       "application/yaml; charset=utf-8",
			XStructureVersion: strconv.FormatInt(exp.StructureVersion, 10),
			Body:              []byte(exp.YAML),
		}, nil
	})

	// Pending Plans
	huma.Register(s.api, huma.Operation{
		OperationID:   "createPlan",
		Method:        http.MethodPost,
		Path:          "/api/v1/plans",
		Summary:       "Validate a target structure.yaml and create the active dry-run PendingPlan (atomically superseding any prior pending draft)",
		Tags:          []string{"Plans"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusCreated,
		MaxBodyBytes:  maxPlanRequestBodyBytes,
	}, func(ctx context.Context, in *CreatePlanInput) (*PendingPlanOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		plan, err := s.structure.ProposePlan(ctx, principalFromCtx(ctx), core.ProposePlanInput{
			YAML:  in.Body.YAML,
			Title: in.Body.Title,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &PendingPlanOutput{Body: toPendingPlanDTO(plan)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "listPlans",
		Method:      http.MethodGet,
		Path:        "/api/v1/plans",
		Summary:     "List structure PendingPlans with optional status filter",
		Tags:        []string{"Plans"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ListPlansInput) (*ListPlansOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		res, err := s.structure.ListPlans(ctx, principalFromCtx(ctx), core.ListPlansInput{
			Status: in.Status,
			Limit:  in.Limit,
			Offset: in.Offset,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListPlansOutput{}
		out.Body.Plans = make([]PendingPlanSummaryDTO, 0, len(res.Plans))
		for _, p := range res.Plans {
			out.Body.Plans = append(out.Body.Plans, toPendingPlanSummaryDTO(p))
		}
		out.Body.Total = res.Total
		out.Body.Limit = res.Limit
		out.Body.Offset = res.Offset
		out.Body.CurrentStructureVersion = res.CurrentStructureVersion
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "getPlan",
		Method:      http.MethodGet,
		Path:        "/api/v1/plans/{id}",
		Summary:     "Get full PendingPlan preview data for /plans/:id (before/after trees, tag changes, move samples)",
		Tags:        []string{"Plans"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *PlanIDInput) (*PendingPlanOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		plan, err := s.structure.GetPlan(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &PendingPlanOutput{Body: toPendingPlanDTO(plan)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "applyPlan",
		Method:      http.MethodPost,
		Path:        "/api/v1/plans/{id}/apply",
		Summary:     "Atomically capture a pre-apply StructureSnapshot and apply a PendingPlan",
		Tags:        []string{"Plans"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *PlanIDInput) (*ApplyPlanOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		res, err := s.structure.ApplyPlan(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ApplyPlanOutput{}
		out.Body.Plan = toPendingPlanDTO(res.Plan)
		out.Body.Snapshot = toSnapshotSummaryDTO(res.Snapshot)
		out.Body.StructureVersion = res.StructureVersion
		out.Body.Warnings = toPlanWarningsDTO(res.Warnings)
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "discardPlan",
		Method:      http.MethodPost,
		Path:        "/api/v1/plans/{id}/discard",
		Summary:     "Discard a pending PendingPlan without modifying the library",
		Tags:        []string{"Plans"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *PlanIDInput) (*PendingPlanOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		plan, err := s.structure.DiscardPlan(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &PendingPlanOutput{Body: toPendingPlanDTO(plan)}, nil
	})

	// Structure Snapshots
	huma.Register(s.api, huma.Operation{
		OperationID: "listSnapshots",
		Method:      http.MethodGet,
		Path:        "/api/v1/snapshots",
		Summary:     "List saved StructureSnapshots in reverse chronological order",
		Tags:        []string{"Snapshots"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ListSnapshotsInput) (*ListSnapshotsOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		res, err := s.structure.ListSnapshots(ctx, principalFromCtx(ctx), in.Limit, in.Offset)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListSnapshotsOutput{}
		out.Body.Snapshots = make([]SnapshotSummaryDTO, 0, len(res.Snapshots))
		for _, snap := range res.Snapshots {
			out.Body.Snapshots = append(out.Body.Snapshots, toSnapshotSummaryDTO(snap))
		}
		out.Body.Total = res.Total
		out.Body.Limit = res.Limit
		out.Body.Offset = res.Offset
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "createSnapshot",
		Method:        http.MethodPost,
		Path:          "/api/v1/snapshots",
		Summary:       "Capture a manual StructureSnapshot of Folders, Tags, Item assignments, and Guide",
		Tags:          []string{"Snapshots"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateSnapshotInput) (*SnapshotDetailOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		snap, err := s.structure.CreateManualSnapshot(ctx, principalFromCtx(ctx), in.Body.Label)
		if err != nil {
			return nil, mapError(err)
		}
		return &SnapshotDetailOutput{Body: toSnapshotDetailDTO(snap)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "getSnapshot",
		Method:      http.MethodGet,
		Path:        "/api/v1/snapshots/{id}",
		Summary:     "Get StructureSnapshot metadata, stats, and archived Guide copy",
		Tags:        []string{"Snapshots"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *SnapshotIDInput) (*SnapshotDetailOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		snap, err := s.structure.GetSnapshot(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &SnapshotDetailOutput{Body: toSnapshotDetailDTO(snap)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "diffSnapshot",
		Method:      http.MethodGet,
		Path:        "/api/v1/snapshots/{id}/diff",
		Summary:     "Compare the current live library structure against a StructureSnapshot",
		Tags:        []string{"Snapshots"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *SnapshotIDInput) (*SnapshotDiffOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		sd, err := s.structure.DiffSnapshot(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &SnapshotDiffOutput{}
		out.Body.Snapshot = toSnapshotDetailDTO(sd.Snapshot)
		out.Body.CurrentStructureVersion = sd.CurrentStructureVersion
		out.Body.GuideChanged = sd.GuideChanged
		out.Body.ItemsMissingCount = sd.ItemsMissingCount
		out.Body.ItemsAddedSinceCount = sd.ItemsAddedSinceCount
		out.Body.Diff = toPlanDiffDTO(sd.Diff)
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "restoreSnapshot",
		Method:      http.MethodPost,
		Path:        "/api/v1/snapshots/{id}/restore",
		Summary:     "Atomically restore a StructureSnapshot after taking a pre_rollback snapshot (never touches Item Notes)",
		Tags:        []string{"Snapshots"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *RestoreSnapshotInput) (*RestoreSnapshotOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		res, err := s.structure.RestoreSnapshot(ctx, principalFromCtx(ctx), in.ID, core.RestoreSnapshotInput{
			Label:        in.Body.Label,
			RestoreGuide: in.Body.RestoreGuide,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &RestoreSnapshotOutput{}
		out.Body.RestoredSnapshot = toSnapshotSummaryDTO(res.RestoredSnapshot)
		out.Body.PreRollbackSnapshot = toSnapshotSummaryDTO(res.PreRollbackSnapshot)
		out.Body.StructureVersion = res.StructureVersion
		out.Body.Summary = toPlanDiffSummaryDTO(res.Summary)
		out.Body.GuideRestored = res.GuideRestored
		out.Body.ItemsMissingCount = res.ItemsMissingCount
		out.Body.ItemsPreservedCount = res.ItemsPreservedCount
		return out, nil
	})

	// Lightweight safe batch update (folder/tags only; structurally forbids note overwrite & deletion)
	huma.Register(s.api, huma.Operation{
		OperationID: "batchUpdateItems",
		Method:      http.MethodPost,
		Path:        "/api/v1/items/batch",
		Summary:     "Lightweight batch Folder move and Tag update for Items (supports dry_run; never touches Notes or deletes Items)",
		Tags:        []string{"Items", "Structure"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *BatchUpdateItemsInput) (*BatchUpdateItemsOutput, error) {
		if s.structure == nil {
			return nil, huma.Error503ServiceUnavailable("structure service unavailable")
		}
		res, err := s.structure.BatchUpdateItems(ctx, principalFromCtx(ctx), core.BatchUpdateItemsInput{
			ItemIDs:         in.Body.ItemIDs,
			FolderIDSet:     in.Body.FolderID.Set,
			FolderID:        in.Body.FolderID.Value,
			SetTagsSet:      in.Body.SetTags.Set,
			SetTags:         in.Body.SetTags.Value,
			AddTags:         in.Body.AddTags,
			RemoveTags:      in.Body.RemoveTags,
			CreateDraftTags: in.Body.CreateDraftTags,
			DryRun:          in.Body.DryRun,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &BatchUpdateItemsOutput{}
		out.Body.DryRun = res.DryRun
		out.Body.MatchedCount = res.MatchedCount
		out.Body.UpdatedCount = res.UpdatedCount
		out.Body.ItemsMoved = res.ItemsMoved
		out.Body.ItemsRetagged = res.ItemsRetagged
		out.Body.CreatedDraftTags = res.CreatedDraftTags
		out.Body.StructureVersion = res.StructureVersion
		out.Body.Changes = make([]BatchItemChangeDTO, 0, len(res.Changes))
		for _, ch := range res.Changes {
			out.Body.Changes = append(out.Body.Changes, BatchItemChangeDTO{
				ItemID:         ch.ItemID,
				Title:          ch.Title,
				FromFolderID:   ch.FromFolderID,
				FromFolderPath: ch.FromFolderPath,
				ToFolderID:     ch.ToFolderID,
				ToFolderPath:   ch.ToFolderPath,
				AddedTags:      ch.AddedTags,
				RemovedTags:    ch.RemovedTags,
			})
		}
		return out, nil
	})
}

// ---------- DTO Mappers ----------

func toPlanDiffSummaryDTO(s domain.PlanDiffSummary) PlanDiffSummaryDTO {
	return PlanDiffSummaryDTO{
		FoldersCreated: s.FoldersCreated,
		FoldersUpdated: s.FoldersUpdated,
		FoldersDeleted: s.FoldersDeleted,
		TagsCreated:    s.TagsCreated,
		TagsPromoted:   s.TagsPromoted,
		TagsUpdated:    s.TagsUpdated,
		TagsMerged:     s.TagsMerged,
		TagsDeleted:    s.TagsDeleted,
		ItemsMoved:     s.ItemsMoved,
		ItemsRetagged:  s.ItemsRetagged,
		TotalItemOps:   s.TotalItemOps,
	}
}

func toDiffFolderNodesDTO(nodes []domain.DiffFolderNode) []DiffFolderNodeDTO {
	out := make([]DiffFolderNodeDTO, 0, len(nodes))
	for _, n := range nodes {
		var kids []DiffFolderNodeDTO
		if len(n.Children) > 0 {
			kids = toDiffFolderNodesDTO(n.Children)
		}
		out = append(out, DiffFolderNodeDTO{
			ID:        n.ID,
			Name:      n.Name,
			Icon:      n.Icon,
			IsPrivate: n.IsPrivate,
			ItemCount: n.ItemCount,
			Change:    n.Change,
			Children:  kids,
		})
	}
	return out
}

func toPlanDiffDTO(d domain.PlanDiff) PlanDiffDTO {
	folderChanges := make([]FolderChangeDTO, 0, len(d.FolderChanges))
	for _, fc := range d.FolderChanges {
		folderChanges = append(folderChanges, FolderChangeDTO{
			Action:  fc.Action,
			ID:      fc.ID,
			OldPath: fc.OldPath,
			NewPath: fc.NewPath,
			OldName: fc.OldName,
			NewName: fc.NewName,
		})
	}
	tagChanges := make([]TagChangeDTO, 0, len(d.TagChanges))
	for _, tc := range d.TagChanges {
		tagChanges = append(tagChanges, TagChangeDTO{
			Action:        tc.Action,
			ID:            tc.ID,
			Name:          tc.Name,
			OldName:       tc.OldName,
			OldStatus:     tc.OldStatus,
			NewStatus:     tc.NewStatus,
			IntoID:        tc.IntoID,
			IntoName:      tc.IntoName,
			AddAsAlias:    tc.AddAsAlias,
			AffectedItems: tc.AffectedItems,
			Details:       tc.Details,
		})
	}
	itemMoves := make([]ItemMoveGroupDTO, 0, len(d.ItemMoves))
	for _, mg := range d.ItemMoves {
		samples := make([]ItemMoveSampleDTO, 0, len(mg.Samples))
		for _, smp := range mg.Samples {
			samples = append(samples, ItemMoveSampleDTO{
				ItemID:   smp.ItemID,
				Title:    smp.Title,
				Platform: smp.Platform,
				Kind:     string(smp.Kind),
			})
		}
		itemMoves = append(itemMoves, ItemMoveGroupDTO{
			FromFolderID:   mg.FromFolderID,
			FromFolderPath: mg.FromFolderPath,
			ToFolderID:     mg.ToFolderID,
			ToFolderPath:   mg.ToFolderPath,
			Count:          mg.Count,
			Samples:        samples,
		})
	}
	var retagSamples []ItemRetagSampleDTO
	if len(d.ItemRetagSamples) > 0 {
		retagSamples = make([]ItemRetagSampleDTO, 0, len(d.ItemRetagSamples))
		for _, rs := range d.ItemRetagSamples {
			retagSamples = append(retagSamples, ItemRetagSampleDTO{
				ItemID:      rs.ItemID,
				Title:       rs.Title,
				AddedTags:   rs.AddedTags,
				RemovedTags: rs.RemovedTags,
			})
		}
	}
	itemMode := d.ItemMode
	if itemMode == "" {
		itemMode = "partial"
	}
	return PlanDiffDTO{
		Intent:           d.Intent,
		ItemMode:         itemMode,
		Summary:          toPlanDiffSummaryDTO(d.Summary),
		BeforeTree:       toDiffFolderNodesDTO(d.BeforeTree),
		AfterTree:        toDiffFolderNodesDTO(d.AfterTree),
		FolderChanges:    folderChanges,
		TagChanges:       tagChanges,
		ItemMoves:        itemMoves,
		ItemRetagSamples: retagSamples,
		Warnings:         toPlanWarningsDTO(d.Warnings),
	}
}

func toPlanWarningsDTO(src []domain.PlanWarning) []PlanWarningDTO {
	if len(src) == 0 {
		return nil
	}
	out := make([]PlanWarningDTO, 0, len(src))
	for _, w := range src {
		out = append(out, PlanWarningDTO{
			Code:       w.Code,
			Message:    w.Message,
			ItemID:     w.ItemID,
			ItemTitle:  w.ItemTitle,
			FolderID:   w.FolderID,
			FolderName: w.FolderName,
		})
	}
	return out
}

func toPendingPlanSummaryDTO(p domain.PendingPlan) PendingPlanSummaryDTO {
	return PendingPlanSummaryDTO{
		ID:                      p.ID,
		Title:                   p.Title,
		Actor:                   p.Actor,
		Status:                  string(p.Status),
		BaseVersion:             p.BaseVersion,
		CurrentStructureVersion: p.CurrentStructureVersion,
		IsStale:                 p.IsStale,
		SnapshotID:              p.SnapshotID,
		PreviewPath:             p.PreviewPath,
		Summary:                 toPlanDiffSummaryDTO(p.Diff.Summary),
		CreatedAt:               p.CreatedAt,
		AppliedAt:               p.AppliedAt,
	}
}

func toPendingPlanDTO(p domain.PendingPlan) PendingPlanDTO {
	return PendingPlanDTO{
		ID:                      p.ID,
		Title:                   p.Title,
		Actor:                   p.Actor,
		Status:                  string(p.Status),
		BaseVersion:             p.BaseVersion,
		CurrentStructureVersion: p.CurrentStructureVersion,
		IsStale:                 p.IsStale,
		PlanYAML:                p.PlanYAML,
		Diff:                    toPlanDiffDTO(p.Diff),
		SnapshotID:              p.SnapshotID,
		PreviewPath:             p.PreviewPath,
		CreatedAt:               p.CreatedAt,
		AppliedAt:               p.AppliedAt,
	}
}

func toSnapshotStatsDTO(s domain.SnapshotStats) SnapshotStatsDTO {
	return SnapshotStatsDTO{
		FolderCount:    s.FolderCount,
		TagCount:       s.TagCount,
		FormalTagCount: s.FormalTagCount,
		DraftTagCount:  s.DraftTagCount,
		ItemCount:      s.ItemCount,
		InboxItemCount: s.InboxItemCount,
		SmartListCount: s.SmartListCount,
	}
}

func toSnapshotSummaryDTO(snap domain.StructureSnapshot) SnapshotSummaryDTO {
	return SnapshotSummaryDTO{
		ID:               snap.ID,
		Label:            snap.Label,
		Trigger:          string(snap.Trigger),
		PlanID:           snap.PlanID,
		StructureVersion: snap.StructureVersion,
		Stats:            toSnapshotStatsDTO(snap.Stats),
		CreatedAt:        snap.CreatedAt,
	}
}

func toSnapshotDetailDTO(snap domain.StructureSnapshot) SnapshotDetailDTO {
	return SnapshotDetailDTO{
		SnapshotSummaryDTO: toSnapshotSummaryDTO(snap),
		GuideMarkdown:      snap.GuideMarkdown,
	}
}
