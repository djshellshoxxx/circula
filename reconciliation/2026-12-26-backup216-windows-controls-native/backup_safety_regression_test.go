package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Add this file to cmd/circula at PR #216 head
// 6e7c999b7c02ff4f3f85256b68235c8f923a921f. It intentionally calls the
// production planner, applier, and lock probe; it does not model their logic.
// The corruption and unlocked-lock cases are expected RED at that head.

type backupSafetyArchivePair struct {
	dir   string
	older string
	newer string
}

func backupSafetyReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

func backupSafetyRequireUnchanged(t *testing.T, path string, want []byte) {
	t.Helper()
	if got := backupSafetyReadFile(t, path); !bytes.Equal(got, want) {
		t.Errorf("%s changed: got %d bytes, want original %d bytes", path, len(got), len(want))
	}
}

// Check genuine payload bytes with the standard library, independently of the
// production checksum verifier. These are real SQLite snapshots of synthetic
// application data, not arbitrary bytes labelled as healthy databases.
func backupSafetyRequireMatchingPayload(t *testing.T, path string, mf *Manifest) {
	t.Helper()
	payload := backupSafetyReadFile(t, path)
	sum := sha256.Sum256(payload)
	if got := hex.EncodeToString(sum[:]); got != mf.SHA256 {
		t.Fatalf("fixture checksum mismatch for %s: got %s, manifest %s", path, got, mf.SHA256)
	}
	if int64(len(payload)) != mf.Bytes || mf.File != filepath.Base(path) {
		t.Fatalf("fixture metadata mismatch for %s: bytes=%d manifest=%+v", path, len(payload), mf)
	}
}

func backupSafetyMakeArchivePair(t *testing.T, now time.Time) backupSafetyArchivePair {
	t.Helper()
	root := t.TempDir()
	db := fastSeedVerifyDB(t, root)
	cfg := testConfigFor(db)
	pair := backupSafetyArchivePair{dir: cfg.BackupDir}
	ctx := context.Background()
	for _, fixture := range []struct {
		at   time.Time
		path *string
	}{
		{at: now.Add(-48 * time.Hour), path: &pair.older},
		{at: now.Add(-time.Hour), path: &pair.newer},
	} {
		// No signing key or rollback anchor: this is the existing explicit
		// synthetic-plaintext test configuration, with production defaults intact.
		mf, path, err := backupToWithAnchorAt(ctx, cfg, pair.dir, "scheduled", nil, "", fixture.at)
		if err != nil {
			t.Fatalf("create verified fixture snapshot: %v", err)
		}
		*fixture.path = path
		backupSafetyRequireMatchingPayload(t, path, mf)
		onDisk, err := readManifest(path + ".manifest.json")
		if err != nil {
			t.Fatalf("fixture manifest is not structurally valid: %v", err)
		}
		backupSafetyRequireMatchingPayload(t, path, onDisk)
		if onDisk.Integrity != "ok" || onDisk.Ledger.Status != "ok" || onDisk.Ledger.PlatformAudit != "ok" {
			t.Fatalf("fixture did not pass snapshot checks: %+v", onDisk)
		}
		report := verifyOneBackupAt(ctx, path, cfg, backupVerifyOpts{
			Deep: true, MaxAge: 72 * time.Hour, AllowUnsigned: true,
		}, now)
		if !report.OK || !report.DeepVerified {
			t.Fatalf("fixture did not pass real deep verification: %+v", report)
		}
	}
	return pair
}

