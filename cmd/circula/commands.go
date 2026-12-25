package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// operatorPasswordEnv carries the operator password for admin create-operator.
// The password is never accepted as a command-line argument.
const operatorPasswordEnv = envPrefix + "OPERATOR_PASSWORD"

// resolveFlags parses a command's flags with the shared settings and returns
// the configuration. done reports that the caller must return code.
func resolveFlags(name string, args []string, stderr io.Writer, extra func(*flag.FlagSet)) (cfg *Config, rest []string, code int, done bool) {
	fs := newFlagSet(name, stderr)
	sf := bindSettingFlags(fs)
	if extra != nil {
		extra(fs)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, nil, exitOK, true
		}
		return nil, nil, exitUsage, true
	}
	c, _, err := sf.Resolve(os.LookupEnv, false)
	if err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		return nil, nil, exitUsage, true
	}
	return c, fs.Args(), exitOK, false
}

// noExtraArgs refuses leftover arguments. The flag package stops at the first
// non-flag word, so an unquoted value ("-reason fraud suspected"), or a flag
// written after a stray word ("migrate now -dry-run"), would otherwise be
// dropped without a word: a shortened audit reason, or a real migration where
// a dry run was asked for.
func noExtraArgs(name string, rest []string, stderr io.Writer) bool {
	if len(rest) == 0 {
		return true
	}
	fmt.Fprintf(stderr, "circula: %s: unexpected arguments: %v (quote values that contain spaces; flags come before other words)\n", name, rest)
	return false
}

func printChecks(w io.Writer, checks []networkCheck) bool {
	ok := true
	networks := 0
	for _, c := range checks {
		label := "platform audit"
		if !c.Platform {
			label = "network " + c.Slug
			networks++
		}
		if c.OK {
			fmt.Fprintf(w, "%s: ok\n", label)
		} else {
			ok = false
			fmt.Fprintf(w, "%s: FAILED\n", label)
			for _, f := range c.Findings {
				fmt.Fprintf(w, "  - %s\n", f)
			}
		}
		if !c.Platform {
			printHistoricalLimits(w, c.HistoricalLimits)
		}
	}
	if networks == 0 {
		fmt.Fprintln(w, "no networks to verify")
	}
	return ok
}

func cmdMigrate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var dryRun, preflight bool
	cfg, rest, code, done := resolveFlags("migrate", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "report pending migrations without changing anything")
		fs.BoolVar(&preflight, "preflight", false, "rehearse the migration on a private copy and report blocking problems; the database is not changed")
	})
	if done {
		return code
	}
	if !noExtraArgs("migrate", rest, stderr) {
		return exitUsage
	}
	if preflight {
		ctx, stop := withInterrupt(ctx)
		defer stop()
		return runMigratePreflight(ctx, cfg, stdout, stderr)
	}
	logger := newLogger(cfg, stderr)
	m := newMetrics(time.Now().UTC())
	return runMigrate(ctx, cfg, dryRun, stdout, stderr, logger, m)
}

