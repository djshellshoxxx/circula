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
	"time"
)

func init() {
	extraCommands["db-check"] = cmdDBCheck
	extraUsage = append(extraUsage, "  db-check [-verify-ledger] [-json]  read-only database integrity, schema, pragma and optional ledger check")
}

type dbCheckSchema struct {
	Applied         int      `json:"applied"`
	Known           int      `json:"known"`
	PendingCount    int      `json:"pending_count"`
	Pending         []string `json:"pending"`
	NewerThanBinary bool     `json:"newer_than_binary"`
}

type dbCheckPragmas struct {
	JournalMode            string `json:"journal_mode"`
	JournalModeExpected    string `json:"journal_mode_expected"`
	ForeignKeysConnection  bool   `json:"foreign_keys_connection"`
	ForeignKeysOnOpen      bool   `json:"foreign_keys_enforced_on_open"`
	SecureDeleteConnection int    `json:"secure_delete_connection"`
	SecureDeleteOnOpen     bool   `json:"secure_delete_enforced_on_open"`
}

type dbCheckFiles struct {
	DBBytes      int64 `json:"db_bytes"`
	WALBytes     int64 `json:"wal_bytes"`
	SHMBytes     int64 `json:"shm_bytes"`
	JournalBytes int64 `json:"journal_bytes"`
}

type dbCheckStorage struct {
	PageSize      int64   `json:"page_size"`
	PageCount     int64   `json:"page_count"`
	FreelistCount int64   `json:"freelist_count"`
	StorageBytes  int64   `json:"storage_bytes"`
	FreelistBytes int64   `json:"freelist_bytes"`
	FreelistRatio float64 `json:"freelist_ratio"`
}

type dbCheckMaintenance struct {
	Active        bool `json:"active"`
	FileSwitch    bool `json:"file_switch"`
	ConfigSetting bool `json:"config_setting"`
}

type dbCheckLedgerItem struct {
	Platform bool     `json:"platform,omitempty"`
	Network  string   `json:"network,omitempty"`
	OK       bool     `json:"ok"`
	Findings []string `json:"findings,omitempty"`
}

type dbCheckLedger struct {
	Requested     bool                `json:"requested"`
	Ran           bool                `json:"ran"`
	Status        string              `json:"status"` // "ok", "failed", "skipped"
	SkipReason    string              `json:"skip_reason,omitempty"`
	Networks      int                 `json:"networks"`
	Failing       int                 `json:"failing"`
	PlatformAudit string              `json:"platform_audit,omitempty"`
	Checks        []dbCheckLedgerItem `json:"checks,omitempty"`
}

type dbCheckReport struct {
	Database             string             `json:"database"`
	CheckedAt            time.Time          `json:"checked_at"`
	Status               string             `json:"status"` // "ok", "ledger_failed", "failed"
	Exists               bool               `json:"exists"`
	InterruptedRestore   bool               `json:"interrupted_restore"`
	Error                string             `json:"error,omitempty"`
	Schema               dbCheckSchema      `json:"schema"`
	IntegrityCheck       string             `json:"integrity_check,omitempty"`
	IntegrityOK          bool               `json:"integrity_ok"`
	ForeignKeyViolations int64              `json:"foreign_key_violations"`
	Pragmas              dbCheckPragmas     `json:"pragmas"`
	Files                dbCheckFiles       `json:"files"`
	Storage              dbCheckStorage     `json:"storage"`
	Maintenance          dbCheckMaintenance `json:"maintenance"`
	WriterLock           lockProbeResult    `json:"writer_lock"`
	OperationalCounts    operationalCounts  `json:"operational_counts"`
	LedgerVerification   *dbCheckLedger     `json:"ledger_verification,omitempty"`
	AuditTrustNotice     string             `json:"audit_trust_notice"`
}

func cmdDBCheck(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var verifyLedger, asJSON bool
	cfg, rest, code, done := resolveFlags("db-check", args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&verifyLedger, "verify-ledger", false, "verify network ledgers and platform audit chain on a private snapshot without locking out serve")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("db-check", rest, stderr) {
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	rep, exitCode := runDBCheck(ctx, cfg, verifyLedger, time.Now().UTC())
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		writeDBCheckText(stdout, rep)
	}
	return exitCode
}

