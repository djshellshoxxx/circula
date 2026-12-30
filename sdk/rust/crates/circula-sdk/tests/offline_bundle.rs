//! Comprehensive integration tests for `circula_sdk::offline`.
//!
//! Covers all five `GuaranteeLevel` verdicts, CPS-002 snapshot invariants,
//! LED-6 settlement audit coupling (matching Go `internal/service/`),
//! CPS-013 audit scope and chain checks, SA-13 legacy mode, D2 anchor MAC
//! non-promotion / fail-closed policy, and single-signer / M-of-N quorum
//! Ed25519 checkpoint cross-checks.

use circula_sdk::crypto::anchor::{
    anchor_db_id_from_events, compute_anchor_mac, AnchorAuthStatus, AnchorChainFinding,
    AnchorCheckpoint, AnchorNetwork, AuditAnchor, ANCHOR_VERSION_V2,
};
use circula_sdk::crypto::audit::{audit_hash, AuditEventRecord, AuditFinding, AuditVerifyOptions};
use circula_sdk::crypto::checkpoint::{
    CheckpointChainError, CheckpointError, CheckpointPayload, CheckpointSigner,
    Ed25519CheckpointSigner, Ed25519QuorumVerifier, QuorumCheckpoint, QuorumError,
};
use circula_sdk::crypto::secret::SecretKey32;
use circula_sdk::offline::{
    expected_settlement_audit_action, verify_offline_bundle, AnchorBinding, BundleFinding,
    CheckpointBinding, GuaranteeLevel, OfflineBundleInput,
};
use circula_sdk::protocol::snapshot::{
    AccountRow, CreditCheckRow, CreditEvidence, CreditProblem, CreditWitness, EntryRow,
    LedgerSnapshot, PolicyRow, SnapshotFinding, TransactionRow,
};
use circula_sdk::protocol::state::{TxKind, TxStatus};

const NET_ID: &str = "net-offline-01";
const OTHER_NET_ID: &str = "net-offline-02";

struct Fixture {
    policies: Vec<PolicyRow<'static>>,
    accounts: Vec<AccountRow<'static>>,
    transactions: Vec<TransactionRow<'static>>,
    entries: Vec<EntryRow<'static>>,
    credit_checks: Vec<CreditCheckRow<'static>>,
    audit_events: Vec<AuditEventRecord>,
    platform_events: Vec<AuditEventRecord>,
}

struct AuditSpec<'a> {
    network_id: &'a str,
    id: &'a str,
    occurred_at_ms: i64,
    actor_type: &'a str,
    actor_id: &'a str,
    action: &'a str,
    target_type: &'a str,
    target_id: &'a str,
    subject_ids: &'a [&'a str],
}

fn push_audit(events: &mut Vec<AuditEventRecord>, spec: AuditSpec<'_>) {
    let seq = (events.len() as i64) + 1;
    let prev_hash = events.last().map(|e| e.hash.clone()).unwrap_or_default();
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
        subject_ids: spec.subject_ids.iter().map(|s| (*s).to_string()).collect(),
        ..AuditEventRecord::default()
    };
    ev.hash = audit_hash(&ev);
    events.push(ev);
}

