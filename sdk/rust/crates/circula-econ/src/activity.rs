//! Owner-directed activity weighting (2026-12-16 direction; draft, no default policy).
//!
//! Exact Rust port of `internal/econ/activity.go`, enforcing every ordinal invariant:
//! - Listings carry strictly lower weight than purchases and sales (`0 <= listing_weight < trade_weight`)
//!   and never earn the counterparty or unique-item bonus.
//! - Purchases and sales carry identical medium weight (`trade_weight`).
//! - Trading with an additional unique counterparty adds `new_counterparty_bonus > 0`.
//! - Trading a unique item (in accepted trades only, never listings) adds `unique_item_bonus > 0`.
//! - Repeated trades with the same counterparty decay multiplicatively by `repeat_decay_num / repeat_decay_den`
//!   (truncated toward zero) and add zero points past `max_repeats_counted`.
//! - Listings beyond `max_listings_counted` add zero points and are reported as `capped_listings`.

use alloc::collections::{BTreeMap, BTreeSet};
use alloc::string::String;
use core::fmt;

use serde::{Deserialize, Serialize};

use crate::arith::{add_checked, mul_div_trunc};

/// Upper bound on every policy weight, bonus, and decay denominator (`2^31 - 1`).
pub const MAX_POLICY_VALUE: i64 = (1_i64 << 31) - 1;

/// Upper bound on `max_repeats_counted` (`2^20`).
pub const MAX_REPEATS_CAP: i64 = 1_i64 << 20;

/// Upper bound on `max_listings_counted` (`2^20`).
pub const MAX_LISTINGS_CAP: i64 = 1_i64 << 20;

/// Kind of recorded activity event.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ActivityKind {
    /// Member posted a listing (`counterparty` must be empty).
    Listing,
    /// Member completed a purchase (`counterparty` must be non-empty).
    Purchase,
    /// Member completed a sale (`counterparty` must be non-empty).
    Sale,
}

/// One recorded member action supplied in time order.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct ActivityEvent {
    /// Event kind (`Listing`, `Purchase`, or `Sale`).
    pub kind: ActivityKind,
    /// Acting member identifier.
    pub member: String,
    /// Counterparty identifier (must be empty for `Listing`, non-empty for `Purchase`/`Sale`).
    pub counterparty: String,
    /// Listed or traded item identifier (must be non-empty).
    pub item: String,
}

/// Owner-supplied activity weighting parameters.
///
/// Intentionally does NOT implement `Default`: every numeric weight must be explicitly supplied
/// by governance/owner policy.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct ActivityPolicy {
    /// Required policy version label recorded in every [`ScoreBreakdown`].
    pub version: String,
    /// Points per counted listing (`0 <= listing_weight < trade_weight`).
    pub listing_weight: i64,
    /// Base points per purchase or sale (`1 <= trade_weight <= MAX_POLICY_VALUE`).
    pub trade_weight: i64,
    /// One-off points for each new counterparty (`1..=MAX_POLICY_VALUE`).
    pub new_counterparty_bonus: i64,
    /// One-off points for each unique traded item (`1..=MAX_POLICY_VALUE`).
    pub unique_item_bonus: i64,
    /// Repeat decay numerator (`0 < repeat_decay_num < repeat_decay_den`).
    pub repeat_decay_num: i64,
    /// Repeat decay denominator (`1..=MAX_POLICY_VALUE`).
    pub repeat_decay_den: i64,
    /// Maximum repeat trades counted per counterparty (`0..=MAX_REPEATS_CAP`).
    pub max_repeats_counted: i64,
    /// Maximum listings counted in one scoring window (`1..=MAX_LISTINGS_CAP`).
    pub max_listings_counted: i64,
}

/// Validation failure naming the first invalid [`ActivityPolicy`] field.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub struct ActivityPolicyError {
    /// Go-compatible field name (`"Version"`, `"ListingWeight"`, etc.).
    pub field: &'static str,
    /// Human-readable validation failure reason.
    pub reason: &'static str,
}

impl fmt::Display for ActivityPolicyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "econ: activity policy: {} {}", self.field, self.reason)
    }
}

impl core::error::Error for ActivityPolicyError {}

