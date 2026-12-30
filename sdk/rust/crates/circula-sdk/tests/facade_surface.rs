//! Public-surface checks for the `circula-sdk` facade, using only its public paths.

use circula_sdk::crypto::audit::{audit_hash, verify_audit_chain, AuditEventRecord};
use circula_sdk::prelude::*;
use circula_sdk::{PROTOCOL_VERSION, SDK_VERSION, SUPPORTED_PROTOCOL_VERSIONS};

#[test]
fn versions_come_from_existing_items() {
    assert_eq!(SDK_VERSION, env!("CARGO_PKG_VERSION"));
    assert_eq!(
        PROTOCOL_VERSION,
        circula_sdk::protocol::version::CURRENT_PROTOCOL_VERSION
    );
    assert!(SUPPORTED_PROTOCOL_VERSIONS.contains(&PROTOCOL_VERSION));
}

#[test]
fn prelude_money_round_trip_and_errors() {
    assert_eq!(parse_amount("0.05", 2), Ok(5));
    assert_eq!(format_amount(5, 2), "0.05");
    assert_eq!(
        parse_amount("1.234", 2),
        Err(MoneyError::TooManyDecimalPlaces)
    );
    assert_eq!(
        ProtocolVersion::parse("01.0.0"),
        Err(VersionError::InvalidFormat)
    );
}

#[test]
fn prelude_ledger_transfer_keeps_ledger_zero_sum() {
    let mut kernel = LedgerKernel::new(LedgerConfig {
        default_credit_limit: 1_000,
        decimals: 2,
        max_tx_amount: None,
    })
    .unwrap();
    kernel
        .create_account("a", false, AccountState::Active)
        .unwrap();
    kernel
        .create_account("b", false, AccountState::Active)
        .unwrap();
    let proposed = kernel
        .propose_transfer(ProposeTransferRequest {
            proposer_account_id: "a".into(),
            payer_account_id: "a".into(),
            payee_account_id: "b".into(),
            amount: 400,
            idempotency_key: "p1".into(),
            now: 1,
            expires_at: None,
            note: None,
        })
        .unwrap();
    kernel
        .accept_transfer(AcceptTransferRequest {
            tx_id: proposed.id.clone(),
            actor_account_id: "b".into(),
            idempotency_key: "a1".into(),
            now: 2,
        })
        .unwrap();
    assert_eq!(kernel.account("a").unwrap().balance, -400);
    assert_eq!(kernel.account("b").unwrap().balance, 400);
    let report = kernel.verify_ledger();
    assert!(report.ok);
    assert_eq!(report.account_balance_sum, 0);

    // A proposal beyond the payer's remaining credit is rejected.
    let over = kernel.propose_transfer(ProposeTransferRequest {
        proposer_account_id: "a".into(),
        payer_account_id: "a".into(),
        payee_account_id: "b".into(),
        amount: 601,
        idempotency_key: "p2".into(),
        now: 3,
        expires_at: None,
        note: None,
    });
    assert!(matches!(over, Err(LedgerError::InsufficientCredit { .. })));
}

fn demo_chain() -> Vec<AuditEventRecord> {
    let mut events: Vec<AuditEventRecord> = Vec::new();
    for seq in 1..=3_i64 {
        let mut event = AuditEventRecord {
            prev_hash: events.last().map(|e| e.hash.clone()).unwrap_or_default(),
            id: format!("evt-{seq}"),
            network_id: "net".to_string(),
            seq,
            occurred_at_ms: 1_000 * seq,
            actor_type: "system".to_string(),
            action: "transaction.completed".to_string(),
            ..AuditEventRecord::default()
        };
        event.hash = audit_hash(&event);
        events.push(event);
    }
    events
}

#[test]
fn crypto_module_detects_a_tampered_chain() {
    let mut events = demo_chain();
    let head = (events[2].seq, events[2].hash.clone());
    assert!(verify_audit_chain(&events, Some((head.0, &head.1))).is_valid());
    events[0].actor_type = "member".to_string();
    assert!(!verify_audit_chain(&events, Some((head.0, &head.1))).is_valid());
}

#[cfg(feature = "verify")]
#[test]
fn verify_module_agrees_with_crypto_module() {
    use circula_sdk::verify::verify_audit_chain_bytes;

    let events = demo_chain();
    let rows: Vec<String> = events
        .iter()
        .map(|e| {
            format!(
                r#"{{"prev_hash":"{}","id":"{}","network_id":"{}","seq":{},"occurred_at_ms":{},"actor_type":"{}","action":"{}","hash":"{}"}}"#,
                e.prev_hash,
                e.id,
                e.network_id,
                e.seq,
                e.occurred_at_ms,
                e.actor_type,
                e.action,
                e.hash
            )
        })
        .collect();
    let json = format!("[{}]", rows.join(","));
    let head = &events[2];

    let ok = verify_audit_chain_bytes(json.as_bytes(), Some(head.seq), Some(&head.hash));
    assert!(ok.ok, "findings: {:?}", ok.findings);

    let wrong_head = verify_audit_chain_bytes(json.as_bytes(), Some(2), Some(&events[1].hash));
    assert!(!wrong_head.ok);
}

#[cfg(feature = "client")]
#[test]
fn client_module_exposes_the_api_prefix() {
    assert_eq!(circula_sdk::client::API_V1_PREFIX, "/api/v1");
}
