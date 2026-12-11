package econ

import "errors"

// ErrBudgetExhausted means a reservation does not fit the remaining budget.
var ErrBudgetExhausted = errors.New("econ: budget exhausted")

// ErrBudgetState means a release or settlement exceeds what is committed.
var ErrBudgetState = errors.New("econ: budget state")

// Budget is the in-memory model of one period's incentive budget (RWD).
// Spent is gross: a reversed reward does not return budget unless governance
// decides otherwise. It is not safe for concurrent use; the storage layer's
// single writer serialises changes in production.
type Budget struct {
	Limit     int64 `json:"limit"`
	Committed int64 `json:"committed"`
	Spent     int64 `json:"spent"`
}

// Valid reports whether the invariant 0 <= Committed, Spent and
// Committed+Spent <= Limit holds.
func (b Budget) Valid() bool {
	if b.Limit < 0 || b.Committed < 0 || b.Spent < 0 {
		return false
	}
	used, err := addChecked(b.Committed, b.Spent)
	return err == nil && used <= b.Limit
}

// Remaining is the amount still available to reserve. An invalid budget has
// nothing remaining.
func (b Budget) Remaining() int64 {
	if !b.Valid() {
		return 0
	}
	return b.Limit - b.Committed - b.Spent
}

// Reserve commits n units. n must be positive and fit the remaining budget.
func (b *Budget) Reserve(n int64) error {
	if n <= 0 {
		return ErrInput
	}
	if n > b.Remaining() {
		return ErrBudgetExhausted
	}
	b.Committed += n
	return nil
}

// Settle converts n committed units to spent.
func (b *Budget) Settle(n int64) error {
	if !b.Valid() || n <= 0 || n > b.Committed {
		return ErrBudgetState
	}
	b.Committed -= n
	b.Spent += n // Committed+Spent is unchanged, so it still fits Limit
	return nil
}

// Release returns n committed units without spending them.
func (b *Budget) Release(n int64) error {
	if n <= 0 || n > b.Committed {
		return ErrBudgetState
	}
	b.Committed -= n
	return nil
}
