package service_test

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

// QA-011: concurrent opposing and overlapping trades against a real SQLite
// store lose zero updates, conserve exact zero-sum balances, pass VerifyLedger,
// and never breach any member's credit limit.
func TestQA011LedgerPostingContention(t *testing.T) {
	const limit = int64(2500)
	w := newWorld(t, func(p *domain.Policy) {
		p.DefaultCreditLimit = limit
		p.MaxTxAmount = limit
	})

	type memberParty struct {
		actor  domain.Actor
		member *domain.Member
	}
	parties := []memberParty{
		{w.a, w.aM},
		{w.b, w.bM},
	}
	for i := 0; i < 2; i++ {
		act, mem := w.Member(w.admin, w.net, fmt.Sprintf("qa011-m%d@example.org", i))
		parties = append(parties, memberParty{act, mem})
	}

	// Build opposing and overlapping edges across the 4-member ring and diagonals.
	type tradeSpec struct {
		payer, payee memberParty
		amount       int64
	}
	var specs []tradeSpec
	reps := stressScale(6)
	if reps < 2 {
		reps = 2
	}
	for r := 0; r < reps; r++ {
		for i := range parties {
			for j := range parties {
				if i == j {
					continue
				}
				amt := int64(300 + ((i*7 + j*3 + r*5) % 500))
				specs = append(specs, tradeSpec{payer: parties[i], payee: parties[j], amount: amt})
			}
		}
	}

	// Track expected net balance change from every trade that actually committed.
	var mu sync.Mutex
	expectedDelta := map[string]int64{}
	var accepted atomic.Int64
	var keySeq atomic.Int64
	nextKey := func(prefix string) string {
		return fmt.Sprintf("qa011-%s-%d", prefix, keySeq.Add(1))
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for idx, sp := range specs {
		wg.Add(1)
		go func(i int, s tradeSpec) {
			defer wg.Done()
			<-start
			tx, err := w.Svc.ProposeTransaction(w.Ctx, s.payer.actor, w.net.ID, service.ProposeInput{
				CounterpartyID: s.payee.member.ID,
				Direction:      service.ProposerPays,
				Amount:         s.amount,
				IdempotencyKey: nextKey("p"),
			})
			noServerFault(t, fmt.Sprintf("propose-%d", i), err)
			if err != nil {
				return
			}
			_, err = w.Svc.AcceptTransaction(w.Ctx, s.payee.actor, w.net.ID, service.TxRef{
				TxID:           tx.ID,
				IdempotencyKey: nextKey("a"),
			})
			noServerFault(t, fmt.Sprintf("accept-%d", i), err)
			if err != nil {
				return
			}
			accepted.Add(1)
			mu.Lock()
			expectedDelta[s.payer.member.ID] -= s.amount
			expectedDelta[s.payee.member.ID] += s.amount
			mu.Unlock()
		}(idx, sp)
	}
	close(start)
	wg.Wait()

	if accepted.Load() == 0 {
		t.Fatal("no trades committed under contention")
	}

	// Independent raw SQL check: cached balances match expected committed deltas,
	// match raw entry sums, never breach -limit, and sum to exactly zero.
	rows, err := w.Store.DB().Query(`
		SELECT a.id, COALESCE(a.member_id, ''), a.is_system, a.balance,
		       COALESCE((SELECT SUM(e.amount) FROM entries e WHERE e.account_id = a.id), 0)
		FROM accounts a WHERE a.network_id = ?`, w.net.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	var totalBal, totalEntries int64
	for rows.Next() {
		var accID, memID string
		var isSys bool
		var bal, entrySum int64
		if err := rows.Scan(&accID, &memID, &isSys, &bal, &entrySum); err != nil {
			t.Fatal(err)
		}
		if bal != entrySum {
			t.Errorf("account %s cached balance %d != entry sum %d", accID, bal, entrySum)
		}
		if !isSys {
			if want := expectedDelta[memID]; bal != want {
				t.Errorf("member %s balance %d != expected delta %d (lost update)", memID, bal, want)
			}
			if bal < -limit {
				t.Errorf("member %s breached credit limit: balance=%d limit=%d", memID, bal, limit)
			}
		}
		totalBal += bal
		totalEntries += entrySum
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if totalBal != 0 || totalEntries != 0 {
		t.Fatalf("balance conservation violated: totalBal=%d totalEntries=%d", totalBal, totalEntries)
	}

	var completedCount int64
	if err := w.Store.DB().QueryRow(`SELECT COUNT(*) FROM transactions WHERE network_id = ? AND status = 'completed'`, w.net.ID).Scan(&completedCount); err != nil {
		t.Fatal(err)
	}
	if completedCount != accepted.Load() {
		t.Fatalf("completed tx count %d != accepted count %d", completedCount, accepted.Load())
	}

	if rep := tu.Must(w.Svc.VerifyLedger(w.Ctx, w.admin, w.net.ID)); !rep.OK {
		t.Fatalf("VerifyLedger failed: %v", rep.Findings)
	}
}
