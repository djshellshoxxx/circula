package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnapshotWithCleansUpDestIfManifestWriteFails(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	for _, encrypted := range []bool{false, true} {
		name := "plaintext"
		if encrypted {
			name = "encrypted"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			db := fastSeedVerifyDB(t, dir)
			bkDir := filepath.Join(dir, "backups")
			if err := os.MkdirAll(bkDir, 0o700); err != nil {
				t.Fatal(err)
			}
			raw, err := openRaw(db)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = raw.Close() }()

			var dest string
			var keys snapshotKeys
			if encrypted {
				dest = filepath.Join(bkDir, encryptedBackupFileName(now))
				keys.Encrypt = testKey(t)
			} else {
				dest = filepath.Join(bkDir, backupFileName(now))
				keys.Purpose = syntheticPlaintextPurpose
			}
			// Plant a non-empty directory at dest+".manifest.json" so writeManifest
			// fails on os.Rename AFTER renameNoReplace has already moved dest into place.
			manifestBlocker := dest + ".manifest.json"
			if err := os.MkdirAll(filepath.Join(manifestBlocker, "keep"), 0o700); err != nil {
				t.Fatal(err)
			}

			if _, err := snapshotWith(ctx, raw, dest, "manual", now, nil, keys); err == nil {
				t.Fatal("expected snapshotWith to fail when manifest write fails")
			}
			if _, err := os.Lstat(dest); !os.IsNotExist(err) {
				t.Fatalf("incomplete unmanifested backup %s was left behind after manifest write failure (err=%v)", dest, err)
			}
		})
	}
}

func TestSnapshotWithCleansUpDestIfRollbackAnchorUpdateFails(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	db := fastSeedVerifyDB(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()

	signKey := []byte(strings.Repeat("a", 32))
	encKey := testKey(t)
	anchorPath := RollbackAnchorPath(bkDir)
	dest := filepath.Join(bkDir, encryptedBackupFileName(now))

	// Advance the anchor concurrently during the ledger verification callback so
	// snapshotWith's pre-reserved BackupSeq=1 conflicts when AdvanceRollbackAnchor runs.
	racingLedger := func(context.Context, string) (LedgerSummary, error) {
		winner := rollbackTestManifest(0, now, binarySchemaVersion(), strings.Repeat("c", 64))
		if _, err := AdvanceRollbackAnchor(anchorPath, winner, signKey); err != nil {
			return LedgerSummary{}, err
		}
		return LedgerSummary{Status: "ok", Networks: 1, PlatformAudit: "ok"}, nil
	}

	_, err = snapshotWith(ctx, raw, dest, "scheduled", now, racingLedger, snapshotKeys{
		Sign:               signKey,
		Encrypt:            encKey,
		RollbackAnchorPath: anchorPath,
	})
	if err == nil {
		t.Fatal("expected snapshotWith to fail when rollback anchor update conflicts")
	}
	if _, statErr := os.Lstat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("unanchored backup %s left behind after anchor update failure", dest)
	}
	if _, statErr := os.Lstat(dest + ".manifest.json"); !os.IsNotExist(statErr) {
		t.Fatalf("unanchored manifest %s.manifest.json left behind after anchor update failure", dest)
	}
	anchor, err := LoadRollbackAnchor(anchorPath, signKey)
	if err != nil || anchor.BackupSeq != 1 || anchor.BackupSHA256 != strings.Repeat("c", 64) {
		t.Fatalf("committed rollback anchor damaged: %+v err=%v", anchor, err)
	}
}

func TestEncryptedRestoreFailureRemovesStagingPlaintext(t *testing.T) {
	dir := t.TempDir()
	v1DB := seedV1Database(t, dir)
	bkDir := filepath.Join(dir, "backups")
	encKey := testKey(t)
	signKey := []byte(strings.Repeat("e", 32))
	encKeyFile := writeKeyFile(t, dir, "enc.key", encKey)
	signKeyFile := writeSecret(t, string(signKey), 0o600)

	// Take an encrypted backup of an older-schema v1 DB; restore will decrypt to
	// .restore-partial, detect pending schema migrations, refuse, and scrub .restore-partial.
	bkPath, _ := makeSignedEncryptedBackupAt(t, v1DB, bkDir, encKey, signKey, time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC))

	targetDir := t.TempDir()
	targetDB := filepath.Join(targetDir, "target.db")
	var out, errOut bytes.Buffer
	code := run([]string{
		"restore", "-database", targetDB, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
	}, &out, &errOut)
	if code != exitFailure {
		t.Fatalf("expected older-schema restore refusal, got code=%d stderr=%s", code, errOut.String())
	}
	for _, suffix := range restoreSidecars {
		p := targetDB + ".restore-partial" + suffix
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("encrypted restore failure left staging file behind: %s", p)
		}
	}
}

