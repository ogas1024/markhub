package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/domain"
)

func newTestClient() *Client {
	return New(Options{
		HTTP: proxyhttp.New(proxyhttp.Options{
			AllowPrivateTargets: true,
		}),
	})
}

func TestCompleteJSON_PrimaryAndMarkdownFenceExtraction(t *testing.T) {
	var seenAuth, seenPath, seenFormatType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		seenPath = r.URL.Path
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if rf, ok := body["response_format"].(map[string]any); ok {
			seenFormatType, _ = rf["type"].(string)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": "```json\n{\"ok\": true, \"label\": \"demo\"}\n```",
					},
				},
			},
		})
	}))
	defer srv.Close()

	client := newTestClient()
	resp, err := client.CompleteJSON(
		context.Background(),
		domain.AIProviderConfig{BaseURL: srv.URL + "/v1", Model: "gpt-4o-mini", APIKey: "sk-primary"},
		domain.AIProviderConfig{},
		domain.LLMRequest{
			Messages: []domain.LLMMessage{{Role: "user", Content: "hi"}},
			JSONSchema: &domain.LLMJSONSchema{
				Name:   "demo",
				Strict: true,
				Schema: map[string]any{"type": "object"},
			},
		},
	)
	if err != nil {
		t.Fatalf("CompleteJSON failed: %v", err)
	}
	if seenAuth != "Bearer sk-primary" {
		t.Fatalf("unexpected Authorization header: %q", seenAuth)
	}
	if seenPath != "/v1/chat/completions" {
		t.Fatalf("unexpected path: %q", seenPath)
	}
	if seenFormatType != "json_schema" {
		t.Fatalf("expected json_schema format, got %q", seenFormatType)
	}
	if resp.ProviderUsed != "primary" || resp.ModelUsed != "gpt-4o-mini" {
		t.Fatalf("unexpected metadata: %+v", resp)
	}
	if !json.Valid([]byte(resp.Content)) || !strings.Contains(resp.Content, `"ok": true`) {
		t.Fatalf("unexpected extracted content: %q", resp.Content)
	}
}

func TestCompleteJSON_DowngradesJSONSchemaToJSONObject(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rf, _ := body["response_format"].(map[string]any)
		rfType, _ := rf["type"].(string)

		if n == 1 {
			if rfType != "json_schema" {
				t.Errorf("first attempt expected json_schema, got %q", rfType)
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format type json_schema is not supported by this model"}}`))
			return
		}
		if rfType != "json_object" {
			t.Errorf("second attempt expected json_object, got %q", rfType)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer srv.Close()

	client := newTestClient()
	resp, err := client.CompleteJSON(
		context.Background(),
		domain.AIProviderConfig{BaseURL: srv.URL + "/v1/chat/completions", Model: "deepseek-chat", APIKey: "sk-ds"},
		domain.AIProviderConfig{},
		domain.LLMRequest{
			Messages:   []domain.LLMMessage{{Role: "user", Content: "ping"}},
			JSONSchema: &domain.LLMJSONSchema{Name: "ping", Strict: true, Schema: map[string]any{"type": "object"}},
		},
	)
	if err != nil {
		t.Fatalf("expected downgrade retry to succeed: %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}
	if resp.Content != `{"ok":true}` {
		t.Fatalf("unexpected content: %q", resp.Content)
	}
}

func TestCompleteJSON_FailoverPrimaryToFallback(t *testing.T) {
	var primaryHits, fallbackHits atomic.Int32

	primarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		primaryHits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	}))
	defer primarySrv.Close()

	fallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		if r.Header.Get("Authorization") != "Bearer sk-fallback" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"summary_zh\":\"备用模型生成\"}"}}]}`))
	}))
	defer fallbackSrv.Close()

	client := newTestClient()
	resp, err := client.CompleteJSON(
		context.Background(),
		domain.AIProviderConfig{BaseURL: primarySrv.URL + "/v1", Model: "primary-model", APIKey: "sk-primary"},
		domain.AIProviderConfig{BaseURL: fallbackSrv.URL + "/v1", Model: "fallback-model", APIKey: "sk-fallback"},
		domain.LLMRequest{Messages: []domain.LLMMessage{{Role: "user", Content: "test"}}},
	)
	if err != nil {
		t.Fatalf("expected fallback to succeed: %v", err)
	}
	if primaryHits.Load() != 1 || fallbackHits.Load() != 1 {
		t.Fatalf("expected primary=1 fallback=1, got primary=%d fallback=%d", primaryHits.Load(), fallbackHits.Load())
	}
	if resp.ProviderUsed != "fallback" || resp.ModelUsed != "fallback-model" {
		t.Fatalf("expected fallback metadata, got %+v", resp)
	}
}

func TestCompleteJSON_BothFailPermanentVsTransient(t *testing.T) {
	authFailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer authFailSrv.Close()

	transientSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"overloaded"}}`))
	}))
	defer transientSrv.Close()

	client := newTestClient()

	// Both 401 -> ErrPermanent
	_, err := client.CompleteJSON(
		context.Background(),
		domain.AIProviderConfig{BaseURL: authFailSrv.URL, Model: "m1", APIKey: "k1"},
		domain.AIProviderConfig{BaseURL: authFailSrv.URL, Model: "m2", APIKey: "k2"},
		domain.LLMRequest{Messages: []domain.LLMMessage{{Role: "user", Content: "x"}}},
	)
	if !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected ErrPermanent when both fail auth, got: %v", err)
	}

	// Primary 401 + Fallback 503 -> retryable (NOT ErrPermanent)
	_, err = client.CompleteJSON(
		context.Background(),
		domain.AIProviderConfig{BaseURL: authFailSrv.URL, Model: "m1", APIKey: "k1"},
		domain.AIProviderConfig{BaseURL: transientSrv.URL, Model: "m2", APIKey: "k2"},
		domain.LLMRequest{Messages: []domain.LLMMessage{{Role: "user", Content: "x"}}},
	)
	if err == nil || errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected transient retryable error when fallback returns 503, got: %v", err)
	}
}

func TestCompleteJSON_BlocksLocalModelsByDefaultSSRF(t *testing.T) {
	// Default production proxyhttp client blocks localhost/loopback (e.g. Ollama on 127.0.0.1:11434) per D9 + SSRF.
	prodClient := New(Options{})
	_, err := prodClient.CompleteJSON(
		context.Background(),
		domain.AIProviderConfig{BaseURL: "http://127.0.0.1:11434/v1", Model: "llama3", APIKey: "local"},
		domain.AIProviderConfig{},
		domain.LLMRequest{Messages: []domain.LLMMessage{{Role: "user", Content: "hi"}}},
	)
	if !errors.Is(err, proxyhttp.ErrSSRFBlocked) || !errors.Is(err, domain.ErrPermanent) {
		t.Fatalf("expected permanent SSRF block for localhost model endpoint, got: %v", err)
	}
}
