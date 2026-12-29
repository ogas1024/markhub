package httpapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

const sessionCookieName = "markhub_session"

type principalCtxKey struct{}
type reqMetaCtxKey struct{}

type requestMeta struct {
	IP        string
	UserAgent string
}

// Config controls thin HTTP transport behavior and optional core services.
type Config struct {
	Version      string
	SecureCookie bool
	TrustProxy   bool
	Importer     *core.Importer
	Structure    *core.Structure
	Backup       *core.Backup
	AI           *core.AI
	Telegram     *core.Telegram
	StartPage    *core.StartPage
	MCPHandler   http.Handler
}

// Server wraps the Chi router and Huma OpenAPI 3.1 API surface.
type Server struct {
	router    chi.Router
	api       huma.API
	auth      *core.Auth
	lib       *core.Library
	imp       *core.Importer
	structure *core.Structure
	backup    *core.Backup
	ai        *core.AI
	telegram  *core.Telegram
	startPage *core.StartPage
	cfg       Config
}

// NewServer builds the thin HTTP transport adapter over core modules.
// auth and lib may be nil only when constructing the API purely to emit OpenAPI JSON.
func NewServer(auth *core.Auth, lib *core.Library, cfg Config) *Server {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(securityHeadersMiddleware)
	r.Use(requestMetaMiddleware(cfg.TrustProxy))

	humaCfg := huma.DefaultConfig("MarkHub API", "0.1.0")
	// Do NOT expose /openapi.json, /docs, or /schemas publicly on the internet (A01).
	humaCfg.OpenAPIPath = ""
	humaCfg.DocsPath = ""
	humaCfg.SchemasPath = ""
	humaCfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "API Token",
		},
		"sessionCookie": {
			Type: "apiKey",
			In:   "cookie",
			Name: sessionCookieName,
		},
	}

	api := humachi.New(r, humaCfg)
	s := &Server{
		router:    r,
		api:       api,
		auth:      auth,
		lib:       lib,
		imp:       cfg.Importer,
		structure: cfg.Structure,
		backup:    cfg.Backup,
		ai:        cfg.AI,
		telegram:  cfg.Telegram,
		startPage: cfg.StartPage,
		cfg:       cfg,
	}

	s.registerHealth()
	s.registerAuthRoutes()
	s.registerFolderRoutes()
	s.registerTagRoutes()
	s.registerItemRoutes()
	s.registerSmartListRoutes()
	s.registerThumbnailRoutes()
	s.registerImportRoutes()
	s.registerStructureRoutes()
	s.registerBackupRoutes()
	s.registerAIRoutes()
	s.registerTelegramRoutes()
	s.registerStartPageRoutes()
	if cfg.MCPHandler != nil {
		r.Handle("/mcp", cfg.MCPHandler)
	}

	// Serve embedded SPA for all non-API routes (returns minimal login view when unauthenticated).
	spa := newSPAHandler()
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") || req.URL.Path == "/api" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"title":"Unauthorized","status":401}`))
			return
		}
		spa.ServeHTTP(w, req)
	})

	return s
}

func (s *Server) Handler() http.Handler {
	return s.router
}

// OpenAPIJSON renders the canonical OpenAPI 3.1 specification as indented JSON.
func (s *Server) OpenAPIJSON() ([]byte, error) {
	return s.api.OpenAPI().MarshalJSON()
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func requestMetaMiddleware(trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r, trustProxy)
			ctx := context.WithValue(r.Context(), reqMetaCtxKey{}, requestMeta{
				IP:        ip,
				UserAgent: r.UserAgent(),
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			if first, _, _ := strings.Cut(xff, ","); strings.TrimSpace(first) != "" {
				return strings.TrimSpace(first)
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func (s *Server) requireAuthMiddleware(ctx huma.Context, next func(huma.Context)) {
	principal, err := s.authenticateRequest(ctx)
	if err != nil {
		_ = huma.WriteErr(s.api, ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	next(huma.WithValue(ctx, principalCtxKey{}, principal))
}

func (s *Server) requireWriteMiddleware(ctx huma.Context, next func(huma.Context)) {
	principal, err := s.authenticateRequest(ctx)
	if err != nil {
		_ = huma.WriteErr(s.api, ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !principal.CanWrite() {
		_ = huma.WriteErr(s.api, ctx, http.StatusForbidden, "write permission required")
		return
	}
	next(huma.WithValue(ctx, principalCtxKey{}, principal))
}

func (s *Server) requireWebSessionMiddleware(ctx huma.Context, next func(huma.Context)) {
	principal, err := s.authenticateRequest(ctx)
	if err != nil {
		_ = huma.WriteErr(s.api, ctx, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !principal.IsWebSession() {
		_ = huma.WriteErr(s.api, ctx, http.StatusForbidden, "web session required")
		return
	}
	next(huma.WithValue(ctx, principalCtxKey{}, principal))
}

func (s *Server) authenticateRequest(ctx huma.Context) (domain.Principal, error) {
	if s.auth == nil {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	if authz := strings.TrimSpace(ctx.Header("Authorization")); authz != "" {
		if token, ok := strings.CutPrefix(authz, "Bearer "); ok {
			return s.auth.AuthenticateToken(ctx.Context(), token)
		}
		return domain.Principal{}, domain.ErrUnauthorized
	}
	cookieVal := extractCookie(ctx.Header("Cookie"), sessionCookieName)
	if cookieVal == "" {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	return s.auth.AuthenticateSession(ctx.Context(), cookieVal)
}

func extractCookie(cookieHeader, name string) string {
	for part := range strings.SplitSeq(cookieHeader, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && k == name {
			return v
		}
	}
	return ""
}

func principalFromCtx(ctx context.Context) domain.Principal {
	p, _ := ctx.Value(principalCtxKey{}).(domain.Principal)
	return p
}

func metaFromCtx(ctx context.Context) requestMeta {
	m, _ := ctx.Value(reqMetaCtxKey{}).(requestMeta)
	return m
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrTOTPRequired):
		return huma.Error401Unauthorized("totp_required")
	case errors.Is(err, domain.ErrInvalidTOTP):
		return huma.Error401Unauthorized("invalid_totp")
	case errors.Is(err, domain.ErrUnauthorized):
		return huma.Error401Unauthorized("unauthorized")
	case errors.Is(err, domain.ErrForbidden):
		return huma.Error403Forbidden("forbidden")
	case errors.Is(err, domain.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrAlreadyExists):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, domain.ErrInvalidInput):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, domain.ErrRateLimited):
		return huma.Error429TooManyRequests("too many login attempts, please retry later")
	default:
		return huma.Error500InternalServerError("internal server error")
	}
}

func (s *Server) buildSessionCookie(rawToken string, expiresAt time.Time) http.Cookie {
	return http.Cookie{ //nolint:gosec // SecureCookie is enabled in HTTPS production; false only on local HTTP dev.
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode,
	}
}

func (s *Server) buildClearSessionCookie() http.Cookie {
	return http.Cookie{ //nolint:gosec // SecureCookie is enabled in HTTPS production; false only on local HTTP dev.
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   s.cfg.SecureCookie,
		SameSite: http.SameSiteLaxMode,
	}
}
