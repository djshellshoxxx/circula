//! Offline verification evaluators for Circula (CPS-002 §9.1, CPS-013 §4.1,
//! §6.3, §6.4(4), §6.4(5)).
//!
//! Covers:
//! - `verify_snapshot` (CPS-002 §9.1 checks 1–5 via [`circula_core::snapshot::verify_snapshot`])
//! - `verify_anchor_against_chains` (CPS-013 §4.1 via [`circula_crypto::anchor`])
//! - `verify_checkpoint_quorum` (CPS-013 §6.3 via [`circula_crypto::checkpoint::Ed25519QuorumVerifier`])
//! - `verify_checkpoint_against_audit_chain` & `verify_quorum_checkpoint_against_audit_chain`
//!   (CPS-013 §6.4(4) via [`circula_crypto::checkpoint`])
//! - `verify_checkpoint_progression` (CPS-013 §6.4(5) via
//!   [`circula_crypto::checkpoint::verify_monotonic_progression`])
//!
//! Every new input struct enforces `#[serde(deny_unknown_fields)]`, redacts
//! sensitive data and identifiers in [`fmt::Debug`], applies canonical integer
//! deserialization (`de_money_i64`) on monetary fields (D13), and returns only
//! fixed, non-echoing [`EvalError`] messages on failure.

use std::collections::BTreeMap;
use std::fmt;

use circula_core::snapshot::{
    verify_snapshot, AccountRow, CreditCheckRow, CreditCoverage, CreditEvidence, CreditProblem,
    CreditWitness, EntryRow, LedgerSnapshot, LimitOverride, PolicyRow, SnapshotError,
    SnapshotFinding, SnapshotTable, TransactionRow,
};
use circula_core::state::{TxKind, TxStatus};
use circula_crypto::anchor::{
    verify_anchor_against_chains, verify_anchor_json, AnchorAuthStatus, AnchorChainFinding,
    AnchorError,
};
use circula_crypto::audit::AuditEventRecord;
use circula_crypto::checkpoint::{
    validate_payload_invariants, verify_checkpoint_against_audit_chain,
    verify_monotonic_progression, verify_quorum_checkpoint_against_audit_chain,
    CheckpointAttestation, CheckpointChainError, CheckpointError, CheckpointPayload,
    CheckpointVerifier, Ed25519CheckpointVerifier, Ed25519PublicKey, Ed25519QuorumVerifier,
    QuorumCheckpoint, QuorumError, RollbackError, SignedCheckpoint,
};
use circula_crypto::secret::SecretBytes;
use serde::de::{self, Deserializer, MapAccess, Visitor};
use serde::{Deserialize, Serialize};
use serde_json::Value;

use super::{
    de_i64_flexible, de_money_i64, de_opt_i64_flexible, EvalError, EvalResponse,
    RedactedSecretString,
};

// ---------------------------------------------------------------------------
// Shared strict wire inputs & deserialization helpers
// ---------------------------------------------------------------------------

/// Deserializes a JSON object into a [`BTreeMap<String, String>`], failing
/// closed if the JSON input repeats any key.
fn de_unique_string_map<'de, D>(deserializer: D) -> Result<BTreeMap<String, String>, D::Error>
where
    D: Deserializer<'de>,
{
    struct UniqueMapVisitor;

    impl<'de> Visitor<'de> for UniqueMapVisitor {
        type Value = BTreeMap<String, String>;

        fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
            formatter.write_str("a JSON object with unique string keys and string values")
        }

        fn visit_map<M: MapAccess<'de>>(self, mut access: M) -> Result<Self::Value, M::Error> {
            let mut map = BTreeMap::new();
            while let Some((key, value)) = access.next_entry::<String, String>()? {
                if map.insert(key, value).is_some() {
                    return Err(de::Error::custom("duplicate key in object"));
                }
            }
            Ok(map)
        }
    }

    deserializer.deserialize_map(UniqueMapVisitor)
}

/// Strict (`deny_unknown_fields`) wire input for one [`AuditEventRecord`].
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct StrictAuditEventInput {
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
    /// Event timestamp in Unix milliseconds (`occurred_at_ms` or `occurred_at_unix_ms`).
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
    /// Persisted chain hash.
    #[serde(default)]
    pub hash: String,
}

impl fmt::Debug for StrictAuditEventInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("StrictAuditEventInput([REDACTED])")
    }
}

impl From<StrictAuditEventInput> for AuditEventRecord {
    fn from(v: StrictAuditEventInput) -> Self {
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

/// Strict (`deny_unknown_fields`) wire input for an expected audit chain head.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct StrictAuditHeadInput {
    /// Expected head sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub seq: i64,
    /// Expected head hash.
    pub hash: String,
}

impl fmt::Debug for StrictAuditHeadInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("StrictAuditHeadInput([REDACTED])")
    }
}

/// Strict (`deny_unknown_fields`) wire input for [`CheckpointPayload`].
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct StrictCheckpointPayloadInput {
    /// Network identifier (`""` for platform scope).
    #[serde(default)]
    pub network_id: String,
    /// Audit chain head sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub audit_seq: i64,
    /// Audit chain head hash (`""` iff `audit_seq == 0`).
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

impl fmt::Debug for StrictCheckpointPayloadInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("StrictCheckpointPayloadInput([REDACTED])")
    }
}

impl From<StrictCheckpointPayloadInput> for CheckpointPayload {
    fn from(v: StrictCheckpointPayloadInput) -> Self {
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

/// Strict (`deny_unknown_fields`) wire input for [`SignedCheckpoint`].
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct StrictSignedCheckpointInput {
    /// Attested checkpoint payload.
    pub payload: StrictCheckpointPayloadInput,
    /// Signer identifier.
    pub signer_id: String,
    /// 128-character hex-encoded Ed25519 signature.
    pub signature_hex: String,
}

impl fmt::Debug for StrictSignedCheckpointInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("StrictSignedCheckpointInput([REDACTED])")
    }
}

