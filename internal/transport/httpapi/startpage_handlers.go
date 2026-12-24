package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/domain"
)

// ---------- Start Page (/start) DTOs ----------

type StartSearchModuleDTO struct {
	Enabled     bool   `json:"enabled"`
	Placeholder string `json:"placeholder,omitempty" maxLength:"120"`
	Autofocus   bool   `json:"autofocus"`
}

type StartQuickLinkDTO struct {
	Title    string `json:"title" minLength:"1" maxLength:"120"`
	URL      string `json:"url" minLength:"1" maxLength:"2048" doc:"Safe http://, https://, or relative /path URL."`
	Subtitle string `json:"subtitle,omitempty" maxLength:"160"`
	Icon     string `json:"icon,omitempty" maxLength:"32"`
}

type StartLinkGroupDTO struct {
	ID    string              `json:"id,omitempty" maxLength:"48"`
	Title string              `json:"title" minLength:"1" maxLength:"64"`
	Links []StartQuickLinkDTO `json:"links"`
}

type StartQuickLinksModuleDTO struct {
	Enabled bool                `json:"enabled"`
	Columns int                 `json:"columns,omitempty" minimum:"1" maximum:"4"`
	Groups  []StartLinkGroupDTO `json:"groups"`
}

type StartSmartListSectionDTO struct {
	SmartListID string `json:"smartlist_id" minLength:"1" maxLength:"64"`
	Title       string `json:"title,omitempty" maxLength:"80"`
	Limit       int    `json:"limit,omitempty" minimum:"1" maximum:"50"`
}

type StartSmartListsModuleDTO struct {
	Enabled  bool                       `json:"enabled"`
	Columns  int                        `json:"columns,omitempty" minimum:"1" maximum:"3"`
	Sections []StartSmartListSectionDTO `json:"sections"`
}

type StartPageModulesDTO struct {
	Search     StartSearchModuleDTO     `json:"search"`
	QuickLinks StartQuickLinksModuleDTO `json:"quick_links"`
	SmartLists StartSmartListsModuleDTO `json:"smartlists"`
}

type StartPagePresetDTO struct {
	ID          string              `json:"id" minLength:"1" maxLength:"40"`
	Name        string              `json:"name" minLength:"1" maxLength:"64"`
	Description string              `json:"description,omitempty" maxLength:"200"`
	Modules     StartPageModulesDTO `json:"modules"`
	CustomCSS   string              `json:"custom_css,omitempty" maxLength:"32768" doc:"Optional custom CSS scoped to /start (disallows @import, </style, javascript:, expression())."`
}

type StartPageConfigDTO struct {
	SchemaVersion   int                  `json:"schema_version,omitempty" minimum:"1" maximum:"1"`
	DefaultPresetID string               `json:"default_preset_id,omitempty" maxLength:"40"`
	Presets         []StartPagePresetDTO `json:"presets" minItems:"1" maxItems:"20"`
	UpdatedAt       *time.Time           `json:"updated_at,omitempty"`
}

type StartPageConfigOutput struct {
	Body StartPageConfigDTO
}

type UpdateStartPageConfigInput struct {
	Body StartPageConfigDTO
}

type StartPageSmartListSectionDataDTO struct {
	SmartListID string        `json:"smartlist_id"`
	Title       string        `json:"title"`
	Limit       int           `json:"limit"`
	Missing     bool          `json:"missing"`
	SmartList   *SmartListDTO `json:"smartlist,omitempty"`
	Items       []ItemDTO     `json:"items"`
	Total       int64         `json:"total"`
}

type GetStartPageViewInput struct {
	Preset string `query:"preset" doc:"Optional preset ID (defaults to default_preset_id when omitted or unknown)."`
}

type StartPageViewOutput struct {
	Body struct {
		Config            StartPageConfigDTO                 `json:"config"`
		ActivePreset      StartPagePresetDTO                 `json:"active_preset"`
		SmartListSections []StartPageSmartListSectionDataDTO `json:"smartlist_sections"`
	}
}

