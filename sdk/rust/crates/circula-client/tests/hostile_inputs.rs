//! Hostile and odd server inputs (CPS-017).

use circula_client::{parse_api_response, ClientError, Http1Transport, HttpResponse, ListingKind};

fn problem(status: u16, body: &str) -> HttpResponse {
    HttpResponse {
        status,
        headers: vec![
            (
                "Content-Type".to_owned(),
                "application/problem+json".to_owned(),
            ),
            ("X-Request-Id".to_owned(), "req-hostile".to_owned()),
        ],
        body: body.as_bytes().to_vec(),
    }
}

#[test]
fn undecodable_problem_body_keeps_the_http_status() {
    for (status, body) in [
        (
            502,
            r#"{"type":"about:blank","title":"Bad Gateway","status":502}"#,
        ),
        (503, r#"{"type":"urn:circula:problem:unav"#),
        (401, "{}"),
        (429, "private-body"),
        (403, ""),
    ] {
        let err = parse_api_response::<()>(problem(status, body)).unwrap_err();
        let ClientError::UnexpectedStatus {
            status: got,
            body_preview,
            request_id,
        } = err
        else {
            panic!("{status}: {err}");
        };
        assert_eq!(got, status);
        assert_eq!(request_id.as_deref(), Some("req-hostile"));
        assert!(body_preview.is_empty());
    }
}

#[test]
fn unknown_error_code_falls_back_to_http_status_for_retry() {
    for (status, retryable) in [(429, true), (503, true), (409, false), (500, false)] {
        let body = format!(
            r#"{{"type":"urn:circula:problem:future","title":"t","status":{status},"detail":"d","instance":"/i","code":"future","request_id":"r"}}"#
        );
        let err = parse_api_response::<()>(problem(status, &body)).unwrap_err();
        assert_eq!(err.is_retryable(), retryable, "{status}");
        assert_eq!(err.problem().unwrap().is_retryable(), retryable, "{status}");
    }
}

#[test]
fn server_text_cannot_inject_control_characters_into_diagnostics() {
    let hostile = r#"x\r\nFORGED\u001b[2J"#;
    let problem_body = format!(
        r#"{{"type":"urn:circula:problem:{hostile}","title":"{hostile}","status":400,"detail":"{hostile}","instance":"/i","code":"{hostile}","request_id":"{hostile}"}}"#
    );
    let decode = HttpResponse {
        status: 200,
        headers: Vec::new(),
        body: format!(r#""{hostile}""#).into_bytes(),
    };
    for err in [
        parse_api_response::<ListingKind>(problem(400, &problem_body)).unwrap_err(),
        parse_api_response::<ListingKind>(decode).unwrap_err(),
    ] {
        for text in [err.to_string(), format!("{err:?}")] {
            assert!(text.contains("FORGED"), "{text:?}");
            assert!(!text.chars().any(char::is_control), "{text:?}");
        }
    }
}

#[test]
fn base_path_must_be_visible_ascii() {
    assert!(matches!(
        Http1Transport::new("http://127.0.0.1:8080/caf\u{e9}"),
        Err(ClientError::WireFormat(_))
    ));
    assert!(Http1Transport::new("http://127.0.0.1:8080/caf%C3%A9").is_ok());
}
