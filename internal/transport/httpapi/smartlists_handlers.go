package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

type SmartListNodeDTO struct {
	And               []SmartListNodeDTO `json:"and,omitempty"`
	Or                []SmartListNodeDTO `json:"or,omitempty"`
	Not               *SmartListNodeDTO  `json:"not,omitempty"`
	Field             string             `json:"field,omitempty"`
	Op                string             `json:"op,omitempty"`
	Value             any                `json:"value,omitempty"`
	IncludeSubfolders *bool              `json:"include_subfolders,omitempty"`
	IncludeChildTags  *bool              `json:"include_child_tags,omitempty"`
}

type SmartListDTO struct {
	ID                string           `json:"id"`
	ParentID          *string          `json:"parent_id,omitempty"`
	Name              string           `json:"name"`
	Icon              string           `json:"icon"`
	QueryAST          SmartListNodeDTO `json:"query_ast"`
	EffectiveQueryAST SmartListNodeDTO `json:"effective_query_ast"`
	QueryText         string           `json:"query_text"`
	EffectiveText     string           `json:"effective_text"`
	ViewMode          string           `json:"view_mode" enum:"list,card,table"`
	SortBy            string           `json:"sort_by" enum:"created_at,updated_at,source_created_at,title,stars,duration"`
	SortDir           string           `json:"sort_dir" enum:"asc,desc"`
	SortOrder         int64            `json:"sort_order"`
	ItemCount         int64            `json:"item_count"`
	MissingFolderIDs  []string         `json:"missing_folder_ids,omitempty"`
	MissingTagIDs     []string         `json:"missing_tag_ids,omitempty"`
	CreatedAt         time.Time        `json:"created_at"`
	UpdatedAt         time.Time        `json:"updated_at"`
}

type SmartListTreeNodeDTO struct {
	SmartListDTO
	Children []SmartListTreeNodeDTO `json:"children"`
}

type ListSmartListsOutput struct {
	Body struct {
		SmartLists []SmartListDTO         `json:"smartlists"`
		Tree       []SmartListTreeNodeDTO `json:"tree"`
	}
}

type SmartListOutput struct {
	Body SmartListDTO
}

type SmartListIDInput struct {
	ID string `path:"id" minLength:"1"`
}

type CreateSmartListInput struct {
	Body struct {
		ParentID  *string           `json:"parent_id,omitempty"`
		Name      string            `json:"name" minLength:"1" maxLength:"128"`
		Icon      string            `json:"icon,omitempty" maxLength:"64"`
		QueryAST  *SmartListNodeDTO `json:"query_ast,omitempty"`
		QueryText string            `json:"query_text,omitempty" maxLength:"2048" doc:"Optional human-readable query expression (e.g. 'platform=bilibili AND kind=video AND tag=tech/soft-router'); resolved to internal IDs on save."`
		ViewMode  string            `json:"view_mode,omitempty" enum:"list,card,table" doc:"Optional default layout; inferred from effective query kind when omitted (video->card, repo->table, else list)."`
		SortBy    string            `json:"sort_by,omitempty" enum:"created_at,updated_at,source_created_at,title,stars,duration"`
		SortDir   string            `json:"sort_dir,omitempty" enum:"asc,desc"`
		SortOrder int64             `json:"sort_order,omitempty"`
	}
}

type UpdateSmartListInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		ParentID  PatchString       `json:"parent_id,omitempty" required:"false"`
		Name      *string           `json:"name,omitempty" minLength:"1" maxLength:"128"`
		Icon      *string           `json:"icon,omitempty" maxLength:"64"`
		QueryAST  *SmartListNodeDTO `json:"query_ast,omitempty"`
		QueryText *string           `json:"query_text,omitempty" maxLength:"2048"`
		ViewMode  *string           `json:"view_mode,omitempty" enum:"list,card,table"`
		SortBy    *string           `json:"sort_by,omitempty" enum:"created_at,updated_at,source_created_at,title,stars,duration"`
		SortDir   *string           `json:"sort_dir,omitempty" enum:"asc,desc"`
		SortOrder *int64            `json:"sort_order,omitempty"`
	}
}

