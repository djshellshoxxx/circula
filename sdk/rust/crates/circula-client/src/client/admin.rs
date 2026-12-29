//! API-058–061 and GOV-002/003/009. The server remains authoritative for
//! authorization, notice periods, credit capacity and permissible transitions.

use core::fmt;

use super::{apply_pagination, CirculaClient};
use crate::{
    parse_api_response, validate_path_segment, ApiResult, BalanceResponse, ClientError, HttpMethod,
    IdempotencyKey, JoinMode, MemberRole, MembershipView, MinorWireAmount, Page, PageCursor,
    StrongEtag, Transport, WireFormatError,
};
use circula_core::MemberStatus;
use serde::{Deserialize, Serialize};
use zeroize::{Zeroize, ZeroizeOnDrop, Zeroizing};

/// Departure rule in the current policy.
#[derive(Serialize, Deserialize, Clone, Copy, PartialEq, Eq, Debug)]
#[serde(rename_all = "kebab-case")]
pub enum DepartureRule {
    /// Retain the balance.
    Retain,
    /// Require a zero balance.
    SettleToZero,
}

/// Effective network rules as returned to an administrator.
#[derive(Deserialize)]
pub struct AdminPolicy {
    /// Currency display name.
    pub currency_name: String,
    /// Currency decimal places.
    pub decimals: u8,
    /// Default credit limit.
    pub default_credit_limit_minor: MinorWireAmount,
    /// Maximum positive transaction amount.
    pub max_tx_amount_minor: MinorWireAmount,
    /// Proposal expiry period in days.
    pub proposal_expiry_days: u32,
    /// Dispute window in days.
    pub dispute_window_days: u32,
    /// Membership admission rule.
    pub join_mode: JoinMode,
    /// Departure balance rule.
    pub departure_rule: DepartureRule,
    /// Grant on activation.
    pub signup_grant_minor: MinorWireAmount,
    /// Credit limit warning period.
    pub limit_warning_days: u32,
    /// Whether a default flag prevents paying.
    pub default_flag_blocks_payer: bool,
    /// Directory access policy.
    pub directory_visibility: String,
    /// Adjustment threshold requiring a second administrator.
    pub dual_control_threshold_minor: MinorWireAmount,
    /// Time allowed to respond to a dispute.
    pub response_period_days: u32,
    /// Time allowed to request a re-review.
    pub re_review_window_days: u32,
    /// Credit usage percentage that triggers a warning.
    pub limit_warning_percent: u8,
    /// Inactivity notification threshold.
    pub inactivity_days: u32,
    /// Whether activity signals are enabled.
    pub activity_signals_enabled: bool,
    /// Proposal count threshold.
    pub velocity_signal_proposals: u32,
    /// Window for counting proposals.
    pub velocity_signal_window_minutes: u32,
    /// Reciprocal trade count threshold.
    pub reciprocal_signal_trades: u32,
    /// Window for counting reciprocal trades.
    pub reciprocal_signal_window_days: u32,
}

/// Explicit merge patch. Omitted fields remain unchanged. Supply the audited
/// reason separately to [`CirculaClient::patch_policy`].
#[derive(Serialize, Default)]
pub struct PolicyPatch {
    /// Currency display name.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub currency_name: Option<String>,
    /// Currency decimal places.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub decimals: Option<u8>,
    /// Default credit limit.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub default_credit_limit_minor: Option<MinorWireAmount>,
    /// Maximum positive transaction amount.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub max_tx_amount_minor: Option<MinorWireAmount>,
    /// Proposal expiry period in days.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub proposal_expiry_days: Option<u32>,
    /// Dispute window in days.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub dispute_window_days: Option<u32>,
    /// Membership admission rule.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub join_mode: Option<JoinMode>,
    /// Departure balance rule.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub departure_rule: Option<DepartureRule>,
    /// Grant on activation.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub signup_grant_minor: Option<MinorWireAmount>,
    /// Credit limit warning period.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub limit_warning_days: Option<u32>,
    /// Whether a default flag prevents paying.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub default_flag_blocks_payer: Option<bool>,
    /// Directory access policy.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub directory_visibility: Option<String>,
    /// Adjustment threshold requiring a second administrator.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub dual_control_threshold_minor: Option<MinorWireAmount>,
    /// Time allowed to respond to a dispute.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub response_period_days: Option<u32>,
    /// Time allowed to request a re-review.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub re_review_window_days: Option<u32>,
    /// Credit usage percentage that triggers a warning.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub limit_warning_percent: Option<u8>,
    /// Inactivity notification threshold.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub inactivity_days: Option<u32>,
    /// Whether activity signals are enabled.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub activity_signals_enabled: Option<bool>,
    /// Proposal count threshold.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub velocity_signal_proposals: Option<u32>,
    /// Window for counting proposals.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub velocity_signal_window_minutes: Option<u32>,
    /// Reciprocal trade count threshold.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reciprocal_signal_trades: Option<u32>,
    /// Window for counting reciprocal trades.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reciprocal_signal_window_days: Option<u32>,
    /// Notice before the change takes effect.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub notice_days: Option<u32>,
    /// Recorded rationale for a shorter notice period.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub notice_reason: Option<String>,
    /// Explicit SEC-032 confirmation. Never selected automatically.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub confirm_open_grant_risk: Option<bool>,
}

