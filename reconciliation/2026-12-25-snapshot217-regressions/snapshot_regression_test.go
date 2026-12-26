package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestOPS217SnapshotMissingSourceReadOnly asserts that a snapshot helper advertised
// as read-only cannot turn a missing input into a successful empty database.
func TestOPS217SnapshotMissingSourceReadOnly(t *testing.T) {
	ctx := context.Background()
	dir := snap217TempDir(t)
	src := filepath.Join(dir, "missing-source.db")
	dest := filepath.Join(dir, "snapshot.db")
	snap217RequireAbsent(t, src)
	snap217RequireAbsent(t, dest)

	snapshotErr := snapshotReadOnlyForCheck(ctx, src, dest)
	info, statErr := os.Lstat(src)
	if errors.Is(statErr, os.ErrNotExist) {
		if snapshotErr == nil {
			t.Fatal("SNAP217_SETUP_FAILURE: missing source remained absent but snapshot helper returned nil")
		}
		return
	}
	if statErr != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: inspect source after snapshot: %v", statErr)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("SNAP217_SETUP_FAILURE: newly created source is not a regular file: %v", info.Mode())
	}
	if snapshotErr != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: source was created but helper returned an error: %v", snapshotErr)
	}
	destBytes := snap217RequireValidSQLite(t, ctx, dest)
	t.Fatalf("SNAP217_CREATED_SOURCE: helper returned nil and a valid snapshot after creating the previously absent regular source; source_bytes=%d dest_bytes=%d", info.Size(), destBytes)
}

// TestOPS217SnapshotExistingSourceControl demonstrates that the same snapshot
// helper can preserve a real synthetic value without changing its source bytes.
func TestOPS217SnapshotExistingSourceControl(t *testing.T) {
	ctx := context.Background()
	dir := snap217TempDir(t)
	src := filepath.Join(dir, "source.db")
	dest := filepath.Join(dir, "snapshot.db")
	snap217RequireAbsent(t, src)
	snap217RequireAbsent(t, dest)

	db, err := openRaw(src)
	if err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: open synthetic source: %v", err)
	}
	if _, err := db.ExecContext(ctx, "CREATE TABLE snap217_control (value INTEGER NOT NULL)"); err != nil {
		_ = db.Close()
		t.Fatalf("SNAP217_SETUP_FAILURE: create synthetic table: %v", err)
	}
	const want = 217
	if _, err := db.ExecContext(ctx, "INSERT INTO snap217_control (value) VALUES (?)", want); err != nil {
		_ = db.Close()
		t.Fatalf("SNAP217_SETUP_FAILURE: insert synthetic value: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: close synthetic source before baseline: %v", err)
	}
	before := snap217SQLiteBytes(t, src)

	if err := snapshotReadOnlyForCheck(ctx, src, dest); err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: snapshot existing synthetic source: %v", err)
	}
	snap217RequireValidSQLite(t, ctx, dest)
	snapshot, err := openReadOnly(dest)
	if err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: open control snapshot read-only: %v", err)
	}
	var got int
	queryErr := snapshot.QueryRowContext(ctx, "SELECT value FROM snap217_control").Scan(&got)
	closeErr := snapshot.Close()
	if queryErr != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: query synthetic value from snapshot: %v", queryErr)
	}
	if closeErr != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: close control snapshot: %v", closeErr)
	}
	if got != want {
		t.Fatalf("SNAP217_SETUP_FAILURE: snapshot value = %d; want %d", got, want)
	}
	after := snap217SQLiteBytes(t, src)
	if !bytes.Equal(before, after) {
		t.Fatal("SNAP217_SETUP_FAILURE: snapshot changed existing source bytes")
	}
	t.Log("SNAP217_CONTROL_OK: synthetic value preserved and closed source bytes unchanged")
}

func snap217TempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "circula-snap217-")
	if err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: create temporary fixture directory: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatalf("SNAP217_SETUP_FAILURE: remove temporary fixtures: %v", err)
		}
	})
	return dir
}

func snap217RequireAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SNAP217_SETUP_FAILURE: expected absent fixture %q; stat error = %v", path, err)
	}
}

func snap217SQLiteBytes(t *testing.T, path string) []byte {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: inspect SQLite fixture %q: %v", path, err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("SNAP217_SETUP_FAILURE: SQLite fixture %q is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: read SQLite fixture %q: %v", path, err)
	}
	if !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
		t.Fatalf("SNAP217_SETUP_FAILURE: fixture %q has %d bytes and lacks the SQLite header", path, len(data))
	}
	return data
}

func snap217RequireValidSQLite(t *testing.T, ctx context.Context, path string) int {
	t.Helper()
	data := snap217SQLiteBytes(t, path)
	db, err := openReadOnly(path)
	if err != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: open snapshot read-only for integrity check: %v", err)
	}
	var result string
	queryErr := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result)
	var schemaObjects int
	schemaErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema").Scan(&schemaObjects)
	closeErr := db.Close()
	if queryErr != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: snapshot integrity check: %v", queryErr)
	}
	if closeErr != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: close snapshot integrity check: %v", closeErr)
	}
	if schemaErr != nil {
		t.Fatalf("SNAP217_SETUP_FAILURE: read snapshot schema: %v", schemaErr)
	}
	if result != "ok" {
		t.Fatalf("SNAP217_SETUP_FAILURE: snapshot integrity check = %q; want ok", result)
	}
	return len(data)
}
