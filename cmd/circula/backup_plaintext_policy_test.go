package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Plaintext backups are restricted to synthetic development and testing
// (owner decision 2026-12-16, SEC-028). Without a backup-encryption-key a
// backup is refused unless backup-allow-plaintext-synthetic is set.

func TestPlaintextBackupRefusedByDefault(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	ctx := context.Background()
	cfg := testConfigFor(db)
	cfg.BackupAllowPlaintextSynthetic = false
	cfg.BackupRequireEncryption = true

	_, _, err := backupTo(ctx, cfg, filepath.Join(dir, "bk"), "manual", nil)
	if err == nil {
		t.Fatal("plaintext backup written without a key and without the synthetic opt-in")
	}
	for _, want := range []string{"backup-encryption-key", "backup-allow-plaintext-synthetic"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, "bk")); len(ents) != 0 {
		t.Errorf("refused backup left files behind: %d", len(ents))
	}

	var out, errOut bytes.Buffer
	code := run([]string{"backup", "-database", db, filepath.Join(dir, "bk2")}, &out, &errOut)
	if code == exitOK {
		t.Fatalf("cmd backup without key succeeded: %s", out.String())
	}
	if !strings.Contains(errOut.String(), "backup-encryption-key") || !strings.Contains(errOut.String(), "backup-allow-plaintext-synthetic") {
		t.Errorf("cmd backup refusal does not name the options: %s", errOut.String())
	}
}

