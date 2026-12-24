package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

const (
	aiConfigEncKey         = "ai_config_enc"
	aiEnrichJobMaxAttempts = 3
	aiRecommendTimeout     = 12 * time.Second
	aiEnrichTimeout        = 45 * time.Second
	aiTestTimeout          = 15 * time.Second
	maxRecommendFolders    = 200
	maxRecommendFormalTags = 300
	maxEnrichReadmeRunes   = 6000
	maxEnrichDescRunes     = 1500
	maxAISummaryRunes      = 320
	maxAIKeywordsCount     = 12
	maxAIKeywordRunes      = 48
	maxReasonRunes         = 80
)

// AIStore is the persistence seam required by the AI core module.
type AIStore interface {
	GetAppSettingRaw(ctx context.Context, key string) (valueJSON string, updatedAt time.Time, found bool, err error)
	UpsertAppSettingRaw(ctx context.Context, key, valueJSON string, updatedAt time.Time) error

	ListFolders(ctx context.Context) ([]domain.Folder, error)
	ListTags(ctx context.Context) ([]domain.Tag, error)
	GetItemByID(ctx context.Context, id string) (domain.Item, error)
	ListActiveItemsForAIEnrich(ctx context.Context) ([]domain.Item, error)
	UpdateItemAIEnrichment(ctx context.Context, itemID, aiSummary, keywords, contentHash string, updatedAt time.Time) error

	CountJobsByKindAndStatus(ctx context.Context, kind string) (map[domain.JobStatus]int64, error)
}

// LLMClient is the outbound external OpenAI-compatible LLM seam (zero local models per D9).
type LLMClient interface {
	CompleteJSON(ctx context.Context, primary, fallback domain.AIProviderConfig, req domain.LLMRequest) (domain.LLMResponse, error)
	CompleteSingle(ctx context.Context, slot string, provider domain.AIProviderConfig, req domain.LLMRequest) (domain.LLMResponse, error)
}

// AIJobEnqueuer submits deduplicated background ai_enrich jobs to the in-process worker queue.
type AIJobEnqueuer interface {
	EnqueueUnique(ctx context.Context, kind string, payload any, maxAttempts int64) (string, bool, error)
}

// AIEnrichScheduler is the narrow hook consumed by Library and Importer write paths.
type AIEnrichScheduler interface {
	ScheduleItemEnrich(ctx context.Context, item domain.Item) (bool, error)
}

// AIOptions configures the AI deep core module.
type AIOptions struct {
	Now        func() time.Time
	Normalizer *urlnorm.Normalizer
	Cipher     SecretCipher
	LLM        LLMClient
	Jobs       AIJobEnqueuer
}

// AI is the deep core module owning strictly two lightweight built-in AI tasks (requirements.md §5):
//  1. Save-time real-time recommendation of an existing non-private Folder + 1-5 existing Formal Tags.
//  2. Background async Chinese purpose summary + retrieval keywords enrichment cached by
//     (content_hash + prompt_version), with pause/resume and strict private-folder exclusion.
type AI struct {
	store  AIStore
	norm   *urlnorm.Normalizer
	cipher SecretCipher
	llm    LLMClient
	jobs   AIJobEnqueuer
	now    func() time.Time
}

// NewAI constructs an AI core module over storage, encryption, LLM, and worker ports.
func NewAI(store AIStore, opts AIOptions) *AI {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	norm := opts.Normalizer
	if norm == nil {
		norm = urlnorm.MustDefault()
	}
	return &AI{
		store:  store,
		norm:   norm,
		cipher: opts.Cipher,
		llm:    opts.LLM,
		jobs:   opts.Jobs,
		now:    nowFn,
	}
}

// ---------- Settings Helpers (shared with Backup.GetSettings / UpdateSettings) ----------

// UpdateAIProviderInput updates one OpenAI-compatible provider slot.
// Omit APIKey (or leave empty) to preserve the stored secret; set ClearAPIKey=true to wipe it.
type UpdateAIProviderInput struct {
	BaseURL     *string
	Model       *string
	APIKey      *string
	ClearAPIKey bool
}

// UpdateAISettingsInput updates MarkHub's lightweight external AI configuration.
type UpdateAISettingsInput struct {
	Enabled          *bool
	RecommendEnabled *bool
	EnrichEnabled    *bool
	EnrichPaused     *bool
	Primary          *UpdateAIProviderInput
	Fallback         *UpdateAIProviderInput
	PromptVersion    *string
}

type settingsRawStore interface {
	GetAppSettingRaw(ctx context.Context, key string) (valueJSON string, updatedAt time.Time, found bool, err error)
	UpsertAppSettingRaw(ctx context.Context, key, valueJSON string, updatedAt time.Time) error
}

