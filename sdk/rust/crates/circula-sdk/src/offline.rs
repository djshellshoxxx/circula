//! Unified `#![no_std]` + `alloc` offline verification bundle composing
//! CPS-002 ledger snapshot invariants, CPS-013 audit-chain integrity, LED-6
//! settlement-audit coupling, optional off-host HMAC audit anchors, and
//! optional Ed25519 single-signer or M-of-N quorum external checkpoints.
//!
//! All verification runs strictly in memory with zero I/O, zero database
//! dependencies, zero floating-point arithmetic, and zero `unsafe` code.

use alloc::collections::{BTreeMap, BTreeSet};
use alloc::format;
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use core::fmt;

use circula_core::snapshot::{
    verify_snapshot, CreditProblem, LedgerSnapshot, SnapshotFinding, SnapshotReport,
};
use circula_core::state::TxKind;
use circula_crypto::anchor::{
    verify_anchor, verify_anchor_against_chains, AnchorAuthStatus, AnchorChainFinding,
    AnchorChainReport, AnchorError, AuditAnchor,
};
use circula_crypto::audit::{
    verify_audit_chain_with_options, AuditChainReport, AuditEventRecord, AuditFinding,
    AuditVerifyOptions,
};
use circula_crypto::checkpoint::{
    verify_checkpoint_against_audit_chain, verify_quorum_checkpoint_against_audit_chain,
    CheckpointChainError, CheckpointError, Ed25519CheckpointVerifier, Ed25519PublicKey,
    Ed25519QuorumVerifier, QuorumCheckpoint, SignedCheckpoint,
};

/// Highest cryptographic integrity guarantee established by
/// [`verify_offline_bundle`].
///
/// Variants are ordered strictly from weakest ([`Self::Failed`]) to strongest
/// ([`Self::QuorumAttested`]).
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub enum GuaranteeLevel {
    /// One or more verification checks failed; the bundle MUST NOT be trusted.
    Failed,
    /// Snapshot invariants and audit chain are internally self-consistent,
    /// without an authenticated external anchor or signed checkpoint.
    SelfConsistentOnly,
    /// Self-consistent and cross-checked against an HMAC-SHA256-authenticated
    /// off-host audit anchor ([`AnchorAuthStatus::Verified`]).
    HmacAnchored,
    /// Self-consistent and cross-checked against a single-signer Ed25519
    /// external checkpoint (`circula.checkpoint.v1`).
    ExternallyCheckpointed,
    /// Self-consistent and cross-checked against an M-of-N Ed25519 threshold
    /// quorum checkpoint (`circula.checkpoint.v1`).
    QuorumAttested,
}

impl GuaranteeLevel {
    /// Returns the canonical wire string aligned with `verification-result.schema.json`.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Failed => "failed",
            Self::SelfConsistentOnly => "self_consistent_only",
            Self::HmacAnchored => "hmac_anchored",
            Self::ExternallyCheckpointed => "externally_checkpointed",
            Self::QuorumAttested => "quorum_attested",
        }
    }
}

