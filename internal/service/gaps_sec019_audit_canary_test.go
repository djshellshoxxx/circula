package service_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// SEC-019: seeded canaries (password, token, recovery code) sent through
// sign-up, sign-in, password change, token creation and MFA recovery codes
// must not appear anywhere in audit storage or in any audit view.
func TestSEC019AuditCanaryScan(t *testing.T) {
	const (
		signupPW = "Zq81canary-signup-passphrase"
		wrongPW  = "Zq81canary-wrong-passphrase"
		newPW    = "Zq81canary-changed-passphrase"
		tokName  = "Zq81canary-token-name"
	)
	w := newWorld(t, nil)
	canaries := []string{signupPW, wrongPW, newPW}

	// Sign-up and sign-in (one refused, one accepted), then join the network
	// so the person's own events appear in network views.
	tu.Must(w.Svc.RegisterPerson(w.Ctx, service.RegisterInput{Login: "cara@example.org", Password: signupPW}))
	if _, _, err := w.Svc.Login(w.Ctx, "cara@example.org", wrongPW); err == nil {
		t.Fatal("wrong password accepted")
	}
	sess, _, err := w.Svc.Login(w.Ctx, "cara@example.org", signupPW)
	if err != nil {
		t.Fatal(err)
	}
	cara := tu.Must(w.Svc.Authenticate(w.Ctx, sess))
	inv, _ := tu.Must2(w.Svc.CreateInvitation(w.Ctx, w.admin, w.net.ID, service.InviteInput{}))
	tu.Must(w.Svc.RedeemInvitation(w.Ctx, cara, inv, "cara@example.org"))

	// Token creation: the raw bearer value is the secret.
	raw, _ := tu.Must2(w.Svc.CreateAPIToken(w.Ctx, cara, service.TokenInput{Name: tokName, Scopes: []domain.Scope{domain.ScopeRead}}))
	canaries = append(canaries, raw)

	// MFA enrolment with recovery codes, then a regenerated batch.
	en := tu.Must(w.Svc.BeginMFAEnrolment(w.Ctx, cara, signupPW))
	canaries = append(canaries, en.Secret)
	codes := tu.Must(w.Svc.ConfirmMFAEnrolment(w.Ctx, cara, signupPW, totpAt(t, en.Secret, now(w.Env))))
	more := tu.Must(w.Svc.GenerateRecoveryCodes(w.Ctx, cara, signupPW))
	if len(codes) == 0 || len(more) == 0 {
		t.Fatal("no recovery codes were issued; the scan would prove nothing")
	}
	for _, c := range append(append([]string{}, codes...), more...) {
		canaries = append(canaries, c, strings.ReplaceAll(c, "-", ""))
	}

	// Password change last.
	tu.Must(w.Svc.ChangePasswordWith(w.Ctx, cara, service.PasswordChange{Current: signupPW, New: newPW}))

	// Storage: every column of every audit row.
	rows, err := w.Store.DB().Query(`SELECT id, network_id, actor_type, actor_id, action, target_type, target_id,
		request_id, idem_ref, summary_before, summary_after, reason, prev_hash, hash FROM audit_events`)
	if err != nil {
		t.Fatal(err)
	}
	var stored []string
	for rows.Next() {
		cols := make([]string, 14)
		ptrs := make([]any, 14)
		for i := range cols {
			ptrs[i] = &cols[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, strings.Join(cols, "\x1f"))
	}
	_ = rows.Close()
	if len(stored) < 5 {
		t.Fatalf("only %d audit rows; the scan would prove little", len(stored))
	}
	scan := func(where, text string) {
		t.Helper()
		for _, c := range canaries {
			if c != "" && strings.Contains(text, c) {
				t.Errorf("%s contains canary %q", where, c)
			}
		}
	}
	scan("audit storage", strings.Join(stored, "\n"))

	// Views: administrator, member (the seeded person's own view too) and
	// reviewer reads, and the audit export package.
	reviewer, _ := w.reviewer()
	views := map[string]domain.Actor{"admin": w.admin, "member": w.a, "seeded member": cara, "reviewer": reviewer}
	for name, who := range views {
		evs, err := w.Svc.ListAudit(w.Ctx, who, w.net.ID, service.AuditQuery{Limit: 500})
		if err != nil {
			t.Fatalf("%s view: %v", name, err)
		}
		scan(name+" audit view", fmt.Sprintf("%+v", evs))
	}
	sink := &service.MemSink{}
	if _, err := w.Svc.Export(w.Ctx, w.admin, w.net.ID, service.ExportAudit, service.FormatJSON, sink); err != nil {
		t.Fatal(err)
	}
	for _, n := range sink.Names() {
		scan("audit export "+n, string(sink.Bytes(n)))
	}
}
