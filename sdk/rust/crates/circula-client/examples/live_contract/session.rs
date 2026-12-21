//! Caller-supplied TLS transport for the synthetic session fixture only.
//! Use the test server's public certificate, never disable verification.
//! Secrets and bodies travel over stdin, never command arguments or files.
use circula_client::{
    AdminRecoveryStatus, ChangePasswordRequest, CirculaClient, ClientError, CreateTokenRequest,
    HttpRequest, HttpResponse, IdempotencyKey, NetworkId, TokenScope, Transport,
};
use std::io::{self, Write};
use std::net::SocketAddr;
use std::process::{Command, Stdio};
use zeroize::Zeroizing;

struct Session {
    endpoint: String,
    certificate: String,
    cookie: Zeroizing<String>,
    csrf: Zeroizing<String>,
}

impl Transport for Session {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        self.exchange(req)
            .map_err(|_| ClientError::Transport("loopback TLS exchange failed".into()))
    }
}

impl Session {
    fn exchange(&self, req: &HttpRequest) -> Result<HttpResponse, Box<dyn std::error::Error>> {
        let mut child = Command::new("curl")
            .args([
                "--disable",
                "--silent",
                "--noproxy",
                "*",
                "--proto",
                "=https",
                "--globoff",
                "--max-time",
                "10",
                "--max-filesize",
                "1048576",
                "--cacert",
                &self.certificate,
                "--request",
                req.method.as_str(),
                "--write-out",
                "\n%{response_code}\n%{content_type}",
                "--config",
                "-",
            ])
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()?;
        {
            let mut input = child.stdin.take().ok_or("missing curl pipe")?;
            // JSON string quoting escapes quotes, backslashes and line breaks in the fixture.
            let mut option = |name: &str, value: &str| -> io::Result<()> {
                write!(input, "{name} = ")?;
                serde_json::to_writer(&mut input, value)?;
                writeln!(input)
            };
            option("url", &format!("{}{}", self.endpoint, req.target))?;
            option(
                "header",
                &Zeroizing::new(format!("Cookie: {}", self.cookie.as_str())),
            )?;
            if req.method.is_mutating() {
                option(
                    "header",
                    &Zeroizing::new(format!("X-CSRF-Token: {}", self.csrf.as_str())),
                )?;
            }
            for (name, value) in &req.headers {
                option("header", &format!("{name}: {value}"))?;
            }
            if let Some(body) = &req.body {
                option("data-raw", std::str::from_utf8(body)?)?;
            }
        }
        let output = child.wait_with_output()?;
        let bytes = Zeroizing::new(output.stdout);
        if !output.status.success() {
            return Err("TLS transfer failed".into());
        }
        let mut parts = std::str::from_utf8(&bytes)?.rsplitn(3, '\n');
        let media = parts.next().ok_or("missing media")?;
        let status = parts.next().ok_or("missing status")?.parse()?;
        let body = parts.next().ok_or("missing body")?.as_bytes().to_vec();
        Ok(HttpResponse {
            status,
            headers: vec![("Content-Type".into(), media.into())],
            body,
        })
    }
}

pub(super) fn exercise(
    mut lines: impl Iterator<Item = io::Result<String>>,
) -> Result<(), Box<dyn std::error::Error>> {
    let mut read = || {
        lines
            .next()
            .ok_or_else(|| io::Error::from(io::ErrorKind::UnexpectedEof))?
    };
    let endpoint = read()?;
    let address: SocketAddr = endpoint
        .strip_prefix("https://")
        .ok_or("expected TLS")?
        .parse()?;
    assert!(address.ip().is_loopback());
    let transport = Session {
        endpoint,
        certificate: read()?,
        cookie: Zeroizing::new(read()?),
        csrf: Zeroizing::new(read()?),
    };
    let other = read()?;
    let client = CirculaClient::new(transport).with_network(NetworkId::new("acme")?);
    let sessions = client.list_sessions(None, None)?.data.items;
    assert_eq!(sessions.len(), 3);
    let selected = sessions
        .iter()
        .find(|s| !s.current)
        .ok_or("missing other sign-in")?;
    client.revoke_session(&selected.id)?;
    assert_eq!(client.list_sessions(None, None)?.data.items.len(), 2);
    client.revoke_other_sessions()?;
    let remaining = client.list_sessions(None, None)?.data.items;
    assert_eq!(remaining.len(), 1);
    assert!(remaining[0].current);

    let issued = client
        .create_token(&CreateTokenRequest {
            name: "fixture reader".into(),
            scopes: vec![TokenScope::Read],
            network_id: None,
            expires_at: None,
        })?
        .data;
    let visible = || -> Result<_, ClientError> {
        Ok(client
            .list_tokens()?
            .data
            .items
            .iter()
            .any(|t| t.id == issued.metadata.id && t.revoked_at.is_none()))
    };
    assert!(visible()?);
    client.revoke_token(&issued.metadata.id)?;
    assert!(!visible()?);

    let objected = client
        .object_admin_recovery(&other, &IdempotencyKey::new("object-recovery")?)?
        .data;
    assert_eq!(objected.status, AdminRecoveryStatus::Objected);
    assert!(!objected.mine);
    let own = client
        .request_admin_recovery(&IdempotencyKey::new("request-recovery")?)?
        .data;
    assert_eq!(own.status, AdminRecoveryStatus::Requested);
    assert!(own.mine && !own.can_object);
    client.change_password(ChangePasswordRequest::new(
        "correct horse battery".into(),
        "replaced synthetic passphrase".into(),
    ))?;
    assert!(
        matches!(client.list_sessions(None,None),Err(ClientError::Problem(p)) if p.status == 401)
    );
    Ok(())
}
