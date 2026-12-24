//! RFC 9457 Problem Details, canonical CPS-017 error catalog, and client error types.
//!
//! Matches `docs/protocols/CPS-017-interoperability-versioning.md` §3,
//! `internal/domain/errors.go`, `internal/domain/terms.go`,
//! `internal/domain/audit_dualcontrol.go`, `internal/domain/audit_recovery.go`,
//! `internal/domain/audit_mfa.go`, and `internal/api/respond.go`.

use core::fmt;
use core::str::FromStr;

use serde::{Deserialize, Deserializer, Serialize, Serializer};

/// RFC 9457 problem JSON media type.
pub const PROBLEM_CONTENT_TYPE: &str = "application/problem+json";

/// URI prefix for every canonical Circula problem `type` identifier.
pub const PROBLEM_TYPE_PREFIX: &str = "urn:circula:problem:";

/// Machine-readable error code emitted in RFC 9457 `problem+json` responses (CPS-017 §3.1).
///
/// Includes:
/// - All **19 HTTP-mapped domain error codes** (`internal/api/respond.go` `codeStatus` + `internal-error`).
/// - All **14 API adapter error codes** emitted at the HTTP boundary.
/// - `MemberHasOpenBalance` (reserved in spec/titles, not emitted as built).
/// - `MfaRequired` (domain-only, not mapped in HTTP `codeStatus`).
/// - `Unknown(String)` for forward compatibility with future additive codes (`API-074`).
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum ErrorCode {
    // --- 19 HTTP-mapped domain error codes ---
    /// `idempotency-key-required` (HTTP 400, `domain.CodeKeyRequired`).
    IdempotencyKeyRequired,
    /// `unauthenticated` (HTTP 401, `domain.CodeUnauthenticated`).
    Unauthenticated,
    /// `forbidden` (HTTP 403, `domain.CodeForbidden`).
    Forbidden,
    /// `approval-required` (HTTP 403, `domain.CodeApprovalRequired`).
    ApprovalRequired,
    /// `password-change-required` (HTTP 403, `domain.CodePasswordChangeRequired`).
    PasswordChangeRequired,
    /// `not-found` (HTTP 404, `domain.CodeNotFound`).
    NotFound,
    /// `invalid-transaction-state` (HTTP 409, `domain.CodeInvalidState`).
    InvalidTransactionState,
    /// `conflict` (HTTP 409, `domain.CodeConflict`).
    Conflict,
    /// `blocked` (HTTP 409, `domain.CodeBlocked`).
    Blocked,
    /// `terms-acceptance-required` (HTTP 409, `domain.CodeTermsRequired`).
    TermsAcceptanceRequired,
    /// `validation-failed` (HTTP 422, `domain.CodeValidation`).
    ValidationFailed,
    /// `insufficient-available-credit` (HTTP 422, `domain.CodeInsufficientCredit`).
    InsufficientAvailableCredit,
    /// `amount-exceeds-policy` (HTTP 422, `domain.CodeAmountExceeds`).
    AmountExceedsPolicy,
    /// `counterparty-not-active` (HTTP 422, `domain.CodeCounterpartyInact`).
    CounterpartyNotActive,
    /// `idempotency-key-reused` (HTTP 422, `domain.CodeKeyReused`).
    IdempotencyKeyReused,
    /// `network-frozen` (HTTP 423, `domain.CodeNetworkFrozen`).
    NetworkFrozen,
    /// `rate-limited` (HTTP 429, `domain.CodeRateLimited`).
    RateLimited,
    /// `internal-error` (HTTP 500, `domain.CodeInternal`).
    InternalError,
    /// `unavailable` (HTTP 503, `domain.CodeUnavailable`).
    Unavailable,

    // --- 14 HTTP API adapter error codes ---
    /// `invalid-body` (HTTP 400).
    InvalidBody,
    /// `invalid-query` (HTTP 400).
    InvalidQuery,
    /// `invalid-cursor` (HTTP 400).
    InvalidCursor,
    /// `credentials-in-query` (HTTP 400).
    CredentialsInQuery,
    /// `invalid-header` (HTTP 400).
    InvalidHeader,
    /// `network-required` (HTTP 400).
    NetworkRequired,
    /// `csrf-invalid` (HTTP 403).
    CsrfInvalid,
    /// `method-not-allowed` (HTTP 405).
    MethodNotAllowed,
    /// `idempotency-request-in-progress` (HTTP 409).
    IdempotencyRequestInProgress,
    /// `precondition-failed` (HTTP 412).
    PreconditionFailed,
    /// `payload-too-large` (HTTP 413).
    PayloadTooLarge,
    /// `unsupported-media-type` (HTTP 415).
    UnsupportedMediaType,
    /// `precondition-required` (HTTP 428).
    PreconditionRequired,
    /// `not-implemented` (HTTP 501).
    NotImplemented,

    // --- Reserved / domain-only codes ---
    /// `member-has-open-balance` (HTTP 409, reserved in CPS-017, not emitted as built).
    MemberHasOpenBalance,
    /// `mfa-required` (domain-only, not mapped in HTTP `codeStatus`).
    MfaRequired,

    // --- Forward-compatible fallback ---
    /// Unknown future error code preserved verbatim per `API-074`.
    Unknown(String),
}

