package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

func (s *Store) CountAdminUsers(ctx context.Context) (int64, error) {
	return s.readQ.CountAdminUsers(ctx)
}

func (s *Store) GetFirstAdminUser(ctx context.Context) (domain.AdminUser, error) {
	row, err := s.readQ.GetFirstAdminUser(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AdminUser{}, domain.ErrNotFound
		}
		return domain.AdminUser{}, fmt.Errorf("get first admin user: %w", err)
	}
	return mapAdminUser(row)
}

func (s *Store) GetAdminUserByUsername(ctx context.Context, username string) (domain.AdminUser, error) {
	row, err := s.readQ.GetAdminUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AdminUser{}, domain.ErrNotFound
		}
		return domain.AdminUser{}, fmt.Errorf("get admin user by username: %w", err)
	}
	return mapAdminUser(row)
}

func (s *Store) GetAdminUserByID(ctx context.Context, id string) (domain.AdminUser, error) {
	row, err := s.readQ.GetAdminUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AdminUser{}, domain.ErrNotFound
		}
		return domain.AdminUser{}, fmt.Errorf("get admin user by id: %w", err)
	}
	return mapAdminUser(row)
}

func (s *Store) CreateAdminUser(ctx context.Context, user domain.AdminUser) error {
	return s.writeQ.InsertAdminUser(ctx, sqlcgen.InsertAdminUserParams{
		ID:           user.ID,
		Username:     user.Username,
		PasswordHash: user.PasswordHash,
		CreatedAt:    formatTime(user.CreatedAt),
		UpdatedAt:    formatTime(user.UpdatedAt),
	})
}

func (s *Store) UpdateAdminUsername(ctx context.Context, userID, username string, updatedAt time.Time) error {
	return s.writeQ.UpdateAdminUsername(ctx, sqlcgen.UpdateAdminUsernameParams{
		ID:        userID,
		Username:  username,
		UpdatedAt: formatTime(updatedAt),
	})
}

func (s *Store) UpdateAdminPassword(ctx context.Context, userID, passwordHash string, updatedAt time.Time) error {
	return s.writeQ.UpdateAdminPassword(ctx, sqlcgen.UpdateAdminPasswordParams{
		ID:           userID,
		PasswordHash: passwordHash,
		UpdatedAt:    formatTime(updatedAt),
	})
}

func (s *Store) SetAdminTOTPSecret(ctx context.Context, userID string, secretEnc []byte, updatedAt time.Time) error {
	return s.writeQ.SetAdminTOTPSecret(ctx, sqlcgen.SetAdminTOTPSecretParams{
		ID:            userID,
		TotpSecretEnc: secretEnc,
		UpdatedAt:     formatTime(updatedAt),
	})
}

func (s *Store) EnableAdminTOTP(ctx context.Context, userID string, updatedAt time.Time) error {
	return s.writeQ.EnableAdminTOTP(ctx, sqlcgen.EnableAdminTOTPParams{
		ID:        userID,
		UpdatedAt: formatTime(updatedAt),
	})
}

func (s *Store) DisableAdminTOTP(ctx context.Context, userID string, updatedAt time.Time) error {
	return s.writeQ.DisableAdminTOTP(ctx, sqlcgen.DisableAdminTOTPParams{
		ID:        userID,
		UpdatedAt: formatTime(updatedAt),
	})
}

func (s *Store) CreateSession(ctx context.Context, sess domain.Session) error {
	return s.writeQ.InsertSession(ctx, sqlcgen.InsertSessionParams{
		ID:         sess.ID,
		UserID:     sess.UserID,
		UserAgent:  sess.UserAgent,
		Ip:         sess.IP,
		ExpiresAt:  formatTime(sess.ExpiresAt),
		LastSeenAt: formatTime(sess.LastSeenAt),
		CreatedAt:  formatTime(sess.CreatedAt),
	})
}

func (s *Store) GetSessionByID(ctx context.Context, id string) (domain.Session, error) {
	row, err := s.readQ.GetSessionByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Session{}, domain.ErrNotFound
		}
		return domain.Session{}, fmt.Errorf("get session: %w", err)
	}
	expiresAt, err := parseTime(row.ExpiresAt)
	if err != nil {
		return domain.Session{}, err
	}
	lastSeenAt, err := parseTime(row.LastSeenAt)
	if err != nil {
		return domain.Session{}, err
	}
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.Session{}, err
	}
	return domain.Session{
		ID:         row.ID,
		UserID:     row.UserID,
		UserAgent:  row.UserAgent,
		IP:         row.Ip,
		ExpiresAt:  expiresAt,
		LastSeenAt: lastSeenAt,
		CreatedAt:  createdAt,
	}, nil
}

