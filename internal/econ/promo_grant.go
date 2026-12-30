package econ

import (
	"errors"
	"fmt"
	"math"
)

// Funded Promotional Grants (draft, NOT wired).
//
// Every promotional grant is funded strictly from an explicit Budget
// (double-entry conservation: CampaignDebitMinor == MemberCreditMinor ==
// GrantedMinor). No unbacked credit is ever created. When DebtRepaymentOnly is
// true, grants can only reduce a member's eligible negative balance toward zero.

// ErrPromoGrantPolicy is the sentinel for an invalid PromoGrantPolicy.
var ErrPromoGrantPolicy = errors.New("econ: invalid promo grant policy")

// PromoGrantPolicyError names the policy field that failed validation.
type PromoGrantPolicyError struct {
	Field  string
	Reason string
}

func (e *PromoGrantPolicyError) Error() string {
	return fmt.Sprintf("econ: promo grant policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrPromoGrantPolicy) match.
func (e *PromoGrantPolicyError) Unwrap() error { return ErrPromoGrantPolicy }

// PromoGrantPolicy holds explicit owner-supplied campaign rules. No defaults
// are defined; every campaign must pass Validate.
type PromoGrantPolicy struct {
	Version             string
	CampaignID          string
	PerMemberCapMinor   int64
	MinCompletedTrades  int64
	MinDistinctPartners int64
	DebtRepaymentOnly   bool
	AllowProbationary   bool
}

// Validate checks campaign configuration bounds.
func (p PromoGrantPolicy) Validate() error {
	bad := func(field, reason string) error { return &PromoGrantPolicyError{Field: field, Reason: reason} }
	if p.Version == "" {
		return bad("Version", "is empty")
	}
	if p.CampaignID == "" {
		return bad("CampaignID", "is empty")
	}
	if p.PerMemberCapMinor < 1 {
		return bad("PerMemberCapMinor", "must be positive")
	}
	if p.MinCompletedTrades < 0 {
		return bad("MinCompletedTrades", "must be non-negative")
	}
	if p.MinDistinctPartners < 0 {
		return bad("MinDistinctPartners", "must be non-negative")
	}
	return nil
}

// CapDebt names the recipient's eligible debt as the binding cap when
// DebtRepaymentOnly limits a promotional grant.
const CapDebt Cap = "debt"

// PromoGrantReason is a coarse deterministic outcome code for a grant request.
type PromoGrantReason string

// Promotional grant outcome codes.
const (
	PromoGranted                    PromoGrantReason = "granted"
	PromoGrantedCapped              PromoGrantReason = "granted_capped"
	PromoDeniedNonPositiveAmount    PromoGrantReason = "non_positive_amount"
	PromoDeniedProbationary         PromoGrantReason = "probationary_member"
	PromoDeniedInsufficientTrades   PromoGrantReason = "insufficient_trades"
	PromoDeniedInsufficientPartners PromoGrantReason = "insufficient_partners"
	PromoDeniedMemberCap            PromoGrantReason = "member_cap_exhausted"
	PromoDeniedNoEligibleDebt       PromoGrantReason = "no_eligible_debt"
	PromoDeniedBudgetExhausted      PromoGrantReason = "budget_exhausted"
)

// PromoGrantRequest describes one member's candidate promotional grant draw.
// When DryRun is true, EvaluatePromoGrant previews the decision without calling
// Budget.Reserve.
type PromoGrantRequest struct {
	MemberID                  string
	RequestedMinor            int64
	MemberAlreadyGrantedMinor int64
	MemberBalanceMinor        int64
	CompletedTrades           int64
	DistinctPartners          int64
	Probationary              bool
	DryRun                    bool
}

// PromoGrantDecision records the double-entry grant outcome and budget state.
type PromoGrantDecision struct {
	PolicyVersion       string
	CampaignID          string
	MemberID            string
	Allowed             bool
	Reserved            bool
	Reason              PromoGrantReason
	BindingCap          Cap
	RequestedMinor      int64
	GrantedMinor        int64
	CampaignDebitMinor  int64
	MemberCreditMinor   int64
	ExcessRejectedMinor int64
	MemberBalanceAfter  int64
	BudgetRemaining     int64
}

// EvaluatePromoGrant validates eligibility, per-member cap, optional debt-only
// limit, and remaining campaign budget. Unless req.DryRun is true, an allowed
// grant reserves GrantedMinor in budget via Budget.Reserve.
func EvaluatePromoGrant(p PromoGrantPolicy, req PromoGrantRequest, budget *Budget) (PromoGrantDecision, error) {
	if err := p.Validate(); err != nil {
		return PromoGrantDecision{}, err
	}
	if budget == nil || !budget.Valid() {
		return PromoGrantDecision{}, ErrBudgetState
	}
	if req.MemberID == "" || req.MemberAlreadyGrantedMinor < 0 || req.CompletedTrades < 0 || req.DistinctPartners < 0 {
		return PromoGrantDecision{}, ErrInput
	}
	if p.DebtRepaymentOnly && req.MemberBalanceMinor == math.MinInt64 {
		return PromoGrantDecision{}, ErrOverflow
	}

	budgetRem := budget.Remaining()
	dec := PromoGrantDecision{
		PolicyVersion:      p.Version,
		CampaignID:         p.CampaignID,
		MemberID:           req.MemberID,
		BindingCap:         CapNone,
		RequestedMinor:     req.RequestedMinor,
		MemberBalanceAfter: req.MemberBalanceMinor,
		BudgetRemaining:    budgetRem,
	}
	if req.RequestedMinor > 0 {
		dec.ExcessRejectedMinor = req.RequestedMinor
	}

	if req.RequestedMinor <= 0 {
		dec.Reason = PromoDeniedNonPositiveAmount
		return dec, nil
	}
	if req.Probationary && !p.AllowProbationary {
		dec.Reason = PromoDeniedProbationary
		return dec, nil
	}
	if req.CompletedTrades < p.MinCompletedTrades {
		dec.Reason = PromoDeniedInsufficientTrades
		return dec, nil
	}
	if req.DistinctPartners < p.MinDistinctPartners {
		dec.Reason = PromoDeniedInsufficientPartners
		return dec, nil
	}

	memberRem := p.PerMemberCapMinor - req.MemberAlreadyGrantedMinor
	if memberRem < 0 {
		memberRem = 0
	}
	if memberRem == 0 {
		dec.BindingCap = CapMember
		dec.Reason = PromoDeniedMemberCap
		return dec, nil
	}

	var eligibleDebt int64
	if p.DebtRepaymentOnly {
		if req.MemberBalanceMinor >= 0 {
			dec.Reason = PromoDeniedNoEligibleDebt
			return dec, nil
		}
		eligibleDebt = -req.MemberBalanceMinor
	}

	if budgetRem == 0 {
		dec.BindingCap = CapBudget
		dec.Reason = PromoDeniedBudgetExhausted
		return dec, nil
	}

	granted := req.RequestedMinor
	binding := CapNone
	if memberRem < granted {
		granted = memberRem
		binding = CapMember
	}
	if budgetRem < granted {
		granted = budgetRem
		binding = CapBudget
	}
	if p.DebtRepaymentOnly && eligibleDebt < granted {
		granted = eligibleDebt
		binding = CapDebt
	}

	balAfter, err := addChecked(req.MemberBalanceMinor, granted)
	if err != nil {
		return PromoGrantDecision{}, err
	}

	if !req.DryRun {
		if err := budget.Reserve(granted); err != nil {
			return PromoGrantDecision{}, err
		}
		dec.Reserved = true
	}

	dec.Allowed = true
	dec.BindingCap = binding
	dec.GrantedMinor = granted
	dec.CampaignDebitMinor = granted
	dec.MemberCreditMinor = granted
	dec.ExcessRejectedMinor = req.RequestedMinor - granted
	dec.MemberBalanceAfter = balAfter
	dec.BudgetRemaining = budget.Remaining()
	if granted < req.RequestedMinor {
		dec.Reason = PromoGrantedCapped
	} else {
		dec.Reason = PromoGranted
	}
	return dec, nil
}

// CommitPromoGrant settles amount committed units in budget as spent.
func CommitPromoGrant(budget *Budget, amount int64) error {
	if budget == nil {
		return ErrBudgetState
	}
	return budget.Settle(amount)
}

// RollbackPromoGrant releases amount committed units back to budget.
func RollbackPromoGrant(budget *Budget, amount int64) error {
	if budget == nil {
		return ErrBudgetState
	}
	return budget.Release(amount)
}
