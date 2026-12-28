use circula_core::effective_limit;
use circula_core::snapshot::{
    verify_snapshot, AccountRow, CreditCheckRow, CreditCoverage, CreditEvidence, CreditProblem,
    CreditWitness, EntryRow, LedgerSnapshot, LimitOverride, PolicyRow, SnapshotError,
    SnapshotFinding, SnapshotReport, SnapshotTable, TransactionRow,
};
use circula_core::{TxKind, TxStatus, MAX_POLICY_AMOUNT};
use serde_json::Value;

const NET: &str = "net";

#[derive(Clone, Default)]
struct Rows<'a> {
    policies: Vec<PolicyRow<'a>>,
    accounts: Vec<AccountRow<'a>>,
    transactions: Vec<TransactionRow<'a>>,
    entries: Vec<EntryRow<'a>>,
    credit_checks: Vec<CreditCheckRow<'a>>,
}

impl<'a> Rows<'a> {
    fn verify(&'a self) -> Result<SnapshotReport<'a>, SnapshotError<'a>> {
        verify_snapshot(&LedgerSnapshot {
            network_id: NET,
            policies: &self.policies,
            accounts: &self.accounts,
            transactions: &self.transactions,
            entries: &self.entries,
            credit_checks: &self.credit_checks,
        })
    }

    fn findings(&'a self) -> Vec<SnapshotFinding<'a>> {
        self.verify().unwrap().findings
    }

    fn witness(&mut self, index: usize) -> &mut CreditWitness {
        match &mut self.credit_checks[index].evidence {
            CreditEvidence::Witness(w) => w,
            CreditEvidence::LegacyUnverified => panic!("legacy marker"),
        }
    }
}

fn policy(version: i64, default_credit_limit: i64) -> PolicyRow<'static> {
    PolicyRow {
        network_id: NET,
        version,
        default_credit_limit,
    }
}

fn account(id: &str, is_system: bool, balance: i64) -> AccountRow<'_> {
    AccountRow {
        network_id: NET,
        id,
        is_system,
        balance,
    }
}

fn tx<'a>(id: &'a str, kind: TxKind, amount: i64) -> TransactionRow<'a> {
    TransactionRow {
        network_id: NET,
        id,
        kind,
        status: TxStatus::Completed,
        amount,
        reversed_total: 0,
        original_tx_id: None,
    }
}

fn entry<'a>(
    id: &'a str,
    tx_id: &'a str,
    account_id: &'a str,
    amount: i64,
    seq: i64,
) -> EntryRow<'a> {
    EntryRow {
        network_id: NET,
        id,
        tx_id,
        account_id,
        amount,
        ledger_seq: seq,
        posted_at: seq * 1000,
    }
}

fn witness(
    entry_id: &str,
    seq: i64,
    policy_version: i64,
    balance_before: i64,
    effective_limit: i64,
) -> CreditCheckRow<'_> {
    CreditCheckRow {
        entry_id,
        network_id: NET,
        evidence: CreditEvidence::Witness(CreditWitness {
            checked_at: seq * 1000,
            policy_version,
            balance_before,
            is_system: false,
            limit_override: None,
            effective_limit,
        }),
    }
}

/// A grant of 50 from the system account, a trade of 100, then a partial reversal of 40.
fn valid() -> Rows<'static> {
    let mut rows = Rows {
        policies: vec![policy(1, 100)],
        accounts: vec![
            account("sys", true, -50),
            account("alice", false, -10),
            account("bob", false, 60),
        ],
        transactions: vec![
            tx("t1", TxKind::Grant, 50),
            TransactionRow {
                reversed_total: 40,
                ..tx("t2", TxKind::Trade, 100)
            },
            TransactionRow {
                original_tx_id: Some("t2"),
                ..tx("t3", TxKind::Reversal, 40)
            },
        ],
        entries: vec![
            entry("e1", "t1", "sys", -50, 1),
            entry("e2", "t1", "alice", 50, 1),
            entry("e3", "t2", "alice", -100, 2),
            entry("e4", "t2", "bob", 100, 2),
            entry("e5", "t3", "bob", -40, 3),
            entry("e6", "t3", "alice", 40, 3),
        ],
        credit_checks: vec![
            witness("e1", 1, 1, 0, 100),
            witness("e3", 2, 1, 50, 100),
            witness("e5", 3, 1, 100, 100),
        ],
    };
    rows.witness(0).is_system = true;
    rows
}

fn credit<'a>(entry_id: &'a str, problem: CreditProblem<'a>) -> SnapshotFinding<'a> {
    SnapshotFinding::Credit { entry_id, problem }
}

#[test]
fn accepts_consistent_rows_in_any_order() {
    let rows = valid();
    let report = rows.verify().unwrap();
    assert!(report.is_clean(), "{:?}", report.findings);
    assert_eq!(
        report.coverage,
        CreditCoverage {
            checked_debits: 2,
            system_debits: 1,
            ..CreditCoverage::default()
        }
    );
    assert!(report.coverage.is_complete());

    let mut reversed = rows.clone();
    reversed.accounts.reverse();
    reversed.transactions.reverse();
    reversed.entries.reverse();
    reversed.credit_checks.reverse();
    assert_eq!(reversed.verify().unwrap(), report);

    // Findings do not depend on row order either.
    let mut spoiled = rows.clone();
    for r in [&mut spoiled, &mut reversed] {
        for a in &mut r.accounts {
            a.balance += 1;
        }
        for c in &mut r.credit_checks {
            c.network_id = "other";
        }
    }
    assert_eq!(spoiled.findings().len(), 7);
    assert_eq!(reversed.findings(), spoiled.findings());
}

fn text<'a>(row: &'a Value, field: &str) -> &'a str {
    row[field].as_str().unwrap()
}

fn minor(row: &Value, field: &str) -> i64 {
    text(row, field).parse().unwrap()
}

fn named<T: serde::de::DeserializeOwned>(row: &Value, field: &str) -> T {
    serde_json::from_value(row[field].clone()).unwrap()
}

