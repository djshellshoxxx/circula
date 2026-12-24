//! CPS-004 effective credit limit, available capacity, reservation projection,
//! and posting guard checks.
//!
//! Matches `internal/domain/types.go` (`EffectiveLimit`), `internal/service/posting.go`
//! (`checkCapacity` and `postTx` balance bounds), `internal/service/transactions.go`,
//! `internal/service/accounts.go`, and `docs/protocols/capacity-model.json`.

use core::fmt;

use serde::{Deserialize, Serialize};

use crate::money::add_bounded;
use crate::state::{TxKind, TxStatus};

/// Joined transaction and payer-account fields used by CPS-004 ReservedOutgoing.
#[derive(Clone, Copy)]
pub struct ReservationRow<'a> {
    /// Transaction network.
    pub network_id: &'a str,
    /// Account to be debited.
    pub payer_account_id: &'a str,
    /// Member owning the joined payer account, absent for a system account.
    pub payer_member_id: Option<&'a str>,
    /// Transaction creator.
    pub created_by: &'a str,
    /// Current transaction state.
    pub status: TxStatus,
    /// Transaction kind.
    pub kind: TxKind,
    /// Exclusive expiry in Unix milliseconds.
    pub expires_at_ms: Option<i64>,
    /// Transaction amount in minor units.
    pub amount: i64,
}

/// Compute CPS-004 ReservedOutgoing over a consistent snapshot of joined rows,
/// matching the SQL predicate in internal/store/sqlite_account.go. SQL NULL
/// never satisfies the strict expiry comparison. Accepts validated store rows;
/// callers must propagate read errors rather than passing a partial snapshot.
pub fn reserved_outgoing_sql<'a>(
    rows: impl IntoIterator<Item = ReservationRow<'a>>,
    network_id: &str,
    payer_account_id: &str,
    now_ms: i64,
) -> Result<i64, CapacityError> {
    rows.into_iter()
        .filter(|row| {
            row.network_id == network_id
                && row.payer_account_id == payer_account_id
                && row.status == TxStatus::Proposed
                && row.kind == TxKind::Trade
                && row.expires_at_ms.is_some_and(|expiry| expiry > now_ms)
                && row.payer_member_id == Some(row.created_by)
        })
        .try_fold(0_i64, |total, row| {
            total
                .checked_add(row.amount)
                .ok_or(CapacityError::ArithmeticOverflow)
        })
}

/// Direction of a trade proposal for capacity exposure calculation.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ProposalDirection {
    /// Proposer is the payer; only `amount` is needed.
    Pay,
    /// Proposer is the payee; open requests to the same payer add to exposure (`amount + request_sum`).
    Request,
}

/// First failing posting guard outcome in `postTx` precedence order (`docs/protocols/capacity-model.json`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum PostingOutcome {
    /// All posting arithmetic guards passed.
    Allow,
    /// Payer's resulting balance would fall outside `[-MAX_BALANCE, MAX_BALANCE]`.
    PayerBound,
    /// Payee's resulting balance would fall outside `[-MAX_BALANCE, MAX_BALANCE]`.
    PayeeBound,
    /// Non-system payer's resulting balance would fall below `-effective_limit` (LED-5).
    Credit,
}

impl PostingOutcome {
    /// Returns the canonical wire label matching `docs/protocols/capacity-model.json`.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Allow => "allow",
            Self::PayerBound => "payer-bound",
            Self::PayeeBound => "payee-bound",
            Self::Credit => "credit",
        }
    }
}