func runMigrate(ctx context.Context, cfg *Config, dryRun bool, stdout, stderr io.Writer, logger *slog.Logger, m *metrics) int {
	if logger == nil {
		logger = newLogger(cfg, stderr)
	}
	if m == nil {
		m = newMetrics(time.Now().UTC())
	}
	start := time.Now()
	ctx, stop := withInterrupt(ctx)
	defer stop()
	state, err := inspectSchema(ctx, cfg.Database)
	if err != nil {
		m.migrationRan("failed")
		logger.Error("migration_failed", "from_version", 0, "to_version", binarySchemaVersion(),
			"duration_ms", time.Since(start).Milliseconds(), "result", "failed", "error", err.Error())
		fmt.Fprintf(stderr, "circula: migrate: %v\n", err)
		return exitFailure
	}
	if err := state.CheckNotNewer(); err != nil {
		m.migrationRan("refused")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", state.Known,
			"duration_ms", time.Since(start).Milliseconds(), "result", "refused", "error", err.Error())
		fmt.Fprintf(stderr, "circula: migrate: %v\n", err)
		return exitFailure
	}
	if state.Pending() == 0 {
		fmt.Fprintf(stdout, "schema is up to date at v%d; nothing to do\n", state.Applied)
		if !dryRun {
			logger.Info("migration_start", "from_version", state.Applied, "to_version", state.Applied, "pending", 0)
			m.migrationRan("noop")
			logger.Info("migration_complete", "from_version", state.Applied, "to_version", state.Applied,
				"duration_ms", time.Since(start).Milliseconds(), "result", "noop")
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "pending migrations: v%d to v%d\n", state.Applied, state.Known)
	if dryRun {
		return exitOK
	}
	logger.Info("migration_start", "from_version", state.Applied, "to_version", state.Known, "pending", state.Pending())
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		m.migrationRan("refused")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", state.Known,
			"duration_ms", time.Since(start).Milliseconds(), "result", "refused", "error", err.Error())
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lock.Release() }()
	if state.Exists && state.Applied > 0 {
		mf, path, err := preMigrationSafeguard(ctx, cfg, state)
		if err != nil {
			m.migrationRan("refused")
			logger.Error("migration_failed", "from_version", state.Applied, "to_version", state.Known,
				"duration_ms", time.Since(start).Milliseconds(), "result", "refused", "error", err.Error())
			fmt.Fprintf(stderr, "circula: %v\n", err)
			return exitFailure
		}
		m.backupSucceeded(mf.CreatedAt)
		fmt.Fprintf(stdout, "pre-migration backup: %s (verified: checksum, integrity ok, schema v%d; ledger: %s)\n",
			path, mf.SchemaVersion, mf.Ledger.Status)
	}
	if _, err := secureDatabase(cfg.Database); err != nil {
		m.migrationRan("failed")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", state.Known,
			"duration_ms", time.Since(start).Milliseconds(), "result", "failed", "error", err.Error())
		fmt.Fprintf(stderr, "circula: migrate: %v\n", err)
		return exitFailure
	}
	st, err := openStore(ctx, cfg.Database, cfg)
	if err != nil {
		m.migrationRan("failed")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", state.Known,
			"duration_ms", time.Since(start).Milliseconds(), "result", "failed", "error", err.Error())
		fmt.Fprintf(stderr, "circula: migrate failed (database left at its previous version): %v\n", err)
		return exitFailure
	}
	defer func() { _ = st.Close() }()
	svc, cleanupSvc, err := newServiceWithCleanup(st, cfg)
	if err != nil {
		m.migrationRan("failed")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", binarySchemaVersion(),
			"duration_ms", time.Since(start).Milliseconds(), "result", "failed", "error", err.Error())
		fmt.Fprintf(stderr, "circula: %v\n", err)
		return exitFailure
	}
	defer cleanupSvc()
	if err := svc.CheckStorage(ctx); err != nil {
		m.migrationRan("failed")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", binarySchemaVersion(),
			"duration_ms", time.Since(start).Milliseconds(), "result", "failed", "error", err.Error())
		fmt.Fprintf(stderr, "circula: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "migrated to v%d\n", binarySchemaVersion())
	// DEC-014: migrate is not gated by break-glass but leaves a platform audit
	// record. The schema change has already committed, so a failure here is
	// reported as a warning, as for the restore audit event.
	if err := svc.RecordMigration(ctx, domain.SystemActor("migrate"), state.Applied, binarySchemaVersion()); err != nil {
		fmt.Fprintf(stderr, "circula: warning: migration audit event not written: %v\n", err)
	}
	checks, err := verifyAllNetworks(ctx, svc, "migrate-verify", "")
	if err != nil {
		m.migrationRan("failed")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", binarySchemaVersion(),
			"duration_ms", time.Since(start).Milliseconds(), "result", "failed", "error", err.Error())
		fmt.Fprintf(stderr, "circula: verify after migration: %v\n", err)
		return exitFailure
	}
	if !printChecks(stdout, checks) {
		m.migrationRan("failed")
		logger.Error("migration_failed", "from_version", state.Applied, "to_version", binarySchemaVersion(),
			"duration_ms", time.Since(start).Milliseconds(), "result", "failed", "error", "ledger verification failed after migration")
		fmt.Fprintln(stderr, "circula: ledger verification failed after migration; restore the pre-migration backup (OPS-023)")
		return exitLedgerFailed
	}
	m.migrationRan("applied")
	logger.Info("migration_complete", "from_version", state.Applied, "to_version", binarySchemaVersion(),
		"duration_ms", time.Since(start).Milliseconds(), "result", "applied")
	return exitOK
}

