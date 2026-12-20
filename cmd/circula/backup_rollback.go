package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Signed backup rollback-detection ledger (2026-12-16 owner direction,
// docs/DECISIONS.md section 6). A RollbackAnchor binds the latest accepted
// backup sequence number, UTC timestamp, schema version, and manifest SHA-256
// under the backup signing key with explicit domain separation. Restoring an
// older snapshot or an equivocating snapshot at the same sequence fails closed
// unless an operator explicitly overrides rollback protection.

const (
	rollbackAnchorVersion  = 1
	rollbackAnchorDomain   = "circula-rollback-anchor-v1\n"
	rollbackAnchorFile     = "circula-rollback-anchor.json"
	maxRollbackAnchorBytes = 64 * 1024
)

// RollbackAnchor records the latest authenticated backup checkpoint for
// monotonic rollback detection.
type RollbackAnchor struct {
	Version       int    `json:"version"`
	BackupSeq     int64  `json:"backup_seq"`
	CreatedAt     string `json:"created_at"`
	SchemaVersion int    `json:"schema_version"`
	BackupSHA256  string `json:"backup_sha256"`
	HMAC          string `json:"hmac_sha256,omitempty"`
}

// RollbackAnchorPath returns the default rollback anchor path inside a backup
// directory. Its name does not match *.anchor.json (audit anchors) or
// circula-*.db* (backup snapshots), so pruning and audit-anchor globs ignore it.
func RollbackAnchorPath(backupDir string) string {
	return filepath.Join(backupDir, rollbackAnchorFile)
}

// CreatedAtTime parses the anchor's RFC3339Nano UTC timestamp.
func (a *RollbackAnchor) CreatedAtTime() (time.Time, error) {
	if a == nil {
		return time.Time{}, errors.New("rollback anchor is nil")
	}
	return parseRollbackTimestamp(a.CreatedAt)
}

func parseRollbackTimestamp(raw string) (time.Time, error) {
	if raw == "" || strings.TrimSpace(raw) != raw {
		return time.Time{}, errors.New("rollback anchor created_at is empty or malformed")
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("rollback anchor created_at is not valid RFC3339Nano: %w", err)
	}
	return t.UTC(), nil
}

func rollbackAnchorMAC(a RollbackAnchor, key []byte) (string, error) {
	a.HMAC = ""
	b, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(rollbackAnchorDomain))
	_, _ = h.Write(b)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validateRollbackAnchor(a *RollbackAnchor) (time.Time, error) {
	if a == nil {
		return time.Time{}, errors.New("rollback anchor is nil")
	}
	if a.Version != rollbackAnchorVersion {
		return time.Time{}, fmt.Errorf("unsupported rollback anchor version %d", a.Version)
	}
	if a.BackupSeq <= 0 {
		return time.Time{}, fmt.Errorf("rollback anchor backup_seq %d must be positive", a.BackupSeq)
	}
	if a.SchemaVersion < 0 {
		return time.Time{}, fmt.Errorf("rollback anchor schema_version %d must not be negative", a.SchemaVersion)
	}
	if a.BackupSHA256 == "" || strings.TrimSpace(a.BackupSHA256) != a.BackupSHA256 {
		return time.Time{}, errors.New("rollback anchor backup_sha256 is required")
	}
	ts, err := parseRollbackTimestamp(a.CreatedAt)
	if err != nil {
		return time.Time{}, err
	}
	return ts, nil
}

// LoadRollbackAnchor reads, parses, validates, and authenticates a rollback
// anchor file. It fails closed on symlinks (including dangling symlinks),
// non-regular files, oversized files, malformed JSON, trailing content, unknown
// fields, invalid values, tampered HMAC, wrong key, an unsigned anchor when
// key is non-empty, or a signed anchor when key is empty.
func LoadRollbackAnchor(path string, key []byte) (*RollbackAnchor, error) {
	fi, err := os.Lstat(path) // #nosec G703 -- path is the operator-configured rollback anchor file; Lstat does not follow symlinks.
	if err != nil {
		return nil, fmt.Errorf("read rollback anchor: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("rollback anchor %s must not be a symlink", filepath.Base(path))
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("rollback anchor %s is not a regular file", filepath.Base(path))
	}
	if fi.Size() > maxRollbackAnchorBytes {
		return nil, fmt.Errorf("rollback anchor %s exceeds maximum size (%d bytes)", filepath.Base(path), maxRollbackAnchorBytes)
	}
	f, err := os.Open(path) // #nosec G703 -- path was verified as a non-symlink regular file above and identity-checked below.
	if err != nil {
		return nil, fmt.Errorf("read rollback anchor: %w", err)
	}
	defer func() { _ = f.Close() }()
	openFI, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat rollback anchor: %w", err)
	}
	if !openFI.Mode().IsRegular() || !os.SameFile(fi, openFI) {
		return nil, fmt.Errorf("rollback anchor %s changed during open or is not a regular file", filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, maxRollbackAnchorBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read rollback anchor: %w", err)
	}
	if len(b) > maxRollbackAnchorBytes {
		return nil, fmt.Errorf("rollback anchor %s exceeds maximum size (%d bytes)", filepath.Base(path), maxRollbackAnchorBytes)
	}
	var a *RollbackAnchor
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return nil, fmt.Errorf("rollback anchor %s is not valid JSON: %w", filepath.Base(path), err)
	}
	if a == nil {
		return nil, fmt.Errorf("rollback anchor %s must be a JSON object", filepath.Base(path))
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("rollback anchor %s has trailing content", filepath.Base(path))
	}
	if _, err := validateRollbackAnchor(a); err != nil {
		return nil, err
	}
	switch {
	case len(key) > 0 && a.HMAC == "":
		return nil, errors.New("backup-key is configured but rollback anchor is not signed; refusing unauthenticated rollback anchor")
	case len(key) > 0:
		got, err := hex.DecodeString(a.HMAC)
		if err != nil || len(got) != sha256.Size {
			return nil, errors.New("rollback anchor HMAC is malformed (wrong key, or rollback anchor was altered)")
		}
		wantHex, err := rollbackAnchorMAC(*a, key)
		if err != nil {
			return nil, fmt.Errorf("compute rollback anchor HMAC: %w", err)
		}
		want, _ := hex.DecodeString(wantHex)
		if !hmac.Equal(got, want) {
			return nil, errors.New("rollback anchor HMAC does not verify under the configured backup-key (wrong key, or rollback anchor was altered)")
		}
	case a.HMAC != "":
		return nil, errors.New("rollback anchor carries an HMAC signature but no backup-key is configured; refusing unverified rollback anchor")
	}
	return a, nil
}

func lockRollbackAnchor(anchorPath string) (*dbLock, error) {
	if err := ensurePrivateDir(filepath.Dir(anchorPath)); err != nil {
		return nil, fmt.Errorf("prepare rollback anchor directory: %w", err)
	}
	lockFile := anchorPath + ".lock"
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		lock, err := acquireLock(lockFile)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, ErrLocked) {
			return nil, fmt.Errorf("lock rollback anchor: %w", err)
		}
		select {
		case <-timer.C:
			return nil, fmt.Errorf("lock rollback anchor: timed out waiting for %s", filepath.Base(lockFile))
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// SaveRollbackAnchor atomically persists anchor to path with 0600 permissions
// and optional HMAC-SHA256 authentication under key. If an anchor already
// exists at path, it must verify cleanly and SaveRollbackAnchor refuses any
// attempt to save a lower BackupSeq, an earlier CreatedAt, or an equivocating
// record at the same BackupSeq.
func SaveRollbackAnchor(path string, anchor *RollbackAnchor, key []byte) error {
	if anchor == nil {
		return errors.New("rollback anchor is nil")
	}
	lock, err := lockRollbackAnchor(path)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	return saveRollbackAnchorLocked(path, anchor, key)
}

func saveRollbackAnchorLocked(path string, anchor *RollbackAnchor, key []byte) error {
	if anchor == nil {
		return errors.New("rollback anchor is nil")
	}
	next := *anchor
	if next.Version == 0 {
		next.Version = rollbackAnchorVersion
	}
	nextTime, err := validateRollbackAnchor(&next)
	if err != nil {
		return err
	}
	next.CreatedAt = nextTime.UTC().Format(time.RFC3339Nano)

	existing, err := LoadRollbackAnchor(path, key)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("verify existing rollback anchor before save: %w", err)
	}
	if existing != nil {
		existingTime, err := existing.CreatedAtTime()
		if err != nil {
			return err
		}
		if next.BackupSeq < existing.BackupSeq {
			return fmt.Errorf("refusing to roll back anchor: backup_seq %d is lower than existing %d", next.BackupSeq, existing.BackupSeq)
		}
		if nextTime.Before(existingTime) {
			return fmt.Errorf("refusing to roll back anchor: created_at %s is earlier than existing %s", next.CreatedAt, existing.CreatedAt)
		}
		if next.BackupSeq == existing.BackupSeq && (next.BackupSHA256 != existing.BackupSHA256 || next.SchemaVersion != existing.SchemaVersion || !nextTime.Equal(existingTime)) {
			return fmt.Errorf("refusing equivocating rollback anchor at backup_seq %d: existing checkpoint differs from incoming", next.BackupSeq)
		}
	}

	if len(key) > 0 {
		mac, err := rollbackAnchorMAC(next, key)
		if err != nil {
			return fmt.Errorf("sign rollback anchor: %w", err)
		}
		next.HMAC = mac
	} else {
		next.HMAC = ""
	}
	b, err := json.MarshalIndent(&next, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := writeAtomicPrivateFile(path, b); err != nil {
		return err
	}
	*anchor = next
	return nil
}

// nextRollbackSeq verifies any existing rollback anchor at path, enforces
// timestamp monotonicity for createdAt, and returns the next monotonic
// BackupSeq (1 if no anchor exists yet).
func nextRollbackSeq(path string, createdAt time.Time, key []byte) (int64, error) {
	if createdAt.IsZero() {
		return 0, errors.New("backup created_at is required for rollback tracking")
	}
	existing, err := LoadRollbackAnchor(path, key)
	if errors.Is(err, fs.ErrNotExist) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	existingTime, err := existing.CreatedAtTime()
	if err != nil {
		return 0, err
	}
	if createdAt.UTC().Before(existingTime) {
		return 0, fmt.Errorf("backup created_at %s is earlier than existing rollback anchor %s", createdAt.UTC().Format(time.RFC3339Nano), existing.CreatedAt)
	}
	return existing.BackupSeq + 1, nil
}

// AdvanceRollbackAnchor validates monotonicity against any existing rollback
// anchor at path, stamps m.BackupSeq when unset (0), and persists a new signed
// RollbackAnchor bound to m.
func AdvanceRollbackAnchor(path string, m *Manifest, key []byte) (*RollbackAnchor, error) {
	if m == nil {
		return nil, errors.New("manifest is nil")
	}
	if m.CreatedAt.IsZero() {
		return nil, errors.New("manifest created_at is required")
	}
	if m.SHA256 == "" || strings.TrimSpace(m.SHA256) != m.SHA256 {
		return nil, errors.New("manifest sha256 is required")
	}
	if m.BackupSeq < 0 {
		return nil, fmt.Errorf("manifest backup_seq %d must not be negative", m.BackupSeq)
	}
	if m.SchemaVersion < 0 {
		return nil, fmt.Errorf("manifest schema_version %d must not be negative", m.SchemaVersion)
	}

	lock, err := lockRollbackAnchor(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lock.Release() }()

	existing, err := LoadRollbackAnchor(path, key)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("verify existing rollback anchor: %w", err)
	}
	var prevSeq int64
	if existing != nil {
		prevSeq = existing.BackupSeq
		existingTime, err := existing.CreatedAtTime()
		if err != nil {
			return nil, err
		}
		if m.CreatedAt.UTC().Before(existingTime) {
			return nil, fmt.Errorf("cannot advance rollback anchor: manifest created_at %s is earlier than existing %s",
				m.CreatedAt.UTC().Format(time.RFC3339Nano), existing.CreatedAt)
		}
	}

	origSeq := m.BackupSeq
	seq := origSeq
	if seq == 0 {
		seq = prevSeq + 1
	} else if seq <= prevSeq {
		return nil, fmt.Errorf("cannot advance rollback anchor: manifest backup_seq %d does not advance past existing %d", seq, prevSeq)
	}

	anchor := &RollbackAnchor{
		Version:       rollbackAnchorVersion,
		BackupSeq:     seq,
		CreatedAt:     m.CreatedAt.UTC().Format(time.RFC3339Nano),
		SchemaVersion: m.SchemaVersion,
		BackupSHA256:  m.SHA256,
	}
	if err := saveRollbackAnchorLocked(path, anchor, key); err != nil {
		return nil, err
	}
	if origSeq == 0 {
		m.BackupSeq = seq
	}
	return anchor, nil
}

// CheckRestoreRollback verifies the signed rollback anchor at anchorPath and
// refuses restoring m if it would roll back to an older sequence or earlier
// timestamp, or if m equivocates at the anchored sequence with a different
// SHA-256 digest, schema version, or timestamp.
//
// Setting allowRollback to true permits deliberate rollback to an older backup
// while still failing closed on any anchor authenticity, integrity, or
// equivocation violation.
func CheckRestoreRollback(anchorPath string, m *Manifest, key []byte, allowRollback bool) error {
	if m == nil {
		return errors.New("manifest is nil")
	}
	if m.CreatedAt.IsZero() {
		return errors.New("manifest created_at is required")
	}
	if m.SHA256 == "" || strings.TrimSpace(m.SHA256) != m.SHA256 {
		return errors.New("manifest sha256 is required")
	}
	if m.BackupSeq < 0 {
		return fmt.Errorf("manifest backup_seq %d must not be negative", m.BackupSeq)
	}

	anchor, err := LoadRollbackAnchor(anchorPath, key)
	if err != nil {
		return fmt.Errorf("rollback anchor verification failed: %w", err)
	}
	anchorTime, err := anchor.CreatedAtTime()
	if err != nil {
		return err
	}

	// Equivocation at the anchored sequence is always refused: a different
	// backup claiming the same sequence number is not a legitimate rollback.
	if m.BackupSeq == anchor.BackupSeq && (m.SHA256 != anchor.BackupSHA256 || m.SchemaVersion != anchor.SchemaVersion || !m.CreatedAt.UTC().Equal(anchorTime)) {
		return fmt.Errorf("backup equivocation detected at sequence %d: manifest sha256 %s (schema v%d, created %s) conflicts with anchored sha256 %s (schema v%d, created %s); refusing restore",
			m.BackupSeq, m.SHA256, m.SchemaVersion, m.CreatedAt.UTC().Format(time.RFC3339Nano), anchor.BackupSHA256, anchor.SchemaVersion, anchor.CreatedAt)
	}

	if allowRollback {
		return nil
	}
	if m.BackupSeq < anchor.BackupSeq {
		return fmt.Errorf("backup rollback detected: manifest backup_seq %d is older than anchored sequence %d (created %s); refusing restore without explicit rollback override",
			m.BackupSeq, anchor.BackupSeq, anchor.CreatedAt)
	}
	if m.CreatedAt.UTC().Before(anchorTime) {
		return fmt.Errorf("backup rollback detected: manifest created_at %s is earlier than anchored %s (sequence %d); refusing restore without explicit rollback override",
			m.CreatedAt.UTC().Format(time.RFC3339Nano), anchor.CreatedAt, anchor.BackupSeq)
	}
	return nil
}

// inspectRollbackAnchorPath checks whether a regular, non-symlink rollback
// anchor file exists at anchorPath. Missing files report (false, nil);
// symlinks (including dangling symlinks), non-regular files, and stat errors
// fail closed.
func inspectRollbackAnchorPath(anchorPath string) (bool, error) {
	fi, err := os.Lstat(anchorPath) // #nosec G703 -- anchorPath is the fixed rollback anchor filename inside an operator-configured backup directory; Lstat does not follow symlinks.
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat rollback anchor: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("rollback anchor %s must not be a symlink", filepath.Base(anchorPath))
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("rollback anchor %s is not a regular file", filepath.Base(anchorPath))
	}
	return true, nil
}

