use circula_client::client::filters::{
    AuditFilter, ListingFilter, TransactionFilter, TransactionRole,
};
use circula_client::{
    CirculaClient, ClientError, HttpMethod, HttpRequest, HttpResponse, IdempotencyKey, ListingKind,
    NetworkId, PageCursor, StrongEtag, Transport,
};
use circula_core::TxStatus;

struct Mock<F>(F);
impl<F: Fn(&HttpRequest) -> HttpResponse> Transport for Mock<F> {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        Ok((self.0)(req))
    }
}

fn response(status: u16, body: &str) -> HttpResponse {
    HttpResponse {
        status,
        headers: vec![
            ("ETag".into(), r#""v2""#.into()),
            ("X-Request-Id".into(), "request".into()),
        ],
        body: body.as_bytes().to_vec(),
    }
}

#[test]
fn filters_use_encoded_scoped_queries_and_pagination() {
    let client = CirculaClient::new(Mock(|req:&HttpRequest| {
        assert_eq!(req.method,HttpMethod::Get);
        assert_eq!(req.header("X-Network"),Some("community"));
        match req.target.as_str() {
            "/api/v1/listings?kind=offer&q=tea%20%26%20coffee&member_id=abc&cursor=a%2Bb&limit=10"
            | "/api/v1/transactions?status=proposed%2Cdisputed&role=payee"
            | "/api/v1/audit-events?action=tx.completed&from=2026-01-02T01%3A02%3A03%2B03%3A00&to=2026-01-03T00%3A00%3A00Z&limit=1" => (),
            other => panic!("unexpected request {other}"),
        }
        response(200,r#"{"data":[],"next_cursor":null}"#)
    })).with_network(NetworkId::new("community").unwrap());
    client
        .list_listings_filtered(
            ListingFilter {
                kind: Some(ListingKind::Offer),
                query: Some("tea & coffee"),
                member_id: Some("abc"),
                ..Default::default()
            },
            Some(&PageCursor::new("a+b").unwrap()),
            Some(10),
        )
        .unwrap();
    client
        .list_transactions_filtered(
            TransactionFilter {
                statuses: &[TxStatus::Proposed, TxStatus::Disputed],
                role: Some(TransactionRole::Payee),
            },
            None,
            None,
        )
        .unwrap();
    client
        .list_audit_events_filtered(
            AuditFilter {
                action: Some("tx.completed"),
                from: Some("2026-01-02T01:02:03+03:00"),
                to: Some("2026-01-03T00:00:00Z"),
            },
            None,
            Some(1),
        )
        .unwrap();
}

#[test]
fn invalid_filters_and_blank_reasons_do_not_send() {
    let client = CirculaClient::new(Mock(|_: &HttpRequest| -> HttpResponse {
        panic!("unexpected request")
    }));
    assert!(client
        .list_transactions_filtered(
            TransactionFilter {
                statuses: &[TxStatus::Accepted],
                ..Default::default()
            },
            None,
            None
        )
        .is_err());
    assert!(client
        .list_listings_filtered(
            ListingFilter {
                query: Some(&"é".repeat(101)),
                ..Default::default()
            },
            None,
            None
        )
        .is_err());
    assert!(client
        .list_audit_events_filtered(
            AuditFilter {
                action: Some("cir_invalid"),
                ..Default::default()
            },
            None,
            None
        )
        .is_err());
    assert!(client
        .list_audit_events_filtered(
            AuditFilter {
                from: Some(" "),
                ..Default::default()
            },
            None,
            None
        )
        .is_err());
    assert!(client
        .cancel_transaction_with_reason("id", " ", &IdempotencyKey::new("key").unwrap())
        .is_err());
}

#[test]
fn cancellation_includes_reason_and_guards() {
    let client = CirculaClient::new(Mock(|req: &HttpRequest| {
        assert_eq!(req.method, HttpMethod::Post);
        assert_eq!(req.target, "/api/v1/transactions/t/cancel");
        assert_eq!(req.header("Idempotency-Key"), Some("key"));
        assert!(req.header("If-Match").is_none());
        assert_eq!(
            req.body.as_deref(),
            Some(br#"{"reason":"duplicate"}"#.as_slice())
        );
        response(
            200,
            r#"{"id":"t","kind":"trade","status":"cancelled","amount_minor":"10","description":"","reversed_total_minor":"0","proposed_at":"2026-01-01T00:00:00Z"}"#,
        )
    }));
    let result = client
        .cancel_transaction_with_reason("t", "duplicate", &IdempotencyKey::new("key").unwrap())
        .unwrap();
    assert_eq!(result.data.status, TxStatus::Cancelled);
}

#[test]
fn listing_cache_distinguishes_unchanged_changed_and_invalid_responses() {
    let old = StrongEtag::new(r#""v1""#).unwrap();
    let new = StrongEtag::new(r#""v2""#).unwrap();
    let client = CirculaClient::new(Mock(|req: &HttpRequest| {
        assert_eq!(req.target, "/api/v1/listings/l");
        assert_eq!(req.header("If-None-Match"), Some(new.as_str()));
        response(304, "")
    }));
    let result = client.get_listing_if_changed("l", &new).unwrap();
    assert!(result.data.is_none());
    assert_eq!(result.etag.as_ref(), Some(&new));
    assert_eq!(result.request_id.as_deref(), Some("request"));
    let client = CirculaClient::new(Mock(|_: &HttpRequest| {
        response(
            200,
            r#"{"id":"l","member_id":"a","kind":"offer","title":"tea","description":"","status":"active","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-02T00:00:00Z"}"#,
        )
    }));
    let changed = client.get_listing_if_changed("l", &old).unwrap();
    assert_eq!(changed.data.unwrap().title, "tea");
    assert_eq!(changed.etag.as_ref(), Some(&new));
    for (status, body, cached) in [(304, "", &old), (304, "body", &new), (200, "null", &old)] {
        let invalid = CirculaClient::new(Mock(|_: &HttpRequest| response(status, body)));
        assert!(invalid.get_listing_if_changed("l", cached).is_err());
    }
}