func (s *Server) registerStartPageRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "getStartPageConfig",
		Method:      http.MethodGet,
		Path:        "/api/v1/start-page",
		Summary:     "Read /start lightweight start-page JSON + optional custom CSS presets",
		Tags:        []string{"StartPage"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*StartPageConfigOutput, error) {
		if s.startPage == nil {
			return nil, huma.Error503ServiceUnavailable("start page service unavailable")
		}
		cfg, err := s.startPage.GetConfig(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &StartPageConfigOutput{Body: toStartPageConfigDTO(cfg)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "updateStartPageConfig",
		Method:      http.MethodPut,
		Path:        "/api/v1/start-page",
		Summary:     "Update /start multi-preset JSON + optional custom CSS configuration (Web session or read_write token)",
		Tags:        []string{"StartPage"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *UpdateStartPageConfigInput) (*StartPageConfigOutput, error) {
		if s.startPage == nil {
			return nil, huma.Error503ServiceUnavailable("start page service unavailable")
		}
		updated, err := s.startPage.UpdateConfig(ctx, principalFromCtx(ctx), fromStartPageConfigDTO(in.Body))
		if err != nil {
			return nil, mapError(err)
		}
		return &StartPageConfigOutput{Body: toStartPageConfigDTO(updated)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "getStartPageView",
		Method:      http.MethodGet,
		Path:        "/api/v1/start-page/view",
		Summary:     "Fetch /start configuration, resolved active preset, and live pinned SmartList items in one round-trip",
		Tags:        []string{"StartPage"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, in *GetStartPageViewInput) (*StartPageViewOutput, error) {
		if s.startPage == nil {
			return nil, huma.Error503ServiceUnavailable("start page service unavailable")
		}
		view, err := s.startPage.GetView(ctx, principalFromCtx(ctx), in.Preset)
		if err != nil {
			return nil, mapError(err)
		}
		out := &StartPageViewOutput{}
		out.Body.Config = toStartPageConfigDTO(view.Config)
		out.Body.ActivePreset = toStartPagePresetDTO(view.ActivePreset)
		out.Body.SmartListSections = make([]StartPageSmartListSectionDataDTO, 0, len(view.SmartListSections))
		for _, sec := range view.SmartListSections {
			items := make([]ItemDTO, 0, len(sec.Items))
			for _, it := range sec.Items {
				items = append(items, toItemDTO(it))
			}
			var slDTO *SmartListDTO
			if sec.SmartList != nil {
				mapped := toSmartListDTO(*sec.SmartList)
				slDTO = &mapped
			}
			out.Body.SmartListSections = append(out.Body.SmartListSections, StartPageSmartListSectionDataDTO{
				SmartListID: sec.SmartListID,
				Title:       sec.Title,
				Limit:       sec.Limit,
				Missing:     sec.Missing,
				SmartList:   slDTO,
				Items:       items,
				Total:       sec.Total,
			})
		}
		return out, nil
	})
}

// ---------- DTO Mappers ----------

func toStartPageConfigDTO(cfg domain.StartPageConfig) StartPageConfigDTO {
	presets := make([]StartPagePresetDTO, 0, len(cfg.Presets))
	for _, p := range cfg.Presets {
		presets = append(presets, toStartPagePresetDTO(p))
	}
	return StartPageConfigDTO{
		SchemaVersion:   cfg.SchemaVersion,
		DefaultPresetID: cfg.DefaultPresetID,
		Presets:         presets,
		UpdatedAt:       cfg.UpdatedAt,
	}
}

func toStartPagePresetDTO(p domain.StartPagePreset) StartPagePresetDTO {
	groups := make([]StartLinkGroupDTO, 0, len(p.Modules.QuickLinks.Groups))
	for _, g := range p.Modules.QuickLinks.Groups {
		links := make([]StartQuickLinkDTO, 0, len(g.Links))
		for _, l := range g.Links {
			links = append(links, StartQuickLinkDTO{
				Title:    l.Title,
				URL:      l.URL,
				Subtitle: l.Subtitle,
				Icon:     l.Icon,
			})
		}
		groups = append(groups, StartLinkGroupDTO{
			ID:    g.ID,
			Title: g.Title,
			Links: links,
		})
	}
	sections := make([]StartSmartListSectionDTO, 0, len(p.Modules.SmartLists.Sections))
	for _, s := range p.Modules.SmartLists.Sections {
		sections = append(sections, StartSmartListSectionDTO{
			SmartListID: s.SmartListID,
			Title:       s.Title,
			Limit:       s.Limit,
		})
	}
	return StartPagePresetDTO{
		ID:          p.ID,
		Name:        p.Name,
		Description: p.Description,
		Modules: StartPageModulesDTO{
			Search: StartSearchModuleDTO{
				Enabled:     p.Modules.Search.Enabled,
				Placeholder: p.Modules.Search.Placeholder,
				Autofocus:   p.Modules.Search.Autofocus,
			},
			QuickLinks: StartQuickLinksModuleDTO{
				Enabled: p.Modules.QuickLinks.Enabled,
				Columns: p.Modules.QuickLinks.Columns,
				Groups:  groups,
			},
			SmartLists: StartSmartListsModuleDTO{
				Enabled:  p.Modules.SmartLists.Enabled,
				Columns:  p.Modules.SmartLists.Columns,
				Sections: sections,
			},
		},
		CustomCSS: p.CustomCSS,
	}
}

func fromStartPageConfigDTO(in StartPageConfigDTO) domain.StartPageConfig {
	presets := make([]domain.StartPagePreset, 0, len(in.Presets))
	for _, p := range in.Presets {
		groups := make([]domain.StartLinkGroup, 0, len(p.Modules.QuickLinks.Groups))
		for _, g := range p.Modules.QuickLinks.Groups {
			links := make([]domain.StartQuickLink, 0, len(g.Links))
			for _, l := range g.Links {
				links = append(links, domain.StartQuickLink{
					Title:    l.Title,
					URL:      l.URL,
					Subtitle: l.Subtitle,
					Icon:     l.Icon,
				})
			}
			groups = append(groups, domain.StartLinkGroup{
				ID:    g.ID,
				Title: g.Title,
				Links: links,
			})
		}
		sections := make([]domain.StartSmartListSection, 0, len(p.Modules.SmartLists.Sections))
		for _, s := range p.Modules.SmartLists.Sections {
			sections = append(sections, domain.StartSmartListSection{
				SmartListID: s.SmartListID,
				Title:       s.Title,
				Limit:       s.Limit,
			})
		}
		presets = append(presets, domain.StartPagePreset{
			ID:          p.ID,
			Name:        p.Name,
			Description: p.Description,
			Modules: domain.StartPageModules{
				Search: domain.StartSearchModule{
					Enabled:     p.Modules.Search.Enabled,
					Placeholder: p.Modules.Search.Placeholder,
					Autofocus:   p.Modules.Search.Autofocus,
				},
				QuickLinks: domain.StartQuickLinksModule{
					Enabled: p.Modules.QuickLinks.Enabled,
					Columns: p.Modules.QuickLinks.Columns,
					Groups:  groups,
				},
				SmartLists: domain.StartSmartListsModule{
					Enabled:  p.Modules.SmartLists.Enabled,
					Columns:  p.Modules.SmartLists.Columns,
					Sections: sections,
				},
			},
			CustomCSS: p.CustomCSS,
		})
	}
	return domain.StartPageConfig{
		SchemaVersion:   in.SchemaVersion,
		DefaultPresetID: in.DefaultPresetID,
		Presets:         presets,
		UpdatedAt:       in.UpdatedAt,
	}
}
