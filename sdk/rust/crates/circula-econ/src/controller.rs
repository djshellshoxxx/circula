//! CPS-006 adaptive incentive weight controller and canonical `econ.input.v2` replay hash.
//!
//! Matches `internal/econ/controller.go`, `docs/protocols/controller-vectors.json`,
//! and `docs/protocols/controller-multicategory-vectors.json` byte-for-byte.

use alloc::collections::BTreeMap;
use alloc::string::String;
use alloc::vec::Vec;
use core::fmt;

use serde::{de, Deserialize, Deserializer, Serialize, Serializer};
use sha2::{Digest, Sha256};

use crate::arith::{add_checked, mul_div_trunc, BP_SCALE};

/// Hard platform maximum weight in basis points (`5.0x` baseline).
pub const HARD_MAX_WEIGHT_BP: i64 = 50_000;

/// Maximum permitted observed or target ratio in basis points (`100x`).
pub const MAX_OBSERVED_BP: i64 = 1_000_000;

/// Maximum permitted proportional gain in basis points.
pub const MAX_GAIN_BP: i64 = 50_000;

/// Baseline neutral weight in basis points (`1.0x`).
pub const BASELINE_WEIGHT_BP: i64 = 10_000;

/// Maximum UTF-8 byte length of a category ID.
pub const MAX_CATEGORY_NAME_LEN: usize = 64;

/// Maximum permitted EWMA denominator.
pub const MAX_ALPHA_DEN: i64 = 1_000;

/// Direction specifying which side of target requires a higher incentive weight.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Direction {
    /// Raises weight while observation is below target (`+1`).
    RaiseBelowTarget = 1,
    /// Raises weight while observation is above target (`-1`).
    RaiseAboveTarget = -1,
}

impl Direction {
    /// Converts `+1` or `-1` into a [`Direction`], returning `None` for any other value.
    pub const fn from_i8(v: i8) -> Option<Self> {
        match v {
            1 => Some(Self::RaiseBelowTarget),
            -1 => Some(Self::RaiseAboveTarget),
            _ => None,
        }
    }

    /// Returns `+1` or `-1` as `i64`.
    pub const fn as_i64(self) -> i64 {
        match self {
            Self::RaiseBelowTarget => 1,
            Self::RaiseAboveTarget => -1,
        }
    }
}

impl Serialize for Direction {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_i8(self.as_i64() as i8)
    }
}

impl<'de> Deserialize<'de> for Direction {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let v = i8::deserialize(deserializer)?;
        Self::from_i8(v).ok_or_else(|| de::Error::custom("controller direction must be 1 or -1"))
    }
}

/// Smoothing, cadence, and safety constants for the adaptive controller.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct Tuning {
    /// Largest relative move per window in basis points (`0..=BP_SCALE`).
    pub step_cap_bp: i64,
    /// Smoothed errors strictly smaller in magnitude than this hold unchanged (`0..=MAX_OBSERVED_BP`).
    pub deadband_bp: i64,
    /// EWMA numerator for the newest error (`1 <= alpha_num <= alpha_den`).
    pub alpha_num: i64,
    /// EWMA denominator (`alpha_num <= alpha_den <= MAX_ALPHA_DEN`).
    pub alpha_den: i64,
    /// Minimum complete valid windows before any weight movement (`>= 1`).
    pub min_windows: i32,
    /// Minimum cohort size below which observations are suppressed (`>= 1`).
    pub min_cohort: i64,
}

impl Tuning {
    /// Draft simulation defaults matching Go's `DefaultTuning()`:
    /// 500 bp step cap, 200 bp deadband, alpha `2/15`, 7 warmup windows, cohort floor 20.
    pub const fn default_draft() -> Self {
        Self {
            step_cap_bp: 500,
            deadband_bp: 200,
            alpha_num: 2,
            alpha_den: 15,
            min_windows: 7,
            min_cohort: 20,
        }
    }
}

impl Default for Tuning {
    fn default() -> Self {
        Self::default_draft()
    }
}

/// Configuration for one governance-defined incentive category.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct CategoryPolicy {
    /// Non-empty UTF-8 category identifier (`<= 64` bytes).
    pub id: String,
    /// Target metric value in basis points (`0..=MAX_OBSERVED_BP`).
    pub target_bp: i64,
    /// Response direction relative to target (`+1` or `-1`).
    pub direction: Direction,
    /// Proportional gain in basis points (`0..=MAX_GAIN_BP`).
    pub gain_bp: i64,
    /// Inclusive lower weight bound in basis points (`1..=upper_bp`).
    pub lower_bp: i64,
    /// Inclusive upper weight bound in basis points (`lower_bp..=HARD_MAX_WEIGHT_BP`).
    pub upper_bp: i64,
    /// Guardrail signal names; when any is breached, weight may only hold or fall.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub guardrails: Vec<String>,
}

