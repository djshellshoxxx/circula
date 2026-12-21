package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// AUD4-F02, second layer: a person whose credential was reset by a network
// administrator who is a party to a case may never decide that case, however
// long after the reset. The administrator here is a party to every case built
// below (the payer of the disputed trade, the involved member of the removal,
// the proposer behind the signal), then resets a plain member who is later
// granted the reviewer role.

// partyResetPrepare opens the case with the administrator as a party. It
// creates the subject member (login) as a plain member, which the administrator
// may reset, and returns the subject's first actor, the member, and the
// decision the subject will attempt after the reset.
type partyResetPrepare func(t *testing.T, w *world, login string) (domain.Actor, *domain.Member, func(by domain.Actor) error)

var partyResetCases = []struct {
	name    string
	prepare partyResetPrepare
}{
	{"ResolveDispute", func(t *testing.T, w *world, login string) (domain.Actor, *domain.Member, func(domain.Actor) error) {
		subj, subjM := w.Member(w.admin, w.net, login)
		tx := w.Trade(w.net.ID, w.admin, w.b, w.adminM, w.bM, 1000)
		d := tu.Must(w.open(w.b, tx.ID))
		return subj, subjM, func(by domain.Actor) error { return cooldownDecide(w, by, d.ID) }
	}},
	{"DecideReReview", func(t *testing.T, w *world, login string) (domain.Actor, *domain.Member, func(domain.Actor) error) {
		r1, _ := w.reviewer()
		subj, subjM := w.Member(w.admin, w.net, login)
		tx := w.Trade(w.net.ID, w.admin, w.b, w.adminM, w.bM, 1000)
		d := tu.Must(w.open(w.b, tx.ID))
		tu.Must(w.resolve(r1, d.ID, domain.OutcomeDismissed, 0, "evidence thin"))
		noErr(t, w.rereview(w.b, d.ID, "please look again"))
		return subj, subjM, func(by domain.Actor) error { return w.decideRR(by, d.ID, string(domain.OutcomeUpheld), 0) }
	}},
	{"DecideChallenge", func(t *testing.T, w *world, login string) (domain.Actor, *domain.Member, func(domain.Actor) error) {
		subj, subjM := w.Member(w.admin, w.net, login)
		// The administrator took the removal decision, so the administrator is
		// the involved member of the challenge.
		tu.Must(w.Svc.DepartMember(w.Ctx, w.admin, w.net.ID, service.DepartInput{MemberID: w.bM.ID,
			ReasonCode: domain.RemovalRuleBreach, Reason: "complaints"}))
		id := tu.Must(w.challenge(w.b, service.ChallengeRemoval, ""))
		return subj, subjM, func(by domain.Actor) error {
			return w.decideChallenge(by, id, service.ChallengeUpheld, "no grounds were recorded")
		}
	}},
	{"ResolveActivitySignal", func(t *testing.T, w *world, login string) (domain.Actor, *domain.Member, func(domain.Actor) error) {
		subj, subjM := w.Member(w.admin, w.net, login)
		for i := 0; i < 4; i++ { // velocity threshold is "more than 3" proposals by the administrator
			w.proposeSmall(t, w.admin, w.bM)
		}
		// Signals that concern the reader are left out of their own list, so
		// the signal on the administrator is read through an independent reviewer.
		watcher, _ := w.reviewer()
		var id string
		for _, v := range tu.Must(w.Svc.ListActivitySignals(w.Ctx, watcher, w.net.ID, service.ActivitySignalQuery{})) {
			if v.MemberID == w.adminM.ID || v.OtherMemberID == w.adminM.ID {
				id = v.ID
			}
		}
		if id == "" {
			t.Fatal("precondition: no activity signal raised")
		}
		return subj, subjM, func(by domain.Actor) error {
			_, err := w.Svc.ResolveActivitySignal(w.Ctx, by, w.net.ID, service.ResolveSignalInput{SignalID: id,
				Outcome: domain.SignalNoAction, Reason: "checked", IdempotencyKey: w.Key()})
			return err
		}
	}},
}

