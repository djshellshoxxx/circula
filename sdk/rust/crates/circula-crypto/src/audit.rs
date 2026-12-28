//! Hash-chained audit event hashing and verification (CPS-013).
//!
//! Wire format matches Go `internal/integrity/check.go` (`AuditHash` and `checkAudit`).

use crate::secret::ct_eq_slices;
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use core::fmt;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

/// Canonical audit event fields matching Go `domain.AuditEvent`.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct AuditEventRecord {
    /// Hash of the preceding event in the same scope (`""` for sequence 1).
    #[serde(default)]
    pub prev_hash: String,
    /// Unique event identifier.
    pub id: String,
    /// Network identifier (`""` for platform-level audit scope).
    #[serde(default)]
    pub network_id: String,
    /// Monotonic 1-based sequence number within the scope.
    pub seq: i64,
    /// Event timestamp as Unix epoch milliseconds (`OccurredAt.UnixMilli()`).
    pub occurred_at_ms: i64,
    /// Actor category (for example `"member"`, `"network_administrator"`, `"system"`).
    pub actor_type: String,
    /// Actor identifier.
    #[serde(default)]
    pub actor_id: String,
    /// Stable audit action verb (for example `"transaction.completed"`).
    pub action: String,
    /// Target entity type.
    #[serde(default)]
    pub target_type: String,
    /// Target entity identifier.
    #[serde(default)]
    pub target_id: String,
    /// Correlation request identifier.
    #[serde(default)]
    pub request_id: String,
    /// Non-reversible idempotency reference.
    #[serde(default)]
    pub idem_ref: String,
    /// Minimal JSON summary before the state change.
    #[serde(default)]
    pub summary_before: String,
    /// Minimal JSON summary after the state change.
    #[serde(default)]
    pub summary_after: String,
    /// Optional human/policy reason recorded on the event.
    #[serde(default)]
    pub reason: String,
    /// Member IDs concerned by the event (sorted lexicographically when hashed).
    #[serde(default)]
    pub subject_ids: Vec<String>,
    /// Persisted chain hash of this event (excluded from [`audit_hash`] input).
    #[serde(default)]
    pub hash: String,
}

/// Specific integrity violation found while verifying an audit chain.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub enum AuditFinding {
    /// Event sequence number did not equal `previous_seq + 1`.
    SequenceGap {
        /// Expected sequence number (`None` if `previous_seq == i64::MAX`).
        expected_seq: Option<i64>,
        /// Actual sequence number observed on the event.
        actual_seq: i64,
    },
    /// Event `prev_hash` did not match the previous event's `hash`.
    BrokenPrevHash {
        /// Sequence number of the event whose `prev_hash` broke the chain.
        seq: i64,
    },
    /// Recomputed `audit_hash(event)` did not match the stored `event.hash`.
    ContentHashMismatch {
        /// Sequence number of the event whose hash failed verification.
        seq: i64,
    },
    /// Events were present, but no `audit_heads` record was provided.
    MissingAuditHead {
        /// Final sequence number observed in the event stream.
        chain_end_seq: i64,
    },
    /// Recorded `audit_heads` entry had a non-positive sequence (`<= 0`).
    InvalidAuditHeadSeq {
        /// The invalid head sequence number.
        head_seq: i64,
    },
    /// Recorded `audit_heads` sequence or hash did not match the chain tail
    /// (detects tail truncation, rollback, or head tampering).
    HeadMismatch {
        /// Sequence number at the end of the verified chain (`0` if empty).
        chain_end_seq: i64,
        /// Sequence number recorded in the expected head.
        head_seq: i64,
    },
}

impl fmt::Display for AuditFinding {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::SequenceGap { actual_seq, .. } => {
                write!(f, "audit sequence gap before {actual_seq}")
            }
            Self::BrokenPrevHash { seq } => {
                write!(f, "audit event {seq} breaks the hash chain")
            }
            Self::ContentHashMismatch { seq } => {
                write!(f, "audit event {seq} content does not match its hash")
            }
            Self::MissingAuditHead { chain_end_seq } => {
                write!(f, "audit head record missing (chain ends at {chain_end_seq})")
            }
            Self::InvalidAuditHeadSeq { head_seq } => {
                write!(f, "recorded audit head has invalid sequence {head_seq}")
            }
            Self::HeadMismatch {
                chain_end_seq,
                head_seq,
            } => write!(
                f,
                "audit chain ends at event {chain_end_seq} but the recorded head is {head_seq}: events were removed or the head was altered"
            ),
        }
    }
}

