package econ

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"testing"
)

// fixtureAbusePolicy returns a valid synthetic policy for tests only.
// These values are NOT approved production policy.
func fixtureAbusePolicy() AbusePolicy {
	return AbusePolicy{
		Version:                   "fixture-abu-v1",
		RollingWindowDays:         30,
		MinAccountAgeDays:         14,
		MinDistinctCounterparties: 2,
		MaxPairTradesPerWindow:    3,
		WashAmountToleranceBP:     500, // 5%
		MaxCycleLength:            5,
		MaxDustSplitTradesPerDay:  3,
		ListingSpamMinListings:    10,
		MaxInternalClusterRatioBP: 8000, // 80%
		CohortMaxAgeDays:          21,
	}
}

func sampleTrade(txID, payer, payee string, amount int64, day, payerAge, payeeAge int) TradeSample {
	return TradeSample{
		TxID:                txID,
		Payer:               payer,
		Payee:               payee,
		AmountMinor:         amount,
		Day:                 day,
		PayerAccountAgeDays: payerAge,
		PayeeAccountAgeDays: payeeAge,
	}
}

func TestAbusePolicyValidate(t *testing.T) {
	base := fixtureAbusePolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("fixture abuse policy must be valid: %v", err)
	}
	if err := (AbusePolicy{}).Validate(); err == nil {
		t.Fatal("zero AbusePolicy must be invalid")
	}

	cases := map[string]func(*AbusePolicy){
		"empty version":              func(p *AbusePolicy) { p.Version = "" },
		"window zero":                func(p *AbusePolicy) { p.RollingWindowDays = 0 },
		"window too large":           func(p *AbusePolicy) { p.RollingWindowDays = MaxParticipationWindowDays + 1 },
		"negative min account age":   func(p *AbusePolicy) { p.MinAccountAgeDays = -1 },
		"min account age too large":  func(p *AbusePolicy) { p.MinAccountAgeDays = MaxParticipationWindowDays + 1 },
		"min distinct cps zero":      func(p *AbusePolicy) { p.MinDistinctCounterparties = 0 },
		"max pair trades zero":       func(p *AbusePolicy) { p.MaxPairTradesPerWindow = 0 },
		"wash tolerance negative":    func(p *AbusePolicy) { p.WashAmountToleranceBP = -1 },
		"wash tolerance above scale": func(p *AbusePolicy) { p.WashAmountToleranceBP = BPScale + 1 },
		"max cycle length 1":         func(p *AbusePolicy) { p.MaxCycleLength = 1 },
		"max cycle length too large": func(p *AbusePolicy) { p.MaxCycleLength = MaxAbuseCycleLength + 1 },
		"max dust split zero":        func(p *AbusePolicy) { p.MaxDustSplitTradesPerDay = 0 },
		"listing spam zero":          func(p *AbusePolicy) { p.ListingSpamMinListings = 0 },
		"cluster ratio zero":         func(p *AbusePolicy) { p.MaxInternalClusterRatioBP = 0 },
		"cluster ratio above scale":  func(p *AbusePolicy) { p.MaxInternalClusterRatioBP = BPScale + 1 },
		"cohort max age zero":        func(p *AbusePolicy) { p.CohortMaxAgeDays = 0 },
		"cohort max age too large":   func(p *AbusePolicy) { p.CohortMaxAgeDays = MaxParticipationWindowDays + 1 },
	}
	for name, mut := range cases {
		p := base
		mut(&p)
		err := p.Validate()
		var ae *AbusePolicyError
		if !errors.As(err, &ae) || !errors.Is(err, ErrAbusePolicy) {
			t.Errorf("%s: want AbusePolicyError matching ErrAbusePolicy, got %v", name, err)
		}
	}
	// WashAmountToleranceBP=0 (exact match) and MinAccountAgeDays=0 are valid explicit choices.
	edge := base
	edge.WashAmountToleranceBP = 0
	edge.MinAccountAgeDays = 0
	edge.MaxCycleLength = 2
	if err := edge.Validate(); err != nil {
		t.Fatalf("edge policy must be valid: %v", err)
	}
}

