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

func init() {
	extraCommands["backup-prune"] = cmdBackupPrune
	extraUsage = append(extraUsage, "  backup-prune [-apply] [-json] [-keep-hourly N] [-keep-daily N] [-keep-weekly N] [-keep-monthly N]  preview or apply backup retention policy (dry-run by default)")
}

// retentionPolicy defines how many backups are retained in each tier (OPS-018).
// When Hourly == 0 and Weekly == 0, planning preserves the historical count-based
// daily + monthly semantics. Enabling Hourly or Weekly activates calendar-bucket
// GFS retention across UTC hours, UTC calendar days, ISO weeks, and UTC months.
type retentionPolicy struct {
	Hourly  int `json:"hourly"`
	Daily   int `json:"daily"`
	Weekly  int `json:"weekly"`
	Monthly int `json:"monthly"`
}

// retentionItem describes one backup evaluated by planBackupRetention.
// Only structural metadata (file name, timestamp, size, status flags) is
// included; no member, balance, or network identifiers appear here.
type retentionItem struct {
	File          string    `json:"file"`
	Path          string    `json:"-"`
	Timestamp     time.Time `json:"timestamp"`
	Bytes         int64     `json:"bytes"`
	Encrypted     bool      `json:"encrypted"`
	ManifestValid bool      `json:"manifest_valid"`
	ManifestError string    `json:"manifest_error,omitempty"`
	BackupReason  string    `json:"backup_reason,omitempty"`
	Healthy       bool      `json:"healthy"`
	IsSymlink     bool      `json:"is_symlink,omitempty"`
	Action        string    `json:"action"` // "keep" or "prune"
	Reasons       []string  `json:"reasons,omitempty"`
}

// retentionPlan is the non-destructive output of planBackupRetention.
type retentionPlan struct {
	Dir               string          `json:"backup_dir"`
	EvaluatedAt       time.Time       `json:"evaluated_at"`
	Policy            retentionPolicy `json:"policy"`
	Mode              string          `json:"mode"` // "legacy-count" or "tiered-gfs"
	Items             []retentionItem `json:"items"`
	KeepCount         int             `json:"keep_count"`
	PruneCount        int             `json:"prune_count"`
	BytesKept         int64           `json:"bytes_kept"`
	BytesReclaimable  int64           `json:"bytes_reclaimable"`
	HealthyTotal      int             `json:"healthy_total"`
	HealthyKept       int             `json:"healthy_kept"`
	SafeguardPromoted bool            `json:"safeguard_promoted,omitempty"`
	Warnings          []string        `json:"warnings,omitempty"`
	StaleWorkDirs     []string        `json:"stale_work_dirs,omitempty"`
}

