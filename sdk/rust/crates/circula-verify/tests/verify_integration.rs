//! Integration tests for `circula-verify` covering all five offline verifiers
//! and the zero-dependency CLI parser.

use circula_crypto::anchor::{
    compute_anchor_mac, AnchorCheckpoint, AnchorNetwork, AuditAnchor, ANCHOR_VERSION_V2,
};
use circula_crypto::audit::{audit_hash, AuditEventRecord};
use circula_crypto::backup::{encrypt_backup, KDF_HKDF};
use circula_crypto::checkpoint::{
    CheckpointPayload, CheckpointSigner, Ed25519CheckpointSigner, QuorumCheckpoint,
};
use circula_crypto::manifest::{sign_manifest_v2, BackupManifest, LedgerSummary, MANIFEST_FORMAT};
use circula_crypto::secret::{SecretBytes, SecretKey32};
use circula_verify::cli::{parse_args, Command};
use circula_verify::{
    verify_anchor_bytes, verify_audit_chain_bytes, verify_backup_bytes, verify_checkpoint_bytes,
    verify_manifest_bytes, verify_signed_backup_bytes,
};

fn b64_std_encode(input: &[u8]) -> String {
    const TABLE: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::with_capacity(input.len().div_ceil(3) * 4);
    for chunk in input.chunks(3) {
        let b0 = u32::from(chunk[0]);
        let b1 = if chunk.len() > 1 {
            u32::from(chunk[1])
        } else {
            0
        };
        let b2 = if chunk.len() > 2 {
            u32::from(chunk[2])
        } else {
            0
        };
        let triple = (b0 << 16) | (b1 << 8) | b2;
        out.push(TABLE[((triple >> 18) & 0x3f) as usize] as char);
        out.push(TABLE[((triple >> 12) & 0x3f) as usize] as char);
        if chunk.len() > 1 {
            out.push(TABLE[((triple >> 6) & 0x3f) as usize] as char);
        } else {
            out.push('=');
        }
        if chunk.len() > 2 {
            out.push(TABLE[(triple & 0x3f) as usize] as char);
        } else {
            out.push('=');
        }
    }
    out
}

fn sample_manifest() -> BackupManifest {
    BackupManifest {
        format: MANIFEST_FORMAT,
        created_at: "2026-06-01T12:00:00Z".to_string(),
        reason: "scheduled".to_string(),
        app_version: "v1.2.3".to_string(),
        schema_version: 23,
        file: "circula-20260601.db.enc".to_string(),
        bytes: 4096,
        sha256: "ab".repeat(32),
        integrity_check: "ok".to_string(),
        ledger_verification: LedgerSummary {
            status: "ok".to_string(),
            networks: 2,
            failing_networks: 0,
            reason: String::new(),
            platform_audit: "ok".to_string(),
            historical_limit_coverage: None,
        },
        encrypted: true,
        cipher: "AES-256-GCM".to_string(),
        plaintext_bytes: 3900,
        plaintext_sha256: "cd".repeat(32),
        hmac_version: 0,
        hmac_sha256: String::new(),
        plaintext: false,
        purpose: String::new(),
        backup_seq: 0,
    }
}

fn sample_anchor() -> AuditAnchor {
    AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-06-01T12:00:00Z".to_string(),
        db_id: "0123456789abcdef".to_string(),
        networks: vec![AnchorNetwork {
            network_id: "net-1".to_string(),
            slug: "commons".to_string(),
            seq: 5,
            hash: "11".repeat(32),
        }],
        platform: Some(AnchorCheckpoint {
            seq: 3,
            hash: "22".repeat(32),
        }),
        mac: None,
    }
}

fn sample_payload(
    audit_seq: i64,
    audit_hash_byte: u8,
    ledger_seq: i64,
    backup_seq: i64,
) -> CheckpointPayload {
    CheckpointPayload {
        network_id: "net-alpha".to_string(),
        audit_seq,
        audit_hash: if audit_seq == 0 {
            String::new()
        } else {
            format!("{audit_hash_byte:02x}").repeat(32)
        },
        ledger_seq,
        backup_seq,
        created_at_ms: 1_750_000_000_000,
    }
}

