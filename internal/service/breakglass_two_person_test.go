package service_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/passwordwork"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// DEC-014 technical two-person rule: addenda/SEC-013 decisions 15 to 21.

const (
	opA, pwA = tu.BreakGlassOperator, tu.BreakGlassOperatorPassword
	opB, pwB = tu.BreakGlassSecondOperator, tu.BreakGlassSecondOperatorPassword
	opC, pwC = "Carl Third", "Zq81canary-operator-three"
	// ghost matches no operator. Refusals must never record it: a name that
	// matched nothing may be a password typed into the wrong field.
	ghost = "Zq81canary Ghost"
)

func cred(name, pw string) service.OperatorCredential {
	return service.OperatorCredential{Name: name, Password: pw}
}

// withThreeOperators enrols Olga, Sam Second and Carl Third.
func (w *world) withThreeOperators() {
	w.T.Helper()
	tu.EnsureBreakGlassOperators(w.T, w.Ctx, w.Svc)
	tu.Must(w.Svc.EnrollPlatformOperator(w.Ctx, sys, service.EnrollOperatorInput{Name: opC, Password: pwC,
		Sponsors: []service.OperatorCredential{cred(opA, pwA), cred(opB, pwB)}}))
}

// openPending opens a session as Olga naming Sam Second.
func (w *world) openPending(ttl time.Duration) (*domain.BreakGlassSession, string) {
	w.T.Helper()
	return tu.OpenPendingBreakGlass(w.T, w.Ctx, w.Svc, "demo", "ticket 42: repair", ttl)
}

func (w *world) confirm(id, name, pw, code string) (*domain.BreakGlassSession, error) {
	return w.Svc.ConfirmBreakGlass(w.Ctx, sys, service.ConfirmBreakGlassInput{SessionID: id, Operator: name, Password: pw, Code: code})
}

// auditAfter returns the decoded summaries of every event with the action at
// the scope, oldest first.
func (w *world) auditAfter(netID, action string) []map[string]any {
	w.T.Helper()
	var out []map[string]any
	err := w.Store.View(w.Ctx, func(tx store.Tx) error {
		evs, err := tx.ListAudit(netID, store.AuditFilter{Action: action, Limit: 500})
		for i := range evs { // ListAudit returns the oldest first
			m := map[string]any{}
			if evs[i].SummaryAfter != "" {
				if err := json.Unmarshal([]byte(evs[i].SummaryAfter), &m); err != nil {
					return err
				}
			}
			m["_target"] = evs[i].TargetID
			out = append(out, m)
		}
		return err
	})
	if err != nil {
		w.T.Fatal(err)
	}
	return out
}

// lastRefusalReason is the reason code of the newest confirm_refused event at the scope.
func (w *world) lastRefusalReason(netID string) string {
	w.T.Helper()
	evs := w.auditAfter(netID, domain.ActBreakGlassConfirmRefused)
	if len(evs) == 0 {
		return ""
	}
	r, _ := evs[len(evs)-1]["reason"].(string)
	return r
}

// noSecretsInDatabase scans every text value of every table for the secrets.
func noSecretsInDatabase(t *testing.T, w *world, secrets ...string) {
	t.Helper()
	db := w.Store.DB()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		tu.Must(0, rows.Scan(&n))
		tables = append(tables, n)
	}
	_ = rows.Close()
	for _, table := range tables {
		r, err := db.Query("SELECT * FROM " + table)
		if err != nil {
			t.Fatal(err)
		}
		cols := tu.Must(r.Columns())
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for r.Next() {
			tu.Must(0, r.Scan(ptrs...))
			for i, v := range vals {
				var s string
				switch x := v.(type) {
				case string:
					s = x
				case []byte:
					s = string(x)
				default:
					continue
				}
				for _, secret := range secrets {
					if secret != "" && strings.Contains(strings.ToUpper(s), strings.ToUpper(secret)) {
						t.Errorf("secret found in %s.%s", table, cols[i])
					}
				}
			}
		}
		_ = r.Close()
	}
}

