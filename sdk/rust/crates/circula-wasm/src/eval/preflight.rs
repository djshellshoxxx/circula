//! Advisory CPS-010/011/012/014/015 evaluations. Supply authoritative facts from
//! the same serialized snapshot, including complete history and participation.
//! Never trust a client-supplied evaluation to authorize a write. The service
//! must authenticate and recheck all guards in its own transaction.
//!
//! Monetary values use canonical decimal strings. Milliseconds use exact
//! JavaScript-safe integers. Fixture shortcuts must be expanded by the caller.
//!
//! A refusal is always `ok: false` with the stable domain code in
//! `error.code`, so a caller that checks only `ok` fails closed.

use super::{canonical_i64, de_i64_flexible, EvalError, EvalResponse, RedactedSecretString};
use circula_core::{
    dispute::{plan_decision, Decision, Participation, ReReviewOutcome, Reviewer, Role},
    dual_control::{Command, DualControl, Posting, PostingKind, Route},
    export::{Authority, ExportError, ExportFormat, ExportScope, Identity, Principal, Projection},
    network_access::{self, Binding, Refusal, Scope},
    DisputeOutcome, DisputeStatus, MemberStatus,
};
use circula_econ::signal;
use serde::{Deserialize, Deserializer, Serialize};
use serde_json::{json, Value};

const MAX_SAFE_INTEGER: u64 = (1 << 53) - 1;

fn invalid() -> EvalResponse {
    EvalResponse::failure(EvalError::new(
        "validation-failed",
        "Invalid preflight facts",
    ))
}

fn units(raw: &str) -> Option<i64> {
    canonical_i64(raw).filter(|value| *value >= 0)
}

#[derive(Clone, Deserialize)]
#[serde(rename_all = "snake_case")]
enum Operation {
    Direct,
    Request,
    Reverse,
    Raise,
}

#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
struct HistoryRow {
    kind: PostingKind,
    amount: String,
    age_ms: u64,
    same_admin: bool,
    same_network: bool,
}

/// Input for `dual_control_preflight`. Only an authorized operator limit
/// raise can set `operator`. History records are posted amounts, never netted.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct DualControlInput {
    command: Operation,
    operator: bool,
    threshold: String,
    amount: String,
    active_admins: u32,
    history: Vec<HistoryRow>,
}

impl std::fmt::Debug for DualControlInput {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("DualControlInput([REDACTED])")
    }
}

impl DualControlInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let command = match (self.command, self.operator) {
            (Operation::Direct, false) => Command::Direct,
            (Operation::Request, false) => Command::Request,
            (Operation::Reverse, false) => Command::Reverse,
            (Operation::Raise, false) => Command::Raise,
            (Operation::Raise, true) => Command::OperatorRaise,
            _ => return invalid(),
        };
        let (Some(threshold), Some(amount)) = (units(&self.threshold), units(&self.amount)) else {
            return invalid();
        };
        if self.active_admins == 0 {
            return invalid();
        }
        let policy = DualControl {
            threshold,
            active_admins: self.active_admins,
        };
        let mut history = Vec::with_capacity(self.history.len());
        for row in self.history {
            let Some(amount) = units(&row.amount) else {
                return invalid();
            };
            if row.age_ms > MAX_SAFE_INTEGER {
                return invalid();
            }
            history.push(Posting {
                kind: row.kind,
                amount,
                age_ms: row.age_ms,
                same_admin: row.same_admin,
                same_network: row.same_network,
            });
        }
        match policy.route(command, amount, &history) {
            Ok(route @ (Route::Pass | Route::Pending)) => {
                EvalResponse::success(json!({"route":route}))
            }
            Ok(Route::ApprovalRequired) => EvalResponse::failure(EvalError::new(
                "approval-required",
                "A separate approval path is required",
            )),
            Ok(Route::InvalidTransactionState) => EvalResponse::failure(EvalError::new(
                "invalid-transaction-state",
                "No second administrator available",
            )),
            Err(_) => invalid(),
        }
    }
}

