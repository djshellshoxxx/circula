//! Error responses must never quote request values.
//!
//! A host can put a key or private text in the wrong field, in the wrong JSON
//! type, or in a malformed document, and then log the error response. These
//! tests drive `eval_json` the way the WebAssembly host does and assert that no
//! caller-supplied value comes back in any error response.

use circula_wasm::{eval_json, EvalRequest, RedactedSecretString};
use serde_json::{json, Map, Value};

const SECRET_TEXT: &str = "hunter2-passphrase-sentinel";
const SECRET_KEY_NAME: &str = "keyname-sentinel";
const SECRET_INT: u64 = 424_242_424_242;
const SECRET_FLOAT: f64 = 0.123_456_789_012;

/// Every text a response must not contain. Numbers are rendered the way
/// `serde_json` prints them, so a quoted number in an error is caught too.
fn needles() -> [String; 4] {
    [
        SECRET_TEXT.to_string(),
        SECRET_KEY_NAME.to_string(),
        SECRET_INT.to_string(),
        SECRET_FLOAT.to_string(),
    ]
}

/// Fixed `invalid_request` message for a request that parses as JSON but does
/// not match any operation.
const DATA_MESSAGE: &str = "request does not match the schema of a supported operation";

fn call_text(request: &Value) -> String {
    eval_json(&request.to_string())
}

fn call(request: &Value) -> Value {
    serde_json::from_str(&call_text(request)).expect("response is valid JSON")
}

fn assert_no_echo(label: &str, response_text: &str) {
    for needle in needles() {
        assert!(
            !response_text.contains(&needle),
            "{label}: response echoes {needle:?}: {response_text}"
        );
    }
}

/// Wrong-typed values, each carrying the sentinels.
fn hostile_values() -> Vec<(&'static str, Value)> {
    vec![
        ("string", json!(SECRET_TEXT)),
        ("integer", json!(SECRET_INT)),
        ("negative integer", json!(-(SECRET_INT as i64))),
        ("float", json!(SECRET_FLOAT)),
        ("array", json!([SECRET_TEXT, SECRET_INT])),
        ("object", json!({ SECRET_KEY_NAME: SECRET_TEXT })),
        ("nested object", json!({ "a": { "b": [SECRET_TEXT] } })),
        ("boolean", json!(true)),
        ("null", Value::Null),
    ]
}

