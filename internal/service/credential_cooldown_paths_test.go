package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// AUD4-F02: every reviewer decision path refuses a person inside the
// credential-recovery cooldown, and allows the same decision after it ends.
// Each case prepares one open item, recovers the subject's credential with a
// recovery code (an administrator cannot reset a reviewer), then attempts the
// decision at 71h59m (refused) and at 72h (allowed).

// cooldownSubject is the reviewer whose credential is recovered. attempt makes
// one decision as by, the subject signed in again after the recovery.
type cooldownSubject struct {
	login   string
	actor   domain.Actor
	attempt func(by domain.Actor) error
}

type cooldownPath struct {
	name    string
	prepare func(t *testing.T, w *world) cooldownSubject
}

var cooldownPaths = []cooldownPath{
	{"ResolveDispute", func(t *testing.T, w *world) cooldownSubject {
		rev, _ := w.reviewer()
		tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
		d := tu.Must(w.open(w.a, tx.ID))
		return cooldownSubject{"rev@example.org", rev, func(by domain.Actor) error {
			return cooldownDecide(w, by, d.ID)
		}}
	}},
	{"DecideReReview", func(t *testing.T, w *world) cooldownSubject {
		r1, _ := w.reviewer()
		r2, _ := w.reviewerAs("rev2@example.org")
		tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
		d := tu.Must(w.open(w.a, tx.ID))
		tu.Must(w.resolve(r1, d.ID, domain.OutcomeDismissed, 0, "evidence thin"))
		noErr(t, w.rereview(w.a, d.ID, "please look again"))
		return cooldownSubject{"rev2@example.org", r2, func(by domain.Actor) error {
			return w.decideRR(by, d.ID, string(domain.OutcomeUpheld), 0)
		}}
	}},
	{"DecideChallenge", func(t *testing.T, w *world) cooldownSubject {
		rev, _ := w.reviewer()
		tu.Must(w.Svc.DepartMember(w.Ctx, w.admin, w.net.ID, service.DepartInput{MemberID: w.bM.ID,
			ReasonCode: domain.RemovalRuleBreach, Reason: "complaints"}))
		id := tu.Must(w.challenge(w.b, service.ChallengeRemoval, ""))
		return cooldownSubject{"rev@example.org", rev, func(by domain.Actor) error {
			return w.decideChallenge(by, id, service.ChallengeUpheld, "no grounds were recorded")
		}}
	}},
	{"RetryDisputePosting", func(t *testing.T, w *world) cooldownSubject {
		r1, _ := w.reviewer()
		rev2, _ := w.reviewerAs("rev2@example.org")
		c, cM := w.Member2(w.admin, "carol@example.org")
		tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
		d1 := tu.Must(w.open(w.a, tx.ID))
		tu.Must(w.resolve(r1, d1.ID, domain.OutcomeDismissed, 0, "no evidence"))
		w.Trade(w.net.ID, w.b, c, w.bM, cM, 10500) // b over the limit: the reversal waits
		d2 := tu.Must(w.open(w.a, tx.ID))
		if d := tu.Must(w.resolve(r1, d2.ID, domain.OutcomeUpheld, 0, "upheld")); d.Status != domain.DisputePostingPending {
			t.Fatalf("precondition: dispute %s", d.Status)
		}
		lim := int64(1_000_000) // room for the retry, so only the cooldown can refuse it
		tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{MemberID: w.bM.ID, Limit: &lim, Reason: "resolve dispute"}))
		return cooldownSubject{"rev2@example.org", rev2, func(by domain.Actor) error {
			_, err := w.Svc.RetryDisputePosting(w.Ctx, by, w.net.ID, d2.ID)
			return err
		}}
	}},
	{"ResolveActivitySignal", func(t *testing.T, w *world) cooldownSubject {
		rev, _ := w.reviewer()
		for i := 0; i < 4; i++ { // velocity threshold is "more than 3" proposals
			w.proposeSmall(t, w.a, w.bM)
		}
		var id string
		for _, v := range tu.Must(w.Svc.ListActivitySignals(w.Ctx, w.admin, w.net.ID, service.ActivitySignalQuery{})) {
			id = v.ID
		}
		if id == "" {
			t.Fatal("precondition: no activity signal raised")
		}
		return cooldownSubject{"rev@example.org", rev, func(by domain.Actor) error {
			_, err := w.Svc.ResolveActivitySignal(w.Ctx, by, w.net.ID, service.ResolveSignalInput{SignalID: id,
				Outcome: domain.SignalNoAction, Reason: "checked", IdempotencyKey: w.Key()})
			return err
		}}
	}},
}

func TestDisputeCredentialCooldownAcrossDecisionPaths(t *testing.T) {
	for _, p := range cooldownPaths {
		t.Run(p.name, func(t *testing.T) {
			w := newWorld(t, func(pol *domain.Policy) {
				pol.ReReviewWindowDays = 14
				lowSignalThresholds(pol)
			})
			s := p.prepare(t, w)
			codes := codesFor(t, w.Env, s.actor)
			if err := w.Svc.RecoverPassword(w.Ctx, s.login, codes[0], newPW); err != nil {
				t.Fatalf("recovery: %v", err)
			}

			w.Clock.Advance(71*time.Hour + 59*time.Minute)
			by := cooldownLogin(t, w, s.login, newPW)
			if err := s.attempt(by); domain.CodeOf(err) != domain.CodeForbidden {
				t.Fatalf("decision at 71h59m: err = %v, want forbidden", err)
			}

			w.Clock.Advance(time.Minute)
			by = cooldownLogin(t, w, s.login, newPW)
			if err := s.attempt(by); err != nil {
				t.Fatalf("decision at 72h refused: %v", err)
			}
		})
	}
}
