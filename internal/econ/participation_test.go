package econ

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
)

// fixtureParticipationPolicy returns a valid synthetic policy for tests only.
// These values are NOT approved production policy.
func fixtureParticipationPolicy() ParticipationPolicy {
	return ParticipationPolicy{
		Activity: ActivityPolicy{
			Version:              "fixture-part-v1",
			ListingWeight:        1,
			TradeWeight:          10,
			NewCounterpartyBonus: 5,
			UniqueItemBonus:      2,
			RepeatDecayNum:       1,
			RepeatDecayDen:       2,
			MaxRepeatsCounted:    2,
			MaxListingsCounted:   5,
		},
		StrictAggregateListingCap:        true,
		MinTradeValueMinor:               100,
		MinDistinctPartnersForActivation: 1,
		MinDistinctPartnersForGraduation: 2,
		DormancyWindowDays:               30,
		ReactivationCooldownDays:         60,
		TargetPartnersForFullDiversity:   4,
		TargetItemsForFullDiversity:      4,
		MinCohort:                        5,
	}
}

func settledTrade(kind ActivityKind, member, cp, item string, amount int64, day int) SettledActivityRecord {
	return SettledActivityRecord{
		Kind:                   kind,
		Member:                 member,
		Counterparty:           cp,
		Item:                   item,
		AmountMinor:            amount,
		Day:                    day,
		VerifiedDistinctPerson: true,
	}
}

func settledListing(member, item string, day int) SettledActivityRecord {
	return SettledActivityRecord{
		Kind:   ActivityListing,
		Member: member,
		Item:   item,
		Day:    day,
	}
}

func TestParticipationPolicyValidate(t *testing.T) {
	base := fixtureParticipationPolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("fixture policy must be valid: %v", err)
	}

	// Zero-value policy must fail (no implicit defaults).
	if err := (ParticipationPolicy{}).Validate(); err == nil {
		t.Fatal("zero ParticipationPolicy must be invalid")
	}

	cases := map[string]func(*ParticipationPolicy){
		"invalid activity policy": func(p *ParticipationPolicy) { p.Activity.Version = "" },
		"strict listing cap equal to trade": func(p *ParticipationPolicy) {
			p.StrictAggregateListingCap = true
			p.Activity.ListingWeight = 2
			p.Activity.MaxListingsCounted = 5
			p.Activity.TradeWeight = 10 // 5*2 == 10, not < 10
		},
		"strict listing cap exceeds trade": func(p *ParticipationPolicy) {
			p.StrictAggregateListingCap = true
			p.Activity.ListingWeight = 3
			p.Activity.MaxListingsCounted = 4
			p.Activity.TradeWeight = 10 // 4*3 == 12 > 10
		},
		"min trade value zero":     func(p *ParticipationPolicy) { p.MinTradeValueMinor = 0 },
		"min trade value negative": func(p *ParticipationPolicy) { p.MinTradeValueMinor = -50 },
		"activation partners zero": func(p *ParticipationPolicy) { p.MinDistinctPartnersForActivation = 0 },
		"graduation partners one":  func(p *ParticipationPolicy) { p.MinDistinctPartnersForGraduation = 1 },
		"graduation below activation": func(p *ParticipationPolicy) {
			p.MinDistinctPartnersForActivation = 3
			p.MinDistinctPartnersForGraduation = 2
		},
		"dormancy window zero":      func(p *ParticipationPolicy) { p.DormancyWindowDays = 0 },
		"dormancy window too large": func(p *ParticipationPolicy) { p.DormancyWindowDays = MaxParticipationWindowDays + 1 },
		"cooldown zero":             func(p *ParticipationPolicy) { p.ReactivationCooldownDays = 0 },
		"cooldown too large":        func(p *ParticipationPolicy) { p.ReactivationCooldownDays = MaxParticipationWindowDays + 1 },
		"target partners zero":      func(p *ParticipationPolicy) { p.TargetPartnersForFullDiversity = 0 },
		"target items zero":         func(p *ParticipationPolicy) { p.TargetItemsForFullDiversity = 0 },
		"min cohort zero":           func(p *ParticipationPolicy) { p.MinCohort = 0 },
		"min cohort negative":       func(p *ParticipationPolicy) { p.MinCohort = -1 },
	}
	for name, mut := range cases {
		p := base
		mut(&p)
		err := p.Validate()
		if err == nil {
			t.Errorf("%s: expected error, got nil", name)
			continue
		}
		if name == "invalid activity policy" {
			if !errors.Is(err, ErrActivityPolicy) {
				t.Errorf("%s: expected ErrActivityPolicy, got %v", name, err)
			}
			continue
		}
		var pe *ParticipationPolicyError
		if !errors.As(err, &pe) || !errors.Is(err, ErrParticipationPolicy) {
			t.Errorf("%s: expected ParticipationPolicyError matching ErrParticipationPolicy, got %v", name, err)
		}
	}

	// Non-strict mode permits MaxListingsCounted * ListingWeight >= TradeWeight.
	relaxed := base
	relaxed.StrictAggregateListingCap = false
	relaxed.Activity.ListingWeight = 5
	relaxed.Activity.MaxListingsCounted = 5
	relaxed.Activity.TradeWeight = 10
	if err := relaxed.Validate(); err != nil {
		t.Fatalf("relaxed aggregate listing cap should validate: %v", err)
	}
}

