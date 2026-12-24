package domain

import "time"

// OutboundScope identifies an outbound network feature for per-scope proxy routing.
type OutboundScope string

const (
	ScopeDefault   OutboundScope = "default"
	ScopeThumbnail OutboundScope = "thumbnail"
	ScopeGitHub    OutboundScope = "github"
	ScopeRaindrop  OutboundScope = "raindrop"
	ScopeAI        OutboundScope = "ai"
	ScopeWebDAV    OutboundScope = "webdav"
	ScopeShortLink OutboundScope = "short_link"
	ScopeTelegram  OutboundScope = "telegram"
	ScopeYouTube   OutboundScope = "youtube"
	ScopeForum     OutboundScope = "forum"
)

// Valid reports whether s is a supported outbound proxy scope.
func (s OutboundScope) Valid() bool {
	switch s {
	case ScopeDefault, ScopeThumbnail, ScopeGitHub, ScopeRaindrop,
		ScopeAI, ScopeWebDAV, ScopeShortLink, ScopeTelegram, ScopeYouTube, ScopeForum:
		return true
	default:
		return false
	}
}

// ProxyConfig configures unified and per-scope outbound HTTP/SOCKS5 proxies.
// Stored under app_settings["proxy_config"] (and optionally defaulted via MARKHUB_OUTBOUND_PROXY).
type ProxyConfig struct {
	// DefaultURL is the fallback proxy URL (e.g. "http://127.0.0.1:7890" or "socks5://127.0.0.1:7890").
	DefaultURL string `json:"default_url,omitempty"`
	// Scopes holds optional per-scope overrides keyed by OutboundScope.
	// Use "direct" to explicitly bypass DefaultURL for a scope.
	Scopes map[string]string `json:"scopes,omitempty"`
	// NoProxy lists hostnames or domain suffixes (e.g. "hdslb.com", ".bilibili.com") that always connect directly.
	NoProxy []string `json:"no_proxy,omitempty"`
}

const (
	DefaultWebDAVCron           = "0 4 * * *"
	DefaultWebDAVRetentionCount = 30
	MaxWebDAVRetentionCount     = 365
)

// WebDAVConfig is the decrypted Jianguoyun / RFC 4918 WebDAV backup configuration.
// Stored AES-256-GCM encrypted in app_settings["webdav_config_enc"].
type WebDAVConfig struct {
	Enabled        bool   `json:"enabled"`
	URL            string `json:"url"`
	Username       string `json:"username"`
	Password       string `json:"password,omitempty"`
	RemotePath     string `json:"remote_path"`
	Cron           string `json:"cron"`
	RetentionCount int    `json:"retention_count"`
}

// WebDAVSettingsView is the secret-masked representation returned by GET /api/v1/settings.
type WebDAVSettingsView struct {
	Enabled        bool       `json:"enabled"`
	URL            string     `json:"url"`
	Username       string     `json:"username"`
	PasswordSet    bool       `json:"password_set"`
	RemotePath     string     `json:"remote_path"`
	Cron           string     `json:"cron"`
	RetentionCount int        `json:"retention_count"`
	NextRunAt      *time.Time `json:"next_run_at,omitempty"`
}

// UIPrefs stores user interface display preferences under app_settings["ui_prefs"].
type UIPrefs struct {
	Language   string `json:"language"`    // "system" | "zh-CN" | "en"
	TagDisplay string `json:"tag_display"` // "en" | "zh"
	Theme      string `json:"theme"`       // "system" | "light" | "dark"
}

// DefaultUIPrefs returns the baseline UI preferences.
func DefaultUIPrefs() UIPrefs {
	return UIPrefs{
		Language:   "system",
		TagDisplay: "en",
		Theme:      "system",
	}
}

// AppSettings is the aggregate masked settings view returned to Web Session admins.
type AppSettings struct {
	Proxy    ProxyConfig
	WebDAV   WebDAVSettingsView
	AI       AISettingsView
	Telegram TelegramSettingsView
	UI       UIPrefs
}

// WebDAVFile represents a remote file discovered via WebDAV PROPFIND.
type WebDAVFile struct {
	Name    string
	Size    int64
	ModTime time.Time
}
