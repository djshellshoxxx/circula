use std::collections::BTreeMap;
use std::fs;
use std::path::{Path, PathBuf};

use circula_econ::activity::{
    score, ActivityEvent, ActivityKind, ActivityPolicy, MAX_LISTINGS_CAP, MAX_POLICY_VALUE,
    MAX_REPEATS_CAP,
};
use circula_econ::budget::{Budget, BudgetError};
use circula_econ::controller::{
    input_hash, step, CategoryPolicy, CategoryState, Decision, Direction, Observation, Policy,
    Reason, Snapshot, State, Tuning,
};
use circula_econ::reward::{compute_reward, Binding, RewardError, RewardInput};
use serde_json::Value;

fn protocols_dir() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("../../../../docs/protocols")
}

fn read_json(filename: &str) -> Value {
    let path = protocols_dir().join(filename);
    let raw = fs::read_to_string(&path)
        .unwrap_or_else(|e| panic!("failed to read {}: {e}", path.display()));
    serde_json::from_str(&raw).unwrap_or_else(|e| panic!("failed to parse {}: {e}", path.display()))
}

fn parse_i64_val(v: &Value) -> i64 {
    if let Some(s) = v.as_str() {
        s.parse::<i64>().expect("valid i64 string")
    } else {
        v.as_i64().expect("valid i64 integer")
    }
}

fn parse_u64_val(v: &Value) -> u64 {
    if let Some(s) = v.as_str() {
        s.parse::<u64>().expect("valid u64 string")
    } else {
        v.as_u64().expect("valid u64 integer")
    }
}

fn parse_policy(v: &Value) -> Policy {
    let t = &v["tuning"];
    let tuning = Tuning {
        step_cap_bp: parse_i64_val(&t["step_cap_bp"]),
        deadband_bp: parse_i64_val(&t["deadband_bp"]),
        alpha_num: parse_i64_val(&t["alpha_num"]),
        alpha_den: parse_i64_val(&t["alpha_den"]),
        min_windows: i32::try_from(parse_i64_val(&t["min_windows"])).expect("i32 min_windows"),
        min_cohort: parse_i64_val(&t["min_cohort"]),
    };
    let categories = v["categories"]
        .as_array()
        .expect("categories array")
        .iter()
        .map(|c| {
            let dir = Direction::from_i8(i8::try_from(parse_i64_val(&c["direction"])).unwrap())
                .expect("valid direction");
            let guardrails = c
                .get("guardrails")
                .and_then(|g| g.as_array())
                .map(|arr| {
                    arr.iter()
                        .map(|s| s.as_str().expect("guardrail string").to_string())
                        .collect()
                })
                .unwrap_or_default();
            CategoryPolicy {
                id: c["id"].as_str().expect("category id").to_string(),
                target_bp: parse_i64_val(&c["target_bp"]),
                direction: dir,
                gain_bp: parse_i64_val(&c["gain_bp"]),
                lower_bp: parse_i64_val(&c["lower_bp"]),
                upper_bp: parse_i64_val(&c["upper_bp"]),
                guardrails,
            }
        })
        .collect();
    Policy {
        version: parse_u64_val(&v["version"]),
        tuning,
        categories,
    }
}

fn parse_state(v: &Value) -> State {
    let mut categories = BTreeMap::new();
    for (k, cs) in v["categories"].as_object().expect("state categories map") {
        categories.insert(
            k.clone(),
            CategoryState {
                weight_bp: parse_i64_val(&cs["weight_bp"]),
                prev_error_bp: parse_i64_val(&cs["prev_error_bp"]),
                has_prev: cs["has_prev"].as_bool().expect("has_prev"),
                windows: i32::try_from(parse_i64_val(&cs["windows"])).expect("windows"),
            },
        );
    }
    State {
        policy_version: parse_u64_val(&v["policy_version"]),
        categories,
    }
}

fn parse_snapshot(v: &Value) -> Snapshot {
    let mut observed = BTreeMap::new();
    if let Some(obs_map) = v.get("observed").and_then(|o| o.as_object()) {
        for (k, o) in obs_map {
            observed.insert(
                k.clone(),
                Observation {
                    value_bp: parse_i64_val(&o["value_bp"]),
                    cohort: parse_i64_val(&o["cohort"]),
                },
            );
        }
    }
    let mut breached = BTreeMap::new();
    if let Some(b_map) = v.get("breached").and_then(|b| b.as_object()) {
        for (k, flag) in b_map {
            breached.insert(k.clone(), flag.as_bool().expect("breached bool"));
        }
    }
    Snapshot {
        window_end: v["window_end"].as_str().expect("window_end").to_string(),
        observed,
        breached,
        paused: v.get("paused").and_then(|p| p.as_bool()).unwrap_or(false),
    }
}

