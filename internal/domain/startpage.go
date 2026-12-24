package domain

import "time"

const (
	// StartPageSchemaVersion is the current schema version for start_page_config.
	StartPageSchemaVersion = 1
	// StartPageSettingKey is the app_settings key storing the persisted /start JSON config.
	StartPageSettingKey = "start_page_config"

	MaxStartPagePresets           = 20
	MaxStartPageLinkGroups        = 24
	MaxStartPageLinksPerGroup     = 50
	MaxStartPageSmartListSections = 20
	DefaultStartPageSmartListLim  = 8
	MaxStartPageSmartListLimit    = 50
	MaxStartPageCustomCSSBytes    = 32 * 1024
)

// StartPageConfig holds the multi-preset JSON + optional custom CSS configuration
// for MarkHub's lightweight /start page (D23).
type StartPageConfig struct {
	SchemaVersion   int               `json:"schema_version"`
	DefaultPresetID string            `json:"default_preset_id"`
	Presets         []StartPagePreset `json:"presets"`
	UpdatedAt       *time.Time        `json:"updated_at,omitempty"`
}

// StartPagePreset is a named layout configuration (e.g. work, study) driving the 3 /start modules.
type StartPagePreset struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Modules     StartPageModules `json:"modules"`
	CustomCSS   string           `json:"custom_css,omitempty"`
}

// StartPageModules strictly limits /start to 3 focused modules:
// top global search, pinned quick-link groups, and pinned SmartList sections.
type StartPageModules struct {
	Search     StartSearchModule     `json:"search"`
	QuickLinks StartQuickLinksModule `json:"quick_links"`
	SmartLists StartSmartListsModule `json:"smartlists"`
}

// StartSearchModule configures the top global search bar module on /start.
type StartSearchModule struct {
	Enabled     bool   `json:"enabled"`
	Placeholder string `json:"placeholder,omitempty"`
	Autofocus   bool   `json:"autofocus"`
}

// StartQuickLinksModule configures pinned quick-link groups on /start.
type StartQuickLinksModule struct {
	Enabled bool             `json:"enabled"`
	Columns int              `json:"columns"`
	Groups  []StartLinkGroup `json:"groups"`
}

// StartLinkGroup is a titled group of pinned quick links.
type StartLinkGroup struct {
	ID    string           `json:"id"`
	Title string           `json:"title"`
	Links []StartQuickLink `json:"links"`
}

// StartQuickLink is a single pinned entry in a /start quick-link group.
type StartQuickLink struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Subtitle string `json:"subtitle,omitempty"`
	Icon     string `json:"icon,omitempty"`
}

// StartSmartListsModule configures pinned SmartList sections on /start.
type StartSmartListsModule struct {
	Enabled  bool                    `json:"enabled"`
	Columns  int                     `json:"columns"`
	Sections []StartSmartListSection `json:"sections"`
}

// StartSmartListSection binds a pinned SmartList by its stable internal ID.
type StartSmartListSection struct {
	SmartListID string `json:"smartlist_id"`
	Title       string `json:"title,omitempty"`
	Limit       int    `json:"limit"`
}

// StartPageSmartListSectionData holds one resolved pinned SmartList section for /start rendering.
type StartPageSmartListSectionData struct {
	SmartListID string
	Title       string
	Limit       int
	Missing     bool
	SmartList   *SmartListSummary
	Items       []Item
	Total       int64
}

// StartPageView bundles the full StartPageConfig with the resolved active preset and live SmartList sections
// so /start can refresh in a single lightweight round-trip after instant local cache hydration.
type StartPageView struct {
	Config            StartPageConfig
	ActivePreset      StartPagePreset
	SmartListSections []StartPageSmartListSectionData
}

// DefaultStartPageConfig returns the built-in multi-preset baseline when no server config has been saved yet.
func DefaultStartPageConfig() StartPageConfig {
	return StartPageConfig{
		SchemaVersion:   StartPageSchemaVersion,
		DefaultPresetID: "work",
		Presets: []StartPagePreset{
			{
				ID:          "work",
				Name:        "日常工作",
				Description: "高频入口、全局检索与核心视图",
				Modules: StartPageModules{
					Search: StartSearchModule{
						Enabled:     true,
						Placeholder: "检索书签标题、笔记、双语标签或 README…",
						Autofocus:   true,
					},
					QuickLinks: StartQuickLinksModule{
						Enabled: true,
						Columns: 3,
						Groups: []StartLinkGroup{
							{
								ID:    "markhub",
								Title: "工作台入口",
								Links: []StartQuickLink{
									{Title: "全部条目", URL: "/", Subtitle: "打开主工作台"},
									{Title: "待审计划", URL: "/plans", Subtitle: "审阅 Agent 结构变更"},
									{Title: "结构快照", URL: "/snapshots", Subtitle: "查看与回滚历史结构"},
									{Title: "导入与墓碑", URL: "/imports", Subtitle: "平台搬家与查漏补缺"},
									{Title: "系统设置", URL: "/settings", Subtitle: "安全、代理、AI 与备份"},
								},
							},
						},
					},
					SmartLists: StartSmartListsModule{
						Enabled:  true,
						Columns:  2,
						Sections: []StartSmartListSection{},
					},
				},
			},
			{
				ID:          "study",
				Name:        "学习研究",
				Description: "专注教程、视频与资料视图",
				Modules: StartPageModules{
					Search: StartSearchModule{
						Enabled:     true,
						Placeholder: "搜索学习资料、视频笔记与仓库 README…",
						Autofocus:   true,
					},
					QuickLinks: StartQuickLinksModule{
						Enabled: true,
						Columns: 2,
						Groups: []StartLinkGroup{
							{
								ID:    "study-nav",
								Title: "常用入口",
								Links: []StartQuickLink{
									{Title: "主工作台", URL: "/", Subtitle: "返回全部书签"},
									{Title: "待审计划", URL: "/plans", Subtitle: "整理草稿与目录"},
								},
							},
						},
					},
					SmartLists: StartSmartListsModule{
						Enabled:  true,
						Columns:  2,
						Sections: []StartSmartListSection{},
					},
				},
			},
		},
	}
}
