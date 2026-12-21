use circula_client::*;
use serde_json::{json, Value};
use std::{cell::RefCell, collections::VecDeque};

struct Expected {
    method: HttpMethod,
    path: &'static str,
    body: Option<Value>,
    key: Option<&'static str>,
    status: u16,
    response: Value,
}

struct Mock(RefCell<VecDeque<Expected>>);

impl Transport for Mock {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        let e = self
            .0
            .borrow_mut()
            .pop_front()
            .expect("unexpected transport call");
        assert_eq!(req.method, e.method);
        assert_eq!(req.target, format!("/api/v1{}", e.path));
        assert_eq!(req.header("X-Network"), Some("local-circle"));
        assert_eq!(req.header("Idempotency-Key"), e.key);
        assert_eq!(
            req.body
                .as_ref()
                .map(|b| serde_json::from_slice::<Value>(b).unwrap()),
            e.body
        );
        Ok(HttpResponse {
            status: e.status,
            headers: vec![("X-Request-Id".into(), "fixture".into())],
            body: if e.status == 204 {
                vec![]
            } else {
                serde_json::to_vec(&e.response).unwrap()
            },
        })
    }
}

fn client(calls: Vec<Expected>) -> CirculaClient<Mock> {
    CirculaClient::new(Mock(RefCell::new(calls.into())))
        .with_network(NetworkId::new("local-circle").unwrap())
}

fn get(path: &'static str, response: Value) -> Expected {
    Expected {
        method: HttpMethod::Get,
        path,
        body: None,
        key: None,
        status: 200,
        response,
    }
}
fn post(
    path: &'static str,
    body: Value,
    key: Option<&'static str>,
    status: u16,
    response: Value,
) -> Expected {
    Expected {
        method: HttpMethod::Post,
        path,
        body: Some(body),
        key,
        status,
        response,
    }
}
fn page(row: Value) -> Value {
    json!({"data":[row],"next_cursor":null})
}

#[test]
fn report_and_signal_queues() {
    let report = json!({"id":"r","created_at":"2026-01-01T00:00:00Z","status":"open","target_type":"listing","target_id":"l","description":"example","category":"spam","reporter_member_id":"m","handling_note":""});
    let signal = json!({"id":"s","kind":"velocity","status":"open","member_id":"m","member_display_name":"Example","observed_count":9,"threshold":8,"window_minutes":10,"period_start":"2026-01-01T00:00:00Z","period_end":"2026-01-01T00:10:00Z","raised_at":"2026-01-01T00:05:00Z"});
    let mut handled = report.clone();
    handled["status"] = json!("handled");
    let mut resolved = signal.clone();
    resolved["status"] = json!("resolved");
    resolved["outcome"] = json!("no-action");
    let c = client(vec![
        post(
            "/reports",
            json!({"target_type":"listing","target_id":"l","category":"spam","description":"example","dispute_id":"d"}),
            Some("file"),
            201,
            report.clone(),
        ),
        get("/admin/reports?status=open&limit=10", page(report)),
        post(
            "/admin/reports/r/handle",
            json!({"note":"reviewed"}),
            Some("handle"),
            200,
            handled,
        ),
        get(
            "/activity-signals?kind=velocity&status=open&cursor=abc",
            page(signal),
        ),
        post(
            "/activity-signals/s/resolve",
            json!({"outcome":"no-action","reason":"reviewed"}),
            Some("resolve"),
            200,
            resolved,
        ),
    ]);
    let req = FileReportRequest {
        target_type: ReportTarget::Listing,
        target_id: "l".into(),
        category: ReportCategory::Spam,
        description: "example".into(),
        dispute_id: Some("d".into()),
    };
    assert_eq!(
        c.file_report(&req, &IdempotencyKey::new("file").unwrap())
            .unwrap()
            .data
            .id,
        "r"
    );
    assert_eq!(
        c.list_admin_reports(Some(ReportStatus::Open), None, Some(10))
            .unwrap()
            .data
            .items[0]
            .reporter_member_id,
        "m"
    );
    assert_eq!(
        c.handle_report("r", "reviewed", &IdempotencyKey::new("handle").unwrap())
            .unwrap()
            .data
            .receipt
            .status,
        ReportStatus::Handled
    );
    assert_eq!(
        c.list_activity_signals(
            Some(SignalKind::Velocity),
            Some(SignalStatus::Open),
            Some(&PageCursor::new("abc").unwrap()),
            None
        )
        .unwrap()
        .data
        .items[0]
            .observed_count,
        9
    );
    assert_eq!(
        c.resolve_activity_signal(
            "s",
            SignalOutcome::NoAction,
            "reviewed",
            &IdempotencyKey::new("resolve").unwrap()
        )
        .unwrap()
        .data
        .outcome,
        Some(SignalOutcome::NoAction)
    );
}

