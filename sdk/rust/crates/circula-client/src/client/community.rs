//! Network-scoped reports, signals, notifications and announcements.
//! Public content and private case text are data. No links are followed and
//! no message, report or activity record implements Debug or Serialize.

use super::{apply_pagination, CirculaClient};
use crate::{
    validate_path_segment, ApiResult, ClientError, HttpMethod, IdempotencyKey, Page, PageCursor,
    Transport,
};
use serde::{Deserialize, Serialize};
use serde_json::json;

/// Object being reported under FR-024.
#[derive(Debug, Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ReportTarget {
    /// Marketplace listing.
    Listing,
    /// Other member.
    Member,
    /// Trade involving the caller.
    Transaction,
}

/// Moderation category.
#[derive(Debug, Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ReportCategory {
    /// Unsolicited content.
    Spam,
    /// Suspected fraud.
    Scam,
    /// Inappropriate content.
    Inappropriate,
    /// Abusive behavior.
    Harassment,
    /// Other concern.
    Other,
}

/// Report queue state.
#[derive(Debug, Clone, Copy, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ReportStatus {
    /// Awaiting review.
    Open,
    /// Handling complete.
    Handled,
}

/// Submit a report. Context is optional for a member or listing.
#[derive(Serialize)]
pub struct FileReportRequest {
    /// Kind of reported object.
    pub target_type: ReportTarget,
    /// ID of the reported object.
    pub target_id: String,
    /// Report category.
    pub category: ReportCategory,
    /// Optional explanation, at most 500 trimmed characters.
    pub description: String,
    /// Existing dispute providing case context, if applicable.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub dispute_id: Option<String>,
}

/// Filing receipt deliberately omits reporter identity and handling notes.
#[derive(Deserialize)]
pub struct ReportReceipt {
    /// Report identifier.
    pub id: String,
    /// Current workflow status.
    pub status: ReportStatus,
    /// Filing time.
    pub created_at: String,
}

/// Private administrator queue item. For independent dispute reviewers use
/// [`CirculaClient::list_dispute_reports`] instead.
#[derive(Deserialize)]
pub struct AdminReport {
    /// Receipt metadata.
    #[serde(flatten)]
    pub receipt: ReportReceipt,
    /// Object type.
    pub target_type: ReportTarget,
    /// Object ID.
    pub target_id: String,
    /// Human-readable label when available.
    pub target_label: Option<String>,
    /// Report category.
    pub category: ReportCategory,
    /// Reported concern.
    pub description: String,
    /// Reporting member.
    pub reporter_member_id: String,
    /// Reporting member's name if available.
    pub reporter_display_name: Option<String>,
    /// Related dispute for member or listing reports.
    pub dispute_id: Option<String>,
    /// Administrator who handled the report.
    pub handled_by: Option<String>,
    /// Handling time.
    pub handled_at: Option<String>,
    /// Private handling rationale.
    pub handling_note: String,
}

/// Pattern under review.
#[derive(Debug, Clone, Copy, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum SignalKind {
    /// Activity concentrated in a short period.
    Velocity,
    /// Repeated reciprocal transactions.
    Reciprocal,
}

/// Signal queue state.
#[derive(Debug, Clone, Copy, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum SignalStatus {
    /// Awaiting review.
    Open,
    /// A decision was recorded.
    Resolved,
}

/// Review disposition. Recording this never sanctions a member automatically.
#[derive(Debug, Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "kebab-case")]
pub enum SignalOutcome {
    /// No further action.
    NoAction,
    /// Separate action taken.
    ActionTaken,
}