func TestStrictAggregateListingCapPreventsListingOutscoringOneTrade(t *testing.T) {
	p := fixtureParticipationPolicy()
	// MaxListingsCounted=5, ListingWeight=1 => max listing points = 5 < TradeWeight=10.
	var listings []SettledActivityRecord
	for i := 0; i < 50; i++ {
		listings = append(listings, settledListing("alice", "item-list", i))
	}
	repList, err := EvaluateParticipation(p, "alice", listings)
	if err != nil {
		t.Fatalf("EvaluateParticipation listings: %v", err)
	}
	if repList.Activated || repList.FirstTradeCompleted || repList.Graduated || repList.DiversityBP != 0 {
		t.Fatalf("listings alone must never activate/graduate or add diversity: %+v", repList)
	}

	repTrade, err := EvaluateParticipation(p, "alice", []SettledActivityRecord{
		settledTrade(ActivitySale, "alice", "bob", "item-1", 100, 1),
	})
	if err != nil {
		t.Fatalf("EvaluateParticipation trade: %v", err)
	}
	if repList.Score.Total >= repTrade.Score.Total {
		t.Fatalf("listing spam (%d) must score strictly below one genuine trade (%d)", repList.Score.Total, repTrade.Score.Total)
	}
	if repList.Score.ListingPoints != 5 || repList.Score.CappedListings != 45 {
		t.Fatalf("unexpected listing cap accounting: %+v", repList.Score)
	}
}

func TestEvaluateParticipationFiltersInvalidAndNonGenuineTrades(t *testing.T) {
	p := fixtureParticipationPolicy()
	// Empty history (signup only) never activates.
	empty, err := EvaluateParticipation(p, "alice", nil)
	if err != nil {
		t.Fatalf("empty records: %v", err)
	}
	if empty.Activated || empty.FirstTradeCompleted || empty.Graduated || empty.TwoWayBalanced || empty.DiversityBP != 0 {
		t.Fatalf("signup alone must not trigger milestones: %+v", empty)
	}

	records := []SettledActivityRecord{
		// Reversed trade (excluded first even if also dust/unverified).
		{Kind: ActivityPurchase, Member: "alice", Counterparty: "r1", Item: "ir", AmountMinor: 10, Day: 1, Reversed: true, VerifiedDistinctPerson: false},
		// Disputed trade.
		{Kind: ActivitySale, Member: "alice", Counterparty: "d1", Item: "id", AmountMinor: 500, Day: 2, Disputed: true, VerifiedDistinctPerson: true},
		// Self-trade (passed to Score so SelfTradesRejected increments).
		{Kind: ActivityPurchase, Member: "alice", Counterparty: "alice", Item: "is", AmountMinor: 500, Day: 3, VerifiedDistinctPerson: true},
		// Dust trade (< MinTradeValueMinor=100).
		{Kind: ActivitySale, Member: "alice", Counterparty: "dust", Item: "idust", AmountMinor: 99, Day: 4, VerifiedDistinctPerson: true},
		// Unverified counterparty.
		{Kind: ActivityPurchase, Member: "alice", Counterparty: "sybil1", Item: "isyb", AmountMinor: 500, Day: 5, VerifiedDistinctPerson: false},
		// Ignored other-member record.
		settledTrade(ActivitySale, "other", "bob", "io", 500, 6),
		// Withdrawn/reversed listing.
		{Kind: ActivityListing, Member: "alice", Item: "lr", Day: 7, Reversed: true},
		// Disputed listing.
		{Kind: ActivityListing, Member: "alice", Item: "ld", Day: 8, Disputed: true},
	}

	rep, err := EvaluateParticipation(p, "alice", records)
	if err != nil {
		t.Fatalf("EvaluateParticipation: %v", err)
	}
	if rep.ReversedExcluded != 2 {
		t.Errorf("ReversedExcluded = %d, want 2", rep.ReversedExcluded)
	}
	if rep.DisputedExcluded != 2 {
		t.Errorf("DisputedExcluded = %d, want 2", rep.DisputedExcluded)
	}
	if rep.DustTradesExcluded != 1 {
		t.Errorf("DustTradesExcluded = %d, want 1", rep.DustTradesExcluded)
	}
	if rep.UnverifiedCounterpartyExcluded != 1 {
		t.Errorf("UnverifiedCounterpartyExcluded = %d, want 1", rep.UnverifiedCounterpartyExcluded)
	}
	if rep.Score.SelfTradesRejected != 1 {
		t.Errorf("SelfTradesRejected = %d, want 1", rep.Score.SelfTradesRejected)
	}
	if rep.Score.IgnoredEvents != 1 {
		t.Errorf("IgnoredEvents = %d, want 1", rep.Score.IgnoredEvents)
	}
	if rep.Score.Trades != 0 || rep.Score.Total != 0 || rep.Activated || rep.FirstTradeCompleted || rep.Graduated || rep.DiversityBP != 0 {
		t.Fatalf("non-genuine records must earn zero score and zero milestones: %+v", rep)
	}
}

