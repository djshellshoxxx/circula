//! Portable synchronous [`Transport`] trait and minimal loopback/dev [`Http1Transport`].
//!
//! [`Http1Transport`] intentionally supports **plain HTTP/1.1 only** (with zero TLS
//! dependencies) and refuses `https://` URLs cleanly with [`ClientError::TlsUnsupported`]
//! so callers can plug in a TLS-capable [`Transport`] implementation in production.

use std::io::{BufRead, BufReader, Read, Write};
use std::net::{TcpStream, ToSocketAddrs};
use std::time::Duration;
use zeroize::{Zeroize, Zeroizing};

use crate::error::{ClientError, WireFormatError};
use crate::request::{
    is_tchar, validate_header_name, validate_header_value, HttpRequest, HttpResponse,
};

/// Default TCP connection timeout for [`Http1Transport`].
pub const DEFAULT_CONNECT_TIMEOUT: Duration = Duration::from_secs(5);

/// Default socket read/write timeout for [`Http1Transport`].
pub const DEFAULT_IO_TIMEOUT: Duration = Duration::from_secs(15);

/// Default maximum HTTP response body size accepted by [`Http1Transport`] (4 MiB).
pub const DEFAULT_MAX_RESPONSE_BYTES: usize = 4 * 1024 * 1024;

/// Maximum combined HTTP status line and header block size (64 KiB).
const MAX_RESPONSE_HEADER_BYTES: usize = 64 * 1024;

/// Maximum number of HTTP response headers accepted.
const MAX_RESPONSE_HEADERS: usize = 256;

/// Maximum number of informational responses preceding the final response.
const MAX_INFORMATIONAL_RESPONSES: usize = 8;

/// Maximum length of a single chunk-size line in chunked transfer decoding.
const MAX_CHUNK_LINE_BYTES: usize = 128;

/// Synchronous transport abstraction executed by [`crate::CirculaClient`].
///
/// Implement this trait to integrate any TLS-capable HTTP client, mock recorder,
/// or custom network runtime without pulling async or TLS crates into `circula-client`.
pub trait Transport {
    /// Executes `req` and returns the raw HTTP response.
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError>;

    /// Executes a request with a byte cap on successful responses. Override this
    /// method to enforce the cap during receipt. The default checks after
    /// buffering. Existing transport limits still apply, including to errors.
    fn send_with_success_limit(
        &self,
        req: &HttpRequest,
        max_bytes: usize,
    ) -> Result<HttpResponse, ClientError> {
        let mut response = self.send(req)?;
        if (200..300).contains(&response.status) && response.body.len() > max_bytes {
            response.body.zeroize();
            return Err(ClientError::InvalidResponse(
                "response body exceeds request byte limit".into(),
            ));
        }
        Ok(response)
    }
}

/// Minimal plain-HTTP/1.1 transport built solely on [`std::net::TcpStream`].
///
/// Intended for loopback and private development testing. Refuses `https://` URLs
/// with [`ClientError::TlsUnsupported`].
#[derive(Debug, Clone)]
pub struct Http1Transport {
    host: String,
    is_ipv6: bool,
    port: u16,
    base_path: String,
    connect_timeout: Duration,
    io_timeout: Duration,
    max_response_bytes: usize,
}

impl Http1Transport {
    /// Parses a plaintext `http://host[:port][/base]` URL.
    ///
    /// Returns [`ClientError::TlsUnsupported`] for `https://` URLs so callers explicitly
    /// provide a TLS-capable [`Transport`] implementation in production.
    pub fn new(base_url: &str) -> Result<Self, ClientError> {
        if base_url.bytes().any(|b| b <= 0x20 || b == 0x7F) {
            return Err(WireFormatError::InvalidUrl(
                "must not contain whitespace or control characters",
            )
            .into());
        }
        let lower = base_url.to_ascii_lowercase();
        if lower.starts_with("https://") {
            return Err(ClientError::TlsUnsupported(
                "Http1Transport supports plain http:// only for loopback/dev testing; supply a TLS-capable Transport implementation for https://".to_owned(),
            ));
        }
        let rest = if lower.starts_with("http://") {
            &base_url["http://".len()..]
        } else {
            return Err(WireFormatError::InvalidUrl("scheme must be http://").into());
        };
        if rest.contains('?') || rest.contains('#') {
            return Err(WireFormatError::InvalidUrl(
                "base URL must not include query string or fragment",
            )
            .into());
        }
        let (authority, path_raw) = match rest.find('/') {
            Some(idx) => (&rest[..idx], &rest[idx..]),
            None => (rest, ""),
        };
        if authority.is_empty() {
            return Err(WireFormatError::InvalidUrl("host must not be empty").into());
        }
        if authority.contains('@') {
            return Err(
                WireFormatError::InvalidUrl("userinfo is not permitted in base URL").into(),
            );
        }
        let (host, is_ipv6, port) = parse_authority(authority)?;
        let base_path = normalize_base_path(path_raw)?;
        Ok(Self {
            host,
            is_ipv6,
            port,
            base_path,
            connect_timeout: DEFAULT_CONNECT_TIMEOUT,
            io_timeout: DEFAULT_IO_TIMEOUT,
            max_response_bytes: DEFAULT_MAX_RESPONSE_BYTES,
        })
    }

