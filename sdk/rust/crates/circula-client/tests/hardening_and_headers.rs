//! TDD tests for credential zeroization, redacted `Debug`, CPS-017 response
//! headers (`Location`, `Deprecation`, `Sunset`), and E13 listing price filters.

use circula_client::client::filters::ListingFilter;
use circula_client::{
    parse_api_response, parse_empty_response, BearerToken, ChangePasswordRequest, CirculaClient,
    ClientError, CreateTokenRequest, HttpMethod, HttpRequest, HttpResponse, IdempotencyKey,
    InvitationToken, ListingKind, NetworkId, RequestBuilder, StrongEtag, TokenScope, Transport,
    WireFormatError,
};
use serde_json::{json, Value};
use zeroize::ZeroizeOnDrop;

struct Mock<F>(F);
impl<F: Fn(&HttpRequest) -> HttpResponse> Transport for Mock<F> {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        Ok((self.0)(req))
    }
}

#[test]
fn http_request_and_builder_implement_zeroize_on_drop_and_redact_debug() {
    fn assert_zeroize_on_drop<T: ZeroizeOnDrop>() {}
    assert_zeroize_on_drop::<HttpRequest>();
    assert_zeroize_on_drop::<RequestBuilder>();
    assert_zeroize_on_drop::<BearerToken>();
    assert_zeroize_on_drop::<InvitationToken>();

    let bearer = BearerToken::new("cir_super_secret_token_999").unwrap();
    let invite = InvitationToken::new("inv_super_secret_invite_888".into()).unwrap();

    let builder = RequestBuilder::api_v1(
        HttpMethod::Post,
        &format!("/invitations/{}/accept", invite.expose_secret()),
    )
    .unwrap()
    .bearer_token(&bearer)
    .header("Cookie", "circula_sid=cookie_secret_777")
    .unwrap()
    .header("X-CSRF-Token", "csrf_secret_666")
    .unwrap();

    let builder_dbg = format!("{builder:?}");
    for secret in [
        "cir_super_secret_token_999",
        "inv_super_secret_invite_888",
        "cookie_secret_777",
        "csrf_secret_666",
        "Authorization",
        "Cookie",
    ] {
        assert!(
            !builder_dbg.contains(secret),
            "RequestBuilder Debug leaked {secret}: {builder_dbg}"
        );
    }

    let req = builder.build().unwrap();
    let req_dbg = format!("{req:?}");
    for secret in [
        "cir_super_secret_token_999",
        "inv_super_secret_invite_888",
        "cookie_secret_777",
        "csrf_secret_666",
        "Authorization",
        "Cookie",
    ] {
        assert!(
            !req_dbg.contains(secret),
            "HttpRequest Debug leaked {secret}: {req_dbg}"
        );
    }

    let client = CirculaClient::new(Mock(|_: &HttpRequest| HttpResponse {
        status: 204,
        headers: vec![],
        body: vec![],
    }))
    .with_bearer_token(bearer)
    .with_network(NetworkId::new("net-alpha").unwrap());
    let client_dbg = format!("{client:?}");
    assert!(!client_dbg.contains("cir_super_secret_token_999"));
    assert!(!client_dbg.contains("Authorization"));

    let invite_dbg = format!("{invite:?}");
    assert!(!invite_dbg.contains("inv_super_secret_invite_888"));

    let pw = ChangePasswordRequest::new("old_pw_canary_111".into(), "new_pw_canary_222".into());
    let pw_dbg = format!("{pw:?}");
    assert!(!pw_dbg.contains("old_pw_canary_111"));
    assert!(!pw_dbg.contains("new_pw_canary_222"));
}