#[derive(Clone, Deserialize)]
#[serde(tag = "command", rename_all = "snake_case", deny_unknown_fields)]
enum DecisionInput {
    Resolve {
        status: DisputeStatus,
        responded: bool,
        response_due_ms: i64,
        waive_reason: Option<RedactedSecretString>,
        outcome: String,
    },
    Rereview {
        requested: bool,
        network_active: bool,
        competing_dispute: bool,
        outcome: String,
    },
}

// Require explicit null when no recovery occurred. Missing information
// cannot silently bypass the recovery cooldown.
fn recovery_age<'de, D: Deserializer<'de>>(d: D) -> Result<Option<u64>, D::Error> {
    Option::<u64>::deserialize(d)
}

/// Input for `dispute_preflight`. Omitted amount at the service boundary
/// is encoded as "0". Reasons are never included in the preflight result.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct DisputeInput {
    roles: Vec<Role>,
    active: bool,
    mfa_satisfied: bool,
    #[serde(deserialize_with = "recovery_age")]
    recovery_age_ms: Option<u64>,
    participation: Vec<Participation>,
    resetter_participation: Vec<Participation>,
    decision: DecisionInput,
    rationale: RedactedSecretString,
    remaining: String,
    amount: String,
}

// Both enums have finite, small vocabularies. Stop at the first duplicate.
fn duplicates<T: PartialEq>(values: &[T]) -> bool {
    values
        .iter()
        .enumerate()
        .any(|(i, x)| values[..i].contains(x))
}

impl std::fmt::Debug for DisputeInput {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("DisputeInput([REDACTED])")
    }
}

impl DisputeInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let (Some(remaining), Some(amount)) = (units(&self.remaining), units(&self.amount)) else {
            return invalid();
        };
        if self.recovery_age_ms.is_some_and(|ms| ms > MAX_SAFE_INTEGER)
            || duplicates(&self.roles)
            || duplicates(&self.participation)
            || duplicates(&self.resetter_participation)
            || self.participation.contains(&Participation::Requester)
        {
            return invalid();
        }
        let reviewer = Reviewer {
            roles: &self.roles,
            active: self.active,
            mfa_satisfied: self.mfa_satisfied,
            recovery_age_ms: self.recovery_age_ms.map(|ms| ms as i64),
            participation: &self.participation,
            resetter_participation: &self.resetter_participation,
        };
        let decision = match self.decision {
            DecisionInput::Resolve {
                status,
                responded,
                response_due_ms,
                ref waive_reason,
                outcome,
            } => {
                if response_due_ms.unsigned_abs() > MAX_SAFE_INTEGER
                    || remaining == 0
                    || self
                        .participation
                        .contains(&Participation::OriginalReviewer)
                    || self.resetter_participation.iter().any(|p| {
                        matches!(
                            p,
                            Participation::Requester | Participation::OriginalReviewer
                        )
                    })
                {
                    return invalid();
                }
                let Ok(outcome) = serde_json::from_value::<DisputeOutcome>(outcome.into()) else {
                    return invalid();
                };
                Decision::Resolve {
                    status,
                    responded,
                    response_due_ms,
                    waive_reason: waive_reason.as_ref().map(RedactedSecretString::as_str),
                    outcome,
                }
            }
            DecisionInput::Rereview {
                requested,
                network_active,
                competing_dispute,
                outcome,
            } => {
                let Ok(outcome) = serde_json::from_value::<ReReviewOutcome>(outcome.into()) else {
                    return invalid();
                };
                Decision::ReReview {
                    requested,
                    network_active,
                    competing_dispute,
                    outcome,
                }
            }
        };
        match plan_decision(
            &reviewer,
            decision,
            self.rationale.as_str(),
            remaining,
            amount,
        ) {
            Ok(plan) => EvalResponse::success(
                json!({"reversal":plan.reversal.to_string(),"waived":plan.waiver_used.is_some()}),
            ),
            Err(err) => {
                EvalResponse::failure(EvalError::new(err.code(), "Dispute decision refused"))
            }
        }
    }
}

