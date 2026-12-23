package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/ogas1024/markhub/internal/transport/cli"
)

const remoteSampleFetchConcurrency = 4

// RemoteBackend bridges local stdio MCP calls to a remote MarkHub VPS REST API via HTTPS + Bearer Token.
type RemoteBackend struct {
	client *cli.Client
}

// NewRemoteBackend wraps a remote CLI HTTP client as an MCP Backend.
func NewRemoteBackend(client *cli.Client) *RemoteBackend {
	return &RemoteBackend{client: client}
}

func wrapRemoteWriteErr(tool string, err error) error {
	if err == nil {
		return nil
	}
	if cli.IsStatus(err, http.StatusForbidden) {
		return fmt.Errorf("forbidden: read_write API token required to call %s (%w)", tool, err)
	}
	return err
}

func (b *RemoteBackend) GetGuide(ctx context.Context) (GuideOutput, error) {
	res, err := b.client.GetGuide(ctx)
	if err != nil {
		return GuideOutput{}, err
	}
	return GuideOutput{Markdown: res.Markdown, UpdatedAt: res.UpdatedAt}, nil
}

func (b *RemoteBackend) UpdateGuide(ctx context.Context, markdown string) (GuideOutput, error) {
	res, err := b.client.UpdateGuide(ctx, markdown)
	if err != nil {
		return GuideOutput{}, wrapRemoteWriteErr("update_guide", err)
	}
	return GuideOutput{Markdown: res.Markdown, UpdatedAt: res.UpdatedAt}, nil
}

func (b *RemoteBackend) ExportLibraryDigest(ctx context.Context, in ExportDigestInput) (ExportDigestOutput, error) {
	raw, count, err := b.client.ExportDigest(ctx, cli.DigestQuery{
		FolderID:          in.FolderID,
		IncludeSubfolders: in.IncludeSubfolders,
		Inbox:             in.Inbox,
		TagID:             in.TagID,
		Platform:          in.Platform,
		Kind:              in.Kind,
	})
	if err != nil {
		return ExportDigestOutput{}, err
	}
	return ExportDigestOutput{
		ItemCount: count,
		NDJSON:    string(raw),
	}, nil
}

func (b *RemoteBackend) ExportStructureYAML(ctx context.Context, includeItems bool) (ExportStructureOutput, error) {
	yml, ver, err := b.client.ExportStructure(ctx, includeItems)
	if err != nil {
		return ExportStructureOutput{}, err
	}
	return ExportStructureOutput{
		StructureVersion: ver,
		YAML:             yml,
	}, nil
}

func (b *RemoteBackend) SearchItems(ctx context.Context, in SearchItemsInput) (SearchItemsOutput, error) {
	limit := clampLimit(in.Limit, 20, 200)
	offset := max(in.Offset, 0)
	res, err := b.client.ListItems(ctx, cli.SearchItemsQuery{
		FolderID:          in.FolderID,
		IncludeSubfolders: in.IncludeSubfolders,
		Inbox:             in.Inbox,
		Trash:             in.Trash,
		TagID:             in.TagID,
		Platform:          in.Platform,
		Kind:              in.Kind,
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
			tags = append(tags, tg.NameEN)
		}
		hits = append(hits, SearchItemHit{
			ID:         it.ID,
			Title:      it.Title,
			URL:        it.URL,
			Platform:   it.Platform,
			Kind:       it.Kind,
			FolderID:   it.FolderID,
			FolderName: it.FolderName,
			Tags:       tags,
			AISummary:  it.AISummary,
			HasNote:    strings.TrimSpace(it.Note) != "",
			Matches:    it.Matches,
		})
	}
	return SearchItemsOutput{
		Items:  hits,
		Total:  res.Total,
		Limit:  res.Limit,
		Offset: res.Offset,
	}, nil
}

func (b *RemoteBackend) GetItemDetail(ctx context.Context, itemID string) (ItemDetailOutput, error) {
	it, err := b.client.GetItem(ctx, itemID)
	if err != nil {
		return ItemDetailOutput{}, err
	}
	if it.Tags == nil {
		it.Tags = []cli.Tag{}
	}
	if it.Meta == nil {
		it.Meta = map[string]any{}
	}
	return ItemDetailOutput{Item: it}, nil
}

func (b *RemoteBackend) ListDraftTags(ctx context.Context, in ListDraftTagsInput) (ListDraftTagsOutput, error) {
	res, err := b.client.ListTags(ctx, in.Query, "draft")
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
	entries := make([]DraftTagEntry, sliceLen)

	for i := 0; i < sliceLen; i++ {
		tg := res.Tags[i]
		aliases := tg.Aliases
		if aliases == nil {
			aliases = []string{}
		}
		entries[i] = DraftTagEntry{
			ID:             tg.ID,
			ParentID:       tg.ParentID,
			NameEN:         tg.NameEN,
			NameZH:         tg.NameZH,
			Aliases:        aliases,
			Description:    tg.Description,
			ItemCount:      tg.ItemCount,
			TotalItemCount: tg.TotalItemCount,
			CreatedAt:      tg.CreatedAt,
			SampleItems:    []DraftTagSampleItem{},
		}
	}

	if sampleLimit > 0 && sliceLen > 0 {
		sem := make(chan struct{}, remoteSampleFetchConcurrency)
		var (
			wg       sync.WaitGroup
			errOnce  sync.Once
			firstErr error
		)
		fetchCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		for i := 0; i < sliceLen; i++ {
			if entries[i].TotalItemCount <= 0 {
				continue
			}
			wg.Add(1)
			go func(idx int, tagID string) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-fetchCtx.Done():
					return
				}
				itemsRes, err := b.client.ListItems(fetchCtx, cli.SearchItemsQuery{
					TagID: tagID,
					Limit: sampleLimit,
				})
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				samples := make([]DraftTagSampleItem, 0, len(itemsRes.Items))
				for _, it := range itemsRes.Items {
					samples = append(samples, DraftTagSampleItem{
						ID:         it.ID,
						Title:      it.Title,
						Platform:   it.Platform,
						Kind:       it.Kind,
						FolderName: it.FolderName,
						URL:        it.URL,
					})
				}
				entries[idx].SampleItems = samples
			}(i, entries[i].ID)
		}
		wg.Wait()
		if firstErr != nil {
			return ListDraftTagsOutput{}, firstErr
		}
	}

	return ListDraftTagsOutput{
		Stats:     res.Stats,
		DraftTags: entries,
		Total:     total,
	}, nil
}

