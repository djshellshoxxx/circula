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

	"github.com/djshellshoxxx/circula/internal/store"
)

func TestDBCheckHealthyAndVerifyLedgerWhileLocked(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedDatabase(t, dir)

	// Hold writer lock (simulating a running `serve`) to prove db-check and
	// db-check -verify-ledger never block or conflict with serve.
	lock, err := acquireLock(lockPath(db))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()

	beforeHash := sha(t, db)

	var out, errOut bytes.Buffer
	code := run([]string{"db-check", "-database", db, "-verify-ledger", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("db-check -verify-ledger code = %d, want 0; out=%s err=%s", code, out.String(), errOut.String())
	}
	if afterHash := sha(t, db); afterHash != beforeHash {
		t.Fatal("db-check -verify-ledger modified live database file")
	}

	var rep dbCheckReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid db-check JSON: %v\n%s", err, out.String())
	}
	if rep.Status != "ok" || !rep.Exists || rep.InterruptedRestore {
		t.Errorf("unexpected status/exists/interrupted: %+v", rep)
	}
	if rep.Schema.Applied != binarySchemaVersion() || rep.Schema.PendingCount != 0 || len(rep.Schema.Pending) != 0 {
		t.Errorf("schema = %+v", rep.Schema)
	}
	if !rep.IntegrityOK || rep.IntegrityCheck != "ok" || rep.ForeignKeyViolations != 0 {
		t.Errorf("integrity=%q ok=%v fk=%d", rep.IntegrityCheck, rep.IntegrityOK, rep.ForeignKeyViolations)
	}
	if rep.Pragmas.JournalMode != "wal" {
		t.Errorf("journal_mode = %q, want wal", rep.Pragmas.JournalMode)
	}
	if rep.Files.DBBytes <= 0 || rep.Storage.StorageBytes <= 0 {
		t.Errorf("sizes: files=%+v storage=%+v", rep.Files, rep.Storage)
	}
	if !rep.WriterLock.Held || rep.WriterLock.State != "locked" {
		t.Errorf("writer_lock = %+v, want held/locked", rep.WriterLock)
	}
	if rep.OperationalCounts.TotalNetworks != 1 {
		t.Errorf("operational_counts = %+v, want TotalNetworks=1", rep.OperationalCounts)
	}
	if rep.LedgerVerification == nil || !rep.LedgerVerification.Ran || rep.LedgerVerification.Status != "ok" || rep.LedgerVerification.Networks != 1 || rep.LedgerVerification.Failing != 0 || rep.LedgerVerification.PlatformAudit != "ok" {
		t.Errorf("ledger_verification = %+v", rep.LedgerVerification)
	}
	if !strings.Contains(rep.AuditTrustNotice, "audit-anchor verify") {
		t.Errorf("missing audit trust notice: %q", rep.AuditTrustNotice)
	}
	// Ensure zero PII leaked into JSON output.
	if strings.Contains(out.String(), "founder01") || strings.Contains(out.String(), "Founder") {
		t.Errorf("db-check leaked member PII: %s", out.String())
	}

	// Text mode also succeeds cleanly.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"db-check", "-database", db}, &out, &errOut); code != exitOK {
		t.Fatalf("db-check text code = %d, want 0; err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "integrity_check: ok") || !strings.Contains(out.String(), "audit-anchor verify") {
		t.Errorf("db-check text output missing key fields:\n%s", out.String())
	}
}