func TestEvaluateTradeEligibilityHardDenies(t *testing.T) {
	p := fixtureAbusePolicy()
	cases := []struct {
		name   string
		target TradeSample
		window []TradeSample
		want   AbuseReasonCode
	}{
		{
			name:   "duplicate flag",
			target: TradeSample{TxID: "t1", Payer: "a", Payee: "b", AmountMinor: 1000, Day: 10, PayerAccountAgeDays: 30, PayeeAccountAgeDays: 30, DuplicateOrReplayed: true},
			want:   ReasonDuplicateOrReplay,
		},
		{
			name:   "conflicting replayed txid in window",
			target: sampleTrade("t1", "a", "b", 1000, 10, 30, 30),
			window: []TradeSample{sampleTrade("t1", "a", "b", 999, 10, 30, 30)},
			want:   ReasonDuplicateOrReplay,
		},
		{
			name:   "self trade",
			target: sampleTrade("t2", "a", "a", 1000, 10, 30, 30),
			want:   ReasonSelfTrade,
		},
		{
			name:   "reversed trade",
			target: TradeSample{TxID: "t3", Payer: "a", Payee: "b", AmountMinor: 1000, Day: 10, PayerAccountAgeDays: 30, PayeeAccountAgeDays: 30, Reversed: true},
			want:   ReasonReversedOrDisputed,
		},
		{
			name:   "disputed trade",
			target: TradeSample{TxID: "t4", Payer: "a", Payee: "b", AmountMinor: 1000, Day: 10, PayerAccountAgeDays: 30, PayeeAccountAgeDays: 30, Disputed: true},
			want:   ReasonReversedOrDisputed,
		},
		{
			name:   "below minimum trade value",
			target: sampleTrade("t5", "a", "b", 99, 10, 30, 30),
			want:   ReasonBelowMinValue,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dec, err := EvaluateTradeEligibility(p, 100, tc.target, tc.window, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if dec.Status != EligibilityDeny {
				t.Errorf("Status = %q, want %q", dec.Status, EligibilityDeny)
			}
			if dec.CoarseMemberReason != "ineligible" {
				t.Errorf("CoarseMemberReason = %q, want %q", dec.CoarseMemberReason, "ineligible")
			}
			if !slices.Contains(dec.ReviewerCodes, tc.want) {
				t.Errorf("ReviewerCodes = %v, want %q", dec.ReviewerCodes, tc.want)
			}
		})
	}
}

func TestEvaluateTradeEligibilityHonestQualifies(t *testing.T) {
	p := fixtureAbusePolicy()
	window := []TradeSample{
		sampleTrade("w1", "carol", "bob", 750, 20, 60, 60),
		sampleTrade("w2", "bob", "dave", 1400, 22, 60, 60),
		sampleTrade("w3", "alice", "eve", 320, 25, 60, 60),
		// Outside rolling window (day 0 vs target day 30 with 30-day window -> excluded).
		sampleTrade("old", "bob", "alice", 1000, 0, 60, 60),
		// Reversed reciprocal trade in window does NOT trigger wash flag.
		{TxID: "rev", Payer: "bob", Payee: "alice", AmountMinor: 1000, Day: 28, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60, Reversed: true},
	}
	target := sampleTrade("t1", "alice", "bob", 1000, 30, 60, 60)
	// Also test passing target inside window does not double-count.
	dec1, err := EvaluateTradeEligibility(p, 100, target, window, 3)
	if err != nil {
		t.Fatal(err)
	}
	dec2, err := EvaluateTradeEligibility(p, 100, target, append(slices.Clone(window), target), 3)
	if err != nil {
		t.Fatal(err)
	}
	if dec1.Status != EligibilityQualify || dec1.CoarseMemberReason != "qualified" || len(dec1.ReviewerCodes) != 0 || dec1.PairTradesInWindow != 1 {
		t.Fatalf("honest trade should qualify cleanly: %+v", dec1)
	}
	if !reflect.DeepEqual(dec1, dec2) {
		t.Fatalf("including identical target in window changed decision:\n%#v\n%#v", dec1, dec2)
	}
}

