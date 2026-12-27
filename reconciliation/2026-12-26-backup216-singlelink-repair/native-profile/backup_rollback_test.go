package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

var (
	rollbackTestKey      = []byte("rollback-test-backup-signing-key-0123456789")
	rollbackOtherKey     = []byte("rollback-other-backup-signing-key-9876543210")
	rollbackTestBaseTime = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
)

func rollbackTestManifest(seq int64, at time.Time, schema int, digest string) *Manifest {
	return &Manifest{
		Format:        manifestFormat,
		CreatedAt:     at.UTC(),
		Reason:        "scheduled",
		AppVersion:    "v1.0.0",
		SchemaVersion: schema,
		File:          "snapshot.db.enc",
		Bytes:         4096,
		SHA256:        digest,
		Integrity:     "ok",
		Ledger:        LedgerSummary{Status: "ok", Networks: 1, PlatformAudit: "ok"},
		Encrypted:     true,
		Cipher:        cipherName,
		BackupSeq:     seq,
	}
}

func TestRollbackAnchorMonotonicSequenceAcrossSnapshots(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()

	cfg := testConfigFor(db)
	encKey := []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32)))
	anchorPath := RollbackAnchorPath(bkDir)
	ledger := func(ctx context.Context, p string) (LedgerSummary, error) {
		return verifyFile(ctx, p, cfg)
	}

	var paths []string
	var manifests []*Manifest
	for i := 0; i < 3; i++ {
		at := rollbackTestBaseTime.Add(time.Duration(i) * time.Hour)
		dest := filepath.Join(bkDir, encryptedBackupFileName(at))
		mf, err := snapshotWith(context.Background(), raw, dest, "scheduled", at, ledger, snapshotKeys{
			Sign:               rollbackTestKey,
			Encrypt:            encKey,
			RollbackAnchorPath: anchorPath,
		})
		if err != nil {
			t.Fatalf("snapshot %d failed: %v", i+1, err)
		}
		wantSeq := int64(i + 1)
		if mf.BackupSeq != wantSeq {
			t.Fatalf("snapshot %d BackupSeq = %d, want %d", i+1, mf.BackupSeq, wantSeq)
		}
		if mf.HMACVersion != manifestHMACVersion || mf.HMAC == "" {
			t.Fatalf("snapshot %d not signed with v2 HMAC", i+1)
		}
		loadedManifest, err := readManifest(dest + ".manifest.json")
		if err != nil {
			t.Fatalf("readManifest %d: %v", i+1, err)
		}
		if loadedManifest.BackupSeq != wantSeq {
			t.Fatalf("persisted manifest %d BackupSeq = %d, want %d", i+1, loadedManifest.BackupSeq, wantSeq)
		}
		if ok, err := checkManifestAuth(loadedManifest, rollbackTestKey); !ok || err != nil {
			t.Fatalf("manifest %d auth failed: ok=%v err=%v", i+1, ok, err)
		}
		// Tampering with BackupSeq on a signed manifest must invalidate its HMAC.
		forged := *loadedManifest
		forged.BackupSeq++
		if ok, err := checkManifestAuth(&forged, rollbackTestKey); ok || err == nil {
			t.Fatalf("manifest %d accepted tampered BackupSeq", i+1)
		}

		anchor, err := LoadRollbackAnchor(anchorPath, rollbackTestKey)
		if err != nil {
			t.Fatalf("LoadRollbackAnchor after snapshot %d: %v", i+1, err)
		}
		if anchor.BackupSeq != wantSeq || anchor.BackupSHA256 != mf.SHA256 || anchor.SchemaVersion != mf.SchemaVersion {
			t.Fatalf("anchor after snapshot %d = %+v, want seq=%d sha=%s schema=%d", i+1, anchor, wantSeq, mf.SHA256, mf.SchemaVersion)
		}
		if runtime.GOOS != "windows" {
			fi, err := os.Stat(anchorPath)
			if err != nil {
				t.Fatal(err)
			}
			if perm := fi.Mode().Perm(); perm != 0o600 {
				t.Fatalf("anchor permissions = %04o, want 0600", perm)
			}
		}

		paths = append(paths, dest)
		manifests = append(manifests, loadedManifest)
	}

	// Latest snapshot (seq 3) verifies cleanly for restore.
	if err := CheckRestoreRollback(anchorPath, manifests[2], rollbackTestKey, false); err != nil {
		t.Fatalf("latest snapshot refused: %v", err)
	}
	if auth, err := verifyBackupForRestore(paths[2], manifests[2], rollbackTestKey, false); !auth || err != nil {
		t.Fatalf("verifyBackupForRestore(latest) = (%v, %v), want (true, nil)", auth, err)
	}

	// Older snapshots (seq 1, seq 2) are refused by default with an actionable error.
	for i := 0; i < 2; i++ {
		err := CheckRestoreRollback(anchorPath, manifests[i], rollbackTestKey, false)
		if err == nil || !strings.Contains(err.Error(), "rollback") {
			t.Fatalf("older snapshot %d not refused: %v", i+1, err)
		}
		if _, err := verifyBackupForRestore(paths[i], manifests[i], rollbackTestKey, false); err == nil {
			t.Fatalf("verifyBackupForRestore accepted older snapshot %d", i+1)
		}
		// Explicit operator override permits deliberate rollback.
		if auth, err := verifyBackupForRestore(paths[i], manifests[i], rollbackTestKey, true); !auth || err != nil {
			t.Fatalf("verifyBackupForRestore(older %d, allowRollback=true) = (%v, %v)", i+1, auth, err)
		}
	}

	// Taking a new snapshot with a rolled-back clock fails closed before writing files.
	past := rollbackTestBaseTime.Add(30 * time.Minute)
	pastDest := filepath.Join(bkDir, encryptedBackupFileName(past))
	if _, err := snapshotWith(context.Background(), raw, pastDest, "scheduled", past, ledger, snapshotKeys{
		Sign:               rollbackTestKey,
		Encrypt:            encKey,
		RollbackAnchorPath: anchorPath,
	}); err == nil {
		t.Fatal("snapshotWith accepted clock earlier than existing rollback anchor")
	}
	if _, err := os.Stat(pastDest); !os.IsNotExist(err) {
		t.Fatalf("refused rolled-back snapshot left file behind: %v", err)
	}

	// Pruning backups leaves the rollback anchor file intact.
	pruneCfg := *cfg
	pruneCfg.BackupDir = bkDir
	pruneCfg.BackupKey = rollbackTestKey
	pruneCfg.BackupEncryptionKey = encKey
	if _, err := pruneBackupsWithPolicyAtConfig(context.Background(), &pruneCfg, retentionPolicy{Daily: 1, Monthly: 1}, rollbackTestBaseTime.Add(4*time.Hour)); err != nil {
		t.Fatalf("pruneBackupsAt: %v", err)
	}
	if _, err := LoadRollbackAnchor(anchorPath, rollbackTestKey); err != nil {
		t.Fatalf("pruneBackupsAt damaged or removed rollback anchor: %v", err)
	}
}

