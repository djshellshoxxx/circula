package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupVerifyTrustNote = "local verification confirms backup file, manifest, and internal chain integrity; proving absence of host-level compromise requires off-host audit-anchor verify"

func init() {
	extraCommands["backup-verify"] = cmdBackupVerify
	extraUsage = append(extraUsage, "  backup-verify [-all] [-deep] [-max-age D] [-allow-unsigned] [-allow-plaintext-legacy-restore] [-allow-rollback] [-json] [backup-file]  verify backup integrity, signatures, rollback anchors, and recoverability (read-only)")
}

type backupVerifyOpts struct {
	All                  bool
	Deep                 bool
	MaxAge               time.Duration
	AllowUnsigned        bool
	AllowLegacyPlaintext bool
	AllowRollback        bool
	// internal flags used by -all mode for non-newest retained archive entries
	skipStalenessCheck bool
	allowOlderInAll    bool
}

type backupVerifyFinding struct {
	Category string `json:"category"` // corrupted, incomplete, stale, unsigned, unauthenticated, rolled_back, equivocating, incompatible, ledger_failed
	Message  string `json:"message"`
}

type backupVerifyEntry struct {
	File          string                `json:"file"`
	Path          string                `json:"-"`
	OK            bool                  `json:"ok"`
	LedgerFailed  bool                  `json:"ledger_failed,omitempty"`
	CreatedAt     *time.Time            `json:"created_at,omitempty"`
	AgeSeconds    int64                 `json:"age_seconds,omitempty"`
	Reason        string                `json:"reason,omitempty"`
	SchemaVersion int                   `json:"schema_version,omitempty"`
	BinarySchema  int                   `json:"binary_schema_version"`
	Encrypted     bool                  `json:"encrypted"`
	Authenticated bool                  `json:"authenticated"`
	DeepVerified  bool                  `json:"deep_verified"`
	Integrity     string                `json:"integrity_check,omitempty"`
	DeepLedger    *LedgerSummary        `json:"deep_ledger_verification,omitempty"`
	Findings      []backupVerifyFinding `json:"findings,omitempty"`
	Warnings      []string              `json:"warnings,omitempty"`
}

type backupVerifyReport struct {
	Mode         string                `json:"mode"` // "single" or "all"
	BackupDir    string                `json:"backup_dir,omitempty"`
	CheckedAt    time.Time             `json:"checked_at"`
	Deep         bool                  `json:"deep"`
	MaxAgeSec    int64                 `json:"max_age_seconds"`
	OK           bool                  `json:"ok"`
	LedgerFailed bool                  `json:"ledger_failed,omitempty"`
	TrustNote    string                `json:"trust_note"`
	Entries      []backupVerifyEntry   `json:"entries"`
	Artifacts    []backupVerifyFinding `json:"directory_artifacts,omitempty"`
	Warnings     []string              `json:"warnings,omitempty"`
}

func defaultBackupVerifyMaxAge(cfg *Config) time.Duration {
	if d := backupStaleThreshold(cfg.BackupInterval); d > 0 {
		return d
	}
	return 26 * time.Hour
}

