//! CPS-012 decision guards for a fresh dispute resolution or re-review.
//!
//! The adapter supplies current facts from one serialized write unit, after
//! authenticating write scope and checking the network freeze. Never take
//! reviewer facts from request JSON. A successful plan still requires ledger
//! capacity, status transitions, notifications, audit and idempotency in the
//! same unit. No state is changed here.

use core::fmt;

use crate::{next_dispute_status, DisputeCommand, DisputeOutcome, DisputeStatus};

/// AUD4-F02 cooldown after credential recovery, in milliseconds.
pub const RECOVERY_COOLDOWN_MS: i64 = 72 * 60 * 60 * 1000;

/// Relevant roles held in the case's network.
#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum Role {
    /// Administrator with lasting authority.
    Admin,
    /// Independently held reviewer role.
    Reviewer,
    /// Emergency administration alone never authorizes decisions.
    BreakGlass,
}

/// Participation established from the transaction, reversal and case records.
#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum Participation {
    /// Either trade party.
    Party,
    /// Original transaction creator.
    Creator,
    /// Original acceptor.
    Acceptor,
    /// Author of any reversal, including those outside the latest page.
    ReversalAuthor,
    /// Member who opened the dispute.
    Opener,
    /// Original decision maker.
    OriginalReviewer,
    /// Member requesting re-review.
    Requester,
}

/// Trusted authorization context. Include every role and all participation
/// found for the reviewer and their credential resetters in this network.
pub struct Reviewer<'a> {
    /// Current roles, distinguishing emergency access from lasting authority.
    pub roles: &'a [Role],
    /// Membership is active.
    pub active: bool,
    /// MFA requirements are satisfied or do not apply.
    pub mfa_satisfied: bool,
    /// Elapsed milliseconds since recovery, absent if never recovered.
    pub recovery_age_ms: Option<i64>,
    /// Reviewer's participation in this case.
    pub participation: &'a [Participation],
    /// Combined participation of all credential resetters.
    pub resetter_participation: &'a [Participation],
}

impl Reviewer<'_> {
    /// Role, membership, MFA and cooldown checks required even on replay.
    pub fn check_access(&self) -> Result<(), DecisionError> {
        if !self.active
            || !self.mfa_satisfied
            || !self
                .roles
                .iter()
                .any(|r| matches!(r, Role::Reviewer | Role::Admin))
            || self
                .recovery_age_ms
                .is_some_and(|age| age < RECOVERY_COOLDOWN_MS)
        {
            return Err(DecisionError::Forbidden);
        }
        Ok(())
    }
}

/// Decision facts and requested remedy. The response deadline must come from
/// the policy in force at opening, regardless of subsequent policy changes.
pub enum Decision<'a> {
    /// First decision under FR-073 and FR-076.
    Resolve {
        /// Current case status.
        status: DisputeStatus,
        /// Whether a response has been submitted.
        responded: bool,
        /// Remaining milliseconds until the deadline. Zero or less means elapsed.
        response_due_ms: i64,
        /// Explicit response waiver, with reason, if requested.
        waive_reason: Option<&'a str>,
        /// Resolution chosen by the reviewer.
        outcome: DisputeOutcome,
    },
    /// Single independent re-review under FR-078.
    ReReview {
        /// A request exists and is still undecided.
        requested: bool,
        /// The network allows new postings.
        network_active: bool,
        /// Another live dispute currently holds the same trade.
        competing_dispute: bool,
        /// Confirmation or additional reversal.
        outcome: ReReviewOutcome,
    },
}

/// Re-review leaves the original decision intact.
#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ReReviewOutcome {
    /// Leave settlement as it is.
    Confirmed,
    /// Reverse all remaining units.
    Upheld,
    /// Reverse an explicit positive amount.
    PartiallyUpheld,
}

/// A validated decision, before any attempt to post.
pub struct DecisionPlan<'a> {
    /// Minor units to reverse. Zero means no posting.
    pub reversal: i64,
    /// Trimmed reason to audit only when an early waiver was relied on.
    pub waiver_used: Option<&'a str>,
}

/// Refusals carry no private dispute text.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DecisionError {
    /// Reviewer lacks authority or independence.
    Forbidden,
    /// Invalid rationale, waiver or amount.
    ValidationFailed,
    /// The requested decision cannot be made in this state.
    InvalidState,
}

impl DecisionError {
    /// Stable domain code.
    pub const fn code(self) -> &'static str {
        match self {
            Self::Forbidden => "forbidden",
            Self::ValidationFailed => "validation-failed",
            Self::InvalidState => "invalid-transaction-state",
        }
    }
}

impl fmt::Display for DecisionError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.code())
    }
}

impl core::error::Error for DecisionError {}

