package econ

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
)

func fixtureProbationPolicy() ProbationPolicy {
	return ProbationPolicy{
		Version:                          "fixture-credit-v1",
		ReferenceTradeMinor:              10000,
		InitialAllowanceNum:              1,
		InitialAllowanceDen:              2,
		ProbationDays:                    30,
		GraduatedLimitMinor:              20000,
		MinCompletedTradesForGraduation:  5,
		MinDistinctPartnersForGraduation: 3,
		MaxMemberLimitMinor:              50000,
		OptionalGuaranteesEnabled:        false,
		MaxGuaranteeMultiplierBP:         5000,
		MaxGuarantorExposureBP:           2500,
	}
}

func fixtureTrustSchedule() TrustLimitSchedule {
	return TrustLimitSchedule{
		Enabled:         true,
		Version:         "fixture-sched-v1",
		MinLimitMinor:   10000,
		BaselineScoreBP: 5000,
		MaxUpliftBP:     10000,
		MaxReductionBP:  5000,
	}
}

func TestOwner20261216ProbationPolicy(t *testing.T) {
	p := Owner20261216ProbationPolicy("owner-2026-12-16", 10001, 20000)
	if p.Version != "owner-2026-12-16" {
		t.Fatalf("Version = %q, want owner-2026-12-16", p.Version)
	}
	if p.InitialAllowanceNum != 1 || p.InitialAllowanceDen != 2 {
		t.Fatalf("ratio = %d/%d, want 1/2", p.InitialAllowanceNum, p.InitialAllowanceDen)
	}
	if p.ProbationDays != 30 {
		t.Fatalf("ProbationDays = %d, want 30", p.ProbationDays)
	}
	if p.OptionalGuaranteesEnabled {
		t.Fatal("OptionalGuaranteesEnabled must be false by default")
	}
	// MaxMemberLimitMinor is intentionally unset and must be supplied explicitly.
	if err := p.Validate(); !errors.Is(err, ErrCreditPolicy) {
		t.Fatalf("expected ErrCreditPolicy before MaxMemberLimitMinor is set, got %v", err)
	}
	p.MaxMemberLimitMinor = 25000
	if err := p.Validate(); err != nil {
		t.Fatalf("expected valid after setting MaxMemberLimitMinor, got %v", err)
	}
	allow, err := p.InitialAllowanceMinor()
	if err != nil {
		t.Fatalf("InitialAllowanceMinor: %v", err)
	}
	// 10001 * 1 / 2 truncated toward zero = 5000.
	if allow != 5000 {
		t.Fatalf("InitialAllowanceMinor = %d, want 5000", allow)
	}
}