func TestEvaluateParticipationLifecycleAndReactivationCooldown(t *testing.T) {
	p := fixtureParticipationPolicy()
	// DormancyWindowDays=30, ReactivationCooldownDays=60.
	// Deliberately provide unsorted days to prove stable day-order determinism.
	records := []SettledActivityRecord{
		settledTrade(ActivityPurchase, "alice", "eve", "item-5", 100, 140),   // gap 35 >= 30, since last reactivation 105 >= 60 -> #2
		settledTrade(ActivitySale, "alice", "bob", "item-1", 100, 0),         // first trade day 0
		settledTrade(ActivityPurchase, "alice", "carol", "item-2", 100, 35),  // gap 35 >= 30 -> reactivation #1 (day 35)
		settledListing("alice", "listing-ignored-for-dormancy", 50),          // listing does not reset dormancy
		settledTrade(ActivitySale, "alice", "dave", "item-3", 100, 70),       // gap 35 >= 30, since last reactivation 35 < 60 -> blocked by cooldown
		settledTrade(ActivityPurchase, "alice", "frank", "item-4", 100, 105), // gap 35 >= 30, since last reactivation 70 >= 60 -> wait, 105-35=70 >= 60!
	}
	// Adjust day 105 case: let's test cooldown explicitly with 30-day sleeps and 90-day cooldown.
	p.ReactivationCooldownDays = 90
	rep, err := EvaluateParticipation(p, "alice", records)
	if err != nil {
		t.Fatalf("EvaluateParticipation: %v", err)
	}
	if !rep.FirstTradeCompleted || rep.FirstTradeDay != 0 {
		t.Errorf("first trade = (%v, %d), want (true, 0)", rep.FirstTradeCompleted, rep.FirstTradeDay)
	}
	if !rep.Activated || !rep.Graduated {
		t.Errorf("expected activated & graduated: %+v", rep)
	}
	if !rep.Reactivated || rep.ReactivationCount != 2 {
		t.Errorf("reactivation = (%v, %d), want (true, 2) (day 35 and day 140 only)", rep.Reactivated, rep.ReactivationCount)
	}
	if rep.PurchaseCount != 3 || rep.SaleCount != 2 || !rep.TwoWayBalanced {
		t.Errorf("two-way = (p=%d, s=%d, bal=%v), want (3, 2, true)", rep.PurchaseCount, rep.SaleCount, rep.TwoWayBalanced)
	}
}