type ListSmartListItemsInput struct {
	ID      string `path:"id" minLength:"1"`
	Query   string `query:"q" doc:"Optional extra ad-hoc metadata search layered on top of this SmartList"`
	SortBy  string `query:"sort_by" enum:"created_at,updated_at,source_created_at,title,stars,duration"`
	SortDir string `query:"sort_dir" enum:"asc,desc"`
	Limit   int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
	Offset  int    `query:"offset" default:"0" minimum:"0"`
}

type ListSmartListItemsOutput struct {
	Body struct {
		SmartList SmartListDTO `json:"smartlist"`
		Items     []ItemDTO    `json:"items"`
		Total     int64        `json:"total"`
		Limit     int          `json:"limit"`
		Offset    int          `json:"offset"`
	}
}

type PreviewSmartListInput struct {
	Body struct {
		ParentID  *string           `json:"parent_id,omitempty"`
		QueryAST  *SmartListNodeDTO `json:"query_ast,omitempty"`
		QueryText string            `json:"query_text,omitempty" maxLength:"2048"`
		SortBy    string            `json:"sort_by,omitempty" enum:"created_at,updated_at,source_created_at,title,stars,duration"`
		SortDir   string            `json:"sort_dir,omitempty" enum:"asc,desc"`
		Limit     int               `json:"limit,omitempty" minimum:"1" maximum:"200"`
		Offset    int               `json:"offset,omitempty" minimum:"0"`
	}
}

type PreviewSmartListOutput struct {
	Body struct {
		QueryAST          SmartListNodeDTO `json:"query_ast"`
		EffectiveQueryAST SmartListNodeDTO `json:"effective_query_ast"`
		QueryText         string           `json:"query_text"`
		EffectiveText     string           `json:"effective_text"`
		InferredViewMode  string           `json:"inferred_view_mode" enum:"list,card,table"`
		Items             []ItemDTO        `json:"items"`
		Total             int64            `json:"total"`
		Limit             int              `json:"limit"`
		Offset            int              `json:"offset"`
	}
}