/// Evaluate a fresh decision after replay lookup. Supply the remaining amount
/// from the locked original transaction. A requested amount of zero represents
/// omission in the Go service, after the HTTP adapter validates the wire value.
pub fn plan_decision<'a>(
    reviewer: &Reviewer<'_>,
    decision: Decision<'a>,
    rationale: &str,
    remaining: i64,
    amount: i64,
) -> Result<DecisionPlan<'a>, DecisionError> {
    use DecisionError::{Forbidden, InvalidState, ValidationFailed};
    reviewer.check_access()?;
    let rereview = matches!(decision, Decision::ReReview { .. });
    if matches!(
        decision,
        Decision::ReReview {
            requested: false,
            ..
        }
    ) {
        return Err(InvalidState);
    }
    if reviewer
        .participation
        .iter()
        .chain(reviewer.resetter_participation)
        .any(|p| {
            rereview
                || !matches!(
                    p,
                    Participation::OriginalReviewer | Participation::Requester
                )
        })
    {
        return Err(Forbidden);
    }
    if rationale.trim().is_empty() || rationale.chars().count() > 2000 || remaining < 0 {
        return Err(ValidationFailed);
    }
    let mut waiver_used = None;
    if let Decision::Resolve {
        responded: false,
        response_due_ms,
        waive_reason,
        ..
    } = decision
    {
        if response_due_ms > 0 {
            let reason = waive_reason.ok_or(InvalidState)?.trim();
            if reason.is_empty() || reason.chars().count() > 500 {
                return Err(ValidationFailed);
            }
            waiver_used = Some(reason);
        }
    }
    let reversal = match decision {
        Decision::Resolve {
            outcome: DisputeOutcome::Dismissed,
            ..
        }
        | Decision::ReReview {
            outcome: ReReviewOutcome::Confirmed,
            ..
        } if amount == 0 => 0,
        Decision::Resolve {
            outcome: DisputeOutcome::Upheld,
            ..
        }
        | Decision::ReReview {
            outcome: ReReviewOutcome::Upheld,
            ..
        } if amount == 0 || amount == remaining => {
            if remaining == 0 {
                return Err(InvalidState);
            }
            remaining
        }
        Decision::Resolve {
            outcome: DisputeOutcome::PartiallyUpheld,
            ..
        }
        | Decision::ReReview {
            outcome: ReReviewOutcome::PartiallyUpheld,
            ..
        } if amount > 0 && amount <= remaining => amount,
        _ => return Err(ValidationFailed),
    };
    match decision {
        Decision::Resolve { status, .. } => {
            next_dispute_status(status, DisputeCommand::Resolve).map_err(|_| InvalidState)?;
        }
        Decision::ReReview {
            network_active,
            competing_dispute,
            ..
        } if reversal > 0 && (!network_active || competing_dispute) => return Err(InvalidState),
        _ => {}
    }
    Ok(DecisionPlan {
        reversal,
        waiver_used,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    #[test]
    fn decision_error_is_core_error_with_fixed_display() {
        for (e, text) in [
            (DecisionError::Forbidden, "forbidden"),
            (DecisionError::ValidationFailed, "validation-failed"),
            (DecisionError::InvalidState, "invalid-transaction-state"),
        ] {
            let dyn_err: &dyn core::error::Error = &e;
            assert_eq!(dyn_err.to_string(), text);
            assert_eq!(dyn_err.to_string(), e.code());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn decision_error_display_never_echoes_dispute_text() {
        const SECRET: &str = "secret-rationale-7f3a";
        let reviewer = Reviewer {
            roles: &[Role::Reviewer],
            active: true,
            mfa_satisfied: true,
            recovery_age_ms: None,
            participation: &[],
            resetter_participation: &[],
        };
        let decision = Decision::Resolve {
            status: DisputeStatus::Open,
            responded: true,
            response_due_ms: 0,
            waive_reason: Some(SECRET),
            outcome: DisputeOutcome::Dismissed,
        };
        let err = plan_decision(&reviewer, decision, SECRET, -1, 0)
            .err()
            .expect("negative remaining amount is refused");
        assert_eq!(err, DecisionError::ValidationFailed);
        assert!(!err.to_string().contains(SECRET));
    }

    mod props {
        use super::*;
        use crate::DisputeOutcome;
        use proptest::prelude::*;

        fn arb_role() -> impl Strategy<Value = Role> {
            prop_oneof![
                Just(Role::Admin),
                Just(Role::Reviewer),
                Just(Role::BreakGlass)
            ]
        }

        fn arb_participation() -> impl Strategy<Value = Participation> {
            prop_oneof![
                Just(Participation::Party),
                Just(Participation::Creator),
                Just(Participation::Acceptor),
                Just(Participation::ReversalAuthor),
                Just(Participation::Opener),
                Just(Participation::OriginalReviewer),
                Just(Participation::Requester),
            ]
        }

        fn arb_resolve_outcome() -> impl Strategy<Value = DisputeOutcome> {
            prop_oneof![
                Just(DisputeOutcome::Dismissed),
                Just(DisputeOutcome::Upheld),
                Just(DisputeOutcome::PartiallyUpheld),
            ]
        }

        fn arb_rereview_outcome() -> impl Strategy<Value = ReReviewOutcome> {
            prop_oneof![
                Just(ReReviewOutcome::Confirmed),
                Just(ReReviewOutcome::Upheld),
                Just(ReReviewOutcome::PartiallyUpheld),
            ]
        }

        proptest! {
            #[test]
            fn prop_access_gate_and_cooldown_enforced(
                roles in prop::collection::vec(arb_role(), 0..4),
                active in any::<bool>(),
                mfa_satisfied in any::<bool>(),
                recovery_age_ms in prop::option::of(0_i64..=(RECOVERY_COOLDOWN_MS + 1_000)),
            ) {
                let reviewer = Reviewer {
                    roles: &roles,
                    active,
                    mfa_satisfied,
                    recovery_age_ms,
                    participation: &[],
                    resetter_participation: &[],
                };
                let has_lasting = roles.iter().any(|r| matches!(r, Role::Admin | Role::Reviewer));
                let cooled = recovery_age_ms.is_none_or(|age| age >= RECOVERY_COOLDOWN_MS);
                let allowed = active && mfa_satisfied && has_lasting && cooled;
                prop_assert_eq!(reviewer.check_access().is_ok(), allowed);
                if !allowed {
                    prop_assert_eq!(reviewer.check_access(), Err(DecisionError::Forbidden));
                }
            }

            #[test]
            fn prop_resolve_plan_respects_reversal_and_waiver_invariants(
                remaining in -5_i64..=100_i64,
                amount in -5_i64..=105_i64,
                responded in any::<bool>(),
                response_due_ms in -10_i64..=10_i64,
                has_waiver in any::<bool>(),
                outcome in arb_resolve_outcome(),
            ) {
                let reviewer = Reviewer {
                    roles: &[Role::Reviewer],
                    active: true,
                    mfa_satisfied: true,
                    recovery_age_ms: None,
                    participation: &[],
                    resetter_participation: &[],
                };
                let decision = Decision::Resolve {
                    status: DisputeStatus::UnderReview,
                    responded,
                    response_due_ms,
                    waive_reason: has_waiver.then_some(" urgent "),
                    outcome,
                };
                if let Ok(plan) = plan_decision(&reviewer, decision, "valid rationale", remaining, amount) {
                    prop_assert!(plan.reversal >= 0 && plan.reversal <= remaining);
                    match outcome {
                        DisputeOutcome::Dismissed => prop_assert_eq!(plan.reversal, 0),
                        DisputeOutcome::Upheld => {
                            prop_assert!(remaining > 0);
                            prop_assert_eq!(plan.reversal, remaining);
                        }
                        DisputeOutcome::PartiallyUpheld => {
                            prop_assert!(amount > 0 && amount <= remaining);
                            prop_assert_eq!(plan.reversal, amount);
                        }
                    }
                    let needs_waiver = !responded && response_due_ms > 0;
                    prop_assert_eq!(plan.waiver_used.is_some(), needs_waiver);
                    if let Some(w) = plan.waiver_used {
                        prop_assert_eq!(w, "urgent");
                    }
                }
            }

            #[test]
            fn prop_rereview_rejects_any_conflict_or_resetter_conflict(
                participation in prop::collection::vec(arb_participation(), 0..4),
                resetter_participation in prop::collection::vec(arb_participation(), 0..4),
                outcome in arb_rereview_outcome(),
                remaining in 1_i64..=100_i64,
            ) {
                let reviewer = Reviewer {
                    roles: &[Role::Reviewer],
                    active: true,
                    mfa_satisfied: true,
                    recovery_age_ms: None,
                    participation: &participation,
                    resetter_participation: &resetter_participation,
                };
                let amount = match outcome {
                    ReReviewOutcome::Confirmed | ReReviewOutcome::Upheld => 0,
                    ReReviewOutcome::PartiallyUpheld => remaining,
                };
                let res = plan_decision(
                    &reviewer,
                    Decision::ReReview {
                        requested: true,
                        network_active: true,
                        competing_dispute: false,
                        outcome,
                    },
                    "independent review",
                    remaining,
                    amount,
                );
                if !participation.is_empty() || !resetter_participation.is_empty() {
                    prop_assert_eq!(res.err(), Some(DecisionError::Forbidden));
                } else {
                    prop_assert!(res.is_ok());
                }
            }
        }
    }
}