/// Public policy history item. The server sends only changed keys.
#[derive(Deserialize)]
pub struct PolicyLogEntry {
    /// Announced policy revision.
    pub version: u64,
    /// Updated keys and values.
    pub changes: serde_json::Map<String, serde_json::Value>,
    /// Prior values where available.
    pub previous: Option<serde_json::Map<String, serde_json::Value>>,
    /// Public rationale.
    pub reason: String,
    /// Announcement time.
    pub announced_at: String,
    /// Effective time.
    pub effective_at: String,
    /// Notice period.
    pub notice_days: u32,
    /// Short-notice rationale.
    pub notice_reason: Option<String>,
    /// Whether the change is scheduled.
    pub pending: bool,
    /// Whether the change was withdrawn.
    pub withdrawn: bool,
}

/// Policy response. A scheduled change may be pending.
#[derive(Deserialize)]
pub struct PolicyResponse {
    /// Policy version.
    pub version: u64,
    /// Effective time on update.
    pub effective_at: Option<String>,
    /// Current rules.
    pub policy: AdminPolicy,
    /// Scheduled change, if any.
    pub pending: Option<PolicyLogEntry>,
}

/// Administrator projection of one membership.
#[derive(Deserialize)]
pub struct AdminMember {
    /// Network-local identifier.
    pub id: String,
    /// Member's display name.
    pub display_name: String,
    /// Membership state.
    pub status: MemberStatus,
    /// Current network roles.
    pub roles: Vec<MemberRole>,
    /// Admission method.
    pub join_method: String,
    /// Member default status.
    pub default_flag: bool,
    /// Membership creation time.
    pub joined_at: String,
    /// Recorded departure, if any.
    pub departed_at: Option<String>,
}

/// Mutually exclusive filters for listing members.
pub enum MemberFilter {
    /// Match one membership status.
    Status(MemberStatus),
    /// Return members flagged under GOV-012.
    Inactive,
}

/// Membership change requiring a current member revision and replay key.
pub enum MemberAction {
    /// Approve pending membership.
    Approve,
    /// Deny pending membership.
    Deny,
    /// Temporarily suspend the member.
    Suspend,
    /// Reinstate a suspended member.
    Reinstate,
}

/// GOV-011 documented removal grounds.
#[derive(Serialize)]
#[serde(rename_all = "snake_case")]
pub enum RemovalReason {
    /// Breach of network rules.
    RuleBreach,
    /// Confirmed fraud.
    ConfirmedFraud,
    /// Prolonged dispute non-response.
    DisputeNonResponse,
}

/// Removal request. The server applies conflict-of-interest checks.
#[derive(Serialize)]
pub struct RemoveMemberRequest {
    /// Listed removal reason for the member's notice.
    pub reason_code: RemovalReason,
    /// Optional audit detail.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reason: Option<String>,
    /// Related transaction, if applicable.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub transaction_id: Option<String>,
}

/// Credit limit override. `None` removes the override, whereas zero sets a zero limit.
#[derive(Serialize)]
pub struct CreditLimitRequest {
    /// Override in minor units, or null to return to the policy default.
    pub credit_limit_minor: Option<MinorWireAmount>,
    /// Rationale recorded in the audit trail.
    pub reason: String,
    /// Optional RFC 3339 expiry.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub expires_at: Option<String>,
}

