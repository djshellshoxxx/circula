//! Network-scoped dispute workflows. The server enforces party, reviewer and
//! independence checks. Case text is intentionally excluded from debug output.

use super::{apply_pagination, CirculaClient};
use crate::{
    validate_path_segment, ApiResult, ClientError, HttpMethod, IdempotencyKey, MinorWireAmount,
    Page, PageCursor, TransactionView, Transport, WireFormatError,
};
use circula_core::{DisputeOutcome, DisputeStatus};
use serde::{de::DeserializeOwned, Deserialize, Serialize};

/// Why the party disputes a trade.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DisputeCategory {
    /// Missing delivery.
    NotDelivered,
    /// Quality concern.
    Quality,
    /// Incorrect trade amount.
    WrongAmount,
    /// No authorization.
    Unauthorised,
    /// Other reason.
    Other,
}

/// Submitted by a party to a completed trade.
#[derive(Serialize)]
pub struct OpenDisputeRequest {
    /// Trade being disputed.
    pub transaction_id: String,
    /// Category of complaint.
    pub category: DisputeCategory,
    /// Party's account of the dispute.
    pub statement: String,
}

/// Reviewer resolution. The server enforces remaining reversible capacity.
#[derive(Serialize)]
pub struct ResolveDisputeRequest {
    /// Canonical action. The unimplemented adjustment outcome is excluded.
    pub outcome: DisputeOutcome,
    /// Rationale for the decision.
    pub reason: String,
    /// Required for partial reversal, forbidden on dismissal.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub amount_minor: Option<MinorWireAmount>,
    /// Optional explicit early-decision waiver with its audited reason.
    #[serde(flatten, skip_serializing_if = "Option::is_none")]
    pub waiver: Option<ResponseWaiver>,
}

/// Explicit response waiver. Construct with [`ResponseWaiver::new`].
#[derive(Serialize)]
pub struct ResponseWaiver {
    waive_response: bool,
    waive_reason: String,
}

impl ResponseWaiver {
    /// Requests an early decision with an auditable rationale.
    pub fn new(reason: String) -> Self {
        Self {
            waive_response: true,
            waive_reason: reason,
        }
    }
}

/// Current dispute summary, including any posting still pending.
#[derive(Deserialize)]
pub struct DisputeView {
    /// Dispute identifier.
    pub id: String,
    /// Disputed trade.
    pub transaction_id: String,
    /// Opening member.
    pub opened_by: String,
    /// Type of complaint.
    pub category: DisputeCategory,
    /// Opening statement.
    pub statement: String,
    /// Current lifecycle state.
    pub status: DisputeStatus,
    /// Original decision, once made.
    pub outcome: Option<DisputeOutcome>,
    /// Decision amount. Check status before treating this as posted.
    pub reversal_amount_minor: MinorWireAmount,
    /// Assigned reviewer, if any.
    pub reviewer_id: Option<String>,
    /// Decision rationale.
    pub reason: String,
    /// Opening time.
    pub opened_at: String,
    /// Decision time.
    pub decided_at: Option<String>,
}

/// Dispute detail returned to an authorized caller.
#[derive(Deserialize)]
pub struct DisputeDetail {
    /// Case summary.
    #[serde(flatten)]
    pub dispute: DisputeView,
    /// Trade under dispute.
    pub transaction: TransactionView,
    /// Payer's display name.
    pub payer_display_name: String,
    /// Payee's display name.
    pub payee_display_name: String,
    /// Ordered case history.
    pub events: Vec<DisputeEvent>,
    /// Counterparty response, if submitted.
    pub response: Option<DisputeResponse>,
    /// Single re-review, if requested.
    pub re_review: Option<ReReview>,
    /// Deadline in force at opening.
    pub response_deadline: String,
    /// Reviewer target time.
    pub decision_target: String,
    /// A missed deadline alone does not decide a case.
    pub response_overdue: bool,
    /// Whether the decision target has passed.
    pub decision_overdue: bool,
    /// Optional capability link. The client never follows it automatically.
    pub transaction_reports_url: Option<String>,
}

/// Single case transition.
#[derive(Deserialize)]
pub struct DisputeEvent {
    /// Action name.
    pub action: String,
    /// Decision if present.
    pub outcome: Option<DisputeOutcome>,
    /// Acting member.
    pub actor_id: String,
    /// Time of action.
    pub occurred_at: String,
}

/// Reviewer-safe projection. No reporter identity, notes or handling metadata.
#[derive(Deserialize)]
pub struct DisputeReport {
    /// Report identifier.
    pub id: String,
    /// Report category.
    pub category: String,
    /// Handling status.
    pub status: String,
}

/// Counterparty statement.
#[derive(Deserialize)]
pub struct DisputeResponse {
    /// Response identifier.
    pub id: String,
    /// Responding member.
    pub responder_member_id: String,
    /// Response content.
    pub response: String,
    /// Submission instant.
    pub submitted_at: String,
}

/// Stage of the single re-review.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ReReviewStatus {
    /// Awaiting decision.
    Requested,
    /// Decision returned.
    Decided,
}

/// Choices on re-review.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ReReviewOutcome {
    /// Existing decision stands.
    Confirmed,
    /// Full reversal.
    Upheld,
    /// Partial reversal.
    PartiallyUpheld,
}

/// Reviewer request for deciding a re-review.
#[derive(Serialize)]
pub struct ReReviewDecision {
    /// Re-review outcome.
    pub outcome: ReReviewOutcome,
    /// Decision rationale.
    pub reason: String,
    /// Required for partial reversal, forbidden for confirmation.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub amount_minor: Option<MinorWireAmount>,
}