/// Alias for [`CategoryPolicy`] matching Go's `econ.Category`.
pub type Category = CategoryPolicy;

/// Immutable, versioned adaptive controller policy.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct Policy {
    /// Policy version identifier bound into [`State`] and [`input_hash`].
    pub version: u64,
    /// Global controller tuning parameters.
    pub tuning: Tuning,
    /// Categories sorted in strictly ascending UTF-8 byte order by `id`.
    pub categories: Vec<CategoryPolicy>,
}

impl Policy {
    /// Validates every policy bound and ordering invariant (matching Go's `Policy.Validate`).
    pub fn validate(&self) -> Result<(), ControllerError> {
        let t = self.tuning;
        if t.step_cap_bp < 0
            || t.step_cap_bp > BP_SCALE
            || t.deadband_bp < 0
            || t.deadband_bp > MAX_OBSERVED_BP
            || t.alpha_num < 1
            || t.alpha_den < t.alpha_num
            || t.alpha_den > MAX_ALPHA_DEN
            || t.min_windows < 1
            || t.min_cohort < 1
        {
            return Err(ControllerError::InvalidPolicy);
        }
        if self.categories.is_empty() {
            return Err(ControllerError::InvalidPolicy);
        }
        let mut prev: Option<&str> = None;
        for c in &self.categories {
            if c.id.is_empty() || c.id.len() > MAX_CATEGORY_NAME_LEN {
                return Err(ControllerError::InvalidPolicy);
            }
            if let Some(p) = prev {
                if c.id.as_bytes() <= p.as_bytes() {
                    return Err(ControllerError::InvalidPolicy);
                }
            }
            prev = Some(&c.id);
            if c.target_bp < 0
                || c.target_bp > MAX_OBSERVED_BP
                || c.gain_bp < 0
                || c.gain_bp > MAX_GAIN_BP
            {
                return Err(ControllerError::InvalidPolicy);
            }
            if c.lower_bp < 1 || c.lower_bp > c.upper_bp || c.upper_bp > HARD_MAX_WEIGHT_BP {
                return Err(ControllerError::InvalidPolicy);
            }
            // A step is weight * step_cap / 10000 truncated toward zero: below ceil(10000 / step_cap)
            // the maximum step would truncate to zero and the category could never move.
            if t.step_cap_bp > 0 && c.lower_bp < (BP_SCALE + t.step_cap_bp - 1) / t.step_cap_bp {
                return Err(ControllerError::InvalidPolicy);
            }
            if c.guardrails.iter().any(|g| g.is_empty()) {
                return Err(ControllerError::InvalidPolicy);
            }
        }
        Ok(())
    }
}

/// Controller memory for one category across windows.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct CategoryState {
    /// Current weight in basis points.
    pub weight_bp: i64,
    /// Previous EWMA smoothed error in basis points.
    pub prev_error_bp: i64,
    /// Whether `prev_error_bp` has been initialized by at least one valid window.
    pub has_prev: bool,
    /// Count of valid non-suppressed windows observed so far (saturated at `i32::MAX`).
    pub windows: i32,
}

/// Controller memory persisted after the last accepted window.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct State {
    /// Policy version to which this state belongs.
    pub policy_version: u64,
    /// Per-category controller memory keyed by category ID.
    pub categories: BTreeMap<String, CategoryState>,
}

impl State {
    /// Initializes every category in `policy` at [`BASELINE_WEIGHT_BP`] clamped inside `[lower_bp, upper_bp]`.
    pub fn new(policy: &Policy) -> Result<Self, ControllerError> {
        policy.validate()?;
        let mut categories = BTreeMap::new();
        for c in &policy.categories {
            categories.insert(
                c.id.clone(),
                CategoryState {
                    weight_bp: BASELINE_WEIGHT_BP.clamp(c.lower_bp, c.upper_bp),
                    prev_error_bp: 0,
                    has_prev: false,
                    windows: 0,
                },
            );
        }
        Ok(Self {
            policy_version: policy.version,
            categories,
        })
    }
}

