package service_test

// QA-016, QA-022, GOV-018, PER-002: governance, dual-control, credit-limit
// notice, write-off visibility, and reviewer conflict-of-interest regressions.

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

func auditEventCount(t *testing.T, w *world) int {
	t.Helper()
	var n int
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM audit_events WHERE network_id = ?`, w.net.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func ledgerEntryCount(t *testing.T, w *world) int {
	t.Helper()
	var n int
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM entries WHERE network_id = ?`, w.net.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// QA-016: every refused approval (join approval, dual-control adjustment
// approval, and over-limit or unauthorized trade acceptance) produces ZERO
// ledger entry/balance change and exact audit-event count delta.
func TestQA016_RefusedApprovalsWriteNoLedgerOrSpuriousAudit(t *testing.T) {
	// 1. Unauthorized join approvals.
	t.Run("unauthorized_join_approval", func(t *testing.T) {
		w := newWorld(t, func(p *domain.Policy) {
			p.JoinMode = domain.JoinApproval
			p.SignupGrant = 250
		})
		applicant := w.Person("applicant@example.org")
		pendingM := tu.Must(w.Svc.JoinNetwork(w.Ctx, applicant, w.net.ID, "Applicant"))

		bg := tu.Must(w.Svc.OpenBreakGlass(w.Ctx, domain.SystemActor("bg"), service.OpenBreakGlassInput{
			Network: w.net.Slug, Operator: "op1", SecondOperator: "op2", Reason: "check",
		}))
		tu.Must(w.Svc.GrantBreakGlassAdmin(w.Ctx, domain.SystemActor("bg"), service.GrantBreakGlassInput{
			Network: w.net.Slug, SessionID: bg.ID, Login: "ana@example.org", Reason: "temp admin",
		}))

		entriesBefore := ledgerEntryCount(t, w)
		auditBefore := auditEventCount(t, w)

		// Ordinary non-admin member refused.
		_, err := w.Svc.DecideJoinRequest(w.Ctx, w.b, w.net.ID, pendingM.ID, true, "nope")
		wantCode(t, err, domain.ErrForbidden)

		// Break-glass-only admin refused (A3-F02 / DEC-014).
		_, err = w.Svc.DecideJoinRequest(w.Ctx, w.a, w.net.ID, pendingM.ID, true, "break-glass")
		wantCode(t, err, domain.ErrForbidden)

		// Approving an already-active member refused.
		_, err = w.Svc.DecideJoinRequest(w.Ctx, w.admin, w.net.ID, w.bM.ID, true, "already active")
		wantCode(t, err, domain.ErrInvalidState)

		if got := ledgerEntryCount(t, w); got != entriesBefore {
			t.Errorf("entries changed from %d to %d", entriesBefore, got)
		}
		if got := auditEventCount(t, w); got != auditBefore {
			t.Errorf("audit_events changed from %d to %d on refused join approvals", auditBefore, got)
		}
		if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
			t.Errorf("ledger inconsistent: %v", rep.Findings)
		}
	})

	// 2. Unauthorized / self-proposed / expired dual-control adjustment approvals.
	t.Run("dual_control_adjustment_approval", func(t *testing.T) {
		d := newDC(t)
		// Add a puppet admin granted by d.admin so ancestry guard is also exercised.
		puppet, puppetM := d.Member(d.admin, d.net, "puppet@example.org")
		tu.Must(0, d.Svc.AssignRole(d.Ctx, d.admin, d.net.ID, puppetM.ID, domain.RoleAdmin))
		d.Clock.Advance(25 * time.Hour)

		pa := d.pending(5000)
		// Also create a pending adjustment targeting admin2 (who is an independent admin).
		paTargetAdmin2 := tu.Must(d.request(d.admin, d.admin2M, 5000, service.AdjustCredit)).Pending

		outsider := d.Person("outsider@example.org")
		other, _ := d.Network(outsider, "other", nil)
		rejected := d.pending(5000)
		tu.Must(d.Svc.RejectAdjustment(d.Ctx, d.admin2, d.net.ID, rejected.ID))

		entriesBefore := ledgerEntryCount(t, d.world)
		auditBefore := auditEventCount(t, d.world)
		balBefore := d.balance(d.a).Balance
		balAdmin2Before := d.balance(d.admin2).Balance

		// Self-approval by proposer refused.
		_, err := d.Svc.ApproveAdjustment(d.Ctx, d.admin, d.net.ID, pa.ID)
		wantCode(t, err, domain.ErrForbidden)

		// Non-admin member approval refused.
		_, err = d.Svc.ApproveAdjustment(d.Ctx, d.b, d.net.ID, pa.ID)
		wantCode(t, err, domain.ErrForbidden)

		// Target administrator cannot approve adjustment on own account (DOM-037).
		_, err = d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, paTargetAdmin2.ID)
		wantCode(t, err, domain.ErrForbidden)

		// Puppet admin appointed by proposer cannot approve (A3-01).
		_, err = d.Svc.ApproveAdjustment(d.Ctx, puppet, d.net.ID, pa.ID)
		wantCode(t, err, domain.ErrForbidden)

		// Cross-network administrators cannot see or approve the request.
		for _, netID := range []string{d.net.ID, other.ID} {
			_, err = d.Svc.ApproveAdjustment(d.Ctx, outsider, netID, pa.ID)
			wantCode(t, err, domain.ErrNotFound)
		}
		_, err = d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, rejected.ID)
		wantCode(t, err, domain.ErrInvalidState)
		_, err = d.Svc.CancelAdjustment(d.Ctx, d.admin2, d.net.ID, pa.ID)
		wantCode(t, err, domain.ErrForbidden)
		_, err = d.Svc.RejectAdjustment(d.Ctx, d.admin, d.net.ID, pa.ID)
		wantCode(t, err, domain.ErrForbidden)
		_, err = d.Svc.RejectAdjustment(d.Ctx, d.admin2, d.net.ID, paTargetAdmin2.ID)
		wantCode(t, err, domain.ErrForbidden)
		for _, id := range []string{pa.ID, paTargetAdmin2.ID} {
			if got := tu.Must(d.Svc.GetPendingAdjustment(d.Ctx, d.admin, d.net.ID, id)); got.Status != domain.PendingOpen {
				t.Errorf("adjustment %s changed to %s on refusal", id, got.Status)
			}
		}

		if got := ledgerEntryCount(t, d.world); got != entriesBefore {
			t.Errorf("entries changed from %d to %d", entriesBefore, got)
		}
		if got := auditEventCount(t, d.world); got != auditBefore {
			t.Errorf("audit_events changed from %d to %d on refused adjustment approvals", auditBefore, got)
		}
		if d.balance(d.a).Balance != balBefore || d.balance(d.admin2).Balance != balAdmin2Before {
			t.Error("balances changed on refused adjustment approvals")
		}

		// Expired pending adjustment writes exactly 1 adjustment.expired audit event and 0 ledger entries.
		d.Clock.Advance(8 * 24 * time.Hour)
		_, err = d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, pa.ID)
		wantCode(t, err, domain.ErrInvalidState)
		if got := ledgerEntryCount(t, d.world); got != entriesBefore {
			t.Errorf("expired approval wrote ledger entries: %d -> %d", entriesBefore, got)
		}
		if got := auditEventCount(t, d.world); got != auditBefore+1 {
			t.Errorf("expired approval audit delta = %d, want 1", got-auditBefore)
		}
		if evs := tu.Must(d.Svc.ListAudit(d.Ctx, d.admin, d.net.ID, service.AuditQuery{Action: domain.ActAdjustmentExpired, TargetID: pa.ID})); len(evs) != 1 {
			t.Errorf("expected 1 adjustment.expired event, got %d", len(evs))
		}
	})

	// 3. Over-limit or unauthorized trade acceptance.
	t.Run("trade_acceptance_refusals", func(t *testing.T) {
		w := newWorld(t, func(p *domain.Policy) {
			p.DefaultCreditLimit = 5000
			p.DefaultFlagBlocksPayer = true
		})
		outsider, _ := w.Member(w.admin, w.net, "charlie@example.org")
		prop := tu.Must(w.propose(w.a, w.bM, service.ProposerPays, 4000))
		low := int64(1000)
		tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{MemberID: w.aM.ID, Limit: &low, Reason: "lower"}))

		entriesBefore := ledgerEntryCount(t, w)
		auditBefore := auditEventCount(t, w)
		balABefore := w.balance(w.a).Balance
		balBBefore := w.balance(w.b).Balance

		// Over-limit acceptance refused.
		_, err := w.accept(w.b, prop.ID)
		wantCode(t, err, domain.ErrInsufficientCredit)

		// Proposer accepting own proposal refused.
		_, err = w.accept(w.a, prop.ID)
		wantCode(t, err, domain.ErrForbidden)

		// Non-party outsider accepting refused.
		_, err = w.accept(outsider, prop.ID)
		wantCode(t, err, domain.ErrNotFound)

		// Flagged payer acceptance refused.
		restoreLim := int64(5000)
		tu.Must(0, w.Svc.SetCreditLimit(w.Ctx, w.admin, w.net.ID, service.SetLimitInput{MemberID: w.aM.ID, Limit: &restoreLim, Reason: "restore"}))
		tu.Must(0, w.Svc.SetDefaultFlag(w.Ctx, w.admin, w.net.ID, w.aM.ID, true, "default risk"))
		auditAfterSetup := auditEventCount(t, w)
		_, err = w.accept(w.b, prop.ID)
		wantCode(t, err, domain.ErrForbidden)

		if got := ledgerEntryCount(t, w); got != entriesBefore {
			t.Errorf("entries changed from %d to %d", entriesBefore, got)
		}
		if got := auditEventCount(t, w); got != auditAfterSetup || auditAfterSetup-auditBefore != 2 {
			t.Errorf("unexpected audit delta on refused trade acceptances: before=%d afterSetup=%d final=%d", auditBefore, auditAfterSetup, got)
		}
		if w.balance(w.a).Balance != balABefore || w.balance(w.b).Balance != balBBefore {
			t.Error("balances changed on refused trade acceptances")
		}
	})
}

