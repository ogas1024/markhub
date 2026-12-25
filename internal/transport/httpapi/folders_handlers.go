package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

type FolderDTO struct {
	ID               string    `json:"id"`
	ParentID         *string   `json:"parent_id,omitempty"`
	Name             string    `json:"name"`
	Icon             string    `json:"icon"`
	SortOrder        int64     `json:"sort_order"`
	IsPrivate        bool      `json:"is_private"`
	ItemCount        int64     `json:"item_count"`
	SubtreeItemCount int64     `json:"subtree_item_count"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type FolderTreeNodeDTO struct {
	FolderDTO
	Children []FolderTreeNodeDTO `json:"children"`
}

type ListFoldersOutput struct {
	Body struct {
		StructureVersion int64               `json:"structure_version"`
		InboxCount       int64               `json:"inbox_count"`
		TrashCount       int64               `json:"trash_count"`
		Folders          []FolderDTO         `json:"folders"`
		Tree             []FolderTreeNodeDTO `json:"tree"`
	}
}

type FolderOutput struct {
	Body FolderDTO
}

type CreateFolderInput struct {
	Body struct {
		ParentID  *string `json:"parent_id,omitempty"`
		Name      string  `json:"name" minLength:"1" maxLength:"128"`
		Icon      string  `json:"icon,omitempty" maxLength:"64"`
		SortOrder int64   `json:"sort_order,omitempty"`
		IsPrivate bool    `json:"is_private,omitempty"`
	}
}

type UpdateFolderInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		ParentID  PatchString `json:"parent_id,omitempty" required:"false"`
		Name      *string     `json:"name,omitempty" minLength:"1" maxLength:"128"`
		Icon      *string     `json:"icon,omitempty" maxLength:"64"`
		SortOrder *int64      `json:"sort_order,omitempty"`
		IsPrivate *bool       `json:"is_private,omitempty"`
	}
}

type FolderIDInput struct {
	ID string `path:"id" minLength:"1"`
}

type MergeFolderInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		TargetFolderID string `json:"target_folder_id" minLength:"1"`
	}
}

type ReorderFoldersInput struct {
	Body struct {
		ParentID   PatchString `json:"parent_id,omitempty" required:"false" doc:"Target parent Folder ID, or null/omitted for root level."`
		OrderedIDs []string    `json:"ordered_ids" minItems:"1" doc:"Ordered sibling Folder IDs to place under parent_id (reparenting any moved folder atomically)."`
	}
}

func (s *Server) registerFolderRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "listFolders",
		Method:      http.MethodGet,
		Path:        "/api/v1/folders",
		Summary:     "List nested Folder tree with Inbox, Trash, and per-folder Item counts",
		Tags:        []string{"Folders"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*ListFoldersOutput, error) {
		res, err := s.lib.GetFolderTree(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return toListFoldersOutput(res), nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "createFolder",
		Method:        http.MethodPost,
		Path:          "/api/v1/folders",
		Summary:       "Create a Folder in the nested directory tree",
		Tags:          []string{"Folders"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateFolderInput) (*FolderOutput, error) {
		folder, err := s.lib.CreateFolder(ctx, principalFromCtx(ctx), core.CreateFolderInput{
			ParentID:  in.Body.ParentID,
			Name:      in.Body.Name,
			Icon:      in.Body.Icon,
			SortOrder: in.Body.SortOrder,
			IsPrivate: in.Body.IsPrivate,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &FolderOutput{Body: toFolderDTO(folder)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "updateFolder",
		Method:      http.MethodPatch,
		Path:        "/api/v1/folders/{id}",
		Summary:     "Rename, move, sort, or toggle privacy on a Folder",
		Tags:        []string{"Folders"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *UpdateFolderInput) (*FolderOutput, error) {
		folder, err := s.lib.UpdateFolder(ctx, principalFromCtx(ctx), in.ID, core.UpdateFolderInput{
			ParentIDSet: in.Body.ParentID.Set,
			ParentID:    in.Body.ParentID.Value,
			Name:        in.Body.Name,
			Icon:        in.Body.Icon,
			SortOrder:   in.Body.SortOrder,
			IsPrivate:   in.Body.IsPrivate,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &FolderOutput{Body: toFolderDTO(folder)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "deleteFolder",
		Method:      http.MethodDelete,
		Path:        "/api/v1/folders/{id}",
		Summary:     "Delete a leaf Folder and move its Items to Inbox",
		Tags:        []string{"Folders"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *FolderIDInput) (*OKOutput, error) {
		if err := s.lib.DeleteFolder(ctx, principalFromCtx(ctx), in.ID); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "mergeFolder",
		Method:      http.MethodPost,
		Path:        "/api/v1/folders/{id}/merge",
		Summary:     "Merge a Folder and its Items/subfolders into a target Folder",
		Tags:        []string{"Folders"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *MergeFolderInput) (*FolderOutput, error) {
		folder, err := s.lib.MergeFolder(ctx, principalFromCtx(ctx), in.ID, in.Body.TargetFolderID)
		if err != nil {
			return nil, mapError(err)
		}
		return &FolderOutput{Body: toFolderDTO(folder)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "reorderFolders",
		Method:      http.MethodPost,
		Path:        "/api/v1/folders/reorder",
		Summary:     "Atomically reparent and reorder sibling Folders under a target parent",
		Tags:        []string{"Folders"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *ReorderFoldersInput) (*ListFoldersOutput, error) {
		res, err := s.lib.ReorderFolders(ctx, principalFromCtx(ctx), core.ReorderFoldersInput{
			ParentID:   in.Body.ParentID.Value,
			OrderedIDs: in.Body.OrderedIDs,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return toListFoldersOutput(res), nil
	})
}

func toListFoldersOutput(res domain.FolderTreeResponse) *ListFoldersOutput {
	out := &ListFoldersOutput{}
	out.Body.StructureVersion = res.StructureVersion
	out.Body.InboxCount = res.InboxCount
	out.Body.TrashCount = res.TrashCount
	out.Body.Folders = make([]FolderDTO, 0, len(res.Folders))
	for _, f := range res.Folders {
		out.Body.Folders = append(out.Body.Folders, toFolderSummaryDTO(f))
	}
	out.Body.Tree = toFolderTreeNodeDTOs(res.Tree)
	return out
}

func toFolderDTO(f domain.Folder) FolderDTO {
	return FolderDTO{
		ID:        f.ID,
		ParentID:  f.ParentID,
		Name:      f.Name,
		Icon:      f.Icon,
		SortOrder: f.SortOrder,
		IsPrivate: f.IsPrivate,
		CreatedAt: f.CreatedAt,
		UpdatedAt: f.UpdatedAt,
	}
}

func toFolderSummaryDTO(fs domain.FolderSummary) FolderDTO {
	dto := toFolderDTO(fs.Folder)
	dto.ItemCount = fs.ItemCount
	dto.SubtreeItemCount = fs.SubtreeItemCount
	return dto
}

func toFolderTreeNodeDTOs(nodes []domain.FolderTreeNode) []FolderTreeNodeDTO {
	out := make([]FolderTreeNodeDTO, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, FolderTreeNodeDTO{
			FolderDTO: toFolderSummaryDTO(n.FolderSummary),
			Children:  toFolderTreeNodeDTOs(n.Children),
		})
	}
	return out
}