func cmdBackup(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, done := resolveFlags("backup", args, stderr, nil)
	if done {
		return code
	}
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: circula backup [flags] <dest-file-or-directory>")
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	state, err := inspectSchema(ctx, cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup: %v\n", err)
		return exitFailure
	}
	if !state.Exists {
		fmt.Fprintf(stderr, "circula: backup: database %s does not exist\n", cfg.Database)
		return exitFailure
	}
	now := time.Now().UTC()
	dest := rest[0]
	if fi, err := os.Stat(dest); err == nil && fi.IsDir() {
		dest = filepath.Join(dest, backupFileNameFor(cfg, now))
	} else if strings.HasSuffix(dest, string(filepath.Separator)) {
		fmt.Fprintf(stderr, "circula: backup: destination directory %s does not exist\n", dest)
		return exitFailure
	}
	raw, err := openRaw(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup: %v\n", err)
		return exitFailure
	}
	defer func() { _ = raw.Close() }()
	ledger := func(ctx context.Context, path string) (LedgerSummary, error) { return verifyFile(ctx, path, cfg) }
	purpose, err := plaintextPurpose(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup refused: %v\n", err)
		return exitFailure
	}
	anchorPath := rollbackAnchorPathForBackup(filepath.Dir(dest), cfg.BackupKey)
	mf, err := snapshotWith(ctx, raw, dest, "manual", now, ledger, snapshotKeys{
		Sign:               cfg.BackupKey,
		Encrypt:            cfg.BackupEncryptionKey,
		Purpose:            purpose,
		RollbackAnchorPath: anchorPath,
	})
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup failed: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "backup: %s\nmanifest: %s.manifest.json\nsha256: %s\nschema: v%d\nledger: %s\nencrypted: %t\nplaintext: %t\n",
		dest, dest, mf.SHA256, mf.SchemaVersion, mf.Ledger.Status, mf.Encrypted, mf.Plaintext)
	if mf.BackupSeq > 0 {
		fmt.Fprintf(stdout, "backup_seq: %d\n", mf.BackupSeq)
	}
	printHistoricalLimits(stdout, mf.Ledger.HistoricalLimits)
	if mf.Plaintext {
		fmt.Fprintf(stderr, "circula: WARNING: the backup is PLAINTEXT (purpose %s, backup-allow-plaintext-synthetic); it holds password hashes and member data in the clear (OPS-019, SEC-028). Use only for synthetic data.\n", mf.Purpose)
	}
	if mf.Ledger.Status == "failed" {
		fmt.Fprintln(stderr, "circula: WARNING: the backup contains a ledger verification failure; see verify-ledger")
		return exitLedgerFailed
	}
	return exitOK
}

