package econ

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

// Synthetic test fixture policy only; NOT approved production policy.
func testCompositePolicy() EconomicStandingPolicy {
	prob := Owner20261216ProbationPolicy("test-prob-20261216", 1000, 3000)
	prob.MinCompletedTradesForGraduation = 4
	prob.MinDistinctPartnersForGraduation = 3
	prob.MaxMemberLimitMinor = 5000

	return EconomicStandingPolicy{
		Probation: prob,
		TrustLimit: TrustLimitSchedule{
			Enabled:         true,
			Version:         "test-tl-v1",
			MinLimitMinor:   1000,
			BaselineScoreBP: 5000,
			MaxUpliftBP:     5000,
			MaxReductionBP:  5000,
		},
		Trust: TrustPolicy{
			Version:                "test-trust-v1",
			MinEligibleTrades:      4,
			PriorPositive:          1,
			PriorTotal:             2,
			ReliabilityWeightBP:    5000,
			BreadthWeightBP:        2000,
			StandingWeightBP:       2000,
			SponsorshipWeightBP:    1000,
			MaxSponsorshipWeightBP: 2000,
			TargetDistinctPartners: 4,
			MaxSponsorshipUpliftBP: 5000,
			DisputePenaltyBP:       2000,
			ReversalPenaltyBP:      1000,
		},
		Sponsorship: SponsorshipPolicy{
			Version: "test-sp-v1",
			DegreeWeightsBP: DegreeWeightsBP{
				Hop1:          2500,
				Hop2:          5000,
				Hop3Plus:      7500,
				AnonymousPool: 10000,
			},
			MinDistinctRecipients:        2,
			MaxSingleRecipientShareBP:    6000,
			RepeatPairDecayNum:           1,
			RepeatPairDecayDen:           2,
			MaxPairSponsorshipsPerWindow: 2,
			MaxCycleLength:               4,
			MinSponsorSettledTrades:      2,
			MinSponsorAccountDays:        10,
			AllowProbationarySponsor:     false,
			AllowProbationaryRecipient:   true,
			ListingParticipationWeightBP: 2000,
			PointsPerTrustBP:             1,
			MaxTrustUpliftBP:             1000,
		},
		Participation: ParticipationPolicy{
			Activity: ActivityPolicy{
				Version:              "test-act-v1",
				ListingWeight:        1,
				TradeWeight:          10,
				NewCounterpartyBonus: 5,
				UniqueItemBonus:      3,
				RepeatDecayNum:       1,
				RepeatDecayDen:       2,
				MaxRepeatsCounted:    2,
				MaxListingsCounted:   5,
			},
			StrictAggregateListingCap:        true,
			MinTradeValueMinor:               100,
			MinDistinctPartnersForActivation: 1,
			MinDistinctPartnersForGraduation: 3,
			DormancyWindowDays:               20,
			ReactivationCooldownDays:         60,
			TargetPartnersForFullDiversity:   4,
			TargetItemsForFullDiversity:      4,
			MinCohort:                        10,
		},
		Abuse: AbusePolicy{
			Version:                   "test-abu-v1",
			RollingWindowDays:         30,
			MinAccountAgeDays:         14,
			MinDistinctCounterparties: 2,
			MaxPairTradesPerWindow:    3,
			WashAmountToleranceBP:     500,
			MaxCycleLength:            5,
			MaxDustSplitTradesPerDay:  3,
			ListingSpamMinListings:    10,
			MaxInternalClusterRatioBP: 8000,
			CohortMaxAgeDays:          21,
		},
	}
}