/// All 19 HTTP-mapped domain error codes in CPS-017 §3.1 / `internal/api/respond.go` order.
pub const ALL_DOMAIN_ERROR_CODES: [ErrorCode; 19] = [
    ErrorCode::IdempotencyKeyRequired,
    ErrorCode::Unauthenticated,
    ErrorCode::Forbidden,
    ErrorCode::ApprovalRequired,
    ErrorCode::PasswordChangeRequired,
    ErrorCode::NotFound,
    ErrorCode::InvalidTransactionState,
    ErrorCode::Conflict,
    ErrorCode::Blocked,
    ErrorCode::TermsAcceptanceRequired,
    ErrorCode::ValidationFailed,
    ErrorCode::InsufficientAvailableCredit,
    ErrorCode::AmountExceedsPolicy,
    ErrorCode::CounterpartyNotActive,
    ErrorCode::IdempotencyKeyReused,
    ErrorCode::NetworkFrozen,
    ErrorCode::RateLimited,
    ErrorCode::InternalError,
    ErrorCode::Unavailable,
];

/// All 35 canonical error codes defined in CPS-017 §3.1 and `docs/api/openapi.yaml`.
pub const ALL_CANONICAL_ERROR_CODES: [ErrorCode; 35] = [
    ErrorCode::IdempotencyKeyRequired,
    ErrorCode::Unauthenticated,
    ErrorCode::Forbidden,
    ErrorCode::ApprovalRequired,
    ErrorCode::PasswordChangeRequired,
    ErrorCode::NotFound,
    ErrorCode::InvalidTransactionState,
    ErrorCode::Conflict,
    ErrorCode::Blocked,
    ErrorCode::TermsAcceptanceRequired,
    ErrorCode::ValidationFailed,
    ErrorCode::InsufficientAvailableCredit,
    ErrorCode::AmountExceedsPolicy,
    ErrorCode::CounterpartyNotActive,
    ErrorCode::IdempotencyKeyReused,
    ErrorCode::NetworkFrozen,
    ErrorCode::RateLimited,
    ErrorCode::InternalError,
    ErrorCode::Unavailable,
    ErrorCode::InvalidBody,
    ErrorCode::InvalidQuery,
    ErrorCode::InvalidCursor,
    ErrorCode::CredentialsInQuery,
    ErrorCode::InvalidHeader,
    ErrorCode::NetworkRequired,
    ErrorCode::CsrfInvalid,
    ErrorCode::MethodNotAllowed,
    ErrorCode::IdempotencyRequestInProgress,
    ErrorCode::PreconditionFailed,
    ErrorCode::PayloadTooLarge,
    ErrorCode::UnsupportedMediaType,
    ErrorCode::PreconditionRequired,
    ErrorCode::NotImplemented,
    ErrorCode::MemberHasOpenBalance,
    ErrorCode::MfaRequired,
];