func loadAIConfig(ctx context.Context, st settingsRawStore, cipher SecretCipher) (domain.AIConfig, error) {
	def := domain.DefaultAIConfig()
	raw, _, found, err := st.GetAppSettingRaw(ctx, aiConfigEncKey)
	if err != nil {
		return domain.AIConfig{}, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	if cipher == nil {
		return domain.AIConfig{}, errors.New("secret cipher not configured for ai_config_enc")
	}
	var env encryptedSettingEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return domain.AIConfig{}, fmt.Errorf("decode ai_config_enc envelope: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.CiphertextB64)
	if err != nil {
		return domain.AIConfig{}, fmt.Errorf("decode ai_config_enc base64: %w", err)
	}
	plain, err := cipher.Decrypt(ciphertext)
	if err != nil {
		return domain.AIConfig{}, fmt.Errorf("decrypt ai_config_enc: %w", err)
	}
	var cfg domain.AIConfig
	if err := json.Unmarshal(plain, &cfg); err != nil {
		return domain.AIConfig{}, fmt.Errorf("unmarshal decrypted ai config: %w", err)
	}
	if strings.TrimSpace(cfg.PromptVersion) == "" {
		cfg.PromptVersion = domain.DefaultAIPromptVersion
	}
	return cfg, nil
}

func saveAIConfig(ctx context.Context, st settingsRawStore, cipher SecretCipher, cfg domain.AIConfig, now time.Time) error {
	if cipher == nil {
		return errors.New("secret cipher not configured for ai_config_enc")
	}
	if strings.TrimSpace(cfg.PromptVersion) == "" {
		cfg.PromptVersion = domain.DefaultAIPromptVersion
	}
	plain, err := json.Marshal(cfg) //nolint:gosec // Plaintext AI config is immediately AES-256-GCM encrypted before persistence.
	if err != nil {
		return fmt.Errorf("marshal ai config: %w", err)
	}
	ciphertext, err := cipher.Encrypt(plain)
	if err != nil {
		return fmt.Errorf("encrypt ai config: %w", err)
	}
	envBytes, err := json.Marshal(encryptedSettingEnvelope{
		Version:       1,
		CiphertextB64: base64.StdEncoding.EncodeToString(ciphertext),
	})
	if err != nil {
		return fmt.Errorf("marshal ai_config_enc envelope: %w", err)
	}
	return st.UpsertAppSettingRaw(ctx, aiConfigEncKey, string(envBytes), now)
}

func validateAndMergeAIConfig(existing domain.AIConfig, in UpdateAISettingsInput) (domain.AIConfig, error) {
	out := existing
	if strings.TrimSpace(out.PromptVersion) == "" {
		out.PromptVersion = domain.DefaultAIPromptVersion
	}

	if in.Enabled != nil {
		out.Enabled = *in.Enabled
	}
	if in.RecommendEnabled != nil {
		out.RecommendEnabled = *in.RecommendEnabled
	}
	if in.EnrichEnabled != nil {
		out.EnrichEnabled = *in.EnrichEnabled
	}
	if in.EnrichPaused != nil {
		out.EnrichPaused = *in.EnrichPaused
	}
	if in.PromptVersion != nil {
		pv := strings.TrimSpace(*in.PromptVersion)
		if pv == "" {
			pv = domain.DefaultAIPromptVersion
		}
		if utf8.RuneCountInString(pv) > 32 {
			return domain.AIConfig{}, fmt.Errorf("%w: ai.prompt_version must be <= 32 characters", domain.ErrInvalidInput)
		}
		out.PromptVersion = pv
	}

	if in.Primary != nil {
		merged, err := mergeAIProvider(out.Primary, *in.Primary, "ai.primary")
		if err != nil {
			return domain.AIConfig{}, err
		}
		out.Primary = merged
	}
	if in.Fallback != nil {
		merged, err := mergeAIProvider(out.Fallback, *in.Fallback, "ai.fallback")
		if err != nil {
			return domain.AIConfig{}, err
		}
		out.Fallback = merged
	}

	if out.Enabled && !out.Primary.Configured() {
		return domain.AIConfig{}, fmt.Errorf("%w: primary AI provider requires base_url, model, and api_key when AI is enabled", domain.ErrInvalidInput)
	}
	if out.Enabled && out.Fallback.AnyFieldSet() && !out.Fallback.Configured() {
		return domain.AIConfig{}, fmt.Errorf("%w: fallback AI provider requires base_url, model, and api_key (or clear all fallback fields to disable fallback)", domain.ErrInvalidInput)
	}

	return out, nil
}

func mergeAIProvider(existing domain.AIProviderConfig, in UpdateAIProviderInput, fieldPrefix string) (domain.AIProviderConfig, error) {
	out := existing
	if in.BaseURL != nil {
		rawURL := strings.TrimSpace(*in.BaseURL)
		if rawURL != "" {
			if err := validateAIProviderBaseURL(rawURL, fieldPrefix+".base_url"); err != nil {
				return domain.AIProviderConfig{}, err
			}
		}
		out.BaseURL = rawURL
	}
	if in.Model != nil {
		m := strings.TrimSpace(*in.Model)
		if utf8.RuneCountInString(m) > 128 {
			return domain.AIProviderConfig{}, fmt.Errorf("%w: %s.model must be <= 128 characters", domain.ErrInvalidInput, fieldPrefix)
		}
		out.Model = m
	}
	if in.ClearAPIKey {
		out.APIKey = ""
	} else if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
		out.APIKey = strings.TrimSpace(*in.APIKey)
	}
	return out, nil
}

func validateAIProviderBaseURL(rawURL, field string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: invalid %s: %w", domain.ErrInvalidInput, field, err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return fmt.Errorf("%w: %s must be a valid http or https URL", domain.ErrInvalidInput, field)
	}
	if u.User != nil {
		return fmt.Errorf("%w: %s must not embed credentials", domain.ErrInvalidInput, field)
	}
	return nil
}

func maskAIConfig(cfg domain.AIConfig) domain.AISettingsView {
	pv := strings.TrimSpace(cfg.PromptVersion)
	if pv == "" {
		pv = domain.DefaultAIPromptVersion
	}
	return domain.AISettingsView{
		Enabled:          cfg.Enabled,
		RecommendEnabled: cfg.RecommendEnabled,
		EnrichEnabled:    cfg.EnrichEnabled,
		EnrichPaused:     cfg.EnrichPaused,
		Primary: domain.AIProviderView{
			BaseURL:   cfg.Primary.BaseURL,
			Model:     cfg.Primary.Model,
			APIKeySet: strings.TrimSpace(cfg.Primary.APIKey) != "",
		},
		Fallback: domain.AIProviderView{
			BaseURL:   cfg.Fallback.BaseURL,
			Model:     cfg.Fallback.Model,
			APIKeySet: strings.TrimSpace(cfg.Fallback.APIKey) != "",
		},
		PromptVersion: pv,
		Configured:    cfg.Primary.Configured(),
	}
}