/// Invitation token. Avoid logging it or recording its request target.
#[derive(Zeroize, ZeroizeOnDrop, Deserialize)]
#[serde(transparent)]
pub struct InvitationToken(String);

impl fmt::Debug for InvitationToken {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("InvitationToken([REDACTED])")
    }
}

impl InvitationToken {
    /// Validates a token received from the inviter before it enters a URL.
    pub fn new(raw: String) -> Result<Self, WireFormatError> {
        let token = Self(raw);
        validate_path_segment(&token.0)?;
        Ok(token)
    }
    /// Explicit access for secure delivery to the intended recipient.
    pub fn expose_secret(&self) -> &str {
        &self.0
    }
}

/// Invitation created by an administrator. Store no plaintext copy.
#[derive(Debug, Deserialize)]
pub struct InvitationCreated {
    /// Invitation record identifier.
    pub id: String,
    /// One-time credential.
    pub token: InvitationToken,
    /// Expiry instant.
    pub expires_at: String,
    /// Creation instant.
    pub created_at: String,
}

/// Current network terms.
#[derive(Deserialize)]
pub struct Terms {
    /// Published revision.
    pub version: u64,
    /// Terms text.
    pub body: String,
    /// Publication instant.
    pub published_at: String,
}

/// Terms acceptance state for the caller.
#[derive(Deserialize)]
pub struct TermsState {
    /// Current terms, if published.
    pub current: Option<Terms>,
    /// Last accepted version, or zero.
    pub accepted_version: u64,
    /// Whether explicit acceptance is needed.
    pub needs_acceptance: bool,
}

impl<T: Transport> CirculaClient<T> {
    /// Gets the administrator policy and strong revision, including pending changes.
    pub fn get_policy(&self) -> Result<ApiResult<PolicyResponse>, ClientError> {
        self.execute(self.scoped_builder(HttpMethod::Get, "/admin/policy")?)
    }

