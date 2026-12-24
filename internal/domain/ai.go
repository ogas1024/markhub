package domain

import "strings"

const (
	// DefaultAIPromptVersion is included in items.content_hash so prompt updates automatically invalidate stale summaries.
	DefaultAIPromptVersion = "v1"
	// MaxAIRecommendedTags caps save-time Formal Tag recommendations (requirements.md §5: 1-5 existing formal tags).
	MaxAIRecommendedTags = 5
)

// AIProviderConfig configures one external OpenAI-compatible API endpoint (zero local models per D9).
// Stored AES-256-GCM encrypted inside app_settings["ai_config_enc"].
type AIProviderConfig struct {
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	APIKey  string `json:"api_key,omitempty"`
}

// Configured reports whether BaseURL, Model, and APIKey are all populated.
func (p AIProviderConfig) Configured() bool {
	return strings.TrimSpace(p.BaseURL) != "" &&
		strings.TrimSpace(p.Model) != "" &&
		strings.TrimSpace(p.APIKey) != ""
}

// AnyFieldSet reports whether any provider configuration field is populated.
func (p AIProviderConfig) AnyFieldSet() bool {
	return strings.TrimSpace(p.BaseURL) != "" ||
		strings.TrimSpace(p.Model) != "" ||
		strings.TrimSpace(p.APIKey) != ""
}

// AIConfig is the decrypted lightweight built-in AI configuration (primary + optional 1 fallback API).
// Stored AES-256-GCM encrypted in app_settings["ai_config_enc"].
type AIConfig struct {
	Enabled          bool             `json:"enabled"`
	RecommendEnabled bool             `json:"recommend_enabled"`
	EnrichEnabled    bool             `json:"enrich_enabled"`
	EnrichPaused     bool             `json:"enrich_paused"`
	Primary          AIProviderConfig `json:"primary"`
	Fallback         AIProviderConfig `json:"fallback"`
	PromptVersion    string           `json:"prompt_version,omitempty"`
}

// DefaultAIConfig returns the baseline disabled AI configuration.
func DefaultAIConfig() AIConfig {
	return AIConfig{
		Enabled:          false,
		RecommendEnabled: true,
		EnrichEnabled:    true,
		EnrichPaused:     false,
		PromptVersion:    DefaultAIPromptVersion,
	}
}

// AIProviderView is the secret-masked provider configuration returned by GET /api/v1/settings.
type AIProviderView struct {
	BaseURL   string `json:"base_url"`
	Model     string `json:"model"`
	APIKeySet bool   `json:"api_key_set"`
}

// AISettingsView is the secret-masked AI configuration returned by GET /api/v1/settings.
type AISettingsView struct {
	Enabled          bool           `json:"enabled"`
	RecommendEnabled bool           `json:"recommend_enabled"`
	EnrichEnabled    bool           `json:"enrich_enabled"`
	EnrichPaused     bool           `json:"enrich_paused"`
	Primary          AIProviderView `json:"primary"`
	Fallback         AIProviderView `json:"fallback"`
	PromptVersion    string         `json:"prompt_version"`
	Configured       bool           `json:"configured"`
}

// AIStatus summarizes live built-in AI capabilities and background enrichment progress (secret-free).
type AIStatus struct {
	Enabled                 bool
	Configured              bool
	RecommendEnabled        bool
	EnrichEnabled           bool
	EnrichPaused            bool
	HasFallback             bool
	PromptVersion           string
	QueuedJobs              int64
	RunningJobs             int64
	DoneJobs                int64
	FailedJobs              int64
	EnrichedItems           int64
	EligibleUnenrichedItems int64
	PrivateSkippedItems     int64
}

// AIRecommendRequest holds target page metadata for real-time save-time Folder & Formal Tag recommendation.
type AIRecommendRequest struct {
	URL         string
	Title       string
	Description string
	Platform    string
	Kind        ItemKind
	FolderID    *string
}

// AIFolderSuggestion is a validated non-private existing Folder recommended by AI.
type AIFolderSuggestion struct {
	ID     string
	Name   string
	Path   string
	Reason string
}

// AITagSuggestion is a validated existing Formal Tag recommended by AI (never Draft).
type AITagSuggestion struct {
	ID     string
	NameEN string
	NameZH string
}

// AIRecommendResult is returned by POST /api/v1/ai/recommend.
// On disabled, unconfigured, private-folder, or upstream failure conditions, Available is false
// so callers silently hide recommendations without blocking save flows (A10).
type AIRecommendResult struct {
	Available    bool
	Degraded     bool
	Reason       string
	ProviderUsed string
	ModelUsed    string
	Folder       *AIFolderSuggestion
	Tags         []AITagSuggestion
}

// AIEnrichResult describes the outcome of a single Item Chinese purpose summary + keywords enrichment pass.
type AIEnrichResult struct {
	ItemID       string `json:"item_id"`
	Status       string `json:"status"`
	AISummary    string `json:"ai_summary,omitempty"`
	Keywords     string `json:"keywords,omitempty"`
	ContentHash  string `json:"content_hash,omitempty"`
	ProviderUsed string `json:"provider_used,omitempty"`
	ModelUsed    string `json:"model_used,omitempty"`
}

// AIBackfillResult summarizes a library scan enqueueing eligible unenriched items.
type AIBackfillResult struct {
	Scanned           int64
	Queued            int64
	SkippedCached     int64
	SkippedPrivate    int64
	SkippedIneligible int64
}

// AITestConnectionResult reports live probe results for primary, fallback, or auto-failover AI endpoints.
type AITestConnectionResult struct {
	OK           bool
	Slot         string
	ProviderUsed string
	ModelUsed    string
	LatencyMS    int64
	Error        string
}

// LLMMessage represents a single OpenAI-compatible chat message.
type LLMMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// LLMJSONSchema describes a strict JSON Schema response format for OpenAI-compatible Chat Completions.
type LLMJSONSchema struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict"`
	Schema map[string]any `json:"schema"`
}

// LLMRequest holds prompt messages and structured JSON generation parameters.
type LLMRequest struct {
	Messages    []LLMMessage
	JSONSchema  *LLMJSONSchema
	MaxTokens   int
	Temperature *float64
}

// LLMResponse carries the extracted JSON string and which configured provider answered.
type LLMResponse struct {
	Content      string
	ProviderUsed string // "primary" | "fallback"
	ModelUsed    string
}
