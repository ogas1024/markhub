package core_test

import (
	"context"
	"encoding/json"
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
	"github.com/ogas1024/markhub/internal/worker"
)

type fakeLLMCall struct {
	Slot     string
	Primary  domain.AIProviderConfig
	Fallback domain.AIProviderConfig
	Req      domain.LLMRequest
}

func webAdmin() domain.Principal {
	return domain.Principal{Method: domain.AuthMethodSession, Actor: "admin", UserID: "usr_admin"}
}

func rwToken() domain.Principal {
	return domain.Principal{Method: domain.AuthMethodToken, Actor: "zen-ext", TokenID: "tok_rw", TokenScope: domain.ScopeReadWrite}
}

func roToken() domain.Principal {
	return domain.Principal{Method: domain.AuthMethodToken, Actor: "agent-ro", TokenID: "tok_ro", TokenScope: domain.ScopeReadOnly}
}

type fakeLLMClient struct {
	mu           sync.Mutex
	calls        []fakeLLMCall
	completeFunc func(ctx context.Context, primary, fallback domain.AIProviderConfig, req domain.LLMRequest) (domain.LLMResponse, error)
	singleFunc   func(ctx context.Context, slot string, provider domain.AIProviderConfig, req domain.LLMRequest) (domain.LLMResponse, error)
}

func (f *fakeLLMClient) CompleteJSON(ctx context.Context, primary, fallback domain.AIProviderConfig, req domain.LLMRequest) (domain.LLMResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeLLMCall{Slot: "auto", Primary: primary, Fallback: fallback, Req: req})
	fn := f.completeFunc
	f.mu.Unlock()
	if fn == nil {
		return domain.LLMResponse{}, errors.New("fake LLM unavailable")
	}
	return fn(ctx, primary, fallback, req)
}

func (f *fakeLLMClient) CompleteSingle(ctx context.Context, slot string, provider domain.AIProviderConfig, req domain.LLMRequest) (domain.LLMResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeLLMCall{Slot: slot, Primary: provider, Req: req})
	fn := f.singleFunc
	f.mu.Unlock()
	if fn == nil {
		return domain.LLMResponse{Content: `{"ok":true}`, ProviderUsed: slot, ModelUsed: provider.Model}, nil
	}
	return fn(ctx, slot, provider, req)
}

func (f *fakeLLMClient) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeLLMClient) lastCall() fakeLLMCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

type aiTestEnv struct {
	st     *store.Store
	box    *crypto.SecretBox
	llm    *fakeLLMClient
	runner *worker.Runner
	ai     *core.AI
	lib    *core.Library
	backup *core.Backup
	now    time.Time
}

func newAITestEnv(t *testing.T) *aiTestEnv {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "ai_test.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, err := crypto.GenerateKeyHex()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	key, err := crypto.ParseKey(keyHex)
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	box, err := crypto.NewSecretBox(key)
	if err != nil {
		t.Fatalf("new secret box: %v", err)
	}

	env := &aiTestEnv{
		st:  st,
		box: box,
		llm: &fakeLLMClient{},
		now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC),
	}
	clock := func() time.Time { return env.now }

	env.runner = worker.New(st, worker.Options{Now: clock})
	norm := urlnorm.MustDefault()
	env.ai = core.NewAI(st, core.AIOptions{
		Now:        clock,
		Normalizer: norm,
		Cipher:     box,
		LLM:        env.llm,
		Jobs:       env.runner,
	})
	env.lib = core.NewLibrary(st, core.LibraryOptions{
		Now:        clock,
		Normalizer: norm,
		Jobs:       env.runner,
		AIEnrich:   env.ai,
	})
	env.backup = core.NewBackup(st, core.BackupOptions{
		Now:       clock,
		Cipher:    box,
		Jobs:      env.runner,
		Scheduler: env.runner,
		AIResumer: env.ai,
	})
	env.runner.Register(domain.JobKindAIEnrich, env.ai.ProcessEnrichJob)
	return env
}

func (e *aiTestEnv) enableAI(t *testing.T, withFallback bool) {
	t.Helper()
	enabled := true
	rec := true
	enrich := true
	base := "https://api.example.com/v1"
	model := "gpt-4o-mini"
	apiKey := "sk-primary-secret-12345"

	in := core.UpdateAISettingsInput{
		Enabled:          &enabled,
		RecommendEnabled: &rec,
		EnrichEnabled:    &enrich,
		Primary: &core.UpdateAIProviderInput{
			BaseURL: &base,
			Model:   &model,
			APIKey:  &apiKey,
		},
	}
	if withFallback {
		fbBase := "https://fallback.example.com/v1"
		fbModel := "deepseek-chat"
		fbKey := "sk-fallback-secret-67890"
		in.Fallback = &core.UpdateAIProviderInput{
			BaseURL: &fbBase,
			Model:   &fbModel,
			APIKey:  &fbKey,
		}
	}
	if _, err := e.backup.UpdateSettings(context.Background(), webAdmin(), core.UpdateSettingsInput{AI: &in}); err != nil {
		t.Fatalf("enable AI settings: %v", err)
	}
}