/// Aggregate observation for one category in a closed window.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct Observation {
    /// Observed metric ratio in basis points (`0..=MAX_OBSERVED_BP`).
    pub value_bp: i64,
    /// Sample cohort size (`>= 0`).
    pub cohort: i64,
}

/// Immutable input snapshot for one closed UTC window.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct Snapshot {
    /// Non-empty UTC window end identifier (e.g., `"2026-12-01"`).
    pub window_end: String,
    /// Per-category observations present in this window.
    #[serde(default)]
    pub observed: BTreeMap<String, Observation>,
    /// Guardrail signal breach flags (`true` = breached).
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub breached: BTreeMap<String, bool>,
    /// Emergency pause flag blocking upward weight moves while permitting downward moves.
    #[serde(default)]
    pub paused: bool,
}

/// Reason explaining a category's weight decision in one window.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Reason {
    /// Weight moved within governance bounds.
    Moved,
    /// Weight held because smoothed error lay within deadband or rounded delta was zero.
    HeldAtTarget,
    /// Governance lower or upper bound clamped the computed weight.
    Bounded,
    /// Fewer than `min_windows` valid observations accumulated so far.
    FrozenWarmup,
    /// Observed cohort fell below `min_cohort`; weight and memory left untouched.
    FrozenSmallCohort,
    /// No observation was present in the snapshot; weight and memory left untouched.
    FrozenMissing,
    /// A breached guardrail or emergency pause blocked a positive weight increase.
    IncreaseBlocked,
}

impl Reason {
    /// Returns the canonical wire string matching `docs/protocols/controller-vectors.json`.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Moved => "moved",
            Self::HeldAtTarget => "held_at_target",
            Self::Bounded => "bounded",
            Self::FrozenWarmup => "frozen_warmup",
            Self::FrozenSmallCohort => "frozen_small_cohort",
            Self::FrozenMissing => "frozen_missing",
            Self::IncreaseBlocked => "increase_blocked",
        }
    }
}

impl fmt::Display for Reason {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Proposed weight decision for one category in one window.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct Decision {
    /// Category identifier.
    pub id: String,
    /// Weight before this window (basis points).
    pub prior_bp: i64,
    /// Proposed weight after this window (basis points).
    pub next_bp: i64,
    /// Signed change `next_bp - prior_bp`.
    pub delta_bp: i64,
    /// Decision reason code.
    pub reason: Reason,
    /// Updated EWMA smoothed error (0 when frozen due to missing or thin data).
    pub smoothed_error_bp: i64,
}

/// Alias for [`Decision`] matching Go's `econ.Change`.
pub type Change = Decision;

/// Complete pure output of [`step`] for one closed window.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct StepResult {
    /// Policy version evaluated.
    pub policy_version: u64,
    /// Snapshot window end label.
    pub window_end: String,
    /// Canonical lowercase hex SHA-256 (`econ.input.v2`) identifying the inputs.
    pub input_hash: String,
    /// Per-category proposed weight decisions in policy order.
    #[serde(rename = "changes")]
    pub decisions: Vec<Decision>,
    /// Next controller memory state (does not mutate the caller's prior state).
    pub next: State,
}

/// Alias for [`StepResult`] matching Go's `econ.Candidate`.
pub type Candidate = StepResult;

/// Errors returned by [`Policy::validate`], [`State::new`], and [`step`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum ControllerError {
    /// Policy failed validation.
    InvalidPolicy,
    /// Prior state belongs to a different policy version.
    StalePolicy,
    /// Prior state has mismatched categories, out-of-bounds weight, or negative window count.
    InvalidState,
    /// Snapshot has empty `window_end` or out-of-range observation value/cohort.
    InvalidSnapshot,
    /// Exact integer arithmetic overflowed `i64`.
    Overflow,
}

impl fmt::Display for ControllerError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidPolicy => write!(f, "econ: invalid policy"),
            Self::StalePolicy => write!(f, "econ: state belongs to another policy version"),
            Self::InvalidState => write!(f, "econ: invalid controller state"),
            Self::InvalidSnapshot => write!(f, "econ: invalid snapshot"),
            Self::Overflow => write!(f, "econ: arithmetic overflow"),
        }
    }
}

impl core::error::Error for ControllerError {}

