package econ

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

func fixtureCirculationPolicy() CirculationPolicy {
	return CirculationPolicy{
		Version:               "fixture-circ-v1",
		MinCohort:             10,
		HighUtilizationBP:     8000,
		CriticalUtilizationBP: 9500,
		TargetVelocityBP:      10000,
	}
}

func makeBalancedAccounts(n int) []AccountSnapshot {
	// First half +1000, second half -1000, system 0.
	out := make([]AccountSnapshot, 0, n+1)
	var sum int64
	for i := 0; i < n; i++ {
		bal := int64(1000)
		if i%2 == 1 {
			bal = -1000
		}
		sum += bal
		out = append(out, AccountSnapshot{
			ID:             fmt.Sprintf("m%02d", i+1),
			Balance:        bal,
			EffectiveLimit: 2000,
		})
	}
	out = append(out, AccountSnapshot{ID: "sys", Balance: -sum, IsSystem: true})
	return out
}

func TestCirculationPolicyValidation(t *testing.T) {
	base := fixtureCirculationPolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("fixture must be valid: %v", err)
	}
	cases := map[string]func(*CirculationPolicy){
		"empty version":         func(p *CirculationPolicy) { p.Version = "" },
		"zero min cohort":       func(p *CirculationPolicy) { p.MinCohort = 0 },
		"negative min cohort":   func(p *CirculationPolicy) { p.MinCohort = -1 },
		"zero high utilization": func(p *CirculationPolicy) { p.HighUtilizationBP = 0 },
		"high > BPScale":        func(p *CirculationPolicy) { p.HighUtilizationBP = BPScale + 1 },
		"critical equals high":  func(p *CirculationPolicy) { p.CriticalUtilizationBP = p.HighUtilizationBP },
		"critical below high":   func(p *CirculationPolicy) { p.CriticalUtilizationBP = p.HighUtilizationBP - 1 },
		"critical > BPScale":    func(p *CirculationPolicy) { p.CriticalUtilizationBP = BPScale + 1 },
		"zero target velocity":  func(p *CirculationPolicy) { p.TargetVelocityBP = 0 },
		"target velocity > max": func(p *CirculationPolicy) { p.TargetVelocityBP = MaxVelocityTargetBP + 1 },
	}
	for name, mutate := range cases {
		p := base
		mutate(&p)
		if err := p.Validate(); !errors.Is(err, ErrCirculationPolicy) {
			t.Errorf("%s: got %v, want ErrCirculationPolicy", name, err)
		}
	}
}

func TestComputeCirculationMetricsInputValidation(t *testing.T) {
	p := fixtureCirculationPolicy()
	accs := makeBalancedAccounts(10)
	okSum := WindowTradeSummary{CompletedTradeVolume: 1000, CompletedTradeCount: 2, ActiveTradingMembers: 4, EligibleMembers: 10, TwoWayTradingMembers: 2}

	if _, err := ComputeCirculationMetrics(p, []AccountSnapshot{{ID: "", Balance: 0}}, okSum); !errors.Is(err, ErrCirculationInput) {
		t.Fatalf("empty ID: got %v, want ErrCirculationInput", err)
	}
	dup := append(slices.Clone(accs), AccountSnapshot{ID: "m01", Balance: 0})
	if _, err := ComputeCirculationMetrics(p, dup, okSum); !errors.Is(err, ErrCirculationInput) {
		t.Fatalf("duplicate ID: got %v, want ErrCirculationInput", err)
	}
	negLim := slices.Clone(accs)
	negLim[0].EffectiveLimit = -1
	if _, err := ComputeCirculationMetrics(p, negLim, okSum); !errors.Is(err, ErrCirculationInput) {
		t.Fatalf("negative EffectiveLimit: got %v, want ErrCirculationInput", err)
	}
	negRes := slices.Clone(accs)
	negRes[0].ReservedOutgoing = -1
	if _, err := ComputeCirculationMetrics(p, negRes, okSum); !errors.Is(err, ErrCirculationInput) {
		t.Fatalf("negative ReservedOutgoing: got %v, want ErrCirculationInput", err)
	}

	badSums := map[string]WindowTradeSummary{
		"negative volume":        {CompletedTradeVolume: -1},
		"negative count":         {CompletedTradeCount: -1},
		"negative reversed":      {ReversedVolume: -1},
		"negative eligible":      {EligibleMembers: -1},
		"active > eligible":      {EligibleMembers: 10, ActiveTradingMembers: 11},
		"two-way > active":       {EligibleMembers: 10, ActiveTradingMembers: 3, TwoWayTradingMembers: 4},
		"volume with zero count": {CompletedTradeVolume: 100, CompletedTradeCount: 0, EligibleMembers: 10},
	}
	for name, s := range badSums {
		if _, err := ComputeCirculationMetrics(p, accs, s); !errors.Is(err, ErrCirculationInput) {
			t.Errorf("%s: got %v, want ErrCirculationInput", name, err)
		}
	}
}

