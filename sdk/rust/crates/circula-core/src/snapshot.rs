//! CPS-002 §9.1 offline ledger verification over caller-supplied rows.
//!
//! [`verify_snapshot`] runs checks 1 to 5 of the six `CheckLedger` checks on the rows of
//! one network. It does no I/O: the caller reads every row of the network from a single
//! consistent snapshot (DEC-031, DEC-032) and maps it to the structs below.
//!
//! A clean report is not a full `CheckLedger` verdict:
//! - Check 6 (audit chain and head, CPS-013) lives in `circula-crypto`.
//! - The checkpoint cross-check (CPS-013 §6.4(4)) is not performed.
//! - Properties that §9.1 does not list are not tested: posting legs against the
//!   transaction's payer, payee and amount, ledger sequence continuity, the `±2^62`
//!   balance bound, and reversal status, parties or cap.

use alloc::collections::BTreeMap;
use alloc::vec::Vec;
use core::fmt;

use crate::capacity::effective_limit;
use crate::money::MAX_POLICY_AMOUNT;
use crate::state::{TxKind, TxStatus};

/// Every row of one network, read from a single consistent snapshot.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct LedgerSnapshot<'a> {
    /// Network under verification.
    pub network_id: &'a str,
    /// Versioned network policies (`network_policies`).
    pub policies: &'a [PolicyRow<'a>],
    /// All accounts, including the system account.
    pub accounts: &'a [AccountRow<'a>],
    /// All transactions in every status.
    pub transactions: &'a [TransactionRow<'a>],
    /// All ledger entries, in any order.
    pub entries: &'a [EntryRow<'a>],
    /// All credit witnesses and legacy markers (`posting_credit_checks`).
    pub credit_checks: &'a [CreditCheckRow<'a>],
}

/// One append-only policy version (CPS-002 §3.3).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PolicyRow<'a> {
    /// Owning network.
    pub network_id: &'a str,
    /// Policy version.
    pub version: i64,
    /// Default credit limit in this version.
    pub default_credit_limit: i64,
}

/// One account (CPS-002 §3.1).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct AccountRow<'a> {
    /// Owning network.
    pub network_id: &'a str,
    /// Account identifier.
    pub id: &'a str,
    /// Whether this is the network's system account.
    pub is_system: bool,
    /// Cached balance in minor units.
    pub balance: i64,
}

/// One transaction (CPS-002 §3.2).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct TransactionRow<'a> {
    /// Owning network.
    pub network_id: &'a str,
    /// Transaction identifier.
    pub id: &'a str,
    /// Transaction kind.
    pub kind: TxKind,
    /// Persisted status.
    pub status: TxStatus,
    /// Amount in minor units.
    pub amount: i64,
    /// Recorded cumulative reversals.
    pub reversed_total: i64,
    /// Transaction being reversed. Required for [`TxKind::Reversal`].
    pub original_tx_id: Option<&'a str>,
}

/// One ledger entry (CPS-002 §6.2).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct EntryRow<'a> {
    /// Owning network.
    pub network_id: &'a str,
    /// Entry identifier.
    pub id: &'a str,
    /// Owning transaction.
    pub tx_id: &'a str,
    /// Account being debited or credited.
    pub account_id: &'a str,
    /// Signed amount in minor units.
    pub amount: i64,
    /// Per-network ledger sequence.
    pub ledger_seq: i64,
    /// Posting time in Unix milliseconds.
    pub posted_at: i64,
}

/// One `posting_credit_checks` row (CPS-002 §6.2 step 6, §9.1(5)).
///
/// A stored row that fits neither [`CreditEvidence`] shape, such as a legacy marker with
/// recorded inputs or an override expiry without an override, is corrupt. The caller must
/// refuse it rather than coerce it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CreditCheckRow<'a> {
    /// Entry the evidence belongs to.
    pub entry_id: &'a str,
    /// Network recorded on the evidence.
    pub network_id: &'a str,
    /// Recorded decision inputs, or the legacy marker.
    pub evidence: CreditEvidence,
}

/// Evidence kept for a debit.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CreditEvidence {
    /// `legacy_unverified = 1`: the debit predates witnesses and has no recorded inputs.
    LegacyUnverified,
    /// Inputs observed when the debit was posted.
    Witness(CreditWitness),
}

