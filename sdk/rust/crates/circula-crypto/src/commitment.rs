//! Canonical cryptographic state commitments, hash-chained ledger transitions,
//! and domain-separated Ed25519 state checkpoints (single-signer & M-of-N quorum).
//!
//! Matches Go `internal/statecommit/{canonical,commitment,checkpoint}.go`
//! byte-for-byte:
//! - Domain prefixes end with `'\n'` and are prefixed directly onto binary
//!   preimages (never length-prefixed).
//! - Variable-length fields use 64-bit big-endian length prefixes
//!   (`U64_BE(len) || bytes`) via [`crate::framing::push_len_prefixed`].
//! - All accounting conservation and balance checks use exact `i128` arithmetic
//!   (equivalent to Go's `math/big.Int` over bounded `±2^62` balances, preventing
//!   64-bit signed accumulator overflow) with zero floating-point operations.
//! - All digest, root, and hash comparisons use constant-time equality
//!   ([`crate::secret::ct_eq_slices`]), and lowercase 64-hex digest validation
//!   uses branchless constant-time decoding
//!   ([`crate::secret::ct_decode_hex_lower_slice`]).
//! - State checkpoint signatures reuse [`crate::checkpoint::Ed25519PublicKey`]
//!   and strict RFC 8032 Ed25519 verification (`verify_strict`), rejecting
//!   malleable scalars (`S >= L`), small-order torsion points, and non-canonical
//!   encodings (`y >= 2^255 - 19`).
//!
//! # Example
//!
//! ```
//! use circula_crypto::commitment::{
//!     compute_state_commitment, verify_snapshot_against_state_checkpoint,
//!     verify_state_commitment, AccountState, DomainContext, Ed25519StateCheckpointSigner,
//!     EntryRecord, LedgerSnapshotInput, StateCheckpointPayload, StateCheckpointSigner,
//!     PROTOCOL_VERSION_V1,
//! };
//! use circula_crypto::secret::SecretKey32;
//!
//! let snapshot = LedgerSnapshotInput {
//!     context: DomainContext {
//!         protocol_version: PROTOCOL_VERSION_V1.into(),
//!         instance_id: "inst-alpha.example.test".into(),
//!         network_id: "net-alpha".into(),
//!     },
//!     ledger_seq: 1,
//!     accounts: vec![
//!         AccountState {
//!             account_id: "acct-sys".into(),
//!             is_system: true,
//!             balance: -500,
//!         },
//!         AccountState {
//!             account_id: "acct-member-a".into(),
//!             is_system: false,
//!             balance: 500,
//!         },
//!     ],
//!     entries: vec![
//!         EntryRecord {
//!             entry_id: "ent-1d".into(),
//!             tx_id: "tx-1".into(),
//!             account_id: "acct-sys".into(),
//!             ledger_seq: 1,
//!             amount: -500,
//!             posted_at_ms: 1_700_000_001_000,
//!         },
//!         EntryRecord {
//!             entry_id: "ent-1c".into(),
//!             tx_id: "tx-1".into(),
//!             account_id: "acct-member-a".into(),
//!             ledger_seq: 1,
//!             amount: 500,
//!             posted_at_ms: 1_700_000_001_000,
//!         },
//!     ],
//!     audit: Vec::new(),
//! };
//!
//! let commitment = compute_state_commitment(&snapshot).expect("commitment");
//! verify_state_commitment(&snapshot, &commitment).expect("verified");
//!
//! let signer = Ed25519StateCheckpointSigner::from_seed_with_id(
//!     SecretKey32::from_bytes([0x11; 32]),
//!     "witness-1",
//! )
//! .expect("signer");
//! let payload = StateCheckpointPayload::new(&commitment, 1, 1_700_000_001_000).expect("payload");
//! let signed = signer.sign_state_checkpoint(&payload).expect("sign");
//! verify_snapshot_against_state_checkpoint(&snapshot, &signed, &signer.verifier())
//!     .expect("snapshot matches signed state checkpoint");
//! ```

use crate::checkpoint::{
    CheckpointAttestation, CheckpointError, Ed25519PublicKey, QuorumError, QuorumVerification,
};
use crate::framing::push_len_prefixed;
use crate::merkle::{
    hash_merkle_leaf, hash_merkle_node, merkle_root, MERKLE_DOMAIN_ACCOUNT_V1,
    MERKLE_DOMAIN_AUDIT_V1, MERKLE_DOMAIN_ENTRY_V1,
};
use crate::secret::{ct_decode_hex_lower_slice, ct_decode_hex_slice, ct_eq_slices, SecretKey32};
use alloc::collections::{BTreeMap, BTreeSet};
use alloc::string::String;
use alloc::vec::Vec;
use core::fmt;
use ed25519_dalek::{Signature, Signer, SigningKey, VerifyingKey};
use serde::{Deserialize, Deserializer, Serialize};
use sha2::{Digest, Sha256};
use zeroize::ZeroizeOnDrop;

/// Canonical v1 protocol version bound into [`DomainContext`].
pub const PROTOCOL_VERSION_V1: &str = "1.0.0";

/// Domain prefix for canonical [`StateCommitment`] preimages.
pub const DOMAIN_STATE_COMMITMENT_V1: &[u8] = b"circula.state.commitment.v1\n";

/// Domain prefix for canonical [`LedgerTransition`] preimages.
pub const DOMAIN_LEDGER_TRANSITION_V1: &[u8] = b"circula.ledger.transition.v1\n";

/// Domain prefix for canonical [`StateCheckpointPayload`] Ed25519 signing preimages.
pub const DOMAIN_STATE_CHECKPOINT_V1: &[u8] = b"circula.state.checkpoint.v1\n";

/// Maximum magnitude of any cached account balance (`±2^62`), matching
/// Circula's domain money bound and Go `statecommit.MaxBalance`.
pub const MAX_BALANCE: i64 = 1i64 << 62;

/// Deserializes a JSON `null` or missing array as an empty `Vec`, matching Go's
/// `encoding/json` representation of `nil` slices.
fn deserialize_null_default<'de, D, T>(deserializer: D) -> Result<Vec<T>, D::Error>
where
    D: Deserializer<'de>,
    T: Deserialize<'de>,
{
    Ok(Option::<Vec<T>>::deserialize(deserializer)?.unwrap_or_default())
}

/// Validates that `s` is exactly 64 lowercase ASCII hex characters (`0-9`, `a-f`)
/// using branchless constant-time hex decoding.
#[inline]
pub(crate) fn is_valid_lower_hex64(s: &str) -> bool {
    let mut decoded = [0u8; 32];
    ct_decode_hex_lower_slice(s.as_bytes(), &mut decoded)
}

/// Compares two hex digest strings in constant time.
#[inline]
fn ct_eq_hex(a: &str, b: &str) -> bool {
    ct_eq_slices(a.as_bytes(), b.as_bytes())
}

#[inline]
fn append_string(dst: &mut Vec<u8>, s: &str) {
    push_len_prefixed(dst, s.as_bytes());
}

#[inline]
fn append_int64(dst: &mut Vec<u8>, v: i64) {
    dst.extend_from_slice(&v.to_be_bytes());
}

#[inline]
fn append_bool(dst: &mut Vec<u8>, v: bool) {
    dst.push(u8::from(v));
}

#[inline]
fn append_domain_context(dst: &mut Vec<u8>, ctx: &DomainContext) {
    append_string(dst, &ctx.protocol_version);
    append_string(dst, &ctx.instance_id);
    append_string(dst, &ctx.network_id);
}