impl fmt::Display for PostingOutcome {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Errors returned by capacity arithmetic and posting guard checks.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum CapacityError {
    /// Transfer or debit amount was not strictly positive.
    NonPositiveAmount,
    /// An intermediate or output value could not be represented in `i64`.
    ArithmeticOverflow,
    /// Payer's resulting balance would exceed `[-MAX_BALANCE, MAX_BALANCE]` (applies to system accounts too).
    PayerBalanceBound,
    /// Payee's resulting balance would exceed `[-MAX_BALANCE, MAX_BALANCE]` (applies to system accounts too).
    PayeeBalanceBound,
    /// Non-system payer lacks sufficient credit capacity (`balance - amount < -effective_limit`).
    InsufficientCredit {
        /// Clamped non-negative available credit (`max(0, balance + effective_limit)`).
        available: i64,
    },
}

impl CapacityError {
    /// Maps this error to its [`PostingOutcome`] when applicable.
    pub const fn posting_outcome(self) -> Option<PostingOutcome> {
        match self {
            Self::PayerBalanceBound => Some(PostingOutcome::PayerBound),
            Self::PayeeBalanceBound => Some(PostingOutcome::PayeeBound),
            Self::InsufficientCredit { .. } => Some(PostingOutcome::Credit),
            Self::NonPositiveAmount | Self::ArithmeticOverflow => None,
        }
    }
}

impl fmt::Display for CapacityError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::NonPositiveAmount => write!(f, "amount must be greater than zero"),
            Self::ArithmeticOverflow => write!(f, "capacity arithmetic overflow"),
            Self::PayerBalanceBound => write!(f, "amount overflows payer balance"),
            Self::PayeeBalanceBound => write!(f, "amount overflows payee balance"),
            Self::InsufficientCredit { available } => {
                write!(f, "insufficient available credit (available: {available})")
            }
        }
    }
}

impl core::error::Error for CapacityError {}

/// Computes the credit limit magnitude in force at `now` (DOM-007).
///
/// Selects `limit_override` when present and either `override_expires_at` is `None`
/// or `now < expiry` strictly. At expiry equality (`now == expiry`), falls back to
/// `default_limit`.
pub const fn effective_limit(
    default_limit: i64,
    limit_override: Option<i64>,
    override_expires_at: Option<i64>,
    now: i64,
) -> i64 {
    match limit_override {
        Some(ovr) => match override_expires_at {
            None => ovr,
            Some(exp) if now < exp => ovr,
            Some(_) => default_limit,
        },
        None => default_limit,
    }
}

/// Computes signed available capacity: `balance + effective_limit - reserved_outgoing`.
///
/// The result may be negative (for example, when an account is over its limit after a
/// limit reduction). Returns `None` if the exact mathematical result does not fit in `i64`.
pub fn available_capacity(
    balance: i64,
    effective_limit: i64,
    reserved_outgoing: i64,
) -> Option<i64> {
    let exact = i128::from(balance) + i128::from(effective_limit) - i128::from(reserved_outgoing);
    i64::try_from(exact).ok()
}

/// Computes the projected signed available capacity after adding `additional_reservations`
/// to `existing_reserved`: `balance + effective_limit - existing_reserved - additional_reservations`.
///
/// Returns `None` if the exact mathematical result does not fit in `i64`.
pub fn projected_available_after_reservations(
    balance: i64,
    effective_limit: i64,
    existing_reserved: i64,
    additional_reservations: i64,
) -> Option<i64> {
    let exact = i128::from(balance) + i128::from(effective_limit)
        - i128::from(existing_reserved)
        - i128::from(additional_reservations);
    i64::try_from(exact).ok()
}

/// Checks LED-5 payer credit capacity for a prospective debit of `amount` on `payer`
/// (matching Go's `checkCapacity` in `internal/service/posting.go`).
///
/// - System accounts (`is_system == true`) are exempt from credit limits.
/// - Non-system accounts must satisfy `payer_balance - amount >= -effective_limit`.
/// - Does NOT subtract proposal reservations (posting checks actual balance only).
/// - For full `postTx` checks including `±MAX_BALANCE` bounds on both payer and payee,
///   use [`check_posting_capacity`].
pub fn check_capacity(
    payer_balance: i64,
    effective_limit: i64,
    amount: i64,
    is_system: bool,
) -> Result<(), CapacityError> {
    if amount <= 0 {
        return Err(CapacityError::NonPositiveAmount);
    }
    if is_system {
        return Ok(());
    }
    let next = i128::from(payer_balance) - i128::from(amount);
    if next < i128::from(i64::MIN) || next > i128::from(i64::MAX) {
        return Err(CapacityError::InsufficientCredit { available: 0 });
    }
    if next < -i128::from(effective_limit) {
        let raw_avail = i128::from(payer_balance) + i128::from(effective_limit);
        let clamped = raw_avail.clamp(0, i128::from(i64::MAX)) as i64;
        return Err(CapacityError::InsufficientCredit { available: clamped });
    }
    Ok(())
}

