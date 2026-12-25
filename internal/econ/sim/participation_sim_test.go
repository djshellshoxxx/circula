package sim

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/djshellshoxxx/circula/internal/econ"
)

// TestGenuineParticipationAndAbuseSimulation runs a deterministic seeded offline
// simulation exercising honest diverse trade, wash-trade pairs, 3/5-member
// circular rings, dust-trade splitters, listing spammers, closed Sybil newbie
// clusters, and dormancy/reactivation cooldowns. All thresholds are synthetic
// test fixtures, not approved production policy.
func TestGenuineParticipationAndAbuseSimulation(t *testing.T) {
	const seed uint64 = 20261224
	t.Logf("participation simulation seed=%d", seed)
	rng := rand.New(rand.NewPCG(seed, 17))

	partPolicy := econ.ParticipationPolicy{
		Activity: econ.ActivityPolicy{
			Version:              "sim-part-v1",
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
		MinDistinctPartnersForGraduation: 2,
		DormancyWindowDays:               20,
		ReactivationCooldownDays:         60,
		TargetPartnersForFullDiversity:   4,
		TargetItemsForFullDiversity:      4,
		MinCohort:                        10,
	}
	if err := partPolicy.Validate(); err != nil {
		t.Fatalf("partPolicy.Validate: %v", err)
	}

	abusePolicy := econ.AbusePolicy{
		Version:                   "sim-abu-v1",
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
	}
	if err := abusePolicy.Validate(); err != nil {
		t.Fatalf("abusePolicy.Validate: %v", err)
	}

	// Assign integer ledger indices (0 is reserved system account).
	memberIndex := map[string]int{}
	addMember := func(id string) int {
		if idx, ok := memberIndex[id]; ok {
			return idx
		}
		idx := len(memberIndex) + 1
		memberIndex[id] = idx
		return idx
	}

	// Honest community (20 veteran members so cohort >= MinCohort=10 and rotating pairs stay below MaxPairTradesPerWindow).
	honest := make([]string, 20)
	for i := range honest {
		honest[i] = fmt.Sprintf("h-%02d", i)
		addMember(honest[i])
	}
	// Adversarial groups.
	washPair := []string{"wash-a", "wash-b"}
	ring3 := []string{"r3-a", "r3-b", "r3-c"}
	ring5 := []string{"r5-a", "r5-b", "r5-c", "r5-d", "r5-e"}
	dustSplitter := []string{"dust-src", "dust-dst-1", "dust-dst-2"}
	listingSpammer := "spam-list"
	listingBuyer := "honest-buyer-for-spam"
	sybilCluster := []string{"syb-0", "syb-1", "syb-2", "syb-3"}
	dormantMember := "dormant-1"
	sleeperFarmer := "sleeper-farmer"
	for _, group := range [][]string{washPair, ring3, ring5, dustSplitter, {listingSpammer, listingBuyer}, sybilCluster, {dormantMember, sleeperFarmer}} {
		for _, id := range group {
			addMember(id)
		}
	}

	led := &ledger{bal: make([]int64, len(memberIndex)+1)}
	var window []econ.TradeSample
	listingCounts := map[string]int{listingSpammer: 25}
	memberRecords := map[string][]econ.SettledActivityRecord{}
	txSeq := 0

	settleAndEval := func(payer, payee, item string, amount int64, day, payerAge, payeeAge int) econ.EligibilityDecision {
		t.Helper()
		txSeq++
		txID := fmt.Sprintf("tx-%05d", txSeq)
		// Settlement ALWAYS executes regardless of reward eligibility; flagged
		// trades never confiscate balances or block ordinary transfers.
		if err := led.post(memberIndex[payer], memberIndex[payee], amount, false); err != nil {
			t.Fatalf("ledger post %s: %v", txID, err)
		}
		if sum, err := led.sum(); err != nil || sum != 0 || led.net != 0 {
			t.Fatalf("ledger conservation broken after %s: sum=%d net=%d err=%v", txID, sum, led.net, err)
		}
		sample := econ.TradeSample{
			TxID:                txID,
			Payer:               payer,
			Payee:               payee,
			AmountMinor:         amount,
			Day:                 day,
			PayerAccountAgeDays: payerAge,
			PayeeAccountAgeDays: payeeAge,
		}
		dec, err := econ.EvaluateTradeEligibility(abusePolicy, partPolicy.MinTradeValueMinor, sample, window, listingCounts[payee])
		if err != nil {
			t.Fatalf("EvaluateTradeEligibility %s: %v", txID, err)
		}
		window = append(window, sample)
		memberRecords[payer] = append(memberRecords[payer], econ.SettledActivityRecord{
			Kind: econ.ActivityPurchase, Member: payer, Counterparty: payee, Item: item,
			AmountMinor: amount, Day: day, VerifiedDistinctPerson: true,
		})
		memberRecords[payee] = append(memberRecords[payee], econ.SettledActivityRecord{
			Kind: econ.ActivitySale, Member: payee, Counterparty: payer, Item: item,
			AmountMinor: amount, Day: day, VerifiedDistinctPerson: true,
		})
		return dec
	}

	// 1. Seed honest diverse circulation across 20 neighbors (offsets 1..9 keep
	// unordered pairs <= 2 trades per 30 days, while every member buys and sells
	// across >= 4 distinct partners and items).
	honestQualified := 0
	for day := 1; day <= 40; day++ {
		offset := 1 + ((day - 1) % 9)
		for i, payer := range honest {
			if (i+day)%2 != 0 {
				continue
			}
			payee := honest[(i+offset)%len(honest)]
			// Varied real-world item prices avoid artificial conserved cycles.
			amount := int64(250 + rng.IntN(4750))
			item := fmt.Sprintf("good-%02d-%02d", i, offset)
			dec := settleAndEval(payer, payee, item, amount, day, 90+day, 90+day)
			if day >= 20 && dec.Status == econ.EligibilityQualify && dec.CoarseMemberReason == "qualified" {
				honestQualified++
			}
		}
	}
	if honestQualified == 0 {
		t.Fatal("expected honest diverse members to qualify during steady-state window")
	}

	// Verify honest member reports have high DiversityBP and satisfy cohort metrics.
	honestReports := make([]econ.ParticipationReport, 0, len(honest))
	for _, id := range honest {
		rep, err := econ.EvaluateParticipation(partPolicy, id, memberRecords[id])
		if err != nil {
			t.Fatalf("EvaluateParticipation %s: %v", id, err)
		}
		if !rep.Activated || !rep.Graduated || !rep.TwoWayBalanced {
			t.Fatalf("honest member %s missing lifecycle milestone: %+v", id, rep)
		}
		if rep.DiversityBP < 8000 {
			t.Fatalf("honest diverse member %s DiversityBP=%d, want >= 8000", id, rep.DiversityBP)
		}
		honestReports = append(honestReports, rep)
	}
	cohort := econ.ComputeCohortParticipationMetrics(partPolicy.MinCohort, honestReports)
	if cohort.Suppressed || cohort.EligibleMembers != int64(len(honest)) || cohort.ActivatedRateBP != econ.BPScale ||
		cohort.GraduatedRateBP != econ.BPScale || cohort.TwoWayRateBP != econ.BPScale || cohort.MeanDiversityBP < 8000 {
		t.Fatalf("unexpected honest cohort metrics: %+v", cohort)
	}
	if small := econ.ComputeCohortParticipationMetrics(partPolicy.MinCohort, honestReports[:3]); !small.Suppressed {
		t.Fatalf("small cohort should be suppressed: %+v", small)
	}

	// 2. Wash-trade pair: A->B then B->A with matching amount.
	settleAndEval(washPair[0], washPair[1], "wash-item", 1000, 41, 60, 60)
	washDec := settleAndEval(washPair[1], washPair[0], "wash-item", 980, 42, 60, 60)
	if washDec.Status != econ.EligibilityDefer || !slices.Contains(washDec.ReviewerCodes, econ.ReasonWashTradeReciprocity) {
		t.Fatalf("wash pair not flagged: %+v", washDec)
	}

	// 3. 3-member circular ring: a->b->c->a.
	settleAndEval(ring3[0], ring3[1], "r3-item", 1000, 41, 60, 60)
	settleAndEval(ring3[1], ring3[2], "r3-item", 1000, 42, 60, 60)
	r3Dec := settleAndEval(ring3[2], ring3[0], "r3-item", 990, 43, 60, 60)
	if r3Dec.Status != econ.EligibilityDefer || !slices.Contains(r3Dec.ReviewerCodes, econ.ReasonCircularRing) || r3Dec.MatchedRingSize != 3 {
		t.Fatalf("3-member ring not flagged: %+v", r3Dec)
	}

	// 4. 5-member circular ring: a->b->c->d->e->a.
	for i := 0; i < 4; i++ {
		settleAndEval(ring5[i], ring5[i+1], "r5-item", 1500, 41+i, 60, 60)
	}
	r5Dec := settleAndEval(ring5[4], ring5[0], "r5-item", 1500, 45, 60, 60)
	if r5Dec.Status != econ.EligibilityDefer || !slices.Contains(r5Dec.ReviewerCodes, econ.ReasonCircularRing) || r5Dec.MatchedRingSize != 5 {
		t.Fatalf("5-member ring not flagged: %+v", r5Dec)
	}

	// 5. Dust-trade splitter: 4 rapid tiny trades just above MinTradeValueMinor on the same day.
	var dustDec econ.EligibilityDecision
	for i := 0; i < 4; i++ {
		dst := dustSplitter[1]
		if i%2 == 1 {
			dst = dustSplitter[2]
		}
		dustDec = settleAndEval(dustSplitter[0], dst, fmt.Sprintf("dust-%d", i), 100+int64(i*5), 46, 60, 60)
	}
	if dustDec.Status != econ.EligibilityDefer || !slices.Contains(dustDec.ReviewerCodes, econ.ReasonDustSplitBurst) {
		t.Fatalf("dust splitter not flagged: %+v", dustDec)
	}

	// 6. Listing spammer: 25 listings, 0 prior settled trades.
	for i := 0; i < 25; i++ {
		memberRecords[listingSpammer] = append(memberRecords[listingSpammer], econ.SettledActivityRecord{
			Kind: econ.ActivityListing, Member: listingSpammer, Item: fmt.Sprintf("spam-%d", i), Day: 1,
		})
	}
	spamOnlyRep, err := econ.EvaluateParticipation(partPolicy, listingSpammer, memberRecords[listingSpammer])
	if err != nil {
		t.Fatal(err)
	}
	if spamOnlyRep.Activated || spamOnlyRep.DiversityBP != 0 || spamOnlyRep.Score.ListingPoints >= partPolicy.Activity.TradeWeight {
		t.Fatalf("listing spammer breached strict listing invariants: %+v", spamOnlyRep)
	}
	spamTradeDec := settleAndEval(listingBuyer, listingSpammer, "spam-0", 500, 47, 90, 60)
	if spamTradeDec.Status != econ.EligibilityDefer || !slices.Contains(spamTradeDec.ReviewerCodes, econ.ReasonListingSpamOnly) {
		t.Fatalf("listing spammer trade not flagged: %+v", spamTradeDec)
	}

	// 7. Closed Sybil newbie cluster trading internally (age 10 <= CohortMaxAgeDays=21).
	settleAndEval(sybilCluster[0], sybilCluster[1], "syb-1", 400, 48, 10, 10)
	settleAndEval(sybilCluster[1], sybilCluster[2], "syb-2", 650, 48, 10, 10)
	settleAndEval(sybilCluster[2], sybilCluster[3], "syb-3", 900, 49, 10, 10)
	sybilDec := settleAndEval(sybilCluster[3], sybilCluster[0], "syb-4", 1200, 49, 10, 10)
	if sybilDec.Status != econ.EligibilityDefer || !slices.Contains(sybilDec.ReviewerCodes, econ.ReasonSybilClusterIsolation) {
		t.Fatalf("sybil newbie cluster not flagged: %+v", sybilDec)
	}

	// 8. Honest neighbor trade immediately afterward still settles and qualifies.
	honestAfter := settleAndEval(honest[0], honest[10], "post-abuse-item", 6420, 50, 140, 140)
	if honestAfter.Status != econ.EligibilityQualify {
		t.Fatalf("honest neighbor trade was harmed by abuse activity: %+v", honestAfter)
	}
	// Member-facing reason strings stay strictly coarse.
	for _, dec := range []econ.EligibilityDecision{washDec, r3Dec, r5Dec, dustDec, spamTradeDec, sybilDec} {
		if dec.CoarseMemberReason != "under_review" {
			t.Fatalf("flagged decision leaked member detail: %+v", dec)
		}
	}

	// 9. Dormant member reactivates once; rapid sleep/wake loop cannot farm reactivations.
	memberRecords[dormantMember] = []econ.SettledActivityRecord{
		{Kind: econ.ActivityPurchase, Member: dormantMember, Counterparty: honest[0], Item: "d-1", AmountMinor: 200, Day: 1, VerifiedDistinctPerson: true},
		{Kind: econ.ActivitySale, Member: dormantMember, Counterparty: honest[1], Item: "d-2", AmountMinor: 200, Day: 30, VerifiedDistinctPerson: true}, // gap 29 >= 20 -> reactivation 1
	}
	dormRep, err := econ.EvaluateParticipation(partPolicy, dormantMember, memberRecords[dormantMember])
	if err != nil {
		t.Fatal(err)
	}
	if !dormRep.Reactivated || dormRep.ReactivationCount != 1 {
		t.Fatalf("dormant member expected exactly 1 reactivation: %+v", dormRep)
	}
	// Rapid sleep/wake every 25 days (> DormancyWindowDays=20, < ReactivationCooldownDays=60).
	for k := 0; k < 6; k++ {
		memberRecords[sleeperFarmer] = append(memberRecords[sleeperFarmer], econ.SettledActivityRecord{
			Kind: econ.ActivitySale, Member: sleeperFarmer, Counterparty: honest[k%len(honest)],
			Item: fmt.Sprintf("sf-%d", k), AmountMinor: 200, Day: 1 + k*25, VerifiedDistinctPerson: true,
		})
	}
	// Days: 1, 26 (reactivation #1), 51 (blocked), 76 (blocked), 101 (gap 25 >= 20, 101-26=75 >= 60 -> #2), 126 (blocked).
	farmerRep, err := econ.EvaluateParticipation(partPolicy, sleeperFarmer, memberRecords[sleeperFarmer])
	if err != nil {
		t.Fatal(err)
	}
	if farmerRep.ReactivationCount != 2 {
		t.Fatalf("sleep/wake farmer ReactivationCount=%d, want 2 (blocked by 60-day cooldown)", farmerRep.ReactivationCount)
	}

	// Final double-entry ledger invariant check.
	if sum, err := led.sum(); err != nil || sum != 0 || led.net != 0 {
		t.Fatalf("final ledger conservation failed: sum=%d net=%d err=%v", sum, led.net, err)
	}
}