/// Errors produced during state commitment derivation, verification, transition
/// chain validation, or state checkpoint signing/verification.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum CommitmentError {
    /// [`DomainContext`] omitted a mandatory binding field (`protocol_version` or `instance_id`).
    InvalidContext(&'static str),
    /// Structurally invalid [`AccountState`] (e.g. empty `account_id`).
    InvalidAccount(&'static str),
    /// Two [`AccountState`] records shared the same `account_id`.
    DuplicateAccount(String),
    /// Non-empty account set did not contain exactly one `is_system == true` account.
    InvalidSystemAccount {
        /// Number of system accounts found.
        found: usize,
    },
    /// Account balance exceeded `±MAX_BALANCE` (`±2^62`).
    BalanceOutOfBounds {
        /// Account identifier whose balance was out of bounds.
        account_id: String,
        /// Out-of-bounds balance value.
        balance: i64,
    },
    /// Account's cached `balance` disagreed with the exact `i128` sum of its entries.
    BalanceAdjustment {
        /// Account identifier with mismatched balance.
        account_id: String,
        /// Cached balance on the account.
        cached: i64,
        /// Exact sum of entries targeting the account.
        entries_sum: i128,
    },
    /// Zero-sum conservation failed across account balances or ledger entries.
    ConservationViolation(&'static str),
    /// Malformed, duplicated, zero-amount, self-loop, single-sided, or unbalanced entry.
    EntryTampered(&'static str),
    /// An [`EntryRecord`] referenced an `account_id` absent from the snapshot's account set.
    UnknownAccount(String),
    /// Negative, duplicate, gapped, unordered, out-of-range, or regressed sequence number.
    SequenceViolation(&'static str),
    /// Malformed audit hash (must be 64 lowercase hex chars iff `audit_seq > 0`, else empty).
    InvalidAuditHash(&'static str),
    /// Recomputed commitment, roots, counts, or self-hash did not match expected values.
    CommitmentMismatch(&'static str),
    /// Commitment, transition, or checkpoint from one `network_id` was presented under another.
    CrossNetworkReplay {
        /// Expected `network_id`.
        expected: String,
        /// Actual `network_id` encountered.
        actual: String,
    },
    /// Commitment, transition, or checkpoint from one `instance_id` was presented under another.
    CrossInstanceReplay {
        /// Expected `instance_id`.
        expected: String,
        /// Actual `instance_id` encountered.
        actual: String,
    },
    /// Commitment, transition, or checkpoint carried an incompatible `protocol_version`.
    ProtocolVersionMismatch {
        /// Expected `protocol_version`.
        expected: String,
        /// Actual `protocol_version` encountered.
        actual: String,
    },
    /// Malformed [`LedgerTransition`] record (missing fields, self-transfer, non-positive amount, bad hex).
    TransitionInvalid(&'static str),
    /// [`LedgerTransition::transition_hash`] did not match its recomputed digest.
    TransitionHashMismatch,
    /// Broken `prev_commitment_hash -> next_commitment_hash` continuity or non-advancing commitment.
    TransitionChainBroken(&'static str),
    /// Replayed `tx_id` or `transition_hash` inside a transition chain.
    DuplicateTransition(String),
    /// Structurally invalid [`StateCheckpointPayload`] (e.g. negative sequence or count).
    InvalidCheckpoint(&'static str),
    /// Candidate checkpoint `audit_seq` regressed below `previous.audit_seq`.
    AuditSeqRollback {
        /// Previous audit sequence.
        previous: i64,
        /// Regressed candidate audit sequence.
        candidate: i64,
    },
    /// Candidate checkpoint `ledger_seq` regressed below `previous.ledger_seq`.
    LedgerSeqRollback {
        /// Previous ledger sequence.
        previous: i64,
        /// Regressed candidate ledger sequence.
        candidate: i64,
    },
    /// Candidate checkpoint `backup_seq` regressed below `previous.backup_seq`.
    BackupSeqRollback {
        /// Previous backup sequence.
        previous: i64,
        /// Regressed candidate backup sequence.
        candidate: i64,
    },
    /// Candidate checkpoint `entry_count` regressed below `previous.entry_count`.
    EntryCountRollback {
        /// Previous entry count.
        previous: i64,
        /// Regressed candidate entry count.
        candidate: i64,
    },
    /// Conflicting `audit_hash` (or `audit_root`) observed at equal `audit_seq`.
    AuditHashEquivocation {
        /// Audit sequence at which equivocation occurred.
        seq: i64,
    },
    /// Conflicting state commitment roots, counts, or digest at equal sequence numbers.
    CommitmentEquivocation(&'static str),
    /// Single-signer state checkpoint Ed25519 signature or signer check failed.
    SignatureFailed(CheckpointError),
    /// Previous state checkpoint failed cryptographic verification during progression check.
    InvalidPreviousSignature(CheckpointError),
    /// Candidate state checkpoint failed cryptographic verification during progression check.
    InvalidCandidateSignature(CheckpointError),
    /// M-of-N quorum state checkpoint verification or configuration failed.
    QuorumFailed(QuorumError),
    /// Previous quorum state checkpoint failed M-of-N verification during progression check.
    InvalidPreviousQuorum(QuorumError),
    /// Candidate quorum state checkpoint failed M-of-N verification during progression check.
    InvalidCandidateQuorum(QuorumError),
}

impl fmt::Display for CommitmentError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidContext(msg) => write!(f, "invalid domain context: {msg}"),
            Self::InvalidAccount(msg) => write!(f, "invalid account: {msg}"),
            Self::DuplicateAccount(id) => write!(f, "duplicate account_id: {id}"),
            Self::InvalidSystemAccount { found } => write!(
                f,
                "non-empty snapshot must have exactly one system account, found {found}"
            ),
            Self::BalanceOutOfBounds {
                account_id,
                balance,
            } => write!(
                f,
                "account {account_id} balance {balance} exceeds ±MAX_BALANCE"
            ),
            Self::BalanceAdjustment {
                account_id,
                cached,
                entries_sum,
            } => write!(
                f,
                "cached account balance mismatch for {account_id}: cached={cached}, entries_sum={entries_sum}"
            ),
            Self::ConservationViolation(msg) => write!(f, "zero-sum conservation violated: {msg}"),
            Self::EntryTampered(msg) => write!(f, "ledger entry tampered or unbalanced: {msg}"),
            Self::UnknownAccount(id) => write!(f, "entry references unknown account_id: {id}"),
            Self::SequenceViolation(msg) => write!(f, "sequence invariant violated: {msg}"),
            Self::InvalidAuditHash(msg) => write!(f, "invalid audit hash: {msg}"),
            Self::CommitmentMismatch(msg) => write!(f, "state commitment mismatch: {msg}"),
            Self::CrossNetworkReplay { expected, actual } => write!(
                f,
                "cross-network replay detected: expected {expected:?}, got {actual:?}"
            ),
            Self::CrossInstanceReplay { expected, actual } => write!(
                f,
                "cross-instance replay detected: expected {expected:?}, got {actual:?}"
            ),
            Self::ProtocolVersionMismatch { expected, actual } => write!(
                f,
                "protocol version mismatch: expected {expected:?}, got {actual:?}"
            ),
            Self::TransitionInvalid(msg) => write!(f, "invalid ledger transition: {msg}"),
            Self::TransitionHashMismatch => f.write_str("ledger transition hash mismatch"),
            Self::TransitionChainBroken(msg) => write!(f, "transition chain broken: {msg}"),
            Self::DuplicateTransition(key) => {
                write!(f, "duplicate or replayed transition: {key}")
            }
            Self::InvalidCheckpoint(msg) => write!(f, "invalid state checkpoint: {msg}"),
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
            Self::EntryCountRollback {
                previous,
                candidate,
            } => write!(f, "entry_count rollback detected: {previous} -> {candidate}"),
            Self::AuditHashEquivocation { seq } => {
                write!(f, "audit_hash equivocation detected at audit_seq {seq}")
            }
            Self::CommitmentEquivocation(msg) => {
                write!(f, "state commitment equivocation detected: {msg}")
            }
            Self::SignatureFailed(e) => write!(f, "state checkpoint signature failed: {e}"),
            Self::InvalidPreviousSignature(e) => {
                write!(f, "previous state checkpoint signature invalid: {e}")
            }
            Self::InvalidCandidateSignature(e) => {
                write!(f, "candidate state checkpoint signature invalid: {e}")
            }
            Self::QuorumFailed(e) => write!(f, "state checkpoint quorum failed: {e}"),
            Self::InvalidPreviousQuorum(e) => {
                write!(f, "previous state checkpoint quorum invalid: {e}")
            }
            Self::InvalidCandidateQuorum(e) => {
                write!(f, "candidate state checkpoint quorum invalid: {e}")
            }
        }
    }
}

impl core::error::Error for CommitmentError {}

/// Domain binding preventing cross-protocol, cross-instance, and cross-network
/// replay or substitution across commitments, transitions, and state checkpoints.
///
/// `network_id` may be empty (`""`) for platform-wide scope, matching CPS-013 §6.2.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct DomainContext {
    /// Protocol version string (e.g. [`PROTOCOL_VERSION_V1`]); must not be empty.
    pub protocol_version: String,
    /// Deployment / instance identifier; must not be empty.
    pub instance_id: String,
    /// Network identifier (`""` for platform-wide scope).
    pub network_id: String,
}

impl DomainContext {
    /// Validates that `protocol_version` and `instance_id` are non-empty.
    pub fn validate(&self) -> Result<(), CommitmentError> {
        if self.protocol_version.is_empty() {
            return Err(CommitmentError::InvalidContext(
                "protocol_version must not be empty",
            ));
        }
        if self.instance_id.is_empty() {
            return Err(CommitmentError::InvalidContext(
                "instance_id must not be empty",
            ));
        }
        Ok(())
    }
}

/// Canonical commitment view of one ledger account.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AccountState {
    /// Unique account identifier within the network scope.
    pub account_id: String,
    /// Whether this account is the network's single system account.
    pub is_system: bool,
    /// Cached account balance in smallest currency units (`±MAX_BALANCE`).
    pub balance: i64,
}

/// Canonical commitment view of one immutable ledger entry.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct EntryRecord {
    /// Globally unique entry identifier within the snapshot.
    pub entry_id: String,
    /// Parent transaction identifier (must have exactly 2 balanced entries).
    pub tx_id: String,
    /// Account identifier debited or credited by this entry.
    pub account_id: String,
    /// Positive contiguous ledger sequence number (`1..=snapshot.ledger_seq`).
    pub ledger_seq: i64,
    /// Non-zero signed entry amount (debit `< 0`, credit `> 0`).
    pub amount: i64,
    /// Posting timestamp in Unix milliseconds.
    pub posted_at_ms: i64,
}

/// One sequential point on the scope's audit hash chain.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AuditAnchorPoint {
    /// Strictly contiguous 1-based audit sequence number (`1..=N`).
    pub seq: i64,
    /// Canonical lowercase 64-hex SHA-256 audit event hash.
    pub hash: String,
}

/// Self-contained snapshot of one network (or platform) scope used to derive
/// and verify a canonical [`StateCommitment`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct LedgerSnapshotInput {
    /// Domain context binding protocol version, instance ID, and network scope.
    pub context: DomainContext,
    /// Highest committed ledger sequence number (`>= 0`).
    pub ledger_seq: i64,
    /// Snapshot accounts (canonicalized by `account_id` without mutating input).
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub accounts: Vec<AccountState>,
    /// Snapshot ledger entries (canonicalized by `(ledger_seq, tx_id, entry_id)`).
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub entries: Vec<EntryRecord>,
    /// Strictly ordered contiguous audit chain points (`seq == 1..=N`).
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub audit: Vec<AuditAnchorPoint>,
}

/// Canonical cryptographic commitment to a scope's verified accounts, ledger
/// entries, and audit chain state.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct StateCommitment {
    /// Bound protocol version string.
    pub protocol_version: String,
    /// Bound deployment/instance identifier.
    pub instance_id: String,
    /// Bound network identifier (`""` for platform scope).
    pub network_id: String,
    /// Highest committed ledger sequence number.
    pub ledger_seq: i64,
    /// Highest committed audit sequence number (`0` if audit chain is empty).
    pub audit_seq: i64,
    /// Audit hash at `audit_seq` (`""` iff `audit_seq == 0`, else 64 lowercase hex).
    pub audit_hash: String,
    /// Total number of accounts committed in `accounts_root`.
    pub account_count: i64,
    /// Total number of entries committed in `entries_root`.
    pub entry_count: i64,
    /// Lowercase 64-hex RFC 6962 Merkle root over canonically sorted accounts.
    pub accounts_root: String,
    /// Lowercase 64-hex RFC 6962 Merkle root over canonically sorted entries.
    pub entries_root: String,
    /// Lowercase 64-hex RFC 6962 Merkle root over sequential audit points.
    pub audit_root: String,
    /// Lowercase 64-hex SHA-256 commitment digest over [`canonical_state_commitment_bytes`].
    pub commitment_hash: String,
}

impl StateCommitment {
    /// Extracts the commitment's [`DomainContext`] binding.
    pub fn domain_context(&self) -> DomainContext {
        DomainContext {
            protocol_version: self.protocol_version.clone(),
            instance_id: self.instance_id.clone(),
            network_id: self.network_id.clone(),
        }
    }
}

/// Computes the domain-separated RFC 6962 Merkle leaf hash for an [`AccountState`].
pub fn hash_account_leaf(a: &AccountState) -> [u8; 32] {
    let mut buf = Vec::with_capacity(8 + a.account_id.len() + 1 + 8);
    append_string(&mut buf, &a.account_id);
    append_bool(&mut buf, a.is_system);
    append_int64(&mut buf, a.balance);
    hash_merkle_leaf(MERKLE_DOMAIN_ACCOUNT_V1, &buf)
}

/// Computes the domain-separated RFC 6962 Merkle leaf hash for an [`EntryRecord`].
pub fn hash_entry_leaf(e: &EntryRecord) -> [u8; 32] {
    let mut buf =
        Vec::with_capacity(24 + e.entry_id.len() + e.tx_id.len() + e.account_id.len() + 24);
    append_string(&mut buf, &e.entry_id);
    append_string(&mut buf, &e.tx_id);
    append_string(&mut buf, &e.account_id);
    append_int64(&mut buf, e.ledger_seq);
    append_int64(&mut buf, e.amount);
    append_int64(&mut buf, e.posted_at_ms);
    hash_merkle_leaf(MERKLE_DOMAIN_ENTRY_V1, &buf)
}

/// Computes the domain-separated RFC 6962 Merkle leaf hash for an [`AuditAnchorPoint`].
pub fn hash_audit_leaf(p: &AuditAnchorPoint) -> [u8; 32] {
    let mut buf = Vec::with_capacity(16 + p.hash.len());
    append_int64(&mut buf, p.seq);
    append_string(&mut buf, &p.hash);
    hash_merkle_leaf(MERKLE_DOMAIN_AUDIT_V1, &buf)
}

/// Encodes every committed field of `c` (excluding `commitment_hash` itself)
/// under [`DOMAIN_STATE_COMMITMENT_V1`] length-prefixed binary framing.
pub fn canonical_state_commitment_bytes(c: &StateCommitment) -> Vec<u8> {
    let cap = DOMAIN_STATE_COMMITMENT_V1
        .len()
        .saturating_add(24)
        .saturating_add(c.protocol_version.len())
        .saturating_add(c.instance_id.len())
        .saturating_add(c.network_id.len())
        .saturating_add(40)
        .saturating_add(c.audit_hash.len())
        .saturating_add(24)
        .saturating_add(c.accounts_root.len())
        .saturating_add(c.entries_root.len())
        .saturating_add(c.audit_root.len());
    let mut out = Vec::with_capacity(cap);
    out.extend_from_slice(DOMAIN_STATE_COMMITMENT_V1);
    append_string(&mut out, &c.protocol_version);
    append_string(&mut out, &c.instance_id);
    append_string(&mut out, &c.network_id);
    append_int64(&mut out, c.ledger_seq);
    append_int64(&mut out, c.audit_seq);
    append_string(&mut out, &c.audit_hash);
    append_int64(&mut out, c.account_count);
    append_int64(&mut out, c.entry_count);
    append_string(&mut out, &c.accounts_root);
    append_string(&mut out, &c.entries_root);
    append_string(&mut out, &c.audit_root);
    out
}

/// Computes the lowercase 64-hex SHA-256 commitment digest over
/// [`canonical_state_commitment_bytes`].
pub fn compute_commitment_hash(c: &StateCommitment) -> String {
    let sum: [u8; 32] = Sha256::digest(canonical_state_commitment_bytes(c)).into();
    hex::encode(sum)
}

struct TxGroup<'a> {
    count: usize,
    ledger_seq: i64,
    first_acct: &'a str,
    sum: i128,
}

