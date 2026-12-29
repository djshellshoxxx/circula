//! Transport-agnostic HTTP request/response types, strict CPS-017 header/path validation,
//! and RFC 9457-aware response decoding.

use core::fmt;

use serde::de::DeserializeOwned;
use serde::Serialize;
use zeroize::{Zeroize, ZeroizeOnDrop, Zeroizing};

use crate::error::{ClientError, ProblemDetails, WireFormatError, PROBLEM_CONTENT_TYPE};
use crate::types::{BearerToken, IdempotencyKey, NetworkId, StrongEtag};

/// Versioned HTTP API prefix required by CPS-017 §1.1 (`API-073`).
pub const API_V1_PREFIX: &str = "/api/v1";

/// Maximum request body size accepted by the Circula API server (64 KiB, CPS-017 §2.2).
pub const MAX_REQUEST_BODY_BYTES: usize = 65_536;

/// Maximum pagination page size (`limit`, CPS-017 §2.3).
pub const MAX_PAGE_LIMIT: u16 = 100;

/// Truncation cap for non-problem error response body previews.
const MAX_ERROR_BODY_PREVIEW_CHARS: usize = 256;

/// Query parameter names rejected by CPS-017 §2.3 (`API-012`).
const FORBIDDEN_CREDENTIAL_PARAMS: &[&str] = &[
    "token",
    "access_token",
    "api_key",
    "apikey",
    "session",
    "session_id",
    "sessionid",
    "sid",
    "authorization",
    "password",
    "secret",
    "csrf",
    "csrf_token",
];

/// HTTP methods used by the Circula `/api/v1` surface.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum HttpMethod {
    /// `GET`
    Get,
    /// `POST`
    Post,
    /// `PUT`
    Put,
    /// `PATCH`
    Patch,
    /// `DELETE`
    Delete,
}

impl HttpMethod {
    /// Returns the uppercase HTTP method token.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Get => "GET",
            Self::Post => "POST",
            Self::Put => "PUT",
            Self::Patch => "PATCH",
            Self::Delete => "DELETE",
        }
    }

    /// Reports whether this method mutates server state.
    pub const fn is_mutating(self) -> bool {
        !matches!(self, Self::Get)
    }
}

impl fmt::Display for HttpMethod {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Transport-agnostic HTTP request built by [`RequestBuilder`].
///
/// [`fmt::Debug`] omits the request target, headers and body to protect credentials
/// and private case data (`SEC-020`). On drop, `target`, all header values, and
/// `body` are zeroized so in-flight bearer tokens, session/CSRF headers, and
/// invitation paths are scrubbed from memory.
#[derive(Clone, PartialEq, Eq)]
pub struct HttpRequest {
    /// HTTP method.
    pub method: HttpMethod,
    /// Origin-form request target (e.g. `"/api/v1/transactions?limit=25"`).
    pub target: String,
    /// Ordered HTTP header pairs `(name, value)`.
    pub headers: Vec<(String, String)>,
    /// Optional serialized request body.
    pub body: Option<Vec<u8>>,
}

impl HttpRequest {
    /// Looks up the first header matching `name` ASCII case-insensitively.
    pub fn header(&self, name: &str) -> Option<&str> {
        find_header_ci(&self.headers, name)
    }
}

impl Drop for HttpRequest {
    fn drop(&mut self) {
        self.target.zeroize();
        for (_, value) in &mut self.headers {
            value.zeroize();
        }
        self.body.zeroize();
    }
}

impl ZeroizeOnDrop for HttpRequest {}

impl fmt::Debug for HttpRequest {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("HttpRequest")
            .field("method", &self.method)
            .field("header_count", &self.headers.len())
            .field("body_len", &self.body.as_ref().map(Vec::len))
            .finish()
    }
}

/// Transport-agnostic HTTP response returned by [`crate::Transport::send`].
#[derive(Clone, PartialEq, Eq)]
pub struct HttpResponse {
    /// HTTP status code (e.g. `200`, `201`, `409`).
    pub status: u16,
    /// Ordered HTTP response headers `(name, value)`.
    pub headers: Vec<(String, String)>,
    /// Raw response body bytes.
    pub body: Vec<u8>,
}

impl fmt::Debug for HttpResponse {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("HttpResponse")
            .field("status", &self.status)
            .field("header_count", &self.headers.len())
            .field("body_len", &self.body.len())
            .finish()
    }
}

