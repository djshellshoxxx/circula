//! CPS-013 worked examples pinned through the public `circula_crypto` API.
//!
//! Spec vectors (published in `docs/protocols/CPS-013-audit-integrity.md`):
//! - section 2.3: the `AuditHash` conformance vector;
//! - section 5.2: the manifest HMAC-v2 conformance vector.
//!
//! The spec publishes no worked vector for the audit chain (section 3.2) or the
//! off-host anchor MAC (section 4.1). Those groups below are DERIVED vectors:
//! built by hand from the spec framing rules, recomputed independently with
//! Python `hashlib`/`hmac` (not with this crate), and then pinned as literals.
//! They are marked "derived" so they are never mistaken for spec-published values.

use circula_crypto::anchor::{
    anchor_db_id, compute_anchor_mac, verify_anchor, verify_anchor_json, AnchorAuthStatus,
    AnchorCheckpoint, AnchorError, AnchorNetwork, AuditAnchor, ANCHOR_VERSION_V2,
};
use circula_crypto::audit::{audit_hash, verify_audit_chain, AuditEventRecord, AuditFinding};
use circula_crypto::manifest::{
    canonical_manifest_v2_payload, compute_manifest_mac, parse_manifest_json, sign_manifest_v2,
    verify_manifest_auth, BackupManifest, HistoricalLimitCoverage, LedgerSummary,
    ManifestAuthStatus, ManifestError, ManifestHmacVersion, MANIFEST_DOMAIN_V2,
};
use circula_crypto::secret::SecretBytes;
use sha2::{Digest, Sha256};

/// The normative spec text, used to prove the literals below were not retyped wrongly.
const SPEC_MD: &str = include_str!("../../../../../docs/protocols/CPS-013-audit-integrity.md");

// ---------------------------------------------------------------------------
// Section 2.3 vector (spec-published).
// ---------------------------------------------------------------------------

const AUDIT_ID: &str = "01950000-0000-7000-8000-000000000001";
const AUDIT_NETWORK_ID: &str = "01950000-0000-7000-8000-000000000010";
const AUDIT_OCCURRED_AT_MS: i64 = 1_765_843_200_000;
const AUDIT_ACTOR_ID: &str = "01950000-0000-7000-8000-000000000101";
const AUDIT_TARGET_ID: &str = "01950000-0000-7000-8000-000000000201";
const AUDIT_IDEM_REF: &str = "c684dd39a241cdbb";
const AUDIT_SUMMARY_BEFORE: &str = r#"{"status":"proposed"}"#;
const AUDIT_SUMMARY_AFTER: &str = r#"{"amount":1000,"ledger_seq":1,"status":"completed"}"#;
const AUDIT_SUBJECT_A: &str = "01950000-0000-7000-8000-000000000101";
const AUDIT_SUBJECT_B: &str = "01950000-0000-7000-8000-000000000102";
const AUDIT_SUBJECTS_JOINED: &str =
    "01950000-0000-7000-8000-000000000101,01950000-0000-7000-8000-000000000102";
/// Spec section 2.3 expected `AuditHash`.
const SPEC_AUDIT_HASH: &str = "34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c";

/// The section 2.3 event with `SubjectIDs` in the spec's unsorted input order.
fn spec_event() -> AuditEventRecord {
    AuditEventRecord {
        prev_hash: String::new(),
        id: AUDIT_ID.to_string(),
        network_id: AUDIT_NETWORK_ID.to_string(),
        seq: 1,
        occurred_at_ms: AUDIT_OCCURRED_AT_MS,
        actor_type: "member".to_string(),
        actor_id: AUDIT_ACTOR_ID.to_string(),
        action: "transaction.completed".to_string(),
        target_type: "transaction".to_string(),
        target_id: AUDIT_TARGET_ID.to_string(),
        request_id: "req-00000001".to_string(),
        idem_ref: AUDIT_IDEM_REF.to_string(),
        summary_before: AUDIT_SUMMARY_BEFORE.to_string(),
        summary_after: AUDIT_SUMMARY_AFTER.to_string(),
        reason: String::new(),
        subject_ids: vec![AUDIT_SUBJECT_B.to_string(), AUDIT_SUBJECT_A.to_string()],
        hash: String::new(),
    }
}

/// The 16 frame fields of section 2.1 for the section 2.3 vector, in spec order.
fn spec_frame_fields() -> [&'static str; 16] {
    [
        "",
        AUDIT_ID,
        AUDIT_NETWORK_ID,
        "1",
        "1765843200000",
        "member",
        AUDIT_ACTOR_ID,
        "transaction.completed",
        "transaction",
        AUDIT_TARGET_ID,
        "req-00000001",
        AUDIT_IDEM_REF,
        AUDIT_SUMMARY_BEFORE,
        AUDIT_SUMMARY_AFTER,
        "",
        AUDIT_SUBJECTS_JOINED,
    ]
}

