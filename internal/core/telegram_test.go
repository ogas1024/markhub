package core_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

func openTGTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "markhub.db"))
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

type fakeTelegramBotClient struct {
	mu           sync.Mutex
	me           domain.TelegramBotIdentity
	meErr        error
	updatesQueue [][]domain.TelegramUpdate
	sent         []domain.TelegramSendMessageRequest
	edited       []domain.TelegramEditMessageRequest
	answers      []string
	pollCalls    int
	pollBlockCh  chan struct{}
}

func (f *fakeTelegramBotClient) GetMe(_ context.Context, _ domain.TelegramConfig) (domain.TelegramBotIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.meErr != nil {
		return domain.TelegramBotIdentity{}, f.meErr
	}
	if f.me.Username == "" {
		return domain.TelegramBotIdentity{ID: 777, Username: "markhub_test_bot", FirstName: "MarkHub"}, nil
	}
	return f.me, nil
}

func (f *fakeTelegramBotClient) GetUpdates(ctx context.Context, _ domain.TelegramConfig, _ int64, _ int) ([]domain.TelegramUpdate, error) {
	f.mu.Lock()
	f.pollCalls++
	if len(f.updatesQueue) > 0 {
		batch := f.updatesQueue[0]
		f.updatesQueue = f.updatesQueue[1:]
		f.mu.Unlock()
		return batch, nil
	}
	blockCh := f.pollBlockCh
	f.mu.Unlock()

	if blockCh != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-blockCh:
			return nil, nil
		}
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *fakeTelegramBotClient) SendMessage(_ context.Context, _ domain.TelegramConfig, req domain.TelegramSendMessageRequest) (domain.TelegramMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, req)
	return domain.TelegramMessage{
		MessageID: int64(100 + len(f.sent)),
		Chat:      domain.TelegramChat{ID: req.ChatID},
		Text:      req.Text,
	}, nil
}

func (f *fakeTelegramBotClient) AnswerCallbackQuery(_ context.Context, _ domain.TelegramConfig, _, text string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, text)
	return nil
}

func (f *fakeTelegramBotClient) EditMessageText(_ context.Context, _ domain.TelegramConfig, req domain.TelegramEditMessageRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edited = append(f.edited, req)
	return nil
}

type fakeTGRecommender struct {
	res domain.AIRecommendResult
	err error
}

func (f *fakeTGRecommender) Recommend(_ context.Context, _ domain.Principal, _ domain.AIRecommendRequest) (domain.AIRecommendResult, error) {
	return f.res, f.err
}

func TestExtractTelegramURLsAndNoteUTF16AndForward(t *testing.T) {
	t.Parallel()

	// Emoji 🚀 occupies 2 UTF-16 code units; Chinese chars occupy 1 each.
	text := "🚀 好用的软路由指南 见官网，推荐！https://github.com/ogas1024/markhub。"
	msg := &domain.TelegramMessage{
		ForwardFromChat: &domain.TelegramChat{Title: "Linux 技术频道"},
	}
	// UTF-16 offset of "见官网": 🚀(2) + ' '(1) + 好用的软路由指南(8) + ' '(1) = 12, len=3
	entities := []domain.TelegramEntity{
		{Type: "text_link", Offset: 12, Length: 3, URL: "https://openwrt.org/docs"},
	}

	urls, note := core.ExtractTelegramURLsAndNote(text, entities, msg)
	if len(urls) != 2 {
		t.Fatalf("expected 2 URLs, got %v", urls)
	}
	if urls[0] != "https://openwrt.org/docs" || urls[1] != "https://github.com/ogas1024/markhub" {
		t.Fatalf("unexpected URLs: %v", urls)
	}
	if !strings.Contains(note, "好用的软路由指南") || !strings.Contains(note, "转发自：Linux 技术频道") {
		t.Fatalf("expected commentary + forward source in note, got %q", note)
	}
	if strings.Contains(note, "https://github.com/ogas1024/markhub") {
		t.Fatalf("raw URL should be stripped from note: %q", note)
	}
}

