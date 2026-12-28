//! CPS-002 §5.3 proposal gates, in the order the Go service applies them.
use circula_core::ledger::{
    ProposalGuards, DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER, DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR,
};
use circula_core::{
    AccountState, LedgerConfig, LedgerError, LedgerKernel, ProposeTransferRequest, Transaction,
};

const OPEN: ProposalGuards = ProposalGuards {
    network_frozen: false,
    actor_authorized: true,
    terms_accepted: true,
    trading_enabled: true,
    counterparty_active: true,
    payer_blocked: false,
    max_open_proposals_per_member: DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER,
    max_open_requests_per_pair: DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR,
};

fn kernel() -> LedgerKernel {
    let mut kernel = LedgerKernel::new(LedgerConfig {
        default_credit_limit: 1_000,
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
}

fn trade(proposer: &str, payer: &str, payee: &str, key: String) -> ProposeTransferRequest {
    ProposeTransferRequest {
        proposer_account_id: proposer.into(),
        payer_account_id: payer.into(),
        payee_account_id: payee.into(),
        amount: 1,
        idempotency_key: key,
        now: 0,
        expires_at: Some(100),
        note: None,
    }
}

fn code(result: Result<Transaction, LedgerError>) -> &'static str {
    result.map_or_else(|e| e.code(), |_| "proposed")
}

#[test]
fn defaults_are_the_published_ones() {
    assert_eq!(DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER, 200);
    assert_eq!(DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR, 5);
}

#[test]
fn open_proposal_cap_counts_every_live_proposal_of_the_member() {
    let mut k = kernel();
    // One request and 199 payments, to two counterparties: all count.
    let first = k
        .propose_transfer_guarded(trade("alice", "bob", "alice", "0".into()), OPEN)
        .unwrap();
    for i in 1..200 {
        let payee = if i % 2 == 0 { "bob" } else { "carol" };
        k.propose_transfer_guarded(trade("alice", "alice", payee, i.to_string()), OPEN)
            .unwrap();
    }
    let next = trade("alice", "alice", "bob", "next".into());
    let before = k.clone();
    assert_eq!(
        code(k.propose_transfer_guarded(next.clone(), OPEN)),
        "rate-limited"
    );
    assert_eq!(k, before);

    // Another member's allowance is separate, and zero turns the cap off.
    let mut other = k.clone();
    other
        .propose_transfer_guarded(trade("bob", "bob", "alice", "b".into()), OPEN)
        .unwrap();
    let mut uncapped = k.clone();
    let off = ProposalGuards {
        max_open_proposals_per_member: 0,
        ..OPEN
    };
    uncapped
        .propose_transfer_guarded(next.clone(), off)
        .unwrap();

    // At their expiry the open proposals stop counting.
    let mut later = k.clone();
    later
        .propose_transfer_guarded(
            ProposeTransferRequest {
                now: 100,
                expires_at: Some(200),
                ..next.clone()
            },
            OPEN,
        )
        .unwrap();

    // An answered proposal frees a slot, and the refused key is still free.
    k.decline_transfer(&first.id, "bob").unwrap();
    k.propose_transfer_guarded(next, OPEN).unwrap();
}

#[test]
fn request_cap_is_per_pair_and_ignores_payments() {
    let mut k = kernel();
    // Neither a payment to the payer nor the payer's own request counts.
    k.propose_transfer_guarded(trade("bob", "bob", "alice", "pay".into()), OPEN)
        .unwrap();
    k.propose_transfer_guarded(trade("alice", "bob", "alice", "back".into()), OPEN)
        .unwrap();
    let request = |i: usize| trade("bob", "alice", "bob", format!("r{i}"));
    for i in 0..5 {
        k.propose_transfer_guarded(request(i), OPEN).unwrap();
    }
    let before = k.clone();
    assert_eq!(
        code(k.propose_transfer_guarded(request(5), OPEN)),
        "rate-limited"
    );
    assert_eq!(k, before);
    // A replay of an earlier request is not a new one.
    k.propose_transfer_guarded(request(4), OPEN).unwrap();
    assert_eq!(k, before);

    // Another payer, or a payment to the same member, is still allowed.
    k.propose_transfer_guarded(trade("bob", "carol", "bob", "c".into()), OPEN)
        .unwrap();
    k.propose_transfer_guarded(trade("bob", "bob", "alice", "pay2".into()), OPEN)
        .unwrap();
    let off = ProposalGuards {
        max_open_requests_per_pair: 0,
        ..OPEN
    };
    k.propose_transfer_guarded(request(5), off).unwrap();
}

/// Each step repairs the first failing gate, so the next one must answer.
#[test]
fn gates_answer_in_service_order() {
    let mut k = kernel();
    k.set_limit_override("alice", Some(3), None).unwrap();
    for i in 0..2 {
        k.propose_transfer_guarded(trade("bob", "alice", "bob", format!("r{i}")), OPEN)
            .unwrap();
    }
    let mut req = trade("bob", "alice", "bob", "x".into());
    req.amount = 1_000_000;
    let mut guards = ProposalGuards {
        network_frozen: true,
        actor_authorized: false,
        terms_accepted: false,
        trading_enabled: false,
        counterparty_active: false,
        payer_blocked: true,
        max_open_proposals_per_member: 1,
        max_open_requests_per_pair: 2,
    };
    let before = k.clone();
    let mut expect = |guards: ProposalGuards, want: &str| {
        assert_eq!(code(k.propose_transfer_guarded(req.clone(), guards)), want);
        assert_eq!(k, before);
    };
    expect(guards, "network-frozen");
    guards.network_frozen = false;
    expect(guards, "forbidden");
    guards.actor_authorized = true;
    expect(guards, "terms-acceptance-required");
    guards.terms_accepted = true;
    expect(guards, "invalid-transaction-state");
    guards.trading_enabled = true;
    expect(guards, "counterparty-not-active");
    guards.counterparty_active = true;
    expect(guards, "forbidden");
    guards.payer_blocked = false;
    expect(guards, "rate-limited");
    guards.max_open_proposals_per_member = 0;
    expect(guards, "rate-limited");
    guards.max_open_requests_per_pair = 0;
    expect(guards, "insufficient-available-credit");
}

/// Access is rechecked before a replay. Trading gates apply to new trades only.
#[test]
fn replay_rechecks_access_but_not_trading_gates() {
    let mut k = kernel();
    let req = trade("alice", "alice", "bob", "p".into());
    let tx = k.propose_transfer_guarded(req.clone(), OPEN).unwrap();
    let blocked = ProposalGuards {
        trading_enabled: false,
        counterparty_active: false,
        payer_blocked: true,
        max_open_proposals_per_member: 1,
        ..OPEN
    };
    assert_eq!(
        k.propose_transfer_guarded(req.clone(), blocked).as_ref(),
        Ok(&tx)
    );
    let frozen = ProposalGuards {
        network_frozen: true,
        ..OPEN
    };
    assert_eq!(
        k.propose_transfer_guarded(req.clone(), frozen),
        Err(LedgerError::NetworkFrozen)
    );
    // The low-level helper stays ungated and shares the same key space.
    assert_eq!(k.propose_transfer(req), Ok(tx));
}
