use circula_client::{
    AdminAuditFilter, BearerToken, CirculaClient, ClientError, CoverageStatus, HttpMethod,
    HttpRequest, HttpResponse, IdempotencyKey, MemberRole, NetworkId, PageCursor, Transport,
};
use serde_json::{json, Value};

struct Mock(fn(&HttpRequest) -> (u16, Value));

impl Transport for Mock {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        assert_eq!(req.header("X-Network"), Some("network"));
        assert_eq!(req.header("Authorization"), Some("Bearer private-token"));
        assert!(!format!("{req:?}").contains("private"));
        let (status, body) = (self.0)(req);
        Ok(HttpResponse {
            status,
            headers: vec![
                ("X-Request-Id".into(), "request".into()),
                ("ETag".into(), r#""revision""#.into()),
            ],
            body: if body.is_null() {
                vec![]
            } else {
                serde_json::to_vec(&body).unwrap()
            },
        })
    }
}

fn client(handler: fn(&HttpRequest) -> (u16, Value)) -> CirculaClient<Mock> {
    CirculaClient::new(Mock(handler))
        .with_network(NetworkId::new("network").unwrap())
        .with_bearer_token(BearerToken::new("private-token").unwrap())
}

fn body(req: &HttpRequest) -> Value {
    serde_json::from_slice(req.body.as_ref().unwrap()).unwrap()
}

#[test]
fn audit_preserves_filters_and_cursor() {
    let c = client(|req| {
        assert_eq!(req.method, HttpMethod::Get);
        assert_eq!(req.target,"/api/v1/admin/audit-events?action=flag.set&target_id=private%26id&actor_id=a&from=2026-01-01T00%3A00%3A00Z&to=2026-12-01T00%3A00%3A00Z&cursor=x%2By&limit=2");
        (200, json!({"data":[],"next_cursor":null}))
    });
    let filter = AdminAuditFilter {
        action: Some("flag.set"),
        target_id: Some("private&id"),
        actor_id: Some("a"),
        from: Some("2026-01-01T00:00:00Z"),
        to: Some("2026-12-01T00:00:00Z"),
    };
    let page = c
        .list_admin_audit_events(&filter, Some(&PageCursor::new("x+y").unwrap()), Some(2))
        .unwrap();
    assert!(page.data.items.is_empty());
}

#[test]
fn recorded_check_keeps_partial_evidence_distinct_from_findings() {
    let c = client(|req| {
        assert!(req.body.is_none());
        let mut data = json!({"id":"job","status":"complete","ok":true,"findings":[],"ledger_seq":1,"audit_events":2,"created_at":"2026-12-19T00:00:00Z"});
        if req.method == HttpMethod::Post {
            assert_eq!(req.header("Idempotency-Key"), Some("run-1"));
            assert_eq!(req.target, "/api/v1/admin/consistency-checks");
            data["historical_limit_coverage"] = json!({"status":"partial","checked_debits":0,"system_debits":0,"legacy_unverified_debits":1,"unverifiable_debits":0});
            (201, data)
        } else {
            assert_eq!(req.method, HttpMethod::Get);
            assert_eq!(req.target, "/api/v1/admin/consistency-checks/job");
            assert!(req.header("Idempotency-Key").is_none());
            (200, data)
        }
    });
    let result = c
        .run_consistency_check(&IdempotencyKey::new("run-1").unwrap())
        .unwrap()
        .data;
    assert!(result.ok);
    assert_eq!(
        result.historical_limit_coverage.unwrap().status,
        CoverageStatus::Partial
    );
    assert!(c
        .get_consistency_check(&result.id)
        .unwrap()
        .data
        .historical_limit_coverage
        .is_none());
}