// verifyOneBackupAt performs read-only verification of a single backup file and
// its sidecars against cfg and opts at now (OPS-018, OPS-019, OPS-020).
func verifyOneBackupAt(ctx context.Context, src string, cfg *Config, opts backupVerifyOpts, now time.Time) backupVerifyEntry {
	now = now.UTC()
	entry := backupVerifyEntry{
		File:         filepath.Base(src),
		Path:         src,
		BinarySchema: binarySchemaVersion(),
	}
	addFinding := func(cat, msg string) {
		for _, existing := range entry.Findings {
			if existing.Category == cat && existing.Message == msg {
				return
			}
		}
		entry.Findings = append(entry.Findings, backupVerifyFinding{Category: cat, Message: msg})
	}
	addWarning := func(msg string) {
		entry.Warnings = append(entry.Warnings, msg)
	}

	fi, err := os.Lstat(src) // #nosec G703 -- operator-selected backup file; Lstat does not follow symlinks.
	if errors.Is(err, fs.ErrNotExist) {
		addFinding("incomplete", fmt.Sprintf("backup file %s does not exist", entry.File))
		return entry
	}
	if err != nil {
		addFinding("corrupted", fmt.Sprintf("stat backup file: %v", err))
		return entry
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		addFinding("incompatible", fmt.Sprintf("backup file %s must not be a symlink", entry.File))
		return entry
	}
	if !fi.Mode().IsRegular() {
		addFinding("incompatible", fmt.Sprintf("backup file %s is not a regular file", entry.File))
		return entry
	}

	m, err := readManifest(src + ".manifest.json")
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "unsupported format"), strings.Contains(msg, "unsupported HMAC version"):
			addFinding("incompatible", msg)
		default:
			addFinding("incomplete", msg)
		}
		return entry
	}

	created := m.CreatedAt.UTC()
	entry.CreatedAt = &created
	entry.AgeSeconds = int64(now.Sub(created).Seconds())
	entry.Reason = m.Reason
	entry.SchemaVersion = m.SchemaVersion
	entry.Encrypted = m.Encrypted
	entry.Integrity = m.Integrity

	if m.CreatedAt.IsZero() {
		addFinding("incomplete", "manifest created_at is missing")
	} else if created.After(now) {
		addWarning(fmt.Sprintf("backup timestamp %s is in the future relative to %s", created.Format(time.RFC3339), now.Format(time.RFC3339)))
	} else if !opts.skipStalenessCheck && opts.MaxAge > 0 && now.Sub(created) > opts.MaxAge {
		addFinding("stale", fmt.Sprintf("backup age %s exceeds max-age %s", now.Sub(created).Round(time.Second), opts.MaxAge))
	}

	// Encryption / cipher compatibility.
	if m.Encrypted {
		if m.Cipher == "" {
			addFinding("incompatible", "encrypted manifest is missing cipher")
		} else if m.Cipher != cipherName {
			addFinding("incompatible", fmt.Sprintf("unsupported backup cipher %q (expected %q)", m.Cipher, cipherName))
		}
	}
	encPolicyErr := checkEncryptionPolicy(src, m, cfg, opts.AllowLegacyPlaintext)
	if encPolicyErr != nil {
		addFinding("incompatible", encPolicyErr.Error())
	} else if !m.Encrypted {
		if opts.AllowLegacyPlaintext && len(cfg.BackupEncryptionKey) > 0 {
			addWarning("plaintext backup accepted via -allow-plaintext-legacy-restore while backup-encryption-key is configured")
		} else {
			addWarning("backup is plaintext (restricted to synthetic development/testing data or legacy recovery)")
		}
	}

	// Schema compatibility: both newer AND older schemas fail restore and must be flagged.
	if m.SchemaVersion > entry.BinarySchema {
		addFinding("incompatible", fmt.Sprintf("backup schema v%d is newer than this binary (v%d)", m.SchemaVersion, entry.BinarySchema))
	} else if m.SchemaVersion < entry.BinarySchema {
		addFinding("incompatible", fmt.Sprintf("backup schema v%d is older than this binary (v%d); restore requires the matching binary or migrating a copy first", m.SchemaVersion, entry.BinarySchema))
	}

	// Manifest-recorded integrity and ledger verification status.
	if m.Integrity != "ok" {
		addFinding("corrupted", fmt.Sprintf("manifest integrity_check is %q (want ok)", m.Integrity))
	}
	if m.Ledger.Status == "failed" {
		entry.LedgerFailed = true
		addFinding("ledger_failed", fmt.Sprintf("manifest records ledger verification failure (failing_networks=%d, platform_audit=%s)", m.Ledger.Failing, m.Ledger.PlatformAudit))
	} else if m.Ledger.Status != "ok" {
		addWarning(fmt.Sprintf("manifest ledger verification status is %q", m.Ledger.Status))
	}

	// File checksum verification.
	if err := verifyBackupFile(src, m); err != nil {
		addFinding("corrupted", err.Error())
	}

	// Manifest HMAC authentication (never bypass invalid/missing HMAC when backup-key is configured).
	if len(cfg.BackupKey) > 0 {
		auth, err := checkManifestAuth(m, cfg.BackupKey)
		if err != nil {
			msg := err.Error()
			switch {
			case strings.Contains(msg, "unsupported manifest HMAC version"):
				addFinding("incompatible", msg)
			case m.HMAC == "":
				addFinding("unsigned", msg)
			default:
				addFinding("unauthenticated", msg)
			}
		} else {
			entry.Authenticated = auth
		}
	} else {
		if !opts.AllowUnsigned {
			addFinding("unsigned", "no backup-key is configured, so this backup cannot be authenticated; configure backup-key-file or pass -allow-unsigned")
		} else {
			addWarning("backup is unauthenticated (no backup-key configured; accepted via -allow-unsigned)")
		}
	}

	// Rollback anchor verification (symlinks/non-regular anchors and equivocation ALWAYS fail closed).
	if err := rejectNonRegularRollbackAnchors(src, cfg.BackupDir); err != nil {
		addFinding("corrupted", err.Error())
	} else {
		allowRB := opts.AllowRollback || opts.allowOlderInAll
		if err := checkBackupRestoreRollbackInDir(src, cfg.BackupDir, m, cfg.BackupKey, allowRB); err != nil {
			msg := err.Error()
			switch {
			case strings.Contains(msg, "equivocation"):
				addFinding("equivocating", msg)
			case strings.Contains(msg, "rollback detected"):
				addFinding("rolled_back", msg)
			case strings.Contains(msg, "HMAC"), strings.Contains(msg, "not signed"), strings.Contains(msg, "unverified rollback anchor"):
				addFinding("unauthenticated", msg)
			default:
				addFinding("corrupted", msg)
			}
		} else if opts.AllowRollback && !opts.allowOlderInAll {
			// Check whether the backup would have been refused without -allow-rollback so we warn explicitly.
			if errNoOverride := checkBackupRestoreRollbackInDir(src, cfg.BackupDir, m, cfg.BackupKey, false); errNoOverride != nil {
				addWarning("rollback protection override active (-allow-rollback): " + errNoOverride.Error())
			}
		}
	}

	// Deep verification: decrypt/copy into a private 0700 temp directory, check
	// plaintext digest, SQLite PRAGMA integrity_check, schema, and full ledger +
	// platform audit-chain verification. Plaintext is ALWAYS scrubbed on exit.
	if opts.Deep && encPolicyErr == nil && (!m.Encrypted || (m.Cipher == cipherName && len(cfg.BackupEncryptionKey) > 0)) {
		deepRes := runDeepBackupCheck(ctx, src, m, cfg)
		entry.DeepVerified = deepRes.ran
		if deepRes.ledger != nil {
			entry.DeepLedger = deepRes.ledger
		}
		if deepRes.ledgerFailed {
			entry.LedgerFailed = true
		}
		for _, f := range deepRes.findings {
			addFinding(f.Category, f.Message)
		}
	}

	entry.OK = len(entry.Findings) == 0 && !entry.LedgerFailed
	return entry
}