impl From<StrictSignedCheckpointInput> for SignedCheckpoint {
    fn from(v: StrictSignedCheckpointInput) -> Self {
        Self {
            payload: CheckpointPayload::from(v.payload),
            signer_id: v.signer_id,
            signature_hex: v.signature_hex,
        }
    }
}

/// Strict (`deny_unknown_fields`) wire input for [`CheckpointAttestation`].
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct CheckpointAttestationInput {
    /// Identifier of the attesting operator or witness.
    pub signer_id: String,
    /// 128-character hex-encoded Ed25519 signature over the parent payload.
    pub signature_hex: String,
}

impl fmt::Debug for CheckpointAttestationInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("CheckpointAttestationInput([REDACTED])")
    }
}

/// Strict (`deny_unknown_fields`) wire input for [`QuorumCheckpoint`].
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct QuorumCheckpointInput {
    /// Checkpoint payload attested by all listed signers.
    pub payload: StrictCheckpointPayloadInput,
    /// Individual operator/witness attestations over `payload`.
    pub attestations: Vec<CheckpointAttestationInput>,
}

impl fmt::Debug for QuorumCheckpointInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("QuorumCheckpointInput([REDACTED])")
    }
}

impl From<QuorumCheckpointInput> for QuorumCheckpoint {
    fn from(v: QuorumCheckpointInput) -> Self {
        Self {
            payload: CheckpointPayload::from(v.payload),
            attestations: v
                .attestations
                .into_iter()
                .map(|att| CheckpointAttestation {
                    signer_id: att.signer_id,
                    signature_hex: att.signature_hex,
                })
                .collect(),
        }
    }
}

// ---------------------------------------------------------------------------
// (b) verify_snapshot (CPS-002 §9.1 checks 1–5)
// ---------------------------------------------------------------------------

/// Wire input for one append-only policy version row (`network_policies`).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SnapshotPolicyRowInput {
    /// Owning network identifier.
    pub network_id: String,
    /// Policy version number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub version: i64,
    /// Default credit limit in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub default_credit_limit: i64,
}

impl fmt::Debug for SnapshotPolicyRowInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SnapshotPolicyRowInput([REDACTED])")
    }
}

/// Wire input for one account row (`accounts`).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SnapshotAccountRowInput {
    /// Owning network identifier.
    pub network_id: String,
    /// Account identifier.
    pub id: String,
    /// Whether this account is the network's system account.
    pub is_system: bool,
    /// Cached balance in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub balance: i64,
}

impl fmt::Debug for SnapshotAccountRowInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SnapshotAccountRowInput([REDACTED])")
    }
}

/// Wire input for one transaction row (`transactions`).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SnapshotTransactionRowInput {
    /// Owning network identifier.
    pub network_id: String,
    /// Transaction identifier.
    pub id: String,
    /// Transaction kind (`trade`, `grant`, `reversal`, etc.).
    pub kind: TxKind,
    /// Persisted transaction status.
    pub status: TxStatus,
    /// Transaction amount in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub amount: i64,
    /// Recorded cumulative reversals in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub reversed_total: i64,
    /// Original transaction identifier (required for [`TxKind::Reversal`]).
    #[serde(default)]
    pub original_tx_id: Option<String>,
}

impl fmt::Debug for SnapshotTransactionRowInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SnapshotTransactionRowInput([REDACTED])")
    }
}

/// Wire input for one ledger entry row (`ledger_entries`).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SnapshotEntryRowInput {
    /// Owning network identifier.
    pub network_id: String,
    /// Entry identifier.
    pub id: String,
    /// Owning transaction identifier.
    pub tx_id: String,
    /// Account identifier being debited or credited.
    pub account_id: String,
    /// Signed entry amount in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub amount: i64,
    /// Per-network ledger sequence number.
    #[serde(deserialize_with = "de_i64_flexible")]
    pub ledger_seq: i64,
    /// Posting time in Unix milliseconds (`posted_at` or alias `posted_at_ms`).
    #[serde(alias = "posted_at_ms", deserialize_with = "de_i64_flexible")]
    pub posted_at: i64,
}

impl fmt::Debug for SnapshotEntryRowInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SnapshotEntryRowInput([REDACTED])")
    }
}

/// Wire input for a per-account credit limit override inside a credit witness.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SnapshotLimitOverrideInput {
    /// Override magnitude in minor units (`i64` or canonical decimal string).
    #[serde(deserialize_with = "de_money_i64")]
    pub limit: i64,
    /// Optional exclusive expiry timestamp in Unix milliseconds (`null` never expires).
    #[serde(default, deserialize_with = "de_opt_i64_flexible")]
    pub until: Option<i64>,
}

impl fmt::Debug for SnapshotLimitOverrideInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SnapshotLimitOverrideInput([REDACTED])")
    }
}

/// Wire input for [`CreditEvidence`].
#[derive(Clone, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case", deny_unknown_fields)]
pub enum SnapshotCreditEvidenceInput {
    /// Legacy marker (`legacy_unverified = 1`) for debits predating witnesses.
    ///
    /// Uses an empty struct variant rather than a unit variant so serde's
    /// `deny_unknown_fields` rejects any extra fields attached to a legacy
    /// marker (CPS-002 §9.1(5)).
    LegacyUnverified {},
    /// Witnessed inputs observed when the debit was posted.
    Witness {
        /// Decision time in Unix milliseconds (`checked_at` or alias `checked_at_ms`).
        #[serde(alias = "checked_at_ms", deserialize_with = "de_i64_flexible")]
        checked_at: i64,
        /// Policy version in force.
        #[serde(deserialize_with = "de_i64_flexible")]
        policy_version: i64,
        /// Payer balance just before the debit (`i64` or canonical decimal string).
        #[serde(deserialize_with = "de_money_i64")]
        balance_before: i64,
        /// Whether the payer was the system account.
        is_system: bool,
        /// Optional per-account override in force or expired at the time.
        #[serde(default)]
        limit_override: Option<SnapshotLimitOverrideInput>,
        /// Effective credit limit applied (`i64` or canonical decimal string).
        #[serde(deserialize_with = "de_money_i64")]
        effective_limit: i64,
    },
}