    /// Overrides the TCP connect timeout.
    pub fn with_connect_timeout(mut self, timeout: Duration) -> Self {
        self.connect_timeout = timeout;
        self
    }

    /// Overrides the socket read and write timeout.
    pub fn with_io_timeout(mut self, timeout: Duration) -> Self {
        self.io_timeout = timeout;
        self
    }

    /// Overrides the maximum permitted response body size in bytes.
    pub fn with_max_response_bytes(mut self, max_bytes: usize) -> Self {
        self.max_response_bytes = max_bytes;
        self
    }

    /// Returns the formatted HTTP `Host` header value.
    pub fn host_header(&self) -> String {
        if self.is_ipv6 {
            if self.port == 80 {
                format!("[{}]", self.host)
            } else {
                format!("[{}]:{}", self.host, self.port)
            }
        } else if self.port == 80 {
            self.host.clone()
        } else {
            format!("{}:{}", self.host, self.port)
        }
    }

    fn socket_addr_string(&self) -> String {
        if self.is_ipv6 {
            format!("[{}]:{}", self.host, self.port)
        } else {
            format!("{}:{}", self.host, self.port)
        }
    }

    fn build_wire_request(&self, req: &HttpRequest) -> Result<Zeroizing<Vec<u8>>, ClientError> {
        if !req.target.starts_with('/') || req.target.bytes().any(|b| !(0x21..=0x7E).contains(&b)) {
            return Err(WireFormatError::InvalidPath(
                "request target must start with '/' and contain visible ASCII without spaces/CRLF",
            )
            .into());
        }
        let full_target = Zeroizing::new(if self.base_path.is_empty() {
            req.target.clone()
        } else {
            format!("{}{}", self.base_path, req.target)
        });

        // Validate headers and compute exact wire length before writing sensitive
        // bytes so `out` never reallocates and always zeroizes on error or drop.
        let mut has_content_type = false;
        let mut headers_len: usize = 0;
        for (name, value) in &req.headers {
            validate_header_name(name)?;
            validate_header_value(value)?;
            if name.eq_ignore_ascii_case("transfer-encoding") {
                return Err(ClientError::InvalidRequest(
                    "forbidden hop-by-hop/framing header 'Transfer-Encoding'".to_owned(),
                ));
            }
            if name.eq_ignore_ascii_case("content-type") {
                if has_content_type {
                    return Err(ClientError::InvalidRequest(
                        "duplicate Content-Type header".to_owned(),
                    ));
                }
                check_content_type_syntax(value)
                    .map_err(|msg| ClientError::InvalidRequest(msg.to_owned()))?;
                has_content_type = true;
            }
            if name.eq_ignore_ascii_case("host")
                || name.eq_ignore_ascii_case("connection")
                || name.eq_ignore_ascii_case("content-length")
            {
                continue;
            }
            headers_len = headers_len
                .checked_add(name.len())
                .and_then(|n| n.checked_add(2))
                .and_then(|n| n.checked_add(value.len()))
                .and_then(|n| n.checked_add(2))
                .ok_or_else(|| {
                    ClientError::InvalidRequest("request headers length overflow".to_owned())
                })?;
        }

        if req.body.as_ref().is_some_and(|b| !b.is_empty()) && !has_content_type {
            return Err(ClientError::InvalidRequest(
                "non-empty request body requires a Content-Type header".to_owned(),
            ));
        }

        let host_header = self.host_header();
        let content_length_str = req.body.as_ref().map(|b| b.len().to_string());
        let body_len = req.body.as_ref().map_or(0, Vec::len);
        let content_length_line_len = content_length_str
            .as_ref()
            .map_or(0, |s| b"Content-Length: ".len() + s.len() + b"\r\n".len());
        let exact_len = req.method.as_str().len()
            + 1
            + full_target.len()
            + b" HTTP/1.1\r\n".len()
            + b"Host: ".len()
            + host_header.len()
            + b"\r\n".len()
            + headers_len
            + content_length_line_len
            + b"Connection: close\r\n\r\n".len()
            + body_len;

        let mut out = Zeroizing::new(Vec::with_capacity(exact_len));
        out.extend_from_slice(req.method.as_str().as_bytes());
        out.push(b' ');
        out.extend_from_slice(full_target.as_bytes());
        out.extend_from_slice(b" HTTP/1.1\r\n");

        out.extend_from_slice(b"Host: ");
        out.extend_from_slice(host_header.as_bytes());
        out.extend_from_slice(b"\r\n");

        for (name, value) in &req.headers {
            if name.eq_ignore_ascii_case("host")
                || name.eq_ignore_ascii_case("connection")
                || name.eq_ignore_ascii_case("content-length")
            {
                continue;
            }
            out.extend_from_slice(name.as_bytes());
            out.extend_from_slice(b": ");
            out.extend_from_slice(value.as_bytes());
            out.extend_from_slice(b"\r\n");
        }

        if let Some(len_str) = &content_length_str {
            out.extend_from_slice(b"Content-Length: ");
            out.extend_from_slice(len_str.as_bytes());
            out.extend_from_slice(b"\r\n");
        }
        out.extend_from_slice(b"Connection: close\r\n\r\n");
        if let Some(body) = &req.body {
            out.extend_from_slice(body);
        }
        debug_assert_eq!(out.len(), exact_len);
        Ok(out)
    }
}