func TestPlaintextBackupOptInWritesFlaggedManifestAndWarns(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	ctx := context.Background()
	cfg := testConfigFor(db)
	cfg.BackupAllowPlaintextSynthetic = true

	mf, path, err := backupTo(ctx, cfg, filepath.Join(dir, "bk"), "manual", nil)
	if err != nil {
		t.Fatalf("opt-in plaintext backup: %v", err)
	}
	if mf.Encrypted || !mf.Plaintext || mf.Purpose != syntheticPlaintextPurpose {
		t.Fatalf("manifest = encrypted=%t plaintext=%t purpose=%q", mf.Encrypted, mf.Plaintext, mf.Purpose)
	}
	m2, err := readManifest(path + ".manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if !m2.Plaintext || m2.Purpose != syntheticPlaintextPurpose {
		t.Fatalf("on-disk manifest lacks plaintext flag: %+v", m2)
	}

	dest := filepath.Join(dir, "bk-cmd")
	if err := os.MkdirAll(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := run([]string{"backup", "-database", db, "-backup-require-encryption=false", "-backup-allow-plaintext-synthetic=true", dest}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("cmd backup with opt-in: %d %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "WARNING") || !strings.Contains(errOut.String(), "plaintext") {
		t.Errorf("no plaintext warning on stderr: %s", errOut.String())
	}
}

func TestKeyPresentEncryptsRegardlessOfOptIn(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	ctx := context.Background()
	for _, optIn := range []bool{false, true} {
		cfg := encConfig(db, testKey(t))
		cfg.BackupAllowPlaintextSynthetic = optIn
		mf, _, err := backupTo(ctx, cfg, filepath.Join(dir, "bk", map[bool]string{false: "a", true: "b"}[optIn]), "manual", nil)
		if err != nil {
			t.Fatalf("opt-in=%t with key: %v", optIn, err)
		}
		if !mf.Encrypted || mf.Plaintext || mf.Purpose != "" {
			t.Errorf("opt-in=%t with key: encrypted=%t plaintext=%t purpose=%q", optIn, mf.Encrypted, mf.Plaintext, mf.Purpose)
		}
	}
}

func TestRestoreOldPlaintextBackupWarns(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	ctx := context.Background()
	cfg := testConfigFor(db)
	cfg.BackupAllowPlaintextSynthetic = true
	_, path, err := backupTo(ctx, cfg, filepath.Join(dir, "bk"), "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "r.db")
	var out, errOut bytes.Buffer
	code := run([]string{"restore", "-allow-unsigned", "-database", target, path}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("restore of plaintext backup with no key: %d %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "WARNING") || !strings.Contains(errOut.String(), "plaintext") {
		t.Errorf("no plaintext warning on restore: %s", errOut.String())
	}
}

func TestRequireEncryptionDefaultsTrueAndFalseNeedsOptIn(t *testing.T) {
	get := func(args ...string) (*Config, error) {
		t.Helper()
		c, _, err := resolveWith(t, args, baseEnv(t, nil))
		return c, err
	}
	c, err := get()
	if err != nil {
		t.Fatal(err)
	}
	if !c.BackupRequireEncryption {
		t.Error("backup-require-encryption is not true by default")
	}
	if c.BackupAllowPlaintextSynthetic {
		t.Error("plaintext backups allowed by default")
	}
	if _, err := get("-backup-require-encryption=false"); err == nil {
		t.Error("backup-require-encryption=false accepted without backup-allow-plaintext-synthetic")
	} else if !strings.Contains(err.Error(), "backup-allow-plaintext-synthetic") {
		t.Errorf("error does not name the opt-in: %v", err)
	}
	c, err = get("-backup-require-encryption=false", "-backup-allow-plaintext-synthetic=true")
	if err != nil {
		t.Fatalf("false with opt-in: %v", err)
	}
	if c.BackupRequireEncryption || !c.BackupAllowPlaintextSynthetic {
		t.Errorf("false with opt-in not honoured: require=%t optin=%t", c.BackupRequireEncryption, c.BackupAllowPlaintextSynthetic)
	}
}

func TestDefaultConfigWithoutKeyLoads(t *testing.T) {
	// The default requirement must not stop serve or other commands from
	// starting when no backups are taken; the refusal happens at backup time.
	if _, _, err := resolveWith(t, nil, baseEnv(t, nil)); err != nil {
		t.Fatalf("default config without key rejected at load: %v", err)
	}
}

// allowSyntheticPlaintext opts a test that drives the CLI into plaintext
// backups of synthetic data (SEC-028). It sets the environment the CLI reads,
// so the test takes the same path an operator's configuration would.
func allowSyntheticPlaintext(t *testing.T) {
	t.Helper()
	t.Setenv(envName("backup-require-encryption"), "false")
	t.Setenv(envName("backup-allow-plaintext-synthetic"), "true")
}

// SEC-028: the policy gate lives in snapshotWith, not only in its callers, so a
// keyless snapshot with no recorded purpose is refused rather than written in
// the clear.
func TestSnapshotWithRefusesPlaintextWithoutPurpose(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	ctx := context.Background()
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	cfg := testConfigFor(db)
	dest := filepath.Join(dir, "snap.db")
	ledger := func(ctx context.Context, p string) (LedgerSummary, error) { return verifyFile(ctx, p, cfg) }
	if _, err := snapshotWith(ctx, raw, dest, "manual", time.Now(), ledger, snapshotKeys{}); err == nil {
		t.Fatal("snapshotWith wrote a plaintext backup with no key and no purpose")
	}
	for _, p := range []string{dest, dest + ".manifest.json"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("refused snapshot left %s behind (stat err %v)", filepath.Base(p), err)
		}
	}
}

// SEC-028: with the default policy the scheduled backup refuses to write a
// plaintext file and reports why.
func TestScheduledBackupRefusedByDefaultWritesNothing(t *testing.T) {
	fx := newJobFixture(t)
	fx.cfg.BackupRequireEncryption = true
	fx.cfg.BackupAllowPlaintextSynthetic = false
	fx.cfg.BackupEncryptionKey = nil
	if err := fx.runner.backupNow(fx.ctx); err == nil {
		t.Fatal("scheduled backup without key or opt-in succeeded")
	} else if !strings.Contains(err.Error(), "backup-allow-plaintext-synthetic") {
		t.Errorf("scheduled refusal does not name the opt-in: %v", err)
	}
	if n := countBackupFiles(t, fx.cfg.BackupDir); n != 0 {
		t.Errorf("refused scheduled backup left %d files", n)
	}
}

// OPS-023 / SEC-028: the pre-migration gate refuses to back up in plaintext by
// default, so migration is not reached through that path.
func TestPreMigrationBackupRefusedByDefaultLeavesSchemaAlone(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	cfg := testConfigFor(db)
	cfg.BackupRequireEncryption = true
	cfg.BackupAllowPlaintextSynthetic = false
	state, err := inspectSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if state.Applied == 0 {
		t.Fatal("fixture has no recorded schema; the gate would not run")
	}
	before, err := inspectSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := preMigrationBackup(ctx, cfg, discardLogger(), newMetrics(time.Now().UTC()), state); err == nil {
		t.Fatal("pre-migration backup without key or opt-in succeeded")
	} else if !strings.Contains(err.Error(), "backup-allow-plaintext-synthetic") {
		t.Errorf("pre-migration refusal does not name the opt-in: %v", err)
	}
	after, err := inspectSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if after.Applied != before.Applied {
		t.Errorf("schema moved from %d to %d after refused gate", before.Applied, after.Applied)
	}
	if n := countBackupFiles(t, cfg.BackupDir); n != 0 {
		t.Errorf("refused pre-migration backup left %d files", n)
	}
}

// countBackupFiles counts entries in dir; a missing directory holds none.
func countBackupFiles(t *testing.T, dir string) int {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(ents)
}
