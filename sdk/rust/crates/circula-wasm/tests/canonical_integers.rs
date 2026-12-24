//! Integer fields given as strings must be canonical decimal text.
//!
//! `str::parse` accepts `+5`, `007` and `-0`. CPS-017 section 2.1 and the
//! `signed` profile of `docs/protocols/minor-unit-vectors.json` accept only
//! text that re-encodes exactly, and the preflight operations already enforce
//! that. These tests hold the flexible integer inputs of every other
//! operation to the same rule.

use std::path::Path;

use circula_wasm::eval::{ControllerPolicyInput, ControllerStateInput};
use circula_wasm::eval_json;
use serde_json::{json, Value};

fn call(request: &Value) -> Value {
    serde_json::from_str(&eval_json(&request.to_string())).expect("response is valid JSON")
}

fn is_invalid_request(response: &Value) -> bool {
    response["error"]["code"] == json!("invalid_request")
}

fn minor_unit_vectors() -> Value {
    // Shared protocol vectors are read-only fixtures owned by docs/protocols.
    let path = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../../../docs/protocols/minor-unit-vectors.json");
    let text = std::fs::read_to_string(&path)
        .unwrap_or_else(|err| panic!("cannot read {}: {err}", path.display()));
    serde_json::from_str(&text).expect("valid vector JSON")
}

/// One request per flexible signed-integer entry point, carrying `value`.
fn signed_entry_points(value: &Value) -> Vec<(&'static str, Value)> {
    let capacity = |extra: Value| {
        let mut request = json!({
            "op": "evaluate_capacity", "balance": 0, "default_limit": 1000,
            "amount": 1, "direction": "pay",
        });
        for (key, v) in extra.as_object().expect("object") {
            request[key] = v.clone();
        }
        request
    };
    vec![
        (
            "format_amount.amount",
            json!({"op": "format_amount", "amount": value, "decimals": 0}),
        ),
        (
            "format_amount.decimals",
            json!({"op": "format_amount", "amount": 0, "decimals": value}),
        ),
        (
            "add_bounded.balance",
            json!({"op": "add_bounded", "balance": value, "delta": 0}),
        ),
        (
            "add_bounded.delta",
            json!({"op": "add_bounded", "balance": 0, "delta": value}),
        ),
        (
            "sum_saturating.values",
            json!({"op": "sum_saturating", "values": [1, value]}),
        ),
        (
            "evaluate_capacity.limit_override",
            capacity(json!({ "limit_override": value })),
        ),
        (
            "evaluate_capacity.expiry",
            capacity(json!({ "expiry": value })),
        ),
        (
            "evaluate_capacity.balance",
            capacity(json!({ "balance": value })),
        ),
        (
            "calculate_reward.base",
            json!({
                "op": "calculate_reward", "base": value, "weight_bp": 10000,
                "privacy_bp": 10000, "quality_bp": 10000, "member_remaining": 1,
                "category_remaining": 1, "budget_remaining": 1,
            }),
        ),
        (
            "audit_hash.event.seq",
            json!({"op": "audit_hash", "event": {"seq": value, "occurred_at_ms": 0}}),
        ),
        (
            "audit_hash.event.occurred_at_ms",
            json!({"op": "audit_hash", "event": {"seq": 1, "occurred_at_ms": value}}),
        ),
    ]
}

#[test]
fn signed_entry_points_accept_each_canonical_value_as_a_string_and_a_number() {
    // Guards the reject tests below against rejecting everything.
    for entry in signed_entry_points(&json!("5")) {
        let response = call(&entry.1);
        assert!(!is_invalid_request(&response), "{}: {response}", entry.0);
    }
    for entry in signed_entry_points(&json!(5)) {
        let response = call(&entry.1);
        assert!(!is_invalid_request(&response), "{}: {response}", entry.0);
    }
    for value in ["0", "-1", "9223372036854775807", "-9223372036854775808"] {
        for (name, request) in signed_entry_points(&json!(value)) {
            let response = call(&request);
            assert!(!is_invalid_request(&response), "{name} {value}: {response}");
        }
    }
}

