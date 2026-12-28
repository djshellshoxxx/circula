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
	"strings"
	"time"
)

const (
	defaultStorageWarnUsedPercent = 80       // matches CirculaVolumeUsageHigh (OPS-015)
	exportSpoolCapBytes           = 64 << 20 // 64 MiB export spool cap (FR-095, BR-06)
)

func init() {
	extraCommands["storage-report"] = cmdStorageReport
	extraUsage = append(extraUsage, "  storage-report [-warn-used-percent N] [-json]  read-only storage utilization and backup inventory")
}

type storageDatabaseInfo struct {
	Path               string  `json:"path"`
	Exists             bool    `json:"exists"`
	DBBytes            int64   `json:"db_bytes"`
	WALBytes           int64   `json:"wal_bytes"`
	SHMBytes           int64   `json:"shm_bytes"`
	JournalBytes       int64   `json:"journal_bytes"`
	TotalOnDiskBytes   int64   `json:"total_on_disk_bytes"`
	PageSize           int64   `json:"page_size"`
	PageCount          int64   `json:"page_count"`
	FreelistCount      int64   `json:"freelist_count"`
	StorageBytes       int64   `json:"storage_bytes"`
	FreelistBytes      int64   `json:"freelist_bytes"`
	FreelistRatio      float64 `json:"freelist_ratio"`
	InterruptedRestore bool    `json:"interrupted_restore"`
	InspectError       string  `json:"inspect_error,omitempty"`
}

type storageStateDirInfo struct {
	Path          string `json:"path"`
	Exists        bool   `json:"exists"`
	WebKeyPresent bool   `json:"web_key_present"`
	WebKeyBytes   int64  `json:"web_key_bytes"`
}

type storageExportSpoolInfo struct {
	Path        string  `json:"path"`
	Exists      bool    `json:"exists"`
	Bytes       int64   `json:"bytes"`
	FileCount   int     `json:"file_count"`
	CapBytes    int64   `json:"cap_bytes"`
	UsedPercent float64 `json:"used_percent"`
}

type storageVolumesInfo struct {
	DatabaseDir volumeStats `json:"database_dir"`
	BackupDir   volumeStats `json:"backup_dir"`
}

type backupInventoryItem struct {
	Name            string    `json:"name"`
	Timestamp       time.Time `json:"timestamp"`
	Bytes           int64     `json:"bytes"`
	Reason          string    `json:"reason,omitempty"`
	Encrypted       bool      `json:"encrypted"`
	Signed          bool      `json:"signed"`
	SchemaVersion   int       `json:"schema_version,omitempty"`
	Integrity       string    `json:"integrity_check,omitempty"`
	LedgerStatus    string    `json:"ledger_status,omitempty"`
	AgeSeconds      int64     `json:"age_seconds"`
	Age             string    `json:"age"`
	ManifestPresent bool      `json:"manifest_present"`
	ManifestError   string    `json:"manifest_error,omitempty"`
	AnchorPresent   bool      `json:"anchor_present"`
}

type backupInventorySummary struct {
	TotalCount            int   `json:"total_count"`
	TotalBytes            int64 `json:"total_bytes"`
	PreRestoreCount       int   `json:"pre_restore_count"`
	PreRestoreBytes       int64 `json:"pre_restore_bytes"`
	RestoreRecordCount    int   `json:"restore_record_count"`
	OrphanFileCount       int   `json:"orphan_file_count"`
	StaleWorkDirCount     int   `json:"stale_work_dir_count"`
	RollbackAnchorPresent bool  `json:"rollback_anchor_present"`
	RollbackAnchorValid   bool  `json:"rollback_anchor_valid"`
	RollbackAnchorSeq     int64 `json:"rollback_anchor_seq,omitempty"`
}

type storageBackupsInfo struct {
	Dir      string                 `json:"dir"`
	Exists   bool                   `json:"exists"`
	Readable bool                   `json:"readable"`
	Error    string                 `json:"error,omitempty"`
	Summary  backupInventorySummary `json:"summary"`
	Items    []backupInventoryItem  `json:"items"`
}

type storageReport struct {
	CheckedAt       time.Time              `json:"checked_at"`
	WarnUsedPercent int                    `json:"warn_used_percent"`
	Status          string                 `json:"status"` // "ok", "warning", "error"
	Warnings        []string               `json:"warnings,omitempty"`
	Errors          []string               `json:"errors,omitempty"`
	Database        storageDatabaseInfo    `json:"database"`
	StateDir        storageStateDirInfo    `json:"state_dir"`
	ExportSpool     storageExportSpoolInfo `json:"export_spool"`
	Volumes         storageVolumesInfo     `json:"volumes"`
	Backups         storageBackupsInfo     `json:"backups"`
}

