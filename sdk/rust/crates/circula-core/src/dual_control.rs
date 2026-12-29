//! CPS-011 / SEC-011 adjustment routing and approver independence.
//!
//! Read all facts from one serialized write unit, never from the request.
//! The caller must authenticate the actor, enforce network, role, MFA and
//! conflict checks, and validate the amount, target and credit capacity.
//! Revalidate at approval. A pass here alone never authorizes posting.

use core::fmt;

/// SEC-011 option C rolling window, exclusive at exactly 24 hours.
pub const WINDOW_MS: u64 = 86_400_000;

/// Already validated operation. Only the trusted operator adapter can
/// select the operator variant.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Command {
    /// Direct member-administrator adjustment (D8).
    Direct,
    /// Adjustment that may enter the pending flow.
    Request,
    /// Administrative reversal of an adjustment, within its remaining amount.
    Reverse,
    /// Positive increase to a member limit, default limit or sign-up grant.
    Raise,
    /// The same positive increase through an authorized operator command.
    OperatorRaise,
}

/// Classification from committed transactions and pending-request links.
#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum PostingKind {
    /// Direct credit adjustment.
    Credit,
    /// Direct debit adjustment.
    Debit,
    /// Posted with a second administrator's approval.
    Approved,
    /// Reversal of an adjustment.
    AdjustmentReversal,
    /// Reversal of a trade.
    TradeReversal,
    /// Ordinary trade.
    Trade,
}

/// Trusted posting facts. Credits and debits both count as positive magnitudes.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Posting {
    /// Classification determined by the ledger adapter.
    pub kind: PostingKind,
    /// Absolute amount in minor units.
    pub amount: i64,
    /// Elapsed milliseconds since posting.
    pub age_ms: u64,
    /// The posting was created by the administrator making this request.
    pub same_admin: bool,
    /// The posting belongs to the affected network.
    pub same_network: bool,
}

/// Effective network facts at the instant of the write.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DualControl {
    /// Policy threshold in minor units. Zero disables dual control.
    pub threshold: i64,
    /// Current number of active administrators, excluding expired grants.
    pub active_admins: u32,
}

/// Result of evaluating SEC-011 alone.
#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Serialize)]
#[serde(rename_all = "kebab-case")]
pub enum Route {
    /// Continue through the other posting checks.
    Pass,
    /// Record a request and audit event without posting.
    Pending,
    /// Refuse this command. A separate approval path is required.
    ApprovalRequired,
    /// A required second administrator is unavailable.
    InvalidTransactionState,
}

impl Route {
    /// Canonical wire label matching `docs/protocols/dual-control-vectors.json`.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Pass => "pass",
            Self::Pending => "pending",
            Self::ApprovalRequired => "approval-required",
            Self::InvalidTransactionState => "invalid-transaction-state",
        }
    }

    /// Stable Circula refusal error code when this route refuses the command, or `None` for
    /// [`Route::Pass`] and [`Route::Pending`].
    pub const fn error_code(self) -> Option<&'static str> {
        match self {
            Self::Pass | Self::Pending => None,
            Self::ApprovalRequired => Some("approval-required"),
            Self::InvalidTransactionState => Some("invalid-transaction-state"),
        }
    }
}

/// Malformed financial facts cannot produce a posting route.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum InvalidAmount {
    /// Threshold outside the policy range.
    Threshold,
    /// Amount or increase outside the positive policy range.
    Command,
    /// Posting magnitude outside the positive policy range.
    History,
    /// Qualifying totals exceed signed 64-bit storage.
    HistoryOverflow,
}

impl InvalidAmount {
    /// Stable machine-readable Circula error code (CPS-011, CPS-017 §3.1).
    pub const fn code(self) -> &'static str {
        match self {
            Self::Threshold | Self::Command | Self::History => "validation-failed",
            Self::HistoryOverflow => "internal-error",
        }
    }
}

impl fmt::Display for InvalidAmount {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(match self {
            Self::Threshold => "threshold outside policy range",
            Self::Command => "amount outside positive policy range",
            Self::History => "history posting outside positive policy range",
            Self::HistoryOverflow => "history totals exceed signed 64-bit storage",
        })
    }
}

impl core::error::Error for InvalidAmount {}

