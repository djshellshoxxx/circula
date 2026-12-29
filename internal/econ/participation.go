package econ

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
)

// Genuine activity, diversity, member lifecycle, and privacy-preserving cohort
// metrics (draft, NOT wired). Composes with ActivityPolicy and Score without
// altering existing activity scoring behavior.
//
// Design constraints:
//   - No default policy values exist. Every ParticipationPolicy field must be
//     supplied explicitly by the owner and validated by Validate.
//   - Measures genuine economic outcomes (settled trades above dust threshold,
//     verified distinct partners, unique traded items, two-way balance,
//     activation, graduation, cooldown-gated reactivation) — never streaks,
//     countdowns, compulsory participation, or raw engagement vanity counts.
//   - Pure deterministic integer arithmetic: no floats, wall clock, randomness,
//     I/O, or project imports.

// MaxParticipationWindowDays is an implementation safety bound on window and
// cooldown day parameters (not an approved policy value).
const MaxParticipationWindowDays int = 36500

// ErrParticipationPolicy is the sentinel for an invalid ParticipationPolicy.
var ErrParticipationPolicy = errors.New("econ: invalid participation policy")

// ErrInvalidRecord is the sentinel for a malformed SettledActivityRecord or member.
var ErrInvalidRecord = errors.New("econ: invalid activity record")

// ParticipationPolicyError names the participation policy field that failed validation.
type ParticipationPolicyError struct {
	Field  string
	Reason string
}

