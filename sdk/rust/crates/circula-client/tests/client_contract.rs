//! Contract tests verifying CPS-017 wire rules, headers, error catalog, and DTO parity
//! for `circula-client`.

use std::cell::RefCell;
use std::collections::VecDeque;

use circula_client::{
    escape_json_pointer_token, parse_api_response, parse_service_trade_direction,
    parse_trade_direction, service_field_to_api_pointer, trade_direction_to_service,
    trade_direction_to_wire, unescape_json_pointer_token, validate_path_segment, AuditEventView,
    BalanceDirection, BearerToken, CirculaClient, ClientError, CreateListingRequest,
    CreateTransactionRequest, ErrorCode, Http1Transport, HttpMethod, HttpRequest, HttpResponse,
    IdempotencyKey, ListingKind, MinorWireAmount, NetworkId, NetworkPolicyView, Page, PageCursor,
    ProblemDetails, RequestBuilder, SignedMinorWireAmount, StrongEtag, TradeDirection, Transport,
    WireFormatError, ALL_CANONICAL_ERROR_CODES, ALL_DOMAIN_ERROR_CODES, MAX_IDEMPOTENCY_KEY_LEN,
    MAX_PAGE_CURSOR_LEN, MAX_REQUEST_BODY_BYTES, PROBLEM_TYPE_PREFIX,
};
use circula_core::{AccountState, TxKind, TxStatus};
use zeroize::{Zeroize, ZeroizeOnDrop};

struct MockTransport {
    requests: RefCell<Vec<HttpRequest>>,
    responses: RefCell<VecDeque<HttpResponse>>,
}

impl MockTransport {
    fn with_responses(responses: Vec<HttpResponse>) -> Self {
        Self {
            requests: RefCell::new(Vec::new()),
            responses: RefCell::new(responses.into_iter().collect()),
        }
    }

    fn take_requests(&self) -> Vec<HttpRequest> {
        self.requests.borrow_mut().drain(..).collect()
    }
}

impl Transport for MockTransport {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        self.requests.borrow_mut().push(req.clone());
        self.responses
            .borrow_mut()
            .pop_front()
            .ok_or_else(|| ClientError::Transport("no queued mock response".to_owned()))
    }
}

fn json_resp(status: u16, body: &str, extra_headers: &[(&str, &str)]) -> HttpResponse {
    let mut headers = vec![
        (
            "Content-Type".to_owned(),
            "application/json; charset=utf-8".to_owned(),
        ),
        ("X-Request-Id".to_owned(), "req-test-0001".to_owned()),
    ];
    for (k, v) in extra_headers {
        headers.push(((*k).to_owned(), (*v).to_owned()));
    }
    HttpResponse {
        status,
        headers,
        body: body.as_bytes().to_vec(),
    }
}

fn problem_resp(status: u16, body: &str, extra_headers: &[(&str, &str)]) -> HttpResponse {
    let mut headers = vec![
        (
            "Content-Type".to_owned(),
            "application/problem+json; charset=utf-8".to_owned(),
        ),
        ("X-Request-Id".to_owned(), "req-err-0001".to_owned()),
    ];
    for (k, v) in extra_headers {
        headers.push(((*k).to_owned(), (*v).to_owned()));
    }
    HttpResponse {
        status,
        headers,
        body: body.as_bytes().to_vec(),
    }
}

const SAMPLE_TX_JSON: &str = r#"{
    "id": "01950000-0000-7000-8000-000000000001",
    "kind": "trade",
    "status": "proposed",
    "payer_member_id": "01950000-0000-7000-8000-000000000010",
    "payee_member_id": "01950000-0000-7000-8000-000000000020",
    "amount_minor": "1250",
    "my_direction": "pay",
    "listing_id": null,
    "description": "fresh bread",
    "original_transaction_id": null,
    "reversed_total_minor": "0",
    "proposed_at": "2026-12-19T05:00:00.000Z",
    "expires_at": "2026-12-26T05:00:00.000Z",
    "completed_at": null,
    "posted_ledger_seq": null,
    "future_additive_field": "ignored"
}"#;

const SAMPLE_BALANCE_JSON: &str = r#"{
    "member_id": "01950000-0000-7000-8000-000000000010",
    "account_state": "active",
    "balance_minor": "-500",
    "credit_limit_minor": "10000",
    "reserved_minor": "1250",
    "available_minor": "8250",
    "awaiting_from_others_minor": "0",
    "direction": "in_debt",
    "decimals": 2,
    "ledger_seq": 42,
    "unknown_future_metric": 99
}"#;

const SAMPLE_LISTING_JSON: &str = r#"{
    "id": "01950000-0000-7000-8000-000000000030",
    "member_id": "01950000-0000-7000-8000-000000000010",
    "kind": "offer",
    "title": "Sourdough loaf",
    "description": "Baked Saturday morning",
    "price_minor": "750",
    "status": "active",
    "created_at": "2026-12-19T04:00:00.000Z",
    "updated_at": "2026-12-19T04:00:00.000Z"
}"#;

const SAMPLE_NETWORK_JSON: &str = r#"{
    "id": "01950000-0000-7000-8000-000000000099",
    "name": "Local Circle",
    "slug": "local-circle",
    "status": "active",
    "currency_name": "Hours",
    "decimals": 2,
    "join_mode": "invite",
    "dispute_window_days": 14,
    "proposal_expiry_days": 7,
    "max_tx_amount_minor": "50000",
    "default_credit_limit_minor": "10000",
    "policy_version": 3,
    "suspended": false,
    "suspensions": [],
    "admin_required": false,
    "closure": null,
    "capabilities": ["circula.api.v1"]
}"#;

fn build_client(responses: Vec<HttpResponse>) -> CirculaClient<MockTransport> {
    let token = BearerToken::new("cir_secret_token_value_123").expect("valid token");
    let net = NetworkId::new("local-circle").expect("valid network");
    CirculaClient::new(MockTransport::with_responses(responses))
        .with_bearer_token(token)
        .with_network(net)
}

