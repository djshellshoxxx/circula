use circula_econ::signal::{preflight, Error, Event, Key, Kind, Party, Rule, Trigger};
use serde_json::{json, Value};

fn kind(row: &Value) -> Kind {
    match row["kind"].as_str().unwrap() {
        "velocity" => Kind::Velocity,
        "reciprocal" => Kind::Reciprocal,
        _ => panic!("unknown kind"),
    }
}

// Keep account identifiers distinct from member identifiers throughout.
fn account(member: &str) -> &'static str {
    match member {
        "A" => "account-3",
        "B" => "account-2",
        "C" => "account-1",
        _ => panic!("unknown member"),
    }
}

fn party(member: &str) -> Party<'_> {
    Party {
        member,
        account: account(member),
    }
}

#[test]
fn cps010_signal_preflight() {
    let data: Value = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/signal-vectors.json"
    ))
    .unwrap();
    assert_eq!(data["protocol"], "CPS-010");
    let cases = data["cases"].as_array().unwrap();
    assert_eq!(cases.len(), 32);
    for case in cases {
        let input = &case["input"];
        let rule = Rule {
            enabled: input["enabled"].as_bool().unwrap(),
            threshold: serde_json::from_value(input["threshold"].clone()).unwrap(),
            window_ms: input["window_ms"].as_i64().unwrap(),
        };
        let now = input["now_ms"].as_i64().unwrap();
        let member = input["member"].as_str().unwrap();
        let trigger = match kind(input) {
            Kind::Velocity => Trigger::Proposal(member),
            Kind::Reciprocal => {
                Trigger::Completion(party(member), party(input["other"].as_str().unwrap()))
            }
        };
        let history: Vec<_> = input["history"]
            .as_array()
            .unwrap()
            .iter()
            .map(|row| Event {
                network: row["network"].as_str().unwrap(),
                trade: row["kind"] == "trade",
                creator: row["creator"].as_str().unwrap(),
                payer: account(row["payer"].as_str().unwrap()),
                payee: account(row["payee"].as_str().unwrap()),
                age_ms: row["age_ms"].as_i64().unwrap(),
                completed: row["completed"].as_bool().unwrap(),
            })
            .collect();
        let prior: Vec<_> = input["prior"]
            .as_array()
            .unwrap()
            .iter()
            .map(|row| Key {
                network: row["network"].as_str().unwrap(),
                kind: kind(row),
                member: row["member"].as_str().unwrap(),
                other: row["other"].as_str().filter(|s| !s.is_empty()),
                period_start_ms: row["period_start_ms"].as_i64().unwrap(),
            })
            .collect();
        let result = preflight("N", now, rule, trigger, &history, &prior).unwrap();
        assert_eq!(result.key.network, "N");
        assert!(result.key.kind == kind(input));
        assert_eq!(
            case["expected"],
            json!({
                "observed":result.observed, "period_start_ms":result.key.period_start_ms,
                "member":result.key.member,"other":result.key.other.unwrap_or(""),"raised":result.candidate
            }),
            "{}",
            case["id"]
        );
    }
}

#[test]
fn invalid_facts_fail_signal_evaluation() {
    let rule = Rule {
        enabled: true,
        window_ms: 60_000,
        threshold: 1,
    };
    let proposal = Trigger::Proposal("A");
    let failure = |at, policy, event| preflight("N", at, policy, event, &[], &[]).err();
    for window_ms in [0, -1, 60_001, 604_860_000] {
        assert_eq!(
            failure(0, Rule { window_ms, ..rule }, proposal),
            Some(Error::Policy)
        );
    }
    for threshold in [0, 1001] {
        assert_eq!(
            failure(0, Rule { threshold, ..rule }, proposal),
            Some(Error::Policy)
        );
    }
    assert_eq!(
        failure(i64::MIN, rule, proposal),
        Some(Error::PeriodOverflow)
    );
    assert_eq!(
        failure(0, rule, Trigger::Proposal("")),
        Some(Error::Identity)
    );
    let same = Trigger::Completion(party("A"), party("A"));
    assert_eq!(failure(0, rule, same), Some(Error::Identity));
    let pair = Trigger::Completion(party("A"), party("B"));
    assert_eq!(failure(0, rule, pair), Some(Error::Policy));
}
