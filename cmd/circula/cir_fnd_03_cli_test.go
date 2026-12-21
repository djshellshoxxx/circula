package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
)

func seedDatabaseWithMember(t *testing.T, dir string) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(dir, "circula.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc, err := service.New(st, service.Config{})
	if err != nil {
		t.Fatal(err)
	}
	founder, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "founder01", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	founderActor := domain.Actor{PersonID: founder.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	if _, err := svc.BeginMFAEnrolment(ctx, founderActor, "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	net, _, err := svc.CreateNetwork(ctx, founderActor, service.CreateNetworkInput{Name: "Test", Slug: "test-net", CreatorDisplayName: "Founder"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNetwork(ctx, founderActor, net.ID); err != nil {
		t.Fatal(err)
	}
	tok, _, err := svc.CreateInvitation(ctx, founderActor, net.ID, service.InviteInput{})
	if err != nil {
		t.Fatal(err)
	}
	member, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: "member01", Password: "correct horse battery"})
	if err != nil {
		t.Fatal(err)
	}
	memberActor := domain.Actor{PersonID: member.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	if _, err := svc.RedeemInvitation(ctx, memberActor, tok, "Member One"); err != nil {
		t.Fatal(err)
	}
	return path
}

// WS-2 CLI: suspended administrators still require a live break-glass session
// for reset-password, reset-mfa and unlock.
func TestCIRFND03CLISuspendedAdminRequiresBreakGlass(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(`UPDATE members SET status = 'suspended' WHERE person_id = (SELECT id FROM persons WHERE login = 'founder01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO login_throttle(login,failures,locked_until) VALUES ('founder01',9,9999999999999)`); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"reset-password", "-database", db, "-login", "founder01", "-reason", "ticket 201"},
		{"reset-mfa", "-database", db, "-login", "founder01", "-reason", "ticket 201"},
		{"unlock", "-database", db, "-login", "founder01"},
	} {
		code, out, errOut := runCLI(args...)
		if code != exitFailure || out != "" || !strings.Contains(errOut, "break-glass") {
			t.Errorf("%s on suspended admin without session: code=%d out=%q err=%s", args[0], code, out, errOut)
		}
	}
}

// WS-4 CLI: break-glass grant-admin respects -session when binding to a specific
// live session, and fails closed when multiple sessions are open without -session.
func TestCIRFND03CLIGrantAdminExplicitSessionBinding(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabaseWithMember(t, t.TempDir())
	code, _, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net",
		"-operator", "Olga", "-second-operator", "Sam Second", "-reason", "ticket 301", "-ttl", "1h")
	if code != exitOK {
		t.Fatalf("open s1: %d %s", code, errOut)
	}
	code, _, errOut = runCLI("break-glass", "open", "-database", db, "-network", "test-net",
		"-operator", "Mina", "-second-operator", "Noor", "-reason", "ticket 302", "-ttl", "4h")
	if code != exitOK {
		t.Fatalf("open s2: %d %s", code, errOut)
	}
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var s1, s2 string
	if err := raw.QueryRow(`SELECT id FROM break_glass_sessions WHERE operator_label = 'Olga'`).Scan(&s1); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(`SELECT id FROM break_glass_sessions WHERE operator_label = 'Mina'`).Scan(&s2); err != nil {
		t.Fatal(err)
	}

	// Without -session, multiple live sessions must fail closed.
	code, _, errOut = runCLI("break-glass", "grant-admin", "-database", db, "-network", "test-net",
		"-login", "member01", "-reason", "ticket 301")
	if code != exitFailure || !strings.Contains(strings.ToLower(errOut), "session") {
		t.Fatalf("grant-admin without -session on 2 live sessions: code=%d err=%s", code, errOut)
	}
	// With explicit -session s1, the grant must bind strictly to s1 (not newest s2).
	code, out, errOut := runCLI("break-glass", "grant-admin", "-database", db, "-network", "test-net",
		"-session", s1, "-login", "member01", "-reason", "ticket 301")
	if code != exitOK {
		t.Fatalf("grant-admin -session s1: code=%d out=%q err=%s", code, out, errOut)
	}
	var boundSession string
	if err := raw.QueryRow(`SELECT session_id FROM break_glass_grants LIMIT 1`).Scan(&boundSession); err != nil {
		t.Fatal(err)
	}
	if boundSession != s1 {
		t.Fatalf("grant bound to session %s, want explicit session %s (not %s)", boundSession, s1, s2)
	}
}

