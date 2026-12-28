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
	"regexp"
	"runtime"
	"strings"
	"time"
)

func init() {
	extraCommands["diag-report"] = cmdDiagReport
	extraUsage = append(extraUsage, "  diag-report [-out FILE] [-for-serve]  privacy-preserving redacted JSON diagnostic bundle (read-only)")
}

type diagRuntimeInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

type diagConfigSummary struct {
	ForServe bool                `json:"for_serve"`
	Settings []configSettingView `json:"settings"`
	Secrets  map[string]string   `json:"secrets"`
}

type diagReport struct {
	SchemaVersion     int               `json:"schema_version"`
	GeneratedAt       time.Time         `json:"generated_at"`
	Runtime           diagRuntimeInfo   `json:"runtime"`
	Config            diagConfigSummary `json:"config"`
	Doctor            *doctorReport     `json:"doctor"`
	DBCheck           *dbCheckReport    `json:"db_check"`
	Storage           *storageReport    `json:"storage"`
	PrivacyGuarantees []string          `json:"privacy_guarantees"`
	AuditTrustNotice  string            `json:"audit_trust_notice"`
}

var (
	// Aligned with internal/logx redaction patterns (SEC-020, OPS-032).
	diagEmailPattern  = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b`)
	diagPhonePattern  = regexp.MustCompile(`\+\d[\d ().-]{6,}\d`)
	diagTokenPattern  = regexp.MustCompile(`\b(inv|cir)_[A-Za-z0-9_-]{8,}`)
	diagBearerPattern = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
)

var diagPathSettingKeys = map[string]bool{
	"database":                   true,
	"backup-dir":                 true,
	"state-dir":                  true,
	"export-spool-dir":           true,
	"password-denylist-file":     true,
	"setup-secret-file":          true,
	"metrics-token-file":         true,
	"mfa-secret-file":            true,
	"backup-encryption-key-file": true,
	"audit-anchor-key-file":      true,
	"backup-key-file":            true,
	"tls-cert-file":              true,
	"tls-key-file":               true,
	"audit-mirror-file":          true,
}

func redactPathSummary(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	return "<path:" + filepath.Base(filepath.Clean(p)) + ">"
}

func redactConfigSettingsForDiag(cfg *Config, vals map[string]resolved) []configSettingView {
	views := buildConfigSettingsView(cfg, vals)
	for i := range views {
		if views[i].Set && diagPathSettingKeys[views[i].Key] {
			views[i].Value = redactPathSummary(views[i].Value)
		}
	}
	return views
}

func sanitizePathsInString(s string, paths ...string) string {
	out := s
	for _, p := range paths {
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if clean == "." || clean == string(filepath.Separator) {
			continue
		}
		out = strings.ReplaceAll(out, clean, redactPathSummary(clean))
	}
	return out
}

func cmdDiagReport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var outFile string
	var forServe bool
	fs := newFlagSet("diag-report", stderr)
	sf := bindSettingFlags(fs)
	fs.StringVar(&outFile, "out", "", "write JSON diagnostic bundle to a new file (0600, refuses overwrite and symlinks)")
	fs.BoolVar(&forServe, "for-serve", false, "evaluate serve-mode configuration requirements")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs("diag-report", fs.Args(), stderr) {
		return exitUsage
	}
	cfg, vals, err := sf.Resolve(os.LookupEnv, forServe)
	if err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	now := time.Now().UTC()
	rep := buildDiagReport(ctx, cfg, vals, forServe, now)
	if err := emitDiagReport(rep, cfg, outFile, stdout); err != nil {
		fmt.Fprintf(stderr, "circula: diag-report: %v\n", err)
		return exitFailure
	}
	return exitOK
}

func buildDiagReport(ctx context.Context, cfg *Config, vals map[string]resolved, forServe bool, now time.Time) *diagReport {
	return buildDiagReportWithFSStats(ctx, cfg, vals, forServe, now, fsStats)
}

func buildDiagReportWithFSStats(ctx context.Context, cfg *Config, vals map[string]resolved, forServe bool, now time.Time, statFn func(string) volumeStats) *diagReport {
	doc := runDoctor(ctx, cfg, forServe, now)
	dbc, _ := runDBCheck(ctx, cfg, false, now)
	sto, _ := runStorageReport(ctx, cfg, storageReportOptions{
		WarnUsedPercent: defaultStorageWarnUsedPercent,
		Now:             now,
		FSStats:         statFn,
	})

	// Replace full host paths in sub-reports with clean basename summaries so
	// host directory layouts and usernames do not leak into support bundles.
	sensitivePaths := []string{
		cfg.Database,
		cfg.BackupDir,
		cfg.StateDir,
		cfg.ExportSpoolDir,
		cfg.TLSCertFile,
		cfg.TLSKeyFile,
		cfg.AuditMirrorFile,
		cfg.PasswordDenylistFile,
		filepath.Dir(cfg.Database),
	}
	if strings.TrimSpace(cfg.BackupDir) != "" {
		if bkParent := filepath.Dir(filepath.Clean(cfg.BackupDir)); bkParent != "" && bkParent != "." && bkParent != string(filepath.Separator) && filepath.Dir(bkParent) != bkParent {
			sensitivePaths = append(sensitivePaths, bkParent)
		}
	}
	for i := range doc.Checks {
		doc.Checks[i].Summary = sanitizePathsInString(doc.Checks[i].Summary, sensitivePaths...)
	}
	dbc.Database = redactPathSummary(dbc.Database)
	dbc.Error = sanitizePathsInString(dbc.Error, sensitivePaths...)
	dbc.WriterLock.Path = redactPathSummary(dbc.WriterLock.Path)
	dbc.WriterLock.Detail = sanitizePathsInString(dbc.WriterLock.Detail, sensitivePaths...)

	sto.Database.Path = redactPathSummary(sto.Database.Path)
	sto.Database.InspectError = sanitizePathsInString(sto.Database.InspectError, sensitivePaths...)
	sto.StateDir.Path = redactPathSummary(sto.StateDir.Path)
	sto.ExportSpool.Path = redactPathSummary(sto.ExportSpool.Path)
	sto.Volumes.DatabaseDir.Path = redactPathSummary(sto.Volumes.DatabaseDir.Path)
	sto.Volumes.DatabaseDir.Error = sanitizePathsInString(sto.Volumes.DatabaseDir.Error, sensitivePaths...)
	sto.Volumes.BackupDir.Path = redactPathSummary(sto.Volumes.BackupDir.Path)
	sto.Volumes.BackupDir.Error = sanitizePathsInString(sto.Volumes.BackupDir.Error, sensitivePaths...)
	sto.Backups.Dir = redactPathSummary(sto.Backups.Dir)
	sto.Backups.Error = sanitizePathsInString(sto.Backups.Error, sensitivePaths...)
	for i := range sto.Backups.Items {
		sto.Backups.Items[i].ManifestError = sanitizePathsInString(sto.Backups.Items[i].ManifestError, sensitivePaths...)
	}
	for i := range sto.Warnings {
		sto.Warnings[i] = sanitizePathsInString(sto.Warnings[i], sensitivePaths...)
	}
	for i := range sto.Errors {
		sto.Errors[i] = sanitizePathsInString(sto.Errors[i], sensitivePaths...)
	}

	return &diagReport{
		SchemaVersion: 1,
		GeneratedAt:   now.UTC(),
		Runtime: diagRuntimeInfo{
			Version:   version,
			Commit:    commit,
			BuildDate: date,
			GoVersion: runtime.Version(),
			OS:        runtime.GOOS,
			Arch:      runtime.GOARCH,
		},
		Config: diagConfigSummary{
			ForServe: forServe,
			Settings: redactConfigSettingsForDiag(cfg, vals),
			Secrets:  secretStatusMap(cfg),
		},
		Doctor:  doc,
		DBCheck: dbc,
		Storage: sto,
		PrivacyGuarantees: []string{
			"No configured secret values, encryption keys, signing keys, bearer tokens, password hashes, or MFA secrets are included.",
			"No member names, logins, email addresses, phone numbers, account balances, or transaction payloads are included.",
			"Strictly read-only: database, WAL, backups, and configuration files are never modified.",
			"Fail-closed redaction gate scans the serialized JSON before output and aborts on any suspected secret or PII pattern.",
		},
		AuditTrustNotice: auditTrustNotice,
	}
}

// checkDiagRedaction is the fail-closed redaction gate for diag-report. It
// scans serialized JSON bytes for any configured secret value, password hash
// prefix, Circula/bearer token, email-like string, or phone-like string. On
// any hit, it returns a category-only error without echoing sensitive data.
func checkDiagRedaction(serialized []byte, cfg *Config) error {
	if cfg != nil {
		secrets := []struct {
			name string
			val  string
		}{
			{"setup-secret", cfg.SetupSecret},
			{"metrics-token", cfg.MetricsToken},
			{"backup-key", string(cfg.BackupKey)},
			{"mfa-secret", string(cfg.MFASecret)},
			{"backup-encryption-key", string(cfg.BackupEncryptionKey)},
			{"audit-anchor-key", string(cfg.AuditAnchorKey)},
		}
		for _, s := range secrets {
			if s.val == "" {
				continue
			}
			if bytes.Contains(serialized, []byte(s.val)) {
				return fmt.Errorf("redaction gate refused output: configured secret %q detected in diagnostic bundle", s.name)
			}
			if enc, err := json.Marshal(s.val); err == nil && len(enc) > 2 {
				escaped := enc[1 : len(enc)-1]
				if bytes.Contains(serialized, escaped) {
					return fmt.Errorf("redaction gate refused output: encoded secret %q detected in diagnostic bundle", s.name)
				}
			}
		}
	}

	for _, prefix := range [][]byte{[]byte("$argon2id$"), []byte("$argon2i$"), []byte("$2a$"), []byte("$2b$")} {
		if bytes.Contains(serialized, prefix) {
			return errors.New("redaction gate refused output: password hash prefix detected in diagnostic bundle")
		}
	}
	if diagTokenPattern.Match(serialized) {
		return errors.New("redaction gate refused output: bearer/invitation token pattern detected in diagnostic bundle")
	}
	if diagBearerPattern.Match(serialized) {
		return errors.New("redaction gate refused output: authorization header credential pattern detected in diagnostic bundle")
	}
	if diagEmailPattern.Match(serialized) {
		return errors.New("redaction gate refused output: email-like PII pattern detected in diagnostic bundle")
	}
	if diagPhonePattern.Match(serialized) {
		return errors.New("redaction gate refused output: phone-like PII pattern detected in diagnostic bundle")
	}
	return nil
}

func emitDiagReport(rep *diagReport, cfg *Config, outFile string, stdout io.Writer) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		return fmt.Errorf("encode diagnostic bundle: %w", err)
	}
	serialized := buf.Bytes()

	// Fail closed BEFORE touching stdout or creating any output file.
	if err := checkDiagRedaction(serialized, cfg); err != nil {
		return err
	}

	if strings.TrimSpace(outFile) == "" {
		_, err := stdout.Write(serialized)
		return err
	}

	cleanOut := filepath.Clean(outFile)
	if err := writeExclusivePrivateFile(cleanOut, serialized); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "diagnostic report written to %s (%d bytes)\n", cleanOut, len(serialized))
	return nil
}

// writeExclusivePrivateFile writes data to a new regular file at path (mode
// 0600), refusing symlinked parent directories, symlinks at path, and existing
// files (O_CREATE|O_EXCL). Any partial file is removed on write error.
func writeExclusivePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	pfi, err := os.Lstat(dir) // #nosec G703 -- operator-supplied output directory; Lstat does not follow symlinks.
	if err != nil {
		return fmt.Errorf("output directory %s: %w", dir, err)
	}
	if pfi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlinked output directory %s", dir)
	}
	if !pfi.IsDir() {
		return fmt.Errorf("output parent %s is not a directory", dir)
	}
	if _, err := os.Lstat(path); err == nil { // #nosec G703 -- reject existing file or symlink before opening.
		return fmt.Errorf("refusing to overwrite existing path or symlink %s", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("stat output path %s: %w", path, err)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|overwriteOpenFlags, 0o600) // #nosec G703 -- exclusively created new private file verified above.
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	complete := false
	defer func() {
		if !complete {
			_ = f.Close()
			_ = os.Remove(path)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	complete = true
	return nil
}
