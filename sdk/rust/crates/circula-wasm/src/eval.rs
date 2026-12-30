//! Pure, deterministic JSON-in / JSON-out protocol evaluators for Circula.
//!
//! Covers CPS-001 (money), CPS-002 §7.1 (service payload fingerprinting and audit
//! key references) & §9.1 (offline ledger snapshot verification), CPS-003 (state
//! machines), CPS-004 (capacity & SQL outgoing reservations), CPS-005 (activity
//! weighting), CPS-006 (adaptive controller + `econ.input.v2` canonical replay
//! hash), CPS-007 (exact reward math & period budget state machine), CPS-010
//! (activity signal preflight), CPS-011/012 (trusted dual-control and dispute
//! preflight), CPS-013 (audit hash and chain verification with SA-13 legacy
//! option, audit-anchor v2 & anchor-vs-chain cross-checks, rollback-anchor
//! verification, strict Ed25519 / M-of-N quorum checkpoints, checkpoint-vs-chain
//! binding, and monotonic progression), CPS-014 (authorized-export decision),
//! CPS-015 (network access preflight), CPS-017 §1.1 (SemVer version
//! negotiation), OPS-017/SEC-028 (v2 HMAC-SHA256 backup manifests), and
//! OPS-019/SEC-028 (`CIRCBK1` backup header inspection).
//!
//! Zero `unsafe` code is permitted in this module (`#![forbid(unsafe_code)]`).

#![forbid(unsafe_code)]
#![warn(missing_docs)]

pub mod offline;
pub mod preflight;

use std::collections::BTreeMap;
use std::fmt;

use circula_core::capacity::{
    evaluate_capacity_profile, reserved_outgoing_sql, CapacityProfileInput, PostingOutcome,
    ProposalDirection, ReservationRow,
};
use circula_core::money::{
    add_bounded, add_checked, format_amount, parse_amount, sum_saturating, MoneyError, MAX_DECIMALS,
};
use circula_core::state::{
    account_state_for, check_member_transition, next_dispute_status, next_tx_status, AccountState,
    DisputeCommand, DisputeStatus, MemberStatus, TxCommand, TxKind, TxStatus,
};
use circula_core::version::{negotiate_version, ProtocolVersion, VersionError};
use circula_crypto::anchor::{verify_anchor_json, AnchorAuthStatus, AnchorError};
use circula_crypto::audit::{
    audit_hash, verify_audit_chain_with_options, AuditEventRecord, AuditFinding, AuditVerifyOptions,
};
use circula_crypto::backup::{parse_backup_header, BackupError, KDF_ARGON2, KDF_HKDF};
use circula_crypto::checkpoint::{
    validate_payload_invariants, CheckpointError, CheckpointPayload, CheckpointVerifier,
    Ed25519CheckpointVerifier, Ed25519PublicKey, SignedCheckpoint,
};
use circula_crypto::manifest::{
    verify_manifest_auth, BackupManifest, ManifestAuthStatus, ManifestError, ManifestHmacVersion,
    MANIFEST_FORMAT, MANIFEST_HMAC_VERSION_V2,
};
use circula_crypto::replay::{audit_key_ref, ReplayError, ServiceDirection, ServicePayload};
use circula_crypto::rollback::{verify_anchored_manifest, RollbackError};
use circula_crypto::secret::SecretBytes;
use circula_econ::activity::{
    score as score_activity_fn, ActivityError, ActivityEvent, ActivityKind, ActivityPolicy,
    ScoreBreakdown,
};
use circula_econ::budget::{Budget, BudgetError};
use circula_econ::controller::{
    step as controller_step_fn, CategoryPolicy, CategoryState, ControllerError, Decision,
    Direction, Observation, Policy, Snapshot, State, Tuning,
};
use circula_econ::reward::{compute_reward, Binding, RewardInput};
use serde::de::{self, Deserializer, SeqAccess, Visitor};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use zeroize::{Zeroize, ZeroizeOnDrop, Zeroizing};

/// Maximum permitted hex string length for `inspect_circbk1_header` (16 KiB chars).
const MAX_CIRCBK1_HEADER_HEX_CHARS: usize = 16 * 1024;

/// Structured error payload returned when a protocol evaluation fails.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct EvalError {
    /// Stable machine-readable error code.
    pub code: String,
    /// Human-readable error message.
    pub message: String,
    /// Optional offending field name (e.g., for money or activity policy validation).
    #[serde(skip_serializing_if = "Option::is_none")]
    pub field: Option<String>,
    /// Optional structured failure detail matching CPS conformance vectors.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
}

impl EvalError {
    fn new(code: impl Into<String>, message: impl Into<String>) -> Self {
        Self {
            code: code.into(),
            message: message.into(),
            field: None,
            detail: None,
        }
    }

    fn with_field_detail(
        code: impl Into<String>,
        field: impl Into<String>,
        detail: impl Into<String>,
        message: impl Into<String>,
    ) -> Self {
        Self {
            code: code.into(),
            message: message.into(),
            field: Some(field.into()),
            detail: Some(detail.into()),
        }
    }
}

/// Top-level JSON envelope returned by [`eval_request`] and [`eval_json`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct EvalResponse {
    /// `true` when evaluation succeeded, `false` when an error occurred.
    pub ok: bool,
    /// Operation-specific structured JSON output when `ok == true`.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub result: Option<Value>,
    /// Structured error details when `ok == false`.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<EvalError>,
}

impl EvalResponse {
    fn success(value: impl Serialize) -> Self {
        match serde_json::to_value(value) {
            Ok(v) => Self {
                ok: true,
                result: Some(v),
                error: None,
            },
            Err(e) => Self::failure(EvalError::new("serialization_error", e.to_string())),
        }
    }

    fn failure(error: EvalError) -> Self {
        Self {
            ok: false,
            result: None,
            error: Some(error),
        }
    }
}

/// Parses `raw` as a canonical base-10 signed 64-bit integer.
///
/// Canonical means the value re-encodes to exactly the same text: no `+` sign,
/// no leading zeros, no `-0`, no whitespace and no digit grouping. This is the
/// `signed` profile of `docs/protocols/minor-unit-vectors.json` (CPS-017
/// section 2.1). `str::parse` alone also accepts `+5`, `007` and `-0`.
pub(crate) fn canonical_i64(raw: &str) -> Option<i64> {
    let value = raw.parse::<i64>().ok()?;
    (value.to_string() == raw).then_some(value)
}

/// Parses `raw` as a canonical base-10 unsigned 64-bit integer.
///
/// Same rule as [`canonical_i64`]: the controller policy version is a canonical
/// decimal string over `0..=u64::MAX` (`controller-vector.schema.json`).
pub(crate) fn canonical_u64(raw: &str) -> Option<u64> {
    let value = raw.parse::<u64>().ok()?;
    (value.to_string() == raw).then_some(value)
}

// Integer string forms
//
// A 64-bit integer field accepts a JSON integer, or a decimal string whose rule
// depends on whether the protocol specifies a string form for that field:
//
// * `de_i64_flexible` is for fields with no specified string form (sequence
//   numbers, timestamps in milliseconds, basis points, `decimals`). They are
//   JSON integers in the shared vectors and in CPS-013. A string is parsed with
//   `str::parse`, exactly as before the canonical rule existed.
// * `de_money_i64`, `de_opt_money_i64`, `de_vec_money_i64` and
//   `de_u64_flexible` are for fields whose string form is specified as
//   canonical decimal text. The spec-backed fields, with their sources:
//   - CPS-001 `money-model.json` (`format.a`, `checked.a/b`, `bounded.a/b`:
//     "signed int64 decimal string") and CPS-017 section 2.1 `signed` profile
//     (`minor-unit-vectors.json`): `format_amount.amount`,
//     `add_bounded.balance` and `add_bounded.delta`, and the elements of
//     `sum_saturating.values`, which are the same minor-unit amounts.
//   - CPS-004 `capacity-model.json` ("canonical decimal strings", `integer`
//     pattern `^(0|-?[1-9][0-9]{0,18})$`): every numeric `evaluate_capacity`
//     input (`balance`, `payee_balance`, `default_limit`, `limit_override`,
//     `expiry`, `now`, `reserved`, `amount`, `request_sum`).
//   - CPS-007 `reward-vectors.json` and `reward-boundary-vectors.json`:
//     `calculate_reward` `base`, `member_remaining`, `category_remaining` and
//     `budget_remaining`. Its `weight_bp`, `privacy_bp` and `quality_bp` are
//     JSON integers there, so they stay on `de_i64_flexible`.
//   - CPS-006 `controller-vector.schema.json` (`version` pattern): the policy
//     `version` and the prior state `policy_version`, as `u64`.
// * The CPS-011/012/014/015 preflight money strings are checked separately in
//   `preflight.rs` (`units`) and also require non-negative values.

pub(crate) fn de_i64_flexible<'de, D>(deserializer: D) -> Result<i64, D::Error>
where
    D: Deserializer<'de>,
{
    struct I64FlexibleVisitor;

    impl Visitor<'_> for I64FlexibleVisitor {
        type Value = i64;

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("a signed 64-bit integer or canonical decimal string")
        }

        fn visit_i64<E: de::Error>(self, v: i64) -> Result<Self::Value, E> {
            Ok(v)
        }

        fn visit_u64<E: de::Error>(self, v: u64) -> Result<Self::Value, E> {
            i64::try_from(v).map_err(|_| E::custom("integer exceeds i64::MAX"))
        }

        fn visit_str<E: de::Error>(self, v: &str) -> Result<Self::Value, E> {
            v.parse::<i64>()
                .map_err(|_| E::custom("invalid i64 decimal string"))
        }
    }

    deserializer.deserialize_any(I64FlexibleVisitor)
}

/// Optional form of [`de_i64_flexible`]: `null` is `None`.
pub(crate) fn de_opt_i64_flexible<'de, D>(deserializer: D) -> Result<Option<i64>, D::Error>
where
    D: Deserializer<'de>,
{
    struct OptI64FlexibleVisitor;

    impl<'de> Visitor<'de> for OptI64FlexibleVisitor {
        type Value = Option<i64>;

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("null, a signed 64-bit integer, or a decimal string")
        }

        fn visit_none<E: de::Error>(self) -> Result<Self::Value, E> {
            Ok(None)
        }

        fn visit_unit<E: de::Error>(self) -> Result<Self::Value, E> {
            Ok(None)
        }

        fn visit_some<D2: Deserializer<'de>>(self, d: D2) -> Result<Self::Value, D2::Error> {
            de_i64_flexible(d).map(Some)
        }

        fn visit_i64<E: de::Error>(self, v: i64) -> Result<Self::Value, E> {
            Ok(Some(v))
        }

        fn visit_u64<E: de::Error>(self, v: u64) -> Result<Self::Value, E> {
            i64::try_from(v)
                .map(Some)
                .map_err(|_| E::custom("integer exceeds i64::MAX"))
        }

        fn visit_str<E: de::Error>(self, v: &str) -> Result<Self::Value, E> {
            v.parse::<i64>()
                .map(Some)
                .map_err(|_| E::custom("invalid i64 decimal string"))
        }
    }

    deserializer.deserialize_option(OptI64FlexibleVisitor)
}

/// Signed minor-unit amount: a JSON integer or a canonical decimal string.
///
/// Used only for the fields listed under "Integer string forms" above.
fn de_money_i64<'de, D>(deserializer: D) -> Result<i64, D::Error>
where
    D: Deserializer<'de>,
{
    struct MoneyVisitor;

    impl Visitor<'_> for MoneyVisitor {
        type Value = i64;

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("a signed 64-bit integer or canonical decimal string")
        }

        fn visit_i64<E: de::Error>(self, v: i64) -> Result<Self::Value, E> {
            Ok(v)
        }

        fn visit_u64<E: de::Error>(self, v: u64) -> Result<Self::Value, E> {
            i64::try_from(v).map_err(|_| E::custom("integer exceeds i64::MAX"))
        }

        fn visit_str<E: de::Error>(self, v: &str) -> Result<Self::Value, E> {
            canonical_i64(v).ok_or_else(|| E::custom("invalid canonical i64 decimal string"))
        }
    }

    deserializer.deserialize_any(MoneyVisitor)
}

