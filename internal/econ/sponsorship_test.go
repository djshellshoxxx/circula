package econ

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

// Test fixture policy only; NOT approved production policy.
func fixtureSponsorshipPolicy() SponsorshipPolicy {
	return SponsorshipPolicy{
		Version: "test-fixture-v1",
		DegreeWeightsBP: DegreeWeightsBP{
			Hop1:          2500,
			Hop2:          5000,
			Hop3Plus:      7500,
			AnonymousPool: 10000,
		},
		MinDistinctRecipients:        2,
		MaxSingleRecipientShareBP:    7000,
		RepeatPairDecayNum:           1,
		RepeatPairDecayDen:           2,
		MaxPairSponsorshipsPerWindow: 3,
		MaxCycleLength:               4,
		MinSponsorSettledTrades:      2,
		MinSponsorAccountDays:        14,
		AllowProbationarySponsor:     false,
		AllowProbationaryRecipient:   true,
		ListingParticipationWeightBP: 2000,
		PointsPerTrustBP:             100,
		MaxTrustUpliftBP:             500,
	}
}

func makeEvent(id, sponsor, recipient string, amount, recipBal, sponsorAvail int64, deg DegreeBucket) SponsorshipEvent {
	return SponsorshipEvent{
		ID:                          id,
		Sponsor:                     sponsor,
		Recipient:                   recipient,
		AmountMinor:                 amount,
		RecipientBalanceBeforeMinor: recipBal,
		SponsorAvailableMinor:       sponsorAvail,
		Degree:                      deg,
		SponsorProbationary:         false,
		RecipientProbationary:       false,
		SponsorSettledTrades:        5,
		SponsorAccountDays:          30,
		WindowDay:                   1,
	}
}

func TestSponsorshipPolicyValidate(t *testing.T) {
	if err := fixtureSponsorshipPolicy().Validate(); err != nil {
		t.Fatalf("valid fixture policy rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*SponsorshipPolicy)
	}{
		{"empty version", func(p *SponsorshipPolicy) { p.Version = "" }},
		{"hop1 zero", func(p *SponsorshipPolicy) { p.DegreeWeightsBP.Hop1 = 0 }},
		{"hop1 negative", func(p *SponsorshipPolicy) { p.DegreeWeightsBP.Hop1 = -1 }},
		{"hop2 below hop1", func(p *SponsorshipPolicy) { p.DegreeWeightsBP.Hop2 = p.DegreeWeightsBP.Hop1 - 1 }},
		{"hop3 below hop2", func(p *SponsorshipPolicy) { p.DegreeWeightsBP.Hop3Plus = p.DegreeWeightsBP.Hop2 - 1 }},
		{"pool below hop3", func(p *SponsorshipPolicy) { p.DegreeWeightsBP.AnonymousPool = p.DegreeWeightsBP.Hop3Plus - 1 }},
		{"pool above MaxFactorBP", func(p *SponsorshipPolicy) { p.DegreeWeightsBP.AnonymousPool = MaxFactorBP + 1 }},
		{"min distinct zero", func(p *SponsorshipPolicy) { p.MinDistinctRecipients = 0 }},
		{"min distinct above cap", func(p *SponsorshipPolicy) { p.MinDistinctRecipients = MaxRecipientsCap + 1 }},
		{"max share zero", func(p *SponsorshipPolicy) { p.MaxSingleRecipientShareBP = 0 }},
		{"max share above BPScale", func(p *SponsorshipPolicy) { p.MaxSingleRecipientShareBP = BPScale + 1 }},
		{"decay den zero", func(p *SponsorshipPolicy) { p.RepeatPairDecayDen = 0 }},
		{"decay den above max", func(p *SponsorshipPolicy) { p.RepeatPairDecayDen = MaxPolicyValue + 1 }},
		{"decay num zero", func(p *SponsorshipPolicy) { p.RepeatPairDecayNum = 0 }},
		{"decay num equals den", func(p *SponsorshipPolicy) { p.RepeatPairDecayNum = p.RepeatPairDecayDen }},
		{"max pair zero", func(p *SponsorshipPolicy) { p.MaxPairSponsorshipsPerWindow = 0 }},
		{"max pair above cap", func(p *SponsorshipPolicy) { p.MaxPairSponsorshipsPerWindow = MaxRepeatsCap + 1 }},
		{"max cycle 1", func(p *SponsorshipPolicy) { p.MaxCycleLength = 1 }},
		{"max cycle above cap", func(p *SponsorshipPolicy) { p.MaxCycleLength = MaxSponsorshipCycleLengthCap + 1 }},
		{"min trades negative", func(p *SponsorshipPolicy) { p.MinSponsorSettledTrades = -1 }},
		{"min days negative", func(p *SponsorshipPolicy) { p.MinSponsorAccountDays = -1 }},
		{"listing weight negative", func(p *SponsorshipPolicy) { p.ListingParticipationWeightBP = -1 }},
		{"listing weight equals BPScale", func(p *SponsorshipPolicy) { p.ListingParticipationWeightBP = BPScale }},
		{"points per trust bp zero", func(p *SponsorshipPolicy) { p.PointsPerTrustBP = 0 }},
		{"points per trust bp above max", func(p *SponsorshipPolicy) { p.PointsPerTrustBP = MaxPolicyValue + 1 }},
		{"max trust uplift negative", func(p *SponsorshipPolicy) { p.MaxTrustUpliftBP = -1 }},
		{"max trust uplift above BPScale", func(p *SponsorshipPolicy) { p.MaxTrustUpliftBP = BPScale + 1 }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := fixtureSponsorshipPolicy()
			tc.mutate(&p)
			err := p.Validate()
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if !errors.Is(err, ErrSponsorshipPolicy) {
				t.Fatalf("expected ErrSponsorshipPolicy, got %v", err)
			}
		})
	}
}