impl DualControl {
    /// Evaluates D1, D6, D8 and options A.1, B.1 and C. Supply complete
    /// history for the window. A failed history lookup must abort the write.
    pub fn route(
        &self,
        command: Command,
        amount: i64,
        history: &[Posting],
    ) -> Result<Route, InvalidAmount> {
        if !(0..=crate::money::MAX_POLICY_AMOUNT).contains(&self.threshold) {
            return Err(InvalidAmount::Threshold);
        }
        if !(1..=crate::money::MAX_POLICY_AMOUNT).contains(&amount) {
            return Err(InvalidAmount::Command);
        }
        if history
            .iter()
            .any(|row| !(1..=crate::money::MAX_POLICY_AMOUNT).contains(&row.amount))
        {
            return Err(InvalidAmount::History);
        }
        if self.threshold == 0 || command == Command::OperatorRaise {
            return Ok(Route::Pass);
        }
        let second = self.active_admins >= 2;
        let above = amount > self.threshold;
        if command == Command::Raise {
            return Ok(if second && above {
                Route::ApprovalRequired
            } else {
                Route::Pass
            });
        }
        // D1 survives loss of the second admin. A.1 and C do not.
        if command == Command::Reverse && !second {
            return Ok(Route::Pass);
        }
        if !above && (!second || !over_cap(self.threshold - amount, history)?) {
            return Ok(Route::Pass);
        }
        Ok(match command {
            Command::Request if second => Route::Pending,
            Command::Request => Route::InvalidTransactionState,
            _ => Route::ApprovalRequired,
        })
    }
}

fn over_cap(remaining: i64, history: &[Posting]) -> Result<bool, InvalidAmount> {
    let mut sum = 0i64;
    for row in history {
        if !row.same_network
            || !row.same_admin
            || row.age_ms >= WINDOW_MS
            || !matches!(
                row.kind,
                PostingKind::Credit | PostingKind::Debit | PostingKind::AdjustmentReversal
            )
        {
            continue;
        }
        // Match the repository's checked SUM, even if already over the cap.
        sum = sum
            .checked_add(row.amount)
            .ok_or(InvalidAmount::HistoryOverflow)?;
    }
    Ok(sum > remaining)
}

/// Latest administrator grant for a member of this network.
pub struct Grant<'a> {
    /// Member who received the role.
    pub member: &'a str,
    /// Granting administrator, or None for an operator grant.
    pub granted_by: Option<&'a str>,
    /// Elapsed milliseconds since the grant.
    pub age_ms: u64,
}

