//! Externally signed checkpoints, monotonic rollback detection, and M-of-N
//! threshold quorum verification.
//!
//! Uses domain-separated Ed25519 signatures (`"circula.checkpoint.v1\n"` +
//! length-prefixed canonical fields) with strict Ed25519 verification
//! (`verify_strict`) to reject malleable and small-order signatures.

use crate::audit::{verify_audit_chain, AuditChainReport, AuditEventRecord, AuditFinding};
use crate::framing::push_len_prefixed;
use crate::secret::{ct_eq_slices, SecretKey32};
use alloc::collections::{BTreeMap, BTreeSet};
use alloc::string::String;
use alloc::vec::Vec;
use core::fmt;
use ed25519_dalek::{Signature, Signer, SigningKey, VerifyingKey};
use serde::{Deserialize, Serialize};
use zeroize::ZeroizeOnDrop;

/// Domain separation prefix for Circula v1 externally signed checkpoints.
pub const CHECKPOINT_DOMAIN_V1: &[u8] = b"circula.checkpoint.v1\n";

/// Canonical checkpoint state attested by one or more external signers.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct CheckpointPayload {
    /// Network identifier (`""` for platform-level scope).
    pub network_id: String,
    /// Audit chain head sequence number (`>= 0`).
    pub audit_seq: i64,
    /// Audit chain head hash (`""` when `audit_seq == 0`).
    pub audit_hash: String,
    /// Ledger sequence number (`>= 0`).
    pub ledger_seq: i64,
    /// Monotonic backup / checkpoint sequence number (`>= 0`).
    pub backup_seq: i64,
    /// Wall-clock creation timestamp in Unix milliseconds (informational; sequence
    /// numbers govern monotonicity to tolerate minor clock skew).
    pub created_at_ms: i64,
}

/// Single-signer checkpoint envelope.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SignedCheckpoint {
    /// Attested checkpoint payload.
    pub payload: CheckpointPayload,
    /// Signer identifier (for example operator key ID or lowercase hex public key).
    pub signer_id: String,
    /// Hex-encoded cryptographic signature (128 hex chars / 64 bytes for Ed25519).
    pub signature_hex: String,
}

/// One signer's attestation inside a [`QuorumCheckpoint`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct CheckpointAttestation {
    /// Identifier of the attesting operator or witness.
    pub signer_id: String,
    /// Hex-encoded cryptographic signature over the parent checkpoint payload.
    pub signature_hex: String,
}

/// Multi-signer checkpoint envelope for M-of-N threshold quorum verification.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct QuorumCheckpoint {
    /// Checkpoint payload attested by all listed signers.
    pub payload: CheckpointPayload,
    /// Individual operator/witness attestations over `payload`.
    pub attestations: Vec<CheckpointAttestation>,
}

impl QuorumCheckpoint {
    /// Creates an empty quorum checkpoint for `payload`.
    pub fn new(payload: CheckpointPayload) -> Self {
        Self {
            payload,
            attestations: Vec::new(),
        }
    }

    /// Appends an attestation from a [`SignedCheckpoint`] after verifying its
    /// payload matches this quorum checkpoint's payload.
    pub fn push_signed(&mut self, signed: &SignedCheckpoint) -> Result<(), CheckpointError> {
        if signed.payload != self.payload {
            return Err(CheckpointError::PayloadMismatch);
        }
        self.attestations.push(CheckpointAttestation {
            signer_id: signed.signer_id.clone(),
            signature_hex: signed.signature_hex.clone(),
        });
        Ok(())
    }
}

/// Errors produced during checkpoint signing or signature verification.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum CheckpointError {
    /// Signer identifier was empty.
    EmptySignerId,
    /// Public key bytes or hex encoding were not a valid Ed25519 verifying key.
    InvalidPublicKey,
    /// Signature hex encoding or length (64 bytes) was invalid.
    InvalidSignatureEncoding,
    /// Checkpoint `signer_id` did not match the verifier's expected signer ID.
    SignerIdMismatch {
        /// Signer ID bound to the verifier.
        expected: String,
        /// Signer ID carried on the checkpoint.
        actual: String,
    },
    /// Checkpoint `signer_id` was not found in a multi-key verifier.
    UnknownSigner(String),
    /// Cryptographic signature verification failed (forged, altered, or malleable).
    InvalidSignature,
    /// Attempted to attach a signed checkpoint with a different payload to a quorum bundle.
    PayloadMismatch,
    /// Attempted to register a duplicate `signer_id` in a multi-key verifier.
    DuplicateTrustedSigner(String),
}

impl fmt::Display for CheckpointError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptySignerId => f.write_str("checkpoint signer_id must not be empty"),
            Self::InvalidPublicKey => f.write_str("invalid Ed25519 verifying key"),
            Self::InvalidSignatureEncoding => f.write_str("invalid checkpoint signature encoding"),
            Self::SignerIdMismatch { expected, actual } => write!(
                f,
                "checkpoint signer_id mismatch: expected {expected}, got {actual}"
            ),
            Self::UnknownSigner(id) => write!(f, "unknown checkpoint signer {id}"),
            Self::InvalidSignature => f.write_str("checkpoint signature verification failed"),
            Self::PayloadMismatch => {
                f.write_str("signed checkpoint payload does not match quorum checkpoint payload")
            }
            Self::DuplicateTrustedSigner(id) => {
                write!(f, "duplicate trusted checkpoint signer_id {id}")
            }
        }
    }
}

impl core::error::Error for CheckpointError {}

/// Errors detected by [`verify_monotonic_progression`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RollbackError {
    /// The previous checkpoint's cryptographic signature failed verification.
    InvalidPreviousSignature(CheckpointError),
    /// The candidate checkpoint's cryptographic signature failed verification.
    InvalidCandidateSignature(CheckpointError),
    /// A checkpoint contained a negative sequence number.
    NegativeSequence {
        /// Sequence field name (`"audit_seq"`, `"ledger_seq"`, or `"backup_seq"`).
        field: &'static str,
        /// Negative value encountered.
        value: i64,
    },
    /// Audit hash presence contradicted `audit_seq == 0` vs `audit_seq > 0`.
    InvalidAuditHashState,
    /// Candidate checkpoint targeted a different `network_id` than `previous`.
    NetworkIdMismatch {
        /// Network ID in `previous`.
        previous: String,
        /// Network ID in `candidate`.
        candidate: String,
    },
    /// Candidate `audit_seq` regressed below `previous.audit_seq`.
    AuditSeqRollback {
        /// Previous audit sequence.
        previous: i64,
        /// Regressed candidate audit sequence.
        candidate: i64,
    },
    /// Candidate `ledger_seq` regressed below `previous.ledger_seq`.
    LedgerSeqRollback {
        /// Previous ledger sequence.
        previous: i64,
        /// Regressed candidate ledger sequence.
        candidate: i64,
    },
    /// Candidate `backup_seq` regressed below `previous.backup_seq`.
    BackupSeqRollback {
        /// Previous backup sequence.
        previous: i64,
        /// Regressed candidate backup sequence.
        candidate: i64,
    },
    /// Two checkpoints at the exact same `audit_seq` attested different `audit_hash` values.
    AuditHashEquivocation {
        /// Audit sequence at which equivocation occurred.
        seq: i64,
    },
}

impl fmt::Display for RollbackError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidPreviousSignature(e) => {
                write!(f, "previous checkpoint signature invalid: {e}")
            }
            Self::InvalidCandidateSignature(e) => {
                write!(f, "candidate checkpoint signature invalid: {e}")
            }
            Self::NegativeSequence { field, value } => {
                write!(f, "checkpoint has negative {field}: {value}")
            }
            Self::InvalidAuditHashState => {
                f.write_str("checkpoint audit_hash must be empty iff audit_seq == 0")
            }
            Self::NetworkIdMismatch {
                previous,
                candidate,
            } => write!(
                f,
                "checkpoint network_id mismatch: previous {previous:?}, candidate {candidate:?}"
            ),
            Self::AuditSeqRollback {
                previous,
                candidate,
            } => write!(f, "audit_seq rollback detected: {previous} -> {candidate}"),
            Self::LedgerSeqRollback {
                previous,
                candidate,
            } => write!(f, "ledger_seq rollback detected: {previous} -> {candidate}"),
            Self::BackupSeqRollback {
                previous,
                candidate,
            } => write!(f, "backup_seq rollback detected: {previous} -> {candidate}"),
            Self::AuditHashEquivocation { seq } => {
                write!(f, "audit_hash equivocation detected at audit_seq {seq}")
            }
        }
    }
}