func TestEvaluateSponsorshipRejectionsAndValidation(t *testing.T) {
	p := fixtureSponsorshipPolicy()

	t.Run("self sponsorship by degree", func(t *testing.T) {
		ev := makeEvent("e1", "m-a", "m-b", 1000, -2000, 5000, DegreeSelf)
		d, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed || d.Reason != ReasonSelfSponsorship || d.DebtRepaidMinor != 0 || d.SponsorDebitMinor != 0 || d.TrustUpliftBP != 0 {
			t.Fatalf("unexpected decision: %+v", d)
		}
	})

	t.Run("self sponsorship by matching id", func(t *testing.T) {
		ev := makeEvent("e1", "m-a", "m-a", 1000, -2000, 5000, DegreeHop2)
		d, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed || d.Reason != ReasonSelfSponsorship || d.DebtRepaidMinor != 0 {
			t.Fatalf("unexpected decision: %+v", d)
		}
	})

	t.Run("non-positive amount", func(t *testing.T) {
		for _, amt := range []int64{0, -50} {
			ev := makeEvent("e1", "m-a", "m-b", amt, -2000, 5000, DegreeHop2)
			d, err := EvaluateSponsorship(p, ev, nil)
			if err != nil {
				t.Fatal(err)
			}
			if d.Allowed || d.Reason != ReasonNonPositiveAmount || d.SponsorDebitMinor != 0 {
				t.Fatalf("amount=%d unexpected decision: %+v", amt, d)
			}
		}
	})

	t.Run("exceeds sponsor available balance", func(t *testing.T) {
		ev := makeEvent("e1", "m-a", "m-b", 5001, -6000, 5000, DegreeHop2)
		d, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed || d.Reason != ReasonInsufficientSponsorBalance || d.SponsorDebitMinor != 0 || d.DebtRepaidMinor != 0 {
			t.Fatalf("unexpected decision: %+v", d)
		}
	})

	t.Run("probationary sponsor denied", func(t *testing.T) {
		ev := makeEvent("e1", "m-a", "m-b", 1000, -2000, 5000, DegreeHop2)
		ev.SponsorProbationary = true
		d, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed || d.Reason != ReasonSponsorProbationary {
			t.Fatalf("unexpected decision: %+v", d)
		}
	})

	t.Run("probationary recipient denied when disallowed", func(t *testing.T) {
		pNoRecip := p
		pNoRecip.AllowProbationaryRecipient = false
		ev := makeEvent("e1", "m-a", "m-b", 1000, -2000, 5000, DegreeHop2)
		ev.RecipientProbationary = true
		d, err := EvaluateSponsorship(pNoRecip, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed || d.Reason != ReasonRecipientProbationary {
			t.Fatalf("unexpected decision: %+v", d)
		}
	})

	t.Run("insufficient sponsor settled trades", func(t *testing.T) {
		ev := makeEvent("e1", "m-a", "m-b", 1000, -2000, 5000, DegreeHop2)
		ev.SponsorSettledTrades = 1
		d, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed || d.Reason != ReasonSponsorInsufficientTrades {
			t.Fatalf("unexpected decision: %+v", d)
		}
	})

	t.Run("insufficient sponsor account age", func(t *testing.T) {
		ev := makeEvent("e1", "m-a", "m-b", 1000, -2000, 5000, DegreeHop2)
		ev.SponsorAccountDays = 13
		d, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed || d.Reason != ReasonSponsorInsufficientAge {
			t.Fatalf("unexpected decision: %+v", d)
		}
	})

	t.Run("no eligible debt when balance zero or positive", func(t *testing.T) {
		for _, bal := range []int64{0, 1, 5000} {
			ev := makeEvent("e1", "m-a", "m-b", 1000, bal, 5000, DegreeHop2)
			d, err := EvaluateSponsorship(p, ev, nil)
			if err != nil {
				t.Fatal(err)
			}
			if d.Allowed || d.Reason != ReasonNoEligibleDebt || d.EligibleDebtMinor != 0 || d.DebtRepaidMinor != 0 || d.SponsorDebitMinor != 0 || d.ExcessRejectedMinor != 1000 || d.RecipientBalanceAfter != bal {
				t.Fatalf("bal=%d unexpected decision: %+v", bal, d)
			}
		}
	})

	t.Run("malformed events return error", func(t *testing.T) {
		bad := []SponsorshipEvent{
			makeEvent("", "m-a", "m-b", 100, -500, 500, DegreeHop1),
			makeEvent("e1", "", "m-b", 100, -500, 500, DegreeHop1),
			makeEvent("e1", "m-a", "", 100, -500, 500, DegreeHop1),
			makeEvent("e1", "m-a", "m-b", 100, -500, -1, DegreeHop1),
			makeEvent("e1", "m-a", "m-b", 100, -500, 500, DegreeBucket("unknown")),
			makeEvent("e1", "m-a", "m-b", 100, math.MinInt64, 500, DegreeHop1),
		}
		for i, ev := range bad {
			_, err := EvaluateSponsorship(p, ev, nil)
			if err == nil {
				t.Fatalf("case %d expected error", i)
			}
		}
		// Malformed history event also rejected.
		good := makeEvent("e1", "m-a", "m-b", 100, -500, 500, DegreeHop1)
		if _, err := EvaluateSponsorship(p, good, []SponsorshipEvent{bad[0]}); !errors.Is(err, ErrInvalidSponsorshipEvent) {
			t.Fatalf("expected ErrInvalidSponsorshipEvent for bad history, got %v", err)
		}
	})
}

func TestEvaluateSponsorshipDebtCapAndDoubleEntry(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	hist := []SponsorshipEvent{
		makeEvent("h1", "m-s", "m-r1", 1000, -2000, 5000, DegreeHop2),
	}
	ev := makeEvent("e2", "m-s", "m-r2", 1500, -600, 4000, DegreeHop3Plus)
	d, err := EvaluateSponsorship(p, ev, hist)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed || d.Reason != ReasonDebtCapped {
		t.Fatalf("expected allowed debt_capped, got %+v", d)
	}
	if d.EligibleDebtMinor != 600 || d.DebtRepaidMinor != 600 || d.SponsorDebitMinor != 600 || d.ExcessRejectedMinor != 900 || d.RecipientBalanceAfter != 0 {
		t.Fatalf("debt cap / double-entry violated: %+v", d)
	}
	// Weighted points: 600 * 7500 / 10000 = 450; 450 / 100 = 4 bp uplift.
	if d.WeightedCreditPoints != 450 || d.TrustUpliftBP != 4 || !d.DiversityMet {
		t.Fatalf("unexpected points/uplift: %+v", d)
	}
}

func TestEvaluateSponsorshipDegreeOrdering(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	p.MinDistinctRecipients = 1
	p.MaxSingleRecipientShareBP = BPScale

	buckets := []DegreeBucket{DegreeHop1, DegreeHop2, DegreeHop3Plus, DegreeAnonymousPool}
	var prev int64
	for i, deg := range buckets {
		ev := makeEvent("e1", "m-s", "m-r", 4000, -10000, 10000, deg)
		if deg == DegreeAnonymousPool {
			ev.Recipient = ""
		}
		d, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed {
			t.Fatalf("deg=%s denied: %+v", deg, d)
		}
		if i > 0 && d.WeightedCreditPoints < prev {
			t.Fatalf("deg=%s points %d < prev %d", deg, d.WeightedCreditPoints, prev)
		}
		prev = d.WeightedCreditPoints
	}
}

func TestEvaluateSponsorshipAntiReciprocityAndCycles(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	p.MinDistinctRecipients = 1
	p.MaxSingleRecipientShareBP = BPScale

	t.Run("reciprocal pair A<->B", func(t *testing.T) {
		hist := []SponsorshipEvent{
			makeEvent("h1", "m-b", "m-a", 1000, -2000, 5000, DegreeHop1),
		}
		ev := makeEvent("e2", "m-a", "m-b", 1000, -2000, 5000, DegreeHop1)
		d, err := EvaluateSponsorship(p, ev, hist)
		if err != nil {
			t.Fatal(err)
		}
		if !d.ReciprocalDetected || d.CycleDetected || d.Reason != ReasonReciprocalPair {
			t.Fatalf("expected reciprocal pair detection, got %+v", d)
		}
		if d.WeightedCreditPoints != 0 || d.TrustUpliftBP != 0 {
			t.Fatalf("expected zero points/uplift, got %+v", d)
		}
	})

	t.Run("3-node cycle A->B->C->A", func(t *testing.T) {
		hist := []SponsorshipEvent{
			makeEvent("h1", "m-b", "m-c", 1000, -2000, 5000, DegreeHop2),
			makeEvent("h2", "m-c", "m-a", 1000, -2000, 5000, DegreeHop2),
		}
		ev := makeEvent("e3", "m-a", "m-b", 1000, -2000, 5000, DegreeHop2)
		d, err := EvaluateSponsorship(p, ev, hist)
		if err != nil {
			t.Fatal(err)
		}
		if !d.CycleDetected || d.Reason != ReasonCyclicRing || d.WeightedCreditPoints != 0 || d.TrustUpliftBP != 0 {
			t.Fatalf("expected cycle detection with zero points, got %+v", d)
		}
	})

	t.Run("4-node cycle caught at MaxCycleLength=4 but not at 3", func(t *testing.T) {
		hist := []SponsorshipEvent{
			makeEvent("h1", "m-b", "m-c", 1000, -2000, 5000, DegreeHop2),
			makeEvent("h2", "m-c", "m-d", 1000, -2000, 5000, DegreeHop2),
			makeEvent("h3", "m-d", "m-a", 1000, -2000, 5000, DegreeHop2),
		}
		ev := makeEvent("e4", "m-a", "m-b", 1000, -2000, 5000, DegreeHop2)
		d4, err := EvaluateSponsorship(p, ev, hist)
		if err != nil {
			t.Fatal(err)
		}
		if !d4.CycleDetected || d4.Reason != ReasonCyclicRing || d4.WeightedCreditPoints != 0 {
			t.Fatalf("expected 4-node cycle detection, got %+v", d4)
		}

		p3 := p
		p3.MaxCycleLength = 3
		d3, err := EvaluateSponsorship(p3, ev, hist)
		if err != nil {
			t.Fatal(err)
		}
		if d3.CycleDetected {
			t.Fatalf("unexpected cycle detection at MaxCycleLength=3: %+v", d3)
		}
	})

	t.Run("anonymous pool is immune to targeted reciprocity", func(t *testing.T) {
		hist := []SponsorshipEvent{
			makeEvent("h1", "m-b", "m-a", 1000, -2000, 5000, DegreeHop1),
			makeEvent("h2", "m-a", "pool-token", 1000, -2000, 5000, DegreeAnonymousPool),
		}
		ev := makeEvent("e3", "m-a", "", 1000, -2000, 4000, DegreeAnonymousPool)
		d, err := EvaluateSponsorship(p, ev, hist)
		if err != nil {
			t.Fatal(err)
		}
		if d.ReciprocalDetected || d.CycleDetected || !d.Allowed || d.WeightedCreditPoints != 1000 {
			t.Fatalf("expected anonymous pool immune to reciprocity, got %+v", d)
		}
	})

	t.Run("ineligible history event cannot poison reciprocity", func(t *testing.T) {
		badHist := []SponsorshipEvent{
			makeEvent("h1", "m-b", "m-a", 1000, 100, 5000, DegreeHop1),   // no eligible debt
			makeEvent("h2", "m-b", "m-a", 6000, -2000, 5000, DegreeHop1), // insufficient sponsor balance
			makeEvent("h3", "m-b", "m-b", 1000, -2000, 5000, DegreeSelf), // self sponsorship
		}
		ev := makeEvent("e4", "m-a", "m-b", 1000, -2000, 5000, DegreeHop1)
		d, err := EvaluateSponsorship(p, ev, badHist)
		if err != nil {
			t.Fatal(err)
		}
		if d.ReciprocalDetected || d.CycleDetected || d.WeightedCreditPoints == 0 {
			t.Fatalf("invalid history poisoned evaluation: %+v", d)
		}
	})

	t.Run("event present in history is not double counted", func(t *testing.T) {
		ev := makeEvent("e1", "m-a", "m-b", 1000, -2000, 5000, DegreeHop2)
		d1, err := EvaluateSponsorship(p, ev, nil)
		if err != nil {
			t.Fatal(err)
		}
		d2, err := EvaluateSponsorship(p, ev, []SponsorshipEvent{ev})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(d1, d2) {
			t.Fatalf("self-inclusion changed result:\n%+v\n%+v", d1, d2)
		}
	})
}

func TestEvaluateSponsorshipRepeatDecayPairCapAndDiversity(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	p.MinDistinctRecipients = 2
	p.MaxSingleRecipientShareBP = 7000
	p.MaxPairSponsorshipsPerWindow = 3

	// Diversity unmet on single recipient.
	e1 := makeEvent("e1", "m-s", "m-a", 1000, -5000, 10000, DegreeHop2)
	d1, err := EvaluateSponsorship(p, e1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d1.DiversityMet || d1.Reason != ReasonDiversityUnmet || d1.WeightedCreditPoints != 0 || d1.TrustUpliftBP != 0 {
		t.Fatalf("expected diversity unmet, got %+v", d1)
	}

	// Second recipient satisfies diversity and share <= 7000 BP (1000 / 2000 = 5000 BP).
	e2 := makeEvent("e2", "m-s", "m-b", 1000, -5000, 9000, DegreeHop2)
	d2, err := EvaluateSponsorship(p, e2, []SponsorshipEvent{e1})
	if err != nil {
		t.Fatal(err)
	}
	if !d2.DiversityMet || d2.WeightedCreditPoints != 500 || d2.MaxRecipientShareBP != 5000 {
		t.Fatalf("expected diverse second event weighted 500, got %+v", d2)
	}

	// Repeat to m-b decays by 1/2: 500 -> 250. Total m-b=2000/3000=6666 BP <= 7000 BP.
	e3 := makeEvent("e3", "m-s", "m-b", 1000, -5000, 8000, DegreeHop2)
	d3, err := EvaluateSponsorship(p, e3, []SponsorshipEvent{e1, e2})
	if err != nil {
		t.Fatal(err)
	}
	if d3.PairCountInWindow != 2 || d3.WeightedCreditPoints != 250 {
		t.Fatalf("expected repeat decay to 250, got %+v", d3)
	}

	// 3rd to m-b would exceed share cap (3000/4000=7500 > 7000).
	e4 := makeEvent("e4", "m-s", "m-b", 1000, -5000, 7000, DegreeHop2)
	d4, err := EvaluateSponsorship(p, e4, []SponsorshipEvent{e1, e2, e3})
	if err != nil {
		t.Fatal(err)
	}
	if d4.DiversityMet || d4.Reason != ReasonDiversityUnmet || d4.WeightedCreditPoints != 0 {
		t.Fatalf("expected concentration cap denial, got %+v", d4)
	}

	// 4th to m-b after adding m-c hits pair cap (MaxPairSponsorshipsPerWindow=3).
	ec := makeEvent("ec", "m-s", "m-c", 5000, -8000, 7000, DegreeHop2)
	e5 := makeEvent("e5", "m-s", "m-b", 1000, -5000, 6000, DegreeHop2)
	d5, err := EvaluateSponsorship(p, e5, []SponsorshipEvent{e1, e2, e3, e4, ec})
	if err != nil {
		t.Fatal(err)
	}
	if !d5.PairCapReached || d5.Reason != ReasonPairCapReached || d5.WeightedCreditPoints != 0 || d5.TrustUpliftBP != 0 {
		t.Fatalf("expected pair cap reached, got %+v", d5)
	}
}

func TestScoreSponsorWindowAndListingSynergy(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	events := []SponsorshipEvent{
		makeEvent("e1", "m-s", "m-a", 10000, -20000, 50000, DegreeHop2), // 5000 pts
		makeEvent("e2", "m-s", "m-b", 10000, -20000, 40000, DegreeHop2), // 5000 pts
		makeEvent("e3", "m-s", "m-a", 10000, -20000, 30000, DegreeHop2), // repeat: 2500 pts
	}
	// Total raw/clean pts = 12500. Base uplift = 12500/100 = 125 bp.
	sumNoList, err := ScoreSponsorWindow(p, "m-s", events, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !sumNoList.DiversityMet || sumNoList.WeightedCreditPoints != 12500 || sumNoList.BaseTrustUpliftBP != 125 || sumNoList.ListingSynergyBP != 0 || sumNoList.TrustUpliftBP != 125 {
		t.Fatalf("unexpected summary without listings: %+v", sumNoList)
	}

	// Listings alone (Trades=0, TradePoints=0) MUST produce zero synergy!
	listOnly := &ScoreBreakdown{Listings: 50, ListingPoints: 500, Trades: 0, TradePoints: 0, Total: 500}
	sumListOnly, err := ScoreSponsorWindow(p, "m-s", events, listOnly)
	if err != nil {
		t.Fatal(err)
	}
	if sumListOnly.ListingSynergyBP != 0 || sumListOnly.TrustUpliftBP != 125 {
		t.Fatalf("listings alone yielded synergy: %+v", sumListOnly)
	}

	// Trades + listings yields bounded synergy (< BaseTrustUpliftBP and <= MaxTrustUpliftBP).
	mixed := &ScoreBreakdown{Listings: 10, ListingPoints: 50, Trades: 2, TradePoints: 100, Total: 150}
	sumMixed, err := ScoreSponsorWindow(p, "m-s", events, mixed)
	if err != nil {
		t.Fatal(err)
	}
	// maxSynergy = floor(125 * 2000 / 10000) = 25; synergy = floor(25 * 50 / 100) = 12.
	if sumMixed.ListingSynergyBP != 12 || sumMixed.TrustUpliftBP != 137 {
		t.Fatalf("unexpected listing synergy: %+v", sumMixed)
	}

	// Spamming listings way beyond TradePoints caps synergy at maxSynergy (25 < 125).
	spam := &ScoreBreakdown{Listings: 1000, ListingPoints: 50000, Trades: 2, TradePoints: 100, Total: 50100}
	sumSpam, err := ScoreSponsorWindow(p, "m-s", events, spam)
	if err != nil {
		t.Fatal(err)
	}
	if sumSpam.ListingSynergyBP != 25 || sumSpam.ListingSynergyBP >= sumSpam.BaseTrustUpliftBP {
		t.Fatalf("listing spam exceeded bound: %+v", sumSpam)
	}

	// MaxTrustUpliftBP hard cap applies even with huge volume + synergy.
	pCap := p
	pCap.MaxTrustUpliftBP = 130
	sumCap, err := ScoreSponsorWindow(pCap, "m-s", events, mixed)
	if err != nil {
		t.Fatal(err)
	}
	if sumCap.TrustUpliftBP != 130 {
		t.Fatalf("expected TrustUpliftBP capped at 130, got %+v", sumCap)
	}

	// Diversity unmet prevents listing synergy from bypassing diversity.
	single := []SponsorshipEvent{
		makeEvent("e1", "m-s", "m-a", 10000, -20000, 50000, DegreeHop2),
	}
	sumSingle, err := ScoreSponsorWindow(p, "m-s", single, mixed)
	if err != nil {
		t.Fatal(err)
	}
	if sumSingle.DiversityMet || sumSingle.WeightedCreditPoints != 0 || sumSingle.ListingSynergyBP != 0 || sumSingle.TrustUpliftBP != 0 {
		t.Fatalf("listings bypassed diversity: %+v", sumSingle)
	}

	// Negative breakdown rejected.
	if _, err := ScoreSponsorWindow(p, "m-s", events, &ScoreBreakdown{Trades: -1}); !errors.Is(err, ErrInput) {
		t.Fatalf("expected ErrInput for negative breakdown, got %v", err)
	}
}

func TestScoreSponsorWindowPoolTokenCannotSpoofDiversity(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	p.MinDistinctRecipients = 3
	events := []SponsorshipEvent{
		makeEvent("e1", "m-s", "m-a", 1000, -5000, 10000, DegreeHop2),
		makeEvent("e2", "m-s", "pool-1", 1000, -5000, 9000, DegreeAnonymousPool),
		makeEvent("e3", "m-s", "pool-2", 1000, -5000, 8000, DegreeAnonymousPool),
	}
	// Pool counts as at most 1 non-targeted bucket -> distinct = 2 < 3.
	sum, err := ScoreSponsorWindow(p, "m-s", events, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.DiversityMet || sum.DistinctRecipients != 2 || sum.WeightedCreditPoints != 0 {
		t.Fatalf("pool tokens spoofed diversity: %+v", sum)
	}
}

func TestScoreSponsorWindowDeterminism(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	events := []SponsorshipEvent{
		makeEvent("e1", "m-s", "m-a", 2000, -5000, 20000, DegreeHop2),
		makeEvent("e2", "m-s", "m-b", 2000, -5000, 18000, DegreeHop3Plus),
		makeEvent("e3", "m-b", "m-c", 1000, -5000, 10000, DegreeHop2),
		makeEvent("e4", "m-s", "m-c", 1500, -5000, 16000, DegreeHop1),
	}
	bd := &ScoreBreakdown{Listings: 4, ListingPoints: 20, Trades: 3, TradePoints: 120, Total: 140}
	a, err := ScoreSponsorWindow(p, "m-s", events, bd)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ScoreSponsorWindow(p, "m-s", events, bd)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("non-deterministic summary:\n%+v\n%+v", a, b)
	}
}

func TestScoreSponsorWindowRingWithDecoyEarnsZero(t *testing.T) {
	p := fixtureSponsorshipPolicy()
	events := []SponsorshipEvent{
		makeEvent("e1", "m-a", "m-b", 1000, -5000, 10000, DegreeHop1),
		makeEvent("e2", "m-b", "m-c", 1000, -5000, 10000, DegreeHop1),
		makeEvent("e3", "m-c", "m-a", 1000, -5000, 10000, DegreeHop1),
		// Decoy honest donation by m-a; clean recipients = 1 < MinDistinctRecipients (2).
		makeEvent("e4", "m-a", "m-honest", 1000, -5000, 9000, DegreeHop3Plus),
	}
	sum, err := ScoreSponsorWindow(p, "m-a", events, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.CycleEvents != 1 || sum.DiversityMet || sum.WeightedCreditPoints != 0 || sum.TrustUpliftBP != 0 {
		t.Fatalf("ring with decoy earned credit: %+v", sum)
	}
}
