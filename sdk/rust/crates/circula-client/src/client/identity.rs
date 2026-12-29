//! Person and credential lifecycle (API-041, API-066, API-067a).
//!
//! Session-only operations require a trusted TLS [`Transport`] that supplies
//! the caller's session cookie and CSRF header on unsafe requests. Never send
//! a password using the development HTTP transport. Transport implementations
//! must protect and clear their own copies of secret-bearing buffers.

use core::fmt;

use super::{apply_pagination, CirculaClient};
use crate::{
    parse_api_response, validate_path_segment, ApiResult, BalanceResponse, BearerToken,
    ClientError, HttpMethod, IdempotencyKey, Page, PageCursor, RequestBuilder, Transport,
    WireFormatError, MAX_REQUEST_BODY_BYTES,
};
use circula_core::MemberStatus;
use serde::{Deserialize, Deserializer, Serialize};
use zeroize::{Zeroize, ZeroizeOnDrop, Zeroizing};

/// Updated personal display preference.
#[derive(Deserialize)]
pub struct TimeZoneView {
    /// Person who owns the preference.
    pub person_id: String,
    /// IANA time zone, or no override for UTC.
    pub time_zone: Option<String>,
}

/// Password change. Both passwords are cleared when the request is dropped.
#[derive(Zeroize, ZeroizeOnDrop)]
pub struct ChangePasswordRequest {
    current_password: String,
    new_password: String,
    revoke_tokens: bool,
}

impl fmt::Debug for ChangePasswordRequest {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("ChangePasswordRequest([REDACTED])")
    }
}

impl ChangePasswordRequest {
    /// Revokes all sessions and all API tokens on success by default.
    pub fn new(current_password: String, new_password: String) -> Self {
        Self {
            current_password,
            new_password,
            revoke_tokens: true,
        }
    }

    /// Explicitly keeps existing API tokens after the password change.
    pub fn keep_api_tokens(mut self) -> Self {
        self.revoke_tokens = false;
        self
    }
}

/// Public session selector from the owner's session list, never a credential.
#[derive(Deserialize)]
#[serde(try_from = "String")]
pub struct SessionSelector(String);

impl TryFrom<String> for SessionSelector {
    type Error = WireFormatError;
    fn try_from(raw: String) -> Result<Self, Self::Error> {
        if raw.len() != 64
            || !raw
                .bytes()
                .all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))
        {
            return Err(WireFormatError::InvalidPath(
                "expected a 64-character lowercase hexadecimal session selector",
            ));
        }
        Ok(Self(raw))
    }
}

/// Active sign-in. No IP address, device fingerprint or credential is returned.
#[derive(Deserialize)]
pub struct SessionView {
    /// Owner-scoped revocation selector.
    pub id: SessionSelector,
    /// Whether this session authenticated the request.
    pub current: bool,
    /// Session creation instant.
    pub created_at: String,
    /// Last activity instant.
    pub last_seen_at: String,
    /// Current earliest expiry.
    pub expires_at: String,
}

/// How the server handled the departing member's balance.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum DepartureSettlement {
    /// Existing balance remains recorded.
    Retained,
    /// Balance settled.
    Settled,
}

/// Result of voluntary departure.
#[derive(Deserialize)]
pub struct DepartureResult {
    /// Departing member.
    pub member_id: String,
    /// Resulting membership state.
    pub status: MemberStatus,
    /// Recorded settlement outcome.
    pub settlement: DepartureSettlement,
    /// Account snapshot, when returned.
    pub account: Option<BalanceResponse>,
}

/// Supported API token scopes. Administrative authority is role-based.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TokenScope {
    /// Read access.
    Read,
    /// Write access.
    Write,
}

/// Metadata for an API credential. Does not contain the credential value.
#[derive(Debug, Deserialize)]
pub struct TokenView {
    /// Revocation identifier.
    pub id: String,
    /// Owner-supplied label.
    pub name: String,
    /// Permitted operations.
    pub scopes: Vec<TokenScope>,
    /// Restriction to one network, if set.
    pub network_id: Option<String>,
    /// Issue time.
    pub created_at: String,
    /// Last usage time, if used.
    pub last_used_at: Option<String>,
    /// Expiry, if set.
    pub expires_at: Option<String>,
    /// Revocation time, if revoked.
    pub revoked_at: Option<String>,
}

/// Explicit scope and lifetime for a newly requested token.
#[derive(Serialize)]
pub struct CreateTokenRequest {
    /// Owner-visible label.
    pub name: String,
    /// At least one scope. No default permissions are added.
    pub scopes: Vec<TokenScope>,
    /// Restrict this token to one network ID. `None` requests all networks,
    /// independently of the client's configured network. Empty IDs are invalid.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub network_id: Option<String>,
    /// RFC 3339 expiry. Defaults to the server's maximum of 365 days.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub expires_at: Option<String>,
}

/// One-time token creation response. Never printed or serialized by the SDK.
#[derive(Debug, Deserialize)]
pub struct TokenCreated {
    /// One-time, zeroize-on-drop bearer credential.
    #[serde(deserialize_with = "issued_token")]
    pub token: BearerToken,
    /// Public metadata.
    #[serde(flatten)]
    pub metadata: TokenView,
}

fn issued_token<'de, D: Deserializer<'de>>(d: D) -> Result<BearerToken, D::Error> {
    let token = BearerToken::new(String::deserialize(d)?).map_err(serde::de::Error::custom)?;
    if !token.expose_secret().starts_with("cir_") || token.expose_secret().len() == 4 {
        return Err(serde::de::Error::custom("invalid issued token"));
    }
    Ok(token)
}