impl fmt::Debug for SnapshotCreditEvidenceInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SnapshotCreditEvidenceInput([REDACTED])")
    }
}

/// Wire input for one `posting_credit_checks` row.
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct SnapshotCreditCheckRowInput {
    /// Entry identifier the evidence belongs to.
    pub entry_id: String,
    /// Network identifier recorded on the evidence.
    pub network_id: String,
    /// Recorded decision inputs or legacy marker.
    pub evidence: SnapshotCreditEvidenceInput,
}

impl fmt::Debug for SnapshotCreditCheckRowInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SnapshotCreditCheckRowInput([REDACTED])")
    }
}

/// Wire input for `verify_snapshot` (CPS-002 §9.1 checks 1–5).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VerifySnapshotInput {
    /// Network identifier under verification.
    pub network_id: String,
    /// Versioned network policies (`network_policies`).
    pub policies: Vec<SnapshotPolicyRowInput>,
    /// All accounts in the network, including the system account.
    pub accounts: Vec<SnapshotAccountRowInput>,
    /// All transactions in every status.
    pub transactions: Vec<SnapshotTransactionRowInput>,
    /// All ledger entries, in any order.
    pub entries: Vec<SnapshotEntryRowInput>,
    /// All credit witnesses and legacy markers (`posting_credit_checks`).
    pub credit_checks: Vec<SnapshotCreditCheckRowInput>,
}

impl fmt::Debug for VerifySnapshotInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("VerifySnapshotInput([REDACTED])")
    }
}

#[derive(Serialize)]
struct SnapshotCreditCoverageOutput {
    status: &'static str,
    complete: bool,
    checked_debits: u64,
    system_debits: u64,
    legacy_unverified_debits: u64,
    unverifiable_debits: u64,
}

impl From<CreditCoverage> for SnapshotCreditCoverageOutput {
    fn from(c: CreditCoverage) -> Self {
        let complete = c.is_complete();
        Self {
            status: if complete { "complete" } else { "partial" },
            complete,
            checked_debits: c.checked_debits,
            system_debits: c.system_debits,
            legacy_unverified_debits: c.legacy_unverified_debits,
            unverifiable_debits: c.unverifiable_debits,
        }
    }
}

#[derive(Serialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
enum SnapshotCreditProblemOutput {
    EvidenceOnNonDebit,
    MissingWitness,
    MissingPolicy {
        version: i64,
    },
    InvalidPolicyVersion {
        version: i64,
    },
    EvidenceMismatch,
    LimitMismatch {
        recorded: String,
        recomputed: String,
    },
    PriorBalanceMismatch {
        recorded: String,
        reconstructed: String,
    },
    OverLimit {
        account_id: String,
        balance: String,
        limit: String,
    },
}

impl From<CreditProblem<'_>> for SnapshotCreditProblemOutput {
    fn from(problem: CreditProblem<'_>) -> Self {
        match problem {
            CreditProblem::EvidenceOnNonDebit => Self::EvidenceOnNonDebit,
            CreditProblem::MissingWitness => Self::MissingWitness,
            CreditProblem::MissingPolicy { version } => Self::MissingPolicy { version },
            CreditProblem::InvalidPolicyVersion { version } => {
                Self::InvalidPolicyVersion { version }
            }
            CreditProblem::EvidenceMismatch => Self::EvidenceMismatch,
            CreditProblem::LimitMismatch {
                recorded,
                recomputed,
            } => Self::LimitMismatch {
                recorded: recorded.to_string(),
                recomputed: recomputed.to_string(),
            },
            CreditProblem::PriorBalanceMismatch {
                recorded,
                reconstructed,
            } => Self::PriorBalanceMismatch {
                recorded: recorded.to_string(),
                reconstructed: reconstructed.to_string(),
            },
            CreditProblem::OverLimit {
                account_id,
                balance,
                limit,
            } => Self::OverLimit {
                account_id: account_id.to_owned(),
                balance: balance.to_string(),
                limit: limit.to_string(),
            },
        }
    }
}

#[derive(Serialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
enum SnapshotFindingOutput {
    BalanceMismatch {
        account_id: String,
        cached: String,
        summed: String,
    },
    PostedEntriesInvalid {
        tx_id: String,
        count: usize,
        sum: String,
    },
    UnpostedHasEntries {
        tx_id: String,
        count: usize,
    },
    NetworkNotZeroSum {
        balances: String,
        entries: String,
    },
    ReversalMismatch {
        tx_id: String,
        recorded: String,
        summed: String,
    },
    Credit {
        entry_id: String,
        problem: SnapshotCreditProblemOutput,
    },
}

