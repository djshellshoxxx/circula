//! Integration and conformance vector tests for the expanded WASM protocol operations:
//! `add_checked`, `reserved_outgoing`, `budget_step`, `signal_preflight`,
//! `verify_rollback_anchor`, `service_payload_fingerprint`, `audit_key_ref`, and
//! `negotiate_version`.

use circula_crypto::manifest::{parse_manifest_json, sign_manifest_v2};
use circula_crypto::replay::audit_key_ref as crypto_audit_key_ref;
use circula_crypto::secret::SecretBytes;
use circula_wasm::{eval_json, EvalRequest, EvalResponse};
use serde_json::{json, Value};
use std::path::Path;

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

#[test]
fn add_checked_matches_cps001_money_model_vectors_and_canonical_integers() {
    let model = read_repo_json("../../../../docs/protocols/money-model.json");
    let mut checked_count = 0;
    for vec in model["vectors"].as_array().expect("vectors") {
        let input = &vec["input"];
        if input["op"] != "checked" {
            continue;
        }
        checked_count += 1;
        let res = call(&json!({
            "op": "add_checked",
            "a": input["a"],
            "b": input["b"],
        }));
        assert!(res.ok, "unexpected error for {vec}: {:?}", res.error);
        let result = res.result.expect("result");
        assert_eq!(result["ok"], vec["expected"]["ok"], "vector {vec}");
        assert_eq!(result["value"], vec["expected"]["value"], "vector {vec}");
    }
    assert!(
        checked_count >= 3,
        "expected checked vectors in money-model.json"
    );

    // JSON integers and canonical decimal strings both work.
    let res = call(&json!({"op": "add_checked", "a": 40, "b": "-15"}));
    assert!(res.ok);
    assert_eq!(res.result, Some(json!({"ok": true, "value": "25"})));

    // Non-canonical decimal text is rejected cleanly with invalid_request.
    for bad in ["+1", "007", "-0", " 1"] {
        let res = call(&json!({"op": "add_checked", "a": bad, "b": "1"}));
        assert!(!res.ok);
        assert_eq!(res.error.unwrap().code, "invalid_request");
    }
}

#[test]
fn reserved_outgoing_enforces_cps004_sql_predicates_and_overflow() {
    let req_json = json!({
        "op": "reserved_outgoing",
        "network_id": "net-1",
        "payer_account_id": "acc-payer",
        "now_ms": "1000",
        "rows": [
            // Counts: same network, payer_account, proposed, trade, expires_at > 1000, payer_member == created_by
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": 1001,
                "amount": "250"
            },
            // Counts as well (JSON integer amount + string expiry)
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": "2000",
                "amount": 150
            },
            // Excluded: exact expiry (expires_at == now_ms)
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": 1000,
                "amount": "999"
            },
            // Excluded: SQL NULL expiry never satisfies expires_at > now_ms
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": null,
                "amount": "999"
            },
            // Excluded: request created by payee (no payer consent)
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-2",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": 5000,
                "amount": "999"
            },
            // Excluded: system account (payer_member_id = null)
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": null,
                "created_by": "mem-1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": 5000,
                "amount": "999"
            },
            // Excluded: foreign network, completed status, non-trade kind
            {
                "network_id": "net-2",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": 5000,
                "amount": "999"
            },
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-1",
                "status": "completed",
                "kind": "trade",
                "expires_at_ms": 5000,
                "amount": "999"
            },
            {
                "network_id": "net-1",
                "payer_account_id": "acc-payer",
                "payer_member_id": "mem-1",
                "created_by": "mem-1",
                "status": "proposed",
                "kind": "grant",
                "expires_at_ms": 5000,
                "amount": "999"
            }
        ]
    });

    // Debug output redacts row identifiers.
    let parsed: EvalRequest = serde_json::from_value(req_json.clone()).expect("parse");
    let dbg = format!("{parsed:?}");
    assert!(!dbg.contains("mem-1"));
    assert!(!dbg.contains("mem-2"));

    let res = call(&req_json);
    assert!(res.ok, "{:?}", res.error);
    assert_eq!(res.result, Some(json!({"reserved": "400"})));

    // Overflowing sum fails with code "overflow".
    let overflow = call(&json!({
        "op": "reserved_outgoing",
        "network_id": "net-1",
        "payer_account_id": "acc-1",
        "now_ms": 0,
        "rows": [
            {
                "network_id": "net-1",
                "payer_account_id": "acc-1",
                "payer_member_id": "m1",
                "created_by": "m1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": 10,
                "amount": "9223372036854775807"
            },
            {
                "network_id": "net-1",
                "payer_account_id": "acc-1",
                "payer_member_id": "m1",
                "created_by": "m1",
                "status": "proposed",
                "kind": "trade",
                "expires_at_ms": 10,
                "amount": "1"
            }
        ]
    }));
    assert!(!overflow.ok);
    assert_eq!(overflow.error.unwrap().code, "overflow");
}

