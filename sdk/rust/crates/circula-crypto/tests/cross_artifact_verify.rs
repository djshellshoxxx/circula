//! Cross-artifact cryptographic verification integration tests (CPS-013 §3.2, §4.1, §6.4).

use circula_crypto::anchor::{
    anchor_db_id, anchor_db_id_from_events, compute_anchor_mac, verify_anchor,
    verify_anchor_against_chains, AnchorAuthStatus, AnchorChainFinding, AnchorCheckpoint,
    AnchorError, AnchorNetwork, AuditAnchor, ANCHOR_VERSION_V1, ANCHOR_VERSION_V2,
};
use circula_crypto::audit::{
    audit_hash, verify_audit_chain, verify_audit_chain_with_options, AuditEventRecord,
    AuditFinding, AuditVerifyOptions,
};
use circula_crypto::checkpoint::{
    validate_payload_invariants, verify_checkpoint_against_audit_chain,
    verify_payload_against_audit_chain, verify_quorum_checkpoint,
    verify_quorum_checkpoint_against_audit_chain, CheckpointAttestation, CheckpointChainError,
    CheckpointError, CheckpointPayload, CheckpointSigner, Ed25519CheckpointSigner,
    Ed25519CheckpointVerifier, Ed25519QuorumVerifier, QuorumCheckpoint, QuorumError, RollbackError,
};
use circula_crypto::secret::SecretKey32;
use std::collections::BTreeMap;

fn build_chain(
    scope: &str,
    len: usize,
    start_ms: i64,
    id_prefix: &str,
    action: &str,
) -> Vec<AuditEventRecord> {
    let mut out = Vec::with_capacity(len);
    let mut prev = String::new();
    for i in 1..=len {
        let mut ev = AuditEventRecord {
            prev_hash: prev.clone(),
            id: format!("{id_prefix}-{i:04}"),
            network_id: scope.to_string(),
            seq: i as i64,
            occurred_at_ms: start_ms + (i as i64) * 1_000,
            actor_type: if scope.is_empty() {
                "platform_operator".to_string()
            } else {
                "member".to_string()
            },
            actor_id: format!("actor-{i}"),
            action: action.to_string(),
            target_type: "transaction".to_string(),
            target_id: format!("target-{i}"),
            request_id: format!("req-{i}"),
            summary_before: "{}".to_string(),
            summary_after: format!(r#"{{"seq":{i}}}"#),
            subject_ids: vec!["subj-b".to_string(), "subj-a".to_string()],
            ..Default::default()
        };
        let digest = audit_hash(&ev);
        ev.hash = digest.clone();
        prev = digest;
        out.push(ev);
    }
    out
}

fn make_signer(seed_byte: u8, id: &str) -> Ed25519CheckpointSigner {
    Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes([seed_byte; 32]), id)
        .expect("ed25519 signer")
}

// ============================================================================
// SA-13: AuditVerifyOptions / verify_audit_chain_with_options
// ============================================================================

#[test]
fn sa13_integration_default_vs_legacy_mode() {
    let chain = build_chain("net-1", 3, 1_700_000_000_000, "ev", "tx.completed");
    let tail = chain.last().unwrap();

    // Default options fail closed without head and match verify_audit_chain.
    let rep_default = verify_audit_chain_with_options(&chain, None, AuditVerifyOptions::default());
    let rep_plain = verify_audit_chain(&chain, None);
    assert_eq!(rep_default, rep_plain);
    assert_eq!(
        rep_default.findings,
        vec![AuditFinding::MissingAuditHead { chain_end_seq: 3 }]
    );

    // Legacy mode accepts valid chain without head and skips mismatched head.
    let legacy = AuditVerifyOptions {
        legacy_audit_without_head: true,
    };
    let rep_legacy = verify_audit_chain_with_options(&chain, None, legacy);
    assert!(rep_legacy.is_valid());
    assert_eq!(rep_legacy.events_checked, 3);
    assert_eq!(rep_legacy.last_seq, 3);
    assert_eq!(rep_legacy.last_hash, tail.hash);

    let rep_legacy_with_bad_head =
        verify_audit_chain_with_options(&chain, Some((1, "wrong-hash")), legacy);
    assert!(rep_legacy_with_bad_head.is_valid());

    // Legacy mode still catches tampering without adding MissingAuditHead.
    let mut tampered = chain.clone();
    tampered[1].summary_after = r#"{"seq":999}"#.to_string();
    let rep_tampered = verify_audit_chain_with_options(&tampered, None, legacy);
    assert_eq!(
        rep_tampered.findings,
        vec![AuditFinding::ContentHashMismatch { seq: 2 }]
    );

    // Empty chain in legacy mode.
    let rep_empty = verify_audit_chain_with_options(&[], None, legacy);
    assert!(rep_empty.is_valid());
    assert_eq!(rep_empty.events_checked, 0);
    assert_eq!(rep_empty.last_seq, 0);
    assert_eq!(rep_empty.last_hash, "");
}

