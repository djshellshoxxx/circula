//! Typed high-level [`CirculaClient`] over any [`Transport`] implementation.

use serde::de::DeserializeOwned;

use crate::error::{ClientError, WireFormatError};
use crate::request::{
    parse_api_response, validate_path_segment, ApiResult, HttpMethod, RequestBuilder,
    MAX_PAGE_LIMIT,
};
use crate::transport::Transport;
use crate::types::{
    AccountEntry, AuditEventView, BalanceResponse, BearerToken, CreateListingRequest,
    CreateTransactionRequest, HealthResponse, HistoricalBalance, IdempotencyKey, ListingView,
    MemberView, NetworkId, NetworkPolicyView, Page, PageCursor, PatchListingRequest, ProfileView,
    StrongEtag, TransactionAcceptResponse, TransactionDetail, TransactionEvent, TransactionView,
};

/// Default `User-Agent` header sent by [`CirculaClient`].
pub const DEFAULT_USER_AGENT: &str = concat!("circula-client-rust/", env!("CARGO_PKG_VERSION"));

/// Typed synchronous `/api/v1` client parameterized over a [`Transport`].
pub struct CirculaClient<T: Transport> {
    transport: T,
    bearer_token: Option<BearerToken>,
    network: Option<NetworkId>,
    user_agent: String,
}

impl<T: Transport> CirculaClient<T> {
    /// Creates a new client backed by `transport`.
    pub fn new(transport: T) -> Self {
        Self {
            transport,
            bearer_token: None,
            network: None,
            user_agent: DEFAULT_USER_AGENT.to_owned(),
        }
    }

    /// Configures a zeroize-on-drop `Authorization: Bearer <token>` credential.
    pub fn with_bearer_token(mut self, token: BearerToken) -> Self {
        self.bearer_token = Some(token);
        self
    }

    /// Configures the default `X-Network` header attached to network-scoped calls.
    pub fn with_network(mut self, network: NetworkId) -> Self {
        self.network = Some(network);
        self
    }

    /// Overrides the `User-Agent` header value (validated against CR/LF injection).
    pub fn with_user_agent(mut self, user_agent: impl Into<String>) -> Result<Self, ClientError> {
        let ua = user_agent.into();
        if ua.is_empty()
            || ua
                .bytes()
                .any(|b| b == b'\r' || b == b'\n' || b == 0 || b < 0x20 || b == 0x7F)
        {
            return Err(WireFormatError::InvalidHeaderValue(
                "User-Agent must be non-empty printable ASCII without CR/LF",
            )
            .into());
        }
        self.user_agent = ua;
        Ok(self)
    }

    /// Returns a reference to the underlying [`Transport`].
    pub fn transport(&self) -> &T {
        &self.transport
    }

    /// Checks server liveness via `GET /healthz` (`cmd/circula/ops_http.go`).
    ///
    /// Does not attach `Authorization` or `X-Network` headers.
    pub fn health(&self) -> Result<ApiResult<HealthResponse>, ClientError> {
        let req = RequestBuilder::healthz()
            .header("User-Agent", &self.user_agent)?
            .build()?;
        let resp = self.transport.send(&req)?;
        parse_api_response(resp)
    }

    /// Fetches live network policy and operational gates via `GET /api/v1/network`.
    pub fn get_network(&self) -> Result<ApiResult<NetworkPolicyView>, ClientError> {
        let builder = self.scoped_builder(HttpMethod::Get, "/network")?;
        self.execute(builder)
    }

    /// Fetches the caller's current balance snapshot via `GET /api/v1/accounts/me`.
    pub fn get_balance(&self) -> Result<ApiResult<BalanceResponse>, ClientError> {
        let builder = self.scoped_builder(HttpMethod::Get, "/accounts/me")?;
        self.execute(builder)
    }

