//! CPS-017 §3.1 stable codes for every [`LedgerError`] the kernel can return.
use circula_core::{LedgerError, StateError};

#[test]
fn every_ledger_error_has_its_cps017_code() {
    let id = || String::from("id");
    for (error, code) in [
        (LedgerError::Validation("x"), "validation-failed"),
        (LedgerError::DuplicateAccount(id()), "conflict"),
        (LedgerError::AccountNotFound(id()), "not-found"),
        (
            LedgerError::AccountInactive(id()),
            "counterparty-not-active",
        ),
        (LedgerError::TransactionNotFound(id()), "not-found"),
        // Go refuses this as an invalid counterparty_id field.
        (LedgerError::SelfTransfer, "validation-failed"),
        (
            LedgerError::AmountExceedsPolicy {
                amount: 2,
                max_tx_amount: 1,
            },
            "amount-exceeds-policy",
        ),
        (LedgerError::Forbidden("x"), "forbidden"),
        (LedgerError::TermsRequired, "terms-acceptance-required"),
        (LedgerError::NetworkFrozen, "network-frozen"),
        (LedgerError::TradingSuspended, "invalid-transaction-state"),
        (LedgerError::RateLimited("x"), "rate-limited"),
        (LedgerError::AuditFailed, "internal-error"),
        (
            LedgerError::IdempotencyKeyRequired,
            "idempotency-key-required",
        ),
        (LedgerError::IdempotencyKeyReused, "idempotency-key-reused"),
        (LedgerError::ProposalExpired, "invalid-transaction-state"),
        (
            LedgerError::InsufficientCredit { available: 0 },
            "insufficient-available-credit",
        ),
        (LedgerError::CreditProjectionOverflow, "internal-error"),
        // CPS-002 §6.2 step 2: a balance bound is validation, not credit.
        (LedgerError::BalanceBoundExceeded, "validation-failed"),
        (
            LedgerError::InvalidState(StateError::UnknownStatus),
            "invalid-transaction-state",
        ),
        (
            LedgerError::ReversalNotAllowed("x"),
            "invalid-transaction-state",
        ),
        (
            LedgerError::InvalidReversalAmount {
                requested: 2,
                remaining: 1,
            },
            "validation-failed",
        ),
    ] {
        assert_eq!(error.code(), code, "{error:?}");
    }
}

/// `core::error::Error` is implemented with and without the `std` feature.
#[test]
fn ledger_error_is_a_core_error() {
    let error: &dyn core::error::Error = &LedgerError::SelfTransfer;
    assert_eq!(error.to_string(), "cannot transfer to the same account");
}

/// CPS-002 §10.1(2): capacity arithmetic overflow maps to internal-error, not validation.
#[test]
fn capacity_arithmetic_overflow_maps_to_credit_projection_overflow() {
    use circula_core::CapacityError;

    let mapped = LedgerError::from(CapacityError::ArithmeticOverflow);
    assert_eq!(mapped, LedgerError::CreditProjectionOverflow);
    assert_eq!(mapped.code(), "internal-error");

    assert_eq!(
        LedgerError::from(CapacityError::NonPositiveAmount).code(),
        "validation-failed"
    );
    assert_eq!(
        LedgerError::from(CapacityError::PayerBalanceBound),
        LedgerError::BalanceBoundExceeded
    );
    assert_eq!(
        LedgerError::from(CapacityError::PayeeBalanceBound),
        LedgerError::BalanceBoundExceeded
    );
    assert_eq!(
        LedgerError::from(CapacityError::InsufficientCredit { available: 42 }),
        LedgerError::InsufficientCredit { available: 42 }
    );
}