impl Transport for Http1Transport {
    fn send(&self, req: &HttpRequest) -> Result<HttpResponse, ClientError> {
        self.send_with_success_limit(req, self.max_response_bytes)
    }

    fn send_with_success_limit(
        &self,
        req: &HttpRequest,
        max_bytes: usize,
    ) -> Result<HttpResponse, ClientError> {
        let wire_req = self.build_wire_request(req)?;
        let addr_str = self.socket_addr_string();
        let mut addrs = addr_str
            .to_socket_addrs()
            .map_err(|e| ClientError::Transport(format!("address resolution failed: {e}")))?;
        let mut last_err = None;
        let mut stream_opt = None;
        for addr in addrs.by_ref() {
            match TcpStream::connect_timeout(&addr, self.connect_timeout) {
                Ok(stream) => {
                    stream_opt = Some(stream);
                    break;
                }
                Err(e) => last_err = Some(e),
            }
        }
        let mut stream = stream_opt.ok_or_else(|| {
            let detail = last_err
                .map(|e| e.to_string())
                .unwrap_or_else(|| "no resolved addresses".to_owned());
            ClientError::Transport(format!("connect failed: {detail}"))
        })?;

        stream
            .set_read_timeout(Some(self.io_timeout))
            .map_err(|e| ClientError::Transport(format!("failed to set read timeout: {e}")))?;
        stream
            .set_write_timeout(Some(self.io_timeout))
            .map_err(|e| ClientError::Transport(format!("failed to set write timeout: {e}")))?;

        stream
            .write_all(&wire_req)
            .map_err(|e| ClientError::Transport(format!("write failed: {e}")))?;
        stream
            .flush()
            .map_err(|e| ClientError::Transport(format!("flush failed: {e}")))?;

        let mut reader = BufReader::new(stream);
        read_http_response(
            &mut reader,
            self.max_response_bytes,
            max_bytes.min(self.max_response_bytes),
        )
    }
}

fn parse_authority(authority: &str) -> Result<(String, bool, u16), WireFormatError> {
    if let Some(rest) = authority.strip_prefix('[') {
        let end = rest
            .find(']')
            .ok_or(WireFormatError::InvalidUrl("unterminated IPv6 literal"))?;
        let host = &rest[..end];
        if host.is_empty() {
            return Err(WireFormatError::InvalidUrl("empty IPv6 literal"));
        }
        let after = &rest[end + 1..];
        let port = if after.is_empty() {
            80
        } else if let Some(port_s) = after.strip_prefix(':') {
            parse_port(port_s)?
        } else {
            return Err(WireFormatError::InvalidUrl(
                "unexpected characters after IPv6 literal",
            ));
        };
        Ok((host.to_owned(), true, port))
    } else if let Some((host, port_s)) = authority.rsplit_once(':') {
        if host.is_empty() || host.contains(':') {
            return Err(WireFormatError::InvalidUrl(
                "invalid host or unbracketed IPv6 address",
            ));
        }
        Ok((host.to_owned(), false, parse_port(port_s)?))
    } else {
        Ok((authority.to_owned(), false, 80))
    }
}

fn parse_port(port_s: &str) -> Result<u16, WireFormatError> {
    if port_s.is_empty() || !port_s.bytes().all(|b| b.is_ascii_digit()) {
        return Err(WireFormatError::InvalidUrl("port must be numeric"));
    }
    let port = port_s
        .parse::<u16>()
        .map_err(|_| WireFormatError::InvalidUrl("port out of range"))?;
    if port == 0 {
        return Err(WireFormatError::InvalidUrl("port must be 1..=65535"));
    }
    Ok(port)
}