type deepBackupResult struct {
	ran          bool
	ledger       *LedgerSummary
	ledgerFailed bool
	checks       []networkCheck
	findings     []backupVerifyFinding
}

// runDeepBackupCheck decrypts or copies src into a private 0700 leased temporary
// directory outside the live DB and backup directories, validates plaintext
// digest, SQLite integrity, schema state, and ledger/audit chains, and ALWAYS
// scrubs plaintext files with secureRemoveDB + secureRemoveAll before returning.
func runDeepBackupCheck(ctx context.Context, src string, m *Manifest, cfg *Config) deepBackupResult {
	var res deepBackupResult
	add := func(cat, msg string) {
		res.findings = append(res.findings, backupVerifyFinding{Category: cat, Message: msg})
	}

	rootTmp, err := os.MkdirTemp("", "circula-verify-*")
	if err != nil {
		add("corrupted", fmt.Sprintf("create private verification directory: %v", err))
		return res
	}
	defer secureRemoveAll(rootTmp)

	work, cleanup, err := newBackupWork(rootTmp)
	if err != nil {
		add("corrupted", fmt.Sprintf("lease private verification directory: %v", err))
		return res
	}
	defer cleanup()

	staged := filepath.Join(work, "verify.db")
	defer secureRemoveDB(staged)

	if m.Encrypted {
		sum, size, err := decryptFile(src, staged, cfg.BackupEncryptionKey)
		if err != nil {
			add("corrupted", fmt.Sprintf("decrypt encrypted backup: %v", err))
			return res
		}
		if sum != m.PlaintextSHA256 || size != m.PlaintextBytes {
			add("corrupted", "decrypted plaintext does not match manifest plaintext_sha256 or plaintext_bytes")
			return res
		}
	} else {
		if err := copyFileSync(src, staged); err != nil {
			add("corrupted", fmt.Sprintf("copy backup for deep verification: %v", err))
			return res
		}
	}

	res.ran = true
	if ic, err := integrityCheck(ctx, staged); err != nil || ic != "ok" {
		add("corrupted", fmt.Sprintf("SQLite integrity_check failed: %v %s", err, ic))
		return res
	}

	stSchema, err := inspectSchema(ctx, staged)
	if err != nil {
		add("corrupted", fmt.Sprintf("inspect backup schema: %v", err))
		return res
	}
	if stSchema.Applied != m.SchemaVersion {
		add("corrupted", fmt.Sprintf("backup database schema v%d does not match manifest schema v%d", stSchema.Applied, m.SchemaVersion))
	}
	if err := stSchema.CheckNotNewer(); err != nil {
		add("incompatible", err.Error())
		return res
	}
	if stSchema.Pending() > 0 {
		add("incompatible", fmt.Sprintf("backup schema v%d is older than this binary (v%d); restore requires the matching binary or migrating a copy first", stSchema.Applied, stSchema.Known))
		return res
	}

	checks, err := verifyCopy(ctx, staged, cfg)
	if err != nil {
		add("corrupted", fmt.Sprintf("ledger verification could not run: %v", err))
		return res
	}
	res.checks = checks
	sum := summarise(checks)
	res.ledger = &sum
	if sum.Status != "ok" {
		res.ledgerFailed = true
		add("ledger_failed", fmt.Sprintf("deep ledger/audit-chain verification failed (failing_networks=%d, platform_audit=%s)", sum.Failing, sum.PlatformAudit))
	}
	return res
}