/// Summary report returned by [`verify_audit_chain`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AuditChainReport {
    /// Total number of audit events verified.
    pub events_checked: u64,
    /// Last sequence number observed (`0` for an empty chain).
    pub last_seq: i64,
    /// Last event hash observed (`""` for an empty chain).
    pub last_hash: String,
    /// All integrity findings detected; empty iff the chain is valid.
    pub findings: Vec<AuditFinding>,
}

impl AuditChainReport {
    /// Returns `true` when verification produced zero findings.
    pub fn is_valid(&self) -> bool {
        self.findings.is_empty()
    }
}

/// Computes the canonical SHA-256 chain hash for an audit event.
///
/// Format: 16 fields joined by ASCII Unit Separator (`0x1f`) with `subject_ids`
/// sorted lexicographically by UTF-8 byte order (without mutating `event`) and
/// joined by `,`, encoded as lowercase hexadecimal.
pub fn audit_hash(event: &AuditEventRecord) -> String {
    const SEP: &[u8] = b"\x1f";
    let mut subjects: Vec<&str> = event.subject_ids.iter().map(String::as_str).collect();
    subjects.sort_unstable();

    let mut hasher = Sha256::new();
    hasher.update(event.prev_hash.as_bytes());
    hasher.update(SEP);
    hasher.update(event.id.as_bytes());
    hasher.update(SEP);
    hasher.update(event.network_id.as_bytes());
    hasher.update(SEP);
    hasher.update(event.seq.to_string().as_bytes());
    hasher.update(SEP);
    hasher.update(event.occurred_at_ms.to_string().as_bytes());
    hasher.update(SEP);
    hasher.update(event.actor_type.as_bytes());
    hasher.update(SEP);
    hasher.update(event.actor_id.as_bytes());
    hasher.update(SEP);
    hasher.update(event.action.as_bytes());
    hasher.update(SEP);
    hasher.update(event.target_type.as_bytes());
    hasher.update(SEP);
    hasher.update(event.target_id.as_bytes());
    hasher.update(SEP);
    hasher.update(event.request_id.as_bytes());
    hasher.update(SEP);
    hasher.update(event.idem_ref.as_bytes());
    hasher.update(SEP);
    hasher.update(event.summary_before.as_bytes());
    hasher.update(SEP);
    hasher.update(event.summary_after.as_bytes());
    hasher.update(SEP);
    hasher.update(event.reason.as_bytes());
    hasher.update(SEP);
    for (idx, subject) in subjects.iter().enumerate() {
        if idx > 0 {
            hasher.update(b",");
        }
        hasher.update(subject.as_bytes());
    }
    hex::encode(hasher.finalize())
}

/// Verification options for [`verify_audit_chain_with_options`].
///
/// Ordinary verification MUST use [`AuditVerifyOptions::default()`], which fails
/// closed when a non-empty chain lacks a matching `audit_heads` record (SA-09).
/// Setting [`Self::legacy_audit_without_head`] to `true` is intended ONLY for
/// pre-migration-0002 (schema v1) databases that lack the `audit_heads` table
/// (SA-13).
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct AuditVerifyOptions {
    /// Skip `audit_heads` comparison while still enforcing full per-event chain
    /// integrity (`SequenceGap`, `BrokenPrevHash`, `ContentHashMismatch`).
    ///
    /// Defaults to `false` (fail-closed). Set to `true` ONLY for
    /// pre-migration-0002 schema v1 databases lacking `audit_heads`.
    pub legacy_audit_without_head: bool,
}

/// Verifies an ordered audit event chain and its recorded `audit_heads` anchor.
///
/// Fails closed when a non-empty chain lacks a matching `audit_heads` record
/// (equivalent to [`verify_audit_chain_with_options`] with
/// [`AuditVerifyOptions::default()`]). All digest comparisons use constant-time
/// equality ([`crate::secret::ct_eq_slices`]).
pub fn verify_audit_chain(
    events: &[AuditEventRecord],
    expected_head: Option<(i64, &str)>,
) -> AuditChainReport {
    verify_audit_chain_with_options(events, expected_head, AuditVerifyOptions::default())
}

