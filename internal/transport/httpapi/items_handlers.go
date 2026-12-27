package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

type TextRangeDTO struct {
	Start int `json:"start" doc:"Inclusive rune start offset inside snippet"`
	End   int `json:"end" doc:"Exclusive rune end offset inside snippet"`
}

type SearchMatchDTO struct {
	Field   string         `json:"field" enum:"title,tags,tag_alias,note,keywords,readme,meta,ai_summary,url"`
	Snippet string         `json:"snippet"`
	Ranges  []TextRangeDTO `json:"ranges,omitempty"`
}

type ItemDTO struct {
	ID                 string           `json:"id"`
	URL                string           `json:"url"`
	CanonicalKey       string           `json:"canonical_key"`
	Platform           string           `json:"platform"`
	Kind               string           `json:"kind" enum:"video,repo,account,link"`
	ExternalID         *string          `json:"external_id,omitempty"`
	Title              string           `json:"title"`
	OriginalTitle      string           `json:"original_title"`
	Note               string           `json:"note"`
	FolderID           *string          `json:"folder_id,omitempty"`
	FolderName         string           `json:"folder_name,omitempty"`
	ThumbnailPath      string           `json:"thumbnail_path,omitempty"`
	ThumbnailSourceURL string           `json:"thumbnail_source_url,omitempty"`
	AISummary          string           `json:"ai_summary,omitempty"`
	Keywords           string           `json:"keywords,omitempty"`
	Meta               map[string]any   `json:"meta"`
	CaptureChannel     string           `json:"capture_channel" enum:"web,extension,import,tg_bot,api"`
	SourceCreatedAt    *time.Time       `json:"source_created_at,omitempty"`
	CreatedAt          time.Time        `json:"created_at"`
	UpdatedAt          time.Time        `json:"updated_at"`
	DeletedAt          *time.Time       `json:"deleted_at,omitempty"`
	Tags               []TagDTO         `json:"tags"`
	Matches            []SearchMatchDTO `json:"matches,omitempty"`
}

type TombstoneDTO struct {
	ID            string    `json:"id"`
	CanonicalKey  string    `json:"canonical_key"`
	Platform      string    `json:"platform"`
	ExternalID    *string   `json:"external_id,omitempty"`
	TitleSnapshot string    `json:"title_snapshot"`
	URLSnapshot   string    `json:"url_snapshot"`
	DeletedAt     time.Time `json:"deleted_at"`
}

type ListItemsInput struct {
	FolderID          string `query:"folder_id"`
	IncludeSubfolders bool   `query:"include_subfolders" default:"true"`
	Inbox             bool   `query:"inbox"`
	Trash             bool   `query:"trash"`
	TagID             string `query:"tag_id"`
	Platform          string `query:"platform"`
	Kind              string `query:"kind" enum:"video,repo,account,link"`
	Query             string `query:"q"`
	SortBy            string `query:"sort_by" enum:"created_at,updated_at,title,source_created_at" default:"created_at"`
	SortDir           string `query:"sort_dir" enum:"asc,desc" default:"desc"`
	Limit             int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
	Offset            int    `query:"offset" default:"0" minimum:"0"`
}

type ListItemsOutput struct {
	Body struct {
		Items  []ItemDTO `json:"items"`
		Total  int64     `json:"total"`
		Limit  int       `json:"limit"`
		Offset int       `json:"offset"`
	}
}

type ItemOutput struct {
	Body ItemDTO
}