// QA-022: reducing the network default credit limit via UpdatePolicy records a
// change-log entry and sends members an inbox notice BEFORE the change takes
// effect; after it takes effect, negative balances remain unchanged and new
// debits that worsen the position are refused while incoming credits succeed.
func TestQA022_CreditLimitReductionNotifiesBeforeEffect(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) {
		p.DefaultCreditLimit = 5000
	})
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 4000) // a balance = -4000

	n := tu.Must(w.Svc.GetNetwork(w.Ctx, w.admin, w.net.ID))
	pol := n.Policy
	pol.DefaultCreditLimit = 1000

	// Adverse limit reduction with <14 days notice and no notice_reason is refused.
	short := 7
	_, err := w.Svc.UpdatePolicy(w.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "tighten risk", NoticeDays: &short, IdempotencyKey: w.Key(),
	})
	wantCode(t, err, domain.ErrValidation)

	// Schedule with default 14-day notice.
	scheduledAt := w.Clock.Now()
	netAfterCall := tu.Must(w.Svc.UpdatePolicy(w.Ctx, w.admin, w.net.ID, service.PolicyChange{
		Policy: pol, Reason: "tighten risk", IdempotencyKey: w.Key(),
	}))
	if netAfterCall.Policy.DefaultCreditLimit != 5000 {
		t.Fatalf("limit took effect before notice period elapsed: got %d, want 5000", netAfterCall.Policy.DefaultCreditLimit)
	}

	// Change log records the pending change with future EffectiveAt.
	log := tu.Must(w.Svc.PolicyLog(w.Ctx, w.a, w.net.ID))
	if len(log) < 1 || !log[0].Pending || log[0].Changes["default_credit_limit"] != int64(1000) {
		t.Fatalf("policy log missing pending reduction: %+v", log)
	}
	effAt := log[0].EffectiveAt
	if !effAt.After(scheduledAt) {
		t.Fatalf("effective_at %v is not in the future relative to %v", effAt, scheduledAt)
	}

	// Member receives NotifPolicyNotice BEFORE EffectiveAt, carrying the effective date.
	notifs := tu.Must(w.Svc.ListNotifications(w.Ctx, w.a, w.net.ID, service.NotificationQuery{}))
	var found *service.Notification
	for _, nt := range notifs {
		if nt.Kind == service.NotifPolicyNotice {
			found = nt
			break
		}
	}
	if found == nil {
		t.Fatalf("member received no %s notification before limit reduction took effect", service.NotifPolicyNotice)
	}
	if !found.CreatedAt.Before(effAt) {
		t.Errorf("notification created_at %v was not before effective_at %v", found.CreatedAt, effAt)
	}
	if found.EventDate == nil || found.EventDate.Event != domain.NoticePolicyEffective || !found.EventDate.At.Equal(effAt) {
		t.Errorf("notification EventDate = %+v, want %s at %v", found.EventDate, domain.NoticePolicyEffective, effAt)
	}

	// Before EffectiveAt, old 5000 limit still applies (can spend 500 more to -4500).
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 500)
	if got := w.balance(w.a).Balance; got != -4500 {
		t.Fatalf("balance before effective date = %d, want -4500", got)
	}

	// Advance past EffectiveAt: new 1000 limit takes effect; balance unchanged; new debits refused; credits allowed.
	w.Clock.Advance(14*24*time.Hour + time.Minute)
	if got := w.balance(w.a); got.CreditLimit != 1000 || got.Balance != -4500 || got.Available != -3500 {
		t.Fatalf("after effective date position = %+v, want limit=1000 balance=-4500 available=-3500", got)
	}
	_, err = w.propose(w.a, w.bM, service.ProposerPays, 1)
	wantCode(t, err, domain.ErrInsufficientCredit)
	w.Trade(w.net.ID, w.b, w.a, w.bM, w.aM, 200)
	if got := w.balance(w.a).Balance; got != -4300 {
		t.Errorf("incoming credit after limit reduction failed: balance = %d, want -4300", got)
	}
}