    /// Lists transactions visible to the caller via `GET /api/v1/transactions`.
    pub fn list_transactions(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<TransactionView>>, ClientError> {
        self.page("/transactions", cursor, limit)
    }

    /// Proposes a new trade via `POST /api/v1/transactions` (`API-048`).
    ///
    /// Enforces strictly positive `req.amount_minor` (`MoneyPositive`) and requires
    /// an [`IdempotencyKey`].
    pub fn propose_transaction(
        &self,
        req: &CreateTransactionRequest,
        idempotency_key: &IdempotencyKey,
    ) -> Result<ApiResult<TransactionView>, ClientError> {
        if !req.amount_minor.is_positive() {
            return Err(WireFormatError::InvalidAmount(
                "transaction amount_minor must be greater than zero",
            )
            .into());
        }
        let builder = self
            .scoped_builder(HttpMethod::Post, "/transactions")?
            .require_idempotency_key()
            .idempotency_key(idempotency_key)
            .json_body(req)?;
        self.execute(builder)
    }

    /// Accepts a proposed transaction via `POST /api/v1/transactions/{id}/accept` (`API-051`).
    ///
    /// Attaches `If-Match` when supplied. Go v1 does not enforce a revision
    /// precondition for this action. The service checks the live trade state.
    pub fn accept_transaction(
        &self,
        id: &str,
        idempotency_key: &IdempotencyKey,
        etag: Option<&StrongEtag>,
    ) -> Result<ApiResult<TransactionAcceptResponse>, ClientError> {
        self.transaction_action(id, "accept", idempotency_key, etag)
    }

    /// Declines a proposed transaction via `POST /api/v1/transactions/{id}/decline` (`API-052`).
    ///
    /// Attaches `If-Match` when supplied. Go v1 does not enforce a revision
    /// precondition for this action. The service checks the live trade state.
    pub fn decline_transaction(
        &self,
        id: &str,
        idempotency_key: &IdempotencyKey,
        etag: Option<&StrongEtag>,
    ) -> Result<ApiResult<TransactionView>, ClientError> {
        self.transaction_action(id, "decline", idempotency_key, etag)
    }

    /// Cancels a proposed transaction via `POST /api/v1/transactions/{id}/cancel` (`API-053`).
    ///
    /// Attaches `If-Match` when supplied. Go v1 does not enforce a revision
    /// precondition for this action. The service checks the live trade state.
    pub fn cancel_transaction(
        &self,
        id: &str,
        idempotency_key: &IdempotencyKey,
        etag: Option<&StrongEtag>,
    ) -> Result<ApiResult<TransactionView>, ClientError> {
        self.transaction_action(id, "cancel", idempotency_key, etag)
    }

    /// Lists directory listings via `GET /api/v1/listings` (`API-046`).
    pub fn list_listings(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<ListingView>>, ClientError> {
        self.page("/listings", cursor, limit)
    }

    /// Creates a new offer or request listing via `POST /api/v1/listings` (`API-046`).
    ///
    /// Enforces strictly positive `price_minor` when supplied and requires an [`IdempotencyKey`].
    pub fn create_listing(
        &self,
        req: &CreateListingRequest,
        idempotency_key: &IdempotencyKey,
    ) -> Result<ApiResult<ListingView>, ClientError> {
        if let Some(price) = req.price_minor {
            if !price.is_positive() {
                return Err(WireFormatError::InvalidAmount(
                    "listing price_minor must be greater than zero",
                )
                .into());
            }
        }
        let builder = self
            .scoped_builder(HttpMethod::Post, "/listings")?
            .require_idempotency_key()
            .idempotency_key(idempotency_key)
            .json_body(req)?;
        self.execute(builder)
    }

    /// Fetches the caller's memberships without narrowing the credential to a network.
    pub fn get_me(&self) -> Result<ApiResult<ProfileView>, ClientError> {
        self.execute(self.authenticated_builder(HttpMethod::Get, "/me")?)
    }

    /// Lists members visible in the current network.
    pub fn list_members(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<MemberView>>, ClientError> {
        self.page("/members", cursor, limit)
    }

    /// Fetches a directory member by network-local identifier.
    pub fn get_member(&self, id: &str) -> Result<ApiResult<MemberView>, ClientError> {
        self.execute(self.scoped_builder(
            HttpMethod::Get,
            &format!("/members/{}", validate_path_segment(id)?),
        )?)
    }

    /// Retrieves a historical balance at an RFC 3339 instant with explicit offset.
    pub fn get_balance_at(&self, at: &str) -> Result<ApiResult<HistoricalBalance>, ClientError> {
        self.execute(
            self.scoped_builder(HttpMethod::Get, "/accounts/me")?
                .query_param("at", at)?,
        )
    }

    /// Lists the caller's signed postings.
    pub fn list_account_entries(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AccountEntry>>, ClientError> {
        self.page("/accounts/me/entries", cursor, limit)
    }

    /// Fetches listing details and the server's current strong ETag.
    pub fn get_listing(&self, id: &str) -> Result<ApiResult<ListingView>, ClientError> {
        self.execute(self.scoped_builder(
            HttpMethod::Get,
            &format!("/listings/{}", validate_path_segment(id)?),
        )?)
    }

    /// Updates an owned listing conditional on its current strong ETag.
    pub fn patch_listing(
        &self,
        id: &str,
        patch: &PatchListingRequest,
        etag: &StrongEtag,
    ) -> Result<ApiResult<ListingView>, ClientError> {
        if patch.price_minor == Some(Some(crate::MinorWireAmount::ZERO)) {
            return Err(WireFormatError::InvalidAmount(
                "listing price_minor must be greater than zero",
            )
            .into());
        }
        self.execute(
            self.scoped_builder(
                HttpMethod::Patch,
                &format!("/listings/{}", validate_path_segment(id)?),
            )?
            .if_match(etag)
            .json_body(patch)?,
        )
    }

    /// Fetches the current transaction and event link.
    pub fn get_transaction(&self, id: &str) -> Result<ApiResult<TransactionDetail>, ClientError> {
        self.execute(self.scoped_builder(
            HttpMethod::Get,
            &format!("/transactions/{}", validate_path_segment(id)?),
        )?)
    }

    /// Lists status changes for one transaction.
    pub fn list_transaction_events(
        &self,
        id: &str,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<TransactionEvent>>, ClientError> {
        self.page(
            &format!("/transactions/{}/events", validate_path_segment(id)?),
            cursor,
            limit,
        )
    }

    /// Lists only the caller-visible scoped audit feed.
    pub fn list_audit_events(
        &self,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<AuditEventView>>, ClientError> {
        self.page("/audit-events", cursor, limit)
    }

    fn page<R: DeserializeOwned>(
        &self,
        path: &str,
        cursor: Option<&PageCursor>,
        limit: Option<u16>,
    ) -> Result<ApiResult<Page<R>>, ClientError> {
        self.execute(apply_pagination(
            self.scoped_builder(HttpMethod::Get, path)?,
            cursor,
            limit,
        )?)
    }

    fn post_keyed<R: DeserializeOwned>(
        &self,
        path: &str,
        request: &impl serde::Serialize,
        key: &IdempotencyKey,
    ) -> Result<ApiResult<R>, ClientError> {
        self.execute(
            self.scoped_builder(HttpMethod::Post, path)?
                .require_idempotency_key()
                .idempotency_key(key)
                .json_body(request)?,
        )
    }

    fn transaction_action<R: DeserializeOwned>(
        &self,
        id: &str,
        action: &str,
        idempotency_key: &IdempotencyKey,
        etag: Option<&StrongEtag>,
    ) -> Result<ApiResult<R>, ClientError> {
        let safe_id = validate_path_segment(id)?;
        let path = format!("/transactions/{safe_id}/{action}");
        let mut builder = self
            .scoped_builder(HttpMethod::Post, &path)?
            .require_idempotency_key()
            .idempotency_key(idempotency_key);
        if let Some(tag) = etag {
            builder = builder.if_match(tag);
        }
        self.execute(builder)
    }

    fn authenticated_builder(
        &self,
        method: HttpMethod,
        sub_path: &str,
    ) -> Result<RequestBuilder, ClientError> {
        let mut builder =
            RequestBuilder::api_v1(method, sub_path)?.header("User-Agent", &self.user_agent)?;
        if let Some(token) = &self.bearer_token {
            builder = builder.bearer_token(token);
        }
        Ok(builder)
    }

    fn scoped_builder(
        &self,
        method: HttpMethod,
        sub_path: &str,
    ) -> Result<RequestBuilder, ClientError> {
        let mut builder = self.authenticated_builder(method, sub_path)?;
        if let Some(network) = &self.network {
            builder = builder.network(network);
        }
        Ok(builder)
    }

    fn execute_empty(&self, builder: RequestBuilder) -> Result<ApiResult<()>, ClientError> {
        Self::decode_empty(self.transport.send(&builder.build()?)?)
    }

    fn decode_empty(response: crate::HttpResponse) -> Result<ApiResult<()>, ClientError> {
        if !(200..300).contains(&response.status) {
            return parse_api_response(response);
        }
        if response.status != 204 || !response.body.is_empty() {
            return Err(ClientError::InvalidResponse(
                "expected empty HTTP 204".into(),
            ));
        }
        Ok(ApiResult {
            data: (),
            etag: response
                .etag()
                .and_then(|raw| StrongEtag::new(raw.trim()).ok()),
            request_id: response.request_id().map(str::to_owned),
            idempotent_replayed: response.idempotent_replayed(),
        })
    }

    fn execute<R: DeserializeOwned>(
        &self,
        builder: RequestBuilder,
    ) -> Result<ApiResult<R>, ClientError> {
        let req = builder.build()?;
        let resp = self.transport.send(&req)?;
        parse_api_response(resp)
    }
}

fn apply_pagination(
    mut builder: RequestBuilder,
    cursor: Option<&PageCursor>,
    limit: Option<u16>,
) -> Result<RequestBuilder, ClientError> {
    if let Some(c) = cursor {
        builder = builder.query_param("cursor", c.as_str())?;
    }
    if let Some(l) = limit {
        if l == 0 || l > MAX_PAGE_LIMIT {
            return Err(WireFormatError::InvalidLimit(l).into());
        }
        builder = builder.query_param("limit", &l.to_string())?;
    }
    Ok(builder)
}

/// Dispute and re-review operations from API-054, API-055, FR-076 and FR-078.
pub mod disputes;

/// Optional filters and conditional requests.
pub mod filters;

/// Network policy, membership administration and invitation workflows.
pub mod admin;

/// Administrator adjustments, dual control and reversal operations.
pub mod adjustments;
/// Reports, activity signals, inbox and announcements.
pub mod community;
/// Explicitly scoped API-065 exports.
pub mod exports;
/// Member challenges and administrator recovery.
pub mod governance;
/// Person preferences, membership departure and credential lifecycle.
pub mod identity;
/// Audit, ledger checks, member roles and network lifecycle operations.
pub mod operations;
