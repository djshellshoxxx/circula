package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeRetentionFixtureBackup(t *testing.T, dir string, at time.Time, encrypted, legacyName bool, m *Manifest) string {
	t.Helper()
	var name string
	switch {
	case legacyName && encrypted:
		name = backupPrefix + at.UTC().Format(legacyBackupTimeLayout) + encryptedSuffix
	case legacyName:
		name = backupPrefix + at.UTC().Format(legacyBackupTimeLayout) + backupSuffix
	case encrypted:
		name = encryptedBackupFileName(at)
	default:
		name = backupFileName(at)
	}
	path := filepath.Join(dir, name)
	payload := []byte("synthetic-backup-payload-" + name)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if m != nil {
		cp := *m
		if cp.Format == 0 {
			cp.Format = manifestFormat
		}
		if cp.CreatedAt.IsZero() {
			cp.CreatedAt = at.UTC().Truncate(time.Second)
		}
		cp.File = name
		cp.Bytes = int64(len(payload))
		cp.Encrypted = encrypted
		if err := writeManifest(path+".manifest.json", &cp); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func healthyRetentionManifest(reason string) *Manifest {
	return &Manifest{
		Format:        manifestFormat,
		Reason:        reason,
		SchemaVersion: binarySchemaVersion(),
		SHA256:        strings.Repeat("a", 64),
		Integrity:     "ok",
		Ledger:        LedgerSummary{Status: "ok", Networks: 1, PlatformAudit: "ok"},
	}
}

func TestBackupRetentionLegacyModeMatchesExisting(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	// 4 past backups across 2 months (including a legacy second-precision name) plus 1 future-dated backup.
	futurePath := writeRetentionFixtureBackup(t, dir, now.Add(48*time.Hour), true, false, healthyRetentionManifest("scheduled"))
	p1 := writeRetentionFixtureBackup(t, dir, now.Add(-1*time.Hour), false, false, healthyRetentionManifest("scheduled"))
	p2 := writeRetentionFixtureBackup(t, dir, now.Add(-2*time.Hour), false, true, healthyRetentionManifest("scheduled"))
	p3 := writeRetentionFixtureBackup(t, dir, now.Add(-3*time.Hour), false, false, healthyRetentionManifest("scheduled"))
	pOldMonthNew := writeRetentionFixtureBackup(t, dir, time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC), true, true, healthyRetentionManifest("scheduled"))
	pOldMonthOld := writeRetentionFixtureBackup(t, dir, time.Date(2026, 11, 5, 3, 0, 0, 0, time.UTC), false, false, healthyRetentionManifest("scheduled"))

	plan, err := planBackupRetention(dir, retentionPolicy{Hourly: 0, Daily: 2, Weekly: 0, Monthly: 2}, now)
	if err != nil {
		t.Fatalf("planBackupRetention: %v", err)
	}
	if plan.Mode != "legacy-count" {
		t.Fatalf("mode = %q, want legacy-count", plan.Mode)
	}
	kept := map[string]bool{}
	for _, it := range plan.Items {
		if it.Action == "keep" {
			kept[it.Path] = true
		}
	}
	for _, wantKept := range []string{futurePath, p1, p2, pOldMonthNew} {
		if !kept[wantKept] {
			t.Errorf("expected %s to be kept", filepath.Base(wantKept))
		}
	}
	for _, wantPruned := range []string{p3, pOldMonthOld} {
		if kept[wantPruned] {
			t.Errorf("expected %s to be pruned", filepath.Base(wantPruned))
		}
	}
	if plan.KeepCount != 4 || plan.PruneCount != 2 {
		t.Fatalf("counts keep=%d prune=%d, want 4/2", plan.KeepCount, plan.PruneCount)
	}
}

func TestBackupRetentionTieredGFSMode(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 24, 15, 30, 0, 0, time.UTC)

	// Two backups inside the same UTC hour 15: keep newest (15:20), prune 15:05.
	h15New := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 15, 20, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	h15Old := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 15, 5, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	// Second distinct UTC hour 14: kept by hourly=2.
	h14 := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 14, 10, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	// Third distinct UTC hour 13 on the same day: exceeds hourly=2 and not newest of day Dec 24 -> pruned.
	h13 := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 13, 10, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))

	// Previous day Dec 23 (two backups on Dec 23): keep newest for daily=2, prune earlier.
	d23New := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 23, 22, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	d23Old := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))

	// Older week (ISO week 2026-W51, Dec 18 & Dec 16): daily=2 already filled by Dec 24 & Dec 23,
	// weekly=2 keeps W52 (Dec 24) and W51 newest (Dec 18), pruning Dec 16.
	w51New := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	w51Old := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))

	// Older month (2026-11): monthly=2 keeps 2026-12 (Dec 24) and 2026-11 newest (Nov 25), pruning Nov 10 and Oct 15.
	m11New := writeRetentionFixtureBackup(t, dir, time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	m11Old := writeRetentionFixtureBackup(t, dir, time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	m10 := writeRetentionFixtureBackup(t, dir, time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))

	plan, err := planBackupRetention(dir, retentionPolicy{Hourly: 2, Daily: 2, Weekly: 2, Monthly: 2}, now)
	if err != nil {
		t.Fatalf("planBackupRetention: %v", err)
	}
	if plan.Mode != "tiered-gfs" {
		t.Fatalf("mode = %q, want tiered-gfs", plan.Mode)
	}
	kept := map[string]bool{}
	for _, it := range plan.Items {
		if it.Action == "keep" {
			kept[it.Path] = true
		}
	}
	wantKeep := []string{h15New, h14, d23New, w51New, m11New}
	wantPrune := []string{h15Old, h13, d23Old, w51Old, m11Old, m10}
	for _, p := range wantKeep {
		if !kept[p] {
			t.Errorf("expected kept: %s", filepath.Base(p))
		}
	}
	for _, p := range wantPrune {
		if kept[p] {
			t.Errorf("expected pruned: %s", filepath.Base(p))
		}
	}
}

