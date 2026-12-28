//! CPS-003 transaction, membership, account, and dispute state machines.
//!
//! Matches `internal/domain/statemachine.go` and `docs/protocols/transaction-model.json`.

use core::fmt;
use core::str::FromStr;

use serde::{Deserialize, Serialize};

/// Transaction kind (DOM-009).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TxKind {
    /// Member-to-member trade.
    Trade,
    /// Compensating reversal of an earlier transaction.
    Reversal,
    /// Administrative adjustment.
    Adjustment,
    /// Network grant (e.g., signup or incentive grant).
    Grant,
}

impl TxKind {
    /// Returns the canonical wire string for this transaction kind.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Trade => "trade",
            Self::Reversal => "reversal",
            Self::Adjustment => "adjustment",
            Self::Grant => "grant",
        }
    }
}

impl fmt::Display for TxKind {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Transaction lifecycle status (DOM-010 / CPS-003).
///
/// [`TxStatus::Accepted`] is a transient intermediate within atomic acceptance and is
/// never persisted as a settled state.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TxStatus {
    /// Trade proposed; awaiting counterparty consent.
    Proposed,
    /// Transient intermediate inside atomic acceptance (never persisted).
    Accepted,
    /// Posted with two equal and opposite ledger entries.
    Completed,
    /// Counterparty declined the proposal.
    Declined,
    /// Proposer withdrew, or administrator/departure cancelled the proposal.
    Cancelled,
    /// Proposal expired before acceptance.
    Expired,
    /// Completed trade currently under dispute.
    Disputed,
    /// Fully reversed by compensating reversal transaction(s).
    Reversed,
}

/// Every [`TxStatus`] variant in canonical order (for exhaustive tests).
pub const ALL_TX_STATUSES: [TxStatus; 8] = [
    TxStatus::Proposed,
    TxStatus::Accepted,
    TxStatus::Completed,
    TxStatus::Declined,
    TxStatus::Cancelled,
    TxStatus::Expired,
    TxStatus::Disputed,
    TxStatus::Reversed,
];

impl TxStatus {
    /// Returns the canonical wire string for this status.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Proposed => "proposed",
            Self::Accepted => "accepted",
            Self::Completed => "completed",
            Self::Declined => "declined",
            Self::Cancelled => "cancelled",
            Self::Expired => "expired",
            Self::Disputed => "disputed",
            Self::Reversed => "reversed",
        }
    }

    /// Reports whether no [`TxCommand`] can transition out of this status.
    ///
    /// Matches Go's `(TxStatus).IsTerminal()` (`Accepted`, `Declined`, `Cancelled`, `Expired`, `Reversed`).
    pub const fn is_terminal(self) -> bool {
        !matches!(self, Self::Proposed | Self::Completed | Self::Disputed)
    }

    /// Reports whether transactions in this status have posted ledger entries.
    pub const fn is_posted(self) -> bool {
        matches!(self, Self::Completed | Self::Disputed | Self::Reversed)
    }
}

impl fmt::Display for TxStatus {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for TxStatus {
    type Err = StateError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        match s {
            "proposed" => Ok(Self::Proposed),
            "accepted" => Ok(Self::Accepted),
            "completed" => Ok(Self::Completed),
            "declined" => Ok(Self::Declined),
            "cancelled" => Ok(Self::Cancelled),
            "expired" => Ok(Self::Expired),
            "disputed" => Ok(Self::Disputed),
            "reversed" => Ok(Self::Reversed),
            _ => Err(StateError::UnknownStatus),
        }
    }
}

/// Command input to the transaction state machine (DOM-010).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TxCommand {
    /// Counterparty accepts proposal (atomic posting to `Completed`).
    Accept,
    /// Counterparty declines proposal.
    Decline,
    /// Proposal withdrawn by proposer, or cancelled on departure / by admin.
    Cancel,
    /// Proposal expires.
    Expire,
    /// Party opens a dispute on a completed trade.
    OpenDispute,
    /// Dispute dismissed, withdrawn, or resolved with partial reversal.
    CloseDispute,
    /// Cumulative reversal equals original transaction amount.
    ReverseFull,
    /// Cumulative reversal remains strictly below original transaction amount.
    ReversePartial,
}

