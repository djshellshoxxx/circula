package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// manifestFormat is the version of the backup manifest layout.
const manifestFormat = 1

// Version 0 denotes historical manifests without a version field. New signed
// manifests use v2, which authenticates the verification summaries as well.
const manifestHMACVersion = 2

// LedgerSummary is the network-ledger and platform-audit result recorded with
// a backup or command run. Status is ok, failed or not-run. Only counts and
// statuses are recorded, not network identifiers or member data.
type LedgerSummary struct {
	Status        string `json:"status"`
	Networks      int    `json:"networks"`
	Failing       int    `json:"failing_networks"`
	Reason        string `json:"reason,omitempty"`
	PlatformAudit string `json:"platform_audit,omitempty"` // absent in historical manifests
	// Omit unknown coverage to preserve older canonical bytes and signatures.
	HistoricalLimits *service.HistoricalLimitCoverage `json:"historical_limit_coverage,omitempty"`
}

// Manifest accompanies every backup file (OPS-017).
type Manifest struct {
	Format        int           `json:"format"`
	CreatedAt     time.Time     `json:"created_at"`
	Reason        string        `json:"reason"`
	AppVersion    string        `json:"app_version"`
	SchemaVersion int           `json:"schema_version"`
	File          string        `json:"file"`
	Bytes         int64         `json:"bytes"`
	SHA256        string        `json:"sha256"`
	Integrity     string        `json:"integrity_check"`
	Ledger        LedgerSummary `json:"ledger_verification"`
	// Encrypted marks a backup written as an encrypted container (OPS-019).
	// File, Bytes and SHA256 then describe the ciphertext on disk, and the
	// plaintext database is described by PlaintextBytes and PlaintextSHA256.
	Encrypted       bool   `json:"encrypted"`
	Cipher          string `json:"cipher,omitempty"`
	PlaintextBytes  int64  `json:"plaintext_bytes,omitempty"`
	PlaintextSHA256 string `json:"plaintext_sha256,omitempty"`
	// HMAC is hex HMAC-SHA256 under HMACVersion, present when backup-key was
	// configured (SA-07). Without the key it proves nothing.
	HMACVersion int    `json:"hmac_version,omitempty"`
	HMAC        string `json:"hmac_sha256,omitempty"`
	// Plaintext marks a backup written without encryption under the synthetic
	// opt-in (SEC-028); Purpose names that restricted use. Both are omitted for
	// encrypted backups so existing manifests and signatures are unchanged.
	Plaintext bool   `json:"plaintext,omitempty"`
	Purpose   string `json:"purpose,omitempty"`
	// BackupSeq records the monotonic backup sequence number when signed
	// rollback detection is active (2026-12-16 owner direction). Omitted when
	// zero so existing manifests without BackupSeq keep byte-identical JSON
	// and HMAC v2 signatures.
	BackupSeq int64 `json:"backup_seq,omitempty"`
}

// syntheticPlaintextPurpose is the only purpose recorded for a plaintext
// backup: plaintext backups hold synthetic development and testing data
// (owner decision 2026-12-16, SEC-028).
const syntheticPlaintextPurpose = "synthetic-dev-test"

// errPlaintextRefused explains how a backup without a key may be taken.
var errPlaintextRefused = errors.New("no backup-encryption-key is configured, so the backup would be plaintext, which is refused (OPS-019); " +
	"configure backup-encryption-key-file; plaintext is only for synthetic development and testing data and needs both " +
	"backup-require-encryption=false and backup-allow-plaintext-synthetic=true")

// plaintextPurpose returns the manifest purpose for a backup that will be
// written without encryption, or an error when policy refuses it (SEC-028).
// A configured key always means encryption, so the opt-in never applies then.
func plaintextPurpose(cfg *Config) (string, error) {
	if len(cfg.BackupEncryptionKey) > 0 {
		return "", nil
	}
	if cfg.BackupRequireEncryption || !cfg.BackupAllowPlaintextSynthetic {
		return "", errPlaintextRefused
	}
	return syntheticPlaintextPurpose, nil
}

