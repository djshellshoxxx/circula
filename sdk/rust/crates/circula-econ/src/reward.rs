//! CPS-007 exact integer reward computation and cap precedence.
//!
//! Matches `internal/econ/reward.go`, `docs/protocols/reward-vectors.json`,
//! and `docs/protocols/reward-boundary-vectors.json` byte-for-byte.

use core::fmt;

use serde::{Deserialize, Serialize};

use crate::arith::BP_SCALE;

/// Maximum permitted reward multiplier in basis points (`5.0x`).
pub const MAX_FACTOR_BP: i64 = 50_000;

/// Divisor `10_000^3` for the three basis-point factors (`W * P * Q`).
const BP_CUBE: i128 = (BP_SCALE as i128) * (BP_SCALE as i128) * (BP_SCALE as i128);

/// Cap that bound (reduced) a computed reward, evaluated in `Member -> Category -> Budget` order.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub enum Binding {
    /// No cap reduced the uncapped reward (`""` on wire).
    #[serde(rename = "")]
    None,
    /// Per-member remaining cap bound the reward (`"member"`).
    #[serde(rename = "member")]
    Member,
    /// Per-category remaining cap bound the reward (`"category"`).
    #[serde(rename = "category")]
    Category,
    /// Period budget remaining cap bound the reward (`"budget"`).
    #[serde(rename = "budget")]
    Budget,
}

/// Alias for [`Binding`] matching Go's `econ.Cap`.
pub type Cap = Binding;

impl Binding {
    /// Returns the canonical wire string (`""`, `"member"`, `"category"`, or `"budget"`).
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::None => "",
            Self::Member => "member",
            Self::Category => "category",
            Self::Budget => "budget",
        }
    }
}

impl fmt::Display for Binding {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Input to one exact reward computation (CPS-007).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct RewardInput {
    /// Non-negative base amount in integer minor units.
    pub base: i64,
    /// Category weight multiplier in basis points (`0..=MAX_FACTOR_BP`).
    pub weight_bp: i64,
    /// Privacy multiplier in basis points (`0..=MAX_FACTOR_BP`).
    pub privacy_bp: i64,
    /// Quality multiplier in basis points (`0..=MAX_FACTOR_BP`).
    pub quality_bp: i64,
    /// Remaining member allowance (zero or negative means none left).
    pub member_remaining: i64,
    /// Remaining category allowance (zero or negative means none left).
    pub category_remaining: i64,
    /// Remaining period budget allowance (zero or negative means none left).
    pub budget_remaining: i64,
}

/// Result of [`compute_reward`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct RewardResult {
    /// Final capped reward amount in minor units (`0 <= amount <= uncapped`).
    pub amount: i64,
    /// Uncapped floor value `floor(base * weight * privacy * quality / 10000^3)`.
    pub uncapped: i64,
    /// First strictly reducing cap in `Member -> Category -> Budget` order, updated if a later cap is strictly smaller.
    pub binding: Binding,
}

impl RewardResult {
    /// Reports whether the final reward amount is zero (`<= 0`).
    pub const fn denied(self) -> bool {
        self.amount <= 0
    }
}

/// Errors returned by [`compute_reward`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum RewardError {
    /// Base was negative or one of the basis-point factors lay outside `0..=MAX_FACTOR_BP`.
    Input,
    /// Uncapped floor reward exceeded `i64::MAX` (checked BEFORE caps are applied).
    Overflow,
}

impl RewardError {
    /// Returns the canonical CPS-007 vector error label (`"input"` or `"overflow"`).
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Input => "input",
            Self::Overflow => "overflow",
        }
    }
}

impl fmt::Display for RewardError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Input => write!(f, "econ: input out of range"),
            Self::Overflow => write!(f, "econ: arithmetic overflow"),
        }
    }
}

impl core::error::Error for RewardError {}