/// Optional form of [`de_money_i64`]: `null` is `None`.
fn de_opt_money_i64<'de, D>(deserializer: D) -> Result<Option<i64>, D::Error>
where
    D: Deserializer<'de>,
{
    struct OptMoneyVisitor;

    impl<'de> Visitor<'de> for OptMoneyVisitor {
        type Value = Option<i64>;

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("null, a signed 64-bit integer, or a canonical decimal string")
        }

        fn visit_none<E: de::Error>(self) -> Result<Self::Value, E> {
            Ok(None)
        }

        fn visit_unit<E: de::Error>(self) -> Result<Self::Value, E> {
            Ok(None)
        }

        fn visit_some<D2: Deserializer<'de>>(self, d: D2) -> Result<Self::Value, D2::Error> {
            de_money_i64(d).map(Some)
        }

        fn visit_i64<E: de::Error>(self, v: i64) -> Result<Self::Value, E> {
            Ok(Some(v))
        }

        fn visit_u64<E: de::Error>(self, v: u64) -> Result<Self::Value, E> {
            i64::try_from(v)
                .map(Some)
                .map_err(|_| E::custom("integer exceeds i64::MAX"))
        }

        fn visit_str<E: de::Error>(self, v: &str) -> Result<Self::Value, E> {
            canonical_i64(v)
                .map(Some)
                .ok_or_else(|| E::custom("invalid canonical i64 decimal string"))
        }
    }

    deserializer.deserialize_option(OptMoneyVisitor)
}

/// Array form of [`de_money_i64`].
fn de_vec_money_i64<'de, D>(deserializer: D) -> Result<Vec<i64>, D::Error>
where
    D: Deserializer<'de>,
{
    #[derive(Deserialize)]
    struct Item(#[serde(deserialize_with = "de_money_i64")] i64);

    struct VecVisitor;

    impl<'de> Visitor<'de> for VecVisitor {
        type Value = Vec<i64>;

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("an array of signed 64-bit integers or canonical decimal strings")
        }

        fn visit_seq<A: SeqAccess<'de>>(self, mut seq: A) -> Result<Self::Value, A::Error> {
            let mut out = Vec::new();
            while let Some(Item(v)) = seq.next_element()? {
                out.push(v);
            }
            Ok(out)
        }
    }

    deserializer.deserialize_seq(VecVisitor)
}

/// Controller policy version: a JSON integer or a canonical decimal string.
fn de_u64_flexible<'de, D>(deserializer: D) -> Result<u64, D::Error>
where
    D: Deserializer<'de>,
{
    struct U64FlexibleVisitor;

    impl Visitor<'_> for U64FlexibleVisitor {
        type Value = u64;

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("an unsigned 64-bit integer or canonical decimal string")
        }

        fn visit_u64<E: de::Error>(self, v: u64) -> Result<Self::Value, E> {
            Ok(v)
        }

        fn visit_i64<E: de::Error>(self, v: i64) -> Result<Self::Value, E> {
            u64::try_from(v).map_err(|_| E::custom("negative integer not allowed for u64"))
        }

        fn visit_str<E: de::Error>(self, v: &str) -> Result<Self::Value, E> {
            canonical_u64(v).ok_or_else(|| E::custom("invalid canonical u64 decimal string"))
        }
    }

    deserializer.deserialize_any(U64FlexibleVisitor)
}

/// Wire input for one category inside [`ControllerPolicyInput`].
#[derive(Debug, Clone, Deserialize)]
pub struct ControllerCategoryInput {
    /// Category identifier.
    pub id: String,
    /// Target metric value in basis points.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub target_bp: i64,
    /// Direction (`1` or `-1`).
    pub direction: i8,
    /// Proportional gain in basis points.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub gain_bp: i64,
    /// Inclusive lower weight bound in basis points.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub lower_bp: i64,
    /// Inclusive upper weight bound in basis points.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub upper_bp: i64,
    /// Guardrail signal names.
    #[serde(default)]
    pub guardrails: Vec<String>,
}

/// Wire input for [`circula_econ::controller::Policy`] supporting string `u64` versions.
#[derive(Debug, Clone, Deserialize)]
pub struct ControllerPolicyInput {
    /// Policy version (`u64` or decimal string up to `u64::MAX`).
    #[serde(deserialize_with = "de_u64_flexible")]
    pub version: u64,
    /// Global controller tuning parameters.
    pub tuning: Tuning,
    /// Categories sorted in ascending UTF-8 byte order.
    pub categories: Vec<ControllerCategoryInput>,
}

/// Wire input for [`circula_econ::controller::State`] supporting string `u64` versions.
#[derive(Debug, Clone, Deserialize)]
pub struct ControllerStateInput {
    /// Policy version (`u64` or decimal string up to `u64::MAX`).
    #[serde(deserialize_with = "de_u64_flexible")]
    pub policy_version: u64,
    /// Per-category controller memory.
    pub categories: BTreeMap<String, CategoryState>,
}

/// Wire input for [`circula_econ::controller::Snapshot`].
#[derive(Debug, Clone, Deserialize)]
pub struct ControllerSnapshotInput {
    /// Window end label.
    pub window_end: String,
    /// Per-category window observations.
    #[serde(default)]
    pub observed: BTreeMap<String, Observation>,
    /// Guardrail signal breach flags.
    #[serde(default)]
    pub breached: BTreeMap<String, bool>,
    /// Emergency pause flag.
    #[serde(default)]
    pub paused: bool,
}

/// Wire input for one activity event (preserving raw `kind` string for protocol error mapping).
#[derive(Debug, Clone, Deserialize)]
pub struct ActivityEventInput {
    /// Event kind (`"listing"`, `"purchase"`, or `"sale"`).
    pub kind: String,
    /// Acting member identifier.
    pub member: String,
    /// Counterparty identifier.
    #[serde(default)]
    pub counterparty: String,
    /// Listed or traded item identifier.
    pub item: String,
}

/// Wire input for an audit event supporting both `occurred_at_ms` and `occurred_at_unix_ms`.
#[derive(Debug, Clone, Deserialize)]
pub struct AuditEventInput {
    /// Hash of the preceding event (`""` for genesis).
    #[serde(default)]
    pub prev_hash: String,
    /// Event identifier.
    #[serde(default)]
    pub id: String,
    /// Network identifier (`""` for platform scope).
    #[serde(default)]
    pub network_id: String,
    /// 1-based monotonic sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub seq: i64,
    /// Event timestamp in Unix milliseconds.
    #[serde(alias = "occurred_at_unix_ms", deserialize_with = "de_i64_flexible")]
    pub occurred_at_ms: i64,
    /// Actor category.
    #[serde(default)]
    pub actor_type: String,
    /// Actor identifier.
    #[serde(default)]
    pub actor_id: String,
    /// Audit action verb.
    #[serde(default)]
    pub action: String,
    /// Target entity type.
    #[serde(default)]
    pub target_type: String,
    /// Target entity identifier.
    #[serde(default)]
    pub target_id: String,
    /// Request correlation identifier.
    #[serde(default)]
    pub request_id: String,
    /// Non-reversible idempotency reference.
    #[serde(default)]
    pub idem_ref: String,
    /// JSON summary before change.
    #[serde(default)]
    pub summary_before: String,
    /// JSON summary after change.
    #[serde(default)]
    pub summary_after: String,
    /// Recorded reason.
    #[serde(default)]
    pub reason: String,
    /// Member IDs concerned by the event.
    #[serde(default)]
    pub subject_ids: Vec<String>,
    /// Persisted chain hash (ignored by `audit_hash`, verified by `verify_audit_chain`).
    #[serde(default)]
    pub hash: String,
}

impl From<AuditEventInput> for AuditEventRecord {
    fn from(v: AuditEventInput) -> Self {
        Self {
            prev_hash: v.prev_hash,
            id: v.id,
            network_id: v.network_id,
            seq: v.seq,
            occurred_at_ms: v.occurred_at_ms,
            actor_type: v.actor_type,
            actor_id: v.actor_id,
            action: v.action,
            target_type: v.target_type,
            target_id: v.target_id,
            request_id: v.request_id,
            idem_ref: v.idem_ref,
            summary_before: v.summary_before,
            summary_after: v.summary_after,
            reason: v.reason,
            subject_ids: v.subject_ids,
            hash: v.hash,
        }
    }
}

/// Wire input for an expected audit chain head anchor.
#[derive(Debug, Clone, Deserialize)]
pub struct AuditHeadInput {
    /// Expected head sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub seq: i64,
    /// Expected head hash.
    pub hash: String,
}

/// Wire input for [`CheckpointPayload`] supporting flexible 64-bit integer encodings.
#[derive(Debug, Clone, Deserialize)]
pub struct CheckpointPayloadInput {
    /// Network identifier (`""` for platform scope).
    #[serde(default)]
    pub network_id: String,
    /// Audit chain head sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub audit_seq: i64,
    /// Audit chain head hash.
    #[serde(default)]
    pub audit_hash: String,
    /// Ledger sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub ledger_seq: i64,
    /// Monotonic backup/checkpoint sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub backup_seq: i64,
    /// Creation timestamp in Unix milliseconds.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub created_at_ms: i64,
}

impl From<CheckpointPayloadInput> for CheckpointPayload {
    fn from(v: CheckpointPayloadInput) -> Self {
        Self {
            network_id: v.network_id,
            audit_seq: v.audit_seq,
            audit_hash: v.audit_hash,
            ledger_seq: v.ledger_seq,
            backup_seq: v.backup_seq,
            created_at_ms: v.created_at_ms,
        }
    }
}

/// Wire input for [`SignedCheckpoint`].
#[derive(Debug, Clone, Deserialize)]
pub struct SignedCheckpointInput {
    /// Attested checkpoint payload.
    pub payload: CheckpointPayloadInput,
    /// Signer identifier.
    pub signer_id: String,
    /// 128-character hex-encoded Ed25519 signature.
    pub signature_hex: String,
}

/// Zeroizing, redacted UTF-8 secret string wrapper for manifest authentication keys.
///
/// Scrubs its heap buffer on drop ([`ZeroizeOnDrop`]) and prints `[REDACTED]` in
/// [`fmt::Debug`] so formatting an [`EvalRequest`] never prints raw HMAC keys.
#[derive(Clone, Zeroize, ZeroizeOnDrop)]
pub struct RedactedSecretString(Zeroizing<String>);

impl RedactedSecretString {
    /// Wraps `secret` in a zeroizing, redacted container.
    pub fn new(secret: String) -> Self {
        Self(Zeroizing::new(secret))
    }

    /// Exposes the underlying secret string slice.
    pub fn as_str(&self) -> &str {
        self.0.as_str()
    }

    /// Consumes the wrapper and moves its UTF-8 bytes into a zeroizing [`SecretBytes`].
    pub fn into_secret_bytes(mut self) -> SecretBytes {
        let raw = std::mem::take(&mut *self.0);
        SecretBytes::from_vec(raw.into_bytes())
    }
}

impl fmt::Debug for RedactedSecretString {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("[REDACTED]")
    }
}

impl<'de> Deserialize<'de> for RedactedSecretString {
    /// Accepts only a JSON string. Any other JSON type fails with the fixed text
    /// `expected a string`, which never echoes the offending value (the stock
    /// `String` deserializer would print it, for example a numeric key).
    fn deserialize<D>(deserializer: D) -> Result<Self, D::Error>
    where
        D: Deserializer<'de>,
    {
        const NOT_A_STRING: &str = "expected a string";

        struct SecretStringVisitor;

        impl Visitor<'_> for SecretStringVisitor {
            type Value = RedactedSecretString;

            fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str("a string")
            }

            fn visit_str<E: de::Error>(self, v: &str) -> Result<Self::Value, E> {
                Ok(RedactedSecretString::new(v.to_owned()))
            }

            fn visit_string<E: de::Error>(self, v: String) -> Result<Self::Value, E> {
                Ok(RedactedSecretString::new(v))
            }

            fn visit_bool<E: de::Error>(self, _: bool) -> Result<Self::Value, E> {
                Err(E::custom(NOT_A_STRING))
            }

            fn visit_i64<E: de::Error>(self, _: i64) -> Result<Self::Value, E> {
                Err(E::custom(NOT_A_STRING))
            }

            fn visit_u64<E: de::Error>(self, _: u64) -> Result<Self::Value, E> {
                Err(E::custom(NOT_A_STRING))
            }

            fn visit_i128<E: de::Error>(self, _: i128) -> Result<Self::Value, E> {
                Err(E::custom(NOT_A_STRING))
            }

