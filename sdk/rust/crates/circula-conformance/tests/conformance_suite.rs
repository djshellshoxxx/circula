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

struct TempProtocolsDir(PathBuf);

impl TempProtocolsDir {
    fn new(tag: &str) -> Self {
        let dir = std::env::temp_dir().join(format!(
            "circula-conformance-neg-{tag}-{}",
            std::process::id()
        ));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).expect("create temp protocols dir");
        Self(dir)
    }

    fn path(&self) -> &Path {
        &self.0
    }

    fn write_tampered(&self, filename: &str, mutate: impl FnOnce(&mut serde_json::Value)) {
        let raw = fs::read_to_string(protocols_dir().join(filename))
            .unwrap_or_else(|e| panic!("read {filename}: {e}"));
        let mut doc: serde_json::Value =
            serde_json::from_str(&raw).unwrap_or_else(|e| panic!("parse {filename}: {e}"));
        mutate(&mut doc);
        fs::write(
            self.0.join(filename),
            serde_json::to_string_pretty(&doc).expect("serialize tampered doc"),
        )
        .unwrap_or_else(|e| panic!("write tampered {filename}: {e}"));
    }
}

impl Drop for TempProtocolsDir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

#[test]
fn negative_control_minor_unit_vectors_rejects_tampering() {
    let tmp = TempProtocolsDir::new("minor-unit");

    tmp.write_tampered("minor-unit-vectors.json", |doc| {
        let cur = doc["cases"][0]["signed"].as_bool().unwrap();
        doc["cases"][0]["signed"] = serde_json::json!(!cur);
    });
    let err = verify_minor_unit_vectors(tmp.path()).expect_err("flipped signed flag must fail");
    assert_eq!(err.suite, "minor-unit-vectors");

    tmp.write_tampered("minor-unit-vectors.json", |doc| {
        doc["cases"][0]["unexpected"] = serde_json::json!(true);
    });
    let err = verify_minor_unit_vectors(tmp.path()).expect_err("unknown field must fail");
    assert_eq!(err.suite, "minor-unit-vectors");
}

#[test]
fn negative_control_dispute_vectors_rejects_tampering_and_unknown_commands() {
    let tmp = TempProtocolsDir::new("dispute");

    tmp.write_tampered("dispute-vectors.json", |doc| {
        doc["vectors"][0]["expected"]["result"] = serde_json::json!("forbidden");
    });
    let err = verify_dispute_vectors(tmp.path()).expect_err("tampered expected result must fail");
    assert_eq!(err.suite, "dispute-vectors");

    // Must NOT mask an unknown fixture command as a domain "validation-failed" error,
    // even when that vector expects "validation-failed".
    tmp.write_tampered("dispute-vectors.json", |doc| {
        let vec = doc["vectors"]
            .as_array_mut()
            .unwrap()
            .iter_mut()
            .find(|v| v["expected"]["result"] == "validation-failed")
            .expect("validation-failed vector exists");
        vec["input"]["command"] = serde_json::json!("bogus-command");
    });
    let err = verify_dispute_vectors(tmp.path())
        .expect_err("unknown command must fail conformance directly");
    assert_eq!(err.suite, "dispute-vectors");
    assert!(
        err.message.contains("unknown dispute command"),
        "unexpected error: {}",
        err.message
    );
}

#[test]
fn negative_control_dual_control_vectors_rejects_tampering() {
    let tmp = TempProtocolsDir::new("dual-control");

    tmp.write_tampered("dual-control-vectors.json", |doc| {
        let cur = doc["cases"][0]["expected"].as_str().unwrap();
        let alt = if cur == "pass" { "pending" } else { "pass" };
        doc["cases"][0]["expected"] = serde_json::json!(alt);
    });
    let err = verify_dual_control_vectors(tmp.path()).expect_err("tampered route must fail");
    assert_eq!(err.suite, "dual-control-vectors");

    tmp.write_tampered("dual-control-vectors.json", |doc| {
        doc["cases"][0]["input"]["command"] = serde_json::json!("bogus");
    });
    let err = verify_dual_control_vectors(tmp.path()).expect_err("unknown command must fail");
    assert_eq!(err.suite, "dual-control-vectors");
}

