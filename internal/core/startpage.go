package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
)

var (
	startPresetIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	startGroupIDPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	unsafeCSSPatterns    = []string{
		"</style",
		"@import",
		"javascript:",
		"vbscript:",
		"expression(",
		"-moz-binding",
		"behavior:",
	}
)

// StartPageStore is the minimal persistence seam needed by the StartPage core module.
type StartPageStore interface {
	GetAppSettingRaw(ctx context.Context, key string) (valueJSON string, updatedAt time.Time, found bool, err error)
	UpsertAppSettingRaw(ctx context.Context, key, valueJSON string, updatedAt time.Time) error
}

// StartPageSmartListExecutor evaluates pinned SmartLists for /start view bundling.
type StartPageSmartListExecutor interface {
	ExecuteSmartList(ctx context.Context, principal domain.Principal, id string, opts domain.SmartListQueryOptions) (domain.SmartListItemsResult, error)
}

// StartPageOptions configures StartPage dependencies and deterministic clocks.
type StartPageOptions struct {
	SmartLists StartPageSmartListExecutor
	Now        func() time.Time
}

// StartPage is the deep core module owning /start multi-preset JSON + custom CSS configuration,
// safety validation, and single-round-trip view bundling with pinned SmartList items.
type StartPage struct {
	store      StartPageStore
	smartlists StartPageSmartListExecutor
	now        func() time.Time
}

// NewStartPage constructs a StartPage core module.
func NewStartPage(store StartPageStore, opts StartPageOptions) *StartPage {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &StartPage{
		store:      store,
		smartlists: opts.SmartLists,
		now:        nowFn,
	}
}

// GetConfig returns the persisted /start configuration (or built-in defaults if not saved yet).
// Readable by Web Session, read_only Token, and read_write Token.
func (s *StartPage) GetConfig(ctx context.Context, principal domain.Principal) (domain.StartPageConfig, error) {
	if !principal.CanRead() {
		return domain.StartPageConfig{}, domain.ErrForbidden
	}
	return s.loadConfig(ctx)
}

// UpdateConfig validates, normalizes, and persists the /start JSON + custom CSS configuration.
// Writable by Web Session and read_write Bearer Tokens so external Agents can also tune /start layouts.
func (s *StartPage) UpdateConfig(ctx context.Context, principal domain.Principal, in domain.StartPageConfig) (domain.StartPageConfig, error) {
	if !principal.CanWrite() {
		return domain.StartPageConfig{}, domain.ErrForbidden
	}
	normalized, err := ValidateAndNormalizeStartPageConfig(in)
	if err != nil {
		return domain.StartPageConfig{}, err
	}

	now := s.now().UTC()
	stored := normalized
	stored.UpdatedAt = nil // Stored separately in app_settings.updated_at

	raw, err := json.Marshal(stored)
	if err != nil {
		return domain.StartPageConfig{}, fmt.Errorf("marshal start_page_config: %w", err)
	}
	if err := s.store.UpsertAppSettingRaw(ctx, domain.StartPageSettingKey, string(raw), now); err != nil {
		return domain.StartPageConfig{}, err
	}
	normalized.UpdatedAt = &now
	return normalized, nil
}

// GetView loads the /start configuration, resolves the requested (or default) preset,
// and executes all pinned SmartList sections in one call. Missing SmartLists are reported
// gracefully per-section rather than failing the entire start page.
func (s *StartPage) GetView(ctx context.Context, principal domain.Principal, presetID string) (domain.StartPageView, error) {
	if !principal.CanRead() {
		return domain.StartPageView{}, domain.ErrForbidden
	}
	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return domain.StartPageView{}, err
	}

	active := resolveStartPagePreset(cfg, presetID)
	sections := make([]domain.StartPageSmartListSectionData, 0, len(active.Modules.SmartLists.Sections))
	if active.Modules.SmartLists.Enabled {
		for _, sec := range active.Modules.SmartLists.Sections {
			item := domain.StartPageSmartListSectionData{
				SmartListID: sec.SmartListID,
				Title:       sec.Title,
				Limit:       sec.Limit,
				Items:       []domain.Item{},
			}
			if s.smartlists == nil {
				item.Missing = true
				sections = append(sections, item)
				continue
			}
			res, execErr := s.smartlists.ExecuteSmartList(ctx, principal, sec.SmartListID, domain.SmartListQueryOptions{
				Limit:  sec.Limit,
				Offset: 0,
			})
			if execErr != nil {
				if errors.Is(execErr, domain.ErrNotFound) {
					item.Missing = true
					if item.Title == "" {
						item.Title = sec.SmartListID
					}
					sections = append(sections, item)
					continue
				}
				return domain.StartPageView{}, execErr
			}
			summary := res.SmartList
			item.SmartList = &summary
			if item.Title == "" {
				item.Title = summary.Name
			}
			item.Items = res.Items
			if item.Items == nil {
				item.Items = []domain.Item{}
			}
			item.Total = res.Total
			sections = append(sections, item)
		}
	}

	return domain.StartPageView{
		Config:            cfg,
		ActivePreset:      active,
		SmartListSections: sections,
	}, nil
}