// GOV-018: write-offs (both dual-control adjustment write-offs and
// settle-to-zero departure write-offs) require reason/approval as configured
// and record visible entries in the network audit log and member history.
func TestGOV018_WriteOffVisibleInAuditAndHistory(t *testing.T) {
	// 1. Dual-control write-off adjustment.
	d := newDC(t)
	d.Trade(d.net.ID, d.a, d.b, d.aM, d.bM, 5000) // a balance = -5000

	// Write-off without reason refused.
	_, err := d.Svc.CreateAdjustmentRequest(d.Ctx, d.admin, d.net.ID, service.AdjustInput{
		MemberID: d.aM.ID, Amount: 5000, Direction: service.AdjustCredit, Reason: "", IdempotencyKey: d.Key(),
	})
	wantCode(t, err, domain.ErrValidation)

	const writeOffReason = "write-off: unrecoverable negative balance"
	res := tu.Must(d.Svc.CreateAdjustmentRequest(d.Ctx, d.admin, d.net.ID, service.AdjustInput{
		MemberID: d.aM.ID, Amount: 5000, Direction: service.AdjustCredit, Reason: writeOffReason, IdempotencyKey: d.Key(),
	}))
	if res.Pending == nil || res.Tx != nil {
		t.Fatalf("write-off above dual-control threshold must require second admin approval: %+v", res)
	}
	tx := tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, res.Pending.ID))
	if got := d.balance(d.a).Balance; got != 0 {
		t.Fatalf("balance after write-off = %d, want 0", got)
	}

	// Visible in network audit log (change log) and member's own audit/entry history.
	adminAudits := tu.Must(d.Svc.ListAudit(d.Ctx, d.admin, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment, TargetID: tx.ID}))
	if len(adminAudits) != 1 || adminAudits[0].Reason != writeOffReason || !strings.Contains(adminAudits[0].SummaryAfter, `"amount":5000`) {
		t.Fatalf("write-off audit missing or wrong: %+v", adminAudits)
	}
	memberAudits := tu.Must(d.Svc.ListAudit(d.Ctx, d.a, d.net.ID, service.AuditQuery{Action: domain.ActAdjustment}))
	if len(memberAudits) != 1 || memberAudits[0].TargetID != tx.ID {
		t.Fatalf("write-off missing from member audit view: %+v", memberAudits)
	}
	entries := tu.Must(d.Svc.ListEntries(d.Ctx, d.a, d.net.ID, service.EntryQuery{}))
	foundEntry := false
	for _, er := range entries {
		if er.Tx.ID == tx.ID && er.Tx.Kind == domain.KindAdjustment && er.Tx.Reason == writeOffReason {
			foundEntry = true
			break
		}
	}
	if !foundEntry {
		t.Errorf("write-off adjustment %s not found in member ledger history", tx.ID)
	}

	// 2. Departure settle-to-zero bad-debt write-off.
	w := newWorld(t, func(p *domain.Policy) {
		p.DefaultCreditLimit = 10000
		p.DepartureRule = domain.DepartSettleToZero
	})
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 750) // a balance = -750
	tu.Must(w.Svc.DepartMember(w.Ctx, w.admin, w.net.ID, service.DepartInput{
		MemberID: w.aM.ID, ReasonCode: domain.RemovalRuleBreach, Reason: "left with debt",
	}))
	if got := w.balance(w.a).Balance; got != 0 {
		t.Fatalf("balance after departure settlement = %d, want 0", got)
	}
	depAudits := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActAdjustment}))
	if len(depAudits) != 1 || depAudits[0].Reason != "departure settlement" || !strings.Contains(depAudits[0].SummaryAfter, `"amount":750`) {
		t.Errorf("departure write-off not visible in network audit log: %+v", depAudits)
	}
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Errorf("ledger inconsistent after write-offs: %v", rep.Findings)
	}
}

