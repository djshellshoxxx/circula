package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/netimport"
)

func init() {
	extraCommands["import-network"] = func(ctx context.Context, args []string, stdout, stderr io.Writer) int {
		return runImportNetwork(ctx, nil, args, stdout, stderr)
	}
	extraUsage = append(extraUsage,
		"  import-network -archive <file.zip|dir>   verify and atomically import a full network export into an empty target network (GOV-022)")
}

type importNetworkOutput struct {
	OK             bool                      `json:"ok"`
	Mode           string                    `json:"mode"`
	NetworkID      string                    `json:"network_id,omitempty"`
	NetworkName    string                    `json:"network_name,omitempty"`
	NetworkSlug    string                    `json:"network_slug,omitempty"`
	NetworkStatus  string                    `json:"network_status,omitempty"`
	SchemaVersion  int                       `json:"schema_version,omitempty"`
	LedgerSeq      int64                     `json:"ledger_seq,omitempty"`
	Operator       string                    `json:"operator,omitempty"`
	Summary        *netimport.Summary        `json:"summary,omitempty"`
	Reconciliation *netimport.Reconciliation `json:"reconciliation,omitempty"`
	Error          string                    `json:"error,omitempty"`
	LifecycleError string                    `json:"lifecycle_import_error,omitempty"`
}