func TestProbationPolicyValidation(t *testing.T) {
	base := fixtureProbationPolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("fixture must be valid: %v", err)
	}
	cases := map[string]func(*ProbationPolicy){
		"empty version":              func(p *ProbationPolicy) { p.Version = "" },
		"zero reference trade":       func(p *ProbationPolicy) { p.ReferenceTradeMinor = 0 },
		"negative reference trade":   func(p *ProbationPolicy) { p.ReferenceTradeMinor = -1 },
		"reference trade above max":  func(p *ProbationPolicy) { p.ReferenceTradeMinor = MaxCreditPolicyAmount + 1 },
		"zero allowance den":         func(p *ProbationPolicy) { p.InitialAllowanceDen = 0 },
		"allowance den above bound":  func(p *ProbationPolicy) { p.InitialAllowanceDen = MaxPolicyValue + 1 },
		"negative allowance num":     func(p *ProbationPolicy) { p.InitialAllowanceNum = -1 },
		"allowance num above bound":  func(p *ProbationPolicy) { p.InitialAllowanceNum = MaxPolicyValue + 1 },
		"negative probation days":    func(p *ProbationPolicy) { p.ProbationDays = -1 },
		"probation days above bound": func(p *ProbationPolicy) { p.ProbationDays = MaxProbationDays + 1 },
		"negative min trades":        func(p *ProbationPolicy) { p.MinCompletedTradesForGraduation = -1 },
		"min trades above bound":     func(p *ProbationPolicy) { p.MinCompletedTradesForGraduation = MaxGraduationCount + 1 },
		"negative min partners":      func(p *ProbationPolicy) { p.MinDistinctPartnersForGraduation = -1 },
		"min partners above trades":  func(p *ProbationPolicy) { p.MinDistinctPartnersForGraduation = p.MinCompletedTradesForGraduation + 1 },
		"negative graduated limit":   func(p *ProbationPolicy) { p.GraduatedLimitMinor = -1 },
		"graduated below initial":    func(p *ProbationPolicy) { p.GraduatedLimitMinor = 4999 },
		"graduated above max":        func(p *ProbationPolicy) { p.GraduatedLimitMinor = p.MaxMemberLimitMinor + 1 },
		"max limit above bound":      func(p *ProbationPolicy) { p.MaxMemberLimitMinor = MaxCreditPolicyAmount + 1 },
		"negative mult cap":          func(p *ProbationPolicy) { p.MaxGuaranteeMultiplierBP = -1 },
		"mult cap above hard cap":    func(p *ProbationPolicy) { p.MaxGuaranteeMultiplierBP = MaxGuaranteeMultiplierCapBP + 1 },
		"negative exposure cap":      func(p *ProbationPolicy) { p.MaxGuarantorExposureBP = -1 },
		"exposure cap above BPScale": func(p *ProbationPolicy) { p.MaxGuarantorExposureBP = BPScale + 1 },
		"guarantees on zero mult": func(p *ProbationPolicy) {
			p.OptionalGuaranteesEnabled = true
			p.MaxGuaranteeMultiplierBP = 0
		},
		"guarantees on zero exposure": func(p *ProbationPolicy) {
			p.OptionalGuaranteesEnabled = true
			p.MaxGuarantorExposureBP = 0
		},
	}
	for name, mutate := range cases {
		p := base
		mutate(&p)
		err := p.Validate()
		if !errors.Is(err, ErrCreditPolicy) {
			t.Errorf("%s: got %v, want ErrCreditPolicy", name, err)
		}
	}

	// Zero-limit mutual credit network is valid when initial allowance truncates to 0.
	zeroNet := ProbationPolicy{
		Version:             "zero-net",
		ReferenceTradeMinor: 1,
		InitialAllowanceNum: 1,
		InitialAllowanceDen: 2,
		ProbationDays:       30,
		GraduatedLimitMinor: 0,
		MaxMemberLimitMinor: 0,
	}
	if err := zeroNet.Validate(); err != nil {
		t.Fatalf("zero-limit network should be valid: %v", err)
	}
	// Large reference trade near MaxCreditPolicyAmount must not overflow.
	huge := ProbationPolicy{
		Version:             "huge",
		ReferenceTradeMinor: MaxCreditPolicyAmount,
		InitialAllowanceNum: 1,
		InitialAllowanceDen: 2,
		ProbationDays:       30,
		GraduatedLimitMinor: MaxCreditPolicyAmount,
		MaxMemberLimitMinor: MaxCreditPolicyAmount,
	}
	if allow, err := huge.InitialAllowanceMinor(); err != nil || allow != MaxCreditPolicyAmount/2 {
		t.Fatalf("huge InitialAllowanceMinor = (%d, %v), want (%d, nil)", allow, err, MaxCreditPolicyAmount/2)
	}
}