/// Immutable inputs of one credit-limit decision (CPS-002 §6.2 step 6).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CreditWitness {
    /// Decision time in Unix milliseconds.
    pub checked_at: i64,
    /// Policy version in force.
    pub policy_version: i64,
    /// Payer balance just before the debit.
    pub balance_before: i64,
    /// Whether the payer was the system account.
    pub is_system: bool,
    /// Per-account override in force or expired at the time.
    pub limit_override: Option<LimitOverride>,
    /// Limit that was applied.
    pub effective_limit: i64,
}

/// Per-account credit limit override.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct LimitOverride {
    /// Override magnitude in minor units.
    pub limit: i64,
    /// Exclusive expiry in Unix milliseconds. `None` never expires.
    pub until: Option<i64>,
}

/// Table a rejected row came from.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SnapshotTable {
    /// [`LedgerSnapshot::accounts`].
    Accounts,
    /// [`LedgerSnapshot::transactions`].
    Transactions,
    /// [`LedgerSnapshot::entries`].
    Entries,
    /// [`LedgerSnapshot::credit_checks`], identified by entry.
    CreditChecks,
}

/// Rows from which no verdict can be computed. This is an input contract of this function,
/// not a protocol finding: a malformed or incomplete row set must never look clean.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SnapshotError<'a> {
    /// A policy version belongs to another network or appears twice.
    InvalidPolicyRow {
        /// Offending version.
        version: i64,
    },
    /// A row belongs to another network (CPS-002 §3.1).
    ForeignNetwork {
        /// Source table.
        table: SnapshotTable,
        /// Offending row.
        id: &'a str,
    },
    /// An identifier appears twice in one table.
    DuplicateRow {
        /// Source table.
        table: SnapshotTable,
        /// Repeated identifier.
        id: &'a str,
    },
    /// A row refers to an account, transaction or entry that was not supplied.
    MissingReference {
        /// Table of the referring row.
        table: SnapshotTable,
        /// Referring row.
        id: &'a str,
    },
    /// A transaction carries the transient `accepted` status, which is never persisted (§4.1).
    TransientStatus {
        /// Offending transaction.
        tx_id: &'a str,
    },
}

impl fmt::Display for SnapshotError<'_> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidPolicyRow { version } => {
                write!(f, "policy version {version} is foreign or repeated")
            }
            Self::ForeignNetwork { table, id } => {
                write!(f, "{table:?} row {id} belongs to another network")
            }
            Self::DuplicateRow { table, id } => write!(f, "{table:?} row {id} is repeated"),
            Self::MissingReference { table, id } => {
                write!(
                    f,
                    "{table:?} row {id} refers to a row that was not supplied"
                )
            }
            Self::TransientStatus { tx_id } => {
                write!(f, "transaction {tx_id} has the transient status accepted")
            }
        }
    }
}

impl core::error::Error for SnapshotError<'_> {}

/// One failed CPS-002 §9.1 assertion.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SnapshotFinding<'a> {
    /// Check 1 (LED-3): the cached balance is not the sum of the account's entries.
    BalanceMismatch {
        /// Affected account.
        account_id: &'a str,
        /// Cached balance.
        cached: i64,
        /// Exact entry sum.
        summed: i128,
    },
    /// Check 2 (LED-1, DAT-007): a posted transaction lacks exactly two entries summing to zero.
    PostedEntriesInvalid {
        /// Affected transaction.
        tx_id: &'a str,
        /// Number of entries.
        count: usize,
        /// Exact entry sum.
        sum: i128,
    },
    /// Check 2 (LED-1, DAT-007): an unposted transaction has entries.
    UnpostedHasEntries {
        /// Affected transaction.
        tx_id: &'a str,
        /// Number of entries.
        count: usize,
    },
    /// Check 3 (LED-1, DAT-009): network totals are not both zero.
    NetworkNotZeroSum {
        /// Exact sum of cached balances.
        balances: i128,
        /// Exact sum of entries.
        entries: i128,
    },
    /// Check 4 (DOM-020): `reversed_total` is not the sum of completed reversals.
    ReversalMismatch {
        /// Original transaction.
        tx_id: &'a str,
        /// Recorded total.
        recorded: i64,
        /// Exact sum of completed reversals.
        summed: i128,
    },
    /// Check 5 (LED-5): historical credit evidence for one entry failed.
    Credit {
        /// Affected entry.
        entry_id: &'a str,
        /// What failed.
        problem: CreditProblem<'a>,
    },
}

