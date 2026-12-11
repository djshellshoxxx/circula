package sim

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/econ"
)

func base() Scenario {
	return Scenario{
		Version: 1, Name: "test", Seed: 1, Members: 100, Days: 90, ColludingBP: 2000, RingSize: 5, ChurnBP: 20,
		TradeBPPerDay: 1500, TradeAmount: 1000, CreditLimit: 50000, BaseReward: 100, BudgetPerDay: 10000,
		MemberDailyCap: 300, AbuseChecks: true, MinCounterparties: 2, PairLimit: 3,
		Adaptive: true, TargetParticipationBP: 3000, GainBP: 2000,
	}
}

func run(t *testing.T, s Scenario) Report {
	t.Helper()
	r, err := Run(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSameScenarioGivesByteEqualReports(t *testing.T) {
	a, b := run(t, base()), run(t, base())
	if !bytes.Equal(a.JSON(), b.JSON()) {
		t.Fatal("two runs of one scenario differ")
	}
	other := base()
	other.Seed = 2
	if bytes.Equal(a.JSON(), run(t, other).JSON()) {
		t.Fatal("a different seed gave the same world")
	}
	if a.ScenarioHash == run(t, other).ScenarioHash {
		t.Fatal("scenario hash ignores the seed")
	}
}

func TestZeroGainEqualsTheStaticBaseline(t *testing.T) {
	fixed := base()
	fixed.Adaptive = false
	zero := base()
	zero.GainBP = 0
	a, b := run(t, fixed), run(t, zero)
	a.Adaptive, b.Adaptive = false, false
	a.ScenarioHash, b.ScenarioHash = "", "" // the scenarios differ by design
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("zero gain differs from baseline:\n%s\n%s", a.JSON(), b.JSON())
	}
	if a.WeightMinBP != 10000 || a.WeightMaxBP != 10000 || a.WeightChanges != 0 {
		t.Fatalf("baseline weight moved: %+v", a)
	}
}

// The design's example: 100 members, 20 percent colluding, budget 10000 a day:
// spending stays inside the budget and the ledger never breaks.
func TestBudgetAndLedgerHoldWithCollusion(t *testing.T) {
	for _, adaptive := range []bool{false, true} {
		s := base()
		s.Adaptive = adaptive
		r := run(t, s)
		if !r.OK() {
			t.Fatalf("adaptive=%v violations: %v", adaptive, r.Violations)
		}
		if r.MaxDayRewards > s.BudgetPerDay || r.GrossRewards != r.HonestRewards+r.CollusionRewards {
			t.Fatalf("adaptive=%v: %+v", adaptive, r)
		}
		if r.CompletedTrades == 0 || r.GrossRewards == 0 {
			t.Fatalf("scenario did nothing: %+v", r)
		}
	}
}

// The abuse checks bound what a ring can farm: each ring edge earns at most
// PairLimit rewards a window, at the fixed baseline weight.
func TestAbuseChecksBoundRingRewards(t *testing.T) {
	on, off := base(), base()
	on.Adaptive, off.Adaptive = false, false
	off.AbuseChecks = false
	rOn, rOff := run(t, on), run(t, off)
	rings := int64(on.Members) * on.ColludingBP / econ.BPScale / int64(on.RingSize)
	windows := int64((on.Days + windowDays - 1) / windowDays)
	bound := rings * int64(on.RingSize) * int64(on.PairLimit) * windows * on.BaseReward
	if rOn.CollusionRewards > bound {
		t.Fatalf("ring rewards %d exceed the bound %d", rOn.CollusionRewards, bound)
	}
	if rOff.CollusionRewards <= rOn.CollusionRewards || rOn.DeferredRewards == 0 {
		t.Fatalf("checks had no effect: on=%d off=%d deferred=%d", rOn.CollusionRewards, rOff.CollusionRewards, rOn.DeferredRewards)
	}
	if rOn.HonestRewards == 0 {
		t.Fatal("the checks starved honest members")
	}
}

// In the model nobody goes below minus the credit limit, and trades
// that would are refused rather than posted.
func TestCreditLimitRefusesTradesInsteadOfOverdrawing(t *testing.T) {
	s := base()
	s.CreditLimit = 1500 // one and a half trades of headroom
	s.ColludingBP, s.Adaptive = 0, false
	r := run(t, s)
	if !r.OK() || r.RefusedTrades == 0 {
		t.Fatalf("%+v", r)
	}
	if r.MinMemberBalance < -s.CreditLimit {
		t.Fatalf("member reached %d, limit %d", r.MinMemberBalance, s.CreditLimit)
	}
}

// A breached guardrail stops the weight rising even while the target asks for
// more: scarce budget on one side, a flood of circular trades on the other.
func TestGuardrailsStopTheWeightRising(t *testing.T) {
	open := base()
	open.ColludingBP, open.TargetParticipationBP = 0, 6000
	if r := run(t, open); r.WeightMaxBP <= 10000 {
		t.Fatalf("control: weight never rose: %+v", r)
	}
	scarce := open
	scarce.BudgetPerDay, scarce.MemberDailyCap = 300, 300
	r := run(t, scarce)
	if r.WeightMaxBP != 10000 || r.BudgetDenials == 0 || !r.OK() {
		t.Fatalf("budget guardrail: %+v", r)
	}
	rings := base()
	rings.ColludingBP, rings.TargetParticipationBP = 6000, 9000
	r = run(t, rings)
	if r.WeightMaxBP != 10000 || r.DeferredRewards == 0 || !r.OK() {
		t.Fatalf("abuse guardrail: %+v", r)
	}
	rings.AbuseChecks = false // without the checks nothing flags the rings
	if r = run(t, rings); r.WeightMaxBP <= 10000 && r.WeightMinBP >= 10000 {
		t.Fatalf("control: weight never moved: %+v", r)
	}
}

// Found by this simulator: with a calendar pair window a ring earned again at
// every window boundary. With a rolling window a daily circular trade is
// flagged for good after PairLimit trades, so 90 days earn what 30 days earn.
func TestRingsDoNotEarnAgainWhenTheWindowTurns(t *testing.T) {
	short, long := base(), base()
	short.Adaptive, long.Adaptive = false, false
	short.Days, long.Days = 30, 90
	rs, rl := run(t, short), run(t, long)
	if rs.CollusionRewards == 0 {
		t.Fatalf("control: rings earned nothing: %+v", rs)
	}
	if rl.CollusionRewards != rs.CollusionRewards {
		t.Fatalf("rings earned %d in 30 days but %d in 90", rs.CollusionRewards, rl.CollusionRewards)
	}
}

// A member whose only counterparty so far is one other member is not yet
// eligible: on day one every ring member starts with a single counterparty.
func TestMaturityRuleDefersTradesWithASingleCounterparty(t *testing.T) {
	s := base()
	s.Adaptive, s.ColludingBP, s.Days, s.PairLimit = false, econ.BPScale, 1, 1000
	on, off := s, s
	off.MinCounterparties = 1 // rule off, pair limit out of reach
	rOn, rOff := run(t, on), run(t, off)
	if rOff.DeferredRewards != 0 || rOn.DeferredRewards == 0 || rOn.GrossRewards >= rOff.GrossRewards {
		t.Fatalf("on %+v off %+v", rOn, rOff)
	}
}

func TestInvariantsHoldAcrossSeedsAndScenarios(t *testing.T) {
	for seed := uint64(1); seed <= 20; seed++ {
		for _, tweak := range []func(*Scenario){
			func(s *Scenario) {},
			func(s *Scenario) { s.ColludingBP = 0 },
			func(s *Scenario) { s.BudgetPerDay = 150; s.MemberDailyCap = 100 }, // scarce budget
			func(s *Scenario) { s.ChurnBP = 300; s.TargetParticipationBP = 100 },
		} {
			s := base()
			s.Seed, s.Members, s.Days = seed, 60, 60
			tweak(&s)
			r := run(t, s)
			if !r.OK() {
				t.Fatalf("seed %d: %v", seed, r.Violations)
			}
			if r.CountedTrades+r.DeferredRewards != r.CompletedTrades {
				t.Fatalf("seed %d: trade accounting %+v", seed, r)
			}
			if r.WeightMinBP < 5000 || r.WeightMaxBP > 20000 || r.WeightChanges > s.Days || r.MaxDayRewards > s.BudgetPerDay {
				t.Fatalf("seed %d: %+v", seed, r)
			}
		}
	}
}

func TestControllerFollowsParticipationTarget(t *testing.T) {
	low, high := base(), base()
	low.ColludingBP, high.ColludingBP = 0, 0
	low.TargetParticipationBP = 6000 // far above what members do: weight should rise
	high.TargetParticipationBP = 50  // far below: weight should fall
	rl, rh := run(t, low), run(t, high)
	if rl.WeightFinalBP <= 10000 || rh.WeightFinalBP >= 10000 {
		t.Fatalf("rise %d, fall %d", rl.WeightFinalBP, rh.WeightFinalBP)
	}
	if rl.WeightFinalBP > 20000 || rh.WeightFinalBP < 5000 {
		t.Fatalf("bounds broken: %d %d", rl.WeightFinalBP, rh.WeightFinalBP)
	}
}

func TestAYearOfAThousandMembersStaysStable(t *testing.T) {
	if testing.Short() {
		t.Skip("long scenario")
	}
	s := base()
	s.Members, s.Days, s.BudgetPerDay, s.MemberDailyCap = 1000, 365, 20000, 300
	r := run(t, s)
	if !r.OK() || r.WeightMinBP < 5000 || r.WeightMaxBP > 20000 || r.MaxDayRewards > s.BudgetPerDay {
		t.Fatalf("%+v", r)
	}
}

// Deliberately broken accounting must be caught, with a reproduction.
func TestInjectedFaultsAreDetected(t *testing.T) {
	for _, fault := range []string{FaultSkipCreditLeg, FaultDoubleReward} {
		s := base()
		s.Fault = fault
		r := run(t, s)
		if r.OK() {
			t.Fatalf("%s went unnoticed", fault)
		}
		if !strings.Contains(r.Violations[0], "seed=1") || !strings.Contains(r.Violations[0], "day=") {
			t.Fatalf("%s: no reproduction in %q", fault, r.Violations[0])
		}
		if len(r.Violations) > 20 {
			t.Fatal("violation list is not bounded")
		}
	}
	clean := run(t, base())
	if !clean.OK() {
		t.Fatalf("control run has violations: %v", clean.Violations)
	}
}

func TestScenarioValidationAndLoading(t *testing.T) {
	bad := map[string]func(*Scenario){
		"version":        func(s *Scenario) { s.Version = 2 },
		"few members":    func(s *Scenario) { s.Members = 19 },
		"many members":   func(s *Scenario) { s.Members = MaxMembers + 1 },
		"no days":        func(s *Scenario) { s.Days = 0 },
		"long":           func(s *Scenario) { s.Days = MaxDays + 1 },
		"colluding>100%": func(s *Scenario) { s.ColludingBP = 10001 },
		"tiny ring":      func(s *Scenario) { s.RingSize = 2 },
		"ring > members": func(s *Scenario) { s.RingSize = s.Members + 1 },
		"zero amount":    func(s *Scenario) { s.TradeAmount = 0 },
		"huge money":     func(s *Scenario) { s.BudgetPerDay = maxMoney + 1 },
		"negative":       func(s *Scenario) { s.BaseReward = -1 },
		"gain":           func(s *Scenario) { s.GainBP = econ.MaxGainBP + 1 },
		"fault":          func(s *Scenario) { s.Fault = "other" },
	}
	for name, mut := range bad {
		s := base()
		mut(&s)
		if _, err := Run(s); err == nil {
			t.Errorf("%s: ran", name)
		}
	}
	f, err := os.Open("testdata/community-collusion.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	s, err := LoadScenario(f)
	if err != nil {
		t.Fatal(err)
	}
	if r := run(t, s); !r.OK() || r.MaxDayRewards > s.BudgetPerDay {
		t.Fatalf("shipped scenario: %+v", r)
	}
	for name, in := range map[string]string{
		"unknown field":  strings.Replace(`{"version":1,"members":100,"days":1,"trade_amount":1,"bogus":1}`, "1,\"bogus\"", "1,\"bogus\"", 1),
		"trailing data":  `{"version":1,"members":100,"days":1,"trade_amount":1}{}`,
		"not json":       `version: 1`,
		"invalid":        `{"version":1,"members":3,"days":1,"trade_amount":1}`,
		"too big":        `{"version":1,"members":100,"days":1,"trade_amount":1,"name":"` + strings.Repeat("a", maxFileBytes) + `"}`,
		"extra brace":    `{"version":1,"members":100,"days":1,"trade_amount":1}}`,
		"extra bracket":  `{"version":1,"members":100,"days":1,"trade_amount":1}]`,
		"counterparties": `{"version":1,"members":100,"days":1,"trade_amount":1,"min_counterparties":3}`,
	} {
		if _, err := LoadScenario(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := LoadScenario(strings.NewReader(`{"version":1,"members":100,"days":1,"trade_amount":1}`)); err != nil {
		t.Fatalf("minimal scenario refused: %v", err)
	}
}

func TestRngIsStableAndKeyedByItsInputs(t *testing.T) {
	// Pinned values: a change here changes every published seed.
	for _, c := range []struct {
		seed          uint64
		day, agent    int
		purpose, want uint64
	}{
		{1, 0, 1, 1, 9959998932681476353}, {1, 0, 1, 2, 9518062948273171431}, {1, 5, 7, 3, 2885055960372347586}, {20261211, 364, 99999, 1, 12295569433587283753},
	} {
		if got := rnd(c.seed, c.day, c.agent, c.purpose); got != c.want {
			t.Errorf("rnd(%d,%d,%d,%d) = %d, pinned %d", c.seed, c.day, c.agent, c.purpose, got, c.want)
		}
	}
	seen := map[uint64]bool{}
	for d := 0; d < 50; d++ {
		for a := 1; a < 50; a++ {
			for p := uint64(1); p < 4; p++ {
				seen[rnd(7, d, a, p)] = true
			}
		}
	}
	if len(seen) != 50*49*3 {
		t.Fatalf("collisions: %d distinct of %d", len(seen), 50*49*3)
	}
}

// A share is a ratio of two sums that each fit int64, but the sum times 10000
// does not: it must be formed with wide arithmetic.
func TestTopDecileShareSurvivesLargeSums(t *testing.T) {
	per := make([]int64, 20)
	per[0], per[1] = 1_000_000_000_000_000, 100_000_000_000_000 // 1e15, 1e14
	if got := topDecileShare(per, 1_100_000_000_000_000); got != 10000 {
		t.Fatalf("top two of twenty hold all rewards: %d", got)
	}
	per[2] = 100_000_000_000_000
	if got := topDecileShare(per, 1_200_000_000_000_000); got != 9166 { // (1e15+1e14)/1.2e15
		t.Fatalf("got %d, want 9166", got)
	}
	if topDecileShare(nil, 5) != 0 || topDecileShare(per, 0) != 0 {
		t.Fatal("empty and zero totals must give zero")
	}
	// The largest legal scenario stays inside the valid range.
	s := base()
	s.Members, s.Days, s.ColludingBP, s.ChurnBP = 20, 3650, 0, 0
	s.TradeBPPerDay, s.BaseReward, s.BudgetPerDay, s.MemberDailyCap = econ.BPScale, maxMoney, maxMoney, maxMoney
	s.TradeAmount, s.CreditLimit, s.Adaptive = 1, maxMoney, false
	r := run(t, s)
	if !r.OK() || r.TopDecileRewardBP < 0 || r.TopDecileRewardBP > econ.BPScale || r.GrossRewards <= 0 {
		t.Fatalf("%+v", r)
	}
}

func TestUnreachedFaultIsAnErrorNotACleanReport(t *testing.T) {
	s := base()
	s.Days, s.Fault = 1, FaultSkipCreditLeg // fewer than 50 trades in one day
	if _, err := Run(s); err != ErrFaultNotFired {
		t.Fatalf("got %v", err)
	}
}

func TestMinCounterpartiesAboveTwoIsRefused(t *testing.T) {
	s := base()
	s.MinCounterparties = 3
	if _, err := Run(s); err == nil {
		t.Fatal("a value that only acts like 2 was accepted")
	}
}
