//! Strongly-typed CPS-017 wire primitives and `/api/v1` DTOs matching `docs/api/openapi.yaml`.
//!
//! Response DTOs intentionally allow unknown fields so clients remain forward-compatible
//! with additive `/api/v1` changes (`API-074`).

use core::fmt;
use core::str::FromStr;

use circula_core::{AccountState, TxKind, TxStatus};
use serde::de::{self, Visitor};
use serde::{Deserialize, Deserializer, Serialize, Serializer};
use zeroize::{Zeroize, ZeroizeOnDrop};

use crate::error::WireFormatError;

/// Maximum ASCII digit length of an unsigned `i64` minor-unit wire string (CPS-017 §2.1).
pub const MAX_UNSIGNED_MINOR_LEN: usize = 19;

/// Maximum byte length of an `Idempotency-Key` header (CPS-017 §2.3).
pub const MAX_IDEMPOTENCY_KEY_LEN: usize = 255;

/// Maximum byte length of an opaque pagination cursor (CPS-017 §2.3).
pub const MAX_PAGE_CURSOR_LEN: usize = 4096;

/// Maximum byte length of a network identifier or slug header.
pub const MAX_NETWORK_ID_LEN: usize = 128;

/// Non-negative canonical base-10 minor-unit amount serialized strictly as a JSON string
/// (CPS-017 §2.1, `API-004`).
///
/// Inbound/deserialized strings must be `"0"` or match `^[1-9][0-9]{0,18}$` and fit in `i64`
/// (`0..=i64::MAX`). JSON numbers, floats, leading zeros, signs (`+`/`-`), decimal points,
/// exponents, and whitespace are all rejected.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct MinorWireAmount(i64);

impl MinorWireAmount {
    /// Zero minor units.
    pub const ZERO: Self = Self(0);

    /// Wraps a non-negative `i64` minor-unit amount.
    pub const fn new(value: i64) -> Result<Self, WireFormatError> {
        if value < 0 {
            Err(WireFormatError::NegativeAmount)
        } else {
            Ok(Self(value))
        }
    }

    /// Wraps a strictly positive (`> 0`) `i64` minor-unit amount.
    pub const fn positive(value: i64) -> Result<Self, WireFormatError> {
        if value < 0 {
            Err(WireFormatError::NegativeAmount)
        } else if value == 0 {
            Err(WireFormatError::InvalidAmount("must be greater than zero"))
        } else {
            Ok(Self(value))
        }
    }

    /// Parses a strict canonical unsigned minor-unit decimal string (`"0"` or `^[1-9][0-9]{0,18}$`).
    pub fn parse_unsigned(s: &str) -> Result<Self, WireFormatError> {
        let val = parse_unsigned_minor_str(s)?;
        Ok(Self(val))
    }

    /// Formats a signed `i64` minor-unit integer as a canonical base-10 decimal string
    /// (CPS-017 §2.1 outbound rule, including `i64::MIN`).
    pub fn format_signed(value: i64) -> String {
        value.to_string()
    }

    /// Returns the underlying `i64` minor-unit value.
    pub const fn value(self) -> i64 {
        self.0
    }

    /// Reports whether the amount equals zero.
    pub const fn is_zero(self) -> bool {
        self.0 == 0
    }

    /// Reports whether the amount is strictly positive.
    pub const fn is_positive(self) -> bool {
        self.0 > 0
    }

    /// Converts this non-negative amount into a [`SignedMinorWireAmount`].
    pub const fn to_signed(self) -> SignedMinorWireAmount {
        SignedMinorWireAmount(self.0)
    }
}

impl TryFrom<i64> for MinorWireAmount {
    type Error = WireFormatError;

    fn try_from(value: i64) -> Result<Self, Self::Error> {
        Self::new(value)
    }
}

impl From<MinorWireAmount> for i64 {
    fn from(amount: MinorWireAmount) -> Self {
        amount.0
    }
}