/// Failure of CPS-002 §9.1 check 5 for one entry.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CreditProblem<'a> {
    /// A credit carries a witness or a legacy marker.
    EvidenceOnNonDebit,
    /// A debit has neither a witness nor a legacy marker.
    MissingWitness,
    /// The witness refers to a policy version that was not supplied.
    MissingPolicy {
        /// Referenced version.
        version: i64,
    },
    /// The witness refers to a policy version below 1. CPS-002 does not state this bound. It
    /// follows the Go verifier, which numbers versions from 1.
    InvalidPolicyVersion {
        /// Referenced version.
        version: i64,
    },
    /// Network, posting time or system flag differs between evidence and entry.
    EvidenceMismatch,
    /// The policy default (§3.3) or the override is outside `0..=2^50`, or the recorded limit
    /// is not the one those inputs produce. §3.1 only requires an override to be `>= 0`; the
    /// upper bound follows the Go verifier and [`crate::ledger::LedgerKernel`].
    LimitMismatch {
        /// Limit on the witness.
        recorded: i64,
        /// Limit recomputed from the policy version and override.
        recomputed: i64,
    },
    /// The recorded prior balance is not the balance reconstructed from entries.
    PriorBalanceMismatch {
        /// Balance on the witness.
        recorded: i64,
        /// Exact reconstructed balance.
        reconstructed: i128,
    },
    /// The debit left a non-system account below its limit at the time.
    OverLimit {
        /// Debited account.
        account_id: &'a str,
        /// Exact balance after the debit.
        balance: i128,
        /// Limit in force at the time.
        limit: i64,
    },
}

/// How much historical debit evidence was usable. Independent of the findings.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct CreditCoverage {
    /// Debits evaluated against their historical limit.
    pub checked_debits: u64,
    /// Witnessed system debits, which have no limit.
    pub system_debits: u64,
    /// Debits older than witnesses. Not a finding.
    pub legacy_unverified_debits: u64,
    /// Debits with missing or unusable evidence. Each also has a finding.
    pub unverifiable_debits: u64,
}

impl CreditCoverage {
    /// `true` for status `complete`, `false` for `partial`.
    pub const fn is_complete(&self) -> bool {
        self.legacy_unverified_debits == 0 && self.unverifiable_debits == 0
    }
}

/// Result of [`verify_snapshot`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SnapshotReport<'a> {
    /// Failures in check order: checks 1 to 4 by identifier, check 5 by account and then
    /// ledger order. Independent of input row order.
    pub findings: Vec<SnapshotFinding<'a>>,
    /// Historical credit-limit coverage.
    pub coverage: CreditCoverage,
}

impl SnapshotReport<'_> {
    /// Whether checks 1 to 5 found nothing. See the module docs for what this leaves out,
    /// and [`SnapshotReport::coverage`] for debits that could not be checked.
    pub fn is_clean(&self) -> bool {
        self.findings.is_empty()
    }
}

