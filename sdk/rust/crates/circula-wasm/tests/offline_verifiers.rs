//! Integration and conformance vector tests for the offline verification WASM
//! operations (Round 3):
//! - `verify_audit_chain` SA-13 `legacy_without_head` extension
//! - `verify_snapshot` (CPS-002 §9.1 checks 1–5)
//! - `verify_anchor_against_chains` (CPS-013 §4.1)
//! - `verify_checkpoint_quorum` (CPS-013 §6.3)
//! - `verify_checkpoint_against_audit_chain` &
//!   `verify_quorum_checkpoint_against_audit_chain` (CPS-013 §6.4(4))
//! - `verify_checkpoint_progression` (CPS-013 §6.4(5))

use std::path::Path;

use circula_core::effective_limit;
use circula_crypto::anchor::{
    anchor_db_id, anchor_db_id_from_events, compute_anchor_mac, AnchorCheckpoint, AnchorNetwork,
    AuditAnchor, ANCHOR_VERSION_V2,
};
use circula_crypto::audit::{audit_hash, AuditEventRecord};
use circula_crypto::checkpoint::{
    CheckpointPayload, CheckpointSigner, Ed25519CheckpointSigner, QuorumCheckpoint,
};
use circula_crypto::secret::SecretKey32;
use circula_wasm::{eval_json, EvalRequest, EvalResponse};
use serde_json::{json, Value};

fn call(req: &Value) -> EvalResponse {
    serde_json::from_str(&eval_json(&req.to_string())).expect("valid EvalResponse JSON")
}

fn call_raw(req: &Value) -> String {
    eval_json(&req.to_string())
}

