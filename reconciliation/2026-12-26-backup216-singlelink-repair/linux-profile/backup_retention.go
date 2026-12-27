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
	for _, e := range entries {
		name := filepath.Base(e.path)
		item := retentionItem{
			File:      name,
			Path:      e.path,
			Timestamp: e.at.UTC(),
			Encrypted: strings.HasSuffix(name, encryptedSuffix),
			Action:    "prune",
		}
		fi, serr := os.Lstat(e.path) // #nosec G703 -- operator-configured backup directory entry; Lstat does not follow symlinks.
		if serr == nil {
			item.Bytes = fi.Size()
			if fi.Mode()&os.ModeSymlink != 0 {
				item.IsSymlink = true
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s: symlink backup entry cannot be pruned", name))
			}
		}
		mf, merr := readManifest(e.path + ".manifest.json")
		if merr == nil {
			item.ManifestValid = true
			item.BackupReason = mf.Reason
			item.Healthy = !item.IsSymlink && mf.Integrity == "ok" && mf.Ledger.Status == "ok"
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

	// Future-dated entries are always kept and consume zero tier slots (A3-F10, OPS-018).
	var pastIndices []int
	for i := range plan.Items {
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
// refuses symlinks (checked via Lstat before any deletion), refuses to prune
// all healthy backups unless allowPruneLastHealthy is set, and securely
// overwrites plaintext .db backups before unlinking them.
func applyRetentionPlan(dir string, plan *retentionPlan, allowPruneLastHealthy bool) ([]string, error) {
	return applyRetentionPlanWithConfig(context.Background(), dir, plan, allowPruneLastHealthy, nil)
}

// applyRetentionPlanWithConfig uses current recoverability, not historical
// manifest flags, before deletion when allowPruneLastHealthy is false. The true
// value retains the existing explicit internal override; production uses false.
// A nil cfg is the legacy helper
// contract: only unsigned plaintext keepers can be verified without key context.
// Production callers always provide their resolved configuration.
func applyRetentionPlanWithConfig(ctx context.Context, dir string, plan *retentionPlan, allowPruneLastHealthy bool, cfg *Config) ([]string, error) {
	if plan == nil {
		return nil, errors.New("retention plan is nil")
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
		p = filepath.Clean(p)
		if filepath.Dir(p) != cleanDir || filepath.Base(p) != it.File {
			return nil, fmt.Errorf("refusing to prune path outside backup directory: %s", it.File)
		}
		it.Path = p
		for _, candidate := range retentionPruneArtifacts(it) {
			fi, err := os.Lstat(candidate) // #nosec G703 -- backup directory entry verified under cleanDir; Lstat does not follow symlinks.
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect %s before prune: %w", filepath.Base(candidate), err)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("refusing to prune symlink %s", filepath.Base(candidate))
			}
			if !fi.Mode().IsRegular() {
				return nil, fmt.Errorf("refusing to prune non-regular file %s", filepath.Base(candidate))
			}
		}
		it.Path = p
		toPrune = append(toPrune, it)
	}

	if len(toPrune) == 0 {
		return nil, nil
	}
	if !allowPruneLastHealthy && plan.HealthyTotal > 0 && plan.HealthyKept == 0 {
		return nil, errors.New("refusing to prune the last healthy backup")
	}
	if !allowPruneLastHealthy {
		if err := requireCurrentRetentionKeeper(ctx, cleanDir, plan, toPrune, cfg); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return removeRetentionItems(toPrune, removeRetentionArtifact)
}

// removeRetentionItems receives only entries admitted by the preflight and
// current-keeper checks above. A partial failure is not a completed removal.
func removeRetentionItems(items []retentionItem, remove func(string, bool) error) ([]string, error) {
	var removed []string
	for _, it := range items {
		encrypted := strings.HasSuffix(it.Path, encryptedSuffix)
		type artifact struct {
			path string
			wipe bool
		}
		artifacts := []artifact{}
		if !encrypted {
			artifacts = append(artifacts, artifact{it.Path + "-wal", true}, artifact{it.Path + "-shm", true})
		}
		artifacts = append(artifacts, artifact{it.Path, !encrypted}, artifact{it.Path + ".manifest.json", false}, artifact{it.Path + ".anchor.json", false})
		for _, artifact := range artifacts {
			if err := remove(artifact.path, artifact.wipe); err != nil {
				return removed, retentionArtifactRemovalError(artifact.path, err)
			}
		}
		removed = append(removed, filepath.Base(it.Path))
	}
	return removed, nil
}

func removeRetentionArtifact(path string, wipe bool) error {
	return removeRetentionArtifactUsing(path, wipe, os.Remove, zeroFile)
}

// Overwriting remains best effort, as in secureRemove. The checked operation
// here is unlinking; this does not promise physical erasure or a filesystem
// transaction. The existing private-directory and non-hostile-parent bounds apply.
func removeRetentionArtifactUsing(path string, wipe bool, remove func(string) error, overwrite func(string, os.FileInfo)) error {
	fi, err := os.Lstat(path) // #nosec G703 -- retention entry admitted under the configured private backup directory; Lstat does not follow symlinks.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return retentionArtifactRemovalError(path, err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("refusing to remove non-regular retention artifact %s", filepath.Base(path))
	}
	if wipe && confirmedSingleLink(path, fi) {
		overwrite(path, fi)
	}
	if err := remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return retentionArtifactRemovalError(path, err)
	}
	return nil
}

type retentionArtifactRemovalFailure struct {
	file  string
	cause error
}

func (e *retentionArtifactRemovalFailure) Error() string {
	return fmt.Sprintf("remove retention artifact %s: %v", e.file, e.cause)
}

func (e *retentionArtifactRemovalFailure) Unwrap() error { return e.cause }

// Preserve errno matching without exposing the configured parent directory.
// An already contextualized error does not acquire a duplicate filename prefix.
func retentionArtifactRemovalError(path string, err error) error {
	var reported *retentionArtifactRemovalFailure
	if errors.As(err, &reported) {
		return reported
	}
	var pathErr *fs.PathError
	for errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return &retentionArtifactRemovalFailure{file: filepath.Base(path), cause: err}
}

// retentionPruneArtifacts mirrors every path the deletion loop can remove.
func retentionPruneArtifacts(it retentionItem) []string {
	paths := []string{it.Path, it.Path + ".manifest.json", it.Path + ".anchor.json"}
	if !strings.HasSuffix(it.Path, encryptedSuffix) {
		paths = append(paths, it.Path+"-wal", it.Path+"-shm")
	}
	return paths
}

type retentionArtifactProof struct {
	path string
	info os.FileInfo
	hash string
	size int64
}

func captureRetentionArtifact(path string, required bool) (retentionArtifactProof, error) {
	proof := retentionArtifactProof{path: path}
	fi, err := os.Lstat(path) // #nosec G703 -- artifact under the constrained backup directory.
	if errors.Is(err, fs.ErrNotExist) && !required {
		return proof, nil
	}
	if err != nil {
		return proof, err
	}
	if !fi.Mode().IsRegular() {
		return proof, errors.New("retained backup artifact is not a regular file")
	}
	proof.info = fi
	proof.hash, proof.size, err = fileSHA256(path)
	return proof, err
}

// checkCurrentRetentionKeeper rechecks the selected keeper and rollback context
// immediately before the destructive loop. It does not reserve paths against a
// hostile concurrent writer; the existing private-directory precondition remains.
func checkCurrentRetentionKeeper(ctx context.Context, proof []retentionArtifactProof, toPrune []retentionItem) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, target := range proof {
		fi, err := os.Lstat(target.path) // #nosec G703 -- captured artifact under backup directory.
		if target.info == nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return errors.New("retained backup verification context changed")
			}
			continue
		}
		if err != nil || !fi.Mode().IsRegular() || !os.SameFile(fi, target.info) {
			return errors.New("retained backup verification context changed")
		}
		sum, size, err := fileSHA256(target.path)
		if err != nil || sum != target.hash || size != target.size {
			return errors.New("retained backup verification context changed")
		}
	}
	// Reject both path collisions and observable inode aliases. This includes
	// plaintext WAL/SHM files secureRemoveDB overwrites, and rollback anchors.
	for _, it := range toPrune {
		for _, path := range retentionPruneArtifacts(it) {
			fi, err := os.Lstat(path) // #nosec G703 -- preflighted artifact under backup directory.
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return errors.New("prune artifact changed during verification")
			}
			if err == nil && !fi.Mode().IsRegular() {
				return errors.New("prune artifact changed during verification")
			}
			for _, target := range proof {
				if path == target.path || (err == nil && target.info != nil && os.SameFile(fi, target.info)) {
					return errors.New("retained backup or verification context overlaps a prune artifact")
				}
			}
		}
	}
	return ctx.Err()
}