impl core::error::Error for RollbackError {}

/// Outcome of a successful M-of-N threshold quorum verification.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct QuorumVerification {
    /// Unique trusted signer IDs whose signatures verified.
    pub verified_signers: Vec<String>,
    /// Required signature threshold M.
    pub threshold: usize,
    /// Total trusted signers N in the quorum set.
    pub total_trusted: usize,
}

/// Errors produced during M-of-N quorum configuration or verification.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum QuorumError {
    /// Signer ID was empty.
    EmptySignerId,
    /// Threshold M was `0` or exceeded the number of trusted signers N.
    InvalidThreshold {
        /// Requested threshold M.
        threshold: usize,
        /// Number of trusted signers N.
        total_trusted: usize,
    },
    /// Trusted quorum definition contained duplicate `signer_id`.
    DuplicateTrustedSigner(String),
    /// Trusted quorum definition reused the same Ed25519 public key under two signer IDs.
    DuplicateTrustedPublicKey,
    /// Checkpoint attestations contained the same `signer_id` more than once.
    DuplicateSigner(String),
    /// Checkpoint attestation referenced a signer not in the trusted set.
    UnknownSigner(String),
    /// A trusted signer's attestation failed cryptographic verification.
    InvalidSignature {
        /// Signer whose signature failed.
        signer_id: String,
        /// Underlying verification error.
        source: CheckpointError,
    },
    /// Fewer than `required` valid unique attestations were present.
    InsufficientQuorum {
        /// Count of valid unique attestations verified.
        verified: usize,
        /// Required threshold M.
        required: usize,
    },
}

impl fmt::Display for QuorumError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::EmptySignerId => f.write_str("quorum signer_id must not be empty"),
            Self::InvalidThreshold {
                threshold,
                total_trusted,
            } => write!(
                f,
                "invalid quorum threshold {threshold} for {total_trusted} trusted signers"
            ),
            Self::DuplicateTrustedSigner(id) => {
                write!(f, "duplicate trusted quorum signer_id {id}")
            }
            Self::DuplicateTrustedPublicKey => {
                f.write_str("duplicate Ed25519 public key in trusted quorum set")
            }
            Self::DuplicateSigner(id) => {
                write!(f, "duplicate attestation from signer {id} rejected")
            }
            Self::UnknownSigner(id) => write!(f, "unknown quorum signer {id}"),
            Self::InvalidSignature { signer_id, source } => {
                write!(f, "invalid quorum signature from {signer_id}: {source}")
            }
            Self::InsufficientQuorum { verified, required } => write!(
                f,
                "insufficient checkpoint quorum: verified {verified}, required {required}"
            ),
        }
    }
}

impl core::error::Error for QuorumError {}

/// Errors produced when checking monotonic progression between two quorum checkpoints.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum QuorumRollbackError {
    /// Previous checkpoint failed quorum verification.
    InvalidPreviousQuorum(QuorumError),
    /// Candidate checkpoint failed quorum verification.
    InvalidCandidateQuorum(QuorumError),
    /// Monotonicity or equivocation check failed between the verified payloads.
    Progression(RollbackError),
}

impl fmt::Display for QuorumRollbackError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidPreviousQuorum(e) => write!(f, "previous quorum invalid: {e}"),
            Self::InvalidCandidateQuorum(e) => write!(f, "candidate quorum invalid: {e}"),
            Self::Progression(e) => write!(f, "{e}"),
        }
    }
}

impl core::error::Error for QuorumRollbackError {}

/// Trait for signing Circula checkpoints (Ed25519, HSM, KMS, etc.).
pub trait CheckpointSigner {
    /// Returns the stable identifier of this signer.
    fn signer_id(&self) -> &str;

    /// Signs `payload` and returns a [`SignedCheckpoint`].
    fn sign_checkpoint(
        &self,
        payload: &CheckpointPayload,
    ) -> Result<SignedCheckpoint, CheckpointError>;
}

/// Trait for verifying Circula checkpoints.
pub trait CheckpointVerifier {
    /// Verifies the cryptographic authenticity of `checkpoint`.
    fn verify_checkpoint(&self, checkpoint: &SignedCheckpoint) -> Result<(), CheckpointError>;
}

/// Validated 32-byte Ed25519 public key wrapper (rejects invalid encodings and
/// weak small-order curve points).
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct Ed25519PublicKey([u8; 32]);

impl Ed25519PublicKey {
    /// Constructs a validated [`Ed25519PublicKey`] from raw 32-byte compressed Edwards coordinates.
    ///
    /// Enforces both canonical RFC 8032 encoding (`y < 2^255 - 19`) and non-weak subgroup checks
    /// so non-canonical encodings (`y + p`) cannot alias a public key.
    pub fn from_bytes(bytes: [u8; 32]) -> Result<Self, CheckpointError> {
        let vk = VerifyingKey::from_bytes(&bytes).map_err(|_| CheckpointError::InvalidPublicKey)?;
        if vk.to_edwards().compress().to_bytes() != bytes {
            return Err(CheckpointError::InvalidPublicKey);
        }
        if vk.is_weak() {
            return Err(CheckpointError::InvalidPublicKey);
        }
        Ok(Self(bytes))
    }

    /// Parses a 64-character hexadecimal string into a validated [`Ed25519PublicKey`].
    pub fn from_hex(hex_str: &str) -> Result<Self, CheckpointError> {
        let mut bytes = [0u8; 32];
        hex::decode_to_slice(hex_str, &mut bytes).map_err(|_| CheckpointError::InvalidPublicKey)?;
        Self::from_bytes(bytes)
    }

    /// Returns the raw 32-byte public key representation.
    pub fn as_bytes(&self) -> &[u8; 32] {
        &self.0
    }

    /// Encodes the public key as lowercase 64-character hexadecimal.
    pub fn to_hex(&self) -> String {
        hex::encode(self.0)
    }

    fn to_verifying_key(self) -> VerifyingKey {
        // Validated on construction in `from_bytes`.
        VerifyingKey::from_bytes(&self.0).expect("Ed25519PublicKey already validated")
    }
}

/// Ed25519 implementation of [`CheckpointSigner`] with [`ZeroizeOnDrop`] and redacted [`fmt::Debug`].
#[derive(ZeroizeOnDrop)]
pub struct Ed25519CheckpointSigner {
    #[zeroize(skip)]
    signer_id: String,
    signing_key: SigningKey,
}

impl fmt::Debug for Ed25519CheckpointSigner {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Ed25519CheckpointSigner")
            .field("signer_id", &self.signer_id)
            .field("signing_key", &"[REDACTED]")
            .finish()
    }
}

impl Ed25519CheckpointSigner {
    /// Derives an Ed25519 checkpoint signer from a 32-byte seed, using the lowercase
    /// hex public key as `signer_id`.
    pub fn from_seed(seed: SecretKey32) -> Self {
        let signing_key = SigningKey::from_bytes(seed.expose_secret());
        let signer_id = hex::encode(signing_key.verifying_key().to_bytes());
        Self {
            signer_id,
            signing_key,
        }
    }

    /// Derives an Ed25519 checkpoint signer from a 32-byte seed with an explicit `signer_id`.
    pub fn from_seed_with_id(
        seed: SecretKey32,
        signer_id: impl Into<String>,
    ) -> Result<Self, CheckpointError> {
        let signer_id = signer_id.into();
        if signer_id.is_empty() {
            return Err(CheckpointError::EmptySignerId);
        }
        let signing_key = SigningKey::from_bytes(seed.expose_secret());
        Ok(Self {
            signer_id,
            signing_key,
        })
    }

    /// Returns this signer's Ed25519 public key.
    pub fn public_key(&self) -> Ed25519PublicKey {
        Ed25519PublicKey(self.signing_key.verifying_key().to_bytes())
    }

