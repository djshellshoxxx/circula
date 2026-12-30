//! External audit-chain anchor (CPS-013, RB-010) verification and HMAC-SHA256
//! computation.
//!
//! Wire formats match Go `cmd/circula/auditanchor.go` (`auditAnchor`,
//! `anchorNetwork`, `anchorCheckpoint`, `anchorMAC`, `anchorDBID`,
//! `verifyAnchor`).

use crate::audit::{
    verify_audit_chain_with_options, AuditEventRecord, AuditFinding, AuditVerifyOptions,
};
use crate::go_json::to_go_json_vec;
use crate::secret::{ct_decode_hex_lower_slice, ct_eq_slices};
use alloc::collections::{BTreeMap, BTreeSet};
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use core::fmt;
use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use zeroize::Zeroizing;

type HmacSha256 = Hmac<Sha256>;

/// Legacy network-only audit anchor version (verify-only).
pub const ANCHOR_VERSION_V1: u32 = 1;

/// Current audit anchor version covering both platform and network scopes.
pub const ANCHOR_VERSION_V2: u32 = 2;

/// Domain prefix used by [`anchor_db_id`] matching Go `anchorDBID`.
const DB_ID_PREFIX: &[u8] = b"circula-db-id:";

/// Last audit event in one covered scope.
///
/// An empty scope is represented explicitly with `seq == 0` and an empty `hash`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct AnchorCheckpoint {
    /// Monotonic event sequence number (`0` for an explicitly empty scope).
    pub seq: i64,
    /// Hex-encoded 32-byte SHA-256 event hash (empty iff `seq == 0`).
    pub hash: String,
}

/// One network's audit-chain head recorded at anchor time.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct AnchorNetwork {
    /// Non-empty network identifier.
    pub network_id: String,
    /// Human-readable network slug at anchor time.
    pub slug: String,
    /// Monotonic event sequence number (`0` allowed only in v2).
    pub seq: i64,
    /// Hex-encoded 32-byte SHA-256 event hash (empty iff `seq == 0`).
    pub hash: String,
}

/// Off-host audit-chain checkpoint matching Go `cmd/circula/auditanchor.go`
/// `auditAnchor`.
///
/// Field declaration order matches Go's struct layout verbatim so canonical
/// JSON serialization produces byte-identical HMAC-SHA256 preimages.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct AuditAnchor {
    /// Anchor schema version ([`ANCHOR_VERSION_V1`] or [`ANCHOR_VERSION_V2`]).
    pub version: u32,
    /// RFC3339 UTC timestamp string recorded when the anchor was written.
    pub created_at: String,
    /// Database identity computed by [`anchor_db_id`], or empty for an empty v2 database.
    pub db_id: String,
    /// Network chain heads covered by this anchor.
    pub networks: Vec<AnchorNetwork>,
    /// Platform audit scope checkpoint (forbidden in v1, required in v2).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub platform: Option<AnchorCheckpoint>,
    /// Lowercase hex HMAC-SHA256 over the JSON with `mac` omitted.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub mac: Option<String>,
}

/// Authentication outcome returned by [`verify_anchor`] and [`verify_anchor_json`].
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub enum AnchorAuthStatus {
    /// A key was supplied and the anchor's HMAC-SHA256 verified in constant time.
    Verified,
    /// Neither a key nor a MAC was present; structural checks passed.
    Unauthenticated,
    /// A key was supplied, but the anchor carried no MAC.
    MissingMac,
    /// The anchor carried a MAC, but no key was supplied to verify it.
    KeyMissingForMac,
}

/// Errors returned while parsing, authenticating, or validating an [`AuditAnchor`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum AnchorError {
    /// Anchor JSON could not be deserialized or serialized, or had trailing bytes.
    InvalidJson(String),
    /// Anchor `version` is neither [`ANCHOR_VERSION_V1`] nor [`ANCHOR_VERSION_V2`].
    UnsupportedVersion(u32),
    /// Version 1 anchor unexpectedly contained a `platform` checkpoint.
    V1HasPlatform,
    /// Version 2 anchor omitted its required `platform` checkpoint.
    V2MissingPlatform,
    /// Platform checkpoint failed sequence/hash validation.
    InvalidPlatformCheckpoint,
    /// A network checkpoint had an empty `network_id`, invalid seq/hash, or `seq == 0` in v1.
    InvalidNetworkCheckpoint,
    /// Two network entries shared the same `network_id`.
    DuplicateNetwork(String),
    /// Version 2 anchor had at least one non-empty scope but an empty `db_id`.
    V2MissingDbId,
    /// Caller supplied an empty HMAC key slice.
    EmptyKey,
    /// Anchor HMAC-SHA256 tag did not match the expected lowercase hex digest.
    MacMismatch,
}

