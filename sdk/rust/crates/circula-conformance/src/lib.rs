//! Machine-readable Circula Protocol Specification (CPS) conformance suite for
//! the Rust SDK (`circula-core`, `circula-econ`, `circula-crypto`).
//!
//! Loads and verifies every normative vector file in `docs/protocols/`:
//! - `interface-contract.json` (version `1.0.0` + SHA-256 of every pinned file)
//! - `money-model.json` (CPS-001 constants, 21 vectors, negative controls)
//! - `transaction-model.json` (CPS-003 states, terminals, transitions, exhaustive matrix)
//! - `capacity-model.json` (CPS-004 14 vectors + over-limit incoming recovery)
//! - `controller-vectors.json` + `controller-multicategory-vectors.json` (CPS-006 + `econ.input.v2` hash)
//! - `reward-vectors.json` + `reward-boundary-vectors.json` (CPS-007 rewards + errors)
//! - `budget-traces.json` (CPS-007 6 traces / 22 steps)
//! - `audit-chain-vectors.json` (CPS-013 23 event hashes + 10 chain checks)
//! - `activity-vectors.json` (CPS-005 71 valid & invalid vectors)
//! - `acceptance-vectors.json` (CPS-002 34 serialized trade acceptance/replay steps)
//! - `mutual-credit-vectors.json` (CPS-002 6 scenarios / 28 steps + 6 snapshots via `LedgerKernel`)
//! - `minor-unit-vectors.json` (CPS-017 35 wire codec cases × 3 profiles)
//! - `dispute-vectors.json` (CPS-012 46 dispute decision & re-review guard vectors)
//! - `dual-control-vectors.json` (CPS-011 34 dual-control routing cases)
//! - `export-vectors.json` (CPS-014 43 export authorization & snapshot recheck vectors)
//! - `network-scope-vectors.json` (CPS-015 96 network access preflight cases)
//! - `signal-vectors.json` (CPS-010 32 velocity & reciprocal signal cases)
//! - `settlement-compatibility-vectors.json` (CPS-016 schema-23 migration & replay trace)
//! - `atomicity-vectors.json` (CPS-016 14 fail-after + 1 fail-commit rollback/retry/replay traces)

#![forbid(unsafe_code)]
#![warn(missing_docs)]

use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::fs;
use std::path::Path;

use circula_core::capacity::{
    available_capacity, check_posting_capacity, effective_limit, evaluate_capacity_profile,
    CapacityError, CapacityProfileInput, PostingOutcome, ProposalDirection,
};
use circula_core::ledger::{
    AcceptTransferRequest, LedgerConfig, LedgerError, LedgerKernel, ProposeTransferRequest,
    ReverseTransferRequest,
};
use circula_core::money::{
    add_bounded, add_checked, format_amount, parse_amount, sum_saturating, MoneyError, MAX_BALANCE,
    MAX_DECIMALS, MAX_POLICY_AMOUNT,
};
use circula_core::state::{
    account_state_for, check_member_transition, next_dispute_status, next_tx_status, AccountState,
    DisputeCommand, DisputeStatus, MemberStatus, StateError, TxCommand, TxKind, TxStatus,
    ALL_DISPUTE_COMMANDS, ALL_DISPUTE_STATUSES, ALL_MEMBER_STATUSES, ALL_TX_COMMANDS,
    ALL_TX_STATUSES,
};
use circula_core::version::{ProtocolVersion, CURRENT_PROTOCOL_VERSION};
use circula_crypto::audit::{audit_hash, verify_audit_chain, AuditEventRecord};
use circula_econ::activity::{
    score as score_activity, ActivityError, ActivityEvent, ActivityKind, ActivityPolicy,
};
use circula_econ::budget::{Budget, BudgetError};
use circula_econ::controller::{
    input_hash, step as controller_step, CategoryPolicy, CategoryState, Decision, Direction,
    Observation, Policy, Reason, Snapshot, State, Tuning,
};
use circula_econ::reward::{compute_reward, Binding, RewardError, RewardInput};
mod strict;
use serde::Serialize;
use serde_json::Value;
use sha2::{Digest, Sha256};
use std::io::Read;

/// Failure returned when any protocol vector, pinned digest, or invariant mismatches.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ConformanceError {
    /// Suite name that detected the mismatch.
    pub suite: &'static str,
    /// Human-readable description of the failure.
    pub message: String,
}

impl ConformanceError {
    fn new(suite: &'static str, message: impl Into<String>) -> Self {
        Self {
            suite,
            message: message.into(),
        }
    }
}

impl fmt::Display for ConformanceError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "[{}] {}", self.suite, self.message)
    }
}

impl std::error::Error for ConformanceError {}

/// Per-suite verification counts included in [`ConformanceReport`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct SuiteSummary {
    /// Stable suite identifier.
    pub name: &'static str,
    /// Number of verified vectors, steps, files, or matrix checks in this suite.
    pub vectors_passed: usize,
}

/// Complete machine-readable summary produced by [`run_all_suites`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct ConformanceReport {
    /// Always `"ok"` when returned in `Ok(...)`.
    pub status: &'static str,
    /// Number of protocol suites executed and passed.
    pub suites: usize,
    /// Total vectors/checks passed across all suites.
    pub vectors_passed: usize,
    /// Per-suite breakdown in execution order.
    pub suite_details: Vec<SuiteSummary>,
}

fn read_json_file(suite: &'static str, path: &Path) -> Result<Value, ConformanceError> {
    let mut raw = String::new();
    fs::File::open(path)
        .and_then(|file| {
            file.take(strict::MAX_BYTES as u64 + 1)
                .read_to_string(&mut raw)
        })
        .map_err(|e| {
            ConformanceError::new(suite, format!("failed to read {}: {e}", path.display()))
        })?;
    ensure(suite, raw.len() <= strict::MAX_BYTES, || {
        format!("{} exceeds 1 MiB", path.display())
    })?;
    strict::parse(raw).map_err(|e| {
        ConformanceError::new(suite, format!("failed to parse {}: {e}", path.display()))
    })
}

fn parse_i64_str(suite: &'static str, v: &Value, ctx: &str) -> Result<i64, ConformanceError> {
    let s = v
        .as_str()
        .ok_or_else(|| ConformanceError::new(suite, format!("{ctx}: expected decimal string")))?;
    let parsed = s
        .parse::<i64>()
        .map_err(|e| ConformanceError::new(suite, format!("{ctx}: invalid i64 {s:?}: {e}")))?;
    ensure(suite, parsed.to_string() == s, || {
        format!("{ctx}: noncanonical i64")
    })?;
    Ok(parsed)
}

fn parse_opt_i64_str(
    suite: &'static str,
    v: &Value,
    ctx: &str,
) -> Result<Option<i64>, ConformanceError> {
    if v.is_null() {
        Ok(None)
    } else {
        parse_i64_str(suite, v, ctx).map(Some)
    }
}

fn parse_i64_flex(suite: &'static str, v: &Value, ctx: &str) -> Result<i64, ConformanceError> {
    if v.is_string() {
        parse_i64_str(suite, v, ctx)
    } else {
        v.as_i64()
            .ok_or_else(|| ConformanceError::new(suite, format!("{ctx}: expected i64")))
    }
}

fn parse_u64_flex(suite: &'static str, v: &Value, ctx: &str) -> Result<u64, ConformanceError> {
    if let Some(s) = v.as_str() {
        ensure(
            suite,
            !s.starts_with('+') && (s.len() == 1 || !s.starts_with('0')),
            || format!("{ctx}: noncanonical u64"),
        )?;
        s.parse::<u64>()
            .map_err(|e| ConformanceError::new(suite, format!("{ctx}: invalid u64 {s:?}: {e}")))
    } else {
        v.as_u64()
            .ok_or_else(|| ConformanceError::new(suite, format!("{ctx}: expected u64")))
    }
}

fn ensure(
    suite: &'static str,
    cond: bool,
    msg: impl FnOnce() -> String,
) -> Result<(), ConformanceError> {
    if cond {
        Ok(())
    } else {
        Err(ConformanceError::new(suite, msg()))
    }
}

/// Verifies `interface-contract.json` version `1.0.0`, module references, and every pinned SHA-256.
pub fn verify_interface_contract(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "interface-contract";
    let doc = read_json_file(SUITE, &protocols_dir.join("interface-contract.json"))?;

    let version_str = doc["contract_version"]
        .as_str()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing contract_version"))?;
    let parsed_ver = ProtocolVersion::parse(version_str).map_err(|e| {
        ConformanceError::new(
            SUITE,
            format!("invalid contract_version {version_str:?}: {e}"),
        )
    })?;
    ensure(SUITE, parsed_ver == CURRENT_PROTOCOL_VERSION, || {
        format!("contract_version mismatch: got {parsed_ver}, expected {CURRENT_PROTOCOL_VERSION}")
    })?;

    let modules = doc["modules"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing modules array"))?;
    ensure(SUITE, !modules.is_empty(), || {
        "interface-contract.json has no modules".to_string()
    })?;

    let root = protocols_dir
        .canonicalize()
        .map_err(|e| ConformanceError::new(SUITE, e.to_string()))?;
    let mut seen_ids = BTreeSet::new();
    let mut verified_pins = 0usize;

    for module in modules {
        let mod_id = module["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "module missing string id"))?;
        ensure(SUITE, seen_ids.insert(mod_id.to_string()), || {
            format!("duplicate module id {mod_id:?}")
        })?;

        let mut referenced = BTreeSet::new();
        for group in ["models", "schemas", "vectors", "adapters", "conformance"] {
            let files = module[group].as_array().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("module {mod_id}: missing {group} array"))
            })?;
            let mut group_paths = BTreeSet::new();
            for entry in files {
                let rel = entry.as_str().ok_or_else(|| {
                    ConformanceError::new(
                        SUITE,
                        format!("module {mod_id}: non-string path in {group}"),
                    )
                })?;
                ensure(
                    SUITE,
                    !rel.contains("..")
                        && rel.split('/').all(|part| {
                            !part.is_empty()
                                && part != "."
                                && part
                                    .bytes()
                                    .all(|b| b.is_ascii_alphanumeric() || b"_.-".contains(&b))
                        }),
                    || format!("module {mod_id}: invalid path {rel}"),
                )?;
                ensure(SUITE, group_paths.insert(rel), || {
                    format!("module {mod_id}: duplicate {group} path {rel}")
                })?;
                referenced.insert(rel);
                let target = root.join(rel);
                ensure(
                    SUITE,
                    target.is_file() && target.canonicalize().is_ok_and(|p| p.starts_with(&root)),
                    || format!("module {mod_id}: missing {group} file {rel}"),
                )?;
            }
        }

        let pinned = module["pinned_sha256"].as_object().ok_or_else(|| {
            ConformanceError::new(SUITE, format!("module {mod_id}: missing pinned_sha256"))
        })?;
        ensure(
            SUITE,
            !pinned.is_empty()
                && pinned.len() == referenced.len()
                && referenced.iter().all(|path| pinned.contains_key(*path)),
            || format!("module {mod_id}: pinned_sha256 must exactly cover referenced files"),
        )?;
        for (rel, expected_val) in pinned {
            let expected_sha = expected_val.as_str().ok_or_else(|| {
                ConformanceError::new(
                    SUITE,
                    format!("module {mod_id}: non-string digest for {rel}"),
                )
            })?;
            let target = protocols_dir.join(rel);
            let mut hash = Sha256::new();
            fs::File::open(&target)
                .and_then(|mut file| std::io::copy(&mut file, &mut hash))
                .map_err(|e| {
                    ConformanceError::new(
                        SUITE,
                        format!("module {mod_id}: failed to read pinned file {rel}: {e}"),
                    )
                })?;
            let actual_sha = hex::encode(hash.finalize());
            ensure(SUITE, actual_sha == expected_sha, || {
                format!(
                    "SHA-256 mismatch for {rel} (module {mod_id}): got {actual_sha}, expected {expected_sha}"
                )
            })?;
            verified_pins += 1;
        }
    }

    Ok(verified_pins)
}