func TestComputeCirculationMetricsZeroSumAndOverflow(t *testing.T) {
	p := fixtureCirculationPolicy()
	sum := WindowTradeSummary{CompletedTradeVolume: 5000, CompletedTradeCount: 5, ActiveTradingMembers: 5, EligibleMembers: 10, TwoWayTradingMembers: 2}

	// System balance absorbs signup grants so sum(all incl. system) == 0.
	accs := makeBalancedAccounts(10)
	accs[0].Balance += 500
	accs[len(accs)-1].Balance -= 500 // system account
	m, err := ComputeCirculationMetrics(p, accs, sum)
	if err != nil || !m.ZeroSumOK || m.SystemBalanceMinor != -500 {
		t.Fatalf("balanced with system grant: (%+v, %v)", m, err)
	}
	if m.TotalPositiveMinor+m.TotalNegativeMinor+m.SystemBalanceMinor != 0 {
		t.Fatal("conservation identity broken")
	}

	// Off by 1 minor unit -> ZeroSumOK false.
	accs[0].Balance++
	m, err = ComputeCirculationMetrics(p, accs, sum)
	if err != nil || m.ZeroSumOK {
		t.Fatalf("unbalanced must report ZeroSumOK=false: (%+v, %v)", m, err)
	}

	// Exact big.Int zero-sum even when int64 addition would overflow.
	p2 := CirculationPolicy{Version: "v1", MinCohort: 1, HighUtilizationBP: 8000, CriticalUtilizationBP: 9500, TargetVelocityBP: 10000}
	extreme := []AccountSnapshot{
		{ID: "m1", Balance: math.MaxInt64, EffectiveLimit: 0},
		{ID: "m2", Balance: math.MaxInt64, EffectiveLimit: 0},
		{ID: "m3", Balance: math.MinInt64, EffectiveLimit: 0},
		{ID: "sys", Balance: math.MinInt64 + 2, IsSystem: true},
	}
	// TotalPositiveMinor = 2 * MaxInt64 overflows int64 -> ErrOverflow.
	if _, err := ComputeCirculationMetrics(p2, extreme, WindowTradeSummary{EligibleMembers: 3}); !errors.Is(err, ErrOverflow) {
		t.Fatalf("expected ErrOverflow for TotalPositiveMinor overflow, got %v", err)
	}
}