/// A named in-place edit applied to a copy of a known-good value in a negative control.
type Mutation<T> = (&'static str, Box<dyn Fn(&mut T)>);
/// A named field-value swap applied to a copy of the section 2.3 event.
type EventSwap = (&'static str, fn(&mut AuditEventRecord));

fn sha256_hex(bytes: &[u8]) -> String {
    hex::encode(Sha256::digest(bytes))
}

#[test]
fn cps013_literals_match_spec_text() {
    for literal in [
        AUDIT_ID,
        AUDIT_NETWORK_ID,
        AUDIT_ACTOR_ID,
        AUDIT_TARGET_ID,
        AUDIT_IDEM_REF,
        AUDIT_SUMMARY_BEFORE,
        AUDIT_SUMMARY_AFTER,
        AUDIT_SUBJECT_A,
        AUDIT_SUBJECT_B,
        AUDIT_SUBJECTS_JOINED,
        SPEC_AUDIT_HASH,
        "req-00000001",
        "1765843200000",
        SPEC_MANIFEST_PAYLOAD,
        SPEC_MANIFEST_KEY,
        SPEC_MANIFEST_TAG,
    ] {
        assert!(
            SPEC_MD.contains(literal),
            "literal not found in CPS-013 spec text: {literal}"
        );
    }
    assert!(SPEC_MD.contains("`644` bytes"));
    assert_eq!(SPEC_MANIFEST_PAYLOAD.len(), 644);
}

#[test]
fn cps013_2_3_audit_hash_matches_spec_vector() {
    let event = spec_event();
    assert_eq!(audit_hash(&event), SPEC_AUDIT_HASH);
    // Section 2.1 step 1: the input slice is copied before sorting, never mutated.
    assert_eq!(
        event.subject_ids,
        vec![AUDIT_SUBJECT_B.to_string(), AUDIT_SUBJECT_A.to_string()]
    );
}

#[test]
fn cps013_2_3_frame_bytes_hash_to_spec_vector() {
    // Independent of audit_hash: the section 2.1 frame (16 fields, single 0x1F
    // separators, no extra leading or trailing separator) must hash to the spec
    // value. Field 0 (`prev_hash`) is empty for genesis, so the frame legitimately
    // begins with exactly one 0x1F (the separator after field 0).
    let fields = spec_frame_fields();
    let frame = fields.join("\x1f");
    assert_eq!(frame.matches('\x1f').count(), 15);
    assert!(frame.starts_with('\x1f') && !frame.starts_with("\x1f\x1f"));
    assert!(!frame.ends_with('\x1f'));
    assert_eq!(sha256_hex(frame.as_bytes()), SPEC_AUDIT_HASH);
    assert_eq!(audit_hash(&spec_event()), sha256_hex(frame.as_bytes()));
}

#[test]
fn cps013_2_3_frame_negative_controls_do_not_match_spec_vector() {
    let fields = spec_frame_fields();
    let canonical = fields.join("\x1f");
    let variants: [(&str, String); 7] = [
        ("extra leading separator", format!("\x1f{canonical}")),
        ("extra trailing separator", format!("{canonical}\x1f")),
        ("0x1e delimiter", fields.join("\x1e")),
        ("comma delimiter", fields.join(",")),
        ("newline delimiter", fields.join("\n")),
        ("no delimiter", fields.concat()),
        ("NUL delimiter", fields.join("\0")),
    ];
    for (name, frame) in variants {
        assert_ne!(
            sha256_hex(frame.as_bytes()),
            SPEC_AUDIT_HASH,
            "delimiter control `{name}` must not reproduce the spec vector"
        );
    }

    // Reordering any adjacent pair of distinct fields changes the digest.
    for i in 0..fields.len() - 1 {
        if fields[i] == fields[i + 1] {
            continue;
        }
        let mut swapped = fields;
        swapped.swap(i, i + 1);
        assert_ne!(
            sha256_hex(swapped.join("\x1f").as_bytes()),
            SPEC_AUDIT_HASH,
            "swapping frame fields {i} and {} must change the hash",
            i + 1
        );
    }
}

#[test]
fn cps013_2_3_subject_order_does_not_change_hash() {
    let mut sorted = spec_event();
    sorted.subject_ids = vec![AUDIT_SUBJECT_A.to_string(), AUDIT_SUBJECT_B.to_string()];
    assert_eq!(audit_hash(&sorted), SPEC_AUDIT_HASH);
}

#[test]
fn cps013_2_3_stored_hash_field_is_not_hash_input() {
    let mut event = spec_event();
    event.hash = "deadbeef".to_string();
    assert_eq!(audit_hash(&event), SPEC_AUDIT_HASH);
    event.hash = SPEC_AUDIT_HASH.to_string();
    assert_eq!(audit_hash(&event), SPEC_AUDIT_HASH);
}

#[test]
fn cps013_2_3_flipping_any_hashed_field_changes_the_hash() {
    let mutations: Vec<Mutation<AuditEventRecord>> = vec![
        ("prev_hash", Box::new(|e| e.prev_hash = "0".repeat(64))),
        ("id", Box::new(|e| e.id.push('x'))),
        ("network_id", Box::new(|e| e.network_id.clear())),
        ("seq", Box::new(|e| e.seq = 2)),
        ("occurred_at_ms +1", Box::new(|e| e.occurred_at_ms += 1)),
        ("occurred_at_ms -1", Box::new(|e| e.occurred_at_ms -= 1)),
        ("actor_type", Box::new(|e| e.actor_type = "system".into())),
        ("actor_id", Box::new(|e| e.actor_id.clear())),
        (
            "action",
            Box::new(|e| e.action = "transaction.failed".into()),
        ),
        ("target_type", Box::new(|e| e.target_type = "member".into())),
        ("target_id", Box::new(|e| e.target_id.push('0'))),
        (
            "request_id",
            Box::new(|e| e.request_id = "req-00000002".into()),
        ),
        (
            "idem_ref",
            Box::new(|e| e.idem_ref = "c684dd39a241cdbc".into()),
        ),
        (
            "summary_before",
            Box::new(|e| e.summary_before = r#"{"status":"Proposed"}"#.into()),
        ),
        (
            "summary_after",
            Box::new(|e| e.summary_after = e.summary_after.replace("1000", "1001")),
        ),
        ("reason", Box::new(|e| e.reason = "x".into())),
        (
            "subject_ids drop one",
            Box::new(|e| e.subject_ids.truncate(1)),
        ),
        ("subject_ids clear", Box::new(|e| e.subject_ids.clear())),
        (
            "subject_ids replace one",
            Box::new(|e| e.subject_ids[0] = "01950000-0000-7000-8000-000000000103".into()),
        ),
    ];
    for (name, mutate) in mutations {
        let mut event = spec_event();
        mutate(&mut event);
        assert_ne!(
            audit_hash(&event),
            SPEC_AUDIT_HASH,
            "changing `{name}` must change the audit hash"
        );
    }
}

#[test]
fn cps013_2_3_swapping_field_values_across_positions_changes_the_hash() {
    let swaps: [EventSwap; 5] = [
        ("actor_id <-> target_id", |e| {
            core::mem::swap(&mut e.actor_id, &mut e.target_id)
        }),
        ("summary_before <-> summary_after", |e| {
            core::mem::swap(&mut e.summary_before, &mut e.summary_after)
        }),
        ("request_id <-> idem_ref", |e| {
            core::mem::swap(&mut e.request_id, &mut e.idem_ref)
        }),
        ("action <-> target_type", |e| {
            core::mem::swap(&mut e.action, &mut e.target_type)
        }),
        ("id <-> network_id", |e| {
            core::mem::swap(&mut e.id, &mut e.network_id)
        }),
    ];
    for (name, swap) in swaps {
        let mut event = spec_event();
        swap(&mut event);
        assert_ne!(audit_hash(&event), SPEC_AUDIT_HASH, "swap `{name}`");
    }
}

// ---------------------------------------------------------------------------
// Section 3.2 chain verification over the section 2.3 vector.
//
// Event 1 is the spec-published vector. Event 2 is DERIVED: its fields were
// chosen here, framed per section 2.1 with prev_hash = SPEC_AUDIT_HASH, and its
// digest was recomputed with Python hashlib.
// ---------------------------------------------------------------------------

/// Derived: SHA-256 of the section 2.1 frame of `chain_event_2()` (Python).
const DERIVED_EVENT_2_HASH: &str =
    "7fe5e12e62e8975539e7e6264d32cdacb0ee7cd74dccb16a6c91fabbbd909f59";

fn chain_event_1() -> AuditEventRecord {
    let mut e = spec_event();
    e.hash = SPEC_AUDIT_HASH.to_string();
    e
}

fn chain_event_2() -> AuditEventRecord {
    AuditEventRecord {
        prev_hash: SPEC_AUDIT_HASH.to_string(),
        id: "01950000-0000-7000-8000-000000000002".to_string(),
        network_id: AUDIT_NETWORK_ID.to_string(),
        seq: 2,
        occurred_at_ms: 1_765_843_260_000,
        actor_type: "network_administrator".to_string(),
        actor_id: "01950000-0000-7000-8000-000000000301".to_string(),
        action: "policy.changed".to_string(),
        target_type: "policy".to_string(),
        target_id: "01950000-0000-7000-8000-000000000401".to_string(),
        request_id: "req-00000002".to_string(),
        idem_ref: String::new(),
        summary_before: String::new(),
        summary_after: String::new(),
        reason: "rate review".to_string(),
        subject_ids: vec![AUDIT_SUBJECT_A.to_string()],
        hash: DERIVED_EVENT_2_HASH.to_string(),
    }
}

fn flip_first_hex_digit(hash: &str) -> String {
    let mut out = hash.to_string();
    let replacement = if hash.starts_with('0') { "1" } else { "0" };
    out.replace_range(0..1, replacement);
    out
}

#[test]
fn cps013_derived_event_2_hash_matches_independent_python_value() {
    assert_eq!(audit_hash(&chain_event_2()), DERIVED_EVENT_2_HASH);
}

#[test]
fn cps013_3_2_genesis_event_verifies_against_its_head() {
    let e1 = chain_event_1();
    let report = verify_audit_chain(std::slice::from_ref(&e1), Some((1, SPEC_AUDIT_HASH)));
    assert!(
        report.is_valid(),
        "unexpected findings: {:?}",
        report.findings
    );
    assert_eq!(report.events_checked, 1);
    assert_eq!(report.last_seq, 1);
    assert_eq!(report.last_hash, SPEC_AUDIT_HASH);
}

#[test]
fn cps013_3_2_two_event_chain_verifies_against_its_head() {
    let chain = [chain_event_1(), chain_event_2()];
    let report = verify_audit_chain(&chain, Some((2, DERIVED_EVENT_2_HASH)));
    assert!(
        report.is_valid(),
        "unexpected findings: {:?}",
        report.findings
    );
    assert_eq!(report.events_checked, 2);
    assert_eq!(report.last_seq, 2);
    assert_eq!(report.last_hash, DERIVED_EVENT_2_HASH);
}

#[test]
fn cps013_3_2_empty_scope_without_head_is_valid() {
    // Spec 3.2 step 5.
    let report = verify_audit_chain(&[], None);
    assert!(report.is_valid());
    assert_eq!(report.events_checked, 0);
    assert_eq!(report.last_seq, 0);
    assert_eq!(report.last_hash, "");
}

#[test]
fn cps013_3_2_content_tamper_of_genesis_is_reported_with_spec_text() {
    let mut chain = [chain_event_1(), chain_event_2()];
    chain[0].reason = "tampered".to_string();
    let report = verify_audit_chain(&chain, Some((2, DERIVED_EVENT_2_HASH)));
    assert_eq!(
        report.findings,
        vec![AuditFinding::ContentHashMismatch { seq: 1 }]
    );
    assert_eq!(
        report.findings[0].to_string(),
        "audit event 1 content does not match its hash"
    );
}

#[test]
fn cps013_3_2_altered_stored_genesis_hash_breaks_content_and_next_link() {
    let mut chain = [chain_event_1(), chain_event_2()];
    chain[0].hash = flip_first_hex_digit(SPEC_AUDIT_HASH);
    let report = verify_audit_chain(&chain, Some((2, DERIVED_EVENT_2_HASH)));
    assert_eq!(
        report.findings,
        vec![
            AuditFinding::ContentHashMismatch { seq: 1 },
            AuditFinding::BrokenPrevHash { seq: 2 },
        ]
    );
    assert_eq!(
        report.findings[1].to_string(),
        "audit event 2 breaks the hash chain"
    );
}

#[test]
fn cps013_3_2_wrong_prev_hash_is_reported_as_broken_chain() {
    // Event 2 with an empty prev_hash (as if it were a genesis event).
    let mut chain = [chain_event_1(), chain_event_2()];
    chain[1].prev_hash = String::new();
    let report = verify_audit_chain(&chain, Some((2, DERIVED_EVENT_2_HASH)));
    assert_eq!(
        report.findings,
        vec![AuditFinding::BrokenPrevHash { seq: 2 }]
    );

    // Genesis event claiming a predecessor.
    let mut genesis = chain_event_1();
    genesis.prev_hash = DERIVED_EVENT_2_HASH.to_string();
    let report = verify_audit_chain(&[genesis], Some((1, SPEC_AUDIT_HASH)));
    assert_eq!(
        report.findings,
        vec![AuditFinding::BrokenPrevHash { seq: 1 }]
    );
}

#[test]
fn cps013_3_2_deleting_genesis_is_a_sequence_gap() {
    let chain = [chain_event_2()];
    let report = verify_audit_chain(&chain, Some((2, DERIVED_EVENT_2_HASH)));
    assert_eq!(
        report.findings,
        vec![AuditFinding::SequenceGap {
            expected_seq: Some(1),
            actual_seq: 2,
        }]
    );
    assert_eq!(
        report.findings[0].to_string(),
        "audit sequence gap before 2"
    );
}

#[test]
fn cps013_3_2_head_checks_use_spec_text() {
    let chain = [chain_event_1(), chain_event_2()];

    // Tail truncation: events removed but the recorded head still points at seq 2.
    let truncated = verify_audit_chain(&chain[..1], Some((2, DERIVED_EVENT_2_HASH)));
    assert_eq!(
        truncated.findings,
        vec![AuditFinding::HeadMismatch {
            chain_end_seq: 1,
            head_seq: 2,
        }]
    );
    assert_eq!(
        truncated.findings[0].to_string(),
        "audit chain ends at event 1 but the recorded head is 2: events were removed or the head was altered"
    );

    // Same sequence, altered head hash.
    let bad_hash = flip_first_hex_digit(DERIVED_EVENT_2_HASH);
    let altered = verify_audit_chain(&chain, Some((2, &bad_hash)));
    assert_eq!(
        altered.findings,
        vec![AuditFinding::HeadMismatch {
            chain_end_seq: 2,
            head_seq: 2,
        }]
    );

    // Missing head with a non-empty chain.
    let missing = verify_audit_chain(&chain, None);
    assert_eq!(
        missing.findings,
        vec![AuditFinding::MissingAuditHead { chain_end_seq: 2 }]
    );
    assert_eq!(
        missing.findings[0].to_string(),
        "audit head record missing (chain ends at 2)"
    );

    // Recorded head with a non-positive sequence.
    let invalid = verify_audit_chain(&chain, Some((0, "")));
    assert_eq!(
        invalid.findings,
        vec![AuditFinding::InvalidAuditHeadSeq { head_seq: 0 }]
    );
    assert_eq!(
        invalid.findings[0].to_string(),
        "recorded audit head has invalid sequence 0"
    );
}

// ---------------------------------------------------------------------------
// Section 5.2 manifest HMAC-v2 vector (spec-published).
// ---------------------------------------------------------------------------

/// Spec 5.2 key (UTF-8 bytes).
const SPEC_MANIFEST_KEY: &str = "test-backup-signing-key-32-bytes";
/// Spec 5.2 canonical JSON payload (644 bytes), `file` cleared and `hmac_sha256` omitted.
const SPEC_MANIFEST_PAYLOAD: &str = r#"{"format":1,"created_at":"2026-12-16T12:00:00Z","reason":"scheduled","app_version":"0.1.0","schema_version":34,"file":"","bytes":4096,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","integrity_check":"ok","ledger_verification":{"status":"ok","networks":1,"failing_networks":0,"platform_audit":"ok","historical_limit_coverage":{"status":"complete","checked_debits":2,"system_debits":0,"legacy_unverified_debits":0,"unverifiable_debits":0}},"encrypted":true,"cipher":"aes-256-gcm-chunked-v1","plaintext_bytes":4000,"plaintext_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","hmac_version":2}"#;
/// Spec 5.2 expected `hmac_sha256`.
const SPEC_MANIFEST_TAG: &str = "31e92b1c3f718ff20e180a07eec06044441280c156a3717b5d9c0c665e192f5c";

/// Derived: the same manifest with `backup_seq = 1` (field 19, authenticated when
/// present), canonical bytes appended per the section 5.1 order; tag via Python.
const DERIVED_MANIFEST_SEQ1_TAG: &str =
    "935c267f7038bb79471b1d12dcecead9d9d96b59da54d1f190fdf64921069c4f";

fn manifest_key() -> SecretBytes {
    SecretBytes::new(SPEC_MANIFEST_KEY.as_bytes())
}

/// The manifest behind the section 5.2 vector, built from its fields (not parsed).
fn spec_manifest() -> BackupManifest {
    BackupManifest {
        format: 1,
        created_at: "2026-12-16T12:00:00Z".to_string(),
        reason: "scheduled".to_string(),
        app_version: "0.1.0".to_string(),
        schema_version: 34,
        file: String::new(),
        bytes: 4096,
        sha256: "a".repeat(64),
        integrity_check: "ok".to_string(),
        ledger_verification: LedgerSummary {
            status: "ok".to_string(),
            networks: 1,
            failing_networks: 0,
            reason: String::new(),
            platform_audit: "ok".to_string(),
            historical_limit_coverage: Some(HistoricalLimitCoverage {
                status: "complete".to_string(),
                checked_debits: 2,
                system_debits: 0,
                legacy_unverified_debits: 0,
                unverifiable_debits: 0,
            }),
        },
        encrypted: true,
        cipher: "aes-256-gcm-chunked-v1".to_string(),
        plaintext_bytes: 4000,
        plaintext_sha256: "b".repeat(64),
        hmac_version: 2,
        ..Default::default()
    }
}

fn signed_spec_manifest() -> BackupManifest {
    let mut m = spec_manifest();
    m.hmac_sha256 = SPEC_MANIFEST_TAG.to_string();
    m
}

#[test]
fn cps013_5_2_canonical_payload_matches_spec_bytes() {
    let payload = canonical_manifest_v2_payload(&spec_manifest()).unwrap();
    assert_eq!(payload.len(), 644);
    assert_eq!(payload, SPEC_MANIFEST_PAYLOAD.as_bytes());
    assert_eq!(MANIFEST_DOMAIN_V2, b"circula-backup-v2\n");
}

#[test]
fn cps013_5_2_parsed_spec_json_is_the_same_manifest_and_payload() {
    let parsed = parse_manifest_json(SPEC_MANIFEST_PAYLOAD.as_bytes()).unwrap();
    assert_eq!(parsed, spec_manifest());
    assert_eq!(
        canonical_manifest_v2_payload(&parsed).unwrap(),
        SPEC_MANIFEST_PAYLOAD.as_bytes()
    );
}

#[test]
fn cps013_5_2_hmac_v2_matches_spec_vector() {
    let key = manifest_key();
    assert_eq!(
        compute_manifest_mac(&spec_manifest(), &key).unwrap(),
        SPEC_MANIFEST_TAG
    );
    assert_eq!(
        verify_manifest_auth(&signed_spec_manifest(), Some(&key)),
        Ok(ManifestAuthStatus::Authenticated {
            version: ManifestHmacVersion::V2
        })
    );
}

#[test]
fn cps013_5_2_sign_manifest_v2_reproduces_spec_tag_from_unsigned_manifest() {
    let key = manifest_key();
    let mut m = spec_manifest();
    m.hmac_version = 0;
    m.hmac_sha256.clear();
    let tag = sign_manifest_v2(&mut m, &key).unwrap();
    assert_eq!(tag, SPEC_MANIFEST_TAG);
    assert_eq!(m.hmac_version, 2);
    assert_eq!(m.hmac_sha256, SPEC_MANIFEST_TAG);
    assert_eq!(
        verify_manifest_auth(&m, Some(&key)),
        Ok(ManifestAuthStatus::Authenticated {
            version: ManifestHmacVersion::V2
        })
    );
}

#[test]
fn cps013_5_2_tag_ignores_file_name_and_normalises_created_at() {
    let key = manifest_key();

    // `file` is cleared before MAC computation, so a renamed backup still verifies.
    let mut renamed = signed_spec_manifest();
    renamed.file = "circula-20261216T120000.000000000Z.db.enc".to_string();
    assert_eq!(
        canonical_manifest_v2_payload(&renamed).unwrap(),
        SPEC_MANIFEST_PAYLOAD.as_bytes()
    );
    assert_eq!(
        verify_manifest_auth(&renamed, Some(&key)),
        Ok(ManifestAuthStatus::Authenticated {
            version: ManifestHmacVersion::V2
        })
    );

    // `created_at` is normalised to UTC with no trailing fractional zeros (5.2 step 1),
    // so the same instant written another way yields the same payload and tag.
    for same_instant in ["2026-12-16T13:00:00+01:00", "2026-12-16T12:00:00.000Z"] {
        let mut m = signed_spec_manifest();
        m.created_at = same_instant.to_string();
        assert_eq!(
            canonical_manifest_v2_payload(&m).unwrap(),
            SPEC_MANIFEST_PAYLOAD.as_bytes(),
            "created_at {same_instant}"
        );
        assert_eq!(
            compute_manifest_mac(&m, &key).unwrap(),
            SPEC_MANIFEST_TAG,
            "created_at {same_instant}"
        );
    }

    // A different instant is a different message.
    let mut later = signed_spec_manifest();
    later.created_at = "2026-12-16T12:00:01Z".to_string();
    assert_eq!(
        verify_manifest_auth(&later, Some(&key)),
        Err(ManifestError::InvalidSignature)
    );
}

#[test]
fn cps013_5_2_wrong_or_missing_key_fails() {
    let m = signed_spec_manifest();

    let mut flipped = SPEC_MANIFEST_KEY.as_bytes().to_vec();
    flipped[31] ^= 0x01;
    let wrong_same_len = SecretBytes::new(&flipped);
    assert_eq!(
        verify_manifest_auth(&m, Some(&wrong_same_len)),
        Err(ManifestError::InvalidSignature)
    );
    assert_ne!(
        compute_manifest_mac(&spec_manifest(), &wrong_same_len).unwrap(),
        SPEC_MANIFEST_TAG
    );

    let shorter = SecretBytes::new(&SPEC_MANIFEST_KEY.as_bytes()[..31]);
    assert_eq!(
        verify_manifest_auth(&m, Some(&shorter)),
        Err(ManifestError::InvalidSignature)
    );

    let empty = SecretBytes::new(b"");
    assert_eq!(
        verify_manifest_auth(&m, Some(&empty)),
        Err(ManifestError::EmptyKey)
    );
    assert_eq!(
        compute_manifest_mac(&spec_manifest(), &empty),
        Err(ManifestError::EmptyKey)
    );

    // 5.2 step 4: with no key the caller learns the manifest is unauthenticated.
    assert_eq!(
        verify_manifest_auth(&m, None),
        Ok(ManifestAuthStatus::Unauthenticated)
    );
}

#[test]
fn cps013_5_2_missing_or_malformed_tag_is_refused_when_key_is_configured() {
    let key = manifest_key();

    let mut missing = signed_spec_manifest();
    missing.hmac_sha256.clear();
    assert_eq!(
        verify_manifest_auth(&missing, Some(&key)),
        Err(ManifestError::MissingSignature)
    );

    let mut flipped_nibble = signed_spec_manifest();
    flipped_nibble.hmac_sha256 = flip_first_hex_digit(SPEC_MANIFEST_TAG);
    assert_eq!(
        verify_manifest_auth(&flipped_nibble, Some(&key)),
        Err(ManifestError::InvalidSignature)
    );

    let mut truncated = signed_spec_manifest();
    truncated.hmac_sha256 = SPEC_MANIFEST_TAG[..62].to_string();
    assert!(verify_manifest_auth(&truncated, Some(&key)).is_err());

    let mut not_hex = signed_spec_manifest();
    not_hex.hmac_sha256 = "z".repeat(64);
    assert!(verify_manifest_auth(&not_hex, Some(&key)).is_err());
}

#[test]
fn cps013_5_2_flipping_any_authenticated_field_invalidates_the_tag() {
    let key = manifest_key();
    let mutations: Vec<Mutation<BackupManifest>> = vec![
        ("format", Box::new(|m| m.format = 2)),
        ("reason", Box::new(|m| m.reason = "manual".into())),
        ("app_version", Box::new(|m| m.app_version = "0.1.1".into())),
        ("schema_version", Box::new(|m| m.schema_version = 35)),
        ("bytes", Box::new(|m| m.bytes = 4097)),
        ("sha256", Box::new(|m| m.sha256 = "c".repeat(64))),
        (
            "integrity_check",
            Box::new(|m| m.integrity_check = "bad".into()),
        ),
        (
            "ledger status",
            Box::new(|m| m.ledger_verification.status = "failed".into()),
        ),
        (
            "ledger networks",
            Box::new(|m| m.ledger_verification.networks = 2),
        ),
        (
            "ledger failing_networks",
            Box::new(|m| m.ledger_verification.failing_networks = 1),
        ),
        (
            "ledger reason",
            Box::new(|m| m.ledger_verification.reason = "older schema".into()),
        ),
        (
            "ledger platform_audit",
            Box::new(|m| m.ledger_verification.platform_audit.clear()),
        ),
        (
            "coverage dropped",
            Box::new(|m| m.ledger_verification.historical_limit_coverage = None),
        ),
        (
            "coverage checked_debits",
            Box::new(|m| {
                m.ledger_verification
                    .historical_limit_coverage
                    .as_mut()
                    .unwrap()
                    .checked_debits = 3
            }),
        ),
        ("encrypted", Box::new(|m| m.encrypted = false)),
        ("cipher", Box::new(|m| m.cipher.clear())),
        ("plaintext_bytes", Box::new(|m| m.plaintext_bytes = 4001)),
        (
            "plaintext_sha256",
            Box::new(|m| m.plaintext_sha256 = "c".repeat(64)),
        ),
        ("backup_seq", Box::new(|m| m.backup_seq = 1)),
        ("plaintext", Box::new(|m| m.plaintext = true)),
        (
            "purpose",
            Box::new(|m| m.purpose = "synthetic-dev-test".into()),
        ),
    ];
    for (name, mutate) in mutations {
        let mut m = signed_spec_manifest();
        mutate(&mut m);
        assert_eq!(
            verify_manifest_auth(&m, Some(&key)),
            Err(ManifestError::InvalidSignature),
            "changing `{name}` must invalidate the manifest tag"
        );
        assert_ne!(
            compute_manifest_mac(&m, &key).unwrap(),
            SPEC_MANIFEST_TAG,
            "changing `{name}` must change the computed tag"
        );
    }
}

#[test]
fn cps013_5_2_domain_separation_blocks_v2_to_v1_downgrade() {
    // Spec 5.2 step 2: stripping `hmac_version` from a v2 manifest must not validate as v1.
    let key = manifest_key();
    let mut stripped = signed_spec_manifest();
    stripped.hmac_version = 0;
    assert_eq!(
        verify_manifest_auth(&stripped, Some(&key)),
        Err(ManifestError::InvalidSignature)
    );
}

#[test]
fn cps013_5_2_unsupported_hmac_versions_are_rejected() {
    // Spec 5.2 step 3.
    let key = manifest_key();
    for version in [1, 3, -1] {
        let mut m = signed_spec_manifest();
        m.hmac_version = version;
        assert_eq!(
            verify_manifest_auth(&m, Some(&key)),
            Err(ManifestError::UnsupportedHmacVersion(version))
        );
        assert_eq!(
            verify_manifest_auth(&m, None),
            Err(ManifestError::UnsupportedHmacVersion(version))
        );
    }
}

#[test]
fn cps013_5_1_derived_backup_seq_is_authenticated_when_present() {
    let key = manifest_key();
    let mut m = spec_manifest();
    m.backup_seq = 1;

    let expected_payload = format!(
        "{},\"backup_seq\":1}}",
        &SPEC_MANIFEST_PAYLOAD[..SPEC_MANIFEST_PAYLOAD.len() - 1]
    );
    assert_eq!(
        canonical_manifest_v2_payload(&m).unwrap(),
        expected_payload.as_bytes()
    );
    assert_eq!(
        compute_manifest_mac(&m, &key).unwrap(),
        DERIVED_MANIFEST_SEQ1_TAG
    );
    assert_ne!(DERIVED_MANIFEST_SEQ1_TAG, SPEC_MANIFEST_TAG);

    m.hmac_sha256 = DERIVED_MANIFEST_SEQ1_TAG.to_string();
    assert_eq!(
        verify_manifest_auth(&m, Some(&key)),
        Ok(ManifestAuthStatus::Authenticated {
            version: ManifestHmacVersion::V2
        })
    );

    // Dropping the sequence while keeping the seq-bound tag must fail.
    m.backup_seq = 0;
    assert_eq!(
        verify_manifest_auth(&m, Some(&key)),
        Err(ManifestError::InvalidSignature)
    );
}

// ---------------------------------------------------------------------------
// Section 4.1 anchor MAC. The spec publishes no worked vector, so this is
// DERIVED: the document layout is the section 4.1 v2 schema, anchoring the
// section 2.3 / derived chain head above. Canonical JSON and MAC come from Python.
// ---------------------------------------------------------------------------

const ANCHOR_KEY: &[u8] = b"test-anchor-signing-key-32-bytes";
/// Derived: `hex(SHA-256("circula-db-id:" || AUDIT_ID)[:8])` (Python).
const DERIVED_DB_ID: &str = "fc95543dc836a9f0";
/// Derived: compact JSON in Go field order with `mac` omitted (Python-built).
const DERIVED_ANCHOR_JSON: &str = r#"{"version":2,"created_at":"2026-12-16T12:00:00Z","db_id":"fc95543dc836a9f0","networks":[{"network_id":"01950000-0000-7000-8000-000000000010","slug":"worked-example","seq":2,"hash":"7fe5e12e62e8975539e7e6264d32cdacb0ee7cd74dccb16a6c91fabbbd909f59"}],"platform":{"seq":0,"hash":""}}"#;
/// Derived: lowercase hex `HMAC-SHA256(ANCHOR_KEY, DERIVED_ANCHOR_JSON)` (Python).
const DERIVED_ANCHOR_MAC: &str = "9ec57560ff96e5167174c76a2ac5c582ec2c37d042908b65f8409a858a8d75e8";

fn derived_anchor() -> AuditAnchor {
    AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-16T12:00:00Z".to_string(),
        db_id: DERIVED_DB_ID.to_string(),
        networks: vec![AnchorNetwork {
            network_id: AUDIT_NETWORK_ID.to_string(),
            slug: "worked-example".to_string(),
            seq: 2,
            hash: DERIVED_EVENT_2_HASH.to_string(),
        }],
        platform: Some(AnchorCheckpoint {
            seq: 0,
            hash: String::new(),
        }),
        mac: None,
    }
}

fn derived_signed_anchor() -> AuditAnchor {
    let mut a = derived_anchor();
    a.mac = Some(DERIVED_ANCHOR_MAC.to_string());
    a
}

#[test]
fn cps013_4_1_derived_db_id_matches_independent_python_value() {
    assert_eq!(anchor_db_id(AUDIT_ID), DERIVED_DB_ID);
    assert_eq!(anchor_db_id(AUDIT_ID).len(), 16);
    // The identity binds the first event ID: another ID gives another db_id.
    assert_ne!(anchor_db_id(chain_event_2().id.as_str()), DERIVED_DB_ID);
}

#[test]
fn cps013_4_1_derived_anchor_mac_matches_independent_python_value() {
    assert_eq!(
        compute_anchor_mac(&derived_anchor(), ANCHOR_KEY).unwrap(),
        DERIVED_ANCHOR_MAC
    );
    // A stale `mac` field never feeds the preimage (Go clears it first).
    let mut with_mac = derived_anchor();
    with_mac.mac = Some("f".repeat(64));
    assert_eq!(
        compute_anchor_mac(&with_mac, ANCHOR_KEY).unwrap(),
        DERIVED_ANCHOR_MAC
    );
    assert_eq!(
        verify_anchor(&derived_signed_anchor(), Some(ANCHOR_KEY)),
        Ok(AnchorAuthStatus::Verified)
    );
}

#[test]
fn cps013_4_1_derived_anchor_json_roundtrip_verifies() {
    let signed_json = format!(
        "{},\"mac\":\"{DERIVED_ANCHOR_MAC}\"}}",
        &DERIVED_ANCHOR_JSON[..DERIVED_ANCHOR_JSON.len() - 1]
    );
    let (anchor, status) = verify_anchor_json(signed_json.as_bytes(), Some(ANCHOR_KEY)).unwrap();
    assert_eq!(status, AnchorAuthStatus::Verified);
    assert_eq!(anchor, derived_signed_anchor());

    // Unsigned document and no key: structural checks only.
    let (_, status) = verify_anchor_json(DERIVED_ANCHOR_JSON.as_bytes(), None).unwrap();
    assert_eq!(status, AnchorAuthStatus::Unauthenticated);
}

#[test]
fn cps013_4_1_derived_anchor_negative_controls_fail() {
    // Wrong key (same length, one bit flipped), shorter key, and empty key.
    let mut flipped = ANCHOR_KEY.to_vec();
    flipped[0] ^= 0x01;
    assert_eq!(
        verify_anchor(&derived_signed_anchor(), Some(&flipped)),
        Err(AnchorError::MacMismatch)
    );
    assert_eq!(
        verify_anchor(&derived_signed_anchor(), Some(&ANCHOR_KEY[..31])),
        Err(AnchorError::MacMismatch)
    );
    assert_eq!(
        verify_anchor(&derived_signed_anchor(), Some(&[])),
        Err(AnchorError::EmptyKey)
    );
    assert_eq!(
        compute_anchor_mac(&derived_anchor(), &[]),
        Err(AnchorError::EmptyKey)
    );

    // Key configured but MAC absent; MAC present but key absent (3-state outcomes).
    assert_eq!(
        verify_anchor(&derived_anchor(), Some(ANCHOR_KEY)),
        Ok(AnchorAuthStatus::MissingMac)
    );
    assert_eq!(
        verify_anchor(&derived_signed_anchor(), None),
        Ok(AnchorAuthStatus::KeyMissingForMac)
    );

    // Flip one authenticated field at a time; the MAC must stop verifying.
    let mutations: Vec<Mutation<AuditAnchor>> = vec![
        (
            "created_at",
            Box::new(|a| a.created_at = "2026-12-16T12:00:01Z".into()),
        ),
        ("db_id", Box::new(|a| a.db_id = "fc95543dc836a9f1".into())),
        (
            "network_id",
            Box::new(|a| a.networks[0].network_id = "01950000-0000-7000-8000-000000000011".into()),
        ),
        ("slug", Box::new(|a| a.networks[0].slug = "other".into())),
        ("network seq", Box::new(|a| a.networks[0].seq = 3)),
        (
            "network hash nibble",
            Box::new(|a| a.networks[0].hash = flip_first_hex_digit(DERIVED_EVENT_2_HASH)),
        ),
        ("network dropped", Box::new(|a| a.networks.clear())),
        (
            "platform seq/hash",
            Box::new(|a| {
                a.platform = Some(AnchorCheckpoint {
                    seq: 1,
                    hash: SPEC_AUDIT_HASH.to_string(),
                })
            }),
        ),
    ];
    for (name, mutate) in mutations {
        let mut a = derived_signed_anchor();
        mutate(&mut a);
        assert_eq!(
            verify_anchor(&a, Some(ANCHOR_KEY)),
            Err(AnchorError::MacMismatch),
            "changing `{name}` must invalidate the anchor MAC"
        );
    }

    // Flipping one MAC nibble fails as well.
    let mut a = derived_signed_anchor();
    a.mac = Some(flip_first_hex_digit(DERIVED_ANCHOR_MAC));
    assert_eq!(
        verify_anchor(&a, Some(ANCHOR_KEY)),
        Err(AnchorError::MacMismatch)
    );
}
