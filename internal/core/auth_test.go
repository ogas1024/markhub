package core_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/pquerna/otp/totp"
)

func newTestAuth(t *testing.T, nowFn func() time.Time) (*core.Auth, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, err := crypto.GenerateKeyHex()
	if err != nil {
		t.Fatalf("GenerateKeyHex: %v", err)
	}
	key, err := crypto.ParseKey(keyHex)
	if err != nil {
		t.Fatalf("ParseKey: %v", err)
	}
	box, err := crypto.NewSecretBox(key)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}

	auth := core.NewAuth(st, box, core.AuthOptions{
		Now:               nowFn,
		MaxLoginFailures:  3,
		RateLimitWindow:   10 * time.Minute,
		RateLimitBaseLock: 5 * time.Minute,
		RateLimitMaxLock:  30 * time.Minute,
		SessionTTL:        24 * time.Hour,
	})
	return auth, st
}

func TestAuthLoginRateLimitTOTPAndTokens(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cur := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	auth, _ := newTestAuth(t, func() time.Time { return cur })

	created, err := auth.EnsureInitialAdmin(ctx, "ogas", "correct-horse-battery")
	if err != nil || !created {
		t.Fatalf("EnsureInitialAdmin: created=%v err=%v", created, err)
	}
	// Second seed must be a no-op.
	createdAgain, err := auth.EnsureInitialAdmin(ctx, "other", "another-password")
	if err != nil || createdAgain {
		t.Fatalf("second EnsureInitialAdmin should be no-op: created=%v err=%v", createdAgain, err)
	}

	// Brute-force wrong password triggers rate limit after 3 failures.
	for i := range 3 {
		_, err := auth.Login(ctx, core.LoginInput{
			Username: "ogas",
			Password: "wrong-password",
			IP:       "1.2.3.4",
		})
		if !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("attempt %d: got %v, want ErrUnauthorized", i+1, err)
		}
	}
	if _, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas",
		Password: "correct-horse-battery",
		IP:       "1.2.3.4",
	}); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}

	// Advance past lockout window -> login succeeds.
	cur = cur.Add(6 * time.Minute)
	loginRes, err := auth.Login(ctx, core.LoginInput{
		Username:  "ogas",
		Password:  "correct-horse-battery",
		IP:        "1.2.3.4",
		UserAgent: "test-agent",
	})
	if err != nil {
		t.Fatalf("Login after lockout: %v", err)
	}

	principal, err := auth.AuthenticateSession(ctx, loginRes.RawSessionToken)
	if err != nil || !principal.IsWebSession() || principal.Actor != "ogas" {
		t.Fatalf("AuthenticateSession: principal=%+v err=%v", principal, err)
	}

	// Setup & enable TOTP 2FA.
	setup, err := auth.BeginTOTPSetup(ctx, principal)
	if err != nil || setup.Secret == "" || setup.OTPAuthURL == "" {
		t.Fatalf("BeginTOTPSetup: setup=%+v err=%v", setup, err)
	}
	code, err := totp.GenerateCode(setup.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	if err := auth.VerifyAndEnableTOTP(ctx, principal, code); err != nil {
		t.Fatalf("VerifyAndEnableTOTP: %v", err)
	}

	// Login without TOTP code must return ErrTOTPRequired.
	if _, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas",
		Password: "correct-horse-battery",
		IP:       "5.6.7.8",
	}); !errors.Is(err, domain.ErrTOTPRequired) {
		t.Fatalf("expected ErrTOTPRequired, got %v", err)
	}

	// Login with valid TOTP succeeds.
	code2, _ := totp.GenerateCode(setup.Secret, time.Now().UTC())
	if _, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas",
		Password: "correct-horse-battery",
		TOTPCode: code2,
		IP:       "5.6.7.8",
	}); err != nil {
		t.Fatalf("Login with TOTP: %v", err)
	}

	// Mint read_only and read_write API tokens; verify Web-Session-only redlines.
	roTok, err := auth.CreateAPIToken(ctx, principal, "readonly-cli", domain.ScopeReadOnly)
	if err != nil {
		t.Fatalf("CreateAPIToken RO: %v", err)
	}
	rwTok, err := auth.CreateAPIToken(ctx, principal, "claude-code", domain.ScopeReadWrite)
	if err != nil {
		t.Fatalf("CreateAPIToken RW: %v", err)
	}

	roP, err := auth.AuthenticateToken(ctx, roTok.RawToken)
	if err != nil || !roP.CanRead() || roP.CanWrite() || roP.IsWebSession() {
		t.Fatalf("RO principal mismatch: %+v err=%v", roP, err)
	}
	rwP, err := auth.AuthenticateToken(ctx, rwTok.RawToken)
	if err != nil || !rwP.CanRead() || !rwP.CanWrite() || rwP.IsWebSession() {
		t.Fatalf("RW principal mismatch: %+v err=%v", rwP, err)
	}

	// Even read_write API tokens must be forbidden from token/password/2FA administration.
	if _, err := auth.CreateAPIToken(ctx, rwP, "escalate", domain.ScopeReadWrite); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for API token creating token, got %v", err)
	}
	if err := auth.ChangePassword(ctx, rwP, "correct-horse-battery", "new-strong-pass"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for API token changing password, got %v", err)
	}

	// Revoke token -> immediately rejected.
	if err := auth.RevokeAPIToken(ctx, principal, rwTok.Token.ID); err != nil {
		t.Fatalf("RevokeAPIToken: %v", err)
	}
	if _, err := auth.AuthenticateToken(ctx, rwTok.RawToken); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized after revoke, got %v", err)
	}

	// Disable TOTP.
	code3, _ := totp.GenerateCode(setup.Secret, time.Now().UTC())
	if err := auth.DisableTOTP(ctx, principal, "correct-horse-battery", code3); err != nil {
		t.Fatalf("DisableTOTP: %v", err)
	}

	// Password reset via CLI invalidates active sessions.
	if err := auth.ResetAdminPassword(ctx, "ogas", "brand-new-secret"); err != nil {
		t.Fatalf("ResetAdminPassword: %v", err)
	}
	if _, err := auth.AuthenticateSession(ctx, loginRes.RawSessionToken); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected old session invalidated after password reset, got %v", err)
	}
}

