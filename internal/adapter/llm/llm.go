package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

const (
	defaultTimeout      = 35 * time.Second
	defaultMaxRespBytes = 2 << 20 // 2 MiB per completion response
	defaultUserAgent    = "MarkHub-AI/0.2 (+https://github.com/ogas1024/markhub)"
)

// Options configures the OpenAI-compatible external LLM adapter.
type Options struct {
	HTTP             *proxyhttp.Client
	Timeout          time.Duration
	MaxResponseBytes int64
	UserAgent        string
}

// Client calls external OpenAI-compatible Chat Completions APIs over MarkHub's
// SSRF-protected proxyhttp.Client (ScopeAI) with automatic Primary -> Fallback failover.
// No local LLM or embedding runtime is ever invoked (D9).
type Client struct {
	httpClient   *proxyhttp.Client
	timeout      time.Duration
	maxRespBytes int64
	userAgent    string
}

// New constructs an external OpenAI-compatible LLM adapter.
func New(opts Options) *Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	hc := opts.HTTP
	if hc == nil {
		hc = proxyhttp.New(proxyhttp.Options{Timeout: timeout})
	}
	maxResp := opts.MaxResponseBytes
	if maxResp <= 0 {
		maxResp = defaultMaxRespBytes
	}
	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = defaultUserAgent
	}
	return &Client{
		httpClient:   hc,
		timeout:      timeout,
		maxRespBytes: maxResp,
		userAgent:    ua,
	}
}

// CompleteJSON attempts primary first and automatically falls back to fallback on any upstream
// failure (rate limit, timeout, network error, 5xx, auth failure, or malformed JSON output).
func (c *Client) CompleteJSON(
	ctx context.Context,
	primary domain.AIProviderConfig,
	fallback domain.AIProviderConfig,
	req domain.LLMRequest,
) (domain.LLMResponse, error) {
	if !primary.Configured() {
		return domain.LLMResponse{}, fmt.Errorf("%w: primary AI provider is not configured", domain.ErrPermanent)
	}

	resp, primaryErr := c.CompleteSingle(ctx, "primary", primary, req)
	if primaryErr == nil {
		return resp, nil
	}

	if !fallback.Configured() || ctx.Err() != nil {
		return domain.LLMResponse{}, primaryErr
	}

	fbResp, fbErr := c.CompleteSingle(ctx, "fallback", fallback, req)
	if fbErr == nil {
		return fbResp, nil
	}

	// Only mark permanent when BOTH providers failed with permanent errors.
	if errors.Is(primaryErr, domain.ErrPermanent) && errors.Is(fbErr, domain.ErrPermanent) {
		return domain.LLMResponse{}, fmt.Errorf("%w: primary failed (%s); fallback failed (%s)", domain.ErrPermanent, primaryErr.Error(), fbErr.Error())
	}
	return domain.LLMResponse{}, fmt.Errorf("primary failed (%s); fallback failed (%w)", primaryErr.Error(), fbErr)
}

// CompleteSingle executes a structured JSON chat completion against a single configured provider.
func (c *Client) CompleteSingle(
	ctx context.Context,
	slot string,
	provider domain.AIProviderConfig,
	req domain.LLMRequest,
) (domain.LLMResponse, error) {
	if !provider.Configured() {
		return domain.LLMResponse{}, fmt.Errorf("%w: %s AI provider is not configured", domain.ErrPermanent, slot)
	}
	endpoint, err := resolveChatCompletionsURL(provider.BaseURL)
	if err != nil {
		return domain.LLMResponse{}, fmt.Errorf("%w: %s endpoint: %w", domain.ErrPermanent, slot, err)
	}

	mode := "json_object"
	if req.JSONSchema != nil {
		mode = "json_schema"
	}

	rawContent, statusCode, bodySnippet, callErr := c.sendRequest(ctx, endpoint, provider, req, mode)
	if callErr != nil && mode == "json_schema" && shouldDowngradeToJSONObject(statusCode, bodySnippet) {
		rawContent, _, _, callErr = c.sendRequest(ctx, endpoint, provider, req, "json_object")
	}
	if callErr != nil {
		return domain.LLMResponse{}, callErr
	}

	cleaned, err := extractJSONObject(rawContent)
	if err != nil {
		return domain.LLMResponse{}, fmt.Errorf("%s provider returned non-JSON content: %w", slot, err)
	}

	return domain.LLMResponse{
		Content:      cleaned,
		ProviderUsed: slot,
		ModelUsed:    strings.TrimSpace(provider.Model),
	}, nil
}

type chatCompletionPayload struct {
	Model          string              `json:"model"`
	Messages       []domain.LLMMessage `json:"messages"`
	MaxTokens      int                 `json:"max_tokens,omitempty"`
	Temperature    *float64            `json:"temperature,omitempty"`
	ResponseFormat *responseFormat     `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type       string                `json:"type"`
	JSONSchema *domain.LLMJSONSchema `json:"json_schema,omitempty"`
}

type chatCompletionAPIResponse struct {
	Choices []struct {
		Message struct {
			Content any `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error,omitempty"`
}