func fileSizeIfRegular(path string) int64 {
	fi, err := os.Lstat(path) // #nosec G703 -- fixed database/sidecar suffix path from operator configuration.
	if err != nil || !fi.Mode().IsRegular() {
		return 0
	}
	return fi.Size()
}

func runDBCheck(ctx context.Context, cfg *Config, verifyLedger bool, now time.Time) (*dbCheckReport, int) {
	maintFileOn, _ := readMaintenanceFile(maintenancePath(cfg.Database))
	rep := &dbCheckReport{
		Database:  cfg.Database,
		CheckedAt: now.UTC(),
		Status:    "ok",
		Schema: dbCheckSchema{
			Known:   binarySchemaVersion(),
			Pending: []string{},
		},
		Pragmas: dbCheckPragmas{
			JournalModeExpected: "wal",
			ForeignKeysOnOpen:   true,
			SecureDeleteOnOpen:  true,
		},
		Files: dbCheckFiles{
			DBBytes:      fileSizeIfRegular(cfg.Database),
			WALBytes:     fileSizeIfRegular(cfg.Database + "-wal"),
			SHMBytes:     fileSizeIfRegular(cfg.Database + "-shm"),
			JournalBytes: fileSizeIfRegular(cfg.Database + "-journal"),
		},
		Maintenance: dbCheckMaintenance{
			Active:        cfg.Maintenance || maintFileOn,
			FileSwitch:    maintFileOn,
			ConfigSetting: cfg.Maintenance,
		},
		WriterLock:       probeLock(lockPath(cfg.Database)),
		AuditTrustNotice: auditTrustNotice,
	}

	if fi, err := os.Lstat(cfg.Database); err != nil {
		rep.Status = "failed"
		if errors.Is(err, fs.ErrNotExist) {
			rep.Error = fmt.Sprintf("database %s does not exist", cfg.Database)
		} else {
			rep.Error = fmt.Sprintf("stat database: %v", err)
		}
		return rep, exitFailure
	} else if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		rep.Status = "failed"
		rep.Error = "database path must be a regular non-symlink file"
		return rep, exitFailure
	}
	rep.Exists = true
	if err := validateRegularSidecars(cfg.Database); err != nil {
		rep.Status = "failed"
		rep.Error = err.Error()
		return rep, exitFailure
	}

	if err := checkInterruptedRestore(ctx, cfg.Database); err != nil {
		rep.InterruptedRestore = true
		rep.Status = "failed"
		rep.Error = err.Error()
		return rep, exitFailure
	}

	health, err := inspectDBHealthAt(ctx, cfg.Database, now)
	if err != nil {
		rep.Status = "failed"
		rep.Error = err.Error()
		return rep, exitFailure
	}

	rep.IntegrityCheck = health.IntegrityCheck
	rep.IntegrityOK = health.IntegrityOK
	rep.ForeignKeyViolations = health.ForeignKeyViolations
	rep.Pragmas.JournalMode = health.JournalMode
	rep.Pragmas.ForeignKeysConnection = health.ForeignKeys
	rep.Pragmas.SecureDeleteConnection = health.SecureDelete
	rep.Storage.PageSize = health.PageSize
	rep.Storage.PageCount = health.PageCount
	rep.Storage.FreelistCount = health.FreelistCount
	rep.Storage.StorageBytes = health.StorageBytes
	rep.Storage.FreelistBytes = health.FreelistBytes
	if health.PageCount > 0 {
		rep.Storage.FreelistRatio = float64(health.FreelistCount) / float64(health.PageCount)
	}
	rep.OperationalCounts = health.Counts

	rep.Schema.Applied = health.Schema.Applied
	rep.Schema.Known = health.Schema.Known
	rep.Schema.NewerThanBinary = health.Schema.Applied > health.Schema.Known
	if pending := health.Schema.Pending(); pending > 0 {
		rep.Schema.PendingCount = pending
		if names, perr := pendingMigrations(health.Schema.Applied); perr == nil && names != nil {
			rep.Schema.Pending = names
		}
	}

	healthy := true
	if !rep.IntegrityOK {
		healthy = false
		rep.Error = fmt.Sprintf("PRAGMA integrity_check failed: %s", rep.IntegrityCheck)
	}
	if rep.ForeignKeyViolations > 0 {
		healthy = false
		if rep.Error == "" {
			rep.Error = fmt.Sprintf("PRAGMA foreign_key_check found %d violation(s)", rep.ForeignKeyViolations)
		}
	}
	if rep.Schema.NewerThanBinary {
		healthy = false
		if rep.Error == "" {
			rep.Error = fmt.Sprintf("database schema v%d is newer than binary v%d", rep.Schema.Applied, rep.Schema.Known)
		}
	}
	if rep.Schema.Applied > 0 && rep.Pragmas.JournalMode != "wal" {
		healthy = false
		if rep.Error == "" {
			rep.Error = fmt.Sprintf("journal_mode is %q; expected wal (OPS-011)", rep.Pragmas.JournalMode)
		}
	}
	if rep.WriterLock.State == "invalid" || rep.WriterLock.State == "error" {
		healthy = false
		if rep.Error == "" {
			rep.Error = fmt.Sprintf("writer lock check failed: %s", rep.WriterLock.Detail)
		}
	}

	if verifyLedger {
		lv := &dbCheckLedger{Requested: true}
		rep.LedgerVerification = lv
		switch {
		case !healthy:
			lv.Status = "skipped"
			lv.SkipReason = "database integrity or schema check failed"
		case rep.Schema.PendingCount > 0:
			lv.Status = "skipped"
			lv.SkipReason = fmt.Sprintf("database has %d pending migration(s); run `circula migrate` first", rep.Schema.PendingCount)
			healthy = false
			rep.Error = lv.SkipReason
		default:
			checks, lerr := verifyLedgerOnSnapshot(ctx, cfg)
			if lerr != nil {
				lv.Status = "failed"
				healthy = false
				rep.Error = fmt.Sprintf("ledger snapshot verification failed: %v", lerr)
			} else {
				lv.Ran = true
				sum := summarise(checks)
				lv.Status = sum.Status
				lv.Networks = sum.Networks
				lv.Failing = sum.Failing
				lv.PlatformAudit = sum.PlatformAudit
				for _, c := range checks {
					item := dbCheckLedgerItem{Platform: c.Platform, OK: c.OK, Findings: c.Findings}
					if !c.Platform {
						item.Network = c.Slug
					}
					lv.Checks = append(lv.Checks, item)
				}
				if sum.Status != "ok" {
					rep.Status = "ledger_failed"
					return rep, exitLedgerFailed
				}
			}
		}
	}

	if !healthy {
		rep.Status = "failed"
		return rep, exitFailure
	}
	return rep, exitOK
}

