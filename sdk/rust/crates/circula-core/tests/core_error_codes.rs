use circula_core::capacity::{
    pending_incoming_sql, CapacityError, PendingIncomingRow, PostingOutcome, ReservationRow,
};
use circula_core::dispute::{DecisionError, Participation, Role};
use circula_core::dual_control::{DualControl, InvalidAmount, Posting, PostingKind, Route};
use circula_core::export::{ExportError, ExportFormat, ExportScope, Principal, Projection};
use circula_core::money::{BalanceDirection, MinorWireError, MoneyError};
use circula_core::network_access::Refusal;
use circula_core::{MemberStatus, TxKind, TxStatus};

fn assert_core_error(err: &dyn core::error::Error, expected_display: &str) {
    assert_eq!(err.to_string(), expected_display);
    assert!(err.source().is_none());
}

#[test]
fn network_access_refusal_codes_and_preserved_display() {
    for (err, code, display) in [
        (
            Refusal::PasswordChangeRequired,
            "password-change-required",
            "password change required",
        ),
        (Refusal::Forbidden, "forbidden", "missing capability"),
        (Refusal::NotFound, "not-found", "not found"),
    ] {
        assert_eq!(err.code(), code);
        assert_core_error(&err, display);
    }
}

#[test]
fn capacity_error_codes_and_core_error() {
    let cases = [
        (
            CapacityError::NonPositiveAmount,
            "validation-failed",
            None,
            "amount must be greater than zero",
        ),
        (
            CapacityError::PayerBalanceBound,
            "validation-failed",
            Some(PostingOutcome::PayerBound),
            "amount overflows payer balance",
        ),
        (
            CapacityError::PayeeBalanceBound,
            "validation-failed",
            Some(PostingOutcome::PayeeBound),
            "amount overflows payee balance",
        ),
        (
            CapacityError::InsufficientCredit { available: 42 },
            "insufficient-available-credit",
            Some(PostingOutcome::Credit),
            "insufficient available credit (available: 42)",
        ),
        (
            CapacityError::ArithmeticOverflow,
            "internal-error",
            None,
            "capacity arithmetic overflow",
        ),
    ];
    for (err, code, outcome, display) in cases {
        assert_eq!(err.code(), code);
        assert_eq!(err.posting_outcome(), outcome);
        assert_core_error(&err, display);
    }
}

#[test]
fn dual_control_codes_route_helpers_and_preserved_display() {
    for (err, code, display) in [
        (
            InvalidAmount::Threshold,
            "validation-failed",
            "threshold outside policy range",
        ),
        (
            InvalidAmount::Command,
            "validation-failed",
            "amount outside positive policy range",
        ),
        (
            InvalidAmount::History,
            "validation-failed",
            "history posting outside positive policy range",
        ),
        (
            InvalidAmount::HistoryOverflow,
            "internal-error",
            "history totals exceed signed 64-bit storage",
        ),
    ] {
        assert_eq!(err.code(), code);
        assert_core_error(&err, display);
    }

    for (route, label, error_code) in [
        (Route::Pass, "pass", None),
        (Route::Pending, "pending", None),
        (
            Route::ApprovalRequired,
            "approval-required",
            Some("approval-required"),
        ),
        (
            Route::InvalidTransactionState,
            "invalid-transaction-state",
            Some("invalid-transaction-state"),
        ),
    ] {
        assert_eq!(route.as_str(), label);
        assert_eq!(route.error_code(), error_code);
    }

    // Verify ergonomic derives on Posting and DualControl.
    let dc = DualControl {
        threshold: 100,
        active_admins: 2,
    };
    assert_eq!(dc, dc.clone());
    assert!(!format!("{dc:?}").is_empty());

    let posting = Posting {
        kind: PostingKind::Credit,
        amount: 50,
        age_ms: 10,
        same_admin: true,
        same_network: true,
    };
    assert_eq!(posting, posting.clone());
    assert!(!format!("{posting:?}").is_empty());
}

