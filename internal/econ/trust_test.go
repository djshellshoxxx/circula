package econ

import (
	"errors"
	"testing"
)

func fixtureTrustPolicy() TrustPolicy {
	return TrustPolicy{
		Version:                "fixture-trust-v1",
		MinEligibleTrades:      5,
		PriorPositive:          2,
		PriorTotal:             4,
		ReliabilityWeightBP:    5000,
		BreadthWeightBP:        2000,
		StandingWeightBP:       2000,
		SponsorshipWeightBP:    1000,
		MaxSponsorshipWeightBP: 1500,
		TargetDistinctPartners: 10,
		MaxSponsorshipUpliftBP: 5000,
		DisputePenaltyBP:       3000,
		ReversalPenaltyBP:      1000,
	}
}

func TestTrustPolicyValidation(t *testing.T) {
	base := fixtureTrustPolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("fixture must be valid: %v", err)
	}
	cases := map[string]func(*TrustPolicy){
		"empty version":                func(p *TrustPolicy) { p.Version = "" },
		"zero min eligible trades":     func(p *TrustPolicy) { p.MinEligibleTrades = 0 },
		"min eligible above bound":     func(p *TrustPolicy) { p.MinEligibleTrades = MaxTrustTradesCap + 1 },
		"negative prior positive":      func(p *TrustPolicy) { p.PriorPositive = -1 },
		"zero prior total":             func(p *TrustPolicy) { p.PriorTotal = 0 },
		"prior total above bound":      func(p *TrustPolicy) { p.PriorTotal = MaxTrustPriorCap + 1 },
		"prior positive > prior total": func(p *TrustPolicy) { p.PriorPositive = p.PriorTotal + 1 },
		"zero reliability weight":      func(p *TrustPolicy) { p.ReliabilityWeightBP = 0; p.BreadthWeightBP = 7000 },
		"negative breadth weight":      func(p *TrustPolicy) { p.BreadthWeightBP = -1 },
		"negative standing weight":     func(p *TrustPolicy) { p.StandingWeightBP = -1 },
		"negative sponsorship weight":  func(p *TrustPolicy) { p.SponsorshipWeightBP = -1 },
		"weights sum below BPScale":    func(p *TrustPolicy) { p.ReliabilityWeightBP-- },
		"weights sum above BPScale":    func(p *TrustPolicy) { p.ReliabilityWeightBP++ },
		"sponsorship exceeds max":      func(p *TrustPolicy) { p.MaxSponsorshipWeightBP = p.SponsorshipWeightBP - 1 },
		"max sponsorship >= BPScale":   func(p *TrustPolicy) { p.MaxSponsorshipWeightBP = BPScale },
		"sponsorship equals reliability": func(p *TrustPolicy) {
			p.ReliabilityWeightBP = 4000
			p.BreadthWeightBP = 1000
			p.StandingWeightBP = 1000
			p.SponsorshipWeightBP = 4000
			p.MaxSponsorshipWeightBP = 4000
		},
		"zero target distinct partners": func(p *TrustPolicy) { p.TargetDistinctPartners = 0 },
		"target partners above bound":   func(p *TrustPolicy) { p.TargetDistinctPartners = MaxTrustTradesCap + 1 },
		"negative sponsorship uplift":   func(p *TrustPolicy) { p.MaxSponsorshipUpliftBP = -1 },
		"sponsorship uplift > BPScale":  func(p *TrustPolicy) { p.MaxSponsorshipUpliftBP = BPScale + 1 },
		"negative dispute penalty":      func(p *TrustPolicy) { p.DisputePenaltyBP = -1 },
		"dispute penalty > BPScale":     func(p *TrustPolicy) { p.DisputePenaltyBP = BPScale + 1 },
		"negative reversal penalty":     func(p *TrustPolicy) { p.ReversalPenaltyBP = -1 },
		"reversal penalty > BPScale":    func(p *TrustPolicy) { p.ReversalPenaltyBP = BPScale + 1 },
	}
	for name, mutate := range cases {
		p := base
		mutate(&p)
		if err := p.Validate(); !errors.Is(err, ErrTrustPolicy) {
			t.Errorf("%s: got %v, want ErrTrustPolicy", name, err)
		}
	}
}

