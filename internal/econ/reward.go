package econ

import (
	"errors"
	"math/big"
)

// MaxFactorBP bounds every reward multiplier (weight, privacy, quality).
const MaxFactorBP int64 = 50000

// Cap names the limit that bound a reward.
type Cap string

// The caps, in the order they are reported when more than one binds.
const (
	CapNone     Cap = ""
	CapMember   Cap = "member"
	CapCategory Cap = "category"
	CapBudget   Cap = "budget"
)

// ErrInput means a reward input is outside its range.
var ErrInput = errors.New("econ: input out of range")

// RewardInput is one reward calculation. Money is int64 minor units and every
// multiplier is in basis points.
type RewardInput struct {
	Base      int64
	WeightBP  int64
	PrivacyBP int64
	QualityBP int64
	// Remaining allowance under each cap. Zero or negative means none left.
	MemberRemaining   int64
	CategoryRemaining int64
	BudgetRemaining   int64
}

// RewardResult is the outcome. Amount is zero when the reward is denied; check
// Binding to learn which cap denied it.
type RewardResult struct {
	Amount   int64
	Uncapped int64
	Binding  Cap
}

// Denied reports a zero amount.
func (r RewardResult) Denied() bool { return r.Amount <= 0 }

// ComputeReward returns floor(base*weight*privacy*quality / 10000^3), reduced
// to the smallest remaining cap. It never returns more than any cap allows and
// never uses floating point. Product overflow is an error, not a wrap.
func ComputeReward(in RewardInput) (RewardResult, error) {
	if in.Base < 0 {
		return RewardResult{}, ErrInput
	}
	for _, f := range []int64{in.WeightBP, in.PrivacyBP, in.QualityBP} {
		if f < 0 || f > MaxFactorBP {
			return RewardResult{}, ErrInput
		}
	}
	p := new(big.Int).Mul(big.NewInt(in.Base), big.NewInt(in.WeightBP))
	p.Mul(p, big.NewInt(in.PrivacyBP))
	p.Mul(p, big.NewInt(in.QualityBP))
	d := big.NewInt(BPScale)
	d.Mul(d, big.NewInt(BPScale))
	d.Mul(d, big.NewInt(BPScale))
	p.Quo(p, d) // operands are non-negative, so this is floor
	if !p.IsInt64() {
		return RewardResult{}, ErrOverflow
	}
	uncapped := p.Int64()

	amount, binding := uncapped, CapNone
	for _, c := range []struct {
		name Cap
		left int64
	}{{CapMember, in.MemberRemaining}, {CapCategory, in.CategoryRemaining}, {CapBudget, in.BudgetRemaining}} {
		left := c.left
		if left < 0 {
			left = 0
		}
		if left < amount {
			amount, binding = left, c.name
		}
	}
	return RewardResult{Amount: amount, Uncapped: uncapped, Binding: binding}, nil
}