impl ErrorCode {
    /// Returns the canonical kebab-case wire string for this error code.
    pub fn as_str(&self) -> &str {
        match self {
            Self::IdempotencyKeyRequired => "idempotency-key-required",
            Self::Unauthenticated => "unauthenticated",
            Self::Forbidden => "forbidden",
            Self::ApprovalRequired => "approval-required",
            Self::PasswordChangeRequired => "password-change-required",
            Self::NotFound => "not-found",
            Self::InvalidTransactionState => "invalid-transaction-state",
            Self::Conflict => "conflict",
            Self::Blocked => "blocked",
            Self::TermsAcceptanceRequired => "terms-acceptance-required",
            Self::ValidationFailed => "validation-failed",
            Self::InsufficientAvailableCredit => "insufficient-available-credit",
            Self::AmountExceedsPolicy => "amount-exceeds-policy",
            Self::CounterpartyNotActive => "counterparty-not-active",
            Self::IdempotencyKeyReused => "idempotency-key-reused",
            Self::NetworkFrozen => "network-frozen",
            Self::RateLimited => "rate-limited",
            Self::InternalError => "internal-error",
            Self::Unavailable => "unavailable",
            Self::InvalidBody => "invalid-body",
            Self::InvalidQuery => "invalid-query",
            Self::InvalidCursor => "invalid-cursor",
            Self::CredentialsInQuery => "credentials-in-query",
            Self::InvalidHeader => "invalid-header",
            Self::NetworkRequired => "network-required",
            Self::CsrfInvalid => "csrf-invalid",
            Self::MethodNotAllowed => "method-not-allowed",
            Self::IdempotencyRequestInProgress => "idempotency-request-in-progress",
            Self::PreconditionFailed => "precondition-failed",
            Self::PayloadTooLarge => "payload-too-large",
            Self::UnsupportedMediaType => "unsupported-media-type",
            Self::PreconditionRequired => "precondition-required",
            Self::NotImplemented => "not-implemented",
            Self::MemberHasOpenBalance => "member-has-open-balance",
            Self::MfaRequired => "mfa-required",
            Self::Unknown(s) => s.as_str(),
        }
    }

    /// Parses a wire error code string, preserving unrecognized values in [`Self::Unknown`].
    pub fn from_wire_code(s: &str) -> Self {
        match s {
            "idempotency-key-required" => Self::IdempotencyKeyRequired,
            "unauthenticated" => Self::Unauthenticated,
            "forbidden" => Self::Forbidden,
            "approval-required" => Self::ApprovalRequired,
            "password-change-required" => Self::PasswordChangeRequired,
            "not-found" => Self::NotFound,
            "invalid-transaction-state" => Self::InvalidTransactionState,
            "conflict" => Self::Conflict,
            "blocked" => Self::Blocked,
            "terms-acceptance-required" => Self::TermsAcceptanceRequired,
            "validation-failed" => Self::ValidationFailed,
            "insufficient-available-credit" => Self::InsufficientAvailableCredit,
            "amount-exceeds-policy" => Self::AmountExceedsPolicy,
            "counterparty-not-active" => Self::CounterpartyNotActive,
            "idempotency-key-reused" => Self::IdempotencyKeyReused,
            "network-frozen" => Self::NetworkFrozen,
            "rate-limited" => Self::RateLimited,
            "internal-error" => Self::InternalError,
            "unavailable" => Self::Unavailable,
            "invalid-body" => Self::InvalidBody,
            "invalid-query" => Self::InvalidQuery,
            "invalid-cursor" => Self::InvalidCursor,
            "credentials-in-query" => Self::CredentialsInQuery,
            "invalid-header" => Self::InvalidHeader,
            "network-required" => Self::NetworkRequired,
            "csrf-invalid" => Self::CsrfInvalid,
            "method-not-allowed" => Self::MethodNotAllowed,
            "idempotency-request-in-progress" => Self::IdempotencyRequestInProgress,
            "precondition-failed" => Self::PreconditionFailed,
            "payload-too-large" => Self::PayloadTooLarge,
            "unsupported-media-type" => Self::UnsupportedMediaType,
            "precondition-required" => Self::PreconditionRequired,
            "not-implemented" => Self::NotImplemented,
            "member-has-open-balance" => Self::MemberHasOpenBalance,
            "mfa-required" => Self::MfaRequired,
            other => Self::Unknown(other.to_owned()),
        }
    }