impl fmt::Display for MinorWireAmount {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}", self.0)
    }
}

impl FromStr for MinorWireAmount {
    type Err = WireFormatError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::parse_unsigned(s)
    }
}

impl Serialize for MinorWireAmount {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        if self.0 < 0 {
            return Err(serde::ser::Error::custom(
                "unsigned minor wire amount cannot be negative",
            ));
        }
        serializer.serialize_str(&self.0.to_string())
    }
}

struct UnsignedMinorVisitor;

impl Visitor<'_> for UnsignedMinorVisitor {
    type Value = MinorWireAmount;

    fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("a canonical unsigned base-10 minor-unit JSON string")
    }

    fn visit_str<E: de::Error>(self, value: &str) -> Result<Self::Value, E> {
        MinorWireAmount::parse_unsigned(value).map_err(E::custom)
    }
}

impl<'de> Deserialize<'de> for MinorWireAmount {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        deserializer.deserialize_str(UnsignedMinorVisitor)
    }
}

/// Signed canonical base-10 minor-unit amount serialized strictly as a JSON string
/// (CPS-017 §2.1 outbound `SignedMoney`, e.g., `balance_minor`, `available_minor`, `Entry.amount_minor`).
///
/// Accepts `"0"` or `^-?[1-9][0-9]{0,18}$` fitting in `i64::MIN..=i64::MAX`. Rejects `"-0"`,
/// `"+"`, leading zeros, JSON numbers, floats, and whitespace.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct SignedMinorWireAmount(i64);

impl SignedMinorWireAmount {
    /// Zero minor units.
    pub const ZERO: Self = Self(0);

    /// Wraps any `i64` minor-unit value.
    pub const fn new(value: i64) -> Self {
        Self(value)
    }

    /// Parses a strict canonical signed minor-unit decimal string.
    pub fn parse_signed(s: &str) -> Result<Self, WireFormatError> {
        let val = parse_signed_minor_str(s)?;
        Ok(Self(val))
    }

    /// Returns the underlying signed `i64` minor-unit value.
    pub const fn value(self) -> i64 {
        self.0
    }
}

impl From<i64> for SignedMinorWireAmount {
    fn from(value: i64) -> Self {
        Self(value)
    }
}

impl From<SignedMinorWireAmount> for i64 {
    fn from(amount: SignedMinorWireAmount) -> Self {
        amount.0
    }
}

impl fmt::Display for SignedMinorWireAmount {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}", self.0)
    }
}

impl FromStr for SignedMinorWireAmount {
    type Err = WireFormatError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::parse_signed(s)
    }
}

impl Serialize for SignedMinorWireAmount {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(&self.0.to_string())
    }
}

struct SignedMinorVisitor;

impl Visitor<'_> for SignedMinorVisitor {
    type Value = SignedMinorWireAmount;

    fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("a canonical signed base-10 minor-unit JSON string")
    }

    fn visit_str<E: de::Error>(self, value: &str) -> Result<Self::Value, E> {
        SignedMinorWireAmount::parse_signed(value).map_err(E::custom)
    }
}

impl<'de> Deserialize<'de> for SignedMinorWireAmount {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        deserializer.deserialize_str(SignedMinorVisitor)
    }
}

fn parse_unsigned_minor_str(s: &str) -> Result<i64, WireFormatError> {
    if s.is_empty() {
        return Err(WireFormatError::InvalidAmount("must not be empty"));
    }
    if s.starts_with('-') {
        return Err(WireFormatError::NegativeAmount);
    }
    if s.len() > MAX_UNSIGNED_MINOR_LEN {
        return Err(WireFormatError::AmountTooLong);
    }
    if !s.bytes().all(|b| b.is_ascii_digit()) {
        return Err(WireFormatError::InvalidAmount(
            "must contain only ASCII digits",
        ));
    }
    if s.len() > 1 && s.starts_with('0') {
        return Err(WireFormatError::LeadingZero);
    }
    s.parse::<i64>()
        .map_err(|_| WireFormatError::AmountOverflow)
}