#[test]
fn negative_control_export_vectors_rejects_tampering_and_fixture_parse_errors() {
    let tmp = TempProtocolsDir::new("export");

    tmp.write_tampered("export-vectors.json", |doc| {
        let vec = doc["vectors"]
            .as_array_mut()
            .unwrap()
            .iter_mut()
            .find(|v| v["expected"]["result"] == "allowed")
            .expect("allowed export vector exists");
        vec["expected"]["projection"] = serde_json::json!("operator-full");
    });
    let err = verify_export_vectors(tmp.path()).expect_err("tampered projection must fail");
    assert_eq!(err.suite, "export-vectors");

    // Corrupting non-input fixture fields on a vector expecting "validation-failed" must NOT be
    // masked as "validation-failed".
    for (label, tamper) in [
        (
            "bad-operation",
            Box::new(|vec: &mut serde_json::Value| {
                vec["input"]["operation"] = serde_json::json!("delete");
            }) as Box<dyn FnOnce(&mut serde_json::Value)>,
        ),
        (
            "bad-facts",
            Box::new(|vec: &mut serde_json::Value| {
                vec["input"]["facts"]["actor"] = serde_json::json!("bogus-actor");
            }),
        ),
        (
            "bad-hour-limit",
            Box::new(|vec: &mut serde_json::Value| {
                vec["input"]["hour_limit"] = serde_json::json!("not-a-number");
            }),
        ),
        (
            "bad-prior-exports",
            Box::new(|vec: &mut serde_json::Value| {
                vec["input"]["prior_exports"] = serde_json::json!(-5);
            }),
        ),
        (
            "bad-snapshot",
            Box::new(|vec: &mut serde_json::Value| {
                vec["input"]["snapshot"] = serde_json::json!({"actor": "active"});
            }),
        ),
    ] {
        tmp.write_tampered("export-vectors.json", |doc| {
            let vec = doc["vectors"]
                .as_array_mut()
                .unwrap()
                .iter_mut()
                .find(|v| v["id"] == "unknown-scope")
                .expect("unknown-scope vector exists");
            tamper(vec);
        });
        let err = verify_export_vectors(tmp.path()).unwrap_err_or_panic(label);
        assert_eq!(err.suite, "export-vectors", "{label}");
    }
}

trait ExpectConformanceErr {
    fn unwrap_err_or_panic(self, label: &str) -> circula_conformance::ConformanceError;
}

impl ExpectConformanceErr for Result<usize, circula_conformance::ConformanceError> {
    fn unwrap_err_or_panic(self, label: &str) -> circula_conformance::ConformanceError {
        match self {
            Err(e) => e,
            Ok(n) => panic!("{label}: expected ConformanceError, got Ok({n})"),
        }
    }
}

#[test]
fn negative_control_network_scope_vectors_rejects_tampering_and_duplicate_tuples() {
    let tmp = TempProtocolsDir::new("network-scope");

    tmp.write_tampered("network-scope-vectors.json", |doc| {
        let cur = doc["cases"][0]["expected"].as_str().unwrap();
        let alt = if cur == "continue" {
            "forbidden"
        } else {
            "continue"
        };
        doc["cases"][0]["expected"] = serde_json::json!(alt);
    });
    let err = verify_network_scope_vectors(tmp.path()).expect_err("tampered expected must fail");
    assert_eq!(err.suite, "network-scope-vectors");

    // Replacing case 1 with a copy of case 0 keeps 96 valid-looking cases,
    // so only distinct input-tuple checking catches the lost matrix coverage.
    tmp.write_tampered("network-scope-vectors.json", |doc| {
        let dup = doc["cases"][0].clone();
        doc["cases"][1] = dup;
    });
    let err = verify_network_scope_vectors(tmp.path())
        .expect_err("duplicate input tuple must fail conformance");
    assert_eq!(err.suite, "network-scope-vectors");
    assert!(
        err.message.contains("duplicate network-scope input tuple"),
        "unexpected error: {}",
        err.message
    );
}