    /// Returns the RFC 9457 `type` URI (`urn:circula:problem:<code>`).
    pub fn problem_type_uri(&self) -> String {
        format!("{PROBLEM_TYPE_PREFIX}{}", self.as_str())
    }

    /// Returns the normative HTTP status code for this error per CPS-017 §3.1.
    ///
    /// Returns `None` for domain-only [`Self::MfaRequired`] and unrecognized [`Self::Unknown`] codes.
    pub fn default_http_status(&self) -> Option<u16> {
        match self {
            Self::InvalidBody
            | Self::InvalidQuery
            | Self::InvalidCursor
            | Self::CredentialsInQuery
            | Self::IdempotencyKeyRequired
            | Self::InvalidHeader
            | Self::NetworkRequired => Some(400),
            Self::Unauthenticated => Some(401),
            Self::Forbidden
            | Self::CsrfInvalid
            | Self::ApprovalRequired
            | Self::PasswordChangeRequired => Some(403),
            Self::NotFound => Some(404),
            Self::MethodNotAllowed => Some(405),
            Self::InvalidTransactionState
            | Self::IdempotencyRequestInProgress
            | Self::Conflict
            | Self::Blocked
            | Self::TermsAcceptanceRequired
            | Self::MemberHasOpenBalance => Some(409),
            Self::PreconditionFailed => Some(412),
            Self::PayloadTooLarge => Some(413),
            Self::UnsupportedMediaType => Some(415),
            Self::ValidationFailed
            | Self::InsufficientAvailableCredit
            | Self::AmountExceedsPolicy
            | Self::CounterpartyNotActive
            | Self::IdempotencyKeyReused => Some(422),
            Self::NetworkFrozen => Some(423),
            Self::PreconditionRequired => Some(428),
            Self::RateLimited => Some(429),
            Self::InternalError => Some(500),
            Self::NotImplemented => Some(501),
            Self::Unavailable => Some(503),
            Self::MfaRequired | Self::Unknown(_) => None,
        }
    }

    /// Reports whether this is one of the 19 HTTP-mapped domain error codes.
    pub fn is_domain_code(&self) -> bool {
        matches!(
            self,
            Self::IdempotencyKeyRequired
                | Self::Unauthenticated
                | Self::Forbidden
                | Self::ApprovalRequired
                | Self::PasswordChangeRequired
                | Self::NotFound
                | Self::InvalidTransactionState
                | Self::Conflict
                | Self::Blocked
                | Self::TermsAcceptanceRequired
                | Self::ValidationFailed
                | Self::InsufficientAvailableCredit
                | Self::AmountExceedsPolicy
                | Self::CounterpartyNotActive
                | Self::IdempotencyKeyReused
                | Self::NetworkFrozen
                | Self::RateLimited
                | Self::InternalError
                | Self::Unavailable
        )
    }

