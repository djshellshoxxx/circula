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

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

func fastSeedVerifyDB(t *testing.T, dir string) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(dir, "circula.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc, err := service.New(st, service.Config{Argon: qa28Argon})
	if err != nil {
		t.Fatal(err)
	}
	p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "verify01", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	actor := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	if _, _, err := svc.CreateNetwork(ctx, actor, service.CreateNetworkInput{Name: "VerifyNet", Slug: "verify-net", CreatorDisplayName: "Founder"}); err != nil {
		t.Fatal(err)
	}
	return path
}

func makeSignedEncryptedBackupAt(t *testing.T, db, bkDir string, encKey, signKey []byte, at time.Time) (string, *Manifest) {
	t.Helper()
	if err := ensurePrivateDir(bkDir); err != nil {
		t.Fatal(err)
	}
	cfg := encConfig(db, encKey)
	cfg.BackupDir = bkDir
	cfg.BackupKey = signKey
	anchor := rollbackAnchorPathForBackup(bkDir, signKey)
	mf, path, err := backupToWithAnchorAt(context.Background(), cfg, bkDir, "scheduled", nil, anchor, at)
	if err != nil {
		t.Fatalf("backupToWithAnchorAt: %v", err)
	}
	return path, mf
}

func TestBackupVerifyHealthyEncryptedSignedAndTrustNote(t *testing.T) {
	dir := t.TempDir()
	db := fastSeedVerifyDB(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	encKey := testKey(t)
	signKey := []byte(strings.Repeat("s", 32))
	encKeyFile := writeKeyFile(t, dir, "enc.key", encKey)
	signKeyFile := writeSecret(t, string(signKey), 0o600)

	// Take a live backup via CLI so its timestamp is fresh against wall clock.
	var out, errOut bytes.Buffer
	code := run([]string{
		"backup", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkDir,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("backup failed: code=%d stderr=%s", code, errOut.String())
	}
	bkPath := extractBackupLine(t, out.String())
	dbBefore, _, err := fileSHA256(db)
	if err != nil {
		t.Fatal(err)
	}

	// Single-file backup-verify defaults to -deep=true and emits host-compromise caveat.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"backup-verify", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, "-json", bkPath,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("backup-verify failed: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	var rep backupVerifyReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal backup-verify json: %v\n%s", err, out.String())
	}
	if !rep.OK || !rep.Deep || len(rep.Entries) != 1 || !rep.Entries[0].Authenticated || !rep.Entries[0].DeepVerified {
		t.Fatalf("unexpected backup-verify report: %+v", rep)
	}
	if !strings.Contains(rep.TrustNote, "audit-anchor verify") {
		t.Errorf("trust_note missing off-host audit-anchor verify caveat: %q", rep.TrustNote)
	}
	if dbAfter, _, _ := fileSHA256(db); dbAfter != dbBefore {
		t.Fatal("backup-verify mutated the live database")
	}
}

func TestBackupVerifyDetectsAllFailureCategories(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()

	t.Run("corrupted_ciphertext_and_checksum", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		bkPath, _ := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-time.Hour))

		// Truncate ciphertext.
		b, err := os.ReadFile(bkPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bkPath, b[:len(b)-10], 0o600); err != nil {
			t.Fatal(err)
		}
		cfg := encConfig(db, encKey)
		cfg.BackupDir = bkDir
		cfg.BackupKey = signKey
		rep := verifyOneBackupAt(ctx, bkPath, cfg, backupVerifyOpts{Deep: true, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "corrupted") {
			t.Fatalf("expected corrupted finding, got %+v", rep)
		}
	})

	t.Run("corrupted_plaintext_checksum_mismatch", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		bkPath, mf := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-time.Hour))

		// Re-sign manifest with wrong plaintext_sha256 while keeping ciphertext sha256 valid.
		mf.PlaintextSHA256 = strings.Repeat("0", 64)
		mf.HMACVersion = manifestHMACVersion
		mf.HMAC = manifestMAC(mf, signKey)
		if err := writeManifest(bkPath+".manifest.json", mf); err != nil {
			t.Fatal(err)
		}
		cfg := encConfig(db, encKey)
		cfg.BackupDir = bkDir
		cfg.BackupKey = signKey
		rep := verifyOneBackupAt(ctx, bkPath, cfg, backupVerifyOpts{Deep: true, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "corrupted") {
			t.Fatalf("expected corrupted finding on plaintext mismatch, got %+v", rep)
		}
	})

	t.Run("corrupted_sqlite_integrity", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		if err := ensurePrivateDir(bkDir); err != nil {
			t.Fatal(err)
		}
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		plain := filepath.Join(dir, "corrupt.db")
		if err := os.WriteFile(plain, bytes.Repeat([]byte("not a valid sqlite database!"), 200), 0o600); err != nil {
			t.Fatal(err)
		}
		pSum, pSize, err := fileSHA256(plain)
		if err != nil {
			t.Fatal(err)
		}
		bkPath := filepath.Join(bkDir, encryptedBackupFileName(now.Add(-time.Hour)))
		cSum, cSize, err := encryptFile(plain, bkPath, encKey)
		if err != nil {
			t.Fatal(err)
		}
		mf := &Manifest{
			Format:          manifestFormat,
			CreatedAt:       now.Add(-time.Hour),
			Reason:          "scheduled",
			SchemaVersion:   binarySchemaVersion(),
			File:            filepath.Base(bkPath),
			Bytes:           cSize,
			SHA256:          cSum,
			Integrity:       "ok",
			Ledger:          LedgerSummary{Status: "ok", Networks: 1, PlatformAudit: "ok"},
			Encrypted:       true,
			Cipher:          cipherName,
			PlaintextBytes:  pSize,
			PlaintextSHA256: pSum,
			HMACVersion:     manifestHMACVersion,
		}
		mf.HMAC = manifestMAC(mf, signKey)
		if err := writeManifest(bkPath+".manifest.json", mf); err != nil {
			t.Fatal(err)
		}
		cfg := encConfig(db, encKey)
		cfg.BackupDir = bkDir
		cfg.BackupKey = signKey
		rep := verifyOneBackupAt(ctx, bkPath, cfg, backupVerifyOpts{Deep: true, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "corrupted") {
			t.Fatalf("expected corrupted SQLite integrity finding, got %+v", rep)
		}
	})

	t.Run("ledger_chain_failure_returns_exit_3", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		// Corrupt the audit chain inside the live DB before taking a backup.
		raw, err := openRaw(db)
		if err != nil {
			t.Fatal(err)
		}
		for _, stmt := range []string{`DROP TRIGGER audit_no_update`, `UPDATE audit_events SET reason = 'forged' WHERE seq = 1`} {
			if _, err := raw.Exec(stmt); err != nil {
				_ = raw.Close()
				t.Fatal(err)
			}
		}
		_ = raw.Close()

		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		encKeyFile := writeKeyFile(t, dir, "enc.key", encKey)
		signKeyFile := writeSecret(t, string(signKey), 0o600)
		bkPath, mf := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-time.Hour))

		// Even if the manifest is rewritten to claim ledger ok, deep verify and restore -dry-run MUST catch it and exit 3!
		mf.Ledger = LedgerSummary{Status: "ok", Networks: 1, PlatformAudit: "ok"}
		mf.HMACVersion = manifestHMACVersion
		mf.HMAC = manifestMAC(mf, signKey)
		if err := writeManifest(bkPath+".manifest.json", mf); err != nil {
			t.Fatal(err)
		}

		var out, errOut bytes.Buffer
		code := run([]string{
			"backup-verify", "-database", db, "-backup-dir", bkDir,
			"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile,
			"-max-age", "87600h", bkPath,
		}, &out, &errOut)
		if code != exitLedgerFailed {
			t.Fatalf("tampered ledger backup-verify code=%d, want %d (stdout=%s stderr=%s)", code, exitLedgerFailed, out.String(), errOut.String())
		}

		freshDB := filepath.Join(t.TempDir(), "fresh.db")
		out.Reset()
		errOut.Reset()
		code = run([]string{
			"restore", "-dry-run", "-database", freshDB, "-backup-dir", bkDir,
			"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
		}, &out, &errOut)
		if code != exitLedgerFailed || !strings.Contains(out.String(), "BLOCKED") {
			t.Fatalf("tampered ledger restore -dry-run code=%d, want %d (stdout=%s stderr=%s)", code, exitLedgerFailed, out.String(), errOut.String())
		}
	})

	t.Run("incomplete_missing_and_malformed_manifest", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		if err := ensurePrivateDir(bkDir); err != nil {
			t.Fatal(err)
		}
		cfg := testConfigFor(db)
		cfg.BackupDir = bkDir
		noManifest := filepath.Join(bkDir, backupFileName(now.Add(-time.Hour)))
		if err := os.WriteFile(noManifest, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
		rep := verifyOneBackupAt(ctx, noManifest, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowUnsigned: true}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incomplete") {
			t.Fatalf("expected incomplete for missing manifest, got %+v", rep)
		}
		if err := os.WriteFile(noManifest+".manifest.json", []byte("{bad json"), 0o600); err != nil {
			t.Fatal(err)
		}
		rep = verifyOneBackupAt(ctx, noManifest, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowUnsigned: true}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incomplete") {
			t.Fatalf("expected incomplete for malformed manifest, got %+v", rep)
		}
	})

	t.Run("stale_backup_uses_schedule_threshold", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		bkPath, _ := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-3*time.Hour))
		cfg := encConfig(db, encKey)
		cfg.BackupDir = bkDir
		cfg.BackupKey = signKey
		cfg.BackupInterval = time.Hour // stale threshold = 2h

		// At 3h old, 2h threshold flags stale!
		rep := verifyOneBackupAt(ctx, bkPath, cfg, backupVerifyOpts{Deep: false, MaxAge: backupStaleThreshold(cfg.BackupInterval)}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "stale") {
			t.Fatalf("expected stale finding, got %+v", rep)
		}
	})

	t.Run("unsigned_fail_closed_and_bad_hmac_never_bypassed", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		otherKey := []byte(strings.Repeat("z", 32))
		// Take unsigned encrypted backup.
		bkUnsigned, _ := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, nil, now.Add(-time.Hour))

		cfgNoKey := encConfig(db, encKey)
		cfgNoKey.BackupDir = bkDir
		// Refused by default without backup-key.
		rep := verifyOneBackupAt(ctx, bkUnsigned, cfgNoKey, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowUnsigned: false}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "unsigned") {
			t.Fatalf("expected unsigned refusal without backup-key, got %+v", rep)
		}
		// Allowed with -allow-unsigned, but warns unauthenticated.
		rep = verifyOneBackupAt(ctx, bkUnsigned, cfgNoKey, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowUnsigned: true}, now)
		if !rep.OK || rep.Authenticated || len(rep.Warnings) == 0 {
			t.Fatalf("expected ok with unauthenticated warning, got %+v", rep)
		}
		// With backup-key configured, unsigned manifest is ALWAYS refused even with -allow-unsigned!
		cfgWithKey := encConfig(db, encKey)
		cfgWithKey.BackupDir = bkDir
		cfgWithKey.BackupKey = signKey
		rep = verifyOneBackupAt(ctx, bkUnsigned, cfgWithKey, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowUnsigned: true}, now)
		if rep.OK {
			t.Fatalf("unsigned manifest accepted with backup-key and -allow-unsigned: %+v", rep)
		}
		// Signed with wrong key is ALWAYS refused even with -allow-unsigned!
		bkSigned, _ := makeSignedEncryptedBackupAt(t, db, filepath.Join(dir, "bk2"), encKey, signKey, now.Add(-30*time.Minute))
		cfgWrongKey := encConfig(db, encKey)
		cfgWrongKey.BackupDir = filepath.Join(dir, "bk2")
		cfgWrongKey.BackupKey = otherKey
		rep = verifyOneBackupAt(ctx, bkSigned, cfgWrongKey, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowUnsigned: true}, now)
		if rep.OK {
			t.Fatalf("wrong backup-key accepted with -allow-unsigned: %+v", rep)
		}
	})

	t.Run("rollback_and_equivocation", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		bk1, _ := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-2*time.Hour))
		bk2, mf2 := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-1*time.Hour))
		cfg := encConfig(db, encKey)
		cfg.BackupDir = bkDir
		cfg.BackupKey = signKey

		// Older backup 1 refused as rolled_back.
		rep := verifyOneBackupAt(ctx, bk1, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "rolled_back") {
			t.Fatalf("expected rolled_back for bk1, got %+v", rep)
		}
		// Allowed with -allow-rollback (with warning).
		rep = verifyOneBackupAt(ctx, bk1, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowRollback: true}, now)
		if !rep.OK || len(rep.Warnings) == 0 {
			t.Fatalf("expected bk1 accepted with -allow-rollback warning, got %+v", rep)
		}
		// Equivocating copy claiming seq 2 with different contents is ALWAYS refused even with -allow-rollback.
		equivPath := filepath.Join(dir, "equiv.db.enc")
		if err := os.WriteFile(equivPath, []byte("CIRCBK1-equivocating"), 0o600); err != nil {
			t.Fatal(err)
		}
		eSum, eSize, _ := fileSHA256(equivPath)
		equivMF := *mf2
		equivMF.File = filepath.Base(equivPath)
		equivMF.SHA256 = eSum
		equivMF.Bytes = eSize
		equivMF.HMAC = manifestMAC(&equivMF, signKey)
		if err := writeManifest(equivPath+".manifest.json", &equivMF); err != nil {
			t.Fatal(err)
		}
		rep = verifyOneBackupAt(ctx, equivPath, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowRollback: true}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "equivocating") {
			t.Fatalf("expected equivocating refusal even with -allow-rollback, got %+v", rep)
		}
		_ = bk2
	})

	t.Run("incompatible_older_and_newer_schema_and_policy", func(t *testing.T) {
		dir := t.TempDir()
		v1DB := seedV1Database(t, dir)
		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		// Backup of schema v1 (older than binarySchemaVersion()).
		oldBk, oldMF := makeSignedEncryptedBackupAt(t, v1DB, bkDir, encKey, signKey, now.Add(-time.Hour))
		cfg := encConfig(v1DB, encKey)
		cfg.BackupDir = bkDir
		cfg.BackupKey = signKey
		rep := verifyOneBackupAt(ctx, oldBk, cfg, backupVerifyOpts{Deep: true, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incompatible") {
			t.Fatalf("older schema v%d not flagged incompatible: %+v", oldMF.SchemaVersion, rep)
		}

		// Newer schema version than binarySchemaVersion().
		newerMF := *oldMF
		newerMF.SchemaVersion = binarySchemaVersion() + 5
		newerMF.HMAC = manifestMAC(&newerMF, signKey)
		if err := writeManifest(oldBk+".manifest.json", &newerMF); err != nil {
			t.Fatal(err)
		}
		rep = verifyOneBackupAt(ctx, oldBk, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour, AllowRollback: true}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incompatible") {
			t.Fatalf("newer schema not flagged incompatible: %+v", rep)
		}

		// Plaintext backup under encryption-required key without -allow-plaintext-legacy-restore.
		plainDir := filepath.Join(dir, "plain-bk")
		plainCfg := testConfigFor(v1DB)
		plainCfg.BackupDir = plainDir
		plainCfg.BackupKey = signKey
		_, plainPath, err := backupToWithAnchorAt(ctx, plainCfg, plainDir, "scheduled", nil, RollbackAnchorPath(plainDir), now.Add(-30*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		cfgReqEnc := encConfig(v1DB, encKey)
		cfgReqEnc.BackupDir = plainDir
		cfgReqEnc.BackupKey = signKey
		rep = verifyOneBackupAt(ctx, plainPath, cfgReqEnc, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incompatible") {
			t.Fatalf("plaintext under encryption key not flagged incompatible: %+v", rep)
		}
	})
	// Unsupported manifest format, HMAC version, and cipher are flagged incompatible.
	t.Run("incompatible_manifest_format_hmac_and_cipher", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		if err := ensurePrivateDir(bkDir); err != nil {
			t.Fatal(err)
		}
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		bkPath, mf := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-time.Hour))
		cfg := encConfig(db, encKey)
		cfg.BackupDir = bkDir
		cfg.BackupKey = signKey

		// Unsupported cipher.
		badCipher := *mf
		badCipher.Cipher = "aes-128-ecb-legacy"
		badCipher.HMAC = manifestMAC(&badCipher, signKey)
		if err := writeManifest(bkPath+".manifest.json", &badCipher); err != nil {
			t.Fatal(err)
		}
		rep := verifyOneBackupAt(ctx, bkPath, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incompatible") {
			t.Fatalf("unsupported cipher not flagged incompatible: %+v", rep)
		}

		// Unsupported manifest format.
		if err := os.WriteFile(bkPath+".manifest.json", []byte(`{"format":99}`), 0o600); err != nil {
			t.Fatal(err)
		}
		rep = verifyOneBackupAt(ctx, bkPath, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incompatible") {
			t.Fatalf("unsupported format not flagged incompatible: %+v", rep)
		}

		// Unsupported manifest HMAC version.
		if err := os.WriteFile(bkPath+".manifest.json", []byte(`{"format":1,"hmac_version":99}`), 0o600); err != nil {
			t.Fatal(err)
		}
		rep = verifyOneBackupAt(ctx, bkPath, cfg, backupVerifyOpts{Deep: false, MaxAge: 26 * time.Hour}, now)
		if rep.OK || !hasVerifyCategory(rep.Findings, "incompatible") {
			t.Fatalf("unsupported hmac_version not flagged incompatible: %+v", rep)
		}
	})
}

