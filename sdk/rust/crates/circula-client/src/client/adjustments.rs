//! API-056, API-057 and SEC-011. Authority and approval thresholds are
//! resolved by the service. Administrative reasons are excluded from Debug.

use super::{apply_pagination, CirculaClient};
use crate::{
    parse_api_response, validate_path_segment, ApiResult, ClientError, HttpMethod, IdempotencyKey,
    MinorWireAmount, Page, PageCursor, RequestBuilder, TransactionView, Transport, WireFormatError,
};
use circula_core::{TxKind, TxStatus, MAX_POLICY_AMOUNT};
use serde::{Deserialize, Serialize};

const ADJUSTMENTS: &str = "/admin/adjustments";

/// Effect on the member's balance, offset by the system account.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum AdjustmentDirection {
    /// Increase the balance.
    Credit,
    /// Decrease the balance, subject to the member's credit limit.
    Debit,
}

/// State of a dual-control request.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum AdjustmentStatus {
    /// Awaiting a different administrator.
    Pending,
    /// Approved and posted.
    Approved,
    /// Refused by an administrator.
    Rejected,
    /// Approval period elapsed.
    Expired,
    /// Withdrawn by the proposer.
    Cancelled,
}

impl AdjustmentStatus {
    /// Canonical status query value.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Pending => "pending",
            Self::Approved => "approved",
            Self::Rejected => "rejected",
            Self::Expired => "expired",
            Self::Cancelled => "cancelled",
        }
    }
}

/// Adjustment against the network system account.
#[derive(Serialize)]
pub struct AdjustmentRequest {
    /// Member to adjust.
    pub member_id: String,
    /// Effect on the member.
    pub direction: AdjustmentDirection,
    /// Strictly positive minor units up to the policy bound.
    pub amount_minor: MinorWireAmount,
    /// Required audit reason.
    pub reason: String,
    /// Optional context only. This does not reverse a transaction.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub related_transaction_id: Option<String>,
}

/// Compensating transaction request.
#[derive(Serialize)]
pub struct ReversalRequest {
    /// Required audit reason.
    pub reason: String,
    /// Omit for the full remaining amount. Explicit zero is invalid.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub amount_minor: Option<MinorWireAmount>,
}

/// A dual-control request, including its current decision, if any.
#[derive(Deserialize)]
pub struct PendingAdjustment {
    /// Request ID, distinct from the resulting transaction ID.
    pub id: String,
    /// Member being adjusted.
    pub member_id: String,
    /// Administrator requesting the adjustment.
    pub proposer_member_id: String,
    /// Effect on the member.
    pub direction: AdjustmentDirection,
    /// Requested minor units.
    #[serde(deserialize_with = "read_adjustment_amount")]
    pub amount_minor: MinorWireAmount,
    /// Recorded reason.
    pub reason: String,
    /// Current request state.
    pub status: AdjustmentStatus,
    /// UTC creation timestamp.
    pub created_at: String,
    /// UTC approval deadline.
    pub expires_at: String,
    /// Deciding administrator, if present.
    pub decided_by_member_id: Option<String>,
    /// UTC decision timestamp.
    pub decided_at: Option<String>,
    /// Optional immutable context.
    pub related_transaction_id: Option<String>,
    /// Resulting posted transaction, if approved.
    pub transaction_id: Option<String>,
}

/// The response status determines whether creation returned a posting or a request.
pub enum AdjustmentResult {
    /// HTTP 201, a posted adjustment.
    Posted(TransactionView),
    /// HTTP 202, an approval request. A durable replay can return its later state.
    Request(PendingAdjustment),
}

fn check_adjustment_amount(amount: MinorWireAmount) -> Result<(), WireFormatError> {
    if !amount.is_positive() || amount.value() > MAX_POLICY_AMOUNT {
        return Err(WireFormatError::InvalidAmount(
            "adjustments require 1 through 2^50 minor units",
        ));
    }
    Ok(())
}

fn read_adjustment_amount<'de, D: serde::Deserializer<'de>>(
    d: D,
) -> Result<MinorWireAmount, D::Error> {
    let amount = MinorWireAmount::deserialize(d)?;
    check_adjustment_amount(amount).map_err(serde::de::Error::custom)?;
    Ok(amount)
}

fn check_reason(reason: &str) -> Result<(), ClientError> {
    if reason.trim().is_empty() || reason.trim().chars().count() > 500 {
        return Err(ClientError::InvalidRequest(
            "reason must be nonblank and at most 500 characters".into(),
        ));
    }
    Ok(())
}