/// Validates all domain, sequence, audit, and exact `i128` accounting invariants
/// on `input`, canonicalizes accounts, entries, and audit points, builds their
/// RFC 6962 Merkle roots, and computes `commitment_hash`.
pub fn compute_state_commitment(
    input: &LedgerSnapshotInput,
) -> Result<StateCommitment, CommitmentError> {
    input.context.validate()?;
    if input.ledger_seq < 0 {
        return Err(CommitmentError::SequenceViolation("negative ledger_seq"));
    }

    // 1. Validate accounts and record known IDs.
    let mut accounts_by_id: BTreeMap<&str, &AccountState> = BTreeMap::new();
    let mut system_count: usize = 0;
    let mut accounts_total: i128 = 0;
    for a in &input.accounts {
        if a.account_id.is_empty() {
            return Err(CommitmentError::InvalidAccount("empty account_id"));
        }
        if accounts_by_id.contains_key(a.account_id.as_str()) {
            return Err(CommitmentError::DuplicateAccount(a.account_id.clone()));
        }
        if a.balance > MAX_BALANCE || a.balance < -MAX_BALANCE {
            return Err(CommitmentError::BalanceOutOfBounds {
                account_id: a.account_id.clone(),
                balance: a.balance,
            });
        }
        if a.is_system {
            system_count = system_count.saturating_add(1);
        }
        accounts_by_id.insert(a.account_id.as_str(), a);
        accounts_total = accounts_total.checked_add(i128::from(a.balance)).ok_or(
            CommitmentError::ConservationViolation("accounts total overflow"),
        )?;
    }
    if !input.accounts.is_empty() && system_count != 1 {
        return Err(CommitmentError::InvalidSystemAccount {
            found: system_count,
        });
    }

    // 2. Validate entries, group by tx_id, and accumulate exact i128 sums.
    let mut seen_entry_ids: BTreeSet<&str> = BTreeSet::new();
    let mut acct_sums: BTreeMap<&str, i128> = BTreeMap::new();
    for &id in accounts_by_id.keys() {
        acct_sums.insert(id, 0);
    }
    let mut tx_groups: BTreeMap<&str, TxGroup<'_>> = BTreeMap::new();
    let mut entries_total: i128 = 0;

    for e in &input.entries {
        if e.entry_id.is_empty() || e.tx_id.is_empty() || e.account_id.is_empty() {
            return Err(CommitmentError::EntryTampered(
                "empty entry_id, tx_id, or account_id",
            ));
        }
        if !seen_entry_ids.insert(e.entry_id.as_str()) {
            return Err(CommitmentError::EntryTampered("duplicate entry_id"));
        }
        if e.amount == 0 {
            return Err(CommitmentError::EntryTampered("entry has zero amount"));
        }
        if e.ledger_seq <= 0 || e.ledger_seq > input.ledger_seq {
            return Err(CommitmentError::SequenceViolation(
                "entry ledger_seq outside 1..=snapshot.ledger_seq",
            ));
        }
        let Some(acct_sum) = acct_sums.get_mut(e.account_id.as_str()) else {
            return Err(CommitmentError::UnknownAccount(e.account_id.clone()));
        };

        let amt = i128::from(e.amount);
        *acct_sum = acct_sum
            .checked_add(amt)
            .ok_or(CommitmentError::ConservationViolation(
                "account entry sum overflow",
            ))?;
        entries_total =
            entries_total
                .checked_add(amt)
                .ok_or(CommitmentError::ConservationViolation(
                    "entries total overflow",
                ))?;

        match tx_groups.get_mut(e.tx_id.as_str()) {
            None => {
                tx_groups.insert(
                    e.tx_id.as_str(),
                    TxGroup {
                        count: 1,
                        ledger_seq: e.ledger_seq,
                        first_acct: e.account_id.as_str(),
                        sum: amt,
                    },
                );
            }
            Some(g) => {
                if e.ledger_seq != g.ledger_seq {
                    return Err(CommitmentError::SequenceViolation(
                        "tx entries have mismatched ledger_seq",
                    ));
                }
                if e.account_id == g.first_acct {
                    return Err(CommitmentError::EntryTampered(
                        "tx posts both entries to the same account",
                    ));
                }
                g.count = g.count.saturating_add(1);
                g.sum = g
                    .sum
                    .checked_add(amt)
                    .ok_or(CommitmentError::EntryTampered("tx entry sum overflow"))?;
            }
        }
    }

    // 3. Enforce per-tx pair balance and unique contiguous ledger_seq 1..=input.ledger_seq.
    let mut seq_to_tx: BTreeMap<i64, &str> = BTreeMap::new();
    for (&tx_id, g) in &tx_groups {
        if g.count != 2 {
            return Err(CommitmentError::EntryTampered(
                "tx does not have exactly 2 entries",
            ));
        }
        if g.sum != 0 {
            return Err(CommitmentError::EntryTampered(
                "tx entries do not sum to zero",
            ));
        }
        if seq_to_tx.insert(g.ledger_seq, tx_id).is_some() {
            return Err(CommitmentError::SequenceViolation(
                "duplicate ledger_seq across distinct transactions",
            ));
        }
    }
    let unique_seqs = i64::try_from(seq_to_tx.len())
        .map_err(|_| CommitmentError::SequenceViolation("ledger_seq count overflow"))?;
    if unique_seqs != input.ledger_seq {
        return Err(CommitmentError::SequenceViolation(
            "missing or non-contiguous ledger sequences",
        ));
    }

    // 4. Enforce exact i128 per-account balance reconciliation and zero-sum conservation.
    for a in &input.accounts {
        let want = acct_sums[a.account_id.as_str()];
        if i128::from(a.balance) != want {
            return Err(CommitmentError::BalanceAdjustment {
                account_id: a.account_id.clone(),
                cached: a.balance,
                entries_sum: want,
            });
        }
    }
    if accounts_total != 0 {
        return Err(CommitmentError::ConservationViolation(
            "accounts balances do not sum to zero",
        ));
    }
    if entries_total != 0 {
        return Err(CommitmentError::ConservationViolation(
            "ledger entries do not sum to zero",
        ));
    }

    // 5. Validate audit chain points: strictly contiguous 1..=N with valid 64 lowercase hex.
    let mut audit_seq: i64 = 0;
    let mut audit_hash_ref: &str = "";
    for (i, p) in input.audit.iter().enumerate() {
        let want_seq = i64::try_from(i)
            .ok()
            .and_then(|v| v.checked_add(1))
            .ok_or(CommitmentError::SequenceViolation("audit_seq overflow"))?;
        if p.seq != want_seq {
            return Err(CommitmentError::SequenceViolation(
                "audit points must be ordered, unique, and contiguous from 1",
            ));
        }
        if !is_valid_lower_hex64(&p.hash) {
            return Err(CommitmentError::InvalidAuditHash(
                "audit point hash must be 64 lowercase hex characters",
            ));
        }
        audit_seq = p.seq;
        audit_hash_ref = p.hash.as_str();
    }

    // 6. Canonicalize without mutating caller slices and compute RFC 6962 Merkle roots.
    // BTreeMap iteration already yields accounts in UTF-8 lexicographical order of account_id.
    let account_leaves: Vec<[u8; 32]> = accounts_by_id
        .values()
        .map(|a| hash_account_leaf(a))
        .collect();
    let accounts_root = merkle_root(&account_leaves);

    let mut sorted_entries: Vec<&EntryRecord> = input.entries.iter().collect();
    sorted_entries.sort_by(|a, b| {
        a.ledger_seq
            .cmp(&b.ledger_seq)
            .then_with(|| a.tx_id.cmp(&b.tx_id))
            .then_with(|| a.entry_id.cmp(&b.entry_id))
    });
    let entry_leaves: Vec<[u8; 32]> = sorted_entries.iter().map(|e| hash_entry_leaf(e)).collect();
    let entries_root = merkle_root(&entry_leaves);

    let audit_leaves: Vec<[u8; 32]> = input.audit.iter().map(hash_audit_leaf).collect();
    let audit_root = merkle_root(&audit_leaves);

    let account_count = i64::try_from(account_leaves.len())
        .map_err(|_| CommitmentError::SequenceViolation("account_count overflow"))?;
    let entry_count = i64::try_from(entry_leaves.len())
        .map_err(|_| CommitmentError::SequenceViolation("entry_count overflow"))?;

    let mut out = StateCommitment {
        protocol_version: input.context.protocol_version.clone(),
        instance_id: input.context.instance_id.clone(),
        network_id: input.context.network_id.clone(),
        ledger_seq: input.ledger_seq,
        audit_seq,
        audit_hash: String::from(audit_hash_ref),
        account_count,
        entry_count,
        accounts_root: hex::encode(accounts_root),
        entries_root: hex::encode(entries_root),
        audit_root: hex::encode(audit_root),
        commitment_hash: String::new(),
    };
    out.commitment_hash = compute_commitment_hash(&out);
    Ok(out)
}

