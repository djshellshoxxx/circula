//! CPS-002 §5.2, §5.3 and §10.1: proposal capacity and exposure.
use circula_core::{
    AcceptTransferRequest, AccountState, LedgerConfig, LedgerError, LedgerKernel,
    ProposeTransferRequest,
};

fn kernel() -> LedgerKernel {
    let mut kernel = LedgerKernel::new(LedgerConfig {
        default_credit_limit: 100,
        decimals: 0,
        max_tx_amount: None,
    })
    .unwrap();
    for account in ["alice", "bob", "carol"] {
        kernel
            .create_account(account, false, AccountState::Active)
            .unwrap();
    }
    kernel
        .create_account("system", true, AccountState::Active)
        .unwrap();
    kernel
}

/// The proposer is always the first account named.
fn pay(payer: &str, payee: &str, amount: i64, key: &str) -> ProposeTransferRequest {
    ProposeTransferRequest {
        proposer_account_id: payer.into(),
        payer_account_id: payer.into(),
        payee_account_id: payee.into(),
        amount,
        idempotency_key: key.into(),
        now: 0,
        expires_at: Some(100),
        note: None,
    }
}

fn request(payee: &str, payer: &str, amount: i64, key: &str) -> ProposeTransferRequest {
    ProposeTransferRequest {
        proposer_account_id: payee.into(),
        ..pay(payer, payee, amount, key)
    }
}

/// §10.1 item 2: no representable availability covers an overflowing exposure.
#[test]
fn request_exposure_overflow_is_insufficient_credit() {
    let mut kernel = kernel();
    kernel
        .propose_transfer(request("bob", "alice", 40, "r1"))
        .unwrap();
    let before = kernel.clone();
    assert_eq!(
        kernel.propose_transfer(request("bob", "alice", i64::MAX, "r2")),
        Err(LedgerError::InsufficientCredit { available: 100 })
    );
    assert_eq!(kernel, before);
}

/// §10.1 item 2: an unrepresentable availability is an internal error.
#[test]
fn unrepresentable_availability_is_an_internal_error() {
    let mut kernel = kernel();
    let tx = kernel
        .propose_transfer(pay("system", "alice", 200, "p1"))
        .unwrap();
    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: tx.id,
            actor_account_id: "alice".into(),
            idempotency_key: "a1".into(),
            now: 0,
        })
        .unwrap();
    kernel
        .propose_transfer(pay("system", "alice", i64::MAX, "p2"))
        .unwrap();
    // -200 + 100 - (2^63 - 1) does not fit in i64.
    let error = kernel.available_balance("system", 0).unwrap_err();
    assert_eq!(error.code(), "internal-error");
}