// manifestMAC v2 covers every manifest field except the signature itself and
// the file name, so a renamed backup still verifies. JSON gives unambiguous
// boundaries for free text and retains subsecond timestamps. The v1 payload
// remains unchanged for historical manifests; domain separation prevents a
// stripped version field from downgrading a new signature to that format.
func manifestMAC(m *Manifest, key []byte) string {
	h := hmac.New(sha256.New, key)
	if m.HMACVersion == manifestHMACVersion {
		payload := *m
		payload.HMAC, payload.File = "", ""
		payload.CreatedAt = payload.CreatedAt.UTC()
		b, err := json.Marshal(payload)
		if err != nil {
			return "" // invalid timestamps cannot produce a valid signature
		}
		_, _ = h.Write([]byte("circula-backup-v2\n"))
		_, _ = h.Write(b)
		return hex.EncodeToString(h.Sum(nil))
	}
	if m.HMACVersion != 0 {
		return ""
	}
	fmt.Fprintf(h, "circula-backup-v1\nformat=%d\ncreated=%s\nschema=%d\nbytes=%d\nsha256=%s\n",
		m.Format, m.CreatedAt.UTC().Format(time.RFC3339), m.SchemaVersion, m.Bytes, m.SHA256)
	if m.Encrypted {
		// Covered only for encrypted backups so older manifests still verify.
		// Flipping "encrypted" off therefore breaks the signature.
		fmt.Fprintf(h, "encrypted=true\ncipher=%s\nplain_bytes=%d\nplain_sha256=%s\n", m.Cipher, m.PlaintextBytes, m.PlaintextSHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// checkManifestAuth enforces the backup key policy for restore. With a key
// the manifest must carry a valid signature (an unsigned manifest may have
// been stripped by an attacker). Without a key the backup is only
// integrity-checked, and the caller says so (authenticated is false).
func checkManifestAuth(m *Manifest, key []byte) (authenticated bool, err error) {
	if len(key) == 0 {
		return false, nil
	}
	if m.HMACVersion != 0 && m.HMACVersion != manifestHMACVersion {
		return false, fmt.Errorf("unsupported manifest HMAC version %d", m.HMACVersion)
	}
	if m.HMAC == "" {
		return false, errors.New("backup-key is configured but the manifest is not signed; refusing an unauthenticated backup")
	}
	want, err := hex.DecodeString(m.HMAC)
	got, _ := hex.DecodeString(manifestMAC(m, key))
	if err != nil || !hmac.Equal(want, got) {
		return false, errors.New("manifest signature does not verify under the configured backup-key (wrong key, or the backup was altered)")
	}
	return true, nil
}

// networkCheck is the outcome of verifying one network or the platform audit
// scope. Platform results never contribute to network counts or freezes.
type networkCheck struct {
	ID               string
	Slug             string
	OK               bool
	Findings         []string
	Platform         bool
	HistoricalLimits *service.HistoricalLimitCoverage
}

// verifyAllNetworks runs the ledger verification for every network (or only
// the network whose id or slug equals filter, when filter is not empty) as the
// system actor, plus the platform audit chain. It returns an error only when
// a check could not run.
func verifyAllNetworks(ctx context.Context, svc *service.Service, requestID, filter string) ([]networkCheck, error) {
	return verifyNetworks(ctx, svc, requestID, filter, false)
}

// verifyNetworks is verifyAllNetworks that can also record each run in
// consistency_runs (scheduled job, ARC-015); the audit event is written only
// on failure or a state change.
func verifyNetworks(ctx context.Context, svc *service.Service, requestID, filter string, record bool) ([]networkCheck, error) {
	nets, err := svc.OperatorNetworks(ctx, domain.SystemActor(requestID), filter)
	if err != nil {
		return nil, err
	}
	out := make([]networkCheck, 0, len(nets)+1)
	for _, n := range nets {
		rep, err := svc.VerifyLedger(ctx, domain.SystemActor(requestID), n.ID)
		if err != nil {
			return out, fmt.Errorf("verify network %s: %w", n.Slug, err)
		}
		if record {
			if err := svc.RecordScheduledConsistencyRun(ctx, domain.SystemActor(requestID), rep); err != nil {
				return out, fmt.Errorf("record run for network %s: %w", n.Slug, err)
			}
		}
		out = append(out, networkCheck{ID: n.ID, Slug: n.Slug, OK: rep.OK, Findings: rep.Findings,
			HistoricalLimits: rep.HistoricalLimits})
	}
	platform, err := svc.VerifyPlatformAudit(ctx, domain.SystemActor(requestID))
	if err != nil {
		return out, fmt.Errorf("verify platform audit: %w", err)
	}
	out = append(out, networkCheck{Platform: true, OK: platform.OK, Findings: platform.Findings})
	return out, nil
}

// summarise keeps network counts separate while making a platform audit
// failure part of the overall verification result.
func summarise(checks []networkCheck) LedgerSummary {
	s := LedgerSummary{Status: "ok", HistoricalLimits: summariseHistoricalLimits(checks)}
	for _, c := range checks {
		if c.Platform {
			s.PlatformAudit = "ok"
			if !c.OK {
				s.PlatformAudit, s.Status = "failed", "failed"
			}
			continue
		}
		s.Networks++
		if !c.OK {
			s.Failing++
		}
	}
	if s.Failing > 0 {
		s.Status = "failed"
	}
	return s
}

// ledgerFunc verifies a database file and returns its summary.
type ledgerFunc func(ctx context.Context, path string) (LedgerSummary, error)

// verifyFileChecks opens the database file at path (which must already be at
// the binary's schema version), verifies every network and the platform audit,
// then closes it. The service checks are read-only; callers use a staging copy
// to isolate connection setup from the original backup.
func verifyFileChecks(ctx context.Context, path string, cfg *Config) ([]networkCheck, error) {
	st, err := openStore(ctx, path, cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	svc, cleanupSvc, err := newServiceWithCleanup(st, cfg)
	if err != nil {
		return nil, err
	}
	defer cleanupSvc()
	return verifyAllNetworks(ctx, svc, "backup-verify", "")
}

// verifyFile is verifyFileChecks reduced to a summary.
func verifyFile(ctx context.Context, path string, cfg *Config) (LedgerSummary, error) {
	checks, err := verifyFileChecks(ctx, path, cfg)
	if err != nil {
		return LedgerSummary{}, err
	}
	return summarise(checks), nil
}

// verifyCopy verifies a throw-away copy of path, leaving path untouched.
func verifyCopy(ctx context.Context, path string, cfg *Config) ([]networkCheck, error) {
	work, cleanup, err := newBackupWork(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("private verification directory: %w", err)
	}
	defer cleanup()
	scratch := filepath.Join(work, "verify.db")
	if err := copyFileSync(path, scratch); err != nil {
		return nil, err
	}
	return verifyFileChecks(ctx, scratch, cfg)
}

// snapshot writes a consistent online copy of the database behind db to dest,
// verifies it, and writes dest + ".manifest.json". The copy is built under a
// private temporary directory and renamed only after every check passed, so an interrupted
// backup never looks complete. VACUUM INTO reads a snapshot and does not hold
// the write lock (OPS-017). Verification runs on a throw-away copy so the
// backup stays byte-identical to what VACUUM INTO produced (CMD-01), which snapshot proves
// by comparing digests before and after the checks. A non-empty key signs the
// manifest (SA-07). Files are created 0600 (SA-06).
// snapshotKeys are the secrets a snapshot may use: Sign signs the manifest
// (SA-07) and Encrypt, when set, writes the backup as an encrypted container
// (OPS-019). Plaintext and verification copies always live in a private temporary
// directory next to dest. Remaining temporary files are overwritten and removed
// before returning, whether the backup succeeded or not.
type snapshotKeys struct {
	Sign, Encrypt []byte
	// Purpose, when set, writes the backup unencrypted and records it as
	// plaintext in the manifest. Callers set it only via plaintextPurpose.
	Purpose string
	// RollbackAnchorPath, when set, stamps a monotonic BackupSeq onto the
	// manifest before signing and atomically advances the signed rollback
	// anchor file after the backup and manifest are written.
	RollbackAnchorPath string
}

func snapshotWith(ctx context.Context, db *sql.DB, dest, reason string, now time.Time, ledger ledgerFunc, keys snapshotKeys) (*Manifest, error) {
	key := keys.Sign
	if _, err := os.Stat(dest); err == nil {
		return nil, fmt.Errorf("backup destination %s already exists", dest)
	}
	encrypting := len(keys.Encrypt) > 0
	// SEC-028: the policy is enforced here, not only by callers. A keyless
	// snapshot is plaintext and needs an explicit synthetic purpose.
	if !encrypting && keys.Purpose == "" {
		return nil, errPlaintextRefused
	}
	createdAt := now.UTC().Truncate(time.Second)
	var backupSeq int64
	if keys.RollbackAnchorPath != "" {
		var err error
		backupSeq, err = nextRollbackSeq(keys.RollbackAnchorPath, createdAt, key)
		if err != nil {
			return nil, fmt.Errorf("rollback anchor check: %w", err)
		}
	}
	sweepStaleTemp(filepath.Dir(dest))
	work, cleanup, err := newBackupWork(filepath.Dir(dest))
	if err != nil {
		return nil, fmt.Errorf("private work directory: %w", err)
	}
	defer cleanup()
	partial := filepath.Join(work, "snapshot.db")
	rm := removeDBFiles
	if encrypting {
		rm = secureRemoveDB // plaintext copies are overwritten, not just unlinked
	}
	if err := vacuumInto(ctx, db, partial); err != nil {
		return nil, fmt.Errorf("online snapshot: %w", err)
	}
	fail := func(err error) (*Manifest, error) {
		// The deferred cleanup owns only this invocation's private directory.
		return nil, err
	}
	if err := os.Chmod(partial, 0o600); err != nil && runtime.GOOS != "windows" {
		return fail(fmt.Errorf("restrict backup permissions: %w", err))
	}
	before, _, err := fileSHA256(partial)
	if err != nil {
		return fail(err)
	}

	integrity, err := integrityCheck(ctx, partial)
	if err != nil {
		return fail(err)
	}
	schema, err := inspectSchema(ctx, partial)
	if err != nil {
		return fail(err)
	}
	ledgerSum := LedgerSummary{Status: "not-run", Reason: "snapshot schema is older than this binary (pre-migration copy)", PlatformAudit: "not-run"}
	if schema.Pending() == 0 && ledger != nil {
		scratch := partial + ".verify"
		if err := copyFileSync(partial, scratch); err != nil {
			rm(scratch)
			return fail(fmt.Errorf("verify snapshot: %w", err))
		}
		ledgerSum, err = ledger(ctx, scratch)
		rm(scratch)
		if err != nil {
			return fail(fmt.Errorf("verify snapshot: %w", err))
		}
	}
	removeSideFiles(partial)

	sum, size, err := fileSHA256(partial)
	if err != nil {
		return fail(err)
	}
	if sum != before {
		return fail(errors.New("snapshot changed while it was being checked; backup discarded"))
	}
	onDisk, onDiskSize := sum, size
	if encrypting {
		// Encrypt, then prove the ciphertext decrypts back to exactly the
		// verified plaintext before it replaces anything (OPS-019).
		encPartial := filepath.Join(work, "snapshot.db.enc")
		onDisk, onDiskSize, err = encryptFile(partial, encPartial, keys.Encrypt)
		if err != nil {
			return fail(fmt.Errorf("encrypt backup: %w", err))
		}
		back, backSize, err := decryptTo(encPartial, io.Discard, keys.Encrypt)
		if err != nil || back != sum || backSize != size {
			return fail(fmt.Errorf("encrypted backup did not decrypt to the verified snapshot: %v", err))
		}
		if err := renameNoReplace(encPartial, dest); err != nil {
			return fail(err)
		}
	} else if err := renameNoReplace(partial, dest); err != nil {
		return fail(err)
	}
	m := &Manifest{
		Format:        manifestFormat,
		CreatedAt:     createdAt,
		Reason:        reason,
		AppVersion:    version,
		SchemaVersion: schema.Applied,
		File:          filepath.Base(dest),
		Bytes:         onDiskSize,
		SHA256:        onDisk,
		Integrity:     integrity,
		Ledger:        ledgerSum,
		BackupSeq:     backupSeq,
	}
	if encrypting {
		m.Encrypted, m.Cipher, m.PlaintextBytes, m.PlaintextSHA256 = true, cipherName, size, sum
	} else if keys.Purpose != "" {
		m.Plaintext, m.Purpose = true, keys.Purpose
	}
	if len(key) > 0 {
		m.HMACVersion = manifestHMACVersion
		m.HMAC = manifestMAC(m, key)
	}
	cleanupDest := func(withManifest bool) error {
		var cerrs []error
		if withManifest {
			if rerr := os.Remove(dest + ".manifest.json"); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
				cerrs = append(cerrs, fmt.Errorf("remove manifest: %w", rerr))
			}
		}
		if encrypting {
			if rerr := os.Remove(dest); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
				cerrs = append(cerrs, fmt.Errorf("remove backup: %w", rerr))
			}
		} else {
			secureRemoveDB(dest)
			if _, serr := os.Lstat(dest); serr == nil {
				cerrs = append(cerrs, fmt.Errorf("remove backup %s: still present", dest))
			}
		}
		return errors.Join(cerrs...)
	}
	if err := writeManifest(dest+".manifest.json", m); err != nil {
		if cerr := cleanupDest(false); cerr != nil {
			return nil, fmt.Errorf("backup %s manifest failed and incomplete backup cleanup failed (%v): %w", dest, cerr, err)
		}
		return nil, fmt.Errorf("backup %s manifest failed (incomplete backup removed): %w", dest, err)
	}
	if keys.RollbackAnchorPath != "" {
		if _, err := AdvanceRollbackAnchor(keys.RollbackAnchorPath, m, key); err != nil {
			if cerr := cleanupDest(true); cerr != nil {
				return nil, fmt.Errorf("backup %s rollback anchor update failed and incomplete backup cleanup failed (%v): %w", dest, cerr, err)
			}
			return nil, fmt.Errorf("backup %s rollback anchor update failed (incomplete backup removed): %w", dest, err)
		}
	}
	return m, nil
}

// removeDBFiles deletes a database file and its WAL side files, ignoring
// missing ones.
func removeDBFiles(path string) {
	removeSideFiles(path)
	_ = os.Remove(path)
}

// secureRemoveDB is removeDBFiles that overwrites the files first.
func secureRemoveDB(path string) {
	secureRemove(path + "-wal")
	secureRemove(path + "-shm")
	secureRemove(path)
}

// removeSideFiles deletes the WAL and shared-memory files next to path.
func removeSideFiles(path string) {
	_ = os.Remove(path + "-wal")
	_ = os.Remove(path + "-shm")
}

// fileSHA256 returns the hex SHA-256 and size of a file.
func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// writeManifest writes the manifest atomically.
func writeManifest(path string, m *Manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return writeAtomicPrivateFile(path, b)
}

const maxManifestBytes = 1 << 20

// readManifest loads and validates the manifest for a backup file.
func readManifest(path string) (*Manifest, error) {
	b, err := readBoundedRegularFile(path, maxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("manifest %s is not valid JSON: %w", path, err)
	}
	if m.Format != manifestFormat {
		return nil, fmt.Errorf("manifest %s has unsupported format %d", path, m.Format)
	}
	if m.HMACVersion != 0 && m.HMACVersion != manifestHMACVersion {
		return nil, fmt.Errorf("manifest %s has unsupported HMAC version %d", path, m.HMACVersion)
	}
	if m.BackupSeq < 0 {
		return nil, fmt.Errorf("manifest %s has invalid backup_seq %d", path, m.BackupSeq)
	}
	return &m, nil
}

// verifyBackupFile recomputes the checksum of a backup and compares it with
// its manifest.
func verifyBackupFile(path string, m *Manifest) error {
	sum, size, err := fileSHA256(path)
	if err != nil {
		return err
	}
	if sum != m.SHA256 || size != m.Bytes {
		return errors.New("backup file does not match its manifest checksum or size")
	}
	return nil
}

const backupPrefix = "circula-"
const backupSuffix = ".db"
const encryptedSuffix = ".db.enc"
const cipherName = "aes-256-gcm-chunked-v1"
const tempDirPrefix = ".circula-bk-"
const backupTimeLayout = "20060102T150405.000000000Z"
const legacyBackupTimeLayout = "20060102T150405Z"

// backupFileName preserves UTC nanoseconds so distinct instants within the
// same second do not collide. snapshotWith still refuses an existing path.
func backupFileName(t time.Time) string {
	return backupPrefix + t.UTC().Format(backupTimeLayout) + backupSuffix
}

// encryptedBackupFileName is backupFileName for an encrypted backup.
func encryptedBackupFileName(t time.Time) string {
	return backupPrefix + t.UTC().Format(backupTimeLayout) + encryptedSuffix
}

// backupFileNameFor names a new backup: *.db.enc when cfg encrypts, else *.db.
func backupFileNameFor(cfg *Config, t time.Time) string {
	if len(cfg.BackupEncryptionKey) > 0 {
		return encryptedBackupFileName(t)
	}
	return backupFileName(t)
}

// sweepStaleTemp removes plaintext work directories that a crashed backup
// left behind. An age threshold limits scans; a process-held lease, rather than
// age, protects work that is still active. Legacy unleased orphan directories
// remain eligible for cleanup.
func sweepStaleTemp(dir string) {
	// Names and contents are trusted only where no other user can plant or
	// swap them (AUD4-D02). Orphans in a shared directory are left in place.
	if fi, err := os.Stat(dir); err != nil || !privateParent(fi) {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), tempDirPrefix) {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour {
			trySweepBackupWork(filepath.Join(dir, e.Name()), fi)
		}
	}
}

type backupEntry struct {
	path string
	at   time.Time
}

// listBackups returns the backups in dir, newest first. Files that do not
// match the naming scheme are ignored.
func listBackups(dir string) ([]backupEntry, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []backupEntry
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, backupPrefix) {
			continue
		}
		stem := strings.TrimPrefix(name, backupPrefix)
		switch {
		case strings.HasSuffix(stem, encryptedSuffix):
			stem = strings.TrimSuffix(stem, encryptedSuffix)
		case strings.HasSuffix(stem, backupSuffix):
			stem = strings.TrimSuffix(stem, backupSuffix)
		default:
			continue
		}
		t, err := time.Parse(backupTimeLayout, stem)
		if err != nil {
			// Backups made before subsecond names remain eligible for retention.
			t, err = time.Parse(legacyBackupTimeLayout, stem)
		}
		if err != nil {
			continue
		}
		out = append(out, backupEntry{path: filepath.Join(dir, name), at: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.After(out[j].at) })
	return out, nil
}

// pruneBackups keeps the newest keepDaily backups and, for each of the newest
// keepMonthly calendar months that has backups, the newest backup of that
// month. It returns the names of removed backup files.
func pruneBackups(dir string, keepDaily, keepMonthly int) ([]string, error) {
	return pruneBackupsAt(dir, keepDaily, keepMonthly, time.Now())
}

// pruneBackupsAt is pruneBackups evaluated at now (OPS-018).
func pruneBackupsAt(dir string, keepDaily, keepMonthly int, now time.Time) ([]string, error) {
	return pruneBackupsWithPolicyAt(dir, retentionPolicy{
		Daily:   keepDaily,
		Monthly: keepMonthly,
	}, now)
}
