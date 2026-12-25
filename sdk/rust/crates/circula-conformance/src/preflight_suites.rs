//! Conformance verification suites for CPS-010, CPS-011, CPS-012, CPS-014,
//! CPS-015, CPS-016, and CPS-017 vector files in `docs/protocols/`.

use std::collections::BTreeSet;
use std::path::Path;

use circula_core::dispute::{
    plan_decision, Decision, DecisionError, Participation, Reviewer, Role,
};
use circula_core::dual_control::{Command, DualControl, Posting, PostingKind};
use circula_core::export::{Authority, ExportFormat, ExportScope, Identity, Principal};
use circula_core::money::{
    format_minor_wire, parse_minor_wire, parse_minor_wire_profile, parse_minor_wire_signed,
    MinorWireProfile,
};
use circula_core::network_access::{preflight as network_preflight, Binding, Scope};
use circula_core::{
    AcceptTransferRequest, AcceptanceGuards, AccountState, DisputeStatus, LedgerConfig,
    LedgerError, LedgerKernel, ProposeTransferRequest, Transaction, TxStatus,
};
use circula_econ::signal::{
    preflight as signal_preflight, Event as SignalEvent, Key as SignalKey, Kind as SignalKind,
    Party as SignalParty, Rule as SignalRule, Trigger as SignalTrigger,
};
use serde::Deserialize;
use serde_json::{json, Value};

use super::{ensure, parse_i64_str, read_json_file, strict, ConformanceError};