impl From<SnapshotFinding<'_>> for SnapshotFindingOutput {
    fn from(finding: SnapshotFinding<'_>) -> Self {
        match finding {
            SnapshotFinding::BalanceMismatch {
                account_id,
                cached,
                summed,
            } => Self::BalanceMismatch {
                account_id: account_id.to_owned(),
                cached: cached.to_string(),
                summed: summed.to_string(),
            },
            SnapshotFinding::PostedEntriesInvalid { tx_id, count, sum } => {
                Self::PostedEntriesInvalid {
                    tx_id: tx_id.to_owned(),
                    count,
                    sum: sum.to_string(),
                }
            }
            SnapshotFinding::UnpostedHasEntries { tx_id, count } => Self::UnpostedHasEntries {
                tx_id: tx_id.to_owned(),
                count,
            },
            SnapshotFinding::NetworkNotZeroSum { balances, entries } => Self::NetworkNotZeroSum {
                balances: balances.to_string(),
                entries: entries.to_string(),
            },
            SnapshotFinding::ReversalMismatch {
                tx_id,
                recorded,
                summed,
            } => Self::ReversalMismatch {
                tx_id: tx_id.to_owned(),
                recorded: recorded.to_string(),
                summed: summed.to_string(),
            },
            SnapshotFinding::Credit { entry_id, problem } => Self::Credit {
                entry_id: entry_id.to_owned(),
                problem: SnapshotCreditProblemOutput::from(problem),
            },
        }
    }
}

#[derive(Serialize)]
struct VerifySnapshotOutput {
    ok: bool,
    accounts_checked: usize,
    transactions_checked: usize,
    entries_checked: usize,
    credit_coverage: SnapshotCreditCoverageOutput,
    findings: Vec<SnapshotFindingOutput>,
}

fn snapshot_table_name(table: SnapshotTable) -> &'static str {
    match table {
        SnapshotTable::Accounts => "accounts",
        SnapshotTable::Transactions => "transactions",
        SnapshotTable::Entries => "entries",
        SnapshotTable::CreditChecks => "credit_checks",
    }
}

fn snapshot_error_to_eval(err: SnapshotError<'_>) -> EvalError {
    match err {
        SnapshotError::InvalidPolicyRow { .. } => EvalError::with_field_detail(
            "invalid_policy_row",
            "policies",
            "invalid_policy_row",
            "snapshot policy row belongs to another network or repeats a version",
        ),
        SnapshotError::ForeignNetwork { table, .. } => EvalError::with_field_detail(
            "foreign_network",
            snapshot_table_name(table),
            "foreign_network",
            "snapshot row belongs to another network",
        ),
        SnapshotError::DuplicateRow { table, .. } => EvalError::with_field_detail(
            "duplicate_row",
            snapshot_table_name(table),
            "duplicate_row",
            "snapshot table contains a duplicate row identifier",
        ),
        SnapshotError::MissingReference { table, .. } => EvalError::with_field_detail(
            "missing_reference",
            snapshot_table_name(table),
            "missing_reference",
            "snapshot row references a missing account, transaction, or entry",
        ),
        SnapshotError::TransientStatus { .. } => EvalError::with_field_detail(
            "transient_status",
            "transactions",
            "transient_status",
            "snapshot transaction has the transient status accepted",
        ),
    }
}

impl VerifySnapshotInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let policies: Vec<PolicyRow<'_>> = self
            .policies
            .iter()
            .map(|p| PolicyRow {
                network_id: p.network_id.as_str(),
                version: p.version,
                default_credit_limit: p.default_credit_limit,
            })
            .collect();
        let accounts: Vec<AccountRow<'_>> = self
            .accounts
            .iter()
            .map(|a| AccountRow {
                network_id: a.network_id.as_str(),
                id: a.id.as_str(),
                is_system: a.is_system,
                balance: a.balance,
            })
            .collect();
        let transactions: Vec<TransactionRow<'_>> = self
            .transactions
            .iter()
            .map(|t| TransactionRow {
                network_id: t.network_id.as_str(),
                id: t.id.as_str(),
                kind: t.kind,
                status: t.status,
                amount: t.amount,
                reversed_total: t.reversed_total,
                original_tx_id: t.original_tx_id.as_deref(),
            })
            .collect();
        let entries: Vec<EntryRow<'_>> = self
            .entries
            .iter()
            .map(|e| EntryRow {
                network_id: e.network_id.as_str(),
                id: e.id.as_str(),
                tx_id: e.tx_id.as_str(),
                account_id: e.account_id.as_str(),
                amount: e.amount,
                ledger_seq: e.ledger_seq,
                posted_at: e.posted_at,
            })
            .collect();
        let credit_checks: Vec<CreditCheckRow<'_>> = self
            .credit_checks
            .iter()
            .map(|c| CreditCheckRow {
                entry_id: c.entry_id.as_str(),
                network_id: c.network_id.as_str(),
                evidence: match &c.evidence {
                    SnapshotCreditEvidenceInput::LegacyUnverified {} => {
                        CreditEvidence::LegacyUnverified
                    }
                    SnapshotCreditEvidenceInput::Witness {
                        checked_at,
                        policy_version,
                        balance_before,
                        is_system,
                        limit_override,
                        effective_limit,
                    } => CreditEvidence::Witness(CreditWitness {
                        checked_at: *checked_at,
                        policy_version: *policy_version,
                        balance_before: *balance_before,
                        is_system: *is_system,
                        limit_override: limit_override.as_ref().map(|o| LimitOverride {
                            limit: o.limit,
                            until: o.until,
                        }),
                        effective_limit: *effective_limit,
                    }),
                },
            })
            .collect();

        let snapshot = LedgerSnapshot {
            network_id: self.network_id.as_str(),
            policies: &policies,
            accounts: &accounts,
            transactions: &transactions,
            entries: &entries,
            credit_checks: &credit_checks,
        };

        match verify_snapshot(&snapshot) {
            Ok(report) => EvalResponse::success(VerifySnapshotOutput {
                ok: report.is_clean(),
                accounts_checked: accounts.len(),
                transactions_checked: transactions.len(),
                entries_checked: entries.len(),
                credit_coverage: SnapshotCreditCoverageOutput::from(report.coverage),
                findings: report
                    .findings
                    .into_iter()
                    .map(SnapshotFindingOutput::from)
                    .collect(),
            }),
            Err(err) => EvalResponse::failure(snapshot_error_to_eval(err)),
        }
    }
}

