use circula_core::export::{Authority, ExportFormat, ExportScope, Identity, Principal, Projection};
use serde::Deserialize;
use serde_json::{json, Value};

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Facts {
    actor: String,
    read: bool,
    network_visible: bool,
    admin: bool,
    mfa_missing: bool,
    erased: bool,
    report_conflict: bool,
}

fn authority(value: &Value) -> Authority<'static> {
    let f: Facts = serde_json::from_value(value.clone()).unwrap();
    Authority {
        identity: Identity {
            network_id: "network",
            actor_id: "person",
            member_id: (f.actor != "system").then_some("viewer"),
        },
        actor: match f.actor.as_str() {
            "system" => Principal::System,
            "anonymous" => Principal::Anonymous,
            "nonmember" => Principal::Nonmember,
            _ => Principal::Member(serde_json::from_value(Value::String(f.actor)).unwrap()),
        },
        read: f.read,
        network_visible: f.network_visible,
        admin: f.admin,
        mfa_missing: f.mfa_missing,
        erased: f.erased,
        report_conflict: f.report_conflict,
    }
}

fn evaluate(input: &Value, audited: &mut bool) -> Result<&'static str, &'static str> {
    let scope: ExportScope =
        serde_json::from_value(input["scope"].clone()).map_err(|_| "validation-failed")?;
    let actor = authority(&input["facts"]);
    if input["operation"] == "download" {
        scope.authorize_download(&actor).map_err(|e| e.code())?;
        return Ok("none");
    }
    assert_eq!(input["operation"], "create");
    let _: ExportFormat =
        serde_json::from_value(input["format"].clone()).map_err(|_| "validation-failed")?;
    let count = |name: &str| {
        input
            .get(name)
            .map(|n| serde_json::from_value(n.clone()).unwrap())
            .unwrap_or(0)
    };
    let admission = scope
        .admit(&actor, count("hour_limit"), count("prior_exports"))
        .map_err(|e| e.code())?;
    assert!(admission.scope() == scope);
    *audited = true;
    let snapshot = input.get("snapshot").map(authority);
    let projection = admission
        .authorize_snapshot(snapshot.as_ref().unwrap_or(&actor))
        .map_err(|e| e.code())?;
    Ok(match projection.projection() {
        Projection::Mine => "mine",
        Projection::Network => "network",
        Projection::ExcludeViewerSignals => "exclude-viewer-signals",
        Projection::OperatorFull => "operator-full",
    })
}

#[test]
fn cps014_authority_and_rechecks() {
    let data: Value = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/export-vectors.json"
    ))
    .unwrap();
    assert_eq!(data["protocol"], "CPS-014");
    let cases = data["vectors"].as_array().unwrap();
    assert_eq!(cases.len(), 43);
    for case in cases {
        let mut audited = false;
        let (result, projection) = match evaluate(&case["input"], &mut audited) {
            Ok(projection) => ("allowed", projection),
            Err(code) => (code, "none"),
        };
        assert_eq!(
            case["expected"],
            json!({"result":result,"audited":audited,"projection":projection}),
            "{}",
            case["id"]
        );
    }
}

#[test]
fn only_full_exports_include_signals() {
    use ExportScope::*;
    assert_eq!(Mine.tables(), ["transactions", "entries"]);
    assert_eq!(Members.tables(), ["members", "role_assignments"]);
    assert_eq!(
        Ledger.tables(),
        [
            "accounts",
            "transactions",
            "transaction_status_events",
            "entries"
        ]
    );
    assert_eq!(Audit.tables(), ["audit_events"]);
    assert_eq!(
        Full.tables(),
        [
            "members",
            "role_assignments",
            "accounts",
            "listings",
            "transactions",
            "transaction_status_events",
            "entries",
            "disputes",
            "network_policies",
            "audit_events",
            "activity_signals"
        ]
    );
}

#[test]
fn full_signal_rows_exclude_both_named_members() {
    let mut facts = authority(&json!({"actor":"active","read":true,"admin":true,
        "network_visible":true,"mfa_missing":false,"erased":false,"report_conflict":false}));
    let snapshot = |scope: ExportScope, facts: &Authority<'static>| {
        scope
            .admit(facts, 0, 0)
            .unwrap()
            .authorize_snapshot(facts)
            .unwrap()
    };
    let full = snapshot(ExportScope::Full, &facts);
    assert!(full.includes_signal("network", "a", Some("b")));
    assert!(!full.includes_signal("other", "a", None));
    assert!(!full.includes_signal("network", "viewer", None));
    assert!(!full.includes_signal("network", "a", Some("viewer")));
    for scope in [ExportScope::Mine, ExportScope::Ledger] {
        assert!(!snapshot(scope, &facts).includes_signal("network", "a", None));
    }
    let identity = facts.identity;
    for changed in [
        Identity {
            network_id: "other",
            ..identity
        },
        Identity {
            actor_id: "other",
            ..identity
        },
        Identity {
            member_id: Some("other"),
            ..identity
        },
    ] {
        let admission = ExportScope::Full.admit(&facts, 0, 0).unwrap();
        facts.identity = changed;
        assert!(matches!(
            admission.authorize_snapshot(&facts),
            Err(circula_core::export::ExportError::Forbidden)
        ));
        facts.identity = identity;
    }
    facts.identity.member_id = None;
    assert!(ExportScope::Full.admit(&facts, 0, 0).is_err());
    facts.actor = Principal::System;
    let system = snapshot(ExportScope::Full, &facts);
    assert!(system.includes_signal("network", "viewer", None));
    assert!(!system.includes_signal("other", "a", None));
}