func honestMemberFixture(member string, privacyMode bool) MemberEconomicInput {
	// Partner p1 appears twice so p1 reaches MinDistinctCounterparties=2 on
	// the second trade, plus p2/p3/p4 give 4 distinct partners total.
	// To ensure every payee has >= 2 distinct counterparties when screened
	// causally, seed one prior background trade per payee with an external peer.
	records := []SettledActivityRecord{
		{Kind: ActivityPurchase, Member: member, Counterparty: "p0", Item: "seeds", AmountMinor: 350, Day: 9, VerifiedDistinctPerson: true},
		{Kind: ActivityListing, Member: member, Item: "bike", Day: 1},
		{Kind: ActivityListing, Member: member, Item: "tutoring", Day: 2},
		{Kind: ActivitySale, Member: member, Counterparty: "p1", Item: "bike", AmountMinor: 500, Day: 10, VerifiedDistinctPerson: true},
		{Kind: ActivityPurchase, Member: member, Counterparty: "p2", Item: "bread", AmountMinor: 400, Day: 12, VerifiedDistinctPerson: true},
		{Kind: ActivitySale, Member: member, Counterparty: "p3", Item: "tutoring", AmountMinor: 600, Day: 14, VerifiedDistinctPerson: true},
		{Kind: ActivityPurchase, Member: member, Counterparty: "p4", Item: "repair", AmountMinor: 700, Day: 16, VerifiedDistinctPerson: true},
	}
	// External background trades give p1..p4 >= 2 distinct counterparties when
	// screened causally as payees; t-0 seeds a first partner for member so t-1..t-4
	// all qualify (t-0 itself is deferred because p0 has only member as partner).
	samples := []TradeSample{
		{TxID: "bg-1", Payer: "ext-1", Payee: "p1", AmountMinor: 450, Day: 5, PayerAccountAgeDays: 90, PayeeAccountAgeDays: 60},
		{TxID: "bg-2", Payer: "ext-2", Payee: "p3", AmountMinor: 450, Day: 6, PayerAccountAgeDays: 90, PayeeAccountAgeDays: 60},
		{TxID: "bg-3", Payer: "ext-3", Payee: "p2", AmountMinor: 450, Day: 7, PayerAccountAgeDays: 90, PayeeAccountAgeDays: 60},
		{TxID: "bg-4", Payer: "ext-4", Payee: "p4", AmountMinor: 450, Day: 8, PayerAccountAgeDays: 90, PayeeAccountAgeDays: 60},
		{TxID: "t-0", Payer: member, Payee: "p0", AmountMinor: 350, Day: 9, PayerAccountAgeDays: 39, PayeeAccountAgeDays: 60},
		{TxID: "t-1", Payer: "p1", Payee: member, AmountMinor: 500, Day: 10, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 40},
		{TxID: "t-2", Payer: member, Payee: "p2", AmountMinor: 400, Day: 12, PayerAccountAgeDays: 40, PayeeAccountAgeDays: 60},
		{TxID: "t-3", Payer: "p3", Payee: member, AmountMinor: 600, Day: 14, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 45},
		{TxID: "t-4", Payer: member, Payee: "p4", AmountMinor: 700, Day: 16, PayerAccountAgeDays: 45, PayeeAccountAgeDays: 60},
	}

	sponsorship := []SponsorshipEvent{
		{
			ID:                          "sp-1",
			Sponsor:                     member,
			Recipient:                   "indebted-a",
			AmountMinor:                 500,
			RecipientBalanceBeforeMinor: -1000,
			SponsorAvailableMinor:       2000,
			Degree:                      DegreeHop2,
			SponsorSettledTrades:        5,
			SponsorAccountDays:          45,
			WindowDay:                   18,
		},
		{
			ID:                          "sp-2",
			Sponsor:                     member,
			Recipient:                   "indebted-b",
			AmountMinor:                 500,
			RecipientBalanceBeforeMinor: -1000,
			SponsorAvailableMinor:       1500,
			Degree:                      DegreeHop3Plus,
			SponsorSettledTrades:        5,
			SponsorAccountDays:          45,
			WindowDay:                   19,
		},
	}

	return MemberEconomicInput{
		MemberID:              member,
		DaysSinceJoin:         45,
		PrivacyModeUsed:       privacyMode,
		GuaranteeBackingMinor: 500, // ignored because Owner20261216ProbationPolicy disables guarantees
		ActivityRecords:       records,
		SponsorshipEvents:     sponsorship,
		TradeSamples:          samples,
	}
}

func TestCompositePolicyValidation(t *testing.T) {
	if err := (EconomicStandingPolicy{}).Validate(); err == nil {
		t.Fatal("expected zero EconomicStandingPolicy to fail Validate")
	}
	p := testCompositePolicy()
	if err := p.Validate(); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	// Check sub-policy sentinel propagation.
	badTrust := p
	badTrust.Trust.SponsorshipWeightBP = badTrust.Trust.ReliabilityWeightBP
	if err := badTrust.Validate(); !errors.Is(err, ErrTrustPolicy) {
		t.Fatalf("expected ErrTrustPolicy, got %v", err)
	}
	badProb := p
	badProb.Probation.MaxMemberLimitMinor = 0
	if err := badProb.Validate(); !errors.Is(err, ErrCreditPolicy) {
		t.Fatalf("expected ErrCreditPolicy, got %v", err)
	}
}