            fn visit_u128<E: de::Error>(self, _: u128) -> Result<Self::Value, E> {
                Err(E::custom(NOT_A_STRING))
            }

            fn visit_f64<E: de::Error>(self, _: f64) -> Result<Self::Value, E> {
                Err(E::custom(NOT_A_STRING))
            }

            fn visit_bytes<E: de::Error>(self, _: &[u8]) -> Result<Self::Value, E> {
                Err(E::custom(NOT_A_STRING))
            }
        }

        // `deserialize_any` hands the visitor the JSON type, so the mismatch
        // above is reported with fixed text. `deserialize_string` would let the
        // deserializer build its own `invalid type: ..., expected a string`
        // error that quotes the value.
        deserializer.deserialize_any(SecretStringVisitor)
    }
}

/// Wire input for one joined reservation row in `reserved_outgoing` (CPS-004).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ReservationRowInput {
    /// Transaction owning network identifier.
    pub network_id: String,
    /// Account to be debited.
    pub payer_account_id: String,
    /// Member owning the joined payer account (`null` for a system account).
    #[serde(default)]
    pub payer_member_id: Option<String>,
    /// Transaction creator member identifier.
    pub created_by: String,
    /// Current transaction status.
    pub status: TxStatus,
    /// Transaction kind.
    pub kind: TxKind,
    /// Exclusive expiry in Unix milliseconds (`null` never matches SQL `expires_at > now_ms`).
    #[serde(default, deserialize_with = "de_opt_money_i64")]
    pub expires_at_ms: Option<i64>,
    /// Transaction amount in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub amount: i64,
}

impl fmt::Debug for ReservationRowInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("ReservationRowInput([REDACTED])")
    }
}

/// Period incentive budget transition command for `budget_step` (CPS-007).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum BudgetAction {
    /// Reserve `amount` units from remaining budget into `committed`.
    Reserve,
    /// Settle `amount` units from `committed` into `spent`.
    Settle,
    /// Release `amount` units from `committed` without spending them.
    Release,
}

/// Wire input for [`Budget`] accepting canonical decimal strings or JSON integers.
#[derive(Debug, Clone, Copy, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct BudgetInput {
    /// Total period budget limit in minor units.
    #[serde(deserialize_with = "de_money_i64")]
    pub limit: i64,
    /// Units currently committed (reserved).
    #[serde(deserialize_with = "de_money_i64")]
    pub committed: i64,
    /// Gross units already settled (spent).
    #[serde(deserialize_with = "de_money_i64")]
    pub spent: i64,
}

/// Wire input for CPS-002 §7.1 Go-compatible service idempotency payloads.
///
/// Redacts all fields in [`fmt::Debug`]. Parsed string fields are stored in
/// [`RedactedSecretString`] (scrubbed on drop), though `#[serde(untagged)]`
/// deserialization buffers intermediate values inside `serde` before variant
/// matching, so scrubbing of the deserialization buffer itself is not guaranteed.
#[derive(Clone, Deserialize)]
#[serde(untagged, deny_unknown_fields)]
pub enum ServicePayloadInput {
    /// A proposed trade (`ProposeInput`).
    Propose {
        /// Counterparty member identifier.
        #[serde(rename = "CounterpartyID")]
        counterparty_id: RedactedSecretString,
        /// Proposal direction (`"pay"` or `"request"`).
        #[serde(rename = "Direction")]
        direction: ServiceDirection,
        /// Positive minor units (`i64` or canonical decimal string).
        #[serde(rename = "Amount", deserialize_with = "de_money_i64")]
        amount: i64,
        /// Optional listing identifier (empty string if none).
        #[serde(rename = "ListingID")]
        listing_id: RedactedSecretString,
        /// Optional trade note (empty string if none).
        #[serde(rename = "Note")]
        note: RedactedSecretString,
    },
    /// Transaction reference (`TxRef`).
    TxRef {
        /// Referenced transaction identifier.
        #[serde(rename = "TxID")]
        tx_id: RedactedSecretString,
    },
    /// Administrative reversal (`ReverseInput`).
    Reverse {
        /// Original transaction identifier.
        #[serde(rename = "TxID")]
        tx_id: RedactedSecretString,
        /// Requested reversal minor units (`0` means all remaining).
        #[serde(rename = "Amount", deserialize_with = "de_money_i64")]
        amount: i64,
        /// Mandatory reversal reason.
        #[serde(rename = "Reason")]
        reason: RedactedSecretString,
    },
}

impl fmt::Debug for ServicePayloadInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("ServicePayloadInput([REDACTED])")
    }
}

impl ServicePayloadInput {
    fn into_service_payload(self) -> ServicePayload {
        match self {
            Self::Propose {
                counterparty_id,
                direction,
                amount,
                listing_id,
                note,
            } => ServicePayload::Propose {
                counterparty_id: counterparty_id.as_str().to_owned(),
                direction,
                amount,
                listing_id: listing_id.as_str().to_owned(),
                note: note.as_str().to_owned(),
            },
            Self::TxRef { tx_id } => ServicePayload::TxRef {
                tx_id: tx_id.as_str().to_owned(),
            },
            Self::Reverse {
                tx_id,
                amount,
                reason,
            } => ServicePayload::Reverse {
                tx_id: tx_id.as_str().to_owned(),
                amount,
                reason: reason.as_str().to_owned(),
            },
        }
    }
}

/// Wire input for `add_checked` (CPS-001).
#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct AddCheckedInput {
    /// First signed operand (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub a: i64,
    /// Second signed operand (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub b: i64,
}

/// Wire input for `reserved_outgoing` (CPS-004).
#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ReservedOutgoingInput {
    /// Owning network identifier to match.
    pub network_id: String,
    /// Payer account identifier to match.
    pub payer_account_id: String,
    /// Evaluation timestamp in Unix milliseconds (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub now_ms: i64,
    /// Joined transaction and payer-account rows from one consistent snapshot.
    pub rows: Vec<ReservationRowInput>,
}

/// Wire input for `budget_step` (CPS-007).
#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct BudgetStepInput {
    /// Current period budget state.
    pub budget: BudgetInput,
    /// Transition action (`"reserve"`, `"settle"`, or `"release"`).
    pub action: BudgetAction,
    /// Transition amount in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub amount: i64,
}

/// Wire input for `verify_rollback_anchor` (CPS-013).
#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VerifyRollbackAnchorInput {
    /// Candidate v2 backup manifest object.
    pub manifest: BackupManifest,
    /// Independently retained rollback anchor JSON object or raw JSON string.
    pub anchor: Value,
    /// Hex-encoded HMAC key bytes (mutually exclusive with `key_utf8`).
    #[serde(default)]
    pub key_hex: Option<RedactedSecretString>,
    /// UTF-8 HMAC key bytes (mutually exclusive with `key_hex`).
    #[serde(default)]
    pub key_utf8: Option<RedactedSecretString>,
}

/// Wire input for `service_payload_fingerprint` (CPS-002 §7.1).
#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ServicePayloadFingerprintInput {
    /// Go-compatible `ProposeInput`, `TxRef`, or `ReverseInput` payload object.
    pub payload: ServicePayloadInput,
}

/// Wire input for `audit_key_ref` (CPS-002 §7.1).
#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct AuditKeyRefInput {
    /// Caller-supplied idempotency key (redacted in `Debug` and zeroized on drop).
    pub key: RedactedSecretString,
}

/// Wire input for `negotiate_version` (CPS-017 §1.1).
#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct NegotiateVersionInput {
    /// Local node protocol version string (`"MAJOR.MINOR.PATCH"`).
    pub local: String,
    /// Remote peer protocol version string (`"MAJOR.MINOR.PATCH"`).
    pub peer: String,
}