// WS-4 + WS-5 CLI: gated operator commands accept -session and -operator, fail
// closed when multiple live sessions exist without -session, and record full
// attribution in both platform and network audit events.
func TestCIRFND03CLIOperatorSessionAndOperatorFlags(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabaseWithMember(t, t.TempDir())
	for _, args := range [][]string{
		{"break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga", "-second-operator", "Sam Second", "-reason", "ticket 401", "-ttl", "1h"},
		{"break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Mina", "-second-operator", "Noor", "-reason", "ticket 402", "-ttl", "4h"},
	} {
		if code, _, errOut := runCLI(args...); code != exitOK {
			t.Fatalf("open %v: %d %s", args, code, errOut)
		}
	}
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var s1 string
	if err := raw.QueryRow(`SELECT id FROM break_glass_sessions WHERE operator_label = 'Olga'`).Scan(&s1); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO login_throttle(login,failures,locked_until) VALUES ('founder01',9,9999999999999)`); err != nil {
		t.Fatal(err)
	}

	// Ambiguous without -session fails closed on dual-control, credit-limit, network-limits, reset-password, reset-mfa, unlock.
	for _, args := range [][]string{
		{"dual-control", "-database", db, "-network", "test-net", "-threshold-minor", "0", "-reason", "t401"},
		{"credit-limit", "-database", db, "-network", "test-net", "-login", "member01", "-limit-minor", "50000", "-reason", "t401"},
		{"network-limits", "-database", db, "-network", "test-net", "-default-limit-minor", "50000", "-reason", "t401"},
		{"reset-password", "-database", db, "-login", "founder01", "-reason", "t401"},
		{"reset-mfa", "-database", db, "-login", "founder01", "-reason", "t401"},
		{"unlock", "-database", db, "-login", "founder01"},
	} {
		code, _, errOut := runCLI(args...)
		if code != exitFailure || !strings.Contains(strings.ToLower(errOut), "session") {
			t.Errorf("ambiguous %s without -session: code=%d err=%s", args[0], code, errOut)
		}
	}

	// Explicit -session s1 -operator Pat succeeds across all gated commands and break-glass close.
	for _, args := range [][]string{
		{"dual-control", "-database", db, "-network", "test-net", "-threshold-minor", "0", "-reason", "t401-dc", "-session", s1, "-operator", "Pat"},
		{"credit-limit", "-database", db, "-network", "test-net", "-login", "member01", "-limit-minor", "50000", "-reason", "t401-cl", "-session", s1, "-operator", "Pat"},
		{"network-limits", "-database", db, "-network", "test-net", "-default-limit-minor", "50000", "-reason", "t401-nl", "-session", s1, "-operator", "Pat"},
		{"reset-password", "-database", db, "-login", "founder01", "-reason", "t401-rp", "-session", s1, "-operator", "Pat"},
		{"reset-mfa", "-database", db, "-login", "founder01", "-reason", "t401-mfa", "-session", s1, "-operator", "Pat"},
		{"unlock", "-database", db, "-login", "founder01", "-session", s1, "-operator", "Pat"},
		{"break-glass", "close", "-database", db, "-session", s1, "-reason", "t401-close", "-operator", "Pat"},
	} {
		if code, _, errOut := runCLI(args...); code != exitOK {
			t.Fatalf("%s with -session s1: code=%d err=%s", args[0], code, errOut)
		}
	}

	// Verify audit rows attribute Olga, Sam Second, s1, and acted_by Pat.
	for _, action := range []string{
		domain.ActPolicyChanged,
		domain.ActLimitChanged,
		domain.ActPersonPasswordReset,
		domain.ActMFAReset,
		domain.ActLoginUnlocked,
		domain.ActBreakGlassClosed,
	} {
		var summary string
		if err := raw.QueryRow(`SELECT summary_after FROM audit_events WHERE network_id != '' AND action = ? ORDER BY seq DESC LIMIT 1`, action).Scan(&summary); err != nil {
			t.Fatalf("network audit missing for %s: %v", action, err)
		}
		for _, want := range []string{"Olga", "Sam Second", "Pat"} {
			if !strings.Contains(summary, want) {
				t.Errorf("network audit %s missing %q: %s", action, want, summary)
			}
		}
		if action != "break_glass.closed" && !strings.Contains(summary, s1) {
			t.Errorf("network audit %s missing session %s: %s", action, s1, summary)
		}
	}
}