/// Private SEC-026 record for an authorized independent reviewer.
#[derive(Deserialize)]
pub struct ActivitySignal {
    /// Signal identifier.
    pub id: String,
    /// Pattern that triggered review.
    pub kind: SignalKind,
    /// Member under review.
    pub member_id: String,
    /// Display name of that member.
    pub member_display_name: String,
    /// Other member for a reciprocal signal.
    pub other_member_id: Option<String>,
    /// Other member's name when available.
    pub other_member_display_name: Option<String>,
    /// Events observed.
    pub observed_count: u64,
    /// Configured event threshold.
    pub threshold: u64,
    /// Counting window in minutes.
    pub window_minutes: u64,
    /// Fixed period start.
    pub period_start: String,
    /// Fixed period end.
    pub period_end: String,
    /// Detection timestamp.
    pub raised_at: String,
    /// Queue state.
    pub status: SignalStatus,
    /// Decision time.
    pub resolved_at: Option<String>,
    /// Reviewer ID.
    pub resolved_by: Option<String>,
    /// Reviewer display name.
    pub resolved_by_display_name: Option<String>,
    /// Recorded disposition.
    pub outcome: Option<SignalOutcome>,
    /// Reason for the decision.
    pub resolution_reason: Option<String>,
}

/// Personal inbox entry.
#[derive(Deserialize)]
pub struct Notification {
    /// Notification identifier.
    pub id: String,
    /// Server-defined event type.
    pub kind: String,
    /// Inbox title.
    pub title: String,
    /// Message text.
    pub body: String,
    /// Optional network-relative path, empty when absent.
    pub link: String,
    /// Whether previously read.
    pub read: bool,
    /// Delivery time.
    pub created_at: String,
    /// Read time, if read.
    pub read_at: Option<String>,
}

/// Inbox count.
#[derive(Deserialize)]
pub struct UnreadCount {
    /// Number of unread messages.
    pub unread: u64,
}

/// Result of an idempotent read acknowledgement.
#[derive(Deserialize)]
pub struct MarkedCount {
    /// Newly marked messages.
    pub marked: u64,
}

/// Network announcement, including scheduled publications visible to administrators.
#[derive(Deserialize)]
pub struct Announcement {
    /// Announcement identifier.
    pub id: String,
    /// Announcement title.
    pub title: String,
    /// Announcement content.
    pub body: String,
    /// Publication time.
    pub published_at: String,
    /// Effective time.
    pub effective_at: String,
    /// Earlier announcement superseded by this one.
    pub supersedes_id: Option<String>,
}

/// Publish or schedule a network announcement (API-064).
#[derive(Serialize)]
pub struct CreateAnnouncementRequest {
    /// Display title.
    pub title: String,
    /// Message text.
    pub body: String,
    /// Optional RFC 3339 effective time.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub effective_at: Option<String>,
    /// Optional announcement being superseded.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub supersedes_id: Option<String>,
}

fn check_note(note: &str, required: bool) -> Result<(), ClientError> {
    let text = note.trim();
    if (required && text.is_empty()) || text.chars().count() > 500 {
        return Err(ClientError::InvalidRequest(
            "invalid note or resolution reason".into(),
        ));
    }
    Ok(())
}

