//! Portable, `#![no_std]` exact integer economics engine for Circula.
//!
//! Implements:
//! - [`controller`] (CPS-006): adaptive weight controller with exact EWMA, deadband,
//!   step cap, warmup, cohort floor, guardrails/pause, and byte-identical `econ.input.v2`
//!   SHA-256 canonical replay hashing.
//! - [`reward`] (CPS-007): exact `i128` floor reward computation and cap precedence
//!   (`member` -> `category` -> `budget`).
//! - [`budget`] (CPS-007): period incentive budget state machine (`reserve`, `settle`, `release`).
//! - [`signal`] (CPS-010): SEC-026 velocity and reciprocal review prompts.
//! - [`activity`]: 2026-12-16 owner-directed activity weighting (listings < trades,
//!   equal purchase/sale weights, unique counterparty & item emphasis, diminishing repeat returns,
//!   explicit listing cap).
//!
//! Zero floating-point arithmetic is used anywhere in this crate.

#![no_std]
#![forbid(unsafe_code)]
#![warn(missing_docs)]

extern crate alloc;
#[cfg(feature = "std")]
extern crate std;

pub mod activity;
mod arith;
pub mod budget;
pub mod controller;
pub mod reward;
pub mod signal;

pub use activity::{
    score, ActivityError, ActivityEvent, ActivityKind, ActivityPolicy, ActivityPolicyError,
    ScoreBreakdown, MAX_LISTINGS_CAP, MAX_POLICY_VALUE, MAX_REPEATS_CAP,
};
pub use arith::BP_SCALE;
pub use budget::{Budget, BudgetError};
pub use controller::{
    input_hash, oscillating, step, Candidate, Category, CategoryPolicy, CategoryState, Change,
    ControllerError, Decision, Direction, Observation, Policy, Reason, Snapshot, State, StepResult,
    Tuning, BASELINE_WEIGHT_BP, HARD_MAX_WEIGHT_BP, MAX_ALPHA_DEN, MAX_CATEGORY_NAME_LEN,
    MAX_GAIN_BP, MAX_OBSERVED_BP,
};
pub use reward::{
    compute_reward, Binding, Cap, RewardError, RewardInput, RewardResult, MAX_FACTOR_BP,
};
