//! Offline checks for an unpacked export package (`docs/api/export-schema.md`,
//! schema version 1), following the reference reader `scripts/read-export.py`.
//!
//! The manifest carries no signature, so a pass means the package agrees with
//! itself. It does not prove who wrote it.

use std::collections::{BTreeMap, BTreeSet};

use serde::Deserialize;
use serde_json::{json, Map, Value};
use sha2::{Digest, Sha256};

use crate::report::VerifyReport;

const KIND_EXPORT: &str = "export";
const MANIFEST: &str = "manifest.json";
const SCHEMA_VERSION: i64 = 1;

type Row = Map<String, Value>;
type Tables = BTreeMap<String, Vec<Row>>;

#[derive(Deserialize)]
struct Manifest {
    schema_version: i64,
    network_id: String,
    scope: String,
    format: String,
    decimals: i64,
    ledger_seq: i64,
    files: Vec<ManifestFile>,
    reconciliation: Option<Reconciliation>,
}

#[derive(Deserialize)]
struct ManifestFile {
    name: String,
    rows: u64,
    bytes: u64,
    sha256: String,
}

#[derive(Deserialize)]
struct Reconciliation {
    entries: u64,
    entry_sum: i64,
    balance_total: i64,
    accounts: Option<AccountDigest>,
}

#[derive(Deserialize)]
struct AccountDigest {
    nonzero: u64,
    sha256: String,
}

/// Verifies the members of an unpacked export directory, keyed by file name.
///
/// Checks each listed file's size, SHA-256 and row count, the reconciliation
/// summary when present, and audit sequence and `prev_hash` links. Audit event
/// content hashes are not recomputed because exports omit audit subjects.
pub fn verify_export_files(files: &BTreeMap<String, Vec<u8>>) -> VerifyReport {
    match check_export(files) {
        Ok(details) => VerifyReport::pass(KIND_EXPORT, details),
        Err(finding) => VerifyReport::fail_one(KIND_EXPORT, json!({}), finding),
    }
}

fn check_export(files: &BTreeMap<String, Vec<u8>>) -> Result<Value, String> {
    let raw = files.get(MANIFEST).ok_or("manifest.json is missing")?;
    let man: Manifest =
        serde_json::from_slice(raw).map_err(|e| format!("invalid manifest.json: {e}"))?;
    if man.schema_version != SCHEMA_VERSION {
        return Err(format!("unsupported schema_version {}", man.schema_version));
    }
    if man.network_id.is_empty() || man.decimals < 0 || man.ledger_seq < 0 {
        return Err("manifest network_id, decimals or ledger_seq is invalid".into());
    }
    let required: &[&str] = match man.scope.as_str() {
        "mine" => &["transactions", "entries"],
        "ledger" => &[
            "accounts",
            "transactions",
            "transaction_status_events",
            "entries",
        ],
        "members" => &["members", "role_assignments"],
        "audit" => &["audit_events"],
        "full" => &[
            "members",
            "role_assignments",
            "accounts",
            "listings",
            "transactions",
            "transaction_status_events",
            "entries",
            "disputes",
            "network_policies",
            "audit_events",
        ],
        _ => return Err("unknown export scope".into()),
    };
    if man.format != "json" && man.format != "csv" {
        return Err("unknown export format".into());
    }

    let mut listed = BTreeSet::from([MANIFEST]);
    for file in &man.files {
        if !listed.insert(file.name.as_str()) {
            return Err(format!("duplicate or reserved file {:?}", file.name));
        }
    }
    if let Some(extra) = files.keys().find(|name| !listed.contains(name.as_str())) {
        return Err(format!("file {extra:?} is not listed in the manifest"));
    }

    let mut tables = Tables::new();
    for file in &man.files {
        let name = &file.name;
        let data = files
            .get(name)
            .ok_or_else(|| format!("listed file {name:?} is missing"))?;
        if data.len() as u64 != file.bytes {
            return Err(format!("{name:?}: size does not match the manifest"));
        }
        if hex::encode(Sha256::digest(data)) != file.sha256 {
            return Err(format!("{name:?}: SHA-256 does not match the manifest"));
        }
        let rows = if man.format == "csv" {
            read_csv_table(name, data, &mut tables)?
        } else {
            if *name != format!("{}.json", man.scope) || man.files.len() != 1 {
                return Err("a JSON export holds exactly one <scope>.json".into());
            }
            read_json_document(&man, data, &mut tables)?
        };
        if rows != file.rows {
            return Err(format!("{name:?}: row count does not match the manifest"));
        }
    }
    if let Some(missing) = required.iter().find(|t| !tables.contains_key(**t)) {
        return Err(format!("table {missing} is missing for this scope"));
    }

    if let Some(rec) = &man.reconciliation {
        check_reconciliation(&man, rec, &tables)?;
    }
    let audit_links = match tables.get("audit_events") {
        Some(events) => Some(check_audit_links(events)?),
        None => None,
    };

    Ok(json!({
        "network_id": man.network_id,
        "scope": man.scope,
        "format": man.format,
        "ledger_seq": man.ledger_seq,
        "files_checked": man.files.len(),
        "reconciliation_checked": man.reconciliation.is_some(),
        "audit_links_checked": audit_links,
        "audit_content_checked": false,
        "authenticated": false,
    }))
}

