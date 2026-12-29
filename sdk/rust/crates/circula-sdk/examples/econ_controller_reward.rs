//! Adaptive controller, exact reward cap precedence, period budget lifecycle,
//! and activity weighting (CPS-005, CPS-006, CPS-007).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example econ_controller_reward`.
//! Uses exact integer arithmetic only; zero floating-point operations are involved.

use std::collections::BTreeMap;

use circula_sdk::econ::activity::{score, ActivityEvent, ActivityKind, ActivityPolicy};
use circula_sdk::econ::budget::{Budget, BudgetError};
use circula_sdk::econ::controller::{
    input_hash, step, CategoryPolicy, Direction, Observation, Policy, Reason, Snapshot, State,
    Tuning,
};
use circula_sdk::econ::reward::{compute_reward, Binding, RewardInput};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    // 1. CPS-006 adaptive controller step and canonical econ.input.v2 SHA-256 hash.
    let policy = Policy {
        version: 1,
        tuning: Tuning {
            step_cap_bp: 500,
            deadband_bp: 200,
            alpha_num: 2,
            alpha_den: 15,
            min_windows: 1,
            min_cohort: 20,
        },
        categories: vec![CategoryPolicy {
            id: "participation".into(),
            target_bp: 7_000,
            direction: Direction::RaiseBelowTarget,
            gain_bp: 2_000,
            lower_bp: 5_000,
            upper_bp: 20_000,
            guardrails: vec!["budget".into()],
        }],
    };
    let prior = State::new(&policy)?;

    let mut observed = BTreeMap::new();
    observed.insert(
        "participation".into(),
        Observation {
            value_bp: 4_000,
            cohort: 50,
        },
    );
    let snapshot_1 = Snapshot {
        window_end: "2026-12-01".into(),
        observed: observed.clone(),
        breached: BTreeMap::new(),
        paused: false,
    };

    let expected_hash = input_hash(&policy, &prior, &snapshot_1);
    let step_1 = step(&policy, &prior, &snapshot_1)?;
    assert_eq!(step_1.input_hash, expected_hash);
    assert_eq!(step_1.decisions[0].next_bp, 10_500);
    assert_eq!(step_1.decisions[0].reason, Reason::Moved);
    println!(
        "controller window 1: weight={}bp delta=+{}bp reason={:?} input_hash={}...",
        step_1.decisions[0].next_bp,
        step_1.decisions[0].delta_bp,
        step_1.decisions[0].reason,
        &step_1.input_hash[..16]
    );

    // Breaching a guardrail blocks upward moves on the following window.
    let mut breached = BTreeMap::new();
    breached.insert("budget".into(), true);
    let snapshot_2 = Snapshot {
        window_end: "2026-12-02".into(),
        observed,
        breached,
        paused: false,
    };
    let step_2 = step(&policy, &step_1.next, &snapshot_2)?;
    assert_eq!(step_2.decisions[0].next_bp, 10_500);
    assert_eq!(step_2.decisions[0].reason, Reason::IncreaseBlocked);
    println!(
        "controller window 2 (budget guardrail breached): weight={}bp reason={:?}",
        step_2.decisions[0].next_bp, step_2.decisions[0].reason
    );

    // 2. CPS-007 reward computation with cap precedence: member -> category -> budget.
    let weight_bp = step_1.decisions[0].next_bp;
    let member_bound = compute_reward(RewardInput {
        base: 1_000,
        weight_bp,
        privacy_bp: 10_000,
        quality_bp: 10_000,
        member_remaining: 900,
        category_remaining: 900,
        budget_remaining: 900,
    })?;
    assert_eq!(member_bound.uncapped, 1_050);
    assert_eq!(member_bound.amount, 900);
    assert_eq!(member_bound.binding, Binding::Member);

    let category_bound = compute_reward(RewardInput {
        base: 1_000,
        weight_bp,
        privacy_bp: 10_000,
        quality_bp: 10_000,
        member_remaining: 1_000,
        category_remaining: 850,
        budget_remaining: 900,
    })?;
    assert_eq!(category_bound.amount, 850);
    assert_eq!(category_bound.binding, Binding::Category);

    let budget_bound = compute_reward(RewardInput {
        base: 1_000,
        weight_bp,
        privacy_bp: 10_000,
        quality_bp: 10_000,
        member_remaining: 1_000,
        category_remaining: 900,
        budget_remaining: 700,
    })?;
    assert_eq!(budget_bound.amount, 700);
    assert_eq!(budget_bound.binding, Binding::Budget);
    println!(
        "reward cap precedence: uncapped={} -> member={} ({}), category={} ({}), budget={} ({})",
        member_bound.uncapped,
        member_bound.amount,
        member_bound.binding,
        category_bound.amount,
        category_bound.binding,
        budget_bound.amount,
        budget_bound.binding
    );

    // 3. CPS-007 period budget state machine: reserve, settle, release.
    let mut budget = Budget::new(1_000);
    budget.reserve(budget_bound.amount)?;
    assert_eq!(budget.reserve(301), Err(BudgetError::Exhausted));
    budget.settle(500)?;
    budget.release(200)?;
    assert_eq!(budget.committed, 0);
    assert_eq!(budget.spent, 500);
    assert_eq!(budget.remaining(), 500);
    println!(
        "budget lifecycle: limit={} committed={} spent={} remaining={}",
        budget.limit,
        budget.committed,
        budget.spent,
        budget.remaining()
    );

    // 4. CPS-005 owner-directed activity weighting.
    let activity_policy = ActivityPolicy {
        version: "demo-policy-v1".into(),
        listing_weight: 1,
        trade_weight: 10,
        new_counterparty_bonus: 5,
        unique_item_bonus: 2,
        repeat_decay_num: 1,
        repeat_decay_den: 2,
        max_repeats_counted: 2,
        max_listings_counted: 5,
    };
    let events = vec![
        ActivityEvent {
            kind: ActivityKind::Listing,
            member: "member-a".into(),
            counterparty: String::new(),
            item: "item-1".into(),
        },
        ActivityEvent {
            kind: ActivityKind::Purchase,
            member: "member-a".into(),
            counterparty: "member-b".into(),
            item: "item-2".into(),
        },
        ActivityEvent {
            kind: ActivityKind::Sale,
            member: "member-a".into(),
            counterparty: "member-b".into(),
            item: "item-2".into(),
        },
        ActivityEvent {
            kind: ActivityKind::Purchase,
            member: "member-a".into(),
            counterparty: "member-c".into(),
            item: "item-3".into(),
        },
        ActivityEvent {
            kind: ActivityKind::Sale,
            member: "member-a".into(),
            counterparty: "member-a".into(),
            item: "item-1".into(),
        },
        ActivityEvent {
            kind: ActivityKind::Sale,
            member: "member-b".into(),
            counterparty: "member-a".into(),
            item: "item-4".into(),
        },
    ];
    let breakdown = score(&activity_policy, "member-a", &events)?;
    assert_eq!(
        breakdown.total,
        breakdown.listing_points
            + breakdown.trade_points
            + breakdown.counterparty_bonus
            + breakdown.item_bonus
    );
    assert_eq!(breakdown.total, 40);
    assert_eq!(breakdown.self_trades_rejected, 1);
    assert_eq!(breakdown.ignored_events, 1);
    println!(
        "activity score (member-a): total={} (listings={} trades={} cp_bonus={} item_bonus={} self_rejected={} ignored={})",
        breakdown.total,
        breakdown.listing_points,
        breakdown.trade_points,
        breakdown.counterparty_bonus,
        breakdown.item_bonus,
        breakdown.self_trades_rejected,
        breakdown.ignored_events
    );

    println!("econ controller reward ok");
    Ok(())
}
