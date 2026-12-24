//! CPS-002 §4.1 and §7.1, CPS-017 §5.3: leaving a proposal by decline or cancel.
use circula_core::ledger::ExitTransferRequest;
use circula_core::{
    AcceptTransferRequest, AccountState, LedgerConfig, LedgerError, LedgerKernel,
    ProposeTransferRequest, Transaction, TxStatus,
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

fn exit(tx: &str, actor: &str, key: &str, now: i64) -> ExitTransferRequest {
    ExitTransferRequest {
        tx_id: tx.into(),
        actor_account_id: actor.into(),
        idempotency_key: key.into(),
        now,
    }
}

type Exit = fn(&mut LedgerKernel, ExitTransferRequest) -> Result<Transaction, LedgerError>;

/// Each keyed command with the party allowed to use it and its result.
const EXITS: [(Exit, &str, TxStatus); 2] = [
    (
        LedgerKernel::decline_transfer_keyed,
        "bob",
        TxStatus::Declined,
    ),
    (
        LedgerKernel::cancel_transfer_keyed,
        "alice",
        TxStatus::Cancelled,
    ),
];

#[test]
fn keyed_exit_replays_and_refuses_a_changed_request() {
    for (run, actor, status) in EXITS {
        let (mut kernel, id) = proposal();
        let other = propose(&mut kernel, "p2");
        let done = run(&mut kernel, exit(&id, actor, "k", 10)).unwrap();
        assert_eq!(done.status, status);
        assert_eq!(kernel.transaction(&id), Some(&done));
        assert!(kernel.entries().is_empty());

        let before = kernel.clone();
        assert_eq!(run(&mut kernel, exit(&id, actor, "k", 500)), Ok(done));
        assert_eq!(
            run(&mut kernel, exit(&other, actor, "k", 500)),
            Err(LedgerError::IdempotencyKeyReused)
        );
        // A fresh key is a new command against a finished trade.
        assert_eq!(
            run(&mut kernel, exit(&id, actor, "k2", 500))
                .unwrap_err()
                .code(),
            "invalid-transaction-state"
        );
        assert_eq!(kernel, before);

        // The record lives for exactly the TTL and a replay does not extend it.
        assert!(run(&mut kernel, exit(&id, actor, "k", 1_009)).is_ok());
        assert_eq!(
            run(&mut kernel, exit(&other, actor, "k", 1_010))
                .unwrap()
                .status,
            status
        );
    }
}

#[test]
fn refused_keyed_exit_leaves_the_key_free() {
    for (run, actor, status) in EXITS {
        let (mut kernel, id) = proposal();
        let before = kernel.clone();
        let wrong_party = if actor == "bob" { "alice" } else { "bob" };
        for (request, code) in [
            (exit(&id, actor, "", 1), "idempotency-key-required"),
            (exit(&id, actor, &"k".repeat(256), 1), "validation-failed"),
            (exit("tx-999999", actor, "k", 1), "not-found"),
            (exit(&id, "carol", "k", 1), "not-found"),
            (exit(&id, wrong_party, "k", 1), "forbidden"),
        ] {
            assert_eq!(run(&mut kernel, request).unwrap_err().code(), code);
            assert_eq!(kernel, before);
        }
        assert_eq!(
            run(&mut kernel, exit(&id, actor, "k", 1)).unwrap().status,
            status
        );
    }
}

/// §7.1: the key scope includes both the actor and the operation.
#[test]
fn keyed_exits_do_not_share_keys_across_actors_or_operations() {
    let (mut kernel, first) = proposal();
    let second = propose(&mut kernel, "p2");
    let third = propose(&mut kernel, "p3");
    let fourth = propose(&mut kernel, "p4");
    kernel
        .decline_transfer_keyed(exit(&first, "bob", "k", 1))
        .unwrap();
    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: second,
            actor_account_id: "bob".into(),
            idempotency_key: "k".into(),
            now: 1,
        })
        .unwrap();
    kernel
        .cancel_transfer_keyed(exit(&third, "alice", "k", 1))
        .unwrap();
    // Same actor and key as the cancel above, but a decline: it is executed.
    assert!(matches!(
        kernel.decline_transfer_keyed(exit(&fourth, "alice", "k", 1)),
        Err(LedgerError::Forbidden(_))
    ));
    // Nobody can read somebody else's result by guessing the key.
    assert_eq!(
        kernel.decline_transfer_keyed(exit(&first, "carol", "k", 1)),
        Err(LedgerError::TransactionNotFound(first))
    );
}

/// Request direction (`proposer == payee`): payee cancels, payer declines, and TTL expiry works.
#[test]
fn request_direction_keyed_exits_and_expiry() {
    let (mut kernel, _) = proposal();
    let req_tx = |k: &mut LedgerKernel, key: &str, expires_at: Option<i64>| {
        k.propose_transfer(ProposeTransferRequest {
            proposer_account_id: "bob".into(),
            payer_account_id: "alice".into(),
            payee_account_id: "bob".into(),
            amount: 25,
            idempotency_key: key.into(),
            now: 10,
            expires_at,
            note: None,
        })
        .unwrap()
        .id
    };

    // Payer (alice) declines Bob's request; Bob cannot decline his own request.
    let r1 = req_tx(&mut kernel, "req-1", Some(100));
    assert!(matches!(
        kernel.decline_transfer_keyed(exit(&r1, "bob", "d-bob", 20)),
        Err(LedgerError::Forbidden(_))
    ));
    let declined = kernel
        .decline_transfer_keyed(exit(&r1, "alice", "d-alice", 20))
        .unwrap();
    assert_eq!(declined.status, TxStatus::Declined);
    assert_eq!(
        kernel.decline_transfer_keyed(exit(&r1, "alice", "d-alice", 50)),
        Ok(declined)
    );

    // Payee (bob) cancels his own request; payer (alice) cannot cancel it.
    let r2 = req_tx(&mut kernel, "req-2", Some(100));
    assert!(matches!(
        kernel.cancel_transfer_keyed(exit(&r2, "alice", "c-alice", 20)),
        Err(LedgerError::Forbidden(_))
    ));
    let cancelled = kernel
        .cancel_transfer_keyed(exit(&r2, "bob", "c-bob", 20))
        .unwrap();
    assert_eq!(cancelled.status, TxStatus::Cancelled);

    // Expiry requires now >= expires_at.
    let r3 = req_tx(&mut kernel, "req-3", Some(100));
    assert_eq!(
        kernel.expire_transfer(&r3, 99).unwrap_err().code(),
        "validation-failed"
    );
    assert_eq!(
        kernel.expire_transfer(&r3, 100).unwrap().status,
        TxStatus::Expired
    );
    assert!(kernel.verify_ledger().ok);
}