// ---------- AI Status & Controls ----------

// GetStatus returns live built-in AI capability flags and enrichment progress without leaking secrets.
func (a *AI) GetStatus(ctx context.Context, principal domain.Principal) (domain.AIStatus, error) {
	if !principal.CanRead() {
		return domain.AIStatus{}, domain.ErrForbidden
	}
	return a.computeStatus(ctx)
}

func (a *AI) computeStatus(ctx context.Context) (domain.AIStatus, error) {
	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return domain.AIStatus{}, err
	}
	jobCounts, err := a.store.CountJobsByKindAndStatus(ctx, domain.JobKindAIEnrich)
	if err != nil {
		return domain.AIStatus{}, err
	}
	folders, err := a.store.ListFolders(ctx)
	if err != nil {
		return domain.AIStatus{}, err
	}
	privateSet := buildPrivateFolderSet(folders)

	items, err := a.store.ListActiveItemsForAIEnrich(ctx)
	if err != nil {
		return domain.AIStatus{}, err
	}

	var enriched, eligiblePending, privateSkipped int64
	for _, it := range items {
		if it.AISummary != "" {
			enriched++
		}
		if isItemInPrivateFolder(it, privateSet) {
			privateSkipped++
			continue
		}
		if !IsEligibleForAutoEnrich(it) {
			continue
		}
		expectedHash := ComputeEnrichCacheKey(it, cfg.PromptVersion)
		if it.AISummary == "" || it.ContentHash != expectedHash {
			eligiblePending++
		}
	}

	return domain.AIStatus{
		Enabled:                 cfg.Enabled,
		Configured:              cfg.Primary.Configured(),
		RecommendEnabled:        cfg.Enabled && cfg.RecommendEnabled && cfg.Primary.Configured(),
		EnrichEnabled:           cfg.Enabled && cfg.EnrichEnabled && cfg.Primary.Configured(),
		EnrichPaused:            cfg.EnrichPaused,
		HasFallback:             cfg.Fallback.Configured(),
		PromptVersion:           cfg.PromptVersion,
		QueuedJobs:              jobCounts[domain.JobStatusQueued],
		RunningJobs:             jobCounts[domain.JobStatusRunning],
		DoneJobs:                jobCounts[domain.JobStatusDone],
		FailedJobs:              jobCounts[domain.JobStatusFailed],
		EnrichedItems:           enriched,
		EligibleUnenrichedItems: eligiblePending,
		PrivateSkippedItems:     privateSkipped,
	}, nil
}

// SetEnrichmentPaused toggles background enrichment pause/resume (Web Session only).
// Resuming automatically enqueues eligible unenriched non-private items for continuation.
func (a *AI) SetEnrichmentPaused(ctx context.Context, principal domain.Principal, paused bool) (domain.AIStatus, domain.AIBackfillResult, error) {
	if !principal.IsWebSession() {
		return domain.AIStatus{}, domain.AIBackfillResult{}, domain.ErrForbidden
	}
	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return domain.AIStatus{}, domain.AIBackfillResult{}, err
	}
	cfg.EnrichPaused = paused
	if err := saveAIConfig(ctx, a.store, a.cipher, cfg, a.now().UTC()); err != nil {
		return domain.AIStatus{}, domain.AIBackfillResult{}, err
	}

	var backfill domain.AIBackfillResult
	if !paused && cfg.Enabled && cfg.EnrichEnabled && cfg.Primary.Configured() {
		backfill, err = a.enqueueBackfillWithConfig(ctx, cfg)
		if err != nil {
			return domain.AIStatus{}, domain.AIBackfillResult{}, err
		}
	}
	status, err := a.computeStatus(ctx)
	if err != nil {
		return domain.AIStatus{}, backfill, err
	}
	return status, backfill, nil
}

// OnAIEnrichResumed satisfies Backup's optional hook when PUT /api/v1/settings unpauses enrichment.
func (a *AI) OnAIEnrichResumed(ctx context.Context) error {
	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return err
	}
	if !cfg.Enabled || !cfg.EnrichEnabled || cfg.EnrichPaused || !cfg.Primary.Configured() {
		return nil
	}
	_, err = a.enqueueBackfillWithConfig(ctx, cfg)
	return err
}

// EnqueueBackfill scans all active items and queues deduplicated ai_enrich jobs for eligible
// non-private items whose cached (content_hash + prompt_version) is missing or stale (Web Session only).
func (a *AI) EnqueueBackfill(ctx context.Context, principal domain.Principal) (domain.AIBackfillResult, error) {
	if !principal.IsWebSession() {
		return domain.AIBackfillResult{}, domain.ErrForbidden
	}
	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return domain.AIBackfillResult{}, err
	}
	if !cfg.Enabled || !cfg.EnrichEnabled || !cfg.Primary.Configured() {
		return domain.AIBackfillResult{}, fmt.Errorf("%w: AI enrichment is not enabled or configured", domain.ErrConflict)
	}
	if cfg.EnrichPaused {
		return domain.AIBackfillResult{}, fmt.Errorf("%w: AI enrichment is paused; resume before backfilling", domain.ErrConflict)
	}
	return a.enqueueBackfillWithConfig(ctx, cfg)
}

