package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

func (s *Store) ListTags(ctx context.Context) ([]domain.Tag, error) {
	rows, err := s.readQ.ListTags(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	out := make([]domain.Tag, 0, len(rows))
	for _, r := range rows {
		t, err := mapTag(r)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Store) GetTagByID(ctx context.Context, id string) (domain.Tag, error) {
	row, err := s.readQ.GetTagByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Tag{}, domain.ErrNotFound
		}
		return domain.Tag{}, fmt.Errorf("get tag by id: %w", err)
	}
	return mapTag(row)
}

func (s *Store) FindTagByNameOrAlias(ctx context.Context, query string) (domain.Tag, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return domain.Tag{}, domain.ErrNotFound
	}
	if row, err := s.readQ.GetTagByName(ctx, q); err == nil {
		return mapTag(row)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.Tag{}, fmt.Errorf("find tag by name: %w", err)
	}
	if row, err := s.readQ.GetTagByAliasNorm(ctx, strings.ToLower(q)); err == nil {
		return mapTag(row)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return domain.Tag{}, fmt.Errorf("find tag by alias: %w", err)
	}
	return domain.Tag{}, domain.ErrNotFound
}

func (s *Store) CountChildTags(ctx context.Context, parentID string) (int64, error) {
	cnt, err := s.readQ.CountChildTags(ctx, sql.NullString{String: parentID, Valid: true})
	if err != nil {
		return 0, fmt.Errorf("count child tags: %w", err)
	}
	return cnt, nil
}

func (s *Store) CountActiveItemsByTag(ctx context.Context) (map[string]int64, map[string]int64, error) {
	directRows, err := s.readQ.CountActiveItemsByTag(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("count active items by tag: %w", err)
	}
	rollupRows, err := s.readQ.CountActiveItemsByTagRollup(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("count active items by tag rollup: %w", err)
	}
	direct := make(map[string]int64, len(directRows))
	for _, r := range directRows {
		direct[r.TagID] = r.ItemCount
	}
	rollup := make(map[string]int64, len(rollupRows))
	for _, r := range rollupRows {
		rollup[r.TagID] = r.TotalItemCount
	}
	return direct, rollup, nil
}

func (s *Store) CreateTag(ctx context.Context, tag domain.Tag) error {
	return s.createTag(ctx, tag, true)
}

// CreateTagWithoutVersionBump creates a Tag without incrementing structure_version.
// Intended for batch import jobs that perform a single version bump after creating folders/tags.
func (s *Store) CreateTagWithoutVersionBump(ctx context.Context, tag domain.Tag) error {
	return s.createTag(ctx, tag, false)
}

func (s *Store) createTag(ctx context.Context, tag domain.Tag, bumpVersion bool) error {
	aliasesJSON, err := marshalAliases(tag.Aliases)
	if err != nil {
		return err
	}
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		if err := ensureNoTagNameAliasCollisionTx(ctx, q, "", tag.Name, tag.Aliases); err != nil {
			return err
		}
		if err := q.InsertTag(ctx, sqlcgen.InsertTagParams{
			ID:          tag.ID,
			ParentID:    nullString(tag.ParentID),
			Name:        tag.Name,
			AliasesJson: aliasesJSON,
			Status:      string(tag.Status),
			Description: tag.Description,
			CreatedAt:   formatTime(tag.CreatedAt),
			UpdatedAt:   formatTime(tag.UpdatedAt),
		}); err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: tag %q already exists", domain.ErrConflict, tag.Name)
			}
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: parent tag not found", domain.ErrNotFound)
			}
			return fmt.Errorf("insert tag: %w", err)
		}
		if err := syncTagAliasesTx(ctx, q, tag.ID, tag.Aliases); err != nil {
			return err
		}
		if bumpVersion {
			if _, err := bumpStructureVersionTx(ctx, q, tag.UpdatedAt); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) UpdateTag(ctx context.Context, tag domain.Tag) error {
	aliasesJSON, err := marshalAliases(tag.Aliases)
	if err != nil {
		return err
	}
	return s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		if err := ensureNoTagNameAliasCollisionTx(ctx, q, tag.ID, tag.Name, tag.Aliases); err != nil {
			return err
		}
		n, err := q.UpdateTag(ctx, sqlcgen.UpdateTagParams{
			ParentID:    nullString(tag.ParentID),
			Name:        tag.Name,
			AliasesJson: aliasesJSON,
			Status:      string(tag.Status),
			Description: tag.Description,
			UpdatedAt:   formatTime(tag.UpdatedAt),
			ID:          tag.ID,
		})
		if err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: tag %q already exists", domain.ErrConflict, tag.Name)
			}
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: parent tag not found", domain.ErrNotFound)
			}
			return fmt.Errorf("update tag: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		if err := syncTagAliasesTx(ctx, q, tag.ID, tag.Aliases); err != nil {
			return err
		}
		affectedItems, err := q.ListItemIDsByTagID(ctx, tag.ID)
		if err != nil {
			return fmt.Errorf("list items for tag search sync: %w", err)
		}
		if err := syncItemsSearchTx(ctx, tx, q, affectedItems); err != nil {
			return err
		}
		if _, err := bumpStructureVersionTx(ctx, q, tag.UpdatedAt); err != nil {
			return err
		}
		return nil
	})
}

