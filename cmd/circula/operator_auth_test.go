package main

import (
	"strings"
	"testing"
)

func TestOperatorAuthCLIWorkflowAndRoster(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())

	// Default policy is 2-of-3 collective approval.
	code, out, errOut := runCLI("operator-auth", "policy", "-database", db)
	if code != exitOK || !strings.Contains(out, "required_approvals = 2") || !strings.Contains(out, "total_operators = 3") || !strings.Contains(out, "single_operator_mode = false") {
		t.Fatalf("policy: %d %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "2-of-3") {
		t.Errorf("policy missing trust summary: %s", out)
	}

	// Register two operators and verify roster output.
	if code, out, errOut = runCLI("operator-auth", "register", "-database", db, "-operator", "Alice One"); code != exitOK || !strings.Contains(out, "Alice One") {
		t.Fatalf("register Alice: %d %s %s", code, out, errOut)
	}
	if code, out, errOut = runCLI("operator-auth", "register", "-database", db, "-operator", "Bob Two"); code != exitOK || !strings.Contains(out, "Bob Two") {
		t.Fatalf("register Bob: %d %s %s", code, out, errOut)
	}
	if code, out, errOut = runCLI("operator-auth", "roster", "-database", db, "-active-only"); code != exitOK || !strings.Contains(out, "Alice One") || !strings.Contains(out, "Bob Two") {
		t.Fatalf("roster: %d %s %s", code, out, errOut)
	}

	// Unregistered operator refused.
	if code, _, errOut = runCLI("operator-auth", "propose", "-database", db, "-network", "test-net", "-operation", "break_glass_open", "-target", "bg-1", "-params", `{"ttl":3600}`, "-reason", "rogue", "-operator", "Mallory"); code != exitFailure || !strings.Contains(errOut, "registered") {
		t.Fatalf("unregistered propose should fail: %d %s", code, errOut)
	}

	// Propose -> pending; self-approve refused; 2nd distinct approves -> approved; list shows it.
	code, out, errOut = runCLI("operator-auth", "propose", "-database", db, "-network", "test-net", "-operation", "break_glass_open", "-target", "bg-1", "-params", `{"ttl":3600}`, "-reason", "incident 1", "-operator", "Alice One")
	if code != exitOK || !strings.Contains(out, "status=pending") {
		t.Fatalf("propose: %d %s %s", code, out, errOut)
	}
	fields := strings.Fields(out)
	if len(fields) < 2 {
		t.Fatalf("unexpected propose output: %q", out)
	}
	reqID := fields[1]

	if code, _, errOut = runCLI("operator-auth", "approve", "-database", db, "-request", reqID, "-operator", "alice one", "-reason", "self"); code != exitFailure {
		t.Fatalf("self approve should fail: %d %s", code, errOut)
	}
	if code, out, errOut = runCLI("operator-auth", "approve", "-database", db, "-request", reqID, "-operator", "Bob Two", "-reason", "checked"); code != exitOK || !strings.Contains(out, "status=approved") {
		t.Fatalf("approve: %d %s %s", code, out, errOut)
	}
	if code, out, errOut = runCLI("operator-auth", "list", "-database", db, "-network", "test-net", "-status", "approved"); code != exitOK || !strings.Contains(out, reqID) {
		t.Fatalf("list: %d %s %s", code, out, errOut)
	}

	// Propose second request and cancel it; propose third and reject it.
	code, out, errOut = runCLI("operator-auth", "propose", "-database", db, "-operation", "platform_suspend", "-target", "test-net", "-params-hash", "abc123", "-reason", "check", "-operator", "Alice One")
	if code != exitOK {
		t.Fatalf("propose 2: %d %s %s", code, out, errOut)
	}
	reqID2 := strings.Fields(out)[1]
	if code, out, errOut = runCLI("operator-auth", "cancel", "-database", db, "-request", reqID2, "-operator", "Alice One", "-reason", "withdrawn"); code != exitOK || !strings.Contains(out, "status=cancelled") {
		t.Fatalf("cancel: %d %s %s", code, out, errOut)
	}
	code, out, errOut = runCLI("operator-auth", "propose", "-database", db, "-operation", "platform_suspend", "-target", "test-net", "-params-hash", "def456", "-reason", "check2", "-operator", "Alice One")
	if code != exitOK {
		t.Fatalf("propose 3: %d %s %s", code, out, errOut)
	}
	reqID3 := strings.Fields(out)[1]
	if code, out, errOut = runCLI("operator-auth", "reject", "-database", db, "-request", reqID3, "-operator", "Bob Two", "-reason", "no"); code != exitOK || !strings.Contains(out, "status=rejected") {
		t.Fatalf("reject: %d %s %s", code, out, errOut)
	}

	// Revoke Bob -> Bob appears revoked in roster.
	if code, out, errOut = runCLI("operator-auth", "revoke", "-database", db, "-operator", "Bob Two", "-reason", "rotated"); code != exitOK || !strings.Contains(out, "revoked") {
		t.Fatalf("revoke: %d %s %s", code, out, errOut)
	}
	if code, out, _ = runCLI("operator-auth", "status", "-database", db); code != exitOK || !strings.Contains(out, "active_operators = 1") || !strings.Contains(out, "roster_enforced = true") {
		t.Fatalf("status after revoke: %d %s", code, out)
	}
}

func TestOperatorAuthCLISingleOperatorAndValidation(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())

	// Refuse 1-of-3 without single-operator-mode=true.
	if code, _, errOut := runCLI("operator-auth", "status", "-database", db, "-operator-auth-required", "1"); code != exitUsage || !strings.Contains(errOut, "single_operator_mode") {
		t.Fatalf("expected usage error for 1-of-3 without single-operator-mode: %d %s", code, errOut)
	}
	// Refuse single-operator-mode=true with operator-auth-required=2.
	if code, _, errOut := runCLI("operator-auth", "status", "-database", db, "-single-operator-mode", "true"); code != exitUsage || !strings.Contains(errOut, "single-operator-mode") {
		t.Fatalf("expected usage error for single-operator-mode with required=2: %d %s", code, errOut)
	}
	// Explicit 1-of-1 single-operator-mode succeeds and warns loudly.
	code, out, errOut := runCLI("operator-auth", "propose", "-database", db,
		"-operator-auth-required", "1", "-operator-auth-total", "1", "-single-operator-mode", "true",
		"-operation", "break_glass_open", "-target", "bg-solo", "-params-hash", "h1", "-reason", "solo", "-operator", "Solo")
	if code != exitOK || !strings.Contains(out, "status=approved") || !strings.Contains(out, "WARNING:") || !strings.Contains(out, "1-of-1") {
		t.Fatalf("single-operator propose: %d %s %s", code, out, errOut)
	}

	// Usage checks and help text.
	for _, args := range [][]string{
		{"operator-auth"},
		{"operator-auth", "bogus", "-database", db},
		{"operator-auth", "register", "-database", db},
		{"operator-auth", "revoke", "-database", db, "-operator", "Alice"},
		{"operator-auth", "propose", "-database", db, "-operation", "break_glass_open"},
		{"operator-auth", "approve", "-database", db, "-request", "x"},
	} {
		if code, _, _ := runCLI(args...); code != exitUsage {
			t.Errorf("%v: code %d, want exitUsage", args, code)
		}
	}
	if _, out, _ := runCLI("help"); !strings.Contains(out, "operator-auth") {
		t.Error("help output missing operator-auth")
	}
}
