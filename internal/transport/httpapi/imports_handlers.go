package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

const maxImportRequestBodyBytes int64 = 32 << 20 // 32 MiB for Raindrop/Bilibili export uploads

type ImportErrorItemDTO struct {
	URL    string `json:"url,omitempty"`
	Title  string `json:"title,omitempty"`
	Reason string `json:"reason"`
}

type ImportReportDTO struct {
	Source           string               `json:"source" enum:"raindrop,github,bilibili,youtube,x,forum"`
	Phase            string               `json:"phase" enum:"queued,fetching,importing,done,failed"`
	Total            int64                `json:"total"`
	Processed        int64                `json:"processed"`
	Created          int64                `json:"created"`
	Updated          int64                `json:"updated"`
	Skipped          int64                `json:"skipped"`
	Tombstoned       int64                `json:"tombstoned"`
	Failed           int64                `json:"failed"`
	ThumbnailsQueued int64                `json:"thumbnails_queued"`
	FoldersCreated   int64                `json:"folders_created"`
	DraftTagsCreated int64                `json:"draft_tags_created"`
	Errors           []ImportErrorItemDTO `json:"errors,omitempty"`
}

type ImportJobDTO struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind" enum:"import_raindrop,import_github,import_bilibili,import_youtube,import_x,import_forum"`
	Source      string          `json:"source" enum:"raindrop,github,bilibili,youtube,x,forum"`
	Status      string          `json:"status" enum:"queued,running,done,failed"`
	Attempts    int64           `json:"attempts"`
	MaxAttempts int64           `json:"max_attempts"`
	LastError   string          `json:"last_error,omitempty"`
	Report      ImportReportDTO `json:"report"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type ImportJobOutput struct {
	Body ImportJobDTO
}

type ImportJobIDInput struct {
	ID string `path:"id" minLength:"1"`
}

type ListImportJobsInput struct {
	Limit  int `query:"limit" default:"20" minimum:"1" maximum:"200"`
	Offset int `query:"offset" default:"0" minimum:"0"`
}

type ListImportJobsOutput struct {
	Body struct {
		Jobs   []ImportJobDTO `json:"jobs"`
		Total  int64          `json:"total"`
		Limit  int            `json:"limit"`
		Offset int            `json:"offset"`
	}
}

type ImportRaindropInput struct {
	Body struct {
		Mode            string  `json:"mode,omitempty" enum:"api,file" doc:"Import mode: api (Raindrop REST API token) or file (HTML/CSV/JSON export). Inferred automatically when omitted."`
		APIToken        string  `json:"api_token,omitempty" doc:"Raindrop personal test/OAuth token (encrypted at rest while queued; never returned)."`
		CollectionID    int64   `json:"collection_id,omitempty" doc:"Optional Raindrop collection ID (0 = all non-trash bookmarks)."`
		Format          string  `json:"format,omitempty" enum:"html,csv,json" doc:"Export file format; auto-detected when omitted."`
		Content         string  `json:"content,omitempty" doc:"Raw Raindrop export file contents (HTML, CSV, or JSON)."`
		PreserveFolders bool    `json:"preserve_folders,omitempty" doc:"Recreate Raindrop collection hierarchy as MarkHub Folders; when false, items enter Inbox or target_folder_id."`
		GroupAsDraftTag bool    `json:"group_as_draft_tag,omitempty" doc:"Optionally convert Raindrop collection names into one-shot Draft Tags for new items."`
		DraftTagPrefix  string  `json:"draft_tag_prefix,omitempty" maxLength:"32"`
		TargetFolderID  *string `json:"target_folder_id,omitempty"`
		SkipThumbnails  bool    `json:"skip_thumbnails,omitempty"`
	}
}

type ImportGitHubInput struct {
	Body struct {
		Token           string  `json:"token" minLength:"1" doc:"Read-only GitHub Personal Access Token (encrypted with AES-256-GCM while queued; scrubbed after completion)."`
		IncludeReadme   *bool   `json:"include_readme,omitempty" doc:"Fetch truncated README (first 16KB UTF-8 text) for metadata search. Defaults to true."`
		IncludeLists    *bool   `json:"include_lists,omitempty" doc:"Fetch GitHub Star List memberships. Defaults to true."`
		GroupAsDraftTag bool    `json:"group_as_draft_tag,omitempty" doc:"Optionally convert GitHub Star List names into one-shot Draft Tags for new items."`
		DraftTagPrefix  string  `json:"draft_tag_prefix,omitempty" maxLength:"32"`
		TargetFolderID  *string `json:"target_folder_id,omitempty"`
		SkipThumbnails  bool    `json:"skip_thumbnails,omitempty"`
	}
}

type BilibiliUpperInput struct {
	Mid  int64  `json:"mid,omitempty"`
	Name string `json:"name,omitempty"`
	Face string `json:"face,omitempty"`
}

type BilibiliMediaInput struct {
	BVID     string              `json:"bvid,omitempty"`
	AID      int64               `json:"aid,omitempty"`
	Title    string              `json:"title,omitempty"`
	Intro    string              `json:"intro,omitempty"`
	Cover    string              `json:"cover,omitempty"`
	Duration int64               `json:"duration,omitempty"`
	Attr     int64               `json:"attr,omitempty"`
	PubTime  int64               `json:"pubtime,omitempty"`
	FavTime  int64               `json:"fav_time,omitempty"`
	Link     string              `json:"link,omitempty"`
	Upper    *BilibiliUpperInput `json:"upper,omitempty"`
	Note     string              `json:"note,omitempty"`
	Tags     []string            `json:"tags,omitempty"`
}

type BilibiliFolderInput struct {
	ID    int64                `json:"id,omitempty"`
	Title string               `json:"title"`
	Items []BilibiliMediaInput `json:"items"`
}

type BilibiliFollowingInput struct {
	Mid   int64    `json:"mid"`
	UName string   `json:"uname"`
	Sign  string   `json:"sign,omitempty"`
	Face  string   `json:"face,omitempty"`
	MTime int64    `json:"mtime,omitempty"`
	Tags  []string `json:"tags,omitempty"`
}

type ImportBilibiliInput struct {
	Body struct {
		Content         string                   `json:"content,omitempty" doc:"Raw JSON string exported from BiliShelf or the local browser export script."`
		Data            any                      `json:"data,omitempty" doc:"Arbitrary BiliShelf or raw Bilibili API JSON object/array."`
		Folders         []BilibiliFolderInput    `json:"folders,omitempty" doc:"Structured favorite folders list (MarkHub unified push format for Zen extension)."`
		Followings      []BilibiliFollowingInput `json:"followings,omitempty" doc:"Structured followed UP accounts list imported as kind=account."`
		PreserveFolders bool                     `json:"preserve_folders,omitempty"`
		GroupAsDraftTag bool                     `json:"group_as_draft_tag,omitempty" doc:"Optionally convert Bilibili favorite folder / following group names into one-shot Draft Tags."`
		DraftTagPrefix  string                   `json:"draft_tag_prefix,omitempty" maxLength:"32"`
		TargetFolderID  *string                  `json:"target_folder_id,omitempty"`
		SkipThumbnails  bool                     `json:"skip_thumbnails,omitempty"`
	}
}

type ImportYouTubeInput struct {
	Body struct {
		Mode                 string  `json:"mode,omitempty" enum:"oauth,takeout,json" doc:"Import mode: oauth (YouTube Data API v3), takeout (Google Takeout CSV), or json (client/extension Watch Later push). Auto-inferred when omitted."`
		AccessToken          string  `json:"access_token,omitempty" doc:"YouTube OAuth 2.0 access token (AES-256-GCM encrypted while queued; scrubbed upon completion)."`
		IncludePlaylists     *bool   `json:"include_playlists,omitempty" doc:"OAuth mode: import user playlists. Defaults to true."`
		IncludeLiked         *bool   `json:"include_liked,omitempty" doc:"OAuth mode: import Liked Videos (LL, up to 5000 cap). Defaults to true."`
		IncludeSubscriptions *bool   `json:"include_subscriptions,omitempty" doc:"OAuth mode: import subscribed channels as kind=account. Defaults to true."`
		EnrichVideos         *bool   `json:"enrich_videos,omitempty" doc:"OAuth mode: batch fetch video duration, description, and tags. Defaults to true."`
		Content              string  `json:"content,omitempty" doc:"Raw Google Takeout CSV or client JSON string."`
		Data                 any     `json:"data,omitempty" doc:"Structured JSON object/array pushed by the Zen/Firefox extension (e.g. Watch Later)."`
		PlaylistName         string  `json:"playlist_name,omitempty" maxLength:"128" doc:"Optional fallback playlist/group name for Takeout CSV or flat JSON."`
		PreserveFolders      bool    `json:"preserve_folders,omitempty"`
		GroupAsDraftTag      bool    `json:"group_as_draft_tag,omitempty"`
		DraftTagPrefix       string  `json:"draft_tag_prefix,omitempty" maxLength:"32"`
		TargetFolderID       *string `json:"target_folder_id,omitempty"`
		SkipThumbnails       bool    `json:"skip_thumbnails,omitempty"`
	}
}

type ImportXInput struct {
	Body struct {
		Content         string  `json:"content,omitempty" doc:"Raw twitter-web-exporter JSON or MarkHub extension X push JSON string."`
		Data            any     `json:"data,omitempty" doc:"Structured JSON object/array from twitter-web-exporter or browser extension."`
		PreserveFolders bool    `json:"preserve_folders,omitempty"`
		GroupAsDraftTag bool    `json:"group_as_draft_tag,omitempty" doc:"Optionally convert X bookmark folders into one-shot Draft Tags."`
		DraftTagPrefix  string  `json:"draft_tag_prefix,omitempty" maxLength:"32"`
		TargetFolderID  *string `json:"target_folder_id,omitempty"`
		SkipThumbnails  bool    `json:"skip_thumbnails,omitempty"`
	}
}

type ImportForumInput struct {
	Body struct {
		Mode            string  `json:"mode,omitempty" enum:"api,file" doc:"Import mode: api (Discourse/Linux.DO or Reddit API) or file (Discourse bookmarks.json, Reddit Listing JSON/GDPR CSV, NodeSeek/NGA JSON)."`
		ForumType       string  `json:"forum_type,omitempty" enum:"discourse,reddit,json" doc:"Forum dialect: discourse (Linux.DO), reddit, or json (NodeSeek/NGA/generic). Auto-detected when omitted."`
		BaseURL         string  `json:"base_url,omitempty" maxLength:"2048" doc:"Discourse site URL (defaults to https://linux.do)."`
		Username        string  `json:"username,omitempty" maxLength:"128" doc:"Discourse or Reddit username for API mode."`
		APIKey          string  `json:"api_key,omitempty" doc:"Optional Discourse Api-Key (encrypted while queued; scrubbed after completion)."`
		AccessToken     string  `json:"access_token,omitempty" doc:"Reddit OAuth access token for /user/{name}/saved API mode (encrypted while queued; scrubbed after completion)."`
		Content         string  `json:"content,omitempty" doc:"Raw Discourse JSON, Reddit JSON/CSV, or generic forum JSON export."`
		Data            any     `json:"data,omitempty" doc:"Structured JSON object/array pushed from browser extension."`
		PreserveFolders bool    `json:"preserve_folders,omitempty"`
		GroupAsDraftTag bool    `json:"group_as_draft_tag,omitempty" doc:"Optionally convert category/subreddit/board names into one-shot Draft Tags."`
		DraftTagPrefix  string  `json:"draft_tag_prefix,omitempty" maxLength:"32"`
		TargetFolderID  *string `json:"target_folder_id,omitempty"`
		SkipThumbnails  bool    `json:"skip_thumbnails,omitempty"`
	}
}

func (s *Server) registerImportRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID:   "importRaindrop",
		Method:        http.MethodPost,
		Path:          "/api/v1/imports/raindrop",
		Summary:       "Start an idempotent Raindrop import from official API Token or HTML/CSV/JSON export file",
		Tags:          []string{"Imports"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusAccepted,
		MaxBodyBytes:  maxImportRequestBodyBytes,
	}, func(ctx context.Context, in *ImportRaindropInput) (*ImportJobOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		job, err := s.imp.StartRaindropImport(ctx, principalFromCtx(ctx), core.RaindropImportInput{
			Mode:         in.Body.Mode,
			APIToken:     in.Body.APIToken,
			CollectionID: in.Body.CollectionID,
			Format:       in.Body.Format,
			Content:      in.Body.Content,
			Options: domain.ImportOptions{
				PreserveFolders: in.Body.PreserveFolders,
				GroupAsDraftTag: in.Body.GroupAsDraftTag,
				DraftTagPrefix:  in.Body.DraftTagPrefix,
				TargetFolderID:  in.Body.TargetFolderID,
				SkipThumbnails:  in.Body.SkipThumbnails,
			},
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportJobOutput{Body: toImportJobDTO(job)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "importGitHub",
		Method:        http.MethodPost,
		Path:          "/api/v1/imports/github",
		Summary:       "Start an idempotent GitHub Stars import via GraphQL (with Star Lists and truncated 16KB README)",
		Tags:          []string{"Imports"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *ImportGitHubInput) (*ImportJobOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		includeReadme := true
		if in.Body.IncludeReadme != nil {
			includeReadme = *in.Body.IncludeReadme
		}
		includeLists := true
		if in.Body.IncludeLists != nil {
			includeLists = *in.Body.IncludeLists
		}
		job, err := s.imp.StartGitHubImport(ctx, principalFromCtx(ctx), core.GitHubImportInput{
			Token: in.Body.Token,
			Fetch: domain.GitHubFetchOptions{
				IncludeReadme: includeReadme,
				IncludeLists:  includeLists,
			},
			Options: domain.ImportOptions{
				GroupAsDraftTag: in.Body.GroupAsDraftTag,
				DraftTagPrefix:  in.Body.DraftTagPrefix,
				TargetFolderID:  in.Body.TargetFolderID,
				SkipThumbnails:  in.Body.SkipThumbnails,
			},
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportJobOutput{Body: toImportJobDTO(job)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "importBilibili",
		Method:        http.MethodPost,
		Path:          "/api/v1/imports/bilibili",
		Summary:       "Start an idempotent client-extracted Bilibili JSON import (BiliShelf or unified push; cookies never touch server)",
		Tags:          []string{"Imports"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusAccepted,
		MaxBodyBytes:  maxImportRequestBodyBytes,
	}, func(ctx context.Context, in *ImportBilibiliInput) (*ImportJobOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		rawJSON, err := extractBilibiliPayloadJSON(in)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		job, err := s.imp.StartBilibiliImport(ctx, principalFromCtx(ctx), core.BilibiliImportInput{
			RawJSON: rawJSON,
			Options: domain.ImportOptions{
				PreserveFolders: in.Body.PreserveFolders,
				GroupAsDraftTag: in.Body.GroupAsDraftTag,
				DraftTagPrefix:  in.Body.DraftTagPrefix,
				TargetFolderID:  in.Body.TargetFolderID,
				SkipThumbnails:  in.Body.SkipThumbnails,
			},
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportJobOutput{Body: toImportJobDTO(job)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "importYouTube",
		Method:        http.MethodPost,
		Path:          "/api/v1/imports/youtube",
		Summary:       "Start an idempotent YouTube import via OAuth Data API v3, Google Takeout CSV, or client/extension Watch Later JSON",
		Tags:          []string{"Imports"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusAccepted,
		MaxBodyBytes:  maxImportRequestBodyBytes,
	}, func(ctx context.Context, in *ImportYouTubeInput) (*ImportJobOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		var rawJSON []byte
		if in.Body.Data != nil {
			if strings.TrimSpace(in.Body.Content) != "" {
				return nil, huma.Error422UnprocessableEntity("provide either content or data, not both")
			}
			encoded, err := json.Marshal(in.Body.Data)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("invalid data JSON payload")
			}
			rawJSON = encoded
		}
		job, err := s.imp.StartYouTubeImport(ctx, principalFromCtx(ctx), core.YouTubeImportInput{
			Mode:        in.Body.Mode,
			AccessToken: in.Body.AccessToken,
			Fetch: domain.YouTubeFetchOptions{
				IncludePlaylists:     boolOrDefault(in.Body.IncludePlaylists, true),
				IncludeLiked:         boolOrDefault(in.Body.IncludeLiked, true),
				IncludeSubscriptions: boolOrDefault(in.Body.IncludeSubscriptions, true),
				EnrichVideos:         boolOrDefault(in.Body.EnrichVideos, true),
			},
			Content:      in.Body.Content,
			RawJSON:      rawJSON,
			PlaylistName: in.Body.PlaylistName,
			Options: domain.ImportOptions{
				PreserveFolders: in.Body.PreserveFolders,
				GroupAsDraftTag: in.Body.GroupAsDraftTag,
				DraftTagPrefix:  in.Body.DraftTagPrefix,
				TargetFolderID:  in.Body.TargetFolderID,
				SkipThumbnails:  in.Body.SkipThumbnails,
			},
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportJobOutput{Body: toImportJobDTO(job)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "importX",
		Method:        http.MethodPost,
		Path:          "/api/v1/imports/x",
		Summary:       "Start an idempotent client-extracted X / Twitter JSON import (twitter-web-exporter or extension push; cookies never touch server)",
		Tags:          []string{"Imports"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusAccepted,
		MaxBodyBytes:  maxImportRequestBodyBytes,
	}, func(ctx context.Context, in *ImportXInput) (*ImportJobOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		rawJSON, err := extractContentOrDataJSON(in.Body.Content, in.Body.Data)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		job, err := s.imp.StartXImport(ctx, principalFromCtx(ctx), core.XImportInput{
			RawJSON: rawJSON,
			Options: domain.ImportOptions{
				PreserveFolders: in.Body.PreserveFolders,
				GroupAsDraftTag: in.Body.GroupAsDraftTag,
				DraftTagPrefix:  in.Body.DraftTagPrefix,
				TargetFolderID:  in.Body.TargetFolderID,
				SkipThumbnails:  in.Body.SkipThumbnails,
			},
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportJobOutput{Body: toImportJobDTO(job)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "importForum",
		Method:        http.MethodPost,
		Path:          "/api/v1/imports/forum",
		Summary:       "Start an idempotent forum import (Discourse / Linux.DO API or bookmarks.json, Reddit Saved API/JSON/CSV, NodeSeek / NGA JSON)",
		Tags:          []string{"Imports"},
		Security:      anyAuth,
		Middlewares:   huma.Middlewares{s.requireWriteMiddleware},
		DefaultStatus: http.StatusAccepted,
		MaxBodyBytes:  maxImportRequestBodyBytes,
	}, func(ctx context.Context, in *ImportForumInput) (*ImportJobOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		var rawJSON []byte
		if in.Body.Data != nil {
			if strings.TrimSpace(in.Body.Content) != "" {
				return nil, huma.Error422UnprocessableEntity("provide either content or data, not both")
			}
			encoded, err := json.Marshal(in.Body.Data)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity("invalid data JSON payload")
			}
			rawJSON = encoded
		}
		job, err := s.imp.StartForumImport(ctx, principalFromCtx(ctx), core.ForumImportInput{
			Mode:        in.Body.Mode,
			ForumType:   in.Body.ForumType,
			BaseURL:     in.Body.BaseURL,
			Username:    in.Body.Username,
			APIKey:      in.Body.APIKey,
			AccessToken: in.Body.AccessToken,
			Content:     in.Body.Content,
			RawJSON:     rawJSON,
			Options: domain.ImportOptions{
				PreserveFolders: in.Body.PreserveFolders,
				GroupAsDraftTag: in.Body.GroupAsDraftTag,
				DraftTagPrefix:  in.Body.DraftTagPrefix,
				TargetFolderID:  in.Body.TargetFolderID,
				SkipThumbnails:  in.Body.SkipThumbnails,
			},
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportJobOutput{Body: toImportJobDTO(job)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "listImportJobs",
		Method:      http.MethodGet,
		Path:        "/api/v1/imports/jobs",
		Summary:     "List recent platform import jobs with progress and summary reports",
		Tags:        []string{"Imports"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ListImportJobsInput) (*ListImportJobsOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		jobs, total, err := s.imp.ListImportJobs(ctx, principalFromCtx(ctx), in.Limit, in.Offset)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListImportJobsOutput{}
		out.Body.Jobs = make([]ImportJobDTO, 0, len(jobs))
		for _, j := range jobs {
			out.Body.Jobs = append(out.Body.Jobs, toImportJobDTO(j))
		}
		out.Body.Total = total
		out.Body.Limit = in.Limit
		out.Body.Offset = in.Offset
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "getImportJob",
		Method:      http.MethodGet,
		Path:        "/api/v1/imports/jobs/{id}",
		Summary:     "Get live progress and final statistics for an import job",
		Tags:        []string{"Imports"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *ImportJobIDInput) (*ImportJobOutput, error) {
		if s.imp == nil {
			return nil, huma.Error503ServiceUnavailable("importer service unavailable")
		}
		job, err := s.imp.GetImportJob(ctx, principalFromCtx(ctx), in.ID)
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportJobOutput{Body: toImportJobDTO(job)}, nil
	})
}

func extractBilibiliPayloadJSON(in *ImportBilibiliInput) ([]byte, error) {
	hasContent := strings.TrimSpace(in.Body.Content) != ""
	hasData := in.Body.Data != nil
	hasStructured := len(in.Body.Folders) > 0 || len(in.Body.Followings) > 0

	provided := 0
	if hasContent {
		provided++
	}
	if hasData {
		provided++
	}
	if hasStructured {
		provided++
	}
	if provided == 0 {
		return nil, errors.New("provide content, data, or folders/followings")
	}
	if provided > 1 {
		return nil, errors.New("provide only one of content, data, or folders/followings")
	}

	if hasContent {
		return []byte(in.Body.Content), nil
	}
	if hasData {
		return json.Marshal(in.Body.Data)
	}
	return json.Marshal(map[string]any{
		"schema_version": 1,
		"folders":        in.Body.Folders,
		"followings":     in.Body.Followings,
	})
}

func extractContentOrDataJSON(content string, data any) ([]byte, error) {
	hasContent := strings.TrimSpace(content) != ""
	hasData := data != nil
	if !hasContent && !hasData {
		return nil, errors.New("provide content or data")
	}
	if hasContent && hasData {
		return nil, errors.New("provide either content or data, not both")
	}
	if hasContent {
		return []byte(content), nil
	}
	return json.Marshal(data)
}

func boolOrDefault(ptr *bool, fallback bool) bool {
	if ptr == nil {
		return fallback
	}
	return *ptr
}

func toImportJobDTO(job domain.ImportJob) ImportJobDTO {
	var errs []ImportErrorItemDTO
	if len(job.Report.Errors) > 0 {
		errs = make([]ImportErrorItemDTO, 0, len(job.Report.Errors))
		for _, e := range job.Report.Errors {
			errs = append(errs, ImportErrorItemDTO{
				URL:    e.URL,
				Title:  e.Title,
				Reason: e.Reason,
			})
		}
	}
	return ImportJobDTO{
		ID:          job.ID,
		Kind:        job.Kind,
		Source:      string(job.Source),
		Status:      string(job.Status),
		Attempts:    job.Attempts,
		MaxAttempts: job.MaxAttempts,
		LastError:   job.LastError,
		Report: ImportReportDTO{
			Source:           string(job.Report.Source),
			Phase:            string(job.Report.Phase),
			Total:            job.Report.Total,
			Processed:        job.Report.Processed,
			Created:          job.Report.Created,
			Updated:          job.Report.Updated,
			Skipped:          job.Report.Skipped,
			Tombstoned:       job.Report.Tombstoned,
			Failed:           job.Report.Failed,
			ThumbnailsQueued: job.Report.ThumbnailsQueued,
			FoldersCreated:   job.Report.FoldersCreated,
			DraftTagsCreated: job.Report.DraftTagsCreated,
			Errors:           errs,
		},
		CreatedAt: job.CreatedAt,
		UpdatedAt: job.UpdatedAt,
	}
}