// Decisions 15 and 16: the registry, enrolment sponsors and disabling.
func TestPlatformOperatorEnrolment(t *testing.T) {
	w := newWorld(t, nil)
	enrol := func(name, pw string, sponsors ...service.OperatorCredential) error {
		_, err := w.Svc.EnrollPlatformOperator(w.Ctx, sys, service.EnrollOperatorInput{Name: name, Password: pw, Sponsors: sponsors})
		return err
	}
	// Bootstrap: an empty registry takes the first operator alone, and only alone.
	wantCode(t, enrol(opA, pwA, cred("Ghost", pwB)), domain.ErrValidation)
	tu.Must(0, enrol(opA, pwA))
	// Weak or name-derived passwords are refused like a person's.
	wantCode(t, enrol(opB, "short"), domain.ErrValidation)
	wantCode(t, enrol("Zq81canaryname", "Zq81canaryname-pass", cred(opA, pwA)), domain.ErrValidation)
	// The second needs the first as sponsor, authenticated.
	wantCode(t, enrol(opB, pwB), domain.ErrValidation)
	wantCode(t, enrol(opB, pwB, cred(opA, "Zq81canary-wrong-pass")), domain.ErrUnauthenticated)
	wantCode(t, enrol(opB, pwB, cred(opB, pwB)), domain.ErrValidation) // cannot sponsor oneself
	tu.Must(0, enrol(opB, pwB, cred(opA, pwA)))
	// From two operators on, every enrolment needs two distinct authenticated sponsors.
	wantCode(t, enrol(opC, pwC, cred(opA, pwA)), domain.ErrValidation)
	wantCode(t, enrol(opC, pwC, cred(opA, pwA), cred(" olga ", pwA)), domain.ErrValidation)
	wantCode(t, enrol(opC, pwC, cred(opA, pwA), cred(opB, "Zq81canary-wrong-pass")), domain.ErrUnauthenticated)
	wantCode(t, enrol(opC, pwC, cred(opA, pwA), cred(ghost, pwB)), domain.ErrUnauthenticated)
	tu.Must(0, enrol(opC, pwC, cred(opA, pwA), cred(opB, pwB)))
	wantCode(t, enrol("OLGA", "Zq81canary-other-pass", cred(opB, pwB), cred(opC, pwC)), domain.ErrConflict)

	// Disabling: one authenticated active operator; once; never by a disabled one.
	disable := func(name string, by service.OperatorCredential) error {
		_, err := w.Svc.DisablePlatformOperator(w.Ctx, sys, name, by, "left the team")
		return err
	}
	wantCode(t, disable(opB, cred(opC, "Zq81canary-wrong-pass")), domain.ErrUnauthenticated)
	tu.Must(0, disable(opB, cred(opC, pwC)))
	wantCode(t, disable(opB, cred(opC, pwC)), domain.ErrInvalidState)
	wantCode(t, disable(opC, cred(opB, pwB)), domain.ErrUnauthenticated)
	wantCode(t, disable("Nobody", cred(opC, pwC)), domain.ErrNotFound)
	// A disabled operator still counts: two sponsors are needed and must be active.
	wantCode(t, enrol("Dora", "Zq81canary-operator-four", cred(opA, pwA)), domain.ErrValidation)
	wantCode(t, enrol("Dora", "Zq81canary-operator-four", cred(opA, pwA), cred(opB, pwB)), domain.ErrForbidden)
	tu.Must(0, enrol("Dora", "Zq81canary-operator-four", cred(opA, pwA), cred(opC, pwC)))

	ops := tu.Must(w.Svc.ListPlatformOperators(w.Ctx, sys))
	status := map[string]string{}
	for _, o := range ops {
		status[o.Name] = o.Status
	}
	if len(ops) != 4 || status[opB] != "disabled" || status[opA] != "active" || status["Dora"] != "active" {
		t.Fatalf("registry = %v", status)
	}
	plat := w.auditActions("")
	if countStr(plat, domain.ActPlatformOperatorEnrolled) != 4 || countStr(plat, domain.ActPlatformOperatorDisabled) != 1 {
		t.Errorf("enrol/disable events: %v", plat)
	}
	reasons := map[string]int{}
	for _, e := range w.auditAfter("", domain.ActPlatformOperatorRefused) {
		reasons[fmt.Sprint(e["attempt"], "/", e["reason"])]++
	}
	want := map[string]int{"enroll/authentication_failed": 3, "enroll/sponsor_disabled": 1,
		"disable/authentication_failed": 1, "disable/operator_disabled": 1}
	if fmt.Sprint(reasons) != fmt.Sprint(want) {
		t.Errorf("refusals = %v, want %v", reasons, want)
	}
	if first := w.auditAfter("", domain.ActPlatformOperatorEnrolled)[0]; first["bootstrap"] != true || first["name"] != opA {
		t.Errorf("bootstrap enrolment event = %v", first)
	}
	noSecretsInDatabase(t, w, "Zq81canary")
}