fn parse_signed_minor_str(s: &str) -> Result<i64, WireFormatError> {
    if s.is_empty() {
        return Err(WireFormatError::InvalidAmount("must not be empty"));
    }
    let (negative, digits) = if let Some(rest) = s.strip_prefix('-') {
        (true, rest)
    } else {
        (false, s)
    };
    if digits.is_empty() {
        return Err(WireFormatError::InvalidAmount("missing digits after sign"));
    }
    if digits.len() > MAX_UNSIGNED_MINOR_LEN {
        return Err(WireFormatError::AmountTooLong);
    }
    if !digits.bytes().all(|b| b.is_ascii_digit()) {
        return Err(WireFormatError::InvalidAmount(
            "must contain only ASCII digits",
        ));
    }
    if digits.len() > 1 && digits.starts_with('0') {
        return Err(WireFormatError::LeadingZero);
    }
    if negative && digits == "0" {
        return Err(WireFormatError::InvalidAmount("negative zero is forbidden"));
    }
    s.parse::<i64>()
        .map_err(|_| WireFormatError::AmountOverflow)
}

/// Validated `Idempotency-Key` header value (`1..=255` printable ASCII `0x20..=0x7E`, CPS-017 §2.3).
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize)]
pub struct IdempotencyKey(String);

impl IdempotencyKey {
    /// Validates and constructs an [`IdempotencyKey`].
    pub fn new(raw: impl Into<String>) -> Result<Self, WireFormatError> {
        let s = raw.into();
        if s.is_empty() {
            return Err(WireFormatError::InvalidIdempotencyKey("must not be empty"));
        }
        if s.len() > MAX_IDEMPOTENCY_KEY_LEN {
            return Err(WireFormatError::InvalidIdempotencyKey(
                "exceeds maximum length of 255 bytes",
            ));
        }
        if !s.bytes().all(|b| (0x20..=0x7E).contains(&b)) {
            return Err(WireFormatError::InvalidIdempotencyKey(
                "must contain only printable ASCII bytes (0x20..=0x7E)",
            ));
        }
        Ok(Self(s))
    }

    /// Returns the validated header string slice.
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for IdempotencyKey {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl FromStr for IdempotencyKey {
    type Err = WireFormatError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::new(s)
    }
}

impl<'de> Deserialize<'de> for IdempotencyKey {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let s = String::deserialize(deserializer)?;
        Self::new(s).map_err(de::Error::custom)
    }
}

/// Validated strong quoted HTTP `ETag` (`"..."`) for `If-Match` optimistic concurrency (CPS-017 §2.3).
///
/// Rejects weak or unquoted tags, quotes, backslashes, whitespace and controls.
/// Commas are excluded because older Go adapters split If-Match lists on them.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize)]
pub struct StrongEtag(String);

impl StrongEtag {
    /// Validates and constructs a [`StrongEtag`].
    pub fn new(raw: impl Into<String>) -> Result<Self, WireFormatError> {
        let s = raw.into();
        if s.len() < 2 {
            return Err(WireFormatError::InvalidEtag("must be double-quoted"));
        }
        let bytes = s.as_bytes();
        if bytes[0] != b'"' || bytes[bytes.len() - 1] != b'"' {
            return Err(WireFormatError::InvalidEtag(
                "must start and end with '\"' (weak W/ tags are not allowed)",
            ));
        }
        let inner = &bytes[1..bytes.len() - 1];
        if !inner
            .iter()
            .all(|&b| (0x21..=0x7E).contains(&b) && b != b',' && b != b'"' && b != b'\\')
        {
            return Err(WireFormatError::InvalidEtag(
                "contains a delimiter, whitespace or invalid character",
            ));
        }
        Ok(Self(s))
    }