// planBackupRetention inspects dir at now and produces a deterministic keep/prune
// plan without modifying any file on disk (OPS-018).
func planBackupRetention(dir string, policy retentionPolicy, now time.Time) (*retentionPlan, error) {
	if policy.Hourly < 0 || policy.Daily < 0 || policy.Weekly < 0 || policy.Monthly < 0 {
		return nil, fmt.Errorf("retention counts must not be negative (hourly=%d daily=%d weekly=%d monthly=%d)",
			policy.Hourly, policy.Daily, policy.Weekly, policy.Monthly)
	}
	now = now.UTC()
	entries, err := listBackups(dir)
	if err != nil {
		return nil, err
	}

	mode := "legacy-count"
	if policy.Hourly > 0 || policy.Weekly > 0 {
		mode = "tiered-gfs"
	}
	plan := &retentionPlan{
		Dir:         dir,
		EvaluatedAt: now,
		Policy:      policy,
		Mode:        mode,
		Items:       make([]retentionItem, 0, len(entries)),
	}

	// Best-effort check for stale .circula-bk-* work directories in backup-dir.
	if dirEntries, derr := os.ReadDir(dir); derr == nil {
		for _, de := range dirEntries {
			if strings.HasPrefix(de.Name(), tempDirPrefix) {
				plan.StaleWorkDirs = append(plan.StaleWorkDirs, de.Name())
			}
		}
		sort.Strings(plan.StaleWorkDirs)
		for _, name := range plan.StaleWorkDirs {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("leftover backup work directory present: %s", name))
		}
	}

	// Classify each backup entry (newest first from listBackups).
	unprunableReasons := make([]string, len(entries))
	for i, e := range entries {
		name := filepath.Base(e.path)
		item := retentionItem{
			File:      name,
			Path:      e.path,
			Timestamp: e.at.UTC(),
			Encrypted: strings.HasSuffix(name, encryptedSuffix),
			Action:    "prune",
		}
		for idx, candidate := range []string{e.path, e.path + ".manifest.json", e.path + ".anchor.json"} {
			fi, serr := os.Lstat(candidate) // #nosec G703 -- operator-configured backup directory entry; Lstat does not follow symlinks.
			if serr != nil {
				if idx > 0 && errors.Is(serr, fs.ErrNotExist) {
					continue
				}
				if unprunableReasons[i] == "" {
					unprunableReasons[i] = "non-regular-unprunable"
				}
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: cannot inspect %s (%v); kept outside retention counts", name, filepath.Base(candidate), serr))
				continue
			}
			if idx == 0 {
				item.Bytes = fi.Size()
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				item.IsSymlink = true
				unprunableReasons[i] = "symlink-unprunable"
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: symlink %s cannot be pruned", name, filepath.Base(candidate)))
			} else if !fi.Mode().IsRegular() {
				if unprunableReasons[i] == "" {
					unprunableReasons[i] = "non-regular-unprunable"
				}
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: non-regular file %s cannot be pruned", name, filepath.Base(candidate)))
			}
		}
		mf, merr := readManifest(e.path + ".manifest.json")
		if merr == nil {
			item.ManifestValid = true
			item.BackupReason = mf.Reason
			item.Healthy = unprunableReasons[i] == "" && mf.Integrity == "ok" && mf.Ledger.Status == "ok"
		} else {
			item.ManifestError = merr.Error()
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: manifest unreadable or missing (%v)", name, merr))
		}
		plan.Items = append(plan.Items, item)
	}

	addKeep := func(idx int, reason string) {
		it := &plan.Items[idx]
		it.Action = "keep"
		for _, existing := range it.Reasons {
			if existing == reason {
				return
			}
		}
		it.Reasons = append(it.Reasons, reason)
	}

	// Symlink, non-regular, and future-dated entries are always kept and consume
	// zero tier slots so they neither displace valid backups nor block pruning (A3-F10, OPS-018).
	var pastIndices []int
	for i := range plan.Items {
		if unprunableReasons[i] != "" {
			addKeep(i, unprunableReasons[i])
			if plan.Items[i].Timestamp.After(now) {
				addKeep(i, "future-dated")
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: future-dated (%s > %s); kept outside retention counts",
					plan.Items[i].File, plan.Items[i].Timestamp.Format(time.RFC3339), now.Format(time.RFC3339)))
			}
			continue
		}
		if plan.Items[i].Timestamp.After(now) {
			addKeep(i, "future-dated")
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: future-dated (%s > %s); kept outside retention counts",
				plan.Items[i].File, plan.Items[i].Timestamp.Format(time.RFC3339), now.Format(time.RFC3339)))
			continue
		}
		pastIndices = append(pastIndices, i)
	}

	if mode == "legacy-count" {
		// Backward-compatible semantics: newest Daily past entries by count +
		// newest entry in each of the newest Monthly distinct UTC months.
		for rank, idx := range pastIndices {
			if rank < policy.Daily {
				addKeep(idx, "daily")
			}
		}
		months := map[string]bool{}
		for _, idx := range pastIndices {
			key := plan.Items[idx].Timestamp.Format("2006-01")
			if months[key] || len(months) >= policy.Monthly {
				continue
			}
			months[key] = true
			addKeep(idx, "monthly")
		}
	} else {
		// Tiered GFS mode: exclude pre-restore backups from displacing regular
		// hourly/daily/weekly/monthly slots. Preserve recent pre-restore backups
		// within the daily retention window; allow older ones to expire.
		hours := map[string]bool{}
		days := map[string]bool{}
		weeks := map[string]bool{}
		months := map[string]bool{}
		preRestoreWindow := time.Duration(policy.Daily) * 24 * time.Hour

		for _, idx := range pastIndices {
			it := &plan.Items[idx]
			if it.BackupReason == "pre-restore" {
				if policy.Daily > 0 && now.Sub(it.Timestamp) <= preRestoreWindow {
					addKeep(idx, "pre-restore-window")
				}
				continue
			}
			ts := it.Timestamp.UTC()
			if policy.Hourly > 0 {
				hk := ts.Format("2006-01-02T15")
				if !hours[hk] && len(hours) < policy.Hourly {
					hours[hk] = true
					addKeep(idx, "hourly")
				}
			}
			if policy.Daily > 0 {
				dk := ts.Format("2006-01-02")
				if !days[dk] && len(days) < policy.Daily {
					days[dk] = true
					addKeep(idx, "daily")
				}
			}
			if policy.Weekly > 0 {
				yr, wk := ts.ISOWeek()
				wkKey := fmt.Sprintf("%04d-W%02d", yr, wk)
				if !weeks[wkKey] && len(weeks) < policy.Weekly {
					weeks[wkKey] = true
					addKeep(idx, "weekly")
				}
			}
			if policy.Monthly > 0 {
				mk := ts.Format("2006-01")
				if !months[mk] && len(months) < policy.Monthly {
					months[mk] = true
					addKeep(idx, "monthly")
				}
			}
		}
	}

	// Last-healthy safeguard: if at least one non-pre-restore past backup passed
	// both integrity and ledger verification, never prune all healthy backups.
	newestHealthyPastIdx := -1
	keptHealthyPast := 0
	for _, idx := range pastIndices {
		it := &plan.Items[idx]
		if !it.Healthy || it.BackupReason == "pre-restore" {
			continue
		}
		if newestHealthyPastIdx == -1 {
			newestHealthyPastIdx = idx
		}
		if it.Action == "keep" {
			keptHealthyPast++
		}
	}
	if newestHealthyPastIdx >= 0 && keptHealthyPast == 0 {
		addKeep(newestHealthyPastIdx, "safeguard-last-healthy")
		plan.SafeguardPromoted = true
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: promoted to keep by last-healthy safeguard (no other kept backup passed integrity and ledger checks)",
			plan.Items[newestHealthyPastIdx].File))
	}

	// Tally summary counters and reclaimable bytes.
	for _, it := range plan.Items {
		isRegularHealthy := it.Healthy && it.BackupReason != "pre-restore"
		if isRegularHealthy {
			plan.HealthyTotal++
		}
		if it.Action == "keep" {
			plan.KeepCount++
			plan.BytesKept += it.Bytes
			if isRegularHealthy {
				plan.HealthyKept++
			}
		} else {
			plan.PruneCount++
			plan.BytesReclaimable += it.Bytes
		}
	}
	return plan, nil
}

