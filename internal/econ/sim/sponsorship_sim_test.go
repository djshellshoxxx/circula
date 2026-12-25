package sim

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/djshellshoxxx/circula/internal/econ"
)

// Test fixture policy only; NOT approved production policy.
func simSponsorshipPolicy() econ.SponsorshipPolicy {
	return econ.SponsorshipPolicy{
		Version: "sim-fixture-v1",
		DegreeWeightsBP: econ.DegreeWeightsBP{
			Hop1:          2500,
			Hop2:          5000,
			Hop3Plus:      7500,
			AnonymousPool: 10000,
		},
		MinDistinctRecipients:        2,
		MaxSingleRecipientShareBP:    6000,
		RepeatPairDecayNum:           1,
		RepeatPairDecayDen:           2,
		MaxPairSponsorshipsPerWindow: 3,
		MaxCycleLength:               4,
		MinSponsorSettledTrades:      2,
		MinSponsorAccountDays:        10,
		AllowProbationarySponsor:     false,
		AllowProbationaryRecipient:   true,
		ListingParticipationWeightBP: 2000,
		PointsPerTrustBP:             100,
		MaxTrustUpliftBP:             500,
	}
}

type simLedger struct {
	balances map[string]int64
}

func newSimLedger() *simLedger {
	return &simLedger{balances: make(map[string]int64)}
}

func (l *simLedger) post(t *testing.T, from, to string, amount int64) {
	t.Helper()
	if amount < 0 {
		t.Fatalf("negative posting amount %d", amount)
	}
	var err error
	l.balances[from], err = checkedSub(l.balances[from], amount)
	if err != nil {
		t.Fatalf("overflow debiting %s: %v", from, err)
	}
	l.balances[to], err = checkedAdd(l.balances[to], amount)
	if err != nil {
		t.Fatalf("overflow crediting %s: %v", to, err)
	}
	l.assertZeroSum(t)
}

func (l *simLedger) assertZeroSum(t *testing.T) {
	t.Helper()
	var sum int64
	var err error
	for _, bal := range l.balances {
		sum, err = checkedAdd(sum, bal)
		if err != nil {
			t.Fatalf("overflow summing ledger: %v", err)
		}
	}
	if sum != 0 {
		t.Fatalf("double-entry invariant broken: ledger sum = %d", sum)
	}
}

