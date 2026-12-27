package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/transport/cli"
)

// coreBackend executes MCP tools directly against in-process core services.
type coreBackend struct {
	lib       *core.Library
	structure *core.Structure
	publicURL string
}

func newCoreBackend(lib *core.Library, structure *core.Structure, publicURL string) *coreBackend {
	return &coreBackend{
		lib:       lib,
		structure: structure,
		publicURL: strings.TrimRight(strings.TrimSpace(publicURL), "/"),
	}
}

func (b *coreBackend) requireRead(ctx context.Context) (domain.Principal, error) {
	p, ok := principalFromCtx(ctx)
	if !ok || !p.CanRead() {
		return domain.Principal{}, errors.New("unauthorized: valid API token required")
	}
	return p, nil
}

func (b *coreBackend) requireWrite(ctx context.Context, tool string) (domain.Principal, error) {
	p, ok := principalFromCtx(ctx)
	if !ok || !p.CanRead() {
		return domain.Principal{}, errors.New("unauthorized: valid API token required")
	}
	if !p.CanWrite() {
		return domain.Principal{}, fmt.Errorf("forbidden: read_write API token required to call %s (current scope: %s)", tool, p.TokenScope)
	}
	return p, nil
}

func (b *coreBackend) baseURLForCtx(ctx context.Context) string {
	if b.publicURL != "" {
		return b.publicURL
	}
	return requestBaseURLFromCtx(ctx)
}

func (b *coreBackend) GetGuide(ctx context.Context) (GuideOutput, error) {
	p, err := b.requireRead(ctx)
	if err != nil {
		return GuideOutput{}, err
	}
	g, err := b.structure.GetGuide(ctx, p)
	if err != nil {
		return GuideOutput{}, err
	}
	return GuideOutput{Markdown: g.Markdown, UpdatedAt: g.UpdatedAt}, nil
}

func (b *coreBackend) UpdateGuide(ctx context.Context, markdown string) (GuideOutput, error) {
	p, err := b.requireWrite(ctx, "update_guide")
	if err != nil {
		return GuideOutput{}, err
	}
	g, err := b.structure.UpdateGuide(ctx, p, markdown)
	if err != nil {
		return GuideOutput{}, err
	}
	return GuideOutput{Markdown: g.Markdown, UpdatedAt: g.UpdatedAt}, nil
}

func (b *coreBackend) ExportLibraryDigest(ctx context.Context, in ExportDigestInput) (ExportDigestOutput, error) {
	p, err := b.requireRead(ctx)
	if err != nil {
		return ExportDigestOutput{}, err
	}
	includeSub := true
	if in.IncludeSubfolders != nil {
		includeSub = *in.IncludeSubfolders
	}
	raw, count, err := b.structure.ExportDigestNDJSON(ctx, p, domain.DigestFilter{
		FolderID:          in.FolderID,
		IncludeSubfolders: includeSub,
		Inbox:             in.Inbox,
		TagID:             in.TagID,
		Platform:          in.Platform,
		Kind:              domain.ItemKind(in.Kind),
	})
	if err != nil {
		return ExportDigestOutput{}, err
	}
	return ExportDigestOutput{
		ItemCount: count,
		NDJSON:    string(raw),
	}, nil
}

func (b *coreBackend) ExportStructureYAML(ctx context.Context, includeItems bool) (ExportStructureOutput, error) {
	p, err := b.requireRead(ctx)
	if err != nil {
		return ExportStructureOutput{}, err
	}
	exp, err := b.structure.ExportStructureYAML(ctx, p, includeItems)
	if err != nil {
		return ExportStructureOutput{}, err
	}
	return ExportStructureOutput{
		StructureVersion: exp.StructureVersion,
		YAML:             exp.YAML,
	}, nil
}

