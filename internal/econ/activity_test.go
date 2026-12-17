package econ

import (
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

// fixtureListingCaps returns listing caps for a fixture grid that satisfy the
// aggregate rule MaxListingsCounted*ListingWeight < TradeWeight: 1, 20 and 1000
// where they fit, plus the largest cap that fits (the tight boundary).
func fixtureListingCaps(lw, tw int64) []int {
	cands := []int{1, 20, 1000}
	if lw > 0 {
		cands = append(cands, int((tw-1)/lw))
	}
	var out []int
	seen := map[int]bool{}
	for _, c := range cands {
		if c >= 1 && int64(c)*lw < tw && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// testPolicies is a deterministic grid of VALID policies used only to check
// ordinal properties. These are test fixtures, not approved policy values; the
// owner has not supplied numbers, so the package defines no default policy.
func testPolicies() []ActivityPolicy {
	var out []ActivityPolicy
	for _, lw := range []int64{0, 1, 5} {
		for _, tw := range []int64{lw + 1, 10, 1000} {
			for _, cb := range []int64{1, 7} {
				for _, ub := range []int64{1, 50} {
					for _, nd := range [][2]int64{{1, 2}, {9, 10}, {999, 1000}, {1, 3}} {
						for _, rep := range []int{0, 1, 10, 1000} {
							for _, lc := range fixtureListingCaps(lw, tw) {
								out = append(out, ActivityPolicy{
									Version: "fixture", ListingWeight: lw, TradeWeight: tw,
									NewCounterpartyBonus: cb, UniqueItemBonus: ub,
									RepeatDecayNum: nd[0], RepeatDecayDen: nd[1], MaxRepeatsCounted: rep,
									MaxListingsCounted: lc,
								})
							}
						}
					}
				}
			}
		}
	}
	// Extreme but valid fixtures.
	out = append(out,
		ActivityPolicy{Version: "max", ListingWeight: MaxPolicyValue / int64(MaxListingsCap), TradeWeight: MaxPolicyValue,
			NewCounterpartyBonus: MaxPolicyValue, UniqueItemBonus: MaxPolicyValue,
			RepeatDecayNum: MaxPolicyValue - 1, RepeatDecayDen: MaxPolicyValue, MaxRepeatsCounted: MaxRepeatsCap,
			MaxListingsCounted: MaxListingsCap},
		ActivityPolicy{Version: "maxweight", ListingWeight: MaxPolicyValue - 1, TradeWeight: MaxPolicyValue,
			NewCounterpartyBonus: MaxPolicyValue, UniqueItemBonus: MaxPolicyValue,
			RepeatDecayNum: MaxPolicyValue - 1, RepeatDecayDen: MaxPolicyValue, MaxRepeatsCounted: MaxRepeatsCap,
			MaxListingsCounted: 1},
		ActivityPolicy{Version: "min", ListingWeight: 0, TradeWeight: 1,
			NewCounterpartyBonus: 1, UniqueItemBonus: 1,
			RepeatDecayNum: 1, RepeatDecayDen: 2, MaxRepeatsCounted: 0, MaxListingsCounted: 1},
	)
	return out
}

func fixturePolicy() ActivityPolicy {
	return ActivityPolicy{Version: "fixture", ListingWeight: 1, TradeWeight: 10,
		NewCounterpartyBonus: 5, UniqueItemBonus: 2,
		RepeatDecayNum: 1, RepeatDecayDen: 2, MaxRepeatsCounted: 2, MaxListingsCounted: 5}
}

// minInt returns the smaller of two ints (kept local for clarity in fixtures).
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func trade(kind ActivityKind, member, cp, item string) ActivityEvent {
	return ActivityEvent{Kind: kind, Member: member, Counterparty: cp, Item: item}
}

func listing(member, item string) ActivityEvent {
	return ActivityEvent{Kind: ActivityListing, Member: member, Item: item}
}

func mustScore(t *testing.T, p ActivityPolicy, member string, evs []ActivityEvent) ScoreBreakdown {
	t.Helper()
	b, err := Score(p, member, evs)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	return b
}

func TestActivityPolicyValidateOrdinals(t *testing.T) {
	base := fixturePolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("fixture must be valid: %v", err)
	}
	cases := map[string]func(*ActivityPolicy){
		"listing equals trade":        func(p *ActivityPolicy) { p.ListingWeight = p.TradeWeight },
		"listing above trade":         func(p *ActivityPolicy) { p.ListingWeight = p.TradeWeight + 1 },
		"zero counterparty bonus":     func(p *ActivityPolicy) { p.NewCounterpartyBonus = 0 },
		"negative counterparty bonus": func(p *ActivityPolicy) { p.NewCounterpartyBonus = -1 },
		"zero item bonus":             func(p *ActivityPolicy) { p.UniqueItemBonus = 0 },
		"decay numerator zero":        func(p *ActivityPolicy) { p.RepeatDecayNum = 0 },
		"decay equals one":            func(p *ActivityPolicy) { p.RepeatDecayNum = p.RepeatDecayDen },
		"decay above one":             func(p *ActivityPolicy) { p.RepeatDecayNum = p.RepeatDecayDen + 1 },
		"decay denominator zero":      func(p *ActivityPolicy) { p.RepeatDecayDen = 0; p.RepeatDecayNum = 0 },
		"negative listing weight":     func(p *ActivityPolicy) { p.ListingWeight = -1 },
		"trade weight zero":           func(p *ActivityPolicy) { p.ListingWeight = 0; p.TradeWeight = 0 },
		"empty version":               func(p *ActivityPolicy) { p.Version = "" },
		"trade above bound":           func(p *ActivityPolicy) { p.TradeWeight = MaxPolicyValue + 1 },
		"bonus above bound":           func(p *ActivityPolicy) { p.NewCounterpartyBonus = MaxPolicyValue + 1 },
		"denominator above bound":     func(p *ActivityPolicy) { p.RepeatDecayDen = MaxPolicyValue + 1 },
		"negative repeat cap":         func(p *ActivityPolicy) { p.MaxRepeatsCounted = -1 },
		"repeat cap above bound":      func(p *ActivityPolicy) { p.MaxRepeatsCounted = MaxRepeatsCap + 1 },
		"listing cap zero":            func(p *ActivityPolicy) { p.MaxListingsCounted = 0 },
		"listing cap negative":        func(p *ActivityPolicy) { p.MaxListingsCounted = -1 },
		"listing cap above bound":     func(p *ActivityPolicy) { p.MaxListingsCounted = MaxListingsCap + 1 },
	}
	for name, mut := range cases {
		p := base
		mut(&p)
		err := p.Validate()
		var pe *PolicyError
		if err == nil || !errors.As(err, &pe) || !errors.Is(err, ErrActivityPolicy) {
			t.Errorf("%s: want PolicyError, got %v", name, err)
		}
	}
	// Zero repeat cap and zero listing weight are allowed. A listing cap of one
	// is the smallest valid value; the cap itself must be at least one.
	p := base
	p.MaxRepeatsCounted = 0
	p.ListingWeight = 0
	p.MaxListingsCounted = 1
	if err := p.Validate(); err != nil {
		t.Errorf("zero cap and zero listing weight must be valid: %v", err)
	}
	for _, p := range testPolicies() {
		if err := p.Validate(); err != nil {
			t.Fatalf("fixture %+v invalid: %v", p, err)
		}
	}
}

func TestScoreWorkedExample(t *testing.T) {
	p := fixturePolicy() // listing 1, trade 10, new cp +5, new item +2, decay 1/2, cap 2
	evs := []ActivityEvent{
		listing("a", "x"),
		trade(ActivityPurchase, "a", "b", "y"),
		trade(ActivitySale, "a", "b", "y"),     // repeat cp: 10 -> 5
		trade(ActivityPurchase, "a", "c", "z"), // new cp
		trade(ActivitySale, "a", "a", "x"),     // self-trade, rejected
		trade(ActivitySale, "b", "a", "q"),     // other member, ignored
	}
	b := mustScore(t, p, "a", evs)
	want := ScoreBreakdown{
		PolicyVersion: "fixture", Listings: 1, ListingPoints: 1,
		Trades: 3, TradePoints: 25, RepeatTrades: 1, DecayedPoints: 5,
		UniqueCounterparties: 2, CounterpartyBonus: 10,
		UniqueItems: 2, ItemBonus: 4, // items y and z; listing item x earns no bonus
		SelfTradesRejected: 1, IgnoredEvents: 1, Total: 40,
	}
	if b != want {
		t.Fatalf("got %+v\nwant %+v", b, want)
	}
}

func TestScoreRejectsInvalidInput(t *testing.T) {
	p := fixturePolicy()
	bad := map[string]ActivityEvent{
		"unknown kind":     {Kind: "gift", Member: "a", Item: "x"},
		"empty member":     {Kind: ActivityListing, Item: "x"},
		"empty item":       {Kind: ActivityListing, Member: "a"},
		"listing with cp":  {Kind: ActivityListing, Member: "a", Counterparty: "b", Item: "x"},
		"trade without cp": {Kind: ActivityPurchase, Member: "a", Item: "x"},
	}
	for name, ev := range bad {
		_, err := Score(p, "a", []ActivityEvent{ev})
		if !errors.Is(err, ErrInvalidEvent) {
			t.Errorf("%s: want ErrInvalidEvent, got %v", name, err)
		}
	}
	if _, err := Score(p, "", nil); !errors.Is(err, ErrInvalidEvent) {
		t.Errorf("empty member: %v", err)
	}
	bp := p
	bp.ListingWeight = bp.TradeWeight
	_, err := Score(bp, "a", nil)
	var pe *PolicyError
	if !errors.As(err, &pe) {
		t.Errorf("invalid policy must return PolicyError, got %v", err)
	}
}

func TestScoreIsDeterministicAndDoesNotMutateInput(t *testing.T) {
	p := fixturePolicy()
	evs := []ActivityEvent{listing("a", "x"), trade(ActivityPurchase, "a", "b", "y"), trade(ActivitySale, "a", "b", "y")}
	snapshot := append([]ActivityEvent(nil), evs...)
	first := mustScore(t, p, "a", evs)
	for i := 0; i < 5; i++ {
		if got := mustScore(t, p, "a", evs); got != first {
			t.Fatalf("non-deterministic: %+v vs %+v", got, first)
		}
	}
	for i := range evs {
		if evs[i] != snapshot[i] {
			t.Fatalf("input mutated at %d", i)
		}
	}
}

func TestOneListingScoresLessThanOneTrade(t *testing.T) {
	for _, p := range testPolicies() {
		l := mustScore(t, p, "a", []ActivityEvent{listing("a", "x")})
		tr := mustScore(t, p, "a", []ActivityEvent{trade(ActivityPurchase, "a", "b", "x")})
		if l.Total >= tr.Total {
			t.Fatalf("policy %+v: listing %d not below trade %d", p, l.Total, tr.Total)
		}
		// Purchase and sale are the same weight (medium).
		s := mustScore(t, p, "a", []ActivityEvent{trade(ActivitySale, "a", "b", "x")})
		if s.Total != tr.Total {
			t.Fatalf("policy %+v: sale %d != purchase %d", p, s.Total, tr.Total)
		}
	}
}

func TestDistinctCounterpartiesOutweighRepeatCounterparty(t *testing.T) {
	for _, p := range testPolicies() {
		distinct := []ActivityEvent{
			trade(ActivityPurchase, "a", "b", "x"),
			trade(ActivityPurchase, "a", "c", "x"),
			trade(ActivityPurchase, "a", "d", "x"),
		}
		repeat := []ActivityEvent{
			trade(ActivityPurchase, "a", "b", "x"),
			trade(ActivityPurchase, "a", "b", "x"),
			trade(ActivityPurchase, "a", "b", "x"),
		}
		d := mustScore(t, p, "a", distinct)
		r := mustScore(t, p, "a", repeat)
		if d.Total <= r.Total {
			t.Fatalf("policy %+v: distinct %d not above repeat %d", p, d.Total, r.Total)
		}
	}
}

func TestDistinctItemsOutweighSameItem(t *testing.T) {
	for _, p := range testPolicies() {
		// Same counterparties in both runs, so only the item dimension differs.
		distinct := []ActivityEvent{
			trade(ActivityPurchase, "a", "b", "x"),
			trade(ActivityPurchase, "a", "c", "y"),
			trade(ActivityPurchase, "a", "d", "z"),
		}
		same := []ActivityEvent{
			trade(ActivityPurchase, "a", "b", "x"),
			trade(ActivityPurchase, "a", "c", "x"),
			trade(ActivityPurchase, "a", "d", "x"),
		}
		d := mustScore(t, p, "a", distinct)
		s := mustScore(t, p, "a", same)
		if d.Total <= s.Total {
			t.Fatalf("policy %+v: distinct items %d not above same item %d", p, d.Total, s.Total)
		}
		if d.UniqueItems != 3 || s.UniqueItems != 1 {
			t.Fatalf("unique item counts: %d %d", d.UniqueItems, s.UniqueItems)
		}
	}
}

// Regression: listings must not earn the unique-item bonus. Before the fix, 10
// distinct listings with LW=0, TW=10, UIB=50 scored 500 with no trades.
func TestListingsDoNotEarnItemBonus(t *testing.T) {
	p := ActivityPolicy{Version: "reg", ListingWeight: 0, TradeWeight: 10,
		NewCounterpartyBonus: 1, UniqueItemBonus: 50, RepeatDecayNum: 1, RepeatDecayDen: 2,
		MaxListingsCounted: 20}
	var evs []ActivityEvent
	for i := 0; i < 10; i++ {
		evs = append(evs, listing("a", string(rune('a'+i))))
	}
	b := mustScore(t, p, "a", evs)
	if b.ItemBonus != 0 || b.UniqueItems != 0 || b.Total != 0 {
		t.Fatalf("listings-only must earn no item bonus: %+v", b)
	}
	for _, p := range testPolicies() {
		for n := 1; n <= 20; n++ {
			evs := make([]ActivityEvent, n)
			for i := range evs {
				evs[i] = listing("a", string(rune('a'+i)))
			}
			l := mustScore(t, p, "a", evs)
			counted := minInt(n, p.MaxListingsCounted)
			if l.ItemBonus != 0 || l.UniqueItems != 0 || l.Total != int64(counted)*p.ListingWeight {
				t.Fatalf("policy %+v n=%d: listings scored %+v", p, n, l)
			}
		}
	}
}

// Listing points are bounded per scoring window: listings beyond
// MaxListingsCounted score zero and are reported as CappedListings.
func TestListingsBeyondCapScoreZero(t *testing.T) {
	p := ActivityPolicy{Version: "cap", ListingWeight: 2, TradeWeight: 10,
		NewCounterpartyBonus: 1, UniqueItemBonus: 1, RepeatDecayNum: 1, RepeatDecayDen: 2,
		MaxListingsCounted: 3}
	var evs []ActivityEvent
	for i := 0; i < 5; i++ {
		evs = append(evs, listing("a", string(rune('a'+i))))
	}
	b := mustScore(t, p, "a", evs)
	if b.Listings != 5 || b.CappedListings != 2 || b.ListingPoints != 6 || b.Total != 6 {
		t.Fatalf("5 listings with cap 3: %+v", b)
	}
	if b.UniqueItems != 0 || b.ItemBonus != 0 {
		t.Fatalf("listings must earn no item bonus even under the cap: %+v", b)
	}
	// A trade is unaffected by the listing cap and is worth more than the
	// capped listing points.
	evs = append(evs, trade(ActivityPurchase, "a", "b", "z"))
	b = mustScore(t, p, "a", evs)
	if b.CappedListings != 2 || b.ListingPoints != 6 || b.TradePoints != 10 || b.Total != 6+10+1+1 {
		t.Fatalf("listings plus one trade with cap 3: %+v", b)
	}
}

// For every valid grid policy and every listing count, listing points are
// min(n, cap) * ListingWeight and the excess is reported, never silently lost.
func TestListingCapBoundsPointsAcrossGrid(t *testing.T) {
	for _, p := range testPolicies() {
		for n := 0; n <= 25; n++ {
			evs := make([]ActivityEvent, n)
			for i := range evs {
				evs[i] = listing("a", string(rune('a'+i%26)))
			}
			b := mustScore(t, p, "a", evs)
			counted := minInt(n, p.MaxListingsCounted)
			if b.Listings != int64(n) || b.CappedListings != int64(n-counted) ||
				b.ListingPoints != int64(counted)*p.ListingWeight || b.Total != b.ListingPoints {
				t.Fatalf("policy %+v n=%d: %+v", p, n, b)
			}
		}
	}
}

// Regression: N distinct listings must score below N distinct trades (new
// counterparty, new item) for every valid policy. The listing-only aggregate
// previously rose with the item bonus and could match or beat trading.
func TestDistinctListingsScoreBelowDistinctTrades(t *testing.T) {
	for _, p := range testPolicies() {
		for n := 1; n <= 20; n++ {
			lst := make([]ActivityEvent, n)
			trd := make([]ActivityEvent, n)
			for i := 0; i < n; i++ {
				item := string(rune('a' + i))
				lst[i] = listing("a", item)
				trd[i] = trade(ActivityPurchase, "a", string(rune('A'+i)), item)
			}
			l := mustScore(t, p, "a", lst)
			tr := mustScore(t, p, "a", trd)
			if l.Total >= tr.Total {
				t.Fatalf("policy %+v n=%d: %d listings %d not below %d trades %d", p, n, n, l.Total, n, tr.Total)
			}
		}
	}
}

func TestRepeatDecayDiminishesAndEndsAtCap(t *testing.T) {
	for _, p := range testPolicies() {
		// Points of the k-th trade (k from 1) with one counterparty, derived from
		// cumulative totals of the same counterparty with the item held fixed.
		points := make([]int64, 12)
		var prev ScoreBreakdown
		for k := 1; k <= 11; k++ {
			evs := make([]ActivityEvent, k)
			for i := range evs {
				evs[i] = trade(ActivityPurchase, "a", "b", "x")
			}
			cur := mustScore(t, p, "a", evs)
			if k == 1 {
				// first trade: its own trade points, plus its one-off bonuses
				points[0] = cur.TradePoints
			} else {
				points[k-1] = cur.TradePoints - prev.TradePoints
			}
			prev = cur
		}
		first := points[0]
		if first != p.TradeWeight {
			t.Fatalf("policy %+v: first trade %d != TradeWeight", p, first)
		}
		for k := 1; k < 11; k++ {
			if points[k] >= first {
				t.Fatalf("policy %+v: repeat %d adds %d, not strictly below first %d", p, k, points[k], first)
			}
			if points[k] > points[k-1] && k > 1 {
				t.Fatalf("policy %+v: repeat %d (%d) above previous (%d)", p, k, points[k], points[k-1])
			}
		}
		if points[10] >= first {
			t.Fatalf("policy %+v: 10th repeat %d not strictly below first %d", p, points[10], first)
		}
		if p.MaxRepeatsCounted < 10 && points[10] != 0 {
			t.Fatalf("policy %+v: repeat beyond cap must add zero, got %d", p, points[10])
		}
	}
}

func TestRepeatDecayIsPerCounterparty(t *testing.T) {
	p := fixturePolicy()
	// b then c then b: the second b-trade is a repeat, c is new.
	b := mustScore(t, p, "a", []ActivityEvent{
		trade(ActivityPurchase, "a", "b", "x"),
		trade(ActivityPurchase, "a", "c", "x"),
		trade(ActivityPurchase, "a", "b", "x"),
	})
	if b.RepeatTrades != 1 || b.UniqueCounterparties != 2 || b.TradePoints != 10+10+5 {
		t.Fatalf("%+v", b)
	}
}

func TestScoreOverflowIsReportedNotWrapped(t *testing.T) {
	if _, err := addChecked(math.MaxInt64, 1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("addChecked must report overflow: %v", err)
	}
	if _, err := addChecked(math.MinInt64, -1); !errors.Is(err, ErrOverflow) {
		t.Fatalf("addChecked must report underflow: %v", err)
	}
	// Extreme valid policy with a handful of events stays exact.
	p := ActivityPolicy{Version: "max", ListingWeight: MaxPolicyValue / int64(MaxListingsCap), TradeWeight: MaxPolicyValue,
		NewCounterpartyBonus: MaxPolicyValue, UniqueItemBonus: MaxPolicyValue,
		RepeatDecayNum: 1, RepeatDecayDen: 2, MaxRepeatsCounted: 3, MaxListingsCounted: MaxListingsCap}
	b := mustScore(t, p, "a", []ActivityEvent{trade(ActivityPurchase, "a", "b", "x")})
	want := MaxPolicyValue + MaxPolicyValue + MaxPolicyValue
	if b.Total != want {
		t.Fatalf("total %d want %d", b.Total, want)
	}
}

// ErrOverflow from Score is defence in depth. Under Validate bounds it is not
// reachable with any event count a test can hold, so the bound is asserted by
// arithmetic rather than by driving Score to the error. A single event adds at
// most TradeWeight + NewCounterpartyBonus + UniqueItemBonus (a first trade with a
// new counterparty and a new item), and a listing adds at most ListingWeight.
// Reaching MaxInt64 therefore needs more events than this bound.
func TestOverflowUnreachableWithinValidateBounds(t *testing.T) {
	perTradeMax := 3 * MaxPolicyValue
	perListingMax := MaxPolicyValue
	if perListingMax > perTradeMax {
		t.Fatal("listing bound must not exceed trade bound")
	}
	// Smallest event count whose worst-case total can exceed MaxInt64.
	minEvents := math.MaxInt64 / perTradeMax
	// 1.4e9 events is about 92 GiB for the event slice alone (64 bytes each).
	const minEventsFloor = 1_000_000_000
	if minEvents < minEventsFloor {
		t.Fatalf("overflow reachable with %d events: bound no longer holds", minEvents)
	}
	// Listing points are capped by MaxListingsCap, so listings alone cannot
	// approach MaxInt64 either.
	if int64(MaxListingsCap)*MaxPolicyValue > math.MaxInt64/2 {
		t.Fatal("capped listing points must stay far below MaxInt64")
	}
	// The worst-case total of a real max policy still scores exactly.
	p := ActivityPolicy{Version: "max", ListingWeight: MaxPolicyValue / int64(MaxListingsCap), TradeWeight: MaxPolicyValue,
		NewCounterpartyBonus: MaxPolicyValue, UniqueItemBonus: MaxPolicyValue,
		RepeatDecayNum: 1, RepeatDecayDen: 2, MaxRepeatsCounted: 0, MaxListingsCounted: MaxListingsCap}
	b := mustScore(t, p, "a", []ActivityEvent{trade(ActivityPurchase, "a", "b", "x")})
	if b.Total != 3*MaxPolicyValue {
		t.Fatalf("max policy single trade total %d", b.Total)
	}
}

func TestScoreRandomEventsStayConsistent(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	members := []string{"m0", "m1", "m2"}
	items := []string{"i0", "i1", "i2", "i3", "i4"}
	for round := 0; round < 200; round++ {
		n := rng.IntN(60)
		evs := make([]ActivityEvent, n)
		for i := range evs {
			switch rng.IntN(3) {
			case 0:
				evs[i] = ActivityEvent{Kind: ActivityListing, Member: members[rng.IntN(3)], Item: items[rng.IntN(5)]}
			default:
				kind := ActivityPurchase
				if rng.IntN(2) == 0 {
					kind = ActivitySale
				}
				evs[i] = trade(kind, members[rng.IntN(3)], members[rng.IntN(3)], items[rng.IntN(5)])
			}
		}
		p := testPolicies()[rng.IntN(len(testPolicies()))]
		checkBreakdown(t, p, "m0", evs)
	}
}

// checkBreakdown asserts the internal identities of a breakdown.
func checkBreakdown(t *testing.T, p ActivityPolicy, member string, evs []ActivityEvent) {
	t.Helper()
	b := mustScore(t, p, member, evs)
	sum := b.ListingPoints + b.TradePoints + b.CounterpartyBonus + b.ItemBonus
	if sum != b.Total || b.Total < 0 {
		t.Fatalf("total %d != parts %d", b.Total, sum)
	}
	if b.TradePoints > b.Trades*p.TradeWeight || b.TradePoints < 0 {
		t.Fatalf("trade points %d outside [0, %d]", b.TradePoints, b.Trades*p.TradeWeight)
	}
	if b.RepeatTrades+b.CappedTrades+b.UniqueCounterparties != b.Trades {
		t.Fatalf("trade classes do not partition trades: %+v", b)
	}
	if b.ItemBonus != b.UniqueItems*p.UniqueItemBonus {
		t.Fatalf("item bonus %d != %d items * %d", b.ItemBonus, b.UniqueItems, p.UniqueItemBonus)
	}
	if b.UniqueItems > b.Trades {
		t.Fatalf("unique items %d exceed trades %d: listings must not count", b.UniqueItems, b.Trades)
	}
	counted := b.Listings - b.CappedListings
	if counted < 0 || counted > int64(p.MaxListingsCounted) || b.ListingPoints != counted*p.ListingWeight {
		t.Fatalf("listing accounting broken: counted %d cap %d points %d: %+v",
			counted, p.MaxListingsCounted, b.ListingPoints, b)
	}
}

// FuzzScore checks that for any inputs Score either validates the policy, or
// returns a breakdown whose identities hold and that never goes negative.
func FuzzScore(f *testing.F) {
	f.Add(int64(1), int64(10), int64(5), int64(2), int64(1), int64(2), 2, 5, []byte{0, 0, 1, 0, 1, 0, 2, 1})
	f.Add(int64(0), int64(1), int64(1), int64(1), int64(1), int64(2), 0, 1, []byte{1, 0, 0, 0})
	f.Add(MaxPolicyValue-1, MaxPolicyValue, MaxPolicyValue, MaxPolicyValue,
		MaxPolicyValue-1, MaxPolicyValue, MaxRepeatsCap, MaxListingsCap, []byte{2, 0, 0, 0, 2, 0, 0, 0})
	// The same extremes with a listing weight that satisfies the aggregate rule.
	f.Add(MaxPolicyValue/int64(MaxListingsCap), MaxPolicyValue, MaxPolicyValue, MaxPolicyValue,
		MaxPolicyValue-1, MaxPolicyValue, MaxRepeatsCap, MaxListingsCap, []byte{2, 0, 0, 0, 2, 0, 0, 0})
	f.Fuzz(func(t *testing.T, lw, tw, cb, ub, num, den int64, maxRep, maxList int, data []byte) {
		p := ActivityPolicy{Version: "fuzz", ListingWeight: lw, TradeWeight: tw,
			NewCounterpartyBonus: cb, UniqueItemBonus: ub,
			RepeatDecayNum: num, RepeatDecayDen: den, MaxRepeatsCounted: maxRep,
			MaxListingsCounted: maxList}
		var evs []ActivityEvent
		for i := 0; i+4 <= len(data) && len(evs) < 256; i += 4 {
			c := data[i : i+4]
			member := "m" + string(rune('0'+c[1]%3))
			item := "i" + string(rune('0'+c[3]%5))
			if c[0]%3 == 0 {
				evs = append(evs, ActivityEvent{Kind: ActivityListing, Member: member, Item: item})
				continue
			}
			kind := ActivityPurchase
			if c[0]%3 == 2 {
				kind = ActivitySale
			}
			evs = append(evs, trade(kind, member, "m"+string(rune('0'+c[2]%3)), item))
		}
		b, err := Score(p, "m0", evs)
		if p.Validate() != nil {
			if err == nil {
				t.Fatalf("invalid policy %+v scored without error", p)
			}
			return
		}
		if err != nil {
			t.Fatalf("valid policy %+v, events %d: %v", p, len(evs), err)
		}
		if b.Total < 0 || b.Total != b.ListingPoints+b.TradePoints+b.CounterpartyBonus+b.ItemBonus {
			t.Fatalf("identity broken: %+v", b)
		}
		if b.TradePoints < 0 || b.TradePoints > b.Trades*p.TradeWeight {
			t.Fatalf("trade points out of range: %+v", b)
		}
		if b.RepeatTrades+b.CappedTrades+b.UniqueCounterparties != b.Trades {
			t.Fatalf("trade classes do not partition trades: %+v", b)
		}
		if b.ItemBonus != b.UniqueItems*p.UniqueItemBonus || b.UniqueItems > b.Trades {
			t.Fatalf("item accounting broken (listings must not count): %+v", b)
		}
		counted := b.Listings - b.CappedListings
		if counted < 0 || counted > int64(p.MaxListingsCounted) || b.ListingPoints != counted*p.ListingWeight {
			t.Fatalf("listing cap accounting broken: %+v", b)
		}
	})
}

// The aggregate listing cap rule: even a full window of counted listings must
// score below one trade, MaxListingsCounted * ListingWeight < TradeWeight. The
// per-listing rule ListingWeight < TradeWeight alone lets listings outscore
// trades (docs/dev/econ-activity-weighting.md, listing-volume decision).
func TestActivityPolicyValidateAggregateListingCap(t *testing.T) {
	mk := func(lw, tw int64, lc int) ActivityPolicy {
		p := fixturePolicy()
		p.ListingWeight, p.TradeWeight, p.MaxListingsCounted = lw, tw, lc
		return p
	}
	valid := map[string]ActivityPolicy{
		"product just below trade":    mk(3, 10, 3), // 9 < 10
		"zero listing weight any cap": mk(0, 1, MaxListingsCap),
		"cap one is per-listing rule": mk(MaxPolicyValue-1, MaxPolicyValue, 1),
		"largest cap at largest safe": mk(MaxPolicyValue/int64(MaxListingsCap), MaxPolicyValue, MaxListingsCap),
	}
	for name, p := range valid {
		if err := p.Validate(); err != nil {
			t.Errorf("%s: want valid, got %v", name, err)
		}
	}
	invalid := map[string]ActivityPolicy{
		"product equals trade":           mk(2, 10, 5), // 10 == 10
		"product above trade":            mk(5, 10, 3), // 15 > 10
		"cap two at one below trade":     mk(9, 10, 2), // 18 > 10
		"docs counterexample":            mk(5, 6, 20), // 100 > 6
		"largest weight and largest cap": mk(MaxPolicyValue-1, MaxPolicyValue, MaxListingsCap),
		"product just above bound":       mk(MaxPolicyValue/int64(MaxListingsCap)+1, MaxPolicyValue, MaxListingsCap),
	}
	for name, p := range invalid {
		err := p.Validate()
		var pe *PolicyError
		if err == nil || !errors.As(err, &pe) || !errors.Is(err, ErrActivityPolicy) {
			t.Errorf("%s: want PolicyError, got %v", name, err)
			continue
		}
		if pe.Field != "MaxListingsCounted" {
			t.Errorf("%s: aggregate rule must name MaxListingsCounted, got field %q (%v)", name, pe.Field, err)
		}
		if _, serr := Score(p, "a", nil); !errors.Is(serr, ErrActivityPolicy) {
			t.Errorf("%s: Score must refuse the policy, got %v", name, serr)
		}
	}
}

// Exhaustive small grid against an independent exact computation: Validate
// accepts a policy that is otherwise valid exactly when
// MaxListingsCounted*ListingWeight < TradeWeight, and a full counted window of
// listings then scores strictly below TradeWeight.
func TestAggregateListingCapExactOnGrid(t *testing.T) {
	for lw := int64(0); lw <= 8; lw++ {
		for tw := int64(1); tw <= 20; tw++ {
			for lc := 1; lc <= 25; lc++ {
				p := fixturePolicy()
				p.ListingWeight, p.TradeWeight, p.MaxListingsCounted = lw, tw, lc
				prod := new(big.Int).Mul(big.NewInt(lw), big.NewInt(int64(lc)))
				want := lw < tw && prod.Cmp(big.NewInt(tw)) < 0
				err := p.Validate()
				if (err == nil) != want {
					t.Fatalf("lw=%d tw=%d lc=%d: valid=%v want %v (%v)", lw, tw, lc, err == nil, want, err)
				}
				if err != nil {
					continue
				}
				evs := make([]ActivityEvent, lc+3) // more than the cap: excess scores zero
				for i := range evs {
					evs[i] = listing("a", string(rune('a'+i%26)))
				}
				b := mustScore(t, p, "a", evs)
				if b.ListingPoints >= tw || b.Total >= tw {
					t.Fatalf("lw=%d tw=%d lc=%d: full listing window %d not below one trade %d", lw, tw, lc, b.Total, tw)
				}
			}
		}
	}
}