func runDiverseAndPoolScenario(t *testing.T, seed int64) (econ.SponsorWindowSummary, econ.SponsorWindowSummary, int) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	p := simSponsorshipPolicy()
	l := newSimLedger()
	const creditLimit int64 = 2000
	const tradeAmount int64 = 1000

	sponsors := []string{"sponsor-diverse", "sponsor-pool"}
	indebted := []string{"honest-0", "honest-1", "honest-2", "honest-3", "honest-4", "honest-5"}

	// Seed balances solely through double-entry trades so total sum is 0 from start.
	for _, r := range indebted {
		l.post(t, r, "sponsor-diverse", 1000)
		l.post(t, r, "sponsor-pool", 1000)
	}
	// Every indebted member now sits at -creditLimit (-2000) and cannot buy.
	for _, r := range indebted {
		if l.balances[r]-tradeAmount >= -creditLimit {
			t.Fatalf("%s unexpectedly able to buy before sponsorship: bal=%d", r, l.balances[r])
		}
	}

	var events []econ.SponsorshipEvent
	evSeq := 0
	nextID := func() string {
		evSeq++
		return fmt.Sprintf("sp-%d", evSeq)
	}

	// sponsor-diverse helps honest-0, honest-1, honest-2 with varied hops.
	hops := []econ.DegreeBucket{econ.DegreeHop2, econ.DegreeHop3Plus, econ.DegreeHop2}
	for i := 0; i < 3; i++ {
		recip := indebted[i]
		amount := int64(1000 + rng.Intn(500)) // deterministic across runs
		avail := l.balances[sponsors[0]]
		if avail < 0 {
			avail = 0
		}
		ev := econ.SponsorshipEvent{
			ID:                          nextID(),
			Sponsor:                     sponsors[0],
			Recipient:                   recip,
			AmountMinor:                 amount,
			RecipientBalanceBeforeMinor: l.balances[recip],
			SponsorAvailableMinor:       avail,
			Degree:                      hops[i],
			SponsorSettledTrades:        5,
			SponsorAccountDays:          30,
			WindowDay:                   i + 1,
		}
		d, err := econ.EvaluateSponsorship(p, ev, events)
		if err != nil {
			t.Fatalf("evaluate diverse: %v", err)
		}
		if !d.Allowed || d.SponsorDebitMinor != d.DebtRepaidMinor || d.RecipientBalanceAfter > 0 {
			t.Fatalf("bad diverse decision: %+v", d)
		}
		l.post(t, ev.Sponsor, ev.Recipient, d.DebtRepaidMinor)
		if l.balances[recip] != d.RecipientBalanceAfter {
			t.Fatalf("recipient balance mismatch: got %d want %d", l.balances[recip], d.RecipientBalanceAfter)
		}
		events = append(events, ev)
	}

	// sponsor-pool contributes via anonymous pool; pool assigns indebted members honest-3..5.
	for i := 3; i < 6; i++ {
		recip := indebted[i]
		amount := int64(1200 + rng.Intn(400))
		avail := l.balances[sponsors[1]]
		if avail < 0 {
			avail = 0
		}
		ev := econ.SponsorshipEvent{
			ID:                          nextID(),
			Sponsor:                     sponsors[1],
			Recipient:                   "",
			AmountMinor:                 amount,
			RecipientBalanceBeforeMinor: l.balances[recip],
			SponsorAvailableMinor:       avail,
			Degree:                      econ.DegreeAnonymousPool,
			SponsorSettledTrades:        5,
			SponsorAccountDays:          30,
			WindowDay:                   i + 1,
		}
		d, err := econ.EvaluateSponsorship(p, ev, events)
		if err != nil {
			t.Fatalf("evaluate pool: %v", err)
		}
		if !d.Allowed || d.SponsorDebitMinor != d.DebtRepaidMinor || d.RecipientBalanceAfter > 0 {
			t.Fatalf("bad pool decision: %+v", d)
		}
		if d.ReciprocalDetected || d.CycleDetected {
			t.Fatalf("anonymous pool flagged for reciprocity/cycle: %+v", d)
		}
		l.post(t, ev.Sponsor, recip, d.DebtRepaidMinor)
		events = append(events, ev)
	}

	// Previously blocked indebted members can now resume buying.
	resumedTrades := 0
	for _, r := range indebted {
		if l.balances[r]-tradeAmount >= -creditLimit {
			l.post(t, r, sponsors[0], tradeAmount)
			resumedTrades++
		}
	}

	bd := &econ.ScoreBreakdown{Listings: 4, ListingPoints: 20, Trades: 5, TradePoints: 200, Total: 220}
	sumDiv, err := econ.ScoreSponsorWindow(p, sponsors[0], events, bd)
	if err != nil {
		t.Fatal(err)
	}
	sumPool, err := econ.ScoreSponsorWindow(p, sponsors[1], events, bd)
	if err != nil {
		t.Fatal(err)
	}
	return sumDiv, sumPool, resumedTrades
}

func TestSponsorshipSimDiverseAndPoolClearDebt(t *testing.T) {
	const seed int64 = 20261224
	t.Logf("seed=%d", seed)

	div1, pool1, resumed1 := runDiverseAndPoolScenario(t, seed)
	div2, pool2, resumed2 := runDiverseAndPoolScenario(t, seed)
	if !reflect.DeepEqual(div1, div2) || !reflect.DeepEqual(pool1, pool2) || resumed1 != resumed2 {
		t.Fatalf("simulation is not deterministic")
	}
	if resumed1 != 6 {
		t.Fatalf("expected all 6 indebted honest members to resume trading, got %d", resumed1)
	}
	p := simSponsorshipPolicy()
	for name, s := range map[string]econ.SponsorWindowSummary{"diverse": div1, "pool": pool1} {
		if !s.DiversityMet || s.WeightedCreditPoints <= 0 || s.TrustUpliftBP <= 0 || s.TrustUpliftBP > p.MaxTrustUpliftBP {
			t.Fatalf("%s unexpected summary: %+v", name, s)
		}
		if s.ReciprocalEvents != 0 || s.CycleEvents != 0 {
			t.Fatalf("%s unexpectedly flagged: %+v", name, s)
		}
	}
}

