package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// backupStatusGrace is added to backup-interval to get the default freshness
// limit; with the daily default it gives the 26 hours of the
// CirculaBackupStale alert.
const backupStatusGrace = 2 * time.Hour

func init() {
	extraCommands["backup-status"] = cmdBackupStatus
	extraUsage = append(extraUsage, "  backup-status [-max-age D]  freshness and verification of the newest backup in backup-dir (read-only)")
}

// cmdBackupStatus reports on the backups already in backup-dir (E05, OPS-018).
// It reads file names, manifests, rollback anchors and the newest backup file;
// it does not open the database or change anything. Backup state covers the
// whole deployment, so it is an operator command only, with no web or API view.
func cmdBackupStatus(_ context.Context, args []string, stdout, stderr io.Writer) int {
	var maxAge time.Duration
	cfg, rest, code, done := resolveFlags("backup-status", args, stderr, func(fs *flag.FlagSet) {
		fs.DurationVar(&maxAge, "max-age", 0, "oldest acceptable newest backup (default: backup-interval plus 2h)")
	})
	if done {
		return code
	}
	if !noExtraArgs("backup-status", rest, stderr) {
		return exitUsage
	}
	if maxAge < 0 {
		fmt.Fprintln(stderr, "circula: -max-age must be positive")
		return exitUsage
	}
	if maxAge == 0 {
		interval := cfg.BackupInterval
		if interval == 0 {
			interval = 24 * time.Hour
			fmt.Fprintln(stdout, "note: scheduled backups are disabled (backup-interval 0)")
		}
		maxAge = interval + backupStatusGrace
	}
	if dirInfo, err := os.Lstat(cfg.BackupDir); err == nil && dirInfo.Mode()&os.ModeSymlink != 0 { // #nosec G703 -- operator-configured backup directory; Lstat does not follow symlinks
		fmt.Fprintf(stderr, "circula: backup-status: backup directory %s must not be a symlink\n", cfg.BackupDir)
		return exitFailure
	}
	entries, err := listBackups(cfg.BackupDir)
	if err != nil {
		fmt.Fprintf(stderr, "circula: backup-status: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "backup directory: %s\nbackups: %d\n", cfg.BackupDir, len(entries))

	now := time.Now().UTC()
	var newest string
	var m *Manifest
	var problems []string
	for _, e := range entries { // newest first
		if e.at.After(now) {
			problems = append(problems, filepath.Base(e.path)+" is named after the current time; check the clock")
			continue
		}
		linfo, lerr := os.Lstat(e.path) // #nosec G703 -- entry inside operator-configured backup directory; Lstat does not follow symlinks
		if lerr != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", filepath.Base(e.path), lerr))
			newest = e.path
			break
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			problems = append(problems, filepath.Base(e.path)+" must not be a symlink")
			newest = e.path
			break
		}
		if !linfo.Mode().IsRegular() {
			problems = append(problems, filepath.Base(e.path)+" is not a regular file")
			newest = e.path
			break
		}
		mf, err := readManifest(e.path + ".manifest.json")
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", filepath.Base(e.path), err))
		} else if mf.Reason == "pre-restore" {
			continue // the data a restore replaced, not a backup of current data
		}
		newest, m = e.path, mf
		break
	}
	if newest == "" {
		problems = append(problems, "no backup found")
	}

	ledgerFailed := false
	if m != nil {
		age := now.Sub(m.CreatedAt)
		fmt.Fprintf(stdout, "newest: %s\ntaken: %s (age %s, limit %s)\nreason: %s\nschema: v%d\nencrypted: %t\n",
			filepath.Base(newest), m.CreatedAt.UTC().Format(time.RFC3339), age.Round(time.Second), maxAge,
			m.Reason, m.SchemaVersion, m.Encrypted)
		fmt.Fprintf(stdout, "integrity_check at backup time: %s\nledger verification at backup time: %s (networks %d, failing %d)\n",
			m.Integrity, m.Ledger.Status, m.Ledger.Networks, m.Ledger.Failing)
		if age > maxAge {
			problems = append(problems, "newest backup is stale")
		}
		if m.Integrity != "ok" {
			problems = append(problems, "integrity_check was not ok at backup time")
		}
		if m.SchemaVersion > binarySchemaVersion() {
			problems = append(problems, "backup schema is newer than this binary")
		}
		ledgerFailed = m.Ledger.Status == "failed"

		// The checks restore runs before it touches anything.
		err := checkEncryptionPolicy(newest, m, cfg, false)
		authenticated := false
		if err == nil {
			authenticated, err = verifyBackupForRestoreInDir(newest, cfg.BackupDir, m, cfg.BackupKey, false)
		}
		switch {
		case err != nil:
			problems = append(problems, err.Error())
		case authenticated:
			fmt.Fprintln(stdout, "checksum: matches manifest\nsignature: verified")
		default:
			fmt.Fprintln(stdout, "checksum: matches manifest\nsignature: not checked (no backup-key configured)")
			problems = append(problems, "restore refuses this backup without -allow-unsigned because no backup-key is configured")
		}
	}

	for _, p := range problems {
		fmt.Fprintf(stdout, "PROBLEM %s\n", p)
	}
	switch {
	case ledgerFailed:
		fmt.Fprintln(stdout, "status: ledger verification failed")
		return exitLedgerFailed
	case len(problems) > 0:
		fmt.Fprintln(stdout, "status: attention needed")
		return exitFailure
	}
	fmt.Fprintln(stdout, "status: ok (a restore drill is still the proof of recovery, OPS-021)")
	return exitOK
}