impl fmt::Display for AnchorError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidJson(msg) => write!(f, "invalid audit anchor JSON: {msg}"),
            Self::UnsupportedVersion(v) => write!(f, "unsupported anchor version {v}"),
            Self::V1HasPlatform => f.write_str(
                "version 1 anchors cover networks only; a platform checkpoint requires version 2",
            ),
            Self::V2MissingPlatform => {
                f.write_str("version 2 anchor is missing its platform checkpoint")
            }
            Self::InvalidPlatformCheckpoint => f.write_str(
                "platform checkpoint must contain a positive sequence and hash, or an explicit empty scope",
            ),
            Self::InvalidNetworkCheckpoint => {
                f.write_str("anchor contains an invalid network checkpoint")
            }
            Self::DuplicateNetwork(id) => {
                write!(f, "anchor contains a repeated network checkpoint: {id}")
            }
            Self::V2MissingDbId => {
                f.write_str("nonempty version 2 checkpoints require a database identity")
            }
            Self::EmptyKey => f.write_str("audit anchor HMAC key must not be empty"),
            Self::MacMismatch => f.write_str(
                "anchor MAC does not verify: the file was altered or the key differs",
            ),
        }
    }
}

impl core::error::Error for AnchorError {}

/// Computes the 16-character lowercase hex database identifier from the first
/// audit event's ID: `hex(SHA-256("circula-db-id:" + first_audit_event_id)[:8])`.
///
/// An empty database with no audit events uses `""` for [`AuditAnchor::db_id`];
/// only call this function when a first audit event row exists.
pub fn anchor_db_id(first_audit_event_id: &str) -> String {
    let mut hasher = Sha256::new();
    hasher.update(DB_ID_PREFIX);
    hasher.update(first_audit_event_id.as_bytes());
    let digest = hasher.finalize();
    hex::encode(&digest[..8])
}

/// Computes the database identity from all live audit events across all scopes,
/// matching Go `SELECT id FROM audit_events ORDER BY occurred_at, network_id, seq LIMIT 1`.
///
/// Returns `""` if `events` is empty; otherwise returns [`anchor_db_id`] of the
/// minimum event ordered by `(occurred_at_ms, network_id, seq)`.
pub fn anchor_db_id_from_events<'a>(
    events: impl IntoIterator<Item = &'a AuditEventRecord>,
) -> String {
    match events
        .into_iter()
        .min_by_key(|ev| (ev.occurred_at_ms, ev.network_id.as_str(), ev.seq))
    {
        Some(first) => anchor_db_id(&first.id),
        None => String::new(),
    }
}

/// Validates a `(seq, hash)` pair matching Go `validAnchorCheckpoint`.
fn valid_checkpoint_fields(seq: i64, hash: &str) -> bool {
    if seq == 0 {
        return hash.is_empty();
    }
    if seq < 0 || hash.len() != 64 {
        return false;
    }
    hash.bytes().all(|b| b.is_ascii_hexdigit())
}

fn compute_anchor_mac_raw(
    anchor: &AuditAnchor,
    key: &[u8],
) -> Result<Zeroizing<[u8; 32]>, AnchorError> {
    if key.is_empty() {
        return Err(AnchorError::EmptyKey);
    }
    let mut payload = anchor.clone();
    payload.mac = None;
    let canonical =
        to_go_json_vec(&payload).map_err(|e| AnchorError::InvalidJson(e.to_string()))?;
    let mut mac = HmacSha256::new_from_slice(key).map_err(|_| AnchorError::EmptyKey)?;
    mac.update(&canonical);
    Ok(Zeroizing::new(<[u8; 32]>::from(
        mac.finalize().into_bytes(),
    )))
}

/// Computes the lowercase hex HMAC-SHA256 for `anchor` with `mac` cleared,
/// matching Go `anchorMAC`.
pub fn compute_anchor_mac(anchor: &AuditAnchor, key: &[u8]) -> Result<String, AnchorError> {
    let tag_buf = compute_anchor_mac_raw(anchor, key)?;
    Ok(hex::encode(tag_buf.as_slice()))
}

