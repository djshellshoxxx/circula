//! Unified offline ledger, audit-chain, LED-6, off-host HMAC anchor, and
//! Ed25519 checkpoint verification bundle (`circula_sdk::offline`).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example snapshot_audit_bundle`.
//! Uses synthetic in-memory data only; no disk, database, or network I/O is performed.

use circula_sdk::crypto::anchor::{
    anchor_db_id_from_events, compute_anchor_mac, AnchorAuthStatus, AnchorCheckpoint,
    AnchorNetwork, AuditAnchor, ANCHOR_VERSION_V2,
};
use circula_sdk::crypto::audit::{audit_hash, AuditEventRecord, AuditVerifyOptions};
use circula_sdk::crypto::checkpoint::{
    CheckpointChainError, CheckpointPayload, CheckpointSigner, Ed25519CheckpointSigner,
    Ed25519QuorumVerifier, QuorumCheckpoint,
};
use circula_sdk::crypto::secret::SecretKey32;
use circula_sdk::offline::{
    verify_offline_bundle, AnchorBinding, BundleFinding, CheckpointBinding, GuaranteeLevel,
    OfflineBundleInput,
};
use circula_sdk::protocol::snapshot::{
    AccountRow, CreditCheckRow, CreditEvidence, CreditWitness, EntryRow, LedgerSnapshot, PolicyRow,
    TransactionRow,
};
use circula_sdk::protocol::state::{TxKind, TxStatus};

const NET_ID: &str = "net-bundle-demo-01";

struct AuditSpec<'a> {
    network_id: &'a str,
    id: &'a str,
    occurred_at_ms: i64,
    actor_type: &'a str,
    actor_id: &'a str,
    action: &'a str,
    target_type: &'a str,
    target_id: &'a str,
    subjects: &'a [&'a str],
}

fn append_audit(chain: &mut Vec<AuditEventRecord>, spec: AuditSpec<'_>) {
    let seq = (chain.len() as i64) + 1;
    let prev_hash = chain.last().map(|e| e.hash.clone()).unwrap_or_default();
    let mut ev = AuditEventRecord {
        prev_hash,
        id: spec.id.to_string(),
        network_id: spec.network_id.to_string(),
        seq,
        occurred_at_ms: spec.occurred_at_ms,
        actor_type: spec.actor_type.to_string(),
        actor_id: spec.actor_id.to_string(),
        action: spec.action.to_string(),
        target_type: spec.target_type.to_string(),
        target_id: spec.target_id.to_string(),
        subject_ids: spec.subjects.iter().map(|s| (*s).to_string()).collect(),
        ..AuditEventRecord::default()
    };
    ev.hash = audit_hash(&ev);
    chain.push(ev);
}