impl HttpResponse {
    /// Looks up the first response header matching `name` ASCII case-insensitively.
    pub fn header(&self, name: &str) -> Option<&str> {
        find_header_ci(&self.headers, name)
    }

    /// Returns the raw `ETag` response header value, if present.
    pub fn etag(&self) -> Option<&str> {
        self.header("etag")
    }

    /// Returns the `X-Request-Id` response header value, if present.
    pub fn request_id(&self) -> Option<&str> {
        self.header("x-request-id")
    }

    /// Returns the `Location` response header value, if present (`API-048`, `API-056`).
    pub fn location(&self) -> Option<&str> {
        self.header("location")
    }

    /// Returns the RFC 9745 `Deprecation` response header value, if present (`API-076`).
    pub fn deprecation(&self) -> Option<&str> {
        self.header("deprecation")
    }

    /// Returns the RFC 8594 `Sunset` response header value, if present (`API-076`).
    pub fn sunset(&self) -> Option<&str> {
        self.header("sunset")
    }

    /// Reports whether the server signaled an in-memory idempotency replay via
    /// `Idempotent-Replayed: true` (CPS-017 §2.3).
    pub fn idempotent_replayed(&self) -> bool {
        self.header("idempotent-replayed")
            .is_some_and(|v| v.trim().eq_ignore_ascii_case("true"))
    }

    /// Reports whether the response `Content-Type` media type is `application/problem+json`.
    pub fn is_problem_json(&self) -> bool {
        self.header("content-type").is_some_and(|ct| {
            let media_type = ct.split(';').next().unwrap_or("").trim();
            media_type.eq_ignore_ascii_case(PROBLEM_CONTENT_TYPE)
        })
    }

    pub(crate) fn trimmed_header(&self, name: &str) -> Option<String> {
        self.header(name)
            .map(str::trim)
            .filter(|v| !v.is_empty())
            .map(str::to_owned)
    }
}

/// Successful decoded API response accompanied by CPS-017 response metadata.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ApiResult<T> {
    /// Decoded JSON payload.
    pub data: T,
    /// Strong `ETag` returned by the server, if present and valid.
    pub etag: Option<StrongEtag>,
    /// `true` when the server returned `Idempotent-Replayed: true`.
    pub idempotent_replayed: bool,
    /// Correlation identifier echoed in `X-Request-Id`, if present.
    pub request_id: Option<String>,
    /// Resource URL returned in `Location` (e.g. HTTP 201/202, `API-048`/`API-056`).
    pub location: Option<String>,
    /// RFC 9745 `Deprecation` header value when an operation is deprecated (`API-076`).
    pub deprecation: Option<String>,
    /// RFC 8594 `Sunset` header value indicating scheduled removal time (`API-076`).
    pub sunset: Option<String>,
}

/// Builder enforcing CPS-017 path, header, query, body, and idempotency invariants.
#[derive(Clone)]
pub struct RequestBuilder {
    method: HttpMethod,
    path: String,
    query: Vec<(String, String)>,
    headers: Vec<(String, String)>,
    body: Option<Vec<u8>>,
    require_idempotency_key: bool,
}

impl Drop for RequestBuilder {
    fn drop(&mut self) {
        self.path.zeroize();
        for (_, value) in &mut self.query {
            value.zeroize();
        }
        for (_, value) in &mut self.headers {
            value.zeroize();
        }
        self.body.zeroize();
    }
}

impl ZeroizeOnDrop for RequestBuilder {}

impl fmt::Debug for RequestBuilder {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("RequestBuilder")
            .field("method", &self.method)
            .field("header_count", &self.headers.len())
            .field("body_len", &self.body.as_ref().map(Vec::len))
            .finish()
    }
}

impl RequestBuilder {
    /// Starts building a request under the versioned `/api/v1` base path.
    ///
    /// `sub_path` must start with `'/'` and must not contain path traversal (`..`),
    /// backslashes, double slashes, query/fragment delimiters, whitespace, or CR/LF/NUL.
    pub fn api_v1(method: HttpMethod, sub_path: &str) -> Result<Self, ClientError> {
        validate_api_sub_path(sub_path)?;
        Ok(Self {
            method,
            path: format!("{API_V1_PREFIX}{sub_path}"),
            query: Vec::new(),
            headers: Vec::new(),
            body: None,
            require_idempotency_key: false,
        })
    }

