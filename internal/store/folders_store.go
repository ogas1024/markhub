package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

func (s *Store) GetStructureVersion(ctx context.Context) (int64, error) {
	row, err := s.readQ.GetAppSetting(ctx, "structure_version")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 1, nil
		}
		return 0, fmt.Errorf("get structure_version: %w", err)
	}
	v, err := strconv.ParseInt(strings.TrimSpace(row.ValueJson), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse structure_version %q: %w", row.ValueJson, err)
	}
	return v, nil
}

func (s *Store) ListFolders(ctx context.Context) ([]domain.Folder, error) {
	rows, err := s.readQ.ListFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	out := make([]domain.Folder, 0, len(rows))
	for _, r := range rows {
		f, err := mapFolder(r)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func (s *Store) GetFolderByID(ctx context.Context, id string) (domain.Folder, error) {
	row, err := s.readQ.GetFolderByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Folder{}, domain.ErrNotFound
		}
		return domain.Folder{}, fmt.Errorf("get folder by id: %w", err)
	}
	return mapFolder(row)
}

func (s *Store) CountActiveItemsByFolder(ctx context.Context) (map[string]int64, error) {
	rows, err := s.readQ.CountActiveItemsByFolder(ctx)
	if err != nil {
		return nil, fmt.Errorf("count active items by folder: %w", err)
	}
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		if r.FolderID.Valid {
			out[r.FolderID.String] = r.ItemCount
		}
	}
	return out, nil
}

func (s *Store) CountInboxItems(ctx context.Context) (int64, error) {
	cnt, err := s.readQ.CountInboxItems(ctx)
	if err != nil {
		return 0, fmt.Errorf("count inbox items: %w", err)
	}
	return cnt, nil
}

func (s *Store) CountTrashedItems(ctx context.Context) (int64, error) {
	cnt, err := s.readQ.CountTrashedItems(ctx)
	if err != nil {
		return 0, fmt.Errorf("count trashed items: %w", err)
	}
	return cnt, nil
}

func (s *Store) CreateFolder(ctx context.Context, folder domain.Folder) error {
	return s.createFolder(ctx, folder, true)
}

// CreateFolderWithoutVersionBump creates a Folder without incrementing structure_version.
// Intended for batch import jobs that perform a single version bump after creating folders/tags.
func (s *Store) CreateFolderWithoutVersionBump(ctx context.Context, folder domain.Folder) error {
	return s.createFolder(ctx, folder, false)
}

func (s *Store) createFolder(ctx context.Context, folder domain.Folder, bumpVersion bool) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		isPrivate := int64(0)
		if folder.IsPrivate {
			isPrivate = 1
		}
		if err := q.InsertFolder(ctx, sqlcgen.InsertFolderParams{
			ID:        folder.ID,
			ParentID:  nullString(folder.ParentID),
			Name:      folder.Name,
			Icon:      folder.Icon,
			SortOrder: folder.SortOrder,
			IsPrivate: isPrivate,
			CreatedAt: formatTime(folder.CreatedAt),
			UpdatedAt: formatTime(folder.UpdatedAt),
		}); err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: sibling folder with name %q already exists", domain.ErrConflict, folder.Name)
			}
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: parent folder not found", domain.ErrNotFound)
			}
			return fmt.Errorf("insert folder: %w", err)
		}
		if bumpVersion {
			if _, err := bumpStructureVersionTx(ctx, q, folder.UpdatedAt); err != nil {
				return err
			}
		}
		return nil
	})
}

// BumpStructureVersion increments the monotonic structure_version by 1 inside a write transaction.
func (s *Store) BumpStructureVersion(ctx context.Context, now time.Time) (int64, error) {
	var next int64
	err := s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		var bumpErr error
		next, bumpErr = bumpStructureVersionTx(ctx, q, now)
		return bumpErr
	})
	if err != nil {
		return 0, err
	}
	return next, nil
}

func (s *Store) UpdateFolder(ctx context.Context, folder domain.Folder) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		isPrivate := int64(0)
		if folder.IsPrivate {
			isPrivate = 1
		}
		n, err := q.UpdateFolder(ctx, sqlcgen.UpdateFolderParams{
			ParentID:  nullString(folder.ParentID),
			Name:      folder.Name,
			Icon:      folder.Icon,
			SortOrder: folder.SortOrder,
			IsPrivate: isPrivate,
			UpdatedAt: formatTime(folder.UpdatedAt),
			ID:        folder.ID,
		})
		if err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: sibling folder with name %q already exists", domain.ErrConflict, folder.Name)
			}
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: parent folder not found", domain.ErrNotFound)
			}
			return fmt.Errorf("update folder: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		if _, err := bumpStructureVersionTx(ctx, q, folder.UpdatedAt); err != nil {
			return err
		}
		return nil
	})
}