func (a *AI) enqueueBackfillWithConfig(ctx context.Context, cfg domain.AIConfig) (domain.AIBackfillResult, error) {
	if a.jobs == nil || a.llm == nil {
		return domain.AIBackfillResult{}, fmt.Errorf("%w: AI worker service is unavailable", domain.ErrConflict)
	}
	folders, err := a.store.ListFolders(ctx)
	if err != nil {
		return domain.AIBackfillResult{}, err
	}
	privateSet := buildPrivateFolderSet(folders)

	items, err := a.store.ListActiveItemsForAIEnrich(ctx)
	if err != nil {
		return domain.AIBackfillResult{}, err
	}

	var res domain.AIBackfillResult
	for _, item := range items {
		res.Scanned++
		if isItemInPrivateFolder(item, privateSet) {
			res.SkippedPrivate++
			continue
		}
		if !IsEligibleForAutoEnrich(item) {
			res.SkippedIneligible++
			continue
		}
		expectedHash := ComputeEnrichCacheKey(item, cfg.PromptVersion)
		if item.AISummary != "" && item.ContentHash == expectedHash {
			res.SkippedCached++
			continue
		}
		_, created, err := a.jobs.EnqueueUnique(ctx, domain.JobKindAIEnrich, domain.AIEnrichPayload{
			ItemID: item.ID,
		}, aiEnrichJobMaxAttempts)
		if err != nil {
			return res, err
		}
		if created {
			res.Queued++
		}
	}
	return res, nil
}

// ScheduleItemEnrich enqueues a deduplicated background ai_enrich job when AI enrichment is
// enabled, unpaused, configured, and the item is eligible, non-private, and not yet cached.
func (a *AI) ScheduleItemEnrich(ctx context.Context, item domain.Item) (bool, error) {
	if a.jobs == nil || a.llm == nil || item.DeletedAt != nil {
		return false, nil
	}
	if !IsEligibleForAutoEnrich(item) {
		return false, nil
	}
	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return false, err
	}
	if !cfg.Enabled || !cfg.EnrichEnabled || cfg.EnrichPaused || !cfg.Primary.Configured() {
		return false, nil
	}
	if item.FolderID != nil && strings.TrimSpace(*item.FolderID) != "" {
		folders, err := a.store.ListFolders(ctx)
		if err != nil {
			return false, err
		}
		if isItemInPrivateFolder(item, buildPrivateFolderSet(folders)) {
			return false, nil
		}
	}
	expectedHash := ComputeEnrichCacheKey(item, cfg.PromptVersion)
	if item.AISummary != "" && item.ContentHash == expectedHash {
		return false, nil
	}
	_, created, err := a.jobs.EnqueueUnique(ctx, domain.JobKindAIEnrich, domain.AIEnrichPayload{
		ItemID: item.ID,
	}, aiEnrichJobMaxAttempts)
	return created, err
}

// ---------- Task 1: Real-time Save Recommendation (Raindrop Pro style) ----------

type llmRecommendOutput struct {
	FolderID     *string  `json:"folder_id"`
	FolderReason string   `json:"folder_reason"`
	TagIDs       []string `json:"tag_ids"`
}