func TestTrustLimitScheduleValidation(t *testing.T) {
	p := fixtureProbationPolicy()
	sched := fixtureTrustSchedule()
	if err := sched.Validate(p); err != nil {
		t.Fatalf("fixture schedule must be valid: %v", err)
	}
	if err := (TrustLimitSchedule{}).Validate(p); err != nil {
		t.Fatalf("zero disabled schedule must be valid: %v", err)
	}
	cases := map[string]func(*TrustLimitSchedule){
		"enabled empty version":      func(s *TrustLimitSchedule) { s.Version = "" },
		"min below zero":             func(s *TrustLimitSchedule) { s.MinLimitMinor = -1 },
		"min above graduated":        func(s *TrustLimitSchedule) { s.MinLimitMinor = p.GraduatedLimitMinor + 1 },
		"baseline below zero":        func(s *TrustLimitSchedule) { s.BaselineScoreBP = -1 },
		"baseline above BPScale":     func(s *TrustLimitSchedule) { s.BaselineScoreBP = BPScale + 1 },
		"uplift below zero":          func(s *TrustLimitSchedule) { s.MaxUpliftBP = -1 },
		"uplift above cap":           func(s *TrustLimitSchedule) { s.MaxUpliftBP = MaxGuaranteeMultiplierCapBP + 1 },
		"reduction below zero":       func(s *TrustLimitSchedule) { s.MaxReductionBP = -1 },
		"reduction above BPScale":    func(s *TrustLimitSchedule) { s.MaxReductionBP = BPScale + 1 },
		"disabled with negative min": func(s *TrustLimitSchedule) { s.Enabled = false; s.MinLimitMinor = -5 },
	}
	for name, mutate := range cases {
		s := sched
		mutate(&s)
		if err := s.Validate(p); !errors.Is(err, ErrCreditPolicy) {
			t.Errorf("%s: got %v, want ErrCreditPolicy", name, err)
		}
	}
}

func TestComputeMemberLimitProbationAndGraduation(t *testing.T) {
	p := fixtureProbationPolicy()
	sched := TrustLimitSchedule{Enabled: false}

	tests := []struct {
		name      string
		in        MemberLimitInput
		wantLimit int64
		wantProb  bool
	}{
		{"day 0", MemberLimitInput{DaysSinceJoin: 0, CompletedTrades: 10, DistinctPartners: 5}, 5000, true},
		{"day 29 with trades", MemberLimitInput{DaysSinceJoin: 29, CompletedTrades: 10, DistinctPartners: 5}, 5000, true},
		{"day 30 short on trades", MemberLimitInput{DaysSinceJoin: 30, CompletedTrades: 4, DistinctPartners: 4}, 5000, true},
		{"day 30 short on partners", MemberLimitInput{DaysSinceJoin: 30, CompletedTrades: 5, DistinctPartners: 2}, 5000, true},
		{"day 30 exact graduation", MemberLimitInput{DaysSinceJoin: 30, CompletedTrades: 5, DistinctPartners: 3}, 20000, false},
		{"day 90 well graduated", MemberLimitInput{DaysSinceJoin: 90, CompletedTrades: 20, DistinctPartners: 10}, 20000, false},
	}
	for _, tc := range tests {
		d, err := ComputeMemberLimit(p, sched, tc.in)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if d.EffectiveLimitMinor != tc.wantLimit || d.Probationary != tc.wantProb {
			t.Errorf("%s: got (limit=%d, prob=%v), want (%d, %v)",
				tc.name, d.EffectiveLimitMinor, d.Probationary, tc.wantLimit, tc.wantProb)
		}
	}

	// Time-only probation (0 required trades/partners) graduates exactly on day 30.
	timeOnly := p
	timeOnly.MinCompletedTradesForGraduation = 0
	timeOnly.MinDistinctPartnersForGraduation = 0
	if d, err := ComputeMemberLimit(timeOnly, sched, MemberLimitInput{DaysSinceJoin: 30}); err != nil || d.Probationary || d.EffectiveLimitMinor != 20000 {
		t.Fatalf("time-only day 30 = (%+v, %v), want graduated 20000", d, err)
	}
}