#[test]
fn inbox_requires_explicit_bulk_acknowledgement() {
    let c = client(vec![
        get(
            "/notifications?unread=true&limit=1",
            page(
                json!({"id":"n","kind":"trade","title":"test","body":"private","link":"/trades/t","read":false,"created_at":"2026-01-01T00:00:00Z","read_at":null}),
            ),
        ),
        get("/notifications/unread-count", json!({"unread":3})),
        post(
            "/notifications/read",
            json!({"ids":["n"]}),
            None,
            200,
            json!({"marked":1}),
        ),
        post(
            "/notifications/read",
            json!({"all":true}),
            None,
            200,
            json!({"marked":2}),
        ),
    ]);
    assert!(c.mark_notifications_read(&[]).is_err());
    assert!(c.mark_notifications_read(&["n"; 201]).is_err());
    assert!(
        !c.list_notifications(true, None, Some(1))
            .unwrap()
            .data
            .items[0]
            .read
    );
    assert_eq!(c.unread_count().unwrap().data.unread, 3);
    assert_eq!(c.mark_notifications_read(&["n"]).unwrap().data.marked, 1);
    assert_eq!(c.mark_all_notifications_read().unwrap().data.marked, 2);
}

#[test]
fn announcements_and_retraction() {
    let item = json!({"id":"a","title":"update","body":"example","published_at":"2026-01-01T00:00:00Z","effective_at":"2026-01-01T00:00:00Z","supersedes_id":"old"});
    let c = client(vec![
        post(
            "/admin/announcements",
            json!({"title":"update","body":"example","supersedes_id":"old"}),
            Some("publish"),
            201,
            item.clone(),
        ),
        get("/network/announcements", page(item.clone())),
        get("/admin/announcements", page(item)),
        Expected {
            method: HttpMethod::Delete,
            path: "/admin/announcements/a",
            body: None,
            key: None,
            status: 204,
            response: Value::Null,
        },
    ]);
    let req = CreateAnnouncementRequest {
        title: "update".into(),
        body: "example".into(),
        effective_at: None,
        supersedes_id: Some("old".into()),
    };
    assert_eq!(
        c.create_announcement(&req, &IdempotencyKey::new("publish").unwrap())
            .unwrap()
            .data
            .id,
        "a"
    );
    assert_eq!(
        c.list_announcements(None, None).unwrap().data.items[0].title,
        "update"
    );
    assert_eq!(
        c.list_admin_announcements(None, None).unwrap().data.items[0]
            .supersedes_id
            .as_deref(),
        Some("old")
    );
    assert!(c.delete_announcement("../a").is_err());
    assert_eq!(
        c.delete_announcement("a").unwrap().request_id.as_deref(),
        Some("fixture")
    );
}

#[test]
fn invalid_scope_or_note_stays_local() {
    let c = client(vec![]);
    let key = IdempotencyKey::new("case").unwrap();
    assert!(c
        .resolve_activity_signal("s", SignalOutcome::ActionTaken, " ", &key)
        .is_err());
    assert!(c.handle_report("r", &"x".repeat(501), &key).is_err());
    let req = FileReportRequest {
        target_type: ReportTarget::Transaction,
        target_id: "t".into(),
        category: ReportCategory::Other,
        description: String::new(),
        dispute_id: Some("d".into()),
    };
    assert!(c.file_report(&req, &key).is_err());
}
