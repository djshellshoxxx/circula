package econ

import (
	"errors"
	"math"
	"testing"
)

// Test fixture policy only; NOT approved production policy.
func fixturePromoPolicy() PromoGrantPolicy {
	return PromoGrantPolicy{
		Version:             "promo-fixture-v1",
		CampaignID:          "camp-test-1",
		PerMemberCapMinor:   1000,
		MinCompletedTrades:  2,
		MinDistinctPartners: 2,
		DebtRepaymentOnly:   true,
		AllowProbationary:   false,
	}
}

func TestPromoGrantPolicyValidate(t *testing.T) {
	if err := fixturePromoPolicy().Validate(); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*PromoGrantPolicy)
	}{
		{"empty version", func(p *PromoGrantPolicy) { p.Version = "" }},
		{"empty campaign", func(p *PromoGrantPolicy) { p.CampaignID = "" }},
		{"cap zero", func(p *PromoGrantPolicy) { p.PerMemberCapMinor = 0 }},
		{"cap negative", func(p *PromoGrantPolicy) { p.PerMemberCapMinor = -10 }},
		{"min trades negative", func(p *PromoGrantPolicy) { p.MinCompletedTrades = -1 }},
		{"min partners negative", func(p *PromoGrantPolicy) { p.MinDistinctPartners = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := fixturePromoPolicy()
			tc.mutate(&p)
			err := p.Validate()
			if !errors.Is(err, ErrPromoGrantPolicy) {
				t.Fatalf("expected ErrPromoGrantPolicy, got %v", err)
			}
		})
	}
}