fn read_json_document(man: &Manifest, data: &[u8], tables: &mut Tables) -> Result<u64, String> {
    #[derive(Deserialize)]
    struct Document {
        schema_version: i64,
        network_id: String,
        scope: String,
        decimals: i64,
        ledger_seq: i64,
        tables: Tables,
    }
    let doc: Document =
        serde_json::from_slice(data).map_err(|e| format!("invalid export document: {e}"))?;
    if doc.schema_version != man.schema_version
        || doc.network_id != man.network_id
        || doc.scope != man.scope
        || doc.decimals != man.decimals
        || doc.ledger_seq != man.ledger_seq
    {
        return Err("export document header does not match the manifest".into());
    }
    let rows = doc.tables.values().map(|t| t.len() as u64).sum();
    *tables = doc.tables;
    Ok(rows)
}

fn read_csv_table(name: &str, data: &[u8], tables: &mut Tables) -> Result<u64, String> {
    let table = name
        .strip_suffix(".csv")
        .ok_or_else(|| format!("{name:?}: not a .csv file"))?;
    let text = std::str::from_utf8(data).map_err(|_| format!("{name:?}: not UTF-8"))?;
    let mut records = parse_csv(text)
        .map_err(|e| format!("{name:?}: {e}"))?
        .into_iter();
    let header = records
        .next()
        .ok_or_else(|| format!("{name:?}: missing header row"))?;
    if header.iter().collect::<BTreeSet<_>>().len() != header.len() {
        return Err(format!("{name:?}: duplicate column name"));
    }
    let rows = records
        .map(|record| {
            if record.len() != header.len() {
                return Err(format!("{name:?}: inconsistent row width"));
            }
            Ok(header
                .iter()
                .cloned()
                .zip(record.into_iter().map(Value::String))
                .collect())
        })
        .collect::<Result<Vec<Row>, String>>()?;
    let count = rows.len() as u64;
    tables.insert(table.to_owned(), rows);
    Ok(count)
}

/// Strict RFC 4180 reader for the `\n` or `\r\n` output the service writes.
fn parse_csv(text: &str) -> Result<Vec<Vec<String>>, &'static str> {
    let mut records = Vec::new();
    let mut record = Vec::new();
    let mut field = String::new();
    let mut chars = text.chars().peekable();
    let (mut quoted, mut closed) = (false, false);
    while let Some(c) = chars.next() {
        if quoted {
            if c != '"' {
                field.push(c);
            } else if chars.next_if_eq(&'"').is_some() {
                field.push('"');
            } else {
                (quoted, closed) = (false, true);
            }
            continue;
        }
        match c {
            ',' => {
                record.push(std::mem::take(&mut field));
                closed = false;
            }
            '\r' if chars.peek() == Some(&'\n') => {}
            '\n' => {
                record.push(std::mem::take(&mut field));
                records.push(std::mem::take(&mut record));
                closed = false;
            }
            _ if closed => return Err("text after a closing quote"),
            '"' if field.is_empty() => quoted = true,
            '"' => return Err("quote inside an unquoted field"),
            _ => field.push(c),
        }
    }
    if quoted {
        return Err("unterminated quoted field");
    }
    if closed || !field.is_empty() || !record.is_empty() {
        record.push(field);
        records.push(record);
    }
    Ok(records)
}

fn text<'a>(row: &'a Row, column: &str) -> Result<&'a str, String> {
    row.get(column)
        .and_then(Value::as_str)
        .ok_or_else(|| format!("column {column} is missing or not text"))
}