#[test]
fn budget_step_matches_all_cps007_budget_traces() {
    let data = read_repo_json("../../../../docs/protocols/budget-traces.json");
    assert_eq!(data["protocol"], "CPS-007");
    let traces = data["traces"].as_array().expect("traces");
    assert_eq!(traces.len(), 6);

    for trace in traces {
        let trace_id = trace["id"].as_str().unwrap();
        let init = trace["initial"].as_array().unwrap();
        let mut limit = init[0].as_str().unwrap().to_string();
        let mut committed = init[1].as_str().unwrap().to_string();
        let mut spent = init[2].as_str().unwrap().to_string();

        for (step_idx, step) in trace["steps"].as_array().unwrap().iter().enumerate() {
            let action = step[0].as_str().unwrap();
            let amount = step[1].as_str().unwrap();
            let want_status = step[2].as_str().unwrap();
            let want_state = step[3].as_array().unwrap();
            let want_valid = step[4].as_bool().unwrap();
            let want_remaining = step[5].as_str().unwrap();

            let res = call(&json!({
                "op": "budget_step",
                "budget": {
                    "limit": limit,
                    "committed": committed,
                    "spent": spent,
                },
                "action": action,
                "amount": amount,
            }));

            if want_status == "ok" {
                assert!(
                    res.ok,
                    "trace {trace_id} step {step_idx} failed: {:?}",
                    res.error
                );
                let out = res.result.unwrap();
                assert_eq!(out["limit"], want_state[0], "{trace_id}#{step_idx}");
                assert_eq!(out["committed"], want_state[1], "{trace_id}#{step_idx}");
                assert_eq!(out["spent"], want_state[2], "{trace_id}#{step_idx}");
                assert_eq!(out["valid"], json!(want_valid), "{trace_id}#{step_idx}");
                assert_eq!(
                    out["remaining"],
                    json!(want_remaining),
                    "{trace_id}#{step_idx}"
                );
                limit = out["limit"].as_str().unwrap().to_string();
                committed = out["committed"].as_str().unwrap().to_string();
                spent = out["spent"].as_str().unwrap().to_string();
            } else {
                assert!(
                    !res.ok,
                    "trace {trace_id} step {step_idx} expected error {want_status}"
                );
                assert_eq!(
                    res.error.unwrap().code,
                    want_status,
                    "{trace_id}#{step_idx}"
                );
                // On refusal the state remains unchanged, matching the trace.
                assert_eq!(limit, want_state[0].as_str().unwrap());
                assert_eq!(committed, want_state[1].as_str().unwrap());
                assert_eq!(spent, want_state[2].as_str().unwrap());
            }
        }
    }

    // Non-canonical decimal text is rejected.
    let bad = call(&json!({
        "op": "budget_step",
        "budget": {"limit": "+10", "committed": "0", "spent": "0"},
        "action": "reserve",
        "amount": "1"
    }));
    assert!(!bad.ok);
    assert_eq!(bad.error.unwrap().code, "invalid_request");
}