fn normalize_base_path(path_raw: &str) -> Result<String, WireFormatError> {
    let trimmed = path_raw.trim_end_matches('/');
    if trimmed.is_empty() {
        return Ok(String::new());
    }
    if trimmed.contains('\\') || !trimmed.starts_with('/') || !trimmed.is_ascii() {
        return Err(WireFormatError::InvalidUrl("invalid base path"));
    }
    for seg in trimmed[1..].split('/') {
        if seg.is_empty() || seg == "." || seg == ".." {
            return Err(WireFormatError::InvalidUrl(
                "base path must not contain empty or traversal segments",
            ));
        }
    }
    Ok(trimmed.to_owned())
}

fn read_http_response<R: BufRead>(
    reader: &mut R,
    max_body_bytes: usize,
    max_success_bytes: usize,
) -> Result<HttpResponse, ClientError> {
    for _ in 0..=MAX_INFORMATIONAL_RESPONSES {
        let response = read_response_message(reader, max_body_bytes, max_success_bytes)?;
        match response.status {
            101 => {
                return Err(ClientError::InvalidResponse(
                    "HTTP protocol switching is unsupported".into(),
                ));
            }
            100..=199 => continue,
            _ => return Ok(response),
        }
    }
    Err(ClientError::InvalidResponse(
        "too many informational HTTP responses".into(),
    ))
}

fn read_response_message<R: BufRead>(
    reader: &mut R,
    max_body_bytes: usize,
    max_success_bytes: usize,
) -> Result<HttpResponse, ClientError> {
    let status_line = read_line_bounded(reader, MAX_RESPONSE_HEADER_BYTES)?;
    let mut header_bytes = status_line.len();
    let status = parse_status_line(&status_line)?;
    let max_body_bytes = if (200..300).contains(&status) {
        max_success_bytes
    } else {
        max_body_bytes
    };

    let mut headers: Vec<(String, String)> = Vec::new();
    let mut content_length: Option<usize> = None;
    let mut has_content_type = false;
    let mut is_chunked = false;

    loop {
        if header_bytes >= MAX_RESPONSE_HEADER_BYTES {
            return Err(ClientError::InvalidResponse(
                "response headers exceed 64 KiB cap".to_owned(),
            ));
        }
        let line = read_line_bounded(reader, MAX_RESPONSE_HEADER_BYTES - header_bytes)?;
        header_bytes += line.len();
        let trimmed = strip_crlf(&line)?;
        if trimmed.is_empty() {
            break;
        }
        if headers.len() >= MAX_RESPONSE_HEADERS {
            return Err(ClientError::InvalidResponse(
                "too many HTTP response headers".to_owned(),
            ));
        }
        let (name_raw, val) = parse_header_field(trimmed)?;
        if name_raw.eq_ignore_ascii_case("content-length") {
            if !val.bytes().all(|b| b.is_ascii_digit()) || val.is_empty() {
                return Err(ClientError::InvalidResponse(
                    "invalid Content-Length header".to_owned(),
                ));
            }
            let parsed = val.parse::<usize>().map_err(|_| {
                ClientError::InvalidResponse("Content-Length overflows usize".to_owned())
            })?;
            if content_length.is_some() {
                return Err(ClientError::InvalidResponse(
                    "duplicate Content-Length headers".into(),
                ));
            }
            content_length = Some(parsed);
        } else if name_raw.eq_ignore_ascii_case("content-type") {
            if has_content_type {
                return Err(ClientError::InvalidResponse(
                    "duplicate Content-Type headers".to_owned(),
                ));
            }
            validate_content_type(val)?;
            has_content_type = true;
        } else if name_raw.eq_ignore_ascii_case("transfer-encoding") {
            if is_chunked || !val.eq_ignore_ascii_case("chunked") {
                return Err(ClientError::InvalidResponse(
                    "duplicate or unsupported Transfer-Encoding".into(),
                ));
            }
            is_chunked = true;
        }
        headers.push((name_raw.to_owned(), val.to_owned()));
    }

    if is_chunked && content_length.is_some() {
        return Err(ClientError::InvalidResponse(
            "response contains both Transfer-Encoding and Content-Length".to_owned(),
        ));
    }

    if ((100..200).contains(&status) || status == 204) && (is_chunked || content_length.is_some()) {
        return Err(ClientError::InvalidResponse(
            "body framing is forbidden for this HTTP status".into(),
        ));
    }

    let body = if (100..200).contains(&status) || status == 204 || status == 304 {
        Vec::new()
    } else if is_chunked {
        read_chunked_body(reader, max_body_bytes)?
    } else if let Some(len) = content_length {
        if len > max_body_bytes {
            return Err(ClientError::InvalidResponse(format!(
                "response body ({len} bytes) exceeds cap ({max_body_bytes} bytes)"
            )));
        }
        let mut buf = Zeroizing::new(vec![0u8; len]);
        reader
            .read_exact(&mut buf)
            .map_err(|e| ClientError::Transport(format!("truncated HTTP response body: {e}")))?;
        std::mem::take(&mut *buf)
    } else {
        read_eof_bounded(reader, max_body_bytes)?
    };

    Ok(HttpResponse {
        status,
        headers,
        body,
    })
}

