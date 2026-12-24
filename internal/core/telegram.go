package core

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
)

const (
	telegramConfigEncKey       = "telegram_config_enc"
	telegramTestTimeout        = 15 * time.Second
	telegramMaxURLsPerMessage  = 5
	telegramMaxQuickFolders    = 3
	telegramActionTTL          = 24 * time.Hour
	telegramMaxPendingActions  = 512
	telegramDefaultBaseBackoff = 2 * time.Second
	telegramDefaultMaxBackoff  = 30 * time.Second
	telegramMaxCallbackBytes   = 64
)

var telegramURLRegexp = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)

// TelegramStore is the persistence seam required by the Telegram Bot core module.
type TelegramStore interface {
	GetAppSettingRaw(ctx context.Context, key string) (valueJSON string, updatedAt time.Time, found bool, err error)
	UpsertAppSettingRaw(ctx context.Context, key, valueJSON string, updatedAt time.Time) error
	ListFolders(ctx context.Context) ([]domain.Folder, error)
}

// TelegramBotClient is the outbound Telegram Bot API port (implemented by internal/adapter/telegram).
type TelegramBotClient interface {
	GetMe(ctx context.Context, cfg domain.TelegramConfig) (domain.TelegramBotIdentity, error)
	GetUpdates(ctx context.Context, cfg domain.TelegramConfig, offset int64, timeoutSec int) ([]domain.TelegramUpdate, error)
	SendMessage(ctx context.Context, cfg domain.TelegramConfig, req domain.TelegramSendMessageRequest) (domain.TelegramMessage, error)
	AnswerCallbackQuery(ctx context.Context, cfg domain.TelegramConfig, callbackQueryID, text string, showAlert bool) error
	EditMessageText(ctx context.Context, cfg domain.TelegramConfig, req domain.TelegramEditMessageRequest) error
}

// TelegramLibrary is the narrow Library seam used by the Telegram Bot to save and archive items.
type TelegramLibrary interface {
	CreateItem(ctx context.Context, principal domain.Principal, in CreateItemInput) (CreateItemResult, error)
	UpdateItem(ctx context.Context, principal domain.Principal, itemID string, in UpdateItemInput) (domain.Item, error)
	GetFolderTree(ctx context.Context, principal domain.Principal) (domain.FolderTreeResponse, error)
}

// TelegramRecommender is the optional built-in AI seam for recommending a Folder and Formal Tags.
type TelegramRecommender interface {
	Recommend(ctx context.Context, principal domain.Principal, req domain.AIRecommendRequest) (domain.AIRecommendResult, error)
}

// TelegramReloader notifies the in-process Telegram long-polling supervisor when settings change.
type TelegramReloader interface {
	Reload()
}

// TelegramOptions configures the Telegram Bot deep core module.
type TelegramOptions struct {
	Now         func() time.Time
	Cipher      SecretCipher
	Client      TelegramBotClient
	Library     TelegramLibrary
	AI          TelegramRecommender
	Logger      *slog.Logger
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
}

// UpdateTelegramSettingsInput updates the encrypted Telegram Bot configuration.
// Omit BotToken (or leave empty) to preserve the existing stored token; set ClearBotToken=true to wipe it.
type UpdateTelegramSettingsInput struct {
	Enabled            *bool
	BotToken           *string
	ClearBotToken      bool
	AllowedChatIDs     *[]int64
	PollTimeoutSeconds *int
	AIRecommendEnabled *bool
	APIBaseURL         *string
}

type pendingTelegramAction struct {
	ItemID     string
	FolderID   string
	FolderPath string
	TagIDs     []string
	TagLabels  []string
	ExpiresAt  time.Time
}

// Telegram owns MarkHub's in-process long-polling Telegram Bot:
//   - AES-256-GCM encrypted bot configuration with fail-closed chat allowlist
//   - URL-only message ingestion to Inbox (attached commentary stored as Note; plain text rejected politely)
//   - AI-recommended Folder + Formal Tag inline archive buttons with graceful degradation (A10)
//   - Live config reload, backoff on transient errors, and graceful shutdown
type Telegram struct {
	store       TelegramStore
	cipher      SecretCipher
	client      TelegramBotClient
	lib         TelegramLibrary
	ai          TelegramRecommender
	logger      *slog.Logger
	now         func() time.Time
	baseBackoff time.Duration
	maxBackoff  time.Duration

	reloadCh chan struct{}

	runMu      sync.Mutex
	started    bool
	cancelMain context.CancelFunc
	cancelPoll context.CancelFunc
	wg         sync.WaitGroup

	statusMu          sync.RWMutex
	running           bool
	botID             int64
	botUsername       string
	lastPollAt        *time.Time
	lastMessageAt     *time.Time
	lastError         string
	messagesProcessed int64
	itemsSaved        int64
	itemsArchived     int64

	actionsMu sync.Mutex
	actions   map[string]pendingTelegramAction
}

// NewTelegram constructs a Telegram Bot core service.
func NewTelegram(store TelegramStore, opts TelegramOptions) *Telegram {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	baseBackoff := opts.BaseBackoff
	if baseBackoff <= 0 {
		baseBackoff = telegramDefaultBaseBackoff
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = telegramDefaultMaxBackoff
	}
	if maxBackoff < baseBackoff {
		maxBackoff = baseBackoff
	}
	return &Telegram{
		store:       store,
		cipher:      opts.Cipher,
		client:      opts.Client,
		lib:         opts.Library,
		ai:          opts.AI,
		logger:      logger,
		now:         nowFn,
		baseBackoff: baseBackoff,
		maxBackoff:  maxBackoff,
		reloadCh:    make(chan struct{}, 1),
		actions:     make(map[string]pendingTelegramAction),
	}
}