#[test]
fn signal_preflight_matches_all_cps010_vectors_and_redacts_identities() {
    fn account(member: &str) -> &'static str {
        match member {
            "A" => "account-3",
            "B" => "account-2",
            "C" => "account-1",
            _ => panic!("unknown fixture member {member}"),
        }
    }

    let data = read_repo_json("../../../../docs/protocols/signal-vectors.json");
    assert_eq!(data["protocol"], "CPS-010");
    let cases = data["cases"].as_array().expect("cases");
    assert_eq!(cases.len(), 32);

    for case in cases {
        let id = case["id"].as_str().unwrap();
        let input = &case["input"];
        let kind = input["kind"].as_str().unwrap();
        let member = input["member"].as_str().unwrap();
        let trigger = if kind == "velocity" {
            json!({"kind": "velocity", "member": member})
        } else {
            let other = input["other"].as_str().unwrap();
            json!({
                "kind": "reciprocal",
                "payer": {"member": member, "account": account(member)},
                "payee": {"member": other, "account": account(other)},
            })
        };
        let history: Vec<Value> = input["history"]
            .as_array()
            .unwrap()
            .iter()
            .map(|row| {
                json!({
                    "network": row["network"],
                    "trade": row["kind"] == "trade",
                    "creator": row["creator"],
                    "payer": account(row["payer"].as_str().unwrap()),
                    "payee": account(row["payee"].as_str().unwrap()),
                    "completed": row["completed"],
                    "age_ms": row["age_ms"],
                })
            })
            .collect();
        let prior: Vec<Value> = input["prior"]
            .as_array()
            .unwrap()
            .iter()
            .map(|row| {
                json!({
                    "network": row["network"],
                    "kind": row["kind"],
                    "member": row["member"],
                    "other": row["other"],
                    "period_start_ms": row["period_start_ms"],
                })
            })
            .collect();

        let req = json!({
            "op": "signal_preflight",
            "network": "N",
            "now_ms": input["now_ms"],
            "rule": {
                "enabled": input["enabled"],
                "threshold": input["threshold"],
                "window_ms": input["window_ms"],
            },
            "trigger": trigger,
            "history": history,
            "prior": prior,
        });
        let res = call(&req);
        assert!(res.ok, "case {id} failed: {:?}", res.error);
        let out = res.result.unwrap();
        let exp = &case["expected"];
        assert_eq!(out["observed"], exp["observed"], "case {id}");
        assert_eq!(out["candidate"], exp["raised"], "case {id}");
        assert_eq!(out["key"]["network"], json!("N"), "case {id}");
        assert_eq!(out["key"]["kind"], json!(kind), "case {id}");
        assert_eq!(out["key"]["member"], exp["member"], "case {id}");
        assert_eq!(
            out["key"]["other"].as_str().unwrap_or(""),
            exp["other"].as_str().unwrap(),
            "case {id}"
        );
        assert_eq!(
            out["key"]["period_start_ms"], exp["period_start_ms"],
            "case {id}"
        );
    }

    // Debug and error redaction: member, account, network, and listing IDs must NEVER appear.
    let sensitive_req = json!({
        "op": "signal_preflight",
        "network": "net-secret-id",
        "now_ms": 0,
        "rule": {"enabled": true, "threshold": 0, "window_ms": 60_000},
        "trigger": {
            "kind": "reciprocal",
            "payer": {"member": "member-secret-a", "account": "acct-secret-1"},
            "payee": {"member": "member-secret-b", "account": "acct-secret-2"}
        },
        "history": [],
        "prior": []
    });
    let parsed: EvalRequest = serde_json::from_value(sensitive_req.clone()).expect("parse");
    let dbg = format!("{parsed:?}");
    assert!(dbg.contains("SignalInput([REDACTED])"), "{dbg}");
    for needle in [
        "net-secret-id",
        "member-secret-a",
        "member-secret-b",
        "acct-secret-1",
        "acct-secret-2",
    ] {
        assert!(!dbg.contains(needle), "Debug leaked {needle}: {dbg}");
    }

    // Policy error must not leak any identifier.
    let raw_err = call_raw(&sensitive_req);
    let parsed_err: EvalResponse = serde_json::from_str(&raw_err).unwrap();
    assert!(!parsed_err.ok);
    assert_eq!(parsed_err.error.unwrap().code, "invalid_policy");
    for needle in [
        "net-secret-id",
        "member-secret-a",
        "member-secret-b",
        "acct-secret-1",
        "acct-secret-2",
    ] {
        assert!(
            !raw_err.contains(needle),
            "Error leaked {needle}: {raw_err}"
        );
    }

    // Unknown field (e.g. listing_id) fails closed without echoing its value.
    let listing_probe = json!({
        "op": "signal_preflight",
        "network": "net-1",
        "now_ms": 0,
        "listing_id": "listing-secret-99",
        "rule": {"enabled": true, "threshold": 1, "window_ms": 60_000},
        "trigger": {"kind": "velocity", "member": "member-secret-a"},
        "history": [],
        "prior": []
    });
    let listing_raw = call_raw(&listing_probe);
    assert!(!listing_raw.contains("listing-secret-99"));
    assert!(!listing_raw.contains("member-secret-a"));
    let listing_res: EvalResponse = serde_json::from_str(&listing_raw).unwrap();
    assert_eq!(listing_res.error.unwrap().code, "invalid_request");

    // Period overflow returns "overflow" and empty identity returns "validation-failed".
    let overflow = call(&json!({
        "op": "signal_preflight",
        "network": "N",
        "now_ms": i64::MIN,
        "rule": {"enabled": true, "threshold": 1, "window_ms": 60_000},
        "trigger": {"kind": "velocity", "member": "A"},
        "history": [],
        "prior": []
    }));
    assert_eq!(overflow.error.unwrap().code, "overflow");

    let empty_id = call(&json!({
        "op": "signal_preflight",
        "network": "",
        "now_ms": 0,
        "rule": {"enabled": true, "threshold": 1, "window_ms": 60_000},
        "trigger": {"kind": "velocity", "member": "A"},
        "history": [],
        "prior": []
    }));
    assert_eq!(empty_id.error.unwrap().code, "validation-failed");
}