func TestCompositeInputValidation(t *testing.T) {
	p := testCompositePolicy()
	neg := int64(-1)
	cases := []struct {
		name string
		in   MemberEconomicInput
	}{
		{"empty member", MemberEconomicInput{}},
		{"negative days", MemberEconomicInput{MemberID: "m1", DaysSinceJoin: -1}},
		{"negative disputes", MemberEconomicInput{MemberID: "m1", DisputesUpheldAgainst: -1}},
		{"negative guarantee", MemberEconomicInput{MemberID: "m1", GuaranteeBackingMinor: -1}},
		{"negative override", MemberEconomicInput{MemberID: "m1", AdminOverrideMinor: &neg}},
		{"negative outcomes", MemberEconomicInput{MemberID: "m1", EligibleTradeOutcomes: &neg}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := EvaluateMemberEconomicStanding(p, tc.in); !errors.Is(err, ErrEconomicStandingInput) {
				t.Fatalf("expected ErrEconomicStandingInput, got %v", err)
			}
		})
	}
}

func TestCompositeNewMemberProbationAndListingOnlySpammer(t *testing.T) {
	p := testCompositePolicy()

	// New member on day 0 with zero trades starts at 0.5x reference trade (500)
	// for 30 days with no trust penalty and no false precision.
	newMem, err := EvaluateMemberEconomicStanding(p, MemberEconomicInput{
		MemberID:              "newbie",
		DaysSinceJoin:         5,
		GuaranteeBackingMinor: 1000, // ignored while guarantees are off
	})
	if err != nil {
		t.Fatalf("new member eval: %v", err)
	}
	if !newMem.Limit.Probationary || newMem.Limit.EffectiveLimitMinor != 500 {
		t.Fatalf("expected probationary limit 500, got %+v", newMem.Limit)
	}
	if newMem.Limit.GuaranteeAppliedMinor != 0 || newMem.Limit.TrustAdjustmentMinor != 0 {
		t.Fatalf("expected zero guarantee and zero trust adjustment, got %+v", newMem.Limit)
	}
	if newMem.Trust.SufficientEvidence || newMem.Trust.ScoreBP != 0 || newMem.Trust.ConfidenceTier != TrustTierInsufficient {
		t.Fatalf("expected insufficient trust with score 0, got %+v", newMem.Trust)
	}

	// Listing-only spammer publishes 25 listings with 0 trades: cannot graduate,
	// cannot activate, cannot inflate trust score or sponsorship synergy.
	var spamRecords []SettledActivityRecord
	for i := 0; i < 25; i++ {
		spamRecords = append(spamRecords, SettledActivityRecord{
			Kind:   ActivityListing,
			Member: "spammer",
			Item:   fmt.Sprintf("item-%d", i),
			Day:    i,
		})
	}
	spam, err := EvaluateMemberEconomicStanding(p, MemberEconomicInput{
		MemberID:        "spammer",
		DaysSinceJoin:   60,
		ActivityRecords: spamRecords,
		TradeSamples: []TradeSample{
			// Even attempting one trade after 25 listings is deferred by listing_spam_only.
			{TxID: "sp-t1", Payer: "buyer", Payee: "spammer", AmountMinor: 500, Day: 30, PayerAccountAgeDays: 90, PayeeAccountAgeDays: 60},
		},
		SponsorshipEvents: []SponsorshipEvent{
			{
				ID:                          "sp-spam-1",
				Sponsor:                     "spammer",
				Recipient:                   "deb-1",
				AmountMinor:                 200,
				RecipientBalanceBeforeMinor: -500,
				SponsorAvailableMinor:       1000,
				Degree:                      DegreeHop3Plus,
				SponsorSettledTrades:        5,
				SponsorAccountDays:          60,
				WindowDay:                   31,
			},
			{
				ID:                          "sp-spam-2",
				Sponsor:                     "spammer",
				Recipient:                   "deb-2",
				AmountMinor:                 200,
				RecipientBalanceBeforeMinor: -500,
				SponsorAvailableMinor:       800,
				Degree:                      DegreeHop3Plus,
				SponsorSettledTrades:        5,
				SponsorAccountDays:          60,
				WindowDay:                   32,
			},
		},
	})
	if err != nil {
		t.Fatalf("spammer eval: %v", err)
	}
	if spam.Participation.Activated || spam.Participation.Graduated {
		t.Fatalf("listing spammer must not activate or graduate: %+v", spam.Participation)
	}
	if spam.VerifiedTrades != 0 || spam.AbuseFlaggedTrades != 1 {
		t.Fatalf("expected 0 verified and 1 flagged trade, got verified=%d flagged=%d", spam.VerifiedTrades, spam.AbuseFlaggedTrades)
	}
	if spam.Sponsorship.ListingSynergyBP != 0 {
		t.Fatalf("listing spammer must earn zero listing synergy, got %d", spam.Sponsorship.ListingSynergyBP)
	}
	if spam.Trust.SufficientEvidence || spam.Trust.ScoreBP != 0 {
		t.Fatalf("listing spammer must earn zero trust score, got %+v", spam.Trust)
	}
	if !spam.Limit.Probationary || spam.Limit.EffectiveLimitMinor != 500 {
		t.Fatalf("listing spammer must stay probationary at 500, got %+v", spam.Limit)
	}
}

