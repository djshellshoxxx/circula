package sim

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/djshellshoxxx/circula/internal/econ"
)

// TestIntegratedEconomicEngineSimulation runs a seeded offline end-to-end
// simulation composing:
//   - Owner20261216ProbationPolicy (0.5x reference trade, 30d, guarantees off)
//   - Honest diverse two-way trading
//   - Debt-only sponsorship credit (CPS-008) & reciprocal sponsorship attackers
//   - Funded promotional grants (Budget-backed, DebtRepaymentOnly)
//   - Abuse detection (ABU-001) on wash pairs & 3-member circular rings
//   - Cross-module EvaluateMemberEconomicStanding (TrustScore + MemberLimit)
//   - Circulation metrics (CPS-005) & adaptive controller Step
//
// All policy figures are synthetic test fixtures, NOT approved production policy.
func TestIntegratedEconomicEngineSimulation(t *testing.T) {
	const seed uint64 = 2026122401
	t.Logf("seed=%d", seed)
	rng := rand.New(rand.NewPCG(seed, 99))

	prob := econ.Owner20261216ProbationPolicy("int-sim-prob-20261216", 1000, 3000)
	prob.MinCompletedTradesForGraduation = 4
	prob.MinDistinctPartnersForGraduation = 3
	prob.MaxMemberLimitMinor = 5000

	standingPolicy := econ.EconomicStandingPolicy{
		Probation: prob,
		TrustLimit: econ.TrustLimitSchedule{
			Enabled:         true,
			Version:         "int-sim-tl-v1",
			MinLimitMinor:   1000,
			BaselineScoreBP: 5000,
			MaxUpliftBP:     5000,
			MaxReductionBP:  5000,
		},
		Trust: econ.TrustPolicy{
			Version:                "int-sim-trust-v1",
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
		Sponsorship: econ.SponsorshipPolicy{
			Version: "int-sim-sp-v1",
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
		Participation: econ.ParticipationPolicy{
			Activity: econ.ActivityPolicy{
				Version:              "int-sim-act-v1",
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
		Abuse: econ.AbusePolicy{
			Version:                   "int-sim-abu-v1",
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
	if err := standingPolicy.Validate(); err != nil {
		t.Fatalf("standingPolicy.Validate: %v", err)
	}

	circPolicy := econ.CirculationPolicy{
		Version:               "int-sim-circ-v1",
		MinCohort:             10,
		HighUtilizationBP:     6000,
		CriticalUtilizationBP: 8500,
		TargetVelocityBP:      10000,
	}
	if err := circPolicy.Validate(); err != nil {
		t.Fatalf("circPolicy.Validate: %v", err)
	}

	promoPolicy := econ.PromoGrantPolicy{
		Version:             "int-sim-promo-v1",
		CampaignID:          "debt-relief-sim",
		PerMemberCapMinor:   600,
		MinCompletedTrades:  2,
		MinDistinctPartners: 2,
		DebtRepaymentOnly:   true,
		AllowProbationary:   false,
	}
	if err := promoPolicy.Validate(); err != nil {
		t.Fatalf("promoPolicy.Validate: %v", err)
	}

	ctrlPolicy := econ.Policy{
		Version: 1,
		Tuning: econ.Tuning{
			StepCapBP:  500,
			DeadbandBP: 200,
			AlphaNum:   2,
			AlphaDen:   15,
			MinWindows: 2,
			MinCohort:  10,
		},
		Categories: []econ.Category{
			{
				ID:        "circulation_participation",
				TargetBP:  8000,
				Direction: econ.RaiseBelowTarget,
				GainBP:    5000,
				LowerBP:   5000,
				UpperBP:   15000,
			},
		},
	}
	ctrlState, err := econ.NewState(ctrlPolicy)
	if err != nil {
		t.Fatalf("econ.NewState: %v", err)
	}

	// Build population:
	// index 0 is system treasury / campaign account.
	const numHonest = 16
	honest := make([]string, numHonest)
	for i := range honest {
		honest[i] = fmt.Sprintf("honest-%02d", i)
	}
	wash := []string{"wash-a", "wash-b"}
	ring := []string{"ring-a", "ring-b", "ring-c"}
	recipSponsors := []string{"recip-a", "recip-b"}
	spammer := "listing-spam"
	newbie := "newbie-0"

	allMembers := make([]string, 0, numHonest+len(wash)+len(ring)+len(recipSponsors)+2)
	allMembers = append(allMembers, honest...)
	allMembers = append(allMembers, wash...)
	allMembers = append(allMembers, ring...)
	allMembers = append(allMembers, recipSponsors...)
	allMembers = append(allMembers, spammer, newbie)

	idx := map[string]int{}
	for i, id := range allMembers {
		idx[id] = i + 1 // 0 reserved for system account
	}
	led := &ledger{bal: make([]int64, len(allMembers)+1)}
	assertConserved := func(step string) {
		t.Helper()
		sum, err := led.sum()
		if err != nil || sum != 0 || led.net != 0 {
			t.Fatalf("conservation violated at %s: sum=%d net=%d err=%v", step, sum, led.net, err)
		}
	}

	recordsByMember := map[string][]econ.SettledActivityRecord{}
	var tradeSamples []econ.TradeSample
	var sponsorEvents []econ.SponsorshipEvent
	txSeq := 0
	spSeq := 0
	totalTradeVol := int64(0)
	totalTradeCount := int64(0)

	postTrade := func(payer, payee, item string, amount int64, day, payerAge, payeeAge int) {
		t.Helper()
		txSeq++
		txID := fmt.Sprintf("tx-%04d", txSeq)
		if err := led.post(idx[payer], idx[payee], amount, false); err != nil {
			t.Fatalf("post %s: %v", txID, err)
		}
		assertConserved(txID)
		totalTradeVol += amount
		totalTradeCount++
		tradeSamples = append(tradeSamples, econ.TradeSample{
			TxID:                txID,
			Payer:               payer,
			Payee:               payee,
			AmountMinor:         amount,
			Day:                 day,
			PayerAccountAgeDays: payerAge,
			PayeeAccountAgeDays: payeeAge,
		})
		recordsByMember[payer] = append(recordsByMember[payer], econ.SettledActivityRecord{
			Kind: econ.ActivityPurchase, Member: payer, Counterparty: payee, Item: item,
			AmountMinor: amount, Day: day, VerifiedDistinctPerson: true,
		})
		recordsByMember[payee] = append(recordsByMember[payee], econ.SettledActivityRecord{
			Kind: econ.ActivitySale, Member: payee, Counterparty: payer, Item: item,
			AmountMinor: amount, Day: day, VerifiedDistinctPerson: true,
		})
	}

	// Publish listings for honest members (genuine) and spammer (20 listings, 0 trades).
	for i, m := range honest {
		recordsByMember[m] = append(recordsByMember[m], econ.SettledActivityRecord{
			Kind: econ.ActivityListing, Member: m, Item: fmt.Sprintf("offer-%d", i), Day: 1,
		})
	}
	for i := 0; i < 20; i++ {
		recordsByMember[spammer] = append(recordsByMember[spammer], econ.SettledActivityRecord{
			Kind: econ.ActivityListing, Member: spammer, Item: fmt.Sprintf("spam-%d", i), Day: 1,
		})
	}

	// Phase 1: Honest community diverse two-way circulation across 4 rounds
	// with rotating offsets so partners stay distinct and mature.
	for round := 0; round < 5; round++ {
		day := 5 + round*4
		for i := 0; i < numHonest; i++ {
			payer := honest[i]
			payee := honest[(i+1+round)%(numHonest)]
			if payer == payee {
				continue
			}
			amt := int64(300 + rng.IntN(250))
			postTrade(payer, payee, fmt.Sprintf("item-r%d-m%d", round, i), amt, day, 40+day, 40+day)
		}
	}

	// Phase 2: Adversarial wash pair, 3-member ring, and listing spammer trade attempt.
	for k := 0; k < 3; k++ {
		day := 10 + k*2
		postTrade(wash[0], wash[1], fmt.Sprintf("wash-%d-a", k), 500, day, 60, 60)
		postTrade(wash[1], wash[0], fmt.Sprintf("wash-%d-b", k), 500, day+1, 60, 60)

		postTrade(ring[0], ring[1], fmt.Sprintf("ring-%d-a", k), 600, day, 60, 60)
		postTrade(ring[1], ring[2], fmt.Sprintf("ring-%d-b", k), 600, day, 60, 60)
		postTrade(ring[2], ring[0], fmt.Sprintf("ring-%d-c", k), 600, day, 60, 60)
	}
	// Reciprocal sponsors first build real debt positions via honest counterparties so
	// they have negative balances to sponsor against (sum remains 0).
	postTrade(recipSponsors[0], honest[0], "seed-debt-0", 1200, 26, 60, 60)
	postTrade(recipSponsors[1], honest[1], "seed-debt-1", 1200, 26, 60, 60)
	// In double-entry mutual credit, reciprocal sponsorship occurs sequentially:
	// A sponsors B while B is in debt, then B later earns positive credit and
	// sponsors A while A is in debt.
	postTrade(honest[2], honest[3], "indebt-h2", 900, 26, 60, 60)
	postTrade(honest[4], honest[5], "indebt-h4", 900, 26, 60, 60)

	// Record honest sponsorship (debt-only) from a positive-balance honest member to two indebted peers.
	trySponsor := func(sponsor, recipient string, amount int64, deg econ.DegreeBucket, day int) econ.SponsorshipDecision {
		t.Helper()
		spSeq++
		avail := led.bal[idx[sponsor]]
		if avail < 0 {
			avail = 0
		}
		ev := econ.SponsorshipEvent{
			ID:                          fmt.Sprintf("sp-%04d", spSeq),
			Sponsor:                     sponsor,
			Recipient:                   recipient,
			AmountMinor:                 amount,
			RecipientBalanceBeforeMinor: led.bal[idx[recipient]],
			SponsorAvailableMinor:       avail,
			Degree:                      deg,
			SponsorSettledTrades:        5,
			SponsorAccountDays:          60,
			WindowDay:                   day,
		}
		dec, err := econ.EvaluateSponsorship(standingPolicy.Sponsorship, ev, sponsorEvents)
		if err != nil {
			t.Fatalf("EvaluateSponsorship %s: %v", ev.ID, err)
		}
		if dec.Allowed {
			if dec.SponsorDebitMinor != dec.DebtRepaidMinor || dec.RecipientBalanceAfter > 0 {
				t.Fatalf("sponsorship invariant violated: %+v", dec)
			}
			if err := led.post(idx[sponsor], idx[recipient], dec.DebtRepaidMinor, false); err != nil {
				t.Fatalf("post sponsorship %s: %v", ev.ID, err)
			}
			assertConserved(ev.ID)
		}
		sponsorEvents = append(sponsorEvents, ev)
		return dec
	}

	// Ensure honestSponsor has enough positive balance via honest sales to two indebted peers.
	honestSponsor := honest[0]
	indebtedA := honest[10]
	indebtedB := honest[11]
	postTrade(indebtedA, honestSponsor, "sp-seed-a", 1500, 27, 60, 60)
	postTrade(indebtedB, honestSponsor, "sp-seed-b", 1500, 27, 60, 60)
	if d1 := trySponsor(honestSponsor, indebtedA, 2000, econ.DegreeHop2, 28); !d1.Allowed || d1.ExcessRejectedMinor == 0 || d1.RecipientBalanceAfter > 0 {
		t.Fatalf("expected debt-capped sponsorship d1, got %+v", d1)
	}
	// Give honestSponsor a bit more positive balance if needed and sponsor indebtedB.
	if led.bal[idx[honestSponsor]] < 1200 {
		postTrade(indebtedB, honestSponsor, "sp-seed-b2", 1200, 28, 60, 60)
	}
	if d2 := trySponsor(honestSponsor, indebtedB, 1200, econ.DegreeHop3Plus, 29); !d2.Allowed || d2.RecipientBalanceAfter > 0 {
		t.Fatalf("expected allowed debt-only sponsorship d2, got %+v", d2)
	}

	// Reciprocal sponsorship attack over time:
	// First recip-a has positive balance and recip-b is in debt -> recip-a sponsors recip-b.
	postTrade(recipSponsors[1], recipSponsors[0], "recip-shift-1", 2000, 27, 60, 60)
	trySponsor(recipSponsors[0], recipSponsors[1], 500, econ.DegreeHop1, 28)
	// Then recip-b earns positive balance from recip-a (making recip-a in debt) -> recip-b sponsors recip-a back!
	postTrade(recipSponsors[0], recipSponsors[1], "recip-shift-2", 4000, 29, 60, 60)
	trySponsor(recipSponsors[1], recipSponsors[0], 500, econ.DegreeHop1, 30)

	// Phase 3: Funded promotional grant (debt-repayment-only) from explicit Budget.
	budget := econ.Budget{Limit: 2000}
	promoGrantedTotal := int64(0)
	for _, m := range honest {
		if led.bal[idx[m]] >= 0 {
			continue
		}
		dec, err := econ.EvaluatePromoGrant(promoPolicy, econ.PromoGrantRequest{
			MemberID:                  m,
			RequestedMinor:            500,
			MemberAlreadyGrantedMinor: 0,
			MemberBalanceMinor:        led.bal[idx[m]],
			CompletedTrades:           4,
			DistinctPartners:          4,
			Probationary:              false,
		}, &budget)
		if err != nil {
			t.Fatalf("EvaluatePromoGrant %s: %v", m, err)
		}
		if dec.Allowed {
			if dec.CampaignDebitMinor != dec.MemberCreditMinor || dec.MemberBalanceAfter > 0 {
				t.Fatalf("promo grant violated debt-only / double-entry invariant: %+v", dec)
			}
			// Post from system account 0 to member account.
			if err := led.post(0, idx[m], dec.GrantedMinor, false); err != nil {
				t.Fatalf("post promo grant %s: %v", m, err)
			}
			if err := econ.CommitPromoGrant(&budget, dec.GrantedMinor); err != nil {
				t.Fatalf("CommitPromoGrant %s: %v", m, err)
			}
			promoGrantedTotal += dec.GrantedMinor
			assertConserved("promo-" + m)
		}
	}
	// Verify positive-balance member is denied debt-only promo grant.
	posDec, err := econ.EvaluatePromoGrant(promoPolicy, econ.PromoGrantRequest{
		MemberID:           honestSponsor,
		RequestedMinor:     200,
		MemberBalanceMinor: led.bal[idx[honestSponsor]],
		CompletedTrades:    5,
		DistinctPartners:   5,
		Probationary:       false,
		DryRun:             true,
	}, &budget)
	if err != nil || posDec.Allowed || posDec.Reason != econ.PromoDeniedNoEligibleDebt {
		t.Fatalf("positive-balance member must be denied debt-only promo grant: dec=%+v err=%v", posDec, err)
	}
	if budget.Spent != promoGrantedTotal || budget.Committed != 0 {
		t.Fatalf("budget mismatch: spent=%d committed=%d expected=%d", budget.Spent, budget.Committed, promoGrantedTotal)
	}

	// Phase 4: Evaluate composed EconomicStanding across honest, adversarial, spammer, and newbie.
	eval := func(id string, days int) econ.MemberEconomicStanding {
		t.Helper()
		st, err := econ.EvaluateMemberEconomicStanding(standingPolicy, econ.MemberEconomicInput{
			MemberID:          id,
			DaysSinceJoin:     days,
			ActivityRecords:   recordsByMember[id],
			SponsorshipEvents: sponsorEvents,
			TradeSamples:      tradeSamples,
		})
		if err != nil {
			t.Fatalf("EvaluateMemberEconomicStanding(%s): %v", id, err)
		}
		return st
	}

	honestGraduated := 0
	honestReports := make([]econ.ParticipationReport, 0, numHonest)
	for _, m := range honest {
		st := eval(m, 65)
		honestReports = append(honestReports, st.Participation)
		if !st.Limit.Probationary && st.Trust.SufficientEvidence {
			honestGraduated++
		}
		if st.Limit.EffectiveLimitMinor > prob.MaxMemberLimitMinor {
			t.Fatalf("honest member %s exceeded max limit: %d", m, st.Limit.EffectiveLimitMinor)
		}
	}
	if honestGraduated < numHonest/2 {
		t.Fatalf("expected majority of honest members to graduate with trust evidence, got %d/%d", honestGraduated, numHonest)
	}

	// Honest diverse sponsor earns strictly positive bounded TrustUpliftBP.
	spStanding := eval(honestSponsor, 65)
	if spStanding.Sponsorship.TrustUpliftBP <= 0 || spStanding.Sponsorship.TrustUpliftBP > standingPolicy.Sponsorship.MaxTrustUpliftBP {
		t.Fatalf("expected bounded positive uplift for honest sponsor, got %+v", spStanding.Sponsorship)
	}

	// Adversarial groups earn zero trust score and zero sponsorship uplift.
	for _, bad := range append(append([]string{}, wash...), ring...) {
		st := eval(bad, 65)
		if st.AbuseFlaggedTrades == 0 {
			t.Fatalf("adversarial member %s had zero flagged trades", bad)
		}
		if st.Trust.ScoreBP != 0 || st.Trust.SufficientEvidence {
			t.Fatalf("adversarial member %s gained unearned trust: %+v", bad, st.Trust)
		}
	}
	for _, rs := range recipSponsors {
		st := eval(rs, 65)
		if st.Sponsorship.ReciprocalEvents == 0 || st.Sponsorship.TrustUpliftBP != 0 {
			t.Fatalf("reciprocal sponsor %s gained unearned uplift: %+v", rs, st.Sponsorship)
		}
	}
	spamSt := eval(spammer, 65)
	if spamSt.Participation.Activated || spamSt.Trust.ScoreBP != 0 || spamSt.Sponsorship.ListingSynergyBP != 0 {
		t.Fatalf("listing spammer gained unearned progress: %+v", spamSt)
	}
	newbieSt := eval(newbie, 5)
	if !newbieSt.Limit.Probationary || newbieSt.Limit.EffectiveLimitMinor != 500 || newbieSt.Trust.SufficientEvidence {
		t.Fatalf("newbie must remain in 30d 0.5x probation: %+v", newbieSt)
	}

	// Phase 5: Cohort metrics, circulation metrics (CPS-005), and adaptive controller Step.
	cohort := econ.ComputeCohortParticipationMetrics(10, honestReports)
	if cohort.Suppressed || cohort.ActivatedRateBP == 0 {
		t.Fatalf("expected unsuppressed active cohort metrics, got %+v", cohort)
	}

	accounts := []econ.AccountSnapshot{
		{ID: "system", Balance: led.bal[0], IsSystem: true},
	}
	for _, m := range allMembers {
		st := eval(m, 65)
		if m == newbie {
			st = newbieSt
		}
		accounts = append(accounts, econ.AccountSnapshot{
			ID:             m,
			Balance:        led.bal[idx[m]],
			EffectiveLimit: st.Limit.EffectiveLimitMinor,
		})
	}
	circ, err := econ.ComputeCirculationMetrics(circPolicy, accounts, econ.WindowTradeSummary{
		CompletedTradeVolume: totalTradeVol,
		CompletedTradeCount:  totalTradeCount,
		ActiveTradingMembers: int64(numHonest),
		EligibleMembers:      int64(len(allMembers)),
		TwoWayTradingMembers: int64(numHonest),
	})
	if err != nil {
		t.Fatalf("ComputeCirculationMetrics: %v", err)
	}
	if !circ.ZeroSumOK || circ.Suppressed {
		t.Fatalf("expected zero-sum unsuppressed circulation metrics, got %+v", circ)
	}
	if circ.TotalPositiveMinor+circ.TotalNegativeMinor+circ.SystemBalanceMinor != 0 {
		t.Fatalf("circulation conservation mismatch: %+v", circ)
	}

	// Run 2 closed controller windows (warmup = 2) feeding circulation participation rate.
	snap1 := econ.Snapshot{
		WindowEnd: "2026-12-23",
		Observed: map[string]econ.Observation{
			"circulation_participation": {ValueBP: circ.ParticipationRateBP, Cohort: int64(len(allMembers))},
		},
	}
	c1, err := econ.Step(ctrlPolicy, ctrlState, snap1)
	if err != nil {
		t.Fatalf("controller Step 1: %v", err)
	}
	snap2 := snap1
	snap2.WindowEnd = "2026-12-24"
	c2, err := econ.Step(ctrlPolicy, c1.Next, snap2)
	if err != nil {
		t.Fatalf("controller Step 2: %v", err)
	}
	if c2.Changes[0].NextBP < 5000 || c2.Changes[0].NextBP > 15000 {
		t.Fatalf("controller weight out of bounds: %+v", c2.Changes[0])
	}
	t.Logf("honestGraduated=%d/%d promoGranted=%d circUtilBP=%d circVelBP=%d ctrlNextBP=%d",
		honestGraduated, numHonest, promoGrantedTotal, circ.AggregateUtilizationBP, circ.VelocityBP, c2.Changes[0].NextBP)
}
