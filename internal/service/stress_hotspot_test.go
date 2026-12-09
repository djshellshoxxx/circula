package service_test

import (
	"fmt"
	"math/rand"
	"sync"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// Hot-spot contention: a few members trade with each other from many
// goroutines against a tight credit limit. Every accepted trade is recorded by
// the worker that saw it complete; the final balance of each member must equal
// the sum of those recorded effects (no lost or double-applied update), no
// balance may breach its limit, the network must sum to zero, and VerifyLedger
// must be clean.
func TestStressHotspotBalancesMatchRecordedTrades(t *testing.T) {
	const limit = 5000
	w := newWorld(t, func(p *domain.Policy) { p.DefaultCreditLimit = limit })
	type party struct {
		actor domain.Actor
		m     *domain.Member
	}
	ps := []party{{w.a, w.aM}, {w.b, w.bM}}
	for i := 0; i < 4; i++ {
		a, m := w.Member(w.admin, w.net, fmt.Sprintf("hot%d@example.org", i))
		ps = append(ps, party{a, m})
	}
	byID := map[string]party{}
	for _, p := range ps {
		byID[p.m.ID] = p
	}

	var mu sync.Mutex
	want := map[string]int64{} // member id -> expected balance
	var wg sync.WaitGroup
	workers, ops := 8, stressScale(90)
	start := make(chan struct{})
	for wi := 0; wi < workers; wi++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seed := int64(wi) + 7
			rng := rand.New(rand.NewSource(seed))
			<-start
			for i := 0; i < ops; i++ {
				me := ps[rng.Intn(len(ps))]
				other := ps[rng.Intn(len(ps))]
				if other.m.ID == me.m.ID {
					continue
				}
				dir := service.ProposerPays
				if rng.Intn(2) == 0 {
					dir = service.ProposerIsPaid
				}
				amt := 1 + rng.Int63n(2500)
				tx, err := w.Svc.ProposeTransaction(w.Ctx, me.actor, w.net.ID, service.ProposeInput{
					CounterpartyID: other.m.ID, Direction: dir, Amount: amt, IdempotencyKey: fmt.Sprintf("hs-p-%d-%d", wi, i)})
				noServerFault(t, fmt.Sprintf("seed %d propose", seed), err)
				if err != nil {
					continue
				}
				done, err := w.Svc.AcceptTransaction(w.Ctx, other.actor, w.net.ID, service.TxRef{TxID: tx.ID, IdempotencyKey: fmt.Sprintf("hs-a-%d-%d", wi, i)})
				noServerFault(t, fmt.Sprintf("seed %d accept", seed), err)
				if err != nil {
					continue
				}
				if done.Status != domain.TxCompleted || done.Amount != amt {
					t.Errorf("seed %d: accepted trade came back %s amount %d, want completed %d", seed, done.Status, done.Amount, amt)
					continue
				}
				mu.Lock()
				want[done.PayerMemberID] -= done.Amount
				want[done.PayeeMemberID] += done.Amount
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()

	var completed int
	for id, p := range byID {
		got := tu.Must(w.Svc.GetBalance(w.Ctx, p.actor, w.net.ID)).Balance
		if got != want[id] {
			t.Errorf("member %s balance %d, recorded trades say %d (lost or doubled update)", id, got, want[id])
		}
		if got < -limit {
			t.Errorf("member %s balance %d breaches limit %d", id, got, limit)
		}
		if want[id] != 0 {
			completed++
		}
	}
	if completed == 0 {
		t.Error("no trade completed; generator is too weak")
	}
	sumInvariants(t, w, "hotspot")
	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("verify: %v", rep.Findings)
	}
}