    /// Starts building a liveness check request against `/healthz` (`cmd/circula/ops_http.go`).
    pub fn healthz() -> Self {
        Self {
            method: HttpMethod::Get,
            path: "/healthz".to_owned(),
            query: Vec::new(),
            headers: Vec::new(),
            body: None,
            require_idempotency_key: false,
        }
    }

    /// Marks this request as requiring an `Idempotency-Key` header before [`Self::build`].
    pub fn require_idempotency_key(mut self) -> Self {
        self.require_idempotency_key = true;
        self
    }

    /// Appends a validated, RFC 3986 percent-encoded query parameter.
    ///
    /// Rejects credential-like names or `cir_`/`inv_` prefixed values per `API-012`.
    pub fn query_param(mut self, name: &str, value: &str) -> Result<Self, ClientError> {
        if name.is_empty() || !name.bytes().all(|b| (0x21..=0x7E).contains(&b)) {
            return Err(WireFormatError::InvalidQueryParam(
                "query parameter name must be non-empty visible ASCII",
            )
            .into());
        }
        if value.bytes().any(|b| b < 0x20 || b == 0x7F) {
            return Err(WireFormatError::InvalidQueryParam(
                "query parameter value contains control characters",
            )
            .into());
        }
        let lower_name = name.to_ascii_lowercase();
        if FORBIDDEN_CREDENTIAL_PARAMS.contains(&lower_name.as_str()) {
            return Err(WireFormatError::InvalidQueryParam(
                "credentials must not be sent in query parameters (API-012)",
            )
            .into());
        }
        if value.starts_with("cir_") || value.starts_with("inv_") {
            return Err(WireFormatError::InvalidQueryParam(
                "cir_/inv_ credential values must not be sent in query parameters (API-012)",
            )
            .into());
        }
        self.query.push((name.to_owned(), value.to_owned()));
        Ok(self)
    }

    /// Appends a validated HTTP header, rejecting CR/LF injection, invalid token names,
    /// and hop-by-hop/framing headers (`Transfer-Encoding`, `Content-Length`, `Host`, `Connection`).
    pub fn header(mut self, name: &str, value: &str) -> Result<Self, ClientError> {
        validate_header_name(name)?;
        validate_header_value(value)?;
        if is_forbidden_request_header(name) {
            return Err(ClientError::InvalidRequest(format!(
                "forbidden hop-by-hop/framing header '{name}'"
            )));
        }
        self.set_header_unchecked(name, value);
        Ok(self)
    }

    /// Sets `Authorization: Bearer <token>`.
    pub fn bearer_token(mut self, token: &BearerToken) -> Self {
        let header_val = Zeroizing::new(format!("Bearer {}", token.expose_secret()));
        self.set_header_unchecked("Authorization", &header_val);
        self
    }

    /// Sets `X-Network: <slug-or-id>`.
    pub fn network(mut self, network: &NetworkId) -> Self {
        self.set_header_unchecked("X-Network", network.as_str());
        self
    }

    /// Sets `Idempotency-Key: <key>`.
    pub fn idempotency_key(mut self, key: &IdempotencyKey) -> Self {
        self.set_header_unchecked("Idempotency-Key", key.as_str());
        self
    }

    /// Sets `If-Match: "<etag>"` for optimistic concurrency control (`API-026`/`API-027`).
    pub fn if_match(mut self, etag: &StrongEtag) -> Self {
        self.set_header_unchecked("If-Match", etag.as_str());
        self
    }

    /// Serializes `payload` as strict JSON, enforces the 64 KiB body limit, and sets the
    /// CPS-017 `Content-Type` header (`application/merge-patch+json; charset=utf-8` for `PATCH`,
    /// `application/json; charset=utf-8` otherwise).
    pub fn json_body<T: Serialize>(mut self, payload: &T) -> Result<Self, ClientError> {
        let mut bytes = Zeroizing::new(
            serde_json::to_vec(payload).map_err(|e| ClientError::Serialization(e.to_string()))?,
        );
        if bytes.len() > MAX_REQUEST_BODY_BYTES {
            return Err(ClientError::WireFormat(
                WireFormatError::InvalidHeaderValue("request body exceeds 64 KiB CPS-017 limit"),
            ));
        }
        let content_type = match self.method {
            HttpMethod::Patch => "application/merge-patch+json; charset=utf-8",
            _ => "application/json; charset=utf-8",
        };
        self.set_header_unchecked("Content-Type", content_type);
        if let Some(prev) = self.body.as_mut() {
            prev.zeroize();
        }
        self.body = Some(std::mem::take(&mut *bytes));
        Ok(self)
    }