fn validate_state_commitment_shape(c: &StateCommitment) -> Result<(), CommitmentError> {
    c.domain_context().validate()?;
    if c.ledger_seq < 0 || c.audit_seq < 0 || c.account_count < 0 || c.entry_count < 0 {
        return Err(CommitmentError::SequenceViolation(
            "negative sequence or count in commitment",
        ));
    }
    if (c.audit_seq == 0) != c.audit_hash.is_empty() {
        return Err(CommitmentError::InvalidAuditHash(
            "audit_hash must be empty iff audit_seq == 0",
        ));
    }
    if c.audit_seq > 0 && !is_valid_lower_hex64(&c.audit_hash) {
        return Err(CommitmentError::InvalidAuditHash(
            "non-hex audit_hash in commitment",
        ));
    }
    if !is_valid_lower_hex64(&c.accounts_root)
        || !is_valid_lower_hex64(&c.entries_root)
        || !is_valid_lower_hex64(&c.audit_root)
        || !is_valid_lower_hex64(&c.commitment_hash)
    {
        return Err(CommitmentError::CommitmentMismatch(
            "malformed 64-hex root or commitment_hash",
        ));
    }
    let want_hash = compute_commitment_hash(c);
    if !ct_eq_hex(&c.commitment_hash, &want_hash) {
        return Err(CommitmentError::CommitmentMismatch(
            "commitment_hash does not match commitment fields",
        ));
    }
    Ok(())
}

/// Recomputes the [`StateCommitment`] from `input` from scratch and compares
/// domain bindings, counts, all Merkle roots, and `commitment_hash` in constant time.
pub fn verify_state_commitment(
    input: &LedgerSnapshotInput,
    expected: &StateCommitment,
) -> Result<(), CommitmentError> {
    input.context.validate()?;
    if expected.protocol_version != input.context.protocol_version {
        return Err(CommitmentError::ProtocolVersionMismatch {
            expected: expected.protocol_version.clone(),
            actual: input.context.protocol_version.clone(),
        });
    }
    if expected.instance_id != input.context.instance_id {
        return Err(CommitmentError::CrossInstanceReplay {
            expected: expected.instance_id.clone(),
            actual: input.context.instance_id.clone(),
        });
    }
    if expected.network_id != input.context.network_id {
        return Err(CommitmentError::CrossNetworkReplay {
            expected: expected.network_id.clone(),
            actual: input.context.network_id.clone(),
        });
    }
    validate_state_commitment_shape(expected)?;

    let actual = compute_state_commitment(input)?;
    if actual.ledger_seq != expected.ledger_seq
        || actual.audit_seq != expected.audit_seq
        || actual.account_count != expected.account_count
        || actual.entry_count != expected.entry_count
    {
        return Err(CommitmentError::CommitmentMismatch(
            "sequence or count mismatch",
        ));
    }

    let audit_hash_ok = ct_eq_hex(&actual.audit_hash, &expected.audit_hash);
    let accounts_root_ok = ct_eq_hex(&actual.accounts_root, &expected.accounts_root);
    let entries_root_ok = ct_eq_hex(&actual.entries_root, &expected.entries_root);
    let audit_root_ok = ct_eq_hex(&actual.audit_root, &expected.audit_root);
    let commit_hash_ok = ct_eq_hex(&actual.commitment_hash, &expected.commitment_hash);
    if !audit_hash_ok || !accounts_root_ok || !entries_root_ok || !audit_root_ok || !commit_hash_ok
    {
        return Err(CommitmentError::CommitmentMismatch(
            "digest or root mismatch",
        ));
    }
    Ok(())
}

/// Authenticated hash-chained ledger state transition linking
/// `prev_commitment_hash` to `next_commitment_hash` for one posted transaction.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct LedgerTransition {
    /// Bound protocol version, instance ID, and network scope.
    pub context: DomainContext,
    /// Lowercase 64-hex state commitment hash prior to this transaction.
    pub prev_commitment_hash: String,
    /// Lowercase 64-hex state commitment hash after this transaction.
    pub next_commitment_hash: String,
    /// Transaction identifier.
    pub tx_id: String,
    /// Transaction kind (e.g. `"grant"`, `"trade"`).
    pub tx_kind: String,
    /// Strictly increasing ledger sequence number (`>= 1`).
    pub ledger_seq: i64,
    /// Debited account identifier.
    pub payer_account_id: String,
    /// Credited account identifier (must differ from `payer_account_id`).
    pub payee_account_id: String,
    /// Positive transfer amount (`> 0`).
    pub amount: i64,
    /// Lowercase 64-hex canonical digest of the transaction's balanced entry pair.
    pub entries_digest: String,
    /// Monotonic audit sequence number (`>= 0`).
    pub audit_seq: i64,
    /// Audit hash at `audit_seq` (`""` iff `audit_seq == 0`, else 64 lowercase hex).
    pub audit_hash: String,
    /// Lowercase 64-hex SHA-256 digest over [`canonical_transition_bytes`].
    pub transition_hash: String,
}

/// Encodes all authenticated fields of `t` (excluding `transition_hash` itself)
/// under [`DOMAIN_LEDGER_TRANSITION_V1`] length-prefixed binary framing.
pub fn canonical_transition_bytes(t: &LedgerTransition) -> Vec<u8> {
    let cap = DOMAIN_LEDGER_TRANSITION_V1
        .len()
        .saturating_add(24)
        .saturating_add(t.context.protocol_version.len())
        .saturating_add(t.context.instance_id.len())
        .saturating_add(t.context.network_id.len())
        .saturating_add(16)
        .saturating_add(t.prev_commitment_hash.len())
        .saturating_add(t.next_commitment_hash.len())
        .saturating_add(24)
        .saturating_add(t.tx_id.len())
        .saturating_add(t.tx_kind.len())
        .saturating_add(24)
        .saturating_add(t.payer_account_id.len())
        .saturating_add(t.payee_account_id.len())
        .saturating_add(24)
        .saturating_add(t.entries_digest.len())
        .saturating_add(t.audit_hash.len());
    let mut out = Vec::with_capacity(cap);
    out.extend_from_slice(DOMAIN_LEDGER_TRANSITION_V1);
    append_domain_context(&mut out, &t.context);
    append_string(&mut out, &t.prev_commitment_hash);
    append_string(&mut out, &t.next_commitment_hash);
    append_string(&mut out, &t.tx_id);
    append_string(&mut out, &t.tx_kind);
    append_int64(&mut out, t.ledger_seq);
    append_string(&mut out, &t.payer_account_id);
    append_string(&mut out, &t.payee_account_id);
    append_int64(&mut out, t.amount);
    append_string(&mut out, &t.entries_digest);
    append_int64(&mut out, t.audit_seq);
    append_string(&mut out, &t.audit_hash);
    out
}

/// Computes the lowercase 64-hex SHA-256 digest of [`canonical_transition_bytes`].
pub fn compute_transition_hash(t: &LedgerTransition) -> String {
    let sum: [u8; 32] = Sha256::digest(canonical_transition_bytes(t)).into();
    hex::encode(sum)
}

/// Canonically digests the two balanced entries of a single transaction
/// (sorted by `entry_id`) as an RFC 6962 internal node hash.
pub fn compute_transition_entries_digest(
    e1: &EntryRecord,
    e2: &EntryRecord,
) -> Result<String, CommitmentError> {
    if e1.entry_id.is_empty() || e2.entry_id.is_empty() || e1.entry_id == e2.entry_id {
        return Err(CommitmentError::EntryTampered(
            "transition entries must have distinct non-empty entry_ids",
        ));
    }
    if e1.tx_id.is_empty() || e1.tx_id != e2.tx_id {
        return Err(CommitmentError::EntryTampered(
            "transition entries must share a non-empty tx_id",
        ));
    }
    if e1.ledger_seq <= 0 || e1.ledger_seq != e2.ledger_seq {
        return Err(CommitmentError::SequenceViolation(
            "transition entries must share a positive ledger_seq",
        ));
    }
    if e1.account_id.is_empty() || e2.account_id.is_empty() || e1.account_id == e2.account_id {
        return Err(CommitmentError::EntryTampered(
            "transition entries must target distinct accounts",
        ));
    }
    if e1.amount == 0 || e2.amount == 0 {
        return Err(CommitmentError::EntryTampered(
            "transition entry amount must be non-zero",
        ));
    }
    if i128::from(e1.amount) + i128::from(e2.amount) != 0 {
        return Err(CommitmentError::EntryTampered(
            "transition entries do not sum to zero",
        ));
    }
    let (first, second) = if e1.entry_id <= e2.entry_id {
        (e1, e2)
    } else {
        (e2, e1)
    };
    let digest = hash_merkle_node(&hash_entry_leaf(first), &hash_entry_leaf(second));
    Ok(hex::encode(digest))
}

fn validate_transition_fields(
    tr: &LedgerTransition,
    ctx: &DomainContext,
) -> Result<(), CommitmentError> {
    if tr.context.protocol_version != ctx.protocol_version {
        return Err(CommitmentError::ProtocolVersionMismatch {
            expected: ctx.protocol_version.clone(),
            actual: tr.context.protocol_version.clone(),
        });
    }
    if tr.context.instance_id != ctx.instance_id {
        return Err(CommitmentError::CrossInstanceReplay {
            expected: ctx.instance_id.clone(),
            actual: tr.context.instance_id.clone(),
        });
    }
    if tr.context.network_id != ctx.network_id {
        return Err(CommitmentError::CrossNetworkReplay {
            expected: ctx.network_id.clone(),
            actual: tr.context.network_id.clone(),
        });
    }
    if tr.tx_id.is_empty()
        || tr.tx_kind.is_empty()
        || tr.payer_account_id.is_empty()
        || tr.payee_account_id.is_empty()
        || tr.payer_account_id == tr.payee_account_id
        || tr.amount <= 0
    {
        return Err(CommitmentError::TransitionInvalid("invalid tx fields"));
    }
    if !is_valid_lower_hex64(&tr.prev_commitment_hash)
        || !is_valid_lower_hex64(&tr.next_commitment_hash)
        || !is_valid_lower_hex64(&tr.entries_digest)
        || !is_valid_lower_hex64(&tr.transition_hash)
    {
        return Err(CommitmentError::TransitionInvalid(
            "malformed 64-hex digest",
        ));
    }
    if tr.audit_seq < 0 {
        return Err(CommitmentError::SequenceViolation("negative audit_seq"));
    }
    if (tr.audit_seq == 0) != tr.audit_hash.is_empty() {
        return Err(CommitmentError::InvalidAuditHash(
            "audit_hash must be empty iff audit_seq == 0",
        ));
    }
    if tr.audit_seq > 0 && !is_valid_lower_hex64(&tr.audit_hash) {
        return Err(CommitmentError::InvalidAuditHash(
            "invalid 64-hex audit_hash",
        ));
    }
    Ok(())
}