impl fmt::Display for GuaranteeLevel {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Specific integrity or input finding reported by [`verify_offline_bundle`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum BundleFinding<'a> {
    /// Structural snapshot error returned by [`circula_core::snapshot::verify_snapshot`]
    /// or an invalid negative `entry.ledger_seq`.
    SnapshotInputError(String),
    /// Failed CPS-002 §9.1 ledger invariant check (checks 1 through 5).
    SnapshotInvariant(SnapshotFinding<'a>),
    /// An audit event in `audit_events` did not match `snapshot.network_id`.
    AuditScopeMismatch {
        /// Expected network scope from `snapshot.network_id`.
        expected_network_id: String,
        /// Actual `network_id` carried by the event.
        actual_network_id: String,
        /// Sequence number of the misplaced event.
        seq: i64,
    },
    /// Failed CPS-013 audit hash chain or `audit_heads` check.
    AuditChain(AuditFinding),
    /// LED-6 violation: a posted transaction lacks its matching settlement audit
    /// event (`target_type == "transaction"`, `target_id == tx_id`, and the
    /// expected Go `AuditEvent.Action`).
    MissingSettlementAudit {
        /// Identifier of the posted transaction missing its audit event.
        tx_id: String,
        /// Expected Go `AuditEvent.Action` verb (`"transaction.completed"`,
        /// `"transaction.reversed"`, `"adjustment.posted"`, or `"grant.posted"`).
        expected_event_type: &'static str,
    },
    /// Off-host audit anchor failed validation, HMAC verification, or required
    /// MAC authentication policy.
    AnchorAuthFailed(String),
    /// Off-host audit anchor disagreed with the live audit chains or `db_id`.
    AnchorChain(AnchorChainFinding),
    /// External single-signer or M-of-N quorum checkpoint failed cryptographic
    /// verification or live-chain cross-checking (CPS-013 §6.4(4)).
    CheckpointFailed(CheckpointChainError),
}

fn fmt_credit_problem(f: &mut fmt::Formatter<'_>, problem: &CreditProblem<'_>) -> fmt::Result {
    match problem {
        CreditProblem::EvidenceOnNonDebit => f.write_str("credit evidence attached to non-debit"),
        CreditProblem::MissingWitness => f.write_str("debit missing credit witness"),
        CreditProblem::MissingPolicy { version } => {
            write!(f, "missing policy version {version}")
        }
        CreditProblem::InvalidPolicyVersion { version } => {
            write!(f, "invalid policy version {version}")
        }
        CreditProblem::EvidenceMismatch => f.write_str("credit evidence does not match entry"),
        CreditProblem::LimitMismatch {
            recorded,
            recomputed,
        } => write!(
            f,
            "effective limit mismatch (recorded {recorded}, recomputed {recomputed})"
        ),
        CreditProblem::PriorBalanceMismatch {
            recorded,
            reconstructed,
        } => write!(
            f,
            "prior balance mismatch (recorded {recorded}, reconstructed {reconstructed})"
        ),
        CreditProblem::OverLimit {
            account_id,
            balance,
            limit,
        } => write!(
            f,
            "account {account_id} over credit limit (balance {balance}, limit {limit})"
        ),
    }
}

fn fmt_snapshot_finding(f: &mut fmt::Formatter<'_>, finding: &SnapshotFinding<'_>) -> fmt::Result {
    match finding {
        SnapshotFinding::BalanceMismatch {
            account_id,
            cached,
            summed,
        } => write!(
            f,
            "snapshot balance mismatch for account {account_id}: cached {cached}, summed {summed}"
        ),
        SnapshotFinding::PostedEntriesInvalid { tx_id, count, sum } => write!(
            f,
            "snapshot posted transaction {tx_id} has invalid entries (count={count}, sum={sum})"
        ),
        SnapshotFinding::UnpostedHasEntries { tx_id, count } => write!(
            f,
            "snapshot unposted transaction {tx_id} unexpectedly has {count} entries"
        ),
        SnapshotFinding::NetworkNotZeroSum { balances, entries } => write!(
            f,
            "snapshot network is not zero-sum (balances={balances}, entries={entries})"
        ),
        SnapshotFinding::ReversalMismatch {
            tx_id,
            recorded,
            summed,
        } => write!(
            f,
            "snapshot reversal mismatch for transaction {tx_id}: recorded {recorded}, summed {summed}"
        ),
        SnapshotFinding::Credit { entry_id, problem } => {
            write!(f, "snapshot credit check failed for entry {entry_id}: ")?;
            fmt_credit_problem(f, problem)
        }
    }
}

impl fmt::Display for BundleFinding<'_> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::SnapshotInputError(msg) => write!(f, "snapshot input error: {msg}"),
            Self::SnapshotInvariant(finding) => fmt_snapshot_finding(f, finding),
            Self::AuditScopeMismatch {
                expected_network_id,
                actual_network_id,
                seq,
            } => write!(
                f,
                "audit event {seq} scope {actual_network_id:?} does not match snapshot network {expected_network_id:?}"
            ),
            Self::AuditChain(finding) => write!(f, "audit chain: {finding}"),
            Self::MissingSettlementAudit {
                tx_id,
                expected_event_type,
            } => write!(
                f,
                "LED-6 missing {expected_event_type} audit event for posted transaction {tx_id}"
            ),
            Self::AnchorAuthFailed(msg) => write!(f, "anchor authentication failed: {msg}"),
            Self::AnchorChain(finding) => write!(f, "anchor chain: {finding}"),
            Self::CheckpointFailed(err) => write!(f, "checkpoint verification failed: {err}"),
        }
    }
}

