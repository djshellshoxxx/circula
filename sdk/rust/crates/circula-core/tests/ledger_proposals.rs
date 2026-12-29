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

/// Exact i128 reservation sum must not be masked by clamping `reserved_outgoing` to `i64::MAX`.
#[test]
fn clamped_reserved_outgoing_cannot_mask_credit_projection_overflow() {
    let mut kernel = kernel();
    // Two i64::MAX outgoing proposals from system total 2 * (2^63 - 1) > i64::MAX.
    // Even with balance == 0 and limit == 100, `0 + 100 - 2*(2^63 - 1) < i64::MIN`.
    // Clamping reserved to i64::MAX would erroneously yield `100 - i64::MAX` (in range).
    kernel
        .propose_transfer(pay("system", "alice", i64::MAX, "huge-1"))
        .unwrap();
    kernel
        .propose_transfer(pay("system", "bob", i64::MAX, "huge-2"))
        .unwrap();
    assert_eq!(kernel.reserved_outgoing("system", 0), i64::MAX);
    assert_eq!(
        kernel.available_balance("system", 0),
        Err(LedgerError::CreditProjectionOverflow)
    );
}

/// CPS-002 §5.2: `pending_incoming` sums live proposed trades targeting payee and never increases availability.
#[test]
fn pending_incoming_sums_live_proposed_trades_without_increasing_availability() {
    let mut kernel = kernel();
    let p_pay = kernel
        .propose_transfer(pay("alice", "bob", 35, "pay-to-bob"))
        .unwrap();
    let p_req = kernel
        .propose_transfer(request("bob", "carol", 20, "bob-req-carol"))
        .unwrap();
    // Outgoing from bob does not count as bob's pending incoming.
    kernel
        .propose_transfer(pay("bob", "alice", 15, "bob-to-alice"))
        .unwrap();

    assert_eq!(kernel.pending_incoming("bob", 0), 55);
    assert_eq!(kernel.pending_incoming("alice", 0), 15);
    // Pending incoming MUST NOT increase available balance (100 - 15 outgoing = 85).
    assert_eq!(kernel.available_balance("bob", 0), Ok(85));

    // Exclusive expiry boundary: still live at 99, expired at 100.
    assert_eq!(kernel.pending_incoming("bob", 99), 55);
    assert_eq!(kernel.pending_incoming("bob", 100), 0);

    // Cancelling or accepting removes it from pending_incoming.
    kernel.cancel_transfer(&p_req.id, "bob").unwrap();
    assert_eq!(kernel.pending_incoming("bob", 0), 35);
    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: p_pay.id,
            actor_account_id: "bob".into(),
            idempotency_key: "acc-pay".into(),
            now: 10,
        })
        .unwrap();
    assert_eq!(kernel.pending_incoming("bob", 10), 0);

    // Kernel models `expires_at: None` as perpetual (unlike SQL `expires_at > ?` which excludes NULL).
    kernel
        .propose_transfer(ProposeTransferRequest {
            expires_at: None,
            ..pay("alice", "bob", 12, "perpetual-to-bob")
        })
        .unwrap();
    assert_eq!(kernel.pending_incoming("bob", 1_000_000), 12);
}