func TestSponsorshipSimRingsEarnZeroTrustUplift(t *testing.T) {
	const seed int64 = 314159
	t.Logf("seed=%d", seed)
	p := simSponsorshipPolicy()
	l := newSimLedger()

	rings := []struct {
		name  string
		nodes []string
		decoy string
	}{
		{"ring2", []string{"r2-a", "r2-b"}, ""},
		{"ring3", []string{"r3-a", "r3-b", "r3-c"}, ""},
		{"ring4", []string{"r4-a", "r4-b", "r4-c", "r4-d"}, ""},
		{"ring3-decoy", []string{"d3-a", "d3-b", "d3-c"}, "d3-honest"},
	}

	var events []econ.SponsorshipEvent
	seq := 0
	for _, ring := range rings {
		// Fund sponsors through a zero-sum sink account while placing recipients in debt.
		for _, n := range ring.nodes {
			// Net balance of each ring node starts at -500 via recipient debt; give sponsor side
			// positive balance on a separate leg? Use an external counterparty holding debt +2000/-2000
			// so we test ring mechanics cleanly: each node owes 1000 to an external clearing account,
			// while we track available balance independently from an already-earned balance pool.
			l.post(t, n, "ring-external-pool", 1000)
		}
		if ring.decoy != "" {
			l.post(t, ring.decoy, "ring-external-pool", 1000)
		}

		for i, from := range ring.nodes {
			to := ring.nodes[(i+1)%len(ring.nodes)]
			seq++
			ev := econ.SponsorshipEvent{
				ID:                          fmt.Sprintf("ring-%s-%d", ring.name, seq),
				Sponsor:                     from,
				Recipient:                   to,
				AmountMinor:                 500,
				RecipientBalanceBeforeMinor: l.balances[to],
				SponsorAvailableMinor:       2000, // backed by external pool transfer below
				Degree:                      econ.DegreeHop1,
				SponsorSettledTrades:        5,
				SponsorAccountDays:          20,
				WindowDay:                   i + 1,
			}
			// Pull funds from ring-external-pool so sponsor pays in zero-sum double entry.
			l.post(t, "ring-external-pool", from, ev.AmountMinor)
			d, err := econ.EvaluateSponsorship(p, ev, nil)
			if err != nil {
				t.Fatalf("%s eval err: %v", ring.name, err)
			}
			if !d.Allowed || d.RecipientBalanceAfter > 0 || d.SponsorDebitMinor != d.DebtRepaidMinor {
				t.Fatalf("%s bad event decision: %+v", ring.name, d)
			}
			l.post(t, from, to, d.DebtRepaidMinor)
			events = append(events, ev)
		}

		if ring.decoy != "" {
			from := ring.nodes[0]
			seq++
			ev := econ.SponsorshipEvent{
				ID:                          fmt.Sprintf("ring-%s-decoy-%d", ring.name, seq),
				Sponsor:                     from,
				Recipient:                   ring.decoy,
				AmountMinor:                 500,
				RecipientBalanceBeforeMinor: l.balances[ring.decoy],
				SponsorAvailableMinor:       1000,
				Degree:                      econ.DegreeHop3Plus,
				SponsorSettledTrades:        5,
				SponsorAccountDays:          20,
				WindowDay:                   10,
			}
			l.post(t, "ring-external-pool", from, ev.AmountMinor)
			d, err := econ.EvaluateSponsorship(p, ev, nil)
			if err != nil {
				t.Fatal(err)
			}
			l.post(t, from, ring.decoy, d.DebtRepaidMinor)
			events = append(events, ev)
		}
	}

	for _, ring := range rings {
		for _, node := range ring.nodes {
			sum, err := econ.ScoreSponsorWindow(p, node, events, nil)
			if err != nil {
				t.Fatalf("%s %s score err: %v", ring.name, node, err)
			}
			if sum.WeightedCreditPoints != 0 || sum.TrustUpliftBP != 0 {
				t.Fatalf("%s %s ring earned credit: %+v", ring.name, node, sum)
			}
			if len(ring.nodes) == 2 && sum.ReciprocalEvents == 0 {
				t.Fatalf("%s %s missing reciprocal flag: %+v", ring.name, node, sum)
			}
			if len(ring.nodes) >= 3 && sum.CycleEvents == 0 {
				t.Fatalf("%s %s missing cycle flag: %+v", ring.name, node, sum)
			}
		}
	}
}