/// Operation names, read from serde's own `unknown variant` error so a newly
/// added operation is covered without editing this file.
fn operations() -> Vec<String> {
    let err = serde_json::from_str::<EvalRequest>(r#"{"op":"__no_such_op__"}"#)
        .expect_err("unknown op must fail to deserialize");
    let text = err.to_string();
    let listed = text
        .split_once("expected one of")
        .unwrap_or_else(|| panic!("serde no longer lists the operations: {text}"))
        .1;
    let ops: Vec<String> = listed
        .split('`')
        .skip(1)
        .step_by(2)
        .map(str::to_string)
        .collect();
    assert!(
        ops.len() >= 35
            && ops.iter().any(|op| op == "verify_manifest_v2")
            && [
                "verify_snapshot",
                "verify_anchor_against_chains",
                "verify_checkpoint_quorum",
                "verify_checkpoint_against_audit_chain",
                "verify_quorum_checkpoint_against_audit_chain",
                "verify_checkpoint_progression",
            ]
            .iter()
            .all(|needed| ops.iter().any(|op| op == needed)),
        "operation list was not parsed or is missing offline verifiers: {ops:?}"
    );
    ops
}

/// Every top-level field name any operation accepts, including aliases.
const FIELDS: &[&str] = &[
    "a",
    "accounts",
    "action",
    "active",
    "active_admins",
    "amount",
    "anchor",
    "b",
    "balance",
    "base",
    "binding",
    "breached",
    "budget",
    "budget_remaining",
    "category_remaining",
    "checkpoint",
    "cmd",
    "command",
    "credit_checks",
    "current",
    "decimals",
    "decision",
    "default_limit",
    "delta",
    "direction",
    "entries",
    "event",
    "events",
    "expected_head",
    "expected_signer_id",
    "expiry",
    "facts",
    "format",
    "from",
    "head",
    "header_hex",
    "history",
    "hour_limit",
    "key",
    "key_hex",
    "key_utf8",
    "legacy_without_head",
    "limit_override",
    "live_db_id",
    "live_ledger_seq",
    "local",
    "manifest",
    "member",
    "member_remaining",
    "mfa_satisfied",
    "must_change_password",
    "network",
    "network_events",
    "network_id",
    "now",
    "now_ms",
    "operation",
    "operator",
    "override",
    "participation",
    "payee_balance",
    "payer_account_id",
    "payload",
    "peer",
    "platform_events",
    "policies",
    "policy",
    "previous",
    "prior",
    "prior_exports",
    "privacy_bp",
    "public_key_hex",
    "quality_bp",
    "rationale",
    "recovery_age_ms",
    "remaining",
    "request_sum",
    "required",
    "reserved",
    "resetter_participation",
    "roles",
    "rows",
    "rule",
    "scope",
    "scopes",
    "snapshot",
    "system",
    "text",
    "threshold",
    "to",
    "transactions",
    "trigger",
    "trusted_signers",
    "value",
    "values",
    "weight_bp",
];

fn assert_fixed_invalid_request(label: &str, response: &Value) {
    assert_eq!(response["ok"], json!(false), "{label}: {response}");
    let error = &response["error"];
    assert_eq!(
        error["code"],
        json!("invalid_request"),
        "{label}: {response}"
    );
    let message = error["message"].as_str().expect("message is a string");
    let fixed = message == DATA_MESSAGE
        || message.starts_with("request is not valid JSON (line ")
        || message.starts_with("request JSON ended unexpectedly (line ");
    assert!(
        fixed,
        "{label}: unexpected invalid_request message {message:?}"
    );
}

#[test]
fn no_operation_echoes_wrong_typed_field_values() {
    let ops = operations();
    for op in &ops {
        for field in FIELDS {
            for (kind, value) in hostile_values() {
                let mut request = Map::new();
                request.insert("op".to_string(), json!(op));
                request.insert((*field).to_string(), value);
                let text = call_text(&Value::Object(request));
                assert_no_echo(&format!("{op}.{field} = {kind}"), &text);
            }
        }

        // Every field at once, so a later field's mismatch is reached too.
        for (kind, value) in hostile_values() {
            let mut request = Map::new();
            request.insert("op".to_string(), json!(op));
            for field in FIELDS {
                request.insert((*field).to_string(), value.clone());
            }
            assert_no_echo(
                &format!("{op}.* = {kind}"),
                &call_text(&Value::Object(request)),
            );
        }

        // An unknown field name is also caller-supplied text.
        let request = json!({ "op": op, SECRET_KEY_NAME: SECRET_TEXT });
        assert_no_echo(&format!("{op} unknown field"), &call_text(&request));
    }
}

#[test]
fn every_operation_rejects_a_wrong_typed_body_with_the_fixed_message() {
    for op in operations() {
        // The operation tag is valid but the body cannot satisfy the schema:
        // every operation needs at least one field, and none is a secret string.
        let mut request = Map::new();
        request.insert("op".to_string(), json!(op));
        for field in FIELDS {
            request.insert(
                (*field).to_string(),
                json!({ SECRET_KEY_NAME: [SECRET_TEXT] }),
            );
        }
        let response = call(&Value::Object(request));
        assert_fixed_invalid_request(&format!("{op} wrong-typed body"), &response);
        assert_no_echo(&op, &response.to_string());
    }
}

#[test]
fn audit_probe_inputs_no_longer_echo() {
    // Reproductions of the probes that echoed before the message was fixed.
    let probes = [
        (
            "passphrase in the manifest slot",
            json!({"op":"verify_manifest_v2","manifest":"my-passphrase-here","key_utf8":"k"}),
            "my-passphrase-here",
        ),
        (
            "numeric key_hex",
            json!({"op":"verify_anchor_v2","anchor":{},"key_hex":12_345_678_901_234_u64}),
            "12345678901234",
        ),
        (
            "numeric key_utf8",
            json!({"op":"verify_manifest_v2","manifest":{},"key_utf8":424_242}),
            "424242",
        ),
        (
            "role text",
            json!({"op":"dispute_preflight","roles":"private rationale text"}),
            "private rationale text",
        ),
        (
            "op tag",
            json!({"op":"my-passphrase-here"}),
            "my-passphrase-here",
        ),
        (
            "whole body is a string",
            json!("my-passphrase-here"),
            "my-passphrase-here",
        ),
    ];
    for (label, request, needle) in probes {
        let response = call(&request);
        assert_fixed_invalid_request(label, &response);
        assert!(
            !response.to_string().contains(needle),
            "{label}: response echoes {needle:?}: {response}"
        );
    }
}

#[test]
fn malformed_json_reports_only_a_fixed_message_and_position() {
    const SYNTAX: &str = "request is not valid JSON (line 1, column ";
    const EOF: &str = "request JSON ended unexpectedly (line 1, column ";
    let cases = [
        ("", EOF),
        ("{", EOF),
        ("{\"op\":\"parse_amount\"", EOF),
        (
            "{\"op\":\"parse_amount\",\"text\":\"1\",\"decimals\":0} hunter2-passphrase-sentinel",
            SYNTAX,
        ),
        ("hunter2-passphrase-sentinel", SYNTAX),
        ("{\"op\": hunter2-passphrase-sentinel}", SYNTAX),
    ];
    for (input, prefix) in cases {
        let response: Value = serde_json::from_str(&eval_json(input)).expect("valid JSON");
        assert_eq!(response["ok"], json!(false), "{input:?}");
        assert_eq!(
            response["error"]["code"],
            json!("invalid_request"),
            "{input:?}"
        );
        let message = response["error"]["message"].as_str().expect("message");
        let column = message
            .strip_prefix(prefix)
            .and_then(|rest| rest.strip_suffix(')'))
            .unwrap_or_else(|| panic!("{input:?}: unexpected message {message:?}"));
        assert!(
            !column.is_empty() && column.bytes().all(|b| b.is_ascii_digit()),
            "{input:?}: column is not a number in {message:?}"
        );
        assert_no_echo(&format!("malformed {input:?}"), message);
        assert!(response["error"].get("field").is_none());
        assert!(response["error"].get("detail").is_none());
    }
    // The empty request is the one stable position: nothing was read.
    let response: Value = serde_json::from_str(&eval_json("")).expect("valid JSON");
    assert_eq!(
        response["error"]["message"],
        json!("request JSON ended unexpectedly (line 1, column 0)")
    );
}

#[test]
fn schema_mismatch_message_is_fixed_and_has_no_position() {
    let response = call(&json!({"op":"parse_amount","text":1,"decimals":2}));
    assert_eq!(response["error"]["code"], json!("invalid_request"));
    assert_eq!(response["error"]["message"], json!(DATA_MESSAGE));
}

#[test]
fn secret_string_rejects_other_json_types_without_quoting_them() {
    let ok: RedactedSecretString = serde_json::from_str("\"abc\"").expect("string is accepted");
    assert_eq!(ok.as_str(), "abc");
    let escaped: RedactedSecretString =
        serde_json::from_str("\"a\\\"b\\u0063\"").expect("escaped string is accepted");
    assert_eq!(escaped.as_str(), "a\"bc");

    for raw in [
        "12345678901234",
        "-12345678901234",
        "123456789012345678901234567890",
        "0.5",
        "true",
        "null",
        "[\"hunter2-passphrase-sentinel\"]",
        "{\"hunter2-passphrase-sentinel\":\"hunter2-passphrase-sentinel\"}",
    ] {
        let err = serde_json::from_str::<RedactedSecretString>(raw)
            .err()
            .unwrap_or_else(|| panic!("{raw} must not deserialize as a secret string"));
        let text = err.to_string();
        for forbidden in ["12345678901234", "0.5", "hunter2"] {
            assert!(
                !text.contains(forbidden),
                "{raw}: deserialize error quotes the value: {text}"
            );
        }
    }

    // The same holds when the secret sits in a request deserialized directly.
    let err = serde_json::from_str::<EvalRequest>(
        r#"{"op":"verify_anchor_v2","anchor":{},"key_hex":12345678901234}"#,
    )
    .expect_err("numeric key_hex must be rejected");
    assert!(
        !err.to_string().contains("12345678901234"),
        "direct deserialization quotes the key: {err}"
    );
}

#[test]
fn key_material_never_appears_in_semantic_refusals() {
    // Not valid hex: `invalid_key`, with a fixed message.
    let response = call(&json!({
        "op": "verify_anchor_v2", "anchor": {}, "key_hex": SECRET_TEXT,
    }));
    assert_eq!(response["error"]["code"], json!("invalid_key"));
    assert_no_echo("anchor bad key_hex", &response.to_string());

    // A secret placed inside an anchor document that fails typed parsing
    // used to come back inside the `invalid_json` message.
    for anchor in [
        json!({ "version": SECRET_TEXT }),
        json!({ "version": SECRET_INT, "db_id": SECRET_TEXT }),
        json!({ "version": 2, "platform": SECRET_TEXT }),
        json!({ "version": 2, "networks": SECRET_TEXT }),
        json!(format!("{{\"version\":\"{SECRET_TEXT}\"}}")),
        json!(SECRET_TEXT),
    ] {
        let response = call(&json!({"op":"verify_anchor_v2","anchor":anchor,"key_hex":"00ff"}));
        assert_eq!(response["ok"], json!(false), "{anchor}");
        assert_no_echo(&format!("anchor {anchor}"), &response.to_string());
    }
    let response = call(&json!({"op":"verify_anchor_v2","anchor":{"version":SECRET_TEXT}}));
    assert_eq!(response["error"]["code"], json!("invalid_json"));
    assert_eq!(
        response["error"]["message"],
        json!("invalid audit anchor JSON")
    );

    // Both key fields at once, or neither, is a request error with fixed text.
    let manifest = json!({
        "format": 1, "created_at": "2026-01-02T03:04:05Z", "reason": "manual",
        "app_version": "v1.0", "schema_version": 23, "file": "", "bytes": 1,
        "sha256": "", "integrity_check": "ok",
        "ledger_verification": {
            "status": "ok", "networks": 0, "failing_networks": 0,
            "platform_audit": "ok"
        },
        "encrypted": true, "cipher": "AES-256-GCM", "plaintext_bytes": 1,
        "plaintext_sha256": "", "hmac_version": 2
    });
    for (label, key_hex, key_utf8) in [
        ("both", Some("aa"), Some(SECRET_TEXT)),
        ("neither", None, None),
        ("bad hex", Some(SECRET_TEXT), None),
        ("wrong key", None, Some(SECRET_TEXT)),
    ] {
        let mut request = json!({"op":"verify_manifest_v2","manifest":manifest});
        if let Some(k) = key_hex {
            request["key_hex"] = json!(k);
        }
        if let Some(k) = key_utf8 {
            request["key_utf8"] = json!(k);
        }
        let response = call(&request);
        assert_eq!(response["ok"], json!(false), "manifest {label}");
        assert_no_echo(&format!("manifest {label}"), &response.to_string());
    }
}

#[test]
fn dispute_text_never_appears_in_any_response() {
    let dispute = json!({
        "op": "dispute_preflight", "roles": ["reviewer"], "active": true,
        "mfa_satisfied": true, "recovery_age_ms": null, "participation": [],
        "resetter_participation": [], "rationale": SECRET_TEXT, "remaining": "1",
        "amount": "0",
        "decision": {
            "command": "resolve", "status": "open", "outcome": "dismissed",
            "responded": false, "response_due_ms": 1, "waive_reason": SECRET_TEXT
        }
    });
    let allowed = call(&dispute);
    assert_no_echo("dispute baseline", &allowed.to_string());

    let overrides = [
        json!({ "mfa_satisfied": null }),
        json!({ "roles": ["reviewer", "reviewer"] }),
        json!({ "roles": SECRET_TEXT }),
        json!({ "roles": [SECRET_TEXT] }),
        json!({ "amount": "00" }),
        json!({ "amount": SECRET_INT }),
        json!({ "remaining": SECRET_TEXT }),
        json!({ "recovery_age_ms": SECRET_TEXT }),
        json!({ "rationale": SECRET_INT }),
        json!({ "rationale": [SECRET_TEXT] }),
        json!({ "rationale": "" }),
        json!({ "active": false }),
        json!({ "decision": { "command": "resolve", "waive_reason": SECRET_INT } }),
        json!({ "decision": { "command": SECRET_TEXT, "waive_reason": SECRET_TEXT } }),
        json!({ SECRET_KEY_NAME: SECRET_TEXT }),
    ];
    for override_fields in overrides {
        let mut request = dispute.clone();
        for (key, value) in override_fields.as_object().expect("object") {
            request[key] = value.clone();
        }
        let response = call(&request);
        assert_no_echo(
            &format!("dispute override {override_fields}"),
            &response.to_string(),
        );
    }
}

#[test]
fn offline_verifier_semantic_errors_never_echo_inputs() {
    let valid_pk = "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a";
    let payload_secret = json!({
        "network_id": SECRET_TEXT,
        "audit_seq": 1,
        "audit_hash": "a".repeat(64),
        "ledger_seq": 1,
        "backup_seq": 1,
        "created_at_ms": 1_700_000_000_000_i64,
    });
    let payload_other = json!({
        "network_id": SECRET_KEY_NAME,
        "audit_seq": 1,
        "audit_hash": "a".repeat(64),
        "ledger_seq": 1,
        "backup_seq": 1,
        "created_at_ms": 1_700_000_000_000_i64,
    });

    let cases = [
        (
            "verify_snapshot foreign network",
            json!({
                "op": "verify_snapshot",
                "network_id": SECRET_KEY_NAME,
                "policies": [],
                "accounts": [{"network_id": SECRET_TEXT, "id": SECRET_TEXT, "is_system": false, "balance": "0"}],
                "transactions": [],
                "entries": [],
                "credit_checks": [],
            }),
        ),
        (
            "verify_snapshot duplicate row",
            json!({
                "op": "verify_snapshot",
                "network_id": "net",
                "policies": [],
                "accounts": [
                    {"network_id": "net", "id": SECRET_TEXT, "is_system": false, "balance": "0"},
                    {"network_id": "net", "id": SECRET_TEXT, "is_system": false, "balance": "0"},
                ],
                "transactions": [],
                "entries": [],
                "credit_checks": [],
            }),
        ),
        (
            "verify_snapshot transient status",
            json!({
                "op": "verify_snapshot",
                "network_id": "net",
                "policies": [],
                "accounts": [],
                "transactions": [{
                    "network_id": "net", "id": SECRET_TEXT, "kind": "trade",
                    "status": "accepted", "amount": "1", "reversed_total": "0"
                }],
                "entries": [],
                "credit_checks": [],
            }),
        ),
        (
            "verify_anchor_against_chains bad key_hex",
            json!({
                "op": "verify_anchor_against_chains",
                "anchor": {},
                "key_hex": SECRET_TEXT,
                "live_db_id": SECRET_KEY_NAME,
            }),
        ),
        (
            "verify_anchor_against_chains duplicate network",
            json!({
                "op": "verify_anchor_against_chains",
                "anchor": {
                    "version": 2,
                    "created_at": "2026-12-20T00:00:00Z",
                    "db_id": "7e30d24087e4cf26",
                    "networks": [
                        {"network_id": SECRET_TEXT, "slug": "a", "seq": 1, "hash": "a".repeat(64)},
                        {"network_id": SECRET_TEXT, "slug": "b", "seq": 1, "hash": "a".repeat(64)},
                    ],
                    "platform": {"seq": 0, "hash": ""},
                },
                "live_db_id": "7e30d24087e4cf26",
            }),
        ),
        (
            "verify_anchor_against_chains invalid anchor string",
            json!({
                "op": "verify_anchor_against_chains",
                "anchor": format!("{{\"version\":\"{SECRET_TEXT}\"}}"),
                "key_hex": "00ff",
                "live_db_id": SECRET_KEY_NAME,
            }),
        ),
        (
            "verify_checkpoint_quorum unknown signer",
            json!({
                "op": "verify_checkpoint_quorum",
                "checkpoint": {
                    "payload": payload_secret,
                    "attestations": [{"signer_id": SECRET_TEXT, "signature_hex": "00".repeat(64)}],
                },
                "threshold": 1,
                "trusted_signers": { SECRET_KEY_NAME: valid_pk },
            }),
        ),
        (
            "verify_checkpoint_quorum duplicate signer",
            json!({
                "op": "verify_checkpoint_quorum",
                "checkpoint": {
                    "payload": payload_secret,
                    "attestations": [
                        {"signer_id": SECRET_KEY_NAME, "signature_hex": "00".repeat(64)},
                        {"signer_id": SECRET_KEY_NAME, "signature_hex": "00".repeat(64)},
                    ],
                },
                "threshold": 1,
                "trusted_signers": { SECRET_KEY_NAME: valid_pk },
            }),
        ),
        (
            "verify_checkpoint_quorum invalid pubkey",
            json!({
                "op": "verify_checkpoint_quorum",
                "checkpoint": {
                    "payload": payload_secret,
                    "attestations": [],
                },
                "threshold": 1,
                "trusted_signers": { SECRET_KEY_NAME: SECRET_TEXT },
            }),
        ),
        (
            "verify_checkpoint_against_audit_chain signer mismatch",
            json!({
                "op": "verify_checkpoint_against_audit_chain",
                "public_key_hex": valid_pk,
                "expected_signer_id": SECRET_KEY_NAME,
                "checkpoint": {
                    "payload": payload_secret,
                    "signer_id": SECRET_TEXT,
                    "signature_hex": "00".repeat(64),
                },
                "events": [],
                "live_ledger_seq": 0,
            }),
        ),
        (
            "verify_quorum_checkpoint_against_audit_chain invalid threshold",
            json!({
                "op": "verify_quorum_checkpoint_against_audit_chain",
                "checkpoint": {
                    "payload": payload_secret,
                    "attestations": [],
                },
                "threshold": SECRET_INT,
                "trusted_signers": { SECRET_KEY_NAME: valid_pk },
                "events": [],
                "live_ledger_seq": -(SECRET_INT as i64),
            }),
        ),
        (
            "verify_checkpoint_progression network mismatch",
            json!({
                "op": "verify_checkpoint_progression",
                "previous": payload_secret,
                "current": payload_other,
            }),
        ),
        (
            "verify_checkpoint_progression negative seq",
            json!({
                "op": "verify_checkpoint_progression",
                "previous": {
                    "network_id": SECRET_TEXT,
                    "audit_seq": -(SECRET_INT as i64),
                    "audit_hash": "",
                    "ledger_seq": 0,
                    "backup_seq": 0,
                    "created_at_ms": 0,
                },
                "current": payload_secret,
            }),
        ),
    ];

    for (label, req) in cases {
        let text = call_text(&req);
        let parsed: Value = serde_json::from_str(&text).expect("valid JSON");
        assert_eq!(parsed["ok"], json!(false), "{label}: {text}");
        assert_no_echo(label, &text);
    }
}