    /// Submits an explicit policy change against a strong revision.
    pub fn patch_policy(
        &self,
        patch: &PolicyPatch,
        reason: &str,
        etag: &StrongEtag,
        key: Option<&IdempotencyKey>,
    ) -> Result<ApiResult<PolicyResponse>, ClientError> {
        #[derive(Serialize)]
        struct Body<'a> {
            #[serde(flatten)]
            changes: &'a PolicyPatch,
            reason: &'a str,
        }
        if patch.max_tx_amount_minor == Some(MinorWireAmount::ZERO) {
            return Err(
                WireFormatError::InvalidAmount("max_tx_amount_minor must be positive").into(),
            );
        }
        let mut builder = self
            .scoped_builder(HttpMethod::Patch, "/admin/policy")?
            .if_match(etag);
        if let Some(key) = key {
            builder = builder.idempotency_key(key);
        }
        self.execute(builder.json_body(&Body {
            changes: patch,
            reason,
        })?)
    }

    /// Lists policy announcements visible to the caller.
    pub fn list_policy_log(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<PolicyLogEntry>>, ClientError> {
        self.page("/network/policy-log", cursor, limit)
    }

    /// Lists memberships in the administrator's network.
    pub fn list_admin_members(
        &self,
        filter: Option<MemberFilter>,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AdminMember>>, ClientError> {
        let builder = self.scoped_builder(HttpMethod::Get, "/admin/members")?;
        let builder = match filter {
            Some(MemberFilter::Status(s)) => builder.query_param("status", s.as_str())?,
            Some(MemberFilter::Inactive) => builder.query_param("inactive", "true")?,
            None => builder,
        };
        self.execute(apply_pagination(builder, cursor, limit)?)
    }

    /// Applies one conditional change using the revision from `get_member`.
    pub fn update_member(
        &self,
        id: &str,
        action: MemberAction,
        reason: &str,
        etag: &StrongEtag,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdminMember>, ClientError> {
        let route = match action {
            MemberAction::Approve => "approve",
            MemberAction::Deny => "deny",
            MemberAction::Suspend => "suspend",
            MemberAction::Reinstate => "reinstate",
        };
        self.member_update(id, route, &serde_json::json!({"reason":reason}), etag, key)
    }

    /// Requests removal under GOV-011 with explicit grounds.
    pub fn remove_member(
        &self,
        id: &str,
        req: &RemoveMemberRequest,
        etag: &StrongEtag,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdminMember>, ClientError> {
        self.member_update(id, "remove", req, etag, key)
    }

    fn member_update(
        &self,
        id: &str,
        action: &str,
        body: &impl Serialize,
        etag: &StrongEtag,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<AdminMember>, ClientError> {
        let path = format!("/admin/members/{}/{action}", validate_path_segment(id)?);
        self.execute(
            self.scoped_builder(HttpMethod::Post, &path)?
                .if_match(etag)
                .require_idempotency_key()
                .idempotency_key(key)
                .json_body(body)?,
        )
    }

    /// Performs an audited account read and returns the credit-limit revision.
    pub fn get_admin_account(&self, id: &str) -> Result<ApiResult<BalanceResponse>, ClientError> {
        self.execute(self.scoped_builder(
            HttpMethod::Get,
            &format!("/admin/accounts/{}", validate_path_segment(id)?),
        )?)
    }

    /// Sets or clears the override against the revision from `get_admin_account`.
    pub fn put_credit_limit(
        &self,
        id: &str,
        req: &CreditLimitRequest,
        etag: &StrongEtag,
    ) -> Result<ApiResult<BalanceResponse>, ClientError> {
        let path = format!(
            "/admin/accounts/{}/credit-limit",
            validate_path_segment(id)?
        );
        self.execute(
            self.scoped_builder(HttpMethod::Put, &path)?
                .if_match(etag)
                .json_body(req)?,
        )
    }

    /// Creates a single-use invitation. Zero selects the seven-day default.
    pub fn create_invitation(
        &self,
        ttl_seconds: u32,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<InvitationCreated>, ClientError> {
        if ttl_seconds != 0 && !(60..=7_776_000).contains(&ttl_seconds) {
            return Err(ClientError::InvalidRequest(
                "invitation lifetime must be zero or 60 through 7776000 seconds".into(),
            ));
        }
        let request = self
            .scoped_builder(HttpMethod::Post, "/admin/invitations")?
            .require_idempotency_key()
            .idempotency_key(key)
            .json_body(&serde_json::json!({"ttl_seconds": ttl_seconds}))?
            .build()?;
        let mut response = self.transport.send(&request)?;
        if !(200..=299).contains(&response.status) {
            if !response.is_problem_json() {
                response.body.zeroize();
            }
            return parse_api_response(response);
        }
        let bytes = Zeroizing::new(std::mem::take(&mut response.body));
        let data: InvitationCreated = serde_json::from_slice(&bytes).map_err(|_| {
            ClientError::InvalidResponse("invalid invitation creation response".into())
        })?;
        Ok(ApiResult {
            data,
            etag: response
                .etag()
                .and_then(|raw| StrongEtag::new(raw.trim()).ok()),
            idempotent_replayed: response.idempotent_replayed(),
            request_id: response.request_id().map(str::to_owned),
            location: response.trimmed_header("location"),
            deprecation: response.trimmed_header("deprecation"),
            sunset: response.trimmed_header("sunset"),
        })
    }

    /// Redeems a token without X-Network. Pass a terms version only after consent.
    pub fn accept_invitation(
        &self,
        token: &InvitationToken,
        display_name: &str,
        terms_version: Option<u64>,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<MembershipView>, ClientError> {
        let path = Zeroizing::new(format!(
            "/invitations/{}/accept",
            validate_path_segment(token.expose_secret())?
        ));
        let mut body = serde_json::json!({"display_name":display_name});
        if let Some(version) = terms_version {
            body["terms_version"] = version.into();
        }
        self.execute(
            self.authenticated_builder(HttpMethod::Post, &path)?
                .require_idempotency_key()
                .idempotency_key(key)
                .json_body(&body)?,
        )
    }

    /// Retrieves terms and the caller's current acceptance state.
    pub fn get_terms(&self) -> Result<ApiResult<TermsState>, ClientError> {
        self.execute(self.scoped_builder(HttpMethod::Get, "/network/terms")?)
    }

    /// Accepts the exact version selected by the member.
    pub fn accept_terms(
        &self,
        version: u64,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<TermsState>, ClientError> {
        self.post_keyed(
            "/me/terms/accept",
            &serde_json::json!({"version":version}),
            key,
        )
    }

    /// Publishes new network terms. Requires administrator authority.
    pub fn publish_terms(
        &self,
        body: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<Terms>, ClientError> {
        self.post_keyed("/admin/terms", &serde_json::json!({"body":body}), key)
    }
}
