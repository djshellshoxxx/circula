//go:build windows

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

// These controls require actual file symlinks. An unavailable fixture is a
// failure; the original cross-platform test's Windows skip remains unchanged.
// Junctions and other reparse-point types are outside these controls.
func TestRetentionWindowsRefusesRealSymlinks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		exists bool
	}{
		{"real_regular_target", true},
		{"dangling_target", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			db := seedDatabase(t, root)
			dir := filepath.Join(root, "backups")
			if err := ensurePrivateDir(dir); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
			anchor := RollbackAnchorPath(dir)
			older := retentionWriteVerifiedPlainFixture(t, db, dir, now.Add(-48*time.Hour), anchor)
			keeper := retentionWriteVerifiedPlainFixture(t, db, dir, now.Add(-time.Hour), anchor)
			if _, err := LoadRollbackAnchor(anchor, nil); err != nil {
				t.Fatalf("fixture rollback anchor must be valid: %v", err)
			}
			cfg := testConfigFor(db)
			report := verifyOneBackupAt(context.Background(), keeper, cfg, backupVerifyOpts{
				Deep: true, AllowUnsigned: true, skipStalenessCheck: true,
			}, now)
			if !report.OK || !report.DeepVerified || report.DeepLedger == nil ||
				report.DeepLedger.Status != "ok" || report.DeepLedger.PlatformAudit != "ok" {
				t.Fatalf("keeper must independently pass deep verification: %+v", report)
			}

			// Prove that this fixture passes the legacy applier's actual keeper
			// admission before replacing its regular prune candidate with a link.
			regularPlan, err := planBackupRetention(dir, retentionPolicy{Daily: 1}, now)
			if err != nil {
				t.Fatal(err)
			}
			if regularPlan.KeepCount != 1 || regularPlan.PruneCount != 1 {
				t.Fatalf("regular fixture must select one keeper and one prune: %+v", regularPlan)
			}
			var regularPrune []retentionItem
			for _, item := range regularPlan.Items {
				if item.Action == "prune" {
					if item.Path != older || item.File != filepath.Base(older) {
						t.Fatalf("unexpected regular prune candidate: %+v", item)
					}
					regularPrune = append(regularPrune, item)
				}
			}
			if len(regularPrune) != 1 {
				t.Fatalf("regular fixture must identify the older prune candidate: %+v", regularPrune)
			}
			if err := requireCurrentRetentionKeeper(context.Background(), dir, regularPlan, regularPrune, nil); err != nil {
				t.Fatalf("regular fixture must pass current keeper admission: %v", err)
			}

			target := filepath.Join(t.TempDir(), "victim.db")
			victimBytes := []byte("synthetic Windows retention symlink target\x00\xff")
			if tc.exists {
				if err := os.WriteFile(target, victimBytes, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Remove(older); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, older); err != nil {
				t.Fatalf("real Windows file symlink fixture is required: %v", err)
			}
			linkInfo, err := os.Lstat(older)
			if err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("fixture is not an observable file symlink: %v", err)
			}
			// Resolve Windows' lazily loaded file identity before application,
			// so replacement cannot become the recorded original identity.
			confirmedInfo, err := os.Lstat(older)
			if err != nil || confirmedInfo.Mode()&os.ModeSymlink == 0 || !os.SameFile(linkInfo, confirmedInfo) {
				t.Fatalf("fixture symlink identity must be available before application: %v", err)
			}
			linkTarget, err := os.Readlink(older)
			if err != nil || linkTarget != target {
				t.Fatalf("symlink target=%q err=%v, want %q", linkTarget, err, target)
			}
			requireTarget := func() {
				t.Helper()
				if !tc.exists {
					if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("dangling target must remain absent: %v", err)
					}
					if _, err := os.Stat(older); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("symlink must remain dangling: %v", err)
					}
					return
				}
				victimInfo, err := os.Lstat(target)
				if err != nil || !victimInfo.Mode().IsRegular() {
					t.Fatalf("victim must be a regular file: %v", err)
				}
				followedInfo, err := os.Stat(older)
				if err != nil || !os.SameFile(victimInfo, followedInfo) {
					t.Fatalf("symlink must resolve to the victim: %v", err)
				}
				for _, path := range []string{target, older} {
					got, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(got, victimBytes) {
						t.Fatalf("victim bytes changed through %s: %v", filepath.Base(path), err)
					}
				}
			}
			requireTarget()

			plan, err := planBackupRetention(dir, retentionPolicy{Daily: 1}, now)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Items) != 2 || plan.KeepCount != 1 || plan.PruneCount != 1 ||
				plan.HealthyTotal != 1 || plan.HealthyKept != 1 {
				t.Fatalf("link fixture must select one healthy keeper and one prune: %+v", plan)
			}
			for _, item := range plan.Items {
				switch item.Path {
				case older:
					if item.File != filepath.Base(older) || item.Action != "prune" || !item.IsSymlink || item.Healthy {
						t.Fatalf("actual planner must select the symlink for prune: %+v", item)
					}
				case keeper:
					if item.File != filepath.Base(keeper) || item.Action != "keep" || !item.Healthy || item.IsSymlink {
						t.Fatalf("actual planner must retain the verified keeper: %+v", item)
					}
				default:
					t.Fatalf("unexpected planned path: %+v", item)
				}
			}
			before := make(map[string][]byte)
			for _, path := range []string{keeper, keeper + ".manifest.json", anchor, older + ".manifest.json"} {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				before[path] = data
			}

			removed, err := applyRetentionPlan(dir, plan, false)
			wantError := "refusing to prune symlink " + filepath.Base(older)
			if err == nil || err.Error() != wantError || len(removed) != 0 {
				t.Errorf("applier must refuse the selected symlink before deletion: removed=%v err=%v, want %q", removed, err, wantError)
			}
			afterInfo, err := os.Lstat(older)
			if err != nil || afterInfo.Mode()&os.ModeSymlink == 0 || !os.SameFile(linkInfo, afterInfo) {
				t.Errorf("refused symlink identity changed: %v", err)
			}
			if got, err := os.Readlink(older); err != nil || got != linkTarget {
				t.Errorf("refused symlink target changed: got=%q err=%v", got, err)
			}
			requireTarget()
			for path, want := range before {
				if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
					t.Errorf("refusal removed or changed %s: %v", filepath.Base(path), err)
				}
			}
		})
	}
}