func requireCurrentRetentionKeeper(ctx context.Context, dir string, plan *retentionPlan, toPrune []retentionItem, cfg *Config) error {
	if cfg != nil && filepath.Clean(cfg.BackupDir) != dir {
		return errors.New("retention configuration does not match backup directory")
	}
	legacy := cfg == nil
	if legacy {
		// Legacy helpers have no authority to infer keys or policy for a mixed
		// authenticated/encrypted archive set, including files selected to prune.
		for _, it := range plan.Items {
			p := it.Path
			if p == "" {
				p = filepath.Join(dir, it.File)
			}
			p = filepath.Clean(p)
			if filepath.Dir(p) != dir || filepath.Base(p) != it.File {
				continue
			}
			fi, err := os.Lstat(p) // #nosec G703 -- constrained archive-set entry; no symlink following.
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			m, err := readManifest(p + ".manifest.json")
			if err != nil || m.Encrypted || m.HMAC != "" || m.HMACVersion != 0 ||
				strings.HasSuffix(p, encryptedSuffix) || isEncryptedBackup(p) {
				return errors.New("retention requires configuration for encrypted, signed, or unreadable archive metadata")
			}
		}
		cfg = &Config{BackupDir: dir, BackupAllowPlaintextSynthetic: true}
	}
	if cfg.BackupRequireEncryption && len(cfg.BackupEncryptionKey) == 0 {
		return errors.New("retention requires the configured backup encryption key")
	}
	now := plan.EvaluatedAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	entries, err := listBackups(dir)
	if err != nil {
		return fmt.Errorf("inspect current retention keepers: %w", err)
	}
	pastFiles := map[string]bool{}
	for _, entry := range entries {
		if !entry.at.After(now) {
			pastFiles[filepath.Base(entry.path)] = true
		}
	}
	for _, it := range plan.Items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if it.Action != "keep" || it.Timestamp.After(now) || it.BackupReason == "pre-restore" || !pastFiles[it.File] {
			continue
		}
		p := it.Path
		if p == "" {
			p = filepath.Join(dir, it.File)
		}
		p = filepath.Clean(p)
		if filepath.Dir(p) != dir || filepath.Base(p) != it.File {
			continue
		}
		var proof []retentionArtifactProof
		valid := true
		for i, path := range []string{p, p + ".manifest.json", p + ".anchor.json", RollbackAnchorPath(dir)} {
			artifact, err := captureRetentionArtifact(path, i < 2)
			if err != nil {
				valid = false
				break
			}
			proof = append(proof, artifact)
		}
		if !valid {
			continue
		}
		m, err := readManifest(p + ".manifest.json")
		if err != nil || m.File != filepath.Base(p) || m.Reason == "pre-restore" || m.CreatedAt.IsZero() || m.CreatedAt.After(now) ||
			m.Integrity != "ok" || m.Ledger.Status != "ok" ||
			proof[0].hash != m.SHA256 || proof[0].size != m.Bytes {
			continue
		}
		if legacy && (m.Encrypted || m.HMAC != "" || m.HMACVersion != 0 || isEncryptedBackup(p)) {
			continue // no decryption/signing context can be inferred by the legacy helper
		}
		if len(cfg.BackupKey) > 0 {
			if authenticated, err := checkManifestAuth(m, cfg.BackupKey); err != nil || !authenticated {
				continue
			}
		} else if m.HMAC != "" || m.HMACVersion != 0 {
			continue // an unsigned-synthetic allowance cannot authenticate an existing signature
		}
		allowUnsigned := cfg.BackupAllowPlaintextSynthetic && !cfg.BackupRequireEncryption &&
			len(cfg.BackupKey) == 0 && len(cfg.BackupEncryptionKey) == 0
		opts := backupVerifyOpts{Deep: true, skipStalenessCheck: true, AllowUnsigned: allowUnsigned}
		verified := verifyOneBackupAt(ctx, p, cfg, opts, now)
		if !verified.OK || !verified.DeepVerified || verified.DeepLedger == nil ||
			verified.DeepLedger.Status != "ok" || verified.DeepLedger.PlatformAudit != "ok" {
			continue
		}
		// Re-evaluate authentication and rollback admission after potentially long
		// deep verification. The artifact proof below binds the same bytes and
		// optional-anchor state to the deep result and the destructive boundary.
		opts.Deep = false
		if fresh := verifyOneBackupAt(ctx, p, cfg, opts, now); !fresh.OK {
			continue
		}
		if err := checkCurrentRetentionKeeper(ctx, proof, toPrune); err == nil {
			return nil
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("refusing to prune without a currently verified recoverable retained backup")
}

// pruneBackupsWithPolicyAt is retained for legacy callers without key context.
func pruneBackupsWithPolicyAt(dir string, policy retentionPolicy, now time.Time) ([]string, error) {
	plan, err := planBackupRetention(dir, policy, now)
	if err != nil {
		return nil, err
	}
	return applyRetentionPlan(dir, plan, false)
}

// pruneBackupsWithPolicyAtConfig carries the production verification policy to
// the pre-deletion safety gate without changing retention tier selection.
func pruneBackupsWithPolicyAtConfig(ctx context.Context, cfg *Config, policy retentionPolicy, now time.Time) ([]string, error) {
	if cfg == nil {
		return nil, errors.New("retention configuration is required")
	}
	plan, err := planBackupRetention(cfg.BackupDir, policy, now)
	if err != nil {
		return nil, err
	}
	return applyRetentionPlanWithConfig(ctx, cfg.BackupDir, plan, false, cfg)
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
		removed, err = applyRetentionPlanWithConfig(ctx, cfg.BackupDir, plan, false, cfg)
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
	for _, it := range plan.Items {
		if it.Action == "keep" {
			fmt.Fprintf(stdout, "KEEP  %s  %s  %dB  [%s]\n",
				it.File, it.Timestamp.Format(time.RFC3339), it.Bytes, strings.Join(it.Reasons, ","))
		} else {
			verb := "PRUNE"
			if apply {
				verb = "REMOVED"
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