// ---------- Settings Helpers (shared with Backup.GetSettings / UpdateSettings) ----------

func loadTelegramConfig(ctx context.Context, st settingsRawStore, cipher SecretCipher) (domain.TelegramConfig, error) {
	def := domain.DefaultTelegramConfig()
	raw, _, found, err := st.GetAppSettingRaw(ctx, telegramConfigEncKey)
	if err != nil {
		return domain.TelegramConfig{}, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	if cipher == nil {
		return domain.TelegramConfig{}, errors.New("secret cipher not configured for telegram_config_enc")
	}
	var env encryptedSettingEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return domain.TelegramConfig{}, fmt.Errorf("decode telegram_config_enc envelope: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.CiphertextB64)
	if err != nil {
		return domain.TelegramConfig{}, fmt.Errorf("decode telegram_config_enc base64: %w", err)
	}
	plain, err := cipher.Decrypt(ciphertext)
	if err != nil {
		return domain.TelegramConfig{}, fmt.Errorf("decrypt telegram_config_enc: %w", err)
	}
	var cfg domain.TelegramConfig
	if err := json.Unmarshal(plain, &cfg); err != nil {
		return domain.TelegramConfig{}, fmt.Errorf("unmarshal decrypted telegram config: %w", err)
	}
	if cfg.PollTimeoutSeconds <= 0 {
		cfg.PollTimeoutSeconds = domain.DefaultTelegramPollTimeout
	}
	return cfg, nil
}

func saveTelegramConfig(ctx context.Context, st settingsRawStore, cipher SecretCipher, cfg domain.TelegramConfig, now time.Time) error {
	if cipher == nil {
		return errors.New("secret cipher not configured for telegram_config_enc")
	}
	if cfg.PollTimeoutSeconds <= 0 {
		cfg.PollTimeoutSeconds = domain.DefaultTelegramPollTimeout
	}
	plain, err := json.Marshal(cfg) //nolint:gosec // Plaintext Telegram config is immediately AES-256-GCM encrypted before persistence.
	if err != nil {
		return fmt.Errorf("marshal telegram config: %w", err)
	}
	ciphertext, err := cipher.Encrypt(plain)
	if err != nil {
		return fmt.Errorf("encrypt telegram config: %w", err)
	}
	envBytes, err := json.Marshal(encryptedSettingEnvelope{
		Version:       1,
		CiphertextB64: base64.StdEncoding.EncodeToString(ciphertext),
	})
	if err != nil {
		return fmt.Errorf("marshal telegram_config_enc envelope: %w", err)
	}
	return st.UpsertAppSettingRaw(ctx, telegramConfigEncKey, string(envBytes), now)
}

func validateAndMergeTelegramConfig(existing domain.TelegramConfig, in UpdateTelegramSettingsInput) (domain.TelegramConfig, error) {
	out := existing
	if out.PollTimeoutSeconds <= 0 {
		out.PollTimeoutSeconds = domain.DefaultTelegramPollTimeout
	}

	if in.Enabled != nil {
		out.Enabled = *in.Enabled
	}
	if in.ClearBotToken {
		out.BotToken = ""
	} else if in.BotToken != nil && strings.TrimSpace(*in.BotToken) != "" {
		tok := strings.TrimSpace(*in.BotToken)
		if utf8.RuneCountInString(tok) > 256 {
			return domain.TelegramConfig{}, fmt.Errorf("%w: telegram.bot_token is too long", domain.ErrInvalidInput)
		}
		out.BotToken = tok
	}
	if in.AllowedChatIDs != nil {
		cleaned, err := normalizeTelegramChatIDs(*in.AllowedChatIDs)
		if err != nil {
			return domain.TelegramConfig{}, err
		}
		out.AllowedChatIDs = cleaned
	}
	if in.PollTimeoutSeconds != nil {
		pt := *in.PollTimeoutSeconds
		if pt == 0 {
			pt = domain.DefaultTelegramPollTimeout
		}
		if pt < domain.MinTelegramPollTimeout || pt > domain.MaxTelegramPollTimeout {
			return domain.TelegramConfig{}, fmt.Errorf("%w: telegram.poll_timeout_seconds must be between %d and %d",
				domain.ErrInvalidInput, domain.MinTelegramPollTimeout, domain.MaxTelegramPollTimeout)
		}
		out.PollTimeoutSeconds = pt
	}
	if in.AIRecommendEnabled != nil {
		out.AIRecommendEnabled = *in.AIRecommendEnabled
	}
	if in.APIBaseURL != nil {
		rawURL := strings.TrimRight(strings.TrimSpace(*in.APIBaseURL), "/")
		if rawURL != "" {
			if err := validateTelegramBaseURL(rawURL); err != nil {
				return domain.TelegramConfig{}, err
			}
		}
		out.APIBaseURL = rawURL
	}

	if out.Enabled {
		if strings.TrimSpace(out.BotToken) == "" {
			return domain.TelegramConfig{}, fmt.Errorf("%w: telegram.bot_token is required when Telegram Bot is enabled", domain.ErrInvalidInput)
		}
		if len(out.AllowedChatIDs) == 0 {
			return domain.TelegramConfig{}, fmt.Errorf("%w: at least one allowed_chat_id is required when Telegram Bot is enabled", domain.ErrInvalidInput)
		}
	}

	return out, nil
}

func normalizeTelegramChatIDs(ids []int64) ([]int64, error) {
	if len(ids) > domain.MaxTelegramAllowedChats {
		return nil, fmt.Errorf("%w: allowed_chat_ids cannot exceed %d entries", domain.ErrInvalidInput, domain.MaxTelegramAllowedChats)
	}
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, fmt.Errorf("%w: telegram chat_id cannot be 0", domain.ErrInvalidInput)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

func validateTelegramBaseURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: invalid telegram.api_base_url: %w", domain.ErrInvalidInput, err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return fmt.Errorf("%w: telegram.api_base_url must be a valid http or https URL", domain.ErrInvalidInput)
	}
	if u.User != nil {
		return fmt.Errorf("%w: telegram.api_base_url must not embed credentials", domain.ErrInvalidInput)
	}
	return nil
}

func maskTelegramConfig(cfg domain.TelegramConfig) domain.TelegramSettingsView {
	ids := slices.Clone(cfg.AllowedChatIDs)
	if ids == nil {
		ids = []int64{}
	}
	pt := cfg.PollTimeoutSeconds
	if pt <= 0 {
		pt = domain.DefaultTelegramPollTimeout
	}
	return domain.TelegramSettingsView{
		Enabled:            cfg.Enabled,
		BotTokenSet:        strings.TrimSpace(cfg.BotToken) != "",
		AllowedChatIDs:     ids,
		PollTimeoutSeconds: pt,
		AIRecommendEnabled: cfg.AIRecommendEnabled,
		APIBaseURL:         cfg.APIBaseURL,
		Configured:         cfg.Configured(),
	}
}

// ---------- Status & Connectivity Test (Web Session only) ----------

// GetStatus returns secret-free live runtime status of the Telegram Bot (Web Session only).
func (t *Telegram) GetStatus(ctx context.Context, principal domain.Principal) (domain.TelegramStatus, error) {
	if !principal.IsWebSession() {
		return domain.TelegramStatus{}, domain.ErrForbidden
	}
	cfg, err := loadTelegramConfig(ctx, t.store, t.cipher)
	if err != nil {
		return domain.TelegramStatus{}, err
	}
	t.statusMu.RLock()
	defer t.statusMu.RUnlock()
	return domain.TelegramStatus{
		Enabled:           cfg.Enabled,
		Configured:        cfg.Configured(),
		Running:           t.running,
		BotID:             t.botID,
		BotUsername:       t.botUsername,
		AllowedChatCount:  len(cfg.AllowedChatIDs),
		LastPollAt:        cloneTimePtr(t.lastPollAt),
		LastMessageAt:     cloneTimePtr(t.lastMessageAt),
		LastError:         t.lastError,
		MessagesProcessed: t.messagesProcessed,
		ItemsSaved:        t.itemsSaved,
		ItemsArchived:     t.itemsArchived,
	}, nil
}

// TestConnection probes Telegram getMe through the configured ScopeTelegram proxy (Web Session only).
// Accepts optional unsaved override fields so admins can test a freshly pasted bot token before saving.
func (t *Telegram) TestConnection(ctx context.Context, principal domain.Principal, override *UpdateTelegramSettingsInput) (domain.TelegramTestResult, error) {
	if !principal.IsWebSession() {
		return domain.TelegramTestResult{}, domain.ErrForbidden
	}
	if t.client == nil {
		return domain.TelegramTestResult{OK: false, Error: "telegram client unavailable"}, nil
	}
	existing, err := loadTelegramConfig(ctx, t.store, t.cipher)
	if err != nil {
		return domain.TelegramTestResult{}, err
	}
	cfg := existing
	if override != nil {
		// Validate token/base URL override without requiring Enabled/AllowedChatIDs for a pure token test.
		tmp := *override
		disabled := false
		tmp.Enabled = &disabled
		merged, err := validateAndMergeTelegramConfig(existing, tmp)
		if err != nil {
			return domain.TelegramTestResult{}, err
		}
		cfg = merged
	}
	if strings.TrimSpace(cfg.BotToken) == "" {
		return domain.TelegramTestResult{}, fmt.Errorf("%w: telegram bot_token is required to test connection", domain.ErrInvalidInput)
	}

	probeCtx, cancel := context.WithTimeout(ctx, telegramTestTimeout)
	defer cancel()

	start := t.now()
	me, err := t.client.GetMe(probeCtx, cfg)
	latency := max(t.now().Sub(start).Milliseconds(), int64(0))
	if err != nil {
		return domain.TelegramTestResult{
			OK:        false,
			LatencyMS: latency,
			Error:     err.Error(),
		}, nil
	}
	return domain.TelegramTestResult{
		OK:          true,
		BotID:       me.ID,
		BotUsername: me.Username,
		FirstName:   me.FirstName,
		LatencyMS:   latency,
	}, nil
}

// ---------- In-Process Long-Polling Supervisor ----------

// Start launches the background long-polling supervisor goroutine.
func (t *Telegram) Start(ctx context.Context) error {
	t.runMu.Lock()
	defer t.runMu.Unlock()
	if t.started {
		return nil
	}
	mainCtx, cancelMain := context.WithCancel(ctx)
	t.started = true
	t.cancelMain = cancelMain
	t.wg.Add(1)
	go t.superviseLoop(mainCtx)
	return nil
}

// Stop cancels any active long-poll and waits for the supervisor goroutine to exit cleanly.
func (t *Telegram) Stop(shutdownCtx context.Context) error {
	t.runMu.Lock()
	if !t.started {
		t.runMu.Unlock()
		return nil
	}
	cancelMain := t.cancelMain
	cancelPoll := t.cancelPoll
	t.started = false
	t.cancelMain = nil
	t.cancelPoll = nil
	t.runMu.Unlock()

	if cancelPoll != nil {
		cancelPoll()
	}
	if cancelMain != nil {
		cancelMain()
	}

	done := make(chan struct{})
	go func() {
		t.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-shutdownCtx.Done():
		return shutdownCtx.Err()
	}
}

// Reload interrupts any in-flight long-poll so updated Telegram or proxy settings take effect immediately.
func (t *Telegram) Reload() {
	t.runMu.Lock()
	cancelPoll := t.cancelPoll
	t.runMu.Unlock()
	if cancelPoll != nil {
		cancelPoll()
	}
	select {
	case t.reloadCh <- struct{}{}:
	default:
	}
}

func (t *Telegram) setPollCancel(cancel context.CancelFunc) {
	t.runMu.Lock()
	t.cancelPoll = cancel
	t.runMu.Unlock()
}

func (t *Telegram) superviseLoop(ctx context.Context) {
	defer t.wg.Done()
	defer t.setRunningState(false, 0, "", "")

	var offset int64
	var lastToken string
	backoff := t.baseBackoff

	for {
		if ctx.Err() != nil {
			return
		}
		if t.client == nil || t.lib == nil {
			t.setRunningState(false, 0, "", "")
			if !t.waitForReloadOrDone(ctx) {
				return
			}
			continue
		}

		cfg, err := loadTelegramConfig(ctx, t.store, t.cipher)
		if err != nil {
			t.recordError("load telegram config failed")
			t.logger.Error("telegram load config failed", "err", err)
			if !t.sleepOrReload(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, t.maxBackoff)
			continue
		}

		if !cfg.Enabled || !cfg.Configured() {
			t.setRunningState(false, 0, "", "")
			lastToken = ""
			offset = 0
			backoff = t.baseBackoff
			if !t.waitForReloadOrDone(ctx) {
				return
			}
			continue
		}

		if cfg.BotToken != lastToken {
			offset = 0
			lastToken = cfg.BotToken
		}

		pollCtx, cancelPoll := context.WithCancel(ctx)
		t.setPollCancel(cancelPoll)

		me, err := t.client.GetMe(pollCtx, cfg)
		if err != nil {
			cancelPoll()
			t.setPollCancel(nil)
			if ctx.Err() != nil {
				return
			}
			if pollCtx.Err() != nil {
				// Interrupted by Reload(); immediately loop with latest config.
				backoff = t.baseBackoff
				continue
			}
			t.setRunningState(false, 0, "", err.Error())
			t.logger.Warn("telegram getMe failed; backing off", "backoff", backoff.String(), "err", err)
			if !t.sleepOrReload(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, t.maxBackoff)
			continue
		}

		t.setRunningState(true, me.ID, me.Username, "")
		t.logger.Info("telegram bot long-polling started", "bot_username", me.Username, "allowed_chats", len(cfg.AllowedChatIDs))
		backoff = t.baseBackoff

		for ctx.Err() == nil && pollCtx.Err() == nil {
			updates, pollErr := t.client.GetUpdates(pollCtx, cfg, offset, cfg.PollTimeoutSeconds)
			if pollErr != nil {
				if ctx.Err() != nil || pollCtx.Err() != nil {
					break
				}
				t.recordError(pollErr.Error())
				t.logger.Warn("telegram getUpdates failed; backing off", "backoff", backoff.String(), "err", pollErr)
				if errors.Is(pollErr, domain.ErrPermanent) {
					t.setRunningState(false, me.ID, me.Username, pollErr.Error())
				}
				if !t.sleepOrReload(pollCtx, backoff) {
					break
				}
				backoff = min(backoff*2, t.maxBackoff)
				continue
			}

			t.recordPollSuccess()
			backoff = t.baseBackoff

			for _, upd := range updates {
				if upd.UpdateID >= offset {
					offset = upd.UpdateID + 1
				}
				t.ProcessUpdate(ctx, cfg, upd)
			}
		}

		cancelPoll()
		t.setPollCancel(nil)
	}
}

func (t *Telegram) waitForReloadOrDone(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-t.reloadCh:
		return true
	}
}