#[test]
fn role_and_default_flag_controls() {
    let c = client(|req| {
        match req.target.as_str() {
            "/api/v1/admin/members/m/default-flag" => {
                assert_eq!(req.method, HttpMethod::Put);
                assert_eq!(
                    body(req),
                    json!({"default_flag":false,"reason":"private reason"})
                );
            }
            "/api/v1/admin/members/m/roles/reviewer" => {
                assert_eq!(req.method, HttpMethod::Put);
                assert!(req.body.is_none());
            }
            "/api/v1/admin/members/m/roles/admin" => {
                assert_eq!(req.method, HttpMethod::Delete);
                assert!(req.body.is_none());
            }
            _ => panic!("unexpected member operation"),
        }
        (
            200,
            json!({"id":"m","display_name":"M","status":"active","roles":["reviewer"],"join_method":"invite","default_flag":false,"joined_at":"2026-01-01T00:00:00Z","departed_at":null}),
        )
    });
    c.grant_role("m", MemberRole::Reviewer).unwrap();
    c.revoke_role("m", MemberRole::Admin).unwrap();
    let result = c.set_default_flag("m", false, "private reason").unwrap();
    assert!(!result.data.default_flag);
    assert_eq!(result.etag.unwrap().as_str(), r#""revision""#);
}

#[test]
fn lifecycle_actions_preserve_empty_response_metadata() {
    let c = client(|req| {
        assert_eq!(req.method, HttpMethod::Post);
        let reason = req.target.strip_prefix("/api/v1/admin/network/").unwrap();
        assert_eq!(body(req), json!({"reason":reason}));
        (204, Value::Null)
    });
    assert_eq!(
        c.suspend_network("suspend").unwrap().request_id.as_deref(),
        Some("request")
    );
    c.resume_network("resume").unwrap();
    c.cancel_closure("close/cancel").unwrap();
    for c in [client(|_| (200, json!({}))), client(|_| (204, json!({})))] {
        assert!(matches!(
            c.resume_network("reason"),
            Err(ClientError::InvalidResponse(_))
        ));
    }
}

#[test]
fn closure_schedule_and_verification_only_request_metadata() {
    let c = client(|req| match req.target.as_str() {
        "/api/v1/admin/network/closure" => {
            assert_eq!(req.method, HttpMethod::Get);
            (
                200,
                json!({"blockers":[],"non_zero_balances":1,"members":5,"open_proposals":3,"closure":null}),
            )
        }
        "/api/v1/admin/network/close" => {
            assert_eq!(req.method, HttpMethod::Post);
            let data = body(req);
            if data["reason"] == "default" {
                assert!(data.get("notice_days").is_none());
            } else {
                assert_eq!(data, json!({"reason":"explicit","notice_days":365}));
            }
            (
                200,
                json!({"reason":"scheduled","scheduled_at":"2026-01-01T00:00:00Z","closing_at":"2027-01-01T00:00:00Z","notice_days":365}),
            )
        }
        "/api/v1/admin/network/closure/verify" => {
            assert_eq!(req.method, HttpMethod::Post);
            assert!(req.body.is_none());
            (
                200,
                json!({"checkpoint_version":1,"stored_sha256":"a".repeat(64),"recomputed_sha256":"b".repeat(64),"match":false,"ledger_seq":3,"entries_sum_minor":"-1","balance_total_minor":"0","erased":true}),
            )
        }
        _ => panic!("unexpected closure operation"),
    });
    assert_eq!(c.preview_closure().unwrap().data.non_zero_balances, 1);
    c.schedule_closure("default", None).unwrap();
    assert_eq!(
        c.schedule_closure("explicit", Some(365))
            .unwrap()
            .data
            .notice_days,
        365
    );
    let check = c.verify_closure_export().unwrap().data;
    assert!(check.erased && !check.matches);
    assert_eq!(check.entries_sum_minor.value(), -1);
}

#[test]
fn invalid_requests_never_reach_transport() {
    let c = client(|_| panic!("unexpected transport call"));
    assert!(c.get_consistency_check("..").is_err());
    assert!(c.grant_role("a/b", MemberRole::Admin).is_err());
    assert!(c.set_default_flag("m", true, " ").is_err());
    assert!(c.resume_network(&"a".repeat(501)).is_err());
    for days in [0, 29, 366] {
        assert!(c.schedule_closure("schedule", Some(days)).is_err());
    }
    for action in ["", "cir_private", "a\nb"] {
        let f = AdminAuditFilter {
            action: Some(action),
            ..Default::default()
        };
        assert!(c.list_admin_audit_events(&f, None, None).is_err());
    }
}
