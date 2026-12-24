package telegram_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/telegram"
	"github.com/ogas1024/markhub/internal/domain"
)

func TestAdapterGetMeUpdatesSendAndRedaction(t *testing.T) {
	t.Parallel()

	const secretToken = "123456:ABC-SECRET-TOKEN-DO-NOT-LEAK"

	var lastPath string
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		lastBody = nil
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		w.Header().Set("Content-Type", "application/json")

		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":999,"username":"markhub_bot","first_name":"MarkHub"}}`))
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":101,"message":{"message_id":7,"chat":{"id":42,"type":"private"},"text":"https://github.com/ogas1024/markhub"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":8,"chat":{"id":42},"text":"saved"}}`))
		case strings.HasSuffix(r.URL.Path, "/answerCallbackQuery"):
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case strings.HasSuffix(r.URL.Path, "/editMessageText"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":8,"chat":{"id":42},"text":"archived"}}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized for ` + secretToken + `"}`))
		}
	}))
	defer srv.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	adapter := telegram.New(telegram.Options{HTTP: httpClient})
	cfg := domain.TelegramConfig{
		BotToken:   secretToken,
		APIBaseURL: srv.URL,
	}

	ctx := context.Background()
	me, err := adapter.GetMe(ctx, cfg)
	if err != nil {
		t.Fatalf("GetMe: %v", err)
	}
	if me.ID != 999 || me.Username != "markhub_bot" {
		t.Fatalf("unexpected bot identity: %+v", me)
	}
	if lastPath != "/bot"+secretToken+"/getMe" {
		t.Fatalf("unexpected path %q", lastPath)
	}

	updates, err := adapter.GetUpdates(ctx, cfg, 100, 20)
	if err != nil {
		t.Fatalf("GetUpdates: %v", err)
	}
	if len(updates) != 1 || updates[0].UpdateID != 101 {
		t.Fatalf("unexpected updates: %+v", updates)
	}
	if gotOffset, _ := lastBody["offset"].(float64); gotOffset != 100 {
		t.Fatalf("expected offset 100, got %v", lastBody["offset"])
	}

	sent, err := adapter.SendMessage(ctx, cfg, domain.TelegramSendMessageRequest{
		ChatID: 42,
		Text:   "hello",
		ReplyMarkup: &domain.TelegramInlineKeyboard{
			InlineKeyboard: [][]domain.TelegramInlineButton{
				{{Text: "Folder", CallbackData: "f:itm_1:fld_1"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if sent.MessageID != 8 {
		t.Fatalf("expected message_id 8, got %d", sent.MessageID)
	}

	if err := adapter.AnswerCallbackQuery(ctx, cfg, "cb_1", "Archived", false); err != nil {
		t.Fatalf("AnswerCallbackQuery: %v", err)
	}
	if err := adapter.EditMessageText(ctx, cfg, domain.TelegramEditMessageRequest{
		ChatID:    42,
		MessageID: 8,
		Text:      "archived",
	}); err != nil {
		t.Fatalf("EditMessageText: %v", err)
	}

	// Verify SSRF block and token redaction when AllowPrivateTargets is false (production default).
	strictClient := proxyhttp.New(proxyhttp.Options{})
	strictAdapter := telegram.New(telegram.Options{HTTP: strictClient})
	_, err = strictAdapter.GetMe(ctx, cfg)
	if err == nil {
		t.Fatal("expected SSRF block against loopback telegram API base URL")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("bot token leaked into error message: %v", err)
	}
}