// ============================================================================
// CPS-013 §4.1: verify_anchor_against_chains & anchor_db_id_from_events
// ============================================================================

#[test]
fn anchor_v2_authenticated_and_post_anchor_growth_succeed() {
    let test_mac_key = b"cross-artifact-anchor-mac-key-v2";
    let plat = build_chain("", 4, 1_700_000_000_000, "plat", "person.registered");
    let net_a = build_chain("net-a", 5, 1_700_000_000_500, "neta", "tx.completed");
    let net_b = build_chain("net-b", 3, 1_700_000_001_000, "netb", "tx.completed");
    let live_db_id = anchor_db_id_from_events(plat.iter().chain(net_a.iter()).chain(net_b.iter()));
    assert_eq!(live_db_id, anchor_db_id("plat-0001"));

    // Anchor captured earlier (plat@2, net-a@3, net-b@0 empty scope, net-c@0 empty scope).
    let mut anchor = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-20T12:00:00Z".to_string(),
        db_id: live_db_id.clone(),
        networks: vec![
            AnchorNetwork {
                network_id: "net-a".to_string(),
                slug: "alpha".to_string(),
                seq: 3,
                hash: net_a[2].hash.clone(),
            },
            AnchorNetwork {
                network_id: "net-b".to_string(),
                slug: "beta".to_string(),
                seq: 0,
                hash: String::new(),
            },
        ],
        platform: Some(AnchorCheckpoint {
            seq: 2,
            hash: plat[1].hash.clone(),
        }),
        mac: None,
    };
    anchor.mac = Some(compute_anchor_mac(&anchor, test_mac_key).expect("mac"));
    assert_eq!(
        verify_anchor(&anchor, Some(test_mac_key)),
        Ok(AnchorAuthStatus::Verified)
    );

    let mut net_map: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
    net_map.insert("net-a", &net_a);
    net_map.insert("net-b", &net_b);

    let report =
        verify_anchor_against_chains(&anchor, &live_db_id, &plat, &net_map).expect("cross-check");
    assert!(report.ok, "unexpected findings: {:?}", report.findings);
    assert_eq!(report.scopes_checked, 2); // net-a + platform (net-b was seq 0)
    assert!(report.findings.is_empty());
}

#[test]
fn anchor_v1_valid_and_db_id_binding_rules() {
    let net_a = build_chain("net-a", 3, 1_700_000_000_000, "neta", "tx.completed");
    let live_db_id = anchor_db_id_from_events(net_a.iter());

    let anchor_v1 = AuditAnchor {
        version: ANCHOR_VERSION_V1,
        created_at: "2026-11-20T12:00:00Z".to_string(),
        db_id: live_db_id.clone(),
        networks: vec![AnchorNetwork {
            network_id: "net-a".to_string(),
            slug: "alpha".to_string(),
            seq: 2,
            hash: net_a[1].hash.clone(),
        }],
        platform: None,
        mac: None,
    };

    let mut net_map: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
    net_map.insert("net-a", &net_a);

    let ok_rep = verify_anchor_against_chains(&anchor_v1, &live_db_id, &[], &net_map)
        .expect("v1 cross-check");
    assert!(ok_rep.ok);
    assert_eq!(ok_rep.scopes_checked, 1);

    // Per Go auditanchor.go:208, v1 with empty db_id STILL flags mismatch against non-empty live_db_id.
    let mut v1_empty_db = anchor_v1.clone();
    v1_empty_db.db_id.clear();
    let bad_v1 = verify_anchor_against_chains(&v1_empty_db, &live_db_id, &[], &net_map)
        .expect("v1 db_id mismatch");
    assert!(!bad_v1.ok);
    assert_eq!(
        bad_v1.findings,
        vec![AnchorChainFinding::DbIdMismatch {
            anchored: String::new(),
            live: live_db_id,
        }]
    );
}