#[test]
fn client_health_get_network_and_get_balance() {
    let client = build_client(vec![
        json_resp(200, r#"{"status":"ok","version":"1.0.0"}"#, &[]),
        json_resp(200, SAMPLE_NETWORK_JSON, &[]),
        json_resp(200, SAMPLE_BALANCE_JSON, &[]),
    ]);

    let health = client.health().expect("health ok");
    assert_eq!(health.data.status, "ok");
    assert_eq!(health.data.version.as_deref(), Some("1.0.0"));

    let network = client.get_network().expect("network ok");
    assert_eq!(network.data.slug, "local-circle");
    assert!(network.data.is_writable());

    let balance = client.get_balance().expect("balance ok");
    assert_eq!(balance.data.account_state, AccountState::Active);
    assert_eq!(balance.data.balance_minor.value(), -500);
    assert_eq!(balance.data.credit_limit_minor.value(), 10000);
    assert_eq!(balance.data.reserved_minor.value(), 1250);
    assert_eq!(balance.data.available_minor.value(), 8250);
    assert_eq!(balance.data.direction, BalanceDirection::InDebt);
    assert_eq!(balance.data.decimals, 2);
    assert_eq!(balance.data.ledger_seq, 42);

    let reqs = client.transport().take_requests();
    assert_eq!(reqs.len(), 3);

    assert_eq!(reqs[0].method, HttpMethod::Get);
    assert_eq!(reqs[0].target, "/healthz");
    assert!(reqs[0].header("authorization").is_none());
    assert!(reqs[0].header("x-network").is_none());
    assert_eq!(reqs[0].header("accept"), Some("application/json"));

    assert_eq!(reqs[1].method, HttpMethod::Get);
    assert_eq!(reqs[1].target, "/api/v1/network");
    assert_eq!(
        reqs[1].header("authorization"),
        Some("Bearer cir_secret_token_value_123")
    );
    assert_eq!(reqs[1].header("x-network"), Some("local-circle"));

    assert_eq!(reqs[2].method, HttpMethod::Get);
    assert_eq!(reqs[2].target, "/api/v1/accounts/me");
    assert_eq!(reqs[2].header("x-network"), Some("local-circle"));
}

#[test]
fn network_is_writable_gates() {
    let mut net: NetworkPolicyView = serde_json::from_str(SAMPLE_NETWORK_JSON).expect("parse");
    assert!(net.is_writable());
    net.read_only = Some(true);
    assert!(!net.is_writable());
    net.read_only = Some(false);
    net.suspended = true;
    assert!(!net.is_writable());
    net.suspended = false;
    net.admin_required = true;
    assert!(!net.is_writable());
}

#[test]
fn client_transactions_lifecycle_and_headers() {
    let accept_json = format!(
        r#"{{
            "id": "01950000-0000-7000-8000-000000000001",
            "kind": "trade",
            "status": "completed",
            "payer_member_id": "01950000-0000-7000-8000-000000000010",
            "payee_member_id": "01950000-0000-7000-8000-000000000020",
            "amount_minor": "1250",
            "my_direction": "receive",
            "listing_id": null,
            "description": "fresh bread",
            "original_transaction_id": null,
            "reversed_total_minor": "0",
            "proposed_at": "2026-12-19T05:00:00.000Z",
            "expires_at": "2026-12-26T05:00:00.000Z",
            "completed_at": "2026-12-19T05:01:00.000Z",
            "posted_ledger_seq": 43,
            "account": {SAMPLE_BALANCE_JSON}
        }}"#
    );
    let page_json = format!(r#"{{"data":[{SAMPLE_TX_JSON}],"next_cursor":"tok.mac"}}"#);

    let client = build_client(vec![
        json_resp(200, &page_json, &[]),
        json_resp(201, SAMPLE_TX_JSON, &[("Idempotent-Replayed", "true")]),
        json_resp(200, &accept_json, &[("ETag", r#""v2""#)]),
        json_resp(200, SAMPLE_TX_JSON, &[]),
        json_resp(200, SAMPLE_TX_JSON, &[]),
    ]);

    let cursor = PageCursor::new("abc.def").expect("cursor");
    let listed = client
        .list_transactions(Some(&cursor), Some(25))
        .expect("list ok");
    assert_eq!(listed.data.items.len(), 1);
    assert_eq!(listed.data.items[0].kind, TxKind::Trade);
    assert_eq!(listed.data.items[0].status, TxStatus::Proposed);
    assert_eq!(
        listed.data.next_cursor.as_ref().map(PageCursor::as_str),
        Some("tok.mac")
    );

    let propose_req = CreateTransactionRequest {
        counterparty_member_id: "01950000-0000-7000-8000-000000000020".to_owned(),
        direction: TradeDirection::Pay,
        amount_minor: MinorWireAmount::positive(1250).expect("positive"),
        listing_id: None,
        description: Some("fresh bread".to_owned()),
    };
    let idem_propose = IdempotencyKey::new("idem-propose-001").expect("key");
    let proposed = client
        .propose_transaction(&propose_req, &idem_propose)
        .expect("propose ok");
    assert!(proposed.idempotent_replayed);
    assert_eq!(proposed.request_id.as_deref(), Some("req-test-0001"));

    let tx_id = "01950000-0000-7000-8000-000000000001";
    let etag = StrongEtag::new(r#""v1""#).expect("etag");
    let idem_accept = IdempotencyKey::new("idem-accept-001").expect("key");
    let accepted = client
        .accept_transaction(tx_id, &idem_accept, Some(&etag))
        .expect("accept ok");
    assert_eq!(accepted.data.transaction.status, TxStatus::Completed);
    assert!(accepted.data.account.is_some());
    assert_eq!(
        accepted.etag.as_ref().map(StrongEtag::as_str),
        Some(r#""v2""#)
    );

    let idem_decline = IdempotencyKey::new("idem-decline-001").expect("key");
    let _ = client
        .decline_transaction(tx_id, &idem_decline, Some(&etag))
        .expect("decline ok");

    let idem_cancel = IdempotencyKey::new("idem-cancel-001").expect("key");
    let _ = client
        .cancel_transaction(tx_id, &idem_cancel, None)
        .expect("cancel ok");

    let reqs = client.transport().take_requests();
    assert_eq!(reqs.len(), 5);
    assert_eq!(
        reqs[0].target,
        "/api/v1/transactions?cursor=abc.def&limit=25"
    );

    assert_eq!(reqs[1].method, HttpMethod::Post);
    assert_eq!(reqs[1].target, "/api/v1/transactions");
    assert_eq!(reqs[1].header("idempotency-key"), Some("idem-propose-001"));
    assert_eq!(
        reqs[1].header("content-type"),
        Some("application/json; charset=utf-8")
    );
    let sent_body: serde_json::Value =
        serde_json::from_slice(reqs[1].body.as_deref().expect("body")).expect("json");
    assert_eq!(sent_body["amount_minor"], "1250");
    assert_eq!(sent_body["direction"], "pay");

    assert_eq!(
        reqs[2].target,
        "/api/v1/transactions/01950000-0000-7000-8000-000000000001/accept"
    );
    assert_eq!(reqs[2].header("idempotency-key"), Some("idem-accept-001"));
    assert_eq!(reqs[2].header("if-match"), Some(r#""v1""#));

    assert_eq!(
        reqs[3].target,
        "/api/v1/transactions/01950000-0000-7000-8000-000000000001/decline"
    );
    assert_eq!(reqs[3].header("if-match"), Some(r#""v1""#));

    assert_eq!(
        reqs[4].target,
        "/api/v1/transactions/01950000-0000-7000-8000-000000000001/cancel"
    );
    assert!(reqs[4].header("if-match").is_none());
}

#[test]
fn client_listings_and_local_validation() {
    let page_json = format!(r#"{{"data":[{SAMPLE_LISTING_JSON}],"next_cursor":null}}"#);
    let client = build_client(vec![
        json_resp(200, &page_json, &[]),
        json_resp(201, SAMPLE_LISTING_JSON, &[("ETag", r#""list-1""#)]),
    ]);

    let page = client.list_listings(None, Some(100)).expect("list ok");
    assert_eq!(page.data.items.len(), 1);
    assert!(page.data.next_cursor.is_none());
    assert_eq!(page.data.items[0].price_minor.map(|m| m.value()), Some(750));

    let req = CreateListingRequest {
        kind: ListingKind::Offer,
        title: "Sourdough loaf".to_owned(),
        description: Some("Baked Saturday morning".to_owned()),
        price_minor: Some(MinorWireAmount::positive(750).expect("positive")),
    };
    let key = IdempotencyKey::new("idem-list-001").expect("key");
    let created = client.create_listing(&req, &key).expect("create ok");
    assert_eq!(
        created.etag.as_ref().map(StrongEtag::as_str),
        Some(r#""list-1""#)
    );

    // Reject zero amount on propose_transaction and zero price on create_listing locally.
    let zero_tx = CreateTransactionRequest {
        counterparty_member_id: "01950000-0000-7000-8000-000000000020".to_owned(),
        direction: TradeDirection::Receive,
        amount_minor: MinorWireAmount::ZERO,
        listing_id: None,
        description: None,
    };
    assert!(matches!(
        client.propose_transaction(&zero_tx, &key),
        Err(ClientError::WireFormat(WireFormatError::InvalidAmount(_)))
    ));
    let zero_listing = CreateListingRequest {
        kind: ListingKind::Offer,
        title: "Free".to_owned(),
        description: None,
        price_minor: Some(MinorWireAmount::ZERO),
    };
    assert!(matches!(
        client.create_listing(&zero_listing, &key),
        Err(ClientError::WireFormat(WireFormatError::InvalidAmount(_)))
    ));

    // Reject out-of-range pagination limits locally.
    assert!(matches!(
        client.list_transactions(None, Some(0)),
        Err(ClientError::WireFormat(WireFormatError::InvalidLimit(0)))
    ));
    assert!(matches!(
        client.list_listings(None, Some(101)),
        Err(ClientError::WireFormat(WireFormatError::InvalidLimit(101)))
    ));

    // Reject traversal ID on transaction action.
    assert!(matches!(
        client.accept_transaction("../admin", &key, None),
        Err(ClientError::WireFormat(WireFormatError::InvalidPath(_)))
    ));
}

#[test]
fn minor_wire_amount_strict_serialization_and_parsing() {
    let valid_unsigned = [
        ("0", 0i64),
        ("1", 1),
        ("1250", 1250),
        ("9223372036854775807", i64::MAX),
    ];
    for (wire, expected) in valid_unsigned {
        let json = format!(r#""{wire}""#);
        let parsed: MinorWireAmount = serde_json::from_str(&json).expect("valid unsigned");
        assert_eq!(parsed.value(), expected);
        assert_eq!(serde_json::to_string(&parsed).expect("ser"), json);
    }

    let invalid_unsigned = [
        "0",
        "1250",
        "12.50",
        "-5",
        "null",
        "true",
        r#""""#,
        r#""00""#,
        r#""01""#,
        r#""+1""#,
        r#""-1""#,
        r#""-0""#,
        r#""1.5""#,
        r#""1e3""#,
        r#"" 10""#,
        r#""10 ""#,
        r#""1,000""#,
        r#""9223372036854775808""#,
        r#""10000000000000000000""#,
    ];
    for bad in invalid_unsigned {
        let res: Result<MinorWireAmount, _> = serde_json::from_str(bad);
        assert!(res.is_err(), "expected unsigned rejection for {bad}");
    }

    // Signed wire amounts.
    let valid_signed = [
        ("0", 0i64),
        ("42", 42),
        ("-500", -500),
        ("9223372036854775807", i64::MAX),
        ("-9223372036854775808", i64::MIN),
    ];
    for (wire, expected) in valid_signed {
        let json = format!(r#""{wire}""#);
        let parsed: SignedMinorWireAmount = serde_json::from_str(&json).expect("valid signed");
        assert_eq!(parsed.value(), expected);
        assert_eq!(serde_json::to_string(&parsed).expect("ser"), json);
        assert_eq!(MinorWireAmount::format_signed(expected), wire);
    }

    for bad in [
        "12",
        "1.2",
        r#""-0""#,
        r#""+1""#,
        r#""01""#,
        r#""-01""#,
        r#""-9223372036854775809""#,
        r#""9223372036854775808""#,
    ] {
        let res: Result<SignedMinorWireAmount, _> = serde_json::from_str(bad);
        assert!(res.is_err(), "expected signed rejection for {bad}");
    }
}

#[test]
fn rfc9457_all_19_domain_and_all_canonical_error_codes() {
    assert_eq!(ALL_DOMAIN_ERROR_CODES.len(), 19);
    assert_eq!(ALL_CANONICAL_ERROR_CODES.len(), 35);

    for code in &ALL_DOMAIN_ERROR_CODES {
        assert!(code.is_domain_code(), "{code:?} should be a domain code");
        let status = code
            .default_http_status()
            .expect("domain code has HTTP status");
        let expected_type = format!("{PROBLEM_TYPE_PREFIX}{}", code.as_str());
        assert_eq!(code.problem_type_uri(), expected_type);

        let body = format!(
            r#"{{
                "type": "{expected_type}",
                "title": "Test Title",
                "status": {status},
                "detail": "detail text",
                "instance": "/api/v1/transactions",
                "code": "{code_str}",
                "request_id": "req-12345678",
                "errors": [{{"pointer": "/amount_minor", "code": "invalid-amount", "detail": "bad"}}],
                "blockers": ["open-dispute"],
                "current_status": "completed"
            }}"#,
            code_str = code.as_str(),
        );
        let resp = problem_resp(status, &body, &[("Retry-After", "5")]);
        let err = parse_api_response::<serde_json::Value>(resp).expect_err("must be error");
        let problem = err.problem().expect("ProblemDetails");
        assert_eq!(problem.code, *code);
        assert_eq!(problem.status, status);
        assert_eq!(problem.problem_type, expected_type);
        assert_eq!(problem.request_id, "req-12345678");
        assert_eq!(problem.retry_after.as_deref(), Some("5"));
        assert_eq!(problem.errors.len(), 1);
        assert_eq!(problem.errors[0].pointer, "/amount_minor");
        assert_eq!(problem.blockers, vec!["open-dispute".to_owned()]);
        assert_eq!(problem.current_status.as_deref(), Some("completed"));
        assert_eq!(
            err.is_retryable(),
            matches!(code, ErrorCode::RateLimited | ErrorCode::Unavailable)
        );
    }

    // Verify all 35 canonical codes round-trip via serde and wire code parsing.
    for code in &ALL_CANONICAL_ERROR_CODES {
        let json = serde_json::to_string(code).expect("ser");
        let decoded: ErrorCode = serde_json::from_str(&json).expect("de");
        assert_eq!(&decoded, code);
        assert_eq!(ErrorCode::from_wire_code(code.as_str()), *code);
    }
    assert_eq!(ErrorCode::MfaRequired.default_http_status(), None);
    assert_eq!(
        ErrorCode::MemberHasOpenBalance.default_http_status(),
        Some(409)
    );
    assert!(ErrorCode::IdempotencyRequestInProgress.is_retryable_unchanged());

    // Forward compatibility for unknown future error codes (API-074).
    let unknown_problem = ProblemDetails::from_json_bytes(
        br#"{
            "type": "urn:circula:problem:future-extension",
            "title": "Future",
            "status": 418,
            "detail": "future detail",
            "instance": "/api/v1/x",
            "code": "future-extension",
            "request_id": "req-future"
        }"#,
    )
    .expect("parse unknown problem");
    assert_eq!(
        unknown_problem.code,
        ErrorCode::Unknown("future-extension".to_owned())
    );
    assert_eq!(unknown_problem.code.default_http_status(), None);
}

#[test]
fn header_path_query_and_token_safety() {
    // IdempotencyKey bounds.
    assert!(IdempotencyKey::new("").is_err());
    assert!(IdempotencyKey::new("a".repeat(MAX_IDEMPOTENCY_KEY_LEN)).is_ok());
    assert!(IdempotencyKey::new("a".repeat(MAX_IDEMPOTENCY_KEY_LEN + 1)).is_err());
    assert!(IdempotencyKey::new("bad\r\nInjected: 1").is_err());
    assert!(IdempotencyKey::new("bad\x7f").is_err());

    // StrongEtag validation.
    assert!(StrongEtag::new(r#""abc123""#).is_ok());
    assert!(StrongEtag::new(r#"W/"abc123""#).is_err());
    assert!(StrongEtag::new("abc123").is_err());
    assert!(StrongEtag::new(r#""a"b""#).is_err());
    assert!(StrongEtag::new(r#""a,*,b""#).is_err());
    assert!(StrongEtag::new(r#""a b""#).is_err());
    assert!(StrongEtag::new("\"a\r\nb\"").is_err());

    // PageCursor bounds.
    assert!(PageCursor::new("").is_err());
    assert!(PageCursor::new("x".repeat(MAX_PAGE_CURSOR_LEN)).is_ok());
    assert!(PageCursor::new("x".repeat(MAX_PAGE_CURSOR_LEN + 1)).is_err());
    assert!(PageCursor::new("has space").is_err());

    // Path traversal & CRLF rejection.
    for bad_seg in ["", ".", "..", "a/b", "a\\b", "a?b", "a#b", "a%2f", "a\r\nb"] {
        assert!(
            validate_path_segment(bad_seg).is_err(),
            "expected segment rejection for {bad_seg:?}"
        );
    }
    assert!(RequestBuilder::api_v1(HttpMethod::Get, "/../secret").is_err());
    assert!(RequestBuilder::api_v1(HttpMethod::Get, "/transactions//1").is_err());
    assert!(RequestBuilder::api_v1(HttpMethod::Get, "/transactions")
        .expect("builder")
        .header("X-Test", "ok\r\nEvil: true")
        .is_err());
    assert!(RequestBuilder::api_v1(HttpMethod::Get, "/transactions")
        .expect("builder")
        .header("Bad Header", "value")
        .is_err());

    // Credentials forbidden in query strings (API-012).
    assert!(RequestBuilder::api_v1(HttpMethod::Get, "/transactions")
        .expect("builder")
        .query_param("token", "abc")
        .is_err());
    assert!(RequestBuilder::api_v1(HttpMethod::Get, "/transactions")
        .expect("builder")
        .query_param("q", "cir_secret123")
        .is_err());

    // PATCH uses application/merge-patch+json.
    let patch_req = RequestBuilder::api_v1(HttpMethod::Patch, "/listings/123")
        .expect("builder")
        .json_body(&serde_json::json!({"title": "New"}))
        .expect("body")
        .build()
        .expect("build");
    assert_eq!(
        patch_req.header("content-type"),
        Some("application/merge-patch+json; charset=utf-8")
    );

    // Body size limit (> 64 KiB rejected).
    let oversized = serde_json::json!({"blob": "x".repeat(MAX_REQUEST_BODY_BYTES)});
    assert!(RequestBuilder::api_v1(HttpMethod::Post, "/listings")
        .expect("builder")
        .json_body(&oversized)
        .is_err());

    // BearerToken Zeroize + ZeroizeOnDrop + redacted Debug.
    fn assert_zeroize_traits<T: Zeroize + ZeroizeOnDrop>() {}
    assert_zeroize_traits::<BearerToken>();

    let tok = BearerToken::new("cir_super_secret_token").expect("tok");
    let dbg_tok = format!("{tok:?}");
    assert!(!dbg_tok.contains("cir_super_secret_token"));
    assert!(dbg_tok.contains("REDACTED"));

    let req = RequestBuilder::api_v1(HttpMethod::Get, "/accounts/me")
        .expect("builder")
        .bearer_token(&tok)
        .header("Cookie", "circula_session=sess_secret")
        .expect("cookie")
        .header("X-CSRF-Token", "csrf_secret")
        .expect("csrf")
        .header("Proxy-Authorization", "Basic proxy_secret")
        .expect("proxy-auth")
        .header("X-Api-Key", "api_key_secret")
        .expect("x-api-key")
        .build()
        .expect("build");
    let dbg_req = format!("{req:?}");
    assert!(!dbg_req.contains("cir_super_secret_token"));
    assert!(!dbg_req.contains("sess_secret"));
    assert!(!dbg_req.contains("csrf_secret"));
    assert!(!dbg_req.contains("proxy_secret"));
    assert!(!dbg_req.contains("api_key_secret"));

    // Hop-by-hop and framing headers are rejected case-insensitively.
    for forbidden in [
        "transfer-encoding",
        "Transfer-Encoding",
        "content-length",
        "CONTENT-LENGTH",
        "host",
        "Host",
        "connection",
        "Connection",
    ] {
        let err = RequestBuilder::api_v1(HttpMethod::Post, "/listings")
            .expect("builder")
            .header(forbidden, "chunked")
            .expect_err("forbidden header must be rejected");
        assert!(
            matches!(err, ClientError::InvalidRequest(_)),
            "expected ClientError::InvalidRequest for {forbidden}, got: {err:?}"
        );
    }
}

#[test]
fn vocab_adapters_and_rfc6901_pointer_escaping() {
    assert_eq!(trade_direction_to_wire(TradeDirection::Pay), "pay");
    assert_eq!(trade_direction_to_wire(TradeDirection::Receive), "receive");
    assert_eq!(trade_direction_to_service(TradeDirection::Pay), "pay");
    assert_eq!(
        trade_direction_to_service(TradeDirection::Receive),
        "request"
    );

    assert_eq!(parse_trade_direction("pay"), Ok(TradeDirection::Pay));
    assert_eq!(
        parse_trade_direction("receive"),
        Ok(TradeDirection::Receive)
    );
    assert!(parse_trade_direction("request").is_err());

    assert_eq!(
        parse_service_trade_direction("pay"),
        Ok(TradeDirection::Pay)
    );
    assert_eq!(
        parse_service_trade_direction("request"),
        Ok(TradeDirection::Receive)
    );
    assert!(parse_service_trade_direction("receive").is_err());

    // Exact 12-entry CPS-017 §3.2 rename table.
    let renames = [
        ("amount", "/amount_minor"),
        ("counterparty_id", "/counterparty_member_id"),
        ("note", "/description"),
        ("price", "/price_minor"),
        ("type", "/kind"),
        ("rationale", "/reason"),
        ("default_credit_limit", "/default_credit_limit_minor"),
        ("max_tx_amount", "/max_tx_amount_minor"),
        ("signup_grant", "/signup_grant_minor"),
        ("dual_control_threshold", "/dual_control_threshold_minor"),
        ("limit", "/credit_limit_minor"),
        ("tx_id", "/transaction_id"),
        ("custom/field~1", "/custom~1field~01"),
    ];
    for (svc, ptr) in renames {
        assert_eq!(service_field_to_api_pointer(svc), ptr);
    }

    // RFC 6901 round-trip and invalid escapes.
    let raw = "a/b~c~1d/0";
    let escaped = escape_json_pointer_token(raw);
    assert_eq!(escaped, "a~1b~0c~01d~10");
    assert_eq!(unescape_json_pointer_token(&escaped).as_deref(), Ok(raw));
    assert!(unescape_json_pointer_token("bad~").is_err());
    assert!(unescape_json_pointer_token("bad~2").is_err());
}

#[test]
fn http1_transport_refuses_https_and_bad_urls() {
    assert!(matches!(
        Http1Transport::new("https://circula.example"),
        Err(ClientError::TlsUnsupported(_))
    ));
    assert!(Http1Transport::new("ftp://example.com").is_err());
    assert!(Http1Transport::new("http://user:pass@127.0.0.1:8080").is_err());
    assert!(Http1Transport::new("http://127.0.0.1:8080?x=1").is_err());
    assert!(Http1Transport::new("http://127.0.0.1:8080/a/../b").is_err());

    let ipv6 = Http1Transport::new("http://[::1]:8080/sub/").expect("ipv6 ok");
    assert_eq!(ipv6.host_header(), "[::1]:8080");

    // Defensively reject Transfer-Encoding even on manually constructed HttpRequest.
    let smuggled = HttpRequest {
        method: HttpMethod::Post,
        target: "/api/v1/listings".to_owned(),
        headers: vec![("Transfer-Encoding".to_owned(), "chunked".to_owned())],
        body: Some(b"{}".to_vec()),
    };
    let err = ipv6
        .send(&smuggled)
        .expect_err("Transfer-Encoding must be rejected before connect");
    assert!(
        matches!(err, ClientError::InvalidRequest(_)),
        "expected ClientError::InvalidRequest, got: {err:?}"
    );
}

#[test]
fn audit_event_view_and_page_envelope_deserialize() {
    let audit_json = r#"{
        "id": "01950000-0000-7000-8000-000000000100",
        "seq": 7,
        "occurred_at": "2026-12-19T05:00:00.000Z",
        "actor_type": "member",
        "actor_id": "01950000-0000-7000-8000-000000000010",
        "action": "trade.proposed",
        "target_type": "transaction",
        "target_id": "01950000-0000-7000-8000-000000000001",
        "request_id": "req-audit-01",
        "reason": "",
        "summary_before": null,
        "summary_after": {"amount_minor": "1250"},
        "hash": "abcdef0123456789"
    }"#;
    let page_json = format!(r#"{{"data":[{audit_json}],"next_cursor":null}}"#);
    let page: Page<AuditEventView> = serde_json::from_str(&page_json).expect("audit page");
    assert_eq!(page.items.len(), 1);
    assert_eq!(page.items[0].seq, 7);
    assert_eq!(page.items[0].action, "trade.proposed");
    assert!(page.next_cursor.is_none());
}

#[test]
fn profile_and_network_scopes_stay_separate() {
    let member = r#"{"id":"m","display_name":"Sam","status":"active"}"#;
    let page = format!(r#"{{"data":[{member}],"next_cursor":null}}"#);
    let client = build_client(vec![
        json_resp(
            200,
            r#"{"person_id":"p","time_zone":null,"memberships":[{"network_id":"n","member_id":"m","roles":["reviewer"],"status":"active","display_name":"Sam"}]}"#,
            &[],
        ),
        json_resp(200, &page, &[]),
        json_resp(200, member, &[]),
        json_resp(200, r#"{"data":[],"next_cursor":null}"#, &[]),
    ]);
    assert_eq!(
        client.get_me().unwrap().data.memberships[0].roles,
        [circula_client::MemberRole::Reviewer]
    );
    let members = client.list_members(None, Some(2)).unwrap().data;
    assert_eq!(client.get_member("m").unwrap().data, members.items[0]);
    assert!(client.get_member("../me").is_err());
    client.list_audit_events(None, None).unwrap();
    let reqs = client.transport().take_requests();
    assert_eq!(reqs[0].target, "/api/v1/me");
    assert!(reqs[0].header("x-network").is_none());
    assert!(reqs[0].header("authorization").is_some());
    assert_eq!(reqs[1].target, "/api/v1/members?limit=2");
    assert_eq!(reqs[2].target, "/api/v1/members/m");
    assert_eq!(reqs[3].target, "/api/v1/audit-events");
    assert!(reqs[1..]
        .iter()
        .all(|r| r.header("x-network") == Some("local-circle")));
}

#[test]
fn signed_account_history_and_transaction_events() {
    let detail = SAMPLE_TX_JSON.replace(
        "\"kind\":",
        r#""events_url":"/api/v1/transactions/t/events","kind":"#,
    );
    let client = build_client(vec![
        json_resp(
            200,
            r#"{"as_of":"2026-02-03T01:02:03Z","balance_minor":"-42","direction":"in_debt","decimals":2,"ledger_seq":23,"has_postings_by_as_of":true}"#,
            &[],
        ),
        json_resp(
            200,
            r#"{"data":[{"transaction_id":"t","kind":"trade","status":"completed","ledger_seq":23,"amount_minor":"-42","counterparty_member_id":"m","counterparty_display_name":"Sam","posted_at":"2026-02-03T01:02:03Z"}],"next_cursor":null}"#,
            &[],
        ),
        json_resp(200, &detail, &[]),
        json_resp(
            200,
            r#"{"data":[{"from":"","to":"proposed","actor_type":"member","actor_id":"m","occurred_at":"2026-02-03T01:02:03Z"},{"from":"proposed","to":"expired","actor_type":"system","actor_id":"","occurred_at":"2026-02-10T01:02:03Z"}],"next_cursor":null}"#,
            &[],
        ),
    ]);
    assert_eq!(
        client
            .get_balance_at("2026-02-03T02:02:03+01:00")
            .unwrap()
            .data
            .balance_minor
            .value(),
        -42
    );
    assert_eq!(
        client.list_account_entries(None, None).unwrap().data.items[0]
            .amount_minor
            .value(),
        -42
    );
    assert_eq!(
        client.get_transaction("t").unwrap().data.transaction.status,
        TxStatus::Proposed
    );
    let events = client
        .list_transaction_events("t", None, Some(2))
        .unwrap()
        .data
        .items;
    assert_eq!(events[0].from, None);
    assert_eq!(events[1].from, Some(TxStatus::Proposed));
    assert!(client.list_transaction_events("t/x", None, None).is_err());
    let reqs = client.transport().take_requests();
    assert_eq!(
        reqs[0].target,
        "/api/v1/accounts/me?at=2026-02-03T02%3A02%3A03%2B01%3A00"
    );
    assert_eq!(reqs[1].target, "/api/v1/accounts/me/entries");
    assert_eq!(reqs[2].target, "/api/v1/transactions/t");
    assert_eq!(reqs[3].target, "/api/v1/transactions/t/events?limit=2");
}

#[test]
fn listing_patch_preserves_null_and_preconditions() {
    use circula_client::{ListingStatus, PatchListingRequest};
    let client = build_client(vec![
        json_resp(200, SAMPLE_LISTING_JSON, &[("ETag", r#""r1""#)]),
        json_resp(
            200,
            &SAMPLE_LISTING_JSON.replace(r#""750""#, "null"),
            &[("ETag", r#""r2""#)],
        ),
    ]);
    let tag = client.get_listing("L").unwrap().etag.unwrap();
    let mut patch = PatchListingRequest {
        status: Some(ListingStatus::Paused),
        ..Default::default()
    };
    assert_eq!(
        serde_json::to_string(&patch).unwrap(),
        r#"{"status":"paused"}"#
    );
    patch.price_minor = Some(Some(MinorWireAmount::new(1).unwrap()));
    assert_eq!(serde_json::to_value(&patch).unwrap()["price_minor"], "1");
    patch.price_minor = Some(Some(MinorWireAmount::ZERO));
    assert!(client.patch_listing("L", &patch, &tag).is_err());
    patch.price_minor = Some(None);
    assert!(client
        .patch_listing("L", &patch, &tag)
        .unwrap()
        .data
        .price_minor
        .is_none());
    let reqs = client.transport().take_requests();
    assert_eq!(reqs.len(), 2);
    assert_eq!(reqs[0].target, "/api/v1/listings/L");
    assert_eq!(reqs[1].target, reqs[0].target);
    assert_eq!(reqs[1].method, HttpMethod::Patch);
    assert_eq!(reqs[1].header("If-Match"), Some(r#""r1""#));
    assert_eq!(
        reqs[1].header("content-type"),
        Some("application/merge-patch+json; charset=utf-8")
    );
    assert_eq!(
        reqs[1].body.as_deref(),
        Some(&br#"{"price_minor":null,"status":"paused"}"#[..])
    );
}

const CASE_JSON: &str = r#"{"id":"d","transaction_id":"t","opened_by":"m","category":"wrong_amount","statement":"charged twice","status":"open","outcome":null,"reversal_amount_minor":"0","reviewer_id":null,"reason":"","opened_at":"2026-01-01T12:00:00Z","decided_at":null}"#;

#[test]
fn dispute_queries_are_scoped_and_reports_require_an_explicit_read() {
    use circula_core::DisputeStatus;
    let mut detail: serde_json::Value = serde_json::from_str(CASE_JSON).unwrap();
    let transaction: serde_json::Value = serde_json::from_str(SAMPLE_TX_JSON).unwrap();
    let extra = serde_json::json!({"transaction":transaction,"payer_display_name":"M","payee_display_name":"P","events":[{"action":"opened","actor_id":"m","occurred_at":"2026-01-01T12:00:00Z"}],"response":null,"re_review":null,"response_deadline":"2026-01-08T12:00:00Z","decision_target":"2026-01-22T12:00:00Z","response_overdue":false,"decision_overdue":false,"transaction_reports_url":"/api/v1/disputes/d/reports"});
    detail
        .as_object_mut()
        .unwrap()
        .extend(extra.as_object().unwrap().clone());
    let client = build_client(vec![
        json_resp(
            200,
            &format!(r#"{{"data":[{CASE_JSON}],"next_cursor":null}}"#),
            &[],
        ),
        json_resp(200, &detail.to_string(), &[]),
        json_resp(
            200,
            r#"{"data":[{"id":"r","category":"scam","status":"open"}],"next_cursor":null}"#,
            &[],
        ),
    ]);
    let cases = client
        .list_disputes(
            &[DisputeStatus::Open, DisputeStatus::UnderReview],
            Some("t"),
            None,
            Some(5),
        )
        .unwrap();
    assert_eq!(cases.data.items[0].id, "d");
    let case = client.get_dispute("d").unwrap();
    assert_eq!(case.data.events[0].action, "opened");
    assert_eq!(case.data.dispute.status, DisputeStatus::Open);
    let reqs = client.transport().take_requests();
    assert_eq!(reqs.len(), 2);
    assert_eq!(
        reqs[0].target,
        "/api/v1/disputes?status=open%2Cunder_review&transaction_id=t&limit=5"
    );
    assert_eq!(reqs[1].target, "/api/v1/disputes/d");
    assert!(client.list_dispute_reports("d/../e", None, None).is_err());
    assert_eq!(
        client
            .list_dispute_reports("d", None, None)
            .unwrap()
            .data
            .items[0]
            .category,
        "scam"
    );
    assert_eq!(
        client.transport().take_requests()[0].target,
        "/api/v1/disputes/d/reports"
    );
}

#[test]
fn dispute_actions_use_the_correct_key_and_wire_amounts() {
    use circula_client::{
        DisputeCategory, OpenDisputeRequest, ReReviewDecision, ReReviewOutcome,
        ResolveDisputeRequest, ResponseWaiver,
    };
    use circula_core::{DisputeOutcome, DisputeStatus};
    let pending = CASE_JSON
        .replace(r#""open""#, r#""posting_pending""#)
        .replace(r#""outcome":null"#, r#""outcome":"partially_upheld""#)
        .replace(r#""0""#, r#""100""#);
    let rr = r#"{"id":"a","requested_by":"m","reason":"new information","requested_at":"2026-01-22T12:00:00Z","status":"requested","reviewer_id":null,"outcome":null,"reversal_amount_minor":"0","decision_reason":"","decided_at":null}"#;
    let client = build_client(vec![
        json_resp(201, CASE_JSON, &[]),
        json_resp(
            201,
            r#"{"id":"r","responder_member_id":"p","response":"correct","submitted_at":"2026-01-02T10:00:00Z"}"#,
            &[],
        ),
        json_resp(
            200,
            &CASE_JSON.replace(r#""open""#, r#""under_review""#),
            &[],
        ),
        json_resp(200, &pending, &[("Idempotent-Replayed", "true")]),
        json_resp(200, &pending.replace("posting_pending", "resolved"), &[]),
        json_resp(201, rr, &[]),
        json_resp(
            200,
            &rr.replace("requested\"", "decided\"")
                .replace(r#""outcome":null"#, r#""outcome":"confirmed""#),
            &[],
        ),
        json_resp(200, &CASE_JSON.replace(r#""open""#, r#""withdrawn""#), &[]),
    ]);
    let key = |k: &str| IdempotencyKey::new(k).unwrap();
    client
        .open_dispute(
            &OpenDisputeRequest {
                transaction_id: "t".into(),
                category: DisputeCategory::WrongAmount,
                statement: "charged twice".into(),
            },
            &key("open"),
        )
        .unwrap();
    client
        .respond_dispute("d", "correct", &key("response"))
        .unwrap();
    client.review_dispute("d").unwrap();
    let mut res = ResolveDisputeRequest {
        outcome: DisputeOutcome::PartiallyUpheld,
        reason: "duplicate".into(),
        amount_minor: None,
        waiver: None,
    };
    assert!(client.resolve_dispute("d", &res, &key("invalid")).is_err());
    res.amount_minor = Some(MinorWireAmount::ZERO);
    assert!(client.resolve_dispute("d", &res, &key("invalid")).is_err());
    res.amount_minor = Some(MinorWireAmount::new(100).unwrap());
    let result = client.resolve_dispute("d", &res, &key("resolve")).unwrap();
    assert!(result.idempotent_replayed);
    assert_eq!(result.data.status, DisputeStatus::PostingPending);
    assert_eq!(result.data.reversal_amount_minor.value(), 100);
    res.outcome = DisputeOutcome::Dismissed;
    assert!(client.resolve_dispute("d", &res, &key("invalid")).is_err());
    res.amount_minor = None;
    res.waiver = Some(ResponseWaiver::new("time sensitive".into()));
    assert_eq!(
        serde_json::to_value(&res).unwrap(),
        serde_json::json!({"reason":"duplicate","outcome":"dismissed","waive_response":true,"waive_reason":"time sensitive"})
    );
    client.retry_dispute_posting("d").unwrap();
    client
        .request_re_review("d", "new information", &key("appeal"))
        .unwrap();
    let mut decision = ReReviewDecision {
        outcome: ReReviewOutcome::Confirmed,
        reason: "confirmed".into(),
        amount_minor: Some(MinorWireAmount::new(1).unwrap()),
    };
    assert!(client
        .decide_re_review("d", &decision, &key("invalid"))
        .is_err());
    decision.amount_minor = None;
    assert_eq!(
        client
            .decide_re_review("d", &decision, &key("decision"))
            .unwrap()
            .data
            .outcome,
        Some(ReReviewOutcome::Confirmed)
    );
    client.withdraw_dispute("other").unwrap();
    let reqs = client.transport().take_requests();
    let expected = [
        ("", Some("open")),
        ("/d/response", Some("response")),
        ("/d/review", None),
        ("/d/resolve", Some("resolve")),
        ("/d/retry-posting", None),
        ("/d/re-review", Some("appeal")),
        ("/d/re-review/decision", Some("decision")),
        ("/other/withdraw", None),
    ];
    assert_eq!(reqs.len(), expected.len());
    for (req, (path, idem)) in reqs.iter().zip(expected) {
        assert_eq!(req.method, HttpMethod::Post);
        assert_eq!(req.target, format!("/api/v1/disputes{path}"));
        assert_eq!(req.header("Idempotency-Key"), idem);
        assert_eq!(req.header("X-Network"), Some("local-circle"));
        assert_eq!(req.body.is_some(), idem.is_some());
    }
    let body = |i: usize| {
        serde_json::from_slice::<serde_json::Value>(reqs[i].body.as_deref().unwrap()).unwrap()
    };
    assert_eq!(body(0)["category"], "wrong_amount");
    assert_eq!(body(1)["response"], "correct");
    assert_eq!(
        body(3),
        serde_json::json!({"outcome":"partially_upheld","reason":"duplicate","amount_minor":"100"})
    );
    assert_eq!(body(5)["reason"], "new information");
    assert_eq!(
        body(6),
        serde_json::json!({"outcome":"confirmed","reason":"confirmed"})
    );
}

#[test]
fn diagnostics_omit_private_request_and_response_data() {
    let builder = RequestBuilder::api_v1(HttpMethod::Post, "/disputes/private-id/response")
        .unwrap()
        .bearer_token(&BearerToken::new("private-token").unwrap())
        .query_param("cursor", "private-cursor")
        .unwrap()
        .json_body(&serde_json::json!({"response":"private-case"}))
        .unwrap();
    let response = json_resp(502, "private-case", &[("Set-Cookie", "private-cookie")]);
    for dbg in [
        format!("{builder:?}"),
        format!("{:?}", builder.build().unwrap()),
        format!("{response:?}"),
    ] {
        assert!(!dbg.contains("private-"));
        assert!(!dbg.contains("112, 114, 105, 118")); // Raw bytes of "priv".
    }
    let err = parse_api_response::<()>(response).unwrap_err();
    for msg in [err.to_string(), format!("{err:?}")] {
        assert!(msg.contains("502"));
        assert!(!msg.contains("private-case"));
    }
}

#[test]
fn invitation_redemption_is_person_scoped_and_omits_unaccepted_terms() {
    use circula_client::InvitationToken;
    fn assert_scrub<T: Zeroize + ZeroizeOnDrop>() {}
    assert_scrub::<InvitationToken>();
    let client = build_client(vec![
        json_resp(
            201,
            r#"{"id":"i","token":"inv_private","expires_at":"2026-01-08T12:00:00Z","created_at":"2026-01-01T12:00:00Z"}"#,
            &[],
        ),
        json_resp(
            201,
            r#"{"network_id":"n","member_id":"m","display_name":"Guest","status":"active","roles":[]}"#,
            &[],
        ),
    ]);
    let key = IdempotencyKey::new("issue-invitation").unwrap();
    assert!(client.create_invitation(59, &key).is_err());
    assert!(client.create_invitation(7_776_001, &key).is_err());
    assert!(InvitationToken::new("../unsafe".into()).is_err());
    let invite = client.create_invitation(60, &key).unwrap().data;
    client
        .accept_invitation(
            &invite.token,
            "Guest",
            None,
            &IdempotencyKey::new("accept-invitation").unwrap(),
        )
        .unwrap();
    let reqs = client.transport().take_requests();
    assert_eq!(reqs.len(), 2);
    assert_eq!(reqs[0].header("X-Network"), Some("local-circle"));
    assert!(reqs[1].header("X-Network").is_none());
    assert!(reqs[1].header("Authorization").is_some());
    assert_eq!(reqs[1].header("Idempotency-Key"), Some("accept-invitation"));
    assert_eq!(reqs[1].target, "/api/v1/invitations/inv_private/accept");
    assert!(!format!("{:?}", reqs[1]).contains("inv_private"));
    assert_eq!(
        reqs[1].body.as_deref(),
        Some(&br#"{"display_name":"Guest"}"#[..])
    );
}

#[test]
fn membership_changes_bind_the_exact_revision_and_audited_reason() {
    use circula_client::{MemberAction, RemovalReason, RemoveMemberRequest};
    let member = r#"{"id":"m","status":"active","display_name":"Sam","roles":[],"join_method":"invite","default_flag":false,"joined_at":"2026-01-01T12:00:00Z"}"#;
    let client = build_client(vec![json_resp(200, member, &[]); 5]);
    let tag = StrongEtag::new(r#""member-v1""#).unwrap();
    let operations = [
        ("approve", MemberAction::Approve),
        ("deny", MemberAction::Deny),
        ("suspend", MemberAction::Suspend),
        ("reinstate", MemberAction::Reinstate),
    ];
    for (name, action) in operations {
        client
            .update_member(
                "m",
                action,
                "reviewed",
                &tag,
                &IdempotencyKey::new(name).unwrap(),
            )
            .unwrap();
    }
    let rm = RemoveMemberRequest {
        reason_code: RemovalReason::RuleBreach,
        reason: Some("reviewed".into()),
        transaction_id: None,
    };
    client
        .remove_member("m", &rm, &tag, &IdempotencyKey::new("remove").unwrap())
        .unwrap();
    let requests = client.transport().take_requests();
    for (req, route) in requests
        .iter()
        .zip(["approve", "deny", "suspend", "reinstate", "remove"])
    {
        assert_eq!(req.target, format!("/api/v1/admin/members/m/{route}"));
        assert_eq!(req.header("If-Match"), Some(tag.as_str()));
        assert_eq!(req.header("Idempotency-Key"), Some(route));
        let body: serde_json::Value = serde_json::from_slice(req.body.as_deref().unwrap()).unwrap();
        assert_eq!(body["reason"], "reviewed");
        if route == "remove" {
            assert_eq!(body["reason_code"], "rule_breach");
            assert!(body.get("transaction_id").is_none());
        } else {
            assert!(body.get("reason_code").is_none());
        }
    }
}

#[test]
fn policy_patch_distinguishes_explicit_zero_and_false_from_default_omission() {
    use circula_client::PolicyPatch;
    let change = PolicyPatch {
        signup_grant_minor: Some(MinorWireAmount::ZERO),
        activity_signals_enabled: Some(false),
        ..Default::default()
    };
    assert_eq!(
        serde_json::to_value(change).unwrap(),
        serde_json::json!({"signup_grant_minor":"0","activity_signals_enabled":false})
    );
}

#[test]
fn export_checks_scope_budget_and_digest_before_releasing_bytes() {
    use circula_client::{ExportFormat, ExportJob, ExportScope};
    let meta = r#"{"id":"job","scope":"mine","format":"json","status":"complete","created_at":"now","expires_at":"later","bytes":3,"sha256":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad","artefact_url":"https://example.org/ignore"}"#;
    let job: ExportJob = serde_json::from_str(meta).unwrap();
    let zip = |bytes: &[u8]| HttpResponse {
        status: 200,
        headers: vec![
            ("Content-Type".into(), "application/zip".into()),
            ("X-Content-SHA256".into(), job.sha256.clone().unwrap()),
        ],
        body: bytes.to_vec(),
    };
    let c = CirculaClient::new(MockTransport::with_responses(vec![
        json_resp(201, meta, &[]),
        zip(b"bad"),
        zip(b"abc"),
    ]));
    assert!(c
        .create_export(
            ExportScope::Audit,
            ExportFormat::Json,
            &IdempotencyKey::new("audit").unwrap()
        )
        .is_err());
    assert!(c.download_export(&job, 2).is_err());
    assert!(c.download_export(&job, 3).is_err());
    assert_eq!(c.download_export(&job, 3).unwrap().as_bytes(), b"abc");
    let requests = c.transport().take_requests();
    assert_eq!(requests.len(), 3);
    assert_eq!(requests[2].target, "/api/v1/exports/job/artefact");
}
