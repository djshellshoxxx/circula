package main

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// openTestBreakGlass opens a session on test-net through the command.
func openTestBreakGlass(t *testing.T, db string) {
	t.Helper()
	if code, _, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga",
		"-second-operator", "Sam Second", "-reason", "ticket 14"); code != exitOK {
		t.Fatalf("open: %d %s", code, errOut)
	}
}

func rawCount(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%v: %s", err, q)
	}
	return n
}

// DEC-014 (SEC-013): opening a session names a second operator, distinct from
// the first; both are in the audit payloads, the listing and the inbox notice
// every administrator receives on open and on close.
func TestBreakGlassOpenNeedsDistinctSecondOperator(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	code, _, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga",
		"-second-operator", " olga ", "-reason", "ticket 9")
	if code != exitFailure || !strings.Contains(errOut, "second person") {
		t.Fatalf("second operator equal to the operator: %d %s", code, errOut)
	}
	code, _, errOut = runCLI("break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga",
		"-second-operator", "Sam Second", "-reason", "ticket 9")
	if code != exitOK {
		t.Fatalf("open: %d %s", code, errOut)
	}
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if n := rawCount(t, raw, `SELECT COUNT(*) FROM audit_events WHERE action = 'break_glass.opened' AND summary_after LIKE '%Sam Second%'`); n != 2 {
		t.Errorf("opened events naming the second operator (platform + network): %d", n)
	}
	var title, body, id string
	if err := raw.QueryRow(`SELECT title, body FROM notifications WHERE kind = ?`, service.NotifBreakGlassOpened).Scan(&title, &body); err != nil {
		t.Fatalf("open notice: %v", err)
	}
	for _, want := range []string{"Olga", "Sam Second", "ticket 9", "expires"} {
		if !strings.Contains(body, want) {
			t.Errorf("open notice %q lacks %q", body, want)
		}
	}
	if err := raw.QueryRow(`SELECT id FROM break_glass_sessions`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut = runCLI("break-glass", "close", "-database", db, "-session", id, "-reason", "repair finished"); code != exitOK {
		t.Fatalf("close: %d %s", code, errOut)
	}
	if err := raw.QueryRow(`SELECT body FROM notifications WHERE kind = ?`, service.NotifBreakGlassClosed).Scan(&body); err != nil {
		t.Fatalf("close notice: %v", err)
	}
	for _, want := range []string{"Olga", "Sam Second", "repair finished"} {
		if !strings.Contains(body, want) {
			t.Errorf("close notice %q lacks %q", body, want)
		}
	}
}

// A3-04, SEC-011 B.1 (DEC-014): the operator's threshold and limit commands
// fail closed without a live break-glass session of the network and work
// inside one, audited as the platform operator at platform and network scope.
func TestOperatorControlCommandsNeedBreakGlass(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	commands := [][]string{
		{"dual-control", "-database", db, "-network", "test-net", "-threshold-minor", "1000", "-reason", "ticket 12"},
		{"credit-limit", "-database", db, "-network", "test-net", "-login", "founder01", "-limit-minor", "500000", "-reason", "ticket 12"},
		{"network-limits", "-database", db, "-network", "test-net", "-default-limit-minor", "500000", "-signup-grant-minor", "0", "-reason", "ticket 12"},
	}
	for _, args := range commands {
		code, out, errOut := runCLI(args...)
		if code != exitFailure || out != "" || !strings.Contains(errOut, "break-glass") {
			t.Errorf("%s without a session: %d %q %s", args[0], code, out, errOut)
		}
	}
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	const changes = `SELECT COUNT(*) FROM audit_events WHERE action IN (?, ?) AND actor_type = 'platform_operator'`
	if n := rawCount(t, raw, changes, domain.ActLimitChanged, domain.ActPolicyChanged); n != 0 {
		t.Fatalf("refused commands left %d change events", n)
	}
	if code, _, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga",
		"-second-operator", "Sam Second", "-reason", "ticket 12"); code != exitOK {
		t.Fatalf("open: %d %s", code, errOut)
	}
	for _, args := range commands {
		if code, out, errOut := runCLI(args...); code != exitOK || out == "" {
			t.Errorf("%s with a session: %d %q %s", args[0], code, out, errOut)
		}
	}
	// dual-control and network-limits each change the policy; credit-limit the account. Two scopes each.
	if n := rawCount(t, raw, changes, domain.ActLimitChanged, domain.ActPolicyChanged); n != 6 {
		t.Errorf("operator change events (platform + network): %d, want 6", n)
	}
	if n := rawCount(t, raw, `SELECT COUNT(*) FROM notifications WHERE kind = ? AND body LIKE 'The platform operator%'`, service.NotifAdminLimit); n != 1 {
		t.Errorf("member notices of the limit change: %d", n)
	}
	// Lowering the default is never an operator raise (GOV-003 notice applies).
	code, _, errOut := runCLI("network-limits", "-database", db, "-network", "test-net", "-default-limit-minor", "1", "-reason", "ticket 13")
	if code != exitFailure || !strings.Contains(errOut, "only raises") {
		t.Errorf("lowering through network-limits: %d %s", code, errOut)
	}
}

func TestOperatorLimitCommandUsage(t *testing.T) {
	db := seedDatabase(t, t.TempDir())
	for _, args := range [][]string{
		{"credit-limit", "-database", db, "-network", "test-net", "-login", "founder01", "-reason", "r"}, // no -limit-minor
		{"credit-limit", "-database", db, "-network", "test-net", "-login", "founder01", "-limit-minor", "5", "-reason", "r", "-expires", "soon"},
		{"network-limits", "-database", db, "-network", "test-net", "-reason", "r"}, // no value
		{"network-limits", "-database", db, "-default-limit-minor", "5", "-reason", "r"},
	} {
		if code, _, _ := runCLI(args...); code != exitUsage {
			t.Errorf("%v: code %d, want usage", args, code)
		}
	}
	if _, out, _ := runCLI("help"); !strings.Contains(out, "credit-limit") || !strings.Contains(out, "network-limits") {
		t.Error("help lacks the limit commands")
	}
}

// A3-04 (DEC-014 d): reset-mfa and unlock for an administrator need a live
// session; a person who administers nothing is unchanged.
func TestOperatorResetMFAAndUnlockForAdministratorsNeedBreakGlass(t *testing.T) {
	allowSyntheticPlaintext(t)
	db := seedDatabase(t, t.TempDir())
	raw, err := openRaw(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(`INSERT INTO login_throttle(login,failures,locked_until) VALUES ('founder01',9,9999999999999)`); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"reset-mfa", "-database", db, "-login", "founder01", "-reason", "ticket 15"},
		{"unlock", "-database", db, "-login", "founder01"},
	} {
		code, out, errOut := runCLI(args...)
		if code != exitFailure || out != "" || !strings.Contains(errOut, "break-glass") {
			t.Errorf("%s without a session: %d %q %s", args[0], code, out, errOut)
		}
	}
	if n := rawCount(t, raw, `SELECT COUNT(*) FROM login_throttle`); n != 1 {
		t.Errorf("the refused unlock cleared lockouts: %d rows left", n)
	}
	if n := rawCount(t, raw, `SELECT COUNT(*) FROM audit_events WHERE action IN (?, ?)`, domain.ActMFAReset, domain.ActLoginUnlocked); n != 0 {
		t.Errorf("refused commands left %d audit events", n)
	}
	openTestBreakGlass(t, db)
	if code, out, errOut := runCLI("unlock", "-database", db, "-login", "founder01"); code != exitOK || out == "" {
		t.Errorf("unlock with a session: %d %q %s", code, out, errOut)
	}
}