    /// Returns a matching [`Ed25519CheckpointVerifier`] bound to this signer's ID and key.
    pub fn verifier(&self) -> Ed25519CheckpointVerifier {
        Ed25519CheckpointVerifier {
            verifying_key: self.signing_key.verifying_key(),
            expected_signer_id: Some(self.signer_id.clone()),
        }
    }
}

impl CheckpointSigner for Ed25519CheckpointSigner {
    fn signer_id(&self) -> &str {
        &self.signer_id
    }

    fn sign_checkpoint(
        &self,
        payload: &CheckpointPayload,
    ) -> Result<SignedCheckpoint, CheckpointError> {
        let msg = canonical_checkpoint_bytes(payload);
        let signature = self.signing_key.sign(&msg);
        Ok(SignedCheckpoint {
            payload: payload.clone(),
            signer_id: self.signer_id.clone(),
            signature_hex: hex::encode(signature.to_bytes()),
        })
    }
}

/// Strict Ed25519 implementation of [`CheckpointVerifier`].
#[derive(Debug, Clone)]
pub struct Ed25519CheckpointVerifier {
    verifying_key: VerifyingKey,
    expected_signer_id: Option<String>,
}

impl Ed25519CheckpointVerifier {
    /// Creates a verifier bound to `public_key` and its lowercase hex representation as `signer_id`.
    pub fn new(public_key: Ed25519PublicKey) -> Self {
        Self {
            verifying_key: public_key.to_verifying_key(),
            expected_signer_id: Some(public_key.to_hex()),
        }
    }

    /// Creates a verifier bound to `public_key` and an explicit `signer_id`.
    pub fn with_signer_id(
        public_key: Ed25519PublicKey,
        signer_id: impl Into<String>,
    ) -> Result<Self, CheckpointError> {
        let signer_id = signer_id.into();
        if signer_id.is_empty() {
            return Err(CheckpointError::EmptySignerId);
        }
        Ok(Self {
            verifying_key: public_key.to_verifying_key(),
            expected_signer_id: Some(signer_id),
        })
    }

    /// Creates a verifier that checks `public_key` without restricting `signer_id`.
    pub fn any_signer_id(public_key: Ed25519PublicKey) -> Self {
        Self {
            verifying_key: public_key.to_verifying_key(),
            expected_signer_id: None,
        }
    }

    /// Returns the underlying public key.
    pub fn public_key(&self) -> Ed25519PublicKey {
        Ed25519PublicKey(self.verifying_key.to_bytes())
    }
}

impl CheckpointVerifier for Ed25519CheckpointVerifier {
    fn verify_checkpoint(&self, checkpoint: &SignedCheckpoint) -> Result<(), CheckpointError> {
        if let Some(expected) = &self.expected_signer_id {
            if checkpoint.signer_id != *expected {
                return Err(CheckpointError::SignerIdMismatch {
                    expected: expected.clone(),
                    actual: checkpoint.signer_id.clone(),
                });
            }
        }
        let mut sig_bytes = [0u8; 64];
        hex::decode_to_slice(&checkpoint.signature_hex, &mut sig_bytes)
            .map_err(|_| CheckpointError::InvalidSignatureEncoding)?;
        let signature = Signature::from_bytes(&sig_bytes);
        let msg = canonical_checkpoint_bytes(&checkpoint.payload);
        self.verifying_key
            .verify_strict(&msg, &signature)
            .map_err(|_| CheckpointError::InvalidSignature)
    }
}

/// Dispatches single-checkpoint verification across multiple trusted `signer_id`s
/// (for example during key rotation).
#[derive(Debug, Clone, Default)]
pub struct MultiKeyCheckpointVerifier {
    verifiers: BTreeMap<String, Ed25519CheckpointVerifier>,
}

impl MultiKeyCheckpointVerifier {
    /// Creates an empty multi-key verifier.
    pub fn new() -> Self {
        Self::default()
    }

    /// Registers a trusted signer under `signer_id`.
    ///
    /// Note: this method replaces any existing key for `signer_id`. Prefer
    /// [`Self::try_insert`] to fail closed on duplicate signer IDs.
    pub fn insert(
        &mut self,
        signer_id: impl Into<String>,
        public_key: Ed25519PublicKey,
    ) -> Result<(), CheckpointError> {
        let signer_id = signer_id.into();
        let verifier = Ed25519CheckpointVerifier::with_signer_id(public_key, signer_id.clone())?;
        self.verifiers.insert(signer_id, verifier);
        Ok(())
    }

    /// Registers a trusted signer under `signer_id`, failing closed with
    /// [`CheckpointError::DuplicateTrustedSigner`] if `signer_id` is already present.
    pub fn try_insert(
        &mut self,
        signer_id: impl Into<String>,
        public_key: Ed25519PublicKey,
    ) -> Result<(), CheckpointError> {
        let signer_id = signer_id.into();
        if self.verifiers.contains_key(&signer_id) {
            return Err(CheckpointError::DuplicateTrustedSigner(signer_id));
        }
        let verifier = Ed25519CheckpointVerifier::with_signer_id(public_key, signer_id.clone())?;
        self.verifiers.insert(signer_id, verifier);
        Ok(())
    }
}

impl CheckpointVerifier for MultiKeyCheckpointVerifier {
    fn verify_checkpoint(&self, checkpoint: &SignedCheckpoint) -> Result<(), CheckpointError> {
        let Some(verifier) = self.verifiers.get(&checkpoint.signer_id) else {
            return Err(CheckpointError::UnknownSigner(checkpoint.signer_id.clone()));
        };
        verifier.verify_checkpoint(checkpoint)
    }
}

/// Encodes `payload` into its domain-separated, length-prefixed canonical signing bytes:
///
/// `"circula.checkpoint.v1\n"` || `len_be64(network_id)` || `network_id` ||
/// `be64(audit_seq)` || `len_be64(audit_hash)` || `audit_hash` ||
/// `be64(ledger_seq)` || `be64(backup_seq)` || `be64(created_at_ms)`.
pub fn canonical_checkpoint_bytes(payload: &CheckpointPayload) -> Vec<u8> {
    let cap = CHECKPOINT_DOMAIN_V1
        .len()
        .saturating_add(8)
        .saturating_add(payload.network_id.len())
        .saturating_add(8)
        .saturating_add(8)
        .saturating_add(payload.audit_hash.len())
        .saturating_add(8)
        .saturating_add(8)
        .saturating_add(8);
    let mut out = Vec::with_capacity(cap);
    out.extend_from_slice(CHECKPOINT_DOMAIN_V1);
    push_len_prefixed(&mut out, payload.network_id.as_bytes());
    out.extend_from_slice(&payload.audit_seq.to_be_bytes());
    push_len_prefixed(&mut out, payload.audit_hash.as_bytes());
    out.extend_from_slice(&payload.ledger_seq.to_be_bytes());
    out.extend_from_slice(&payload.backup_seq.to_be_bytes());
    out.extend_from_slice(&payload.created_at_ms.to_be_bytes());
    out
}

/// Validates structural invariants of a [`CheckpointPayload`] (non-negative sequence
/// numbers and `audit_hash` empty iff `audit_seq == 0`).
pub fn validate_payload_invariants(payload: &CheckpointPayload) -> Result<(), RollbackError> {
    if payload.audit_seq < 0 {
        return Err(RollbackError::NegativeSequence {
            field: "audit_seq",
            value: payload.audit_seq,
        });
    }
    if payload.ledger_seq < 0 {
        return Err(RollbackError::NegativeSequence {
            field: "ledger_seq",
            value: payload.ledger_seq,
        });
    }
    if payload.backup_seq < 0 {
        return Err(RollbackError::NegativeSequence {
            field: "backup_seq",
            value: payload.backup_seq,
        });
    }
    if (payload.audit_seq == 0) != payload.audit_hash.is_empty() {
        return Err(RollbackError::InvalidAuditHashState);
    }
    Ok(())
}

