package econ

import (
	"errors"
	"fmt"
)

// Owner-approved membership parameters recorded in docs/DECISIONS.md section 6
// (2026-12-16). No other numeric defaults are defined in this file; all other
// policy parameters must be supplied explicitly by the owner.
const (
	Owner20261216InitialAllowanceNum int64 = 1
	Owner20261216InitialAllowanceDen int64 = 2
	Owner20261216ProbationDays       int   = 30
)

// Implementation safety bounds. These prevent int64 overflow and runaway
// typos; they are not approved economic policy values.
const (
	MaxCreditPolicyAmount       int64 = 1 << 50 // matches CPS-002 MaxPolicyAmount
	MaxProbationDays            int   = 3650
	MaxGraduationCount          int   = 1 << 20
	MaxGuaranteeMultiplierCapBP int64 = 50000 // matches MaxFactorBP (5x uplift ceiling)
)

// Sentinels returned by credit policy, guarantee, and grant evaluation.
var (
	ErrCreditPolicy = errors.New("econ: invalid credit policy")
	ErrGuarantee    = errors.New("econ: invalid guarantee pledge")
	ErrGrantPolicy  = errors.New("econ: invalid membership grant")
)

// CreditPolicyError names the credit-policy field that failed validation.
type CreditPolicyError struct {
	Field  string
	Reason string
}