#[test]
fn verify_rollback_anchor_matches_go_fixtures_and_redacts_keys() {
    let anchor_str = include_str!("../../circula-crypto/tests/rollback-anchor.json");
    let manifest_str = include_str!("../../circula-crypto/tests/rollback-manifest.json");
    let anchor_val: Value = serde_json::from_str(anchor_str).unwrap();
    let manifest_val: Value = serde_json::from_str(manifest_str).unwrap();
    let key_utf8 = "rollback-parity-fixture";
    let key_hex: String = key_utf8.bytes().map(|b| format!("{b:02x}")).collect();

    // Valid fixture with anchor as JSON string and key_utf8.
    let req_str = json!({
        "op": "verify_rollback_anchor",
        "manifest": manifest_val,
        "anchor": anchor_str,
        "key_utf8": key_utf8,
    });
    let parsed: EvalRequest = serde_json::from_value(req_str.clone()).expect("parse");
    let dbg = format!("{parsed:?}");
    assert!(!dbg.contains(key_utf8), "Debug leaked key_utf8: {dbg}");
    assert!(dbg.contains("[REDACTED]"));

    let res = call(&req_str);
    assert!(res.ok, "{:?}", res.error);
    assert_eq!(
        res.result,
        Some(json!({
            "valid": true,
            "backup_seq": 7,
            "schema_version": 23
        }))
    );

    // Valid fixture with anchor as JSON object and key_hex.
    let res_obj = call(&json!({
        "op": "verify_rollback_anchor",
        "manifest": manifest_val,
        "anchor": anchor_val,
        "key_hex": key_hex,
    }));
    assert!(res_obj.ok, "{:?}", res_obj.error);

    // Supplying neither or both keys returns invalid_request.
    for bad_keys in [
        json!({"op": "verify_rollback_anchor", "manifest": manifest_val, "anchor": anchor_val}),
        json!({
            "op": "verify_rollback_anchor",
            "manifest": manifest_val,
            "anchor": anchor_val,
            "key_utf8": key_utf8,
            "key_hex": key_hex,
        }),
    ] {
        let r = call(&bad_keys);
        assert!(!r.ok);
        assert_eq!(r.error.unwrap().code, "invalid_request");
    }

    // Tampered manifest signature -> invalid_manifest.
    let mut bad_manifest = manifest_val.clone();
    bad_manifest["backup_seq"] = json!(43);
    let r = call(&json!({
        "op": "verify_rollback_anchor",
        "manifest": bad_manifest,
        "anchor": anchor_str,
        "key_utf8": key_utf8,
    }));
    assert_eq!(r.error.unwrap().code, "invalid_manifest");

    // Forged anchor -> invalid_anchor (never echoes key).
    let mut bad_anchor = anchor_val.clone();
    bad_anchor["backup_seq"] = json!(1);
    let raw_forged = call_raw(&json!({
        "op": "verify_rollback_anchor",
        "manifest": manifest_val,
        "anchor": bad_anchor,
        "key_utf8": key_utf8,
    }));
    assert!(!raw_forged.contains(key_utf8));
    let forged_res: EvalResponse = serde_json::from_str(&raw_forged).unwrap();
    assert_eq!(forged_res.error.unwrap().code, "invalid_anchor");

    // Re-signed regressed manifest -> rollback; same seq with altered sha256 -> equivocation.
    let key = SecretBytes::new(key_utf8.as_bytes());
    let mut regressed = parse_manifest_json(manifest_str.as_bytes()).unwrap();
    regressed.backup_seq -= 1;
    sign_manifest_v2(&mut regressed, &key).unwrap();
    let r = call(&json!({
        "op": "verify_rollback_anchor",
        "manifest": regressed,
        "anchor": anchor_str,
        "key_hex": key_hex,
    }));
    assert_eq!(r.error.unwrap().code, "rollback");

    let mut equivocated = parse_manifest_json(manifest_str.as_bytes()).unwrap();
    equivocated.sha256 = "11".repeat(32);
    sign_manifest_v2(&mut equivocated, &key).unwrap();
    let r = call(&json!({
        "op": "verify_rollback_anchor",
        "manifest": equivocated,
        "anchor": anchor_str,
        "key_hex": key_hex,
    }));
    assert_eq!(r.error.unwrap().code, "equivocation");
}