fn parse_reason(s: &str) -> Reason {
    match s {
        "moved" => Reason::Moved,
        "held_at_target" => Reason::HeldAtTarget,
        "bounded" => Reason::Bounded,
        "frozen_warmup" => Reason::FrozenWarmup,
        "frozen_small_cohort" => Reason::FrozenSmallCohort,
        "frozen_missing" => Reason::FrozenMissing,
        "increase_blocked" => Reason::IncreaseBlocked,
        other => panic!("unknown reason {other:?}"),
    }
}

fn parse_decision(v: &Value) -> Decision {
    Decision {
        id: v["id"].as_str().expect("id").to_string(),
        prior_bp: parse_i64_val(&v["prior_bp"]),
        next_bp: parse_i64_val(&v["next_bp"]),
        delta_bp: parse_i64_val(&v["delta_bp"]),
        reason: parse_reason(v["reason"].as_str().expect("reason")),
        smoothed_error_bp: parse_i64_val(&v["smoothed_error_bp"]),
    }
}

#[test]
fn cps006_controller_vectors() {
    let doc = read_json("controller-vectors.json");
    let policy = parse_policy(&doc["policy"]);
    let prior = parse_state(&doc["prior"]);
    let vectors = doc["vectors"].as_array().expect("vectors array");
    assert_eq!(
        vectors.len(),
        5,
        "expected all 5 CPS-006 single-category vectors"
    );

    for row in vectors {
        let id = row["id"].as_str().expect("vector id");
        let snap = parse_snapshot(&row["snapshot"]);
        let exp = &row["expected"];

        let res = step(&policy, &prior, &snap)
            .unwrap_or_else(|e| panic!("controller vector {id} failed: {e}"));

        let want_hash = exp["input_hash"].as_str().expect("input_hash");
        assert_eq!(
            res.input_hash, want_hash,
            "vector {id}: input_hash mismatch"
        );
        assert_eq!(
            input_hash(&policy, &prior, &snap),
            want_hash,
            "vector {id}: standalone input_hash mismatch"
        );
        assert_eq!(res.decisions.len(), 1);
        assert_eq!(
            res.decisions[0],
            parse_decision(&exp["change"]),
            "vector {id}: change mismatch"
        );
        assert_eq!(
            res.next,
            parse_state(&exp["next"]),
            "vector {id}: next state mismatch"
        );
    }
}

#[test]
fn cps006_controller_multicategory_unicode_and_u64_max_vectors() {
    let doc = read_json("controller-multicategory-vectors.json");
    let policy = parse_policy(&doc["policy"]);
    assert_eq!(policy.version, u64::MAX);
    let prior = parse_state(&doc["prior"]);
    let vectors = doc["vectors"].as_array().expect("vectors array");
    assert_eq!(vectors.len(), 3, "expected all 3 multicategory vectors");

    for row in vectors {
        let id = row["id"].as_str().expect("vector id");
        let snap = parse_snapshot(&row["snapshot"]);
        let exp = &row["expected"];

        let res = step(&policy, &prior, &snap)
            .unwrap_or_else(|e| panic!("multicategory vector {id} failed: {e}"));

        let want_hash = exp["input_hash"].as_str().expect("input_hash");
        assert_eq!(
            res.input_hash, want_hash,
            "multicategory vector {id}: input_hash mismatch"
        );

        let want_changes: Vec<Decision> = exp["changes"]
            .as_array()
            .expect("changes array")
            .iter()
            .map(parse_decision)
            .collect();
        assert_eq!(
            res.decisions, want_changes,
            "multicategory vector {id}: changes mismatch"
        );
        assert_eq!(
            res.next,
            parse_state(&exp["next"]),
            "multicategory vector {id}: next state mismatch"
        );
    }
}