/// Off-host audit-chain anchor (CPS-013 §4.1) bound to an offline bundle.
///
/// Production verification SHOULD set [`Self::require_authenticated_mac`] to
/// `true` and supply the out-of-band HMAC-SHA256 key in [`Self::mac_key`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct AnchorBinding<'a> {
    /// Off-host audit anchor (`v1` or `v2`).
    pub anchor: &'a AuditAnchor,
    /// Optional out-of-band HMAC-SHA256 key for authenticating [`Self::anchor`].
    pub mac_key: Option<&'a [u8]>,
    /// Live database identity computed across all audit scopes.
    pub live_db_id: &'a str,
    /// Live platform-scope audit events (`network_id == ""`).
    pub platform_events: &'a [AuditEventRecord],
    /// When `true` (recommended for production), fail closed unless
    /// [`circula_crypto::anchor::verify_anchor`] returns
    /// [`AnchorAuthStatus::Verified`].
    ///
    /// When `false`, unauthenticated anchors still run chain cross-checks,
    /// record an explicit residual risk, and NEVER promote [`GuaranteeLevel`]
    /// to [`GuaranteeLevel::HmacAnchored`].
    pub require_authenticated_mac: bool,
}

/// Externally signed checkpoint (`circula.checkpoint.v1`) bound to an offline bundle.
#[derive(Debug, Clone, Copy)]
pub enum CheckpointBinding<'a> {
    /// Single-signer Ed25519 checkpoint verified against a pinned public key.
    Single {
        /// Signed checkpoint envelope.
        checkpoint: &'a SignedCheckpoint,
        /// Pinned canonical Ed25519 public key of the external witness.
        verifier: &'a Ed25519PublicKey,
    },
    /// M-of-N threshold quorum checkpoint verified against a validated quorum set.
    Quorum {
        /// Multi-signer quorum checkpoint envelope.
        checkpoint: &'a QuorumCheckpoint,
        /// Validated M-of-N Ed25519 quorum verifier.
        verifier: &'a Ed25519QuorumVerifier,
    },
}

/// Complete caller-supplied inputs for [`verify_offline_bundle`].
#[derive(Debug, Clone, Copy)]
pub struct OfflineBundleInput<'a> {
    /// Consistent read snapshot of one network's ledger rows (CPS-002 §9.1).
    pub snapshot: &'a LedgerSnapshot<'a>,
    /// Ordered audit events for `snapshot.network_id` (CPS-013).
    pub audit_events: &'a [AuditEventRecord],
    /// Recorded `audit_heads` `(seq, hash)` for `snapshot.network_id`, if present.
    pub expected_audit_head: Option<(i64, &'a str)>,
    /// Audit verification options (default fails closed on missing `audit_heads`).
    pub audit_options: AuditVerifyOptions,
    /// When `true`, enforces LED-6 settlement audit coupling for every posted
    /// transaction in `snapshot.transactions`.
    pub verify_led6_settlement_audit: bool,
    /// Optional off-host audit-chain anchor (CPS-013 §4.1).
    pub anchor: Option<AnchorBinding<'a>>,
    /// Optional externally signed checkpoint or M-of-N quorum checkpoint (CPS-013 §6.4).
    pub checkpoint: Option<CheckpointBinding<'a>>,
}

/// Structured verification verdict returned by [`verify_offline_bundle`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OfflineBundleReport<'a> {
    /// `true` iff every executed check produced zero findings.
    pub ok: bool,
    /// Highest integrity guarantee established across the verified artifacts.
    pub guarantee_level: GuaranteeLevel,
    /// Observed network ledger sequence (`0` when `snapshot.entries` is empty,
    /// otherwise the maximum `entry.ledger_seq`).
    pub observed_ledger_seq: i64,
    /// Deterministic ordered list of check identifiers executed.
    pub checks_executed: Vec<&'static str>,
    /// Explicit trust assumptions underlying the executed checks.
    pub trust_assumptions: Vec<&'static str>,
    /// Explicit residual risks remaining for the verified configuration.
    pub residual_risks: Vec<&'static str>,
    /// Underlying CPS-002 snapshot report, or `None` if snapshot input validation failed.
    pub snapshot_report: Option<SnapshotReport<'a>>,
    /// Underlying CPS-013 audit chain verification report.
    pub audit_report: AuditChainReport,
    /// Authentication outcome of [`AnchorBinding::anchor`], if an anchor was
    /// provided and passed structural validation without auth errors.
    pub anchor_auth: Option<AnchorAuthStatus>,
    /// Cross-artifact anchor-vs-chain report, if an anchor was provided and
    /// structurally valid.
    pub anchor_chain_report: Option<AnchorChainReport>,
    /// All integrity and input findings collected across every executed check.
    pub findings: Vec<BundleFinding<'a>>,
}