/// D3 / A3-01 decision guard for an already authenticated, active,
/// lasting administrator. Supply the latest grants in order starting
/// with the decider. Missing or cyclic history fails closed. The founder
/// has a self-grant. The delay applies to the decider's grant only.
pub fn independent_decider(
    decider: &str,
    proposer: &str,
    target: &str,
    delay_ms: u64,
    chain: &[Grant<'_>],
) -> bool {
    if decider.is_empty()
        || proposer.is_empty()
        || target.is_empty()
        || decider == proposer
        || decider == target
    {
        return false;
    }
    let mut current = decider;
    for (i, grant) in chain.iter().take(32).enumerate() {
        if grant.member != current || chain[..i].iter().any(|past| past.member == current) {
            return false;
        }
        if grant.granted_by == Some(current) {
            return true;
        }
        if i == 0 && grant.age_ms < delay_ms {
            return false;
        }
        match grant.granted_by {
            None => return true,
            Some(by) if by.is_empty() || by == proposer => return false,
            Some(by) => current = by,
        }
    }
    false
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    #[test]
    fn invalid_amount_is_core_error_with_fixed_display() {
        for (e, text) in [
            (InvalidAmount::Threshold, "threshold outside policy range"),
            (
                InvalidAmount::Command,
                "amount outside positive policy range",
            ),
            (
                InvalidAmount::History,
                "history posting outside positive policy range",
            ),
            (
                InvalidAmount::HistoryOverflow,
                "history totals exceed signed 64-bit storage",
            ),
        ] {
            let dyn_err: &dyn core::error::Error = &e;
            assert_eq!(dyn_err.to_string(), text);
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn invalid_amount_display_never_echoes_amounts() {
        let policy = DualControl {
            threshold: -123_456_789_012,
            active_admins: 2,
        };
        let err = policy.route(Command::Direct, 5, &[]).unwrap_err();
        assert_eq!(err, InvalidAmount::Threshold);
        assert!(!err.to_string().contains("123456789012"));

        let policy = DualControl {
            threshold: 100,
            active_admins: 2,
        };
        let err = policy
            .route(Command::Direct, -987_654_321_098, &[])
            .unwrap_err();
        assert_eq!(err, InvalidAmount::Command);
        assert!(!err.to_string().contains("987654321098"));
    }

    mod props {
        use super::*;
        use crate::money::MAX_POLICY_AMOUNT;
        use alloc::vec;
        use alloc::vec::Vec;
        use proptest::prelude::*;

        fn arb_command() -> impl Strategy<Value = Command> {
            prop_oneof![
                Just(Command::Direct),
                Just(Command::Request),
                Just(Command::Reverse),
                Just(Command::Raise),
                Just(Command::OperatorRaise),
            ]
        }

        fn arb_posting_kind() -> impl Strategy<Value = PostingKind> {
            prop_oneof![
                Just(PostingKind::Credit),
                Just(PostingKind::Debit),
                Just(PostingKind::AdjustmentReversal),
                Just(PostingKind::Approved),
                Just(PostingKind::TradeReversal),
                Just(PostingKind::Trade),
            ]
        }

        fn arb_posting() -> impl Strategy<Value = Posting> {
            (
                arb_posting_kind(),
                1_i64..=1_000_000_i64,
                prop_oneof![0_u64..WINDOW_MS, WINDOW_MS..=WINDOW_MS + 10_000],
                any::<bool>(),
                any::<bool>(),
            )
                .prop_map(|(kind, amount, age_ms, same_admin, same_network)| Posting {
                    kind,
                    amount,
                    age_ms,
                    same_admin,
                    same_network,
                })
        }

        proptest! {
            #[test]
            fn prop_zero_threshold_and_operator_raise_always_pass(
                cmd in arb_command(),
                amount in 1_i64..=MAX_POLICY_AMOUNT,
                active_admins in 0_u32..=10_u32,
                history in prop::collection::vec(arb_posting(), 0..16),
            ) {
                let disabled = DualControl { threshold: 0, active_admins };
                prop_assert_eq!(disabled.route(cmd, amount, &history), Ok(Route::Pass));

                let enabled = DualControl { threshold: 100, active_admins };
                prop_assert_eq!(
                    enabled.route(Command::OperatorRaise, amount, &history),
                    Ok(Route::Pass)
                );
            }

            #[test]
            fn prop_non_qualifying_history_does_not_affect_route(
                threshold in 1_i64..=1_000_000_i64,
                active_admins in 0_u32..=5_u32,
                cmd in arb_command(),
                amount in 1_i64..=1_000_000_i64,
                history in prop::collection::vec(arb_posting(), 0..16),
            ) {
                let policy = DualControl { threshold, active_admins };
                let qualifying: Vec<Posting> = history
                    .iter()
                    .filter(|p| {
                        p.same_network
                            && p.same_admin
                            && p.age_ms < WINDOW_MS
                            && matches!(
                                p.kind,
                                PostingKind::Credit
                                    | PostingKind::Debit
                                    | PostingKind::AdjustmentReversal
                            )
                    })
                    .cloned()
                    .collect();

                let with_all = policy.route(cmd, amount, &history);
                let with_qual = policy.route(cmd, amount, &qualifying);
                prop_assert_eq!(with_all, with_qual);

                if let Ok(route) = with_all {
                    match cmd {
                        Command::Request => prop_assert_ne!(route, Route::ApprovalRequired),
                        Command::Direct | Command::Reverse | Command::Raise => {
                            prop_assert_ne!(route, Route::Pending);
                            prop_assert_ne!(route, Route::InvalidTransactionState);
                        }
                        Command::OperatorRaise => prop_assert_eq!(route, Route::Pass),
                    }
                    prop_assert_eq!(
                        route.error_code().is_some(),
                        matches!(route, Route::ApprovalRequired | Route::InvalidTransactionState)
                    );
                }
            }

            #[test]
            fn prop_independent_decider_rejects_self_and_unaged_grants(
                delay_ms in 1_u64..=1_000_000_u64,
                age_below in 0_u64..=1_000_000_u64,
            ) {
                let age_ms = age_below % delay_ms;
                let unaged = vec![
                    Grant { member: "m-decider", granted_by: Some("m-root"), age_ms },
                    Grant { member: "m-root", granted_by: None, age_ms: delay_ms },
                ];
                prop_assert!(!independent_decider("m-decider", "m-prop", "m-target", delay_ms, &unaged));

                let aged = vec![
                    Grant { member: "m-decider", granted_by: Some("m-root"), age_ms: delay_ms },
                    Grant { member: "m-root", granted_by: None, age_ms: 0 },
                ];
                prop_assert!(independent_decider("m-decider", "m-prop", "m-target", delay_ms, &aged));
                prop_assert!(!independent_decider("m-decider", "m-decider", "m-target", delay_ms, &aged));
                prop_assert!(!independent_decider("m-decider", "m-prop", "m-decider", delay_ms, &aged));
            }
        }
    }
}
