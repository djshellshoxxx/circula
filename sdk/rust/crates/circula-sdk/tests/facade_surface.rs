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

#[cfg(feature = "argon2")]
#[test]
fn argon2_passphrase_backup_roundtrip() {
    use circula_sdk::crypto::backup::{
        decrypt_backup_zeroizing, encrypt_backup, parse_backup_header, verify_backup_digest,
        BackupError, KDF_ARGON2,
    };

    let phrase = ["demo", "argon2", "backup", "phrase"].join("-");
    let wrong_phrase = ["other", "argon2", "backup", "phrase"].join("-");
    let plaintext = b"synthetic circula backup payload for argon2 roundtrip verification";
    // TEST FIXTURE ONLY: never reuse a static salt or nonce prefix in production;
    // generate fresh cryptographic randomness per backup file.
    let salt = [0x11u8; 16];
    let nonce_prefix = [0x22u8; 8];

    let container = encrypt_backup(plaintext, phrase.as_bytes(), 32, salt, nonce_prefix)
        .expect("argon2 encryption succeeds");

    let header = parse_backup_header(&container).expect("header parses");
    assert_eq!(header.kdf, KDF_ARGON2);
    assert_eq!(header.chunk_size, 32);
    assert_eq!(header.salt, salt);
    assert_eq!(header.nonce_prefix, nonce_prefix);

    let (verified_len, digest) =
        verify_backup_digest(&container, phrase.as_bytes()).expect("digest verifies");
    assert_eq!(verified_len, plaintext.len() as u64);
    assert_ne!(digest, [0u8; 32]);

    let decrypted =
        decrypt_backup_zeroizing(&container, phrase.as_bytes()).expect("decryption succeeds");
    assert_eq!(decrypted.as_slice(), plaintext);

    assert_eq!(
        decrypt_backup_zeroizing(&container, wrong_phrase.as_bytes()),
        Err(BackupError::WrongKey)
    );
}

#[test]
fn protocol_econ_and_crypto_errors_implement_core_error() {
    fn assert_core_error<E: core::error::Error>(err: &E) {
        assert!(!err.to_string().is_empty());
        let dyn_err: &dyn core::error::Error = err;
        assert!(!dyn_err.to_string().is_empty());
    }

    // protocol (`circula-core`) errors
    assert_core_error(&MoneyError::TooManyDecimalPlaces);
    assert_core_error(&VersionError::InvalidFormat);
    assert_core_error(&LedgerError::Validation("invalid config"));
    assert_core_error(
        &circula_sdk::protocol::snapshot::SnapshotError::InvalidPolicyRow { version: 1 },
    );
    assert_core_error(&circula_sdk::protocol::StateError::InvalidTxTransition {
        from: circula_sdk::protocol::TxStatus::Reversed,
        cmd: circula_sdk::protocol::TxCommand::Accept,
    });
    assert_core_error(&circula_sdk::protocol::CapacityError::NonPositiveAmount);
    assert_core_error(&circula_sdk::protocol::dual_control::InvalidAmount::Command);
    assert_core_error(&circula_sdk::protocol::dispute::DecisionError::Forbidden);
    assert_core_error(&circula_sdk::protocol::export::ExportError::Forbidden);
    assert_core_error(&circula_sdk::protocol::network_access::Refusal::NotFound);

    // econ (`circula-econ`) errors
    assert_core_error(&circula_sdk::econ::ControllerError::InvalidPolicy);
    assert_core_error(&circula_sdk::econ::RewardError::Input);
    assert_core_error(&circula_sdk::econ::BudgetError::Exhausted);
    assert_core_error(&circula_sdk::econ::signal::Error::Policy);
    assert_core_error(&circula_sdk::econ::ActivityPolicyError {
        field: "Version",
        reason: "is empty",
    });
    assert_core_error(&circula_sdk::econ::ActivityError::Overflow);

    // crypto (`circula-crypto`) errors
    assert_core_error(&circula_sdk::crypto::secret::SecretKeyError::InvalidHex);
    assert_core_error(&circula_sdk::crypto::backup::BackupError::NotEncrypted);
    assert_core_error(&circula_sdk::crypto::manifest::ManifestError::InvalidSignature);
    assert_core_error(&circula_sdk::crypto::rollback::RollbackError::Rollback);
    assert_core_error(&circula_sdk::crypto::checkpoint::CheckpointError::InvalidSignature);
    assert_core_error(&circula_sdk::crypto::checkpoint::RollbackError::InvalidAuditHashState);
    assert_core_error(&circula_sdk::crypto::checkpoint::QuorumError::EmptySignerId);
    assert_core_error(&circula_sdk::crypto::anchor::AnchorError::UnsupportedVersion(99));
    assert_core_error(&circula_sdk::crypto::replay::ReplayError::EmptyKey);
}
