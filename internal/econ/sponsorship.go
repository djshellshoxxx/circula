package econ

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// Sponsorship Credit engine (CPS-008, draft, NOT wired).
//
// Rules enforced by this file:
//   - Policy separated from implementation: SponsorshipPolicy has NO defaults
//     and Validate checks ordinal rules and safety bounds only.
//   - Exact integer arithmetic only (no floats), truncation toward zero, and
//     checked int64 sums returning ErrOverflow.
//   - Double-entry conservation: SponsorDebitMinor always equals
//     DebtRepaidMinor; excess beyond eligible debt is rejected and never
//     creates spendable positive credit.
//   - Privacy by default: separation uses coarse caller-supplied DegreeBucket
//     values or DegreeAnonymousPool. Cycle detection inspects opaque IDs inside
//     the closed window only and returns coarse reason codes with no paths.
//   - Anti-abuse: self-sponsorship is always denied; reciprocal pairs and short
//     directed rings up to MaxCycleLength, repeat-pair cap exhaustion, and
//     diversity/concentration failures yield zero WeightedCreditPoints and zero
//     TrustUpliftBP.

// MaxSponsorshipCycleLengthCap is the safety bound on MaxCycleLength.
const MaxSponsorshipCycleLengthCap int = 12

// MaxRecipientsCap is the safety bound on MinDistinctRecipients.
const MaxRecipientsCap int = 1 << 20

// ErrSponsorshipPolicy is the sentinel for an invalid SponsorshipPolicy.
var ErrSponsorshipPolicy = errors.New("econ: invalid sponsorship policy")

// ErrInvalidSponsorshipEvent is the sentinel for a malformed SponsorshipEvent.
var ErrInvalidSponsorshipEvent = errors.New("econ: invalid sponsorship event")

// SponsorshipPolicyError names the policy field that failed validation.
type SponsorshipPolicyError struct {
	Field  string
	Reason string
}

