package main

import (
	"bytes"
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
	extraCommands["recovery-check"] = cmdRecoveryCheck
	extraUsage = append(extraUsage, "  recovery-check [-cleanup-stale-work] [-json]  inspect database and backup-dir for interrupted restore/backup artifacts (read-only by default)")
}

type recoveryFinding struct {
	Severity string `json:"severity"` // "error" or "warning"
	Category string `json:"category"` // interrupted_restore, pre_restore_swap, orphan_staging, unaccounted_log, stale_work_dir, incomplete_backup, orphan_manifest, rollback_anchor
	Path     string `json:"path,omitempty"`
	Message  string `json:"message"`
}

type restoreMarkerReport struct {
	Present bool           `json:"present"`
	Valid   bool           `json:"valid,omitempty"`
	Corrupt bool           `json:"corrupt,omitempty"`
	Error   string         `json:"error,omitempty"`
	Marker  *restoreMarker `json:"marker,omitempty"`
}

type workDirReport struct {
	Dir     string    `json:"dir"`
	Parent  string    `json:"parent"`
	ModTime time.Time `json:"mod_time"`
	AgeSec  int64     `json:"age_seconds"`
	Stale   bool      `json:"stale"`
	Active  bool      `json:"active_lease"`
	Symlink bool      `json:"is_symlink,omitempty"`
	Swept   bool      `json:"swept,omitempty"`
	Note    string    `json:"note,omitempty"`
}