    /// Returns the full quoted ETag string (e.g. `"abc123"`).
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for StrongEtag {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl FromStr for StrongEtag {
    type Err = WireFormatError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::new(s)
    }
}

impl<'de> Deserialize<'de> for StrongEtag {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let s = String::deserialize(deserializer)?;
        Self::new(s).map_err(de::Error::custom)
    }
}

/// Opaque HMAC-signed pagination cursor (`1..=4096` bytes, no control characters, CPS-017 §2.3).
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize)]
pub struct PageCursor(String);

impl PageCursor {
    /// Validates and constructs an opaque [`PageCursor`].
    pub fn new(raw: impl Into<String>) -> Result<Self, WireFormatError> {
        let s = raw.into();
        if s.is_empty() {
            return Err(WireFormatError::InvalidCursor("must not be empty"));
        }
        if s.len() > MAX_PAGE_CURSOR_LEN {
            return Err(WireFormatError::InvalidCursor(
                "exceeds maximum length of 4096 bytes",
            ));
        }
        if !s.bytes().all(|b| (0x21..=0x7E).contains(&b)) {
            return Err(WireFormatError::InvalidCursor(
                "must contain only visible ASCII bytes without whitespace or control chars",
            ));
        }
        Ok(Self(s))
    }

    /// Returns the opaque cursor string verbatim.
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for PageCursor {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl FromStr for PageCursor {
    type Err = WireFormatError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::new(s)
    }
}

impl<'de> Deserialize<'de> for PageCursor {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let s = String::deserialize(deserializer)?;
        Self::new(s).map_err(de::Error::custom)
    }
}

/// Zeroize-on-drop bearer API token whose [`fmt::Debug`] output is always redacted.
///
/// Deliberately omits [`fmt::Display`] and [`Serialize`] to prevent accidental token leakage.
#[derive(Zeroize, ZeroizeOnDrop)]
pub struct BearerToken(String);

impl BearerToken {
    /// Validates and wraps a bearer token string (rejects empty values, CR/LF, whitespace,
    /// and non-printable bytes).
    pub fn new(raw: impl Into<String>) -> Result<Self, WireFormatError> {
        let mut s = raw.into();
        if s.is_empty() {
            return Err(WireFormatError::InvalidToken("must not be empty"));
        }
        if !s.bytes().all(|b| (0x21..=0x7E).contains(&b)) {
            s.zeroize();
            return Err(WireFormatError::InvalidToken(
                "must contain only visible ASCII bytes without CR/LF or whitespace",
            ));
        }
        Ok(Self(s))
    }

    /// Returns the raw token value for constructing an `Authorization: Bearer ...` header.
    pub fn expose_secret(&self) -> &str {
        &self.0
    }
}

impl fmt::Debug for BearerToken {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("BearerToken([REDACTED])")
    }
}

/// Validated `X-Network` header value (network UUIDv7 or slug, CPS-017 §2.3).
#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize)]
pub struct NetworkId(String);

impl NetworkId {
    /// Validates and constructs a [`NetworkId`].
    pub fn new(raw: impl Into<String>) -> Result<Self, WireFormatError> {
        let s = raw.into();
        if s.is_empty() {
            return Err(WireFormatError::InvalidNetwork("must not be empty"));
        }
        if s.len() > MAX_NETWORK_ID_LEN {
            return Err(WireFormatError::InvalidNetwork("exceeds 128 bytes"));
        }
        if !s.bytes().all(|b| (0x21..=0x7E).contains(&b)) {
            return Err(WireFormatError::InvalidNetwork(
                "must contain only visible ASCII bytes without whitespace or control chars",
            ));
        }
        Ok(Self(s))
    }

    /// Returns the network identifier string.
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for NetworkId {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl FromStr for NetworkId {
    type Err = WireFormatError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::new(s)
    }
}

impl<'de> Deserialize<'de> for NetworkId {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let s = String::deserialize(deserializer)?;
        Self::new(s).map_err(de::Error::custom)
    }
}