// Recommend suggests an existing non-private Folder and 1-5 existing Formal Tags for a URL being saved.
// Strictly enforces zero-trust validation against DB Folders/Formal Tags and gracefully degrades
// (Available=false, nil error) whenever AI is disabled, unconfigured, private, or unreachable (A10).
func (a *AI) Recommend(ctx context.Context, principal domain.Principal, req domain.AIRecommendRequest) (domain.AIRecommendResult, error) {
	if !principal.CanWrite() {
		return domain.AIRecommendResult{}, domain.ErrForbidden
	}

	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		return domain.AIRecommendResult{}, fmt.Errorf("%w: url is required", domain.ErrInvalidInput)
	}
	normRes, err := a.norm.Normalize(rawURL)
	if err != nil {
		return domain.AIRecommendResult{}, fmt.Errorf("%w: %w", domain.ErrInvalidInput, err)
	}

	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return domain.AIRecommendResult{Available: false, Degraded: true, Reason: "config_error"}, nil
	}
	if !cfg.Enabled || !cfg.RecommendEnabled {
		return domain.AIRecommendResult{Available: false, Reason: "disabled"}, nil
	}
	if !cfg.Primary.Configured() || a.llm == nil {
		return domain.AIRecommendResult{Available: false, Reason: "not_configured"}, nil
	}

	folders, err := a.store.ListFolders(ctx)
	if err != nil {
		return domain.AIRecommendResult{}, err
	}
	privateSet := buildPrivateFolderSet(folders)

	// Never transmit URLs/titles being saved directly into a private folder (or its descendants).
	if req.FolderID != nil {
		fid := strings.TrimSpace(*req.FolderID)
		if fid != "" && privateSet[fid] {
			return domain.AIRecommendResult{
				Available: false,
				Reason:    "private_folder",
			}, nil
		}
	}

	folderPathByID := buildFolderPaths(folders)
	type candidateFolder struct {
		ID   string `json:"id"`
		Path string `json:"path"`
	}
	allowedFolders := make(map[string]domain.AIFolderSuggestion, len(folders))
	promptFolders := make([]candidateFolder, 0, min(len(folders), maxRecommendFolders))
	for _, f := range folders {
		if privateSet[f.ID] {
			continue
		}
		path := folderPathByID[f.ID]
		if path == "" {
			path = f.Name
		}
		allowedFolders[f.ID] = domain.AIFolderSuggestion{
			ID:   f.ID,
			Name: f.Name,
			Path: path,
		}
		if len(promptFolders) < maxRecommendFolders {
			promptFolders = append(promptFolders, candidateFolder{
				ID:   f.ID,
				Path: path,
			})
		}
	}

	tags, err := a.store.ListTags(ctx)
	if err != nil {
		return domain.AIRecommendResult{}, err
	}
	type candidateTag struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Aliases     []string `json:"aliases,omitempty"`
		Description string   `json:"description,omitempty"`
	}
	allowedFormalTags := make(map[string]domain.AITagSuggestion)
	promptTags := make([]candidateTag, 0, min(len(tags), maxRecommendFormalTags))
	for _, t := range tags {
		// Hard invariant (F-TAG-2 / §5): AI recommendations MUST ONLY pick from Formal Tags.
		if t.Status != domain.TagStatusFormal {
			continue
		}
		allowedFormalTags[t.ID] = domain.AITagSuggestion{
			ID:   t.ID,
			Name: t.Name,
		}
		if len(promptTags) < maxRecommendFormalTags {
			var aliasHints []string
			if len(t.Aliases) > 0 {
				capAliases := min(len(t.Aliases), 6)
				aliasHints = make([]string, 0, capAliases)
				for _, a := range t.Aliases[:capAliases] {
					if trimmed := truncateRunes(strings.TrimSpace(a), 40); trimmed != "" {
						aliasHints = append(aliasHints, trimmed)
					}
				}
			}
			promptTags = append(promptTags, candidateTag{
				ID:          t.ID,
				Name:        t.Name,
				Aliases:     aliasHints,
				Description: truncateRunes(strings.TrimSpace(t.Description), 80),
			})
		}
	}

	if len(promptFolders) == 0 && len(promptTags) == 0 {
		return domain.AIRecommendResult{
			Available: true,
			Tags:      []domain.AITagSuggestion{},
		}, nil
	}

	platform := strings.TrimSpace(req.Platform)
	if platform == "" {
		platform = normRes.Platform
	}
	kind := req.Kind
	if !kind.Valid() {
		kind = normRes.Kind
	}

	userPayload, err := json.Marshal(map[string]any{
		"item": map[string]any{
			"url":         normRes.NormalizedURL,
			"platform":    platform,
			"kind":        string(kind),
			"title":       truncateRunes(strings.TrimSpace(req.Title), 256),
			"description": truncateRunes(strings.TrimSpace(req.Description), 800),
		},
		"folders":     promptFolders,
		"formal_tags": promptTags,
	})
	if err != nil {
		return domain.AIRecommendResult{Available: false, Degraded: true, Reason: "encode_error"}, nil
	}

	temp := 0.1
	llmReq := domain.LLMRequest{
		Messages: []domain.LLMMessage{
			{
				Role: "system",
				Content: `You are MarkHub's lightweight bookmark classifier.
Given a target bookmark URL/title/description, a list of existing folders, and a list of existing FORMAL tags:
1. Pick at most ONE best matching folder_id from "folders", or null if no folder fits clearly (Inbox).
2. Pick between 1 and 5 relevant tag_ids strictly from "formal_tags" (or [] if none match).
3. NEVER invent IDs or names outside the provided lists.
4. Return strict JSON: {"folder_id": "fld_..." | null, "folder_reason": "简短中文理由(<=30字)", "tag_ids": ["tag_..."]}.`,
			},
			{
				Role:    "user",
				Content: string(userPayload),
			},
		},
		JSONSchema: &domain.LLMJSONSchema{
			Name:   "markhub_save_recommendation",
			Strict: true,
			Schema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"folder_id", "folder_reason", "tag_ids"},
				"properties": map[string]any{
					"folder_id": map[string]any{
						"type": []string{"string", "null"},
					},
					"folder_reason": map[string]any{
						"type": "string",
					},
					"tag_ids": map[string]any{
						"type":     "array",
						"maxItems": domain.MaxAIRecommendedTags,
						"items": map[string]any{
							"type": "string",
						},
					},
				},
			},
		},
		MaxTokens:   300,
		Temperature: &temp,
	}

	callCtx, cancel := context.WithTimeout(ctx, aiRecommendTimeout)
	defer cancel()

	resp, err := a.llm.CompleteJSON(callCtx, cfg.Primary, cfg.Fallback, llmReq)
	if err != nil {
		return domain.AIRecommendResult{
			Available: false,
			Degraded:  true,
			Reason:    "upstream_unavailable",
		}, nil
	}

	var parsed llmRecommendOutput
	if err := json.Unmarshal([]byte(resp.Content), &parsed); err != nil {
		return domain.AIRecommendResult{
			Available: false,
			Degraded:  true,
			Reason:    "invalid_response",
		}, nil
	}

	// Zero-trust post-validation: every returned folder_id and tag_id MUST exist in the allowed sets.
	var folderSuggestion *domain.AIFolderSuggestion
	if parsed.FolderID != nil {
		fid := strings.TrimSpace(*parsed.FolderID)
		if validFolder, ok := allowedFolders[fid]; ok {
			validFolder.Reason = truncateRunes(strings.TrimSpace(parsed.FolderReason), maxReasonRunes)
			folderSuggestion = &validFolder
		}
	}

	seenTags := make(map[string]struct{}, len(parsed.TagIDs))
	tagSuggestions := make([]domain.AITagSuggestion, 0, min(len(parsed.TagIDs), domain.MaxAIRecommendedTags))
	for _, rawID := range parsed.TagIDs {
		tid := strings.TrimSpace(rawID)
		if tid == "" {
			continue
		}
		if _, dup := seenTags[tid]; dup {
			continue
		}
		validTag, ok := allowedFormalTags[tid]
		if !ok {
			continue
		}
		seenTags[tid] = struct{}{}
		tagSuggestions = append(tagSuggestions, validTag)
		if len(tagSuggestions) >= domain.MaxAIRecommendedTags {
			break
		}
	}

	return domain.AIRecommendResult{
		Available:    true,
		ProviderUsed: resp.ProviderUsed,
		ModelUsed:    resp.ModelUsed,
		Folder:       folderSuggestion,
		Tags:         tagSuggestions,
	}, nil
}