func TestTrustSignalsValidation(t *testing.T) {
	p := fixtureTrustPolicy()
	cases := map[string]TrustSignals{
		"negative eligible":       {EligibleTrades: -1},
		"eligible above cap":      {EligibleTrades: MaxTrustTradesCap + 1},
		"negative positive":       {EligibleTrades: 5, PositiveOutcomes: -1},
		"positive > eligible":     {EligibleTrades: 5, PositiveOutcomes: 6},
		"negative partners":       {EligibleTrades: 5, DistinctPartners: -1},
		"partners > eligible":     {EligibleTrades: 5, DistinctPartners: 6},
		"negative disputes":       {EligibleTrades: 5, DisputesUpheldAgainst: -1},
		"disputes > eligible":     {EligibleTrades: 5, DisputesUpheldAgainst: 6},
		"negative reversals":      {EligibleTrades: 5, ReversedTrades: -1},
		"reversals > eligible":    {EligibleTrades: 5, ReversedTrades: 6},
		"negative sponsorship":    {EligibleTrades: 5, SponsorshipContributionBP: -1},
		"sponsorship above 10000": {EligibleTrades: 5, SponsorshipContributionBP: BPScale + 1},
	}
	for name, s := range cases {
		if _, err := ComputeTrustScore(p, s); !errors.Is(err, ErrTrustSignals) {
			t.Errorf("%s: got %v, want ErrTrustSignals", name, err)
		}
	}
}

