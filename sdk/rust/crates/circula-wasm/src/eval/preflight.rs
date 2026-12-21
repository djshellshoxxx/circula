//! Advisory CPS-011/012 evaluations. Supply authoritative facts from the same
//! serialized snapshot, including complete history and participation. Never
//! trust a client-supplied evaluation to authorize a write. The service must
//! authenticate and recheck all guards in its own transaction.
//!
//! Monetary values use canonical decimal strings. Milliseconds use exact
//! JavaScript-safe integers. Fixture shortcuts must be expanded by the caller.

use super::{EvalError, EvalResponse, RedactedSecretString};
use circula_core::{
    dispute::{plan_decision, Decision, Participation, ReReviewOutcome, Reviewer, Role},
    dual_control::{Command, DualControl, Posting, PostingKind, Route},
    DisputeOutcome, DisputeStatus,
};
use serde::{Deserialize, Deserializer};
use serde_json::json;

const MAX_SAFE_INTEGER: u64 = (1 << 53) - 1;

fn invalid() -> EvalResponse {
    EvalResponse::failure(EvalError::new(
        "validation-failed",
        "Invalid preflight facts",
    ))
}

fn units(raw: &str) -> Option<i64> {
    let value = raw.parse::<i64>().ok()?;
    (value >= 0 && value.to_string() == raw).then_some(value)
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