fn parse_header_field(line: &str) -> Result<(&str, &str), ClientError> {
    let (name, value) = line
        .split_once(':')
        .ok_or_else(|| ClientError::InvalidResponse("malformed HTTP header field".into()))?;
    validate_header_name(name)
        .map_err(|_| ClientError::InvalidResponse("invalid HTTP header name".into()))?;
    validate_header_value(value)
        .map_err(|_| ClientError::InvalidResponse("invalid HTTP header value".into()))?;
    Ok((name, trim_ows(value)))
}

fn parse_status_line(line: &str) -> Result<u16, ClientError> {
    let trimmed = strip_crlf(line)?;
    let mut parts = trimmed.splitn(3, ' ');
    let version = parts
        .next()
        .ok_or_else(|| ClientError::InvalidResponse("empty HTTP status line".to_owned()))?;
    if version != "HTTP/1.1" && version != "HTTP/1.0" {
        return Err(ClientError::InvalidResponse(format!(
            "unsupported HTTP version: {version}"
        )));
    }
    let code_s = parts
        .next()
        .ok_or_else(|| ClientError::InvalidResponse("missing HTTP status code".to_owned()))?;
    let reason = parts.next().ok_or_else(|| {
        ClientError::InvalidResponse("missing HTTP status reason separator".into())
    })?;
    validate_header_value(reason)
        .map_err(|_| ClientError::InvalidResponse("invalid HTTP status reason".into()))?;
    if code_s.len() != 3 || !code_s.bytes().all(|b| b.is_ascii_digit()) {
        return Err(ClientError::InvalidResponse(
            "invalid HTTP status code".to_owned(),
        ));
    }
    let code = code_s
        .parse::<u16>()
        .map_err(|_| ClientError::InvalidResponse("HTTP status code parse failure".to_owned()))?;
    if !(100..=599).contains(&code) {
        return Err(ClientError::InvalidResponse(
            "HTTP status code out of range 100..=599".to_owned(),
        ));
    }
    Ok(code)
}

fn read_chunked_body<R: BufRead>(
    reader: &mut R,
    max_body_bytes: usize,
) -> Result<Vec<u8>, ClientError> {
    let mut out = Zeroizing::new(Vec::new());
    loop {
        let size_line = read_line_bounded(reader, MAX_CHUNK_LINE_BYTES)?;
        let trimmed = strip_crlf(&size_line)?;
        let (size_token, extensions) =
            trimmed.split_at(trimmed.bytes().take_while(u8::is_ascii_hexdigit).count());
        if !extensions.is_empty() && !valid_parameters(extensions, false) {
            return Err(ClientError::InvalidResponse(
                "invalid chunk extension".into(),
            ));
        }
        if size_token.is_empty() {
            return Err(ClientError::InvalidResponse(
                "invalid chunk size in chunked body".to_owned(),
            ));
        }
        let chunk_size = usize::from_str_radix(size_token, 16)
            .map_err(|_| ClientError::InvalidResponse("chunk size overflows usize".to_owned()))?;
        if chunk_size == 0 {
            read_chunk_trailers(reader)?;
            break;
        }
        let new_len = out
            .len()
            .checked_add(chunk_size)
            .ok_or_else(|| ClientError::InvalidResponse("chunked body size overflow".to_owned()))?;
        if new_len > max_body_bytes {
            return Err(ClientError::InvalidResponse(format!(
                "chunked response body exceeds cap ({max_body_bytes} bytes)"
            )));
        }
        let start = out.len();
        out.resize(new_len, 0);
        reader
            .read_exact(&mut out[start..new_len])
            .map_err(|e| ClientError::Transport(format!("truncated chunked response body: {e}")))?;
        let mut crlf = [0u8; 2];
        reader
            .read_exact(&mut crlf)
            .map_err(|e| ClientError::Transport(format!("missing chunk terminator CRLF: {e}")))?;
        if crlf != *b"\r\n" {
            return Err(ClientError::InvalidResponse(
                "invalid chunk terminator (expected CRLF)".to_owned(),
            ));
        }
    }
    Ok(std::mem::take(&mut *out))
}

fn read_chunk_trailers<R: BufRead>(reader: &mut R) -> Result<(), ClientError> {
    let mut remaining = MAX_RESPONSE_HEADER_BYTES;
    for _ in 0..=MAX_RESPONSE_HEADERS {
        let line = read_line_bounded(reader, remaining)?;
        remaining -= line.len();
        let field = strip_crlf(&line)?;
        if field.is_empty() {
            return Ok(());
        }
        let (name, _) = parse_header_field(field)?;
        if [
            "Content-Length",
            "Transfer-Encoding",
            "Content-Type",
            "Trailer",
        ]
        .iter()
        .any(|forbidden| name.eq_ignore_ascii_case(forbidden))
        {
            return Err(ClientError::InvalidResponse(
                "forbidden HTTP trailer field".into(),
            ));
        }
    }
    Err(ClientError::InvalidResponse(
        "too many HTTP trailers".into(),
    ))
}