/// Runs CPS-002 §9.1 checks 1 to 5 over the rows of one network.
///
/// # Errors
///
/// [`SnapshotError`] for the first row that makes the row set ambiguous or incomplete. Tables
/// are examined in the order policies, accounts, transactions, entries, credit checks.
pub fn verify_snapshot<'a>(
    snapshot: &LedgerSnapshot<'a>,
) -> Result<SnapshotReport<'a>, SnapshotError<'a>> {
    let rows = Index::build(snapshot)?;
    let mut findings = Vec::new();

    let mut account_sums: BTreeMap<&str, i128> = BTreeMap::new();
    let mut tx_entries: BTreeMap<&str, (usize, i128)> = BTreeMap::new();
    let mut entry_total = 0_i128;
    for e in snapshot.entries {
        let amount = i128::from(e.amount);
        *account_sums.entry(e.account_id).or_default() += amount;
        let (count, sum) = tx_entries.entry(e.tx_id).or_default();
        *count += 1;
        *sum += amount;
        entry_total += amount;
    }

    let mut balance_total = 0_i128;
    for a in rows.accounts.values() {
        balance_total += i128::from(a.balance);
        let summed = account_sums.get(a.id).copied().unwrap_or_default();
        if i128::from(a.balance) != summed {
            findings.push(SnapshotFinding::BalanceMismatch {
                account_id: a.id,
                cached: a.balance,
                summed,
            });
        }
    }

    let mut reversals: BTreeMap<&str, i128> = BTreeMap::new();
    for t in rows.transactions.values() {
        let (count, sum) = tx_entries.get(t.id).copied().unwrap_or_default();
        if t.status.is_posted() {
            if count != 2 || sum != 0 {
                findings.push(SnapshotFinding::PostedEntriesInvalid {
                    tx_id: t.id,
                    count,
                    sum,
                });
            }
        } else if count != 0 {
            findings.push(SnapshotFinding::UnpostedHasEntries { tx_id: t.id, count });
        }
        if let (TxKind::Reversal, TxStatus::Completed, Some(original)) =
            (t.kind, t.status, t.original_tx_id)
        {
            *reversals.entry(original).or_default() += i128::from(t.amount);
        }
    }

    if balance_total != 0 || entry_total != 0 {
        findings.push(SnapshotFinding::NetworkNotZeroSum {
            balances: balance_total,
            entries: entry_total,
        });
    }

    for t in rows.transactions.values() {
        let summed = reversals.get(t.id).copied().unwrap_or_default();
        if t.kind != TxKind::Reversal && i128::from(t.reversed_total) != summed {
            findings.push(SnapshotFinding::ReversalMismatch {
                tx_id: t.id,
                recorded: t.reversed_total,
                summed,
            });
        }
    }

    let coverage = rows.check_credit_history(snapshot, &mut findings);
    Ok(SnapshotReport { findings, coverage })
}

/// Supplied rows by identifier, once they are known to be unambiguous and complete.
struct Index<'a> {
    policies: BTreeMap<i64, i64>,
    accounts: BTreeMap<&'a str, &'a AccountRow<'a>>,
    transactions: BTreeMap<&'a str, &'a TransactionRow<'a>>,
    credit_checks: BTreeMap<&'a str, &'a CreditCheckRow<'a>>,
}

/// Indexes `rows` by the identifier in `key`, which also reports whether the row is in scope.
fn index_rows<'a, R>(
    table: SnapshotTable,
    rows: &'a [R],
    key: impl Fn(&'a R) -> (&'a str, bool),
) -> Result<BTreeMap<&'a str, &'a R>, SnapshotError<'a>> {
    let mut index = BTreeMap::new();
    for row in rows {
        let (id, in_scope) = key(row);
        if !in_scope {
            return Err(SnapshotError::ForeignNetwork { table, id });
        }
        if index.insert(id, row).is_some() {
            return Err(SnapshotError::DuplicateRow { table, id });
        }
    }
    Ok(index)
}