// ---------------------------------------------------------------------------
// (c) verify_anchor_against_chains (CPS-013 §4.1)
// ---------------------------------------------------------------------------

/// Wire input for `verify_anchor_against_chains` (CPS-013 §4.1).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VerifyAnchorAgainstChainsInput {
    /// Audit anchor JSON object or raw JSON string.
    pub anchor: Value,
    /// Optional hex-encoded HMAC-SHA256 key (redacted in `Debug` and zeroized on drop).
    #[serde(default)]
    pub key_hex: Option<RedactedSecretString>,
    /// Live database identity (`anchor_db_id_from_events(...)` or `""` for an empty DB).
    pub live_db_id: String,
    /// Ordered live platform-scope audit events (`network_id == ""`).
    #[serde(default)]
    pub platform_events: Vec<StrictAuditEventInput>,
    /// Ordered live network-scope audit events keyed by `network_id`.
    #[serde(default)]
    pub network_events: BTreeMap<String, Vec<StrictAuditEventInput>>,
}

impl fmt::Debug for VerifyAnchorAgainstChainsInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("VerifyAnchorAgainstChainsInput([REDACTED])")
    }
}

#[derive(Serialize)]
struct AnchorAgainstChainsOutput {
    ok: bool,
    auth_status: AnchorAuthStatus,
    scopes_checked: usize,
    findings: Vec<AnchorChainFinding>,
}

fn offline_anchor_error_to_eval(err: AnchorError) -> EvalError {
    match err {
        AnchorError::InvalidJson(_) => EvalError::new("invalid_json", "invalid audit anchor JSON"),
        AnchorError::UnsupportedVersion(_) => {
            EvalError::new("unsupported_version", "unsupported audit anchor version")
        }
        AnchorError::V1HasPlatform => EvalError::new(
            "v1_has_platform",
            "version 1 anchors cover networks only; a platform checkpoint requires version 2",
        ),
        AnchorError::V2MissingPlatform => EvalError::new(
            "v2_missing_platform",
            "version 2 anchor is missing its platform checkpoint",
        ),
        AnchorError::InvalidPlatformCheckpoint => EvalError::new(
            "invalid_platform_checkpoint",
            "platform checkpoint must contain a positive sequence and hash, or an explicit empty scope",
        ),
        AnchorError::InvalidNetworkCheckpoint => EvalError::new(
            "invalid_network_checkpoint",
            "anchor contains an invalid network checkpoint",
        ),
        AnchorError::DuplicateNetwork(_) => EvalError::new(
            "duplicate_network",
            "anchor contains a repeated network checkpoint",
        ),
        AnchorError::V2MissingDbId => EvalError::new(
            "v2_missing_db_id",
            "nonempty version 2 checkpoints require a database identity",
        ),
        AnchorError::EmptyKey => {
            EvalError::new("empty_key", "audit anchor HMAC key must not be empty")
        }
        AnchorError::MacMismatch => EvalError::new(
            "mac_mismatch",
            "anchor MAC does not verify: the file was altered or the key differs",
        ),
    }
}

impl VerifyAnchorAgainstChainsInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let Self {
            anchor,
            key_hex,
            live_db_id,
            platform_events,
            network_events,
        } = self;

        let json_bytes = match anchor {
            Value::String(s) => s.into_bytes(),
            other => match serde_json::to_vec(&other) {
                Ok(b) => b,
                Err(_) => {
                    drop(key_hex);
                    return EvalResponse::failure(EvalError::new(
                        "invalid_json",
                        "invalid audit anchor JSON",
                    ));
                }
            },
        };

        let key_opt = match key_hex {
            Some(hex_str) => {
                let decoded = SecretBytes::from_hex(hex_str.as_str());
                drop(hex_str);
                match decoded {
                    Ok(k) => Some(k),
                    Err(e) => {
                        return EvalResponse::failure(EvalError::new("invalid_key", e.to_string()));
                    }
                }
            }
            None => None,
        };

        let verified = verify_anchor_json(
            &json_bytes,
            key_opt.as_ref().map(SecretBytes::expose_secret),
        );
        // Explicitly drop and zeroize decoded key bytes before running chain checks or returning.
        drop(key_opt);

        let (parsed, auth_status) = match verified {
            Ok(pair) => pair,
            Err(e) => return EvalResponse::failure(offline_anchor_error_to_eval(e)),
        };

        let platform: Vec<AuditEventRecord> = platform_events
            .into_iter()
            .map(AuditEventRecord::from)
            .collect();
        let owned_networks: BTreeMap<String, Vec<AuditEventRecord>> = network_events
            .into_iter()
            .map(|(k, v)| (k, v.into_iter().map(AuditEventRecord::from).collect()))
            .collect();
        let network_slices: BTreeMap<&str, &[AuditEventRecord]> = owned_networks
            .iter()
            .map(|(k, v)| (k.as_str(), v.as_slice()))
            .collect();

        match verify_anchor_against_chains(&parsed, &live_db_id, &platform, &network_slices) {
            Ok(report) => EvalResponse::success(AnchorAgainstChainsOutput {
                ok: report.ok,
                auth_status,
                scopes_checked: report.scopes_checked,
                findings: report.findings,
            }),
            Err(e) => EvalResponse::failure(offline_anchor_error_to_eval(e)),
        }
    }
}

// ---------------------------------------------------------------------------
// Shared non-echoing checkpoint/quorum/rollback error mappers
// ---------------------------------------------------------------------------