#[test]
fn negative_control_signal_vectors_rejects_tampering_and_invalid_history_rows() {
    let tmp = TempProtocolsDir::new("signal");

    tmp.write_tampered("signal-vectors.json", |doc| {
        let cur = doc["cases"][0]["expected"]["raised"].as_bool().unwrap();
        doc["cases"][0]["expected"]["raised"] = serde_json::json!(!cur);
    });
    let err = verify_signal_vectors(tmp.path()).expect_err("flipped raised flag must fail");
    assert_eq!(err.suite, "signal-vectors");

    // Invalid history row kind must fail loudly rather than silently defaulting trade=false.
    tmp.write_tampered("signal-vectors.json", |doc| {
        doc["cases"][1]["input"]["history"][0]["kind"] = serde_json::json!("bogus-kind");
    });
    let err = verify_signal_vectors(tmp.path()).expect_err("invalid history kind must fail");
    assert_eq!(err.suite, "signal-vectors");

    // Missing history row kind must fail loudly.
    tmp.write_tampered("signal-vectors.json", |doc| {
        doc["cases"][1]["input"]["history"][0]
            .as_object_mut()
            .unwrap()
            .remove("kind");
    });
    let err = verify_signal_vectors(tmp.path()).expect_err("missing history kind must fail");
    assert_eq!(err.suite, "signal-vectors");

    // Unknown field on history row must fail loudly via deny_unknown_fields.
    tmp.write_tampered("signal-vectors.json", |doc| {
        doc["cases"][1]["input"]["history"][0]["unknown_field"] = serde_json::json!(123);
    });
    let err = verify_signal_vectors(tmp.path()).expect_err("unknown history field must fail");
    assert_eq!(err.suite, "signal-vectors");
}

#[test]
fn negative_control_settlement_compatibility_vectors_rejects_collapsed_debit_swaps() {
    let tmp = TempProtocolsDir::new("settlement-compat");

    // Swap migrated legacy_unverified_debits (1->0) and witnessed_debits (0->1) keeping sum=1.
    tmp.write_tampered("settlement-compatibility-vectors.json", |doc| {
        doc["migrated"]["legacy_unverified_debits"] = serde_json::json!(0);
        doc["migrated"]["witnessed_debits"] = serde_json::json!(1);
    });
    let err = verify_settlement_compatibility_vectors(tmp.path())
        .expect_err("swapped migrated legacy/witnessed debit counts must fail");
    assert_eq!(err.suite, "settlement-compatibility-vectors");
    assert!(
        err.message.contains("legacy_unverified_debits"),
        "unexpected error: {}",
        err.message
    );

    // Swap settled legacy_unverified_debits (1->0) and witnessed_debits (1->2) keeping sum=2.
    tmp.write_tampered("settlement-compatibility-vectors.json", |doc| {
        doc["settled"]["legacy_unverified_debits"] = serde_json::json!(0);
        doc["settled"]["witnessed_debits"] = serde_json::json!(2);
    });
    let err = verify_settlement_compatibility_vectors(tmp.path())
        .expect_err("swapped settled legacy/witnessed debit counts must fail");
    assert_eq!(err.suite, "settlement-compatibility-vectors");
    assert!(
        err.message.contains("legacy_unverified_debits"),
        "unexpected error: {}",
        err.message
    );

    // Alter expected balance.
    tmp.write_tampered("settlement-compatibility-vectors.json", |doc| {
        doc["settled"]["payer_balance_minor"] = serde_json::json!("-99");
    });
    let err = verify_settlement_compatibility_vectors(tmp.path())
        .expect_err("tampered settled balance must fail");
    assert_eq!(err.suite, "settlement-compatibility-vectors");
}

#[test]
fn negative_control_atomicity_vectors_rejects_tampering() {
    let tmp = TempProtocolsDir::new("atomicity");

    tmp.write_tampered("atomicity-vectors.json", |doc| {
        doc["fail_commit"] = serde_json::json!(false);
    });
    let err = verify_atomicity_vectors(tmp.path()).expect_err("fail_commit=false must fail");
    assert_eq!(err.suite, "atomicity-vectors");

    tmp.write_tampered("atomicity-vectors.json", |doc| {
        doc["fail_after"][0] = serde_json::json!("unknown-fault-point");
    });
    let err = verify_atomicity_vectors(tmp.path()).expect_err("unknown fault point must fail");
    assert_eq!(err.suite, "atomicity-vectors");

    tmp.write_tampered("atomicity-vectors.json", |doc| {
        let first = doc["fail_after"][0].clone();
        doc["fail_after"][1] = first;
    });
    let err = verify_atomicity_vectors(tmp.path()).expect_err("duplicate fault point must fail");
    assert_eq!(err.suite, "atomicity-vectors");

    tmp.write_tampered("atomicity-vectors.json", |doc| {
        doc["expected"]["failed"] = serde_json::json!("changed");
    });
    let err = verify_atomicity_vectors(tmp.path()).expect_err("tampered expected must fail");
    assert_eq!(err.suite, "atomicity-vectors");
}