func (b *coreBackend) SearchItems(ctx context.Context, in SearchItemsInput) (SearchItemsOutput, error) {
	p, err := b.requireRead(ctx)
	if err != nil {
		return SearchItemsOutput{}, err
	}
	includeSub := true
	if in.IncludeSubfolders != nil {
		includeSub = *in.IncludeSubfolders
	}
	limit := clampLimit(in.Limit, 20, 200)
	offset := max(in.Offset, 0)
	res, err := b.lib.ListItems(ctx, p, domain.ItemFilter{
		FolderID:          in.FolderID,
		IncludeSubfolders: includeSub,
		Inbox:             in.Inbox,
		Trash:             in.Trash,
		TagID:             in.TagID,
		Platform:          in.Platform,
		Kind:              domain.ItemKind(in.Kind),
		Query:             in.Query,
		SortBy:            in.SortBy,
		SortDir:           in.SortDir,
		Limit:             limit,
		Offset:            offset,
	})
	if err != nil {
		return SearchItemsOutput{}, err
	}
	hits := make([]SearchItemHit, 0, len(res.Items))
	for _, it := range res.Items {
		tags := make([]string, 0, len(it.Tags))
		for _, tg := range it.Tags {
			tags = append(tags, tg.Name)
		}
		hits = append(hits, SearchItemHit{
			ID:         it.ID,
			Title:      it.Title,
			URL:        it.URL,
			Platform:   it.Platform,
			Kind:       string(it.Kind),
			FolderID:   it.FolderID,
			FolderName: it.FolderName,
			Tags:       tags,
			AISummary:  it.AISummary,
			HasNote:    strings.TrimSpace(it.Note) != "",
			Matches:    toCLISearchMatches(it.Matches),
		})
	}
	return SearchItemsOutput{
		Items:  hits,
		Total:  res.Total,
		Limit:  res.Limit,
		Offset: res.Offset,
	}, nil
}

func (b *coreBackend) GetItemDetail(ctx context.Context, itemID string) (ItemDetailOutput, error) {
	p, err := b.requireRead(ctx)
	if err != nil {
		return ItemDetailOutput{}, err
	}
	it, err := b.lib.GetItem(ctx, p, itemID)
	if err != nil {
		return ItemDetailOutput{}, err
	}
	return ItemDetailOutput{Item: toCLIItem(it)}, nil
}

func (b *coreBackend) UpdateItemTitle(ctx context.Context, itemID, title string) (ItemDetailOutput, error) {
	p, err := b.requireWrite(ctx, "update_item_title")
	if err != nil {
		return ItemDetailOutput{}, err
	}
	trimmedID := strings.TrimSpace(itemID)
	if trimmedID == "" {
		return ItemDetailOutput{}, errors.New("item_id is required")
	}
	trimmedTitle := strings.TrimSpace(title)
	if trimmedTitle == "" {
		return ItemDetailOutput{}, errors.New("title cannot be empty")
	}
	it, err := b.lib.UpdateItem(ctx, p, trimmedID, core.UpdateItemInput{
		Title: &trimmedTitle,
	})
	if err != nil {
		return ItemDetailOutput{}, err
	}
	return ItemDetailOutput{Item: toCLIItem(it)}, nil
}

func (b *coreBackend) ListDraftTags(ctx context.Context, in ListDraftTagsInput) (ListDraftTagsOutput, error) {
	p, err := b.requireRead(ctx)
	if err != nil {
		return ListDraftTagsOutput{}, err
	}
	res, err := b.lib.ListTags(ctx, p, core.ListTagsInput{
		Query:  in.Query,
		Status: string(domain.TagStatusDraft),
	})
	if err != nil {
		return ListDraftTagsOutput{}, err
	}

	limit := clampLimit(in.Limit, 50, 200)
	sampleLimit := in.SampleLimit
	if sampleLimit < 0 {
		sampleLimit = 0
	}
	if sampleLimit > 10 {
		sampleLimit = 10
	}

	total := len(res.Tags)
	sliceLen := min(total, limit)
	entries := make([]DraftTagEntry, 0, sliceLen)

	for i := 0; i < sliceLen; i++ {
		tg := res.Tags[i]
		aliases := tg.Aliases
		if aliases == nil {
			aliases = []string{}
		}
		samples := make([]DraftTagSampleItem, 0)
		if sampleLimit > 0 && tg.TotalItemCount > 0 {
			itemsRes, err := b.lib.ListItems(ctx, p, domain.ItemFilter{
				TagID: tg.ID,
				Limit: sampleLimit,
			})
			if err != nil {
				return ListDraftTagsOutput{}, err
			}
			for _, it := range itemsRes.Items {
				samples = append(samples, DraftTagSampleItem{
					ID:         it.ID,
					Title:      it.Title,
					Platform:   it.Platform,
					Kind:       string(it.Kind),
					FolderName: it.FolderName,
					URL:        it.URL,
				})
			}
		}
		entries = append(entries, DraftTagEntry{
			ID:             tg.ID,
			ParentID:       tg.ParentID,
			Name:           tg.Name,
			Aliases:        aliases,
			Description:    tg.Description,
			ItemCount:      tg.ItemCount,
			TotalItemCount: tg.TotalItemCount,
			CreatedAt:      tg.CreatedAt,
			SampleItems:    samples,
		})
	}

	return ListDraftTagsOutput{
		Stats: cli.DraftTagStats{
			FormalCount:       res.Stats.FormalCount,
			DraftCount:        res.Stats.DraftCount,
			OverdueDraftCount: res.Stats.OverdueDraftCount,
			NeedsCleanup:      res.Stats.NeedsCleanup,
			OldestDraftAt:     res.Stats.OldestDraftAt,
		},
		DraftTags: entries,
		Total:     total,
	}, nil
}