func cmdRestore(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var dryRun, overwrite, allowUnsigned, allowLegacyPlaintext, allowRollback bool
	cfg, rest, code, done := resolveFlags("restore", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "preview and verify restore readiness without modifying the target database or taking a pre-restore backup")
		fs.BoolVar(&allowUnsigned, "allow-unsigned", false, "restore a backup that carries no verifiable manifest signature (no backup-key); only for files you made yourself and kept safe")
		fs.BoolVar(&overwrite, "overwrite", false, "replace an existing database (a pre-restore backup is taken first)")
		fs.BoolVar(&allowLegacyPlaintext, "allow-plaintext-legacy-restore", false, "restore a plaintext backup taken before encryption was required while a backup-encryption-key is configured (SEC-028); logged in the restore record")
		fs.BoolVar(&allowRollback, "allow-rollback", false, "permit restoring an older backup than recorded in the rollback anchor (tampered anchors and equivocating backups are still refused); logged in the restore record")
	})
	if done {
		return code
	}
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: circula restore [flags] <backup-file>")
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	src := rest[0]
	if dryRun {
		return runRestoreDryRun(ctx, cfg, src, overwrite, allowUnsigned, allowLegacyPlaintext, allowRollback, stdout, stderr)
	}
	m, err := readManifest(src + ".manifest.json")
	if err != nil {
		fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
		return exitFailure
	}
	if err := checkEncryptionPolicy(src, m, cfg, allowLegacyPlaintext); err != nil {
		fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
		return exitFailure
	}
	legacyPlaintext := !m.Encrypted && allowLegacyPlaintext
	switch {
	case legacyPlaintext:
		// SEC-028 recovery under a configured key: explicit, warned, and recorded in the restore record.
		fmt.Fprintln(stderr, "circula: WARNING: -allow-plaintext-legacy-restore: restoring a PLAINTEXT backup while a backup-encryption-key is configured. This is logged in the restore record. Re-take the backup with the key (OPS-019, SEC-028).")
	case !m.Encrypted:
		// Old plaintext backups stay restorable for recovery (SEC-028), with a warning.
		fmt.Fprintln(stderr, "circula: WARNING: restoring a PLAINTEXT backup; plaintext backups are restricted to synthetic development and testing data (OPS-019, SEC-028). Re-take the backup with backup-encryption-key configured.")
	}
	if allowRollback {
		fmt.Fprintln(stderr, "circula: WARNING: -allow-rollback: rollback protection override enabled; restoring an older backup is permitted (tampered anchors and equivocating backups are still refused). This is logged in the restore record.")
	}
	// Verify checksum, manifest HMAC, and rollback anchors BEFORE taking any
	// pre-restore backup so a pre-restore snapshot cannot alter rollback state
	// or run before an invalid/rolled-back backup is refused.
	var authenticated bool
	if len(cfg.BackupKey) > 0 {
		authenticated, err = verifyBackupForRestoreInDir(src, cfg.BackupDir, m, cfg.BackupKey, allowRollback)
		if err != nil {
			fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
			return exitFailure
		}
	} else {
		if err := verifyBackupFile(src, m); err != nil {
			fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
			return exitFailure
		}
		if !allowUnsigned {
			fmt.Fprintln(stderr, "circula: restore refused: no backup-key is configured, so this backup cannot be authenticated "+
				"(a forged or substituted file would be accepted). Configure backup-key-file with the key the backup was signed under, "+
				"or pass -allow-unsigned if you made and stored this file yourself (SA2-11)")
			return exitFailure
		}
		// Even when -allow-unsigned waives backup-key authentication, fail
		// closed if a symlink or non-regular entry is planted at an anchor path,
		// and enforce any unsigned rollback anchor present in either directory.
		if err := rejectNonRegularRollbackAnchors(src, cfg.BackupDir); err != nil {
			fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
			return exitFailure
		}
		if err := checkBackupRestoreRollbackInDir(src, cfg.BackupDir, m, nil, allowRollback); err != nil {
			fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
			return exitFailure
		}
	}
	if m.SchemaVersion > binarySchemaVersion() {
		fmt.Fprintf(stderr, "circula: restore refused: backup schema v%d is newer than this binary (v%d)\n", m.SchemaVersion, binarySchemaVersion())
		return exitFailure
	}

	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lock.Release() }()

	state, err := inspectSchema(ctx, cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: restore: %v\n", err)
		return exitFailure
	}
	if state.Exists {
		if !overwrite {
			fmt.Fprintf(stderr, "circula: restore refused: %s exists and would be replaced; re-run with -overwrite once the current data is not needed\n", cfg.Database)
			return exitFailure
		}
		mf, path, err := backupToWithAnchor(ctx, cfg, cfg.BackupDir, "pre-restore", nil, "")
		if err != nil {
			fmt.Fprintf(stderr, "circula: restore refused: pre-restore backup failed, nothing changed: %v\n", err)
			return exitFailure
		}
		fmt.Fprintf(stdout, "pre-restore backup: %s (ledger: %s)\n", path, mf.Ledger.Status)
	}

	partial := cfg.Database + ".restore-partial"
	rmPartial := removeDBFiles
	if m.Encrypted {
		rmPartial = secureRemoveDB
	}
	rmPartial(partial)
	if m.Encrypted {
		sum, size, err := decryptFile(src, partial, cfg.BackupEncryptionKey)
		if err == nil && (sum != m.PlaintextSHA256 || size != m.PlaintextBytes) {
			secureRemoveDB(partial)
			err = errors.New("decrypted data does not match the plaintext checksum in the manifest")
		}
		if err != nil {
			fmt.Fprintf(stderr, "circula: restore refused: %v; the current database was not touched\n", err)
			return exitFailure
		}
	} else if err := copyFileSync(src, partial); err != nil {
		// copyFileSync removes only files it created. A destination that
		// appeared concurrently and caused O_EXCL to fail is not ours.
		fmt.Fprintf(stderr, "circula: restore: copy failed: %v\n", err)
		return exitFailure
	}
	if !m.Encrypted {
		// A3-01: the file was checked before the pre-restore backup ran; re-hash the
		// copy we will actually restore so a swap in that window is caught.
		if sum, size, err := fileSHA256(partial); err != nil || sum != m.SHA256 || size != m.Bytes {
			removeDBFiles(partial)
			fmt.Fprintf(stderr, "circula: restore refused: backup file changed after verification; the current database was not touched\n")
			return exitFailure
		}
	}
	fail := func(format string, a ...any) int {
		rmPartial(partial)
		fmt.Fprintf(stderr, "circula: restore refused: "+format+"; the current database was not touched\n", a...)
		return exitFailure
	}
	if res, err := integrityCheck(ctx, partial); err != nil || res != "ok" {
		return fail("integrity check of the copy failed: %v %s", err, res)
	}
	pend, err := inspectSchema(ctx, partial)
	if err != nil {
		return fail("%v", err)
	}
	if pend.Pending() > 0 {
		return fail("backup schema v%d is older than this binary (v%d); restore with the matching binary or run migrate on a copy first", pend.Applied, pend.Known)
	}
	// SA-07: the manifest only vouches for the file bytes, and it sits next to
	// them. Check the ledger and the audit hash chains inside the backup itself,
	// on a throw-away copy, before anything is replaced.
	checks, err := verifyCopy(ctx, partial, cfg)
	if err != nil {
		return fail("ledger verification of the backup could not run: %v", err)
	}
	if !printChecks(stdout, checks) {
		rmPartial(partial)
		fmt.Fprintln(stderr, "circula: restore refused: the backup FAILS ledger or audit-chain verification; the current database was not touched (OPS-020)")
		return exitLedgerFailed
	}

	// A3-F09: older snapshots can contain credentials revoked after backup.
	// Invalidate them on the staging copy, in one audited unit, before replacing
	// the current database. Any failure leaves the current database untouched.
	invalidated, err := invalidateRestoreCopy(ctx, partial, cfg)
	if err != nil {
		return fail("credential invalidation failed: %v", err)
	}
	checks, err = verifyCopy(ctx, partial, cfg)
	if err != nil {
		return fail("verification after credential invalidation failed: %v", err)
	}
	if !printChecks(stdout, checks) {
		return fail("verification after credential invalidation failed")
	}

	// Swap with a way back (CMD-08): the current database is moved aside, not
	// deleted, until the restored one has opened and passed its checks.
	if err := swapDatabase(ctx, cfg.Database, partial, state.Exists, func(ctx context.Context) error {
		st, err := openStore(ctx, cfg.Database, cfg)
		if err != nil {
			return fmt.Errorf("opening the restored database: %w", err)
		}
		svc, cleanupSvc, err := newServiceWithCleanup(st, cfg)
		if err == nil {
			defer cleanupSvc()
			err = svc.CheckStorage(ctx)
		}
		if err != nil {
			_ = st.Close()
			return fmt.Errorf("checking the restored database: %w", err)
		}
		return st.Close()
	}); err != nil {
		// Incomplete rollback/cleanup retains the staged file as recovery evidence.
		// A completed rollback removes its marker and permits ordinary cleanup.
		if checkInterruptedRestore(ctx, cfg.Database) == nil {
			rmPartial(partial)
		}
		fmt.Fprintf(stderr, "circula: restore failed: %v\n", err)
		return exitFailure
	}
	restoredAt := time.Now().UTC().Truncate(time.Second)
	fmt.Fprintf(stdout, "restored %s (backup created %s) into %s at %s\n",
		src, m.CreatedAt.Format(time.RFC3339), cfg.Database, restoredAt.Format(time.RFC3339))
	fmt.Fprintf(stdout, "data written after %s may be missing and must be reconciled from other sources (OPS-020)\n",
		m.CreatedAt.Format(time.RFC3339))
	fmt.Fprintf(stdout, "restored credentials invalidated: sessions=%d api_tokens=%d mfa_challenges=%d break_glass_sessions=%d\n",
		invalidated.Sessions, invalidated.Tokens, invalidated.MFAChallenges, invalidated.BreakGlassSessions)
	if allowRollback {
		fmt.Fprintln(stdout, "rollback override: allow_rollback=true (-allow-rollback)")
	}
	if authenticated {
		fmt.Fprintln(stdout, "backup signature: valid (backup-key)")
	} else {
		fmt.Fprintln(stdout, "WARNING: the backup is not authenticated (no backup-key configured): ledger and audit chains verified, but "+
			"accounts, password hashes and sessions are not covered by any check. Restore only files you trust.")
	}
	if err := writeRestoreRecord(cfg.BackupDir, m, restoredAt, true, src, legacyPlaintext, allowRollback); err != nil {
		fmt.Fprintf(stderr, "circula: warning: restore record not written: %v\n", err)
	}
	if err := recordRestoreAudit(ctx, cfg, m); err != nil {
		fmt.Fprintf(stderr, "circula: warning: restore audit event not written: %v\n", err)
	}
	return exitOK
}