func (s *Store) DeleteTag(ctx context.Context, id string, updatedAt time.Time) error {
	return s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		affectedItems, err := q.ListItemIDsByTagID(ctx, id)
		if err != nil {
			return fmt.Errorf("list items before tag delete: %w", err)
		}
		n, err := q.DeleteTag(ctx, id)
		if err != nil {
			return fmt.Errorf("delete tag: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		if err := syncItemsSearchTx(ctx, tx, q, affectedItems); err != nil {
			return err
		}
		if _, err := bumpStructureVersionTx(ctx, q, updatedAt); err != nil {
			return err
		}
		return nil
	})
}

func (s *Store) MergeTag(ctx context.Context, sourceID, targetID string, candidateAliases []string, reparentTo *string, updatedAt time.Time) (domain.Tag, error) {
	var merged domain.Tag
	err := s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		ts := formatTime(updatedAt)

		srcItems, err := q.ListItemIDsByTagID(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("list source tag items before merge: %w", err)
		}
		dstItems, err := q.ListItemIDsByTagID(ctx, targetID)
		if err != nil {
			return fmt.Errorf("list target tag items before merge: %w", err)
		}
		affectedItems := make([]string, 0, len(srcItems)+len(dstItems))
		affectedItems = append(affectedItems, srcItems...)
		affectedItems = append(affectedItems, dstItems...)

		if err := q.MergeItemTags(ctx, sqlcgen.MergeItemTagsParams{
			TargetTagID: targetID,
			SourceTagID: sourceID,
		}); err != nil {
			return fmt.Errorf("merge item tags: %w", err)
		}
		if err := q.DeleteItemTagsByTagID(ctx, sourceID); err != nil {
			return fmt.Errorf("delete source item tags: %w", err)
		}
		if err := q.ReparentChildTags(ctx, sqlcgen.ReparentChildTagsParams{
			NewParentID: nullString(reparentTo),
			UpdatedAt:   ts,
			OldParentID: sql.NullString{String: sourceID, Valid: true},
			ExcludeID:   targetID,
		}); err != nil {
			return fmt.Errorf("reparent child tags during merge: %w", err)
		}
		if err := replaceSmartListIDTx(ctx, q, "tag_id", sourceID, targetID, ts); err != nil {
			return err
		}
		n, err := q.DeleteTag(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("delete source tag during merge: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}

		targetRow, err := q.GetTagByID(ctx, targetID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("reload target tag: %w", err)
		}

		// Keep all non-colliding candidate aliases for target.
		targetNameNorm := strings.ToLower(strings.TrimSpace(targetRow.Name))
		seen := make(map[string]struct{}, len(candidateAliases))
		finalAliases := make([]string, 0, len(candidateAliases))
		for _, raw := range candidateAliases {
			a := strings.TrimSpace(raw)
			if a == "" {
				continue
			}
			norm := strings.ToLower(a)
			if norm == targetNameNorm {
				continue
			}
			if _, dup := seen[norm]; dup {
				continue
			}
			if existing, err := q.GetTagByName(ctx, a); err == nil && existing.ID != targetID {
				continue
			}
			if existing, err := q.GetTagByAliasNorm(ctx, norm); err == nil && existing.ID != targetID {
				continue
			}
			seen[norm] = struct{}{}
			finalAliases = append(finalAliases, a)
		}

		aliasesJSON, err := marshalAliases(finalAliases)
		if err != nil {
			return err
		}
		if _, err := q.UpdateTag(ctx, sqlcgen.UpdateTagParams{
			ParentID:    targetRow.ParentID,
			Name:        targetRow.Name,
			AliasesJson: aliasesJSON,
			Status:      targetRow.Status,
			Description: targetRow.Description,
			UpdatedAt:   ts,
			ID:          targetRow.ID,
		}); err != nil {
			return fmt.Errorf("update merged target tag: %w", err)
		}
		if err := syncTagAliasesTx(ctx, q, targetRow.ID, finalAliases); err != nil {
			return err
		}
		if err := syncItemsSearchTx(ctx, tx, q, affectedItems); err != nil {
			return err
		}
		if _, err := bumpStructureVersionTx(ctx, q, updatedAt); err != nil {
			return err
		}

		reloaded, err := q.GetTagByID(ctx, targetID)
		if err != nil {
			return fmt.Errorf("read merged tag: %w", err)
		}
		merged, err = mapTag(reloaded)
		return err
	})
	if err != nil {
		return domain.Tag{}, err
	}
	return merged, nil
}

