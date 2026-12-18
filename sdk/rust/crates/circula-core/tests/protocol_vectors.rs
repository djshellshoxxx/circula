use std::fs;
use std::path::{Path, PathBuf};

use circula_core::capacity::{
    available_capacity, check_posting_capacity, effective_limit, evaluate_capacity_profile,
    CapacityProfileInput, PostingOutcome, ProposalDirection,
};
use circula_core::money::{
    add_bounded, add_checked, format_amount, parse_amount, MAX_BALANCE, MAX_DECIMALS,
};
use circula_core::state::{next_tx_status, TxCommand, TxStatus};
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

fn parse_i64_str(v: &Value) -> i64 {
    v.as_str()
        .expect("canonical decimal string expected")
        .parse::<i64>()
        .expect("valid i64 string")
}

fn parse_opt_i64_str(v: &Value) -> Option<i64> {
    if v.is_null() {
        None
    } else {
        Some(parse_i64_str(v))
    }
}

#[test]
fn cps001_money_model_vectors() {
    let doc = read_json("money-model.json");

    // Verify published protocol constants match circula-core constants.
    let constants = &doc["constants"];
    assert_eq!(parse_i64_str(&constants["min_int64"]), i64::MIN);
    assert_eq!(parse_i64_str(&constants["max_int64"]), i64::MAX);
    assert_eq!(parse_i64_str(&constants["max_balance"]), MAX_BALANCE);
    assert_eq!(
        constants["max_decimals"].as_u64().unwrap(),
        u64::from(MAX_DECIMALS)
    );

    let vectors = doc["vectors"].as_array().expect("vectors array");
    assert_eq!(vectors.len(), 21, "expected all 21 CPS-001 money vectors");

    for (idx, row) in vectors.iter().enumerate() {
        let input = &row["input"];
        let expected = &row["expected"];
        let op = input["op"].as_str().expect("op string");

        match op {
            "parse" => {
                let text = input["text"].as_str().expect("text");
                let decimals = u8::try_from(input["decimals"].as_u64().expect("decimals"))
                    .expect("u8 decimals");
                let got = parse_amount(text, decimals);
                if let Some(want_val) = expected.get("value") {
                    let want = parse_i64_str(want_val);
                    assert_eq!(
                        got,
                        Ok(want),
                        "money vector #{idx} (parse {text:?}, d={decimals})"
                    );
                } else {
                    let err = got.expect_err(&format!(
                        "money vector #{idx} (parse {text:?}, d={decimals}) must fail"
                    ));
                    assert_eq!(err.code(), expected["code"].as_str().unwrap());
                    assert_eq!(err.field(), expected["field"].as_str().unwrap());
                    assert_eq!(err.detail(), expected["detail"].as_str().unwrap());
                }
            }
            "format" => {
                let a = parse_i64_str(&input["a"]);
                let decimals = u8::try_from(input["decimals"].as_u64().expect("decimals"))
                    .expect("u8 decimals");
                let want = expected["value"]
                    .as_str()
                    .expect("expected formatted string");
                assert_eq!(
                    format_amount(a, decimals),
                    want,
                    "money vector #{idx} (format {a}, d={decimals})"
                );
            }
            "checked" => {
                let a = parse_i64_str(&input["a"]);
                let b = parse_i64_str(&input["b"]);
                let want_ok = expected["ok"].as_bool().expect("expected ok");
                let want_val = parse_i64_str(&expected["value"]);
                match add_checked(a, b) {
                    Some(v) => {
                        assert!(want_ok, "money vector #{idx} expected overflow");
                        assert_eq!(v, want_val, "money vector #{idx} checked sum");
                    }
                    None => {
                        assert!(!want_ok, "money vector #{idx} unexpected overflow");
                        assert_eq!(want_val, 0);
                    }
                }
            }
            "bounded" => {
                let a = parse_i64_str(&input["a"]);
                let b = parse_i64_str(&input["b"]);
                let want_ok = expected["ok"].as_bool().expect("expected ok");
                let want_val = parse_i64_str(&expected["value"]);
                match add_bounded(a, b) {
                    Some(v) => {
                        assert!(want_ok, "money vector #{idx} expected out-of-bounds");
                        assert_eq!(v, want_val, "money vector #{idx} bounded sum");
                    }
                    None => {
                        assert!(!want_ok, "money vector #{idx} unexpected out-of-bounds");
                        assert_eq!(want_val, 0);
                    }
                }
            }
            other => panic!("unexpected op {other:?} in money-model.json"),
        }
    }
}