// verifyAllBackupsAt verifies every backup in cfg.BackupDir and scans for
// incomplete artifacts (unmanifested files, .partial leftovers, unleased
// .circula-bk-* work dirs, orphan manifests, broken rollback anchors).
func verifyAllBackupsAt(ctx context.Context, cfg *Config, opts backupVerifyOpts, now time.Time) backupVerifyReport {
	now = now.UTC()
	rep := backupVerifyReport{
		Mode:      "all",
		BackupDir: cfg.BackupDir,
		CheckedAt: now,
		Deep:      opts.Deep,
		MaxAgeSec: int64(opts.MaxAge.Seconds()),
		TrustNote: backupVerifyTrustNote,
		Entries:   []backupVerifyEntry{},
	}

	dirEntries, err := os.ReadDir(cfg.BackupDir)
	if errors.Is(err, fs.ErrNotExist) {
		rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
			Category: "incomplete",
			Message:  fmt.Sprintf("backup directory %s does not exist", cfg.BackupDir),
		})
		return rep
	}
	if err != nil {
		rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
			Category: "corrupted",
			Message:  fmt.Sprintf("read backup directory: %v", err),
		})
		return rep
	}

	// Scan for incomplete/orphan directory artifacts.
	existingNames := map[string]bool{}
	for _, de := range dirEntries {
		existingNames[de.Name()] = true
	}
	sort.Slice(dirEntries, func(i, j int) bool { return dirEntries[i].Name() < dirEntries[j].Name() })
	for _, de := range dirEntries {
		name := de.Name()
		full := filepath.Join(cfg.BackupDir, name)
		switch {
		case strings.HasPrefix(name, tempDirPrefix):
			active, leaseErr := isBackupWorkLeaseActive(full)
			if leaseErr != nil {
				rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
					Category: "incomplete",
					Message:  fmt.Sprintf("backup work directory %s has invalid lease state: %v", name, leaseErr),
				})
			} else if active {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("active backup work directory in progress: %s", name))
			} else {
				rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
					Category: "incomplete",
					Message:  fmt.Sprintf("leftover unleased backup work directory: %s", name),
				})
			}
		case strings.HasSuffix(name, ".partial"), strings.Contains(name, ".restore-partial"):
			rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
				Category: "incomplete",
				Message:  fmt.Sprintf("leftover partial backup file: %s", name),
			})
		case strings.HasSuffix(name, ".manifest.json"):
			base := strings.TrimSuffix(name, ".manifest.json")
			if !existingNames[base] {
				rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
					Category: "incomplete",
					Message:  fmt.Sprintf("orphan manifest without backup file: %s", name),
				})
			}
		case !de.IsDir() && (strings.HasSuffix(name, encryptedSuffix) || strings.HasSuffix(name, backupSuffix)):
			if !existingNames[name+".manifest.json"] {
				// If it is a recognized timestamped backup, verifyOneBackupAt will also report it;
				// flag unrecognized unmanifested .db/.db.enc files directly here too.
				if !strings.HasPrefix(name, backupPrefix) {
					rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
						Category: "incomplete",
						Message:  fmt.Sprintf("unmanifested backup file: %s", name),
					})
				}
			}
		}
	}

	// Verify rollback anchor even if backup directory is empty.
	anchorPath := RollbackAnchorPath(cfg.BackupDir)
	if exists, err := inspectRollbackAnchorPath(anchorPath); err != nil {
		rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{Category: "corrupted", Message: err.Error()})
	} else if exists {
		if _, err := LoadRollbackAnchor(anchorPath, cfg.BackupKey); err != nil {
			cat := "corrupted"
			if strings.Contains(err.Error(), "HMAC") || strings.Contains(err.Error(), "not signed") || strings.Contains(err.Error(), "unverified") {
				cat = "unauthenticated"
			}
			rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{Category: cat, Message: err.Error()})
		}
	}

	backups, err := listBackups(cfg.BackupDir)
	if err != nil {
		rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{Category: "corrupted", Message: err.Error()})
		return rep
	}
	if len(backups) == 0 {
		rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
			Category: "incomplete",
			Message:  "no backups found in backup directory",
		})
		return rep
	}

	// Identify the newest non-pre-restore past backup for freshness & head-anchor enforcement.
	newestRegularIdx := -1
	for i, b := range backups {
		if b.at.After(now) {
			continue
		}
		if mf, err := readManifest(b.path + ".manifest.json"); err == nil && mf.Reason == "pre-restore" {
			continue
		}
		newestRegularIdx = i
		break
	}
	if newestRegularIdx == -1 {
		rep.Artifacts = append(rep.Artifacts, backupVerifyFinding{
			Category: "incomplete",
			Message:  "no non-pre-restore past backup found in backup directory",
		})
	}

	allOK := len(rep.Artifacts) == 0
	for i, b := range backups {
		entryOpts := opts
		if i != newestRegularIdx {
			entryOpts.skipStalenessCheck = true
			entryOpts.allowOlderInAll = true
		}
		entry := verifyOneBackupAt(ctx, b.path, cfg, entryOpts, now)
		rep.Entries = append(rep.Entries, entry)
		if entry.LedgerFailed {
			rep.LedgerFailed = true
		}
		if !entry.OK {
			allOK = false
		}
	}
	rep.OK = allOK && !rep.LedgerFailed
	return rep
}