#[test]
fn anchor_empty_v2_allows_initial_writes() {
    let empty_v2 = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-20T00:00:00Z".to_string(),
        db_id: String::new(),
        networks: Vec::new(),
        platform: Some(AnchorCheckpoint {
            seq: 0,
            hash: String::new(),
        }),
        mac: None,
    };

    // Empty live DB passes.
    let empty_map: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
    let rep_empty = verify_anchor_against_chains(&empty_v2, "", &[], &empty_map).expect("empty");
    assert!(rep_empty.ok);
    assert_eq!(rep_empty.scopes_checked, 0);

    // Post-anchor first writes produce a non-empty live_db_id and still pass.
    let plat = build_chain("", 2, 1_700_000_000_000, "plat", "person.registered");
    let live_db_id = anchor_db_id_from_events(plat.iter());
    assert!(!live_db_id.is_empty());
    let rep_written =
        verify_anchor_against_chains(&empty_v2, &live_db_id, &plat, &empty_map).expect("written");
    assert!(rep_written.ok);
    assert_eq!(rep_written.scopes_checked, 0);
}

#[test]
fn anchor_detects_truncation_deleted_scope_history_rewrite_tamper_and_mixed_scope() {
    let plat = build_chain("", 3, 1_700_000_000_000, "plat", "person.registered");
    let net_a = build_chain("net-a", 4, 1_700_000_001_000, "neta", "tx.completed");
    let live_db_id = anchor_db_id_from_events(plat.iter().chain(net_a.iter()));

    let anchor = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-20T12:00:00Z".to_string(),
        db_id: live_db_id.clone(),
        networks: vec![AnchorNetwork {
            network_id: "net-a".to_string(),
            slug: "alpha".to_string(),
            seq: 4,
            hash: net_a[3].hash.clone(),
        }],
        platform: Some(AnchorCheckpoint {
            seq: 3,
            hash: plat[2].hash.clone(),
        }),
        mac: None,
    };

    // 1. Deleted network scope (omitted from map) + truncated platform chain.
    let empty_map: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
    let rep_del =
        verify_anchor_against_chains(&anchor, &live_db_id, &plat[..1], &empty_map).expect("del");
    assert!(!rep_del.ok);
    assert_eq!(rep_del.scopes_checked, 2);
    assert!(rep_del
        .findings
        .contains(&AnchorChainFinding::ScopeEventMissing {
            scope: "net-a".to_string(),
            anchored_seq: 4,
            live_max_seq: 0,
        }));
    assert!(rep_del
        .findings
        .contains(&AnchorChainFinding::ScopeEventMissing {
            scope: String::new(),
            anchored_seq: 3,
            live_max_seq: 1,
        }));

    // 2. Full history rewrite (internally consistent rehashed chain with different hash at seq 4).
    let rewritten_net = build_chain("net-a", 4, 1_700_000_001_000, "neta", "tx.rewritten");
    assert_ne!(rewritten_net[3].hash, net_a[3].hash);
    let mut rewrite_map: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
    rewrite_map.insert("net-a", &rewritten_net);
    let rep_rewrite =
        verify_anchor_against_chains(&anchor, &live_db_id, &plat, &rewrite_map).expect("rewrite");
    assert!(!rep_rewrite.ok);
    assert_eq!(
        rep_rewrite.findings,
        vec![AnchorChainFinding::ScopeHashMismatch {
            scope: "net-a".to_string(),
            seq: 4,
        }]
    );

    // 3. In-place tampered event inside live chain -> ScopeChainInvalid.
    let mut tampered_net = net_a.clone();
    tampered_net[1].reason = "silent-edit".to_string();
    let mut tamper_map: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
    tamper_map.insert("net-a", &tampered_net);
    let rep_tamper =
        verify_anchor_against_chains(&anchor, &live_db_id, &plat, &tamper_map).expect("tamper");
    assert!(!rep_tamper.ok);
    assert_eq!(
        rep_tamper.findings,
        vec![AnchorChainFinding::ScopeChainInvalid {
            scope: "net-a".to_string(),
            findings: vec![AuditFinding::ContentHashMismatch { seq: 2 }],
        }]
    );

    // 4. Mixed scope event inside network slice -> MixedScopeEvent.
    let foreign_net = build_chain("net-foreign", 4, 1_700_000_001_000, "for", "tx.completed");
    let mut mixed_net = net_a.clone();
    mixed_net[3] = foreign_net[3].clone();
    let mut mixed_map: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
    mixed_map.insert("net-a", &mixed_net);
    let rep_mixed =
        verify_anchor_against_chains(&anchor, &live_db_id, &plat, &mixed_map).expect("mixed");
    assert!(!rep_mixed.ok);
    assert!(rep_mixed
        .findings
        .contains(&AnchorChainFinding::MixedScopeEvent {
            expected_scope: "net-a".to_string(),
            actual_scope: "net-foreign".to_string(),
            seq: 4,
        }));
    // Foreign event at seq 4 cannot satisfy anchored net-a seq 4!
    assert!(rep_mixed
        .findings
        .contains(&AnchorChainFinding::ScopeEventMissing {
            scope: "net-a".to_string(),
            anchored_seq: 4,
            live_max_seq: 3,
        }));

    // 5. Structural anchor error bubbles up as Err(AnchorError).
    let mut bad_anchor = anchor;
    bad_anchor.version = 99;
    assert_eq!(
        verify_anchor_against_chains(&bad_anchor, &live_db_id, &plat, &empty_map),
        Err(AnchorError::UnsupportedVersion(99))
    );

    // 6. Display formatting non-empty for every AnchorChainFinding variant.
    for finding in [
        AnchorChainFinding::DbIdMismatch {
            anchored: "a".into(),
            live: "b".into(),
        },
        AnchorChainFinding::ScopeEventMissing {
            scope: "net-a".into(),
            anchored_seq: 4,
            live_max_seq: 2,
        },
        AnchorChainFinding::ScopeHashMismatch {
            scope: "net-a".into(),
            seq: 4,
        },
        AnchorChainFinding::ScopeChainInvalid {
            scope: "net-a".into(),
            findings: vec![AuditFinding::ContentHashMismatch { seq: 2 }],
        },
        AnchorChainFinding::MixedScopeEvent {
            expected_scope: "net-a".into(),
            actual_scope: "net-b".into(),
            seq: 1,
        },
    ] {
        assert!(!finding.to_string().is_empty());
    }
}

