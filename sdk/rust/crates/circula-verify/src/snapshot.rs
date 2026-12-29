//! Offline CPS-002 §9.1 ledger snapshot verification over JSON input.

use circula_core::snapshot::{
    verify_snapshot, AccountRow, CreditCheckRow, CreditEvidence, CreditProblem, CreditWitness,
    EntryRow, LedgerSnapshot, LimitOverride, PolicyRow, SnapshotFinding, TransactionRow,
};
use circula_core::{TxKind, TxStatus};
use serde::Deserialize;
use serde_json::json;

use crate::report::VerifyReport;

const KIND_SNAPSHOT: &str = "snapshot";

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct SnapshotDto {
    network_id: String,
    policies: Vec<PolicyRowDto>,
    accounts: Vec<AccountRowDto>,
    transactions: Vec<TransactionRowDto>,
    entries: Vec<EntryRowDto>,
    credit_checks: Vec<CreditCheckRowDto>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct PolicyRowDto {
    network_id: String,
    version: i64,
    default_credit_limit: i64,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct AccountRowDto {
    network_id: String,
    id: String,
    is_system: bool,
    balance: i64,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct TransactionRowDto {
    network_id: String,
    id: String,
    kind: TxKind,
    status: TxStatus,
    amount: i64,
    reversed_total: i64,
    #[serde(default)]
    original_tx_id: Option<String>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct EntryRowDto {
    network_id: String,
    id: String,
    tx_id: String,
    account_id: String,
    amount: i64,
    ledger_seq: i64,
    posted_at: i64,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct CreditCheckRowDto {
    entry_id: String,
    network_id: String,
    #[serde(default)]
    legacy_unverified: bool,
    #[serde(default)]
    checked_at: Option<i64>,
    #[serde(default)]
    policy_version: Option<i64>,
    #[serde(default)]
    balance_before: Option<i64>,
    #[serde(default)]
    is_system: Option<bool>,
    #[serde(default)]
    limit_override: Option<i64>,
    #[serde(default)]
    limit_override_until: Option<i64>,
    #[serde(default)]
    effective_limit: Option<i64>,
}

impl CreditCheckRowDto {
    fn to_evidence(&self) -> Result<CreditEvidence, String> {
        if self.legacy_unverified {
            if self.checked_at.is_some()
                || self.policy_version.is_some()
                || self.balance_before.is_some()
                || self.is_system.is_some()
                || self.limit_override.is_some()
                || self.limit_override_until.is_some()
                || self.effective_limit.is_some()
            {
                return Err(format!(
                    "corrupt credit check row for entry '{}': legacy_unverified cannot carry witness fields",
                    self.entry_id
                ));
            }
            return Ok(CreditEvidence::LegacyUnverified);
        }

        if self.limit_override.is_none() && self.limit_override_until.is_some() {
            return Err(format!(
                "corrupt credit check row for entry '{}': limit_override_until set without limit_override",
                self.entry_id
            ));
        }

        let (
            Some(checked_at),
            Some(policy_version),
            Some(balance_before),
            Some(is_system),
            Some(effective_limit),
        ) = (
            self.checked_at,
            self.policy_version,
            self.balance_before,
            self.is_system,
            self.effective_limit,
        )
        else {
            return Err(format!(
                "corrupt credit check row for entry '{}': missing required witness fields",
                self.entry_id
            ));
        };

        let limit_override = self.limit_override.map(|limit| LimitOverride {
            limit,
            until: self.limit_override_until,
        });

        Ok(CreditEvidence::Witness(CreditWitness {
            checked_at,
            policy_version,
            balance_before,
            is_system,
            limit_override,
            effective_limit,
        }))
    }
}

fn format_credit_problem(entry_id: &str, problem: &CreditProblem<'_>) -> String {
    match problem {
        CreditProblem::EvidenceOnNonDebit => {
            format!("entry '{entry_id}': credit entry unexpectedly carries debit credit evidence")
        }
        CreditProblem::MissingWitness => {
            format!("entry '{entry_id}': debit entry is missing credit witness or legacy marker")
        }
        CreditProblem::MissingPolicy { version } => {
            format!("entry '{entry_id}': credit witness references missing policy version {version}")
        }
        CreditProblem::InvalidPolicyVersion { version } => {
            format!("entry '{entry_id}': credit witness has invalid policy version {version}")
        }
        CreditProblem::EvidenceMismatch => {
            format!("entry '{entry_id}': credit witness metadata does not match entry/account")
        }
        CreditProblem::LimitMismatch {
            recorded,
            recomputed,
        } => format!(
            "entry '{entry_id}': credit witness effective_limit {recorded} disagrees with recomputed {recomputed}"
        ),
        CreditProblem::PriorBalanceMismatch {
            recorded,
            reconstructed,
        } => format!(
            "entry '{entry_id}': credit witness balance_before {recorded} disagrees with reconstructed {reconstructed}"
        ),
        CreditProblem::OverLimit {
            account_id,
            balance,
            limit,
        } => format!(
            "entry '{entry_id}': debit left account '{account_id}' at balance {balance} below limit -{limit}"
        ),
    }
}

fn format_snapshot_finding(finding: &SnapshotFinding<'_>) -> String {
    match finding {
        SnapshotFinding::BalanceMismatch {
            account_id,
            cached,
            summed,
        } => format!(
            "account '{account_id}' cached balance {cached} does not equal entry sum {summed}"
        ),
        SnapshotFinding::PostedEntriesInvalid { tx_id, count, sum } => format!(
            "posted transaction '{tx_id}' has {count} entries summing to {sum} (expected 2 entries summing to 0)"
        ),
        SnapshotFinding::UnpostedHasEntries { tx_id, count } => {
            format!("unposted transaction '{tx_id}' unexpectedly has {count} ledger entries")
        }
        SnapshotFinding::NetworkNotZeroSum { balances, entries } => format!(
            "network totals are not zero-sum (balances={balances}, entries={entries})"
        ),
        SnapshotFinding::ReversalMismatch {
            tx_id,
            recorded,
            summed,
        } => format!(
            "transaction '{tx_id}' recorded reversed_total {recorded} disagrees with completed reversals sum {summed}"
        ),
        SnapshotFinding::Credit { entry_id, problem } => format_credit_problem(entry_id, problem),
    }
}

/// Verifies a single-network JSON ledger snapshot against CPS-002 §9.1 checks
/// 1 through 5 via [`circula_core::snapshot::verify_snapshot`].
///
/// Expected JSON object schema (`deny_unknown_fields`):
/// - `network_id`: string
/// - `policies`: array of `{ network_id, version, default_credit_limit }`
/// - `accounts`: array of `{ network_id, id, is_system, balance }`
/// - `transactions`: array of `{ network_id, id, kind, status, amount, reversed_total, original_tx_id? }`
/// - `entries`: array of `{ network_id, id, tx_id, account_id, amount, ledger_seq, posted_at }`
/// - `credit_checks`: array of `posting_credit_checks` rows (`entry_id`, `network_id`,
///   `legacy_unverified`, and either witness fields or null/omitted for legacy rows).
///
/// Audit chain verification (check 6, CPS-013) and checkpoint cross-checks are
/// verified separately.
pub fn verify_snapshot_bytes(snapshot_json: &[u8]) -> VerifyReport {
    let mut de = serde_json::Deserializer::from_slice(snapshot_json);
    let dto = match SnapshotDto::deserialize(&mut de) {
        Ok(dto) => dto,
        Err(err) => {
            return VerifyReport::fail_one(
                KIND_SNAPSHOT,
                json!({}),
                format!("invalid snapshot JSON: {err}"),
            );
        }
    };
    if let Err(err) = de.end() {
        return VerifyReport::fail_one(
            KIND_SNAPSHOT,
            json!({}),
            format!("invalid snapshot JSON: {err}"),
        );
    }

    let policies: Vec<PolicyRow<'_>> = dto
        .policies
        .iter()
        .map(|p| PolicyRow {
            network_id: &p.network_id,
            version: p.version,
            default_credit_limit: p.default_credit_limit,
        })
        .collect();
    let accounts: Vec<AccountRow<'_>> = dto
        .accounts
        .iter()
        .map(|a| AccountRow {
            network_id: &a.network_id,
            id: &a.id,
            is_system: a.is_system,
            balance: a.balance,
        })
        .collect();
    let transactions: Vec<TransactionRow<'_>> = dto
        .transactions
        .iter()
        .map(|t| TransactionRow {
            network_id: &t.network_id,
            id: &t.id,
            kind: t.kind,
            status: t.status,
            amount: t.amount,
            reversed_total: t.reversed_total,
            original_tx_id: t.original_tx_id.as_deref(),
        })
        .collect();
    let entries: Vec<EntryRow<'_>> = dto
        .entries
        .iter()
        .map(|e| EntryRow {
            network_id: &e.network_id,
            id: &e.id,
            tx_id: &e.tx_id,
            account_id: &e.account_id,
            amount: e.amount,
            ledger_seq: e.ledger_seq,
            posted_at: e.posted_at,
        })
        .collect();

    let mut credit_checks = Vec::with_capacity(dto.credit_checks.len());
    for row in &dto.credit_checks {
        let evidence = match row.to_evidence() {
            Ok(ev) => ev,
            Err(err) => {
                return VerifyReport::fail_one(
                    KIND_SNAPSHOT,
                    json!({ "network_id": dto.network_id }),
                    err,
                );
            }
        };
        credit_checks.push(CreditCheckRow {
            entry_id: &row.entry_id,
            network_id: &row.network_id,
            evidence,
        });
    }

    let snapshot = LedgerSnapshot {
        network_id: &dto.network_id,
        policies: &policies,
        accounts: &accounts,
        transactions: &transactions,
        entries: &entries,
        credit_checks: &credit_checks,
    };

    let report = match verify_snapshot(&snapshot) {
        Ok(r) => r,
        Err(err) => {
            return VerifyReport::fail_one(
                KIND_SNAPSHOT,
                json!({ "network_id": dto.network_id }),
                err.to_string(),
            );
        }
    };

    let details = json!({
        "network_id": dto.network_id,
        "policies": dto.policies.len(),
        "accounts": dto.accounts.len(),
        "transactions": dto.transactions.len(),
        "entries": dto.entries.len(),
        "credit_checks": dto.credit_checks.len(),
        "coverage": {
            "status": if report.coverage.is_complete() { "complete" } else { "partial" },
            "checked_debits": report.coverage.checked_debits,
            "system_debits": report.coverage.system_debits,
            "legacy_unverified_debits": report.coverage.legacy_unverified_debits,
            "unverifiable_debits": report.coverage.unverifiable_debits,
        },
    });

    if report.is_clean() {
        VerifyReport::pass(KIND_SNAPSHOT, details)
    } else {
        let findings = report
            .findings
            .iter()
            .map(format_snapshot_finding)
            .collect();
        VerifyReport::fail(KIND_SNAPSHOT, details, findings)
    }
}
