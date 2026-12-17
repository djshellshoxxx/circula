//! Domain-separated canonical idempotency fingerprinting and constant-time
//! replay / payload-mismatch verification.

use alloc::string::String;
use alloc::vec::Vec;
use core::fmt;
use serde::{Deserialize, Deserializer, Serialize, Serializer};
use sha2::{Digest, Sha256};
use subtle::{Choice, ConstantTimeEq};

/// Domain separation prefix for Circula v1 idempotency request fingerprints.
pub const IDEMPOTENCY_DOMAIN_V1: &[u8] = b"circula.idem.v1\x00";

/// Maximum permitted idempotency key length in bytes (matches Go `maxKeyLen = 255`, API-021).
pub const MAX_IDEMPOTENCY_KEY_LEN: usize = 255;

/// Errors returned during idempotency key validation and replay verification.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ReplayError {
    /// Idempotency key was empty.
    EmptyKey,
    /// Idempotency key exceeded [`MAX_IDEMPOTENCY_KEY_LEN`] bytes.
    KeyTooLong {
        /// Supplied key byte length.
        len: usize,
        /// Maximum allowed byte length.
        max: usize,
    },
    /// Operation identifier was empty.
    EmptyOperation,
    /// Recorded fingerprint string was not valid 64-character hexadecimal.
    InvalidFingerprintHex,
    /// Idempotency key was reused with a different request scope or payload.
    PayloadMismatch,
}

impl fmt::Display for ReplayError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptyKey => f.write_str("idempotency key required"),
            Self::KeyTooLong { len, max } => {
                write!(f, "idempotency key too long: {len} bytes (max {max})")
            }
            Self::EmptyOperation => f.write_str("idempotency operation must not be empty"),
            Self::InvalidFingerprintHex => f.write_str("invalid hex idempotency fingerprint"),
            Self::PayloadMismatch => f.write_str("idempotency key reused with a different request"),
        }
    }
}

impl core::error::Error for ReplayError {}

/// 32-byte SHA-256 idempotency request fingerprint with constant-time equality.
#[derive(Debug, Clone, Copy)]
pub struct IdempotencyFingerprint([u8; 32]);

impl IdempotencyFingerprint {
    /// Wraps raw 32-byte SHA-256 digest bytes.
    pub fn from_bytes(bytes: [u8; 32]) -> Self {
        Self(bytes)
    }

    /// Parses a 64-character hexadecimal SHA-256 digest.
    pub fn from_hex(hex_str: &str) -> Result<Self, ReplayError> {
        let mut bytes = [0u8; 32];
        hex::decode_to_slice(hex_str, &mut bytes)
            .map_err(|_| ReplayError::InvalidFingerprintHex)?;
        Ok(Self(bytes))
    }

    /// Returns the raw 32-byte digest.
    pub fn as_bytes(&self) -> &[u8; 32] {
        &self.0
    }

    /// Encodes the fingerprint as lowercase 64-character hexadecimal.
    pub fn to_hex(&self) -> String {
        hex::encode(self.0)
    }

    /// Compares two fingerprints in constant time.
    pub fn ct_eq(&self, other: &Self) -> Choice {
        self.0.ct_eq(&other.0)
    }
}

impl ConstantTimeEq for IdempotencyFingerprint {
    fn ct_eq(&self, other: &Self) -> Choice {
        IdempotencyFingerprint::ct_eq(self, other)
    }
}

impl PartialEq for IdempotencyFingerprint {
    fn eq(&self, other: &Self) -> bool {
        bool::from(self.ct_eq(other))
    }
}

impl Eq for IdempotencyFingerprint {}

impl Serialize for IdempotencyFingerprint {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(&self.to_hex())
    }
}

impl<'de> Deserialize<'de> for IdempotencyFingerprint {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let s = String::deserialize(deserializer)?;
        Self::from_hex(&s).map_err(serde::de::Error::custom)
    }
}

fn validate_key(key: &str) -> Result<(), ReplayError> {
    if key.is_empty() {
        return Err(ReplayError::EmptyKey);
    }
    if key.len() > MAX_IDEMPOTENCY_KEY_LEN {
        return Err(ReplayError::KeyTooLong {
            len: key.len(),
            max: MAX_IDEMPOTENCY_KEY_LEN,
        });
    }
    Ok(())
}

fn validate_scope(operation: &str, key: &str) -> Result<(), ReplayError> {
    validate_key(key)?;
    if operation.is_empty() {
        return Err(ReplayError::EmptyOperation);
    }
    Ok(())
}

fn push_len_prefixed(buf: &mut Vec<u8>, bytes: &[u8]) {
    buf.extend_from_slice(&(bytes.len() as u64).to_be_bytes());
    buf.extend_from_slice(bytes);
}

fn update_len_prefixed(hasher: &mut Sha256, bytes: &[u8]) {
    hasher.update((bytes.len() as u64).to_be_bytes());
    hasher.update(bytes);
}