func TestDBCheckDetectsLedgerFailureExit3(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedDatabase(t, dir)

	// Corrupt cached balance without breaking SQLite btree/FK integrity.
	raw, err := store.OpenRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE accounts SET balance = balance + 500 WHERE is_system = 0`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := run([]string{"db-check", "-database", db, "-verify-ledger", "-json"}, &out, &errOut)
	if code != exitLedgerFailed {
		t.Fatalf("ledger failure code = %d, want %d; out=%s err=%s", code, exitLedgerFailed, out.String(), errOut.String())
	}
	var rep dbCheckReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Status != "ledger_failed" || rep.LedgerVerification == nil || rep.LedgerVerification.Status != "failed" || rep.LedgerVerification.Failing != 1 {
		t.Fatalf("unexpected ledger failure report: %+v", rep)
	}
}

func TestDBCheckErrorAndPendingMigrationCases(t *testing.T) {
	allowSyntheticPlaintext(t)
	ctx := context.Background()

	// Invalid flag -> exitUsage (2).
	var out, errOut bytes.Buffer
	if code := run([]string{"db-check", "-bogus"}, &out, &errOut); code != exitUsage {
		t.Fatalf("bad flag code = %d, want %d", code, exitUsage)
	}

	// Missing DB -> exitFailure (1).
	out.Reset()
	errOut.Reset()
	if code := run([]string{"db-check", "-database", filepath.Join(t.TempDir(), "missing.db"), "-json"}, &out, &errOut); code != exitFailure {
		t.Fatalf("missing db code = %d, want %d", code, exitFailure)
	}

	// Interrupted restore -> exitFailure (1).
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	if err := os.WriteFile(db+restoreMarkerSuffix, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"db-check", "-database", db, "-json"}, &out, &errOut); code != exitFailure {
		t.Fatalf("interrupted restore code = %d, want %d", code, exitFailure)
	}
	var irRep dbCheckReport
	if err := json.Unmarshal(out.Bytes(), &irRep); err != nil {
		t.Fatal(err)
	}
	if !irRep.InterruptedRestore {
		t.Fatalf("expected interrupted_restore=true: %+v", irRep)
	}

	// Older schema v1: lists pending migrations, never migrates; -verify-ledger skips and exits 1.
	oldDB := filepath.Join(t.TempDir(), "v1.db")
	st, err := store.OpenAtVersion(ctx, oldDB, 1)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	out.Reset()
	errOut.Reset()
	code := run([]string{"db-check", "-database", oldDB, "-verify-ledger", "-json"}, &out, &errOut)
	if code != exitFailure {
		t.Fatalf("pending migrations + verify-ledger code = %d, want %d; out=%s", code, exitFailure, out.String())
	}
	var oldRep dbCheckReport
	if err := json.Unmarshal(out.Bytes(), &oldRep); err != nil {
		t.Fatal(err)
	}
	if oldRep.Schema.Applied != 1 || oldRep.Schema.PendingCount != binarySchemaVersion()-1 || len(oldRep.Schema.Pending) != oldRep.Schema.PendingCount {
		t.Errorf("pending schema report = %+v", oldRep.Schema)
	}
	if oldRep.LedgerVerification == nil || oldRep.LedgerVerification.Status != "skipped" {
		t.Errorf("expected ledger_verification skipped, got %+v", oldRep.LedgerVerification)
	}
	// Must NOT have migrated the database.
	stAfter, err := store.InspectSchemaReadOnly(ctx, oldDB)
	if err != nil || stAfter.Applied != 1 {
		t.Fatalf("db-check migrated database: %+v err=%v", stAfter, err)
	}
}

func TestDBCheckSnapshotRefusesSymlinkSidecarAndNeverMutatesLiveDB(t *testing.T) {
	allowSyntheticPlaintext(t)
	ctx := context.Background()

	// 1. Live WAL database with open writer + chmod 0400 read-only DB:
	// db-check -verify-ledger must never mutate DB or WAL files.
	dir := t.TempDir()
	db := seedDatabase(t, dir)

	// Open a writer to create uncheckpointed WAL frames and hold it open while
	// db-check -verify-ledger runs.
	st, err := store.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE networks SET name = name WHERE id IS NOT NULL`); err != nil {
		_ = st.Close()
		t.Fatal(err)
	}
	dbHashBefore := sha(t, db)
	walPath := db + "-wal"
	walExisted := false
	var walHashBefore string
	if _, serr := os.Stat(walPath); serr == nil {
		walExisted = true
		walHashBefore = sha(t, walPath)
	}

	var out, errOut bytes.Buffer
	code := run([]string{"db-check", "-database", db, "-verify-ledger", "-json"}, &out, &errOut)
	if code != exitOK {
		_ = st.Close()
		t.Fatalf("db-check -verify-ledger with active WAL code = %d, want 0; out=%s err=%s", code, out.String(), errOut.String())
	}
	if sha(t, db) != dbHashBefore {
		_ = st.Close()
		t.Fatal("db-check -verify-ledger mutated live database file")
	}
	if walExisted && sha(t, walPath) != walHashBefore {
		_ = st.Close()
		t.Fatal("db-check -verify-ledger mutated or checkpointed live WAL file")
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// 2. On Unix: verify chmod 0400 read-only DB works without read-write open,
	// and verify a symlinked -wal sidecar is refused by both snapshotReadOnlyForCheck
	// and db-check.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(db, 0o400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(db, 0o600) })

		out.Reset()
		errOut.Reset()
		if code := run([]string{"db-check", "-database", db, "-verify-ledger", "-json"}, &out, &errOut); code != exitOK {
			t.Fatalf("db-check -verify-ledger on 0400 db code = %d, want 0; out=%s err=%s", code, out.String(), errOut.String())
		}

		// Plant a symlink at <db>-wal pointing to a secret file.
		symDir := t.TempDir()
		symDB := seedDatabase(t, symDir)
		secretTarget := filepath.Join(symDir, "secret-target.txt")
		if err := os.WriteFile(secretTarget, []byte("sensitive-host-data"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(symDB + "-wal")
		if err := os.Symlink(secretTarget, symDB+"-wal"); err != nil {
			t.Fatal(err)
		}

		snapDest := filepath.Join(t.TempDir(), "snap.db")
		if err := snapshotReadOnlyForCheck(ctx, symDB, snapDest); err == nil || !strings.Contains(err.Error(), "non-regular database sidecar -wal") {
			t.Fatalf("snapshotReadOnlyForCheck with symlinked -wal err = %v, want non-regular sidecar error", err)
		}
		if _, err := os.Stat(snapDest + "-wal"); !os.IsNotExist(err) {
			t.Fatalf("snapshotReadOnlyForCheck copied symlinked -wal target")
		}

		out.Reset()
		errOut.Reset()
		if code := run([]string{"db-check", "-database", symDB, "-verify-ledger", "-json"}, &out, &errOut); code != exitFailure {
			t.Fatalf("db-check with symlinked -wal code = %d, want %d; out=%s err=%s", code, exitFailure, out.String(), errOut.String())
		}
		var rep dbCheckReport
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("invalid db-check JSON: %v", err)
		}
		if !strings.Contains(rep.Error, "non-regular database sidecar -wal") {
			t.Fatalf("db-check error = %q, want non-regular database sidecar -wal", rep.Error)
		}
	}
}
