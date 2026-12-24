//! Hostile and odd server inputs (CPS-017).

use circula_client::{ClientError, Http1Transport};

#[test]
fn base_path_must_be_visible_ascii() {
    assert!(matches!(
        Http1Transport::new("http://127.0.0.1:8080/caf\u{e9}"),
        Err(ClientError::WireFormat(_))
    ));
    assert!(Http1Transport::new("http://127.0.0.1:8080/caf%C3%A9").is_ok());
}