func TestBackupRetentionPreRestoreDoesNotDisplaceRegularTiers(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)

	// Two pre-restore backups in the newest two hours must NOT consume the hourly=2 slots.
	preRecent1 := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 14, 50, 0, 0, time.UTC), true, false, healthyRetentionManifest("pre-restore"))
	preRecent2 := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 13, 50, 0, 0, time.UTC), true, false, healthyRetentionManifest("pre-restore"))
	// A very old pre-restore backup beyond the daily window (Daily=2 -> 48h) is pruned.
	preExpired := writeRetentionFixtureBackup(t, dir, time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("pre-restore"))

	// Two regular scheduled backups in earlier hours must still get the 2 hourly slots!
	reg1 := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))
	reg2 := writeRetentionFixtureBackup(t, dir, time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC), true, false, healthyRetentionManifest("scheduled"))

	plan, err := planBackupRetention(dir, retentionPolicy{Hourly: 2, Daily: 2, Weekly: 0, Monthly: 0}, now)
	if err != nil {
		t.Fatalf("planBackupRetention: %v", err)
	}
	kept := map[string]bool{}
	for _, it := range plan.Items {
		if it.Action == "keep" {
			kept[it.Path] = true
		}
	}
	for _, p := range []string{reg1, reg2, preRecent1, preRecent2} {
		if !kept[p] {
			t.Errorf("expected %s to be kept", filepath.Base(p))
		}
	}
	if kept[preExpired] {
		t.Errorf("expected expired pre-restore %s to be pruned", filepath.Base(preExpired))
	}
}