func TestRollbackDetectionRefusesOlderTimestampAndLegacyUnsequenced(t *testing.T) {
	anchorPath := filepath.Join(t.TempDir(), rollbackAnchorFile)
	t2 := rollbackTestBaseTime.Add(2*time.Hour + 500*time.Nanosecond)
	mHead := rollbackTestManifest(0, t2, 27, strings.Repeat("b", 64))
	anchor, err := AdvanceRollbackAnchor(anchorPath, mHead, rollbackTestKey)
	if err != nil {
		t.Fatalf("AdvanceRollbackAnchor: %v", err)
	}
	if mHead.BackupSeq != 1 || anchor.BackupSeq != 1 {
		t.Fatalf("first seq = manifest:%d anchor:%d, want 1", mHead.BackupSeq, anchor.BackupSeq)
	}
	if anchor.CreatedAt != t2.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("anchor CreatedAt = %q, want RFC3339Nano %q", anchor.CreatedAt, t2.UTC().Format(time.RFC3339Nano))
	}

	// Higher sequence number but 1 nanosecond earlier CreatedAt must still be refused by default.
	earlierNano := rollbackTestManifest(2, t2.Add(-time.Nanosecond), 27, strings.Repeat("c", 64))
	err = CheckRestoreRollback(anchorPath, earlierNano, rollbackTestKey, false)
	if err == nil || !strings.Contains(err.Error(), "created_at") {
		t.Fatalf("earlier subsecond timestamp not refused: %v", err)
	}
	if err := CheckRestoreRollback(anchorPath, earlierNano, rollbackTestKey, true); err != nil {
		t.Fatalf("allowRollback=true refused earlier timestamp: %v", err)
	}

	// Legacy manifest without BackupSeq (seq=0) cannot bypass rollback detection.
	legacy := rollbackTestManifest(0, t2.Add(time.Hour), 27, strings.Repeat("d", 64))
	err = CheckRestoreRollback(anchorPath, legacy, rollbackTestKey, false)
	if err == nil || !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("legacy unsequenced manifest bypassed rollback anchor: %v", err)
	}
	if err := CheckRestoreRollback(anchorPath, legacy, rollbackTestKey, true); err != nil {
		t.Fatalf("allowRollback=true refused legacy manifest: %v", err)
	}

	// Strictly newer sequence and >= timestamp is accepted.
	newer := rollbackTestManifest(2, t2, 27, strings.Repeat("e", 64))
	if err := CheckRestoreRollback(anchorPath, newer, rollbackTestKey, false); err != nil {
		t.Fatalf("newer manifest refused: %v", err)
	}
}

func TestRollbackDetectionRefusesEquivocation(t *testing.T) {
	anchorPath := filepath.Join(t.TempDir(), rollbackAnchorFile)
	t1 := rollbackTestBaseTime
	m1 := rollbackTestManifest(0, t1, 27, strings.Repeat("1", 64))
	if _, err := AdvanceRollbackAnchor(anchorPath, m1, rollbackTestKey); err != nil {
		t.Fatal(err)
	}

	// Equivocation: same BackupSeq (1), different SHA256.
	equivSHA := rollbackTestManifest(1, t1, 27, strings.Repeat("2", 64))
	for _, allow := range []bool{false, true} {
		err := CheckRestoreRollback(anchorPath, equivSHA, rollbackTestKey, allow)
		if err == nil || !strings.Contains(err.Error(), "equivocation") {
			t.Fatalf("allowRollback=%v: equivocating SHA256 not refused: %v", allow, err)
		}
	}

	// Equivocation: same BackupSeq (1), same SHA256, different SchemaVersion.
	equivSchema := rollbackTestManifest(1, t1, 28, strings.Repeat("1", 64))
	for _, allow := range []bool{false, true} {
		err := CheckRestoreRollback(anchorPath, equivSchema, rollbackTestKey, allow)
		if err == nil || !strings.Contains(err.Error(), "equivocation") {
			t.Fatalf("allowRollback=%v: equivocating schema version not refused: %v", allow, err)
		}
	}

	// Equivocation: same BackupSeq (1), same SHA256 and SchemaVersion, different
	// CreatedAt (both earlier and later must be refused even with allowRollback=true).
	for _, delta := range []time.Duration{-time.Second, time.Second} {
		equivTime := rollbackTestManifest(1, t1.Add(delta), 27, strings.Repeat("1", 64))
		for _, allow := range []bool{false, true} {
			err := CheckRestoreRollback(anchorPath, equivTime, rollbackTestKey, allow)
			if err == nil || !strings.Contains(err.Error(), "equivocation") {
				t.Fatalf("delta=%v allowRollback=%v: equivocating CreatedAt not refused: %v", delta, allow, err)
			}
		}
	}

	// SaveRollbackAnchor also refuses saving an equivocating anchor at the same sequence.
	err := SaveRollbackAnchor(anchorPath, &RollbackAnchor{
		Version:       rollbackAnchorVersion,
		BackupSeq:     1,
		CreatedAt:     t1.Format(time.RFC3339Nano),
		SchemaVersion: 27,
		BackupSHA256:  strings.Repeat("9", 64),
	}, rollbackTestKey)
	if err == nil || !strings.Contains(err.Error(), "equivocating") {
		t.Fatalf("SaveRollbackAnchor accepted equivocating record: %v", err)
	}
}

