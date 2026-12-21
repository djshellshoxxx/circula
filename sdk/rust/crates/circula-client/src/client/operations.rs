//! Network-scoped administrator operations. The server owns permission checks,
//! audit recording and lifecycle transitions. No operation downloads an export.

use super::{apply_pagination, CirculaClient};
use crate::{
    validate_path_segment, AdminMember, ApiResult, AuditEventView, ClientError, ClosureView,
    HttpMethod, IdempotencyKey, MemberRole, Page, PageCursor, SignedMinorWireAmount, Transport,
};
use serde::Deserialize;
use serde_json::json;

/// API-062 filters. Reuse the same filter when continuing a cursor.
#[derive(Default)]
pub struct AdminAuditFilter<'a> {
    /// Exact action.
    pub action: Option<&'a str>,
    /// Record identifier.
    pub target_id: Option<&'a str>,
    /// Actor identifier.
    pub actor_id: Option<&'a str>,
    /// RFC 3339 lower bound.
    pub from: Option<&'a str>,
    /// RFC 3339 upper bound.
    pub to: Option<&'a str>,
}

/// Historical credit evidence availability, independent of invariant findings.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum CoverageStatus {
    /// All required historical evidence is available.
    Complete,
    /// Some historical evidence is missing.
    Partial,
}

/// Credit limit evidence recorded by the consistency checker.
#[derive(Deserialize)]
pub struct HistoricalLimitCoverage {
    /// How much evidence is available.
    pub status: CoverageStatus,
    /// Non-system debits evaluated.
    pub checked_debits: u64,
    /// Witnessed system debits exempt from credit limits.
    pub system_debits: u64,
    /// Debits predating collection of historical evidence.
    pub legacy_unverified_debits: u64,
    /// Debits without usable forward evidence.
    pub unverifiable_debits: u64,
}

/// Execution state of the synchronous API-063 check.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum CheckStatus {
    /// The check finished. Inspect the separate integrity result.
    Complete,
}

/// Recorded ledger and audit consistency report. Findings are private.
#[derive(Deserialize)]
pub struct ConsistencyCheck {
    /// Check identifier.
    pub id: String,
    /// Execution status.
    pub status: CheckStatus,
    /// Whether integrity checks passed.
    pub ok: bool,
    /// Invariant findings.
    pub findings: Vec<String>,
    /// Observed ledger sequence.
    pub ledger_seq: i64,
    /// Number of audit events examined.
    pub audit_events: i64,
    /// RFC 3339 creation instant.
    pub created_at: String,
    /// Absent if coverage was not recorded.
    pub historical_limit_coverage: Option<HistoricalLimitCoverage>,
}

/// Read-only GOV-025 closure preview.
#[derive(Deserialize)]
pub struct ClosurePreview {
    /// Conditions preventing closure.
    pub blockers: Vec<String>,
    /// Member accounts retaining a balance, a warning only.
    pub non_zero_balances: u64,
    /// Members to notify.
    pub members: u64,
    /// Proposals subject to cancellation.
    pub open_proposals: u64,
    /// Existing schedule or completed closure, if any.
    pub closure: Option<ClosureView>,
}

/// Server-recomputed final export comparison. Erasure may change the digest.
#[derive(Deserialize)]
pub struct ClosureVerification {
    /// Export checkpoint format.
    pub checkpoint_version: u32,
    /// Original digest.
    pub stored_sha256: String,
    /// Digest recomputed by the server.
    pub recomputed_sha256: String,
    /// Server's comparison result.
    #[serde(rename = "match")]
    pub matches: bool,
    /// Ledger sequence at closure.
    pub ledger_seq: i64,
    /// Sum of ledger entries.
    pub entries_sum_minor: SignedMinorWireAmount,
    /// Aggregate account balance.
    pub balance_total_minor: SignedMinorWireAmount,
    /// Whether personal data has been erased.
    pub erased: bool,
}

fn required_reason(reason: &str) -> Result<&str, ClientError> {
    let trimmed = reason.trim();
    if trimmed.is_empty() || trimmed.chars().count() > 500 {
        return Err(ClientError::InvalidRequest(
            "reason must contain 1 to 500 characters".into(),
        ));
    }
    Ok(reason)
}

impl<T: Transport> CirculaClient<T> {
    /// Fetches one filtered administrator audit page. Use list_audit_events for the member feed.
    pub fn list_admin_audit_events(
        &self,
        filter: &AdminAuditFilter<'_>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AuditEventView>>, ClientError> {
        let mut builder = self.scoped_builder(HttpMethod::Get, "/admin/audit-events")?;
        for (name, value) in [
            ("action", filter.action),
            ("target_id", filter.target_id),
            ("actor_id", filter.actor_id),
            ("from", filter.from),
            ("to", filter.to),
        ] {
            if let Some(v) = value {
                if v.trim().is_empty() {
                    return Err(ClientError::InvalidRequest(
                        "empty audit filter would broaden the query".into(),
                    ));
                }
                builder = builder.query_param(name, v)?;
            }
        }
        self.execute(apply_pagination(builder, cursor, limit)?)
    }