#[test]
fn money_errors_and_direction_codes() {
    for err in [
        MoneyError::DecimalsOutOfRange,
        MoneyError::Required,
        MoneyError::NotANumber,
        MoneyError::TooManyDecimalPlaces,
        MoneyError::TooLarge,
    ] {
        assert_eq!(err.code(), "validation-failed");
        let dyn_err: &dyn core::error::Error = &err;
        assert!(!dyn_err.to_string().is_empty());
        assert!(dyn_err.source().is_none());
    }

    for err in [
        MinorWireError::Empty,
        MinorWireError::Whitespace,
        MinorWireError::InvalidSyntax,
        MinorWireError::LeadingZero,
        MinorWireError::NegativeZero,
        MinorWireError::NegativeNotAllowed,
        MinorWireError::ZeroNotAllowed,
        MinorWireError::OutOfRange,
    ] {
        assert_eq!(err.code(), "validation-failed");
        assert_eq!(err.field_code(), "invalid-amount");
        assert!(!err.detail().is_empty());
        assert_core_error(&err, err.detail());
    }

    for (dir, label) in [
        (BalanceDirection::InCredit, "in_credit"),
        (BalanceDirection::InDebt, "in_debt"),
        (BalanceDirection::Zero, "zero"),
    ] {
        assert_eq!(dir.as_str(), label);
        assert_eq!(dir.to_string(), label);
    }
}

#[test]
fn export_and_dispute_codes_projections_and_derives() {
    for (err, code) in [
        (ExportError::Forbidden, "forbidden"),
        (ExportError::NotFound, "not-found"),
        (ExportError::Unauthenticated, "unauthenticated"),
        (ExportError::RateLimited, "rate-limited"),
    ] {
        assert_eq!(err.code(), code);
        assert_core_error(&err, code);
    }

    for (proj, label) in [
        (Projection::Mine, "mine"),
        (Projection::Network, "network"),
        (Projection::ExcludeViewerSignals, "exclude-viewer-signals"),
        (Projection::OperatorFull, "operator-full"),
    ] {
        assert_eq!(proj.as_str(), label);
    }

    assert!(!format!("{:?}", ExportScope::Full).is_empty());
    assert!(!format!("{:?}", ExportFormat::Json).is_empty());
    assert!(!format!("{:?}", Principal::Member(MemberStatus::Active)).is_empty());

    for (err, code) in [
        (DecisionError::Forbidden, "forbidden"),
        (DecisionError::ValidationFailed, "validation-failed"),
        (DecisionError::InvalidState, "invalid-transaction-state"),
    ] {
        assert_eq!(err.code(), code);
        assert_core_error(&err, code);
    }

    assert!(!format!("{:?}", Role::Reviewer).is_empty());
    assert!(!format!("{:?}", Participation::OriginalReviewer).is_empty());
}

#[test]
fn reservation_row_derives_and_pending_incoming_sql() {
    let row = ReservationRow {
        network_id: "net-1",
        payer_account_id: "acc-1",
        payer_member_id: Some("mem-1"),
        created_by: "mem-1",
        status: TxStatus::Proposed,
        kind: TxKind::Trade,
        expires_at_ms: Some(100),
        amount: 25,
    };
    assert_eq!(row, row);
    assert!(!format!("{row:?}").is_empty());

    let valid = PendingIncomingRow {
        network_id: "net-1",
        payee_account_id: "acc-2",
        status: TxStatus::Proposed,
        kind: TxKind::Trade,
        expires_at_ms: Some(11),
        amount: 7,
    };
    assert_eq!(valid, valid);
    assert!(!format!("{valid:?}").is_empty());

    let rows = [
        valid,
        PendingIncomingRow { amount: 5, ..valid },
        PendingIncomingRow {
            network_id: "net-2",
            ..valid
        },
        PendingIncomingRow {
            payee_account_id: "acc-1",
            ..valid
        },
        PendingIncomingRow {
            status: TxStatus::Completed,
            ..valid
        },
        PendingIncomingRow {
            kind: TxKind::Reversal,
            ..valid
        },
        PendingIncomingRow {
            expires_at_ms: None,
            ..valid
        },
        PendingIncomingRow {
            expires_at_ms: Some(10),
            ..valid
        },
    ];
    assert_eq!(pending_incoming_sql(rows, "net-1", "acc-2", 10), Ok(12));
    assert_eq!(pending_incoming_sql(rows, "net-1", "acc-2", 11), Ok(0));
    assert_eq!(
        pending_incoming_sql(
            [
                valid,
                PendingIncomingRow {
                    amount: i64::MAX,
                    ..valid
                }
            ],
            "net-1",
            "acc-2",
            10,
        ),
        Err(CapacityError::ArithmeticOverflow)
    );
}