func (e *ParticipationPolicyError) Error() string {
	return fmt.Sprintf("econ: participation policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrParticipationPolicy) match.
func (e *ParticipationPolicyError) Unwrap() error { return ErrParticipationPolicy }

// ParticipationPolicy holds owner-supplied parameters for genuine activity
// evaluation. Validate enforces structural invariants and safety bounds only;
// it supplies no defaults.
type ParticipationPolicy struct {
	Activity                         ActivityPolicy
	StrictAggregateListingCap        bool
	MinTradeValueMinor               int64
	MinDistinctPartnersForActivation int
	MinDistinctPartnersForGraduation int
	DormancyWindowDays               int
	ReactivationCooldownDays         int
	TargetPartnersForFullDiversity   int
	TargetItemsForFullDiversity      int
	MinCohort                        int64
}

// Validate checks ActivityPolicy and all participation policy invariants.
// When ActivityPolicy fails, its *PolicyError is returned unchanged so
// errors.Is(err, ErrActivityPolicy) matches.
func (p ParticipationPolicy) Validate() error {
	if err := p.Activity.Validate(); err != nil {
		return err
	}
	bad := func(field, reason string) error {
		return &ParticipationPolicyError{Field: field, Reason: reason}
	}
	if p.StrictAggregateListingCap {
		maxListingPts := new(big.Int).Mul(
			big.NewInt(int64(p.Activity.MaxListingsCounted)),
			big.NewInt(p.Activity.ListingWeight),
		)
		if maxListingPts.Cmp(big.NewInt(p.Activity.TradeWeight)) >= 0 {
			return bad("StrictAggregateListingCap", "requires MaxListingsCounted*ListingWeight < TradeWeight")
		}
	}
	if p.MinTradeValueMinor < 1 {
		return bad("MinTradeValueMinor", "must be >= 1")
	}
	if p.MinDistinctPartnersForActivation < 1 {
		return bad("MinDistinctPartnersForActivation", "must be >= 1")
	}
	if p.MinDistinctPartnersForGraduation < 2 {
		return bad("MinDistinctPartnersForGraduation", "must be >= 2")
	}
	if p.MinDistinctPartnersForGraduation < p.MinDistinctPartnersForActivation {
		return bad("MinDistinctPartnersForGraduation", "must be >= MinDistinctPartnersForActivation")
	}
	if p.DormancyWindowDays < 1 || p.DormancyWindowDays > MaxParticipationWindowDays {
		return bad("DormancyWindowDays", "out of range")
	}
	if p.ReactivationCooldownDays < 1 || p.ReactivationCooldownDays > MaxParticipationWindowDays {
		return bad("ReactivationCooldownDays", "out of range")
	}
	if p.TargetPartnersForFullDiversity < 1 {
		return bad("TargetPartnersForFullDiversity", "must be >= 1")
	}
	if p.TargetItemsForFullDiversity < 1 {
		return bad("TargetItemsForFullDiversity", "must be >= 1")
	}
	if p.MinCohort < 1 {
		return bad("MinCohort", "must be >= 1")
	}
	return nil
}

// SettledActivityRecord is one recorded listing or settled trade with a
// monotonic non-negative day index (no wall-clock dependency).
// VerifiedDistinctPerson is supplied explicitly by the caller; this pure
// package never performs identity verification or inspects device/network data.
type SettledActivityRecord struct {
	Kind                   ActivityKind
	Member                 string
	Counterparty           string
	Item                   string
	AmountMinor            int64
	Day                    int
	Reversed               bool
	Disputed               bool
	VerifiedDistinctPerson bool
}

// ParticipationReport summarizes genuine participation, exclusions, lifecycle
// milestones, two-way circulation, and diversity for a single member.
type ParticipationReport struct {
	Score ScoreBreakdown

	DustTradesExcluded             int64
	ReversedExcluded               int64
	DisputedExcluded               int64
	UnverifiedCounterpartyExcluded int64

	FirstTradeCompleted bool
	FirstTradeDay       int
	Activated           bool
	Graduated           bool
	Reactivated         bool
	ReactivationCount   int

	PurchaseCount  int64
	SaleCount      int64
	TwoWayBalanced bool

	// DiversityBP is in [0, 10000], combining unique partner breadth, unique
	// traded item breadth, and two-way buy/sell balance with equal 1/3 weight.
	// Provisional structural decomposition pending owner weighting approval.
	DiversityBP int64
}

// CohortParticipationMetrics holds privacy-preserving aggregate metrics across
// member ParticipationReports. When suppressed, all counts and rates are zero.
type CohortParticipationMetrics struct {
	EligibleMembers   int64
	ActivatedRateBP   int64
	FirstTradeRateBP  int64
	GraduatedRateBP   int64
	ReactivatedRateBP int64
	TwoWayRateBP      int64
	MeanDiversityBP   int64
	Suppressed        bool
}

// EvaluateParticipation validates p and every record (including other members'
// records), stably sorts records by monotonic Day, excludes non-genuine activity,
// delegates core scoring to Score, and computes lifecycle and diversity outputs.
//
// Exclusion precedence for records belonging to member:
//  1. Reversed (counts toward ReversedExcluded)
//  2. Disputed (counts toward DisputedExcluded)
//  3. Self-trades (forwarded to Score so SelfTradesRejected counts them)
//  4. Trade AmountMinor < MinTradeValueMinor (counts toward DustTradesExcluded)
//  5. Trade !VerifiedDistinctPerson (counts toward UnverifiedCounterpartyExcluded)
func EvaluateParticipation(p ParticipationPolicy, member string, records []SettledActivityRecord) (ParticipationReport, error) {
	if err := p.Validate(); err != nil {
		return ParticipationReport{}, err
	}
	if member == "" {
		return ParticipationReport{}, fmt.Errorf("%w: scored member is empty", ErrInvalidRecord)
	}
	for i, rec := range records {
		if err := validateSettledRecord(rec); err != nil {
			return ParticipationReport{}, fmt.Errorf("%w: record %d: %v", ErrInvalidRecord, i, err)
		}
	}

	// Copy and stably sort by Day so callers' slices are never mutated and
	// same-day ordering stays deterministic.
	sorted := make([]SettledActivityRecord, len(records))
	copy(sorted, records)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Day < sorted[j].Day
	})

	var rep ParticipationReport
	events := make([]ActivityEvent, 0, len(sorted))
	hasLastTrade := false
	lastTradeDay := 0
	hasLastReactivation := false
	lastReactivationDay := 0

	for _, rec := range sorted {
		ev := ActivityEvent{
			Kind:         rec.Kind,
			Member:       rec.Member,
			Counterparty: rec.Counterparty,
			Item:         rec.Item,
		}
		if rec.Member != member {
			// Forward so Score counts IgnoredEvents consistently.
			events = append(events, ev)
			continue
		}
		if rec.Reversed {
			rep.ReversedExcluded++
			continue
		}
		if rec.Disputed {
			rep.DisputedExcluded++
			continue
		}
		if rec.Kind == ActivityListing {
			events = append(events, ev)
			continue
		}
		if rec.Counterparty == member {
			// Forward self-trades so Score records SelfTradesRejected and awards zero points.
			events = append(events, ev)
			continue
		}
		if rec.AmountMinor < p.MinTradeValueMinor {
			rep.DustTradesExcluded++
			continue
		}
		if !rec.VerifiedDistinctPerson {
			rep.UnverifiedCounterpartyExcluded++
			continue
		}

		// Genuine settled trade.
		events = append(events, ev)
		if rec.Kind == ActivityPurchase {
			rep.PurchaseCount++
		} else {
			rep.SaleCount++
		}
		if !hasLastTrade {
			hasLastTrade = true
			lastTradeDay = rec.Day
			rep.FirstTradeCompleted = true
			rep.FirstTradeDay = rec.Day
		} else {
			gap := rec.Day - lastTradeDay
			if gap >= p.DormancyWindowDays && (!hasLastReactivation || rec.Day-lastReactivationDay >= p.ReactivationCooldownDays) {
				rep.Reactivated = true
				rep.ReactivationCount++
				hasLastReactivation = true
				lastReactivationDay = rec.Day
			}
			lastTradeDay = rec.Day
		}
	}

	breakdown, err := Score(p.Activity, member, events)
	if err != nil {
		return ParticipationReport{}, err
	}
	rep.Score = breakdown
	rep.Activated = rep.FirstTradeCompleted && breakdown.UniqueCounterparties >= int64(p.MinDistinctPartnersForActivation)
	rep.Graduated = breakdown.UniqueCounterparties >= int64(p.MinDistinctPartnersForGraduation)
	rep.TwoWayBalanced = rep.PurchaseCount > 0 && rep.SaleCount > 0

	diversity, err := computeDiversityBP(p, breakdown, rep.PurchaseCount, rep.SaleCount)
	if err != nil {
		return ParticipationReport{}, err
	}
	rep.DiversityBP = diversity
	return rep, nil
}

