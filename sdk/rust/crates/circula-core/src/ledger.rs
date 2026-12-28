//! CPS-002 portable, deterministic, in-memory mutual-credit ledger kernel.
//!
//! Enforces Circula's core ledger invariants without requiring external storage or a clock:
//! - **LED-1**: every posted transaction has two equal and opposite entries summing to zero,
//!   and network-wide balance and entry totals sum to zero (verified in exact `i128`).
//! - **LED-2**: ledger entries are append-only; reversals create new compensating entries
//!   and never mutate original entries.
//! - **LED-3**: cached account balances always equal the sum of their ledger entries.
//! - **LED-4**: both posting legs are atomic; identical retries with the same idempotency key
//!   replay the original result, while payload mismatches fail with [`LedgerError::IdempotencyKeyReused`].
//! - **LED-5**: non-system debits cannot worsen an account below `-effective_limit`; over-limit
//!   accounts may still receive incoming credits to recover; system accounts are exempt from
//!   credit limits but still subject to `±MAX_BALANCE`.

use alloc::collections::BTreeMap;
use alloc::format;
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use core::fmt;

use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

use crate::capacity::{check_posting_capacity, effective_limit, CapacityError};
use crate::money::{MAX_BALANCE, MAX_DECIMALS, MAX_POLICY_AMOUNT};
use crate::state::{next_tx_status, AccountState, StateError, TxCommand, TxKind, TxStatus};

const MAX_IDEMPOTENCY_KEY_LEN: usize = 255;
const MAX_TEXT_LEN: usize = 500;

/// Default cap on one member's live proposals (CPS-002 §5.3 item 2).
pub const DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER: u32 = 200;
/// Default cap on live payment requests from one member to one payer (CPS-002 §5.3 item 3).
pub const DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR: u32 = 5;

/// Network-level configuration for a [`LedgerKernel`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub struct LedgerConfig {
    /// Default credit limit magnitude for non-system member accounts (must be `0..=MAX_POLICY_AMOUNT`).
    pub default_credit_limit: i64,
    /// Decimal precision for currency minor units (`0..=MAX_DECIMALS`).
    pub decimals: u8,
    /// Optional per-transaction maximum amount (when `Some(m)`, must satisfy `1 <= m <= MAX_POLICY_AMOUNT`).
    pub max_tx_amount: Option<i64>,
}

impl LedgerConfig {
    /// Validates configuration bounds.
    pub fn validate(&self) -> Result<(), LedgerError> {
        if self.decimals > MAX_DECIMALS {
            return Err(LedgerError::Validation("decimals out of range"));
        }
        if self.default_credit_limit < 0 || self.default_credit_limit > MAX_POLICY_AMOUNT {
            return Err(LedgerError::Validation("default_credit_limit out of range"));
        }
        if let Some(max_tx) = self.max_tx_amount {
            if max_tx <= 0 || max_tx > MAX_POLICY_AMOUNT {
                return Err(LedgerError::Validation("max_tx_amount out of range"));
            }
        }
        Ok(())
    }
}

/// Ledger account belonging to a member or to the network system account.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Account {
    /// Unique account identifier within this ledger.
    pub id: String,
    /// `true` for the network system account (exempt from credit limit, not from `±MAX_BALANCE`).
    pub is_system: bool,
    /// Operational state (`Active`, `Frozen`, or `Closed`).
    pub state: AccountState,
    /// Cached account balance in integer minor units (LED-3: equals sum of entries).
    pub balance: i64,
    /// Optional per-account credit limit override magnitude.
    pub limit_override: Option<i64>,
    /// Optional exclusive expiry tick for `limit_override`.
    pub limit_override_expires_at: Option<i64>,
}

impl Account {
    /// Returns the effective credit limit magnitude in force at `now`.
    pub fn effective_limit(&self, default_limit: i64, now: i64) -> i64 {
        effective_limit(
            default_limit,
            self.limit_override,
            self.limit_override_expires_at,
            now,
        )
    }
}

/// Immutable, append-only ledger entry line (LED-2).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Entry {
    /// Monotonically increasing entry identifier.
    pub id: u64,
    /// Transaction identifier that created this entry.
    pub tx_id: String,
    /// Account debited (`amount < 0`) or credited (`amount > 0`).
    pub account_id: String,
    /// Signed integer minor-unit change.
    pub amount: i64,
    /// Monotonic ledger posting sequence number shared by both legs of the transaction.
    pub ledger_seq: u64,
    /// Timestamp tick at which the entry was posted.
    pub posted_at: i64,
}

/// Immutable historical debit witness (CPS-002 §9.1, LED-5).
/// A kernel has one network and one immutable policy, so both are implicit.
/// Every debit is witnessed at posting. This kernel does not import legacy rows.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PostingCreditCheck {
    /// Debit entry being checked.
    pub entry_id: u64,
    /// Posting tick.
    pub checked_at: i64,
    /// Cached balance just before the debit.
    pub balance_before: i64,
    /// Whether the debtor was exempt from the credit limit.
    pub is_system: bool,
    /// Per-account override at posting.
    pub limit_override: Option<i64>,
    /// Exclusive expiry of the override at posting.
    pub limit_override_expires_at: Option<i64>,
    /// Credit limit actually checked.
    pub effective_limit: i64,
}

impl PostingCreditCheck {
    fn valid_for(&self, e: &Entry, account: &Account, before: i128, default_limit: i64) -> bool {
        let limit = effective_limit(
            default_limit,
            self.limit_override,
            self.limit_override_expires_at,
            e.posted_at,
        );
        self.entry_id == e.id
            && self.checked_at == e.posted_at
            && self.is_system == account.is_system
            && i128::from(self.balance_before) == before
            && self
                .limit_override
                .map_or(true, |v| (0..=MAX_POLICY_AMOUNT).contains(&v))
            && self.effective_limit == limit
            && (self.is_system || before + i128::from(e.amount) >= -i128::from(limit))
    }
}

/// Mutual-credit ledger transaction record.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Transaction {
    /// Deterministic transaction identifier.
    pub id: String,
    /// Transaction kind (`Trade`, `Reversal`, `Adjustment`, or `Grant`).
    pub kind: TxKind,
    /// Current lifecycle status.
    pub status: TxStatus,
    /// Account debited when posted.
    pub payer_account_id: String,
    /// Account credited when posted.
    pub payee_account_id: String,
    /// Positive transfer amount in minor units.
    pub amount: i64,
    /// Account or actor identifier that proposed or created the transaction.
    pub created_by: String,
    /// Counterparty account identifier that accepted the proposal (for trades).
    pub accepted_by: Option<String>,
    /// Original transaction identifier when `kind == TxKind::Reversal`.
    pub original_tx_id: Option<String>,
    /// Cumulative amount reversed by completed reversal child transactions.
    pub reversed_total: i64,
    /// Proposal or creation timestamp tick.
    pub proposed_at: i64,
    /// Optional proposal expiry tick.
    pub expires_at: Option<i64>,
    /// Posting completion timestamp tick.
    pub completed_at: Option<i64>,
    /// Monotonic ledger sequence assigned on atomic posting.
    pub ledger_seq: Option<u64>,
    /// Optional note or reversal reason.
    pub reason: Option<String>,
}

/// Request to propose a trade transfer (nothing posts until accepted).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ProposeTransferRequest {
    /// Account identifier of the proposing party (must be either payer or payee).
    pub proposer_account_id: String,
    /// Account that will be debited on acceptance.
    pub payer_account_id: String,
    /// Account that will be credited on acceptance.
    pub payee_account_id: String,
    /// Positive transfer amount in minor units.
    pub amount: i64,
    /// Caller-supplied idempotency key (LED-4).
    pub idempotency_key: String,
    /// Current evaluation timestamp tick.
    pub now: i64,
    /// Optional expiry tick strictly greater than `now`.
    pub expires_at: Option<i64>,
    /// Optional trade note.
    pub note: Option<String>,
}

/// Live authorization facts and caps for a new proposal (CPS-002 §5.3), supplied
/// by the trusted adapter in its serialized write unit. Never deserialize these
/// from the caller's command.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ProposalGuards {
    /// A consistency failure has frozen network writes.
    pub network_frozen: bool,
    /// The actor has write scope and active membership.
    pub actor_authorized: bool,
    /// The actor has accepted the current network terms.
    pub terms_accepted: bool,
    /// The network currently permits new trades.
    pub trading_enabled: bool,
    /// The other party has active membership.
    pub counterparty_active: bool,
    /// Current policy blocks the flagged payer from committing a payment.
    pub payer_blocked: bool,
    /// Cap on live proposals created by the proposer. Zero disables it. See
    /// [`DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER`].
    pub max_open_proposals_per_member: u32,
    /// Cap on live requests from the proposer to this payer. Zero disables it.
    /// See [`DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR`].
    pub max_open_requests_per_pair: u32,
}

/// Live authorization facts supplied by the trusted adapter in its serialized
/// write unit. Never deserialize these from the caller's command.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct AcceptanceGuards {
    /// A consistency failure has frozen network writes.
    pub network_frozen: bool,
    /// The actor has write scope and active membership.
    pub actor_authorized: bool,
    /// The actor has accepted the current network terms.
    pub terms_accepted: bool,
    /// The network currently permits new trades.
    pub trading_enabled: bool,
    /// The other party still has active membership.
    pub counterparty_active: bool,
    /// Current policy blocks the flagged payer from committing a payment.
    pub payer_blocked: bool,
}

/// Request to accept a proposed trade and atomically post both ledger legs.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AcceptTransferRequest {
    /// Identifier of the proposed trade to accept.
    pub tx_id: String,
    /// Account identifier of the accepting counterparty (must not be the proposer).
    pub actor_account_id: String,
    /// Caller-supplied idempotency key (LED-4).
    pub idempotency_key: String,
    /// Current evaluation timestamp tick.
    pub now: i64,
}

/// Request to decline a proposal, or to withdraw it as its proposer.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ExitTransferRequest {
    /// Identifier of the proposed trade to close.
    pub tx_id: String,
    /// Account identifier of the acting party.
    pub actor_account_id: String,
    /// Caller-supplied idempotency key (LED-4).
    pub idempotency_key: String,
    /// Current evaluation timestamp tick.
    pub now: i64,
}

/// Request to post a full or partial compensating reversal against a completed transaction.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ReverseTransferRequest {
    /// Identifier of the original completed non-reversal transaction.
    pub original_tx_id: String,
    /// Explicit positive reversal amount, or `None` to reverse the full remaining reversible amount.
    pub amount: Option<i64>,
    /// Mandatory non-empty human-readable reason for the reversal.
    pub reason: String,
    /// Identifier of the actor authorizing the reversal.
    pub actor_id: String,
    /// Caller-supplied idempotency key (LED-4).
    pub idempotency_key: String,
    /// Current evaluation timestamp tick.
    pub now: i64,
}

/// Specific ledger integrity violation reported by [`LedgerKernel::verify_ledger`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub enum LedgerFinding {
    /// Cached balance disagrees with exact sum of entries for an account (LED-3).
    BalanceMismatch {
        /// Account identifier.
        account_id: String,
        /// Cached balance stored on the account.
        cached: i64,
        /// Exact `i128` sum of all entries referencing this account.
        summed: i128,
    },
    /// Cached balance lies outside `[-MAX_BALANCE, MAX_BALANCE]`.
    BalanceOutOfBounds {
        /// Account identifier.
        account_id: String,
        /// Out-of-bounds cached balance.
        balance: i64,
    },
    /// Entry references an account or transaction that does not exist.
    OrphanEntry {
        /// Entry identifier.
        entry_id: u64,
        /// Referenced transaction identifier.
        tx_id: String,
        /// Referenced account identifier.
        account_id: String,
    },
    /// Missing, unexpected or inconsistent historical debit witness (LED-5).
    InvalidCreditCheck {
        /// Affected entry identifier.
        entry_id: u64,
    },
    /// Posting order or ledger high-water mark is inconsistent.
    InvalidPostingSequence,
    /// Reversal has no valid earlier original with opposite parties.
    InvalidReversal {
        /// Identifier of the invalid reversal.
        tx_id: String,
    },
    /// Posted legs fail conservation or disagree with transaction terms (LED-1).
    TransactionEntriesInvalid {
        /// Transaction identifier.
        tx_id: String,
        /// Transaction status.
        status: TxStatus,
        /// Number of entries found.
        entry_count: usize,
        /// Exact sum of entry amounts found.
        entry_sum: i128,
    },
    /// Unposted transaction unexpectedly has entries attached.
    UnpostedTransactionHasEntries {
        /// Transaction identifier.
        tx_id: String,
        /// Transaction status.
        status: TxStatus,
        /// Number of entries found.
        entry_count: usize,
    },
    /// Network-wide sum of cached balances or ledger entries is non-zero (LED-1).
    NetworkNotZeroSum {
        /// Exact `i128` sum of all account balances.
        balance_sum: i128,
        /// Exact `i128` sum of all ledger entry amounts.
        entry_sum: i128,
    },
    /// Transaction `reversed_total` disagrees with sum of completed reversal children (DOM-020).
    ReversalMismatch {
        /// Original transaction identifier.
        tx_id: String,
        /// Stored `reversed_total` field.
        recorded_reversed_total: i64,
        /// Exact `i128` sum of completed reversal child amounts.
        summed_reversals: i128,
        /// Original transaction amount.
        original_amount: i64,
    },
}

