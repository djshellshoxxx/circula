package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type retentionCurrentPair struct {
	cfg   *Config
	dir   string
	older string
	newer string
	now   time.Time
}

func retentionCurrentMakePair(t *testing.T, encrypted bool) retentionCurrentPair {
	t.Helper()
	root := t.TempDir()
	db := fastSeedVerifyDB(t, root)
	cfg := testConfigFor(db)
	if encrypted {
		cfg = encConfig(db, testKey(t))
		cfg.BackupKey = []byte("retention-current-keeper-signing-key-0123456789")
	}
	cfg.BackupDir = filepath.Join(root, "backups")
	if err := ensurePrivateDir(cfg.BackupDir); err != nil {
		t.Fatal(err)
	}
	pair := retentionCurrentPair{cfg: cfg, dir: cfg.BackupDir, now: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	for _, fixture := range []struct {
		at   time.Time
		path *string
	}{
		{pair.now.Add(-48 * time.Hour), &pair.older},
		{pair.now.Add(-time.Hour), &pair.newer},
	} {
		_, path, err := backupToWithAnchorAt(context.Background(), cfg, pair.dir, "scheduled", nil,
			rollbackAnchorPathForBackup(pair.dir, cfg.BackupKey), fixture.at)
		if err != nil {
			t.Fatalf("create real current-keeper fixture: %v", err)
		}
		*fixture.path = path
	}
	rep := verifyOneBackupAt(context.Background(), pair.newer, cfg, backupVerifyOpts{
		Deep: true, AllowUnsigned: !encrypted, skipStalenessCheck: true,
	}, pair.now)
	if !rep.OK || !rep.DeepVerified || (encrypted && !rep.Authenticated) {
		t.Fatalf("newest fixture must independently verify before mutation/refusal: %+v", rep)
	}
	return pair
}

// retentionCurrentInstallUnsignedAnchor supplies a valid rollback context for
// plaintext synthetic fixtures; it is verified before any planned mutation.
func retentionCurrentInstallUnsignedAnchor(t *testing.T, pair retentionCurrentPair) {
	t.Helper()
	mf, err := readManifest(pair.newer + ".manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	anchor := RollbackAnchorPath(pair.dir)
	if _, err := AdvanceRollbackAnchor(anchor, mf, nil); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(pair.newer+".manifest.json", mf); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRollbackAnchor(anchor, nil); err != nil {
		t.Fatalf("fixture rollback anchor must be valid: %v", err)
	}
	rep := verifyOneBackupAt(context.Background(), pair.newer, pair.cfg, backupVerifyOpts{
		Deep: true, AllowUnsigned: true, skipStalenessCheck: true,
	}, pair.now)
	if !rep.OK || !rep.DeepVerified {
		t.Fatalf("keeper with rollback context must independently verify: %+v", rep)
	}
}

func retentionCurrentPlan(t *testing.T, pair retentionCurrentPair) *retentionPlan {
	t.Helper()
	plan, err := planBackupRetention(pair.dir, retentionPolicy{Daily: 1}, pair.now)
	if err != nil {
		t.Fatal(err)
	}
	if plan.PruneCount != 1 || plan.KeepCount != 1 {
		t.Fatalf("fixture must select exactly one keeper and one prune candidate: %+v", plan)
	}
	return plan
}

func retentionCurrentSnapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			t.Fatalf("unexpected fixture directory: %s", entry.Name())
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = data
	}
	return files
}

func retentionCurrentRequireUnchanged(t *testing.T, dir string, before map[string][]byte) {
	t.Helper()
	after := retentionCurrentSnapshot(t, dir)
	if len(after) != len(before) {
		t.Errorf("refused retention changed file count: before=%d after=%d", len(before), len(after))
	}
	for name, original := range before {
		if got, ok := after[name]; !ok || !bytes.Equal(got, original) {
			t.Errorf("refused retention removed or changed %s", name)
		}
	}
}