// ---------- Task 2: Background Chinese Purpose Summary + Keywords Enrichment ----------

type llmEnrichOutput struct {
	SummaryZH string   `json:"summary_zh"`
	Keywords  []string `json:"keywords"`
}

// EnrichItemNow generates (or refreshes when force=true) the Chinese purpose summary and retrieval
// keywords for a single non-private Item synchronously, updating items_search and items_fts.
func (a *AI) EnrichItemNow(ctx context.Context, principal domain.Principal, itemID string, force bool) (domain.AIEnrichResult, domain.Item, error) {
	if !principal.CanWrite() {
		return domain.AIEnrichResult{}, domain.Item{}, domain.ErrForbidden
	}
	id := strings.TrimSpace(itemID)
	if id == "" {
		return domain.AIEnrichResult{}, domain.Item{}, fmt.Errorf("%w: item_id is required", domain.ErrInvalidInput)
	}
	item, err := a.store.GetItemByID(ctx, id)
	if err != nil {
		return domain.AIEnrichResult{}, domain.Item{}, err
	}
	if item.DeletedAt != nil {
		return domain.AIEnrichResult{}, domain.Item{}, fmt.Errorf("%w: cannot enrich trashed item", domain.ErrConflict)
	}

	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return domain.AIEnrichResult{}, domain.Item{}, err
	}
	if !cfg.Enabled || !cfg.Primary.Configured() || a.llm == nil {
		return domain.AIEnrichResult{
			ItemID: item.ID,
			Status: "skipped_disabled",
		}, item, nil
	}

	res, err := a.enrichItemWithConfig(ctx, cfg, item, force)
	if err != nil {
		return domain.AIEnrichResult{}, domain.Item{}, err
	}
	refreshed, err := a.store.GetItemByID(ctx, item.ID)
	if err != nil {
		return res, item, err
	}
	return res, refreshed, nil
}

// ProcessEnrichJob is the worker handler for domain.JobKindAIEnrich jobs.
func (a *AI) ProcessEnrichJob(ctx context.Context, job domain.Job) (string, error) {
	var payload domain.AIEnrichPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return "", fmt.Errorf("%w: decode ai_enrich payload: %w", domain.ErrPermanent, err)
	}
	itemID := strings.TrimSpace(payload.ItemID)
	if itemID == "" {
		return "", fmt.Errorf("%w: ai_enrich item_id is required", domain.ErrPermanent)
	}

	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return "", fmt.Errorf("%w: load ai config: %w", domain.ErrPermanent, err)
	}
	if !cfg.Enabled || !cfg.EnrichEnabled || !cfg.Primary.Configured() || a.llm == nil {
		return marshalEnrichResult(domain.AIEnrichResult{
			ItemID: itemID,
			Status: "skipped_disabled",
		})
	}
	if cfg.EnrichPaused && !payload.Force {
		return marshalEnrichResult(domain.AIEnrichResult{
			ItemID: itemID,
			Status: "skipped_paused",
		})
	}

	item, err := a.store.GetItemByID(ctx, itemID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return marshalEnrichResult(domain.AIEnrichResult{
				ItemID: itemID,
				Status: "skipped_not_found",
			})
		}
		return "", err
	}
	if item.DeletedAt != nil {
		return marshalEnrichResult(domain.AIEnrichResult{
			ItemID: item.ID,
			Status: "skipped_not_found",
		})
	}

	res, err := a.enrichItemWithConfig(ctx, cfg, item, payload.Force)
	if err != nil {
		return "", err
	}
	return marshalEnrichResult(res)
}