/// Verifies a single [`LedgerTransition`] against `ctx` and
/// `expected_prev_commitment_hash` using constant-time digest comparisons.
pub fn verify_transition(
    transition: &LedgerTransition,
    ctx: &DomainContext,
    expected_prev_commitment_hash: &str,
) -> Result<(), CommitmentError> {
    ctx.validate()?;
    if !is_valid_lower_hex64(expected_prev_commitment_hash) {
        return Err(CommitmentError::TransitionChainBroken(
            "expected prev_commitment_hash must be 64 lowercase hex chars",
        ));
    }
    validate_transition_fields(transition, ctx)?;
    let want_hash = compute_transition_hash(transition);
    if !ct_eq_hex(&transition.transition_hash, &want_hash) {
        return Err(CommitmentError::TransitionHashMismatch);
    }
    if !ct_eq_hex(
        &transition.prev_commitment_hash,
        expected_prev_commitment_hash,
    ) {
        return Err(CommitmentError::TransitionChainBroken(
            "prev_commitment_hash does not match expected prior commitment",
        ));
    }
    if ct_eq_hex(
        &transition.prev_commitment_hash,
        &transition.next_commitment_hash,
    ) {
        return Err(CommitmentError::TransitionChainBroken(
            "transition did not advance commitment hash",
        ));
    }
    if transition.ledger_seq <= 0 {
        return Err(CommitmentError::SequenceViolation(
            "transition ledger_seq must be positive",
        ));
    }
    Ok(())
}

/// Verifies an ordered sequence of [`LedgerTransition`]s starting from
/// `genesis_commitment_hash` under `ctx`, matching Go `VerifyTransitionChain`.
///
/// Detects deleted, reordered, duplicated, substituted, replayed, or
/// cross-network/cross-instance/cross-protocol transitions, `ledger_seq`/
/// `audit_seq` rollback, `audit_hash` equivocation, and broken commitment hash
/// continuity.
pub fn verify_transition_chain(
    genesis_commitment_hash: &str,
    ctx: &DomainContext,
    transitions: &[LedgerTransition],
) -> Result<(), CommitmentError> {
    ctx.validate()?;
    if !is_valid_lower_hex64(genesis_commitment_hash) {
        return Err(CommitmentError::TransitionChainBroken(
            "genesis commitment hash must be 64 lowercase hex chars",
        ));
    }

    let mut expected_prev_hash: &str = genesis_commitment_hash;
    let mut prev_ledger_seq: i64 = 0;
    let mut prev_audit_seq: i64 = 0;
    let mut prev_audit_hash: &str = "";
    let mut seen_tx_ids: BTreeSet<&str> = BTreeSet::new();
    let mut seen_hashes: BTreeSet<&str> = BTreeSet::new();

    for tr in transitions {
        validate_transition_fields(tr, ctx)?;

        if seen_tx_ids.contains(tr.tx_id.as_str()) {
            return Err(CommitmentError::DuplicateTransition(tr.tx_id.clone()));
        }
        if seen_hashes.contains(tr.transition_hash.as_str()) {
            return Err(CommitmentError::DuplicateTransition(
                tr.transition_hash.clone(),
            ));
        }

        let want_hash = compute_transition_hash(tr);
        if !ct_eq_hex(&tr.transition_hash, &want_hash) {
            return Err(CommitmentError::TransitionHashMismatch);
        }

        if !ct_eq_hex(&tr.prev_commitment_hash, expected_prev_hash) {
            return Err(CommitmentError::TransitionChainBroken(
                "prev_commitment_hash does not match prior commitment",
            ));
        }
        if ct_eq_hex(&tr.prev_commitment_hash, &tr.next_commitment_hash) {
            return Err(CommitmentError::TransitionChainBroken(
                "transition did not advance commitment hash",
            ));
        }

        if tr.ledger_seq <= prev_ledger_seq {
            return Err(CommitmentError::SequenceViolation(
                "ledger_seq rollback or repeat",
            ));
        }
        let expected_ledger_seq = prev_ledger_seq
            .checked_add(1)
            .ok_or(CommitmentError::SequenceViolation("ledger_seq overflow"))?;
        if tr.ledger_seq != expected_ledger_seq {
            return Err(CommitmentError::SequenceViolation("ledger_seq gap"));
        }
        if tr.audit_seq < prev_audit_seq {
            return Err(CommitmentError::SequenceViolation("audit_seq rollback"));
        }
        if tr.audit_seq == prev_audit_seq
            && prev_audit_seq > 0
            && !ct_eq_hex(&tr.audit_hash, prev_audit_hash)
        {
            return Err(CommitmentError::AuditHashEquivocation { seq: tr.audit_seq });
        }

        seen_tx_ids.insert(tr.tx_id.as_str());
        seen_hashes.insert(tr.transition_hash.as_str());
        expected_prev_hash = tr.next_commitment_hash.as_str();
        prev_ledger_seq = tr.ledger_seq;
        prev_audit_seq = tr.audit_seq;
        prev_audit_hash = tr.audit_hash.as_str();
    }

    Ok(())
}

/// Externally signed state checkpoint payload under domain
/// `"circula.state.checkpoint.v1\n"`, binding full [`StateCommitment`] Merkle
/// roots, [`DomainContext`], and monotonic `backup_seq`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct StateCheckpointPayload {
    /// Bound protocol version, instance ID, and network scope.
    pub context: DomainContext,
    /// Committed ledger sequence number (`>= 0`).
    pub ledger_seq: i64,
    /// Committed audit sequence number (`>= 0`).
    pub audit_seq: i64,
    /// Committed audit head hash (`""` iff `audit_seq == 0`, else 64 lowercase hex).
    pub audit_hash: String,
    /// Monotonic backup/checkpoint sequence number (`>= 0`).
    pub backup_seq: i64,
    /// Informational wall-clock creation timestamp in Unix milliseconds.
    pub created_at_ms: i64,
    /// Committed account count (`>= 0`).
    pub account_count: i64,
    /// Committed entry count (`>= 0`).
    pub entry_count: i64,
    /// Lowercase 64-hex RFC 6962 Merkle root over accounts.
    pub accounts_root: String,
    /// Lowercase 64-hex RFC 6962 Merkle root over entries.
    pub entries_root: String,
    /// Lowercase 64-hex RFC 6962 Merkle root over audit points.
    pub audit_root: String,
    /// Lowercase 64-hex [`StateCommitment::commitment_hash`].
    pub commitment_hash: String,
}

impl StateCheckpointPayload {
    /// Constructs a validated [`StateCheckpointPayload`] from `commitment`,
    /// `backup_seq`, and informational `created_at_ms`.
    pub fn new(
        commitment: &StateCommitment,
        backup_seq: i64,
        created_at_ms: i64,
    ) -> Result<Self, CommitmentError> {
        let payload = Self {
            context: commitment.domain_context(),
            ledger_seq: commitment.ledger_seq,
            audit_seq: commitment.audit_seq,
            audit_hash: commitment.audit_hash.clone(),
            backup_seq,
            created_at_ms,
            account_count: commitment.account_count,
            entry_count: commitment.entry_count,
            accounts_root: commitment.accounts_root.clone(),
            entries_root: commitment.entries_root.clone(),
            audit_root: commitment.audit_root.clone(),
            commitment_hash: commitment.commitment_hash.clone(),
        };
        validate_state_checkpoint_invariants(&payload)?;
        Ok(payload)
    }

    /// Projects the bound [`StateCommitment`] out of `self`.
    pub fn state_commitment(&self) -> StateCommitment {
        StateCommitment {
            protocol_version: self.context.protocol_version.clone(),
            instance_id: self.context.instance_id.clone(),
            network_id: self.context.network_id.clone(),
            ledger_seq: self.ledger_seq,
            audit_seq: self.audit_seq,
            audit_hash: self.audit_hash.clone(),
            account_count: self.account_count,
            entry_count: self.entry_count,
            accounts_root: self.accounts_root.clone(),
            entries_root: self.entries_root.clone(),
            audit_root: self.audit_root.clone(),
            commitment_hash: self.commitment_hash.clone(),
        }
    }
}

/// Single-signer Ed25519 envelope over [`StateCheckpointPayload`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SignedStateCheckpoint {
    /// Attested state checkpoint payload.
    pub payload: StateCheckpointPayload,
    /// Stable identifier of the signing operator or witness.
    pub signer_id: String,
    /// Hex-encoded 64-byte Ed25519 signature over [`canonical_state_checkpoint_bytes`].
    pub signature_hex: String,
}

/// M-of-N threshold quorum envelope over [`StateCheckpointPayload`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct QuorumStateCheckpoint {
    /// Attested state checkpoint payload.
    pub payload: StateCheckpointPayload,
    /// Individual operator/witness attestations over `payload`.
    #[serde(default, deserialize_with = "deserialize_null_default")]
    pub attestations: Vec<CheckpointAttestation>,
}

impl QuorumStateCheckpoint {
    /// Creates an empty quorum state checkpoint for `payload`.
    pub fn new(payload: StateCheckpointPayload) -> Self {
        Self {
            payload,
            attestations: Vec::new(),
        }
    }

    /// Appends an attestation from `signed` after confirming exact payload equality.
    pub fn push_signed(&mut self, signed: &SignedStateCheckpoint) -> Result<(), CommitmentError> {
        if signed.payload != self.payload {
            return Err(CommitmentError::SignatureFailed(
                CheckpointError::PayloadMismatch,
            ));
        }
        self.attestations.push(CheckpointAttestation {
            signer_id: signed.signer_id.clone(),
            signature_hex: signed.signature_hex.clone(),
        });
        Ok(())
    }
}

/// Encodes `payload` under [`DOMAIN_STATE_CHECKPOINT_V1`] with length-prefixed
/// canonical binary framing, byte-for-byte identical to Go
/// `statecommit.CanonicalStateCheckpointBytes`.
pub fn canonical_state_checkpoint_bytes(payload: &StateCheckpointPayload) -> Vec<u8> {
    let cap = DOMAIN_STATE_CHECKPOINT_V1
        .len()
        .saturating_add(24)
        .saturating_add(payload.context.protocol_version.len())
        .saturating_add(payload.context.instance_id.len())
        .saturating_add(payload.context.network_id.len())
        .saturating_add(56)
        .saturating_add(payload.audit_hash.len())
        .saturating_add(32)
        .saturating_add(payload.accounts_root.len())
        .saturating_add(payload.entries_root.len())
        .saturating_add(payload.audit_root.len())
        .saturating_add(payload.commitment_hash.len());
    let mut out = Vec::with_capacity(cap);
    out.extend_from_slice(DOMAIN_STATE_CHECKPOINT_V1);
    append_domain_context(&mut out, &payload.context);
    append_int64(&mut out, payload.ledger_seq);
    append_int64(&mut out, payload.audit_seq);
    append_string(&mut out, &payload.audit_hash);
    append_int64(&mut out, payload.backup_seq);
    append_int64(&mut out, payload.created_at_ms);
    append_int64(&mut out, payload.account_count);
    append_int64(&mut out, payload.entry_count);
    append_string(&mut out, &payload.accounts_root);
    append_string(&mut out, &payload.entries_root);
    append_string(&mut out, &payload.audit_root);
    append_string(&mut out, &payload.commitment_hash);
    out
}