// Decision 15: the registry is append-only; only active -> disabled, once.
// Requests and confirmations cannot be changed or removed.
func TestPlatformOperatorSchemaIsAppendOnly(t *testing.T) {
	w := newWorld(t, nil)
	b := tu.LiveBreakGlass(t, w.Ctx, w.Svc, "demo", "ticket 1", time.Hour)
	db := w.Store.DB()
	for _, q := range []string{
		`DELETE FROM platform_operators WHERE name = 'Olga'`,
		`UPDATE platform_operators SET name = 'Mallory' WHERE name = 'Olga'`,
		`UPDATE platform_operators SET name = 'OLGA' WHERE name = 'Olga'`,
		`UPDATE platform_operators SET password_hash = 'x' WHERE name = 'Olga'`,
		`UPDATE platform_operators SET created_at = 1 WHERE name = 'Olga'`,
		`UPDATE platform_operators SET status = 'active', disabled_at = NULL WHERE name = 'Olga'`,
		`DELETE FROM break_glass_requests`,
		`UPDATE break_glass_requests SET confirm_by = confirm_by + 1`,
		`UPDATE break_glass_requests SET second_operator_id = operator_id`,
		`DELETE FROM break_glass_confirmations`,
		`UPDATE break_glass_confirmations SET confirmed_at = 1`,
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("schema accepted %q", q)
		}
	}
	if _, err := db.Exec(`UPDATE platform_operators SET status = 'disabled', disabled_at = 5 WHERE name = 'Olga'`); err != nil {
		t.Fatalf("disabling refused: %v", err)
	}
	for _, q := range []string{
		`UPDATE platform_operators SET status = 'active', disabled_at = NULL WHERE name = 'Olga'`,
		`UPDATE platform_operators SET disabled_at = 6 WHERE name = 'Olga'`,
	} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("schema accepted %q on a disabled operator", q)
		}
	}
	if b.ConfirmedAt == nil {
		t.Fatal("fixture session not confirmed")
	}
}

// Decision 18 backstop: the schema itself refuses a confirmation by anyone
// but the named second operator, late, on a closed session, or twice.
func TestBreakGlassConfirmationSchemaBackstop(t *testing.T) {
	w := newWorld(t, nil)
	w.withThreeOperators()
	ids := map[string]string{}
	for _, o := range tu.Must(w.Svc.ListPlatformOperators(w.Ctx, sys)) {
		ids[o.Name] = o.ID
	}
	b, _ := w.openPending(time.Hour)
	db := w.Store.DB()
	ins := func(op string, at time.Time) error {
		_, err := db.Exec(`INSERT INTO break_glass_confirmations(session_id,operator_id,confirmed_at) VALUES (?,?,?)`,
			b.ID, ids[op], at.UnixMilli())
		return err
	}
	now := w.Clock.Now()
	if ins(opA, now) == nil || ins(opC, now) == nil || ins(opB, b.ConfirmBy.Add(0)) == nil {
		t.Fatal("schema accepted a confirmation by the opener, a third operator or at the deadline")
	}
	if err := ins(opB, now); err != nil {
		t.Fatalf("named second operator refused by the schema: %v", err)
	}
	if ins(opB, now) == nil {
		t.Fatal("schema accepted a second confirmation")
	}
	c, _ := w.openPending(time.Hour)
	tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, c.ID, "not needed"))
	if _, err := db.Exec(`INSERT INTO break_glass_confirmations(session_id,operator_id,confirmed_at) VALUES (?,?,?)`,
		c.ID, ids[opB], now.UnixMilli()); err == nil {
		t.Fatal("schema accepted a confirmation of a closed session")
	}
	tu.Must(db.Exec(`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at)
		VALUES ('bg-x',?,'Olga','r',?,?)`, w.net.ID, now.UnixMilli(), now.Add(time.Hour).UnixMilli()))
	req := func(second string) error {
		_, err := db.Exec(`INSERT INTO break_glass_requests(session_id,operator_id,second_operator_id,code_hash,confirm_by)
			VALUES ('bg-x',?,?,?,?)`, ids[opA], ids[second], strings.Repeat("0", 64), now.Add(time.Minute).UnixMilli())
		return err
	}
	if req(opA) == nil {
		t.Fatal("schema accepted a request naming the opener as second operator")
	}
	tu.Must(0, req(opB))
}

