package service_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// auditCount counts the network's audit events straight from storage. The
// audit.read event that an administrator's own ListAudit call appends is
// left out, so the count moves only when the command under test wrote an event.
func (w *world) auditCount(t *testing.T) int {
	t.Helper()
	return w.count(t, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action <> ?`, w.net.ID, domain.ActAuditRead)
}

// refusalState is everything a refused command must leave alone: the ledger
// (balances, entries), the transactions and the audit trail.
func (w *world) refusalState(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("%s|tx=%d|audit=%d", w.ledgerState(t),
		w.count(t, `SELECT COUNT(*) FROM transactions WHERE network_id = ?`, w.net.ID), w.auditCount(t))
}

// refused runs one command that must be refused with want and checks that the
// refusal changed neither the ledger nor the audit trail.
func (w *world) refused(t *testing.T, name string, want *domain.Error, run func() error) {
	t.Helper()
	before := w.refusalState(t)
	err := run()
	if err == nil || !errors.Is(err, want) {
		t.Errorf("%s: error = %v, want code %s", name, err, want.Code)
	}
	if after := w.refusalState(t); after != before {
		t.Errorf("%s: a refused attempt changed state\n before: %s\n after:  %s", name, before, after)
	}
}

// QA-016 / SEC-010 / SEC-011: every refused approval of a dual-control or large
// adjustment leaves the ledger untouched and writes no audit event. The
// domain rule is that a refused command creates no audit event (DOM-010; the
// same convention as GOV-002 for a failed policy change); the only events a
// dual-control request produces are those of the transitions that happen
// (request, approval, rejection, cancellation, and expiry, which
// TestDualControlExpiry checks at one event per request). The positive control
// at the end shows the count would move if a refusal wrote an event.
func TestQA016RefusedApprovalsChangeNoLedgerAndWriteNoAuditEvent(t *testing.T) {
	d := newDC(t)
	open := d.pending(5000)                                                         // a request by admin for member a
	forAdmin2 := tu.Must(d.request(d.admin, d.admin2M, 5000, service.AdjustCredit)) // a request that targets admin2
	rejected := d.pending(5000)
	tu.Must(d.Svc.RejectAdjustment(d.Ctx, d.admin2, d.net.ID, rejected.ID))
	posted := tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, d.pending(5000).ID)) // a large adjustment already posted
	outsider := d.Person("outsider@example.org")
	otherNet, _ := d.Network(outsider, "other", nil)

	d.refused(t, "proposer approves own request", domain.ErrForbidden, func() error {
		_, err := d.Svc.ApproveAdjustment(d.Ctx, d.admin, d.net.ID, open.ID)
		return err
	})
	d.refused(t, "proposer rejects own request", domain.ErrForbidden, func() error {
		_, err := d.Svc.RejectAdjustment(d.Ctx, d.admin, d.net.ID, open.ID)
		return err
	})
	d.refused(t, "target administrator approves", domain.ErrForbidden, func() error {
		_, err := d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, forAdmin2.Pending.ID)
		return err
	})
	d.refused(t, "target administrator rejects", domain.ErrForbidden, func() error {
		_, err := d.Svc.RejectAdjustment(d.Ctx, d.admin2, d.net.ID, forAdmin2.Pending.ID)
		return err
	})
	d.refused(t, "plain member approves", domain.ErrForbidden, func() error {
		_, err := d.Svc.ApproveAdjustment(d.Ctx, d.b, d.net.ID, open.ID)
		return err
	})
	d.refused(t, "administrator of another network approves", domain.ErrNotFound, func() error {
		_, err := d.Svc.ApproveAdjustment(d.Ctx, outsider, d.net.ID, open.ID)
		return err
	})
	d.refused(t, "administrator of another network approves through its own network", domain.ErrNotFound, func() error {
		_, err := d.Svc.ApproveAdjustment(d.Ctx, outsider, otherNet.ID, open.ID)
		return err
	})
	d.refused(t, "approval of a rejected request", domain.ErrInvalidState, func() error {
		_, err := d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, rejected.ID)
		return err
	})
	d.refused(t, "cancel by an administrator who is not the proposer", domain.ErrForbidden, func() error {
		_, err := d.Svc.CancelAdjustment(d.Ctx, d.admin2, d.net.ID, open.ID)
		return err
	})
	d.refused(t, "one administrator posts over the threshold", domain.ErrApprovalRequired, func() error {
		_, err := d.direct(d.admin, d.aM, 5000, service.AdjustCredit)
		return err
	})
	d.refused(t, "one administrator reverses a large adjustment", domain.ErrApprovalRequired, func() error {
		_, err := d.reverse(d.admin2, posted.ID, 0, "wrong member")
		return err
	})

	// Every refused request is still open: nothing was decided on the way.
	for _, id := range []string{open.ID, forAdmin2.Pending.ID} {
		if got := tu.Must(d.Svc.GetPendingAdjustment(d.Ctx, d.admin, d.net.ID, id)); got.Status != domain.PendingOpen {
			t.Errorf("request %s is %s after refused decisions, want open", id, got.Status)
		}
	}

	// The last administrator cannot leave (SEC-010): refused, nothing written.
	solo := newWorld(t, nil)
	solo.refused(t, "last administrator leaves", domain.ErrBlocked, func() error {
		_, err := solo.Svc.DepartMember(solo.Ctx, solo.admin, solo.net.ID, service.DepartInput{})
		return err
	})

	// Positive control: an allowed approval does move both the ledger and the audit count,
	// so the equal snapshots above mean something.
	before, auditBefore := d.refusalState(t), d.auditCount(t)
	tu.Must(d.Svc.ApproveAdjustment(d.Ctx, d.admin2, d.net.ID, open.ID))
	if d.refusalState(t) == before {
		t.Error("an allowed approval left the snapshot unchanged: the snapshot cannot see the ledger or audit trail")
	}
	if got := d.auditCount(t) - auditBefore; got != 2 { // adjustment.approved and adjustment.posted
		t.Errorf("an allowed approval wrote %d audit events, want 2", got)
	}
	if rep := tu.Must(d.Svc.VerifyLedger(d.Ctx, d.admin, d.net.ID)); !rep.OK {
		t.Error(rep.Findings)
	}
}

// PER-002 / PER-003 / SEC-010 / DOM-038: a reviewer who is a party, or who took
// part by reversing the trade, cannot decide the dispute. The refusal changes
// no ledger entry, leaves the dispute open, and writes no audit event: no
// dispute.resolved event exists for it, and the audit trail has the same
// number of events as before the attempt.
func TestPER002RefusedReviewerConflictDecisionWritesNoAuditEvent(t *testing.T) {
	w := newWorld(t, nil)
	rev, _ := w.reviewer()

	// Case 1: the administrator, who may decide disputes, is the payer of the disputed trade.
	ownTx := w.Trade(w.net.ID, w.admin, w.b, w.adminM, w.bM, 100)
	ownDispute := tu.Must(w.open(w.b, ownTx.ID))
	// Case 2: a member holding the reviewer role is the opener of the dispute.
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, w.bM.ID, domain.RoleReviewer))
	// Case 3: an administrator who reversed part of the trade decides the dispute about it.
	adm2, adm2M := w.Member2(w.admin, "adm2@example.org")
	tu.Must(0, w.Svc.AssignRole(w.Ctx, w.admin, w.net.ID, adm2M.ID, domain.RoleAdmin))
	w.Clock.Advance(25 * time.Hour) // A3-01: a new administrator waits before deciding, so the refusal below is the conflict
	reversedTx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 200)
	tu.Must(w.reverse(adm2, reversedTx.ID, 50, "partial"))
	reversedDispute := tu.Must(w.open(w.a, reversedTx.ID))

	decide := func(by domain.Actor, id string) func() error {
		return func() error {
			_, err := w.resolve(by, id, domain.OutcomeDismissed, 0, "my own matter")
			return err
		}
	}
	w.refused(t, "administrator decides a dispute about own trade", domain.ErrForbidden, decide(w.admin, ownDispute.ID))
	w.refused(t, "reviewer who opened the dispute decides it", domain.ErrForbidden, decide(w.b, ownDispute.ID))
	w.refused(t, "administrator who reversed part of the trade decides its dispute", domain.ErrForbidden, decide(adm2, reversedDispute.ID))

	for _, id := range []string{ownDispute.ID, reversedDispute.ID} {
		if n := w.count(t, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ? AND target_id = ?`,
			w.net.ID, domain.ActDisputeResolved, id); n != 0 {
			t.Errorf("dispute %s has %d decision events after refused decisions", id, n)
		}
		if got := tu.Must(w.Svc.GetDispute(w.Ctx, rev, w.net.ID, id)); got.Dispute.Status != domain.DisputeOpen {
			t.Errorf("dispute %s is %s after refused decisions, want open", id, got.Dispute.Status)
		}
	}

	// Positive control: the independent reviewer's decision writes its one event.
	before := w.auditCount(t)
	tu.Must(w.resolve(rev, ownDispute.ID, domain.OutcomeDismissed, 0, "independent reviewer"))
	if n := w.count(t, `SELECT COUNT(*) FROM audit_events WHERE network_id = ? AND action = ? AND target_id = ?`,
		w.net.ID, domain.ActDisputeResolved, ownDispute.ID); n != 1 {
		t.Errorf("independent decision wrote %d dispute.resolved events, want 1", n)
	}
	if w.auditCount(t) <= before {
		t.Error("an allowed decision left the audit count unchanged")
	}
}