/// Maps a shared snapshot vector to rows. The vectors give account limits but no
/// `posting_credit_checks`, so each debit gets the witness §6.2 step 6 would have written.
fn vector_rows(snap: &Value) -> Rows<'_> {
    let list = |field: &str| snap[field].as_array().unwrap().iter();
    let default_limit = minor(snap, "default_credit_limit");
    let mut rows = Rows {
        policies: vec![policy(1, default_limit)],
        accounts: list("accounts")
            .map(|a| account(text(a, "id"), a["is_system"] == true, minor(a, "balance")))
            .collect(),
        transactions: list("transactions")
            .map(|t| TransactionRow {
                status: named(t, "status"),
                reversed_total: minor(t, "reversed_total"),
                original_tx_id: Some(text(t, "original_tx_id")).filter(|id| !id.is_empty()),
                ..tx(text(t, "id"), named(t, "kind"), minor(t, "amount"))
            })
            .collect(),
        entries: list("entries")
            .map(|e| EntryRow {
                posted_at: e["posted_at_ms"].as_i64().unwrap(),
                ..entry(
                    text(e, "id"),
                    text(e, "tx_id"),
                    text(e, "account_id"),
                    minor(e, "amount"),
                    e["ledger_seq"].as_i64().unwrap(),
                )
            })
            .collect(),
        ..Rows::default()
    };
    for e in rows.entries.iter().filter(|e| e.amount < 0) {
        let a = list("accounts")
            .find(|a| text(a, "id") == e.account_id)
            .unwrap();
        let limit_override = a["limit_override"].as_str().map(|v| LimitOverride {
            limit: v.parse().unwrap(),
            until: a["limit_override_until_ms"].as_i64(),
        });
        rows.credit_checks.push(CreditCheckRow {
            entry_id: e.id,
            network_id: NET,
            evidence: CreditEvidence::Witness(CreditWitness {
                checked_at: e.posted_at,
                policy_version: 1,
                balance_before: rows
                    .entries
                    .iter()
                    .filter(|p| p.account_id == e.account_id && p.ledger_seq < e.ledger_seq)
                    .map(|p| p.amount)
                    .sum(),
                is_system: a["is_system"] == true,
                limit_override,
                effective_limit: effective_limit(
                    default_limit,
                    limit_override.map(|o| o.limit),
                    limit_override.and_then(|o| o.until),
                    e.posted_at,
                ),
            }),
        });
    }
    rows
}

/// Renders a finding in the wording of `mutual-credit-vectors.json`, which reports the entry
/// count and the entry sum of a transaction separately.
fn vector_text(finding: &SnapshotFinding<'_>) -> Vec<String> {
    match *finding {
        SnapshotFinding::BalanceMismatch {
            account_id,
            cached,
            summed,
        } => vec![format!(
            "account {account_id} cached balance {cached} != sum of entries {summed}"
        )],
        SnapshotFinding::PostedEntriesInvalid { tx_id, count, sum } => {
            let mut out = Vec::new();
            if count != 2 {
                out.push(format!(
                    "transaction {tx_id} has {count} entries (expected 2)"
                ));
            }
            if sum != 0 {
                out.push(format!("transaction {tx_id} entry sum {sum} != 0"));
            }
            out
        }
        SnapshotFinding::NetworkNotZeroSum { balances, entries } => vec![format!(
            "network totals not zero: balances {balances}, entries {entries}"
        )],
        SnapshotFinding::ReversalMismatch {
            tx_id,
            recorded,
            summed,
        } => vec![format!(
            "transaction {tx_id} reversed_total {recorded} != sum of completed reversals {summed}"
        )],
        SnapshotFinding::Credit {
            entry_id,
            problem:
                CreditProblem::OverLimit {
                    account_id,
                    balance,
                    limit,
                },
        } => vec![format!(
            "entry {entry_id} historical credit check: debit leaves account {account_id} at \
             {balance} below its then-effective limit {limit}"
        )],
        other => panic!("no vector covers {other:?}"),
    }
}

#[test]
fn shared_ledger_snapshots() {
    let doc: Value = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/mutual-credit-vectors.json"
    ))
    .unwrap();
    let snapshots = doc["ledger_snapshots"].as_array().unwrap();
    assert_eq!(snapshots.len(), 6);
    for snap in snapshots {
        let rows = vector_rows(snap);
        let report = rows.verify().unwrap();
        let got: Vec<String> = report.findings.iter().flat_map(vector_text).collect();
        assert_eq!(
            Value::from(got),
            snap["expected_findings"],
            "{}",
            snap["id"]
        );
        assert_eq!(
            Value::from(report.is_clean()),
            snap["expected_ok"],
            "{}",
            snap["id"]
        );
        assert!(report.coverage.is_complete());
    }
}

