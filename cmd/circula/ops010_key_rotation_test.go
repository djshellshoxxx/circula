package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/store"
)

// OPS-010: rotating the backup encryption key from K1 to K2 keeps old backups
// encrypted under K1 restorable with K1, requires K2 for new backups encrypted
// under K2, and rejects the wrong key with a clear error without creating a DB.
func TestOPS010BackupKeyRotation(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	ctx := context.Background()

	k1 := testKey(t)
	k2 := testKey(t)
	k1File := writeKeyFile(t, dir, "k1.key", k1)
	k2File := writeKeyFile(t, dir, "k2.key", k2)

	// Backup B1 under K1.
	bk1 := filepath.Join(dir, "bk1")
	_, path1, err := backupTo(ctx, encConfig(db, k1), bk1, "pre-rotation", nil)
	if err != nil {
		t.Fatalf("backup B1 under K1: %v", err)
	}

	// Mutate database after rotation so B1 and B2 are distinguishable.
	st, err := store.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO persons(id, login, password_hash, created_at) VALUES ('rot-p2', 'postrot@example.org', '!test', 1700000000000)`); err != nil {
		_ = st.Close()
		t.Fatalf("insert post-rotation row: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Rotate to K2 and take backup B2 under K2.
	bk2 := filepath.Join(dir, "bk2")
	_, path2, err := backupTo(ctx, encConfig(db, k2), bk2, "post-rotation", nil)
	if err != nil {
		t.Fatalf("backup B2 under K2: %v", err)
	}

	restoreDir := filepath.Join(dir, "restored")
	if err := os.MkdirAll(restoreDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// B1 restores cleanly with K1 and does NOT contain post-rotation data.
	r1 := filepath.Join(restoreDir, "b1-with-k1.db")
	var out, errOut bytes.Buffer
	if code := run([]string{"restore", "-allow-unsigned", "-database", r1, "-backup-encryption-key-file", k1File, path1}, &out, &errOut); code != exitOK {
		t.Fatalf("restore B1 with K1 failed: %d %s", code, errOut.String())
	}
	if n := countPostRot(t, ctx, r1); n != 0 {
		t.Fatalf("B1 contained %d post-rotation rows, want 0", n)
	}

	// B1 is rejected with K2 clearly and creates no DB file.
	r1Bad := filepath.Join(restoreDir, "b1-with-k2.db")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", "-allow-unsigned", "-database", r1Bad, "-backup-encryption-key-file", k2File, path1}, &out, &errOut); code == exitOK || !strings.Contains(errOut.String(), "wrong backup-encryption-key") {
		t.Fatalf("restore B1 with K2: code=%d stderr=%q", code, errOut.String())
	}
	if _, err := os.Stat(r1Bad); err == nil {
		t.Fatal("B1 restore with wrong key K2 created a database file")
	}

	// B2 restores cleanly with K2 and DOES contain post-rotation data.
	r2 := filepath.Join(restoreDir, "b2-with-k2.db")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", "-allow-unsigned", "-database", r2, "-backup-encryption-key-file", k2File, path2}, &out, &errOut); code != exitOK {
		t.Fatalf("restore B2 with K2 failed: %d %s", code, errOut.String())
	}
	if n := countPostRot(t, ctx, r2); n != 1 {
		t.Fatalf("B2 contained %d post-rotation rows, want 1", n)
	}

	// B2 is rejected with K1 clearly and creates no DB file.
	r2Bad := filepath.Join(restoreDir, "b2-with-k1.db")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", "-allow-unsigned", "-database", r2Bad, "-backup-encryption-key-file", k1File, path2}, &out, &errOut); code == exitOK || !strings.Contains(errOut.String(), "wrong backup-encryption-key") {
		t.Fatalf("restore B2 with K1: code=%d stderr=%q", code, errOut.String())
	}
	if _, err := os.Stat(r2Bad); err == nil {
		t.Fatal("B2 restore with old key K1 created a database file")
	}

	// Direct decryptTo error matches errBackupWrongKey.
	var sink bytes.Buffer
	if _, _, err := decryptTo(path2, &sink, k1); !errors.Is(err, errBackupWrongKey) {
		t.Fatalf("decryptTo(B2, K1) = %v, want errBackupWrongKey", err)
	}
	if _, _, err := decryptTo(path1, &sink, k2); !errors.Is(err, errBackupWrongKey) {
		t.Fatalf("decryptTo(B1, K2) = %v, want errBackupWrongKey", err)
	}
}

func countPostRot(t *testing.T, ctx context.Context, dbPath string) int {
	t.Helper()
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM persons WHERE id = 'rot-p2'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