    /// Runs and records a consistency check. Reuse the same key on retry.
    pub fn run_consistency_check(
        &self,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ConsistencyCheck>, ClientError> {
        self.execute(
            self.scoped_builder(HttpMethod::Post, "/admin/consistency-checks")?
                .require_idempotency_key()
                .idempotency_key(key),
        )
    }

    /// Reads a previous check while its result remains available on this server.
    pub fn get_consistency_check(
        &self,
        id: &str,
    ) -> Result<ApiResult<ConsistencyCheck>, ClientError> {
        self.execute(self.scoped_builder(
            HttpMethod::Get,
            &format!("/admin/consistency-checks/{}", validate_path_segment(id)?),
        )?)
    }

    /// Sets or clears a member default flag with an audit reason (FR-064).
    pub fn set_default_flag(
        &self,
        id: &str,
        flag: bool,
        reason: &str,
    ) -> Result<ApiResult<AdminMember>, ClientError> {
        self.execute(
            self.scoped_builder(
                HttpMethod::Put,
                &format!("/admin/members/{}/default-flag", validate_path_segment(id)?),
            )?
            .json_body(&json!({"default_flag":flag,"reason":required_reason(reason)?}))?,
        )
    }

    /// Assigns a network role subject to server authorization.
    pub fn grant_role(
        &self,
        id: &str,
        role: MemberRole,
    ) -> Result<ApiResult<AdminMember>, ClientError> {
        self.member_role(HttpMethod::Put, id, role)
    }

    /// Removes a network role subject to server authorization.
    pub fn revoke_role(
        &self,
        id: &str,
        role: MemberRole,
    ) -> Result<ApiResult<AdminMember>, ClientError> {
        self.member_role(HttpMethod::Delete, id, role)
    }

    fn member_role(
        &self,
        method: HttpMethod,
        id: &str,
        role: MemberRole,
    ) -> Result<ApiResult<AdminMember>, ClientError> {
        let role = match role {
            MemberRole::Admin => "admin",
            MemberRole::Reviewer => "reviewer",
        };
        self.execute(self.scoped_builder(
            method,
            &format!("/admin/members/{}/roles/{role}", validate_path_segment(id)?),
        )?)
    }

    /// Pauses trading under GOV-023.
    pub fn suspend_network(&self, reason: &str) -> Result<ApiResult<()>, ClientError> {
        self.network_action("/admin/network/suspend", reason)
    }

    /// Removes an administrator suspension. Platform restrictions still apply.
    pub fn resume_network(&self, reason: &str) -> Result<ApiResult<()>, ClientError> {
        self.network_action("/admin/network/resume", reason)
    }

    /// Reads closure blockers and the current schedule without changing it.
    pub fn preview_closure(&self) -> Result<ApiResult<ClosurePreview>, ClientError> {
        self.execute(self.scoped_builder(HttpMethod::Get, "/admin/network/closure")?)
    }

    /// Announces closure after 30 to 365 days. None selects the server default.
    pub fn schedule_closure(
        &self,
        reason: &str,
        notice_days: Option<u16>,
    ) -> Result<ApiResult<ClosureView>, ClientError> {
        let mut body = json!({"reason":required_reason(reason)?});
        if let Some(days) = notice_days {
            if !(30..=365).contains(&days) {
                return Err(ClientError::InvalidRequest(
                    "closure notice must be 30 to 365 days".into(),
                ));
            }
            body["notice_days"] = days.into();
        }
        self.execute(
            self.scoped_builder(HttpMethod::Post, "/admin/network/close")?
                .json_body(&body)?,
        )
    }

    /// Cancels a closure before its effective date.
    pub fn cancel_closure(&self, reason: &str) -> Result<ApiResult<()>, ClientError> {
        self.network_action("/admin/network/close/cancel", reason)
    }

    /// Requests a server-side checksum comparison without exporting ledger data.
    pub fn verify_closure_export(&self) -> Result<ApiResult<ClosureVerification>, ClientError> {
        self.execute(self.scoped_builder(HttpMethod::Post, "/admin/network/closure/verify")?)
    }

    fn network_action(&self, path: &str, reason: &str) -> Result<ApiResult<()>, ClientError> {
        self.execute_empty(
            self.scoped_builder(HttpMethod::Post, path)?
                .json_body(&json!({"reason":required_reason(reason)?}))?,
        )
    }
}