func TestRollbackAnchorFailClosedOnTamperingStrippedHMACAndWrongKey(t *testing.T) {
	dir := t.TempDir()
	anchorPath := filepath.Join(dir, rollbackAnchorFile)
	t1 := rollbackTestBaseTime
	m1 := rollbackTestManifest(0, t1, 27, strings.Repeat("a", 64))
	anchor, err := AdvanceRollbackAnchor(anchorPath, m1, rollbackTestKey)
	if err != nil {
		t.Fatal(err)
	}

	// Wrong key fails closed across Load, Save, Advance, and CheckRestoreRollback (even with allowRollback=true).
	if _, err := LoadRollbackAnchor(anchorPath, rollbackOtherKey); err == nil {
		t.Fatal("LoadRollbackAnchor accepted wrong key")
	}
	if err := CheckRestoreRollback(anchorPath, m1, rollbackOtherKey, false); err == nil {
		t.Fatal("CheckRestoreRollback(false) accepted wrong key")
	}
	if err := CheckRestoreRollback(anchorPath, m1, rollbackOtherKey, true); err == nil {
		t.Fatal("CheckRestoreRollback(allowRollback=true) accepted wrong key")
	}
	// Empty key cannot bypass a signed anchor.
	if _, err := LoadRollbackAnchor(anchorPath, nil); err == nil {
		t.Fatal("LoadRollbackAnchor accepted empty key for signed anchor")
	}
	if err := CheckRestoreRollback(anchorPath, m1, nil, true); err == nil {
		t.Fatal("CheckRestoreRollback(allowRollback=true) accepted empty key for signed anchor")
	}

	// Missing anchor file fails closed when explicitly checked.
	if err := CheckRestoreRollback(filepath.Join(dir, "missing.json"), m1, rollbackTestKey, true); err == nil {
		t.Fatal("CheckRestoreRollback accepted missing anchor file")
	}

	// Verify domain separation: an HMAC computed without "circula-rollback-anchor-v1\n" is rejected.
	noDomain := *anchor
	noDomain.HMAC = ""
	rawJSON, err := json.Marshal(noDomain)
	if err != nil {
		t.Fatal(err)
	}
	macNoDomain := hmac.New(sha256.New, rollbackTestKey)
	_, _ = macNoDomain.Write(rawJSON)
	noDomain.HMAC = hex.EncodeToString(macNoDomain.Sum(nil))
	noDomainBytes, _ := json.MarshalIndent(noDomain, "", "  ")

	// Tampered variants must all fail closed (even with allowRollback=true).
	origBytes, err := os.ReadFile(anchorPath)
	if err != nil {
		t.Fatal(err)
	}
	stripHMAC := func() []byte {
		cp := *anchor
		cp.HMAC = ""
		b, _ := json.MarshalIndent(cp, "", "  ")
		return b
	}
	mutateAnchor := func(fn func(*RollbackAnchor)) []byte {
		cp := *anchor
		fn(&cp)
		b, _ := json.MarshalIndent(cp, "", "  ")
		return b
	}

	tamperedCases := map[string][]byte{
		"stripped_hmac":         stripHMAC(),
		"no_domain_separation":  noDomainBytes,
		"tampered_seq":          mutateAnchor(func(a *RollbackAnchor) { a.BackupSeq = 99 }),
		"tampered_created_at":   mutateAnchor(func(a *RollbackAnchor) { a.CreatedAt = t1.Add(-time.Hour).Format(time.RFC3339Nano) }),
		"tampered_schema":       mutateAnchor(func(a *RollbackAnchor) { a.SchemaVersion = 999 }),
		"tampered_sha256":       mutateAnchor(func(a *RollbackAnchor) { a.BackupSHA256 = strings.Repeat("f", 64) }),
		"unsupported_version":   mutateAnchor(func(a *RollbackAnchor) { a.Version = 2 }),
		"malformed_hmac_hex":    mutateAnchor(func(a *RollbackAnchor) { a.HMAC = "not-hex!!" }),
		"truncated_hmac":        mutateAnchor(func(a *RollbackAnchor) { a.HMAC = "deadbeef" }),
		"malformed_json":        []byte(`{"version": 1, "backup_seq":`),
		"null_json":             []byte(`null`),
		"trailing_json_garbage": append(bytes.Clone(origBytes), []byte(`{"extra":1}`)...),
		"unknown_field":         bytes.Replace(origBytes, []byte(`"version": 1`), []byte(`"version": 1, "evil": true`), 1),
	}

	for name, payload := range tamperedCases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), rollbackAnchorFile)
			if err := os.WriteFile(p, payload, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadRollbackAnchor(p, rollbackTestKey); err == nil {
				t.Fatalf("%s: LoadRollbackAnchor accepted tampered anchor", name)
			}
			if err := CheckRestoreRollback(p, m1, rollbackTestKey, false); err == nil {
				t.Fatalf("%s: CheckRestoreRollback(false) accepted tampered anchor", name)
			}
			if err := CheckRestoreRollback(p, m1, rollbackTestKey, true); err == nil {
				t.Fatalf("%s: CheckRestoreRollback(allowRollback=true) accepted tampered anchor", name)
			}
			m2 := rollbackTestManifest(0, t1.Add(time.Hour), 27, strings.Repeat("b", 64))
			if _, err := AdvanceRollbackAnchor(p, m2, rollbackTestKey); err == nil {
				t.Fatalf("%s: AdvanceRollbackAnchor overwrote tampered anchor", name)
			}
		})
	}
}

