//! Verifies top-level `circula-core` re-exports for ledger guards/exit commands
//! and CPS-002 §9.1 offline snapshot verification.

use circula_core::{
    verify_snapshot, AccountRow, AccountState, CreditCheckRow, CreditCoverage, CreditEvidence,
    CreditProblem, CreditWitness, EntryRow, ExitTransferRequest, LedgerConfig, LedgerKernel,
    LedgerSnapshot, LimitOverride, PolicyRow, ProposalGuards, ProposeTransferRequest,
    SnapshotError, SnapshotFinding, SnapshotReport, SnapshotTable, TransactionRow, TxKind,
    TxStatus, DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER, DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR,
};

#[test]
fn ledger_guard_and_exit_reexports_work_at_crate_root() {
    assert_eq!(DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER, 200);
    assert_eq!(DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR, 5);

    let config = LedgerConfig {
        default_credit_limit: 5_000,
        decimals: 2,
        max_tx_amount: None,
    };
    let mut kernel = LedgerKernel::new(config).expect("valid config");
    kernel
        .create_account("alice", false, AccountState::Active)
        .expect("alice");
    kernel
        .create_account("bob", false, AccountState::Active)
        .expect("bob");

    let guards = ProposalGuards {
        network_frozen: false,
        actor_authorized: true,
        terms_accepted: true,
        trading_enabled: true,
        counterparty_active: true,
        payer_blocked: false,
        max_open_proposals_per_member: DEFAULT_MAX_OPEN_PROPOSALS_PER_MEMBER,
        max_open_requests_per_pair: DEFAULT_MAX_OPEN_REQUESTS_PER_PAIR,
    };
    let proposed = kernel
        .propose_transfer_guarded(
            ProposeTransferRequest {
                proposer_account_id: "alice".into(),
                payer_account_id: "alice".into(),
                payee_account_id: "bob".into(),
                amount: 1_000,
                idempotency_key: "reexport-propose-1".into(),
                now: 100,
                expires_at: None,
                note: None,
            },
            guards,
        )
        .expect("guarded propose");

    let declined = kernel
        .decline_transfer_keyed(ExitTransferRequest {
            tx_id: proposed.id,
            actor_account_id: "bob".into(),
            idempotency_key: "reexport-decline-1".into(),
            now: 101,
        })
        .expect("decline");
    assert_eq!(declined.status, TxStatus::Declined);
}

#[test]
fn snapshot_reexports_work_at_crate_root() {
    let policies = [PolicyRow {
        network_id: "net-1",
        version: 1,
        default_credit_limit: 5_000,
    }];
    let accounts = [
        AccountRow {
            network_id: "net-1",
            id: "alice",
            is_system: false,
            balance: -1_000,
        },
        AccountRow {
            network_id: "net-1",
            id: "bob",
            is_system: false,
            balance: 1_000,
        },
    ];
    let transactions = [TransactionRow {
        network_id: "net-1",
        id: "tx-1",
        kind: TxKind::Trade,
        status: TxStatus::Completed,
        amount: 1_000,
        reversed_total: 0,
        original_tx_id: None,
    }];
    let entries = [
        EntryRow {
            network_id: "net-1",
            id: "e-1",
            tx_id: "tx-1",
            account_id: "alice",
            amount: -1_000,
            ledger_seq: 1,
            posted_at: 10,
        },
        EntryRow {
            network_id: "net-1",
            id: "e-2",
            tx_id: "tx-1",
            account_id: "bob",
            amount: 1_000,
            ledger_seq: 1,
            posted_at: 10,
        },
    ];
    let credit_checks = [CreditCheckRow {
        entry_id: "e-1",
        network_id: "net-1",
        evidence: CreditEvidence::Witness(CreditWitness {
            checked_at: 10,
            policy_version: 1,
            balance_before: 0,
            is_system: false,
            limit_override: Some(LimitOverride {
                limit: 5_000,
                until: None,
            }),
            effective_limit: 5_000,
        }),
    }];
    let snapshot = LedgerSnapshot {
        network_id: "net-1",
        policies: &policies,
        accounts: &accounts,
        transactions: &transactions,
        entries: &entries,
        credit_checks: &credit_checks,
    };

    let report: SnapshotReport<'_> = verify_snapshot(&snapshot).expect("valid snapshot");
    assert!(report.is_clean());
    assert_eq!(
        report.coverage,
        CreditCoverage {
            checked_debits: 1,
            system_debits: 0,
            legacy_unverified_debits: 0,
            unverifiable_debits: 0,
        }
    );

    // Ensure error/finding/table/problem types are directly reachable from crate root.
    let _err = SnapshotError::DuplicateRow {
        table: SnapshotTable::Accounts,
        id: "alice",
    };
    let _finding = SnapshotFinding::Credit {
        entry_id: "e-1",
        problem: CreditProblem::MissingWitness,
    };
}