#[test]
fn signed_entry_points_reject_noncanonical_decimal_strings() {
    for value in [
        "+5",
        "+0",
        "007",
        "00",
        "-0",
        "-007",
        "-00",
        "",
        "-",
        "+",
        " 5",
        "5 ",
        "5\n",
        "1,000",
        "1.0",
        "1e2",
        "0x10",
        "\u{ff15}",
        "9223372036854775808",
        "-9223372036854775809",
    ] {
        for (name, request) in signed_entry_points(&json!(value)) {
            let response = call(&request);
            assert!(
                is_invalid_request(&response),
                "{name} accepted {value:?}: {response}"
            );
        }
    }
}

#[test]
fn string_inputs_follow_the_minor_unit_signed_profile() {
    let data = minor_unit_vectors();
    assert_eq!(data["protocol"], json!("CPS-017"));
    let cases = data["cases"].as_array().expect("cases");
    let mut strings = 0;
    for case in cases {
        let id = case["id"].as_str().expect("id");
        let decoded: Value =
            serde_json::from_str(case["json"].as_str().expect("json")).expect("case JSON");
        // Only string cases apply: this evaluator also takes JSON integers.
        let Value::String(_) = decoded else { continue };
        strings += 1;
        let signed = case["signed"].as_bool().expect("signed");
        for (name, request) in signed_entry_points(&decoded) {
            let response = call(&request);
            assert_eq!(
                !is_invalid_request(&response),
                signed,
                "{id} via {name}: signed={signed}, got {response}"
            );
        }
    }
    assert!(
        strings >= 25,
        "only {strings} string vectors were exercised"
    );
}

#[test]
fn unsigned_version_accepts_only_canonical_u64_text() {
    let state = |version: Value| {
        serde_json::from_value::<ControllerStateInput>(
            json!({"policy_version": version, "categories": {}}),
        )
    };
    let policy = |version: Value| {
        serde_json::from_value::<ControllerPolicyInput>(json!({
            "version": version,
            "tuning": {
                "step_cap_bp": 100, "deadband_bp": 0, "alpha_num": 1, "alpha_den": 2,
                "min_windows": 1, "min_cohort": 1,
            },
            "categories": [],
        }))
    };
    for (text, expected) in [
        ("0", 0u64),
        ("7", 7),
        ("9223372036854775808", 1 << 63),
        ("18446744073709551615", u64::MAX),
    ] {
        assert_eq!(state(json!(text)).expect(text).policy_version, expected);
        assert_eq!(policy(json!(text)).expect(text).version, expected);
    }
    assert_eq!(state(json!(7)).expect("number").policy_version, 7);
    assert_eq!(
        state(json!(u64::MAX)).expect("number").policy_version,
        u64::MAX
    );
    for text in [
        "+7",
        "+0",
        "007",
        "00",
        "-0",
        "-1",
        "",
        " 7",
        "7 ",
        "1e2",
        "18446744073709551616",
    ] {
        assert!(state(json!(text)).is_err(), "state accepted {text:?}");
        assert!(policy(json!(text)).is_err(), "policy accepted {text:?}");
    }
}

#[test]
fn preflight_money_strings_keep_rejecting_noncanonical_text() {
    let direct = |amount: &str| {
        call(&json!({
            "op": "dual_control_preflight", "command": "direct", "operator": false,
            "amount": amount, "threshold": "10", "active_admins": 2, "history": [],
        }))
    };
    assert_eq!(direct("1")["ok"], json!(true));
    assert_eq!(direct("10")["ok"], json!(true));
    for amount in [
        "+1",
        "01",
        "-0",
        "-1",
        "00",
        "",
        "1.0",
        "9223372036854775808",
    ] {
        let response = direct(amount);
        assert_eq!(response["ok"], json!(false), "{amount:?}");
        assert_eq!(
            response["error"]["code"],
            json!("validation-failed"),
            "{amount:?}"
        );
    }
}
