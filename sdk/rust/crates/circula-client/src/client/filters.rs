//! Optional API filters. Reuse the same filters when following a page cursor.

use super::{apply_pagination, CirculaClient};
use crate::{
    parse_api_response, validate_path_segment, ApiResult, AuditEventView, ClientError, HttpMethod,
    IdempotencyKey, ListingKind, ListingView, Page, PageCursor, StrongEtag, TransactionView,
    Transport, WireFormatError,
};
use circula_core::TxStatus;

/// Listing directory search options.
///
/// The optional `min_price_minor` and `max_price_minor` bounds target E13-capable servers
/// supporting `/api/v1/listings` price filtering; leave both `None` when targeting older
/// servers.
#[derive(Default)]
pub struct ListingFilter<'a> {
    /// Offers or requests only.
    pub kind: Option<ListingKind>,
    /// Free text up to 200 UTF-8 bytes.
    pub query: Option<&'a str>,
    /// Restrict results to the given owner.
    pub member_id: Option<&'a str>,
    /// Optional inclusive minimum price in minor units (`>= 0`, E13 servers).
    pub min_price_minor: Option<i64>,
    /// Optional inclusive maximum price in minor units (`>= 0`, E13 servers).
    pub max_price_minor: Option<i64>,
}

/// The caller's role in the transfer.
#[derive(Clone, Copy)]
pub enum TransactionRole {
    /// The debited member.
    Payer,
    /// The credited member.
    Payee,
}

/// Transaction history filters.
#[derive(Default)]
pub struct TransactionFilter<'a> {
    /// Any listed persisted status. Empty selects all.
    pub statuses: &'a [TxStatus],
    /// Restrict by the caller's role.
    pub role: Option<TransactionRole>,
}

/// Member-visible audit filters. The server enforces visibility.
#[derive(Default)]
pub struct AuditFilter<'a> {
    /// Event action.
    pub action: Option<&'a str>,
    /// Lower time bound in RFC 3339 format.
    pub from: Option<&'a str>,
    /// Upper time bound in RFC 3339 format.
    pub to: Option<&'a str>,
}

impl<T: Transport> CirculaClient<T> {
    /// Search the listing directory (API-046).
    pub fn list_listings_filtered(
        &self,
        filter: ListingFilter<'_>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<ListingView>>, ClientError> {
        let mut req = self.scoped_builder(HttpMethod::Get, "/listings")?;
        if let Some(kind) = filter.kind {
            req = req.query_param(
                "kind",
                match kind {
                    ListingKind::Offer => "offer",
                    ListingKind::Request => "request",
                },
            )?;
        }
        if let Some(q) = filter.query {
            if q.len() > 200 {
                return Err(ClientError::InvalidRequest(
                    "listing query exceeds 200 bytes".into(),
                ));
            }
            req = req.query_param("q", q)?;
        }
        if let Some(id) = filter.member_id {
            req = req.query_param("member_id", validate_path_segment(id)?)?;
        }
        if let Some(min) = filter.min_price_minor {
            if min < 0 {
                return Err(WireFormatError::NegativeAmount.into());
            }
            req = req.query_param("min_price_minor", &min.to_string())?;
        }
        if let Some(max) = filter.max_price_minor {
            if max < 0 {
                return Err(WireFormatError::NegativeAmount.into());
            }
            if let Some(min) = filter.min_price_minor {
                if max < min {
                    return Err(ClientError::InvalidRequest(
                        "max_price_minor must not be below min_price_minor".into(),
                    ));
                }
            }
            req = req.query_param("max_price_minor", &max.to_string())?;
        }
        self.execute(apply_pagination(req, cursor, limit)?)
    }

    /// Filter the caller's transaction history (API-049).
    pub fn list_transactions_filtered(
        &self,
        filter: TransactionFilter<'_>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<TransactionView>>, ClientError> {
        let mut req = self.scoped_builder(HttpMethod::Get, "/transactions")?;
        if filter.statuses.contains(&TxStatus::Accepted) {
            return Err(ClientError::InvalidRequest(
                "accepted is a transient status".into(),
            ));
        }
        if !filter.statuses.is_empty() {
            let statuses = filter
                .statuses
                .iter()
                .map(|s| s.as_str())
                .collect::<Vec<_>>()
                .join(",");
            req = req.query_param("status", &statuses)?;
        }
        if let Some(role) = filter.role {
            req = req.query_param(
                "role",
                match role {
                    TransactionRole::Payer => "payer",
                    TransactionRole::Payee => "payee",
                },
            )?;
        }
        self.execute(apply_pagination(req, cursor, limit)?)
    }

    /// Filter the member-scoped audit feed by action and time interval.
    pub fn list_audit_events_filtered(
        &self,
        filter: AuditFilter<'_>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AuditEventView>>, ClientError> {
        let mut req = self.scoped_builder(HttpMethod::Get, "/audit-events")?;
        for (name, value) in [
            ("action", filter.action),
            ("from", filter.from),
            ("to", filter.to),
        ] {
            if let Some(value) = value {
                if value.trim().is_empty() {
                    return Err(ClientError::InvalidRequest("empty audit filter".into()));
                }
                req = req.query_param(name, value)?;
            }
        }
        self.execute(apply_pagination(req, cursor, limit)?)
    }

    /// Supply the reason required for administrative cancellation (API-053).
    pub fn cancel_transaction_with_reason(
        &self,
        id: &str,
        reason: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<TransactionView>, ClientError> {
        if reason.trim().is_empty() {
            return Err(ClientError::InvalidRequest(
                "cancellation reason required".into(),
            ));
        }
        let path = format!("/transactions/{}/cancel", validate_path_segment(id)?);
        let req = self
            .scoped_builder(HttpMethod::Post, &path)?
            .require_idempotency_key()
            .idempotency_key(key);
        self.execute(req.json_body(&serde_json::json!({"reason":reason}))?)
    }

    /// Revalidate a cached listing using its strong ETag. A matching HTTP 304
    /// returns no data and preserves the response metadata.
    pub fn get_listing_if_changed(
        &self,
        id: &str,
        cached: &StrongEtag,
    ) -> Result<ApiResult<Option<ListingView>>, ClientError> {
        let path = format!("/listings/{}", validate_path_segment(id)?);
        let req = self
            .scoped_builder(HttpMethod::Get, &path)?
            .header("If-None-Match", cached.as_str())?
            .build()?;
        let resp = self.transport.send(&req)?;
        if resp.status == 304 {
            if !resp.body.is_empty() || resp.etag().map(str::trim) != Some(cached.as_str()) {
                return Err(ClientError::InvalidResponse(
                    "expected empty HTTP 304 with matching listing ETag".into(),
                ));
            }
            return Ok(ApiResult {
                data: None,
                etag: Some(cached.clone()),
                request_id: resp.request_id().map(str::to_owned),
                idempotent_replayed: resp.idempotent_replayed(),
                location: resp.trimmed_header("location"),
                deprecation: resp.trimmed_header("deprecation"),
                sunset: resp.trimmed_header("sunset"),
            });
        }
        let result = parse_api_response::<ListingView>(resp)?;
        Ok(ApiResult {
            data: Some(result.data),
            etag: result.etag,
            request_id: result.request_id,
            idempotent_replayed: result.idempotent_replayed,
            location: result.location,
            deprecation: result.deprecation,
            sunset: result.sunset,
        })
    }
}
