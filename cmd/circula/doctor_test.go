package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/store"
)

func TestDoctorHealthyInstanceJSONAndText(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}

	encSecret := "enc-key-material-very-secret-0123456789"
	signSecret := "sign-key-material-very-secret-9876543210"
	anchorSecret := "anchor-key-material-very-secret-55555555"
	metricsSecret := "metrics-bearer-secret-token-77777777"
	encFile := writeSecret(t, encSecret, 0o600)
	signFile := writeSecret(t, signSecret, 0o600)
	anchorFile := writeSecret(t, anchorSecret, 0o600)
	metricsFile := writeSecret(t, metricsSecret, 0o600)

	// Take a verified encrypted + signed backup so backup readiness passes cleanly.
	cfg := &Config{
		Database:                db,
		BackupDir:               bkDir,
		BackupInterval:          24 * time.Hour,
		BackupRetainDaily:       30,
		BackupRetainMonthly:     12,
		BackupRequireEncryption: true,
		BackupEncryptionKey:     []byte(encSecret),
		BackupKey:               []byte(signSecret),
		AuditAnchorKey:          []byte(anchorSecret),
		MetricsToken:            metricsSecret,
		CookieSecure:            true,
		Listen:                  "127.0.0.1:8080",
		PublicBaseURL:           "https://circula.example.test",
	}
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(bkDir, backupFileNameFor(cfg, policyTestNow.Add(-time.Hour)))
	_, err = snapshotWith(context.Background(), raw, dest, "scheduled", policyTestNow.Add(-time.Hour),
		func(ctx context.Context, p string) (LedgerSummary, error) { return verifyFile(ctx, p, cfg) },
		snapshotKeys{
			Sign:               cfg.BackupKey,
			Encrypt:            cfg.BackupEncryptionKey,
			RollbackAnchorPath: RollbackAnchorPath(bkDir),
		})
	_ = raw.Close()
	if err != nil {
		t.Fatalf("snapshotWith: %v", err)
	}

	dbHashBefore := sha(t, db)
	rep := runDoctor(context.Background(), cfg, true, policyTestNow)
	if rep.FailCount != 0 {
		t.Fatalf("healthy doctor had %d failure(s): %+v", rep.FailCount, rep.Checks)
	}
	if !strings.Contains(rep.AuditTrustNotice, "audit-anchor verify") {
		t.Errorf("missing audit-anchor trust notice: %q", rep.AuditTrustNotice)
	}
	if dbHashAfter := sha(t, db); dbHashAfter != dbHashBefore {
		t.Fatal("doctor modified database bytes")
	}
	if _, err := os.Stat(lockPath(db)); !os.IsNotExist(err) {
		t.Fatalf("doctor created lock file: %v", err)
	}

	// Verify CLI JSON & text output never leak any secret values.
	for _, flagArgs := range [][]string{
		{"doctor", "-database", db, "-backup-dir", bkDir, "-backup-encryption-key-file", encFile, "-backup-key-file", signFile, "-audit-anchor-key-file", anchorFile, "-metrics-token-file", metricsFile, "-json"},
		{"doctor", "-database", db, "-backup-dir", bkDir, "-backup-encryption-key-file", encFile, "-backup-key-file", signFile, "-audit-anchor-key-file", anchorFile, "-metrics-token-file", metricsFile},
	} {
		var out, errOut bytes.Buffer
		// Note: CLI uses real clock, so the policyTestNow backup looks old to CLI wall-clock;
		// we still check secret redaction and JSON validity regardless of stale-backup exit code.
		_ = run(flagArgs, &out, &errOut)
		combined := out.String() + errOut.String()
		for _, secret := range []string{encSecret, signSecret, anchorSecret, metricsSecret} {
			if strings.Contains(combined, secret) {
				t.Fatalf("doctor leaked secret %q in output", secret)
			}
		}
		if flagArgs[len(flagArgs)-1] == "-json" {
			var parsed doctorReport
			if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
				t.Fatalf("invalid doctor JSON: %v\n%s", err, out.String())
			}
			for k, v := range parsed.Secrets {
				if v != "<set>" && v != "<unset>" {
					t.Errorf("secret %s has non-redacted value %q", k, v)
				}
			}
		}
	}
}