fn build_audit_chain(len: usize) -> Vec<AuditEventRecord> {
    let mut chain = Vec::with_capacity(len);
    let mut prev = String::new();
    for i in 1..=len {
        let mut ev = AuditEventRecord {
            prev_hash: prev.clone(),
            id: format!("ev-{i}"),
            network_id: "net-1".to_string(),
            seq: i as i64,
            occurred_at_ms: 1_750_000_000_000 + (i as i64) * 1_000,
            actor_type: "member".to_string(),
            actor_id: "m-1".to_string(),
            action: "transaction.completed".to_string(),
            target_type: "transaction".to_string(),
            target_id: format!("tx-{i}"),
            request_id: format!("req-{i}"),
            idem_ref: format!("idem-{i}"),
            summary_before: "{}".to_string(),
            summary_after: format!(r#"{{"i":{i}}}"#),
            reason: "ok".to_string(),
            subject_ids: vec!["m-2".to_string(), "m-1".to_string()],
            hash: String::new(),
        };
        let digest = audit_hash(&ev);
        ev.hash = digest.clone();
        prev = digest;
        chain.push(ev);
    }
    chain
}

#[test]
fn manifest_v2_valid_tampered_missing_mac_and_sha256_check() {
    let key_bytes = b"super-secret-manifest-canary-key-99";
    let key = SecretBytes::new(key_bytes);

    let mut manifest = sample_manifest();
    sign_manifest_v2(&mut manifest, &key).expect("sign manifest v2");
    let json = serde_json::to_vec(&manifest).expect("serialize manifest");

    // Valid v2 manifest with matching expected sha256 (case-insensitive)
    let ok = verify_manifest_bytes(&json, Some(key_bytes), Some(&"AB".repeat(32)));
    assert!(ok.ok, "expected pass, got findings: {:?}", ok.findings);
    assert_eq!(ok.kind, "manifest");
    assert_eq!(ok.details["auth"], "authenticated");
    assert_eq!(ok.details["hmac_version"], "v2");
    assert_eq!(ok.details["sha256_match"], true);
    let rendered = serde_json::to_string(&ok).expect("serialize report");
    assert!(!rendered.contains("super-secret-manifest-canary-key-99"));

    // Tampered manifest field fails
    let mut tampered = manifest.clone();
    tampered.bytes += 1;
    let tampered_json = serde_json::to_vec(&tampered).expect("serialize tampered");
    let bad = verify_manifest_bytes(&tampered_json, Some(key_bytes), None);
    assert!(!bad.ok);
    assert!(!bad.findings.is_empty());

    // Wrong key fails without leaking key
    let wrong_key = b"wrong-secret-key-canary-000";
    let bad_key = verify_manifest_bytes(&json, Some(wrong_key), None);
    assert!(!bad_key.ok);
    assert!(!serde_json::to_string(&bad_key)
        .expect("serialize")
        .contains("wrong-secret-key-canary-000"));

    // Expected sha256 mismatch fails
    let bad_sha = verify_manifest_bytes(&json, Some(key_bytes), Some(&"ff".repeat(32)));
    assert!(!bad_sha.ok);
    assert_eq!(bad_sha.details["sha256_match"], false);

    // Missing MAC rejected when key is provided
    let mut unsigned = manifest;
    unsigned.hmac_sha256.clear();
    let unsigned_json = serde_json::to_vec(&unsigned).expect("serialize unsigned");
    let missing = verify_manifest_bytes(&unsigned_json, Some(key_bytes), None);
    assert!(!missing.ok);

    // Without key, unauthenticated manifest is reported cleanly
    let unauth = verify_manifest_bytes(&unsigned_json, None, None);
    assert!(unauth.ok, "unexpected findings: {:?}", unauth.findings);
    assert_eq!(unauth.details["auth"], "unauthenticated");
}

#[test]
fn signed_backup_checks_both_commitments_and_aead() {
    use circula_crypto::manifest::compute_manifest_mac;
    use sha2::{Digest, Sha256};
    let encryption = b64_std_encode(&[0x42; 32]);
    let signing = SecretBytes::new(b"manifest-signing-fixture");
    let plaintext = b"synthetic multichunk content";
    let container = encrypt_backup(plaintext, encryption.as_bytes(), 8, [2; 16], [3; 8]).unwrap();
    let mut m = sample_manifest();
    m.backup_seq = 9;
    m.cipher = "aes-256-gcm-chunked-v1".into();
    m.bytes = container.len() as i64;
    m.sha256 = hex::encode(Sha256::digest(&container));
    m.plaintext_bytes = plaintext.len() as i64;
    m.plaintext_sha256 = hex::encode(Sha256::digest(plaintext));
    let verify = |manifest: &BackupManifest, data: &[u8]| {
        verify_signed_backup_bytes(
            &serde_json::to_vec(manifest).unwrap(),
            data,
            signing.expose_secret(),
            encryption.as_bytes(),
        )
    };
    assert!(!verify(&m, &container).ok);
    sign_manifest_v2(&mut m, &signing).unwrap();
    m.file = "renamed.db.enc".into();
    let ok = verify(&m, &container);
    assert!(ok.ok, "{:?}", ok.findings);
    assert_eq!(ok.details["backup_seq"], 9);
    let json = serde_json::to_vec(&m).unwrap();
    assert!(!verify_signed_backup_bytes(&json, &container, b"wrong", encryption.as_bytes()).ok);
    assert!(
        !verify_signed_backup_bytes(
            &json,
            &container,
            signing.expose_secret(),
            b64_std_encode(&[7; 32]).as_bytes()
        )
        .ok
    );
    let mut changed = m.clone();
    changed.backup_seq += 1;
    assert!(!verify(&changed, &container).ok);
    changed.backup_seq = -1;
    assert!(!verify_manifest_bytes(&serde_json::to_vec(&changed).unwrap(), None, None).ok);

    // Re-sign inconsistent manifests to exercise checks after successful authentication.
    let mutations: [fn(&mut BackupManifest); 7] = [
        |v| v.bytes += 1,
        |v| v.sha256 = "00".repeat(32),
        |v| v.plaintext_bytes -= 1,
        |v| v.plaintext_sha256 = "00".repeat(32),
        |v| v.cipher = "unsupported".into(),
        |v| v.encrypted = false,
        |v| v.plaintext = true,
    ];
    for change in mutations {
        let mut changed = m.clone();
        change(&mut changed);
        sign_manifest_v2(&mut changed, &signing).unwrap();
        assert!(!verify(&changed, &container).ok);
    }

    // A matching signed ciphertext hash cannot replace tag authentication.
    let mut damaged = container.clone();
    *damaged.last_mut().unwrap() ^= 1;
    assert!(!verify(&m, &damaged).ok);
    changed = m.clone();
    changed.sha256 = hex::encode(Sha256::digest(&damaged));
    sign_manifest_v2(&mut changed, &signing).unwrap();
    assert!(!verify(&changed, &damaged).ok);

    // Legacy v1 signed both file digests but never signed a rollback sequence.
    m.hmac_version = 0;
    m.backup_seq = 0;
    m.hmac_sha256 = compute_manifest_mac(&m, &signing).unwrap();
    assert!(verify(&m, &container).ok);
    m.backup_seq = 1;
    assert!(!verify(&m, &container).ok);
    assert!(
        !verify_manifest_bytes(
            &serde_json::to_vec(&m).unwrap(),
            Some(signing.expose_secret()),
            None
        )
        .ok
    );
}

#[test]
fn signed_backup_cli_requires_both_manifest_arguments() {
    let args = [
        "verify-backup",
        "--file",
        "b.enc",
        "--key-file",
        "encryption",
    ];
    assert!(parse_args(args.into_iter().chain(["--rollback-anchor", "a.json"])).is_err());
    assert!(parse_args(args.into_iter().chain(["--manifest", "m.json"])).is_err());
    assert!(parse_args(args.into_iter().chain(["--manifest-key-file", "key"])).is_err());
    assert!(matches!(
        parse_args(
            args.into_iter()
                .chain(["--manifest", "m.json", "--manifest-key-file", "key"])
        ),
        Ok(Command::VerifySignedBackup { .. })
    ));
}

#[test]
fn backup_circbk1_roundtrip_and_corruption_cases() {
    let secret = b64_std_encode(&[0x42u8; 32]);
    let wrong_secret = b64_std_encode(&[0x99u8; 32]);
    let plaintext = b"circula encrypted backup payload spanning three chunks!!";
    assert_eq!(plaintext.len(), 56);
    let chunk_size: u32 = 20; // chunks: 20, 20, 16 bytes plaintext
    let salt = [0x11u8; 16];
    let nonce_prefix = [0x22u8; 8];

    let container = encrypt_backup(plaintext, secret.as_bytes(), chunk_size, salt, nonce_prefix)
        .expect("encrypt backup");

    // Valid round-trip
    let ok = verify_backup_bytes(&container, secret.as_bytes());
    assert!(ok.ok, "expected valid backup, got: {:?}", ok.findings);
    assert_eq!(ok.kind, "backup");
    assert_eq!(ok.details["kdf"], KDF_HKDF);
    assert_eq!(ok.details["chunk_size"], chunk_size);
    assert_eq!(ok.details["chunk_count"], 3);
    assert_eq!(ok.details["plaintext_len"], plaintext.len() as u64);
    assert!(!serde_json::to_string(&ok).expect("json").contains(&secret));

    // Tampered ciphertext bitflip
    let mut flipped = container.clone();
    flipped[40] ^= 0x01;
    assert!(!verify_backup_bytes(&flipped, secret.as_bytes()).ok);

    // Truncated mid-chunk
    let trunc_mid = &container[..container.len() - 5];
    assert!(!verify_backup_bytes(trunc_mid, secret.as_bytes()).ok);

    // Truncated at chunk boundary (missing final chunk)
    let chunk0_end = 36 + 20 + 16;
    let trunc_boundary = &container[..chunk0_end];
    assert!(!verify_backup_bytes(trunc_boundary, secret.as_bytes()).ok);

    // Trailing byte after final chunk
    let mut trailing = container.clone();
    trailing.push(0x00);
    assert!(!verify_backup_bytes(&trailing, secret.as_bytes()).ok);

    // Reordered chunks (swap chunk 0 and chunk 1)
    let chunk1_end = chunk0_end + 20 + 16;
    let mut reordered = container.clone();
    let c0 = reordered[36..chunk0_end].to_vec();
    let c1 = reordered[chunk0_end..chunk1_end].to_vec();
    reordered[36..chunk0_end].copy_from_slice(&c1);
    reordered[chunk0_end..chunk1_end].copy_from_slice(&c0);
    assert!(!verify_backup_bytes(&reordered, secret.as_bytes()).ok);

    // Wrong key
    let bad_key = verify_backup_bytes(&container, wrong_secret.as_bytes());
    assert!(!bad_key.ok);
    assert!(!serde_json::to_string(&bad_key)
        .expect("json")
        .contains(&wrong_secret));
}

#[test]
fn anchor_v2_valid_tampered_missing_key_and_missing_mac() {
    let key = b"anchor-secret-canary-value-1234";
    let mut anchor = sample_anchor();
    let unsigned_json = serde_json::to_vec(&anchor).expect("serialize unsigned anchor");

    // Unsigned anchor without key is cleanly reported unauthenticated
    let unauth = verify_anchor_bytes(&unsigned_json, None);
    assert!(unauth.ok, "unexpected findings: {:?}", unauth.findings);
    assert_eq!(unauth.details["auth"], "unauthenticated");

    // Unsigned anchor with key fails (MissingMac)
    let missing_mac = verify_anchor_bytes(&unsigned_json, Some(key));
    assert!(!missing_mac.ok);
    assert_eq!(missing_mac.details["auth"], "missing_mac");

    // Valid signed anchor v2
    let mac = compute_anchor_mac(&anchor, key).expect("compute anchor mac");
    anchor.mac = Some(mac);
    let signed_json = serde_json::to_vec(&anchor).expect("serialize signed anchor");

    let ok = verify_anchor_bytes(&signed_json, Some(key));
    assert!(ok.ok, "expected verified anchor, got: {:?}", ok.findings);
    assert_eq!(ok.kind, "anchor");
    assert_eq!(ok.details["auth"], "verified");
    assert_eq!(ok.details["version"], ANCHOR_VERSION_V2);
    assert_eq!(ok.details["network_count"], 1);
    assert_eq!(ok.details["has_platform"], true);
    assert!(!serde_json::to_string(&ok)
        .expect("json")
        .contains("anchor-secret-canary-value-1234"));

    // Signed anchor without key fails closed (KeyMissingForMac)
    let no_key = verify_anchor_bytes(&signed_json, None);
    assert!(!no_key.ok);
    assert_eq!(no_key.details["auth"], "key_missing_for_mac");

    // Tampered anchor fails MAC check
    let mut tampered = anchor.clone();
    tampered.networks[0].seq = 999;
    let tampered_json = serde_json::to_vec(&tampered).expect("serialize tampered anchor");
    assert!(!verify_anchor_bytes(&tampered_json, Some(key)).ok);

    // Wrong key fails MAC check
    assert!(!verify_anchor_bytes(&signed_json, Some(b"different-anchor-key")).ok);
}

#[test]
fn checkpoint_single_and_quorum_rollback_and_equivocation() {
    let s1 = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x11; 32]));
    let s2 = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x22; 32]));
    let s3 = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x33; 32]));
    let rogue = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x99; 32]));

    let p1 = sample_payload(10, 0xaa, 100, 5);
    let p2 = sample_payload(12, 0xbb, 105, 6);
    let p_rollback = sample_payload(9, 0xcc, 106, 7);
    let p_equiv = sample_payload(10, 0xdd, 105, 6);

    // Single-signer verification
    let c1 = s1.sign_checkpoint(&p1).expect("sign c1");
    let c2 = s1.sign_checkpoint(&p2).expect("sign c2");
    let c_rb = s1.sign_checkpoint(&p_rollback).expect("sign rollback");
    let c_eq = s1.sign_checkpoint(&p_equiv).expect("sign equiv");

    let c1_json = serde_json::to_vec(&c1).expect("json");
    let c2_json = serde_json::to_vec(&c2).expect("json");
    let c_rb_json = serde_json::to_vec(&c_rb).expect("json");
    let c_eq_json = serde_json::to_vec(&c_eq).expect("json");
    let pk1 = vec![s1.public_key().to_hex()];

    let ok_single = verify_checkpoint_bytes(&c1_json, &pk1, 1, None);
    assert!(ok_single.ok, "unexpected: {:?}", ok_single.findings);
    assert_eq!(ok_single.details["mode"], "single");

    // Monotonic advance succeeds
    let ok_adv = verify_checkpoint_bytes(&c2_json, &pk1, 1, Some(&c1_json));
    assert!(ok_adv.ok, "unexpected: {:?}", ok_adv.findings);
    assert_eq!(ok_adv.details["rollback_checked"], true);

    // Rollback height detected
    let bad_rb = verify_checkpoint_bytes(&c_rb_json, &pk1, 1, Some(&c1_json));
    assert!(!bad_rb.ok);
    assert!(bad_rb.findings.iter().any(|f| f.contains("rollback")));

    // Equivocation detected (same audit_seq, different audit_hash)
    let bad_eq = verify_checkpoint_bytes(&c_eq_json, &pk1, 1, Some(&c1_json));
    assert!(!bad_eq.ok);
    assert!(bad_eq.findings.iter().any(|f| f.contains("equivocation")));

    // Wrong key rejected
    assert!(!verify_checkpoint_bytes(&c1_json, &[rogue.public_key().to_hex()], 1, None).ok);

    // M-of-N (2-of-3) quorum verification
    let pubkeys = vec![
        s1.public_key().to_hex(),
        s2.public_key().to_hex(),
        s3.public_key().to_hex(),
    ];

    let mut q1 = QuorumCheckpoint::new(p1.clone());
    q1.push_signed(&s1.sign_checkpoint(&p1).expect("s1 p1"))
        .expect("push");
    q1.push_signed(&s2.sign_checkpoint(&p1).expect("s2 p1"))
        .expect("push");
    let q1_json = serde_json::to_vec(&q1).expect("json");

    let mut q2 = QuorumCheckpoint::new(p2.clone());
    q2.push_signed(&s2.sign_checkpoint(&p2).expect("s2 p2"))
        .expect("push");
    q2.push_signed(&s3.sign_checkpoint(&p2).expect("s3 p2"))
        .expect("push");
    let q2_json = serde_json::to_vec(&q2).expect("json");

    let ok_q = verify_checkpoint_bytes(&q2_json, &pubkeys, 2, Some(&q1_json));
    assert!(ok_q.ok, "unexpected quorum error: {:?}", ok_q.findings);
    assert_eq!(ok_q.details["mode"], "quorum");
    assert_eq!(ok_q.details["threshold"], 2);
    assert_eq!(ok_q.details["total_trusted"], 3);

    // Quorum rollback rejected
    let q_rb = verify_checkpoint_bytes(&q1_json, &pubkeys, 2, Some(&q2_json));
    assert!(!q_rb.ok);

    // Insufficient quorum (1 of 3 when threshold is 2) rejected
    let mut q_short = QuorumCheckpoint::new(p1.clone());
    q_short
        .push_signed(&s1.sign_checkpoint(&p1).expect("s1"))
        .expect("push");
    let q_short_json = serde_json::to_vec(&q_short).expect("json");
    assert!(!verify_checkpoint_bytes(&q_short_json, &pubkeys, 2, None).ok);

    // Quorum with duplicate signer rejected
    let mut q_dup = QuorumCheckpoint::new(p1.clone());
    let sig1 = s1.sign_checkpoint(&p1).expect("s1");
    q_dup.push_signed(&sig1).expect("push");
    q_dup.push_signed(&sig1).expect("push");
    let q_dup_json = serde_json::to_vec(&q_dup).expect("json");
    assert!(!verify_checkpoint_bytes(&q_dup_json, &pubkeys, 2, None).ok);

    // Named signer_id=hex binding works for explicit signer IDs
    let named =
        Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes([0x55; 32]), "op-west")
            .expect("named signer");
    let c_named = named.sign_checkpoint(&p1).expect("sign named");
    let c_named_json = serde_json::to_vec(&c_named).expect("json");
    let named_arg = vec![format!("op-west={}", named.public_key().to_hex())];
    assert!(verify_checkpoint_bytes(&c_named_json, &named_arg, 1, None).ok);
    let wrong_name_arg = vec![format!("op-east={}", named.public_key().to_hex())];
    assert!(!verify_checkpoint_bytes(&c_named_json, &wrong_name_arg, 1, None).ok);

    // Duplicate signer_id with distinct keys in multi-key single checkpoint verification fails closed
    let dup_id_args = vec![
        format!("op-shared={}", s1.public_key().to_hex()),
        format!("op-shared={}", s2.public_key().to_hex()),
    ];
    let c_shared = Ed25519CheckpointSigner::from_seed_with_id(
        SecretKey32::from_bytes([0x11; 32]),
        "op-shared",
    )
    .expect("shared signer")
    .sign_checkpoint(&p1)
    .expect("sign shared");
    let c_shared_json = serde_json::to_vec(&c_shared).expect("json");
    let dup_id_res = verify_checkpoint_bytes(&c_shared_json, &dup_id_args, 1, None);
    assert!(!dup_id_res.ok);
    assert!(
        dup_id_res
            .findings
            .iter()
            .any(|f| f.contains("duplicate trusted checkpoint signer_id")),
        "unexpected findings: {:?}",
        dup_id_res.findings
    );
}