    /// Finalizes the [`HttpRequest`], ensuring `Accept: application/json` and checking
    /// required `Idempotency-Key` presence.
    pub fn build(mut self) -> Result<HttpRequest, ClientError> {
        if self.require_idempotency_key
            && find_header_ci(&self.headers, "idempotency-key").is_none()
        {
            return Err(WireFormatError::InvalidIdempotencyKey(
                "required on mutating Circula request",
            )
            .into());
        }
        if find_header_ci(&self.headers, "accept").is_none() {
            self.headers
                .push(("Accept".to_owned(), "application/json".to_owned()));
        }
        let target = if self.query.is_empty() {
            std::mem::take(&mut self.path)
        } else {
            let mut full = String::with_capacity(self.path.len() + 32);
            full.push_str(&self.path);
            full.push('?');
            for (i, (k, v)) in self.query.iter().enumerate() {
                if i > 0 {
                    full.push('&');
                }
                full.push_str(&percent_encode_component(k));
                full.push('=');
                full.push_str(&percent_encode_component(v));
            }
            full
        };
        Ok(HttpRequest {
            method: self.method,
            target,
            headers: std::mem::take(&mut self.headers),
            body: self.body.take(),
        })
    }

    fn set_header_unchecked(&mut self, name: &str, value: &str) {
        if let Some((_, existing)) = self
            .headers
            .iter_mut()
            .find(|(k, _)| k.eq_ignore_ascii_case(name))
        {
            existing.zeroize();
            existing.push_str(value);
        } else {
            self.headers.push((name.to_owned(), value.to_owned()));
        }
    }
}

/// Validates a single URL path segment (such as `{id}`), rejecting traversal, separators,
/// percent-encoding, whitespace, and CR/LF/control bytes.
pub fn validate_path_segment(segment: &str) -> Result<&str, WireFormatError> {
    if segment.is_empty() {
        return Err(WireFormatError::InvalidPath(
            "path segment must not be empty",
        ));
    }
    if segment == "." || segment == ".." {
        return Err(WireFormatError::InvalidPath(
            "path traversal segment is forbidden",
        ));
    }
    for b in segment.bytes() {
        if !(0x21..=0x7E).contains(&b) {
            return Err(WireFormatError::InvalidPath(
                "path segment contains whitespace, non-ASCII, or control character",
            ));
        }
        if matches!(b, b'/' | b'\\' | b'?' | b'#' | b'%') {
            return Err(WireFormatError::InvalidPath(
                "path segment contains disallowed delimiter",
            ));
        }
    }
    Ok(segment)
}

/// Parses an [`HttpResponse`] into [`ApiResult<T>`], converting RFC 9457
/// `application/problem+json` error payloads into [`ClientError::Problem`].
pub fn parse_api_response<T: DeserializeOwned>(
    resp: HttpResponse,
) -> Result<ApiResult<T>, ClientError> {
    let request_id = resp.request_id().map(str::to_owned);
    let idempotent_replayed = resp.idempotent_replayed();
    let etag = resp.etag().and_then(|raw| StrongEtag::new(raw.trim()).ok());
    let location = resp.trimmed_header("location");
    let deprecation = resp.trimmed_header("deprecation");
    let sunset = resp.trimmed_header("sunset");

    if (200..=299).contains(&resp.status) {
        let data = serde_json::from_slice::<T>(&resp.body).map_err(|e| {
            ClientError::InvalidResponse(format!("failed to decode JSON body: {e}"))
        })?;
        return Ok(ApiResult {
            data,
            etag,
            idempotent_replayed,
            request_id,
            location,
            deprecation,
            sunset,
        });
    }

    let preview = if resp.is_problem_json() {
        if let Ok(problem) =
            ProblemDetails::from_http_response(resp.status, &resp.headers, &resp.body)
        {
            return Err(ClientError::Problem(Box::new(problem)));
        }
        // An undecodable problem keeps the HTTP status. The preview stays empty
        // because sensitive operations only zeroize non-problem bodies.
        String::new()
    } else {
        truncate_utf8_preview(&resp.body, MAX_ERROR_BODY_PREVIEW_CHARS)
    };
    Err(ClientError::UnexpectedStatus {
        status: resp.status,
        body_preview: preview,
        request_id,
    })
}