fn synthetic_witness(seed_byte: u8, id: &str) -> Ed25519CheckpointSigner {
    Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes([seed_byte; 32]), id)
        .expect("non-empty witness id")
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    // 1. Assemble a self-consistent CPS-002 snapshot (one trade + one partial reversal).
    let policies = [PolicyRow {
        network_id: NET_ID,
        version: 1,
        default_credit_limit: 10_000,
    }];
    let accounts = [
        AccountRow {
            network_id: NET_ID,
            id: "acct-sys",
            is_system: true,
            balance: 0,
        },
        AccountRow {
            network_id: NET_ID,
            id: "acct-payer",
            is_system: false,
            balance: -2_000,
        },
        AccountRow {
            network_id: NET_ID,
            id: "acct-payee",
            is_system: false,
            balance: 2_000,
        },
    ];
    let transactions = [
        TransactionRow {
            network_id: NET_ID,
            id: "tx-trade-001",
            kind: TxKind::Trade,
            status: TxStatus::Completed,
            amount: 2_500,
            reversed_total: 500,
            original_tx_id: None,
        },
        TransactionRow {
            network_id: NET_ID,
            id: "tx-rev-001",
            kind: TxKind::Reversal,
            status: TxStatus::Completed,
            amount: 500,
            reversed_total: 0,
            original_tx_id: Some("tx-trade-001"),
        },
    ];
    let entries = [
        EntryRow {
            network_id: NET_ID,
            id: "ent-001",
            tx_id: "tx-trade-001",
            account_id: "acct-payer",
            amount: -2_500,
            ledger_seq: 1,
            posted_at: 1_700_000_001_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-002",
            tx_id: "tx-trade-001",
            account_id: "acct-payee",
            amount: 2_500,
            ledger_seq: 1,
            posted_at: 1_700_000_001_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-003",
            tx_id: "tx-rev-001",
            account_id: "acct-payee",
            amount: -500,
            ledger_seq: 2,
            posted_at: 1_700_000_002_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-004",
            tx_id: "tx-rev-001",
            account_id: "acct-payer",
            amount: 500,
            ledger_seq: 2,
            posted_at: 1_700_000_002_000,
        },
    ];
    let credit_checks = [
        CreditCheckRow {
            entry_id: "ent-001",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_001_000,
                policy_version: 1,
                balance_before: 0,
                is_system: false,
                limit_override: None,
                effective_limit: 10_000,
            }),
        },
        CreditCheckRow {
            entry_id: "ent-003",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_002_000,
                policy_version: 1,
                balance_before: 2_500,
                is_system: false,
                limit_override: None,
                effective_limit: 10_000,
            }),
        },
    ];
    let snapshot = LedgerSnapshot {
        network_id: NET_ID,
        policies: &policies,
        accounts: &accounts,
        transactions: &transactions,
        entries: &entries,
        credit_checks: &credit_checks,
    };

    // 2. Build matching platform and network audit chains (Go AuditEvent layout).
    let mut platform_events = Vec::new();
    append_audit(
        &mut platform_events,
        AuditSpec {
            network_id: "",
            id: "ev-plat-001",
            occurred_at_ms: 1_700_000_000_100,
            actor_type: "platform_operator",
            actor_id: "op-demo",
            action: "network.created",
            target_type: "network",
            target_id: NET_ID,
            subjects: &[],
        },
    );

    let mut audit_events = Vec::new();
    append_audit(
        &mut audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-net-001",
            occurred_at_ms: 1_700_000_001_000,
            actor_type: "member",
            actor_id: "member-payee",
            action: "transaction.completed",
            target_type: "transaction",
            target_id: "tx-trade-001",
            subjects: &["member-payer", "member-payee"],
        },
    );
    append_audit(
        &mut audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-net-002",
            occurred_at_ms: 1_700_000_002_000,
            actor_type: "network_administrator",
            actor_id: "member-admin",
            action: "transaction.reversed",
            target_type: "transaction",
            target_id: "tx-rev-001",
            subjects: &["member-payer", "member-payee"],
        },
    );
    let audit_head = (audit_events[1].seq, audit_events[1].hash.as_str());

    // 3. Tier 1: Self-consistent snapshot + audit chain + LED-6 coupling (no anchor/checkpoint).
    let self_report = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &audit_events,
        expected_audit_head: Some(audit_head),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(self_report.ok);
    assert_eq!(
        self_report.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly
    );
    println!(
        "tier 1 ({}) ledger_seq={} checks={:?} residual_risks={}",
        self_report.guarantee_level,
        self_report.observed_ledger_seq,
        self_report.checks_executed,
        self_report.residual_risks.len()
    );

    // 4. Tier 2: HMAC-authenticated off-host v2 anchor (D2 refuses promotion without verified MAC).
    let live_db_id = anchor_db_id_from_events(platform_events.iter().chain(audit_events.iter()));
    let synthetic_hmac_key = [0x37u8; 32];
    let mut anchor = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-30T00:00:00Z".to_string(),
        db_id: live_db_id.clone(),
        networks: vec![AnchorNetwork {
            network_id: NET_ID.to_string(),
            slug: "bundle-demo".to_string(),
            seq: audit_events[0].seq,
            hash: audit_events[0].hash.clone(),
        }],
        platform: Some(AnchorCheckpoint {
            seq: platform_events[0].seq,
            hash: platform_events[0].hash.clone(),
        }),
        mac: None,
    };

    let unauth_report = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &audit_events,
        expected_audit_head: Some(audit_head),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &anchor,
            mac_key: None,
            live_db_id: &live_db_id,
            platform_events: &platform_events,
            require_authenticated_mac: false,
        }),
        checkpoint: None,
    });
    assert!(unauth_report.ok);
    assert_eq!(
        unauth_report.anchor_auth,
        Some(AnchorAuthStatus::Unauthenticated)
    );
    assert_eq!(
        unauth_report.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly
    );
    println!(
        "unauthenticated anchor held at {} (residual_risks={})",
        unauth_report.guarantee_level,
        unauth_report.residual_risks.len()
    );

    anchor.mac = Some(compute_anchor_mac(&anchor, &synthetic_hmac_key)?);
    let hmac_report = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &audit_events,
        expected_audit_head: Some(audit_head),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &anchor,
            mac_key: Some(&synthetic_hmac_key),
            live_db_id: &live_db_id,
            platform_events: &platform_events,
            require_authenticated_mac: true,
        }),
        checkpoint: None,
    });
    assert!(hmac_report.ok);
    assert_eq!(hmac_report.guarantee_level, GuaranteeLevel::HmacAnchored);
    println!(
        "tier 2 ({}) anchor_auth={:?}",
        hmac_report.guarantee_level, hmac_report.anchor_auth
    );

    // 5. Tier 3 & 4: Single-signer Ed25519 checkpoint and 2-of-3 quorum attestation.
    let w1 = synthetic_witness(0x11, "witness-1");
    let w2 = synthetic_witness(0x22, "witness-2");
    let w3 = synthetic_witness(0x33, "witness-3");
    let w1_pk = w1.public_key();
    let quorum_verifier = Ed25519QuorumVerifier::new(
        [
            (w1.signer_id().to_string(), w1.public_key()),
            (w2.signer_id().to_string(), w2.public_key()),
            (w3.signer_id().to_string(), w3.public_key()),
        ],
        2,
    )?;

    let cp_payload = CheckpointPayload {
        network_id: NET_ID.to_string(),
        audit_seq: audit_events[1].seq,
        audit_hash: audit_events[1].hash.clone(),
        ledger_seq: 2,
        backup_seq: 1,
        created_at_ms: 1_700_000_003_000,
    };
    let single_cp = w1.sign_checkpoint(&cp_payload)?;
    let single_report = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &audit_events,
        expected_audit_head: Some(audit_head),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &single_cp,
            verifier: &w1_pk,
        }),
    });
    assert!(single_report.ok);
    assert_eq!(
        single_report.guarantee_level,
        GuaranteeLevel::ExternallyCheckpointed
    );
    println!("tier 3 ({})", single_report.guarantee_level);

    let mut quorum_cp = QuorumCheckpoint::new(cp_payload.clone());
    quorum_cp.push_signed(&single_cp)?;
    quorum_cp.push_signed(&w2.sign_checkpoint(&cp_payload)?)?;
    let quorum_report = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &audit_events,
        expected_audit_head: Some(audit_head),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &anchor,
            mac_key: Some(&synthetic_hmac_key),
            live_db_id: &live_db_id,
            platform_events: &platform_events,
            require_authenticated_mac: true,
        }),
        checkpoint: Some(CheckpointBinding::Quorum {
            checkpoint: &quorum_cp,
            verifier: &quorum_verifier,
        }),
    });
    assert!(quorum_report.ok);
    assert_eq!(
        quorum_report.guarantee_level,
        GuaranteeLevel::QuorumAttested
    );
    assert!(quorum_report.residual_risks.is_empty());
    println!(
        "tier 4 ({}) checks={:?}",
        quorum_report.guarantee_level, quorum_report.checks_executed
    );

    // 6. Demonstrate tamper & rollback detection (GuaranteeLevel::Failed).
    let ahead_payload = CheckpointPayload {
        ledger_seq: 3,
        ..cp_payload
    };
    let mut ahead_quorum = QuorumCheckpoint::new(ahead_payload.clone());
    ahead_quorum.push_signed(&w2.sign_checkpoint(&ahead_payload)?)?;
    ahead_quorum.push_signed(&w3.sign_checkpoint(&ahead_payload)?)?;
    let rollback_report = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &audit_events,
        expected_audit_head: Some(audit_head),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Quorum {
            checkpoint: &ahead_quorum,
            verifier: &quorum_verifier,
        }),
    });
    assert!(!rollback_report.ok);
    assert_eq!(rollback_report.guarantee_level, GuaranteeLevel::Failed);
    assert!(matches!(
        rollback_report.findings.as_slice(),
        [BundleFinding::CheckpointFailed(
            CheckpointChainError::LedgerSeqBehind {
                checkpoint: 3,
                live: 2
            }
        )]
    ));
    println!(
        "rollback rejected ({}): {}",
        rollback_report.guarantee_level, rollback_report.findings[0]
    );

    println!("snapshot audit bundle verification ok");
    Ok(())
}