fn verify_payload_progression(
    previous: &CheckpointPayload,
    candidate: &CheckpointPayload,
) -> Result<(), RollbackError> {
    validate_payload_invariants(previous)?;
    validate_payload_invariants(candidate)?;

    if previous.network_id != candidate.network_id {
        return Err(RollbackError::NetworkIdMismatch {
            previous: previous.network_id.clone(),
            candidate: candidate.network_id.clone(),
        });
    }
    if candidate.audit_seq < previous.audit_seq {
        return Err(RollbackError::AuditSeqRollback {
            previous: previous.audit_seq,
            candidate: candidate.audit_seq,
        });
    }
    if candidate.audit_seq == previous.audit_seq
        && !ct_eq_slices(
            previous.audit_hash.as_bytes(),
            candidate.audit_hash.as_bytes(),
        )
    {
        return Err(RollbackError::AuditHashEquivocation {
            seq: candidate.audit_seq,
        });
    }
    if candidate.ledger_seq < previous.ledger_seq {
        return Err(RollbackError::LedgerSeqRollback {
            previous: previous.ledger_seq,
            candidate: candidate.ledger_seq,
        });
    }
    if candidate.backup_seq < previous.backup_seq {
        return Err(RollbackError::BackupSeqRollback {
            previous: previous.backup_seq,
            candidate: candidate.backup_seq,
        });
    }
    Ok(())
}

/// Verifies both checkpoints cryptographically and enforces monotonic non-rollback
/// progression without equivocation.
pub fn verify_monotonic_progression(
    previous: &SignedCheckpoint,
    candidate: &SignedCheckpoint,
    verifier: &impl CheckpointVerifier,
) -> Result<(), RollbackError> {
    verifier
        .verify_checkpoint(previous)
        .map_err(RollbackError::InvalidPreviousSignature)?;
    verifier
        .verify_checkpoint(candidate)
        .map_err(RollbackError::InvalidCandidateSignature)?;
    verify_payload_progression(&previous.payload, &candidate.payload)
}

/// Verifies an M-of-N threshold quorum checkpoint against a map of trusted verifiers,
/// rejecting empty signer IDs, duplicate signers, unknown signers, invalid signatures, and
/// insufficient quorum.
pub fn verify_quorum_checkpoint<V: CheckpointVerifier>(
    checkpoint: &QuorumCheckpoint,
    trusted_verifiers: &BTreeMap<String, V>,
    threshold: usize,
) -> Result<QuorumVerification, QuorumError> {
    if trusted_verifiers.contains_key("") {
        return Err(QuorumError::EmptySignerId);
    }
    let total_trusted = trusted_verifiers.len();
    if threshold == 0 || threshold > total_trusted {
        return Err(QuorumError::InvalidThreshold {
            threshold,
            total_trusted,
        });
    }

    let mut seen = BTreeSet::new();
    let mut verified_signers = Vec::with_capacity(checkpoint.attestations.len());

    for att in &checkpoint.attestations {
        if att.signer_id.is_empty() {
            return Err(QuorumError::EmptySignerId);
        }
        if !seen.insert(att.signer_id.as_str()) {
            return Err(QuorumError::DuplicateSigner(att.signer_id.clone()));
        }
        let Some(verifier) = trusted_verifiers.get(&att.signer_id) else {
            return Err(QuorumError::UnknownSigner(att.signer_id.clone()));
        };
        let signed = SignedCheckpoint {
            payload: checkpoint.payload.clone(),
            signer_id: att.signer_id.clone(),
            signature_hex: att.signature_hex.clone(),
        };
        verifier
            .verify_checkpoint(&signed)
            .map_err(|source| QuorumError::InvalidSignature {
                signer_id: att.signer_id.clone(),
                source,
            })?;
        verified_signers.push(att.signer_id.clone());
    }

    if verified_signers.len() < threshold {
        return Err(QuorumError::InsufficientQuorum {
            verified: verified_signers.len(),
            required: threshold,
        });
    }

    Ok(QuorumVerification {
        verified_signers,
        threshold,
        total_trusted,
    })
}

/// Validated M-of-N Ed25519 quorum verifier that also forbids aliasing the same
/// Ed25519 public key under multiple signer IDs.
#[derive(Debug, Clone)]
pub struct Ed25519QuorumVerifier {
    verifiers: BTreeMap<String, Ed25519CheckpointVerifier>,
    threshold: usize,
}

impl Ed25519QuorumVerifier {
    /// Builds a validated M-of-N Ed25519 quorum verifier.
    pub fn new(
        signers: impl IntoIterator<Item = (String, Ed25519PublicKey)>,
        threshold: usize,
    ) -> Result<Self, QuorumError> {
        let mut verifiers = BTreeMap::new();
        let mut seen_keys = BTreeSet::new();
        for (signer_id, public_key) in signers {
            if signer_id.is_empty() {
                return Err(QuorumError::EmptySignerId);
            }
            if verifiers.contains_key(&signer_id) {
                return Err(QuorumError::DuplicateTrustedSigner(signer_id));
            }
            if !seen_keys.insert(*public_key.as_bytes()) {
                return Err(QuorumError::DuplicateTrustedPublicKey);
            }
            let verifier = Ed25519CheckpointVerifier::with_signer_id(public_key, signer_id.clone())
                .map_err(|_| QuorumError::EmptySignerId)?;
            verifiers.insert(signer_id, verifier);
        }

        let total_trusted = verifiers.len();
        if threshold == 0 || threshold > total_trusted {
            return Err(QuorumError::InvalidThreshold {
                threshold,
                total_trusted,
            });
        }

        Ok(Self {
            verifiers,
            threshold,
        })
    }

    /// Verifies that `checkpoint` satisfies the M-of-N quorum policy.
    pub fn verify(&self, checkpoint: &QuorumCheckpoint) -> Result<QuorumVerification, QuorumError> {
        verify_quorum_checkpoint(checkpoint, &self.verifiers, self.threshold)
    }

    /// Verifies both quorum checkpoints and enforces monotonic progression without equivocation.
    pub fn verify_monotonic_progression(
        &self,
        previous: &QuorumCheckpoint,
        candidate: &QuorumCheckpoint,
    ) -> Result<(), QuorumRollbackError> {
        self.verify(previous)
            .map_err(QuorumRollbackError::InvalidPreviousQuorum)?;
        self.verify(candidate)
            .map_err(QuorumRollbackError::InvalidCandidateQuorum)?;
        verify_payload_progression(&previous.payload, &candidate.payload)
            .map_err(QuorumRollbackError::Progression)
    }
}

/// Errors produced when cross-checking a checkpoint against a live audit chain
/// and live ledger sequence (CPS-013 §6.4(4)).
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum CheckpointChainError {
    /// Single-signer checkpoint Ed25519 signature failed verification.
    InvalidSignature(CheckpointError),
    /// M-of-N threshold quorum failed verification.
    InvalidQuorum(QuorumError),
    /// Checkpoint payload violated structural invariants (`validate_payload_invariants`).
    InvalidPayload(RollbackError),
    /// An event in `events` belonged to a different `network_id` scope than the checkpoint.
    ScopeMismatch {
        /// Expected scope (`payload.network_id`).
        expected: String,
        /// Actual `event.network_id` encountered.
        actual: String,
        /// Sequence number of the mismatched event.
        seq: i64,
    },
    /// The supplied audit chain failed [`verify_audit_chain`] integrity checks.
    AuditChainInvalid(Vec<AuditFinding>),
    /// Caller supplied a negative `live_ledger_seq`.
    NegativeLiveLedgerSeq(i64),
    /// Live ledger sequence regressed behind the checkpoint's attested `ledger_seq`.
    LedgerSeqBehind {
        /// Ledger sequence attested in the checkpoint.
        checkpoint: i64,
        /// Live ledger sequence supplied by the caller.
        live: i64,
    },
    /// Checkpoint's `audit_seq` is absent from the live audit chain (truncation or rollback).
    AuditSeqMissing {
        /// Audit sequence attested in the checkpoint.
        checkpoint_seq: i64,
        /// Highest sequence observed in the live audit chain (`0` if empty).
        live_last_seq: i64,
    },
    /// Live audit event at `payload.audit_seq` has a different hash than `payload.audit_hash`.
    AuditHashMismatch {
        /// Audit sequence where the hash differed.
        seq: i64,
    },
}