func (b *coreBackend) ProposeStructurePlan(ctx context.Context, in ProposePlanInput) (ProposePlanOutput, cli.PendingPlan, error) {
	p, err := b.requireWrite(ctx, "propose_structure_plan")
	if err != nil {
		return ProposePlanOutput{}, cli.PendingPlan{}, err
	}
	plan, err := b.structure.ProposePlan(ctx, p, core.ProposePlanInput{
		YAML:  in.YAML,
		Title: in.Title,
	})
	if err != nil {
		return ProposePlanOutput{}, cli.PendingPlan{}, err
	}
	cliPlan := toCLIPendingPlan(plan)
	previewURL := resolvePreviewURL(b.baseURLForCtx(ctx), plan.PreviewPath)
	out := ProposePlanOutput{
		PlanID:                  plan.ID,
		Title:                   plan.Title,
		Status:                  string(plan.Status),
		BaseVersion:             plan.BaseVersion,
		CurrentStructureVersion: plan.CurrentStructureVersion,
		Intent:                  cliPlan.Diff.Intent,
		ItemMode:                cliPlan.Diff.ItemMode,
		PreviewPath:             plan.PreviewPath,
		PreviewURL:              previewURL,
		Summary:                 cliPlan.Diff.Summary,
		FolderChanges:           cliPlan.Diff.FolderChanges,
		TagChanges:              cliPlan.Diff.TagChanges,
		ItemMoves:               cliPlan.Diff.ItemMoves,
		ItemRetagSamples:        cliPlan.Diff.ItemRetagSamples,
	}
	return out, cliPlan, nil
}

func (b *coreBackend) ApplyPlan(ctx context.Context, planID string) (ApplyPlanOutput, error) {
	p, err := b.requireWrite(ctx, "apply_plan")
	if err != nil {
		return ApplyPlanOutput{}, err
	}
	res, err := b.structure.ApplyPlan(ctx, p, planID)
	if err != nil {
		return ApplyPlanOutput{}, err
	}
	return ApplyPlanOutput{
		PlanID:           res.Plan.ID,
		Title:            res.Plan.Title,
		Status:           string(res.Plan.Status),
		StructureVersion: res.StructureVersion,
		SnapshotID:       res.Snapshot.ID,
		SnapshotTrigger:  string(res.Snapshot.Trigger),
		Summary:          toCLIPlanDiffSummary(res.Plan.Diff.Summary),
		Warnings:         toCLIPlanWarnings(res.Warnings),
	}, nil
}