/// Builds a realistic self-consistent fixture covering all 4 posted `TxKind`s
/// (grant, trade, partial reversal, adjustment) plus an unposted proposed trade.
fn standard_fixture() -> Fixture {
    let policies = vec![PolicyRow {
        network_id: NET_ID,
        version: 1,
        default_credit_limit: 5_000,
    }];

    // Balances:
    //   grant tx-grant-1: sys -1000, acct-a +1000 (ledger_seq 1)
    //   trade tx-trade-1: acct-a -2500, acct-b +2500 (ledger_seq 2)
    //   reversal tx-rev-1 (partial of tx-trade-1): acct-b -500, acct-a +500 (ledger_seq 3)
    //   adjustment tx-adj-1: sys -200, acct-b +200 (ledger_seq 4)
    // Final balances: sys = -1200, acct-a = -1000, acct-b = +2200 (sum = 0).
    let accounts = vec![
        AccountRow {
            network_id: NET_ID,
            id: "acct-sys",
            is_system: true,
            balance: -1_200,
        },
        AccountRow {
            network_id: NET_ID,
            id: "acct-a",
            is_system: false,
            balance: -1_000,
        },
        AccountRow {
            network_id: NET_ID,
            id: "acct-b",
            is_system: false,
            balance: 2_200,
        },
    ];

    let transactions = vec![
        TransactionRow {
            network_id: NET_ID,
            id: "tx-grant-1",
            kind: TxKind::Grant,
            status: TxStatus::Completed,
            amount: 1_000,
            reversed_total: 0,
            original_tx_id: None,
        },
        TransactionRow {
            network_id: NET_ID,
            id: "tx-trade-1",
            kind: TxKind::Trade,
            status: TxStatus::Completed,
            amount: 2_500,
            reversed_total: 500,
            original_tx_id: None,
        },
        TransactionRow {
            network_id: NET_ID,
            id: "tx-rev-1",
            kind: TxKind::Reversal,
            status: TxStatus::Completed,
            amount: 500,
            reversed_total: 0,
            original_tx_id: Some("tx-trade-1"),
        },
        TransactionRow {
            network_id: NET_ID,
            id: "tx-adj-1",
            kind: TxKind::Adjustment,
            status: TxStatus::Completed,
            amount: 200,
            reversed_total: 0,
            original_tx_id: None,
        },
        TransactionRow {
            network_id: NET_ID,
            id: "tx-open-prop",
            kind: TxKind::Trade,
            status: TxStatus::Proposed,
            amount: 300,
            reversed_total: 0,
            original_tx_id: None,
        },
    ];

    let entries = vec![
        EntryRow {
            network_id: NET_ID,
            id: "ent-1",
            tx_id: "tx-grant-1",
            account_id: "acct-sys",
            amount: -1_000,
            ledger_seq: 1,
            posted_at: 1_700_000_001_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-2",
            tx_id: "tx-grant-1",
            account_id: "acct-a",
            amount: 1_000,
            ledger_seq: 1,
            posted_at: 1_700_000_001_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-3",
            tx_id: "tx-trade-1",
            account_id: "acct-a",
            amount: -2_500,
            ledger_seq: 2,
            posted_at: 1_700_000_002_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-4",
            tx_id: "tx-trade-1",
            account_id: "acct-b",
            amount: 2_500,
            ledger_seq: 2,
            posted_at: 1_700_000_002_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-5",
            tx_id: "tx-rev-1",
            account_id: "acct-b",
            amount: -500,
            ledger_seq: 3,
            posted_at: 1_700_000_003_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-6",
            tx_id: "tx-rev-1",
            account_id: "acct-a",
            amount: 500,
            ledger_seq: 3,
            posted_at: 1_700_000_003_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-7",
            tx_id: "tx-adj-1",
            account_id: "acct-sys",
            amount: -200,
            ledger_seq: 4,
            posted_at: 1_700_000_004_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-8",
            tx_id: "tx-adj-1",
            account_id: "acct-b",
            amount: 200,
            ledger_seq: 4,
            posted_at: 1_700_000_004_000,
        },
    ];

    let credit_checks = vec![
        CreditCheckRow {
            entry_id: "ent-1",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_001_000,
                policy_version: 1,
                balance_before: 0,
                is_system: true,
                limit_override: None,
                effective_limit: 5_000,
            }),
        },
        CreditCheckRow {
            entry_id: "ent-3",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_002_000,
                policy_version: 1,
                balance_before: 1_000,
                is_system: false,
                limit_override: None,
                effective_limit: 5_000,
            }),
        },
        CreditCheckRow {
            entry_id: "ent-5",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_003_000,
                policy_version: 1,
                balance_before: 2_500,
                is_system: false,
                limit_override: None,
                effective_limit: 5_000,
            }),
        },
        CreditCheckRow {
            entry_id: "ent-7",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_004_000,
                policy_version: 1,
                balance_before: -1_000,
                is_system: true,
                limit_override: None,
                effective_limit: 5_000,
            }),
        },
    ];

    let mut platform_events = Vec::new();
    push_audit(
        &mut platform_events,
        AuditSpec {
            network_id: "",
            id: "ev-plat-1",
            occurred_at_ms: 1_700_000_000_100,
            actor_type: "platform_operator",
            actor_id: "op-1",
            action: "network.created",
            target_type: "network",
            target_id: NET_ID,
            subject_ids: &[],
        },
    );

    let mut audit_events = Vec::new();
    push_audit(
        &mut audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-net-1",
            occurred_at_ms: 1_700_000_001_000,
            actor_type: "system",
            actor_id: "",
            action: "grant.posted",
            target_type: "transaction",
            target_id: "tx-grant-1",
            subject_ids: &["member-a"],
        },
    );
    push_audit(
        &mut audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-net-2",
            occurred_at_ms: 1_700_000_001_500,
            actor_type: "member",
            actor_id: "member-a",
            action: "transaction.proposed",
            target_type: "transaction",
            target_id: "tx-trade-1",
            subject_ids: &["member-a", "member-b"],
        },
    );
    push_audit(
        &mut audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-net-3",
            occurred_at_ms: 1_700_000_002_000,
            actor_type: "member",
            actor_id: "member-b",
            action: "transaction.completed",
            target_type: "transaction",
            target_id: "tx-trade-1",
            subject_ids: &["member-a", "member-b"],
        },
    );
    push_audit(
        &mut audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-net-4",
            occurred_at_ms: 1_700_000_003_000,
            actor_type: "network_administrator",
            actor_id: "member-admin",
            action: "transaction.reversed",
            target_type: "transaction",
            target_id: "tx-rev-1",
            subject_ids: &["member-a", "member-b"],
        },
    );
    push_audit(
        &mut audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-net-5",
            occurred_at_ms: 1_700_000_004_000,
            actor_type: "network_administrator",
            actor_id: "member-admin",
            action: "adjustment.posted",
            target_type: "transaction",
            target_id: "tx-adj-1",
            subject_ids: &["member-b"],
        },
    );

    Fixture {
        policies,
        accounts,
        transactions,
        entries,
        credit_checks,
        audit_events,
        platform_events,
    }
}

impl Fixture {
    fn snapshot(&self) -> LedgerSnapshot<'_> {
        LedgerSnapshot {
            network_id: NET_ID,
            policies: &self.policies,
            accounts: &self.accounts,
            transactions: &self.transactions,
            entries: &self.entries,
            credit_checks: &self.credit_checks,
        }
    }

    fn head(&self) -> Option<(i64, &str)> {
        self.audit_events.last().map(|e| (e.seq, e.hash.as_str()))
    }

    fn live_db_id(&self) -> String {
        anchor_db_id_from_events(self.platform_events.iter().chain(self.audit_events.iter()))
    }

    fn v2_anchor(&self, net_seq_idx: usize, mac_key: Option<&[u8]>) -> AuditAnchor {
        let net_ev = &self.audit_events[net_seq_idx];
        let plat_ev = self.platform_events.last().expect("platform event");
        let mut anchor = AuditAnchor {
            version: ANCHOR_VERSION_V2,
            created_at: "2026-12-30T00:00:00Z".to_string(),
            db_id: self.live_db_id(),
            networks: vec![AnchorNetwork {
                network_id: NET_ID.to_string(),
                slug: "demo".to_string(),
                seq: net_ev.seq,
                hash: net_ev.hash.clone(),
            }],
            platform: Some(AnchorCheckpoint {
                seq: plat_ev.seq,
                hash: plat_ev.hash.clone(),
            }),
            mac: None,
        };
        if let Some(key) = mac_key {
            anchor.mac = Some(compute_anchor_mac(&anchor, key).expect("mac"));
        }
        anchor
    }
}

fn synthetic_signer(seed_byte: u8, id: &str) -> Ed25519CheckpointSigner {
    Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes([seed_byte; 32]), id)
        .expect("signer")
}

