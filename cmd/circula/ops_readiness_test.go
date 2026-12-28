package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/store"
)

// opsReadinessFlags configures a signed, synthetic-plaintext instance.
func opsReadinessFlags(t *testing.T, db string) []string {
	t.Helper()
	key := filepath.Join(t.TempDir(), "backup.key")
	if err := os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"-database", db, "-backup-key-file", key,
		"-backup-require-encryption=false", "-backup-allow-plaintext-synthetic=true"}
}

func runOps(args ...string) (int, string) {
	var out bytes.Buffer
	code := run(args, &out, &out)
	return code, out.String()
}

// E17: preflight rehearses pending migrations without changing the database,
// and reports a database it cannot migrate.
func TestMigratePreflight(t *testing.T) {
	db := seedV1Database(t, t.TempDir()) // schema v1 with ledger data
	before, _, err := fileSHA256(db)
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"migrate", "-preflight"}, opsReadinessFlags(t, db)...)
	code, out := runOps(args...)
	if code != exitOK || !strings.Contains(out, "0002_") || !strings.Contains(out, "preflight ok: rehearsal") {
		t.Fatalf("preflight: code %d\n%s", code, out)
	}
	if after, _, _ := fileSHA256(db); after != before {
		t.Fatal("preflight changed the database")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(db), "backups", tempDirPrefix+"*")); len(left) != 0 {
		t.Fatalf("rehearsal copy left behind: %v", left)
	}

	if err := os.WriteFile(db, bytes.Repeat([]byte("not a database "), 100), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := runOps(args...); code != exitFailure || !strings.Contains(out, "preflight blocked") {
		t.Fatalf("damaged database: code %d\n%s", code, out)
	}
}