/// Tagged JSON protocol evaluation request.
#[derive(Debug, Clone, Deserialize)]
#[serde(tag = "op", rename_all = "snake_case")]
pub enum EvalRequest {
    /// CPS-010 / SEC-026 activity signal preflight on trusted facts, without writes.
    SignalPreflight(preflight::SignalInput),
    /// CPS-011 financial gate on trusted facts, without ledger writes.
    DualControlPreflight(preflight::DualControlInput),
    /// CPS-012 fresh dispute decision on trusted facts, without ledger writes.
    DisputePreflight(preflight::DisputeInput),
    /// CPS-014 export admission, quota and snapshot recheck on trusted facts,
    /// or live download reauthorization, without writes.
    ExportPreflight(preflight::ExportInput),
    /// CPS-015 network access preflight on trusted facts, without writes.
    NetworkAccessPreflight(preflight::NetworkAccessInput),
    /// CPS-001: parse a decimal amount string into signed 64-bit integer minor units.
    ParseAmount {
        /// Decimal amount text.
        text: String,
        /// Currency decimal precision (`0..=4`).
        #[serde(deserialize_with = "de_i64_flexible")]
        decimals: i64,
    },
    /// CPS-001: format signed 64-bit integer minor units into a decimal string.
    FormatAmount {
        /// Signed integer minor units (`i64` or decimal string).
        #[serde(alias = "a", alias = "value", deserialize_with = "de_money_i64")]
        amount: i64,
        /// Currency decimal precision (`0..=4`).
        #[serde(deserialize_with = "de_i64_flexible")]
        decimals: i64,
    },
    /// CPS-001: checked 64-bit signed integer addition (`a + b` without wrapping).
    AddChecked(AddCheckedInput),
    /// CPS-001: checked addition bounded to `[-MAX_BALANCE, MAX_BALANCE]`.
    AddBounded {
        /// Current balance (`i64` or decimal string).
        #[serde(alias = "a", deserialize_with = "de_money_i64")]
        balance: i64,
        /// Signed delta (`i64` or decimal string).
        #[serde(alias = "b", deserialize_with = "de_money_i64")]
        delta: i64,
    },
    /// CPS-001: exact `i128` sum clamped to `[i64::MIN, i64::MAX]` at completion.
    SumSaturating {
        /// Signed 64-bit values (integers or decimal strings).
        #[serde(deserialize_with = "de_vec_money_i64")]
        values: Vec<i64>,
    },
    /// CPS-003: apply a transaction command to a transaction status.
    NextTxStatus {
        /// Current transaction status.
        from: TxStatus,
        /// Command to apply.
        #[serde(alias = "cmd")]
        command: TxCommand,
    },
    /// CPS-003: apply a dispute command to a dispute status.
    NextDisputeStatus {
        /// Current dispute status.
        from: DisputeStatus,
        /// Command to apply.
        #[serde(alias = "cmd")]
        command: DisputeCommand,
    },
    /// CPS-003: validate a DOM-003 membership status transition.
    CheckMemberTransition {
        /// Current membership status.
        from: MemberStatus,
        /// Target membership status.
        to: MemberStatus,
    },
    /// CPS-004: evaluate the portable capacity profile.
    EvaluateCapacity {
        /// Payer current balance.
        #[serde(deserialize_with = "de_money_i64")]
        balance: i64,
        /// Payee current balance.
        #[serde(default, deserialize_with = "de_money_i64")]
        payee_balance: i64,
        /// Network default credit limit magnitude.
        #[serde(deserialize_with = "de_money_i64")]
        default_limit: i64,
        /// Optional credit limit override.
        #[serde(default, alias = "override", deserialize_with = "de_opt_money_i64")]
        limit_override: Option<i64>,
        /// Optional override expiry tick.
        #[serde(default, deserialize_with = "de_opt_money_i64")]
        expiry: Option<i64>,
        /// Current evaluation tick.
        #[serde(default, deserialize_with = "de_money_i64")]
        now: i64,
        /// Sum of active outgoing reservations on payer.
        #[serde(default, deserialize_with = "de_money_i64")]
        reserved: i64,
        /// Transfer amount (must be positive).
        #[serde(deserialize_with = "de_money_i64")]
        amount: i64,
        /// Sum of open requests from the same proposer to this payer.
        #[serde(default, deserialize_with = "de_money_i64")]
        request_sum: i64,
        /// Proposal direction (`"pay"` or `"request"`).
        direction: ProposalDirection,
        /// Whether the payer is the network system account.
        #[serde(default)]
        system: bool,
    },
    /// CPS-006: evaluate one closed adaptive-controller window and compute `econ.input.v2` hash.
    ControllerStep {
        /// Versioned controller policy.
        policy: ControllerPolicyInput,
        /// Prior persisted controller state.
        prior: ControllerStateInput,
        /// Closed window observation snapshot.
        snapshot: ControllerSnapshotInput,
    },
    /// CPS-007: compute exact floor reward and binding cap precedence.
    CalculateReward {
        /// Non-negative base amount.
        #[serde(deserialize_with = "de_money_i64")]
        base: i64,
        /// Category weight multiplier in basis points.
        #[serde(deserialize_with = "de_i64_flexible")]
        weight_bp: i64,
        /// Privacy multiplier in basis points.
        #[serde(deserialize_with = "de_i64_flexible")]
        privacy_bp: i64,
        /// Quality multiplier in basis points.
        #[serde(deserialize_with = "de_i64_flexible")]
        quality_bp: i64,
        /// Remaining member allowance.
        #[serde(deserialize_with = "de_money_i64")]
        member_remaining: i64,
        /// Remaining category allowance.
        #[serde(deserialize_with = "de_money_i64")]
        category_remaining: i64,
        /// Remaining period budget allowance.
        #[serde(deserialize_with = "de_money_i64")]
        budget_remaining: i64,
    },
    /// CPS-005: score member activity under an explicit activity policy.
    ScoreActivity {
        /// Owner-supplied activity weighting policy.
        policy: ActivityPolicy,
        /// Member identifier to score.
        member: String,
        /// Time-ordered activity events.
        events: Vec<ActivityEventInput>,
    },
    /// CPS-013: compute the canonical SHA-256 hash of a single audit event.
    AuditHash {
        /// Audit event record.
        event: AuditEventInput,
    },
    /// CPS-013: verify an ordered audit event chain against an optional recorded head.
    VerifyAuditChain {
        /// Ordered audit events.
        events: Vec<AuditEventInput>,
        /// Optional recorded audit head anchor.
        #[serde(default)]
        head: Option<AuditHeadInput>,
        /// Skip `audit_heads` check ONLY for pre-migration-0002 schema v1 databases (SA-13).
        /// Defaults to `false` (fail-closed).
        #[serde(default)]
        legacy_without_head: bool,
    },
    /// OPS-017 / SEC-028: verify a v2 canonical JSON HMAC-SHA256 backup manifest.
    VerifyManifestV2 {
        /// Parsed backup manifest object.
        manifest: BackupManifest,
        /// Hex-encoded HMAC key bytes (mutually exclusive with `key_utf8`).
        #[serde(default)]
        key_hex: Option<RedactedSecretString>,
        /// UTF-8 HMAC key bytes (mutually exclusive with `key_hex`).
        #[serde(default)]
        key_utf8: Option<RedactedSecretString>,
    },
    /// Verify a domain-separated Ed25519 signed checkpoint using strict verification.
    VerifyCheckpointEd25519 {
        /// 64-character hex-encoded Ed25519 verifying key.
        public_key_hex: String,
        /// Optional expected signer ID (when present, must match `checkpoint.signer_id`).
        #[serde(default)]
        expected_signer_id: Option<String>,
        /// Signed checkpoint envelope.
        checkpoint: SignedCheckpointInput,
    },
    /// CPS-013: validate an off-host audit-anchor v2 (or legacy v1) document and optional HMAC.
    VerifyAnchorV2 {
        /// Audit anchor JSON object or raw JSON string.
        anchor: Value,
        /// Optional hex-encoded HMAC-SHA256 key (redacted in `Debug` and zeroized on drop).
        #[serde(default)]
        key_hex: Option<RedactedSecretString>,
    },
    /// CPS-013 / OPS-019: inspect a hex-encoded `CIRCBK1` encrypted backup container header.
    InspectCircbk1Header {
        /// Hex-encoded header bytes (at least 36 bytes / 72 hex characters).
        header_hex: String,
    },
    /// CPS-004: compute `ReservedOutgoing` over joined snapshot rows matching Go SQL semantics.
    ReservedOutgoing(ReservedOutgoingInput),
    /// CPS-007: apply one period incentive budget transition (`reserve`, `settle`, or `release`).
    BudgetStep(BudgetStepInput),
    /// CPS-013: authenticate a v2 backup manifest against a signed rollback anchor v1.
    VerifyRollbackAnchor(VerifyRollbackAnchorInput),
    /// CPS-002 §7.1: compute the Go-compatible SHA-256 fingerprint of a service command payload.
    ServicePayloadFingerprint(ServicePayloadFingerprintInput),
    /// CPS-002 §7.1: compute the non-reversible 16-hex-character audit reference for an idempotency key.
    AuditKeyRef(AuditKeyRefInput),
    /// CPS-017 §1.1: parse and negotiate wire-compatible SemVer protocol versions.
    NegotiateVersion(NegotiateVersionInput),
    /// CPS-002 §9.1: offline verification of ledger snapshot checks 1–5.
    VerifySnapshot(offline::VerifySnapshotInput),
    /// CPS-013 §4.1: authenticate an audit anchor and cross-check against live audit chains.
    VerifyAnchorAgainstChains(offline::VerifyAnchorAgainstChainsInput),
    /// CPS-013 §6.3: verify an M-of-N threshold Ed25519 quorum checkpoint.
    VerifyCheckpointQuorum(offline::VerifyCheckpointQuorumInput),
    /// CPS-013 §6.4(4): verify a single-signer Ed25519 checkpoint against a live audit chain and ledger seq.
    VerifyCheckpointAgainstAuditChain(offline::VerifyCheckpointAgainstAuditChainInput),
    /// CPS-013 §6.4(4): verify an M-of-N quorum checkpoint against a live audit chain and ledger seq.
    VerifyQuorumCheckpointAgainstAuditChain(offline::VerifyQuorumCheckpointAgainstAuditChainInput),
    /// CPS-013 §6.4(5): verify monotonic non-rollback progression between two authenticated checkpoint payloads.
    VerifyCheckpointProgression(offline::VerifyCheckpointProgressionInput),
}

#[derive(Serialize)]
struct ReservedOutgoingOutput {
    reserved: String,
}

#[derive(Serialize)]
struct BudgetStepOutput {
    limit: String,
    committed: String,
    spent: String,
    valid: bool,
    remaining: String,
}

#[derive(Serialize)]
struct RollbackVerifyOutput {
    valid: bool,
    backup_seq: i64,
    schema_version: i32,
}

#[derive(Serialize)]
struct ServicePayloadFingerprintOutput {
    sha256: String,
}

#[derive(Serialize)]
struct AuditKeyRefOutput {
    key_ref: String,
}

#[derive(Serialize)]
struct NegotiateVersionOutput {
    compatible: bool,
    version: String,
    major: u16,
    minor: u16,
    patch: u16,
}

#[derive(Serialize)]
struct ParseAmountOutput {
    value: String,
}

#[derive(Serialize)]
struct FormatAmountOutput {
    formatted: String,
}

#[derive(Serialize)]
struct AddBoundedOutput {
    ok: bool,
    value: String,
}

#[derive(Serialize)]
struct SumSaturatingOutput {
    value: String,
}

#[derive(Serialize)]
struct NextTxStatusOutput {
    status: TxStatus,
    is_terminal: bool,
    is_posted: bool,
}

#[derive(Serialize)]
struct NextDisputeStatusOutput {
    status: DisputeStatus,
    is_terminal: bool,
}

#[derive(Serialize)]
struct MemberTransitionOutput {
    allowed: bool,
    to: MemberStatus,
    account_state: AccountState,
}

#[derive(Serialize)]
struct CapacityOutput {
    limit: String,
    available: String,
    need: String,
    proposal: bool,
    posting: PostingOutcome,
}

#[derive(Serialize)]
struct ControllerStateOutput {
    policy_version: String,
    categories: BTreeMap<String, CategoryState>,
}

#[derive(Serialize)]
struct ControllerStepOutput {
    policy_version: String,
    window_end: String,
    input_hash: String,
    decisions: Vec<Decision>,
    next: ControllerStateOutput,
}

#[derive(Serialize)]
struct RewardOutput {
    amount: String,
    uncapped: String,
    binding: Binding,
    denied: bool,
}

#[derive(Serialize)]
struct ActivityOutput {
    breakdown: ScoreBreakdown,
}

#[derive(Serialize)]
struct AuditHashOutput {
    hash: String,
}

#[derive(Serialize)]
struct AuditChainOutput {
    valid: bool,
    events_checked: u64,
    last_seq: i64,
    last_hash: String,
    findings: Vec<AuditFinding>,
    finding_messages: Vec<String>,
}

#[derive(Serialize)]
struct ManifestVerifyOutput {
    valid: bool,
    hmac_version: i32,
}

#[derive(Serialize)]
struct CheckpointVerifyOutput {
    valid: bool,
    signer_id: String,
    public_key_hex: String,
}

#[derive(Serialize)]
struct AnchorVerifyOutput {
    version: u32,
    db_id: String,
    network_count: usize,
    platform_seq: Option<i64>,
    auth_status: AnchorAuthStatus,
}

#[derive(Serialize)]
struct Circbk1HeaderOutput {
    magic: &'static str,
    kdf: u8,
    kdf_name: &'static str,
    chunk_size: u32,
    salt_hex: String,
    nonce_prefix_hex: String,
}

fn decode_hex_bytes(input: &str) -> Result<Vec<u8>, &'static str> {
    let bytes = input.as_bytes();
    if bytes.len() % 2 != 0 {
        return Err("hex string must have an even length");
    }
    let mut out = Vec::with_capacity(bytes.len() / 2);
    let nibble = |b: u8| -> Option<u8> {
        match b {
            b'0'..=b'9' => Some(b - b'0'),
            b'a'..=b'f' => Some(b - b'a' + 10),
            b'A'..=b'F' => Some(b - b'A' + 10),
            _ => None,
        }
    };
    let mut i = 0;
    while i < bytes.len() {
        let hi = nibble(bytes[i]).ok_or("invalid hexadecimal character")?;
        let lo = nibble(bytes[i + 1]).ok_or("invalid hexadecimal character")?;
        out.push((hi << 4) | lo);
        i += 2;
    }
    Ok(out)
}

fn encode_hex_lower(bytes: &[u8]) -> String {
    const HEX: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(bytes.len() * 2);
    for &b in bytes {
        out.push(HEX[(b >> 4) as usize] as char);
        out.push(HEX[(b & 0x0f) as usize] as char);
    }
    out
}

fn money_error_to_eval(err: MoneyError) -> EvalError {
    EvalError::with_field_detail(err.code(), err.field(), err.detail(), err.to_string())
}

fn controller_error_to_eval(err: ControllerError) -> EvalError {
    let code = match err {
        ControllerError::InvalidPolicy => "invalid_policy",
        ControllerError::StalePolicy => "stale_policy",
        ControllerError::InvalidState => "invalid_state",
        ControllerError::InvalidSnapshot => "invalid_snapshot",
        ControllerError::Overflow => "overflow",
    };
    EvalError::new(code, err.to_string())
}

fn manifest_error_to_eval(err: ManifestError) -> EvalError {
    let code = match err {
        ManifestError::InvalidJson(_) => "invalid_json",
        ManifestError::UnsupportedFormat(_) => "unsupported_format",
        ManifestError::UnsupportedHmacVersion(_) => "unsupported_hmac_version",
        ManifestError::InvalidTimestamp => "invalid_timestamp",
        ManifestError::EmptyKey => "empty_key",
        ManifestError::MissingSignature => "missing_signature",
        ManifestError::InvalidSignature => "invalid_signature",
    };
    // `InvalidJson` carries serde text that quotes the offending value.
    let message = match err {
        ManifestError::InvalidJson(_) => "invalid manifest JSON".to_string(),
        _ => err.to_string(),
    };
    EvalError::new(code, message)
}

fn checkpoint_error_to_eval(err: CheckpointError) -> EvalError {
    let code = match err {
        CheckpointError::EmptySignerId => "empty_signer_id",
        CheckpointError::InvalidPublicKey => "invalid_public_key",
        CheckpointError::InvalidSignatureEncoding => "invalid_signature_encoding",
        CheckpointError::SignerIdMismatch { .. } => "signer_id_mismatch",
        CheckpointError::UnknownSigner(_) => "unknown_signer",
        CheckpointError::InvalidSignature => "invalid_signature",
        CheckpointError::PayloadMismatch => "payload_mismatch",
        CheckpointError::DuplicateTrustedSigner(_) => "duplicate_trusted_signer",
    };
    EvalError::new(code, err.to_string())
}

