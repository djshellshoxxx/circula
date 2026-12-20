//! Go DTO and route contracts for GOV-016 and GOV-021.
use circula_client::{
    AdminRecoveryStatus, BearerToken, ChallengeDecision, ChallengeOutcome, ChallengeStatus,
    CirculaClient, ClientError, HttpMethod, HttpRequest, HttpResponse, IdempotencyKey, NetworkId,
    OpenChallengeRequest, PageCursor, Transport,
};
use serde_json::{json, Value};

struct Mock(fn(&HttpRequest) -> Value);

impl Transport for Mock {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        assert_eq!(req.header("X-Network"), Some("town"));
        let data = (self.0)(req);
        Ok(HttpResponse {
            status: 200,
            headers: vec![("Content-Type".into(), "application/json".into())],
            body: data.to_string().into_bytes(),
        })
    }
}

fn client(handler: fn(&HttpRequest) -> Value) -> CirculaClient<Mock> {
    CirculaClient::new(Mock(handler)).with_network(NetworkId::new("town").unwrap())
}

#[test]
fn challenge_commands_and_filtered_list_match_go() {
    let api = client(|req| {
        let mut ch = json!({
            "id":"ch1", "member_id":"m1", "kind":"listing_removal",
            "subject_id":"l1", "reason":"please review", "status":"requested",
            "outcome":null, "decided_by":null, "rationale":"",
            "created_at":"2026-12-19T00:00:00Z", "decided_at":null
        });
        if req.method == HttpMethod::Get {
            assert_eq!(
                req.target,
                "/api/v1/challenges?status=requested&cursor=abc&limit=2"
            );
            assert!(req.header("Idempotency-Key").is_none());
            return json!({"data":[ch],"next_cursor":null});
        }
        assert_eq!(req.method, HttpMethod::Post);
        let body: Value = serde_json::from_slice(req.body.as_ref().unwrap()).unwrap();
        match req.target.as_str() {
            "/api/v1/challenges" => {
                assert_eq!(req.header("Idempotency-Key"), Some("open"));
                assert_eq!(
                    body,
                    json!({"kind":"listing_removal","subject_id":"l1","reason":"please review"})
                );
            }
            "/api/v1/challenges/ch1/decision" => {
                assert_eq!(req.header("Idempotency-Key"), Some("decide"));
                assert_eq!(body, json!({"outcome":"upheld","reason":"reviewed"}));
                ch["status"] = json!("decided");
                ch["outcome"] = json!("upheld");
                ch["rationale"] = json!("reviewed");
                ch["decided_by"] = json!("m2");
                ch["decided_at"] = json!("2026-12-20T00:00:00Z");
            }
            _ => panic!("unexpected route"),
        }
        ch
    });
    let request = OpenChallengeRequest::ListingRemoval {
        subject_id: "l1".into(),
        reason: "please review".into(),
    };
    let opened = api
        .open_challenge(&request, &IdempotencyKey::new("open").unwrap())
        .unwrap()
        .data;
    assert_eq!(opened.subject_id.as_deref(), Some("l1"));
    let page = api
        .list_challenges(
            Some(ChallengeStatus::Requested),
            Some(&PageCursor::new("abc").unwrap()),
            Some(2),
        )
        .unwrap()
        .data;
    assert_eq!(page.items[0].id, opened.id);
    let decision = ChallengeDecision {
        outcome: ChallengeOutcome::Upheld,
        reason: "reviewed".into(),
    };
    let key = IdempotencyKey::new("decide").unwrap();
    let result = api
        .decide_challenge(&opened.id, &decision, &key)
        .unwrap()
        .data;
    assert_eq!(result.outcome, Some(ChallengeOutcome::Upheld));
    assert_eq!(result.rationale, "reviewed");
    assert!(api.decide_challenge("../x", &decision, &key).is_err());
    assert_eq!(
        serde_json::to_value(OpenChallengeRequest::CreditLimit {
            reason: "check".into()
        })
        .unwrap(),
        json!({"kind":"credit_limit","reason":"check"})
    );
}

#[test]
fn recovery_writes_require_session_transport_and_read_routes_allow_bearer() {
    let key = IdempotencyKey::new("recover").unwrap();
    let api = client(|req| {
        let mut row = json!({
            "id":"r1","requester_member_id":"m1","status":"requested",
            "requested_at":"2026-12-19T00:00:00Z","expires_at":"2027-01-01T00:00:00Z",
            "first_approved_at":null,"objection_ends_at":null,"closed_at":null,
            "mine":true,"can_object":false
        });
        if req.method == HttpMethod::Get {
            assert!(req.header("Authorization").is_some());
            return match req.target.as_str() {
                "/api/v1/admin-recovery/requests?limit=1" => {
                    json!({"data":[row],"next_cursor":"opaque"})
                }
                "/api/v1/admin-recovery/events?cursor=xyz" => json!({"data":[{
                    "id":"e1","seq":1,"occurred_at":"2026-12-19T00:00:00Z","actor_type":"member",
                    "actor_id":"","action":"admin_recovery.requested","target_type":"request",
                    "target_id":"r1","request_id":"","reason":"","summary_before":null,
                    "summary_after":null,"hash":""
                }],"next_cursor":null}),
                _ => panic!("unexpected read"),
            };
        }
        assert_eq!(req.method, HttpMethod::Post);
        assert!(req.header("Authorization").is_none());
        assert!(req.body.is_none());
        match req.target.as_str() {
            "/api/v1/admin-recovery/requests" => {
                assert_eq!(req.header("Idempotency-Key"), Some("recover"))
            }
            "/api/v1/admin-recovery/requests/r1/objection" => {
                assert_eq!(req.header("Idempotency-Key"), Some("object"));
                row["status"] = json!("objected");
                row["mine"] = json!(false);
                row["closed_at"] = json!("2026-12-20T00:00:00Z");
            }
            _ => panic!("unexpected write"),
        }
        row
    });
    assert!(api.request_admin_recovery(&key).unwrap().data.mine);
    let objection = IdempotencyKey::new("object").unwrap();
    assert_eq!(
        api.object_admin_recovery("r1", &objection)
            .unwrap()
            .data
            .status,
        AdminRecoveryStatus::Objected
    );
    assert!(api.object_admin_recovery("../r1", &objection).is_err());
    let api = api.with_bearer_token(BearerToken::new("test-member").unwrap());
    assert!(matches!(
        api.request_admin_recovery(&key),
        Err(ClientError::InvalidRequest(_))
    ));
    assert!(matches!(
        api.object_admin_recovery("r1", &objection),
        Err(ClientError::InvalidRequest(_))
    ));
    let list = api
        .list_admin_recovery_requests(None, Some(1))
        .unwrap()
        .data;
    assert_eq!(list.next_cursor.unwrap().as_str(), "opaque");
    let events = api
        .list_admin_recovery_events(Some(&PageCursor::new("xyz").unwrap()), None)
        .unwrap()
        .data;
    assert_eq!(events.items[0].action, "admin_recovery.requested");
}