/// Verifies CPS-001 `money-model.json` constants, all 21 vectors, and negative controls.
pub fn verify_money_model(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "money-model";
    let doc = read_json_file(SUITE, &protocols_dir.join("money-model.json"))?;

    let constants = &doc["constants"];
    ensure(
        SUITE,
        parse_i64_str(SUITE, &constants["min_int64"], "min_int64")? == i64::MIN,
        || "min_int64 mismatch".to_string(),
    )?;
    ensure(
        SUITE,
        parse_i64_str(SUITE, &constants["max_int64"], "max_int64")? == i64::MAX,
        || "max_int64 mismatch".to_string(),
    )?;
    ensure(
        SUITE,
        parse_i64_str(SUITE, &constants["max_balance"], "max_balance")? == MAX_BALANCE,
        || "max_balance mismatch".to_string(),
    )?;
    ensure(
        SUITE,
        constants["max_decimals"].as_u64() == Some(u64::from(MAX_DECIMALS)),
        || "max_decimals mismatch".to_string(),
    )?;

    let vectors = doc["vectors"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing vectors array"))?;
    ensure(SUITE, vectors.len() == 21, || {
        format!("expected 21 money vectors, found {}", vectors.len())
    })?;

    for (idx, row) in vectors.iter().enumerate() {
        let input = &row["input"];
        let expected = &row["expected"];
        let op = input["op"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("vector #{idx}: missing op")))?;

        match op {
            "parse" => {
                let text = input["text"].as_str().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("vector #{idx}: missing text"))
                })?;
                let decimals = u8::try_from(input["decimals"].as_u64().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("vector #{idx}: missing decimals"))
                })?)
                .map_err(|_| ConformanceError::new(SUITE, format!("vector #{idx}: decimals u8")))?;
                let got = parse_amount(text, decimals);
                if let Some(want_val) = expected.get("value") {
                    let want = parse_i64_str(SUITE, want_val, "expected.value")?;
                    ensure(SUITE, got == Ok(want), || {
                        format!("vector #{idx} parse({text:?}, {decimals}): got {got:?}, want Ok({want})")
                    })?;
                } else {
                    let err = got.err().ok_or_else(|| {
                        ConformanceError::new(
                            SUITE,
                            format!(
                                "vector #{idx} parse({text:?}, {decimals}) unexpectedly succeeded"
                            ),
                        )
                    })?;
                    ensure(SUITE, expected["code"].as_str() == Some(err.code()), || {
                        format!("vector #{idx}: error code mismatch: got {}", err.code())
                    })?;
                    ensure(
                        SUITE,
                        expected["field"].as_str() == Some(err.field()),
                        || format!("vector #{idx}: error field mismatch: got {}", err.field()),
                    )?;
                    ensure(
                        SUITE,
                        expected["detail"].as_str() == Some(err.detail()),
                        || format!("vector #{idx}: error detail mismatch: got {}", err.detail()),
                    )?;
                }
            }
            "format" => {
                let a = parse_i64_str(SUITE, &input["a"], "input.a")?;
                let decimals = u8::try_from(input["decimals"].as_u64().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("vector #{idx}: missing decimals"))
                })?)
                .map_err(|_| ConformanceError::new(SUITE, format!("vector #{idx}: decimals u8")))?;
                let want = expected["value"].as_str().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("vector #{idx}: missing expected.value"))
                })?;
                let got = format_amount(a, decimals);
                ensure(SUITE, got == want, || {
                    format!("vector #{idx} format({a}, {decimals}): got {got:?}, want {want:?}")
                })?;
            }
            "checked" => {
                let a = parse_i64_str(SUITE, &input["a"], "input.a")?;
                let b = parse_i64_str(SUITE, &input["b"], "input.b")?;
                let want_ok = expected["ok"].as_bool().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("vector #{idx}: missing expected.ok"))
                })?;
                let want_val = parse_i64_str(SUITE, &expected["value"], "expected.value")?;
                match add_checked(a, b) {
                    Some(v) => ensure(SUITE, want_ok && v == want_val, || {
                        format!("vector #{idx} checked({a}, {b}): got Some({v}), want ({want_ok}, {want_val})")
                    })?,
                    None => ensure(SUITE, !want_ok && want_val == 0, || {
                        format!("vector #{idx} checked({a}, {b}): got None, want ({want_ok}, {want_val})")
                    })?,
                }
            }
            "bounded" => {
                let a = parse_i64_str(SUITE, &input["a"], "input.a")?;
                let b = parse_i64_str(SUITE, &input["b"], "input.b")?;
                let want_ok = expected["ok"].as_bool().ok_or_else(|| {
                    ConformanceError::new(SUITE, format!("vector #{idx}: missing expected.ok"))
                })?;
                let want_val = parse_i64_str(SUITE, &expected["value"], "expected.value")?;
                match add_bounded(a, b) {
                    Some(v) => ensure(SUITE, want_ok && v == want_val, || {
                        format!("vector #{idx} bounded({a}, {b}): got Some({v}), want ({want_ok}, {want_val})")
                    })?,
                    None => ensure(SUITE, !want_ok && want_val == 0, || {
                        format!("vector #{idx} bounded({a}, {b}): got None, want ({want_ok}, {want_val})")
                    })?,
                }
            }
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("vector #{idx}: unknown op {other:?}"),
                ));
            }
        }
    }

    // Negative controls: reject non-Go whitespace, signs, exponents, malformed dots,
    // and confirm intermediate overflow cancellation in sum_saturating.
    let neg_inputs = [
        ("\u{180E}1", 0_u8, MoneyError::NotANumber),
        ("\u{200B}1", 0, MoneyError::NotANumber),
        ("\u{FEFF}1", 0, MoneyError::NotANumber),
        ("+1", 0, MoneyError::NotANumber),
        ("1e2", 0, MoneyError::NotANumber),
        (".1", 2, MoneyError::NotANumber),
        ("1..2", 2, MoneyError::NotANumber),
    ];
    for (text, dec, want_err) in neg_inputs {
        let got = parse_amount(text, dec);
        ensure(SUITE, got == Err(want_err), || {
            format!("negative control parse({text:?}, {dec}): got {got:?}, want Err({want_err:?})")
        })?;
    }
    ensure(
        SUITE,
        sum_saturating(&[MAX_BALANCE, MAX_BALANCE, -MAX_BALANCE, -MAX_BALANCE]) == 0,
        || "sum_saturating failed intermediate overflow cancellation".to_string(),
    )?;
    ensure(
        SUITE,
        sum_saturating(&[i64::MAX, 1]) == i64::MAX && sum_saturating(&[i64::MIN, -1]) == i64::MIN,
        || "sum_saturating failed clamp boundary".to_string(),
    )?;

    Ok(vectors.len() + neg_inputs.len() + 2)
}