/// CPS-016 migration trace: one debit from before migration 0024, then one witnessed debit.
#[test]
fn legacy_debits_are_partial_coverage_not_findings() {
    let doc: Value = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/settlement-compatibility-vectors.json"
    ))
    .unwrap();
    let limit = minor(&doc, "default_credit_limit_minor");
    let old = minor(&doc, "legacy_amount_minor");
    let new = minor(&doc, "forward_amount_minor");
    let pending = TransactionRow {
        status: TxStatus::Proposed,
        ..tx("t2", TxKind::Trade, new)
    };
    let mut rows = Rows {
        policies: vec![policy(1, limit)],
        accounts: vec![account("payer", false, -old), account("payee", false, old)],
        transactions: vec![tx("t1", TxKind::Trade, old), pending],
        entries: vec![
            entry("e1", "t1", "payer", -old, 1),
            entry("e2", "t1", "payee", old, 1),
        ],
        credit_checks: vec![CreditCheckRow {
            entry_id: "e1",
            network_id: NET,
            evidence: CreditEvidence::LegacyUnverified,
        }],
    };
    let check = |rows: &Rows<'_>, projection: &Value| {
        for a in &rows.accounts {
            let field = format!("{}_balance_minor", a.id);
            assert_eq!(a.balance, minor(projection, &field));
        }
        let report = rows.verify().unwrap();
        assert!(report.is_clean(), "{:?}", report.findings);
        assert!(!report.coverage.is_complete());
        assert_eq!(
            projection["legacy_unverified_debits"],
            report.coverage.legacy_unverified_debits
        );
        assert_eq!(
            projection["witnessed_debits"],
            report.coverage.checked_debits
        );
    };
    check(&rows, &doc["migrated"]);

    rows.accounts[0].balance -= new;
    rows.accounts[1].balance += new;
    rows.transactions[1].status = TxStatus::Completed;
    rows.entries.push(entry("e3", "t2", "payer", -new, 2));
    rows.entries.push(entry("e4", "t2", "payee", new, 2));
    rows.credit_checks.push(witness("e3", 2, 1, -old, limit));
    check(&rows, &doc["settled"]);

    // Current limits NEVER retroactively reinterpret a legacy debit (§9.1(5)), but the
    // witnessed debit is held to the limit of its own policy version.
    rows.policies[0].default_credit_limit = 0;
    rows.witness(1).effective_limit = 0;
    assert_eq!(
        rows.findings(),
        [credit(
            "e3",
            CreditProblem::OverLimit {
                account_id: "payer",
                balance: i128::from(-old - new),
                limit: 0
            }
        )]
    );
}

/// CPS-002 §9.3 example 2: the limit drops from 10000 to 3000 while A stands at -6000.
/// Entry identifiers are not in ledger order, so the replay must follow `ledger_seq`.
#[test]
fn each_debit_uses_its_own_policy_version() {
    let mut rows = Rows {
        policies: vec![policy(1, 10_000), policy(2, 3_000)],
        accounts: vec![account("a", false, -3_500), account("b", false, 3_500)],
        transactions: vec![
            tx("t1", TxKind::Trade, 6_000),
            tx("t2", TxKind::Trade, 2_500),
        ],
        entries: vec![
            entry("z1", "t1", "a", -6_000, 1),
            entry("e2", "t1", "b", 6_000, 1),
            entry("e3", "t2", "b", -2_500, 2),
            entry("e4", "t2", "a", 2_500, 2),
        ],
        credit_checks: vec![
            witness("z1", 1, 1, 0, 10_000),
            witness("e3", 2, 2, 6_000, 3_000),
        ],
    };
    // The credit that leaves A over its new limit is not a finding.
    assert_eq!(rows.findings(), []);

    // A still cannot be debited.
    rows.accounts[0].balance -= 1;
    rows.accounts[1].balance += 1;
    rows.transactions.push(tx("t3", TxKind::Trade, 1));
    rows.entries.push(entry("e5", "t3", "a", -1, 3));
    rows.entries.push(entry("e6", "t3", "b", 1, 3));
    rows.credit_checks.push(witness("e5", 3, 2, -3_500, 3_000));
    assert_eq!(
        rows.findings(),
        [credit(
            "e5",
            CreditProblem::OverLimit {
                account_id: "a",
                balance: -3_501,
                limit: 3_000
            }
        )]
    );
}

/// CPS-002 §5.1: at `now == LimitOverrideExpires` the override has expired.
#[test]
fn override_expiry_is_exclusive() {
    let mut rows = valid();
    *rows.witness(1) = CreditWitness {
        limit_override: Some(LimitOverride {
            limit: 9_000,
            until: Some(2_001),
        }),
        effective_limit: 9_000,
        ..*rows.witness(1)
    };
    assert_eq!(rows.findings(), []);
    rows.witness(1).limit_override.as_mut().unwrap().until = Some(2_000);
    let stale = credit(
        "e3",
        CreditProblem::LimitMismatch {
            recorded: 9_000,
            recomputed: 100,
        },
    );
    assert_eq!(rows.findings(), [stale]);
    rows.witness(1).effective_limit = 100;
    assert_eq!(rows.findings(), []);
}

#[test]
fn entry_and_reversal_accounting() {
    // Check 2: unposted transactions have no entries.
    for status in [
        TxStatus::Proposed,
        TxStatus::Declined,
        TxStatus::Cancelled,
        TxStatus::Expired,
    ] {
        let mut rows = valid();
        rows.transactions[0].status = status;
        let found = SnapshotFinding::UnpostedHasEntries {
            tx_id: "t1",
            count: 2,
        };
        assert_eq!(rows.findings(), [found]);
    }
    // Check 2: disputed and reversed transactions keep exactly two.
    for status in [TxStatus::Disputed, TxStatus::Reversed] {
        let mut rows = valid();
        rows.transactions[1].status = status;
        assert_eq!(rows.findings(), []);
        rows.transactions.push(TransactionRow {
            status,
            ..tx("t4", TxKind::Trade, 1)
        });
        let found = SnapshotFinding::PostedEntriesInvalid {
            tx_id: "t4",
            count: 0,
            sum: 0,
        };
        assert_eq!(rows.findings(), [found]);
    }
    // Check 4: only completed reversals count.
    let mut rows = valid();
    rows.transactions.push(TransactionRow {
        status: TxStatus::Declined,
        original_tx_id: Some("t2"),
        ..tx("t4", TxKind::Reversal, 5)
    });
    assert_eq!(rows.findings(), []);
    for (kind, status) in [
        (TxKind::Reversal, TxStatus::Disputed),
        (TxKind::Reversal, TxStatus::Reversed),
        (TxKind::Trade, TxStatus::Completed),
    ] {
        let mut rows = valid();
        rows.transactions.push(TransactionRow {
            status,
            original_tx_id: Some("t2"),
            ..tx("t4", kind, 5)
        });
        rows.entries.push(entry("e7", "t4", "alice", 0, 4));
        rows.entries.push(entry("e8", "t4", "bob", 0, 4));
        assert_eq!(rows.findings(), []);
    }
    // Check 4: every kind but a reversal is held to its recorded total, in both directions.
    for kind in [TxKind::Trade, TxKind::Grant, TxKind::Adjustment] {
        for recorded in [39, 41] {
            let mut rows = valid();
            rows.transactions[1].kind = kind;
            rows.transactions[1].reversed_total = recorded;
            let found = SnapshotFinding::ReversalMismatch {
                tx_id: "t2",
                recorded,
                summed: 40,
            };
            assert_eq!(rows.findings(), [found]);
        }
    }
    let mut rows = valid();
    rows.transactions[2].reversed_total = 7;
    assert_eq!(rows.findings(), []);
}

