use circula_core::{
    AcceptTransferRequest, AccountState, LedgerConfig, LedgerError, LedgerKernel,
    ProposeTransferRequest, Transaction,
};
use serde::Deserialize;

#[derive(Deserialize)]
struct Trace {
    source_schema: u32,
    default_credit_limit_minor: String,
    legacy_amount_minor: String,
    forward_amount_minor: String,
    proposal_tick_ms: i64,
    legacy_accept_tick_ms: i64,
    forward_accept_tick_ms: i64,
    proposal_expires_tick_ms: i64,
    retry_lifetime_ms: i64,
    migrated: Projection,
    settled: Projection,
}

#[derive(Deserialize)]
struct Projection {
    ledger_seq: u64,
    posted_status: circula_core::TxStatus,
    payer_balance_minor: String,
    payee_balance_minor: String,
    payer_reserved_minor: String,
    entries: usize,
    legacy_unverified_debits: usize,
    witnessed_debits: usize,
}

fn assert_projection(kernel: &LedgerKernel, tx: &Transaction, now: i64, expected: &Projection) {
    assert_eq!(tx.ledger_seq, Some(expected.ledger_seq));
    assert_eq!(tx.status, expected.posted_status);
    assert_eq!(
        kernel.account("payer").unwrap().balance.to_string(),
        expected.payer_balance_minor
    );
    assert_eq!(
        kernel.account("payee").unwrap().balance.to_string(),
        expected.payee_balance_minor
    );
    assert_eq!(
        kernel.reserved_outgoing("payer", now).to_string(),
        expected.payer_reserved_minor
    );
    assert_eq!(kernel.entries().len(), expected.entries);
    // The kernel creates both postings from genesis. SQLite migration 0024
    // cannot recover the inputs to the first debit's historical credit check.
    assert_eq!(
        kernel.credit_checks().len(),
        expected.legacy_unverified_debits + expected.witnessed_debits
    );
    assert!(kernel.verify_ledger().ok);
}

#[test]
fn settlement_compatibility() {
    let trace: Trace = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/settlement-compatibility-vectors.json"
    ))
    .unwrap();
    assert_eq!(trace.source_schema, 23);
    let mut kernel = LedgerKernel::with_idempotency_ttl(
        LedgerConfig {
            default_credit_limit: trace.default_credit_limit_minor.parse().unwrap(),
            decimals: 0,
            max_tx_amount: None,
        },
        trace.retry_lifetime_ms,
    )
    .unwrap();
    for account in ["payer", "payee"] {
        kernel
            .create_account(account, false, AccountState::Active)
            .unwrap();
    }
    let mut propose = |amount: &str, key: &str| {
        kernel
            .propose_transfer(ProposeTransferRequest {
                proposer_account_id: "payer".into(),
                payer_account_id: "payer".into(),
                payee_account_id: "payee".into(),
                amount: amount.parse().unwrap(),
                idempotency_key: key.into(),
                now: trace.proposal_tick_ms,
                expires_at: Some(trace.proposal_expires_tick_ms),
                note: None,
            })
            .unwrap()
    };
    let legacy = propose(&trace.legacy_amount_minor, "propose-legacy");
    let forward = propose(&trace.forward_amount_minor, "propose-forward");
    let old_request = AcceptTransferRequest {
        tx_id: legacy.id,
        actor_account_id: "payee".into(),
        idempotency_key: "accept-legacy".into(),
        now: trace.legacy_accept_tick_ms,
    };
    let old_result = kernel.accept_transfer(old_request.clone()).unwrap();
    assert_projection(
        &kernel,
        &old_result,
        trace.forward_accept_tick_ms,
        &trace.migrated,
    );

    let before = kernel.clone();
    let mut replay = old_request;
    replay.now = trace.forward_accept_tick_ms;
    assert_eq!(kernel.accept_transfer(replay.clone()), Ok(old_result));
    assert_eq!(kernel, before);
    replay.tx_id = forward.id.clone();
    assert_eq!(
        kernel.accept_transfer(replay),
        Err(LedgerError::IdempotencyKeyReused)
    );
    assert_eq!(kernel, before);

    let request = AcceptTransferRequest {
        tx_id: forward.id,
        actor_account_id: "payee".into(),
        idempotency_key: "accept-forward".into(),
        now: trace.forward_accept_tick_ms,
    };
    let posted = kernel.accept_transfer(request.clone()).unwrap();
    assert_projection(
        &kernel,
        &posted,
        trace.forward_accept_tick_ms,
        &trace.settled,
    );
    let before = kernel.clone();
    assert_eq!(kernel.accept_transfer(request), Ok(posted));
    assert_eq!(kernel, before);
}