#[test]
fn guarantee_level_ordering_and_wire_strings() {
    assert_eq!(GuaranteeLevel::Failed.as_str(), "failed");
    assert_eq!(
        GuaranteeLevel::SelfConsistentOnly.as_str(),
        "self_consistent_only"
    );
    assert_eq!(GuaranteeLevel::HmacAnchored.as_str(), "hmac_anchored");
    assert_eq!(
        GuaranteeLevel::ExternallyCheckpointed.as_str(),
        "externally_checkpointed"
    );
    assert_eq!(GuaranteeLevel::QuorumAttested.as_str(), "quorum_attested");

    assert!(GuaranteeLevel::Failed < GuaranteeLevel::SelfConsistentOnly);
    assert!(GuaranteeLevel::SelfConsistentOnly < GuaranteeLevel::HmacAnchored);
    assert!(GuaranteeLevel::HmacAnchored < GuaranteeLevel::ExternallyCheckpointed);
    assert!(GuaranteeLevel::ExternallyCheckpointed < GuaranteeLevel::QuorumAttested);

    assert_eq!(
        GuaranteeLevel::QuorumAttested.to_string(),
        "quorum_attested"
    );
    assert_eq!(
        expected_settlement_audit_action(TxKind::Trade),
        "transaction.completed"
    );
    assert_eq!(
        expected_settlement_audit_action(TxKind::Reversal),
        "transaction.reversed"
    );
    assert_eq!(
        expected_settlement_audit_action(TxKind::Adjustment),
        "adjustment.posted"
    );
    assert_eq!(
        expected_settlement_audit_action(TxKind::Grant),
        "grant.posted"
    );
}

#[test]
fn all_five_guarantee_levels_end_to_end() {
    let fx = standard_fixture();
    let snap = fx.snapshot();
    let key = [0x42u8; 32];
    let live_db_id = fx.live_db_id();

    // 1. SelfConsistentOnly
    let rep_self = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(rep_self.ok, "findings: {:?}", rep_self.findings);
    assert_eq!(rep_self.guarantee_level, GuaranteeLevel::SelfConsistentOnly);
    assert_eq!(rep_self.observed_ledger_seq, 4);
    assert_eq!(
        rep_self.checks_executed,
        vec![
            "cps002.snapshot_invariants",
            "cps013.audit_chain",
            "cps002.led6_settlement_audit",
        ]
    );
    assert!(!rep_self.trust_assumptions.is_empty());
    assert!(!rep_self.residual_risks.is_empty());
    assert!(rep_self
        .snapshot_report
        .as_ref()
        .is_some_and(|r| r.is_clean()));
    assert!(rep_self.audit_report.is_valid());
    assert_eq!(rep_self.anchor_auth, None);
    assert_eq!(rep_self.anchor_chain_report, None);

    // 2. HmacAnchored (with post-anchor growth: anchored at seq 3, live ends at seq 5)
    let anchor = fx.v2_anchor(2, Some(&key));
    let rep_anchor = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &anchor,
            mac_key: Some(&key),
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: true,
        }),
        checkpoint: None,
    });
    assert!(rep_anchor.ok, "findings: {:?}", rep_anchor.findings);
    assert_eq!(rep_anchor.guarantee_level, GuaranteeLevel::HmacAnchored);
    assert_eq!(rep_anchor.anchor_auth, Some(AnchorAuthStatus::Verified));
    assert!(rep_anchor
        .anchor_chain_report
        .as_ref()
        .is_some_and(|r| r.ok && r.scopes_checked == 2));
    assert_eq!(
        rep_anchor.checks_executed,
        vec![
            "cps002.snapshot_invariants",
            "cps013.audit_chain",
            "cps002.led6_settlement_audit",
            "cps013.anchor_mac",
            "cps013.anchor_chain",
        ]
    );

    // 3. ExternallyCheckpointed (single Ed25519 signer — both explicit signer_id and default hex id)
    let w1 = synthetic_signer(0x11, "witness-1");
    let w_hex = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x19; 32]));
    let payload = CheckpointPayload {
        network_id: NET_ID.to_string(),
        audit_seq: 3,
        audit_hash: fx.audit_events[2].hash.clone(),
        ledger_seq: 2,
        backup_seq: 1,
        created_at_ms: 1_700_000_005_000,
    };
    let signed_named = w1.sign_checkpoint(&payload).expect("sign named");
    let pk_named = w1.public_key();
    let rep_single = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &signed_named,
            verifier: &pk_named,
        }),
    });
    assert!(rep_single.ok, "findings: {:?}", rep_single.findings);
    assert_eq!(
        rep_single.guarantee_level,
        GuaranteeLevel::ExternallyCheckpointed
    );
    assert_eq!(
        rep_single.checks_executed,
        vec![
            "cps002.snapshot_invariants",
            "cps013.audit_chain",
            "cps002.led6_settlement_audit",
            "cps013.checkpoint_single",
        ]
    );

    let signed_hex = w_hex.sign_checkpoint(&payload).expect("sign hex");
    let pk_hex = w_hex.public_key();
    let rep_single_hex = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &signed_hex,
            verifier: &pk_hex,
        }),
    });
    assert!(rep_single_hex.ok);
    assert_eq!(
        rep_single_hex.guarantee_level,
        GuaranteeLevel::ExternallyCheckpointed
    );

    // 4. QuorumAttested (2-of-3 Ed25519 quorum, combined with verified HMAC anchor)
    let w2 = synthetic_signer(0x22, "witness-2");
    let w3 = synthetic_signer(0x33, "witness-3");
    let quorum_verifier = Ed25519QuorumVerifier::new(
        [
            ("witness-1".to_string(), w1.public_key()),
            ("witness-2".to_string(), w2.public_key()),
            ("witness-3".to_string(), w3.public_key()),
        ],
        2,
    )
    .expect("2-of-3 quorum");
    let mut quorum_cp = QuorumCheckpoint::new(payload.clone());
    quorum_cp
        .push_signed(&w1.sign_checkpoint(&payload).expect("sig1"))
        .expect("push1");
    quorum_cp
        .push_signed(&w3.sign_checkpoint(&payload).expect("sig3"))
        .expect("push3");

    let rep_quorum = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &anchor,
            mac_key: Some(&key),
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: true,
        }),
        checkpoint: Some(CheckpointBinding::Quorum {
            checkpoint: &quorum_cp,
            verifier: &quorum_verifier,
        }),
    });
    assert!(rep_quorum.ok, "findings: {:?}", rep_quorum.findings);
    assert_eq!(rep_quorum.guarantee_level, GuaranteeLevel::QuorumAttested);
    assert!(
        rep_quorum.residual_risks.is_empty(),
        "unexpected residual risks for strict quorum bundle: {:?}",
        rep_quorum.residual_risks
    );
    assert_eq!(
        rep_quorum.checks_executed,
        vec![
            "cps002.snapshot_invariants",
            "cps013.audit_chain",
            "cps002.led6_settlement_audit",
            "cps013.anchor_mac",
            "cps013.anchor_chain",
            "cps013.checkpoint_quorum",
        ]
    );

    // 5. Failed (tampered balance alongside otherwise valid quorum)
    let mut bad_fx = standard_fixture();
    bad_fx.accounts[1].balance += 1;
    let bad_snap = bad_fx.snapshot();
    let rep_failed = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &bad_snap,
        audit_events: &bad_fx.audit_events,
        expected_audit_head: bad_fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Quorum {
            checkpoint: &quorum_cp,
            verifier: &quorum_verifier,
        }),
    });
    assert!(!rep_failed.ok);
    assert_eq!(rep_failed.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep_failed.findings.iter().any(|f| matches!(
        f,
        BundleFinding::SnapshotInvariant(SnapshotFinding::BalanceMismatch {
            account_id: "acct-a",
            ..
        })
    )));
}