#[test]
fn service_payload_fingerprint_and_audit_key_ref_match_cps002_vectors() {
    let vectors = read_repo_json("../circula-crypto/tests/service-fingerprints.json");
    let items = vectors.as_array().expect("fingerprint array");
    assert_eq!(items.len(), 5);

    for item in items {
        let req = json!({
            "op": "service_payload_fingerprint",
            "payload": item["payload"],
        });
        // Debug redacts payload fields (note, reason, IDs).
        let parsed: EvalRequest = serde_json::from_value(req.clone()).expect("parse");
        let dbg = format!("{parsed:?}");
        assert!(dbg.contains("ServicePayloadInput([REDACTED])"), "{dbg}");

        let res = call(&req);
        assert!(res.ok, "payload failed: {:?}", res.error);
        assert_eq!(res.result.unwrap()["sha256"], item["sha256"]);
    }

    // Canonical decimal string Amount matches identical JSON integer fingerprint.
    let str_amt = call(&json!({
        "op": "service_payload_fingerprint",
        "payload": {
            "CounterpartyID": "member-b",
            "Direction": "pay",
            "Amount": "60",
            "ListingID": "",
            "Note": ""
        }
    }));
    assert!(str_amt.ok);
    assert_eq!(str_amt.result.unwrap()["sha256"], items[0]["sha256"]);

    // Non-canonical Amount string is rejected cleanly.
    let bad_amt = call(&json!({
        "op": "service_payload_fingerprint",
        "payload": {
            "CounterpartyID": "member-b",
            "Direction": "pay",
            "Amount": "+60",
            "ListingID": "",
            "Note": ""
        }
    }));
    assert_eq!(bad_amt.error.unwrap().code, "invalid_request");

    // audit_key_ref matches circula_crypto::replay::audit_key_ref and redacts keys.
    let secret_key = "idem-secret-sentinel-key";
    let key_req = json!({"op": "audit_key_ref", "key": secret_key});
    let parsed_key: EvalRequest = serde_json::from_value(key_req.clone()).expect("parse");
    let dbg_key = format!("{parsed_key:?}");
    assert!(!dbg_key.contains(secret_key), "Debug leaked key: {dbg_key}");
    assert!(dbg_key.contains("[REDACTED]"));

    let key_res = call(&key_req);
    assert!(key_res.ok);
    assert_eq!(
        key_res.result.unwrap()["key_ref"],
        json!(crypto_audit_key_ref(secret_key).unwrap())
    );

    // Empty key and >255 byte key return fixed errors without echoing key.
    let empty_res = call(&json!({"op": "audit_key_ref", "key": ""}));
    assert_eq!(empty_res.error.unwrap().code, "idempotency-key-required");

    let max_ok = call(&json!({"op": "audit_key_ref", "key": "k".repeat(255)}));
    assert!(max_ok.ok);

    let too_long_key = format!("{}-{}", "secret-sentinel", "x".repeat(250));
    let raw_long = call_raw(&json!({"op": "audit_key_ref", "key": too_long_key}));
    assert!(!raw_long.contains("secret-sentinel"));
    let long_res: EvalResponse = serde_json::from_str(&raw_long).unwrap();
    assert_eq!(long_res.error.unwrap().code, "validation-failed");

    // Owner decision D5: circula.idem.v1 MUST NOT be exposed as a WASM op.
    let unexposed = call(&json!({
        "op": "compute_idempotency_fingerprint",
        "network_id": "n",
        "actor_id": "a",
        "operation": "op",
        "key": "k",
        "payload": ""
    }));
    assert!(!unexposed.ok);
    assert_eq!(unexposed.error.unwrap().code, "invalid_request");
}