/// Trade direction on the `/api/v1` wire from the proposer's/caller's perspective (CPS-017 §5).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TradeDirection {
    /// Proposer/caller is the payer (`"pay"`).
    Pay,
    /// Proposer/caller is the payee (`"receive"` on API wire, `"request"` in Go service layer).
    Receive,
}

impl TradeDirection {
    /// Returns the canonical `/api/v1` wire string (`"pay"` or `"receive"`).
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Pay => "pay",
            Self::Receive => "receive",
        }
    }
}

impl fmt::Display for TradeDirection {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for TradeDirection {
    type Err = WireFormatError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        crate::vocab::parse_trade_direction(s)
    }
}

/// Derived account balance direction (`API-007`, CPS-017 §2.1).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum BalanceDirection {
    /// Positive balance (`balance_minor > 0`).
    InCredit,
    /// Negative balance (`balance_minor < 0`).
    InDebt,
    /// Zero balance (`balance_minor == 0`).
    Zero,
}

impl BalanceDirection {
    /// Returns the canonical wire string.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::InCredit => "in_credit",
            Self::InDebt => "in_debt",
            Self::Zero => "zero",
        }
    }
}

/// Listing kind (`docs/api/openapi.yaml`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ListingKind {
    /// Offer to provide a good or service.
    Offer,
    /// Request seeking a good or service.
    Request,
}

/// Listing lifecycle status (`docs/api/openapi.yaml`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ListingStatus {
    /// Visible and active in directory.
    Active,
    /// Temporarily paused by owner.
    Paused,
    /// Permanently archived by owner.
    Archived,
}

/// Network lifecycle status (`docs/api/openapi.yaml`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum NetworkStatus {
    /// Initial setup phase.
    Setup,
    /// Normal active operation.
    Active,
    /// Closure date passed; finishing closure and read-only.
    Closing,
    /// Permanently closed.
    Closed,
}

/// Network join mode (`docs/api/openapi.yaml`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum JoinMode {
    /// Invitation required.
    Invite,
    /// Administrator approval required.
    Approval,
    /// Open self-service join.
    Open,
}

/// Cursor-paginated `/api/v1` response envelope (`{"data": [...], "next_cursor": ...}`).
///
/// Clients MUST continue paging while `next_cursor.is_some()` even if `items` has fewer
/// than `limit` elements (or is empty) due to the server's filtered scan work cap (CPS-017 §2.3).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Page<T> {
    /// Page items mapped from the wire `"data"` field.
    #[serde(rename = "data")]
    pub items: Vec<T>,
    /// Opaque continuation cursor (`null` on the final page).
    pub next_cursor: Option<PageCursor>,
}

/// Response from `GET /healthz` (`cmd/circula/ops_http.go`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct HealthResponse {
    /// Health status (`"ok"` or `"unavailable"`).
    pub status: String,
    /// Server version string when emitted.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub version: Option<String>,
}

/// Response from `GET /api/v1/accounts/me` (`Account` schema in `docs/api/openapi.yaml`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct BalanceResponse {
    /// Member identifier owning the account.
    pub member_id: String,
    /// Account operational state.
    pub account_state: AccountState,
    /// Signed current posted balance in minor units.
    pub balance_minor: SignedMinorWireAmount,
    /// Non-negative credit limit in minor units.
    pub credit_limit_minor: MinorWireAmount,
    /// Non-negative amount reserved by open outgoing proposals.
    pub reserved_minor: MinorWireAmount,
    /// Signed available spending capacity in minor units.
    pub available_minor: SignedMinorWireAmount,
    /// Non-negative amount awaiting acceptance from counterparties.
    pub awaiting_from_others_minor: MinorWireAmount,
    /// Derived balance direction (`in_credit`, `in_debt`, `zero`).
    pub direction: BalanceDirection,
    /// Network currency decimal places (`0..=4`).
    pub decimals: u8,
    /// Current ledger sequence number for this snapshot.
    pub ledger_seq: i64,
}