/// Returns the canonical Go `AuditEvent.Action` verb required for a posted
/// transaction of kind `kind` under LED-6.
///
/// Matches Go `internal/domain/audit.go` and
/// `internal/service/{transactions,reversal,dispute_reversal_audit,adjustments,dualcontrol,departure}.go`:
/// - [`TxKind::Trade`] -> `"transaction.completed"` (`ActTxCompleted`)
/// - [`TxKind::Reversal`] -> `"transaction.reversed"` (`ActTxReversed`)
/// - [`TxKind::Adjustment`] -> `"adjustment.posted"` (`ActAdjustment`)
/// - [`TxKind::Grant`] -> `"grant.posted"` (`ActGrant`)
pub const fn expected_settlement_audit_action(kind: TxKind) -> &'static str {
    match kind {
        TxKind::Trade => "transaction.completed",
        TxKind::Reversal => "transaction.reversed",
        TxKind::Adjustment => "adjustment.posted",
        TxKind::Grant => "grant.posted",
    }
}

/// Runs unified offline verification across a network ledger snapshot, its
/// hash-chained audit log, optional LED-6 settlement audit coupling, an
/// optional off-host HMAC audit anchor, and an optional Ed25519 single-signer
/// or M-of-N quorum checkpoint.
///
/// Every check executes without short-circuiting so the returned
/// [`OfflineBundleReport`] surfaces all findings across all supplied artifacts.
/// Any finding sets `report.ok = false` and
/// `report.guarantee_level = GuaranteeLevel::Failed`.
pub fn verify_offline_bundle<'a>(input: &OfflineBundleInput<'a>) -> OfflineBundleReport<'a> {
    let mut checks_executed = Vec::new();
    let mut trust_assumptions = Vec::new();
    let mut residual_risks = Vec::new();
    let mut findings = Vec::new();

    // Step 1: CPS-002 §9.1 ledger snapshot invariants (reusing verify_snapshot unchanged).
    checks_executed.push("cps002.snapshot_invariants");
    trust_assumptions.push(
        "caller supplied all rows of the network from a single consistent read snapshot (DEC-031)",
    );

    let snapshot_report = match verify_snapshot(input.snapshot) {
        Ok(rep) => {
            for finding in &rep.findings {
                findings.push(BundleFinding::SnapshotInvariant(*finding));
            }
            if rep.coverage.legacy_unverified_debits > 0 {
                residual_risks.push(
                    "snapshot contains legacy_unverified debits lacking historical credit-limit witnesses",
                );
            }
            Some(rep)
        }
        Err(err) => {
            findings.push(BundleFinding::SnapshotInputError(err.to_string()));
            None
        }
    };

    let mut observed_ledger_seq = 0_i64;
    let mut has_entries = false;
    let mut negative_entries: Vec<(&str, i64)> = Vec::new();
    for entry in input.snapshot.entries {
        if entry.ledger_seq < 0 {
            negative_entries.push((entry.id, entry.ledger_seq));
        }
        if !has_entries || entry.ledger_seq > observed_ledger_seq {
            observed_ledger_seq = entry.ledger_seq;
            has_entries = true;
        }
    }
    negative_entries.sort_unstable();
    for (entry_id, seq) in negative_entries {
        findings.push(BundleFinding::SnapshotInputError(format!(
            "entry {entry_id} has negative ledger_seq {seq}"
        )));
    }

    // Step 2: Audit scope homogeneity and CPS-013 hash-chain + head integrity.
    checks_executed.push("cps013.audit_chain");
    trust_assumptions.push(
        "audit_events were exported in ascending sequence order for the target network scope",
    );

    for ev in input.audit_events {
        if ev.network_id != input.snapshot.network_id {
            findings.push(BundleFinding::AuditScopeMismatch {
                expected_network_id: input.snapshot.network_id.to_string(),
                actual_network_id: ev.network_id.clone(),
                seq: ev.seq,
            });
        }
    }

    let audit_report = verify_audit_chain_with_options(
        input.audit_events,
        input.expected_audit_head,
        input.audit_options,
    );
    for finding in &audit_report.findings {
        findings.push(BundleFinding::AuditChain(finding.clone()));
    }
    if input.audit_options.legacy_audit_without_head {
        residual_risks
            .push("SA-13 legacy_audit_without_head enabled: audit_heads truncation check skipped");
    }

    // Step 3: Optional LED-6 settlement audit coupling (matching Go AuditEvent target linkage).
    if input.verify_led6_settlement_audit {
        checks_executed.push("cps002.led6_settlement_audit");
        trust_assumptions.push(
            "LED-6 audit coupling assumes audit_events covers the full history of all posted transactions in the snapshot",
        );

        let mut observed_settlements: BTreeSet<(&str, &str)> = BTreeSet::new();
        for ev in input.audit_events {
            if ev.network_id == input.snapshot.network_id && ev.target_type == "transaction" {
                observed_settlements.insert((ev.action.as_str(), ev.target_id.as_str()));
            }
        }

        let mut expected_settlements: BTreeSet<(&str, &'static str)> = BTreeSet::new();
        for tx in input.snapshot.transactions {
            if tx.network_id == input.snapshot.network_id && tx.status.is_posted() {
                expected_settlements.insert((tx.id, expected_settlement_audit_action(tx.kind)));
            }
        }

        for (tx_id, expected_event_type) in expected_settlements {
            if !observed_settlements.contains(&(expected_event_type, tx_id)) {
                findings.push(BundleFinding::MissingSettlementAudit {
                    tx_id: tx_id.to_string(),
                    expected_event_type,
                });
            }
        }
    } else {
        residual_risks.push(
            "LED-6 settlement audit coupling check disabled: posted transactions were not cross-checked against audit_events",
        );
    }

    // Step 4: Optional off-host audit anchor authentication (D2) and chain cross-check.
    let mut anchor_auth = None;
    let mut anchor_chain_report = None;
    let mut anchor_verified = false;

    if let Some(ab) = &input.anchor {
        checks_executed.push("cps013.anchor_mac");
        let mut structural_anchor_err = false;
        match verify_anchor(ab.anchor, ab.mac_key) {
            Ok(status) => {
                anchor_auth = Some(status);
                match status {
                    AnchorAuthStatus::Verified => {
                        trust_assumptions.push(
                            "audit anchor HMAC key was provisioned and retained out-of-band from the untrusted database",
                        );
                    }
                    AnchorAuthStatus::Unauthenticated => {
                        trust_assumptions.push(
                            "audit anchor file integrity was not authenticated by HMAC-SHA256",
                        );
                        if ab.require_authenticated_mac {
                            findings.push(BundleFinding::AnchorAuthFailed(
                                "audit anchor is unauthenticated (no MAC and no key supplied) while require_authenticated_mac is true"
                                    .to_string(),
                            ));
                        } else {
                            residual_risks.push(
                                "audit anchor is unauthenticated (no MAC/key); guarantee not promoted to hmac_anchored",
                            );
                        }
                    }
                    AnchorAuthStatus::MissingMac => {
                        trust_assumptions.push(
                            "audit anchor file integrity was not authenticated by HMAC-SHA256",
                        );
                        if ab.require_authenticated_mac {
                            findings.push(BundleFinding::AnchorAuthFailed(
                                "audit anchor is missing its required HMAC-SHA256 tag (MissingMac)"
                                    .to_string(),
                            ));
                        } else {
                            residual_risks.push(
                                "audit anchor is missing its HMAC tag (MissingMac); guarantee not promoted to hmac_anchored",
                            );
                        }
                    }
                    AnchorAuthStatus::KeyMissingForMac => {
                        trust_assumptions.push(
                            "audit anchor file integrity was not authenticated by HMAC-SHA256",
                        );
                        if ab.require_authenticated_mac {
                            findings.push(BundleFinding::AnchorAuthFailed(
                                "audit anchor carries a MAC but no verification key was supplied (KeyMissingForMac)"
                                    .to_string(),
                            ));
                        } else {
                            residual_risks.push(
                                "audit anchor carries an unverified MAC because no key was supplied (KeyMissingForMac); guarantee not promoted to hmac_anchored",
                            );
                        }
                    }
                }
            }
            Err(err) => {
                structural_anchor_err =
                    !matches!(err, AnchorError::EmptyKey | AnchorError::MacMismatch);
                findings.push(BundleFinding::AnchorAuthFailed(err.to_string()));
            }
        }

        checks_executed.push("cps013.anchor_chain");
        let mut networks: BTreeMap<&str, &[AuditEventRecord]> = BTreeMap::new();
        networks.insert(input.snapshot.network_id, input.audit_events);
        match verify_anchor_against_chains(ab.anchor, ab.live_db_id, ab.platform_events, &networks)
        {
            Ok(rep) => {
                for finding in &rep.findings {
                    findings.push(BundleFinding::AnchorChain(finding.clone()));
                }
                anchor_verified = rep.ok;
                anchor_chain_report = Some(rep);
            }
            Err(err) => {
                if !structural_anchor_err {
                    findings.push(BundleFinding::AnchorAuthFailed(err.to_string()));
                }
            }
        }
    }

    // Step 5: Optional single-signer or M-of-N quorum external checkpoint (reusing D3 verifiers).
    let mut single_checkpoint_verified = false;
    let mut quorum_checkpoint_verified = false;

    if let Some(cb) = &input.checkpoint {
        match cb {
            CheckpointBinding::Single {
                checkpoint,
                verifier,
            } => {
                checks_executed.push("cps013.checkpoint_single");
                trust_assumptions.push(
                    "external checkpoint Ed25519 public key was pinned out-of-band and its signing key remained uncompromised",
                );
                residual_risks.push(
                    "single-signer checkpoint relies on one witness key without M-of-N quorum fault tolerance",
                );

                if checkpoint.signer_id.is_empty() {
                    findings.push(BundleFinding::CheckpointFailed(
                        CheckpointChainError::InvalidSignature(CheckpointError::EmptySignerId),
                    ));
                } else {
                    let cp_verifier = Ed25519CheckpointVerifier::any_signer_id(**verifier);
                    match verify_checkpoint_against_audit_chain(
                        checkpoint,
                        &cp_verifier,
                        input.audit_events,
                        input.expected_audit_head,
                        observed_ledger_seq,
                    ) {
                        Ok(_) => {
                            if checkpoint.payload.network_id != input.snapshot.network_id {
                                findings.push(BundleFinding::CheckpointFailed(
                                    CheckpointChainError::ScopeMismatch {
                                        expected: input.snapshot.network_id.to_string(),
                                        actual: checkpoint.payload.network_id.clone(),
                                        seq: 0,
                                    },
                                ));
                            } else {
                                single_checkpoint_verified = true;
                            }
                        }
                        Err(err) => {
                            findings.push(BundleFinding::CheckpointFailed(err));
                        }
                    }
                }
            }
            CheckpointBinding::Quorum {
                checkpoint,
                verifier,
            } => {
                checks_executed.push("cps013.checkpoint_quorum");
                trust_assumptions.push(
                    "at least threshold M of the configured Ed25519 quorum witnesses remained honest and their public keys were pinned out-of-band",
                );

                match verify_quorum_checkpoint_against_audit_chain(
                    checkpoint,
                    verifier,
                    input.audit_events,
                    input.expected_audit_head,
                    observed_ledger_seq,
                ) {
                    Ok(_) => {
                        if checkpoint.payload.network_id != input.snapshot.network_id {
                            findings.push(BundleFinding::CheckpointFailed(
                                CheckpointChainError::ScopeMismatch {
                                    expected: input.snapshot.network_id.to_string(),
                                    actual: checkpoint.payload.network_id.clone(),
                                    seq: 0,
                                },
                            ));
                        } else {
                            quorum_checkpoint_verified = true;
                        }
                    }
                    Err(err) => {
                        findings.push(BundleFinding::CheckpointFailed(err));
                    }
                }
            }
        }
    }

    // Step 6: Residual-risk summary and strict GuaranteeLevel verdict (D2 enforced).
    if input.anchor.is_none() && input.checkpoint.is_none() {
        residual_risks.push(
            "no external anchor or signed checkpoint supplied: full-database rewrite or rollback cannot be detected",
        );
    } else if input.anchor.is_some()
        && anchor_auth == Some(AnchorAuthStatus::Verified)
        && input.checkpoint.is_none()
    {
        residual_risks.push(
            "HMAC anchor uses a symmetric shared key without asymmetric external witness attestation",
        );
    }

    let ok = findings.is_empty();
    let guarantee_level = if !ok {
        GuaranteeLevel::Failed
    } else if quorum_checkpoint_verified {
        GuaranteeLevel::QuorumAttested
    } else if single_checkpoint_verified {
        GuaranteeLevel::ExternallyCheckpointed
    } else if anchor_verified && anchor_auth == Some(AnchorAuthStatus::Verified) {
        GuaranteeLevel::HmacAnchored
    } else {
        GuaranteeLevel::SelfConsistentOnly
    };

    OfflineBundleReport {
        ok,
        guarantee_level,
        observed_ledger_seq,
        checks_executed,
        trust_assumptions,
        residual_risks,
        snapshot_report,
        audit_report,
        anchor_auth,
        anchor_chain_report,
        findings,
    }
}