/// Re-review record, including the decision once made.
#[derive(Deserialize)]
pub struct ReReview {
    /// Re-review identifier.
    pub id: String,
    /// Requesting member.
    pub requested_by: String,
    /// Reason for the request.
    pub reason: String,
    /// Request time.
    pub requested_at: String,
    /// Re-review stage.
    pub status: ReReviewStatus,
    /// Independent reviewer.
    pub reviewer_id: Option<String>,
    /// Decision, if any.
    pub outcome: Option<ReReviewOutcome>,
    /// Reversal amount in minor units.
    pub reversal_amount_minor: MinorWireAmount,
    /// Decision rationale.
    pub decision_reason: String,
    /// Decision time.
    pub decided_at: Option<String>,
}

fn check_amount(
    amount: Option<MinorWireAmount>,
    partial: bool,
    no_reversal: bool,
) -> Result<(), ClientError> {
    if amount == Some(MinorWireAmount::ZERO)
        || (partial && amount.is_none())
        || (no_reversal && amount.is_some())
    {
        return Err(WireFormatError::InvalidAmount("dispute reversal amount must be positive, present for partial reversal and absent without reversal").into());
    }
    Ok(())
}

impl<T: Transport> CirculaClient<T> {
    /// Lists cases visible to the caller. Reuse the same filters with each cursor.
    pub fn list_disputes(
        &self,
        statuses: &[DisputeStatus],
        transaction_id: Option<&str>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<DisputeView>>, ClientError> {
        let mut builder = self.scoped_builder(HttpMethod::Get, "/disputes")?;
        if !statuses.is_empty() {
            let values = statuses
                .iter()
                .map(|s| s.as_str())
                .collect::<Vec<_>>()
                .join(",");
            builder = builder.query_param("status", &values)?;
        }
        if let Some(id) = transaction_id {
            builder = builder.query_param("transaction_id", validate_path_segment(id)?)?;
        }
        self.execute(apply_pagination(builder, cursor, limit)?)
    }

    /// Gets case history, deadlines and any response or re-review.
    pub fn get_dispute(&self, id: &str) -> Result<ApiResult<DisputeDetail>, ClientError> {
        self.execute(self.scoped_builder(
            HttpMethod::Get,
            &format!("/disputes/{}", validate_path_segment(id)?),
        )?)
    }

    /// Explicitly retrieves the redacted reports for a single case.
    pub fn list_dispute_reports(
        &self,
        id: &str,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<DisputeReport>>, ClientError> {
        self.page(
            &format!("/disputes/{}/reports", validate_path_segment(id)?),
            cursor,
            limit,
        )
    }

    /// Opens a dispute using a caller-provided replay key.
    pub fn open_dispute(
        &self,
        req: &OpenDisputeRequest,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<DisputeView>, ClientError> {
        self.post_keyed("/disputes", req, key)
    }

    /// Starts independent review.
    pub fn review_dispute(&self, id: &str) -> Result<ApiResult<DisputeView>, ClientError> {
        self.dispute_action(id, "review")
    }

    /// Withdraws the caller's open dispute.
    pub fn withdraw_dispute(&self, id: &str) -> Result<ApiResult<DisputeView>, ClientError> {
        self.dispute_action(id, "withdraw")
    }

    /// Requests posting of an already decided reversal.
    pub fn retry_dispute_posting(&self, id: &str) -> Result<ApiResult<DisputeView>, ClientError> {
        self.dispute_action(id, "retry-posting")
    }

    /// Responds as the other party.
    pub fn respond_dispute(
        &self,
        id: &str,
        response: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<DisputeResponse>, ClientError> {
        self.post_keyed(
            &format!("/disputes/{}/response", validate_path_segment(id)?),
            &serde_json::json!({"response":response}),
            key,
        )
    }

    /// Resolves a case. Inspect the returned state for pending posting.
    pub fn resolve_dispute(
        &self,
        id: &str,
        req: &ResolveDisputeRequest,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<DisputeView>, ClientError> {
        check_amount(
            req.amount_minor,
            req.outcome == DisputeOutcome::PartiallyUpheld,
            req.outcome == DisputeOutcome::Dismissed,
        )?;
        self.post_keyed(
            &format!("/disputes/{}/resolve", validate_path_segment(id)?),
            req,
            key,
        )
    }

    /// Requests re-review of a decision.
    pub fn request_re_review(
        &self,
        id: &str,
        reason: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ReReview>, ClientError> {
        self.post_keyed(
            &format!("/disputes/{}/re-review", validate_path_segment(id)?),
            &serde_json::json!({"reason":reason}),
            key,
        )
    }

    /// Decides a re-review independently of the first decision.
    pub fn decide_re_review(
        &self,
        id: &str,
        req: &ReReviewDecision,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ReReview>, ClientError> {
        check_amount(
            req.amount_minor,
            req.outcome == ReReviewOutcome::PartiallyUpheld,
            req.outcome == ReReviewOutcome::Confirmed,
        )?;
        self.post_keyed(
            &format!(
                "/disputes/{}/re-review/decision",
                validate_path_segment(id)?
            ),
            req,
            key,
        )
    }

    fn dispute_action(
        &self,
        id: &str,
        action: &str,
    ) -> Result<ApiResult<DisputeView>, ClientError> {
        self.execute(self.scoped_builder(
            HttpMethod::Post,
            &format!("/disputes/{}/{action}", validate_path_segment(id)?),
        )?)
    }

    fn post_keyed<R: DeserializeOwned>(
        &self,
        path: &str,
        request: &impl Serialize,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<R>, ClientError> {
        self.execute(
            self.scoped_builder(HttpMethod::Post, path)?
                .require_idempotency_key()
                .idempotency_key(key)
                .json_body(request)?,
        )
    }
}
