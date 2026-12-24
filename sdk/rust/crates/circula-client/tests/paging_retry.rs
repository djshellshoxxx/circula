use std::cell::RefCell;
use std::time::Duration;

use circula_client::{
    collect_all, CirculaClient, ClientError, HttpRequest, HttpResponse, IdempotencyKey,
    RetryPolicy, Transport,
};

struct Script {
    replies: RefCell<Vec<HttpResponse>>,
    seen: RefCell<Vec<HttpRequest>>,
}

impl Script {
    fn client(mut replies: Vec<HttpResponse>) -> CirculaClient<Script> {
        replies.reverse();
        CirculaClient::new(Script {
            replies: RefCell::new(replies),
            seen: RefCell::default(),
        })
    }
}

impl Transport for Script {
    fn send(&self, request: &HttpRequest) -> Result<HttpResponse, ClientError> {
        self.seen.borrow_mut().push(request.clone());
        Ok(self.replies.borrow_mut().pop().expect("scripted reply"))
    }
}

fn reply(status: u16, headers: &[(&str, &str)], body: &str) -> HttpResponse {
    HttpResponse {
        status,
        headers: headers
            .iter()
            .map(|(k, v)| (k.to_string(), v.to_string()))
            .collect(),
        body: body.as_bytes().to_vec(),
    }
}

#[test]
fn collect_all_follows_cursors_past_an_empty_page_within_its_budget() {
    let page = |body| reply(200, &[], body);
    let client = Script::client(vec![
        page(r#"{"data":[],"next_cursor":"a"}"#),
        page(r#"{"data":[],"next_cursor":null}"#),
        page(r#"{"data":[],"next_cursor":"b"}"#),
        page(r#"{"data":[],"next_cursor":"b"}"#),
        page(r#"{"data":[],"next_cursor":"c"}"#),
    ]);
    let walk = |max| collect_all(|cursor| client.list_listings(cursor, None), max);

    assert!(walk(10).unwrap().is_empty());
    assert!(client.transport().seen.borrow()[1]
        .target
        .ends_with("cursor=a"));
    assert!(matches!(walk(10), Err(ClientError::InvalidResponse(_))));
    assert!(matches!(walk(1), Err(ClientError::InvalidRequest(_))));
}

#[test]
fn retry_resends_the_same_keyed_request_and_skips_non_problem_errors() {
    let busy = reply(
        503,
        &[
            ("Content-Type", "application/problem+json"),
            ("Retry-After", "5"),
        ],
        r#"{"type":"urn:circula:problem:unavailable","title":"Unavailable","status":503,
            "detail":"busy","instance":"/api/v1/x","code":"unavailable","request_id":"r"}"#,
    );
    let client = Script::client(vec![busy, reply(503, &[], "proxy"), reply(503, &[], "x")]);
    let key = IdempotencyKey::new("intent-1").unwrap();
    let mut waits = Vec::new();

    let err = RetryPolicy::default()
        .run_with_sleep(
            |wait| waits.push(wait),
            || client.accept_transaction("tx", &key, None),
        )
        .unwrap_err();

    assert!(matches!(
        err,
        ClientError::UnexpectedStatus { status: 503, .. }
    ));
    assert_eq!(waits, [Duration::from_secs(5)]);
    let seen = client.transport().seen.borrow();
    assert_eq!(seen.len(), 2);
    assert!(seen[0] == seen[1]);
}