// resetAndRegrant has the administrator reset the subject (a plain member,
// the only shape a reset allows), grants the reviewer role back, and signs the
// subject in with the new password.
func resetAndRegrant(t *testing.T, w *world, subj domain.Actor, subjM *domain.Member, login string) {
	t.Helper()
	temp := tu.Must(w.Svc.AdminResetPassword(w.Ctx, w.admin, w.net.ID, subjM.ID, "lost password, verified"))
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, subjM.ID, domain.RoleReviewer))
	cooldownSignInAfterReset(t, w, subj, login, temp)
}

// Revoke-reset-regrant: decided 72 hours after the reset by the victim of a
// party administrator, still refused on the administrator's case.
func TestPartyResetterBlocksDecisionAfterCooldown(t *testing.T) {
	for _, c := range partyResetCases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, func(pol *domain.Policy) {
				pol.DefaultCreditLimit = 100000
				pol.ReReviewWindowDays = 14
				lowSignalThresholds(pol)
			})
			const login = "subject@example.org"
			subj, subjM, attempt := c.prepare(t, w, login)
			resetAndRegrant(t, w, subj, subjM, login)

			w.Clock.Advance(72*time.Hour + time.Minute)
			by := cooldownLogin(t, w, login, newPW)
			if err := attempt(by); domain.CodeOf(err) != domain.CodeForbidden {
				t.Fatalf("decision after 72h by the victim of a party administrator: err = %v, want forbidden", err)
			}
		})
	}
}

// The same reviewer decides a case in which the resetting administrator is not
// a party: the second layer does not refuse it.
func TestResetterNotPartyDoesNotBlockDecision(t *testing.T) {
	w := newWorld(t, func(pol *domain.Policy) { pol.DefaultCreditLimit = 100000 })
	const login = "subject@example.org"
	subj, subjM := w.Member(w.admin, w.net, login)
	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000) // the administrator is not a party
	d := tu.Must(w.open(w.a, tx.ID))
	resetAndRegrant(t, w, subj, subjM, login)

	w.Clock.Advance(72*time.Hour + time.Minute)
	by := cooldownLogin(t, w, login, newPW)
	if err := cooldownDecide(w, by, d.ID); err != nil {
		t.Fatalf("decision on a case without the resetting administrator refused: %v", err)
	}
}

// An operator reset and a recovery-code reset record no performer, so they
// create no party link: the reviewer decides a case involving the administrator
// after the cooldown.
func TestOperatorAndRecoveryResetCreateNoPartyLink(t *testing.T) {
	cases := map[string]func(t *testing.T, w *world, login string, subj domain.Actor) string{
		"operator": func(t *testing.T, w *world, login string, _ domain.Actor) string {
			return tu.Must(w.Svc.OperatorResetPassword(w.Ctx, sys, login, "lost password, verified"))
		},
		"recovery code": func(t *testing.T, w *world, login string, subj domain.Actor) string {
			codes := codesFor(t, w.Env, subj)
			if err := w.Svc.RecoverPassword(w.Ctx, login, codes[0], newPW); err != nil {
				t.Fatalf("recovery: %v", err)
			}
			return ""
		},
	}
	for name, reset := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, func(pol *domain.Policy) { pol.DefaultCreditLimit = 100000 })
			const login = "rev@example.org"
			subj, subjM := w.Member(w.admin, w.net, login)
			tx := w.Trade(w.net.ID, w.admin, w.b, w.adminM, w.bM, 1000) // the administrator is a party
			d := tu.Must(w.open(w.b, tx.ID))
			temp := reset(t, w, login, subj)
			tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, subjM.ID, domain.RoleReviewer))
			if temp != "" {
				cooldownSignInAfterReset(t, w, subj, login, temp)
			}

			w.Clock.Advance(72*time.Hour + time.Minute)
			by := cooldownLogin(t, w, login, newPW)
			if err := cooldownDecide(w, by, d.ID); err != nil {
				t.Fatalf("%s reset created a party link: decision refused: %v", name, err)
			}
		})
	}
}