// isBackupWorkLeaseActive inspects <work>/active.lock without deleting anything.
// It returns (true, nil) when another live process currently holds the lease,
// (false, nil) when unleased, or an error when the lease path is a symlink or
// non-regular file.
func isBackupWorkLeaseActive(workDir string) (bool, error) {
	fi, err := os.Lstat(workDir) // #nosec G703 -- operator-configured backup work entry; Lstat does not follow symlinks.
	if err != nil {
		return false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("%s is a symlink", filepath.Base(workDir))
	}
	if !fi.IsDir() {
		return false, fmt.Errorf("%s is not a directory", filepath.Base(workDir))
	}
	leasePath := filepath.Join(workDir, backupWorkLease)
	return probeLockHeld(leasePath)
}

// probeLockHeld reports whether a lock file at path is currently held by another
// process. If path does not exist, it returns (false, nil) without creating any
// file. Symlinks and non-regular files fail closed.
func probeLockHeld(path string) (bool, error) {
	fi, err := os.Lstat(path) // #nosec G703 -- fixed operator lock filename; Lstat does not follow symlinks.
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect lock %s: %w", filepath.Base(path), err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("lock file %s must not be a symlink", filepath.Base(path))
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("lock file %s is not a regular file", filepath.Base(path))
	}
	return probeExistingLock(path, fi)
}

// checkProbedLockFile rejects a changed path or opened object. A probe is only
// a point-in-time observation; it cannot reserve the path after it returns.
func checkProbedLockFile(path string, expected os.FileInfo, f *os.File) error {
	opened, err := f.Stat()
	if err != nil {
		return fmt.Errorf("inspect opened lock %s: %w", filepath.Base(path), err)
	}
	return checkProbedLockInfo(path, expected, opened)
}