func TestRollbackSaveRefusesRegressionAndSymlinkTmp(t *testing.T) {
	dir := t.TempDir()
	anchorPath := filepath.Join(dir, rollbackAnchorFile)
	t1 := rollbackTestBaseTime
	t2 := t1.Add(time.Hour)

	a2 := &RollbackAnchor{
		Version:       rollbackAnchorVersion,
		BackupSeq:     5,
		CreatedAt:     t2.Format(time.RFC3339Nano),
		SchemaVersion: 27,
		BackupSHA256:  strings.Repeat("5", 64),
	}
	if err := SaveRollbackAnchor(anchorPath, a2, rollbackTestKey); err != nil {
		t.Fatalf("SaveRollbackAnchor initial: %v", err)
	}
	if a2.HMAC == "" {
		t.Fatal("SaveRollbackAnchor did not populate HMAC")
	}

	// Lower BackupSeq refused.
	lowerSeq := &RollbackAnchor{
		Version:       rollbackAnchorVersion,
		BackupSeq:     4,
		CreatedAt:     t2.Add(time.Hour).Format(time.RFC3339Nano),
		SchemaVersion: 27,
		BackupSHA256:  strings.Repeat("4", 64),
	}
	if err := SaveRollbackAnchor(anchorPath, lowerSeq, rollbackTestKey); err == nil {
		t.Fatal("SaveRollbackAnchor accepted lower BackupSeq")
	}

	// Earlier CreatedAt refused even with higher BackupSeq.
	earlierTime := &RollbackAnchor{
		Version:       rollbackAnchorVersion,
		BackupSeq:     6,
		CreatedAt:     t1.Format(time.RFC3339Nano),
		SchemaVersion: 27,
		BackupSHA256:  strings.Repeat("6", 64),
	}
	if err := SaveRollbackAnchor(anchorPath, earlierTime, rollbackTestKey); err == nil {
		t.Fatal("SaveRollbackAnchor accepted earlier CreatedAt")
	}

	// AdvanceRollbackAnchor refuses equal or lower pre-populated BackupSeq.
	staleManifest := rollbackTestManifest(5, t2.Add(time.Hour), 27, strings.Repeat("7", 64))
	if _, err := AdvanceRollbackAnchor(anchorPath, staleManifest, rollbackTestKey); err == nil {
		t.Fatal("AdvanceRollbackAnchor accepted non-advancing BackupSeq")
	}

	// On-disk anchor remains intact at seq 5.
	got, err := LoadRollbackAnchor(anchorPath, rollbackTestKey)
	if err != nil {
		t.Fatalf("LoadRollbackAnchor after refusals: %v", err)
	}
	if got.BackupSeq != 5 || got.BackupSHA256 != strings.Repeat("5", 64) {
		t.Fatalf("anchor altered after refused writes: %+v", got)
	}

	// Atomic write must not follow a planted predictable .tmp symlink.
	if runtime.GOOS != "windows" {
		protected := filepath.Join(dir, "protected")
		if err := os.WriteFile(protected, []byte("intact"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(protected, anchorPath+".tmp"); err != nil {
			t.Fatal(err)
		}
		a6 := &RollbackAnchor{
			Version:       rollbackAnchorVersion,
			BackupSeq:     6,
			CreatedAt:     t2.Add(2 * time.Hour).Format(time.RFC3339Nano),
			SchemaVersion: 27,
			BackupSHA256:  strings.Repeat("6", 64),
		}
		if err := SaveRollbackAnchor(anchorPath, a6, rollbackTestKey); err != nil {
			t.Fatalf("SaveRollbackAnchor with .tmp symlink: %v", err)
		}
		if b, err := os.ReadFile(protected); err != nil || string(b) != "intact" {
			t.Fatalf("symlink target overwritten: %q %v", b, err)
		}
	}
}

func TestRollbackBackwardCompatibilityLegacyManifestsUnchanged(t *testing.T) {
	// Legacy manifest without BackupSeq must omit "backup_seq" from JSON and
	// preserve byte-identical v1 and v2 HMAC signatures.
	m := manifestVersionFixture()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "backup_seq") {
		t.Fatalf("zero BackupSeq was serialized in JSON: %s", b)
	}

	// Legacy v1 fixed vector (same as TestManifestSignatureLegacyCompatibility).
	mV1 := m
	mV1.HMAC = "fdf59c2c7af1465dddbfeaf04db37335ba78ea7dec2a486673bc9f5c15829a5b"
	if ok, err := checkManifestAuth(&mV1, manifestVersionKey); !ok || err != nil {
		t.Fatalf("legacy v1 signature failed: ok=%v err=%v", ok, err)
	}

	// Legacy v2 manifest without BackupSeq verifies cleanly and passes
	// verifyBackupForRestore when no rollback anchor exists beside the backup.
	dir := t.TempDir()
	backupPath := filepath.Join(dir, "legacy.db")
	data := []byte("legacy backup bytes")
	if err := os.WriteFile(backupPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	sum, size, err := fileSHA256(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	mV2 := m
	mV2.Bytes, mV2.SHA256 = size, sum
	mV2.HMACVersion = manifestHMACVersion
	mV2.HMAC = manifestMAC(&mV2, manifestVersionKey)
	if auth, err := verifyBackupForRestore(backupPath, &mV2, manifestVersionKey, false); !auth || err != nil {
		t.Fatalf("verifyBackupForRestore without anchor = (%v, %v), want (true, nil)", auth, err)
	}

	// readManifest fails closed on negative backup_seq.
	badPath := filepath.Join(dir, "bad.manifest.json")
	mBad := mV2
	mBad.BackupSeq = -1
	if err := writeManifest(badPath, &mBad); err != nil {
		t.Fatal(err)
	}
	if _, err := readManifest(badPath); err == nil {
		t.Fatal("readManifest accepted negative backup_seq")
	}
}

func TestRollbackUnkeyedTrackingAndSignedDowngradeRefusal(t *testing.T) {
	dir := t.TempDir()
	unkeyedPath := filepath.Join(dir, "unkeyed-anchor.json")
	t1 := rollbackTestBaseTime
	t2 := t1.Add(time.Hour)

	m1 := rollbackTestManifest(0, t1, 27, strings.Repeat("1", 64))
	a1, err := AdvanceRollbackAnchor(unkeyedPath, m1, nil)
	if err != nil {
		t.Fatalf("AdvanceRollbackAnchor(unkeyed 1): %v", err)
	}
	if a1.HMAC != "" || a1.BackupSeq != 1 || m1.BackupSeq != 1 {
		t.Fatalf("unkeyed anchor 1 = %+v (manifest seq=%d)", a1, m1.BackupSeq)
	}
	m2 := rollbackTestManifest(0, t2, 27, strings.Repeat("2", 64))
	if _, err := AdvanceRollbackAnchor(unkeyedPath, m2, nil); err != nil {
		t.Fatalf("AdvanceRollbackAnchor(unkeyed 2): %v", err)
	}
	if err := CheckRestoreRollback(unkeyedPath, m1, nil, false); err == nil {
		t.Fatal("unkeyed CheckRestoreRollback accepted older backup")
	}
	// Configuring a key later must refuse the unsigned anchor (fail closed).
	if _, err := LoadRollbackAnchor(unkeyedPath, rollbackTestKey); err == nil {
		t.Fatal("LoadRollbackAnchor with key accepted unsigned anchor")
	}

	// Conversely, an unkeyed caller cannot overwrite or strip a signed anchor.
	signedPath := filepath.Join(dir, "signed-anchor.json")
	mSigned := rollbackTestManifest(0, t1, 27, strings.Repeat("a", 64))
	if _, err := AdvanceRollbackAnchor(signedPath, mSigned, rollbackTestKey); err != nil {
		t.Fatal(err)
	}
	mNext := rollbackTestManifest(0, t2, 27, strings.Repeat("b", 64))
	if _, err := AdvanceRollbackAnchor(signedPath, mNext, nil); err == nil {
		t.Fatal("unkeyed AdvanceRollbackAnchor overwrote a signed anchor")
	}
	if mNext.BackupSeq != 0 {
		t.Fatalf("failed AdvanceRollbackAnchor mutated mNext.BackupSeq to %d", mNext.BackupSeq)
	}
}

func TestRollbackAnchorRejectsSymlinksNonRegularAndOversized(t *testing.T) {
	t1 := rollbackTestBaseTime
	m1 := rollbackTestManifest(1, t1, 27, strings.Repeat("a", 64))

	// Directory at anchor path must fail closed everywhere.
	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		anchorPath := RollbackAnchorPath(dir)
		if err := os.Mkdir(anchorPath, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadRollbackAnchor(anchorPath, rollbackTestKey); err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("LoadRollbackAnchor(dir) = %v, want non-regular error", err)
		}
		if err := checkBackupRestoreRollback(filepath.Join(dir, "b.db"), m1, rollbackTestKey, false); err == nil {
			t.Fatal("checkBackupRestoreRollback accepted directory anchor")
		}
		if err := checkBackupRestoreRollback(filepath.Join(dir, "b.db"), m1, rollbackTestKey, true); err == nil {
			t.Fatal("checkBackupRestoreRollback(allowRollback=true) accepted directory anchor")
		}
	})

	// Oversized regular file (> 64 KiB) must fail closed before JSON decoding.
	t.Run("oversized", func(t *testing.T) {
		dir := t.TempDir()
		anchorPath := RollbackAnchorPath(dir)
		oversized := bytes.Repeat([]byte(" "), maxRollbackAnchorBytes+1)
		if err := os.WriteFile(anchorPath, oversized, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadRollbackAnchor(anchorPath, rollbackTestKey); err == nil || !strings.Contains(err.Error(), "maximum size") {
			t.Fatalf("LoadRollbackAnchor(oversized) = %v, want max size error", err)
		}
		if err := CheckRestoreRollback(anchorPath, m1, rollbackTestKey, true); err == nil {
			t.Fatal("CheckRestoreRollback(allowRollback=true) accepted oversized anchor")
		}
	})

	if runtime.GOOS == "windows" {
		return
	}

	// Dangling symlink must fail closed (never treated as fs.ErrNotExist bypass).
	t.Run("dangling_symlink", func(t *testing.T) {
		dir := t.TempDir()
		anchorPath := RollbackAnchorPath(dir)
		if err := os.Symlink(filepath.Join(dir, "does-not-exist.json"), anchorPath); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink creation unavailable on Windows: %v", err)
			}
			t.Fatal(err)
		}
		_, err := LoadRollbackAnchor(anchorPath, rollbackTestKey)
		if err == nil || !strings.Contains(err.Error(), "symlink") || errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("LoadRollbackAnchor(dangling) = %v, want non-ErrNotExist symlink error", err)
		}
		if err := SaveRollbackAnchor(anchorPath, &RollbackAnchor{
			Version:       rollbackAnchorVersion,
			BackupSeq:     1,
			CreatedAt:     t1.Format(time.RFC3339Nano),
			SchemaVersion: 27,
			BackupSHA256:  strings.Repeat("a", 64),
		}, rollbackTestKey); err == nil {
			t.Fatal("SaveRollbackAnchor accepted dangling symlink")
		}
		mAdvance := rollbackTestManifest(0, t1, 27, strings.Repeat("a", 64))
		if _, err := AdvanceRollbackAnchor(anchorPath, mAdvance, rollbackTestKey); err == nil {
			t.Fatal("AdvanceRollbackAnchor accepted dangling symlink")
		}
		for _, allow := range []bool{false, true} {
			if err := CheckRestoreRollback(anchorPath, m1, rollbackTestKey, allow); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("CheckRestoreRollback(dangling, allow=%v) = %v", allow, err)
			}
			if err := checkBackupRestoreRollback(filepath.Join(dir, "b.db"), m1, rollbackTestKey, allow); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("checkBackupRestoreRollback(dangling, allow=%v) = %v", allow, err)
			}
		}
		// Unkeyed backupTo/cmdBackup helper must also see the dangling symlink
		// and return the anchor path so snapshotWith fails closed.
		if got := rollbackAnchorPathForBackup(dir, nil); got != anchorPath {
			t.Fatalf("rollbackAnchorPathForBackup(dangling, nil) = %q, want %q", got, anchorPath)
		}
	})

	// Symlink pointing to a valid anchor file must also fail closed.
	t.Run("valid_target_symlink", func(t *testing.T) {
		dir := t.TempDir()
		realAnchor := filepath.Join(t.TempDir(), rollbackAnchorFile)
		mSeed := rollbackTestManifest(0, t1, 27, strings.Repeat("a", 64))
		if _, err := AdvanceRollbackAnchor(realAnchor, mSeed, rollbackTestKey); err != nil {
			t.Fatal(err)
		}
		anchorPath := RollbackAnchorPath(dir)
		if err := os.Symlink(realAnchor, anchorPath); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink creation unavailable on Windows: %v", err)
			}
			t.Fatal(err)
		}
		if _, err := LoadRollbackAnchor(anchorPath, rollbackTestKey); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("LoadRollbackAnchor(symlink) = %v, want symlink error", err)
		}
		if err := checkBackupRestoreRollback(filepath.Join(dir, "b.db"), mSeed, rollbackTestKey, true); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("checkBackupRestoreRollback(symlink) = %v, want symlink error", err)
		}
	})
}