// applyRetentionPlan executes a previously planned retention decision. It
// skips symlinks and non-regular files (checked via Lstat before any deletion),
// refuses paths outside dir and refuses to prune all healthy backups unless
// allowPruneLastHealthy is set, and securely overwrites plaintext .db backups
// before unlinking them.
func applyRetentionPlan(dir string, plan *retentionPlan, allowPruneLastHealthy bool) ([]string, error) {
	if plan == nil {
		return nil, errors.New("retention plan is nil")
	}
	if !allowPruneLastHealthy && plan.HealthyTotal > 0 && plan.HealthyKept == 0 {
		return nil, errors.New("refusing to prune the last healthy backup")
	}
	cleanDir := filepath.Clean(dir)
	var toPrune []retentionItem
	for _, it := range plan.Items {
		if it.Action != "prune" {
			continue
		}
		p := it.Path
		if p == "" {
			p = filepath.Join(cleanDir, it.File)
		}
		if filepath.Dir(filepath.Clean(p)) != cleanDir {
			return nil, fmt.Errorf("refusing to prune path outside backup directory: %s", it.File)
		}
		name := it.File
		if name == "" {
			name = filepath.Base(p)
		}
		skip := false
		for _, candidate := range []string{p, p + ".manifest.json", p + ".anchor.json"} {
			fi, err := os.Lstat(candidate) // #nosec G703 -- backup directory entry verified under cleanDir; Lstat does not follow symlinks.
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect %s before prune: %w", filepath.Base(candidate), err)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: skipping prune of symlink %s", name, filepath.Base(candidate)))
				skip = true
				break
			}
			if !fi.Mode().IsRegular() {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: skipping prune of non-regular file %s", name, filepath.Base(candidate)))
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		it.Path = p
		toPrune = append(toPrune, it)
	}

	var removed []string
	for _, it := range toPrune {
		if strings.HasSuffix(it.Path, encryptedSuffix) {
			_ = os.Remove(it.Path) // #nosec G703 -- verified regular non-symlink encrypted backup under cleanDir.
		} else {
			secureRemoveDB(it.Path)
		}
		_ = os.Remove(it.Path + ".manifest.json") // #nosec G703 -- verified regular non-symlink sidecar under cleanDir.
		_ = os.Remove(it.Path + ".anchor.json")   // #nosec G703 -- verified regular non-symlink sidecar under cleanDir.
		removed = append(removed, filepath.Base(it.Path))
	}
	return removed, nil
}

// pruneBackupsWithPolicyAt plans and executes retention at now (OPS-018).
func pruneBackupsWithPolicyAt(dir string, policy retentionPolicy, now time.Time) ([]string, error) {
	plan, err := planBackupRetention(dir, policy, now)
	if err != nil {
		return nil, err
	}
	return applyRetentionPlan(dir, plan, false)
}

type backupPruneJSONOutput struct {
	Applied bool     `json:"applied"`
	Removed []string `json:"removed,omitempty"`
	*retentionPlan
}