func (t *Telegram) sleepOrReload(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}()
	select {
	case <-ctx.Done():
		return false
	case <-t.reloadCh:
		return true
	case <-timer.C:
		return true
	}
}

func (t *Telegram) setRunningState(running bool, botID int64, username, lastErr string) {
	t.statusMu.Lock()
	defer t.statusMu.Unlock()
	t.running = running
	t.botID = botID
	t.botUsername = username
	t.lastError = lastErr
}

func (t *Telegram) recordPollSuccess() {
	now := t.now().UTC()
	t.statusMu.Lock()
	t.running = true
	t.lastPollAt = &now
	t.lastError = ""
	t.statusMu.Unlock()
}

func (t *Telegram) recordError(msg string) {
	t.statusMu.Lock()
	t.lastError = msg
	t.statusMu.Unlock()
}

// ---------- Update Processing (Messages + Inline Archive Callbacks) ----------

func tgBotPrincipal() domain.Principal {
	return domain.Principal{
		Method:     domain.AuthMethodToken,
		Actor:      "tg_bot",
		TokenScope: domain.ScopeReadWrite,
	}
}

// ProcessUpdate handles a single Telegram message or inline callback query.
// Exported for deterministic unit/integration testing without live timers.
func (t *Telegram) ProcessUpdate(ctx context.Context, cfg domain.TelegramConfig, upd domain.TelegramUpdate) {
	if upd.CallbackQuery != nil {
		t.handleCallbackQuery(ctx, cfg, upd.CallbackQuery)
		return
	}
	if upd.Message != nil {
		t.handleMessage(ctx, cfg, upd.Message)
	}
}