// rollbackAnchorPathForBackup returns the rollback anchor path to advance in
// dir when taking a backup: always active when a signing key is configured,
// and also active when an anchor entry (or planted symlink/non-regular entry)
// already exists in dir so an unkeyed run cannot silently bypass it.
func rollbackAnchorPathForBackup(dir string, signKey []byte) string {
	if dir == "" {
		return ""
	}
	anchorPath := RollbackAnchorPath(dir)
	if len(signKey) > 0 {
		return anchorPath
	}
	_, err := os.Lstat(anchorPath) // #nosec G703 -- anchorPath is the fixed rollback anchor filename inside an operator-configured backup directory; Lstat does not follow symlinks.
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return anchorPath
}

// restoreRollbackAnchorPaths returns the deduplicated rollback anchor paths to
// verify on restore: first the configured backupDir's anchor (defeating
// sidecar-directory bypasses where an old backup is copied to another
// directory), and then the sidecar anchor beside backupPath when distinct.
func restoreRollbackAnchorPaths(backupPath, backupDir string) []string {
	var paths []string
	var primaryNorm string
	if backupDir != "" {
		p := RollbackAnchorPath(backupDir)
		paths = append(paths, p)
		primaryNorm = normalizeAnchorPath(p)
	}
	if backupPath != "" {
		sidecar := RollbackAnchorPath(filepath.Dir(backupPath))
		if primaryNorm == "" || normalizeAnchorPath(sidecar) != primaryNorm {
			paths = append(paths, sidecar)
		}
	}
	return paths
}

func normalizeAnchorPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

func checkRollbackAnchorIfPresent(anchorPath string, m *Manifest, key []byte, allowRollback bool) error {
	exists, err := inspectRollbackAnchorPath(anchorPath)
	if err != nil || !exists {
		return err
	}
	return CheckRestoreRollback(anchorPath, m, key, allowRollback)
}

// rejectNonRegularRollbackAnchors fails closed if any candidate restore anchor
// path is a symlink (including a dangling symlink) or non-regular file.
func rejectNonRegularRollbackAnchors(backupPath, backupDir string) error {
	for _, anchorPath := range restoreRollbackAnchorPaths(backupPath, backupDir) {
		if _, err := inspectRollbackAnchorPath(anchorPath); err != nil {
			return err
		}
	}
	return nil
}

// checkBackupRestoreRollback checks the rollback anchor stored alongside
// backupPath when one exists. When no rollback anchor file is present in the
// backup directory, it returns nil to preserve backward compatibility with
// legacy backup directories. Symlinks (including dangling symlinks), tampered
// anchors, equivocations, and detected rollbacks all fail closed.
func checkBackupRestoreRollback(backupPath string, m *Manifest, key []byte, allowRollback bool) error {
	return checkBackupRestoreRollbackInDir(backupPath, "", m, key, allowRollback)
}

