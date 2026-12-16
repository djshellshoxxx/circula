package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// SA-15: a client can send an empty forwarding header first. A proxy that adds
// its own line (HAProxy "option forwardfor") leaves it in place, and
// Header.Get would see only the empty value, so /metrics looked like a direct
// loopback scrape. Every value of every forwarding header must count.
func TestMetricsGateRefusesForwardingHeaderBehindEmptyFirstValue(t *testing.T) {
	ops, _ := testOps(t)
	h := ops.routes(stubHandler("api"), stubHandler("web"))
	get := func(vals []string, name string) int {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.RemoteAddr = "127.0.0.1:5"
		if vals != nil {
			req.Header[http.CanonicalHeaderKey(name)] = vals
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, name := range forwardingHeaders {
		if c := get([]string{"", "203.0.113.9"}, name); c != http.StatusForbidden {
			t.Errorf("%s: empty first line then a proxy line reached /metrics: %d", name, c)
		}
	}
	if c := get(nil, ""); c != http.StatusOK {
		t.Errorf("direct loopback scrape: %d", c)
	}
}

// A panic in a scheduled job must not end the process: every job runs at
// start-up, so a job that panics on stored data would crash-loop the service.
// The stack is logged; the panic value, which may hold data, is not.
func TestJobPanicIsContainedAndCounted(t *testing.T) {
	f := newJobFixture(t)
	f.runner.attempt(f.ctx, "boom", func(context.Context) error { panic("canary-panic-value-0451") })
	if n := jobRuns(f.runner.metrics, "boom", "failed"); n != 1 {
		t.Fatalf("panic counted as %d failed runs", n)
	}
	logs := f.logs.String()
	if !strings.Contains(logs, "scheduled job panicked") || !strings.Contains(logs, "job=boom") {
		t.Errorf("panic not logged: %s", logs)
	}
	if strings.Contains(logs, "canary-panic-value-0451") {
		t.Errorf("panic value reached the log: %s", logs)
	}
	// The loop around it keeps its schedule.
	var ran int
	f.runner.attempt(f.ctx, "after", func(context.Context) error { ran++; return nil })
	if ran != 1 || jobRuns(f.runner.metrics, "after", "ok") != 1 {
		t.Error("runner unusable after a panic")
	}
}

// The scheduled backup loop is guarded too: a panic inside a backup run is a
// failed run that is retried later, not a crash.
func TestJobBackupPanicIsContained(t *testing.T) {
	f := newJobFixture(t)
	f.cfg.AuditAnchorWithBackups = true // after the backup, dereferences j.st
	f.runner.st = nil                   // forces a nil-pointer panic inside backupNow
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan struct{})
	go func() { f.runner.backups(ctx); close(done) }()
	waitFor(t, "panicking backup counted as failed", func() bool { return jobRuns(f.runner.metrics, "backup", "failed") == 1 })
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("backup loop did not stop after a contained panic")
	}
}

// The flag package stops at the first non-flag word. Operator commands must
// refuse such leftovers instead of dropping the rest of the line: "migrate now
// -dry-run" would run a real migration, and "unlock -login a b" or an unquoted
// "-reason fraud suspected" would act on a shortened value.
func TestOperatorCommandsRefuseLeftoverArguments(t *testing.T) {
	allowSyntheticPlaintext(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "circula.db")
	cases := [][]string{
		{"migrate", "-database", db, "now", "-dry-run"},
		{"verify-ledger", "-database", db, "acme", "-network", "acme"},
		{"unlock", "-database", db, "-login", "alice", "bob"},
		{"suspend", "lift", "-database", db, "-network", "n", "-operator", "o", "-reason", "fraud", "suspected"},
		{"admin", "create-operator", "-database", db, "-login", "alice", "bob"},
	}
	for _, args := range cases {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != exitUsage {
			t.Errorf("%v: exit %d, want %d (stdout %q stderr %q)", args, code, exitUsage, out.String(), errb.String())
		}
		if !strings.Contains(errb.String(), "unexpected arguments") {
			t.Errorf("%v: stderr %q does not name the leftover words", args, errb.String())
		}
	}
	if _, err := os.Stat(db); err == nil {
		t.Error("a refused command created the database")
	}
	if _, err := os.Stat(lockPath(db)); err == nil {
		t.Error("a refused command took the database lock")
	}
}

// A URL scheme is case-insensitive, but start-up and the HTTP edge match
// "https://" literally: native TLS, HSTS and the proxy warning. An upper-case
// scheme was accepted by validation and then silently disabled all three.
func TestPublicBaseURLSchemeIsNormalised(t *testing.T) {
	for in, want := range map[string]string{
		"HTTPS://Circula.Example.Test/":  "https://Circula.Example.Test",
		"Https://circula.example.test/a": "https://circula.example.test/a",
		"http://127.0.0.1:8080":          "http://127.0.0.1:8080",
	} {
		cfg, _, err := resolveWith(t, []string{"-public-base-url", in, "-listen", "127.0.0.1:8080"}, baseEnv(t, nil))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if cfg.PublicBaseURL != want {
			t.Errorf("%s: public base url = %q, want %q", in, cfg.PublicBaseURL, want)
		}
	}
	cfg, _, err := resolveWith(t, []string{"-public-base-url", "HTTPS://circula.example.test"}, baseEnv(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	cfg.TLSCertFile, cfg.TLSKeyFile = "c.pem", "k.pem"
	if on, err := tlsEnabled(cfg); err != nil || !on {
		t.Errorf("native TLS refused for an HTTPS:// public base url: %v", err)
	}
	if !strings.HasPrefix(cfg.PublicBaseURL, "https://") {
		t.Errorf("edge would not send HSTS for %q", cfg.PublicBaseURL)
	}
}