func (t *Telegram) handleMessage(ctx context.Context, cfg domain.TelegramConfig, msg *domain.TelegramMessage) {
	if msg == nil {
		return
	}
	// Fail-closed allowlist: silently refuse any chat not explicitly authorized.
	if !isAllowedTelegramChat(cfg.AllowedChatIDs, msg.Chat.ID) {
		t.logger.Warn("ignored unauthorized telegram message", "chat_id", msg.Chat.ID)
		return
	}

	now := t.now().UTC()
	t.statusMu.Lock()
	t.messagesProcessed++
	t.lastMessageAt = &now
	t.statusMu.Unlock()

	rawText := msg.Text
	entities := msg.Entities
	if strings.TrimSpace(rawText) == "" && strings.TrimSpace(msg.Caption) != "" {
		rawText = msg.Caption
		entities = msg.CaptionEntities
	}
	trimmed := strings.TrimSpace(rawText)

	if trimmed == "" {
		t.replyPlainText(ctx, cfg, msg.Chat.ID, msg.MessageID,
			"MarkHub 仅收藏包含链接（URL）的内容，不保存纯文本或无链接媒体（纯文本碎片留给未来的 Stash）。\n请直接发送或转发包含 http(s) 链接的消息。")
		return
	}

	// Handle lightweight commands.
	if strings.HasPrefix(trimmed, "/") {
		cmd := strings.ToLower(strings.Fields(trimmed)[0])
		if atIdx := strings.Index(cmd, "@"); atIdx > 0 {
			cmd = cmd[:atIdx]
		}
		switch cmd {
		case "/start", "/help":
			t.replyPlainText(ctx, cfg, msg.Chat.ID, msg.MessageID,
				"MarkHub 收藏助手已就绪：\n• 直接发送或转发包含 URL 的消息 → 自动保存到 Inbox，附带文字保存为个人笔记。\n• 保存后会附带 AI 推荐文件夹与一键归档按钮。\n• 仅收纳链接，纯文本碎片请留给未来的 Stash。")
			return
		case "/id":
			t.replyPlainText(ctx, cfg, msg.Chat.ID, msg.MessageID,
				fmt.Sprintf("当前会话 Chat ID：%d", msg.Chat.ID))
			return
		}
	}

	urls, attachedNote := ExtractTelegramURLsAndNote(rawText, entities, msg)
	if len(urls) == 0 {
		// Hard requirement (docs/requirements.md §7.2): URL-only; never persist plain text without links.
		t.replyPlainText(ctx, cfg, msg.Chat.ID, msg.MessageID,
			"MarkHub 仅收藏包含链接（URL）的内容，不保存纯文本碎片（纯文本笔记留给未来的 Stash）。\n请直接发送或转发包含 http(s) 链接的消息。")
		return
	}

	principal := tgBotPrincipal()
	folderResp, _ := t.lib.GetFolderTree(ctx, principal)
	folderPathByID := buildFolderPathsFromSummaries(folderResp.Folders)
	quickFolders := pickQuickNonPrivateFolders(folderResp.Folders, folderPathByID)

	for idx, rawURL := range urls {
		if idx >= telegramMaxURLsPerMessage {
			break
		}
		res, err := t.lib.CreateItem(ctx, principal, CreateItemInput{
			URL:              rawURL,
			Note:             attachedNote,
			FolderID:         nil, // Always lands in Inbox first; one-tap button archives to Folder.
			CaptureChannel:   domain.ChannelTGBot,
			AppendHintToNote: true,
		})
		if err != nil {
			t.replyPlainText(ctx, cfg, msg.Chat.ID, msg.MessageID,
				fmt.Sprintf("保存链接失败：%s\n原因：%v", rawURL, err))
			continue
		}

		if !res.Duplicate {
			t.statusMu.Lock()
			t.itemsSaved++
			t.statusMu.Unlock()
		}

		var rec domain.AIRecommendResult
		if cfg.AIRecommendEnabled && t.ai != nil && res.Item.FolderID == nil {
			recRes, recErr := t.ai.Recommend(ctx, principal, domain.AIRecommendRequest{
				URL:         res.Item.URL,
				Title:       res.Item.Title,
				Description: attachedNote,
				Platform:    res.Item.Platform,
				Kind:        res.Item.Kind,
			})
			if recErr == nil && recRes.Available {
				rec = recRes
			}
		}

		replyText, markup := t.buildSavedItemReply(res, rec, folderPathByID, quickFolders)
		if _, err := t.client.SendMessage(ctx, cfg, domain.TelegramSendMessageRequest{
			ChatID:                msg.Chat.ID,
			Text:                  replyText,
			ReplyToMessageID:      msg.MessageID,
			DisableWebPagePreview: true,
			ReplyMarkup:           markup,
		}); err != nil {
			t.recordError(err.Error())
			t.logger.Warn("telegram sendMessage failed", "chat_id", msg.Chat.ID, "err", err)
		}
	}
}