type rollbackAnchorReport struct {
	Path      string `json:"path"`
	Present   bool   `json:"present"`
	Valid     bool   `json:"valid"`
	Signed    bool   `json:"signed,omitempty"`
	BackupSeq int64  `json:"backup_seq,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	Error     string `json:"error,omitempty"`
}

type recoveryReport struct {
	Database            string                `json:"database"`
	BackupDir           string                `json:"backup_dir"`
	CheckedAt           time.Time             `json:"checked_at"`
	Clean               bool                  `json:"clean"`
	InterruptedRestore  bool                  `json:"interrupted_restore"`
	DatabaseExists      bool                  `json:"database_exists"`
	RestoreMarker       restoreMarkerReport   `json:"restore_marker"`
	PreRestoreSwapFiles []string              `json:"pre_restore_swap_files,omitempty"`
	OrphanStagingFiles  []string              `json:"orphan_staging_files,omitempty"`
	UnaccountedLog      string                `json:"unaccounted_log,omitempty"`
	WorkDirs            []workDirReport       `json:"work_dirs,omitempty"`
	IncompleteBackups   []string              `json:"incomplete_backups,omitempty"`
	OrphanManifests     []string              `json:"orphan_manifests,omitempty"`
	RollbackAnchor      *rollbackAnchorReport `json:"rollback_anchor,omitempty"`
	SweptWorkDirs       []string              `json:"swept_work_dirs,omitempty"`
	Findings            []recoveryFinding     `json:"findings,omitempty"`
	NextSteps           []string              `json:"next_steps,omitempty"`
}

// parseRestoreMarkerFile reads and validates the JSON contents of an existing
// .restore-in-progress marker file without mutating it.
func parseRestoreMarkerFile(path string) (*restoreMarker, error) {
	b, err := readBoundedRegularFile(path, 64*1024)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, errors.New("restore marker file is empty")
	}
	var m restoreMarker
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("restore marker JSON is corrupt: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("restore marker has trailing content")
	}
	if m.Version != 1 || m.Database == "" {
		return nil, fmt.Errorf("restore marker has invalid version (%d) or empty database field", m.Version)
	}
	return &m, nil
}

// inspectRecoveryStateAt checks the database directory and backup-dir for
// interrupted restore or backup artifacts (OPS-018, OPS-020). It NEVER removes
// .restore-in-progress or .pre-restore-swap* files. Only when cleanupStaleWork
// is true AND no interrupted restore is present does it sweep stale unleased
// .circula-bk-* work directories inside private parent directories.
func inspectRecoveryStateAt(_ context.Context, cfg *Config, cleanupStaleWork bool, now time.Time) recoveryReport {
	now = now.UTC()
	rep := recoveryReport{
		Database:  cfg.Database,
		BackupDir: cfg.BackupDir,
		CheckedAt: now,
	}
	addFinding := func(sev, cat, path, msg string) {
		rep.Findings = append(rep.Findings, recoveryFinding{
			Severity: sev,
			Category: cat,
			Path:     path,
			Message:  msg,
		})
	}

	// 1. Interrupted restore marker (<database>.restore-in-progress).
	markerPath := cfg.Database + restoreMarkerSuffix
	if _, err := os.Lstat(markerPath); err == nil { // #nosec G703 -- fixed restore marker suffix beside configured database.
		rep.InterruptedRestore = true
		rep.RestoreMarker.Present = true
		if m, perr := parseRestoreMarkerFile(markerPath); perr == nil {
			rep.RestoreMarker.Valid = true
			rep.RestoreMarker.Marker = m
			addFinding("error", "interrupted_restore", filepath.Base(markerPath),
				fmt.Sprintf("interrupted restore marker present (database=%s, had_database=%t); keep serve stopped and preserve all recovery files", m.Database, m.HadDatabase))
		} else {
			rep.RestoreMarker.Corrupt = true
			rep.RestoreMarker.Error = perr.Error()
			addFinding("error", "interrupted_restore", filepath.Base(markerPath),
				fmt.Sprintf("corrupt or empty interrupted restore marker present (%v); startup remains blocked until manually recovered", perr))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		rep.InterruptedRestore = true
		addFinding("error", "interrupted_restore", filepath.Base(markerPath), fmt.Sprintf("cannot inspect restore marker: %v", err))
	}

	// 2. Saved prior database files (<database>.pre-restore-swap*).
	for _, suffix := range restoreSidecars {
		p := cfg.Database + ".pre-restore-swap" + suffix
		if _, err := os.Lstat(p); err == nil { // #nosec G703 -- fixed pre-restore-swap sidecar names.
			rep.InterruptedRestore = true
			rep.PreRestoreSwapFiles = append(rep.PreRestoreSwapFiles, filepath.Base(p))
			addFinding("error", "pre_restore_swap", filepath.Base(p),
				"saved pre-restore database file present; keep serve stopped and preserve until recovery is verified")
		} else if !errors.Is(err, fs.ErrNotExist) {
			rep.InterruptedRestore = true
			addFinding("error", "pre_restore_swap", filepath.Base(p), fmt.Sprintf("cannot inspect %s: %v", filepath.Base(p), err))
		}
	}

	// 3. Orphan staging files (<database>.restore-partial*).
	for _, suffix := range restoreSidecars {
		p := cfg.Database + ".restore-partial" + suffix
		if _, err := os.Lstat(p); err == nil { // #nosec G703 -- fixed restore-partial sidecar names.
			rep.OrphanStagingFiles = append(rep.OrphanStagingFiles, filepath.Base(p))
			addFinding("error", "orphan_staging", filepath.Base(p),
				"orphan restore staging file present; preserve as evidence if a restore was interrupted, or inspect before removal")
		} else if !errors.Is(err, fs.ErrNotExist) {
			addFinding("error", "orphan_staging", filepath.Base(p), fmt.Sprintf("cannot inspect %s: %v", filepath.Base(p), err))
		}
	}

	// 4. Database existence & unaccounted -wal/-journal when target DB is missing.
	if _, err := os.Lstat(cfg.Database); err == nil { // #nosec G703 -- configured database path.
		rep.DatabaseExists = true
	} else if errors.Is(err, fs.ErrNotExist) {
		rep.DatabaseExists = false
		stray, lerr := pendingLog(cfg.Database)
		if lerr != nil {
			addFinding("error", "unaccounted_log", filepath.Base(cfg.Database), lerr.Error())
		} else if stray != "" {
			rep.UnaccountedLog = filepath.Base(stray)
			addFinding("error", "unaccounted_log", filepath.Base(stray),
				fmt.Sprintf("%s exists while %s is missing; SQLite would replay it into a restored database", filepath.Base(stray), filepath.Base(cfg.Database)))
		}
	} else {
		addFinding("error", "interrupted_restore", filepath.Base(cfg.Database), fmt.Sprintf("cannot stat database: %v", err))
	}

	// 5. Inspect .circula-bk-* work directories in backup-dir and database dir (deduplicated).
	scanDirs := []string{}
	seenDirs := map[string]bool{}
	for _, d := range []string{cfg.BackupDir, filepath.Dir(cfg.Database)} {
		if d == "" {
			continue
		}
		norm := normalizeAnchorPath(d)
		if !seenDirs[norm] {
			seenDirs[norm] = true
			scanDirs = append(scanDirs, d)
		}
	}

	for _, parent := range scanDirs {
		parentFI, perr := os.Stat(parent) // #nosec G703 -- operator-configured database or backup directory.
		if errors.Is(perr, fs.ErrNotExist) {
			continue
		}
		if perr != nil || !parentFI.IsDir() {
			continue
		}
		ents, rerr := os.ReadDir(parent)
		if rerr != nil {
			continue
		}
		sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
		for _, de := range ents {
			if !strings.HasPrefix(de.Name(), tempDirPrefix) {
				continue
			}
			full := filepath.Join(parent, de.Name())
			lfi, lerr := os.Lstat(full) // #nosec G703 -- work directory inside operator-configured directory; Lstat does not follow symlinks.
			if lerr != nil {
				continue
			}
			modTime := lfi.ModTime().UTC()
			age := now.Sub(modTime)
			wr := workDirReport{
				Dir:     de.Name(),
				Parent:  parent,
				ModTime: modTime,
				AgeSec:  int64(age.Seconds()),
				Stale:   age > time.Hour,
			}
			if lfi.Mode()&os.ModeSymlink != 0 {
				wr.Symlink = true
				wr.Note = "symlink work entry; will never be swept"
				rep.WorkDirs = append(rep.WorkDirs, wr)
				addFinding("error", "stale_work_dir", de.Name(), "symlink planted at backup work directory name; inspect manually")
				continue
			}
			if !lfi.IsDir() {
				wr.Note = "non-directory entry with backup work prefix"
				rep.WorkDirs = append(rep.WorkDirs, wr)
				addFinding("error", "stale_work_dir", de.Name(), "non-directory entry uses backup work prefix")
				continue
			}
			active, leaseErr := isBackupWorkLeaseActive(full)
			if leaseErr != nil {
				wr.Note = fmt.Sprintf("invalid lease state: %v", leaseErr)
				rep.WorkDirs = append(rep.WorkDirs, wr)
				addFinding("error", "stale_work_dir", de.Name(), wr.Note)
				continue
			}
			wr.Active = active
			if active {
				wr.Note = "active backup or verification process holds lease"
				rep.WorkDirs = append(rep.WorkDirs, wr)
				continue
			}
			if wr.Stale && cleanupStaleWork && !rep.InterruptedRestore {
				if privateParent(parentFI) {
					trySweepBackupWork(full, lfi)
					if _, serr := os.Lstat(full); errors.Is(serr, fs.ErrNotExist) {
						wr.Swept = true
						wr.Note = "swept stale unleased backup work directory"
						rep.SweptWorkDirs = append(rep.SweptWorkDirs, de.Name())
						rep.WorkDirs = append(rep.WorkDirs, wr)
						continue
					}
				} else {
					wr.Note = "parent directory is not private; skipping automatic sweep (AUD4-D02)"
				}
			}
			rep.WorkDirs = append(rep.WorkDirs, wr)
			if wr.Stale {
				msg := fmt.Sprintf("stale unleased backup work directory (age %s); re-run with -cleanup-stale-work once safe", age.Round(time.Second))
				if cleanupStaleWork && rep.InterruptedRestore {
					msg = "stale unleased backup work directory preserved because an interrupted restore is present"
				} else if wr.Note != "" {
					msg = wr.Note
				}
				addFinding("error", "stale_work_dir", de.Name(), msg)
			} else {
				addFinding("warning", "stale_work_dir", de.Name(),
					fmt.Sprintf("recent unleased backup work directory (age %s < 1h); inspect if no backup just finished", age.Round(time.Second)))
			}
		}
	}

	// 6. Incomplete / unmanifested backups and orphan manifests in backup-dir.
	if bkEntries, err := os.ReadDir(cfg.BackupDir); err == nil {
		present := map[string]bool{}
		for _, de := range bkEntries {
			present[de.Name()] = true
		}
		sort.Slice(bkEntries, func(i, j int) bool { return bkEntries[i].Name() < bkEntries[j].Name() })
		for _, de := range bkEntries {
			name := de.Name()
			full := filepath.Join(cfg.BackupDir, name)
			switch {
			case strings.HasSuffix(name, ".partial"), strings.Contains(name, ".restore-partial"):
				rep.IncompleteBackups = append(rep.IncompleteBackups, name)
				addFinding("error", "incomplete_backup", name, "leftover partial backup artifact in backup-dir")
			case strings.HasSuffix(name, ".manifest.json"):
				base := strings.TrimSuffix(name, ".manifest.json")
				if !present[base] {
					rep.OrphanManifests = append(rep.OrphanManifests, name)
					addFinding("error", "orphan_manifest", name, fmt.Sprintf("manifest has no matching backup file %s", base))
				}
			case !de.IsDir() && strings.HasPrefix(name, backupPrefix) && (strings.HasSuffix(name, encryptedSuffix) || strings.HasSuffix(name, backupSuffix)):
				mPath := full + ".manifest.json"
				if !present[name+".manifest.json"] {
					rep.IncompleteBackups = append(rep.IncompleteBackups, name)
					addFinding("error", "incomplete_backup", name, "backup file has no .manifest.json sidecar")
				} else if _, merr := readManifest(mPath); merr != nil {
					rep.IncompleteBackups = append(rep.IncompleteBackups, name)
					addFinding("error", "incomplete_backup", name, fmt.Sprintf("backup manifest is unreadable or invalid: %v", merr))
				}
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		addFinding("error", "incomplete_backup", cfg.BackupDir, fmt.Sprintf("cannot read backup-dir: %v", err))
	}

	// 7. Rollback anchor readability and HMAC validity.
	anchorPath := RollbackAnchorPath(cfg.BackupDir)
	anchorRep := &rollbackAnchorReport{Path: anchorPath}
	if exists, err := inspectRollbackAnchorPath(anchorPath); err != nil {
		anchorRep.Present = true
		anchorRep.Valid = false
		anchorRep.Error = err.Error()
		addFinding("error", "rollback_anchor", filepath.Base(anchorPath), err.Error())
	} else if exists {
		anchorRep.Present = true
		anchor, lerr := LoadRollbackAnchor(anchorPath, cfg.BackupKey)
		if lerr != nil {
			anchorRep.Valid = false
			anchorRep.Error = lerr.Error()
			addFinding("error", "rollback_anchor", filepath.Base(anchorPath), lerr.Error())
		} else {
			anchorRep.Valid = true
			anchorRep.Signed = anchor.HMAC != ""
			anchorRep.BackupSeq = anchor.BackupSeq
			anchorRep.CreatedAt = anchor.CreatedAt
		}
	} else {
		anchorRep.Present = false
		anchorRep.Valid = true
	}
	rep.RollbackAnchor = anchorRep

	hasErrors := rep.InterruptedRestore
	for _, f := range rep.Findings {
		if f.Severity == "error" {
			hasErrors = true
			break
		}
	}
	rep.Clean = !hasErrors

	if rep.InterruptedRestore {
		rep.NextSteps = append(rep.NextSteps,
			"keep circula serve stopped until recovery is complete",
			"preserve <database>, <database>.pre-restore-swap*, <database>.restore-partial*, and <database>.restore-in-progress until one coherent verified database set is chosen (see docs/ops/backup-restore.md, Interrupted restore recovery)")
	}
	if len(rep.Findings) > 0 && !rep.InterruptedRestore {
		rep.NextSteps = append(rep.NextSteps,
			"review reported findings; use `circula recovery-check -cleanup-stale-work` to sweep stale unleased .circula-bk-* directories when no restore is in progress")
	}
	return rep
}

func cmdRecoveryCheck(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cleanupStaleWork, jsonOut bool
	cfg, rest, code, done := resolveFlags("recovery-check", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&cleanupStaleWork, "cleanup-stale-work", false, "sweep stale unleased .circula-bk-* work directories when no interrupted restore is present (never deletes restore markers or saved DBs)")
		fs.BoolVar(&jsonOut, "json", false, "emit recovery check report as JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("recovery-check", rest, stderr) {
		return exitUsage
	}

	rep := inspectRecoveryStateAt(ctx, cfg, cleanupStaleWork, time.Now().UTC())
	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "circula: recovery-check: encode JSON: %v\n", err)
			return exitFailure
		}
	} else {
		printRecoveryCheckText(stdout, rep)
	}
	if !rep.Clean {
		return exitFailure
	}
	return exitOK
}

func printRecoveryCheckText(w io.Writer, rep recoveryReport) {
	fmt.Fprintf(w, "database: %s (exists=%t)\n", rep.Database, rep.DatabaseExists)
	fmt.Fprintf(w, "backup directory: %s\n", rep.BackupDir)
	fmt.Fprintf(w, "interrupted restore: %t\n", rep.InterruptedRestore)
	if rep.RollbackAnchor != nil {
		if !rep.RollbackAnchor.Present {
			fmt.Fprintln(w, "rollback anchor: not present")
		} else if rep.RollbackAnchor.Valid {
			fmt.Fprintf(w, "rollback anchor: valid (seq=%d, signed=%t, created=%s)\n",
				rep.RollbackAnchor.BackupSeq, rep.RollbackAnchor.Signed, rep.RollbackAnchor.CreatedAt)
		} else {
			fmt.Fprintf(w, "rollback anchor: INVALID (%s)\n", rep.RollbackAnchor.Error)
		}
	}
	for _, s := range rep.SweptWorkDirs {
		fmt.Fprintf(w, "SWEPT stale work directory: %s\n", s)
	}
	for _, f := range rep.Findings {
		fmt.Fprintf(w, "%s [%s] %s: %s\n", strings.ToUpper(f.Severity), f.Category, f.Path, f.Message)
	}
	for _, step := range rep.NextSteps {
		fmt.Fprintf(w, "next: %s\n", step)
	}
	if rep.Clean {
		fmt.Fprintln(w, "status: clean")
	} else {
		fmt.Fprintln(w, "status: attention required")
	}
}