func cmdBackupPrune(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		apply       bool
		jsonOut     bool
		keepHourly  int
		keepDaily   int
		keepWeekly  int
		keepMonthly int
	)
	cfg, rest, code, done := resolveFlags("backup-prune", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&apply, "apply", false, "delete backups selected for pruning (default is dry-run preview)")
		fs.BoolVar(&jsonOut, "json", false, "emit the retention plan as JSON")
		fs.IntVar(&keepHourly, "keep-hourly", -1, "override backup-retain-hourly (0..8760)")
		fs.IntVar(&keepDaily, "keep-daily", -1, "override backup-retain-daily (1..10000)")
		fs.IntVar(&keepWeekly, "keep-weekly", -1, "override backup-retain-weekly (0..520)")
		fs.IntVar(&keepMonthly, "keep-monthly", -1, "override backup-retain-monthly (0..1200)")
	})
	if done {
		return code
	}
	if !noExtraArgs("backup-prune", rest, stderr) {
		return exitUsage
	}

	policy := retentionPolicy{
		Hourly:  cfg.BackupRetainHourly,
		Daily:   cfg.BackupRetainDaily,
		Weekly:  cfg.BackupRetainWeekly,
		Monthly: cfg.BackupRetainMonthly,
	}
	if keepHourly != -1 {
		if keepHourly < 0 || keepHourly > 8760 {
			fmt.Fprintln(stderr, "circula: backup-prune: -keep-hourly must be between 0 and 8760")
			return exitUsage
		}
		policy.Hourly = keepHourly
	}
	if keepDaily != -1 {
		if keepDaily < 1 || keepDaily > 10000 {
			fmt.Fprintln(stderr, "circula: backup-prune: -keep-daily must be between 1 and 10000")
			return exitUsage
		}
		policy.Daily = keepDaily
	}
	if keepWeekly != -1 {
		if keepWeekly < 0 || keepWeekly > 520 {
			fmt.Fprintln(stderr, "circula: backup-prune: -keep-weekly must be between 0 and 520")
			return exitUsage
		}
		policy.Weekly = keepWeekly
	}
	if keepMonthly != -1 {
		if keepMonthly < 0 || keepMonthly > 1200 {
			fmt.Fprintln(stderr, "circula: backup-prune: -keep-monthly must be between 0 and 1200")
			return exitUsage
		}
		policy.Monthly = keepMonthly
	}

	// Fail closed if an interrupted restore is present for the configured database.
	if err := checkInterruptedRestore(ctx, cfg.Database); err != nil {
		fmt.Fprintf(stderr, "circula: backup-prune refused: %v\n", err)
		return exitFailure
	}

	plan, err := planBackupRetention(cfg.BackupDir, policy, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup-prune: %v\n", err)
		return exitFailure
	}

	var removed []string
	if apply {
		removed, err = applyRetentionPlan(cfg.BackupDir, plan, false)
		if err != nil {
			fmt.Fprintf(stderr, "circula: backup-prune failed: %v\n", err)
			return exitFailure
		}
	}

	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(backupPruneJSONOutput{Applied: apply, Removed: removed, retentionPlan: plan}); err != nil {
			fmt.Fprintf(stderr, "circula: backup-prune: encode JSON: %v\n", err)
			return exitFailure
		}
		return exitOK
	}

	if apply {
		fmt.Fprintln(stdout, "mode: applied")
	} else {
		fmt.Fprintln(stdout, "mode: dry-run (no files deleted; re-run with -apply to prune)")
	}
	fmt.Fprintf(stdout, "backup directory: %s\n", plan.Dir)
	fmt.Fprintf(stdout, "policy: hourly=%d daily=%d weekly=%d monthly=%d (mode: %s)\n",
		plan.Policy.Hourly, plan.Policy.Daily, plan.Policy.Weekly, plan.Policy.Monthly, plan.Mode)
	fmt.Fprintf(stdout, "summary: keep=%d (%d bytes), prune=%d (%d bytes reclaimable), healthy=%d/%d\n",
		plan.KeepCount, plan.BytesKept, plan.PruneCount, plan.BytesReclaimable, plan.HealthyKept, plan.HealthyTotal)
	removedSet := make(map[string]bool, len(removed))
	for _, r := range removed {
		removedSet[r] = true
	}
	for _, it := range plan.Items {
		if it.Action == "keep" {
			fmt.Fprintf(stdout, "KEEP  %s  %s  %dB  [%s]\n",
				it.File, it.Timestamp.Format(time.RFC3339), it.Bytes, strings.Join(it.Reasons, ","))
		} else {
			verb := "PRUNE"
			if apply {
				if removedSet[it.File] {
					verb = "REMOVED"
				} else {
					verb = "SKIPPED"
				}
			}
			fmt.Fprintf(stdout, "%s %s  %s  %dB\n",
				verb, it.File, it.Timestamp.Format(time.RFC3339), it.Bytes)
		}
	}
	for _, w := range plan.Warnings {
		fmt.Fprintf(stdout, "WARNING %s\n", w)
	}
	return exitOK
}