// ReorderFolders atomically updates parent_id and sort_order for all provided folders
// in a single write transaction and increments structure_version once.
func (s *Store) ReorderFolders(ctx context.Context, updates []domain.FolderOrderUpdate, updatedAt time.Time) error {
	if len(updates) == 0 {
		return nil
	}
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		ts := formatTime(updatedAt)
		for _, u := range updates {
			n, err := q.UpdateFolderParentAndOrder(ctx, sqlcgen.UpdateFolderParentAndOrderParams{
				ParentID:  nullString(u.ParentID),
				SortOrder: u.SortOrder,
				UpdatedAt: ts,
				ID:        u.ID,
			})
			if err != nil {
				if isUniqueConstraintErr(err) {
					return fmt.Errorf("%w: sibling folder name already exists under target parent", domain.ErrConflict)
				}
				if isForeignKeyConstraintErr(err) {
					return fmt.Errorf("%w: parent folder not found", domain.ErrNotFound)
				}
				return fmt.Errorf("reorder folder %s: %w", u.ID, err)
			}
			if n == 0 {
				return domain.ErrNotFound
			}
		}
		if _, err := bumpStructureVersionTx(ctx, q, updatedAt); err != nil {
			return err
		}
		return nil
	})
}

func (s *Store) DeleteFolder(ctx context.Context, id string, updatedAt time.Time) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		if _, err := q.GetFolderByID(ctx, id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("get folder before delete: %w", err)
		}
		childCount, err := q.CountChildFolders(ctx, sql.NullString{String: id, Valid: true})
		if err != nil {
			return fmt.Errorf("count child folders: %w", err)
		}
		if childCount > 0 {
			return fmt.Errorf("%w: folder has %d child folder(s); move or merge them first", domain.ErrConflict, childCount)
		}
		if err := q.ClearFolderFromItems(ctx, sqlcgen.ClearFolderFromItemsParams{
			UpdatedAt: formatTime(updatedAt),
			FolderID:  sql.NullString{String: id, Valid: true},
		}); err != nil {
			return fmt.Errorf("move folder items to inbox: %w", err)
		}
		n, err := q.DeleteFolder(ctx, id)
		if err != nil {
			return fmt.Errorf("delete folder: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		if _, err := bumpStructureVersionTx(ctx, q, updatedAt); err != nil {
			return err
		}
		return nil
	})
}

func (s *Store) MergeFolder(ctx context.Context, sourceID, targetID string, updatedAt time.Time) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		ts := formatTime(updatedAt)
		if err := q.MoveItemsBetweenFolders(ctx, sqlcgen.MoveItemsBetweenFoldersParams{
			TargetFolderID: sql.NullString{String: targetID, Valid: true},
			UpdatedAt:      ts,
			SourceFolderID: sql.NullString{String: sourceID, Valid: true},
		}); err != nil {
			return fmt.Errorf("move items during folder merge: %w", err)
		}
		if err := q.ReparentChildFolders(ctx, sqlcgen.ReparentChildFoldersParams{
			TargetParentID: sql.NullString{String: targetID, Valid: true},
			UpdatedAt:      ts,
			SourceParentID: sql.NullString{String: sourceID, Valid: true},
		}); err != nil {
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: child folder name collides with an existing folder in target", domain.ErrConflict)
			}
			return fmt.Errorf("reparent child folders during merge: %w", err)
		}
		if err := replaceSmartListIDTx(ctx, q, "folder_id", sourceID, targetID, ts); err != nil {
			return err
		}
		n, err := q.DeleteFolder(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("delete source folder after merge: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		if _, err := bumpStructureVersionTx(ctx, q, updatedAt); err != nil {
			return err
		}
		return nil
	})
}

func replaceSmartListIDTx(ctx context.Context, q *sqlcgen.Queries, fieldName, oldID, newID, updatedAt string) error {
	lists, err := q.ListSmartLists(ctx)
	if err != nil {
		return fmt.Errorf("list smartlists for id cascade: %w", err)
	}
	for _, sl := range lists {
		updated, changed := domain.RewriteSmartListASTID(sl.QueryAstJson, fieldName, oldID, newID)
		if !changed {
			continue
		}
		if err := q.UpdateSmartListQueryAST(ctx, sqlcgen.UpdateSmartListQueryASTParams{
			QueryAstJson: updated,
			UpdatedAt:    updatedAt,
			ID:           sl.ID,
		}); err != nil {
			return fmt.Errorf("cascade smartlist %s: %w", sl.ID, err)
		}
	}
	return nil
}

func mapFolder(row sqlcgen.Folder) (domain.Folder, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.Folder{}, err
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return domain.Folder{}, err
	}
	return domain.Folder{
		ID:        row.ID,
		ParentID:  nullStringPtr(row.ParentID),
		Name:      row.Name,
		Icon:      row.Icon,
		SortOrder: row.SortOrder,
		IsPrivate: row.IsPrivate != 0,
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}, nil
}
