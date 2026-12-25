package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store"
)

func TestRunAdminUpdateAccountAndResetPassword(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "markhub.db")

	// Seed initial admin and establish an active session.
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	auth := core.NewAuth(st, nil, core.AuthOptions{})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "initial-secret-123"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}
	loginRes, err := auth.Login(ctx, core.LoginInput{
		Username: "ogas",
		Password: "initial-secret-123",
	})
	if err != nil {
		t.Fatalf("initial login: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("st.Close: %v", err)
	}

	// Missing both --new-user and --password fails.
	if err := runAdmin([]string{"update-account", "--data-dir", dataDir}); err == nil {
		t.Fatalf("expected error when neither --new-user nor --password is provided")
	}

	// Invalid whitespace-only --new-user fails.
	if err := runAdmin([]string{"update-account", "--data-dir", dataDir, "--new-user", "   "}); err == nil {
		t.Fatalf("expected error for whitespace-only --new-user")
	}

	// Rename username only via `admin update-account`.
	if err := runAdmin([]string{"update-account", "--data-dir", dataDir, "--new-user", "  ops_admin  "}); err != nil {
		t.Fatalf("admin update-account rename: %v", err)
	}

	st2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open 2: %v", err)
	}
	auth2 := core.NewAuth(st2, nil, core.AuthOptions{})
	if _, err := auth2.AuthenticateSession(ctx, loginRes.RawSessionToken); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected active session revoked after CLI update-account, got %v", err)
	}
	if _, err := auth2.Login(ctx, core.LoginInput{Username: "ogas", Password: "initial-secret-123"}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("login with old username: got %v, want ErrUnauthorized", err)
	}
	if _, err := auth2.Login(ctx, core.LoginInput{Username: "ops_admin", Password: "initial-secret-123"}); err != nil {
		t.Fatalf("login with new username: %v", err)
	}
	if err := st2.Close(); err != nil {
		t.Fatalf("st2.Close: %v", err)
	}

	// Update both username and password via `admin update-account`.
	if err := runAdmin([]string{
		"update-account",
		"--data-dir", dataDir,
		"--user", "ops_admin",
		"--new-user", "root_admin",
		"--password", "updated-secret-456",
	}); err != nil {
		t.Fatalf("admin update-account both: %v", err)
	}

	// Also verify `admin reset-password --new-user` updates both username and password.
	if err := runAdmin([]string{
		"reset-password",
		"--data-dir", dataDir,
		"--user", "root_admin",
		"--new-user", "recovery_admin",
		"--password", "recovered-pass-789",
	}); err != nil {
		t.Fatalf("admin reset-password with --new-user: %v", err)
	}

	st3, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open 3: %v", err)
	}
	defer func() { _ = st3.Close() }()
	auth3 := core.NewAuth(st3, nil, core.AuthOptions{})
	if _, err := auth3.Login(ctx, core.LoginInput{Username: "root_admin", Password: "updated-secret-456"}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("login with superseded credentials: got %v, want ErrUnauthorized", err)
	}
	if _, err := auth3.Login(ctx, core.LoginInput{Username: "recovery_admin", Password: "recovered-pass-789"}); err != nil {
		t.Fatalf("login with recovered credentials: %v", err)
	}
}
