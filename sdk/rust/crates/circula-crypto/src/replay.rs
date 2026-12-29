//! Domain-separated canonical idempotency fingerprinting and constant-time
//! replay / payload-mismatch verification.
//!
//! # Examples
//!
//! ```
//! use circula_crypto::replay::{
//!     check_idempotency_request, compute_idempotency_fingerprint, ReplayError,
//! };
//!
//! let fp = compute_idempotency_fingerprint(
//!     "net-1",
//!     "member-7",
//!     "transaction.propose",
//!     "idem-001",
//!     br#"{"amount":500}"#,
//! )
//! .expect("fingerprint");
//!
//! assert_eq!(
//!     check_idempotency_request(
//!         &fp.to_hex(),
//!         "net-1",
//!         "member-7",
//!         "transaction.propose",
//!         "idem-001",
//!         br#"{"amount":500}"#,
//!     ),
//!     Ok(())
//! );
//! assert_eq!(
//!     check_idempotency_request(
//!         &fp.to_hex(),
//!         "net-1",
//!         "member-7",
//!         "transaction.propose",
//!         "idem-001",
//!         br#"{"amount":999}"#,
//!     ),
//!     Err(ReplayError::PayloadMismatch)
//! );
//! ```

use crate::framing::{push_len_prefixed, update_len_prefixed};
use alloc::boxed::Box;
use alloc::string::String;
use alloc::vec::Vec;
use core::fmt;
use serde::{Deserialize, Deserializer, Serialize, Serializer};
use sha2::{Digest, Sha256};
use subtle::{Choice, ConstantTimeEq};

fn is_zero_i64(v: &i64) -> bool {
    *v == 0
}

fn is_false(v: &bool) -> bool {
    !*v
}

/// Proposal direction in a Go service idempotency payload.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ServiceDirection {
    /// The proposing member pays.
    Pay,
    /// The proposing member requests payment.
    Request,
}

/// Adjustment direction in a Go service `adjustment.create` idempotency payload.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ServiceAdjustDirection {
    /// Member balance increases; system account decreases.
    Credit,
    /// Member balance decreases; system account increases.
    Debit,
}

/// Listing kind in a Go service `listing.create` idempotency payload.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ServiceListingType {
    /// Offer to provide a good or service.
    Offer,
    /// Request seeking a good or service.
    Request,
}

/// Network policy snapshot matching Go `domain.Policy` JSON field order and tags
/// for `policy.update` idempotency fingerprints (`internal/domain/policy.go`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ServicePolicy {
    /// Currency display name.
    pub currency_name: String,
    /// Fixed currency decimal places.
    pub decimals: i64,
    /// Default member credit limit in minor units.
    pub default_credit_limit: i64,
    /// Maximum single transaction amount in minor units.
    pub max_tx_amount: i64,
    /// Proposal expiry period in days.
    pub proposal_expiry_days: i64,
    /// Dispute opening window in days.
    pub dispute_window_days: i64,
    /// Membership admission mode (`"invite"`, `"approval"`, or `"open"`).
    pub join_mode: String,
    /// Departure balance rule (`"retain"` or `"settle-to-zero"`).
    pub departure_rule: String,
    /// Sign-up grant amount in minor units (`0` disables grants).
    pub signup_grant: i64,
    /// Credit-limit warning period in days.
    pub limit_warning_days: i64,
    /// Whether a member default flag blocks paying.
    pub default_flag_blocks_payer: bool,
    /// Directory visibility policy string.
    pub directory_visibility: String,
    /// Dual-control adjustment threshold in minor units (`0` omitted per Go `omitempty`).
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    pub dual_control_threshold: i64,
    /// Dispute response waiting period in days.
    pub response_period_days: i64,
    /// Dispute re-review request window in days.
    pub re_review_window_days: i64,
    /// Credit usage percentage warning threshold.
    pub limit_warning_percent: i64,
    /// Inactivity flagging threshold in days (`0` disables rule).
    pub inactivity_days: i64,
    /// Whether SEC-026 activity signals are enabled.
    pub activity_signals_enabled: bool,
    /// Velocity signal proposal count threshold.
    pub velocity_signal_proposals: i64,
    /// Velocity signal rolling window in minutes.
    pub velocity_signal_window_minutes: i64,
    /// Reciprocal trade count threshold.
    pub reciprocal_signal_trades: i64,
    /// Reciprocal trade rolling window in days.
    pub reciprocal_signal_window_days: i64,
}

