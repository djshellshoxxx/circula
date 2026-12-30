package econ

import (
	"errors"
	"fmt"
	"sort"
)

// Cross-module pure economic composition (draft, NOT wired, NOT activated).
//
// EvaluateMemberEconomicStanding composes the pure draft modules in this package:
//   - Participation evaluation (participation.go + activity.go)
//   - Causal rolling-window abuse screening (abuse.go, ABU-001)
//   - Debt-only sponsorship credit scoring (sponsorship.go, CPS-008)
//   - Privacy-preserving Economic Trust Score (trust.go, CPS-009)
//   - Probation, trust-adjusted, and optional-guarantee limits (credit_policy.go)
//
// Guarantees:
//   - Zero default policy values: every sub-policy must be explicitly supplied
//     and pass Validate.
//   - Pure deterministic integer arithmetic: passes TestPackageStaysPure (no
//     floats, wall clock, randomness, I/O, or project imports).
//   - Artificial trades denied or deferred by ABU-001 are excluded from
//     verified trades, distinct partners, positive outcomes, listing synergy,
//     trust scoring, and credit-limit graduation.
//   - Strict privacy-mode parity: PrivacyModeUsed never affects TrustScore or
//     MemberLimitDecision.

// ErrEconomicStandingInput is returned when MemberEconomicInput is malformed.
var ErrEconomicStandingInput = errors.New("econ: invalid economic standing input")

// EconomicStandingPolicy bundles the explicit owner-supplied sub-policies
// required by EvaluateMemberEconomicStanding. It defines no defaults.
type EconomicStandingPolicy struct {
	Probation     ProbationPolicy
	TrustLimit    TrustLimitSchedule
	Trust         TrustPolicy
	Sponsorship   SponsorshipPolicy
	Participation ParticipationPolicy
	Abuse         AbusePolicy
}

// Validate validates every sub-policy, returning the underlying sub-policy
// error unchanged so callers can match specific sentinel errors with errors.Is.
func (p EconomicStandingPolicy) Validate() error {
	if err := p.Probation.Validate(); err != nil {
		return err
	}
	if err := p.TrustLimit.Validate(p.Probation); err != nil {
		return err
	}
	if err := p.Trust.Validate(); err != nil {
		return err
	}
	if err := p.Sponsorship.Validate(); err != nil {
		return err
	}
	if err := p.Participation.Validate(); err != nil {
		return err
	}
	if err := p.Abuse.Validate(); err != nil {
		return err
	}
	return nil
}

// MemberEconomicInput supplies privacy-preserving member state and closed-window
// records for deterministic standing evaluation.
//
//   - ActivityRecords: settled listings and trades (monotonic Day indices).
//   - SponsorshipEvents: chronological unique-ID closed-window sponsorship events.
//   - TradeSamples: rolling-window ledger-shaped trade samples for ABU-001
//     screening (may include other members' trades so circular rings are visible).
//   - EligibleTradeOutcomes: optional caller-observed positive outcome count
//     among verified eligible trades. When nil, defaults to the count of verified
//     non-flagged trades; when non-nil, capped at verified trades so denied or
//     deferred trades can never inflate TrustScore.
type MemberEconomicInput struct {
	MemberID              string
	DaysSinceJoin         int
	DefaultFlagged        bool
	Suspended             bool
	PrivacyModeUsed       bool
	DisputesUpheldAgainst int64
	GuaranteeBackingMinor int64
	AdminOverrideMinor    *int64
	ActivityRecords       []SettledActivityRecord
	SponsorshipEvents     []SponsorshipEvent
	EligibleTradeOutcomes *int64
	TradeSamples          []TradeSample
}

// MemberEconomicStanding is the composed deterministic output across all pure
// economic modules.
type MemberEconomicStanding struct {
	MemberID                 string
	Participation            ParticipationReport
	AbuseFlaggedTrades       int
	AbuseDecisions           []EligibilityDecision
	VerifiedTrades           int64
	VerifiedDistinctPartners int64
	Sponsorship              SponsorWindowSummary
	Trust                    TrustScore
	Limit                    MemberLimitDecision
}