func extractBackupLine(t *testing.T, stdout string) string {
	t.Helper()
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(line, "backup: ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "backup: "))
		}
	}
	t.Fatalf("backup output lacked 'backup: ' line:\n%s", stdout)
	return ""
}

func countPersonLogin(t *testing.T, dbPath, login string) int {
	t.Helper()
	raw, err := openRaw(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM persons WHERE login = ?`, login).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func addTestPerson(t *testing.T, dbPath, login string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc, err := service.New(st, service.Config{Argon: qa28Argon})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"}); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackCLIEndToEndBackupRestoreSidecarBypassAndDanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	signKeyFile := writeSecret(t, string(rollbackTestKey), 0o600)
	encKeyFile := writeKeyFile(t, dir, "enc.key", testKey(t))

	// Step 1: Take signed+encrypted backup 1 via CLI into bkDir.
	var out, errOut bytes.Buffer
	code := run([]string{
		"backup", "-database", db, "-backup-dir", bkDir,
		"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, bkDir,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("backup 1 failed: code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "backup_seq: 1") {
		t.Fatalf("backup 1 stdout missing backup_seq: 1:\n%s", out.String())
	}
	backup1 := extractBackupLine(t, out.String())
	mf1, err := readManifest(backup1 + ".manifest.json")
	if err != nil || mf1.BackupSeq != 1 {
		t.Fatalf("manifest 1 = %+v err=%v", mf1, err)
	}
	anchorPath := RollbackAnchorPath(bkDir)
	anchor1, err := LoadRollbackAnchor(anchorPath, rollbackTestKey)
	if err != nil || anchor1.BackupSeq != 1 || anchor1.BackupSHA256 != mf1.SHA256 {
		t.Fatalf("anchor 1 = %+v err=%v", anchor1, err)
	}

	// Step 2: Mutate DB and take signed+encrypted backup 2 via CLI into bkDir.
	const secondLogin = "second@example.org"
	addTestPerson(t, db, secondLogin)
	if countPersonLogin(t, db, secondLogin) != 1 {
		t.Fatal("expected second@example.org after mutation")
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{
		"backup", "-database", db, "-backup-dir", bkDir,
		"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, bkDir,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("backup 2 failed: code=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "backup_seq: 2") {
		t.Fatalf("backup 2 stdout missing backup_seq: 2:\n%s", out.String())
	}
	backup2 := extractBackupLine(t, out.String())
	mf2, err := readManifest(backup2 + ".manifest.json")
	if err != nil || mf2.BackupSeq != 2 {
		t.Fatalf("manifest 2 = %+v err=%v", mf2, err)
	}
	anchor2, err := LoadRollbackAnchor(anchorPath, rollbackTestKey)
	if err != nil || anchor2.BackupSeq != 2 || anchor2.BackupSHA256 != mf2.SHA256 {
		t.Fatalf("anchor 2 = %+v err=%v", anchor2, err)
	}

	// Step 3: Restoring the LATEST backup (backup 2) with -overwrite must
	// succeed cleanly (pre-restore backup must NOT advance or conflict with the anchor).
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-overwrite", "-database", db, "-backup-dir", bkDir,
		"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, backup2,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("restore latest backup 2 failed: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	anchorAfterLatest, err := LoadRollbackAnchor(anchorPath, rollbackTestKey)
	if err != nil || anchorAfterLatest.BackupSeq != 2 || anchorAfterLatest.BackupSHA256 != mf2.SHA256 {
		t.Fatalf("anchor mutated after restoring latest backup: %+v err=%v", anchorAfterLatest, err)
	}
	if countPersonLogin(t, db, secondLogin) != 1 {
		t.Fatal("latest restore lost second@example.org")
	}

	// Step 4: Restoring OLDER backup 1 without -allow-rollback MUST BE REFUSED
	// before taking a pre-restore backup and without touching the database.
	beforeRefusalCount := len(listDir(t, bkDir))
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-overwrite", "-database", db, "-backup-dir", bkDir,
		"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, backup1,
	}, &out, &errOut)
	if code != exitFailure || !strings.Contains(errOut.String(), "rollback") {
		t.Fatalf("older backup 1 restore without -allow-rollback: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if countPersonLogin(t, db, secondLogin) != 1 {
		t.Fatal("refused rollback modified the live database")
	}
	if afterRefusalCount := len(listDir(t, bkDir)); afterRefusalCount != beforeRefusalCount {
		t.Fatalf("refused rollback created extra backup files: before=%d after=%d", beforeRefusalCount, afterRefusalCount)
	}
	// Passing -allow-unsigned while -backup-key-file is configured must NOT bypass rollback protection.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-overwrite", "-allow-unsigned", "-database", db, "-backup-dir", bkDir,
		"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, backup1,
	}, &out, &errOut)
	if code != exitFailure || !strings.Contains(errOut.String(), "rollback") {
		t.Fatalf("-allow-unsigned with key bypassed rollback protection: code=%d stderr=%s", code, errOut.String())
	}

	// Step 5: Sidecar-directory bypass attempt — copy backup 1 + manifest into
	// an isolated temp dir with NO anchor file. Restore MUST STILL BE REFUSED
	// by cfg.BackupDir's anchor.
	isolatedDir := t.TempDir()
	copiedBackup1 := filepath.Join(isolatedDir, filepath.Base(backup1))
	if err := copyFileSync(backup1, copiedBackup1); err != nil {
		t.Fatal(err)
	}
	if err := copyFileSync(backup1+".manifest.json", copiedBackup1+".manifest.json"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-overwrite", "-database", db, "-backup-dir", bkDir,
		"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, copiedBackup1,
	}, &out, &errOut)
	if code != exitFailure || !strings.Contains(errOut.String(), "rollback") {
		t.Fatalf("sidecar bypass attempt was not refused by cfg.BackupDir anchor: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if countPersonLogin(t, db, secondLogin) != 1 {
		t.Fatal("refused sidecar bypass modified the live database")
	}

	// Step 6: Restoring OLDER backup 1 WITH -allow-rollback MUST BE ACCEPTED,
	// logged in stdout/stderr/restore record, and restore backup 1's state.
	cleanBackupDir := filepath.Join(dir, "clean-backup-dir")
	if err := os.MkdirAll(cleanBackupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-overwrite", "-allow-rollback", "-database", db, "-backup-dir", bkDir,
		"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, backup1,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("restore backup 1 with -allow-rollback failed: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), "-allow-rollback") || !strings.Contains(errOut.String(), "WARNING") {
		t.Errorf("stderr lacks -allow-rollback warning:\n%s", errOut.String())
	}
	if !strings.Contains(out.String(), "allow_rollback=true") {
		t.Errorf("stdout lacks allow_rollback=true:\n%s", out.String())
	}
	if countPersonLogin(t, db, secondLogin) != 0 {
		t.Fatal("-allow-rollback did not restore backup 1 state")
	}
	recs, err := filepath.Glob(filepath.Join(bkDir, "restore-*.json"))
	if err != nil || len(recs) == 0 {
		t.Fatalf("restore records missing in %s: %v %v", bkDir, recs, err)
	}
	foundAllowRollback := false
	for _, rec := range recs {
		b, err := os.ReadFile(rec)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"allow_rollback": true`) {
			foundAllowRollback = true
		}
	}
	if !foundAllowRollback {
		t.Fatalf("no restore record in %v recorded allow_rollback: true", recs)
	}

	// Step 7: Dangling symlink at circula-rollback-anchor.json MUST fail closed
	// on BOTH cmdRestore (even with -allow-rollback) AND cmdBackup.
	if runtime.GOOS != "windows" {
		if err := os.Remove(anchorPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "nonexistent-anchor-target.json"), anchorPath); err != nil {
			t.Fatal(err)
		}
		for _, extra := range [][]string{nil, {"-allow-rollback"}} {
			args := []string{
				"restore", "-overwrite", "-database", db, "-backup-dir", bkDir,
				"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile,
			}
			args = append(args, extra...)
			args = append(args, backup2)
			out.Reset()
			errOut.Reset()
			code = run(args, &out, &errOut)
			if code != exitFailure || !strings.Contains(errOut.String(), "symlink") {
				t.Fatalf("dangling symlink restore (extra=%v) not refused: code=%d stderr=%s", extra, code, errOut.String())
			}
		}
		// Dangling symlink in sidecar directory (even when cfg.BackupDir is a clean dir) must fail closed.
		sidecarAnchor := RollbackAnchorPath(isolatedDir)
		if err := os.Symlink(filepath.Join(isolatedDir, "missing.json"), sidecarAnchor); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errOut.Reset()
		code = run([]string{
			"restore", "-overwrite", "-database", db, "-backup-dir", cleanBackupDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, copiedBackup1,
		}, &out, &errOut)
		if code != exitFailure || !strings.Contains(errOut.String(), "symlink") {
			t.Fatalf("sidecar dangling symlink restore not refused: code=%d stderr=%s", code, errOut.String())
		}
		// cmdBackup into bkDir with dangling symlink must also fail closed.
		out.Reset()
		errOut.Reset()
		code = run([]string{
			"backup", "-database", db, "-backup-dir", bkDir,
			"-backup-key-file", signKeyFile, "-backup-encryption-key-file", encKeyFile, bkDir,
		}, &out, &errOut)
		if code != exitFailure || !strings.Contains(errOut.String(), "symlink") {
			t.Fatalf("dangling symlink backup not refused: code=%d stderr=%s", code, errOut.String())
		}
	}
}