/// Checks 2 and 3 on one more system transaction with the given entries. The cached balance is
/// left alone, so only the entry total can be off.
#[test]
fn entry_count_and_sum_are_separate_conditions() {
    let ids = ["f1", "f2", "f3"];
    let cases: [(&[i64], TxStatus); 6] = [
        (&[3, 2, -5], TxStatus::Completed),
        (&[7, -5], TxStatus::Completed),
        (&[5, -7], TxStatus::Completed),
        (&[3], TxStatus::Completed),
        (&[3], TxStatus::Proposed),
        (&[3, 2, -5], TxStatus::Proposed),
    ];
    for (amounts, status) in cases {
        let mut rows = valid();
        rows.transactions.push(TransactionRow {
            status,
            ..tx("t4", TxKind::Grant, 5)
        });
        let mut before = -50;
        for (&amount, id) in amounts.iter().zip(ids) {
            rows.entries.push(entry(id, "t4", "sys", amount, 4));
            if amount < 0 {
                rows.credit_checks.push(witness(id, 4, 1, before, 100));
                rows.witness(3).is_system = true;
            }
            before += amount;
        }

        let count = amounts.len();
        let sum: i128 = amounts.iter().copied().map(i128::from).sum();
        let mut expected = Vec::new();
        if sum != 0 {
            expected.push(SnapshotFinding::BalanceMismatch {
                account_id: "sys",
                cached: -50,
                summed: sum - 50,
            });
        }
        expected.push(if status == TxStatus::Completed {
            SnapshotFinding::PostedEntriesInvalid {
                tx_id: "t4",
                count,
                sum,
            }
        } else {
            SnapshotFinding::UnpostedHasEntries { tx_id: "t4", count }
        });
        if sum != 0 {
            expected.push(SnapshotFinding::NetworkNotZeroSum {
                balances: 0,
                entries: sum,
            });
        }
        assert_eq!(rows.findings(), expected, "{amounts:?} {status:?}");
    }
}

/// Entries of one account that share a `ledger_seq` replay in identifier order, as in Go.
#[test]
fn equal_ledger_seq_replays_by_identifier() {
    let mut rows = valid();
    rows.transactions.push(tx("t4", TxKind::Trade, 5));
    rows.entries.push(entry("e8", "t4", "alice", -5, 4));
    rows.entries.push(entry("e7", "t4", "alice", 5, 4));
    rows.credit_checks.push(witness("e8", 4, 1, -5, 100));
    assert_eq!(rows.findings(), []);
}

/// CPS-002 §9.1(5): the reconstructed balance must fit `i64`. Here it is `2^64`, which would
/// match the recorded 0 if it were truncated.
#[test]
fn prior_balance_is_not_truncated() {
    let quarter = 1_i64 << 62;
    let mut rows = valid();
    rows.accounts.push(account("m", false, 0));
    rows.transactions.push(tx("t4", TxKind::Trade, 1));
    for (id, seq) in [("f1", 4), ("f2", 5), ("f3", 6), ("f4", 7)] {
        rows.entries.push(entry(id, "t4", "m", quarter, seq));
    }
    rows.entries.push(entry("f5", "t4", "m", -1, 8));
    rows.credit_checks.push(witness("f5", 8, 1, 0, 100));
    let found = CreditProblem::PriorBalanceMismatch {
        recorded: 0,
        reconstructed: 1 << 64,
    };
    assert_eq!(rows.findings().last(), Some(&credit("f5", found)));
}

/// CPS-002 §2.4: a prefix sum beyond `i64` that cancels is not a finding, and one that does
/// not cancel is reported exactly.
#[test]
fn totals_do_not_overflow() {
    let huge = 1_i64 << 62;
    let mut rows = Rows {
        policies: vec![policy(1, 0)],
        ..Rows::default()
    };
    let ids = [
        ["s1", "t1", "p1", "e1"],
        ["s2", "t2", "p2", "e2"],
        ["s3", "t3", "p3", "e3"],
    ];
    for (seq, [id, tx_id, debit, credit]) in (1..).zip(ids) {
        rows.accounts.push(account(id, true, -huge));
        rows.transactions.push(tx(tx_id, TxKind::Grant, huge));
        rows.entries.push(entry(debit, tx_id, id, -huge, seq));
        rows.entries.push(entry(credit, tx_id, "m", huge, seq));
        rows.credit_checks.push(witness(debit, seq, 1, 0, 0));
        rows.witness(rows.credit_checks.len() - 1).is_system = true;
    }
    rows.accounts.push(account("m", false, i64::MAX));
    let total = 3 * i128::from(huge);
    assert_eq!(
        rows.findings(),
        [
            SnapshotFinding::BalanceMismatch {
                account_id: "m",
                cached: i64::MAX,
                summed: total
            },
            SnapshotFinding::NetworkNotZeroSum {
                balances: i128::from(i64::MAX) - total,
                entries: 0
            },
        ]
    );
}

