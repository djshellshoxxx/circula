package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// operatorPasswordEnv and operatorPasswordFileEnv carry the operator password
// or a 0600 file holding it for admin create-operator. The password is never
// accepted as a command-line argument.
const (
	operatorPasswordEnv     = envPrefix + "OPERATOR_PASSWORD"
	operatorPasswordFileEnv = envPrefix + "OPERATOR_PASSWORD_FILE"
)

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
	var dryRun bool
	cfg, rest, code, done := resolveFlags("migrate", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "report pending migrations without changing anything")
	})
	if done {
		return code
	}
	if !noExtraArgs("migrate", rest, stderr) {
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	state, err := inspectSchema(ctx, cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: migrate: %v\n", err)
		return exitFailure
	}
	if err := state.CheckNotNewer(); err != nil {
		fmt.Fprintf(stderr, "circula: migrate: %v\n", err)
		return exitFailure
	}
	if state.Pending() == 0 {
		fmt.Fprintf(stdout, "schema is up to date at v%d; nothing to do\n", state.Applied)
		return exitOK
	}
	fmt.Fprintf(stdout, "pending migrations: v%d to v%d\n", state.Applied, state.Known)
	if dryRun {
		return exitOK
	}
	if state.Exists && state.Applied > 0 {
		// The pre-migration backup must not be plaintext unless the operator
		// opted out (SEC-028); refuse before anything is locked or changed.
		if err := requireBackupEncryption(cfg); err != nil {
			fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
			return exitUsage
		}
	}
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lock.Release() }()
	if state.Exists && state.Applied > 0 {
		mf, path, err := preMigrationSafeguard(ctx, cfg, state)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %v\n", err)
			return exitFailure
		}
		fmt.Fprintf(stdout, "pre-migration backup: %s (verified: checksum, integrity ok, schema v%d; ledger: %s)\n",
			path, mf.SchemaVersion, mf.Ledger.Status)
	}
	if _, err := secureDatabase(cfg.Database); err != nil {
		fmt.Fprintf(stderr, "circula: migrate: %v\n", err)
		return exitFailure
	}
	st, err := openStore(ctx, cfg.Database, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: migrate failed (database left at its previous version): %v\n", err)
		return exitFailure
	}
	defer func() { _ = st.Close() }()
	svc, cleanupSvc, err := newServiceWithCleanup(st, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %v\n", err)
		return exitFailure
	}
	defer cleanupSvc()
	if err := svc.CheckStorage(ctx); err != nil {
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
		fmt.Fprintf(stderr, "circula: verify after migration: %v\n", err)
		return exitFailure
	}
	if !printChecks(stdout, checks) {
		fmt.Fprintln(stderr, "circula: ledger verification failed after migration; restore the pre-migration backup (OPS-023)")
		return exitLedgerFailed
	}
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
	if err := requireBackupEncryption(cfg); err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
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
	if err := checkKeyApart(cfg, filepath.Dir(dest)); err != nil {
		fmt.Fprintf(stderr, "circula: backup refused: %v\n", err)
		return exitUsage
	}
	raw, err := openRaw(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup: %v\n", err)
		return exitFailure
	}
	defer func() { _ = raw.Close() }()
	ledger := func(ctx context.Context, path string) (LedgerSummary, error) { return verifyFile(ctx, path, cfg) }
	mf, err := snapshotWith(ctx, raw, dest, "manual", now, ledger, snapshotKeys{Sign: cfg.BackupKey, Encrypt: cfg.BackupEncryptionKey})
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup failed: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "backup: %s\nmanifest: %s.manifest.json\nsha256: %s\nschema: v%d\nledger: %s\nencrypted: %t\n",
		dest, dest, mf.SHA256, mf.SchemaVersion, mf.Ledger.Status, mf.Encrypted)
	printHistoricalLimits(stdout, mf.Ledger.HistoricalLimits)
	if !mf.Encrypted {
		fmt.Fprintln(stderr, "circula: WARNING: the backup is not encrypted (no backup-encryption-key configured); it holds password hashes and every member's data in the clear (OPS-019, SEC-028)")
	}
	if mf.Ledger.Status == "failed" {
		fmt.Fprintln(stderr, "circula: WARNING: the backup contains a ledger verification failure; see verify-ledger")
		return exitLedgerFailed
	}
	return exitOK
}

