package store_test

import (
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// E10: DisputeCounts groups one network's disputes by real status, counts
// decided reversals separately from dismissals, and ignores other networks.
func TestDisputeCountsByStatusAndNetwork(t *testing.T) {
	e := testutil.NewEnv(t)
	admin := e.Person("admin")
	net, _ := e.Network(admin, "counts", nil)
	other, _ := e.Network(admin, "elsewhere", nil)
	a, aM := e.Member(admin, net, "alice")
	b, bM := e.Member(admin, net, "bob")
	oa, oaM := e.Member(admin, other, "olive")
	ob, obM := e.Member(admin, other, "omar")

	open := func(netID string, by domain.Actor, tx *domain.Transaction) *domain.Dispute {
		t.Helper()
		d, err := e.Svc.OpenDispute(e.Ctx, by, netID, service.OpenDisputeInput{TxID: tx.ID, Category: "not_delivered",
			Statement: "never arrived", IdempotencyKey: e.Key()})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	decide := func(d *domain.Dispute, o domain.DisputeOutcome) {
		t.Helper()
		if _, err := e.Svc.ResolveDispute(e.Ctx, admin, net.ID, service.ResolveInput{DisputeID: d.ID, Outcome: o,
			Rationale: "reviewed", WaiveResponse: true, WaiveReason: "clear", IdempotencyKey: e.Key()}); err != nil {
			t.Fatal(err)
		}
	}
	counts := func(netID string) store.DisputeCounts {
		t.Helper()
		var c store.DisputeCounts
		if err := e.Store.View(e.Ctx, func(tx store.Tx) (err error) {
			c, err = tx.(store.DisputeCountRepo).DisputeCounts(netID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := counts(net.ID); c != (store.DisputeCounts{}) {
		t.Fatalf("empty network counts = %+v", c)
	}

	open(net.ID, a, e.Trade(net.ID, a, b, aM, bM, 100)) // stays open
	withdrawn := open(net.ID, a, e.Trade(net.ID, a, b, aM, bM, 110))
	if _, err := e.Svc.WithdrawDispute(e.Ctx, a, net.ID, withdrawn.ID); err != nil {
		t.Fatal(err)
	}
	decide(open(net.ID, a, e.Trade(net.ID, a, b, aM, bM, 120)), domain.OutcomeDismissed)
	decide(open(net.ID, a, e.Trade(net.ID, a, b, aM, bM, 130)), domain.OutcomeUpheld)
	open(other.ID, oa, e.Trade(other.ID, oa, ob, oaM, obM, 140))

	want := store.DisputeCounts{Open: 1, Resolved: 2, Withdrawn: 1, Reversals: 1}
	if c := counts(net.ID); c != want {
		t.Fatalf("counts = %+v, want %+v", c, want)
	}
	if c := counts(other.ID); c != (store.DisputeCounts{Open: 1}) {
		t.Fatalf("other network counts = %+v", c)
	}
}
