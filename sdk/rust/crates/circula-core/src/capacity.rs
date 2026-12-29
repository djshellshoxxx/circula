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
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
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

/// Transaction fields used by CPS-002 / CPS-004 `PendingIncoming` (`awaiting_from_others_minor`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PendingIncomingRow<'a> {
    /// Transaction network.
    pub network_id: &'a str,
    /// Account to be credited.
    pub payee_account_id: &'a str,
    /// Current transaction state.
    pub status: TxStatus,
    /// Transaction kind.
    pub kind: TxKind,
    /// Exclusive expiry in Unix milliseconds.
    pub expires_at_ms: Option<i64>,
    /// Transaction amount in minor units.
    pub amount: i64,
}

/// Compute CPS-002 / CPS-004 `PendingIncoming` (`awaiting_from_others_minor`) over a
/// consistent snapshot of transaction rows, matching `PendingIncoming` in
/// `internal/store/sqlite_account.go` (`network_id = ? AND payee_account_id = ? AND
/// status = 'proposed' AND kind = 'trade' AND expires_at > ?`).
///
/// SQL `NULL` never satisfies the strict expiry comparison. Pending incoming amounts
/// are displayed separately and MUST NOT increase available credit. Accepts validated
/// store rows; callers must propagate read errors rather than passing a partial snapshot.
pub fn pending_incoming_sql<'a>(
    rows: impl IntoIterator<Item = PendingIncomingRow<'a>>,
    network_id: &str,
    payee_account_id: &str,
    now_ms: i64,
) -> Result<i64, CapacityError> {
    rows.into_iter()
        .filter(|row| {
            row.network_id == network_id
                && row.payee_account_id == payee_account_id
                && row.status == TxStatus::Proposed
                && row.kind == TxKind::Trade
                && row.expires_at_ms.is_some_and(|expiry| expiry > now_ms)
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
    /// Stable machine-readable Circula error code (CPS-004, CPS-017 §3.1).
    pub const fn code(self) -> &'static str {
        match self {
            Self::NonPositiveAmount | Self::PayerBalanceBound | Self::PayeeBalanceBound => {
                "validation-failed"
            }
            Self::InsufficientCredit { .. } => "insufficient-available-credit",
            Self::ArithmeticOverflow => "internal-error",
        }
    }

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

    mod props {
        use super::*;
        use crate::money::MAX_POLICY_AMOUNT;
        use alloc::vec::Vec;
        use proptest::prelude::*;

        fn arb_tx_status() -> impl Strategy<Value = TxStatus> {
            prop_oneof![
                Just(TxStatus::Proposed),
                Just(TxStatus::Completed),
                Just(TxStatus::Cancelled),
                Just(TxStatus::Declined),
                Just(TxStatus::Expired),
                Just(TxStatus::Disputed),
                Just(TxStatus::Reversed),
            ]
        }

        fn arb_tx_kind() -> impl Strategy<Value = TxKind> {
            prop_oneof![
                Just(TxKind::Trade),
                Just(TxKind::Reversal),
                Just(TxKind::Adjustment),
                Just(TxKind::Grant),
            ]
        }

        fn arb_extreme_i64() -> impl Strategy<Value = i64> {
            prop_oneof![
                2 => -MAX_BALANCE..=MAX_BALANCE,
                2 => (i64::MAX - 10_000)..=i64::MAX,
                2 => i64::MIN..=(i64::MIN + 10_000),
                2 => -1_000_i64..=1_000_i64,
                1 => any::<i64>(),
            ]
        }

        fn arb_nonneg_with_extremes() -> impl Strategy<Value = i64> {
            prop_oneof![
                2 => 0_i64..=20_000_i64,
                2 => (MAX_POLICY_AMOUNT - 10_000)..=MAX_POLICY_AMOUNT,
                2 => (i64::MAX - 10_000)..=i64::MAX,
                1 => 0_i64..=i64::MAX,
            ]
        }

        fn arb_balance_near_bounds() -> impl Strategy<Value = i64> {
            prop_oneof![
                2 => (-MAX_BALANCE)..=(-MAX_BALANCE + 10_000),
                2 => (MAX_BALANCE - 10_000)..=MAX_BALANCE,
                2 => (-MAX_POLICY_AMOUNT)..=MAX_POLICY_AMOUNT,
                2 => -1_000_i64..=1_000_i64,
                1 => -MAX_BALANCE..=MAX_BALANCE,
            ]
        }

        fn arb_positive_amount_biased() -> impl Strategy<Value = i64> {
            prop_oneof![
                3 => 1_i64..=20_000_i64,
                2 => (MAX_POLICY_AMOUNT - 10_000)..=MAX_POLICY_AMOUNT,
                1 => 1_i64..=MAX_POLICY_AMOUNT,
            ]
        }

        fn arb_limit_biased() -> impl Strategy<Value = i64> {
            prop_oneof![
                1 => Just(0_i64),
                3 => 1_i64..=20_000_i64,
                2 => (MAX_POLICY_AMOUNT - 10_000)..=MAX_POLICY_AMOUNT,
                1 => 0_i64..=MAX_POLICY_AMOUNT,
            ]
        }

        proptest! {
            #[test]
            fn prop_effective_limit_expiry_boundary_and_monotonicity(
                default_limit in 0_i64..=MAX_POLICY_AMOUNT,
                override_limit in 0_i64..=MAX_POLICY_AMOUNT,
                expiry in -1_000_000_i64..=1_000_000_i64,
                delta_before in 1_i64..=1_000_000_i64,
                delta_after in 1_i64..=1_000_000_i64,
                t1 in -1_000_000_i64..=1_000_000_i64,
                t2 in -1_000_000_i64..=1_000_000_i64,
            ) {
                // Absent override always yields default regardless of expiry or clock.
                prop_assert_eq!(effective_limit(default_limit, None, None, t1), default_limit);
                prop_assert_eq!(effective_limit(default_limit, None, Some(expiry), t1), default_limit);

                // Perpetual override (no expiry) always yields override regardless of clock.
                prop_assert_eq!(effective_limit(default_limit, Some(override_limit), None, t1), override_limit);
                prop_assert_eq!(effective_limit(default_limit, Some(override_limit), None, t2), override_limit);

                // Timed override holds strictly before expiry and reverts at and after expiry.
                let before_exact = expiry - 1;
                let before_earlier = expiry - delta_before;
                let after_exact = expiry + 1;
                let after_later = expiry + delta_after;

                prop_assert_eq!(effective_limit(default_limit, Some(override_limit), Some(expiry), before_earlier), override_limit);
                prop_assert_eq!(effective_limit(default_limit, Some(override_limit), Some(expiry), before_exact), override_limit);
                prop_assert_eq!(effective_limit(default_limit, Some(override_limit), Some(expiry), expiry), default_limit);
                prop_assert_eq!(effective_limit(default_limit, Some(override_limit), Some(expiry), after_exact), default_limit);
                prop_assert_eq!(effective_limit(default_limit, Some(override_limit), Some(expiry), after_later), default_limit);

                // Advancing time is monotonic: a raised override never increases upon expiry,
                // and a lowered override never decreases upon expiry.
                let (earlier, later) = if t1 <= t2 { (t1, t2) } else { (t2, t1) };
                let lim_earlier = effective_limit(default_limit, Some(override_limit), Some(expiry), earlier);
                let lim_later = effective_limit(default_limit, Some(override_limit), Some(expiry), later);
                if override_limit >= default_limit {
                    prop_assert!(lim_later <= lim_earlier);
                } else {
                    prop_assert!(lim_later >= lim_earlier);
                }
            }

            #[test]
            fn prop_available_and_projected_match_i128(
                balance in arb_extreme_i64(),
                limit in arb_nonneg_with_extremes(),
                reserved in arb_nonneg_with_extremes(),
                additional in arb_nonneg_with_extremes(),
            ) {
                let exact_avail = i128::from(balance) + i128::from(limit) - i128::from(reserved);
                let got_avail = available_capacity(balance, limit, reserved);
                let want_avail = i64::try_from(exact_avail).ok();
                prop_assert_eq!(got_avail, want_avail);

                let exact_proj = exact_avail - i128::from(additional);
                let got_proj = projected_available_after_reservations(balance, limit, reserved, additional);
                let want_proj = i64::try_from(exact_proj).ok();
                prop_assert_eq!(got_proj, want_proj);

                if let (Some(a), Some(p)) = (got_avail, got_proj) {
                    prop_assert_eq!(i128::from(a) - i128::from(additional), i128::from(p));
                }
            }

            #[test]
            fn prop_posting_capacity_precedence_and_system_exemption(
                payer_bal in arb_balance_near_bounds(),
                payee_bal in arb_balance_near_bounds(),
                limit in arb_limit_biased(),
                amount in arb_positive_amount_biased(),
                is_system in any::<bool>(),
            ) {
                let res = check_posting_capacity(payer_bal, payee_bal, limit, amount, is_system);
                let payer_next = i128::from(payer_bal) - i128::from(amount);
                let payee_next = i128::from(payee_bal) + i128::from(amount);
                let bound = i128::from(MAX_BALANCE);

                if payer_next < -bound || payer_next > bound {
                    prop_assert_eq!(res, Err(CapacityError::PayerBalanceBound));
                } else if payee_next < -bound || payee_next > bound {
                    prop_assert_eq!(res, Err(CapacityError::PayeeBalanceBound));
                } else if !is_system && payer_next < -i128::from(limit) {
                    let expected_avail = (i128::from(payer_bal) + i128::from(limit))
                        .clamp(0, i128::from(i64::MAX)) as i64;
                    prop_assert_eq!(
                        res,
                        Err(CapacityError::InsufficientCredit { available: expected_avail })
                    );
                } else {
                    prop_assert_eq!(res, Ok(()));
                }
            }

            #[test]
            fn prop_pending_incoming_sql_exact_predicate_and_monotonicity(
                now_ms in -50_i64..=50_i64,
                entries in prop::collection::vec(
                    (
                        any::<bool>(),
                        any::<bool>(),
                        arb_tx_status(),
                        arb_tx_kind(),
                        prop::option::of(-60_i64..=60_i64),
                        1_i64..=100_000_i64,
                    ),
                    0..24,
                ),
            ) {
                let rows: Vec<PendingIncomingRow<'static>> = entries
                    .iter()
                    .map(|&(same_net, same_payee, status, kind, expires_at_ms, amount)| {
                        PendingIncomingRow {
                            network_id: if same_net { "net-1" } else { "net-2" },
                            payee_account_id: if same_payee { "acc-target" } else { "acc-other" },
                            status,
                            kind,
                            expires_at_ms,
                            amount,
                        }
                    })
                    .collect();

                let expected: i64 = rows
                    .iter()
                    .filter(|r| {
                        r.network_id == "net-1"
                            && r.payee_account_id == "acc-target"
                            && r.status == TxStatus::Proposed
                            && r.kind == TxKind::Trade
                            && r.expires_at_ms.is_some_and(|exp| exp > now_ms)
                    })
                    .map(|r| r.amount)
                    .sum();

                let got = pending_incoming_sql(rows.iter().copied(), "net-1", "acc-target", now_ms);
                prop_assert_eq!(got, Ok(expected));
                // Pending incoming never increases when advancing `now_ms`.
                let later = pending_incoming_sql(rows, "net-1", "acc-target", now_ms + 1).unwrap();
                prop_assert!(later <= expected);
            }

            #[test]
            fn prop_reserved_outgoing_sql_exact_predicate_and_excludes_unconsented(
                now_ms in -50_i64..=50_i64,
                entries in prop::collection::vec(
                    (
                        any::<bool>(),
                        any::<bool>(),
                        prop_oneof![Just(None), Just(Some("mem-payer")), Just(Some("mem-other"))],
                        any::<bool>(),
                        arb_tx_status(),
                        arb_tx_kind(),
                        prop::option::of(-60_i64..=60_i64),
                        1_i64..=100_000_i64,
                    ),
                    0..24,
                ),
            ) {
                let rows: Vec<ReservationRow<'static>> = entries
                    .iter()
                    .map(|&(same_net, same_payer, payer_member, payer_created, status, kind, expires_at_ms, amount)| {
                        ReservationRow {
                            network_id: if same_net { "net-1" } else { "net-2" },
                            payer_account_id: if same_payer { "acc-payer" } else { "acc-other" },
                            payer_member_id: payer_member,
                            created_by: if payer_created { "mem-payer" } else { "mem-payee" },
                            status,
                            kind,
                            expires_at_ms,
                            amount,
                        }
                    })
                    .collect();

                let expected: i64 = rows
                    .iter()
                    .filter(|r| {
                        r.network_id == "net-1"
                            && r.payer_account_id == "acc-payer"
                            && r.status == TxStatus::Proposed
                            && r.kind == TxKind::Trade
                            && r.expires_at_ms.is_some_and(|exp| exp > now_ms)
                            && r.payer_member_id == Some(r.created_by)
                    })
                    .map(|r| r.amount)
                    .sum();

                let got = reserved_outgoing_sql(rows.iter().copied(), "net-1", "acc-payer", now_ms);
                prop_assert_eq!(got, Ok(expected));
                let later = reserved_outgoing_sql(rows, "net-1", "acc-payer", now_ms + 1).unwrap();
                prop_assert!(later <= expected);
            }
        }
    }
}