// PER-002: a reviewer who is a party to (or reversed) the disputed trade is
// refused on every dispute decision path; dispute state, ledger, and audit
// remain unchanged (service write units roll back on ErrForbidden).
func TestPER002_ConflictedReviewerRefusedWithZeroStateOrAuditMutation(t *testing.T) {
	w := newWorld(t, nil)
	// Grant reviewer role to alice (payer) and bob (payee), plus an independent reviewer.
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, w.aM.ID, domain.RoleReviewer))
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, w.bM.ID, domain.RoleReviewer))
	indRev, _ := w.reviewer()

	tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 1000)
	d := tu.Must(w.open(w.a, tx.ID))

	entriesBefore := ledgerEntryCount(t, w)
	auditBefore := auditEventCount(t, w)
	balABefore := w.balance(w.a).Balance
	balBBefore := w.balance(w.b).Balance
	viewBefore := tu.Must(w.Svc.GetDispute(w.Ctx, indRev, w.net.ID, d.ID))

	// Both parties (holding Reviewer role) are refused on StartDisputeReview and ResolveDispute.
	for _, conflicted := range []domain.Actor{w.a, w.b} {
		_, err := w.Svc.StartDisputeReview(w.Ctx, conflicted, w.net.ID, d.ID)
		wantCode(t, err, domain.ErrForbidden)

		_, err = w.Svc.ResolveDispute(w.Ctx, conflicted, w.net.ID, service.ResolveInput{
			DisputeID: d.ID, Outcome: domain.OutcomeDismissed, Rationale: "conflicted decision", IdempotencyKey: w.Key(),
		})
		wantCode(t, err, domain.ErrForbidden)
	}

	// Assert ZERO dispute state change.
	viewAfter := tu.Must(w.Svc.GetDispute(w.Ctx, indRev, w.net.ID, d.ID))
	if viewAfter.Dispute.Status != domain.DisputeOpen || viewAfter.Dispute.ReviewerID != "" ||
		viewAfter.Dispute.Outcome != "" || viewAfter.Dispute.DecidedAt != nil ||
		len(viewAfter.Events) != len(viewBefore.Events) {
		t.Fatalf("conflicted reviewer mutated dispute state: %+v", viewAfter.Dispute)
	}

	// Assert ZERO ledger/balance change.
	if got := ledgerEntryCount(t, w); got != entriesBefore {
		t.Errorf("entries changed from %d to %d", entriesBefore, got)
	}
	if w.balance(w.a).Balance != balABefore || w.balance(w.b).Balance != balBBefore {
		t.Error("balances changed on conflicted reviewer refusal")
	}
	if txAfter := tu.Must(w.Svc.GetTransaction(w.Ctx, indRev, w.net.ID, tx.ID)).Tx; txAfter.Status != domain.TxDisputed || txAfter.ReversedTotal != 0 {
		t.Errorf("transaction mutated: status=%s reversed=%d", txAfter.Status, txAfter.ReversedTotal)
	}

	// Assert exact audit event count delta: Service.update rolls back on ErrForbidden,
	// so refused conflict decisions emit 0 audit events.
	if got := auditEventCount(t, w); got != auditBefore {
		t.Errorf("audit_events changed from %d to %d on refused conflict decisions", auditBefore, got)
	}

	// Independent reviewer can still decide cleanly.
	resolved := tu.Must(w.resolve(indRev, d.ID, domain.OutcomeDismissed, 0, "independent decision"))
	if resolved.Status != domain.DisputeResolved {
		t.Fatalf("independent decision failed: %s", resolved.Status)
	}

	// Request a re-review, then verify re-review by a conflicted reviewer is also refused with zero state/ledger/audit change.
	if _, err := w.Svc.RequestReReview(w.Ctx, w.a, w.net.ID, service.ReReviewRequestInput{
		DisputeID: d.ID, Reason: "ask re-review", IdempotencyKey: w.Key(),
	}); err != nil {
		t.Fatal(err)
	}
	auditPreReRev := auditEventCount(t, w)
	entriesPreReRev := ledgerEntryCount(t, w)
	_, err := w.Svc.DecideReReview(w.Ctx, w.a, w.net.ID, service.ReReviewDecideInput{
		DisputeID: d.ID, Outcome: "confirmed", Rationale: "self re-review", IdempotencyKey: w.Key(),
	})
	wantCode(t, err, domain.ErrForbidden)
	if auditEventCount(t, w) != auditPreReRev || ledgerEntryCount(t, w) != entriesPreReRev {
		t.Error("refused re-review by conflicted reviewer mutated audit or ledger")
	}
}