fn anchor_error_to_eval(err: AnchorError) -> EvalError {
    let code = match err {
        AnchorError::InvalidJson(_) => "invalid_json",
        AnchorError::UnsupportedVersion(_) => "unsupported_version",
        AnchorError::V1HasPlatform => "v1_has_platform",
        AnchorError::V2MissingPlatform => "v2_missing_platform",
        AnchorError::InvalidPlatformCheckpoint => "invalid_platform_checkpoint",
        AnchorError::InvalidNetworkCheckpoint => "invalid_network_checkpoint",
        AnchorError::DuplicateNetwork(_) => "duplicate_network",
        AnchorError::V2MissingDbId => "v2_missing_db_id",
        AnchorError::EmptyKey => "empty_key",
        AnchorError::MacMismatch => "mac_mismatch",
    };
    // `InvalidJson` carries serde text that quotes the offending value, such as
    // a key placed in the wrong anchor field.
    let message = match err {
        AnchorError::InvalidJson(_) => "invalid audit anchor JSON".to_string(),
        _ => err.to_string(),
    };
    EvalError::new(code, message)
}

fn backup_error_to_eval(err: BackupError) -> EvalError {
    let code = match err {
        BackupError::NotEncrypted => "not_encrypted",
        BackupError::InvalidHeader(_) => "invalid_header",
        BackupError::BlankSecret => "blank_secret",
        BackupError::WrongKey => "wrong_key",
        BackupError::Truncated => "truncated",
        BackupError::TrailingData => "trailing_data",
        BackupError::ChunkOverflow => "chunk_overflow",
        BackupError::UnsupportedKdf(_) => "unsupported_kdf",
        BackupError::CryptoError => "crypto_error",
    };
    EvalError::new(code, err.to_string())
}

fn rollback_error_to_eval(err: RollbackError) -> EvalError {
    let code = match err {
        RollbackError::InvalidManifest => "invalid_manifest",
        RollbackError::InvalidAnchor => "invalid_anchor",
        RollbackError::Rollback => "rollback",
        RollbackError::Equivocation => "equivocation",
    };
    EvalError::new(code, err.to_string())
}

fn replay_error_to_eval(err: ReplayError) -> EvalError {
    match err {
        ReplayError::EmptyKey => {
            EvalError::new("idempotency-key-required", "idempotency key required")
        }
        ReplayError::KeyTooLong { .. } => EvalError::new(
            "validation-failed",
            "idempotency key exceeds maximum length of 255 bytes",
        ),
        ReplayError::EmptyOperation => EvalError::new(
            "validation-failed",
            "idempotency operation must not be empty",
        ),
        ReplayError::InvalidFingerprintHex => {
            EvalError::new("validation-failed", "invalid hex idempotency fingerprint")
        }
        ReplayError::PayloadMismatch => EvalError::new(
            "idempotency-key-reused",
            "idempotency key reused with a different request",
        ),
    }
}

fn budget_error_to_eval(err: BudgetError) -> EvalError {
    EvalError::new(err.as_str(), err.to_string())
}

