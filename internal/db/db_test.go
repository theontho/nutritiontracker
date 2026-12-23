package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenInitSchemaAndEnsureFTS(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer conn.Close()

	if err := InitSchema(ctx, conn, 1); err != nil {
		t.Fatalf("InitSchema failed: %v", err)
	}
	if err := EnsureFTS(ctx, conn); err != nil {
		t.Fatalf("EnsureFTS failed: %v", err)
	}
	// Idempotent second call
	if err := EnsureFTS(ctx, conn); err != nil {
		t.Fatalf("second EnsureFTS failed: %v", err)
	}

	var journalMode string
	if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q", journalMode)
	}

	var fk int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	var sourceCount int
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM food_sources").Scan(&sourceCount); err != nil {
		t.Fatal(err)
	}
	if sourceCount != 18 {
		t.Fatalf("expected 18 seeded food_sources, got %d", sourceCount)
	}

	var userCount int
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE id = 1").Scan(&userCount); err != nil {
		t.Fatal(err)
	}
	if userCount != 1 {
		t.Fatalf("expected default user 1, got count %d", userCount)
	}
}