// checkEncryptionPolicy decides, before any bytes are decrypted, whether this
// backup may be restored under the configured encryption settings (OPS-019).
//
// A plaintext backup under a configured key is refused unless the caller
// names the legacy restore option (SEC-028).
func checkEncryptionPolicy(src string, m *Manifest, cfg *Config, allowLegacyPlaintext bool) error {
	sniffed := isEncryptedBackup(src)
	switch {
	case m.Encrypted && !sniffed:
		return errors.New("manifest says the backup is encrypted but the file has no CIRCBK1 header")
	case !m.Encrypted && sniffed:
		return errors.New("the file is an encrypted backup but its manifest says it is not; the manifest was altered or belongs to another file")
	case m.Encrypted && len(cfg.BackupEncryptionKey) == 0:
		return errors.New("the backup is encrypted; configure backup-encryption-key (or backup-encryption-key-file) with the key it was written under")
	case m.Encrypted && m.Plaintext:
		return errors.New("the manifest says the backup is both encrypted and plaintext")
	case !m.Encrypted && len(cfg.BackupEncryptionKey) > 0 && !allowLegacyPlaintext:
		return errors.New("the backup is plaintext but a backup-encryption-key is configured; restore it only for recovery with -allow-plaintext-legacy-restore, which is logged")
	}
	return nil
}

