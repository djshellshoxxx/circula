package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// GOV-018 world: ana owes 3000 (she paid ben). The dual-control threshold is
// left at 0 (off) on purpose: a write-off needs a second administrator anyway.
type woWorld struct {
	*world
	admin2  domain.Actor
	admin2M *domain.Member
}

func newWO(t *testing.T, twoAdmins bool) *woWorld {
	t.Helper()
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = 100000 })
	o := &woWorld{world: w}
	if twoAdmins {
		o.admin2, o.admin2M = w.Member(w.admin, w.net, "admin2@example.org")
		tu.Must(0, w.Svc.AssignRole(w.Ctx, domain.SystemActor("fixture"), w.net.ID, o.admin2M.ID, domain.RoleAdmin))
		w.Clock.Advance(25 * time.Hour) // A3-01
	}
	w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, 3000)
	return o
}

func (o *woWorld) writeOff(by domain.Actor, amt int64, reason string) (*service.AdjustResult, error) {
	return o.Svc.WriteOff(o.Ctx, by, o.net.ID, service.AdjustInput{MemberID: o.aM.ID, Amount: amt, Reason: reason, IdempotencyKey: o.Key()})
}

func (o *woWorld) nAudit(action string) int {
	return len(tu.Must(o.Svc.ListAudit(o.Ctx, o.admin, o.net.ID, service.AuditQuery{Action: action, Limit: 500})))
}

// GOV-018: with two administrators a write-off always waits for the second,
// also with the dual-control threshold off; the proposer cannot approve; after
// approval the debt is credited, the ledger is zero-sum and the member is told.
func TestWriteOffNeedsSecondAdministratorAlways(t *testing.T) {
	o := newWO(t, true)
	_, err := o.Svc.CreateAdjustment(o.Ctx, o.admin, o.net.ID, service.AdjustInput{MemberID: o.aM.ID, Amount: 3000,
		Direction: service.AdjustCredit, Reason: "unrecoverable", WriteOff: true, IdempotencyKey: o.Key()})
	if domain.CodeOf(err) != domain.CodeApprovalRequired {
		t.Fatalf("legacy single-step call must fail safe: %v", err)
	}
	r := tu.Must(o.writeOff(o.admin, 3000, "member left the area, debt unrecoverable"))
	if r.Pending == nil || r.Tx != nil || !r.Pending.WriteOff {
		t.Fatalf("result = %+v", r)
	}
	if got := o.balance(o.a).Balance; got != -3000 {
		t.Fatalf("balance moved before approval: %d", got)
	}
	_, err = o.Svc.ApproveAdjustment(o.Ctx, o.admin, o.net.ID, r.Pending.ID)
	wantCode(t, err, domain.ErrForbidden)
	entries := countRows(t, o.Env, "entries")
	tx := tu.Must(o.Svc.ApproveAdjustment(o.Ctx, o.admin2, o.net.ID, r.Pending.ID))
	if tx.Kind != domain.KindAdjustment || tx.Amount != 3000 || !strings.HasPrefix(tx.Reason, "Write-off: ") {
		t.Fatalf("tx = %+v", tx)
	}
	if got := o.balance(o.a).Balance; got != 0 {
		t.Errorf("balance after write-off = %d", got)
	}
	if got := countRows(t, o.Env, "entries") - entries; got != 2 {
		t.Errorf("write-off wrote %d entries, want 2", got)
	}
	if rep := tu.Must(o.Svc.VerifyLedger(o.Ctx, o.admin, o.net.ID)); !rep.OK {
		t.Error(rep.Findings)
	}
	for _, a := range []string{domain.ActAdjustmentPending, domain.ActAdjustmentApproved, domain.ActAdjustment, domain.ActWriteOff} {
		if n := o.nAudit(a); n != 1 {
			t.Errorf("audit %s = %d, want 1", a, n)
		}
	}
	if !hasKind(o.inbox(o.a), service.NotifAdminWriteOff) {
		t.Error("member not told about the write-off")
	}
	var seen bool
	for _, h := range tu.Must(o.Svc.ListTransactions(o.Ctx, o.a, o.net.ID, nil, service.Page{})) {
		seen = seen || h.ID == tx.ID
	}
	if !seen {
		t.Error("write-off missing from the member's history")
	}
}