impl fmt::Display for CheckpointChainError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidSignature(e) => write!(f, "checkpoint signature invalid: {e}"),
            Self::InvalidQuorum(e) => write!(f, "checkpoint quorum invalid: {e}"),
            Self::InvalidPayload(e) => write!(f, "checkpoint payload invalid: {e}"),
            Self::ScopeMismatch {
                expected,
                actual,
                seq,
            } => write!(
                f,
                "audit event {seq} scope {actual:?} does not match checkpoint scope {expected:?}"
            ),
            Self::AuditChainInvalid(findings) => write!(
                f,
                "live audit chain failed verification with {} finding(s)",
                findings.len()
            ),
            Self::NegativeLiveLedgerSeq(seq) => {
                write!(f, "live ledger_seq must be non-negative, got {seq}")
            }
            Self::LedgerSeqBehind { checkpoint, live } => write!(
                f,
                "live ledger_seq {live} is behind checkpoint ledger_seq {checkpoint}"
            ),
            Self::AuditSeqMissing {
                checkpoint_seq,
                live_last_seq,
            } => write!(
                f,
                "checkpoint audit_seq {checkpoint_seq} is missing from live audit chain (ends at {live_last_seq})"
            ),
            Self::AuditHashMismatch { seq } => write!(
                f,
                "live audit event {seq} hash does not match checkpoint audit_hash"
            ),
        }
    }
}

impl core::error::Error for CheckpointChainError {}

/// Cross-checks an already-authenticated [`CheckpointPayload`] against a live
/// audit chain and live `ledger_seq` per CPS-013 §6.4(4).
///
/// Prefer [`verify_checkpoint_against_audit_chain`] or
/// [`verify_quorum_checkpoint_against_audit_chain`] so cryptographic
/// authentication is enforced before payload or chain checks.
pub fn verify_payload_against_audit_chain(
    payload: &CheckpointPayload,
    events: &[AuditEventRecord],
    expected_head: Option<(i64, &str)>,
    live_ledger_seq: i64,
) -> Result<AuditChainReport, CheckpointChainError> {
    validate_payload_invariants(payload).map_err(CheckpointChainError::InvalidPayload)?;

    if live_ledger_seq < 0 {
        return Err(CheckpointChainError::NegativeLiveLedgerSeq(live_ledger_seq));
    }

    for ev in events {
        if ev.network_id != payload.network_id {
            return Err(CheckpointChainError::ScopeMismatch {
                expected: payload.network_id.clone(),
                actual: ev.network_id.clone(),
                seq: ev.seq,
            });
        }
    }

    let report = verify_audit_chain(events, expected_head);
    if !report.is_valid() {
        return Err(CheckpointChainError::AuditChainInvalid(report.findings));
    }

    if live_ledger_seq < payload.ledger_seq {
        return Err(CheckpointChainError::LedgerSeqBehind {
            checkpoint: payload.ledger_seq,
            live: live_ledger_seq,
        });
    }

    if payload.audit_seq > 0 {
        if report.last_seq < payload.audit_seq {
            return Err(CheckpointChainError::AuditSeqMissing {
                checkpoint_seq: payload.audit_seq,
                live_last_seq: report.last_seq,
            });
        }
        let target = events.iter().find(|ev| ev.seq == payload.audit_seq).ok_or(
            CheckpointChainError::AuditSeqMissing {
                checkpoint_seq: payload.audit_seq,
                live_last_seq: report.last_seq,
            },
        )?;
        if !ct_eq_slices(target.hash.as_bytes(), payload.audit_hash.as_bytes()) {
            return Err(CheckpointChainError::AuditHashMismatch {
                seq: payload.audit_seq,
            });
        }
    }

    Ok(report)
}

/// Verifies a single-signer [`SignedCheckpoint`] cryptographically FIRST (per
/// CPS-013 §6.4(1)) and then cross-checks its payload against the live audit
/// chain and `live_ledger_seq` (CPS-013 §6.4(4)).
pub fn verify_checkpoint_against_audit_chain(
    checkpoint: &SignedCheckpoint,
    verifier: &impl CheckpointVerifier,
    events: &[AuditEventRecord],
    expected_head: Option<(i64, &str)>,
    live_ledger_seq: i64,
) -> Result<AuditChainReport, CheckpointChainError> {
    verifier
        .verify_checkpoint(checkpoint)
        .map_err(CheckpointChainError::InvalidSignature)?;
    verify_payload_against_audit_chain(&checkpoint.payload, events, expected_head, live_ledger_seq)
}