func TestComputeCirculationMetricsExactValues(t *testing.T) {
	p := fixtureCirculationPolicy() // MinCohort=10, High=8000, Critical=9500
	// 10 members: 5 at +1000 (equal creditors), 5 at -1000 (equal debtors), cap=2000 each -> total cap 20000.
	accs := makeBalancedAccounts(10)
	sum := WindowTradeSummary{
		CompletedTradeVolume: 10000,
		CompletedTradeCount:  10,
		ReversedVolume:       500,
		ActiveTradingMembers: 8,
		EligibleMembers:      10,
		TwoWayTradingMembers: 4,
	}
	m, err := ComputeCirculationMetrics(p, accs, sum)
	if err != nil {
		t.Fatalf("ComputeCirculationMetrics: %v", err)
	}
	if m.Suppressed || !m.ZeroSumOK || !m.VelocityDefined {
		t.Fatalf("unexpected flags: %+v", m)
	}
	if m.TotalPositiveMinor != 5000 || m.TotalNegativeMinor != -5000 || m.SystemBalanceMinor != 0 {
		t.Fatalf("totals: %+v", m)
	}
	if m.TotalCreditCapacityMinor != 20000 || m.TotalDebtUtilizedMinor != 5000 || m.AggregateUtilizationBP != 2500 {
		t.Fatalf("utilization: %+v", m)
	}
	// Velocity = 10000 * 10000 / 5000 = 20000 bp (2.0x).
	if m.VelocityBP != 20000 {
		t.Fatalf("VelocityBP = %d, want 20000", m.VelocityBP)
	}
	if m.ParticipationRateBP != 8000 || m.TwoWayBalanceBP != 5000 {
		t.Fatalf("participation/two-way: %+v", m)
	}
	// Top decile = ceil(10/10) = 1 account: 1000 / 5000 = 2000 bp for both debt and credit.
	if m.TopDecileDebtShareBP != 2000 || m.TopDecileCreditShareBP != 2000 {
		t.Fatalf("top decile: %+v", m)
	}
	// 5 equal creditors -> HHI = 10000 / 5 = 2000.
	if m.ConcentrationHHI != 2000 {
		t.Fatalf("ConcentrationHHI = %d, want 2000", m.ConcentrationHHI)
	}
	if m.NearLimitCount != 0 || m.AtLimitCount != 0 || m.UtilizationStatus != "normal" {
		t.Fatalf("limits/status: %+v", m)
	}
}

func TestComputeCirculationMetricsVelocityUndefinedAndSuppression(t *testing.T) {
	p := fixtureCirculationPolicy() // MinCohort = 10

	// All zero balances -> VelocityDefined false, HHI 0.
	zeros := make([]AccountSnapshot, 0, 10)
	for i := 0; i < 10; i++ {
		zeros = append(zeros, AccountSnapshot{ID: fmt.Sprintf("z%d", i), Balance: 0, EffectiveLimit: 1000})
	}
	m, err := ComputeCirculationMetrics(p, zeros, WindowTradeSummary{EligibleMembers: 10})
	if err != nil {
		t.Fatalf("zeros: %v", err)
	}
	if m.VelocityDefined || m.VelocityBP != 0 || m.ConcentrationHHI != 0 || m.TopDecileCreditShareBP != 0 || !m.ZeroSumOK {
		t.Fatalf("zero balances: %+v", m)
	}

	// Below MinCohort by EligibleMembers -> Suppressed true, cohort metrics zeroed, ZeroSumOK still verified.
	accs := makeBalancedAccounts(10)
	sup, err := ComputeCirculationMetrics(p, accs, WindowTradeSummary{
		CompletedTradeVolume: 5000, CompletedTradeCount: 4, ActiveTradingMembers: 4, EligibleMembers: 9, TwoWayTradingMembers: 2,
	})
	if err != nil {
		t.Fatalf("suppressed: %v", err)
	}
	if !sup.Suppressed || !sup.ZeroSumOK || sup.VelocityDefined || sup.UtilizationStatus != "suppressed" {
		t.Fatalf("expected suppressed with ZeroSumOK: %+v", sup)
	}
	if sup.TotalPositiveMinor != 0 || sup.TotalNegativeMinor != 0 || sup.SystemBalanceMinor != 0 ||
		sup.TotalCreditCapacityMinor != 0 || sup.TotalDebtUtilizedMinor != 0 ||
		sup.AggregateUtilizationBP != 0 || sup.VelocityBP != 0 || sup.ParticipationRateBP != 0 ||
		sup.TwoWayBalanceBP != 0 || sup.TopDecileDebtShareBP != 0 || sup.TopDecileCreditShareBP != 0 ||
		sup.ConcentrationHHI != 0 || sup.NearLimitCount != 0 || sup.AtLimitCount != 0 {
		t.Fatalf("suppressed metrics leaked cohort data: %+v", sup)
	}

	// Also suppressed when len(non-system accounts) < MinCohort even if EligibleMembers >= MinCohort.
	small := makeBalancedAccounts(4)
	small[0].Balance += 7 // break conservation
	sup2, err := ComputeCirculationMetrics(p, small, WindowTradeSummary{EligibleMembers: 50})
	if err != nil || !sup2.Suppressed || sup2.ZeroSumOK {
		t.Fatalf("small account set must suppress and still catch broken conservation: (%+v, %v)", sup2, err)
	}
}