// CPS-014 fixtures carry no identifiers. The trusted adapter binds one fixed
// identity to both authority checks, so only the principal and facts vary.
const EXPORT_NETWORK: &str = "network";
const EXPORT_ACTOR: &str = "actor";
const EXPORT_MEMBER: &str = "member";

#[derive(Clone, Copy, Deserialize)]
#[serde(rename_all = "lowercase")]
enum Actor {
    System,
    Anonymous,
    Nonmember,
    Pending,
    Active,
    Suspended,
    Departed,
}

impl Actor {
    const fn principal(self) -> Principal {
        match self {
            Self::System => Principal::System,
            Self::Anonymous => Principal::Anonymous,
            Self::Nonmember => Principal::Nonmember,
            Self::Pending => Principal::Member(MemberStatus::Pending),
            Self::Active => Principal::Member(MemberStatus::Active),
            Self::Suspended => Principal::Member(MemberStatus::Suspended),
            Self::Departed => Principal::Member(MemberStatus::Departed),
        }
    }
}

/// Trusted authority facts for one CPS-014 check. Every field is required.
#[derive(Clone, Copy, Deserialize)]
#[serde(deny_unknown_fields)]
struct ExportFacts {
    actor: Actor,
    read: bool,
    network_visible: bool,
    admin: bool,
    mfa_missing: bool,
    erased: bool,
    report_conflict: bool,
}

impl ExportFacts {
    fn authority(self, system: bool) -> Authority<'static> {
        Authority {
            identity: Identity {
                network_id: EXPORT_NETWORK,
                actor_id: EXPORT_ACTOR,
                member_id: (!system).then_some(EXPORT_MEMBER),
            },
            actor: self.actor.principal(),
            read: self.read,
            network_visible: self.network_visible,
            admin: self.admin,
            mfa_missing: self.mfa_missing,
            erased: self.erased,
            report_conflict: self.report_conflict,
        }
    }
}

#[derive(Clone, Copy, Deserialize)]
#[serde(rename_all = "snake_case")]
enum ExportOperation {
    Create,
    Download,
}

/// Distinguish an absent key from a present one. Null is never absent.
fn present<'de, D, T>(d: D) -> Result<Option<T>, D::Error>
where
    D: Deserializer<'de>,
    T: Deserialize<'de>,
{
    T::deserialize(d).map(Some)
}

/// Input for `export_preflight`. A creation evaluates the admission check,
/// the quota and the snapshot recheck in order, and requires `format`,
/// `snapshot` (null reuses `facts`), `hour_limit` and `prior_exports`. A
/// download evaluates only the live reauthorization of an existing archive's
/// recorded scope and rejects those four fields. An allowed decision returns
/// `result`, `audited` and `projection`. A refusal returns the CPS-014 code.
/// When the snapshot recheck refuses after a committed admission, the error
/// carries `field: "snapshot"` and `detail: "audited"`.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ExportInput {
    operation: ExportOperation,
    scope: String,
    facts: ExportFacts,
    #[serde(default, deserialize_with = "present")]
    format: Option<String>,
    #[serde(default, deserialize_with = "present")]
    snapshot: Option<Option<ExportFacts>>,
    #[serde(default, deserialize_with = "present")]
    hour_limit: Option<u32>,
    #[serde(default, deserialize_with = "present")]
    prior_exports: Option<u32>,
}

impl std::fmt::Debug for ExportInput {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("ExportInput([REDACTED])")
    }
}

fn export_refusal(code: &str, field: Option<&str>, audited: bool, message: &str) -> EvalResponse {
    EvalResponse::failure(EvalError {
        code: code.to_string(),
        message: message.to_string(),
        field: field.map(str::to_string),
        // The admission audit stays committed when the snapshot recheck fails.
        detail: audited.then(|| "audited".to_string()),
    })
}

