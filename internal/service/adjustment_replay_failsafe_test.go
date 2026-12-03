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
}