// GOV-018: no reason, wrong target, over-large amounts and debits are refused and change nothing.
func TestWriteOffRefusals(t *testing.T) {
	o := newWO(t, true)
	before := countRows(t, o.Env, "audit_events")
	_, err := o.writeOff(o.admin, 3000, "")
	wantCode(t, err, domain.ErrValidation)
	_, err = o.writeOff(o.admin, 3001, "too much") // would push ana above zero
	wantCode(t, err, domain.ErrInvalidState)
	_, err = o.Svc.WriteOff(o.Ctx, o.admin, o.net.ID, service.AdjustInput{MemberID: o.bM.ID, Amount: 10, Reason: "ben is in credit", IdempotencyKey: o.Key()})
	wantCode(t, err, domain.ErrInvalidState)
	_, err = o.Svc.WriteOff(o.Ctx, o.admin, o.net.ID, service.AdjustInput{MemberID: o.aM.ID, Amount: 10, Direction: service.AdjustDebit, Reason: "x", IdempotencyKey: o.Key()})
	wantCode(t, err, domain.ErrValidation)
	_, err = o.Svc.WriteOff(o.Ctx, o.a, o.net.ID, service.AdjustInput{MemberID: o.aM.ID, Amount: 10, Reason: "self", IdempotencyKey: o.Key()})
	wantCode(t, err, domain.ErrForbidden)
	_, err = o.Svc.WriteOff(o.Ctx, o.admin2, o.net.ID, service.AdjustInput{MemberID: o.admin2M.ID, Amount: 10, Reason: "self", IdempotencyKey: o.Key()})
	wantCode(t, err, domain.ErrForbidden)
	if countRows(t, o.Env, "audit_events") != before || o.balance(o.a).Balance != -3000 {
		t.Error("a refused write-off changed state")
	}
	r := tu.Must(o.writeOff(o.admin, 0, "whole debt")) // omitted amount = the whole debt
	if r.Pending == nil || r.Pending.Amount != 3000 {
		t.Fatalf("pending = %+v", r.Pending)
	}
}

// GOV-018: the balance and amount are checked again at approval; a member who
// traded back in the meantime cannot be pushed above zero.
func TestWriteOffRevalidatedAtApproval(t *testing.T) {
	o := newWO(t, true)
	r := tu.Must(o.writeOff(o.admin, 3000, "unrecoverable"))
	o.Trade(o.net.ID, o.b, o.a, o.bM, o.aM, 2000) // ana recovers to -1000
	_, err := o.Svc.ApproveAdjustment(o.Ctx, o.admin2, o.net.ID, r.Pending.ID)
	wantCode(t, err, domain.ErrInvalidState)
	if got := o.balance(o.a).Balance; got != -1000 {
		t.Errorf("balance = %d", got)
	}
}