impl ActivityPolicy {
    /// Validates every ordinal constraint and overflow bound in exact Go order.
    pub fn validate(&self) -> Result<(), ActivityPolicyError> {
        let bad =
            |field: &'static str, reason: &'static str| Err(ActivityPolicyError { field, reason });
        if self.version.is_empty() {
            return bad("Version", "is empty");
        }
        if self.listing_weight < 0 || self.listing_weight > MAX_POLICY_VALUE {
            return bad("ListingWeight", "out of range");
        }
        if self.trade_weight < 1 || self.trade_weight > MAX_POLICY_VALUE {
            return bad("TradeWeight", "out of range");
        }
        if self.listing_weight >= self.trade_weight {
            return bad("ListingWeight", "must be below TradeWeight");
        }
        if self.new_counterparty_bonus < 1 || self.new_counterparty_bonus > MAX_POLICY_VALUE {
            return bad("NewCounterpartyBonus", "must be in [1, bound]");
        }
        if self.unique_item_bonus < 1 || self.unique_item_bonus > MAX_POLICY_VALUE {
            return bad("UniqueItemBonus", "must be in [1, bound]");
        }
        if self.repeat_decay_den < 1 || self.repeat_decay_den > MAX_POLICY_VALUE {
            return bad("RepeatDecayDen", "out of range");
        }
        if self.repeat_decay_num < 1 || self.repeat_decay_num >= self.repeat_decay_den {
            return bad("RepeatDecayNum", "must satisfy 0 < Num < Den");
        }
        if self.max_repeats_counted < 0 || self.max_repeats_counted > MAX_REPEATS_CAP {
            return bad("MaxRepeatsCounted", "out of range");
        }
        if self.max_listings_counted < 1 || self.max_listings_counted > MAX_LISTINGS_CAP {
            return bad("MaxListingsCounted", "must be in [1, cap]");
        }
        Ok(())
    }
}

/// Complete itemized breakdown of a member's activity score.
///
/// Identity: `total == listing_points + trade_points + counterparty_bonus + item_bonus`.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct ScoreBreakdown {
    /// Policy version label used to compute this breakdown.
    pub policy_version: String,

    /// Total accepted listings by the scored member (counted + capped).
    pub listings: i64,
    /// Listings beyond `max_listings_counted`, worth zero points.
    pub capped_listings: i64,
    /// `(listings - capped_listings) * listing_weight`.
    pub listing_points: i64,

    /// Total accepted purchases and sales by the scored member.
    pub trades: i64,
    /// Sum of effective trade points after repeat decay and cap.
    pub trade_points: i64,

    /// Repeat trades with an already-seen counterparty within `max_repeats_counted`.
    pub repeat_trades: i64,
    /// Repeat trades beyond `max_repeats_counted`, worth zero points.
    pub capped_trades: i64,
    /// Total trade points withheld from repeat trades (`trade_weight - effective`).
    pub decayed_points: i64,

    /// Count of distinct counterparties traded with.
    pub unique_counterparties: i64,
    /// `unique_counterparties * new_counterparty_bonus`.
    pub counterparty_bonus: i64,

    /// Distinct items appearing in accepted purchases and sales (listings excluded).
    pub unique_items: i64,
    /// `unique_items * unique_item_bonus`.
    pub item_bonus: i64,

    /// Trades where `counterparty == member`, earning zero points.
    pub self_trades_rejected: i64,
    /// Valid events whose `member` differs from the scored member.
    pub ignored_events: i64,

    /// Total score (`listing_points + trade_points + counterparty_bonus + item_bonus`).
    pub total: i64,
}

/// Errors returned by [`score`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum ActivityError {
    /// Supplied [`ActivityPolicy`] failed validation.
    InvalidPolicy(ActivityPolicyError),
    /// Scored member ID was empty or an event was malformed.
    InvalidEvent {
        /// Zero-based index of the malformed event, or `None` if `member` itself was empty.
        index: Option<usize>,
        /// Validation failure detail.
        reason: &'static str,
    },
    /// Score accumulation overflowed `i64`.
    Overflow,
}

impl From<ActivityPolicyError> for ActivityError {
    fn from(e: ActivityPolicyError) -> Self {
        Self::InvalidPolicy(e)
    }
}