/// Verifies CPS-003 `transaction-model.json` states, terminals, transitions, and exhaustive invalid checks.
pub fn verify_transaction_model(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "transaction-model";
    let doc = read_json_file(SUITE, &protocols_dir.join("transaction-model.json"))?;

    let states = doc["states"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing states array"))?;
    let mut count = 0usize;
    for s in states {
        let name = s
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "non-string state"))?;
        if name == "none" {
            count += 1;
            continue;
        }
        let parsed: TxStatus = name
            .parse()
            .map_err(|e| ConformanceError::new(SUITE, format!("unknown state {name:?}: {e}")))?;
        ensure(SUITE, parsed.as_str() == name, || {
            format!("state roundtrip mismatch for {name:?}")
        })?;
        count += 1;
    }

    let terminal = doc["terminal"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing terminal array"))?;
    ensure(SUITE, terminal.len() == 4, || {
        format!("expected 4 terminal states, found {}", terminal.len())
    })?;
    let mut terminal_set = BTreeSet::new();
    for t in terminal {
        let name = t
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "non-string terminal state"))?;
        let parsed: TxStatus = name
            .parse()
            .map_err(|e| ConformanceError::new(SUITE, format!("unknown terminal {name:?}: {e}")))?;
        ensure(SUITE, parsed.is_terminal(), || {
            format!("terminal state {name:?} reported is_terminal() == false")
        })?;
        terminal_set.insert(parsed.as_str());
        count += 1;
    }
    for non_term in [TxStatus::Proposed, TxStatus::Completed, TxStatus::Disputed] {
        ensure(
            SUITE,
            !non_term.is_terminal() && !terminal_set.contains(non_term.as_str()),
            || format!("non-terminal state {non_term} misclassified"),
        )?;
    }

    let transitions = doc["transitions"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing transitions array"))?;
    ensure(SUITE, transitions.len() == 10, || {
        format!("expected 10 transitions, found {}", transitions.len())
    })?;
    for tr in transitions {
        let from_s = tr["from"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "transition missing from"))?;
        let event = tr["event"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "transition missing event"))?;
        let to_s = tr["to"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "transition missing to"))?;
        if from_s == "none" {
            ensure(SUITE, event == "propose" && to_s == "proposed", || {
                format!("unexpected none transition: {event} -> {to_s}")
            })?;
            count += 1;
            continue;
        }
        let from: TxStatus = from_s
            .parse()
            .map_err(|e| ConformanceError::new(SUITE, format!("invalid from {from_s:?}: {e}")))?;
        let want_to: TxStatus = to_s
            .parse()
            .map_err(|e| ConformanceError::new(SUITE, format!("invalid to {to_s:?}: {e}")))?;
        let cmd = match event {
            "accept" => TxCommand::Accept,
            "decline" => TxCommand::Decline,
            "withdraw" | "admin_or_departure_cancel" => TxCommand::Cancel,
            "expire" => TxCommand::Expire,
            "open_dispute" => TxCommand::OpenDispute,
            "full_reversal" | "full_upheld_reversal" => TxCommand::ReverseFull,
            "resolve_without_full_reversal" => TxCommand::CloseDispute,
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("unexpected event {other:?}"),
                ));
            }
        };
        let got = next_tx_status(from, cmd).map_err(|e| {
            ConformanceError::new(
                SUITE,
                format!("transition {from} --{event}--> {want_to}: {e}"),
            )
        })?;
        ensure(SUITE, got == want_to, || {
            format!("transition {from} --{event}--> got {got}, want {want_to}")
        })?;
        count += 1;
    }

    // Exhaustive 8x8 transaction state-command matrix verifying all 54 invalid transitions are refused.
    let mut allowed_tx = 0usize;
    for from in ALL_TX_STATUSES {
        for cmd in ALL_TX_COMMANDS {
            let expected = match (from, cmd) {
                (TxStatus::Proposed, TxCommand::Accept) => Some(TxStatus::Completed),
                (TxStatus::Proposed, TxCommand::Decline) => Some(TxStatus::Declined),
                (TxStatus::Proposed, TxCommand::Cancel) => Some(TxStatus::Cancelled),
                (TxStatus::Proposed, TxCommand::Expire) => Some(TxStatus::Expired),
                (TxStatus::Completed, TxCommand::OpenDispute) => Some(TxStatus::Disputed),
                (TxStatus::Completed, TxCommand::ReverseFull) => Some(TxStatus::Reversed),
                (TxStatus::Completed, TxCommand::ReversePartial) => Some(TxStatus::Completed),
                (TxStatus::Disputed, TxCommand::CloseDispute) => Some(TxStatus::Completed),
                (TxStatus::Disputed, TxCommand::ReverseFull) => Some(TxStatus::Reversed),
                (TxStatus::Disputed, TxCommand::ReversePartial) => Some(TxStatus::Disputed),
                _ => None,
            };
            let got = next_tx_status(from, cmd);
            match expected {
                Some(want) => {
                    ensure(SUITE, got == Ok(want), || {
                        format!("matrix {from} --{cmd}--> got {got:?}, want Ok({want})")
                    })?;
                    allowed_tx += 1;
                }
                None => {
                    ensure(
                        SUITE,
                        got == Err(StateError::InvalidTxTransition { from, cmd }),
                        || format!("matrix {from} --{cmd}--> must fail, got {got:?}"),
                    )?;
                }
            }
            count += 1;
        }
    }
    ensure(SUITE, allowed_tx == 10, || {
        format!("expected 10 allowed tx transitions, got {allowed_tx}")
    })?;

    // Exhaustive member (4x4) and dispute (5x5) state-machine checks.
    for from in ALL_MEMBER_STATUSES {
        for to in ALL_MEMBER_STATUSES {
            let allowed = matches!(
                (from, to),
                (
                    MemberStatus::Pending,
                    MemberStatus::Active | MemberStatus::Departed
                ) | (
                    MemberStatus::Active,
                    MemberStatus::Suspended | MemberStatus::Departed
                ) | (
                    MemberStatus::Suspended,
                    MemberStatus::Active | MemberStatus::Departed
                )
            );
            ensure(
                SUITE,
                check_member_transition(from, to).is_ok() == allowed,
                || format!("member transition {from} -> {to} mismatch"),
            )?;
            count += 1;
        }
    }
    ensure(
        SUITE,
        account_state_for(MemberStatus::Active) == AccountState::Active
            && account_state_for(MemberStatus::Suspended) == AccountState::Frozen
            && account_state_for(MemberStatus::Pending) == AccountState::Closed
            && account_state_for(MemberStatus::Departed) == AccountState::Closed,
        || "account_state_for mapping mismatch".to_string(),
    )?;

    for from in ALL_DISPUTE_STATUSES {
        for cmd in ALL_DISPUTE_COMMANDS {
            let expected = match (from, cmd) {
                (DisputeStatus::Open, DisputeCommand::StartReview) => {
                    Some(DisputeStatus::UnderReview)
                }
                (DisputeStatus::Open | DisputeStatus::UnderReview, DisputeCommand::Withdraw) => {
                    Some(DisputeStatus::Withdrawn)
                }
                (DisputeStatus::Open | DisputeStatus::UnderReview, DisputeCommand::Resolve) => {
                    Some(DisputeStatus::Resolved)
                }
                (DisputeStatus::Open | DisputeStatus::UnderReview, DisputeCommand::Block) => {
                    Some(DisputeStatus::PostingPending)
                }
                (DisputeStatus::PostingPending, DisputeCommand::RetryPost) => {
                    Some(DisputeStatus::Resolved)
                }
                _ => None,
            };
            let got = next_dispute_status(from, cmd);
            match expected {
                Some(want) => ensure(SUITE, got == Ok(want), || {
                    format!("dispute {from} --{cmd}--> got {got:?}, want Ok({want})")
                })?,
                None => ensure(
                    SUITE,
                    got == Err(StateError::InvalidDisputeTransition { from, cmd }),
                    || format!("dispute {from} --{cmd}--> must fail, got {got:?}"),
                )?,
            }
            count += 1;
        }
    }

    Ok(count)
}

/// Verifies CPS-004 `capacity-model.json` all 14 vectors and over-limit incoming recovery.
pub fn verify_capacity_model(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "capacity-model";
    let doc = read_json_file(SUITE, &protocols_dir.join("capacity-model.json"))?;
    let vectors = doc["vectors"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing vectors array"))?;
    ensure(SUITE, vectors.len() == 14, || {
        format!("expected 14 capacity vectors, found {}", vectors.len())
    })?;

    for row in vectors {
        let id = row["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "vector missing id"))?;
        let inp = row["input"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: missing input")))?;
        let exp = row["expected"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: missing expected")))?;
        ensure(SUITE, inp.len() == 11 && exp.len() == 5, || {
            format!("{id}: unexpected tuple arity")
        })?;

        let direction = match inp[9].as_str() {
            Some("pay") => ProposalDirection::Pay,
            Some("request") => ProposalDirection::Request,
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("{id}: invalid direction {other:?}"),
                ));
            }
        };
        let profile_in = CapacityProfileInput {
            balance: parse_i64_str(SUITE, &inp[0], "balance")?,
            payee_balance: parse_i64_str(SUITE, &inp[1], "payee_balance")?,
            default_limit: parse_i64_str(SUITE, &inp[2], "default_limit")?,
            limit_override: parse_opt_i64_str(SUITE, &inp[3], "limit_override")?,
            expiry: parse_opt_i64_str(SUITE, &inp[4], "expiry")?,
            now: parse_i64_str(SUITE, &inp[5], "now")?,
            reserved: parse_i64_str(SUITE, &inp[6], "reserved")?,
            amount: parse_i64_str(SUITE, &inp[7], "amount")?,
            request_sum: parse_i64_str(SUITE, &inp[8], "request_sum")?,
            direction,
            system: inp[10]
                .as_bool()
                .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: missing system")))?,
        };
        let out = evaluate_capacity_profile(&profile_in)
            .map_err(|e| ConformanceError::new(SUITE, format!("{id}: {e}")))?;

        let want_limit = parse_i64_str(SUITE, &exp[0], "limit")?;
        let want_avail = parse_i64_str(SUITE, &exp[1], "available")?;
        let want_need = parse_i64_str(SUITE, &exp[2], "need")?;
        let want_proposal = exp[3]
            .as_bool()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: expected.proposal")))?;
        let want_posting = match exp[4].as_str() {
            Some("allow") => PostingOutcome::Allow,
            Some("payer-bound") => PostingOutcome::PayerBound,
            Some("payee-bound") => PostingOutcome::PayeeBound,
            Some("credit") => PostingOutcome::Credit,
            other => {
                return Err(ConformanceError::new(
                    SUITE,
                    format!("{id}: invalid posting {other:?}"),
                ));
            }
        };

        ensure(
            SUITE,
            out.limit == want_limit
                && out.available == want_avail
                && out.need == want_need
                && out.proposal == want_proposal
                && out.posting == want_posting,
            || {
                format!("{id}: output mismatch: got {out:?}, want ({want_limit}, {want_avail}, {want_need}, {want_proposal}, {want_posting})")
            },
        )?;

        let lim = effective_limit(
            profile_in.default_limit,
            profile_in.limit_override,
            profile_in.expiry,
            profile_in.now,
        );
        ensure(SUITE, lim == want_limit, || {
            format!("{id}: effective_limit helper mismatch")
        })?;
        ensure(
            SUITE,
            available_capacity(profile_in.balance, lim, profile_in.reserved) == Some(want_avail),
            || format!("{id}: available_capacity helper mismatch"),
        )?;
        let post = check_posting_capacity(
            profile_in.balance,
            profile_in.payee_balance,
            lim,
            profile_in.amount,
            profile_in.system,
        );
        ensure(
            SUITE,
            post.is_ok() == (want_posting == PostingOutcome::Allow),
            || format!("{id}: check_posting_capacity mismatch"),
        )?;
    }

    // Over-limit incoming credit recovery check: over-limit payee (-150 with limit 100) can
    // receive credit, while over-limit payer cannot debit further.
    ensure(
        SUITE,
        check_posting_capacity(0, -150, 100, 25, false).is_ok(),
        || "over-limit incoming recovery must be allowed".to_string(),
    )?;
    ensure(
        SUITE,
        check_posting_capacity(-150, 0, 100, 1, false)
            == Err(CapacityError::InsufficientCredit { available: 0 }),
        || "over-limit outgoing debit must fail with available=0".to_string(),
    )?;

    Ok(vectors.len() + 2)
}

fn parse_controller_policy(suite: &'static str, v: &Value) -> Result<Policy, ConformanceError> {
    let t = &v["tuning"];
    let tuning = Tuning {
        step_cap_bp: parse_i64_flex(suite, &t["step_cap_bp"], "tuning.step_cap_bp")?,
        deadband_bp: parse_i64_flex(suite, &t["deadband_bp"], "tuning.deadband_bp")?,
        alpha_num: parse_i64_flex(suite, &t["alpha_num"], "tuning.alpha_num")?,
        alpha_den: parse_i64_flex(suite, &t["alpha_den"], "tuning.alpha_den")?,
        min_windows: i32::try_from(parse_i64_flex(
            suite,
            &t["min_windows"],
            "tuning.min_windows",
        )?)
        .map_err(|_| ConformanceError::new(suite, "tuning.min_windows out of i32 range"))?,
        min_cohort: parse_i64_flex(suite, &t["min_cohort"], "tuning.min_cohort")?,
    };
    let cats_arr = v["categories"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(suite, "policy.categories missing"))?;
    let mut categories = Vec::with_capacity(cats_arr.len());
    for c in cats_arr {
        let dir_raw = i8::try_from(parse_i64_flex(
            suite,
            &c["direction"],
            "category.direction",
        )?)
        .map_err(|_| ConformanceError::new(suite, "category.direction out of i8 range"))?;
        let direction = Direction::from_i8(dir_raw)
            .ok_or_else(|| ConformanceError::new(suite, format!("invalid direction {dir_raw}")))?;
        let guardrails = match c.get("guardrails").and_then(Value::as_array) {
            Some(arr) => arr
                .iter()
                .map(|g| {
                    g.as_str()
                        .map(ToString::to_string)
                        .ok_or_else(|| ConformanceError::new(suite, "non-string guardrail"))
                })
                .collect::<Result<Vec<_>, _>>()?,
            None => Vec::new(),
        };
        categories.push(CategoryPolicy {
            id: c["id"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(suite, "category.id missing"))?
                .to_string(),
            target_bp: parse_i64_flex(suite, &c["target_bp"], "category.target_bp")?,
            direction,
            gain_bp: parse_i64_flex(suite, &c["gain_bp"], "category.gain_bp")?,
            lower_bp: parse_i64_flex(suite, &c["lower_bp"], "category.lower_bp")?,
            upper_bp: parse_i64_flex(suite, &c["upper_bp"], "category.upper_bp")?,
            guardrails,
        });
    }
    Ok(Policy {
        version: parse_u64_flex(suite, &v["version"], "policy.version")?,
        tuning,
        categories,
    })
}

fn parse_controller_state(suite: &'static str, v: &Value) -> Result<State, ConformanceError> {
    let cats_obj = v["categories"]
        .as_object()
        .ok_or_else(|| ConformanceError::new(suite, "state.categories missing"))?;
    let mut categories = BTreeMap::new();
    for (k, cs) in cats_obj {
        categories.insert(
            k.clone(),
            CategoryState {
                weight_bp: parse_i64_flex(suite, &cs["weight_bp"], "state.weight_bp")?,
                prev_error_bp: parse_i64_flex(suite, &cs["prev_error_bp"], "state.prev_error_bp")?,
                has_prev: cs["has_prev"]
                    .as_bool()
                    .ok_or_else(|| ConformanceError::new(suite, "state.has_prev missing"))?,
                windows: i32::try_from(parse_i64_flex(suite, &cs["windows"], "state.windows")?)
                    .map_err(|_| ConformanceError::new(suite, "state.windows out of i32 range"))?,
            },
        );
    }
    Ok(State {
        policy_version: parse_u64_flex(suite, &v["policy_version"], "state.policy_version")?,
        categories,
    })
}

fn parse_controller_snapshot(suite: &'static str, v: &Value) -> Result<Snapshot, ConformanceError> {
    let mut observed = BTreeMap::new();
    if let Some(obs_map) = v.get("observed").and_then(Value::as_object) {
        for (k, o) in obs_map {
            observed.insert(
                k.clone(),
                Observation {
                    value_bp: parse_i64_flex(suite, &o["value_bp"], "observed.value_bp")?,
                    cohort: parse_i64_flex(suite, &o["cohort"], "observed.cohort")?,
                },
            );
        }
    }
    let mut breached = BTreeMap::new();
    if let Some(b_map) = v.get("breached").and_then(Value::as_object) {
        for (k, flag) in b_map {
            let b = flag
                .as_bool()
                .ok_or_else(|| ConformanceError::new(suite, "breached flag must be bool"))?;
            breached.insert(k.clone(), b);
        }
    }
    Ok(Snapshot {
        window_end: v["window_end"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "snapshot.window_end missing"))?
            .to_string(),
        observed,
        breached,
        paused: v.get("paused").and_then(Value::as_bool).unwrap_or(false),
    })
}