impl<'a> Index<'a> {
    fn build(s: &LedgerSnapshot<'a>) -> Result<Self, SnapshotError<'a>> {
        use SnapshotTable::{Accounts, CreditChecks, Entries, Transactions};
        let net = s.network_id;
        let missing = |table, id| Err(SnapshotError::MissingReference { table, id });

        let mut policies = BTreeMap::new();
        for p in s.policies {
            let repeated = policies.insert(p.version, p.default_credit_limit).is_some();
            if p.network_id != net || repeated {
                return Err(SnapshotError::InvalidPolicyRow { version: p.version });
            }
        }

        let accounts = index_rows(Accounts, s.accounts, |a| (a.id, a.network_id == net))?;

        let transactions = index_rows(Transactions, s.transactions, |t| {
            (t.id, t.network_id == net)
        })?;
        for t in s.transactions {
            // CPS-002 §4.1: `accepted` is transient and NEVER persisted.
            if t.status == TxStatus::Accepted {
                return Err(SnapshotError::TransientStatus { tx_id: t.id });
            }
            // CPS-002 §3.2: a reversal MUST reference its original.
            let original = t.original_tx_id.and_then(|id| transactions.get(id));
            if t.kind == TxKind::Reversal && original.is_none() {
                return missing(Transactions, t.id);
            }
        }

        let entries = index_rows(Entries, s.entries, |e| (e.id, e.network_id == net))?;
        for e in s.entries {
            if !accounts.contains_key(e.account_id) || !transactions.contains_key(e.tx_id) {
                return missing(Entries, e.id);
            }
        }

        // A foreign network on credit evidence is a §9.1(5) finding, not an input error.
        let credit_checks = index_rows(CreditChecks, s.credit_checks, |c| (c.entry_id, true))?;
        for c in s.credit_checks {
            if !entries.contains_key(c.entry_id) {
                return missing(CreditChecks, c.entry_id);
            }
        }

        Ok(Self {
            policies,
            accounts,
            transactions,
            credit_checks,
        })
    }

    /// Check 5: replays each account's entries in ledger order against the evidence.
    fn check_credit_history(
        &self,
        s: &LedgerSnapshot<'a>,
        findings: &mut Vec<SnapshotFinding<'a>>,
    ) -> CreditCoverage {
        let mut history: Vec<&EntryRow<'a>> = s.entries.iter().collect();
        history.sort_unstable_by_key(|e| (e.account_id, e.ledger_seq, e.id));

        let mut coverage = CreditCoverage::default();
        let mut account_id = "";
        let mut next = 0_i128;
        for e in history {
            if e.account_id != account_id {
                account_id = e.account_id;
                next = 0;
            }
            let before = next;
            next += i128::from(e.amount);
            let mut report = |problem| {
                findings.push(SnapshotFinding::Credit {
                    entry_id: e.id,
                    problem,
                });
            };

            let check = self.credit_checks.get(e.id);
            if e.amount >= 0 {
                if check.is_some() {
                    report(CreditProblem::EvidenceOnNonDebit);
                }
                continue;
            }

            let is_system = self.accounts[e.account_id].is_system;
            let (witness, limit) = match self.usable_witness(e, check.copied(), is_system) {
                Ok(Some(usable)) => usable,
                Ok(None) => {
                    coverage.legacy_unverified_debits += 1;
                    continue;
                }
                Err(problem) => {
                    coverage.unverifiable_debits += 1;
                    report(problem);
                    continue;
                }
            };
            if i128::from(witness.balance_before) != before {
                report(CreditProblem::PriorBalanceMismatch {
                    recorded: witness.balance_before,
                    reconstructed: before,
                });
            }
            if is_system {
                coverage.system_debits += 1;
                continue;
            }
            coverage.checked_debits += 1;
            if next < -i128::from(limit) {
                report(CreditProblem::OverLimit {
                    account_id: e.account_id,
                    balance: next,
                    limit,
                });
            }
        }
        coverage
    }

    /// Returns the witness of a debit with its recomputed limit, or `None` for a legacy debit.
    fn usable_witness(
        &self,
        e: &EntryRow<'a>,
        check: Option<&'a CreditCheckRow<'a>>,
        is_system: bool,
    ) -> Result<Option<(&'a CreditWitness, i64)>, CreditProblem<'a>> {
        let check = check.ok_or(CreditProblem::MissingWitness)?;
        if check.network_id != e.network_id {
            return Err(CreditProblem::EvidenceMismatch);
        }
        let CreditEvidence::Witness(w) = &check.evidence else {
            return Ok(None);
        };
        let version = w.policy_version;
        if version < 1 {
            return Err(CreditProblem::InvalidPolicyVersion { version });
        }
        let default_limit = *self
            .policies
            .get(&version)
            .ok_or(CreditProblem::MissingPolicy { version })?;
        if w.checked_at != e.posted_at || w.is_system != is_system {
            return Err(CreditProblem::EvidenceMismatch);
        }

        let limit_override = w.limit_override.map(|o| o.limit);
        let until = w.limit_override.and_then(|o| o.until);
        let limit = effective_limit(default_limit, limit_override, until, w.checked_at);
        let in_range = |l: i64| (0..=MAX_POLICY_AMOUNT).contains(&l);
        if !in_range(default_limit)
            || limit_override.is_some_and(|l| !in_range(l))
            || limit != w.effective_limit
        {
            return Err(CreditProblem::LimitMismatch {
                recorded: w.effective_limit,
                recomputed: limit,
            });
        }
        Ok(Some((w, limit)))
    }
}

#[cfg(test)]
mod tests {
    use super::{SnapshotError, SnapshotTable};

    #[test]
    fn snapshot_error_implements_core_error_without_std() {
        let err = SnapshotError::DuplicateRow {
            table: SnapshotTable::Entries,
            id: "e1",
        };
        let dyn_err: &dyn core::error::Error = &err;
        assert!(dyn_err.source().is_none());
    }
}