// EvaluateMemberEconomicStanding deterministically evaluates a member's
// participation, ABU-001 trade screening, sponsorship window summary, Economic
// Trust Score, and effective mutual-credit limit. Input slices are never mutated.
func EvaluateMemberEconomicStanding(p EconomicStandingPolicy, in MemberEconomicInput) (MemberEconomicStanding, error) {
	if err := p.Validate(); err != nil {
		return MemberEconomicStanding{}, err
	}
	if err := validateEconomicStandingInput(in); err != nil {
		return MemberEconomicStanding{}, err
	}

	participation, err := EvaluateParticipation(p.Participation, in.MemberID, in.ActivityRecords)
	if err != nil {
		return MemberEconomicStanding{}, err
	}

	listingCounts := make(map[string]int)
	memberHasActivityTrades := false
	for _, rec := range in.ActivityRecords {
		if rec.Kind == ActivityListing {
			listingCounts[rec.Member]++
		} else if rec.Member == in.MemberID {
			memberHasActivityTrades = true
		}
	}

	var abuseDecisions []EligibilityDecision
	var abuseFlaggedTrades int
	var verifiedTrades int64
	var verifiedPartners int64
	var reversedFromSamples int64

	if len(in.TradeSamples) > 0 {
		sorted := make([]TradeSample, len(in.TradeSamples))
		copy(sorted, in.TradeSamples)
		sort.SliceStable(sorted, func(i, j int) bool {
			if sorted[i].Day != sorted[j].Day {
				return sorted[i].Day < sorted[j].Day
			}
			return sorted[i].TxID < sorted[j].TxID
		})

		seenTxIDs := make(map[string]bool, len(sorted))
		qualifyPartners := make(map[string]struct{})
		var qualifyTrades int64

		for _, sample := range sorted {
			touchesMember := sample.Payer == in.MemberID || sample.Payee == in.MemberID
			if !touchesMember {
				continue
			}
			evalSample := sample
			if seenTxIDs[sample.TxID] {
				// Prevent exact-copy duplicate TxIDs from counting twice while
				// still emitting a deterministic duplicate/replay denial.
				evalSample.DuplicateOrReplayed = true
			} else {
				seenTxIDs[sample.TxID] = true
				if sample.Reversed {
					reversedFromSamples++
				}
			}

			dec, err := EvaluateTradeEligibility(
				p.Abuse,
				p.Participation.MinTradeValueMinor,
				evalSample,
				sorted,
				listingCounts[sample.Payee],
			)
			if err != nil {
				return MemberEconomicStanding{}, err
			}
			abuseDecisions = append(abuseDecisions, dec)

			if dec.Status == EligibilityQualify {
				qualifyTrades++
				partner := sample.Payee
				if partner == in.MemberID {
					partner = sample.Payer
				}
				qualifyPartners[partner] = struct{}{}
			} else {
				abuseFlaggedTrades++
			}
		}

		verifiedTrades = qualifyTrades
		verifiedPartners = int64(len(qualifyPartners))
		if memberHasActivityTrades {
			// When both ActivityRecords and TradeSamples describe the member's
			// trades, take the conservative intersection so neither unverified
			// counterparties nor abuse-flagged trades can slip through.
			if participation.Score.Trades < verifiedTrades {
				verifiedTrades = participation.Score.Trades
			}
			if participation.Score.UniqueCounterparties < verifiedPartners {
				verifiedPartners = participation.Score.UniqueCounterparties
			}
		}
	} else {
		verifiedTrades = participation.Score.Trades
		verifiedPartners = participation.Score.UniqueCounterparties
	}

	if verifiedPartners > verifiedTrades {
		verifiedPartners = verifiedTrades
	}
	if verifiedTrades > MaxTrustTradesCap || verifiedTrades > int64(MaxGraduationCount) {
		return MemberEconomicStanding{}, fmt.Errorf("%w: verified trade count %d exceeds safety bound", ErrEconomicStandingInput, verifiedTrades)
	}

	var listingBreakdown *ScoreBreakdown
	if verifiedTrades > 0 {
		// Link genuine participation breakdown into sponsorship synergy only
		// when verified non-flagged trades exist, preventing wash trades or
		// listing-only activity from granting synergy.
		b := participation.Score
		if b.Trades > verifiedTrades {
			b.Trades = verifiedTrades
		}
		listingBreakdown = &b
	}

	sponsorship, err := ScoreSponsorWindow(p.Sponsorship, in.MemberID, in.SponsorshipEvents, listingBreakdown)
	if err != nil {
		return MemberEconomicStanding{}, err
	}

	positiveOutcomes := verifiedTrades
	if in.EligibleTradeOutcomes != nil && *in.EligibleTradeOutcomes < positiveOutcomes {
		positiveOutcomes = *in.EligibleTradeOutcomes
	}
	disputes := in.DisputesUpheldAgainst
	if disputes > verifiedTrades {
		disputes = verifiedTrades
	}
	reversals := reversedFromSamples
	if participation.ReversedExcluded > reversals {
		reversals = participation.ReversedExcluded
	}
	if reversals > verifiedTrades {
		reversals = verifiedTrades
	}

	trust, err := ComputeTrustScore(p.Trust, TrustSignals{
		EligibleTrades:            verifiedTrades,
		PositiveOutcomes:          positiveOutcomes,
		DistinctPartners:          verifiedPartners,
		DisputesUpheldAgainst:     disputes,
		ReversedTrades:            reversals,
		DefaultFlagged:            in.DefaultFlagged,
		SponsorshipContributionBP: sponsorship.TrustUpliftBP,
		PrivacyModeUsed:           in.PrivacyModeUsed,
	})
	if err != nil {
		return MemberEconomicStanding{}, err
	}

	limit, err := ComputeMemberLimit(p.Probation, p.TrustLimit, MemberLimitInput{
		DaysSinceJoin:         in.DaysSinceJoin,
		CompletedTrades:       int(verifiedTrades),
		DistinctPartners:      int(verifiedPartners),
		DefaultFlagged:        in.DefaultFlagged,
		Suspended:             in.Suspended,
		TrustScoreBP:          trust.ScoreBP,
		TrustHasEvidence:      trust.SufficientEvidence,
		GuaranteeBackingMinor: in.GuaranteeBackingMinor,
		AdminOverrideMinor:    in.AdminOverrideMinor,
	})
	if err != nil {
		return MemberEconomicStanding{}, err
	}

	return MemberEconomicStanding{
		MemberID:                 in.MemberID,
		Participation:            participation,
		AbuseFlaggedTrades:       abuseFlaggedTrades,
		AbuseDecisions:           abuseDecisions,
		VerifiedTrades:           verifiedTrades,
		VerifiedDistinctPartners: verifiedPartners,
		Sponsorship:              sponsorship,
		Trust:                    trust,
		Limit:                    limit,
	}, nil
}

func validateEconomicStandingInput(in MemberEconomicInput) error {
	if in.MemberID == "" {
		return fmt.Errorf("%w: MemberID is empty", ErrEconomicStandingInput)
	}
	if in.DaysSinceJoin < 0 {
		return fmt.Errorf("%w: DaysSinceJoin must be >= 0", ErrEconomicStandingInput)
	}
	if in.DisputesUpheldAgainst < 0 {
		return fmt.Errorf("%w: DisputesUpheldAgainst must be >= 0", ErrEconomicStandingInput)
	}
	if in.GuaranteeBackingMinor < 0 {
		return fmt.Errorf("%w: GuaranteeBackingMinor must be >= 0", ErrEconomicStandingInput)
	}
	if in.AdminOverrideMinor != nil && (*in.AdminOverrideMinor < 0 || *in.AdminOverrideMinor > MaxCreditPolicyAmount) {
		return fmt.Errorf("%w: AdminOverrideMinor out of range", ErrEconomicStandingInput)
	}
	if in.EligibleTradeOutcomes != nil && *in.EligibleTradeOutcomes < 0 {
		return fmt.Errorf("%w: EligibleTradeOutcomes must be >= 0", ErrEconomicStandingInput)
	}
	return nil
}