/// Every [`TxCommand`] variant in canonical order (for exhaustive tests).
pub const ALL_TX_COMMANDS: [TxCommand; 8] = [
    TxCommand::Accept,
    TxCommand::Decline,
    TxCommand::Cancel,
    TxCommand::Expire,
    TxCommand::OpenDispute,
    TxCommand::CloseDispute,
    TxCommand::ReverseFull,
    TxCommand::ReversePartial,
];

impl TxCommand {
    /// Returns the canonical wire string for this command.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Accept => "accept",
            Self::Decline => "decline",
            Self::Cancel => "cancel",
            Self::Expire => "expire",
            Self::OpenDispute => "open_dispute",
            Self::CloseDispute => "close_dispute",
            Self::ReverseFull => "reverse_full",
            Self::ReversePartial => "reverse_partial",
        }
    }
}

impl fmt::Display for TxCommand {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Applies `cmd` to transaction status `from` according to the exhaustive DOM-010 table.
pub const fn next_tx_status(from: TxStatus, cmd: TxCommand) -> Result<TxStatus, StateError> {
    match (from, cmd) {
        (TxStatus::Proposed, TxCommand::Accept) => Ok(TxStatus::Completed),
        (TxStatus::Proposed, TxCommand::Decline) => Ok(TxStatus::Declined),
        (TxStatus::Proposed, TxCommand::Cancel) => Ok(TxStatus::Cancelled),
        (TxStatus::Proposed, TxCommand::Expire) => Ok(TxStatus::Expired),
        (TxStatus::Completed, TxCommand::OpenDispute) => Ok(TxStatus::Disputed),
        (TxStatus::Completed, TxCommand::ReverseFull) => Ok(TxStatus::Reversed),
        (TxStatus::Completed, TxCommand::ReversePartial) => Ok(TxStatus::Completed),
        (TxStatus::Disputed, TxCommand::CloseDispute) => Ok(TxStatus::Completed),
        (TxStatus::Disputed, TxCommand::ReverseFull) => Ok(TxStatus::Reversed),
        (TxStatus::Disputed, TxCommand::ReversePartial) => Ok(TxStatus::Disputed),
        _ => Err(StateError::InvalidTxTransition { from, cmd }),
    }
}

/// Membership lifecycle status (DOM-003).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum MemberStatus {
    /// Awaiting join approval; carries no active account.
    Pending,
    /// Active member permitted to propose and accept trades.
    Active,
    /// Temporarily suspended; account frozen.
    Suspended,
    /// Permanently departed; account closed.
    Departed,
}

/// Every [`MemberStatus`] variant in canonical order.
pub const ALL_MEMBER_STATUSES: [MemberStatus; 4] = [
    MemberStatus::Pending,
    MemberStatus::Active,
    MemberStatus::Suspended,
    MemberStatus::Departed,
];

impl MemberStatus {
    /// Returns the canonical wire string for this membership status.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Pending => "pending",
            Self::Active => "active",
            Self::Suspended => "suspended",
            Self::Departed => "departed",
        }
    }
}

impl fmt::Display for MemberStatus {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Validates a DOM-003 membership status transition.
pub const fn check_member_transition(
    from: MemberStatus,
    to: MemberStatus,
) -> Result<(), StateError> {
    match (from, to) {
        (MemberStatus::Pending, MemberStatus::Active | MemberStatus::Departed)
        | (MemberStatus::Active, MemberStatus::Suspended | MemberStatus::Departed)
        | (MemberStatus::Suspended, MemberStatus::Active | MemberStatus::Departed) => Ok(()),
        _ => Err(StateError::InvalidMemberTransition { from, to }),
    }
}

/// Account operational state derived from membership status (DOM-004).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AccountState {
    /// Account can participate in new trades.
    Active,
    /// Account is frozen while the member is suspended.
    Frozen,
    /// Account is closed (pending or departed membership).
    Closed,
}

