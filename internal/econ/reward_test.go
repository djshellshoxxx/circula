package econ

import (
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

func TestRewardWorkedExample(t *testing.T) {
	in := RewardInput{Base: 1000, WeightBP: 11000, PrivacyBP: 12500, QualityBP: 8000, MemberRemaining: 5000, CategoryRemaining: 5000, BudgetRemaining: 5000}
	r, err := ComputeReward(in)
	if err != nil || r.Amount != 1100 || r.Uncapped != 1100 || r.Binding != CapNone {
		t.Fatalf("%+v %v", r, err)
	}
	in.BudgetRemaining = 700
	r, _ = ComputeReward(in)
	if r.Amount != 700 || r.Uncapped != 1100 || r.Binding != CapBudget {
		t.Fatalf("budget cap: %+v", r)
	}
}

func TestRewardDeniedByAnExhaustedCap(t *testing.T) {
	base := RewardInput{Base: 1000, WeightBP: 10000, PrivacyBP: 10000, QualityBP: 10000, MemberRemaining: 9999, CategoryRemaining: 9999, BudgetRemaining: 9999}
	for cap, mut := range map[Cap]func(*RewardInput){
		CapMember:   func(i *RewardInput) { i.MemberRemaining = 0 },
		CapCategory: func(i *RewardInput) { i.CategoryRemaining = -5 }, // negative counts as none
		CapBudget:   func(i *RewardInput) { i.BudgetRemaining = 0 },
	} {
		in := base
		mut(&in)
		r, err := ComputeReward(in)
		if err != nil || !r.Denied() || r.Binding != cap {
			t.Errorf("%s: %+v %v", cap, r, err)
		}
	}
	// Zero base and zero factors earn nothing and are not blamed on a cap.
	r, _ := ComputeReward(RewardInput{Base: 0, WeightBP: 10000, PrivacyBP: 10000, QualityBP: 10000, BudgetRemaining: 10})
	if r.Amount != 0 || r.Binding != CapNone {
		t.Fatalf("%+v", r)
	}
}

func TestRewardRoundsDownAndRejectsBadInput(t *testing.T) {
	r, _ := ComputeReward(RewardInput{Base: 1, WeightBP: 9999, PrivacyBP: 10000, QualityBP: 10000, BudgetRemaining: 10, MemberRemaining: 10, CategoryRemaining: 10})
	if r.Amount != 0 {
		t.Fatalf("1 * 0.9999 must floor to 0, got %d", r.Amount)
	}
	for _, in := range []RewardInput{
		{Base: -1}, {WeightBP: -1}, {PrivacyBP: MaxFactorBP + 1}, {QualityBP: -1},
	} {
		if _, err := ComputeReward(in); err != ErrInput {
			t.Errorf("%+v: %v", in, err)
		}
	}
	// A product that does not fit int64 is an error, not a wrapped number.
	_, err := ComputeReward(RewardInput{Base: math.MaxInt64, WeightBP: MaxFactorBP, PrivacyBP: MaxFactorBP, QualityBP: MaxFactorBP})
	if err != ErrOverflow {
		t.Fatalf("overflow: %v", err)
	}
}

func TestRewardMatchesExactRationalReference(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < 20000; i++ {
		in := RewardInput{
			Base: r.Int64N(1 << 40), WeightBP: r.Int64N(MaxFactorBP + 1), PrivacyBP: r.Int64N(MaxFactorBP + 1), QualityBP: r.Int64N(MaxFactorBP + 1),
			MemberRemaining: r.Int64N(1 << 40), CategoryRemaining: r.Int64N(1 << 40), BudgetRemaining: r.Int64N(1 << 40),
		}
		got, err := ComputeReward(in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		exact := new(big.Rat).SetInt64(in.Base)
		for _, f := range []int64{in.WeightBP, in.PrivacyBP, in.QualityBP} {
			exact.Mul(exact, big.NewRat(f, BPScale))
		}
		fl := new(big.Int).Quo(exact.Num(), exact.Denom())
		if fl.Int64() != got.Uncapped {
			t.Fatalf("%+v: uncapped %d, exact floor %s", in, got.Uncapped, fl)
		}
		min := got.Uncapped
		for _, c := range []int64{in.MemberRemaining, in.CategoryRemaining, in.BudgetRemaining} {
			if c < min {
				min = c
			}
		}
		if got.Amount != min || got.Amount < 0 || got.Amount > got.Uncapped {
			t.Fatalf("%+v: amount %d, want %d", in, got.Amount, min)
		}
	}
}

func TestBudgetLifecycleAndInvariant(t *testing.T) {
	b := Budget{Limit: 1000}
	if err := b.Reserve(700); err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(301); err != ErrBudgetExhausted {
		t.Fatalf("over limit: %v", err)
	}
	if err := b.Reserve(0); err != ErrInput {
		t.Fatalf("zero reservation: %v", err)
	}
	if err := b.Reserve(-5); err != ErrInput {
		t.Fatalf("negative reservation: %v", err)
	}
	if err := b.Settle(500); err != nil {
		t.Fatal(err)
	}
	if err := b.Release(200); err != nil {
		t.Fatal(err)
	}
	if b != (Budget{Limit: 1000, Committed: 0, Spent: 500}) || b.Remaining() != 500 {
		t.Fatalf("%+v", b)
	}
	if err := b.Release(1); err != ErrBudgetState {
		t.Fatalf("release more than committed: %v", err)
	}
	if err := b.Settle(1); err != ErrBudgetState {
		t.Fatalf("settle more than committed: %v", err)
	}
	if (Budget{Limit: 10, Committed: 6, Spent: 6}).Valid() || (Budget{Limit: -1}).Valid() || (Budget{Limit: math.MaxInt64, Committed: math.MaxInt64, Spent: 1}).Valid() {
		t.Fatal("invalid budget reported valid")
	}
	broken := Budget{Limit: 10, Committed: 6, Spent: 6}
	if err := broken.Settle(1); err != ErrBudgetState || broken != (Budget{Limit: 10, Committed: 6, Spent: 6}) {
		t.Fatalf("an invalid budget must refuse to change: %v %+v", err, broken)
	}
	if (Budget{Limit: 10, Committed: 6, Spent: 6}).Remaining() != 0 {
		t.Fatal("invalid budget has remaining capacity")
	}
}

// The last unit cannot be committed twice, and spending never exceeds the
// limit however operations interleave.
func TestBudgetNeverExceedsLimitUnderRandomOperations(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for run := 0; run < 200; run++ {
		b := Budget{Limit: r.Int64N(5000)}
		var granted int64
		for step := 0; step < 300; step++ {
			n := r.Int64N(400) + 1
			switch r.IntN(3) {
			case 0:
				if b.Reserve(n) == nil {
					granted += n
				}
			case 1:
				_ = b.Settle(n)
			default:
				_ = b.Release(n)
			}
			if !b.Valid() {
				t.Fatalf("invariant broken: %+v", b)
			}
		}
		if b.Spent > b.Limit || b.Spent+b.Committed > granted {
			t.Fatalf("overspent: %+v granted %d", b, granted)
		}
	}
}