func (a *AI) enrichItemWithConfig(ctx context.Context, cfg domain.AIConfig, item domain.Item, force bool) (domain.AIEnrichResult, error) {
	// Hard privacy boundary: items inside a private folder or any descendant are NEVER sent to third-party AI.
	if item.FolderID != nil && strings.TrimSpace(*item.FolderID) != "" {
		folders, err := a.store.ListFolders(ctx)
		if err != nil {
			return domain.AIEnrichResult{}, err
		}
		if isItemInPrivateFolder(item, buildPrivateFolderSet(folders)) {
			return domain.AIEnrichResult{
				ItemID: item.ID,
				Status: "skipped_private",
			}, nil
		}
	}

	if !force && !IsEligibleForAutoEnrich(item) {
		return domain.AIEnrichResult{
			ItemID: item.ID,
			Status: "skipped_ineligible",
		}, nil
	}

	cacheHash := ComputeEnrichCacheKey(item, cfg.PromptVersion)
	if !force && item.AISummary != "" && item.ContentHash == cacheHash {
		return domain.AIEnrichResult{
			ItemID:      item.ID,
			Status:      "cached",
			AISummary:   item.AISummary,
			Keywords:    item.Keywords,
			ContentHash: item.ContentHash,
		}, nil
	}

	meta := domain.ExtractSearchableMeta(item.MetaJSON)
	promptDoc := map[string]any{
		"url":            item.URL,
		"platform":       item.Platform,
		"kind":           string(item.Kind),
		"title":          truncateRunes(strings.TrimSpace(item.Title), 256),
		"original_title": truncateRunes(strings.TrimSpace(item.OriginalTitle), 256),
		"author":         truncateRunes(meta.Author, 128),
		"description":    truncateRunes(meta.Description, maxEnrichDescRunes),
		"extra":          truncateRunes(meta.Extra, 512),
		"readme":         truncateRunes(meta.Readme, maxEnrichReadmeRunes),
	}
	userPayload, err := json.Marshal(promptDoc)
	if err != nil {
		return domain.AIEnrichResult{}, fmt.Errorf("%w: encode enrich payload: %w", domain.ErrPermanent, err)
	}

	temp := 0.2
	llmReq := domain.LLMRequest{
		Messages: []domain.LLMMessage{
			{
				Role: "system",
				Content: `You are MarkHub's Chinese bookmark retrieval assistant.
Given a bookmark's URL, title, platform metadata, and optional truncated README:
1. Write ONE concise, concrete Simplified Chinese purpose summary ("summary_zh", 20-90 Chinese chars) explaining WHAT this tool/repo/page is used for and what problem it solves (so the owner can recall it later by describing its purpose in Chinese).
2. Extract 3-8 high-signal search "keywords" (mix of Chinese purpose terms and key technical/English terms/synonyms that aid recall). These are retrieval keywords, NOT taxonomy tags.
3. Return strict JSON: {"summary_zh": "...", "keywords": ["...", "..."]}.`,
			},
			{
				Role:    "user",
				Content: string(userPayload),
			},
		},
		JSONSchema: &domain.LLMJSONSchema{
			Name:   "markhub_item_enrichment",
			Strict: true,
			Schema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"summary_zh", "keywords"},
				"properties": map[string]any{
					"summary_zh": map[string]any{
						"type": "string",
					},
					"keywords": map[string]any{
						"type":     "array",
						"maxItems": maxAIKeywordsCount,
						"items": map[string]any{
							"type": "string",
						},
					},
				},
			},
		},
		MaxTokens:   320,
		Temperature: &temp,
	}

	callCtx, cancel := context.WithTimeout(ctx, aiEnrichTimeout)
	defer cancel()

	resp, err := a.llm.CompleteJSON(callCtx, cfg.Primary, cfg.Fallback, llmReq)
	if err != nil {
		return domain.AIEnrichResult{}, err
	}

	var parsed llmEnrichOutput
	if err := json.Unmarshal([]byte(resp.Content), &parsed); err != nil {
		return domain.AIEnrichResult{}, fmt.Errorf("parse ai enrichment JSON: %w", err)
	}

	summary := truncateRunes(collapseWhitespace(parsed.SummaryZH), maxAISummaryRunes)
	if summary == "" {
		return domain.AIEnrichResult{}, errors.New("ai enrichment returned empty summary_zh")
	}

	mergedKeywords := mergeKeywords(item.Keywords, parsed.Keywords)
	if err := a.store.UpdateItemAIEnrichment(ctx, item.ID, summary, mergedKeywords, cacheHash, a.now().UTC()); err != nil {
		return domain.AIEnrichResult{}, err
	}

	return domain.AIEnrichResult{
		ItemID:       item.ID,
		Status:       "enriched",
		AISummary:    summary,
		Keywords:     mergedKeywords,
		ContentHash:  cacheHash,
		ProviderUsed: resp.ProviderUsed,
		ModelUsed:    resp.ModelUsed,
	}, nil
}

// ---------- Connection Test (Web Session only) ----------

// TestAIConnectionInput selects which slot ("primary", "fallback", or "auto") to test
// and optionally overlays unsaved draft provider settings from the Web UI.
type TestAIConnectionInput struct {
	Slot     string // "primary" | "fallback" | "auto"
	Primary  *UpdateAIProviderInput
	Fallback *UpdateAIProviderInput
}

// TestConnection performs a minimal structured-JSON probe against the configured AI endpoint(s).
func (a *AI) TestConnection(ctx context.Context, principal domain.Principal, in TestAIConnectionInput) (domain.AITestConnectionResult, error) {
	if !principal.IsWebSession() {
		return domain.AITestConnectionResult{}, domain.ErrForbidden
	}
	if a.llm == nil {
		return domain.AITestConnectionResult{}, fmt.Errorf("%w: AI client is unavailable", domain.ErrConflict)
	}

	slot := strings.ToLower(strings.TrimSpace(in.Slot))
	if slot == "" {
		slot = "auto"
	}
	switch slot {
	case "primary", "fallback", "auto":
	default:
		return domain.AITestConnectionResult{}, fmt.Errorf("%w: slot must be primary, fallback, or auto", domain.ErrInvalidInput)
	}

	cfg, err := loadAIConfig(ctx, a.store, a.cipher)
	if err != nil {
		return domain.AITestConnectionResult{}, err
	}
	if in.Primary != nil {
		merged, err := mergeAIProvider(cfg.Primary, *in.Primary, "primary")
		if err != nil {
			return domain.AITestConnectionResult{}, err
		}
		cfg.Primary = merged
	}
	if in.Fallback != nil {
		merged, err := mergeAIProvider(cfg.Fallback, *in.Fallback, "fallback")
		if err != nil {
			return domain.AITestConnectionResult{}, err
		}
		cfg.Fallback = merged
	}

	temp := 0.0
	probeReq := domain.LLMRequest{
		Messages: []domain.LLMMessage{
			{Role: "system", Content: `Return strict JSON: {"ok": true}.`},
			{Role: "user", Content: "ping"},
		},
		JSONSchema: &domain.LLMJSONSchema{
			Name:   "markhub_ping",
			Strict: true,
			Schema: map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"ok"},
				"properties": map[string]any{
					"ok": map[string]any{"type": "boolean"},
				},
			},
		},
		MaxTokens:   32,
		Temperature: &temp,
	}

	callCtx, cancel := context.WithTimeout(ctx, aiTestTimeout)
	defer cancel()

	started := time.Now()
	var (
		resp    domain.LLMResponse
		callErr error
	)
	switch slot {
	case "primary":
		resp, callErr = a.llm.CompleteSingle(callCtx, "primary", cfg.Primary, probeReq)
	case "fallback":
		resp, callErr = a.llm.CompleteSingle(callCtx, "fallback", cfg.Fallback, probeReq)
	default:
		resp, callErr = a.llm.CompleteJSON(callCtx, cfg.Primary, cfg.Fallback, probeReq)
	}
	elapsed := time.Since(started).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}

	if callErr != nil {
		return domain.AITestConnectionResult{
			OK:        false,
			Slot:      slot,
			LatencyMS: elapsed,
			Error:     callErr.Error(),
		}, nil
	}

	return domain.AITestConnectionResult{
		OK:           true,
		Slot:         slot,
		ProviderUsed: resp.ProviderUsed,
		ModelUsed:    resp.ModelUsed,
		LatencyMS:    elapsed,
	}, nil
}