fn export_error(err: ExportError, audited: bool) -> EvalResponse {
    let field = audited.then_some("snapshot");
    export_refusal(err.code(), field, audited, "Export refused")
}

const fn projection_name(projection: Projection) -> &'static str {
    match projection {
        Projection::Mine => "mine",
        Projection::Network => "network",
        Projection::ExcludeViewerSignals => "exclude-viewer-signals",
        Projection::OperatorFull => "operator-full",
    }
}

fn export_allowed(audited: bool, projection: &str) -> EvalResponse {
    EvalResponse::success(json!({
        "result": "allowed",
        "audited": audited,
        "projection": projection,
    }))
}

fn parse_export_scope(raw: &str) -> Option<ExportScope> {
    serde_json::from_value(Value::String(raw.to_string())).ok()
}

fn parse_export_format(raw: &str) -> Option<ExportFormat> {
    serde_json::from_value(Value::String(raw.to_string())).ok()
}

impl ExportInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let system = self.facts.actor.principal() == Principal::System;
        let create = match self.operation {
            ExportOperation::Create => true,
            ExportOperation::Download => false,
        };
        // Fields of the other operation are ambiguous facts, never defaults.
        let complete = self.format.is_some()
            && self.snapshot.is_some()
            && self.hour_limit.is_some()
            && self.prior_exports.is_some();
        let absent = self.format.is_none()
            && self.snapshot.is_none()
            && self.hour_limit.is_none()
            && self.prior_exports.is_none();
        if (create && !complete) || (!create && !absent) {
            return invalid();
        }
        let Some(scope) = parse_export_scope(&self.scope) else {
            return export_refusal(
                "validation-failed",
                Some("scope"),
                false,
                "Unknown export scope",
            );
        };
        if !create {
            return match scope.authorize_download(&self.facts.authority(system)) {
                Ok(()) => export_allowed(false, "none"),
                Err(err) => export_error(err, false),
            };
        }
        if self
            .format
            .as_deref()
            .and_then(parse_export_format)
            .is_none()
        {
            return export_refusal(
                "validation-failed",
                Some("format"),
                false,
                "Unknown export format",
            );
        }
        let admission = match scope.admit(
            &self.facts.authority(system),
            self.hour_limit.unwrap_or_default(),
            self.prior_exports.unwrap_or_default(),
        ) {
            Ok(admission) => admission,
            Err(err) => return export_error(err, false),
        };
        // The recheck keeps the admitted identity. A principal change between
        // the two checks is refused by the core.
        let facts = self.snapshot.flatten().unwrap_or(self.facts);
        match admission.authorize_snapshot(&facts.authority(system)) {
            Ok(snapshot) => export_allowed(true, projection_name(snapshot.projection())),
            Err(err) => export_error(err, true),
        }
    }
}

#[derive(Clone, Copy, Deserialize, PartialEq)]
#[serde(rename_all = "lowercase")]
enum ScopeInput {
    Read,
    Write,
}

impl ScopeInput {
    const fn scope(self) -> Scope {
        match self {
            Self::Read => Scope::Read,
            Self::Write => Scope::Write,
        }
    }
}

/// Network restriction from the authentication adapter. `"any"` is an
/// explicit absence of restriction. `{"only": "<id>"}` binds one network.
#[derive(Clone, Deserialize)]
#[serde(rename_all = "snake_case")]
enum BindingInput {
    Any,
    Only(String),
}

/// Input for `network_access_preflight`. Every field is required.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct NetworkAccessInput {
    scopes: Vec<ScopeInput>,
    must_change_password: bool,
    binding: BindingInput,
    network: String,
    required: ScopeInput,
    /// Whether the authenticated person is a member of `network`.
    member: bool,
}

impl std::fmt::Debug for NetworkAccessInput {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("NetworkAccessInput([REDACTED])")
    }
}

