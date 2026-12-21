//! Person-scoped SDK contract tests. All values here are synthetic.
use circula_client::*;
use serde_json::{json, Value};
use zeroize::{Zeroize, ZeroizeOnDrop};

struct Mock(fn(&HttpRequest) -> HttpResponse);
impl Transport for Mock {
    fn send(&self, r: &HttpRequest) -> Result<HttpResponse, ClientError> {
        Ok((self.0)(r))
    }
}

fn response(status: u16, body: Value) -> HttpResponse {
    HttpResponse {
        status,
        headers: vec![("X-Request-ID".into(), "req".into())],
        body: if body.is_null() {
            vec![]
        } else {
            serde_json::to_vec(&body).unwrap()
        },
    }
}

fn body(req: &HttpRequest) -> Value {
    serde_json::from_slice(req.body.as_deref().unwrap()).unwrap()
}

fn client(handler: fn(&HttpRequest) -> HttpResponse) -> CirculaClient<Mock> {
    CirculaClient::new(Mock(handler)).with_network(NetworkId::new("local").unwrap())
}

fn requested_token() -> CreateTokenRequest {
    CreateTokenRequest {
        name: "reader".into(),
        scopes: vec![TokenScope::Read],
        network_id: Some("n".into()),
        expires_at: None,
    }
}

#[test]
fn person_reads_and_departure_use_distinct_network_scopes() {
    let c = client(|r| {
        assert!(r.header("Authorization").is_some());
        if r.target == "/api/v1/me/membership/departure" {
            assert_eq!(r.header("X-Network"), Some("local"));
            assert_eq!(r.header("Idempotency-Key"), Some("leave"));
            assert_eq!(body(r), json!({"reason":"moving"}));
            return response(
                200,
                json!({"member_id":"m","status":"departed","settlement":"retained"}),
            );
        }
        assert!(r.header("X-Network").is_none());
        match (r.method, r.target.as_str()) {
            (HttpMethod::Patch, "/api/v1/me") => {
                assert_eq!(
                    r.header("Content-Type"),
                    Some("application/merge-patch+json; charset=utf-8")
                );
                assert_eq!(body(r), json!({"time_zone":""}));
                response(200, json!({"person_id":"p","time_zone":null}))
            }
            (HttpMethod::Get, "/api/v1/tokens") => {
                response(200, json!({"data":[],"next_cursor":null}))
            }
            (HttpMethod::Delete, "/api/v1/tokens/id") => response(204, Value::Null),
            _ => panic!("unexpected route"),
        }
    })
    .with_bearer_token(BearerToken::new("example").unwrap());
    assert!(c.set_time_zone("").unwrap().data.time_zone.is_none());
    assert!(c.list_tokens().unwrap().data.items.is_empty());
    assert!(c.revoke_token("../bad").is_err());
    assert_eq!(
        c.revoke_token("id").unwrap().request_id.as_deref(),
        Some("req")
    );
    let d = c
        .depart_member("moving", &IdempotencyKey::new("leave").unwrap())
        .unwrap();
    assert_eq!(d.data.settlement, DepartureSettlement::Retained);
}

#[test]
fn session_only_methods_reject_bearer_locally() {
    let c =
        client(|_| panic!("must not send")).with_bearer_token(BearerToken::new("example").unwrap());
    assert!(c
        .change_password(ChangePasswordRequest::new("old".into(), "new".into()))
        .is_err());
    assert!(c.create_token(&requested_token()).is_err());
    assert!(c.list_sessions(None, None).is_err());
    assert!(c.revoke_other_sessions().is_err());
    assert!(c
        .revoke_session(&SessionSelector::try_from("a".repeat(64)).unwrap())
        .is_err());
}