// checkBackupRestoreRollbackInDir checks both backupDir's rollback anchor (when
// backupDir is non-empty) and the sidecar rollback anchor beside backupPath
// (when in a different directory).
func checkBackupRestoreRollbackInDir(backupPath, backupDir string, m *Manifest, key []byte, allowRollback bool) error {
	for _, anchorPath := range restoreRollbackAnchorPaths(backupPath, backupDir) {
		if err := checkRollbackAnchorIfPresent(anchorPath, m, key, allowRollback); err != nil {
			return err
		}
	}
	return nil
}

// verifyBackupForRestore runs file checksum verification, manifest HMAC
// authentication, and sidecar rollback-anchor verification (when an anchor
// exists beside backupPath).
func verifyBackupForRestore(backupPath string, m *Manifest, key []byte, allowRollback bool) (authenticated bool, err error) {
	return verifyBackupForRestoreInDir(backupPath, "", m, key, allowRollback)
}

// verifyBackupForRestoreInDir runs file checksum verification, manifest HMAC
// authentication, and rollback-anchor verification against both backupDir (when
// non-empty) and the sidecar directory beside backupPath (when distinct).
func verifyBackupForRestoreInDir(backupPath, backupDir string, m *Manifest, key []byte, allowRollback bool) (authenticated bool, err error) {
	if err := verifyBackupFile(backupPath, m); err != nil {
		return false, err
	}
	authenticated, err = checkManifestAuth(m, key)
	if err != nil {
		return false, err
	}
	if err := checkBackupRestoreRollbackInDir(backupPath, backupDir, m, key, allowRollback); err != nil {
		return authenticated, err
	}
	return authenticated, nil
}