func (e *aiTestEnv) drainJobs(t *testing.T) int {
	t.Helper()
	count := 0
	for {
		processed, err := e.runner.ProcessOne(context.Background())
		if err != nil {
			t.Fatalf("ProcessOne: %v", err)
		}
		if !processed {
			return count
		}
		count++
	}
}

func TestAI_SettingsEncryptionMaskingAndSecretExclusion(t *testing.T) {
	ctx := context.Background()
	env := newAITestEnv(t)

	// Reject enabling AI without primary credentials.
	enabled := true
	if _, err := env.backup.UpdateSettings(ctx, webAdmin(), core.UpdateSettingsInput{
		AI: &core.UpdateAISettingsInput{Enabled: &enabled},
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when enabling AI without primary config, got %v", err)
	}

	// Non-web-session token is forbidden from settings.
	if _, err := env.backup.GetSettings(ctx, rwToken()); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for rw token on GetSettings, got %v", err)
	}

	// Save primary + fallback encrypted at rest.
	env.enableAI(t, true)

	// Verify raw SQLite value does NOT contain plaintext API keys.
	rawVal, _, found, err := env.st.GetAppSettingRaw(ctx, "ai_config_enc")
	if err != nil || !found {
		t.Fatalf("expected ai_config_enc in app_settings: found=%v err=%v", found, err)
	}
	if strings.Contains(rawVal, "sk-primary-secret") || strings.Contains(rawVal, "sk-fallback-secret") {
		t.Fatalf("AI API keys must be AES-256-GCM encrypted at rest, found plaintext in %s", rawVal)
	}

	// GET settings returns masked booleans, never plaintext secrets.
	settings, err := env.backup.GetSettings(ctx, webAdmin())
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if !settings.AI.Enabled || !settings.AI.Configured || !settings.AI.Primary.APIKeySet || !settings.AI.Fallback.APIKeySet {
		t.Fatalf("unexpected masked AI settings: %+v", settings.AI)
	}

	// Full JSON export must strictly exclude AI credentials.
	art, err := env.backup.ExportFull(ctx, webAdmin(), "json")
	if err != nil {
		t.Fatalf("ExportFull: %v", err)
	}
	if strings.Contains(string(art.Data), "sk-primary-secret") || strings.Contains(string(art.Data), "ai_config_enc") {
		t.Fatalf("full export leaked AI secrets or config")
	}

	// Omitting api_key preserves stored secret; clear_api_key wipes fallback secret.
	newModel := "gpt-4.1-mini"
	emptyStr := ""
	updated, err := env.backup.UpdateSettings(ctx, webAdmin(), core.UpdateSettingsInput{
		AI: &core.UpdateAISettingsInput{
			Primary: &core.UpdateAIProviderInput{Model: &newModel},
			Fallback: &core.UpdateAIProviderInput{
				BaseURL:     &emptyStr,
				Model:       &emptyStr,
				ClearAPIKey: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("update AI settings: %v", err)
	}
	if updated.AI.Primary.Model != "gpt-4.1-mini" || !updated.AI.Primary.APIKeySet {
		t.Fatalf("expected primary key preserved and model updated: %+v", updated.AI.Primary)
	}
	if updated.AI.Fallback.APIKeySet || updated.AI.Fallback.BaseURL != "" {
		t.Fatalf("expected fallback cleared: %+v", updated.AI.Fallback)
	}
}

func TestAI_RecommendZeroTrustFormalOnlyAndPrivacy(t *testing.T) {
	ctx := context.Background()
	env := newAITestEnv(t)
	env.enableAI(t, true)

	// Folders: 2 public, 1 private parent + 1 child inheriting privacy.
	pubParent, err := env.lib.CreateFolder(ctx, webAdmin(), core.CreateFolderInput{Name: "技术"})
	if err != nil {
		t.Fatalf("create pubParent: %v", err)
	}
	pubChild, err := env.lib.CreateFolder(ctx, webAdmin(), core.CreateFolderInput{ParentID: &pubParent.ID, Name: "家庭网络"})
	if err != nil {
		t.Fatalf("create pubChild: %v", err)
	}
	privParent, err := env.lib.CreateFolder(ctx, webAdmin(), core.CreateFolderInput{Name: "私人财务", IsPrivate: true})
	if err != nil {
		t.Fatalf("create privParent: %v", err)
	}
	privChild, err := env.lib.CreateFolder(ctx, webAdmin(), core.CreateFolderInput{ParentID: &privParent.ID, Name: "银行账单"})
	if err != nil {
		t.Fatalf("create privChild: %v", err)
	}

	// Tags: 6 formal tags + 1 draft tag.
	formalIDs := make([]string, 0, 6)
	for _, spec := range []struct{ name, alias string }{
		{"tech/soft-router", "软路由"},
		{"tech/networking", "网络"},
		{"format/tutorial", "教程"},
		{"tool/self-hosted", "自托管"},
		{"os/linux", "Linux"},
		{"tech/vpn", "VPN"},
	} {
		tg, err := env.lib.CreateTag(ctx, webAdmin(), core.CreateTagInput{
			Name:    spec.name,
			Aliases: []string{spec.alias},
			Status:  domain.TagStatusFormal,
		})
		if err != nil {
			t.Fatalf("create formal tag %s: %v", spec.name, err)
		}
		formalIDs = append(formalIDs, tg.ID)
	}
	draftTag, err := env.lib.CreateTag(ctx, webAdmin(), core.CreateTagInput{
		Name:   "temp-draft-secret",
		Status: domain.TagStatusDraft,
	})
	if err != nil {
		t.Fatalf("create draft tag: %v", err)
	}

	// 1) If target FolderID is inside a private subtree, NEVER call external AI.
	res, err := env.ai.Recommend(ctx, webAdmin(), domain.AIRecommendRequest{
		URL:      "https://bank.example.com/statement",
		Title:    "My Private Bank Statement",
		FolderID: &privChild.ID,
	})
	if err != nil {
		t.Fatalf("Recommend on private folder returned error: %v", err)
	}
	if res.Available || res.Reason != "private_folder" {
		t.Fatalf("expected private_folder skip, got %+v", res)
	}
	if env.llm.callCount() != 0 {
		t.Fatalf("expected 0 LLM calls for private folder target, got %d", env.llm.callCount())
	}

	// 2) Zero-trust response filtering: LLM attempts to return a private folder, a draft tag, a bogus ID, duplicates, and >5 formal tags.
	env.llm.completeFunc = func(_ context.Context, _, _ domain.AIProviderConfig, _ domain.LLMRequest) (domain.LLMResponse, error) {
		payload, _ := json.Marshal(map[string]any{
			"folder_id":     privChild.ID, // Private folder -> MUST be rejected!
			"folder_reason": "should be dropped",
			"tag_ids": []string{
				draftTag.ID,     // Draft tag -> MUST be rejected!
				"tag_hallucina", // Non-existent -> MUST be rejected!
				formalIDs[0],
				formalIDs[0], // Duplicate -> deduped
				formalIDs[1],
				formalIDs[2],
				formalIDs[3],
				formalIDs[4],
				formalIDs[5], // 6th formal tag -> capped at 5!
			},
		})
		return domain.LLMResponse{Content: string(payload), ProviderUsed: "primary", ModelUsed: "gpt-4o-mini"}, nil
	}

	res, err = env.ai.Recommend(ctx, rwToken(), domain.AIRecommendRequest{
		URL:   "https://github.com/openwrt/openwrt",
		Title: "OpenWrt Linux Router Firmware",
	})
	if err != nil {
		t.Fatalf("Recommend failed: %v", err)
	}
	if !res.Available || res.ProviderUsed != "primary" {
		t.Fatalf("expected available primary result, got %+v", res)
	}
	if res.Folder != nil {
		t.Fatalf("private folder recommendation must be rejected by zero-trust validation, got %+v", res.Folder)
	}
	if len(res.Tags) != domain.MaxAIRecommendedTags {
		t.Fatalf("expected capped 5 formal tags, got %d: %+v", len(res.Tags), res.Tags)
	}
	for _, tg := range res.Tags {
		if tg.ID == draftTag.ID || tg.ID == "tag_hallucina" {
			t.Fatalf("invalid tag leaked through zero-trust filter: %+v", tg)
		}
	}

	// Verify prompt NEVER leaked private folder names/IDs or draft tag names/IDs.
	promptBody := env.llm.lastCall().Req.Messages[1].Content
	for _, forbidden := range []string{privParent.ID, privParent.Name, privChild.ID, privChild.Name, draftTag.ID, draftTag.Name} {
		if strings.Contains(promptBody, forbidden) {
			t.Fatalf("LLM prompt leaked forbidden private/draft value %q", forbidden)
		}
	}
	if !strings.Contains(promptBody, "软路由") {
		t.Fatalf("expected formal tag alias hint in prompt, got %s", promptBody)
	}
	if !strings.Contains(promptBody, pubChild.ID) {
		t.Fatalf("expected public folder %s in prompt", pubChild.ID)
	}

	// 3) Valid non-private folder recommendation succeeds cleanly.
	env.llm.completeFunc = func(_ context.Context, _, _ domain.AIProviderConfig, _ domain.LLMRequest) (domain.LLMResponse, error) {
		payload, _ := json.Marshal(map[string]any{
			"folder_id":     pubChild.ID,
			"folder_reason": "开源软路由固件，归属家庭网络目录",
			"tag_ids":       []string{formalIDs[0], formalIDs[1]},
		})
		return domain.LLMResponse{Content: string(payload), ProviderUsed: "fallback", ModelUsed: "deepseek-chat"}, nil
	}
	res, err = env.ai.Recommend(ctx, webAdmin(), domain.AIRecommendRequest{
		URL:   "https://github.com/openwrt/openwrt",
		Title: "OpenWrt",
	})
	if err != nil {
		t.Fatalf("Recommend valid folder failed: %v", err)
	}
	if res.Folder == nil || res.Folder.ID != pubChild.ID || res.Folder.Path != "技术/家庭网络" {
		t.Fatalf("unexpected folder suggestion: %+v", res.Folder)
	}
	if res.ProviderUsed != "fallback" || len(res.Tags) != 2 {
		t.Fatalf("unexpected fallback recommend result: %+v", res)
	}

	// 4) Read-only token cannot invoke Recommend.
	if _, err := env.ai.Recommend(ctx, roToken(), domain.AIRecommendRequest{URL: "https://example.com"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for ro token on Recommend, got %v", err)
	}
}

func TestAI_BackgroundEnrichmentCachingPauseResumeAndPrivacy(t *testing.T) {
	ctx := context.Background()
	env := newAITestEnv(t)
	env.enableAI(t, false)

	privParent, err := env.lib.CreateFolder(ctx, webAdmin(), core.CreateFolderInput{Name: "隐私资料", IsPrivate: true})
	if err != nil {
		t.Fatalf("create privParent: %v", err)
	}
	privSub, err := env.lib.CreateFolder(ctx, webAdmin(), core.CreateFolderInput{ParentID: &privParent.ID, Name: "私密子目录"})
	if err != nil {
		t.Fatalf("create privSub: %v", err)
	}

	env.llm.completeFunc = func(_ context.Context, _, _ domain.AIProviderConfig, _ domain.LLMRequest) (domain.LLMResponse, error) {
		return domain.LLMResponse{
			Content:      `{"summary_zh":"基于 WireGuard 的零配置内网穿透与异地组网工具","keywords":["内网穿透","异地组网","VPN","Tailscale"]}`,
			ProviderUsed: "primary",
			ModelUsed:    "gpt-4o-mini",
		}, nil
	}

	// 1) Save a GitHub repo -> auto-enqueues ai_enrich job, enriches summary + merges keywords without wiping Topics or personal note.
	createdRepo, err := env.lib.CreateItem(ctx, webAdmin(), core.CreateItemInput{
		URL:      "https://github.com/tailscale/tailscale",
		Title:    "tailscale/tailscale",
		Note:     "家里的 NAS 组网必备",
		Keywords: "wireguard, mesh-vpn",
		MetaJSON: `{"description":"The easiest, most secure way to use WireGuard and 2FA.","readme":"Tailscale lets you connect devices across NAT firewalls easily."}`,
	})
	if err != nil {
		t.Fatalf("create github repo item: %v", err)
	}

	// Save a private foreign item -> MUST NOT enqueue or call LLM.
	privItem, err := env.lib.CreateItem(ctx, webAdmin(), core.CreateItemInput{
		URL:      "https://secret.example.com/payroll",
		Title:    "Confidential Payroll Portal",
		FolderID: &privSub.ID,
	})
	if err != nil {
		t.Fatalf("create private item: %v", err)
	}

	// Save a clear Chinese Bilibili video -> auto-skipped as ineligible (no wasted tokens).
	zhVideo, err := env.lib.CreateItem(ctx, webAdmin(), core.CreateItemInput{
		URL:   "https://www.bilibili.com/video/BV1xx411c7mD",
		Title: "家庭软路由完整安装部署教程",
	})
	if err != nil {
		t.Fatalf("create chinese video: %v", err)
	}

	processed := env.drainJobs(t)
	if processed != 1 {
		t.Fatalf("expected exactly 1 auto-enqueued enrich job (repo only), processed=%d", processed)
	}
	if env.llm.callCount() != 1 {
		t.Fatalf("expected 1 LLM call, got %d", env.llm.callCount())
	}

	repoAfter, err := env.lib.GetItem(ctx, webAdmin(), createdRepo.Item.ID)
	if err != nil {
		t.Fatalf("GetItem repoAfter: %v", err)
	}
	if repoAfter.AISummary != "基于 WireGuard 的零配置内网穿透与异地组网工具" {
		t.Fatalf("unexpected ai_summary: %q", repoAfter.AISummary)
	}
	if repoAfter.Note != "家里的 NAS 组网必备" {
		t.Fatalf("personal note must never be modified by AI enrichment, got %q", repoAfter.Note)
	}
	// Existing platform Topics preserved + AI keywords appended without creating taxonomy tags.
	if !strings.Contains(repoAfter.Keywords, "wireguard") || !strings.Contains(repoAfter.Keywords, "内网穿透") {
		t.Fatalf("expected merged keywords preserving Topics + AI terms, got %q", repoAfter.Keywords)
	}
	tagRes, err := env.lib.ListTags(ctx, webAdmin(), core.ListTagsInput{})
	if err != nil {
		t.Fatalf("ListTags: %v", err)
	}
	if len(tagRes.Tags) != 0 {
		t.Fatalf("AI keywords must never pollute tags table, got %d tags", len(tagRes.Tags))
	}

	// Search by newly enriched Chinese purpose summary hits immediately with ai_summary highlight.
	searchRes, err := env.lib.ListItems(ctx, webAdmin(), domain.ItemFilter{Query: "异地组网"})
	if err != nil {
		t.Fatalf("ListItems search ai_summary: %v", err)
	}
	if searchRes.Total != 1 || searchRes.Items[0].ID != repoAfter.ID {
		t.Fatalf("expected enriched repo to match Chinese purpose query, got total=%d", searchRes.Total)
	}
	foundSummaryHighlight := false
	for _, m := range searchRes.Items[0].Matches {
		if m.Field == "ai_summary" {
			foundSummaryHighlight = true
		}
	}
	if !foundSummaryHighlight {
		t.Fatalf("expected ai_summary highlight in matches: %+v", searchRes.Items[0].Matches)
	}

	// 2) Cache hit: editing personal note does NOT invalidate cache; calling EnrichItemNow(force=false) makes 0 LLM calls.
	newNote := "家里的 NAS 组网必备 + 手机也可直连"
	if _, err := env.lib.UpdateItem(ctx, webAdmin(), repoAfter.ID, core.UpdateItemInput{Note: &newNote}); err != nil {
		t.Fatalf("update note: %v", err)
	}
	cachedRes, _, err := env.ai.EnrichItemNow(ctx, webAdmin(), repoAfter.ID, false)
	if err != nil {
		t.Fatalf("EnrichItemNow cached: %v", err)
	}
	if cachedRes.Status != "cached" || env.llm.callCount() != 1 {
		t.Fatalf("expected cache hit with 0 extra LLM calls, got status=%s calls=%d", cachedRes.Status, env.llm.callCount())
	}

	// 3) Private folder guard holds even on explicit force=true!
	privRes, _, err := env.ai.EnrichItemNow(ctx, webAdmin(), privItem.Item.ID, true)
	if err != nil {
		t.Fatalf("EnrichItemNow private: %v", err)
	}
	if privRes.Status != "skipped_private" || env.llm.callCount() != 1 {
		t.Fatalf("expected private item skipped even with force=true, got status=%s calls=%d", privRes.Status, env.llm.callCount())
	}

	// 4) Manual force=true CAN enrich a Chinese video if user explicitly clicks "生成中文摘要".
	forceRes, _, err := env.ai.EnrichItemNow(ctx, webAdmin(), zhVideo.Item.ID, true)
	if err != nil {
		t.Fatalf("EnrichItemNow force chinese video: %v", err)
	}
	if forceRes.Status != "enriched" || env.llm.callCount() != 2 {
		t.Fatalf("expected forced enrichment to succeed, got status=%s calls=%d", forceRes.Status, env.llm.callCount())
	}

	// 5) Prompt version bump invalidates cache on backfill.
	pv2 := "v2"
	if _, err := env.backup.UpdateSettings(ctx, webAdmin(), core.UpdateSettingsInput{
		AI: &core.UpdateAISettingsInput{PromptVersion: &pv2},
	}); err != nil {
		t.Fatalf("bump prompt_version: %v", err)
	}

	// 6) Pause -> create new foreign link -> no LLM calls while paused -> Resume auto-enqueues both stale repo (v2) + new foreign link!
	statusPaused, _, err := env.ai.SetEnrichmentPaused(ctx, webAdmin(), true)
	if err != nil {
		t.Fatalf("pause enrichment: %v", err)
	}
	if !statusPaused.EnrichPaused {
		t.Fatalf("expected enrich_paused=true")
	}

	foreignLink, err := env.lib.CreateItem(ctx, webAdmin(), core.CreateItemInput{
		URL:   "https://caddyserver.com/docs/automatic-https",
		Title: "Caddy Automatic HTTPS Documentation",
	})
	if err != nil {
		t.Fatalf("create foreign link while paused: %v", err)
	}
	if n := env.drainJobs(t); n != 0 {
		t.Fatalf("expected 0 jobs enqueued while paused, ran %d", n)
	}
	if env.llm.callCount() != 2 {
		t.Fatalf("expected no LLM calls while paused, got %d", env.llm.callCount())
	}

	statusResumed, backfill, err := env.ai.SetEnrichmentPaused(ctx, webAdmin(), false)
	if err != nil {
		t.Fatalf("resume enrichment: %v", err)
	}
	if statusResumed.EnrichPaused {
		t.Fatalf("expected enrich_paused=false after resume")
	}
	// Backfill should queue repo (v2 cache miss) + foreignLink (unenriched), while skipping private item and Chinese video.
	if backfill.Queued != 2 || backfill.SkippedPrivate != 1 || backfill.SkippedIneligible != 1 {
		t.Fatalf("unexpected resume backfill stats: %+v", backfill)
	}

	if n := env.drainJobs(t); n != 2 {
		t.Fatalf("expected 2 resumed jobs processed, got %d", n)
	}
	if env.llm.callCount() != 4 {
		t.Fatalf("expected 4 total LLM calls after resume, got %d", env.llm.callCount())
	}
	enrichedLink, err := env.lib.GetItem(ctx, webAdmin(), foreignLink.Item.ID)
	if err != nil {
		t.Fatalf("reload foreignLink: %v", err)
	}
	if enrichedLink.AISummary == "" || !strings.HasPrefix(enrichedLink.ContentHash, "ai:v2:") {
		t.Fatalf("expected v2 cached summary on resumed link, got summary=%q hash=%q", enrichedLink.AISummary, enrichedLink.ContentHash)
	}
}

// TestAcceptance_A09_ChinesePurposeRecallBenchmark verifies acceptance case A09:
// 15 realistic "only remember the purpose" Chinese recall queries against metadata + truncated README + AI Chinese summary
// achieve >= 80% Top-5 recall rate with non-empty field-level highlight matches.
func TestAcceptance_A09_ChinesePurposeRecallBenchmark(t *testing.T) {
	ctx := context.Background()
	env := newAITestEnv(t)
	env.enableAI(t, false)

	type benchmarkItem struct {
		url         string
		title       string
		metaJSON    string
		summaryZH   string
		aiKeywords  []string
		recallQuery string
	}

	corpus := []benchmarkItem{
		{
			url:         "https://github.com/tailscale/tailscale",
			title:       "tailscale/tailscale",
			metaJSON:    `{"description":"Mesh VPN based on WireGuard","readme":"Connect your devices securely across NATs without opening firewall ports."}`,
			summaryZH:   "基于 WireGuard 的零配置内网穿透与异地组网工具，无需公网 IP 即可直连家中 NAS",
			aiKeywords:  []string{"内网穿透", "异地组网", "NAS", "WireGuard"},
			recallQuery: "内网穿透 异地组网",
		},
		{
			url:         "https://github.com/caddyserver/caddy",
			title:       "caddyserver/caddy",
			metaJSON:    `{"description":"Fast and extensible multi-platform HTTP/1-2-3 web server with automatic HTTPS","readme":"Automatic TLS certificate provisioning via Let's Encrypt and ZeroSSL."}`,
			summaryZH:   "自动签发并续期 TLS 证书的轻量反向代理与 Web 服务器，适合 VPS 快速部署 HTTPS",
			aiKeywords:  []string{"反向代理", "自动HTTPS", "证书续期", "Web服务器"},
			recallQuery: "反向代理 自动HTTPS",
		},
		{
			url:         "https://github.com/zellij-org/zellij",
			title:       "zellij-org/zellij",
			metaJSON:    `{"description":"A terminal workspace with batteries included","readme":"Rust-based terminal multiplexer with floating panes and layouts."}`,
			summaryZH:   "Rust 编写的现代化终端多路复用器与分屏工作区，开箱即用替代 tmux",
			aiKeywords:  []string{"终端分屏", "多路复用", "tmux替代", "命令行"},
			recallQuery: "终端 分屏 多路复用",
		},
		{
			url:         "https://github.com/dani-garcia/vaultwarden",
			title:       "dani-garcia/vaultwarden",
			metaJSON:    `{"description":"Unofficial Bitwarden compatible server written in Rust","readme":"Lightweight self-hosted password manager server with low memory footprint."}`,
			summaryZH:   "极低内存占用的自托管开源密码管理器服务端，完全兼容 Bitwarden 全平台客户端",
			aiKeywords:  []string{"密码管理器", "自托管", "Bitwarden", "账号保险箱"},
			recallQuery: "自托管 密码管理器",
		},
		{
			url:         "https://github.com/MetaCubeX/mihomo",
			title:       "MetaCubeX/mihomo",
			metaJSON:    `{"description":"Another Mihomo Kernel","readme":"Rule-based tunnel proxy core supporting Shadowsocks, VMess, Trojan, and TUN mode."}`,
			summaryZH:   "支持规则分流、TUN 透明代理与多协议的软路由科学上网代理内核",
			aiKeywords:  []string{"软路由", "分流", "透明代理", "Clash内核"},
			recallQuery: "软路由 透明代理",
		},
		{
			url:         "https://github.com/yt-dlp/yt-dlp",
			title:       "yt-dlp/yt-dlp",
			metaJSON:    `{"description":"A feature-rich command-line audio/video downloader","readme":"Supports YouTube, Bilibili and thousands of video sites with subtitle extraction."}`,
			summaryZH:   "功能强大的命令行视频与音频下载工具，支持 YouTube、B站高清流与字幕提取",
			aiKeywords:  []string{"视频下载", "字幕提取", "命令行", "音频下载"},
			recallQuery: "视频下载 字幕",
		},
		{
			url:         "https://github.com/localsend/localsend",
			title:       "localsend/localsend",
			metaJSON:    `{"description":"An open-source cross-platform alternative to AirDrop","readme":"Share files and messages securely to nearby devices over local Wi-Fi without internet."}`,
			summaryZH:   "无需联网的开源跨平台局域网文件互传工具，Windows/Mac/手机间替代隔空投送 AirDrop",
			aiKeywords:  []string{"局域网", "文件互传", "AirDrop替代", "跨平台传文件"},
			recallQuery: "局域网 文件互传",
		},
		{
			url:         "https://github.com/Stirling-Tools/Stirling-PDF",
			title:       "Stirling-Tools/Stirling-PDF",
			metaJSON:    `{"description":"Locally hosted web application that allows various operations on PDF files","readme":"Merge, split, compress, OCR, and sign PDF documents privately in Docker."}`,
			summaryZH:   "可自托管的本地 PDF 全能处理工具箱，支持合并、拆分、压缩、OCR 识别与加水印",
			aiKeywords:  []string{"PDF合并", "PDF拆分", "OCR", "本地PDF工具"},
			recallQuery: "PDF 合并 拆分",
		},
		{
			url:         "https://github.com/henrygd/beszel",
			title:       "henrygd/beszel",
			metaJSON:    `{"description":"A lightweight server monitoring hub with historical data, docker stats, and alerts","readme":"Simple Docker container CPU, memory, disk and temperature monitoring dashboard."}`,
			summaryZH:   "超轻量级 VPS 与 Docker 容器资源监控面板，支持历史曲线与告警通知",
			aiKeywords:  []string{"服务器监控", "Docker监控", "轻量探针", "VPS面板"},
			recallQuery: "Docker 监控面板",
		},
		{
			url:         "https://squoosh.app/",
			title:       "Squoosh",
			metaJSON:    `{"description":"Make images smaller using best-in-class codecs, right in the browser."}`,
			summaryZH:   "纯浏览器本地运行的在线图片压缩与格式转换工具，支持 AVIF、WebP 实时画质对比",
			aiKeywords:  []string{"图片压缩", "WebP转换", "AVIF", "本地处理"},
			recallQuery: "图片压缩 WebP",
		},
		{
			url:         "https://github.com/miniflux/v2",
			title:       "miniflux/v2",
			metaJSON:    `{"description":"Minimalist and opinionated feed reader","readme":"Fast Go-based self-hosted RSS and Atom feed aggregator with keyboard shortcuts."}`,
			summaryZH:   "Go 编写的极简高效自托管 RSS 订阅阅读与信息聚合器，支持全键盘快捷键操作",
			aiKeywords:  []string{"RSS阅读器", "信息聚合", "自托管", "订阅"},
			recallQuery: "RSS 阅读器",
		},
		{
			url:         "https://github.com/rclone/rclone",
			title:       "rclone/rclone",
			metaJSON:    `{"description":"rsync for cloud storage","readme":"Sync files to and from S3, WebDAV, Google Drive, OneDrive with encryption."}`,
			summaryZH:   "面向网盘与对象存储的命令行定时同步与加密备份工具，支持 WebDAV、S3 与挂载",
			aiKeywords:  []string{"网盘同步", "WebDAV备份", "对象存储", "加密备份"},
			recallQuery: "网盘 加密备份",
		},
		{
			url:         "https://github.com/jdx/mise",
			title:       "jdx/mise",
			metaJSON:    `{"description":"dev tools, env vars, task runner","readme":"Manage Go, Node, Python runtime versions per project and run reproducible tasks."}`,
			summaryZH:   "一站式开发环境多版本管理工具与任务运行器，统一锁定项目 Go/Node/Python 版本",
			aiKeywords:  []string{"版本管理", "任务运行器", "开发环境", "asdf替代"},
			recallQuery: "开发环境 版本管理",
		},
		{
			url:         "https://github.com/sqlitebrowser/sqlitebrowser",
			title:       "sqlitebrowser/sqlitebrowser",
			metaJSON:    `{"description":"DB Browser for SQLite","readme":"Visual open-source tool to create, design, browse and query SQLite database files."}`,
			summaryZH:   "开源跨平台 SQLite 数据库可视化浏览与 SQL 查询调试桌面工具",
			aiKeywords:  []string{"SQLite可视化", "数据库管理", "SQL查询", "桌面工具"},
			recallQuery: "SQLite 可视化",
		},
		{
			url:         "https://excalidraw.com/",
			title:       "Excalidraw",
			metaJSON:    `{"description":"Virtual whiteboard for sketching hand-drawn like diagrams"}`,
			summaryZH:   "支持手绘风格架构图与流程图绘制的开源在线白板工具，支持本地保存与导出 SVG",
			aiKeywords:  []string{"手绘白板", "架构图", "流程图", "画图工具"},
			recallQuery: "手绘 架构图 白板",
		},
	}

	byURL := make(map[string]benchmarkItem, len(corpus))
	for _, c := range corpus {
		byURL[c.url] = c
	}

	env.llm.completeFunc = func(_ context.Context, _, _ domain.AIProviderConfig, req domain.LLMRequest) (domain.LLMResponse, error) {
		var doc struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &doc); err != nil {
			return domain.LLMResponse{}, err
		}
		spec, ok := byURL[doc.URL]
		if !ok {
			return domain.LLMResponse{}, errors.New("unexpected benchmark url: " + doc.URL)
		}
		out, _ := json.Marshal(map[string]any{
			"summary_zh": spec.summaryZH,
			"keywords":   spec.aiKeywords,
		})
		return domain.LLMResponse{Content: string(out), ProviderUsed: "primary", ModelUsed: "gpt-4o-mini"}, nil
	}

	itemIDByURL := make(map[string]string, len(corpus))
	for _, c := range corpus {
		created, err := env.lib.CreateItem(ctx, webAdmin(), core.CreateItemInput{
			URL:      c.url,
			Title:    c.title,
			MetaJSON: c.metaJSON,
		})
		if err != nil {
			t.Fatalf("create benchmark item %s: %v", c.title, err)
		}
		itemIDByURL[c.url] = created.Item.ID
	}

	processed := env.drainJobs(t)
	if processed != len(corpus) {
		t.Fatalf("expected all %d benchmark items enriched, processed=%d", len(corpus), processed)
	}

	hits := 0
	for _, c := range corpus {
		targetID := itemIDByURL[c.url]
		res, err := env.lib.ListItems(ctx, webAdmin(), domain.ItemFilter{
			Query: c.recallQuery,
			Limit: 5,
		})
		if err != nil {
			t.Fatalf("search query %q failed: %v", c.recallQuery, err)
		}
		for _, it := range res.Items {
			if it.ID == targetID {
				if len(it.Matches) == 0 {
					t.Fatalf("query %q matched target %s without highlight matches", c.recallQuery, c.title)
				}
				hits++
				break
			}
		}
	}

	recallRate := float64(hits) / float64(len(corpus))
	if recallRate < 0.80 {
		t.Fatalf("A09 recall rate %.1f%% (%d/%d) is below required 80%% threshold", recallRate*100, hits, len(corpus))
	}
	if hits != len(corpus) {
		t.Fatalf("expected 15/15 benchmark hits with AI Chinese summaries, got %d/%d", hits, len(corpus))
	}
}

// TestAcceptance_A10_DisconnectedAIDegradesGracefully verifies acceptance case A10:
// Disconnecting/failing all external AI APIs never blocks saving, searching, organizing,
// SmartLists, or full export — recommendations silently hide.
func TestAcceptance_A10_DisconnectedAIDegradesGracefully(t *testing.T) {
	ctx := context.Background()
	env := newAITestEnv(t)
	env.enableAI(t, true)

	// Simulate all external AI APIs completely unreachable.
	env.llm.completeFunc = func(_ context.Context, _, _ domain.AIProviderConfig, _ domain.LLMRequest) (domain.LLMResponse, error) {
		return domain.LLMResponse{}, errors.New("dial tcp: network unreachable")
	}

	// 1. Folder + Formal Tag organization still works.
	folder, err := env.lib.CreateFolder(ctx, webAdmin(), core.CreateFolderInput{Name: "工程"})
	if err != nil {
		t.Fatalf("CreateFolder while AI down: %v", err)
	}
	tag, err := env.lib.CreateTag(ctx, webAdmin(), core.CreateTagInput{
		Name:    "lang/go",
		Aliases: []string{"Go语言"},
		Status:  domain.TagStatusFormal,
	})
	if err != nil {
		t.Fatalf("CreateTag while AI down: %v", err)
	}

	// 2. Real-time AI recommendation degrades silently without returning an error.
	rec, err := env.ai.Recommend(ctx, webAdmin(), domain.AIRecommendRequest{
		URL:   "https://go.dev/doc/effective_go",
		Title: "Effective Go",
	})
	if err != nil {
		t.Fatalf("Recommend must gracefully degrade without error when AI unreachable: %v", err)
	}
	if rec.Available || !rec.Degraded || rec.Reason != "upstream_unavailable" {
		t.Fatalf("expected degraded unavailable result, got %+v", rec)
	}

	// 3. Saving item succeeds cleanly even when AI is unreachable.
	saved, err := env.lib.CreateItem(ctx, webAdmin(), core.CreateItemInput{
		URL:      "https://go.dev/doc/effective_go",
		Title:    "Effective Go",
		FolderID: &folder.ID,
		TagIDs:   []string{tag.ID},
		Note:     "Go 官方编写风格指南",
	})
	if err != nil {
		t.Fatalf("CreateItem while AI down: %v", err)
	}

	// 4. Hybrid search works normally.
	searchRes, err := env.lib.ListItems(ctx, webAdmin(), domain.ItemFilter{Query: "风格指南"})
	if err != nil || searchRes.Total != 1 || searchRes.Items[0].ID != saved.Item.ID {
		t.Fatalf("search failed while AI down: total=%d err=%v", searchRes.Total, err)
	}

	// 5. SmartList pure query view works normally.
	sl, err := env.lib.CreateSmartList(ctx, webAdmin(), core.CreateSmartListInput{
		Name:      "Go 资料",
		QueryText: "tag=lang/go",
	})
	if err != nil {
		t.Fatalf("CreateSmartList while AI down: %v", err)
	}
	slItems, err := env.lib.ExecuteSmartList(ctx, webAdmin(), sl.ID, domain.SmartListQueryOptions{})
	if err != nil || slItems.Total != 1 {
		t.Fatalf("ExecuteSmartList failed while AI down: total=%d err=%v", slItems.Total, err)
	}

	// 6. Full export works normally.
	exp, err := env.backup.ExportFull(ctx, webAdmin(), "json")
	if err != nil || len(exp.Data) == 0 {
		t.Fatalf("ExportFull failed while AI down: err=%v", err)
	}
}
