package service_test

import (
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// sec019Leaks reports the names of canaries that appear in corpus, raw or hex
// or base64 encoded (a leak may take any of those forms).
func sec019Leaks(corpus string, canaries map[string]string) []string {
	var found []string
	for name, v := range canaries {
		forms := []string{v, hex.EncodeToString([]byte(v)), strings.ToUpper(hex.EncodeToString([]byte(v))),
			base64.StdEncoding.EncodeToString([]byte(v)), base64.RawURLEncoding.EncodeToString([]byte(v))}
		for _, f := range forms {
			if strings.Contains(corpus, f) {
				found = append(found, name)
				break
			}
		}
	}
	sort.Strings(found)
	return found
}

// sec019Dump renders every column of every row of table as text.
func sec019Dump(t *testing.T, db *sql.DB, table string) (string, int) {
	t.Helper()
	rows, err := db.Query("SELECT * FROM " + table)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	var b strings.Builder
	n := 0
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		for i, v := range vals {
			if bs, ok := v.([]byte); ok {
				v = string(bs)
			}
			fmt.Fprintf(&b, "%s=%v\x00", cols[i], v)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return b.String(), n
}

// SEC-019: seeded canaries (password, token, recovery code) planted through the
// real service flows do not appear in audit event storage (raw rows of
// audit_events) or in any audit view: the administrator read, the member's own
// read, another member's read, and the audit, full and mine exports in CSV and
// JSON. Besides registration passwords the flow plants a changed password, a
// wrong-password attempt, a session token, an API token, the MFA secret and two
// generations of recovery codes.
func TestSEC019AuditStorageAndViewsHoldNoSecrets(t *testing.T) {
	w := newWorld(t, nil)
	const (
		login = "member-x19@example.org"
		pwReg = "Zq81canary-sec019-register-pw-0001"
		pwNew = "Zq81canary-sec019-changed-pw-0002"
		pwBad = "Zq81canary-sec019-wrong-pw-0003"
	)
	p := tu.Must(w.Svc.RegisterPerson(w.Ctx, service.RegisterInput{Login: login, Password: pwReg}))
	actor := domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	inv, _, err := w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{})
	if err != nil {
		t.Fatal(err)
	}
	canaryM := tu.Must(w.Svc.RedeemInvitation(w.Ctx, actor, inv, "Canary Member"))

	if _, _, err := w.Svc.Login(w.Ctx, login, pwBad); err == nil {
		t.Fatal("wrong password accepted")
	}
	tu.Must(0, w.Svc.ChangePassword(w.Ctx, actor, pwReg, pwNew))
	sessionTok, _, err := w.Svc.Login(w.Ctx, login, pwNew)
	if err != nil {
		t.Fatalf("sign-in with the changed password: %v", err)
	}
	apiTok, _, err := w.Svc.CreateAPIToken(w.Ctx, actor, service.TokenInput{Name: "canary token", Scopes: []domain.Scope{domain.ScopeRead}})
	if err != nil {
		t.Fatal(err)
	}
	enr := tu.Must(w.Svc.BeginMFAEnrolment(w.Ctx, actor, pwNew))
	codes1 := tu.Must(w.Svc.ConfirmMFAEnrolment(w.Ctx, actor, pwNew, totpAt(t, enr.Secret, w.Clock.Now())))
	w.Clock.Advance(2 * time.Minute)
	codes2 := tu.Must(w.Svc.RegenerateRecoveryCodes(w.Ctx, actor, totpAt(t, enr.Secret, w.Clock.Now())))
	// The canary member also trades, so audit events carry them as actor.
	tx := tu.Must(w.propose(actor, w.bM, service.ProposerPays, 500))
	tu.Must(w.accept(w.b, tx.ID))

	canaries := map[string]string{"password-registered": pwReg, "password-changed": pwNew, "password-wrong": pwBad,
		"session-token": sessionTok, "api-token": apiTok, "mfa-secret": enr.Secret}
	if len(codes1) == 0 || len(codes2) == 0 {
		t.Fatalf("no recovery codes issued: %d, %d", len(codes1), len(codes2))
	}
	for i, c := range append(append([]string{}, codes1...), codes2...) {
		canaries[fmt.Sprintf("recovery-code-%d", i)] = c
	}
	for name, v := range canaries {
		if len(v) < 8 {
			t.Fatalf("canary %s is %q: too short to scan for", name, v)
		}
	}
	// The scanner itself must see a planted value in every encoding it claims to cover.
	for name, v := range canaries {
		for _, enc := range []string{v, hex.EncodeToString([]byte(v)), base64.StdEncoding.EncodeToString([]byte(v))} {
			if got := sec019Leaks("x"+enc+"y", map[string]string{name: v}); len(got) != 1 {
				t.Fatalf("scanner missed %s in %q", name, enc)
			}
		}
	}

	check := func(what, corpus string) {
		t.Helper()
		if got := sec019Leaks(corpus, canaries); len(got) != 0 {
			t.Errorf("%s holds seeded canaries: %v", what, got)
		}
	}

	// 1. Audit storage: every column of every audit row, all networks.
	dump, n := sec019Dump(t, w.Store.DB(), "audit_events")
	if n < 10 {
		t.Fatalf("only %d audit rows: the scenario did not run through the audited flows", n)
	}
	check("audit_events rows", dump)

	// 2. Audit views: administrator, the canary member (own events) and another member.
	views := map[string]domain.Actor{"admin": w.admin, "canary-member": actor, "other-member": w.b}
	for who, a := range views {
		evs := tu.Must(w.Svc.ListAudit(w.Ctx, a, w.net.ID, service.AuditQuery{Limit: 500}))
		if len(evs) == 0 {
			t.Fatalf("%s sees no audit events", who)
		}
		var b strings.Builder
		for _, e := range evs {
			js, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			b.Write(js)
			fmt.Fprintf(&b, "\n%+v\n", *e)
		}
		check("audit view of "+who, b.String())
	}
	_ = canaryM

	// 3. Exports: audit, full and mine, in both formats.
	type exp struct {
		by    domain.Actor
		scope service.ExportScope
	}
	for _, format := range []service.ExportFormat{service.FormatCSV, service.FormatJSON} {
		for _, e := range []exp{{w.admin, service.ExportAudit}, {w.admin, service.ExportFull}, {actor, service.ExportMine}} {
			sink := &service.MemSink{}
			man := tu.Must(w.Svc.Export(w.Ctx, e.by, w.net.ID, e.scope, format, sink))
			var b strings.Builder
			rows := 0
			for _, f := range man.Files {
				b.Write(sink.Bytes(f.Name))
				rows += int(f.Rows)
			}
			b.Write(sink.Bytes("manifest.json"))
			if rows == 0 {
				t.Fatalf("%s/%s export is empty", e.scope, format)
			}
			check(fmt.Sprintf("export %s/%s", e.scope, format), b.String())
		}
	}
}