// Decision 17: opening authenticates A; B must be another active operator.
// Refusals are audited and leave no session.
func TestBreakGlassOpenNeedsAuthenticatedDistinctOperators(t *testing.T) {
	w := newWorld(t, nil)
	w.withThreeOperators()
	open := func(op, pw, second string) error {
		_, _, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{Network: "demo", Operator: op, Password: pw,
			SecondOperator: second, Reason: "ticket 5", TTL: time.Hour})
		return err
	}
	wantCode(t, open(opA, "Zq81canary-wrong-pass", opB), domain.ErrUnauthenticated)
	wantCode(t, open(ghost, pwA, opB), domain.ErrUnauthenticated)
	wantCode(t, open(opA, "", opB), domain.ErrUnauthenticated)
	wantCode(t, open(opA, pwA, "Nobody"), domain.ErrValidation)
	if err := open(opA, pwA, " SAM second "); err != nil { // the registry lookup ignores ASCII case
		t.Fatalf("case-insensitive second operator: %v", err)
	}
	tu.Must(w.Svc.DisablePlatformOperator(w.Ctx, sys, opC, cred(opC, pwC), "leaving"))
	wantCode(t, open(opA, pwA, opC), domain.ErrValidation)
	wantCode(t, open(opC, pwC, opA), domain.ErrUnauthenticated)
	if n := len(tu.Must(w.Svc.ListBreakGlassOperator(w.Ctx, sys, "demo", service.Page{}))); n != 1 {
		t.Fatalf("refused opens left sessions: %d (only the case-insensitive one opened)", n)
	}
	noSecretsInDatabase(t, w, "Zq81canary")
	got := map[string]int{}
	for _, e := range w.auditAfter(w.net.ID, domain.ActBreakGlassOpenRefused) {
		got[e["reason"].(string)]++
		if e["_target"] != w.net.ID {
			t.Errorf("refusal target %v", e["_target"])
		}
	}
	want := map[string]int{"authentication_failed": 3, "second_operator_unknown": 1, "second_operator_disabled": 1, "operator_disabled": 1}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("network-scope open refusals = %v, want %v", got, want)
	}
	if n := countStr(w.auditActions(""), domain.ActBreakGlassOpenRefused); n != 6 {
		t.Errorf("platform-scope open refusals = %d", n)
	}

	// A good open is pending, with a code, a 15 minute window and the time box from opening.
	b, code, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{Network: "demo", Operator: opA, Password: pwA,
		SecondOperator: opB, Reason: "ticket 6", TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[A-Z2-7]{4}(-[A-Z2-7]{4}){5}$`).MatchString(code) {
		t.Errorf("code format %q", code)
	}
	now := w.Clock.Now()
	if b.Status(now) != "pending" || b.LiveAt(now) || !b.ConfirmBy.Equal(b.OpenedAt.Add(15*time.Minute)) || b.OperatorLabel != opA {
		t.Errorf("opened session = %+v", b)
	}
	short, _, err := w.Svc.OpenBreakGlass(w.Ctx, sys, service.OpenBreakGlassInput{Network: "demo", Operator: opA, Password: pwA,
		SecondOperator: opB, Reason: "ticket 7", TTL: 5 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if !short.ConfirmBy.Equal(short.ExpiresAt) {
		t.Errorf("window %v runs past expiry %v", short.ConfirmBy, short.ExpiresAt)
	}
	opened := w.auditAfter(w.net.ID, domain.ActBreakGlassOpened)
	last := opened[len(opened)-1]
	if last["status"] != "pending" || last["second_operator"] != opB || last["operator"] != opA || last["confirm_by"] == nil {
		t.Errorf("opened event = %v", last)
	}
}

// Decision 19: a pending session grants nothing, refused exactly like none.
func TestBreakGlassPendingGrantsNothing(t *testing.T) {
	w := newWorld(t, nil)
	none := w.Svc.RequireBreakGlass(w.Ctx, w.net.ID)
	wantCode(t, none, domain.ErrForbidden)
	gates := func() []error {
		_, grant := w.Svc.GrantBreakGlassAdmin(w.Ctx, sys, service.GrantBreakGlassInput{Network: "demo", Login: "ana@example.org", Reason: "x"})
		_, reset := w.Svc.OperatorResetPassword(w.Ctx, sys, "admin@example.org", "ticket 9")
		return []error{w.Svc.RequireBreakGlass(w.Ctx, w.net.ID), grant, reset,
			w.Svc.OperatorSetDualControl(w.Ctx, sys, "demo", 500, "ticket 9")}
	}
	before := gates()
	b, code := w.openPending(time.Hour)
	pending := gates()
	for i := range before {
		if before[i] == nil || pending[i] == nil || before[i].Error() != pending[i].Error() {
			t.Errorf("gate %d: without session %v, pending %v", i, before[i], pending[i])
		}
	}
	got := tu.Must(w.Svc.ListBreakGlass(w.Ctx, w.admin, w.net.ID, service.Page{}))
	if len(got) != 1 || got[0].Status(w.Clock.Now()) != "pending" {
		t.Fatalf("administrators' listing: %+v", got)
	}
	// A grant row on a pending session (only reachable by writing the
	// database) gives no role either: roles need a confirmed session.
	if _, err := w.Store.DB().Exec(`INSERT INTO break_glass_grants(id,session_id,network_id,member_id,role,granted_at) VALUES ('g-x',?,?,?,'admin',0)`,
		b.ID, w.net.ID, w.aM.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Svc.ListBreakGlass(w.Ctx, w.a, w.net.ID, service.Page{}); err == nil {
		t.Fatal("a pending grant made the member an administrator")
	}
	tu.Must(w.confirm(b.ID, opB, pwB, code))
	if err := w.Svc.RequireBreakGlass(w.Ctx, w.net.ID); err != nil {
		t.Fatalf("confirmed session not live: %v", err)
	}
	if _, err := w.Svc.ListBreakGlass(w.Ctx, w.a, w.net.ID, service.Page{}); err != nil {
		t.Fatalf("grant of a confirmed session does not apply: %v", err)
	}
	tu.Must(0, w.Svc.OperatorSetDualControl(w.Ctx, sys, "demo", 500, "ticket 9"))
}

// Decision 18: every refusal, audited with its reason; the session stays pending.
func TestBreakGlassConfirmRefusals(t *testing.T) {
	w := newWorld(t, nil)
	w.withThreeOperators()
	type tc struct {
		name   string
		setup  func() (id, op, pw, code string)
		want   *domain.Error
		reason string
		scope  string // "" platform only, "net" both
	}
	cases := []tc{
		{"self confirm", func() (string, string, string, string) {
			b, code := w.openPending(time.Hour)
			return b.ID, opA, pwA, code
		}, domain.ErrForbidden, "self_confirm", "net"},
		{"not the named operator", func() (string, string, string, string) {
			b, code := w.openPending(time.Hour)
			return b.ID, opC, pwC, code
		}, domain.ErrForbidden, "not_named_operator", "net"},
		{"wrong code", func() (string, string, string, string) {
			b, _ := w.openPending(time.Hour)
			return b.ID, opB, pwB, "AAAA-AAAA-AAAA-AAAA-AAAA-AAAA"
		}, domain.ErrForbidden, "wrong_code", "net"},
		{"code of another session", func() (string, string, string, string) {
			b, _ := w.openPending(time.Hour)
			_, other := w.openPending(time.Hour)
			return b.ID, opB, pwB, other
		}, domain.ErrForbidden, "wrong_code", "net"},
		{"bad password", func() (string, string, string, string) {
			b, code := w.openPending(time.Hour)
			return b.ID, opB, "Zq81canary-wrong-pass", code
		}, domain.ErrUnauthenticated, "authentication_failed", "net"},
		{"unknown operator", func() (string, string, string, string) {
			b, code := w.openPending(time.Hour)
			return b.ID, ghost, pwB, code
		}, domain.ErrUnauthenticated, "authentication_failed", "net"},
		{"unknown session", func() (string, string, string, string) {
			_, code := w.openPending(time.Hour)
			return "no-such-session", opB, pwB, code
		}, domain.ErrNotFound, "unknown_session", ""},
		{"replay", func() (string, string, string, string) {
			b, code := w.openPending(time.Hour)
			tu.Must(w.confirm(b.ID, opB, pwB, code))
			return b.ID, opB, pwB, code
		}, domain.ErrInvalidState, "already_confirmed", "net"},
		{"window passed", func() (string, string, string, string) {
			b, code := w.openPending(time.Hour)
			w.Clock.Advance(domain.BreakGlassConfirmWindow)
			return b.ID, opB, pwB, code
		}, domain.ErrInvalidState, "closed", "net"},
		{"closed by the opener", func() (string, string, string, string) {
			b, code := w.openPending(time.Hour)
			tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, b.ID, "not needed"))
			return b.ID, opB, pwB, code
		}, domain.ErrInvalidState, "closed", "net"},
		{"legacy session without request", func() (string, string, string, string) {
			now := w.Clock.Now().UnixMilli()
			tu.Must(w.Store.DB().Exec(`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at)
				VALUES ('legacy-1',?,'Olga','old',?,?)`, w.net.ID, now, now+3600000))
			return "legacy-1", opB, pwB, "AAAA"
		}, domain.ErrInvalidState, "no_request", "net"},
	}
	noSecretsInDatabase(t, w, "Zq81canary")
	// Disabled operators: the named one, then the opener, each in its own world.
	// One world, run in order (the window case moves the clock).
	for _, c := range cases {
		id, op, pw, code := c.setup()
		before := len(w.auditAfter("", domain.ActBreakGlassConfirmRefused))
		_, err := w.confirm(id, op, pw, code)
		if err == nil || domain.CodeOf(err) != c.want.Code {
			t.Errorf("%s: error %v, want code %q", c.name, err, c.want.Code)
		}
		if got := len(w.auditAfter("", domain.ActBreakGlassConfirmRefused)); got != before+1 {
			t.Errorf("%s: platform refusals %d -> %d", c.name, before, got)
		}
		if r := w.lastRefusalReason(""); r != c.reason {
			t.Errorf("%s: platform reason %q, want %q", c.name, r, c.reason)
		}
		if c.scope == "net" {
			if r := w.lastRefusalReason(w.net.ID); r != c.reason {
				t.Errorf("%s: network reason %q, want %q", c.name, r, c.reason)
			}
		}
		if c.reason != "already_confirmed" {
			if err := w.Svc.RequireBreakGlass(w.Ctx, w.net.ID); err == nil {
				t.Errorf("%s: a refused confirmation made a session live", c.name)
			}
			continue
		}
		// The replay changed nothing: still exactly one confirmation row.
		var n int
		tu.Must(0, w.Store.DB().QueryRow(`SELECT count(*) FROM break_glass_confirmations WHERE session_id = ?`, id).Scan(&n))
		if n != 1 {
			t.Errorf("confirmations after replay = %d", n)
		}
		tu.Must(w.Svc.CloseBreakGlass(w.Ctx, sys, id, "done"))
	}
	t.Run("named operator disabled", func(t *testing.T) {
		w := newWorld(t, nil)
		w.withThreeOperators()
		b, code := w.openPending(time.Hour)
		tu.Must(w.Svc.DisablePlatformOperator(w.Ctx, sys, opB, cred(opC, pwC), "compromised"))
		_, err := w.confirm(b.ID, opB, pwB, code)
		wantCode(t, err, domain.ErrForbidden)
		if r := w.lastRefusalReason(w.net.ID); r != "operator_disabled" {
			t.Errorf("reason %q", r)
		}
	})
	t.Run("opener disabled", func(t *testing.T) {
		w := newWorld(t, nil)
		w.withThreeOperators()
		b, code := w.openPending(time.Hour)
		tu.Must(w.Svc.DisablePlatformOperator(w.Ctx, sys, opA, cred(opC, pwC), "compromised"))
		_, err := w.confirm(b.ID, opB, pwB, code)
		wantCode(t, err, domain.ErrForbidden)
		if r := w.lastRefusalReason(w.net.ID); r != "opener_disabled" {
			t.Errorf("reason %q", r)
		}
		wantCode(t, w.Svc.RequireBreakGlass(w.Ctx, w.net.ID), domain.ErrForbidden)
	})
	// Lower-case, spaced code typed from dictation still matches; input
	// bounds are validated before any work.
	t.Run("normalised code and bounds", func(t *testing.T) {
		w := newWorld(t, nil)
		b, code := w.openPending(time.Hour)
		_, err := w.confirm(b.ID, opB, pwB, "")
		wantCode(t, err, domain.ErrValidation)
		_, err = w.confirm(b.ID, opB, pwB, strings.Repeat("A", 200))
		wantCode(t, err, domain.ErrValidation)
		_, err = w.confirm("", opB, pwB, code)
		wantCode(t, err, domain.ErrValidation)
		got := tu.Must(w.confirm(b.ID, " "+strings.ToLower(opB)+" ", pwB, strings.ToLower(strings.ReplaceAll(code, "-", " "))))
		if got.ConfirmedAt == nil || got.Status(w.Clock.Now()) != "open" {
			t.Fatalf("confirmed = %+v", got)
		}
	})
}

// Decision 18: of concurrent confirmations exactly one wins. Run with -race.
func TestBreakGlassConcurrentConfirmOneWins(t *testing.T) {
	const n = 8
	// Admit every password check at once, so all n attempts reach the write
	// unit and race there rather than being refused as busy earlier.
	w := newWorldCfg(t, nil, func(c *service.Config) { c.PasswordWork = tu.Must(passwordwork.New(n + 1)) })
	b, code := w.openPending(time.Hour)
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = w.confirm(b.ID, opB, pwB, code)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case domain.CodeOf(err) != domain.CodeInvalidState:
			t.Errorf("loser error %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d confirmations succeeded, want exactly 1", ok)
	}
	var rows int
	tu.Must(0, w.Store.DB().QueryRow(`SELECT count(*) FROM break_glass_confirmations`).Scan(&rows))
	if rows != 1 || countStr(w.auditActions(w.net.ID), domain.ActBreakGlassConfirmed) != 1 ||
		len(w.auditAfter(w.net.ID, domain.ActBreakGlassConfirmRefused)) != n-1 {
		t.Fatalf("rows %d, audit %v", rows, w.auditActions(w.net.ID))
	}
	if got := notificationBodies(t, w, w.admin, service.NotifBreakGlassConfirmed); len(got) != 1 {
		t.Errorf("confirmed notices = %d", len(got))
	}
}

// Decision 20: an unconfirmed session lapses at its deadline, lazily or by
// the job, audited and notified; a legacy open session lapses at once.
func TestBreakGlassPendingLapses(t *testing.T) {
	w := newWorld(t, nil)
	b, _ := w.openPending(time.Hour)
	w.Clock.Advance(domain.BreakGlassConfirmWindow - time.Millisecond)
	if n := tu.Must(w.Svc.ExpireBreakGlass(w.Ctx, sys)); n != 0 {
		t.Fatalf("lapsed %d sessions one millisecond early", n)
	}
	w.Clock.Advance(time.Millisecond)
	if got := tu.Must(w.Svc.ListBreakGlass(w.Ctx, w.admin, w.net.ID, service.Page{}))[0].Status(w.Clock.Now()); got != "unconfirmed" {
		t.Errorf("status at the deadline before the job = %q", got)
	}
	if n := tu.Must(w.Svc.ExpireBreakGlass(w.Ctx, sys)); n != 1 {
		t.Fatalf("job lapsed %d sessions", n)
	}
	var closedAt int64
	var why string
	tu.Must(0, w.Store.DB().QueryRow(`SELECT closed_at, closed_reason FROM break_glass_sessions WHERE id = ?`, b.ID).Scan(&closedAt, &why))
	if why != domain.BreakGlassClosedUnconfirmed || closedAt != b.ConfirmBy.UnixMilli() {
		t.Errorf("closed %d %q, want %d %q", closedAt, why, b.ConfirmBy.UnixMilli(), domain.BreakGlassClosedUnconfirmed)
	}
	for _, scope := range []string{"", w.net.ID} {
		if n := countStr(w.auditActions(scope), domain.ActBreakGlassUnconfirmed); n != 1 {
			t.Errorf("scope %q: unconfirmed events = %d", scope, n)
		}
	}
	notes := notificationBodies(t, w, w.admin, service.NotifBreakGlassClosed)
	if len(notes) != 1 || !strings.Contains(notes[0], "not confirmed by the second operator") {
		t.Errorf("ended notices: %v", notes)
	}
	if n := tu.Must(w.Svc.ExpireBreakGlass(w.Ctx, sys)); n != 0 {
		t.Errorf("job not idempotent: %d", n)
	}

	// Lazy: the next operator call closes it, without the job.
	c, _ := w.openPending(time.Hour)
	w.Clock.Advance(domain.BreakGlassConfirmWindow)
	w.openPending(time.Hour)
	if got := tu.Must(w.Svc.ListBreakGlassOperator(w.Ctx, sys, "demo", service.Page{})); got[1].ID != c.ID || got[1].ClosedReason != domain.BreakGlassClosedUnconfirmed {
		t.Errorf("lazy lapse: %+v", got[1])
	}

	// A session opened before the two-person rule lapses at the next call.
	now := w.Clock.Now().UnixMilli()
	tu.Must(w.Store.DB().Exec(`INSERT INTO break_glass_sessions(id,network_id,operator_label,reason,opened_at,expires_at)
		VALUES ('legacy-2',?,'Olga','old',?,?)`, w.net.ID, now-60000, now+3600000))
	wantCode(t, w.Svc.RequireBreakGlass(w.Ctx, w.net.ID), domain.ErrForbidden)
	tu.Must(w.Svc.ExpireBreakGlass(w.Ctx, sys))
	var legacyWhy string
	tu.Must(0, w.Store.DB().QueryRow(`SELECT closed_reason FROM break_glass_sessions WHERE id = 'legacy-2'`).Scan(&legacyWhy))
	if legacyWhy != domain.BreakGlassClosedUnconfirmed {
		t.Errorf("legacy session closed as %q", legacyWhy)
	}
}

// Decision 21: administrators are told when a session is requested, confirmed and ended.
func TestBreakGlassConfirmNotice(t *testing.T) {
	d := newDC(t)
	b, code := d.openPending(time.Hour)
	for _, admin := range []domain.Actor{d.admin, d.admin2} {
		got := notificationBodies(t, d.world, admin, service.NotifBreakGlassOpened)
		if len(got) != 1 || !strings.Contains(got[0], "gives no access until the second operator confirms") {
			t.Fatalf("requested notice: %v", got)
		}
		if n := len(notificationBodies(t, d.world, admin, service.NotifBreakGlassConfirmed)); n != 0 {
			t.Fatalf("confirmed notice before confirmation: %d", n)
		}
	}
	tu.Must(d.confirm(b.ID, opB, pwB, code))
	for _, admin := range []domain.Actor{d.admin, d.admin2} {
		got := notificationBodies(t, d.world, admin, service.NotifBreakGlassConfirmed)
		if len(got) != 1 || !strings.Contains(got[0], opA) || !strings.Contains(got[0], opB) || !strings.Contains(got[0], "ticket 42: repair") {
			t.Fatalf("confirmed notice: %v", got)
		}
	}
	if got := notificationBodies(t, d.world, d.a, service.NotifBreakGlassConfirmed); len(got) != 0 {
		t.Errorf("a plain member received the confirmed notice: %v", got)
	}
	confirmed := d.auditAfter(d.net.ID, domain.ActBreakGlassConfirmed)
	if len(confirmed) != 1 || confirmed[0]["second_operator"] != opB {
		t.Errorf("confirmed event: %v", confirmed)
	}
}

// Decision 17: the code is shown once and stored only as a session-bound
// hash; no password or code reaches any table (audit, notices included).
func TestBreakGlassSecretsNeverStored(t *testing.T) {
	w := newWorld(t, nil)
	w.withThreeOperators()
	b, code := w.openPending(time.Hour)
	other, otherCode := w.openPending(time.Hour)
	_, _ = w.confirm(b.ID, opB, "Zq81canary-typo", code)
	_, _ = w.confirm(other.ID, opB, pwB, code)
	tu.Must(w.confirm(b.ID, opB, pwB, code))
	_, _ = w.confirm(b.ID, opB, pwB, code)
	noSecretsInDatabase(t, w, "Zq81canary", code, strings.ReplaceAll(code, "-", ""), otherCode, strings.ReplaceAll(otherCode, "-", ""))
}