fn offline_checkpoint_error_to_eval(err: CheckpointError) -> EvalError {
    match err {
        CheckpointError::EmptySignerId => {
            EvalError::new("empty_signer_id", "checkpoint signer_id must not be empty")
        }
        CheckpointError::InvalidPublicKey => {
            EvalError::new("invalid_public_key", "invalid Ed25519 verifying key")
        }
        CheckpointError::InvalidSignatureEncoding => EvalError::new(
            "invalid_signature_encoding",
            "invalid checkpoint signature encoding",
        ),
        CheckpointError::SignerIdMismatch { .. } => EvalError::new(
            "signer_id_mismatch",
            "checkpoint signer_id does not match expected signer",
        ),
        CheckpointError::UnknownSigner(_) => {
            EvalError::new("unknown_signer", "unknown checkpoint signer")
        }
        CheckpointError::InvalidSignature => EvalError::new(
            "invalid_signature",
            "checkpoint signature verification failed",
        ),
        CheckpointError::PayloadMismatch => EvalError::new(
            "payload_mismatch",
            "signed checkpoint payload does not match quorum checkpoint payload",
        ),
        CheckpointError::DuplicateTrustedSigner(_) => EvalError::new(
            "duplicate_trusted_signer",
            "duplicate trusted checkpoint signer_id",
        ),
    }
}

fn quorum_error_to_eval(err: QuorumError) -> EvalError {
    match err {
        QuorumError::EmptySignerId => {
            EvalError::new("empty_signer_id", "quorum signer_id must not be empty")
        }
        QuorumError::InvalidThreshold { .. } => EvalError::new(
            "invalid_threshold",
            "quorum threshold must be between 1 and the number of trusted signers",
        ),
        QuorumError::DuplicateTrustedSigner(_) => EvalError::new(
            "duplicate_trusted_signer",
            "trusted quorum set contains a duplicate signer_id",
        ),
        QuorumError::DuplicateTrustedPublicKey => EvalError::new(
            "duplicate_trusted_public_key",
            "trusted quorum set contains a duplicate Ed25519 public key",
        ),
        QuorumError::DuplicateSigner(_) => EvalError::new(
            "duplicate_signer",
            "checkpoint contains a duplicate attestation from the same signer",
        ),
        QuorumError::UnknownSigner(_) => EvalError::new(
            "unknown_signer",
            "checkpoint attestation references an unknown signer",
        ),
        QuorumError::InvalidSignature { source, .. } => offline_checkpoint_error_to_eval(source),
        QuorumError::InsufficientQuorum { .. } => EvalError::new(
            "insufficient_quorum",
            "checkpoint does not meet the required signer quorum threshold",
        ),
    }
}

fn rollback_error_to_eval(err: RollbackError) -> EvalError {
    match err {
        RollbackError::InvalidPreviousSignature(e)
        | RollbackError::InvalidCandidateSignature(e) => offline_checkpoint_error_to_eval(e),
        RollbackError::NegativeSequence { field, .. } => EvalError::with_field_detail(
            "invalid_payload",
            field,
            "negative_sequence",
            "checkpoint sequence number must be non-negative",
        ),
        RollbackError::InvalidAuditHashState => EvalError::with_field_detail(
            "invalid_payload",
            "audit_hash",
            "invalid_audit_hash_state",
            "checkpoint audit_hash must be empty iff audit_seq == 0",
        ),
        RollbackError::NetworkIdMismatch { .. } => EvalError::with_field_detail(
            "network_id_mismatch",
            "network_id",
            "network_id_mismatch",
            "checkpoint network_id does not match previous checkpoint",
        ),
        RollbackError::AuditSeqRollback { .. } => EvalError::with_field_detail(
            "rollback_detected",
            "audit_seq",
            "audit_seq_rollback",
            "checkpoint audit_seq regressed below previous checkpoint",
        ),
        RollbackError::LedgerSeqRollback { .. } => EvalError::with_field_detail(
            "rollback_detected",
            "ledger_seq",
            "ledger_seq_rollback",
            "checkpoint ledger_seq regressed below previous checkpoint",
        ),
        RollbackError::BackupSeqRollback { .. } => EvalError::with_field_detail(
            "rollback_detected",
            "backup_seq",
            "backup_seq_rollback",
            "checkpoint backup_seq regressed below previous checkpoint",
        ),
        RollbackError::AuditHashEquivocation { .. } => EvalError::with_field_detail(
            "equivocation_detected",
            "audit_hash",
            "audit_hash_equivocation",
            "checkpoint audit_hash equivocation detected at identical audit_seq",
        ),
    }
}

fn checkpoint_chain_error_to_eval(err: CheckpointChainError) -> EvalError {
    match err {
        CheckpointChainError::InvalidSignature(e) => offline_checkpoint_error_to_eval(e),
        CheckpointChainError::InvalidQuorum(e) => quorum_error_to_eval(e),
        CheckpointChainError::InvalidPayload(e) => rollback_error_to_eval(e),
        CheckpointChainError::ScopeMismatch { .. } => EvalError::new(
            "scope_mismatch",
            "audit event scope does not match checkpoint scope",
        ),
        CheckpointChainError::AuditChainInvalid(_) => EvalError::new(
            "audit_chain_invalid",
            "live audit chain failed integrity verification",
        ),
        CheckpointChainError::NegativeLiveLedgerSeq(_) => EvalError::new(
            "negative_live_ledger_seq",
            "live_ledger_seq must be non-negative",
        ),
        CheckpointChainError::LedgerSeqBehind { .. } => EvalError::new(
            "ledger_seq_behind",
            "live ledger sequence is behind checkpoint ledger sequence",
        ),
        CheckpointChainError::AuditSeqMissing { .. } => EvalError::new(
            "audit_seq_missing",
            "checkpoint audit sequence is missing from live audit chain",
        ),
        CheckpointChainError::AuditHashMismatch { .. } => EvalError::new(
            "audit_hash_mismatch",
            "live audit event hash does not match checkpoint audit hash",
        ),
    }
}