/// Complete verification summary returned by [`LedgerKernel::verify_ledger`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct LedgerVerificationReport {
    /// `true` iff `findings` is empty.
    pub ok: bool,
    /// All invariant violations detected across the ledger snapshot.
    pub findings: Vec<LedgerFinding>,
    /// Current ledger posting sequence number.
    pub ledger_seq: u64,
    /// Exact `i128` sum of all account cached balances (must be `0`).
    pub account_balance_sum: i128,
    /// Exact `i128` sum of all entry amounts (must be `0`).
    pub entry_amount_sum: i128,
}

/// Point-in-time historical account balance snapshot (FR-054, DAT-050, CPS-002 §9.2).
///
/// Contains only historical posted balance data from one fixed ledger snapshot.
/// Callers MUST NOT project current credit limits, reservations, or availability
/// onto `as_of`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct BalanceAtTime {
    /// Reconstructed account balance from entries with `posted_at <= as_of`.
    pub balance: i64,
    /// Snapshot high-water [`LedgerKernel::ledger_seq`] at the time of the read,
    /// independent of `as_of` (`0` if the ledger has no postings yet).
    ///
    /// This is a snapshot boundary rather than a timestamp cursor or the latest
    /// included posting sequence; posting timestamps need not be monotonic with
    /// `ledger_seq`.
    pub ledger_seq: u64,
    /// Whether the account has at least one posted entry with `posted_at <= as_of`.
    pub has_postings: bool,
}

/// Errors returned by [`LedgerKernel`] operations.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LedgerError {
    /// Input validation failure.
    Validation(&'static str),
    /// An account with the given ID already exists.
    DuplicateAccount(String),
    /// Referenced account does not exist.
    AccountNotFound(String),
    /// Referenced account is not active (`Frozen` or `Closed`).
    AccountInactive(String),
    /// Referenced transaction does not exist.
    TransactionNotFound(String),
    /// Attempted transfer where payer and payee are the same account.
    SelfTransfer,
    /// Transfer amount exceeds `LedgerConfig::max_tx_amount`.
    AmountExceedsPolicy {
        /// Requested amount.
        amount: i64,
        /// Configured maximum.
        max_tx_amount: i64,
    },
    /// Actor is not authorized to perform this action (e.g., proposer attempting to accept own trade).
    Forbidden(&'static str),
    /// The actor has not accepted the current network terms.
    TermsRequired,
    /// Network writes are frozen after a consistency failure.
    NetworkFrozen,
    /// New postings are suspended.
    TradingSuspended,
    /// An open-proposal cap is reached (CPS-002 §5.3).
    RateLimited(&'static str),
    /// Required audit staging failed before commit.
    AuditFailed,
    /// Idempotency key was empty.
    IdempotencyKeyRequired,
    /// Idempotency key was previously used with a different request payload (LED-4).
    IdempotencyKeyReused,
    /// Transaction proposal expired before acceptance.
    ProposalExpired,
    /// Payer lacks sufficient credit capacity (LED-5).
    InsufficientCredit {
        /// Clamped non-negative available credit.
        available: i64,
    },
    /// Signed available credit does not fit in `i64` (CPS-002 §10.1).
    CreditProjectionOverflow,
    /// Payer or payee balance would exceed `±MAX_BALANCE` (A3-03).
    BalanceBoundExceeded,
    /// State machine refused the transition.
    InvalidState(StateError),
    /// Reversal requested on an invalid target (e.g., reversing a reversal).
    ReversalNotAllowed(&'static str),
    /// Requested reversal amount is `<= 0` or exceeds the remaining reversible amount.
    InvalidReversalAmount {
        /// Requested reversal amount.
        requested: i64,
        /// Remaining reversible amount on the original transaction.
        remaining: i64,
    },
}

impl LedgerError {
    /// Stable machine-readable Circula error code (CPS-017 §3.1).
    ///
    /// A failed audit stage has no domain code of its own. Go surfaces that
    /// fault as the opaque `internal-error` after rolling the unit back.
    pub const fn code(&self) -> &'static str {
        match self {
            Self::Validation(_)
            | Self::SelfTransfer
            | Self::BalanceBoundExceeded
            | Self::InvalidReversalAmount { .. } => "validation-failed",
            Self::DuplicateAccount(_) => "conflict",
            Self::AccountNotFound(_) | Self::TransactionNotFound(_) => "not-found",
            Self::AccountInactive(_) => "counterparty-not-active",
            Self::AmountExceedsPolicy { .. } => "amount-exceeds-policy",
            Self::Forbidden(_) => "forbidden",
            Self::TermsRequired => "terms-acceptance-required",
            Self::NetworkFrozen => "network-frozen",
            Self::RateLimited(_) => "rate-limited",
            Self::TradingSuspended | Self::ProposalExpired | Self::ReversalNotAllowed(_) => {
                "invalid-transaction-state"
            }
            Self::AuditFailed | Self::CreditProjectionOverflow => "internal-error",
            Self::IdempotencyKeyRequired => "idempotency-key-required",
            Self::IdempotencyKeyReused => "idempotency-key-reused",
            Self::InsufficientCredit { .. } => "insufficient-available-credit",
            Self::InvalidState(e) => e.code(),
        }
    }
}

impl From<StateError> for LedgerError {
    fn from(e: StateError) -> Self {
        Self::InvalidState(e)
    }
}

impl From<CapacityError> for LedgerError {
    fn from(e: CapacityError) -> Self {
        match e {
            CapacityError::NonPositiveAmount => {
                Self::Validation("amount must be greater than zero")
            }
            CapacityError::ArithmeticOverflow => Self::CreditProjectionOverflow,
            CapacityError::PayerBalanceBound | CapacityError::PayeeBalanceBound => {
                Self::BalanceBoundExceeded
            }
            CapacityError::InsufficientCredit { available } => {
                Self::InsufficientCredit { available }
            }
        }
    }
}

impl fmt::Display for LedgerError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Validation(msg) => write!(f, "validation failed: {msg}"),
            Self::DuplicateAccount(id) => write!(f, "account already exists: {id}"),
            Self::AccountNotFound(id) => write!(f, "account not found: {id}"),
            Self::AccountInactive(id) => write!(f, "account is not active: {id}"),
            Self::TransactionNotFound(id) => write!(f, "transaction not found: {id}"),
            Self::SelfTransfer => write!(f, "cannot transfer to the same account"),
            Self::AmountExceedsPolicy {
                amount,
                max_tx_amount,
            } => write!(f, "amount {amount} exceeds policy maximum {max_tx_amount}"),
            Self::Forbidden(msg) => write!(f, "forbidden: {msg}"),
            Self::TermsRequired => write!(f, "current terms must be accepted"),
            Self::NetworkFrozen => write!(f, "network frozen"),
            Self::TradingSuspended => write!(f, "trading suspended"),
            Self::RateLimited(msg) => write!(f, "rate limited: {msg}"),
            Self::AuditFailed => write!(f, "audit staging failed"),
            Self::IdempotencyKeyRequired => write!(f, "idempotency key required"),
            Self::IdempotencyKeyReused => {
                write!(f, "idempotency key reused with a different request")
            }
            Self::ProposalExpired => write!(f, "proposal expired"),
            Self::InsufficientCredit { available } => {
                write!(f, "insufficient available credit (available: {available})")
            }
            Self::CreditProjectionOverflow => write!(f, "invalid credit projection"),
            Self::BalanceBoundExceeded => write!(f, "balance would exceed ±MAX_BALANCE"),
            Self::InvalidState(e) => write!(f, "{e}"),
            Self::ReversalNotAllowed(msg) => write!(f, "reversal not allowed: {msg}"),
            Self::InvalidReversalAmount {
                requested,
                remaining,
            } => write!(
                f,
                "invalid reversal amount {requested} (remaining reversible: {remaining})"
            ),
        }
    }
}

impl core::error::Error for LedgerError {}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
struct IdemKey {
    op: &'static str,
    actor_id: String,
    key: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct IdemRecord {
    created_at: i64,
    fingerprint: [u8; 32],
    result_tx_id: String,
}

/// Deterministic, portable in-memory mutual-credit ledger engine (CPS-002).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LedgerKernel {
    config: LedgerConfig,
    accounts: BTreeMap<String, Account>,
    transactions: BTreeMap<String, Transaction>,
    entries: Vec<Entry>,
    credit_checks: Vec<PostingCreditCheck>,
    idempotency_ttl: Option<i64>,
    idempotency: BTreeMap<IdemKey, IdemRecord>,
    ledger_seq: u64,
    next_tx_num: u64,
    next_entry_id: u64,
}

impl LedgerKernel {
    /// Creates an empty [`LedgerKernel`] after validating `config`.
    pub fn new(config: LedgerConfig) -> Result<Self, LedgerError> {
        config.validate()?;
        Ok(Self {
            config,
            accounts: BTreeMap::new(),
            transactions: BTreeMap::new(),
            entries: Vec::new(),
            credit_checks: Vec::new(),
            idempotency_ttl: None,
            idempotency: BTreeMap::new(),
            ledger_seq: 0,
            next_tx_num: 0,
            next_entry_id: 0,
        })
    }

    /// Creates a kernel with a finite service replay window in caller clock ticks.
    /// For CPS-002 §7.1 millisecond clocks pass 604_800_000 (seven days).
    /// The clock must be trusted and nondecreasing. The original constructor
    /// retains records indefinitely for callers with no time unit.
    pub fn with_idempotency_ttl(config: LedgerConfig, ttl: i64) -> Result<Self, LedgerError> {
        if ttl <= 0 {
            return Err(LedgerError::Validation("idempotency TTL must be positive"));
        }
        let mut kernel = Self::new(config)?;
        kernel.idempotency_ttl = Some(ttl);
        Ok(kernel)
    }

    /// Purges expired replay records. Expiry is also enforced lazily on lookup.
    pub fn purge_expired_keys(&mut self, now: i64) {
        if let Some(ttl) = self.idempotency_ttl {
            self.idempotency
                .retain(|_, rec| now.saturating_sub(rec.created_at) < ttl);
        }
    }

    /// Returns the kernel's network configuration.
    pub const fn config(&self) -> LedgerConfig {
        self.config
    }

    /// Returns the latest monotonic ledger posting sequence number.
    pub const fn ledger_seq(&self) -> u64 {
        self.ledger_seq
    }

    /// Creates a new zero-balance account in the ledger.
    pub fn create_account(
        &mut self,
        id: impl Into<String>,
        is_system: bool,
        state: AccountState,
    ) -> Result<&Account, LedgerError> {
        let id = id.into();
        if id.is_empty() {
            return Err(LedgerError::Validation("account id is required"));
        }
        if self.accounts.contains_key(&id) {
            return Err(LedgerError::DuplicateAccount(id));
        }
        if is_system && self.accounts.values().any(|acc| acc.is_system) {
            return Err(LedgerError::Validation("system account already exists"));
        }
        let account = Account {
            id: id.clone(),
            is_system,
            state,
            balance: 0,
            limit_override: None,
            limit_override_expires_at: None,
        };
        self.accounts.insert(id.clone(), account);
        Ok(&self.accounts[&id])
    }

    /// Updates an account's operational state (`Active`, `Frozen`, or `Closed`).
    pub fn set_account_state(
        &mut self,
        account_id: &str,
        state: AccountState,
    ) -> Result<(), LedgerError> {
        let acc = self
            .accounts
            .get_mut(account_id)
            .ok_or_else(|| LedgerError::AccountNotFound(account_id.to_string()))?;
        acc.state = state;
        Ok(())
    }

    /// Sets or clears a per-account credit limit override and optional expiry tick.
    pub fn set_limit_override(
        &mut self,
        account_id: &str,
        limit_override: Option<i64>,
        expires_at: Option<i64>,
    ) -> Result<(), LedgerError> {
        if limit_override.is_none() && expires_at.is_some() {
            return Err(LedgerError::Validation("expiry requires a limit override"));
        }
        if let Some(lim) = limit_override {
            if !(0..=MAX_POLICY_AMOUNT).contains(&lim) {
                return Err(LedgerError::Validation("limit_override out of range"));
            }
        }
        let acc = self
            .accounts
            .get_mut(account_id)
            .ok_or_else(|| LedgerError::AccountNotFound(account_id.to_string()))?;
        acc.limit_override = limit_override;
        acc.limit_override_expires_at = expires_at;
        Ok(())
    }

    /// Looks up an account by ID.
    pub fn account(&self, id: &str) -> Option<&Account> {
        self.accounts.get(id)
    }

    /// Iterates over all accounts in deterministic ID order.
    pub fn accounts(&self) -> impl Iterator<Item = &Account> {
        self.accounts.values()
    }

    /// Looks up a transaction by ID.
    pub fn transaction(&self, id: &str) -> Option<&Transaction> {
        self.transactions.get(id)
    }

    /// Iterates over all transactions in deterministic ID order.
    pub fn transactions(&self) -> impl Iterator<Item = &Transaction> {
        self.transactions.values()
    }

    /// Returns the append-only ledger entry slice.
    pub fn entries(&self) -> &[Entry] {
        &self.entries
    }

    /// Immutable debit witnesses in posting order.
    pub fn credit_checks(&self) -> &[PostingCreditCheck] {
        &self.credit_checks
    }