func retentionCurrentRequireRefused(t *testing.T, pair retentionCurrentPair, plan *retentionPlan, ctx context.Context, cfg *Config) {
	t.Helper()
	before := retentionCurrentSnapshot(t, pair.dir)
	removed, err := applyRetentionPlanWithConfig(ctx, pair.dir, plan, false, cfg)
	if err == nil || len(removed) != 0 {
		t.Errorf("unsafe retention must refuse before deletion: removed=%v err=%v", removed, err)
	}
	retentionCurrentRequireUnchanged(t, pair.dir, before)
}

func TestRetentionCurrentKeeperRevalidatesAfterPlanning(t *testing.T) {
	t.Run("payload_changed_after_plan", func(t *testing.T) {
		pair := retentionCurrentMakePair(t, false)
		plan := retentionCurrentPlan(t, pair)
		data, err := os.ReadFile(pair.newer)
		if err != nil || len(data) == 0 {
			t.Fatalf("read keeper: bytes=%d err=%v", len(data), err)
		}
		data[len(data)/2] ^= 0x80
		if err := os.WriteFile(pair.newer, data, 0o600); err != nil {
			t.Fatal(err)
		}
		retentionCurrentRequireRefused(t, pair, plan, context.Background(), pair.cfg)
	})

	t.Run("matching_checksum_but_unrecoverable_sqlite", func(t *testing.T) {
		pair := retentionCurrentMakePair(t, false)
		plan := retentionCurrentPlan(t, pair)
		if err := os.WriteFile(pair.newer, bytes.Repeat([]byte("not a SQLite database"), 256), 0o600); err != nil {
			t.Fatal(err)
		}
		mf, err := readManifest(pair.newer + ".manifest.json")
		if err != nil {
			t.Fatal(err)
		}
		mf.SHA256, mf.Bytes, err = fileSHA256(pair.newer)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeManifest(pair.newer+".manifest.json", mf); err != nil {
			t.Fatal(err)
		}
		if err := verifyBackupFile(pair.newer, mf); err != nil {
			t.Fatalf("fixture must pass current checksum/size before deep refusal: %v", err)
		}
		retentionCurrentRequireRefused(t, pair, plan, context.Background(), pair.cfg)
	})

	t.Run("cancelled_before_apply", func(t *testing.T) {
		pair := retentionCurrentMakePair(t, false)
		plan := retentionCurrentPlan(t, pair)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		before := retentionCurrentSnapshot(t, pair.dir)
		removed, err := applyRetentionPlanWithConfig(ctx, pair.dir, plan, false, pair.cfg)
		if !errors.Is(err, context.Canceled) || len(removed) != 0 {
			t.Errorf("cancelled retention must refuse before deletion: removed=%v err=%v", removed, err)
		}
		retentionCurrentRequireUnchanged(t, pair.dir, before)
	})

	t.Run("keeper_path_outside_backup_directory", func(t *testing.T) {
		pair := retentionCurrentMakePair(t, false)
		plan := retentionCurrentPlan(t, pair)
		outside := filepath.Join(t.TempDir(), filepath.Base(pair.newer))
		for _, suffix := range []string{"", ".manifest.json"} {
			data, err := os.ReadFile(pair.newer + suffix)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(outside+suffix, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for i := range plan.Items {
			if plan.Items[i].Action == "keep" {
				plan.Items[i].Path = outside
			}
		}
		retentionCurrentRequireRefused(t, pair, plan, context.Background(), pair.cfg)
	})
	t.Run("global_rollback_anchor_tampered_after_plan", func(t *testing.T) {
		pair := retentionCurrentMakePair(t, false)
		retentionCurrentInstallUnsignedAnchor(t, pair)
		plan := retentionCurrentPlan(t, pair)
		anchor := RollbackAnchorPath(pair.dir)
		if err := os.WriteFile(anchor, []byte(`{"version":1}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadRollbackAnchor(anchor, nil); err == nil {
			t.Fatal("tampered rollback context unexpectedly remains valid")
		}
		retentionCurrentRequireRefused(t, pair, plan, context.Background(), pair.cfg)
	})

}

func TestRetentionCurrentKeeperRequiresConfiguredTrust(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Config)
	}{
		{"wrong_signing_key_even_with_synthetic_opt_in", func(cfg *Config) {
			cfg.BackupKey = []byte("wrong-retention-signing-key-9876543210")
			cfg.BackupAllowPlaintextSynthetic = true
		}},
		{"missing_decryption_key", func(cfg *Config) { cfg.BackupEncryptionKey = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := retentionCurrentMakePair(t, true)
			plan := retentionCurrentPlan(t, pair)
			cfg := *pair.cfg
			tc.change(&cfg)
			retentionCurrentRequireRefused(t, pair, plan, context.Background(), &cfg)
		})
	}

	t.Run("legacy_helper_cannot_infer_signed_encrypted_context", func(t *testing.T) {
		pair := retentionCurrentMakePair(t, true)
		plan := retentionCurrentPlan(t, pair)
		before := retentionCurrentSnapshot(t, pair.dir)
		removed, err := applyRetentionPlan(pair.dir, plan, false)
		if err == nil || len(removed) != 0 {
			t.Errorf("legacy helper must refuse unknown trust context: removed=%v err=%v", removed, err)
		}
		retentionCurrentRequireUnchanged(t, pair.dir, before)
	})
}

func TestRetentionCurrentKeeperSignedEncryptedPositiveControl(t *testing.T) {
	pair := retentionCurrentMakePair(t, true)
	plan := retentionCurrentPlan(t, pair)
	before := retentionCurrentSnapshot(t, pair.dir)
	removed, err := applyRetentionPlanWithConfig(context.Background(), pair.dir, plan, false, pair.cfg)
	if err != nil || len(removed) != 1 || removed[0] != filepath.Base(pair.older) {
		t.Fatalf("valid signed encrypted keeper must permit ordinary pruning: removed=%v err=%v", removed, err)
	}
	for _, suffix := range []string{"", ".manifest.json"} {
		if _, err := os.Lstat(pair.older + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("old artifact remains or inspection failed: %s: %v", pair.older+suffix, err)
		}
	}
	delete(before, filepath.Base(pair.older))
	delete(before, filepath.Base(pair.older)+".manifest.json")
	delete(before, filepath.Base(pair.older)+".anchor.json")
	retentionCurrentRequireUnchanged(t, pair.dir, before)
}

func TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases(t *testing.T) {
	for _, tc := range []struct {
		name         string
		pruneSuffix  string
		keeperSuffix string
	}{
		{"payload_to_payload", "", ""},
		{"payload_to_manifest", "", ".manifest.json"},
		{"wal_to_payload", "-wal", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair := retentionCurrentMakePair(t, false)
			plan := retentionCurrentPlan(t, pair)
			alias := pair.older + tc.pruneSuffix
			if err := os.Remove(alias); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if err := os.Link(pair.newer+tc.keeperSuffix, alias); err != nil {
				t.Fatalf("hard links required by this control: %v", err)
			}
			mf, err := readManifest(pair.newer + ".manifest.json")
			if err != nil {
				t.Fatal(err)
			}
			if err := verifyBackupFile(pair.newer, mf); err != nil {
				t.Fatalf("aliased keeper must remain valid before refusal: %v", err)
			}
			retentionCurrentRequireRefused(t, pair, plan, context.Background(), pair.cfg)
		})
	}
	t.Run("wal_to_valid_global_rollback_anchor", func(t *testing.T) {
		pair := retentionCurrentMakePair(t, false)
		retentionCurrentInstallUnsignedAnchor(t, pair)
		plan := retentionCurrentPlan(t, pair)
		anchor := RollbackAnchorPath(pair.dir)
		if err := os.Link(anchor, pair.older+"-wal"); err != nil {
			t.Fatalf("hard links required by this control: %v", err)
		}
		if _, err := LoadRollbackAnchor(anchor, nil); err != nil {
			t.Fatalf("aliased rollback context must remain valid before application: %v", err)
		}
		retentionCurrentRequireRefused(t, pair, plan, context.Background(), pair.cfg)
	})

}
