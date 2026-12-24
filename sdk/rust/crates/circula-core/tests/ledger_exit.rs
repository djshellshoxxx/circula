//! CPS-002 §4.1 and §7.1, CPS-017 §5.3: leaving a proposal by decline or cancel.
use circula_core::{
    AccountState, LedgerConfig, LedgerError, LedgerKernel, ProposeTransferRequest, TxStatus,
};

fn proposal() -> (LedgerKernel, String) {
    let mut kernel = LedgerKernel::with_idempotency_ttl(
        LedgerConfig {
            default_credit_limit: 100,
            decimals: 0,
            max_tx_amount: None,
        },
        1_000,
    )
    .unwrap();
    for account in ["alice", "bob", "carol"] {
        kernel
            .create_account(account, false, AccountState::Active)
            .unwrap();
    }
    let id = propose(&mut kernel, "p1");
    (kernel, id)
}

fn propose(kernel: &mut LedgerKernel, key: &str) -> String {
    kernel
        .propose_transfer(ProposeTransferRequest {
            proposer_account_id: "alice".into(),
            payer_account_id: "alice".into(),
            payee_account_id: "bob".into(),
            amount: 10,
            idempotency_key: key.into(),
            now: 0,
            expires_at: None,
            note: None,
        })
        .unwrap()
        .id
}

/// API-017: a stranger must not learn that somebody else's trade exists.
#[test]
fn non_party_exit_is_indistinguishable_from_a_missing_transaction() {
    let (mut kernel, id) = proposal();
    let before = kernel.clone();
    let hidden = Err(LedgerError::TransactionNotFound(id.clone()));
    let missing = Err(LedgerError::TransactionNotFound("tx-999999".into()));
    assert_eq!(kernel.decline_transfer(&id, "carol"), hidden);
    assert_eq!(kernel.decline_transfer("tx-999999", "carol"), missing);
    assert_eq!(kernel.cancel_transfer(&id, "carol"), hidden);
    assert_eq!(kernel.cancel_transfer("tx-999999", "carol"), missing);
    assert_eq!(kernel, before);
}

/// A party already knows the trade, so the wrong verb stays `forbidden`.
#[test]
fn party_using_the_wrong_verb_is_forbidden() {
    let (mut kernel, id) = proposal();
    let before = kernel.clone();
    assert!(matches!(
        kernel.decline_transfer(&id, "alice"),
        Err(LedgerError::Forbidden(_))
    ));
    assert!(matches!(
        kernel.cancel_transfer(&id, "bob"),
        Err(LedgerError::Forbidden(_))
    ));
    assert_eq!(kernel, before);
    assert_eq!(
        kernel.decline_transfer(&id, "bob").unwrap().status,
        TxStatus::Declined
    );
}
