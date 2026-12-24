package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

const maxRestoreRequestBodyBytes int64 = 64 << 20 // 64 MiB for full library JSON restore

// ---------- Full Export & Restore DTOs ----------

type ExportFullInput struct {
	Format string `query:"format" default:"json" enum:"json,html,csv" doc:"Export format: json (versioned full export), html (Netscape bookmarks), or csv."`
}

type ExportFullOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	Body               []byte
}

type GuideExportDTO struct {
	Markdown  string     `json:"markdown"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

type ExportFolderDTO struct {
	ID        string    `json:"id"`
	ParentID  *string   `json:"parent_id,omitempty"`
	Name      string    `json:"name"`
	Icon      string    `json:"icon,omitempty"`
	SortOrder int64     `json:"sort_order"`
	IsPrivate bool      `json:"is_private,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ExportTagDTO struct {
	ID           string    `json:"id"`
	ParentID     *string   `json:"parent_id,omitempty"`
	Name         string    `json:"name,omitempty"`
	LegacyNameEN string    `json:"name_en,omitempty" doc:"Deprecated pre-v0.4 field accepted on restore."`
	LegacyNameZH string    `json:"name_zh,omitempty" doc:"Deprecated pre-v0.4 field folded into aliases on restore."`
	Aliases      []string  `json:"aliases,omitempty"`
	Status       string    `json:"status" enum:"formal,draft"`
	Description  string    `json:"description,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type ExportItemDTO struct {
	ID                 string     `json:"id"`
	URL                string     `json:"url"`
	CanonicalKey       string     `json:"canonical_key"`
	Platform           string     `json:"platform"`
	Kind               string     `json:"kind" enum:"video,repo,account,link"`
	ExternalID         *string    `json:"external_id,omitempty"`
	Title              string     `json:"title"`
	OriginalTitle      string     `json:"original_title"`
	Note               string     `json:"note,omitempty"`
	FolderID           *string    `json:"folder_id,omitempty"`
	TagIDs             []string   `json:"tag_ids,omitempty"`
	ThumbnailPath      string     `json:"thumbnail_path,omitempty"`
	ThumbnailSourceURL string     `json:"thumbnail_source_url,omitempty"`
	AISummary          string     `json:"ai_summary,omitempty"`
	Keywords           string     `json:"keywords,omitempty"`
	MetaJSON           string     `json:"meta_json,omitempty"`
	CaptureChannel     string     `json:"capture_channel" enum:"web,extension,import,tg_bot,api"`
	SourceCreatedAt    *time.Time `json:"source_created_at,omitempty"`
	ContentHash        string     `json:"content_hash,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	DeletedAt          *time.Time `json:"deleted_at,omitempty"`
}