fn parse_controller_decision(suite: &'static str, v: &Value) -> Result<Decision, ConformanceError> {
    let reason = match v["reason"].as_str() {
        Some("moved") => Reason::Moved,
        Some("held_at_target") => Reason::HeldAtTarget,
        Some("bounded") => Reason::Bounded,
        Some("frozen_warmup") => Reason::FrozenWarmup,
        Some("frozen_small_cohort") => Reason::FrozenSmallCohort,
        Some("frozen_missing") => Reason::FrozenMissing,
        Some("increase_blocked") => Reason::IncreaseBlocked,
        other => {
            return Err(ConformanceError::new(
                suite,
                format!("unknown controller reason {other:?}"),
            ));
        }
    };
    Ok(Decision {
        id: v["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "decision.id missing"))?
            .to_string(),
        prior_bp: parse_i64_flex(suite, &v["prior_bp"], "decision.prior_bp")?,
        next_bp: parse_i64_flex(suite, &v["next_bp"], "decision.next_bp")?,
        delta_bp: parse_i64_flex(suite, &v["delta_bp"], "decision.delta_bp")?,
        reason,
        smoothed_error_bp: parse_i64_flex(
            suite,
            &v["smoothed_error_bp"],
            "decision.smoothed_error_bp",
        )?,
    })
}

/// Verifies CPS-006 `controller-vectors.json` and `controller-multicategory-vectors.json`.
pub fn verify_controller_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "controller-vectors";
    let mut total = 0usize;

    // 1. Single-category vectors (5 vectors)
    let doc1 = read_json_file(SUITE, &protocols_dir.join("controller-vectors.json"))?;
    let policy1 = parse_controller_policy(SUITE, &doc1["policy"])?;
    let prior1 = parse_controller_state(SUITE, &doc1["prior"])?;
    let vecs1 = doc1["vectors"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "controller-vectors.json missing vectors"))?;
    ensure(SUITE, vecs1.len() == 5, || {
        format!("expected 5 controller vectors, found {}", vecs1.len())
    })?;

    for row in vecs1 {
        let id = row["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "vector missing id"))?;
        let snap = parse_controller_snapshot(SUITE, &row["snapshot"])?;
        let exp = &row["expected"];

        let res = controller_step(&policy1, &prior1, &snap)
            .map_err(|e| ConformanceError::new(SUITE, format!("vector {id}: {e}")))?;
        let want_hash = exp["input_hash"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("vector {id}: missing hash")))?;
        ensure(SUITE, res.input_hash == want_hash, || {
            format!(
                "vector {id}: input_hash got {}, want {want_hash}",
                res.input_hash
            )
        })?;
        ensure(
            SUITE,
            input_hash(&policy1, &prior1, &snap) == want_hash,
            || format!("vector {id}: standalone input_hash mismatch"),
        )?;
        let want_change = parse_controller_decision(SUITE, &exp["change"])?;
        ensure(
            SUITE,
            res.decisions.len() == 1 && res.decisions[0] == want_change,
            || {
                format!(
                    "vector {id}: decision mismatch: got {:?}, want {want_change:?}",
                    res.decisions
                )
            },
        )?;
        let want_next = parse_controller_state(SUITE, &exp["next"])?;
        ensure(SUITE, res.next == want_next, || {
            format!("vector {id}: next state mismatch")
        })?;
        total += 1;
    }

    // 2. Multicategory Unicode + u64::MAX vectors (3 vectors)
    let doc2 = read_json_file(
        SUITE,
        &protocols_dir.join("controller-multicategory-vectors.json"),
    )?;
    let policy2 = parse_controller_policy(SUITE, &doc2["policy"])?;
    ensure(SUITE, policy2.version == u64::MAX, || {
        format!("expected u64::MAX policy version, got {}", policy2.version)
    })?;
    let prior2 = parse_controller_state(SUITE, &doc2["prior"])?;
    let vecs2 = doc2["vectors"].as_array().ok_or_else(|| {
        ConformanceError::new(
            SUITE,
            "controller-multicategory-vectors.json missing vectors",
        )
    })?;
    ensure(SUITE, vecs2.len() == 3, || {
        format!("expected 3 multicategory vectors, found {}", vecs2.len())
    })?;

    for row in vecs2 {
        let id = row["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "multicategory vector missing id"))?;
        let snap = parse_controller_snapshot(SUITE, &row["snapshot"])?;
        let exp = &row["expected"];

        let res = controller_step(&policy2, &prior2, &snap)
            .map_err(|e| ConformanceError::new(SUITE, format!("multicategory {id}: {e}")))?;
        let want_hash = exp["input_hash"].as_str().ok_or_else(|| {
            ConformanceError::new(SUITE, format!("multicategory {id}: missing hash"))
        })?;
        ensure(SUITE, res.input_hash == want_hash, || {
            format!(
                "multicategory {id}: input_hash got {}, want {want_hash}",
                res.input_hash
            )
        })?;
        let want_changes: Vec<Decision> = exp["changes"]
            .as_array()
            .ok_or_else(|| {
                ConformanceError::new(SUITE, format!("multicategory {id}: missing changes"))
            })?
            .iter()
            .map(|c| parse_controller_decision(SUITE, c))
            .collect::<Result<Vec<_>, _>>()?;
        ensure(SUITE, res.decisions == want_changes, || {
            format!("multicategory {id}: decisions mismatch")
        })?;
        let want_next = parse_controller_state(SUITE, &exp["next"])?;
        ensure(SUITE, res.next == want_next, || {
            format!("multicategory {id}: next state mismatch")
        })?;
        total += 1;
    }

    Ok(total)
}

fn verify_reward_file(
    suite: &'static str,
    path: &Path,
    expected_count: usize,
) -> Result<usize, ConformanceError> {
    let doc = read_json_file(suite, path)?;
    let vectors = doc["vectors"].as_array().ok_or_else(|| {
        ConformanceError::new(suite, format!("{} missing vectors", path.display()))
    })?;
    ensure(suite, vectors.len() == expected_count, || {
        format!(
            "{}: expected {expected_count} vectors, found {}",
            path.display(),
            vectors.len()
        )
    })?;

    for row in vectors {
        let id = row["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "reward vector missing id"))?;
        let inp = &row["input"];
        let exp = &row["expected"];
        let ri = RewardInput {
            base: parse_i64_flex(suite, &inp["base"], "base")?,
            weight_bp: parse_i64_flex(suite, &inp["weight_bp"], "weight_bp")?,
            privacy_bp: parse_i64_flex(suite, &inp["privacy_bp"], "privacy_bp")?,
            quality_bp: parse_i64_flex(suite, &inp["quality_bp"], "quality_bp")?,
            member_remaining: parse_i64_flex(suite, &inp["member_remaining"], "member_remaining")?,
            category_remaining: parse_i64_flex(
                suite,
                &inp["category_remaining"],
                "category_remaining",
            )?,
            budget_remaining: parse_i64_flex(suite, &inp["budget_remaining"], "budget_remaining")?,
        };
        let got = compute_reward(ri);
        if let Some(err_str) = exp.get("error").and_then(Value::as_str) {
            let want_err = match err_str {
                "input" => RewardError::Input,
                "overflow" => RewardError::Overflow,
                other => {
                    return Err(ConformanceError::new(
                        suite,
                        format!("{id}: unknown error {other:?}"),
                    ));
                }
            };
            ensure(suite, got == Err(want_err), || {
                format!("{id}: got {got:?}, want Err({want_err:?})")
            })?;
        } else {
            let res =
                got.map_err(|e| ConformanceError::new(suite, format!("{id}: unexpected err {e}")))?;
            let want_binding = match exp["binding"].as_str() {
                Some("") => Binding::None,
                Some("member") => Binding::Member,
                Some("category") => Binding::Category,
                Some("budget") => Binding::Budget,
                other => {
                    return Err(ConformanceError::new(
                        suite,
                        format!("{id}: unknown binding {other:?}"),
                    ));
                }
            };
            let want_uncapped = parse_i64_flex(suite, &exp["uncapped"], "expected.uncapped")?;
            let want_amount = parse_i64_flex(suite, &exp["amount"], "expected.amount")?;
            ensure(
                suite,
                res.uncapped == want_uncapped
                    && res.amount == want_amount
                    && res.binding == want_binding,
                || {
                    format!(
                        "{id}: got ({}, {}, {}), want ({want_uncapped}, {want_amount}, {want_binding})",
                        res.uncapped, res.amount, res.binding
                    )
                },
            )?;
        }
    }
    Ok(vectors.len())
}

/// Verifies CPS-007 `reward-vectors.json` and `reward-boundary-vectors.json`.
pub fn verify_reward_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "reward-vectors";
    let a = verify_reward_file(SUITE, &protocols_dir.join("reward-vectors.json"), 5)?;
    let b = verify_reward_file(
        SUITE,
        &protocols_dir.join("reward-boundary-vectors.json"),
        6,
    )?;
    Ok(a + b)
}

