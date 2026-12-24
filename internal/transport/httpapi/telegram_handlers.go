package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

// ---------- Telegram Bot DTOs ----------

type TelegramSettingsDTO struct {
	Enabled            bool    `json:"enabled"`
	BotTokenSet        bool    `json:"bot_token_set" doc:"Indicates whether a Telegram Bot token is stored (plaintext token is never returned)."`
	AllowedChatIDs     []int64 `json:"allowed_chat_ids" doc:"Allowlisted Telegram chat/user IDs authorized to interact with this private bot."`
	PollTimeoutSeconds int     `json:"poll_timeout_seconds" doc:"Long-polling timeout per getUpdates request (5-50 seconds)."`
	AIRecommendEnabled bool    `json:"ai_recommend_enabled" doc:"Attach AI-recommended non-private folder inline archive button on saved links."`
	APIBaseURL         string  `json:"api_base_url,omitempty" doc:"Optional custom Telegram Bot API base URL (defaults to https://api.telegram.org)."`
	Configured         bool    `json:"configured"`
}

type UpdateTelegramSettingsDTO struct {
	Enabled            *bool    `json:"enabled,omitempty"`
	BotToken           *string  `json:"bot_token,omitempty" maxLength:"256" doc:"Optional Telegram Bot token from @BotFather. Omit or leave empty to keep stored token."`
	ClearBotToken      bool     `json:"clear_bot_token,omitempty" doc:"Set true to clear the stored Telegram Bot token."`
	AllowedChatIDs     *[]int64 `json:"allowed_chat_ids,omitempty" maxItems:"32"`
	PollTimeoutSeconds *int     `json:"poll_timeout_seconds,omitempty" minimum:"0" maximum:"50"`
	AIRecommendEnabled *bool    `json:"ai_recommend_enabled,omitempty"`
	APIBaseURL         *string  `json:"api_base_url,omitempty" maxLength:"2048"`
}

type TelegramStatusDTO struct {
	Enabled           bool       `json:"enabled"`
	Configured        bool       `json:"configured"`
	Running           bool       `json:"running"`
	BotID             int64      `json:"bot_id,omitempty"`
	BotUsername       string     `json:"bot_username,omitempty"`
	AllowedChatCount  int        `json:"allowed_chat_count"`
	LastPollAt        *time.Time `json:"last_poll_at,omitempty"`
	LastMessageAt     *time.Time `json:"last_message_at,omitempty"`
	LastError         string     `json:"last_error,omitempty"`
	MessagesProcessed int64      `json:"messages_processed"`
	ItemsSaved        int64      `json:"items_saved"`
	ItemsArchived     int64      `json:"items_archived"`
}

type TelegramStatusOutput struct {
	Body TelegramStatusDTO
}

type TelegramTestConnectionInput struct {
	Body struct {
		BotToken   *string `json:"bot_token,omitempty" maxLength:"256" doc:"Optional unsaved bot token override to test before saving."`
		APIBaseURL *string `json:"api_base_url,omitempty" maxLength:"2048"`
	}
}

type TelegramTestConnectionOutput struct {
	Body struct {
		OK          bool   `json:"ok"`
		BotID       int64  `json:"bot_id,omitempty"`
		BotUsername string `json:"bot_username,omitempty"`
		FirstName   string `json:"first_name,omitempty"`
		LatencyMS   int64  `json:"latency_ms"`
		Error       string `json:"error,omitempty"`
	}
}

// ---------- Route Registration ----------

func (s *Server) registerTelegramRoutes() {
	sessionOnly := []map[string][]string{{"sessionCookie": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "getTelegramStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/telegram/status",
		Summary:     "Read secret-free live runtime status of the in-process Telegram Bot long-polling runner (Web session only)",
		Tags:        []string{"Telegram"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*TelegramStatusOutput, error) {
		if s.telegram == nil {
			return &TelegramStatusOutput{Body: TelegramStatusDTO{}}, nil
		}
		st, err := s.telegram.GetStatus(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &TelegramStatusOutput{Body: toTelegramStatusDTO(st)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "testTelegramConnection",
		Method:      http.MethodPost,
		Path:        "/api/v1/telegram/test",
		Summary:     "Probe Telegram Bot getMe connectivity through configured ScopeTelegram outbound proxy (Web session only)",
		Tags:        []string{"Telegram"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *TelegramTestConnectionInput) (*TelegramTestConnectionOutput, error) {
		if s.telegram == nil {
			return nil, huma.Error503ServiceUnavailable("telegram service unavailable")
		}
		var override *core.UpdateTelegramSettingsInput
		if in.Body.BotToken != nil || in.Body.APIBaseURL != nil {
			override = &core.UpdateTelegramSettingsInput{
				BotToken:   in.Body.BotToken,
				APIBaseURL: in.Body.APIBaseURL,
			}
		}
		res, err := s.telegram.TestConnection(ctx, principalFromCtx(ctx), override)
		if err != nil {
			return nil, mapError(err)
		}
		out := &TelegramTestConnectionOutput{}
		out.Body.OK = res.OK
		out.Body.BotID = res.BotID
		out.Body.BotUsername = res.BotUsername
		out.Body.FirstName = res.FirstName
		out.Body.LatencyMS = res.LatencyMS
		out.Body.Error = res.Error
		return out, nil
	})
}

func fromUpdateTelegramSettingsDTO(in *UpdateTelegramSettingsDTO) *core.UpdateTelegramSettingsInput {
	if in == nil {
		return nil
	}
	return &core.UpdateTelegramSettingsInput{
		Enabled:            in.Enabled,
		BotToken:           in.BotToken,
		ClearBotToken:      in.ClearBotToken,
		AllowedChatIDs:     in.AllowedChatIDs,
		PollTimeoutSeconds: in.PollTimeoutSeconds,
		AIRecommendEnabled: in.AIRecommendEnabled,
		APIBaseURL:         in.APIBaseURL,
	}
}

func toTelegramSettingsDTO(v domain.TelegramSettingsView) TelegramSettingsDTO {
	ids := v.AllowedChatIDs
	if ids == nil {
		ids = []int64{}
	}
	return TelegramSettingsDTO{
		Enabled:            v.Enabled,
		BotTokenSet:        v.BotTokenSet,
		AllowedChatIDs:     ids,
		PollTimeoutSeconds: v.PollTimeoutSeconds,
		AIRecommendEnabled: v.AIRecommendEnabled,
		APIBaseURL:         v.APIBaseURL,
		Configured:         v.Configured,
	}
}

func toTelegramStatusDTO(st domain.TelegramStatus) TelegramStatusDTO {
	return TelegramStatusDTO{
		Enabled:           st.Enabled,
		Configured:        st.Configured,
		Running:           st.Running,
		BotID:             st.BotID,
		BotUsername:       st.BotUsername,
		AllowedChatCount:  st.AllowedChatCount,
		LastPollAt:        st.LastPollAt,
		LastMessageAt:     st.LastMessageAt,
		LastError:         st.LastError,
		MessagesProcessed: st.MessagesProcessed,
		ItemsSaved:        st.ItemsSaved,
		ItemsArchived:     st.ItemsArchived,
	}
}