func TestSponsorshipSimExcessNeverPushesPositive(t *testing.T) {
	const seed int64 = 42001
	t.Logf("seed=%d", seed)
	rng := rand.New(rand.NewSource(seed))
	p := simSponsorshipPolicy()
	l := newSimLedger()

	const numMembers = 16
	members := make([]string, numMembers)
	for i := 0; i < numMembers; i++ {
		members[i] = fmt.Sprintf("m-%02d", i)
	}
	// Create varied negative, zero, and positive balances while keeping sum == 0.
	for i := 0; i < numMembers; i += 2 {
		amt := int64(rng.Intn(4000))
		l.post(t, members[i], members[i+1], amt)
	}

	degs := []econ.DegreeBucket{econ.DegreeHop1, econ.DegreeHop2, econ.DegreeHop3Plus, econ.DegreeAnonymousPool}
	var allowedCount, noDebtDenied int
	for step := 1; step <= 500; step++ {
		si := rng.Intn(numMembers)
		ri := rng.Intn(numMembers)
		deg := degs[rng.Intn(len(degs))]
		amount := int64(1 + rng.Intn(10000))
		avail := l.balances[members[si]]
		if avail < 0 {
			avail = 0
		}
		recipBefore := l.balances[members[ri]]
		recipient := members[ri]
		if deg == econ.DegreeAnonymousPool {
			recipient = ""
		}

		ev := econ.SponsorshipEvent{
			ID:                          fmt.Sprintf("ex-%d", step),
			Sponsor:                     members[si],
			Recipient:                   recipient,
			AmountMinor:                 amount,
			RecipientBalanceBeforeMinor: recipBefore,
			SponsorAvailableMinor:       avail,
			Degree:                      deg,
			SponsorSettledTrades:        5,
			SponsorAccountDays:          30,
			WindowDay:                   step % 30,
		}
		d, err := econ.EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatalf("step %d error: %v", step, err)
		}
		if d.SponsorDebitMinor != d.DebtRepaidMinor {
			t.Fatalf("step %d double-entry mismatch: %+v", step, d)
		}
		if d.Allowed {
			allowedCount++
			if recipBefore >= 0 {
				t.Fatalf("step %d allowed sponsorship for non-debt balance %d", step, recipBefore)
			}
			if d.RecipientBalanceAfter > 0 {
				t.Fatalf("step %d pushed recipient balance positive: %d -> %d", step, recipBefore, d.RecipientBalanceAfter)
			}
			if d.ExcessRejectedMinor != amount-d.DebtRepaidMinor {
				t.Fatalf("step %d wrong excess rejected: %+v", step, d)
			}
			l.post(t, members[si], members[ri], d.DebtRepaidMinor)
			if l.balances[members[ri]] > 0 {
				t.Fatalf("step %d ledger balance turned positive: %d", step, l.balances[members[ri]])
			}
		} else if d.Reason == econ.ReasonNoEligibleDebt {
			noDebtDenied++
			if d.DebtRepaidMinor != 0 || d.SponsorDebitMinor != 0 {
				t.Fatalf("step %d denied event moved money: %+v", step, d)
			}
		}
	}
	if allowedCount == 0 || noDebtDenied == 0 {
		t.Fatalf("simulation lacked coverage: allowed=%d noDebtDenied=%d", allowedCount, noDebtDenied)
	}
}