/// Transaction view matching `Transaction` in `docs/api/openapi.yaml`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct TransactionView {
    /// Transaction identifier.
    pub id: String,
    /// Transaction kind.
    pub kind: TxKind,
    /// Current lifecycle status.
    pub status: TxStatus,
    /// Payer member identifier (`None` for system/grant side where omitted).
    pub payer_member_id: Option<String>,
    /// Payee member identifier (`None` for system side where omitted).
    pub payee_member_id: Option<String>,
    /// Non-negative transaction amount in minor units.
    pub amount_minor: MinorWireAmount,
    /// Direction from the caller's view (`None` when caller is not a party).
    pub my_direction: Option<TradeDirection>,
    /// Optional linked listing identifier.
    pub listing_id: Option<String>,
    /// Free-text trade description.
    pub description: String,
    /// Optional non-empty cancellation/adjustment/reversal reason.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub reason: Option<String>,
    /// Optional context transaction for adjustments.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub related_transaction_id: Option<String>,
    /// Original transaction identifier for reversals.
    pub original_transaction_id: Option<String>,
    /// Cumulative reversed amount in minor units.
    pub reversed_total_minor: MinorWireAmount,
    /// RFC 3339 UTC timestamp when proposed.
    pub proposed_at: String,
    /// Optional RFC 3339 UTC expiration timestamp.
    pub expires_at: Option<String>,
    /// Optional RFC 3339 UTC completion timestamp.
    pub completed_at: Option<String>,
    /// Ledger sequence of the posted entries (`None` if unposted).
    pub posted_ledger_seq: Option<i64>,
    /// Optional dispute window deadline once completed.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub dispute_deadline_at: Option<String>,
}

/// Response from `POST /api/v1/transactions/{id}/accept` (`TransactionAcceptResult`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct TransactionAcceptResponse {
    /// Completed transaction view.
    #[serde(flatten)]
    pub transaction: TransactionView,
    /// Caller's updated account snapshot after posting (`API-069`).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub account: Option<BalanceResponse>,
}

/// Request payload for `POST /api/v1/transactions` (`ProposeTransactionRequest`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct CreateTransactionRequest {
    /// Target counterparty member identifier.
    pub counterparty_member_id: String,
    /// Trade direction from the proposer's perspective (`"pay"` or `"receive"`).
    pub direction: TradeDirection,
    /// Strictly positive minor-unit amount string.
    pub amount_minor: MinorWireAmount,
    /// Optional associated listing identifier.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub listing_id: Option<String>,
    /// Optional description (max 500 characters server-side).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
}

/// Listing view matching `Listing` in `docs/api/openapi.yaml`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ListingView {
    /// Listing identifier.
    pub id: String,
    /// Owning member identifier.
    pub member_id: String,
    /// Offer or request.
    pub kind: ListingKind,
    /// Listing title.
    pub title: String,
    /// Listing description.
    pub description: String,
    /// Optional price in minor units.
    pub price_minor: Option<MinorWireAmount>,
    /// Lifecycle status.
    pub status: ListingStatus,
    /// Creation timestamp (RFC 3339 UTC).
    pub created_at: String,
    /// Last modification timestamp (RFC 3339 UTC).
    pub updated_at: String,
}

/// Request payload for `POST /api/v1/listings` (`CreateListingRequest`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct CreateListingRequest {
    /// Offer or request.
    pub kind: ListingKind,
    /// Listing title (1..=120 characters server-side).
    pub title: String,
    /// Optional description (max 2000 characters server-side).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    /// Optional strictly positive price in minor units.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub price_minor: Option<MinorWireAmount>,
}

/// Active suspension entry within [`NetworkPolicyView`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SuspensionView {
    /// Suspension kind (`"admin"` or `"platform"`).
    pub kind: String,
    /// Optional platform suspension category.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub category: Option<String>,
    /// Human-readable reason.
    pub reason: String,
    /// Timestamp when the suspension began.
    pub at: String,
}