func (b *RemoteBackend) ProposeStructurePlan(ctx context.Context, in ProposePlanInput) (ProposePlanOutput, cli.PendingPlan, error) {
	plan, err := b.client.CreatePlan(ctx, in.YAML, in.Title)
	if err != nil {
		return ProposePlanOutput{}, cli.PendingPlan{}, wrapRemoteWriteErr("propose_structure_plan", err)
	}
	normalizePlanDiffSlices(&plan.Diff)
	previewURL := b.client.PreviewURL(plan.PreviewPath)
	out := ProposePlanOutput{
		PlanID:                  plan.ID,
		Title:                   plan.Title,
		Status:                  plan.Status,
		BaseVersion:             plan.BaseVersion,
		CurrentStructureVersion: plan.CurrentStructureVersion,
		Intent:                  plan.Diff.Intent,
		ItemMode:                plan.Diff.ItemMode,
		PreviewPath:             plan.PreviewPath,
		PreviewURL:              previewURL,
		Summary:                 plan.Diff.Summary,
		FolderChanges:           plan.Diff.FolderChanges,
		TagChanges:              plan.Diff.TagChanges,
		ItemMoves:               plan.Diff.ItemMoves,
		ItemRetagSamples:        plan.Diff.ItemRetagSamples,
	}
	return out, plan, nil
}

func (b *RemoteBackend) ApplyPlan(ctx context.Context, planID string) (ApplyPlanOutput, error) {
	res, err := b.client.ApplyPlan(ctx, planID)
	if err != nil {
		return ApplyPlanOutput{}, wrapRemoteWriteErr("apply_plan", err)
	}
	return ApplyPlanOutput{
		PlanID:           res.Plan.ID,
		Title:            res.Plan.Title,
		Status:           res.Plan.Status,
		StructureVersion: res.StructureVersion,
		SnapshotID:       res.Snapshot.ID,
		SnapshotTrigger:  res.Snapshot.Trigger,
		Summary:          res.Plan.Diff.Summary,
	}, nil
}

func (b *RemoteBackend) ListSnapshots(ctx context.Context, limit, offset int) (ListSnapshotsOutput, error) {
	res, err := b.client.ListSnapshots(ctx, clampLimit(limit, 20, 200), max(offset, 0))
	if err != nil {
		return ListSnapshotsOutput{}, err
	}
	snaps := res.Snapshots
	if snaps == nil {
		snaps = []cli.SnapshotSummary{}
	}
	return ListSnapshotsOutput{
		Snapshots: snaps,
		Total:     res.Total,
		Limit:     res.Limit,
		Offset:    res.Offset,
	}, nil
}

func (b *RemoteBackend) RestoreSnapshot(ctx context.Context, in RestoreSnapshotInput) (RestoreSnapshotOutput, error) {
	res, err := b.client.RestoreSnapshot(ctx, in.SnapshotID, in.Label, in.RestoreGuide)
	if err != nil {
		return RestoreSnapshotOutput{}, wrapRemoteWriteErr("restore_snapshot", err)
	}
	return RestoreSnapshotOutput{
		RestoredSnapshotID:    res.RestoredSnapshot.ID,
		PreRollbackSnapshotID: res.PreRollbackSnapshot.ID,
		StructureVersion:      res.StructureVersion,
		Summary:               res.Summary,
		GuideRestored:         res.GuideRestored,
		ItemsMissingCount:     res.ItemsMissingCount,
		ItemsPreservedCount:   res.ItemsPreservedCount,
	}, nil
}

func (b *RemoteBackend) BatchUpdateItems(ctx context.Context, in BatchUpdateResolvedInput) (BatchUpdateOutput, error) {
	res, err := b.client.BatchUpdateItems(ctx, cli.BatchUpdateItemsRequest{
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
		return BatchUpdateOutput{}, wrapRemoteWriteErr("batch_update_items", err)
	}
	changes := res.Changes
	if changes == nil {
		changes = []cli.BatchItemChange{}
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

func normalizePlanDiffSlices(d *cli.PlanDiff) {
	if d.BeforeTree == nil {
		d.BeforeTree = []cli.DiffFolderNode{}
	}
	if d.AfterTree == nil {
		d.AfterTree = []cli.DiffFolderNode{}
	}
	if d.FolderChanges == nil {
		d.FolderChanges = []cli.FolderChange{}
	}
	if d.TagChanges == nil {
		d.TagChanges = []cli.TagChange{}
	}
	if d.ItemMoves == nil {
		d.ItemMoves = []cli.ItemMoveGroup{}
	}
	for i := range d.ItemMoves {
		if d.ItemMoves[i].Samples == nil {
			d.ItemMoves[i].Samples = []cli.ItemMoveSample{}
		}
	}
}