#[test]
fn cps003_transaction_model_vectors() {
    let doc = read_json("transaction-model.json");

    // Verify all non-"none" states parse to valid TxStatus variants.
    let states = doc["states"].as_array().expect("states array");
    for s in states {
        let name = s.as_str().expect("state string");
        if name == "none" {
            continue;
        }
        let parsed: TxStatus = name
            .parse()
            .unwrap_or_else(|e| panic!("unknown state {name:?}: {e}"));
        assert_eq!(parsed.as_str(), name);
    }

    // Verify every listed terminal state is terminal in circula-core.
    let terminal = doc["terminal"].as_array().expect("terminal array");
    assert_eq!(terminal.len(), 4);
    for t in terminal {
        let name = t.as_str().expect("terminal state string");
        let parsed: TxStatus = name.parse().expect("valid status");
        assert!(parsed.is_terminal(), "{name} must be terminal");
    }

    // Verify every transition in transaction-model.json against next_tx_status.
    let transitions = doc["transitions"].as_array().expect("transitions array");
    assert_eq!(transitions.len(), 10);
    for tr in transitions {
        let from_s = tr["from"].as_str().expect("from");
        let event = tr["event"].as_str().expect("event");
        let to_s = tr["to"].as_str().expect("to");

        if from_s == "none" {
            assert_eq!(event, "propose");
            assert_eq!(to_s, "proposed");
            continue;
        }

        let from: TxStatus = from_s.parse().expect("from status");
        let want_to: TxStatus = to_s.parse().expect("to status");
        let cmd = match event {
            "accept" => TxCommand::Accept,
            "decline" => TxCommand::Decline,
            "withdraw" | "admin_or_departure_cancel" => TxCommand::Cancel,
            "expire" => TxCommand::Expire,
            "open_dispute" => TxCommand::OpenDispute,
            "full_reversal" | "full_upheld_reversal" => TxCommand::ReverseFull,
            "resolve_without_full_reversal" => TxCommand::CloseDispute,
            other => panic!("unexpected event {other:?} in transaction-model.json"),
        };

        let got = next_tx_status(from, cmd)
            .unwrap_or_else(|e| panic!("transition {from_s} --{event}--> {to_s} failed: {e}"));
        assert_eq!(got, want_to, "transition {from_s} --{event}-->");
    }
}

#[test]
fn cps004_capacity_model_vectors() {
    let doc = read_json("capacity-model.json");
    let vectors = doc["vectors"].as_array().expect("vectors array");
    assert_eq!(
        vectors.len(),
        14,
        "expected all 14 CPS-004 capacity vectors"
    );

    for row in vectors {
        let id = row["id"].as_str().expect("vector id");
        let inp = row["input"].as_array().expect("input tuple");
        let exp = row["expected"].as_array().expect("expected tuple");
        assert_eq!(inp.len(), 11, "vector {id} input arity");
        assert_eq!(exp.len(), 5, "vector {id} expected arity");

        let direction = match inp[9].as_str().expect("direction") {
            "pay" => ProposalDirection::Pay,
            "request" => ProposalDirection::Request,
            other => panic!("unexpected direction {other:?} in vector {id}"),
        };

        let profile_in = CapacityProfileInput {
            balance: parse_i64_str(&inp[0]),
            payee_balance: parse_i64_str(&inp[1]),
            default_limit: parse_i64_str(&inp[2]),
            limit_override: parse_opt_i64_str(&inp[3]),
            expiry: parse_opt_i64_str(&inp[4]),
            now: parse_i64_str(&inp[5]),
            reserved: parse_i64_str(&inp[6]),
            amount: parse_i64_str(&inp[7]),
            request_sum: parse_i64_str(&inp[8]),
            direction,
            system: inp[10].as_bool().expect("system bool"),
        };

        let out = evaluate_capacity_profile(&profile_in)
            .unwrap_or_else(|e| panic!("vector {id} failed: {e}"));

        let want_limit = parse_i64_str(&exp[0]);
        let want_avail = parse_i64_str(&exp[1]);
        let want_need = parse_i64_str(&exp[2]);
        let want_proposal = exp[3].as_bool().expect("proposal bool");
        let want_posting = match exp[4].as_str().expect("posting outcome") {
            "allow" => PostingOutcome::Allow,
            "payer-bound" => PostingOutcome::PayerBound,
            "payee-bound" => PostingOutcome::PayeeBound,
            "credit" => PostingOutcome::Credit,
            other => panic!("unexpected posting outcome {other:?} in vector {id}"),
        };

        assert_eq!(out.limit, want_limit, "vector {id}: limit");
        assert_eq!(out.available, want_avail, "vector {id}: available");
        assert_eq!(out.need, want_need, "vector {id}: need");
        assert_eq!(out.proposal, want_proposal, "vector {id}: proposal");
        assert_eq!(out.posting, want_posting, "vector {id}: posting");

        // Cross-check standalone helpers agree on every vector.
        let lim2 = effective_limit(
            profile_in.default_limit,
            profile_in.limit_override,
            profile_in.expiry,
            profile_in.now,
        );
        assert_eq!(lim2, want_limit, "vector {id}: effective_limit helper");
        assert_eq!(
            available_capacity(profile_in.balance, lim2, profile_in.reserved),
            Some(want_avail),
            "vector {id}: available_capacity helper"
        );
        let post_res = check_posting_capacity(
            profile_in.balance,
            profile_in.payee_balance,
            lim2,
            profile_in.amount,
            profile_in.system,
        );
        assert_eq!(
            post_res.is_ok(),
            want_posting == PostingOutcome::Allow,
            "vector {id}: check_posting_capacity"
        );
    }
}