impl fmt::Display for ActivityError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidPolicy(e) => write!(f, "{e}"),
            Self::InvalidEvent {
                index: Some(i),
                reason,
            } => write!(f, "econ: invalid activity event: event {i}: {reason}"),
            Self::InvalidEvent {
                index: None,
                reason,
            } => write!(f, "econ: invalid activity event: {reason}"),
            Self::Overflow => write!(f, "econ: arithmetic overflow"),
        }
    }
}

impl core::error::Error for ActivityError {}

#[derive(Debug, Clone, Copy)]
struct CpState {
    trades: i64,
    last: i64,
}

fn validate_event(ev: &ActivityEvent) -> Result<(), &'static str> {
    if ev.member.is_empty() {
        return Err("member is empty");
    }
    if ev.item.is_empty() {
        return Err("item is empty");
    }
    match ev.kind {
        ActivityKind::Listing => {
            if !ev.counterparty.is_empty() {
                return Err("listing must not have a counterparty");
            }
        }
        ActivityKind::Purchase | ActivityKind::Sale => {
            if ev.counterparty.is_empty() {
                return Err("trade needs a counterparty");
            }
        }
    }
    Ok(())
}

/// Computes `member`'s [`ScoreBreakdown`] from time-ordered `events` under `policy`.
///
/// Every event (including events for other members) is validated before scoring so malformed
/// input is never silently skipped.
pub fn score(
    policy: &ActivityPolicy,
    member: &str,
    events: &[ActivityEvent],
) -> Result<ScoreBreakdown, ActivityError> {
    policy.validate()?;
    if member.is_empty() {
        return Err(ActivityError::InvalidEvent {
            index: None,
            reason: "scored member is empty",
        });
    }
    for (i, ev) in events.iter().enumerate() {
        if let Err(reason) = validate_event(ev) {
            return Err(ActivityError::InvalidEvent {
                index: Some(i),
                reason,
            });
        }
    }

    let mut b = ScoreBreakdown {
        policy_version: policy.version.clone(),
        ..ScoreBreakdown::default()
    };
    let mut counterparties: BTreeMap<&str, CpState> = BTreeMap::new();
    let mut items: BTreeSet<&str> = BTreeSet::new();

    for ev in events {
        if ev.member != member {
            b.ignored_events += 1;
            continue;
        }
        if ev.kind == ActivityKind::Listing {
            b.listings += 1;
            if b.listings - b.capped_listings > policy.max_listings_counted {
                b.capped_listings += 1;
                continue;
            }
            b.listing_points = add_checked(b.listing_points, policy.listing_weight)
                .ok_or(ActivityError::Overflow)?;
        } else {
            if ev.counterparty == member {
                b.self_trades_rejected += 1;
                continue;
            }
            let eff = if let Some(st) = counterparties.get_mut(ev.counterparty.as_str()) {
                let eff = repeat_points(policy, st, &mut b)?;
                st.trades += 1;
                st.last = eff;
                eff
            } else {
                b.unique_counterparties += 1;
                b.counterparty_bonus =
                    add_checked(b.counterparty_bonus, policy.new_counterparty_bonus)
                        .ok_or(ActivityError::Overflow)?;
                let eff = policy.trade_weight;
                counterparties.insert(
                    ev.counterparty.as_str(),
                    CpState {
                        trades: 1,
                        last: eff,
                    },
                );
                eff
            };
            b.trades += 1;
            b.trade_points = add_checked(b.trade_points, eff).ok_or(ActivityError::Overflow)?;

            // Only accepted trades count toward unique items; listings never earn item bonus.
            if items.insert(ev.item.as_str()) {
                b.unique_items += 1;
                b.item_bonus = add_checked(b.item_bonus, policy.unique_item_bonus)
                    .ok_or(ActivityError::Overflow)?;
            }
        }
    }

    let mut total = 0_i64;
    for part in [
        b.listing_points,
        b.trade_points,
        b.counterparty_bonus,
        b.item_bonus,
    ] {
        total = add_checked(total, part).ok_or(ActivityError::Overflow)?;
    }
    b.total = total;
    Ok(b)
}

