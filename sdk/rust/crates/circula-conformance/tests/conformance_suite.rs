use std::fs;
use std::path::{Path, PathBuf};

use circula_conformance::{
    run_all_suites, verify_acceptance_vectors, verify_activity_vectors, verify_atomicity_vectors,
    verify_audit_chain_vectors, verify_budget_traces, verify_capacity_model,
    verify_controller_vectors, verify_dispute_vectors, verify_dual_control_vectors,
    verify_export_vectors, verify_interface_contract, verify_minor_unit_vectors,
    verify_money_model, verify_mutual_credit_vectors, verify_network_scope_vectors,
    verify_reward_vectors, verify_settlement_compatibility_vectors, verify_signal_vectors,
    verify_transaction_model,
};

fn protocols_dir() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("../../../../docs/protocols")
}

#[test]
fn suite_interface_contract_pinned_sha256() {
    let pins = verify_interface_contract(&protocols_dir()).expect("interface contract");
    assert_eq!(pins, 90, "expected all 90 SHA-256 digests verified");
}

#[test]
fn suite_cps001_money_model() {
    let passed = verify_money_model(&protocols_dir()).expect("money model");
    assert_eq!(passed, 30, "expected 21 vectors + 9 negative controls");
}

#[test]
fn suite_cps003_transaction_model() {
    let passed = verify_transaction_model(&protocols_dir()).expect("transaction model");
    assert_eq!(
        passed, 127,
        "expected 8 states + 4 terminals + 10 transitions + 64 tx matrix + 16 member + 25 dispute"
    );
}

#[test]
fn suite_cps004_capacity_model() {
    let passed = verify_capacity_model(&protocols_dir()).expect("capacity model");
    assert_eq!(
        passed, 16,
        "expected 14 vectors + 2 over-limit recovery checks"
    );
}

#[test]
fn suite_cps006_controller_vectors() {
    let passed = verify_controller_vectors(&protocols_dir()).expect("controller vectors");
    assert_eq!(
        passed, 8,
        "expected 5 single-category + 3 multicategory vectors"
    );
}

#[test]
fn suite_cps007_reward_vectors() {
    let passed = verify_reward_vectors(&protocols_dir()).expect("reward vectors");
    assert_eq!(passed, 11, "expected 5 reward + 6 boundary vectors");
}

#[test]
fn suite_cps007_budget_traces() {
    let passed = verify_budget_traces(&protocols_dir()).expect("budget traces");
    assert_eq!(passed, 22, "expected 6 traces / 22 steps");
}

#[test]
fn suite_cps013_audit_chain_vectors() {
    let passed = verify_audit_chain_vectors(&protocols_dir()).expect("audit chain vectors");
    assert_eq!(passed, 33, "expected 23 event hashes + 10 chain checks");
}

#[test]
fn suite_cps005_activity_vectors() {
    let passed = verify_activity_vectors(&protocols_dir()).expect("activity vectors");
    assert_eq!(passed, 71, "expected all 71 activity vectors");
}

#[test]
fn suite_cps002_acceptance_vectors() {
    let passed = verify_acceptance_vectors(&protocols_dir()).expect("acceptance vectors");
    assert_eq!(passed, 34, "expected all 34 acceptance steps");
}

#[test]
fn suite_cps002_mutual_credit_vectors() {
    let passed = verify_mutual_credit_vectors(&protocols_dir()).expect("mutual credit vectors");
    assert_eq!(
        passed, 34,
        "expected 28 scenario steps + 6 ledger snapshots"
    );
}

#[test]
fn suite_cps017_minor_unit_vectors() {
    let passed = verify_minor_unit_vectors(&protocols_dir()).expect("minor unit vectors");
    assert_eq!(passed, 105, "expected 35 cases x 3 profiles");
}

#[test]
fn suite_cps012_dispute_vectors() {
    let passed = verify_dispute_vectors(&protocols_dir()).expect("dispute vectors");
    assert_eq!(passed, 46, "expected all 46 dispute vectors");
}

