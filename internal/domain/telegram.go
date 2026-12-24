package domain

import "time"

const (
	DefaultTelegramAPIBaseURL  = "https://api.telegram.org"
	DefaultTelegramPollTimeout = 25
	MinTelegramPollTimeout     = 5
	MaxTelegramPollTimeout     = 50
	MaxTelegramAllowedChats    = 32
)

// TelegramConfig is the decrypted in-process Telegram Bot long-polling configuration.
// Stored AES-256-GCM encrypted in app_settings["telegram_config_enc"].
type TelegramConfig struct {
	Enabled            bool    `json:"enabled"`
	BotToken           string  `json:"bot_token,omitempty"`
	AllowedChatIDs     []int64 `json:"allowed_chat_ids,omitempty"`
	PollTimeoutSeconds int     `json:"poll_timeout_seconds"`
	AIRecommendEnabled bool    `json:"ai_recommend_enabled"`
	APIBaseURL         string  `json:"api_base_url,omitempty"`
}

// DefaultTelegramConfig returns the baseline Telegram Bot configuration.
func DefaultTelegramConfig() TelegramConfig {
	return TelegramConfig{
		PollTimeoutSeconds: DefaultTelegramPollTimeout,
		AIRecommendEnabled: true,
	}
}

// Configured reports whether the minimum required credentials and chat allowlist are present.
func (c TelegramConfig) Configured() bool {
	return c.BotToken != "" && len(c.AllowedChatIDs) > 0
}

// TelegramSettingsView is the secret-masked representation returned by GET /api/v1/settings.
type TelegramSettingsView struct {
	Enabled            bool    `json:"enabled"`
	BotTokenSet        bool    `json:"bot_token_set"`
	AllowedChatIDs     []int64 `json:"allowed_chat_ids"`
	PollTimeoutSeconds int     `json:"poll_timeout_seconds"`
	AIRecommendEnabled bool    `json:"ai_recommend_enabled"`
	APIBaseURL         string  `json:"api_base_url,omitempty"`
	Configured         bool    `json:"configured"`
}

// TelegramStatus reports secret-free live runtime state of the in-process long-polling bot.
type TelegramStatus struct {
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

// TelegramBotIdentity represents the verified bot returned by Telegram getMe.
type TelegramBotIdentity struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
}

// TelegramTestResult reports the outcome of a live getMe probe through the Telegram proxy scope.
type TelegramTestResult struct {
	OK          bool   `json:"ok"`
	BotID       int64  `json:"bot_id,omitempty"`
	BotUsername string `json:"bot_username,omitempty"`
	FirstName   string `json:"first_name,omitempty"`
	LatencyMS   int64  `json:"latency_ms"`
	Error       string `json:"error,omitempty"`
}

// TelegramEntity represents a Telegram message entity using UTF-16 code unit offsets.
type TelegramEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	URL    string `json:"url,omitempty"`
}

// TelegramChat identifies a Telegram chat (private user chat or group).
type TelegramChat struct {
	ID       int64  `json:"id"`
	Type     string `json:"type,omitempty"`
	Title    string `json:"title,omitempty"`
	Username string `json:"username,omitempty"`
}

// TelegramUser identifies a Telegram user.
type TelegramUser struct {
	ID        int64  `json:"id"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	LastName  string `json:"last_name,omitempty"`
}

// TelegramMessage represents an incoming Telegram text or media-caption message.
type TelegramMessage struct {
	MessageID       int64            `json:"message_id"`
	Chat            TelegramChat     `json:"chat"`
	From            *TelegramUser    `json:"from,omitempty"`
	Date            int64            `json:"date,omitempty"`
	Text            string           `json:"text,omitempty"`
	Caption         string           `json:"caption,omitempty"`
	Entities        []TelegramEntity `json:"entities,omitempty"`
	CaptionEntities []TelegramEntity `json:"caption_entities,omitempty"`
	ForwardFrom     *TelegramUser    `json:"forward_from,omitempty"`
	ForwardFromChat *TelegramChat    `json:"forward_from_chat,omitempty"`
	ForwardSender   string           `json:"forward_sender_name,omitempty"`
}

// TelegramCallbackQuery represents an inline keyboard button press.
type TelegramCallbackQuery struct {
	ID      string           `json:"id"`
	From    TelegramUser     `json:"from"`
	Message *TelegramMessage `json:"message,omitempty"`
	Data    string           `json:"data,omitempty"`
}

// TelegramUpdate represents one update returned by Telegram getUpdates long polling.
type TelegramUpdate struct {
	UpdateID      int64                  `json:"update_id"`
	Message       *TelegramMessage       `json:"message,omitempty"`
	CallbackQuery *TelegramCallbackQuery `json:"callback_query,omitempty"`
}

// TelegramInlineButton defines a single inline keyboard button.
type TelegramInlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

// TelegramInlineKeyboard defines an inline keyboard markup attached to a bot reply.
type TelegramInlineKeyboard struct {
	InlineKeyboard [][]TelegramInlineButton `json:"inline_keyboard"`
}

// TelegramSendMessageRequest sends a bot reply with optional inline archive buttons.
type TelegramSendMessageRequest struct {
	ChatID                int64                   `json:"chat_id"`
	Text                  string                  `json:"text"`
	ReplyToMessageID      int64                   `json:"reply_to_message_id,omitempty"`
	DisableWebPagePreview bool                    `json:"disable_web_page_preview,omitempty"`
	ReplyMarkup           *TelegramInlineKeyboard `json:"reply_markup,omitempty"`
}

// TelegramEditMessageRequest edits a prior bot reply after an inline archive action completes.
type TelegramEditMessageRequest struct {
	ChatID                int64                   `json:"chat_id"`
	MessageID             int64                   `json:"message_id"`
	Text                  string                  `json:"text"`
	DisableWebPagePreview bool                    `json:"disable_web_page_preview,omitempty"`
	ReplyMarkup           *TelegramInlineKeyboard `json:"reply_markup,omitempty"`
}