    /// Reports whether retrying the exact same request (with the same `Idempotency-Key`
    /// for writes, honoring `Retry-After` backoff) is safe per CPS-017 §3.1.
    pub fn is_retryable_unchanged(&self) -> bool {
        matches!(
            self,
            Self::IdempotencyRequestInProgress | Self::RateLimited | Self::Unavailable
        )
    }
}

impl fmt::Display for ErrorCode {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for ErrorCode {
    type Err = core::convert::Infallible;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Ok(Self::from_wire_code(s))
    }
}

impl Serialize for ErrorCode {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(self.as_str())
    }
}

impl<'de> Deserialize<'de> for ErrorCode {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let s = String::deserialize(deserializer)?;
        Ok(Self::from_wire_code(&s))
    }
}

/// Field-level validation error entry inside [`ProblemDetails::errors`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct FieldProblem {
    /// RFC 6901 JSON Pointer identifying the offending field (e.g. `"/amount_minor"`).
    pub pointer: String,
    /// Field-level machine-readable code (e.g. `"invalid-amount"`).
    pub code: String,
    /// Human-readable validation explanation.
    pub detail: String,
}

/// RFC 9457 Problem Details payload returned on every `/api/v1` error response (CPS-017 §3).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ProblemDetails {
    /// Problem URI (`urn:circula:problem:<code>`).
    #[serde(rename = "type")]
    pub problem_type: String,
    /// Short stable English summary.
    pub title: String,
    /// HTTP status code echoed in the problem document.
    pub status: u16,
    /// Human-readable detail without secrets or stack traces.
    pub detail: String,
    /// Redacted request path.
    pub instance: String,
    /// Stable machine-readable Circula error code.
    pub code: ErrorCode,
    /// Request correlation identifier matching `X-Request-Id`.
    pub request_id: String,
    /// Optional field-level validation failures (`422 validation-failed`).
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub errors: Vec<FieldProblem>,
    /// Optional blocking reasons (`409 blocked`).
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub blockers: Vec<String>,
    /// Optional current entity status (`409 invalid-transaction-state`).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub current_status: Option<String>,
    /// Optional `Retry-After` HTTP response header value (not serialized in body).
    #[serde(skip)]
    pub retry_after: Option<String>,
}

impl ProblemDetails {
    /// Parses an `application/problem+json` body without HTTP header metadata.
    pub fn from_json_bytes(body: &[u8]) -> Result<Self, ClientError> {
        serde_json::from_slice::<Self>(body)
            .map_err(|e| ClientError::InvalidResponse(format!("invalid problem+json body: {e}")))
    }

    /// Parses an `application/problem+json` body and attaches `Retry-After` / fallback
    /// `X-Request-Id` metadata from the HTTP response headers.
    pub fn from_http_response(
        http_status: u16,
        headers: &[(String, String)],
        body: &[u8],
    ) -> Result<Self, ClientError> {
        let mut problem = Self::from_json_bytes(body)?;
        if problem.status == 0 {
            problem.status = http_status;
        }
        if problem.request_id.is_empty() {
            if let Some(rid) = find_header_ci(headers, "x-request-id") {
                problem.request_id = rid.to_owned();
            }
        }
        if let Some(retry_after) = find_header_ci(headers, "retry-after") {
            let trimmed = retry_after.trim();
            if !trimmed.is_empty() {
                problem.retry_after = Some(trimmed.to_owned());
            }
        }
        Ok(problem)
    }

    /// Reports whether the problem represents a transient retryable error.
    ///
    /// Unknown codes fall back to the HTTP status (429 or 503), per CPS-017 §1.1.
    pub fn is_retryable(&self) -> bool {
        match self.code {
            ErrorCode::Unknown(_) => matches!(self.status, 429 | 503),
            _ => self.code.is_retryable_unchanged(),
        }
    }
}

impl fmt::Display for ProblemDetails {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "HTTP {} {} ({}): {}",
            self.status,
            printable(self.code.as_str()),
            printable(&self.title),
            printable(&self.detail)
        )?;
        if !self.request_id.is_empty() {
            write!(f, " [request_id={}]", printable(&self.request_id))?;
        }
        Ok(())
    }
}