/// Verifies CPS-007 `budget-traces.json` (all 6 traces / 22 steps).
pub fn verify_budget_traces(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "budget-traces";
    let doc = read_json_file(SUITE, &protocols_dir.join("budget-traces.json"))?;
    let traces = doc["traces"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing traces array"))?;
    ensure(SUITE, traces.len() == 6, || {
        format!("expected 6 budget traces, found {}", traces.len())
    })?;

    let mut total_steps = 0usize;
    for trace in traces {
        let id = trace["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "trace missing id"))?;
        let init = trace["initial"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: missing initial")))?;
        ensure(SUITE, init.len() == 3, || {
            format!("{id}: initial must have 3 elements")
        })?;
        let mut budget = Budget {
            limit: parse_i64_flex(SUITE, &init[0], "initial.limit")?,
            committed: parse_i64_flex(SUITE, &init[1], "initial.committed")?,
            spent: parse_i64_flex(SUITE, &init[2], "initial.spent")?,
        };

        let steps = trace["steps"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: missing steps")))?;
        for (step_idx, step) in steps.iter().enumerate() {
            let tuple = step.as_array().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{id} step {step_idx}: expected tuple"))
            })?;
            ensure(SUITE, tuple.len() == 6, || {
                format!("{id} step {step_idx}: expected 6 elements")
            })?;
            let op = tuple[0].as_str().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{id} step {step_idx}: missing op"))
            })?;
            let arg = parse_i64_flex(SUITE, &tuple[1], "step.arg")?;
            let want_outcome = tuple[2].as_str().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{id} step {step_idx}: missing outcome"))
            })?;
            let want_state = tuple[3].as_array().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{id} step {step_idx}: missing state"))
            })?;
            let want_valid = tuple[4].as_bool().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{id} step {step_idx}: missing valid"))
            })?;
            let want_rem = parse_i64_flex(SUITE, &tuple[5], "step.remaining")?;

            let res = match op {
                "reserve" => budget.reserve(arg),
                "settle" => budget.settle(arg),
                "release" => budget.release(arg),
                other => {
                    return Err(ConformanceError::new(
                        SUITE,
                        format!("{id} step {step_idx}: unknown op {other:?}"),
                    ));
                }
            };
            let outcome_ok = match want_outcome {
                "ok" => res == Ok(()),
                "input" => res == Err(BudgetError::Input),
                "exhausted" => res == Err(BudgetError::Exhausted),
                "state" => res == Err(BudgetError::State),
                other => {
                    return Err(ConformanceError::new(
                        SUITE,
                        format!("{id} step {step_idx}: unknown outcome {other:?}"),
                    ));
                }
            };
            ensure(SUITE, outcome_ok, || {
                format!("{id} step {step_idx}: got {res:?}, want {want_outcome}")
            })?;
            let expected_budget = Budget {
                limit: parse_i64_flex(SUITE, &want_state[0], "want.limit")?,
                committed: parse_i64_flex(SUITE, &want_state[1], "want.committed")?,
                spent: parse_i64_flex(SUITE, &want_state[2], "want.spent")?,
            };
            ensure(SUITE, budget == expected_budget, || {
                format!("{id} step {step_idx}: budget got {budget:?}, want {expected_budget:?}")
            })?;
            ensure(SUITE, budget.is_valid() == want_valid, || {
                format!("{id} step {step_idx}: is_valid mismatch")
            })?;
            ensure(SUITE, budget.remaining() == want_rem, || {
                format!(
                    "{id} step {step_idx}: remaining got {}, want {want_rem}",
                    budget.remaining()
                )
            })?;
            total_steps += 1;
        }
    }
    ensure(SUITE, total_steps == 22, || {
        format!("expected 22 budget steps, got {total_steps}")
    })?;
    Ok(total_steps)
}

fn parse_audit_event(suite: &'static str, v: &Value) -> Result<AuditEventRecord, ConformanceError> {
    let get_str = |key: &str| -> Result<String, ConformanceError> {
        v.get(key)
            .and_then(Value::as_str)
            .map(ToString::to_string)
            .ok_or_else(|| {
                ConformanceError::new(suite, format!("audit event missing string {key}"))
            })
    };
    let subject_ids = v["subject_ids"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(suite, "audit event missing subject_ids"))?
        .iter()
        .map(|s| {
            s.as_str()
                .map(ToString::to_string)
                .ok_or_else(|| ConformanceError::new(suite, "non-string subject_id"))
        })
        .collect::<Result<Vec<_>, _>>()?;

    Ok(AuditEventRecord {
        prev_hash: get_str("prev_hash")?,
        id: get_str("id")?,
        network_id: get_str("network_id")?,
        seq: parse_i64_flex(suite, &v["seq"], "audit.seq")?,
        occurred_at_ms: parse_i64_flex(
            suite,
            &v["occurred_at_unix_ms"],
            "audit.occurred_at_unix_ms",
        )?,
        actor_type: get_str("actor_type")?,
        actor_id: get_str("actor_id")?,
        action: get_str("action")?,
        target_type: get_str("target_type")?,
        target_id: get_str("target_id")?,
        request_id: get_str("request_id")?,
        idem_ref: get_str("idem_ref")?,
        summary_before: get_str("summary_before")?,
        summary_after: get_str("summary_after")?,
        reason: get_str("reason")?,
        subject_ids,
        hash: v
            .get("hash")
            .and_then(Value::as_str)
            .unwrap_or_default()
            .to_string(),
    })
}

/// Verifies CPS-013 `audit-chain-vectors.json` (23 fixed event hashes + 10 chain checks).
pub fn verify_audit_chain_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "audit-chain-vectors";
    let doc = read_json_file(SUITE, &protocols_dir.join("audit-chain-vectors.json"))?;

    let vectors = doc["vectors"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing vectors array"))?;
    ensure(SUITE, vectors.len() == 23, || {
        format!("expected 23 audit event vectors, found {}", vectors.len())
    })?;

    for row in vectors {
        let id = row["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "vector missing id"))?;
        let ev = parse_audit_event(SUITE, &row["input"])?;
        let orig_subjects = ev.subject_ids.clone();
        let want_hash = row["expected"]["hash"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: missing expected.hash")))?;
        let got_hash = audit_hash(&ev);
        ensure(SUITE, got_hash == want_hash, || {
            format!("event {id}: hash got {got_hash}, want {want_hash}")
        })?;
        ensure(SUITE, ev.subject_ids == orig_subjects, || {
            format!("event {id}: audit_hash mutated subject_ids")
        })?;

        // Subject order invariance check
        let mut rev = ev.clone();
        rev.subject_ids.reverse();
        ensure(SUITE, audit_hash(&rev) == want_hash, || {
            format!("event {id}: subject_ids order changed hash")
        })?;
    }

    let chains = doc["chains"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing chains array"))?;
    ensure(SUITE, chains.len() == 10, || {
        format!("expected 10 audit chains, found {}", chains.len())
    })?;

    for chain in chains {
        let id = chain["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "chain missing id"))?;
        let events: Vec<AuditEventRecord> = chain["events"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("chain {id}: missing events")))?
            .iter()
            .map(|e| parse_audit_event(SUITE, e))
            .collect::<Result<Vec<_>, _>>()?;
        let head = if chain["head"].is_null() {
            None
        } else {
            let seq = parse_i64_flex(SUITE, &chain["head"]["seq"], "head.seq")?;
            let hash = chain["head"]["hash"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(SUITE, format!("chain {id}: head.hash")))?;
            Some((seq, hash))
        };
        let want_ok = chain["expected_ok"]
            .as_bool()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("chain {id}: expected_ok")))?;
        let want_findings: Vec<String> = chain["expected_findings"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("chain {id}: expected_findings")))?
            .iter()
            .map(|f| {
                f.as_str()
                    .map(ToString::to_string)
                    .ok_or_else(|| ConformanceError::new(SUITE, "non-string finding"))
            })
            .collect::<Result<Vec<_>, _>>()?;

        let report = verify_audit_chain(&events, head);
        let got_findings: Vec<String> = report.findings.iter().map(ToString::to_string).collect();
        ensure(SUITE, report.is_valid() == want_ok, || {
            format!(
                "chain {id}: valid got {}, want {want_ok} (findings: {got_findings:?})",
                report.is_valid()
            )
        })?;
        ensure(SUITE, got_findings == want_findings, || {
            format!("chain {id}: findings got {got_findings:?}, want {want_findings:?}")
        })?;
    }

    Ok(vectors.len() + chains.len())
}

