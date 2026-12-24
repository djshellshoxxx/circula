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

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func init() {
	extraCommands["export"] = cmdExport
	extraUsage = append(extraUsage, "  export -network X -scope S -out FILE.zip -operator NAME -reason TEXT [-format json|csv] [-session ID] [-json]  break-glass scoped network data export (audited)")
}

const exportUsage = `usage: circula export -network ID_OR_SLUG -scope ledger|members|audit|full -out FILE.zip [-format json|csv] -operator NAME -reason "WHY" [-session ID] [-json]`

type cliExportReport struct {
	Output           string            `json:"output"`
	Verified         bool              `json:"verified"`
	Manifest         *service.Manifest `json:"manifest"`
	AuditTrustNotice string            `json:"audit_trust_notice"`
}

func validCLIExportScope(s string) bool {
	switch service.ExportScope(s) {
	case service.ExportLedger, service.ExportMembers, service.ExportAudit, service.ExportFull:
		return true
	default:
		return false
	}
}

func checkExportOutputTarget(outPath string) error {
	dir := filepath.Dir(outPath)
	pfi, err := os.Lstat(dir) // #nosec G703 -- operator-supplied export output directory; Lstat does not follow symlinks.
	if err != nil {
		return fmt.Errorf("output directory %s: %w", dir, err)
	}
	if pfi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlinked output directory %s", dir)
	}
	if !pfi.IsDir() {
		return fmt.Errorf("output parent %s is not a directory", dir)
	}
	if _, err := os.Lstat(outPath); err == nil { // #nosec G703 -- refuse existing output file or symlink before streaming.
		return fmt.Errorf("refusing to overwrite existing path or symlink %s", outPath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("stat output path %s: %w", outPath, err)
	}
	return nil
}

func cmdExport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network, scope, format, outPath, operator, reason, session string
	var asJSON bool
	cfg, rest, code, done := resolveFlags("export", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "target network id or slug (required; single network only)")
		fs.StringVar(&scope, "scope", "", "export scope: ledger, members, audit or full (required)")
		fs.StringVar(&format, "format", "json", "export format: json or csv (default json)")
		fs.StringVar(&outPath, "out", "", "destination .zip archive path (required; must not exist)")
		fs.StringVar(&operator, "operator", "", "operator label recorded in the audit log (required)")
		fs.StringVar(&reason, "reason", "", "documented reason recorded in the audit log (required)")
		fs.StringVar(&session, "session", "", "optional live break-glass session id (required when >1 live session exists)")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("export", rest, stderr) {
		return exitUsage
	}
	if strings.TrimSpace(network) == "" || strings.TrimSpace(scope) == "" || strings.TrimSpace(outPath) == "" ||
		strings.TrimSpace(operator) == "" || strings.TrimSpace(reason) == "" {
		fmt.Fprintln(stderr, exportUsage)
		fmt.Fprintln(stderr, "circula: export: -network, -scope, -out, -operator and -reason are required")
		return exitUsage
	}
	if !validCLIExportScope(scope) {
		fmt.Fprintf(stderr, "circula: export: invalid -scope %q (must be ledger, members, audit or full)\n", scope)
		return exitUsage
	}
	if format != string(service.FormatJSON) && format != string(service.FormatCSV) {
		fmt.Fprintf(stderr, "circula: export: invalid -format %q (must be json or csv)\n", format)
		return exitUsage
	}

	cleanOut := filepath.Clean(outPath)
	if err := checkExportOutputTarget(cleanOut); err != nil {
		fmt.Fprintf(stderr, "circula: export: %v\n", err)
		return exitFailure
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()
	svc, release, code := openOperatorService(ctx, cfg, "export", stderr)
	if release == nil {
		return code
	}
	defer release()

	man, err := writeVerifiedOperatorExport(ctx, svc, cleanOut, domain.OperatorActor("cli-export", operator), service.OperatorExportInput{
		Network:             network,
		Scope:               service.ExportScope(scope),
		Format:              service.ExportFormat(format),
		Reason:              reason,
		BreakGlassSessionID: session,
	})
	if err != nil {
		fmt.Fprintf(stderr, "circula: export: %v\n", err)
		return exitFailure
	}

	rep := cliExportReport{
		Output:           cleanOut,
		Verified:         true,
		Manifest:         man,
		AuditTrustNotice: auditTrustNotice,
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return exitOK
	}
	writeCLIExportText(stdout, rep)
	return exitOK
}

// writeVerifiedOperatorExport streams the break-glass export into a private
// temporary archive in filepath.Dir(dest), verifies the completed archive with
// verifyExportPackage, and atomically installs it at dest without replacing
// any existing path. Any error removes the temporary file cleanly.
func writeVerifiedOperatorExport(ctx context.Context, svc *service.Service, dest string, actor domain.Actor, in service.OperatorExportInput) (*service.Manifest, error) {
	if err := checkExportOutputTarget(dest); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".circula-export-*.zip.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temp export archive: %w", err)
	}
	tmpPath := tmp.Name()
	installed := false
	defer func() {
		if !installed {
			_ = os.Remove(tmpPath) // #nosec G703 -- exclusively created temporary archive owned by this call.
		}
	}()
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o600); err != nil {
			_ = tmp.Close()
			return nil, fmt.Errorf("chmod temp export archive: %w", err)
		}
	}

	zs := service.NewZipSink(tmp)
	man, expErr := svc.OperatorExport(ctx, actor, in, zs)
	closeZipErr := zs.Close()
	if expErr != nil {
		_ = tmp.Close()
		return nil, expErr
	}
	if closeZipErr != nil {
		_ = tmp.Close()
		return nil, fmt.Errorf("finalize zip archive: %w", closeZipErr)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return nil, fmt.Errorf("sync export archive: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return nil, fmt.Errorf("close export archive: %w", err)
	}

	// Verify the completed zip archive against manifest.json before installing.
	problems, _, err := verifyExportPackage(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("export verification failed: %w", err)
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("export verification failed (%d problem(s)): %s", len(problems), strings.Join(problems, "; "))
	}

	// Re-check target (non-symlink / non-existing) and atomically install without replace.
	if err := checkExportOutputTarget(dest); err != nil {
		return nil, err
	}
	if err := renameNoReplace(tmpPath, dest); err != nil {
		return nil, fmt.Errorf("install export archive %s: %w", dest, err)
	}
	installed = true
	return man, nil
}

func writeCLIExportText(w io.Writer, rep cliExportReport) {
	m := rep.Manifest
	fmt.Fprintf(w, "export written: %s (verified=%t)\n", rep.Output, rep.Verified)
	fmt.Fprintf(w, "network_id: %s\n", m.NetworkID)
	fmt.Fprintf(w, "scope: %s\n", m.Scope)
	fmt.Fprintf(w, "format: %s\n", m.Format)
	fmt.Fprintf(w, "ledger_seq: %d\n", m.LedgerSeq)
	fmt.Fprintf(w, "files: %d\n", len(m.Files))
	if m.Reconciliation != nil {
		fmt.Fprintf(w, "reconciliation: entries=%d entry_sum=%d balance_total=%d\n",
			m.Reconciliation.Entries, m.Reconciliation.EntrySum, m.Reconciliation.BalanceTotal)
	}
	fmt.Fprintf(w, "audit_trust_notice: %s\n", rep.AuditTrustNotice)
}
