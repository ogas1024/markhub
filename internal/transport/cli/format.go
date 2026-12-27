package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"
	"time"
)

// FormatPlanPreview renders a clear terminal summary + Web preview URL for a PendingPlan.
func FormatPlanPreview(plan PendingPlan, previewURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Pending Plan: %s (%s)\n", plan.ID, plan.Status)
	if plan.Title != "" {
		fmt.Fprintf(&b, "Title:        %s\n", plan.Title)
	}
	if plan.Diff.Intent != "" && plan.Diff.Intent != plan.Title {
		fmt.Fprintf(&b, "Intent:       %s\n", plan.Diff.Intent)
	}
	staleNote := ""
	if plan.IsStale {
		staleNote = fmt.Sprintf(" [STALE: live is v%d]", plan.CurrentStructureVersion)
	}
	fmt.Fprintf(&b, "Base Version: v%d%s  |  Item Mode: %s  |  Actor: %s\n",
		plan.BaseVersion, staleNote, plan.Diff.ItemMode, plan.Actor)
	if previewURL != "" {
		fmt.Fprintf(&b, "Web Preview:  %s\n", previewURL)
	} else if plan.PreviewPath != "" {
		fmt.Fprintf(&b, "Web Preview:  %s\n", plan.PreviewPath)
	}

	b.WriteString("\n")
	writePlanDiffDetails(&b, plan.Diff)

	if plan.Status == "pending" {
		fmt.Fprintf(&b, "\nNext steps:\n")
		fmt.Fprintf(&b, "  Apply:   markhub apply %s\n", plan.ID)
		fmt.Fprintf(&b, "  Discard: markhub plan discard %s\n", plan.ID)
	}
	return b.String()
}

func writePlanDiffDetails(b *strings.Builder, diff PlanDiff) {
	s := diff.Summary
	fmt.Fprintf(b, "Summary:\n")
	fmt.Fprintf(b, "  Folders: +%d created, ~%d updated, -%d deleted\n",
		s.FoldersCreated, s.FoldersUpdated, s.FoldersDeleted)
	fmt.Fprintf(b, "  Tags:    +%d created, ^%d promoted, ~%d updated, ->%d merged, -%d deleted\n",
		s.TagsCreated, s.TagsPromoted, s.TagsUpdated, s.TagsMerged, s.TagsDeleted)
	fmt.Fprintf(b, "  Items:   %d moved, %d retagged (%d total ops)\n",
		s.ItemsMoved, s.ItemsRetagged, s.TotalItemOps)

	if len(diff.FolderChanges) > 0 {
		b.WriteString("\nFolder Changes:\n")
		for _, fc := range diff.FolderChanges {
			switch fc.Action {
			case "created":
				fmt.Fprintf(b, "  + %s (%s)\n", fc.NewPath, fc.ID)
			case "deleted":
				fmt.Fprintf(b, "  - %s (%s)\n", fc.OldPath, fc.ID)
			case "renamed", "moved":
				fmt.Fprintf(b, "  ~ %s -> %s (%s)\n", fc.OldPath, fc.NewPath, fc.ID)
			default:
				path := fc.NewPath
				if path == "" {
					path = fc.OldPath
				}
				fmt.Fprintf(b, "  ~ %s [%s] (%s)\n", path, fc.Action, fc.ID)
			}
		}
	}

	if len(diff.TagChanges) > 0 {
		b.WriteString("\nTag Changes:\n")
		for _, tc := range diff.TagChanges {
			switch tc.Action {
			case "created":
				fmt.Fprintf(b, "  + %s [%s]\n", tc.Name, tc.NewStatus)
			case "promoted":
				old := tc.OldName
				if old != "" && old != tc.Name {
					fmt.Fprintf(b, "  ^ %s -> %s [draft -> formal]\n", old, tc.Name)
				} else {
					fmt.Fprintf(b, "  ^ %s [draft -> formal]\n", tc.Name)
				}
			case "merged":
				alias := ""
				if tc.AddAsAlias {
					alias = " (+alias)"
				}
				fmt.Fprintf(b, "  -> %s merged into %s%s (%d items)\n", tc.Name, tc.IntoName, alias, tc.AffectedItems)
			case "deleted":
				fmt.Fprintf(b, "  - %s (%d items detached)\n", tc.Name, tc.AffectedItems)
			default:
				detail := ""
				if len(tc.Details) > 0 {
					detail = " (" + strings.Join(tc.Details, ", ") + ")"
				}
				fmt.Fprintf(b, "  ~ %s%s\n", tc.Name, detail)
			}
		}
	}

	if len(diff.ItemMoves) > 0 {
		b.WriteString("\nItem Moves:\n")
		for _, mg := range diff.ItemMoves {
			fmt.Fprintf(b, "  %s -> %s (%d items)\n", mg.FromFolderPath, mg.ToFolderPath, mg.Count)
			for _, smp := range mg.Samples {
				fmt.Fprintf(b, "    - [%s/%s] %s (%s)\n", smp.Platform, smp.Kind, smp.Title, smp.ItemID)
			}
		}
	}

	if len(diff.ItemRetagSamples) > 0 {
		b.WriteString("\nItem Retag Samples:\n")
		for _, rs := range diff.ItemRetagSamples {
			var parts []string
			if len(rs.AddedTags) > 0 {
				parts = append(parts, "+"+strings.Join(rs.AddedTags, ", +"))
			}
			if len(rs.RemovedTags) > 0 {
				parts = append(parts, "-"+strings.Join(rs.RemovedTags, ", -"))
			}
			fmt.Fprintf(b, "  - %s (%s): %s\n", rs.Title, rs.ItemID, strings.Join(parts, " | "))
		}
	}

	if len(diff.Warnings) > 0 {
		fmt.Fprintf(b, "\nWarnings (%d):\n", len(diff.Warnings))
		for _, w := range diff.Warnings {
			fmt.Fprintf(b, "  ! [%s] %s\n", w.Code, w.Message)
		}
	}
}