impl<T: Transport> CirculaClient<T> {
    /// File a report. Receipt contains no private review data.
    pub fn file_report(
        &self,
        req: &FileReportRequest,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ReportReceipt>, ClientError> {
        check_note(&req.description, false)?;
        if req.target_type == ReportTarget::Transaction && req.dispute_id.is_some() {
            return Err(ClientError::InvalidRequest(
                "transaction reports cannot specify dispute_id".into(),
            ));
        }
        self.post_keyed("/reports", req, key)
    }

    /// Administrator-only report queue. Keep the same status when following a cursor.
    pub fn list_admin_reports(
        &self,
        status: Option<ReportStatus>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AdminReport>>, ClientError> {
        let mut builder = self.scoped_builder(HttpMethod::Get, "/admin/reports")?;
        if let Some(status) = status {
            builder = builder.query_param(
                "status",
                match status {
                    ReportStatus::Open => "open",
                    ReportStatus::Handled => "handled",
                },
            )?;
        }
        self.execute(apply_pagination(builder, cursor, limit)?)
    }

    /// Mark a report handled as an administrator. The note is audited.
    pub fn handle_report(
        &self,
        id: &str,
        note: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdminReport>, ClientError> {
        check_note(note, false)?;
        self.post_keyed(
            &format!("/admin/reports/{}/handle", validate_path_segment(id)?),
            &json!({"note":note}),
            key,
        )
    }

    /// Request only the signals visible to this reviewer.
    pub fn list_activity_signals(
        &self,
        kind: Option<SignalKind>,
        status: Option<SignalStatus>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<ActivitySignal>>, ClientError> {
        let mut builder = self.scoped_builder(HttpMethod::Get, "/activity-signals")?;
        if let Some(kind) = kind {
            builder = builder.query_param(
                "kind",
                match kind {
                    SignalKind::Velocity => "velocity",
                    SignalKind::Reciprocal => "reciprocal",
                },
            )?;
        }
        if let Some(status) = status {
            builder = builder.query_param(
                "status",
                match status {
                    SignalStatus::Open => "open",
                    SignalStatus::Resolved => "resolved",
                },
            )?;
        }
        self.execute(apply_pagination(builder, cursor, limit)?)
    }

    /// Resolve one signal with a mandatory decision reason.
    pub fn resolve_activity_signal(
        &self,
        id: &str,
        outcome: SignalOutcome,
        reason: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<ActivitySignal>, ClientError> {
        check_note(reason, true)?;
        self.post_keyed(
            &format!("/activity-signals/{}/resolve", validate_path_segment(id)?),
            &json!({"outcome":outcome,"reason":reason}),
            key,
        )
    }

    /// Personal inbox. Reuse the unread filter with each continuation cursor.
    pub fn list_notifications(
        &self,
        unread_only: bool,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<Notification>>, ClientError> {
        let builder = self
            .scoped_builder(HttpMethod::Get, "/notifications")?
            .query_param("unread", if unread_only { "true" } else { "false" })?;
        self.execute(apply_pagination(builder, cursor, limit)?)
    }

    /// Count unread notifications without fetching their contents.
    pub fn unread_count(&self) -> Result<ApiResult<UnreadCount>, ClientError> {
        self.execute(self.scoped_builder(HttpMethod::Get, "/notifications/unread-count")?)
    }

    /// Mark one to 200 specified notifications read. Empty input is refused.
    pub fn mark_notifications_read(
        &self,
        ids: &[&str],
    ) -> Result<ApiResult<MarkedCount>, ClientError> {
        if !(1..=200).contains(&ids.len()) || ids.iter().any(|id| id.trim().is_empty()) {
            return Err(ClientError::InvalidRequest(
                "supply 1 to 200 notification IDs".into(),
            ));
        }
        self.execute(
            self.scoped_builder(HttpMethod::Post, "/notifications/read")?
                .json_body(&json!({"ids":ids}))?,
        )
    }

    /// Explicitly mark the entire inbox read.
    pub fn mark_all_notifications_read(&self) -> Result<ApiResult<MarkedCount>, ClientError> {
        self.execute(
            self.scoped_builder(HttpMethod::Post, "/notifications/read")?
                .json_body(&json!({"all":true}))?,
        )
    }

    /// List network announcements available to the caller.
    pub fn list_announcements(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<Announcement>>, ClientError> {
        self.page("/network/announcements", cursor, limit)
    }

    /// List the administrator announcement queue.
    pub fn list_admin_announcements(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<Announcement>>, ClientError> {
        self.page("/admin/announcements", cursor, limit)
    }

    /// Publish or supersede an announcement.
    pub fn create_announcement(
        &self,
        req: &CreateAnnouncementRequest,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<Announcement>, ClientError> {
        self.post_keyed("/admin/announcements", req, key)
    }

    /// Retract a network announcement. The service returns HTTP 204 without JSON.
    pub fn delete_announcement(&self, id: &str) -> Result<ApiResult<()>, ClientError> {
        self.execute_empty(self.scoped_builder(
            HttpMethod::Delete,
            &format!("/admin/announcements/{}", validate_path_segment(id)?),
        )?)
    }
}