func TestEvaluateTradeEligibilityWashTradeAndPairLimit(t *testing.T) {
	p := fixtureAbusePolicy()
	// Reciprocal trade within 5% tolerance (950 vs 1000 => 50/1000 = 500 bp <= 500 bp).
	window := []TradeSample{
		sampleTrade("w1", "carol", "bob", 500, 10, 60, 60),
		sampleTrade("w2", "bob", "alice", 950, 12, 60, 60),
	}
	dec, err := EvaluateTradeEligibility(p, 100, sampleTrade("t1", "alice", "bob", 1000, 15, 60, 60), window, 0)
	if err != nil {
		t.Fatal(err)
	}
	if dec.Status != EligibilityDefer || dec.CoarseMemberReason != "under_review" {
		t.Fatalf("want defer/under_review, got %+v", dec)
	}
	if !slices.Contains(dec.ReviewerCodes, ReasonWashTradeReciprocity) || dec.MatchedRingSize != 2 {
		t.Fatalf("want wash-trade ring size 2, got %+v", dec)
	}

	// Reciprocal trade outside 5% tolerance (949 vs 1000 => 51/1000 = 510 bp > 500 bp) qualifies.
	windowOutside := []TradeSample{
		sampleTrade("w1", "carol", "bob", 500, 10, 60, 60),
		sampleTrade("w2", "bob", "alice", 949, 12, 60, 60),
	}
	decOut, err := EvaluateTradeEligibility(p, 100, sampleTrade("t1", "alice", "bob", 1000, 15, 60, 60), windowOutside, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decOut.Status != EligibilityQualify {
		t.Fatalf("reciprocal outside tolerance should qualify, got %+v", decOut)
	}

	// Pair frequency limit exceeded (> 3 trades in rolling window).
	windowPair := []TradeSample{
		sampleTrade("w1", "carol", "bob", 500, 10, 60, 60),
		sampleTrade("w2", "alice", "bob", 200, 11, 60, 60),
		sampleTrade("w3", "alice", "bob", 400, 12, 60, 60),
		sampleTrade("w4", "alice", "bob", 600, 13, 60, 60),
	}
	decPair, err := EvaluateTradeEligibility(p, 100, sampleTrade("t1", "alice", "bob", 800, 14, 60, 60), windowPair, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decPair.Status != EligibilityDefer || !slices.Contains(decPair.ReviewerCodes, ReasonPairLimitExceeded) || decPair.PairTradesInWindow != 4 {
		t.Fatalf("want pair limit defer with count 4, got %+v", decPair)
	}
}

func TestEvaluateTradeEligibilityCircularRings(t *testing.T) {
	p := fixtureAbusePolicy() // MaxCycleLength=5
	// 3-member ring: a->b->c->a.
	ring3 := []TradeSample{
		sampleTrade("h1", "carol", "alice", 500, 5, 60, 60), // maturity for alice
		sampleTrade("e1", "alice", "bob", 1000, 10, 60, 60),
		sampleTrade("e2", "bob", "carol", 980, 11, 60, 60),
	}
	// Target closes carol -> alice (970; 1000 vs 970 = 300 bp <= 500 bp).
	dec3, err := EvaluateTradeEligibility(p, 100, sampleTrade("t3", "carol", "alice", 970, 12, 60, 60), ring3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if dec3.Status != EligibilityDefer || !slices.Contains(dec3.ReviewerCodes, ReasonCircularRing) || dec3.MatchedRingSize != 3 {
		t.Fatalf("want 3-ring defer, got %+v", dec3)
	}

	// 5-member ring: m1->m2->m3->m4->m5->m1.
	ring5 := []TradeSample{
		sampleTrade("mat", "other", "m1", 300, 1, 60, 60),
		sampleTrade("r1", "m1", "m2", 1000, 10, 60, 60),
		sampleTrade("r2", "m2", "m3", 1000, 11, 60, 60),
		sampleTrade("r3", "m3", "m4", 1000, 12, 60, 60),
		sampleTrade("r4", "m4", "m5", 1000, 13, 60, 60),
	}
	dec5, err := EvaluateTradeEligibility(p, 100, sampleTrade("r5", "m5", "m1", 1000, 14, 60, 60), ring5, 0)
	if err != nil {
		t.Fatal(err)
	}
	if dec5.Status != EligibilityDefer || !slices.Contains(dec5.ReviewerCodes, ReasonCircularRing) || dec5.MatchedRingSize != 5 {
		t.Fatalf("want 5-ring defer, got %+v", dec5)
	}

	// If MaxCycleLength=4, the 5-member ring is outside configured ring horizon.
	pShort := p
	pShort.MaxCycleLength = 4
	decShort, err := EvaluateTradeEligibility(pShort, 100, sampleTrade("r5", "m5", "m1", 1000, 14, 60, 60), ring5, 0)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(decShort.ReviewerCodes, ReasonCircularRing) {
		t.Fatalf("5-ring must not trigger when MaxCycleLength=4: %+v", decShort)
	}

	// Non-conserved amounts along a cycle do NOT trigger circular ring.
	nonConserved := []TradeSample{
		sampleTrade("mat", "other", "alice", 500, 5, 60, 60),
		sampleTrade("e1", "alice", "bob", 1000, 10, 60, 60),
		sampleTrade("e2", "bob", "carol", 200, 11, 60, 60), // way below 1000
	}
	decNC, err := EvaluateTradeEligibility(p, 100, sampleTrade("t3", "carol", "alice", 1000, 12, 60, 60), nonConserved, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decNC.Status != EligibilityQualify {
		t.Fatalf("non-conserved triangle should qualify, got %+v", decNC)
	}
}

func TestEvaluateTradeEligibilityDustSplitListingSpamAndSybilCluster(t *testing.T) {
	p := fixtureAbusePolicy()
	// Dust split burst: 4 near-min trades on day 20 by same payer (> MaxDustSplitTradesPerDay=3).
	dustWindow := []TradeSample{
		sampleTrade("m", "other", "p2", 500, 5, 60, 60),
		sampleTrade("d1", "spam", "p1", 100, 20, 60, 60),
		sampleTrade("d2", "spam", "p2", 120, 20, 60, 60),
		sampleTrade("d3", "spam", "p3", 150, 20, 60, 60),
	}
	decDust, err := EvaluateTradeEligibility(p, 100, sampleTrade("d4", "spam", "p2", 105, 20, 60, 60), dustWindow, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decDust.Status != EligibilityDefer || !slices.Contains(decDust.ReviewerCodes, ReasonDustSplitBurst) {
		t.Fatalf("want dust-split defer, got %+v", decDust)
	}

	// Listing spam only: 0 prior settled trades for payee + 10 listings (>= 10).
	decList, err := EvaluateTradeEligibility(p, 100, sampleTrade("t1", "buyer", "spammer", 500, 20, 60, 60), nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if decList.Status != EligibilityDefer || !slices.Contains(decList.ReviewerCodes, ReasonListingSpamOnly) {
		t.Fatalf("want listing-spam defer, got %+v", decList)
	}
	// Also insufficient maturity should be present (0 prior partners).
	if !slices.Contains(decList.ReviewerCodes, ReasonInsufficientMaturity) {
		t.Fatalf("want insufficient maturity too, got %+v", decList)
	}

	// Sybil closed newbie cluster: s1, s2, s3 (age 15 <= CohortMaxAgeDays=21) trading only internally.
	sybilWindow := []TradeSample{
		sampleTrade("s12", "s1", "s2", 400, 10, 15, 15),
		sampleTrade("s23", "s2", "s3", 700, 11, 15, 15),
	}
	decSybil, err := EvaluateTradeEligibility(p, 100, sampleTrade("s31", "s3", "s1", 900, 12, 15, 15), sybilWindow, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decSybil.Status != EligibilityDefer || !slices.Contains(decSybil.ReviewerCodes, ReasonSybilClusterIsolation) {
		t.Fatalf("want sybil-cluster defer, got %+v", decSybil)
	}

	// Honest newbie trading with established veterans (age 90 > 21) does NOT trigger sybil cluster.
	honestNewbieWindow := []TradeSample{
		sampleTrade("hv1", "vet1", "new1", 400, 10, 90, 15),
		sampleTrade("hv2", "vet2", "new1", 700, 11, 90, 15),
	}
	decNewbie, err := EvaluateTradeEligibility(p, 100, sampleTrade("hv3", "vet3", "new1", 900, 12, 90, 15), honestNewbieWindow, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decNewbie.Status != EligibilityQualify || slices.Contains(decNewbie.ReviewerCodes, ReasonSybilClusterIsolation) {
		t.Fatalf("honest newbie trading with veterans must qualify, got %+v", decNewbie)
	}
	// Member-facing reason never discloses graph/other member identities.
	if decSybil.CoarseMemberReason != "under_review" {
		t.Fatalf("CoarseMemberReason leaked detail: %q", decSybil.CoarseMemberReason)
	}
}

func TestEvaluateTradeEligibilityOverflowAndValidation(t *testing.T) {
	p := fixtureAbusePolicy()
	// MaxInt64 amounts must not overflow tolerance or near-min checks.
	window := []TradeSample{
		sampleTrade("mat", "vet", "bob", math.MaxInt64, 10, 60, 60),
		sampleTrade("rec", "bob", "alice", math.MaxInt64, 11, 60, 60),
	}
	dec, err := EvaluateTradeEligibility(p, math.MaxInt64/2+1, sampleTrade("t1", "alice", "bob", math.MaxInt64, 12, 60, 60), window, 0)
	if err != nil {
		t.Fatalf("MaxInt64 tolerance check failed: %v", err)
	}
	if !slices.Contains(dec.ReviewerCodes, ReasonWashTradeReciprocity) {
		t.Fatalf("expected wash trade on identical MaxInt64 reciprocal trade, got %+v", dec)
	}

	// Future trades in window do not affect earlier decisions (causal replay safety).
	futureWindow := []TradeSample{
		sampleTrade("mat", "vet", "bob", 500, 5, 60, 60),
		sampleTrade("fut", "bob", "alice", 1000, 20, 60, 60), // after target.Day=10
	}
	decPast, err := EvaluateTradeEligibility(p, 100, sampleTrade("t1", "alice", "bob", 1000, 10, 60, 60), futureWindow, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decPast.Status != EligibilityQualify {
		t.Fatalf("future trade leaked into past eligibility: %+v", decPast)
	}

	// Validation errors.
	if _, err := EvaluateTradeEligibility(p, 0, sampleTrade("t1", "a", "b", 100, 1, 30, 30), nil, 0); !errors.Is(err, ErrAbusePolicy) {
		t.Errorf("minTradeMinor=0: got %v, want ErrAbusePolicy", err)
	}
	if _, err := EvaluateTradeEligibility(p, 100, sampleTrade("", "a", "b", 100, 1, 30, 30), nil, 0); !errors.Is(err, ErrInvalidTrade) {
		t.Errorf("empty txid: got %v, want ErrInvalidTrade", err)
	}
	if _, err := EvaluateTradeEligibility(p, 100, sampleTrade("t1", "a", "b", -1, 1, 30, 30), nil, 0); !errors.Is(err, ErrInvalidTrade) {
		t.Errorf("negative amount: got %v, want ErrInvalidTrade", err)
	}
	if _, err := EvaluateTradeEligibility(p, 100, sampleTrade("t1", "a", "b", 100, 1, 30, 30), nil, -1); !errors.Is(err, ErrInvalidTrade) {
		t.Errorf("negative listing count: got %v, want ErrInvalidTrade", err)
	}
}