func TestAuthChangeUsernameAndCLIUpdateAccount(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cur := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	auth, _ := newTestAuth(t, func() time.Time { return cur })

	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "correct-horse-battery"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}

	loginRes, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas",
		Password: "correct-horse-battery",
		IP:       "10.0.0.1",
	})
	if err != nil {
		t.Fatalf("initial login: %v", err)
	}
	principal, err := auth.AuthenticateSession(ctx, loginRes.RawSessionToken)
	if err != nil {
		t.Fatalf("AuthenticateSession: %v", err)
	}

	// API tokens (even read_write) must be rejected.
	rwTok, err := auth.CreateAPIToken(ctx, principal, "agent-rw", domain.ScopeReadWrite)
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	rwP, err := auth.AuthenticateToken(ctx, rwTok.RawToken)
	if err != nil {
		t.Fatalf("AuthenticateToken: %v", err)
	}
	if _, err := auth.ChangeUsername(ctx, rwP, "correct-horse-battery", "hijacked"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for API token, got %v", err)
	}

	// Invalid inputs must return ErrInvalidInput.
	for _, bad := range []string{"", "   ", "has space", "bad\nname", strings.Repeat("a", 65), "ogas"} {
		if _, err := auth.ChangeUsername(ctx, principal, "correct-horse-battery", bad); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("ChangeUsername(%q): got %v, want ErrInvalidInput", bad, err)
		}
	}

	// Wrong current password must return ErrUnauthorized.
	if _, err := auth.ChangeUsername(ctx, principal, "wrong-password", "ogas_v2"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("wrong password: got %v, want ErrUnauthorized", err)
	}

	// Lock out target username via failed logins before renaming to verify rate-limiter reset.
	for range 3 {
		_, _ = auth.Login(ctx, core.LoginInput{
			Username: "ogas_v2",
			Password: "wrong-password",
			IP:       "10.0.0.2",
		})
	}
	if _, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas_v2",
		Password: "wrong-password",
		IP:       "10.0.0.3",
	}); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("expected target username locked before rename, got %v", err)
	}

	// Valid rename with surrounding whitespace trimmed.
	updatedID, err := auth.ChangeUsername(ctx, principal, "correct-horse-battery", "  ogas_v2  ")
	if err != nil {
		t.Fatalf("ChangeUsername valid: %v", err)
	}
	if updatedID.Actor != "ogas_v2" || updatedID.AuthMethod != domain.AuthMethodSession || updatedID.Scope != "admin" {
		t.Fatalf("unexpected updated identity: %+v", updatedID)
	}

	// Existing session remains valid and resolves the new username immediately.
	pAfter, err := auth.AuthenticateSession(ctx, loginRes.RawSessionToken)
	if err != nil || pAfter.Actor != "ogas_v2" {
		t.Fatalf("AuthenticateSession after rename: principal=%+v err=%v", pAfter, err)
	}
	meAfter, err := auth.GetMe(ctx, pAfter)
	if err != nil || meAfter.Actor != "ogas_v2" {
		t.Fatalf("GetMe after rename: me=%+v err=%v", meAfter, err)
	}

	// Old username fails login; new username succeeds (even though user bucket was previously locked).
	if _, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas",
		Password: "correct-horse-battery",
		IP:       "10.0.0.4",
	}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("login with old username: got %v, want ErrUnauthorized", err)
	}
	if _, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas_v2",
		Password: "correct-horse-battery",
		IP:       "10.0.0.5",
	}); err != nil {
		t.Fatalf("login with new username failed: %v", err)
	}

	// CLI UpdateAdminAccount: rename only invalidates existing sessions.
	if _, err := auth.UpdateAdminAccount(ctx, core.UpdateAdminAccountInput{}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("empty UpdateAdminAccount: got %v, want ErrInvalidInput", err)
	}
	if _, err := auth.UpdateAdminAccount(ctx, core.UpdateAdminAccountInput{NewUsername: "ogas_v2"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("unchanged UpdateAdminAccount: got %v, want ErrInvalidInput", err)
	}
	cliUser, err := auth.UpdateAdminAccount(ctx, core.UpdateAdminAccountInput{
		NewUsername: "  cli_admin  ",
	})
	if err != nil || cliUser.Username != "cli_admin" {
		t.Fatalf("CLI rename: user=%+v err=%v", cliUser, err)
	}
	if _, err := auth.AuthenticateSession(ctx, loginRes.RawSessionToken); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected active session revoked after CLI account update, got %v", err)
	}
	if _, err := auth.Login(ctx, core.LoginInput{
		Username: "cli_admin",
		Password: "correct-horse-battery",
		IP:       "10.0.0.6",
	}); err != nil {
		t.Fatalf("login with CLI-renamed username: %v", err)
	}
}