func TestCompositeHonestMemberGraduatesWithStrictPrivacyParity(t *testing.T) {
	p := testCompositePolicy()

	plain, err := EvaluateMemberEconomicStanding(p, honestMemberFixture("honest-a", false))
	if err != nil {
		t.Fatalf("plain eval: %v", err)
	}
	priv, err := EvaluateMemberEconomicStanding(p, honestMemberFixture("honest-a", true))
	if err != nil {
		t.Fatalf("privacy eval: %v", err)
	}

	if !reflect.DeepEqual(plain.Trust, priv.Trust) {
		t.Fatalf("privacy parity broken on TrustScore:\nplain=%+v\npriv=%+v", plain.Trust, priv.Trust)
	}
	if !reflect.DeepEqual(plain.Limit, priv.Limit) {
		t.Fatalf("privacy parity broken on Limit:\nplain=%+v\npriv=%+v", plain.Limit, priv.Limit)
	}

	if !plain.Participation.Graduated || !plain.Participation.TwoWayBalanced {
		t.Fatalf("expected honest member graduated and two-way balanced: %+v", plain.Participation)
	}
	if plain.VerifiedTrades != 4 || plain.VerifiedDistinctPartners != 4 || plain.AbuseFlaggedTrades != 1 {
		t.Fatalf("unexpected honest screening: verified=%d partners=%d flagged=%d decisions=%+v",
			plain.VerifiedTrades, plain.VerifiedDistinctPartners, plain.AbuseFlaggedTrades, plain.AbuseDecisions)
	}
	if !plain.Trust.SufficientEvidence || plain.Trust.ScoreBP <= 5000 {
		t.Fatalf("expected verified trust above baseline, got %+v", plain.Trust)
	}
	if plain.Sponsorship.BaseTrustUpliftBP == 0 || plain.Sponsorship.ListingSynergyBP == 0 {
		t.Fatalf("expected bounded sponsorship uplift and listing synergy, got %+v", plain.Sponsorship)
	}
	if plain.Sponsorship.TrustUpliftBP > p.Sponsorship.MaxTrustUpliftBP {
		t.Fatalf("sponsorship uplift %d exceeded cap %d", plain.Sponsorship.TrustUpliftBP, p.Sponsorship.MaxTrustUpliftBP)
	}
	if plain.Limit.Probationary || plain.Limit.EffectiveLimitMinor <= p.Probation.GraduatedLimitMinor {
		t.Fatalf("expected graduated trust-uplifted limit > %d, got %+v", p.Probation.GraduatedLimitMinor, plain.Limit)
	}
	if plain.Limit.EffectiveLimitMinor > p.Probation.MaxMemberLimitMinor {
		t.Fatalf("limit %d exceeded hard max %d", plain.Limit.EffectiveLimitMinor, p.Probation.MaxMemberLimitMinor)
	}
	if plain.Limit.GuaranteeAppliedMinor != 0 {
		t.Fatalf("guarantees must stay disabled under Owner20261216ProbationPolicy, got %+v", plain.Limit)
	}
}