func (t *Telegram) handleCallbackQuery(ctx context.Context, cfg domain.TelegramConfig, cb *domain.TelegramCallbackQuery) {
	if cb == nil {
		return
	}
	chatID := cb.From.ID
	if cb.Message != nil {
		chatID = cb.Message.Chat.ID
	}
	if !isAllowedTelegramChat(cfg.AllowedChatIDs, chatID) {
		_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "未授权的操作", true)
		return
	}

	data := strings.TrimSpace(cb.Data)
	principal := tgBotPrincipal()

	switch {
	case strings.HasPrefix(data, "f:"):
		parts := strings.SplitN(data[2:], ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "无效的归档指令", false)
			return
		}
		itemID, folderID := parts[0], parts[1]
		updated, err := t.lib.UpdateItem(ctx, principal, itemID, UpdateItemInput{
			FolderIDSet: true,
			FolderID:    &folderID,
		})
		if err != nil {
			_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "归档失败：条目或文件夹不存在", true)
			return
		}
		t.statusMu.Lock()
		t.itemsArchived++
		t.statusMu.Unlock()

		folderPath := t.resolveFolderPath(ctx, principal, folderID, updated.FolderName)
		_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "已归档到 "+folderPath, false)
		t.markMessageArchived(ctx, cfg, cb.Message, fmt.Sprintf("✅ 已归档到「%s」", folderPath))

	case strings.HasPrefix(data, "a:"):
		token := data[2:]
		action, ok := t.consumePendingAction(token)
		if !ok {
			_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "推荐按钮已过期，请使用下方文件夹按钮或前往 Web 整理", true)
			return
		}
		updIn := UpdateItemInput{
			AddTagIDs: action.TagIDs,
		}
		if action.FolderID != "" {
			fid := action.FolderID
			updIn.FolderIDSet = true
			updIn.FolderID = &fid
		}
		updated, err := t.lib.UpdateItem(ctx, principal, action.ItemID, updIn)
		if err != nil {
			_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "归档失败，请前往 Web 查看", true)
			return
		}
		t.statusMu.Lock()
		t.itemsArchived++
		t.statusMu.Unlock()

		folderPath := action.FolderPath
		if action.FolderID != "" {
			folderPath = t.resolveFolderPath(ctx, principal, action.FolderID, updated.FolderName)
		}
		summary := "✅ 已归档"
		if folderPath != "" {
			summary = fmt.Sprintf("✅ 已归档到「%s」", folderPath)
		}
		if len(action.TagLabels) > 0 {
			summary += " · 标签：" + strings.Join(action.TagLabels, ", ")
		}
		_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "已归档并应用 AI 推荐", false)
		t.markMessageArchived(ctx, cfg, cb.Message, summary)

	case strings.HasPrefix(data, "k:"):
		_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "已保留在 Inbox", false)
		t.markMessageArchived(ctx, cfg, cb.Message, "📥 已保留在 Inbox")

	default:
		_ = t.client.AnswerCallbackQuery(ctx, cfg, cb.ID, "未知操作", false)
	}
}