// ---------- Eligibility, Privacy, Cache Key & Keyword Utilities ----------

// IsEligibleForAutoEnrich reports whether an Item qualifies for automatic background Chinese
// purpose summary generation (GitHub repositories with README/metadata, or foreign-language pages).
func IsEligibleForAutoEnrich(item domain.Item) bool {
	if item.DeletedAt != nil {
		return false
	}
	if item.Kind == domain.KindRepo || strings.EqualFold(item.Platform, "github") {
		return true
	}

	meta := domain.ExtractSearchableMeta(item.MetaJSON)
	sample := strings.TrimSpace(item.Title + " " + meta.Description)
	if sample == "" {
		sample = strings.TrimSpace(item.OriginalTitle + " " + meta.Readme)
	}

	var hanCount, nonHanLetters int
	for _, r := range sample {
		if unicode.Is(unicode.Han, r) {
			hanCount++
		} else if unicode.IsLetter(r) {
			nonHanLetters++
		}
	}

	// Non-Chinese / foreign-language pages lack Chinese wording and benefit most from a Chinese purpose summary.
	if hanCount < 4 {
		return nonHanLetters > 0 || strings.TrimSpace(item.Title) != ""
	}
	// Pages with a substantial English README and very little Chinese metadata also qualify.
	if meta.Readme != "" && hanCount < 8 {
		return true
	}
	return false
}

// ComputeEnrichCacheKey computes a deterministic hash over the item's source content and prompt version.
// Personal edits (folder, tags, note) do not invalidate the enrichment cache.
func ComputeEnrichCacheKey(item domain.Item, promptVersion string) string {
	pv := strings.TrimSpace(promptVersion)
	if pv == "" {
		pv = domain.DefaultAIPromptVersion
	}
	meta := domain.ExtractSearchableMeta(item.MetaJSON)
	h := sha256.New()
	writePart := func(label, val string) {
		_, _ = h.Write([]byte(label))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(val))
		_, _ = h.Write([]byte{0})
	}
	writePart("pv", pv)
	writePart("url", strings.TrimSpace(item.URL))
	writePart("platform", strings.TrimSpace(item.Platform))
	writePart("kind", string(item.Kind))
	writePart("title", strings.TrimSpace(item.Title))
	writePart("orig_title", strings.TrimSpace(item.OriginalTitle))
	writePart("author", meta.Author)
	writePart("desc", truncateRunes(meta.Description, maxEnrichDescRunes))
	writePart("extra", truncateRunes(meta.Extra, 512))
	writePart("readme", truncateRunes(meta.Readme, maxEnrichReadmeRunes))

	digest := hex.EncodeToString(h.Sum(nil))
	return "ai:" + pv + ":" + digest[:32]
}

// buildPrivateFolderSet marks every folder whose IsPrivate flag is true OR that descends from a private folder.
func buildPrivateFolderSet(folders []domain.Folder) map[string]bool {
	byID := make(map[string]domain.Folder, len(folders))
	for _, f := range folders {
		byID[f.ID] = f
	}
	privateSet := make(map[string]bool)
	for _, f := range folders {
		cur := f
		seen := make(map[string]struct{}, 8)
		for {
			if cur.IsPrivate {
				privateSet[f.ID] = true
				break
			}
			if cur.ParentID == nil || *cur.ParentID == "" {
				break
			}
			if _, loop := seen[cur.ID]; loop {
				break
			}
			seen[cur.ID] = struct{}{}
			parent, ok := byID[*cur.ParentID]
			if !ok {
				break
			}
			cur = parent
		}
	}
	return privateSet
}

func isItemInPrivateFolder(item domain.Item, privateSet map[string]bool) bool {
	if item.FolderID == nil {
		return false
	}
	fid := strings.TrimSpace(*item.FolderID)
	return fid != "" && privateSet[fid]
}

// mergeKeywords preserves existing platform topics/keywords and appends new deduplicated AI retrieval keywords.
func mergeKeywords(existing string, incoming []string) string {
	seen := make(map[string]struct{})
	out := make([]string, 0, maxAIKeywordsCount+8)

	addToken := func(raw string) {
		tok := truncateRunes(collapseWhitespace(raw), maxAIKeywordRunes)
		if tok == "" {
			return
		}
		key := strings.ToLower(tok)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, tok)
	}

	if strings.TrimSpace(existing) != "" {
		for _, part := range splitKeywordList(existing) {
			addToken(part)
		}
	}

	addedAI := 0
	for _, raw := range incoming {
		for _, part := range splitKeywordList(raw) {
			if addedAI >= maxAIKeywordsCount {
				break
			}
			before := len(out)
			addToken(part)
			if len(out) > before {
				addedAI++
			}
		}
	}

	return strings.Join(out, ", ")
}

func splitKeywordList(raw string) []string {
	replacer := strings.NewReplacer("，", ",", "、", ",", ";", ",", "；", ",", "\n", ",")
	parts := strings.Split(replacer.Replace(raw), ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func marshalEnrichResult(res domain.AIEnrichResult) (string, error) {
	b, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