/// FR-054 / CPS-002 §9.2: `balance_at` and `balance_at_time` reconstruct historical balances
/// accurately, and `balance_at_time` always returns the snapshot high-water `kernel.ledger_seq()`.
#[test]
fn balance_at_and_balance_at_time_reconstruct_history_including_equal_and_non_monotonic_times() {
    use circula_core::ledger::BalanceAtTime;
    use circula_core::ReverseTransferRequest;

    let mut kernel = kernel();
    assert_eq!(kernel.ledger_seq(), 0);
    assert_eq!(
        kernel.balance_at_time("missing", 0),
        Err(LedgerError::AccountNotFound("missing".into()))
    );
    assert_eq!(
        kernel.balance_at_time("alice", 0),
        Ok(BalanceAtTime {
            balance: 0,
            ledger_seq: kernel.ledger_seq(),
            has_postings: false,
        })
    );

    // Posting 1 (seq 1) at t = 100: alice -> bob 40
    let t1 = kernel
        .propose_transfer(ProposeTransferRequest {
            expires_at: Some(500),
            ..pay("alice", "bob", 40, "p1")
        })
        .unwrap();
    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: t1.id.clone(),
            actor_account_id: "bob".into(),
            idempotency_key: "a1".into(),
            now: 100,
        })
        .unwrap();

    // Posting 2 (seq 2) at equal timestamp t = 100: bob -> carol 15
    let t2 = kernel
        .propose_transfer(ProposeTransferRequest {
            now: 100,
            expires_at: Some(500),
            ..pay("bob", "carol", 15, "p2")
        })
        .unwrap();
    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: t2.id,
            actor_account_id: "carol".into(),
            idempotency_key: "a2".into(),
            now: 100,
        })
        .unwrap();

    // Even before any posting has occurred by `as_of = 99`, snapshot high-water seq is 2.
    assert_eq!(kernel.ledger_seq(), 2);
    assert_eq!(
        kernel.balance_at_time("bob", 99),
        Ok(BalanceAtTime {
            balance: 0,
            ledger_seq: kernel.ledger_seq(),
            has_postings: false,
        })
    );

    // Pending proposal at t = 100: never accepted, so it must never contribute to balance_at_time.
    kernel
        .propose_transfer(ProposeTransferRequest {
            now: 100,
            expires_at: Some(500),
            ..pay("alice", "bob", 20, "pending-only")
        })
        .unwrap();

    // Posting 3 (seq 3) with clock rollback at t = 50: carol -> bob 5
    let t3 = kernel
        .propose_transfer(ProposeTransferRequest {
            now: 40,
            expires_at: Some(500),
            ..pay("carol", "bob", 5, "p3")
        })
        .unwrap();
    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: t3.id,
            actor_account_id: "bob".into(),
            idempotency_key: "a3".into(),
            now: 50,
        })
        .unwrap();

    // Posting 4 (seq 4) at later timestamp t = 200: full reversal of t1 (bob -40, alice +40).
    kernel
        .reverse_transfer(ReverseTransferRequest {
            original_tx_id: t1.id,
            amount: None,
            reason: "duplicate entry".into(),
            actor_id: "operator".into(),
            idempotency_key: "rev-t1".into(),
            now: 200,
        })
        .unwrap();

    // FR-054: snapshot high-water ledger_seq is 4 on EVERY cutoff, distinct from the latest
    // included posting sequence (0 at t=49, 3 at t=50/99/100/199, 4 at t=200/500).
    let snap_seq = kernel.ledger_seq();
    assert_eq!(snap_seq, 4);

    // Before any posting in the ledger (latest included posting: none, snapshot seq: 4).
    for acct in ["alice", "bob", "carol"] {
        assert_eq!(
            kernel.balance_at_time(acct, 49),
            Ok(BalanceAtTime {
                balance: 0,
                ledger_seq: snap_seq,
                has_postings: false,
            })
        );
    }

    // At t = 50: includes seq 3 (posted_at = 50) even though seq 1 & 2 had posted_at = 100
    // and seq 4 had posted_at = 200; snapshot high-water seq is still 4.
    assert_eq!(
        kernel.balance_at_time("bob", 50),
        Ok(BalanceAtTime {
            balance: 5,
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );
    assert_eq!(
        kernel.balance_at_time("alice", 50),
        Ok(BalanceAtTime {
            balance: 0,
            ledger_seq: snap_seq,
            has_postings: false,
        })
    );

    // Just before tie at t = 100: still only seq 3 included, snapshot seq = 4.
    assert_eq!(
        kernel.balance_at_time("bob", 99),
        Ok(BalanceAtTime {
            balance: 5,
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );

    // At t = 100: includes complete tie set (seq 1 & 2) plus rolled-back seq 3;
    // excludes pending proposal and later reversal seq 4 (t = 200).
    // Latest included posting seq is 3, strictly less than snapshot high-water seq 4.
    assert_eq!(
        kernel.balance_at_time("bob", 100),
        Ok(BalanceAtTime {
            balance: 30, // +40 - 15 + 5
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );
    assert_eq!(
        kernel.balance_at_time("alice", 100),
        Ok(BalanceAtTime {
            balance: -40,
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );
    assert_eq!(
        kernel.balance_at_time("carol", 100),
        Ok(BalanceAtTime {
            balance: 10, // +15 - 5
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );

    // Just before reversal seq 4 at t = 200: reversal still excluded, snapshot seq = 4.
    assert_eq!(
        kernel.balance_at_time("bob", 199),
        Ok(BalanceAtTime {
            balance: 30,
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );
    assert_eq!(
        kernel.balance_at_time("alice", 199),
        Ok(BalanceAtTime {
            balance: -40,
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );

    // At t = 200: reversal seq 4 takes effect at its own posting instant.
    // Alice's balance nets back to 0, while has_postings remains true.
    assert_eq!(
        kernel.balance_at_time("bob", 200),
        Ok(BalanceAtTime {
            balance: -10, // +40 - 15 + 5 - 40
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );
    assert_eq!(
        kernel.balance_at_time("alice", 200),
        Ok(BalanceAtTime {
            balance: 0, // -40 + 40
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );

    // Well past all postings: still returns snapshot high-water seq 4.
    assert_eq!(
        kernel.balance_at_time("bob", 500),
        Ok(BalanceAtTime {
            balance: -10,
            ledger_seq: snap_seq,
            has_postings: true,
        })
    );

    // Sequence-based balance_at follows ledger_seq order (prefix seq<=2 gives 25 and misses
    // rolled-back seq 3, proving timestamp cutoff is never translated to a ledger_seq prefix).
    assert_eq!(kernel.balance_at("bob", 1), Ok(40));
    assert_eq!(kernel.balance_at("bob", 2), Ok(25));
    assert_eq!(kernel.balance_at("bob", 3), Ok(30));
    assert_eq!(kernel.balance_at("bob", 4), Ok(-10));
    assert_eq!(kernel.balance_at("bob", 0), Ok(-10));
}

/// CPS-002 §3.2: trade notes and trimmed reversal reasons are bounded to 500 Unicode scalar values.
#[test]
fn note_and_reversal_reason_enforce_500_unicode_scalar_value_bound() {
    use circula_core::ReverseTransferRequest;

    let mut kernel = kernel();

    // 500 multi-byte Unicode scalar values (2000 UTF-8 bytes) must be accepted for note.
    let ok_note = "€".repeat(500);
    assert_eq!(ok_note.chars().count(), 500);
    assert!(ok_note.len() > 500);
    let tx = kernel
        .propose_transfer(ProposeTransferRequest {
            note: Some(ok_note),
            ..pay("alice", "bob", 20, "note-500")
        })
        .expect("500-char note accepted");

    // 501 Unicode scalar values must fail validation without mutating state.
    let before = kernel.clone();
    let too_long_note = "€".repeat(501);
    let err = kernel
        .propose_transfer(ProposeTransferRequest {
            note: Some(too_long_note),
            ..pay("alice", "bob", 10, "note-501")
        })
        .unwrap_err();
    assert_eq!(err.code(), "validation-failed");
    assert_eq!(kernel, before);

    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: tx.id.clone(),
            actor_account_id: "bob".into(),
            idempotency_key: "acc-1".into(),
            now: 10,
        })
        .unwrap();

    // 501-char trimmed reversal reason must fail validation without mutating state.
    let before_rev = kernel.clone();
    let err = kernel
        .reverse_transfer(ReverseTransferRequest {
            original_tx_id: tx.id.clone(),
            amount: Some(5),
            reason: "r".repeat(501),
            actor_id: "operator".into(),
            idempotency_key: "rev-501".into(),
            now: 20,
        })
        .unwrap_err();
    assert_eq!(err.code(), "validation-failed");
    assert_eq!(kernel, before_rev);

    // 500-char reason with surrounding whitespace is allowed after trim (matching Go requireReason).
    let padded_500 = format!("  {}  ", "é".repeat(500));
    assert!(padded_500.chars().count() == 504);
    let rev = kernel
        .reverse_transfer(ReverseTransferRequest {
            original_tx_id: tx.id,
            amount: Some(5),
            reason: padded_500,
            actor_id: "rev-op".into(),
            idempotency_key: "rev-500".into(),
            now: 20,
        })
        .expect("500-char trimmed reason accepted");
    assert_eq!(rev.amount, 5);
}