impl AccountState {
    /// Returns the canonical wire string for this account state.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Active => "active",
            Self::Frozen => "frozen",
            Self::Closed => "closed",
        }
    }
}

impl fmt::Display for AccountState {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Derives the [`AccountState`] from a [`MemberStatus`] (DOM-004).
pub const fn account_state_for(status: MemberStatus) -> AccountState {
    match status {
        MemberStatus::Active => AccountState::Active,
        MemberStatus::Suspended => AccountState::Frozen,
        MemberStatus::Pending | MemberStatus::Departed => AccountState::Closed,
    }
}

/// Dispute lifecycle status (DOM-018).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DisputeStatus {
    /// Dispute opened; awaiting reviewer pickup or withdrawal.
    Open,
    /// Reviewer actively investigating.
    UnderReview,
    /// Decision upheld, but compensating reversal blocked by LED-5 credit capacity.
    PostingPending,
    /// Dispute concluded (dismissed or reversal posted).
    Resolved,
    /// Dispute withdrawn by opener prior to decision.
    Withdrawn,
}

/// Every [`DisputeStatus`] variant in canonical order.
pub const ALL_DISPUTE_STATUSES: [DisputeStatus; 5] = [
    DisputeStatus::Open,
    DisputeStatus::UnderReview,
    DisputeStatus::PostingPending,
    DisputeStatus::Resolved,
    DisputeStatus::Withdrawn,
];

impl DisputeStatus {
    /// Returns the canonical wire string for this dispute status.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Open => "open",
            Self::UnderReview => "under_review",
            Self::PostingPending => "posting_pending",
            Self::Resolved => "resolved",
            Self::Withdrawn => "withdrawn",
        }
    }

    /// Reports whether no [`DisputeCommand`] can leave this status.
    pub const fn is_terminal(self) -> bool {
        matches!(self, Self::Resolved | Self::Withdrawn)
    }
}

impl fmt::Display for DisputeStatus {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Reviewer decision outcome for a dispute (DOM-018).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DisputeOutcome {
    /// Dispute dismissed with no reversal.
    Dismissed,
    /// Dispute upheld for full reversal.
    Upheld,
    /// Dispute partially upheld for a partial reversal.
    PartiallyUpheld,
}

impl DisputeOutcome {
    /// Returns the canonical wire string for this dispute outcome.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Dismissed => "dismissed",
            Self::Upheld => "upheld",
            Self::PartiallyUpheld => "partially_upheld",
        }
    }
}

impl fmt::Display for DisputeOutcome {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Command input to the dispute state machine (DOM-018).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DisputeCommand {
    /// Reviewer begins reviewing an open dispute.
    StartReview,
    /// Opener withdraws the dispute prior to decision.
    Withdraw,
    /// Dispute dismissed or upheld reversal posted immediately.
    Resolve,
    /// Dispute upheld, but reversal posting is blocked by LED-5 capacity.
    Block,
    /// Previously blocked upheld reversal successfully posts.
    RetryPost,
}

/// Every [`DisputeCommand`] variant in canonical order.
pub const ALL_DISPUTE_COMMANDS: [DisputeCommand; 5] = [
    DisputeCommand::StartReview,
    DisputeCommand::Withdraw,
    DisputeCommand::Resolve,
    DisputeCommand::Block,
    DisputeCommand::RetryPost,
];

impl DisputeCommand {
    /// Returns the canonical wire string for this dispute command.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::StartReview => "start_review",
            Self::Withdraw => "withdraw",
            Self::Resolve => "resolve",
            Self::Block => "block",
            Self::RetryPost => "retry_post",
        }
    }
}