fn read_repo_json(rel_from_manifest: &str) -> Value {
    let path = Path::new(env!("CARGO_MANIFEST_DIR")).join(rel_from_manifest);
    let text = std::fs::read_to_string(&path)
        .unwrap_or_else(|e| panic!("cannot read {}: {e}", path.display()));
    serde_json::from_str(&text).expect("valid fixture JSON")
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

fn make_audit_chain(scope: &str, len: usize, start_ms: i64, prefix: &str) -> Vec<AuditEventRecord> {
    let mut out = Vec::with_capacity(len);
    let mut prev = String::new();
    for i in 1..=len {
        let mut ev = AuditEventRecord {
            prev_hash: prev.clone(),
            id: format!("{prefix}-{i}"),
            network_id: scope.to_string(),
            seq: i as i64,
            occurred_at_ms: start_ms + (i as i64) * 1_000,
            actor_type: "member".to_string(),
            actor_id: "mem-1".to_string(),
            action: "transaction.completed".to_string(),
            target_type: "transaction".to_string(),
            target_id: format!("tx-{i}"),
            request_id: format!("req-{i}"),
            idem_ref: format!("idem-{i}"),
            summary_before: "{}".to_string(),
            summary_after: format!(r#"{{"n":{i}}}"#),
            reason: "ok".to_string(),
            subject_ids: vec!["mem-b".to_string(), "mem-a".to_string()],
            hash: String::new(),
        };
        let h = audit_hash(&ev);
        ev.hash = h.clone();
        prev = h;
        out.push(ev);
    }
    out
}

fn signer(seed_byte: u8, id: &str) -> Ed25519CheckpointSigner {
    Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes([seed_byte; 32]), id)
        .expect("signer")
}

fn sample_checkpoint_payload() -> CheckpointPayload {
    CheckpointPayload {
        network_id: "net-alpha".to_string(),
        audit_seq: 10,
        audit_hash: "a".repeat(64),
        ledger_seq: 42,
        backup_seq: 7,
        created_at_ms: 1_700_000_000_000,
    }
}

/// Converts one `ledger_snapshots` entry from `mutual-credit-vectors.json` into
/// a `verify_snapshot` WASM request (constructing the CPS-002 §6.2 step 6
/// witnesses just like `circula-core/tests/snapshot_verify.rs`).
fn snapshot_request_from_vector(snap: &Value) -> Value {
    const NET: &str = "net-vector";
    let default_limit_str = snap["default_credit_limit"].as_str().unwrap();
    let default_limit: i64 = default_limit_str.parse().unwrap();

    let accounts_raw = snap["accounts"].as_array().unwrap();
    let accounts: Vec<Value> = accounts_raw
        .iter()
        .map(|a| {
            json!({
                "network_id": NET,
                "id": a["id"],
                "is_system": a["is_system"],
                "balance": a["balance"],
            })
        })
        .collect();

    let transactions: Vec<Value> = snap["transactions"]
        .as_array()
        .unwrap()
        .iter()
        .map(|t| {
            let orig = t["original_tx_id"].as_str().unwrap();
            json!({
                "network_id": NET,
                "id": t["id"],
                "kind": t["kind"],
                "status": t["status"],
                "amount": t["amount"],
                "reversed_total": t["reversed_total"],
                "original_tx_id": if orig.is_empty() { Value::Null } else { json!(orig) },
            })
        })
        .collect();

    let entries_raw = snap["entries"].as_array().unwrap();
    let entries: Vec<Value> = entries_raw
        .iter()
        .map(|e| {
            json!({
                "network_id": NET,
                "id": e["id"],
                "tx_id": e["tx_id"],
                "account_id": e["account_id"],
                "amount": e["amount"],
                "ledger_seq": e["ledger_seq"],
                "posted_at": e["posted_at_ms"],
            })
        })
        .collect();

    let mut credit_checks = Vec::new();
    for e in entries_raw {
        let amt: i64 = e["amount"].as_str().unwrap().parse().unwrap();
        if amt >= 0 {
            continue;
        }
        let acct_id = e["account_id"].as_str().unwrap();
        let seq = e["ledger_seq"].as_i64().unwrap();
        let posted_at = e["posted_at_ms"].as_i64().unwrap();
        let acct = accounts_raw
            .iter()
            .find(|a| a["id"].as_str().unwrap() == acct_id)
            .unwrap();
        let balance_before: i64 = entries_raw
            .iter()
            .filter(|p| {
                p["account_id"].as_str().unwrap() == acct_id
                    && p["ledger_seq"].as_i64().unwrap() < seq
            })
            .map(|p| p["amount"].as_str().unwrap().parse::<i64>().unwrap())
            .sum();
        let override_limit = acct["limit_override"]
            .as_str()
            .map(|s| s.parse::<i64>().unwrap());
        let override_until = acct["limit_override_until_ms"].as_i64();
        let eff = effective_limit(default_limit, override_limit, override_until, posted_at);
        let limit_override_json = override_limit.map(|l| {
            json!({
                "limit": l.to_string(),
                "until": override_until,
            })
        });
        credit_checks.push(json!({
            "entry_id": e["id"],
            "network_id": NET,
            "evidence": {
                "kind": "witness",
                "checked_at": posted_at,
                "policy_version": 1,
                "balance_before": balance_before.to_string(),
                "is_system": acct["is_system"],
                "limit_override": limit_override_json,
                "effective_limit": eff.to_string(),
            }
        }));
    }

    json!({
        "op": "verify_snapshot",
        "network_id": NET,
        "policies": [{
            "network_id": NET,
            "version": 1,
            "default_credit_limit": default_limit_str,
        }],
        "accounts": accounts,
        "transactions": transactions,
        "entries": entries,
        "credit_checks": credit_checks,
    })
}

/// Renders structured `verify_snapshot` findings in the wording of
/// `mutual-credit-vectors.json` to assert 100% conformance parity.
fn render_vector_finding(f: &Value) -> Vec<String> {
    match f["kind"].as_str().unwrap() {
        "balance_mismatch" => vec![format!(
            "account {} cached balance {} != sum of entries {}",
            f["account_id"].as_str().unwrap(),
            f["cached"].as_str().unwrap(),
            f["summed"].as_str().unwrap(),
        )],
        "posted_entries_invalid" => {
            let tx_id = f["tx_id"].as_str().unwrap();
            let count = f["count"].as_u64().unwrap();
            let sum = f["sum"].as_str().unwrap();
            let mut out = Vec::new();
            if count != 2 {
                out.push(format!(
                    "transaction {tx_id} has {count} entries (expected 2)"
                ));
            }
            if sum != "0" {
                out.push(format!("transaction {tx_id} entry sum {sum} != 0"));
            }
            out
        }
        "network_not_zero_sum" => vec![format!(
            "network totals not zero: balances {}, entries {}",
            f["balances"].as_str().unwrap(),
            f["entries"].as_str().unwrap(),
        )],
        "reversal_mismatch" => vec![format!(
            "transaction {} reversed_total {} != sum of completed reversals {}",
            f["tx_id"].as_str().unwrap(),
            f["recorded"].as_str().unwrap(),
            f["summed"].as_str().unwrap(),
        )],
        "credit" => {
            let entry_id = f["entry_id"].as_str().unwrap();
            let prob = &f["problem"];
            assert_eq!(prob["kind"].as_str().unwrap(), "over_limit");
            vec![format!(
                "entry {entry_id} historical credit check: debit leaves account {} at {} below its then-effective limit {}",
                prob["account_id"].as_str().unwrap(),
                prob["balance"].as_str().unwrap(),
                prob["limit"].as_str().unwrap(),
            )]
        }
        other => panic!("unexpected finding kind in vector: {other}"),
    }
}

// ---------------------------------------------------------------------------
// (a) verify_audit_chain SA-13 legacy_without_head
// ---------------------------------------------------------------------------

#[test]
fn verify_audit_chain_sa13_legacy_without_head_defaults_fail_closed_and_preserves_checks() {
    let chain = make_audit_chain("net-1", 4, 1_700_000_000_000, "ev");
    let tail = chain.last().unwrap();

    // Backward-compatible: omitted legacy_without_head fails closed when head is missing.
    let missing_default = call(&json!({
        "op": "verify_audit_chain",
        "events": chain,
    }));
    assert!(missing_default.ok);
    let res = missing_default.result.unwrap();
    assert_eq!(res["valid"], json!(false));
    assert_eq!(
        res["findings"][0]["MissingAuditHead"]["chain_end_seq"],
        json!(4)
    );

    // Explicit legacy_without_head: false also fails closed.
    let missing_explicit = call(&json!({
        "op": "verify_audit_chain",
        "events": chain,
        "legacy_without_head": false,
    }));
    assert!(missing_explicit.ok);
    assert_eq!(missing_explicit.result.unwrap()["valid"], json!(false));

    // Explicit legacy_without_head: true succeeds on valid chain without head.
    let legacy_ok = call(&json!({
        "op": "verify_audit_chain",
        "events": chain,
        "legacy_without_head": true,
    }));
    assert!(legacy_ok.ok, "{:?}", legacy_ok.error);
    let lres = legacy_ok.result.unwrap();
    assert_eq!(lres["valid"], json!(true));
    assert_eq!(lres["events_checked"], json!(4));
    assert_eq!(lres["last_seq"], json!(4));
    assert_eq!(lres["last_hash"], json!(tail.hash));
    assert_eq!(lres["findings"], json!([]));

    // Empty chain in legacy mode passes.
    let legacy_empty = call(&json!({
        "op": "verify_audit_chain",
        "events": [],
        "legacy_without_head": true,
    }));
    assert!(legacy_empty.ok);
    assert_eq!(legacy_empty.result.unwrap()["valid"], json!(true));

    // Legacy mode skips head verification even when a mismatched head is supplied (SA-13).
    let legacy_skip_head = call(&json!({
        "op": "verify_audit_chain",
        "events": chain,
        "head": {"seq": 99, "hash": "deadbeef"},
        "legacy_without_head": true,
    }));
    assert!(legacy_skip_head.ok);
    assert_eq!(legacy_skip_head.result.unwrap()["valid"], json!(true));

    // Legacy mode STILL catches SequenceGap, BrokenPrevHash, and ContentHashMismatch.
    let mut gap = chain.clone();
    gap[1].seq = 9;
    gap[1].hash = audit_hash(&gap[1]);
    let rep_gap = call(&json!({
        "op": "verify_audit_chain",
        "events": &gap[..2],
        "legacy_without_head": true,
    }));
    assert_eq!(
        rep_gap.result.unwrap()["findings"][0]["SequenceGap"]["actual_seq"],
        json!(9)
    );

    let mut broken = chain.clone();
    broken[2].prev_hash = "0".repeat(64);
    broken[2].hash = audit_hash(&broken[2]);
    let rep_broken = call(&json!({
        "op": "verify_audit_chain",
        "events": &broken[..3],
        "legacy_without_head": true,
    }));
    assert_eq!(
        rep_broken.result.unwrap()["findings"][0]["BrokenPrevHash"]["seq"],
        json!(3)
    );

    let mut tampered = chain.clone();
    tampered[1].reason = "tampered!".to_string();
    let rep_tampered = call(&json!({
        "op": "verify_audit_chain",
        "events": tampered,
        "legacy_without_head": true,
    }));
    assert_eq!(
        rep_tampered.result.unwrap()["findings"][0]["ContentHashMismatch"]["seq"],
        json!(2)
    );
}

// ---------------------------------------------------------------------------
// (b) verify_snapshot (CPS-002 §9.1 checks 1–5)
// ---------------------------------------------------------------------------

#[test]
fn verify_snapshot_matches_all_mutual_credit_vector_snapshots() {
    let doc = read_repo_json("../../../../docs/protocols/mutual-credit-vectors.json");
    let snapshots = doc["ledger_snapshots"]
        .as_array()
        .expect("ledger_snapshots");
    assert_eq!(snapshots.len(), 6);

    for snap in snapshots {
        let id = snap["id"].as_str().unwrap();
        let req = snapshot_request_from_vector(snap);
        let res = call(&req);
        assert!(res.ok, "snapshot {id} failed: {:?}", res.error);
        let out = res.result.unwrap();
        assert_eq!(out["ok"], snap["expected_ok"], "snapshot {id}");
        assert_eq!(
            out["accounts_checked"],
            json!(snap["accounts"].as_array().unwrap().len()),
            "snapshot {id}"
        );
        assert_eq!(
            out["transactions_checked"],
            json!(snap["transactions"].as_array().unwrap().len()),
            "snapshot {id}"
        );
        assert_eq!(
            out["entries_checked"],
            json!(snap["entries"].as_array().unwrap().len()),
            "snapshot {id}"
        );
        assert_eq!(
            out["credit_coverage"]["complete"],
            json!(true),
            "snapshot {id}"
        );
        assert_eq!(
            out["credit_coverage"]["status"],
            json!("complete"),
            "snapshot {id}"
        );

        let rendered: Vec<String> = out["findings"]
            .as_array()
            .unwrap()
            .iter()
            .flat_map(render_vector_finding)
            .collect();
        assert_eq!(
            Value::from(rendered),
            snap["expected_findings"],
            "snapshot {id}"
        );
    }
}

#[test]
fn verify_snapshot_matches_settlement_compatibility_vectors() {
    let doc = read_repo_json("../../../../docs/protocols/settlement-compatibility-vectors.json");
    let limit = doc["default_credit_limit_minor"].as_str().unwrap();
    let old: i64 = doc["legacy_amount_minor"]
        .as_str()
        .unwrap()
        .parse()
        .unwrap();
    let new: i64 = doc["forward_amount_minor"]
        .as_str()
        .unwrap()
        .parse()
        .unwrap();

    // Stage 1: migrated (one legacy_unverified debit, one proposed trade).
    let migrated_req = json!({
        "op": "verify_snapshot",
        "network_id": "net-compat",
        "policies": [{"network_id": "net-compat", "version": 1, "default_credit_limit": limit}],
        "accounts": [
            {"network_id": "net-compat", "id": "payer", "is_system": false, "balance": (-old).to_string()},
            {"network_id": "net-compat", "id": "payee", "is_system": false, "balance": old.to_string()},
        ],
        "transactions": [
            {"network_id": "net-compat", "id": "t1", "kind": "trade", "status": "completed", "amount": old.to_string(), "reversed_total": "0"},
            {"network_id": "net-compat", "id": "t2", "kind": "trade", "status": "proposed", "amount": new.to_string(), "reversed_total": "0"},
        ],
        "entries": [
            {"network_id": "net-compat", "id": "e1", "tx_id": "t1", "account_id": "payer", "amount": (-old).to_string(), "ledger_seq": 1, "posted_at": 1000},
            {"network_id": "net-compat", "id": "e2", "tx_id": "t1", "account_id": "payee", "amount": old.to_string(), "ledger_seq": 1, "posted_at": 1000},
        ],
        "credit_checks": [
            {"entry_id": "e1", "network_id": "net-compat", "evidence": {"kind": "legacy_unverified"}}
        ],
    });
    let r1 = call(&migrated_req);
    assert!(r1.ok, "{:?}", r1.error);
    let o1 = r1.result.unwrap();
    assert_eq!(o1["ok"], json!(true));
    assert_eq!(o1["entries_checked"], doc["migrated"]["entries"]);
    assert_eq!(o1["credit_coverage"]["complete"], json!(false));
    assert_eq!(o1["credit_coverage"]["status"], json!("partial"));
    assert_eq!(
        o1["credit_coverage"]["legacy_unverified_debits"],
        doc["migrated"]["legacy_unverified_debits"]
    );
    assert_eq!(
        o1["credit_coverage"]["checked_debits"],
        doc["migrated"]["witnessed_debits"]
    );

    // Stage 2: settled (legacy debit + new witnessed debit).
    let settled_req = json!({
        "op": "verify_snapshot",
        "network_id": "net-compat",
        "policies": [{"network_id": "net-compat", "version": 1, "default_credit_limit": limit}],
        "accounts": [
            {"network_id": "net-compat", "id": "payer", "is_system": false, "balance": (-(old + new)).to_string()},
            {"network_id": "net-compat", "id": "payee", "is_system": false, "balance": (old + new).to_string()},
        ],
        "transactions": [
            {"network_id": "net-compat", "id": "t1", "kind": "trade", "status": "completed", "amount": old.to_string(), "reversed_total": "0"},
            {"network_id": "net-compat", "id": "t2", "kind": "trade", "status": "completed", "amount": new.to_string(), "reversed_total": "0"},
        ],
        "entries": [
            {"network_id": "net-compat", "id": "e1", "tx_id": "t1", "account_id": "payer", "amount": (-old).to_string(), "ledger_seq": 1, "posted_at": 1000},
            {"network_id": "net-compat", "id": "e2", "tx_id": "t1", "account_id": "payee", "amount": old.to_string(), "ledger_seq": 1, "posted_at": 1000},
            {"network_id": "net-compat", "id": "e3", "tx_id": "t2", "account_id": "payer", "amount": (-new).to_string(), "ledger_seq": 2, "posted_at": 2000},
            {"network_id": "net-compat", "id": "e4", "tx_id": "t2", "account_id": "payee", "amount": new.to_string(), "ledger_seq": 2, "posted_at": 2000},
        ],
        "credit_checks": [
            {"entry_id": "e1", "network_id": "net-compat", "evidence": {"kind": "legacy_unverified"}},
            {
                "entry_id": "e3",
                "network_id": "net-compat",
                "evidence": {
                    "kind": "witness",
                    "checked_at": 2000,
                    "policy_version": 1,
                    "balance_before": (-old).to_string(),
                    "is_system": false,
                    "limit_override": null,
                    "effective_limit": limit,
                }
            }
        ],
    });
    let r2 = call(&settled_req);
    assert!(r2.ok, "{:?}", r2.error);
    let o2 = r2.result.unwrap();
    assert_eq!(o2["ok"], json!(true));
    assert_eq!(o2["entries_checked"], doc["settled"]["entries"]);
    assert_eq!(o2["credit_coverage"]["complete"], json!(false));
    assert_eq!(
        o2["credit_coverage"]["legacy_unverified_debits"],
        doc["settled"]["legacy_unverified_debits"]
    );
    assert_eq!(
        o2["credit_coverage"]["checked_debits"],
        doc["settled"]["witnessed_debits"]
    );
}

#[test]
fn verify_snapshot_enforces_canonical_i64_redaction_and_error_hygiene() {
    let base = json!({
        "op": "verify_snapshot",
        "network_id": "net-secret",
        "policies": [{"network_id": "net-secret", "version": 1, "default_credit_limit": "100"}],
        "accounts": [
            {"network_id": "net-secret", "id": "acct-secret-a", "is_system": false, "balance": "-50"},
            {"network_id": "net-secret", "id": "acct-secret-b", "is_system": false, "balance": "50"},
        ],
        "transactions": [
            {"network_id": "net-secret", "id": "tx-secret-1", "kind": "trade", "status": "completed", "amount": "50", "reversed_total": "0"},
        ],
        "entries": [
            {"network_id": "net-secret", "id": "ent-secret-1", "tx_id": "tx-secret-1", "account_id": "acct-secret-a", "amount": "-50", "ledger_seq": 1, "posted_at": 1000},
            {"network_id": "net-secret", "id": "ent-secret-2", "tx_id": "tx-secret-1", "account_id": "acct-secret-b", "amount": "50", "ledger_seq": 1, "posted_at": 1000},
        ],
        "credit_checks": [
            {
                "entry_id": "ent-secret-1",
                "network_id": "net-secret",
                "evidence": {
                    "kind": "witness",
                    "checked_at": 1000,
                    "policy_version": 1,
                    "balance_before": "0",
                    "is_system": false,
                    "limit_override": {"limit": "200", "until": 5000},
                    "effective_limit": "200",
                }
            }
        ],
    });

    // Debug output redacts all snapshot identifiers.
    let parsed: EvalRequest = serde_json::from_value(base.clone()).expect("parse");
    let dbg = format!("{parsed:?}");
    assert!(dbg.contains("[REDACTED]"), "{dbg}");
    for needle in ["net-secret", "acct-secret-a", "tx-secret-1", "ent-secret-1"] {
        assert!(!dbg.contains(needle), "Debug leaked {needle}: {dbg}");
    }
    assert_eq!(call(&base).result.unwrap()["ok"], json!(true));

    // D13: Non-canonical decimal text is rejected on EVERY money field.
    for bad in ["+10", "007", "-0", " 10", "1.0"] {
        let mutations: Vec<(&str, Value)> = vec![
            ("policies.default_credit_limit", {
                let mut r = base.clone();
                r["policies"][0]["default_credit_limit"] = json!(bad);
                r
            }),
            ("accounts.balance", {
                let mut r = base.clone();
                r["accounts"][0]["balance"] = json!(bad);
                r
            }),
            ("transactions.amount", {
                let mut r = base.clone();
                r["transactions"][0]["amount"] = json!(bad);
                r
            }),
            ("transactions.reversed_total", {
                let mut r = base.clone();
                r["transactions"][0]["reversed_total"] = json!(bad);
                r
            }),
            ("entries.amount", {
                let mut r = base.clone();
                r["entries"][0]["amount"] = json!(bad);
                r
            }),
            ("witness.balance_before", {
                let mut r = base.clone();
                r["credit_checks"][0]["evidence"]["balance_before"] = json!(bad);
                r
            }),
            ("witness.limit_override.limit", {
                let mut r = base.clone();
                r["credit_checks"][0]["evidence"]["limit_override"]["limit"] = json!(bad);
                r
            }),
            ("witness.effective_limit", {
                let mut r = base.clone();
                r["credit_checks"][0]["evidence"]["effective_limit"] = json!(bad);
                r
            }),
        ];
        for (label, req) in mutations {
            let res = call(&req);
            assert!(!res.ok, "{label} accepted {bad:?}");
            assert_eq!(
                res.error.unwrap().code,
                "invalid_request",
                "{label} {bad:?}"
            );
        }
    }

    // Corrupt credit evidence shapes fail closed.
    let mut legacy_with_fields = base.clone();
    legacy_with_fields["credit_checks"][0]["evidence"] =
        json!({"kind": "legacy_unverified", "balance_before": "0"});
    assert_eq!(
        call(&legacy_with_fields).error.unwrap().code,
        "invalid_request"
    );

    let mut until_without_limit = base.clone();
    until_without_limit["credit_checks"][0]["evidence"]["limit_override"] = json!({"until": 5000});
    assert_eq!(
        call(&until_without_limit).error.unwrap().code,
        "invalid_request"
    );

    // SnapshotError conditions NEVER echo account IDs, tx IDs, entry IDs, or network IDs.
    let mut foreign = base.clone();
    foreign["accounts"][0]["network_id"] = json!("foreign-secret-net");
    let raw_foreign = call_raw(&foreign);
    assert!(!raw_foreign.contains("acct-secret-a"));
    assert!(!raw_foreign.contains("foreign-secret-net"));
    let parsed_foreign: EvalResponse = serde_json::from_str(&raw_foreign).unwrap();
    assert_eq!(
        parsed_foreign.error.as_ref().unwrap().code,
        "foreign_network"
    );
    assert_eq!(
        parsed_foreign.error.unwrap().field.as_deref(),
        Some("accounts")
    );

    let mut dup_tx = base.clone();
    let tx0 = dup_tx["transactions"][0].clone();
    dup_tx["transactions"].as_array_mut().unwrap().push(tx0);
    let raw_dup = call_raw(&dup_tx);
    assert!(!raw_dup.contains("tx-secret-1"));
    let parsed_dup: EvalResponse = serde_json::from_str(&raw_dup).unwrap();
    assert_eq!(parsed_dup.error.as_ref().unwrap().code, "duplicate_row");
    assert_eq!(
        parsed_dup.error.unwrap().field.as_deref(),
        Some("transactions")
    );

    let mut transient = base.clone();
    transient["transactions"][0]["status"] = json!("accepted");
    let raw_trans = call_raw(&transient);
    assert!(!raw_trans.contains("tx-secret-1"));
    let parsed_trans: EvalResponse = serde_json::from_str(&raw_trans).unwrap();
    assert_eq!(parsed_trans.error.unwrap().code, "transient_status");

    let mut missing_ref = base.clone();
    missing_ref["entries"][0]["account_id"] = json!("missing-acct-secret");
    let raw_missing = call_raw(&missing_ref);
    assert!(!raw_missing.contains("ent-secret-1"));
    assert!(!raw_missing.contains("missing-acct-secret"));
    let parsed_missing: EvalResponse = serde_json::from_str(&raw_missing).unwrap();
    assert_eq!(parsed_missing.error.unwrap().code, "missing_reference");

    let mut bad_pol = base.clone();
    bad_pol["policies"][0]["network_id"] = json!("other-net-secret");
    let raw_pol = call_raw(&bad_pol);
    assert!(!raw_pol.contains("other-net-secret"));
    let parsed_pol: EvalResponse = serde_json::from_str(&raw_pol).unwrap();
    assert_eq!(parsed_pol.error.unwrap().code, "invalid_policy_row");
}

// ---------------------------------------------------------------------------
// (c) verify_anchor_against_chains (CPS-013 §4.1)
// ---------------------------------------------------------------------------

#[test]
fn verify_anchor_against_chains_handles_growth_truncation_db_id_mac_d2_and_redaction() {
    let plat_chain = make_audit_chain("", 4, 1_000, "plat");
    let net_chain = make_audit_chain("net-1", 5, 2_000, "net1");
    let live_db_id = anchor_db_id_from_events(plat_chain.iter().chain(net_chain.iter()));
    assert_eq!(live_db_id, anchor_db_id("plat-1"));

    let key_bytes = b"audit-anchor-chains-secret-key-v2";
    let key_hex = encode_hex_lower(key_bytes);

    let mut anchor = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-20T00:00:00Z".to_string(),
        db_id: live_db_id.clone(),
        networks: vec![AnchorNetwork {
            network_id: "net-1".to_string(),
            slug: "alpha".to_string(),
            seq: 3,
            hash: net_chain[2].hash.clone(),
        }],
        platform: Some(AnchorCheckpoint {
            seq: 2,
            hash: plat_chain[1].hash.clone(),
        }),
        mac: None,
    };
    let unsigned_anchor = anchor.clone();
    anchor.mac = Some(compute_anchor_mac(&anchor, key_bytes).expect("mac"));

    // Valid post-anchor growth (object anchor + valid key_hex).
    let req_ok = json!({
        "op": "verify_anchor_against_chains",
        "anchor": anchor,
        "key_hex": key_hex,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": net_chain },
    });

    // Debug output redacts key_hex.
    let parsed: EvalRequest = serde_json::from_value(req_ok.clone()).expect("parse");
    let dbg = format!("{parsed:?}");
    assert!(dbg.contains("[REDACTED]"), "{dbg}");
    assert!(!dbg.contains(&key_hex), "Debug leaked key_hex: {dbg}");

    let ok_res = call(&req_ok);
    assert!(ok_res.ok, "{:?}", ok_res.error);
    let out = ok_res.result.unwrap();
    assert_eq!(out["ok"], json!(true));
    assert_eq!(out["auth_status"], json!("Verified"));
    assert_eq!(out["scopes_checked"], json!(2));
    assert_eq!(out["findings"], json!([]));

    // Raw JSON string anchor without key_hex preserves D2 KeyMissingForMac.
    let anchor_str = serde_json::to_string(&anchor).unwrap();
    let no_key = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": anchor_str,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": net_chain },
    }));
    assert!(no_key.ok);
    let nk_out = no_key.result.unwrap();
    assert_eq!(nk_out["ok"], json!(true));
    assert_eq!(nk_out["auth_status"], json!("KeyMissingForMac"));

    // D2 preserved: key_hex provided on unsigned anchor reports MissingMac honestly.
    let missing_mac = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": unsigned_anchor,
        "key_hex": key_hex,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": net_chain },
    }));
    assert!(missing_mac.ok);
    let mm_out = missing_mac.result.unwrap();
    assert_eq!(mm_out["ok"], json!(true));
    assert_eq!(mm_out["auth_status"], json!("MissingMac"));

    // D2 preserved: neither key nor MAC reports Unauthenticated.
    let unauth = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": unsigned_anchor,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": net_chain },
    }));
    assert!(unauth.ok);
    assert_eq!(
        unauth.result.unwrap()["auth_status"],
        json!("Unauthenticated")
    );

    // Tampered MAC fails closed with mac_mismatch (never echoes key).
    let mut bad_mac_anchor = anchor.clone();
    bad_mac_anchor.mac = Some("0".repeat(64));
    let raw_tampered = call_raw(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": bad_mac_anchor,
        "key_hex": key_hex,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": net_chain },
    }));
    assert!(!raw_tampered.contains(&key_hex));
    let parsed_tampered: EvalResponse = serde_json::from_str(&raw_tampered).unwrap();
    assert!(!parsed_tampered.ok);
    assert_eq!(parsed_tampered.error.unwrap().code, "mac_mismatch");

    // Empty key_hex fails closed with empty_key.
    let empty_key = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": anchor,
        "key_hex": "",
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": net_chain },
    }));
    assert!(!empty_key.ok);
    assert_eq!(empty_key.error.unwrap().code, "empty_key");

    // Truncation + db_id mismatch detected in findings with ok: false.
    let bad_chains = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": anchor,
        "key_hex": key_hex,
        "live_db_id": "0000000000000000",
        "platform_events": plat_chain,
        "network_events": { "net-1": &net_chain[..2] },
    }));
    assert!(bad_chains.ok);
    let bad_out = bad_chains.result.unwrap();
    assert_eq!(bad_out["ok"], json!(false));
    assert_eq!(bad_out["auth_status"], json!("Verified"));
    let findings = bad_out["findings"].as_array().unwrap();
    assert!(findings.iter().any(|f| f.get("DbIdMismatch").is_some()));
    assert!(findings
        .iter()
        .any(|f| f.get("ScopeEventMissing").is_some()));
}

