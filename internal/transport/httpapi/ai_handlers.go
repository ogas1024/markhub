package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
)

// ---------- AI DTOs ----------

type AIStatusDTO struct {
	Enabled                 bool   `json:"enabled"`
	Configured              bool   `json:"configured"`
	RecommendEnabled        bool   `json:"recommend_enabled"`
	EnrichEnabled           bool   `json:"enrich_enabled"`
	EnrichPaused            bool   `json:"enrich_paused"`
	HasFallback             bool   `json:"has_fallback"`
	PromptVersion           string `json:"prompt_version"`
	QueuedJobs              int64  `json:"queued_jobs"`
	RunningJobs             int64  `json:"running_jobs"`
	DoneJobs                int64  `json:"done_jobs"`
	FailedJobs              int64  `json:"failed_jobs"`
	EnrichedItems           int64  `json:"enriched_items"`
	EligibleUnenrichedItems int64  `json:"eligible_unenriched_items"`
	PrivateSkippedItems     int64  `json:"private_skipped_items"`
}

type AIStatusOutput struct {
	Body AIStatusDTO
}

type AIRecommendInput struct {
	Body struct {
		URL         string  `json:"url" minLength:"1" maxLength:"4096"`
		Title       string  `json:"title,omitempty" maxLength:"512"`
		Description string  `json:"description,omitempty" maxLength:"2000"`
		Platform    string  `json:"platform,omitempty" maxLength:"64"`
		Kind        string  `json:"kind,omitempty" enum:"video,repo,account,link"`
		FolderID    *string `json:"folder_id,omitempty" doc:"Optional currently selected target folder; if private, third-party AI is never called."`
	}
}

type AIFolderSuggestionDTO struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
}

type AITagSuggestionDTO struct {
	ID     string `json:"id"`
	NameEN string `json:"name_en"`
	NameZH string `json:"name_zh,omitempty"`
}

type AIRecommendOutput struct {
	Body struct {
		Available    bool                   `json:"available"`
		Degraded     bool                   `json:"degraded,omitempty"`
		Reason       string                 `json:"reason,omitempty"`
		ProviderUsed string                 `json:"provider_used,omitempty"`
		ModelUsed    string                 `json:"model_used,omitempty"`
		Folder       *AIFolderSuggestionDTO `json:"folder,omitempty"`
		Tags         []AITagSuggestionDTO   `json:"tags"`
	}
}

type AITestConnectionInput struct {
	Body struct {
		Slot     string               `json:"slot,omitempty" default:"auto" enum:"primary,fallback,auto"`
		Primary  *UpdateAIProviderDTO `json:"primary,omitempty"`
		Fallback *UpdateAIProviderDTO `json:"fallback,omitempty"`
	}
}

type AITestConnectionOutput struct {
	Body struct {
		OK           bool   `json:"ok"`
		Slot         string `json:"slot"`
		ProviderUsed string `json:"provider_used,omitempty"`
		ModelUsed    string `json:"model_used,omitempty"`
		LatencyMS    int64  `json:"latency_ms"`
		Error        string `json:"error,omitempty"`
	}
}

type AIBackfillResultDTO struct {
	Scanned           int64 `json:"scanned"`
	Queued            int64 `json:"queued"`
	SkippedCached     int64 `json:"skipped_cached"`
	SkippedPrivate    int64 `json:"skipped_private"`
	SkippedIneligible int64 `json:"skipped_ineligible"`
}

type AIBackfillOutput struct {
	Body AIBackfillResultDTO
}

type SetAIEnrichPausedInput struct {
	Body struct {
		Paused bool `json:"paused"`
	}
}

type SetAIEnrichPausedOutput struct {
	Body struct {
		Status   AIStatusDTO          `json:"status"`
		Backfill *AIBackfillResultDTO `json:"backfill,omitempty"`
	}
}

type EnrichItemAIInput struct {
	ID   string `path:"id" minLength:"1"`
	Body struct {
		Force bool `json:"force,omitempty" doc:"Force regeneration even when content_hash + prompt_version cache matches or the item title is already Chinese."`
	}
}

type AIEnrichResultDTO struct {
	ItemID       string `json:"item_id"`
	Status       string `json:"status" enum:"enriched,cached,skipped_private,skipped_disabled,skipped_paused,skipped_ineligible,skipped_not_found"`
	AISummary    string `json:"ai_summary,omitempty"`
	Keywords     string `json:"keywords,omitempty"`
	ContentHash  string `json:"content_hash,omitempty"`
	ProviderUsed string `json:"provider_used,omitempty"`
	ModelUsed    string `json:"model_used,omitempty"`
}