func (s *StartPage) loadConfig(ctx context.Context) (domain.StartPageConfig, error) {
	raw, updatedAt, found, err := s.store.GetAppSettingRaw(ctx, domain.StartPageSettingKey)
	if err != nil {
		return domain.StartPageConfig{}, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return domain.DefaultStartPageConfig(), nil
	}
	var cfg domain.StartPageConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return domain.StartPageConfig{}, fmt.Errorf("decode start_page_config: %w", err)
	}
	normalized, err := ValidateAndNormalizeStartPageConfig(cfg)
	if err != nil {
		return domain.StartPageConfig{}, fmt.Errorf("stored start_page_config invalid: %w", err)
	}
	if !updatedAt.IsZero() {
		ts := updatedAt.UTC()
		normalized.UpdatedAt = &ts
	}
	return normalized, nil
}

func resolveStartPagePreset(cfg domain.StartPageConfig, requestedID string) domain.StartPagePreset {
	req := strings.ToLower(strings.TrimSpace(requestedID))
	if req != "" {
		for _, p := range cfg.Presets {
			if p.ID == req {
				return p
			}
		}
	}
	for _, p := range cfg.Presets {
		if p.ID == cfg.DefaultPresetID {
			return p
		}
	}
	return cfg.Presets[0]
}

// ValidateAndNormalizeStartPageConfig enforces schema, preset uniqueness, safe link URLs,
// bounded counts, and scoped custom CSS guardrails.
func ValidateAndNormalizeStartPageConfig(in domain.StartPageConfig) (domain.StartPageConfig, error) {
	schemaVer := in.SchemaVersion
	if schemaVer == 0 {
		schemaVer = domain.StartPageSchemaVersion
	}
	if schemaVer != domain.StartPageSchemaVersion {
		return domain.StartPageConfig{}, fmt.Errorf("%w: unsupported start page schema_version %d (expected %d)",
			domain.ErrInvalidInput, schemaVer, domain.StartPageSchemaVersion)
	}
	if len(in.Presets) == 0 {
		return domain.StartPageConfig{}, fmt.Errorf("%w: at least one start page preset is required", domain.ErrInvalidInput)
	}
	if len(in.Presets) > domain.MaxStartPagePresets {
		return domain.StartPageConfig{}, fmt.Errorf("%w: at most %d start page presets are allowed", domain.ErrInvalidInput, domain.MaxStartPagePresets)
	}

	seenPresets := make(map[string]struct{}, len(in.Presets))
	presets := make([]domain.StartPagePreset, 0, len(in.Presets))
	for i, rawPreset := range in.Presets {
		p, err := validateAndNormalizePreset(rawPreset, i)
		if err != nil {
			return domain.StartPageConfig{}, err
		}
		if _, dup := seenPresets[p.ID]; dup {
			return domain.StartPageConfig{}, fmt.Errorf("%w: duplicate preset id %q", domain.ErrInvalidInput, p.ID)
		}
		seenPresets[p.ID] = struct{}{}
		presets = append(presets, p)
	}

	defaultID := strings.ToLower(strings.TrimSpace(in.DefaultPresetID))
	if defaultID == "" {
		defaultID = presets[0].ID
	}
	if _, ok := seenPresets[defaultID]; !ok {
		return domain.StartPageConfig{}, fmt.Errorf("%w: default_preset_id %q does not match any preset", domain.ErrInvalidInput, defaultID)
	}

	return domain.StartPageConfig{
		SchemaVersion:   schemaVer,
		DefaultPresetID: defaultID,
		Presets:         presets,
		UpdatedAt:       in.UpdatedAt,
	}, nil
}