func TestBackupRetentionLastHealthySafeguard(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	// Newest two backups failed ledger verification; oldest backup is the ONLY healthy one.
	failedManifest := func() *Manifest {
		return &Manifest{
			Format:        manifestFormat,
			Reason:        "scheduled",
			SchemaVersion: binarySchemaVersion(),
			SHA256:        strings.Repeat("b", 64),
			Integrity:     "ok",
			Ledger:        LedgerSummary{Status: "failed", Networks: 1, Failing: 1, PlatformAudit: "ok"},
		}
	}
	_ = writeRetentionFixtureBackup(t, dir, now.Add(-1*time.Hour), true, false, failedManifest())
	_ = writeRetentionFixtureBackup(t, dir, now.Add(-2*time.Hour), true, false, failedManifest())
	onlyHealthy := writeRetentionFixtureBackup(t, dir, now.Add(-48*time.Hour), true, false, healthyRetentionManifest("scheduled"))

	// Policy keeps only 1 daily and 0 monthly -> without safeguard, onlyHealthy would be pruned!
	plan, err := planBackupRetention(dir, retentionPolicy{Hourly: 0, Daily: 1, Weekly: 0, Monthly: 0}, now)
	if err != nil {
		t.Fatalf("planBackupRetention: %v", err)
	}
	if !plan.SafeguardPromoted {
		t.Fatalf("expected SafeguardPromoted=true, got false")
	}
	var healthyItem *retentionItem
	for i := range plan.Items {
		if plan.Items[i].Path == onlyHealthy {
			healthyItem = &plan.Items[i]
		}
	}
	if healthyItem == nil || healthyItem.Action != "keep" || !slices.Contains(healthyItem.Reasons, "safeguard-last-healthy") {
		t.Fatalf("last healthy backup was not protected: %+v", healthyItem)
	}
	if plan.HealthyTotal != 1 || plan.HealthyKept != 1 {
		t.Fatalf("healthy counts = %d/%d, want 1/1", plan.HealthyKept, plan.HealthyTotal)
	}

	// Defense-in-depth: applyRetentionPlan refuses a manually crafted plan that would delete all healthy backups.
	unsafePlan := &retentionPlan{
		Dir:          dir,
		HealthyTotal: 1,
		HealthyKept:  0,
		Items:        []retentionItem{{File: filepath.Base(onlyHealthy), Path: onlyHealthy, Healthy: true, Action: "prune"}},
	}
	if _, err := applyRetentionPlan(dir, unsafePlan, false); err == nil {
		t.Fatal("applyRetentionPlan allowed pruning the last healthy backup")
	}
}

func TestBackupRetentionRefusesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink privileges vary on Windows")
	}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	findItem := func(t *testing.T, plan *retentionPlan, path string) retentionItem {
		t.Helper()
		for _, it := range plan.Items {
			if it.Path == path {
				return it
			}
		}
		t.Fatalf("item %s not found in plan", filepath.Base(path))
		return retentionItem{}
	}

	t.Run("symlink_survives_and_older_regular_backup_is_pruned", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		victim := filepath.Join(outside, "victim.db")
		if err := os.WriteFile(victim, []byte("must survive"), 0o600); err != nil {
			t.Fatal(err)
		}
		keepPath := writeRetentionFixtureBackup(t, dir, now.Add(-1*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		linkPath := filepath.Join(dir, backupFileName(now.Add(-48*time.Hour)))
		if err := os.Symlink(victim, linkPath); err != nil {
			t.Fatal(err)
		}
		prunePath := writeRetentionFixtureBackup(t, dir, now.Add(-72*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		pruneInfo, err := os.Stat(prunePath)
		if err != nil {
			t.Fatal(err)
		}

		plan, err := planBackupRetention(dir, retentionPolicy{Daily: 1, Monthly: 0}, now)
		if err != nil {
			t.Fatalf("planBackupRetention: %v", err)
		}
		linkItem := findItem(t, plan, linkPath)
		if linkItem.Action != "keep" || !linkItem.IsSymlink || linkItem.Healthy || !slices.Contains(linkItem.Reasons, "symlink-unprunable") {
			t.Fatalf("unexpected symlink item: %+v", linkItem)
		}
		if plan.PruneCount != 1 || plan.KeepCount != 2 || plan.BytesReclaimable != pruneInfo.Size() {
			t.Fatalf("unexpected plan counts: keep=%d prune=%d reclaimable=%d (want 2/1/%d)",
				plan.KeepCount, plan.PruneCount, plan.BytesReclaimable, pruneInfo.Size())
		}
		if len(plan.Warnings) == 0 {
			t.Fatal("expected symlink warning in plan.Warnings")
		}

		removed, err := applyRetentionPlan(dir, plan, false)
		if err != nil {
			t.Fatalf("applyRetentionPlan: %v", err)
		}
		if !slices.Equal(removed, []string{filepath.Base(prunePath)}) {
			t.Fatalf("removed = %v, want [%s]", removed, filepath.Base(prunePath))
		}
		if fi, err := os.Lstat(linkPath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("symlink entry did not survive: fi=%v err=%v", fi, err)
		}
		if got, err := os.ReadFile(victim); err != nil || string(got) != "must survive" {
			t.Fatalf("victim changed: %q %v", got, err)
		}
		if _, err := os.Stat(keepPath); err != nil {
			t.Fatalf("kept backup missing: %v", err)
		}
		if _, err := os.Stat(prunePath); !os.IsNotExist(err) {
			t.Fatalf("older regular backup was not pruned: %v", err)
		}
	})

	t.Run("newer_symlink_does_not_consume_retention_slot", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			policy retentionPolicy
		}{
			{name: "legacy_count", policy: retentionPolicy{Daily: 1, Monthly: 0}},
			{name: "tiered_gfs", policy: retentionPolicy{Hourly: 1, Daily: 1}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				outside := t.TempDir()
				victim := filepath.Join(outside, "victim.db")
				if err := os.WriteFile(victim, []byte("must survive"), 0o600); err != nil {
					t.Fatal(err)
				}
				// Symlink has the NEWEST timestamp; it must not consume the single daily/hourly slot.
				linkPath := filepath.Join(dir, backupFileName(now.Add(-30*time.Minute)))
				if err := os.Symlink(victim, linkPath); err != nil {
					t.Fatal(err)
				}
				regKeep := writeRetentionFixtureBackup(t, dir, now.Add(-2*time.Hour), false, false, healthyRetentionManifest("scheduled"))
				regPrune := writeRetentionFixtureBackup(t, dir, now.Add(-48*time.Hour), false, false, healthyRetentionManifest("scheduled"))

				plan, err := planBackupRetention(dir, tc.policy, now)
				if err != nil {
					t.Fatalf("planBackupRetention: %v", err)
				}
				linkItem := findItem(t, plan, linkPath)
				if linkItem.Action != "keep" || !linkItem.IsSymlink || linkItem.Healthy || !slices.Contains(linkItem.Reasons, "symlink-unprunable") {
					t.Fatalf("unexpected symlink item: %+v", linkItem)
				}
				keepItem := findItem(t, plan, regKeep)
				if keepItem.Action != "keep" || !slices.Contains(keepItem.Reasons, "daily") {
					t.Fatalf("regular backup lost retention slot to symlink: %+v", keepItem)
				}
				pruneItem := findItem(t, plan, regPrune)
				if pruneItem.Action != "prune" {
					t.Fatalf("older regular backup not marked prune: %+v", pruneItem)
				}
				if plan.PruneCount != 1 || plan.HealthyTotal != 2 || plan.HealthyKept != 1 {
					t.Fatalf("unexpected counters: prune=%d healthy=%d/%d", plan.PruneCount, plan.HealthyKept, plan.HealthyTotal)
				}

				removed, err := applyRetentionPlan(dir, plan, false)
				if err != nil {
					t.Fatalf("applyRetentionPlan: %v", err)
				}
				if !slices.Equal(removed, []string{filepath.Base(regPrune)}) {
					t.Fatalf("removed = %v, want [%s]", removed, filepath.Base(regPrune))
				}
				if _, err := os.Stat(regKeep); err != nil {
					t.Fatalf("regKeep missing: %v", err)
				}
				if got, err := os.ReadFile(victim); err != nil || string(got) != "must survive" {
					t.Fatalf("victim changed: %q %v", got, err)
				}
			})
		}
	})

	t.Run("symlink_manifest_and_anchor_sidecars_skipped_without_blocking_prunes", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		victimManifest := filepath.Join(outside, "manifest.json")
		victimAnchor := filepath.Join(outside, "anchor.json")
		if err := os.WriteFile(victimManifest, []byte(`{"victim":"manifest"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(victimAnchor, []byte(`{"victim":"anchor"}`), 0o600); err != nil {
			t.Fatal(err)
		}

		regKeep := writeRetentionFixtureBackup(t, dir, now.Add(-1*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		// Regular backup whose .manifest.json sidecar is a symlink.
		symManifestBk := writeRetentionFixtureBackup(t, dir, now.Add(-24*time.Hour), false, false, nil)
		if err := os.Symlink(victimManifest, symManifestBk+".manifest.json"); err != nil {
			t.Fatal(err)
		}
		// Regular backup with valid regular manifest whose .anchor.json sidecar is a symlink.
		symAnchorBk := writeRetentionFixtureBackup(t, dir, now.Add(-36*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		if err := os.Symlink(victimAnchor, symAnchorBk+".anchor.json"); err != nil {
			t.Fatal(err)
		}
		// Older regular backup that MUST still be pruned.
		regPrune := writeRetentionFixtureBackup(t, dir, now.Add(-72*time.Hour), false, false, healthyRetentionManifest("scheduled"))

		plan, err := planBackupRetention(dir, retentionPolicy{Daily: 1, Monthly: 0}, now)
		if err != nil {
			t.Fatalf("planBackupRetention: %v", err)
		}
		for _, p := range []string{symManifestBk, symAnchorBk} {
			it := findItem(t, plan, p)
			if it.Action != "keep" || !it.IsSymlink || it.Healthy || !slices.Contains(it.Reasons, "symlink-unprunable") {
				t.Fatalf("sidecar-symlink backup %s not kept as symlink-unprunable unhealthy: %+v", filepath.Base(p), it)
			}
		}
		if plan.PruneCount != 1 || plan.HealthyTotal != 2 || plan.HealthyKept != 1 {
			t.Fatalf("unexpected counts: prune=%d healthy=%d/%d", plan.PruneCount, plan.HealthyKept, plan.HealthyTotal)
		}

		removed, err := applyRetentionPlan(dir, plan, false)
		if err != nil {
			t.Fatalf("applyRetentionPlan: %v", err)
		}
		if !slices.Equal(removed, []string{filepath.Base(regPrune)}) {
			t.Fatalf("removed = %v, want [%s]", removed, filepath.Base(regPrune))
		}
		if _, err := os.Stat(regPrune); !os.IsNotExist(err) {
			t.Fatalf("regPrune was not pruned: %v", err)
		}
		for _, survive := range []string{regKeep, symManifestBk, symAnchorBk, victimManifest, victimAnchor} {
			if _, err := os.Stat(survive); err != nil {
				t.Fatalf("expected %s to survive: %v", survive, err)
			}
		}
		if fi, err := os.Lstat(symManifestBk + ".manifest.json"); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("manifest symlink did not survive: fi=%v err=%v", fi, err)
		}
		if fi, err := os.Lstat(symAnchorBk + ".anchor.json"); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("anchor symlink did not survive: fi=%v err=%v", fi, err)
		}
	})

	t.Run("non_regular_sidecar_kept_unprunable_without_blocking_prunes", func(t *testing.T) {
		dir := t.TempDir()
		regKeep := writeRetentionFixtureBackup(t, dir, now.Add(-1*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		nonRegBk := writeRetentionFixtureBackup(t, dir, now.Add(-24*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		if err := os.Mkdir(nonRegBk+".anchor.json", 0o700); err != nil {
			t.Fatal(err)
		}
		regPrune := writeRetentionFixtureBackup(t, dir, now.Add(-72*time.Hour), false, false, healthyRetentionManifest("scheduled"))

		plan, err := planBackupRetention(dir, retentionPolicy{Daily: 1, Monthly: 0}, now)
		if err != nil {
			t.Fatalf("planBackupRetention: %v", err)
		}
		it := findItem(t, plan, nonRegBk)
		if it.Action != "keep" || it.IsSymlink || it.Healthy || !slices.Contains(it.Reasons, "non-regular-unprunable") {
			t.Fatalf("unexpected non-regular item: %+v", it)
		}
		if plan.PruneCount != 1 {
			t.Fatalf("PruneCount = %d, want 1", plan.PruneCount)
		}
		removed, err := applyRetentionPlan(dir, plan, false)
		if err != nil {
			t.Fatalf("applyRetentionPlan: %v", err)
		}
		if !slices.Equal(removed, []string{filepath.Base(regPrune)}) {
			t.Fatalf("removed = %v, want [%s]", removed, filepath.Base(regPrune))
		}
		if _, err := os.Stat(regKeep); err != nil {
			t.Fatalf("regKeep missing: %v", err)
		}
		if _, err := os.Stat(nonRegBk); err != nil {
			t.Fatalf("nonRegBk missing: %v", err)
		}
	})

	t.Run("manual_plan_skips_toctou_symlink_and_non_regular_with_warning_while_pruning_others", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		victim := filepath.Join(outside, "victim.db")
		victimAnchor := filepath.Join(outside, "victim-anchor.json")
		if err := os.WriteFile(victim, []byte("toctou survive"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(victimAnchor, []byte(`{"keep":true}`), 0o600); err != nil {
			t.Fatal(err)
		}

		keepPath := writeRetentionFixtureBackup(t, dir, now.Add(-1*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		toctouLink := filepath.Join(dir, backupFileName(now.Add(-24*time.Hour)))
		if err := os.Symlink(victim, toctouLink); err != nil {
			t.Fatal(err)
		}
		toctouSidecar := writeRetentionFixtureBackup(t, dir, now.Add(-36*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		if err := os.Symlink(victimAnchor, toctouSidecar+".anchor.json"); err != nil {
			t.Fatal(err)
		}
		toctouNonReg := writeRetentionFixtureBackup(t, dir, now.Add(-40*time.Hour), false, false, healthyRetentionManifest("scheduled"))
		if err := os.Mkdir(toctouNonReg+".anchor.json", 0o700); err != nil {
			t.Fatal(err)
		}
		validPrune := writeRetentionFixtureBackup(t, dir, now.Add(-72*time.Hour), false, false, healthyRetentionManifest("scheduled"))

		manualPlan := &retentionPlan{
			Dir:          dir,
			HealthyTotal: 2,
			HealthyKept:  1,
			Items: []retentionItem{
				{File: filepath.Base(keepPath), Path: keepPath, Healthy: true, Action: "keep"},
				{File: filepath.Base(toctouLink), Path: toctouLink, Action: "prune"},
				{File: filepath.Base(toctouSidecar), Path: toctouSidecar, Action: "prune"},
				{File: filepath.Base(toctouNonReg), Path: toctouNonReg, Action: "prune"},
				{File: filepath.Base(validPrune), Path: validPrune, Healthy: true, Action: "prune"},
			},
		}

		removed, err := applyRetentionPlan(dir, manualPlan, false)
		if err != nil {
			t.Fatalf("applyRetentionPlan on manual TOCTOU plan failed: %v", err)
		}
		if !slices.Equal(removed, []string{filepath.Base(validPrune)}) {
			t.Fatalf("removed = %v, want [%s]", removed, filepath.Base(validPrune))
		}
		if len(manualPlan.Warnings) < 3 {
			t.Fatalf("expected warnings for skipped symlink/non-regular entries, got %v", manualPlan.Warnings)
		}
		if got, err := os.ReadFile(victim); err != nil || string(got) != "toctou survive" {
			t.Fatalf("victim changed: %q %v", got, err)
		}
		if got, err := os.ReadFile(victimAnchor); err != nil || string(got) != `{"keep":true}` {
			t.Fatalf("victimAnchor changed: %q %v", got, err)
		}
		if _, err := os.Lstat(toctouLink); err != nil {
			t.Fatalf("toctouLink removed: %v", err)
		}
		if _, err := os.Stat(toctouSidecar); err != nil {
			t.Fatalf("toctouSidecar removed: %v", err)
		}
		if _, err := os.Stat(toctouNonReg); err != nil {
			t.Fatalf("toctouNonReg removed: %v", err)
		}
		if _, err := os.Stat(validPrune); !os.IsNotExist(err) {
			t.Fatalf("validPrune was not removed: %v", err)
		}

		// Path containment remains a hard error.
		escapePlan := &retentionPlan{
			Dir:          dir,
			HealthyTotal: 1,
			HealthyKept:  1,
			Items:        []retentionItem{{File: "../outside.db", Action: "prune"}},
		}
		if _, err := applyRetentionPlan(dir, escapePlan, false); err == nil || !strings.Contains(err.Error(), "outside backup directory") {
			t.Fatalf("applyRetentionPlan did not reject path outside backup directory: %v", err)
		}
	})
}

func TestBackupPruneCLIDryRunByDefaultApplyAndInterruptedRestoreGate(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	bkDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(bkDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Write 3 past backups dated in 2025 (always in the past relative to wall clock, without calling time.Now()).
	t1 := time.Date(2025, 1, 10, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 1, 9, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2025, 1, 8, 10, 0, 0, 0, time.UTC)
	p1 := writeRetentionFixtureBackup(t, bkDir, t1, false, false, healthyRetentionManifest("scheduled"))
	p2 := writeRetentionFixtureBackup(t, bkDir, t2, false, false, healthyRetentionManifest("scheduled"))
	p3 := writeRetentionFixtureBackup(t, bkDir, t3, false, false, healthyRetentionManifest("scheduled"))
	// Also write a rollback anchor and a stale work dir warning.
	anchorPath := RollbackAnchorPath(bkDir)
	if err := os.WriteFile(anchorPath, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	staleWork := filepath.Join(bkDir, tempDirPrefix+"stale")
	if err := os.Mkdir(staleWork, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Default dry-run (JSON) deletes nothing.
	var out, errOut bytes.Buffer
	code := run([]string{"backup-prune", "-database", db, "-backup-dir", bkDir, "-keep-daily", "1", "-keep-monthly", "0", "-json"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("dry-run code=%d stderr=%s", code, errOut.String())
	}
	var payload struct {
		Applied          bool     `json:"applied"`
		KeepCount        int      `json:"keep_count"`
		PruneCount       int      `json:"prune_count"`
		BytesReclaimable int64    `json:"bytes_reclaimable"`
		StaleWorkDirs    []string `json:"stale_work_dirs"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal dry-run json: %v\n%s", err, out.String())
	}
	if payload.Applied || payload.KeepCount != 1 || payload.PruneCount != 2 || payload.BytesReclaimable <= 0 {
		t.Fatalf("unexpected dry-run payload: %+v", payload)
	}
	if len(payload.StaleWorkDirs) != 1 {
		t.Fatalf("expected stale work dir warning, got %+v", payload.StaleWorkDirs)
	}
	for _, p := range []string{p1, p2, p3} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("dry-run deleted %s: %v", p, err)
		}
	}

	// 2. Interrupted restore marker causes backup-prune to fail closed (even with -apply).
	marker := db + restoreMarkerSuffix
	if err := os.WriteFile(marker, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{"backup-prune", "-database", db, "-backup-dir", bkDir, "-keep-daily", "1", "-keep-monthly", "0", "-apply"}, &out, &errOut)
	if code != exitFailure || !strings.Contains(errOut.String(), "interrupted restore") {
		t.Fatalf("interrupted restore did not block backup-prune: code=%d stderr=%s", code, errOut.String())
	}
	for _, p := range []string{p1, p2, p3} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("blocked backup-prune deleted %s: %v", p, err)
		}
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	// 3. -apply deletes p2 and p3, keeps p1 and rollback anchor.
	out.Reset()
	errOut.Reset()
	code = run([]string{"backup-prune", "-database", db, "-backup-dir", bkDir, "-keep-daily", "1", "-keep-monthly", "0", "-apply"}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("apply code=%d stderr=%s", code, errOut.String())
	}
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("kept backup missing: %v", err)
	}
	for _, p := range []string{p2, p3} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("pruned backup still present: %s", p)
		}
		if _, err := os.Stat(p + ".manifest.json"); !os.IsNotExist(err) {
			t.Fatalf("pruned manifest still present: %s", p)
		}
	}
	if _, err := os.Stat(anchorPath); err != nil {
		t.Fatalf("rollback anchor removed by backup-prune: %v", err)
	}

	// 4. Out-of-range flag returns exitUsage.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"backup-prune", "-database", db, "-keep-hourly", "99999"}, &out, &errOut); code != exitUsage {
		t.Fatalf("out-of-range -keep-hourly code=%d, want exitUsage", code)
	}
}

