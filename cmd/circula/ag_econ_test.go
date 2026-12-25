package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

func seedEconCLIDatabase(t *testing.T, dir string) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(dir, "econ-cli.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	fixed := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	svc, err := service.New(st, service.Config{Clock: fixedClock{t: fixed}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "founder@example.org", Password: "correct horse battery staple"})
	if err != nil {
		t.Fatal(err)
	}
	actor := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	net, _, err := svc.CreateNetwork(ctx, actor, service.CreateNetworkInput{
		Name:               "Econ CLI Test",
		Slug:               "econ-cli-net",
		CreatorDisplayName: "Founder",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNetwork(ctx, actor, net.ID); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAGEconCLIEndToEnd(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := seedEconCLIDatabase(t, dir)

	// 1. Default econ-params inspect (read-only, all disabled).
	var out, errOut bytes.Buffer
	if code := run([]string{"econ-params", "-database", db, "-network", "econ-cli-net", "-json"}, &out, &errOut); code != exitOK {
		t.Fatalf("econ-params inspect code=%d err=%s", code, errOut.String())
	}
	var cfg econapp.EconPolicyConfig
	if err := json.Unmarshal(out.Bytes(), &cfg); err != nil {
		t.Fatalf("bad econ-params json: %v\n%s", err, out.String())
	}
	if cfg.SponsorshipEnabled || cfg.ProbationEnabled || cfg.GuaranteesEnabled || cfg.ProbationDays != 30 {
		t.Fatalf("expected default-off config, got %+v", cfg)
	}

	// 2. -apply refuses without -authorized-by and -reason.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"econ-params", "-database", db, "-apply", "-sponsorship-enabled=true"}, &out, &errOut); code != exitUsage {
		t.Fatalf("econ-params -apply without auth code=%d, want %d", code, exitUsage)
	}

	// 3. -apply refuses enabling guarantees without -allow-guarantees-override.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"econ-params", "-database", db, "-apply",
		"-authorized-by", "gov-board", "-reason", "try guarantees",
		"-guarantees-enabled=true",
	}, &out, &errOut); code != exitUsage {
		t.Fatalf("econ-params enabling guarantees silently code=%d, want %d", code, exitUsage)
	}

	// 4. Valid -apply persists approved parameters and writes audit event.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"econ-params", "-database", db, "-network", "econ-cli-net", "-apply",
		"-authorized-by", "gov-board", "-reason", "pilot activation",
		"-sponsorship-enabled=true", "-probation-enabled=true",
		"-reference-trade", "1000", "-probation-days", "30",
		"-graduated-limit", "1000", "-max-limit", "2000",
		"-promo-budget", "500", "-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("econ-params -apply code=%d err=%s", code, errOut.String())
	}
	if err := json.Unmarshal(out.Bytes(), &cfg); err != nil {
		t.Fatalf("bad econ-params apply json: %v", err)
	}
	if !cfg.SponsorshipEnabled || !cfg.ProbationEnabled || cfg.GuaranteesEnabled || cfg.ReferenceTradeMinor != 1000 || cfg.PromoBudgetMinor != 500 {
		t.Fatalf("unexpected updated config: %+v", cfg)
	}

	// Subsequent partial -apply preserves earlier fields.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"econ-params", "-database", db, "-apply",
		"-authorized-by", "gov-board", "-reason", "raise promo budget",
		"-promo-budget", "800", "-json",
	}, &out, &errOut); code != exitOK {
		t.Fatalf("econ-params partial -apply code=%d err=%s", code, errOut.String())
	}
	if err := json.Unmarshal(out.Bytes(), &cfg); err != nil {
		t.Fatalf("bad partial apply json: %v", err)
	}
	if !cfg.SponsorshipEnabled || !cfg.ProbationEnabled || cfg.PromoBudgetMinor != 800 || cfg.ReferenceTradeMinor != 1000 {
		t.Fatalf("partial apply lost fields: %+v", cfg)
	}

	// 5. econ-inspect is read-only (hash unchanged) and suppresses small cohort.
	beforeHash := sha(t, db)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"econ-inspect", "-database", db, "-json"}, &out, &errOut); code != exitOK {
		t.Fatalf("econ-inspect code=%d err=%s", code, errOut.String())
	}
	if sha(t, db) != beforeHash {
		t.Fatal("econ-inspect modified database file")
	}
	var insp econInspectOutput
	if err := json.Unmarshal(out.Bytes(), &insp); err != nil {
		t.Fatalf("bad econ-inspect json: %v", err)
	}
	if !insp.ZeroSumOK || !insp.Circulation.Suppressed || !insp.Cohort.Suppressed {
		t.Fatalf("unexpected econ-inspect output: %+v", insp)
	}
	if strings.Contains(out.String(), "founder@example.org") {
		t.Fatalf("econ-inspect leaked PII: %s", out.String())
	}

	// Text mode econ-inspect.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"econ-inspect", "-database", db}, &out, &errOut); code != exitOK {
		t.Fatalf("econ-inspect text code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "zero_sum_ok: true") {
		t.Fatalf("econ-inspect text output missing zero_sum_ok:\n%s", out.String())
	}

	// 6. econ-reconcile passes on healthy DB.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"econ-reconcile", "-database", db, "-json"}, &out, &errOut); code != exitOK {
		t.Fatalf("econ-reconcile code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	var rec econapp.ReconciliationReport
	if err := json.Unmarshal(out.Bytes(), &rec); err != nil {
		t.Fatalf("bad econ-reconcile json: %v", err)
	}
	if !rec.OK || !rec.ZeroSumOK || rec.PromoBudgetMinor != 800 {
		t.Fatalf("unexpected econ-reconcile report: %+v", rec)
	}

	// 7. Corrupt cached balance -> econ-reconcile exits exitLedgerFailed (3).
	raw, err := store.OpenRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE accounts SET balance = balance + 123 WHERE is_system = 0`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	_ = raw.Close()

	out.Reset()
	errOut.Reset()
	if code := run([]string{"econ-reconcile", "-database", db, "-json"}, &out, &errOut); code != exitLedgerFailed {
		t.Fatalf("econ-reconcile corrupted code=%d, want %d; out=%s err=%s", code, exitLedgerFailed, out.String(), errOut.String())
	}
}

func TestAGEconCLIHelpWithoutDB(t *testing.T) {
	missingDB := filepath.Join(t.TempDir(), "does-not-exist.db")
	t.Setenv(envName("database"), missingDB)
	for _, cmd := range []string{"econ-inspect", "econ-reconcile", "econ-params"} {
		for _, fl := range []string{"-h", "--help"} {
			var out, errOut bytes.Buffer
			if code := run([]string{cmd, fl}, &out, &errOut); code != exitOK {
				t.Errorf("circula %s %s: code=%d, want 0 (stderr=%s)", cmd, fl, code, errOut.String())
			}
			if out.Len() == 0 && errOut.Len() == 0 {
				t.Errorf("circula %s %s: produced no output", cmd, fl)
			}
		}
	}
}