func (t *Telegram) resolveFolderPath(ctx context.Context, principal domain.Principal, folderID, fallbackName string) string {
	tree, err := t.lib.GetFolderTree(ctx, principal)
	if err == nil {
		paths := buildFolderPathsFromSummaries(tree.Folders)
		if p := paths[folderID]; p != "" {
			return p
		}
	}
	if strings.TrimSpace(fallbackName) != "" {
		return fallbackName
	}
	return folderID
}

func (t *Telegram) markMessageArchived(ctx context.Context, cfg domain.TelegramConfig, orig *domain.TelegramMessage, statusLine string) {
	if orig == nil {
		return
	}
	baseText := strings.TrimSpace(orig.Text)
	if baseText == "" {
		baseText = statusLine
	} else {
		baseText = baseText + "\n\n" + statusLine
	}
	_ = t.client.EditMessageText(ctx, cfg, domain.TelegramEditMessageRequest{
		ChatID:                orig.Chat.ID,
		MessageID:             orig.MessageID,
		Text:                  baseText,
		DisableWebPagePreview: true,
		ReplyMarkup:           &domain.TelegramInlineKeyboard{InlineKeyboard: [][]domain.TelegramInlineButton{}},
	})
}

func (t *Telegram) replyPlainText(ctx context.Context, cfg domain.TelegramConfig, chatID, replyTo int64, text string) {
	if _, err := t.client.SendMessage(ctx, cfg, domain.TelegramSendMessageRequest{
		ChatID:                chatID,
		Text:                  text,
		ReplyToMessageID:      replyTo,
		DisableWebPagePreview: true,
	}); err != nil {
		t.recordError(err.Error())
		t.logger.Warn("telegram reply failed", "chat_id", chatID, "err", err)
	}
}

type quickFolderChoice struct {
	ID   string
	Name string
	Path string
}