func TestComputeMemberLimitTrustScalingAndPrivacyParity(t *testing.T) {
	p := fixtureProbationPolicy()
	sched := fixtureTrustSchedule()
	// MaxMemberLimitMinor=50000, Graduated=20000, MaxUpliftBP=10000 (+100% -> 40000), MaxReductionBP=5000 (-50% -> 10000).

	base := MemberLimitInput{DaysSinceJoin: 60, CompletedTrades: 10, DistinctPartners: 5}

	// No evidence: ZERO penalty even when TrustScoreBP is 0.
	noEv := base
	noEv.TrustHasEvidence = false
	noEv.TrustScoreBP = 0
	d, err := ComputeMemberLimit(p, sched, noEv)
	if err != nil || d.EffectiveLimitMinor != 20000 || d.TrustAdjustmentMinor != 0 {
		t.Fatalf("no evidence: got (%+v, %v), want limit 20000 and adj 0", d, err)
	}

	// Baseline score: zero adjustment.
	atBase := base
	atBase.TrustHasEvidence = true
	atBase.TrustScoreBP = 5000
	d, err = ComputeMemberLimit(p, sched, atBase)
	if err != nil || d.EffectiveLimitMinor != 20000 || d.TrustAdjustmentMinor != 0 {
		t.Fatalf("at baseline: got (%+v, %v), want 20000/0", d, err)
	}

	// Max score: +100% = +20000 -> 40000.
	atMax := base
	atMax.TrustHasEvidence = true
	atMax.TrustScoreBP = 10000
	d, err = ComputeMemberLimit(p, sched, atMax)
	if err != nil || d.EffectiveLimitMinor != 40000 || d.TrustAdjustmentMinor != 20000 || d.CappedByHardMax {
		t.Fatalf("at max: got (%+v, %v), want 40000/+20000 uncapped", d, err)
	}

	// Zero score with evidence: -50% = -10000 -> 10000.
	atZero := base
	atZero.TrustHasEvidence = true
	atZero.TrustScoreBP = 0
	d, err = ComputeMemberLimit(p, sched, atZero)
	if err != nil || d.EffectiveLimitMinor != 10000 || d.TrustAdjustmentMinor != -10000 {
		t.Fatalf("at zero: got (%+v, %v), want 10000/-10000", d, err)
	}

	// Hard max cap clamps trust uplift cleanly.
	tight := p
	tight.MaxMemberLimitMinor = 30000
	d, err = ComputeMemberLimit(tight, sched, atMax)
	if err != nil || d.EffectiveLimitMinor != 30000 || d.TrustAdjustmentMinor != 10000 || !d.CappedByHardMax {
		t.Fatalf("hard-max clamp: got (%+v, %v), want 30000/+10000 capped", d, err)
	}

	// Monotonicity across 0..10000 in steps of 100.
	prevLimit := int64(-1)
	for score := int64(0); score <= BPScale; score += 100 {
		in := base
		in.TrustHasEvidence = true
		in.TrustScoreBP = score
		cur, err := ComputeMemberLimit(p, sched, in)
		if err != nil {
			t.Fatalf("score %d: %v", score, err)
		}
		if cur.EffectiveLimitMinor < prevLimit {
			t.Fatalf("non-monotonic at score %d: %d < %d", score, cur.EffectiveLimitMinor, prevLimit)
		}
		if cur.EffectiveLimitMinor < sched.MinLimitMinor || cur.EffectiveLimitMinor > p.MaxMemberLimitMinor {
			t.Fatalf("score %d out of bounds: %d", score, cur.EffectiveLimitMinor)
		}
		if cur.EffectiveLimitMinor != p.GraduatedLimitMinor+cur.TrustAdjustmentMinor {
			t.Fatalf("score %d identity broken: %d != %d + %d", score, cur.EffectiveLimitMinor, p.GraduatedLimitMinor, cur.TrustAdjustmentMinor)
		}
		prevLimit = cur.EffectiveLimitMinor
	}
}