fn build_quorum_verifier(
    trusted_signers: BTreeMap<String, String>,
    threshold: usize,
) -> Result<Ed25519QuorumVerifier, EvalError> {
    let mut trusted = Vec::with_capacity(trusted_signers.len());
    for (signer_id, pubkey_hex) in trusted_signers {
        if signer_id.is_empty() {
            return Err(quorum_error_to_eval(QuorumError::EmptySignerId));
        }
        let pk =
            Ed25519PublicKey::from_hex(&pubkey_hex).map_err(offline_checkpoint_error_to_eval)?;
        trusted.push((signer_id, pk));
    }
    Ed25519QuorumVerifier::new(trusted, threshold).map_err(quorum_error_to_eval)
}

// ---------------------------------------------------------------------------
// (d) verify_checkpoint_quorum (CPS-013 §6.3)
// ---------------------------------------------------------------------------

/// Wire input for `verify_checkpoint_quorum` (CPS-013 §6.3).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VerifyCheckpointQuorumInput {
    /// Multi-signer quorum checkpoint envelope.
    pub checkpoint: QuorumCheckpointInput,
    /// Required M-of-N threshold (`1 <= threshold <= trusted_signers.len()`).
    pub threshold: usize,
    /// Map of trusted `signer_id` to 64-character hex Ed25519 public key.
    #[serde(deserialize_with = "de_unique_string_map")]
    pub trusted_signers: BTreeMap<String, String>,
}

impl fmt::Debug for VerifyCheckpointQuorumInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("VerifyCheckpointQuorumInput([REDACTED])")
    }
}

#[derive(Serialize)]
struct QuorumVerifyOutput {
    valid: bool,
    threshold: usize,
    verified_signers: Vec<String>,
    payload: CheckpointPayload,
}

impl VerifyCheckpointQuorumInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let quorum = match build_quorum_verifier(self.trusted_signers, self.threshold) {
            Ok(q) => q,
            Err(e) => return EvalResponse::failure(e),
        };
        let checkpoint = QuorumCheckpoint::from(self.checkpoint);
        let verification = match quorum.verify(&checkpoint) {
            Ok(v) => v,
            Err(e) => return EvalResponse::failure(quorum_error_to_eval(e)),
        };
        if let Err(e) = validate_payload_invariants(&checkpoint.payload) {
            return EvalResponse::failure(rollback_error_to_eval(e));
        }
        EvalResponse::success(QuorumVerifyOutput {
            valid: true,
            threshold: verification.threshold,
            verified_signers: verification.verified_signers,
            payload: checkpoint.payload,
        })
    }
}

// ---------------------------------------------------------------------------
// (e) verify_checkpoint_against_audit_chain &
//     verify_quorum_checkpoint_against_audit_chain (CPS-013 §6.4(4))
// ---------------------------------------------------------------------------

/// Wire input for `verify_checkpoint_against_audit_chain` (CPS-013 §6.4(4)).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VerifyCheckpointAgainstAuditChainInput {
    /// 64-character hex-encoded Ed25519 verifying key.
    pub public_key_hex: String,
    /// Optional expected signer ID (when present, must match `checkpoint.signer_id`).
    #[serde(default)]
    pub expected_signer_id: Option<String>,
    /// Single-signer checkpoint envelope.
    pub checkpoint: StrictSignedCheckpointInput,
    /// Ordered live audit events for `checkpoint.payload.network_id`.
    pub events: Vec<StrictAuditEventInput>,
    /// Optional recorded audit head anchor (`expected_head` or alias `head`).
    #[serde(default, alias = "head")]
    pub expected_head: Option<StrictAuditHeadInput>,
    /// Live ledger sequence number (`>= 0`).
    #[serde(deserialize_with = "de_i64_flexible")]
    pub live_ledger_seq: i64,
}

impl fmt::Debug for VerifyCheckpointAgainstAuditChainInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("VerifyCheckpointAgainstAuditChainInput([REDACTED])")
    }
}

#[derive(Serialize)]
struct CheckpointChainVerifyOutput {
    valid: bool,
    events_checked: u64,
    last_seq: i64,
    last_hash: String,
    live_ledger_seq: i64,
}

impl VerifyCheckpointAgainstAuditChainInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let pk = match Ed25519PublicKey::from_hex(&self.public_key_hex) {
            Ok(pk) => pk,
            Err(e) => return EvalResponse::failure(offline_checkpoint_error_to_eval(e)),
        };
        let signed = SignedCheckpoint::from(self.checkpoint);
        let verifier = match self.expected_signer_id {
            Some(expected_id) => match Ed25519CheckpointVerifier::with_signer_id(pk, expected_id) {
                Ok(v) => v,
                Err(e) => return EvalResponse::failure(offline_checkpoint_error_to_eval(e)),
            },
            None => {
                if signed.signer_id.is_empty() {
                    return EvalResponse::failure(offline_checkpoint_error_to_eval(
                        CheckpointError::EmptySignerId,
                    ));
                }
                Ed25519CheckpointVerifier::any_signer_id(pk)
            }
        };
        let records: Vec<AuditEventRecord> = self
            .events
            .into_iter()
            .map(AuditEventRecord::from)
            .collect();
        let head_ref = self
            .expected_head
            .as_ref()
            .map(|h| (h.seq, h.hash.as_str()));

        match verify_checkpoint_against_audit_chain(
            &signed,
            &verifier,
            &records,
            head_ref,
            self.live_ledger_seq,
        ) {
            Ok(report) => EvalResponse::success(CheckpointChainVerifyOutput {
                valid: true,
                events_checked: report.events_checked,
                last_seq: report.last_seq,
                last_hash: report.last_hash,
                live_ledger_seq: self.live_ledger_seq,
            }),
            Err(e) => EvalResponse::failure(checkpoint_chain_error_to_eval(e)),
        }
    }
}