#[test]
fn d2_unauthenticated_and_missing_mac_anchors_never_promote_and_fail_closed_when_required() {
    let fx = standard_fixture();
    let snap = fx.snapshot();
    let key = [0x55u8; 32];
    let live_db_id = fx.live_db_id();

    let unsigned_anchor = fx.v2_anchor(4, None);
    let signed_anchor = fx.v2_anchor(4, Some(&key));

    // Case 1: Unauthenticated (no MAC, no key), require_authenticated_mac = false
    let rep_unauth = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &unsigned_anchor,
            mac_key: None,
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: false,
        }),
        checkpoint: None,
    });
    assert!(rep_unauth.ok, "findings: {:?}", rep_unauth.findings);
    assert_eq!(
        rep_unauth.anchor_auth,
        Some(AnchorAuthStatus::Unauthenticated)
    );
    assert_eq!(
        rep_unauth.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly,
        "D2: Unauthenticated anchor MUST NOT promote to HmacAnchored"
    );
    assert!(rep_unauth
        .residual_risks
        .iter()
        .any(|r| r.contains("unauthenticated") || r.contains("hmac_anchored")));

    // Case 2: MissingMac (no MAC, key provided), require_authenticated_mac = false
    let rep_missing = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &unsigned_anchor,
            mac_key: Some(&key),
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: false,
        }),
        checkpoint: None,
    });
    assert!(rep_missing.ok, "findings: {:?}", rep_missing.findings);
    assert_eq!(rep_missing.anchor_auth, Some(AnchorAuthStatus::MissingMac));
    assert_eq!(
        rep_missing.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly,
        "D2: MissingMac anchor MUST NOT promote to HmacAnchored"
    );
    assert!(rep_missing
        .residual_risks
        .iter()
        .any(|r| r.contains("MissingMac")));

    // Case 3: KeyMissingForMac (MAC present, no key), require_authenticated_mac = false
    let rep_key_missing = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &signed_anchor,
            mac_key: None,
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: false,
        }),
        checkpoint: None,
    });
    assert!(
        rep_key_missing.ok,
        "findings: {:?}",
        rep_key_missing.findings
    );
    assert_eq!(
        rep_key_missing.anchor_auth,
        Some(AnchorAuthStatus::KeyMissingForMac)
    );
    assert_eq!(
        rep_key_missing.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly,
        "D2: KeyMissingForMac MUST NOT promote to HmacAnchored"
    );

    // Cases 4-6: ALL THREE MUST FAIL CLOSED when require_authenticated_mac == true!
    for (label, anchor_ref, mac_key, expected_status) in [
        (
            "Unauthenticated",
            &unsigned_anchor,
            None,
            AnchorAuthStatus::Unauthenticated,
        ),
        (
            "MissingMac",
            &unsigned_anchor,
            Some(key.as_slice()),
            AnchorAuthStatus::MissingMac,
        ),
        (
            "KeyMissingForMac",
            &signed_anchor,
            None,
            AnchorAuthStatus::KeyMissingForMac,
        ),
    ] {
        let rep = verify_offline_bundle(&OfflineBundleInput {
            snapshot: &snap,
            audit_events: &fx.audit_events,
            expected_audit_head: fx.head(),
            audit_options: AuditVerifyOptions::default(),
            verify_led6_settlement_audit: true,
            anchor: Some(AnchorBinding {
                anchor: anchor_ref,
                mac_key,
                live_db_id: &live_db_id,
                platform_events: &fx.platform_events,
                require_authenticated_mac: true,
            }),
            checkpoint: None,
        });
        assert!(!rep.ok, "{label} must fail closed");
        assert_eq!(rep.guarantee_level, GuaranteeLevel::Failed);
        assert_eq!(rep.anchor_auth, Some(expected_status));
        assert!(
            rep.findings
                .iter()
                .any(|f| matches!(f, BundleFinding::AnchorAuthFailed(_))),
            "{label} expected AnchorAuthFailed, got {:?}",
            rep.findings
        );
    }

    // Case 7: Wrong MAC key ALWAYS fails even if require_authenticated_mac == false
    let wrong_key = [0x99u8; 32];
    let rep_bad_mac = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &signed_anchor,
            mac_key: Some(&wrong_key),
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: false,
        }),
        checkpoint: None,
    });
    assert!(!rep_bad_mac.ok);
    assert_eq!(rep_bad_mac.guarantee_level, GuaranteeLevel::Failed);
    assert_eq!(rep_bad_mac.anchor_auth, None);
    assert!(rep_bad_mac
        .findings
        .iter()
        .any(|f| matches!(f, BundleFinding::AnchorAuthFailed(_))));

    // Case 8: Anchor chain discrepancy (wrong live_db_id) fails with AnchorChain(DbIdMismatch)
    let rep_dbid = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &signed_anchor,
            mac_key: Some(&key),
            live_db_id: "0000000000000000",
            platform_events: &fx.platform_events,
            require_authenticated_mac: true,
        }),
        checkpoint: None,
    });
    assert!(!rep_dbid.ok);
    assert_eq!(rep_dbid.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep_dbid.findings.iter().any(|f| matches!(
        f,
        BundleFinding::AnchorChain(AnchorChainFinding::DbIdMismatch { .. })
    )));
}