// ============================================================================
// CPS-013 §6.4: Checkpoint & Quorum cross-checks against live audit chain
// ============================================================================

#[test]
fn checkpoint_and_quorum_cross_check_positive_and_all_error_paths() {
    let chain = build_chain("net-alpha", 5, 1_700_000_000_000, "ev", "tx.completed");
    let head = (5i64, chain[4].hash.as_str());

    let op1 = make_signer(0x11, "witness-1");
    let op2 = make_signer(0x22, "witness-2");
    let op3 = make_signer(0x33, "witness-3");
    let quorum = Ed25519QuorumVerifier::new(
        vec![
            ("witness-1".to_string(), op1.public_key()),
            ("witness-2".to_string(), op2.public_key()),
            ("witness-3".to_string(), op3.public_key()),
        ],
        2,
    )
    .expect("2-of-3 quorum");

    let payload = CheckpointPayload {
        network_id: "net-alpha".to_string(),
        audit_seq: 3,
        audit_hash: chain[2].hash.clone(),
        ledger_seq: 20,
        backup_seq: 4,
        created_at_ms: 1_700_000_003_000,
    };
    let signed1 = op1.sign_checkpoint(&payload).unwrap();
    let signed2 = op2.sign_checkpoint(&payload).unwrap();
    let mut q_valid = QuorumCheckpoint::new(payload.clone());
    q_valid.push_signed(&signed1).unwrap();
    q_valid.push_signed(&signed2).unwrap();

    // Valid post-checkpoint growth (audit 3 -> 5, ledger 20 -> 25).
    let rep =
        verify_checkpoint_against_audit_chain(&signed1, &op1.verifier(), &chain, Some(head), 25)
            .expect("single valid growth");
    assert!(rep.is_valid());
    assert_eq!(rep.events_checked, 5);

    let (qv, qrep) =
        verify_quorum_checkpoint_against_audit_chain(&q_valid, &quorum, &chain, Some(head), 25)
            .expect("quorum valid growth");
    assert_eq!(qv.verified_signers, vec!["witness-1", "witness-2"]);
    assert_eq!(qrep.last_seq, 5);

    // Valid exact match (audit 5 == 5, ledger 20 == 20).
    let exact_payload = CheckpointPayload {
        audit_seq: 5,
        audit_hash: chain[4].hash.clone(),
        ..payload.clone()
    };
    let exact_signed = op1.sign_checkpoint(&exact_payload).unwrap();
    assert!(verify_checkpoint_against_audit_chain(
        &exact_signed,
        &op1.verifier(),
        &chain,
        Some(head),
        20,
    )
    .is_ok());

    // Valid genesis checkpoint (audit_seq == 0) on empty chain AND grown chain.
    let genesis_payload = CheckpointPayload {
        network_id: "net-alpha".to_string(),
        audit_seq: 0,
        audit_hash: String::new(),
        ledger_seq: 0,
        backup_seq: 1,
        created_at_ms: 1_700_000_000_000,
    };
    let genesis_signed = op1.sign_checkpoint(&genesis_payload).unwrap();
    assert!(
        verify_checkpoint_against_audit_chain(&genesis_signed, &op1.verifier(), &[], None, 0)
            .is_ok()
    );
    assert!(verify_checkpoint_against_audit_chain(
        &genesis_signed,
        &op1.verifier(),
        &chain,
        Some(head),
        25,
    )
    .is_ok());

    // 1. Forged signature rejected BEFORE payload/chain/ledger checks (CPS-013 §6.4(1)).
    let mut forged = signed1.clone();
    forged.payload.audit_seq = -99; // invalid payload too — sig MUST fail first!
    assert!(matches!(
        verify_checkpoint_against_audit_chain(&forged, &op1.verifier(), &[], None, -5),
        Err(CheckpointChainError::InvalidSignature(
            CheckpointError::InvalidSignature
        ))
    ));

    // 2. Forged/insufficient quorum rejected BEFORE payload/chain/ledger checks.
    let mut forged_q = q_valid.clone();
    forged_q.attestations[1].signature_hex = "00".repeat(64);
    assert!(matches!(
        verify_quorum_checkpoint_against_audit_chain(&forged_q, &quorum, &[], None, -5),
        Err(CheckpointChainError::InvalidQuorum(
            QuorumError::InvalidSignature { .. }
        ))
    ));

    // 3. Invalid payload invariants -> InvalidPayload.
    let mut bad_payload = payload.clone();
    bad_payload.audit_hash.clear();
    let bad_signed = op1.sign_checkpoint(&bad_payload).unwrap();
    assert_eq!(
        verify_checkpoint_against_audit_chain(&bad_signed, &op1.verifier(), &chain, Some(head), 25),
        Err(CheckpointChainError::InvalidPayload(
            RollbackError::InvalidAuditHashState
        ))
    );

    // 4. Negative live_ledger_seq -> NegativeLiveLedgerSeq.
    assert_eq!(
        verify_checkpoint_against_audit_chain(&signed1, &op1.verifier(), &chain, Some(head), -1),
        Err(CheckpointChainError::NegativeLiveLedgerSeq(-1))
    );

    // 5. Ledger rollback -> LedgerSeqBehind.
    assert_eq!(
        verify_checkpoint_against_audit_chain(&signed1, &op1.verifier(), &chain, Some(head), 19),
        Err(CheckpointChainError::LedgerSeqBehind {
            checkpoint: 20,
            live: 19,
        })
    );

    // 6. Audit truncation (live chain ends before checkpoint audit_seq) -> AuditSeqMissing.
    let short_head = (2i64, chain[1].hash.as_str());
    assert_eq!(
        verify_checkpoint_against_audit_chain(
            &signed1,
            &op1.verifier(),
            &chain[..2],
            Some(short_head),
            25,
        ),
        Err(CheckpointChainError::AuditSeqMissing {
            checkpoint_seq: 3,
            live_last_seq: 2,
        })
    );

    // 7. Full history rewrite (valid chain, different hash at seq 3) -> AuditHashMismatch.
    let rewritten = build_chain("net-alpha", 5, 1_700_000_000_000, "ev", "tx.rewritten");
    let rewritten_head = (5i64, rewritten[4].hash.as_str());
    assert_eq!(
        verify_checkpoint_against_audit_chain(
            &signed1,
            &op1.verifier(),
            &rewritten,
            Some(rewritten_head),
            25,
        ),
        Err(CheckpointChainError::AuditHashMismatch { seq: 3 })
    );

    // 8. Scope mismatch -> ScopeMismatch.
    let other_net = build_chain("net-beta", 5, 1_700_000_000_000, "ev", "tx.completed");
    let other_head = (5i64, other_net[4].hash.as_str());
    assert_eq!(
        verify_checkpoint_against_audit_chain(
            &signed1,
            &op1.verifier(),
            &other_net,
            Some(other_head),
            25,
        ),
        Err(CheckpointChainError::ScopeMismatch {
            expected: "net-alpha".to_string(),
            actual: "net-beta".to_string(),
            seq: 1,
        })
    );

    // 9. Missing audit_heads (fail-closed) -> AuditChainInvalid.
    assert_eq!(
        verify_checkpoint_against_audit_chain(&signed1, &op1.verifier(), &chain, None, 25),
        Err(CheckpointChainError::AuditChainInvalid(vec![
            AuditFinding::MissingAuditHead { chain_end_seq: 5 }
        ]))
    );

    // 10. D3 respected: validate_payload_invariants does NOT reject platform ledger_seq != 0
    // or non-64-hex audit_hash.
    let d3_payload = CheckpointPayload {
        network_id: String::new(),
        audit_seq: 1,
        audit_hash: "non-64-hex-marker".to_string(),
        ledger_seq: 5,
        backup_seq: 1,
        created_at_ms: 1_700_000_000_000,
    };
    assert_eq!(validate_payload_invariants(&d3_payload), Ok(()));
    let plat_chain = build_chain("", 1, 1_700_000_000_000, "p", "person.registered");
    assert_eq!(
        verify_payload_against_audit_chain(
            &d3_payload,
            &plat_chain,
            Some((1, &plat_chain[0].hash)),
            5
        ),
        Err(CheckpointChainError::AuditHashMismatch { seq: 1 })
    );

    // 11. Display + core::error::Error check on CheckpointChainError.
    let err: Box<dyn core::error::Error> =
        Box::new(CheckpointChainError::AuditHashMismatch { seq: 3 });
    assert!(!err.to_string().is_empty());
}