/// Validates [`DomainContext`], non-negative sequences/counts, canonical
/// `audit_hash` state, valid 64-hex roots, and exact self-consistency of
/// `commitment_hash` over the embedded commitment fields.
pub fn validate_state_checkpoint_invariants(
    payload: &StateCheckpointPayload,
) -> Result<(), CommitmentError> {
    payload.context.validate()?;
    if payload.audit_seq < 0 {
        return Err(CommitmentError::InvalidCheckpoint("negative audit_seq"));
    }
    if payload.ledger_seq < 0 {
        return Err(CommitmentError::InvalidCheckpoint("negative ledger_seq"));
    }
    if payload.backup_seq < 0 {
        return Err(CommitmentError::InvalidCheckpoint("negative backup_seq"));
    }
    if payload.account_count < 0 {
        return Err(CommitmentError::InvalidCheckpoint("negative account_count"));
    }
    if payload.entry_count < 0 {
        return Err(CommitmentError::InvalidCheckpoint("negative entry_count"));
    }
    if (payload.audit_seq == 0) != payload.audit_hash.is_empty() {
        return Err(CommitmentError::InvalidAuditHash(
            "checkpoint audit_hash must be empty iff audit_seq == 0",
        ));
    }
    if payload.audit_seq > 0 && !is_valid_lower_hex64(&payload.audit_hash) {
        return Err(CommitmentError::InvalidAuditHash(
            "malformed 64-hex audit_hash",
        ));
    }
    validate_state_commitment_shape(&payload.state_commitment())
}

/// Trait for signing state-bound checkpoints (`"circula.state.checkpoint.v1\n"`).
pub trait StateCheckpointSigner {
    /// Returns the stable identifier of this signer.
    fn signer_id(&self) -> &str;

    /// Signs `payload` under [`DOMAIN_STATE_CHECKPOINT_V1`].
    fn sign_state_checkpoint(
        &self,
        payload: &StateCheckpointPayload,
    ) -> Result<SignedStateCheckpoint, CommitmentError>;
}

/// Trait for verifying state-bound checkpoints (`"circula.state.checkpoint.v1\n"`).
pub trait StateCheckpointVerifier {
    /// Verifies the cryptographic authenticity of `checkpoint`.
    fn verify_state_checkpoint(
        &self,
        checkpoint: &SignedStateCheckpoint,
    ) -> Result<(), CommitmentError>;
}

/// Ed25519 implementation of [`StateCheckpointSigner`] with [`ZeroizeOnDrop`]
/// and redacted [`fmt::Debug`].
#[derive(ZeroizeOnDrop)]
pub struct Ed25519StateCheckpointSigner {
    #[zeroize(skip)]
    signer_id: String,
    signing_key: SigningKey,
}

impl fmt::Debug for Ed25519StateCheckpointSigner {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("Ed25519StateCheckpointSigner")
            .field("signer_id", &self.signer_id)
            .field("signing_key", &"[REDACTED]")
            .finish()
    }
}

impl Ed25519StateCheckpointSigner {
    /// Derives a state checkpoint signer from a 32-byte RFC 8032 seed, using
    /// the lowercase hex public key as `signer_id`.
    pub fn from_seed(seed: SecretKey32) -> Self {
        let signing_key = SigningKey::from_bytes(seed.expose_secret());
        let pub_bytes = signing_key.verifying_key().to_bytes();
        let signer_id = hex::encode(pub_bytes);
        Self {
            signer_id,
            signing_key,
        }
    }

    /// Derives a state checkpoint signer from a 32-byte seed bound to an
    /// explicit non-empty `signer_id`.
    pub fn from_seed_with_id(
        seed: SecretKey32,
        signer_id: impl Into<String>,
    ) -> Result<Self, CommitmentError> {
        let signer_id = signer_id.into();
        if signer_id.is_empty() {
            return Err(CommitmentError::SignatureFailed(
                CheckpointError::EmptySignerId,
            ));
        }
        let signing_key = SigningKey::from_bytes(seed.expose_secret());
        Ok(Self {
            signer_id,
            signing_key,
        })
    }

    /// Returns this signer's validated [`Ed25519PublicKey`].
    pub fn public_key(&self) -> Ed25519PublicKey {
        Ed25519PublicKey::from_bytes(self.signing_key.verifying_key().to_bytes())
            .expect("derived Ed25519 public key is canonical and non-weak")
    }

    /// Returns a matching [`Ed25519StateCheckpointVerifier`] bound to this
    /// signer's ID and public key.
    pub fn verifier(&self) -> Ed25519StateCheckpointVerifier {
        Ed25519StateCheckpointVerifier {
            verifying_key: self.signing_key.verifying_key(),
            expected_signer_id: Some(self.signer_id.clone()),
        }
    }
}

impl StateCheckpointSigner for Ed25519StateCheckpointSigner {
    fn signer_id(&self) -> &str {
        &self.signer_id
    }

    fn sign_state_checkpoint(
        &self,
        payload: &StateCheckpointPayload,
    ) -> Result<SignedStateCheckpoint, CommitmentError> {
        let msg = canonical_state_checkpoint_bytes(payload);
        let signature = self.signing_key.sign(&msg);
        Ok(SignedStateCheckpoint {
            payload: payload.clone(),
            signer_id: self.signer_id.clone(),
            signature_hex: hex::encode(signature.to_bytes()),
        })
    }
}

/// Strict RFC 8032 Ed25519 implementation of [`StateCheckpointVerifier`].
#[derive(Debug, Clone)]
pub struct Ed25519StateCheckpointVerifier {
    verifying_key: VerifyingKey,
    expected_signer_id: Option<String>,
}

impl Ed25519StateCheckpointVerifier {
    /// Creates a verifier bound to `public_key` and its lowercase hex encoding as `signer_id`.
    pub fn new(public_key: Ed25519PublicKey) -> Self {
        let verifying_key = VerifyingKey::from_bytes(public_key.as_bytes())
            .expect("Ed25519PublicKey already validated");
        Self {
            verifying_key,
            expected_signer_id: Some(public_key.to_hex()),
        }
    }

    /// Creates a verifier bound to `public_key` and an explicit non-empty `signer_id`.
    pub fn with_signer_id(
        public_key: Ed25519PublicKey,
        signer_id: impl Into<String>,
    ) -> Result<Self, CommitmentError> {
        let signer_id = signer_id.into();
        if signer_id.is_empty() {
            return Err(CommitmentError::SignatureFailed(
                CheckpointError::EmptySignerId,
            ));
        }
        let verifying_key = VerifyingKey::from_bytes(public_key.as_bytes())
            .expect("Ed25519PublicKey already validated");
        Ok(Self {
            verifying_key,
            expected_signer_id: Some(signer_id),
        })
    }

    /// Creates a verifier that checks `public_key` without restricting `signer_id`.
    pub fn any_signer_id(public_key: Ed25519PublicKey) -> Self {
        let verifying_key = VerifyingKey::from_bytes(public_key.as_bytes())
            .expect("Ed25519PublicKey already validated");
        Self {
            verifying_key,
            expected_signer_id: None,
        }
    }

    /// Returns the underlying validated [`Ed25519PublicKey`].
    pub fn public_key(&self) -> Ed25519PublicKey {
        Ed25519PublicKey::from_bytes(self.verifying_key.to_bytes())
            .expect("Ed25519PublicKey already validated")
    }

    fn verify_checkpoint_inner(
        &self,
        checkpoint: &SignedStateCheckpoint,
    ) -> Result<(), CheckpointError> {
        if let Some(expected) = &self.expected_signer_id {
            if checkpoint.signer_id != *expected {
                return Err(CheckpointError::SignerIdMismatch {
                    expected: expected.clone(),
                    actual: checkpoint.signer_id.clone(),
                });
            }
        }
        let mut sig_bytes = [0u8; 64];
        if !ct_decode_hex_slice(checkpoint.signature_hex.as_bytes(), &mut sig_bytes) {
            return Err(CheckpointError::InvalidSignatureEncoding);
        }
        let signature = Signature::from_bytes(&sig_bytes);
        let msg = canonical_state_checkpoint_bytes(&checkpoint.payload);
        self.verifying_key
            .verify_strict(&msg, &signature)
            .map_err(|_| CheckpointError::InvalidSignature)
    }
}

impl StateCheckpointVerifier for Ed25519StateCheckpointVerifier {
    fn verify_state_checkpoint(
        &self,
        checkpoint: &SignedStateCheckpoint,
    ) -> Result<(), CommitmentError> {
        self.verify_checkpoint_inner(checkpoint)
            .map_err(CommitmentError::SignatureFailed)
    }
}

/// Multi-key dispatcher for [`SignedStateCheckpoint`] verification (for example
/// during key rotation), failing closed on duplicate registration via
/// [`Self::try_insert`].
#[derive(Debug, Clone, Default)]
pub struct MultiKeyStateCheckpointVerifier {
    verifiers: BTreeMap<String, Ed25519StateCheckpointVerifier>,
}

impl MultiKeyStateCheckpointVerifier {
    /// Creates an empty multi-key state checkpoint verifier.
    pub fn new() -> Self {
        Self::default()
    }

    /// Registers a trusted signer under `signer_id`, failing closed with
    /// [`CheckpointError::DuplicateTrustedSigner`] if `signer_id` is already present.
    pub fn try_insert(
        &mut self,
        signer_id: impl Into<String>,
        public_key: Ed25519PublicKey,
    ) -> Result<(), CommitmentError> {
        let signer_id = signer_id.into();
        if signer_id.is_empty() {
            return Err(CommitmentError::SignatureFailed(
                CheckpointError::EmptySignerId,
            ));
        }
        if self.verifiers.contains_key(&signer_id) {
            return Err(CommitmentError::SignatureFailed(
                CheckpointError::DuplicateTrustedSigner(signer_id),
            ));
        }
        let verifier = Ed25519StateCheckpointVerifier::with_signer_id(public_key, &signer_id)?;
        self.verifiers.insert(signer_id, verifier);
        Ok(())
    }
}

impl StateCheckpointVerifier for MultiKeyStateCheckpointVerifier {
    fn verify_state_checkpoint(
        &self,
        checkpoint: &SignedStateCheckpoint,
    ) -> Result<(), CommitmentError> {
        let Some(verifier) = self.verifiers.get(&checkpoint.signer_id) else {
            return Err(CommitmentError::SignatureFailed(
                CheckpointError::UnknownSigner(checkpoint.signer_id.clone()),
            ));
        };
        verifier.verify_state_checkpoint(checkpoint)
    }
}