func TestPromoGrantSimBudgetNeverExceeded(t *testing.T) {
	const seed int64 = 9001
	t.Logf("seed=%d", seed)

	for _, debtOnly := range []bool{true, false} {
		t.Run(fmt.Sprintf("debtOnly=%v", debtOnly), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			p := econ.PromoGrantPolicy{
				Version:             "sim-promo-v1",
				CampaignID:          "sim-camp-1",
				PerMemberCapMinor:   1000,
				MinCompletedTrades:  2,
				MinDistinctPartners: 2,
				DebtRepaymentOnly:   debtOnly,
				AllowProbationary:   false,
			}
			const budgetLimit int64 = 10000
			budget := &econ.Budget{Limit: budgetLimit}
			l := newSimLedger()

			const numMembers = 30
			members := make([]string, numMembers)
			granted := make(map[string]int64)
			trades := make(map[string]int64)
			partners := make(map[string]int64)
			prob := make(map[string]bool)
			for i := 0; i < numMembers; i++ {
				m := fmt.Sprintf("pm-%02d", i)
				members[i] = m
				trades[m] = int64(rng.Intn(6))
				partners[m] = int64(rng.Intn(5))
				prob[m] = rng.Intn(5) == 0
			}
			// Zero-sum initial member debt/credit distribution.
			for i := 0; i < numMembers; i += 2 {
				l.post(t, members[i], members[i+1], int64(500+rng.Intn(1500)))
			}

			var committedOps, rolledBackOps, dryRunOps int
			for step := 1; step <= 200; step++ {
				m := members[rng.Intn(numMembers)]
				reqAmt := int64(rng.Intn(1500))
				dryRun := rng.Intn(10) == 0
				balBefore := l.balances[m]

				req := econ.PromoGrantRequest{
					MemberID:                  m,
					RequestedMinor:            reqAmt,
					MemberAlreadyGrantedMinor: granted[m],
					MemberBalanceMinor:        balBefore,
					CompletedTrades:           trades[m],
					DistinctPartners:          partners[m],
					Probationary:              prob[m],
					DryRun:                    dryRun,
				}
				d, err := econ.EvaluatePromoGrant(p, req, budget)
				if err != nil {
					t.Fatalf("step %d error: %v", step, err)
				}
				if !budget.Valid() || budget.Committed+budget.Spent > budgetLimit {
					t.Fatalf("step %d budget violated: %+v", step, *budget)
				}
				if d.CampaignDebitMinor != d.MemberCreditMinor || d.CampaignDebitMinor != d.GrantedMinor {
					t.Fatalf("step %d double-entry mismatch: %+v", step, d)
				}
				if d.Allowed && debtOnly && d.MemberBalanceAfter > 0 {
					t.Fatalf("step %d debt-only grant pushed balance positive: %+v", step, d)
				}
				if dryRun {
					dryRunOps++
					if d.Reserved {
						t.Fatalf("step %d dry run reserved budget", step)
					}
					continue
				}
				if !d.Allowed {
					continue
				}
				if rng.Intn(4) == 0 {
					if err := econ.RollbackPromoGrant(budget, d.GrantedMinor); err != nil {
						t.Fatalf("step %d rollback failed: %v", step, err)
					}
					rolledBackOps++
				} else {
					if err := econ.CommitPromoGrant(budget, d.GrantedMinor); err != nil {
						t.Fatalf("step %d commit failed: %v", step, err)
					}
					l.post(t, "campaign-reserve", m, d.GrantedMinor)
					granted[m] += d.GrantedMinor
					committedOps++
				}

				if granted[m] > p.PerMemberCapMinor {
					t.Fatalf("step %d member %s exceeded cap: %d > %d", step, m, granted[m], p.PerMemberCapMinor)
				}
				if -l.balances["campaign-reserve"] != budget.Spent {
					t.Fatalf("step %d campaign ledger %d != budget spent %d", step, -l.balances["campaign-reserve"], budget.Spent)
				}
			}

			if budget.Spent > budgetLimit || budget.Committed != 0 {
				t.Fatalf("final budget invalid: %+v", *budget)
			}
			if committedOps == 0 || rolledBackOps == 0 || dryRunOps == 0 {
				t.Fatalf("coverage missing: committed=%d rolledBack=%d dryRun=%d", committedOps, rolledBackOps, dryRunOps)
			}
			l.assertZeroSum(t)
		})
	}
}