#[test]
fn led6_detects_missing_trade_reversal_adjustment_and_grant_audit_events() {
    // 1. Rebuild valid audit chain omitting transaction.completed and transaction.reversed
    let mut fx = standard_fixture();
    fx.audit_events.clear();
    push_audit(
        &mut fx.audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-only-grant",
            occurred_at_ms: 1_700_000_001_000,
            actor_type: "system",
            actor_id: "",
            action: "grant.posted",
            target_type: "transaction",
            target_id: "tx-grant-1",
            subject_ids: &["member-a"],
        },
    );
    // Deliberately put tx-trade-1 ONLY in subject_ids with wrong target_type/target_id
    // to prove we match Go's exact (action, target_type="transaction", target_id=tx.id).
    push_audit(
        &mut fx.audit_events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-wrong-target",
            occurred_at_ms: 1_700_000_002_000,
            actor_type: "member",
            actor_id: "member-b",
            action: "transaction.completed",
            target_type: "member",
            target_id: "member-a",
            subject_ids: &["tx-trade-1"],
        },
    );

    let snap = fx.snapshot();
    let rep = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(!rep.ok);
    assert_eq!(rep.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep
        .findings
        .contains(&BundleFinding::MissingSettlementAudit {
            tx_id: "tx-trade-1".to_string(),
            expected_event_type: "transaction.completed",
        }));
    assert!(rep
        .findings
        .contains(&BundleFinding::MissingSettlementAudit {
            tx_id: "tx-rev-1".to_string(),
            expected_event_type: "transaction.reversed",
        }));
    assert!(rep
        .findings
        .contains(&BundleFinding::MissingSettlementAudit {
            tx_id: "tx-adj-1".to_string(),
            expected_event_type: "adjustment.posted",
        }));
    // tx-grant-1 WAS present, and tx-open-prop is unposted (Proposed) so neither fails.
    assert!(!rep.findings.iter().any(|f| matches!(
        f,
        BundleFinding::MissingSettlementAudit { tx_id, .. }
            if tx_id == "tx-grant-1" || tx_id == "tx-open-prop"
    )));

    // 2. Disabling LED-6 lets the same chain pass at SelfConsistentOnly with explicit residual risk.
    let rep_no_led6 = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: false,
        anchor: None,
        checkpoint: None,
    });
    assert!(rep_no_led6.ok, "findings: {:?}", rep_no_led6.findings);
    assert_eq!(
        rep_no_led6.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly
    );
    assert!(!rep_no_led6
        .checks_executed
        .contains(&"cps002.led6_settlement_audit"));
    assert!(rep_no_led6
        .residual_risks
        .iter()
        .any(|r| r.contains("LED-6")));
}

#[test]
fn led6_covers_disputed_and_reversed_posted_trades() {
    let mut fx = standard_fixture();
    // Mark tx-trade-1 as Disputed — it is still posted and still requires transaction.completed.
    fx.transactions[1].status = TxStatus::Disputed;
    let snap = fx.snapshot();
    let rep_ok = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(rep_ok.ok, "findings: {:?}", rep_ok.findings);

    // Removing the audit log while keeping disputed tx must flag tx-trade-1.
    let rep_missing = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &[],
        expected_audit_head: None,
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(!rep_missing.ok);
    assert!(rep_missing
        .findings
        .contains(&BundleFinding::MissingSettlementAudit {
            tx_id: "tx-trade-1".to_string(),
            expected_event_type: "transaction.completed",
        }));
}

#[test]
fn audit_scope_mismatch_and_sa13_legacy_mode() {
    // 1. Audit scope mismatch
    let mut fx = standard_fixture();
    fx.audit_events.clear();
    push_audit(
        &mut fx.audit_events,
        AuditSpec {
            network_id: OTHER_NET_ID,
            id: "ev-foreign-1",
            occurred_at_ms: 1_700_000_001_000,
            actor_type: "system",
            actor_id: "",
            action: "grant.posted",
            target_type: "transaction",
            target_id: "tx-grant-1",
            subject_ids: &["member-a"],
        },
    );
    let snap = fx.snapshot();
    let rep_scope = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: false,
        anchor: None,
        checkpoint: None,
    });
    assert!(!rep_scope.ok);
    assert_eq!(rep_scope.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep_scope
        .findings
        .contains(&BundleFinding::AuditScopeMismatch {
            expected_network_id: NET_ID.to_string(),
            actual_network_id: OTHER_NET_ID.to_string(),
            seq: 1,
        }));

    // 2. SA-13 legacy_audit_without_head: passes without expected_audit_head, records residual risk
    let fx2 = standard_fixture();
    let snap2 = fx2.snapshot();

    let rep_default_no_head = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap2,
        audit_events: &fx2.audit_events,
        expected_audit_head: None,
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(!rep_default_no_head.ok);
    assert!(rep_default_no_head
        .findings
        .contains(&BundleFinding::AuditChain(AuditFinding::MissingAuditHead {
            chain_end_seq: 5,
        })));

    let rep_legacy = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap2,
        audit_events: &fx2.audit_events,
        expected_audit_head: None,
        audit_options: AuditVerifyOptions {
            legacy_audit_without_head: true,
        },
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(rep_legacy.ok, "findings: {:?}", rep_legacy.findings);
    assert_eq!(
        rep_legacy.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly
    );
    assert!(rep_legacy
        .residual_risks
        .iter()
        .any(|r| r.contains("SA-13")));

    // 3. SA-13 combined with external checkpoint STILL fails closed on missing audit_heads
    let w1 = synthetic_signer(0x11, "witness-1");
    let cp_payload = CheckpointPayload {
        network_id: NET_ID.to_string(),
        audit_seq: 5,
        audit_hash: fx2.audit_events[4].hash.clone(),
        ledger_seq: 4,
        backup_seq: 1,
        created_at_ms: 1_700_000_005_000,
    };
    let signed = w1.sign_checkpoint(&cp_payload).expect("sign");
    let pk = w1.public_key();
    let rep_legacy_cp = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap2,
        audit_events: &fx2.audit_events,
        expected_audit_head: None,
        audit_options: AuditVerifyOptions {
            legacy_audit_without_head: true,
        },
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &signed,
            verifier: &pk,
        }),
    });
    assert!(!rep_legacy_cp.ok);
    assert_eq!(rep_legacy_cp.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep_legacy_cp.findings.iter().any(|f| matches!(
        f,
        BundleFinding::CheckpointFailed(CheckpointChainError::AuditChainInvalid(_))
    )));
}

