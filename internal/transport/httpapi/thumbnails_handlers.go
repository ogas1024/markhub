package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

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
