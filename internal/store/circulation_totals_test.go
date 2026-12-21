package store_test

import (
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	"github.com/djshellshoxxx/circula/internal/testutil"
)

// E19: CirculationTotals counts only completed trades inside the window
// (inclusive start), sums exact minor units, reports the reversed part, counts
// each member once, and ignores proposals, reversals and other networks.
func TestCirculationTotalsWindowAndNetwork(t *testing.T) {
	e := testutil.NewEnv(t)
	admin := e.Person("admin")
	net, _ := e.Network(admin, "circ", nil)
	other, _ := e.Network(admin, "elsewhere", nil)
	a, aM := e.Member(admin, net, "alice")
	b, bM := e.Member(admin, net, "bob")
	c, cM := e.Member(admin, net, "carol")
	oa, oaM := e.Member(admin, other, "olive")
	ob, obM := e.Member(admin, other, "omar")

	totals := func(netID string, since time.Time) store.CirculationTotals {
		t.Helper()
		var got store.CirculationTotals
		if err := e.Store.View(e.Ctx, func(tx store.Tx) (err error) {
			got, err = tx.(store.CirculationRepo).CirculationTotals(netID, since)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	start := e.Clock.Now()
	if got := totals(net.ID, start.Add(-time.Hour)); got != (store.CirculationTotals{}) {
		t.Fatalf("empty network totals = %+v", got)
	}

	e.Trade(net.ID, a, b, aM, bM, 1000) // 10 days before the window start
	e.Clock.Advance(10 * 24 * time.Hour)
	boundary := e.Clock.Now()
	first := e.Trade(net.ID, a, b, aM, bM, 2500) // completes exactly at the window start
	e.Clock.Advance(time.Hour)
	e.Trade(net.ID, b, c, bM, cM, 700)
	e.Trade(other.ID, oa, ob, oaM, obM, 9999) // other network
	if _, err := e.Svc.ProposeTransaction(e.Ctx, c, net.ID, service.ProposeInput{CounterpartyID: aM.ID,
		Direction: service.ProposerPays, Amount: 400, IdempotencyKey: e.Key()}); err != nil { // never accepted
		t.Fatal(err)
	}
	if _, err := e.Svc.ReverseTransaction(e.Ctx, admin, net.ID, service.ReverseInput{TxID: first.ID, Amount: 600,
		Reason: "partial refund", IdempotencyKey: e.Key()}); err != nil {
		t.Fatal(err)
	}

	want := store.CirculationTotals{Trades: 2, Amount: 3200, Reversed: 600, Members: 3}
	if got := totals(net.ID, boundary); got != want {
		t.Fatalf("window totals = %+v, want %+v", got, want)
	}
	if got := totals(net.ID, boundary.Add(time.Millisecond)); got != (store.CirculationTotals{Trades: 1, Amount: 700, Members: 2}) {
		t.Fatalf("window just after the first trade = %+v", got)
	}
	if got := totals(net.ID, start.Add(-time.Hour)); got.Trades != 3 || got.Amount != 4200 {
		t.Fatalf("whole history = %+v", got)
	}
	if got := totals(other.ID, boundary); got != (store.CirculationTotals{Trades: 1, Amount: 9999, Members: 2}) {
		t.Fatalf("other network totals = %+v", got)
	}
}
