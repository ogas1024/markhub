package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

const maxThumbnailUploadBodyBytes int64 = 10 << 20 // 10 MiB raw image upload cap

type GetThumbnailInput struct {
	ItemID      string `path:"item_id" minLength:"1"`
	IfNoneMatch string `header:"If-None-Match"`
}

type GetThumbnailOutput struct {
	Status       int
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	ETag         string `header:"ETag"`
	Body         []byte
}

type RefreshItemThumbnailBody struct {
	Force bool `json:"force,omitempty" doc:"Force re-fetching and overwriting an existing local thumbnail. Defaults to false (no-op when a thumbnail already exists)."`
}

type RefreshItemThumbnailInput struct {
	ID   string                    `path:"id" minLength:"1"`
	Body *RefreshItemThumbnailBody `required:"false"`
}

type RefreshItemThumbnailOutput struct {
	Body struct {
		ItemID        string `json:"item_id"`
		Status        string `json:"status" enum:"queued,already_present"`
		JobID         string `json:"job_id,omitempty"`
		ThumbnailPath string `json:"thumbnail_path,omitempty"`
	}
}

type UploadItemThumbnailInput struct {
	ID      string `path:"id" minLength:"1"`
	RawBody []byte `contentType:"application/octet-stream"`
}

func (s *Server) registerThumbnailRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "getItemThumbnail",
		Method:      http.MethodGet,
		Path:        "/api/v1/thumbnails/{item_id}",
		Summary:     "Serve locally cached WebP thumbnail for an Item with ETag caching (authenticated)",
		Tags:        []string{"Thumbnails"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "Locally cached WebP thumbnail image",
				Content: map[string]*huma.MediaType{
					"image/webp": {
						Schema: &huma.Schema{
							Type:            "string",
							ContentEncoding: "binary",
						},
					},
				},
			},
			"304": {
				Description: "Thumbnail not modified (ETag matched If-None-Match)",
			},
		},
	}, func(ctx context.Context, in *GetThumbnailInput) (*GetThumbnailOutput, error) {
		td, err := s.lib.GetItemThumbnail(ctx, principalFromCtx(ctx), in.ItemID)
		if err != nil {
			return nil, mapError(err)
		}
		if etagMatches(in.IfNoneMatch, td.ETag) {
			return &GetThumbnailOutput{
				Status:       http.StatusNotModified,
				CacheControl: "private, max-age=86400",
				ETag:         td.ETag,
			}, nil
		}
		contentType := td.ContentType
		if contentType == "" {
			contentType = "image/webp"
		}
		return &GetThumbnailOutput{
			Status:       http.StatusOK,
			ContentType:  contentType,
			CacheControl: "private, max-age=86400",
			ETag:         td.ETag,
			Body:         td.Data,
		}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "refreshItemThumbnail",
		Method:      http.MethodPost,
		Path:        "/api/v1/items/{id}/thumbnail/refresh",
		Summary:     "Enqueue a background thumbnail fetch/probe job for an Item (no-op when thumbnail exists unless force=true)",
		Tags:        []string{"Thumbnails"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *RefreshItemThumbnailInput) (*RefreshItemThumbnailOutput, error) {
		force := in.Body != nil && in.Body.Force
		res, err := s.lib.RefreshItemThumbnail(ctx, principalFromCtx(ctx), in.ID, force)
		if err != nil {
			return nil, mapError(err)
		}
		out := &RefreshItemThumbnailOutput{}
		out.Body.ItemID = res.ItemID
		out.Body.Status = string(res.Status)
		out.Body.JobID = res.JobID
		out.Body.ThumbnailPath = res.ThumbnailPath
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:  "uploadItemThumbnail",
		Method:       http.MethodPut,
		Path:         "/api/v1/items/{id}/thumbnail",
		Summary:      "Upload raw image bytes (PNG/JPEG/GIF/WebP/BMP/ICO) to replace an Item's local WebP thumbnail",
		Tags:         []string{"Thumbnails"},
		Security:     anyAuth,
		Middlewares:  huma.Middlewares{s.requireWriteMiddleware},
		MaxBodyBytes: maxThumbnailUploadBodyBytes,
	}, func(ctx context.Context, in *UploadItemThumbnailInput) (*ItemOutput, error) {
		item, err := s.lib.UploadItemThumbnail(ctx, principalFromCtx(ctx), in.ID, in.RawBody)
		if err != nil {
			return nil, mapError(err)
		}
		return &ItemOutput{Body: toItemDTO(item)}, nil
	})
}

func etagMatches(ifNoneMatch, etag string) bool {
	if strings.TrimSpace(ifNoneMatch) == "" || strings.TrimSpace(etag) == "" {
		return false
	}
	target := stripWeakPrefix(strings.TrimSpace(etag))
	for candidate := range strings.SplitSeq(ifNoneMatch, ",") {
		c := strings.TrimSpace(candidate)
		if c == "*" {
			return true
		}
		if stripWeakPrefix(c) == target {
			return true
		}
	}
	return false
}

func stripWeakPrefix(tag string) string {
	return strings.TrimPrefix(tag, "W/")
}