func TestValidateGuaranteePledgeConservation(t *testing.T) {
	disabled := fixtureProbationPolicy()
	if res, err := ValidateGuaranteePledge(10000, 0, 500, disabled); !errors.Is(err, ErrGuarantee) || res.Allowed {
		t.Fatalf("disabled guarantees must refuse: (%+v, %v)", res, err)
	}

	p := disabled
	p.OptionalGuaranteesEnabled = true
	p.MaxGuarantorExposureBP = 2500 // 25% of 10000 = 2500 max pledge

	res, err := ValidateGuaranteePledge(10000, 0, 1000, p)
	if err != nil || !res.Allowed {
		t.Fatalf("expected allowed: (%+v, %v)", res, err)
	}
	if res.MaxExposureMinor != 2500 || res.TotalPledgedAfterMinor != 1000 || res.RemainingBackingMinor != 1500 || res.GuarantorNetCapacityMinor != 9000 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.TotalPledgedAfterMinor+res.GuarantorNetCapacityMinor != 10000 {
		t.Fatal("guarantee backing conservation violated")
	}

	// Exact boundary allowed.
	res2, err := ValidateGuaranteePledge(10000, 1000, 1500, p)
	if err != nil || !res2.Allowed || res2.RemainingBackingMinor != 0 || res2.GuarantorNetCapacityMinor != 7500 {
		t.Fatalf("boundary pledge: (%+v, %v)", res2, err)
	}

	// One minor unit past exposure cap refused.
	res3, err := ValidateGuaranteePledge(10000, 1000, 1501, p)
	if !errors.Is(err, ErrGuarantee) || res3.Allowed || res3.TotalPledgedAfterMinor != 1000 || res3.GuarantorNetCapacityMinor != 9000 {
		t.Fatalf("over-exposure pledge must refuse without mutating net capacity: (%+v, %v)", res3, err)
	}

	// Invalid inputs.
	if _, err := ValidateGuaranteePledge(10000, 0, 0, p); !errors.Is(err, ErrInput) {
		t.Fatalf("zero pledge: got %v, want ErrInput", err)
	}
	if _, err := ValidateGuaranteePledge(-1, 0, 10, p); !errors.Is(err, ErrInput) {
		t.Fatalf("negative capacity: got %v, want ErrInput", err)
	}
	if _, err := ValidateGuaranteePledge(1000, 1001, 10, p); !errors.Is(err, ErrGuarantee) {
		t.Fatalf("existing exceeds capacity: got %v, want ErrGuarantee", err)
	}
	if _, err := ValidateGuaranteePledge(math.MaxInt64, math.MaxInt64-5, 10, p); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow check: got %v, want ErrOverflow", err)
	}
}

func TestComputeMemberLimitGuaranteesDisabledAndEnabled(t *testing.T) {
	p := fixtureProbationPolicy()
	sched := TrustLimitSchedule{Enabled: false}
	in := MemberLimitInput{DaysSinceJoin: 60, CompletedTrades: 10, DistinctPartners: 5, GuaranteeBackingMinor: 15000}

	// Disabled: guarantee backing strictly ignored.
	d, err := ComputeMemberLimit(p, sched, in)
	if err != nil || d.EffectiveLimitMinor != 20000 || d.GuaranteeAppliedMinor != 0 {
		t.Fatalf("disabled guarantee applied: (%+v, %v)", d, err)
	}

	// Enabled: MaxGuaranteeMultiplierBP=5000 (+50% of 20000 = 10000 max uplift).
	p.OptionalGuaranteesEnabled = true
	d, err = ComputeMemberLimit(p, sched, in)
	if err != nil || d.EffectiveLimitMinor != 30000 || d.GuaranteeAppliedMinor != 10000 || d.CappedByHardMax {
		t.Fatalf("enabled guarantee: (%+v, %v), want 30000/10000", d, err)
	}

	// Hard max cap binds guarantee uplift.
	p.MaxMemberLimitMinor = 25000
	d, err = ComputeMemberLimit(p, sched, in)
	if err != nil || d.EffectiveLimitMinor != 25000 || d.GuaranteeAppliedMinor != 5000 || !d.CappedByHardMax {
		t.Fatalf("hard-max guarantee clamp: (%+v, %v), want 25000/5000 capped", d, err)
	}
}