impl fmt::Display for DisputeCommand {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Applies `cmd` to dispute status `from` according to DOM-018.
///
/// Withdrawal is only permitted before a decision (`Open` or `UnderReview`).
pub const fn next_dispute_status(
    from: DisputeStatus,
    cmd: DisputeCommand,
) -> Result<DisputeStatus, StateError> {
    match (from, cmd) {
        (DisputeStatus::Open, DisputeCommand::StartReview) => Ok(DisputeStatus::UnderReview),
        (DisputeStatus::Open | DisputeStatus::UnderReview, DisputeCommand::Withdraw) => {
            Ok(DisputeStatus::Withdrawn)
        }
        (DisputeStatus::Open | DisputeStatus::UnderReview, DisputeCommand::Resolve) => {
            Ok(DisputeStatus::Resolved)
        }
        (DisputeStatus::Open | DisputeStatus::UnderReview, DisputeCommand::Block) => {
            Ok(DisputeStatus::PostingPending)
        }
        (DisputeStatus::PostingPending, DisputeCommand::RetryPost) => Ok(DisputeStatus::Resolved),
        _ => Err(StateError::InvalidDisputeTransition { from, cmd }),
    }
}

/// Error returned when a state-machine transition is refused or a status string is unknown.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum StateError {
    /// Transaction command not permitted in the current status.
    InvalidTxTransition {
        /// Current transaction status.
        from: TxStatus,
        /// Rejected command.
        cmd: TxCommand,
    },
    /// Membership status change not permitted by DOM-003.
    InvalidMemberTransition {
        /// Current membership status.
        from: MemberStatus,
        /// Rejected target status.
        to: MemberStatus,
    },
    /// Dispute command not permitted in the current status.
    InvalidDisputeTransition {
        /// Current dispute status.
        from: DisputeStatus,
        /// Rejected command.
        cmd: DisputeCommand,
    },
    /// Unknown status string encountered while parsing.
    UnknownStatus,
}

impl StateError {
    /// Stable machine-readable Circula error code (`"invalid-transaction-state"`).
    pub const fn code(self) -> &'static str {
        "invalid-transaction-state"
    }
}

impl fmt::Display for StateError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidTxTransition { from, cmd } => {
                write!(f, "transaction is {from}; {cmd} not allowed")
            }
            Self::InvalidMemberTransition { from, to } => {
                write!(f, "membership cannot change from {from} to {to}")
            }
            Self::InvalidDisputeTransition { from, cmd } => {
                write!(f, "dispute is {from}; {cmd} not allowed")
            }
            Self::UnknownStatus => write!(f, "unknown status"),
        }
    }
}