/// Verifies CPS-005 `activity-vectors.json` (all 71 valid & invalid vectors).
pub fn verify_activity_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "activity-vectors";
    let doc = read_json_file(SUITE, &protocols_dir.join("activity-vectors.json"))?;
    let vectors = doc["vectors"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing vectors array"))?;
    ensure(SUITE, vectors.len() == 71, || {
        format!("expected 71 activity vectors, found {}", vectors.len())
    })?;

    for row in vectors {
        let id = row["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "vector missing id"))?;
        let inp = &row["input"];
        let exp = &row["expected"];
        let p = &inp["policy"];
        let policy = ActivityPolicy {
            version: p["version"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: policy.version")))?
                .to_string(),
            listing_weight: parse_i64_flex(SUITE, &p["listing_weight"], "listing_weight")?,
            trade_weight: parse_i64_flex(SUITE, &p["trade_weight"], "trade_weight")?,
            new_counterparty_bonus: parse_i64_flex(
                SUITE,
                &p["new_counterparty_bonus"],
                "new_counterparty_bonus",
            )?,
            unique_item_bonus: parse_i64_flex(SUITE, &p["unique_item_bonus"], "unique_item_bonus")?,
            repeat_decay_num: parse_i64_flex(SUITE, &p["repeat_decay_num"], "repeat_decay_num")?,
            repeat_decay_den: parse_i64_flex(SUITE, &p["repeat_decay_den"], "repeat_decay_den")?,
            max_repeats_counted: parse_i64_flex(
                SUITE,
                &p["max_repeats_counted"],
                "max_repeats_counted",
            )?,
            max_listings_counted: parse_i64_flex(
                SUITE,
                &p["max_listings_counted"],
                "max_listings_counted",
            )?,
        };
        let member = inp["member"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: member")))?;
        let raw_events = inp["events"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{id}: events")))?;

        // Check policy validation first (matches Go & circula-econ precedence), then parse event kinds.
        let result = match policy.validate() {
            Err(pe) => Err(ActivityError::InvalidPolicy(pe)),
            Ok(()) => {
                let mut parsed_events = Vec::with_capacity(raw_events.len());
                let mut kind_err = None;
                for (ev_idx, ev) in raw_events.iter().enumerate() {
                    let kind_str = ev["kind"].as_str().ok_or_else(|| {
                        ConformanceError::new(SUITE, format!("{id}: event {ev_idx} kind"))
                    })?;
                    let kind = match kind_str {
                        "listing" => ActivityKind::Listing,
                        "purchase" => ActivityKind::Purchase,
                        "sale" => ActivityKind::Sale,
                        _ => {
                            kind_err = Some(ActivityError::InvalidEvent {
                                index: Some(ev_idx),
                                reason: "unknown activity kind",
                            });
                            break;
                        }
                    };
                    parsed_events.push(ActivityEvent {
                        kind,
                        member: ev["member"]
                            .as_str()
                            .ok_or_else(|| ConformanceError::new(SUITE, "event.member"))?
                            .to_string(),
                        counterparty: ev["counterparty"]
                            .as_str()
                            .ok_or_else(|| ConformanceError::new(SUITE, "event.counterparty"))?
                            .to_string(),
                        item: ev["item"]
                            .as_str()
                            .ok_or_else(|| ConformanceError::new(SUITE, "event.item"))?
                            .to_string(),
                    });
                }
                match kind_err {
                    Some(err) => Err(err),
                    None => score_activity(&policy, member, &parsed_events),
                }
            }
        };

        if let Some(err_kind) = exp.get("error").and_then(Value::as_str) {
            match err_kind {
                "policy" => match result {
                    Err(ActivityError::InvalidPolicy(pe)) => {
                        let want_field = exp["field"].as_str().ok_or_else(|| {
                            ConformanceError::new(SUITE, format!("{id}: expected.field"))
                        })?;
                        let want_reason = exp["reason"].as_str().ok_or_else(|| {
                            ConformanceError::new(SUITE, format!("{id}: expected.reason"))
                        })?;
                        ensure(
                            SUITE,
                            pe.field == want_field && pe.reason == want_reason,
                            || {
                                format!(
                                    "{id}: policy err got ({}, {}), want ({want_field}, {want_reason})",
                                    pe.field, pe.reason
                                )
                            },
                        )?;
                    }
                    other => {
                        return Err(ConformanceError::new(
                            SUITE,
                            format!("{id}: expected InvalidPolicy, got {other:?}"),
                        ));
                    }
                },
                "invalid_event" => {
                    ensure(
                        SUITE,
                        matches!(result, Err(ActivityError::InvalidEvent { .. })),
                        || format!("{id}: expected InvalidEvent, got {result:?}"),
                    )?;
                }
                "overflow" => {
                    ensure(SUITE, result == Err(ActivityError::Overflow), || {
                        format!("{id}: expected Overflow, got {result:?}")
                    })?;
                }
                other => {
                    return Err(ConformanceError::new(
                        SUITE,
                        format!("{id}: unknown error {other:?}"),
                    ));
                }
            }
        } else {
            let b = result
                .map_err(|e| ConformanceError::new(SUITE, format!("{id}: unexpected err {e}")))?;
            let want = &exp["breakdown"];
            let check_field = |name: &str, got: i64| -> Result<(), ConformanceError> {
                let expected = parse_i64_flex(SUITE, &want[name], name)?;
                ensure(SUITE, got == expected, || {
                    format!("{id}: breakdown.{name} got {got}, want {expected}")
                })
            };
            ensure(
                SUITE,
                Some(b.policy_version.as_str()) == want["policy_version"].as_str(),
                || format!("{id}: policy_version mismatch"),
            )?;
            check_field("listings", b.listings)?;
            check_field("capped_listings", b.capped_listings)?;
            check_field("listing_points", b.listing_points)?;
            check_field("trades", b.trades)?;
            check_field("trade_points", b.trade_points)?;
            check_field("repeat_trades", b.repeat_trades)?;
            check_field("capped_trades", b.capped_trades)?;
            check_field("decayed_points", b.decayed_points)?;
            check_field("unique_counterparties", b.unique_counterparties)?;
            check_field("counterparty_bonus", b.counterparty_bonus)?;
            check_field("unique_items", b.unique_items)?;
            check_field("item_bonus", b.item_bonus)?;
            check_field("self_trades_rejected", b.self_trades_rejected)?;
            check_field("ignored_events", b.ignored_events)?;
            check_field("total", b.total)?;

            // Accounting identities
            ensure(
                SUITE,
                b.total == b.listing_points + b.trade_points + b.counterparty_bonus + b.item_bonus
                    && b.trade_points + b.decayed_points == b.trades * policy.trade_weight
                    && b.trades == b.unique_counterparties + b.repeat_trades + b.capped_trades,
                || format!("{id}: activity accounting identity violated"),
            )?;
        }
    }

    Ok(vectors.len())
}

fn map_ledger_error(err: &LedgerError) -> &'static str {
    match err {
        LedgerError::IdempotencyKeyRequired => "key_required",
        LedgerError::IdempotencyKeyReused => "key_reused",
        LedgerError::AccountNotFound(_) | LedgerError::TransactionNotFound(_) => "not_found",
        LedgerError::SelfTransfer => "self_transfer",
        LedgerError::InsufficientCredit { .. } => "insufficient_credit",
        LedgerError::BalanceBoundExceeded => "balance_bound",
        LedgerError::InvalidState(_) | LedgerError::ReversalNotAllowed(_) => "invalid_state",
        LedgerError::InvalidReversalAmount { .. } | LedgerError::Validation(_) => "invalid_amount",
        _ => "other",
    }
}

fn verify_snapshot_invariants(
    suite: &'static str,
    snap: &Value,
) -> Result<(bool, Vec<String>), ConformanceError> {
    let default_limit =
        parse_i64_str(suite, &snap["default_credit_limit"], "default_credit_limit")?;
    let accounts_arr = snap["accounts"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(suite, "snapshot missing accounts"))?;
    let txs_arr = snap["transactions"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(suite, "snapshot missing transactions"))?;
    let entries_arr = snap["entries"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(suite, "snapshot missing entries"))?;

    struct SnapAcc {
        id: String,
        is_system: bool,
        balance: i64,
        limit_override: Option<i64>,
        limit_override_until_ms: Option<i64>,
    }
    struct SnapEntry {
        id: String,
        tx_id: String,
        account_id: String,
        amount: i64,
        ledger_seq: i64,
        posted_at_ms: i64,
    }

    let mut accounts = Vec::with_capacity(accounts_arr.len());
    let mut entry_sum_by_acc: BTreeMap<String, i128> = BTreeMap::new();
    let mut entries_by_acc: BTreeMap<String, Vec<usize>> = BTreeMap::new();
    for a in accounts_arr {
        let id = a["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "account missing id"))?
            .to_string();
        let acc = SnapAcc {
            id: id.clone(),
            is_system: a["is_system"]
                .as_bool()
                .ok_or_else(|| ConformanceError::new(suite, "account.is_system"))?,
            balance: parse_i64_str(suite, &a["balance"], "account.balance")?,
            limit_override: parse_opt_i64_str(suite, &a["limit_override"], "limit_override")?,
            limit_override_until_ms: if a["limit_override_until_ms"].is_null() {
                None
            } else {
                Some(parse_i64_flex(
                    suite,
                    &a["limit_override_until_ms"],
                    "limit_override_until_ms",
                )?)
            },
        };
        entry_sum_by_acc.insert(id.clone(), 0);
        entries_by_acc.insert(id, Vec::new());
        accounts.push(acc);
    }

    let mut entries = Vec::with_capacity(entries_arr.len());
    let mut entries_by_tx: BTreeMap<String, Vec<usize>> = BTreeMap::new();
    for e in entries_arr {
        let idx = entries.len();
        let ent = SnapEntry {
            id: e["id"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(suite, "entry.id"))?
                .to_string(),
            tx_id: e["tx_id"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(suite, "entry.tx_id"))?
                .to_string(),
            account_id: e["account_id"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(suite, "entry.account_id"))?
                .to_string(),
            amount: parse_i64_str(suite, &e["amount"], "entry.amount")?,
            ledger_seq: parse_i64_flex(suite, &e["ledger_seq"], "entry.ledger_seq")?,
            posted_at_ms: parse_i64_flex(suite, &e["posted_at_ms"], "entry.posted_at_ms")?,
        };
        *entry_sum_by_acc.entry(ent.account_id.clone()).or_insert(0) += i128::from(ent.amount);
        entries_by_tx
            .entry(ent.tx_id.clone())
            .or_default()
            .push(idx);
        entries_by_acc
            .entry(ent.account_id.clone())
            .or_default()
            .push(idx);
        entries.push(ent);
    }

    let mut findings = Vec::new();

    // LED-3: cached balance == exact sum of entries
    for a in &accounts {
        let summed = entry_sum_by_acc.get(&a.id).copied().unwrap_or(0);
        if i128::from(a.balance) != summed {
            findings.push(format!(
                "account {} cached balance {} != sum of entries {}",
                a.id, a.balance, summed
            ));
        }
    }

    // LED-1: posted tx entry count & sum
    for tx in txs_arr {
        let tx_id = tx["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "tx.id"))?;
        let status: TxStatus = tx["status"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "tx.status"))?
            .parse()
            .map_err(|e| ConformanceError::new(suite, format!("tx.status: {e}")))?;
        let empty = Vec::new();
        let idxs = entries_by_tx.get(tx_id).unwrap_or(&empty);
        if status.is_posted() {
            if idxs.len() != 2 {
                findings.push(format!(
                    "transaction {tx_id} has {} entries (expected 2)",
                    idxs.len()
                ));
            }
            let sum: i128 = idxs.iter().map(|&i| i128::from(entries[i].amount)).sum();
            if sum != 0 {
                findings.push(format!("transaction {tx_id} entry sum {sum} != 0"));
            }
        }
    }

    // LED-1: network totals == 0
    let total_bal: i128 = accounts.iter().map(|a| i128::from(a.balance)).sum();
    let total_ent: i128 = entries.iter().map(|e| i128::from(e.amount)).sum();
    if total_bal != 0 || total_ent != 0 {
        findings.push(format!(
            "network totals not zero: balances {total_bal}, entries {total_ent}"
        ));
    }

    // LED-2 / DOM-020: reversal totals
    let mut rev_sum_by_orig: BTreeMap<String, i128> = BTreeMap::new();
    for tx in txs_arr {
        let kind = tx["kind"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "tx.kind"))?;
        let status: TxStatus = tx["status"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "tx.status"))?
            .parse()
            .map_err(|e| ConformanceError::new(suite, format!("tx.status: {e}")))?;
        if kind == TxKind::Reversal.as_str() && status == TxStatus::Completed {
            let orig_id = tx["original_tx_id"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(suite, "tx.original_tx_id"))?;
            let amt = parse_i64_str(suite, &tx["amount"], "tx.amount")?;
            *rev_sum_by_orig.entry(orig_id.to_string()).or_insert(0) += i128::from(amt);
        }
    }
    for tx in txs_arr {
        let kind = tx["kind"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(suite, "tx.kind"))?;
        if kind != TxKind::Reversal.as_str() {
            let tx_id = tx["id"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(suite, "tx.id"))?;
            let rev_tot = parse_i64_str(suite, &tx["reversed_total"], "tx.reversed_total")?;
            let actual_rev = rev_sum_by_orig.get(tx_id).copied().unwrap_or(0);
            if i128::from(rev_tot) != actual_rev {
                findings.push(format!(
                    "transaction {tx_id} reversed_total {rev_tot} != sum of completed reversals {actual_rev}"
                ));
            }
        }
    }

    // LED-5: historical forward debit limit check using circula_core::capacity::effective_limit
    for a in &accounts {
        let mut idxs = entries_by_acc.get(&a.id).cloned().unwrap_or_default();
        idxs.sort_by(|&i, &j| {
            entries[i]
                .ledger_seq
                .cmp(&entries[j].ledger_seq)
                .then_with(|| entries[i].id.cmp(&entries[j].id))
        });
        let mut bal: i128 = 0;
        for idx in idxs {
            let e = &entries[idx];
            let nxt = bal + i128::from(e.amount);
            bal = nxt;
            if e.amount < 0 && !a.is_system {
                let eff_lim = effective_limit(
                    default_limit,
                    a.limit_override,
                    a.limit_override_until_ms,
                    e.posted_at_ms,
                );
                if nxt < -i128::from(eff_lim) {
                    findings.push(format!(
                        "entry {} historical credit check: debit leaves account {} at {} below its then-effective limit {}",
                        e.id, a.id, nxt, eff_lim
                    ));
                }
            }
        }
    }

    Ok((findings.is_empty(), findings))
}

/// Verifies CPS-002 `mutual-credit-vectors.json` (6 scenarios / 28 steps + 6 snapshots via `LedgerKernel`).
pub fn verify_mutual_credit_vectors(protocols_dir: &Path) -> Result<usize, ConformanceError> {
    const SUITE: &str = "mutual-credit-vectors";
    let doc = read_json_file(SUITE, &protocols_dir.join("mutual-credit-vectors.json"))?;

    let scenarios = doc["scenarios"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing scenarios array"))?;
    ensure(SUITE, scenarios.len() == 6, || {
        format!(
            "expected 6 mutual-credit scenarios, found {}",
            scenarios.len()
        )
    })?;

    let mut total_steps = 0usize;
    for sc in scenarios {
        let sc_id = sc["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "scenario missing id"))?;
        let default_limit =
            parse_i64_str(SUITE, &sc["default_credit_limit"], "default_credit_limit")?;
        let mut kernel = LedgerKernel::new(LedgerConfig {
            default_credit_limit: default_limit,
            decimals: 0,
            max_tx_amount: None,
        })
        .map_err(|e| ConformanceError::new(SUITE, format!("{sc_id}: init kernel: {e}")))?;

        let accounts_arr = sc["accounts"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{sc_id}: missing accounts")))?;

        let mut initial_balances: Vec<(String, i64)> = Vec::new();
        let mut target_overrides: Vec<(String, Option<i64>, Option<i64>)> = Vec::new();
        for a in accounts_arr {
            let aid = a["id"]
                .as_str()
                .ok_or_else(|| ConformanceError::new(SUITE, format!("{sc_id}: account.id")))?
                .to_string();
            let is_system = a["is_system"].as_bool().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{sc_id}: account.is_system"))
            })?;
            let bal = parse_i64_str(SUITE, &a["balance"], "account.balance")?;
            let ovr = parse_opt_i64_str(SUITE, &a["limit_override"], "account.limit_override")?;
            let until = if a["limit_override_until_ms"].is_null() {
                None
            } else {
                Some(parse_i64_flex(
                    SUITE,
                    &a["limit_override_until_ms"],
                    "account.limit_override_until_ms",
                )?)
            };
            kernel
                .create_account(&aid, is_system, AccountState::Active)
                .map_err(|e| {
                    ConformanceError::new(SUITE, format!("{sc_id}: create_account: {e}"))
                })?;
            if !is_system {
                kernel
                    .set_limit_override(&aid, Some(MAX_POLICY_AMOUNT), None)
                    .map_err(|e| {
                        ConformanceError::new(SUITE, format!("{sc_id}: seed override: {e}"))
                    })?;
            }
            initial_balances.push((aid.clone(), bal));
            target_overrides.push((aid, ovr, until));
        }

        // Seed opening zero-sum balances through LedgerKernel directly.
        let mut debtors: Vec<(String, i64)> = initial_balances
            .iter()
            .filter(|(_, b)| *b < 0)
            .map(|(id, b)| (id.clone(), -*b))
            .collect();
        let mut creditors: Vec<(String, i64)> = initial_balances
            .iter()
            .filter(|(_, b)| *b > 0)
            .cloned()
            .collect();
        let mut seed_seq = 0usize;
        let mut di = 0usize;
        let mut ci = 0usize;
        while di < debtors.len() && ci < creditors.len() {
            let amt = debtors[di].1.min(creditors[ci].1);
            if amt > 0 {
                seed_seq += 1;
                let payer = debtors[di].0.clone();
                let payee = creditors[ci].0.clone();
                let prop = kernel
                    .propose_transfer(ProposeTransferRequest {
                        proposer_account_id: payer.clone(),
                        payer_account_id: payer,
                        payee_account_id: payee.clone(),
                        amount: amt,
                        idempotency_key: format!("__seed_p_{seed_seq}"),
                        now: 0,
                        expires_at: None,
                        note: None,
                    })
                    .map_err(|e| {
                        ConformanceError::new(SUITE, format!("{sc_id}: seed propose: {e}"))
                    })?;
                kernel
                    .accept_transfer(AcceptTransferRequest {
                        tx_id: prop.id,
                        actor_account_id: payee,
                        idempotency_key: format!("__seed_a_{seed_seq}"),
                        now: 0,
                    })
                    .map_err(|e| {
                        ConformanceError::new(SUITE, format!("{sc_id}: seed accept: {e}"))
                    })?;
                debtors[di].1 -= amt;
                creditors[ci].1 -= amt;
            }
            if debtors[di].1 == 0 {
                di += 1;
            }
            if creditors[ci].1 == 0 {
                ci += 1;
            }
        }
        for (aid, ovr, until) in target_overrides {
            kernel.set_limit_override(&aid, ovr, until).map_err(|e| {
                ConformanceError::new(SUITE, format!("{sc_id}: restore override: {e}"))
            })?;
        }
        for (aid, want_bal) in &initial_balances {
            let got_bal = kernel
                .account(aid)
                .ok_or_else(|| ConformanceError::new(SUITE, format!("{sc_id}: missing {aid}")))?
                .balance;
            ensure(SUITE, got_bal == *want_bal, || {
                format!("{sc_id}: seeded balance mismatch on {aid}: got {got_bal}, want {want_bal}")
            })?;
        }
        ensure(SUITE, kernel.verify_ledger().ok, || {
            format!("{sc_id}: initial seeded ledger failed verify_ledger")
        })?;

        let mut tx_id_map: BTreeMap<String, String> = BTreeMap::new();
        let steps = sc["steps"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{sc_id}: missing steps")))?;

        for (step_idx, step) in steps.iter().enumerate() {
            let op = step["op"].as_str().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: op"))
            })?;
            let actor = step["actor"].as_str().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: actor"))
            })?;
            let now_ms = parse_i64_flex(SUITE, &step["now_ms"], "step.now_ms")?;
            let idem_key = step["idempotency_key"].as_str().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: idempotency_key"))
            })?;
            let vec_tx_id = step["tx_id"].as_str().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: tx_id"))
            })?;
            let amount = parse_i64_str(SUITE, &step["amount"], "step.amount")?;
            let exp = &step["expected"];
            let want_ok = exp["ok"].as_bool().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: expected.ok"))
            })?;

            let seq_before = kernel.ledger_seq();
            match op {
                "post_trade" => {
                    let payer = step["payer"].as_str().ok_or_else(|| {
                        ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: payer"))
                    })?;
                    let payee = step["payee"].as_str().ok_or_else(|| {
                        ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: payee"))
                    })?;
                    let prop_res = kernel.propose_transfer(ProposeTransferRequest {
                        proposer_account_id: payer.to_string(),
                        payer_account_id: payer.to_string(),
                        payee_account_id: payee.to_string(),
                        amount,
                        idempotency_key: idem_key.to_string(),
                        now: now_ms,
                        expires_at: None,
                        note: None,
                    });
                    let step_res = match prop_res {
                        Err(e) => Err(e),
                        Ok(prop) => {
                            let acc_res = kernel.accept_transfer(AcceptTransferRequest {
                                tx_id: prop.id.clone(),
                                actor_account_id: payee.to_string(),
                                idempotency_key: idem_key.to_string(),
                                now: now_ms,
                            });
                            if acc_res.is_err() && prop.status == TxStatus::Proposed {
                                let _ = kernel.cancel_transfer(&prop.id, payer);
                            }
                            acc_res
                        }
                    };
                    match step_res {
                        Ok(tx) => {
                            ensure(SUITE, want_ok, || {
                                format!("{sc_id} step {step_idx}: unexpectedly succeeded")
                            })?;
                            let replayed = kernel.ledger_seq() == seq_before;
                            let want_replayed = exp["replayed"]
                                .as_bool()
                                .ok_or_else(|| ConformanceError::new(SUITE, "expected.replayed"))?;
                            ensure(SUITE, replayed == want_replayed, || {
                                format!(
                                    "{sc_id} step {step_idx}: replayed got {replayed}, want {want_replayed}"
                                )
                            })?;
                            ensure(
                                SUITE,
                                Some(tx.status.as_str()) == exp["tx_status"].as_str(),
                                || format!("{sc_id} step {step_idx}: tx_status mismatch"),
                            )?;
                            tx_id_map.insert(vec_tx_id.to_string(), tx.id);
                        }
                        Err(e) => {
                            ensure(SUITE, !want_ok, || {
                                format!("{sc_id} step {step_idx}: unexpected error {e}")
                            })?;
                            let got_code = map_ledger_error(&e);
                            let want_code = exp["error"]
                                .as_str()
                                .ok_or_else(|| ConformanceError::new(SUITE, "expected.error"))?;
                            ensure(SUITE, got_code == want_code, || {
                                format!(
                                    "{sc_id} step {step_idx}: error got {got_code} ({e}), want {want_code}"
                                )
                            })?;
                        }
                    }
                }
                "reverse" => {
                    let orig_vec_id = step["original_tx_id"].as_str().ok_or_else(|| {
                        ConformanceError::new(
                            SUITE,
                            format!("{sc_id} step {step_idx}: original_tx_id"),
                        )
                    })?;
                    let orig_kernel_id = tx_id_map
                        .get(orig_vec_id)
                        .cloned()
                        .unwrap_or_else(|| orig_vec_id.to_string());
                    let rev_res = kernel.reverse_transfer(ReverseTransferRequest {
                        original_tx_id: orig_kernel_id.clone(),
                        amount: Some(amount),
                        reason: format!("conformance reversal {sc_id}#{step_idx}"),
                        actor_id: actor.to_string(),
                        idempotency_key: idem_key.to_string(),
                        now: now_ms,
                    });
                    match rev_res {
                        Ok(rev_tx) => {
                            ensure(SUITE, want_ok, || {
                                format!("{sc_id} step {step_idx}: reverse unexpectedly succeeded")
                            })?;
                            let replayed = kernel.ledger_seq() == seq_before;
                            let want_replayed = exp["replayed"]
                                .as_bool()
                                .ok_or_else(|| ConformanceError::new(SUITE, "expected.replayed"))?;
                            ensure(SUITE, replayed == want_replayed, || {
                                format!("{sc_id} step {step_idx}: reverse replayed mismatch")
                            })?;
                            ensure(
                                SUITE,
                                Some(rev_tx.status.as_str()) == exp["tx_status"].as_str(),
                                || format!("{sc_id} step {step_idx}: reverse tx_status mismatch"),
                            )?;
                            let orig = kernel.transaction(&orig_kernel_id).ok_or_else(|| {
                                ConformanceError::new(SUITE, "missing original tx")
                            })?;
                            ensure(
                                SUITE,
                                Some(orig.status.as_str()) == exp["original_status"].as_str(),
                                || {
                                    format!(
                                        "{sc_id} step {step_idx}: original_status got {}, want {:?}",
                                        orig.status, exp["original_status"]
                                    )
                                },
                            )?;
                            let want_rev_total = parse_i64_str(
                                SUITE,
                                &exp["original_reversed_total"],
                                "original_reversed_total",
                            )?;
                            ensure(SUITE, orig.reversed_total == want_rev_total, || {
                                format!(
                                    "{sc_id} step {step_idx}: original_reversed_total got {}, want {want_rev_total}",
                                    orig.reversed_total
                                )
                            })?;
                            tx_id_map.insert(vec_tx_id.to_string(), rev_tx.id);
                        }
                        Err(e) => {
                            ensure(SUITE, !want_ok, || {
                                format!("{sc_id} step {step_idx}: reverse unexpected error {e}")
                            })?;
                            let got_code = map_ledger_error(&e);
                            let want_code = exp["error"]
                                .as_str()
                                .ok_or_else(|| ConformanceError::new(SUITE, "expected.error"))?;
                            ensure(SUITE, got_code == want_code, || {
                                format!(
                                    "{sc_id} step {step_idx}: reverse error got {got_code} ({e}), want {want_code}"
                                )
                            })?;
                        }
                    }
                }
                other => {
                    return Err(ConformanceError::new(
                        SUITE,
                        format!("{sc_id} step {step_idx}: unknown op {other:?}"),
                    ));
                }
            }

            // Assert every expected account balance and run LedgerKernel::verify_ledger after EVERY step.
            let want_bals = exp["balances"].as_object().ok_or_else(|| {
                ConformanceError::new(SUITE, format!("{sc_id} step {step_idx}: expected.balances"))
            })?;
            for (aid, bal_val) in want_bals {
                let want_bal = parse_i64_str(SUITE, bal_val, "expected.balances")?;
                let got_bal = kernel
                    .account(aid)
                    .ok_or_else(|| ConformanceError::new(SUITE, format!("missing account {aid}")))?
                    .balance;
                ensure(SUITE, got_bal == want_bal, || {
                    format!(
                        "{sc_id} step {step_idx}: balance[{aid}] got {got_bal}, want {want_bal}"
                    )
                })?;
            }
            let report = kernel.verify_ledger();
            ensure(
                SUITE,
                report.ok && report.account_balance_sum == 0 && report.entry_amount_sum == 0,
                || {
                    format!(
                        "{sc_id} step {step_idx}: LedgerKernel::verify_ledger failed: {:?}",
                        report.findings
                    )
                },
            )?;
            total_steps += 1;
        }
    }
    ensure(SUITE, total_steps == 28, || {
        format!("expected 28 mutual-credit scenario steps, got {total_steps}")
    })?;

    // Verify all 6 valid/tampered ledger snapshots.
    let snapshots = doc["ledger_snapshots"]
        .as_array()
        .ok_or_else(|| ConformanceError::new(SUITE, "missing ledger_snapshots"))?;
    ensure(SUITE, snapshots.len() == 6, || {
        format!("expected 6 ledger snapshots, found {}", snapshots.len())
    })?;

    for snap in snapshots {
        let snap_id = snap["id"]
            .as_str()
            .ok_or_else(|| ConformanceError::new(SUITE, "snapshot missing id"))?;
        let want_ok = snap["expected_ok"]
            .as_bool()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{snap_id}: expected_ok")))?;
        let want_findings: Vec<String> = snap["expected_findings"]
            .as_array()
            .ok_or_else(|| ConformanceError::new(SUITE, format!("{snap_id}: expected_findings")))?
            .iter()
            .map(|f| {
                f.as_str()
                    .map(ToString::to_string)
                    .ok_or_else(|| ConformanceError::new(SUITE, "non-string snapshot finding"))
            })
            .collect::<Result<Vec<_>, _>>()?;

        let (got_ok, got_findings) = verify_snapshot_invariants(SUITE, snap)?;
        ensure(
            SUITE,
            got_ok == want_ok && got_findings == want_findings,
            || {
                format!(
                "snapshot {snap_id}: got ({got_ok}, {got_findings:?}), want ({want_ok}, {want_findings:?})"
            )
            },
        )?;

        // Cross-check valid snapshot replay and over-limit snapshot refusal directly in LedgerKernel.
        if snap_id == "valid-balanced-snapshot" {
            let mut k = LedgerKernel::new(LedgerConfig {
                default_credit_limit: 100,
                decimals: 0,
                max_tx_amount: None,
            })
            .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            k.create_account("acc-alice", false, AccountState::Active)
                .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            k.create_account("acc-bob", false, AccountState::Active)
                .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            let p = k
                .propose_transfer(ProposeTransferRequest {
                    proposer_account_id: "acc-alice".into(),
                    payer_account_id: "acc-alice".into(),
                    payee_account_id: "acc-bob".into(),
                    amount: 100,
                    idempotency_key: "snap-p1".into(),
                    now: 1000,
                    expires_at: None,
                    note: None,
                })
                .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            let tx = k
                .accept_transfer(AcceptTransferRequest {
                    tx_id: p.id,
                    actor_account_id: "acc-bob".into(),
                    idempotency_key: "snap-a1".into(),
                    now: 1000,
                })
                .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            k.reverse_transfer(ReverseTransferRequest {
                original_tx_id: tx.id,
                amount: Some(40),
                reason: "snapshot replay".into(),
                actor_id: "mem-admin".into(),
                idempotency_key: "snap-r1".into(),
                now: 2000,
            })
            .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            let rep = k.verify_ledger();
            ensure(
                SUITE,
                rep.ok
                    && k.account("acc-alice").map(|a| a.balance) == Some(-60)
                    && k.account("acc-bob").map(|a| a.balance) == Some(60)
                    && k.entries().len() == 4,
                || format!("{snap_id}: LedgerKernel replay mismatch"),
            )?;
        } else if snap_id == "tampered-over-limit-historical-debit-led5" {
            let mut k = LedgerKernel::new(LedgerConfig {
                default_credit_limit: 100,
                decimals: 0,
                max_tx_amount: None,
            })
            .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            k.create_account("acc-alice", false, AccountState::Active)
                .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            k.create_account("acc-bob", false, AccountState::Active)
                .map_err(|e| ConformanceError::new(SUITE, format!("{snap_id}: {e}")))?;
            let res = k.propose_transfer(ProposeTransferRequest {
                proposer_account_id: "acc-alice".into(),
                payer_account_id: "acc-alice".into(),
                payee_account_id: "acc-bob".into(),
                amount: 101,
                idempotency_key: "overlimit-1".into(),
                now: 1000,
                expires_at: None,
                note: None,
            });
            ensure(
                SUITE,
                matches!(res, Err(LedgerError::InsufficientCredit { available: 100 })),
                || format!("{snap_id}: LedgerKernel failed to refuse over-limit debit"),
            )?;
        }
    }

    Ok(total_steps + snapshots.len())
}

