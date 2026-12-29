package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// runMigratePreflight reports whether `circula migrate` would succeed, without
// changing the database (E17, OPS-023). It reads the database through a
// read-only connection, then runs the real migration and ledger verification
// on a private copy, which is removed before returning. Exit codes match
// migrate: 1 when something blocks it, 3 when the ledger check would fail.
//
// Maintenance mode and a running serve process do not block the preflight;
// they are reported so the operator can act before the real upgrade.
func runMigratePreflight(ctx context.Context, cfg *Config, stdout, stderr io.Writer) int {
	blocked := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "circula: preflight blocked: "+format+"\n", a...)
		return exitFailure
	}
	if err := checkInterruptedRestore(ctx, cfg.Database); err != nil {
		return blocked("%v", err)
	}
	if fi, err := os.Lstat(cfg.Database); errors.Is(err, fs.ErrNotExist) { // #nosec G703 -- operator-configured database path; Lstat does not follow symlinks
		fmt.Fprintf(stdout, "database %s does not exist; there is no data to migrate (it would be created at schema v%d)\n",
			cfg.Database, binarySchemaVersion())
		return exitOK
	} else if err != nil {
		return blocked("%v", err)
	} else if fi.Mode()&os.ModeSymlink != 0 {
		return blocked("database %s must not be a symlink", cfg.Database)
	} else if !fi.Mode().IsRegular() {
		return blocked("database %s is not a regular file", cfg.Database)
	}
	db, err := openReadOnly(cfg.Database)
	if err != nil {
		return blocked("%v", err)
	}
	defer func() { _ = db.Close() }()

	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return blocked("integrity check could not run: %v", err)
	}
	if integrity != "ok" {
		return blocked("database failed integrity_check (%s); restore a verified backup (OPS-020)", integrity)
	}
	applied, err := appliedSchemaVersion(ctx, db)
	if err != nil && strings.Contains(err.Error(), "no such table") {
		applied, err = 0, nil
	}
	if err != nil {
		return blocked("read schema version: %v", err)
	}
	state := schemaState{Exists: true, Applied: applied, Known: binarySchemaVersion()}
	fmt.Fprintf(stdout, "integrity_check: ok\nschema: database v%d, binary v%d\n", state.Applied, state.Known)
	if err := state.CheckNotNewer(); err != nil {
		return blocked("%v", err)
	}
	pending, err := pendingMigrations(state.Applied)
	if err != nil {
		return blocked("%v", err)
	}
	fmt.Fprintf(stdout, "pending migrations: %d\n", len(pending))
	for _, name := range pending {
		fmt.Fprintf(stdout, "  %s\n", name)
	}

	on, _ := readMaintenanceFile(maintenancePath(cfg.Database))
	fmt.Fprintf(stdout, "maintenance mode: %t\n", on || cfg.Maintenance)
	switch lock, err := acquireLock(lockPath(cfg.Database)); {
	case errors.Is(err, ErrLocked):
		fmt.Fprintln(stdout, "note: a circula process is using the database; stop it before circula migrate (OPS-024)")
	case err != nil:
		return blocked("%v", err)
	default:
		_ = lock.Release()
	}
	if len(pending) == 0 {
		fmt.Fprintln(stdout, "preflight ok: schema is up to date; nothing to migrate")
		return exitOK
	}

	// The same conditions under which the pre-migration backup is refused.
	if state.Applied > 0 {
		if _, err := plaintextPurpose(cfg); err != nil {
			return blocked("pre-migration backup: %v", err)
		}
		if anchor := rollbackAnchorPathForBackup(cfg.BackupDir, cfg.BackupKey); anchor != "" {
			if _, err := nextRollbackSeq(anchor, time.Now().UTC(), cfg.BackupKey); err != nil {
				return blocked("pre-migration backup: rollback anchor: %v", err)
			}
		}
	}
	// The copy lives in the backup directory, like a backup's staging files,
	// so a copy left by a crash is swept by the next backup.
	if err := ensurePrivateDir(cfg.BackupDir); err != nil {
		return blocked("backup directory %s: %v", cfg.BackupDir, err)
	}
	work, cleanup, err := newBackupWork(cfg.BackupDir)
	if err != nil {
		return blocked("private work directory: %v", err)
	}
	defer cleanup()
	copyPath := filepath.Join(work, "preflight.db")
	if err := vacuumInto(ctx, db, copyPath); err != nil {
		return blocked("copy the database for rehearsal: %v", err)
	}
	checks, err := verifyFileChecks(ctx, copyPath, cfg) // opening the copy migrates it
	if err != nil {
		return blocked("rehearsal on a copy failed: %v", err)
	}
	if !printChecks(stdout, checks) {
		fmt.Fprintln(stderr, "circula: preflight blocked: ledger verification would fail after migration (OPS-023)")
		return exitLedgerFailed
	}
	fmt.Fprintf(stdout, "preflight ok: rehearsal on a copy migrated to v%d; the database was not changed\n", state.Known)
	return exitOK
}