// verifyLedgerOnSnapshot creates a private snapshot of cfg.Database without
// acquiring <database>.lock (so a live `serve` is never blocked), runs
// verifyCopy on it, and wipes the snapshot before returning.
func verifyLedgerOnSnapshot(ctx context.Context, cfg *Config) ([]networkCheck, error) {
	tmpDir, err := os.MkdirTemp("", "circula-dbcheck-*")
	if err != nil {
		return nil, fmt.Errorf("create private temp dir: %w", err)
	}
	_ = os.Chmod(tmpDir, 0o700)
	snap := filepath.Join(tmpDir, "snapshot.db")
	defer func() {
		secureRemoveDB(snap)
		_ = os.RemoveAll(tmpDir)
	}()

	if err := snapshotReadOnlyForCheck(ctx, cfg.Database, snap); err != nil {
		return nil, err
	}
	return verifyCopy(ctx, snap, cfg)
}

func validateRegularSidecars(src string) error {
	for _, suf := range []string{"-wal", "-shm"} {
		fi, err := os.Lstat(src + suf) // #nosec G703 -- fixed SQLite sidecar suffix from operator configuration.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("stat database sidecar %s: %w", suf, err)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("refusing non-regular database sidecar %s", suf)
		}
	}
	return nil
}

func snapshotReadOnlyForCheck(ctx context.Context, src, dest string) error {
	if err := validateRegularSidecars(src); err != nil {
		return err
	}
	// First attempt a read-only VACUUM INTO snapshot (reads WAL consistently
	// without writing to src).
	if ro, err := openReadOnly(src); err == nil {
		vErr := vacuumInto(ctx, ro, dest)
		_ = ro.Close()
		if vErr == nil {
			return nil
		}
		secureRemoveDB(dest)
	}
	// Fallback for read-only filesystem/permissions (e.g. chmod 0400) or when
	// read-only VACUUM INTO is unavailable: copy database and regular WAL
	// sidecars into the private temp dir without opening src read-write.
	if err := copyFileSync(src, dest); err != nil {
		return fmt.Errorf("snapshot copy failed: %w", err)
	}
	for _, suf := range []string{"-wal", "-shm"} {
		fi, err := os.Lstat(src + suf) // #nosec G703 -- fixed SQLite sidecar suffix from operator configuration.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("stat database sidecar %s: %w", suf, err)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("refusing non-regular database sidecar %s", suf)
		}
		if err := copyFileSync(src+suf, dest+suf); err != nil {
			return fmt.Errorf("snapshot copy %s failed: %w", suf, err)
		}
	}
	return nil
}