// runImportNetwork implements `circula import-network` (GOV-022): verifies a
// full JSON export archive (manifest, SHA-256 checksums, ledger reconciliation,
// and audit hash chain) and, unless -verify-only is set, atomically imports it
// into an empty target network inside the configured database.
//
// When cfg is non-nil, only command-specific flags are parsed from args; when
// cfg is nil, shared configuration flags/env/file settings are also resolved.
func runImportNetwork(ctx context.Context, cfg *Config, args []string, stdout, stderr io.Writer) int {
	var archive, networkName, networkSlug, operator string
	var verifyOnly, asJSON bool

	bindFlags := func(fs *flag.FlagSet) {
		fs.StringVar(&archive, "archive", "", "path to full JSON export .zip archive or unpacked directory (required)")
		fs.StringVar(&networkName, "network-name", "", "display name for the imported network (default: network slug)")
		fs.StringVar(&networkSlug, "network-slug", "", "unique slug for the imported network (default: derived from export)")
		fs.BoolVar(&verifyOnly, "verify-only", false, "verify archive integrity, ledger reconciliation, and audit chain without modifying any database")
		fs.StringVar(&operator, "operator", "", "operator label for platform audit attribution")
		fs.BoolVar(&asJSON, "json", false, "write machine-readable JSON output")
	}

	var rest []string
	var sf *settingsFlags
	fs := newFlagSet("import-network", stderr)
	if cfg == nil {
		sf = bindSettingFlags(fs)
	}
	bindFlags(fs)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	rest = fs.Args()

	mode := "import"
	if verifyOnly {
		mode = "verify-only"
	}

	writeResult := func(out importNetworkOutput) {
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(out)
			return
		}
		if !out.OK && (!verifyOnly || out.NetworkID == "") {
			return
		}
		if verifyOnly {
			fmt.Fprintf(stdout, "export verified: network %s (slug %s, status %s, schema v%d, ledger_seq %d)\n",
				out.NetworkID, out.NetworkSlug, out.NetworkStatus, out.SchemaVersion, out.LedgerSeq)
		} else {
			fmt.Fprintf(stdout, "imported network %s (name %q, slug %s, status %s, ledger_seq %d)\n",
				out.NetworkID, out.NetworkName, out.NetworkSlug, out.NetworkStatus, out.LedgerSeq)
		}
		if out.Summary != nil {
			fmt.Fprintf(stdout, "counts: members=%d accounts=%d listings=%d transactions=%d entries=%d disputes=%d policies=%d audit_events=%d signals=%d\n",
				out.Summary.Members, out.Summary.Accounts, out.Summary.Listings, out.Summary.Transactions,
				out.Summary.Entries, out.Summary.Disputes, out.Summary.Policies, out.Summary.AuditEvents, out.Summary.Signals)
		}
	}

	failWith := func(code int, msg string) int {
		fmt.Fprintf(stderr, "circula: import-network: %s\n", msg)
		if asJSON {
			writeResult(importNetworkOutput{OK: false, Mode: mode, Error: msg})
		}
		return code
	}

	if len(rest) > 0 {
		return failWith(exitUsage, fmt.Sprintf("unexpected arguments: %v (quote values that contain spaces; flags come before other words)", rest))
	}
	if strings.TrimSpace(archive) == "" {
		return failWith(exitUsage, "-archive is required")
	}
	if cfg == nil && !verifyOnly {
		var err error
		cfg, _, err = sf.Resolve(os.LookupEnv, false)
		if err != nil {
			return failWith(exitUsage, fmt.Sprintf("invalid configuration:\n%v", err))
		}
	}

	// Always verify the archive completely before touching any lock or DB.
	verified, err := netimport.VerifyArchive(archive, netimport.VerifyOptions{})
	if err != nil {
		return failWith(exitFailure, err.Error())
	}
	lifecycleErr := netimport.CheckImportLifecycle(verified)

	effectiveSlug := strings.TrimSpace(networkSlug)
	if effectiveSlug == "" {
		effectiveSlug = verified.DerivedSlug
	}
	effectiveName := strings.TrimSpace(networkName)
	if effectiveName == "" {
		effectiveName = effectiveSlug
	}

	if verifyOnly {
		summary := verified.Summary
		out := importNetworkOutput{
			OK:             lifecycleErr == nil,
			Mode:           mode,
			NetworkID:      verified.Manifest.NetworkID,
			NetworkName:    effectiveName,
			NetworkSlug:    effectiveSlug,
			NetworkStatus:  verified.DerivedStatus,
			SchemaVersion:  verified.Manifest.SchemaVersion,
			LedgerSeq:      verified.Manifest.LedgerSeq,
			Summary:        &summary,
			Reconciliation: verified.Manifest.Reconciliation,
		}
		if lifecycleErr != nil {
			out.Error = lifecycleErr.Error()
			out.LifecycleError = lifecycleErr.Error()
			writeResult(out)
			fmt.Fprintf(stderr, "circula: import-network: %s\n", out.Error)
			return exitFailure
		}
		writeResult(out)
		return exitOK
	}

	if lifecycleErr != nil {
		fmt.Fprintf(stderr, "circula: import-network: %s\n", lifecycleErr.Error())
		if asJSON {
			writeResult(importNetworkOutput{
				OK:             false,
				Mode:           mode,
				Error:          lifecycleErr.Error(),
				LifecycleError: lifecycleErr.Error(),
			})
		}
		return exitFailure
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()

	// Import writes to the target database; acquire the single-writer lock so
	// it never races with `serve` or another operator command (OPS-011).
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		if asJSON {
			writeResult(importNetworkOutput{OK: false, Mode: mode, Error: err.Error()})
		}
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lock.Release() }()

	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		return failWith(exitFailure, err.Error())
	}
	defer cleanupSvc()
	defer func() { _ = st.Close() }()

	res, err := netimport.ImportVerified(ctx, st.DB(), verified, netimport.ImportOptions{
		NetworkName: networkName,
		NetworkSlug: networkSlug,
		Operator:    operator,
	})
	if err != nil {
		return failWith(exitFailure, err.Error())
	}

	// Independent read-only post-commit check through the service layer.
	rep, err := svc.VerifyLedger(ctx, domain.SystemActor("cli-import-network"), res.NetworkID)
	if err != nil {
		return failWith(exitLedgerFailed, fmt.Sprintf("post-commit verification error: %v", err))
	}
	if !rep.OK {
		return failWith(exitLedgerFailed, fmt.Sprintf("post-commit verification failed: %s", strings.Join(rep.Findings, "; ")))
	}

	summary := res.Summary
	writeResult(importNetworkOutput{
		OK:             true,
		Mode:           mode,
		NetworkID:      res.NetworkID,
		NetworkName:    res.NetworkName,
		NetworkSlug:    res.NetworkSlug,
		NetworkStatus:  res.NetworkStatus,
		SchemaVersion:  verified.Manifest.SchemaVersion,
		LedgerSeq:      res.LedgerSeq,
		Operator:       res.Operator,
		Summary:        &summary,
		Reconciliation: verified.Manifest.Reconciliation,
	})
	return exitOK
}
