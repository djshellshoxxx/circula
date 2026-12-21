package service_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// E10: the administrator dispute aggregate counts each real status, the
// reversals ordered by decisions and the live disputes past their response
// deadline and decision target, from live data, for administrators only.
func TestAdminDisputeSummary(t *testing.T) {
	w := newWorld(t, func(p *domain.Policy) { p.DisputeWindowDays = 365 })
	empty := tu.Must(w.Svc.AdminDisputeSummary(w.Ctx, w.admin, w.net.ID))
	if empty.Total() != 0 || empty.Reversals != 0 || empty.ResponseOverdue != 0 || empty.DecisionOverdue != 0 {
		t.Fatalf("empty network summary = %+v", empty)
	}

	var ds []*domain.Dispute
	for i := 0; i < 4; i++ {
		tx := w.Trade(w.net.ID, w.a, w.b, w.aM, w.bM, int64(100+i))
		ds = append(ds, tu.Must(w.open(w.a, tx.ID)))
	}
	rev, _ := w.reviewer()
	tu.Must(w.Svc.StartDisputeReview(w.Ctx, rev, w.net.ID, ds[1].ID))
	tu.Must(w.Svc.WithdrawDispute(w.Ctx, w.a, w.net.ID, ds[2].ID))
	tu.Must(w.Svc.ResolveDispute(w.Ctx, w.admin, w.net.ID, service.ResolveInput{DisputeID: ds[3].ID,
		Outcome: domain.OutcomeUpheld, Rationale: "not delivered", WaiveResponse: true, WaiveReason: "clear", IdempotencyKey: w.Key()}))

	got := tu.Must(w.Svc.AdminDisputeSummary(w.Ctx, w.admin, w.net.ID))
	want := service.DisputeSummary{Open: 1, UnderReview: 1, Withdrawn: 1, Resolved: 1, Reversals: 1}
	got.AsOf = time.Time{}
	if *got != want {
		t.Fatalf("summary = %+v, want %+v", *got, want)
	}

	// Silence decides nothing; it only ages the two live disputes.
	w.Clock.Advance(120 * 24 * time.Hour)
	aged := tu.Must(w.Svc.AdminDisputeSummary(w.Ctx, w.admin, w.net.ID))
	if aged.ResponseOverdue != 2 || aged.DecisionOverdue != 2 || aged.Open != 1 || aged.UnderReview != 1 {
		t.Fatalf("aged summary = %+v", *aged)
	}

	// Members, including parties, are refused.
	for _, a := range []domain.Actor{w.a, w.b} {
		_, err := w.Svc.AdminDisputeSummary(w.Ctx, a, w.net.ID)
		wantCode(t, err, domain.ErrForbidden)
	}
}
