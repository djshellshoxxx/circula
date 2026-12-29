//! Typed, transport-agnostic `/api/v1` client SDK for the Circula protocol (CPS-017).
//!
//! # Design
//!
//! - Zero floating-point monetary wire encoding (`MinorWireAmount` / `SignedMinorWireAmount`).
//! - Zero async or TLS dependency bloat: supply any [`Transport`] implementation in production
//!   (or use [`Http1Transport`] for loopback/private plain-HTTP development testing).
//! - Strict RFC 9457 `application/problem+json` decoding covering all 19 HTTP-mapped domain
//!   error codes plus all 14 API adapter codes, reserved codes, and forward-compatible
//!   [`ErrorCode::Unknown`].
//! - Redacted `Debug` and `ZeroizeOnDrop` for [`BearerToken`] credentials.

#![forbid(unsafe_code)]
#![warn(missing_docs)]

pub mod client;
pub mod error;
pub mod paging;
pub mod request;
pub mod retry;
pub mod transport;
pub mod types;
pub mod vocab;

pub use client::admin::{
    AdminMember, AdminPolicy, CreditLimitRequest, DepartureRule, InvitationCreated,
    InvitationToken, MemberAction, MemberFilter, PolicyLogEntry, PolicyPatch, PolicyResponse,
    RemovalReason, RemoveMemberRequest, Terms, TermsState,
};
pub use client::community::{
    ActivitySignal, AdminReport, Announcement, CreateAnnouncementRequest, FileReportRequest,
    MarkedCount, Notification, ReportCategory, ReportReceipt, ReportStatus, ReportTarget,
    SignalKind, SignalOutcome, SignalStatus, UnreadCount,
};
pub use client::disputes::{
    DisputeCategory, DisputeDetail, DisputeEvent, DisputeReport, DisputeResponse, DisputeView,
    OpenDisputeRequest, ReReview, ReReviewDecision, ReReviewOutcome, ReReviewStatus,
    ResolveDisputeRequest, ResponseWaiver,
};
pub use client::exports::{ExportArchive, ExportFormat, ExportJob, ExportScope};
pub use client::governance::{
    AdminRecoveryRequest, AdminRecoveryStatus, ChallengeDecision, ChallengeKind, ChallengeOutcome,
    ChallengeStatus, ChallengeView, OpenChallengeRequest,
};
pub use client::identity::{
    ChangePasswordRequest, CreateTokenRequest, DepartureResult, DepartureSettlement,
    SessionSelector, SessionView, TimeZoneView, TokenCreated, TokenScope, TokenView,
};
pub use client::operations::{
    AdminAuditFilter, CheckStatus, ClosurePreview, ClosureVerification, ConsistencyCheck,
    CoverageStatus, HistoricalLimitCoverage,
};
pub use client::{CirculaClient, DEFAULT_USER_AGENT};
pub use error::{
    ClientError, ErrorCode, FieldProblem, ProblemDetails, WireFormatError,
    ALL_CANONICAL_ERROR_CODES, ALL_DOMAIN_ERROR_CODES, PROBLEM_CONTENT_TYPE, PROBLEM_TYPE_PREFIX,
};
pub use paging::{collect_all, pages, Pages};
pub use request::{
    parse_api_response, parse_empty_response, validate_path_segment, ApiResult, HttpMethod,
    HttpRequest, HttpResponse, RequestBuilder, API_V1_PREFIX, MAX_PAGE_LIMIT,
    MAX_REQUEST_BODY_BYTES,
};
pub use retry::RetryPolicy;
pub use transport::{
    Http1Transport, Transport, DEFAULT_CONNECT_TIMEOUT, DEFAULT_IO_TIMEOUT,
    DEFAULT_MAX_RESPONSE_BYTES,
};
pub use types::{
    AccountEntry, AuditEventView, BalanceDirection, BalanceResponse, BearerToken,
    ClosureExportView, ClosureView, CreateListingRequest, CreateTransactionRequest, HealthResponse,
    HistoricalBalance, IdempotencyKey, JoinMode, ListingKind, ListingStatus, ListingView,
    MemberRole, MemberView, MembershipView, MinorWireAmount, NetworkId, NetworkPolicyView,
    NetworkStatus, Page, PageCursor, PatchListingRequest, ProfileView, SignedMinorWireAmount,
    StrongEtag, SuspensionView, TradeDirection, TransactionAcceptResponse, TransactionActor,
    TransactionDetail, TransactionEvent, TransactionView, MAX_IDEMPOTENCY_KEY_LEN,
    MAX_NETWORK_ID_LEN, MAX_PAGE_CURSOR_LEN, MAX_UNSIGNED_MINOR_LEN,
};
pub use vocab::{
    escape_json_pointer_token, parse_service_trade_direction, parse_trade_direction,
    service_field_to_api_pointer, trade_direction_to_service, trade_direction_to_wire,
    unescape_json_pointer_token,
};

pub use client::adjustments::{
    AdjustmentDirection, AdjustmentRequest, AdjustmentResult, AdjustmentStatus, PendingAdjustment,
    ReversalRequest,
};
