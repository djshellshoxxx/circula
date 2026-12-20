//! API-056, API-057 and SEC-011 wire contracts.

use circula_client::{
    AdjustmentDirection, AdjustmentRequest, AdjustmentResult, AdjustmentStatus, CirculaClient,
    ClientError, HttpMethod, HttpRequest, HttpResponse, IdempotencyKey, MinorWireAmount, NetworkId,
    PageCursor, ReversalRequest, Transport,
};
use serde_json::{json, Value};
use std::cell::RefCell;

struct Mock {
    status: u16,
    body: Value,
    requests: RefCell<Vec<HttpRequest>>,
}

impl Transport for Mock {
    fn send(&self, request: &HttpRequest) -> Result<HttpResponse, ClientError> {
        self.requests.borrow_mut().push(request.clone());
        Ok(HttpResponse {
            status: self.status,
            headers: vec![
                ("Idempotent-Replayed".into(), "true".into()),
                ("X-Request-Id".into(), "request".into()),
            ],
            body: serde_json::to_vec(&self.body).unwrap(),
        })
    }
}

fn client(status: u16, body: Value) -> CirculaClient<Mock> {
    CirculaClient::new(Mock {
        status,
        body,
        requests: RefCell::default(),
    })
    .with_network(NetworkId::new("demo").unwrap())
}

fn key() -> IdempotencyKey {
    IdempotencyKey::new("stable").unwrap()
}

fn adjustment() -> AdjustmentRequest {
    AdjustmentRequest {
        member_id: "member".into(),
        direction: AdjustmentDirection::Credit,
        amount_minor: MinorWireAmount::positive(25).unwrap(),
        reason: "correction".into(),
        related_transaction_id: Some("trade".into()),
    }
}

fn pending(status: &str) -> Value {
    json!({"id":"p","member_id":"member","proposer_member_id":"admin","direction":"credit","amount_minor":"25",
        "reason":"correction","status":status,"created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-08T00:00:00Z",
        "decided_by_member_id":null,"decided_at":null,"transaction_id":null,"related_transaction_id":"trade"})
}

fn posted(kind: &str) -> Value {
    json!({"id":"tx","kind":kind,"status":"completed","payer_member_id":null,"payee_member_id":"member",
        "amount_minor":"25","description":"","my_direction":null,"listing_id":null,"original_transaction_id":if kind=="reversal"{Some("trade")}else{None},
        "reversed_total_minor":"0","proposed_at":"2026-01-01T00:00:00Z","expires_at":null,
        "completed_at":"2026-01-01T00:00:00Z","posted_ledger_seq":1})
}

#[test]
fn create_distinguishes_posting_from_dual_control() {
    let c = client(201, posted("adjustment"));
    let response = c.create_adjustment(&adjustment(), &key()).unwrap();
    assert!(matches!(response.data,AdjustmentResult::Posted(tx) if tx.id=="tx"));
    assert!(response.idempotent_replayed);
    let requests = c.transport().requests.borrow();
    let r = &requests[0];
    assert_eq!(r.target, "/api/v1/admin/adjustments");
    assert_eq!(r.method, HttpMethod::Post);
    assert_eq!(r.header("X-Network"), Some("demo"));
    assert_eq!(r.header("Idempotency-Key"), Some("stable"));
    assert_eq!(
        serde_json::from_slice::<Value>(r.body.as_ref().unwrap()).unwrap(),
        json!({
            "member_id":"member","direction":"credit","amount_minor":"25","reason":"correction","related_transaction_id":"trade"
        })
    );
    let c = client(202, pending("pending"));
    let response = c.create_adjustment(&adjustment(), &key()).unwrap();
    assert_eq!(response.request_id.as_deref(), Some("request"));
    assert!(
        matches!(response.data,AdjustmentResult::Request(p) if p.status==AdjustmentStatus::Pending && p.related_transaction_id.as_deref()==Some("trade"))
    );
}

#[test]
fn status_and_receipt_must_agree() {
    for (status, body) in [
        (202, posted("adjustment")),
        (201, pending("pending")),
        (201, posted("trade")),
        (200, posted("adjustment")),
    ] {
        assert!(matches!(
            client(status, body).create_adjustment(&adjustment(), &key()),
            Err(ClientError::InvalidResponse(_))
        ));
    }
    for bad in [json!("0"), json!(25), json!("025")] {
        let mut body = pending("pending");
        body["amount_minor"] = bad;
        assert!(client(202, body)
            .create_adjustment(&adjustment(), &key())
            .is_err());
    }
    assert!(matches!(
        client(403, json!({})).create_adjustment(&adjustment(), &key()),
        Err(ClientError::UnexpectedStatus { status: 403, .. })
    ));
}