// ---------------------------------------------------------------------------
// (d) verify_checkpoint_quorum (CPS-013 §6.3)
// ---------------------------------------------------------------------------

#[test]
fn verify_checkpoint_quorum_2_of_3_rejects_duplicates_weak_keys_forgeries_and_bad_payloads() {
    let op1 = signer(0x01, "operator-1");
    let op2 = signer(0x02, "operator-2");
    let op3 = signer(0x03, "operator-3");
    let rogue = signer(0x99, "rogue");

    let trusted = json!({
        "operator-1": op1.public_key().to_hex(),
        "operator-2": op2.public_key().to_hex(),
        "operator-3": op3.public_key().to_hex(),
    });

    let payload = sample_checkpoint_payload();
    let sig1 = op1.sign_checkpoint(&payload).unwrap();
    let sig2 = op2.sign_checkpoint(&payload).unwrap();
    let sig3 = op3.sign_checkpoint(&payload).unwrap();
    let sig_rogue = rogue.sign_checkpoint(&payload).unwrap();

    // Valid 2-of-3 (op1 + op3).
    let mut q_ok = QuorumCheckpoint::new(payload.clone());
    q_ok.push_signed(&sig1).unwrap();
    q_ok.push_signed(&sig3).unwrap();
    let res = call(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_ok,
        "threshold": 2,
        "trusted_signers": trusted,
    }));
    assert!(res.ok, "{:?}", res.error);
    let out = res.result.unwrap();
    assert_eq!(out["valid"], json!(true));
    assert_eq!(out["threshold"], json!(2));
    assert_eq!(out["verified_signers"], json!(["operator-1", "operator-3"]));
    assert_eq!(out["payload"], serde_json::to_value(&payload).unwrap());

    // Duplicate signer attempting to reach 2-of-3 fails closed.
    let mut q_dup = QuorumCheckpoint::new(payload.clone());
    q_dup.push_signed(&sig1).unwrap();
    q_dup.push_signed(&sig1).unwrap();
    let dup_raw = call_raw(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_dup,
        "threshold": 2,
        "trusted_signers": trusted,
    }));
    assert!(
        !dup_raw.contains("operator-1"),
        "error echoed signer: {dup_raw}"
    );
    let dup_res: EvalResponse = serde_json::from_str(&dup_raw).unwrap();
    assert_eq!(dup_res.error.unwrap().code, "duplicate_signer");

    // 1-of-3 shortfall fails closed.
    let mut q_short = QuorumCheckpoint::new(payload.clone());
    q_short.push_signed(&sig2).unwrap();
    let short_res = call(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_short,
        "threshold": 2,
        "trusted_signers": trusted,
    }));
    assert_eq!(short_res.error.unwrap().code, "insufficient_quorum");

    // Unknown signer fails without echoing signer ID.
    let mut q_unknown = QuorumCheckpoint::new(payload.clone());
    q_unknown.push_signed(&sig1).unwrap();
    q_unknown.push_signed(&sig_rogue).unwrap();
    let unknown_raw = call_raw(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_unknown,
        "threshold": 2,
        "trusted_signers": trusted,
    }));
    assert!(!unknown_raw.contains("rogue"));
    let unknown_res: EvalResponse = serde_json::from_str(&unknown_raw).unwrap();
    assert_eq!(unknown_res.error.unwrap().code, "unknown_signer");

    // 2 valid + 1 forged MUST still fail (no silent skipping).
    let mut q_forged = QuorumCheckpoint::new(payload.clone());
    q_forged.push_signed(&sig1).unwrap();
    q_forged.push_signed(&sig2).unwrap();
    let mut bad_sig3 = sig3.clone();
    bad_sig3.signature_hex = "00".repeat(64);
    q_forged.push_signed(&bad_sig3).unwrap();
    let forged_res = call(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_forged,
        "threshold": 2,
        "trusted_signers": trusted,
    }));
    assert_eq!(forged_res.error.unwrap().code, "invalid_signature");

    // Weak / small-order Ed25519 key in trusted_signers is rejected UPFRONT
    // even if that signer did not sign this checkpoint!
    let mut weak_identity = [0u8; 32];
    weak_identity[0] = 1;
    let weak_res = call(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_ok,
        "threshold": 2,
        "trusted_signers": {
            "operator-1": op1.public_key().to_hex(),
            "operator-2": encode_hex_lower(&weak_identity),
            "operator-3": op3.public_key().to_hex(),
        },
    }));
    assert_eq!(weak_res.error.unwrap().code, "invalid_public_key");

    // Aliased public key under two signer IDs is rejected.
    let alias_res = call(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_ok,
        "threshold": 2,
        "trusted_signers": {
            "operator-1": op1.public_key().to_hex(),
            "operator-alias": op1.public_key().to_hex(),
            "operator-3": op3.public_key().to_hex(),
        },
    }));
    assert_eq!(
        alias_res.error.unwrap().code,
        "duplicate_trusted_public_key"
    );

    // Duplicate JSON object key in trusted_signers fails closed.
    let raw_dup_key = format!(
        r#"{{"op":"verify_checkpoint_quorum","checkpoint":{},"threshold":1,"trusted_signers":{{"operator-1":"{}","operator-1":"{}"}}}}"#,
        serde_json::to_string(&q_ok).unwrap(),
        op1.public_key().to_hex(),
        op2.public_key().to_hex(),
    );
    let dup_key_res: EvalResponse = serde_json::from_str(&eval_json(&raw_dup_key)).unwrap();
    assert_eq!(dup_key_res.error.unwrap().code, "invalid_request");

    // Invalid thresholds (0 and > N).
    for bad_t in [0usize, 4usize] {
        let r = call(&json!({
            "op": "verify_checkpoint_quorum",
            "checkpoint": q_ok,
            "threshold": bad_t,
            "trusted_signers": trusted,
        }));
        assert_eq!(r.error.unwrap().code, "invalid_threshold");
    }

    // Validly signed quorum with invalid payload invariant fails with invalid_payload.
    let mut bad_payload = payload;
    bad_payload.audit_seq = -1;
    let mut q_bad_payload = QuorumCheckpoint::new(bad_payload.clone());
    q_bad_payload
        .push_signed(&op1.sign_checkpoint(&bad_payload).unwrap())
        .unwrap();
    q_bad_payload
        .push_signed(&op2.sign_checkpoint(&bad_payload).unwrap())
        .unwrap();
    let r_bad_payload = call(&json!({
        "op": "verify_checkpoint_quorum",
        "checkpoint": q_bad_payload,
        "threshold": 2,
        "trusted_signers": trusted,
    }));
    assert_eq!(r_bad_payload.error.unwrap().code, "invalid_payload");
}