#[test]
fn snapshot_input_error_negative_ledger_seq_and_legacy_credit_coverage() {
    // 1. SnapshotInputError (transient Accepted status)
    let mut fx = standard_fixture();
    fx.transactions[4].status = TxStatus::Accepted;
    let snap = fx.snapshot();
    let rep = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(!rep.ok);
    assert_eq!(rep.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep.snapshot_report.is_none());
    assert!(rep
        .findings
        .iter()
        .any(|f| matches!(f, BundleFinding::SnapshotInputError(_))));

    // 2. Negative entry.ledger_seq fails closed cleanly
    let mut fx_neg = standard_fixture();
    fx_neg.entries[0].ledger_seq = -7;
    let snap_neg = fx_neg.snapshot();
    let rep_neg = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap_neg,
        audit_events: &fx_neg.audit_events,
        expected_audit_head: fx_neg.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(!rep_neg.ok);
    assert_eq!(rep_neg.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep_neg
        .findings
        .iter()
        .any(|f| matches!(f, BundleFinding::SnapshotInputError(msg) if msg.contains("negative ledger_seq"))));

    // 3. Legacy unverified debit passes snapshot checks with partial-coverage residual risk
    let mut fx_legacy_debit = standard_fixture();
    fx_legacy_debit.credit_checks[1].evidence = CreditEvidence::LegacyUnverified;
    let snap_leg = fx_legacy_debit.snapshot();
    let rep_leg = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap_leg,
        audit_events: &fx_legacy_debit.audit_events,
        expected_audit_head: fx_legacy_debit.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(rep_leg.ok, "findings: {:?}", rep_leg.findings);
    assert!(rep_leg
        .snapshot_report
        .as_ref()
        .is_some_and(|r| !r.coverage.is_complete()));
    assert!(rep_leg
        .residual_risks
        .iter()
        .any(|r| r.contains("legacy_unverified")));
}

#[test]
fn forged_checkpoint_quorum_rolled_back_ledger_seq_and_empty_network_scope() {
    let fx = standard_fixture();
    let snap = fx.snapshot();

    let w1 = synthetic_signer(0x61, "witness-1");
    let w2 = synthetic_signer(0x62, "witness-2");
    let w3 = synthetic_signer(0x63, "witness-3");
    let pk1 = w1.public_key();
    let quorum_verifier = Ed25519QuorumVerifier::new(
        [
            ("witness-1".to_string(), w1.public_key()),
            ("witness-2".to_string(), w2.public_key()),
            ("witness-3".to_string(), w3.public_key()),
        ],
        2,
    )
    .expect("quorum");

    let valid_payload = CheckpointPayload {
        network_id: NET_ID.to_string(),
        audit_seq: 5,
        audit_hash: fx.audit_events[4].hash.clone(),
        ledger_seq: 4,
        backup_seq: 1,
        created_at_ms: 1_700_000_010_000,
    };

    // 1. Forged single checkpoint signature
    let mut forged = w1.sign_checkpoint(&valid_payload).expect("sign");
    forged.signature_hex = "00".repeat(64);
    let rep_forged = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &forged,
            verifier: &pk1,
        }),
    });
    assert!(!rep_forged.ok);
    assert_eq!(rep_forged.guarantee_level, GuaranteeLevel::Failed);
    assert!(matches!(
        rep_forged.findings.as_slice(),
        [BundleFinding::CheckpointFailed(
            CheckpointChainError::InvalidSignature(CheckpointError::InvalidSignature)
        )]
    ));

    // 2. Empty signer_id on single checkpoint fails closed
    let mut empty_id = w1.sign_checkpoint(&valid_payload).expect("sign");
    empty_id.signer_id.clear();
    let rep_empty_id = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &empty_id,
            verifier: &pk1,
        }),
    });
    assert!(!rep_empty_id.ok);
    assert!(matches!(
        rep_empty_id.findings.as_slice(),
        [BundleFinding::CheckpointFailed(
            CheckpointChainError::InvalidSignature(CheckpointError::EmptySignerId)
        )]
    ));

    // 3. Insufficient quorum (1-of-3)
    let mut short_q = QuorumCheckpoint::new(valid_payload.clone());
    short_q
        .push_signed(&w1.sign_checkpoint(&valid_payload).expect("sig1"))
        .expect("push1");
    let rep_short_q = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Quorum {
            checkpoint: &short_q,
            verifier: &quorum_verifier,
        }),
    });
    assert!(!rep_short_q.ok);
    assert!(matches!(
        rep_short_q.findings.as_slice(),
        [BundleFinding::CheckpointFailed(
            CheckpointChainError::InvalidQuorum(QuorumError::InsufficientQuorum {
                verified: 1,
                required: 2,
            })
        )]
    ));

    // 4. Rolled-back ledger_seq (checkpoint attests ledger_seq=5, live snapshot has max 4)
    let ahead_payload = CheckpointPayload {
        ledger_seq: 5,
        ..valid_payload.clone()
    };
    let mut ahead_q = QuorumCheckpoint::new(ahead_payload.clone());
    ahead_q
        .push_signed(&w1.sign_checkpoint(&ahead_payload).expect("sig1"))
        .expect("push1");
    ahead_q
        .push_signed(&w2.sign_checkpoint(&ahead_payload).expect("sig2"))
        .expect("push2");
    let rep_rollback = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Quorum {
            checkpoint: &ahead_q,
            verifier: &quorum_verifier,
        }),
    });
    assert!(!rep_rollback.ok);
    assert_eq!(rep_rollback.guarantee_level, GuaranteeLevel::Failed);
    assert!(matches!(
        rep_rollback.findings.as_slice(),
        [BundleFinding::CheckpointFailed(
            CheckpointChainError::LedgerSeqBehind {
                checkpoint: 5,
                live: 4,
            }
        )]
    ));

    // 5. Empty snapshot + empty audit chain with genesis checkpoint from WRONG network MUST fail!
    let empty_snap = LedgerSnapshot {
        network_id: NET_ID,
        policies: &[],
        accounts: &[],
        transactions: &[],
        entries: &[],
        credit_checks: &[],
    };
    let foreign_genesis = CheckpointPayload {
        network_id: OTHER_NET_ID.to_string(),
        audit_seq: 0,
        audit_hash: String::new(),
        ledger_seq: 0,
        backup_seq: 1,
        created_at_ms: 1_700_000_000_000,
    };
    let foreign_signed = w1.sign_checkpoint(&foreign_genesis).expect("sign");
    let rep_foreign = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &empty_snap,
        audit_events: &[],
        expected_audit_head: None,
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &foreign_signed,
            verifier: &pk1,
        }),
    });
    assert!(!rep_foreign.ok);
    assert_eq!(rep_foreign.guarantee_level, GuaranteeLevel::Failed);
    assert!(matches!(
        rep_foreign.findings.as_slice(),
        [BundleFinding::CheckpointFailed(
            CheckpointChainError::ScopeMismatch { .. }
        )]
    ));

    // Matching genesis checkpoint on empty snapshot succeeds at ExternallyCheckpointed
    let ok_genesis = CheckpointPayload {
        network_id: NET_ID.to_string(),
        ..foreign_genesis
    };
    let ok_signed = w1.sign_checkpoint(&ok_genesis).expect("sign");
    let rep_empty_ok = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &empty_snap,
        audit_events: &[],
        expected_audit_head: None,
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &ok_signed,
            verifier: &pk1,
        }),
    });
    assert!(rep_empty_ok.ok, "findings: {:?}", rep_empty_ok.findings);
    assert_eq!(rep_empty_ok.observed_ledger_seq, 0);
    assert_eq!(
        rep_empty_ok.guarantee_level,
        GuaranteeLevel::ExternallyCheckpointed
    );
}