impl NetworkAccessInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        if duplicates(&self.scopes) {
            return invalid();
        }
        let scopes: Vec<Scope> = self.scopes.iter().map(|s| s.scope()).collect();
        let binding = match &self.binding {
            BindingInput::Any => Binding::Any,
            BindingInput::Only(id) => Binding::Only(id),
        };
        match network_access::preflight(
            &scopes,
            self.must_change_password,
            binding,
            &self.network,
            self.required.scope(),
            |_| self.member,
        ) {
            Ok(()) => EvalResponse::success(json!({"result":"continue"})),
            Err(refusal) => {
                let code = match refusal {
                    Refusal::PasswordChangeRequired => "password-change-required",
                    Refusal::Forbidden => "forbidden",
                    Refusal::NotFound => "not-found",
                };
                EvalResponse::failure(EvalError::new(code, "Network access refused"))
            }
        }
    }
}

#[derive(Clone, Copy, Deserialize, Serialize)]
#[serde(rename_all = "snake_case")]
enum SignalKindWire {
    Velocity,
    Reciprocal,
}

impl SignalKindWire {
    const fn to_signal_kind(self) -> signal::Kind {
        match self {
            Self::Velocity => signal::Kind::Velocity,
            Self::Reciprocal => signal::Kind::Reciprocal,
        }
    }

    const fn from_signal_kind(kind: signal::Kind) -> Self {
        match kind {
            signal::Kind::Velocity => Self::Velocity,
            signal::Kind::Reciprocal => Self::Reciprocal,
        }
    }
}

#[derive(Clone, Copy, Deserialize)]
#[serde(deny_unknown_fields)]
struct SignalRuleInput {
    enabled: bool,
    threshold: u32,
    #[serde(deserialize_with = "de_i64_flexible")]
    window_ms: i64,
}

#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
struct SignalPartyInput {
    member: RedactedSecretString,
    account: RedactedSecretString,
}

#[derive(Clone, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case", deny_unknown_fields)]
enum SignalTriggerInput {
    Velocity {
        member: RedactedSecretString,
    },
    Reciprocal {
        payer: SignalPartyInput,
        payee: SignalPartyInput,
    },
}

#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
struct SignalEventInput {
    network: RedactedSecretString,
    trade: bool,
    creator: RedactedSecretString,
    payer: RedactedSecretString,
    payee: RedactedSecretString,
    completed: bool,
    #[serde(deserialize_with = "de_i64_flexible")]
    age_ms: i64,
}

#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
struct SignalKeyInput {
    network: RedactedSecretString,
    kind: SignalKindWire,
    member: RedactedSecretString,
    #[serde(default)]
    other: Option<RedactedSecretString>,
    #[serde(deserialize_with = "de_i64_flexible")]
    period_start_ms: i64,
}

/// Input for `signal_preflight` (CPS-010 / SEC-026).
///
/// All member, account, and network identifiers are redacted in [`std::fmt::Debug`]
/// and error responses, and scrubbed on drop.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SignalInput {
    network: RedactedSecretString,
    #[serde(deserialize_with = "de_i64_flexible")]
    now_ms: i64,
    rule: SignalRuleInput,
    trigger: SignalTriggerInput,
    history: Vec<SignalEventInput>,
    prior: Vec<SignalKeyInput>,
}

impl std::fmt::Debug for SignalInput {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("SignalInput([REDACTED])")
    }
}