func (e *CreditPolicyError) Error() string {
	return fmt.Sprintf("econ: credit policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrCreditPolicy) match.
func (e *CreditPolicyError) Unwrap() error { return ErrCreditPolicy }

func creditPolicyErr(field, reason string) error {
	return &CreditPolicyError{Field: field, Reason: reason}
}

// ProbationPolicy configures membership probation, initial negative-balance
// allowance, graduation requirements, hard member limits, and optional peer
// guarantees. Guarantees are disabled unless explicitly enabled and capped.
type ProbationPolicy struct {
	Version                          string
	ReferenceTradeMinor              int64
	InitialAllowanceNum              int64
	InitialAllowanceDen              int64
	ProbationDays                    int
	GraduatedLimitMinor              int64
	MinCompletedTradesForGraduation  int
	MinDistinctPartnersForGraduation int
	MaxMemberLimitMinor              int64
	OptionalGuaranteesEnabled        bool
	MaxGuaranteeMultiplierBP         int64 // additive uplift cap in BP relative to base limit
	MaxGuarantorExposureBP           int64 // max share of guarantor capacity pledgeable in BP
}

// Owner20261216ProbationPolicy constructs a ProbationPolicy populated solely
// with the owner-approved 2026-12-16 parameters (docs/DECISIONS.md section 6):
// initial allowance 1/2 of ReferenceTradeMinor, 30-day probation, and optional
// guarantees disabled. Unapproved fields (notably MaxMemberLimitMinor, any
// non-zero graduation counts, and guarantee caps if later enabled) remain zero
// and must be supplied explicitly before Validate will succeed.
func Owner20261216ProbationPolicy(version string, referenceTrade, graduatedLimit int64) ProbationPolicy {
	return ProbationPolicy{
		Version:                   version,
		ReferenceTradeMinor:       referenceTrade,
		InitialAllowanceNum:       Owner20261216InitialAllowanceNum,
		InitialAllowanceDen:       Owner20261216InitialAllowanceDen,
		ProbationDays:             Owner20261216ProbationDays,
		GraduatedLimitMinor:       graduatedLimit,
		OptionalGuaranteesEnabled: false,
	}
}

// Validate checks every bound and enforces InitialAllowance <= GraduatedLimit <= MaxMemberLimitMinor.
func (p ProbationPolicy) Validate() error {
	if p.Version == "" {
		return creditPolicyErr("Version", "is empty")
	}
	if p.ReferenceTradeMinor < 1 || p.ReferenceTradeMinor > MaxCreditPolicyAmount {
		return creditPolicyErr("ReferenceTradeMinor", "must be in [1, MaxCreditPolicyAmount]")
	}
	if p.InitialAllowanceDen < 1 || p.InitialAllowanceDen > MaxPolicyValue {
		return creditPolicyErr("InitialAllowanceDen", "must be in [1, MaxPolicyValue]")
	}
	if p.InitialAllowanceNum < 0 || p.InitialAllowanceNum > MaxPolicyValue {
		return creditPolicyErr("InitialAllowanceNum", "must be in [0, MaxPolicyValue]")
	}
	if p.ProbationDays < 0 || p.ProbationDays > MaxProbationDays {
		return creditPolicyErr("ProbationDays", "must be in [0, MaxProbationDays]")
	}
	if p.MinCompletedTradesForGraduation < 0 || p.MinCompletedTradesForGraduation > MaxGraduationCount {
		return creditPolicyErr("MinCompletedTradesForGraduation", "out of range")
	}
	if p.MinDistinctPartnersForGraduation < 0 || p.MinDistinctPartnersForGraduation > MaxGraduationCount {
		return creditPolicyErr("MinDistinctPartnersForGraduation", "out of range")
	}
	if p.MinDistinctPartnersForGraduation > p.MinCompletedTradesForGraduation {
		return creditPolicyErr("MinDistinctPartnersForGraduation", "exceeds MinCompletedTradesForGraduation")
	}
	if p.GraduatedLimitMinor < 0 || p.GraduatedLimitMinor > MaxCreditPolicyAmount {
		return creditPolicyErr("GraduatedLimitMinor", "out of range")
	}
	if p.MaxMemberLimitMinor < 0 || p.MaxMemberLimitMinor > MaxCreditPolicyAmount {
		return creditPolicyErr("MaxMemberLimitMinor", "out of range")
	}
	initial, err := mulDivTrunc(p.ReferenceTradeMinor, p.InitialAllowanceNum, p.InitialAllowanceDen)
	if err != nil {
		return err
	}
	if initial > p.GraduatedLimitMinor {
		return creditPolicyErr("GraduatedLimitMinor", "must be >= initial allowance")
	}
	if p.GraduatedLimitMinor > p.MaxMemberLimitMinor {
		return creditPolicyErr("MaxMemberLimitMinor", "must be >= GraduatedLimitMinor")
	}
	if p.MaxGuaranteeMultiplierBP < 0 || p.MaxGuaranteeMultiplierBP > MaxGuaranteeMultiplierCapBP {
		return creditPolicyErr("MaxGuaranteeMultiplierBP", "must be in [0, MaxGuaranteeMultiplierCapBP]")
	}
	if p.MaxGuarantorExposureBP < 0 || p.MaxGuarantorExposureBP > BPScale {
		return creditPolicyErr("MaxGuarantorExposureBP", "must be in [0, BPScale]")
	}
	if p.OptionalGuaranteesEnabled {
		if p.MaxGuaranteeMultiplierBP < 1 {
			return creditPolicyErr("MaxGuaranteeMultiplierBP", "must be >= 1 when guarantees are enabled")
		}
		if p.MaxGuarantorExposureBP < 1 {
			return creditPolicyErr("MaxGuarantorExposureBP", "must be >= 1 when guarantees are enabled")
		}
	}
	return nil
}

// InitialAllowanceMinor returns floor(ReferenceTradeMinor * InitialAllowanceNum / InitialAllowanceDen).
func (p ProbationPolicy) InitialAllowanceMinor() (int64, error) {
	if err := p.Validate(); err != nil {
		return 0, err
	}
	return mulDivTrunc(p.ReferenceTradeMinor, p.InitialAllowanceNum, p.InitialAllowanceDen)
}

// TrustLimitSchedule maps a verified Economic Trust Score (0..BPScale) to a
// bounded adjustment around ProbationPolicy.GraduatedLimitMinor. When Enabled
// is false, trust scores do not adjust limits.
type TrustLimitSchedule struct {
	Enabled         bool
	Version         string
	MinLimitMinor   int64
	BaselineScoreBP int64
	MaxUpliftBP     int64
	MaxReductionBP  int64
}

// Validate checks bounds for the schedule against p.
func (s TrustLimitSchedule) Validate(p ProbationPolicy) error {
	if s.MinLimitMinor < 0 || s.BaselineScoreBP < 0 || s.MaxUpliftBP < 0 || s.MaxReductionBP < 0 {
		return creditPolicyErr("TrustLimitSchedule", "fields must be non-negative")
	}
	if !s.Enabled {
		return nil
	}
	if s.Version == "" {
		return creditPolicyErr("TrustLimitSchedule.Version", "is empty")
	}
	if s.MinLimitMinor > p.GraduatedLimitMinor {
		return creditPolicyErr("TrustLimitSchedule.MinLimitMinor", "exceeds GraduatedLimitMinor")
	}
	if s.BaselineScoreBP > BPScale {
		return creditPolicyErr("TrustLimitSchedule.BaselineScoreBP", "exceeds BPScale")
	}
	if s.MaxUpliftBP > MaxGuaranteeMultiplierCapBP {
		return creditPolicyErr("TrustLimitSchedule.MaxUpliftBP", "exceeds MaxGuaranteeMultiplierCapBP")
	}
	if s.MaxReductionBP > BPScale {
		return creditPolicyErr("TrustLimitSchedule.MaxReductionBP", "exceeds BPScale")
	}
	return nil
}

// GuaranteePledgeResult reports whether a guarantor's pledge fits within their
// own available credit capacity and the policy exposure ceiling. When Allowed,
// TotalPledgedAfterMinor + GuarantorNetCapacityMinor == guarantorCapacity.
type GuaranteePledgeResult struct {
	Allowed                   bool
	PledgeMinor               int64
	MaxExposureMinor          int64
	TotalPledgedAfterMinor    int64
	RemainingBackingMinor     int64
	GuarantorNetCapacityMinor int64
	Reason                    string
}

// ValidateGuaranteePledge verifies that a peer guarantee pledge deducts from
// the guarantor's own capacity without over-pledging or creating unbacked credit.
func ValidateGuaranteePledge(guarantorCapacity, existingPledges, pledgeAmount int64, policy ProbationPolicy) (GuaranteePledgeResult, error) {
	if err := policy.Validate(); err != nil {
		return GuaranteePledgeResult{}, err
	}
	if !policy.OptionalGuaranteesEnabled {
		return GuaranteePledgeResult{
			Allowed: false,
			Reason:  "guarantees-disabled",
		}, fmt.Errorf("%w: optional guarantees are disabled", ErrGuarantee)
	}
	if guarantorCapacity < 0 || existingPledges < 0 || pledgeAmount <= 0 {
		return GuaranteePledgeResult{}, ErrInput
	}
	if existingPledges > guarantorCapacity {
		return GuaranteePledgeResult{
			Allowed: false,
			Reason:  "existing-exceeds-capacity",
		}, fmt.Errorf("%w: existing pledges exceed guarantor capacity", ErrGuarantee)
	}
	maxExposure, err := mulDivTrunc(guarantorCapacity, policy.MaxGuarantorExposureBP, BPScale)
	if err != nil {
		return GuaranteePledgeResult{}, err
	}
	totalAfter, err := addChecked(existingPledges, pledgeAmount)
	if err != nil {
		return GuaranteePledgeResult{}, err
	}
	if totalAfter > maxExposure {
		rem := int64(0)
		if maxExposure > existingPledges {
			rem = maxExposure - existingPledges
		}
		return GuaranteePledgeResult{
			Allowed:                   false,
			MaxExposureMinor:          maxExposure,
			TotalPledgedAfterMinor:    existingPledges,
			RemainingBackingMinor:     rem,
			GuarantorNetCapacityMinor: guarantorCapacity - existingPledges,
			Reason:                    "exceeds-exposure-cap",
		}, fmt.Errorf("%w: pledge exceeds guarantor exposure cap", ErrGuarantee)
	}
	return GuaranteePledgeResult{
		Allowed:                   true,
		PledgeMinor:               pledgeAmount,
		MaxExposureMinor:          maxExposure,
		TotalPledgedAfterMinor:    totalAfter,
		RemainingBackingMinor:     maxExposure - totalAfter,
		GuarantorNetCapacityMinor: guarantorCapacity - totalAfter,
		Reason:                    "allowed",
	}, nil
}

// MemberLimitInput provides member state for deterministic limit calculation.
// GuaranteeBackingMinor must come from pledges already validated by
// ValidateGuaranteePledge; it is ignored unless OptionalGuaranteesEnabled is true.
type MemberLimitInput struct {
	DaysSinceJoin         int
	CompletedTrades       int
	DistinctPartners      int
	DefaultFlagged        bool
	Suspended             bool
	TrustScoreBP          int64
	TrustHasEvidence      bool
	GuaranteeBackingMinor int64
	AdminOverrideMinor    *int64
}

// MemberLimitDecision explains the resulting negative-balance capacity limit.
// Mutual-credit allowances bound borrowing capacity and never mint balances.
type MemberLimitDecision struct {
	EffectiveLimitMinor   int64
	Probationary          bool
	GuaranteeAppliedMinor int64
	TrustAdjustmentMinor  int64
	CappedByHardMax       bool
	BlockedByDefaultFlag  bool
	Reason                string
}

// ComputeMemberLimit deterministically computes a member's effective credit
// limit. During probation it uses the policy's initial allowance ratio. After
// graduation it optionally applies a bounded trust-score adjustment (with zero
// penalty when TrustHasEvidence is false) and optional peer guarantee backing
// only when OptionalGuaranteesEnabled is true. DefaultFlagged and Suspended
// accounts never expand capacity and are restricted to zero limit.
func ComputeMemberLimit(policy ProbationPolicy, sched TrustLimitSchedule, in MemberLimitInput) (MemberLimitDecision, error) {
	if err := policy.Validate(); err != nil {
		return MemberLimitDecision{}, err
	}
	if err := sched.Validate(policy); err != nil {
		return MemberLimitDecision{}, err
	}
	if in.DaysSinceJoin < 0 || in.CompletedTrades < 0 || in.DistinctPartners < 0 || in.GuaranteeBackingMinor < 0 {
		return MemberLimitDecision{}, ErrInput
	}
	if in.DistinctPartners > in.CompletedTrades {
		return MemberLimitDecision{}, ErrInput
	}
	if in.TrustScoreBP < 0 || in.TrustScoreBP > BPScale {
		return MemberLimitDecision{}, ErrInput
	}
	if in.AdminOverrideMinor != nil && (*in.AdminOverrideMinor < 0 || *in.AdminOverrideMinor > MaxCreditPolicyAmount) {
		return MemberLimitDecision{}, ErrInput
	}

	probationary := in.DaysSinceJoin < policy.ProbationDays ||
		in.CompletedTrades < policy.MinCompletedTradesForGraduation ||
		in.DistinctPartners < policy.MinDistinctPartnersForGraduation

	if in.DefaultFlagged && in.Suspended {
		return MemberLimitDecision{
			EffectiveLimitMinor:  0,
			Probationary:         probationary,
			BlockedByDefaultFlag: true,
			Reason:               "default-flagged-and-suspended",
		}, nil
	}
	if in.DefaultFlagged {
		return MemberLimitDecision{
			EffectiveLimitMinor:  0,
			Probationary:         probationary,
			BlockedByDefaultFlag: true,
			Reason:               "default-flagged",
		}, nil
	}
	if in.Suspended {
		return MemberLimitDecision{
			EffectiveLimitMinor: 0,
			Probationary:        probationary,
			Reason:              "suspended",
		}, nil
	}

	var limit int64
	var trustAdj int64
	var capped bool
	var reason string

	if in.AdminOverrideMinor != nil {
		limit = *in.AdminOverrideMinor
		reason = "admin-override"
		if limit > policy.MaxMemberLimitMinor {
			limit = policy.MaxMemberLimitMinor
			capped = true
			reason = "admin-override-capped"
		}
	} else if probationary {
		var err error
		limit, err = mulDivTrunc(policy.ReferenceTradeMinor, policy.InitialAllowanceNum, policy.InitialAllowanceDen)
		if err != nil {
			return MemberLimitDecision{}, err
		}
		reason = "probation"
	} else {
		limit = policy.GraduatedLimitMinor
		reason = "graduated"
		if sched.Enabled && in.TrustHasEvidence {
			var err error
			var trustCapped bool
			limit, trustAdj, trustCapped, err = applyTrustSchedule(policy, sched, in.TrustScoreBP)
			if err != nil {
				return MemberLimitDecision{}, err
			}
			if trustCapped {
				capped = true
			}
			if trustAdj != 0 {
				reason = "graduated-trust-adjusted"
			}
		}
	}

	var guaranteeApplied int64
	if policy.OptionalGuaranteesEnabled && in.GuaranteeBackingMinor > 0 {
		maxUplift, err := mulDivTrunc(limit, policy.MaxGuaranteeMultiplierBP, BPScale)
		if err != nil {
			return MemberLimitDecision{}, err
		}
		applied := in.GuaranteeBackingMinor
		if applied > maxUplift {
			applied = maxUplift
		}
		next, err := addChecked(limit, applied)
		if err != nil {
			return MemberLimitDecision{}, err
		}
		if next > policy.MaxMemberLimitMinor {
			applied = policy.MaxMemberLimitMinor - limit
			next = policy.MaxMemberLimitMinor
			capped = true
		}
		if applied > 0 {
			limit = next
			guaranteeApplied = applied
			reason += "-with-guarantee"
		}
	}

	return MemberLimitDecision{
		EffectiveLimitMinor:   limit,
		Probationary:          probationary,
		GuaranteeAppliedMinor: guaranteeApplied,
		TrustAdjustmentMinor:  trustAdj,
		CappedByHardMax:       capped,
		BlockedByDefaultFlag:  false,
		Reason:                reason,
	}, nil
}

func applyTrustSchedule(p ProbationPolicy, s TrustLimitSchedule, scoreBP int64) (limit, adj int64, capped bool, err error) {
	base := p.GraduatedLimitMinor
	switch {
	case scoreBP > s.BaselineScoreBP:
		denom := BPScale - s.BaselineScoreBP
		upliftBP, err := mulDivTrunc(scoreBP-s.BaselineScoreBP, s.MaxUpliftBP, denom)
		if err != nil {
			return 0, 0, false, err
		}
		adj, err = mulDivTrunc(base, upliftBP, BPScale)
		if err != nil {
			return 0, 0, false, err
		}
	case scoreBP < s.BaselineScoreBP:
		denom := s.BaselineScoreBP
		reductionBP, err := mulDivTrunc(s.BaselineScoreBP-scoreBP, s.MaxReductionBP, denom)
		if err != nil {
			return 0, 0, false, err
		}
		red, err := mulDivTrunc(base, reductionBP, BPScale)
		if err != nil {
			return 0, 0, false, err
		}
		adj = -red
	}
	next, err := addChecked(base, adj)
	if err != nil {
		return 0, 0, false, err
	}
	if next > p.MaxMemberLimitMinor {
		next = p.MaxMemberLimitMinor
		capped = true
	}
	if next < s.MinLimitMinor {
		next = s.MinLimitMinor
	}
	return next, next - base, capped, nil
}

// GrantDecision is the pure double-entry outcome of checking a proposed
// membership sign-up grant against network cap, platform cap, and budget.
// When Approved is true, SystemDebitMinor + MemberCreditMinor == 0.
type GrantDecision struct {
	Approved             bool
	AmountMinor          int64
	SystemDebitMinor     int64
	MemberCreditMinor    int64
	ZeroSumOK            bool
	BudgetRemainingAfter int64
	BindingCap           string
	Reason               string
}

// EvaluateMembershipGrant checks whether grantAmount can be posted as a
// zero-sum grant from the network system account to a new member account
// without exceeding maxNetworkGrant, maxPlatformGrant, or budget.Remaining().
// It does not mutate budget; callers reserve and settle atomically on posting.
func EvaluateMembershipGrant(grantAmount, maxNetworkGrant, maxPlatformGrant int64, budget Budget) (GrantDecision, error) {
	if grantAmount < 0 || maxNetworkGrant < 0 || maxPlatformGrant < 0 ||
		grantAmount > MaxCreditPolicyAmount || maxNetworkGrant > MaxCreditPolicyAmount || maxPlatformGrant > MaxCreditPolicyAmount {
		return GrantDecision{}, ErrInput
	}
	if !budget.Valid() {
		return GrantDecision{
			Approved:   false,
			ZeroSumOK:  true,
			BindingCap: "invalid-budget",
			Reason:     "invalid-budget",
		}, fmt.Errorf("%w: %w", ErrGrantPolicy, ErrBudgetState)
	}
	rem := budget.Remaining()
	if grantAmount == 0 {
		return GrantDecision{
			Approved:             false,
			ZeroSumOK:            true,
			BudgetRemainingAfter: rem,
			BindingCap:           "disabled",
			Reason:               "grant-disabled",
		}, nil
	}
	if grantAmount > maxNetworkGrant {
		return GrantDecision{
			Approved:             false,
			ZeroSumOK:            true,
			BudgetRemainingAfter: rem,
			BindingCap:           "network-cap",
			Reason:               "exceeds-network-grant-cap",
		}, nil
	}
	if grantAmount > maxPlatformGrant {
		return GrantDecision{
			Approved:             false,
			ZeroSumOK:            true,
			BudgetRemainingAfter: rem,
			BindingCap:           "platform-cap",
			Reason:               "exceeds-platform-grant-cap",
		}, nil
	}
	if grantAmount > rem {
		return GrantDecision{
			Approved:             false,
			ZeroSumOK:            true,
			BudgetRemainingAfter: rem,
			BindingCap:           "budget-exhausted",
			Reason:               "exceeds-remaining-budget",
		}, nil
	}
	return GrantDecision{
		Approved:             true,
		AmountMinor:          grantAmount,
		SystemDebitMinor:     -grantAmount,
		MemberCreditMinor:    grantAmount,
		ZeroSumOK:            true,
		BudgetRemainingAfter: rem - grantAmount,
		Reason:               "approved",
	}, nil
}