type CreateItemInput struct {
	Body struct {
		URL                string         `json:"url" minLength:"1" maxLength:"4096"`
		Title              string         `json:"title,omitempty" maxLength:"512"`
		OriginalTitle      string         `json:"original_title,omitempty" maxLength:"512"`
		Note               string         `json:"note,omitempty"`
		FolderID           *string        `json:"folder_id,omitempty"`
		TagIDs             []string       `json:"tag_ids,omitempty"`
		TagNames           []string       `json:"tag_names,omitempty" doc:"Tag names or aliases; unknown names zero-friction create Draft Tags."`
		ExternalID         *string        `json:"external_id,omitempty" maxLength:"256"`
		ThumbnailSourceURL string         `json:"thumbnail_source_url,omitempty" maxLength:"4096"`
		Keywords           string         `json:"keywords,omitempty"`
		Meta               map[string]any `json:"meta,omitempty"`
		CaptureChannel     string         `json:"capture_channel,omitempty" enum:"web,extension,import,tg_bot,api"`
		SourceCreatedAt    *time.Time     `json:"source_created_at,omitempty"`
		AppendHintToNote   bool           `json:"append_hint_to_note,omitempty" doc:"When hitting a duplicate URL with video part/timestamp or floor hints, append them to the existing Item note."`
	}
}

type IngestItemInput struct {
	Body struct {
		URL              string   `json:"url" minLength:"1" maxLength:"4096"`
		Title            string   `json:"title,omitempty" maxLength:"512"`
		Note             string   `json:"note,omitempty"`
		Tags             []string `json:"tags,omitempty"`
		FolderID         *string  `json:"folder_id,omitempty"`
		Channel          string   `json:"channel,omitempty" enum:"web,extension,import,tg_bot,api"`
		AppendHintToNote bool     `json:"append_hint_to_note,omitempty"`
	}
}

type CreateItemBody struct {
	Duplicate           bool              `json:"duplicate"`
	Item                ItemDTO           `json:"item"`
	Hints               map[string]string `json:"hints,omitempty"`
	SuggestedNoteAppend string            `json:"suggested_note_append,omitempty"`
}

type CreateItemOutput struct {
	Status int
	Body   CreateItemBody
}

type UpdateItemInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		URL                *string          `json:"url,omitempty" minLength:"1" maxLength:"4096"`
		Title              *string          `json:"title,omitempty" minLength:"1" maxLength:"512"`
		Note               *string          `json:"note,omitempty"`
		AppendNote         *string          `json:"append_note,omitempty"`
		FolderID           PatchString      `json:"folder_id,omitempty" required:"false"`
		ExternalID         PatchString      `json:"external_id,omitempty" required:"false"`
		ThumbnailSourceURL *string          `json:"thumbnail_source_url,omitempty" maxLength:"4096"`
		Keywords           *string          `json:"keywords,omitempty"`
		Meta               map[string]any   `json:"meta,omitempty"`
		TagIDs             PatchStringSlice `json:"tag_ids,omitempty" required:"false"`
		TagNames           PatchStringSlice `json:"tag_names,omitempty" required:"false"`
		AddTagIDs          []string         `json:"add_tag_ids,omitempty"`
		AddTagNames        []string         `json:"add_tag_names,omitempty"`
		RemoveTagIDs       []string         `json:"remove_tag_ids,omitempty"`
	}
}

type ItemIDInput struct {
	ID string `path:"id" minLength:"1"`
}

type CheckURLInput struct {
	Body struct {
		URL        string `json:"url" minLength:"1" maxLength:"4096"`
		ExternalID string `json:"external_id,omitempty" maxLength:"256"`
	}
}

type ProbeTitleInput struct {
	Body struct {
		URL string `json:"url" minLength:"1" maxLength:"4096"`
	}
}

type ProbeTitleOutput struct {
	Body struct {
		NormalizedURL string `json:"normalized_url"`
		Available     bool   `json:"available"`
		Title         string `json:"title,omitempty"`
		Source        string `json:"source,omitempty" enum:"og:title,twitter:title,title"`
		Reason        string `json:"reason,omitempty"`
	}
}