fn posted(tx: &TransactionView, kind: TxKind) -> Result<(), ClientError> {
    if tx.kind != kind
        || !matches!(tx.status, TxStatus::Completed | TxStatus::Reversed)
        || !tx.amount_minor.is_positive()
        || !matches!(tx.posted_ledger_seq, Some(1..))
        || tx.completed_at.is_none()
    {
        return Err(ClientError::InvalidResponse(
            "expected a posted administrator transaction".into(),
        ));
    }
    Ok(())
}

fn wrap<T>(
    result: ApiResult<T>,
    f: impl FnOnce(T) -> AdjustmentResult,
) -> ApiResult<AdjustmentResult> {
    ApiResult {
        data: f(result.data),
        etag: result.etag,
        idempotent_replayed: result.idempotent_replayed,
        request_id: result.request_id,
        location: result.location,
        deprecation: result.deprecation,
        sunset: result.sunset,
    }
}

impl<T: Transport> CirculaClient<T> {
    /// Creates an adjustment or records a request for independent approval.
    pub fn create_adjustment(
        &self,
        req: &AdjustmentRequest,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdjustmentResult>, ClientError> {
        validate_path_segment(&req.member_id)?;
        if let Some(id) = &req.related_transaction_id {
            validate_path_segment(id)?;
        }
        check_adjustment_amount(req.amount_minor)?;
        check_reason(&req.reason)?;
        let request = self
            .scoped_builder(HttpMethod::Post, ADJUSTMENTS)?
            .require_idempotency_key()
            .idempotency_key(key)
            .json_body(req)?
            .build()?;
        let response = self.transport.send(&request)?;
        if response.status == 202 {
            return Ok(wrap(
                parse_api_response(response)?,
                AdjustmentResult::Request,
            ));
        }
        let status = response.status;
        let result = parse_api_response(response)?;
        if status != 201 {
            return Err(ClientError::InvalidResponse(
                "expected 201 or 202 for adjustment creation".into(),
            ));
        }
        posted(&result.data, TxKind::Adjustment)?;
        Ok(wrap(result, AdjustmentResult::Posted))
    }

    /// Lists approval requests and their decisions, optionally filtered by state.
    pub fn list_pending_adjustments(
        &self,
        status: Option<AdjustmentStatus>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<PendingAdjustment>>, ClientError> {
        let mut builder = self.scoped_builder(HttpMethod::Get, ADJUSTMENTS)?;
        if let Some(status) = status {
            builder = builder.query_param("status", status.as_str())?;
        }
        self.execute(apply_pagination(builder, cursor, limit)?)
    }

    /// Retrieves the current state of an adjustment request.
    pub fn get_pending_adjustment(
        &self,
        id: &str,
    ) -> Result<ApiResult<PendingAdjustment>, ClientError> {
        let path = format!("{ADJUSTMENTS}/{}", validate_path_segment(id)?);
        self.execute(self.scoped_builder(HttpMethod::Get, &path)?)
    }

    fn adjustment_action(&self, id: &str, action: &str) -> Result<RequestBuilder, ClientError> {
        let path = format!("{ADJUSTMENTS}/{}/{action}", validate_path_segment(id)?);
        self.scoped_builder(HttpMethod::Post, &path)
    }

    /// Approves and posts an adjustment as a second administrator.
    pub fn approve_adjustment(&self, id: &str) -> Result<ApiResult<TransactionView>, ClientError> {
        let result = self.execute(self.adjustment_action(id, "approve")?)?;
        posted(&result.data, TxKind::Adjustment)?;
        Ok(result)
    }

    /// Rejects another administrator's request.
    pub fn reject_adjustment(&self, id: &str) -> Result<ApiResult<PendingAdjustment>, ClientError> {
        self.execute(self.adjustment_action(id, "reject")?)
    }

    /// Withdraws the caller's own request.
    pub fn cancel_adjustment(&self, id: &str) -> Result<ApiResult<PendingAdjustment>, ClientError> {
        self.execute(self.adjustment_action(id, "cancel")?)
    }

    /// Posts a full or partial administrative reversal of a completed transaction.
    pub fn reverse_transaction(
        &self,
        id: &str,
        req: &ReversalRequest,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<TransactionView>, ClientError> {
        check_reason(&req.reason)?;
        if req.amount_minor.is_some_and(MinorWireAmount::is_zero) {
            return Err(WireFormatError::InvalidAmount(
                "explicit reversal amount must be positive",
            )
            .into());
        }
        let path = format!(
            "/admin/transactions/{}/reversal",
            validate_path_segment(id)?
        );
        let result = self.execute(
            self.scoped_builder(HttpMethod::Post, &path)?
                .require_idempotency_key()
                .idempotency_key(key)
                .json_body(req)?,
        )?;
        posted(&result.data, TxKind::Reversal)?;
        if result.data.original_transaction_id.as_deref() != Some(id) {
            return Err(ClientError::InvalidResponse(
                "reversal refers to another transaction".into(),
            ));
        }
        Ok(result)
    }
}