#[test]
fn unusable_credit_evidence() {
    use CreditProblem::{
        EvidenceMismatch, EvidenceOnNonDebit, InvalidPolicyVersion, LimitMismatch, MissingPolicy,
        MissingWitness,
    };
    let legacy = CreditEvidence::LegacyUnverified;
    // Every case spoils only the evidence for `e3`.
    type Case = (fn(&mut Rows<'static>), CreditProblem<'static>);
    let cases: [Case; 18] = [
        (
            |r| {
                r.credit_checks.remove(1);
            },
            MissingWitness,
        ),
        (
            |r| r.witness(1).policy_version = 2,
            MissingPolicy { version: 2 },
        ),
        (|r| r.witness(1).checked_at += 1, EvidenceMismatch),
        (|r| r.witness(1).checked_at -= 1, EvidenceMismatch),
        (|r| r.witness(1).is_system = true, EvidenceMismatch),
        (
            |r| r.credit_checks[1].network_id = "other",
            EvidenceMismatch,
        ),
        (
            |r| {
                r.credit_checks[1].network_id = "other";
                r.credit_checks[1].evidence = CreditEvidence::LegacyUnverified;
            },
            EvidenceMismatch,
        ),
        (
            |r| r.witness(1).effective_limit = 50,
            LimitMismatch {
                recorded: 50,
                recomputed: 100,
            },
        ),
        (
            |r| r.witness(1).effective_limit = 200,
            LimitMismatch {
                recorded: 200,
                recomputed: 100,
            },
        ),
        (
            |r| {
                r.witness(1).limit_override = Some(LimitOverride {
                    limit: -1,
                    until: None,
                });
                r.witness(1).effective_limit = -1;
            },
            LimitMismatch {
                recorded: -1,
                recomputed: -1,
            },
        ),
        // Versions start at 1, even when the caller supplies a row for a lower one.
        (
            |r| {
                r.policies.push(policy(0, 100));
                r.witness(1).policy_version = 0;
            },
            InvalidPolicyVersion { version: 0 },
        ),
        (
            |r| {
                r.policies.push(policy(-1, 100));
                r.witness(1).policy_version = -1;
            },
            InvalidPolicyVersion { version: -1 },
        ),
        (
            |r| r.witness(1).policy_version = 0,
            InvalidPolicyVersion { version: 0 },
        ),
        // A policy default out of range is invalid even when an override hides it.
        (
            |r| {
                r.policies.push(policy(2, MAX_POLICY_AMOUNT + 1));
                r.witness(1).policy_version = 2;
                r.witness(1).limit_override = Some(LimitOverride {
                    limit: 100,
                    until: None,
                });
            },
            LimitMismatch {
                recorded: 100,
                recomputed: 100,
            },
        ),
        // The 2^50 bound applies to overrides too, in force or expired.
        (
            |r| {
                r.witness(1).limit_override = Some(LimitOverride {
                    limit: MAX_POLICY_AMOUNT + 1,
                    until: None,
                });
                r.witness(1).effective_limit = MAX_POLICY_AMOUNT + 1;
            },
            LimitMismatch {
                recorded: MAX_POLICY_AMOUNT + 1,
                recomputed: MAX_POLICY_AMOUNT + 1,
            },
        ),
        (
            |r| {
                r.witness(1).limit_override = Some(LimitOverride {
                    limit: MAX_POLICY_AMOUNT + 1,
                    until: Some(2_000),
                });
            },
            LimitMismatch {
                recorded: 100,
                recomputed: 100,
            },
        ),
        (
            |r| {
                r.policies.push(policy(2, -1));
                r.witness(1).policy_version = 2;
                r.witness(1).effective_limit = -1;
            },
            LimitMismatch {
                recorded: -1,
                recomputed: -1,
            },
        ),
        (
            |r| {
                r.policies.push(policy(2, MAX_POLICY_AMOUNT + 1));
                r.witness(1).policy_version = 2;
                r.witness(1).effective_limit = MAX_POLICY_AMOUNT + 1;
            },
            LimitMismatch {
                recorded: MAX_POLICY_AMOUNT + 1,
                recomputed: MAX_POLICY_AMOUNT + 1,
            },
        ),
    ];
    for (spoil, problem) in cases {
        let mut rows = valid();
        spoil(&mut rows);
        let report = rows.verify().unwrap();
        assert_eq!(report.findings, [credit("e3", problem)]);
        assert!(!report.coverage.is_complete());
        assert_eq!(
            report.coverage,
            CreditCoverage {
                checked_debits: 1,
                system_debits: 1,
                legacy_unverified_debits: 0,
                unverifiable_debits: 1,
            }
        );
    }

    // Both ends of the override range are usable.
    for limit in [0, MAX_POLICY_AMOUNT] {
        let mut rows = valid();
        rows.witness(2).limit_override = Some(LimitOverride { limit, until: None });
        rows.witness(2).effective_limit = limit;
        assert_eq!(rows.findings(), []);
    }

    // A system account needs a system witness.
    let mut rows = valid();
    rows.witness(0).is_system = false;
    assert_eq!(rows.findings(), [credit("e1", EvidenceMismatch)]);

    // A wrong prior balance is a finding on a debit that was still checked.
    for recorded in [49, 51] {
        let mut rows = valid();
        rows.witness(1).balance_before = recorded;
        let report = rows.verify().unwrap();
        let found = CreditProblem::PriorBalanceMismatch {
            recorded,
            reconstructed: 50,
        };
        assert_eq!(report.findings, [credit("e3", found)]);
        assert!(report.coverage.is_complete());
    }

    // Only a negative amount is a debit.
    let mut rows = valid();
    rows.transactions.push(tx("t4", TxKind::Trade, 0));
    rows.entries.push(entry("e7", "t4", "alice", 0, 4));
    rows.entries.push(entry("e8", "t4", "bob", 0, 4));
    assert_eq!(rows.findings(), []);

    // Credits carry neither a witness nor a legacy marker.
    for evidence in [legacy, valid().credit_checks[1].evidence] {
        let mut rows = valid();
        rows.credit_checks.push(CreditCheckRow {
            entry_id: "e4",
            network_id: NET,
            evidence,
        });
        assert_eq!(rows.findings(), [credit("e4", EvidenceOnNonDebit)]);
    }
}

/// Check 5 holds a system debit to the same prior-balance and override-bound rules as a member
/// debit. The system witness `e1` is the only debit on `sys`.
#[test]
fn system_debits_get_the_member_checks() {
    for recorded in [-1, 1] {
        let mut rows = valid();
        rows.witness(0).balance_before = recorded;
        let found = CreditProblem::PriorBalanceMismatch {
            recorded,
            reconstructed: 0,
        };
        assert_eq!(rows.findings(), [credit("e1", found)]);
    }

    let mut rows = valid();
    rows.witness(0).limit_override = Some(LimitOverride {
        limit: MAX_POLICY_AMOUNT + 1,
        until: None,
    });
    rows.witness(0).effective_limit = MAX_POLICY_AMOUNT + 1;
    let found = CreditProblem::LimitMismatch {
        recorded: MAX_POLICY_AMOUNT + 1,
        recomputed: MAX_POLICY_AMOUNT + 1,
    };
    let report = rows.verify().unwrap();
    assert_eq!(report.findings, [credit("e1", found)]);
    assert!(!report.coverage.is_complete());
}

/// Check 4 adds up every completed reversal of one original, wherever the rows sit.
#[test]
fn several_reversals_of_one_original_accumulate() {
    let second = || TransactionRow {
        original_tx_id: Some("t2"),
        ..tx("t4", TxKind::Reversal, 5)
    };
    for second_first in [false, true] {
        let build = |recorded: i64| {
            let mut rows = valid();
            rows.transactions[1].reversed_total = recorded;
            if second_first {
                rows.transactions.insert(0, second());
            } else {
                rows.transactions.push(second());
            }
            rows.entries.push(entry("e7", "t4", "alice", 0, 4));
            rows.entries.push(entry("e8", "t4", "bob", 0, 4));
            rows
        };
        assert_eq!(build(45).findings(), []);
        for recorded in [5, 40] {
            let found = SnapshotFinding::ReversalMismatch {
                tx_id: "t2",
                recorded,
                summed: 45,
            };
            assert_eq!(build(recorded).findings(), [found]);
        }
    }
}

#[test]
fn refuses_ambiguous_or_incomplete_rows() {
    use SnapshotTable::{Accounts, CreditChecks, Entries, Transactions};
    type Case = (fn(&mut Rows<'static>), SnapshotError<'static>);
    let foreign = |table, id| SnapshotError::ForeignNetwork { table, id };
    let repeated = |table, id| SnapshotError::DuplicateRow { table, id };
    let missing = |table, id| SnapshotError::MissingReference { table, id };
    let cases: [Case; 15] = [
        (
            |r| r.policies[0].network_id = "other",
            SnapshotError::InvalidPolicyRow { version: 1 },
        ),
        (
            |r| r.policies.push(policy(1, 5)),
            SnapshotError::InvalidPolicyRow { version: 1 },
        ),
        (
            |r| r.accounts[1].network_id = "other",
            foreign(Accounts, "alice"),
        ),
        (
            |r| r.transactions[1].network_id = "other",
            foreign(Transactions, "t2"),
        ),
        (
            |r| r.entries[1].network_id = "other",
            foreign(Entries, "e2"),
        ),
        (
            |r| r.accounts.push(r.accounts[1]),
            repeated(Accounts, "alice"),
        ),
        (
            |r| r.transactions.push(r.transactions[1]),
            repeated(Transactions, "t2"),
        ),
        (|r| r.entries.push(r.entries[1]), repeated(Entries, "e2")),
        (
            |r| r.credit_checks.push(r.credit_checks[1]),
            repeated(CreditChecks, "e3"),
        ),
        (
            |r| {
                r.accounts.remove(2);
            },
            missing(Entries, "e4"),
        ),
        (
            |r| {
                r.transactions.remove(0);
            },
            missing(Entries, "e1"),
        ),
        (
            |r| r.transactions[2].original_tx_id = None,
            missing(Transactions, "t3"),
        ),
        (
            |r| r.transactions[2].original_tx_id = Some("absent"),
            missing(Transactions, "t3"),
        ),
        (
            |r| {
                r.entries.remove(0);
            },
            missing(CreditChecks, "e1"),
        ),
        (
            |r| r.transactions[0].status = TxStatus::Accepted,
            SnapshotError::TransientStatus { tx_id: "t1" },
        ),
    ];
    for (spoil, error) in cases {
        let mut rows = valid();
        spoil(&mut rows);
        assert_eq!(rows.verify(), Err(error));
    }
}

#[test]
fn snapshot_error_implements_core_error() {
    let errors = [
        SnapshotError::InvalidPolicyRow { version: 1 },
        SnapshotError::ForeignNetwork {
            table: SnapshotTable::Accounts,
            id: "m0",
        },
        SnapshotError::DuplicateRow {
            table: SnapshotTable::Transactions,
            id: "t1",
        },
        SnapshotError::MissingReference {
            table: SnapshotTable::Entries,
            id: "e1",
        },
        SnapshotError::TransientStatus { tx_id: "t1" },
    ];
    for err in &errors {
        let dyn_err: &dyn core::error::Error = err;
        assert!(!dyn_err.to_string().is_empty());
        assert!(dyn_err.source().is_none());
    }
}

mod prop_tests {
    use super::*;
    use circula_core::{
        AcceptTransferRequest, AccountState, LedgerConfig, LedgerKernel, ProposeTransferRequest,
        ReverseTransferRequest,
    };
    use proptest::prelude::*;

    #[derive(Debug, Clone)]
    enum FaultMode {
        Clean,
        BalanceDrift,
        ReversalDrift,
        MissingWitness,
        CombinedFaults,
    }

    #[derive(Debug, Clone)]
    enum KernelStep {
        Propose {
            payer: usize,
            payee: usize,
            proposer_is_payer: bool,
            amount: i64,
            ttl: Option<i64>,
        },
        Accept {
            tx_idx: usize,
        },
        Decline {
            tx_idx: usize,
        },
        Cancel {
            tx_idx: usize,
        },
        Expire {
            tx_idx: usize,
            advance_ms: i64,
        },
        Reverse {
            tx_idx: usize,
            partial_amount: Option<i64>,
        },
        SetOverride {
            account: usize,
            limit: Option<i64>,
            ttl: Option<i64>,
        },
    }

    fn fault_mode_strategy() -> impl Strategy<Value = FaultMode> {
        prop_oneof![
            Just(FaultMode::Clean),
            Just(FaultMode::BalanceDrift),
            Just(FaultMode::ReversalDrift),
            Just(FaultMode::MissingWitness),
            Just(FaultMode::CombinedFaults),
        ]
    }

    fn kernel_step_strategy() -> impl Strategy<Value = KernelStep> {
        prop_oneof![
            4 => (
                0usize..5,
                0usize..5,
                any::<bool>(),
                1i64..=300,
                prop::option::of(100i64..=5_000),
            )
                .prop_map(|(payer, payee, proposer_is_payer, amount, ttl)| {
                    KernelStep::Propose {
                        payer,
                        payee,
                        proposer_is_payer,
                        amount,
                        ttl,
                    }
                }),
            4 => (0usize..32).prop_map(|tx_idx| KernelStep::Accept { tx_idx }),
            1 => (0usize..32).prop_map(|tx_idx| KernelStep::Decline { tx_idx }),
            1 => (0usize..32).prop_map(|tx_idx| KernelStep::Cancel { tx_idx }),
            1 => (0usize..32, 1i64..=6_000)
                .prop_map(|(tx_idx, advance_ms)| KernelStep::Expire { tx_idx, advance_ms }),
            3 => (0usize..32, prop::option::of(1i64..=200))
                .prop_map(|(tx_idx, partial_amount)| KernelStep::Reverse {
                    tx_idx,
                    partial_amount,
                }),
            1 => (
                1usize..5,
                prop::option::of(0i64..=2_000),
                prop::option::of(500i64..=5_000),
            )
                .prop_map(|(account, limit, ttl)| KernelStep::SetOverride {
                    account,
                    limit,
                    ttl: limit.and(ttl),
                }),
        ]
    }

    fn apply_permutation<T: Clone>(items: &[T], perm: &[usize]) -> Vec<T> {
        perm.iter().map(|&idx| items[idx].clone()).collect()
    }

    fn build_faulty_rows(mode: &FaultMode) -> Rows<'static> {
        let mut rows = valid();
        rows.policies.push(policy(2, 250));
        match mode {
            FaultMode::Clean => {}
            FaultMode::BalanceDrift => {
                rows.accounts[1].balance += 7;
            }
            FaultMode::ReversalDrift => {
                rows.transactions[1].reversed_total += 1;
            }
            FaultMode::MissingWitness => {
                rows.credit_checks.remove(1);
            }
            FaultMode::CombinedFaults => {
                rows.accounts[1].balance += 3;
                rows.transactions[1].reversed_total = 0;
                rows.credit_checks[2].network_id = "other";
            }
        }
        rows
    }

    proptest! {
        #![proptest_config(ProptestConfig::with_cases(64))]

        #[test]
        fn snapshot_report_is_invariant_under_row_permutations(
            mode in fault_mode_strategy(),
            pol_perm in Just(vec![0usize, 1]).prop_shuffle(),
            acc_perm in Just(vec![0usize, 1, 2]).prop_shuffle(),
            tx_perm in Just(vec![0usize, 1, 2]).prop_shuffle(),
            entry_perm in Just(vec![0usize, 1, 2, 3, 4, 5]).prop_shuffle(),
            cc_perm in Just(vec![0usize, 1, 2]).prop_shuffle(),
        ) {
            let base = build_faulty_rows(&mode);
            let base_report = base.verify().expect("fixture rows are structurally valid");

            let cc_len = base.credit_checks.len();
            let filtered_cc_perm: Vec<usize> = cc_perm
                .into_iter()
                .filter(|&i| i < cc_len)
                .collect();

            let shuffled = Rows {
                policies: apply_permutation(&base.policies, &pol_perm),
                accounts: apply_permutation(&base.accounts, &acc_perm),
                transactions: apply_permutation(&base.transactions, &tx_perm),
                entries: apply_permutation(&base.entries, &entry_perm),
                credit_checks: apply_permutation(&base.credit_checks, &filtered_cc_perm),
            };
            let shuffled_report = shuffled.verify().expect("shuffled rows are structurally valid");

            prop_assert_eq!(shuffled_report.is_clean(), base_report.is_clean());
            prop_assert_eq!(shuffled_report.findings, base_report.findings);
            prop_assert_eq!(shuffled_report.coverage, base_report.coverage);
        }

        #[test]
        fn ledger_kernel_sequences_always_pass_verify_snapshot(
            default_limit in 0i64..=1_500,
            steps in prop::collection::vec(kernel_step_strategy(), 1..=25),
        ) {
            let account_ids = ["sys", "m0", "m1", "m2", "m3"];
            let mut kernel = LedgerKernel::new(LedgerConfig {
                default_credit_limit: default_limit,
                decimals: 2,
                max_tx_amount: None,
            })
            .expect("valid config");
            kernel
                .create_account("sys", true, AccountState::Active)
                .expect("create sys");
            for &id in &account_ids[1..] {
                kernel
                    .create_account(id, false, AccountState::Active)
                    .expect("create member");
            }

            let mut now = 1_000i64;
            let mut tx_ids: Vec<String> = Vec::new();
            let mut idem_seq = 0u64;
            let mut next_key = |prefix: &str| {
                idem_seq += 1;
                format!("{prefix}-{idem_seq}")
            };

            for step in steps {
                now += 100;
                match step {
                    KernelStep::Propose {
                        payer,
                        payee,
                        proposer_is_payer,
                        amount,
                        ttl,
                    } => {
                        let payer_id = account_ids[payer];
                        let payee_id = account_ids[payee];
                        let proposer_id = if proposer_is_payer { payer_id } else { payee_id };
                        if let Ok(tx) = kernel.propose_transfer(ProposeTransferRequest {
                            proposer_account_id: proposer_id.to_string(),
                            payer_account_id: payer_id.to_string(),
                            payee_account_id: payee_id.to_string(),
                            amount,
                            idempotency_key: next_key("prop"),
                            now,
                            expires_at: ttl.map(|d| now + d),
                            note: None,
                        }) {
                            tx_ids.push(tx.id);
                        }
                    }
                    KernelStep::Accept { tx_idx } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[tx_idx % tx_ids.len()].clone();
                            if let Some(tx) = kernel.transaction(&id).cloned() {
                                let counterparty = if tx.created_by == tx.payer_account_id {
                                    tx.payee_account_id
                                } else {
                                    tx.payer_account_id
                                };
                                let _ = kernel.accept_transfer(AcceptTransferRequest {
                                    tx_id: id,
                                    actor_account_id: counterparty,
                                    idempotency_key: next_key("acc"),
                                    now,
                                });
                            }
                        }
                    }
                    KernelStep::Decline { tx_idx } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[tx_idx % tx_ids.len()].clone();
                            if let Some(tx) = kernel.transaction(&id).cloned() {
                                let counterparty = if tx.created_by == tx.payer_account_id {
                                    tx.payee_account_id
                                } else {
                                    tx.payer_account_id
                                };
                                let _ = kernel.decline_transfer(&id, &counterparty);
                            }
                        }
                    }
                    KernelStep::Cancel { tx_idx } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[tx_idx % tx_ids.len()].clone();
                            if let Some(tx) = kernel.transaction(&id).cloned() {
                                let _ = kernel.cancel_transfer(&id, &tx.created_by);
                            }
                        }
                    }
                    KernelStep::Expire { tx_idx, advance_ms } => {
                        now += advance_ms;
                        if !tx_ids.is_empty() {
                            let id = tx_ids[tx_idx % tx_ids.len()].clone();
                            let _ = kernel.expire_transfer(&id, now);
                        }
                    }
                    KernelStep::Reverse {
                        tx_idx,
                        partial_amount,
                    } => {
                        if !tx_ids.is_empty() {
                            let id = tx_ids[tx_idx % tx_ids.len()].clone();
                            if let Ok(rev) = kernel.reverse_transfer(ReverseTransferRequest {
                                original_tx_id: id,
                                amount: partial_amount,
                                reason: "oracle-reversal".to_string(),
                                actor_id: "operator".to_string(),
                                idempotency_key: next_key("rev"),
                                now,
                            }) {
                                tx_ids.push(rev.id);
                            }
                        }
                    }
                    KernelStep::SetOverride {
                        account,
                        limit,
                        ttl,
                    } => {
                        let _ = kernel.set_limit_override(
                            account_ids[account],
                            limit,
                            ttl.map(|d| now + d),
                        );
                    }
                }
            }

            prop_assert!(kernel.verify_ledger().ok);

            let policies = [PolicyRow {
                network_id: NET,
                version: 1,
                default_credit_limit: default_limit,
            }];
            let accounts: Vec<AccountRow<'_>> = kernel
                .accounts()
                .map(|a| AccountRow {
                    network_id: NET,
                    id: a.id.as_str(),
                    is_system: a.is_system,
                    balance: a.balance,
                })
                .collect();
            let transactions: Vec<TransactionRow<'_>> = kernel
                .transactions()
                .map(|t| TransactionRow {
                    network_id: NET,
                    id: t.id.as_str(),
                    kind: t.kind,
                    status: t.status,
                    amount: t.amount,
                    reversed_total: t.reversed_total,
                    original_tx_id: t.original_tx_id.as_deref(),
                })
                .collect();
            let entry_ids: Vec<String> = kernel
                .entries()
                .iter()
                .map(|e| format!("e{}", e.id))
                .collect();
            let entries: Vec<EntryRow<'_>> = kernel
                .entries()
                .iter()
                .zip(entry_ids.iter())
                .map(|(e, eid)| EntryRow {
                    network_id: NET,
                    id: eid.as_str(),
                    tx_id: e.tx_id.as_str(),
                    account_id: e.account_id.as_str(),
                    amount: e.amount,
                    ledger_seq: i64::try_from(e.ledger_seq).expect("seq fits i64"),
                    posted_at: e.posted_at,
                })
                .collect();
            let cc_entry_ids: Vec<String> = kernel
                .credit_checks()
                .iter()
                .map(|c| format!("e{}", c.entry_id))
                .collect();
            let credit_checks: Vec<CreditCheckRow<'_>> = kernel
                .credit_checks()
                .iter()
                .zip(cc_entry_ids.iter())
                .map(|(c, eid)| CreditCheckRow {
                    entry_id: eid.as_str(),
                    network_id: NET,
                    evidence: CreditEvidence::Witness(CreditWitness {
                        checked_at: c.checked_at,
                        policy_version: 1,
                        balance_before: c.balance_before,
                        is_system: c.is_system,
                        limit_override: c.limit_override.map(|limit| LimitOverride {
                            limit,
                            until: c.limit_override_expires_at,
                        }),
                        effective_limit: c.effective_limit,
                    }),
                })
                .collect();

            let report = verify_snapshot(&LedgerSnapshot {
                network_id: NET,
                policies: &policies,
                accounts: &accounts,
                transactions: &transactions,
                entries: &entries,
                credit_checks: &credit_checks,
            })
            .expect("kernel snapshot must be structurally valid");

            prop_assert!(report.is_clean(), "unexpected findings: {:?}", report.findings);
            prop_assert!(report.coverage.is_complete());

            let rev_accounts: Vec<_> = accounts.iter().copied().rev().collect();
            let rev_transactions: Vec<_> = transactions.iter().copied().rev().collect();
            let rev_entries: Vec<_> = entries.iter().copied().rev().collect();
            let rev_checks: Vec<_> = credit_checks.iter().copied().rev().collect();
            let rev_report = verify_snapshot(&LedgerSnapshot {
                network_id: NET,
                policies: &policies,
                accounts: &rev_accounts,
                transactions: &rev_transactions,
                entries: &rev_entries,
                credit_checks: &rev_checks,
            })
            .expect("reversed kernel snapshot must be structurally valid");
            prop_assert_eq!(rev_report, report);
        }
    }
}
