package main

import (
	"bytes"
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"

	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func runCLI(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

var (
	cliSessionRE = regexp.MustCompile(`break-glass session (\S+) requested`)
	cliCodeRE    = regexp.MustCompile(`confirmation code \(shown once; give it only to [^)]*\): ([A-Z2-7-]+)`)
)

// asOperator sets the secrets the next break-glass command reads, clearing
// the others so nothing leaks from an earlier step.
func asOperator(t *testing.T, password, code string, sponsors ...string) {
	t.Helper()
	t.Setenv(breakGlassPasswordEnv, password)
	t.Setenv(breakGlassCodeEnv, code)
	sp := append(sponsors, "", "")
	t.Setenv(breakGlassSponsorPasswordEnv, sp[0])
	t.Setenv(breakGlassSecondSponsorPasswordEnv, sp[1])
}

// enrolCLIOperators enrols the fixture operators through the command: the
// first alone, the second with the first as sponsor (DEC-014 decision 16).
func enrolCLIOperators(t *testing.T, db string) {
	t.Helper()
	asOperator(t, tu.BreakGlassOperatorPassword, "")
	if code, _, e := runCLI("break-glass", "operator", "add", "-database", db, "-name", tu.BreakGlassOperator); code != exitOK {
		t.Fatalf("enrol first operator: %d %s", code, e)
	}
	asOperator(t, tu.BreakGlassSecondOperatorPassword, "", tu.BreakGlassOperatorPassword)
	if code, _, e := runCLI("break-glass", "operator", "add", "-database", db, "-name", tu.BreakGlassSecondOperator,
		"-sponsor", tu.BreakGlassOperator); code != exitOK {
		t.Fatalf("enrol second operator: %d %s", code, e)
	}
}

// openPendingCLI opens a session on the network as the fixture operator and
// returns its id and the printed confirmation code.
func openPendingCLI(t *testing.T, db, network, reason string, extra ...string) (string, string) {
	t.Helper()
	asOperator(t, tu.BreakGlassOperatorPassword, "")
	args := append([]string{"break-glass", "open", "-database", db, "-network", network, "-operator", tu.BreakGlassOperator,
		"-second-operator", tu.BreakGlassSecondOperator, "-reason", reason}, extra...)
	code, out, errOut := runCLI(args...)
	if code != exitOK {
		t.Fatalf("open: %d %s", code, errOut)
	}
	id, c := cliSessionRE.FindStringSubmatch(out), cliCodeRE.FindStringSubmatch(out)
	if id == nil || c == nil {
		t.Fatalf("open output lacks the session or the code: %q", out)
	}
	return id[1], c[1]
}

// openLiveCLI enrols the fixture operators if needed, opens a session and has
// the second operator confirm it, all through the command.
func openLiveCLI(t *testing.T, db, network, reason string, extra ...string) string {
	t.Helper()
	asOperator(t, "", "")
	if _, out, _ := runCLI("break-glass", "operator", "list", "-database", db); !strings.Contains(out, tu.BreakGlassSecondOperator) {
		enrolCLIOperators(t, db)
	}
	id, code := openPendingCLI(t, db, network, reason, extra...)
	asOperator(t, tu.BreakGlassSecondOperatorPassword, code)
	if c, _, e := runCLI("break-glass", "confirm", "-database", db, "-session", id, "-operator", tu.BreakGlassSecondOperator); c != exitOK {
		t.Fatalf("confirm: %d %s", c, e)
	}
	asOperator(t, "", "")
	return id
}

// SEC-013: the operator CLI opens, lists and closes sessions; the TTL is capped at four hours.
func TestBreakGlassCLI(t *testing.T) {
	db := seedDatabase(t, t.TempDir())
	id := openLiveCLI(t, db, "test-net", "ticket 9", "-ttl", "99h")
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var span int64
	if err := raw.QueryRow(`SELECT expires_at - opened_at FROM break_glass_sessions WHERE id = ?`, id).Scan(&span); err != nil {
		t.Fatal(err)
	}
	if span != 4*3600*1000 {
		t.Errorf("ttl %d ms, want the four hour cap", span)
	}
	code, out, _ := runCLI("break-glass", "list", "-database", db, "-network", "test-net")
	if code != exitOK || !strings.Contains(out, "Olga") || !strings.Contains(out, "Sam Second") || !strings.Contains(out, "open") || !strings.Contains(out, "ticket 9") {
		t.Errorf("list: %d %s", code, out)
	}
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = 'break_glass.opened'`).Scan(&n); err != nil || n != 2 {
		t.Errorf("opened audit rows (platform + network): %d %v", n, err)
	}
	if code, _, errOut := runCLI("break-glass", "close", "-database", db, "-session", id); code != exitOK {
		t.Errorf("close: %d %s", code, errOut)
	}
	if code, _, _ = runCLI("break-glass", "close", "-database", db, "-session", id); code != exitFailure {
		t.Errorf("second close: %d", code)
	}
	// grant-admin needs an open session.
	code, _, errOut := runCLI("break-glass", "grant-admin", "-database", db, "-network", "test-net", "-login", "nobody", "-reason", "x")
	if code != exitFailure || !strings.Contains(errOut, "break-glass") {
		t.Errorf("grant without session: %d %s", code, errOut)
	}
}

// DEC-014 decisions 17 to 19 through the command: a pending session gates
// nothing; the opener cannot confirm; the named operator confirms with their
// own password and the printed code, once.
func TestBreakGlassTwoPersonCLI(t *testing.T) {
	db := seedDatabase(t, t.TempDir())
	enrolCLIOperators(t, db)
	// The opener's password is checked.
	asOperator(t, "Zq81canary-wrong-pass", "")
	if code, out, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net", "-operator", tu.BreakGlassOperator,
		"-second-operator", tu.BreakGlassSecondOperator, "-reason", "ticket 3"); code != exitFailure || out != "" || !strings.Contains(errOut, "authentication failed") {
		t.Fatalf("open with a wrong password: %d %q %s", code, out, errOut)
	}
	id, code := openPendingCLI(t, db, "test-net", "ticket 3")
	gate := []string{"dual-control", "-database", db, "-network", "test-net", "-threshold-minor", "1000", "-reason", "ticket 3"}
	if c, out, errOut := runCLI(gate...); c != exitFailure || out != "" || !strings.Contains(errOut, "break-glass") {
		t.Fatalf("gated command with a pending session: %d %q %s", c, out, errOut)
	}
	confirm := func(op, pw, code string) (int, string) {
		asOperator(t, pw, code)
		c, _, errOut := runCLI("break-glass", "confirm", "-database", db, "-session", id, "-operator", op)
		return c, errOut
	}
	if c, errOut := confirm(tu.BreakGlassOperator, tu.BreakGlassOperatorPassword, code); c != exitFailure || !strings.Contains(errOut, "cannot confirm") {
		t.Fatalf("self confirmation: %d %s", c, errOut)
	}
	if c, errOut := confirm(tu.BreakGlassSecondOperator, tu.BreakGlassSecondOperatorPassword, "AAAA-AAAA"); c != exitFailure || !strings.Contains(errOut, "code does not match") {
		t.Fatalf("wrong code: %d %s", c, errOut)
	}
	if c, errOut := confirm(tu.BreakGlassSecondOperator, "Zq81canary-wrong-pass", code); c != exitFailure || !strings.Contains(errOut, "authentication failed") {
		t.Fatalf("wrong password: %d %s", c, errOut)
	}
	asOperator(t, "", "")
	if c, out, _ := runCLI("break-glass", "list", "-database", db, "-network", "test-net"); c != exitOK || !strings.Contains(out, "pending") {
		t.Fatalf("list while pending: %s", out)
	}
	if c, errOut := confirm(tu.BreakGlassSecondOperator, tu.BreakGlassSecondOperatorPassword, code); c != exitOK {
		t.Fatalf("confirm: %d %s", c, errOut)
	}
	if c, errOut := confirm(tu.BreakGlassSecondOperator, tu.BreakGlassSecondOperatorPassword, code); c != exitFailure || !strings.Contains(errOut, "already confirmed") {
		t.Fatalf("replayed confirmation: %d %s", c, errOut)
	}
	asOperator(t, "", "")
	if c, out, errOut := runCLI(gate...); c != exitOK || out == "" {
		t.Fatalf("gated command with a confirmed session: %d %q %s", c, out, errOut)
	}
	raw := tu.Must(sql.Open("sqlite", db))
	defer func() { _ = raw.Close() }()
	var refusals int
	tu.Must(0, raw.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = 'break_glass.confirm_refused' AND network_id = ''`).Scan(&refusals))
	if refusals != 4 {
		t.Errorf("platform refusal records = %d, want 4", refusals)
	}
	var leaks int
	tu.Must(0, raw.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE summary_after LIKE '%Zq81canary%' OR summary_after LIKE ? OR reason LIKE ?`,
		"%"+code+"%", "%"+code+"%").Scan(&leaks))
	if leaks != 0 {
		t.Errorf("%d audit rows hold a password or the code", leaks)
	}
}

// DEC-014 decisions 15 and 16: enrolment needs sponsors, disabling one
// authenticated operator; the registry listing never shows a hash.
func TestBreakGlassOperatorCommands(t *testing.T) {
	db := seedDatabase(t, t.TempDir())
	enrolCLIOperators(t, db)
	asOperator(t, "Zq81canary-operator-three", "", tu.BreakGlassOperatorPassword)
	if c, _, errOut := runCLI("break-glass", "operator", "add", "-database", db, "-name", "Carl", "-sponsor", tu.BreakGlassOperator); c != exitFailure || !strings.Contains(errOut, "exactly 2") {
		t.Fatalf("one sponsor for the third operator: %d %s", c, errOut)
	}
	asOperator(t, "Zq81canary-operator-three", "", tu.BreakGlassOperatorPassword, tu.BreakGlassSecondOperatorPassword)
	if c, out, errOut := runCLI("break-glass", "operator", "add", "-database", db, "-name", "Carl", "-sponsor", tu.BreakGlassOperator,
		"-second-sponsor", tu.BreakGlassSecondOperator); c != exitOK || !strings.Contains(out, "enrolled") {
		t.Fatalf("third operator: %d %s %s", c, out, errOut)
	}
	asOperator(t, "Zq81canary-operator-three", "")
	if c, out, errOut := runCLI("break-glass", "operator", "disable", "-database", db, "-name", tu.BreakGlassSecondOperator,
		"-by", "Carl", "-reason", "left the team"); c != exitOK || !strings.Contains(out, "disabled") {
		t.Fatalf("disable: %d %s %s", c, out, errOut)
	}
	asOperator(t, "", "")
	c, out, _ := runCLI("break-glass", "operator", "list", "-database", db)
	if c != exitOK || !strings.Contains(out, "Carl") || !strings.Contains(out, "disabled") || strings.Contains(out, "argon2") {
		t.Fatalf("operator list: %s", out)
	}
	// The disabled operator can no longer be named to confirm.
	asOperator(t, tu.BreakGlassOperatorPassword, "")
	if c, _, errOut := runCLI("break-glass", "open", "-database", db, "-network", "test-net", "-operator", tu.BreakGlassOperator,
		"-second-operator", tu.BreakGlassSecondOperator, "-reason", "ticket 4"); c != exitFailure || !strings.Contains(errOut, "disabled") {
		t.Fatalf("naming a disabled operator: %d %s", c, errOut)
	}
}

// Secrets come from stdin, one per line in the documented order, when the
// environment does not carry them.
func TestBreakGlassSecretsFromStdin(t *testing.T) {
	db := seedDatabase(t, t.TempDir())
	enrolCLIOperators(t, db)
	id, code := openPendingCLI(t, db, "test-net", "ticket 8")
	asOperator(t, "", "")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old; _ = r.Close() })
	if _, err := w.WriteString(tu.BreakGlassSecondOperatorPassword + "\n" + strings.ToLower(code) + "\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	if c, out, errOut := runCLI("break-glass", "confirm", "-database", db, "-session", id, "-operator", tu.BreakGlassSecondOperator); c != exitOK ||
		!strings.Contains(out, "confirmed by Sam Second") {
		t.Fatalf("confirm from stdin: %d %s %s", c, out, errOut)
	}
}

func TestBreakGlassAndEraseUsage(t *testing.T) {
	db := seedDatabase(t, t.TempDir())
	t.Setenv(breakGlassPasswordEnv, "Zq81canary-unused")
	for _, args := range [][]string{
		{"break-glass"},
		{"break-glass", "bogus", "-database", db},
		{"break-glass", "operator"},
		{"break-glass", "operator", "bogus", "-database", db},
		{"break-glass", "operator", "add", "-database", db},
		{"break-glass", "operator", "add", "-database", db, "-name", "X", "-second-sponsor", "Y"},
		{"break-glass", "operator", "disable", "-database", db, "-name", "X", "-by", "Y"},
		{"break-glass", "open", "-database", db, "-network", "test-net"},
		{"break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga", "-reason", "r"}, // no -second-operator (DEC-014)
		{"break-glass", "open", "-database", db, "-network", "test-net", "-operator", "Olga", "-second-operator", "Sam", "-reason", "two", "words"},
		{"break-glass", "confirm", "-database", db, "-session", "x"},
		{"break-glass", "grant-admin", "-database", db, "-network", "test-net"},
		{"erase-member", "-database", db, "-network", "test-net", "-member", "x", "-reason", "r"}, // no -confirm
	} {
		if code, _, _ := runCLI(args...); code != exitUsage {
			t.Errorf("%v: code %d, want usage", args, code)
		}
	}
	// confirm without a code: refused as usage before the database is touched.
	t.Setenv(breakGlassCodeEnv, "")
	old := os.Stdin
	os.Stdin = tu.Must(os.Open(os.DevNull))
	t.Cleanup(func() { _ = os.Stdin.Close(); os.Stdin = old })
	if code, _, errOut := runCLI("break-glass", "confirm", "-database", db, "-session", "x", "-operator", "Sam"); code != exitUsage || !strings.Contains(errOut, breakGlassCodeEnv) {
		t.Errorf("confirm without a code: %d %s", code, errOut)
	}
	// Refused cleanly for an unknown or active member.
	code, _, errOut := runCLI("erase-member", "-database", db, "-network", "test-net", "-member", "x", "-reason", "r", "-confirm")
	if code != exitFailure || !strings.Contains(errOut, "not found") {
		t.Errorf("unknown member: %d %s", code, errOut)
	}
	if _, out, _ := runCLI("help"); !strings.Contains(out, "break-glass") || !strings.Contains(out, "erase-member") {
		t.Error("help lacks the new commands")
	}
}