/// Purely evaluates one closed window according to CPS-006 (`internal/econ/controller.go`).
///
/// Equal inputs always yield equal decisions, next state, and canonical `input_hash`.
/// Neither `policy`, `prev`, nor `snapshot` is mutated.
pub fn step(
    policy: &Policy,
    prev: &State,
    snapshot: &Snapshot,
) -> Result<StepResult, ControllerError> {
    policy.validate()?;
    if prev.policy_version != policy.version {
        return Err(ControllerError::StalePolicy);
    }
    if prev.categories.len() != policy.categories.len() {
        return Err(ControllerError::InvalidState);
    }
    if snapshot.window_end.is_empty() {
        return Err(ControllerError::InvalidSnapshot);
    }
    for o in snapshot.observed.values() {
        if o.value_bp < 0 || o.value_bp > MAX_OBSERVED_BP || o.cohort < 0 {
            return Err(ControllerError::InvalidSnapshot);
        }
    }

    let t = policy.tuning;
    let mut next = prev.clone();
    let hash = input_hash(policy, prev, snapshot);
    let mut decisions = Vec::with_capacity(policy.categories.len());

    for c in &policy.categories {
        let mut cs = *prev
            .categories
            .get(&c.id)
            .ok_or(ControllerError::InvalidState)?;
        if cs.weight_bp < c.lower_bp || cs.weight_bp > c.upper_bp || cs.windows < 0 {
            return Err(ControllerError::InvalidState);
        }

        let mut ch = Decision {
            id: c.id.clone(),
            prior_bp: cs.weight_bp,
            next_bp: cs.weight_bp,
            delta_bp: 0,
            reason: Reason::FrozenMissing,
            smoothed_error_bp: 0,
        };

        if let Some(obs) = snapshot.observed.get(&c.id) {
            if obs.cohort < t.min_cohort {
                ch.reason = Reason::FrozenSmallCohort;
            } else {
                let e = c.direction.as_i64() * (c.target_bp - obs.value_bp);
                let smoothed = if cs.has_prev {
                    let a = mul_div_trunc(t.alpha_num, e, 1).ok_or(ControllerError::Overflow)?;
                    let b = mul_div_trunc(t.alpha_den - t.alpha_num, cs.prev_error_bp, 1)
                        .ok_or(ControllerError::Overflow)?;
                    let sum = add_checked(a, b).ok_or(ControllerError::Overflow)?;
                    sum / t.alpha_den
                } else {
                    e
                };
                cs.prev_error_bp = smoothed;
                cs.has_prev = true;
                cs.windows = cs.windows.saturating_add(1);
                ch.smoothed_error_bp = smoothed;

                if cs.windows < t.min_windows {
                    ch.reason = Reason::FrozenWarmup;
                } else {
                    let raw_delta = mul_div_trunc(c.gain_bp, smoothed, BP_SCALE)
                        .ok_or(ControllerError::Overflow)?;
                    let max_step = mul_div_trunc(cs.weight_bp, t.step_cap_bp, BP_SCALE)
                        .ok_or(ControllerError::Overflow)?;
                    let mut delta = raw_delta.clamp(-max_step, max_step);
                    ch.reason = Reason::Moved;

                    if smoothed.unsigned_abs() < (t.deadband_bp as u64) {
                        delta = 0;
                        ch.reason = Reason::HeldAtTarget;
                    }
                    if delta > 0 && (snapshot.paused || is_breached(c, snapshot)) {
                        delta = 0;
                        ch.reason = Reason::IncreaseBlocked;
                    }
                    let target =
                        add_checked(cs.weight_bp, delta).ok_or(ControllerError::Overflow)?;
                    let bounded = target.clamp(c.lower_bp, c.upper_bp);
                    if bounded != target {
                        ch.reason = Reason::Bounded;
                    }
                    ch.next_bp = bounded;
                    ch.delta_bp = bounded - cs.weight_bp;
                    if ch.delta_bp == 0 && ch.reason == Reason::Moved {
                        ch.reason = Reason::HeldAtTarget;
                    }
                    cs.weight_bp = bounded;
                }
            }
        }

        next.categories.insert(c.id.clone(), cs);
        decisions.push(ch);
    }

    Ok(StepResult {
        policy_version: policy.version,
        window_end: snapshot.window_end.clone(),
        input_hash: hash,
        decisions,
        next,
    })
}

fn is_breached(c: &CategoryPolicy, snapshot: &Snapshot) -> bool {
    c.guardrails
        .iter()
        .any(|g| snapshot.breached.get(g).copied().unwrap_or(false))
}