impl SignalInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let rule = signal::Rule {
            enabled: self.rule.enabled,
            threshold: self.rule.threshold,
            window_ms: self.rule.window_ms,
        };
        let trigger = match &self.trigger {
            SignalTriggerInput::Velocity { member } => signal::Trigger::Proposal(member.as_str()),
            SignalTriggerInput::Reciprocal { payer, payee } => signal::Trigger::Completion(
                signal::Party {
                    member: payer.member.as_str(),
                    account: payer.account.as_str(),
                },
                signal::Party {
                    member: payee.member.as_str(),
                    account: payee.account.as_str(),
                },
            ),
        };
        let history: Vec<signal::Event<'_>> = self
            .history
            .iter()
            .map(|row| signal::Event {
                network: row.network.as_str(),
                trade: row.trade,
                creator: row.creator.as_str(),
                payer: row.payer.as_str(),
                payee: row.payee.as_str(),
                completed: row.completed,
                age_ms: row.age_ms,
            })
            .collect();
        let prior: Vec<signal::Key<'_>> = self
            .prior
            .iter()
            .map(|row| signal::Key {
                network: row.network.as_str(),
                kind: row.kind.to_signal_kind(),
                member: row.member.as_str(),
                other: row
                    .other
                    .as_ref()
                    .map(RedactedSecretString::as_str)
                    .filter(|s| !s.is_empty()),
                period_start_ms: row.period_start_ms,
            })
            .collect();
        match signal::preflight(
            self.network.as_str(),
            self.now_ms,
            rule,
            trigger,
            &history,
            &prior,
        ) {
            Ok(eval) => EvalResponse::success(json!({
                "key": {
                    "network": eval.key.network,
                    "kind": SignalKindWire::from_signal_kind(eval.key.kind),
                    "member": eval.key.member,
                    "other": eval.key.other,
                    "period_start_ms": eval.key.period_start_ms,
                },
                "observed": eval.observed,
                "candidate": eval.candidate,
            })),
            Err(signal::Error::Policy) => EvalResponse::failure(EvalError::new(
                "invalid_policy",
                "Signal policy bounds exceeded",
            )),
            Err(signal::Error::Identity) => EvalResponse::failure(EvalError::new(
                "validation-failed",
                "Invalid signal identity facts",
            )),
            Err(signal::Error::PeriodOverflow) => EvalResponse::failure(EvalError::new(
                "overflow",
                "Signal period alignment overflow",
            )),
        }
    }
}

#[cfg(test)]
mod tests {
    use crate::eval::{eval_json, EvalResponse};
    use serde_json::{json, Value};
    use std::path::Path;

    // Shared protocol vectors are read-only fixtures owned by docs/protocols.
    fn vectors(file: &str) -> Value {
        let path = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../../../docs/protocols")
            .join(file);
        let text = std::fs::read_to_string(&path)
            .unwrap_or_else(|err| panic!("cannot read {}: {err}", path.display()));
        serde_json::from_str(&text).expect("valid vector JSON")
    }

    fn run(req: &Value) -> EvalResponse {
        serde_json::from_str(&eval_json(&req.to_string())).expect("valid EvalResponse JSON")
    }

    fn assert_refused(res: &EvalResponse, code: &str, context: &str) {
        assert!(!res.ok, "{context}: expected refusal");
        assert!(res.result.is_none(), "{context}: refusal carries a result");
        assert_eq!(res.error.as_ref().expect("error").code, code, "{context}");
    }

    // Expand fixture defaults into the explicit facts the op requires.
    fn export_request(input: &Value) -> Value {
        let mut req = input.clone();
        let obj = req.as_object_mut().expect("input object");
        obj.insert("op".into(), json!("export_preflight"));
        if obj["operation"] == "create" {
            obj.entry("hour_limit").or_insert(json!(0));
            obj.entry("prior_exports").or_insert(json!(0));
            obj.entry("snapshot").or_insert(Value::Null);
        }
        req
    }

    fn export_facts() -> Value {
        json!({
            "actor": "active", "read": true, "network_visible": true,
            "admin": true, "mfa_missing": false, "erased": false,
            "report_conflict": false,
        })
    }

    fn create_request() -> Value {
        json!({
            "op": "export_preflight", "operation": "create", "scope": "ledger",
            "format": "json", "facts": export_facts(), "snapshot": null,
            "hour_limit": 0, "prior_exports": 0,
        })
    }