// ---------------------------------------------------------------------------
// (e) verify_checkpoint_against_audit_chain &
//     verify_quorum_checkpoint_against_audit_chain (CPS-013 §6.4(4))
// ---------------------------------------------------------------------------

#[test]
fn verify_checkpoint_and_quorum_against_audit_chain_enforce_sig_first_and_binding() {
    let chain = make_audit_chain("net-alpha", 4, 1_700_000_000_000, "ev");
    let head = json!({"seq": 4, "hash": chain[3].hash});

    let op1 = signer(0xB1, "op-1");
    let op2 = signer(0xB2, "op-2");
    let op3 = signer(0xB3, "op-3");
    let trusted = json!({
        "op-1": op1.public_key().to_hex(),
        "op-2": op2.public_key().to_hex(),
        "op-3": op3.public_key().to_hex(),
    });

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
    q_cp.push_signed(&op3.sign_checkpoint(&payload).unwrap())
        .unwrap();

    // Valid single checkpoint binding with post-checkpoint growth (audit 2->4, ledger 10->15).
    let single_ok = call(&json!({
        "op": "verify_checkpoint_against_audit_chain",
        "public_key_hex": op1.public_key().to_hex(),
        "expected_signer_id": "op-1",
        "checkpoint": signed,
        "events": chain,
        "expected_head": head,
        "live_ledger_seq": 15,
    }));
    assert!(single_ok.ok, "{:?}", single_ok.error);
    assert_eq!(
        single_ok.result,
        Some(json!({
            "valid": true,
            "events_checked": 4,
            "last_seq": 4,
            "last_hash": chain[3].hash,
            "live_ledger_seq": 15,
        }))
    );

    // Valid 2-of-3 quorum checkpoint binding with post-checkpoint growth.
    let quorum_ok = call(&json!({
        "op": "verify_quorum_checkpoint_against_audit_chain",
        "checkpoint": q_cp,
        "threshold": 2,
        "trusted_signers": trusted,
        "events": chain,
        "expected_head": head,
        "live_ledger_seq": 15,
    }));
    assert!(quorum_ok.ok, "{:?}", quorum_ok.error);
    assert_eq!(
        quorum_ok.result,
        Some(json!({
            "valid": true,
            "events_checked": 4,
            "last_seq": 4,
            "last_hash": chain[3].hash,
            "live_ledger_seq": 15,
            "verified_signers": ["op-1", "op-3"],
        }))
    );

    // Signature / quorum MUST be verified FIRST before negative live_ledger_seq or broken chain.
    let mut forged = signed.clone();
    forged.signature_hex = "00".repeat(64);
    let sig_first_single = call(&json!({
        "op": "verify_checkpoint_against_audit_chain",
        "public_key_hex": op1.public_key().to_hex(),
        "expected_signer_id": "op-1",
        "checkpoint": forged,
        "events": [],
        "expected_head": null,
        "live_ledger_seq": -1,
    }));
    assert_eq!(sig_first_single.error.unwrap().code, "invalid_signature");

    let mut short_q = QuorumCheckpoint::new(payload.clone());
    short_q.push_signed(&signed).unwrap();
    let sig_first_quorum = call(&json!({
        "op": "verify_quorum_checkpoint_against_audit_chain",
        "checkpoint": short_q,
        "threshold": 2,
        "trusted_signers": trusted,
        "events": [],
        "expected_head": null,
        "live_ledger_seq": -1,
    }));
    assert_eq!(sig_first_quorum.error.unwrap().code, "insufficient_quorum");

    // Live ledger sequence behind checkpoint -> ledger_seq_behind.
    let behind = call(&json!({
        "op": "verify_checkpoint_against_audit_chain",
        "public_key_hex": op1.public_key().to_hex(),
        "checkpoint": signed,
        "events": chain,
        "expected_head": head,
        "live_ledger_seq": 9,
    }));
    assert_eq!(behind.error.unwrap().code, "ledger_seq_behind");

    // Negative live_ledger_seq -> negative_live_ledger_seq.
    let neg_live = call(&json!({
        "op": "verify_quorum_checkpoint_against_audit_chain",
        "checkpoint": q_cp,
        "threshold": 2,
        "trusted_signers": trusted,
        "events": chain,
        "expected_head": head,
        "live_ledger_seq": -5,
    }));
    assert_eq!(neg_live.error.unwrap().code, "negative_live_ledger_seq");

    // Truncated chain (missing checkpoint audit_seq 2) -> audit_seq_missing.
    let trunc_head = json!({"seq": 1, "hash": chain[0].hash});
    let truncated = call(&json!({
        "op": "verify_checkpoint_against_audit_chain",
        "public_key_hex": op1.public_key().to_hex(),
        "checkpoint": signed,
        "events": &chain[..1],
        "expected_head": trunc_head,
        "live_ledger_seq": 15,
    }));
    assert_eq!(truncated.error.unwrap().code, "audit_seq_missing");

    // Rewritten chain with different hash at seq 2 -> audit_hash_mismatch.
    let alt_chain = make_audit_chain("net-alpha", 4, 1_800_000_000_000, "alt");
    let alt_head = json!({"seq": 4, "hash": alt_chain[3].hash});
    let rewritten = call(&json!({
        "op": "verify_quorum_checkpoint_against_audit_chain",
        "checkpoint": q_cp,
        "threshold": 2,
        "trusted_signers": trusted,
        "events": alt_chain,
        "expected_head": alt_head,
        "live_ledger_seq": 15,
    }));
    assert_eq!(rewritten.error.unwrap().code, "audit_hash_mismatch");

    // Missing expected_head on non-empty chain fails closed -> audit_chain_invalid.
    let no_head = call(&json!({
        "op": "verify_checkpoint_against_audit_chain",
        "public_key_hex": op1.public_key().to_hex(),
        "checkpoint": signed,
        "events": chain,
        "live_ledger_seq": 15,
    }));
    assert_eq!(no_head.error.unwrap().code, "audit_chain_invalid");

    // Wrong event scope -> scope_mismatch (without echoing scope IDs).
    let wrong_scope_chain = make_audit_chain("secret-wrong-scope", 2, 1_700_000_000_000, "w");
    let raw_scope = call_raw(&json!({
        "op": "verify_checkpoint_against_audit_chain",
        "public_key_hex": op1.public_key().to_hex(),
        "checkpoint": signed,
        "events": wrong_scope_chain,
        "expected_head": {"seq": 2, "hash": wrong_scope_chain[1].hash},
        "live_ledger_seq": 15,
    }));
    assert!(!raw_scope.contains("secret-wrong-scope"));
    assert!(!raw_scope.contains("net-alpha"));
    let parsed_scope: EvalResponse = serde_json::from_str(&raw_scope).unwrap();
    assert_eq!(parsed_scope.error.unwrap().code, "scope_mismatch");
}

