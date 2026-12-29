//! Conformance verification suites for CPS-010, CPS-011, CPS-012, CPS-014,
//! CPS-015, CPS-016, and CPS-017 vector files in `docs/protocols/`.

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use circula_core::dispute::{
    plan_decision, Decision, DecisionError, Participation, Reviewer, Role,
};
use circula_core::dual_control::{Command, DualControl, Posting, PostingKind};
use circula_core::export::{Authority, ExportFormat, ExportScope, Identity, Principal};
use circula_core::ledger::{Account, Entry, PostingCreditCheck};
use circula_core::money::{
    format_minor_wire, parse_minor_wire, parse_minor_wire_profile, parse_minor_wire_signed,
    MinorWireProfile,
};
use circula_core::network_access::{preflight as network_preflight, Binding, Scope};
use circula_core::snapshot::{
    verify_snapshot, AccountRow, CreditCheckRow, CreditEvidence, CreditWitness, EntryRow,
    LedgerSnapshot, LimitOverride, PolicyRow, SnapshotReport, TransactionRow,
};
use circula_core::{
    AcceptTransferRequest, AcceptanceGuards, AccountState, DisputeStatus, LedgerConfig,
    LedgerError, LedgerKernel, ProposeTransferRequest, Transaction, TxStatus,
};
use circula_crypto::audit::{audit_hash, verify_audit_chain, AuditChainReport, AuditEventRecord};
use circula_econ::signal::{
    preflight as signal_preflight, Event as SignalEvent, Key as SignalKey, Kind as SignalKind,
    Party as SignalParty, Rule as SignalRule, Trigger as SignalTrigger,
};
use serde::{Deserialize, Serialize};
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
    struct DisputeVector {
        id: String,
        input: DisputeInput,
        expected: Value,
    }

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
    let vectors: Vec<DisputeVector> = serde_json::from_value(doc["vectors"].clone())
        .map_err(|e| ConformanceError::new(SUITE, format!("invalid vectors: {e}")))?;
    ensure(SUITE, vectors.len() == 46, || {
        format!("expected 46 dispute vectors, found {}", vectors.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    for case in &vectors {
        let id = &case.id;
        ensure(SUITE, seen_ids.insert(id.clone()), || {
            format!("duplicate dispute vector id {id:?}")
        })?;
        let input = &case.input;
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

        // Unknown fixture commands fail conformance directly instead of being masked as domain validation errors.
        let decision = match input.command.as_str() {
            "resolve" => match serde_json::from_value(Value::String(input.outcome.clone())) {
                Ok(outcome) => Some(Decision::Resolve {
                    status: DisputeStatus::UnderReview,
                    responded: input.responded,
                    response_due_ms: input.response_due_ms,
                    waive_reason: input.waive_reason.as_deref(),
                    outcome,
                }),
                Err(_) => None,
            },
            "rereview" => match serde_json::from_value(Value::String(input.outcome.clone())) {
                Ok(outcome) => Some(Decision::ReReview {
                    requested: true,
                    network_active: !input.network_inactive,
                    competing_dispute: input.competing_dispute,
                    outcome,
                }),
                Err(_) => None,
            },
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("{id}: unknown dispute command {other:?}"),
                ));
            }
        };

        let actual = match decision {
            None => json!({ "result": DecisionError::ValidationFailed.code() }),
            Some(decision) => match plan_decision(
                &reviewer,
                decision,
                input.rationale.as_deref().unwrap_or("ok"),
                remaining,
                amount,
            ) {
                Ok(plan) => {
                    if let Some(reason) = plan.waiver_used {
                        ensure(
                            SUITE,
                            Some(reason) == input.waive_reason.as_deref().map(str::trim),
                            || {
                                format!(
                                    "{id}: plan.waiver_used {reason:?} disagreed with trimmed waive_reason {:?}",
                                    input.waive_reason
                                )
                            },
                        )?;
                    }
                    json!({
                        "result": "allowed",
                        "reversal": plan.reversal.to_string(),
                        "waived": plan.waiver_used.is_some(),
                    })
                }
                Err(err) => json!({ "result": err.code() }),
            },
        };

        ensure(SUITE, actual == case.expected, || {
            format!("{id}: got {actual}, want {}", case.expected)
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
    struct ExportVector {
        id: String,
        input: ExportInput,
        expected: Value,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct ExportInput {
        operation: String,
        scope: String,
        format: Option<String>,
        facts: ExportFacts,
        snapshot: Option<ExportFacts>,
        hour_limit: Option<u32>,
        prior_exports: Option<u32>,
    }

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

    fn build_authority(id: &str, f: &ExportFacts) -> Result<Authority<'static>, ConformanceError> {
        let actor = match f.actor.as_str() {
            "system" => Principal::System,
            "anonymous" => Principal::Anonymous,
            "nonmember" => Principal::Nonmember,
            _ => Principal::Member(
                serde_json::from_value(Value::String(f.actor.clone())).map_err(|e| {
                    ConformanceError::new(SUITE, format!("{id}: invalid actor {:?}: {e}", f.actor))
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
    let vectors: Vec<ExportVector> = serde_json::from_value(doc["vectors"].clone())
        .map_err(|e| ConformanceError::new(SUITE, format!("invalid vectors: {e}")))?;
    ensure(SUITE, vectors.len() == 43, || {
        format!("expected 43 export vectors, found {}", vectors.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    for case in &vectors {
        let id = &case.id;
        ensure(SUITE, seen_ids.insert(id.clone()), || {
            format!("duplicate export vector id {id:?}")
        })?;
        let input = &case.input;

        // Non-input fixture errors (facts, snapshot, operation, hour_limit, prior_exports,
        // missing format on create) fail conformance directly as ConformanceError.
        let actor = build_authority(id, &input.facts)?;
        let snapshot_auth = input
            .snapshot
            .as_ref()
            .map(|snap| build_authority(id, snap))
            .transpose()?;

        let (result, audited, projection) = match input.operation.as_str() {
            "download" => {
                ensure(
                    SUITE,
                    input.format.is_none()
                        && input.snapshot.is_none()
                        && input.hour_limit.is_none()
                        && input.prior_exports.is_none(),
                    || format!("{id}: download vector must not specify create-only fields"),
                )?;
                match serde_json::from_value::<ExportScope>(Value::String(input.scope.clone())) {
                    Err(_) => ("validation-failed", false, "none"),
                    Ok(scope) => match scope.authorize_download(&actor) {
                        Ok(()) => ("allowed", false, "none"),
                        Err(err) => (err.code(), false, "none"),
                    },
                }
            }
            "create" => {
                let format_str = input.format.as_deref().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("{id}: create vector missing format"))
                })?;
                let hour_limit = input.hour_limit.unwrap_or(0);
                let prior_exports = input.prior_exports.unwrap_or(0);

                match serde_json::from_value::<ExportScope>(Value::String(input.scope.clone())) {
                    Err(_) => ("validation-failed", false, "none"),
                    Ok(scope) => {
                        match serde_json::from_value::<ExportFormat>(Value::String(
                            format_str.to_string(),
                        )) {
                            Err(_) => ("validation-failed", false, "none"),
                            Ok(_) => match scope.admit(&actor, hour_limit, prior_exports) {
                                Err(err) => (err.code(), false, "none"),
                                Ok(admission) => {
                                    ensure(SUITE, admission.scope() == scope, || {
                                        format!(
                                            "{id}: admission.scope() {:?} disagreed with scope {:?}",
                                            admission.scope(),
                                            scope
                                        )
                                    })?;
                                    match admission.authorize_snapshot(
                                        snapshot_auth.as_ref().unwrap_or(&actor),
                                    ) {
                                        Ok(snap) => ("allowed", true, snap.projection().as_str()),
                                        Err(err) => (err.code(), true, "none"),
                                    }
                                }
                            },
                        }
                    }
                }
            }
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("{id}: unknown export operation {other:?}"),
                ));
            }
        };

        let actual = json!({
            "result": result,
            "audited": audited,
            "projection": projection,
        });
        ensure(SUITE, actual == case.expected, || {
            format!("{id}: got {actual}, want {}", case.expected)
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

    fn parse_scope(s: &str) -> Result<(Scope, u8), ConformanceError> {
        match s {
            "read" => Ok((Scope::Read, 0)),
            "write" => Ok((Scope::Write, 1)),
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

    let mut seen_inputs = BTreeSet::new();
    for (idx, c) in cases.iter().enumerate() {
        let mut scopes = Vec::with_capacity(c.scopes.len());
        let mut scope_ids = BTreeSet::new();
        for s in &c.scopes {
            let (scope, ord) = parse_scope(s)?;
            ensure(SUITE, scope_ids.insert(ord), || {
                format!("case {idx}: duplicate scope {s:?} within scopes array")
            })?;
            scopes.push(scope);
        }
        let (required, required_ord) = parse_scope(&c.action)?;
        let binding_ord = match c.binding.as_str() {
            "any" => 0u8,
            "same" => 1u8,
            "other" => 2u8,
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("case {idx}: invalid binding {other:?}"),
                ));
            }
        };
        let tuple_key = (required_ord, scope_ids, c.reset, binding_ord, c.member);
        ensure(SUITE, seen_inputs.insert(tuple_key), || {
            format!("case {idx}: duplicate network-scope input tuple")
        })?;
        let binding = match c.binding.as_str() {
            "any" => Binding::Any,
            "same" => Binding::Only("demo"),
            "other" => Binding::Only("Demo"),
            _ => unreachable!("binding validated above"),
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

    ensure(SUITE, seen_inputs.len() == 96, || {
        format!(
            "expected 96 distinct input tuples, found {}",
            seen_inputs.len()
        )
    })?;

    Ok(cases.len())
}

/// Verifies CPS-010 `signal-vectors.json` across all 32 velocity and reciprocal preflight cases.
pub fn verify_signal_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "signal-vectors";

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct SignalDoc {
        protocol: String,
        version: String,
        baseline: String,
        cases: Vec<SignalCase>,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct SignalCase {
        id: String,
        input: SignalInput,
        expected: SignalExpected,
    }

    #[derive(Deserialize, Clone, Copy, PartialEq, Eq)]
    #[serde(rename_all = "lowercase")]
    enum SignalKindWire {
        Velocity,
        Reciprocal,
    }

    impl SignalKindWire {
        const fn into_kind(self) -> SignalKind {
            match self {
                Self::Velocity => SignalKind::Velocity,
                Self::Reciprocal => SignalKind::Reciprocal,
            }
        }
    }

    #[derive(Deserialize, Clone, Copy, PartialEq, Eq)]
    #[serde(rename_all = "lowercase")]
    enum SignalHistoryKind {
        Trade,
        Adjustment,
        Reversal,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct SignalInput {
        kind: SignalKindWire,
        enabled: bool,
        now_ms: i64,
        window_ms: i64,
        threshold: u32,
        member: String,
        other: String,
        history: Vec<SignalHistoryRow>,
        prior: Vec<SignalPriorRow>,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct SignalHistoryRow {
        kind: SignalHistoryKind,
        network: String,
        creator: String,
        payer: String,
        payee: String,
        age_ms: i64,
        completed: bool,
    }

    #[derive(Deserialize)]
    #[serde(deny_unknown_fields)]
    struct SignalPriorRow {
        network: String,
        kind: SignalKindWire,
        member: String,
        other: String,
        period_start_ms: i64,
    }

    #[derive(Debug, Deserialize, PartialEq, Eq)]
    #[serde(deny_unknown_fields)]
    struct SignalExpected {
        observed: usize,
        period_start_ms: i64,
        member: String,
        other: String,
        raised: bool,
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

    let doc_value = read_json_file(SUITE, &protocols_dir.join("signal-vectors.json"))?;
    let doc: SignalDoc = serde_json::from_value(doc_value)
        .map_err(|e| ConformanceError::new(SUITE, format!("invalid fixture: {e}")))?;
    ensure(
        SUITE,
        doc.protocol == "CPS-010" && !doc.version.is_empty() && !doc.baseline.is_empty(),
        || format!("unexpected protocol header {:?}", doc.protocol),
    )?;
    ensure(SUITE, doc.cases.len() == 32, || {
        format!("expected 32 signal cases, found {}", doc.cases.len())
    })?;

    let mut seen_ids = BTreeSet::new();
    for case in &doc.cases {
        let id = &case.id;
        ensure(SUITE, seen_ids.insert(id.clone()), || {
            format!("duplicate signal case id {id:?}")
        })?;
        let input = &case.input;
        let kind = input.kind.into_kind();
        let rule = SignalRule {
            enabled: input.enabled,
            threshold: input.threshold,
            window_ms: input.window_ms,
        };
        let trigger = match kind {
            SignalKind::Velocity => {
                ensure(SUITE, input.other.is_empty(), || {
                    format!(
                        "{id}: velocity case must have empty other, got {:?}",
                        input.other
                    )
                })?;
                SignalTrigger::Proposal(input.member.as_str())
            }
            SignalKind::Reciprocal => {
                ensure(SUITE, !input.other.is_empty(), || {
                    format!("{id}: reciprocal case missing other member")
                })?;
                SignalTrigger::Completion(
                    SignalParty {
                        member: input.member.as_str(),
                        account: account_for(&input.member)?,
                    },
                    SignalParty {
                        member: input.other.as_str(),
                        account: account_for(&input.other)?,
                    },
                )
            }
        };

        let mut history = Vec::with_capacity(input.history.len());
        for row in &input.history {
            history.push(SignalEvent {
                network: row.network.as_str(),
                trade: row.kind == SignalHistoryKind::Trade,
                creator: row.creator.as_str(),
                payer: account_for(&row.payer)?,
                payee: account_for(&row.payee)?,
                age_ms: row.age_ms,
                completed: row.completed,
            });
        }

        let mut prior = Vec::with_capacity(input.prior.len());
        for row in &input.prior {
            let prior_kind = row.kind.into_kind();
            let prior_other = match prior_kind {
                SignalKind::Velocity => {
                    ensure(SUITE, row.other.is_empty(), || {
                        format!("{id}: velocity prior key must have empty other")
                    })?;
                    None
                }
                SignalKind::Reciprocal => {
                    ensure(SUITE, !row.other.is_empty(), || {
                        format!("{id}: reciprocal prior key missing other")
                    })?;
                    Some(row.other.as_str())
                }
            };
            prior.push(SignalKey {
                network: row.network.as_str(),
                kind: prior_kind,
                member: row.member.as_str(),
                other: prior_other,
                period_start_ms: row.period_start_ms,
            });
        }

        let eval = signal_preflight("N", input.now_ms, rule, trigger, &history, &prior)
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: {e}")))?;
        ensure(
            SUITE,
            eval.key.network == "N" && eval.key.kind == kind,
            || format!("{id}: key network/kind mismatch"),
        )?;
        let actual = SignalExpected {
            observed: eval.observed,
            period_start_ms: eval.key.period_start_ms,
            member: eval.key.member.to_string(),
            other: eval.key.other.unwrap_or("").to_string(),
            raised: eval.candidate,
        };
        ensure(SUITE, actual == case.expected, || {
            format!("{id}: got {actual:?}, want {:?}", case.expected)
        })?;
    }

    Ok(doc.cases.len())
}

struct SnapshotProjection<'a> {
    suite: &'static str,
    label: &'a str,
    network_id: &'a str,
    default_credit_limit: i64,
    accounts: &'a [&'a Account],
    transactions: &'a [&'a Transaction],
    entries: &'a [Entry],
    credit_checks: &'a [PostingCreditCheck],
    legacy_tx_id: Option<&'a str>,
}

impl SnapshotProjection<'_> {
    fn verify_with<T>(
        &self,
        f: impl FnOnce(&SnapshotReport<'_>) -> Result<T, ConformanceError>,
    ) -> Result<T, ConformanceError> {
        let policies = [PolicyRow {
            network_id: self.network_id,
            version: 1,
            default_credit_limit: self.default_credit_limit,
        }];
        let account_rows: Vec<AccountRow<'_>> = self
            .accounts
            .iter()
            .map(|a| AccountRow {
                network_id: self.network_id,
                id: a.id.as_str(),
                is_system: a.is_system,
                balance: a.balance,
            })
            .collect();
        let tx_rows: Vec<TransactionRow<'_>> = self
            .transactions
            .iter()
            .map(|t| TransactionRow {
                network_id: self.network_id,
                id: t.id.as_str(),
                kind: t.kind,
                status: t.status,
                amount: t.amount,
                reversed_total: t.reversed_total,
                original_tx_id: t.original_tx_id.as_deref(),
            })
            .collect();

        let entry_ids: Vec<String> = self
            .entries
            .iter()
            .map(|e| format!("entry-{}", e.id))
            .collect();
        let mut entry_rows = Vec::with_capacity(self.entries.len());
        let mut entry_id_by_num = BTreeMap::new();
        let mut entry_tx_by_num = BTreeMap::new();
        for (idx, e) in self.entries.iter().enumerate() {
            let ledger_seq = i64::try_from(e.ledger_seq).map_err(|_| {
                ConformanceError::new(
                    self.suite,
                    format!("{}: entry ledger_seq overflows i64", self.label),
                )
            })?;
            let id_str = entry_ids[idx].as_str();
            entry_id_by_num.insert(e.id, id_str);
            entry_tx_by_num.insert(e.id, e.tx_id.as_str());
            entry_rows.push(EntryRow {
                network_id: self.network_id,
                id: id_str,
                tx_id: e.tx_id.as_str(),
                account_id: e.account_id.as_str(),
                amount: e.amount,
                ledger_seq,
                posted_at: e.posted_at,
            });
        }

        let mut check_rows = Vec::with_capacity(self.credit_checks.len());
        for cc in self.credit_checks {
            let entry_id = *entry_id_by_num.get(&cc.entry_id).ok_or_else(|| {
                ConformanceError::new(
                    self.suite,
                    format!(
                        "{}: credit check references missing entry {}",
                        self.label, cc.entry_id
                    ),
                )
            })?;
            let tx_id = entry_tx_by_num.get(&cc.entry_id).copied();
            let evidence = if self.legacy_tx_id.is_some() && tx_id == self.legacy_tx_id {
                CreditEvidence::LegacyUnverified
            } else {
                CreditEvidence::Witness(CreditWitness {
                    checked_at: cc.checked_at,
                    policy_version: 1,
                    balance_before: cc.balance_before,
                    is_system: cc.is_system,
                    limit_override: cc.limit_override.map(|limit| LimitOverride {
                        limit,
                        until: cc.limit_override_expires_at,
                    }),
                    effective_limit: cc.effective_limit,
                })
            };
            check_rows.push(CreditCheckRow {
                entry_id,
                network_id: self.network_id,
                evidence,
            });
        }

        let snapshot = LedgerSnapshot {
            network_id: self.network_id,
            policies: &policies,
            accounts: &account_rows,
            transactions: &tx_rows,
            entries: &entry_rows,
            credit_checks: &check_rows,
        };
        let report = verify_snapshot(&snapshot).map_err(|e| {
            ConformanceError::new(self.suite, format!("{}: snapshot error: {e}", self.label))
        })?;
        f(&report)
    }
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
        legacy_unverified_debits: u64,
        witnessed_debits: u64,
    }

    fn check_projection(
        kernel: &LedgerKernel,
        tx: &Transaction,
        legacy_tx_id: &str,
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
            kernel.entries().len() == expected.entries && kernel.verify_ledger().ok,
            || format!("{label}: entry count or kernel reconcile mismatch"),
        )?;

        let accounts: Vec<&Account> = kernel.accounts().collect();
        let transactions: Vec<&Transaction> = kernel.transactions().collect();
        SnapshotProjection {
            suite: SUITE,
            label,
            network_id: "network",
            default_credit_limit: kernel.config().default_credit_limit,
            accounts: &accounts,
            transactions: &transactions,
            entries: kernel.entries(),
            credit_checks: kernel.credit_checks(),
            legacy_tx_id: Some(legacy_tx_id),
        }
        .verify_with(|report| {
            ensure(SUITE, report.is_clean(), || {
                format!("{label}: snapshot findings: {:?}", report.findings)
            })?;
            ensure(
                SUITE,
                report.coverage.legacy_unverified_debits == expected.legacy_unverified_debits,
                || {
                    format!(
                        "{label}: legacy_unverified_debits got {}, want {}",
                        report.coverage.legacy_unverified_debits, expected.legacy_unverified_debits
                    )
                },
            )?;
            ensure(
                SUITE,
                report.coverage.checked_debits == expected.witnessed_debits,
                || {
                    format!(
                        "{label}: checked_debits got {}, want {}",
                        report.coverage.checked_debits, expected.witnessed_debits
                    )
                },
            )?;
            ensure(
                SUITE,
                report.coverage.unverifiable_debits == 0
                    && report.coverage.is_complete() == (expected.legacy_unverified_debits == 0),
                || {
                    format!(
                        "{label}: unexpected coverage completeness: {:?}",
                        report.coverage
                    )
                },
            )?;
            Ok(())
        })?;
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

    let legacy_tx_id = legacy.id.clone();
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
        &legacy_tx_id,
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
        &legacy_tx_id,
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

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum AtomicityFaultPoint {
    LedgerSequence,
    DebitEntry,
    CreditEvidence,
    PayerBalance,
    CreditEntry,
    PayeeBalance,
    TransactionCompletion,
    StatusEvent,
    AcceptanceNotification,
    AuditEvent,
    FirstAuditSubject,
    SecondAuditSubject,
    AuditHead,
    RetryRecord,
    Commit,
}

impl AtomicityFaultPoint {
    const WRITE_ORDER: [Self; 14] = [
        Self::LedgerSequence,
        Self::DebitEntry,
        Self::CreditEvidence,
        Self::PayerBalance,
        Self::CreditEntry,
        Self::PayeeBalance,
        Self::TransactionCompletion,
        Self::StatusEvent,
        Self::AcceptanceNotification,
        Self::AuditEvent,
        Self::FirstAuditSubject,
        Self::SecondAuditSubject,
        Self::AuditHead,
        Self::RetryRecord,
    ];

    fn parse(name: &str) -> Option<Self> {
        match name {
            "ledger-sequence" => Some(Self::LedgerSequence),
            "debit-entry" => Some(Self::DebitEntry),
            "credit-evidence" => Some(Self::CreditEvidence),
            "payer-balance" => Some(Self::PayerBalance),
            "credit-entry" => Some(Self::CreditEntry),
            "payee-balance" => Some(Self::PayeeBalance),
            "transaction-completion" => Some(Self::TransactionCompletion),
            "status-event" => Some(Self::StatusEvent),
            "acceptance-notification" => Some(Self::AcceptanceNotification),
            "audit-event" => Some(Self::AuditEvent),
            "first-audit-subject" => Some(Self::FirstAuditSubject),
            "second-audit-subject" => Some(Self::SecondAuditSubject),
            "audit-head" => Some(Self::AuditHead),
            "retry-record" => Some(Self::RetryRecord),
            "commit" => Some(Self::Commit),
            _ => None,
        }
    }

    const fn as_str(self) -> &'static str {
        match self {
            Self::LedgerSequence => "ledger-sequence",
            Self::DebitEntry => "debit-entry",
            Self::CreditEvidence => "credit-evidence",
            Self::PayerBalance => "payer-balance",
            Self::CreditEntry => "credit-entry",
            Self::PayeeBalance => "payee-balance",
            Self::TransactionCompletion => "transaction-completion",
            Self::StatusEvent => "status-event",
            Self::AcceptanceNotification => "acceptance-notification",
            Self::AuditEvent => "audit-event",
            Self::FirstAuditSubject => "first-audit-subject",
            Self::SecondAuditSubject => "second-audit-subject",
            Self::AuditHead => "audit-head",
            Self::RetryRecord => "retry-record",
            Self::Commit => "commit",
        }
    }

    fn expected_applied_prefix(self) -> &'static [Self] {
        match self {
            Self::Commit => &Self::WRITE_ORDER,
            point => {
                let idx = Self::WRITE_ORDER
                    .iter()
                    .position(|p| *p == point)
                    .expect("non-commit fault point must exist in WRITE_ORDER");
                &Self::WRITE_ORDER[..=idx]
            }
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct StatusEventRecord {
    id: String,
    tx_id: String,
    from_status: TxStatus,
    to_status: TxStatus,
    actor_id: String,
    occurred_at: i64,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct NotificationRecord {
    id: String,
    recipient_account_id: String,
    tx_id: String,
    kind: String,
    occurred_at: i64,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct AuditSubjectRecord {
    audit_id: String,
    member_id: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct RetryRecord {
    op: String,
    actor_id: String,
    key: String,
    tx_id: String,
    created_at: i64,
}

fn retry_record_key(op: &str, actor_id: &str, key: &str) -> String {
    format!("{op}\x1f{actor_id}\x1f{key}")
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
struct DurableLedgerTables {
    network_id: String,
    default_credit_limit: i64,
    ledger_seq: u64,
    accounts: BTreeMap<String, Account>,
    transactions: BTreeMap<String, Transaction>,
    entries: Vec<Entry>,
    credit_checks: Vec<PostingCreditCheck>,
    status_events: Vec<StatusEventRecord>,
    notifications: Vec<NotificationRecord>,
    audit_events: Vec<AuditEventRecord>,
    audit_subjects: Vec<AuditSubjectRecord>,
    audit_head: Option<(i64, String)>,
    retry_records: BTreeMap<String, RetryRecord>,
}

impl DurableLedgerTables {
    fn verify_snapshot_with<T>(
        &self,
        suite: &'static str,
        label: &str,
        f: impl FnOnce(&SnapshotReport<'_>) -> Result<T, ConformanceError>,
    ) -> Result<T, ConformanceError> {
        let accounts: Vec<&Account> = self.accounts.values().collect();
        let transactions: Vec<&Transaction> = self.transactions.values().collect();
        SnapshotProjection {
            suite,
            label,
            network_id: &self.network_id,
            default_credit_limit: self.default_credit_limit,
            accounts: &accounts,
            transactions: &transactions,
            entries: &self.entries,
            credit_checks: &self.credit_checks,
            legacy_tx_id: None,
        }
        .verify_with(f)
    }

    fn verify_audit_chain(&self) -> AuditChainReport {
        verify_audit_chain(
            &self.audit_events,
            self.audit_head
                .as_ref()
                .map(|(seq, hash)| (*seq, hash.as_str())),
        )
    }
}

#[derive(Debug)]
struct InjectedStagedFault {
    point: AtomicityFaultPoint,
    applied_steps: Vec<AtomicityFaultPoint>,
    dirty_staged_tables: DurableLedgerTables,
}

#[derive(Debug)]
enum StagedAcceptError {
    Ledger(LedgerError),
    Conformance(ConformanceError),
    InjectedFault(Box<InjectedStagedFault>),
}

impl StagedAcceptError {
    fn into_conformance_error(self, suite: &'static str, context: &str) -> ConformanceError {
        match self {
            Self::Ledger(err) => ConformanceError::new(suite, format!("{context}: {err}")),
            Self::Conformance(err) => err,
            Self::InjectedFault(fault) => ConformanceError::new(
                suite,
                format!(
                    "{context}: unexpected injected fault at {}",
                    fault.point.as_str()
                ),
            ),
        }
    }
}

/// Transactional staged-write store wrapping [`LedgerKernel`] for CPS-016 atomicity testing.
///
/// Each fresh acceptance stages all 14 logical CPS-016 write effects sequentially into an
/// isolated transaction workspace and commits them atomically into `durable_bytes` +
/// `durable_kernel` only at step 15 (`commit`). Fault injection after any write effect or
/// at commit discards the uncommitted workspace without mutating durable storage or
/// publishing audit events.
struct StagedLedgerStore {
    durable_kernel: LedgerKernel,
    durable_bytes: Vec<u8>,
    tables: DurableLedgerTables,
}

impl StagedLedgerStore {
    fn new(
        suite: &'static str,
        network_id: &str,
        config: LedgerConfig,
        retry_ttl_ms: i64,
    ) -> Result<Self, ConformanceError> {
        let durable_kernel = LedgerKernel::with_idempotency_ttl(config, retry_ttl_ms)
            .map_err(|e| ConformanceError::new(suite, e.to_string()))?;
        let tables = DurableLedgerTables {
            network_id: network_id.to_string(),
            default_credit_limit: config.default_credit_limit,
            ledger_seq: 0,
            accounts: BTreeMap::new(),
            transactions: BTreeMap::new(),
            entries: Vec::new(),
            credit_checks: Vec::new(),
            status_events: Vec::new(),
            notifications: Vec::new(),
            audit_events: Vec::new(),
            audit_subjects: Vec::new(),
            audit_head: None,
            retry_records: BTreeMap::new(),
        };
        let durable_bytes = serde_json::to_vec(&tables)
            .map_err(|e| ConformanceError::new(suite, format!("serialize initial state: {e}")))?;
        Ok(Self {
            durable_kernel,
            durable_bytes,
            tables,
        })
    }

    fn create_account(
        &mut self,
        suite: &'static str,
        id: &str,
        is_system: bool,
        state: AccountState,
    ) -> Result<(), ConformanceError> {
        let acc = self
            .durable_kernel
            .create_account(id, is_system, state)
            .map_err(|e| ConformanceError::new(suite, e.to_string()))?
            .clone();
        self.tables.accounts.insert(acc.id.clone(), acc);
        self.durable_bytes = serde_json::to_vec(&self.tables)
            .map_err(|e| ConformanceError::new(suite, format!("commit account: {e}")))?;
        Ok(())
    }

    fn propose_transfer(
        &mut self,
        suite: &'static str,
        req: ProposeTransferRequest,
    ) -> Result<Transaction, ConformanceError> {
        let tx = self
            .durable_kernel
            .propose_transfer(req)
            .map_err(|e| ConformanceError::new(suite, e.to_string()))?;
        self.tables.transactions.insert(tx.id.clone(), tx.clone());
        self.durable_bytes = serde_json::to_vec(&self.tables)
            .map_err(|e| ConformanceError::new(suite, format!("commit proposal: {e}")))?;
        Ok(tx)
    }

    fn reopen(&self, suite: &'static str, label: &str) -> Result<Self, ConformanceError> {
        let tables: DurableLedgerTables =
            serde_json::from_slice(&self.durable_bytes).map_err(|e| {
                ConformanceError::new(suite, format!("{label}: reopen deserialize: {e}"))
            })?;
        let durable_kernel = self.durable_kernel.clone();

        // Ensure durable table bytes and durable kernel state stayed strictly coherent.
        ensure(
            suite,
            tables.ledger_seq == durable_kernel.ledger_seq()
                && tables.entries == durable_kernel.entries()
                && tables.credit_checks == durable_kernel.credit_checks()
                && tables.accounts.len() == durable_kernel.accounts().count()
                && tables.transactions.len() == durable_kernel.transactions().count(),
            || format!("{label}: reopened durable tables diverged from durable kernel"),
        )?;
        for acc in durable_kernel.accounts() {
            ensure(suite, tables.accounts.get(&acc.id) == Some(acc), || {
                format!("{label}: reopened account {} diverged", acc.id)
            })?;
        }
        for tx in durable_kernel.transactions() {
            ensure(suite, tables.transactions.get(&tx.id) == Some(tx), || {
                format!("{label}: reopened transaction {} diverged", tx.id)
            })?;
        }

        Ok(Self {
            durable_kernel,
            durable_bytes: self.durable_bytes.clone(),
            tables,
        })
    }

    fn accept_transfer_with_fault(
        &mut self,
        suite: &'static str,
        req: AcceptTransferRequest,
        guards: AcceptanceGuards,
        fault: Option<AtomicityFaultPoint>,
        audit_sink: &mut Vec<AuditEventRecord>,
    ) -> Result<Transaction, StagedAcceptError> {
        // Begin isolated transaction workspace from durable state.
        let mut candidate_kernel = self.durable_kernel.clone();
        let mut staged_tables: DurableLedgerTables = serde_json::from_slice(&self.durable_bytes)
            .map_err(|e| {
                StagedAcceptError::Conformance(ConformanceError::new(
                    suite,
                    format!("begin tx deserialize: {e}"),
                ))
            })?;

        let mut fresh_commit = false;
        let completed_tx = candidate_kernel
            .accept_transfer_guarded(req.clone(), guards, |_| {
                fresh_commit = true;
                Ok(())
            })
            .map_err(StagedAcceptError::Ledger)?;

        // Idempotent replay path: no write effects staged, no audit published.
        if !fresh_commit {
            let retry_key =
                retry_record_key("tx.accept", &req.actor_account_id, &req.idempotency_key);
            if candidate_kernel != self.durable_kernel
                || !self.tables.retry_records.contains_key(&retry_key)
            {
                return Err(StagedAcceptError::Conformance(ConformanceError::new(
                    suite,
                    "replay path lacked committed retry record or mutated kernel",
                )));
            }
            return Ok(completed_tx);
        }

        // Extract exact settlement effects computed by LedgerKernel.
        let prev_entries = self.durable_kernel.entries().len();
        let prev_checks = self.durable_kernel.credit_checks().len();
        let new_entries = &candidate_kernel.entries()[prev_entries..];
        let new_checks = &candidate_kernel.credit_checks()[prev_checks..];
        if new_entries.len() != 2 || new_checks.len() != 1 {
            return Err(StagedAcceptError::Conformance(ConformanceError::new(
                suite,
                format!(
                    "expected 2 new entries and 1 credit witness, got {} and {}",
                    new_entries.len(),
                    new_checks.len()
                ),
            )));
        }
        let debit_entry = new_entries[0].clone();
        let credit_entry = new_entries[1].clone();
        let credit_check = new_checks[0].clone();
        let new_ledger_seq = candidate_kernel.ledger_seq();
        let new_payer_balance = candidate_kernel
            .account(&completed_tx.payer_account_id)
            .ok_or_else(|| {
                StagedAcceptError::Conformance(ConformanceError::new(suite, "missing payer"))
            })?
            .balance;
        let new_payee_balance = candidate_kernel
            .account(&completed_tx.payee_account_id)
            .ok_or_else(|| {
                StagedAcceptError::Conformance(ConformanceError::new(suite, "missing payee"))
            })?
            .balance;

        let status_event = StatusEventRecord {
            id: format!("status-{}", new_ledger_seq),
            tx_id: completed_tx.id.clone(),
            from_status: TxStatus::Proposed,
            to_status: TxStatus::Completed,
            actor_id: req.actor_account_id.clone(),
            occurred_at: req.now,
        };
        let notification = NotificationRecord {
            id: format!("notif-{}", new_ledger_seq),
            recipient_account_id: completed_tx.created_by.clone(),
            tx_id: completed_tx.id.clone(),
            kind: "transaction.accepted".to_string(),
            occurred_at: req.now,
        };
        let (prev_seq, prev_hash) = staged_tables
            .audit_head
            .clone()
            .unwrap_or((0, String::new()));
        let audit_seq = prev_seq + 1;
        let audit_id = format!("audit-{audit_seq}");
        let mut audit_event = AuditEventRecord {
            prev_hash,
            id: audit_id.clone(),
            network_id: staged_tables.network_id.clone(),
            seq: audit_seq,
            occurred_at_ms: req.now,
            actor_type: "member".to_string(),
            actor_id: req.actor_account_id.clone(),
            action: "transaction.completed".to_string(),
            target_type: "transaction".to_string(),
            target_id: completed_tx.id.clone(),
            subject_ids: vec![
                completed_tx.payer_account_id.clone(),
                completed_tx.payee_account_id.clone(),
            ],
            ..AuditEventRecord::default()
        };
        audit_event.hash = audit_hash(&audit_event);
        let first_subject = AuditSubjectRecord {
            audit_id: audit_id.clone(),
            member_id: completed_tx.payer_account_id.clone(),
        };
        let second_subject = AuditSubjectRecord {
            audit_id,
            member_id: completed_tx.payee_account_id.clone(),
        };
        let new_audit_head = (audit_event.seq, audit_event.hash.clone());
        let retry_key = retry_record_key("tx.accept", &req.actor_account_id, &req.idempotency_key);
        let retry_record = RetryRecord {
            op: "tx.accept".to_string(),
            actor_id: req.actor_account_id,
            key: req.idempotency_key,
            tx_id: completed_tx.id.clone(),
            created_at: req.now,
        };

        let mut applied_steps = Vec::with_capacity(14);
        macro_rules! stage_write {
            ($point:expr, $mutate:block) => {{
                $mutate
                applied_steps.push($point);
                if fault == Some($point) {
                    // Roll back: return dirty snapshot for verification and drop candidate_kernel
                    // without modifying self.durable_bytes, self.tables, self.durable_kernel,
                    // or audit_sink.
                    return Err(StagedAcceptError::InjectedFault(Box::new(
                        InjectedStagedFault {
                            point: $point,
                            applied_steps,
                            dirty_staged_tables: staged_tables,
                        },
                    )));
                }
            }};
        }

        // Explicitly stage each of the 14 logical write effects in CPS-016 order.
        stage_write!(AtomicityFaultPoint::LedgerSequence, {
            staged_tables.ledger_seq = new_ledger_seq;
        });
        stage_write!(AtomicityFaultPoint::DebitEntry, {
            staged_tables.entries.push(debit_entry);
        });
        stage_write!(AtomicityFaultPoint::CreditEvidence, {
            staged_tables.credit_checks.push(credit_check);
        });
        stage_write!(AtomicityFaultPoint::PayerBalance, {
            staged_tables
                .accounts
                .get_mut(&completed_tx.payer_account_id)
                .expect("payer exists in staged tables")
                .balance = new_payer_balance;
        });
        stage_write!(AtomicityFaultPoint::CreditEntry, {
            staged_tables.entries.push(credit_entry);
        });
        stage_write!(AtomicityFaultPoint::PayeeBalance, {
            staged_tables
                .accounts
                .get_mut(&completed_tx.payee_account_id)
                .expect("payee exists in staged tables")
                .balance = new_payee_balance;
        });
        stage_write!(AtomicityFaultPoint::TransactionCompletion, {
            staged_tables
                .transactions
                .insert(completed_tx.id.clone(), completed_tx.clone());
        });
        stage_write!(AtomicityFaultPoint::StatusEvent, {
            staged_tables.status_events.push(status_event);
        });
        stage_write!(AtomicityFaultPoint::AcceptanceNotification, {
            staged_tables.notifications.push(notification);
        });
        stage_write!(AtomicityFaultPoint::AuditEvent, {
            staged_tables.audit_events.push(audit_event.clone());
        });
        stage_write!(AtomicityFaultPoint::FirstAuditSubject, {
            staged_tables.audit_subjects.push(first_subject);
        });
        stage_write!(AtomicityFaultPoint::SecondAuditSubject, {
            staged_tables.audit_subjects.push(second_subject);
        });
        stage_write!(AtomicityFaultPoint::AuditHead, {
            staged_tables.audit_head = Some(new_audit_head);
        });
        stage_write!(AtomicityFaultPoint::RetryRecord, {
            staged_tables.retry_records.insert(retry_key, retry_record);
        });

        // Step 15: prepare atomic commit frame; fail commit if requested.
        let staged_bytes = serde_json::to_vec(&staged_tables).map_err(|e| {
            StagedAcceptError::Conformance(ConformanceError::new(
                suite,
                format!("serialize commit frame: {e}"),
            ))
        })?;
        if fault == Some(AtomicityFaultPoint::Commit) {
            return Err(StagedAcceptError::InjectedFault(Box::new(
                InjectedStagedFault {
                    point: AtomicityFaultPoint::Commit,
                    applied_steps,
                    dirty_staged_tables: staged_tables,
                },
            )));
        }

        // Atomic commit: publish durable state, then emit audit event to sink post-commit.
        self.durable_bytes = staged_bytes;
        self.tables = staged_tables;
        self.durable_kernel = candidate_kernel;
        audit_sink.push(audit_event);
        Ok(completed_tx)
    }
}

/// Verifies CPS-016 `atomicity-vectors.json` rollback-on-fault, retry settlement,
/// and idempotent replay across all 14 `fail_after` points plus `fail_commit`.
pub fn verify_atomicity_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "atomicity-vectors";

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

    let mut fault_points = Vec::with_capacity(AtomicityFaultPoint::WRITE_ORDER.len() + 1);
    let mut seen_points = BTreeSet::new();
    for raw_point in &fixture.fail_after {
        let parsed = AtomicityFaultPoint::parse(raw_point).ok_or_else(|| {
            ConformanceError::new(SUITE, format!("unknown fail_after point {raw_point:?}"))
        })?;
        ensure(
            SUITE,
            parsed != AtomicityFaultPoint::Commit && seen_points.insert(parsed),
            || format!("duplicate or invalid fail_after point {raw_point:?}"),
        )?;
        fault_points.push(parsed);
    }
    ensure(
        SUITE,
        seen_points.len() == AtomicityFaultPoint::WRITE_ORDER.len(),
        || {
            format!(
                "fail_after must contain all 14 distinct CPS-016 fault points, got {}",
                seen_points.len()
            )
        },
    )?;
    fault_points.push(AtomicityFaultPoint::Commit);

    let guards = AcceptanceGuards {
        network_frozen: false,
        actor_authorized: true,
        terms_accepted: true,
        trading_enabled: true,
        counterparty_active: true,
        payer_blocked: false,
    };

    for point in &fault_points {
        let label = point.as_str();
        let mut store = StagedLedgerStore::new(
            SUITE,
            "network",
            LedgerConfig {
                default_credit_limit: amount * 2,
                decimals: 0,
                max_tx_amount: None,
            },
            604_800_000,
        )?;
        for account in ["payer", "payee"] {
            store.create_account(SUITE, account, false, AccountState::Active)?;
        }
        let proposed = store.propose_transfer(
            SUITE,
            ProposeTransferRequest {
                proposer_account_id: "payer".into(),
                payer_account_id: "payer".into(),
                payee_account_id: "payee".into(),
                amount,
                idempotency_key: format!("propose-{label}"),
                now: 1_000,
                expires_at: Some(60_000),
                note: None,
            },
        )?;

        let req = AcceptTransferRequest {
            tx_id: proposed.id.clone(),
            actor_account_id: "payee".into(),
            idempotency_key: format!("accept-{label}"),
            now: 2_000,
        };
        let mut audit_sink = Vec::new();

        // Step 1: Inject fault at the exact named write effect (or commit) and verify rollback.
        let before_bytes = store.durable_bytes.clone();
        let before_tables = store.tables.clone();
        let before_kernel = store.durable_kernel.clone();

        let fault_err = store.accept_transfer_with_fault(
            SUITE,
            req.clone(),
            guards,
            Some(*point),
            &mut audit_sink,
        );
        let injected = match fault_err {
            Err(StagedAcceptError::InjectedFault(f)) => f,
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("{label}: expected injected fault, got {other:?}"),
                ));
            }
        };
        ensure(
            SUITE,
            injected.point == *point
                && injected.applied_steps.as_slice() == point.expected_applied_prefix()
                && injected.dirty_staged_tables != before_tables,
            || format!("{label}: fault did not stage exact write prefix before rollback"),
        )?;

        // Reopen from durable committed snapshot and assert ZERO partial mutations leaked.
        let mut reopened = store.reopen(SUITE, label)?;
        ensure(
            SUITE,
            reopened.durable_bytes == before_bytes
                && reopened.tables == before_tables
                && reopened.durable_kernel == before_kernel
                && reopened.tables.ledger_seq == 0
                && reopened.durable_kernel.ledger_seq() == 0
                && reopened.tables.accounts["payer"].balance == 0
                && reopened.tables.accounts["payee"].balance == 0
                && reopened.tables.transactions[&proposed.id].status == TxStatus::Proposed
                && reopened.tables.transactions[&proposed.id]
                    .accepted_by
                    .is_none()
                && reopened.tables.transactions[&proposed.id]
                    .completed_at
                    .is_none()
                && reopened.tables.transactions[&proposed.id]
                    .ledger_seq
                    .is_none()
                && reopened.durable_kernel.reserved_outgoing("payer", 2_000) == amount
                && reopened.tables.entries.is_empty()
                && reopened.tables.credit_checks.is_empty()
                && reopened.tables.status_events.is_empty()
                && reopened.tables.notifications.is_empty()
                && reopened.tables.audit_events.is_empty()
                && reopened.tables.audit_subjects.is_empty()
                && reopened.tables.audit_head.is_none()
                && reopened.tables.retry_records.is_empty()
                && audit_sink.is_empty()
                && reopened.durable_kernel.verify_ledger().ok
                && reopened.tables.verify_audit_chain().is_valid(),
            || format!("{label}: partial mutation leaked past rollback"),
        )?;
        reopened
            .tables
            .verify_snapshot_with(SUITE, label, |report| {
                ensure(SUITE, report.is_clean(), || {
                    format!(
                        "{label}: post-rollback snapshot findings: {:?}",
                        report.findings
                    )
                })
            })?;

        // Step 2: Retry without fault on the reopened store — all 14 effects commit atomically.
        let posted = reopened
            .accept_transfer_with_fault(SUITE, req.clone(), guards, None, &mut audit_sink)
            .map_err(|e| e.into_conformance_error(SUITE, &format!("{label} retry")))?;
        ensure(
            SUITE,
            posted.status == TxStatus::Completed
                && posted.ledger_seq == Some(1)
                && posted.accepted_by.as_deref() == Some("payee")
                && posted.completed_at == Some(2_000)
                && reopened.tables.ledger_seq == 1
                && reopened.durable_kernel.ledger_seq() == 1
                && reopened.tables.entries.len() == 2
                && reopened.tables.credit_checks.len() == 1
                && reopened.tables.accounts["payer"].balance == -amount
                && reopened.tables.accounts["payee"].balance == amount
                && reopened.durable_kernel.reserved_outgoing("payer", 2_000) == 0
                && reopened.tables.transactions[&proposed.id] == posted
                && reopened.tables.status_events.len() == 1
                && reopened.tables.notifications.len() == 1
                && reopened.tables.audit_events.len() == 1
                && reopened.tables.audit_subjects.len() == 2
                && reopened.tables.audit_head
                    == Some((1, reopened.tables.audit_events[0].hash.clone()))
                && reopened.tables.retry_records.len() == 1
                && audit_sink.len() == 1
                && audit_sink[0] == reopened.tables.audit_events[0]
                && reopened.durable_kernel.verify_ledger().ok
                && reopened.tables.verify_audit_chain().is_valid(),
            || format!("{label}: retry did not commit complete atomic settlement"),
        )?;
        reopened
            .tables
            .verify_snapshot_with(SUITE, label, |report| {
                ensure(
                    SUITE,
                    report.is_clean()
                        && report.coverage.checked_debits == 1
                        && report.coverage.legacy_unverified_debits == 0,
                    || format!("{label}: retry snapshot verification failed: {report:?}"),
                )
            })?;

        // Step 3: Reopen again and replay within retry lifetime — state unchanged, no 2nd audit.
        let mut reopened_again = reopened.reopen(SUITE, label)?;
        let replayed = reopened_again
            .accept_transfer_with_fault(SUITE, req, guards, None, &mut audit_sink)
            .map_err(|e| e.into_conformance_error(SUITE, &format!("{label} replay")))?;
        ensure(
            SUITE,
            replayed == posted
                && reopened_again.durable_bytes == reopened.durable_bytes
                && reopened_again.tables == reopened.tables
                && reopened_again.durable_kernel == reopened.durable_kernel
                && audit_sink.len() == 1
                && reopened_again.durable_kernel.verify_ledger().ok
                && reopened_again.tables.verify_audit_chain().is_valid(),
            || format!("{label}: reopen replay violated idempotency or published duplicate audit"),
        )?;
        reopened_again
            .tables
            .verify_snapshot_with(SUITE, label, |report| {
                ensure(SUITE, report.is_clean(), || {
                    format!(
                        "{label}: post-replay snapshot findings: {:?}",
                        report.findings
                    )
                })
            })?;
    }

    Ok(fault_points.len())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn staged_store_faults_produce_distinct_partial_mutations_before_rollback() {
        const SUITE: &str = "atomicity-self-test";
        let guards = AcceptanceGuards {
            network_frozen: false,
            actor_authorized: true,
            terms_accepted: true,
            trading_enabled: true,
            counterparty_active: true,
            payer_blocked: false,
        };

        let mut seen_dirty_states = Vec::new();
        for (idx, &point) in AtomicityFaultPoint::WRITE_ORDER.iter().enumerate() {
            let mut store = StagedLedgerStore::new(
                SUITE,
                "network",
                LedgerConfig {
                    default_credit_limit: 120,
                    decimals: 0,
                    max_tx_amount: None,
                },
                604_800_000,
            )
            .expect("init store");
            store
                .create_account(SUITE, "payer", false, AccountState::Active)
                .unwrap();
            store
                .create_account(SUITE, "payee", false, AccountState::Active)
                .unwrap();
            let proposed = store
                .propose_transfer(
                    SUITE,
                    ProposeTransferRequest {
                        proposer_account_id: "payer".into(),
                        payer_account_id: "payer".into(),
                        payee_account_id: "payee".into(),
                        amount: 60,
                        idempotency_key: "p1".into(),
                        now: 1_000,
                        expires_at: Some(60_000),
                        note: None,
                    },
                )
                .unwrap();
            let before = store.tables.clone();
            let mut sink = Vec::new();
            let err = store
                .accept_transfer_with_fault(
                    SUITE,
                    AcceptTransferRequest {
                        tx_id: proposed.id,
                        actor_account_id: "payee".into(),
                        idempotency_key: "a1".into(),
                        now: 2_000,
                    },
                    guards,
                    Some(point),
                    &mut sink,
                )
                .expect_err("injected fault must fail");
            let injected = match err {
                StagedAcceptError::InjectedFault(f) => f,
                other => panic!("unexpected error: {other:?}"),
            };
            assert_eq!(injected.point, point);
            assert_eq!(injected.applied_steps.len(), idx + 1);
            assert_ne!(injected.dirty_staged_tables, before);
            assert!(
                !seen_dirty_states.contains(&injected.dirty_staged_tables),
                "fault point {} produced identical staged state to an earlier write step",
                point.as_str()
            );
            // Mid-ledger faults (debit written, before tx completion) fail snapshot verification
            // if uncommitted writes were mistakenly persisted.
            if (1..=5).contains(&idx) {
                injected
                    .dirty_staged_tables
                    .verify_snapshot_with(SUITE, point.as_str(), |report| {
                        assert!(
                            !report.is_clean(),
                            "partial write at {} must fail snapshot verification without rollback",
                            point.as_str()
                        );
                        Ok(())
                    })
                    .unwrap();
            }
            // Mid-audit faults (audit event written, before audit head updated) fail audit chain check.
            if (9..=11).contains(&idx) {
                assert!(
                    !injected.dirty_staged_tables.verify_audit_chain().is_valid(),
                    "partial audit write at {} must fail audit verification without rollback",
                    point.as_str()
                );
            }
            seen_dirty_states.push(injected.dirty_staged_tables);
        }
        assert_eq!(seen_dirty_states.len(), 14);
    }
}