func TestDoctorDetectsFailuresWarningsAndLockProbe(t *testing.T) {
	allowSyntheticPlaintext(t)
	ctx := context.Background()

	// Invalid config -> exitUsage (2).
	var out, errOut bytes.Buffer
	if code := run([]string{"doctor", "-database", filepath.Join(t.TempDir(), "x.db"), "-listen", "bad-listen"}, &out, &errOut); code != exitUsage {
		t.Fatalf("invalid config code = %d, want %d", code, exitUsage)
	}

	// Interrupted restore -> FAIL (exit 1).
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	if err := os.WriteFile(db+restoreMarkerSuffix, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"doctor", "-database", db, "-json"}, &out, &errOut); code != exitFailure {
		t.Fatalf("interrupted restore code = %d, want %d; out=%s err=%s", code, exitFailure, out.String(), errOut.String())
	}
	var irRep doctorReport
	if err := json.Unmarshal(out.Bytes(), &irRep); err != nil {
		t.Fatal(err)
	}
	if irRep.FailCount == 0 {
		t.Fatalf("expected FAIL for interrupted restore: %+v", irRep.Checks)
	}
	_ = os.Remove(db + restoreMarkerSuffix)

	// Hold writer lock without blocking doctor; check warnings for cookie-secure=false,
	// allow-insecure-http=true, proxyWarning, maintenance file, stale work dir, wide perms.
	lock, err := acquireLock(lockPath(db))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()

	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bkDir, tempDirPrefix+"orphan1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(maintenancePath(db), []byte("300\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(db, 0o644)
		_ = os.Chmod(bkDir, 0o755)
	}

	cfg := testConfigFor(db)
	cfg.BackupDir = bkDir
	cfg.BackupInterval = 24 * time.Hour
	cfg.Listen = "127.0.0.1:8080"
	cfg.PublicBaseURL = "https://circula.example.test"
	cfg.CookieSecure = false
	cfg.AllowInsecureHTTP = true

	rep := runDoctor(ctx, cfg, true, policyTestNow)
	find := func(name string) *doctorCheck {
		for i := range rep.Checks {
			if rep.Checks[i].Name == name {
				return &rep.Checks[i]
			}
		}
		return nil
	}
	if c := find("writer-lock"); c == nil || !strings.Contains(c.Summary, "held") {
		t.Errorf("writer-lock check = %+v, want held", c)
	}
	for _, warnName := range []string{"cookie-secure", "allow-insecure-http", "reverse-proxy", "maintenance-mode", "stale-work-dirs"} {
		if c := find(warnName); c == nil || c.Status != statusWarn {
			t.Errorf("check %s = %+v, want WARN", warnName, c)
		}
	}
	if runtime.GOOS != "windows" {
		if c := find("database-file"); c == nil || c.Status != statusWarn {
			t.Errorf("wide database perms = %+v, want WARN", c)
		}
		if c := find("backup-dir"); c == nil || c.Status != statusWarn {
			t.Errorf("wide backup-dir perms = %+v, want WARN", c)
		}
	}

	// Stale backup (> backup-interval + 2h) -> FAIL.
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	staleAt := policyTestNow.Add(-48 * time.Hour)
	dest := filepath.Join(bkDir, backupFileNameFor(cfg, staleAt))
	_, err = snapshotWith(ctx, raw, dest, "scheduled", staleAt,
		func(ctx context.Context, p string) (LedgerSummary, error) { return verifyFile(ctx, p, cfg) },
		snapshotKeys{Purpose: syntheticPlaintextPurpose})
	_ = raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	staleRep := runDoctor(ctx, cfg, false, policyTestNow)
	foundStaleFail := false
	for _, c := range staleRep.Checks {
		if c.Name == "backup-freshness" && c.Status == statusFail {
			foundStaleFail = true
		}
	}
	if !foundStaleFail {
		t.Errorf("expected backup-freshness FAIL for 48h old backup: %+v", staleRep.Checks)
	}

	// Older schema v1 -> WARN for pending migrations, never mutates schema.
	oldDir := t.TempDir()
	oldDB := filepath.Join(oldDir, "v1.db")
	st, err := store.OpenAtVersion(ctx, oldDB, 1)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	oldCfg := testConfigFor(oldDB)
	oldRep := runDoctor(ctx, oldCfg, false, policyTestNow)
	foundSchemaWarn := false
	for _, c := range oldRep.Checks {
		if c.Name == "schema-version" && c.Status == statusWarn {
			foundSchemaWarn = true
		}
	}
	if !foundSchemaWarn {
		t.Errorf("expected schema-version WARN for v1 DB: %+v", oldRep.Checks)
	}
	after, err := store.InspectSchemaReadOnly(ctx, oldDB)
	if err != nil || after.Applied != 1 {
		t.Fatalf("doctor migrated DB: schema=%+v err=%v", after, err)
	}
}