// GOV-018 / DEC-013: one administrator posts the write-off alone; the audit
// event says there was no second approver and the member sees that in the
// change log (their own audit log) without the administrator's reason.
func TestWriteOffSingleAdministratorVisibleInChangeLog(t *testing.T) {
	o := newWO(t, false)
	r := tu.Must(o.writeOff(o.admin, 1200, "private reason Zq81canary"))
	if r.Tx == nil || r.Pending != nil {
		t.Fatalf("result = %+v", r)
	}
	if got := o.balance(o.a).Balance; got != -1800 {
		t.Errorf("balance = %d", got)
	}
	var found bool
	for _, e := range tu.Must(o.Svc.ListAudit(o.Ctx, o.a, o.net.ID, service.AuditQuery{Limit: 100})) {
		if e.Action != domain.ActWriteOff {
			continue
		}
		found = true
		if !strings.Contains(e.SummaryAfter, "single_administrator") || !strings.Contains(e.SummaryAfter, "amount") ||
			strings.Contains(e.SummaryAfter+e.Reason, "Zq81canary") || e.ActorID != "" {
			t.Errorf("member view of the write-off = %+v", e)
		}
	}
	if !found {
		t.Fatal("write-off not in the member's change log")
	}
	for _, e := range tu.Must(o.Svc.ListAudit(o.Ctx, o.admin, o.net.ID, service.AuditQuery{Action: domain.ActWriteOff, Limit: 5})) {
		if !strings.Contains(e.SummaryAfter, "single_administrator") || !strings.Contains(e.Reason, "Zq81canary") {
			t.Errorf("administrator view = %+v", e)
		}
	}
}

// GOV-018 review M1: a plain adjustment cannot pose as a write-off by its
// reason text; it is refused and points to the write-off option.
func TestPlainAdjustmentCannotUseWriteOffReason(t *testing.T) {
	o := newWO(t, false)
	for _, reason := range []string{"Write-off: debt", "  write-off: debt", "WRITE-OFF: x"} {
		_, err := o.Svc.CreateAdjustment(o.Ctx, o.admin, o.net.ID, service.AdjustInput{MemberID: o.aM.ID, Amount: 100,
			Direction: service.AdjustCredit, Reason: reason, IdempotencyKey: o.Key()})
		wantCode(t, err, domain.ErrValidation)
		if !strings.Contains(err.Error(), "write-off option") {
			t.Fatalf("error does not point to the write-off option: %v", err)
		}
	}
	// an ordinary correction credit stays legal
	tu.Must(o.Svc.CreateAdjustment(o.Ctx, o.admin, o.net.ID, service.AdjustInput{MemberID: o.aM.ID, Amount: 100,
		Direction: service.AdjustCredit, Reason: "correction of a double charge", IdempotencyKey: o.Key()}))
}

// GOV-018 review L2: a write-off carries no related transaction.
func TestWriteOffRejectsRelatedTransaction(t *testing.T) {
	o := newWO(t, true)
	tx := o.Trade(o.net.ID, o.a, o.b, o.aM, o.bM, 10)
	_, err := o.Svc.WriteOff(o.Ctx, o.admin, o.net.ID, service.AdjustInput{MemberID: o.aM.ID, Amount: 10, Reason: "x",
		RelatedTxID: tx.ID, IdempotencyKey: o.Key()})
	wantCode(t, err, domain.ErrValidation)
}

// GOV-018 review L1: a write-off posted by the only administrator does not
// count against the 24 h rolling cap (D14).
func TestWriteOffDoesNotCountAgainstRollingCap(t *testing.T) {
	o := newWO(t, false)
	tu.Must(o.writeOff(o.admin, 900, "unrecoverable"))
	_, a2M := o.Member(o.admin, o.net, "admin2@example.org")
	tu.Must(0, o.Svc.AssignRole(o.Ctx, domain.SystemActor("fixture"), o.net.ID, a2M.ID, domain.RoleAdmin))
	n := tu.Must(o.Svc.GetNetwork(o.Ctx, o.admin, o.net.ID))
	pol := n.Policy
	pol.DualControlThreshold = 1000
	tu.Must(o.Svc.UpdatePolicy(o.Ctx, o.admin, o.net.ID, service.PolicyChange{Policy: pol, Reason: "dual control", IdempotencyKey: o.Key()}))
	tu.Must(o.Svc.CreateAdjustment(o.Ctx, o.admin, o.net.ID, service.AdjustInput{MemberID: o.bM.ID, Amount: 1000,
		Direction: service.AdjustCredit, Reason: "correction", IdempotencyKey: o.Key()}))
}