func TestEvaluatePromoGrantEligibilityAndCaps(t *testing.T) {
	p := fixturePromoPolicy()

	t.Run("nil or invalid budget rejected", func(t *testing.T) {
		req := PromoGrantRequest{MemberID: "m-1", RequestedMinor: 200, MemberBalanceMinor: -500, CompletedTrades: 3, DistinctPartners: 2}
		if _, err := EvaluatePromoGrant(p, req, nil); !errors.Is(err, ErrBudgetState) {
			t.Fatalf("expected ErrBudgetState for nil budget, got %v", err)
		}
		bad := &Budget{Limit: 100, Committed: 60, Spent: 50}
		if _, err := EvaluatePromoGrant(p, req, bad); !errors.Is(err, ErrBudgetState) {
			t.Fatalf("expected ErrBudgetState for invalid budget, got %v", err)
		}
	})

	t.Run("invalid request inputs", func(t *testing.T) {
		b := &Budget{Limit: 1000}
		reqs := []PromoGrantRequest{
			{MemberID: "", RequestedMinor: 100},
			{MemberID: "m-1", RequestedMinor: 100, MemberAlreadyGrantedMinor: -1},
			{MemberID: "m-1", RequestedMinor: 100, CompletedTrades: -1},
			{MemberID: "m-1", RequestedMinor: 100, DistinctPartners: -1},
		}
		for i, r := range reqs {
			if _, err := EvaluatePromoGrant(p, r, b); !errors.Is(err, ErrInput) {
				t.Fatalf("case %d expected ErrInput, got %v", i, err)
			}
		}
		// MinInt64 overflow guard under DebtRepaymentOnly.
		ov := PromoGrantRequest{MemberID: "m-1", RequestedMinor: 100, MemberBalanceMinor: math.MinInt64, CompletedTrades: 3, DistinctPartners: 2}
		if _, err := EvaluatePromoGrant(p, ov, b); !errors.Is(err, ErrOverflow) {
			t.Fatalf("expected ErrOverflow, got %v", err)
		}
	})

	t.Run("denied cases never mutate budget", func(t *testing.T) {
		b := &Budget{Limit: 5000}
		cases := []struct {
			name string
			req  PromoGrantRequest
			want PromoGrantReason
		}{
			{"zero request", PromoGrantRequest{MemberID: "m-1", RequestedMinor: 0, MemberBalanceMinor: -500, CompletedTrades: 3, DistinctPartners: 2}, PromoDeniedNonPositiveAmount},
			{"probationary", PromoGrantRequest{MemberID: "m-1", RequestedMinor: 100, MemberBalanceMinor: -500, CompletedTrades: 3, DistinctPartners: 2, Probationary: true}, PromoDeniedProbationary},
			{"insufficient trades", PromoGrantRequest{MemberID: "m-1", RequestedMinor: 100, MemberBalanceMinor: -500, CompletedTrades: 1, DistinctPartners: 2}, PromoDeniedInsufficientTrades},
			{"insufficient partners", PromoGrantRequest{MemberID: "m-1", RequestedMinor: 100, MemberBalanceMinor: -500, CompletedTrades: 2, DistinctPartners: 1}, PromoDeniedInsufficientPartners},
			{"member cap exhausted", PromoGrantRequest{MemberID: "m-1", RequestedMinor: 100, MemberAlreadyGrantedMinor: 1000, MemberBalanceMinor: -500, CompletedTrades: 2, DistinctPartners: 2}, PromoDeniedMemberCap},
			{"no eligible debt", PromoGrantRequest{MemberID: "m-1", RequestedMinor: 100, MemberBalanceMinor: 0, CompletedTrades: 2, DistinctPartners: 2}, PromoDeniedNoEligibleDebt},
			{"positive balance under debt only", PromoGrantRequest{MemberID: "m-1", RequestedMinor: 100, MemberBalanceMinor: 250, CompletedTrades: 2, DistinctPartners: 2}, PromoDeniedNoEligibleDebt},
		}
		for _, tc := range cases {
			d, err := EvaluatePromoGrant(p, tc.req, b)
			if err != nil {
				t.Fatalf("%s: unexpected err %v", tc.name, err)
			}
			if d.Allowed || d.Reserved || d.Reason != tc.want || d.GrantedMinor != 0 || d.CampaignDebitMinor != 0 || d.MemberCreditMinor != 0 {
				t.Fatalf("%s: unexpected decision %+v", tc.name, d)
			}
			if b.Committed != 0 || b.Spent != 0 {
				t.Fatalf("%s: budget mutated: %+v", tc.name, *b)
			}
		}
	})

	t.Run("member cap, budget cap, and debt cap enforced", func(t *testing.T) {
		b := &Budget{Limit: 400}
		req := PromoGrantRequest{
			MemberID:                  "m-1",
			RequestedMinor:            900,
			MemberAlreadyGrantedMinor: 500, // 500 left
			MemberBalanceMinor:        -300,
			CompletedTrades:           4,
			DistinctPartners:          3,
		}
		d, err := EvaluatePromoGrant(p, req, b)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed || !d.Reserved || d.Reason != PromoGrantedCapped || d.BindingCap != CapDebt {
			t.Fatalf("unexpected decision: %+v", d)
		}
		if d.GrantedMinor != 300 || d.CampaignDebitMinor != 300 || d.MemberCreditMinor != 300 || d.ExcessRejectedMinor != 600 || d.MemberBalanceAfter != 0 {
			t.Fatalf("conservation/debt violated: %+v", d)
		}
		if b.Committed != 300 || b.Remaining() != 100 || d.BudgetRemaining != 100 {
			t.Fatalf("unexpected budget state: %+v decision=%+v", *b, d)
		}

		// Second request capped by remaining budget (100).
		req2 := PromoGrantRequest{
			MemberID:           "m-2",
			RequestedMinor:     500,
			MemberBalanceMinor: -600,
			CompletedTrades:    3,
			DistinctPartners:   2,
		}
		d2, err := EvaluatePromoGrant(p, req2, b)
		if err != nil {
			t.Fatal(err)
		}
		if !d2.Allowed || d2.GrantedMinor != 100 || d2.BindingCap != CapBudget || b.Remaining() != 0 {
			t.Fatalf("unexpected second decision: %+v budget=%+v", d2, *b)
		}

		// Third request sees exhausted budget.
		d3, err := EvaluatePromoGrant(p, req2, b)
		if err != nil {
			t.Fatal(err)
		}
		if d3.Allowed || d3.Reason != PromoDeniedBudgetExhausted || d3.BindingCap != CapBudget {
			t.Fatalf("expected budget exhausted, got %+v", d3)
		}
	})

	t.Run("dry run previews without mutating budget", func(t *testing.T) {
		b := &Budget{Limit: 1000}
		req := PromoGrantRequest{
			MemberID:           "m-1",
			RequestedMinor:     400,
			MemberBalanceMinor: -600,
			CompletedTrades:    3,
			DistinctPartners:   2,
			DryRun:             true,
		}
		d, err := EvaluatePromoGrant(p, req, b)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed || d.Reserved || d.GrantedMinor != 400 || b.Committed != 0 || b.Spent != 0 || d.BudgetRemaining != 1000 {
			t.Fatalf("dry run mutated budget or wrong preview: %+v budget=%+v", d, *b)
		}
	})

	t.Run("non-debt-only allows positive balance with overflow check", func(t *testing.T) {
		pOpen := p
		pOpen.DebtRepaymentOnly = false
		b := &Budget{Limit: 1000}
		req := PromoGrantRequest{
			MemberID:           "m-1",
			RequestedMinor:     250,
			MemberBalanceMinor: 100,
			CompletedTrades:    2,
			DistinctPartners:   2,
		}
		d, err := EvaluatePromoGrant(pOpen, req, b)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed || d.GrantedMinor != 250 || d.MemberBalanceAfter != 350 {
			t.Fatalf("unexpected open grant decision: %+v", d)
		}

		// Overflow leaves budget untouched.
		b2 := &Budget{Limit: 1000}
		ov := PromoGrantRequest{
			MemberID:           "m-1",
			RequestedMinor:     10,
			MemberBalanceMinor: math.MaxInt64 - 5,
			CompletedTrades:    2,
			DistinctPartners:   2,
		}
		if _, err := EvaluatePromoGrant(pOpen, ov, b2); !errors.Is(err, ErrOverflow) {
			t.Fatalf("expected ErrOverflow, got %v", err)
		}
		if b2.Committed != 0 || b2.Spent != 0 {
			t.Fatalf("budget mutated on overflow: %+v", *b2)
		}
	})
}