/// Validated M-of-N Ed25519 threshold quorum verifier for [`QuorumStateCheckpoint`],
/// forbidding duplicate signer IDs, aliased public keys, unknown signers, and
/// silent skipping of forged attestations.
#[derive(Debug, Clone)]
pub struct Ed25519StateQuorumVerifier {
    verifiers: BTreeMap<String, Ed25519StateCheckpointVerifier>,
    threshold: usize,
}

impl Ed25519StateQuorumVerifier {
    /// Builds a validated M-of-N Ed25519 quorum verifier for state checkpoints.
    pub fn new(
        signers: impl IntoIterator<Item = (String, Ed25519PublicKey)>,
        threshold: usize,
    ) -> Result<Self, CommitmentError> {
        let mut verifiers = BTreeMap::new();
        let mut seen_keys = BTreeSet::new();

        for (signer_id, public_key) in signers {
            if signer_id.is_empty() {
                return Err(CommitmentError::QuorumFailed(QuorumError::EmptySignerId));
            }
            if verifiers.contains_key(&signer_id) {
                return Err(CommitmentError::QuorumFailed(
                    QuorumError::DuplicateTrustedSigner(signer_id),
                ));
            }
            if !seen_keys.insert(*public_key.as_bytes()) {
                return Err(CommitmentError::QuorumFailed(
                    QuorumError::DuplicateTrustedPublicKey,
                ));
            }
            let verifier =
                Ed25519StateCheckpointVerifier::with_signer_id(public_key, signer_id.clone())
                    .map_err(|_| CommitmentError::QuorumFailed(QuorumError::EmptySignerId))?;
            verifiers.insert(signer_id, verifier);
        }

        let total_trusted = verifiers.len();
        if threshold == 0 || threshold > total_trusted {
            return Err(CommitmentError::QuorumFailed(
                QuorumError::InvalidThreshold {
                    threshold,
                    total_trusted,
                },
            ));
        }

        Ok(Self {
            verifiers,
            threshold,
        })
    }

    fn verify_quorum_inner(
        &self,
        checkpoint: &QuorumStateCheckpoint,
    ) -> Result<QuorumVerification, QuorumError> {
        let mut seen = BTreeSet::new();
        let mut verified_signers = Vec::with_capacity(checkpoint.attestations.len());

        for att in &checkpoint.attestations {
            if att.signer_id.is_empty() {
                return Err(QuorumError::EmptySignerId);
            }
            if !seen.insert(att.signer_id.as_str()) {
                return Err(QuorumError::DuplicateSigner(att.signer_id.clone()));
            }
            let Some(verifier) = self.verifiers.get(&att.signer_id) else {
                return Err(QuorumError::UnknownSigner(att.signer_id.clone()));
            };
            let signed = SignedStateCheckpoint {
                payload: checkpoint.payload.clone(),
                signer_id: att.signer_id.clone(),
                signature_hex: att.signature_hex.clone(),
            };
            verifier
                .verify_checkpoint_inner(&signed)
                .map_err(|source| QuorumError::InvalidSignature {
                    signer_id: att.signer_id.clone(),
                    source,
                })?;
            verified_signers.push(att.signer_id.clone());
        }

        if verified_signers.len() < self.threshold {
            return Err(QuorumError::InsufficientQuorum {
                verified: verified_signers.len(),
                required: self.threshold,
            });
        }

        Ok(QuorumVerification {
            verified_signers,
            threshold: self.threshold,
            total_trusted: self.verifiers.len(),
        })
    }

    /// Verifies that `checkpoint` satisfies the M-of-N quorum policy fail-closed.
    pub fn verify_state_checkpoint(
        &self,
        checkpoint: &QuorumStateCheckpoint,
    ) -> Result<QuorumVerification, CommitmentError> {
        self.verify_quorum_inner(checkpoint)
            .map_err(CommitmentError::QuorumFailed)
    }

    /// Authenticates BOTH quorum state checkpoints FIRST, then enforces
    /// monotonic progression and constant-time equivocation detection.
    pub fn verify_state_checkpoint_progression(
        &self,
        previous: &QuorumStateCheckpoint,
        candidate: &QuorumStateCheckpoint,
    ) -> Result<(), CommitmentError> {
        verify_quorum_state_checkpoint_progression(previous, candidate, self)
    }
}

/// Signs `payload` under [`DOMAIN_STATE_CHECKPOINT_V1`] using `signer`.
pub fn sign_state_checkpoint(
    signer: &impl StateCheckpointSigner,
    payload: &StateCheckpointPayload,
) -> Result<SignedStateCheckpoint, CommitmentError> {
    signer.sign_state_checkpoint(payload)
}

/// Verifies `checkpoint` cryptographically using `verifier`.
pub fn verify_state_checkpoint(
    checkpoint: &SignedStateCheckpoint,
    verifier: &impl StateCheckpointVerifier,
) -> Result<(), CommitmentError> {
    verifier.verify_state_checkpoint(checkpoint)
}

/// Signs `payload` with every signer in `signers` and bundles the resulting
/// attestations into a [`QuorumStateCheckpoint`].
pub fn sign_quorum_state_checkpoint<S: StateCheckpointSigner>(
    signers: &[&S],
    payload: &StateCheckpointPayload,
) -> Result<QuorumStateCheckpoint, CommitmentError> {
    let mut quorum = QuorumStateCheckpoint::new(payload.clone());
    for signer in signers {
        let signed = signer.sign_state_checkpoint(payload)?;
        quorum.push_signed(&signed)?;
    }
    Ok(quorum)
}

/// Verifies `checkpoint` against `quorum` using fail-closed M-of-N rules.
pub fn verify_quorum_state_checkpoint(
    checkpoint: &QuorumStateCheckpoint,
    quorum: &Ed25519StateQuorumVerifier,
) -> Result<QuorumVerification, CommitmentError> {
    quorum.verify_state_checkpoint(checkpoint)
}

fn verify_state_payload_progression(
    previous: &StateCheckpointPayload,
    candidate: &StateCheckpointPayload,
) -> Result<(), CommitmentError> {
    validate_state_checkpoint_invariants(previous)?;
    validate_state_checkpoint_invariants(candidate)?;

    if previous.context.protocol_version != candidate.context.protocol_version {
        return Err(CommitmentError::ProtocolVersionMismatch {
            expected: previous.context.protocol_version.clone(),
            actual: candidate.context.protocol_version.clone(),
        });
    }
    if previous.context.instance_id != candidate.context.instance_id {
        return Err(CommitmentError::CrossInstanceReplay {
            expected: previous.context.instance_id.clone(),
            actual: candidate.context.instance_id.clone(),
        });
    }
    if previous.context.network_id != candidate.context.network_id {
        return Err(CommitmentError::CrossNetworkReplay {
            expected: previous.context.network_id.clone(),
            actual: candidate.context.network_id.clone(),
        });
    }
    if candidate.audit_seq < previous.audit_seq {
        return Err(CommitmentError::AuditSeqRollback {
            previous: previous.audit_seq,
            candidate: candidate.audit_seq,
        });
    }
    if candidate.audit_seq == previous.audit_seq {
        let hash_ok = ct_eq_hex(&previous.audit_hash, &candidate.audit_hash);
        let root_ok = ct_eq_hex(&previous.audit_root, &candidate.audit_root);
        if !hash_ok || !root_ok {
            return Err(CommitmentError::AuditHashEquivocation {
                seq: candidate.audit_seq,
            });
        }
    }
    if candidate.ledger_seq < previous.ledger_seq {
        return Err(CommitmentError::LedgerSeqRollback {
            previous: previous.ledger_seq,
            candidate: candidate.ledger_seq,
        });
    }
    if candidate.entry_count < previous.entry_count {
        return Err(CommitmentError::EntryCountRollback {
            previous: previous.entry_count,
            candidate: candidate.entry_count,
        });
    }
    if candidate.ledger_seq == previous.ledger_seq
        && (candidate.entry_count != previous.entry_count
            || !ct_eq_hex(&previous.entries_root, &candidate.entries_root))
    {
        return Err(CommitmentError::CommitmentEquivocation(
            "entries root or count diverged at equal ledger_seq",
        ));
    }
    if candidate.ledger_seq == previous.ledger_seq && candidate.audit_seq == previous.audit_seq {
        let accounts_ok = ct_eq_hex(&previous.accounts_root, &candidate.accounts_root);
        let commit_ok = ct_eq_hex(&previous.commitment_hash, &candidate.commitment_hash);
        if candidate.account_count != previous.account_count || !accounts_ok || !commit_ok {
            return Err(CommitmentError::CommitmentEquivocation(
                "commitment diverged at equal ledger_seq and audit_seq",
            ));
        }
    }
    if candidate.backup_seq < previous.backup_seq {
        return Err(CommitmentError::BackupSeqRollback {
            previous: previous.backup_seq,
            candidate: candidate.backup_seq,
        });
    }
    Ok(())
}

/// Authenticates BOTH [`SignedStateCheckpoint`]s FIRST, then enforces payload
/// invariants, [`DomainContext`] equality, monotonic progression, and
/// constant-time equivocation detection.
pub fn verify_state_checkpoint_progression(
    previous: &SignedStateCheckpoint,
    candidate: &SignedStateCheckpoint,
    verifier: &impl StateCheckpointVerifier,
) -> Result<(), CommitmentError> {
    if let Err(err) = verifier.verify_state_checkpoint(previous) {
        return Err(match err {
            CommitmentError::SignatureFailed(ce) => CommitmentError::InvalidPreviousSignature(ce),
            other => other,
        });
    }
    if let Err(err) = verifier.verify_state_checkpoint(candidate) {
        return Err(match err {
            CommitmentError::SignatureFailed(ce) => CommitmentError::InvalidCandidateSignature(ce),
            other => other,
        });
    }
    verify_state_payload_progression(&previous.payload, &candidate.payload)
}

/// Authenticates BOTH [`QuorumStateCheckpoint`]s FIRST, then enforces payload
/// invariants, [`DomainContext`] equality, monotonic progression, and
/// constant-time equivocation detection.
pub fn verify_quorum_state_checkpoint_progression(
    previous: &QuorumStateCheckpoint,
    candidate: &QuorumStateCheckpoint,
    quorum: &Ed25519StateQuorumVerifier,
) -> Result<(), CommitmentError> {
    quorum
        .verify_quorum_inner(previous)
        .map_err(CommitmentError::InvalidPreviousQuorum)?;
    quorum
        .verify_quorum_inner(candidate)
        .map_err(CommitmentError::InvalidCandidateQuorum)?;
    verify_state_payload_progression(&previous.payload, &candidate.payload)
}

/// Authenticates `checkpoint` FIRST, validates payload invariants, and verifies
/// that `input` recomputes the exact committed state (roots, counts, balances,
/// zero-sum conservation, and [`DomainContext`]).
pub fn verify_snapshot_against_state_checkpoint(
    input: &LedgerSnapshotInput,
    checkpoint: &SignedStateCheckpoint,
    verifier: &impl StateCheckpointVerifier,
) -> Result<(), CommitmentError> {
    verifier.verify_state_checkpoint(checkpoint)?;
    validate_state_checkpoint_invariants(&checkpoint.payload)?;
    verify_state_commitment(input, &checkpoint.payload.state_commitment())
}