impl<T: Transport> CirculaClient<T> {
    fn session_builder(
        &self,
        method: HttpMethod,
        path: &str,
    ) -> Result<RequestBuilder, ClientError> {
        if self.bearer_token.is_some() {
            return Err(ClientError::InvalidRequest(
                "this operation requires a session transport without a bearer token".into(),
            ));
        }
        self.authenticated_builder(method, path)
    }

    /// Changes only the person's display time zone. An empty name resets to UTC.
    pub fn set_time_zone(&self, time_zone: &str) -> Result<ApiResult<TimeZoneView>, ClientError> {
        self.execute(
            self.authenticated_builder(HttpMethod::Patch, "/me")?
                .json_body(&serde_json::json!({"time_zone":time_zone}))?,
        )
    }

    /// Session-only password change. All sessions are revoked on success.
    pub fn change_password(
        &self,
        change: ChangePasswordRequest,
    ) -> Result<ApiResult<()>, ClientError> {
        let mut req = self
            .session_builder(HttpMethod::Post, "/me/password")?
            .header("Content-Type", "application/json; charset=utf-8")?
            .build()?;
        // A fixed-size writer avoids reallocation and clears partial JSON on error.
        let mut bytes = Zeroizing::new(vec![0u8; MAX_REQUEST_BODY_BYTES]);
        let mut writer = std::io::Cursor::new(bytes.as_mut_slice());
        #[derive(Serialize)]
        struct Body<'a> {
            current_password: &'a str,
            new_password: &'a str,
            revoke_tokens: bool,
        }
        serde_json::to_writer(
            &mut writer,
            &Body {
                current_password: &change.current_password,
                new_password: &change.new_password,
                revoke_tokens: change.revoke_tokens,
            },
        )
        .map_err(|_| {
            ClientError::InvalidRequest("password request exceeds API body limit".into())
        })?;
        let len = writer.position() as usize;
        bytes.truncate(len);
        req.body = Some(std::mem::take(&mut *bytes));
        let response = self.transport.send(&req)?;
        drop(req);
        Self::decode_empty(response)
    }

    /// Lists active sessions for the signed-in person. Session transport required.
    pub fn list_sessions(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<SessionView>>, ClientError> {
        self.execute(apply_pagination(
            self.session_builder(HttpMethod::Get, "/me/sessions")?,
            cursor,
            limit,
        )?)
    }

    /// Ends all other sessions while retaining the current sign-in.
    pub fn revoke_other_sessions(&self) -> Result<ApiResult<()>, ClientError> {
        self.execute_empty(self.session_builder(HttpMethod::Post, "/me/sessions/revoke-others")?)
    }

    /// Ends the selected sign-in. Revoking the current one requires a new sign-in.
    pub fn revoke_session(&self, selector: &SessionSelector) -> Result<ApiResult<()>, ClientError> {
        self.execute_empty(
            self.session_builder(HttpMethod::Delete, &format!("/me/sessions/{}", selector.0))?,
        )
    }

    /// Voluntarily departs the selected network. A replay key is required.
    pub fn depart_member(
        &self,
        reason: &str,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<DepartureResult>, ClientError> {
        self.post_keyed(
            "/me/membership/departure",
            &serde_json::json!({"reason":reason}),
            key,
        )
    }

    /// Lists up to 100 API token metadata records. Requires an unrestricted credential.
    pub fn list_tokens(&self) -> Result<ApiResult<Page<TokenView>>, ClientError> {
        self.execute(self.authenticated_builder(HttpMethod::Get, "/tokens")?)
    }

    /// Issues one token using a session-only transport. Never retries automatically.
    /// After a lost response inspect and revoke the unused token before creating another.
    pub fn create_token(
        &self,
        req: &CreateTokenRequest,
    ) -> Result<ApiResult<TokenCreated>, ClientError> {
        if let Some(network) = &req.network_id {
            validate_path_segment(network)?;
        }
        if req.scopes.is_empty() {
            return Err(ClientError::InvalidRequest(
                "at least one token scope is required".into(),
            ));
        }
        let request = self
            .session_builder(HttpMethod::Post, "/tokens")?
            .json_body(req)?
            .build()?;
        let mut response = self.transport.send(&request)?;
        if !(200..=299).contains(&response.status) {
            if !response.is_problem_json() {
                response.body.zeroize();
            }
            return parse_api_response(response);
        }
        let bytes = Zeroizing::new(std::mem::take(&mut response.body));
        if response.status != 201 {
            return Err(ClientError::InvalidResponse(
                "expected HTTP 201 for token creation".into(),
            ));
        }
        let data: TokenCreated = serde_json::from_slice(&bytes)
            .map_err(|_| ClientError::InvalidResponse("invalid token creation response".into()))?;
        let scopes = &data.metadata.scopes;
        if data.metadata.network_id != req.network_id
            || !scopes.iter().all(|s| req.scopes.contains(s))
            || !req.scopes.iter().all(|s| scopes.contains(s))
        {
            return Err(ClientError::InvalidResponse(
                "issued token scope differs from request, inspect and revoke the credential".into(),
            ));
        }
        Ok(ApiResult {
            data,
            etag: None,
            idempotent_replayed: false,
            request_id: response.request_id().map(str::to_owned),
            location: response.trimmed_header("location"),
            deprecation: response.trimmed_header("deprecation"),
            sunset: response.trimmed_header("sunset"),
        })
    }

    /// Revokes one API token by its metadata identifier.
    pub fn revoke_token(&self, id: &str) -> Result<ApiResult<()>, ClientError> {
        self.execute_empty(self.authenticated_builder(
            HttpMethod::Delete,
            &format!("/tokens/{}", validate_path_segment(id)?),
        )?)
    }
}