func ensureNoTagNameAliasCollisionTx(ctx context.Context, q *sqlcgen.Queries, selfID, name string, aliases []string) error {
	trimmedName := strings.TrimSpace(name)
	if existing, err := q.GetTagByName(ctx, trimmedName); err == nil && existing.ID != selfID {
		return fmt.Errorf("%w: tag name %q collides with existing tag %q", domain.ErrConflict, trimmedName, existing.Name)
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check tag name collision: %w", err)
	}
	if existing, err := q.GetTagByAliasNorm(ctx, strings.ToLower(trimmedName)); err == nil && existing.ID != selfID {
		return fmt.Errorf("%w: tag name %q collides with an alias of tag %q", domain.ErrConflict, trimmedName, existing.Name)
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check tag name alias collision: %w", err)
	}
	for _, alias := range aliases {
		trimmedAlias := strings.TrimSpace(alias)
		if trimmedAlias == "" {
			continue
		}
		if existing, err := q.GetTagByName(ctx, trimmedAlias); err == nil && existing.ID != selfID {
			return fmt.Errorf("%w: alias %q collides with existing tag %q", domain.ErrConflict, trimmedAlias, existing.Name)
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check alias name collision: %w", err)
		}
		if existing, err := q.GetTagByAliasNorm(ctx, strings.ToLower(trimmedAlias)); err == nil && existing.ID != selfID {
			return fmt.Errorf("%w: alias %q is already assigned to tag %q", domain.ErrConflict, trimmedAlias, existing.Name)
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check alias collision: %w", err)
		}
	}
	return nil
}

func syncTagAliasesTx(ctx context.Context, q *sqlcgen.Queries, tagID string, aliases []string) error {
	if err := q.DeleteTagAliasesByTagID(ctx, tagID); err != nil {
		return fmt.Errorf("clear tag aliases: %w", err)
	}
	for _, a := range aliases {
		norm := strings.ToLower(strings.TrimSpace(a))
		if norm == "" {
			continue
		}
		if err := q.InsertTagAlias(ctx, sqlcgen.InsertTagAliasParams{
			AliasNorm: norm,
			TagID:     tagID,
		}); err != nil {
			if isUniqueConstraintErr(err) {
				if owner, lookupErr := q.GetTagByAliasNorm(ctx, norm); lookupErr == nil {
					return fmt.Errorf("%w: alias %q is already assigned to tag %q", domain.ErrConflict, a, owner.Name)
				}
				return fmt.Errorf("%w: tag alias %q is already assigned to another tag", domain.ErrConflict, a)
			}
			return fmt.Errorf("insert tag alias %q: %w", a, err)
		}
	}
	return nil
}

func marshalAliases(aliases []string) (string, error) {
	if aliases == nil {
		aliases = []string{}
	}
	b, err := json.Marshal(aliases)
	if err != nil {
		return "", fmt.Errorf("marshal tag aliases: %w", err)
	}
	return string(b), nil
}

func mapTag(row sqlcgen.Tag) (domain.Tag, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.Tag{}, err
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return domain.Tag{}, err
	}
	aliases := []string{}
	if strings.TrimSpace(row.AliasesJson) != "" {
		if err := json.Unmarshal([]byte(row.AliasesJson), &aliases); err != nil {
			return domain.Tag{}, fmt.Errorf("unmarshal aliases_json for tag %s: %w", row.ID, err)
		}
	}
	return domain.Tag{
		ID:          row.ID,
		ParentID:    nullStringPtr(row.ParentID),
		Name:        row.Name,
		Aliases:     aliases,
		Status:      domain.TagStatus(row.Status),
		Description: row.Description,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
	}, nil
}
