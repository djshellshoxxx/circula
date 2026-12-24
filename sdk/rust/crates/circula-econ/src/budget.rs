//! CPS-007 period incentive budget state machine (`reserve`, `settle`, `release`).
//!
//! Matches `internal/econ/budget.go`, `docs/protocols/budget-model.json`,
//! and `docs/protocols/budget-traces.json` byte-for-byte.

use core::fmt;

use serde::{Deserialize, Serialize};

use crate::arith::add_checked;

/// Errors returned by [`Budget`] transitions.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum BudgetError {
    /// Reservation amount was not strictly positive (`"input"`).
    Input,
    /// Reservation exceeded remaining capacity (`"exhausted"`).
    Exhausted,
    /// Settlement or release violated committed balance or budget validity (`"state"`).
    State,
}

impl BudgetError {
    /// Returns the canonical CPS-007 trace label (`"input"`, `"exhausted"`, or `"state"`).
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Input => "input",
            Self::Exhausted => "exhausted",
            Self::State => "state",
        }
    }
}

impl fmt::Display for BudgetError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Input => write!(f, "econ: input out of range"),
            Self::Exhausted => write!(f, "econ: budget exhausted"),
            Self::State => write!(f, "econ: budget state"),
        }
    }
}

impl core::error::Error for BudgetError {}

/// In-memory model of one period's incentive budget (CPS-007).
///
/// Invariant for valid budgets: `limit >= 0`, `committed >= 0`, `spent >= 0`,
/// and `committed + spent <= limit` (without `i64` overflow).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct Budget {
    /// Total period budget limit in integer minor units.
    pub limit: i64,
    /// Units currently reserved (committed) awaiting settlement or release.
    pub committed: i64,
    /// Gross units settled (spent) in this period.
    pub spent: i64,
}

impl Budget {
    /// Constructs a fresh budget with `limit` and zero committed/spent units.
    pub const fn new(limit: i64) -> Self {
        Self {
            limit,
            committed: 0,
            spent: 0,
        }
    }

    /// Reports whether `0 <= committed`, `0 <= spent`, `0 <= limit`, and `committed + spent <= limit`.
    pub const fn is_valid(&self) -> bool {
        if self.limit < 0 || self.committed < 0 || self.spent < 0 {
            return false;
        }
        match add_checked(self.committed, self.spent) {
            Some(used) => used <= self.limit,
            None => false,
        }
    }

    /// Alias for [`Self::is_valid`] matching Go's `Budget.Valid()`.
    pub const fn valid(&self) -> bool {
        self.is_valid()
    }

    /// Returns remaining units available to reserve, or `0` if the budget is invalid.
    pub const fn remaining(&self) -> i64 {
        if !self.is_valid() {
            return 0;
        }
        self.limit - self.committed - self.spent
    }

    /// Reserves `n` units (`n > 0` and `n <= remaining()`).
    pub fn reserve(&mut self, n: i64) -> Result<(), BudgetError> {
        if n <= 0 {
            return Err(BudgetError::Input);
        }
        if n > self.remaining() {
            return Err(BudgetError::Exhausted);
        }
        self.committed += n;
        Ok(())
    }

    /// Settles `n` committed units into `spent` (`self.is_valid()`, `0 < n <= committed`).
    pub fn settle(&mut self, n: i64) -> Result<(), BudgetError> {
        if !self.is_valid() || n <= 0 || n > self.committed {
            return Err(BudgetError::State);
        }
        self.committed -= n;
        self.spent += n;
        Ok(())
    }

    /// Releases `n` committed units without spending them (`0 < n <= committed`).
    ///
    /// Matches Go's `Budget.Release`: intentionally permitted even when `!self.is_valid()`
    /// so releasing excess committed units can repair an invalid budget state.
    pub fn release(&mut self, n: i64) -> Result<(), BudgetError> {
        if n <= 0 || n > self.committed {
            return Err(BudgetError::State);
        }
        self.committed -= n;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;
    use proptest::prelude::*;

    #[test]
    fn budget_error_is_core_error() {
        for e in [
            BudgetError::Input,
            BudgetError::Exhausted,
            BudgetError::State,
        ] {
            let dyn_err: &dyn core::error::Error = &e;
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn budget_lifecycle_and_invalid_repair() {
        let mut b = Budget::new(1000);
        assert_eq!(b.reserve(700), Ok(()));
        assert_eq!(b.reserve(301), Err(BudgetError::Exhausted));
        assert_eq!(b.reserve(0), Err(BudgetError::Input));
        assert_eq!(b.reserve(-5), Err(BudgetError::Input));
        assert_eq!(b.settle(500), Ok(()));
        assert_eq!(b.release(200), Ok(()));
        assert_eq!(
            b,
            Budget {
                limit: 1000,
                committed: 0,
                spent: 500
            }
        );
        assert_eq!(b.remaining(), 500);
        assert_eq!(b.release(1), Err(BudgetError::State));
        assert_eq!(b.settle(1), Err(BudgetError::State));

        // Invalid overflow budget cannot settle, but release can repair it.
        let mut over = Budget {
            limit: i64::MAX,
            committed: i64::MAX,
            spent: 1,
        };
        assert!(!over.is_valid());
        assert_eq!(over.settle(1), Err(BudgetError::State));
        assert_eq!(over.release(1), Ok(()));
        assert!(over.is_valid());
    }

    proptest! {
        #[test]
        fn prop_budget_never_exceeds_limit_under_random_ops(
            limit in 0_i64..=50_000_i64,
            ops in prop::collection::vec((0_u8..3_u8, -5_i64..=10_000_i64), 1..100)
        ) {
            let mut b = Budget::new(limit);
            let mut total_reserved: i128 = 0;
            for (kind, n) in ops {
                match kind {
                    0 => {
                        if b.reserve(n).is_ok() {
                            total_reserved += i128::from(n);
                        }
                    }
                    1 => { let _ = b.settle(n); }
                    _ => { let _ = b.release(n); }
                }
                prop_assert!(b.is_valid());
                prop_assert!(b.spent <= b.limit);
                prop_assert!(i128::from(b.spent) + i128::from(b.committed) <= total_reserved);
                prop_assert_eq!(b.remaining(), b.limit - b.committed - b.spent);
            }
        }
    }
}