func TestBackupVerifyAllDetectsDirectoryArtifacts(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	db := fastSeedVerifyDB(t, dir)
	bkDir := filepath.Join(dir, "backups")
	encKey := testKey(t)
	signKey := []byte(strings.Repeat("k", 32))

	// Two healthy backups in sequence (older seq 1 + newest seq 2 matching anchor).
	_, _ = makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-25*time.Hour))
	bk2, _ := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-1*time.Hour))

	cfg := encConfig(db, encKey)
	cfg.BackupDir = bkDir
	cfg.BackupKey = signKey
	cfg.BackupInterval = 24 * time.Hour

	// Clean directory with 2 backups (1 older than 26h, newest 1h old) passes in both shallow and deep -all modes!
	rep := verifyAllBackupsAt(context.Background(), cfg, backupVerifyOpts{All: true, Deep: false, MaxAge: 26 * time.Hour}, now)
	if !rep.OK || len(rep.Entries) != 2 || rep.Entries[0].DeepVerified {
		t.Fatalf("expected clean shallow -all verification for 2-backup archive, got %+v", rep)
	}
	repDeep := verifyAllBackupsAt(context.Background(), cfg, backupVerifyOpts{All: true, Deep: true, MaxAge: 26 * time.Hour}, now)
	if !repDeep.OK || len(repDeep.Entries) != 2 || !repDeep.Entries[0].DeepVerified || !repDeep.Entries[1].DeepVerified {
		t.Fatalf("expected clean deep -all verification for 2-backup archive, got %+v", repDeep)
	}

	// Removing the newest backup (seq 2) while anchor stays at seq 2 must flag rolled_back in -all!
	if err := os.Remove(bk2); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(bk2 + ".manifest.json"); err != nil {
		t.Fatal(err)
	}
	repRolled := verifyAllBackupsAt(context.Background(), cfg, backupVerifyOpts{All: true, Deep: false, MaxAge: 48 * time.Hour}, now)
	if repRolled.OK || len(repRolled.Entries) != 1 || !hasVerifyCategory(repRolled.Entries[0].Findings, "rolled_back") {
		t.Fatalf("expected rolled_back when newest backup deleted behind anchor, got %+v", repRolled)
	}

	// Now plant incomplete artifacts: leftover .partial, stale work dir, orphan manifest.
	if err := os.WriteFile(filepath.Join(bkDir, "circula-20261224T115000Z.db.partial"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(bkDir, tempDirPrefix+"orphan"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bkDir, "circula-20261224T114000Z.db.enc.manifest.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep = verifyAllBackupsAt(context.Background(), cfg, backupVerifyOpts{All: true, Deep: false, MaxAge: 26 * time.Hour}, now)
	if rep.OK {
		t.Fatalf("expected -all to fail on incomplete artifacts, got OK: %+v", rep)
	}
	if len(rep.Artifacts) < 3 {
		t.Fatalf("expected >= 3 directory artifact findings, got %+v", rep.Artifacts)
	}
}

func TestRestoreDryRunNonDestructiveAndChecksReadiness(t *testing.T) {
	dir := t.TempDir()
	db := fastSeedVerifyDB(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	encKey := testKey(t)
	signKey := []byte(strings.Repeat("r", 32))
	encKeyFile := writeKeyFile(t, dir, "enc.key", encKey)
	signKeyFile := writeSecret(t, string(signKey), 0o600)

	// Take a signed + encrypted backup.
	var out, errOut bytes.Buffer
	code := run([]string{
		"backup", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkDir,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("backup failed: code=%d stderr=%s", code, errOut.String())
	}
	bkPath := extractBackupLine(t, out.String())
	bkDirFilesBefore := listDir(t, bkDir)

	// Case 1: Fresh target directory (DB does not exist) -> READY, creates ZERO files!
	freshDir := t.TempDir()
	freshDB := filepath.Join(freshDir, "circula.db")
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-dry-run", "-database", freshDB, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
	}, &out, &errOut)
	if code != exitOK || !strings.Contains(out.String(), "READY") {
		t.Fatalf("fresh dry-run: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if got := listDir(t, freshDir); len(got) != 0 {
		t.Fatalf("restore -dry-run created files in target DB dir: %v", got)
	}
	if got := listDir(t, bkDir); len(got) != len(bkDirFilesBefore) {
		t.Fatalf("restore -dry-run modified backup-dir: before=%v after=%v", bkDirFilesBefore, got)
	}

	// Case 2: Existing target DB without -overwrite -> BLOCKED, DB untouched, zero pre-restore backup!
	dbBefore, _, err := fileSHA256(db)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-dry-run", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
	}, &out, &errOut)
	if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "-overwrite") {
		t.Fatalf("existing db without -overwrite: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}

	// Case 3: Existing target DB WITH -overwrite -> READY, reports data-loss window, zero pre-restore backup, DB untouched!
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-dry-run", "-overwrite", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
	}, &out, &errOut)
	if code != exitOK || !strings.Contains(out.String(), "READY") || !strings.Contains(out.String(), "data-loss window") {
		t.Fatalf("existing db with -overwrite: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if dbAfter, _, _ := fileSHA256(db); dbAfter != dbBefore {
		t.Fatal("restore -dry-run modified live database")
	}
	if got := listDir(t, bkDir); len(got) != len(bkDirFilesBefore) {
		t.Fatalf("restore -dry-run took a pre-restore backup or wrote restore record: before=%v after=%v", bkDirFilesBefore, got)
	}

	// Case 4: Held <database>.lock (serve running) -> BLOCKED!
	held, err := acquireLock(lockPath(db))
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-dry-run", "-overwrite", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
	}, &out, &errOut)
	_ = held.Release()
	if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "lock") {
		t.Fatalf("held lock not reported as BLOCKED: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}

	// Case 5: Interrupted restore marker -> BLOCKED!
	marker := db + restoreMarkerSuffix
	if err := os.WriteFile(marker, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-dry-run", "-overwrite", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
	}, &out, &errOut)
	if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "interrupted restore") {
		t.Fatalf("interrupted restore not reported as BLOCKED: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("restore -dry-run removed interrupted restore marker")
	}
	_ = os.Remove(marker)

	// Case 6: Missing target DB with stray -wal -> BLOCKED!
	strayDir := t.TempDir()
	strayDB := filepath.Join(strayDir, "circula.db")
	if err := os.WriteFile(strayDB+"-wal", []byte("orphan wal frames"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-dry-run", "-database", strayDB, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
	}, &out, &errOut)
	if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "-wal") {
		t.Fatalf("stray -wal not reported as BLOCKED: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}

	// Case 7: Symlink rollback anchor -> BLOCKED even with -allow-rollback!
	if runtime.GOOS != "windows" {
		symDir := t.TempDir()
		if err := os.Symlink(filepath.Join(symDir, "missing.json"), RollbackAnchorPath(symDir)); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errOut.Reset()
		code = run([]string{
			"restore", "-dry-run", "-allow-rollback", "-database", freshDB, "-backup-dir", symDir,
			"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, bkPath,
		}, &out, &errOut)
		if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "symlink") {
			t.Fatalf("symlink anchor not BLOCKED in dry-run: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
		}
	}
}

func TestProbeLockHeldIsReadOnlyAndNonMutating(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.lock")
	held, err := probeLockHeld(missing)
	if err != nil || held {
		t.Fatalf("missing lock: held=%t err=%v, want false/nil", held, err)
	}
	if _, statErr := os.Lstat(missing); !os.IsNotExist(statErr) {
		t.Fatalf("probeLockHeld created missing lock file: %v", statErr)
	}

	// Unheld lock file with sentinel PID and backdated mtime must NOT be truncated or modified.
	unheld := filepath.Join(dir, "circula.db.lock")
	sentinel := "987654\n"
	if err := os.WriteFile(unheld, []byte(sentinel), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Date(2025, 6, 15, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(unheld, past, past); err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(unheld)
	if err != nil {
		t.Fatal(err)
	}

	held, err = probeLockHeld(unheld)
	if err != nil || held {
		t.Fatalf("unheld lock: held=%t err=%v, want false/nil", held, err)
	}
	afterBytes, err := os.ReadFile(unheld)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterBytes) != sentinel {
		t.Fatalf("probeLockHeld mutated unheld lock contents: got %q, want %q", string(afterBytes), sentinel)
	}
	afterInfo, err := os.Stat(unheld)
	if err != nil {
		t.Fatal(err)
	}
	if !afterInfo.ModTime().Equal(beforeInfo.ModTime()) || afterInfo.Size() != beforeInfo.Size() {
		t.Fatalf("probeLockHeld mutated unheld lock metadata: before=(%d,%v) after=(%d,%v)",
			beforeInfo.Size(), beforeInfo.ModTime(), afterInfo.Size(), afterInfo.ModTime())
	}

	// Held lock reports true without error.
	lock, err := acquireLock(unheld)
	if err != nil {
		t.Fatalf("acquireLock: %v", err)
	}
	defer func() { _ = lock.Release() }()
	held, err = probeLockHeld(unheld)
	if err != nil || !held {
		t.Fatalf("held lock: held=%t err=%v, want true/nil", held, err)
	}

	// Non-regular path (directory) fails closed.
	dirLock := filepath.Join(dir, "dir.lock")
	if err := os.Mkdir(dirLock, 0o700); err != nil {
		t.Fatal(err)
	}
	if held, err := probeLockHeld(dirLock); err == nil || held {
		t.Fatalf("directory lock: held=%t err=%v, want false/error", held, err)
	}

	// Symlink lock fails closed without touching target.
	if runtime.GOOS != "windows" {
		victim := filepath.Join(dir, "victim.txt")
		if err := os.WriteFile(victim, []byte("untouched"), 0o600); err != nil {
			t.Fatal(err)
		}
		symLock := filepath.Join(dir, "sym.lock")
		if err := os.Symlink(victim, symLock); err != nil {
			t.Fatal(err)
		}
		if held, err := probeLockHeld(symLock); err == nil || held || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("symlink lock: held=%t err=%v, want false/symlink error", held, err)
		}
		if got, err := os.ReadFile(victim); err != nil || string(got) != "untouched" {
			t.Fatalf("victim altered: %q %v", got, err)
		}
	}
}

func TestRestoreDryRunRejectsSymlinkNonRegularAndOlderSchemaEarly(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	t.Run("rejects_symlink_and_non_regular_src", func(t *testing.T) {
		dir := t.TempDir()
		db := fastSeedVerifyDB(t, dir)
		bkDir := filepath.Join(dir, "backups")
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("k", 32))
		encKeyFile := writeKeyFile(t, dir, "enc.key", encKey)
		signKeyFile := writeSecret(t, string(signKey), 0o600)
		bkPath, _ := makeSignedEncryptedBackupAt(t, db, bkDir, encKey, signKey, now.Add(-time.Hour))

		freshDB := filepath.Join(t.TempDir(), "fresh.db")

		// Non-regular directory passed as backup source.
		dirSrc := filepath.Join(dir, "not-a-file.db.enc")
		if err := os.Mkdir(dirSrc, 0o700); err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		code := run([]string{
			"restore", "-dry-run", "-database", freshDB, "-backup-dir", bkDir,
			"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, dirSrc,
		}, &out, &errOut)
		if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "not a regular file") {
			t.Fatalf("directory src not rejected in dry-run: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
		}

		// Symlink backup source pointing to a real backup with matching sidecar manifest.
		if runtime.GOOS != "windows" {
			symSrc := filepath.Join(dir, "linked.db.enc")
			if err := os.Symlink(bkPath, symSrc); err != nil {
				t.Fatal(err)
			}
			mfBytes, err := os.ReadFile(bkPath + ".manifest.json")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(symSrc+".manifest.json", mfBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			out.Reset()
			errOut.Reset()
			code = run([]string{
				"restore", "-dry-run", "-database", freshDB, "-backup-dir", bkDir,
				"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, symSrc,
			}, &out, &errOut)
			if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "must not be a symlink") {
				t.Fatalf("symlink src not rejected in dry-run: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
			}
		}
	})

	t.Run("older_schema_hint_conditional_on_encrypted_and_checked_early_in_dry_run", func(t *testing.T) {
		allowSyntheticPlaintext(t)
		dir := t.TempDir()
		v1DB := seedV1Database(t, dir)
		encKey := testKey(t)
		signKey := []byte(strings.Repeat("s", 32))
		signKeyFile := writeSecret(t, string(signKey), 0o600)
		encKeyFile := writeKeyFile(t, dir, "enc.key", encKey)

		// 1. Encrypted older-schema backup: must NOT tell operator to migrate a copy first.
		encDir := filepath.Join(dir, "enc-backups")
		encBk, _ := makeSignedEncryptedBackupAt(t, v1DB, encDir, encKey, signKey, now.Add(-time.Hour))

		cfgEnc := encConfig(v1DB, encKey)
		cfgEnc.BackupDir = encDir
		cfgEnc.BackupKey = signKey
		for _, deep := range []bool{false, true} {
			rep := verifyOneBackupAt(ctx, encBk, cfgEnc, backupVerifyOpts{Deep: deep, MaxAge: 26 * time.Hour}, now)
			if rep.OK || !hasVerifyCategory(rep.Findings, "incompatible") {
				t.Fatalf("encrypted older schema (deep=%t) not flagged incompatible: %+v", deep, rep)
			}
			for _, f := range rep.Findings {
				if strings.Contains(f.Message, "migrating a copy first") {
					t.Fatalf("encrypted older schema finding (deep=%t) should not suggest migrating a copy: %q", deep, f.Message)
				}
			}
			if !hasFindingContaining(rep.Findings, "take a fresh backup after upgrade") {
				t.Fatalf("encrypted older schema finding (deep=%t) missing encrypted hint: %+v", deep, rep.Findings)
			}
		}

		// Dry-run WITHOUT decryption key (deep check cannot run): early manifest check MUST still report older schema!
		freshDB := filepath.Join(t.TempDir(), "fresh.db")
		var out, errOut bytes.Buffer
		code := run([]string{
			"restore", "-dry-run", "-database", freshDB, "-backup-dir", encDir,
			"-backup-key-file", signKeyFile, encBk,
		}, &out, &errOut)
		if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") ||
			!strings.Contains(out.String(), "older than this binary") ||
			!strings.Contains(out.String(), "take a fresh backup after upgrade") ||
			strings.Contains(out.String(), "migrating a copy first") {
			t.Fatalf("encrypted dry-run without key did not report early encrypted older-schema blocker: code=%d stdout=%s stderr=%s",
				code, out.String(), errOut.String())
		}

		// Dry-run WITH decryption key: also uses encrypted hint without duplicating or mentioning migrate.
		out.Reset()
		errOut.Reset()
		code = run([]string{
			"restore", "-dry-run", "-database", freshDB, "-backup-dir", encDir,
			"-backup-encryption-key-file", encKeyFile, "-backup-key-file", signKeyFile, encBk,
		}, &out, &errOut)
		if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") ||
			!strings.Contains(out.String(), "take a fresh backup after upgrade") ||
			strings.Contains(out.String(), "migrating a copy first") {
			t.Fatalf("encrypted dry-run with key unexpected output: code=%d stdout=%s stderr=%s",
				code, out.String(), errOut.String())
		}

		// 2. Plaintext older-schema backup: DOES suggest migrating a copy first.
		plainDir := filepath.Join(dir, "plain-backups")
		plainCfg := testConfigFor(v1DB)
		plainCfg.BackupDir = plainDir
		plainCfg.BackupKey = signKey
		_, plainBk, err := backupToWithAnchorAt(ctx, plainCfg, plainDir, "scheduled", nil, RollbackAnchorPath(plainDir), now.Add(-time.Hour))
		if err != nil {
			t.Fatalf("plaintext v1 backup: %v", err)
		}
		for _, deep := range []bool{false, true} {
			rep := verifyOneBackupAt(ctx, plainBk, plainCfg, backupVerifyOpts{Deep: deep, MaxAge: 26 * time.Hour}, now)
			if rep.OK || !hasFindingContaining(rep.Findings, "migrating a copy first") {
				t.Fatalf("plaintext older schema (deep=%t) missing migrate hint: %+v", deep, rep.Findings)
			}
		}
		out.Reset()
		errOut.Reset()
		code = run([]string{
			"restore", "-dry-run", "-database", freshDB, "-backup-dir", plainDir,
			"-backup-key-file", signKeyFile, plainBk,
		}, &out, &errOut)
		if code != exitFailure || !strings.Contains(out.String(), "BLOCKED") || !strings.Contains(out.String(), "migrating a copy first") {
			t.Fatalf("plaintext dry-run missing migrate hint: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
		}
	})
}

func hasFindingContaining(findings []backupVerifyFinding, substr string) bool {
	for _, f := range findings {
		if strings.Contains(f.Message, substr) {
			return true
		}
	}
	return false
}

func hasVerifyCategory(findings []backupVerifyFinding, cat string) bool {
	for _, f := range findings {
		if f.Category == cat {
			return true
		}
	}
	return false
}
