//! External audit-chain anchor (CPS-013, RB-010) verification and HMAC-SHA256
//! computation.
//!
//! Wire formats match Go `cmd/circula/auditanchor.go` (`auditAnchor`,
//! `anchorNetwork`, `anchorCheckpoint`, `anchorMAC`, `anchorDBID`,
//! `verifyAnchor`).

use alloc::collections::BTreeSet;
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use core::fmt;
use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;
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

/// Applies Go `encoding/json.Marshal`'s HTML-safe escapes (`<`, `>`, `&`,
/// U+2028, U+2029) to compact `serde_json` output so canonical JSON bytes match
/// Go byte-for-byte.
fn go_escape_json_bytes(raw: Vec<u8>) -> Vec<u8> {
    if !raw.iter().any(|&b| matches!(b, b'<' | b'>' | b'&' | 0xE2)) {
        return raw;
    }
    let mut out = Vec::with_capacity(raw.len().saturating_add(16));
    let mut i = 0;
    while i < raw.len() {
        match raw[i] {
            b'<' => {
                out.extend_from_slice(br"\u003c");
                i += 1;
            }
            b'>' => {
                out.extend_from_slice(br"\u003e");
                i += 1;
            }
            b'&' => {
                out.extend_from_slice(br"\u0026");
                i += 1;
            }
            0xE2 if i + 2 < raw.len() && raw[i + 1] == 0x80 && raw[i + 2] == 0xA8 => {
                out.extend_from_slice(br"\u2028");
                i += 3;
            }
            0xE2 if i + 2 < raw.len() && raw[i + 1] == 0x80 && raw[i + 2] == 0xA9 => {
                out.extend_from_slice(br"\u2029");
                i += 3;
            }
            byte => {
                out.push(byte);
                i += 1;
            }
        }
    }
    out
}

/// Computes the lowercase hex HMAC-SHA256 for `anchor` with `mac` cleared,
/// matching Go `anchorMAC`.
pub fn compute_anchor_mac(anchor: &AuditAnchor, key: &[u8]) -> Result<String, AnchorError> {
    if key.is_empty() {
        return Err(AnchorError::EmptyKey);
    }
    let mut payload = anchor.clone();
    payload.mac = None;
    let raw = serde_json::to_vec(&payload).map_err(|e| AnchorError::InvalidJson(e.to_string()))?;
    let canonical = go_escape_json_bytes(raw);
    let mut mac = HmacSha256::new_from_slice(key).map_err(|_| AnchorError::EmptyKey)?;
    mac.update(&canonical);
    let tag: [u8; 32] = mac.finalize().into_bytes().into();
    let tag_buf = Zeroizing::new(tag);
    Ok(hex::encode(*tag_buf))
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
            let want = compute_anchor_mac(anchor, k)?;
            if bool::from(want.as_bytes().ct_eq(got.as_bytes())) {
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
}
