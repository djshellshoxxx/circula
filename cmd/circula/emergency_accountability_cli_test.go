package main

import (
	"database/sql"
	"strings"
	"testing"
)

func TestBreakGlassAccountabilityAndSuspendCLI(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabaseWithMember(t, t.TempDir())

	// Open with invalid >24h delay without condition fails.
	if code, _, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net",
		"-operator", "Olga", "-second-operator", "Sam Second", "-reason", "ticket 1",
		"-notify-delay", "25h"); code != exitFailure || !strings.Contains(errOut, "notify_delay_condition") {
		t.Fatalf("expected notify_delay_condition failure: code=%d err=%s", code, errOut)
	}

	// Open, close, report, independent review, list, deliver-notices.
	code, out, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net",
		"-operator", "Olga", "-second-operator", "Sam Second", "-reason", "ticket 2", "-ttl", "150m")
	if code != exitOK || !strings.Contains(out, "open for") {
		t.Fatalf("open: %d %s %s", code, out, errOut)
	}
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var id string
	var span int64
	if err := raw.QueryRow(`SELECT id, expires_at - opened_at FROM break_glass_sessions`).Scan(&id, &span); err != nil {
		t.Fatal(err)
	}
	if span != 120*60*1000 {
		t.Fatalf("150m ttl clamped to %d ms, want 7200000", span)
	}
	if code, _, errOut = runCLI("break-glass", "close", "-database", db, "-session", id, "-reason", "done"); code != exitOK {
		t.Fatalf("close: %d %s", code, errOut)
	}
	if code, out, errOut = runCLI("break-glass", "report", "-database", db, "-session", id,
		"-author", "Olga", "-actions", "checked logs", "-data-accessed", "metadata",
		"-remediation", "resolved"); code != exitOK || !strings.Contains(out, "submitted") {
		t.Fatalf("report: %d %s %s", code, out, errOut)
	}
	// Self-review refused.
	if code, _, errOut = runCLI("break-glass", "review", "-database", db, "-session", id,
		"-reviewer", "Olga", "-outcome", "compliant", "-findings", "looks good"); code != exitFailure {
		t.Fatalf("self review should fail: %d %s", code, errOut)
	}
	// Independent review succeeds.
	if code, out, errOut = runCLI("break-glass", "review", "-database", db, "-session", id,
		"-reviewer", "Ravi", "-outcome", "compliant", "-findings", "verified"); code != exitOK || !strings.Contains(out, "recorded") {
		t.Fatalf("review: %d %s %s", code, out, errOut)
	}
	if code, out, errOut = runCLI("break-glass", "list", "-database", db, "-network", "test-net"); code != exitOK ||
		!strings.Contains(out, "submitted(resolved)") || !strings.Contains(out, "op=1,admin=0") {
		t.Fatalf("list: %d %s %s", code, out, errOut)
	}
	if code, out, errOut = runCLI("break-glass", "deliver-notices", "-database", db); code != exitOK || !strings.Contains(out, "delivered 0") {
		t.Fatalf("deliver-notices: %d %s %s", code, out, errOut)
	}

	// Suspend requires -second-operator unless -single-operator is explicit.
	if code, _, _ = runCLI("suspend", "start", "-database", db, "-network", "test-net",
		"-category", "legal_order", "-reason", "court order", "-operator", "Olga"); code != exitUsage {
		t.Fatalf("suspend without second-operator or single-operator: %d, want usage", code)
	}
	if code, _, _ = runCLI("suspend", "start", "-database", db, "-network", "test-net",
		"-category", "legal_order", "-reason", "court order", "-operator", "Olga",
		"-second-operator", "Sam Second", "-single-operator"); code != exitUsage {
		t.Fatalf("suspend with mutually exclusive flags: %d, want usage", code)
	}
	if code, _, errOut = runCLI("suspend", "start", "-database", db, "-network", "test-net",
		"-category", "legal_order", "-reason", "court order", "-operator", "Olga",
		"-second-operator", "Sam Second"); code != exitOK {
		t.Fatalf("suspend start with second operator: %d %s", code, errOut)
	}
	if code, _, errOut = runCLI("suspend", "lift", "-database", db, "-network", "test-net",
		"-reason", "order lifted", "-operator", "Olga", "-single-operator"); code != exitOK {
		t.Fatalf("suspend lift with explicit single-operator: %d %s", code, errOut)
	}
}
