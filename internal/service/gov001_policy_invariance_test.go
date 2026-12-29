package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-001 / QA-015: unified creation-time vs action-time policy invariance
// suite covering all four policy-bound invariants:
//  1. Proposal expiry fixed at proposal creation (DOM-030 / DEC-037), while
//     acceptance rechecks current lifecycle/authorization and posting capacity.
//  2. Dispute filing deadline fixed at transaction completion (DOM-017 / DAT-051).
//  3. Dispute response deadline and decision target bound at dispute opening
//     (E10 / DEC-012), consistent across DisputeView and DisputeCounts.
//  4. Historical credit-limit verification replays against the policy version
//     recorded in posting_credit_checks (LED-5), never retroactively
//     invalidated by later credit-limit tightening.
func TestGOV001QA015PolicyInvarianceSuite(t *testing.T) {
	t.Run("proposal_expiry_fixed_at_creation_and_acceptance_rechecks_current_rules", func(t *testing.T) {
		w := newWorld(t, func(p *domain.Policy) {
			p.DefaultCreditLimit = 10000
			p.ProposalExpiryDays = 7
		})
		t0 := w.Clock.Now()

		// P1 created under 7-day expiry.
		p1 := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 1000))
		wantExp1 := t0.Add(7 * day)
		if p1.ExpiresAt == nil || !p1.ExpiresAt.Equal(wantExp1) {
			t.Fatalf("p1 expires_at = %v, want %v", p1.ExpiresAt, wantExp1)
		}

		// Shorten ProposalExpiryDays to 1 day (adverse; use explicit 0-day notice for fixture).
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.ProposalExpiryDays = 1 }, iptr(0), "fixture shorten"))
		t1 := w.Clock.Now()
		p2 := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 1000))
		wantExp2 := t1.Add(1 * day)
		if p2.ExpiresAt == nil || !p2.ExpiresAt.Equal(wantExp2) {
			t.Fatalf("p2 expires_at = %v, want %v", p2.ExpiresAt, wantExp2)
		}

		// Advance 2 days: p2 expires, p1 retains its 7-day expiry and stays proposed.
		w.Clock.Advance(2 * day)
		if n := tu.Must(w.Svc.ExpireProposals(w.Ctx, sysJob, 100)); n != 1 {
			t.Fatalf("ExpireProposals at day 2 = %d, want 1", n)
		}
		if st := tu.Must(w.Svc.GetTransaction(w.Ctx, w.a, w.net.ID, p2.ID)).Tx.Status; st != domain.TxExpired {
			t.Fatalf("p2 status = %s, want expired", st)
		}
		v1 := tu.Must(w.Svc.GetTransaction(w.Ctx, w.a, w.net.ID, p1.ID))
		if v1.Tx.Status != domain.TxProposed || v1.Tx.ExpiresAt == nil || !v1.Tx.ExpiresAt.Equal(wantExp1) {
			t.Fatalf("p1 altered by later shortening: status=%s expires=%v", v1.Tx.Status, v1.Tx.ExpiresAt)
		}

		// Lengthen ProposalExpiryDays to 30 days: p1 is NOT extended past day 7.
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.ProposalExpiryDays = 30 }, nil, ""))
		w.advanceTo(t, wantExp1.Add(time.Second))
		if n := tu.Must(w.Svc.ExpireProposals(w.Ctx, sysJob, 100)); n != 1 {
			t.Fatalf("ExpireProposals past p1 original expiry = %d, want 1", n)
		}
		if st := tu.Must(w.Svc.GetTransaction(w.Ctx, w.a, w.net.ID, p1.ID)).Tx.Status; st != domain.TxExpired {
			t.Fatalf("p1 extended retroactively: status=%s, want expired", st)
		}

		// Action-time recheck (GOV-001): proposal created while active & within
		// limit is refused if payer is suspended before acceptance, and once
		// reinstated is still refused if limit tightened below amount.
		p3 := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 4000))
		tu.Must(w.Svc.UpdateMemberStatus(w.Ctx, w.admin, w.net.ID, service.MembershipUpdate{
			MemberID: w.aM.ID, Reason: "temporary hold",
		}, domain.MemberSuspended))
		if _, err := w.Svc.AcceptTransaction(w.Ctx, w.b, w.net.ID, service.TxRef{TxID: p3.ID, IdempotencyKey: w.Key()}); err == nil {
			t.Fatal("acceptance succeeded while payer was suspended")
		}
		tu.Must(w.Svc.UpdateMemberStatus(w.Ctx, w.admin, w.net.ID, service.MembershipUpdate{
			MemberID: w.aM.ID, Reason: "hold lifted",
		}, domain.MemberActive))
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 1000 }, iptr(0), "fixture tighten"))
		if _, err := w.Svc.AcceptTransaction(w.Ctx, w.b, w.net.ID, service.TxRef{TxID: p3.ID, IdempotencyKey: w.Key()}); !errors.Is(err, domain.ErrInsufficientCredit) {
			t.Fatalf("acceptance did not recheck tightened limit: err=%v", err)
		}
	})

	t.Run("dispute_filing_deadline_fixed_at_completion", func(t *testing.T) {
		w := newWorld(t, func(p *domain.Policy) {
			p.DefaultCreditLimit = 10000
			p.DisputeWindowDays = 10
		})
		tComp1 := w.Clock.Now()
		tx1 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 500)
		v1 := tu.Must(w.Svc.GetTransaction(w.Ctx, w.a, w.net.ID, tx1.ID))
		if v1.Tx.DisputeDeadlineAt == nil || !v1.Tx.DisputeDeadlineAt.Equal(tComp1.Add(10*day)) {
			t.Fatalf("tx1 dispute deadline = %v, want %v", v1.Tx.DisputeDeadlineAt, tComp1.Add(10*day))
		}
		polV1 := v1.Tx.DisputePolicyVersion

		// Shorten DisputeWindowDays to 2 days immediately.
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.DisputeWindowDays = 2 }, iptr(0), "fixture shorten dispute window"))
		tComp2 := w.Clock.Now()
		tx2 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 500)
		v2 := tu.Must(w.Svc.GetTransaction(w.Ctx, w.a, w.net.ID, tx2.ID))
		if v2.Tx.DisputeDeadlineAt == nil || !v2.Tx.DisputeDeadlineAt.Equal(tComp2.Add(2*day)) {
			t.Fatalf("tx2 dispute deadline = %v, want %v", v2.Tx.DisputeDeadlineAt, tComp2.Add(2*day))
		}
		if v2.Tx.DisputePolicyVersion <= polV1 {
			t.Fatalf("tx2 policy version %d did not advance past %d", v2.Tx.DisputePolicyVersion, polV1)
		}

		// Lengthen DisputeWindowDays to 60 days; advance 5 days.
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.DisputeWindowDays = 60 }, nil, ""))
		w.Clock.Advance(5 * day)

		// tx1 (10-day window stored at completion) can STILL be disputed at day 5.
		if _, err := w.open(w.a, tx1.ID); err != nil {
			t.Fatalf("tx1 dispute refused within its stored 10-day window: %v", err)
		}
		// tx2 (2-day window stored at completion) CANNOT be reopened by the later 60-day lengthening.
		if _, err := w.open(w.a, tx2.ID); !errors.Is(err, domain.ErrInvalidState) {
			t.Fatalf("tx2 dispute past stored 2-day window: err=%v, want invalid state", err)
		}
	})

	t.Run("dispute_response_and_decision_target_bound_at_opening", func(t *testing.T) {
		w := newWorld(t, func(p *domain.Policy) {
			p.DefaultCreditLimit = 10000
			p.ResponsePeriodDays = 7
			p.ReReviewWindowDays = 14
		})
		rev, _ := w.reviewerAs("rev-gov001@example.org")

		tx1 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 600)
		d1 := tu.Must(w.open(w.a, tx1.ID))
		open1 := d1.OpenedAt
		wantResp1 := open1.Add(7 * day)
		wantTarget1 := wantResp1.Add(time.Duration(domain.DecisionTargetDays) * day)

		// Shorten ResponsePeriodDays to 1 day and ReReviewWindowDays to 2 days.
		w.Clock.Advance(time.Hour)
		tu.Must(w.setPolicy(func(p *domain.Policy) {
			p.ResponsePeriodDays = 1
			p.ReReviewWindowDays = 2
		}, iptr(0), "fixture shorten response"))

		tx2 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 600)
		d2 := tu.Must(w.open(w.a, tx2.ID))
		open2 := d2.OpenedAt
		wantResp2 := open2.Add(1 * day)
		wantTarget2 := wantResp2.Add(time.Duration(domain.DecisionTargetDays) * day)

		// Advance 3 days: d1 is still inside its 7-day response window; d2 is past its 1-day response deadline.
		w.Clock.Advance(3 * day)
		dv1 := tu.Must(w.Svc.GetDispute(w.Ctx, w.admin, w.net.ID, d1.ID))
		dv2 := tu.Must(w.Svc.GetDispute(w.Ctx, w.admin, w.net.ID, d2.ID))
		if !dv1.Deadlines.ResponseDeadline.Equal(wantResp1) || !dv1.Deadlines.DecisionTarget.Equal(wantTarget1) || dv1.Deadlines.ResponseOverdue {
			t.Fatalf("d1 deadlines shifted after policy change: %+v (want resp=%v target=%v)", dv1.Deadlines, wantResp1, wantTarget1)
		}
		if !dv2.Deadlines.ResponseDeadline.Equal(wantResp2) || !dv2.Deadlines.DecisionTarget.Equal(wantTarget2) || !dv2.Deadlines.ResponseOverdue {
			t.Fatalf("d2 deadlines wrong: %+v (want resp=%v target=%v overdue=true)", dv2.Deadlines, wantResp2, wantTarget2)
		}

		// E10 AdminDisputeSummary aggregate agrees: exactly 1 open dispute (d2) is past response deadline.
		sum := tu.Must(w.Svc.AdminDisputeSummary(w.Ctx, w.admin, w.net.ID))
		if sum.ResponseOverdue != 1 || sum.DecisionOverdue != 0 {
			t.Fatalf("AdminDisputeSummary at day 3 = %+v, want ResponseOverdue=1 DecisionOverdue=0", sum)
		}
		// Enforcement agrees: d1 cannot be decided yet without response/waiver, while d2 can.
		if _, err := w.resolve(rev, d1.ID, domain.OutcomeDismissed, 0, "too early"); err == nil {
			t.Fatal("d1 decided before its bound 7-day response deadline")
		}
		if _, err := w.resolve(rev, d2.ID, domain.OutcomeDismissed, 0, "response period elapsed"); err != nil {
			t.Fatalf("d2 refused after its bound 1-day response deadline: %v", err)
		}
	})

	t.Run("historical_credit_limit_verification_replays_against_recorded_policy_version", func(t *testing.T) {
		w := newWorld(t, func(p *domain.Policy) {
			p.DefaultCreditLimit = 10000
		})
		v1 := w.net.PolicyVersion

		// Post two trades under policy v1 taking Alice to -9000 (within 10000 limit).
		tx1 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 5000)
		tx2 := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 4000)

		// Tighten default credit limit twice: 10000 -> 500 -> 0.
		w.Clock.Advance(time.Hour)
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 500 }, iptr(0), "tighten v2"))
		w.Clock.Advance(time.Hour)
		tu.Must(w.setPolicy(func(p *domain.Policy) { p.DefaultCreditLimit = 0 }, iptr(0), "tighten v3"))

		// Verify posting_credit_checks recorded policy v1 and effective limit 10000 for both historical debits.
		for _, txID := range []string{tx1.ID, tx2.ID} {
			var pver int
			var effLim int64
			if err := w.Store.DB().QueryRow(
				`SELECT w.policy_version, w.effective_limit
				 FROM posting_credit_checks w JOIN entries e ON e.id = w.entry_id
				 WHERE e.tx_id = ?`, txID).Scan(&pver, &effLim); err != nil {
				t.Fatalf("query posting_credit_checks for %s: %v", txID, err)
			}
			if pver != v1 || effLim != 10000 {
				t.Fatalf("tx %s witness = (policy_version=%d, effective_limit=%d), want (%d, 10000)", txID, pver, effLim, v1)
			}
		}

		// VerifyLedger replays against recorded policy_version and passes cleanly
		// despite current balance (-9000) exceeding current default limit (0).
		rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID))
		if !rep.OK || rep.HistoricalLimits == nil || rep.HistoricalLimits.Status != "complete" || rep.HistoricalLimits.CheckedDebits != 2 {
			t.Fatalf("VerifyLedger retroactively invalidated historical debits: %+v", rep)
		}

		// Negative control: a new debit by Alice under current limit 0 is refused.
		if _, err := w.propose(w.a, w.bM, service.ProposerPays, 1); !errors.Is(err, domain.ErrInsufficientCredit) {
			t.Fatalf("new debit under tightened limit 0: err=%v, want insufficient available credit", err)
		}
		// Positive control: Bob paying Alice (reducing Alice's debt) is allowed and verified cleanly.
		w.Trade(w.net.ID, w.b, w.a, w.bM, w.aM, 500)
		rep2 := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID))
		if !rep2.OK || rep2.HistoricalLimits == nil || rep2.HistoricalLimits.CheckedDebits != 3 {
			t.Fatalf("VerifyLedger after debt-reducing trade failed: %+v", rep2)
		}
	})
}