type CheckURLOutput struct {
	Body struct {
		NormalizedURL       string            `json:"normalized_url"`
		CanonicalKey        string            `json:"canonical_key"`
		Platform            string            `json:"platform"`
		Kind                string            `json:"kind" enum:"video,repo,account,link"`
		ExternalID          string            `json:"external_id,omitempty"`
		Hints               map[string]string `json:"hints,omitempty"`
		SuggestedNoteAppend string            `json:"suggested_note_append,omitempty"`
		Exists              bool              `json:"exists"`
		ExistingItem        *ItemDTO          `json:"existing_item,omitempty"`
		Tombstoned          bool              `json:"tombstoned"`
		Tombstone           *TombstoneDTO     `json:"tombstone,omitempty"`
	}
}

type CanonicalKeyDTO struct {
	ItemID       string  `json:"item_id"`
	CanonicalKey string  `json:"canonical_key"`
	Platform     string  `json:"platform"`
	Kind         string  `json:"kind" enum:"video,repo,account,link"`
	FolderID     *string `json:"folder_id,omitempty"`
	HasThumbnail bool    `json:"has_thumbnail"`
}

type CanonicalKeysOutput struct {
	Body struct {
		Keys  []CanonicalKeyDTO `json:"keys"`
		Total int               `json:"total"`
	}
}

type TombstoneOutput struct {
	Body TombstoneDTO
}

type ListTombstonesInput struct {
	Platform string `query:"platform"`
	Limit    int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
	Offset   int    `query:"offset" default:"0" minimum:"0"`
}

type ListTombstonesOutput struct {
	Body struct {
		Tombstones []TombstoneDTO `json:"tombstones"`
		Total      int64          `json:"total"`
		Limit      int            `json:"limit"`
		Offset     int            `json:"offset"`
	}
}

type TombstoneIDInput struct {
	ID string `path:"id" minLength:"1"`
}