// ---------------------------------------------------------------------------
// (f) verify_checkpoint_progression (CPS-013 §6.4(5))
// ---------------------------------------------------------------------------

#[test]
fn verify_checkpoint_progression_enforces_monotonicity_rollback_and_equivocation() {
    let prev = sample_checkpoint_payload();

    // Idempotent re-check succeeds.
    let idem = call(&json!({
        "op": "verify_checkpoint_progression",
        "previous": prev,
        "current": prev,
    }));
    assert!(idem.ok, "{:?}", idem.error);
    assert_eq!(
        idem.result,
        Some(json!({
            "valid": true,
            "network_id": "net-alpha",
            "previous_audit_seq": 10,
            "current_audit_seq": 10,
            "previous_ledger_seq": 42,
            "current_ledger_seq": 42,
        }))
    );

    // Advancing sequences succeed even with minor backward created_at_ms skew.
    let mut adv = prev.clone();
    adv.audit_seq = 15;
    adv.audit_hash = "b".repeat(64);
    adv.ledger_seq = 50;
    adv.backup_seq = 8;
    adv.created_at_ms -= 500;
    let ok_adv = call(&json!({
        "op": "verify_checkpoint_progression",
        "previous": prev,
        "current": adv,
    }));
    assert!(ok_adv.ok);
    assert_eq!(
        ok_adv.result,
        Some(json!({
            "valid": true,
            "network_id": "net-alpha",
            "previous_audit_seq": 10,
            "current_audit_seq": 15,
            "previous_ledger_seq": 42,
            "current_ledger_seq": 50,
        }))
    );

    // Audit sequence rollback -> rollback_detected (field = audit_seq).
    let mut audit_rb = prev.clone();
    audit_rb.audit_seq = 9;
    audit_rb.backup_seq = 8;
    let r = call(
        &json!({"op": "verify_checkpoint_progression", "previous": prev, "current": audit_rb}),
    );
    let err = r.error.unwrap();
    assert_eq!(err.code, "rollback_detected");
    assert_eq!(err.field.as_deref(), Some("audit_seq"));
    assert_eq!(err.detail.as_deref(), Some("audit_seq_rollback"));

    // Ledger sequence rollback -> rollback_detected (field = ledger_seq).
    let mut ledger_rb = prev.clone();
    ledger_rb.ledger_seq = 41;
    let r = call(
        &json!({"op": "verify_checkpoint_progression", "previous": prev, "current": ledger_rb}),
    );
    let err = r.error.unwrap();
    assert_eq!(err.code, "rollback_detected");
    assert_eq!(err.field.as_deref(), Some("ledger_seq"));
    assert_eq!(err.detail.as_deref(), Some("ledger_seq_rollback"));

    // Backup sequence rollback -> rollback_detected (field = backup_seq).
    let mut backup_rb = prev.clone();
    backup_rb.backup_seq = 6;
    let r = call(
        &json!({"op": "verify_checkpoint_progression", "previous": prev, "current": backup_rb}),
    );
    let err = r.error.unwrap();
    assert_eq!(err.code, "rollback_detected");
    assert_eq!(err.field.as_deref(), Some("backup_seq"));
    assert_eq!(err.detail.as_deref(), Some("backup_seq_rollback"));

    // Same audit_seq with different audit_hash -> equivocation_detected.
    let mut equiv = prev.clone();
    equiv.audit_hash = "c".repeat(64);
    equiv.backup_seq = 8;
    let r =
        call(&json!({"op": "verify_checkpoint_progression", "previous": prev, "current": equiv}));
    let err = r.error.unwrap();
    assert_eq!(err.code, "equivocation_detected");
    assert_eq!(err.field.as_deref(), Some("audit_hash"));
    assert_eq!(err.detail.as_deref(), Some("audit_hash_equivocation"));

    // Network ID mismatch -> network_id_mismatch with zero echo.
    let mut other_net = prev.clone();
    other_net.network_id = "secret-other-network".to_string();
    let raw_net = call_raw(&json!({
        "op": "verify_checkpoint_progression",
        "previous": prev,
        "current": other_net,
    }));
    assert!(!raw_net.contains("secret-other-network"));
    assert!(!raw_net.contains("net-alpha"));
    let parsed_net: EvalResponse = serde_json::from_str(&raw_net).unwrap();
    assert_eq!(parsed_net.error.unwrap().code, "network_id_mismatch");

    // Invalid payload invariants (negative seq, inconsistent audit_hash state).
    let mut neg_prev = prev.clone();
    neg_prev.audit_seq = -1;
    let r_neg = call(
        &json!({"op": "verify_checkpoint_progression", "previous": neg_prev, "current": prev}),
    );
    assert_eq!(r_neg.error.unwrap().code, "invalid_payload");

    let mut bad_hash = prev.clone();
    bad_hash.audit_seq = 0;
    let r_hash = call(
        &json!({"op": "verify_checkpoint_progression", "previous": prev, "current": bad_hash}),
    );
    assert_eq!(r_hash.error.unwrap().code, "invalid_payload");
}