/// Evaluates all posting arithmetic guards in exact `postTx` precedence order
/// (`internal/service/posting.go` and `docs/protocols/capacity-model.json`):
///
/// 1. `amount > 0`
/// 2. Payer balance bound: `-MAX_BALANCE <= payer_balance - amount <= MAX_BALANCE` (system accounts included)
/// 3. Payee balance bound: `-MAX_BALANCE <= payee_balance + amount <= MAX_BALANCE` (system accounts included;
///    allows incoming credit recovery on an over-limit payee!)
/// 4. Non-system payer LED-5 credit limit: `payer_balance - amount >= -payer_effective_limit`
///    (system payer exempt from this guard only)
pub fn check_posting_capacity(
    payer_balance: i64,
    payee_balance: i64,
    payer_effective_limit: i64,
    amount: i64,
    payer_is_system: bool,
) -> Result<(), CapacityError> {
    if amount <= 0 {
        return Err(CapacityError::NonPositiveAmount);
    }
    let neg_amount = amount
        .checked_neg()
        .ok_or(CapacityError::PayerBalanceBound)?;
    if add_bounded(payer_balance, neg_amount).is_none() {
        return Err(CapacityError::PayerBalanceBound);
    }
    if add_bounded(payee_balance, amount).is_none() {
        return Err(CapacityError::PayeeBalanceBound);
    }
    check_capacity(
        payer_balance,
        payer_effective_limit,
        amount,
        payer_is_system,
    )
}

/// Typed input matching the CPS-004 portable capacity profile (`docs/protocols/capacity-model.json`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CapacityProfileInput {
    /// Payer current cached balance.
    pub balance: i64,
    /// Payee current cached balance.
    pub payee_balance: i64,
    /// Network default credit limit magnitude.
    pub default_limit: i64,
    /// Optional account credit limit override.
    pub limit_override: Option<i64>,
    /// Optional expiry tick for `limit_override`.
    pub expiry: Option<i64>,
    /// Current evaluation tick.
    pub now: i64,
    /// Sum of active outgoing reservations on the payer.
    pub reserved: i64,
    /// Proposed or posted transfer amount (must be positive).
    pub amount: i64,
    /// Sum of existing open requests from the same proposer to this payer.
    pub request_sum: i64,
    /// Proposal direction (`pay` or `request`).
    pub direction: ProposalDirection,
    /// Whether the payer is the network system account.
    pub system: bool,
}

/// Typed output matching the CPS-004 portable capacity profile (`docs/protocols/capacity-model.json`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CapacityProfileOutput {
    /// Effective credit limit in force at `now`.
    pub limit: i64,
    /// Signed available capacity (`balance + limit - reserved`).
    pub available: i64,
    /// Exposure needed for proposal admission (`amount`, or `amount + request_sum` for requests).
    pub need: i64,
    /// Whether the proposal arithmetic predicate `available >= need` holds.
    pub proposal: bool,
    /// First failing posting guard (or [`PostingOutcome::Allow`]).
    pub posting: PostingOutcome,
}