/// Validates structural invariants and, when `key` is `Some`, verifies the
/// anchor's HMAC-SHA256 in constant time against the exact lowercase hex digest.
///
/// Passing `Some(&[])` is rejected with [`AnchorError::EmptyKey`] rather than
/// silently downgrading to unauthenticated verification.
pub fn verify_anchor(
    anchor: &AuditAnchor,
    key: Option<&[u8]>,
) -> Result<AnchorAuthStatus, AnchorError> {
    if anchor.version != ANCHOR_VERSION_V1 && anchor.version != ANCHOR_VERSION_V2 {
        return Err(AnchorError::UnsupportedVersion(anchor.version));
    }
    if anchor.version == ANCHOR_VERSION_V1 && anchor.platform.is_some() {
        return Err(AnchorError::V1HasPlatform);
    }
    if anchor.version == ANCHOR_VERSION_V2 && anchor.platform.is_none() {
        return Err(AnchorError::V2MissingPlatform);
    }
    if let Some(platform) = &anchor.platform {
        if !valid_checkpoint_fields(platform.seq, &platform.hash) {
            return Err(AnchorError::InvalidPlatformCheckpoint);
        }
    }
    let mut seen: BTreeSet<&str> = BTreeSet::new();
    let mut nonempty = anchor.platform.as_ref().is_some_and(|p| p.seq > 0);
    for network in &anchor.networks {
        if network.network_id.is_empty() {
            return Err(AnchorError::InvalidNetworkCheckpoint);
        }
        if !seen.insert(network.network_id.as_str()) {
            return Err(AnchorError::DuplicateNetwork(network.network_id.clone()));
        }
        if !valid_checkpoint_fields(network.seq, &network.hash)
            || (anchor.version == ANCHOR_VERSION_V1 && network.seq == 0)
        {
            return Err(AnchorError::InvalidNetworkCheckpoint);
        }
        nonempty = nonempty || network.seq > 0;
    }
    if anchor.version == ANCHOR_VERSION_V2 && anchor.db_id.is_empty() && nonempty {
        return Err(AnchorError::V2MissingDbId);
    }

    let mac_opt = anchor.mac.as_deref().filter(|m| !m.is_empty());
    match (key, mac_opt) {
        (Some([]), _) => Err(AnchorError::EmptyKey),
        (Some(_), None) => Ok(AnchorAuthStatus::MissingMac),
        (Some(k), Some(got)) => {
            let mut got_raw = [0u8; 32];
            if got.len() != 64 || !ct_decode_hex_lower_slice(got.as_bytes(), &mut got_raw) {
                return Err(AnchorError::MacMismatch);
            }
            let want_raw = compute_anchor_mac_raw(anchor, k)?;
            if ct_eq_slices(want_raw.as_slice(), &got_raw) {
                Ok(AnchorAuthStatus::Verified)
            } else {
                Err(AnchorError::MacMismatch)
            }
        }
        (None, Some(_)) => Ok(AnchorAuthStatus::KeyMissingForMac),
        (None, None) => Ok(AnchorAuthStatus::Unauthenticated),
    }
}

/// Parses an anchor JSON document (rejecting unknown fields and trailing data)
/// and runs [`verify_anchor`] on it.
pub fn verify_anchor_json(
    json_bytes: &[u8],
    key: Option<&[u8]>,
) -> Result<(AuditAnchor, AnchorAuthStatus), AnchorError> {
    let mut de = serde_json::Deserializer::from_slice(json_bytes);
    let anchor =
        AuditAnchor::deserialize(&mut de).map_err(|e| AnchorError::InvalidJson(e.to_string()))?;
    de.end()
        .map_err(|e| AnchorError::InvalidJson(e.to_string()))?;
    let status = verify_anchor(&anchor, key)?;
    Ok((anchor, status))
}

/// Specific discrepancy detected while cross-checking an [`AuditAnchor`] against
/// live audit event chains (CPS-013 §4.1).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub enum AnchorChainFinding {
    /// Live database identity differs from the anchored `db_id`.
    DbIdMismatch {
        /// Database identity recorded in the anchor.
        anchored: String,
        /// Live database identity supplied by the caller.
        live: String,
    },
    /// Anchored event sequence is absent from the live chain (truncation or deleted scope).
    ScopeEventMissing {
        /// Audit scope (`""` for platform scope, or network ID).
        scope: String,
        /// Anchored sequence number expected in the live chain.
        anchored_seq: i64,
        /// Highest sequence observed in the live chain for `scope` (`0` if empty).
        live_max_seq: i64,
    },
    /// Live event at the anchored sequence has a different hash (history rewrite).
    ScopeHashMismatch {
        /// Audit scope (`""` for platform scope, or network ID).
        scope: String,
        /// Anchored sequence number whose hash differed.
        seq: i64,
    },
    /// Live audit chain for `scope` failed per-event integrity verification.
    ScopeChainInvalid {
        /// Audit scope (`""` for platform scope, or network ID).
        scope: String,
        /// Per-event audit chain findings returned by [`verify_audit_chain_with_options`].
        findings: Vec<AuditFinding>,
    },
    /// An event in the supplied slice belonged to a different `network_id` scope.
    MixedScopeEvent {
        /// Expected audit scope (`""` for platform, or network ID).
        expected_scope: String,
        /// Actual `network_id` found on the event.
        actual_scope: String,
        /// Sequence number of the misplaced event.
        seq: i64,
    },
}