fn verify_reward_vector_file(filename: &str, expected_count: usize) {
    let doc = read_json(filename);
    let vectors = doc["vectors"].as_array().expect("vectors array");
    assert_eq!(
        vectors.len(),
        expected_count,
        "{filename}: unexpected vector count"
    );

    for row in vectors {
        let id = row["id"].as_str().expect("vector id");
        let inp = &row["input"];
        let exp = &row["expected"];

        let ri = RewardInput {
            base: parse_i64_val(&inp["base"]),
            weight_bp: parse_i64_val(&inp["weight_bp"]),
            privacy_bp: parse_i64_val(&inp["privacy_bp"]),
            quality_bp: parse_i64_val(&inp["quality_bp"]),
            member_remaining: parse_i64_val(&inp["member_remaining"]),
            category_remaining: parse_i64_val(&inp["category_remaining"]),
            budget_remaining: parse_i64_val(&inp["budget_remaining"]),
        };

        let got = compute_reward(ri);
        if let Some(err_str) = exp.get("error").and_then(|e| e.as_str()) {
            let want_err = match err_str {
                "input" => RewardError::Input,
                "overflow" => RewardError::Overflow,
                other => panic!("{filename} vector {id}: unknown error {other:?}"),
            };
            assert_eq!(got, Err(want_err), "{filename} vector {id}");
        } else {
            let res = got.unwrap_or_else(|e| panic!("{filename} vector {id} unexpected err: {e}"));
            let want_binding = match exp["binding"].as_str().expect("binding") {
                "" => Binding::None,
                "member" => Binding::Member,
                "category" => Binding::Category,
                "budget" => Binding::Budget,
                other => panic!("{filename} vector {id}: unknown binding {other:?}"),
            };
            assert_eq!(
                res.uncapped,
                parse_i64_val(&exp["uncapped"]),
                "{filename} vector {id}: uncapped"
            );
            assert_eq!(
                res.amount,
                parse_i64_val(&exp["amount"]),
                "{filename} vector {id}: amount"
            );
            assert_eq!(res.binding, want_binding, "{filename} vector {id}: binding");
        }
    }
}

#[test]
fn cps007_reward_vectors() {
    verify_reward_vector_file("reward-vectors.json", 5);
}

#[test]
fn cps007_reward_boundary_vectors() {
    verify_reward_vector_file("reward-boundary-vectors.json", 6);
}

#[test]
fn cps007_budget_traces() {
    let doc = read_json("budget-traces.json");
    let traces = doc["traces"].as_array().expect("traces array");
    assert_eq!(traces.len(), 6, "expected all 6 CPS-007 budget traces");

    let mut total_steps = 0usize;
    for trace in traces {
        let id = trace["id"].as_str().expect("trace id");
        let init = trace["initial"].as_array().expect("initial state");
        let mut budget = Budget {
            limit: parse_i64_val(&init[0]),
            committed: parse_i64_val(&init[1]),
            spent: parse_i64_val(&init[2]),
        };

        for (step_idx, step) in trace["steps"].as_array().expect("steps").iter().enumerate() {
            total_steps += 1;
            let tuple = step.as_array().expect("step tuple");
            assert_eq!(tuple.len(), 6);
            let op = tuple[0].as_str().expect("op");
            let arg = parse_i64_val(&tuple[1]);
            let want_outcome = tuple[2].as_str().expect("outcome");
            let want_state = tuple[3].as_array().expect("expected state");
            let want_valid = tuple[4].as_bool().expect("expected valid");
            let want_rem = parse_i64_val(&tuple[5]);

            let res = match op {
                "reserve" => budget.reserve(arg),
                "settle" => budget.settle(arg),
                "release" => budget.release(arg),
                other => panic!("trace {id} step {step_idx}: unknown op {other:?}"),
            };

            match want_outcome {
                "ok" => assert_eq!(res, Ok(()), "trace {id} step {step_idx}"),
                "input" => assert_eq!(res, Err(BudgetError::Input), "trace {id} step {step_idx}"),
                "exhausted" => {
                    assert_eq!(
                        res,
                        Err(BudgetError::Exhausted),
                        "trace {id} step {step_idx}"
                    )
                }
                "state" => assert_eq!(res, Err(BudgetError::State), "trace {id} step {step_idx}"),
                other => panic!("trace {id} step {step_idx}: unknown outcome {other:?}"),
            }

            let expected_budget = Budget {
                limit: parse_i64_val(&want_state[0]),
                committed: parse_i64_val(&want_state[1]),
                spent: parse_i64_val(&want_state[2]),
            };
            assert_eq!(budget, expected_budget, "trace {id} step {step_idx}: state");
            assert_eq!(
                budget.is_valid(),
                want_valid,
                "trace {id} step {step_idx}: valid"
            );
            assert_eq!(
                budget.remaining(),
                want_rem,
                "trace {id} step {step_idx}: remaining"
            );
        }
    }
    assert_eq!(total_steps, 22, "expected all 22 budget trace steps");
}

