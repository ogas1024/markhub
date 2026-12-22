package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ogas1024/markhub/internal/store"
)

func TestOpenMigrationsAndFTS5Trigram(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "markhub.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	cnt, err := st.CountAdminUsers(ctx)
	if err != nil {
		t.Fatalf("CountAdminUsers: %v", err)
	}
	if cnt != 0 {
		t.Fatalf("expected 0 admin users initially, got %d", cnt)
	}

	// Re-opening must be idempotent across migrations.
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer func() { _ = st2.Close() }()
}