// FormatApplyPlanResult renders confirmation output after atomically applying a PendingPlan.
func FormatApplyPlanResult(res ApplyPlanResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Applied Plan:      %s (%s)\n", res.Plan.ID, res.Plan.Title)
	fmt.Fprintf(&b, "Structure Version: v%d\n", res.StructureVersion)
	fmt.Fprintf(&b, "Auto Snapshot:     %s (%s, v%d)\n", res.Snapshot.ID, res.Snapshot.Trigger, res.Snapshot.StructureVersion)
	s := res.Plan.Diff.Summary
	fmt.Fprintf(&b, "Changes:           folders +%d/~%d/-%d | tags +%d/^%d/~%d/->%d/-%d | items moved=%d retagged=%d\n",
		s.FoldersCreated, s.FoldersUpdated, s.FoldersDeleted,
		s.TagsCreated, s.TagsPromoted, s.TagsUpdated, s.TagsMerged, s.TagsDeleted,
		s.ItemsMoved, s.ItemsRetagged)
	warnings := res.Warnings
	if len(warnings) == 0 {
		warnings = res.Plan.Diff.Warnings
	}
	if len(warnings) > 0 {
		fmt.Fprintf(&b, "Warnings (%d):\n", len(warnings))
		for _, w := range warnings {
			fmt.Fprintf(&b, "  ! [%s] %s\n", w.Code, w.Message)
		}
	}
	fmt.Fprintf(&b, "Rollback command:  markhub snapshots restore %s\n", res.Snapshot.ID)
	return b.String()
}

// FormatPlanList renders a concise table of PendingPlans.
func FormatPlanList(res ListPlansResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Pending Plans (%d/%d, live structure v%d):\n", len(res.Plans), res.Total, res.CurrentStructureVersion)
	if len(res.Plans) == 0 {
		b.WriteString("  (none)\n")
		return b.String()
	}
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSTATUS\tBASE\tOPS\tTITLE\tCREATED")
	for _, p := range res.Plans {
		base := fmt.Sprintf("v%d", p.BaseVersion)
		if p.IsStale {
			base += " (stale)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n",
			p.ID, p.Status, base, p.Summary.TotalItemOps, p.Title, formatTime(p.CreatedAt))
	}
	_ = tw.Flush()
	return b.String()
}

// FormatSnapshotList renders a table of saved StructureSnapshots.
func FormatSnapshotList(res ListSnapshotsResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Structure Snapshots (%d/%d):\n", len(res.Snapshots), res.Total)
	if len(res.Snapshots) == 0 {
		b.WriteString("  (none)\n")
		return b.String()
	}
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tVER\tTRIGGER\tSTATS\tLABEL\tCREATED")
	for _, s := range res.Snapshots {
		stats := fmt.Sprintf("%df %dt(%dd) %di",
			s.Stats.FolderCount, s.Stats.TagCount, s.Stats.DraftTagCount, s.Stats.ItemCount)
		_, _ = fmt.Fprintf(tw, "%s\tv%d\t%s\t%s\t%s\t%s\n",
			s.ID, s.StructureVersion, s.Trigger, stats, s.Label, formatTime(s.CreatedAt))
	}
	_ = tw.Flush()
	return b.String()
}