func cmdRestore(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var overwrite, allowUnsigned bool
	cfg, rest, code, done := resolveFlags("restore", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&allowUnsigned, "allow-unsigned", false, "restore a backup that carries no verifiable manifest signature (no backup-key); only for files you made yourself and kept safe")
		fs.BoolVar(&overwrite, "overwrite", false, "replace an existing database (a pre-restore backup is taken first)")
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
	m, err := readManifest(src + ".manifest.json")
	if err != nil {
		fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
		return exitFailure
	}
	if err := checkEncryptionPolicy(src, m, cfg); err != nil {
		fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
		return exitFailure
	}
	if err := verifyBackupFile(src, m); err != nil {
		fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
		return exitFailure
	}
	authenticated, err := checkManifestAuth(m, cfg.BackupKey)
	if err != nil {
		fmt.Fprintf(stderr, "circula: restore refused: %v\n", err)
		return exitFailure
	}
	if !authenticated && !allowUnsigned {
		fmt.Fprintln(stderr, "circula: restore refused: no backup-key is configured, so this backup cannot be authenticated "+
			"(a forged or substituted file would be accepted). Configure backup-key-file with the key the backup was signed under, "+
			"or pass -allow-unsigned if you made and stored this file yourself (SA2-11)")
		return exitFailure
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
	// L1: plaintext a killed restore left beside the database goes first.
	sweepRestoreLeftovers(ctx, cfg.Database)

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
		mf, path, err := backupTo(ctx, cfg, cfg.BackupDir, "pre-restore", nil)
		if err != nil {
			fmt.Fprintf(stderr, "circula: restore refused: pre-restore backup failed, nothing changed: %v\n", err)
			return exitFailure
		}
		fmt.Fprintf(stdout, "pre-restore backup: %s (ledger: %s)\n", path, mf.Ledger.Status)
	}

	// The staging copy is plaintext: created exclusively with mode 0600, and
	// overwritten before it is removed on every failure path (L1).
	partial := cfg.Database + restorePartialSuffix
	if m.Encrypted {
		sum, size, err := decryptFile(src, partial, cfg.BackupEncryptionKey)
		if err == nil && (sum != m.PlaintextSHA256 || size != m.PlaintextBytes) {
			secureRemoveRestoreFiles(partial)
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
			secureRemoveRestoreFiles(partial)
			fmt.Fprintf(stderr, "circula: restore refused: backup file changed after verification; the current database was not touched\n")
			return exitFailure
		}
	}
	fail := func(format string, a ...any) int {
		secureRemoveRestoreFiles(partial)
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
		secureRemoveRestoreFiles(partial)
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
			secureRemoveRestoreFiles(partial)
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
	if authenticated {
		fmt.Fprintln(stdout, "backup signature: valid (backup-key)")
	} else {
		fmt.Fprintln(stdout, "WARNING: the backup is not authenticated (no backup-key configured): ledger and audit chains verified, but "+
			"accounts, password hashes and sessions are not covered by any check. Restore only files you trust.")
	}
	if err := writeRestoreRecord(cfg.BackupDir, m, restoredAt, true, src); err != nil {
		fmt.Fprintf(stderr, "circula: warning: restore record not written: %v\n", err)
	}
	if err := recordRestoreAudit(ctx, cfg, m); err != nil {
		fmt.Fprintf(stderr, "circula: warning: restore audit event not written: %v\n", err)
	}
	return exitOK
}

// checkEncryptionPolicy decides, before any bytes are decrypted, whether this
// backup may be restored under the configured encryption settings (OPS-019).
func checkEncryptionPolicy(src string, m *Manifest, cfg *Config) error {
	sniffed := isEncryptedBackup(src)
	switch {
	case m.Encrypted && !sniffed:
		return errors.New("manifest says the backup is encrypted but the file has no CIRCBK1 header")
	case !m.Encrypted && sniffed:
		return errors.New("the file is an encrypted backup but its manifest says it is not; the manifest was altered or belongs to another file")
	case m.Encrypted && len(cfg.BackupEncryptionKey) == 0:
		return errors.New("the backup is encrypted; configure backup-encryption-key (or backup-encryption-key-file) with the key it was written under")
	}
	if err := checkManifestCipher(m); err != nil {
		return err
	}
	if !m.Encrypted && cfg.BackupRequireEncryption {
		return errors.New("the backup is not encrypted and backup-require-encryption is on (SEC-028); " +
			"to restore a plaintext backup you trust, opt out for this restore with backup-require-encryption=false " +
			"(flag -backup-require-encryption=false or env " + envName("backup-require-encryption") + "=false)")
	}
	return nil
}

// checkManifestCipher refuses a manifest whose cipher this binary does not
// implement, or that names a cipher for a plaintext backup (I3), so that a
// future container format is dispatched explicitly, never guessed.
func checkManifestCipher(m *Manifest) error {
	switch {
	case m.Encrypted && m.Cipher != cipherName:
		return fmt.Errorf("the backup uses cipher %q, which this binary does not support (it reads %s)", m.Cipher, cipherName)
	case !m.Encrypted && m.Cipher != "":
		return fmt.Errorf("the manifest names cipher %q but says the backup is not encrypted; the manifest was altered", m.Cipher)
	}
	return nil
}

// checkKeyApart refuses to write backups into dir when dir holds the
// backup-encryption-key-file at any depth (SEC-028: the key is not stored
// alongside the backups).
func checkKeyApart(cfg *Config, dir string) error {
	if cfg.BackupEncryptionKeyFile == "" {
		return nil
	}
	inside, err := keyFileInside(cfg.BackupEncryptionKeyFile, dir)
	if err != nil {
		return fmt.Errorf("checking where the backup-encryption-key-file is: %w", err)
	}
	if inside {
		return fmt.Errorf("the destination directory %s holds the backup-encryption-key-file; write backups where the key is not (SEC-028)", dir)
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
}

func writeRestoreRecord(dir string, m *Manifest, at time.Time, ok bool, src string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	rec := restoreRecord{
		BackupCreatedAt:   m.CreatedAt,
		BackupSHA256:      m.SHA256,
		BackupFile:        filepath.Base(src),
		RestoredAt:        at,
		LedgerOK:          ok,
		MayBeMissingAfter: m.CreatedAt,
	}
	name := filepath.Join(dir, "restore-"+at.Format("20060102T150405Z")+".json")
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
		fmt.Fprintln(stderr, "usage: circula admin create-operator -login <login> [-password-file <path>]  (password from -password-file, "+operatorPasswordFileEnv+", "+operatorPasswordEnv+" or stdin)")
		return exitUsage
	}
	var login, passwordFile string
	cfg, rest, code, done := resolveFlags("admin create-operator", args[1:], stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&login, "login", "", "login name for the new operator")
		fs.StringVar(&passwordFile, "password-file", "", "file holding the operator password (env "+operatorPasswordFileEnv+")")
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
	if passwordFile == "" {
		if v, ok := os.LookupEnv(operatorPasswordFileEnv); ok && v != "" {
			passwordFile = v
		}
	}
	password, err := readOperatorPassword(passwordFile)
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

// readOperatorPassword reads the password from passwordFile (enforcing 0600
// permissions on Unix via readSecretFile), from the environment, or, when
// neither is set, from the first line of stdin. It is never taken from the
// command line.
func readOperatorPassword(passwordFile string) (string, error) {
	envVal, envSet := os.LookupEnv(operatorPasswordEnv)
	envSet = envSet && envVal != ""
	if passwordFile != "" && envSet {
		return "", fmt.Errorf("password-file set together with %s; configure the password in one place", operatorPasswordEnv)
	}
	if passwordFile != "" {
		pw, err := readSecretFile(passwordFile)
		if err != nil {
			return "", fmt.Errorf("password-file: %w", err)
		}
		if pw == "" {
			return "", fmt.Errorf("password-file %s is empty", passwordFile)
		}
		return pw, nil
	}
	if envSet {
		return envVal, nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" {
		return "", fmt.Errorf("no password: set -password-file, %s, %s, or pipe the password on stdin", operatorPasswordFileEnv, operatorPasswordEnv)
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