    /// CPS-002 §9.2 balance through an inclusive posting sequence.
    /// Non-positive sequence numbers select all postings.
    pub fn balance_at(&self, account_id: &str, seq: i64) -> Result<i64, LedgerError> {
        if !self.accounts.contains_key(account_id) {
            return Err(LedgerError::AccountNotFound(account_id.to_string()));
        }
        let sum: i128 = self
            .entries
            .iter()
            .take_while(|e| seq <= 0 || e.ledger_seq <= seq as u64)
            .filter(|e| e.account_id == account_id)
            .map(|e| i128::from(e.amount))
            .sum();
        sum.try_into()
            .map_err(|_| LedgerError::BalanceBoundExceeded)
    }

    /// Point-in-time historical account balance at inclusive timestamp `as_of`
    /// (FR-054, DAT-050, CPS-002 §9.2, matching Go `Service.HistoricalBalance`).
    ///
    /// Sums entries for `account_id` with `posted_at <= as_of` without assuming
    /// `ledger_seq` monotonicity with respect to `posted_at`, and reports the
    /// snapshot high-water `self.ledger_seq` independent of `as_of`. Pending
    /// proposals have no entries and never contribute; reversals and adjustments
    /// take effect only at or after their own `posted_at`.
    ///
    /// Because the pure kernel has no wall clock or RFC 3339 parser, API and HTML
    /// adapters MUST validate and normalize `as_of` before calling this method:
    /// enforce millisecond precision (no sub-millisecond fractional digits),
    /// explicit UTC / numeric offset normalization, and `as_of <= now` (rejecting
    /// future instants per API-083 / CPS-002 §9.2).
    pub fn balance_at_time(
        &self,
        account_id: &str,
        as_of: i64,
    ) -> Result<BalanceAtTime, LedgerError> {
        if !self.accounts.contains_key(account_id) {
            return Err(LedgerError::AccountNotFound(account_id.to_string()));
        }
        let mut sum: i128 = 0;
        let mut has_postings = false;
        for e in &self.entries {
            if e.account_id == account_id && e.posted_at <= as_of {
                sum += i128::from(e.amount);
                has_postings = true;
            }
        }
        let balance = i64::try_from(sum).map_err(|_| LedgerError::BalanceBoundExceeded)?;
        Ok(BalanceAtTime {
            balance,
            ledger_seq: self.ledger_seq,
            has_postings,
        })
    }

    /// Exact `i128` sum of active outgoing reservations for `account_id` at `now`.
    fn reserved_outgoing_i128(&self, account_id: &str, now: i64) -> i128 {
        let mut total: i128 = 0;
        for tx in self.transactions.values() {
            if tx.kind == TxKind::Trade
                && tx.status == TxStatus::Proposed
                && tx.payer_account_id == account_id
                && tx.created_by == account_id
                && !is_expired(tx.expires_at, now)
            {
                total += i128::from(tx.amount);
            }
        }
        total
    }

    /// Computes total active outgoing reservations for `account_id` at `now` (CPS-004).
    ///
    /// Includes only open `Proposed` `Trade` transactions where the payer proposed the trade
    /// (`created_by == payer_account_id`) and the proposal has not expired (`expires_at > now`
    /// or no expiry set). Unsolicited incoming requests by a payee reserve nothing.
    /// For stored SQL rows with nullable expiries use [`crate::reserved_outgoing_sql`]
    /// instead. The kernel models an absent expiry as a perpetual proposal.
    pub fn reserved_outgoing(&self, account_id: &str, now: i64) -> i64 {
        self.reserved_outgoing_i128(account_id, now)
            .clamp(i128::from(i64::MIN), i128::from(i64::MAX)) as i64
    }

    /// Computes total live pending incoming trade proposals for `account_id` at `now`
    /// (CPS-002 §5.2, matching Go `PendingIncoming`).
    ///
    /// Sums all live non-expired `Proposed` `Trade` transactions where
    /// `payee_account_id == account_id` (`expires_at > now` or `expires_at: None`).
    /// Displayed separately; MUST NOT increase [`Self::available_balance`].
    ///
    /// As with [`Self::reserved_outgoing`], the kernel models `expires_at: None` as a
    /// perpetual proposal, whereas Go SQL `PendingIncoming` (`internal/store/sqlite_account.go`)
    /// filters with `expires_at > ?` and therefore excludes rows with SQL `NULL` expiry
    /// (mirroring [`crate::reserved_outgoing_sql`]).
    pub fn pending_incoming(&self, account_id: &str, now: i64) -> i64 {
        let mut total: i128 = 0;
        for tx in self.transactions.values() {
            if tx.kind == TxKind::Trade
                && tx.status == TxStatus::Proposed
                && tx.payee_account_id == account_id
                && !is_expired(tx.expires_at, now)
            {
                total += i128::from(tx.amount);
            }
        }
        total.clamp(i128::from(i64::MIN), i128::from(i64::MAX)) as i64
    }

    /// Counts every live proposal created by `proposer_id` at `now`.
    fn open_proposal_count(&self, proposer_id: &str, now: i64) -> u64 {
        self.transactions
            .values()
            .filter(|tx| {
                tx.kind == TxKind::Trade
                    && tx.status == TxStatus::Proposed
                    && tx.created_by == proposer_id
                    && !is_expired(tx.expires_at, now)
            })
            .count() as u64
    }

    /// Counts and sums live requests from `proposer_id` targeting `payer_id` at `now`.
    fn open_requests(&self, proposer_id: &str, payer_id: &str, now: i64) -> (u64, i128) {
        let mut count = 0;
        let mut total: i128 = 0;
        for tx in self.transactions.values() {
            if tx.kind == TxKind::Trade
                && tx.status == TxStatus::Proposed
                && tx.payer_account_id == payer_id
                && tx.payee_account_id == proposer_id
                && tx.created_by == proposer_id
                && !is_expired(tx.expires_at, now)
            {
                count += 1;
                total += i128::from(tx.amount);
            }
        }
        (count, total)
    }

    /// Returns signed available credit (`balance + effective_limit - reserved_outgoing`) at `now`.
    pub fn available_balance(&self, account_id: &str, now: i64) -> Result<i64, LedgerError> {
        let acc = self
            .accounts
            .get(account_id)
            .ok_or_else(|| LedgerError::AccountNotFound(account_id.to_string()))?;
        let limit = acc.effective_limit(self.config.default_credit_limit, now);
        let reserved = self.reserved_outgoing_i128(account_id, now);
        let exact = i128::from(acc.balance) + i128::from(limit) - reserved;
        i64::try_from(exact).map_err(|_| LedgerError::CreditProjectionOverflow)
    }

    /// Proposes a new mutual-credit trade transfer without posting entries.
    ///
    /// - Enforces idempotency replay and payload-mismatch conflict detection (LED-4).
    /// - Rejects self-transfers, non-positive amounts, inactive accounts, and insufficient
    ///   payer available capacity (accounting for active outgoing reservations and open requests).
    ///
    /// This low-level method assumes external authorization and applies no
    /// open-proposal caps. Use [`Self::propose_transfer_guarded`] to enforce both.
    pub fn propose_transfer(
        &mut self,
        req: ProposeTransferRequest,
    ) -> Result<Transaction, LedgerError> {
        self.propose_transfer_guarded(
            req,
            ProposalGuards {
                network_frozen: false,
                actor_authorized: true,
                terms_accepted: true,
                trading_enabled: true,
                counterparty_active: true,
                payer_blocked: false,
                max_open_proposals_per_member: 0,
                max_open_requests_per_pair: 0,
            },
        )
    }

    /// Proposes a trade behind the CPS-002 §5.3 gates.
    ///
    /// Write access is rechecked before replay. The trading, counterparty and
    /// payer guards and the caps apply only to a fresh command. A refusal
    /// changes nothing and leaves the idempotency key free.
    pub fn propose_transfer_guarded(
        &mut self,
        req: ProposeTransferRequest,
        guards: ProposalGuards,
    ) -> Result<Transaction, LedgerError> {
        if guards.network_frozen {
            return Err(LedgerError::NetworkFrozen);
        }
        if !guards.actor_authorized {
            return Err(LedgerError::Forbidden("actor is not authorized to trade"));
        }
        if !guards.terms_accepted {
            return Err(LedgerError::TermsRequired);
        }
        validate_idempotency_key(&req.idempotency_key)?;
        let fp = fingerprint_propose(&req);
        let idem_key = IdemKey {
            op: "tx.propose",
            actor_id: req.proposer_account_id.clone(),
            key: req.idempotency_key.clone(),
        };
        if let Some(replayed) = self.check_idempotency(&idem_key, fp, req.now)? {
            return Ok(replayed);
        }

        if !guards.trading_enabled {
            return Err(LedgerError::TradingSuspended);
        }
        if req.amount <= 0 {
            return Err(LedgerError::Validation("amount must be greater than zero"));
        }
        if let Some(max_tx) = self.config.max_tx_amount {
            if req.amount > max_tx {
                return Err(LedgerError::AmountExceedsPolicy {
                    amount: req.amount,
                    max_tx_amount: max_tx,
                });
            }
        }
        if let Some(note) = &req.note {
            if note.chars().count() > MAX_TEXT_LEN {
                return Err(LedgerError::Validation("note exceeds maximum length"));
            }
        }
        if req.payer_account_id == req.payee_account_id {
            return Err(LedgerError::SelfTransfer);
        }
        if req.proposer_account_id != req.payer_account_id
            && req.proposer_account_id != req.payee_account_id
        {
            return Err(LedgerError::Forbidden(
                "proposer must be either payer or payee",
            ));
        }
        if let Some(exp) = req.expires_at {
            if req.now >= exp {
                return Err(LedgerError::Validation("expires_at must be after now"));
            }
        }

        let payer = self
            .accounts
            .get(&req.payer_account_id)
            .ok_or_else(|| LedgerError::AccountNotFound(req.payer_account_id.clone()))?;
        if payer.state != AccountState::Active {
            return Err(LedgerError::AccountInactive(payer.id.clone()));
        }
        let payee = self
            .accounts
            .get(&req.payee_account_id)
            .ok_or_else(|| LedgerError::AccountNotFound(req.payee_account_id.clone()))?;
        if payee.state != AccountState::Active {
            return Err(LedgerError::AccountInactive(payee.id.clone()));
        }

        let is_request = req.proposer_account_id == req.payee_account_id;
        if !guards.counterparty_active {
            let counterparty = if is_request { payer } else { payee };
            return Err(LedgerError::AccountInactive(counterparty.id.clone()));
        }
        if guards.payer_blocked {
            return Err(LedgerError::Forbidden("payer is blocked from posting"));
        }
        let cap = guards.max_open_proposals_per_member;
        if cap > 0 && self.open_proposal_count(&req.proposer_account_id, req.now) >= u64::from(cap)
        {
            return Err(LedgerError::RateLimited("too many open proposals"));
        }
        let requested: i128 = if is_request {
            let (count, sum) = self.open_requests(&req.proposer_account_id, &payer.id, req.now);
            let cap = guards.max_open_requests_per_pair;
            if cap > 0 && count >= u64::from(cap) {
                return Err(LedgerError::RateLimited(
                    "too many open requests to this member",
                ));
            }
            sum
        } else {
            0
        };

        if !payer.is_system {
            let limit = payer.effective_limit(self.config.default_credit_limit, req.now);
            let reserved = self.reserved_outgoing_i128(&payer.id, req.now);
            let avail = i64::try_from(i128::from(payer.balance) + i128::from(limit) - reserved)
                .map_err(|_| LedgerError::CreditProjectionOverflow)?;
            // An overflowing exposure exceeds every representable availability.
            let need = i128::from(req.amount) + requested;
            if i128::from(avail) < need {
                return Err(LedgerError::InsufficientCredit {
                    available: avail.max(0),
                });
            }
        }

        self.next_tx_num += 1;
        let tx_id = format!("tx-{:06}", self.next_tx_num);
        let tx = Transaction {
            id: tx_id.clone(),
            kind: TxKind::Trade,
            status: TxStatus::Proposed,
            payer_account_id: req.payer_account_id,
            payee_account_id: req.payee_account_id,
            amount: req.amount,
            created_by: req.proposer_account_id,
            accepted_by: None,
            original_tx_id: None,
            reversed_total: 0,
            proposed_at: req.now,
            expires_at: req.expires_at,
            completed_at: None,
            ledger_seq: None,
            reason: req.note,
        };
        self.transactions.insert(tx_id.clone(), tx.clone());
        self.idempotency.insert(
            idem_key,
            IdemRecord {
                created_at: req.now,
                fingerprint: fp,
                result_tx_id: tx_id,
            },
        );
        Ok(tx)
    }

    /// Accepts a proposed trade and atomically posts both zero-sum ledger legs (LED-1..LED-5).
    ///
    /// On any failure (expired proposal, self-acceptance, inactive account, `±MAX_BALANCE` bound,
    /// or LED-5 credit limit), no entries are appended, no balances change, and no idempotency
    /// record is saved. This low-level method assumes external authorization and
    /// audit coupling. Use [`Self::accept_transfer_guarded`] to enforce live guards.
    pub fn accept_transfer(
        &mut self,
        req: AcceptTransferRequest,
    ) -> Result<Transaction, LedgerError> {
        self.accept_transfer_guarded(
            req,
            AcceptanceGuards {
                network_frozen: false,
                actor_authorized: true,
                terms_accepted: true,
                trading_enabled: true,
                counterparty_active: true,
                payer_blocked: false,
            },
            |_| Ok(()),
        )
    }