func (b *coreBackend) ListSnapshots(ctx context.Context, limit, offset int) (ListSnapshotsOutput, error) {
	p, err := b.requireRead(ctx)
	if err != nil {
		return ListSnapshotsOutput{}, err
	}
	res, err := b.structure.ListSnapshots(ctx, p, clampLimit(limit, 20, 200), max(offset, 0))
	if err != nil {
		return ListSnapshotsOutput{}, err
	}
	snaps := make([]cli.SnapshotSummary, 0, len(res.Snapshots))
	for _, s := range res.Snapshots {
		snaps = append(snaps, toCLISnapshotSummary(s))
	}
	return ListSnapshotsOutput{
		Snapshots: snaps,
		Total:     res.Total,
		Limit:     res.Limit,
		Offset:    res.Offset,
	}, nil
}

func (b *coreBackend) RestoreSnapshot(ctx context.Context, in RestoreSnapshotInput) (RestoreSnapshotOutput, error) {
	p, err := b.requireWrite(ctx, "restore_snapshot")
	if err != nil {
		return RestoreSnapshotOutput{}, err
	}
	res, err := b.structure.RestoreSnapshot(ctx, p, in.SnapshotID, core.RestoreSnapshotInput{
		Label:        in.Label,
		RestoreGuide: in.RestoreGuide,
	})
	if err != nil {
		return RestoreSnapshotOutput{}, err
	}
	return RestoreSnapshotOutput{
		RestoredSnapshotID:    res.RestoredSnapshot.ID,
		PreRollbackSnapshotID: res.PreRollbackSnapshot.ID,
		StructureVersion:      res.StructureVersion,
		Summary:               toCLIPlanDiffSummary(res.Summary),
		GuideRestored:         res.GuideRestored,
		ItemsMissingCount:     res.ItemsMissingCount,
		ItemsPreservedCount:   res.ItemsPreservedCount,
	}, nil
}

func (b *coreBackend) BatchUpdateItems(ctx context.Context, in BatchUpdateResolvedInput) (BatchUpdateOutput, error) {
	p, err := b.requireWrite(ctx, "batch_update_items")
	if err != nil {
		return BatchUpdateOutput{}, err
	}
	res, err := b.structure.BatchUpdateItems(ctx, p, core.BatchUpdateItemsInput{
		ItemIDs:         in.ItemIDs,
		FolderIDSet:     in.FolderIDSet,
		FolderID:        in.FolderID,
		SetTagsSet:      in.SetTagsSet,
		SetTags:         in.SetTags,
		AddTags:         in.AddTags,
		RemoveTags:      in.RemoveTags,
		CreateDraftTags: in.CreateDraftTags,
		DryRun:          in.DryRun,
	})
	if err != nil {
		return BatchUpdateOutput{}, err
	}
	changes := make([]cli.BatchItemChange, 0, len(res.Changes))
	for _, ch := range res.Changes {
		changes = append(changes, cli.BatchItemChange{
			ItemID:         ch.ItemID,
			Title:          ch.Title,
			FromFolderID:   ch.FromFolderID,
			FromFolderPath: ch.FromFolderPath,
			ToFolderID:     ch.ToFolderID,
			ToFolderPath:   ch.ToFolderPath,
			AddedTags:      ch.AddedTags,
			RemovedTags:    ch.RemovedTags,
		})
	}
	return BatchUpdateOutput{
		DryRun:           res.DryRun,
		MatchedCount:     res.MatchedCount,
		UpdatedCount:     res.UpdatedCount,
		ItemsMoved:       res.ItemsMoved,
		ItemsRetagged:    res.ItemsRetagged,
		CreatedDraftTags: res.CreatedDraftTags,
		StructureVersion: res.StructureVersion,
		Changes:          changes,
	}, nil
}

// ---------- Domain -> CLI DTO Converters ----------

func toCLISearchMatches(matches []domain.SearchMatch) []cli.SearchMatch {
	if len(matches) == 0 {
		return nil
	}
	out := make([]cli.SearchMatch, 0, len(matches))
	for _, m := range matches {
		var ranges []cli.TextRange
		if len(m.Ranges) > 0 {
			ranges = make([]cli.TextRange, 0, len(m.Ranges))
			for _, r := range m.Ranges {
				ranges = append(ranges, cli.TextRange{Start: r.Start, End: r.End})
			}
		}
		out = append(out, cli.SearchMatch{
			Field:   m.Field,
			Snippet: m.Snippet,
			Ranges:  ranges,
		})
	}
	return out
}