func TestBackupRetentionScheduledJobUsesTieredPolicy(t *testing.T) {
	f := newJobFixture(t)
	if err := os.MkdirAll(f.cfg.BackupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := f.clk.Now().UTC()
	// Seed 2 backups in the same prior UTC hour and 1 backup 3 hours earlier.
	hPrevNew := writeRetentionFixtureBackup(t, f.cfg.BackupDir, now.Add(-1*time.Hour), false, false, healthyRetentionManifest("scheduled"))
	hPrevOld := writeRetentionFixtureBackup(t, f.cfg.BackupDir, now.Add(-1*time.Hour-10*time.Minute), false, false, healthyRetentionManifest("scheduled"))
	hOld3 := writeRetentionFixtureBackup(t, f.cfg.BackupDir, now.Add(-3*time.Hour), false, false, healthyRetentionManifest("scheduled"))

	f.cfg.BackupRetainHourly = 2
	f.cfg.BackupRetainDaily = 1
	f.cfg.BackupRetainWeekly = 0
	f.cfg.BackupRetainMonthly = 0

	if err := f.runner.backupNow(f.ctx); err != nil {
		t.Fatalf("backupNow: %v", err)
	}
	// Hourly=2 keeps current hour (new backup) and hPrevNew; prunes hPrevOld and hOld3!
	if _, err := os.Stat(hPrevNew); err != nil {
		t.Fatalf("expected hourly backup %s to be kept: %v", filepath.Base(hPrevNew), err)
	}
	for _, pruned := range []string{hPrevOld, hOld3} {
		if _, err := os.Stat(pruned); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be pruned by tiered job retention", filepath.Base(pruned))
		}
	}
}