func computeDiversityBP(p ParticipationPolicy, b ScoreBreakdown, purchases, sales int64) (int64, error) {
	if b.Trades == 0 {
		return 0, nil
	}
	partnerBP, err := cappedRatioBP(b.UniqueCounterparties, int64(p.TargetPartnersForFullDiversity))
	if err != nil {
		return 0, err
	}
	itemBP, err := cappedRatioBP(b.UniqueItems, int64(p.TargetItemsForFullDiversity))
	if err != nil {
		return 0, err
	}
	var balanceBP int64
	if purchases > 0 && sales > 0 {
		lo, hi := purchases, sales
		if lo > hi {
			lo, hi = hi, lo
		}
		balanceBP, err = mulDivTrunc(lo, BPScale, hi)
		if err != nil {
			return 0, err
		}
	}
	return (partnerBP + itemBP + balanceBP) / 3, nil
}

func cappedRatioBP(value, target int64) (int64, error) {
	if value <= 0 || target <= 0 {
		return 0, nil
	}
	if value >= target {
		return BPScale, nil
	}
	return mulDivTrunc(value, BPScale, target)
}

func validateSettledRecord(rec SettledActivityRecord) error {
	if err := validateEvent(ActivityEvent{
		Kind:         rec.Kind,
		Member:       rec.Member,
		Counterparty: rec.Counterparty,
		Item:         rec.Item,
	}); err != nil {
		return err
	}
	if rec.Day < 0 {
		return errors.New("day must be >= 0")
	}
	if rec.AmountMinor < 0 {
		return errors.New("amount must be >= 0")
	}
	return nil
}

// ComputeCohortParticipationMetrics aggregates member ParticipationReports into
// privacy-preserving basis-point rates. When minCohort < 1 or len(reports) < minCohort,
// Suppressed is true and all counts and rates are zero so small groups are never exposed.
func ComputeCohortParticipationMetrics(minCohort int64, reports []ParticipationReport) CohortParticipationMetrics {
	n := int64(len(reports))
	if minCohort < 1 || n < minCohort {
		return CohortParticipationMetrics{Suppressed: true}
	}
	var firstTrade, activated, graduated, reactivated, twoWay int64
	diversitySum := new(big.Int)
	for _, r := range reports {
		if r.FirstTradeCompleted {
			firstTrade++
		}
		if r.Activated {
			activated++
		}
		if r.Graduated {
			graduated++
		}
		if r.Reactivated {
			reactivated++
		}
		if r.TwoWayBalanced {
			twoWay++
		}
		diversitySum.Add(diversitySum, big.NewInt(clamp(r.DiversityBP, 0, BPScale)))
	}
	meanDiv := new(big.Int).Quo(diversitySum, big.NewInt(n)).Int64()
	rate := func(count int64) int64 {
		v, err := mulDivTrunc(count, BPScale, n)
		if err != nil {
			return 0
		}
		return v
	}
	return CohortParticipationMetrics{
		EligibleMembers:   n,
		ActivatedRateBP:   rate(activated),
		FirstTradeRateBP:  rate(firstTrade),
		GraduatedRateBP:   rate(graduated),
		ReactivatedRateBP: rate(reactivated),
		TwoWayRateBP:      rate(twoWay),
		MeanDiversityBP:   meanDiv,
	}
}