type EnrichItemAIOutput struct {
	Body struct {
		Result AIEnrichResultDTO `json:"result"`
		Item   ItemDTO           `json:"item"`
	}
}

// ---------- Route Registration ----------

func (s *Server) registerAIRoutes() {
	anyAuth := []map[string][]string{{"sessionCookie": {}}, {"bearerAuth": {}}}
	sessionOnly := []map[string][]string{{"sessionCookie": {}}}

	huma.Register(s.api, huma.Operation{
		OperationID: "getAIStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/ai/status",
		Summary:     "Read secret-free built-in AI capability flags and background Chinese summary enrichment progress",
		Tags:        []string{"AI"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireAuthMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*AIStatusOutput, error) {
		if s.ai == nil {
			return &AIStatusOutput{
				Body: AIStatusDTO{PromptVersion: domain.DefaultAIPromptVersion},
			}, nil
		}
		st, err := s.ai.GetStatus(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &AIStatusOutput{Body: toAIStatusDTO(st)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "recommendItemOrganization",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/recommend",
		Summary:     "Recommend an existing non-private Folder and 1-5 existing Formal Tags for a URL being saved (gracefully degrades when AI is off/unreachable)",
		Tags:        []string{"AI"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *AIRecommendInput) (*AIRecommendOutput, error) {
		if s.ai == nil {
			out := &AIRecommendOutput{}
			out.Body.Available = false
			out.Body.Reason = "disabled"
			out.Body.Tags = []AITagSuggestionDTO{}
			return out, nil
		}
		res, err := s.ai.Recommend(ctx, principalFromCtx(ctx), domain.AIRecommendRequest{
			URL:         in.Body.URL,
			Title:       in.Body.Title,
			Description: in.Body.Description,
			Platform:    in.Body.Platform,
			Kind:        domain.ItemKind(in.Body.Kind),
			FolderID:    in.Body.FolderID,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &AIRecommendOutput{}
		out.Body.Available = res.Available
		out.Body.Degraded = res.Degraded
		out.Body.Reason = res.Reason
		out.Body.ProviderUsed = res.ProviderUsed
		out.Body.ModelUsed = res.ModelUsed
		if res.Folder != nil {
			out.Body.Folder = &AIFolderSuggestionDTO{
				ID:     res.Folder.ID,
				Name:   res.Folder.Name,
				Path:   res.Folder.Path,
				Reason: res.Folder.Reason,
			}
		}
		out.Body.Tags = make([]AITagSuggestionDTO, 0, len(res.Tags))
		for _, t := range res.Tags {
			out.Body.Tags = append(out.Body.Tags, AITagSuggestionDTO{
				ID:     t.ID,
				NameEN: t.NameEN,
				NameZH: t.NameZH,
			})
		}
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "testAIConnection",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/test",
		Summary:     "Probe external OpenAI-compatible primary/fallback AI connectivity (Web session only)",
		Tags:        []string{"AI"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *AITestConnectionInput) (*AITestConnectionOutput, error) {
		if s.ai == nil {
			return nil, huma.Error503ServiceUnavailable("AI service unavailable")
		}
		res, err := s.ai.TestConnection(ctx, principalFromCtx(ctx), core.TestAIConnectionInput{
			Slot:     in.Body.Slot,
			Primary:  fromUpdateAIProviderDTO(in.Body.Primary),
			Fallback: fromUpdateAIProviderDTO(in.Body.Fallback),
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &AITestConnectionOutput{}
		out.Body.OK = res.OK
		out.Body.Slot = res.Slot
		out.Body.ProviderUsed = res.ProviderUsed
		out.Body.ModelUsed = res.ModelUsed
		out.Body.LatencyMS = res.LatencyMS
		out.Body.Error = res.Error
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "backfillAIEnrichment",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/enrichment/backfill",
		Summary:     "Enqueue deduplicated background Chinese summary enrichment jobs for all eligible non-private unenriched items (Web session only)",
		Tags:        []string{"AI"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, _ *struct{}) (*AIBackfillOutput, error) {
		if s.ai == nil {
			return nil, huma.Error503ServiceUnavailable("AI service unavailable")
		}
		res, err := s.ai.EnqueueBackfill(ctx, principalFromCtx(ctx))
		if err != nil {
			return nil, mapError(err)
		}
		return &AIBackfillOutput{Body: toAIBackfillResultDTO(res)}, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "setAIEnrichmentPaused",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/enrichment/pause",
		Summary:     "Pause or resume background AI enrichment; resuming automatically queues remaining eligible non-private items (Web session only)",
		Tags:        []string{"AI"},
		Security:    sessionOnly,
		Middlewares: huma.Middlewares{s.requireWebSessionMiddleware},
	}, func(ctx context.Context, in *SetAIEnrichPausedInput) (*SetAIEnrichPausedOutput, error) {
		if s.ai == nil {
			return nil, huma.Error503ServiceUnavailable("AI service unavailable")
		}
		st, backfill, err := s.ai.SetEnrichmentPaused(ctx, principalFromCtx(ctx), in.Body.Paused)
		if err != nil {
			return nil, mapError(err)
		}
		out := &SetAIEnrichPausedOutput{}
		out.Body.Status = toAIStatusDTO(st)
		if !in.Body.Paused && backfill.Scanned > 0 {
			bf := toAIBackfillResultDTO(backfill)
			out.Body.Backfill = &bf
		}
		return out, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "enrichItemAI",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/items/{id}/enrich",
		Summary:     "Generate or regenerate Chinese purpose summary and retrieval keywords for a single non-private Item",
		Tags:        []string{"AI"},
		Security:    anyAuth,
		Middlewares: huma.Middlewares{s.requireWriteMiddleware},
	}, func(ctx context.Context, in *EnrichItemAIInput) (*EnrichItemAIOutput, error) {
		if s.ai == nil {
			return nil, huma.Error503ServiceUnavailable("AI service unavailable")
		}
		res, item, err := s.ai.EnrichItemNow(ctx, principalFromCtx(ctx), in.ID, in.Body.Force)
		if err != nil {
			return nil, mapError(err)
		}
		out := &EnrichItemAIOutput{}
		out.Body.Result = AIEnrichResultDTO{
			ItemID:       res.ItemID,
			Status:       res.Status,
			AISummary:    res.AISummary,
			Keywords:     res.Keywords,
			ContentHash:  res.ContentHash,
			ProviderUsed: res.ProviderUsed,
			ModelUsed:    res.ModelUsed,
		}
		out.Body.Item = toItemDTO(item)
		return out, nil
	})
}

// ---------- Mappers ----------

func fromUpdateAIProviderDTO(in *UpdateAIProviderDTO) *core.UpdateAIProviderInput {
	if in == nil {
		return nil
	}
	return &core.UpdateAIProviderInput{
		BaseURL:     in.BaseURL,
		Model:       in.Model,
		APIKey:      in.APIKey,
		ClearAPIKey: in.ClearAPIKey,
	}
}

func fromUpdateAISettingsDTO(in *UpdateAISettingsDTO) *core.UpdateAISettingsInput {
	if in == nil {
		return nil
	}
	return &core.UpdateAISettingsInput{
		Enabled:          in.Enabled,
		RecommendEnabled: in.RecommendEnabled,
		EnrichEnabled:    in.EnrichEnabled,
		EnrichPaused:     in.EnrichPaused,
		Primary:          fromUpdateAIProviderDTO(in.Primary),
		Fallback:         fromUpdateAIProviderDTO(in.Fallback),
		PromptVersion:    in.PromptVersion,
	}
}

func toAIStatusDTO(st domain.AIStatus) AIStatusDTO {
	return AIStatusDTO{
		Enabled:                 st.Enabled,
		Configured:              st.Configured,
		RecommendEnabled:        st.RecommendEnabled,
		EnrichEnabled:           st.EnrichEnabled,
		EnrichPaused:            st.EnrichPaused,
		HasFallback:             st.HasFallback,
		PromptVersion:           st.PromptVersion,
		QueuedJobs:              st.QueuedJobs,
		RunningJobs:             st.RunningJobs,
		DoneJobs:                st.DoneJobs,
		FailedJobs:              st.FailedJobs,
		EnrichedItems:           st.EnrichedItems,
		EligibleUnenrichedItems: st.EligibleUnenrichedItems,
		PrivateSkippedItems:     st.PrivateSkippedItems,
	}
}

func toAIBackfillResultDTO(r domain.AIBackfillResult) AIBackfillResultDTO {
	return AIBackfillResultDTO{
		Scanned:           r.Scanned,
		Queued:            r.Queued,
		SkippedCached:     r.SkippedCached,
		SkippedPrivate:    r.SkippedPrivate,
		SkippedIneligible: r.SkippedIneligible,
	}
}