    #[test]
    fn export_preflight_matches_cps_014_vectors() {
        let data = vectors("export-vectors.json");
        assert_eq!(data["protocol"], "CPS-014");
        let cases = data["vectors"].as_array().expect("vectors");
        assert_eq!(cases.len(), 43);
        for case in cases {
            let id = case["id"].as_str().expect("id");
            let expected = &case["expected"];
            let res = run(&export_request(&case["input"]));
            if expected["result"] == "allowed" {
                assert!(res.ok, "{id}: {res:?}");
                assert_eq!(res.result, Some(expected.clone()), "{id}");
            } else {
                assert_refused(&res, expected["result"].as_str().expect("result"), id);
                // A refusal never selects rows.
                assert_eq!(expected["projection"], "none", "{id}");
                // The committed admission audit survives a snapshot refusal.
                let detail = res.error.expect("error").detail;
                assert_eq!(
                    detail.as_deref() == Some("audited"),
                    expected["audited"],
                    "{id}"
                );
            }
        }
    }

    #[test]
    fn export_preflight_requires_explicit_facts_and_rejects_foreign_fields() {
        assert!(run(&create_request()).ok);
        for key in ["format", "facts", "snapshot", "hour_limit", "prior_exports"] {
            let mut req = create_request();
            req.as_object_mut().unwrap().remove(key);
            assert!(!run(&req).ok, "missing {key} must be rejected");
        }
        let overrides = [
            ("extra", json!(true)),
            ("scope", json!(1)),
            ("hour_limit", json!(-1)),
            ("hour_limit", json!(4_294_967_296_u64)),
            ("hour_limit", json!("1")),
            ("prior_exports", json!(1.5)),
            ("operation", json!("recreate")),
            (
                "facts",
                json!({"actor": "root", "read": true, "network_visible": true,
                "admin": true, "mfa_missing": false, "erased": false,
                "report_conflict": false}),
            ),
            ("facts", json!({"actor": "active", "read": true})),
            (
                "snapshot",
                json!({"actor": "active", "read": true, "network_visible": true,
                "admin": true, "mfa_missing": false, "erased": false,
                "report_conflict": false, "extra": true}),
            ),
        ];
        for (key, value) in overrides {
            let mut req = create_request();
            req.as_object_mut()
                .unwrap()
                .insert(key.into(), value.clone());
            assert!(!run(&req).ok, "{key}={value} must be rejected");
        }
        let download = json!({
            "op": "export_preflight", "operation": "download", "scope": "ledger",
            "facts": export_facts(),
        });
        assert!(run(&download).ok);
        for key in ["format", "snapshot", "hour_limit", "prior_exports"] {
            let mut req = download.clone();
            req.as_object_mut().unwrap().insert(key.into(), json!(null));
            assert!(!run(&req).ok, "download must reject {key}");
        }
    }

    #[test]
    fn export_preflight_names_the_invalid_field() {
        for (key, field) in [("scope", "scope"), ("format", "format")] {
            let mut req = create_request();
            req.as_object_mut()
                .unwrap()
                .insert(key.into(), json!("all"));
            let res = run(&req);
            assert_refused(&res, "validation-failed", key);
            let err = res.error.unwrap();
            assert_eq!(err.field.as_deref(), Some(field));
            assert_eq!(err.detail, None, "validation failure is never audited");
        }
    }

    #[test]
    fn export_preflight_principal_change_fails_closed() {
        let mut system = export_facts();
        system["actor"] = json!("system");
        for (facts, snapshot) in [(export_facts(), system.clone()), (system, export_facts())] {
            let mut req = create_request();
            req["facts"] = facts;
            req["snapshot"] = snapshot;
            let res = run(&req);
            assert_refused(&res, "forbidden", "principal change");
            let err = res.error.unwrap();
            assert_eq!(err.field.as_deref(), Some("snapshot"));
            assert_eq!(err.detail.as_deref(), Some("audited"));
        }
    }