// checkProbedLockInfo also supports Windows's captured descriptor metadata after
// its temporary identity handle closes. Windows FileInfo IDs may load lazily;
// this is a point-in-time consistency check, not an initial-Lstat reservation.
func checkProbedLockInfo(path string, expected, opened os.FileInfo) error {
	if !opened.Mode().IsRegular() || !os.SameFile(expected, opened) {
		return fmt.Errorf("lock file %s changed during probe", filepath.Base(path))
	}
	current, err := os.Lstat(path) // #nosec G703 -- operator lock path; do not follow replacement symlinks.
	if err != nil {
		return fmt.Errorf("reinspect lock %s: %w", filepath.Base(path), err)
	}
	if !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return fmt.Errorf("lock file %s changed during probe", filepath.Base(path))
	}
	return nil
}

func cmdBackupVerify(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		all                  bool
		deep                 bool
		deepSet              bool
		maxAge               time.Duration
		allowUnsigned        bool
		allowLegacyPlaintext bool
		allowRollback        bool
		jsonOut              bool
	)
	var fsRef *flag.FlagSet
	cfg, rest, code, done := resolveFlags("backup-verify", args, stderr, func(fs *flag.FlagSet) {
		fsRef = fs
		fs.BoolVar(&all, "all", false, "verify every backup and scan for incomplete artifacts in backup-dir")
		fs.BoolVar(&deep, "deep", false, "decrypt and verify SQLite integrity and ledger/audit chains (default true for single file, false for -all)")
		fs.DurationVar(&maxAge, "max-age", 0, "maximum acceptable backup age (default: derived from backup-interval, or 26h when disabled)")
		fs.BoolVar(&allowUnsigned, "allow-unsigned", false, "allow verifying a backup when no backup-key is configured (never bypasses invalid HMAC when backup-key is set)")
		fs.BoolVar(&allowLegacyPlaintext, "allow-plaintext-legacy-restore", false, "allow verifying a plaintext backup while backup-encryption-key is configured")
		fs.BoolVar(&allowRollback, "allow-rollback", false, "allow older backups behind the rollback anchor (equivocation and tampered anchors still fail)")
		fs.BoolVar(&jsonOut, "json", false, "emit verification report as JSON")
	})
	if done {
		return code
	}
	if fsRef != nil {
		fsRef.Visit(func(f *flag.Flag) {
			if f.Name == "deep" {
				deepSet = true
			}
		})
	}
	if !deepSet {
		deep = !all
	}
	if maxAge < 0 {
		fmt.Fprintln(stderr, "circula: backup-verify: -max-age must not be negative")
		return exitUsage
	}
	if maxAge == 0 {
		maxAge = defaultBackupVerifyMaxAge(cfg)
	}
	if all && len(rest) > 0 {
		fmt.Fprintln(stderr, "circula: backup-verify: cannot pass a backup file together with -all")
		return exitUsage
	}
	if !all && len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: circula backup-verify [-all] [-deep] [-max-age D] [-allow-unsigned] [-allow-plaintext-legacy-restore] [-allow-rollback] [-json] [backup-file]")
		return exitUsage
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()

	opts := backupVerifyOpts{
		All:                  all,
		Deep:                 deep,
		MaxAge:               maxAge,
		AllowUnsigned:        allowUnsigned,
		AllowLegacyPlaintext: allowLegacyPlaintext,
		AllowRollback:        allowRollback,
	}
	now := time.Now().UTC()

	var rep backupVerifyReport
	if all {
		rep = verifyAllBackupsAt(ctx, cfg, opts, now)
	} else {
		entry := verifyOneBackupAt(ctx, rest[0], cfg, opts, now)
		rep = backupVerifyReport{
			Mode:         "single",
			BackupDir:    cfg.BackupDir,
			CheckedAt:    now,
			Deep:         deep,
			MaxAgeSec:    int64(maxAge.Seconds()),
			OK:           entry.OK,
			LedgerFailed: entry.LedgerFailed,
			TrustNote:    backupVerifyTrustNote,
			Entries:      []backupVerifyEntry{entry},
		}
	}

	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "circula: backup-verify: encode JSON: %v\n", err)
			return exitFailure
		}
	} else {
		printBackupVerifyText(stdout, rep)
	}

	if rep.LedgerFailed {
		return exitLedgerFailed
	}
	if !rep.OK {
		return exitFailure
	}
	return exitOK
}