func TestComputeTrustScoreInsufficientEvidenceAndTiers(t *testing.T) {
	p := fixtureTrustPolicy() // MinEligibleTrades = 5

	// 4 trades: insufficient -> ScoreBP and components explicitly 0.
	low, err := ComputeTrustScore(p, TrustSignals{
		EligibleTrades: 4, PositiveOutcomes: 4, DistinctPartners: 4, SponsorshipContributionBP: 5000,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if low.SufficientEvidence || low.ScoreBP != 0 || low.ReliabilityBP != 0 || low.BreadthBP != 0 || low.StandingBP != 0 || low.SponsorshipBP != 0 {
		t.Fatalf("insufficient evidence must return unrated zeros: %+v", low)
	}
	if low.ConfidenceTier != TrustTierInsufficient || low.EligibleTrades != 4 || low.PolicyVersion != p.Version {
		t.Fatalf("unexpected metadata: %+v", low)
	}

	// 5 trades -> low; 10 -> moderate; 20 -> high.
	for _, tc := range []struct {
		trades int64
		tier   string
	}{
		{5, TrustTierLow},
		{9, TrustTierLow},
		{10, TrustTierModerate},
		{19, TrustTierModerate},
		{20, TrustTierHigh},
	} {
		sc, err := ComputeTrustScore(p, TrustSignals{EligibleTrades: tc.trades, PositiveOutcomes: tc.trades, DistinctPartners: tc.trades})
		if err != nil {
			t.Fatalf("trades=%d: %v", tc.trades, err)
		}
		if !sc.SufficientEvidence || sc.ConfidenceTier != tc.tier {
			t.Errorf("trades=%d: got (sufficient=%v, tier=%q), want (true, %q)", tc.trades, sc.SufficientEvidence, sc.ConfidenceTier, tc.tier)
		}
	}
}

func TestComputeTrustScoreExactBayesianAndComponents(t *testing.T) {
	p := fixtureTrustPolicy()
	// Eligible=6, Pos=5, Prior=2/4 -> (5+2)/(6+4) = 7/10 = 7000 bp.
	// DistinctPartners=5, Target=10 -> 5000 bp.
	// Disputes=1 (3000), Reversals=1 (1000) -> Standing = 10000 - 4000 = 6000 bp.
	// Sponsorship=8000, MaxUplift=5000 -> capped at 5000 bp.
	// Weighted = 7000*5000 + 5000*2000 + 6000*2000 + 5000*1000
	//          = 35_000_000 + 10_000_000 + 12_000_000 + 5_000_000 = 62_000_000.
	// ScoreBP = 62_000_000 / 10000 = 6200.
	sc, err := ComputeTrustScore(p, TrustSignals{
		EligibleTrades:            6,
		PositiveOutcomes:          5,
		DistinctPartners:          5,
		DisputesUpheldAgainst:     1,
		ReversedTrades:            1,
		SponsorshipContributionBP: 8000,
	})
	if err != nil {
		t.Fatalf("ComputeTrustScore: %v", err)
	}
	if sc.ReliabilityBP != 7000 || sc.BreadthBP != 5000 || sc.StandingBP != 6000 || sc.SponsorshipBP != 5000 || sc.ScoreBP != 6200 {
		t.Fatalf("unexpected score breakdown: %+v", sc)
	}
}

func TestComputeTrustScorePrivacyModeParity(t *testing.T) {
	p := fixtureTrustPolicy()
	samples := []TrustSignals{
		{EligibleTrades: 3, PositiveOutcomes: 3, DistinctPartners: 3},
		{EligibleTrades: 6, PositiveOutcomes: 5, DistinctPartners: 4, SponsorshipContributionBP: 2500},
		{EligibleTrades: 20, PositiveOutcomes: 18, DistinctPartners: 10, DisputesUpheldAgainst: 1, ReversedTrades: 2},
		{EligibleTrades: 12, PositiveOutcomes: 12, DistinctPartners: 8, DefaultFlagged: true},
	}
	for i, base := range samples {
		pub := base
		pub.PrivacyModeUsed = false
		priv := base
		priv.PrivacyModeUsed = true
		s1, err := ComputeTrustScore(p, pub)
		if err != nil {
			t.Fatalf("sample %d pub: %v", i, err)
		}
		s2, err := ComputeTrustScore(p, priv)
		if err != nil {
			t.Fatalf("sample %d priv: %v", i, err)
		}
		if s1 != s2 {
			t.Fatalf("sample %d privacy parity violated: %+v vs %+v", i, s1, s2)
		}
	}
}

func TestComputeTrustScoreMonotonicity(t *testing.T) {
	p := fixtureTrustPolicy()

	// Positive settled trades never decrease ReliabilityBP or ScoreBP.
	var prevRel, prevScore int64
	for n := int64(5); n <= 30; n++ {
		sc, err := ComputeTrustScore(p, TrustSignals{
			EligibleTrades:   n,
			PositiveOutcomes: n - 1, // starts imperfect (4/5), converges toward 1
			DistinctPartners: 5,
		})
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if sc.ReliabilityBP < prevRel || sc.ScoreBP < prevScore {
			t.Fatalf("non-monotonic in positive trades at n=%d: rel %d<%d score %d<%d", n, sc.ReliabilityBP, prevRel, sc.ScoreBP, prevScore)
		}
		prevRel, prevScore = sc.ReliabilityBP, sc.ScoreBP
	}

	// Distinct partners never decrease BreadthBP or ScoreBP.
	var prevBreadth int64
	prevScore = 0
	for k := int64(0); k <= 12; k++ {
		sc, err := ComputeTrustScore(p, TrustSignals{
			EligibleTrades:   12,
			PositiveOutcomes: 10,
			DistinctPartners: k,
		})
		if err != nil {
			t.Fatalf("k=%d: %v", k, err)
		}
		if sc.BreadthBP < prevBreadth || sc.ScoreBP < prevScore {
			t.Fatalf("non-monotonic in partners at k=%d: %+v", k, sc)
		}
		prevBreadth, prevScore = sc.BreadthBP, sc.ScoreBP
	}

	// Disputes never increase StandingBP or ScoreBP.
	prevStanding := BPScale + 1
	prevScore = BPScale + 1
	for d := int64(0); d <= 5; d++ {
		sc, err := ComputeTrustScore(p, TrustSignals{
			EligibleTrades:        10,
			PositiveOutcomes:      10,
			DistinctPartners:      10,
			DisputesUpheldAgainst: d,
		})
		if err != nil {
			t.Fatalf("d=%d: %v", d, err)
		}
		if sc.StandingBP > prevStanding || sc.ScoreBP > prevScore {
			t.Fatalf("dispute raised score at d=%d: %+v", d, sc)
		}
		prevStanding, prevScore = sc.StandingBP, sc.ScoreBP
	}
}

func TestComputeTrustScoreSponsorshipBoundedDefaultAndExtreme(t *testing.T) {
	p := fixtureTrustPolicy()
	// Max sponsorship with default flag and zero positive/partners:
	// ReliabilityBP = floor((0+2)*10000/(10+4)) = 1428 (714 bp contribution),
	// StandingBP = 0, BreadthBP = 0, SponsorshipBP = 5000 (500 bp contribution).
	sc, err := ComputeTrustScore(p, TrustSignals{
		EligibleTrades:            10,
		PositiveOutcomes:          0,
		DistinctPartners:          0,
		DefaultFlagged:            true,
		SponsorshipContributionBP: BPScale,
	})
	if err != nil {
		t.Fatalf("ComputeTrustScore: %v", err)
	}
	if sc.StandingBP != 0 || sc.SponsorshipBP != p.MaxSponsorshipUpliftBP || sc.ReliabilityBP != 1428 || sc.ScoreBP != 1214 {
		t.Fatalf("sponsorship/default bounds failed: %+v", sc)
	}
	// With zero prior and zero positive/partners, sponsorship alone cannot exceed SponsorshipWeightBP.
	zeroPrior := p
	zeroPrior.PriorPositive = 0
	scZero, err := ComputeTrustScore(zeroPrior, TrustSignals{
		EligibleTrades:            10,
		PositiveOutcomes:          0,
		DistinctPartners:          0,
		DefaultFlagged:            true,
		SponsorshipContributionBP: BPScale,
	})
	if err != nil {
		t.Fatalf("zeroPrior ComputeTrustScore: %v", err)
	}
	if scZero.ReliabilityBP != 0 || scZero.StandingBP != 0 || scZero.ScoreBP > zeroPrior.SponsorshipWeightBP {
		t.Fatalf("zero-prior sponsorship bound failed: %+v", scZero)
	}

	// Extreme trade counts must not overflow.
	huge, err := ComputeTrustScore(p, TrustSignals{
		EligibleTrades:        MaxTrustTradesCap,
		PositiveOutcomes:      MaxTrustTradesCap,
		DistinctPartners:      MaxTrustTradesCap,
		DisputesUpheldAgainst: MaxTrustTradesCap,
		ReversedTrades:        MaxTrustTradesCap,
	})
	if err != nil {
		t.Fatalf("huge ComputeTrustScore: %v", err)
	}
	if huge.StandingBP != 0 || huge.ScoreBP < 0 || huge.ScoreBP > BPScale {
		t.Fatalf("unexpected huge result: %+v", huge)
	}
	// Replay determinism.
	again, err := ComputeTrustScore(p, TrustSignals{
		EligibleTrades:        MaxTrustTradesCap,
		PositiveOutcomes:      MaxTrustTradesCap,
		DistinctPartners:      MaxTrustTradesCap,
		DisputesUpheldAgainst: MaxTrustTradesCap,
		ReversedTrades:        MaxTrustTradesCap,
	})
	if err != nil || again != huge {
		t.Fatalf("non-deterministic: %+v vs %+v (%v)", huge, again, err)
	}
}