func TestComputeMemberLimitRestrictionsAndOverrides(t *testing.T) {
	p := fixtureProbationPolicy()
	p.OptionalGuaranteesEnabled = true
	sched := fixtureTrustSchedule()
	hi := int64(45000)

	// DefaultFlagged never expands even with override, trust, and guarantees.
	df := MemberLimitInput{
		DaysSinceJoin: 60, CompletedTrades: 10, DistinctPartners: 5,
		DefaultFlagged: true, TrustHasEvidence: true, TrustScoreBP: 10000,
		GuaranteeBackingMinor: 10000, AdminOverrideMinor: &hi,
	}
	d, err := ComputeMemberLimit(p, sched, df)
	if err != nil || d.EffectiveLimitMinor != 0 || !d.BlockedByDefaultFlag || d.GuaranteeAppliedMinor != 0 || d.TrustAdjustmentMinor != 0 {
		t.Fatalf("default-flagged: (%+v, %v)", d, err)
	}

	// Suspended never expands.
	sus := df
	sus.DefaultFlagged = false
	sus.Suspended = true
	d, err = ComputeMemberLimit(p, sched, sus)
	if err != nil || d.EffectiveLimitMinor != 0 || d.BlockedByDefaultFlag {
		t.Fatalf("suspended: (%+v, %v)", d, err)
	}

	// Admin override on active member respects hard max cap.
	over := int64(80000)
	ovIn := MemberLimitInput{DaysSinceJoin: 60, CompletedTrades: 10, DistinctPartners: 5, AdminOverrideMinor: &over}
	d, err = ComputeMemberLimit(p, sched, ovIn)
	if err != nil || d.EffectiveLimitMinor != 50000 || !d.CappedByHardMax || d.TrustAdjustmentMinor != 0 {
		t.Fatalf("admin override capped: (%+v, %v)", d, err)
	}

	neg := int64(-1)
	if _, err := ComputeMemberLimit(p, sched, MemberLimitInput{AdminOverrideMinor: &neg}); !errors.Is(err, ErrInput) {
		t.Fatalf("negative override: got %v, want ErrInput", err)
	}
}

func TestComputeMemberLimitInvalidInputs(t *testing.T) {
	p := fixtureProbationPolicy()
	sched := fixtureTrustSchedule()
	cases := map[string]MemberLimitInput{
		"negative days":           {DaysSinceJoin: -1},
		"negative trades":         {CompletedTrades: -1},
		"negative partners":       {DistinctPartners: -1},
		"partners exceed trades":  {CompletedTrades: 2, DistinctPartners: 3},
		"negative guarantee":      {GuaranteeBackingMinor: -1},
		"trust score negative":    {TrustScoreBP: -1},
		"trust score above 10000": {TrustScoreBP: BPScale + 1},
	}
	for name, in := range cases {
		if _, err := ComputeMemberLimit(p, sched, in); !errors.Is(err, ErrInput) {
			t.Errorf("%s: got %v, want ErrInput", name, err)
		}
	}
}