type ExportSmartListDTO struct {
	ID           string    `json:"id"`
	ParentID     *string   `json:"parent_id,omitempty"`
	Name         string    `json:"name"`
	Icon         string    `json:"icon,omitempty"`
	QueryASTJSON string    `json:"query_ast_json"`
	ViewMode     string    `json:"view_mode" enum:"list,card,table"`
	SortBy       string    `json:"sort_by"`
	SortDir      string    `json:"sort_dir"`
	SortOrder    int64     `json:"sort_order"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type ExportStructureSnapshotDTO struct {
	ID               string           `json:"id"`
	Label            string           `json:"label"`
	Trigger          string           `json:"trigger" enum:"plan_apply,manual,pre_rollback"`
	PlanID           *string          `json:"plan_id,omitempty"`
	StructureVersion int64            `json:"structure_version"`
	GuideMarkdown    string           `json:"guide_markdown,omitempty"`
	PayloadGzip      []byte           `json:"payload_gzip"`
	Stats            SnapshotStatsDTO `json:"stats"`
	CreatedAt        time.Time        `json:"created_at"`
}

type ExportTombstoneDTO struct {
	ID            string    `json:"id"`
	CanonicalKey  string    `json:"canonical_key"`
	Platform      string    `json:"platform"`
	ExternalID    *string   `json:"external_id,omitempty"`
	TitleSnapshot string    `json:"title_snapshot"`
	URLSnapshot   string    `json:"url_snapshot"`
	DeletedAt     time.Time `json:"deleted_at"`
}

type FullExportDTO struct {
	SchemaVersion      int                          `json:"schema_version" minimum:"1"`
	ExportedAt         time.Time                    `json:"exported_at,omitempty"`
	StructureVersion   int64                        `json:"structure_version,omitempty"`
	Guide              GuideExportDTO               `json:"guide,omitempty"`
	Folders            []ExportFolderDTO            `json:"folders,omitempty"`
	Tags               []ExportTagDTO               `json:"tags,omitempty"`
	Items              []ExportItemDTO              `json:"items,omitempty"`
	SmartLists         []ExportSmartListDTO         `json:"smartlists,omitempty"`
	StructureSnapshots []ExportStructureSnapshotDTO `json:"structure_snapshots,omitempty"`
	Tombstones         []ExportTombstoneDTO         `json:"tombstones,omitempty"`
	StartPage          *StartPageConfigDTO          `json:"start_page,omitempty"`
}

type RestoreFullInput struct {
	Body FullExportDTO
}

type RestoreReportDTO struct {
	SchemaVersion        int   `json:"schema_version"`
	StructureVersion     int64 `json:"structure_version"`
	FoldersRestored      int   `json:"folders_restored"`
	TagsRestored         int   `json:"tags_restored"`
	ItemsRestored        int   `json:"items_restored"`
	TrashedItemsRestored int   `json:"trashed_items_restored"`
	SmartListsRestored   int   `json:"smartlists_restored"`
	SnapshotsRestored    int   `json:"snapshots_restored"`
	TombstonesRestored   int   `json:"tombstones_restored"`
	SearchIndexed        int64 `json:"search_indexed"`
	GuideRestored        bool  `json:"guide_restored"`
	StartPageRestored    bool  `json:"start_page_restored"`
}

type RestoreFullOutput struct {
	Body RestoreReportDTO
}

// ---------- Settings DTOs ----------

type ProxyConfigDTO struct {
	DefaultURL string            `json:"default_url,omitempty" doc:"Fallback outbound proxy URL (http/https/socks5/socks5h or direct)."`
	Scopes     map[string]string `json:"scopes,omitempty" doc:"Per-scope proxy overrides (keys: default, thumbnail, github, raindrop, ai, webdav, short_link, telegram, youtube, forum)."`
	NoProxy    []string          `json:"no_proxy,omitempty" doc:"Hostnames or domain suffixes that bypass outbound proxy."`
}

type WebDAVSettingsDTO struct {
	Enabled        bool       `json:"enabled"`
	URL            string     `json:"url"`
	Username       string     `json:"username"`
	PasswordSet    bool       `json:"password_set" doc:"Indicates whether a WebDAV password is stored (plaintext password is never returned)."`
	RemotePath     string     `json:"remote_path"`
	Cron           string     `json:"cron" doc:"Standard 5-field cron schedule expression (e.g. 0 4 * * *)."`
	RetentionCount int        `json:"retention_count"`
	NextRunAt      *time.Time `json:"next_run_at,omitempty"`
}

type UpdateWebDAVSettingsDTO struct {
	Enabled        bool    `json:"enabled"`
	URL            string  `json:"url" maxLength:"2048"`
	Username       string  `json:"username" maxLength:"256"`
	Password       *string `json:"password,omitempty" maxLength:"512" doc:"Optional WebDAV app password. Omit or leave empty to keep the existing stored password."`
	ClearPassword  bool    `json:"clear_password,omitempty" doc:"Set true to clear the stored WebDAV password."`
	RemotePath     string  `json:"remote_path" maxLength:"512"`
	Cron           string  `json:"cron,omitempty" maxLength:"64" doc:"Standard 5-field cron schedule expression (defaults to 0 4 * * *)."`
	RetentionCount int     `json:"retention_count,omitempty" minimum:"0" maximum:"365"`
}

type AIProviderDTO struct {
	BaseURL   string `json:"base_url"`
	Model     string `json:"model"`
	APIKeySet bool   `json:"api_key_set" doc:"Indicates whether an API key is stored (plaintext key is never returned)."`
}

type AISettingsDTO struct {
	Enabled          bool          `json:"enabled"`
	RecommendEnabled bool          `json:"recommend_enabled"`
	EnrichEnabled    bool          `json:"enrich_enabled"`
	EnrichPaused     bool          `json:"enrich_paused"`
	Primary          AIProviderDTO `json:"primary"`
	Fallback         AIProviderDTO `json:"fallback"`
	PromptVersion    string        `json:"prompt_version"`
	Configured       bool          `json:"configured"`
}

type UpdateAIProviderDTO struct {
	BaseURL     *string `json:"base_url,omitempty" maxLength:"2048"`
	Model       *string `json:"model,omitempty" maxLength:"128"`
	APIKey      *string `json:"api_key,omitempty" maxLength:"512" doc:"Optional API key. Omit or leave empty to keep the stored secret."`
	ClearAPIKey bool    `json:"clear_api_key,omitempty" doc:"Set true to remove the stored API key."`
}

type UpdateAISettingsDTO struct {
	Enabled          *bool                `json:"enabled,omitempty"`
	RecommendEnabled *bool                `json:"recommend_enabled,omitempty"`
	EnrichEnabled    *bool                `json:"enrich_enabled,omitempty"`
	EnrichPaused     *bool                `json:"enrich_paused,omitempty"`
	Primary          *UpdateAIProviderDTO `json:"primary,omitempty"`
	Fallback         *UpdateAIProviderDTO `json:"fallback,omitempty"`
	PromptVersion    *string              `json:"prompt_version,omitempty" maxLength:"32"`
}

type UIPrefsDTO struct {
	Language string `json:"language" enum:"system,zh-CN,en"`
	Theme    string `json:"theme" enum:"system,light,dark"`
}

type UpdateUIPrefsDTO struct {
	Language string `json:"language,omitempty" enum:"system,zh-CN,en"`
	Theme    string `json:"theme,omitempty" enum:"system,light,dark"`
}

type SettingsDTO struct {
	Proxy    ProxyConfigDTO      `json:"proxy"`
	WebDAV   WebDAVSettingsDTO   `json:"webdav"`
	AI       AISettingsDTO       `json:"ai"`
	Telegram TelegramSettingsDTO `json:"telegram"`
	UI       UIPrefsDTO          `json:"ui"`
}

type SettingsOutput struct {
	Body SettingsDTO
}

type UpdateSettingsInput struct {
	Body struct {
		Proxy    *ProxyConfigDTO            `json:"proxy,omitempty"`
		WebDAV   *UpdateWebDAVSettingsDTO   `json:"webdav,omitempty"`
		AI       *UpdateAISettingsDTO       `json:"ai,omitempty"`
		Telegram *UpdateTelegramSettingsDTO `json:"telegram,omitempty"`
		UI       *UpdateUIPrefsDTO          `json:"ui,omitempty"`
	}
}

// ---------- WebDAV Backup Run & History DTOs ----------

type WebDAVBackupResultDTO struct {
	Trigger             string     `json:"trigger" enum:"manual,scheduled"`
	Filename            string     `json:"filename,omitempty"`
	RemotePath          string     `json:"remote_path,omitempty"`
	SizeBytes           int64      `json:"size_bytes,omitempty"`
	DBSizeBytes         int64      `json:"db_size_bytes,omitempty"`
	ExportJSONSizeBytes int64      `json:"export_json_size_bytes,omitempty"`
	ItemCount           int        `json:"item_count,omitempty"`
	FolderCount         int        `json:"folder_count,omitempty"`
	TagCount            int        `json:"tag_count,omitempty"`
	SnapshotCount       int        `json:"snapshot_count,omitempty"`
	TombstoneCount      int        `json:"tombstone_count,omitempty"`
	PrunedFiles         []string   `json:"pruned_files,omitempty"`
	RetainedCount       int        `json:"retained_count,omitempty"`
	DurationMS          int64      `json:"duration_ms,omitempty"`
	CompletedAt         *time.Time `json:"completed_at,omitempty"`
}

type WebDAVBackupRunDTO struct {
	ID          string                `json:"id"`
	Status      string                `json:"status" enum:"queued,running,done,failed"`
	Trigger     string                `json:"trigger" enum:"manual,scheduled"`
	Attempts    int64                 `json:"attempts"`
	MaxAttempts int64                 `json:"max_attempts"`
	LastError   string                `json:"last_error,omitempty"`
	Result      WebDAVBackupResultDTO `json:"result"`
	CreatedAt   time.Time             `json:"created_at"`
	UpdatedAt   time.Time             `json:"updated_at"`
}

type WebDAVBackupRunOutput struct {
	Body WebDAVBackupRunDTO
}

type ListWebDAVBackupHistoryInput struct {
	Limit  int `query:"limit" default:"20" minimum:"1" maximum:"200"`
	Offset int `query:"offset" default:"0" minimum:"0"`
}

type ListWebDAVBackupHistoryOutput struct {
	Body struct {
		Runs           []WebDAVBackupRunDTO `json:"runs"`
		Total          int64                `json:"total"`
		Limit          int                  `json:"limit"`
		Offset         int                  `json:"offset"`
		Enabled        bool                 `json:"enabled"`
		Cron           string               `json:"cron"`
		RetentionCount int                  `json:"retention_count"`
		NextRunAt      *time.Time           `json:"next_run_at,omitempty"`
	}
}

// ---------- Route Registration ----------

func (s *Server) registerBackupRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}
	sessionOnly := []map[string][]string{{"sessionCookie": {}}}

	// Full Export (JSON / HTML / CSV) — secret-free, read-only auth
	huma.Register(s.api, huma.Operation{
		OperationID: "exportFull",
		Method:      http.MethodGet,
		Path:        "/api/v1/export/full",
		Summary:     "Export full library as versioned JSON (excluding sessions/tokens/secrets), Netscape HTML bookmarks, or CSV",
		Tags:        []string{"Backups"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
		Responses: map[string]*huma.Response{
			"200": {
				Description: "Portable library export payload in JSON, HTML, or CSV format",
				Content: map[string]*huma.MediaType{
					"application/json": {Schema: &huma.Schema{Type: "string"}},
					"text/html":        {Schema: &huma.Schema{Type: "string"}},
					"text/csv":         {Schema: &huma.Schema{Type: "string"}},
				},
			},
		},
	}, func(ctx context.Context, in *ExportFullInput) (*ExportFullOutput, error) {
		if s.backup == nil {
			return nil, huma.Error503ServiceUnavailable("backup service unavailable")
		}
		art, err := s.backup.ExportFull(ctx, principalFromCtx(ctx), in.Format)
		if err != nil {
			return nil, mapError(err)
		}
		return &ExportFullOutput{
			ContentType:        art.ContentType,
			ContentDisposition: `attachment; filename="` + art.Filename + `"`,
			Body:               art.Data,
		}, nil
	})

	// Empty-DB Atomic Restore (Web Session ONLY)
	huma.Register(s.api, huma.Operation{
		OperationID:  "restoreFullExport",
		Method:       http.MethodPost,
		Path:         "/api/v1/import/restore",
		Summary:      "Atomically restore a versioned FullExport JSON into an empty library and rebuild search indexes (Web session only)",
		Tags:         []string{"Backups"},
		Security:     sessionOnly,
		Middlewares:  huma.Middlewares{s.requireWebSessionMiddleware},
		MaxBodyBytes: maxRestoreRequestBodyBytes,
	}, func(ctx context.Context, in *RestoreFullInput) (*RestoreFullOutput, error) {
		if s.backup == nil {
			return nil, huma.Error503ServiceUnavailable("backup service unavailable")
		}
		report, err := s.backup.RestoreFullExport(ctx, principalFromCtx(ctx), fromFullExportDTO(in.Body))
		if err != nil {
			return nil, mapError(err)
		}
		return &RestoreFullOutput{
			Body: RestoreReportDTO{
				SchemaVersion:        report.SchemaVersion,
				StructureVersion:     report.StructureVersion,
				FoldersRestored:      report.FoldersRestored,
				TagsRestored:         report.TagsRestored,
				ItemsRestored:        report.ItemsRestored,
				TrashedItemsRestored: report.TrashedItemsRestored,
				SmartListsRestored:   report.SmartListsRestored,
				SnapshotsRestored:    report.SnapshotsRestored,
				TombstonesRestored:   report.TombstonesRestored,
				SearchIndexed:        report.SearchIndexed,
				GuideRestored:        report.GuideRestored,
				StartPageRestored:    report.StartPageRestored,
			},
		}, nil
	})

	// Settings GET / PUT (Web Session ONLY; WebDAV credentials encrypted at rest and masked on GET)
	huma.Register(s.api, huma.Operation{
		OperationID: "getSettings",
		Method:      http.MethodGet,
		Path:        "/api/v1/settings",
		Summary:     "Read system settings (outbound proxy, masked WebDAV backup config, UI preferences; Web session only)",
		Tags:        []string{"Settings"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*SettingsOutput, error) {
		if s.backup == nil {
			return nil, huma.Error503ServiceUnavailable("backup service unavailable")
		}
		settings, err := s.backup.GetSettings(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &SettingsOutput{Body: toSettingsDTO(settings)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "updateSettings",
		Method:      http.MethodPut,
		Path:        "/api/v1/settings",
		Summary:     "Update outbound proxy, encrypted WebDAV backup schedule/credentials, or UI preferences (Web session only)",
		Tags:        []string{"Settings"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *UpdateSettingsInput) (*SettingsOutput, error) {
		if s.backup == nil {
			return nil, huma.Error503ServiceUnavailable("backup service unavailable")
		}
		coreIn := core.UpdateSettingsInput{}
		if in.Body.Proxy != nil {
			p := domain.ProxyConfig{
				DefaultURL: in.Body.Proxy.DefaultURL,
				Scopes:     in.Body.Proxy.Scopes,
				NoProxy:    in.Body.Proxy.NoProxy,
			}
			coreIn.Proxy = &p
		}
		if in.Body.WebDAV != nil {
			coreIn.WebDAV = &core.UpdateWebDAVSettingsInput{
				Enabled:        in.Body.WebDAV.Enabled,
				URL:            in.Body.WebDAV.URL,
				Username:       in.Body.WebDAV.Username,
				Password:       in.Body.WebDAV.Password,
				ClearPassword:  in.Body.WebDAV.ClearPassword,
				RemotePath:     in.Body.WebDAV.RemotePath,
				Cron:           in.Body.WebDAV.Cron,
				RetentionCount: in.Body.WebDAV.RetentionCount,
			}
		}
		if in.Body.AI != nil {
			coreIn.AI = fromUpdateAISettingsDTO(in.Body.AI)
		}
		if in.Body.Telegram != nil {
			coreIn.Telegram = fromUpdateTelegramSettingsDTO(in.Body.Telegram)
		}
		if in.Body.UI != nil {
			u := domain.UIPrefs{
				Language: in.Body.UI.Language,
				Theme:    in.Body.UI.Theme,
			}
			coreIn.UI = &u
		}

		updated, err := s.backup.UpdateSettings(ctx, principalFromCtx(ctx), coreIn)
		if err != nil {
			return nil, mapError(err)
		}
		return &SettingsOutput{Body: toSettingsDTO(updated)}, nil
	})

	// WebDAV Manual Trigger & History (Web Session ONLY)
	huma.Register(s.api, huma.Operation{
		OperationID:   "runWebDAVBackup",
		Method:        http.MethodPost,
		Path:          "/api/v1/backups/webdav/run",
		Summary:       "Trigger a manual WebDAV backup job immediately (Web session only)",
		Tags:          []string{"Backups"},
		Security:      sessionOnly,
		Middlewares:   huma.Middlewares{s.requireWebSessionMiddleware},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, _ *struct{}) (*WebDAVBackupRunOutput, error) {
		if s.backup == nil {
			return nil, huma.Error503ServiceUnavailable("backup service unavailable")
		}
		run, err := s.backup.EnqueueManualWebDAVBackup(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &WebDAVBackupRunOutput{Body: toWebDAVBackupRunDTO(run)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "listWebDAVBackupHistory",
		Method:      http.MethodGet,
		Path:        "/api/v1/backups/webdav/history",
		Summary:     "List WebDAV backup execution history and current schedule status (Web session only)",
		Tags:        []string{"Backups"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *ListWebDAVBackupHistoryInput) (*ListWebDAVBackupHistoryOutput, error) {
		if s.backup == nil {
			return nil, huma.Error503ServiceUnavailable("backup service unavailable")
		}
		hist, err := s.backup.ListWebDAVBackupHistory(ctx, principalFromCtx(ctx), in.Limit, in.Offset)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListWebDAVBackupHistoryOutput{}
		out.Body.Runs = make([]WebDAVBackupRunDTO, 0, len(hist.Runs))
		for _, r := range hist.Runs {
			out.Body.Runs = append(out.Body.Runs, toWebDAVBackupRunDTO(r))
		}
		out.Body.Total = hist.Total
		out.Body.Limit = hist.Limit
		out.Body.Offset = hist.Offset
		out.Body.Enabled = hist.Enabled
		out.Body.Cron = hist.Cron
		out.Body.RetentionCount = hist.RetentionCount
		out.Body.NextRunAt = hist.NextRunAt
		return out, nil
	})
}

// ---------- DTO Mappers ----------

func toSettingsDTO(s domain.AppSettings) SettingsDTO {
	return SettingsDTO{
		Proxy: ProxyConfigDTO{
			DefaultURL: s.Proxy.DefaultURL,
			Scopes:     s.Proxy.Scopes,
			NoProxy:    s.Proxy.NoProxy,
		},
		WebDAV: WebDAVSettingsDTO{
			Enabled:        s.WebDAV.Enabled,
			URL:            s.WebDAV.URL,
			Username:       s.WebDAV.Username,
			PasswordSet:    s.WebDAV.PasswordSet,
			RemotePath:     s.WebDAV.RemotePath,
			Cron:           s.WebDAV.Cron,
			RetentionCount: s.WebDAV.RetentionCount,
			NextRunAt:      s.WebDAV.NextRunAt,
		},
		AI: AISettingsDTO{
			Enabled:          s.AI.Enabled,
			RecommendEnabled: s.AI.RecommendEnabled,
			EnrichEnabled:    s.AI.EnrichEnabled,
			EnrichPaused:     s.AI.EnrichPaused,
			Primary: AIProviderDTO{
				BaseURL:   s.AI.Primary.BaseURL,
				Model:     s.AI.Primary.Model,
				APIKeySet: s.AI.Primary.APIKeySet,
			},
			Fallback: AIProviderDTO{
				BaseURL:   s.AI.Fallback.BaseURL,
				Model:     s.AI.Fallback.Model,
				APIKeySet: s.AI.Fallback.APIKeySet,
			},
			PromptVersion: s.AI.PromptVersion,
			Configured:    s.AI.Configured,
		},
		Telegram: toTelegramSettingsDTO(s.Telegram),
		UI: UIPrefsDTO{
			Language: s.UI.Language,
			Theme:    s.UI.Theme,
		},
	}
}

func toWebDAVBackupRunDTO(r domain.WebDAVBackupRun) WebDAVBackupRunDTO {
	return WebDAVBackupRunDTO{
		ID:          r.ID,
		Status:      string(r.Status),
		Trigger:     string(r.Trigger),
		Attempts:    r.Attempts,
		MaxAttempts: r.MaxAttempts,
		LastError:   r.LastError,
		Result: WebDAVBackupResultDTO{
			Trigger:             string(r.Result.Trigger),
			Filename:            r.Result.Filename,
			RemotePath:          r.Result.RemotePath,
			SizeBytes:           r.Result.SizeBytes,
			DBSizeBytes:         r.Result.DBSizeBytes,
			ExportJSONSizeBytes: r.Result.ExportJSONSizeBytes,
			ItemCount:           r.Result.ItemCount,
			FolderCount:         r.Result.FolderCount,
			TagCount:            r.Result.TagCount,
			SnapshotCount:       r.Result.SnapshotCount,
			TombstoneCount:      r.Result.TombstoneCount,
			PrunedFiles:         r.Result.PrunedFiles,
			RetainedCount:       r.Result.RetainedCount,
			DurationMS:          r.Result.DurationMS,
			CompletedAt:         r.Result.CompletedAt,
		},
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func fromFullExportDTO(in FullExportDTO) domain.FullExport {
	folders := make([]domain.ExportFolder, 0, len(in.Folders))
	for _, f := range in.Folders {
		folders = append(folders, domain.ExportFolder{
			ID:        f.ID,
			ParentID:  f.ParentID,
			Name:      f.Name,
			Icon:      f.Icon,
			SortOrder: f.SortOrder,
			IsPrivate: f.IsPrivate,
			CreatedAt: f.CreatedAt,
			UpdatedAt: f.UpdatedAt,
		})
	}
	tags := make([]domain.ExportTag, 0, len(in.Tags))
	for _, t := range in.Tags {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			name = strings.TrimSpace(t.LegacyNameEN)
		}
		tags = append(tags, domain.ExportTag{
			ID:           t.ID,
			ParentID:     t.ParentID,
			Name:         name,
			LegacyNameZH: strings.TrimSpace(t.LegacyNameZH),
			Aliases:      t.Aliases,
			Status:       domain.TagStatus(t.Status),
			Description:  t.Description,
			CreatedAt:    t.CreatedAt,
			UpdatedAt:    t.UpdatedAt,
		})
	}
	items := make([]domain.ExportItem, 0, len(in.Items))
	for _, it := range in.Items {
		items = append(items, domain.ExportItem{
			ID:                 it.ID,
			URL:                it.URL,
			CanonicalKey:       it.CanonicalKey,
			Platform:           it.Platform,
			Kind:               domain.ItemKind(it.Kind),
			ExternalID:         it.ExternalID,
			Title:              it.Title,
			OriginalTitle:      it.OriginalTitle,
			Note:               it.Note,
			FolderID:           it.FolderID,
			TagIDs:             it.TagIDs,
			ThumbnailPath:      it.ThumbnailPath,
			ThumbnailSourceURL: it.ThumbnailSourceURL,
			AISummary:          it.AISummary,
			Keywords:           it.Keywords,
			MetaJSON:           it.MetaJSON,
			CaptureChannel:     domain.CaptureChannel(it.CaptureChannel),
			SourceCreatedAt:    it.SourceCreatedAt,
			ContentHash:        it.ContentHash,
			CreatedAt:          it.CreatedAt,
			UpdatedAt:          it.UpdatedAt,
			DeletedAt:          it.DeletedAt,
		})
	}
	smartlists := make([]domain.ExportSmartList, 0, len(in.SmartLists))
	for _, sl := range in.SmartLists {
		smartlists = append(smartlists, domain.ExportSmartList{
			ID:           sl.ID,
			ParentID:     sl.ParentID,
			Name:         sl.Name,
			Icon:         sl.Icon,
			QueryASTJSON: sl.QueryASTJSON,
			ViewMode:     sl.ViewMode,
			SortBy:       sl.SortBy,
			SortDir:      sl.SortDir,
			SortOrder:    sl.SortOrder,
			CreatedAt:    sl.CreatedAt,
			UpdatedAt:    sl.UpdatedAt,
		})
	}
	snapshots := make([]domain.ExportStructureSnapshot, 0, len(in.StructureSnapshots))
	for _, sn := range in.StructureSnapshots {
		snapshots = append(snapshots, domain.ExportStructureSnapshot{
			ID:               sn.ID,
			Label:            sn.Label,
			Trigger:          domain.SnapshotTrigger(sn.Trigger),
			PlanID:           sn.PlanID,
			StructureVersion: sn.StructureVersion,
			GuideMarkdown:    sn.GuideMarkdown,
			PayloadGzip:      sn.PayloadGzip,
			Stats: domain.SnapshotStats{
				FolderCount:    sn.Stats.FolderCount,
				TagCount:       sn.Stats.TagCount,
				FormalTagCount: sn.Stats.FormalTagCount,
				DraftTagCount:  sn.Stats.DraftTagCount,
				ItemCount:      sn.Stats.ItemCount,
				InboxItemCount: sn.Stats.InboxItemCount,
				SmartListCount: sn.Stats.SmartListCount,
			},
			CreatedAt: sn.CreatedAt,
		})
	}
	tombstones := make([]domain.ExportTombstone, 0, len(in.Tombstones))
	for _, tb := range in.Tombstones {
		tombstones = append(tombstones, domain.ExportTombstone{
			ID:            tb.ID,
			CanonicalKey:  tb.CanonicalKey,
			Platform:      tb.Platform,
			ExternalID:    tb.ExternalID,
			TitleSnapshot: tb.TitleSnapshot,
			URLSnapshot:   tb.URLSnapshot,
			DeletedAt:     tb.DeletedAt,
		})
	}
	var startPage *domain.StartPageConfig
	if in.StartPage != nil {
		sp := fromStartPageConfigDTO(*in.StartPage)
		startPage = &sp
	}
	return domain.FullExport{
		SchemaVersion:    in.SchemaVersion,
		ExportedAt:       in.ExportedAt,
		StructureVersion: in.StructureVersion,
		Guide: domain.GuideExport{
			Markdown:  in.Guide.Markdown,
			UpdatedAt: in.Guide.UpdatedAt,
		},
		Folders:            folders,
		Tags:               tags,
		Items:              items,
		SmartLists:         smartlists,
		StructureSnapshots: snapshots,
		Tombstones:         tombstones,
		StartPage:          startPage,
	}
}
