package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

type HealthOutput struct {
	Body struct {
		Status string `json:"status" example:"ok"`
	}
}

func (s *Server) registerHealth() {
	huma.Register(s.api, huma.Operation{
		OperationID: "getHealth",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Minimal liveness probe",
		Tags:        []string{"System"},
	}, func(_ context.Context, _ *struct{}) (*HealthOutput, error) {
		out := &HealthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})
}

type LoginInput struct {
	Body struct {
		Username string `json:"username" minLength:"1" maxLength:"64"`
		Password string `json:"password" minLength:"1" maxLength:"256"`
		TOTPCode string `json:"totp_code,omitempty" maxLength:"16"`
	}
}

type MeBody struct {
	Actor       string `json:"actor"`
	AuthMethod  string `json:"auth_method" enum:"session,token"`
	Scope       string `json:"scope" enum:"admin,read_only,read_write"`
	TOTPEnabled bool   `json:"totp_enabled"`
	Version     string `json:"version" doc:"Running server build (release tag or dev)."`
}

type LoginOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      MeBody
}

type LogoutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		OK bool `json:"ok"`
	}
}

type MeOutput struct {
	Body MeBody
}

type ChangeUsernameInput struct {
	Body struct {
		CurrentPassword string `json:"current_password" minLength:"1" maxLength:"256"`
		NewUsername     string `json:"new_username" minLength:"1" maxLength:"64"`
	}
}

type ChangePasswordInput struct {
	Body struct {
		CurrentPassword string `json:"current_password" minLength:"1" maxLength:"256"`
		NewPassword     string `json:"new_password" minLength:"8" maxLength:"256"`
	}
}

type OKOutput struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

type TOTPSetupOutput struct {
	Body struct {
		Secret     string `json:"secret"`
		OTPAuthURL string `json:"otpauth_url"`
	}
}

type TOTPVerifyInput struct {
	Body struct {
		Code string `json:"code" minLength:"6" maxLength:"16"`
	}
}

type TOTPDisableInput struct {
	Body struct {
		CurrentPassword string `json:"current_password" minLength:"1" maxLength:"256"`
		Code            string `json:"code" minLength:"6" maxLength:"16"`
	}
}