func TestEvaluateMembershipGrant(t *testing.T) {
	b := Budget{Limit: 10000, Committed: 2000, Spent: 3000} // remaining 5000

	// Approved grant.
	d, err := EvaluateMembershipGrant(1000, 2000, 5000, b)
	if err != nil || !d.Approved || d.AmountMinor != 1000 || d.SystemDebitMinor != -1000 || d.MemberCreditMinor != 1000 || !d.ZeroSumOK || d.BudgetRemainingAfter != 4000 {
		t.Fatalf("approved grant: (%+v, %v)", d, err)
	}
	// Budget is not mutated.
	if b.Committed != 2000 || b.Spent != 3000 {
		t.Fatal("EvaluateMembershipGrant must be pure and not mutate budget")
	}

	// Zero grant = disabled.
	d, err = EvaluateMembershipGrant(0, 2000, 5000, b)
	if err != nil || d.Approved || d.BindingCap != "disabled" || !d.ZeroSumOK || d.BudgetRemainingAfter != 5000 {
		t.Fatalf("disabled grant: (%+v, %v)", d, err)
	}

	// Network cap.
	d, err = EvaluateMembershipGrant(2500, 2000, 5000, b)
	if err != nil || d.Approved || d.BindingCap != "network-cap" || d.SystemDebitMinor != 0 || d.MemberCreditMinor != 0 || !d.ZeroSumOK {
		t.Fatalf("network cap: (%+v, %v)", d, err)
	}

	// Platform cap.
	d, err = EvaluateMembershipGrant(3000, 4000, 2500, b)
	if err != nil || d.Approved || d.BindingCap != "platform-cap" {
		t.Fatalf("platform cap: (%+v, %v)", d, err)
	}

	// Budget exhausted.
	d, err = EvaluateMembershipGrant(5001, 10000, 10000, b)
	if err != nil || d.Approved || d.BindingCap != "budget-exhausted" {
		t.Fatalf("budget exhausted: (%+v, %v)", d, err)
	}

	// Invalid budget.
	badBudget := Budget{Limit: 100, Committed: 60, Spent: 50}
	if _, err := EvaluateMembershipGrant(10, 100, 100, badBudget); !errors.Is(err, ErrGrantPolicy) || !errors.Is(err, ErrBudgetState) {
		t.Fatalf("invalid budget: got %v, want ErrGrantPolicy/ErrBudgetState", err)
	}

	// Negative / oversized input.
	if _, err := EvaluateMembershipGrant(-1, 100, 100, b); !errors.Is(err, ErrInput) {
		t.Fatalf("negative grant: got %v, want ErrInput", err)
	}
	if _, err := EvaluateMembershipGrant(MaxCreditPolicyAmount+1, MaxCreditPolicyAmount, MaxCreditPolicyAmount, b); !errors.Is(err, ErrInput) {
		t.Fatalf("oversized grant: got %v, want ErrInput", err)
	}
}

func TestCreditPolicySeededInvariants(t *testing.T) {
	const seed1, seed2 uint64 = 0x5EED_A001, 0x5EED_A002
	t.Logf("using deterministic seeds %#x %#x", seed1, seed2)
	rng := rand.New(rand.NewPCG(seed1, seed2))

	p := fixtureProbationPolicy()
	p.OptionalGuaranteesEnabled = true
	sched := fixtureTrustSchedule()

	for i := 0; i < 200; i++ {
		capAmt := rng.Int64N(100000) + 1
		existing := rng.Int64N(capAmt + 1)
		pledge := rng.Int64N(capAmt) + 1
		res, err := ValidateGuaranteePledge(capAmt, existing, pledge, p)
		if err == nil {
			if !res.Allowed || res.TotalPledgedAfterMinor+res.GuarantorNetCapacityMinor != capAmt || res.TotalPledgedAfterMinor > res.MaxExposureMinor {
				t.Fatalf("iter %d pledge invariant failed: %+v (cap=%d)", i, res, capAmt)
			}
		}

		trades := rng.IntN(50)
		partners := 0
		if trades > 0 {
			partners = rng.IntN(trades + 1)
		}
		in := MemberLimitInput{
			DaysSinceJoin:         rng.IntN(120),
			CompletedTrades:       trades,
			DistinctPartners:      partners,
			DefaultFlagged:        rng.IntN(10) == 0,
			Suspended:             rng.IntN(10) == 0,
			TrustScoreBP:          rng.Int64N(BPScale + 1),
			TrustHasEvidence:      rng.IntN(2) == 0,
			GuaranteeBackingMinor: rng.Int64N(40000),
		}
		d1, err := ComputeMemberLimit(p, sched, in)
		if err != nil {
			t.Fatalf("iter %d ComputeMemberLimit: %v", i, err)
		}
		d2, _ := ComputeMemberLimit(p, sched, in)
		if d1 != d2 {
			t.Fatalf("iter %d non-deterministic: %+v vs %+v", i, d1, d2)
		}
		if d1.EffectiveLimitMinor < 0 || d1.EffectiveLimitMinor > p.MaxMemberLimitMinor {
			t.Fatalf("iter %d limit out of bounds: %d", i, d1.EffectiveLimitMinor)
		}
		if (in.DefaultFlagged || in.Suspended) && d1.EffectiveLimitMinor != 0 {
			t.Fatalf("iter %d restricted member got non-zero limit: %+v", i, d1)
		}
	}
}
