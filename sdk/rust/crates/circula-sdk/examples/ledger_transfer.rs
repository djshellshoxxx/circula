//! Mutual-credit transfer on the in-memory `LedgerKernel` (CPS-002).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example ledger_transfer`.
//! Two members start at zero with a shared default credit limit. A propose and
//! accept pair posts two zero-sum legs. A replay with the same idempotency key
//! returns the same transaction and posts nothing new.

use circula_sdk::prelude::*;
use circula_sdk::protocol::AcceptanceGuards;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    // Two decimals: a credit limit of 100.00 is 10_000 minor units.
    let decimals = 2;
    let config = LedgerConfig {
        default_credit_limit: parse_amount("100.00", decimals)?,
        decimals,
        max_tx_amount: None,
    };
    let mut kernel = LedgerKernel::new(config)?;
    kernel.create_account("alice", false, AccountState::Active)?;
    kernel.create_account("bob", false, AccountState::Active)?;

    // Alice offers to pay Bob 25.50. Nothing posts until Bob accepts.
    let proposed = kernel.propose_transfer(ProposeTransferRequest {
        proposer_account_id: "alice".into(),
        payer_account_id: "alice".into(),
        payee_account_id: "bob".into(),
        amount: parse_amount("25.50", decimals)?,
        idempotency_key: "demo-propose-1".into(),
        now: 1_000,
        expires_at: None,
        note: Some("garden help".into()),
    })?;
    println!("proposed {} ({:?})", proposed.id, proposed.status);

    // A real adapter fills these from live membership, terms and policy lookups,
    // and stages its audit event in the callback within the same write unit.
    let guards = AcceptanceGuards {
        network_frozen: false,
        actor_authorized: true,
        terms_accepted: true,
        trading_enabled: true,
        counterparty_active: true,
        payer_blocked: false,
    };
    let accept = AcceptTransferRequest {
        tx_id: proposed.id.clone(),
        actor_account_id: "bob".into(),
        idempotency_key: "demo-accept-1".into(),
        now: 2_000,
    };
    let posted = kernel.accept_transfer_guarded(accept.clone(), guards, |tx| {
        println!("stage audit event for {}", tx.id);
        Ok(())
    })?;
    println!("posted {} at ledger_seq {:?}", posted.id, posted.ledger_seq);

    // Replaying the same key and payload returns the stored result.
    let replay = kernel.accept_transfer(accept)?;
    assert_eq!(replay, posted);
    assert_eq!(kernel.entries().len(), 2);

    for id in ["alice", "bob"] {
        let account = kernel.account(id).expect("account exists");
        println!("{id}: {}", format_amount(account.balance, decimals));
    }
    let alice = kernel.account("alice").expect("account exists").balance;
    let bob = kernel.account("bob").expect("account exists").balance;
    assert_eq!((alice, bob), (-2_550, 2_550));

    // The ledger invariants (zero-sum, balances equal entry sums, LED-5 witnesses) hold.
    let report = kernel.verify_ledger();
    assert!(report.ok, "ledger findings: {:?}", report.findings);
    assert_eq!(report.account_balance_sum, 0);
    println!(
        "ledger verified: {} entries, sum {}",
        kernel.entries().len(),
        report.entry_amount_sum
    );

    // Reusing a key for a different payload is rejected, not silently replayed.
    let reuse = kernel.propose_transfer(ProposeTransferRequest {
        proposer_account_id: "alice".into(),
        payer_account_id: "alice".into(),
        payee_account_id: "bob".into(),
        amount: 1,
        idempotency_key: "demo-propose-1".into(),
        now: 3_000,
        expires_at: None,
        note: None,
    });
    assert_eq!(reuse, Err(LedgerError::IdempotencyKeyReused));
    println!("key reuse rejected: {}", LedgerError::IdempotencyKeyReused);
    Ok(())
}