#[test]
fn activity_weighting_matches_full_go_policy_grid() {
    let mut policies = Vec::new();
    for lw in [0_i64, 1, 5] {
        for tw in [lw + 1, 10, 1000] {
            for cb in [1_i64, 7] {
                for ub in [1_i64, 50] {
                    for (num, den) in [(1_i64, 2_i64), (9, 10), (999, 1000), (1, 3)] {
                        for rep in [0_i64, 1, 10, 1000] {
                            for lc in [20_i64, 1000] {
                                policies.push(ActivityPolicy {
                                    version: "fixture".into(),
                                    listing_weight: lw,
                                    trade_weight: tw,
                                    new_counterparty_bonus: cb,
                                    unique_item_bonus: ub,
                                    repeat_decay_num: num,
                                    repeat_decay_den: den,
                                    max_repeats_counted: rep,
                                    max_listings_counted: lc,
                                });
                            }
                        }
                    }
                }
            }
        }
    }
    policies.push(ActivityPolicy {
        version: "max".into(),
        listing_weight: MAX_POLICY_VALUE - 1,
        trade_weight: MAX_POLICY_VALUE,
        new_counterparty_bonus: MAX_POLICY_VALUE,
        unique_item_bonus: MAX_POLICY_VALUE,
        repeat_decay_num: MAX_POLICY_VALUE - 1,
        repeat_decay_den: MAX_POLICY_VALUE,
        max_repeats_counted: MAX_REPEATS_CAP,
        max_listings_counted: MAX_LISTINGS_CAP,
    });
    policies.push(ActivityPolicy {
        version: "min".into(),
        listing_weight: 0,
        trade_weight: 1,
        new_counterparty_bonus: 1,
        unique_item_bonus: 1,
        repeat_decay_num: 1,
        repeat_decay_den: 2,
        max_repeats_counted: 0,
        max_listings_counted: 1,
    });

    let listing = |m: &str, item: &str| ActivityEvent {
        kind: ActivityKind::Listing,
        member: m.into(),
        counterparty: String::new(),
        item: item.into(),
    };
    let trade = |kind: ActivityKind, m: &str, cp: &str, item: &str| ActivityEvent {
        kind,
        member: m.into(),
        counterparty: cp.into(),
        item: item.into(),
    };

    for p in &policies {
        p.validate().expect("grid policy must be valid");

        // 1. One listing < one trade, and purchase == sale.
        let l = score(p, "a", &[listing("a", "x")]).unwrap();
        let buy = score(p, "a", &[trade(ActivityKind::Purchase, "a", "b", "x")]).unwrap();
        let sell = score(p, "a", &[trade(ActivityKind::Sale, "a", "b", "x")]).unwrap();
        assert!(l.total < buy.total);
        assert_eq!(buy.total, sell.total);

        // 2. Distinct counterparties outweigh repeat counterparty.
        let distinct_cp = score(
            p,
            "a",
            &[
                trade(ActivityKind::Purchase, "a", "b", "x"),
                trade(ActivityKind::Purchase, "a", "c", "x"),
                trade(ActivityKind::Purchase, "a", "d", "x"),
            ],
        )
        .unwrap();
        let repeat_cp = score(
            p,
            "a",
            &[
                trade(ActivityKind::Purchase, "a", "b", "x"),
                trade(ActivityKind::Purchase, "a", "b", "x"),
                trade(ActivityKind::Purchase, "a", "b", "x"),
            ],
        )
        .unwrap();
        assert!(distinct_cp.total > repeat_cp.total);

        // 3. Distinct items outweigh same item.
        let distinct_items = score(
            p,
            "a",
            &[
                trade(ActivityKind::Purchase, "a", "b", "x"),
                trade(ActivityKind::Purchase, "a", "c", "y"),
                trade(ActivityKind::Purchase, "a", "d", "z"),
            ],
        )
        .unwrap();
        let same_item = score(
            p,
            "a",
            &[
                trade(ActivityKind::Purchase, "a", "b", "x"),
                trade(ActivityKind::Purchase, "a", "c", "x"),
                trade(ActivityKind::Purchase, "a", "d", "x"),
            ],
        )
        .unwrap();
        assert!(distinct_items.total > same_item.total);

        // 4. N distinct listings score strictly below N distinct trades and earn zero item bonus.
        let lst5: Vec<ActivityEvent> = (0..5).map(|i| listing("a", &format!("i{i}"))).collect();
        let trd5: Vec<ActivityEvent> = (0..5)
            .map(|i| {
                trade(
                    ActivityKind::Purchase,
                    "a",
                    &format!("c{i}"),
                    &format!("i{i}"),
                )
            })
            .collect();
        let l5 = score(p, "a", &lst5).unwrap();
        let t5 = score(p, "a", &trd5).unwrap();
        assert_eq!(l5.unique_items, 0);
        assert_eq!(l5.item_bonus, 0);
        assert!(l5.total < t5.total);
    }
}
