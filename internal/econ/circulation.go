package econ

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
)

// MaxVelocityTargetBP bounds TargetVelocityBP (100x, matching MaxObservedBP).
const MaxVelocityTargetBP int64 = 1000000

// Sentinels returned by circulation policy validation and metric computation.
var (
	ErrCirculationPolicy = errors.New("econ: invalid circulation policy")
	ErrCirculationInput  = errors.New("econ: invalid circulation input")
)

// CirculationPolicyError names the circulation-policy field that failed validation.
type CirculationPolicyError struct {
	Field  string
	Reason string
}

func (e *CirculationPolicyError) Error() string {
	return fmt.Sprintf("econ: circulation policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrCirculationPolicy) match.
func (e *CirculationPolicyError) Unwrap() error { return ErrCirculationPolicy }

func circulationPolicyErr(field, reason string) error {
	return &CirculationPolicyError{Field: field, Reason: reason}
}

// CirculationPolicy holds owner-supplied thresholds for pure circulation and
// exposure diagnostics (CPS-005 draft). No default policy is defined here.
type CirculationPolicy struct {
	Version               string
	MinCohort             int64
	HighUtilizationBP     int64
	CriticalUtilizationBP int64
	TargetVelocityBP      int64
}

// Validate checks every policy bound.
func (p CirculationPolicy) Validate() error {
	if p.Version == "" {
		return circulationPolicyErr("Version", "is empty")
	}
	if p.MinCohort < 1 {
		return circulationPolicyErr("MinCohort", "must be >= 1")
	}
	if p.HighUtilizationBP < 1 || p.HighUtilizationBP > BPScale {
		return circulationPolicyErr("HighUtilizationBP", "must be in [1, BPScale]")
	}
	if p.CriticalUtilizationBP <= p.HighUtilizationBP || p.CriticalUtilizationBP > BPScale {
		return circulationPolicyErr("CriticalUtilizationBP", "must satisfy HighUtilizationBP < CriticalUtilizationBP <= BPScale")
	}
	if p.TargetVelocityBP < 1 || p.TargetVelocityBP > MaxVelocityTargetBP {
		return circulationPolicyErr("TargetVelocityBP", "must be in [1, MaxVelocityTargetBP]")
	}
	return nil
}

// AccountSnapshot captures one account's state at snapshot time. ID is an
// opaque caller identifier (never logged or returned by this package).
type AccountSnapshot struct {
	ID               string
	Balance          int64
	EffectiveLimit   int64
	ReservedOutgoing int64
	IsSystem         bool
}

// WindowTradeSummary holds aggregate trade counts for one closed window,
// excluding rewards, adjustments, reversals, and flagged artificial trades.
type WindowTradeSummary struct {
	CompletedTradeVolume int64
	CompletedTradeCount  int64
	ReversedVolume       int64
	ActiveTradingMembers int64
	EligibleMembers      int64
	TwoWayTradingMembers int64
}

// CirculationMetrics reports exact integer conservation, credit exposure,
// velocity, participation, and concentration indicators. TotalNegativeMinor is
// the signed sum (<= 0) of negative non-system balances, so when ZeroSumOK is
// true: TotalPositiveMinor + TotalNegativeMinor + SystemBalanceMinor == 0.
// When Suppressed is true, cohort-exposing fields are zeroed and only ZeroSumOK
// is reported to verify ledger conservation without leaking small-group data.
type CirculationMetrics struct {
	PolicyVersion            string
	TotalPositiveMinor       int64
	TotalNegativeMinor       int64
	SystemBalanceMinor       int64
	ZeroSumOK                bool
	TotalCreditCapacityMinor int64
	TotalDebtUtilizedMinor   int64
	AggregateUtilizationBP   int64
	UtilizationStatus        string
	VelocityBP               int64
	VelocityDefined          bool
	ParticipationRateBP      int64
	TwoWayBalanceBP          int64
	TopDecileDebtShareBP     int64
	TopDecileCreditShareBP   int64
	ConcentrationHHI         int64
	NearLimitCount           int64
	AtLimitCount             int64
	Suppressed               bool
}

// ComputeCirculationMetrics derives CPS-005 circulation and exposure metrics
// using exact arbitrary-precision intermediates (truncation toward zero).
// Order of accounts does not affect the output.
//
// For VelocityBP, the denominator is the non-system positive balance supply
// (TotalPositiveMinor) for this single snapshot; VelocityDefined is false when
// suppressed or when TotalPositiveMinor <= 0.
//
// NearLimitCount and AtLimitCount incorporate ReservedOutgoing via exact
// exposure = max(0, ReservedOutgoing - Balance) to align with LED-5 capacity.
// TotalDebtUtilizedMinor reflects posted debt magnitude (-TotalNegativeMinor).
func ComputeCirculationMetrics(p CirculationPolicy, accounts []AccountSnapshot, summary WindowTradeSummary) (CirculationMetrics, error) {
	if err := p.Validate(); err != nil {
		return CirculationMetrics{}, err
	}
	if err := validateCirculationInputs(accounts, summary); err != nil {
		return CirculationMetrics{}, err
	}

	totalAll := new(big.Int)
	totalPos := new(big.Int)
	totalNeg := new(big.Int)
	totalSys := new(big.Int)
	totalCap := new(big.Int)
	totalDebt := new(big.Int)
	sumPosSq := new(big.Int)

	var nonSysCount int64
	var nearLimit, atLimit int64
	var debtMags []*big.Int
	posBig := make([]*big.Int, 0)

	bpBig := big.NewInt(BPScale)
	highBPBig := big.NewInt(p.HighUtilizationBP)

	for _, acc := range accounts {
		bal := big.NewInt(acc.Balance)
		totalAll.Add(totalAll, bal)
		if acc.IsSystem {
			totalSys.Add(totalSys, bal)
			continue
		}
		nonSysCount++
		totalCap.Add(totalCap, big.NewInt(acc.EffectiveLimit))
		if acc.Balance > 0 {
			totalPos.Add(totalPos, bal)
			posBig = append(posBig, new(big.Int).Set(bal))
			sumPosSq.Add(sumPosSq, new(big.Int).Mul(bal, bal))
		} else if acc.Balance < 0 {
			totalNeg.Add(totalNeg, bal)
			debt := new(big.Int).Neg(bal)
			totalDebt.Add(totalDebt, debt)
			debtMags = append(debtMags, debt)
		}

		// exposure = max(0, ReservedOutgoing - Balance) without int64 overflow.
		exposure := new(big.Int).Sub(big.NewInt(acc.ReservedOutgoing), bal)
		if exposure.Sign() > 0 {
			limit := big.NewInt(acc.EffectiveLimit)
			if acc.EffectiveLimit == 0 || exposure.Cmp(limit) >= 0 {
				atLimit++
			} else {
				lhs := new(big.Int).Mul(exposure, bpBig)
				rhs := new(big.Int).Mul(limit, highBPBig)
				if lhs.Cmp(rhs) >= 0 {
					nearLimit++
				}
			}
		}
	}

	zeroSumOK := totalAll.Sign() == 0
	if summary.EligibleMembers < p.MinCohort || nonSysCount < p.MinCohort {
		return CirculationMetrics{
			PolicyVersion:     p.Version,
			ZeroSumOK:         zeroSumOK,
			UtilizationStatus: "suppressed",
			VelocityDefined:   false,
			Suppressed:        true,
		}, nil
	}

	posMinor, err := bigToInt64(totalPos)
	if err != nil {
		return CirculationMetrics{}, err
	}
	negMinor, err := bigToInt64(totalNeg)
	if err != nil {
		return CirculationMetrics{}, err
	}
	sysMinor, err := bigToInt64(totalSys)
	if err != nil {
		return CirculationMetrics{}, err
	}
	capMinor, err := bigToInt64(totalCap)
	if err != nil {
		return CirculationMetrics{}, err
	}
	debtMinor, err := bigToInt64(totalDebt)
	if err != nil {
		return CirculationMetrics{}, err
	}

	var aggUtilBP int64
	if totalCap.Sign() > 0 {
		aggUtilBP, err = mulDivBigTrunc(totalDebt, bpBig, totalCap)
		if err != nil {
			return CirculationMetrics{}, err
		}
	} else if totalDebt.Sign() > 0 {
		// Posted debt against zero aggregate capacity is at/beyond full
		// utilization, matching the per-account EffectiveLimit == 0 check.
		aggUtilBP = BPScale
	}
	utilStatus := "normal"
	switch {
	case aggUtilBP >= p.CriticalUtilizationBP:
		utilStatus = "critical"
	case aggUtilBP >= p.HighUtilizationBP:
		utilStatus = "high"
	}

	var velocityBP int64
	var velocityDefined bool
	if totalPos.Sign() > 0 {
		velocityBP, err = mulDivBigTrunc(big.NewInt(summary.CompletedTradeVolume), bpBig, totalPos)
		if err != nil {
			return CirculationMetrics{}, err
		}
		velocityDefined = true
	}

	var participationBP int64
	if summary.EligibleMembers > 0 {
		participationBP, err = mulDivTrunc(summary.ActiveTradingMembers, BPScale, summary.EligibleMembers)
		if err != nil {
			return CirculationMetrics{}, err
		}
	}

	var twoWayBP int64
	if summary.ActiveTradingMembers > 0 {
		twoWayBP, err = mulDivTrunc(summary.TwoWayTradingMembers, BPScale, summary.ActiveTradingMembers)
		if err != nil {
			return CirculationMetrics{}, err
		}
	}

	topCount := int((nonSysCount + 9) / 10)
	topDebtBP, err := topShareBigBP(debtMags, topCount, totalDebt)
	if err != nil {
		return CirculationMetrics{}, err
	}
	topCreditBP, err := topShareBigBP(posBig, topCount, totalPos)
	if err != nil {
		return CirculationMetrics{}, err
	}

	var hhi int64
	if totalPos.Sign() > 0 {
		denom := new(big.Int).Mul(totalPos, totalPos)
		num := new(big.Int).Mul(sumPosSq, bpBig)
		num.Quo(num, denom)
		if !num.IsInt64() {
			return CirculationMetrics{}, ErrOverflow
		}
		hhi = clamp(num.Int64(), 0, BPScale)
	}

	return CirculationMetrics{
		PolicyVersion:            p.Version,
		TotalPositiveMinor:       posMinor,
		TotalNegativeMinor:       negMinor,
		SystemBalanceMinor:       sysMinor,
		ZeroSumOK:                zeroSumOK,
		TotalCreditCapacityMinor: capMinor,
		TotalDebtUtilizedMinor:   debtMinor,
		AggregateUtilizationBP:   aggUtilBP,
		UtilizationStatus:        utilStatus,
		VelocityBP:               velocityBP,
		VelocityDefined:          velocityDefined,
		ParticipationRateBP:      participationBP,
		TwoWayBalanceBP:          twoWayBP,
		TopDecileDebtShareBP:     topDebtBP,
		TopDecileCreditShareBP:   topCreditBP,
		ConcentrationHHI:         hhi,
		NearLimitCount:           nearLimit,
		AtLimitCount:             atLimit,
		Suppressed:               false,
	}, nil
}

func validateCirculationInputs(accounts []AccountSnapshot, summary WindowTradeSummary) error {
	seen := make(map[string]struct{}, len(accounts))
	for i, acc := range accounts {
		if acc.ID == "" {
			return fmt.Errorf("%w: account %d has empty ID", ErrCirculationInput, i)
		}
		if _, dup := seen[acc.ID]; dup {
			return fmt.Errorf("%w: duplicate account ID", ErrCirculationInput)
		}
		seen[acc.ID] = struct{}{}
		if !acc.IsSystem && acc.EffectiveLimit < 0 {
			return fmt.Errorf("%w: account %d has negative EffectiveLimit", ErrCirculationInput, i)
		}
		if acc.ReservedOutgoing < 0 {
			return fmt.Errorf("%w: account %d has negative ReservedOutgoing", ErrCirculationInput, i)
		}
	}
	if summary.CompletedTradeVolume < 0 || summary.CompletedTradeCount < 0 || summary.ReversedVolume < 0 {
		return fmt.Errorf("%w: trade volume/count must be non-negative", ErrCirculationInput)
	}
	if summary.EligibleMembers < 0 || summary.ActiveTradingMembers < 0 || summary.TwoWayTradingMembers < 0 {
		return fmt.Errorf("%w: member counts must be non-negative", ErrCirculationInput)
	}
	if summary.ActiveTradingMembers > summary.EligibleMembers {
		return fmt.Errorf("%w: ActiveTradingMembers exceeds EligibleMembers", ErrCirculationInput)
	}
	if summary.TwoWayTradingMembers > summary.ActiveTradingMembers {
		return fmt.Errorf("%w: TwoWayTradingMembers exceeds ActiveTradingMembers", ErrCirculationInput)
	}
	if summary.CompletedTradeCount == 0 && summary.CompletedTradeVolume > 0 {
		return fmt.Errorf("%w: CompletedTradeVolume > 0 with zero CompletedTradeCount", ErrCirculationInput)
	}
	return nil
}

func bigToInt64(v *big.Int) (int64, error) {
	if !v.IsInt64() {
		return 0, ErrOverflow
	}
	return v.Int64(), nil
}

func mulDivBigTrunc(a, b, c *big.Int) (int64, error) {
	if c.Sign() == 0 {
		return 0, ErrOverflow
	}
	n := new(big.Int).Mul(a, b)
	n.Quo(n, c)
	return bigToInt64(n)
}

func topShareBigBP(vals []*big.Int, topCount int, total *big.Int) (int64, error) {
	if total.Sign() <= 0 || len(vals) == 0 || topCount <= 0 {
		return 0, nil
	}
	sorted := slices.Clone(vals)
	slices.SortFunc(sorted, func(a, b *big.Int) int {
		return b.Cmp(a) // descending
	})
	if topCount > len(sorted) {
		topCount = len(sorted)
	}
	topSum := new(big.Int)
	for _, v := range sorted[:topCount] {
		topSum.Add(topSum, v)
	}
	bp, err := mulDivBigTrunc(topSum, big.NewInt(BPScale), total)
	if err != nil {
		return 0, err
	}
	return clamp(bp, 0, BPScale), nil
}