fn read_eof_bounded<R: Read>(
    reader: &mut R,
    max_body_bytes: usize,
) -> Result<Vec<u8>, ClientError> {
    let mut out = Zeroizing::new(Vec::new());
    let mut chunk = Zeroizing::new([0u8; 8192]);
    loop {
        let n = reader
            .read(chunk.as_mut_slice())
            .map_err(|e| ClientError::Transport(format!("read failed: {e}")))?;
        if n == 0 {
            break;
        }
        let new_len = out.len().checked_add(n).ok_or_else(|| {
            ClientError::InvalidResponse("response body size overflow".to_owned())
        })?;
        if new_len > max_body_bytes {
            return Err(ClientError::InvalidResponse(format!(
                "response body exceeds cap ({max_body_bytes} bytes)"
            )));
        }
        out.extend_from_slice(&chunk[..n]);
    }
    Ok(std::mem::take(&mut *out))
}

fn read_line_bounded<R: BufRead>(reader: &mut R, max_bytes: usize) -> Result<String, ClientError> {
    let mut buf = Vec::new();
    loop {
        let available = reader
            .fill_buf()
            .map_err(|e| ClientError::Transport(format!("read failed: {e}")))?;
        if available.is_empty() {
            return Err(ClientError::Transport(
                "unexpected EOF while reading HTTP headers".to_owned(),
            ));
        }
        if let Some(pos) = available.iter().position(|&b| b == b'\n') {
            let take = pos + 1;
            if buf.len().saturating_add(take) > max_bytes {
                return Err(ClientError::InvalidResponse(
                    "HTTP header line exceeds size limit".to_owned(),
                ));
            }
            buf.extend_from_slice(&available[..take]);
            reader.consume(take);
            break;
        }
        let len = available.len();
        if buf.len().saturating_add(len) > max_bytes {
            return Err(ClientError::InvalidResponse(
                "HTTP header line exceeds size limit".to_owned(),
            ));
        }
        buf.extend_from_slice(available);
        reader.consume(len);
    }
    String::from_utf8(buf)
        .map_err(|_| ClientError::InvalidResponse("non-UTF-8 bytes in HTTP header line".to_owned()))
}

fn strip_crlf(line: &str) -> Result<&str, ClientError> {
    let stripped = line.strip_suffix("\r\n").ok_or_else(|| {
        ClientError::InvalidResponse("HTTP header line must end with CRLF".to_owned())
    })?;
    if stripped.contains('\r') || stripped.contains('\n') {
        return Err(ClientError::InvalidResponse(
            "HTTP header line contains embedded CR or LF".to_owned(),
        ));
    }
    Ok(stripped)
}

fn check_content_type_syntax(val: &str) -> Result<(), &'static str> {
    if val.is_empty() {
        return Err("Content-Type header must not be empty");
    }
    validate_header_value(val).map_err(|_| "Content-Type header contains invalid characters")?;
    let val = trim_ows(val);
    let (media_type, params) = val.split_at(val.find(';').unwrap_or(val.len()));
    if !valid_parameters(params, true) {
        return Err("Content-Type contains an invalid parameter");
    }
    let media_type = trim_ows(media_type);
    let (kind, subtype) = media_type
        .split_once('/')
        .ok_or("Content-Type header must have type/subtype form")?;
    if kind.is_empty()
        || subtype.is_empty()
        || !kind.bytes().all(is_tchar)
        || !subtype.bytes().all(is_tchar)
    {
        return Err("Content-Type media type contains invalid token characters");
    }
    Ok(())
}

fn trim_ows(value: &str) -> &str {
    value.trim_matches([' ', '\t'])
}

fn take_token(input: &str) -> (&str, &str) {
    input.split_at(input.bytes().take_while(|byte| is_tchar(*byte)).count())
}

fn take_quoted_value(input: &str) -> Option<&str> {
    let mut escaped = false;
    for (offset, byte) in input.strip_prefix('"')?.bytes().enumerate() {
        if byte.is_ascii_control() && byte != b'\t' {
            return None;
        }
        if escaped {
            escaped = false;
        } else if byte == b'\\' {
            escaped = true;
        } else if byte == b'"' {
            return Some(&input[offset + 2..]);
        }
    }
    None
}

