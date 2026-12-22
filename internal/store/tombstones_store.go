package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

func (s *Store) FindTombstone(ctx context.Context, platform, externalID, canonicalKey string) (domain.Tombstone, error) {
	if platform != "" && externalID != "" {
		row, err := s.readQ.GetTombstoneByPlatformExternalID(ctx, sqlcgen.GetTombstoneByPlatformExternalIDParams{
			Platform:   platform,
			ExternalID: sql.NullString{String: externalID, Valid: true},
		})
		if err == nil {
			return mapTombstone(row)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return domain.Tombstone{}, fmt.Errorf("find tombstone by external_id: %w", err)
		}
	}
	if canonicalKey != "" {
		row, err := s.readQ.GetTombstoneByCanonicalKey(ctx, canonicalKey)
		if err == nil {
			return mapTombstone(row)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return domain.Tombstone{}, fmt.Errorf("find tombstone by canonical_key: %w", err)
		}
	}
	return domain.Tombstone{}, domain.ErrNotFound
}

func (s *Store) ListTombstones(ctx context.Context, platform string, limit, offset int) ([]domain.Tombstone, int64, error) {
	total, err := s.readQ.CountTombstones(ctx, platform)
	if err != nil {
		return nil, 0, fmt.Errorf("count tombstones: %w", err)
	}
	if total == 0 {
		return []domain.Tombstone{}, 0, nil
	}
	rows, err := s.readQ.ListTombstones(ctx, sqlcgen.ListTombstonesParams{
		Platform:  platform,
		LimitVal:  int64(limit),
		OffsetVal: int64(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list tombstones: %w", err)
	}
	out := make([]domain.Tombstone, 0, len(rows))
	for _, r := range rows {
		t, err := mapTombstone(r)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, nil
}

func (s *Store) DeleteTombstone(ctx context.Context, id string) error {
	n, err := s.writeQ.DeleteTombstoneByID(ctx, id)
	if err != nil {
		return fmt.Errorf("delete tombstone: %w", err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func mapTombstone(row sqlcgen.Tombstone) (domain.Tombstone, error) {
	deletedAt, err := parseTime(row.DeletedAt)
	if err != nil {
		return domain.Tombstone{}, err
	}
	return domain.Tombstone{
		ID:            row.ID,
		CanonicalKey:  row.CanonicalKey,
		Platform:      row.Platform,
		ExternalID:    nullStringPtr(row.ExternalID),
		TitleSnapshot: row.TitleSnapshot,
		URLSnapshot:   row.UrlSnapshot,
		DeletedAt:     deletedAt,
	}, nil
}