func TestCompositeWashAndRingCannotInflateTrustOrSponsorship(t *testing.T) {
	p := testCompositePolicy()

	// Wash pair (mature accounts) ping-ponging 1000 minor back and forth, plus
	// reciprocal sponsorship A <-> B.
	inflatedOutcomes := int64(10)
	in := MemberEconomicInput{
		MemberID:              "ring-a",
		DaysSinceJoin:         60,
		EligibleTradeOutcomes: &inflatedOutcomes, // attempt to inject unverified positive outcomes
		ActivityRecords: []SettledActivityRecord{
			{Kind: ActivitySale, Member: "ring-a", Counterparty: "ring-b", Item: "i1", AmountMinor: 1000, Day: 10, VerifiedDistinctPerson: true},
			{Kind: ActivityPurchase, Member: "ring-a", Counterparty: "ring-b", Item: "i2", AmountMinor: 1000, Day: 11, VerifiedDistinctPerson: true},
			{Kind: ActivitySale, Member: "ring-a", Counterparty: "ring-c", Item: "i3", AmountMinor: 1000, Day: 12, VerifiedDistinctPerson: true},
			{Kind: ActivityPurchase, Member: "ring-a", Counterparty: "ring-c", Item: "i4", AmountMinor: 1000, Day: 13, VerifiedDistinctPerson: true},
			{Kind: ActivitySale, Member: "ring-a", Counterparty: "ring-b", Item: "i5", AmountMinor: 1000, Day: 14, VerifiedDistinctPerson: true},
			{Kind: ActivityPurchase, Member: "ring-a", Counterparty: "ring-b", Item: "i6", AmountMinor: 1000, Day: 15, VerifiedDistinctPerson: true},
		},
		TradeSamples: []TradeSample{
			// 2-cycle wash trades
			{TxID: "w1", Payer: "ring-b", Payee: "ring-a", AmountMinor: 1000, Day: 10, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60},
			{TxID: "w2", Payer: "ring-a", Payee: "ring-b", AmountMinor: 1000, Day: 11, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60},
			// 3-cycle ring: ring-a -> ring-c -> ring-b -> ring-a
			{TxID: "r1", Payer: "ring-c", Payee: "ring-a", AmountMinor: 1000, Day: 12, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60},
			{TxID: "r2", Payer: "ring-a", Payee: "ring-c", AmountMinor: 1000, Day: 13, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60},
			{TxID: "r3", Payer: "ring-b", Payee: "ring-c", AmountMinor: 1000, Day: 13, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60},
			{TxID: "r4", Payer: "ring-b", Payee: "ring-a", AmountMinor: 1000, Day: 14, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60},
			{TxID: "r5", Payer: "ring-a", Payee: "ring-b", AmountMinor: 1000, Day: 15, PayerAccountAgeDays: 60, PayeeAccountAgeDays: 60},
		},
		SponsorshipEvents: []SponsorshipEvent{
			{
				ID: "sp-ab", Sponsor: "ring-a", Recipient: "ring-b",
				AmountMinor: 500, RecipientBalanceBeforeMinor: -1000, SponsorAvailableMinor: 2000,
				Degree: DegreeHop1, SponsorSettledTrades: 5, SponsorAccountDays: 60, WindowDay: 16,
			},
			{
				ID: "sp-ba", Sponsor: "ring-b", Recipient: "ring-a",
				AmountMinor: 500, RecipientBalanceBeforeMinor: -1000, SponsorAvailableMinor: 2000,
				Degree: DegreeHop1, SponsorSettledTrades: 5, SponsorAccountDays: 60, WindowDay: 17,
			},
			{
				ID: "sp-ac", Sponsor: "ring-a", Recipient: "ring-c",
				AmountMinor: 500, RecipientBalanceBeforeMinor: -1000, SponsorAvailableMinor: 1500,
				Degree: DegreeHop1, SponsorSettledTrades: 5, SponsorAccountDays: 60, WindowDay: 18,
			},
			{
				ID: "sp-cb", Sponsor: "ring-c", Recipient: "ring-b",
				AmountMinor: 500, RecipientBalanceBeforeMinor: -1000, SponsorAvailableMinor: 1500,
				Degree: DegreeHop1, SponsorSettledTrades: 5, SponsorAccountDays: 60, WindowDay: 19,
			},
		},
	}

	got, err := EvaluateMemberEconomicStanding(p, in)
	if err != nil {
		t.Fatalf("ring eval: %v", err)
	}
	if got.AbuseFlaggedTrades == 0 {
		t.Fatal("expected ring/wash trades to be flagged")
	}
	if got.VerifiedTrades >= 4 {
		t.Fatalf("wash/ring member must not reach MinEligibleTrades=4, got verified=%d flagged=%d",
			got.VerifiedTrades, got.AbuseFlaggedTrades)
	}
	if got.Trust.SufficientEvidence || got.Trust.ScoreBP != 0 {
		t.Fatalf("wash/ring member must not earn trust score, got %+v", got.Trust)
	}
	if got.Sponsorship.ReciprocalEvents == 0 || got.Sponsorship.CycleEvents == 0 {
		t.Fatalf("expected reciprocal and cycle sponsorship detections, got %+v", got.Sponsorship)
	}
	if got.Sponsorship.WeightedCreditPoints != 0 || got.Sponsorship.TrustUpliftBP != 0 {
		t.Fatalf("reciprocal/cyclic sponsor must earn zero points and uplift, got %+v", got.Sponsorship)
	}
	if !got.Limit.Probationary || got.Limit.EffectiveLimitMinor != 500 {
		t.Fatalf("wash/ring member must stay probationary at 500, got %+v", got.Limit)
	}
}