func TestRollbackScheduledBackupToAdvancesAnchorAndPreRestoreDoesNot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	encKey := testKey(t)
	cfg := encConfig(db, encKey)
	cfg.BackupDir = bkDir
	cfg.BackupKey = rollbackTestKey

	mf1, path1, err := backupTo(ctx, cfg, bkDir, "scheduled", nil)
	if err != nil {
		t.Fatalf("scheduled backup 1: %v", err)
	}
	if mf1.BackupSeq != 1 {
		t.Fatalf("scheduled backup 1 BackupSeq = %d, want 1", mf1.BackupSeq)
	}
	mf2, path2, err := backupTo(ctx, cfg, bkDir, "scheduled", nil)
	if err != nil {
		t.Fatalf("scheduled backup 2: %v", err)
	}
	if mf2.BackupSeq != 2 {
		t.Fatalf("scheduled backup 2 BackupSeq = %d, want 2", mf2.BackupSeq)
	}

	// pre-restore snapshot must NOT advance the anchor.
	mfPre, _, err := backupTo(ctx, cfg, bkDir, "pre-restore", nil)
	if err != nil {
		t.Fatalf("pre-restore backup: %v", err)
	}
	if mfPre.BackupSeq != 0 {
		t.Fatalf("pre-restore backup stamped BackupSeq = %d, want 0", mfPre.BackupSeq)
	}
	anchor, err := LoadRollbackAnchor(RollbackAnchorPath(bkDir), rollbackTestKey)
	if err != nil || anchor.BackupSeq != 2 || anchor.BackupSHA256 != mf2.SHA256 {
		t.Fatalf("anchor after pre-restore = %+v err=%v, want seq 2", anchor, err)
	}

	// Latest backup verifies; older backup is refused unless allowRollback=true.
	if auth, err := verifyBackupForRestoreInDir(path2, bkDir, mf2, rollbackTestKey, false); !auth || err != nil {
		t.Fatalf("verify latest scheduled backup = (%v, %v)", auth, err)
	}
	if _, err := verifyBackupForRestoreInDir(path1, bkDir, mf1, rollbackTestKey, false); err == nil || !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("older scheduled backup not refused: %v", err)
	}
	if auth, err := verifyBackupForRestoreInDir(path1, bkDir, mf1, rollbackTestKey, true); !auth || err != nil {
		t.Fatalf("older scheduled backup with allowRollback=true = (%v, %v)", auth, err)
	}
}