    /// Recheck write access before replay, and posting guards only on a fresh
    /// command. The callback receives the completed transaction once all checks
    /// pass, before any mutation. Its failure leaves the entire kernel unchanged.
    ///
    /// The adapter must stage the audit event in the same write unit as this
    /// kernel's changes and discard both on persistence failure. The callback
    /// must not independently commit external side effects.
    pub fn accept_transfer_guarded(
        &mut self,
        req: AcceptTransferRequest,
        guards: AcceptanceGuards,
        stage_audit: impl FnOnce(&Transaction) -> Result<(), LedgerError>,
    ) -> Result<Transaction, LedgerError> {
        if guards.network_frozen {
            return Err(LedgerError::NetworkFrozen);
        }
        if !guards.actor_authorized {
            return Err(LedgerError::Forbidden("actor is not authorized to trade"));
        }
        if !guards.terms_accepted {
            return Err(LedgerError::TermsRequired);
        }
        validate_idempotency_key(&req.idempotency_key)?;
        let fp = fingerprint_accept(&req);
        let idem_key = IdemKey {
            op: "tx.accept",
            actor_id: req.actor_account_id.clone(),
            key: req.idempotency_key.clone(),
        };
        if let Some(replayed) = self.check_idempotency(&idem_key, fp, req.now)? {
            return Ok(replayed);
        }

        let tx_snapshot = self
            .transactions
            .get(&req.tx_id)
            .ok_or_else(|| LedgerError::TransactionNotFound(req.tx_id.clone()))?
            .clone();

        if req.actor_account_id != tx_snapshot.payer_account_id
            && req.actor_account_id != tx_snapshot.payee_account_id
        {
            // Do not disclose the existence of non-party transactions.
            return Err(LedgerError::TransactionNotFound(req.tx_id));
        }
        if tx_snapshot.kind != TxKind::Trade {
            return Err(LedgerError::InvalidState(StateError::InvalidTxTransition {
                from: tx_snapshot.status,
                cmd: TxCommand::Accept,
            }));
        }
        if req.actor_account_id == tx_snapshot.created_by {
            return Err(LedgerError::Forbidden(
                "proposer cannot accept their own proposal",
            ));
        }
        let next_status = next_tx_status(tx_snapshot.status, TxCommand::Accept)?;
        if !guards.trading_enabled {
            return Err(LedgerError::TradingSuspended);
        }
        if is_expired(tx_snapshot.expires_at, req.now) {
            return Err(LedgerError::ProposalExpired);
        }

        // Go checks the payer before the payee. If the actor is the payer,
        // their blocker precedes the other party's inactive membership.
        if guards.payer_blocked
            && (guards.counterparty_active || req.actor_account_id == tx_snapshot.payer_account_id)
        {
            return Err(LedgerError::Forbidden("payer is blocked from posting"));
        }

        if !guards.counterparty_active {
            return Err(LedgerError::AccountInactive(tx_snapshot.created_by));
        }
        let (payer_bal, payer_limit, payer_is_system) = {
            let payer = self
                .accounts
                .get(&tx_snapshot.payer_account_id)
                .ok_or_else(|| {
                    LedgerError::AccountNotFound(tx_snapshot.payer_account_id.clone())
                })?;
            if payer.state != AccountState::Active {
                return Err(LedgerError::AccountInactive(payer.id.clone()));
            }
            (
                payer.balance,
                payer.effective_limit(self.config.default_credit_limit, req.now),
                payer.is_system,
            )
        };
        let payee_bal = {
            let payee = self
                .accounts
                .get(&tx_snapshot.payee_account_id)
                .ok_or_else(|| {
                    LedgerError::AccountNotFound(tx_snapshot.payee_account_id.clone())
                })?;
            if payee.state != AccountState::Active {
                return Err(LedgerError::AccountInactive(payee.id.clone()));
            }
            payee.balance
        };

        // Check payer bound -> payee bound -> non-system payer LED-5 credit limit before mutating.
        check_posting_capacity(
            payer_bal,
            payee_bal,
            payer_limit,
            tx_snapshot.amount,
            payer_is_system,
        )?;

        let mut updated = tx_snapshot;
        updated.status = next_status;
        updated.accepted_by = Some(req.actor_account_id);
        updated.completed_at = Some(req.now);
        updated.ledger_seq = Some(self.ledger_seq + 1);
        stage_audit(&updated)?;

        self.post_legs(
            &updated.id,
            &updated.payer_account_id,
            &updated.payee_account_id,
            updated.amount,
            req.now,
        );
        self.transactions.insert(req.tx_id, updated.clone());
        self.idempotency.insert(
            idem_key,
            IdemRecord {
                created_at: req.now,
                fingerprint: fp,
                result_tx_id: updated.id.clone(),
            },
        );
        Ok(updated)
    }

    /// Declines a proposed trade under an idempotency key (CPS-002 §7.1, `tx.decline`).
    ///
    /// A retry replays the declined trade. As with [`Self::accept_transfer`],
    /// authorization and audit coupling are external. The adapter must also refuse a
    /// frozen network and require an active or suspended member as the actor (Go
    /// reference `Service.exit`; suspended members may decline and withdraw, DOM-039).
    pub fn decline_transfer_keyed(
        &mut self,
        req: ExitTransferRequest,
    ) -> Result<Transaction, LedgerError> {
        self.exit_keyed("tx.decline", req, Self::decline_transfer)
    }

    /// Withdraws the actor's own proposal under an idempotency key (CPS-002 §7.1,
    /// `tx.cancel`).
    ///
    /// A retry replays the cancelled trade. As with [`Self::accept_transfer`],
    /// authorization and audit coupling are external. The adapter must also refuse a
    /// frozen network and require an active or suspended member as the actor (Go
    /// reference `Service.exit`; suspended members may decline and withdraw, DOM-039).
    /// Administrator cancellation and cancellation on departure (CPS-003 transition
    /// table) are specified but deferred: this kernel has no administrator role input.
    pub fn cancel_transfer_keyed(
        &mut self,
        req: ExitTransferRequest,
    ) -> Result<Transaction, LedgerError> {
        self.exit_keyed("tx.cancel", req, Self::cancel_transfer)
    }

    fn exit_keyed(
        &mut self,
        op: &'static str,
        req: ExitTransferRequest,
        exit: fn(&mut Self, &str, &str) -> Result<Transaction, LedgerError>,
    ) -> Result<Transaction, LedgerError> {
        validate_idempotency_key(&req.idempotency_key)?;
        let fp = fingerprint_exit(&req);
        let idem_key = IdemKey {
            op,
            actor_id: req.actor_account_id,
            key: req.idempotency_key,
        };
        if let Some(replayed) = self.check_idempotency(&idem_key, fp, req.now)? {
            return Ok(replayed);
        }
        let tx = exit(self, &req.tx_id, &idem_key.actor_id)?;
        self.idempotency.insert(
            idem_key,
            IdemRecord {
                created_at: req.now,
                fingerprint: fp,
                result_tx_id: req.tx_id,
            },
        );
        Ok(tx)
    }

    /// Declines a proposed trade without posting any ledger entries.
    ///
    /// Unkeyed helper: a retry after success fails with a state error. Use
    /// [`Self::decline_transfer_keyed`] for retryable commands.
    pub fn decline_transfer(
        &mut self,
        tx_id: &str,
        actor_account_id: &str,
    ) -> Result<Transaction, LedgerError> {
        let tx = self
            .transactions
            .get_mut(tx_id)
            .ok_or_else(|| LedgerError::TransactionNotFound(tx_id.to_string()))?;
        if actor_account_id != tx.payer_account_id && actor_account_id != tx.payee_account_id {
            // Do not disclose the existence of non-party transactions.
            return Err(LedgerError::TransactionNotFound(tx_id.to_string()));
        }
        if actor_account_id == tx.created_by {
            return Err(LedgerError::Forbidden(
                "proposer cannot decline their own proposal",
            ));
        }
        tx.status = next_tx_status(tx.status, TxCommand::Decline)?;
        Ok(tx.clone())
    }

    /// Cancels (withdraws) a proposed trade without posting any ledger entries.
    ///
    /// Unkeyed helper: a retry after success fails with a state error. Use
    /// [`Self::cancel_transfer_keyed`] for retryable commands.
    pub fn cancel_transfer(
        &mut self,
        tx_id: &str,
        actor_account_id: &str,
    ) -> Result<Transaction, LedgerError> {
        let tx = self
            .transactions
            .get_mut(tx_id)
            .ok_or_else(|| LedgerError::TransactionNotFound(tx_id.to_string()))?;
        if actor_account_id != tx.payer_account_id && actor_account_id != tx.payee_account_id {
            // Do not disclose the existence of non-party transactions.
            return Err(LedgerError::TransactionNotFound(tx_id.to_string()));
        }
        if actor_account_id != tx.created_by {
            return Err(LedgerError::Forbidden(
                "only the proposer may cancel this proposal",
            ));
        }
        tx.status = next_tx_status(tx.status, TxCommand::Cancel)?;
        Ok(tx.clone())
    }

    /// Marks an expired proposed trade as `Expired` once `now >= expires_at`.
    pub fn expire_transfer(&mut self, tx_id: &str, now: i64) -> Result<Transaction, LedgerError> {
        let tx = self
            .transactions
            .get_mut(tx_id)
            .ok_or_else(|| LedgerError::TransactionNotFound(tx_id.to_string()))?;
        if !is_expired(tx.expires_at, now) {
            return Err(LedgerError::Validation("proposal has not expired yet"));
        }
        tx.status = next_tx_status(tx.status, TxCommand::Expire)?;
        Ok(tx.clone())
    }

    /// Posts a direct administrative reversal, full or partial, against a completed
    /// non-reversal transaction (LED-2, DOM-019/020, DEC-052).
    ///
    /// - A disputed transaction is refused. It reverses only through dispute
    ///   resolution, which this kernel does not model.
    /// - An actor that is either party's account is refused (DOM-037). Adapters whose
    ///   administrators are not identified by account id must check this themselves,
    ///   along with the administrator role.
    /// - An administrator acting under break-glass is refused (CPS-002 §8, `A3-F02`).
    ///   The kernel has no administrator input, so this is an adapter duty.
    /// - Original transaction's ledger entries are NEVER modified.
    /// - The original payee is debited and the original payer is credited.
    /// - Cumulative reversal cannot exceed the original transaction amount.
    /// - LED-5 credit capacity and `±MAX_BALANCE` bounds are checked on the reversal legs
    ///   before any state is modified.
    pub fn reverse_transfer(
        &mut self,
        req: ReverseTransferRequest,
    ) -> Result<Transaction, LedgerError> {
        validate_idempotency_key(&req.idempotency_key)?;
        let fp = fingerprint_reverse(&req);
        let idem_key = IdemKey {
            op: "tx.reverse",
            actor_id: req.actor_id.clone(),
            key: req.idempotency_key.clone(),
        };
        if let Some(replayed) = self.check_idempotency(&idem_key, fp, req.now)? {
            return Ok(replayed);
        }

        let trimmed_reason = req.reason.trim();
        if trimmed_reason.is_empty() {
            return Err(LedgerError::Validation("reason is required"));
        }
        if trimmed_reason.chars().count() > MAX_TEXT_LEN {
            return Err(LedgerError::Validation("reason exceeds maximum length"));
        }

        let orig = self
            .transactions
            .get(&req.original_tx_id)
            .ok_or_else(|| LedgerError::TransactionNotFound(req.original_tx_id.clone()))?
            .clone();

        if req.actor_id == orig.payer_account_id || req.actor_id == orig.payee_account_id {
            return Err(LedgerError::Forbidden(
                "administrators cannot reverse their own transactions",
            ));
        }
        if orig.kind == TxKind::Reversal {
            return Err(LedgerError::ReversalNotAllowed(
                "a reversal cannot be reversed",
            ));
        }
        if orig.status != TxStatus::Completed {
            return Err(LedgerError::InvalidState(StateError::InvalidTxTransition {
                from: orig.status,
                cmd: TxCommand::ReverseFull,
            }));
        }

        let remaining = orig.amount - orig.reversed_total;
        let amount = req.amount.unwrap_or(remaining);
        if amount <= 0 || amount > remaining {
            return Err(LedgerError::InvalidReversalAmount {
                requested: amount,
                remaining,
            });
        }

        let new_reversed_total = orig.reversed_total + amount;
        let cmd = if new_reversed_total == orig.amount {
            TxCommand::ReverseFull
        } else {
            TxCommand::ReversePartial
        };
        let next_orig_status = next_tx_status(orig.status, cmd)?;

        // Reversal debits original payee and credits original payer.
        let (debited_bal, debited_limit, debited_is_system) = {
            let debited = self
                .accounts
                .get(&orig.payee_account_id)
                .ok_or_else(|| LedgerError::AccountNotFound(orig.payee_account_id.clone()))?;
            (
                debited.balance,
                debited.effective_limit(self.config.default_credit_limit, req.now),
                debited.is_system,
            )
        };
        let credited_bal = self
            .accounts
            .get(&orig.payer_account_id)
            .ok_or_else(|| LedgerError::AccountNotFound(orig.payer_account_id.clone()))?
            .balance;

        check_posting_capacity(
            debited_bal,
            credited_bal,
            debited_limit,
            amount,
            debited_is_system,
        )?;

        // All checks passed: allocate reversal transaction and atomically post compensating legs.
        self.next_tx_num += 1;
        let rev_id = format!("tx-{:06}", self.next_tx_num);
        let seq = self.post_legs(
            &rev_id,
            &orig.payee_account_id,
            &orig.payer_account_id,
            amount,
            req.now,
        );

        let rev_tx = Transaction {
            id: rev_id.clone(),
            kind: TxKind::Reversal,
            status: TxStatus::Completed,
            payer_account_id: orig.payee_account_id,
            payee_account_id: orig.payer_account_id,
            amount,
            created_by: req.actor_id,
            accepted_by: None,
            original_tx_id: Some(orig.id.clone()),
            reversed_total: 0,
            proposed_at: req.now,
            expires_at: None,
            completed_at: Some(req.now),
            ledger_seq: Some(seq),
            reason: Some(req.reason),
        };
        self.transactions.insert(rev_id.clone(), rev_tx.clone());

        let orig_mut = self
            .transactions
            .get_mut(&orig.id)
            .expect("validated original transaction must exist");
        orig_mut.reversed_total = new_reversed_total;
        orig_mut.status = next_orig_status;

        self.idempotency.insert(
            idem_key,
            IdemRecord {
                created_at: req.now,
                fingerprint: fp,
                result_tx_id: rev_id,
            },
        );
        Ok(rev_tx)
    }

