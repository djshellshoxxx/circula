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

/// §5.2 predicate 2: a request the member made is not their own outgoing payment.
#[test]
fn own_requests_do_not_reserve_the_requester() {
    let mut kernel = kernel();
    kernel
        .propose_transfer(request("bob", "alice", 40, "r"))
        .unwrap();
    assert_eq!(kernel.reserved_outgoing("bob", 0), 0);
    assert_eq!(kernel.available_balance("bob", 0), Ok(100));
}

/// §5.2 predicate 6: only payments the payer proposed reserve their credit.
#[test]
fn only_the_payers_own_proposals_reserve_credit() {
    let mut kernel = kernel();
    kernel
        .propose_transfer(request("bob", "alice", 40, "r"))
        .unwrap();
    assert_eq!(kernel.reserved_outgoing("alice", 0), 0);
    kernel
        .propose_transfer(pay("alice", "bob", 30, "p"))
        .unwrap();
    assert_eq!(kernel.reserved_outgoing("alice", 0), 30);
    // The expiry instant itself is already expired.
    assert_eq!(kernel.reserved_outgoing("alice", 99), 30);
    assert_eq!(kernel.reserved_outgoing("alice", 100), 0);
}

/// §5.3 item 3: exposure sums the proposer's own live requests to this payer.
/// Alice has 40 left after her payment, so any over-counting refuses Bob's 40.
#[test]
fn request_exposure_counts_only_live_requests_from_proposer_to_payer() {
    let mut kernel = kernel();
    for proposal in [
        pay("alice", "bob", 60, "alice-pays-bob"),
        request("bob", "carol", 25, "bob-asks-carol"),
        request("carol", "alice", 25, "carol-asks-alice"),
        pay("bob", "alice", 25, "bob-pays-alice"),
    ] {
        kernel.propose_transfer(proposal).unwrap();
    }
    let withdrawn = kernel
        .propose_transfer(request("bob", "alice", 25, "withdrawn"))
        .unwrap();
    kernel.cancel_transfer(&withdrawn.id, "bob").unwrap();
    kernel
        .propose_transfer(request("bob", "alice", 40, "first"))
        .unwrap();
    // The one that does count.
    assert_eq!(
        kernel.propose_transfer(request("bob", "alice", 1, "second")),
        Err(LedgerError::InsufficientCredit { available: 40 })
    );
    // At their expiry neither the reservation nor the exposure remains.
    kernel
        .propose_transfer(ProposeTransferRequest {
            now: 100,
            expires_at: Some(200),
            ..request("bob", "alice", 100, "third")
        })
        .unwrap();
}
