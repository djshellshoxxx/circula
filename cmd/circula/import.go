package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/djshellshoxxx/circula/internal/domain"
)

func init() {
	extraCommands["import-network"] = cmdImportNetwork
	extraUsage = append(extraUsage, "  import-network -file <zip>  import one full export archive into an empty database")
}

func cmdImportNetwork(parent context.Context, args []string, stdout, stderr io.Writer) int {
	var file string
	cfg, rest, code, done := resolveFlags("import-network", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&file, "file", "", "path to a full export zip archive")
	})
	if done {
		return code
	}
	if !noExtraArgs("import-network", rest, stderr) {
		return exitUsage
	}
	if file == "" {
		fmt.Fprintln(stderr, "circula import-network: -file is required")
		return exitUsage
	}

	lk, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lk.Release() }()

	ctx, stop := withInterrupt(parent)
	defer stop()

	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %v\n", err)
		return exitFailure
	}
	defer func() { _ = st.Close() }()
	defer cleanupSvc()

	f, err := os.Open(file)
	if err != nil {
		fmt.Fprintf(stderr, "circula import-network: open %s: %v\n", file, err)
		return exitFailure
	}
	defer func() { _ = f.Close() }()

	fi, err := f.Stat()
	if err != nil {
		fmt.Fprintf(stderr, "circula import-network: stat %s: %v\n", file, err)
		return exitFailure
	}
	if !fi.Mode().IsRegular() {
		fmt.Fprintf(stderr, "circula import-network: %s is not a regular file\n", file)
		return exitFailure
	}

	res, err := svc.ImportNetwork(ctx, domain.SystemActor("cli"), f, fi.Size())
	if err != nil {
		fmt.Fprintf(stderr, "circula import-network: %v\n", err)
		return exitFailure
	}

	fmt.Fprintf(stdout,
		"imported network %s (slug=%s, format=%s, schema_version=%d, ledger_seq=%d, manifest_sha256=%s)\n",
		res.NetworkID, res.Slug, res.Format, res.SchemaVersion, res.LedgerSeq, res.ManifestSHA256)
	fmt.Fprintf(stdout,
		"counts: members=%d accounts=%d listings=%d transactions=%d entries=%d disputes=%d policies=%d audit_events=%d signals=%d objections=%d\n",
		res.Members, res.Accounts, res.Listings, res.Transactions, res.Entries,
		res.Disputes, res.Policies, res.AuditEvents, res.Signals, res.Objections)
	fmt.Fprintln(stdout,
		"notice: imported members have locked credentials and require an administrator or operator credential reset before signing in")
	return exitOK
}