#[test]
fn create_invitation_redacts_debug_and_errors_and_preserves_headers() {
    let secret_inv = "inv_onetime_canary_4242";
    let ok_client = CirculaClient::new(Mock(move |req: &HttpRequest| {
        assert_eq!(req.method, HttpMethod::Post);
        assert_eq!(req.target, "/api/v1/admin/invitations");
        HttpResponse {
            status: 201,
            headers: vec![
                ("Location".into(), "/api/v1/admin/invitations/inv-1".into()),
                ("Deprecation".into(), "@1798761600".into()),
                ("Sunset".into(), "Wed, 01 Jul 2027 00:00:00 GMT".into()),
                ("X-Request-Id".into(), "req-inv-1".into()),
            ],
            body: serde_json::to_vec(&json!({
                "id": "inv-1",
                "token": secret_inv,
                "expires_at": "2026-07-08T00:00:00Z",
                "created_at": "2026-07-01T00:00:00Z",
            }))
            .unwrap(),
        }
    }))
    .with_network(NetworkId::new("acme").unwrap());

    let created = ok_client
        .create_invitation(3600, &IdempotencyKey::new("inv-key-1").unwrap())
        .unwrap();
    assert_eq!(created.data.id, "inv-1");
    assert_eq!(created.data.token.expose_secret(), secret_inv);
    assert_eq!(
        created.location.as_deref(),
        Some("/api/v1/admin/invitations/inv-1")
    );
    assert_eq!(created.deprecation.as_deref(), Some("@1798761600"));
    assert_eq!(
        created.sunset.as_deref(),
        Some("Wed, 01 Jul 2027 00:00:00 GMT")
    );
    let created_dbg = format!("{:?}", created.data);
    assert!(
        !created_dbg.contains(secret_inv),
        "InvitationCreated Debug leaked token: {created_dbg}"
    );

    // Malformed 201 JSON containing secret token must never leak token in error.
    let malformed = CirculaClient::new(Mock(move |_: &HttpRequest| HttpResponse {
        status: 201,
        headers: vec![],
        body: format!(r#"{{"token":"{secret_inv}","broken":true}}"#).into_bytes(),
    }));
    let err = malformed
        .create_invitation(3600, &IdempotencyKey::new("inv-key-2").unwrap())
        .unwrap_err();
    assert!(!format!("{err:?}").contains(secret_inv));
    assert!(!format!("{err}").contains(secret_inv));

    // Non-problem 500 error body containing secret token must be scrubbed.
    let err_500 = CirculaClient::new(Mock(move |_: &HttpRequest| HttpResponse {
        status: 500,
        headers: vec![("Content-Type".into(), "text/plain".into())],
        body: format!("leaked {secret_inv} on server").into_bytes(),
    }));
    let err = err_500
        .create_invitation(3600, &IdempotencyKey::new("inv-key-3").unwrap())
        .unwrap_err();
    assert!(!format!("{err:?}").contains(secret_inv));
    assert!(!format!("{err}").contains(secret_inv));
}

#[test]
fn token_created_redacts_debug_and_captures_location_deprecation_sunset() {
    let secret_tok = "cir_issued_canary_7878";
    let c = CirculaClient::new(Mock(move |_: &HttpRequest| HttpResponse {
        status: 201,
        headers: vec![
            ("location".into(), "/api/v1/tokens/tok-1".into()),
            ("DEPRECATION".into(), "true".into()),
            ("SuNsEt".into(), "Fri, 31 Dec 2027 23:59:59 GMT".into()),
            ("X-Request-Id".into(), "req-tok-1".into()),
        ],
        body: serde_json::to_vec(&json!({
            "id": "tok-1",
            "name": "ci",
            "scopes": ["read"],
            "network_id": null,
            "created_at": "2026-07-01T00:00:00Z",
            "expires_at": null,
            "last_used_at": null,
            "revoked_at": null,
            "token": secret_tok,
        }))
        .unwrap(),
    }));

    let res = c
        .create_token(&CreateTokenRequest {
            name: "ci".into(),
            scopes: vec![TokenScope::Read],
            network_id: None,
            expires_at: None,
        })
        .unwrap();
    assert_eq!(res.location.as_deref(), Some("/api/v1/tokens/tok-1"));
    assert_eq!(res.deprecation.as_deref(), Some("true"));
    assert_eq!(res.sunset.as_deref(), Some("Fri, 31 Dec 2027 23:59:59 GMT"));
    let dbg = format!("{:?}", res.data);
    assert!(!dbg.contains(secret_tok), "TokenCreated Debug leaked token");
}

#[test]
fn parse_api_and_empty_responses_extract_location_deprecation_sunset_case_insensitively() {
    let resp = HttpResponse {
        status: 201,
        headers: vec![
            ("LoCaTiOn".into(), " /api/v1/transactions/tx-9 ".into()),
            ("deprecation".into(), "@1735689600".into()),
            ("SUNSET".into(), "Wed, 01 Jan 2027 00:00:00 GMT".into()),
            ("ETag".into(), r#""e1""#.into()),
            ("X-Request-Id".into(), "req-1".into()),
        ],
        body: br#"{"ok":true}"#.to_vec(),
    };
    let parsed = parse_api_response::<Value>(resp).unwrap();
    assert_eq!(
        parsed.location.as_deref(),
        Some("/api/v1/transactions/tx-9")
    );
    assert_eq!(parsed.deprecation.as_deref(), Some("@1735689600"));
    assert_eq!(
        parsed.sunset.as_deref(),
        Some("Wed, 01 Jan 2027 00:00:00 GMT")
    );

    // Blank/whitespace-only header values normalize to None.
    let blank = HttpResponse {
        status: 204,
        headers: vec![
            ("Location".into(), "   ".into()),
            ("Deprecation".into(), "".into()),
            ("Sunset".into(), "\t".into()),
        ],
        body: vec![],
    };
    let empty_blank = parse_empty_response(blank).unwrap();
    assert_eq!(empty_blank.location, None);
    assert_eq!(empty_blank.deprecation, None);
    assert_eq!(empty_blank.sunset, None);

    // Non-empty headers on 204 responses are captured.
    let empty_with_headers = HttpResponse {
        status: 204,
        headers: vec![
            ("Location".into(), "/api/v1/archived/1".into()),
            ("Deprecation".into(), "@1798761600".into()),
            ("Sunset".into(), "Sat, 01 Jan 2028 00:00:00 GMT".into()),
        ],
        body: vec![],
    };
    let empty_ok = parse_empty_response(empty_with_headers).unwrap();
    assert_eq!(empty_ok.location.as_deref(), Some("/api/v1/archived/1"));
    assert_eq!(empty_ok.deprecation.as_deref(), Some("@1798761600"));
    assert_eq!(
        empty_ok.sunset.as_deref(),
        Some("Sat, 01 Jan 2028 00:00:00 GMT")
    );

    // 304 conditional listing response also preserves deprecation/sunset/location.
    let tag = StrongEtag::new(r#""v2""#).unwrap();
    let cond = CirculaClient::new(Mock(|_: &HttpRequest| HttpResponse {
        status: 304,
        headers: vec![
            ("ETag".into(), r#""v2""#.into()),
            ("Deprecation".into(), "true".into()),
            ("Sunset".into(), "Sun, 01 Feb 2028 00:00:00 GMT".into()),
        ],
        body: vec![],
    }));
    let not_modified = cond.get_listing_if_changed("lst-1", &tag).unwrap();
    assert!(not_modified.data.is_none());
    assert_eq!(not_modified.deprecation.as_deref(), Some("true"));
    assert_eq!(
        not_modified.sunset.as_deref(),
        Some("Sun, 01 Feb 2028 00:00:00 GMT")
    );
}

#[test]
fn listing_filter_price_bounds_encode_canonically_and_reject_invalid_bounds() {
    use circula_client::PageCursor;

    let client = CirculaClient::new(Mock(|req: &HttpRequest| {
        match req.target.as_str() {
            "/api/v1/listings?kind=offer&min_price_minor=0&max_price_minor=2500"
            | "/api/v1/listings?min_price_minor=100"
            | "/api/v1/listings?max_price_minor=5000"
            | "/api/v1/listings?kind=request&min_price_minor=250&max_price_minor=9900&cursor=cur-page-2&limit=25" => {}
            other => panic!("unexpected listing filter target: {other}"),
        }
        HttpResponse {
            status: 200,
            headers: vec![],
            body: br#"{"data":[],"next_cursor":null}"#.to_vec(),
        }
    }))
    .with_network(NetworkId::new("acme").unwrap());

    client
        .list_listings_filtered(
            ListingFilter {
                kind: Some(ListingKind::Offer),
                min_price_minor: Some(0),
                max_price_minor: Some(2500),
                ..Default::default()
            },
            None,
            None,
        )
        .unwrap();
    client
        .list_listings_filtered(
            ListingFilter {
                min_price_minor: Some(100),
                ..Default::default()
            },
            None,
            None,
        )
        .unwrap();
    client
        .list_listings_filtered(
            ListingFilter {
                max_price_minor: Some(5000),
                ..Default::default()
            },
            None,
            None,
        )
        .unwrap();
    let cursor = PageCursor::new("cur-page-2").unwrap();
    client
        .list_listings_filtered(
            ListingFilter {
                kind: Some(ListingKind::Request),
                min_price_minor: Some(250),
                max_price_minor: Some(9900),
                ..Default::default()
            },
            Some(&cursor),
            Some(25),
        )
        .unwrap();

    // Negative and inverted bounds fail locally without sending.
    let never_send = CirculaClient::new(Mock(|_: &HttpRequest| -> HttpResponse {
        panic!("invalid price filter must not hit transport")
    }));
    assert!(matches!(
        never_send.list_listings_filtered(
            ListingFilter {
                min_price_minor: Some(-1),
                ..Default::default()
            },
            None,
            None
        ),
        Err(ClientError::WireFormat(WireFormatError::NegativeAmount))
    ));
    assert!(matches!(
        never_send.list_listings_filtered(
            ListingFilter {
                max_price_minor: Some(-5),
                ..Default::default()
            },
            None,
            None
        ),
        Err(ClientError::WireFormat(WireFormatError::NegativeAmount))
    ));
    assert!(matches!(
        never_send.list_listings_filtered(
            ListingFilter {
                min_price_minor: Some(500),
                max_price_minor: Some(100),
                ..Default::default()
            },
            None,
            None
        ),
        Err(ClientError::InvalidRequest(_))
    ));
}