func TestComputeCirculationMetricsHHISingleAndEqual(t *testing.T) {
	p := fixtureCirculationPolicy()
	// 1 creditor holds +9000, 9 debtors hold -1000 each.
	accs := make([]AccountSnapshot, 0, 10)
	accs = append(accs, AccountSnapshot{ID: "c1", Balance: 9000, EffectiveLimit: 1000})
	for i := 0; i < 9; i++ {
		accs = append(accs, AccountSnapshot{ID: fmt.Sprintf("d%d", i), Balance: -1000, EffectiveLimit: 2000})
	}
	m, err := ComputeCirculationMetrics(p, accs, WindowTradeSummary{EligibleMembers: 10})
	if err != nil {
		t.Fatalf("single creditor: %v", err)
	}
	if m.ConcentrationHHI != BPScale || m.TopDecileCreditShareBP != BPScale {
		t.Fatalf("single creditor HHI/topDecile = %d/%d, want 10000/10000", m.ConcentrationHHI, m.TopDecileCreditShareBP)
	}

	// 10 equal creditors (+100 each) offset by system (-1000).
	eq := make([]AccountSnapshot, 0, 11)
	for i := 0; i < 10; i++ {
		eq = append(eq, AccountSnapshot{ID: fmt.Sprintf("e%d", i), Balance: 100, EffectiveLimit: 1000})
	}
	eq = append(eq, AccountSnapshot{ID: "sys", Balance: -1000, IsSystem: true})
	m2, err := ComputeCirculationMetrics(p, eq, WindowTradeSummary{EligibleMembers: 10})
	if err != nil {
		t.Fatalf("equal creditors: %v", err)
	}
	if m2.ConcentrationHHI != 1000 || m2.TopDecileCreditShareBP != 1000 {
		t.Fatalf("10 equal creditors HHI/topDecile = %d/%d, want 1000/1000", m2.ConcentrationHHI, m2.TopDecileCreditShareBP)
	}
}

func TestComputeCirculationMetricsReservedAndUtilizationAlerts(t *testing.T) {
	p := fixtureCirculationPolicy() // High=8000, Critical=9500
	accs := []AccountSnapshot{
		{ID: "m1", Balance: -800, EffectiveLimit: 1000},                        // exactly 80% -> near
		{ID: "m2", Balance: -799, EffectiveLimit: 1000},                        // 79.9% -> normal
		{ID: "m3", Balance: -600, EffectiveLimit: 1000, ReservedOutgoing: 250}, // exposure 850 -> near
		{ID: "m4", Balance: 100, EffectiveLimit: 1000, ReservedOutgoing: 1100}, // exposure 1000 -> at
		{ID: "m5", Balance: 500, EffectiveLimit: 1000, ReservedOutgoing: 200},  // net +300 -> normal
		{ID: "m6", Balance: 0, EffectiveLimit: 0, ReservedOutgoing: 50},        // zero limit with reservation -> at
		{ID: "m7", Balance: 0, EffectiveLimit: 0},                              // zero limit, zero exposure -> normal
		{ID: "m8", Balance: 1000, EffectiveLimit: 1000},
		{ID: "m9", Balance: 1000, EffectiveLimit: 1000},
		{ID: "m10", Balance: -401, EffectiveLimit: 401}, // exactly 100% -> at
		{ID: "sys", Balance: 0, IsSystem: true},
	}
	m, err := ComputeCirculationMetrics(p, accs, WindowTradeSummary{EligibleMembers: 10})
	if err != nil {
		t.Fatalf("ComputeCirculationMetrics: %v", err)
	}
	if m.NearLimitCount != 2 || m.AtLimitCount != 3 {
		t.Fatalf("near/at = %d/%d, want 2/3", m.NearLimitCount, m.AtLimitCount)
	}
	// Order independence: reversing accounts yields identical output.
	rev := slices.Clone(accs)
	slices.Reverse(rev)
	mRev, err := ComputeCirculationMetrics(p, rev, WindowTradeSummary{EligibleMembers: 10})
	if err != nil || mRev != m {
		t.Fatalf("order dependence detected: %+v vs %+v (%v)", m, mRev, err)
	}

	// High and critical aggregate utilization statuses.
	hiAccs := make([]AccountSnapshot, 0, 11)
	for i := 0; i < 10; i++ {
		hiAccs = append(hiAccs, AccountSnapshot{ID: fmt.Sprintf("h%d", i), Balance: -850, EffectiveLimit: 1000})
	}
	hiAccs = append(hiAccs, AccountSnapshot{ID: "sys", Balance: 8500, IsSystem: true})
	mh, err := ComputeCirculationMetrics(p, hiAccs, WindowTradeSummary{EligibleMembers: 10})
	if err != nil || mh.UtilizationStatus != "high" {
		t.Fatalf("expected high utilization status: (%+v, %v)", mh, err)
	}
	for i := 0; i < 10; i++ {
		hiAccs[i].Balance = -960
	}
	hiAccs[10].Balance = 9600
	mc, err := ComputeCirculationMetrics(p, hiAccs, WindowTradeSummary{EligibleMembers: 10})
	if err != nil || mc.UtilizationStatus != "critical" {
		t.Fatalf("expected critical utilization status: (%+v, %v)", mc, err)
	}
}