/// Evaluates a [`CapacityProfileInput`] according to `docs/protocols/capacity-model.json`.
pub fn evaluate_capacity_profile(
    input: &CapacityProfileInput,
) -> Result<CapacityProfileOutput, CapacityError> {
    if input.amount <= 0 {
        return Err(CapacityError::NonPositiveAmount);
    }
    let limit = effective_limit(
        input.default_limit,
        input.limit_override,
        input.expiry,
        input.now,
    );
    let available = available_capacity(input.balance, limit, input.reserved)
        .ok_or(CapacityError::ArithmeticOverflow)?;
    let extra = match input.direction {
        ProposalDirection::Pay => 0,
        ProposalDirection::Request => input.request_sum,
    };
    let need = input
        .amount
        .checked_add(extra)
        .ok_or(CapacityError::ArithmeticOverflow)?;
    let posting = match check_posting_capacity(
        input.balance,
        input.payee_balance,
        limit,
        input.amount,
        input.system,
    ) {
        Ok(()) => PostingOutcome::Allow,
        Err(CapacityError::PayerBalanceBound) => PostingOutcome::PayerBound,
        Err(CapacityError::PayeeBalanceBound) => PostingOutcome::PayeeBound,
        Err(CapacityError::InsufficientCredit { .. }) => PostingOutcome::Credit,
        Err(e) => return Err(e),
    };
    Ok(CapacityProfileOutput {
        limit,
        available,
        need,
        proposal: available >= need,
        posting,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::money::MAX_BALANCE;
    use alloc::string::ToString;

    #[test]
    fn capacity_error_is_core_error() {
        let errors = [
            CapacityError::NonPositiveAmount,
            CapacityError::ArithmeticOverflow,
            CapacityError::PayerBalanceBound,
            CapacityError::PayeeBalanceBound,
            CapacityError::InsufficientCredit { available: 0 },
        ];
        for e in errors {
            let dyn_err: &dyn core::error::Error = &e;
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn sql_reservations_require_live_payer_consent_in_the_same_network() {
        let valid = ReservationRow {
            network_id: "network",
            payer_account_id: "account",
            payer_member_id: Some("payer"),
            created_by: "payer",
            status: TxStatus::Proposed,
            kind: TxKind::Trade,
            expires_at_ms: Some(11),
            amount: 7,
        };
        let rows = [
            valid,
            ReservationRow { amount: 2, ..valid },
            ReservationRow {
                network_id: "other",
                ..valid
            },
            ReservationRow {
                payer_account_id: "other",
                ..valid
            },
            ReservationRow {
                payer_member_id: None,
                ..valid
            },
            ReservationRow {
                created_by: "payee",
                ..valid
            },
            ReservationRow {
                kind: TxKind::Reversal,
                ..valid
            },
            ReservationRow {
                status: TxStatus::Cancelled,
                ..valid
            },
            ReservationRow {
                expires_at_ms: None,
                ..valid
            },
            ReservationRow {
                expires_at_ms: Some(10),
                ..valid
            },
        ];
        assert_eq!(reserved_outgoing_sql(rows, "network", "account", 10), Ok(9));
        assert_eq!(reserved_outgoing_sql(rows, "network", "account", 11), Ok(0));
        assert_eq!(
            reserved_outgoing_sql(
                [
                    valid,
                    ReservationRow {
                        amount: i64::MAX,
                        ..valid
                    }
                ],
                "network",
                "account",
                10
            ),
            Err(CapacityError::ArithmeticOverflow)
        );
    }

    #[test]
    fn effective_limit_override_and_expiry_boundary() {
        assert_eq!(effective_limit(100, None, None, 0), 100);
        assert_eq!(effective_limit(100, None, Some(10), 0), 100);
        assert_eq!(effective_limit(100, Some(200), None, 0), 200);
        assert_eq!(effective_limit(100, Some(200), Some(1), 0), 200);
        assert_eq!(effective_limit(100, Some(200), Some(0), 0), 100);
        assert_eq!(effective_limit(100, Some(200), Some(-1), 0), 100);
    }

    #[test]
    fn over_limit_incoming_credit_recovery_allowed() {
        // Payee is over-limit (balance -120, limit 100), payer has plenty of room.
        assert_eq!(check_posting_capacity(0, -120, 100, 1, false), Ok(()));
        // Over-limit account cannot debit further.
        assert_eq!(
            check_posting_capacity(-120, 0, 100, 1, false),
            Err(CapacityError::InsufficientCredit { available: 0 })
        );
    }

    #[test]
    fn system_account_exempt_from_limit_not_max_balance() {
        assert_eq!(check_posting_capacity(0, 0, 0, 1, true), Ok(()));
        assert_eq!(
            check_posting_capacity(-MAX_BALANCE, MAX_BALANCE, 0, 1, true),
            Err(CapacityError::PayerBalanceBound)
        );
        assert_eq!(
            check_posting_capacity(0, MAX_BALANCE, 0, 1, true),
            Err(CapacityError::PayeeBalanceBound)
        );
        assert_eq!(
            check_posting_capacity(-MAX_BALANCE + 1, MAX_BALANCE - 1, 0, 1, true),
            Ok(())
        );
    }

    #[test]
    fn projected_available_after_reservations_tracks_delta() {
        assert_eq!(
            projected_available_after_reservations(50, 100, 30, 40),
            Some(80)
        );
        assert_eq!(
            projected_available_after_reservations(-120, 100, 0, 10),
            Some(-30)
        );
    }
}