/// Builds the canonical domain-separated, length-prefixed preimage bytes for
/// an idempotent request:
///
/// `"circula.idem.v1\x00"` || `len_be64(network_id)` || `network_id` ||
/// `len_be64(actor_id)` || `actor_id` || `len_be64(operation)` || `operation` ||
/// `len_be64(key)` || `key` || `len_be64(payload_bytes)` || `payload_bytes`.
pub fn canonical_idempotency_preimage(
    network_id: &str,
    actor_id: &str,
    operation: &str,
    key: &str,
    payload_bytes: &[u8],
) -> Result<Vec<u8>, ReplayError> {
    validate_scope(operation, key)?;
    let cap = IDEMPOTENCY_DOMAIN_V1
        .len()
        .saturating_add(5 * 8)
        .saturating_add(network_id.len())
        .saturating_add(actor_id.len())
        .saturating_add(operation.len())
        .saturating_add(key.len())
        .saturating_add(payload_bytes.len());
    let mut out = Vec::with_capacity(cap);
    out.extend_from_slice(IDEMPOTENCY_DOMAIN_V1);
    push_len_prefixed(&mut out, network_id.as_bytes());
    push_len_prefixed(&mut out, actor_id.as_bytes());
    push_len_prefixed(&mut out, operation.as_bytes());
    push_len_prefixed(&mut out, key.as_bytes());
    push_len_prefixed(&mut out, payload_bytes);
    Ok(out)
}

/// Computes the domain-separated SHA-256 idempotency fingerprint for a request.
pub fn compute_idempotency_fingerprint(
    network_id: &str,
    actor_id: &str,
    operation: &str,
    key: &str,
    payload_bytes: &[u8],
) -> Result<IdempotencyFingerprint, ReplayError> {
    validate_scope(operation, key)?;
    let mut hasher = Sha256::new();
    hasher.update(IDEMPOTENCY_DOMAIN_V1);
    update_len_prefixed(&mut hasher, network_id.as_bytes());
    update_len_prefixed(&mut hasher, actor_id.as_bytes());
    update_len_prefixed(&mut hasher, operation.as_bytes());
    update_len_prefixed(&mut hasher, key.as_bytes());
    update_len_prefixed(&mut hasher, payload_bytes);
    let digest = hasher.finalize();
    let mut out = [0u8; 32];
    out.copy_from_slice(&digest);
    Ok(IdempotencyFingerprint(out))
}

/// Verifies in constant time that a replayed request matches the previously
/// recorded idempotency fingerprint, returning [`ReplayError::PayloadMismatch`] otherwise.
pub fn verify_idempotency_replay(
    recorded: &IdempotencyFingerprint,
    candidate: &IdempotencyFingerprint,
) -> Result<(), ReplayError> {
    if bool::from(recorded.ct_eq(candidate)) {
        Ok(())
    } else {
        Err(ReplayError::PayloadMismatch)
    }
}

/// Convenience helper that parses a stored hex fingerprint, computes the
/// candidate request fingerprint, and compares them in constant time.
pub fn check_idempotency_request(
    recorded_hex: &str,
    network_id: &str,
    actor_id: &str,
    operation: &str,
    key: &str,
    payload_bytes: &[u8],
) -> Result<(), ReplayError> {
    let recorded = IdempotencyFingerprint::from_hex(recorded_hex)?;
    let candidate =
        compute_idempotency_fingerprint(network_id, actor_id, operation, key, payload_bytes)?;
    verify_idempotency_replay(&recorded, &candidate)
}