#[test]
fn list_get_and_decide() {
    let c = client(200, json!({"data":[pending("pending")],"next_cursor":null}));
    let cursor = PageCursor::new("a+b").unwrap();
    let page = c
        .list_pending_adjustments(Some(AdjustmentStatus::Pending), Some(&cursor), Some(10))
        .unwrap();
    assert_eq!(page.data.items[0].id, "p");
    assert_eq!(
        c.transport().requests.borrow()[0].target,
        "/api/v1/admin/adjustments?status=pending&cursor=a%2Bb&limit=10"
    );
    let c = client(200, pending("pending"));
    assert_eq!(c.get_pending_adjustment("p").unwrap().data.id, "p");
    assert_eq!(
        c.transport().requests.borrow()[0].target,
        "/api/v1/admin/adjustments/p"
    );
    for (action, body) in [
        ("approve", posted("adjustment")),
        ("reject", pending("rejected")),
        ("cancel", pending("cancelled")),
    ] {
        let c = client(200, body);
        match action {
            "approve" => assert_eq!(c.approve_adjustment("p").unwrap().data.id, "tx"),
            "reject" => assert_eq!(
                c.reject_adjustment("p").unwrap().data.status,
                AdjustmentStatus::Rejected
            ),
            _ => assert_eq!(
                c.cancel_adjustment("p").unwrap().data.status,
                AdjustmentStatus::Cancelled
            ),
        }
        let r = c.transport().requests.borrow()[0].clone();
        assert_eq!(r.method, HttpMethod::Post);
        assert_eq!(r.target, format!("/api/v1/admin/adjustments/p/{action}"));
        assert!(r.body.is_none());
        assert!(r.header("Idempotency-Key").is_none());
    }
}

#[test]
fn reversal_omits_full_amount_and_encodes_partial_as_string() {
    for amount in [None, Some(MinorWireAmount::positive(25).unwrap())] {
        let c = client(201, posted("reversal"));
        let req = ReversalRequest {
            reason: "duplicate".into(),
            amount_minor: amount,
        };
        c.reverse_transaction("trade", &req, &key()).unwrap();
        let r = c.transport().requests.borrow()[0].clone();
        assert_eq!(r.target, "/api/v1/admin/transactions/trade/reversal");
        assert_eq!(r.header("Idempotency-Key"), Some("stable"));
        let body: Value = serde_json::from_slice(r.body.as_ref().unwrap()).unwrap();
        assert_eq!(
            body.get("amount_minor"),
            amount.map(|_| json!("25")).as_ref()
        );
        assert_eq!(body["reason"], "duplicate");
        assert!(c.reverse_transaction("another", &req, &key()).is_err());
    }
}

#[test]
fn invalid_commands_never_reach_transport() {
    let c = client(201, posted("adjustment"));
    for amount in [0, (1 << 50) + 1] {
        let req = AdjustmentRequest {
            amount_minor: MinorWireAmount::new(amount).unwrap(),
            ..adjustment()
        };
        assert!(c.create_adjustment(&req, &key()).is_err());
    }
    for reason in [" ".into(), "é".repeat(501)] {
        let req = AdjustmentRequest {
            reason,
            ..adjustment()
        };
        assert!(c.create_adjustment(&req, &key()).is_err());
    }
    let zero = ReversalRequest {
        reason: "reason".into(),
        amount_minor: Some(MinorWireAmount::ZERO),
    };
    assert!(c.reverse_transaction("trade", &zero, &key()).is_err());
    assert!(c.approve_adjustment("../approve").is_err());
    assert!(c.list_pending_adjustments(None, None, Some(101)).is_err());
    assert!(c.transport().requests.borrow().is_empty());
}

#[test]
fn reason_limit_applies_after_whitespace_trimming() {
    let c = client(201, posted("adjustment"));
    let req = AdjustmentRequest {
        reason: format!("  {}  ", "é".repeat(500)),
        ..adjustment()
    };
    c.create_adjustment(&req, &key()).unwrap();
}