#[test]
fn bundle_finding_display_renders_every_variant_cleanly() {
    let samples: Vec<BundleFinding<'static>> = vec![
        BundleFinding::SnapshotInputError("duplicate row".to_string()),
        BundleFinding::SnapshotInvariant(SnapshotFinding::BalanceMismatch {
            account_id: "acct-a",
            cached: 10,
            summed: 0,
        }),
        BundleFinding::SnapshotInvariant(SnapshotFinding::PostedEntriesInvalid {
            tx_id: "tx-1",
            count: 1,
            sum: -50,
        }),
        BundleFinding::SnapshotInvariant(SnapshotFinding::UnpostedHasEntries {
            tx_id: "tx-2",
            count: 2,
        }),
        BundleFinding::SnapshotInvariant(SnapshotFinding::NetworkNotZeroSum {
            balances: 10,
            entries: 0,
        }),
        BundleFinding::SnapshotInvariant(SnapshotFinding::ReversalMismatch {
            tx_id: "tx-1",
            recorded: 0,
            summed: 50,
        }),
        BundleFinding::SnapshotInvariant(SnapshotFinding::Credit {
            entry_id: "ent-1",
            problem: CreditProblem::MissingWitness,
        }),
        BundleFinding::SnapshotInvariant(SnapshotFinding::Credit {
            entry_id: "ent-2",
            problem: CreditProblem::OverLimit {
                account_id: "acct-a",
                balance: -6_000,
                limit: 5_000,
            },
        }),
        BundleFinding::AuditScopeMismatch {
            expected_network_id: NET_ID.to_string(),
            actual_network_id: OTHER_NET_ID.to_string(),
            seq: 2,
        },
        BundleFinding::AuditChain(AuditFinding::MissingAuditHead { chain_end_seq: 3 }),
        BundleFinding::MissingSettlementAudit {
            tx_id: "tx-1".to_string(),
            expected_event_type: "transaction.completed",
        },
        BundleFinding::AnchorAuthFailed("mac mismatch".to_string()),
        BundleFinding::AnchorChain(AnchorChainFinding::ScopeHashMismatch {
            scope: NET_ID.to_string(),
            seq: 1,
        }),
        BundleFinding::CheckpointFailed(CheckpointChainError::LedgerSeqBehind {
            checkpoint: 5,
            live: 4,
        }),
    ];

    for finding in &samples {
        let rendered = finding.to_string();
        assert!(!rendered.is_empty(), "empty Display for {finding:?}");
    }
}

#[test]
fn anchor_structural_error_and_empty_key_fail_cleanly_without_duplicates() {
    let fx = standard_fixture();
    let snap = fx.snapshot();
    let live_db_id = fx.live_db_id();
    let key = [0x44u8; 32];

    // 1. Structural AnchorError (unsupported version) produces a single AnchorAuthFailed finding.
    let mut bad_ver = fx.v2_anchor(4, Some(&key));
    bad_ver.version = 99;
    let rep_ver = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &bad_ver,
            mac_key: Some(&key),
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: true,
        }),
        checkpoint: None,
    });
    assert!(!rep_ver.ok);
    assert_eq!(rep_ver.guarantee_level, GuaranteeLevel::Failed);
    assert_eq!(rep_ver.anchor_auth, None);
    assert_eq!(rep_ver.anchor_chain_report, None);
    assert_eq!(
        rep_ver.findings.len(),
        1,
        "structural anchor error must not be duplicated: {:?}",
        rep_ver.findings
    );
    assert!(matches!(
        &rep_ver.findings[0],
        BundleFinding::AnchorAuthFailed(msg) if msg.contains("99")
    ));

    // 2. Empty HMAC key slice Some(&[]) fails closed with AnchorAuthFailed.
    let good_anchor = fx.v2_anchor(4, Some(&key));
    let rep_empty_key = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &fx.audit_events,
        expected_audit_head: fx.head(),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &good_anchor,
            mac_key: Some(&[]),
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: false,
        }),
        checkpoint: None,
    });
    assert!(!rep_empty_key.ok);
    assert_eq!(rep_empty_key.guarantee_level, GuaranteeLevel::Failed);
    assert_eq!(rep_empty_key.anchor_auth, None);
    assert!(rep_empty_key
        .findings
        .iter()
        .any(|f| matches!(f, BundleFinding::AnchorAuthFailed(_))));
}