#[test]
fn suite_cps011_dual_control_vectors() {
    let passed = verify_dual_control_vectors(&protocols_dir()).expect("dual control vectors");
    assert_eq!(passed, 34, "expected all 34 dual-control cases");
}

#[test]
fn suite_cps014_export_vectors() {
    let passed = verify_export_vectors(&protocols_dir()).expect("export vectors");
    assert_eq!(passed, 43, "expected all 43 export vectors");
}

#[test]
fn suite_cps015_network_scope_vectors() {
    let passed = verify_network_scope_vectors(&protocols_dir()).expect("network scope vectors");
    assert_eq!(passed, 96, "expected all 96 network-scope cases");
}

#[test]
fn suite_cps010_signal_vectors() {
    let passed = verify_signal_vectors(&protocols_dir()).expect("signal vectors");
    assert_eq!(passed, 32, "expected all 32 signal cases");
}

#[test]
fn suite_cps016_settlement_compatibility_vectors() {
    let passed = verify_settlement_compatibility_vectors(&protocols_dir())
        .expect("settlement compatibility vectors");
    assert_eq!(
        passed, 5,
        "expected migrated, legacy replay/conflict, settled, and forward replay checks"
    );
}

#[test]
fn suite_cps016_atomicity_vectors() {
    let passed = verify_atomicity_vectors(&protocols_dir()).expect("atomicity vectors");
    assert_eq!(
        passed, 15,
        "expected 14 fail-after fault traces + 1 fail-commit fault trace"
    );
}

#[test]
fn suite_all_protocol_conformance_summary() {
    let report = run_all_suites(&protocols_dir()).expect("full protocol conformance");
    assert_eq!(report.status, "ok");
    assert_eq!(report.suites, 19);
    assert_eq!(report.vectors_passed, 476 + 376);
}

#[test]
fn negative_control_detects_tampered_pinned_sha256() {
    let tmp = std::env::temp_dir().join(format!("circula-conformance-neg-{}", std::process::id()));
    let _ = fs::remove_dir_all(&tmp);
    fs::create_dir_all(&tmp).expect("create temp dir");

    let contract_src = fs::read_to_string(protocols_dir().join("interface-contract.json"))
        .expect("read interface-contract.json");
    let tampered = contract_src.replace(
        "\"contract_version\": \"1.0.0\"",
        "\"contract_version\": \"2.0.0\"",
    );
    fs::write(tmp.join("interface-contract.json"), tampered).expect("write tampered contract");

    let err = verify_interface_contract(&tmp).expect_err("tampered version must fail");
    assert_eq!(err.suite, "interface-contract");
    assert!(err.message.contains("contract_version mismatch"));

    let _ = fs::remove_dir_all(&tmp);
}

#[test]
fn reject_unpinned_extra_and_mismatched_artifacts() {
    let tmp = std::env::temp_dir().join(format!("circula-pin-test-{}", std::process::id()));
    fs::create_dir_all(&tmp).unwrap();
    fs::write(tmp.join("model.json"), b"{}").unwrap();
    let mut module = serde_json::json!({
        "id":"test", "models":["model.json"], "vectors":[], "schemas":[],
        "adapters":[], "conformance":[], "pinned_sha256":{"model.json":"00"}
    });
    let check = |m: &serde_json::Value| {
        let contract = serde_json::json!({"contract_version":"1.0.0","modules":[m]});
        fs::write(tmp.join("interface-contract.json"), contract.to_string()).unwrap();
        verify_interface_contract(&tmp).unwrap_err().message
    };
    assert!(check(&module).contains("SHA-256 mismatch"));
    module["pinned_sha256"] = serde_json::json!({"other":"00"});
    assert!(check(&module).contains("exactly cover"));
    module["models"] = serde_json::json!(["model.json", "model.json"]);
    assert!(check(&module).contains("duplicate models"));
    module["models"][0] = "../escape".into();
    assert!(check(&module).contains("invalid path"));
    fs::remove_dir_all(tmp).unwrap();
}