/// Computes the canonical `econ.input.v2` lowercase hex SHA-256 digest over policy,
/// prior state, and snapshot, byte-for-byte identical to Go's `econ.InputHash`.
pub fn input_hash(policy: &Policy, prev: &State, snapshot: &Snapshot) -> String {
    let mut h = Sha256::new();

    put_str(&mut h, "econ.input.v2");
    h.update(policy.version.to_be_bytes());

    let t = policy.tuning;
    put_i64(&mut h, t.step_cap_bp);
    put_i64(&mut h, t.deadband_bp);
    put_i64(&mut h, t.alpha_num);
    put_i64(&mut h, t.alpha_den);
    put_i64(&mut h, i64::from(t.min_windows));
    put_i64(&mut h, t.min_cohort);

    put_str(&mut h, &snapshot.window_end);
    put_flag(&mut h, snapshot.paused);

    // Note: intentionally no category count prefix, matching Go `econ.InputHash` v2.
    for c in &policy.categories {
        put_str(&mut h, &c.id);
        put_i64(&mut h, c.target_bp);
        put_i64(&mut h, c.direction.as_i64());
        put_i64(&mut h, c.gain_bp);
        put_i64(&mut h, c.lower_bp);
        put_i64(&mut h, c.upper_bp);
        put_i64(&mut h, c.guardrails.len() as i64);
        for g in &c.guardrails {
            put_str(&mut h, g);
        }

        let cs = prev.categories.get(&c.id).copied().unwrap_or_default();
        put_i64(&mut h, cs.weight_bp);
        put_i64(&mut h, cs.prev_error_bp);
        put_flag(&mut h, cs.has_prev);
        put_i64(&mut h, i64::from(cs.windows));

        match snapshot.observed.get(&c.id) {
            Some(o) => {
                put_flag(&mut h, true);
                put_i64(&mut h, o.value_bp);
                put_i64(&mut h, o.cohort);
            }
            None => {
                put_flag(&mut h, false);
                put_i64(&mut h, 0);
                put_i64(&mut h, 0);
            }
        }
    }

    // BTreeMap keys are already sorted in strictly ascending UTF-8 byte order (matching Go sort.Strings).
    let breached_true: Vec<&str> = snapshot
        .breached
        .iter()
        .filter_map(|(k, &v)| if v { Some(k.as_str()) } else { None })
        .collect();
    put_i64(&mut h, breached_true.len() as i64);
    for name in breached_true {
        put_str(&mut h, name);
    }

    hex_lower(&h.finalize())
}

fn put_i64(h: &mut Sha256, v: i64) {
    h.update(v.to_be_bytes());
}

fn put_str(h: &mut Sha256, s: &str) {
    put_i64(h, s.len() as i64);
    h.update(s.as_bytes());
}

fn put_flag(h: &mut Sha256, b: bool) {
    put_i64(h, i64::from(b));
}

fn hex_lower(bytes: &[u8]) -> String {
    const HEX: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(bytes.len() * 2);
    for &b in bytes {
        out.push(HEX[(b >> 4) as usize] as char);
        out.push(HEX[(b & 0x0f) as usize] as char);
    }
    out
}