/// Go service idempotency payloads matching `internal/service/*.go` (CPS-002 §7.1, `DISC-15`).
///
/// Field order, Go struct field names, `omitempty` tags, and map key ordering are
/// part of the SHA-256 fingerprint. These are internal service inputs, distinct
/// from HTTP JSON and the kernel's account-based inputs.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(untagged, deny_unknown_fields, rename_all_fields = "PascalCase")]
pub enum ServicePayload {
    /// A proposed trade (`tx.propose`, Go `ProposeInput`).
    Propose {
        /// Other member's ID.
        #[serde(rename = "CounterpartyID")]
        counterparty_id: String,
        /// Direction relative to the proposer.
        direction: ServiceDirection,
        /// Positive minor units.
        amount: i64,
        /// Listing ID or an empty string.
        #[serde(rename = "ListingID")]
        listing_id: String,
        /// Trade note or an empty string.
        note: String,
    },
    /// Reference used for acceptance (`tx.accept`, Go `TxRef`).
    TxRef {
        /// Referenced transaction.
        #[serde(rename = "TxID")]
        tx_id: String,
    },
    /// Administrative reversal (`tx.reverse`, Go `ReverseInput`).
    Reverse {
        /// Original transaction.
        #[serde(rename = "TxID")]
        tx_id: String,
        /// Requested minor units. Zero means all remaining.
        amount: i64,
        /// Reversal reason.
        reason: String,
    },
    /// Proposal exit used for decline and cancellation (`tx.decline`, `tx.cancel`,
    /// Go anonymous `struct { TxRef; Reason string }`).
    TxExit {
        /// Referenced transaction.
        #[serde(rename = "TxID")]
        tx_id: String,
        /// Empty string for decline or member withdrawal; required for admin cancellation.
        reason: String,
    },
    /// Administrator adjustment (`adjustment.create`, Go `AdjustInput`).
    AdjustmentCreate {
        /// Adjusted member identifier.
        #[serde(rename = "MemberID")]
        member_id: String,
        /// Positive adjustment amount in minor units.
        amount: i64,
        /// Credit or debit relative to the member.
        direction: ServiceAdjustDirection,
        /// Mandatory audit reason.
        reason: String,
        /// Optional related posted transaction ID (omitted when empty per Go `omitempty`).
        #[serde(
            rename = "RelatedTxID",
            default,
            skip_serializing_if = "String::is_empty"
        )]
        related_tx_id: String,
    },
    /// Marketplace listing publication (`listing.create`, Go `ListingInput`).
    ListingCreate {
        /// Offer or request listing kind.
        #[serde(rename = "Type")]
        kind: ServiceListingType,
        /// Listing title.
        title: String,
        /// Listing description.
        description: String,
        /// Optional price in minor units (`null` when `None`, matching Go `*int64`).
        price: Option<i64>,
    },
    /// Dispute opening (`dispute.open`, Go `OpenDisputeInput`).
    DisputeOpen {
        /// Contested completed trade ID.
        #[serde(rename = "TxID")]
        tx_id: String,
        /// Dispute category (`not_delivered`, `quality`, `wrong_amount`, `unauthorised`, `other`).
        category: String,
        /// Opening statement.
        statement: String,
    },
    /// Other party's response to a dispute (`dispute.respond`, Go `RespondInput`).
    DisputeRespond {
        /// Dispute identifier.
        #[serde(rename = "DisputeID")]
        dispute_id: String,
        /// Response text.
        response: String,
    },
    /// Reviewer decision on a dispute (`dispute.resolve`, Go `ResolveInput`).
    DisputeResolve {
        /// Dispute identifier.
        #[serde(rename = "DisputeID")]
        dispute_id: String,
        /// Dispute outcome (`dismissed`, `upheld`, `partially_upheld`).
        outcome: String,
        /// Partial reversal amount in minor units (`0` unless `partially_upheld`).
        amount: i64,
        /// Decision rationale.
        rationale: String,
        /// Whether the response waiting period was waived.
        waive_response: bool,
        /// Audited reason when `waive_response` is `true`, or empty string.
        waive_reason: String,
    },
    /// Party request for one dispute re-review (`dispute.rereview`, Go `ReReviewRequestInput`).
    DisputeReReview {
        /// Dispute identifier.
        #[serde(rename = "DisputeID")]
        dispute_id: String,
        /// Reason for requesting re-review.
        reason: String,
    },
    /// Independent reviewer decision on a re-review (`dispute.rereview.decide`, Go `ReReviewDecideInput`).
    DisputeReReviewDecide {
        /// Dispute identifier.
        #[serde(rename = "DisputeID")]
        dispute_id: String,
        /// Re-review outcome (`confirmed`, `upheld`, `partially_upheld`).
        outcome: String,
        /// Further reversal amount in minor units (`0` unless `partially_upheld`).
        amount: i64,
        /// Re-review decision rationale.
        rationale: String,
    },
    /// Member moderation report (`report.create`, Go `ReportInput`).
    ReportCreate {
        /// Reported object kind (`listing`, `member`, or `transaction`).
        target_type: String,
        /// Reported object identifier.
        #[serde(rename = "TargetID")]
        target_id: String,
        /// Report category (`spam`, `scam`, `inappropriate`, `harassment`, `other`).
        category: String,
        /// Optional bounded report description.
        note: String,
        /// Optional dispute context ID (omitted when empty per Go `omitempty`).
        #[serde(
            rename = "DisputeID",
            default,
            skip_serializing_if = "String::is_empty"
        )]
        dispute_id: String,
    },
    /// Administrator report handling (`report.handle`, Go `HandleReportInput`).
    ReportHandle {
        /// Report identifier.
        #[serde(rename = "ReportID")]
        report_id: String,
        /// Optional handling note.
        note: String,
    },
    /// SEC-026 activity signal resolution (`signal.resolve`, Go `ResolveSignalInput`).
    SignalResolve {
        /// Activity signal identifier.
        #[serde(rename = "SignalID")]
        signal_id: String,
        /// Resolution disposition (`no-action` or `action-taken`).
        outcome: String,
        /// Mandatory resolution reason.
        reason: String,
    },
    /// Network announcement publication (`announcement.create`, Go `AnnouncementInput`).
    AnnouncementCreate {
        /// Announcement title.
        title: String,
        /// Announcement body.
        body: String,
        /// RFC 3339 / RFC 3339 Nano timestamp matching Go `time.Time.MarshalJSON`
        /// (e.g. `"0001-01-01T00:00:00Z"` for zero time).
        effective_at: String,
        /// Superseded announcement identifier or empty string.
        #[serde(rename = "SupersedesID")]
        supersedes_id: String,
    },
    /// Network policy update (`policy.update`, Go `PolicyChange`).
    PolicyUpdate {
        /// Replacement network policy.
        policy: Box<ServicePolicy>,
        /// Public rationale for the policy change.
        reason: String,
        /// Explicit notice period in days, or `None` (`null` in JSON) for the default.
        notice_days: Option<i64>,
        /// Rationale for a shortened notice period or empty string.
        notice_reason: String,
        /// Explicit SEC-032 confirmation (omitted when `false` per Go `omitempty`).
        #[serde(default, skip_serializing_if = "is_false")]
        confirm_open_grant_risk: bool,
    },
    /// Member request for administrator recovery (`admin_recovery.request`,
    /// Go `map[string]string{"network": ..., "member": ...}` sorted lexicographically).
    AdminRecoveryRequest {
        /// Requesting member identifier (`"member"` precedes `"network"` in Go map JSON).
        #[serde(rename = "member")]
        member_id: String,
        /// Network identifier.
        #[serde(rename = "network")]
        network_id: String,
    },
    /// Member objection to administrator recovery (`admin_recovery.object`,
    /// Go `map[string]string{"network": ..., "request": ..., "member": ...}` sorted lexicographically).
    AdminRecoveryObject {
        /// Objecting member identifier (`"member"` < `"network"` < `"request"` in Go map JSON).
        #[serde(rename = "member")]
        member_id: String,
        /// Network identifier.
        #[serde(rename = "network")]
        network_id: String,
        /// Recovery request identifier.
        #[serde(rename = "request")]
        request_id: String,
    },
    /// Single-use invitation creation (`invitation.create`, Go `struct{ TTL int64 }`).
    InvitationCreate {
        /// Effective invitation TTL in nanoseconds (`int64(time.Duration)` in Go).
        #[serde(rename = "TTL")]
        ttl_nanos: i64,
    },
}