func TestTelegramURLOnlyRejectsPlainTextAndArchivesViaInlineButtons(t *testing.T) {
	t.Parallel()

	st := openTGTestStore(t)
	box, err := crypto.NewSecretBox(make([]byte, 32))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	ctx := context.Background()
	admin := domain.Principal{Method: domain.AuthMethodSession, Actor: "ogas"}

	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})
	techFolder, err := lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "技术"})
	if err != nil {
		t.Fatalf("create tech folder: %v", err)
	}
	_, err = lib.CreateFolder(ctx, admin, core.CreateFolderInput{Name: "私人", IsPrivate: true})
	if err != nil {
		t.Fatalf("create private folder: %v", err)
	}
	formalTag, err := lib.CreateTag(ctx, admin, core.CreateTagInput{
		NameEN: "tech/soft-router",
		NameZH: "软路由",
		Status: domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("create formal tag: %v", err)
	}

	tgClient := &fakeTelegramBotClient{}
	aiRec := &fakeTGRecommender{
		res: domain.AIRecommendResult{
			Available: true,
			Folder:    &domain.AIFolderSuggestion{ID: techFolder.ID, Name: techFolder.Name, Path: "技术", Reason: "开源项目"},
			Tags:      []domain.AITagSuggestion{{ID: formalTag.ID, NameEN: formalTag.NameEN, NameZH: formalTag.NameZH}},
		},
	}

	tgSvc := core.NewTelegram(st, core.TelegramOptions{
		Cipher:  box,
		Client:  tgClient,
		Library: lib,
		AI:      aiRec,
	})

	cfg := domain.TelegramConfig{
		Enabled:            true,
		BotToken:           "123:test-token",
		AllowedChatIDs:     []int64{42001},
		PollTimeoutSeconds: 20,
		AIRecommendEnabled: true,
	}

	// 1. Unauthorized chat is ignored completely (zero items, zero replies).
	tgSvc.ProcessUpdate(ctx, cfg, domain.TelegramUpdate{
		UpdateID: 1,
		Message: &domain.TelegramMessage{
			MessageID: 1,
			Chat:      domain.TelegramChat{ID: 99999},
			Text:      "https://example.com/secret",
		},
	})
	if len(tgClient.sent) != 0 {
		t.Fatalf("expected unauthorized chat to receive 0 replies, got %d", len(tgClient.sent))
	}

	// 2. Plain text without URL is NEVER saved; bot replies with URL-only Stash notice (§7.2).
	tgSvc.ProcessUpdate(ctx, cfg, domain.TelegramUpdate{
		UpdateID: 2,
		Message: &domain.TelegramMessage{
			MessageID: 2,
			Chat:      domain.TelegramChat{ID: 42001},
			Text:      "今天记得买牛奶，这是一段纯文本碎片",
		},
	})
	listed, err := lib.ListItems(ctx, admin, domain.ItemFilter{Limit: 20})
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	if listed.Total != 0 {
		t.Fatalf("expected 0 items saved for plain text, got %d", listed.Total)
	}
	if len(tgClient.sent) != 1 || !strings.Contains(tgClient.sent[0].Text, "Stash") {
		t.Fatalf("expected Stash URL-only notice, got %+v", tgClient.sent)
	}

	// 3. Message with URL + note saves into Inbox with capture_channel=tg_bot and attaches AI inline buttons.
	tgSvc.ProcessUpdate(ctx, cfg, domain.TelegramUpdate{
		UpdateID: 3,
		Message: &domain.TelegramMessage{
			MessageID: 3,
			Chat:      domain.TelegramChat{ID: 42001},
			Text:      "很棒的软路由工具 https://github.com/ogas1024/markhub",
		},
	})
	listed, err = lib.ListItems(ctx, admin, domain.ItemFilter{Inbox: true, Limit: 20})
	if err != nil || listed.Total != 1 {
		t.Fatalf("expected 1 inbox item, got total=%d err=%v", listed.Total, err)
	}
	savedItem := listed.Items[0]
	if savedItem.CaptureChannel != domain.ChannelTGBot {
		t.Fatalf("expected capture_channel=tg_bot, got %s", savedItem.CaptureChannel)
	}
	if !strings.Contains(savedItem.Note, "很棒的软路由工具") {
		t.Fatalf("expected attached text in Note, got %q", savedItem.Note)
	}
	if len(tgClient.sent) != 2 {
		t.Fatalf("expected 2 sent messages, got %d", len(tgClient.sent))
	}
	reply := tgClient.sent[1]
	if reply.ReplyMarkup == nil || len(reply.ReplyMarkup.InlineKeyboard) < 2 {
		t.Fatalf("expected AI inline keyboard buttons, got %+v", reply.ReplyMarkup)
	}
	// Ensure no private folder button is ever leaked and every callback_data <= 64 bytes.
	var aiComboCB string
	for _, row := range reply.ReplyMarkup.InlineKeyboard {
		for _, btn := range row {
			if len(btn.CallbackData) > 64 {
				t.Fatalf("callback_data exceeds 64 bytes: %q (%d)", btn.CallbackData, len(btn.CallbackData))
			}
			if strings.Contains(btn.Text, "私人") {
				t.Fatalf("private folder leaked into Telegram buttons: %q", btn.Text)
			}
			if strings.HasPrefix(btn.CallbackData, "a:") {
				aiComboCB = btn.CallbackData
			}
		}
	}
	if aiComboCB == "" {
		t.Fatalf("expected combined AI archive+tag button, got %+v", reply.ReplyMarkup.InlineKeyboard)
	}

	// 4. Clicking the AI inline archive+tag button moves item to Tech folder, adds Formal Tag, preserves Note.
	tgSvc.ProcessUpdate(ctx, cfg, domain.TelegramUpdate{
		UpdateID: 4,
		CallbackQuery: &domain.TelegramCallbackQuery{
			ID:   "cb_archive_1",
			From: domain.TelegramUser{ID: 42001},
			Message: &domain.TelegramMessage{
				MessageID: 102,
				Chat:      domain.TelegramChat{ID: 42001},
				Text:      reply.Text,
			},
			Data: aiComboCB,
		},
	})

	archivedItem, err := lib.GetItem(ctx, admin, savedItem.ID)
	if err != nil {
		t.Fatalf("get archived item: %v", err)
	}
	if archivedItem.FolderID == nil || *archivedItem.FolderID != techFolder.ID {
		t.Fatalf("expected item archived into %s, got %v", techFolder.ID, archivedItem.FolderID)
	}
	if len(archivedItem.Tags) != 1 || archivedItem.Tags[0].ID != formalTag.ID {
		t.Fatalf("expected AI formal tag applied, got %+v", archivedItem.Tags)
	}
	if !strings.Contains(archivedItem.Note, "很棒的软路由工具") {
		t.Fatalf("personal Note was altered during archive: %q", archivedItem.Note)
	}
	if len(tgClient.edited) != 1 || !strings.Contains(tgClient.edited[0].Text, "已归档到「技术」") {
		t.Fatalf("expected edited confirmation message, got %+v", tgClient.edited)
	}

	// 5. Stateless fallback folder button works cleanly even when AI is offline (A10).
	aiRec.res = domain.AIRecommendResult{Available: false, Degraded: true, Reason: "unreachable"}
	tgSvc.ProcessUpdate(ctx, cfg, domain.TelegramUpdate{
		UpdateID: 5,
		Message: &domain.TelegramMessage{
			MessageID: 5,
			Chat:      domain.TelegramChat{ID: 42001},
			Text:      "https://example.com/offline-ai-ok",
		},
	})
	if len(tgClient.sent) != 3 || tgClient.sent[2].ReplyMarkup == nil {
		t.Fatalf("expected fallback folder buttons even when AI is offline, got %+v", tgClient.sent)
	}
	var statelessCB string
	for _, row := range tgClient.sent[2].ReplyMarkup.InlineKeyboard {
		for _, btn := range row {
			if strings.HasPrefix(btn.CallbackData, "f:") {
				statelessCB = btn.CallbackData
				break
			}
		}
	}
	if statelessCB == "" {
		t.Fatalf("expected stateless f:<item>:<folder> quick button when AI offline")
	}
	tgSvc.ProcessUpdate(ctx, cfg, domain.TelegramUpdate{
		UpdateID: 6,
		CallbackQuery: &domain.TelegramCallbackQuery{
			ID:      "cb_stateless",
			From:    domain.TelegramUser{ID: 42001},
			Message: &domain.TelegramMessage{MessageID: 103, Chat: domain.TelegramChat{ID: 42001}, Text: tgClient.sent[2].Text},
			Data:    statelessCB,
		},
	})
	inTech, err := lib.ListItems(ctx, admin, domain.ItemFilter{FolderID: techFolder.ID, Limit: 20})
	if err != nil || inTech.Total != 2 {
		t.Fatalf("expected 2 items archived in tech folder, got total=%d err=%v", inTech.Total, err)
	}
}