mod acceptance;
mod preflight_suites;

pub use acceptance::verify_acceptance_vectors;
pub use preflight_suites::{
    verify_atomicity_vectors, verify_dispute_vectors, verify_dual_control_vectors,
    verify_export_vectors, verify_minor_unit_vectors, verify_network_scope_vectors,
    verify_settlement_compatibility_vectors, verify_signal_vectors,
};

/// Runs every Circula Protocol Specification (CPS) conformance suite against `protocols_dir`.
pub fn run_all_suites(protocols_dir: &Path) -> Result<ConformanceReport, ConformanceError> {
    let suite_details = vec![
        SuiteSummary {
            name: "interface-contract",
            vectors_passed: verify_interface_contract(protocols_dir)?,
        },
        SuiteSummary {
            name: "money-model",
            vectors_passed: verify_money_model(protocols_dir)?,
        },
        SuiteSummary {
            name: "transaction-model",
            vectors_passed: verify_transaction_model(protocols_dir)?,
        },
        SuiteSummary {
            name: "capacity-model",
            vectors_passed: verify_capacity_model(protocols_dir)?,
        },
        SuiteSummary {
            name: "controller-vectors",
            vectors_passed: verify_controller_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "reward-vectors",
            vectors_passed: verify_reward_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "budget-traces",
            vectors_passed: verify_budget_traces(protocols_dir)?,
        },
        SuiteSummary {
            name: "audit-chain-vectors",
            vectors_passed: verify_audit_chain_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "activity-vectors",
            vectors_passed: verify_activity_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "acceptance-vectors",
            vectors_passed: verify_acceptance_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "mutual-credit-vectors",
            vectors_passed: verify_mutual_credit_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "minor-unit-vectors",
            vectors_passed: verify_minor_unit_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "dispute-vectors",
            vectors_passed: verify_dispute_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "dual-control-vectors",
            vectors_passed: verify_dual_control_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "export-vectors",
            vectors_passed: verify_export_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "network-scope-vectors",
            vectors_passed: verify_network_scope_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "signal-vectors",
            vectors_passed: verify_signal_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "settlement-compatibility-vectors",
            vectors_passed: verify_settlement_compatibility_vectors(protocols_dir)?,
        },
        SuiteSummary {
            name: "atomicity-vectors",
            vectors_passed: verify_atomicity_vectors(protocols_dir)?,
        },
    ];

    let suites = suite_details.len();
    let vectors_passed = suite_details.iter().map(|s| s.vectors_passed).sum();

    Ok(ConformanceReport {
        status: "ok",
        suites,
        vectors_passed,
        suite_details,
    })
}
