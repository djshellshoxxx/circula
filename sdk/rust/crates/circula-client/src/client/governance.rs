//! GOV-016 challenges and the member side of GOV-021. Operator actions
//! remain CLI-only. Case text is omitted from debug output.

use super::{apply_pagination, CirculaClient};
use crate::{
    validate_path_segment, ApiResult, AuditEventView, ClientError, HttpMethod, IdempotencyKey,
    Page, PageCursor, Transport,
};
use serde::{Deserialize, Serialize};

/// Kind of challenged administrative decision.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ChallengeKind {
    /// Removal or suspension of the caller.
    Removal,
    /// Change to the caller's credit limit.
    CreditLimit,
    /// Removal of the caller's listing.
    ListingRemoval,
}

/// New challenge. Only a listing challenge carries a subject identifier.
#[derive(Serialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum OpenChallengeRequest {
    /// Challenge removal or suspension.
    Removal {
        /// Member's grounds.
        reason: String,
    },
    /// Challenge the latest limit change.
    CreditLimit {
        /// Member's grounds.
        reason: String,
    },
    /// Challenge a specific listing removal.
    ListingRemoval {
        /// Listing identifier.
        subject_id: String,
        /// Member's grounds.
        reason: String,
    },
}

/// State of a member challenge.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ChallengeStatus {
    /// Awaiting a decision.
    Requested,
    /// Reviewer has decided.
    Decided,
}

/// Reviewer's finding.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum ChallengeOutcome {
    /// Challenge upheld.
    Upheld,
    /// Challenge rejected.
    Rejected,
}

/// Independent reviewer decision.
#[derive(Serialize)]
pub struct ChallengeDecision {
    /// Reviewer's finding.
    pub outcome: ChallengeOutcome,
    /// Rationale, sent as `reason` on this endpoint.
    pub reason: String,
}

/// A caller-visible challenge and any recorded decision.
#[derive(Deserialize)]
pub struct ChallengeView {
    /// Challenge identifier.
    pub id: String,
    /// Challenging member.
    pub member_id: String,
    /// Original decision category.
    pub kind: ChallengeKind,
    /// Listing identifier for listing challenges.
    pub subject_id: Option<String>,
    /// Member's grounds.
    pub reason: String,
    /// Review state.
    pub status: ChallengeStatus,
    /// Reviewer's finding.
    pub outcome: Option<ChallengeOutcome>,
    /// Deciding member.
    pub decided_by: Option<String>,
    /// Reviewer's rationale, empty until decided.
    pub rationale: String,
    /// Creation timestamp.
    pub created_at: String,
    /// Decision timestamp.
    pub decided_at: Option<String>,
}

/// Administrator recovery stages reported to members.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AdminRecoveryStatus {
    /// Awaiting the first approval.
    Requested,
    /// First approval recorded.
    Approved,
    /// Member objections are open.
    ObjectionPeriod,
    /// Stopped by an objection.
    Objected,
    /// Appointment finalized.
    Applied,
    /// Operator refused the request.
    Refused,
    /// Deadline elapsed.
    Expired,
    /// Another request was applied.
    Superseded,
}

/// Member-facing recovery record. The server determines objection eligibility.
#[derive(Deserialize)]
pub struct AdminRecoveryRequest {
    /// Recovery request identifier.
    pub id: String,
    /// Member who requested appointment.
    pub requester_member_id: String,
    /// Current stage.
    pub status: AdminRecoveryStatus,
    /// Submission timestamp.
    pub requested_at: String,
    /// Expiration timestamp.
    pub expires_at: String,
    /// First approval timestamp.
    pub first_approved_at: Option<String>,
    /// Objection deadline.
    pub objection_ends_at: Option<String>,
    /// Closure timestamp.
    pub closed_at: Option<String>,
    /// Whether the current member submitted the request.
    pub mine: bool,
    /// Whether the current member may object.
    pub can_object: bool,
}

impl<T: Transport> CirculaClient<T> {
    /// Open a challenge in the selected network.
    pub fn open_challenge(
        &self,
        request: &OpenChallengeRequest,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ChallengeView>, ClientError> {
        self.post_keyed("/challenges", request, key)
    }

    /// List caller-visible challenges, optionally filtered by status.
    pub fn list_challenges(
        &self,
        status: Option<ChallengeStatus>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<ChallengeView>>, ClientError> {
        let mut req = self.scoped_builder(HttpMethod::Get, "/challenges")?;
        if let Some(status) = status {
            req = req.query_param(
                "status",
                match status {
                    ChallengeStatus::Requested => "requested",
                    ChallengeStatus::Decided => "decided",
                },
            )?;
        }
        self.execute(apply_pagination(req, cursor, limit)?)
    }

    /// Submit a decision for a challenge. The server checks reviewer independence.
    pub fn decide_challenge(
        &self,
        id: &str,
        decision: &ChallengeDecision,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ChallengeView>, ClientError> {
        let path = format!("/challenges/{}/decision", validate_path_segment(id)?);
        self.post_keyed(&path, decision, key)
    }

    /// List administrator recovery requests visible to the current member.
    pub fn list_admin_recovery_requests(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AdminRecoveryRequest>>, ClientError> {
        self.page("/admin-recovery/requests", cursor, limit)
    }

    /// List the recovery audit feed reduced to the member view.
    pub fn list_admin_recovery_events(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AuditEventView>>, ClientError> {
        self.page("/admin-recovery/events", cursor, limit)
    }

    /// Request appointment in a network without an administrator.
    /// Requires a session transport that supplies the cookie and X-CSRF-Token.
    pub fn request_admin_recovery(
        &self,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdminRecoveryRequest>, ClientError> {
        self.recovery_action("/admin-recovery/requests", key)
    }

    /// Object during the objection period. The transport must supply the
    /// session cookie and X-CSRF-Token. Bearer clients are refused locally.
    pub fn object_admin_recovery(
        &self,
        id: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdminRecoveryRequest>, ClientError> {
        let path = format!(
            "/admin-recovery/requests/{}/objection",
            validate_path_segment(id)?
        );
        self.recovery_action(&path, key)
    }

    fn recovery_action(
        &self,
        path: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdminRecoveryRequest>, ClientError> {
        if self.bearer_token.is_some() {
            return Err(ClientError::InvalidRequest(
                "administrator recovery requires a session and CSRF protection".into(),
            ));
        }
        self.execute(
            self.scoped_builder(HttpMethod::Post, path)?
                .require_idempotency_key()
                .idempotency_key(key),
        )
    }
}