/// Verifies CPS-017 `minor-unit-vectors.json` across all 35 cases and all 3 profiles
/// (`signed`, `nonnegative`, `positive`) via [`circula_core::money::parse_minor_wire_profile`].
pub fn verify_minor_unit_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "minor-unit-vectors";

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct MinorUnitCase {
        id: String,
        json: String,
        signed: bool,
        nonnegative: bool,
        positive: bool,
    }

    let doc = read_json_file(SUITE, &protocols_dir.join("minor-unit-vectors.json"))?;
    ensure(SUITE, doc["protocol"].as_str() == Some("CPS-017"), || {
        format!("unexpected protocol: {:?}", doc["protocol"])
    })?;
    let cases: Vec<MinorUnitCase> = serde_json::from_value(doc["cases"].clone())
        .map_err(|e| ConformanceError::new(SUITE, format!("invalid cases: {e}")))?;
    ensure(SUITE, cases.len() == 35, || {
        format!("expected 35 minor-unit cases, found {}", cases.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    let mut checks = 0usize;

    for case in cases {
        ensure(SUITE, seen_ids.insert(case.id.clone()), || {
            format!("duplicate minor-unit case id {:?}", case.id)
        })?;
        let decoded = strict::parse(case.json.clone()).map_err(|e| {
            ConformanceError::new(SUITE, format!("case {}: invalid JSON: {e}", case.id))
        })?;

        match decoded {
            Value::String(s) => {
                let profiles = [
                    ("signed", MinorWireProfile::Signed, case.signed),
                    (
                        "nonnegative",
                        MinorWireProfile::NonNegative,
                        case.nonnegative,
                    ),
                    ("positive", MinorWireProfile::Positive, case.positive),
                ];
                for (name, profile, want_ok) in profiles {
                    let got = parse_minor_wire_profile(&s, profile);
                    ensure(SUITE, got.is_ok() == want_ok, || {
                        format!("case {} ({name}): got {got:?}, want ok={want_ok}", case.id)
                    })?;
                    if let Ok(v) = got {
                        ensure(SUITE, format_minor_wire(v) == s, || {
                            format!("case {} ({name}): roundtrip mismatch for {v}", case.id)
                        })?;
                    }
                    let wrapper = match profile {
                        MinorWireProfile::Signed => parse_minor_wire_signed(&s),
                        MinorWireProfile::NonNegative => parse_minor_wire(&s, true),
                        MinorWireProfile::Positive => parse_minor_wire(&s, false),
                    };
                    ensure(SUITE, wrapper == got, || {
                        format!("case {} ({name}): wrapper disagreed with profile", case.id)
                    })?;
                    checks += 1;
                }
            }
            _ => {
                ensure(
                    SUITE,
                    !case.signed && !case.nonnegative && !case.positive,
                    || format!("case {}: non-string JSON must fail all profiles", case.id),
                )?;
                checks += 3;
            }
        }
    }

    Ok(checks)
}

/// Verifies CPS-012 `dispute-vectors.json` across all 46 decision and re-review guard vectors.
pub fn verify_dispute_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "dispute-vectors";

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct DisputeInput {
        command: String,
        roles: Vec<Role>,
        #[serde(default)]
        inactive: bool,
        #[serde(default)]
        mfa_missing: bool,
        recovery_age_ms: Option<i64>,
        #[serde(default)]
        conflicts: Vec<Participation>,
        #[serde(default)]
        resetter_conflicts: Vec<Participation>,
        rationale: Option<String>,
        #[serde(default)]
        response_due_ms: i64,
        #[serde(default)]
        responded: bool,
        waive_reason: Option<String>,
        #[serde(default)]
        network_inactive: bool,
        #[serde(default)]
        competing_dispute: bool,
        outcome: String,
        amount: String,
        remaining: String,
    }

    let doc = read_json_file(SUITE, &protocols_dir.join("dispute-vectors.json"))?;
    ensure(SUITE, doc["protocol"].as_str() == Some("CPS-012"), || {
        format!("unexpected protocol: {:?}", doc["protocol"])
    })?;
    let vectors = doc["vectors"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing vectors array"))?;
    ensure(SUITE, vectors.len() == 46, || {
        format!("expected 46 dispute vectors, found {}", vectors.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    for case in vectors {
        let id = case["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "vector missing id"))?;
        ensure(SUITE, seen_ids.insert(id.to_string()), || {
            format!("duplicate dispute vector id {id:?}")
        })?;
        let input: DisputeInput = serde_json::from_value(case["input"].clone())
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: invalid input: {e}")))?;
        let remaining = parse_i64_str(SUITE, &Value::String(input.remaining.clone()), "remaining")?;
        let amount = parse_i64_str(SUITE, &Value::String(input.amount.clone()), "amount")?;

        let reviewer = Reviewer {
            roles: &input.roles,
            active: !input.inactive,
            mfa_satisfied: !input.mfa_missing,
            recovery_age_ms: input.recovery_age_ms,
            participation: &input.conflicts,
            resetter_participation: &input.resetter_conflicts,
        };
        let outcome_val = Value::String(input.outcome);
        let plan_result = (|| -> Result<Value, DecisionError> {
            let decision = match input.command.as_str() {
                "resolve" => Decision::Resolve {
                    status: DisputeStatus::UnderReview,
                    responded: input.responded,
                    response_due_ms: input.response_due_ms,
                    waive_reason: input.waive_reason.as_deref(),
                    outcome: serde_json::from_value(outcome_val)
                        .map_err(|_| DecisionError::ValidationFailed)?,
                },
                "rereview" => Decision::ReReview {
                    requested: true,
                    network_active: !input.network_inactive,
                    competing_dispute: input.competing_dispute,
                    outcome: serde_json::from_value(outcome_val)
                        .map_err(|_| DecisionError::ValidationFailed)?,
                },
                _ => return Err(DecisionError::ValidationFailed),
            };
            let plan = plan_decision(
                &reviewer,
                decision,
                input.rationale.as_deref().unwrap_or("ok"),
                remaining,
                amount,
            )?;
            if let Some(reason) = plan.waiver_used {
                if Some(reason) != input.waive_reason.as_deref().map(str::trim) {
                    return Err(DecisionError::ValidationFailed);
                }
            }
            Ok(json!({
                "result": "allowed",
                "reversal": plan.reversal.to_string(),
                "waived": plan.waiver_used.is_some(),
            }))
        })();

        let actual = plan_result.unwrap_or_else(|e| json!({ "result": e.code() }));
        ensure(SUITE, actual == case["expected"], || {
            format!("{id}: got {actual}, want {}", case["expected"])
        })?;
    }

    Ok(vectors.len())
}

/// Verifies CPS-011 `dual-control-vectors.json` across all 34 adjustment routing cases.
pub fn verify_dual_control_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "dual-control-vectors";

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct DualControlInput {
        command: String,
        threshold: String,
        active_admins: u32,
        amount: String,
        #[serde(default)]
        operator: bool,
        history: Vec<HistoryRow>,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct HistoryRow {
        kind: PostingKind,
        amount: String,
        age_ms: u64,
        same_admin: Option<bool>,
        same_network: Option<bool>,
    }

    let doc = read_json_file(SUITE, &protocols_dir.join("dual-control-vectors.json"))?;
    ensure(SUITE, doc["protocol"].as_str() == Some("CPS-011"), || {
        format!("unexpected protocol: {:?}", doc["protocol"])
    })?;
    let cases = doc["cases"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing cases array"))?;
    ensure(SUITE, cases.len() == 34, || {
        format!("expected 34 dual-control cases, found {}", cases.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    for case in cases {
        let id = case["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "case missing id"))?;
        ensure(SUITE, seen_ids.insert(id.to_string()), || {
            format!("duplicate dual-control case id {id:?}")
        })?;
        let input: DualControlInput = serde_json::from_value(case["input"].clone())
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: invalid input: {e}")))?;
        let command = match (input.command.as_str(), input.operator) {
            ("direct", false) => Command::Direct,
            ("request", false) => Command::Request,
            ("reverse", false) => Command::Reverse,
            ("raise", false) => Command::Raise,
            ("raise", true) => Command::OperatorRaise,
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("{id}: unrecognized command {other:?}"),
                ));
            }
        };
        let threshold = parse_minor_wire(&input.threshold, true)
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: threshold: {e}")))?;
        let amount = parse_minor_wire(&input.amount, false)
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: amount: {e}")))?;
        let mut history = Vec::with_capacity(input.history.len());
        for row in input.history {
            let row_amount = parse_minor_wire(&row.amount, false)
                .map_err(|e| ConformanceError::new(SUITE, format!("{id}: history amount: {e}")))?;
            history.push(Posting {
                kind: row.kind,
                amount: row_amount,
                age_ms: row.age_ms,
                same_admin: row.same_admin.unwrap_or(true),
                same_network: row.same_network.unwrap_or(true),
            });
        }
        let policy = DualControl {
            threshold,
            active_admins: input.active_admins,
        };
        let route = policy
            .route(command, amount, &history)
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: {e}")))?;
        let want = case["expected"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: expected string")))?;
        ensure(SUITE, route.as_str() == want, || {
            format!("{id}: got {}, want {want}", route.as_str())
        })?;
        let serialized = serde_json::to_value(route)
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: serialize route: {e}")))?;
        ensure(SUITE, serialized == case["expected"], || {
            format!("{id}: serialized route mismatch")
        })?;
    }

    Ok(cases.len())
}

/// Verifies CPS-014 `export-vectors.json` across all 43 export authorization and recheck vectors.
pub fn verify_export_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "export-vectors";

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct ExportFacts {
        actor: String,
        read: bool,
        network_visible: bool,
        admin: bool,
        mfa_missing: bool,
        erased: bool,
        report_conflict: bool,
    }

    fn build_authority(value: &Value) -> Result<Authority<'static>, ConformanceError> {
        let f: ExportFacts = serde_json::from_value(value.clone())
            .map_err(|e| ConformanceError::new(SUITE, format!("invalid facts: {e}")))?;
        let actor = match f.actor.as_str() {
            "system" => Principal::System,
            "anonymous" => Principal::Anonymous,
            "nonmember" => Principal::Nonmember,
            _ => Principal::Member(
                serde_json::from_value(Value::String(f.actor.clone())).map_err(|e| {
                    ConformanceError::new(SUITE, format!("invalid actor {:?}: {e}", f.actor))
                })?,
            ),
        };
        Ok(Authority {
            identity: Identity {
                network_id: "network",
                actor_id: "person",
                member_id: (f.actor != "system").then_some("viewer"),
            },
            actor,
            read: f.read,
            network_visible: f.network_visible,
            admin: f.admin,
            mfa_missing: f.mfa_missing,
            erased: f.erased,
            report_conflict: f.report_conflict,
        })
    }

    let doc = read_json_file(SUITE, &protocols_dir.join("export-vectors.json"))?;
    ensure(SUITE, doc["protocol"].as_str() == Some("CPS-014"), || {
        format!("unexpected protocol: {:?}", doc["protocol"])
    })?;
    let vectors = doc["vectors"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing vectors array"))?;
    ensure(SUITE, vectors.len() == 43, || {
        format!("expected 43 export vectors, found {}", vectors.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    for case in vectors {
        let id = case["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "vector missing id"))?;
        ensure(SUITE, seen_ids.insert(id.to_string()), || {
            format!("duplicate export vector id {id:?}")
        })?;
        let input = &case["input"];
        let mut audited = false;

        let eval_res: Result<&'static str, &'static str> = (|| {
            let scope: ExportScope =
                serde_json::from_value(input["scope"].clone()).map_err(|_| "validation-failed")?;
            let actor = build_authority(&input["facts"]).map_err(|_| "validation-failed")?;
            if input["operation"].as_str() == Some("download") {
                scope.authorize_download(&actor).map_err(|e| e.code())?;
                return Ok("none");
            }
            if input["operation"].as_str() != Some("create") {
                return Err("validation-failed");
            }
            let _: ExportFormat =
                serde_json::from_value(input["format"].clone()).map_err(|_| "validation-failed")?;
            let hour_limit: u32 = match input.get("hour_limit") {
                Some(v) => serde_json::from_value(v.clone()).map_err(|_| "validation-failed")?,
                None => 0,
            };
            let prior_exports: u32 = match input.get("prior_exports") {
                Some(v) => serde_json::from_value(v.clone()).map_err(|_| "validation-failed")?,
                None => 0,
            };
            let admission = scope
                .admit(&actor, hour_limit, prior_exports)
                .map_err(|e| e.code())?;
            if admission.scope() != scope {
                return Err("internal-error");
            }
            audited = true;
            let snapshot_auth = match input.get("snapshot") {
                Some(snap) => Some(build_authority(snap).map_err(|_| "validation-failed")?),
                None => None,
            };
            let snap = admission
                .authorize_snapshot(snapshot_auth.as_ref().unwrap_or(&actor))
                .map_err(|e| e.code())?;
            Ok(snap.projection().as_str())
        })();

        let (result, projection) = match eval_res {
            Ok(proj) => ("allowed", proj),
            Err(code) => (code, "none"),
        };
        let actual = json!({
            "result": result,
            "audited": audited,
            "projection": projection,
        });
        ensure(SUITE, actual == case["expected"], || {
            format!("{id}: got {actual}, want {}", case["expected"])
        })?;
    }

    Ok(vectors.len())
}

/// Verifies CPS-015 `network-scope-vectors.json` across all 96 network access preflight cases.
pub fn verify_network_scope_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "network-scope-vectors";

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct ScopeCase {
        action: String,
        scopes: Vec<String>,
        reset: bool,
        binding: String,
        member: bool,
        expected: String,
    }

    fn parse_scope(s: &str) -> Result<Scope, ConformanceError> {
        match s {
            "read" => Ok(Scope::Read),
            "write" => Ok(Scope::Write),
            other => Err(ConformanceError::new(
                SUITE,
                format!("invalid scope {other:?}"),
            )),
        }
    }

    let doc = read_json_file(SUITE, &protocols_dir.join("network-scope-vectors.json"))?;
    ensure(SUITE, doc["protocol"].as_str() == Some("CPS-015"), || {
        format!("unexpected protocol: {:?}", doc["protocol"])
    })?;
    let cases: Vec<ScopeCase> = serde_json::from_value(doc["cases"].clone())
        .map_err(|e| ConformanceError::new(SUITE, format!("invalid cases: {e}")))?;
    ensure(SUITE, cases.len() == 96, || {
        format!("expected 96 network-scope cases, found {}", cases.len())
    })?;

    for (idx, c) in cases.iter().enumerate() {
        let scopes: Vec<Scope> = c
            .scopes
            .iter()
            .map(|s| parse_scope(s))
            .collect::<Result<_, _>>()?;
        let required = parse_scope(&c.action)?;
        let binding = match c.binding.as_str() {
            "any" => Binding::Any,
            "same" => Binding::Only("demo"),
            "other" => Binding::Only("Demo"),
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("case {idx}: invalid binding {other:?}"),
                ));
            }
        };
        let mut lazy_violation = false;
        let res = network_preflight(&scopes, c.reset, binding, "demo", required, |id| {
            if id != "demo"
                || c.binding == "other"
                || !scopes.contains(&required)
                || (c.reset && required == Scope::Write)
            {
                lazy_violation = true;
            }
            c.member
        });
        ensure(SUITE, !lazy_violation, || {
            format!("case {idx}: membership callback invoked before prior guards")
        })?;
        let actual = match res {
            Ok(()) => "continue",
            Err(err) => err.code(),
        };
        ensure(SUITE, actual == c.expected, || {
            format!("case {idx}: got {actual:?}, want {:?}", c.expected)
        })?;
    }

    Ok(cases.len())
}

/// Verifies CPS-010 `signal-vectors.json` across all 32 velocity and reciprocal preflight cases.
pub fn verify_signal_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "signal-vectors";

    fn parse_kind(val: &Value) -> Result<SignalKind, ConformanceError> {
        match val.as_str() {
            Some("velocity") => Ok(SignalKind::Velocity),
            Some("reciprocal") => Ok(SignalKind::Reciprocal),
            other => Err(ConformanceError::new(
                SUITE,
                format!("unknown signal kind {other:?}"),
            )),
        }
    }

    // Keep account identifiers distinct from member identifiers throughout.
    fn account_for(member: &str) -> Result<&'static str, ConformanceError> {
        match member {
            "A" => Ok("account-3"),
            "B" => Ok("account-2"),
            "C" => Ok("account-1"),
            other => Err(ConformanceError::new(
                SUITE,
                format!("unknown member {other:?}"),
            )),
        }
    }

    let doc = read_json_file(SUITE, &protocols_dir.join("signal-vectors.json"))?;
    ensure(SUITE, doc["protocol"].as_str() == Some("CPS-010"), || {
        format!("unexpected protocol: {:?}", doc["protocol"])
    })?;
    let cases = doc["cases"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing cases array"))?;
    ensure(SUITE, cases.len() == 32, || {
        format!("expected 32 signal cases, found {}", cases.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    for case in cases {
        let id = case["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "case missing id"))?;
        ensure(SUITE, seen_ids.insert(id.to_string()), || {
            format!("duplicate signal case id {id:?}")
        })?;
        let input = &case["input"];
        let kind = parse_kind(&input["kind"])?;
        let rule = SignalRule {
            enabled: input["enabled"]
                .as_bool()
                .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: missing enabled")))?,
            threshold: u32::try_from(
                input["threshold"]
                    .as_u64()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: threshold")))?,
            )
            .map_err(|_| ConformanceError::new(SUITE, format!("{id}: threshold u32")))?,
            window_ms: input["window_ms"]
                .as_i64()
                .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: window_ms")))?,
        };
        let now_ms = input["now_ms"]
            .as_i64()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: now_ms")))?;
        let member = input["member"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: member")))?;
        let trigger = match kind {
            SignalKind::Velocity => SignalTrigger::Proposal(member),
            SignalKind::Reciprocal => {
                let other = input["other"]
                    .as_str()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: other")))?;
                SignalTrigger::Completion(
                    SignalParty {
                        member,
                        account: account_for(member)?,
                    },
                    SignalParty {
                        member: other,
                        account: account_for(other)?,
                    },
                )
            }
        };

        let hist_arr = input["history"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: history")))?;
        let mut history = Vec::with_capacity(hist_arr.len());
        for row in hist_arr {
            history.push(SignalEvent {
                network: row["network"]
                    .as_str()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: row.network")))?,
                trade: row["kind"].as_str() == Some("trade"),
                creator: row["creator"]
                    .as_str()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: row.creator")))?,
                payer: account_for(
                    row["payer"]
                        .as_str()
                        .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: row.payer")))?,
                )?,
                payee: account_for(
                    row["payee"]
                        .as_str()
                        .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: row.payee")))?,
                )?,
                age_ms: row["age_ms"]
                    .as_i64()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: row.age_ms")))?,
                completed: row["completed"]
                    .as_bool()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: row.completed")))?,
            });
        }

        let prior_arr = input["prior"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: prior")))?;
        let mut prior = Vec::with_capacity(prior_arr.len());
        for row in prior_arr {
            prior.push(SignalKey {
                network: row["network"]
                    .as_str()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: prior.network")))?,
                kind: parse_kind(&row["kind"])?,
                member: row["member"]
                    .as_str()
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: prior.member")))?,
                other: row["other"].as_str().filter(|s| !s.is_empty()),
                period_start_ms: row["period_start_ms"].as_i64().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("{id}: prior.period_start_ms"))
                })?,
            });
        }

        let eval = signal_preflight("N", now_ms, rule, trigger, &history, &prior)
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: {e}")))?;
        ensure(
            SUITE,
            eval.key.network == "N" && eval.key.kind == kind,
            || format!("{id}: key network/kind mismatch"),
        )?;
        let actual = json!({
            "observed": eval.observed,
            "period_start_ms": eval.key.period_start_ms,
            "member": eval.key.member,
            "other": eval.key.other.unwrap_or(""),
            "raised": eval.candidate,
        });
        ensure(SUITE, actual == case["expected"], || {
            format!("{id}: got {actual}, want {}", case["expected"])
        })?;
    }

    Ok(cases.len())
}

/// Verifies CPS-016 `settlement-compatibility-vectors.json` migration, replay, and forward settlement.
pub fn verify_settlement_compatibility_vectors(
    protocols_dir: &Path,
) -> Result<usize, ConformanceError> {
    const SUITE: &str = "settlement-compatibility-vectors";

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct CompatTrace {
        protocol: String,
        version: String,
        source_schema: u32,
        default_credit_limit_minor: String,
        legacy_amount_minor: String,
        forward_amount_minor: String,
        proposal_tick_ms: i64,
        legacy_accept_tick_ms: i64,
        forward_accept_tick_ms: i64,
        proposal_expires_tick_ms: i64,
        retry_lifetime_ms: i64,
        migrated: ProjectionCheck,
        settled: ProjectionCheck,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct ProjectionCheck {
        ledger_seq: u64,
        posted_status: TxStatus,
        payer_balance_minor: String,
        payee_balance_minor: String,
        payer_reserved_minor: String,
        entries: usize,
        legacy_unverified_debits: usize,
        witnessed_debits: usize,
    }

    fn check_projection(
        kernel: &LedgerKernel,
        tx: &Transaction,
        now: i64,
        expected: &ProjectionCheck,
        label: &str,
    ) -> Result<(), ConformanceError> {
        ensure(
            SUITE,
            tx.ledger_seq == Some(expected.ledger_seq) && tx.status == expected.posted_status,
            || format!("{label}: tx ledger_seq/status mismatch"),
        )?;
        let payer_bal = kernel
            .account("payer")
            .map(|a| format_minor_wire(a.balance))
            .unwrap_or_default();
        let payee_bal = kernel
            .account("payee")
            .map(|a| format_minor_wire(a.balance))
            .unwrap_or_default();
        let reserved = format_minor_wire(kernel.reserved_outgoing("payer", now));
        ensure(
            SUITE,
            payer_bal == expected.payer_balance_minor
                && payee_bal == expected.payee_balance_minor
                && reserved == expected.payer_reserved_minor,
            || format!("{label}: balance/reservation mismatch"),
        )?;
        ensure(
            SUITE,
            kernel.entries().len() == expected.entries
                && kernel.credit_checks().len()
                    == expected.legacy_unverified_debits + expected.witnessed_debits
                && kernel.verify_ledger().ok,
            || format!("{label}: entry/witness/reconcile mismatch"),
        )?;
        Ok(())
    }

    let doc = read_json_file(
        SUITE,
        &protocols_dir.join("settlement-compatibility-vectors.json"),
    )?;
    let trace: CompatTrace = serde_json::from_value(doc)
        .map_err(|e| ConformanceError::new(SUITE, format!("invalid fixture: {e}")))?;

    ensure(
        SUITE,
        trace.protocol == "CPS-016" && !trace.version.is_empty(),
        || format!("unexpected protocol {:?}", trace.protocol),
    )?;
    ensure(SUITE, trace.source_schema == 23, || {
        format!("expected source_schema 23, got {}", trace.source_schema)
    })?;
    let default_limit = parse_minor_wire(&trace.default_credit_limit_minor, true)
        .map_err(|e| ConformanceError::new(SUITE, format!("default_credit_limit_minor: {e}")))?;
    let legacy_amount = parse_minor_wire(&trace.legacy_amount_minor, false)
        .map_err(|e| ConformanceError::new(SUITE, format!("legacy_amount_minor: {e}")))?;
    let forward_amount = parse_minor_wire(&trace.forward_amount_minor, false)
        .map_err(|e| ConformanceError::new(SUITE, format!("forward_amount_minor: {e}")))?;

    ensure(
        SUITE,
        trace.proposal_tick_ms <= trace.legacy_accept_tick_ms
            && trace.legacy_accept_tick_ms < trace.forward_accept_tick_ms
            && trace.forward_accept_tick_ms < trace.proposal_expires_tick_ms
            && (trace.forward_accept_tick_ms - trace.legacy_accept_tick_ms)
                < trace.retry_lifetime_ms
            && legacy_amount + forward_amount <= default_limit,
        || "temporal or credit limit ordering violated in fixture".to_string(),
    )?;

    let mut kernel = LedgerKernel::with_idempotency_ttl(
        LedgerConfig {
            default_credit_limit: default_limit,
            decimals: 0,
            max_tx_amount: None,
        },
        trace.retry_lifetime_ms,
    )
    .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;

    for account in ["payer", "payee"] {
        kernel
            .create_account(account, false, AccountState::Active)
            .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;
    }

    let legacy = kernel
        .propose_transfer(ProposeTransferRequest {
            proposer_account_id: "payer".into(),
            payer_account_id: "payer".into(),
            payee_account_id: "payee".into(),
            amount: legacy_amount,
            idempotency_key: "propose-legacy".into(),
            now: trace.proposal_tick_ms,
            expires_at: Some(trace.proposal_expires_tick_ms),
            note: None,
        })
        .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;
    let forward = kernel
        .propose_transfer(ProposeTransferRequest {
            proposer_account_id: "payer".into(),
            payer_account_id: "payer".into(),
            payee_account_id: "payee".into(),
            amount: forward_amount,
            idempotency_key: "propose-forward".into(),
            now: trace.proposal_tick_ms,
            expires_at: Some(trace.proposal_expires_tick_ms),
            note: None,
        })
        .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;

    let legacy_req = AcceptTransferRequest {
        tx_id: legacy.id,
        actor_account_id: "payee".into(),
        idempotency_key: "accept-legacy".into(),
        now: trace.legacy_accept_tick_ms,
    };
    let legacy_tx = kernel
        .accept_transfer(legacy_req.clone())
        .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;
    check_projection(
        &kernel,
        &legacy_tx,
        trace.forward_accept_tick_ms,
        &trace.migrated,
        "migrated",
    )?;

    let before = kernel.clone();
    let mut replay = legacy_req;
    replay.now = trace.forward_accept_tick_ms;
    let replayed = kernel
        .accept_transfer(replay.clone())
        .map_err(|e| ConformanceError::new(SUITE, format!("legacy replay: {e}")))?;
    ensure(SUITE, replayed == legacy_tx && kernel == before, || {
        "legacy replay mutated state or returned mismatched transaction".to_string()
    })?;

    replay.tx_id = forward.id.clone();
    let conflict = kernel.accept_transfer(replay);
    ensure(
        SUITE,
        conflict == Err(LedgerError::IdempotencyKeyReused) && kernel == before,
        || format!("expected IdempotencyKeyReused, got {conflict:?}"),
    )?;

    let forward_req = AcceptTransferRequest {
        tx_id: forward.id,
        actor_account_id: "payee".into(),
        idempotency_key: "accept-forward".into(),
        now: trace.forward_accept_tick_ms,
    };
    let settled_tx = kernel
        .accept_transfer(forward_req.clone())
        .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;
    check_projection(
        &kernel,
        &settled_tx,
        trace.forward_accept_tick_ms,
        &trace.settled,
        "settled",
    )?;

    let after = kernel.clone();
    let forward_replay = kernel
        .accept_transfer(forward_req)
        .map_err(|e| ConformanceError::new(SUITE, format!("forward replay: {e}")))?;
    ensure(
        SUITE,
        forward_replay == settled_tx && kernel == after,
        || "forward replay mutated state or returned mismatched transaction".to_string(),
    )?;

    Ok(5)
}

/// Verifies CPS-016 `atomicity-vectors.json` rollback-on-fault, retry settlement,
/// and idempotent replay across all 14 `fail_after` points plus `fail_commit`.
pub fn verify_atomicity_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "atomicity-vectors";
    const EXPECTED_POINTS: [&str; 14] = [
        "ledger-sequence",
        "debit-entry",
        "credit-evidence",
        "payer-balance",
        "credit-entry",
        "payee-balance",
        "transaction-completion",
        "status-event",
        "acceptance-notification",
        "audit-event",
        "first-audit-subject",
        "second-audit-subject",
        "audit-head",
        "retry-record",
    ];

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct AtomicityExpected {
        failed: String,
        retry: String,
        reopen_replay: String,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct AtomicityFixture {
        protocol: String,
        version: String,
        baseline: String,
        amount_minor: String,
        fail_after: Vec<String>,
        fail_commit: bool,
        expected: AtomicityExpected,
    }

    let doc = read_json_file(SUITE, &protocols_dir.join("atomicity-vectors.json"))?;
    let fixture: AtomicityFixture = serde_json::from_value(doc)
        .map_err(|e| ConformanceError::new(SUITE, format!("invalid fixture: {e}")))?;

    ensure(
        SUITE,
        fixture.protocol == "CPS-016"
            && !fixture.version.is_empty()
            && !fixture.baseline.is_empty(),
        || format!("unexpected protocol header {:?}", fixture.protocol),
    )?;
    let amount = parse_minor_wire(&fixture.amount_minor, false)
        .map_err(|e| ConformanceError::new(SUITE, format!("amount_minor: {e}")))?;
    ensure(SUITE, amount == 60, || {
        format!("expected amount_minor 60, got {amount}")
    })?;
    ensure(SUITE, fixture.fail_commit, || {
        "expected fail_commit == true".to_string()
    })?;
    ensure(
        SUITE,
        fixture.expected.failed == "unchanged"
            && fixture.expected.retry == "posted"
            && fixture.expected.reopen_replay == "unchanged",
        || "unexpected atomicity expected outcomes".to_string(),
    )?;

    let expected_set: BTreeSet<&str> = EXPECTED_POINTS.into_iter().collect();
    let actual_set: BTreeSet<&str> = fixture.fail_after.iter().map(String::as_str).collect();
    ensure(
        SUITE,
        fixture.fail_after.len() == EXPECTED_POINTS.len() && actual_set == expected_set,
        || "fail_after must contain all 14 distinct CPS-016 fault points".to_string(),
    )?;

    let guards = AcceptanceGuards {
        network_frozen: false,
        actor_authorized: true,
        terms_accepted: true,
        trading_enabled: true,
        counterparty_active: true,
        payer_blocked: false,
    };

    let mut fault_points: Vec<&str> = fixture.fail_after.iter().map(String::as_str).collect();
    fault_points.push("commit");

    for point in &fault_points {
        let mut kernel = LedgerKernel::with_idempotency_ttl(
            LedgerConfig {
                default_credit_limit: amount * 2,
                decimals: 0,
                max_tx_amount: None,
            },
            604_800_000,
        )
        .map_err(|e| ConformanceError::new(SUITE, format!("{point}: {e}")))?;
        for account in ["payer", "payee"] {
            kernel
                .create_account(account, false, AccountState::Active)
                .map_err(|e| ConformanceError::new(SUITE, format!("{point}: {e}")))?;
        }
        let proposed = kernel
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "payer".into(),
                payer_account_id: "payer".into(),
                payee_account_id: "payee".into(),
                amount,
                idempotency_key: format!("propose-{point}"),
                now: 1_000,
                expires_at: Some(60_000),
                note: None,
            })
            .map_err(|e| ConformanceError::new(SUITE, format!("{point}: {e}")))?;

        let req = AcceptTransferRequest {
            tx_id: proposed.id.clone(),
            actor_account_id: "payee".into(),
            idempotency_key: format!("accept-{point}"),
            now: 2_000,
        };

        // Step 1: Inject fault before commit and verify complete rollback.
        let before_fault = kernel.clone();
        let mut staged_on_fault = None;
        let fault_res = kernel.accept_transfer_guarded(req.clone(), guards, |tx| {
            staged_on_fault = Some(tx.clone());
            Err(LedgerError::AuditFailed)
        });
        ensure(
            SUITE,
            fault_res == Err(LedgerError::AuditFailed)
                && staged_on_fault
                    .as_ref()
                    .is_some_and(|tx| tx.status == TxStatus::Completed && tx.ledger_seq == Some(1))
                && kernel == before_fault
                && kernel.ledger_seq() == 0
                && kernel.entries().is_empty()
                && kernel.credit_checks().is_empty()
                && kernel.reserved_outgoing("payer", 2_000) == amount
                && kernel.account("payer").map(|a| a.balance) == Some(0)
                && kernel.account("payee").map(|a| a.balance) == Some(0)
                && kernel.verify_ledger().ok,
            || format!("{point}: failed attempt did not leave durable state unchanged"),
        )?;

        // Step 2: Reopen durable state and retry with identical key/payload without fault.
        let mut reopened = kernel.clone();
        let mut published = 0usize;
        let mut staged_on_retry = None;
        let posted = reopened
            .accept_transfer_guarded(req.clone(), guards, |tx| {
                staged_on_retry = Some(tx.clone());
                Ok(())
            })
            .map_err(|e| ConformanceError::new(SUITE, format!("{point} retry: {e}")))?;
        if staged_on_retry.is_some() {
            published += 1;
        }
        ensure(
            SUITE,
            posted.status == TxStatus::Completed
                && posted.ledger_seq == Some(1)
                && posted.accepted_by.as_deref() == Some("payee")
                && posted.completed_at == Some(2_000)
                && staged_on_retry.as_ref() == Some(&posted)
                && published == 1
                && reopened.ledger_seq() == 1
                && reopened.entries().len() == 2
                && reopened.credit_checks().len() == 1
                && reopened.reserved_outgoing("payer", 2_000) == 0
                && reopened.account("payer").map(|a| a.balance) == Some(-amount)
                && reopened.account("payee").map(|a| a.balance) == Some(amount)
                && reopened.verify_ledger().ok,
            || format!("{point}: retry did not commit clean single settlement"),
        )?;

        // Step 3: Reopen again and replay within retry lifetime — state unchanged, no 2nd audit.
        let mut reopened_again = reopened.clone();
        let replayed = reopened_again
            .accept_transfer_guarded(req, guards, |_| {
                published += 1;
                Ok(())
            })
            .map_err(|e| ConformanceError::new(SUITE, format!("{point} replay: {e}")))?;
        ensure(
            SUITE,
            replayed == posted
                && reopened_again == reopened
                && published == 1
                && reopened_again.verify_ledger().ok,
            || format!("{point}: reopen replay violated idempotency or published duplicate audit"),
        )?;
    }

    Ok(fault_points.len())
}