func printBackupVerifyText(w io.Writer, rep backupVerifyReport) {
	fmt.Fprintf(w, "backup-verify mode: %s (deep=%t, max-age=%s)\n", rep.Mode, rep.Deep, time.Duration(rep.MaxAgeSec)*time.Second)
	for _, e := range rep.Entries {
		status := "OK"
		if e.LedgerFailed {
			status = "LEDGER_FAILED"
		} else if !e.OK {
			status = "FAILED"
		}
		fmt.Fprintf(w, "%s  %s  schema=v%d/%d  encrypted=%t  authenticated=%t  deep=%t\n",
			status, e.File, e.SchemaVersion, e.BinarySchema, e.Encrypted, e.Authenticated, e.DeepVerified)
		for _, f := range e.Findings {
			fmt.Fprintf(w, "  FAIL [%s] %s\n", f.Category, f.Message)
		}
		for _, warn := range e.Warnings {
			fmt.Fprintf(w, "  WARN %s\n", warn)
		}
	}
	for _, a := range rep.Artifacts {
		fmt.Fprintf(w, "ARTIFACT [%s] %s\n", a.Category, a.Message)
	}
	for _, warn := range rep.Warnings {
		fmt.Fprintf(w, "WARN %s\n", warn)
	}
	fmt.Fprintf(w, "note: %s\n", rep.TrustNote)
	if rep.LedgerFailed {
		fmt.Fprintln(w, "status: ledger verification failed")
	} else if !rep.OK {
		fmt.Fprintln(w, "status: verification failed")
	} else {
		fmt.Fprintln(w, "status: ok")
	}
}

// runRestoreDryRun performs a complete non-destructive restore preview and
// target readiness check (OPS-020). It creates ZERO files in the target
// database directory, takes ZERO pre-restore backup, and leaves the live
// database completely untouched.
func runRestoreDryRun(ctx context.Context, cfg *Config, src string, overwrite, allowUnsigned, allowLegacyPlaintext, allowRollback bool, stdout, stderr io.Writer) int {
	now := time.Now().UTC()
	var blockers []string
	var warnings []string
	ledgerFailed := false

	addBlocker := func(msg string) {
		blockers = append(blockers, msg)
	}

	m, err := readManifest(src + ".manifest.json")
	if err != nil {
		addBlocker(err.Error())
		printRestoreDryRunSummary(stdout, cfg, src, nil, overwrite, false, false, now, warnings, blockers, false)
		return exitFailure
	}

	encPolicyErr := checkEncryptionPolicy(src, m, cfg, allowLegacyPlaintext)
	if encPolicyErr != nil {
		addBlocker(encPolicyErr.Error())
	} else if !m.Encrypted {
		if allowLegacyPlaintext && len(cfg.BackupEncryptionKey) > 0 {
			warnings = append(warnings, "-allow-plaintext-legacy-restore: restoring a PLAINTEXT backup while backup-encryption-key is configured (logged in restore record)")
		} else {
			warnings = append(warnings, "restoring a PLAINTEXT backup (restricted to synthetic dev/test or legacy recovery)")
		}
	}
	if allowRollback {
		warnings = append(warnings, "-allow-rollback: rollback protection override enabled (tampered anchors and equivocating backups are still refused)")
	}

	authenticated := false
	if len(cfg.BackupKey) > 0 {
		auth, err := verifyBackupForRestoreInDir(src, cfg.BackupDir, m, cfg.BackupKey, allowRollback)
		if err != nil {
			addBlocker(err.Error())
		} else {
			authenticated = auth
		}
	} else {
		if err := verifyBackupFile(src, m); err != nil {
			addBlocker(err.Error())
		}
		if !allowUnsigned {
			addBlocker("no backup-key is configured, so this backup cannot be authenticated; configure backup-key-file or pass -allow-unsigned (SA2-11)")
		} else {
			warnings = append(warnings, "backup is unauthenticated (no backup-key configured; -allow-unsigned set)")
		}
		if err := rejectNonRegularRollbackAnchors(src, cfg.BackupDir); err != nil {
			addBlocker(err.Error())
		} else if err := checkBackupRestoreRollbackInDir(src, cfg.BackupDir, m, nil, allowRollback); err != nil {
			addBlocker(err.Error())
		}
	}

	if m.SchemaVersion > binarySchemaVersion() {
		addBlocker(fmt.Sprintf("backup schema v%d is newer than this binary (v%d)", m.SchemaVersion, binarySchemaVersion()))
	}

	// Full deep backup check in an isolated private 0700 temp directory (scrubbed on exit).
	if encPolicyErr == nil && (!m.Encrypted || len(cfg.BackupEncryptionKey) > 0) {
		deepRes := runDeepBackupCheck(ctx, src, m, cfg)
		if deepRes.ledgerFailed {
			ledgerFailed = true
		}
		if len(deepRes.checks) > 0 {
			printChecks(stdout, deepRes.checks)
		}
		for _, f := range deepRes.findings {
			addBlocker(fmt.Sprintf("[%s] %s", f.Category, f.Message))
		}
	}

	// Target database readiness checks WITHOUT acquiring/mutating the live DB or creating any file.
	if err := checkInterruptedRestore(ctx, cfg.Database); err != nil {
		addBlocker(err.Error())
	}

	held, lockErr := probeLockHeld(lockPath(cfg.Database))
	if lockErr != nil {
		addBlocker(lockErr.Error())
	} else if held {
		addBlocker(fmt.Sprintf("database lock %s is currently held by another circula process; stop serve before restoring", lockPath(cfg.Database)))
	}

	targetExists := false
	fi, statErr := os.Lstat(cfg.Database) // #nosec G703 -- operator-configured target database path; Lstat does not follow symlinks.
	switch {
	case statErr == nil:
		targetExists = true
		if fi.Mode()&os.ModeSymlink != 0 {
			addBlocker(fmt.Sprintf("target database %s is a symlink", cfg.Database))
		} else if !fi.Mode().IsRegular() {
			addBlocker(fmt.Sprintf("target database %s is not a regular file", cfg.Database))
		}
		if !overwrite {
			addBlocker(fmt.Sprintf("target database %s exists and would be replaced; pass -overwrite once current data is not needed", cfg.Database))
		}
	case errors.Is(statErr, fs.ErrNotExist):
		stray, logErr := pendingLog(cfg.Database)
		if logErr != nil {
			addBlocker(logErr.Error())
		} else if stray != "" {
			addBlocker(fmt.Sprintf("%s exists without %s; SQLite would replay it into the restored database", stray, cfg.Database))
		}
	default:
		addBlocker(fmt.Sprintf("inspect target database %s: %v", cfg.Database, statErr))
	}

	printRestoreDryRunSummary(stdout, cfg, src, m, overwrite, targetExists, authenticated, now, warnings, blockers, ledgerFailed)
	if ledgerFailed {
		return exitLedgerFailed
	}
	if len(blockers) > 0 {
		return exitFailure
	}
	return exitOK
}