/// Computes the non-reversible 16-hex-character audit reference for an
/// idempotency key (first 8 bytes of `SHA-256(key)`, matching Go `keyRef`).
pub fn audit_key_ref(key: &str) -> Result<String, ReplayError> {
    validate_key(key)?;
    let digest = Sha256::digest(key.as_bytes());
    Ok(hex::encode(&digest[..8]))
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    #[test]
    fn canonical_preimage_has_domain_prefix_and_prevents_boundary_collisions() {
        let p1 = canonical_idempotency_preimage("ab", "c", "op", "k", b"xy").unwrap();
        let p2 = canonical_idempotency_preimage("a", "bc", "op", "k", b"xy").unwrap();
        assert!(p1.starts_with(IDEMPOTENCY_DOMAIN_V1));
        assert_ne!(p1, p2);

        // Shifting across actor/operation, operation/key, key/payload boundaries
        let f_a = compute_idempotency_fingerprint("n", "a\x00", "b", "k", b"p").unwrap();
        let f_b = compute_idempotency_fingerprint("n", "a", "\x00b", "k", b"p").unwrap();
        assert_ne!(f_a, f_b);

        let f_c = compute_idempotency_fingerprint("n", "a", "op", "k1", b"23").unwrap();
        let f_d = compute_idempotency_fingerprint("n", "a", "op", "k12", b"3").unwrap();
        assert_ne!(f_c, f_d);
    }

    #[test]
    fn identical_request_replays_cleanly_and_mismatch_is_detected() {
        let recorded = compute_idempotency_fingerprint(
            "net-1",
            "person-7",
            "transaction.propose",
            "idem-key-1",
            br#"{"amount":100}"#,
        )
        .unwrap();

        let retry = compute_idempotency_fingerprint(
            "net-1",
            "person-7",
            "transaction.propose",
            "idem-key-1",
            br#"{"amount":100}"#,
        )
        .unwrap();
        assert_eq!(verify_idempotency_replay(&recorded, &retry), Ok(()));
        assert_eq!(
            check_idempotency_request(
                &recorded.to_hex(),
                "net-1",
                "person-7",
                "transaction.propose",
                "idem-key-1",
                br#"{"amount":100}"#,
            ),
            Ok(())
        );

        // 1-byte payload mutation -> PayloadMismatch
        assert_eq!(
            check_idempotency_request(
                &recorded.to_hex(),
                "net-1",
                "person-7",
                "transaction.propose",
                "idem-key-1",
                br#"{"amount":101}"#,
            ),
            Err(ReplayError::PayloadMismatch)
        );

        // Different network, actor, operation, or key -> PayloadMismatch
        assert_eq!(
            check_idempotency_request(
                &recorded.to_hex(),
                "net-2",
                "person-7",
                "transaction.propose",
                "idem-key-1",
                br#"{"amount":100}"#,
            ),
            Err(ReplayError::PayloadMismatch)
        );
        assert_eq!(
            check_idempotency_request(
                &recorded.to_hex(),
                "net-1",
                "person-8",
                "transaction.propose",
                "idem-key-1",
                br#"{"amount":100}"#,
            ),
            Err(ReplayError::PayloadMismatch)
        );
        assert_eq!(
            check_idempotency_request(
                &recorded.to_hex(),
                "net-1",
                "person-7",
                "transaction.cancel",
                "idem-key-1",
                br#"{"amount":100}"#,
            ),
            Err(ReplayError::PayloadMismatch)
        );
    }

    #[test]
    fn key_and_operation_validation_enforces_bounds() {
        assert_eq!(
            compute_idempotency_fingerprint("n", "a", "op", "", b"{}"),
            Err(ReplayError::EmptyKey)
        );
        assert_eq!(
            compute_idempotency_fingerprint("n", "a", "", "k", b"{}"),
            Err(ReplayError::EmptyOperation)
        );

        let max_key = "k".repeat(MAX_IDEMPOTENCY_KEY_LEN);
        assert!(compute_idempotency_fingerprint("n", "a", "op", &max_key, b"{}").is_ok());

        let too_long = "k".repeat(MAX_IDEMPOTENCY_KEY_LEN + 1);
        assert_eq!(
            compute_idempotency_fingerprint("n", "a", "op", &too_long, b"{}"),
            Err(ReplayError::KeyTooLong {
                len: MAX_IDEMPOTENCY_KEY_LEN + 1,
                max: MAX_IDEMPOTENCY_KEY_LEN,
            })
        );
    }

    #[test]
    fn fingerprint_hex_and_serde_roundtrip_and_invalid_hex() {
        let fp = compute_idempotency_fingerprint("n", "a", "op", "key-1", b"payload").unwrap();
        let json = serde_json::to_string(&fp).unwrap();
        let back: IdempotencyFingerprint = serde_json::from_str(&json).unwrap();
        assert_eq!(fp, back);
        assert!(bool::from(fp.ct_eq(&back)));

        assert_eq!(
            IdempotencyFingerprint::from_hex("not-hex"),
            Err(ReplayError::InvalidFingerprintHex)
        );
        assert_eq!(
            IdempotencyFingerprint::from_hex("abcd"),
            Err(ReplayError::InvalidFingerprintHex)
        );
    }

    #[test]
    fn audit_key_ref_matches_sha256_first_8_bytes() {
        // SHA-256("abc") = ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad
        assert_eq!(audit_key_ref("abc"), Ok("ba7816bf8f01cfea".to_string()));
        assert_eq!(audit_key_ref(""), Err(ReplayError::EmptyKey));
        let too_long = "x".repeat(MAX_IDEMPOTENCY_KEY_LEN + 1);
        assert_eq!(
            audit_key_ref(&too_long),
            Err(ReplayError::KeyTooLong {
                len: MAX_IDEMPOTENCY_KEY_LEN + 1,
                max: MAX_IDEMPOTENCY_KEY_LEN,
            })
        );
    }

    #[test]
    fn streaming_fingerprint_matches_sha256_of_canonical_preimage() {
        let preimage = canonical_idempotency_preimage(
            "net-42",
            "actor-9",
            "trade.complete",
            "key-abc",
            br#"{"trade_id":"t-1","amount":500}"#,
        )
        .unwrap();
        let expected = Sha256::digest(&preimage);
        let fp = compute_idempotency_fingerprint(
            "net-42",
            "actor-9",
            "trade.complete",
            "key-abc",
            br#"{"trade_id":"t-1","amount":500}"#,
        )
        .unwrap();
        assert_eq!(fp.as_bytes(), expected.as_slice());

        assert_eq!(
            check_idempotency_request(
                "not-valid-hex",
                "net-42",
                "actor-9",
                "trade.complete",
                "key-abc",
                b"{}"
            ),
            Err(ReplayError::InvalidFingerprintHex)
        );
    }
}