// recordRestoreAudit writes a database.restored event into every network's
// audit chain of the restored database (OPS-020). The restore already
// succeeded, so callers treat a failure as a warning.
func recordRestoreAudit(ctx context.Context, cfg *Config, m *Manifest) error {
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	defer cleanupSvc()
	defer func() { _ = st.Close() }()
	nets, err := svc.OperatorNetworks(ctx, domain.SystemActor("restore"), "")
	if err != nil {
		return err
	}
	var errs []error
	for _, n := range nets {
		if err := svc.RecordRestore(ctx, domain.SystemActor("restore"), n.ID, m.CreatedAt); err != nil {
			errs = append(errs, fmt.Errorf("network %s: %w", n.Slug, err))
		}
	}
	return errors.Join(errs...)
}

// restoreRecord is the local file record of a restore; the ledger audit event
// (database.restored) is written alongside it by recordRestoreAudit.
type restoreRecord struct {
	BackupCreatedAt   time.Time `json:"backup_created_at"`
	BackupSHA256      string    `json:"backup_sha256"`
	BackupFile        string    `json:"backup_file"`
	RestoredAt        time.Time `json:"restored_at"`
	LedgerOK          bool      `json:"ledger_ok"`
	MayBeMissingAfter time.Time `json:"data_may_be_missing_after"`
	// PlaintextLegacyRestore records a plaintext backup restored under a
	// configured key with -allow-plaintext-legacy-restore (SEC-028).
	PlaintextLegacyRestore bool `json:"plaintext_legacy_restore"`
	// AllowRollback records an explicit rollback override passed via
	// -allow-rollback (2026-12-16 owner direction).
	AllowRollback bool `json:"allow_rollback,omitempty"`
}