    #[test]
    fn network_access_preflight_matches_cps_015_vectors() {
        let data = vectors("network-scope-vectors.json");
        assert_eq!(data["protocol"], "CPS-015");
        let cases = data["cases"].as_array().expect("cases");
        assert_eq!(cases.len(), 96);
        let mut seen = std::collections::BTreeSet::new();
        for (index, case) in cases.iter().enumerate() {
            let binding = match case["binding"].as_str().expect("binding") {
                "any" => json!("any"),
                "same" => json!({"only": "net-a"}),
                "other" => json!({"only": "net-b"}),
                other => panic!("unknown binding {other}"),
            };
            let req = json!({
                "op": "network_access_preflight",
                "scopes": case["scopes"],
                "must_change_password": case["reset"],
                "binding": binding,
                "network": "net-a",
                "required": case["action"],
                "member": case["member"],
            });
            assert!(
                seen.insert(req.to_string()),
                "case {index}: duplicate input"
            );
            let res = run(&req);
            let expected = case["expected"].as_str().expect("expected");
            if expected == "continue" {
                assert!(res.ok, "case {index}: {res:?}");
                assert_eq!(
                    res.result,
                    Some(json!({"result": "continue"})),
                    "case {index}"
                );
            } else {
                assert_refused(&res, expected, &format!("case {index}"));
            }
        }
    }

    #[test]
    fn network_access_preflight_rejects_ambiguous_facts() {
        let base = json!({
            "op": "network_access_preflight", "scopes": ["read"],
            "must_change_password": false, "binding": "any", "network": "net-a",
            "required": "read", "member": true,
        });
        assert!(run(&base).ok);
        for key in [
            "scopes",
            "must_change_password",
            "binding",
            "network",
            "required",
            "member",
        ] {
            let mut req = base.clone();
            req.as_object_mut().unwrap().remove(key);
            assert!(!run(&req).ok, "missing {key} must be rejected");
        }
        let overrides = [
            ("extra", json!(true)),
            ("scopes", json!(["read", "read"])),
            ("scopes", json!(["admin"])),
            ("scopes", json!("read")),
            ("required", json!("admin")),
            ("required", json!("Read")),
            ("binding", json!(null)),
            ("binding", json!("same")),
            ("binding", json!({"only": null})),
            ("binding", json!({"only": 1})),
            ("binding", json!({"only": "net-a", "extra": 1})),
            ("must_change_password", json!("false")),
            ("member", json!(1)),
            ("network", json!(null)),
        ];
        for (key, value) in overrides {
            let mut req = base.clone();
            req.as_object_mut()
                .unwrap()
                .insert(key.into(), value.clone());
            assert!(!run(&req).ok, "{key}={value} must be rejected");
        }
    }

    #[test]
    fn network_access_preflight_compares_network_ids_exactly() {
        let mut req = json!({
            "op": "network_access_preflight", "scopes": ["read"],
            "must_change_password": false, "binding": {"only": "Net-A"},
            "network": "net-a", "required": "read", "member": true,
        });
        assert_refused(&run(&req), "not-found", "case-sensitive binding");
        req["binding"] = json!({"only": "net-a"});
        assert!(run(&req).ok);
        req["binding"] = json!({"only": ""});
        req["network"] = json!("");
        assert_refused(&run(&req), "not-found", "empty network id");
    }

    #[test]
    fn preflight_debug_output_is_redacted() {
        use crate::eval::EvalRequest;
        let req: EvalRequest = serde_json::from_value(create_request()).expect("request");
        assert_eq!(
            format!("{req:?}"),
            "ExportPreflight(ExportInput([REDACTED]))"
        );
        let net: EvalRequest = serde_json::from_value(json!({
            "op": "network_access_preflight", "scopes": [], "must_change_password": false,
            "binding": "any", "network": "private-net", "required": "read", "member": true,
        }))
        .expect("request");
        let rendered = format!("{net:?}");
        assert!(!rendered.contains("private-net"));
    }
}