impl core::error::Error for StateError {}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    #[test]
    fn state_error_is_core_error() {
        let errors = [
            StateError::InvalidTxTransition {
                from: TxStatus::Proposed,
                cmd: TxCommand::ReverseFull,
            },
            StateError::InvalidMemberTransition {
                from: MemberStatus::Active,
                to: MemberStatus::Pending,
            },
            StateError::InvalidDisputeTransition {
                from: DisputeStatus::Resolved,
                cmd: DisputeCommand::Resolve,
            },
            StateError::UnknownStatus,
        ];
        for e in errors {
            let dyn_err: &dyn core::error::Error = &e;
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn tx_state_machine_exhaustive() {
        let mut allowed_count = 0;
        for from in ALL_TX_STATUSES {
            for cmd in ALL_TX_COMMANDS {
                let expected = match (from, cmd) {
                    (TxStatus::Proposed, TxCommand::Accept) => Some(TxStatus::Completed),
                    (TxStatus::Proposed, TxCommand::Decline) => Some(TxStatus::Declined),
                    (TxStatus::Proposed, TxCommand::Cancel) => Some(TxStatus::Cancelled),
                    (TxStatus::Proposed, TxCommand::Expire) => Some(TxStatus::Expired),
                    (TxStatus::Completed, TxCommand::OpenDispute) => Some(TxStatus::Disputed),
                    (TxStatus::Completed, TxCommand::ReverseFull) => Some(TxStatus::Reversed),
                    (TxStatus::Completed, TxCommand::ReversePartial) => Some(TxStatus::Completed),
                    (TxStatus::Disputed, TxCommand::CloseDispute) => Some(TxStatus::Completed),
                    (TxStatus::Disputed, TxCommand::ReverseFull) => Some(TxStatus::Reversed),
                    (TxStatus::Disputed, TxCommand::ReversePartial) => Some(TxStatus::Disputed),
                    _ => None,
                };
                match (expected, next_tx_status(from, cmd)) {
                    (Some(want), Ok(got)) => {
                        assert_eq!(got, want);
                        allowed_count += 1;
                    }
                    (None, Err(StateError::InvalidTxTransition { from: ef, cmd: ec })) => {
                        assert_eq!(ef, from);
                        assert_eq!(ec, cmd);
                    }
                    (want, got) => panic!("{from} --{cmd}--> got {got:?}, want {want:?}"),
                }
            }
        }
        assert_eq!(allowed_count, 10);
    }

    #[test]
    fn terminal_statuses_match_go() {
        for s in [
            TxStatus::Declined,
            TxStatus::Cancelled,
            TxStatus::Expired,
            TxStatus::Reversed,
            TxStatus::Accepted,
        ] {
            assert!(s.is_terminal(), "{s} should be terminal");
        }
        for s in [TxStatus::Proposed, TxStatus::Completed, TxStatus::Disputed] {
            assert!(!s.is_terminal(), "{s} must not be terminal");
        }
    }

    #[test]
    fn member_transitions_and_account_state_exhaustive() {
        for from in ALL_MEMBER_STATUSES {
            for to in ALL_MEMBER_STATUSES {
                let allowed = matches!(
                    (from, to),
                    (MemberStatus::Pending, MemberStatus::Active)
                        | (MemberStatus::Pending, MemberStatus::Departed)
                        | (MemberStatus::Active, MemberStatus::Suspended)
                        | (MemberStatus::Suspended, MemberStatus::Active)
                        | (MemberStatus::Active, MemberStatus::Departed)
                        | (MemberStatus::Suspended, MemberStatus::Departed)
                );
                assert_eq!(check_member_transition(from, to).is_ok(), allowed);
            }
        }
        assert_eq!(
            account_state_for(MemberStatus::Active),
            AccountState::Active
        );
        assert_eq!(
            account_state_for(MemberStatus::Suspended),
            AccountState::Frozen
        );
        assert_eq!(
            account_state_for(MemberStatus::Departed),
            AccountState::Closed
        );
        assert_eq!(
            account_state_for(MemberStatus::Pending),
            AccountState::Closed
        );
    }

    #[test]
    fn dispute_state_machine_exhaustive() {
        let mut allowed_count = 0;
        for from in ALL_DISPUTE_STATUSES {
            for cmd in ALL_DISPUTE_COMMANDS {
                let expected = match (from, cmd) {
                    (DisputeStatus::Open, DisputeCommand::StartReview) => {
                        Some(DisputeStatus::UnderReview)
                    }
                    (DisputeStatus::Open, DisputeCommand::Withdraw)
                    | (DisputeStatus::UnderReview, DisputeCommand::Withdraw) => {
                        Some(DisputeStatus::Withdrawn)
                    }
                    (DisputeStatus::Open, DisputeCommand::Resolve)
                    | (DisputeStatus::UnderReview, DisputeCommand::Resolve) => {
                        Some(DisputeStatus::Resolved)
                    }
                    (DisputeStatus::Open, DisputeCommand::Block)
                    | (DisputeStatus::UnderReview, DisputeCommand::Block) => {
                        Some(DisputeStatus::PostingPending)
                    }
                    (DisputeStatus::PostingPending, DisputeCommand::RetryPost) => {
                        Some(DisputeStatus::Resolved)
                    }
                    _ => None,
                };
                match (expected, next_dispute_status(from, cmd)) {
                    (Some(want), Ok(got)) => {
                        assert_eq!(got, want);
                        allowed_count += 1;
                    }
                    (None, Err(StateError::InvalidDisputeTransition { from: ef, cmd: ec })) => {
                        assert_eq!(ef, from);
                        assert_eq!(ec, cmd);
                    }
                    (want, got) => panic!("{from} --{cmd}--> got {got:?}, want {want:?}"),
                }
            }
        }
        assert_eq!(allowed_count, 8);
        assert!(
            next_dispute_status(DisputeStatus::PostingPending, DisputeCommand::Withdraw).is_err()
        );
    }
}