/// Verifies an ordered audit event chain with explicit [`AuditVerifyOptions`].
///
/// All digest comparisons use constant-time equality ([`crate::secret::ct_eq_slices`]).
/// When `options.legacy_audit_without_head` is `true`, all per-event chain
/// checks still execute and populate `events_checked`, `last_seq`, and
/// `last_hash`, while the `expected_head` check is skipped verbatim per Go
/// `internal/integrity/check.go` (`LegacyAuditWithoutHead`, SA-13).
pub fn verify_audit_chain_with_options(
    events: &[AuditEventRecord],
    expected_head: Option<(i64, &str)>,
    options: AuditVerifyOptions,
) -> AuditChainReport {
    let mut findings = Vec::new();
    let mut after: i64 = 0;
    let mut prev: &str = "";
    let mut events_checked: u64 = 0;

    for event in events {
        events_checked += 1;
        let expected_seq = after.checked_add(1);
        if expected_seq != Some(event.seq) {
            findings.push(AuditFinding::SequenceGap {
                expected_seq,
                actual_seq: event.seq,
            });
        } else if !ct_eq_slices(event.prev_hash.as_bytes(), prev.as_bytes()) {
            findings.push(AuditFinding::BrokenPrevHash { seq: event.seq });
        } else {
            let computed = audit_hash(event);
            if !ct_eq_slices(computed.as_bytes(), event.hash.as_bytes()) {
                findings.push(AuditFinding::ContentHashMismatch { seq: event.seq });
            }
        }
        after = event.seq;
        prev = &event.hash;
    }

    if !options.legacy_audit_without_head {
        match expected_head {
            None if events_checked > 0 => {
                findings.push(AuditFinding::MissingAuditHead {
                    chain_end_seq: after,
                });
            }
            None => {}
            Some((head_seq, _)) if head_seq <= 0 => {
                findings.push(AuditFinding::InvalidAuditHeadSeq { head_seq });
            }
            Some((head_seq, head_hash))
                if head_seq != after || !ct_eq_slices(head_hash.as_bytes(), prev.as_bytes()) =>
            {
                findings.push(AuditFinding::HeadMismatch {
                    chain_end_seq: after,
                    head_seq,
                });
            }
            Some(_) => {}
        }
    }

    AuditChainReport {
        events_checked,
        last_seq: after,
        last_hash: prev.to_string(),
        findings,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;
    use alloc::vec;

    fn go_legacy_fixture() -> AuditEventRecord {
        AuditEventRecord {
            prev_hash: "previous-hash".to_string(),
            id: "event-legacy".to_string(),
            network_id: "network-legacy".to_string(),
            seq: 17,
            occurred_at_ms: 1_700_000_000_123,
            actor_type: "network_administrator".to_string(),
            actor_id: "member-admin".to_string(),
            action: "transaction.completed".to_string(),
            target_type: "transaction".to_string(),
            target_id: "transaction-legacy".to_string(),
            request_id: "request-legacy".to_string(),
            idem_ref: "idem-legacy".to_string(),
            summary_before: r#"{"status":"proposed"}"#.to_string(),
            summary_after: r#"{"amount":2500,"status":"completed"}"#.to_string(),
            reason: "fixed audit fixture".to_string(),
            subject_ids: vec!["member-z".to_string(), "member-a".to_string()],
            hash: String::new(),
        }
    }

    fn build_valid_chain(len: usize) -> Vec<AuditEventRecord> {
        let mut out = Vec::with_capacity(len);
        let mut prev = String::new();
        for i in 1..=len {
            let mut ev = AuditEventRecord {
                prev_hash: prev.clone(),
                id: alloc::format!("ev-{i}"),
                network_id: "net-1".to_string(),
                seq: i as i64,
                occurred_at_ms: 1_700_000_000_000 + (i as i64) * 1_000,
                actor_type: "member".to_string(),
                actor_id: "m-1".to_string(),
                action: "transaction.completed".to_string(),
                target_type: "transaction".to_string(),
                target_id: alloc::format!("tx-{i}"),
                request_id: alloc::format!("req-{i}"),
                idem_ref: alloc::format!("idem-{i}"),
                summary_before: "{}".to_string(),
                summary_after: alloc::format!(r#"{{"n":{i}}}"#),
                reason: "ok".to_string(),
                subject_ids: vec!["m-b".to_string(), "m-a".to_string()],
                hash: String::new(),
            };
            let h = audit_hash(&ev);
            ev.hash = h.clone();
            prev = h;
            out.push(ev);
        }
        out
    }

    #[test]
    fn audit_hash_matches_go_pinned_vector_and_does_not_mutate_subjects() {
        let event = go_legacy_fixture();
        // Pinned verbatim from internal/service/audit_hash_compatibility_test.go
        const WANT: &str = "b38fd6df574433218ca26bb7d39853153800e7a748e0ba914aa64932c141a706";
        assert_eq!(audit_hash(&event), WANT);
        assert_eq!(
            event.subject_ids,
            vec!["member-z".to_string(), "member-a".to_string()],
            "audit_hash must not mutate subject_ids"
        );
    }

    #[test]
    fn audit_hash_sorts_subject_ids_by_lexicographic_byte_order() {
        let mut e1 = go_legacy_fixture();
        e1.subject_ids = vec!["b".to_string(), "a".to_string(), "B".to_string()];

        let mut e2 = go_legacy_fixture();
        e2.subject_ids = vec!["B".to_string(), "a".to_string(), "b".to_string()];

        assert_eq!(audit_hash(&e1), audit_hash(&e2));
    }

    #[test]
    fn audit_hash_ignores_persisted_hash_field() {
        let mut e1 = go_legacy_fixture();
        e1.hash = String::new();
        let mut e2 = go_legacy_fixture();
        e2.hash = "deadbeef".to_string();
        assert_eq!(audit_hash(&e1), audit_hash(&e2));
    }

    #[test]
    fn verify_audit_chain_accepts_empty_scope_without_head() {
        let rep = verify_audit_chain(&[], None);
        assert!(rep.is_valid());
        assert_eq!(rep.events_checked, 0);
        assert_eq!(rep.last_seq, 0);
        assert_eq!(rep.last_hash, "");
    }

    #[test]
    fn verify_audit_chain_accepts_valid_chain_with_matching_head() {
        let chain = build_valid_chain(4);
        let tail = chain.last().unwrap();
        let rep = verify_audit_chain(&chain, Some((tail.seq, &tail.hash)));
        assert!(rep.is_valid(), "unexpected findings: {:?}", rep.findings);
        assert_eq!(rep.events_checked, 4);
        assert_eq!(rep.last_seq, 4);
        assert_eq!(rep.last_hash, tail.hash);
    }

    #[test]
    fn verify_audit_chain_detects_sequence_gap() {
        let mut chain = build_valid_chain(2);
        // Re-seq event 2 to seq 3 with consistent prev_hash and hash so ONLY SequenceGap triggers
        chain[1].seq = 3;
        chain[1].hash = audit_hash(&chain[1]);
        let tail = chain.last().unwrap();

        let rep = verify_audit_chain(&chain, Some((tail.seq, &tail.hash)));
        assert!(!rep.is_valid());
        assert_eq!(
            rep.findings,
            vec![AuditFinding::SequenceGap {
                expected_seq: Some(2),
                actual_seq: 3,
            }]
        );
    }

    #[test]
    fn verify_audit_chain_detects_broken_prev_hash() {
        let mut chain = build_valid_chain(3);
        chain[2].prev_hash = "0".repeat(64);
        chain[2].hash = audit_hash(&chain[2]);
        let tail = chain.last().unwrap();

        let rep = verify_audit_chain(&chain, Some((tail.seq, &tail.hash)));
        assert!(!rep.is_valid());
        assert_eq!(rep.findings, vec![AuditFinding::BrokenPrevHash { seq: 3 }]);
    }

    #[test]
    fn verify_audit_chain_detects_single_byte_content_tamper() {
        let mut chain = build_valid_chain(3);
        chain[1].reason = "ok!".to_string(); // 1-byte mutation
        let tail = chain.last().unwrap();

        let rep = verify_audit_chain(&chain, Some((tail.seq, &tail.hash)));
        assert!(!rep.is_valid());
        assert_eq!(
            rep.findings,
            vec![AuditFinding::ContentHashMismatch { seq: 2 }]
        );
    }

    #[test]
    fn verify_audit_chain_detects_missing_and_invalid_head() {
        let chain = build_valid_chain(2);
        let rep_missing = verify_audit_chain(&chain, None);
        assert_eq!(
            rep_missing.findings,
            vec![AuditFinding::MissingAuditHead { chain_end_seq: 2 }]
        );

        let rep_zero = verify_audit_chain(&[], Some((0, "")));
        assert_eq!(
            rep_zero.findings,
            vec![AuditFinding::InvalidAuditHeadSeq { head_seq: 0 }]
        );

        let rep_neg = verify_audit_chain(&chain, Some((-1, "abc")));
        assert_eq!(
            rep_neg.findings,
            vec![AuditFinding::InvalidAuditHeadSeq { head_seq: -1 }]
        );
    }

    #[test]
    fn verify_audit_chain_detects_tail_truncation_rollback_and_altered_head() {
        let full = build_valid_chain(4);
        let head = full.last().unwrap();

        // Tail truncation: drop newest event, keep recorded head at seq 4
        let truncated = &full[..3];
        let rep_trunc = verify_audit_chain(truncated, Some((head.seq, &head.hash)));
        assert_eq!(
            rep_trunc.findings,
            vec![AuditFinding::HeadMismatch {
                chain_end_seq: 3,
                head_seq: 4,
            }]
        );

        // Complete wipe against non-empty head
        let rep_empty = verify_audit_chain(&[], Some((head.seq, &head.hash)));
        assert_eq!(
            rep_empty.findings,
            vec![AuditFinding::HeadMismatch {
                chain_end_seq: 0,
                head_seq: 4,
            }]
        );

        // Same sequence, altered head hash
        let mut bad_hash = head.hash.clone();
        bad_hash.replace_range(0..1, if bad_hash.starts_with('0') { "1" } else { "0" });
        let rep_bad_hash = verify_audit_chain(&full, Some((head.seq, &bad_hash)));
        assert_eq!(
            rep_bad_hash.findings,
            vec![AuditFinding::HeadMismatch {
                chain_end_seq: 4,
                head_seq: 4,
            }]
        );

        // Stale / rolled-back head pointing behind actual chain
        let rep_stale = verify_audit_chain(&full, Some((2, &full[1].hash)));
        assert_eq!(
            rep_stale.findings,
            vec![AuditFinding::HeadMismatch {
                chain_end_seq: 4,
                head_seq: 2,
            }]
        );
    }

    #[test]
    fn verify_audit_chain_handles_seq_max_without_overflow() {
        let mut e1 = AuditEventRecord {
            id: "ev-max".to_string(),
            seq: i64::MAX,
            ..Default::default()
        };
        e1.hash = audit_hash(&e1);
        let mut e2 = AuditEventRecord {
            prev_hash: e1.hash.clone(),
            id: "ev-after-max".to_string(),
            seq: 1,
            ..Default::default()
        };
        e2.hash = audit_hash(&e2);

        let rep = verify_audit_chain(&[e1, e2.clone()], Some((e2.seq, &e2.hash)));
        assert!(!rep.is_valid());
        assert!(rep.findings.contains(&AuditFinding::SequenceGap {
            expected_seq: None,
            actual_seq: 1,
        }));
    }

    #[test]
    fn verify_audit_chain_enforces_go_cps013_per_event_precedence_and_display() {
        let chain = build_valid_chain(3);
        let tail = chain.last().unwrap();

        // Deleting event 2 causes both a sequence gap AND broken prev_hash on event 3;
        // matching Go internal/integrity/check.go switch & CPS-013 §3.2, only SequenceGap fires.
        let missing_middle = vec![chain[0].clone(), chain[2].clone()];
        let rep = verify_audit_chain(&missing_middle, Some((tail.seq, &tail.hash)));
        assert!(!rep.is_valid());
        assert_eq!(
            rep.findings,
            vec![AuditFinding::SequenceGap {
                expected_seq: Some(2),
                actual_seq: 3,
            }]
        );
        assert_eq!(rep.findings[0].to_string(), "audit sequence gap before 3");

        // Contiguous seq with BOTH broken prev_hash AND tampered content reports only BrokenPrevHash.
        let mut broken_and_tampered = build_valid_chain(2);
        broken_and_tampered[1].prev_hash = "0".repeat(64);
        broken_and_tampered[1].reason = "tampered".to_string();
        let rep2 = verify_audit_chain(
            &broken_and_tampered,
            Some((broken_and_tampered[1].seq, &broken_and_tampered[1].hash)),
        );
        assert_eq!(rep2.findings, vec![AuditFinding::BrokenPrevHash { seq: 2 }]);
        assert_eq!(
            rep2.findings[0].to_string(),
            "audit event 2 breaks the hash chain"
        );
    }

    #[test]
    fn audit_hash_handles_platform_scope_empty_subjects_and_negative_timestamp() {
        let mut ev = AuditEventRecord {
            id: "plat-1".to_string(),
            network_id: String::new(),
            seq: 1,
            occurred_at_ms: -1_000,
            actor_type: "platform_operator".to_string(),
            actor_id: "op-1".to_string(),
            action: "network.created".to_string(),
            ..Default::default()
        };
        let digest = audit_hash(&ev);
        assert_eq!(digest.len(), 64);
        ev.hash = digest.clone();
        let rep = verify_audit_chain(&[ev], Some((1, &digest)));
        assert!(rep.is_valid());
    }

    #[test]
    fn sa13_default_options_fail_closed_when_head_missing() {
        let opts = AuditVerifyOptions::default();
        assert!(!opts.legacy_audit_without_head);

        let chain = build_valid_chain(3);
        let rep = verify_audit_chain_with_options(&chain, None, opts);
        assert!(!rep.is_valid());
        assert_eq!(rep.events_checked, 3);
        assert_eq!(rep.last_seq, 3);
        assert_eq!(rep.last_hash, chain[2].hash);
        assert_eq!(
            rep.findings,
            vec![AuditFinding::MissingAuditHead { chain_end_seq: 3 }]
        );
    }

    #[test]
    fn sa13_legacy_mode_accepts_valid_nonempty_and_empty_chains_without_head() {
        let legacy = AuditVerifyOptions {
            legacy_audit_without_head: true,
        };

        let chain = build_valid_chain(4);
        let rep = verify_audit_chain_with_options(&chain, None, legacy);
        assert!(rep.is_valid(), "unexpected findings: {:?}", rep.findings);
        assert_eq!(rep.events_checked, 4);
        assert_eq!(rep.last_seq, 4);
        assert_eq!(rep.last_hash, chain[3].hash);

        let empty_rep = verify_audit_chain_with_options(&[], None, legacy);
        assert!(empty_rep.is_valid());
        assert_eq!(empty_rep.events_checked, 0);
        assert_eq!(empty_rep.last_seq, 0);
        assert_eq!(empty_rep.last_hash, "");
    }

    #[test]
    fn sa13_legacy_mode_still_catches_chain_tampering_without_missing_head() {
        let legacy = AuditVerifyOptions {
            legacy_audit_without_head: true,
        };

        // SequenceGap
        let mut gap = build_valid_chain(2);
        gap[1].seq = 3;
        gap[1].hash = audit_hash(&gap[1]);
        let rep_gap = verify_audit_chain_with_options(&gap, None, legacy);
        assert_eq!(
            rep_gap.findings,
            vec![AuditFinding::SequenceGap {
                expected_seq: Some(2),
                actual_seq: 3,
            }]
        );

        // BrokenPrevHash
        let mut broken = build_valid_chain(3);
        broken[2].prev_hash = "0".repeat(64);
        broken[2].hash = audit_hash(&broken[2]);
        let rep_broken = verify_audit_chain_with_options(&broken, None, legacy);
        assert_eq!(
            rep_broken.findings,
            vec![AuditFinding::BrokenPrevHash { seq: 3 }]
        );

        // ContentHashMismatch
        let mut tampered = build_valid_chain(3);
        tampered[1].reason = "tampered".to_string();
        let rep_tampered = verify_audit_chain_with_options(&tampered, None, legacy);
        assert_eq!(
            rep_tampered.findings,
            vec![AuditFinding::ContentHashMismatch { seq: 2 }]
        );
    }

    #[test]
    fn sa13_legacy_mode_skips_head_check_even_when_expected_head_supplied() {
        let legacy = AuditVerifyOptions {
            legacy_audit_without_head: true,
        };
        let chain = build_valid_chain(3);

        // Mismatched head sequence and hash are skipped verbatim per Go check.go:124-126.
        let rep_mismatch = verify_audit_chain_with_options(&chain, Some((99, "deadbeef")), legacy);
        assert!(rep_mismatch.is_valid());
        assert_eq!(rep_mismatch.events_checked, 3);
        assert_eq!(rep_mismatch.last_seq, 3);
        assert_eq!(rep_mismatch.last_hash, chain[2].hash);

        // Non-positive head sequence is also skipped in legacy mode.
        let rep_nonpos = verify_audit_chain_with_options(&chain, Some((0, "")), legacy);
        assert!(rep_nonpos.is_valid());
    }
}