func (t *Telegram) buildSavedItemReply(
	res CreateItemResult,
	rec domain.AIRecommendResult,
	folderPathByID map[string]string,
	quickFolders []quickFolderChoice,
) (string, *domain.TelegramInlineKeyboard) {
	item := res.Item
	var b strings.Builder

	if res.Duplicate {
		loc := "Inbox"
		if item.FolderID != nil {
			if p := folderPathByID[*item.FolderID]; p != "" {
				loc = p
			} else if item.FolderName != "" {
				loc = item.FolderName
			}
		}
		fmt.Fprintf(&b, "ℹ️ 已收藏过该链接（位于：%s）\n", loc)
	} else {
		b.WriteString("✅ 已保存到 Inbox\n")
	}

	fmt.Fprintf(&b, "标题：%s\n", truncateRunes(item.Title, 120))
	fmt.Fprintf(&b, "链接：%s\n", item.URL)
	fmt.Fprintf(&b, "识别：%s · %s", item.Platform, item.Kind)

	if strings.TrimSpace(item.Note) != "" {
		fmt.Fprintf(&b, "\n笔记：%s", truncateRunes(strings.TrimSpace(item.Note), 140))
	}

	var rows [][]domain.TelegramInlineButton
	aiFolderID := ""
	if rec.Available && rec.Folder != nil && rec.Folder.ID != "" {
		aiFolderID = rec.Folder.ID
		fmt.Fprintf(&b, "\n\n✨ AI 推荐文件夹：%s", rec.Folder.Path)
		if rec.Folder.Reason != "" {
			fmt.Fprintf(&b, "（%s）", rec.Folder.Reason)
		}
	}
	tagIDs := make([]string, 0, len(rec.Tags))
	tagLabels := make([]string, 0, len(rec.Tags))
	if rec.Available && len(rec.Tags) > 0 {
		for _, tg := range rec.Tags {
			tagIDs = append(tagIDs, tg.ID)
			if tg.NameZH != "" && tg.NameZH != tg.NameEN {
				tagLabels = append(tagLabels, tg.NameEN+" ("+tg.NameZH+")")
			} else {
				tagLabels = append(tagLabels, tg.NameEN)
			}
		}
		fmt.Fprintf(&b, "\n🏷️ 推荐正式标签：%s", strings.Join(tagLabels, ", "))
	}

	// Offer inline archive buttons whenever the item is currently in Inbox.
	if item.FolderID == nil {
		if aiFolderID != "" {
			folderCB := formatFolderCallback(item.ID, aiFolderID)
			if len(tagIDs) > 0 {
				actionToken := t.registerPendingAction(pendingTelegramAction{
					ItemID:     item.ID,
					FolderID:   aiFolderID,
					FolderPath: rec.Folder.Path,
					TagIDs:     tagIDs,
					TagLabels:  tagLabels,
					ExpiresAt:  t.now().UTC().Add(telegramActionTTL),
				})
				rows = append(rows, []domain.TelegramInlineButton{
					{
						Text:         "✨ 归档至 " + truncateRunes(rec.Folder.Name, 18) + " + 打标",
						CallbackData: "a:" + actionToken,
					},
				})
				if folderCB != "" {
					rows = append(rows, []domain.TelegramInlineButton{
						{
							Text:         "📁 仅归档至 " + truncateRunes(rec.Folder.Name, 20),
							CallbackData: folderCB,
						},
					})
				}
			} else if folderCB != "" {
				rows = append(rows, []domain.TelegramInlineButton{
					{
						Text:         "✨ 归档至 " + truncateRunes(rec.Folder.Name, 22),
						CallbackData: folderCB,
					},
				})
			}
		} else if len(tagIDs) > 0 {
			actionToken := t.registerPendingAction(pendingTelegramAction{
				ItemID:    item.ID,
				TagIDs:    tagIDs,
				TagLabels: tagLabels,
				ExpiresAt: t.now().UTC().Add(telegramActionTTL),
			})
			rows = append(rows, []domain.TelegramInlineButton{
				{
					Text:         "🏷️ 应用推荐正式标签",
					CallbackData: "a:" + actionToken,
				},
			})
		}

		// Quick non-private folder fallback buttons (ensures one-tap archiving even when AI is disabled/offline).
		quickRow := make([]domain.TelegramInlineButton, 0, telegramMaxQuickFolders)
		for _, qf := range quickFolders {
			if qf.ID == aiFolderID {
				continue
			}
			cb := formatFolderCallback(item.ID, qf.ID)
			if cb == "" {
				continue
			}
			quickRow = append(quickRow, domain.TelegramInlineButton{
				Text:         "📁 " + truncateRunes(qf.Name, 16),
				CallbackData: cb,
			})
			if len(quickRow) >= telegramMaxQuickFolders {
				break
			}
		}
		if len(quickRow) > 0 {
			rows = append(rows, quickRow)
		}

		if len(rows) > 0 {
			rows = append(rows, []domain.TelegramInlineButton{
				{
					Text:         "📥 留在 Inbox",
					CallbackData: "k:" + item.ID,
				},
			})
		}
	}

	var markup *domain.TelegramInlineKeyboard
	if len(rows) > 0 {
		markup = &domain.TelegramInlineKeyboard{InlineKeyboard: rows}
	}
	return b.String(), markup
}

func (t *Telegram) registerPendingAction(act pendingTelegramAction) string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])

	now := t.now().UTC()
	t.actionsMu.Lock()
	defer t.actionsMu.Unlock()
	// Prune expired actions and cap map size.
	for k, v := range t.actions {
		if !v.ExpiresAt.After(now) {
			delete(t.actions, k)
		}
	}
	if len(t.actions) >= telegramMaxPendingActions {
		for k := range t.actions {
			delete(t.actions, k)
			if len(t.actions) < telegramMaxPendingActions/2 {
				break
			}
		}
	}
	t.actions[token] = act
	return token
}

func (t *Telegram) consumePendingAction(token string) (pendingTelegramAction, bool) {
	now := t.now().UTC()
	t.actionsMu.Lock()
	defer t.actionsMu.Unlock()
	act, ok := t.actions[token]
	if !ok {
		return pendingTelegramAction{}, false
	}
	delete(t.actions, token)
	if !act.ExpiresAt.After(now) {
		return pendingTelegramAction{}, false
	}
	return act, true
}

func formatFolderCallback(itemID, folderID string) string {
	cb := "f:" + itemID + ":" + folderID
	if len(cb) > telegramMaxCallbackBytes {
		return ""
	}
	return cb
}

