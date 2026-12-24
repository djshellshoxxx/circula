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
)

func TestStorageReportCompleteInventoryAndSizes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(dir, "state")
	spoolDir := filepath.Join(stateDir, "export-spool")
	if err := os.MkdirAll(spoolDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOrCreateWebKey(stateDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spoolDir, "circula-export-sample.zip"), bytes.Repeat([]byte("a"), 4096), 0o600); err != nil {
		t.Fatal(err)
	}

	encKey := []byte("storage-report-enc-key-0123456789")
	signKey := []byte("storage-report-sign-key-9876543210")
	cfg := &Config{
		Database:                db,
		BackupDir:               bkDir,
		StateDir:                stateDir,
		ExportSpoolDir:          spoolDir,
		BackupRetainDaily:       30,
		BackupRetainMonthly:     12,
		BackupRequireEncryption: true,
		BackupEncryptionKey:     encKey,
		BackupKey:               signKey,
	}

	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	t1 := policyTestNow.Add(-2 * time.Hour)
	dest1 := filepath.Join(bkDir, backupFileNameFor(cfg, t1))
	_, err = snapshotWith(ctx, raw, dest1, "scheduled", t1,
		func(ctx context.Context, p string) (LedgerSummary, error) { return verifyFile(ctx, p, cfg) },
		snapshotKeys{Sign: signKey, Encrypt: encKey, RollbackAnchorPath: RollbackAnchorPath(bkDir)})
	if err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	// Write a sidecar audit anchor next to the scheduled backup.
	if err := os.WriteFile(dest1+".anchor.json", []byte(`{"version":2}`+"\n"), 0o600); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}

	t2 := policyTestNow.Add(-1 * time.Hour)
	dest2 := filepath.Join(bkDir, backupFileNameFor(cfg, t2))
	_, err = snapshotWith(ctx, raw, dest2, "pre-restore", t2,
		func(ctx context.Context, p string) (LedgerSummary, error) { return verifyFile(ctx, p, cfg) },
		snapshotKeys{Sign: signKey, Encrypt: encKey})
	_ = raw.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Add a restore record, an orphan file, and a stale .circula-bk-* work dir.
	if err := os.WriteFile(filepath.Join(bkDir, "restore-20260615T110000.000000000Z.json"), []byte(`{}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bkDir, "stray-orphan.txt"), []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bkDir, tempDirPrefix+"stale99"), 0o700); err != nil {
		t.Fatal(err)
	}

	dbHashBefore := sha(t, db)
	fakeFS := func(p string) volumeStats {
		return volumeStats{
			Path:           p,
			Supported:      true,
			TotalBytes:     1000 * 1024 * 1024,
			AvailableBytes: 550 * 1024 * 1024,
			UsedBytes:      450 * 1024 * 1024,
			UsedPercent:    45.0,
		}
	}

	rep, code := runStorageReport(ctx, cfg, storageReportOptions{
		WarnUsedPercent: 80,
		Now:             policyTestNow,
		FSStats:         fakeFS,
	})
	if code != exitOK {
		t.Fatalf("storage report code = %d, want 0; warnings=%v errors=%v", code, rep.Warnings, rep.Errors)
	}
	if sha(t, db) != dbHashBefore {
		t.Fatal("storage-report modified database")
	}

	if !rep.Database.Exists || rep.Database.DBBytes <= 0 || rep.Database.StorageBytes <= 0 || rep.Database.PageSize <= 0 {
		t.Errorf("database stats = %+v", rep.Database)
	}
	if !rep.StateDir.WebKeyPresent || rep.StateDir.WebKeyBytes <= 0 {
		t.Errorf("state_dir = %+v", rep.StateDir)
	}
	if rep.ExportSpool.Bytes != 4096 || rep.ExportSpool.FileCount != 1 || rep.ExportSpool.CapBytes != exportSpoolCapBytes {
		t.Errorf("export_spool = %+v", rep.ExportSpool)
	}
	sum := rep.Backups.Summary
	if sum.TotalCount != 2 || sum.PreRestoreCount != 1 || sum.PreRestoreBytes <= 0 || sum.RestoreRecordCount != 1 ||
		sum.OrphanFileCount != 1 || sum.StaleWorkDirCount != 1 || !sum.RollbackAnchorPresent || !sum.RollbackAnchorValid || sum.RollbackAnchorSeq != 1 {
		t.Errorf("backup summary = %+v", sum)
	}
	if len(rep.Backups.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(rep.Backups.Items))
	}
	// Newest first: dest2 (pre-restore) then dest1 (scheduled with anchor).
	if rep.Backups.Items[0].Reason != "pre-restore" || !rep.Backups.Items[0].Encrypted || !rep.Backups.Items[0].Signed {
		t.Errorf("item[0] = %+v", rep.Backups.Items[0])
	}
	if rep.Backups.Items[1].Reason != "scheduled" || !rep.Backups.Items[1].AnchorPresent || rep.Backups.Items[1].Integrity != "ok" || rep.Backups.Items[1].LedgerStatus != "ok" {
		t.Errorf("item[1] = %+v", rep.Backups.Items[1])
	}

	// CLI JSON and text smoke test (real fsStats).
	encFile := writeSecret(t, string(encKey), 0o600)
	signFile := writeSecret(t, string(signKey), 0o600)
	var out, errOut bytes.Buffer
	_ = run([]string{"storage-report", "-database", db, "-backup-dir", bkDir, "-state-dir", stateDir, "-export-spool-dir", spoolDir,
		"-backup-encryption-key-file", encFile, "-backup-key-file", signFile, "-warn-used-percent", "100", "-json"}, &out, &errOut)
	var cliRep storageReport
	if err := json.Unmarshal(out.Bytes(), &cliRep); err != nil {
		t.Fatalf("CLI JSON invalid: %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), string(encKey)) || strings.Contains(out.String(), string(signKey)) {
		t.Fatal("storage-report leaked secret keys")
	}
	out.Reset()
	errOut.Reset()
	if c := run([]string{"storage-report", "-database", db, "-backup-dir", bkDir, "-state-dir", stateDir, "-export-spool-dir", spoolDir,
		"-backup-encryption-key-file", encFile, "-backup-key-file", signFile, "-warn-used-percent", "100"}, &out, &errOut); c != exitOK {
		t.Fatalf("CLI text mode code = %d, want 0; err=%s", c, errOut.String())
	}
	if !strings.Contains(out.String(), "backup inventory") {
		t.Errorf("text output missing backup inventory:\n%s", out.String())
	}
}

func TestStorageReportThresholdAndUnreadableBackupDir(t *testing.T) {
	allowSyntheticPlaintext(t)
	ctx := context.Background()
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := testConfigFor(db)
	cfg.BackupDir = bkDir

	// Invalid -warn-used-percent -> exitUsage (2).
	var out, errOut bytes.Buffer
	if code := run([]string{"storage-report", "-database", db, "-warn-used-percent", "0"}, &out, &errOut); code != exitUsage {
		t.Fatalf("warn=0 code = %d, want %d", code, exitUsage)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"storage-report", "-database", db, "-warn-used-percent", "101"}, &out, &errOut); code != exitUsage {
		t.Fatalf("warn=101 code = %d, want %d", code, exitUsage)
	}

	// Volume usage > warn-used-percent (85% > 80%) -> exitFailure (1).
	highFS := func(p string) volumeStats {
		return volumeStats{
			Path:           p,
			Supported:      true,
			TotalBytes:     1000,
			AvailableBytes: 150,
			UsedBytes:      850,
			UsedPercent:    85.0,
		}
	}
	rep, code := runStorageReport(ctx, cfg, storageReportOptions{WarnUsedPercent: 80, Now: policyTestNow, FSStats: highFS})
	if code != exitFailure || rep.Status != "warning" || len(rep.Warnings) == 0 {
		t.Fatalf("high volume usage: code=%d status=%s warnings=%v, want exit 1 warning", code, rep.Status, rep.Warnings)
	}

	// Backup-dir is a regular file (unreadable as dir) -> exitFailure (1).
	notDir := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgBadDir := testConfigFor(db)
	cfgBadDir.BackupDir = notDir
	repBad, codeBad := runStorageReport(ctx, cfgBadDir, storageReportOptions{WarnUsedPercent: 80, Now: policyTestNow, FSStats: func(p string) volumeStats {
		return volumeStats{Path: p, Supported: true, TotalBytes: 1000, AvailableBytes: 900, UsedBytes: 100, UsedPercent: 10}
	}})
	if codeBad != exitFailure || repBad.Backups.Readable {
		t.Fatalf("non-dir backup-dir: code=%d readable=%v, want exit 1", codeBad, repBad.Backups.Readable)
	}

	// Symlinked backup-dir -> refused (exit 1) on Unix.
	if runtime.GOOS != "windows" {
		symDir := filepath.Join(dir, "sym-backups")
		if err := os.Symlink(bkDir, symDir); err != nil {
			t.Fatal(err)
		}
		cfgSym := testConfigFor(db)
		cfgSym.BackupDir = symDir
		_, codeSym := runStorageReport(ctx, cfgSym, storageReportOptions{WarnUsedPercent: 80, Now: policyTestNow, FSStats: func(p string) volumeStats {
			return volumeStats{Path: p, Supported: true, TotalBytes: 1000, AvailableBytes: 900, UsedBytes: 100, UsedPercent: 10}
		}})
		if codeSym != exitFailure {
			t.Fatalf("symlinked backup-dir code=%d, want %d", codeSym, exitFailure)
		}
	}
}