/// Evaluates a parsed [`EvalRequest`] deterministically and returns an [`EvalResponse`].
pub fn eval_request(req: EvalRequest) -> EvalResponse {
    match req {
        EvalRequest::SignalPreflight(input) => input.evaluate(),
        EvalRequest::DualControlPreflight(input) => input.evaluate(),
        EvalRequest::DisputePreflight(input) => input.evaluate(),
        EvalRequest::ExportPreflight(input) => input.evaluate(),
        EvalRequest::NetworkAccessPreflight(input) => input.evaluate(),
        EvalRequest::ParseAmount { text, decimals } => {
            let Ok(dec_u8) = u8::try_from(decimals) else {
                return EvalResponse::failure(money_error_to_eval(MoneyError::DecimalsOutOfRange));
            };
            match parse_amount(&text, dec_u8) {
                Ok(v) => EvalResponse::success(ParseAmountOutput {
                    value: v.to_string(),
                }),
                Err(e) => EvalResponse::failure(money_error_to_eval(e)),
            }
        }

        EvalRequest::FormatAmount { amount, decimals } => {
            if decimals < 0 || decimals > i64::from(MAX_DECIMALS) {
                return EvalResponse::failure(money_error_to_eval(MoneyError::DecimalsOutOfRange));
            }
            let formatted = format_amount(amount, decimals as u8);
            EvalResponse::success(FormatAmountOutput { formatted })
        }

        EvalRequest::AddChecked(AddCheckedInput { a, b }) => match add_checked(a, b) {
            Some(v) => EvalResponse::success(AddBoundedOutput {
                ok: true,
                value: v.to_string(),
            }),
            None => EvalResponse::success(AddBoundedOutput {
                ok: false,
                value: "0".to_string(),
            }),
        },

        EvalRequest::AddBounded { balance, delta } => match add_bounded(balance, delta) {
            Some(v) => EvalResponse::success(AddBoundedOutput {
                ok: true,
                value: v.to_string(),
            }),
            None => EvalResponse::success(AddBoundedOutput {
                ok: false,
                value: "0".to_string(),
            }),
        },

        EvalRequest::SumSaturating { values } => {
            let total = sum_saturating(&values);
            EvalResponse::success(SumSaturatingOutput {
                value: total.to_string(),
            })
        }

        EvalRequest::NextTxStatus { from, command } => match next_tx_status(from, command) {
            Ok(status) => EvalResponse::success(NextTxStatusOutput {
                status,
                is_terminal: status.is_terminal(),
                is_posted: status.is_posted(),
            }),
            Err(e) => EvalResponse::failure(EvalError::new(e.code(), e.to_string())),
        },

        EvalRequest::NextDisputeStatus { from, command } => {
            match next_dispute_status(from, command) {
                Ok(status) => EvalResponse::success(NextDisputeStatusOutput {
                    status,
                    is_terminal: status.is_terminal(),
                }),
                Err(e) => EvalResponse::failure(EvalError::new(e.code(), e.to_string())),
            }
        }

        EvalRequest::CheckMemberTransition { from, to } => {
            match check_member_transition(from, to) {
                Ok(()) => EvalResponse::success(MemberTransitionOutput {
                    allowed: true,
                    to,
                    account_state: account_state_for(to),
                }),
                Err(e) => EvalResponse::failure(EvalError::new(e.code(), e.to_string())),
            }
        }

        EvalRequest::EvaluateCapacity {
            balance,
            payee_balance,
            default_limit,
            limit_override,
            expiry,
            now,
            reserved,
            amount,
            request_sum,
            direction,
            system,
        } => {
            let input = CapacityProfileInput {
                balance,
                payee_balance,
                default_limit,
                limit_override,
                expiry,
                now,
                reserved,
                amount,
                request_sum,
                direction,
                system,
            };
            match evaluate_capacity_profile(&input) {
                Ok(out) => EvalResponse::success(CapacityOutput {
                    limit: out.limit.to_string(),
                    available: out.available.to_string(),
                    need: out.need.to_string(),
                    proposal: out.proposal,
                    posting: out.posting,
                }),
                Err(e) => EvalResponse::failure(EvalError::new("capacity_error", e.to_string())),
            }
        }

        EvalRequest::ControllerStep {
            policy,
            prior,
            snapshot,
        } => {
            let mut categories = Vec::with_capacity(policy.categories.len());
            for c in policy.categories {
                let Some(dir) = Direction::from_i8(c.direction) else {
                    return EvalResponse::failure(controller_error_to_eval(
                        ControllerError::InvalidPolicy,
                    ));
                };
                categories.push(CategoryPolicy {
                    id: c.id,
                    target_bp: c.target_bp,
                    direction: dir,
                    gain_bp: c.gain_bp,
                    lower_bp: c.lower_bp,
                    upper_bp: c.upper_bp,
                    guardrails: c.guardrails,
                });
            }
            let policy = Policy {
                version: policy.version,
                tuning: policy.tuning,
                categories,
            };
            let prior = State {
                policy_version: prior.policy_version,
                categories: prior.categories,
            };
            let snapshot = Snapshot {
                window_end: snapshot.window_end,
                observed: snapshot.observed,
                breached: snapshot.breached,
                paused: snapshot.paused,
            };
            match controller_step_fn(&policy, &prior, &snapshot) {
                Ok(res) => EvalResponse::success(ControllerStepOutput {
                    policy_version: res.policy_version.to_string(),
                    window_end: res.window_end,
                    input_hash: res.input_hash,
                    decisions: res.decisions,
                    next: ControllerStateOutput {
                        policy_version: res.next.policy_version.to_string(),
                        categories: res.next.categories,
                    },
                }),
                Err(e) => EvalResponse::failure(controller_error_to_eval(e)),
            }
        }

        EvalRequest::CalculateReward {
            base,
            weight_bp,
            privacy_bp,
            quality_bp,
            member_remaining,
            category_remaining,
            budget_remaining,
        } => {
            let input = RewardInput {
                base,
                weight_bp,
                privacy_bp,
                quality_bp,
                member_remaining,
                category_remaining,
                budget_remaining,
            };
            match compute_reward(input) {
                Ok(res) => EvalResponse::success(RewardOutput {
                    amount: res.amount.to_string(),
                    uncapped: res.uncapped.to_string(),
                    binding: res.binding,
                    denied: res.denied(),
                }),
                Err(e) => EvalResponse::failure(EvalError::new(e.as_str(), e.to_string())),
            }
        }

        EvalRequest::ScoreActivity {
            policy,
            member,
            events,
        } => {
            if let Err(pe) = policy.validate() {
                return EvalResponse::failure(EvalError::with_field_detail(
                    "policy",
                    pe.field,
                    pe.reason,
                    pe.to_string(),
                ));
            }
            if member.is_empty() {
                let err = ActivityError::InvalidEvent {
                    index: None,
                    reason: "scored member is empty",
                };
                return EvalResponse::failure(EvalError::new("invalid_event", err.to_string()));
            }
            let mut typed_events = Vec::with_capacity(events.len());
            for (idx, ev) in events.into_iter().enumerate() {
                let kind = match ev.kind.as_str() {
                    "listing" => ActivityKind::Listing,
                    "purchase" => ActivityKind::Purchase,
                    "sale" => ActivityKind::Sale,
                    other => {
                        return EvalResponse::failure(EvalError::new(
                            "invalid_event",
                            format!(
                                "econ: invalid activity event: event {idx}: unknown kind {other:?}"
                            ),
                        ));
                    }
                };
                typed_events.push(ActivityEvent {
                    kind,
                    member: ev.member,
                    counterparty: ev.counterparty,
                    item: ev.item,
                });
            }
            match score_activity_fn(&policy, &member, &typed_events) {
                Ok(breakdown) => EvalResponse::success(ActivityOutput { breakdown }),
                Err(ActivityError::InvalidPolicy(pe)) => EvalResponse::failure(
                    EvalError::with_field_detail("policy", pe.field, pe.reason, pe.to_string()),
                ),
                Err(err @ ActivityError::InvalidEvent { .. }) => {
                    EvalResponse::failure(EvalError::new("invalid_event", err.to_string()))
                }
                Err(err @ ActivityError::Overflow) => {
                    EvalResponse::failure(EvalError::new("overflow", err.to_string()))
                }
            }
        }

        EvalRequest::AuditHash { event } => {
            let record = AuditEventRecord::from(event);
            EvalResponse::success(AuditHashOutput {
                hash: audit_hash(&record),
            })
        }

        EvalRequest::VerifyAuditChain {
            events,
            head,
            legacy_without_head,
        } => {
            let records: Vec<AuditEventRecord> =
                events.into_iter().map(AuditEventRecord::from).collect();
            let head_ref = head.as_ref().map(|h| (h.seq, h.hash.as_str()));
            let report = verify_audit_chain_with_options(
                &records,
                head_ref,
                AuditVerifyOptions {
                    legacy_audit_without_head: legacy_without_head,
                },
            );
            let finding_messages: Vec<String> =
                report.findings.iter().map(ToString::to_string).collect();
            EvalResponse::success(AuditChainOutput {
                valid: report.is_valid(),
                events_checked: report.events_checked,
                last_seq: report.last_seq,
                last_hash: report.last_hash,
                findings: report.findings,
                finding_messages,
            })
        }

        EvalRequest::VerifyManifestV2 {
            manifest,
            key_hex,
            key_utf8,
        } => {
            let key = match (key_hex, key_utf8) {
                (Some(hex_str), None) => match SecretBytes::from_hex(hex_str.as_str()) {
                    Ok(k) => k,
                    Err(e) => {
                        return EvalResponse::failure(EvalError::new("invalid_key", e.to_string()))
                    }
                },
                (None, Some(utf8)) => utf8.into_secret_bytes(),
                _ => {
                    return EvalResponse::failure(EvalError::new(
                        "invalid_request",
                        "exactly one of key_hex or key_utf8 must be supplied",
                    ));
                }
            };
            if manifest.format != MANIFEST_FORMAT {
                return EvalResponse::failure(manifest_error_to_eval(
                    ManifestError::UnsupportedFormat(manifest.format),
                ));
            }
            if manifest.hmac_version != MANIFEST_HMAC_VERSION_V2 {
                return EvalResponse::failure(manifest_error_to_eval(
                    ManifestError::UnsupportedHmacVersion(manifest.hmac_version),
                ));
            }
            match verify_manifest_auth(&manifest, Some(&key)) {
                Ok(ManifestAuthStatus::Authenticated {
                    version: ManifestHmacVersion::V2,
                }) => EvalResponse::success(ManifestVerifyOutput {
                    valid: true,
                    hmac_version: MANIFEST_HMAC_VERSION_V2,
                }),
                Ok(_) => EvalResponse::failure(manifest_error_to_eval(
                    ManifestError::UnsupportedHmacVersion(manifest.hmac_version),
                )),
                Err(e) => EvalResponse::failure(manifest_error_to_eval(e)),
            }
        }

        EvalRequest::VerifyCheckpointEd25519 {
            public_key_hex,
            expected_signer_id,
            checkpoint,
        } => {
            let pk = match Ed25519PublicKey::from_hex(&public_key_hex) {
                Ok(pk) => pk,
                Err(e) => return EvalResponse::failure(checkpoint_error_to_eval(e)),
            };
            let signed = SignedCheckpoint {
                payload: CheckpointPayload::from(checkpoint.payload),
                signer_id: checkpoint.signer_id,
                signature_hex: checkpoint.signature_hex,
            };
            let verifier = match expected_signer_id {
                Some(expected_id) => {
                    match Ed25519CheckpointVerifier::with_signer_id(pk, expected_id) {
                        Ok(v) => v,
                        Err(e) => return EvalResponse::failure(checkpoint_error_to_eval(e)),
                    }
                }
                None => {
                    if signed.signer_id.is_empty() {
                        return EvalResponse::failure(checkpoint_error_to_eval(
                            CheckpointError::EmptySignerId,
                        ));
                    }
                    Ed25519CheckpointVerifier::any_signer_id(pk)
                }
            };
            match verifier.verify_checkpoint(&signed) {
                Ok(()) => {
                    if let Err(e) = validate_payload_invariants(&signed.payload) {
                        return EvalResponse::failure(EvalError::new(
                            "invalid_payload",
                            e.to_string(),
                        ));
                    }
                    EvalResponse::success(CheckpointVerifyOutput {
                        valid: true,
                        signer_id: signed.signer_id,
                        public_key_hex: pk.to_hex(),
                    })
                }
                Err(e) => EvalResponse::failure(checkpoint_error_to_eval(e)),
            }
        }

        EvalRequest::VerifyAnchorV2 { anchor, key_hex } => {
            let json_bytes = match anchor {
                Value::String(s) => s.into_bytes(),
                other => match serde_json::to_vec(&other) {
                    Ok(b) => b,
                    Err(_) => {
                        return EvalResponse::failure(EvalError::new(
                            "invalid_json",
                            "invalid audit anchor JSON",
                        ))
                    }
                },
            };
            let key_opt = match key_hex {
                Some(hex_str) => match SecretBytes::from_hex(hex_str.as_str()) {
                    Ok(k) => Some(k),
                    Err(e) => {
                        return EvalResponse::failure(EvalError::new("invalid_key", e.to_string()))
                    }
                },
                None => None,
            };
            let res = verify_anchor_json(
                &json_bytes,
                key_opt.as_ref().map(SecretBytes::expose_secret),
            );
            // Explicitly drop and zeroize decoded key bytes before returning.
            drop(key_opt);
            match res {
                Ok((parsed, auth_status)) => EvalResponse::success(AnchorVerifyOutput {
                    version: parsed.version,
                    db_id: parsed.db_id,
                    network_count: parsed.networks.len(),
                    platform_seq: parsed.platform.as_ref().map(|p| p.seq),
                    auth_status,
                }),
                Err(e) => EvalResponse::failure(anchor_error_to_eval(e)),
            }
        }

        EvalRequest::InspectCircbk1Header { header_hex } => {
            if header_hex.len() > MAX_CIRCBK1_HEADER_HEX_CHARS {
                return EvalResponse::failure(EvalError::new(
                    "input_too_large",
                    "CIRCBK1 header_hex exceeds maximum length of 16384 characters",
                ));
            }
            let bytes = match decode_hex_bytes(&header_hex) {
                Ok(b) => b,
                Err(msg) => return EvalResponse::failure(EvalError::new("invalid_hex", msg)),
            };
            match parse_backup_header(&bytes) {
                Ok(header) => {
                    let kdf_name = match header.kdf {
                        KDF_HKDF => "hkdf-sha256",
                        KDF_ARGON2 => "argon2id",
                        other => {
                            return EvalResponse::failure(backup_error_to_eval(
                                BackupError::UnsupportedKdf(other),
                            ));
                        }
                    };
                    EvalResponse::success(Circbk1HeaderOutput {
                        magic: "CIRCBK1",
                        kdf: header.kdf,
                        kdf_name,
                        chunk_size: header.chunk_size,
                        salt_hex: encode_hex_lower(&header.salt),
                        nonce_prefix_hex: encode_hex_lower(&header.nonce_prefix),
                    })
                }
                Err(e) => EvalResponse::failure(backup_error_to_eval(e)),
            }
        }

        EvalRequest::ReservedOutgoing(ReservedOutgoingInput {
            network_id,
            payer_account_id,
            now_ms,
            rows,
        }) => {
            let borrowed = rows.iter().map(|r| ReservationRow {
                network_id: r.network_id.as_str(),
                payer_account_id: r.payer_account_id.as_str(),
                payer_member_id: r.payer_member_id.as_deref(),
                created_by: r.created_by.as_str(),
                status: r.status,
                kind: r.kind,
                expires_at_ms: r.expires_at_ms,
                amount: r.amount,
            });
            match reserved_outgoing_sql(borrowed, &network_id, &payer_account_id, now_ms) {
                Ok(total) => EvalResponse::success(ReservedOutgoingOutput {
                    reserved: total.to_string(),
                }),
                Err(_) => EvalResponse::failure(EvalError::new(
                    "overflow",
                    "reserved outgoing sum overflows signed 64-bit integer",
                )),
            }
        }

        EvalRequest::BudgetStep(BudgetStepInput {
            budget,
            action,
            amount,
        }) => {
            let mut b = Budget {
                limit: budget.limit,
                committed: budget.committed,
                spent: budget.spent,
            };
            let res = match action {
                BudgetAction::Reserve => b.reserve(amount),
                BudgetAction::Settle => b.settle(amount),
                BudgetAction::Release => b.release(amount),
            };
            match res {
                Ok(()) => EvalResponse::success(BudgetStepOutput {
                    limit: b.limit.to_string(),
                    committed: b.committed.to_string(),
                    spent: b.spent.to_string(),
                    valid: b.is_valid(),
                    remaining: b.remaining().to_string(),
                }),
                Err(e) => EvalResponse::failure(budget_error_to_eval(e)),
            }
        }

        EvalRequest::VerifyRollbackAnchor(VerifyRollbackAnchorInput {
            manifest,
            anchor,
            key_hex,
            key_utf8,
        }) => {
            let key = match (key_hex, key_utf8) {
                (Some(hex_str), None) => match SecretBytes::from_hex(hex_str.as_str()) {
                    Ok(k) => k,
                    Err(e) => {
                        return EvalResponse::failure(EvalError::new("invalid_key", e.to_string()))
                    }
                },
                (None, Some(utf8)) => utf8.into_secret_bytes(),
                _ => {
                    return EvalResponse::failure(EvalError::new(
                        "invalid_request",
                        "exactly one of key_hex or key_utf8 must be supplied",
                    ));
                }
            };
            let anchor_bytes = match anchor {
                Value::String(s) => s.into_bytes(),
                other => match serde_json::to_vec(&other) {
                    Ok(b) => b,
                    Err(_) => {
                        drop(key);
                        return EvalResponse::failure(EvalError::new(
                            "invalid_json",
                            "invalid backup rollback anchor JSON",
                        ));
                    }
                },
            };
            let res = verify_anchored_manifest(&manifest, &anchor_bytes, &key);
            // Explicitly drop and zeroize signing key bytes before returning.
            drop(key);
            match res {
                Ok(()) => EvalResponse::success(RollbackVerifyOutput {
                    valid: true,
                    backup_seq: manifest.backup_seq,
                    schema_version: manifest.schema_version,
                }),
                Err(e) => EvalResponse::failure(rollback_error_to_eval(e)),
            }
        }

        EvalRequest::ServicePayloadFingerprint(ServicePayloadFingerprintInput { payload }) => {
            let mut service_payload = payload.into_service_payload();
            let res = service_payload.fingerprint();
            // Scrub temporary payload strings before returning without an
            // exhaustive match on `ServicePayload`, keeping compatibility with
            // additive variants introduced in `circula-crypto`.
            if let ServicePayload::Propose {
                counterparty_id,
                listing_id,
                note,
                ..
            } = &mut service_payload
            {
                counterparty_id.zeroize();
                listing_id.zeroize();
                note.zeroize();
            } else if let ServicePayload::TxRef { tx_id } = &mut service_payload {
                tx_id.zeroize();
            } else if let ServicePayload::Reverse { tx_id, reason, .. } = &mut service_payload {
                tx_id.zeroize();
                reason.zeroize();
            }
            match res {
                Ok(fp) => EvalResponse::success(ServicePayloadFingerprintOutput {
                    sha256: fp.to_hex(),
                }),
                Err(_) => EvalResponse::failure(EvalError::new(
                    "serialization_error",
                    "failed to fingerprint service payload",
                )),
            }
        }

        EvalRequest::AuditKeyRef(AuditKeyRefInput { key }) => {
            let res = audit_key_ref(key.as_str());
            drop(key);
            match res {
                Ok(key_ref) => EvalResponse::success(AuditKeyRefOutput { key_ref }),
                Err(e) => EvalResponse::failure(replay_error_to_eval(e)),
            }
        }

        EvalRequest::NegotiateVersion(NegotiateVersionInput { local, peer }) => {
            let local_v = match ProtocolVersion::parse(&local) {
                Ok(v) => v,
                Err(_) => {
                    return EvalResponse::failure(EvalError::with_field_detail(
                        "invalid_version",
                        "local",
                        "invalid_format",
                        "invalid protocol version format",
                    ));
                }
            };
            let peer_v = match ProtocolVersion::parse(&peer) {
                Ok(v) => v,
                Err(_) => {
                    return EvalResponse::failure(EvalError::with_field_detail(
                        "invalid_version",
                        "peer",
                        "invalid_format",
                        "invalid protocol version format",
                    ));
                }
            };
            match negotiate_version(local_v, peer_v) {
                Ok(v) => EvalResponse::success(NegotiateVersionOutput {
                    compatible: true,
                    version: v.to_string(),
                    major: v.major,
                    minor: v.minor,
                    patch: v.patch,
                }),
                Err(VersionError::Incompatible { local, peer }) => {
                    EvalResponse::failure(EvalError::new(
                        "incompatible_version",
                        format!("incompatible protocol versions: local {local}, peer {peer}"),
                    ))
                }
                Err(_) => EvalResponse::failure(EvalError::new(
                    "invalid_version",
                    "invalid protocol version",
                )),
            }
        }

        EvalRequest::VerifySnapshot(input) => input.evaluate(),
        EvalRequest::VerifyAnchorAgainstChains(input) => input.evaluate(),
        EvalRequest::VerifyCheckpointQuorum(input) => input.evaluate(),
        EvalRequest::VerifyCheckpointAgainstAuditChain(input) => input.evaluate(),
        EvalRequest::VerifyQuorumCheckpointAgainstAuditChain(input) => input.evaluate(),
        EvalRequest::VerifyCheckpointProgression(input) => input.evaluate(),
    }
}