func TestRollbackExplicitDestFileAndUnsignedRestore(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	encKeyFile := writeSecret(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, 32)), 0o600)
	anchorPath := RollbackAnchorPath(bkDir)

	// Seed an unsigned rollback anchor in bkDir so an unkeyed explicit-file
	// backup must detect and advance it, and an unkeyed -allow-unsigned restore
	// must enforce it.
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfigFor(db)
	encKey := []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, 32)))
	ledger := func(ctx context.Context, p string) (LedgerSummary, error) {
		return verifyFile(ctx, p, cfg)
	}

	at1 := rollbackTestBaseTime
	oldBackup := filepath.Join(bkDir, "old.db.enc")
	mf1, err := snapshotWith(context.Background(), raw, oldBackup, "manual", at1, ledger, snapshotKeys{
		Encrypt:            encKey,
		RollbackAnchorPath: anchorPath,
	})
	// Windows cannot replace the destination while SQLite still holds it open.
	if closeErr := raw.Close(); closeErr != nil {
		t.Errorf("close snapshot source: %v", closeErr)
	}
	if err != nil {
		t.Fatalf("snapshot 1: %v", err)
	}
	if mf1.BackupSeq != 1 {
		t.Fatalf("snapshot 1 BackupSeq = %d, want 1", mf1.BackupSeq)
	}

	// Explicit destination file (not a directory) without backup-key must still
	// detect and advance the existing unsigned rollback anchor in its directory.
	explicitDest := filepath.Join(bkDir, "explicit-manual.db.enc")
	var out, errOut bytes.Buffer
	code := run([]string{
		"backup", "-database", db, "-backup-encryption-key-file", encKeyFile, explicitDest,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("explicit-file unkeyed backup failed: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	mf2, err := readManifest(explicitDest + ".manifest.json")
	if err != nil {
		t.Fatalf("readManifest explicit: %v", err)
	}
	if mf2.BackupSeq != 2 {
		t.Fatalf("explicit-file backup BackupSeq = %d, want 2 (anchor must be resolved for explicit files)", mf2.BackupSeq)
	}
	anchor2, err := LoadRollbackAnchor(anchorPath, nil)
	if err != nil || anchor2.BackupSeq != 2 || anchor2.BackupSHA256 != mf2.SHA256 {
		t.Fatalf("unsigned anchor after explicit-file backup = %+v err=%v, want seq 2", anchor2, err)
	}

	// Restoring the older backup with -allow-unsigned (no backup-key) MUST be
	// refused when an unsigned rollback anchor records a newer sequence.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-overwrite", "-allow-unsigned", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, oldBackup,
	}, &out, &errOut)
	if code != exitFailure || !strings.Contains(errOut.String(), "rollback") {
		t.Fatalf("unsigned older restore without -allow-rollback not refused: code=%d stderr=%s", code, errOut.String())
	}

	// With -allow-rollback, the unsigned older restore succeeds.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"restore", "-overwrite", "-allow-unsigned", "-allow-rollback", "-database", db, "-backup-dir", bkDir,
		"-backup-encryption-key-file", encKeyFile, oldBackup,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("unsigned older restore with -allow-rollback failed: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
	}

	// Equivocating backup at the anchored sequence must be refused even with -allow-rollback.
	equivManifest := *mf2
	equivManifest.SHA256 = strings.Repeat("e", 64)
	if err := CheckRestoreRollback(anchorPath, &equivManifest, nil, true); err == nil || !strings.Contains(err.Error(), "equivocation") {
		t.Fatalf("equivocating unsigned backup was not refused: %v", err)
	}
}