func writeDBCheckText(w io.Writer, rep *dbCheckReport) {
	fmt.Fprintf(w, "circula db-check (%s): %s\n", rep.CheckedAt.Format(time.RFC3339), rep.Status)
	fmt.Fprintf(w, "database: %s (exists=%t)\n", rep.Database, rep.Exists)
	if rep.InterruptedRestore {
		fmt.Fprintf(w, "interrupted_restore: true\n")
	}
	if rep.Error != "" {
		fmt.Fprintf(w, "error: %s\n", rep.Error)
	}
	if rep.Exists && !rep.InterruptedRestore && rep.IntegrityCheck != "" {
		fmt.Fprintf(w, "schema: v%d / v%d (pending: %d)\n", rep.Schema.Applied, rep.Schema.Known, rep.Schema.PendingCount)
		for _, p := range rep.Schema.Pending {
			fmt.Fprintf(w, "  pending: %s\n", p)
		}
		fmt.Fprintf(w, "integrity_check: %s\n", rep.IntegrityCheck)
		fmt.Fprintf(w, "foreign_key_violations: %d\n", rep.ForeignKeyViolations)
		fmt.Fprintf(w, "pragmas: journal_mode=%s (expected %s), foreign_keys_on_open=%t, secure_delete_on_open=%t\n",
			rep.Pragmas.JournalMode, rep.Pragmas.JournalModeExpected, rep.Pragmas.ForeignKeysOnOpen, rep.Pragmas.SecureDeleteOnOpen)
		fmt.Fprintf(w, "files: db=%d wal=%d shm=%d journal=%d bytes\n",
			rep.Files.DBBytes, rep.Files.WALBytes, rep.Files.SHMBytes, rep.Files.JournalBytes)
		fmt.Fprintf(w, "storage: page_size=%d page_count=%d storage_bytes=%d freelist_bytes=%d (%.2f%%)\n",
			rep.Storage.PageSize, rep.Storage.PageCount, rep.Storage.StorageBytes, rep.Storage.FreelistBytes, rep.Storage.FreelistRatio*100)
		fmt.Fprintf(w, "maintenance: active=%t (file=%t, config=%t)\n",
			rep.Maintenance.Active, rep.Maintenance.FileSwitch, rep.Maintenance.ConfigSetting)
		fmt.Fprintf(w, "writer_lock: %s (held=%t)\n", rep.WriterLock.State, rep.WriterLock.Held)
		c := rep.OperationalCounts
		fmt.Fprintf(w, "operational_counts: networks=%d (active=%d suspended=%d closed=%d) live_break_glass=%d open_admin_recovery=%d pending_deferred_erasures=%d\n",
			c.TotalNetworks, c.ActiveNetworks, c.SuspendedNetworks, c.ClosedNetworks,
			c.LiveBreakGlassSessions, c.OpenAdminRecoveryReqs, c.PendingDeferredErasures)
	}
	if rep.LedgerVerification != nil {
		lv := rep.LedgerVerification
		fmt.Fprintf(w, "ledger_verification: %s (ran=%t, networks=%d, failing=%d, platform_audit=%s)\n",
			lv.Status, lv.Ran, lv.Networks, lv.Failing, lv.PlatformAudit)
		if lv.SkipReason != "" {
			fmt.Fprintf(w, "  skip_reason: %s\n", lv.SkipReason)
		}
	}
	fmt.Fprintf(w, "audit_trust_notice: %s\n", rep.AuditTrustNotice)
}