/// Computes `floor(base * weight_bp * privacy_bp * quality_bp / 10000^3)` in exact `i128`
/// arithmetic, verifies the uncapped value fits `i64` BEFORE applying caps, and reduces
/// against `(member_remaining, category_remaining, budget_remaining)` in exact CPS-007 order.
///
/// The intermediate product `base * W * P * Q` is bounded by
/// `(2^63 - 1) * 50_000^3 < 2^110 < i128::MAX`, so exact `i128` arithmetic never overflows.
pub fn compute_reward(input: RewardInput) -> Result<RewardResult, RewardError> {
    if input.base < 0 {
        return Err(RewardError::Input);
    }
    for f in [input.weight_bp, input.privacy_bp, input.quality_bp] {
        if !(0..=MAX_FACTOR_BP).contains(&f) {
            return Err(RewardError::Input);
        }
    }

    let prod = i128::from(input.base)
        * i128::from(input.weight_bp)
        * i128::from(input.privacy_bp)
        * i128::from(input.quality_bp);
    // All operands are non-negative, so integer division is exact mathematical floor.
    let uncapped_wide = prod / BP_CUBE;
    let uncapped = i64::try_from(uncapped_wide).map_err(|_| RewardError::Overflow)?;

    let mut amount = uncapped;
    let mut binding = Binding::None;
    for (cap, raw_left) in [
        (Binding::Member, input.member_remaining),
        (Binding::Category, input.category_remaining),
        (Binding::Budget, input.budget_remaining),
    ] {
        let left = raw_left.max(0);
        if left < amount {
            amount = left;
            binding = cap;
        }
    }

    Ok(RewardResult {
        amount,
        uncapped,
        binding,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;
    use proptest::prelude::*;

    #[test]
    fn reward_error_is_core_error() {
        for e in [RewardError::Input, RewardError::Overflow] {
            let dyn_err: &dyn core::error::Error = &e;
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn reward_worked_and_boundary_examples() {
        let base = RewardInput {
            base: 1000,
            weight_bp: 11000,
            privacy_bp: 12500,
            quality_bp: 8000,
            member_remaining: 5000,
            category_remaining: 5000,
            budget_remaining: 5000,
        };
        let r = compute_reward(base).unwrap();
        assert_eq!(
            r,
            RewardResult {
                amount: 1100,
                uncapped: 1100,
                binding: Binding::None
            }
        );

        let mut budgeted = base;
        budgeted.budget_remaining = 700;
        let r = compute_reward(budgeted).unwrap();
        assert_eq!(r.amount, 700);
        assert_eq!(r.binding, Binding::Budget);

        // Overflow checked before caps even when caps are 0.
        assert_eq!(
            compute_reward(RewardInput {
                base: i64::MAX,
                weight_bp: MAX_FACTOR_BP,
                privacy_bp: MAX_FACTOR_BP,
                quality_bp: MAX_FACTOR_BP,
                member_remaining: 0,
                category_remaining: 0,
                budget_remaining: 0,
            }),
            Err(RewardError::Overflow)
        );
    }

    proptest! {
        #[test]
        fn prop_reward_respects_caps_and_exact_floor(
            base in 0_i64..(1_i64 << 45),
            w in 0_i64..=MAX_FACTOR_BP,
            p in 0_i64..=MAX_FACTOR_BP,
            q in 0_i64..=MAX_FACTOR_BP,
            m_cap in -100_i64..(1_i64 << 45),
            c_cap in -100_i64..(1_i64 << 45),
            b_cap in -100_i64..(1_i64 << 45),
        ) {
            let res = compute_reward(RewardInput {
                base,
                weight_bp: w,
                privacy_bp: p,
                quality_bp: q,
                member_remaining: m_cap,
                category_remaining: c_cap,
                budget_remaining: b_cap,
            }).expect("bounded inputs fit i64");

            prop_assert!(res.amount >= 0);
            prop_assert!(res.amount <= res.uncapped);
            prop_assert!(res.amount <= m_cap.max(0));
            prop_assert!(res.amount <= c_cap.max(0));
            prop_assert!(res.amount <= b_cap.max(0));

            let min_cap = m_cap.max(0).min(c_cap.max(0)).min(b_cap.max(0));
            prop_assert_eq!(res.amount, res.uncapped.min(min_cap));
            if res.amount == res.uncapped {
                prop_assert_eq!(res.binding, Binding::None);
            } else {
                prop_assert_ne!(res.binding, Binding::None);
            }
        }
    }
}