type APITokenDTO struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Scope       string     `json:"scope" enum:"read_only,read_write"`
	TokenPrefix string     `json:"token_prefix"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

type ListTokensOutput struct {
	Body struct {
		Tokens []APITokenDTO `json:"tokens"`
	}
}

type CreateTokenInput struct {
	Body struct {
		Name  string `json:"name" minLength:"1" maxLength:"64"`
		Scope string `json:"scope" enum:"read_only,read_write"`
	}
}

type CreateTokenOutput struct {
	Body struct {
		Token    APITokenDTO `json:"token"`
		RawToken string      `json:"raw_token" doc:"Returned once on creation; store securely."`
	}
}

type RevokeTokenInput struct {
	ID string `path:"id" minLength:"1"`
}

func (s *Server) registerAuthRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}
	sessionOnly := []map[string][]string{{"sessionCookie": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "authLogin",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Authenticate single admin account",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *LoginInput) (*LoginOutput, error) {
		meta := metaFromCtx(ctx)
		res, err := s.auth.Login(ctx, core.LoginInput{
			Username:  in.Body.Username,
			Password:  in.Body.Password,
			TOTPCode:  in.Body.TOTPCode,
			IP:        meta.IP,
			UserAgent: meta.UserAgent,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &LoginOutput{
			SetCookie: s.buildSessionCookie(res.RawSessionToken, res.Session.ExpiresAt),
			Body: MeBody{
				Actor:       res.User.Username,
				AuthMethod:  string(domain.AuthMethodSession),
				Scope:       "admin",
				TOTPEnabled: res.User.TOTPEnabled,
				Version:     s.cfg.Version,
			},
		}
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "authLogout",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/logout",
		Summary:     "Sign out current Web session",
		Tags:        []string{"Auth"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		if err := s.auth.Logout(ctx, principalFromCtx(ctx)); err != nil {
			return nil, mapError(err)
		}
		out := &LogoutOutput{SetCookie: s.buildClearSessionCookie()}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "authMe",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "Get current authenticated identity",
		Tags:        []string{"Auth"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		id, err := s.auth.GetMe(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &MeOutput{
			Body: MeBody{
				Actor:       id.Actor,
				AuthMethod:  string(id.AuthMethod),
				Scope:       id.Scope,
				TOTPEnabled: id.TOTPEnabled,
				Version:     s.cfg.Version,
			},
		}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "authChangeUsername",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/username",
		Summary:     "Change admin username (Web session only)",
		Tags:        []string{"Auth"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *ChangeUsernameInput) (*MeOutput, error) {
		id, err := s.auth.ChangeUsername(ctx, principalFromCtx(ctx), in.Body.CurrentPassword, in.Body.NewUsername)
		if err != nil {
			return nil, mapError(err)
		}
		return &MeOutput{
			Body: MeBody{
				Actor:       id.Actor,
				AuthMethod:  string(id.AuthMethod),
				Scope:       id.Scope,
				TOTPEnabled: id.TOTPEnabled,
				Version:     s.cfg.Version,
			},
		}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "authChangePassword",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/password",
		Summary:     "Change admin password (Web session only)",
		Tags:        []string{"Auth"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *ChangePasswordInput) (*LogoutOutput, error) {
		if err := s.auth.ChangePassword(ctx, principalFromCtx(ctx), in.Body.CurrentPassword, in.Body.NewPassword); err != nil {
			return nil, mapError(err)
		}
		out := &LogoutOutput{SetCookie: s.buildClearSessionCookie()}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "authTOTPSetup",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/totp/setup",
		Summary:     "Generate TOTP 2FA secret (Web session only)",
		Tags:        []string{"Auth"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*TOTPSetupOutput, error) {
		setup, err := s.auth.BeginTOTPSetup(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		out := &TOTPSetupOutput{}
		out.Body.Secret = setup.Secret
		out.Body.OTPAuthURL = setup.OTPAuthURL
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "authTOTPVerify",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/totp/verify",
		Summary:     "Verify code and enable TOTP 2FA (Web session only)",
		Tags:        []string{"Auth"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *TOTPVerifyInput) (*OKOutput, error) {
		if err := s.auth.VerifyAndEnableTOTP(ctx, principalFromCtx(ctx), in.Body.Code); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "authTOTPDisable",
		Method:      http.MethodDelete,
		Path:        "/api/v1/auth/totp",
		Summary:     "Disable TOTP 2FA (Web session only)",
		Tags:        []string{"Auth"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *TOTPDisableInput) (*OKOutput, error) {
		if err := s.auth.DisableTOTP(ctx, principalFromCtx(ctx), in.Body.CurrentPassword, in.Body.Code); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "listTokens",
		Method:      http.MethodGet,
		Path:        "/api/v1/tokens",
		Summary:     "List API tokens (Web session only)",
		Tags:        []string{"Tokens"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*ListTokensOutput, error) {
		tokens, err := s.auth.ListAPITokens(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListTokensOutput{}
		out.Body.Tokens = make([]APITokenDTO, 0, len(tokens))
		for _, tok := range tokens {
			out.Body.Tokens = append(out.Body.Tokens, toTokenDTO(tok))
		}
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID:   "createToken",
		Method:        http.MethodPost,
		Path:          "/api/v1/tokens",
		Summary:       "Mint a scoped Bearer API token (Web session only)",
		Tags:          []string{"Tokens"},
		Security:      sessionOnly,
		Middlewares:   huma.Middlewares{s.requireWebSessionMiddleware},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateTokenInput) (*CreateTokenOutput, error) {
		created, err := s.auth.CreateAPIToken(ctx, principalFromCtx(ctx), in.Body.Name, domain.TokenScope(in.Body.Scope))
		if err != nil {
			return nil, mapError(err)
		}
		out := &CreateTokenOutput{}
		out.Body.Token = toTokenDTO(created.Token)
		out.Body.RawToken = created.RawToken
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "revokeToken",
		Method:      http.MethodDelete,
		Path:        "/api/v1/tokens/{id}",
		Summary:     "Revoke an API token immediately (Web session only)",
		Tags:        []string{"Tokens"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *RevokeTokenInput) (*OKOutput, error) {
		if err := s.auth.RevokeAPIToken(ctx, principalFromCtx(ctx), in.ID); err != nil {
			return nil, mapError(err)
		}
		out := &OKOutput{}
		out.Body.OK = true
		return out, nil
	})
}

func toTokenDTO(tok domain.APIToken) APITokenDTO {
	return APITokenDTO{
		ID:          tok.ID,
		Name:        tok.Name,
		Scope:       string(tok.Scope),
		TokenPrefix: tok.TokenPrefix,
		LastUsedAt:  tok.LastUsedAt,
		CreatedAt:   tok.CreatedAt,
		RevokedAt:   tok.RevokedAt,
	}
}
