package mcp

import (
	"log/slog"
	"net/http"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ogas1024/markhub/internal/core"
)

const maxMCPRequestBodyBytes int64 = 16 << 20 // 16 MiB for large structure.yaml plan submissions

// HTTPOptions configures the mounted Streamable HTTP /mcp endpoint.
type HTTPOptions struct {
	PublicURL  string
	TrustProxy bool
	Version    string
	Logger     *slog.Logger
}

// NewHTTPHandler constructs a Bearer-Token-authenticated Streamable HTTP MCP handler suitable for mounting at /mcp.
func NewHTTPHandler(auth *core.Auth, lib *core.Library, structure *core.Structure, opts HTTPOptions) http.Handler {
	backend := NewCoreBackend(lib, structure, opts.PublicURL)
	srv := NewServer(backend, ServerOptions{
		Version: opts.Version,
		Logger:  opts.Logger,
	})

	streamable := sdkmcp.NewStreamableHTTPHandler(func(_ *http.Request) *sdkmcp.Server {
		return srv
	}, &sdkmcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		Logger:                     opts.Logger,
		DisableLocalhostProtection: true, // Protected by mandatory Bearer API Token auth; Caddy proxies over 127.0.0.1 with public Host header.
		MaxRequestBodyBytes:        maxMCPRequestBodyBytes,
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth == nil || lib == nil || structure == nil {
			writeUnauthorized(w)
			return
		}
		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		token, ok := strings.CutPrefix(authz, "Bearer ")
		token = strings.TrimSpace(token)
		if !ok || token == "" {
			writeUnauthorized(w)
			return
		}

		principal, err := auth.AuthenticateToken(r.Context(), token)
		if err != nil {
			writeUnauthorized(w)
			return
		}

		ctx := WithPrincipal(r.Context(), principal)
		if opts.PublicURL == "" {
			if baseURL := deriveRequestBaseURL(r, opts.TrustProxy); baseURL != "" {
				ctx = withRequestBaseURL(ctx, baseURL)
			}
		}
		streamable.ServeHTTP(w, r.WithContext(ctx))
	})
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="markhub"`)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"title":"Unauthorized","status":401}`))
}

func deriveRequestBaseURL(r *http.Request, trustProxy bool) string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if trustProxy {
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			if first, _, _ := strings.Cut(proto, ","); strings.EqualFold(strings.TrimSpace(first), "https") {
				scheme = "https"
			}
		}
	}
	return scheme + "://" + host
}