func TestCommitAndRollbackPromoGrant(t *testing.T) {
	if err := CommitPromoGrant(nil, 10); !errors.Is(err, ErrBudgetState) {
		t.Fatalf("expected ErrBudgetState on nil commit, got %v", err)
	}
	if err := RollbackPromoGrant(nil, 10); !errors.Is(err, ErrBudgetState) {
		t.Fatalf("expected ErrBudgetState on nil rollback, got %v", err)
	}

	b := &Budget{Limit: 1000}
	p := fixturePromoPolicy()
	req := PromoGrantRequest{MemberID: "m-1", RequestedMinor: 300, MemberBalanceMinor: -500, CompletedTrades: 2, DistinctPartners: 2}
	d1, err := EvaluatePromoGrant(p, req, b)
	if err != nil || !d1.Reserved {
		t.Fatalf("reserve 1 failed: %+v %v", d1, err)
	}
	if err := CommitPromoGrant(b, d1.GrantedMinor); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	if b.Committed != 0 || b.Spent != 300 || b.Remaining() != 700 {
		t.Fatalf("unexpected budget after commit: %+v", *b)
	}

	d2, err := EvaluatePromoGrant(p, req, b)
	if err != nil || !d2.Reserved {
		t.Fatalf("reserve 2 failed: %+v %v", d2, err)
	}
	if err := RollbackPromoGrant(b, d2.GrantedMinor); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if b.Committed != 0 || b.Spent != 300 || b.Remaining() != 700 {
		t.Fatalf("unexpected budget after rollback: %+v", *b)
	}
}