// FormatSnapshotDiff renders differences between the current live structure and a snapshot.
func FormatSnapshotDiff(res SnapshotDiffResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Snapshot Diff:   %s (v%d -> live v%d)\n",
		res.Snapshot.ID, res.Snapshot.StructureVersion, res.CurrentStructureVersion)
	fmt.Fprintf(&b, "Label:           %s (%s)\n", res.Snapshot.Label, res.Snapshot.Trigger)
	fmt.Fprintf(&b, "Guide Changed:   %v  |  Items Missing: %d  |  Added Since Snapshot: %d\n\n",
		res.GuideChanged, res.ItemsMissingCount, res.ItemsAddedSinceCount)
	writePlanDiffDetails(&b, res.Diff)
	fmt.Fprintf(&b, "\nRestore command: markhub snapshots restore %s\n", res.Snapshot.ID)
	return b.String()
}

// FormatRestoreSnapshotResult renders confirmation after restoring a StructureSnapshot.
func FormatRestoreSnapshotResult(res RestoreSnapshotResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Restored Snapshot:    %s (v%d, %s)\n",
		res.RestoredSnapshot.ID, res.RestoredSnapshot.StructureVersion, res.RestoredSnapshot.Label)
	fmt.Fprintf(&b, "Pre-Rollback Saved:   %s (%s, v%d)\n",
		res.PreRollbackSnapshot.ID, res.PreRollbackSnapshot.Trigger, res.PreRollbackSnapshot.StructureVersion)
	fmt.Fprintf(&b, "New Structure Ver:    v%d\n", res.StructureVersion)
	fmt.Fprintf(&b, "Guide Restored:       %v\n", res.GuideRestored)
	fmt.Fprintf(&b, "Items Preserved:      %d added since snapshot (Notes untouched); %d missing\n",
		res.ItemsPreservedCount, res.ItemsMissingCount)
	s := res.Summary
	fmt.Fprintf(&b, "Transition Summary:   folders +%d/~%d/-%d | tags +%d/~%d/-%d | items moved=%d retagged=%d\n",
		s.FoldersCreated, s.FoldersUpdated, s.FoldersDeleted,
		s.TagsCreated, s.TagsUpdated, s.TagsDeleted,
		s.ItemsMoved, s.ItemsRetagged)
	return b.String()
}

// FormatTagList renders Tags and Draft Tag reminder statistics.
func FormatTagList(res ListTagsResponse) string {
	var b strings.Builder
	cleanup := ""
	if res.Stats.NeedsCleanup {
		cleanup = " [CLEANUP RECOMMENDED]"
	}
	fmt.Fprintf(&b, "Tags: %d shown  |  Formal: %d  |  Draft: %d (overdue: %d)%s\n",
		len(res.Tags), res.Stats.FormalCount, res.Stats.DraftCount, res.Stats.OverdueDraftCount, cleanup)
	if len(res.Tags) == 0 {
		b.WriteString("  (none)\n")
		return b.String()
	}
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tSTATUS\tNAME\tITEMS(TOTAL)\tALIASES")
	for _, t := range res.Tags {
		counts := fmt.Sprintf("%d(%d)", t.ItemCount, t.TotalItemCount)
		nameCol := t.Name
		if t.MatchedBy == "alias" && len(t.MatchedAliases) > 0 {
			nameCol = fmt.Sprintf("%s (%s)", t.Name, strings.Join(t.MatchedAliases, ", "))
		}
		aliasDisplay := formatAliasesWithMatches(t.Aliases, t.MatchedAliases)
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			t.ID, t.Status, nameCol, counts, aliasDisplay)
	}
	_ = tw.Flush()
	return b.String()
}

func formatAliasesWithMatches(aliases, matched []string) string {
	if len(aliases) == 0 {
		return ""
	}
	if len(matched) == 0 {
		return strings.Join(aliases, ", ")
	}
	matchedSet := make(map[string]struct{}, len(matched))
	for _, m := range matched {
		matchedSet[strings.ToLower(m)] = struct{}{}
	}
	parts := make([]string, 0, len(aliases))
	for _, a := range aliases {
		if _, ok := matchedSet[strings.ToLower(a)]; ok {
			parts = append(parts, "<<"+a+">>")
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, ", ")
}

// FormatTagMutation renders confirmation output after creating, updating, or merging a Tag.
func FormatTagMutation(verb string, tag Tag) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s Tag: %s\n", verb, tag.ID)
	fmt.Fprintf(&b, "Name:    %s [%s]\n", tag.Name, tag.Status)
	if tag.ParentID != nil && *tag.ParentID != "" {
		fmt.Fprintf(&b, "Parent:  %s\n", *tag.ParentID)
	}
	if len(tag.Aliases) > 0 {
		fmt.Fprintf(&b, "Aliases: %s\n", strings.Join(tag.Aliases, ", "))
	} else {
		b.WriteString("Aliases: (none)\n")
	}
	if tag.Description != "" {
		fmt.Fprintf(&b, "Desc:    %s\n", tag.Description)
	}
	return b.String()
}