#[test]
fn audit_chain_valid_tampered_hash_and_broken_prev_hash() {
    let chain = build_audit_chain(3);
    let head = chain.last().expect("non-empty chain");
    let chain_json = serde_json::to_vec(&chain).expect("serialize chain");

    // Valid chain with matching head
    let ok = verify_audit_chain_bytes(&chain_json, Some(head.seq), Some(&head.hash));
    assert!(ok.ok, "unexpected findings: {:?}", ok.findings);
    assert_eq!(ok.kind, "audit-chain");
    assert_eq!(ok.details["events_checked"], 3);
    assert_eq!(ok.details["last_seq"], 3);

    // Tampered event content invalidates stored hash
    let mut tampered = chain.clone();
    tampered[1].reason = "tampered!".to_string();
    let tampered_json = serde_json::to_vec(&tampered).expect("json");
    let bad_hash = verify_audit_chain_bytes(&tampered_json, Some(head.seq), Some(&head.hash));
    assert!(!bad_hash.ok);
    assert!(bad_hash
        .findings
        .iter()
        .any(|f| f.contains("does not match its hash")));

    // Broken prev_hash even if event hash is recomputed
    let mut broken = chain.clone();
    broken[2].prev_hash = "0".repeat(64);
    broken[2].hash = audit_hash(&broken[2]);
    let new_head_hash = broken[2].hash.clone();
    let broken_json = serde_json::to_vec(&broken).expect("json");
    let bad_prev = verify_audit_chain_bytes(&broken_json, Some(3), Some(&new_head_hash));
    assert!(!bad_prev.ok);
    assert!(bad_prev
        .findings
        .iter()
        .any(|f| f.contains("breaks the hash chain")));

    // Missing expected head for non-empty chain fails
    assert!(!verify_audit_chain_bytes(&chain_json, None, None).ok);

    // Unpaired head args fail cleanly
    assert!(!verify_audit_chain_bytes(&chain_json, Some(3), None).ok);

    // Empty chain with no head passes
    assert!(verify_audit_chain_bytes(b"[]", None, None).ok);
}