func toCLITag(t domain.Tag) cli.Tag {
	aliases := t.Aliases
	if aliases == nil {
		aliases = []string{}
	}
	return cli.Tag{
		ID:          t.ID,
		ParentID:    t.ParentID,
		Name:        t.Name,
		Aliases:     aliases,
		Status:      string(t.Status),
		Description: t.Description,
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}

func toCLIItem(it domain.Item) cli.Item {
	tags := make([]cli.Tag, 0, len(it.Tags))
	for _, t := range it.Tags {
		tags = append(tags, toCLITag(t))
	}
	meta := map[string]any{}
	if it.MetaJSON != "" {
		_ = json.Unmarshal([]byte(it.MetaJSON), &meta)
	}
	return cli.Item{
		ID:                 it.ID,
		URL:                it.URL,
		CanonicalKey:       it.CanonicalKey,
		Platform:           it.Platform,
		Kind:               string(it.Kind),
		ExternalID:         it.ExternalID,
		Title:              it.Title,
		OriginalTitle:      it.OriginalTitle,
		Note:               it.Note,
		FolderID:           it.FolderID,
		FolderName:         it.FolderName,
		ThumbnailPath:      it.ThumbnailPath,
		ThumbnailSourceURL: it.ThumbnailSourceURL,
		AISummary:          it.AISummary,
		Keywords:           it.Keywords,
		Meta:               meta,
		CaptureChannel:     string(it.CaptureChannel),
		SourceCreatedAt:    it.SourceCreatedAt,
		CreatedAt:          it.CreatedAt,
		UpdatedAt:          it.UpdatedAt,
		DeletedAt:          it.DeletedAt,
		Tags:               tags,
		Matches:            toCLISearchMatches(it.Matches),
	}
}

func toCLIPlanDiffSummary(s domain.PlanDiffSummary) cli.PlanDiffSummary {
	return cli.PlanDiffSummary{
		FoldersCreated: s.FoldersCreated,
		FoldersUpdated: s.FoldersUpdated,
		FoldersDeleted: s.FoldersDeleted,
		TagsCreated:    s.TagsCreated,
		TagsPromoted:   s.TagsPromoted,
		TagsUpdated:    s.TagsUpdated,
		TagsMerged:     s.TagsMerged,
		TagsDeleted:    s.TagsDeleted,
		ItemsMoved:     s.ItemsMoved,
		ItemsRetagged:  s.ItemsRetagged,
		TotalItemOps:   s.TotalItemOps,
	}
}

func toCLIDiffFolderNodes(nodes []domain.DiffFolderNode) []cli.DiffFolderNode {
	out := make([]cli.DiffFolderNode, 0, len(nodes))
	for _, n := range nodes {
		var kids []cli.DiffFolderNode
		if len(n.Children) > 0 {
			kids = toCLIDiffFolderNodes(n.Children)
		}
		out = append(out, cli.DiffFolderNode{
			ID:        n.ID,
			Name:      n.Name,
			Icon:      n.Icon,
			IsPrivate: n.IsPrivate,
			ItemCount: n.ItemCount,
			Change:    n.Change,
			Children:  kids,
		})
	}
	return out
}

func toCLIPlanDiff(d domain.PlanDiff) cli.PlanDiff {
	fChanges := make([]cli.FolderChange, 0, len(d.FolderChanges))
	for _, fc := range d.FolderChanges {
		fChanges = append(fChanges, cli.FolderChange{
			Action:  fc.Action,
			ID:      fc.ID,
			OldPath: fc.OldPath,
			NewPath: fc.NewPath,
			OldName: fc.OldName,
			NewName: fc.NewName,
		})
	}
	tChanges := make([]cli.TagChange, 0, len(d.TagChanges))
	for _, tc := range d.TagChanges {
		tChanges = append(tChanges, cli.TagChange{
			Action:        tc.Action,
			ID:            tc.ID,
			Name:          tc.Name,
			OldName:       tc.OldName,
			OldStatus:     tc.OldStatus,
			NewStatus:     tc.NewStatus,
			IntoID:        tc.IntoID,
			IntoName:      tc.IntoName,
			AddAsAlias:    tc.AddAsAlias,
			AffectedItems: tc.AffectedItems,
			Details:       tc.Details,
		})
	}
	moves := make([]cli.ItemMoveGroup, 0, len(d.ItemMoves))
	for _, mg := range d.ItemMoves {
		samples := make([]cli.ItemMoveSample, 0, len(mg.Samples))
		for _, smp := range mg.Samples {
			samples = append(samples, cli.ItemMoveSample{
				ItemID:   smp.ItemID,
				Title:    smp.Title,
				Platform: smp.Platform,
				Kind:     string(smp.Kind),
			})
		}
		moves = append(moves, cli.ItemMoveGroup{
			FromFolderID:   mg.FromFolderID,
			FromFolderPath: mg.FromFolderPath,
			ToFolderID:     mg.ToFolderID,
			ToFolderPath:   mg.ToFolderPath,
			Count:          mg.Count,
			Samples:        samples,
		})
	}
	var retags []cli.ItemRetagSample
	if len(d.ItemRetagSamples) > 0 {
		retags = make([]cli.ItemRetagSample, 0, len(d.ItemRetagSamples))
		for _, rs := range d.ItemRetagSamples {
			retags = append(retags, cli.ItemRetagSample{
				ItemID:      rs.ItemID,
				Title:       rs.Title,
				AddedTags:   rs.AddedTags,
				RemovedTags: rs.RemovedTags,
			})
		}
	}
	itemMode := d.ItemMode
	if itemMode == "" {
		itemMode = "partial"
	}
	return cli.PlanDiff{
		Intent:           d.Intent,
		ItemMode:         itemMode,
		Summary:          toCLIPlanDiffSummary(d.Summary),
		BeforeTree:       toCLIDiffFolderNodes(d.BeforeTree),
		AfterTree:        toCLIDiffFolderNodes(d.AfterTree),
		FolderChanges:    fChanges,
		TagChanges:       tChanges,
		ItemMoves:        moves,
		ItemRetagSamples: retags,
		Warnings:         toCLIPlanWarnings(d.Warnings),
	}
}

func toCLIPlanWarnings(src []domain.PlanWarning) []cli.PlanWarning {
	if len(src) == 0 {
		return nil
	}
	out := make([]cli.PlanWarning, 0, len(src))
	for _, w := range src {
		out = append(out, cli.PlanWarning{
			Code:       w.Code,
			Message:    w.Message,
			ItemID:     w.ItemID,
			ItemTitle:  w.ItemTitle,
			FolderID:   w.FolderID,
			FolderName: w.FolderName,
		})
	}
	return out
}

func toCLIPendingPlan(p domain.PendingPlan) cli.PendingPlan {
	return cli.PendingPlan{
		ID:                      p.ID,
		Title:                   p.Title,
		Actor:                   p.Actor,
		Status:                  string(p.Status),
		BaseVersion:             p.BaseVersion,
		CurrentStructureVersion: p.CurrentStructureVersion,
		IsStale:                 p.IsStale,
		PlanYAML:                p.PlanYAML,
		Diff:                    toCLIPlanDiff(p.Diff),
		SnapshotID:              p.SnapshotID,
		PreviewPath:             p.PreviewPath,
		CreatedAt:               p.CreatedAt,
		AppliedAt:               p.AppliedAt,
	}
}

func toCLISnapshotSummary(s domain.StructureSnapshot) cli.SnapshotSummary {
	return cli.SnapshotSummary{
		ID:               s.ID,
		Label:            s.Label,
		Trigger:          string(s.Trigger),
		PlanID:           s.PlanID,
		StructureVersion: s.StructureVersion,
		Stats: cli.SnapshotStats{
			FolderCount:    s.Stats.FolderCount,
			TagCount:       s.Stats.TagCount,
			FormalTagCount: s.Stats.FormalTagCount,
			DraftTagCount:  s.Stats.DraftTagCount,
			ItemCount:      s.Stats.ItemCount,
			InboxItemCount: s.Stats.InboxItemCount,
			SmartListCount: s.Stats.SmartListCount,
		},
		CreatedAt: s.CreatedAt,
	}
}
