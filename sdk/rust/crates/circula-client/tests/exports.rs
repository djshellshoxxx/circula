use std::cell::RefCell;

use circula_client::{
    CirculaClient, ClientError, ExportFormat, ExportJob, ExportScope, HttpRequest, HttpResponse,
    IdempotencyKey, Transport,
};

const DIGEST: &str = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad";
const METADATA: &str = r#"{"id":"job","scope":"mine","format":"json","status":"complete",
"created_at":"2026-01-01T12:00:00Z","expires_at":"2026-01-02T12:00:00Z","bytes":3,
"sha256":"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
"artefact_url":"https://example.invalid/export"}"#;

struct Mock(RefCell<Option<HttpResponse>>);

impl Transport for Mock {
    fn send(&self, _: &HttpRequest) -> Result<HttpResponse, ClientError> {
        Ok(self.0.borrow_mut().take().expect("one request"))
    }
}

fn response(status: u16, body: &[u8], headers: &[(&str, &str)]) -> HttpResponse {
    HttpResponse {
        status,
        headers: headers
            .iter()
            .map(|(name, value)| (name.to_string(), value.to_string()))
            .collect(),
        body: body.to_vec(),
    }
}

#[test]
fn archive_requests_pass_the_metadata_length_to_the_transport() {
    struct Limited;
    impl Transport for Limited {
        fn send(&self, _: &HttpRequest) -> Result<HttpResponse, ClientError> {
            panic!("expected a bounded archive request")
        }

        fn send_with_success_limit(
            &self,
            request: &HttpRequest,
            max_bytes: usize,
        ) -> Result<HttpResponse, ClientError> {
            assert_eq!(request.target, "/api/v1/exports/job/artefact");
            assert_eq!(max_bytes, 3);
            Ok(response(
                200,
                b"abc",
                &[
                    ("Content-Type", "application/zip"),
                    ("X-Content-SHA256", DIGEST),
                    ("Content-Length", "3"),
                ],
            ))
        }
    }

    let job: ExportJob = serde_json::from_str(METADATA).unwrap();
    let archive = CirculaClient::new(Limited)
        .download_export(&job, 32)
        .unwrap();
    assert_eq!(archive.as_bytes(), b"abc");
}

#[test]
fn rejects_ambiguous_archive_headers_even_on_custom_transport() {
    let job: ExportJob = serde_json::from_str(METADATA).unwrap();
    for extra in [
        ("content-type", "application/zip"),
        ("x-content-sha256", DIGEST),
        ("content-length", "4"),
        ("content-length", "+3"),
    ] {
        let reply = response(
            200,
            b"abc",
            &[
                ("Content-Type", "application/zip"),
                ("X-Content-SHA256", DIGEST),
                extra,
            ],
        );
        let client = CirculaClient::new(Mock(RefCell::new(Some(reply))));
        assert!(matches!(
            client.download_export(&job, 32),
            Err(ClientError::InvalidResponse(_))
        ));
    }
}

#[test]
fn archive_errors_preserve_problems_and_omit_unstructured_body_previews() {
    let job: ExportJob = serde_json::from_str(METADATA).unwrap();
    let problem = response(
        404,
        br#"{"type":"urn:circula:problem:not-found","title":"Not found","status":404,
            "detail":"resource not found","instance":"/api/v1/exports/job/artefact",
            "code":"not-found","request_id":"fixture"}"#,
        &[("Content-Type", "application/problem+json")],
    );
    let client = CirculaClient::new(Mock(RefCell::new(Some(problem))));
    assert!(
        matches!(client.download_export(&job, 3), Err(ClientError::Problem(p)) if p.status == 404)
    );

    let unstructured = response(500, b"private response bytes", &[]);
    let client = CirculaClient::new(Mock(RefCell::new(Some(unstructured))));
    assert!(matches!(
        client.download_export(&job, 3),
        Err(ClientError::UnexpectedStatus { status: 500, body_preview, .. }) if body_preview.is_empty()
    ));
}

#[test]
fn metadata_operations_require_the_go_handler_status_and_safe_job_id() {
    let key = IdempotencyKey::new("export-fixture").unwrap();
    let json = [("Content-Type", "application/json; charset=utf-8")];
    let wrong_status = response(200, METADATA.as_bytes(), &json);
    let client = CirculaClient::new(Mock(RefCell::new(Some(wrong_status))));
    assert!(matches!(
        client.create_export(ExportScope::Mine, ExportFormat::Json, &key),
        Err(ClientError::InvalidResponse(_))
    ));

    let wrong_media_type = response(201, METADATA.as_bytes(), &[("Content-Type", "text/plain")]);
    let client = CirculaClient::new(Mock(RefCell::new(Some(wrong_media_type))));
    assert!(matches!(
        client.create_export(ExportScope::Mine, ExportFormat::Json, &key),
        Err(ClientError::InvalidResponse(_))
    ));

    let bad_id = METADATA.replace("\"job\"", "\"../job\"");
    let wrong_id = response(201, bad_id.as_bytes(), &json);
    let client = CirculaClient::new(Mock(RefCell::new(Some(wrong_id))));
    assert!(matches!(
        client.create_export(ExportScope::Mine, ExportFormat::Json, &key),
        Err(ClientError::InvalidResponse(_))
    ));
}