/// Builds the `invalid_request` error for a request that failed to deserialize.
///
/// The message is fixed text chosen from the error category. It never contains
/// the `serde_json` error text, which quotes caller-supplied values (for example
/// `invalid type: string "..."`) and so could carry a key, passphrase or private
/// text into a host log. Only syntax and end-of-input errors add a line and
/// column; for schema mismatches the parser position is the end of the request
/// and says nothing about the offending field.
fn invalid_request_error(err: &serde_json::Error) -> EvalError {
    use serde_json::error::Category;
    let message = match err.classify() {
        Category::Syntax => format!(
            "request is not valid JSON (line {}, column {})",
            err.line(),
            err.column()
        ),
        Category::Eof => format!(
            "request JSON ended unexpectedly (line {}, column {})",
            err.line(),
            err.column()
        ),
        Category::Data => "request does not match the schema of a supported operation".to_string(),
        Category::Io => "request could not be read".to_string(),
    };
    EvalError::new("invalid_request", message)
}

/// Parses a JSON protocol request string, evaluates it, and serializes the JSON response.
///
/// Rejects payloads larger than [`crate::ffi::MAX_FFI_BYTES`] with a structured
/// `input_too_large` error. Never panics on malformed JSON or invalid protocol inputs.
///
/// A request that fails to deserialize returns the `invalid_request` code with a
/// fixed message that never quotes the request.
pub fn eval_json(input: &str) -> String {
    if input.len() > crate::ffi::MAX_FFI_BYTES {
        let response = EvalResponse::failure(EvalError::new(
            "input_too_large",
            "input exceeds maximum FFI buffer size",
        ));
        return serde_json::to_string(&response).unwrap_or_else(|_| {
            r#"{"ok":false,"error":{"code":"input_too_large","message":"input exceeds maximum FFI buffer size"}}"#
                .to_string()
        });
    }
    let response = match serde_json::from_str::<EvalRequest>(input) {
        Ok(req) => eval_request(req),
        Err(e) => EvalResponse::failure(invalid_request_error(&e)),
    };
    serde_json::to_string(&response).unwrap_or_else(|_| {
        r#"{"ok":false,"error":{"code":"serialization_error","message":"failed to encode response"}}"#
            .to_string()
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use circula_crypto::checkpoint::{CheckpointSigner, Ed25519CheckpointSigner};
    use circula_crypto::manifest::{sign_manifest_v2, LedgerSummary};
    use circula_crypto::secret::SecretKey32;
    use serde_json::json;

    fn run(req: Value) -> EvalResponse {
        let out = eval_json(&req.to_string());
        serde_json::from_str(&out).expect("valid EvalResponse JSON")
    }

    #[test]
    fn money_operations_match_protocol() {
        let r = run(json!({"op": "parse_amount", "text": "25.5", "decimals": 2}));
        assert!(r.ok);
        assert_eq!(r.result.unwrap()["value"], "2550");

        let r_err =
            run(json!({"op": "parse_amount", "text": "922337203685477.5808", "decimals": 4}));
        assert!(!r_err.ok);
        let err = r_err.error.unwrap();
        assert_eq!(err.code, "validation-failed");
        assert_eq!(err.field.as_deref(), Some("amount"));
        assert_eq!(err.detail.as_deref(), Some("too large"));

        let r_fmt =
            run(json!({"op": "format_amount", "amount": "-9223372036854775808", "decimals": 4}));
        assert!(r_fmt.ok);
        assert_eq!(r_fmt.result.unwrap()["formatted"], "-922337203685477.5808");

        let r_bnd =
            run(json!({"op": "add_bounded", "balance": "4611686018427387904", "delta": "1"}));
        assert!(r_bnd.ok);
        let bnd = r_bnd.result.unwrap();
        assert_eq!(bnd["ok"], false);
        assert_eq!(bnd["value"], "0");

        let r_sum = run(json!({
            "op": "sum_saturating",
            "values": ["4611686018427387904", "4611686018427387904", "-4611686018427387904", "-4611686018427387904"]
        }));
        assert!(r_sum.ok);
        assert_eq!(r_sum.result.unwrap()["value"], "0");
    }

    #[test]
    fn state_and_capacity_operations_match_protocol() {
        let tx = run(json!({"op": "next_tx_status", "from": "proposed", "command": "accept"}));
        assert!(tx.ok);
        assert_eq!(tx.result.unwrap()["status"], "completed");

        let bad_tx = run(json!({"op": "next_tx_status", "from": "reversed", "command": "accept"}));
        assert!(!bad_tx.ok);
        assert_eq!(bad_tx.error.unwrap().code, "invalid-transaction-state");

        let disp =
            run(json!({"op": "next_dispute_status", "from": "open", "command": "start_review"}));
        assert!(disp.ok);
        assert_eq!(disp.result.unwrap()["status"], "under_review");

        let mem = run(json!({"op": "check_member_transition", "from": "pending", "to": "active"}));
        assert!(mem.ok);
        let mres = mem.result.unwrap();
        assert_eq!(mres["allowed"], true);
        assert_eq!(mres["account_state"], "active");

        let cap = run(json!({
            "op": "evaluate_capacity",
            "balance": "0",
            "payee_balance": "0",
            "default_limit": "100",
            "limit_override": "200",
            "expiry": "0",
            "now": "0",
            "reserved": "0",
            "amount": "150",
            "request_sum": "0",
            "direction": "pay",
            "system": false
        }));
        assert!(cap.ok);
        let cres = cap.result.unwrap();
        assert_eq!(cres["limit"], "100");
        assert_eq!(cres["proposal"], false);
        assert_eq!(cres["posting"], "credit");
    }

    #[test]
    fn controller_reward_and_activity_operations_match_protocol() {
        let ctrl = run(json!({
            "op": "controller_step",
            "policy": {
                "version": "1",
                "tuning": {
                    "step_cap_bp": 500,
                    "deadband_bp": 200,
                    "alpha_num": 2,
                    "alpha_den": 15,
                    "min_windows": 1,
                    "min_cohort": 20
                },
                "categories": [{
                    "id": "participation",
                    "target_bp": 7000,
                    "direction": 1,
                    "gain_bp": 2000,
                    "lower_bp": 5000,
                    "upper_bp": 20000,
                    "guardrails": ["budget", "disputes"]
                }]
            },
            "prior": {
                "policy_version": "1",
                "categories": {
                    "participation": {
                        "weight_bp": 10000,
                        "prev_error_bp": 0,
                        "has_prev": false,
                        "windows": 0
                    }
                }
            },
            "snapshot": {
                "window_end": "2026-12-01",
                "paused": false,
                "observed": {
                    "participation": { "value_bp": 4000, "cohort": 50 }
                },
                "breached": {}
            }
        }));
        assert!(ctrl.ok, "controller failed: {:?}", ctrl.error);
        let cres = ctrl.result.unwrap();
        assert_eq!(
            cres["input_hash"],
            "ebc3be7d942f5ca9484a2d699aea74885ef7cb96ecdb1a66d627921be7aec298"
        );
        assert_eq!(cres["decisions"][0]["next_bp"], 10500);
        assert_eq!(cres["decisions"][0]["reason"], "moved");

        let rew = run(json!({
            "op": "calculate_reward",
            "base": "1000",
            "weight_bp": 11000,
            "privacy_bp": 12500,
            "quality_bp": 8000,
            "member_remaining": "5000",
            "category_remaining": "5000",
            "budget_remaining": "700"
        }));
        assert!(rew.ok);
        let rres = rew.result.unwrap();
        assert_eq!(rres["uncapped"], "1100");
        assert_eq!(rres["amount"], "700");
        assert_eq!(rres["binding"], "budget");

        let act = run(json!({
            "op": "score_activity",
            "policy": {
                "version": "fixture",
                "listing_weight": 1,
                "trade_weight": 10,
                "new_counterparty_bonus": 5,
                "unique_item_bonus": 2,
                "repeat_decay_num": 1,
                "repeat_decay_den": 2,
                "max_repeats_counted": 2,
                "max_listings_counted": 5
            },
            "member": "mem-a",
            "events": [
                {"kind": "listing", "member": "mem-a", "counterparty": "", "item": "item-x"},
                {"kind": "purchase", "member": "mem-a", "counterparty": "mem-b", "item": "item-y"},
                {"kind": "sale", "member": "mem-a", "counterparty": "mem-b", "item": "item-y"},
                {"kind": "purchase", "member": "mem-a", "counterparty": "mem-c", "item": "item-z"},
                {"kind": "sale", "member": "mem-a", "counterparty": "mem-a", "item": "item-x"},
                {"kind": "sale", "member": "mem-b", "counterparty": "mem-a", "item": "item-q"}
            ]
        }));
        assert!(act.ok);
        assert_eq!(act.result.unwrap()["breakdown"]["total"], 40);
    }

    #[test]
    fn audit_manifest_v2_and_ed25519_checkpoint_operations() {
        let h = run(json!({
            "op": "audit_hash",
            "event": {
                "prev_hash": "previous-hash",
                "id": "event-legacy",
                "network_id": "network-legacy",
                "seq": 17,
                "occurred_at_unix_ms": 1700000000123_i64,
                "actor_type": "network_administrator",
                "actor_id": "member-admin",
                "action": "transaction.completed",
                "target_type": "transaction",
                "target_id": "transaction-legacy",
                "request_id": "request-legacy",
                "idem_ref": "idem-legacy",
                "summary_before": "{\"status\":\"proposed\"}",
                "summary_after": "{\"amount\":2500,\"status\":\"completed\"}",
                "reason": "fixed audit fixture",
                "subject_ids": ["member-z", "member-a"]
            }
        }));
        assert!(h.ok);
        assert_eq!(
            h.result.unwrap()["hash"],
            "b38fd6df574433218ca26bb7d39853153800e7a748e0ba914aa64932c141a706"
        );

        let chain_ok = run(json!({
            "op": "verify_audit_chain",
            "events": [{
                "prev_hash": "",
                "id": "aud-001",
                "network_id": "net-1",
                "seq": 1,
                "occurred_at_unix_ms": 1700000001000_i64,
                "actor_type": "network_administrator",
                "actor_id": "mem-admin",
                "action": "network.created",
                "target_type": "network",
                "target_id": "net-1",
                "request_id": "req-001",
                "idem_ref": "",
                "summary_before": "",
                "summary_after": "{\"status\":\"setup\"}",
                "reason": "initial network setup",
                "subject_ids": ["mem-admin"],
                "hash": "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e"
            }],
            "head": {
                "seq": 1,
                "hash": "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e"
            }
        }));
        assert!(chain_ok.ok);
        assert_eq!(chain_ok.result.unwrap()["valid"], true);

        // Manifest v2 sign & verify roundtrip + tamper detection.
        let mut manifest = BackupManifest {
            format: MANIFEST_FORMAT,
            created_at: "2026-01-02T03:04:05Z".to_string(),
            reason: "manual".to_string(),
            app_version: "v1.0".to_string(),
            schema_version: 23,
            file: "snapshot.db".to_string(),
            bytes: 123,
            sha256: "abcdef".to_string(),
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
            plaintext_bytes: 100,
            plaintext_sha256: "012345".to_string(),
            hmac_version: MANIFEST_HMAC_VERSION_V2,
            hmac_sha256: String::new(),
            plaintext: false,
            purpose: String::new(),
            backup_seq: 0,
        };
        let key_str = concat!("manifest-version-", "regression-fixture-", "0123456789");
        let key = SecretBytes::new(key_str.as_bytes());
        sign_manifest_v2(&mut manifest, &key).expect("sign manifest v2");

        let m_ok = run(json!({
            "op": "verify_manifest_v2",
            "manifest": manifest,
            "key_utf8": key_str
        }));
        assert!(m_ok.ok, "manifest verify failed: {:?}", m_ok.error);
        assert_eq!(m_ok.result.unwrap()["valid"], true);

        let mut tampered_manifest = manifest.clone();
        tampered_manifest.bytes += 1;
        let m_bad = run(json!({
            "op": "verify_manifest_v2",
            "manifest": tampered_manifest,
            "key_utf8": key_str
        }));
        assert!(!m_bad.ok);
        assert_eq!(m_bad.error.unwrap().code, "invalid_signature");

        // Ed25519 strict checkpoint verification + tamper detection.
        let signer = Ed25519CheckpointSigner::from_seed_with_id(
            SecretKey32::from_bytes([0x42; 32]),
            "operator-alpha",
        )
        .expect("signer");
        let payload = CheckpointPayload {
            network_id: "net-1".to_string(),
            audit_seq: 42,
            audit_hash: "39abfbcb54ec10c2dde61f0b41228ed367053efde0187230a74ca20d05627d5e"
                .to_string(),
            ledger_seq: 100,
            backup_seq: 7,
            created_at_ms: 1_765_954_595_000,
        };
        let signed = signer.sign_checkpoint(&payload).expect("sign checkpoint");
        let pk_hex = signer.public_key().to_hex();

        let cp_ok = run(json!({
            "op": "verify_checkpoint_ed25519",
            "public_key_hex": pk_hex,
            "expected_signer_id": "operator-alpha",
            "checkpoint": signed
        }));
        assert!(cp_ok.ok, "checkpoint verify failed: {:?}", cp_ok.error);
        assert_eq!(cp_ok.result.unwrap()["valid"], true);

        let mut bad_cp = signed.clone();
        bad_cp.payload.audit_seq += 1;
        let cp_bad = run(json!({
            "op": "verify_checkpoint_ed25519",
            "public_key_hex": pk_hex,
            "expected_signer_id": "operator-alpha",
            "checkpoint": bad_cp
        }));
        assert!(!cp_bad.ok);
        assert_eq!(cp_bad.error.unwrap().code, "invalid_signature");
    }

    #[test]
    fn verify_manifest_v2_request_debug_redacts_keys_and_zeroizes() {
        fn assert_zeroize_traits<T: Zeroize + ZeroizeOnDrop>() {}
        assert_zeroize_traits::<RedactedSecretString>();

        let manifest = BackupManifest {
            format: MANIFEST_FORMAT,
            created_at: "2026-01-02T03:04:05Z".to_string(),
            hmac_version: MANIFEST_HMAC_VERSION_V2,
            ..BackupManifest::default()
        };

        let utf8_canary = concat!("canary-hmac-", "utf8-value-", "998877");
        let req_utf8: EvalRequest = serde_json::from_value(json!({
            "op": "verify_manifest_v2",
            "manifest": manifest,
            "key_utf8": utf8_canary
        }))
        .expect("deserialize utf8 request");
        let dbg_utf8 = format!("{req_utf8:?}");
        assert!(dbg_utf8.contains("[REDACTED]"), "got: {dbg_utf8}");
        assert!(
            !dbg_utf8.contains("canary-hmac"),
            "raw key leaked: {dbg_utf8}"
        );
        assert!(!dbg_utf8.contains("998877"), "raw key leaked: {dbg_utf8}");

        let hex_canary = "ab".repeat(32);
        let req_hex: EvalRequest = serde_json::from_value(json!({
            "op": "verify_manifest_v2",
            "manifest": manifest,
            "key_hex": hex_canary
        }))
        .expect("deserialize hex request");
        let dbg_hex = format!("{req_hex:?}");
        assert!(dbg_hex.contains("[REDACTED]"), "got: {dbg_hex}");
        assert!(!dbg_hex.contains("ababab"), "raw hex key leaked: {dbg_hex}");
    }

    #[test]
    fn score_activity_checks_empty_member_before_unknown_event_kind() {
        let res = run(json!({
            "op": "score_activity",
            "policy": {
                "version": "fixture",
                "listing_weight": 1,
                "trade_weight": 10,
                "new_counterparty_bonus": 5,
                "unique_item_bonus": 2,
                "repeat_decay_num": 1,
                "repeat_decay_den": 2,
                "max_repeats_counted": 2,
                "max_listings_counted": 5
            },
            "member": "",
            "events": [
                {"kind": "unknown_kind", "member": "mem-a", "counterparty": "", "item": "item-x"}
            ]
        }));
        assert!(!res.ok);
        let err = res.error.expect("error payload");
        assert_eq!(err.code, "invalid_event");
        assert_eq!(
            err.message,
            "econ: invalid activity event: scored member is empty"
        );
    }

    #[test]
    fn verify_anchor_v2_object_string_mac_tamper_and_redaction() {
        use circula_crypto::anchor::{
            anchor_db_id, compute_anchor_mac, AnchorCheckpoint, AnchorNetwork, AuditAnchor,
            ANCHOR_VERSION_V2,
        };

        let key_bytes = b"audit-anchor-parity-test-key-v2";
        let key_hex = encode_hex_lower(key_bytes);

        let mut anchor = AuditAnchor {
            version: ANCHOR_VERSION_V2,
            created_at: "2026-12-19T05:00:00Z".to_string(),
            db_id: anchor_db_id("ev-0001"),
            networks: vec![AnchorNetwork {
                network_id: "net-1".to_string(),
                slug: "alpha".to_string(),
                seq: 7,
                hash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
                    .to_string(),
            }],
            platform: Some(AnchorCheckpoint {
                seq: 3,
                hash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
                    .to_string(),
            }),
            mac: None,
        };
        let mac = compute_anchor_mac(&anchor, key_bytes).expect("compute mac");
        anchor.mac = Some(mac);

        // Object input with valid key_hex verifies.
        let ok_obj = run(json!({
            "op": "verify_anchor_v2",
            "anchor": anchor,
            "key_hex": key_hex
        }));
        assert!(ok_obj.ok, "verify_anchor_v2 failed: {:?}", ok_obj.error);
        let obj_res = ok_obj.result.unwrap();
        assert_eq!(obj_res["version"], 2);
        assert_eq!(obj_res["db_id"], "7e30d24087e4cf26");
        assert_eq!(obj_res["network_count"], 1);
        assert_eq!(obj_res["platform_seq"], 3);
        assert_eq!(obj_res["auth_status"], "Verified");

        // String input without key_hex reports KeyMissingForMac when MAC is present.
        let anchor_str = serde_json::to_string(&anchor).expect("serialize anchor");
        let no_key = run(json!({
            "op": "verify_anchor_v2",
            "anchor": anchor_str
        }));
        assert!(no_key.ok);
        assert_eq!(no_key.result.unwrap()["auth_status"], "KeyMissingForMac");

        // Tampered anchor fails with mac_mismatch.
        let mut tampered = anchor.clone();
        tampered.db_id = "0000000000000000".to_string();
        let bad = run(json!({
            "op": "verify_anchor_v2",
            "anchor": tampered,
            "key_hex": key_hex
        }));
        assert!(!bad.ok);
        assert_eq!(bad.error.unwrap().code, "mac_mismatch");

        // Empty key_hex fails closed rather than downgrading to unauthenticated.
        let empty_key = run(json!({
            "op": "verify_anchor_v2",
            "anchor": anchor,
            "key_hex": ""
        }));
        assert!(!empty_key.ok);
        assert_eq!(empty_key.error.unwrap().code, "empty_key");

        // Debug representation of EvalRequest redacts key_hex.
        let hex_canary = "cd".repeat(32);
        let req: EvalRequest = serde_json::from_value(json!({
            "op": "verify_anchor_v2",
            "anchor": anchor,
            "key_hex": hex_canary
        }))
        .expect("deserialize VerifyAnchorV2");
        let dbg = format!("{req:?}");
        assert!(dbg.contains("[REDACTED]"), "got: {dbg}");
        assert!(!dbg.contains("cdcdcd"), "raw anchor key leaked: {dbg}");
    }

    #[test]
    fn inspect_circbk1_header_parses_hkdf_argon2_and_rejects_invalid() {
        let hkdf_hex = "43495243424b31010001000000112233445566778899aabbccddeeff0102030405060708";
        let hkdf = run(json!({
            "op": "inspect_circbk1_header",
            "header_hex": hkdf_hex
        }));
        assert!(hkdf.ok, "hkdf header failed: {:?}", hkdf.error);
        let hres = hkdf.result.unwrap();
        assert_eq!(hres["magic"], "CIRCBK1");
        assert_eq!(hres["kdf"], 1);
        assert_eq!(hres["kdf_name"], "hkdf-sha256");
        assert_eq!(hres["chunk_size"], 65536);
        assert_eq!(hres["salt_hex"], "00112233445566778899aabbccddeeff");
        assert_eq!(hres["nonce_prefix_hex"], "0102030405060708");

        let argon_hex = "43495243424b310200004000ffeeddccbbaa99887766554433221100a1a2a3a4a5a6a7a8";
        let argon = run(json!({
            "op": "inspect_circbk1_header",
            "header_hex": argon_hex
        }));
        assert!(argon.ok, "argon2 header failed: {:?}", argon.error);
        let ares = argon.result.unwrap();
        assert_eq!(ares["magic"], "CIRCBK1");
        assert_eq!(ares["kdf"], 2);
        assert_eq!(ares["kdf_name"], "argon2id");
        assert_eq!(ares["chunk_size"], 16384);
        assert_eq!(ares["salt_hex"], "ffeeddccbbaa99887766554433221100");
        assert_eq!(ares["nonce_prefix_hex"], "a1a2a3a4a5a6a7a8");

        let bad_magic = run(json!({
            "op": "inspect_circbk1_header",
            "header_hex": "00".repeat(36)
        }));
        assert!(!bad_magic.ok);
        assert_eq!(bad_magic.error.unwrap().code, "not_encrypted");

        let truncated = run(json!({
            "op": "inspect_circbk1_header",
            "header_hex": "43495243424b310100010000"
        }));
        assert!(!truncated.ok);
        assert_eq!(truncated.error.unwrap().code, "truncated");

        let odd_hex = run(json!({
            "op": "inspect_circbk1_header",
            "header_hex": "abc"
        }));
        assert!(!odd_hex.ok);
        assert_eq!(odd_hex.error.unwrap().code, "invalid_hex");

        let bad_char = run(json!({
            "op": "inspect_circbk1_header",
            "header_hex": "zz"
        }));
        assert!(!bad_char.ok);
        assert_eq!(bad_char.error.unwrap().code, "invalid_hex");

        // Oversized header_hex (> 16 KiB chars) is rejected before decoding.
        let oversized = run(json!({
            "op": "inspect_circbk1_header",
            "header_hex": "aa".repeat(MAX_CIRCBK1_HEADER_HEX_CHARS / 2 + 1)
        }));
        assert!(!oversized.ok);
        assert_eq!(oversized.error.unwrap().code, "input_too_large");
    }

    #[test]
    fn verify_checkpoint_ed25519_rejects_invalid_payload_invariants() {
        let signer = Ed25519CheckpointSigner::from_seed_with_id(
            SecretKey32::from_bytes([0x42; 32]),
            "operator-alpha",
        )
        .expect("signer");
        let pk_hex = signer.public_key().to_hex();

        let bad_payloads = [
            CheckpointPayload {
                network_id: "net-1".to_string(),
                audit_seq: -1,
                audit_hash: String::new(),
                ledger_seq: 1,
                backup_seq: 1,
                created_at_ms: 1_765_954_595_000,
            },
            CheckpointPayload {
                network_id: "net-1".to_string(),
                audit_seq: 0,
                audit_hash: "aa".repeat(32),
                ledger_seq: 1,
                backup_seq: 1,
                created_at_ms: 1_765_954_595_000,
            },
            CheckpointPayload {
                network_id: "net-1".to_string(),
                audit_seq: 1,
                audit_hash: String::new(),
                ledger_seq: 1,
                backup_seq: 1,
                created_at_ms: 1_765_954_595_000,
            },
            CheckpointPayload {
                network_id: "net-1".to_string(),
                audit_seq: 0,
                audit_hash: String::new(),
                ledger_seq: -5,
                backup_seq: 1,
                created_at_ms: 1_765_954_595_000,
            },
            CheckpointPayload {
                network_id: "net-1".to_string(),
                audit_seq: 0,
                audit_hash: String::new(),
                ledger_seq: 0,
                backup_seq: -1,
                created_at_ms: 1_765_954_595_000,
            },
        ];

        for bad_payload in bad_payloads {
            let signed = signer
                .sign_checkpoint(&bad_payload)
                .expect("sign bad payload");
            let res = run(json!({
                "op": "verify_checkpoint_ed25519",
                "public_key_hex": pk_hex,
                "expected_signer_id": "operator-alpha",
                "checkpoint": signed
            }));
            assert!(!res.ok, "expected failure for payload {bad_payload:?}");
            assert_eq!(res.error.unwrap().code, "invalid_payload");
        }
    }
}