impl ServicePayload {
    /// Serializes the payload to canonical Go `encoding/json.Marshal`-compatible bytes
    /// (including Go's HTML-safe escapes for `<`, `>`, `&`, U+2028, and U+2029).
    pub fn canonical_json_bytes(&self) -> Result<Vec<u8>, serde_json::Error> {
        crate::go_json::to_go_json_vec(self)
    }

    /// Compute SHA-256 over the Go-compatible command payload. The caller
    /// must separately scope storage by network, actor, operation and key.
    /// This does not validate business rules or authorize a command.
    pub fn fingerprint(&self) -> Result<IdempotencyFingerprint, serde_json::Error> {
        let payload = self.canonical_json_bytes()?;
        Ok(IdempotencyFingerprint::from_bytes(
            Sha256::digest(payload).into(),
        ))
    }
}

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
    fn go_service_payloads_match_production_fingerprints() {
        // Also consumed by internal/service/rust_fingerprint_test.go.
        #[derive(Deserialize)]
        struct Case {
            payload: ServicePayload,
            sha256: String,
        }
        let cases: Vec<Case> =
            serde_json::from_str(include_str!("../tests/service-fingerprints.json")).unwrap();
        assert_eq!(cases.len(), 5);
        for case in cases {
            assert_eq!(case.payload.fingerprint().unwrap().to_hex(), case.sha256);
        }
        // A partial reversal must never silently deserialize as a TxRef.
        assert!(serde_json::from_str::<ServicePayload>(r#"{"TxID":"t","Amount":5}"#).is_err());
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

    #[test]
    fn service_direction_derives_debug_and_eq() {
        assert_eq!(ServiceDirection::Pay, ServiceDirection::Pay);
        assert_ne!(ServiceDirection::Pay, ServiceDirection::Request);
        let debug = alloc::format!("{:?}", ServiceDirection::Pay);
        assert_eq!(debug, "Pay");
    }
}