#[test]
fn negotiate_version_enforces_cps017_semver_only_and_redacts_invalid_inputs() {
    // Compatible major >= 1 returns lower version.
    let ok_v1 = call(&json!({"op": "negotiate_version", "local": "1.2.0", "peer": "1.0.5"}));
    assert!(ok_v1.ok);
    assert_eq!(
        ok_v1.result,
        Some(json!({
            "compatible": true,
            "version": "1.0.5",
            "major": 1,
            "minor": 0,
            "patch": 5
        }))
    );

    // Compatible 0.x requires matching minor.
    let ok_v0 = call(&json!({"op": "negotiate_version", "local": "0.3.1", "peer": "0.3.9"}));
    assert!(ok_v0.ok);
    assert_eq!(ok_v0.result.unwrap()["version"], json!("0.3.1"));

    // Incompatible major or 0.x minor returns incompatible_version.
    for (local, peer) in [("1.0.0", "2.0.0"), ("0.1.0", "0.2.0"), ("0.9.0", "1.0.0")] {
        let res = call(&json!({"op": "negotiate_version", "local": local, "peer": peer}));
        assert!(!res.ok);
        assert_eq!(res.error.unwrap().code, "incompatible_version");
    }

    // Invalid version text must NEVER be echoed back in errors.
    let raw_bad_local = call_raw(&json!({
        "op": "negotiate_version",
        "local": "hunter2-secret-version",
        "peer": "1.0.0"
    }));
    assert!(!raw_bad_local.contains("hunter2-secret-version"));
    let bad_local: EvalResponse = serde_json::from_str(&raw_bad_local).unwrap();
    let err = bad_local.error.unwrap();
    assert_eq!(err.code, "invalid_version");
    assert_eq!(err.field.as_deref(), Some("local"));
    assert_eq!(err.detail.as_deref(), Some("invalid_format"));

    let raw_bad_peer = call_raw(&json!({
        "op": "negotiate_version",
        "local": "1.0.0",
        "peer": "01.0.0"
    }));
    let bad_peer: EvalResponse = serde_json::from_str(&raw_bad_peer).unwrap();
    let err = bad_peer.error.unwrap();
    assert_eq!(err.code, "invalid_version");
    assert_eq!(err.field.as_deref(), Some("peer"));

    // Owner decision D4: result contains SemVer fields only, no capabilities bitmask.
    let ok_obj = ok_v1.result.unwrap();
    assert!(ok_obj.get("capabilities").is_none());
}

#[test]
fn negotiate_version_rejects_capabilities_and_new_ops_deny_unknown_fields() {
    // Owner decision D4: passing `"capabilities": 7` to `negotiate_version` must
    // fail closed with `invalid_request` instead of being silently ignored.
    let raw = call_raw(&json!({
        "op": "negotiate_version",
        "local": "1.0.0",
        "peer": "1.0.0",
        "capabilities": 7
    }));
    let res: EvalResponse = serde_json::from_str(&raw).expect("valid EvalResponse JSON");
    assert!(!res.ok);
    assert_eq!(res.error.unwrap().code, "invalid_request");

    // All other new PR #226 struct variants also fail closed on unknown fields.
    let anchor_str = include_str!("../../circula-crypto/tests/rollback-anchor.json");
    let manifest_val: Value = serde_json::from_str(include_str!(
        "../../circula-crypto/tests/rollback-manifest.json"
    ))
    .unwrap();
    let cases = [
        json!({"op": "add_checked", "a": "1", "b": "2", "extra": 1}),
        json!({
            "op": "reserved_outgoing",
            "network_id": "net-1",
            "payer_account_id": "acc-1",
            "now_ms": 0,
            "rows": [],
            "extra": 1
        }),
        json!({
            "op": "budget_step",
            "budget": {"limit": "10", "committed": "0", "spent": "0"},
            "action": "reserve",
            "amount": "1",
            "extra": 1
        }),
        json!({
            "op": "verify_rollback_anchor",
            "manifest": manifest_val,
            "anchor": anchor_str,
            "key_utf8": "rollback-parity-fixture",
            "extra": 1
        }),
        json!({
            "op": "service_payload_fingerprint",
            "payload": {"TxID": "tx-1"},
            "extra": 1
        }),
        json!({
            "op": "audit_key_ref",
            "key": "idem-1",
            "extra": 1
        }),
    ];
    for req in cases {
        let res = call(&req);
        assert!(!res.ok, "expected invalid_request for {req}");
        assert_eq!(
            res.error.unwrap().code,
            "invalid_request",
            "unexpected error code for {req}"
        );
    }
}
