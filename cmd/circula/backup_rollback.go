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
	rollbackAnchorVersion = 1
	rollbackAnchorDomain  = "circula-rollback-anchor-v1\n"
	rollbackAnchorFile    = "circula-rollback-anchor.json"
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
// anchor file. It fails closed on malformed JSON, trailing content, unknown
// fields, invalid values, tampered HMAC, wrong key, an unsigned anchor when
// key is non-empty, or a signed anchor when key is empty.
func LoadRollbackAnchor(path string, key []byte) (*RollbackAnchor, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read rollback anchor: %w", err)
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

// SaveRollbackAnchor atomically persists anchor to path with 0600 permissions
// and optional HMAC-SHA256 authentication under key. If an anchor already
// exists at path, it must verify cleanly and SaveRollbackAnchor refuses any
// attempt to save a lower BackupSeq, an earlier CreatedAt, or an equivocating
// record at the same BackupSeq.
func SaveRollbackAnchor(path string, anchor *RollbackAnchor, key []byte) error {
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
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 1, nil
		}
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
	if err := SaveRollbackAnchor(path, anchor, key); err != nil {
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
// SHA-256 digest (or schema version).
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
	if m.BackupSeq == anchor.BackupSeq && (m.SHA256 != anchor.BackupSHA256 || m.SchemaVersion != anchor.SchemaVersion) {
		return fmt.Errorf("backup equivocation detected at sequence %d: manifest sha256 %s (schema v%d) conflicts with anchored sha256 %s (schema v%d); refusing restore",
			m.BackupSeq, m.SHA256, m.SchemaVersion, anchor.BackupSHA256, anchor.SchemaVersion)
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

// checkBackupRestoreRollback checks the rollback anchor stored alongside
// backupPath when one exists. When no rollback anchor file is present in the
// backup directory, it returns nil to preserve backward compatibility with
// legacy backup directories. Any other error (including tampered anchor or
// detected rollback) fails closed.
func checkBackupRestoreRollback(backupPath string, m *Manifest, key []byte, allowRollback bool) error {
	anchorPath := RollbackAnchorPath(filepath.Dir(backupPath))
	if _, err := os.Stat(anchorPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat rollback anchor: %w", err)
	}
	return CheckRestoreRollback(anchorPath, m, key, allowRollback)
}

// verifyBackupForRestore runs file checksum verification, manifest HMAC
// authentication, and sidecar rollback-anchor verification (when an anchor
// exists beside backupPath).
func verifyBackupForRestore(backupPath string, m *Manifest, key []byte, allowRollback bool) (authenticated bool, err error) {
	if err := verifyBackupFile(backupPath, m); err != nil {
		return false, err
	}
	authenticated, err = checkManifestAuth(m, key)
	if err != nil {
		return false, err
	}
	if err := checkBackupRestoreRollback(backupPath, m, key, allowRollback); err != nil {
		return authenticated, err
	}
	return authenticated, nil
}