    /// Verifies ledger accounting invariants read-only across this kernel.
    /// Adapters must separately verify the audit chain (LED-6).
    ///
    /// Checks:
    /// 1. Every account's cached balance equals the exact `i128` sum of its entries (LED-3)
    ///    and stays within `[-MAX_BALANCE, MAX_BALANCE]`.
    /// 2. No entry references an unknown account or unknown transaction.
    /// 3. Every posted transaction has exactly 2 entries summing to 0; every unposted
    ///    transaction has 0 entries (LED-1, DAT-007).
    /// 4. Network-wide sum of cached account balances and sum of all entry amounts are both
    ///    exactly 0 using `i128` accumulation (LED-1, DAT-009).
    /// 5. Every non-reversal transaction's `reversed_total` equals the exact sum of completed
    ///    reversal children and never exceeds the original transaction amount (DOM-020).
    /// 6. Debit witnesses, replayed against historical balances and overrides (LED-5).
    /// 7. Each posting matches the authorized legs, sequence, timestamp and reversal link.
    pub fn verify_ledger(&self) -> LedgerVerificationReport {
        let mut findings = Vec::new();
        let mut account_entry_sums: BTreeMap<&str, i128> = BTreeMap::new();
        let mut tx_entry_stats: BTreeMap<&str, (usize, i128)> = BTreeMap::new();
        let mut entry_amount_sum: i128 = 0;

        let mut checks = self.credit_checks.iter();
        let mut sequence_ok = self.ledger_seq.checked_mul(2) == Some(self.entries.len() as u64);

        for (index, e) in self.entries.iter().enumerate() {
            sequence_ok &= e.id == index as u64 + 1 && e.ledger_seq == index as u64 / 2 + 1;
            let before = account_entry_sums.entry(&e.account_id).or_default();
            if e.amount < 0
                && !checks
                    .next()
                    .zip(self.accounts.get(&e.account_id))
                    .is_some_and(|(check, account)| {
                        check.valid_for(e, account, *before, self.config.default_credit_limit)
                    })
            {
                findings.push(LedgerFinding::InvalidCreditCheck { entry_id: e.id });
            }
            *before += i128::from(e.amount);
            entry_amount_sum += i128::from(e.amount);
            if !self.accounts.contains_key(&e.account_id)
                || !self.transactions.contains_key(&e.tx_id)
            {
                findings.push(LedgerFinding::OrphanEntry {
                    entry_id: e.id,
                    tx_id: e.tx_id.clone(),
                    account_id: e.account_id.clone(),
                });
            }

            let stat = tx_entry_stats.entry(e.tx_id.as_str()).or_insert((0, 0));
            stat.0 += 1;
            stat.1 += i128::from(e.amount);
        }

        if !sequence_ok {
            findings.push(LedgerFinding::InvalidPostingSequence);
        }
        for extra in checks {
            findings.push(LedgerFinding::InvalidCreditCheck {
                entry_id: extra.entry_id,
            });
        }

        let mut account_balance_sum: i128 = 0;
        for acc in self.accounts.values() {
            account_balance_sum += i128::from(acc.balance);
            if acc.balance < -MAX_BALANCE || acc.balance > MAX_BALANCE {
                findings.push(LedgerFinding::BalanceOutOfBounds {
                    account_id: acc.id.clone(),
                    balance: acc.balance,
                });
            }
            let summed = account_entry_sums
                .get(acc.id.as_str())
                .copied()
                .unwrap_or(0);
            if i128::from(acc.balance) != summed {
                findings.push(LedgerFinding::BalanceMismatch {
                    account_id: acc.id.clone(),
                    cached: acc.balance,
                    summed,
                });
            }
        }

        let mut reversal_sums: BTreeMap<&str, i128> = BTreeMap::new();
        for tx in self.transactions.values() {
            let (count, sum) = tx_entry_stats
                .get(tx.id.as_str())
                .copied()
                .unwrap_or((0, 0));
            if tx.status.is_posted() {
                if count != 2 || sum != 0 || !self.posting_matches(tx) {
                    findings.push(LedgerFinding::TransactionEntriesInvalid {
                        tx_id: tx.id.clone(),
                        status: tx.status,
                        entry_count: count,
                        entry_sum: sum,
                    });
                }
            } else if count != 0 {
                findings.push(LedgerFinding::UnpostedTransactionHasEntries {
                    tx_id: tx.id.clone(),
                    status: tx.status,
                    entry_count: count,
                });
            }

            if tx.kind == TxKind::Reversal {
                let original = tx
                    .original_tx_id
                    .as_ref()
                    .and_then(|id| self.transactions.get(id));
                if tx.status != TxStatus::Completed
                    || tx.reversed_total != 0
                    || !original.is_some_and(|orig| {
                        orig.kind != TxKind::Reversal
                            && orig.status.is_posted()
                            && orig.payer_account_id == tx.payee_account_id
                            && orig.payee_account_id == tx.payer_account_id
                            && orig.ledger_seq < tx.ledger_seq
                    })
                {
                    findings.push(LedgerFinding::InvalidReversal {
                        tx_id: tx.id.clone(),
                    });
                }
            }
            if tx.kind == TxKind::Reversal && tx.status == TxStatus::Completed {
                if let Some(orig_id) = tx.original_tx_id.as_deref() {
                    *reversal_sums.entry(orig_id).or_insert(0) += i128::from(tx.amount);
                }
            }
        }

        if account_balance_sum != 0 || entry_amount_sum != 0 {
            findings.push(LedgerFinding::NetworkNotZeroSum {
                balance_sum: account_balance_sum,
                entry_sum: entry_amount_sum,
            });
        }

        for tx in self.transactions.values() {
            if tx.kind != TxKind::Reversal {
                let summed = reversal_sums.get(tx.id.as_str()).copied().unwrap_or(0);
                if i128::from(tx.reversed_total) != summed
                    || tx.reversed_total < 0
                    || tx.reversed_total > tx.amount
                    || (tx.status == TxStatus::Reversed) != (tx.reversed_total == tx.amount)
                {
                    findings.push(LedgerFinding::ReversalMismatch {
                        tx_id: tx.id.clone(),
                        recorded_reversed_total: tx.reversed_total,
                        summed_reversals: summed,
                        original_amount: tx.amount,
                    });
                }
            }
        }

        LedgerVerificationReport {
            ok: findings.is_empty(),
            findings,
            ledger_seq: self.ledger_seq,
            account_balance_sum,
            entry_amount_sum,
        }
    }

    fn posting_matches(&self, tx: &Transaction) -> bool {
        let Some(index) = tx
            .ledger_seq
            .and_then(|seq| seq.checked_sub(1))
            .and_then(|offset| usize::try_from(offset).ok())
        else {
            return false;
        };
        let Some(pair) = self.entries.chunks_exact(2).nth(index) else {
            return false;
        };
        tx.amount > 0
            && tx.payer_account_id != tx.payee_account_id
            && pair[0].account_id == tx.payer_account_id
            && pair[0].amount == -tx.amount
            && pair[1].account_id == tx.payee_account_id
            && pair[1].amount == tx.amount
            && pair.iter().all(|e| {
                e.tx_id == tx.id
                    && Some(e.posted_at) == tx.completed_at
                    && Some(e.ledger_seq) == tx.ledger_seq
            })
    }

    fn check_idempotency(
        &self,
        key: &IdemKey,
        fp: [u8; 32],
        now: i64,
    ) -> Result<Option<Transaction>, LedgerError> {
        if let Some(rec) = self.idempotency.get(key) {
            if self
                .idempotency_ttl
                .is_some_and(|ttl| now.saturating_sub(rec.created_at) >= ttl)
            {
                return Ok(None);
            }
            if rec.fingerprint != fp {
                return Err(LedgerError::IdempotencyKeyReused);
            }
            let tx = self
                .transactions
                .get(&rec.result_tx_id)
                .ok_or_else(|| LedgerError::TransactionNotFound(rec.result_tx_id.clone()))?;
            return Ok(Some(tx.clone()));
        }
        Ok(None)
    }

    fn post_legs(
        &mut self,
        tx_id: &str,
        payer_id: &str,
        payee_id: &str,
        amount: i64,
        now: i64,
    ) -> u64 {
        self.ledger_seq += 1;
        let seq = self.ledger_seq;

        self.next_entry_id += 1;
        let debit_id = self.next_entry_id;
        let payer = &self.accounts[payer_id];
        self.credit_checks.push(PostingCreditCheck {
            entry_id: debit_id,
            checked_at: now,
            balance_before: payer.balance,
            is_system: payer.is_system,
            limit_override: payer.limit_override,
            limit_override_expires_at: payer.limit_override_expires_at,
            effective_limit: payer.effective_limit(self.config.default_credit_limit, now),
        });
        self.entries.push(Entry {
            id: debit_id,
            tx_id: tx_id.to_string(),
            account_id: payer_id.to_string(),
            amount: -amount,
            ledger_seq: seq,
            posted_at: now,
        });

        self.next_entry_id += 1;
        let credit_id = self.next_entry_id;
        self.entries.push(Entry {
            id: credit_id,
            tx_id: tx_id.to_string(),
            account_id: payee_id.to_string(),
            amount,
            ledger_seq: seq,
            posted_at: now,
        });

        self.accounts
            .get_mut(payer_id)
            .expect("validated payer account must exist")
            .balance -= amount;
        self.accounts
            .get_mut(payee_id)
            .expect("validated payee account must exist")
            .balance += amount;
        seq
    }
}

const fn is_expired(expires_at: Option<i64>, now: i64) -> bool {
    match expires_at {
        Some(exp) => now >= exp,
        None => false,
    }
}

fn validate_idempotency_key(key: &str) -> Result<(), LedgerError> {
    if key.is_empty() {
        return Err(LedgerError::IdempotencyKeyRequired);
    }
    if key.len() > MAX_IDEMPOTENCY_KEY_LEN {
        return Err(LedgerError::Validation("idempotency_key: too long"));
    }
    Ok(())
}

fn hash_str(h: &mut Sha256, s: &str) {
    h.update((s.len() as u64).to_be_bytes());
    h.update(s.as_bytes());
}

fn hash_opt_i64(h: &mut Sha256, v: Option<i64>) {
    match v {
        Some(n) => {
            h.update([1_u8]);
            h.update(n.to_be_bytes());
        }
        None => h.update([0_u8]),
    }
}

fn hash_opt_str(h: &mut Sha256, v: Option<&str>) {
    match v {
        Some(s) => {
            h.update([1_u8]);
            hash_str(h, s);
        }
        None => h.update([0_u8]),
    }
}

fn fingerprint_propose(req: &ProposeTransferRequest) -> [u8; 32] {
    let mut h = Sha256::new();
    hash_str(&mut h, "circula.idem.propose.v1");
    hash_str(&mut h, &req.proposer_account_id);
    hash_str(&mut h, &req.payer_account_id);
    hash_str(&mut h, &req.payee_account_id);
    h.update(req.amount.to_be_bytes());
    hash_opt_i64(&mut h, req.expires_at);
    hash_opt_str(&mut h, req.note.as_deref());
    h.finalize().into()
}

