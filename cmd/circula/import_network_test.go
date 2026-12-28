package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type cliTestClock struct{ t time.Time }

func (c *cliTestClock) Now() time.Time          { return c.t }
func (c *cliTestClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

func buildCLIExportArchive(t *testing.T) (zipPath, netID string, wantSeq int64, wantAudit int64) {
	t.Helper()
	ctx := context.Background()
	srcPath := filepath.Join(t.TempDir(), "source.db")
	st, err := store.Open(ctx, srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	clk := &cliTestClock{t: time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)}
	ids := &tu.IDs{}
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   ids,
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		t.Fatal(err)
	}

	founderP := tu.Must(svc.RegisterPerson(ctx, service.RegisterInput{
		Login: "cli-founder@example.org", Password: "correct horse battery",
	}))
	admin := domain.Actor{PersonID: founderP.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 5000
	pol.ResponsePeriodDays = 0
	net, _, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name: "Meadow Mutual", Slug: "meadow-mutual", Policy: &pol, CreatorDisplayName: "Founder",
	})
	if err != nil {
		t.Fatal(err)
	}
	tu.Must(svc.ActivateNetwork(ctx, admin, net.ID))

	addMember := func(login, display string) (domain.Actor, *domain.Member) {
		p := tu.Must(svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"}))
		actor := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
		tok, _ := tu.Must2(svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{}))
		m := tu.Must(svc.RedeemInvitation(ctx, actor, tok, display))
		return actor, m
	}

	alice, aliceM := addMember("cli-alice@example.org", "Alice")
	bob, bobM := addMember("cli-bob@example.org", "Bob")
	rev, revM := addMember("cli-reviewer@example.org", "Reviewer")
	tu.Must(0, svc.AssignRole(ctx, admin, net.ID, revM.ID, domain.RoleReviewer))

	price := int64(800)
	tu.Must(svc.CreateListing(ctx, alice, net.ID, service.ListingInput{
		Type: domain.ListingOffer, Title: "Garden tools", Price: &price, IdempotencyKey: "cli-list-1",
	}))

	// Trade 1: completed + partially reversed.
	p1 := tu.Must(svc.ProposeTransaction(ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID, Direction: service.ProposerPays, Amount: 1000, IdempotencyKey: "cli-prop-1",
	}))
	t1 := tu.Must(svc.AcceptTransaction(ctx, bob, net.ID, service.TxRef{TxID: p1.ID, IdempotencyKey: "cli-acc-1"}))
	tu.Must(svc.ReverseTransaction(ctx, admin, net.ID, service.ReverseInput{
		TxID: t1.ID, Amount: 250, Reason: "partial refund", IdempotencyKey: "cli-rev-1",
	}))

	// Trade 2: completed + disputed + resolved.
	p2 := tu.Must(svc.ProposeTransaction(ctx, bob, net.ID, service.ProposeInput{
		CounterpartyID: aliceM.ID, Direction: service.ProposerPays, Amount: 600, IdempotencyKey: "cli-prop-2",
	}))
	t2 := tu.Must(svc.AcceptTransaction(ctx, alice, net.ID, service.TxRef{TxID: p2.ID, IdempotencyKey: "cli-acc-2"}))
	d := tu.Must(svc.OpenDispute(ctx, bob, net.ID, service.OpenDisputeInput{
		TxID: t2.ID, Category: "quality", Statement: "late delivery", IdempotencyKey: "cli-disp-1",
	}))
	tu.Must(svc.ResolveDispute(ctx, rev, net.ID, service.ResolveInput{
		DisputeID: d.ID, Outcome: domain.OutcomeDismissed, Rationale: "delivered as agreed", IdempotencyKey: "cli-res-1",
	}))

	// Policy update v2.
	clk.Advance(time.Hour)
	pol2 := net.Policy
	pol2.DefaultCreditLimit = 7500
	zero := 0
	tu.Must(svc.UpdatePolicy(ctx, admin, net.ID, service.PolicyChange{
		Policy: pol2, Reason: "raise default credit limit", NoticeDays: &zero,
		NoticeReason: "beneficial change", IdempotencyKey: "cli-pol-2",
	}))

	var zb bytes.Buffer
	zs := service.NewZipSink(&zb)
	man := tu.Must(svc.Export(ctx, domain.SystemActor("cli-test-export"), net.ID, service.ExportFull, service.FormatJSON, zs))
	if err := zs.Close(); err != nil {
		t.Fatal(err)
	}
	rep := tu.Must(svc.VerifyLedger(ctx, domain.SystemActor("cli-src-verify"), net.ID))
	if !rep.OK {
		t.Fatalf("source ledger not ok: %v", rep.Findings)
	}

	zipPath = filepath.Join(t.TempDir(), "meadow-full.zip")
	if err := os.WriteFile(zipPath, zb.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return zipPath, net.ID, man.LedgerSeq, rep.AuditEvents
}

func openMigratedEmptyDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "target.db")
	st, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportNetworkVerifyOnly(t *testing.T) {
	zipPath, netID, wantSeq, wantAudit := buildCLIExportArchive(t)
	unusedDB := filepath.Join(t.TempDir(), "never-created.db")
	cfg := testConfigFor(unusedDB)

	// Text output mode.
	var stdout, stderr bytes.Buffer
	code := runImportNetwork(context.Background(), cfg, []string{"-archive", zipPath, "-verify-only"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("verify-only text: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "export verified: network "+netID) {
		t.Fatalf("unexpected text output: %q", stdout.String())
	}

	// JSON output mode.
	stdout.Reset()
	stderr.Reset()
	code = runImportNetwork(context.Background(), cfg, []string{"-archive", zipPath, "-verify-only", "-json"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("verify-only json: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	var out importNetworkOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid json output: %v\n%s", err, stdout.String())
	}
	if !out.OK || out.Mode != "verify-only" || out.NetworkID != netID || out.LedgerSeq != wantSeq || out.Summary == nil || int64(out.Summary.AuditEvents) != wantAudit || out.LifecycleError != "" {
		t.Fatalf("unexpected json result: %+v", out)
	}

	// Verify-only must never touch or create the configured database.
	if _, err := os.Stat(unusedDB); !os.IsNotExist(err) {
		t.Fatalf("verify-only created or touched database file %s: err=%v", unusedDB, err)
	}
}

func TestImportNetworkRefusesActiveLifecycleRestrictions(t *testing.T) {
	e := tu.NewEnv(t)
	admin := e.Person("admin@example.org")
	net, _ := e.Network(admin, "restricted-export", nil)
	e.Member(admin, net, "member@example.org")
	tu.Must(0, e.Svc.SuspendNetwork(e.Ctx, admin, net.ID, "maintenance"))
	var zb bytes.Buffer
	zs := service.NewZipSink(&zb)
	tu.Must(e.Svc.Export(e.Ctx, domain.SystemActor("cli-test-export"), net.ID, service.ExportFull, service.FormatJSON, zs))
	if err := zs.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "restricted.zip")
	if err := os.WriteFile(archive, zb.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	assertUntouched := func(t *testing.T, dbPath string) {
		t.Helper()
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("refused command created or touched target database %s: err=%v", dbPath, err)
		}
		if _, err := os.Stat(lockPath(dbPath)); !os.IsNotExist(err) {
			t.Fatalf("refused command created or touched lock file %s: err=%v", lockPath(dbPath), err)
		}
	}

	t.Run("verify_only_text", func(t *testing.T) {
		unusedDB := filepath.Join(t.TempDir(), "never-created.db")
		var stdout, stderr bytes.Buffer
		code := runImportNetwork(e.Ctx, testConfigFor(unusedDB), []string{"-archive", archive, "-verify-only"}, &stdout, &stderr)
		if code != exitFailure {
			t.Fatalf("verify-only text: got code=%d, want %d (stdout=%q stderr=%q)", code, exitFailure, stdout.String(), stderr.String())
		}
		if !strings.Contains(stdout.String(), "export verified: network "+net.ID) || !strings.Contains(stdout.String(), "counts:") {
			t.Fatalf("verify-only text missing verified summary: stdout=%q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "circula: import-network:") || !strings.Contains(stderr.String(), "active suspension") {
			t.Fatalf("verify-only text missing stderr lifecycle error: stderr=%q", stderr.String())
		}
		assertUntouched(t, unusedDB)
	})

	t.Run("verify_only_json", func(t *testing.T) {
		unusedDB := filepath.Join(t.TempDir(), "never-created.db")
		var stdout, stderr bytes.Buffer
		code := runImportNetwork(e.Ctx, testConfigFor(unusedDB), []string{"-archive", archive, "-verify-only", "-json"}, &stdout, &stderr)
		if code != exitFailure {
			t.Fatalf("verify-only JSON: got code=%d, want %d (stdout=%q stderr=%q)", code, exitFailure, stdout.String(), stderr.String())
		}
		var out importNetworkOutput
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("verify-only JSON decode failed: %v\n%s", err, stdout.String())
		}
		if out.OK || out.Mode != "verify-only" ||
			!strings.Contains(out.Error, "active suspension") ||
			out.LifecycleError != out.Error ||
			out.NetworkID != net.ID ||
			out.NetworkStatus != string(domain.NetworkActive) ||
			out.NetworkSlug != "restricted-export" ||
			out.Summary == nil || out.Summary.Members == 0 ||
			out.Reconciliation == nil {
			t.Fatalf("verify-only JSON output mismatch: %+v", out)
		}
		if !strings.Contains(stderr.String(), "circula: import-network:") {
			t.Fatalf("verify-only JSON missing stderr diagnostic: stderr=%q", stderr.String())
		}
		assertUntouched(t, unusedDB)
	})

	t.Run("import_fail_fast_text", func(t *testing.T) {
		unusedDB := filepath.Join(t.TempDir(), "never-created.db")
		var stdout, stderr bytes.Buffer
		code := runImportNetwork(e.Ctx, testConfigFor(unusedDB), []string{"-archive", archive}, &stdout, &stderr)
		if code != exitFailure {
			t.Fatalf("import text: got code=%d, want %d (stdout=%q stderr=%q)", code, exitFailure, stdout.String(), stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("import text refusal should not write stdout: %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "circula: import-network:") || !strings.Contains(stderr.String(), "active suspension") {
			t.Fatalf("import text missing stderr lifecycle error: stderr=%q", stderr.String())
		}
		assertUntouched(t, unusedDB)
	})

	t.Run("import_fail_fast_json", func(t *testing.T) {
		unusedDB := filepath.Join(t.TempDir(), "never-created.db")
		var stdout, stderr bytes.Buffer
		code := runImportNetwork(e.Ctx, testConfigFor(unusedDB), []string{"-archive", archive, "-json"}, &stdout, &stderr)
		if code != exitFailure {
			t.Fatalf("import JSON: got code=%d, want %d (stdout=%q stderr=%q)", code, exitFailure, stdout.String(), stderr.String())
		}
		var out importNetworkOutput
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("import JSON decode failed: %v\n%s", err, stdout.String())
		}
		if out.OK || out.Mode != "import" ||
			!strings.Contains(out.Error, "active suspension") ||
			out.LifecycleError != out.Error {
			t.Fatalf("import JSON output mismatch: %+v", out)
		}
		if !strings.Contains(stderr.String(), "circula: import-network:") {
			t.Fatalf("import JSON missing stderr diagnostic: stderr=%q", stderr.String())
		}
		assertUntouched(t, unusedDB)
	})
}

func TestImportNetworkRoundTrip(t *testing.T) {
	zipPath, netID, wantSeq, wantAudit := buildCLIExportArchive(t)
	targetDB := openMigratedEmptyDB(t)
	cfg := testConfigFor(targetDB)
	ctx := context.Background()

	var stdout, stderr bytes.Buffer
	code := runImportNetwork(ctx, cfg, []string{
		"-archive", zipPath,
		"-network-name", "Meadow Mutual Imported",
		"-network-slug", "meadow-imported",
		"-operator", "ops-claire",
		"-json",
	}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("import failed: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	var out importNetworkOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("invalid json output: %v\n%s", err, stdout.String())
	}
	if !out.OK || out.Mode != "import" || out.NetworkID != netID ||
		out.NetworkName != "Meadow Mutual Imported" || out.NetworkSlug != "meadow-imported" ||
		out.Operator != "ops-claire" || out.LedgerSeq != wantSeq {
		t.Fatalf("unexpected import JSON output: %+v", out)
	}
	if out.Summary == nil || int64(out.Summary.AuditEvents) != wantAudit {
		t.Fatalf("unexpected summary counts: %+v (want audit=%d)", out.Summary, wantAudit)
	}

	// Independent service-layer verification of both network and platform chains.
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupSvc()
	defer func() { _ = st.Close() }()

	rep := tu.Must(svc.VerifyLedger(ctx, domain.SystemActor("cli-post-check"), netID))
	if !rep.OK || len(rep.Findings) != 0 || rep.LedgerSeq != wantSeq || rep.AuditEvents != wantAudit {
		t.Fatalf("VerifyLedger failed: %+v", rep)
	}
	platRep := tu.Must(svc.VerifyPlatformAudit(ctx, domain.SystemActor("cli-plat-check")))
	if !platRep.OK || len(platRep.Findings) != 0 || platRep.AuditEvents != 1 {
		t.Fatalf("VerifyPlatformAudit failed: %+v", platRep)
	}

	// Re-running import against the now-populated target must refuse and leave DB unchanged.
	before := tu.Snapshot(t, st.DB())
	_ = st.Close()
	cleanupSvc()

	stdout.Reset()
	stderr.Reset()
	code = runImportNetwork(ctx, cfg, []string{
		"-archive", zipPath,
		"-network-slug", "meadow-second",
		"-json",
	}, &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("expected refusal on non-empty target, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	var errOut importNetworkOutput
	if err := json.Unmarshal(stdout.Bytes(), &errOut); err != nil || errOut.OK || errOut.Error == "" {
		t.Fatalf("expected structured JSON error output, got %q (err=%v)", stdout.String(), err)
	}

	st2, err := store.Open(ctx, targetDB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st2.Close() }()
	if after := tu.Snapshot(t, st2.DB()); !reflect.DeepEqual(after, before) {
		t.Fatal("refused CLI import modified the target database")
	}
}

func TestImportNetworkViaResolvedFlagsAndErrorCases(t *testing.T) {
	zipPath, netID, _, _ := buildCLIExportArchive(t)
	targetDB := openMigratedEmptyDB(t)
	ctx := context.Background()

	// Usage errors: missing -archive, extra positional args.
	var stdout, stderr bytes.Buffer
	if code := runImportNetwork(ctx, testConfigFor(targetDB), nil, &stdout, &stderr); code != exitUsage {
		t.Fatalf("missing -archive: got code=%d, want %d", code, exitUsage)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runImportNetwork(ctx, testConfigFor(targetDB), []string{"-archive", zipPath, "stray"}, &stdout, &stderr); code != exitUsage {
		t.Fatalf("extra arg: got code=%d, want %d", code, exitUsage)
	}

	// Offline -verify-only works with cfg == nil and no backup-encryption-key configured.
	stdout.Reset()
	stderr.Reset()
	if code := runImportNetwork(ctx, nil, []string{"-archive", zipPath, "-verify-only"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("cfg==nil verify-only failed: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	// Tampered zip archive fails before touching the database.
	badZip := filepath.Join(t.TempDir(), "bad.zip")
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("../escape.json")
	_, _ = w.Write([]byte("{}"))
	_ = zw.Close()
	if err := os.WriteFile(badZip, zb.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runImportNetwork(ctx, testConfigFor(targetDB), []string{"-archive", badZip}, &stdout, &stderr); code != exitFailure {
		t.Fatalf("tampered zip: got code=%d, want %d", code, exitFailure)
	}

	// End-to-end call with cfg == nil resolving -database from CLI flags.
	allowSyntheticPlaintext(t)
	stdout.Reset()
	stderr.Reset()
	code := runImportNetwork(ctx, nil, []string{
		"-database", targetDB,
		"-archive", zipPath,
		"-network-slug", "meadow-via-flags",
	}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("cfg==nil import failed: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "imported network "+netID) {
		t.Fatalf("unexpected text output: %q", stdout.String())
	}
}

func TestImportNetworkEarlyErrorsFormatAsJSON(t *testing.T) {
	zipPath, _, _, _ := buildCLIExportArchive(t)
	targetDB := openMigratedEmptyDB(t)
	ctx := context.Background()

	cases := []struct {
		name     string
		cfg      *Config
		args     []string
		wantMode string
		wantErr  string
	}{
		{
			name:     "missing_archive_import_mode",
			cfg:      testConfigFor(targetDB),
			args:     []string{"-json"},
			wantMode: "import",
			wantErr:  "-archive is required",
		},
		{
			name:     "missing_archive_verify_only_mode",
			cfg:      testConfigFor(targetDB),
			args:     []string{"-verify-only", "-json"},
			wantMode: "verify-only",
			wantErr:  "-archive is required",
		},
		{
			name:     "extra_positional_args",
			cfg:      testConfigFor(targetDB),
			args:     []string{"-archive", zipPath, "-json", "stray"},
			wantMode: "import",
			wantErr:  "unexpected arguments",
		},
		{
			name:     "invalid_config_with_nil_cfg",
			cfg:      nil,
			args:     []string{"-config", filepath.Join(t.TempDir(), "does-not-exist.toml"), "-archive", zipPath, "-json"},
			wantMode: "import",
			wantErr:  "invalid configuration",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runImportNetwork(ctx, tc.cfg, tc.args, &stdout, &stderr)
			if code != exitUsage {
				t.Fatalf("code=%d, want %d (stdout=%q stderr=%q)", code, exitUsage, stdout.String(), stderr.String())
			}
			var out importNetworkOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("expected valid JSON error output on stdout, got %q (err=%v, stderr=%q)", stdout.String(), err, stderr.String())
			}
			if out.OK || out.Mode != tc.wantMode || !strings.Contains(out.Error, tc.wantErr) {
				t.Fatalf("unexpected JSON error output: %+v (want ok=false mode=%q err containing %q)", out, tc.wantMode, tc.wantErr)
			}
		})
	}
}