// HTTP media parameters always have a value. Chunk extensions also permit bare names.
fn valid_parameters(mut input: &str, value_required: bool) -> bool {
    while !input.is_empty() {
        let Some(parameter) = trim_ows(input).strip_prefix(';') else {
            return false;
        };
        let parameter = trim_ows(parameter);
        // RFC 9110 5.6.6 permits empty media parameters, not empty chunk extensions.
        if value_required && (parameter.is_empty() || parameter.starts_with(';')) {
            input = parameter;
            continue;
        }
        let (name, rest) = take_token(parameter);
        if name.is_empty() {
            return false;
        }
        input = rest;
        let assignment = if value_required { rest } else { trim_ows(rest) };
        if let Some(value) = assignment.strip_prefix('=') {
            let value = if value_required {
                value
            } else {
                trim_ows(value)
            };
            if value.starts_with('"') {
                let Some(rest) = take_quoted_value(value) else {
                    return false;
                };
                input = rest;
            } else {
                let (token, rest) = take_token(value);
                if token.is_empty() {
                    return false;
                }
                input = rest;
            }
        } else if value_required {
            return false;
        }
    }
    true
}

fn validate_content_type(val: &str) -> Result<(), ClientError> {
    check_content_type_syntax(val).map_err(|msg| ClientError::InvalidResponse(msg.to_owned()))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::request::HttpMethod;
    use std::io::Cursor;

    fn read_raw(raw: &[u8]) -> Result<HttpResponse, ClientError> {
        let mut reader = BufReader::new(Cursor::new(raw));
        read_http_response(
            &mut reader,
            DEFAULT_MAX_RESPONSE_BYTES,
            DEFAULT_MAX_RESPONSE_BYTES,
        )
    }

    #[test]
    fn strip_crlf_rejects_bare_lf_and_embedded_cr() {
        assert!(read_raw(b"HTTP/1.1 200 OK\nContent-Length: 0\r\n\r\n").is_err());
        assert!(read_raw(b"HTTP/1.1 200 OK\r\nX-Test: ok\n\r\n").is_err());
        assert!(read_raw(b"HTTP/1.1 200 OK\r\nX-Test: bad\rvalue\r\n\r\n").is_err());
        assert!(read_raw(
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n1\na\r\n0\r\n\r\n"
        )
        .is_err());
        assert!(read_raw(
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0\r\nX-Tr: v\n\r\n"
        )
        .is_err());
        assert!(read_raw(b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\n").is_err());

        let ok = read_raw(b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nhi").expect("valid");
        assert_eq!(ok.status, 200);
        assert_eq!(ok.body, b"hi");
    }

    #[test]
    fn response_content_type_validated_and_deduplicated() {
        let json_ok = read_raw(
            b"HTTP/1.1 200 OK\r\nContent-Type: application/json; charset=utf-8\r\nContent-Length: 2\r\n\r\n{}",
        )
        .expect("json content-type");
        assert_eq!(json_ok.status, 200);

        let problem_ok = read_raw(
            b"HTTP/1.1 400 Bad Request\r\nContent-Type: application/problem+json\r\nContent-Length: 2\r\n\r\n{}",
        )
        .expect("problem+json content-type");
        assert_eq!(problem_ok.status, 400);

        for bad in [
            b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Type: text/plain\r\nContent-Length: 0\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nContent-Type: \r\nContent-Length: 0\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nContent-Type: invalid\r\nContent-Length: 0\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nContent-Type: application/\r\nContent-Length: 0\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nContent-Type: /json\r\nContent-Length: 0\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nContent-Type: application/json/extra\r\nContent-Length: 0\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nContent-Type: application /json\r\nContent-Length: 0\r\n\r\n".as_slice(),
        ] {
            assert!(
                matches!(read_raw(bad), Err(ClientError::InvalidResponse(_))),
                "expected InvalidResponse for {:?}",
                String::from_utf8_lossy(bad)
            );
        }
    }

    #[test]
    fn informational_responses_preserve_final_message() {
        let response = read_raw(
            b"HTTP/1.1 103 Early Hints\r\nLink: </preview>\r\n\r\nHTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nhi",
        )
        .unwrap();
        assert_eq!(response.status, 200);
        assert_eq!(response.body, b"hi");
        assert!(response.header("Link").is_none());

        let mut excess = b"HTTP/1.1 100 Continue\r\n\r\n".repeat(MAX_INFORMATIONAL_RESPONSES + 1);
        excess.extend_from_slice(b"HTTP/1.1 204 No Content\r\n\r\n");
        assert!(matches!(
            read_raw(&excess),
            Err(ClientError::InvalidResponse(_))
        ));
        assert!(matches!(
            read_raw(b"HTTP/1.1 101 Switching Protocols\r\n\r\n"),
            Err(ClientError::InvalidResponse(_))
        ));
    }

    #[test]
    fn response_fields_and_body_framing_are_strict() {
        for bad in [
            b"HTTP/1.1 200 OK\r\nInvalid(Name: value\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nX-Example: data\x00\r\n\r\n",
            b"HTTP/1.1 200 OK\r\nContent-Length: 0\r\ncontent-length: 0\r\n\r\n",
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\ntransfer-encoding: chunked\r\n\r\n",
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nContent-Length: 0\r\n\r\n",
            b"HTTP/1.1 204 No Content\r\nContent-Length: 0\r\n\r\n",
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0\r\nInvalid-Trailer\r\n\r\n",
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0\r\nContent-Length: 1\r\n\r\n",
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0;bad=\r\n\r\n",
        ] {
            assert!(matches!(
                read_raw(bad),
                Err(ClientError::InvalidResponse(_))
            ));
        }

        let response = read_raw(
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n2;name=\"a;b\"\r\nhi\r\n0\r\nX-Trace: ok\r\n\r\n",
        )
        .unwrap();
        assert_eq!(response.body, b"hi");
        assert!(response.header("X-Trace").is_none());
        let response = read_raw(b"HTTP/1.1 304 Not Modified\r\nContent-Length: 2\r\n\r\n").unwrap();
        assert!(response.body.is_empty());
    }

    #[test]
    fn media_parameters_validate_tokens_and_quoted_values() {
        assert!(
            check_content_type_syntax(r#"application/json; charset=utf-8; example="a;b\"c""#)
                .is_ok()
        );
        for bad in [
            "application/json; charset",
            "application/json; charset=",
            "application/json; charset = utf-8",
            "application/json; charset=utf-8, text/plain",
            "application/json; charset=\"unterminated",
        ] {
            assert!(check_content_type_syntax(bad).is_err(), "{bad:?}");
        }
    }

    #[test]
    fn empty_media_parameters_are_accepted() {
        // RFC 9110 5.6.6: parameters = *( OWS ";" OWS [ parameter ] )
        for value in [
            "text/html;",
            "application/json; charset=utf-8;",
            "application/json; ; charset=utf-8",
            "application/problem+json ;",
        ] {
            let raw = format!(
                "HTTP/1.1 502 Bad Gateway\r\nContent-Type: {value}\r\nContent-Length: 0\r\n\r\n"
            );
            let response = read_raw(raw.as_bytes()).unwrap_or_else(|e| panic!("{value:?}: {e}"));
            assert_eq!(response.status, 502);
        }
    }

    #[test]
    fn success_limit_bounds_every_body_framing_and_preserves_error_bodies() {
        for raw in [
            b"HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\n".as_slice(),
            b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n4\r\n",
            b"HTTP/1.1 200 OK\r\n\r\nbody",
        ] {
            // Fixed-length and chunked headers alone exceed the budget.
            let mut reader = Cursor::new(raw);
            assert!(matches!(
                read_http_response(&mut reader, 32, 3),
                Err(ClientError::InvalidResponse(_))
            ));
        }
        let mut reader = Cursor::new(b"HTTP/1.1 404 Not Found\r\nContent-Length: 4\r\n\r\nbody");
        let response = read_http_response(&mut reader, 32, 3).unwrap();
        assert_eq!(response.body, b"body");
    }

    #[test]
    fn request_content_type_required_for_non_empty_body_and_validated() {
        let transport = Http1Transport::new("http://127.0.0.1:8080").expect("transport");

        let missing = HttpRequest {
            method: HttpMethod::Post,
            target: "/api/v1/items".to_owned(),
            headers: vec![],
            body: Some(b"{}".to_vec()),
        };
        assert!(matches!(
            transport.build_wire_request(&missing),
            Err(ClientError::InvalidRequest(_))
        ));

        let dup = HttpRequest {
            method: HttpMethod::Post,
            target: "/api/v1/items".to_owned(),
            headers: vec![
                ("Content-Type".to_owned(), "application/json".to_owned()),
                ("content-type".to_owned(), "application/json".to_owned()),
            ],
            body: Some(b"{}".to_vec()),
        };
        assert!(matches!(
            transport.build_wire_request(&dup),
            Err(ClientError::InvalidRequest(_))
        ));

        let bad_ct = HttpRequest {
            method: HttpMethod::Get,
            target: "/api/v1/items".to_owned(),
            headers: vec![("Content-Type".to_owned(), "not-a-media-type".to_owned())],
            body: None,
        };
        assert!(matches!(
            transport.build_wire_request(&bad_ct),
            Err(ClientError::InvalidRequest(_))
        ));

        let empty_body_ok = HttpRequest {
            method: HttpMethod::Post,
            target: "/api/v1/items".to_owned(),
            headers: vec![],
            body: Some(Vec::new()),
        };
        assert!(transport.build_wire_request(&empty_body_ok).is_ok());

        let valid = HttpRequest {
            method: HttpMethod::Post,
            target: "/api/v1/items".to_owned(),
            headers: vec![(
                "Content-Type".to_owned(),
                "application/json; charset=utf-8".to_owned(),
            )],
            body: Some(b"{}".to_vec()),
        };
        assert!(transport.build_wire_request(&valid).is_ok());
    }
}
