package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// AUD4-F02: a person whose credential was recovered or reset within the
// 72-hour cooldown cannot decide disputes. These helpers sign the person in
// again after each step, since reset sessions are revoked and session
// lifetimes may be shorter than the cooldown.

func cooldownLogin(t *testing.T, w *world, login, password string) domain.Actor {
	t.Helper()
	tok, _, err := w.Svc.Login(w.Ctx, login, password)
	if err != nil {
		t.Fatalf("login %s: %v", login, err)
	}
	return tu.Must(w.Svc.Authenticate(w.Ctx, tok))
}

// cooldownSignInAfterReset signs in with the temporary password, makes the
// forced self-service change, and returns a fresh actor for the new password.
func cooldownSignInAfterReset(t *testing.T, w *world, actor domain.Actor, login, temp string) domain.Actor {
	t.Helper()
	if err := w.Svc.ChangePassword(w.Ctx, actor, temp, newPW); err != nil {
		t.Fatalf("forced change: %v", err)
	}
	return cooldownLogin(t, w, login, newPW)
}

func cooldownOpenDispute(t *testing.T, w *world) string {
	t.Helper()
	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
	return tu.Must(w.open(w.a, tx.ID)).ID
}

// cooldownDecide has by dismiss the dispute, waiving the response period so
// that only the credential-recovery gate can refuse.
func cooldownDecide(w *world, by domain.Actor, disputeID string) error {
	_, err := w.Svc.ResolveDispute(w.Ctx, by, w.net.ID, service.ResolveInput{DisputeID: disputeID,
		Outcome: domain.OutcomeDismissed, Rationale: "no case", WaiveResponse: true,
		WaiveReason: "cooldown test", IdempotencyKey: w.Key()})
	return err
}

// Boundary: refused at 71h59m after the reset, allowed at 72h.
func TestCredentialCooldownBoundary(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 100000 })
	rev0, revM := w.Member(w.admin, w.net, "rev@example.org")
	id := cooldownOpenDispute(t, w)
	temp := tu.Must(w.Svc.AdminResetPassword(w.Ctx, w.admin, w.net.ID, revM.ID, "lost password, verified"))
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	cooldownSignInAfterReset(t, w, rev0, "rev@example.org", temp)

	w.Clock.Advance(71*time.Hour + 59*time.Minute)
	rev := cooldownLogin(t, w, "rev@example.org", newPW)
	if err := cooldownDecide(w, rev, id); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("decision at 71h59m: err = %v, want forbidden", err)
	}
	w.Clock.Advance(time.Minute)
	rev = cooldownLogin(t, w, "rev@example.org", newPW)
	if err := cooldownDecide(w, rev, id); err != nil {
		t.Fatalf("decision at 72h refused: %v", err)
	}
}

// Revoke the reviewer role, reset while it is absent, regrant: still refused.
func TestRevokeResetRegrantCannotDecide(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 100000 })
	rev0, revM := w.Member(w.admin, w.net, "rev@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	id := cooldownOpenDispute(t, w)
	tu.Must(0, w.Svc.RevokeRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	temp := tu.Must(w.Svc.AdminResetPassword(w.Ctx, w.admin, w.net.ID, revM.ID, "lost password, verified"))
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	cooldownSignInAfterReset(t, w, rev0, "rev@example.org", temp)

	w.Clock.Advance(time.Hour)
	rev := cooldownLogin(t, w, "rev@example.org", newPW)
	if err := cooldownDecide(w, rev, id); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("regranted reviewer decided one hour after a reset: err = %v", err)
	}
}

// A recovery-code reset starts the same cooldown.
func TestRecoveryCodeStartsCooldown(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 100000 })
	rev, revM := w.Member(w.admin, w.net, "rev@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	id := cooldownOpenDispute(t, w)
	codes := codesFor(t, w.Env, rev)
	if err := w.Svc.RecoverPassword(w.Ctx, "rev@example.org", codes[0], newPW); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	w.Clock.Advance(time.Hour)
	r := cooldownLogin(t, w, "rev@example.org", newPW)
	if err := cooldownDecide(w, r, id); domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("decision after recovery code: err = %v, want forbidden", err)
	}
}

// An ordinary self-service password change does not start the cooldown.
func TestSelfPasswordChangeDoesNotStartCooldown(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 100000 })
	rev, revM := w.Member(w.admin, w.net, "rev@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, revM.ID, domain.RoleReviewer))
	id := cooldownOpenDispute(t, w)
	if err := w.Svc.ChangePassword(w.Ctx, rev, pw, newPW); err != nil {
		t.Fatalf("self change: %v", err)
	}
	w.Clock.Advance(time.Hour)
	r := cooldownLogin(t, w, "rev@example.org", newPW)
	if err := cooldownDecide(w, r, id); err != nil {
		t.Fatalf("decision after self change refused: %v", err)
	}
}
