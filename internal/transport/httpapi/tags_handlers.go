package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

type TagDTO struct {
	ID             string    `json:"id"`
	ParentID       *string   `json:"parent_id,omitempty"`
	NameEN         string    `json:"name_en"`
	NameZH         string    `json:"name_zh"`
	Aliases        []string  `json:"aliases"`
	Status         string    `json:"status" enum:"formal,draft"`
	Description    string    `json:"description"`
	ItemCount      int64     `json:"item_count,omitempty"`
	TotalItemCount int64     `json:"total_item_count,omitempty"`
	MatchedBy      string    `json:"matched_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type DraftTagStatsDTO struct {
	FormalCount       int64      `json:"formal_count"`
	DraftCount        int64      `json:"draft_count"`
	OverdueDraftCount int64      `json:"overdue_draft_count"`
	NeedsCleanup      bool       `json:"needs_cleanup"`
	OldestDraftAt     *time.Time `json:"oldest_draft_at,omitempty"`
}

type ListTagsInput struct {
	Query  string `query:"q" doc:"Bilingual search across name_en, name_zh, and aliases"`
	Status string `query:"status" enum:"formal,draft" doc:"Optional filter by tag status"`
}

type ListTagsOutput struct {
	Body struct {
		Tags  []TagDTO         `json:"tags"`
		Stats DraftTagStatsDTO `json:"stats"`
	}
}

type TagOutput struct {
	Body TagDTO
}

type CreateTagInput struct {
	Body struct {
		ParentID    *string  `json:"parent_id,omitempty"`
		NameEN      string   `json:"name_en,omitempty" maxLength:"128"`
		NameZH      string   `json:"name_zh,omitempty" maxLength:"128"`
		Aliases     []string `json:"aliases,omitempty"`
		Status      string   `json:"status,omitempty" enum:"formal,draft"`
		Description string   `json:"description,omitempty" maxLength:"512"`
	}
}

type UpdateTagInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		ParentID    PatchString      `json:"parent_id,omitempty" required:"false"`
		NameEN      *string          `json:"name_en,omitempty" minLength:"1" maxLength:"128"`
		NameZH      *string          `json:"name_zh,omitempty" maxLength:"128"`
		Aliases     PatchStringSlice `json:"aliases,omitempty" required:"false"`
		Status      *string          `json:"status,omitempty" enum:"formal,draft"`
		Description *string          `json:"description,omitempty" maxLength:"512"`
	}
}

type TagIDInput struct {
	ID string `path:"id" minLength:"1"`
}

type MergeTagInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		TargetTagID string `json:"target_tag_id" minLength:"1"`
		AddAsAlias  bool   `json:"add_as_alias,omitempty"`
	}
}

func (s *Server) registerTagRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "listTags",
		Method:      http.MethodGet,
		Path:        "/api/v1/tags",
		Summary:     "List or search bilingual Tags (matching name_en, name_zh, and aliases) with Draft Tag reminder stats",
		Tags:        []string{"Tags"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ListTagsInput) (*ListTagsOutput, error) {
		res, err := s.lib.ListTags(ctx, principalFromCtx(ctx), core.ListTagsInput{
			Query:  in.Query,
			Status: in.Status,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListTagsOutput{}
		out.Body.Tags = make([]TagDTO, 0, len(res.Tags))
		for _, t := range res.Tags {
			out.Body.Tags = append(out.Body.Tags, toTagSummaryDTO(t))
		}
		out.Body.Stats = DraftTagStatsDTO{
			FormalCount:       res.Stats.FormalCount,
			DraftCount:        res.Stats.DraftCount,
			OverdueDraftCount: res.Stats.OverdueDraftCount,
			NeedsCleanup:      res.Stats.NeedsCleanup,
			OldestDraftAt:     res.Stats.OldestDraftAt,
		}
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "createTag",
		Method:        http.MethodPost,
		Path:          "/api/v1/tags",
		Summary:       "Create a bilingual Formal or Draft Tag (max depth 2)",
		Tags:          []string{"Tags"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateTagInput) (*TagOutput, error) {
		tag, err := s.lib.CreateTag(ctx, principalFromCtx(ctx), core.CreateTagInput{
			ParentID:    in.Body.ParentID,
			NameEN:      in.Body.NameEN,
			NameZH:      in.Body.NameZH,
			Aliases:     in.Body.Aliases,
			Status:      domain.TagStatus(in.Body.Status),
			Description: in.Body.Description,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &TagOutput{Body: toTagDTO(tag)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "updateTag",
		Method:      http.MethodPatch,
		Path:        "/api/v1/tags/{id}",
		Summary:     "Update a Tag's bilingual names, aliases, parent, status, or description",
		Tags:        []string{"Tags"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *UpdateTagInput) (*TagOutput, error) {
		var statusPtr *domain.TagStatus
		if in.Body.Status != nil {
			st := domain.TagStatus(*in.Body.Status)
			statusPtr = &st
		}
		tag, err := s.lib.UpdateTag(ctx, principalFromCtx(ctx), in.ID, core.UpdateTagInput{
			ParentIDSet: in.Body.ParentID.Set,
			ParentID:    in.Body.ParentID.Value,
			NameEN:      in.Body.NameEN,
			NameZH:      in.Body.NameZH,
			Aliases:     in.Body.Aliases.Value,
			AliasesSet:  in.Body.Aliases.Set,
			Status:      statusPtr,
			Description: in.Body.Description,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &TagOutput{Body: toTagDTO(tag)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "deleteTag",
		Method:      http.MethodDelete,
		Path:        "/api/v1/tags/{id}",
		Summary:     "Delete a Tag and detach it from Items",
		Tags:        []string{"Tags"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *TagIDInput) (*OKOutput, error) {
		if err := s.lib.DeleteTag(ctx, principalFromCtx(ctx), in.ID); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "mergeTag",
		Method:      http.MethodPost,
		Path:        "/api/v1/tags/{id}/merge",
		Summary:     "Merge a Tag into a target Tag, migrating Items, optional aliases, and SmartList ID references",
		Tags:        []string{"Tags"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *MergeTagInput) (*TagOutput, error) {
		tag, err := s.lib.MergeTag(ctx, principalFromCtx(ctx), in.ID, core.MergeTagInput{
			TargetTagID: in.Body.TargetTagID,
			AddAsAlias:  in.Body.AddAsAlias,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &TagOutput{Body: toTagDTO(tag)}, nil
	})
}

func toTagDTO(t domain.Tag) TagDTO {
	aliases := t.Aliases
	if aliases == nil {
		aliases = []string{}
	}
	return TagDTO{
		ID:          t.ID,
		ParentID:    t.ParentID,
		NameEN:      t.NameEN,
		NameZH:      t.NameZH,
		Aliases:     aliases,
		Status:      string(t.Status),
		Description: t.Description,
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}

func toTagSummaryDTO(ts domain.TagSummary) TagDTO {
	dto := toTagDTO(ts.Tag)
	dto.ItemCount = ts.ItemCount
	dto.TotalItemCount = ts.TotalItemCount
	dto.MatchedBy = ts.MatchedBy
	return dto
}
