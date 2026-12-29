//! Byte-for-byte Go `encoding/json.Marshal` + SHA-256 parity tests for all Go
//! service idempotency payloads (`DISC-15`, `internal/service/*.go`).

use circula_crypto::replay::{
    ServiceAdjustDirection, ServiceDirection, ServiceListingType, ServicePayload, ServicePolicy,
};

fn default_service_policy() -> ServicePolicy {
    ServicePolicy {
        currency_name: "credit".into(),
        decimals: 2,
        default_credit_limit: 0,
        max_tx_amount: 100_000_000,
        proposal_expiry_days: 7,
        dispute_window_days: 30,
        join_mode: "invite".into(),
        departure_rule: "retain".into(),
        signup_grant: 0,
        limit_warning_days: 0,
        default_flag_blocks_payer: false,
        directory_visibility: "members-only".into(),
        dual_control_threshold: 0,
        response_period_days: 7,
        re_review_window_days: 14,
        limit_warning_percent: 80,
        inactivity_days: 0,
        activity_signals_enabled: false,
        velocity_signal_proposals: 20,
        velocity_signal_window_minutes: 60,
        reciprocal_signal_trades: 5,
        reciprocal_signal_window_days: 7,
    }
}

fn assert_payload_parity(payload: &ServicePayload, expected_json: &str, expected_sha256: &str) {
    let bytes = payload.canonical_json_bytes().expect("canonical json");
    assert_eq!(
        std::str::from_utf8(&bytes).expect("utf-8"),
        expected_json,
        "Go json.Marshal byte mismatch"
    );
    assert_eq!(
        payload.fingerprint().expect("fingerprint").to_hex(),
        expected_sha256,
        "SHA-256 digest mismatch for {expected_json}"
    );
    let roundtrip: ServicePayload =
        serde_json::from_slice(&bytes).expect("untagged serde roundtrip");
    assert_eq!(roundtrip, *payload);
    assert_eq!(
        roundtrip.fingerprint().expect("roundtrip fp").to_hex(),
        expected_sha256
    );
}

#[test]
fn tx_exit_decline_and_cancel_match_go_bytes_and_sha256() {
    assert_payload_parity(
        &ServicePayload::TxExit {
            tx_id: "tx-42".into(),
            reason: String::new(),
        },
        r#"{"TxID":"tx-42","Reason":""}"#,
        "eee4a203f6069133912809ae00541f06a9e6fcebfd9c358b8a8ef30be84a1754",
    );
    assert_payload_parity(
        &ServicePayload::TxExit {
            tx_id: "tx-42".into(),
            reason: "cancelled <admin> & verified".into(),
        },
        r#"{"TxID":"tx-42","Reason":"cancelled \u003cadmin\u003e \u0026 verified"}"#,
        "35f19d73507fdd504638da293866cfe2513000c861104541f883d2e3772c454c",
    );
}

#[test]
fn adjustment_create_handles_omitempty_related_tx_id() {
    assert_payload_parity(
        &ServicePayload::AdjustmentCreate {
            member_id: "mem-1".into(),
            amount: 500,
            direction: ServiceAdjustDirection::Credit,
            reason: "correction".into(),
            related_tx_id: String::new(),
        },
        r#"{"MemberID":"mem-1","Amount":500,"Direction":"credit","Reason":"correction"}"#,
        "79db97521481a6f220561696c2455479c3977cf96a3a155b38d0c185390164d6",
    );
    assert_payload_parity(
        &ServicePayload::AdjustmentCreate {
            member_id: "mem-1".into(),
            amount: 500,
            direction: ServiceAdjustDirection::Debit,
            reason: "fee <1>".into(),
            related_tx_id: "tx-9".into(),
        },
        r#"{"MemberID":"mem-1","Amount":500,"Direction":"debit","Reason":"fee \u003c1\u003e","RelatedTxID":"tx-9"}"#,
        "fe9e1e86e47af84e61baec9ca50ae19f27d4f89a5488d88467e8e6fafc287ba9",
    );
}