// FormatSearchResults renders Item search hits with folder, tags, URL, and highlighted field snippets.
func FormatSearchResults(res ListItemsResponse, query string) string {
	var b strings.Builder
	if query != "" {
		fmt.Fprintf(&b, "Search %q: %d/%d items (offset=%d, limit=%d)\n",
			query, len(res.Items), res.Total, res.Offset, res.Limit)
	} else {
		fmt.Fprintf(&b, "Items: %d/%d (offset=%d, limit=%d)\n",
			len(res.Items), res.Total, res.Offset, res.Limit)
	}
	if len(res.Items) == 0 {
		b.WriteString("  (no matching items)\n")
		return b.String()
	}
	for _, it := range res.Items {
		folder := it.FolderName
		if folder == "" {
			folder = "Inbox"
		}
		fmt.Fprintf(&b, "\n%s  [%s/%s]  %s\n", it.ID, it.Platform, it.Kind, it.Title)
		fmt.Fprintf(&b, "  URL:    %s\n", it.URL)
		tagNames := make([]string, 0, len(it.Tags))
		for _, tg := range it.Tags {
			if tg.Status == "draft" {
				tagNames = append(tagNames, tg.Name+"(draft)")
			} else {
				tagNames = append(tagNames, tg.Name)
			}
		}
		if len(tagNames) > 0 {
			fmt.Fprintf(&b, "  Folder: %s  |  Tags: %s\n", folder, strings.Join(tagNames, ", "))
		} else {
			fmt.Fprintf(&b, "  Folder: %s\n", folder)
		}
		for _, m := range it.Matches {
			fmt.Fprintf(&b, "  Match [%s]: %s\n", m.Field, highlightSnippet(m))
		}
	}
	return b.String()
}

// FormatItemDetail renders a single Item including full Note and metadata summary.
func FormatItemDetail(it Item) string {
	var b strings.Builder
	folder := it.FolderName
	if folder == "" {
		folder = "Inbox"
	}
	fmt.Fprintf(&b, "Item:     %s\n", it.ID)
	fmt.Fprintf(&b, "Title:    %s\n", it.Title)
	if it.OriginalTitle != "" && it.OriginalTitle != it.Title {
		fmt.Fprintf(&b, "Original: %s\n", it.OriginalTitle)
	}
	fmt.Fprintf(&b, "URL:      %s\n", it.URL)
	fmt.Fprintf(&b, "Type:     %s / %s  |  Channel: %s\n", it.Platform, it.Kind, it.CaptureChannel)
	fmt.Fprintf(&b, "Folder:   %s\n", folder)
	if len(it.Tags) > 0 {
		tags := make([]string, 0, len(it.Tags))
		for _, t := range it.Tags {
			label := t.Name
			if t.Status == "draft" {
				label += " [draft]"
			}
			tags = append(tags, label)
		}
		fmt.Fprintf(&b, "Tags:     %s\n", strings.Join(tags, ", "))
	}
	if it.AISummary != "" {
		fmt.Fprintf(&b, "Summary:  %s\n", it.AISummary)
	}
	if it.Note != "" {
		fmt.Fprintf(&b, "\nNote:\n%s\n", it.Note)
	}
	return b.String()
}

// FormatItemMutation renders confirmation output after safely updating an Item (e.g. title update).
func FormatItemMutation(verb string, it Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s Item: %s\n", verb, it.ID)
	fmt.Fprintf(&b, "Title:   %s\n", it.Title)
	if it.OriginalTitle != "" && it.OriginalTitle != it.Title {
		fmt.Fprintf(&b, "Original: %s\n", it.OriginalTitle)
	}
	fmt.Fprintf(&b, "URL:     %s\n", it.URL)
	return b.String()
}

func highlightSnippet(m SearchMatch) string {
	if len(m.Ranges) == 0 {
		return m.Snippet
	}
	runes := []rune(m.Snippet)
	var b strings.Builder
	pos := 0
	for _, r := range m.Ranges {
		if r.Start < pos || r.Start >= len(runes) || r.End <= r.Start {
			continue
		}
		end := min(r.End, len(runes))
		b.WriteString(string(runes[pos:r.Start]))
		b.WriteString("<<")
		b.WriteString(string(runes[r.Start:end]))
		b.WriteString(">>")
		pos = end
	}
	if pos < len(runes) {
		b.WriteString(string(runes[pos:]))
	}
	return b.String()
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(time.RFC3339)
}
