package econ

import (
	"errors"
	"fmt"
	"math/big"
)

// Implementation safety bounds for Economic Trust Score inputs. These prevent
// arithmetic overflow; they are not approved economic policy values.
const (
	MaxTrustTradesCap int64 = 1 << 30
	MaxTrustPriorCap  int64 = 1 << 20
)

// Confidence tier labels returned by ComputeTrustScore.
const (
	TrustTierInsufficient = "insufficient"
	TrustTierLow          = "low"
	TrustTierModerate     = "moderate"
	TrustTierHigh         = "high"
)

// Sentinels returned by trust policy validation and scoring.
var (
	ErrTrustPolicy  = errors.New("econ: invalid trust policy")
	ErrTrustSignals = errors.New("econ: invalid trust signals")
)

// TrustPolicyError names the trust-policy field that failed validation.
type TrustPolicyError struct {
	Field  string
	Reason string
}

func (e *TrustPolicyError) Error() string {
	return fmt.Sprintf("econ: trust policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrTrustPolicy) match.
func (e *TrustPolicyError) Unwrap() error { return ErrTrustPolicy }

func trustPolicyErr(field, reason string) error {
	return &TrustPolicyError{Field: field, Reason: reason}
}

// TrustPolicy holds owner-supplied parameters for the pure, privacy-preserving
// Economic Trust Score (CPS-009 draft). This package defines no default policy.
type TrustPolicy struct {
	Version                string
	MinEligibleTrades      int64
	PriorPositive          int64
	PriorTotal             int64
	ReliabilityWeightBP    int64
	BreadthWeightBP        int64
	StandingWeightBP       int64
	SponsorshipWeightBP    int64
	MaxSponsorshipWeightBP int64
	TargetDistinctPartners int64
	MaxSponsorshipUpliftBP int64
	DisputePenaltyBP       int64
	ReversalPenaltyBP      int64
}

// Validate checks bounds, weight conservation (sum == BPScale), and ensures
// sponsorship cannot dominate genuine trade reliability.
func (p TrustPolicy) Validate() error {
	if p.Version == "" {
		return trustPolicyErr("Version", "is empty")
	}
	if p.MinEligibleTrades < 1 || p.MinEligibleTrades > MaxTrustTradesCap {
		return trustPolicyErr("MinEligibleTrades", "must be in [1, MaxTrustTradesCap]")
	}
	if p.PriorPositive < 0 {
		return trustPolicyErr("PriorPositive", "must be non-negative")
	}
	if p.PriorTotal < 1 || p.PriorTotal > MaxTrustPriorCap {
		return trustPolicyErr("PriorTotal", "must be in [1, MaxTrustPriorCap]")
	}
	if p.PriorPositive > p.PriorTotal {
		return trustPolicyErr("PriorPositive", "exceeds PriorTotal")
	}
	if p.ReliabilityWeightBP < 1 {
		return trustPolicyErr("ReliabilityWeightBP", "must be >= 1")
	}
	if p.BreadthWeightBP < 0 {
		return trustPolicyErr("BreadthWeightBP", "must be non-negative")
	}
	if p.StandingWeightBP < 0 {
		return trustPolicyErr("StandingWeightBP", "must be non-negative")
	}
	if p.SponsorshipWeightBP < 0 {
		return trustPolicyErr("SponsorshipWeightBP", "must be non-negative")
	}
	if p.MaxSponsorshipWeightBP < 0 || p.MaxSponsorshipWeightBP >= BPScale {
		return trustPolicyErr("MaxSponsorshipWeightBP", "must be in [0, BPScale-1]")
	}
	if p.SponsorshipWeightBP > p.MaxSponsorshipWeightBP {
		return trustPolicyErr("SponsorshipWeightBP", "exceeds MaxSponsorshipWeightBP")
	}
	if p.SponsorshipWeightBP >= p.ReliabilityWeightBP {
		return trustPolicyErr("SponsorshipWeightBP", "must be below ReliabilityWeightBP")
	}
	sum := int64(0)
	for _, w := range []int64{p.ReliabilityWeightBP, p.BreadthWeightBP, p.StandingWeightBP, p.SponsorshipWeightBP} {
		var err error
		if sum, err = addChecked(sum, w); err != nil {
			return trustPolicyErr("weights", "overflow")
		}
	}
	if sum != BPScale {
		return trustPolicyErr("weights", "must sum to BPScale")
	}
	if p.TargetDistinctPartners < 1 || p.TargetDistinctPartners > MaxTrustTradesCap {
		return trustPolicyErr("TargetDistinctPartners", "must be in [1, MaxTrustTradesCap]")
	}
	if p.MaxSponsorshipUpliftBP < 0 || p.MaxSponsorshipUpliftBP > BPScale {
		return trustPolicyErr("MaxSponsorshipUpliftBP", "must be in [0, BPScale]")
	}
	if p.DisputePenaltyBP < 0 || p.DisputePenaltyBP > BPScale {
		return trustPolicyErr("DisputePenaltyBP", "must be in [0, BPScale]")
	}
	if p.ReversalPenaltyBP < 0 || p.ReversalPenaltyBP > BPScale {
		return trustPolicyErr("ReversalPenaltyBP", "must be in [0, BPScale]")
	}
	return nil
}

// TrustSignals contains privacy-preserving aggregate counts only. It never
// accepts raw counterparty identities or private social graphs. PrivacyModeUsed
// is accepted solely so callers can verify zero privacy-mode penalty.
type TrustSignals struct {
	EligibleTrades            int64
	PositiveOutcomes          int64
	DistinctPartners          int64
	DisputesUpheldAgainst     int64
	ReversedTrades            int64
	DefaultFlagged            bool
	SponsorshipContributionBP int64
	PrivacyModeUsed           bool
}

// TrustScore is the deterministic output of ComputeTrustScore. When
// SufficientEvidence is false, ScoreBP and all component fields are zero to
// avoid false precision on thin histories.
type TrustScore struct {
	PolicyVersion      string
	ScoreBP            int64
	ReliabilityBP      int64
	BreadthBP          int64
	StandingBP         int64
	SponsorshipBP      int64
	EligibleTrades     int64
	SufficientEvidence bool
	ConfidenceTier     string
}

// ComputeTrustScore calculates a bounded [0, BPScale] trust score using exact
// integer arithmetic and Bayesian smoothing for reliability. PrivacyModeUsed is
// intentionally ignored in all computations (strict privacy-mode parity).
func ComputeTrustScore(p TrustPolicy, s TrustSignals) (TrustScore, error) {
	if err := p.Validate(); err != nil {
		return TrustScore{}, err
	}
	if err := validateTrustSignals(s); err != nil {
		return TrustScore{}, err
	}
	if s.EligibleTrades < p.MinEligibleTrades {
		return TrustScore{
			PolicyVersion:      p.Version,
			EligibleTrades:     s.EligibleTrades,
			SufficientEvidence: false,
			ConfidenceTier:     TrustTierInsufficient,
		}, nil
	}

	reliabilityBP, err := mulDivTrunc(s.PositiveOutcomes+p.PriorPositive, BPScale, s.EligibleTrades+p.PriorTotal)
	if err != nil {
		return TrustScore{}, err
	}
	reliabilityBP = clamp(reliabilityBP, 0, BPScale)

	cappedPartners := clamp(s.DistinctPartners, 0, p.TargetDistinctPartners)
	breadthBP, err := mulDivTrunc(cappedPartners, BPScale, p.TargetDistinctPartners)
	if err != nil {
		return TrustScore{}, err
	}
	breadthBP = clamp(breadthBP, 0, BPScale)

	standingBP := computeStandingBP(p, s)
	sponsorshipBP := clamp(s.SponsorshipContributionBP, 0, p.MaxSponsorshipUpliftBP)

	weighted := new(big.Int)
	term := new(big.Int)
	for _, pair := range [][2]int64{
		{reliabilityBP, p.ReliabilityWeightBP},
		{breadthBP, p.BreadthWeightBP},
		{standingBP, p.StandingWeightBP},
		{sponsorshipBP, p.SponsorshipWeightBP},
	} {
		term.Mul(big.NewInt(pair[0]), big.NewInt(pair[1]))
		weighted.Add(weighted, term)
	}
	weighted.Quo(weighted, big.NewInt(BPScale))
	if !weighted.IsInt64() {
		return TrustScore{}, ErrOverflow
	}
	scoreBP := clamp(weighted.Int64(), 0, BPScale)

	return TrustScore{
		PolicyVersion:      p.Version,
		ScoreBP:            scoreBP,
		ReliabilityBP:      reliabilityBP,
		BreadthBP:          breadthBP,
		StandingBP:         standingBP,
		SponsorshipBP:      sponsorshipBP,
		EligibleTrades:     s.EligibleTrades,
		SufficientEvidence: true,
		ConfidenceTier:     trustConfidenceTier(p.MinEligibleTrades, s.EligibleTrades),
	}, nil
}

func validateTrustSignals(s TrustSignals) error {
	if s.EligibleTrades < 0 || s.EligibleTrades > MaxTrustTradesCap {
		return fmt.Errorf("%w: EligibleTrades out of range", ErrTrustSignals)
	}
	if s.PositiveOutcomes < 0 || s.PositiveOutcomes > s.EligibleTrades {
		return fmt.Errorf("%w: PositiveOutcomes out of range", ErrTrustSignals)
	}
	if s.DistinctPartners < 0 || s.DistinctPartners > s.EligibleTrades {
		return fmt.Errorf("%w: DistinctPartners out of range", ErrTrustSignals)
	}
	if s.DisputesUpheldAgainst < 0 || s.DisputesUpheldAgainst > s.EligibleTrades {
		return fmt.Errorf("%w: DisputesUpheldAgainst out of range", ErrTrustSignals)
	}
	if s.ReversedTrades < 0 || s.ReversedTrades > s.EligibleTrades {
		return fmt.Errorf("%w: ReversedTrades out of range", ErrTrustSignals)
	}
	if s.SponsorshipContributionBP < 0 || s.SponsorshipContributionBP > BPScale {
		return fmt.Errorf("%w: SponsorshipContributionBP out of range", ErrTrustSignals)
	}
	return nil
}

func computeStandingBP(p TrustPolicy, s TrustSignals) int64 {
	if s.DefaultFlagged {
		return 0
	}
	disputePen := new(big.Int).Mul(big.NewInt(s.DisputesUpheldAgainst), big.NewInt(p.DisputePenaltyBP))
	reversalPen := new(big.Int).Mul(big.NewInt(s.ReversedTrades), big.NewInt(p.ReversalPenaltyBP))
	totalPen := new(big.Int).Add(disputePen, reversalPen)
	bp := big.NewInt(BPScale)
	if totalPen.Cmp(bp) >= 0 {
		return 0
	}
	return BPScale - totalPen.Int64()
}

// trustConfidenceTier maps eligible trade count to descriptive tiers relative
// to the owner-supplied MinEligibleTrades floor (thresholds are open for owner
// confirmation; see docs/dev/econ-engine-credit-circulation.md).
func trustConfidenceTier(minEligible, eligible int64) string {
	switch {
	case eligible < minEligible:
		return TrustTierInsufficient
	case eligible < minEligible*2:
		return TrustTierLow
	case eligible < minEligible*4:
		return TrustTierModerate
	default:
		return TrustTierHigh
	}
}
