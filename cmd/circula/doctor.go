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
	"runtime"
	"strings"
	"time"
)

// auditTrustNotice reminds operators that local SQLite audit records sit on the
// database host and must be paired with off-host verification to detect
// host-level tampering (RB-010, RB-012).
const auditTrustNotice = "Local SQLite audit records are stored on the database host and are not independently tamper-proof; pair with off-host `circula audit-anchor verify` (RB-010) and/or `audit-mirror` (RB-012) to detect host-level tampering."

// volumeStats describes filesystem capacity and usage for a directory.
type volumeStats struct {
	Path           string  `json:"path"`
	Supported      bool    `json:"supported"`
	TotalBytes     uint64  `json:"total_bytes,omitempty"`
	AvailableBytes uint64  `json:"available_bytes,omitempty"`
	UsedBytes      uint64  `json:"used_bytes,omitempty"`
	UsedPercent    float64 `json:"used_percent,omitempty"`
	Error          string  `json:"error,omitempty"`
}

// lockProbeResult reports the non-blocking read-only state of <database>.lock.
type lockProbeResult struct {
	Path      string `json:"path"`
	Held      bool   `json:"held"`
	State     string `json:"state"`
	HolderPID int    `json:"holder_pid,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

type checkStatus string

const (
	statusPass checkStatus = "PASS"
	statusWarn checkStatus = "WARN"
	statusFail checkStatus = "FAIL"
)

type doctorCheck struct {
	Category string      `json:"category"`
	Name     string      `json:"name"`
	Status   checkStatus `json:"status"`
	Summary  string      `json:"summary"`
}

type doctorReport struct {
	Status           checkStatus       `json:"status"`
	ForServe         bool              `json:"for_serve"`
	CheckedAt        time.Time         `json:"checked_at"`
	PassCount        int               `json:"pass_count"`
	WarnCount        int               `json:"warn_count"`
	FailCount        int               `json:"fail_count"`
	Secrets          map[string]string `json:"secrets"`
	Checks           []doctorCheck     `json:"checks"`
	AuditTrustNotice string            `json:"audit_trust_notice"`
}

func init() {
	extraCommands["doctor"] = cmdDoctor
	extraUsage = append(extraUsage, "  doctor [-for-serve] [-json]  read-only instance health, config, database and backup diagnostics")
}

// secretStatusMap returns ONLY "<set>" or "<unset>" for every configured secret
// key — never any secret value or prefix (SEC-027).
func secretStatusMap(cfg *Config) map[string]string {
	state := func(set bool) string {
		if set {
			return "<set>"
		}
		return "<unset>"
	}
	return map[string]string{
		"setup-secret":          state(cfg.SetupSecret != ""),
		"metrics-token":         state(cfg.MetricsToken != ""),
		"backup-key":            state(len(cfg.BackupKey) > 0),
		"mfa-secret":            state(len(cfg.MFASecret) > 0),
		"backup-encryption-key": state(len(cfg.BackupEncryptionKey) > 0),
		"audit-anchor-key":      state(len(cfg.AuditAnchorKey) > 0),
	}
}

func cmdDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var forServe, asJSON bool
	fs := newFlagSet("doctor", stderr)
	sf := bindSettingFlags(fs)
	fs.BoolVar(&forServe, "for-serve", false, "also enforce serve-mode requirements (public-base-url, transport, TLS, audit mirror)")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs("doctor", fs.Args(), stderr) {
		return exitUsage
	}
	cfg, _, err := sf.Resolve(os.LookupEnv, forServe)
	if err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	rep := runDoctor(ctx, cfg, forServe, time.Now().UTC())
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		writeDoctorText(stdout, rep)
	}
	if rep.FailCount > 0 {
		return exitFailure
	}
	return exitOK
}

func runDoctor(ctx context.Context, cfg *Config, forServe bool, now time.Time) *doctorReport {
	rep := &doctorReport{
		Status:           statusPass,
		ForServe:         forServe,
		CheckedAt:        now.UTC(),
		Secrets:          secretStatusMap(cfg),
		AuditTrustNotice: auditTrustNotice,
	}
	add := func(category, name string, st checkStatus, summary string) {
		rep.Checks = append(rep.Checks, doctorCheck{
			Category: category,
			Name:     name,
			Status:   st,
			Summary:  summary,
		})
		switch st {
		case statusPass:
			rep.PassCount++
		case statusWarn:
			rep.WarnCount++
			if rep.Status == statusPass {
				rep.Status = statusWarn
			}
		case statusFail:
			rep.FailCount++
			rep.Status = statusFail
		}
	}

	// --- Config & security posture ---
	if forServe || cfg.TLSCertFile != "" || cfg.TLSKeyFile != "" || cfg.AuditMirrorFile != "" {
		if err := checkServeFiles(cfg); err != nil {
			add("config", "serve-files", statusFail, err.Error())
		} else {
			add("config", "serve-files", statusPass, "TLS and audit mirror paths validated")
		}
	} else {
		add("config", "serve-files", statusPass, "no TLS or audit mirror files configured")
	}

	if cfg.CookieSecure {
		add("config", "cookie-secure", statusPass, "cookie-secure=true (__Host- Secure session cookies)")
	} else {
		add("config", "cookie-secure", statusWarn, "cookie-secure=false; keep true behind HTTPS/TLS in production (SEC-022)")
	}

	if cfg.AllowInsecureHTTP {
		add("config", "allow-insecure-http", statusWarn, "allow-insecure-http=true; never use in production (SEC-022)")
	} else {
		add("config", "allow-insecure-http", statusPass, "allow-insecure-http=false")
	}

	if w := proxyWarning(cfg); w != "" {
		add("config", "reverse-proxy", statusWarn, w)
	} else {
		add("config", "reverse-proxy", statusPass, "reverse-proxy / transport posture consistent")
	}

	switch {
	case len(cfg.BackupEncryptionKey) > 0:
		add("config", "backup-encryption", statusPass, fmt.Sprintf("backup-encryption-key=<set>, backup-require-encryption=%t", cfg.BackupRequireEncryption))
	case !cfg.BackupRequireEncryption && cfg.BackupAllowPlaintextSynthetic:
		add("config", "backup-encryption", statusWarn, "backup-encryption-key=<unset>; plaintext backups enabled for synthetic dev/test data only (SEC-028)")
	default:
		add("config", "backup-encryption", statusFail, "backup-encryption-key=<unset> while encryption is required (OPS-019)")
	}

	if len(cfg.BackupKey) > 0 {
		add("config", "backup-key", statusPass, "backup-key=<set> (backup manifests HMAC-signed)")
	} else {
		add("config", "backup-key", statusWarn, "backup-key=<unset>; backup manifests will not be HMAC-signed (SA-07)")
	}

	if len(cfg.AuditAnchorKey) > 0 {
		add("config", "audit-anchor-key", statusPass, "audit-anchor-key=<set> (audit anchors HMAC-signed, RB-010)")
	} else {
		add("config", "audit-anchor-key", statusWarn, "audit-anchor-key=<unset>; pair local DB with off-host signed audit anchors (RB-010)")
	}

	if cfg.MetricsToken != "" {
		add("config", "metrics-token", statusPass, "metrics-token=<set> (/metrics bearer-authenticated)")
	} else {
		add("config", "metrics-token", statusWarn, "metrics-token=<unset>; /metrics relies on metrics-allow CIDR filtering only")
	}

	if cfg.AuditMirrorFile != "" {
		add("config", "audit-mirror", statusPass, "audit-mirror-file configured (RB-012)")
	} else {
		add("config", "audit-mirror", statusWarn, "audit-mirror-file unset; consider off-host audit mirroring (RB-012)")
	}

	// --- Database & upgrade readiness ---
	dbExists := false
	if fi, err := os.Lstat(cfg.Database); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			add("database", "database-file", statusFail, fmt.Sprintf("database file %s does not exist", cfg.Database))
		} else {
			add("database", "database-file", statusFail, fmt.Sprintf("stat database file: %v", err))
		}
	} else if fi.Mode()&os.ModeSymlink != 0 {
		add("database", "database-file", statusFail, "database file must not be a symlink")
	} else if !fi.Mode().IsRegular() {
		add("database", "database-file", statusFail, "database path is not a regular file")
	} else {
		dbExists = true
		if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
			add("database", "database-file", statusWarn, fmt.Sprintf("database file permissions %04o are wider than 0600 (SA-06)", fi.Mode().Perm()))
		} else {
			add("database", "database-file", statusPass, fmt.Sprintf("database file present (%d bytes)", fi.Size()))
		}
	}

	interrupted := false
	if err := checkInterruptedRestore(ctx, cfg.Database); err != nil {
		interrupted = true
		add("database", "interrupted-restore", statusFail, err.Error())
	} else {
		add("database", "interrupted-restore", statusPass, "no interrupted restore marker or leftover swap files")
	}

	maintFileOn, maintRetry := readMaintenanceFile(maintenancePath(cfg.Database))
	if cfg.Maintenance || maintFileOn {
		add("database", "maintenance-mode", statusWarn, fmt.Sprintf("maintenance mode active (file=%t, config=%t, retry_after=%ds)", maintFileOn, cfg.Maintenance, maintRetry))
	} else {
		add("database", "maintenance-mode", statusPass, "maintenance mode inactive")
	}

	lp := probeLock(lockPath(cfg.Database))
	switch lp.State {
	case "locked":
		if lp.HolderPID > 0 {
			add("database", "writer-lock", statusPass, fmt.Sprintf("writer lock held by pid %d (serve or another writer active)", lp.HolderPID))
		} else {
			add("database", "writer-lock", statusPass, "writer lock held (serve or another writer active)")
		}
	case "unlocked":
		add("database", "writer-lock", statusPass, "writer lock unlocked (no active writer)")
	case "unsupported":
		add("database", "writer-lock", statusWarn, lp.Detail)
	default:
		add("database", "writer-lock", statusFail, fmt.Sprintf("writer lock probe %s: %s", lp.State, lp.Detail))
	}

	if dbExists && !interrupted {
		health, err := inspectDBHealthAt(ctx, cfg.Database, now)
		if err != nil {
			add("database", "schema-version", statusFail, fmt.Sprintf("read-only inspection failed: %v", err))
			add("database", "db-integrity", statusFail, fmt.Sprintf("read-only inspection failed: %v", err))
			add("database", "db-pragmas", statusFail, fmt.Sprintf("read-only inspection failed: %v", err))
		} else {
			switch {
			case health.Schema.Applied > health.Schema.Known:
				add("database", "schema-version", statusFail, fmt.Sprintf("database schema v%d is newer than binary v%d", health.Schema.Applied, health.Schema.Known))
			case health.Schema.Pending() > 0:
				add("database", "schema-version", statusWarn, fmt.Sprintf("schema v%d has %d pending migration(s) to v%d; run `circula migrate`", health.Schema.Applied, health.Schema.Pending(), health.Schema.Known))
			default:
				add("database", "schema-version", statusPass, fmt.Sprintf("schema up to date at v%d", health.Schema.Applied))
			}

			switch {
			case !health.IntegrityOK:
				add("database", "db-integrity", statusFail, fmt.Sprintf("PRAGMA integrity_check failed: %s", health.IntegrityCheck))
			case health.ForeignKeyViolations > 0:
				add("database", "db-integrity", statusFail, fmt.Sprintf("PRAGMA foreign_key_check found %d violation(s)", health.ForeignKeyViolations))
			default:
				add("database", "db-integrity", statusPass, "integrity_check=ok, foreign_key_violations=0")
			}

			if health.JournalMode == "wal" {
				add("database", "db-pragmas", statusPass, fmt.Sprintf("journal_mode=wal, page_size=%d, storage_bytes=%d, freelist_bytes=%d (foreign_keys & secure_delete enforced on open)", health.PageSize, health.StorageBytes, health.FreelistBytes))
			} else if health.Schema.Applied > 0 {
				add("database", "db-pragmas", statusFail, fmt.Sprintf("journal_mode=%s; expected wal (OPS-011)", health.JournalMode))
			} else {
				add("database", "db-pragmas", statusWarn, fmt.Sprintf("journal_mode=%s on unmigrated database; expected wal after migration", health.JournalMode))
			}
		}
	}

	// --- Backup readiness ---
	bkDirOK := false
	if fi, err := os.Lstat(cfg.BackupDir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			add("backup", "backup-dir", statusWarn, fmt.Sprintf("backup directory %s does not exist yet", cfg.BackupDir))
		} else {
			add("backup", "backup-dir", statusFail, fmt.Sprintf("stat backup directory: %v", err))
		}
	} else if fi.Mode()&os.ModeSymlink != 0 {
		add("backup", "backup-dir", statusFail, "backup directory must not be a symlink")
	} else if !fi.IsDir() {
		add("backup", "backup-dir", statusFail, "backup-dir path is not a directory")
	} else {
		bkDirOK = true
		if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
			add("backup", "backup-dir", statusWarn, fmt.Sprintf("backup directory permissions %04o are wider than 0700 (SA-06)", fi.Mode().Perm()))
		} else {
			add("backup", "backup-dir", statusPass, fmt.Sprintf("backup directory present (%s)", cfg.BackupDir))
		}
	}

	if bkDirOK {
		checkDoctorBackups(cfg, now, add)
	}

	return rep
}

func checkDoctorBackups(cfg *Config, now time.Time, add func(category, name string, st checkStatus, summary string)) {
	entries, err := listBackups(cfg.BackupDir)
	if err != nil {
		add("backup", "backup-freshness", statusFail, fmt.Sprintf("list backups: %v", err))
		return
	}

	interval := cfg.BackupInterval
	if interval == 0 {
		interval = 24 * time.Hour
	}
	limit := interval + 2*time.Hour

	var newestPath string
	var newestManifest *Manifest
	var manifestErr error
	futureCount := 0
	for _, e := range entries {
		if e.at.After(now) {
			futureCount++
			continue
		}
		mf, err := readManifest(e.path + ".manifest.json")
		if err != nil {
			newestPath = e.path
			manifestErr = err
			break
		}
		if mf.Reason == "pre-restore" {
			continue
		}
		newestPath = e.path
		newestManifest = mf
		break
	}

	switch {
	case manifestErr != nil:
		add("backup", "backup-freshness", statusFail, fmt.Sprintf("newest backup %s manifest error: %v", filepath.Base(newestPath), manifestErr))
	case newestPath == "":
		msg := fmt.Sprintf("no non-pre-restore backups found (total files: %d)", len(entries))
		if futureCount > 0 {
			msg += fmt.Sprintf("; %d backup(s) timestamped in the future", futureCount)
		}
		add("backup", "backup-freshness", statusWarn, msg)
	default:
		age := now.Sub(newestManifest.CreatedAt).Round(time.Second)
		switch {
		case newestManifest.Integrity != "ok":
			add("backup", "backup-freshness", statusFail, fmt.Sprintf("newest backup %s recorded integrity_check=%q", filepath.Base(newestPath), newestManifest.Integrity))
		case newestManifest.Ledger.Status == "failed":
			add("backup", "backup-freshness", statusFail, fmt.Sprintf("newest backup %s recorded ledger failure", filepath.Base(newestPath)))
		case age > limit:
			add("backup", "backup-freshness", statusFail, fmt.Sprintf("newest backup %s is stale (age %s > limit %s, total backups: %d)", filepath.Base(newestPath), age, limit, len(entries)))
		case futureCount > 0:
			add("backup", "backup-freshness", statusWarn, fmt.Sprintf("newest backup %s age %s <= %s (total backups: %d), but %d future-dated backup(s) found", filepath.Base(newestPath), age, limit, len(entries), futureCount))
		default:
			add("backup", "backup-freshness", statusPass, fmt.Sprintf("newest backup %s age %s <= %s (total backups: %d, encrypted=%t)", filepath.Base(newestPath), age, limit, len(entries), newestManifest.Encrypted))
		}
	}

	anchorPath := RollbackAnchorPath(cfg.BackupDir)
	exists, err := inspectRollbackAnchorPath(anchorPath)
	if err != nil {
		add("backup", "rollback-anchor", statusFail, err.Error())
	} else if exists {
		if a, err := LoadRollbackAnchor(anchorPath, cfg.BackupKey); err != nil {
			add("backup", "rollback-anchor", statusFail, fmt.Sprintf("rollback anchor invalid: %v", err))
		} else {
			add("backup", "rollback-anchor", statusPass, fmt.Sprintf("rollback anchor valid (backup_seq=%d)", a.BackupSeq))
		}
	} else if len(cfg.BackupKey) > 0 && len(entries) > 0 {
		add("backup", "rollback-anchor", statusWarn, "backup-key is set and backups exist, but rollback anchor file is absent")
	} else {
		add("backup", "rollback-anchor", statusPass, "rollback anchor not present yet")
	}

	staleDirs := countStaleBackupWorkDirs(cfg.BackupDir)
	if staleDirs > 0 {
		add("backup", "stale-work-dirs", statusWarn, fmt.Sprintf("%d leftover %s* work director(y/ies) in backup-dir", staleDirs, tempDirPrefix))
	} else {
		add("backup", "stale-work-dirs", statusPass, "no stale backup work directories")
	}
}

func countStaleBackupWorkDirs(dir string) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), tempDirPrefix) {
			n++
		}
	}
	return n
}

func writeDoctorText(w io.Writer, rep *doctorReport) {
	fmt.Fprintf(w, "circula doctor (%s): %s (pass=%d warn=%d fail=%d)\n",
		rep.CheckedAt.Format(time.RFC3339), rep.Status, rep.PassCount, rep.WarnCount, rep.FailCount)
	for _, c := range rep.Checks {
		fmt.Fprintf(w, "[%s] %s/%s: %s\n", c.Status, c.Category, c.Name, c.Summary)
	}
	fmt.Fprintf(w, "\nsecrets:\n")
	for _, d := range secretDefs {
		fmt.Fprintf(w, "  %s = %s\n", d.name, rep.Secrets[d.name])
	}
	fmt.Fprintf(w, "\naudit trust notice: %s\n", rep.AuditTrustNotice)
}