/// Final ledger export checkpoint inside [`ClosureView`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ClosureExportView {
    /// Checkpoint representation version.
    pub version: i64,
    /// SHA-256 digest of the final export.
    pub sha256: String,
    /// Ledger sequence at closure.
    pub ledger_seq: i64,
    /// Sum of entries in minor units.
    pub entries_sum_minor: SignedMinorWireAmount,
    /// Total balances in minor units.
    pub balance_total_minor: SignedMinorWireAmount,
}

/// Scheduled or completed network closure state within [`NetworkPolicyView`].
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ClosureView {
    /// Closure reason.
    pub reason: String,
    /// When closure was scheduled.
    pub scheduled_at: String,
    /// When trading halts.
    pub closing_at: String,
    /// Notice period in days.
    pub notice_days: i64,
    /// When closure completed.
    pub closed_at: Option<String>,
    /// End of read-only retention period.
    pub read_only_until: Option<String>,
    /// Final ledger export record.
    pub final_export: Option<ClosureExportView>,
    /// When personal data was erased.
    pub erased_at: Option<String>,
}

/// Response from `GET /api/v1/network` (`Network` schema in `docs/api/openapi.yaml`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct NetworkPolicyView {
    /// Network identifier.
    pub id: String,
    /// Display name.
    pub name: String,
    /// Short URL-safe slug.
    pub slug: String,
    /// Operational network status.
    pub status: NetworkStatus,
    /// Currency display name.
    pub currency_name: String,
    /// Currency minor-unit decimals.
    pub decimals: u8,
    /// Membership join mode.
    pub join_mode: JoinMode,
    /// Dispute window in days.
    pub dispute_window_days: u32,
    /// Proposal expiry window in days.
    pub proposal_expiry_days: u32,
    /// Maximum single transaction amount in minor units.
    pub max_tx_amount_minor: MinorWireAmount,
    /// Default credit limit for new accounts in minor units.
    pub default_credit_limit_minor: MinorWireAmount,
    /// Current policy version number.
    pub policy_version: u64,
    /// Whether trading/posting is currently suspended.
    pub suspended: bool,
    /// Active suspensions.
    pub suspensions: Vec<SuspensionView>,
    /// Whether an active administrator is required before writes resume.
    pub admin_required: bool,
    /// Scheduled or completed closure record.
    pub closure: Option<ClosureView>,
    /// Whether the network is frozen read-only after an integrity check failure.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub read_only: Option<bool>,
    /// In-memory timestamp when the freeze began.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub frozen_since: Option<String>,
    /// Administrator-visible freeze reason.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub frozen_reason: Option<String>,
}

impl NetworkPolicyView {
    /// Reports whether the network is currently writable per CPS-017 §4.1.
    pub fn is_writable(&self) -> bool {
        self.status == NetworkStatus::Active
            && !self.suspended
            && !self.admin_required
            && self.read_only != Some(true)
    }
}

/// Audit event view matching `AuditEvent` in `docs/api/openapi.yaml`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct AuditEventView {
    /// Event identifier.
    pub id: String,
    /// Monotonic audit sequence number.
    pub seq: i64,
    /// RFC 3339 UTC timestamp.
    pub occurred_at: String,
    /// Actor type.
    pub actor_type: String,
    /// Actor identifier.
    pub actor_id: String,
    /// Action name (e.g. `"policy.changed"`).
    pub action: String,
    /// Target entity type.
    pub target_type: String,
    /// Target entity identifier.
    pub target_id: String,
    /// Correlated request identifier.
    pub request_id: String,
    /// Human-readable reason.
    pub reason: String,
    /// Optional structured pre-change summary.
    pub summary_before: Option<serde_json::Value>,
    /// Optional structured post-change summary.
    pub summary_after: Option<serde_json::Value>,
    /// Hex-encoded hash-chain digest.
    pub hash: String,
}