// ExtractTelegramURLsAndNote extracts unique http(s) URLs from Telegram UTF-16 entities
// (text_link and url) plus regex fallback, and returns remaining user text/forward attribution as Note.
func ExtractTelegramURLsAndNote(rawText string, entities []domain.TelegramEntity, msg *domain.TelegramMessage) ([]string, string) {
	var (
		urls     []string
		seenURLs = make(map[string]struct{})
		rawSpans []string
	)

	addURL := func(candidate string) {
		cleaned := cleanExtractedURL(candidate)
		if cleaned == "" {
			return
		}
		if _, dup := seenURLs[cleaned]; dup {
			return
		}
		seenURLs[cleaned] = struct{}{}
		urls = append(urls, cleaned)
	}

	utf16Units := utf16.Encode([]rune(rawText))
	for _, ent := range entities {
		switch ent.Type {
		case "text_link":
			addURL(ent.URL)
		case "url":
			span := sliceUTF16Units(utf16Units, ent.Offset, ent.Length)
			if span != "" {
				rawSpans = append(rawSpans, span)
				addURL(span)
			}
		}
	}

	// Regex fallback for plain URLs not annotated by Telegram entities.
	for _, match := range telegramURLRegexp.FindAllString(rawText, -1) {
		trimmed := trimTrailingURLPunctuation(match)
		if trimmed != "" {
			rawSpans = append(rawSpans, trimmed)
			addURL(trimmed)
		}
	}

	if len(urls) == 0 {
		return nil, ""
	}

	// Build personal note from surrounding non-URL commentary.
	noteText := rawText
	for _, span := range rawSpans {
		noteText = strings.ReplaceAll(noteText, span, " ")
	}
	lines := strings.Split(noteText, "\n")
	cleanedLines := make([]string, 0, len(lines))
	for _, line := range lines {
		compact := strings.Join(strings.Fields(line), " ")
		if compact != "" {
			cleanedLines = append(cleanedLines, compact)
		}
	}
	note := strings.Join(cleanedLines, "\n")

	if msg != nil {
		if fwd := formatForwardSource(msg); fwd != "" {
			if note == "" {
				note = "转发自：" + fwd
			} else {
				note = note + "\n转发自：" + fwd
			}
		}
	}
	return urls, strings.TrimSpace(note)
}

func sliceUTF16Units(units []uint16, offset, length int) string {
	if offset < 0 || length <= 0 || offset >= len(units) {
		return ""
	}
	end := min(offset+length, len(units))
	return string(utf16.Decode(units[offset:end]))
}

func cleanExtractedURL(raw string) string {
	s := trimTrailingURLPunctuation(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		if strings.Contains(s, "://") {
			return ""
		}
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Hostname()) == "" {
		return ""
	}
	return u.String()
}

func trimTrailingURLPunctuation(raw string) string {
	s := strings.TrimSpace(raw)
	for len(s) > 0 {
		r, size := utf8.DecodeLastRuneInString(s)
		switch r {
		case '.', ',', ';', ':', '!', '?', ')', ']', '}', '>', '"', '\'',
			'，', '。', '；', '！', '？', '）', '】', '》', '」', '』':
			// Keep balanced closing parens in Wikipedia-style URLs like /wiki/Go_(language).
			if r == ')' && strings.Count(s, "(") >= strings.Count(s, ")") {
				return s
			}
			s = s[:len(s)-size]
		default:
			return s
		}
	}
	return s
}

func formatForwardSource(msg *domain.TelegramMessage) string {
	if msg.ForwardFromChat != nil {
		if title := strings.TrimSpace(msg.ForwardFromChat.Title); title != "" {
			return title
		}
		if u := strings.TrimSpace(msg.ForwardFromChat.Username); u != "" {
			return "@" + u
		}
	}
	if msg.ForwardFrom != nil {
		name := strings.TrimSpace(strings.TrimSpace(msg.ForwardFrom.FirstName) + " " + strings.TrimSpace(msg.ForwardFrom.LastName))
		if name != "" {
			return name
		}
		if u := strings.TrimSpace(msg.ForwardFrom.Username); u != "" {
			return "@" + u
		}
	}
	return strings.TrimSpace(msg.ForwardSender)
}

func isAllowedTelegramChat(allowed []int64, chatID int64) bool {
	if len(allowed) == 0 || chatID == 0 {
		return false
	}
	return slices.Contains(allowed, chatID)
}

func buildFolderPathsFromSummaries(folders []domain.FolderSummary) map[string]string {
	plain := make([]domain.Folder, 0, len(folders))
	for _, f := range folders {
		plain = append(plain, f.Folder)
	}
	return buildFolderPaths(plain)
}

func pickQuickNonPrivateFolders(folders []domain.FolderSummary, paths map[string]string) []quickFolderChoice {
	plain := make([]domain.Folder, 0, len(folders))
	for _, f := range folders {
		plain = append(plain, f.Folder)
	}
	privateSet := buildPrivateFolderSet(plain)

	// Prefer root-level non-private folders sorted by item count desc, then sort order.
	candidates := make([]domain.FolderSummary, 0, len(folders))
	for _, f := range folders {
		if privateSet[f.ID] {
			continue
		}
		candidates = append(candidates, f)
	}
	slices.SortFunc(candidates, func(a, b domain.FolderSummary) int {
		aRoot := a.ParentID == nil
		bRoot := b.ParentID == nil
		if aRoot != bRoot {
			if aRoot {
				return -1
			}
			return 1
		}
		if a.SubtreeItemCount != b.SubtreeItemCount {
			if a.SubtreeItemCount > b.SubtreeItemCount {
				return -1
			}
			return 1
		}
		if a.SortOrder != b.SortOrder {
			if a.SortOrder < b.SortOrder {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})

	out := make([]quickFolderChoice, 0, min(len(candidates), telegramMaxQuickFolders+1))
	for _, f := range candidates {
		p := paths[f.ID]
		if p == "" {
			p = f.Name
		}
		out = append(out, quickFolderChoice{
			ID:   f.ID,
			Name: f.Name,
			Path: p,
		})
		if len(out) >= telegramMaxQuickFolders+1 {
			break
		}
	}
	return out
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}