// E01: a broken TLS pair is reported by -check-config, before any database work.
func TestCheckConfigRefusesUnloadableTLS(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"c.pem", "k.pem"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("not pem"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := append([]string{"serve", "-check-config", "-public-base-url", "https://x.test",
		"-tls-cert-file", filepath.Join(dir, "c.pem"), "-tls-key-file", filepath.Join(dir, "k.pem")},
		opsReadinessFlags(t, filepath.Join(dir, "c.db"))...)
	if code, out := runOps(args...); code != exitUsage || !strings.Contains(out, "setting tls-cert-file") {
		t.Fatalf("code %d\n%s", code, out)
	}
}

// E05: backup-status passes a fresh signed backup and flags a stale or altered one.
func TestBackupStatus(t *testing.T) {
	db := filepath.Join(t.TempDir(), "c.db")
	st, err := store.Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	flags := opsReadinessFlags(t, db)
	backups := filepath.Join(filepath.Dir(db), "backups")
	if err := ensurePrivateDir(backups); err != nil {
		t.Fatal(err)
	}
	status := append([]string{"backup-status"}, flags...)
	if code, out := runOps(status...); code != exitFailure || !strings.Contains(out, "no backup found") {
		t.Fatalf("empty: code %d\n%s", code, out)
	}
	if code, out := runOps(append(append([]string{"backup"}, flags...), backups)...); code != exitOK {
		t.Fatalf("backup: code %d\n%s", code, out)
	}
	if code, out := runOps(status...); code != exitOK || !strings.Contains(out, "signature: verified") {
		t.Fatalf("fresh: code %d\n%s", code, out)
	}
	if code, out := runOps(append(status, "-max-age", "1ns")...); code != exitFailure || !strings.Contains(out, "stale") {
		t.Fatalf("stale: code %d\n%s", code, out)
	}
	entries, err := listBackups(backups)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries %v, %v", entries, err)
	}
	f, err := os.OpenFile(entries[0].path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("x")
	_ = f.Close()
	if code, out := runOps(status...); code != exitFailure || !strings.Contains(out, "checksum") {
		t.Fatalf("altered: code %d\n%s", code, out)
	}
}

// E05: restore refuses an unsigned backup by default, so status must not call it healthy.
func TestBackupStatusUnsignedIsNotHealthy(t *testing.T) {
	db := filepath.Join(t.TempDir(), "c.db")
	st, err := store.Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	backups := filepath.Join(filepath.Dir(db), "backups")
	if err := ensurePrivateDir(backups); err != nil {
		t.Fatal(err)
	}
	flags := []string{"-database", db, "-backup-require-encryption=false", "-backup-allow-plaintext-synthetic=true"}
	if code, out := runOps(append(append([]string{"backup"}, flags...), backups)...); code != exitOK {
		t.Fatalf("backup: code %d\n%s", code, out)
	}
	code, out := runOps(append([]string{"backup-status"}, flags...)...)
	if code != exitFailure || !strings.Contains(out, "-allow-unsigned") {
		t.Fatalf("unsigned: code %d\n%s", code, out)
	}
}

// duet-716eee7257: after a schema-migrating upgrade, the newest backup is the
// older-schema pre-migration backup until a fresh backup is taken. backup-status
// must flag it instead of reporting status: ok, because restore refuses older schemas.
func TestBackupStatusFlagsOlderSchema(t *testing.T) {
	dir := t.TempDir()
	db := seedV1Database(t, dir)
	flags := opsReadinessFlags(t, db)

	if code, out := runOps(append([]string{"migrate"}, flags...)...); code != exitOK {
		t.Fatalf("migrate: code %d\n%s", code, out)
	}
	code, out := runOps(append([]string{"backup-status"}, flags...)...)
	if code != exitFailure {
		t.Fatalf("older-schema backup-status: want exitFailure, got code %d\n%s", code, out)
	}
	if !strings.Contains(out, "backup schema v1 is older than this binary") ||
		!strings.Contains(out, "fresh backup") || !strings.Contains(out, "older binary") {
		t.Fatalf("older-schema backup-status missing actionable problem:\n%s", out)
	}

	// Taking a fresh backup at the current schema restores healthy status.
	backups := filepath.Join(dir, "backups")
	if code, out := runOps(append(append([]string{"backup"}, flags...), backups)...); code != exitOK {
		t.Fatalf("fresh backup: code %d\n%s", code, out)
	}
	if code, out := runOps(append([]string{"backup-status"}, flags...)...); code != exitOK || !strings.Contains(out, "status: ok") {
		t.Fatalf("after fresh backup: code %d\n%s", code, out)
	}
}

// duet-716eee7257: restore of an older-schema backup should suggest running
// migrate on a copy only for plaintext backups, never for encrypted ones.
func TestRestoreOlderSchemaHintEncryptedVsPlaintext(t *testing.T) {
	t.Run("plaintext", func(t *testing.T) {
		dir := t.TempDir()
		db := seedV1Database(t, dir)
		flags := opsReadinessFlags(t, db)
		if code, out := runOps(append([]string{"migrate"}, flags...)...); code != exitOK {
			t.Fatalf("migrate: code %d\n%s", code, out)
		}
		entries, err := listBackups(filepath.Join(dir, "backups"))
		if err != nil || len(entries) != 1 {
			t.Fatalf("entries = %v, err = %v", entries, err)
		}
		restoreTarget := filepath.Join(t.TempDir(), "restored.db")
		restoreFlags := append([]string{"restore", "-database", restoreTarget, "-backup-dir", filepath.Join(dir, "backups")},
			flags[2:]...)
		restoreFlags = append(restoreFlags, entries[0].path)
		code, out := runOps(restoreFlags...)
		if code != exitFailure {
			t.Fatalf("plaintext older-schema restore: code %d\n%s", code, out)
		}
		if !strings.Contains(out, "backup schema v1 is older than this binary") ||
			!strings.Contains(out, "or run migrate on a copy first") {
			t.Fatalf("plaintext older-schema hint wrong:\n%s", out)
		}
	})

	t.Run("encrypted", func(t *testing.T) {
		dir := t.TempDir()
		db := seedV1Database(t, dir)
		signKey := filepath.Join(dir, "sign.key")
		if err := os.WriteFile(signKey, []byte(strings.Repeat("k", 32)), 0o600); err != nil {
			t.Fatal(err)
		}
		encKey := writeKeyFile(t, dir, "enc.key", testKey(t))
		flags := []string{"-database", db, "-backup-key-file", signKey, "-backup-encryption-key-file", encKey}
		if code, out := runOps(append([]string{"migrate"}, flags...)...); code != exitOK {
			t.Fatalf("encrypted migrate: code %d\n%s", code, out)
		}
		entries, err := listBackups(filepath.Join(dir, "backups"))
		if err != nil || len(entries) != 1 {
			t.Fatalf("entries = %v, err = %v", entries, err)
		}
		restoreTarget := filepath.Join(t.TempDir(), "restored.db")
		code, out := runOps("restore", "-database", restoreTarget, "-backup-dir", filepath.Join(dir, "backups"),
			"-backup-key-file", signKey, "-backup-encryption-key-file", encKey, entries[0].path)
		if code != exitFailure {
			t.Fatalf("encrypted older-schema restore: code %d\n%s", code, out)
		}
		if !strings.Contains(out, "backup schema v1 is older than this binary") ||
			!strings.Contains(out, "binary version that produced this encrypted backup") {
			t.Fatalf("encrypted older-schema hint wrong:\n%s", out)
		}
		if strings.Contains(out, "migrate on a copy") {
			t.Fatalf("encrypted older-schema restore must not suggest running migrate on a copy:\n%s", out)
		}
	})
}