func TestEvaluateParticipationSleepWakeFarmingBlockedByCooldown(t *testing.T) {
	p := fixtureParticipationPolicy()
	p.DormancyWindowDays = 10
	p.ReactivationCooldownDays = 100

	var recs []SettledActivityRecord
	for i := 0; i < 10; i++ {
		recs = append(recs, settledTrade(ActivitySale, "farmer", "cp-"+string(rune('a'+i)), "item-"+string(rune('a'+i)), 200, i*15))
	}
	// Days: 0, 15, 30, 45, 60, 75, 90, 105, 120, 135.
	// Reactivations: day 15 (first), then day 120 (120-15 = 105 >= 100). Total = 2, NOT 9!
	rep, err := EvaluateParticipation(p, "farmer", recs)
	if err != nil {
		t.Fatalf("EvaluateParticipation: %v", err)
	}
	if rep.ReactivationCount != 2 {
		t.Fatalf("ReactivationCount = %d, want 2 (cooldown must cap farming)", rep.ReactivationCount)
	}
}

func TestEvaluateParticipationDiversityBPProperties(t *testing.T) {
	p := fixtureParticipationPolicy() // targets: 4 partners, 4 items
	// Full diversity: 4 distinct partners, 4 distinct items, 2 purchases + 2 sales.
	full := []SettledActivityRecord{
		settledTrade(ActivityPurchase, "alice", "p1", "i1", 100, 1),
		settledTrade(ActivitySale, "alice", "p2", "i2", 100, 2),
		settledTrade(ActivityPurchase, "alice", "p3", "i3", 100, 3),
		settledTrade(ActivitySale, "alice", "p4", "i4", 100, 4),
	}
	repFull, err := EvaluateParticipation(p, "alice", full)
	if err != nil {
		t.Fatal(err)
	}
	if repFull.DiversityBP != BPScale {
		t.Fatalf("full diversity = %d, want %d", repFull.DiversityBP, BPScale)
	}

	// Single partner, single item, balanced ping-pong (50 buys, 50 sells).
	var narrow []SettledActivityRecord
	for i := 0; i < 50; i++ {
		kind := ActivityPurchase
		if i%2 == 1 {
			kind = ActivitySale
		}
		narrow = append(narrow, settledTrade(kind, "alice", "p1", "i1", 100, i))
	}
	repNarrow, err := EvaluateParticipation(p, "alice", narrow)
	if err != nil {
		t.Fatal(err)
	}
	// partnerBP=2500, itemBP=2500, balanceBP=10000 => (2500+2500+10000)/3 = 5000.
	if repNarrow.DiversityBP != 5000 {
		t.Fatalf("narrow diversity = %d, want 5000", repNarrow.DiversityBP)
	}
	if repNarrow.DiversityBP >= repFull.DiversityBP {
		t.Fatalf("narrow ping-pong (%d) must score below diverse activity (%d)", repNarrow.DiversityBP, repFull.DiversityBP)
	}

	// One-way only (4 partners, 4 items, all sales -> balanceBP=0).
	oneWay := []SettledActivityRecord{
		settledTrade(ActivitySale, "alice", "p1", "i1", 100, 1),
		settledTrade(ActivitySale, "alice", "p2", "i2", 100, 2),
		settledTrade(ActivitySale, "alice", "p3", "i3", 100, 3),
		settledTrade(ActivitySale, "alice", "p4", "i4", 100, 4),
	}
	repOneWay, err := EvaluateParticipation(p, "alice", oneWay)
	if err != nil {
		t.Fatal(err)
	}
	if repOneWay.TwoWayBalanced || repOneWay.DiversityBP >= repFull.DiversityBP {
		t.Fatalf("one-way activity should have TwoWayBalanced=false and lower DiversityBP: %+v", repOneWay)
	}
	// (10000 + 10000 + 0)/3 = 6666.
	if repOneWay.DiversityBP != 6666 {
		t.Fatalf("one-way diversity = %d, want 6666", repOneWay.DiversityBP)
	}
}