/// Credential-scoped profile from `GET /me`.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct ProfileView {
    /// Authenticated person.
    pub person_id: String,
    /// IANA time zone, or UTC if unset.
    pub time_zone: Option<String>,
    /// Only memberships in scope of this credential.
    pub memberships: Vec<MembershipView>,
}

/// Caller membership, including the caller's roles.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct MembershipView {
    /// Parent network.
    pub network_id: String,
    /// Network-local member identifier.
    pub member_id: String,
    /// Name shown to members.
    pub display_name: String,
    /// Current membership status.
    pub status: circula_core::MemberStatus,
    /// Network-local roles.
    pub roles: Vec<MemberRole>,
}

/// Elevated roles in one network.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum MemberRole {
    /// Network administrator.
    Admin,
    /// Dispute reviewer.
    Reviewer,
}

/// Public directory projection. No account balances or private profile fields.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct MemberView {
    /// Network-local identifier.
    pub id: String,
    /// Name shown to members.
    pub display_name: String,
    /// Current membership status.
    pub status: circula_core::MemberStatus,
}

/// Historical snapshot from `GET /accounts/me?at=...`.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct HistoricalBalance {
    /// RFC 3339 snapshot instant.
    pub as_of: String,
    /// Signed posted balance in minor units.
    pub balance_minor: SignedMinorWireAmount,
    /// Balance direction.
    pub direction: BalanceDirection,
    /// Network currency precision.
    pub decimals: u8,
    /// Ledger sequence at the requested instant.
    pub ledger_seq: i64,
    /// Distinguishes a net zero balance from no activity.
    pub has_postings_by_as_of: bool,
}

/// One caller-visible posting from `GET /accounts/me/entries`.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct AccountEntry {
    /// Transaction that caused this posting.
    pub transaction_id: String,
    /// Kind of transaction.
    pub kind: TxKind,
    /// Transaction status.
    pub status: TxStatus,
    /// Posting sequence.
    pub ledger_seq: i64,
    /// Change in the caller's balance.
    pub amount_minor: SignedMinorWireAmount,
    /// Other member, if present.
    pub counterparty_member_id: Option<String>,
    /// Other member's display name, if present.
    pub counterparty_display_name: Option<String>,
    /// Posting instant, if available.
    pub posted_at: Option<String>,
}

/// Transaction detail with its event link.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct TransactionDetail {
    /// Current transaction.
    #[serde(flatten)]
    pub transaction: TransactionView,
    /// Informational link. The client builds its own local events path.
    pub events_url: String,
}

/// One transition from the transaction history.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct TransactionEvent {
    /// Previous status. The first event has the empty wire string.
    #[serde(deserialize_with = "prior_status")]
    pub from: Option<TxStatus>,
    /// New status.
    pub to: TxStatus,
    /// Actor category.
    pub actor_type: TransactionActor,
    /// Empty for system events.
    pub actor_id: String,
    /// RFC 3339 transition time.
    pub occurred_at: String,
}

fn prior_status<'de, D: Deserializer<'de>>(d: D) -> Result<Option<TxStatus>, D::Error> {
    let status = String::deserialize(d)?;
    if status.is_empty() {
        return Ok(None);
    }
    TxStatus::deserialize(de::value::StringDeserializer::new(status)).map(Some)
}

/// Transaction status event actor.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum TransactionActor {
    /// Member action.
    Member,
    /// Automatic action.
    System,
}

/// Listing merge patch. Omitted fields retain their existing values.
#[derive(Debug, Default, Clone, PartialEq, Eq, Serialize)]
pub struct PatchListingRequest {
    /// Replacement title.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub title: Option<String>,
    /// Replacement description.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    /// `None` leaves the price unchanged, `Some(None)` clears it,
    /// and `Some(Some(amount))` sets a positive price.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub price_minor: Option<Option<MinorWireAmount>>,
    /// Replacement lifecycle status.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub status: Option<ListingStatus>,
}