#[test]
fn listing_create_encodes_nullable_price_matching_go_pointer() {
    assert_payload_parity(
        &ServicePayload::ListingCreate {
            kind: ServiceListingType::Offer,
            title: "Bike repair".into(),
            description: "Quick & clean".into(),
            price: None,
        },
        r#"{"Type":"offer","Title":"Bike repair","Description":"Quick \u0026 clean","Price":null}"#,
        "a6269c8e0d287c38abff722bd79d0cdf9703eb5e64314c71fc6c04943a3ccef1",
    );
    assert_payload_parity(
        &ServicePayload::ListingCreate {
            kind: ServiceListingType::Request,
            title: "Tutoring".into(),
            description: "Math".into(),
            price: Some(2500),
        },
        r#"{"Type":"request","Title":"Tutoring","Description":"Math","Price":2500}"#,
        "b50bafc483dc561d58ae6b382f80db3d0eda1be5332c301f5a01ef043a9fd064",
    );
}

#[test]
fn dispute_lifecycle_payloads_match_go_bytes_and_sha256() {
    assert_payload_parity(
        &ServicePayload::DisputeOpen {
            tx_id: "tx-1".into(),
            category: "quality".into(),
            statement: "Item <damaged> & late".into(),
        },
        r#"{"TxID":"tx-1","Category":"quality","Statement":"Item \u003cdamaged\u003e \u0026 late"}"#,
        "a331eed1c0dd84c10ce1c8d0f184d08a506eca43233670e6bac62220bc091194",
    );
    assert_payload_parity(
        &ServicePayload::DisputeRespond {
            dispute_id: "disp-1".into(),
            response: "Delivered on time".into(),
        },
        r#"{"DisputeID":"disp-1","Response":"Delivered on time"}"#,
        "509dc6aaf5726f1505b18f255eef6dfd1200c600e6a44f67cbd265d2bd59b601",
    );
    assert_payload_parity(
        &ServicePayload::DisputeResolve {
            dispute_id: "disp-1".into(),
            outcome: "partially_upheld".into(),
            amount: 300,
            rationale: "Partial refund".into(),
            waive_response: true,
            waive_reason: "urgent".into(),
        },
        r#"{"DisputeID":"disp-1","Outcome":"partially_upheld","Amount":300,"Rationale":"Partial refund","WaiveResponse":true,"WaiveReason":"urgent"}"#,
        "e66fff0a27fd9b758e52603914382c007686874bf1d17a6ef1f1a31653363d90",
    );
    assert_payload_parity(
        &ServicePayload::DisputeReReview {
            dispute_id: "disp-1".into(),
            reason: "New evidence".into(),
        },
        r#"{"DisputeID":"disp-1","Reason":"New evidence"}"#,
        "2519e7cf003e98b0f0c8fc728354c9f25793640775c8767884824144d74be700",
    );
    assert_payload_parity(
        &ServicePayload::DisputeReReviewDecide {
            dispute_id: "disp-1".into(),
            outcome: "confirmed".into(),
            amount: 0,
            rationale: "Original stands".into(),
        },
        r#"{"DisputeID":"disp-1","Outcome":"confirmed","Amount":0,"Rationale":"Original stands"}"#,
        "e48cc90f6c8d5f2d3afd9841c48b9a166052f34b6cde9b0e25ba60b71c3a8c4d",
    );
}