/// Exact `i64` cell: a JSON integer, or its canonical decimal form in CSV.
fn integer(row: &Row, column: &str, csv: bool) -> Result<i64, String> {
    let value = if csv {
        let raw = text(row, column)?;
        raw.parse::<i64>().ok().filter(|v| v.to_string() == raw)
    } else {
        row.get(column).and_then(Value::as_i64)
    };
    value.ok_or_else(|| format!("column {column} is not a 64-bit integer"))
}

fn check_reconciliation(
    man: &Manifest,
    rec: &Reconciliation,
    tables: &Tables,
) -> Result<(), String> {
    let mine = man.scope == "mine";
    if !mine && man.scope != "ledger" && man.scope != "full" {
        return Err("reconciliation is not valid for this scope".into());
    }
    let csv = man.format == "csv";
    let entries = tables.get("entries").ok_or("table entries is missing")?;

    // i128 keeps prefix sums exact (CPS-002 section 2.4).
    let mut total = 0_i128;
    let mut seen = BTreeSet::new();
    let mut per_tx = BTreeMap::<&str, i128>::new();
    let mut per_account = BTreeMap::<&str, i128>::new();
    for row in entries {
        if !seen.insert(text(row, "id")?) {
            return Err("duplicate entry id".into());
        }
        let amount = i128::from(integer(row, "amount", csv)?);
        if !(1..=man.ledger_seq).contains(&integer(row, "ledger_seq", csv)?) {
            return Err("an entry lies outside the ledger snapshot".into());
        }
        total += amount;
        *per_tx.entry(text(row, "tx_id")?).or_default() += amount;
        // The member scope omits account identifiers.
        if !mine {
            *per_account.entry(text(row, "account_id")?).or_default() += amount;
        }
    }
    if rec.entries != entries.len() as u64 || i128::from(rec.entry_sum) != total {
        return Err("reconciliation entry count or sum does not match the entries".into());
    }
    if mine {
        if rec.accounts.is_some() || i128::from(rec.balance_total) != total {
            return Err("member reconciliation does not match the entries".into());
        }
        return Ok(());
    }
    if total != 0 || per_tx.values().any(|sum| *sum != 0) {
        return Err("network or transaction entries do not balance to zero".into());
    }

    let mut accounts = BTreeSet::new();
    for row in tables.get("accounts").ok_or("table accounts is missing")? {
        let id = text(row, "id")?;
        if !accounts.insert(id) {
            return Err("duplicate account id".into());
        }
        let sum = per_account.get(id).copied().unwrap_or(0);
        if i128::from(integer(row, "balance", csv)?) != sum {
            return Err("an account balance does not match its entries".into());
        }
    }
    if per_account.keys().any(|id| !accounts.contains(id)) {
        return Err("entries refer to an account missing from the export".into());
    }
    // Balances equal the per-account sums, so their total equals `total` (0).
    if rec.balance_total != 0 {
        return Err("reconciliation balance total is not zero".into());
    }

    let digest = rec
        .accounts
        .as_ref()
        .ok_or("reconciliation.accounts is missing")?;
    let mut hasher = Sha256::new();
    let mut nonzero = 0_u64;
    for (id, sum) in per_account.iter().filter(|(_, sum)| **sum != 0) {
        hasher.update(format!("{id},{sum}\n").as_bytes());
        nonzero += 1;
    }
    if digest.nonzero != nonzero || digest.sha256 != hex::encode(hasher.finalize()) {
        return Err("reconciliation account count or digest does not match".into());
    }
    Ok(())
}

fn check_audit_links(events: &[Row]) -> Result<u64, String> {
    let csv = events
        .first()
        .is_some_and(|row| row.get("seq").is_some_and(Value::is_string));
    let mut previous = "";
    for (expected, row) in (1_i64..).zip(events) {
        if integer(row, "seq", csv)? != expected {
            return Err(format!("audit sequence gap at {expected}"));
        }
        if text(row, "prev_hash")? != previous {
            return Err(format!("audit event {expected} breaks the hash chain"));
        }
        previous = text(row, "hash")?;
        if previous.len() != 64
            || !previous
                .bytes()
                .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
        {
            return Err(format!("audit event {expected} has a malformed hash"));
        }
    }
    Ok(events.len() as u64)
}