func TestRecoveryCheckCleanInstance(t *testing.T) {
	dir := t.TempDir()
	db := fastSeedVerifyDB(t, dir)
	bkDir := filepath.Join(dir, "backups")
	encKey := testKey(t)
	signKey := []byte(strings.Repeat("k", 32))
	encKeyFile := writeKeyFile(t, dir, "enc.key", encKey)
	signKeyFile := writeSecret(t, string(signKey), 0o600)
	_, _ = makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC))

	var out, errOut bytes.Buffer
	code := run([]string{
		"recovery-check", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, "-json",
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("clean recovery-check code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	var rep recoveryReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal recovery-check json: %v\n%s", err, out.String())
	}
	if !rep.Clean || rep.InterruptedRestore || !rep.DatabaseExists || len(rep.Findings) != 0 {
		t.Fatalf("unexpected clean report: %+v", rep)
	}
	if rep.RollbackAnchor == nil || !rep.RollbackAnchor.Present || !rep.RollbackAnchor.Valid || rep.RollbackAnchor.BackupSeq != 1 {
		t.Fatalf("unexpected rollback anchor report: %+v", rep.RollbackAnchor)
	}

	// Extra arguments return exitUsage.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"recovery-check", "-database", db, "-backup-encryption-key-file", encKeyFile, "extra"}, &out, &errOut); code != exitUsage {
		t.Fatalf("extra arg code=%d, want exitUsage", code)
	}
}