func TestTelegramSupervisorPollingLifecycleAndSettingsEncryption(t *testing.T) {
	t.Parallel()

	st := openTGTestStore(t)
	box, err := crypto.NewSecretBox(make([]byte, 32))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	ctx := context.Background()
	admin := domain.Principal{Method: domain.AuthMethodSession, Actor: "ogas"}
	rwToken := domain.Principal{Method: domain.AuthMethodToken, Actor: "cli", TokenScope: domain.ScopeReadWrite}

	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault()})
	tgClient := &fakeTelegramBotClient{
		updatesQueue: [][]domain.TelegramUpdate{
			{
				{
					UpdateID: 50,
					Message: &domain.TelegramMessage{
						MessageID: 10,
						Chat:      domain.TelegramChat{ID: 10001},
						Text:      "https://linux.do/t/topic/88888",
					},
				},
			},
		},
	}

	tgSvc := core.NewTelegram(st, core.TelegramOptions{
		Cipher:      box,
		Client:      tgClient,
		Library:     lib,
		BaseBackoff: 10 * time.Millisecond,
		MaxBackoff:  50 * time.Millisecond,
	})
	backup := core.NewBackup(st, core.BackupOptions{
		Cipher:           box,
		TelegramReloader: tgSvc,
	})

	// Non-Web-Session token must be rejected from Telegram status/test.
	if _, err := tgSvc.GetStatus(ctx, rwToken); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for token on GetStatus, got %v", err)
	}
	if _, err := tgSvc.TestConnection(ctx, rwToken, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for token on TestConnection, got %v", err)
	}

	// Enabling without allowed_chat_ids must fail closed.
	enabledTrue := true
	tok := "999:bot-secret-xyz"
	if _, err := backup.UpdateSettings(ctx, admin, core.UpdateSettingsInput{
		Telegram: &core.UpdateTelegramSettingsInput{
			Enabled:  &enabledTrue,
			BotToken: &tok,
		},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput without allowed_chat_ids, got %v", err)
	}

	// Start supervisor disabled, then enable via UpdateSettings and verify hot-reload processes the queued update.
	if err := tgSvc.Start(ctx); err != nil {
		t.Fatalf("start supervisor: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = tgSvc.Stop(shutCtx)
	}()

	chats := []int64{10001}
	updatedSettings, err := backup.UpdateSettings(ctx, admin, core.UpdateSettingsInput{
		Telegram: &core.UpdateTelegramSettingsInput{
			Enabled:        &enabledTrue,
			BotToken:       &tok,
			AllowedChatIDs: &chats,
		},
	})
	if err != nil {
		t.Fatalf("enable telegram settings: %v", err)
	}
	if !updatedSettings.Telegram.Enabled || !updatedSettings.Telegram.BotTokenSet || !updatedSettings.Telegram.Configured {
		t.Fatalf("unexpected masked telegram settings: %+v", updatedSettings.Telegram)
	}

	// Verify DB stores encrypted ciphertext (plaintext token never appears in app_settings or FullExport).
	rawSetting, _, found, err := st.GetAppSettingRaw(ctx, "telegram_config_enc")
	if err != nil || !found {
		t.Fatalf("expected telegram_config_enc stored: found=%v err=%v", found, err)
	}
	if strings.Contains(rawSetting, tok) {
		t.Fatalf("plaintext bot token found in app_settings: %s", rawSetting)
	}
	exported, err := backup.ExportFull(ctx, admin, "json")
	if err != nil {
		t.Fatalf("export full: %v", err)
	}
	if strings.Contains(string(exported.Data), tok) || strings.Contains(string(exported.Data), "telegram_config_enc") {
		t.Fatal("telegram secret leaked into full JSON export")
	}

	// Wait for supervisor hot-reload to poll and ingest the queued Linux.DO URL.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		status, err := tgSvc.GetStatus(ctx, admin)
		if err == nil && status.ItemsSaved >= 1 && status.BotUsername == "markhub_test_bot" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	status, err := tgSvc.GetStatus(ctx, admin)
	if err != nil {
		t.Fatalf("get telegram status: %v", err)
	}
	if !status.Running || status.ItemsSaved != 1 || status.BotUsername != "markhub_test_bot" {
		t.Fatalf("unexpected telegram live status: %+v", status)
	}

	// Test live connectivity probe.
	probe, err := tgSvc.TestConnection(ctx, admin, nil)
	if err != nil || !probe.OK || probe.BotUsername != "markhub_test_bot" {
		t.Fatalf("unexpected test connection result: %+v err=%v", probe, err)
	}

	// Graceful stop succeeds cleanly.
	shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := tgSvc.Stop(shutCtx); err != nil {
		t.Fatalf("stop supervisor: %v", err)
	}
}
