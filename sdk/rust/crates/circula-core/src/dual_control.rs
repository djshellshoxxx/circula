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
}