type storageReportOptions struct {
	WarnUsedPercent int
	Now             time.Time
	FSStats         func(string) volumeStats
}

func cmdStorageReport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var warnPct int
	var asJSON bool
	cfg, rest, code, done := resolveFlags("storage-report", args, stderr, func(fs *flag.FlagSet) {
		fs.IntVar(&warnPct, "warn-used-percent", defaultStorageWarnUsedPercent, "exit 1 if volume usage exceeds this percentage (1-100; default 80)")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("storage-report", rest, stderr) {
		return exitUsage
	}
	if warnPct < 1 || warnPct > 100 {
		fmt.Fprintln(stderr, "circula: storage-report: -warn-used-percent must be between 1 and 100")
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	rep, exitCode := runStorageReport(ctx, cfg, storageReportOptions{
		WarnUsedPercent: warnPct,
		Now:             time.Now().UTC(),
		FSStats:         fsStats,
	})
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		writeStorageReportText(stdout, rep)
	}
	return exitCode
}

func runStorageReport(ctx context.Context, cfg *Config, opts storageReportOptions) (*storageReport, int) {
	if opts.WarnUsedPercent <= 0 {
		opts.WarnUsedPercent = defaultStorageWarnUsedPercent
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}
	if opts.FSStats == nil {
		opts.FSStats = fsStats
	}
	now := opts.Now.UTC()

	rep := &storageReport{
		CheckedAt:       now,
		WarnUsedPercent: opts.WarnUsedPercent,
		Status:          "ok",
		Database: storageDatabaseInfo{
			Path:         cfg.Database,
			DBBytes:      fileSizeIfRegular(cfg.Database),
			WALBytes:     fileSizeIfRegular(cfg.Database + "-wal"),
			SHMBytes:     fileSizeIfRegular(cfg.Database + "-shm"),
			JournalBytes: fileSizeIfRegular(cfg.Database + "-journal"),
		},
		StateDir: storageStateDirInfo{
			Path: cfg.StateDir,
		},
		ExportSpool: storageExportSpoolInfo{
			Path:     cfg.ExportSpoolDir,
			CapBytes: exportSpoolCapBytes,
		},
		Backups: storageBackupsInfo{
			Dir:   cfg.BackupDir,
			Items: []backupInventoryItem{},
		},
	}
	rep.Database.TotalOnDiskBytes = rep.Database.DBBytes + rep.Database.WALBytes + rep.Database.SHMBytes + rep.Database.JournalBytes

	// Database read-only page/freelist metrics.
	if fi, err := os.Lstat(cfg.Database); err == nil && fi.Mode().IsRegular() {
		rep.Database.Exists = true
		if err := checkInterruptedRestore(ctx, cfg.Database); err != nil {
			rep.Database.InterruptedRestore = true
			rep.Database.InspectError = err.Error()
		} else if health, err := inspectDBHealthAt(ctx, cfg.Database, now); err != nil {
			rep.Database.InspectError = err.Error()
		} else {
			rep.Database.PageSize = health.PageSize
			rep.Database.PageCount = health.PageCount
			rep.Database.FreelistCount = health.FreelistCount
			rep.Database.StorageBytes = health.StorageBytes
			rep.Database.FreelistBytes = health.FreelistBytes
			if health.PageCount > 0 {
				rep.Database.FreelistRatio = float64(health.FreelistCount) / float64(health.PageCount)
			}
		}
	}

	// State dir & web signing key.
	if cfg.StateDir != "" {
		if fi, err := os.Stat(cfg.StateDir); err == nil && fi.IsDir() {
			rep.StateDir.Exists = true
			keyPath := filepath.Join(cfg.StateDir, webKeyFile)
			if kfi, kerr := os.Lstat(keyPath); kerr == nil && kfi.Mode().IsRegular() {
				rep.StateDir.WebKeyPresent = true
				rep.StateDir.WebKeyBytes = kfi.Size()
			}
		}
	}

	// Export spool dir usage vs 64 MiB cap.
	if cfg.ExportSpoolDir != "" {
		if fi, err := os.Stat(cfg.ExportSpoolDir); err == nil && fi.IsDir() {
			rep.ExportSpool.Exists = true
			if ents, rerr := os.ReadDir(cfg.ExportSpoolDir); rerr == nil {
				for _, e := range ents {
					if e.IsDir() {
						continue
					}
					if info, ierr := e.Info(); ierr == nil && info.Mode().IsRegular() {
						rep.ExportSpool.FileCount++
						rep.ExportSpool.Bytes += info.Size()
					}
				}
			}
			rep.ExportSpool.UsedPercent = float64(rep.ExportSpool.Bytes) / float64(exportSpoolCapBytes) * 100.0
		}
	}

	// Filesystem capacity stats for DB dir and backup dir.
	dbDir := filepath.Dir(cfg.Database)
	rep.Volumes.DatabaseDir = opts.FSStats(dbDir)
	bkStatPath := cfg.BackupDir
	if _, err := os.Lstat(bkStatPath); errors.Is(err, fs.ErrNotExist) {
		bkStatPath = filepath.Dir(cfg.BackupDir)
	}
	rep.Volumes.BackupDir = opts.FSStats(bkStatPath)

	checkVolume := func(label string, vs volumeStats) {
		if vs.Supported && vs.UsedPercent > float64(opts.WarnUsedPercent) {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s volume (%s) is %.1f%% full (exceeds %d%% threshold)", label, vs.Path, vs.UsedPercent, opts.WarnUsedPercent))
		}
	}
	checkVolume("database", rep.Volumes.DatabaseDir)
	checkVolume("backup", rep.Volumes.BackupDir)

	// Backup inventory.
	inspectBackupInventory(cfg, now, &rep.Backups)
	if !rep.Backups.Readable && rep.Backups.Error != "" {
		rep.Errors = append(rep.Errors, rep.Backups.Error)
	}

	switch {
	case len(rep.Errors) > 0:
		rep.Status = "error"
		return rep, exitFailure
	case len(rep.Warnings) > 0:
		rep.Status = "warning"
		return rep, exitFailure
	default:
		return rep, exitOK
	}
}

func inspectBackupInventory(cfg *Config, now time.Time, out *storageBackupsInfo) {
	fi, err := os.Lstat(cfg.BackupDir) // #nosec G703 -- operator-configured backup directory.
	if errors.Is(err, fs.ErrNotExist) {
		out.Exists = false
		out.Readable = true
		return
	}
	if err != nil {
		out.Error = fmt.Sprintf("stat backup-dir %s: %v", cfg.BackupDir, err)
		return
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		out.Exists = true
		out.Error = fmt.Sprintf("backup-dir %s must not be a symlink", cfg.BackupDir)
		return
	}
	if !fi.IsDir() {
		out.Exists = true
		out.Error = fmt.Sprintf("backup-dir %s is not a directory", cfg.BackupDir)
		return
	}
	out.Exists = true

	dirEntries, err := os.ReadDir(cfg.BackupDir)
	if err != nil {
		out.Error = fmt.Sprintf("read backup-dir %s: %v", cfg.BackupDir, err)
		return
	}
	out.Readable = true

	backups, err := listBackups(cfg.BackupDir)
	if err != nil {
		out.Readable = false
		out.Error = fmt.Sprintf("list backups in %s: %v", cfg.BackupDir, err)
		return
	}

	knownFiles := map[string]bool{
		rollbackAnchorFile:           true,
		rollbackAnchorFile + ".lock": true,
	}

	for _, e := range backups {
		base := filepath.Base(e.path)
		knownFiles[base] = true
		knownFiles[base+".manifest.json"] = true
		knownFiles[base+".anchor.json"] = true

		size := fileSizeIfRegular(e.path)
		item := backupInventoryItem{
			Name:      base,
			Timestamp: e.at.UTC(),
			Bytes:     size,
			Encrypted: strings.HasSuffix(base, encryptedSuffix),
		}

		mfPath := e.path + ".manifest.json"
		if _, merr := os.Lstat(mfPath); merr == nil {
			item.ManifestPresent = true
			if mf, rerr := readManifest(mfPath); rerr != nil {
				item.ManifestError = rerr.Error()
			} else {
				item.Timestamp = mf.CreatedAt.UTC()
				item.Reason = mf.Reason
				item.Encrypted = mf.Encrypted
				item.Signed = mf.HMAC != ""
				item.SchemaVersion = mf.SchemaVersion
				item.Integrity = mf.Integrity
				item.LedgerStatus = mf.Ledger.Status
			}
		} else {
			out.Summary.OrphanFileCount++
		}

		if _, aerr := os.Lstat(e.path + ".anchor.json"); aerr == nil {
			item.AnchorPresent = true
		}

		age := now.Sub(item.Timestamp).Round(time.Second)
		item.AgeSeconds = int64(age / time.Second)
		item.Age = age.String()

		out.Items = append(out.Items, item)
		out.Summary.TotalCount++
		out.Summary.TotalBytes += size
		if item.Reason == "pre-restore" {
			out.Summary.PreRestoreCount++
			out.Summary.PreRestoreBytes += size
		}
	}

	for _, de := range dirEntries {
		name := de.Name()
		if de.IsDir() {
			if strings.HasPrefix(name, tempDirPrefix) {
				out.Summary.StaleWorkDirCount++
			}
			continue
		}
		if strings.HasPrefix(name, "restore-") && strings.HasSuffix(name, ".json") {
			out.Summary.RestoreRecordCount++
			continue
		}
		if !knownFiles[name] {
			out.Summary.OrphanFileCount++
		}
	}

	anchorPath := RollbackAnchorPath(cfg.BackupDir)
	if exists, err := inspectRollbackAnchorPath(anchorPath); err == nil && exists {
		out.Summary.RollbackAnchorPresent = true
		if a, lerr := LoadRollbackAnchor(anchorPath, cfg.BackupKey); lerr == nil {
			out.Summary.RollbackAnchorValid = true
			out.Summary.RollbackAnchorSeq = a.BackupSeq
		}
	}
}

func writeStorageReportText(w io.Writer, rep *storageReport) {
	fmt.Fprintf(w, "circula storage-report (%s): %s (warn_used_percent=%d%%)\n",
		rep.CheckedAt.Format(time.RFC3339), rep.Status, rep.WarnUsedPercent)
	fmt.Fprintf(w, "database: %s (db=%d wal=%d shm=%d journal=%d total=%d bytes; storage=%d freelist=%d [%.2f%%])\n",
		rep.Database.Path, rep.Database.DBBytes, rep.Database.WALBytes, rep.Database.SHMBytes, rep.Database.JournalBytes,
		rep.Database.TotalOnDiskBytes, rep.Database.StorageBytes, rep.Database.FreelistBytes, rep.Database.FreelistRatio*100)
	fmt.Fprintf(w, "state_dir: %s (web_key_present=%t bytes=%d)\n",
		rep.StateDir.Path, rep.StateDir.WebKeyPresent, rep.StateDir.WebKeyBytes)
	fmt.Fprintf(w, "export_spool: %s (files=%d bytes=%d / %d [%.2f%%])\n",
		rep.ExportSpool.Path, rep.ExportSpool.FileCount, rep.ExportSpool.Bytes, rep.ExportSpool.CapBytes, rep.ExportSpool.UsedPercent)

	printVol := func(label string, v volumeStats) {
		if v.Supported {
			fmt.Fprintf(w, "volume (%s): %s used=%.1f%% (used=%d avail=%d total=%d bytes)\n",
				label, v.Path, v.UsedPercent, v.UsedBytes, v.AvailableBytes, v.TotalBytes)
		} else {
			fmt.Fprintf(w, "volume (%s): %s unsupported (%s)\n", label, v.Path, v.Error)
		}
	}
	printVol("database_dir", rep.Volumes.DatabaseDir)
	printVol("backup_dir", rep.Volumes.BackupDir)

	s := rep.Backups.Summary
	fmt.Fprintf(w, "\nbackup inventory (%s): count=%d total_bytes=%d pre_restore=%d (%d bytes) restore_records=%d orphans=%d stale_work_dirs=%d rollback_anchor=%t (valid=%t seq=%d)\n",
		rep.Backups.Dir, s.TotalCount, s.TotalBytes, s.PreRestoreCount, s.PreRestoreBytes, s.RestoreRecordCount,
		s.OrphanFileCount, s.StaleWorkDirCount, s.RollbackAnchorPresent, s.RollbackAnchorValid, s.RollbackAnchorSeq)
	for _, it := range rep.Backups.Items {
		fmt.Fprintf(w, "  - %s | %s | %d B | reason=%s | enc=%t | signed=%t | schema=v%d | integrity=%s | ledger=%s | age=%s | manifest=%t | anchor=%t\n",
			it.Name, it.Timestamp.Format(time.RFC3339), it.Bytes, it.Reason, it.Encrypted, it.Signed,
			it.SchemaVersion, it.Integrity, it.LedgerStatus, it.Age, it.ManifestPresent, it.AnchorPresent)
	}
	for _, warn := range rep.Warnings {
		fmt.Fprintf(w, "WARN: %s\n", warn)
	}
	for _, errMsg := range rep.Errors {
		fmt.Fprintf(w, "ERROR: %s\n", errMsg)
	}
}