func TestAdvanceRollbackAnchorConcurrent(t *testing.T) {
	dir := t.TempDir()
	anchorPath := RollbackAnchorPath(dir)
	key := []byte("concurrent-anchor-lock-key-32bytes")
	const workers = 8
	errs := make(chan error, workers)
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for i := 0; i < workers; i++ {
		i := i
		go func() {
			m := &Manifest{
				CreatedAt:     base.Add(time.Duration(i) * time.Second),
				SchemaVersion: store.SchemaVersion(),
				SHA256:        strings.Repeat(string(rune('a'+i)), 64),
			}
			// Advance sequentially in timestamp order if needed; wait until serialized.
			_, err := AdvanceRollbackAnchor(anchorPath, m, key)
			errs <- err
		}()
	}
	var succeeded int
	for i := 0; i < workers; i++ {
		err := <-errs
		if err == nil {
			succeeded++
		} else if !strings.Contains(err.Error(), "earlier than existing") {
			t.Errorf("unexpected concurrent anchor error: %v", err)
		}
	}
	if succeeded == 0 {
		t.Fatal("expected at least one concurrent AdvanceRollbackAnchor call to succeed")
	}
	final, err := LoadRollbackAnchor(anchorPath, key)
	if err != nil {
		t.Fatalf("anchor corrupted after concurrent advances: %v", err)
	}
	if final.BackupSeq != int64(succeeded) {
		t.Fatalf("final BackupSeq = %d, want %d (number of accepted advances)", final.BackupSeq, succeeded)
	}
}

func TestWriteRestoreRecordNanosecondAndPrivateDir(t *testing.T) {
	dir := t.TempDir()
	recDir := filepath.Join(dir, "restore-recs")
	m := &Manifest{
		CreatedAt: time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC),
		SHA256:    strings.Repeat("a", 64),
	}
	t1 := time.Date(2026, 3, 1, 12, 0, 0, 100, time.UTC)
	t2 := time.Date(2026, 3, 1, 12, 0, 0, 200, time.UTC)
	if err := writeRestoreRecord(recDir, m, t1, true, "a.db", false, false); err != nil {
		t.Fatalf("write first restore record: %v", err)
	}
	if err := writeRestoreRecord(recDir, m, t2, true, "b.db", false, false); err != nil {
		t.Fatalf("write second restore record: %v", err)
	}
	recs, err := filepath.Glob(filepath.Join(recDir, "restore-*.json"))
	if err != nil || len(recs) != 2 {
		t.Fatalf("expected 2 distinct nanosecond restore records, got %v (err=%v)", recs, err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(recDir)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm()&0o077 != 0 {
			t.Fatalf("restore record dir permissions %o are not private", fi.Mode().Perm())
		}
		linkDir := filepath.Join(dir, "link-recs")
		if err := os.Symlink(recDir, linkDir); err != nil {
			t.Fatal(err)
		}
		if err := writeRestoreRecord(linkDir, m, t2.Add(time.Nanosecond), true, "c.db", false, false); err == nil {
			t.Fatal("writeRestoreRecord accepted a symlinked directory")
		}
	}
}