func validateAndNormalizePreset(in domain.StartPagePreset, idx int) (domain.StartPagePreset, error) {
	id := strings.ToLower(strings.TrimSpace(in.ID))
	if !startPresetIDPattern.MatchString(id) {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset[%d].id %q must match ^[a-z0-9][a-z0-9_-]{0,39}$",
			domain.ErrInvalidInput, idx, in.ID)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q name must be 1..64 characters", domain.ErrInvalidInput, id)
	}
	desc := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(desc) > 200 {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q description exceeds 200 characters", domain.ErrInvalidInput, id)
	}

	// Module 1: Search
	searchPlaceholder := strings.TrimSpace(in.Modules.Search.Placeholder)
	if utf8.RuneCountInString(searchPlaceholder) > 120 {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q search.placeholder exceeds 120 characters", domain.ErrInvalidInput, id)
	}
	searchMod := domain.StartSearchModule{
		Enabled:     in.Modules.Search.Enabled,
		Placeholder: searchPlaceholder,
		Autofocus:   in.Modules.Search.Autofocus,
	}

	// Module 2: Quick Links
	qlCols := in.Modules.QuickLinks.Columns
	if qlCols == 0 {
		qlCols = 3
	}
	if qlCols < 1 || qlCols > 4 {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q quick_links.columns must be between 1 and 4", domain.ErrInvalidInput, id)
	}
	if len(in.Modules.QuickLinks.Groups) > domain.MaxStartPageLinkGroups {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q exceeds max %d quick-link groups", domain.ErrInvalidInput, id, domain.MaxStartPageLinkGroups)
	}
	seenGroupIDs := make(map[string]struct{}, len(in.Modules.QuickLinks.Groups))
	groups := make([]domain.StartLinkGroup, 0, len(in.Modules.QuickLinks.Groups))
	for gi, rg := range in.Modules.QuickLinks.Groups {
		gTitle := strings.TrimSpace(rg.Title)
		if gTitle == "" || utf8.RuneCountInString(gTitle) > 64 {
			return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q group[%d].title must be 1..64 characters", domain.ErrInvalidInput, id, gi)
		}
		gID := strings.ToLower(strings.TrimSpace(rg.ID))
		if gID == "" {
			gID = fmt.Sprintf("group-%d", gi+1)
		}
		if !startGroupIDPattern.MatchString(gID) {
			return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q group[%d].id %q must match ^[a-z0-9][a-z0-9_-]{0,47}$",
				domain.ErrInvalidInput, id, gi, rg.ID)
		}
		if _, dup := seenGroupIDs[gID]; dup {
			return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q duplicate group id %q", domain.ErrInvalidInput, id, gID)
		}
		seenGroupIDs[gID] = struct{}{}

		if len(rg.Links) > domain.MaxStartPageLinksPerGroup {
			return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q group %q exceeds max %d links",
				domain.ErrInvalidInput, id, gID, domain.MaxStartPageLinksPerGroup)
		}
		links := make([]domain.StartQuickLink, 0, len(rg.Links))
		for li, rl := range rg.Links {
			lTitle := strings.TrimSpace(rl.Title)
			if lTitle == "" || utf8.RuneCountInString(lTitle) > 120 {
				return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q group %q link[%d].title must be 1..120 characters",
					domain.ErrInvalidInput, id, gID, li)
			}
			lURL, err := validateStartPageLinkURL(rl.URL)
			if err != nil {
				return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q group %q link %q: %w",
					domain.ErrInvalidInput, id, gID, lTitle, err)
			}
			lSub := strings.TrimSpace(rl.Subtitle)
			if utf8.RuneCountInString(lSub) > 160 {
				return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q group %q link %q subtitle exceeds 160 characters",
					domain.ErrInvalidInput, id, gID, lTitle)
			}
			lIcon := strings.TrimSpace(rl.Icon)
			if utf8.RuneCountInString(lIcon) > 32 {
				return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q group %q link %q icon exceeds 32 characters",
					domain.ErrInvalidInput, id, gID, lTitle)
			}
			links = append(links, domain.StartQuickLink{
				Title:    lTitle,
				URL:      lURL,
				Subtitle: lSub,
				Icon:     lIcon,
			})
		}
		groups = append(groups, domain.StartLinkGroup{
			ID:    gID,
			Title: gTitle,
			Links: links,
		})
	}
	quickLinksMod := domain.StartQuickLinksModule{
		Enabled: in.Modules.QuickLinks.Enabled,
		Columns: qlCols,
		Groups:  groups,
	}

	// Module 3: Pinned SmartLists
	slCols := in.Modules.SmartLists.Columns
	if slCols == 0 {
		slCols = 2
	}
	if slCols < 1 || slCols > 3 {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q smartlists.columns must be between 1 and 3", domain.ErrInvalidInput, id)
	}
	if len(in.Modules.SmartLists.Sections) > domain.MaxStartPageSmartListSections {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q exceeds max %d pinned smartlists",
			domain.ErrInvalidInput, id, domain.MaxStartPageSmartListSections)
	}
	sections := make([]domain.StartSmartListSection, 0, len(in.Modules.SmartLists.Sections))
	for si, rs := range in.Modules.SmartLists.Sections {
		slID := strings.TrimSpace(rs.SmartListID)
		if slID == "" || len(slID) > 64 {
			return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q smartlists.sections[%d].smartlist_id must be 1..64 characters",
				domain.ErrInvalidInput, id, si)
		}
		sTitle := strings.TrimSpace(rs.Title)
		if utf8.RuneCountInString(sTitle) > 80 {
			return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q smartlists.sections[%d].title exceeds 80 characters",
				domain.ErrInvalidInput, id, si)
		}
		limit := rs.Limit
		if limit == 0 {
			limit = domain.DefaultStartPageSmartListLim
		}
		if limit < 1 || limit > domain.MaxStartPageSmartListLimit {
			return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q smartlists.sections[%d].limit must be between 1 and %d",
				domain.ErrInvalidInput, id, si, domain.MaxStartPageSmartListLimit)
		}
		sections = append(sections, domain.StartSmartListSection{
			SmartListID: slID,
			Title:       sTitle,
			Limit:       limit,
		})
	}
	smartListsMod := domain.StartSmartListsModule{
		Enabled:  in.Modules.SmartLists.Enabled,
		Columns:  slCols,
		Sections: sections,
	}

	// Optional Custom CSS safety checks
	customCSS := strings.TrimSpace(in.CustomCSS)
	if err := validateStartPageCustomCSS(customCSS); err != nil {
		return domain.StartPagePreset{}, fmt.Errorf("%w: preset %q custom_css: %w", domain.ErrInvalidInput, id, err)
	}

	return domain.StartPagePreset{
		ID:          id,
		Name:        name,
		Description: desc,
		Modules: domain.StartPageModules{
			Search:     searchMod,
			QuickLinks: quickLinksMod,
			SmartLists: smartListsMod,
		},
		CustomCSS: customCSS,
	}, nil
}

func validateStartPageLinkURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" || len(u) > 2048 {
		return "", errors.New("url must be 1..2048 characters")
	}
	if strings.ContainsAny(u, "\r\n\t") {
		return "", errors.New("url must not contain control characters")
	}
	// Allow safe same-origin relative paths (e.g. "/", "/plans", "/settings/ai"),
	// rejecting protocol-relative URLs like "//evil.example".
	if strings.HasPrefix(u, "/") {
		if strings.HasPrefix(u, "//") {
			return "", errors.New("protocol-relative URLs are not allowed")
		}
		return u, nil
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return "", fmt.Errorf("malformed url: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("url must be a safe http://, https://, or relative /path")
	}
	return u, nil
}

func validateStartPageCustomCSS(css string) error {
	if css == "" {
		return nil
	}
	if len(css) > domain.MaxStartPageCustomCSSBytes {
		return fmt.Errorf("exceeds maximum size of %d bytes", domain.MaxStartPageCustomCSSBytes)
	}
	if strings.ContainsRune(css, 0) {
		return errors.New("must not contain NUL bytes")
	}
	// Normalize whitespace-stripped lowercase view as well so obfuscations like "</ style" fail.
	lower := strings.ToLower(css)
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			return -1
		}
		return r
	}, lower)
	for _, forbidden := range unsafeCSSPatterns {
		if strings.Contains(lower, forbidden) || strings.Contains(compact, forbidden) {
			return fmt.Errorf("disallowed directive or token %q", forbidden)
		}
	}
	return nil
}