/// Parses an empty HTTP `204 No Content` [`HttpResponse`] into [`ApiResult<()>`],
/// preserving CPS-017 response headers (`ETag`, `X-Request-Id`, `Idempotent-Replayed`,
/// `Location`, `Deprecation`, `Sunset`) and decoding non-2xx errors via [`parse_api_response`].
pub fn parse_empty_response(resp: HttpResponse) -> Result<ApiResult<()>, ClientError> {
    if !(200..300).contains(&resp.status) {
        return parse_api_response(resp);
    }
    if resp.status != 204 || !resp.body.is_empty() {
        return Err(ClientError::InvalidResponse(
            "expected empty HTTP 204".into(),
        ));
    }
    Ok(ApiResult {
        data: (),
        etag: resp.etag().and_then(|raw| StrongEtag::new(raw.trim()).ok()),
        idempotent_replayed: resp.idempotent_replayed(),
        request_id: resp.request_id().map(str::to_owned),
        location: resp.trimmed_header("location"),
        deprecation: resp.trimmed_header("deprecation"),
        sunset: resp.trimmed_header("sunset"),
    })
}

pub(crate) fn is_tchar(b: u8) -> bool {
    b.is_ascii_alphanumeric()
        || matches!(
            b,
            b'!' | b'#'
                | b'$'
                | b'%'
                | b'&'
                | b'\''
                | b'*'
                | b'+'
                | b'-'
                | b'.'
                | b'^'
                | b'_'
                | b'`'
                | b'|'
                | b'~'
        )
}

pub(crate) fn validate_header_name(name: &str) -> Result<(), WireFormatError> {
    if name.is_empty() {
        return Err(WireFormatError::InvalidHeaderValue(
            "header name must not be empty",
        ));
    }
    if !name.bytes().all(is_tchar) {
        return Err(WireFormatError::InvalidHeaderValue(
            "header name contains invalid token characters",
        ));
    }
    Ok(())
}

pub(crate) fn validate_header_value(value: &str) -> Result<(), WireFormatError> {
    if value
        .bytes()
        .any(|b| b == b'\r' || b == b'\n' || b == 0 || (b < 0x20 && b != b'\t') || b == 0x7F)
    {
        return Err(WireFormatError::InvalidHeaderValue(
            "header value contains CR/LF or control characters",
        ));
    }
    Ok(())
}

pub(crate) fn validate_api_sub_path(sub_path: &str) -> Result<(), WireFormatError> {
    if !sub_path.starts_with('/') || sub_path.len() < 2 {
        return Err(WireFormatError::InvalidPath(
            "sub-path must start with '/' and be non-empty",
        ));
    }
    if sub_path
        .bytes()
        .any(|b| !(0x21..=0x7E).contains(&b) || matches!(b, b'\\' | b'?' | b'#'))
    {
        return Err(WireFormatError::InvalidPath(
            "sub-path contains disallowed character",
        ));
    }
    for segment in sub_path[1..].split('/') {
        if segment.is_empty() || segment == "." || segment == ".." {
            return Err(WireFormatError::InvalidPath(
                "sub-path contains empty or traversal segment",
            ));
        }
    }
    Ok(())
}

fn percent_encode_component(input: &str) -> String {
    const HEX: &[u8; 16] = b"0123456789ABCDEF";
    let mut out = String::with_capacity(input.len());
    for b in input.bytes() {
        if b.is_ascii_alphanumeric() || matches!(b, b'-' | b'.' | b'_' | b'~') {
            out.push(b as char);
        } else {
            out.push('%');
            out.push(HEX[(b >> 4) as usize] as char);
            out.push(HEX[(b & 0x0F) as usize] as char);
        }
    }
    out
}

fn truncate_utf8_preview(body: &[u8], max_chars: usize) -> String {
    let text = String::from_utf8_lossy(body);
    let mut chars = text.chars();
    let mut out = String::new();
    for _ in 0..max_chars {
        match chars.next() {
            Some(c) => out.push(c),
            None => return out,
        }
    }
    if chars.next().is_some() {
        out.push_str("...");
    }
    out
}

pub(crate) fn find_header_ci<'a>(headers: &'a [(String, String)], name: &str) -> Option<&'a str> {
    headers
        .iter()
        .find(|(k, _)| k.eq_ignore_ascii_case(name))
        .map(|(_, v)| v.as_str())
}

fn is_forbidden_request_header(name: &str) -> bool {
    name.eq_ignore_ascii_case("transfer-encoding")
        || name.eq_ignore_ascii_case("content-length")
        || name.eq_ignore_ascii_case("host")
        || name.eq_ignore_ascii_case("connection")
}