func printRestoreDryRunSummary(w io.Writer, cfg *Config, src string, m *Manifest, overwrite, targetExists, authenticated bool, now time.Time, warnings, blockers []string, ledgerFailed bool) {
	fmt.Fprintln(w, "restore dry-run (no files created or modified)")
	fmt.Fprintf(w, "backup: %s\n", src)
	fmt.Fprintf(w, "target database: %s (exists=%t, overwrite=%t)\n", cfg.Database, targetExists, overwrite)
	if m != nil {
		lossWindow := now.Sub(m.CreatedAt.UTC()).Round(time.Second)
		fmt.Fprintf(w, "backup created: %s\n", m.CreatedAt.UTC().Format(time.RFC3339))
		fmt.Fprintf(w, "data-loss window: %s (data written after %s would be missing and must be reconciled, OPS-020)\n",
			lossWindow, m.CreatedAt.UTC().Format(time.RFC3339))
		fmt.Fprintf(w, "schema: backup v%d, binary v%d\n", m.SchemaVersion, binarySchemaVersion())
		fmt.Fprintf(w, "encrypted: %t\n", m.Encrypted)
		if authenticated {
			fmt.Fprintln(w, "backup signature: valid (backup-key)")
		} else {
			fmt.Fprintln(w, "backup signature: unauthenticated")
		}
	}
	for _, warn := range warnings {
		fmt.Fprintf(w, "WARNING: %s\n", warn)
	}
	for _, b := range blockers {
		fmt.Fprintf(w, "BLOCKER: %s\n", b)
	}
	fmt.Fprintf(w, "note: %s\n", backupVerifyTrustNote)
	if ledgerFailed || len(blockers) > 0 {
		fmt.Fprintln(w, "verdict: BLOCKED")
	} else {
		fmt.Fprintln(w, "verdict: READY")
	}
}