impl fmt::Display for AnchorChainFinding {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::DbIdMismatch { anchored, live } => write!(
                f,
                "database id {live:?} differs from the anchor's {anchored:?}: different database, or the first audit event was rewritten"
            ),
            Self::ScopeEventMissing {
                scope,
                anchored_seq,
                live_max_seq,
            } => write!(
                f,
                "scope {scope:?}: event {anchored_seq} is missing (live chain ends at {live_max_seq}): tail truncated or scope removed"
            ),
            Self::ScopeHashMismatch { scope, seq } => write!(
                f,
                "scope {scope:?}: event {seq} hash differs from the anchor: history was rewritten"
            ),
            Self::ScopeChainInvalid { scope, findings } => write!(
                f,
                "scope {scope:?}: live audit chain has {} integrity finding(s)",
                findings.len()
            ),
            Self::MixedScopeEvent {
                expected_scope,
                actual_scope,
                seq,
            } => write!(
                f,
                "scope {expected_scope:?}: event {seq} belongs to unexpected scope {actual_scope:?}"
            ),
        }
    }
}

/// Cross-artifact verification report returned by [`verify_anchor_against_chains`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AnchorChainReport {
    /// `true` iff zero [`AnchorChainFinding`] discrepancies were detected.
    pub ok: bool,
    /// Number of non-empty anchored scopes (`seq > 0`) verified against live chains.
    pub scopes_checked: usize,
    /// All discrepancies found across database identity and covered scopes.
    pub findings: Vec<AnchorChainFinding>,
}

fn verify_scope_against_anchor(
    scope: &str,
    anchored_seq: i64,
    anchored_hash: &str,
    events: &[AuditEventRecord],
    findings: &mut Vec<AnchorChainFinding>,
) {
    for ev in events {
        if ev.network_id != scope {
            findings.push(AnchorChainFinding::MixedScopeEvent {
                expected_scope: scope.to_string(),
                actual_scope: ev.network_id.clone(),
                seq: ev.seq,
            });
        }
    }

    let chain_rep = verify_audit_chain_with_options(
        events,
        None,
        AuditVerifyOptions {
            legacy_audit_without_head: true,
        },
    );
    if !chain_rep.is_valid() {
        findings.push(AnchorChainFinding::ScopeChainInvalid {
            scope: scope.to_string(),
            findings: chain_rep.findings,
        });
    }

    match events
        .iter()
        .find(|ev| ev.network_id == scope && ev.seq == anchored_seq)
    {
        Some(ev) => {
            if !ct_eq_slices(ev.hash.as_bytes(), anchored_hash.as_bytes()) {
                findings.push(AnchorChainFinding::ScopeHashMismatch {
                    scope: scope.to_string(),
                    seq: anchored_seq,
                });
            }
        }
        None => {
            let live_max_seq = events
                .iter()
                .filter(|ev| ev.network_id == scope)
                .map(|ev| ev.seq)
                .max()
                .unwrap_or(0);
            findings.push(AnchorChainFinding::ScopeEventMissing {
                scope: scope.to_string(),
                anchored_seq,
                live_max_seq,
            });
        }
    }
}