fn repeat_points(
    policy: &ActivityPolicy,
    st: &CpState,
    b: &mut ScoreBreakdown,
) -> Result<i64, ActivityError> {
    if st.trades > policy.max_repeats_counted {
        b.capped_trades += 1;
        b.decayed_points =
            add_checked(b.decayed_points, policy.trade_weight).ok_or(ActivityError::Overflow)?;
        return Ok(0);
    }
    b.repeat_trades += 1;
    let eff = mul_div_trunc(st.last, policy.repeat_decay_num, policy.repeat_decay_den)
        .ok_or(ActivityError::Overflow)?;
    b.decayed_points =
        add_checked(b.decayed_points, policy.trade_weight - eff).ok_or(ActivityError::Overflow)?;
    Ok(eff)
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::format;
    use alloc::string::ToString;
    use alloc::vec;
    use alloc::vec::Vec;
    use proptest::prelude::*;

    #[test]
    fn activity_errors_are_core_errors() {
        let policy_err = ActivityPolicyError {
            field: "Version",
            reason: "required",
        };
        let errors: [&dyn core::error::Error; 4] = [
            &policy_err,
            &ActivityError::InvalidPolicy(policy_err),
            &ActivityError::InvalidEvent {
                index: Some(0),
                reason: "malformed",
            },
            &ActivityError::Overflow,
        ];
        for dyn_err in errors {
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    fn fixture_policy() -> ActivityPolicy {
        ActivityPolicy {
            version: "fixture".into(),
            listing_weight: 1,
            trade_weight: 10,
            new_counterparty_bonus: 5,
            unique_item_bonus: 2,
            repeat_decay_num: 1,
            repeat_decay_den: 2,
            max_repeats_counted: 2,
            max_listings_counted: 5,
        }
    }

    fn listing(member: &str, item: &str) -> ActivityEvent {
        ActivityEvent {
            kind: ActivityKind::Listing,
            member: member.into(),
            counterparty: String::new(),
            item: item.into(),
        }
    }

    fn trade(kind: ActivityKind, member: &str, cp: &str, item: &str) -> ActivityEvent {
        ActivityEvent {
            kind,
            member: member.into(),
            counterparty: cp.into(),
            item: item.into(),
        }
    }

    #[test]
    fn worked_example_matches_go_exactly() {
        let p = fixture_policy();
        let evs = vec![
            listing("a", "x"),
            trade(ActivityKind::Purchase, "a", "b", "y"),
            trade(ActivityKind::Sale, "a", "b", "y"),
            trade(ActivityKind::Purchase, "a", "c", "z"),
            trade(ActivityKind::Sale, "a", "a", "x"),
            trade(ActivityKind::Sale, "b", "a", "q"),
        ];
        let b = score(&p, "a", &evs).unwrap();
        assert_eq!(
            b,
            ScoreBreakdown {
                policy_version: "fixture".into(),
                listings: 1,
                capped_listings: 0,
                listing_points: 1,
                trades: 3,
                trade_points: 25,
                repeat_trades: 1,
                capped_trades: 0,
                decayed_points: 5,
                unique_counterparties: 2,
                counterparty_bonus: 10,
                unique_items: 2,
                item_bonus: 4,
                self_trades_rejected: 1,
                ignored_events: 1,
                total: 40,
            }
        );
    }

    type ActivityPolicyMutator = fn(&mut ActivityPolicy);

    #[test]
    fn policy_validation_matches_go_ordinals() {
        let base = fixture_policy();
        assert!(base.validate().is_ok());

        let invalid_mutators: [(&str, ActivityPolicyMutator); 20] = [
            ("listing == trade", |p| p.listing_weight = p.trade_weight),
            ("listing > trade", |p| p.listing_weight = p.trade_weight + 1),
            ("zero cp bonus", |p| p.new_counterparty_bonus = 0),
            ("neg cp bonus", |p| p.new_counterparty_bonus = -1),
            ("zero item bonus", |p| p.unique_item_bonus = 0),
            ("decay num zero", |p| p.repeat_decay_num = 0),
            ("decay == 1", |p| p.repeat_decay_num = p.repeat_decay_den),
            ("decay > 1", |p| p.repeat_decay_num = p.repeat_decay_den + 1),
            ("decay den zero", |p| {
                p.repeat_decay_den = 0;
                p.repeat_decay_num = 0;
            }),
            ("neg listing weight", |p| p.listing_weight = -1),
            ("zero trade weight", |p| {
                p.listing_weight = 0;
                p.trade_weight = 0;
            }),
            ("empty version", |p| p.version.clear()),
            ("trade > bound", |p| p.trade_weight = MAX_POLICY_VALUE + 1),
            ("bonus > bound", |p| {
                p.new_counterparty_bonus = MAX_POLICY_VALUE + 1;
            }),
            ("den > bound", |p| p.repeat_decay_den = MAX_POLICY_VALUE + 1),
            ("neg repeat cap", |p| p.max_repeats_counted = -1),
            ("repeat cap > bound", |p| {
                p.max_repeats_counted = MAX_REPEATS_CAP + 1;
            }),
            ("listing cap 0", |p| p.max_listings_counted = 0),
            ("listing cap neg", |p| p.max_listings_counted = -1),
            ("listing cap > bound", |p| {
                p.max_listings_counted = MAX_LISTINGS_CAP + 1;
            }),
        ];
        for (name, f) in invalid_mutators {
            let mut p = base.clone();
            f(&mut p);
            assert!(p.validate().is_err(), "{name} must be rejected");
        }

        // Zero listing weight, zero repeat cap, listing cap 1 are valid boundaries.
        let mut edge = base;
        edge.listing_weight = 0;
        edge.max_repeats_counted = 0;
        edge.max_listings_counted = 1;
        assert!(edge.validate().is_ok());
    }

    #[test]
    fn listings_never_earn_item_bonus_and_cap_enforced() {
        let p = ActivityPolicy {
            version: "cap".into(),
            listing_weight: 2,
            trade_weight: 10,
            new_counterparty_bonus: 1,
            unique_item_bonus: 50,
            repeat_decay_num: 1,
            repeat_decay_den: 2,
            max_repeats_counted: 2,
            max_listings_counted: 3,
        };
        let evs: Vec<ActivityEvent> = (0..5).map(|i| listing("a", &format!("item-{i}"))).collect();
        let b = score(&p, "a", &evs).unwrap();
        assert_eq!(b.listings, 5);
        assert_eq!(b.capped_listings, 2);
        assert_eq!(b.listing_points, 6);
        assert_eq!(b.unique_items, 0);
        assert_eq!(b.item_bonus, 0);
        assert_eq!(b.total, 6);
    }

    #[test]
    fn invalid_events_rejected_even_for_other_members() {
        let p = fixture_policy();
        assert!(matches!(
            score(&p, "", &[]),
            Err(ActivityError::InvalidEvent { index: None, .. })
        ));
        let bad = [
            ActivityEvent {
                kind: ActivityKind::Listing,
                member: String::new(),
                counterparty: String::new(),
                item: "x".into(),
            },
            ActivityEvent {
                kind: ActivityKind::Listing,
                member: "b".into(),
                counterparty: String::new(),
                item: String::new(),
            },
            ActivityEvent {
                kind: ActivityKind::Listing,
                member: "b".into(),
                counterparty: "c".into(),
                item: "x".into(),
            },
            ActivityEvent {
                kind: ActivityKind::Purchase,
                member: "b".into(),
                counterparty: String::new(),
                item: "x".into(),
            },
        ];
        for ev in bad {
            assert!(matches!(
                score(&p, "a", &[ev]),
                Err(ActivityError::InvalidEvent { index: Some(0), .. })
            ));
        }
    }

    #[test]
    fn purchase_equals_sale_and_repeat_decay_per_counterparty() {
        let p = fixture_policy();
        let buy = score(&p, "a", &[trade(ActivityKind::Purchase, "a", "b", "x")]).unwrap();
        let sell = score(&p, "a", &[trade(ActivityKind::Sale, "a", "b", "x")]).unwrap();
        assert_eq!(buy.total, sell.total);

        // b, c, b: second b decays to 5, c is fresh 10.
        let mix = score(
            &p,
            "a",
            &[
                trade(ActivityKind::Purchase, "a", "b", "x"),
                trade(ActivityKind::Purchase, "a", "c", "x"),
                trade(ActivityKind::Purchase, "a", "b", "x"),
            ],
        )
        .unwrap();
        assert_eq!(mix.repeat_trades, 1);
        assert_eq!(mix.unique_counterparties, 2);
        assert_eq!(mix.trade_points, 10 + 10 + 5);
    }

    fn valid_policy_strategy() -> impl Strategy<Value = ActivityPolicy> {
        (
            0_i64..=100_i64,
            1_i64..=500_i64,
            1_i64..=100_i64,
            1_i64..=100_i64,
            2_i64..=20_i64,
            0_i64..=10_i64,
            1_i64..=10_i64,
        )
            .prop_flat_map(|(lw, tw_delta, cb, ub, den, max_rep, max_list)| {
                let tw = lw + tw_delta;
                (1_i64..den).prop_map(move |num| ActivityPolicy {
                    version: "prop".into(),
                    listing_weight: lw,
                    trade_weight: tw,
                    new_counterparty_bonus: cb,
                    unique_item_bonus: ub,
                    repeat_decay_num: num,
                    repeat_decay_den: den,
                    max_repeats_counted: max_rep,
                    max_listings_counted: max_list,
                })
            })
    }

    proptest! {
        #[test]
        fn prop_activity_diminishing_returns_and_listing_cap(
            p in valid_policy_strategy(),
            n_listings in 0usize..25,
            n_repeats in 1usize..12,
        ) {
            // Listing cap invariant: listing points == min(n, cap) * listing_weight, zero item bonus.
            let lst_evs: Vec<ActivityEvent> = (0..n_listings)
                .map(|i| listing("a", &format!("item-{i}")))
                .collect();
            let lb = score(&p, "a", &lst_evs).unwrap();
            let counted = (n_listings as i64).min(p.max_listings_counted);
            prop_assert_eq!(lb.listings, n_listings as i64);
            prop_assert_eq!(lb.capped_listings, (n_listings as i64) - counted);
            prop_assert_eq!(lb.listing_points, counted * p.listing_weight);
            prop_assert_eq!(lb.item_bonus, 0);
            prop_assert_eq!(lb.unique_items, 0);
            prop_assert_eq!(lb.total, lb.listing_points);

            // Diminishing returns invariant: marginal points of repeat trades are non-increasing,
            // strictly below first trade, and zero beyond max_repeats_counted.
            let mut marginals = Vec::with_capacity(n_repeats);
            let mut prev_tp = 0_i64;
            for k in 1..=n_repeats {
                let evs: Vec<ActivityEvent> = (0..k)
                    .map(|_| trade(ActivityKind::Purchase, "a", "b", "x"))
                    .collect();
                let b = score(&p, "a", &evs).unwrap();
                prop_assert_eq!(b.total, b.listing_points + b.trade_points + b.counterparty_bonus + b.item_bonus);
                prop_assert_eq!(b.repeat_trades + b.capped_trades + b.unique_counterparties, b.trades);
                marginals.push(b.trade_points - prev_tp);
                prev_tp = b.trade_points;
            }
            prop_assert_eq!(marginals[0], p.trade_weight);
            for i in 1..marginals.len() {
                prop_assert!(marginals[i] < marginals[0]);
                prop_assert!(marginals[i] <= marginals[i - 1]);
                if (i as i64) > p.max_repeats_counted {
                    prop_assert_eq!(marginals[i], 0);
                }
            }

            // Distinct counterparties strictly outscore repeated trades with one counterparty (for n >= 2).
            if n_repeats >= 2 {
                let distinct: Vec<ActivityEvent> = (0..n_repeats)
                    .map(|i| trade(ActivityKind::Purchase, "a", &format!("cp-{i}"), "x"))
                    .collect();
                let repeat: Vec<ActivityEvent> = (0..n_repeats)
                    .map(|_| trade(ActivityKind::Purchase, "a", "cp-0", "x"))
                    .collect();
                let d_score = score(&p, "a", &distinct).unwrap();
                let r_score = score(&p, "a", &repeat).unwrap();
                prop_assert!(d_score.total > r_score.total);
            }
        }
    }
}
