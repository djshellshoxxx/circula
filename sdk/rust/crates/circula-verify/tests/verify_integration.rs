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