func (s *Server) registerItemRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}
	sessionOnly := []map[string][]string{{"sessionCookie": {}}}
	createItemBodySchema := s.api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[CreateItemBody](), true, "")
	newDuplicateOKResponses := func() map[string]*huma.Response {
		return map[string]*huma.Response{
			"200": {
				Description: "Exact duplicate found; returns existing Item without creating a duplicate",
				Content: map[string]*huma.MediaType{
					"application/json": {Schema: createItemBodySchema},
				},
			},
		}
	}

	huma.Register(s.api, huma.Operation{
		OperationID: "listItems",
		Method:      http.MethodGet,
		Path:        "/api/v1/items",
		Summary:     "List Items with Folder subtree, Inbox, Trash, Tag rollup, Platform, Kind, and query filtering",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ListItemsInput) (*ListItemsOutput, error) {
		res, err := s.lib.ListItems(ctx, principalFromCtx(ctx), domain.ItemFilter{
			FolderID:          in.FolderID,
			IncludeSubfolders: in.IncludeSubfolders,
			Inbox:             in.Inbox,
			Trash:             in.Trash,
			TagID:             in.TagID,
			Platform:          in.Platform,
			Kind:              domain.ItemKind(in.Kind),
			Query:             in.Query,
			SortBy:            in.SortBy,
			SortDir:           in.SortDir,
			Limit:             in.Limit,
			Offset:            in.Offset,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListItemsOutput{}
		out.Body.Items = make([]ItemDTO, 0, len(res.Items))
		for _, item := range res.Items {
			out.Body.Items = append(out.Body.Items, toItemDTO(item))
		}
		out.Body.Total = res.Total
		out.Body.Limit = res.Limit
		out.Body.Offset = res.Offset
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "createItem",
		Method:        http.MethodPost,
		Path:          "/api/v1/items",
		Summary:       "Save an Item with automatic Platform/Kind derivation and exact deduplication (201 new, 200 duplicate)",
		Tags:          []string{"Items"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusCreated,
		Responses:     newDuplicateOKResponses(),
	}, func(ctx context.Context, in *CreateItemInput) (*CreateItemOutput, error) {
		metaJSON, err := marshalMetaMap(in.Body.Meta)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("invalid meta object")
		}
		res, err := s.lib.CreateItem(ctx, principalFromCtx(ctx), core.CreateItemInput{
			URL:                in.Body.URL,
			Title:              in.Body.Title,
			OriginalTitle:      in.Body.OriginalTitle,
			Note:               in.Body.Note,
			FolderID:           in.Body.FolderID,
			TagIDs:             in.Body.TagIDs,
			TagNames:           in.Body.TagNames,
			ExternalID:         in.Body.ExternalID,
			ThumbnailSourceURL: in.Body.ThumbnailSourceURL,
			Keywords:           in.Body.Keywords,
			MetaJSON:           metaJSON,
			CaptureChannel:     domain.CaptureChannel(in.Body.CaptureChannel),
			SourceCreatedAt:    in.Body.SourceCreatedAt,
			AppendHintToNote:   in.Body.AppendHintToNote,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return buildCreateItemOutput(res), nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "ingestItem",
		Method:        http.MethodPost,
		Path:          "/api/v1/ingest",
		Summary:       "Lightweight URL ingestion endpoint for external integrations (e.g. Stash)",
		Tags:          []string{"Items"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusCreated,
		Responses:     newDuplicateOKResponses(),
	}, func(ctx context.Context, in *IngestItemInput) (*CreateItemOutput, error) {
		ch := domain.CaptureChannel(in.Body.Channel)
		if ch == "" {
			ch = domain.ChannelAPI
		}
		res, err := s.lib.CreateItem(ctx, principalFromCtx(ctx), core.CreateItemInput{
			URL:              in.Body.URL,
			Title:            in.Body.Title,
			Note:             in.Body.Note,
			FolderID:         in.Body.FolderID,
			TagNames:         in.Body.Tags,
			CaptureChannel:   ch,
			AppendHintToNote: in.Body.AppendHintToNote,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return buildCreateItemOutput(res), nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "checkURL",
		Method:      http.MethodPost,
		Path:        "/api/v1/items/check-url",
		Summary:     "Normalize a URL and pre-check duplicate Item or Tombstone status",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *CheckURLInput) (*CheckURLOutput, error) {
		res, err := s.lib.CheckURL(ctx, principalFromCtx(ctx), in.Body.URL, in.Body.ExternalID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &CheckURLOutput{}
		out.Body.NormalizedURL = res.NormalizedURL
		out.Body.CanonicalKey = res.CanonicalKey
		out.Body.Platform = res.Platform
		out.Body.Kind = string(res.Kind)
		out.Body.ExternalID = res.ExternalID
		out.Body.Hints = res.Hints
		out.Body.SuggestedNoteAppend = res.SuggestedNoteAppend
		out.Body.Exists = res.Exists
		if res.ExistingItem != nil {
			dto := toItemDTO(*res.ExistingItem)
			out.Body.ExistingItem = &dto
		}
		out.Body.Tombstoned = res.Tombstoned
		if res.Tombstone != nil {
			dto := toTombstoneDTO(*res.Tombstone)
			out.Body.Tombstone = &dto
		}
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "probeURLTitle",
		Method:      http.MethodPost,
		Path:        "/api/v1/items/probe-title",
		Summary:     "Probe a webpage's bounded HTML <head> to extract its title without mutating the database",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ProbeTitleInput) (*ProbeTitleOutput, error) {
		res, err := s.lib.ProbeURLTitle(ctx, principalFromCtx(ctx), in.Body.URL)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ProbeTitleOutput{}
		out.Body.NormalizedURL = res.NormalizedURL
		out.Body.Available = res.Available
		out.Body.Title = res.Title
		out.Body.Source = res.Source
		out.Body.Reason = res.Reason
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "listCanonicalKeys",
		Method:      http.MethodGet,
		Path:        "/api/v1/items/canonical-keys",
		Summary:     "Export active Item canonical keys for client-side local duplicate detection",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*CanonicalKeysOutput, error) {
		entries, err := s.lib.ListCanonicalKeys(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		out := &CanonicalKeysOutput{}
		out.Body.Keys = make([]CanonicalKeyDTO, 0, len(entries))
		for _, e := range entries {
			out.Body.Keys = append(out.Body.Keys, CanonicalKeyDTO{
				ItemID:       e.ItemID,
				CanonicalKey: e.CanonicalKey,
				Platform:     e.Platform,
				Kind:         string(e.Kind),
				FolderID:     e.FolderID,
				HasThumbnail: e.HasThumbnail,
			})
		}
		out.Body.Total = len(out.Body.Keys)
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "getItem",
		Method:      http.MethodGet,
		Path:        "/api/v1/items/{id}",
		Summary:     "Get full detail for a single Item including Note, Tags, and metadata",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ItemIDInput) (*ItemOutput, error) {
		item, err := s.lib.GetItem(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &ItemOutput{Body: toItemDTO(item)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "updateItem",
		Method:      http.MethodPatch,
		Path:        "/api/v1/items/{id}",
		Summary:     "Update an Item's URL, title, Note, Folder, Tags, or metadata",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *UpdateItemInput) (*ItemOutput, error) {
		var metaPtr *string
		if in.Body.Meta != nil {
			raw, err := marshalMetaMap(in.Body.Meta)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("invalid meta object")
			}
			metaPtr = &raw
		}
		replaceTags := in.Body.TagIDs.Set || in.Body.TagNames.Set
		item, err := s.lib.UpdateItem(ctx, principalFromCtx(ctx), in.ID, core.UpdateItemInput{
			URL:                in.Body.URL,
			Title:              in.Body.Title,
			Note:               in.Body.Note,
			AppendNote:         in.Body.AppendNote,
			FolderIDSet:        in.Body.FolderID.Set,
			FolderID:           in.Body.FolderID.Value,
			ExternalIDSet:      in.Body.ExternalID.Set,
			ExternalID:         in.Body.ExternalID.Value,
			ThumbnailSourceURL: in.Body.ThumbnailSourceURL,
			Keywords:           in.Body.Keywords,
			MetaJSON:           metaPtr,
			ReplaceTags:        replaceTags,
			TagIDs:             in.Body.TagIDs.Value,
			TagNames:           in.Body.TagNames.Value,
			AddTagIDs:          in.Body.AddTagIDs,
			AddTagNames:        in.Body.AddTagNames,
			RemoveTagIDs:       in.Body.RemoveTagIDs,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ItemOutput{Body: toItemDTO(item)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "softDeleteItem",
		Method:      http.MethodDelete,
		Path:        "/api/v1/items/{id}",
		Summary:     "Move an Item to Trash (soft delete)",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *ItemIDInput) (*OKOutput, error) {
		if err := s.lib.SoftDeleteItem(ctx, principalFromCtx(ctx), in.ID); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "restoreItem",
		Method:      http.MethodPost,
		Path:        "/api/v1/items/{id}/restore",
		Summary:     "Restore a soft-deleted Item from Trash",
		Tags:        []string{"Items"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *ItemIDInput) (*ItemOutput, error) {
		item, err := s.lib.RestoreItem(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &ItemOutput{Body: toItemDTO(item)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "purgeItem",
		Method:      http.MethodDelete,
		Path:        "/api/v1/items/{id}/purge",
		Summary:     "Permanently purge a trashed Item and record a Tombstone (Web session only)",
		Tags:        []string{"Items"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *ItemIDInput) (*TombstoneOutput, error) {
		tomb, err := s.lib.PurgeItem(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &TombstoneOutput{Body: toTombstoneDTO(tomb)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "listTombstones",
		Method:      http.MethodGet,
		Path:        "/api/v1/tombstones",
		Summary:     "List Tombstones recorded from purged Items",
		Tags:        []string{"Tombstones"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ListTombstonesInput) (*ListTombstonesOutput, error) {
		tombs, total, err := s.lib.ListTombstones(ctx, principalFromCtx(ctx), in.Platform, in.Limit, in.Offset)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListTombstonesOutput{}
		out.Body.Tombstones = make([]TombstoneDTO, 0, len(tombs))
		for _, t := range tombs {
			out.Body.Tombstones = append(out.Body.Tombstones, toTombstoneDTO(t))
		}
		out.Body.Total = total
		out.Body.Limit = in.Limit
		out.Body.Offset = in.Offset
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "deleteTombstone",
		Method:      http.MethodDelete,
		Path:        "/api/v1/tombstones/{id}",
		Summary:     "Remove a Tombstone so future platform imports may add the URL again",
		Tags:        []string{"Tombstones"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *TombstoneIDInput) (*OKOutput, error) {
		if err := s.lib.DeleteTombstone(ctx, principalFromCtx(ctx), in.ID); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})
}

func buildCreateItemOutput(res core.CreateItemResult) *CreateItemOutput {
	out := &CreateItemOutput{
		Status: http.StatusCreated,
	}
	if res.Duplicate {
		out.Status = http.StatusOK
	}
	out.Body.Duplicate = res.Duplicate
	out.Body.Item = toItemDTO(res.Item)
	out.Body.Hints = res.Hints
	out.Body.SuggestedNoteAppend = res.SuggestedNoteAppend
	return out
}

func toItemDTO(item domain.Item) ItemDTO {
	tags := make([]TagDTO, 0, len(item.Tags))
	for _, t := range item.Tags {
		tags = append(tags, toTagDTO(t))
	}
	meta := map[string]any{}
	if item.MetaJSON != "" {
		_ = json.Unmarshal([]byte(item.MetaJSON), &meta)
	}
	var matches []SearchMatchDTO
	if len(item.Matches) > 0 {
		matches = make([]SearchMatchDTO, 0, len(item.Matches))
		for _, m := range item.Matches {
			var ranges []TextRangeDTO
			if len(m.Ranges) > 0 {
				ranges = make([]TextRangeDTO, 0, len(m.Ranges))
				for _, r := range m.Ranges {
					ranges = append(ranges, TextRangeDTO{Start: r.Start, End: r.End})
				}
			}
			matches = append(matches, SearchMatchDTO{
				Field:   m.Field,
				Snippet: m.Snippet,
				Ranges:  ranges,
			})
		}
	}
	return ItemDTO{
		ID:                 item.ID,
		URL:                item.URL,
		CanonicalKey:       item.CanonicalKey,
		Platform:           item.Platform,
		Kind:               string(item.Kind),
		ExternalID:         item.ExternalID,
		Title:              item.Title,
		OriginalTitle:      item.OriginalTitle,
		Note:               item.Note,
		FolderID:           item.FolderID,
		FolderName:         item.FolderName,
		ThumbnailPath:      item.ThumbnailPath,
		ThumbnailSourceURL: item.ThumbnailSourceURL,
		AISummary:          item.AISummary,
		Keywords:           item.Keywords,
		Meta:               meta,
		CaptureChannel:     string(item.CaptureChannel),
		SourceCreatedAt:    item.SourceCreatedAt,
		CreatedAt:          item.CreatedAt,
		UpdatedAt:          item.UpdatedAt,
		DeletedAt:          item.DeletedAt,
		Tags:               tags,
		Matches:            matches,
	}
}

func toTombstoneDTO(t domain.Tombstone) TombstoneDTO {
	return TombstoneDTO{
		ID:            t.ID,
		CanonicalKey:  t.CanonicalKey,
		Platform:      t.Platform,
		ExternalID:    t.ExternalID,
		TitleSnapshot: t.TitleSnapshot,
		URLSnapshot:   t.URLSnapshot,
		DeletedAt:     t.DeletedAt,
	}
}

func marshalMetaMap(m map[string]any) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
