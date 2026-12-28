package service_test

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// An above-threshold request parks a pending adjustment under its idempotency
// key. Replaying the same key and payload through the single-step wrapper must
// still fail safe with approval-required, not return (nil, nil) as if posted.
func TestAdjustmentWrapperReplayOfPendingKeyFailsSafe(t *testing.T) {
	d := newDC(t)
	in := service.AdjustInput{MemberID: d.aM.ID, Amount: 5000, Direction: service.AdjustCredit,
		Reason: "correction", IdempotencyKey: d.Key()}
	res := tu.Must(d.Svc.CreateAdjustmentRequest(d.Ctx, d.admin, d.net.ID, in))
	if res.Pending == nil {
		t.Fatal("request above the threshold did not park a pending adjustment")
	}
	tx, err := d.Svc.CreateAdjustment(d.Ctx, d.admin, d.net.ID, in)
	wantCode(t, err, domain.ErrApprovalRequired)
	if tx != nil {
		t.Errorf("wrapper returned a transaction for a pending request: %+v", tx)
	}
	if d.balance(d.a).Balance != 0 {
		t.Error("replay posted")
	}
	if res.Balance != nil {
		t.Errorf("pending adjustment must not report a posted balance: %+v", res.Balance)
	}
}

// SVC-05: CreateAdjustmentRequest populates Balance inside the same unit of
// work for both fresh postings and idempotent replays, without emitting any
// account.viewed audit event.
func TestCreateAdjustmentRequestBalanceAndReplayNoExtraAudit(t *testing.T) {
	w := newWorld(t, nil)
	in := service.AdjustInput{
		MemberID:       w.bM.ID,
		Amount:         1000,
		Direction:      service.AdjustCredit,
		Reason:         "credit correction",
		IdempotencyKey: w.Key(),
	}
	first := tu.Must(w.Svc.CreateAdjustmentRequest(w.Ctx, w.admin, w.net.ID, in))
	if first.Tx == nil || first.Balance == nil || first.Balance.Balance != 1000 {
		t.Fatalf("first adjustment result = %+v (balance=%+v), want 1000", first, first.Balance)
	}
	replay := tu.Must(w.Svc.CreateAdjustmentRequest(w.Ctx, w.admin, w.net.ID, in))
	if replay.Tx == nil || replay.Tx.ID != first.Tx.ID {
		t.Fatalf("replay tx = %+v, want %s", replay.Tx, first.Tx.ID)
	}
	if replay.Balance == nil || replay.Balance.Balance != 1000 {
		t.Fatalf("replay balance = %+v, want 1000", replay.Balance)
	}
	if got := w.balance(w.b).Balance; got != 1000 {
		t.Fatalf("member balance = %d, want 1000", got)
	}
	views := tu.Must(w.Svc.ListAudit(w.Ctx, w.admin, w.net.ID, service.AuditQuery{Action: domain.ActAccountViewed}))
	if len(views) != 0 {
		t.Fatalf("CreateAdjustmentRequest emitted %d account.viewed audit events, want 0", len(views))
	}
}