func TestEvaluateParticipationDeterminismAndValidationErrors(t *testing.T) {
	p := fixtureParticipationPolicy()
	const seed uint64 = 424242
	t.Logf("determinism test seed=%d", seed)
	rng := rand.New(rand.NewPCG(seed, 99))

	recs := []SettledActivityRecord{
		settledTrade(ActivityPurchase, "alice", "b", "i1", 200, 10),
		settledTrade(ActivitySale, "alice", "c", "i2", 300, 2),
		settledTrade(ActivityPurchase, "alice", "d", "i3", 400, 2),
		settledListing("alice", "i4", 1),
		settledTrade(ActivitySale, "alice", "e", "i5", 50, 1), // dust
	}
	want, err := EvaluateParticipation(p, "alice", recs)
	if err != nil {
		t.Fatal(err)
	}
	// Permuting records across different days must produce the identical report.
	for trial := 0; trial < 20; trial++ {
		perm := append([]SettledActivityRecord(nil), recs...)
		// Shuffle only across distinct days by swapping random indices when days differ.
		rng.Shuffle(len(perm), func(i, j int) {
			if perm[i].Day != perm[j].Day {
				perm[i], perm[j] = perm[j], perm[i]
			}
		})
		got, err := EvaluateParticipation(p, "alice", perm)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("trial %d diverged:\ngot:  %+v\nwant: %+v", trial, got, want)
		}
	}

	// Validation errors.
	if _, err := EvaluateParticipation(p, "", nil); !errors.Is(err, ErrInvalidRecord) {
		t.Errorf("empty member: got %v, want ErrInvalidRecord", err)
	}
	badRecs := map[string]SettledActivityRecord{
		"negative day":    {Kind: ActivityListing, Member: "alice", Item: "i", Day: -1},
		"negative amount": {Kind: ActivitySale, Member: "alice", Counterparty: "b", Item: "i", AmountMinor: -1, Day: 1},
		"bad event":       {Kind: ActivityKind("invalid"), Member: "alice", Item: "i", Day: 1},
		"listing with cp": {Kind: ActivityListing, Member: "alice", Counterparty: "b", Item: "i", Day: 1},
		"trade no cp":     {Kind: ActivityPurchase, Member: "alice", Item: "i", AmountMinor: 100, Day: 1},
	}
	for name, r := range badRecs {
		if _, err := EvaluateParticipation(p, "alice", []SettledActivityRecord{r}); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: got %v, want ErrInvalidRecord", name, err)
		}
	}
	// Overflow-safe boundary amount (MaxInt64) works without panicking or wrapping.
	maxAmt, err := EvaluateParticipation(p, "alice", []SettledActivityRecord{
		settledTrade(ActivitySale, "alice", "b", "i1", math.MaxInt64, 0),
	})
	if err != nil || !maxAmt.Activated {
		t.Fatalf("MaxInt64 trade failed: rep=%+v err=%v", maxAmt, err)
	}
}

func TestComputeCohortParticipationMetrics(t *testing.T) {
	reports := []ParticipationReport{
		{FirstTradeCompleted: true, Activated: true, Graduated: true, Reactivated: true, TwoWayBalanced: true, DiversityBP: 10000},
		{FirstTradeCompleted: true, Activated: true, Graduated: true, Reactivated: false, TwoWayBalanced: true, DiversityBP: 8000},
		{FirstTradeCompleted: true, Activated: true, Graduated: false, Reactivated: false, TwoWayBalanced: false, DiversityBP: 4000},
		{FirstTradeCompleted: false, Activated: false, Graduated: false, Reactivated: false, TwoWayBalanced: false, DiversityBP: 0},
	}

	// Below minCohort: suppressed and zeroed out so small group metrics/counts never leak.
	sup := ComputeCohortParticipationMetrics(5, reports)
	if !sup.Suppressed || sup.EligibleMembers != 0 || sup.ActivatedRateBP != 0 || sup.MeanDiversityBP != 0 {
		t.Fatalf("expected full suppression below minCohort, got %+v", sup)
	}
	// Zero/negative minCohort fails closed (suppressed).
	if m := ComputeCohortParticipationMetrics(0, reports); !m.Suppressed {
		t.Fatalf("minCohort=0 must suppress, got %+v", m)
	}

	// At exact cohort floor: computes exact truncated integer BP metrics.
	m := ComputeCohortParticipationMetrics(4, reports)
	if m.Suppressed {
		t.Fatalf("expected unsuppressed at cohort floor, got %+v", m)
	}
	if m.EligibleMembers != 4 || m.FirstTradeRateBP != 7500 || m.ActivatedRateBP != 7500 ||
		m.GraduatedRateBP != 5000 || m.ReactivatedRateBP != 2500 || m.TwoWayRateBP != 5000 || m.MeanDiversityBP != 5500 {
		t.Fatalf("unexpected cohort metrics: %+v", m)
	}
}