func TestBackupSafetyRetentionPreservesLastIntactArchive(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	pair := backupSafetyMakeArchivePair(t, now)
	olderBytes := backupSafetyReadFile(t, pair.older)
	olderManifest := backupSafetyReadFile(t, pair.older+".manifest.json")
	newerManifest := backupSafetyReadFile(t, pair.newer+".manifest.json")
	newerBytes := backupSafetyReadFile(t, pair.newer)
	if len(newerBytes) == 0 {
		t.Fatal("verified fixture payload unexpectedly empty")
	}

	// Damage the newest backup after successful creation and deep
	// verification. Preserve its size and its original 'ok' manifest.
	corrupted := append([]byte(nil), newerBytes...)
	corrupted[len(corrupted)/2] ^= 0x80
	if err := os.WriteFile(pair.newer, corrupted, 0o600); err != nil {
		t.Fatal(err)
	}
	mf, err := readManifest(pair.newer + ".manifest.json")
	if err != nil {
		t.Fatalf("unchanged manifest is not structurally valid: %v", err)
	}
	sum := sha256.Sum256(backupSafetyReadFile(t, pair.newer))
	if hex.EncodeToString(sum[:]) == mf.SHA256 || int64(len(corrupted)) != mf.Bytes {
		t.Fatal("corruption fixture must mismatch the genuine checksum while retaining its size")
	}
	if got := backupSafetyReadFile(t, pair.newer+".manifest.json"); !bytes.Equal(got, newerManifest) {
		t.Fatal("corruption fixture changed the manifest; cannot exercise unchanged-manifest retention")
	}
	if mf.Integrity != "ok" || mf.Ledger.Status != "ok" {
		t.Fatal("corruption fixture must retain the historical successful verification flags")
	}

	plan, err := planBackupRetention(pair.dir, retentionPolicy{Daily: 1}, now)
	if err != nil {
		t.Fatalf("plan retention: %v", err)
	}
	removed, applyErr := applyRetentionPlan(pair.dir, plan, false)
	// Either keeping the intact backup or conservatively refusing
	// application is safe. An error after deleting it is not safe.
	if _, err := os.Stat(pair.older); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("inspect retained archive: %v", err)
		}
		t.Fatalf("last intact archive did not survive retention: stat=%v apply=%v removed=%v plan=%+v", err, applyErr, removed, plan)
	}
	backupSafetyRequireUnchanged(t, pair.older, olderBytes)
	backupSafetyRequireUnchanged(t, pair.older+".manifest.json", olderManifest)
	if applyErr != nil {
		t.Logf("retention conservatively refused application and preserved the intact archive: %v", applyErr)
	}
}

// Positive control: ordinary retention must still work when the selected
// newest archive really is intact; always refusing deletion is insufficient.
func TestBackupSafetyRetentionPrunesOlderWhenBothArchivesVerify(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	pair := backupSafetyMakeArchivePair(t, now)
	newerBytes := backupSafetyReadFile(t, pair.newer)
	newerManifest := backupSafetyReadFile(t, pair.newer+".manifest.json")
	plan, err := planBackupRetention(pair.dir, retentionPolicy{Daily: 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	removed, err := applyRetentionPlan(pair.dir, plan, false)
	if err != nil {
		t.Fatalf("apply intact-archive retention: %v", err)
	}
	if len(removed) != 1 || removed[0] != filepath.Base(pair.older) {
		t.Errorf("removed=%v, want only %s", removed, filepath.Base(pair.older))
	}
	for _, path := range []string{pair.older, pair.older + ".manifest.json"} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("old archive artifact still exists or could not be inspected: %s: %v", path, err)
		}
	}
	backupSafetyRequireUnchanged(t, pair.newer, newerBytes)
	backupSafetyRequireUnchanged(t, pair.newer+".manifest.json", newerManifest)
}

func TestBackupSafetyProbeLockHeldReadOnly(t *testing.T) {
	t.Run("unlocked_preserves_bytes", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "circula.db.lock")
		original := []byte("previous-owner=424242\nretain-exact-lock-evidence\x00\xff\n")
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
		held, err := probeLockHeld(path)
		if err != nil || held {
			t.Fatalf("unlocked regular lock: held=%v err=%v", held, err)
		}
		backupSafetyRequireUnchanged(t, path, original)
		// The probe must release any temporary OS lock it obtained.
		lock, err := acquireLock(path)
		if err != nil {
			t.Fatalf("probe left unlocked file unavailable: %v", err)
		}
		if err := lock.Release(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("absent_does_not_create", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "absent.lock")
		held, err := probeLockHeld(path)
		if err != nil || held {
			t.Fatalf("absent lock: held=%v err=%v", held, err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("probe created absent lock or inspection failed: %v", err)
		}
	})

	t.Run("held_is_detected_and_remains_held", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "held.lock")
		owner, err := acquireLock(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := owner.Release(); err != nil {
				t.Errorf("release owner lock: %v", err)
			}
		})
		held, err := probeLockHeld(path)
		if err != nil || !held {
			t.Fatalf("held lock: held=%v err=%v", held, err)
		}
		other, err := acquireLock(path)
		if other != nil {
			_ = other.Release()
		}
		if !errors.Is(err, ErrLocked) {
			t.Fatalf("probe disturbed the owner's lock: subsequent acquire=%v, want ErrLocked", err)
		}
	})
}