func TestRecoveryCheckDetectsInterruptedRestoreAndPreservesEvidence(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := fastSeedVerifyDB(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Create valid restore marker, saved prior DB, orphan staging file, and a stale work dir.
	if err := writeRestoreMarker(db, db+".restore-partial", true); err != nil {
		t.Fatal(err)
	}
	savedPrior := db + ".pre-restore-swap"
	orphanStage := db + ".restore-partial"
	if err := os.WriteFile(savedPrior, []byte("prior-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orphanStage, []byte("staged-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	staleWork := filepath.Join(bkDir, tempDirPrefix+"crashed")
	if err := os.Mkdir(staleWork, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(staleWork, old, old); err != nil {
		t.Fatal(err)
	}

	// Even with -cleanup-stale-work, interrupted restore MUST preserve ALL files including stale work dirs!
	var out, errOut bytes.Buffer
	code := run([]string{"recovery-check", "-database", db, "-backup-dir", bkDir, "-cleanup-stale-work", "-json"}, &out, &errOut)
	if code != exitFailure {
		t.Fatalf("interrupted restore recovery-check code=%d, want exitFailure", code)
	}
	var rep recoveryReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out.String())
	}
	if rep.Clean || !rep.InterruptedRestore || !rep.RestoreMarker.Present || !rep.RestoreMarker.Valid || rep.RestoreMarker.Marker == nil {
		t.Fatalf("expected valid parsed interrupted restore marker, got %+v", rep)
	}
	if len(rep.PreRestoreSwapFiles) == 0 || len(rep.OrphanStagingFiles) == 0 {
		t.Fatalf("missing swap or staging files in report: %+v", rep)
	}
	if len(rep.SweptWorkDirs) != 0 {
		t.Fatalf("swept work dirs while interrupted restore was active: %+v", rep.SweptWorkDirs)
	}
	for _, mustSurvive := range []string{db + restoreMarkerSuffix, savedPrior, orphanStage, staleWork} {
		if _, err := os.Stat(mustSurvive); err != nil {
			t.Fatalf("recovery-check removed crash evidence %s: %v", mustSurvive, err)
		}
	}

	// Corrupt/empty restore marker is explicitly flagged as corrupt and still preserved!
	if err := os.WriteFile(db+restoreMarkerSuffix, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{"recovery-check", "-database", db, "-backup-dir", bkDir, "-json"}, &out, &errOut)
	if code != exitFailure {
		t.Fatalf("corrupt marker code=%d, want exitFailure", code)
	}
	rep = recoveryReport{}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.InterruptedRestore || !rep.RestoreMarker.Present || !rep.RestoreMarker.Corrupt {
		t.Fatalf("expected corrupt restore marker report, got %+v", rep.RestoreMarker)
	}
	if _, err := os.Stat(db + restoreMarkerSuffix); err != nil {
		t.Fatal("corrupt restore marker was removed")
	}
}

func TestRecoveryCheckDetectsUnaccountedLogAndBackupArtifacts(t *testing.T) {
	dir := t.TempDir()
	missingDB := filepath.Join(dir, "missing.db")
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	signKey := []byte(strings.Repeat("z", 32))
	encKey := testKey(t)
	cfg := encConfig(missingDB, encKey)
	cfg.BackupDir = bkDir
	cfg.BackupKey = signKey

	// Unaccounted -wal when DB is missing.
	if err := os.WriteFile(missingDB+"-wal", []byte("unflushed frames"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Incomplete/unmanifested backup, leftover .partial, orphan manifest, and tampered rollback anchor.
	if err := os.WriteFile(filepath.Join(bkDir, "circula-20261224T100000Z.db.enc"), []byte("no manifest"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bkDir, "circula-20261224T100100Z.db.partial"), []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bkDir, "circula-20261224T100200Z.db.enc.manifest.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(RollbackAnchorPath(bkDir), []byte(`{"version":1,"backup_seq":1,"created_at":"2026-12-24T10:00:00Z","schema_version":1,"backup_sha256":"aaa","hmac_sha256":"bad"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	rep := inspectRecoveryStateAt(context.Background(), cfg, false, now)
	if rep.Clean {
		t.Fatalf("expected dirty recovery report, got clean: %+v", rep)
	}
	if rep.UnaccountedLog == "" {
		t.Errorf("expected unaccounted log to be detected")
	}
	if len(rep.IncompleteBackups) < 2 {
		t.Errorf("expected >= 2 incomplete backups, got %v", rep.IncompleteBackups)
	}
	if len(rep.OrphanManifests) != 1 {
		t.Errorf("expected 1 orphan manifest, got %v", rep.OrphanManifests)
	}
	if rep.RollbackAnchor == nil || rep.RollbackAnchor.Valid {
		t.Errorf("expected invalid rollback anchor, got %+v", rep.RollbackAnchor)
	}
}

func TestRecoveryCheckCleanupStaleWorkRespectsActiveLease(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := fastSeedVerifyDB(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Stale unleased work directory (old mtime, no active lock).
	staleWork := filepath.Join(bkDir, tempDirPrefix+"stale-unleased")
	if err := os.Mkdir(staleWork, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleWork, "snapshot.db"), []byte("abandoned"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(staleWork, old, old); err != nil {
		t.Fatal(err)
	}

	// 2. Active leased work directory (old mtime, BUT held by active lease).
	activeWork, releaseActive, err := newBackupWork(bkDir)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseActive()
	if err := os.Chtimes(activeWork, old, old); err != nil {
		t.Fatal(err)
	}

	// Read-only recovery-check leaves staleWork in place and returns exitFailure.
	var out, errOut bytes.Buffer
	code := run([]string{"recovery-check", "-database", db, "-backup-dir", bkDir, "-json"}, &out, &errOut)
	if code != exitFailure {
		t.Fatalf("read-only recovery-check code=%d, want exitFailure", code)
	}
	if _, err := os.Stat(staleWork); err != nil {
		t.Fatalf("read-only recovery-check deleted staleWork: %v", err)
	}

	// With -cleanup-stale-work: sweeps staleWork, leaves activeWork untouched, returns exitOK!
	out.Reset()
	errOut.Reset()
	code = run([]string{"recovery-check", "-database", db, "-backup-dir", bkDir, "-cleanup-stale-work", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("cleanup recovery-check code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	var rep recoveryReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Clean || len(rep.SweptWorkDirs) != 1 || rep.SweptWorkDirs[0] != filepath.Base(staleWork) {
		t.Fatalf("unexpected cleanup report: %+v", rep)
	}
	if _, err := os.Stat(staleWork); !os.IsNotExist(err) {
		t.Fatalf("staleWork was not swept: %v", err)
	}
	if _, err := os.Stat(activeWork); err != nil {
		t.Fatalf("active leased work dir was swept: %v", err)
	}
}