fn fingerprint_accept(req: &AcceptTransferRequest) -> [u8; 32] {
    let mut h = Sha256::new();
    // CPS-002 §7.3: tx.accept already scopes the actor in IdemKey. Every
    // ID the kernel can issue is ASCII "tx-" + digits, requiring no JSON
    // escaping. Unknown IDs can never create a replay record.
    h.update(br#"{"TxID":""#);
    h.update(req.tx_id.as_bytes());
    h.update(br#""}"#);
    h.finalize().into()
}

fn fingerprint_exit(req: &ExitTransferRequest) -> [u8; 32] {
    let mut h = Sha256::new();
    // Go fingerprints TxRef plus an optional reason, which the kernel does not
    // take. Kernel IDs need no JSON escaping, as in fingerprint_accept.
    h.update(br#"{"TxID":""#);
    h.update(req.tx_id.as_bytes());
    h.update(br#"","Reason":""}"#);
    h.finalize().into()
}

fn fingerprint_reverse(req: &ReverseTransferRequest) -> [u8; 32] {
    let mut h = Sha256::new();
    hash_str(&mut h, "circula.idem.reverse.v1");
    hash_str(&mut h, &req.original_tx_id);
    hash_opt_i64(&mut h, req.amount);
    hash_str(&mut h, &req.reason);
    hash_str(&mut h, &req.actor_id);
    h.finalize().into()
}

#[cfg(test)]
mod tests {
    use super::*;
    use proptest::prelude::*;

    fn test_kernel() -> LedgerKernel {
        let mut k = LedgerKernel::new(LedgerConfig {
            default_credit_limit: 100,
            decimals: 2,
            max_tx_amount: None,
        })
        .expect("valid config");
        k.create_account("alice", false, AccountState::Active)
            .unwrap();
        k.create_account("bob", false, AccountState::Active)
            .unwrap();
        k.create_account("system", true, AccountState::Active)
            .unwrap();
        k
    }

    #[test]
    fn policy_limits_are_smaller_than_the_balance_bound() {
        let mut config = test_kernel().config();
        config.default_credit_limit = MAX_POLICY_AMOUNT + 1;
        assert!(config.validate().is_err());
        config.default_credit_limit = MAX_POLICY_AMOUNT;
        config.max_tx_amount = Some(MAX_POLICY_AMOUNT + 1);
        assert!(config.validate().is_err());
        config.max_tx_amount = Some(MAX_POLICY_AMOUNT);
        assert_eq!(config.validate(), Ok(()));
        let mut k = test_kernel();
        assert!(k
            .set_limit_override("alice", Some(MAX_POLICY_AMOUNT + 1), None)
            .is_err());
        assert!(k.set_limit_override("alice", None, Some(42)).is_err());
        assert_eq!(k.account("alice").unwrap().limit_override, None);
        assert!(k
            .create_account("system-2", true, AccountState::Active)
            .is_err());
    }

    #[test]
    fn worked_example_and_over_limit_recovery() {
        let mut k = test_kernel();
        // Alice proposes paying Bob 100 (her full limit).
        let prop = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 100,
                idempotency_key: "p1".into(),
                now: 1,
                expires_at: Some(100),
                note: Some("worked example".into()),
            })
            .unwrap();
        assert_eq!(prop.status, TxStatus::Proposed);
        assert_eq!(k.reserved_outgoing("alice", 1), 100);
        assert_eq!(k.available_balance("alice", 1).unwrap(), 0);

        // Bob accepts: Alice -> -100, Bob -> +100.
        let done = k
            .accept_transfer(AcceptTransferRequest {
                tx_id: prop.id.clone(),
                actor_account_id: "bob".into(),
                idempotency_key: "a1".into(),
                now: 2,
            })
            .unwrap();
        assert_eq!(done.status, TxStatus::Completed);
        assert_eq!(k.account("alice").unwrap().balance, -100);
        assert_eq!(k.account("bob").unwrap().balance, 100);
        assert!(k.verify_ledger().ok);

        // Lower Alice's credit limit to 50: she is now over-limit (-100 < -50).
        k.set_limit_override("alice", Some(50), None).unwrap();
        // Further debit from Alice is refused.
        let err = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 1,
                idempotency_key: "p2".into(),
                now: 3,
                expires_at: None,
                note: None,
            })
            .unwrap_err();
        assert_eq!(err, LedgerError::InsufficientCredit { available: 0 });

        // Incoming credit from Bob to over-limit Alice succeeds and improves her balance to -99!
        let rec_prop = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "bob".into(),
                payer_account_id: "bob".into(),
                payee_account_id: "alice".into(),
                amount: 1,
                idempotency_key: "p3".into(),
                now: 4,
                expires_at: None,
                note: None,
            })
            .unwrap();
        k.accept_transfer(AcceptTransferRequest {
            tx_id: rec_prop.id,
            actor_account_id: "alice".into(),
            idempotency_key: "a3".into(),
            now: 5,
        })
        .unwrap();
        assert_eq!(k.account("alice").unwrap().balance, -99);
        assert_eq!(k.account("bob").unwrap().balance, 99);
        assert!(k.verify_ledger().ok);
    }

    #[test]
    fn acceptance_fingerprint_matches_go_tx_ref() {
        let request = AcceptTransferRequest {
            tx_id: "tx-000001".into(),
            actor_account_id: "bob".into(),
            idempotency_key: "key".into(),
            now: 0,
        };
        let got = fingerprint_accept(&request);
        assert_eq!(
            got,
            <[u8; 32]>::from(Sha256::digest(br#"{"TxID":"tx-000001"}"#))
        );
    }

    #[test]
    fn exit_fingerprint_matches_go_exit_payload() {
        let got = fingerprint_exit(&ExitTransferRequest {
            tx_id: "tx-000001".into(),
            actor_account_id: "bob".into(),
            idempotency_key: "key".into(),
            now: 0,
        });
        assert_eq!(
            got,
            <[u8; 32]>::from(Sha256::digest(br#"{"TxID":"tx-000001","Reason":""}"#))
        );
    }

    #[test]
    fn idempotency_replay_and_conflict() {
        let mut k = test_kernel();
        let req = ProposeTransferRequest {
            proposer_account_id: "alice".into(),
            payer_account_id: "alice".into(),
            payee_account_id: "bob".into(),
            amount: 40,
            idempotency_key: "k-prop".into(),
            now: 10,
            expires_at: Some(50),
            note: None,
        };
        let first = k.propose_transfer(req.clone()).unwrap();
        // Exact retry later (even with later `now`) replays original transaction without duplicating.
        let mut retry = req.clone();
        retry.now = 15;
        let replay = k.propose_transfer(retry).unwrap();
        assert_eq!(first, replay);
        assert_eq!(k.transactions().count(), 1);

        // Same key with different payload fails with IdempotencyKeyReused.
        let mut mutated = req;
        mutated.amount = 41;
        assert_eq!(
            k.propose_transfer(mutated),
            Err(LedgerError::IdempotencyKeyReused)
        );
        assert_eq!(k.transactions().count(), 1);
    }

    #[test]
    fn self_transfer_and_self_accept_rejected() {
        let mut k = test_kernel();
        let err = k.propose_transfer(ProposeTransferRequest {
            proposer_account_id: "alice".into(),
            payer_account_id: "alice".into(),
            payee_account_id: "alice".into(),
            amount: 10,
            idempotency_key: "self-1".into(),
            now: 1,
            expires_at: None,
            note: None,
        });
        assert_eq!(err, Err(LedgerError::SelfTransfer));

        let prop = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 10,
                idempotency_key: "ok-1".into(),
                now: 1,
                expires_at: None,
                note: None,
            })
            .unwrap();
        let err = k.accept_transfer(AcceptTransferRequest {
            tx_id: prop.id,
            actor_account_id: "alice".into(),
            idempotency_key: "acc-self".into(),
            now: 2,
        });
        assert!(matches!(err, Err(LedgerError::Forbidden(_))));
    }

    #[test]
    fn partial_and_full_reversals_preserve_original_entries() {
        let mut k = test_kernel();
        let prop = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 60,
                idempotency_key: "p1".into(),
                now: 1,
                expires_at: None,
                note: None,
            })
            .unwrap();
        let orig = k
            .accept_transfer(AcceptTransferRequest {
                tx_id: prop.id,
                actor_account_id: "bob".into(),
                idempotency_key: "a1".into(),
                now: 2,
            })
            .unwrap();
        let orig_entries = k.entries().to_vec();
        assert_eq!(orig_entries.len(), 2);

        // Partial reversal of 25: original remains Completed, reversed_total = 25.
        let r1 = k
            .reverse_transfer(ReverseTransferRequest {
                original_tx_id: orig.id.clone(),
                amount: Some(25),
                reason: "partial refund".into(),
                actor_id: "admin".into(),
                idempotency_key: "r1".into(),
                now: 3,
            })
            .unwrap();
        assert_eq!(r1.kind, TxKind::Reversal);
        assert_eq!(r1.amount, 25);
        assert_eq!(k.transaction(&orig.id).unwrap().status, TxStatus::Completed);
        assert_eq!(k.transaction(&orig.id).unwrap().reversed_total, 25);
        assert_eq!(k.account("alice").unwrap().balance, -35);
        assert_eq!(k.account("bob").unwrap().balance, 35);
        // Original entries untouched (LED-2).
        assert_eq!(&k.entries()[..2], orig_entries.as_slice());

        // Attempting to reverse more than remaining (35) fails cleanly.
        assert_eq!(
            k.reverse_transfer(ReverseTransferRequest {
                original_tx_id: orig.id.clone(),
                amount: Some(36),
                reason: "too much".into(),
                actor_id: "admin".into(),
                idempotency_key: "r-bad".into(),
                now: 4,
            }),
            Err(LedgerError::InvalidReversalAmount {
                requested: 36,
                remaining: 35,
            })
        );

        // Full remaining reversal (`amount: None`) transitions original to Reversed.
        let r2 = k
            .reverse_transfer(ReverseTransferRequest {
                original_tx_id: orig.id.clone(),
                amount: None,
                reason: "remainder".into(),
                actor_id: "admin".into(),
                idempotency_key: "r2".into(),
                now: 5,
            })
            .unwrap();
        assert_eq!(r2.amount, 35);
        assert_eq!(k.transaction(&orig.id).unwrap().status, TxStatus::Reversed);
        assert_eq!(k.transaction(&orig.id).unwrap().reversed_total, 60);
        assert_eq!(k.account("alice").unwrap().balance, 0);
        assert_eq!(k.account("bob").unwrap().balance, 0);

        assert_eq!(k.balance_at("alice", 1), Ok(-60));
        assert_eq!(k.balance_at("alice", 2), Ok(-35));
        assert_eq!(k.balance_at("alice", 0), Ok(0));
        assert_eq!(k.credit_checks().len(), 3);
        assert_eq!(k.credit_checks()[2].balance_before, 35);
        let mut damaged = k.clone();
        damaged.transactions.get_mut(&r1.id).unwrap().original_tx_id = Some(r2.id.clone());
        assert!(damaged
            .verify_ledger()
            .findings
            .iter()
            .any(|f| matches!(f, LedgerFinding::InvalidReversal { .. })));

        // Cannot reverse a reversal.
        assert!(matches!(
            k.reverse_transfer(ReverseTransferRequest {
                original_tx_id: r2.id,
                amount: Some(1),
                reason: "meta".into(),
                actor_id: "admin".into(),
                idempotency_key: "r-meta".into(),
                now: 6,
            }),
            Err(LedgerError::ReversalNotAllowed(_))
        ));

        let rep = k.verify_ledger();
        assert!(rep.ok, "unexpected findings: {:?}", rep.findings);
        assert_eq!(rep.account_balance_sum, 0);
        assert_eq!(rep.entry_amount_sum, 0);
    }

    /// CPS-002 §8 item 3 (DEC-052, DOM-037).
    #[test]
    fn direct_reversal_needs_a_completed_trade_and_an_outside_actor() {
        let mut k = test_kernel();
        let tx = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 60,
                idempotency_key: "p".into(),
                now: 1,
                expires_at: None,
                note: None,
            })
            .unwrap();
        k.accept_transfer(AcceptTransferRequest {
            tx_id: tx.id.clone(),
            actor_account_id: "bob".into(),
            idempotency_key: "a".into(),
            now: 2,
        })
        .unwrap();
        let reversal = |actor: &str| ReverseTransferRequest {
            original_tx_id: tx.id.clone(),
            amount: Some(10),
            reason: "correction".into(),
            actor_id: actor.into(),
            idempotency_key: "r".into(),
            now: 3,
        };

        for party in ["alice", "bob"] {
            let before = k.clone();
            assert!(matches!(
                k.reverse_transfer(reversal(party)),
                Err(LedgerError::Forbidden(_))
            ));
            assert_eq!(k, before);
        }

        // No public command opens a dispute here, so set the status directly.
        k.transactions.get_mut(&tx.id).unwrap().status = TxStatus::Disputed;
        let before = k.clone();
        assert_eq!(
            k.reverse_transfer(reversal("admin")).unwrap_err().code(),
            "invalid-transaction-state"
        );
        assert_eq!(k, before);

        k.transactions.get_mut(&tx.id).unwrap().status = TxStatus::Completed;
        assert_eq!(k.reverse_transfer(reversal("admin")).unwrap().amount, 10);
        assert!(k.verify_ledger().ok);
    }

    #[test]
    fn system_account_exempt_from_limit_but_not_max_balance() {
        let mut k = LedgerKernel::new(LedgerConfig {
            default_credit_limit: 0,
            decimals: 0,
            max_tx_amount: None,
        })
        .unwrap();
        k.create_account("sys", true, AccountState::Active).unwrap();
        k.create_account("m1", false, AccountState::Active).unwrap();

        // System pays MAX_BALANCE to m1 (limit is 0, so system exemption permits it).
        let p1 = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "sys".into(),
                payer_account_id: "sys".into(),
                payee_account_id: "m1".into(),
                amount: MAX_BALANCE,
                idempotency_key: "s1".into(),
                now: 1,
                expires_at: None,
                note: None,
            })
            .unwrap();
        k.accept_transfer(AcceptTransferRequest {
            tx_id: p1.id,
            actor_account_id: "m1".into(),
            idempotency_key: "sa1".into(),
            now: 2,
        })
        .unwrap();
        assert_eq!(k.account("sys").unwrap().balance, -MAX_BALANCE);
        assert_eq!(k.account("m1").unwrap().balance, MAX_BALANCE);

        // One more unit breaches ±MAX_BALANCE even for system.
        let p2 = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "sys".into(),
                payer_account_id: "sys".into(),
                payee_account_id: "m1".into(),
                amount: 1,
                idempotency_key: "s2".into(),
                now: 3,
                expires_at: None,
                note: None,
            })
            .unwrap();
        assert_eq!(
            k.accept_transfer(AcceptTransferRequest {
                tx_id: p2.id,
                actor_account_id: "m1".into(),
                idempotency_key: "sa2".into(),
                now: 4,
            }),
            Err(LedgerError::BalanceBoundExceeded)
        );
        assert!(k.verify_ledger().ok);
    }

    #[test]
    fn verify_ledger_catches_tampering() {
        let mut k = test_kernel();
        let p = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 25,
                idempotency_key: "p".into(),
                now: 1,
                expires_at: None,
                note: None,
            })
            .unwrap();
        k.accept_transfer(AcceptTransferRequest {
            tx_id: p.id.clone(),
            actor_account_id: "bob".into(),
            idempotency_key: "a".into(),
            now: 2,
        })
        .unwrap();
        assert!(k.verify_ledger().ok);

        // Balanced legs alone are insufficient if the transaction terms differ.
        let mut damaged = k.clone();
        damaged.transactions.get_mut(&p.id).unwrap().amount = 24;
        assert!(damaged
            .verify_ledger()
            .findings
            .iter()
            .any(|f| matches!(f, LedgerFinding::TransactionEntriesInvalid { .. })));
        damaged = k.clone();
        damaged.entries[0].ledger_seq = 2;
        assert!(damaged
            .verify_ledger()
            .findings
            .contains(&LedgerFinding::InvalidPostingSequence));

        // A missing witness, an invalid historical balance, or a limit which could
        // not have authorized the debit must fail even when current limits allow it.
        for mutate in [
            (|c: &mut Vec<PostingCreditCheck>| c.clear()) as fn(&mut Vec<PostingCreditCheck>),
            |c| c[0].balance_before += 1,
            |c| c[0].checked_at += 1,
            |c| c[0].is_system = true,
            |c| c[0].entry_id += 1,
            |c| c[0].effective_limit += 1,
            |c| {
                c[0].limit_override = Some(20);
                c[0].effective_limit = 20;
            },
            |c| c.push(c[0].clone()),
        ] {
            damaged = k.clone();
            mutate(&mut damaged.credit_checks);
            assert!(damaged
                .verify_ledger()
                .findings
                .iter()
                .any(|f| matches!(f, LedgerFinding::InvalidCreditCheck { .. })));
        }

        // Corrupt cached balance without changing entries: catches LED-3 + LED-1.
        k.accounts.get_mut("alice").unwrap().balance -= 1;
        let rep = k.verify_ledger();
        assert!(!rep.ok);
        assert!(rep
            .findings
            .iter()
            .any(|f| matches!(f, LedgerFinding::BalanceMismatch { .. })));
        assert!(rep
            .findings
            .iter()
            .any(|f| matches!(f, LedgerFinding::NetworkNotZeroSum { .. })));

        // Fix balance and tamper with reversed_total: catches DOM-020 ReversalMismatch.
        k.accounts.get_mut("alice").unwrap().balance += 1;
        k.transactions.get_mut(&p.id).unwrap().reversed_total = 1;
        let rep2 = k.verify_ledger();
        assert!(!rep2.ok);
        assert!(rep2
            .findings
            .iter()
            .any(|f| matches!(f, LedgerFinding::ReversalMismatch { .. })));
    }

    #[test]
    fn request_direction_does_not_reserve_payer_but_tracks_exposure() {
        let mut k = test_kernel();
        // Bob requests 40 from Alice: Alice did not consent, so reserved_outgoing stays 0.
        let r1 = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "bob".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 40,
                idempotency_key: "req-1".into(),
                now: 1,
                expires_at: Some(50),
                note: None,
            })
            .unwrap();
        assert_eq!(k.reserved_outgoing("alice", 1), 0);
        assert_eq!(k.available_balance("alice", 1).unwrap(), 100);

        // A second request of 61 from Bob to Alice exceeds combined exposure (40 + 61 = 101 > 100).
        assert_eq!(
            k.propose_transfer(ProposeTransferRequest {
                proposer_account_id: "bob".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 61,
                idempotency_key: "req-2".into(),
                now: 2,
                expires_at: Some(50),
                note: None,
            }),
            Err(LedgerError::InsufficientCredit { available: 100 })
        );

        // Alice declines r1; Bob cancels a new proposal; expiry blocks late acceptance.
        let declined = k.decline_transfer(&r1.id, "alice").unwrap();
        assert_eq!(declined.status, TxStatus::Declined);

        let p2 = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 20,
                idempotency_key: "p-cancel".into(),
                now: 3,
                expires_at: Some(10),
                note: None,
            })
            .unwrap();
        assert_eq!(
            k.cancel_transfer(&p2.id, "alice").unwrap().status,
            TxStatus::Cancelled
        );

        let p3 = k
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 20,
                idempotency_key: "p-exp".into(),
                now: 4,
                expires_at: Some(10),
                note: None,
            })
            .unwrap();
        assert_eq!(
            k.accept_transfer(AcceptTransferRequest {
                tx_id: p3.id.clone(),
                actor_account_id: "bob".into(),
                idempotency_key: "a-exp".into(),
                now: 10,
            }),
            Err(LedgerError::ProposalExpired)
        );
        assert_eq!(
            k.expire_transfer(&p3.id, 10).unwrap().status,
            TxStatus::Expired
        );
        assert!(k.verify_ledger().ok);
    }

    /// A payment is not a request. The proposal path cannot ask this question,
    /// because a trade's creator is a party and payer and payee always differ.
    #[test]
    fn open_requests_ignore_the_creators_own_payments() {
        let mut k = test_kernel();
        k.propose_transfer(ProposeTransferRequest {
            proposer_account_id: "alice".into(),
            payer_account_id: "alice".into(),
            payee_account_id: "bob".into(),
            amount: 30,
            idempotency_key: "p".into(),
            now: 1,
            expires_at: None,
            note: None,
        })
        .unwrap();
        assert_eq!(k.open_requests("alice", "alice", 1), (0, 0));
    }

    #[derive(Debug, Clone)]
    enum Op {
        ProposeAndAccept {
            payer: usize,
            payee: usize,
            amount: i64,
        },
        Reverse {
            tx_index: usize,
            amount: Option<i64>,
        },
        LowerLimit {
            account: usize,
            limit: i64,
        },
    }

    fn op_strategy() -> impl Strategy<Value = Op> {
        prop_oneof![
            4 => (0usize..4, 0usize..4, 1_i64..=150_i64).prop_map(|(payer, payee, amount)| {
                Op::ProposeAndAccept { payer, payee, amount }
            }),
            2 => (0usize..16, prop::option::of(1_i64..=100_i64)).prop_map(|(tx_index, amount)| {
                Op::Reverse { tx_index, amount }
            }),
            1 => (0usize..3, 0_i64..=200_i64).prop_map(|(account, limit)| {
                Op::LowerLimit { account, limit }
            }),
        ]
    }

    proptest! {
        #[test]
        fn prop_zero_sum_and_ledger_invariants_hold_under_random_sequences(
            ops in prop::collection::vec(op_strategy(), 1..40)
        ) {
            let names = ["m0", "m1", "m2", "sys"];
            let mut k = LedgerKernel::new(LedgerConfig {
                default_credit_limit: 100,
                decimals: 2,
                max_tx_amount: None,
            }).unwrap();
            for &name in &names[..3] {
                k.create_account(name, false, AccountState::Active).unwrap();
            }
            k.create_account("sys", true, AccountState::Active).unwrap();

            let mut completed_trades: Vec<String> = Vec::new();
            let mut seq = 0_u64;

            for op in ops {
                seq += 1;
                let now = seq as i64;
                match op {
                    Op::ProposeAndAccept { payer, payee, amount } => {
                        let payer_id = names[payer];
                        let payee_id = names[payee];
                        if let Ok(prop) = k.propose_transfer(ProposeTransferRequest {
                            proposer_account_id: payer_id.into(),
                            payer_account_id: payer_id.into(),
                            payee_account_id: payee_id.into(),
                            amount,
                            idempotency_key: format!("p-{seq}"),
                            now,
                            expires_at: None,
                            note: None,
                        }) {
                            if let Ok(done) = k.accept_transfer(AcceptTransferRequest {
                                tx_id: prop.id,
                                actor_account_id: payee_id.into(),
                                idempotency_key: format!("a-{seq}"),
                                now: now + 1,
                            }) {
                                completed_trades.push(done.id);
                            }
                        }
                    }
                    Op::Reverse { tx_index, amount } => {
                        if !completed_trades.is_empty() {
                            let orig_id = completed_trades[tx_index % completed_trades.len()].clone();
                            let prev_entries_len = k.entries().len();
                            let _ = k.reverse_transfer(ReverseTransferRequest {
                                original_tx_id: orig_id,
                                amount,
                                reason: "prop reversal".into(),
                                actor_id: "admin".into(),
                                idempotency_key: format!("r-{seq}"),
                                now,
                            });
                            // LED-2: entries are strictly append-only.
                            prop_assert!(k.entries().len() >= prev_entries_len);
                        }
                    }
                    Op::LowerLimit { account, limit } => {
                        k.set_limit_override(names[account], Some(limit), None).unwrap();
                    }
                }

                let report = k.verify_ledger();
                prop_assert!(report.ok, "ledger invariant failed: {:?}", report.findings);
                prop_assert_eq!(report.account_balance_sum, 0);
                prop_assert_eq!(report.entry_amount_sum, 0);
            }
        }

        #[test]
        fn prop_full_proposal_exit_ttl_and_historical_balance_invariants(
            default_limit in 50_i64..=500_i64,
            idem_ttl in 20_i64..=100_i64,
            member_cap in 0_u32..=6_u32,
            pair_cap in 0_u32..=3_u32,
            steps in prop::collection::vec(full_step_strategy(), 1..=35),
        ) {
            use alloc::collections::BTreeSet;

            let names = ["m0", "m1", "m2", "sys"];
            let mut k = LedgerKernel::with_idempotency_ttl(
                LedgerConfig {
                    default_credit_limit: default_limit,
                    decimals: 2,
                    max_tx_amount: Some(400),
                },
                idem_ttl,
            )
            .unwrap();
            for &name in &names[..3] {
                k.create_account(name, false, AccountState::Active).unwrap();
            }
            k.create_account("sys", true, AccountState::Active).unwrap();

            let guards = ProposalGuards {
                network_frozen: false,
                actor_authorized: true,
                terms_accepted: true,
                trading_enabled: true,
                counterparty_active: true,
                payer_blocked: false,
                max_open_proposals_per_member: member_cap,
                max_open_requests_per_pair: pair_cap,
            };

            let mut now = 100_i64;
            let mut tx_ids: Vec<String> = Vec::new();
            let mut seq_num = 0_u64;
            let mut seq_checkpoints: Vec<(u64, [i64; 4])> = Vec::new();
            let mut observed_times: BTreeSet<i64> = BTreeSet::new();
            observed_times.insert(now);
            let mut recorded_exits: Vec<(bool, ExitTransferRequest, Transaction)> = Vec::new();

            for step in steps {
                seq_num += 1;
                now += 5;
                match step {
                    FullStep::Propose {
                        payer,
                        payee,
                        is_request,
                        amount,
                        ttl,
                    } => {
                        let payer_id = names[payer];
                        let payee_id = names[payee];
                        let proposer_id = if is_request { payee_id } else { payer_id };
                        if let Ok(tx) = k.propose_transfer_guarded(
                            ProposeTransferRequest {
                                proposer_account_id: proposer_id.into(),
                                payer_account_id: payer_id.into(),
                                payee_account_id: payee_id.into(),
                                amount,
                                idempotency_key: format!("p-{seq_num}"),
                                now,
                                expires_at: ttl.map(|d| now + d),
                                note: None,
                            },
                            guards,
                        ) {
                            tx_ids.push(tx.id);
                        }
                    }
                    FullStep::Accept { idx, post_offset } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[idx % tx_ids.len()].clone();
                            if let Some(tx) = k.transaction(&id).cloned() {
                                let actor = if tx.created_by == tx.payer_account_id {
                                    tx.payee_account_id
                                } else {
                                    tx.payer_account_id
                                };
                                // Non-monotonic posting timestamp (clock rollback / ties / forward).
                                let post_now = now + post_offset;
                                let _ = k.accept_transfer(AcceptTransferRequest {
                                    tx_id: id,
                                    actor_account_id: actor,
                                    idempotency_key: format!("a-{seq_num}"),
                                    now: post_now,
                                });
                            }
                        }
                    }
                    FullStep::Decline { idx, keyed } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[idx % tx_ids.len()].clone();
                            if let Some(tx) = k.transaction(&id).cloned() {
                                let actor = if tx.created_by == tx.payer_account_id {
                                    tx.payee_account_id
                                } else {
                                    tx.payer_account_id
                                };
                                if keyed {
                                    let req = ExitTransferRequest {
                                        tx_id: id,
                                        actor_account_id: actor,
                                        idempotency_key: format!("d-{seq_num}"),
                                        now,
                                    };
                                    if let Ok(done) = k.decline_transfer_keyed(req.clone()) {
                                        // Same-key replay at creation and final in-TTL instant
                                        // returns the exact result without mutating state.
                                        let before = k.clone();
                                        prop_assert_eq!(
                                            k.decline_transfer_keyed(req.clone()),
                                            Ok(done.clone())
                                        );
                                        let edge_req = ExitTransferRequest {
                                            now: now + idem_ttl - 1,
                                            ..req.clone()
                                        };
                                        prop_assert_eq!(
                                            k.decline_transfer_keyed(edge_req),
                                            Ok(done.clone())
                                        );
                                        prop_assert_eq!(&k, &before);
                                        recorded_exits.push((true, req, done));
                                    }
                                } else {
                                    let _ = k.decline_transfer(&id, &actor);
                                }
                            }
                        }
                    }
                    FullStep::Cancel { idx, keyed } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[idx % tx_ids.len()].clone();
                            if let Some(tx) = k.transaction(&id).cloned() {
                                if keyed {
                                    let req = ExitTransferRequest {
                                        tx_id: id,
                                        actor_account_id: tx.created_by,
                                        idempotency_key: format!("c-{seq_num}"),
                                        now,
                                    };
                                    if let Ok(done) = k.cancel_transfer_keyed(req.clone()) {
                                        let before = k.clone();
                                        prop_assert_eq!(
                                            k.cancel_transfer_keyed(req.clone()),
                                            Ok(done.clone())
                                        );
                                        let edge_req = ExitTransferRequest {
                                            now: now + idem_ttl - 1,
                                            ..req.clone()
                                        };
                                        prop_assert_eq!(
                                            k.cancel_transfer_keyed(edge_req),
                                            Ok(done.clone())
                                        );
                                        prop_assert_eq!(&k, &before);
                                        recorded_exits.push((false, req, done));
                                    }
                                } else {
                                    let _ = k.cancel_transfer(&id, &tx.created_by);
                                }
                            }
                        }
                    }
                    FullStep::ReplayExit { idx, reuse_other } => {
                        if !recorded_exits.is_empty() {
                            let (is_decline, req, done) =
                                &recorded_exits[idx % recorded_exits.len()];
                            let in_ttl = now.saturating_sub(req.now) < idem_ttl;
                            let before = k.clone();
                            if reuse_other && in_ttl {
                                let other_req = ExitTransferRequest {
                                    tx_id: "tx-999999".into(),
                                    now,
                                    ..req.clone()
                                };
                                let res = if *is_decline {
                                    k.decline_transfer_keyed(other_req)
                                } else {
                                    k.cancel_transfer_keyed(other_req)
                                };
                                prop_assert_eq!(res, Err(LedgerError::IdempotencyKeyReused));
                                prop_assert_eq!(&k, &before);
                            } else {
                                let replay_req = ExitTransferRequest {
                                    now,
                                    ..req.clone()
                                };
                                let res = if *is_decline {
                                    k.decline_transfer_keyed(replay_req)
                                } else {
                                    k.cancel_transfer_keyed(replay_req)
                                };
                                if in_ttl {
                                    prop_assert_eq!(res, Ok(done.clone()));
                                } else {
                                    prop_assert_eq!(
                                        res.unwrap_err().code(),
                                        "invalid-transaction-state"
                                    );
                                }
                                prop_assert_eq!(&k, &before);
                            }
                        }
                    }
                    FullStep::Expire { idx, advance } => {
                        now += advance;
                        k.purge_expired_keys(now);
                        if !tx_ids.is_empty() {
                            let id = tx_ids[idx % tx_ids.len()].clone();
                            let _ = k.expire_transfer(&id, now);
                        }
                    }
                    FullStep::Reverse {
                        idx,
                        amount,
                        post_offset,
                    } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[idx % tx_ids.len()].clone();
                            let post_now = now + post_offset;
                            if let Ok(rev) = k.reverse_transfer(ReverseTransferRequest {
                                original_tx_id: id,
                                amount,
                                reason: "prop-rev".into(),
                                actor_id: "operator".into(),
                                idempotency_key: format!("r-{seq_num}"),
                                now: post_now,
                            }) {
                                tx_ids.push(rev.id);
                            }
                        }
                    }
                    FullStep::Override { account, limit, ttl } => {
                        k.set_limit_override(names[account], limit, limit.and(ttl).map(|d| now + d))
                            .unwrap();
                    }
                }

                let report = k.verify_ledger();
                prop_assert!(report.ok, "ledger invariant failed: {:?}", report.findings);

                let bals = [
                    k.account("m0").unwrap().balance,
                    k.account("m1").unwrap().balance,
                    k.account("m2").unwrap().balance,
                    k.account("sys").unwrap().balance,
                ];
                seq_checkpoints.push((k.ledger_seq(), bals));
                observed_times.insert(now);

                let before_all = k
                    .entries()
                    .iter()
                    .map(|e| e.posted_at)
                    .min()
                    .unwrap_or(now)
                    - 1;
                let after_all = k
                    .entries()
                    .iter()
                    .map(|e| e.posted_at)
                    .max()
                    .map_or(now, |m| m.max(now));

                for (i, &name) in names.iter().enumerate() {
                    prop_assert_eq!(k.balance_at(name, 0).unwrap(), bals[i]);

                    // Snapshot high-water ledger_seq is independent of as_of on every cutoff.
                    let bat_before = k.balance_at_time(name, before_all).unwrap();
                    prop_assert_eq!(bat_before.balance, 0);
                    prop_assert!(!bat_before.has_postings);
                    prop_assert_eq!(bat_before.ledger_seq, k.ledger_seq());

                    let bat_all = k.balance_at_time(name, after_all).unwrap();
                    prop_assert_eq!(bat_all.balance, bals[i]);
                    prop_assert_eq!(bat_all.ledger_seq, k.ledger_seq());
                    let any_entry = k.entries().iter().any(|e| e.account_id == name);
                    prop_assert_eq!(bat_all.has_postings, any_entry);

                    let bat_now = k.balance_at_time(name, now).unwrap();
                    let mut want_now: i128 = 0;
                    let mut has_now = false;
                    for e in k.entries() {
                        if e.account_id == name && e.posted_at <= now {
                            want_now += i128::from(e.amount);
                            has_now = true;
                        }
                    }
                    prop_assert_eq!(i128::from(bat_now.balance), want_now);
                    prop_assert_eq!(bat_now.has_postings, has_now);
                    prop_assert_eq!(bat_now.ledger_seq, k.ledger_seq());

                    // Pending incoming matches exact sum of live proposed trades where payee == name.
                    let want_in: i64 = k
                        .transactions()
                        .filter(|t| {
                            t.kind == TxKind::Trade
                                && t.status == TxStatus::Proposed
                                && t.payee_account_id == name
                                && !is_expired(t.expires_at, now)
                        })
                        .map(|t| t.amount)
                        .sum();
                    prop_assert_eq!(k.pending_incoming(name, now), want_in);

                    // Available balance equals balance + effective_limit - reserved_outgoing
                    // and is unaffected by pending_incoming.
                    let acc = k.account(name).unwrap();
                    let lim = acc.effective_limit(default_limit, now);
                    let res = k.reserved_outgoing(name, now);
                    prop_assert_eq!(k.available_balance(name, now).unwrap(), bals[i] + lim - res);
                }
            }

            // Sequence-based checkpoints remain reconstructable via balance_at.
            for (seq, bals) in seq_checkpoints {
                if seq > 0 {
                    for (i, &name) in names.iter().enumerate() {
                        prop_assert_eq!(k.balance_at(name, seq as i64).unwrap(), bals[i]);
                    }
                }
            }

            // Timestamp-based cutoffs (including before-any-posting, rollback instants,
            // ties, and cutoffs with later postings) match exact entry sums, zero-sum
            // across accounts, and always report snapshot high-water k.ledger_seq().
            for e in k.entries() {
                observed_times.insert(e.posted_at - 1);
                observed_times.insert(e.posted_at);
                observed_times.insert(e.posted_at + 1);
            }
            for ts in observed_times {
                let mut cutoff_sum: i128 = 0;
                for &name in &names {
                    let mut want_bal: i128 = 0;
                    let mut want_has = false;
                    for e in k.entries() {
                        if e.account_id == name && e.posted_at <= ts {
                            want_bal += i128::from(e.amount);
                            want_has = true;
                        }
                    }
                    let bat = k.balance_at_time(name, ts).unwrap();
                    prop_assert_eq!(i128::from(bat.balance), want_bal);
                    prop_assert_eq!(bat.has_postings, want_has);
                    prop_assert_eq!(bat.ledger_seq, k.ledger_seq());
                    cutoff_sum += i128::from(bat.balance);
                }
                prop_assert_eq!(cutoff_sum, 0);
            }

            // Post-TTL keyed exit replay: both unpurged and purged replays at created_at + idem_ttl
            // fail with invalid-transaction-state without mutating state, while the expired key
            // becomes reusable on a fresh proposal.
            for (is_decline, req, _) in &recorded_exits {
                let post_ttl_now = req.now + idem_ttl;
                let before = k.clone();
                let replay_req = ExitTransferRequest {
                    now: post_ttl_now,
                    ..req.clone()
                };
                let res = if *is_decline {
                    k.decline_transfer_keyed(replay_req)
                } else {
                    k.cancel_transfer_keyed(replay_req)
                };
                prop_assert_eq!(res.unwrap_err().code(), "invalid-transaction-state");
                prop_assert_eq!(&k, &before);

                let mut k_reuse = k.clone();
                let actor = req.actor_account_id.as_str();
                let (proposer, payee) = if *is_decline {
                    if actor == "sys" {
                        ("m0", "m0")
                    } else {
                        ("sys", actor)
                    }
                } else if actor == "sys" {
                    ("sys", "m0")
                } else {
                    (actor, actor)
                };
                let fresh = k_reuse
                    .propose_transfer(ProposeTransferRequest {
                        proposer_account_id: proposer.into(),
                        payer_account_id: "sys".into(),
                        payee_account_id: payee.into(),
                        amount: 1,
                        idempotency_key: format!("fresh-post-ttl-{}", req.idempotency_key),
                        now: post_ttl_now,
                        expires_at: None,
                        note: None,
                    })
                    .unwrap();
                let reuse_req = ExitTransferRequest {
                    tx_id: fresh.id,
                    actor_account_id: req.actor_account_id.clone(),
                    idempotency_key: req.idempotency_key.clone(),
                    now: post_ttl_now,
                };
                if *is_decline {
                    prop_assert_eq!(
                        k_reuse.decline_transfer_keyed(reuse_req).unwrap().status,
                        TxStatus::Declined
                    );
                } else {
                    prop_assert_eq!(
                        k_reuse.cancel_transfer_keyed(reuse_req).unwrap().status,
                        TxStatus::Cancelled
                    );
                }
            }
            if let Some(purge_now) = recorded_exits.iter().map(|(_, r, _)| r.now + idem_ttl).max() {
                k.purge_expired_keys(purge_now);
                let before = k.clone();
                for (is_decline, req, _) in &recorded_exits {
                    let replay_req = ExitTransferRequest {
                        now: purge_now,
                        ..req.clone()
                    };
                    let res = if *is_decline {
                        k.decline_transfer_keyed(replay_req)
                    } else {
                        k.cancel_transfer_keyed(replay_req)
                    };
                    prop_assert_eq!(res.unwrap_err().code(), "invalid-transaction-state");
                    prop_assert_eq!(&k, &before);
                }
            }
        }
    }

    #[derive(Debug, Clone)]
    enum FullStep {
        Propose {
            payer: usize,
            payee: usize,
            is_request: bool,
            amount: i64,
            ttl: Option<i64>,
        },
        Accept {
            idx: usize,
            post_offset: i64,
        },
        Decline {
            idx: usize,
            keyed: bool,
        },
        Cancel {
            idx: usize,
            keyed: bool,
        },
        ReplayExit {
            idx: usize,
            reuse_other: bool,
        },
        Expire {
            idx: usize,
            advance: i64,
        },
        Reverse {
            idx: usize,
            amount: Option<i64>,
            post_offset: i64,
        },
        Override {
            account: usize,
            limit: Option<i64>,
            ttl: Option<i64>,
        },
    }

    fn full_step_strategy() -> impl Strategy<Value = FullStep> {
        prop_oneof![
            4 => (
                0usize..4,
                0usize..4,
                any::<bool>(),
                1_i64..=200_i64,
                prop::option::of(10_i64..=80_i64),
            )
                .prop_map(|(payer, payee, is_request, amount, ttl)| FullStep::Propose {
                    payer,
                    payee,
                    is_request,
                    amount,
                    ttl,
                }),
            3 => (0usize..32, -35_i64..=10_i64)
                .prop_map(|(idx, post_offset)| FullStep::Accept { idx, post_offset }),
            2 => (0usize..32, any::<bool>()).prop_map(|(idx, keyed)| FullStep::Decline {
                idx,
                keyed,
            }),
            2 => (0usize..32, any::<bool>()).prop_map(|(idx, keyed)| FullStep::Cancel {
                idx,
                keyed,
            }),
            2 => (0usize..32, any::<bool>()).prop_map(|(idx, reuse_other)| FullStep::ReplayExit {
                idx,
                reuse_other,
            }),
            2 => (0usize..32, 10_i64..=120_i64)
                .prop_map(|(idx, advance)| FullStep::Expire { idx, advance }),
            2 => (0usize..32, prop::option::of(1_i64..=150_i64), -35_i64..=10_i64)
                .prop_map(|(idx, amount, post_offset)| FullStep::Reverse {
                    idx,
                    amount,
                    post_offset,
                }),
            1 => (
                0usize..3,
                prop::option::of(0_i64..=400_i64),
                prop::option::of(15_i64..=90_i64),
            )
                .prop_map(|(account, limit, ttl)| FullStep::Override {
                    account,
                    limit,
                    ttl,
                }),
        ]
    }
}