#[test]
fn report_signal_and_announcement_payloads_match_go_bytes_and_sha256() {
    assert_payload_parity(
        &ServicePayload::ReportCreate {
            target_type: "listing".into(),
            target_id: "lst-1".into(),
            category: "spam".into(),
            note: "repeated".into(),
            dispute_id: String::new(),
        },
        r#"{"TargetType":"listing","TargetID":"lst-1","Category":"spam","Note":"repeated"}"#,
        "3d146fc649af3f78f90afe87e66d9a49ab10a87ba8f5ca5831f1da4c47e4148a",
    );
    assert_payload_parity(
        &ServicePayload::ReportCreate {
            target_type: "member".into(),
            target_id: "mem-2".into(),
            category: "scam".into(),
            note: "linked".into(),
            dispute_id: "disp-7".into(),
        },
        r#"{"TargetType":"member","TargetID":"mem-2","Category":"scam","Note":"linked","DisputeID":"disp-7"}"#,
        "99d8b4e42c8684aa8987831e7a64b657d8ca872454ac89a420cfdf6e4d97731b",
    );
    assert_payload_parity(
        &ServicePayload::ReportHandle {
            report_id: "rep-1".into(),
            note: "reviewed".into(),
        },
        r#"{"ReportID":"rep-1","Note":"reviewed"}"#,
        "aa8476d9cf6bfd043c8d1915655e167e9dc07d043465507f3f386fb452c9ff5a",
    );
    assert_payload_parity(
        &ServicePayload::SignalResolve {
            signal_id: "sig-1".into(),
            outcome: "no-action".into(),
            reason: "expected seasonal traffic".into(),
        },
        r#"{"SignalID":"sig-1","Outcome":"no-action","Reason":"expected seasonal traffic"}"#,
        "aeea4f3adbdeae90d498fdd92e6997690c49c11bbb97b7b96a0a92059d7d1101",
    );
    assert_payload_parity(
        &ServicePayload::AnnouncementCreate {
            title: "Market Day".into(),
            body: "Saturday & Sunday".into(),
            effective_at: "0001-01-01T00:00:00Z".into(),
            supersedes_id: String::new(),
        },
        r#"{"Title":"Market Day","Body":"Saturday \u0026 Sunday","EffectiveAt":"0001-01-01T00:00:00Z","SupersedesID":""}"#,
        "3e02ffa44c7b100caa7ea0157f2a7f4aac377503dade584543ea0bb1051103a6",
    );
    assert_payload_parity(
        &ServicePayload::AnnouncementCreate {
            title: "Update".into(),
            body: "Details".into(),
            effective_at: "2026-07-01T09:30:00Z".into(),
            supersedes_id: "ann-1".into(),
        },
        r#"{"Title":"Update","Body":"Details","EffectiveAt":"2026-07-01T09:30:00Z","SupersedesID":"ann-1"}"#,
        "5d535fb360aad986387ad60dd10571383491ea71fd47d59b19d3351c164bf4b5",
    );
}

#[test]
fn policy_update_handles_omitempty_threshold_and_open_grant_risk() {
    assert_payload_parity(
        &ServicePayload::PolicyUpdate {
            policy: Box::new(default_service_policy()),
            reason: "initial".into(),
            notice_days: None,
            notice_reason: String::new(),
            confirm_open_grant_risk: false,
        },
        r#"{"Policy":{"currency_name":"credit","decimals":2,"default_credit_limit":0,"max_tx_amount":100000000,"proposal_expiry_days":7,"dispute_window_days":30,"join_mode":"invite","departure_rule":"retain","signup_grant":0,"limit_warning_days":0,"default_flag_blocks_payer":false,"directory_visibility":"members-only","response_period_days":7,"re_review_window_days":14,"limit_warning_percent":80,"inactivity_days":0,"activity_signals_enabled":false,"velocity_signal_proposals":20,"velocity_signal_window_minutes":60,"reciprocal_signal_trades":5,"reciprocal_signal_window_days":7},"Reason":"initial","NoticeDays":null,"NoticeReason":""}"#,
        "3786945e2c2c2e836071fce5da8553455d414ba54ba58f454a272bfe7830704c",
    );

    let mut custom = default_service_policy();
    custom.default_credit_limit = 5000;
    custom.join_mode = "open".into();
    custom.departure_rule = "settle-to-zero".into();
    custom.signup_grant = 1000;
    custom.limit_warning_days = 14;
    custom.default_flag_blocks_payer = true;
    custom.directory_visibility = "public".into();
    custom.dual_control_threshold = 2500;
    custom.inactivity_days = 90;
    custom.activity_signals_enabled = true;

    assert_payload_parity(
        &ServicePayload::PolicyUpdate {
            policy: Box::new(custom),
            reason: "enable open grant".into(),
            notice_days: Some(14),
            notice_reason: "standard".into(),
            confirm_open_grant_risk: true,
        },
        r#"{"Policy":{"currency_name":"credit","decimals":2,"default_credit_limit":5000,"max_tx_amount":100000000,"proposal_expiry_days":7,"dispute_window_days":30,"join_mode":"open","departure_rule":"settle-to-zero","signup_grant":1000,"limit_warning_days":14,"default_flag_blocks_payer":true,"directory_visibility":"public","dual_control_threshold":2500,"response_period_days":7,"re_review_window_days":14,"limit_warning_percent":80,"inactivity_days":90,"activity_signals_enabled":true,"velocity_signal_proposals":20,"velocity_signal_window_minutes":60,"reciprocal_signal_trades":5,"reciprocal_signal_window_days":7},"Reason":"enable open grant","NoticeDays":14,"NoticeReason":"standard","ConfirmOpenGrantRisk":true}"#,
        "aa932ac780db009e5a5524ee4853eeb1d4c20f594ac8bf9d85d6d2d3a8f10c52",
    );
}