/// Errors raised locally when validating or formatting CPS-017 wire values.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum WireFormatError {
    /// Monetary string was empty, non-ASCII, contained invalid characters, or was not a JSON string.
    InvalidAmount(&'static str),
    /// Monetary string or integer was negative where unsigned minor units are required.
    NegativeAmount,
    /// Monetary string contained forbidden leading zeros (e.g. `"01"`, `"00"`).
    LeadingZero,
    /// Monetary string exceeded the 19-digit unsigned (or 20-char signed) limit.
    AmountTooLong,
    /// Monetary string did not fit in `i64`.
    AmountOverflow,
    /// `Idempotency-Key` was empty, longer than 255 bytes, or outside printable ASCII `0x20..=0x7E`.
    InvalidIdempotencyKey(&'static str),
    /// `ETag` / `If-Match` value was not a valid strong quoted entity-tag (`"..."`).
    InvalidEtag(&'static str),
    /// Pagination cursor was empty, exceeded 4096 bytes, or contained control characters.
    InvalidCursor(&'static str),
    /// Bearer token was empty or contained whitespace/control characters.
    InvalidToken(&'static str),
    /// Network identifier/slug was empty, oversized, or contained invalid characters.
    InvalidNetwork(&'static str),
    /// Request path or path segment contained traversal, separators, or unsafe characters.
    InvalidPath(&'static str),
    /// HTTP header name or value contained CR/LF, NUL, or invalid characters.
    InvalidHeaderValue(&'static str),
    /// Query parameter name or value was invalid (e.g. credential parameter in query string).
    InvalidQueryParam(&'static str),
    /// Unknown trade direction token.
    InvalidTradeDirection(String),
    /// Malformed RFC 6901 JSON Pointer escape sequence.
    InvalidJsonPointer(&'static str),
    /// Pagination `limit` was outside `1..=100`.
    InvalidLimit(u16),
    /// Endpoint base URL was invalid or malformed.
    InvalidUrl(&'static str),
}

impl fmt::Display for WireFormatError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidAmount(msg) => write!(f, "invalid minor-unit amount: {msg}"),
            Self::NegativeAmount => write!(f, "minor-unit amount must not be negative"),
            Self::LeadingZero => write!(f, "leading zeros are not allowed in minor-unit amounts"),
            Self::AmountTooLong => write!(f, "minor-unit amount exceeds maximum wire length"),
            Self::AmountOverflow => write!(f, "minor-unit amount overflows signed 64-bit integer"),
            Self::InvalidIdempotencyKey(msg) => write!(f, "invalid idempotency key: {msg}"),
            Self::InvalidEtag(msg) => write!(f, "invalid strong ETag: {msg}"),
            Self::InvalidCursor(msg) => write!(f, "invalid page cursor: {msg}"),
            Self::InvalidToken(msg) => write!(f, "invalid bearer token: {msg}"),
            Self::InvalidNetwork(msg) => write!(f, "invalid network identifier: {msg}"),
            Self::InvalidPath(msg) => write!(f, "invalid request path: {msg}"),
            Self::InvalidHeaderValue(msg) => write!(f, "invalid HTTP header: {msg}"),
            Self::InvalidQueryParam(msg) => write!(f, "invalid query parameter: {msg}"),
            Self::InvalidTradeDirection(raw) => write!(f, "invalid trade direction: {raw:?}"),
            Self::InvalidJsonPointer(msg) => write!(f, "invalid RFC 6901 JSON pointer: {msg}"),
            Self::InvalidLimit(limit) => {
                write!(f, "invalid page limit {limit}: must be in 1..=100")
            }
            Self::InvalidUrl(msg) => write!(f, "invalid base URL: {msg}"),
        }
    }
}

impl std::error::Error for WireFormatError {}

/// Top-level error returned by [`crate::CirculaClient`] and HTTP request/response helpers.
#[derive(Clone, PartialEq, Eq)]
pub enum ClientError {
    /// Server returned a structured RFC 9457 `application/problem+json` response.
    Problem(Box<ProblemDetails>),
    /// Server returned a non-2xx HTTP status without `application/problem+json`.
    UnexpectedStatus {
        /// HTTP status code.
        status: u16,
        /// Truncated UTF-8 preview of the response body.
        body_preview: String,
        /// Optional `X-Request-Id` response header.
        request_id: Option<String>,
    },
    /// Transport I/O or protocol framing failure.
    Transport(String),
    /// Plaintext [`crate::Http1Transport`] refused an `https://` URL.
    TlsUnsupported(String),
    /// Server returned malformed JSON, missing expected fields, or invalid framing.
    InvalidResponse(String),
    /// Failed to serialize a request body.
    Serialization(String),
    /// Caller supplied an invalid request configuration (such as a forbidden hop-by-hop header).
    InvalidRequest(String),
    /// Caller supplied an invalid CPS-017 wire value, path segment, or header.
    WireFormat(WireFormatError),
}

impl ClientError {
    /// Returns the parsed RFC 9457 problem document if this is [`Self::Problem`].
    pub fn problem(&self) -> Option<&ProblemDetails> {
        match self {
            Self::Problem(p) => Some(p.as_ref()),
            _ => None,
        }
    }

    /// Returns the canonical [`ErrorCode`] if this is [`Self::Problem`].
    pub fn error_code(&self) -> Option<&ErrorCode> {
        self.problem().map(|p| &p.code)
    }

    /// Reports whether retrying the exact same request (preserving `Idempotency-Key`
    /// on writes and respecting `Retry-After`) is safe.
    pub fn is_retryable(&self) -> bool {
        match self {
            Self::Problem(p) => p.is_retryable(),
            _ => false,
        }
    }
}

impl From<ProblemDetails> for ClientError {
    fn from(problem: ProblemDetails) -> Self {
        Self::Problem(Box::new(problem))
    }
}

impl From<WireFormatError> for ClientError {
    fn from(err: WireFormatError) -> Self {
        Self::WireFormat(err)
    }
}

impl fmt::Debug for ClientError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        // Avoid exposing the raw fallback body in logs and panic diagnostics.
        fmt::Display::fmt(self, f)
    }
}

impl fmt::Display for ClientError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Problem(problem) => fmt::Display::fmt(problem, f),
            Self::UnexpectedStatus {
                status, request_id, ..
            } => {
                write!(f, "unexpected HTTP status {status}")?;
                if let Some(rid) = request_id {
                    write!(f, " [request_id={}]", printable(rid))?;
                }
                Ok(())
            }
            Self::Transport(msg) => write!(f, "transport error: {msg}"),
            Self::TlsUnsupported(msg) => write!(f, "TLS not supported: {msg}"),
            Self::InvalidResponse(msg) => {
                write!(f, "invalid server response: {}", printable(msg))
            }
            Self::Serialization(msg) => write!(f, "request serialization error: {msg}"),
            Self::InvalidRequest(msg) => write!(f, "invalid request: {msg}"),
            Self::WireFormat(err) => fmt::Display::fmt(err, f),
        }
    }
}

impl std::error::Error for ClientError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::WireFormat(err) => Some(err),
            _ => None,
        }
    }
}

/// Escapes control characters so server text cannot forge log lines.
fn printable(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    for c in text.chars() {
        if c.is_control() {
            out.extend(c.escape_default());
        } else {
            out.push(c);
        }
    }
    out
}

fn find_header_ci<'a>(headers: &'a [(String, String)], name: &str) -> Option<&'a str> {
    headers
        .iter()
        .find(|(k, _)| k.eq_ignore_ascii_case(name))
        .map(|(_, v)| v.as_str())
}
