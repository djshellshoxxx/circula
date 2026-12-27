package main

import (
	"bytes"
	"context"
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

// retentionWriteVerifiedPlainFixture replaces only one test-owned payload and
// manifest with a genuine migrated SQLite snapshot. Planner-only fixtures stay
// deliberately structural; tests that actually delete need a recoverable keeper.
func retentionWriteVerifiedPlainFixture(t *testing.T, db, dir string, at time.Time, anchor string) string {
	t.Helper()
	path := filepath.Join(dir, backupFileName(at))
	for _, p := range []string{path, path + ".manifest.json"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	cfg := testConfigFor(db)
	cfg.BackupDir = dir
	mf, got, err := backupToWithAnchorAt(context.Background(), cfg, dir, "scheduled", nil, anchor, at)
	if err != nil {
		t.Fatalf("create real retention fixture: %v", err)
	}
	if got != path {
		t.Fatalf("fixture path=%s, want %s", got, path)
	}
	if err := verifyBackupFile(path, mf); err != nil {
		t.Fatalf("real fixture payload: %v", err)
	}
	return path
}

// retentionPlainFixtureTemplate creates one verified SQLite payload for count
// tests with many archive names. Each unsigned fixture copy retains the genuine
// payload checksum/schema/ledger summary and receives only its own name/time.
func retentionPlainFixtureTemplate(t *testing.T) ([]byte, Manifest, string) {
	t.Helper()
	db := fastSeedVerifyDB(t, t.TempDir())
	cfg := testConfigFor(db)
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	mf, path, err := backupToWithAnchorAt(context.Background(), cfg, cfg.BackupDir, "scheduled", nil, "", at)
	if err != nil {
		t.Fatal(err)
	}
	rep := verifyOneBackupAt(context.Background(), path, cfg, backupVerifyOpts{
		Deep: true, AllowUnsigned: true, skipStalenessCheck: true,
	}, at)
	if !rep.OK || !rep.DeepVerified {
		t.Fatalf("template must be genuinely recoverable: %+v", rep)
	}
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return payload, *mf, db
}

func retentionWritePlainFixtureCopy(t *testing.T, dir, name string, at time.Time, payload []byte, template Manifest) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	template.File = name
	template.CreatedAt = at.UTC()
	if err := writeManifest(path+".manifest.json", &template); err != nil {
		t.Fatal(err)
	}
	if err := verifyBackupFile(path, &template); err != nil {
		t.Fatalf("copied fixture checksum/size mismatch: %v", err)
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
	dir := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.db")
	if err := os.WriteFile(victim, []byte("must survive"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	_ = writeRetentionFixtureBackup(t, dir, now.Add(-1*time.Hour), false, false, healthyRetentionManifest("scheduled"))
	linkName := backupFileName(now.Add(-48 * time.Hour))
	linkPath := filepath.Join(dir, linkName)
	if err := os.Symlink(victim, linkPath); err != nil {
		t.Fatal(err)
	}

	plan, err := planBackupRetention(dir, retentionPolicy{Daily: 1, Monthly: 0}, now)
	if err != nil {
		t.Fatalf("planBackupRetention: %v", err)
	}
	if _, err := applyRetentionPlan(dir, plan, false); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("applyRetentionPlan did not refuse symlink: %v", err)
	}
	if got, err := os.ReadFile(victim); err != nil || string(got) != "must survive" {
		t.Fatalf("victim changed: %q %v", got, err)
	}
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
	// Build real snapshots oldest first so the valid rollback anchor advances
	// monotonically to the kept newest archive. All original CLI assertions stay.
	anchorPath := RollbackAnchorPath(bkDir)
	p3 := retentionWriteVerifiedPlainFixture(t, db, bkDir, t3, anchorPath)
	p2 := retentionWriteVerifiedPlainFixture(t, db, bkDir, t2, anchorPath)
	p1 := retentionWriteVerifiedPlainFixture(t, db, bkDir, t1, anchorPath)
	// Also retain the valid rollback anchor and a stale work dir warning.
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