func (c *Client) sendRequest(
	ctx context.Context,
	endpoint string,
	provider domain.AIProviderConfig,
	req domain.LLMRequest,
	formatMode string,
) (content string, statusCode int, errBody string, err error) {
	payload := chatCompletionPayload{
		Model:       strings.TrimSpace(provider.Model),
		Messages:    req.Messages,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}
	switch formatMode {
	case "json_schema":
		payload.ResponseFormat = &responseFormat{
			Type:       "json_schema",
			JSONSchema: req.JSONSchema,
		}
	case "json_object":
		payload.ResponseFormat = &responseFormat{
			Type: "json_object",
		}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", 0, "", fmt.Errorf("%w: marshal chat completion request: %w", domain.ErrPermanent, err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", 0, "", fmt.Errorf("%w: build chat completion request: %w", domain.ErrPermanent, err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(provider.APIKey))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", c.userAgent)

	resp, err := c.httpClient.Do(ctx, domain.ScopeAI, httpReq)
	if err != nil {
		if errors.Is(err, proxyhttp.ErrSSRFBlocked) || errors.Is(err, proxyhttp.ErrInvalidProxy) {
			return "", 0, "", fmt.Errorf("%w: %w", domain.ErrPermanent, err)
		}
		return "", 0, "", fmt.Errorf("request %s: %w", endpoint, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, readErr := proxyhttp.ReadBodyLimited(resp.Body, c.maxRespBytes)
	if readErr != nil {
		return "", resp.StatusCode, "", fmt.Errorf("read llm response: %w", readErr)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractAPIErrorMessage(respBytes)
		snippet := strings.TrimSpace(string(respBytes))
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		if msg == "" {
			msg = snippet
		}
		switch {
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return "", resp.StatusCode, snippet, fmt.Errorf("%w: upstream auth failed (%d): %s", domain.ErrPermanent, resp.StatusCode, msg)
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout:
			return "", resp.StatusCode, snippet, fmt.Errorf("upstream transient error (%d): %s", resp.StatusCode, msg)
		default:
			return "", resp.StatusCode, snippet, fmt.Errorf("%w: upstream rejected request (%d): %s", domain.ErrPermanent, resp.StatusCode, msg)
		}
	}

	var parsed chatCompletionAPIResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", resp.StatusCode, "", fmt.Errorf("decode llm JSON response: %w", err)
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return "", resp.StatusCode, parsed.Error.Message, fmt.Errorf("upstream API error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", resp.StatusCode, "", errors.New("upstream returned zero choices")
	}

	text := extractMessageText(parsed.Choices[0].Message.Content)
	if strings.TrimSpace(text) == "" {
		return "", resp.StatusCode, "", errors.New("upstream returned empty message content")
	}
	return text, resp.StatusCode, "", nil
}

func resolveChatCompletionsURL(rawBase string) (string, error) {
	trimmed := strings.TrimSpace(rawBase)
	if trimmed == "" {
		return "", errors.New("base_url is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid base_url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", errors.New("base_url must be a valid http or https URL")
	}
	if u.User != nil {
		return "", errors.New("base_url must not embed credentials")
	}
	u.RawQuery = ""
	u.Fragment = ""

	cleanPath := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(strings.ToLower(cleanPath), "/chat/completions") {
		u.Path = cleanPath
		return u.String(), nil
	}
	u.Path = cleanPath + "/chat/completions"
	return u.String(), nil
}

func shouldDowngradeToJSONObject(statusCode int, bodySnippet string) bool {
	if statusCode != http.StatusBadRequest && statusCode != http.StatusUnprocessableEntity {
		return false
	}
	lower := strings.ToLower(bodySnippet)
	return strings.Contains(lower, "json_schema") ||
		strings.Contains(lower, "response_format") ||
		strings.Contains(lower, "structured")
}

func extractAPIErrorMessage(body []byte) string {
	var parsed chatCompletionAPIResponse
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error != nil {
		return strings.TrimSpace(parsed.Error.Message)
	}
	return ""
}

func extractMessageText(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, part := range v {
			if m, ok := part.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					b.WriteString(text)
				}
			}
		}
		return b.String()
	default:
		return ""
	}
}

// extractJSONObject strips optional markdown fences or leading/trailing prose and verifies valid JSON object syntax.
func extractJSONObject(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}

	if json.Valid([]byte(s)) && strings.HasPrefix(s, "{") {
		return s, nil
	}

	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		candidate := strings.TrimSpace(s[start : end+1])
		if json.Valid([]byte(candidate)) {
			return candidate, nil
		}
	}
	return "", errors.New("no valid JSON object found")
}
