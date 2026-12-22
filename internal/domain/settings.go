package domain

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
)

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