/// Reports whether non-zero deltas alternate in sign at least `max_flips` times
/// (matching Go's `econ.Oscillating`).
pub fn oscillating(deltas: &[i64], max_flips: usize) -> bool {
    if max_flips == 0 {
        return false;
    }
    let mut flips = 0usize;
    let mut last = 0_i64;
    for &d in deltas {
        if d == 0 {
            continue;
        }
        if last != 0 && (d > 0) != (last > 0) {
            flips += 1;
        }
        last = d;
    }
    flips >= max_flips
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;
    use alloc::vec;
    use proptest::prelude::*;

    #[test]
    fn controller_error_is_core_error() {
        let errors = [
            ControllerError::InvalidPolicy,
            ControllerError::StalePolicy,
            ControllerError::InvalidState,
            ControllerError::InvalidSnapshot,
            ControllerError::Overflow,
        ];
        for e in errors {
            let dyn_err: &dyn core::error::Error = &e;
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    fn one_policy(mutator: impl FnOnce(&mut Policy)) -> Policy {
        let mut p = Policy {
            version: 1,
            tuning: Tuning::default_draft(),
            categories: vec![CategoryPolicy {
                id: "participation".into(),
                target_bp: 7000,
                direction: Direction::RaiseBelowTarget,
                gain_bp: 2000,
                lower_bp: 5000,
                upper_bp: 20000,
                guardrails: vec!["budget".into(), "disputes".into()],
            }],
        };
        mutator(&mut p);
        p.validate().expect("test policy must be valid");
        p
    }

    fn snap(day: &str, value_bp: i64, cohort: i64) -> Snapshot {
        let mut observed = BTreeMap::new();
        observed.insert("participation".into(), Observation { value_bp, cohort });
        Snapshot {
            window_end: day.into(),
            observed,
            breached: BTreeMap::new(),
            paused: false,
        }
    }

    #[test]
    fn worked_example_and_exact_input_hash() {
        let p = one_policy(|p| p.tuning.min_windows = 1);
        let st = State::new(&p).unwrap();
        let res = step(&p, &st, &snap("2026-12-01", 4000, 50)).unwrap();
        assert_eq!(
            res.input_hash,
            "ebc3be7d942f5ca9484a2d699aea74885ef7cb96ecdb1a66d627921be7aec298"
        );
        let d = &res.decisions[0];
        assert_eq!(d.prior_bp, 10000);
        assert_eq!(d.next_bp, 10500);
        assert_eq!(d.delta_bp, 500);
        assert_eq!(d.reason, Reason::Moved);
        assert_eq!(d.smoothed_error_bp, 3000);
    }

    #[test]
    fn warmup_then_moves() {
        let p = one_policy(|_| {});
        let mut st = State::new(&p).unwrap();
        for i in 1..=p.tuning.min_windows {
            let res = step(&p, &st, &snap("2026-12-01", 4000, 50)).unwrap();
            let want = if i == p.tuning.min_windows {
                Reason::Moved
            } else {
                Reason::FrozenWarmup
            };
            assert_eq!(res.decisions[0].reason, want);
            st = res.next;
        }
        assert_eq!(st.categories["participation"].weight_bp, 10500);
    }

    #[test]
    fn guardrails_and_pause_allow_falls_but_block_rises() {
        let p = one_policy(|p| p.tuning.min_windows = 1);
        let st = State::new(&p).unwrap();

        let mut fall = snap("2026-12-01", 9800, 50);
        fall.paused = true;
        fall.breached.insert("budget".into(), true);
        let res = step(&p, &st, &fall).unwrap();
        assert!(res.decisions[0].delta_bp < 0);
        assert_eq!(res.decisions[0].reason, Reason::Moved);
    }

    #[test]
    fn zero_rounded_move_reports_held_at_target() {
        let p = one_policy(|p| {
            p.tuning.min_windows = 1;
            p.categories[0].gain_bp = 1;
        });
        let st = State::new(&p).unwrap();
        let res = step(&p, &st, &snap("2026-12-01", 4000, 50)).unwrap();
        assert_eq!(res.decisions[0].delta_bp, 0);
        assert_eq!(res.decisions[0].reason, Reason::HeldAtTarget);
    }

    type PolicyMutator = fn(&mut Policy);

    #[test]
    fn policy_validation_rejects_invalid_configs() {
        let base = one_policy(|_| {});
        let cases: [(&str, PolicyMutator); 10] = [
            ("no categories", |p| p.categories.clear()),
            ("duplicate id", |p| {
                p.categories.push(p.categories[0].clone())
            }),
            ("unsorted", |p| {
                let mut c = p.categories[0].clone();
                c.id = "a".into();
                p.categories.push(c);
            }),
            ("lower too small for step cap", |p| {
                p.categories[0].lower_bp = 19;
            }),
            ("upper over hard max", |p| {
                p.categories[0].upper_bp = HARD_MAX_WEIGHT_BP + 1;
            }),
            ("alpha num zero", |p| p.tuning.alpha_num = 0),
            ("alpha num > den", |p| p.tuning.alpha_num = 16),
            ("min windows zero", |p| p.tuning.min_windows = 0),
            ("min cohort zero", |p| p.tuning.min_cohort = 0),
            ("empty guardrail", |p| {
                p.categories[0].guardrails = vec!["".into()];
            }),
        ];
        for (name, f) in cases {
            let mut p = base.clone();
            f(&mut p);
            assert_eq!(
                p.validate(),
                Err(ControllerError::InvalidPolicy),
                "{name} must fail validation"
            );
        }
    }

    #[test]
    fn oscillating_detection() {
        assert!(oscillating(&[100, -100, 100, -100], 3));
        assert!(!oscillating(&[100, 0, 100, 0], 1));
        assert!(!oscillating(&[100, -100], 0));
    }

    #[test]
    fn input_hash_covers_every_policy_field_under_reused_version() {
        let p = one_policy(|_| {});
        let st = State::new(&p).unwrap();
        let s = snap("2026-12-01", 4000, 50);
        let base = input_hash(&p, &st, &s);
        let muts: [(&str, PolicyMutator); 10] = [
            ("target", |p| p.categories[0].target_bp = 1000),
            ("gain", |p| p.categories[0].gain_bp = 1),
            ("bounds", |p| p.categories[0].upper_bp = 19000),
            ("direction", |p| {
                p.categories[0].direction = Direction::RaiseAboveTarget;
            }),
            ("guardrail", |p| {
                p.categories[0].guardrails = vec!["budget".into()];
            }),
            ("step_cap", |p| p.tuning.step_cap_bp = 400),
            ("deadband", |p| p.tuning.deadband_bp = 100),
            ("alpha", |p| p.tuning.alpha_num = 3),
            ("warmup", |p| p.tuning.min_windows = 3),
            ("cohort", |p| p.tuning.min_cohort = 10),
        ];
        for (name, f) in muts {
            let mut q = p.clone();
            f(&mut q);
            q.validate().unwrap();
            assert_ne!(
                input_hash(&q, &st, &s),
                base,
                "{name} did not change input_hash"
            );
        }
    }

    #[test]
    fn step_refuses_stale_or_invalid_inputs_and_handles_365_day_extremes() {
        let p = one_policy(|_| {});
        let st = State::new(&p).unwrap();

        let mut stale = st.clone();
        stale.policy_version += 1;
        assert_eq!(
            step(&p, &stale, &snap("d", 1, 50)),
            Err(ControllerError::StalePolicy)
        );
        assert_eq!(
            step(&p, &st, &Snapshot::default()),
            Err(ControllerError::InvalidSnapshot)
        );
        assert_eq!(
            step(&p, &st, &snap("d", -1, 50)),
            Err(ControllerError::InvalidSnapshot)
        );
        assert_eq!(
            step(&p, &st, &snap("d", MAX_OBSERVED_BP + 1, 50)),
            Err(ControllerError::InvalidSnapshot)
        );
        let mut bad_state = st.clone();
        bad_state
            .categories
            .get_mut("participation")
            .unwrap()
            .weight_bp = p.categories[0].upper_bp + 1;
        assert_eq!(
            step(&p, &bad_state, &snap("d", 1, 50)),
            Err(ControllerError::InvalidState)
        );

        // 365 days of alternating extremes stay bounded and trigger oscillation detection.
        let p_fast = one_policy(|p| {
            p.tuning.min_windows = 1;
            p.tuning.alpha_num = 15;
        });
        let mut cur = State::new(&p_fast).unwrap();
        let mut deltas = Vec::with_capacity(365);
        for day in 0..365 {
            let v = if day % 2 == 1 { MAX_OBSERVED_BP } else { 0 };
            let res = step(&p_fast, &cur, &snap("d", v, 50)).unwrap();
            let d = &res.decisions[0];
            assert!(d.next_bp >= p_fast.categories[0].lower_bp);
            assert!(d.next_bp <= p_fast.categories[0].upper_bp);
            deltas.push(d.delta_bp);
            cur = res.next;
        }
        assert!(oscillating(&deltas, 10));
    }

    proptest! {
        #[test]
        fn prop_step_respects_bounds_step_cap_and_guardrails(
            value_bp in 0_i64..=MAX_OBSERVED_BP,
            cohort in 0_i64..=100_i64,
            prior_weight in 5000_i64..=20000_i64,
            prev_error in -MAX_OBSERVED_BP..=MAX_OBSERVED_BP,
            has_prev in any::<bool>(),
            windows in 0_i32..=20_i32,
            paused in any::<bool>(),
            breached_g in any::<bool>(),
        ) {
            let p = one_policy(|p| p.categories[0].gain_bp = MAX_GAIN_BP);
            let mut cats = BTreeMap::new();
            cats.insert("participation".into(), CategoryState {
                weight_bp: prior_weight,
                prev_error_bp: prev_error,
                has_prev,
                windows,
            });
            let st = State { policy_version: p.version, categories: cats };
            let mut s = snap("2026-12-01", value_bp, cohort);
            s.paused = paused;
            s.breached.insert("budget".into(), breached_g);

            let res = step(&p, &st, &s).expect("valid inputs must succeed");
            let d = &res.decisions[0];
            let cat = &p.categories[0];

            prop_assert!(d.next_bp >= cat.lower_bp && d.next_bp <= cat.upper_bp);
            prop_assert_eq!(d.next_bp - d.prior_bp, d.delta_bp);
            let max_step = d.prior_bp * p.tuning.step_cap_bp / BP_SCALE;
            prop_assert!(d.delta_bp.abs() <= max_step);
            if paused || breached_g {
                prop_assert!(d.delta_bp <= 0, "weight must never rise under pause or guardrail breach");
            }
            if matches!(d.reason, Reason::FrozenMissing | Reason::FrozenSmallCohort | Reason::FrozenWarmup) {
                prop_assert_eq!(d.delta_bp, 0);
            }
            prop_assert_eq!(res.next.categories["participation"].weight_bp, d.next_bp);
        }

        #[test]
        fn prop_step_handles_raise_above_target_and_extreme_prev_error(
            direction_above in any::<bool>(),
            value_bp in 0_i64..=MAX_OBSERVED_BP,
            cohort in 0_i64..=100_i64,
            prior_weight in 5000_i64..=20000_i64,
            prev_error in prop_oneof![
                any::<i64>(),
                Just(i64::MIN),
                Just(i64::MAX),
                -MAX_OBSERVED_BP..=MAX_OBSERVED_BP,
            ],
            has_prev in any::<bool>(),
            windows in 0_i32..=20_i32,
            paused in any::<bool>(),
            breached_g in any::<bool>(),
        ) {
            let dir = if direction_above {
                Direction::RaiseAboveTarget
            } else {
                Direction::RaiseBelowTarget
            };
            let p = one_policy(|p| {
                p.categories[0].direction = dir;
                p.categories[0].gain_bp = MAX_GAIN_BP;
            });
            let mut cats = BTreeMap::new();
            cats.insert("participation".into(), CategoryState {
                weight_bp: prior_weight,
                prev_error_bp: prev_error,
                has_prev,
                windows,
            });
            let st = State { policy_version: p.version, categories: cats };
            let mut s = snap("2026-12-01", value_bp, cohort);
            s.paused = paused;
            s.breached.insert("budget".into(), breached_g);

            match step(&p, &st, &s) {
                Ok(res) => {
                    let d = &res.decisions[0];
                    let cat = &p.categories[0];
                    prop_assert!(d.next_bp >= cat.lower_bp && d.next_bp <= cat.upper_bp);
                    prop_assert_eq!(d.next_bp - d.prior_bp, d.delta_bp);
                    let max_step = d.prior_bp * p.tuning.step_cap_bp / BP_SCALE;
                    prop_assert!(d.delta_bp.abs() <= max_step);
                    if paused || breached_g {
                        prop_assert!(d.delta_bp <= 0);
                    }
                    if !has_prev && cohort >= p.tuning.min_cohort {
                        let expected_err = dir.as_i64() * (cat.target_bp - value_bp);
                        prop_assert_eq!(d.smoothed_error_bp, expected_err);
                    }
                }
                Err(ControllerError::Overflow) => {
                    // Only possible when extreme prev_error_bp overflows exact EWMA or raw_delta math.
                    prop_assert!(has_prev && cohort >= p.tuning.min_cohort);
                }
                Err(other) => prop_assert!(false, "unexpected error: {other:?}"),
            }
        }

        #[test]
        fn prop_zero_step_cap_always_holds_weight_unchanged(
            direction_above in any::<bool>(),
            value_bp in 0_i64..=MAX_OBSERVED_BP,
            cohort in 20_i64..=100_i64,
            prior_weight in 5000_i64..=20000_i64,
            windows in 7_i32..=30_i32,
        ) {
            let p = one_policy(|p| {
                p.tuning.step_cap_bp = 0;
                p.categories[0].direction = if direction_above {
                    Direction::RaiseAboveTarget
                } else {
                    Direction::RaiseBelowTarget
                };
            });
            let mut cats = BTreeMap::new();
            cats.insert("participation".into(), CategoryState {
                weight_bp: prior_weight,
                prev_error_bp: 0,
                has_prev: false,
                windows,
            });
            let st = State { policy_version: p.version, categories: cats };
            let res = step(&p, &st, &snap("2026-12-01", value_bp, cohort))
                .expect("zero step cap policy must succeed");
            let d = &res.decisions[0];
            prop_assert_eq!(d.delta_bp, 0);
            prop_assert_eq!(d.next_bp, prior_weight);
            prop_assert_eq!(d.reason, Reason::HeldAtTarget);
        }
    }
}