// ---------------------------------------------------------------------------
// Strict deny_unknown_fields across EVERY new op (top-level and nested)
// ---------------------------------------------------------------------------

#[test]
fn verify_snapshot_covers_credit_problems_unposted_entries_system_debits_and_order_independence() {
    // Valid snapshot with system account debit + member trade + reversal.
    let valid_req = json!({
        "op": "verify_snapshot",
        "network_id": "net-full",
        "policies": [{"network_id": "net-full", "version": 1, "default_credit_limit": 100}],
        "accounts": [
            {"network_id": "net-full", "id": "sys", "is_system": true, "balance": -50},
            {"network_id": "net-full", "id": "alice", "is_system": false, "balance": "-10"},
            {"network_id": "net-full", "id": "bob", "is_system": false, "balance": 60},
        ],
        "transactions": [
            {"network_id": "net-full", "id": "t1", "kind": "grant", "status": "completed", "amount": 50, "reversed_total": 0},
            {"network_id": "net-full", "id": "t2", "kind": "trade", "status": "completed", "amount": "100", "reversed_total": "40"},
            {"network_id": "net-full", "id": "t3", "kind": "reversal", "status": "completed", "amount": 40, "reversed_total": 0, "original_tx_id": "t2"},
        ],
        "entries": [
            {"network_id": "net-full", "id": "e1", "tx_id": "t1", "account_id": "sys", "amount": -50, "ledger_seq": 1, "posted_at": 1000},
            {"network_id": "net-full", "id": "e2", "tx_id": "t1", "account_id": "alice", "amount": 50, "ledger_seq": 1, "posted_at": 1000},
            {"network_id": "net-full", "id": "e3", "tx_id": "t2", "account_id": "alice", "amount": -100, "ledger_seq": 2, "posted_at": 2000},
            {"network_id": "net-full", "id": "e4", "tx_id": "t2", "account_id": "bob", "amount": 100, "ledger_seq": 2, "posted_at": 2000},
            {"network_id": "net-full", "id": "e5", "tx_id": "t3", "account_id": "bob", "amount": -40, "ledger_seq": 3, "posted_at": 3000},
            {"network_id": "net-full", "id": "e6", "tx_id": "t3", "account_id": "alice", "amount": 40, "ledger_seq": 3, "posted_at": 3000},
        ],
        "credit_checks": [
            {
                "entry_id": "e1", "network_id": "net-full",
                "evidence": {
                    "kind": "witness", "checked_at": 1000, "policy_version": 1,
                    "balance_before": 0, "is_system": true, "effective_limit": 100
                }
            },
            {
                "entry_id": "e3", "network_id": "net-full",
                "evidence": {
                    "kind": "witness", "checked_at": 2000, "policy_version": 1,
                    "balance_before": "50", "is_system": false, "effective_limit": "100"
                }
            },
            {
                "entry_id": "e5", "network_id": "net-full",
                "evidence": {
                    "kind": "witness", "checked_at": 3000, "policy_version": 1,
                    "balance_before": 100, "is_system": false, "effective_limit": 100
                }
            },
        ],
    });
    let r_valid = call(&valid_req);
    assert!(r_valid.ok, "{:?}", r_valid.error);
    let o_valid = r_valid.result.unwrap();
    assert_eq!(o_valid["ok"], json!(true));
    assert_eq!(o_valid["credit_coverage"]["system_debits"], json!(1));
    assert_eq!(o_valid["credit_coverage"]["checked_debits"], json!(2));

    // Reversed row order yields identical output.
    let mut rev_req = valid_req.clone();
    for field in ["accounts", "transactions", "entries", "credit_checks"] {
        rev_req[field].as_array_mut().unwrap().reverse();
    }
    assert_eq!(call(&rev_req).result.unwrap(), o_valid);

    // Check 2 unposted_has_entries + Check 5 evidence_on_non_debit / missing_witness /
    // missing_policy / invalid_policy_version / evidence_mismatch / limit_mismatch /
    // prior_balance_mismatch.
    let mut unposted = valid_req.clone();
    unposted["transactions"][0]["status"] = json!("proposed");
    let f_unposted = call(&unposted).result.unwrap()["findings"].clone();
    assert!(f_unposted
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["kind"] == json!("unposted_has_entries")));

    let mut on_credit = valid_req.clone();
    on_credit["credit_checks"]
        .as_array_mut()
        .unwrap()
        .push(json!({"entry_id": "e2", "network_id": "net-full", "evidence": {"kind": "legacy_unverified"}}));
    let f_credit = call(&on_credit).result.unwrap()["findings"].clone();
    assert!(f_credit
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["problem"]["kind"] == json!("evidence_on_non_debit")));

    let mut missing_w = valid_req.clone();
    missing_w["credit_checks"].as_array_mut().unwrap().pop();
    let o_missing_w = call(&missing_w).result.unwrap();
    assert_eq!(
        o_missing_w["credit_coverage"]["unverifiable_debits"],
        json!(1)
    );
    assert!(o_missing_w["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["problem"]["kind"] == json!("missing_witness")));

    let mut missing_pol = valid_req.clone();
    missing_pol["credit_checks"][1]["evidence"]["policy_version"] = json!(99);
    assert!(call(&missing_pol).result.unwrap()["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["problem"]["kind"] == json!("missing_policy")));

    let mut invalid_pol = valid_req.clone();
    invalid_pol["credit_checks"][1]["evidence"]["policy_version"] = json!(0);
    assert!(call(&invalid_pol).result.unwrap()["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["problem"]["kind"] == json!("invalid_policy_version")));

    let mut ev_mismatch = valid_req.clone();
    ev_mismatch["credit_checks"][1]["network_id"] = json!("other-net");
    assert!(call(&ev_mismatch).result.unwrap()["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["problem"]["kind"] == json!("evidence_mismatch")));

    let mut lim_mismatch = valid_req.clone();
    lim_mismatch["credit_checks"][1]["evidence"]["effective_limit"] = json!("999");
    assert!(call(&lim_mismatch).result.unwrap()["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["problem"]["kind"] == json!("limit_mismatch")));

    let mut prior_mismatch = valid_req.clone();
    prior_mismatch["credit_checks"][1]["evidence"]["balance_before"] = json!("49");
    assert!(call(&prior_mismatch).result.unwrap()["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f["problem"]["kind"] == json!("prior_balance_mismatch")));
}

#[test]
fn verify_anchor_against_chains_handles_empty_v2_rewrites_tamper_and_mixed_scope() {
    let plat_chain = make_audit_chain("", 3, 1_000, "plat");
    let net_chain = make_audit_chain("net-1", 3, 2_000, "net1");
    let live_db_id = anchor_db_id_from_events(plat_chain.iter().chain(net_chain.iter()));

    // Empty v2 anchor permits post-anchor writes with scopes_checked == 0.
    let empty_v2 = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-20T00:00:00Z".to_string(),
        db_id: String::new(),
        networks: Vec::new(),
        platform: Some(AnchorCheckpoint {
            seq: 0,
            hash: String::new(),
        }),
        mac: None,
    };
    let rep_empty = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": empty_v2,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": net_chain },
    }));
    assert!(rep_empty.ok);
    let o_empty = rep_empty.result.unwrap();
    assert_eq!(o_empty["ok"], json!(true));
    assert_eq!(o_empty["scopes_checked"], json!(0));

    let anchor = AuditAnchor {
        version: ANCHOR_VERSION_V2,
        created_at: "2026-12-20T00:00:00Z".to_string(),
        db_id: live_db_id.clone(),
        networks: vec![AnchorNetwork {
            network_id: "net-1".to_string(),
            slug: "alpha".to_string(),
            seq: 2,
            hash: net_chain[1].hash.clone(),
        }],
        platform: Some(AnchorCheckpoint {
            seq: 2,
            hash: plat_chain[1].hash.clone(),
        }),
        mac: None,
    };

    // Rewritten network history -> ScopeHashMismatch.
    let alt_net = make_audit_chain("net-1", 3, 9_000, "rewritten");
    let rep_rewrite = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": anchor,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": alt_net },
    }));
    let out_rw = rep_rewrite.result.unwrap();
    assert_eq!(out_rw["ok"], json!(false));
    assert!(out_rw["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f.get("ScopeHashMismatch").is_some()));

    // Tampered live event content -> ScopeChainInvalid.
    let mut tampered_net = net_chain.clone();
    tampered_net[2].reason = "tampered".to_string();
    let rep_tamper = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": anchor,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": tampered_net },
    }));
    let out_t = rep_tamper.result.unwrap();
    assert_eq!(out_t["ok"], json!(false));
    assert!(out_t["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f.get("ScopeChainInvalid").is_some()));

    // Misplaced scope event -> MixedScopeEvent.
    let foreign_events = make_audit_chain("net-other", 3, 2_000, "foreign");
    let rep_mixed = call(&json!({
        "op": "verify_anchor_against_chains",
        "anchor": anchor,
        "live_db_id": live_db_id,
        "platform_events": plat_chain,
        "network_events": { "net-1": foreign_events },
    }));
    let out_m = rep_mixed.result.unwrap();
    assert_eq!(out_m["ok"], json!(false));
    assert!(out_m["findings"]
        .as_array()
        .unwrap()
        .iter()
        .any(|f| f.get("MixedScopeEvent").is_some()));
}

#[test]
fn verify_checkpoint_genesis_and_debug_redaction_across_all_new_ops() {
    let op1 = signer(0x71, "secret-signer-1");
    let genesis = CheckpointPayload {
        network_id: String::new(),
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

    // Genesis progression to seq 1 passes.
    let prog = call(&json!({
        "op": "verify_checkpoint_progression",
        "previous": genesis,
        "current": first,
    }));
    assert!(prog.ok, "{:?}", prog.error);

    // Genesis checkpoint against empty audit chain passes for both single & quorum.
    let signed_gen = op1.sign_checkpoint(&genesis).unwrap();
    let single_gen = call(&json!({
        "op": "verify_checkpoint_against_audit_chain",
        "public_key_hex": op1.public_key().to_hex(),
        "expected_signer_id": "secret-signer-1",
        "checkpoint": signed_gen,
        "events": [],
        "expected_head": null,
        "live_ledger_seq": 0,
    }));
    assert!(single_gen.ok, "{:?}", single_gen.error);

    let mut q_gen = QuorumCheckpoint::new(genesis.clone());
    q_gen.push_signed(&signed_gen).unwrap();
    let quorum_gen = call(&json!({
        "op": "verify_quorum_checkpoint_against_audit_chain",
        "checkpoint": q_gen,
        "threshold": 1,
        "trusted_signers": {"secret-signer-1": op1.public_key().to_hex()},
        "events": [],
        "live_ledger_seq": 0,
    }));
    assert!(quorum_gen.ok, "{:?}", quorum_gen.error);

    // All new EvalRequest variants redact identifiers in Debug output.
    let secret_payload = CheckpointPayload {
        network_id: "secret-network-canary".to_string(),
        audit_seq: 0,
        audit_hash: String::new(),
        ledger_seq: 0,
        backup_seq: 0,
        created_at_ms: 0,
    };
    let secret_signed = op1.sign_checkpoint(&secret_payload).unwrap();
    let mut secret_quorum = QuorumCheckpoint::new(secret_payload.clone());
    secret_quorum.push_signed(&secret_signed).unwrap();

    for req in [
        json!({
            "op": "verify_checkpoint_quorum",
            "checkpoint": secret_quorum,
            "threshold": 1,
            "trusted_signers": {"secret-signer-1": op1.public_key().to_hex()},
        }),
        json!({
            "op": "verify_checkpoint_against_audit_chain",
            "public_key_hex": op1.public_key().to_hex(),
            "expected_signer_id": "secret-signer-1",
            "checkpoint": secret_signed,
            "events": [],
            "live_ledger_seq": 0,
        }),
        json!({
            "op": "verify_quorum_checkpoint_against_audit_chain",
            "checkpoint": secret_quorum,
            "threshold": 1,
            "trusted_signers": {"secret-signer-1": op1.public_key().to_hex()},
            "events": [],
            "live_ledger_seq": 0,
        }),
        json!({
            "op": "verify_checkpoint_progression",
            "previous": secret_payload,
            "current": secret_payload,
        }),
    ] {
        let parsed: EvalRequest = serde_json::from_value(req).expect("parse");
        let dbg = format!("{parsed:?}");
        assert!(dbg.contains("[REDACTED]"), "{dbg}");
        assert!(!dbg.contains("secret-network-canary"), "{dbg}");
        assert!(!dbg.contains("secret-signer-1"), "{dbg}");
    }
}

// ---------------------------------------------------------------------------
// Strict deny_unknown_fields across EVERY new op (top-level and nested)
// ---------------------------------------------------------------------------

#[test]
fn all_new_offline_verifier_ops_deny_unknown_fields() {
    let op1 = signer(0x01, "op-1");
    let genesis = CheckpointPayload {
        network_id: "net-deny".to_string(),
        audit_seq: 0,
        audit_hash: String::new(),
        ledger_seq: 0,
        backup_seq: 1,
        created_at_ms: 1_700_000_000_000,
    };
    let signed = op1.sign_checkpoint(&genesis).unwrap();
    let mut q_cp = QuorumCheckpoint::new(genesis.clone());
    q_cp.push_signed(&signed).unwrap();

    let empty_anchor = json!({
        "version": 2,
        "created_at": "2026-12-20T00:00:00Z",
        "db_id": "",
        "networks": [],
        "platform": {"seq": 0, "hash": ""},
    });

    // Verify each base request succeeds before adding an unknown field, proving
    // rejection is non-vacuous.
    let top_level_bases = [
        json!({
            "op": "verify_snapshot",
            "network_id": "net",
            "policies": [],
            "accounts": [],
            "transactions": [],
            "entries": [],
            "credit_checks": [],
        }),
        json!({
            "op": "verify_anchor_against_chains",
            "anchor": empty_anchor,
            "live_db_id": "",
            "platform_events": [],
            "network_events": {},
        }),
        json!({
            "op": "verify_checkpoint_quorum",
            "checkpoint": q_cp,
            "threshold": 1,
            "trusted_signers": {"op-1": op1.public_key().to_hex()},
        }),
        json!({
            "op": "verify_checkpoint_against_audit_chain",
            "public_key_hex": op1.public_key().to_hex(),
            "checkpoint": signed,
            "events": [],
            "live_ledger_seq": 0,
        }),
        json!({
            "op": "verify_quorum_checkpoint_against_audit_chain",
            "checkpoint": q_cp,
            "threshold": 1,
            "trusted_signers": {"op-1": op1.public_key().to_hex()},
            "events": [],
            "live_ledger_seq": 0,
        }),
        json!({
            "op": "verify_checkpoint_progression",
            "previous": genesis,
            "current": genesis,
        }),
    ];

    for mut base in top_level_bases {
        let ok_res = call(&base);
        assert!(
            ok_res.ok,
            "base request must succeed: {base} -> {:?}",
            ok_res.error
        );
        base["extra"] = json!(1);
        let bad_res = call(&base);
        assert!(!bad_res.ok, "expected invalid_request for {base}");
        assert_eq!(bad_res.error.unwrap().code, "invalid_request");
    }

    // Nested structs also deny unknown fields.
    let nested_cases = [
        json!({
            "op": "verify_snapshot",
            "network_id": "net",
            "policies": [{"network_id": "net", "version": 1, "default_credit_limit": "10", "extra": 1}],
            "accounts": [],
            "transactions": [],
            "entries": [],
            "credit_checks": [],
        }),
        json!({
            "op": "verify_snapshot",
            "network_id": "net",
            "policies": [],
            "accounts": [{"network_id": "net", "id": "a1", "is_system": false, "balance": "0", "extra": 1}],
            "transactions": [],
            "entries": [],
            "credit_checks": [],
        }),
        json!({
            "op": "verify_snapshot",
            "network_id": "net",
            "policies": [],
            "accounts": [],
            "transactions": [{"network_id": "net", "id": "t1", "kind": "trade", "status": "proposed", "amount": "1", "reversed_total": "0", "extra": 1}],
            "entries": [],
            "credit_checks": [],
        }),
        json!({
            "op": "verify_snapshot",
            "network_id": "net",
            "policies": [],
            "accounts": [],
            "transactions": [],
            "entries": [{"network_id": "net", "id": "e1", "tx_id": "t1", "account_id": "a1", "amount": "1", "ledger_seq": 1, "posted_at": 1, "extra": 1}],
            "credit_checks": [],
        }),
        json!({
            "op": "verify_snapshot",
            "network_id": "net",
            "policies": [],
            "accounts": [],
            "transactions": [],
            "entries": [],
            "credit_checks": [{"entry_id": "e1", "network_id": "net", "evidence": {"kind": "legacy_unverified"}, "extra": 1}],
        }),
        json!({
            "op": "verify_checkpoint_progression",
            "previous": {
                "network_id": "net-deny",
                "audit_seq": 0,
                "audit_hash": "",
                "ledger_seq": 0,
                "backup_seq": 1,
                "created_at_ms": 0,
                "extra": 1,
            },
            "current": genesis,
        }),
        json!({
            "op": "verify_checkpoint_quorum",
            "checkpoint": {
                "payload": genesis,
                "attestations": [{"signer_id": "op-1", "signature_hex": signed.signature_hex, "extra": 1}],
            },
            "threshold": 1,
            "trusted_signers": {"op-1": op1.public_key().to_hex()},
        }),
        json!({
            "op": "verify_checkpoint_against_audit_chain",
            "public_key_hex": op1.public_key().to_hex(),
            "checkpoint": signed,
            "events": [],
            "expected_head": {"seq": 1, "hash": "a".repeat(64), "extra": 1},
            "live_ledger_seq": 0,
        }),
        json!({
            "op": "verify_anchor_against_chains",
            "anchor": empty_anchor,
            "live_db_id": "",
            "platform_events": [{"seq": 1, "occurred_at_ms": 1, "extra": 1}],
            "network_events": {},
        }),
    ];

    for req in nested_cases {
        let res = call(&req);
        assert!(!res.ok, "expected invalid_request for {req}");
        assert_eq!(
            res.error.unwrap().code,
            "invalid_request",
            "unexpected error for {req}"
        );
    }
}
