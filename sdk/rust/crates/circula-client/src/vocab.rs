//! CPS-017 §5 and §3.2 vocabulary adapters and RFC 6901 JSON Pointer helpers.

use crate::error::WireFormatError;
use crate::types::TradeDirection;

/// Converts a [`TradeDirection`] into its canonical `/api/v1` wire string
/// (`"pay"` or `"receive"`).
pub const fn trade_direction_to_wire(direction: TradeDirection) -> &'static str {
    direction.as_str()
}

/// Converts a [`TradeDirection`] into the internal Go service-layer vocabulary
/// (`"pay"` or `"request"`) per CPS-017 §5 rule 2.
pub const fn trade_direction_to_service(direction: TradeDirection) -> &'static str {
    match direction {
        TradeDirection::Pay => "pay",
        TradeDirection::Receive => "request",
    }
}

/// Strictly parses a `/api/v1` wire trade direction (`"pay"` or `"receive"`).
///
/// Rejects service-internal `"request"` and any other value.
pub fn parse_trade_direction(s: &str) -> Result<TradeDirection, WireFormatError> {
    match s {
        "pay" => Ok(TradeDirection::Pay),
        "receive" => Ok(TradeDirection::Receive),
        other => Err(WireFormatError::InvalidTradeDirection(other.to_owned())),
    }
}

/// Parses a Go service-layer trade direction (`"pay"` or `"request"`) into [`TradeDirection`].
pub fn parse_service_trade_direction(s: &str) -> Result<TradeDirection, WireFormatError> {
    match s {
        "pay" => Ok(TradeDirection::Pay),
        "request" => Ok(TradeDirection::Receive),
        other => Err(WireFormatError::InvalidTradeDirection(other.to_owned())),
    }
}

/// Translates a Go service-layer `domain.FieldError.Field` name into its RFC 6901
/// API wire pointer using the exact CPS-017 §3.2 rename table.
pub fn service_field_to_api_pointer(field: &str) -> String {
    let renamed = match field {
        "amount" => "amount_minor",
        "counterparty_id" => "counterparty_member_id",
        "note" => "description",
        "price" => "price_minor",
        "type" => "kind",
        "rationale" => "reason",
        "default_credit_limit" => "default_credit_limit_minor",
        "max_tx_amount" => "max_tx_amount_minor",
        "signup_grant" => "signup_grant_minor",
        "dual_control_threshold" => "dual_control_threshold_minor",
        "limit" => "credit_limit_minor",
        "tx_id" => "transaction_id",
        other => other,
    };
    format!("/{}", escape_json_pointer_token(renamed))
}

/// Escapes a single reference token according to RFC 6901 §3 (`~` -> `~0`, `/` -> `~1`).
pub fn escape_json_pointer_token(token: &str) -> String {
    let mut out = String::with_capacity(token.len());
    for ch in token.chars() {
        match ch {
            '~' => out.push_str("~0"),
            '/' => out.push_str("~1"),
            other => out.push(other),
        }
    }
    out
}

/// Unescapes a single RFC 6901 reference token (`~1` -> `/`, `~0` -> `~`).
///
/// Fails closed on lone trailing `'~'` or unrecognized escape sequences (`~` followed by
/// anything other than `'0'` or `'1'`).
pub fn unescape_json_pointer_token(token: &str) -> Result<String, WireFormatError> {
    let mut out = String::with_capacity(token.len());
    let mut chars = token.chars();
    while let Some(ch) = chars.next() {
        if ch == '~' {
            match chars.next() {
                Some('0') => out.push('~'),
                Some('1') => out.push('/'),
                Some(_) => {
                    return Err(WireFormatError::InvalidJsonPointer(
                        "invalid escape sequence (expected ~0 or ~1)",
                    ));
                }
                None => {
                    return Err(WireFormatError::InvalidJsonPointer(
                        "dangling '~' escape at end of token",
                    ));
                }
            }
        } else {
            out.push(ch);
        }
    }
    Ok(out)
}