func TestCompositeDefaultFlagAndSuspensionRestrictToZero(t *testing.T) {
	p := testCompositePolicy()

	for _, tc := range []struct {
		name      string
		defFlag   bool
		suspended bool
	}{
		{"default_flagged", true, false},
		{"suspended", false, true},
		{"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := honestMemberFixture("restricted-m", false)
			in.DefaultFlagged = tc.defFlag
			in.Suspended = tc.suspended
			got, err := EvaluateMemberEconomicStanding(p, in)
			if err != nil {
				t.Fatalf("eval: %v", err)
			}
			if got.Limit.EffectiveLimitMinor != 0 {
				t.Fatalf("expected limit 0, got %+v", got.Limit)
			}
			if tc.defFlag && (!got.Limit.BlockedByDefaultFlag || got.Trust.StandingBP != 0) {
				t.Fatalf("default flag must block limit and zero standing: limit=%+v trust=%+v", got.Limit, got.Trust)
			}
		})
	}
}

func TestCompositeReplayDeterministicAcrossInputOrdering(t *testing.T) {
	p := testCompositePolicy()
	in1 := honestMemberFixture("det-m", false)
	in2 := honestMemberFixture("det-m", false)
	// Reverse ActivityRecords and TradeSamples order.
	for i, j := 0, len(in2.ActivityRecords)-1; i < j; i, j = i+1, j-1 {
		in2.ActivityRecords[i], in2.ActivityRecords[j] = in2.ActivityRecords[j], in2.ActivityRecords[i]
	}
	for i, j := 0, len(in2.TradeSamples)-1; i < j; i, j = i+1, j-1 {
		in2.TradeSamples[i], in2.TradeSamples[j] = in2.TradeSamples[j], in2.TradeSamples[i]
	}

	r1, err := EvaluateMemberEconomicStanding(p, in1)
	if err != nil {
		t.Fatalf("r1: %v", err)
	}
	r2, err := EvaluateMemberEconomicStanding(p, in2)
	if err != nil {
		t.Fatalf("r2: %v", err)
	}
	if !reflect.DeepEqual(r1, r2) {
		t.Fatalf("non-deterministic result across input permutations:\nr1=%+v\nr2=%+v", r1, r2)
	}
}

func TestCompositeDuplicateTxIDCannotDoubleCount(t *testing.T) {
	p := testCompositePolicy()
	in := honestMemberFixture("dup-m", false)
	// Append exact copy of t-1..t-4.
	for _, s := range in.TradeSamples {
		if s.Payer == "dup-m" || s.Payee == "dup-m" {
			in.TradeSamples = append(in.TradeSamples, s)
		}
	}
	got, err := EvaluateMemberEconomicStanding(p, in)
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	base, err := EvaluateMemberEconomicStanding(p, honestMemberFixture("dup-m", false))
	if err != nil {
		t.Fatalf("base: %v", err)
	}
	if got.VerifiedTrades != base.VerifiedTrades || got.Trust.ScoreBP != base.Trust.ScoreBP {
		t.Fatalf("duplicate TxID inflated standing: got=%+v base=%+v", got, base)
	}
	if got.AbuseFlaggedTrades <= base.AbuseFlaggedTrades {
		t.Fatalf("expected duplicate TxIDs to be denied, got flagged=%d base=%d",
			got.AbuseFlaggedTrades, base.AbuseFlaggedTrades)
	}
}