/// Authenticates an M-of-N [`QuorumStateCheckpoint`] FIRST, validates payload
/// invariants, and verifies `input` against the committed [`StateCommitment`].
pub fn verify_snapshot_against_quorum_state_checkpoint(
    input: &LedgerSnapshotInput,
    checkpoint: &QuorumStateCheckpoint,
    quorum: &Ed25519StateQuorumVerifier,
) -> Result<QuorumVerification, CommitmentError> {
    let qv = quorum.verify_state_checkpoint(checkpoint)?;
    validate_state_checkpoint_invariants(&checkpoint.payload)?;
    verify_state_commitment(input, &checkpoint.payload.state_commitment())?;
    Ok(qv)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::merkle::EMPTY_MERKLE_ROOT;
    use alloc::format;
    use alloc::vec;

    fn test_audit_hash(tag: &str) -> String {
        let mut h = Sha256::new();
        h.update(b"audit:");
        h.update(tag.as_bytes());
        hex::encode(h.finalize())
    }

    fn test_context() -> DomainContext {
        DomainContext {
            protocol_version: String::from(PROTOCOL_VERSION_V1),
            instance_id: String::from("inst-alpha.example.test"),
            network_id: String::from("net-alpha"),
        }
    }

    fn make_valid_snapshot() -> LedgerSnapshotInput {
        LedgerSnapshotInput {
            context: test_context(),
            ledger_seq: 2,
            accounts: vec![
                AccountState {
                    account_id: String::from("acct-sys"),
                    is_system: true,
                    balance: -500,
                },
                AccountState {
                    account_id: String::from("acct-member-a"),
                    is_system: false,
                    balance: 300,
                },
                AccountState {
                    account_id: String::from("acct-member-b"),
                    is_system: false,
                    balance: 200,
                },
            ],
            entries: vec![
                EntryRecord {
                    entry_id: String::from("ent-1d"),
                    tx_id: String::from("tx-1"),
                    account_id: String::from("acct-sys"),
                    ledger_seq: 1,
                    amount: -500,
                    posted_at_ms: 1_700_000_001_000,
                },
                EntryRecord {
                    entry_id: String::from("ent-1c"),
                    tx_id: String::from("tx-1"),
                    account_id: String::from("acct-member-a"),
                    ledger_seq: 1,
                    amount: 500,
                    posted_at_ms: 1_700_000_001_000,
                },
                EntryRecord {
                    entry_id: String::from("ent-2d"),
                    tx_id: String::from("tx-2"),
                    account_id: String::from("acct-member-a"),
                    ledger_seq: 2,
                    amount: -200,
                    posted_at_ms: 1_700_000_002_000,
                },
                EntryRecord {
                    entry_id: String::from("ent-2c"),
                    tx_id: String::from("tx-2"),
                    account_id: String::from("acct-member-b"),
                    ledger_seq: 2,
                    amount: 200,
                    posted_at_ms: 1_700_000_002_000,
                },
            ],
            audit: vec![
                AuditAnchorPoint {
                    seq: 1,
                    hash: test_audit_hash("1"),
                },
                AuditAnchorPoint {
                    seq: 2,
                    hash: test_audit_hash("2"),
                },
                AuditAnchorPoint {
                    seq: 3,
                    hash: test_audit_hash("3"),
                },
            ],
        }
    }

    #[test]
    fn signer_debug_redacts_key_material() {
        let signer = Ed25519StateCheckpointSigner::from_seed_with_id(
            SecretKey32::from_bytes([0x42; 32]),
            "witness-redacted",
        )
        .expect("signer");
        let rendered = format!("{signer:?}");
        assert!(rendered.contains("witness-redacted"));
        assert!(rendered.contains("[REDACTED]"));
        assert!(!rendered.contains("424242"));
    }

    #[test]
    fn genesis_and_canonical_permutation_invariance() {
        let genesis = LedgerSnapshotInput {
            context: test_context(),
            ledger_seq: 0,
            accounts: Vec::new(),
            entries: Vec::new(),
            audit: Vec::new(),
        };
        let gc = compute_state_commitment(&genesis).expect("genesis");
        let empty_hex = hex::encode(EMPTY_MERKLE_ROOT);
        assert_eq!(gc.accounts_root, empty_hex);
        assert_eq!(gc.entries_root, empty_hex);
        assert_eq!(gc.audit_root, empty_hex);
        assert_eq!(gc.audit_seq, 0);
        assert!(gc.audit_hash.is_empty());
        assert_eq!(verify_state_commitment(&genesis, &gc), Ok(()));

        let snap = make_valid_snapshot();
        let c1 = compute_state_commitment(&snap).expect("c1");
        let mut permuted = snap.clone();
        permuted.accounts.reverse();
        permuted.entries.reverse();
        let c2 = compute_state_commitment(&permuted).expect("c2");
        assert_eq!(c1, c2);
        assert_eq!(verify_state_commitment(&permuted, &c1), Ok(()));
    }

    #[test]
    fn large_balances_exceeding_i64_sum_succeed_via_exact_i128() {
        let half_max = MAX_BALANCE / 2;
        let snap = LedgerSnapshotInput {
            context: test_context(),
            ledger_seq: 4,
            accounts: vec![
                AccountState {
                    account_id: String::from("acct-sys"),
                    is_system: true,
                    balance: -MAX_BALANCE,
                },
                AccountState {
                    account_id: String::from("acct-neg"),
                    is_system: false,
                    balance: -MAX_BALANCE,
                },
                AccountState {
                    account_id: String::from("acct-pos-1"),
                    is_system: false,
                    balance: MAX_BALANCE,
                },
                AccountState {
                    account_id: String::from("acct-pos-2"),
                    is_system: false,
                    balance: MAX_BALANCE,
                },
            ],
            entries: vec![
                EntryRecord {
                    entry_id: String::from("e1a"),
                    tx_id: String::from("t1"),
                    account_id: String::from("acct-sys"),
                    ledger_seq: 1,
                    amount: -half_max,
                    posted_at_ms: 1,
                },
                EntryRecord {
                    entry_id: String::from("e1b"),
                    tx_id: String::from("t1"),
                    account_id: String::from("acct-pos-1"),
                    ledger_seq: 1,
                    amount: half_max,
                    posted_at_ms: 1,
                },
                EntryRecord {
                    entry_id: String::from("e2a"),
                    tx_id: String::from("t2"),
                    account_id: String::from("acct-sys"),
                    ledger_seq: 2,
                    amount: -half_max,
                    posted_at_ms: 2,
                },
                EntryRecord {
                    entry_id: String::from("e2b"),
                    tx_id: String::from("t2"),
                    account_id: String::from("acct-pos-1"),
                    ledger_seq: 2,
                    amount: half_max,
                    posted_at_ms: 2,
                },
                EntryRecord {
                    entry_id: String::from("e3a"),
                    tx_id: String::from("t3"),
                    account_id: String::from("acct-neg"),
                    ledger_seq: 3,
                    amount: -half_max,
                    posted_at_ms: 3,
                },
                EntryRecord {
                    entry_id: String::from("e3b"),
                    tx_id: String::from("t3"),
                    account_id: String::from("acct-pos-2"),
                    ledger_seq: 3,
                    amount: half_max,
                    posted_at_ms: 3,
                },
                EntryRecord {
                    entry_id: String::from("e4a"),
                    tx_id: String::from("t4"),
                    account_id: String::from("acct-neg"),
                    ledger_seq: 4,
                    amount: -half_max,
                    posted_at_ms: 4,
                },
                EntryRecord {
                    entry_id: String::from("e4b"),
                    tx_id: String::from("t4"),
                    account_id: String::from("acct-pos-2"),
                    ledger_seq: 4,
                    amount: half_max,
                    posted_at_ms: 4,
                },
            ],
            audit: Vec::new(),
        };
        let c = compute_state_commitment(&snap).expect("large balance commitment");
        assert_eq!(verify_state_commitment(&snap, &c), Ok(()));
    }

    #[test]
    fn state_checkpoint_auth_first_progression_and_quorum_roundtrip() {
        let s1 = Ed25519StateCheckpointSigner::from_seed_with_id(
            SecretKey32::from_bytes([0x11; 32]),
            "witness-1",
        )
        .unwrap();
        let s2 = Ed25519StateCheckpointSigner::from_seed_with_id(
            SecretKey32::from_bytes([0x22; 32]),
            "witness-2",
        )
        .unwrap();
        let s3 = Ed25519StateCheckpointSigner::from_seed_with_id(
            SecretKey32::from_bytes([0x33; 32]),
            "witness-3",
        )
        .unwrap();

        let snap = make_valid_snapshot();
        let c = compute_state_commitment(&snap).unwrap();
        let p1 = StateCheckpointPayload::new(&c, 1, 1_700_000_001_000).unwrap();
        let mut p2 = p1.clone();
        p2.backup_seq = 2;

        let signed1 = sign_state_checkpoint(&s1, &p1).unwrap();
        let signed2 = sign_state_checkpoint(&s1, &p2).unwrap();
        assert_eq!(verify_state_checkpoint(&signed1, &s1.verifier()), Ok(()));
        assert_eq!(
            verify_state_checkpoint_progression(&signed1, &signed2, &s1.verifier()),
            Ok(())
        );
        assert!(matches!(
            verify_state_checkpoint_progression(&signed2, &signed1, &s1.verifier()),
            Err(CommitmentError::BackupSeqRollback {
                previous: 2,
                candidate: 1
            })
        ));

        // Auth-first check: forged checkpoint with negative sequence returns signature error.
        let mut forged = signed2.clone();
        forged.payload.audit_seq = -99;
        assert!(matches!(
            verify_state_checkpoint_progression(&signed1, &forged, &s1.verifier()),
            Err(CommitmentError::InvalidCandidateSignature(
                CheckpointError::InvalidSignature
            ))
        ));

        // 2-of-3 quorum roundtrip & progression.
        let quorum = Ed25519StateQuorumVerifier::new(
            [
                (String::from("witness-1"), s1.public_key()),
                (String::from("witness-2"), s2.public_key()),
                (String::from("witness-3"), s3.public_key()),
            ],
            2,
        )
        .unwrap();
        let q1 = sign_quorum_state_checkpoint(&[&s1, &s2], &p1).unwrap();
        let q2 = sign_quorum_state_checkpoint(&[&s2, &s3], &p2).unwrap();
        let qv = verify_quorum_state_checkpoint(&q2, &quorum).unwrap();
        assert_eq!(qv.verified_signers, vec!["witness-2", "witness-3"]);
        assert_eq!(
            verify_quorum_state_checkpoint_progression(&q1, &q2, &quorum),
            Ok(())
        );
        assert!(verify_snapshot_against_quorum_state_checkpoint(&snap, &q2, &quorum).is_ok());
    }
}