/// Wire input for `verify_quorum_checkpoint_against_audit_chain` (CPS-013 §6.4(4)).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VerifyQuorumCheckpointAgainstAuditChainInput {
    /// Multi-signer quorum checkpoint envelope.
    pub checkpoint: QuorumCheckpointInput,
    /// Required M-of-N threshold (`1 <= threshold <= trusted_signers.len()`).
    pub threshold: usize,
    /// Map of trusted `signer_id` to 64-character hex Ed25519 public key.
    #[serde(deserialize_with = "de_unique_string_map")]
    pub trusted_signers: BTreeMap<String, String>,
    /// Ordered live audit events for `checkpoint.payload.network_id`.
    pub events: Vec<StrictAuditEventInput>,
    /// Optional recorded audit head anchor (`expected_head` or alias `head`).
    #[serde(default, alias = "head")]
    pub expected_head: Option<StrictAuditHeadInput>,
    /// Live ledger sequence number (`>= 0`).
    #[serde(deserialize_with = "de_i64_flexible")]
    pub live_ledger_seq: i64,
}

impl fmt::Debug for VerifyQuorumCheckpointAgainstAuditChainInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("VerifyQuorumCheckpointAgainstAuditChainInput([REDACTED])")
    }
}

#[derive(Serialize)]
struct QuorumCheckpointChainVerifyOutput {
    valid: bool,
    events_checked: u64,
    last_seq: i64,
    last_hash: String,
    live_ledger_seq: i64,
    verified_signers: Vec<String>,
}

impl VerifyQuorumCheckpointAgainstAuditChainInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let quorum = match build_quorum_verifier(self.trusted_signers, self.threshold) {
            Ok(q) => q,
            Err(e) => return EvalResponse::failure(e),
        };
        let checkpoint = QuorumCheckpoint::from(self.checkpoint);
        let records: Vec<AuditEventRecord> = self
            .events
            .into_iter()
            .map(AuditEventRecord::from)
            .collect();
        let head_ref = self
            .expected_head
            .as_ref()
            .map(|h| (h.seq, h.hash.as_str()));

        match verify_quorum_checkpoint_against_audit_chain(
            &checkpoint,
            &quorum,
            &records,
            head_ref,
            self.live_ledger_seq,
        ) {
            Ok((verification, report)) => {
                EvalResponse::success(QuorumCheckpointChainVerifyOutput {
                    valid: true,
                    events_checked: report.events_checked,
                    last_seq: report.last_seq,
                    last_hash: report.last_hash,
                    live_ledger_seq: self.live_ledger_seq,
                    verified_signers: verification.verified_signers,
                })
            }
            Err(e) => EvalResponse::failure(checkpoint_chain_error_to_eval(e)),
        }
    }
}

// ---------------------------------------------------------------------------
// (f) verify_checkpoint_progression (CPS-013 §6.4(5))
// ---------------------------------------------------------------------------

/// Wire input for `verify_checkpoint_progression` (CPS-013 §6.4(5)).
///
/// Callers MUST authenticate both `previous` and `current` checkpoints
/// cryptographically (via `verify_checkpoint_ed25519` or
/// `verify_checkpoint_quorum`) before comparing their payloads here
/// (CPS-013 §6.4(1)).
#[derive(Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct VerifyCheckpointProgressionInput {
    /// Previously accepted checkpoint payload.
    pub previous: StrictCheckpointPayloadInput,
    /// Candidate newer checkpoint payload.
    pub current: StrictCheckpointPayloadInput,
}

impl fmt::Debug for VerifyCheckpointProgressionInput {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("VerifyCheckpointProgressionInput([REDACTED])")
    }
}

#[derive(Serialize)]
struct CheckpointProgressionOutput {
    valid: bool,
    network_id: String,
    previous_audit_seq: i64,
    current_audit_seq: i64,
    previous_ledger_seq: i64,
    current_ledger_seq: i64,
}

/// Private adapter that delegates payload-only progression checks directly to
/// [`circula_crypto::checkpoint::verify_monotonic_progression`] so all CPS-013
/// §6.4 invariants (`validate_payload_invariants`, `network_id` matching,
/// sequence monotonicity, and constant-time equivocation checks) are reused
/// unchanged without duplicating `circula-crypto` logic (D3).
struct PreAuthenticatedPayloadAdapter;

impl CheckpointVerifier for PreAuthenticatedPayloadAdapter {
    fn verify_checkpoint(&self, _checkpoint: &SignedCheckpoint) -> Result<(), CheckpointError> {
        Ok(())
    }
}

impl VerifyCheckpointProgressionInput {
    pub(super) fn evaluate(self) -> EvalResponse {
        let prev = CheckpointPayload::from(self.previous);
        let curr = CheckpointPayload::from(self.current);
        let prev_signed = SignedCheckpoint {
            payload: prev,
            signer_id: String::new(),
            signature_hex: String::new(),
        };
        let curr_signed = SignedCheckpoint {
            payload: curr,
            signer_id: String::new(),
            signature_hex: String::new(),
        };

        match verify_monotonic_progression(
            &prev_signed,
            &curr_signed,
            &PreAuthenticatedPayloadAdapter,
        ) {
            Ok(()) => EvalResponse::success(CheckpointProgressionOutput {
                valid: true,
                network_id: curr_signed.payload.network_id,
                previous_audit_seq: prev_signed.payload.audit_seq,
                current_audit_seq: curr_signed.payload.audit_seq,
                previous_ledger_seq: prev_signed.payload.ledger_seq,
                current_ledger_seq: curr_signed.payload.ledger_seq,
            }),
            Err(e) => EvalResponse::failure(rollback_error_to_eval(e)),
        }
    }
}
