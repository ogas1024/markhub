package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

const (
	defaultMaxResponseBytes int64 = 4 << 20 // 4 MiB per Telegram API response
	telegramUserAgent             = "MarkHub/0.1 (+https://github.com/ogas1024/markhub)"
)

// Options configures the pure-Go Telegram Bot API adapter.
type Options struct {
	HTTP             *proxyhttp.Client
	MaxResponseBytes int64
}

// Adapter calls the Telegram Bot API through MarkHub's unified outbound proxy client
// (ScopeTelegram) with SSRF protection, bounded responses, and strict bot-token redaction.
type Adapter struct {
	httpClient   *proxyhttp.Client
	maxRespBytes int64
}

// New constructs a Telegram Bot API adapter.
func New(opts Options) *Adapter {
	maxBytes := opts.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxResponseBytes
	}
	return &Adapter{
		httpClient:   opts.HTTP,
		maxRespBytes: maxBytes,
	}
}

type apiEnvelope[T any] struct {
	OK          bool   `json:"ok"`
	Result      T      `json:"result"`
	ErrorCode   int    `json:"error_code,omitempty"`
	Description string `json:"description,omitempty"`
}

// GetMe verifies the bot token and retrieves bot identity via Telegram getMe.
func (a *Adapter) GetMe(ctx context.Context, cfg domain.TelegramConfig) (domain.TelegramBotIdentity, error) {
	var res domain.TelegramBotIdentity
	if err := a.call(ctx, cfg, "getMe", nil, &res); err != nil {
		return domain.TelegramBotIdentity{}, err
	}
	return res, nil
}

// GetUpdates executes a single long-polling getUpdates call for message and callback_query updates.
func (a *Adapter) GetUpdates(ctx context.Context, cfg domain.TelegramConfig, offset int64, timeoutSec int) ([]domain.TelegramUpdate, error) {
	if timeoutSec <= 0 {
		timeoutSec = domain.DefaultTelegramPollTimeout
	}
	payload := map[string]any{
		"timeout":         timeoutSec,
		"limit":           50,
		"allowed_updates": []string{"message", "callback_query"},
	}
	if offset > 0 {
		payload["offset"] = offset
	}
	var updates []domain.TelegramUpdate
	if err := a.call(ctx, cfg, "getUpdates", payload, &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

// SendMessage sends a message with optional inline keyboard buttons.
func (a *Adapter) SendMessage(ctx context.Context, cfg domain.TelegramConfig, req domain.TelegramSendMessageRequest) (domain.TelegramMessage, error) {
	var msg domain.TelegramMessage
	if err := a.call(ctx, cfg, "sendMessage", req, &msg); err != nil {
		return domain.TelegramMessage{}, err
	}
	return msg, nil
}

// AnswerCallbackQuery acknowledges an inline button press with a short toast text.
func (a *Adapter) AnswerCallbackQuery(ctx context.Context, cfg domain.TelegramConfig, callbackQueryID, text string, showAlert bool) error {
	payload := map[string]any{
		"callback_query_id": callbackQueryID,
	}
	if strings.TrimSpace(text) != "" {
		payload["text"] = text
	}
	if showAlert {
		payload["show_alert"] = true
	}
	var ok bool
	return a.call(ctx, cfg, "answerCallbackQuery", payload, &ok)
}

// EditMessageText updates a bot message text and inline keyboard markup after archiving.
func (a *Adapter) EditMessageText(ctx context.Context, cfg domain.TelegramConfig, req domain.TelegramEditMessageRequest) error {
	var msg json.RawMessage
	return a.call(ctx, cfg, "editMessageText", req, &msg)
}

func (a *Adapter) call(ctx context.Context, cfg domain.TelegramConfig, method string, payload any, out any) error {
	if a.httpClient == nil {
		return errors.New("telegram outbound http client is not configured")
	}
	token := strings.TrimSpace(cfg.BotToken)
	if token == "" {
		return errors.New("telegram bot token is required")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/")
	if baseURL == "" {
		baseURL = domain.DefaultTelegramAPIBaseURL
	}

	endpoint := baseURL + "/bot" + token + "/" + method

	var bodyReader *bytes.Reader
	if payload == nil {
		bodyReader = bytes.NewReader([]byte("{}"))
	} else {
		raw, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal telegram %s request: %w", method, err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bodyReader)
	if err != nil {
		return fmt.Errorf("build telegram %s request: %s", method, redactToken(err.Error(), token))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", telegramUserAgent)

	resp, err := a.httpClient.Do(ctx, domain.ScopeTelegram, req)
	if err != nil {
		return fmt.Errorf("telegram %s request failed: %s", method, redactToken(err.Error(), token))
	}
	defer func() { _ = resp.Body.Close() }()

	rawResp, err := proxyhttp.ReadBodyLimited(resp.Body, a.maxRespBytes)
	if err != nil {
		return fmt.Errorf("read telegram %s response: %s", method, redactToken(err.Error(), token))
	}

	var env apiEnvelope[json.RawMessage]
	if err := json.Unmarshal(rawResp, &env); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("telegram %s returned HTTP %d", method, resp.StatusCode)
		}
		return fmt.Errorf("decode telegram %s response: %w", method, err)
	}
	if !env.OK {
		desc := strings.TrimSpace(redactToken(env.Description, token))
		if desc == "" {
			desc = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		if env.ErrorCode == http.StatusUnauthorized || env.ErrorCode == http.StatusNotFound {
			return fmt.Errorf("%w: telegram %s error (%d): %s", domain.ErrPermanent, method, env.ErrorCode, desc)
		}
		return fmt.Errorf("telegram %s error (%d): %s", method, env.ErrorCode, desc)
	}

	if out != nil && len(bytes.TrimSpace(env.Result)) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("decode telegram %s result: %w", method, err)
		}
	}
	return nil
}

func redactToken(msg, token string) string {
	if token == "" || msg == "" {
		return msg
	}
	return strings.ReplaceAll(msg, token, "[REDACTED]")
}