func TestComputeCirculationMetricsZeroCapacityUtilization(t *testing.T) {
	p := fixtureCirculationPolicy() // MinCohort=10, High=8000, Critical=9500

	// totalCap == 0 && totalDebt > 0 -> AggregateUtilizationBP == BPScale, UtilizationStatus == "critical".
	debtAccs := make([]AccountSnapshot, 0, 11)
	for i := 0; i < 10; i++ {
		bal := int64(1000)
		if i%2 == 1 {
			bal = -1000
		}
		debtAccs = append(debtAccs, AccountSnapshot{
			ID:             fmt.Sprintf("zc%02d", i+1),
			Balance:        bal,
			EffectiveLimit: 0,
		})
	}
	debtAccs = append(debtAccs, AccountSnapshot{ID: "sys", Balance: 0, IsSystem: true})

	mDebt, err := ComputeCirculationMetrics(p, debtAccs, WindowTradeSummary{EligibleMembers: 10})
	if err != nil {
		t.Fatalf("zero capacity with debt: %v", err)
	}
	if !mDebt.ZeroSumOK || mDebt.TotalCreditCapacityMinor != 0 || mDebt.TotalDebtUtilizedMinor != 5000 {
		t.Fatalf("zero capacity with debt totals: %+v", mDebt)
	}
	if mDebt.AggregateUtilizationBP != BPScale || mDebt.UtilizationStatus != "critical" {
		t.Fatalf("zero capacity with debt utilization = %d / %q, want %d / %q",
			mDebt.AggregateUtilizationBP, mDebt.UtilizationStatus, BPScale, "critical")
	}
	if mDebt.AtLimitCount != 5 {
		t.Fatalf("zero capacity with debt AtLimitCount = %d, want 5", mDebt.AtLimitCount)
	}

	// Boundary policy where CriticalUtilizationBP == BPScale must still report "critical".
	pMaxCrit := p
	pMaxCrit.CriticalUtilizationBP = BPScale
	mDebtMax, err := ComputeCirculationMetrics(pMaxCrit, debtAccs, WindowTradeSummary{EligibleMembers: 10})
	if err != nil {
		t.Fatalf("zero capacity with debt (max critical threshold): %v", err)
	}
	if mDebtMax.AggregateUtilizationBP != BPScale || mDebtMax.UtilizationStatus != "critical" {
		t.Fatalf("max critical threshold utilization = %d / %q, want %d / %q",
			mDebtMax.AggregateUtilizationBP, mDebtMax.UtilizationStatus, BPScale, "critical")
	}

	// totalCap == 0 && totalDebt == 0 -> AggregateUtilizationBP == 0, UtilizationStatus == "normal".
	zeroAccs := make([]AccountSnapshot, 0, 11)
	for i := 0; i < 10; i++ {
		zeroAccs = append(zeroAccs, AccountSnapshot{
			ID:             fmt.Sprintf("zn%02d", i+1),
			Balance:        0,
			EffectiveLimit: 0,
		})
	}
	zeroAccs = append(zeroAccs, AccountSnapshot{ID: "sys", Balance: 0, IsSystem: true})

	mZero, err := ComputeCirculationMetrics(p, zeroAccs, WindowTradeSummary{EligibleMembers: 10})
	if err != nil {
		t.Fatalf("zero capacity without debt: %v", err)
	}
	if !mZero.ZeroSumOK || mZero.TotalCreditCapacityMinor != 0 || mZero.TotalDebtUtilizedMinor != 0 {
		t.Fatalf("zero capacity without debt totals: %+v", mZero)
	}
	if mZero.AggregateUtilizationBP != 0 || mZero.UtilizationStatus != "normal" {
		t.Fatalf("zero capacity without debt utilization = %d / %q, want 0 / %q",
			mZero.AggregateUtilizationBP, mZero.UtilizationStatus, "normal")
	}
	if mZero.AtLimitCount != 0 || mZero.NearLimitCount != 0 {
		t.Fatalf("zero capacity without debt limit counts = %d/%d, want 0/0", mZero.AtLimitCount, mZero.NearLimitCount)
	}
}