#[test]
fn cli_parser_supports_all_subcommands_and_rejects_bad_args() {
    assert_eq!(parse_args(["--help"]), Ok(Command::Help));
    assert_eq!(parse_args(["-h"]), Ok(Command::Help));

    assert!(matches!(
        parse_args([
            "verify-manifest",
            "--file",
            "m.json",
            "--key-env",
            "KEY",
            "--expect-sha256",
            "abcd"
        ]),
        Ok(Command::VerifyManifest { .. })
    ));
    assert!(matches!(
        parse_args(["verify-backup", "--file", "b.enc", "--key-file", "k.txt"]),
        Ok(Command::VerifyBackup { .. })
    ));
    assert!(matches!(
        parse_args(["verify-anchor", "--file", "a.json"]),
        Ok(Command::VerifyAnchor { .. })
    ));
    assert!(matches!(
        parse_args([
            "verify-checkpoint",
            "--file",
            "c.json",
            "--pubkey",
            "aa",
            "--pubkey",
            "bb",
            "--threshold",
            "2",
            "--prev",
            "p.json"
        ]),
        Ok(Command::VerifyCheckpoint { threshold: 2, .. })
    ));
    assert!(matches!(
        parse_args([
            "verify-audit-chain",
            "--file",
            "e.json",
            "--head-seq",
            "4",
            "--head-hash",
            "ff"
        ]),
        Ok(Command::VerifyAuditChain {
            head_seq: Some(4),
            ..
        })
    ));

    // Rejected invalid invocations
    assert!(parse_args::<[&str; 0], &str>([]).is_err());
    assert!(parse_args(["nope"]).is_err());
    assert!(parse_args(["verify-backup", "--file", "b.enc"]).is_err());
    assert!(parse_args([
        "verify-manifest",
        "--file",
        "m.json",
        "--key-file",
        "a",
        "--key-env",
        "B"
    ])
    .is_err());
    assert!(parse_args([
        "verify-checkpoint",
        "--file",
        "c.json",
        "--pubkey",
        "aa",
        "--threshold",
        "0"
    ])
    .is_err());
    assert!(parse_args(["verify-audit-chain", "--file", "e.json", "--head-seq", "1"]).is_err());
}

#[test]
fn streaming_backup_signed_anchored_and_cli_roundtrip() {
    use circula_verify::cli::{run_command, KeySource};
    use circula_verify::{
        verify_anchored_backup_reader, verify_backup_reader, verify_signed_backup_reader,
    };
    use sha2::{Digest, Sha256};
    use std::io::{Cursor, Read, Write};
    use std::sync::atomic::{AtomicBool, Ordering};

    struct FailOnRead(AtomicBool);
    impl Read for &FailOnRead {
        fn read(&mut self, _buf: &mut [u8]) -> std::io::Result<usize> {
            self.0.store(true, Ordering::SeqCst);
            Err(std::io::Error::other("reader must not be touched"))
        }
    }

    let encryption = b64_std_encode(&[0x42; 32]);
    let wrong_encryption = b64_std_encode(&[0x77; 32]);
    let signing = SecretBytes::new(b"stream-manifest-signing-key");
    let plaintext = b"streaming multichunk backup payload for verification!";
    let container = encrypt_backup(plaintext, encryption.as_bytes(), 8, [4; 16], [5; 8]).unwrap();

    // Streaming verify_backup_reader
    let ok = verify_backup_reader(Cursor::new(&container), encryption.as_bytes());
    assert!(ok.ok, "{:?}", ok.findings);
    assert_eq!(ok.details["kdf"], KDF_HKDF);
    assert_eq!(ok.details["chunk_size"], 8);
    assert_eq!(ok.details["plaintext_len"], plaintext.len() as u64);

    let mut tampered = container.clone();
    *tampered.last_mut().unwrap() ^= 1;
    assert!(!verify_backup_reader(Cursor::new(&tampered), encryption.as_bytes()).ok);
    assert!(
        !verify_backup_reader(
            Cursor::new(&container[..container.len() - 4]),
            encryption.as_bytes()
        )
        .ok
    );
    assert!(!verify_backup_reader(Cursor::new(&container), wrong_encryption.as_bytes()).ok);

    // Build signed manifest
    let mut m = sample_manifest();
    m.backup_seq = 12;
    m.cipher = "aes-256-gcm-chunked-v1".into();
    m.bytes = container.len() as i64;
    m.sha256 = hex::encode(Sha256::digest(&container));
    m.plaintext_bytes = plaintext.len() as i64;
    m.plaintext_sha256 = hex::encode(Sha256::digest(plaintext));
    sign_manifest_v2(&mut m, &signing).unwrap();
    let manifest_json = serde_json::to_vec(&m).unwrap();

    // Manifest auth failure must fail BEFORE reading backup stream
    let probe = FailOnRead(AtomicBool::new(false));
    let bad_auth = verify_signed_backup_reader(
        &manifest_json,
        &probe,
        b"wrong-signing-key",
        encryption.as_bytes(),
    );
    assert!(!bad_auth.ok);
    assert!(!probe.0.load(Ordering::SeqCst));

    // Valid streaming signed backup
    let signed_ok = verify_signed_backup_reader(
        &manifest_json,
        Cursor::new(&container),
        signing.expose_secret(),
        encryption.as_bytes(),
    );
    assert!(signed_ok.ok, "{:?}", signed_ok.findings);
    assert_eq!(signed_ok.details["backup_seq"], 12);
    assert_eq!(signed_ok.details["bytes"], container.len() as u64);
    assert_eq!(signed_ok.details["plaintext_bytes"], plaintext.len() as u64);
    assert_eq!(signed_ok.details["rollback_checked"], false);

    // Tampered, truncated, trailing, and wrong-key rejections
    let mut trailing = container.clone();
    trailing.push(0xAA);
    assert!(
        !verify_signed_backup_reader(
            &manifest_json,
            Cursor::new(&tampered),
            signing.expose_secret(),
            encryption.as_bytes()
        )
        .ok
    );
    assert!(
        !verify_signed_backup_reader(
            &manifest_json,
            Cursor::new(&container[..container.len() - 10]),
            signing.expose_secret(),
            encryption.as_bytes()
        )
        .ok
    );
    assert!(
        !verify_signed_backup_reader(
            &manifest_json,
            Cursor::new(&trailing),
            signing.expose_secret(),
            encryption.as_bytes()
        )
        .ok
    );
    assert!(
        !verify_signed_backup_reader(
            &manifest_json,
            Cursor::new(&container),
            signing.expose_secret(),
            wrong_encryption.as_bytes()
        )
        .ok
    );

    // Valid streaming anchored backup using signed rollback anchor v1
    let anchor_bytes = {
        fn hmac_sha256(key: &[u8], a: &[u8], b: &[u8]) -> [u8; 32] {
            let mut k = [0u8; 64];
            if key.len() > 64 {
                k[..32].copy_from_slice(&Sha256::digest(key));
            } else {
                k[..key.len()].copy_from_slice(key);
            }
            let ipad: [u8; 64] = std::array::from_fn(|i| k[i] ^ 0x36);
            let opad: [u8; 64] = std::array::from_fn(|i| k[i] ^ 0x5c);
            let mut inner = Sha256::new();
            inner.update(ipad);
            inner.update(a);
            inner.update(b);
            let inner_hash = inner.finalize();
            let mut outer = Sha256::new();
            outer.update(opad);
            outer.update(inner_hash);
            outer.finalize().into()
        }
        #[derive(serde::Serialize)]
        struct AnchorOut<'a> {
            version: i32,
            backup_seq: i64,
            created_at: &'a str,
            schema_version: i32,
            backup_sha256: &'a str,
        }
        let body = serde_json::to_vec(&AnchorOut {
            version: 1,
            backup_seq: m.backup_seq,
            created_at: &m.created_at,
            schema_version: m.schema_version,
            backup_sha256: &m.sha256,
        })
        .unwrap();
        let tag = hex::encode(hmac_sha256(
            signing.expose_secret(),
            b"circula-rollback-anchor-v1\n",
            &body,
        ));
        let mut val: serde_json::Value = serde_json::from_slice(&body).unwrap();
        val["hmac_sha256"] = serde_json::Value::String(tag);
        serde_json::to_vec(&val).unwrap()
    };

    let anchored_ok = verify_anchored_backup_reader(
        &manifest_json,
        Cursor::new(&container),
        signing.expose_secret(),
        encryption.as_bytes(),
        &anchor_bytes,
    );
    assert!(anchored_ok.ok, "{:?}", anchored_ok.findings);
    assert_eq!(anchored_ok.details["rollback_checked"], true);

    // Anchor mismatch must fail before reading stream
    let probe2 = FailOnRead(AtomicBool::new(false));
    let mut rolled_back = m.clone();
    rolled_back.backup_seq -= 1;
    sign_manifest_v2(&mut rolled_back, &signing).unwrap();
    let rb_json = serde_json::to_vec(&rolled_back).unwrap();
    let anchored_rb = verify_anchored_backup_reader(
        &rb_json,
        &probe2,
        signing.expose_secret(),
        encryption.as_bytes(),
        &anchor_bytes,
    );
    assert!(!anchored_rb.ok);
    assert!(!probe2.0.load(Ordering::SeqCst));

    // CLI streaming verify-backup & verify-signed-backup on real temp files
    let dir =
        std::env::temp_dir().join(format!("circula-verify-stream-test-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let write_file = |name: &str, bytes: &[u8], secret: bool| {
        let p = dir.join(name);
        let mut opts = std::fs::OpenOptions::new();
        opts.write(true).create(true).truncate(true);
        #[cfg(unix)]
        if secret {
            use std::os::unix::fs::OpenOptionsExt;
            opts.mode(0o600);
        }
        #[cfg(not(unix))]
        let _ = secret;
        let mut f = opts.open(&p).unwrap();
        f.write_all(bytes).unwrap();
        p
    };
    let backup_path = write_file("backup.enc", &container, false);
    let enc_key_path = write_file("enc.key", encryption.as_bytes(), true);
    let man_path = write_file("manifest.json", &manifest_json, false);
    let man_key_path = write_file("man.key", signing.expose_secret(), true);
    let anchor_path = write_file("anchor.json", &anchor_bytes, false);

    let cli_backup = run_command(Command::VerifyBackup {
        file: backup_path.clone(),
        key: KeySource::File(enc_key_path.clone()),
    })
    .unwrap()
    .unwrap();
    assert!(cli_backup.ok, "{:?}", cli_backup.findings);

    let cli_signed = run_command(Command::VerifySignedBackup {
        file: backup_path.clone(),
        key: KeySource::File(enc_key_path.clone()),
        manifest: man_path.clone(),
        manifest_key: KeySource::File(man_key_path.clone()),
        rollback_anchor: Some(anchor_path),
    })
    .unwrap()
    .unwrap();
    assert!(cli_signed.ok, "{:?}", cli_signed.findings);
    assert_eq!(cli_signed.details["rollback_checked"], true);

    let bad_path = write_file("tampered.enc", &tampered, false);
    let cli_bad = run_command(Command::VerifyBackup {
        file: bad_path,
        key: KeySource::File(enc_key_path),
    })
    .unwrap()
    .unwrap();
    assert!(!cli_bad.ok);

    let _ = std::fs::remove_dir_all(&dir);
}

