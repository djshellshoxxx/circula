package service_test

import (
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

const zqNewPW = "Zq81canary new passphrase"

func mintTokens(t *testing.T, e *tu.Env, actor domain.Actor, n int) []string {
	t.Helper()
	var out []string
	for i := 0; i < n; i++ {
		raw, _ := tu.Must2(e.Svc.CreateAPIToken(e.Ctx, actor, service.TokenInput{
			Name: "t" + string(rune('a'+i)), Scopes: []domain.Scope{domain.ScopeRead}}))
		out = append(out, raw)
	}
	return out
}

func passwordAudit(t *testing.T, e *tu.Env) []*domain.AuditEvent {
	t.Helper()
	var ev []*domain.AuditEvent
	if err := e.Store.View(e.Ctx, func(tx store.Tx) error {
		var err error
		ev, err = tx.ListAudit("", store.AuditFilter{Action: domain.ActPasswordChanged, Limit: 50})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return ev
}

// API-067a: the default password change revokes every API token of the person,
// in the same unit of work, and reports the count. Other people's tokens stay.
func TestChangePasswordRevokesTokensByDefault(t *testing.T) {
	e := tu.NewEnv(t)
	ana := e.Person("ana@example.org")
	bob := e.Person("bob@example.org")
	toks := mintTokens(t, e, ana, 2)
	bobTok := mintTokens(t, e, bob, 1)[0]
	sess, _, _ := e.Svc.Login(e.Ctx, "ana@example.org", pw)
	actor := tu.Must(e.Svc.Authenticate(e.Ctx, sess))

	res, err := e.Svc.ChangePasswordWith(e.Ctx, actor, service.PasswordChange{Current: pw, New: zqNewPW})
	if err != nil || res.TokensRevoked != 2 {
		t.Fatalf("revoked = %d, err = %v", res.TokensRevoked, err)
	}
	for _, tok := range toks {
		if _, err := e.Svc.AuthenticateToken(e.Ctx, tok); err == nil {
			t.Error("API token survived a default password change")
		}
	}
	tu.Must(e.Svc.AuthenticateToken(e.Ctx, bobTok))
	if _, err := e.Svc.Authenticate(e.Ctx, sess); err == nil {
		t.Error("session survived a password change")
	}
}

// The four-argument ChangePassword is the default policy: tokens are revoked.
func TestChangePasswordWrapperRevokesTokens(t *testing.T) {
	e := tu.NewEnv(t)
	ana := e.Person("ana@example.org")
	tok := mintTokens(t, e, ana, 1)[0]
	tu.Must(0, e.Svc.ChangePassword(e.Ctx, ana, pw, zqNewPW))
	if _, err := e.Svc.AuthenticateToken(e.Ctx, tok); err == nil {
		t.Error("token survived ChangePassword")
	}
}

// API-067a: KeepTokens leaves tokens valid; sessions are still revoked.
func TestChangePasswordKeepTokens(t *testing.T) {
	e := tu.NewEnv(t)
	ana := e.Person("ana@example.org")
	toks := mintTokens(t, e, ana, 2)
	sessA, _, _ := e.Svc.Login(e.Ctx, "ana@example.org", pw)
	sessB, _, _ := e.Svc.Login(e.Ctx, "ana@example.org", pw)
	actor := tu.Must(e.Svc.Authenticate(e.Ctx, sessA))

	res, err := e.Svc.ChangePasswordWith(e.Ctx, actor, service.PasswordChange{Current: pw, New: zqNewPW, KeepTokens: true})
	if err != nil || res.TokensRevoked != 0 {
		t.Fatalf("revoked = %d, err = %v", res.TokensRevoked, err)
	}
	for _, tok := range toks {
		tu.Must(e.Svc.AuthenticateToken(e.Ctx, tok))
	}
	for _, s := range []string{sessA, sessB} {
		if _, err := e.Svc.Authenticate(e.Ctx, s); err == nil {
			t.Error("session survived a password change that kept tokens")
		}
	}
}

// A wrong current password, or a weak new one, revokes nothing.
func TestChangePasswordFailureRevokesNothing(t *testing.T) {
	e := tu.NewEnv(t)
	ana := e.Person("ana@example.org")
	tok := mintTokens(t, e, ana, 1)[0]
	sess, _, _ := e.Svc.Login(e.Ctx, "ana@example.org", pw)
	actor := tu.Must(e.Svc.Authenticate(e.Ctx, sess))

	res, err := e.Svc.ChangePasswordWith(e.Ctx, actor, service.PasswordChange{Current: "Zq81canary wrong", New: zqNewPW})
	wantCode(t, err, domain.ErrUnauthenticated)
	if res.TokensRevoked != 0 {
		t.Errorf("count = %d after a failed proof", res.TokensRevoked)
	}
	_, err = e.Svc.ChangePasswordWith(e.Ctx, actor, service.PasswordChange{Current: pw, New: "short"})
	wantCode(t, err, domain.ErrValidation)
	tu.Must(e.Svc.AuthenticateToken(e.Ctx, tok))
	tu.Must(e.Svc.Authenticate(e.Ctx, sess))
	if n := len(passwordAudit(t, e)); n != 0 {
		t.Errorf("%d password-changed audit events after failures", n)
	}
}

// The audit event records the count and the choice, never token material.
func TestChangePasswordAuditRecordsTokenCount(t *testing.T) {
	e := tu.NewEnv(t)
	ana := e.Person("ana@example.org")
	toks := mintTokens(t, e, ana, 3)
	tu.Must(e.Svc.ChangePasswordWith(e.Ctx, ana, service.PasswordChange{Current: pw, New: zqNewPW}))
	ev := passwordAudit(t, e)
	if len(ev) != 1 {
		t.Fatalf("events = %d", len(ev))
	}
	if got := ev[0].SummaryAfter; got != `{"tokens_kept":false,"tokens_revoked":3}` {
		t.Errorf("summary = %s", got)
	}
	for _, tok := range toks {
		if strings.Contains(ev[0].SummaryAfter, tok) || strings.Contains(ev[0].SummaryBefore, tok) {
			t.Error("audit event carries a token value")
		}
	}

	e2 := tu.NewEnv(t)
	bea := e2.Person("bea@example.org")
	mintTokens(t, e2, bea, 1)
	tu.Must(e2.Svc.ChangePasswordWith(e2.Ctx, bea, service.PasswordChange{Current: pw, New: zqNewPW, KeepTokens: true}))
	ev = passwordAudit(t, e2)
	if len(ev) != 1 || ev[0].SummaryAfter != `{"tokens_kept":true,"tokens_revoked":0}` {
		t.Errorf("kept summary = %+v", ev)
	}
}

// SEC-008: the forced change still works with a stale must-change actor, and
// revokes tokens by default.
func TestChangePasswordForcedChangeRevokesTokens(t *testing.T) {
	e := tu.NewEnv(t)
	ana := e.Person("ana@example.org")
	tok := mintTokens(t, e, ana, 1)[0]
	if err := e.Store.Update(e.Ctx, func(tx store.Tx) error { return tx.SetMustChangePassword(ana.PersonID, true) }); err != nil {
		t.Fatal(err)
	}
	forced := ana
	forced.MustChangePassword = true
	res, err := e.Svc.ChangePasswordWith(e.Ctx, forced, service.PasswordChange{Current: pw, New: zqNewPW})
	if err != nil || res.TokensRevoked != 1 {
		t.Fatalf("revoked = %d, err = %v", res.TokensRevoked, err)
	}
	if _, err := e.Svc.AuthenticateToken(e.Ctx, tok); err == nil {
		t.Error("token survived the forced change")
	}
	sess, _, err := e.Svc.Login(e.Ctx, "ana@example.org", zqNewPW)
	if err != nil {
		t.Fatal(err)
	}
	if a := tu.Must(e.Svc.Authenticate(e.Ctx, sess)); a.MustChangePassword {
		t.Error("must-change flag still set")
	}
}