func TestComputeCirculationMetricsSeededProperties(t *testing.T) {
	const seed1, seed2 uint64 = 0xC1AC_0001, 0xC1AC_0002
	t.Logf("using deterministic seeds %#x %#x", seed1, seed2)
	rng := rand.New(rand.NewPCG(seed1, seed2))

	p := fixtureCirculationPolicy()
	for iter := 0; iter < 200; iter++ {
		n := 10 + rng.IntN(40)
		accs := make([]AccountSnapshot, 0, n+1)
		var sum int64
		for i := 0; i < n; i++ {
			bal := rng.Int64N(20001) - 10000
			sum += bal
			accs = append(accs, AccountSnapshot{
				ID:               fmt.Sprintf("m%03d", i),
				Balance:          bal,
				EffectiveLimit:   rng.Int64N(15000),
				ReservedOutgoing: rng.Int64N(3000),
			})
		}
		accs = append(accs, AccountSnapshot{ID: "sys", Balance: -sum, IsSystem: true})
		active := int64(rng.IntN(n + 1))
		twoWay := int64(0)
		if active > 0 {
			twoWay = rng.Int64N(active + 1)
		}
		count := int64(rng.IntN(50))
		vol := int64(0)
		if count > 0 {
			vol = rng.Int64N(500000)
		}
		s := WindowTradeSummary{
			CompletedTradeVolume: vol,
			CompletedTradeCount:  count,
			ActiveTradingMembers: active,
			EligibleMembers:      int64(n),
			TwoWayTradingMembers: twoWay,
		}
		m, err := ComputeCirculationMetrics(p, accs, s)
		if err != nil {
			t.Fatalf("iter %d: %v", iter, err)
		}
		if !m.ZeroSumOK || m.TotalPositiveMinor+m.TotalNegativeMinor+m.SystemBalanceMinor != 0 {
			t.Fatalf("iter %d conservation broken: %+v", iter, m)
		}
		if m.TotalDebtUtilizedMinor != -m.TotalNegativeMinor {
			t.Fatalf("iter %d debt magnitude mismatch: %+v", iter, m)
		}
		if m.ConcentrationHHI < 0 || m.ConcentrationHHI > BPScale {
			t.Fatalf("iter %d HHI out of bounds: %d", iter, m.ConcentrationHHI)
		}
		if m.TopDecileDebtShareBP < 0 || m.TopDecileDebtShareBP > BPScale || m.TopDecileCreditShareBP < 0 || m.TopDecileCreditShareBP > BPScale {
			t.Fatalf("iter %d top decile out of bounds: %+v", iter, m)
		}
		if m.ParticipationRateBP < 0 || m.ParticipationRateBP > BPScale || m.TwoWayBalanceBP < 0 || m.TwoWayBalanceBP > BPScale {
			t.Fatalf("iter %d rates out of bounds: %+v", iter, m)
		}
		if m.NearLimitCount+m.AtLimitCount > int64(n) {
			t.Fatalf("iter %d limit counts exceed accounts: %+v", iter, m)
		}
	}
}