#[test]
fn password_defaults_to_revocation_and_respects_explicit_opt_out() {
    fn scrubbed<T: Zeroize + ZeroizeOnDrop>() {}
    scrubbed::<ChangePasswordRequest>();
    let c = client(|r| {
        assert_eq!(r.target, "/api/v1/me/password");
        assert_eq!(r.method, HttpMethod::Post);
        assert!(r.header("Authorization").is_none());
        assert!(r.header("X-Network").is_none());
        assert!(!format!("{r:?}").contains("private"));
        let data = body(r);
        assert_eq!(data["current_password"], "private");
        assert_eq!(data["revoke_tokens"], data["new_password"] == "default");
        response(204, Value::Null)
    });
    c.change_password(ChangePasswordRequest::new(
        "private".into(),
        "default".into(),
    ))
    .unwrap();
    c.change_password(
        ChangePasswordRequest::new("private".into(), "keep".into()).keep_api_tokens(),
    )
    .unwrap();
    assert!(c
        .change_password(ChangePasswordRequest::new(
            "private".into(),
            "x".repeat(MAX_REQUEST_BODY_BYTES)
        ))
        .is_err());
}

#[test]
fn session_selectors_and_empty_success_are_strict() {
    for bad in [
        "a".repeat(63),
        "A".repeat(64),
        "x".repeat(64),
        "../session".into(),
    ] {
        assert!(SessionSelector::try_from(bad).is_err());
    }
    let c = client(|r| {
        assert!(r.header("X-Network").is_none());
        let selector = "b".repeat(64);
        match r.method {
            HttpMethod::Get => {
                assert_eq!(r.target, "/api/v1/me/sessions?limit=2");
                response(
                    200,
                    json!({"data":[{"id":selector,"created_at":"t","last_seen_at":"t","expires_at":"t","current":true}],"next_cursor":null}),
                )
            }
            HttpMethod::Delete => {
                assert_eq!(r.target, format!("/api/v1/me/sessions/{selector}"));
                response(204, Value::Null)
            }
            HttpMethod::Post => {
                assert_eq!(r.target, "/api/v1/me/sessions/revoke-others");
                response(204, json!({"unexpected":true}))
            }
            _ => panic!("unexpected method"),
        }
    });
    let sessions = c.list_sessions(None, Some(2)).unwrap();
    c.revoke_session(&sessions.data.items[0].id).unwrap();
    assert!(matches!(
        c.revoke_other_sessions(),
        Err(ClientError::InvalidResponse(_))
    ));
}

#[test]
fn issued_token_has_no_implicit_scope_or_replay_and_invalid_reply_is_redacted() {
    let c = client(|r| {
        assert_eq!(r.method, HttpMethod::Post);
        assert_eq!(r.target, "/api/v1/tokens");
        assert!(r.header("X-Network").is_none());
        assert!(r.header("Idempotency-Key").is_none());
        assert_eq!(
            body(r),
            json!({"name":"reader","scopes":["read"],"network_id":"n"})
        );
        response(
            201,
            json!({"id":"id","name":"reader","scopes":["read"],"network_id":"n","created_at":"t","expires_at":null,"last_used_at":null,"revoked_at":null,"token":"cir_private"}),
        )
    });
    let issued = c.create_token(&requested_token()).unwrap().data;
    assert_eq!(issued.metadata.id, "id");
    assert_eq!(issued.token.expose_secret(), "cir_private");
    assert!(!format!("{:?}", issued.token).contains("private"));
    let bad = client(|_| response(201, json!({"token":"cir_private","scopes":["private"]})));
    let err = bad.create_token(&requested_token()).err().unwrap();
    assert!(!format!("{err:?}").contains("private"));
    let mut input = requested_token();
    input.scopes.clear();
    assert!(c.create_token(&input).is_err());
}

#[test]
fn token_network_and_grants_must_match_explicit_request() {
    let mut input = requested_token();
    for invalid in ["", " "] {
        input.network_id = Some(invalid.into());
        assert!(client(|_| panic!("sent blank restriction"))
            .create_token(&input)
            .is_err());
    }
    let broad = client(|_| {
        response(
            201,
            json!({"id":"id","name":"reader","scopes":["read"],"network_id":null,"created_at":"t","token":"cir_private"}),
        )
    });
    let extra = client(|_| {
        response(
            201,
            json!({"id":"id","name":"reader","scopes":["read","write"],"network_id":"n","created_at":"t","token":"cir_private"}),
        )
    });
    for c in [broad, extra] {
        assert!(matches!(
            c.create_token(&requested_token()),
            Err(ClientError::InvalidResponse(_))
        ));
    }
}