#[test]
fn verify_quorum_checkpoint_rejects_empty_signer_ids_integration() {
    let op1 = make_signer(0x41, "op-1");
    let payload = CheckpointPayload {
        network_id: "net-1".to_string(),
        audit_seq: 0,
        audit_hash: String::new(),
        ledger_seq: 0,
        backup_seq: 1,
        created_at_ms: 1_700_000_000_000,
    };
    let sig = op1.sign_checkpoint(&payload).unwrap();

    // Empty trusted verifier key rejected even if threshold == 1 and valid op-1 attests.
    let mut bad_map = BTreeMap::new();
    bad_map.insert(
        String::new(),
        Ed25519CheckpointVerifier::any_signer_id(op1.public_key()),
    );
    bad_map.insert("op-1".to_string(), op1.verifier());
    let mut q = QuorumCheckpoint::new(payload.clone());
    q.push_signed(&sig).unwrap();
    assert_eq!(
        verify_quorum_checkpoint(&q, &bad_map, 1),
        Err(QuorumError::EmptySignerId)
    );

    // Empty attestation signer_id rejected with EmptySignerId.
    let mut good_map = BTreeMap::new();
    good_map.insert("op-1".to_string(), op1.verifier());
    let mut q_empty = QuorumCheckpoint::new(payload);
    q_empty.attestations.push(CheckpointAttestation {
        signer_id: String::new(),
        signature_hex: sig.signature_hex,
    });
    assert_eq!(
        verify_quorum_checkpoint(&q_empty, &good_map, 1),
        Err(QuorumError::EmptySignerId)
    );
}
