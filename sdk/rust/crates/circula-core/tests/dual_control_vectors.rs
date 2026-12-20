use circula_core::dual_control::{
    independent_decider, Command, DualControl, Grant, InvalidAmount, Posting, PostingKind,
};
use serde::Deserialize;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Input {
    command: String,
    threshold: String,
    active_admins: u32,
    amount: String,
    #[serde(default)]
    operator: bool,
    history: Vec<Row>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Row {
    kind: PostingKind,
    amount: String,
    age_ms: u64,
    same_admin: Option<bool>,
    same_network: Option<bool>,
}

#[test]
fn cps011_dual_control_routes() {
    let fixture: serde_json::Value = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/dual-control-vectors.json"
    ))
    .unwrap();
    assert_eq!(fixture["protocol"], "CPS-011");
    let cases = fixture["cases"].as_array().unwrap();
    assert_eq!(cases.len(), 34);
    for case in cases {
        let input: Input = serde_json::from_value(case["input"].clone()).unwrap();
        let command = match (input.command.as_str(), input.operator) {
            ("direct", false) => Command::Direct,
            ("request", false) => Command::Request,
            ("reverse", false) => Command::Reverse,
            ("raise", false) => Command::Raise,
            ("raise", true) => Command::OperatorRaise,
            other => panic!("unrecognized command {other:?}"),
        };
        let policy = DualControl {
            threshold: input.threshold.parse().unwrap(),
            active_admins: input.active_admins,
        };
        let history: Vec<_> = input
            .history
            .into_iter()
            .map(|row| Posting {
                kind: row.kind,
                amount: row.amount.parse().unwrap(),
                age_ms: row.age_ms,
                same_admin: row.same_admin.unwrap_or(true),
                same_network: row.same_network.unwrap_or(true),
            })
            .collect();
        let result = policy
            .route(command, input.amount.parse().unwrap(), &history)
            .unwrap();
        assert_eq!(
            serde_json::to_value(result).unwrap(),
            case["expected"],
            "{}",
            case["id"]
        );
    }
}

#[test]
fn invalid_amounts_and_history_overflow_fail_closed() {
    let policy = DualControl {
        threshold: 5,
        active_admins: 2,
    };
    let posting = |amount| Posting {
        kind: PostingKind::Credit,
        amount,
        age_ms: 0,
        same_admin: true,
        same_network: true,
    };
    assert_eq!(
        policy.route(Command::Direct, 0, &[]),
        Err(InvalidAmount::Command)
    );
    assert_eq!(
        policy.route(Command::Request, 1, &[posting(-1)]),
        Err(InvalidAmount::History)
    );
    let max = circula_core::money::MAX_POLICY_AMOUNT;
    assert_eq!(
        policy.route(Command::Raise, max + 1, &[]),
        Err(InvalidAmount::Command)
    );
    let excluded = Posting {
        same_network: false,
        ..posting(max + 1)
    };
    assert_eq!(
        policy.route(Command::Raise, 1, &[excluded]),
        Err(InvalidAmount::History)
    );
    let overflow: Vec<_> = (0..8192).map(|_| posting(max)).collect();
    assert_eq!(
        policy.route(Command::Direct, 1, &overflow),
        Err(InvalidAmount::HistoryOverflow)
    );
    let bad = DualControl {
        threshold: circula_core::money::MAX_POLICY_AMOUNT + 1,
        ..policy
    };
    assert_eq!(
        bad.route(Command::Raise, 1, &[]),
        Err(InvalidAmount::Threshold)
    );
}

#[test]
fn decision_requires_a_root_independent_of_the_proposer() {
    let check = |chain: &[Grant<'_>]| independent_decider("a", "p", "t", 100, chain);
    let first = Grant {
        member: "a",
        granted_by: Some("b"),
        age_ms: 100,
    };
    let grant = |by| Grant {
        member: "b",
        granted_by: by,
        age_ms: 1,
    };
    assert!(!check(&[]));
    assert!(!check(&[Grant { ..first }]));
    assert!(!check(&[Grant { ..first }, grant(Some("p"))]));
    assert!(!check(&[Grant { ..first }, grant(Some("a"))]));
    assert!(!check(&[
        Grant {
            age_ms: 99,
            ..first
        },
        grant(None)
    ]));
    assert!(check(&[Grant { ..first }, grant(None)]));
    assert!(check(&[Grant { ..first }, grant(Some("b"))]));
    let founder = Grant {
        member: "a",
        granted_by: Some("a"),
        age_ms: 0,
    };
    assert!(check(&[Grant { ..founder }]));
    assert!(!independent_decider(
        "a",
        "p",
        "a",
        100,
        &[Grant { ..founder }]
    ));
    assert!(!independent_decider("a", "a", "t", 100, &[founder]));
}