/// Cross-checks a structurally valid [`AuditAnchor`] against live audit chains
/// (CPS-013 §4.1, matching Go `cmd/circula/auditanchor.go` `verifyAnchor`).
///
/// # Security Requirement
///
/// This function validates anchor structure via `verify_anchor(anchor, None)`
/// and is intentionally decoupled from MAC policy: callers holding an
/// `audit-anchor` HMAC key MUST authenticate `anchor` FIRST with
/// [`verify_anchor`] or [`verify_anchor_json`] and require
/// [`AnchorAuthStatus::Verified`] before trusting `anchor` here.
///
/// # Semantics
///
/// - Enforces Go's `db_id` binding rule (`anchor.db_id != live_db_id` fails
///   whenever `anchor.version == ANCHOR_VERSION_V1` or `!anchor.db_id.is_empty()`).
///   An empty v2 anchor (`db_id == ""`, all scopes `seq == 0`) permits
///   legitimate post-anchor initial writes.
/// - For every anchored network scope (`net.seq > 0`) and platform scope
///   (`platform.seq > 0`): verifies scope homogeneity, per-event chain integrity
///   (via [`verify_audit_chain_with_options`] with `legacy_audit_without_head: true`),
///   presence of `anchored_seq`, and constant-time hash equality at
///   `anchored_seq`. Post-anchor growth (`live_max_seq >= anchored_seq`) passes.
pub fn verify_anchor_against_chains(
    anchor: &AuditAnchor,
    live_db_id: &str,
    platform_events: &[AuditEventRecord],
    network_events: &BTreeMap<&str, &[AuditEventRecord]>,
) -> Result<AnchorChainReport, AnchorError> {
    let _ = verify_anchor(anchor, None)?;

    let mut findings = Vec::new();
    if !ct_eq_slices(anchor.db_id.as_bytes(), live_db_id.as_bytes())
        && (anchor.version == ANCHOR_VERSION_V1 || !anchor.db_id.is_empty())
    {
        findings.push(AnchorChainFinding::DbIdMismatch {
            anchored: anchor.db_id.clone(),
            live: live_db_id.to_string(),
        });
    }

    let mut scopes_checked: usize = 0;
    for net in &anchor.networks {
        if net.seq == 0 {
            continue;
        }
        scopes_checked += 1;
        let events = network_events
            .get(net.network_id.as_str())
            .copied()
            .unwrap_or(&[]);
        verify_scope_against_anchor(&net.network_id, net.seq, &net.hash, events, &mut findings);
    }

    if let Some(platform) = &anchor.platform {
        if platform.seq > 0 {
            scopes_checked += 1;
            verify_scope_against_anchor(
                "",
                platform.seq,
                &platform.hash,
                platform_events,
                &mut findings,
            );
        }
    }

    Ok(AnchorChainReport {
        ok: findings.is_empty(),
        scopes_checked,
        findings,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::format;
    use alloc::vec;

    const NET_HASH: &str = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
    const PLAT_HASH: &str = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    const TEST_KEY: &[u8] = b"audit-anchor-parity-test-key-v2";

    fn sample_v2() -> AuditAnchor {
        AuditAnchor {
            version: ANCHOR_VERSION_V2,
            created_at: "2026-12-19T05:00:00Z".to_string(),
            db_id: anchor_db_id("ev-0001"),
            networks: vec![AnchorNetwork {
                network_id: "net-1".to_string(),
                slug: "alpha".to_string(),
                seq: 7,
                hash: NET_HASH.to_string(),
            }],
            platform: Some(AnchorCheckpoint {
                seq: 3,
                hash: PLAT_HASH.to_string(),
            }),
            mac: None,
        }
    }

    #[test]
    fn db_id_matches_go_vector() {
        assert_eq!(anchor_db_id("ev-0001"), "7e30d24087e4cf26");
    }

    #[test]
    fn v2_canonical_json_and_mac_match_go_vectors() {
        let mut a = sample_v2();
        let mac = compute_anchor_mac(&a, TEST_KEY).expect("v2 mac");
        assert_eq!(
            mac,
            "8d35f97913cb5031abb6a02caf29f41ab28a61d7d69484bc26dc6a88faae2b3f"
        );
        a.mac = Some(mac.clone());
        assert_eq!(
            verify_anchor(&a, Some(TEST_KEY)),
            Ok(AnchorAuthStatus::Verified)
        );
        let json = serde_json::to_vec(&a).expect("serialize");
        let (parsed, status) = verify_anchor_json(&json, Some(TEST_KEY)).expect("verify json");
        assert_eq!(status, AnchorAuthStatus::Verified);
        assert_eq!(parsed, a);

        // MAC field ignored when recomputing MAC
        a.mac = Some("0".repeat(64));
        assert_eq!(compute_anchor_mac(&a, TEST_KEY).expect("recompute"), mac);
    }

    #[test]
    fn v2_empty_scope_matches_go_vector() {
        let mut a = AuditAnchor {
            version: ANCHOR_VERSION_V2,
            created_at: "2026-12-19T05:00:00Z".to_string(),
            db_id: String::new(),
            networks: Vec::new(),
            platform: Some(AnchorCheckpoint {
                seq: 0,
                hash: String::new(),
            }),
            mac: None,
        };
        let encoded = serde_json::to_string(&a).expect("serialize");
        assert_eq!(
            encoded,
            r#"{"version":2,"created_at":"2026-12-19T05:00:00Z","db_id":"","networks":[],"platform":{"seq":0,"hash":""}}"#
        );
        let mac = compute_anchor_mac(&a, TEST_KEY).expect("empty mac");
        assert_eq!(
            mac,
            "378b5b91712429d7be79b571fa9e55584b6cc20f5fae43f44912e4e551fe4530"
        );
        a.mac = Some(mac);
        assert_eq!(
            verify_anchor(&a, Some(TEST_KEY)),
            Ok(AnchorAuthStatus::Verified)
        );
    }

    #[test]
    fn v2_html_escaping_matches_go_vector() {
        let a = AuditAnchor {
            version: ANCHOR_VERSION_V2,
            created_at: "2026-12-19T05:00:00Z".to_string(),
            db_id: anchor_db_id("ev-0001"),
            networks: vec![AnchorNetwork {
                network_id: "net-1".to_string(),
                slug: "a<b>&c".to_string(),
                seq: 1,
                hash: NET_HASH.to_string(),
            }],
            platform: Some(AnchorCheckpoint {
                seq: 0,
                hash: String::new(),
            }),
            mac: None,
        };
        assert_eq!(
            compute_anchor_mac(&a, TEST_KEY).expect("escaped mac"),
            "1a880c5a4ed8e063d0afa64fd3b46f1e75fc743f89cd689230cb19a6f70bd8e4"
        );
    }

    #[test]
    fn v1_canonical_json_and_mac_match_go_vector() {
        let legacy = format!(
            r#"{{"version":1,"created_at":"2026-11-20T12:00:00Z","db_id":"7e30d24087e4cf26","networks":[{{"network_id":"network-one","slug":"test-net","seq":1,"hash":"{NET_HASH}"}}]}}"#
        );
        let key = b"historical-anchor-test-key";
        let (mut a, status) = verify_anchor_json(legacy.as_bytes(), None).expect("parse v1");
        assert_eq!(status, AnchorAuthStatus::Unauthenticated);
        assert!(a.platform.is_none());
        let mac = compute_anchor_mac(&a, key).expect("v1 mac");
        assert_eq!(
            mac,
            "6cf023b19266cd09ea363cf39e22fa794b92818379a8fd263254603e10632542"
        );
        a.mac = Some(mac);
        assert_eq!(verify_anchor(&a, Some(key)), Ok(AnchorAuthStatus::Verified));
        assert_eq!(
            verify_anchor(&a, None),
            Ok(AnchorAuthStatus::KeyMissingForMac)
        );
    }

    #[test]
    fn validation_and_auth_status_checks() {
        let mut a = sample_v2();
        assert_eq!(
            verify_anchor(&a, None),
            Ok(AnchorAuthStatus::Unauthenticated)
        );
        assert_eq!(
            verify_anchor(&a, Some(TEST_KEY)),
            Ok(AnchorAuthStatus::MissingMac)
        );
        assert_eq!(verify_anchor(&a, Some(&[])), Err(AnchorError::EmptyKey));
        assert_eq!(compute_anchor_mac(&a, &[]), Err(AnchorError::EmptyKey));

        // Uppercase MAC rejected because Go compares exact lowercase hex bytes.
        let mac = compute_anchor_mac(&a, TEST_KEY).expect("mac");
        a.mac = Some(mac.to_ascii_uppercase());
        assert_eq!(
            verify_anchor(&a, Some(TEST_KEY)),
            Err(AnchorError::MacMismatch)
        );

        // Uppercase checkpoint hash is accepted by Go hex.DecodeString.
        let mut upper_hash = sample_v2();
        upper_hash.platform.as_mut().unwrap().hash = PLAT_HASH.to_ascii_uppercase();
        assert_eq!(
            verify_anchor(&upper_hash, None),
            Ok(AnchorAuthStatus::Unauthenticated)
        );

        let mut bad_ver = sample_v2();
        bad_ver.version = 3;
        assert_eq!(
            verify_anchor(&bad_ver, None),
            Err(AnchorError::UnsupportedVersion(3))
        );

        let mut v1_plat = sample_v2();
        v1_plat.version = ANCHOR_VERSION_V1;
        assert_eq!(
            verify_anchor(&v1_plat, None),
            Err(AnchorError::V1HasPlatform)
        );

        let mut v2_no_plat = sample_v2();
        v2_no_plat.platform = None;
        assert_eq!(
            verify_anchor(&v2_no_plat, None),
            Err(AnchorError::V2MissingPlatform)
        );

        let mut v2_no_dbid = sample_v2();
        v2_no_dbid.db_id.clear();
        assert_eq!(
            verify_anchor(&v2_no_dbid, None),
            Err(AnchorError::V2MissingDbId)
        );

        let mut dup = sample_v2();
        dup.networks.push(dup.networks[0].clone());
        assert_eq!(
            verify_anchor(&dup, None),
            Err(AnchorError::DuplicateNetwork("net-1".to_string()))
        );

        let mut empty_net = sample_v2();
        empty_net.networks[0].network_id.clear();
        assert_eq!(
            verify_anchor(&empty_net, None),
            Err(AnchorError::InvalidNetworkCheckpoint)
        );

        let mut v1_zero = sample_v2();
        v1_zero.version = ANCHOR_VERSION_V1;
        v1_zero.platform = None;
        v1_zero.networks[0].seq = 0;
        v1_zero.networks[0].hash.clear();
        assert_eq!(
            verify_anchor(&v1_zero, None),
            Err(AnchorError::InvalidNetworkCheckpoint)
        );

        let mut bad_plat = sample_v2();
        bad_plat.platform.as_mut().unwrap().seq = -1;
        assert_eq!(
            verify_anchor(&bad_plat, None),
            Err(AnchorError::InvalidPlatformCheckpoint)
        );

        let mut trailing = serde_json::to_vec(&sample_v2()).expect("json");
        trailing.extend_from_slice(b" {}");
        assert!(matches!(
            verify_anchor_json(&trailing, None),
            Err(AnchorError::InvalidJson(_))
        ));
    }

    #[test]
    fn anchor_mac_matches_go_escape_for_bs_and_ff() {
        let mut a = sample_v2();
        a.networks[0].slug = "a\x08b\x0cc\\bd\\f".to_string();
        let key = b"anchor-go-parity-key";
        let got = compute_anchor_mac(&a, key).expect("mac");

        let mut want_json = alloc::format!(
            r#"{{"version":2,"created_at":"{}","db_id":"{}","networks":[{{"network_id":"{}","slug":"a\u0008b\u000cc\\bd\\f","seq":{},"hash":"{}"}}],"platform":{{"seq":{},"hash":"{}"}}}}"#,
            a.created_at,
            a.db_id,
            a.networks[0].network_id,
            a.networks[0].seq,
            a.networks[0].hash,
            a.platform.as_ref().unwrap().seq,
            a.platform.as_ref().unwrap().hash,
        );
        let mut mac = HmacSha256::new_from_slice(key).expect("hmac");
        mac.update(want_json.as_bytes());
        let want = hex::encode(mac.finalize().into_bytes());
        want_json.clear();
        assert_eq!(got, want);
    }

    #[test]
    fn anchor_mac_raw_and_verify_reject_uppercase_malformed_and_preserve_missing_mac() {
        let mut a = sample_v2();
        let raw = compute_anchor_mac_raw(&a, TEST_KEY).expect("raw mac");
        let hex_mac = compute_anchor_mac(&a, TEST_KEY).expect("hex mac");
        assert_eq!(hex::encode(raw.as_slice()), hex_mac);
        assert_eq!(compute_anchor_mac_raw(&a, &[]), Err(AnchorError::EmptyKey));

        // D2 preserved: empty or None mac with key returns MissingMac.
        a.mac = None;
        assert_eq!(
            verify_anchor(&a, Some(TEST_KEY)),
            Ok(AnchorAuthStatus::MissingMac)
        );
        a.mac = Some(String::new());
        assert_eq!(
            verify_anchor(&a, Some(TEST_KEY)),
            Ok(AnchorAuthStatus::MissingMac)
        );

        // Exact lowercase 64-hex verifies.
        a.mac = Some(hex_mac.clone());
        assert_eq!(
            verify_anchor(&a, Some(TEST_KEY)),
            Ok(AnchorAuthStatus::Verified)
        );

        // Uppercase, mixed-case, truncated, extended, non-hex, and bit-flipped MACs all fail.
        let mut mixed = hex_mac.clone();
        if let Some(pos) = mixed.find(|c: char| c.is_ascii_lowercase()) {
            let up = mixed[pos..=pos].to_ascii_uppercase();
            mixed.replace_range(pos..=pos, &up);
        }
        let mut flipped = hex_mac.clone();
        let replacement = if flipped.starts_with('0') { "1" } else { "0" };
        flipped.replace_range(0..1, replacement);

        for bad in [
            hex_mac.to_ascii_uppercase(),
            mixed,
            hex_mac[..62].to_string(),
            format!("{hex_mac}00"),
            "z".repeat(64),
            flipped,
        ] {
            a.mac = Some(bad);
            assert_eq!(
                verify_anchor(&a, Some(TEST_KEY)),
                Err(AnchorError::MacMismatch)
            );
        }
    }

    fn make_scope_chain(
        scope: &str,
        len: usize,
        start_ms: i64,
        id_prefix: &str,
    ) -> Vec<crate::audit::AuditEventRecord> {
        let mut out = Vec::with_capacity(len);
        let mut prev = String::new();
        for i in 1..=len {
            let mut ev = crate::audit::AuditEventRecord {
                prev_hash: prev.clone(),
                id: format!("{id_prefix}-{i}"),
                network_id: scope.to_string(),
                seq: i as i64,
                occurred_at_ms: start_ms + (i as i64) * 1_000,
                actor_type: "system".to_string(),
                action: "test.event".to_string(),
                ..Default::default()
            };
            let h = crate::audit::audit_hash(&ev);
            ev.hash = h.clone();
            prev = h;
            out.push(ev);
        }
        out
    }

    #[test]
    fn anchor_db_id_from_events_orders_like_go_sql_and_handles_empty() {
        assert_eq!(anchor_db_id_from_events(core::iter::empty()), "");

        // Tie on occurred_at_ms broken by network_id ASC ("" < "net-a" < "net-b"),
        // then seq ASC.
        let e_net_b = crate::audit::AuditEventRecord {
            id: "ev-b".to_string(),
            network_id: "net-b".to_string(),
            seq: 1,
            occurred_at_ms: 1_000,
            ..Default::default()
        };
        let e_plat_seq2 = crate::audit::AuditEventRecord {
            id: "ev-plat-2".to_string(),
            network_id: String::new(),
            seq: 2,
            occurred_at_ms: 1_000,
            ..Default::default()
        };
        let e_plat_seq1 = crate::audit::AuditEventRecord {
            id: "ev-plat-1".to_string(),
            network_id: String::new(),
            seq: 1,
            occurred_at_ms: 1_000,
            ..Default::default()
        };
        let e_earlier = crate::audit::AuditEventRecord {
            id: "ev-earliest".to_string(),
            network_id: "net-z".to_string(),
            seq: 9,
            occurred_at_ms: 999,
            ..Default::default()
        };

        let tied = [&e_net_b, &e_plat_seq2, &e_plat_seq1];
        assert_eq!(anchor_db_id_from_events(tied), anchor_db_id("ev-plat-1"));

        let with_earlier = [&e_net_b, &e_plat_seq1, &e_earlier];
        assert_eq!(
            anchor_db_id_from_events(with_earlier),
            anchor_db_id("ev-earliest")
        );
    }

    #[test]
    fn verify_anchor_against_chains_accepts_growth_and_empty_v2_and_flags_violations() {
        let plat_chain = make_scope_chain("", 4, 1_000, "plat");
        let net_chain = make_scope_chain("net-1", 5, 2_000, "net1");
        let live_db_id = anchor_db_id_from_events(plat_chain.iter().chain(net_chain.iter()));
        assert_eq!(live_db_id, anchor_db_id("plat-1"));

        // Anchor captured at plat seq 2, net-1 seq 3 (live chains have grown further).
        let anchor = AuditAnchor {
            version: ANCHOR_VERSION_V2,
            created_at: "2026-12-20T00:00:00Z".to_string(),
            db_id: live_db_id.clone(),
            networks: vec![AnchorNetwork {
                network_id: "net-1".to_string(),
                slug: "alpha".to_string(),
                seq: 3,
                hash: net_chain[2].hash.clone(),
            }],
            platform: Some(AnchorCheckpoint {
                seq: 2,
                hash: plat_chain[1].hash.clone(),
            }),
            mac: None,
        };

        let mut net_map: alloc::collections::BTreeMap<&str, &[crate::audit::AuditEventRecord]> =
            alloc::collections::BTreeMap::new();
        net_map.insert("net-1", &net_chain);

        let rep = verify_anchor_against_chains(&anchor, &live_db_id, &plat_chain, &net_map)
            .expect("valid growth");
        assert!(rep.ok, "unexpected findings: {:?}", rep.findings);
        assert_eq!(rep.scopes_checked, 2);
        assert!(rep.findings.is_empty());

        // Empty v2 anchor permits post-anchor initial writes.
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
        let rep_empty = verify_anchor_against_chains(&empty_v2, &live_db_id, &plat_chain, &net_map)
            .expect("empty v2");
        assert!(rep_empty.ok);
        assert_eq!(rep_empty.scopes_checked, 0);

        // Truncated network chain + mismatched db_id reported together.
        let mut trunc_map = alloc::collections::BTreeMap::new();
        trunc_map.insert("net-1", &net_chain[..2]);
        let rep_bad =
            verify_anchor_against_chains(&anchor, "0000000000000000", &plat_chain, &trunc_map)
                .expect("report with findings");
        assert!(!rep_bad.ok);
        assert!(rep_bad
            .findings
            .contains(&AnchorChainFinding::DbIdMismatch {
                anchored: live_db_id.clone(),
                live: "0000000000000000".to_string(),
            }));
        assert!(rep_bad
            .findings
            .contains(&AnchorChainFinding::ScopeEventMissing {
                scope: "net-1".to_string(),
                anchored_seq: 3,
                live_max_seq: 2,
            }));
    }
}