func (s *Store) TouchSession(ctx context.Context, id string, at time.Time) error {
	return s.writeQ.TouchSession(ctx, sqlcgen.TouchSessionParams{
		ID:         id,
		LastSeenAt: formatTime(at),
	})
}

func (s *Store) DeleteSession(ctx context.Context, id string) error {
	return s.writeQ.DeleteSession(ctx, id)
}

func (s *Store) DeleteSessionsByUser(ctx context.Context, userID string) error {
	return s.writeQ.DeleteSessionsByUser(ctx, userID)
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	return s.writeQ.DeleteExpiredSessions(ctx, formatTime(now))
}

func (s *Store) CreateAPIToken(ctx context.Context, tok domain.APIToken) error {
	return s.writeQ.InsertAPIToken(ctx, sqlcgen.InsertAPITokenParams{
		ID:          tok.ID,
		Name:        tok.Name,
		Scope:       string(tok.Scope),
		TokenPrefix: tok.TokenPrefix,
		TokenHash:   tok.TokenHash,
		CreatedAt:   formatTime(tok.CreatedAt),
	})
}

func (s *Store) ListAPITokens(ctx context.Context) ([]domain.APIToken, error) {
	rows, err := s.readQ.ListAPITokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	out := make([]domain.APIToken, 0, len(rows))
	for _, r := range rows {
		createdAt, err := parseTime(r.CreatedAt)
		if err != nil {
			return nil, err
		}
		lastUsedAt, err := parseNullTime(r.LastUsedAt)
		if err != nil {
			return nil, err
		}
		revokedAt, err := parseNullTime(r.RevokedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, domain.APIToken{
			ID:          r.ID,
			Name:        r.Name,
			Scope:       domain.TokenScope(r.Scope),
			TokenPrefix: r.TokenPrefix,
			LastUsedAt:  lastUsedAt,
			CreatedAt:   createdAt,
			RevokedAt:   revokedAt,
		})
	}
	return out, nil
}

func (s *Store) GetActiveAPITokenByHash(ctx context.Context, tokenHash string) (domain.APIToken, error) {
	row, err := s.readQ.GetActiveAPITokenByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.APIToken{}, domain.ErrNotFound
		}
		return domain.APIToken{}, fmt.Errorf("get active api token: %w", err)
	}
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.APIToken{}, err
	}
	lastUsedAt, err := parseNullTime(row.LastUsedAt)
	if err != nil {
		return domain.APIToken{}, err
	}
	revokedAt, err := parseNullTime(row.RevokedAt)
	if err != nil {
		return domain.APIToken{}, err
	}
	return domain.APIToken{
		ID:          row.ID,
		Name:        row.Name,
		Scope:       domain.TokenScope(row.Scope),
		TokenPrefix: row.TokenPrefix,
		TokenHash:   row.TokenHash,
		LastUsedAt:  lastUsedAt,
		CreatedAt:   createdAt,
		RevokedAt:   revokedAt,
	}, nil
}

func (s *Store) TouchAPIToken(ctx context.Context, id string, at time.Time) error {
	return s.writeQ.TouchAPIToken(ctx, sqlcgen.TouchAPITokenParams{
		ID:         id,
		LastUsedAt: sql.NullString{String: formatTime(at), Valid: true},
	})
}

func (s *Store) RevokeAPIToken(ctx context.Context, id string, revokedAt time.Time) error {
	n, err := s.writeQ.RevokeAPIToken(ctx, sqlcgen.RevokeAPITokenParams{
		ID:        id,
		RevokedAt: sql.NullString{String: formatTime(revokedAt), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("revoke api token: %w", err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func mapAdminUser(row sqlcgen.AdminUser) (domain.AdminUser, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.AdminUser{}, err
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return domain.AdminUser{}, err
	}
	return domain.AdminUser{
		ID:            row.ID,
		Username:      row.Username,
		PasswordHash:  row.PasswordHash,
		TOTPSecretEnc: row.TotpSecretEnc,
		TOTPEnabled:   row.TotpEnabled != 0,
		CreatedAt:     createdAt,
		UpdatedAt:     updatedAt,
	}, nil
}