func writeRestoreRecord(dir string, m *Manifest, at time.Time, ok bool, src string, plaintextLegacy, allowRollback bool) error {
	if err := ensurePrivateDir(dir); err != nil {
		return err
	}
	rec := restoreRecord{
		BackupCreatedAt:        m.CreatedAt,
		BackupSHA256:           m.SHA256,
		BackupFile:             filepath.Base(src),
		RestoredAt:             at,
		LedgerOK:               ok,
		MayBeMissingAfter:      m.CreatedAt,
		PlaintextLegacyRestore: plaintextLegacy,
		AllowRollback:          allowRollback,
	}
	name := filepath.Join(dir, "restore-"+at.UTC().Format("20060102T150405.000000000Z")+".json")
	return writeJSONFile(name, rec)
}

func cmdVerifyLedger(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network string
	cfg, rest, code, done := resolveFlags("verify-ledger", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "verify only this network (id or slug); default all")
	})
	if done {
		return code
	}
	if !noExtraArgs("verify-ledger", rest, stderr) {
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	// Verification records its run in the database, so it is a writer: it must
	// not run beside `serve` (OPS-011, ARC-011).
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lock.Release() }()
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: verify-ledger: %v\n", err)
		return exitFailure
	}
	defer cleanupSvc()
	defer func() { _ = st.Close() }()
	checks, err := verifyAllNetworks(ctx, svc, "cli-verify", network)
	if err != nil {
		fmt.Fprintf(stderr, "circula: verify-ledger: %v\n", err)
		return exitFailure
	}
	if network != "" && summarise(checks).Networks == 0 {
		fmt.Fprintf(stderr, "circula: verify-ledger: no network matches %q\n", network)
		return exitFailure
	}
	if !printChecks(stdout, checks) {
		return exitLedgerFailed
	}
	return exitOK
}

func cmdAdmin(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "create-operator" {
		fmt.Fprintln(stderr, "usage: circula admin create-operator -login <login>  (password from "+operatorPasswordEnv+" or stdin)")
		return exitUsage
	}
	var login string
	cfg, rest, code, done := resolveFlags("admin create-operator", args[1:], stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&login, "login", "", "login name for the new operator")
	})
	if done {
		return code
	}
	if !noExtraArgs("admin create-operator", rest, stderr) {
		return exitUsage
	}
	if login == "" {
		fmt.Fprintln(stderr, "circula: admin create-operator: -login is required")
		return exitUsage
	}
	password, err := readOperatorPassword()
	if err != nil {
		fmt.Fprintf(stderr, "circula: admin create-operator: %v\n", err)
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	// create-operator writes: refuse while `serve` (or another command) holds the database.
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lock.Release() }()
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: admin create-operator: %v\n", err)
		return exitFailure
	}
	defer cleanupSvc()
	defer func() { _ = st.Close() }()
	p, err := svc.RegisterPersonAsOperator(ctx, domain.SystemActor("cli-create-operator"), service.RegisterInput{Login: login, Password: password})
	if err != nil {
		fmt.Fprintf(stderr, "circula: admin create-operator: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "created person %s (login %s)\n", p.ID, p.Login)
	return exitOK
}

// readOperatorPassword reads the password from the environment or, when that
// is unset, the first line of stdin. It is never taken from the command line.
func readOperatorPassword() (string, error) {
	if v, ok := os.LookupEnv(operatorPasswordEnv); ok && v != "" {
		return v, nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" {
		return "", fmt.Errorf("no password: set %s or pipe the password on stdin", operatorPasswordEnv)
	}
	return pw, nil
}

// reportLockError explains a lock failure in operator terms.
func reportLockError(stderr io.Writer, err error, database string) int {
	if errors.Is(err, ErrLocked) {
		fmt.Fprintf(stderr, "circula: %s is in use by another circula process (%s); stop it first\n", database, lockPath(database))
		return exitFailure
	}
	fmt.Fprintf(stderr, "circula: %v\n", err)
	return exitFailure
}

// withInterrupt cancels ctx on Ctrl-C or SIGTERM.
func withInterrupt(parent context.Context) (context.Context, func()) {
	return signalContext(parent)
}