#[test]
fn full_history_rewrite_caught_by_both_anchor_and_checkpoint() {
    let fx = standard_fixture();
    let key = [0x77u8; 32];
    let live_db_id = fx.live_db_id();
    let anchor = fx.v2_anchor(2, Some(&key));

    let w1 = synthetic_signer(0x71, "witness-1");
    let pk1 = w1.public_key();
    let payload = CheckpointPayload {
        network_id: NET_ID.to_string(),
        audit_seq: 3,
        audit_hash: fx.audit_events[2].hash.clone(),
        ledger_seq: 2,
        backup_seq: 1,
        created_at_ms: 1_700_000_005_000,
    };
    let signed_cp = w1.sign_checkpoint(&payload).expect("sign");

    // Rewrite the entire network audit chain with valid hashes and matching new audit_head,
    // altering one field on event 3 so the chain looks self-consistent internally.
    let mut rewritten_events = Vec::new();
    for ev in &fx.audit_events {
        let mut cloned = ev.clone();
        cloned.prev_hash = rewritten_events
            .last()
            .map(|e: &AuditEventRecord| e.hash.clone())
            .unwrap_or_default();
        if cloned.seq == 3 {
            cloned.reason = "rewritten-history".to_string();
        }
        cloned.hash = audit_hash(&cloned);
        rewritten_events.push(cloned);
    }
    let rewritten_head = rewritten_events.last().map(|e| (e.seq, e.hash.as_str()));

    let snap = fx.snapshot();
    // Without external anchor/checkpoint, the rewritten chain is internally self-consistent.
    let rep_no_ext = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &rewritten_events,
        expected_audit_head: rewritten_head,
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(rep_no_ext.ok);
    assert_eq!(
        rep_no_ext.guarantee_level,
        GuaranteeLevel::SelfConsistentOnly
    );

    // With BOTH anchor and checkpoint, BOTH detect the history rewrite at seq 3!
    let rep_caught = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snap,
        audit_events: &rewritten_events,
        expected_audit_head: rewritten_head,
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: Some(AnchorBinding {
            anchor: &anchor,
            mac_key: Some(&key),
            live_db_id: &live_db_id,
            platform_events: &fx.platform_events,
            require_authenticated_mac: true,
        }),
        checkpoint: Some(CheckpointBinding::Single {
            checkpoint: &signed_cp,
            verifier: &pk1,
        }),
    });
    assert!(!rep_caught.ok);
    assert_eq!(rep_caught.guarantee_level, GuaranteeLevel::Failed);
    assert!(rep_caught.findings.contains(&BundleFinding::AnchorChain(
        AnchorChainFinding::ScopeHashMismatch {
            scope: NET_ID.to_string(),
            seq: 3,
        }
    )));
    assert!(rep_caught
        .findings
        .contains(&BundleFinding::CheckpointFailed(
            CheckpointChainError::AuditHashMismatch { seq: 3 }
        )));
}

#[test]
fn fully_reversed_trade_and_shuffled_rows_are_verified_deterministically() {
    // Fully reversed trade: tx-trade-full (amount=500, reversed_total=500, status=Reversed)
    // plus its reversal tx-rev-full (amount=500, status=Completed).
    let policies = [PolicyRow {
        network_id: NET_ID,
        version: 1,
        default_credit_limit: 5_000,
    }];
    let accounts = [
        AccountRow {
            network_id: NET_ID,
            id: "acct-a",
            is_system: false,
            balance: 0,
        },
        AccountRow {
            network_id: NET_ID,
            id: "acct-b",
            is_system: false,
            balance: 0,
        },
    ];
    // Deliberately reverse transaction and entry order (ledger_seq 2 before 1).
    let transactions = [
        TransactionRow {
            network_id: NET_ID,
            id: "tx-rev-full",
            kind: TxKind::Reversal,
            status: TxStatus::Completed,
            amount: 500,
            reversed_total: 0,
            original_tx_id: Some("tx-trade-full"),
        },
        TransactionRow {
            network_id: NET_ID,
            id: "tx-trade-full",
            kind: TxKind::Trade,
            status: TxStatus::Reversed,
            amount: 500,
            reversed_total: 500,
            original_tx_id: None,
        },
    ];
    let entries = [
        EntryRow {
            network_id: NET_ID,
            id: "ent-4",
            tx_id: "tx-rev-full",
            account_id: "acct-a",
            amount: 500,
            ledger_seq: 2,
            posted_at: 1_700_000_002_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-3",
            tx_id: "tx-rev-full",
            account_id: "acct-b",
            amount: -500,
            ledger_seq: 2,
            posted_at: 1_700_000_002_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-2",
            tx_id: "tx-trade-full",
            account_id: "acct-b",
            amount: 500,
            ledger_seq: 1,
            posted_at: 1_700_000_001_000,
        },
        EntryRow {
            network_id: NET_ID,
            id: "ent-1",
            tx_id: "tx-trade-full",
            account_id: "acct-a",
            amount: -500,
            ledger_seq: 1,
            posted_at: 1_700_000_001_000,
        },
    ];
    let credit_checks = [
        CreditCheckRow {
            entry_id: "ent-3",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_002_000,
                policy_version: 1,
                balance_before: 500,
                is_system: false,
                limit_override: None,
                effective_limit: 5_000,
            }),
        },
        CreditCheckRow {
            entry_id: "ent-1",
            network_id: NET_ID,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: 1_700_000_001_000,
                policy_version: 1,
                balance_before: 0,
                is_system: false,
                limit_override: None,
                effective_limit: 5_000,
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

    let mut events = Vec::new();
    push_audit(
        &mut events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-1",
            occurred_at_ms: 1_700_000_001_000,
            actor_type: "member",
            actor_id: "member-b",
            action: "transaction.completed",
            target_type: "transaction",
            target_id: "tx-trade-full",
            subject_ids: &["member-a", "member-b"],
        },
    );
    push_audit(
        &mut events,
        AuditSpec {
            network_id: NET_ID,
            id: "ev-2",
            occurred_at_ms: 1_700_000_002_000,
            actor_type: "network_administrator",
            actor_id: "member-admin",
            action: "transaction.reversed",
            target_type: "transaction",
            target_id: "tx-rev-full",
            subject_ids: &["member-a", "member-b"],
        },
    );
    let head = (2_i64, events[1].hash.as_str());

    let rep_ok = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &events,
        expected_audit_head: Some(head),
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(rep_ok.ok, "findings: {:?}", rep_ok.findings);
    assert_eq!(rep_ok.observed_ledger_seq, 2);

    // Omitting both events yields deterministic BTreeSet-sorted LED-6 findings.
    let rep_missing = verify_offline_bundle(&OfflineBundleInput {
        snapshot: &snapshot,
        audit_events: &[],
        expected_audit_head: None,
        audit_options: AuditVerifyOptions::default(),
        verify_led6_settlement_audit: true,
        anchor: None,
        checkpoint: None,
    });
    assert!(!rep_missing.ok);
    assert_eq!(
        rep_missing.findings,
        vec![
            BundleFinding::MissingSettlementAudit {
                tx_id: "tx-rev-full".to_string(),
                expected_event_type: "transaction.reversed",
            },
            BundleFinding::MissingSettlementAudit {
                tx_id: "tx-trade-full".to_string(),
                expected_event_type: "transaction.completed",
            },
        ]
    );
}