#[test]
fn export_package_is_checked_against_manifest_and_reconciliation() {
    use sha2::{Digest, Sha256};

    let package = |balance: i64| {
        let doc = serde_json::json!({
            "schema_version": 1, "network_id": "n", "scope": "ledger",
            "decimals": 2, "ledger_seq": 1,
            "tables": {
                "accounts": [{"id": "a", "balance": -5}, {"id": "b", "balance": balance}],
                "transactions": [],
                "transaction_status_events": [],
                "entries": [
                    {"id": "1", "tx_id": "t", "account_id": "a", "amount": -5, "ledger_seq": 1},
                    {"id": "2", "tx_id": "t", "account_id": "b", "amount": 5, "ledger_seq": 1},
                ],
            },
        })
        .to_string()
        .into_bytes();
        let manifest = serde_json::json!({
            "schema_version": 1, "network_id": "n", "scope": "ledger", "format": "json",
            "decimals": 2, "ledger_seq": 1,
            "files": [{
                "name": "ledger.json", "rows": 4, "bytes": doc.len(),
                "sha256": hex::encode(Sha256::digest(&doc)),
            }],
            "reconciliation": {
                "entries": 2, "entry_sum": 0, "balance_total": 0,
                "accounts": {
                    "nonzero": 2,
                    "sha256": hex::encode(Sha256::digest(b"a,-5\nb,5\n")),
                },
            },
        });
        std::collections::BTreeMap::from([
            (
                "manifest.json".to_string(),
                manifest.to_string().into_bytes(),
            ),
            ("ledger.json".to_string(), doc),
        ])
    };

    let good = circula_verify::verify_export_files(&package(5));
    assert!(good.ok, "{:?}", good.findings);
    let bad = circula_verify::verify_export_files(&package(6));
    assert!(bad.findings[0].contains("balance"), "{:?}", bad.findings);
}

#[test]
fn audit_chain_sa13_legacy_without_head_api_and_cli() {
    use circula_crypto::AuditVerifyOptions;
    use circula_verify::cli::run_command;
    use circula_verify::verify_audit_chain_bytes_with_options;

    let chain = build_audit_chain(3);
    let head = chain.last().unwrap();
    let chain_json = serde_json::to_vec(&chain).unwrap();

    // Default options still fail closed without an expected head.
    let strict_no_head =
        verify_audit_chain_bytes_with_options(&chain_json, None, AuditVerifyOptions::default());
    assert!(!strict_no_head.ok);

    // SA-13 legacy mode allows missing head while still verifying hashes and links.
    let legacy_ok = verify_audit_chain_bytes_with_options(
        &chain_json,
        None,
        AuditVerifyOptions {
            legacy_audit_without_head: true,
        },
    );
    assert!(legacy_ok.ok, "unexpected: {:?}", legacy_ok.findings);
    assert_eq!(legacy_ok.details["events_checked"], 3);
    assert_eq!(legacy_ok.details["last_seq"], 3);
    assert_eq!(legacy_ok.details["legacy_audit_without_head"], true);

    // Tampered chain still fails even under SA-13 legacy mode!
    let mut tampered = chain.clone();
    tampered[1].reason = "corrupted".into();
    let tampered_json = serde_json::to_vec(&tampered).unwrap();
    let legacy_bad = verify_audit_chain_bytes_with_options(
        &tampered_json,
        None,
        AuditVerifyOptions {
            legacy_audit_without_head: true,
        },
    );
    assert!(!legacy_bad.ok);
    assert!(legacy_bad
        .findings
        .iter()
        .any(|f| f.contains("does not match its hash")));

    // CLI parser accepts --legacy-without-head and rejects combining it with --head-seq/--head-hash.
    assert!(matches!(
        parse_args([
            "verify-audit-chain",
            "--file",
            "e.json",
            "--legacy-without-head"
        ]),
        Ok(Command::VerifyAuditChain {
            legacy_without_head: true,
            head_seq: None,
            head_hash: None,
            ..
        })
    ));
    assert!(parse_args([
        "verify-audit-chain",
        "--file",
        "e.json",
        "--legacy-without-head",
        "--head-seq",
        "3",
        "--head-hash",
        &head.hash,
    ])
    .is_err());

    // CLI run_command roundtrip with real file and symlink rejection.
    let dir = std::env::temp_dir().join(format!("circula-verify-sa13-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let chain_path = dir.join("chain.json");
    std::fs::write(&chain_path, &chain_json).unwrap();

    let cmd = parse_args([
        "verify-audit-chain",
        "--file",
        chain_path.to_str().unwrap(),
        "--legacy-without-head",
    ])
    .unwrap();
    let rep = run_command(cmd).unwrap().unwrap();
    assert!(rep.ok, "{:?}", rep.findings);

    let _ = std::fs::remove_dir_all(&dir);
}

#[test]
fn anchor_against_chains_api_and_cli_cross_checks_and_redacts_key() {
    use circula_crypto::anchor::anchor_db_id_from_events;
    use circula_verify::cli::run_command;
    use circula_verify::verify_anchor_against_chains_bytes;

    let secret_key = b"anchor-chains-secret-canary-9876";
    let net_chain = build_audit_chain(3);
    let mut plat_chain = Vec::new();
    let mut prev = String::new();
    for i in 1..=2 {
        let mut ev = AuditEventRecord {
            prev_hash: prev.clone(),
            id: format!("plat-{i}"),
            network_id: String::new(),
            seq: i,
            occurred_at_ms: 1_750_000_000_500 + i * 1_000,
            actor_type: "system".into(),
            action: "platform.check".into(),
            ..Default::default()
        };
        ev.hash = audit_hash(&ev);
        prev = ev.hash.clone();
        plat_chain.push(ev);
    }

    let db_id = anchor_db_id_from_events(net_chain.iter().chain(plat_chain.iter()));
    let mut anchor = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-06-01T12:00:00Z".into(),
        db_id,
        networks: vec![AnchorNetwork {
            network_id: "net-1".into(),
            slug: "commons".into(),
            seq: 2,
            hash: net_chain[1].hash.clone(),
        }],
        platform: Some(AnchorCheckpoint {
            seq: 2,
            hash: plat_chain[1].hash.clone(),
        }),
        mac: None,
    };
    anchor.mac = Some(compute_anchor_mac(&anchor, secret_key).unwrap());
    let anchor_json = serde_json::to_vec(&anchor).unwrap();

    let chains_json = serde_json::to_vec(&serde_json::json!({
        "platform": plat_chain,
        "net-1": net_chain,
    }))
    .unwrap();

    // Valid authenticated anchor + post-anchor growth passes.
    let ok = verify_anchor_against_chains_bytes(&anchor_json, Some(secret_key), &chains_json);
    assert!(ok.ok, "unexpected: {:?}", ok.findings);
    assert_eq!(ok.details["auth"], "verified");
    assert_eq!(ok.details["chains_checked"], true);
    assert_eq!(ok.details["scopes_checked"], 2);
    assert!(!serde_json::to_string(&ok)
        .unwrap()
        .contains("anchor-chains-secret-canary-9876"));

    // Wrong key fails closed without leaking key.
    let wrong = verify_anchor_against_chains_bytes(
        &anchor_json,
        Some(b"wrong-anchor-chains-canary-000"),
        &chains_json,
    );
    assert!(!wrong.ok);
    assert!(!serde_json::to_string(&wrong)
        .unwrap()
        .contains("wrong-anchor-chains-canary-000"));

    // Truncated network chain (only 1 event while anchor expects seq 2) fails.
    let truncated_json = serde_json::to_vec(&serde_json::json!({
        "platform": plat_chain,
        "net-1": &net_chain[..1],
    }))
    .unwrap();
    let trunc = verify_anchor_against_chains_bytes(&anchor_json, Some(secret_key), &truncated_json);
    assert!(!trunc.ok);
    assert!(trunc.findings.iter().any(|f| f.contains("missing")));

    // Duplicate scope keys in chains JSON must be rejected instead of silently overwritten.
    let plat_str = serde_json::to_string(&plat_chain).unwrap();
    let net_str = serde_json::to_string(&net_chain).unwrap();
    let dup_key_json = format!("{{\"platform\":{plat_str},\"net-1\":[],\"net-1\":{net_str}}}");
    let dup =
        verify_anchor_against_chains_bytes(&anchor_json, Some(secret_key), dup_key_json.as_bytes());
    assert!(!dup.ok, "duplicate scope key JSON must fail closed");
    assert!(
        dup.findings.iter().any(|f| f.contains("duplicate")),
        "expected duplicate key finding, got: {:?}",
        dup.findings
    );

    // CLI --chains roundtrip + symlink rejection.
    let dir = std::env::temp_dir().join(format!(
        "circula-verify-anchor-chains-{}",
        std::process::id()
    ));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let anchor_path = dir.join("anchor.json");
    let chains_path = dir.join("chains.json");
    let key_path = dir.join("anchor.key");
    std::fs::write(&anchor_path, &anchor_json).unwrap();
    std::fs::write(&chains_path, &chains_json).unwrap();
    {
        use std::io::Write;
        let mut opts = std::fs::OpenOptions::new();
        opts.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            opts.mode(0o600);
        }
        opts.open(&key_path).unwrap().write_all(secret_key).unwrap();
    }

    let cmd = parse_args([
        "verify-anchor",
        "--file",
        anchor_path.to_str().unwrap(),
        "--key-file",
        key_path.to_str().unwrap(),
        "--chains",
        chains_path.to_str().unwrap(),
    ])
    .unwrap();
    let cli_ok = run_command(cmd).unwrap().unwrap();
    assert!(cli_ok.ok, "{:?}", cli_ok.findings);

    #[cfg(unix)]
    {
        let sym = dir.join("chains-link.json");
        std::os::unix::fs::symlink(&chains_path, &sym).unwrap();
        let sym_cmd = parse_args([
            "verify-anchor",
            "--file",
            anchor_path.to_str().unwrap(),
            "--key-file",
            key_path.to_str().unwrap(),
            "--chains",
            sym.to_str().unwrap(),
        ])
        .unwrap();
        let err = run_command(sym_cmd).unwrap_err();
        assert!(err.contains("symlinks are not permitted"), "got: {err}");
    }

    let _ = std::fs::remove_dir_all(&dir);
}

