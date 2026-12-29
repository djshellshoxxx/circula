//! Portable, `#![no_std]` core primitives and deterministic mutual-credit ledger
//! kernel for the Circula protocol (CPS-001 through CPS-004).
//!
//! All financial and capacity calculations use exact signed integer arithmetic
//! with zero floating-point operations.

#![no_std]
#![forbid(unsafe_code)]
#![warn(missing_docs)]

extern crate alloc;
#[cfg(feature = "std")]
extern crate std;

pub mod capacity;
pub mod dispute;
pub mod dual_control;
pub mod export;
pub mod ledger;
pub mod money;
pub mod network_access;
pub mod snapshot;
pub mod state;
pub mod version;

pub use capacity::{
    available_capacity, check_capacity, check_posting_capacity, effective_limit,
    evaluate_capacity_profile, projected_available_after_reservations, reserved_outgoing_sql,
    CapacityError, CapacityProfileInput, CapacityProfileOutput, PostingOutcome, ProposalDirection,
    ReservationRow,
};
pub use ledger::{
    AcceptTransferRequest, AcceptanceGuards, Account, Entry, ExitTransferRequest, LedgerConfig,
    LedgerError, LedgerFinding, LedgerKernel, LedgerVerificationReport, PostingCreditCheck,
    ProposalGuards, ProposeTransferRequest, ReverseTransferRequest, Transaction,
    DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER, DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR,
};
pub use money::{
    add_bounded, add_checked, format_amount, parse_amount, sum_saturating, MoneyError, MAX_BALANCE,
    MAX_DECIMALS, MAX_POLICY_AMOUNT,
};
pub use snapshot::{
    verify_snapshot, AccountRow, CreditCheckRow, CreditCoverage, CreditEvidence, CreditProblem,
    CreditWitness, EntryRow, LedgerSnapshot, LimitOverride, PolicyRow, SnapshotError,
    SnapshotFinding, SnapshotReport, SnapshotTable, TransactionRow,
};
pub use state::{
    account_state_for, check_member_transition, next_dispute_status, next_tx_status, AccountState,
    DisputeCommand, DisputeOutcome, DisputeStatus, MemberStatus, StateError, TxCommand, TxKind,
    TxStatus,
};
pub use version::{
    negotiate, negotiate_version, Capabilities, NegotiatedSession, ProtocolVersion, VersionError,
    CURRENT_PROTOCOL_VERSION,
};