func (e *SponsorshipPolicyError) Error() string {
	return fmt.Sprintf("econ: sponsorship policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrSponsorshipPolicy) match.
func (e *SponsorshipPolicyError) Unwrap() error { return ErrSponsorshipPolicy }

// DegreeBucket is a coarse, privacy-preserving separation bucket between a
// sponsor and a recipient supplied by the caller. No raw social graph edges
// are accepted or stored.
type DegreeBucket string

// The caller-supplied separation buckets.
const (
	DegreeSelf          DegreeBucket = "self"
	DegreeHop1          DegreeBucket = "hop_1"
	DegreeHop2          DegreeBucket = "hop_2"
	DegreeHop3Plus      DegreeBucket = "hop_3_plus"
	DegreeAnonymousPool DegreeBucket = "anonymous_pool"
)

// DegreeWeightsBP holds owner-supplied basis-point weights per bucket.
// DegreeSelf has no weight because self-sponsorship is always rejected.
// Validate enforces: 0 < Hop1 <= Hop2 <= Hop3Plus <= AnonymousPool <= MaxFactorBP.
type DegreeWeightsBP struct {
	Hop1          int64
	Hop2          int64
	Hop3Plus      int64
	AnonymousPool int64
}

// SponsorshipPolicy holds owner-supplied parameters for CPS-008 evaluation.
// This package defines no default policy; every value must be provided by the
// owner and pass Validate.
type SponsorshipPolicy struct {
	Version                      string
	DegreeWeightsBP              DegreeWeightsBP
	MinDistinctRecipients        int
	MaxSingleRecipientShareBP    int64
	RepeatPairDecayNum           int64
	RepeatPairDecayDen           int64
	MaxPairSponsorshipsPerWindow int
	MaxCycleLength               int
	MinSponsorSettledTrades      int64
	MinSponsorAccountDays        int64
	AllowProbationarySponsor     bool
	AllowProbationaryRecipient   bool
	ListingParticipationWeightBP int64
	PointsPerTrustBP             int64
	MaxTrustUpliftBP             int64
}

// Validate checks ordinal constraints, positivity requirements, and safety
// bounds on p. It returns *SponsorshipPolicyError on the first violation.
func (p SponsorshipPolicy) Validate() error {
	bad := func(field, reason string) error { return &SponsorshipPolicyError{Field: field, Reason: reason} }
	if p.Version == "" {
		return bad("Version", "is empty")
	}
	w := p.DegreeWeightsBP
	if w.Hop1 < 1 || w.Hop1 > MaxFactorBP {
		return bad("DegreeWeightsBP.Hop1", "must be in [1, MaxFactorBP]")
	}
	if w.Hop2 < w.Hop1 || w.Hop2 > MaxFactorBP {
		return bad("DegreeWeightsBP.Hop2", "must satisfy Hop1 <= Hop2 <= MaxFactorBP")
	}
	if w.Hop3Plus < w.Hop2 || w.Hop3Plus > MaxFactorBP {
		return bad("DegreeWeightsBP.Hop3Plus", "must satisfy Hop2 <= Hop3Plus <= MaxFactorBP")
	}
	if w.AnonymousPool < w.Hop3Plus || w.AnonymousPool > MaxFactorBP {
		return bad("DegreeWeightsBP.AnonymousPool", "must satisfy Hop3Plus <= AnonymousPool <= MaxFactorBP")
	}
	if p.MinDistinctRecipients < 1 || p.MinDistinctRecipients > MaxRecipientsCap {
		return bad("MinDistinctRecipients", "must be in [1, cap]")
	}
	if p.MaxSingleRecipientShareBP < 1 || p.MaxSingleRecipientShareBP > BPScale {
		return bad("MaxSingleRecipientShareBP", "must be in [1, BPScale]")
	}
	if p.RepeatPairDecayDen < 1 || p.RepeatPairDecayDen > MaxPolicyValue {
		return bad("RepeatPairDecayDen", "out of range")
	}
	if p.RepeatPairDecayNum < 1 || p.RepeatPairDecayNum >= p.RepeatPairDecayDen {
		return bad("RepeatPairDecayNum", "must satisfy 0 < Num < Den")
	}
	if p.MaxPairSponsorshipsPerWindow < 1 || p.MaxPairSponsorshipsPerWindow > MaxRepeatsCap {
		return bad("MaxPairSponsorshipsPerWindow", "must be in [1, cap]")
	}
	if p.MaxCycleLength < 2 || p.MaxCycleLength > MaxSponsorshipCycleLengthCap {
		return bad("MaxCycleLength", "must be in [2, cap]")
	}
	if p.MinSponsorSettledTrades < 0 || p.MinSponsorSettledTrades > MaxPolicyValue {
		return bad("MinSponsorSettledTrades", "out of range")
	}
	if p.MinSponsorAccountDays < 0 || p.MinSponsorAccountDays > MaxPolicyValue {
		return bad("MinSponsorAccountDays", "out of range")
	}
	if p.ListingParticipationWeightBP < 0 || p.ListingParticipationWeightBP >= BPScale {
		return bad("ListingParticipationWeightBP", "must be in [0, BPScale)")
	}
	if p.PointsPerTrustBP < 1 || p.PointsPerTrustBP > MaxPolicyValue {
		return bad("PointsPerTrustBP", "must be in [1, MaxPolicyValue]")
	}
	if p.MaxTrustUpliftBP < 0 || p.MaxTrustUpliftBP > BPScale {
		return bad("MaxTrustUpliftBP", "must be in [0, BPScale]")
	}
	return nil
}

func (p SponsorshipPolicy) weightFor(deg DegreeBucket) (int64, bool) {
	switch deg {
	case DegreeHop1:
		return p.DegreeWeightsBP.Hop1, true
	case DegreeHop2:
		return p.DegreeWeightsBP.Hop2, true
	case DegreeHop3Plus:
		return p.DegreeWeightsBP.Hop3Plus, true
	case DegreeAnonymousPool:
		return p.DegreeWeightsBP.AnonymousPool, true
	default:
		return 0, false
	}
}

// SponsorshipReason is a coarse deterministic outcome code that avoids exposing
// private graph structure or counterparty identities.
type SponsorshipReason string

// Sponsorship evaluation reason codes.
const (
	ReasonNone                       SponsorshipReason = ""
	ReasonAccepted                   SponsorshipReason = "accepted"
	ReasonDebtCapped                 SponsorshipReason = "debt_capped"
	ReasonSelfSponsorship            SponsorshipReason = "self_sponsorship"
	ReasonNonPositiveAmount          SponsorshipReason = "non_positive_amount"
	ReasonInsufficientSponsorBalance SponsorshipReason = "insufficient_sponsor_balance"
	ReasonSponsorProbationary        SponsorshipReason = "sponsor_probationary"
	ReasonRecipientProbationary      SponsorshipReason = "recipient_probationary"
	ReasonSponsorInsufficientTrades  SponsorshipReason = "sponsor_insufficient_trades"
	ReasonSponsorInsufficientAge     SponsorshipReason = "sponsor_insufficient_age"
	ReasonNoEligibleDebt             SponsorshipReason = "no_eligible_debt"
	ReasonReciprocalPair             SponsorshipReason = "reciprocal_pair"
	ReasonCyclicRing                 SponsorshipReason = "cyclic_ring"
	ReasonPairCapReached             SponsorshipReason = "pair_cap_reached"
	ReasonDiversityUnmet             SponsorshipReason = "diversity_unmet"
)

// SponsorshipEvent describes one candidate sponsorship debt repayment.
// Sponsor and Recipient are opaque caller-supplied identifiers; when Degree is
// DegreeAnonymousPool, Recipient may be empty or an opaque pool token.
type SponsorshipEvent struct {
	ID                          string
	Sponsor                     string
	Recipient                   string
	AmountMinor                 int64
	RecipientBalanceBeforeMinor int64
	SponsorAvailableMinor       int64
	Degree                      DegreeBucket
	SponsorProbationary         bool
	RecipientProbationary       bool
	SponsorSettledTrades        int64
	SponsorAccountDays          int64
	WindowDay                   int
}

// SponsorshipDecision is the double-entry and trust-credit result for one event.
type SponsorshipDecision struct {
	PolicyVersion         string
	EventID               string
	Allowed               bool
	Reason                SponsorshipReason
	SponsorDebitMinor     int64
	EligibleDebtMinor     int64
	DebtRepaidMinor       int64
	ExcessRejectedMinor   int64
	RecipientBalanceAfter int64
	DegreeBucket          DegreeBucket
	AppliedDegreeWeightBP int64
	PairCountInWindow     int
	PairCapReached        bool
	ReciprocalDetected    bool
	CycleDetected         bool
	DistinctRecipients    int
	MaxRecipientShareBP   int64
	DiversityMet          bool
	RawWeightedPoints     int64
	WeightedCreditPoints  int64
	TrustUpliftBP         int64
}

// SponsorWindowSummary aggregates one sponsor's closed-window sponsorship
// credit, anti-abuse counters, optional bounded listing synergy, and capped
// Economic Trust Score uplift.
type SponsorWindowSummary struct {
	PolicyVersion        string
	Sponsor              string
	AcceptedEvents       int64
	RejectedEvents       int64
	AnonymousPoolEvents  int64
	TotalDebtRepaidMinor int64
	TotalExcessRejected  int64
	AnonymousPoolMinor   int64
	DistinctRecipients   int
	MaxRecipientShareBP  int64
	DiversityMet         bool
	ReciprocalEvents     int64
	CycleEvents          int64
	PairCappedEvents     int64
	RawWeightedPoints    int64
	WeightedCreditPoints int64
	BaseTrustUpliftBP    int64
	ListingSynergyBP     int64
	TrustUpliftBP        int64
}

// EvaluateSponsorship evaluates one candidate SponsorshipEvent against prior
// closed-window history. It preserves double-entry conservation
// (SponsorDebitMinor == DebtRepaidMinor) and donation-only debt repayment
// (RecipientBalanceAfter <= 0 whenever Allowed is true).
func EvaluateSponsorship(p SponsorshipPolicy, ev SponsorshipEvent, history []SponsorshipEvent) (SponsorshipDecision, error) {
	if err := p.Validate(); err != nil {
		return SponsorshipDecision{}, err
	}
	if err := validateSponsorshipEvent(ev); err != nil {
		return SponsorshipDecision{}, fmt.Errorf("%w: %v", ErrInvalidSponsorshipEvent, err)
	}
	for i, h := range history {
		if err := validateSponsorshipEvent(h); err != nil {
			return SponsorshipDecision{}, fmt.Errorf("%w: history %d: %v", ErrInvalidSponsorshipEvent, i, err)
		}
	}

	eligibleDebt, err := eligibleDebtMinor(ev.RecipientBalanceBeforeMinor)
	if err != nil {
		return SponsorshipDecision{}, err
	}
	dec := SponsorshipDecision{
		PolicyVersion:         p.Version,
		EventID:               ev.ID,
		EligibleDebtMinor:     eligibleDebt,
		RecipientBalanceAfter: ev.RecipientBalanceBeforeMinor,
		DegreeBucket:          ev.Degree,
	}
	if ev.AmountMinor > 0 {
		dec.ExcessRejectedMinor = ev.AmountMinor
	}

	if reason, ok := checkSponsorshipEligibility(p, ev, eligibleDebt); !ok {
		dec.Reason = reason
		return dec, nil
	}

	debtRepaid := ev.AmountMinor
	if eligibleDebt < debtRepaid {
		debtRepaid = eligibleDebt
	}
	dec.Allowed = true
	dec.DebtRepaidMinor = debtRepaid
	dec.SponsorDebitMinor = debtRepaid
	dec.ExcessRejectedMinor = ev.AmountMinor - debtRepaid
	dec.RecipientBalanceAfter = ev.RecipientBalanceBeforeMinor + debtRepaid

	weightBP, _ := p.weightFor(ev.Degree)
	dec.AppliedDegreeWeightBP = weightBP

	// Build graph, pair count, and sponsor recipient volume from eligible
	// non-duplicate history entries only, preventing rejected attempts from
	// poisoning anti-abuse checks.
	edges := make(map[string]map[string]bool)
	seenIDs := map[string]bool{ev.ID: true}
	targetedVol := make(map[string]int64)
	var totalVol int64
	var poolEvents int
	var priorPairCount int

	for _, h := range history {
		if seenIDs[h.ID] {
			continue
		}
		seenIDs[h.ID] = true
		hDebt, hEligible, err := acceptedHistoryDebt(p, h)
		if err != nil {
			return SponsorshipDecision{}, err
		}
		if !hEligible {
			continue
		}
		if h.Degree != DegreeAnonymousPool {
			addDirectedEdge(edges, h.Sponsor, h.Recipient)
		}
		if h.Sponsor != ev.Sponsor {
			continue
		}
		totalVol, err = addChecked(totalVol, hDebt)
		if err != nil {
			return SponsorshipDecision{}, err
		}
		if h.Degree == DegreeAnonymousPool {
			poolEvents++
		} else {
			targetedVol[h.Recipient], err = addChecked(targetedVol[h.Recipient], hDebt)
			if err != nil {
				return SponsorshipDecision{}, err
			}
			if ev.Degree != DegreeAnonymousPool && h.Recipient == ev.Recipient {
				priorPairCount++
			}
		}
	}

	// Include candidate event in sponsor's diversity totals.
	totalVol, err = addChecked(totalVol, debtRepaid)
	if err != nil {
		return SponsorshipDecision{}, err
	}
	if ev.Degree == DegreeAnonymousPool {
		poolEvents++
	} else {
		targetedVol[ev.Recipient], err = addChecked(targetedVol[ev.Recipient], debtRepaid)
		if err != nil {
			return SponsorshipDecision{}, err
		}
		dec.PairCountInWindow = priorPairCount + 1
		if priorPairCount >= p.MaxPairSponsorshipsPerWindow {
			dec.PairCapReached = true
		}
		if edges[ev.Recipient][ev.Sponsor] {
			dec.ReciprocalDetected = true
		} else if hasDirectedPath(edges, ev.Recipient, ev.Sponsor, p.MaxCycleLength-1) {
			dec.CycleDetected = true
		}
	}

	var rawPts int64
	if ev.Degree == DegreeAnonymousPool {
		rawPts, err = mulDivTrunc(debtRepaid, weightBP, BPScale)
	} else {
		rawPts, err = weightedPairPoints(debtRepaid, weightBP, priorPairCount, p)
	}
	if err != nil {
		return SponsorshipDecision{}, err
	}
	if dec.PairCapReached {
		rawPts = 0
	}
	dec.RawWeightedPoints = rawPts

	distinct, maxShareBP, diversityMet, err := evaluateDiversity(p, targetedVol, totalVol, poolEvents)
	if err != nil {
		return SponsorshipDecision{}, err
	}
	dec.DistinctRecipients = distinct
	dec.MaxRecipientShareBP = maxShareBP
	dec.DiversityMet = diversityMet

	switch {
	case dec.ReciprocalDetected:
		dec.Reason = ReasonReciprocalPair
	case dec.CycleDetected:
		dec.Reason = ReasonCyclicRing
	case dec.PairCapReached:
		dec.Reason = ReasonPairCapReached
	case !dec.DiversityMet:
		dec.Reason = ReasonDiversityUnmet
	default:
		dec.WeightedCreditPoints = rawPts
		dec.TrustUpliftBP = computeBaseTrustUplift(p, rawPts)
		if dec.ExcessRejectedMinor > 0 {
			dec.Reason = ReasonDebtCapped
		} else {
			dec.Reason = ReasonAccepted
		}
	}
	return dec, nil
}

// ScoreSponsorWindow aggregates a sponsor's closed-window sponsorship credit,
// anti-abuse flags, diversity check, optional bounded listing-participation
// synergy, and bounded TrustUpliftBP. Events must be supplied in chronological
// order with unique IDs.
func ScoreSponsorWindow(p SponsorshipPolicy, sponsor string, events []SponsorshipEvent, listingBreakdown *ScoreBreakdown) (SponsorWindowSummary, error) {
	if err := p.Validate(); err != nil {
		return SponsorWindowSummary{}, err
	}
	if sponsor == "" {
		return SponsorWindowSummary{}, fmt.Errorf("%w: scored sponsor is empty", ErrInvalidSponsorshipEvent)
	}
	if listingBreakdown != nil {
		if err := validateBreakdown(listingBreakdown); err != nil {
			return SponsorWindowSummary{}, err
		}
	}

	seenIDs := make(map[string]bool, len(events))
	edges := make(map[string]map[string]bool)
	for i, ev := range events {
		if err := validateSponsorshipEvent(ev); err != nil {
			return SponsorWindowSummary{}, fmt.Errorf("%w: event %d: %v", ErrInvalidSponsorshipEvent, i, err)
		}
		if seenIDs[ev.ID] {
			return SponsorWindowSummary{}, fmt.Errorf("%w: event %d: duplicate event ID %q", ErrInvalidSponsorshipEvent, i, ev.ID)
		}
		seenIDs[ev.ID] = true

		_, eligible, err := acceptedHistoryDebt(p, ev)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		if eligible && ev.Degree != DegreeAnonymousPool {
			addDirectedEdge(edges, ev.Sponsor, ev.Recipient)
		}
	}

	sum := SponsorWindowSummary{
		PolicyVersion: p.Version,
		Sponsor:       sponsor,
	}
	cleanTargetedVol := make(map[string]int64)
	pairCounts := make(map[string]int)
	var cleanTotalVol int64
	var cleanPoolEvents int

	for _, ev := range events {
		if ev.Sponsor != sponsor {
			continue
		}
		debtRepaid, eligible, err := acceptedHistoryDebt(p, ev)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		if !eligible {
			sum.RejectedEvents++
			if ev.AmountMinor > 0 {
				sum.TotalExcessRejected, err = addChecked(sum.TotalExcessRejected, ev.AmountMinor)
				if err != nil {
					return SponsorWindowSummary{}, err
				}
			}
			continue
		}

		sum.AcceptedEvents++
		sum.TotalDebtRepaidMinor, err = addChecked(sum.TotalDebtRepaidMinor, debtRepaid)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		sum.TotalExcessRejected, err = addChecked(sum.TotalExcessRejected, ev.AmountMinor-debtRepaid)
		if err != nil {
			return SponsorWindowSummary{}, err
		}

		weightBP, _ := p.weightFor(ev.Degree)
		if ev.Degree == DegreeAnonymousPool {
			sum.AnonymousPoolEvents++
			sum.AnonymousPoolMinor, err = addChecked(sum.AnonymousPoolMinor, debtRepaid)
			if err != nil {
				return SponsorWindowSummary{}, err
			}
			pts, err := mulDivTrunc(debtRepaid, weightBP, BPScale)
			if err != nil {
				return SponsorWindowSummary{}, err
			}
			sum.RawWeightedPoints, err = addChecked(sum.RawWeightedPoints, pts)
			if err != nil {
				return SponsorWindowSummary{}, err
			}
			cleanTotalVol, err = addChecked(cleanTotalVol, debtRepaid)
			if err != nil {
				return SponsorWindowSummary{}, err
			}
			cleanPoolEvents++
			continue
		}

		// Anti-collusion checks run over the full closed-window graph so both
		// legs of A<->B and all legs of A->B->...->A are zeroed.
		if edges[ev.Recipient][ev.Sponsor] {
			sum.ReciprocalEvents++
			continue
		}
		if hasDirectedPath(edges, ev.Recipient, ev.Sponsor, p.MaxCycleLength-1) {
			sum.CycleEvents++
			continue
		}

		prior := pairCounts[ev.Recipient]
		pairCounts[ev.Recipient] = prior + 1
		if prior >= p.MaxPairSponsorshipsPerWindow {
			sum.PairCappedEvents++
			continue
		}

		pts, err := weightedPairPoints(debtRepaid, weightBP, prior, p)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		sum.RawWeightedPoints, err = addChecked(sum.RawWeightedPoints, pts)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		cleanTotalVol, err = addChecked(cleanTotalVol, debtRepaid)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		cleanTargetedVol[ev.Recipient], err = addChecked(cleanTargetedVol[ev.Recipient], debtRepaid)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
	}

	if sum.AcceptedEvents == 0 || cleanTotalVol == 0 {
		return sum, nil
	}

	distinct, maxShareBP, diversityMet, err := evaluateDiversity(p, cleanTargetedVol, cleanTotalVol, cleanPoolEvents)
	if err != nil {
		return SponsorWindowSummary{}, err
	}
	sum.DistinctRecipients = distinct
	sum.MaxRecipientShareBP = maxShareBP
	sum.DiversityMet = diversityMet
	if !diversityMet {
		return sum, nil
	}

	sum.WeightedCreditPoints = sum.RawWeightedPoints
	sum.BaseTrustUpliftBP = computeBaseTrustUplift(p, sum.WeightedCreditPoints)

	if listingBreakdown != nil && p.ListingParticipationWeightBP > 0 && sum.BaseTrustUpliftBP > 0 &&
		listingBreakdown.Trades > 0 && listingBreakdown.TradePoints > 0 && listingBreakdown.ListingPoints > 0 {
		maxSynergy, err := mulDivTrunc(sum.BaseTrustUpliftBP, p.ListingParticipationWeightBP, BPScale)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		effListing := listingBreakdown.ListingPoints
		if effListing > listingBreakdown.TradePoints {
			effListing = listingBreakdown.TradePoints
		}
		synergy, err := mulDivTrunc(maxSynergy, effListing, listingBreakdown.TradePoints)
		if err != nil {
			return SponsorWindowSummary{}, err
		}
		sum.ListingSynergyBP = synergy
	}

	totalUplift, err := addChecked(sum.BaseTrustUpliftBP, sum.ListingSynergyBP)
	if err != nil {
		return SponsorWindowSummary{}, err
	}
	if totalUplift > p.MaxTrustUpliftBP {
		totalUplift = p.MaxTrustUpliftBP
	}
	sum.TrustUpliftBP = totalUplift
	return sum, nil
}

func validateSponsorshipEvent(ev SponsorshipEvent) error {
	if ev.ID == "" {
		return errors.New("event ID is empty")
	}
	if ev.Sponsor == "" {
		return errors.New("sponsor is empty")
	}
	if ev.SponsorAvailableMinor < 0 {
		return errors.New("sponsor available balance is negative")
	}
	if ev.SponsorSettledTrades < 0 {
		return errors.New("sponsor settled trades is negative")
	}
	if ev.SponsorAccountDays < 0 {
		return errors.New("sponsor account days is negative")
	}
	if ev.WindowDay < 0 {
		return errors.New("window day is negative")
	}
	switch ev.Degree {
	case DegreeSelf, DegreeHop1, DegreeHop2, DegreeHop3Plus:
		if ev.Recipient == "" {
			return errors.New("recipient is empty for non-pool degree")
		}
	case DegreeAnonymousPool:
		// Recipient may be empty or an opaque pool token.
	default:
		return fmt.Errorf("unknown degree bucket %q", string(ev.Degree))
	}
	return nil
}

func validateBreakdown(b *ScoreBreakdown) error {
	if b.Listings < 0 || b.CappedListings < 0 || b.ListingPoints < 0 ||
		b.Trades < 0 || b.TradePoints < 0 || b.Total < 0 {
		return ErrInput
	}
	return nil
}

func eligibleDebtMinor(balanceBefore int64) (int64, error) {
	if balanceBefore >= 0 {
		return 0, nil
	}
	if balanceBefore == math.MinInt64 {
		return 0, ErrOverflow
	}
	return -balanceBefore, nil
}

func checkSponsorshipEligibility(p SponsorshipPolicy, ev SponsorshipEvent, eligibleDebt int64) (SponsorshipReason, bool) {
	if ev.Degree == DegreeSelf || (ev.Recipient != "" && ev.Sponsor == ev.Recipient) {
		return ReasonSelfSponsorship, false
	}
	if ev.AmountMinor <= 0 {
		return ReasonNonPositiveAmount, false
	}
	if ev.AmountMinor > ev.SponsorAvailableMinor {
		return ReasonInsufficientSponsorBalance, false
	}
	if ev.SponsorProbationary && !p.AllowProbationarySponsor {
		return ReasonSponsorProbationary, false
	}
	if ev.RecipientProbationary && !p.AllowProbationaryRecipient {
		return ReasonRecipientProbationary, false
	}
	if ev.SponsorSettledTrades < p.MinSponsorSettledTrades {
		return ReasonSponsorInsufficientTrades, false
	}
	if ev.SponsorAccountDays < p.MinSponsorAccountDays {
		return ReasonSponsorInsufficientAge, false
	}
	if eligibleDebt == 0 {
		return ReasonNoEligibleDebt, false
	}
	return ReasonNone, true
}

func acceptedHistoryDebt(p SponsorshipPolicy, ev SponsorshipEvent) (int64, bool, error) {
	eligibleDebt, err := eligibleDebtMinor(ev.RecipientBalanceBeforeMinor)
	if err != nil {
		return 0, false, err
	}
	if _, ok := checkSponsorshipEligibility(p, ev, eligibleDebt); !ok {
		return 0, false, nil
	}
	debt := ev.AmountMinor
	if eligibleDebt < debt {
		debt = eligibleDebt
	}
	return debt, true, nil
}

func weightedPairPoints(debtRepaid, weightBP int64, priorPairCount int, p SponsorshipPolicy) (int64, error) {
	pts, err := mulDivTrunc(debtRepaid, weightBP, BPScale)
	if err != nil {
		return 0, err
	}
	for i := 0; i < priorPairCount && pts > 0; i++ {
		pts, err = mulDivTrunc(pts, p.RepeatPairDecayNum, p.RepeatPairDecayDen)
		if err != nil {
			return 0, err
		}
	}
	return pts, nil
}

func evaluateDiversity(p SponsorshipPolicy, targetedVol map[string]int64, totalVol int64, poolEvents int) (int, int64, bool, error) {
	if len(targetedVol) == 0 {
		if poolEvents > 0 {
			// Anonymous-pool-only sponsorship cannot target a confederate.
			return 1, 0, true, nil
		}
		return 0, 0, false, nil
	}
	distinct := len(targetedVol)
	if poolEvents > 0 {
		// All anonymous-pool tokens collapse into at most one non-targeted
		// bucket so distinct pool tokens cannot spoof recipient diversity.
		distinct++
	}
	var maxShareBP int64
	for _, vol := range targetedVol {
		shareBP, err := mulDivTrunc(vol, BPScale, totalVol)
		if err != nil {
			return 0, 0, false, err
		}
		if shareBP > maxShareBP {
			maxShareBP = shareBP
		}
	}
	met := distinct >= p.MinDistinctRecipients && maxShareBP <= p.MaxSingleRecipientShareBP
	return distinct, maxShareBP, met, nil
}

func computeBaseTrustUplift(p SponsorshipPolicy, weightedPoints int64) int64 {
	if weightedPoints <= 0 || p.MaxTrustUpliftBP == 0 {
		return 0
	}
	uplift := weightedPoints / p.PointsPerTrustBP
	if uplift > p.MaxTrustUpliftBP {
		return p.MaxTrustUpliftBP
	}
	return uplift
}

func addDirectedEdge(edges map[string]map[string]bool, from, to string) {
	next, ok := edges[from]
	if !ok {
		next = make(map[string]bool)
		edges[from] = next
	}
	next[to] = true
}

// hasDirectedPath reports whether target is reachable from start in at most
// maxDepth directed hops using deterministic BFS.
func hasDirectedPath(edges map[string]map[string]bool, start, target string, maxDepth int) bool {
	if maxDepth < 1 {
		return false
	}
	type nodeDepth struct {
		id    string
		depth int
	}
	visited := map[string]bool{start: true}
	queue := []nodeDepth{{id: start, depth: 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		nextMap := edges[cur.id]
		if len(nextMap) == 0 {
			continue
		}
		neighbors := make([]string, 0, len(nextMap))
		for n := range nextMap {
			neighbors = append(neighbors, n)
		}
		sort.Strings(neighbors)
		for _, n := range neighbors {
			if n == target {
				return true
			}
			if !visited[n] {
				visited[n] = true
				queue = append(queue, nodeDepth{id: n, depth: cur.depth + 1})
			}
		}
	}
	return false
}