#[test]
fn admin_recovery_and_invitation_create_match_go_sorted_map_and_struct() {
    assert_payload_parity(
        &ServicePayload::AdminRecoveryRequest {
            member_id: "mem-1".into(),
            network_id: "net-1".into(),
        },
        r#"{"member":"mem-1","network":"net-1"}"#,
        "cee78a7645def820323ce54561f853046e327a903bc32c8a6464dfa20295444e",
    );
    assert_payload_parity(
        &ServicePayload::AdminRecoveryObject {
            member_id: "mem-2".into(),
            network_id: "net-1".into(),
            request_id: "rec-9".into(),
        },
        r#"{"member":"mem-2","network":"net-1","request":"rec-9"}"#,
        "32ffb898fe56ae7bbc05430c54f6ff409c3b68814962efb8ac4a29a296a7f451",
    );
    assert_payload_parity(
        &ServicePayload::InvitationCreate {
            ttl_nanos: 604_800_000_000_000,
        },
        r#"{"TTL":604800000000000}"#,
        "61277c71c92d472355ecf831a9c4b5fa82b8f9bcdf5c72492d30bbd70d03d6e8",
    );
}

#[test]
fn existing_variants_unchanged_and_partial_objects_rejected() {
    let propose = ServicePayload::Propose {
        counterparty_id: "m-2".into(),
        direction: ServiceDirection::Pay,
        amount: 100,
        listing_id: String::new(),
        note: "a&b".into(),
    };
    assert_eq!(
        std::str::from_utf8(&propose.canonical_json_bytes().unwrap()).unwrap(),
        r#"{"CounterpartyID":"m-2","Direction":"pay","Amount":100,"ListingID":"","Note":"a\u0026b"}"#
    );
    let tx_ref = ServicePayload::TxRef {
        tx_id: "t-1".into(),
    };
    assert_eq!(
        std::str::from_utf8(&tx_ref.canonical_json_bytes().unwrap()).unwrap(),
        r#"{"TxID":"t-1"}"#
    );
    let reverse = ServicePayload::Reverse {
        tx_id: "t-1".into(),
        amount: 50,
        reason: "dup".into(),
    };
    assert_eq!(
        std::str::from_utf8(&reverse.canonical_json_bytes().unwrap()).unwrap(),
        r#"{"TxID":"t-1","Amount":50,"Reason":"dup"}"#
    );

    // Partial or extra-field objects must fail closed instead of matching a subset variant.
    assert!(serde_json::from_str::<ServicePayload>(r#"{"TxID":"t","Amount":5}"#).is_err());
    assert!(
        serde_json::from_str::<ServicePayload>(r#"{"member":"m","network":"n","extra":"x"}"#)
            .is_err()
    );
    assert!(
        serde_json::from_str::<ServicePayload>(r#"{"DisputeID":"d","Outcome":"upheld"}"#).is_err()
    );
}
