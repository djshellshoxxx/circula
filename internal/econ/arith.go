package econ

import (
	"errors"
	"math"
	"math/big"
)

// BPScale is one in basis points.
const BPScale int64 = 10000

// ErrOverflow means a result does not fit int64, or an input is out of range.
var ErrOverflow = errors.New("econ: arithmetic overflow")

// mulDivTrunc returns a*b/c truncated toward zero. The product is exact.
// c must not be zero.
func mulDivTrunc(a, b, c int64) (int64, error) {
	if c == 0 {
		return 0, ErrOverflow
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Quo(n, big.NewInt(c)) // Quo truncates toward zero
	if !n.IsInt64() {
		return 0, ErrOverflow
	}
	return n.Int64(), nil
}

// addChecked returns a+b or ErrOverflow.
func addChecked(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrOverflow
	}
	return a + b, nil
}

func clamp(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