/// Verifies an M-of-N [`QuorumCheckpoint`] cryptographically FIRST (per
/// CPS-013 §6.4(1)) and then cross-checks its payload against the live audit
/// chain and `live_ledger_seq` (CPS-013 §6.4(4)).
pub fn verify_quorum_checkpoint_against_audit_chain(
    checkpoint: &QuorumCheckpoint,
    quorum: &Ed25519QuorumVerifier,
    events: &[AuditEventRecord],
    expected_head: Option<(i64, &str)>,
    live_ledger_seq: i64,
) -> Result<(QuorumVerification, AuditChainReport), CheckpointChainError> {
    let quorum_verification = quorum
        .verify(checkpoint)
        .map_err(CheckpointChainError::InvalidQuorum)?;
    let report = verify_payload_against_audit_chain(
        &checkpoint.payload,
        events,
        expected_head,
        live_ledger_seq,
    )?;
    Ok((quorum_verification, report))
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::format;
    use alloc::string::ToString;
    use alloc::vec;

    fn signer(seed_byte: u8, id: &str) -> Ed25519CheckpointSigner {
        Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes([seed_byte; 32]), id)
            .expect("signer")
    }

    fn base_payload() -> CheckpointPayload {
        CheckpointPayload {
            network_id: "net-alpha".to_string(),
            audit_seq: 10,
            audit_hash: "a".repeat(64),
            ledger_seq: 42,
            backup_seq: 7,
            created_at_ms: 1_700_000_000_000,
        }
    }

    #[test]
    fn ed25519_signer_debug_redacts_secret_key() {
        let s = signer(0x42, "op-1");
        let rendered = format!("{s:?}");
        assert!(rendered.contains("op-1"));
        assert!(rendered.contains("[REDACTED]"));
        assert!(!rendered.contains("424242"));
    }

    #[test]
    fn canonical_checkpoint_bytes_has_domain_prefix_and_no_boundary_collisions() {
        let p1 = CheckpointPayload {
            network_id: "ab".to_string(),
            audit_seq: 1,
            audit_hash: "c".to_string(),
            ledger_seq: 2,
            backup_seq: 3,
            created_at_ms: 4,
        };
        let p2 = CheckpointPayload {
            network_id: "a".to_string(),
            audit_seq: 1,
            audit_hash: "bc".to_string(),
            ledger_seq: 2,
            backup_seq: 3,
            created_at_ms: 4,
        };
        let b1 = canonical_checkpoint_bytes(&p1);
        let b2 = canonical_checkpoint_bytes(&p2);
        assert!(b1.starts_with(CHECKPOINT_DOMAIN_V1));
        assert_ne!(b1, b2);
    }

    #[test]
    fn canonical_checkpoint_bytes_matches_cps013_layout_exactly() {
        // CPS-013 section 6.2: domain || U64_BE(len) || network_id || I64_BE(audit_seq)
        // || U64_BE(len) || audit_hash || I64_BE(ledger_seq) || I64_BE(backup_seq)
        // || I64_BE(created_at_ms).
        let payload = CheckpointPayload {
            network_id: "net-1".to_string(),
            audit_seq: 5,
            audit_hash: "abc".to_string(),
            ledger_seq: 6,
            backup_seq: 7,
            created_at_ms: -8,
        };
        let mut want = Vec::new();
        want.extend_from_slice(b"circula.checkpoint.v1\n");
        want.extend_from_slice(&5u64.to_be_bytes());
        want.extend_from_slice(b"net-1");
        want.extend_from_slice(&5i64.to_be_bytes());
        want.extend_from_slice(&3u64.to_be_bytes());
        want.extend_from_slice(b"abc");
        want.extend_from_slice(&6i64.to_be_bytes());
        want.extend_from_slice(&7i64.to_be_bytes());
        want.extend_from_slice(&(-8i64).to_be_bytes());
        assert_eq!(canonical_checkpoint_bytes(&payload), want);
    }

    #[test]
    fn ed25519_sign_and_verify_roundtrip_and_forged_signature_rejection() {
        let s1 = signer(0x11, "witness-1");
        let s2 = signer(0x22, "witness-2");
        let v1 = s1.verifier();
        let payload = base_payload();

        let signed = s1.sign_checkpoint(&payload).expect("sign");
        assert_eq!(v1.verify_checkpoint(&signed), Ok(()));

        // Wrong verifier key fails
        assert_eq!(
            s2.verifier().verify_checkpoint(&signed),
            Err(CheckpointError::SignerIdMismatch {
                expected: "witness-2".to_string(),
                actual: "witness-1".to_string(),
            })
        );
        assert_eq!(
            Ed25519CheckpointVerifier::any_signer_id(s2.public_key()).verify_checkpoint(&signed),
            Err(CheckpointError::InvalidSignature)
        );

        // Mutating any payload field invalidates signature
        let mut tampered_audit = signed.clone();
        tampered_audit.payload.audit_seq += 1;
        assert_eq!(
            v1.verify_checkpoint(&tampered_audit),
            Err(CheckpointError::InvalidSignature)
        );

        let mut tampered_net = signed.clone();
        tampered_net.payload.network_id = "net-beta".to_string();
        assert_eq!(
            v1.verify_checkpoint(&tampered_net),
            Err(CheckpointError::InvalidSignature)
        );

        // Forged 1-bit flip in signature fails
        let mut forged = signed.clone();
        let first = if forged.signature_hex.starts_with('0') {
            "1"
        } else {
            "0"
        };
        forged.signature_hex.replace_range(0..1, first);
        assert_eq!(
            v1.verify_checkpoint(&forged),
            Err(CheckpointError::InvalidSignature)
        );

        // All-zero small-order signature fails
        let mut zero_sig = signed.clone();
        zero_sig.signature_hex = "00".repeat(64);
        assert_eq!(
            v1.verify_checkpoint(&zero_sig),
            Err(CheckpointError::InvalidSignature)
        );

        // Malformed hex fails
        let mut bad_hex = signed;
        bad_hex.signature_hex = "not-hex".to_string();
        assert_eq!(
            v1.verify_checkpoint(&bad_hex),
            Err(CheckpointError::InvalidSignatureEncoding)
        );
    }

    #[test]
    fn verify_monotonic_progression_accepts_advancing_and_idempotent_checkpoints() {
        let s = signer(0x33, "op-a");
        let v = s.verifier();
        let prev = s.sign_checkpoint(&base_payload()).unwrap();

        // Identical checkpoint (idempotent re-check) is allowed
        assert_eq!(verify_monotonic_progression(&prev, &prev, &v), Ok(()));

        // Backup advances while audit stays at same seq & same hash
        let mut same_audit = base_payload();
        same_audit.backup_seq += 1;
        same_audit.created_at_ms += 10_000;
        let cand_same_audit = s.sign_checkpoint(&same_audit).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_same_audit, &v),
            Ok(())
        );

        // All sequence numbers advance (even if wall clock skewed slightly backward)
        let mut advanced = base_payload();
        advanced.audit_seq = 15;
        advanced.audit_hash = "b".repeat(64);
        advanced.ledger_seq = 50;
        advanced.backup_seq = 8;
        advanced.created_at_ms -= 500;
        let cand_adv = s.sign_checkpoint(&advanced).unwrap();
        assert_eq!(verify_monotonic_progression(&prev, &cand_adv, &v), Ok(()));
    }

    #[test]
    fn verify_monotonic_progression_rejects_forgery_substitution_rollbacks_and_equivocation() {
        let s = signer(0x44, "op-b");
        let v = s.verifier();
        let prev = s.sign_checkpoint(&base_payload()).unwrap();

        // 1. Forged previous signature
        let mut forged_prev = prev.clone();
        forged_prev.signature_hex = "ff".repeat(64);
        assert!(matches!(
            verify_monotonic_progression(&forged_prev, &prev, &v),
            Err(RollbackError::InvalidPreviousSignature(
                CheckpointError::InvalidSignature
            ))
        ));

        // 2. Forged candidate signature
        let mut forged_cand = prev.clone();
        forged_cand.payload.backup_seq += 1;
        assert!(matches!(
            verify_monotonic_progression(&prev, &forged_cand, &v),
            Err(RollbackError::InvalidCandidateSignature(
                CheckpointError::InvalidSignature
            ))
        ));

        // 3. Network ID substitution
        let mut wrong_net = base_payload();
        wrong_net.network_id = "net-other".to_string();
        wrong_net.backup_seq += 1;
        let cand_net = s.sign_checkpoint(&wrong_net).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_net, &v),
            Err(RollbackError::NetworkIdMismatch {
                previous: "net-alpha".to_string(),
                candidate: "net-other".to_string(),
            })
        );

        // 4. Audit-seq rollback
        let mut audit_rb = base_payload();
        audit_rb.audit_seq = 9;
        audit_rb.backup_seq = 8;
        let cand_audit_rb = s.sign_checkpoint(&audit_rb).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_audit_rb, &v),
            Err(RollbackError::AuditSeqRollback {
                previous: 10,
                candidate: 9,
            })
        );

        // 5. Hash equivocation at the same audit_seq
        let mut equiv = base_payload();
        equiv.audit_hash = "c".repeat(64);
        equiv.backup_seq = 8;
        let cand_equiv = s.sign_checkpoint(&equiv).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_equiv, &v),
            Err(RollbackError::AuditHashEquivocation { seq: 10 })
        );

        // 6. Ledger-seq rollback
        let mut ledger_rb = base_payload();
        ledger_rb.ledger_seq = 41;
        ledger_rb.backup_seq = 8;
        let cand_ledger_rb = s.sign_checkpoint(&ledger_rb).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_ledger_rb, &v),
            Err(RollbackError::LedgerSeqRollback {
                previous: 42,
                candidate: 41,
            })
        );

        // 7. Backup-seq rollback
        let mut backup_rb = base_payload();
        backup_rb.backup_seq = 6;
        let cand_backup_rb = s.sign_checkpoint(&backup_rb).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_backup_rb, &v),
            Err(RollbackError::BackupSeqRollback {
                previous: 7,
                candidate: 6,
            })
        );

        // 8. Negative sequence rejected
        let mut neg = base_payload();
        neg.audit_seq = -1;
        let cand_neg = s.sign_checkpoint(&neg).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_neg, &v),
            Err(RollbackError::NegativeSequence {
                field: "audit_seq",
                value: -1,
            })
        );

        // 9. Non-zero audit_seq with empty audit_hash rejected
        let mut empty_hash = base_payload();
        empty_hash.audit_hash.clear();
        let cand_empty = s.sign_checkpoint(&empty_hash).unwrap();
        assert_eq!(
            verify_monotonic_progression(&prev, &cand_empty, &v),
            Err(RollbackError::InvalidAuditHashState)
        );
    }

    #[test]
    fn quorum_2_of_3_verifies_valid_pairs_and_rejects_duplicates_forgeries_and_shortfalls() {
        let op1 = signer(0x01, "operator-1");
        let op2 = signer(0x02, "operator-2");
        let op3 = signer(0x03, "operator-3");
        let rogue = signer(0x99, "rogue");

        let quorum = Ed25519QuorumVerifier::new(
            vec![
                ("operator-1".to_string(), op1.public_key()),
                ("operator-2".to_string(), op2.public_key()),
                ("operator-3".to_string(), op3.public_key()),
            ],
            2,
        )
        .expect("2-of-3 quorum");

        // Duplicate public key under a different alias MUST be rejected at construction
        assert_eq!(
            Ed25519QuorumVerifier::new(
                vec![
                    ("operator-1".to_string(), op1.public_key()),
                    ("operator-1-alias".to_string(), op1.public_key()),
                ],
                2,
            )
            .unwrap_err(),
            QuorumError::DuplicateTrustedPublicKey
        );

        // Invalid thresholds (0 or > N) MUST be rejected
        assert_eq!(
            Ed25519QuorumVerifier::new(vec![("operator-1".to_string(), op1.public_key())], 0)
                .unwrap_err(),
            QuorumError::InvalidThreshold {
                threshold: 0,
                total_trusted: 1,
            }
        );
        assert_eq!(
            Ed25519QuorumVerifier::new(vec![("operator-1".to_string(), op1.public_key())], 2)
                .unwrap_err(),
            QuorumError::InvalidThreshold {
                threshold: 2,
                total_trusted: 1,
            }
        );

        let payload = base_payload();
        let sig1 = op1.sign_checkpoint(&payload).unwrap();
        let sig2 = op2.sign_checkpoint(&payload).unwrap();
        let sig3 = op3.sign_checkpoint(&payload).unwrap();
        let sig_rogue = rogue.sign_checkpoint(&payload).unwrap();

        // Valid 2-of-3 quorum (op1 + op3)
        let mut q_ok = QuorumCheckpoint::new(payload.clone());
        q_ok.push_signed(&sig1).unwrap();
        q_ok.push_signed(&sig3).unwrap();
        let res = quorum.verify(&q_ok).expect("2-of-3 should pass");
        assert_eq!(res.verified_signers, vec!["operator-1", "operator-3"]);
        assert_eq!(res.threshold, 2);
        assert_eq!(res.total_trusted, 3);

        // Duplicate signer attempting to fake 2-of-3 MUST be rejected!
        let mut q_dup = QuorumCheckpoint::new(payload.clone());
        q_dup.push_signed(&sig1).unwrap();
        q_dup.push_signed(&sig1).unwrap();
        assert_eq!(
            quorum.verify(&q_dup),
            Err(QuorumError::DuplicateSigner("operator-1".to_string()))
        );

        // Only 1-of-3 fails InsufficientQuorum
        let mut q_short = QuorumCheckpoint::new(payload.clone());
        q_short.push_signed(&sig2).unwrap();
        assert_eq!(
            quorum.verify(&q_short),
            Err(QuorumError::InsufficientQuorum {
                verified: 1,
                required: 2,
            })
        );

        // Unknown signer fails UnknownSigner
        let mut q_unknown = QuorumCheckpoint::new(payload.clone());
        q_unknown.push_signed(&sig1).unwrap();
        q_unknown.push_signed(&sig_rogue).unwrap();
        assert_eq!(
            quorum.verify(&q_unknown),
            Err(QuorumError::UnknownSigner("rogue".to_string()))
        );

        // 2 valid + 1 forged signature MUST still fail (no silent skip of forged sig!)
        let mut q_forged = QuorumCheckpoint::new(payload.clone());
        q_forged.push_signed(&sig1).unwrap();
        q_forged.push_signed(&sig2).unwrap();
        let mut bad_sig3 = sig3.clone();
        bad_sig3.signature_hex = "00".repeat(64);
        q_forged.push_signed(&bad_sig3).unwrap();
        assert_eq!(
            quorum.verify(&q_forged),
            Err(QuorumError::InvalidSignature {
                signer_id: "operator-3".to_string(),
                source: CheckpointError::InvalidSignature,
            })
        );

        // Quorum monotonic progression: advancing succeeds, rollback fails
        let mut next_payload = payload;
        next_payload.audit_seq = 12;
        next_payload.audit_hash = "d".repeat(64);
        next_payload.backup_seq = 8;
        let mut q_next = QuorumCheckpoint::new(next_payload.clone());
        q_next
            .push_signed(&op2.sign_checkpoint(&next_payload).unwrap())
            .unwrap();
        q_next
            .push_signed(&op3.sign_checkpoint(&next_payload).unwrap())
            .unwrap();

        assert_eq!(quorum.verify_monotonic_progression(&q_ok, &q_next), Ok(()));
        assert_eq!(
            quorum.verify_monotonic_progression(&q_next, &q_ok),
            Err(QuorumRollbackError::Progression(
                RollbackError::AuditSeqRollback {
                    previous: 12,
                    candidate: 10,
                }
            ))
        );
    }

    #[test]
    fn multi_key_verifier_supports_key_rotation_across_checkpoints() {
        let old_key = signer(0x55, "key-2026-q3");
        let new_key = signer(0x66, "key-2026-q4");

        let mut keyring = MultiKeyCheckpointVerifier::new();
        keyring
            .try_insert("key-2026-q3", old_key.public_key())
            .unwrap();
        keyring
            .try_insert("key-2026-q4", new_key.public_key())
            .unwrap();

        // Duplicate signer_id MUST fail closed instead of silently replacing the trusted key.
        assert_eq!(
            keyring.try_insert("key-2026-q3", new_key.public_key()),
            Err(CheckpointError::DuplicateTrustedSigner(
                "key-2026-q3".to_string()
            ))
        );

        let p1 = base_payload();
        let mut p2 = p1.clone();
        p2.audit_seq = 11;
        p2.audit_hash = "e".repeat(64);
        p2.backup_seq = 8;

        let c1 = old_key.sign_checkpoint(&p1).unwrap();
        let c2 = new_key.sign_checkpoint(&p2).unwrap();

        assert_eq!(verify_monotonic_progression(&c1, &c2, &keyring), Ok(()));

        // Original key under key-2026-q3 remains intact after rejected duplicate try_insert.
        assert_eq!(keyring.verify_checkpoint(&c1), Ok(()));

        // Unknown signer fails MultiKeyCheckpointVerifier
        let unknown = signer(0x77, "key-unknown");
        let c_unknown = unknown.sign_checkpoint(&p2).unwrap();
        assert_eq!(
            keyring.verify_checkpoint(&c_unknown),
            Err(CheckpointError::UnknownSigner("key-unknown".to_string()))
        );
    }

    #[test]
    fn strict_ed25519_rejects_weak_public_keys_and_malleable_non_canonical_signatures() {
        // Compile-time guarantee that Ed25519CheckpointSigner implements ZeroizeOnDrop
        fn assert_zeroize_on_drop<T: ZeroizeOnDrop>() {}
        assert_zeroize_on_drop::<Ed25519CheckpointSigner>();

        // Small-order curve points (identity [1, 0, ...] and order-4/8 points) MUST be rejected
        let mut identity_point = [0u8; 32];
        identity_point[0] = 1;
        assert_eq!(
            Ed25519PublicKey::from_bytes(identity_point),
            Err(CheckpointError::InvalidPublicKey)
        );
        assert_eq!(
            Ed25519PublicKey::from_bytes([0u8; 32]),
            Err(CheckpointError::InvalidPublicKey)
        );

        // Malleability check: adding Ed25519 group order L to S yields a non-canonical S >= L
        // that non-strict verifiers might mishandle; verify_strict MUST reject it.
        const ED25519_L: [u8; 32] = [
            0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58, 0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9,
            0xde, 0x14, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
            0x00, 0x00, 0x00, 0x10,
        ];
        let s = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes([0x88; 32]));
        assert_eq!(s.signer_id(), s.public_key().to_hex());

        let signed = s.sign_checkpoint(&base_payload()).unwrap();
        let mut raw_sig = [0u8; 64];
        hex::decode_to_slice(&signed.signature_hex, &mut raw_sig).unwrap();
        let mut carry: u16 = 0;
        for i in 0..32 {
            let sum = u16::from(raw_sig[32 + i]) + u16::from(ED25519_L[i]) + carry;
            raw_sig[32 + i] = (sum & 0xff) as u8;
            carry = sum >> 8;
        }
        assert_eq!(carry, 0, "S + L fits in 256 bits");

        let mut malleable = signed;
        malleable.signature_hex = hex::encode(raw_sig);
        assert_eq!(
            s.verifier().verify_checkpoint(&malleable),
            Err(CheckpointError::InvalidSignature)
        );
    }

    #[test]
    fn genesis_checkpoint_progression_and_quorum_payload_mismatch() {
        let s = signer(0x91, "genesis-op");
        let v = s.verifier();

        let genesis = CheckpointPayload {
            network_id: String::new(), // platform scope
            audit_seq: 0,
            audit_hash: String::new(),
            ledger_seq: 0,
            backup_seq: 1,
            created_at_ms: 1_700_000_000_000,
        };
        let first = CheckpointPayload {
            network_id: String::new(),
            audit_seq: 1,
            audit_hash: "1".repeat(64),
            ledger_seq: 0,
            backup_seq: 2,
            created_at_ms: 1_700_000_001_000,
        };
        let c_gen = s.sign_checkpoint(&genesis).unwrap();
        let c_first = s.sign_checkpoint(&first).unwrap();
        assert_eq!(verify_monotonic_progression(&c_gen, &c_first, &v), Ok(()));

        // audit_seq == 0 with non-empty hash is rejected
        let mut bad_gen = genesis.clone();
        bad_gen.audit_hash = "deadbeef".to_string();
        let c_bad_gen = s.sign_checkpoint(&bad_gen).unwrap();
        assert_eq!(
            verify_monotonic_progression(&c_bad_gen, &c_first, &v),
            Err(RollbackError::InvalidAuditHashState)
        );

        // QuorumCheckpoint::push_signed rejects mismatched payload
        let mut q = QuorumCheckpoint::new(genesis);
        assert_eq!(
            q.push_signed(&c_first),
            Err(CheckpointError::PayloadMismatch)
        );
    }

    #[test]
    fn non_canonical_ed25519_public_key_is_rejected_and_cannot_bypass_quorum_uniqueness() {
        // Construct a real non-weak Ed25519 curve point with canonical y < 19 so that
        // y + p = y + (2^255 - 19) fits in 255 bits with the exact same sign bit.
        let mut found: Option<([u8; 32], [u8; 32])> = None;
        for y in 2u8..19u8 {
            let mut canon = [0u8; 32];
            canon[0] = y;
            if let Ok(vk) = VerifyingKey::from_bytes(&canon) {
                if !vk.is_weak() && vk.to_edwards().compress().to_bytes() == canon {
                    // Add p = 2^255 - 19 (little-endian: [0xed, 0xff, ..., 0xff, 0x7f])
                    // preserving sign bit (0). Since y < 19, 0xed + y <= 0xff with zero carry.
                    let mut non_canon = [0xffu8; 32];
                    non_canon[0] = 0xed + y;
                    non_canon[31] = 0x7f | (canon[31] & 0x80);
                    found = Some((canon, non_canon));
                    break;
                }
            }
        }
        let (canon, non_canon) =
            found.expect("expected a valid non-weak Ed25519 point with y < 19");
        assert_ne!(canon, non_canon);

        // Confirm raw ed25519-dalek accepts the non-canonical encoding and decompresses it to
        // the exact same Edwards point, proving the test exercises our canonical check specifically.
        let raw_vk = VerifyingKey::from_bytes(&non_canon)
            .expect("raw VerifyingKey::from_bytes accepts non-canonical y + p");
        assert!(!raw_vk.is_weak());
        assert_eq!(raw_vk.to_edwards().compress().to_bytes(), canon);

        // Canonical encoding succeeds; non-canonical encoding MUST be rejected!
        let valid_pk = Ed25519PublicKey::from_bytes(canon).expect("canonical key must succeed");
        assert_eq!(
            Ed25519PublicKey::from_bytes(non_canon),
            Err(CheckpointError::InvalidPublicKey)
        );
        assert_eq!(
            Ed25519PublicKey::from_hex(&hex::encode(non_canon)),
            Err(CheckpointError::InvalidPublicKey)
        );

        // Consequently, the same key cannot be aliased under a second signer_id in a quorum.
        assert_eq!(
            Ed25519QuorumVerifier::new(
                vec![
                    ("witness-a".to_string(), valid_pk),
                    ("witness-b".to_string(), valid_pk),
                ],
                2,
            )
            .unwrap_err(),
            QuorumError::DuplicateTrustedPublicKey
        );
    }

    #[test]
    fn verify_quorum_checkpoint_rejects_empty_signer_id_in_trusted_map_and_attestations() {
        let s1 = signer(0xA1, "op-1");
        let payload = base_payload();
        let sig1 = s1.sign_checkpoint(&payload).unwrap();

        // Empty key inside trusted_verifiers map MUST return EmptySignerId.
        let mut trusted_with_empty = BTreeMap::new();
        trusted_with_empty.insert(
            String::new(),
            Ed25519CheckpointVerifier::any_signer_id(s1.public_key()),
        );
        trusted_with_empty.insert("op-1".to_string(), s1.verifier());
        let mut q = QuorumCheckpoint::new(payload.clone());
        q.push_signed(&sig1).unwrap();
        assert_eq!(
            verify_quorum_checkpoint(&q, &trusted_with_empty, 1),
            Err(QuorumError::EmptySignerId)
        );

        // Empty signer_id in attestation MUST return EmptySignerId (not UnknownSigner).
        let mut trusted = BTreeMap::new();
        trusted.insert("op-1".to_string(), s1.verifier());
        let mut q_empty_att = QuorumCheckpoint::new(payload);
        q_empty_att.attestations.push(CheckpointAttestation {
            signer_id: String::new(),
            signature_hex: sig1.signature_hex,
        });
        assert_eq!(
            verify_quorum_checkpoint(&q_empty_att, &trusted, 1),
            Err(QuorumError::EmptySignerId)
        );
    }

    #[test]
    fn verify_checkpoint_and_quorum_against_audit_chain_enforce_sig_first_and_invariants() {
        let mut chain = Vec::new();
        let mut prev = String::new();
        for seq in 1..=4i64 {
            let mut ev = crate::audit::AuditEventRecord {
                prev_hash: prev.clone(),
                id: format!("ev-{seq}"),
                network_id: "net-alpha".to_string(),
                seq,
                occurred_at_ms: 1_700_000_000_000 + seq * 1_000,
                actor_type: "member".to_string(),
                action: "transaction.completed".to_string(),
                ..Default::default()
            };
            let h = crate::audit::audit_hash(&ev);
            ev.hash = h.clone();
            prev = h;
            chain.push(ev);
        }
        let head = (4i64, chain[3].hash.as_str());

        let op1 = signer(0xB1, "op-1");
        let op2 = signer(0xB2, "op-2");
        let quorum = Ed25519QuorumVerifier::new(
            vec![
                ("op-1".to_string(), op1.public_key()),
                ("op-2".to_string(), op2.public_key()),
            ],
            2,
        )
        .unwrap();

        let payload = CheckpointPayload {
            network_id: "net-alpha".to_string(),
            audit_seq: 2,
            audit_hash: chain[1].hash.clone(),
            ledger_seq: 10,
            backup_seq: 1,
            created_at_ms: 1_700_000_005_000,
        };
        let signed = op1.sign_checkpoint(&payload).unwrap();
        let mut q_cp = QuorumCheckpoint::new(payload.clone());
        q_cp.push_signed(&signed).unwrap();
        q_cp.push_signed(&op2.sign_checkpoint(&payload).unwrap())
            .unwrap();

        // Valid post-checkpoint growth (audit 2 -> 4, ledger 10 -> 15).
        let rep =
            verify_checkpoint_against_audit_chain(&signed, &op1.verifier(), &chain, Some(head), 15)
                .expect("single checkpoint cross-check");
        assert!(rep.is_valid());
        assert_eq!(rep.last_seq, 4);

        let (qv, qrep) =
            verify_quorum_checkpoint_against_audit_chain(&q_cp, &quorum, &chain, Some(head), 15)
                .expect("quorum cross-check");
        assert_eq!(qv.verified_signers, vec!["op-1", "op-2"]);
        assert_eq!(qrep.last_seq, 4);

        // Forged signature MUST fail BEFORE negative live_ledger_seq or broken chain!
        let mut forged = signed.clone();
        forged.signature_hex = "00".repeat(64);
        assert!(matches!(
            verify_checkpoint_against_audit_chain(&forged, &op1.verifier(), &[], None, -1),
            Err(CheckpointChainError::InvalidSignature(
                CheckpointError::InvalidSignature
            ))
        ));

        // Insufficient quorum MUST fail BEFORE chain/ledger checks!
        let mut short_q = QuorumCheckpoint::new(payload);
        short_q.push_signed(&signed).unwrap();
        assert!(matches!(
            verify_quorum_checkpoint_against_audit_chain(&short_q, &quorum, &[], None, -1),
            Err(CheckpointChainError::InvalidQuorum(
                QuorumError::InsufficientQuorum {
                    verified: 1,
                    required: 2
                }
            ))
        ));
    }
}