#[test]
fn checkpoint_and_quorum_against_audit_chain_api_and_cli() {
    use circula_verify::cli::run_command;
    use circula_verify::{
        verify_checkpoint_against_audit_chain_bytes,
        verify_quorum_checkpoint_against_audit_chain_bytes,
    };

    let s1 = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x11; 32]));
    let s2 = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x22; 32]));
    let chain = build_audit_chain(3);
    let head = chain.last().unwrap();
    let chain_json = serde_json::to_vec(&chain).unwrap();

    let payload = CheckpointPayload {
        network_id: "net-1".into(),
        audit_seq: 2,
        audit_hash: chain[1].hash.clone(),
        ledger_seq: 10,
        backup_seq: 1,
        created_at_ms: 1_750_000_010_000,
    };
    let single = s1.sign_checkpoint(&payload).unwrap();
    let single_json = serde_json::to_vec(&single).unwrap();
    let pk1 = vec![s1.public_key().to_hex()];

    // Valid single-signer cross-check (live ledger_seq >= checkpoint ledger_seq).
    let ok = verify_checkpoint_against_audit_chain_bytes(
        &single_json,
        &pk1,
        &chain_json,
        Some((head.seq, &head.hash)),
        12,
    );
    assert!(ok.ok, "unexpected: {:?}", ok.findings);
    assert_eq!(ok.details["audit_chain_checked"], true);
    assert_eq!(ok.details["events_checked"], 3);

    // Ledger seq behind checkpoint fails.
    let behind = verify_checkpoint_against_audit_chain_bytes(
        &single_json,
        &pk1,
        &chain_json,
        Some((head.seq, &head.hash)),
        9,
    );
    assert!(!behind.ok);
    assert!(behind.findings.iter().any(|f| f.contains("ledger_seq")));

    // Audit hash mismatch fails.
    let mut bad_payload = payload.clone();
    bad_payload.audit_hash = "ff".repeat(32);
    let bad_single_json = serde_json::to_vec(&s1.sign_checkpoint(&bad_payload).unwrap()).unwrap();
    let bad_hash = verify_checkpoint_against_audit_chain_bytes(
        &bad_single_json,
        &pk1,
        &chain_json,
        Some((head.seq, &head.hash)),
        12,
    );
    assert!(!bad_hash.ok);

    // Valid 2-of-2 quorum cross-check.
    let mut q = QuorumCheckpoint::new(payload);
    q.push_signed(&s1.sign_checkpoint(&q.payload).unwrap())
        .unwrap();
    q.push_signed(&s2.sign_checkpoint(&q.payload).unwrap())
        .unwrap();
    let q_json = serde_json::to_vec(&q).unwrap();
    let pks = vec![s1.public_key().to_hex(), s2.public_key().to_hex()];
    let q_ok = verify_quorum_checkpoint_against_audit_chain_bytes(
        &q_json,
        &pks,
        2,
        &chain_json,
        Some((head.seq, &head.hash)),
        10,
    );
    assert!(q_ok.ok, "unexpected: {:?}", q_ok.findings);
    assert_eq!(q_ok.details["mode"], "quorum");
    assert_eq!(q_ok.details["audit_chain_checked"], true);

    // CLI flag validation: --audit-chain requires --ledger-seq; expected-head flags require both and --audit-chain.
    assert!(parse_args([
        "verify-checkpoint",
        "--file",
        "c.json",
        "--pubkey",
        &pk1[0],
        "--audit-chain",
        "e.json"
    ])
    .is_err());
    assert!(parse_args([
        "verify-checkpoint",
        "--file",
        "c.json",
        "--pubkey",
        &pk1[0],
        "--ledger-seq",
        "10"
    ])
    .is_err());
    assert!(parse_args([
        "verify-checkpoint",
        "--file",
        "c.json",
        "--pubkey",
        &pk1[0],
        "--expected-head-seq",
        "3",
        "--expected-head-hash",
        &head.hash
    ])
    .is_err());

    // CLI execution roundtrip.
    let dir = std::env::temp_dir().join(format!("circula-verify-cp-chain-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let cp_path = dir.join("cp.json");
    let q_path = dir.join("q.json");
    let ev_path = dir.join("events.json");
    std::fs::write(&cp_path, &single_json).unwrap();
    std::fs::write(&q_path, &q_json).unwrap();
    std::fs::write(&ev_path, &chain_json).unwrap();

    let cmd = parse_args([
        "verify-checkpoint",
        "--file",
        cp_path.to_str().unwrap(),
        "--pubkey",
        &pk1[0],
        "--audit-chain",
        ev_path.to_str().unwrap(),
        "--ledger-seq",
        "12",
        "--expected-head-seq",
        &head.seq.to_string(),
        "--expected-head-hash",
        &head.hash,
    ])
    .unwrap();
    let cli_ok = run_command(cmd).unwrap().unwrap();
    assert!(cli_ok.ok, "{:?}", cli_ok.findings);

    let q_cmd = parse_args([
        "verify-checkpoint",
        "--file",
        q_path.to_str().unwrap(),
        "--pubkey",
        &pks[0],
        "--pubkey",
        &pks[1],
        "--threshold",
        "2",
        "--audit-chain",
        ev_path.to_str().unwrap(),
        "--ledger-seq",
        "10",
        "--expected-head-seq",
        &head.seq.to_string(),
        "--expected-head-hash",
        &head.hash,
    ])
    .unwrap();
    let cli_q_ok = run_command(q_cmd).unwrap().unwrap();
    assert!(cli_q_ok.ok, "{:?}", cli_q_ok.findings);

    let _ = std::fs::remove_dir_all(&dir);
}

#[test]
fn verify_snapshot_api_and_cli_valid_tampered_corrupt_and_symlink_rejected() {
    use circula_verify::cli::run_command;
    use circula_verify::verify_snapshot_bytes;

    let valid_snapshot = serde_json::json!({
        "network_id": "net-1",
        "policies": [
            {"network_id": "net-1", "version": 1, "default_credit_limit": 5000}
        ],
        "accounts": [
            {"network_id": "net-1", "id": "alice", "is_system": false, "balance": -1000},
            {"network_id": "net-1", "id": "bob", "is_system": false, "balance": 1000}
        ],
        "transactions": [
            {"network_id": "net-1", "id": "tx-1", "kind": "trade", "status": "completed", "amount": 1000, "reversed_total": 0}
        ],
        "entries": [
            {"network_id": "net-1", "id": "e-1", "tx_id": "tx-1", "account_id": "alice", "amount": -1000, "ledger_seq": 1, "posted_at": 100},
            {"network_id": "net-1", "id": "e-2", "tx_id": "tx-1", "account_id": "bob", "amount": 1000, "ledger_seq": 1, "posted_at": 100}
        ],
        "credit_checks": [
            {
                "entry_id": "e-1",
                "network_id": "net-1",
                "legacy_unverified": false,
                "checked_at": 100,
                "policy_version": 1,
                "balance_before": 0,
                "is_system": false,
                "limit_override": null,
                "limit_override_until": null,
                "effective_limit": 5000
            }
        ]
    });
    let valid_bytes = serde_json::to_vec(&valid_snapshot).unwrap();
    let ok = verify_snapshot_bytes(&valid_bytes);
    assert!(ok.ok, "unexpected findings: {:?}", ok.findings);
    assert_eq!(ok.kind, "snapshot");
    assert_eq!(ok.details["coverage"]["status"], "complete");
    assert_eq!(ok.details["coverage"]["checked_debits"], 1);

    // Tampered balance fails (LED-3 balance mismatch + non-zero-sum).
    let mut tampered = valid_snapshot.clone();
    tampered["accounts"][1]["balance"] = serde_json::json!(999);
    let bad = verify_snapshot_bytes(&serde_json::to_vec(&tampered).unwrap());
    assert!(!bad.ok);
    assert!(!bad.findings.is_empty());

    // Corrupt credit_checks row (legacy_unverified=true WITH witness fields) fails closed.
    let mut corrupt = valid_snapshot.clone();
    corrupt["credit_checks"][0]["legacy_unverified"] = serde_json::json!(true);
    let bad_corrupt = verify_snapshot_bytes(&serde_json::to_vec(&corrupt).unwrap());
    assert!(!bad_corrupt.ok);

    // CLI missing --file rejected.
    assert!(parse_args(["verify-snapshot"]).is_err());

    // CLI run_command roundtrip + symlink rejection.
    let dir = std::env::temp_dir().join(format!("circula-verify-snap-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let snap_path = dir.join("snapshot.json");
    std::fs::write(&snap_path, &valid_bytes).unwrap();

    let cmd = parse_args(["verify-snapshot", "--file", snap_path.to_str().unwrap()]).unwrap();
    let cli_ok = run_command(cmd).unwrap().unwrap();
    assert!(cli_ok.ok, "{:?}", cli_ok.findings);

    #[cfg(unix)]
    {
        let sym = dir.join("snap-link.json");
        std::os::unix::fs::symlink(&snap_path, &sym).unwrap();
        let sym_cmd = parse_args(["verify-snapshot", "--file", sym.to_str().unwrap()]).unwrap();
        let err = run_command(sym_cmd).unwrap_err();
        assert!(err.contains("symlinks are not permitted"), "got: {err}");
    }

    let _ = std::fs::remove_dir_all(&dir);
}

#[test]
fn verify_rollback_anchor_and_manifest_key_env_cli() {
    use circula_verify::cli::run_command;
    use circula_verify::verify_rollback_anchor_bytes;
    use sha2::{Digest, Sha256};

    let signing_key = b"rollback-anchor-secret-canary-5555";
    let key = SecretBytes::new(signing_key);

    let mut manifest = sample_manifest();
    manifest.backup_seq = 7;
    manifest.cipher = "aes-256-gcm-chunked-v1".into();
    sign_manifest_v2(&mut manifest, &key).unwrap();
    let manifest_json = serde_json::to_vec(&manifest).unwrap();

    // Build authentic Go rollback anchor v1.
    let anchor_bytes = {
        fn hmac_sha256(key: &[u8], a: &[u8], b: &[u8]) -> [u8; 32] {
            let mut k = [0u8; 64];
            if key.len() > 64 {
                k[..32].copy_from_slice(&Sha256::digest(key));
            } else {
                k[..key.len()].copy_from_slice(key);
            }
            let ipad: [u8; 64] = std::array::from_fn(|i| k[i] ^ 0x36);
            let opad: [u8; 64] = std::array::from_fn(|i| k[i] ^ 0x5c);
            let mut inner = Sha256::new();
            inner.update(ipad);
            inner.update(a);
            inner.update(b);
            let inner_hash = inner.finalize();
            let mut outer = Sha256::new();
            outer.update(opad);
            outer.update(inner_hash);
            outer.finalize().into()
        }
        #[derive(serde::Serialize)]
        struct AnchorOut<'a> {
            version: i32,
            backup_seq: i64,
            created_at: &'a str,
            schema_version: i32,
            backup_sha256: &'a str,
        }
        let body = serde_json::to_vec(&AnchorOut {
            version: 1,
            backup_seq: manifest.backup_seq,
            created_at: &manifest.created_at,
            schema_version: manifest.schema_version,
            backup_sha256: &manifest.sha256,
        })
        .unwrap();
        let tag = hex::encode(hmac_sha256(
            signing_key,
            b"circula-rollback-anchor-v1\n",
            &body,
        ));
        let mut val: serde_json::Value = serde_json::from_slice(&body).unwrap();
        val["hmac_sha256"] = serde_json::Value::String(tag);
        serde_json::to_vec(&val).unwrap()
    };

    // Standalone rollback anchor verification passes and never leaks secret key.
    let standalone_ok = verify_rollback_anchor_bytes(&anchor_bytes, signing_key, None);
    assert!(standalone_ok.ok, "{:?}", standalone_ok.findings);
    assert_eq!(standalone_ok.kind, "rollback-anchor");
    assert_eq!(standalone_ok.details["backup_seq"], 7);
    assert_eq!(standalone_ok.details["manifest_checked"], false);
    assert!(!serde_json::to_string(&standalone_ok)
        .unwrap()
        .contains("rollback-anchor-secret-canary-5555"));

    // Comparing against matching v2 manifest passes.
    let with_manifest_ok =
        verify_rollback_anchor_bytes(&anchor_bytes, signing_key, Some(&manifest_json));
    assert!(with_manifest_ok.ok, "{:?}", with_manifest_ok.findings);
    assert_eq!(with_manifest_ok.details["manifest_checked"], true);

    // Regressed manifest fails with Rollback.
    let mut older = manifest.clone();
    older.backup_seq = 6;
    sign_manifest_v2(&mut older, &key).unwrap();
    let rb_fail = verify_rollback_anchor_bytes(
        &anchor_bytes,
        signing_key,
        Some(&serde_json::to_vec(&older).unwrap()),
    );
    assert!(!rb_fail.ok);

    // Wrong key fails without leaking key.
    let wrong_key_fail =
        verify_rollback_anchor_bytes(&anchor_bytes, b"wrong-rollback-canary-key", None);
    assert!(!wrong_key_fail.ok);
    assert!(!serde_json::to_string(&wrong_key_fail)
        .unwrap()
        .contains("wrong-rollback-canary-key"));

    // Tampered anchor fails.
    let mut tampered_val: serde_json::Value = serde_json::from_slice(&anchor_bytes).unwrap();
    tampered_val["backup_seq"] = serde_json::json!(99);
    assert!(
        !verify_rollback_anchor_bytes(
            &serde_json::to_vec(&tampered_val).unwrap(),
            signing_key,
            None
        )
        .ok
    );

    // CLI parser checks for verify-rollback-anchor and --manifest-key-env on verify-backup.
    assert!(parse_args(["verify-rollback-anchor", "--file", "a.json"]).is_err());
    assert!(parse_args([
        "verify-rollback-anchor",
        "--file",
        "a.json",
        "--key-file",
        "k",
        "--key-env",
        "K"
    ])
    .is_err());
    assert!(matches!(
        parse_args([
            "verify-backup",
            "--file",
            "b.enc",
            "--key-env",
            "ENC_KEY",
            "--manifest",
            "m.json",
            "--manifest-key-env",
            "MAN_KEY"
        ]),
        Ok(Command::VerifySignedBackup { .. })
    ));
    assert!(parse_args([
        "verify-backup",
        "--file",
        "b.enc",
        "--key-env",
        "ENC_KEY",
        "--manifest",
        "m.json",
        "--manifest-key-file",
        "k",
        "--manifest-key-env",
        "MAN_KEY"
    ])
    .is_err());

    // CLI run_command roundtrip for verify-rollback-anchor.
    let dir = std::env::temp_dir().join(format!("circula-verify-rb-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let anchor_path = dir.join("rollback.json");
    let man_path = dir.join("manifest.json");
    let key_path = dir.join("sign.key");
    std::fs::write(&anchor_path, &anchor_bytes).unwrap();
    std::fs::write(&man_path, &manifest_json).unwrap();
    {
        use std::io::Write;
        let mut opts = std::fs::OpenOptions::new();
        opts.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            opts.mode(0o600);
        }
        opts.open(&key_path)
            .unwrap()
            .write_all(signing_key)
            .unwrap();
    }

    let cmd = parse_args([
        "verify-rollback-anchor",
        "--file",
        anchor_path.to_str().unwrap(),
        "--key-file",
        key_path.to_str().unwrap(),
        "--manifest",
        man_path.to_str().unwrap(),
    ])
    .unwrap();
    let cli_ok = run_command(cmd).unwrap().unwrap();
    assert!(cli_ok.ok, "{:?}", cli_ok.findings);

    // Symlink rejection on verify-rollback-anchor --file and --manifest.
    #[cfg(unix)]
    {
        let sym_anchor = dir.join("rollback-link.json");
        std::os::unix::fs::symlink(&anchor_path, &sym_anchor).unwrap();
        let sym_cmd = parse_args([
            "verify-rollback-anchor",
            "--file",
            sym_anchor.to_str().unwrap(),
            "--key-file",
            key_path.to_str().unwrap(),
        ])
        .unwrap();
        assert!(run_command(sym_cmd)
            .unwrap_err()
            .contains("symlinks are not permitted"));

        let sym_man = dir.join("manifest-link.json");
        std::os::unix::fs::symlink(&man_path, &sym_man).unwrap();
        let sym_man_cmd = parse_args([
            "verify-rollback-anchor",
            "--file",
            anchor_path.to_str().unwrap(),
            "--key-file",
            key_path.to_str().unwrap(),
            "--manifest",
            sym_man.to_str().unwrap(),
        ])
        .unwrap();
        assert!(run_command(sym_man_cmd)
            .unwrap_err()
            .contains("symlinks are not permitted"));
    }

    // Real CLI binary invocation testing --key-env on verify-rollback-anchor and --manifest-key-env on verify-backup.
    let bin = env!("CARGO_BIN_EXE_circula-verify");
    let rb_out = std::process::Command::new(bin)
        .args([
            "verify-rollback-anchor",
            "--file",
            anchor_path.to_str().unwrap(),
            "--key-env",
            "CIRCULA_TEST_ROLLBACK_KEY",
            "--manifest",
            man_path.to_str().unwrap(),
        ])
        .env(
            "CIRCULA_TEST_ROLLBACK_KEY",
            "rollback-anchor-secret-canary-5555",
        )
        .output()
        .expect("run circula-verify binary");
    assert!(
        rb_out.status.success(),
        "stderr: {}",
        String::from_utf8_lossy(&rb_out.stderr)
    );
    let rb_stdout = String::from_utf8_lossy(&rb_out.stdout);
    assert!(!rb_stdout.contains("rollback-anchor-secret-canary-5555"));
    let rb_json: serde_json::Value = serde_json::from_str(&rb_stdout).unwrap();
    assert_eq!(rb_json["ok"], true);
    assert_eq!(rb_json["kind"], "rollback-anchor");

    // End-to-end verify-backup with --key-env and --manifest-key-env.
    let enc_secret = b64_std_encode(&[0x55u8; 32]);
    let plaintext = b"backup payload verified via env keys";
    let container = encrypt_backup(plaintext, enc_secret.as_bytes(), 16, [9; 16], [8; 8]).unwrap();
    let mut enc_man = sample_manifest();
    enc_man.backup_seq = 1;
    enc_man.cipher = "aes-256-gcm-chunked-v1".into();
    enc_man.bytes = container.len() as i64;
    enc_man.sha256 = hex::encode(Sha256::digest(&container));
    enc_man.plaintext_bytes = plaintext.len() as i64;
    enc_man.plaintext_sha256 = hex::encode(Sha256::digest(plaintext));
    sign_manifest_v2(&mut enc_man, &key).unwrap();
    let enc_backup_path = dir.join("env-backup.enc");
    let enc_man_path = dir.join("env-manifest.json");
    std::fs::write(&enc_backup_path, &container).unwrap();
    std::fs::write(&enc_man_path, serde_json::to_vec(&enc_man).unwrap()).unwrap();

    let bk_out = std::process::Command::new(bin)
        .args([
            "verify-backup",
            "--file",
            enc_backup_path.to_str().unwrap(),
            "--key-env",
            "CIRCULA_TEST_ENC_KEY",
            "--manifest",
            enc_man_path.to_str().unwrap(),
            "--manifest-key-env",
            "CIRCULA_TEST_MAN_KEY",
        ])
        .env("CIRCULA_TEST_ENC_KEY", &enc_secret)
        .env("CIRCULA_TEST_MAN_KEY", "rollback-anchor-secret-canary-5555")
        .output()
        .expect("run verify-backup binary");
    assert!(
        bk_out.status.success(),
        "stderr: {}",
        String::from_utf8_lossy(&bk_out.stderr)
    );
    let bk_stdout = String::from_utf8_lossy(&bk_out.stdout);
    assert!(!bk_stdout.contains(&enc_secret));
    assert!(!bk_stdout.contains("rollback-anchor-secret-canary-5555"));
    let bk_json: serde_json::Value = serde_json::from_str(&bk_stdout).unwrap();
    assert_eq!(bk_json["ok"], true);
    assert_eq!(bk_json["kind"], "signed-backup");

    let _ = std::fs::remove_dir_all(&dir);
}

#[test]
fn checkpoint_payload_invariants_delegated_to_crypto_reject_invalid_payloads() {
    let s1 = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x44; 32]));
    let pk1 = vec![s1.public_key().to_hex()];

    // Negative audit_seq must fail even when signature is valid.
    let neg_audit = CheckpointPayload {
        network_id: "net-1".into(),
        audit_seq: -1,
        audit_hash: "aa".repeat(32),
        ledger_seq: 1,
        backup_seq: 1,
        created_at_ms: 1_750_000_000_000,
    };
    let signed_neg = s1.sign_checkpoint(&neg_audit).unwrap();
    let rep_neg = verify_checkpoint_bytes(&serde_json::to_vec(&signed_neg).unwrap(), &pk1, 1, None);
    assert!(!rep_neg.ok);
    assert!(rep_neg.findings[0].contains("audit_seq"));

    // Non-empty audit_hash when audit_seq == 0 must fail.
    let bad_zero = CheckpointPayload {
        network_id: "net-1".into(),
        audit_seq: 0,
        audit_hash: "aa".repeat(32),
        ledger_seq: 0,
        backup_seq: 0,
        created_at_ms: 1_750_000_000_000,
    };
    let signed_zero = s1.sign_checkpoint(&bad_zero).unwrap();
    let rep_zero =
        verify_checkpoint_bytes(&serde_json::to_vec(&signed_zero).unwrap(), &pk1, 1, None);
    assert!(!rep_zero.ok);
    assert!(rep_zero.findings[0].contains("audit_hash"));
}