func (s *Server) registerSmartListRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "listSmartLists",
		Method:      http.MethodGet,
		Path:        "/api/v1/smartlists",
		Summary:     "List nested stateless SmartList query views with live Item counts",
		Tags:        []string{"SmartLists"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*ListSmartListsOutput, error) {
		res, err := s.lib.ListSmartLists(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListSmartListsOutput{}
		out.Body.SmartLists = make([]SmartListDTO, 0, len(res.SmartLists))
		for _, sm := range res.SmartLists {
			out.Body.SmartLists = append(out.Body.SmartLists, toSmartListDTO(sm))
		}
		out.Body.Tree = toSmartListTreeNodeDTOs(res.Tree)
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "createSmartList",
		Method:        http.MethodPost,
		Path:          "/api/v1/smartlists",
		Summary:       "Create a stateless SmartList query view (binds Folders and Tags by stable internal IDs)",
		Tags:          []string{"SmartLists"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateSmartListInput) (*SmartListOutput, error) {
		var astPtr *domain.SmartListNode
		if in.Body.QueryAST != nil {
			n := fromSmartListNodeDTO(*in.Body.QueryAST)
			astPtr = &n
		}
		sm, err := s.lib.CreateSmartList(ctx, principalFromCtx(ctx), core.CreateSmartListInput{
			ParentID:  in.Body.ParentID,
			Name:      in.Body.Name,
			Icon:      in.Body.Icon,
			QueryAST:  astPtr,
			QueryText: in.Body.QueryText,
			ViewMode:  domain.SmartListViewMode(in.Body.ViewMode),
			SortBy:    in.Body.SortBy,
			SortDir:   in.Body.SortDir,
			SortOrder: in.Body.SortOrder,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &SmartListOutput{Body: toSmartListDTO(sm)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "previewSmartList",
		Method:      http.MethodPost,
		Path:        "/api/v1/smartlists/preview",
		Summary:     "Preview a draft SmartList query AST or expression without persisting",
		Tags:        []string{"SmartLists"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *PreviewSmartListInput) (*PreviewSmartListOutput, error) {
		var astPtr *domain.SmartListNode
		if in.Body.QueryAST != nil {
			n := fromSmartListNodeDTO(*in.Body.QueryAST)
			astPtr = &n
		}
		res, err := s.lib.PreviewSmartList(ctx, principalFromCtx(ctx), core.PreviewSmartListInput{
			ParentID:  in.Body.ParentID,
			QueryAST:  astPtr,
			QueryText: in.Body.QueryText,
			SortBy:    in.Body.SortBy,
			SortDir:   in.Body.SortDir,
			Limit:     in.Body.Limit,
			Offset:    in.Body.Offset,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &PreviewSmartListOutput{}
		out.Body.QueryAST = toSmartListNodeDTO(res.QueryAST)
		out.Body.EffectiveQueryAST = toSmartListNodeDTO(res.EffectiveQueryAST)
		out.Body.QueryText = res.QueryText
		out.Body.EffectiveText = res.EffectiveText
		out.Body.InferredViewMode = string(res.InferredViewMode)
		out.Body.Items = make([]ItemDTO, 0, len(res.Items))
		for _, it := range res.Items {
			out.Body.Items = append(out.Body.Items, toItemDTO(it))
		}
		out.Body.Total = res.Total
		out.Body.Limit = res.Limit
		out.Body.Offset = res.Offset
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "getSmartList",
		Method:      http.MethodGet,
		Path:        "/api/v1/smartlists/{id}",
		Summary:     "Get a single SmartList with inherited effective query and live Item count",
		Tags:        []string{"SmartLists"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *SmartListIDInput) (*SmartListOutput, error) {
		sm, err := s.lib.GetSmartList(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &SmartListOutput{Body: toSmartListDTO(sm)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "updateSmartList",
		Method:      http.MethodPatch,
		Path:        "/api/v1/smartlists/{id}",
		Summary:     "Update a SmartList's name, parent, query, display mode, or sort order",
		Tags:        []string{"SmartLists"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *UpdateSmartListInput) (*SmartListOutput, error) {
		var astPtr *domain.SmartListNode
		if in.Body.QueryAST != nil {
			n := fromSmartListNodeDTO(*in.Body.QueryAST)
			astPtr = &n
		}
		var vmPtr *domain.SmartListViewMode
		if in.Body.ViewMode != nil {
			vm := domain.SmartListViewMode(*in.Body.ViewMode)
			vmPtr = &vm
		}
		sm, err := s.lib.UpdateSmartList(ctx, principalFromCtx(ctx), in.ID, core.UpdateSmartListInput{
			ParentIDSet: in.Body.ParentID.Set,
			ParentID:    in.Body.ParentID.Value,
			Name:        in.Body.Name,
			Icon:        in.Body.Icon,
			QueryAST:    astPtr,
			QueryText:   in.Body.QueryText,
			ViewMode:    vmPtr,
			SortBy:      in.Body.SortBy,
			SortDir:     in.Body.SortDir,
			SortOrder:   in.Body.SortOrder,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &SmartListOutput{Body: toSmartListDTO(sm)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "deleteSmartList",
		Method:      http.MethodDelete,
		Path:        "/api/v1/smartlists/{id}",
		Summary:     "Delete a SmartList (cascades to nested child SmartLists; never deletes Items)",
		Tags:        []string{"SmartLists"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *SmartListIDInput) (*OKOutput, error) {
		if err := s.lib.DeleteSmartList(ctx, principalFromCtx(ctx), in.ID); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "listSmartListItems",
		Method:      http.MethodGet,
		Path:        "/api/v1/smartlists/{id}/items",
		Summary:     "Execute a SmartList pure query (parent chain AND self) and return matching Items",
		Tags:        []string{"SmartLists"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ListSmartListItemsInput) (*ListSmartListItemsOutput, error) {
		res, err := s.lib.ExecuteSmartList(ctx, principalFromCtx(ctx), in.ID, domain.SmartListQueryOptions{
			ExtraQuery: in.Query,
			SortBy:     in.SortBy,
			SortDir:    in.SortDir,
			Limit:      in.Limit,
			Offset:     in.Offset,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListSmartListItemsOutput{}
		out.Body.SmartList = toSmartListDTO(res.SmartList)
		out.Body.Items = make([]ItemDTO, 0, len(res.Items))
		for _, it := range res.Items {
			out.Body.Items = append(out.Body.Items, toItemDTO(it))
		}
		out.Body.Total = res.Total
		out.Body.Limit = res.Limit
		out.Body.Offset = res.Offset
		return out, nil
	})
}

func toSmartListNodeDTO(n domain.SmartListNode) SmartListNodeDTO {
	dto := SmartListNodeDTO{
		Field:             n.Field,
		Op:                n.Op,
		Value:             n.Value,
		IncludeSubfolders: n.IncludeSubfolders,
		IncludeChildTags:  n.IncludeChildTags,
	}
	if len(n.And) > 0 {
		dto.And = make([]SmartListNodeDTO, 0, len(n.And))
		for _, c := range n.And {
			if c != nil {
				dto.And = append(dto.And, toSmartListNodeDTO(*c))
			}
		}
	}
	if len(n.Or) > 0 {
		dto.Or = make([]SmartListNodeDTO, 0, len(n.Or))
		for _, c := range n.Or {
			if c != nil {
				dto.Or = append(dto.Or, toSmartListNodeDTO(*c))
			}
		}
	}
	if n.Not != nil {
		notDTO := toSmartListNodeDTO(*n.Not)
		dto.Not = &notDTO
	}
	return dto
}

func fromSmartListNodeDTO(dto SmartListNodeDTO) domain.SmartListNode {
	n := domain.SmartListNode{
		Field:             dto.Field,
		Op:                dto.Op,
		Value:             dto.Value,
		IncludeSubfolders: dto.IncludeSubfolders,
		IncludeChildTags:  dto.IncludeChildTags,
	}
	if dto.And != nil {
		n.And = make([]*domain.SmartListNode, 0, len(dto.And))
		for _, c := range dto.And {
			child := fromSmartListNodeDTO(c)
			n.And = append(n.And, &child)
		}
	}
	if dto.Or != nil {
		n.Or = make([]*domain.SmartListNode, 0, len(dto.Or))
		for _, c := range dto.Or {
			child := fromSmartListNodeDTO(c)
			n.Or = append(n.Or, &child)
		}
	}
	if dto.Not != nil {
		child := fromSmartListNodeDTO(*dto.Not)
		n.Not = &child
	}
	return n
}

func toSmartListDTO(sm domain.SmartListSummary) SmartListDTO {
	return SmartListDTO{
		ID:                sm.ID,
		ParentID:          sm.ParentID,
		Name:              sm.Name,
		Icon:              sm.Icon,
		QueryAST:          toSmartListNodeDTO(sm.QueryAST),
		EffectiveQueryAST: toSmartListNodeDTO(sm.EffectiveQueryAST),
		QueryText:         sm.QueryText,
		EffectiveText:     sm.EffectiveText,
		ViewMode:          string(sm.ViewMode),
		SortBy:            sm.SortBy,
		SortDir:           sm.SortDir,
		SortOrder:         sm.SortOrder,
		ItemCount:         sm.ItemCount,
		MissingFolderIDs:  sm.MissingFolderIDs,
		MissingTagIDs:     sm.MissingTagIDs,
		CreatedAt:         sm.CreatedAt,
		UpdatedAt:         sm.UpdatedAt,
	}
}

func toSmartListTreeNodeDTOs(nodes []domain.SmartListTreeNode) []SmartListTreeNodeDTO {
	out := make([]SmartListTreeNodeDTO, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, SmartListTreeNodeDTO{
			SmartListDTO: toSmartListDTO(n.SmartListSummary),
			Children:     toSmartListTreeNodeDTOs(n.Children),
		})
	}
	return out
}
