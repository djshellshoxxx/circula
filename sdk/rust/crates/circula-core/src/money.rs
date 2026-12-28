//! CPS-001 exact signed 64-bit integer money parsing, formatting, and overflow-safe arithmetic.
//!
//! Matches `internal/domain/money.go`, `internal/store/sqlite_verify.go` (`sumSaturating`),
//! and `docs/protocols/money-model.json` byte-for-byte with zero floating-point operations.

use alloc::format;
use alloc::string::String;
use core::fmt;

use serde::{Deserialize, Serialize};

/// Maximum permitted decimal places for currency minor units (DOM-005 / OQ-DOM-6).
pub const MAX_DECIMALS: u8 = 4;

/// Inclusive magnitude bound for any cached account balance (`2^62`, A3-03).
pub const MAX_BALANCE: i64 = 1_i64 << 62;

/// Maximum permitted policy amount (`2^50`).
pub const MAX_POLICY_AMOUNT: i64 = 1_i64 << 50;

/// Default per-transaction cap for new networks (`100_000_000` minor units, CPS-002 §2.1 / DEC-056).
pub const DEFAULT_MAX_TX_AMOUNT: i64 = 100_000_000;

/// Derived account balance direction on the `/api/v1` wire (API-007, CPS-017 §2.1).
///
/// ```
/// use circula_core::money::BalanceDirection;
///
/// assert_eq!(BalanceDirection::from_minor(250).as_str(), "in_credit");
/// assert_eq!(BalanceDirection::from_minor(-250).as_str(), "in_debt");
/// assert_eq!(BalanceDirection::from_minor(0).as_str(), "zero");
/// ```
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum BalanceDirection {
    /// Positive balance (`value > 0`).
    InCredit,
    /// Negative balance (`value < 0`).
    InDebt,
    /// Zero balance (`value == 0`).
    Zero,
}

impl BalanceDirection {
    /// Derives the balance direction from a signed minor-unit balance.
    pub const fn from_minor(value: i64) -> Self {
        if value > 0 {
            Self::InCredit
        } else if value < 0 {
            Self::InDebt
        } else {
            Self::Zero
        }
    }

    /// Returns the canonical wire label (`"in_credit"`, `"in_debt"`, or `"zero"`).
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::InCredit => "in_credit",
            Self::InDebt => "in_debt",
            Self::Zero => "zero",
        }
    }
}

impl fmt::Display for BalanceDirection {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Wire acceptance profile for canonical base-10 minor-unit strings (CPS-017 §2.1).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum MinorWireProfile {
    /// Signed response integer in `i64::MIN..=i64::MAX` (`"0"` or `^-?[1-9][0-9]{0,18}$`).
    Signed,
    /// Non-negative request integer in `0..=i64::MAX` (`"0"` or `^[1-9][0-9]{0,18}$`).
    NonNegative,
    /// Strictly positive request integer in `1..=i64::MAX` (`^[1-9][0-9]{0,18}$`).
    Positive,
}

/// Errors returned by [`parse_minor_wire_profile`], [`parse_minor_wire`], and [`parse_minor_wire_signed`].
///
/// Matches CPS-017 §2.1 and `internal/api/decode.go` (`parseMinor`). Never echoes untrusted input.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum MinorWireError {
    /// Input string was empty.
    Empty,
    /// Input contained leading, trailing, or embedded whitespace.
    Whitespace,
    /// Input contained a disallowed sign, decimal point, exponent, separator, or non-ASCII byte.
    InvalidSyntax,
    /// Multi-digit integer started with `'0'` (for example `"00"`, `"01"`, or `"-01"`).
    LeadingZero,
    /// Negative zero (`"-0"`) is forbidden; zero has the sole canonical spelling `"0"`.
    NegativeZero,
    /// Negative integer was supplied for a [`MinorWireProfile::NonNegative`] or [`MinorWireProfile::Positive`] field.
    NegativeNotAllowed,
    /// Zero (`"0"`) was supplied for a [`MinorWireProfile::Positive`] field.
    ZeroNotAllowed,
    /// Digit length exceeded 19 digits or the value fell outside `i64::MIN..=i64::MAX`.
    OutOfRange,
}

impl MinorWireError {
    /// Stable machine-readable Circula error code (`"validation-failed"`).
    pub const fn code(self) -> &'static str {
        "validation-failed"
    }

    /// Stable RFC 9457 field validation code (`"invalid-amount"`, CPS-017 §2.1).
    pub const fn field_code(self) -> &'static str {
        "invalid-amount"
    }

    /// Stable English validation detail string without untrusted input.
    pub const fn detail(self) -> &'static str {
        match self {
            Self::Empty => "required: a string of minor units",
            Self::Whitespace => "whitespace is not allowed",
            Self::InvalidSyntax => {
                "must be a canonical base-10 integer string without plus sign, decimal point, exponent, separator or whitespace"
            }
            Self::LeadingZero => "leading zeros are not allowed",
            Self::NegativeZero => "negative zero is not allowed",
            Self::NegativeNotAllowed => "negative amounts are not allowed",
            Self::ZeroNotAllowed => "must be greater than zero",
            Self::OutOfRange => "does not fit a signed 64-bit integer",
        }
    }
}

impl fmt::Display for MinorWireError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.detail())
    }
}

impl core::error::Error for MinorWireError {}

/// Errors returned by [`parse_amount`].
///
/// Rejection precedence matches `docs/protocols/money-model.json`:
/// `DecimalsOutOfRange` -> `Required` -> `NotANumber` -> `TooManyDecimalPlaces` -> `TooLarge`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum MoneyError {
    /// `decimals` exceeds [`MAX_DECIMALS`].
    DecimalsOutOfRange,
    /// Input was empty after trimming Go Unicode `White_Space`.
    Required,
    /// Input contained signs, exponents, non-ASCII digits, extra dots, or missing digits around a dot.
    NotANumber,
    /// Fractional part had more digits than `decimals`.
    TooManyDecimalPlaces,
    /// Parsed integer minor units exceeded `i64::MAX`.
    TooLarge,
}

impl MoneyError {
    /// Stable machine-readable Circula error code (`"validation-failed"`).
    pub const fn code(self) -> &'static str {
        "validation-failed"
    }

    /// Stable validation field name (`"decimals"` or `"amount"`).
    pub const fn field(self) -> &'static str {
        match self {
            Self::DecimalsOutOfRange => "decimals",
            Self::Required | Self::NotANumber | Self::TooManyDecimalPlaces | Self::TooLarge => {
                "amount"
            }
        }
    }

    /// Stable validation detail string matching `internal/domain/money.go`.
    pub const fn detail(self) -> &'static str {
        match self {
            Self::DecimalsOutOfRange => "out of range",
            Self::Required => "required",
            Self::NotANumber => "not a number",
            Self::TooManyDecimalPlaces => "too many decimal places",
            Self::TooLarge => "too large",
        }
    }
}

impl fmt::Display for MoneyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}: {}", self.field(), self.detail())
    }
}

impl core::error::Error for MoneyError {}

/// Matches Go's `unicode.IsSpace` / `strings.TrimSpace` exactly (the 25 Unicode `White_Space` scalar values).
const fn is_go_space(c: char) -> bool {
    matches!(
        c,
        '\t' | '\n'
            | '\x0B'
            | '\x0C'
            | '\r'
            | ' '
            | '\u{0085}'
            | '\u{00A0}'
            | '\u{1680}'
            | '\u{2000}'
            ..='\u{200A}' | '\u{2028}' | '\u{2029}' | '\u{202F}' | '\u{205F}' | '\u{3000}'
    )
}

fn all_ascii_digits(s: &str) -> bool {
    s.bytes().all(|b| b.is_ascii_digit())
}

/// Parses a non-negative decimal string (such as `"25"`, `"25.5"`, or `"25.50"`)
/// into integer minor units without floating-point arithmetic (CPS-001 / DOM-005).
///
/// Matches Go's `domain.ParseAmount` byte-for-byte:
/// - rejects `decimals > MAX_DECIMALS`
/// - trims Go Unicode `White_Space` at both ends
/// - rejects empty input, signs (`+`/`-`), exponents, non-ASCII digits, leading/trailing dots, and multiple dots
/// - rejects fractional parts longer than `decimals`
/// - right-pads shorter fractional parts with zeros
/// - rejects values exceeding `i64::MAX`
/// - accepts zero (`0`); trade callers enforce positivity separately
pub fn parse_amount(s: &str, decimals: u8) -> Result<i64, MoneyError> {
    if decimals > MAX_DECIMALS {
        return Err(MoneyError::DecimalsOutOfRange);
    }
    let trimmed = s.trim_matches(is_go_space);
    if trimmed.is_empty() {
        return Err(MoneyError::Required);
    }
    let (whole, frac, has_dot) = match trimmed.split_once('.') {
        Some((w, f)) => (w, f, true),
        None => (trimmed, "", false),
    };
    if whole.is_empty() || (has_dot && frac.is_empty()) {
        return Err(MoneyError::NotANumber);
    }
    if !all_ascii_digits(whole) || !all_ascii_digits(frac) {
        return Err(MoneyError::NotANumber);
    }
    let dec = usize::from(decimals);
    if frac.len() > dec {
        return Err(MoneyError::TooManyDecimalPlaces);
    }

    let pad_zeros = dec - frac.len();
    let whole_sig = whole.trim_start_matches('0');

    let mut acc: i64 = 0;
    if !whole_sig.is_empty() {
        // Maximum decimal length of i64::MAX (9223372036854775807) is 19 digits.
        if whole_sig.len().saturating_add(dec) > 19 {
            return Err(MoneyError::TooLarge);
        }
        for b in whole_sig.bytes() {
            acc = acc
                .checked_mul(10)
                .and_then(|v| v.checked_add(i64::from(b - b'0')))
                .ok_or(MoneyError::TooLarge)?;
        }
        for b in frac.bytes() {
            acc = acc
                .checked_mul(10)
                .and_then(|v| v.checked_add(i64::from(b - b'0')))
                .ok_or(MoneyError::TooLarge)?;
        }
        for _ in 0..pad_zeros {
            acc = acc.checked_mul(10).ok_or(MoneyError::TooLarge)?;
        }
        Ok(acc)
    } else {
        let frac_sig = frac.trim_start_matches('0');
        if frac_sig.is_empty() {
            return Ok(0);
        }
        for b in frac_sig.bytes() {
            acc = acc
                .checked_mul(10)
                .and_then(|v| v.checked_add(i64::from(b - b'0')))
                .ok_or(MoneyError::TooLarge)?;
        }
        for _ in 0..pad_zeros {
            acc = acc.checked_mul(10).ok_or(MoneyError::TooLarge)?;
        }
        Ok(acc)
    }
}

/// Formats signed integer minor units as a decimal string with exactly `decimals`
/// fractional digits (CPS-001).
///
/// Matches Go's `domain.FormatAmount`, including negative values and `i64::MIN`.
pub fn format_amount(v: i64, decimals: u8) -> String {
    let neg = v < 0;
    let mag: u64 = v.unsigned_abs();
    let mut s = format!("{mag}");
    let dec = usize::from(decimals);
    if dec > 0 {
        if s.len() <= dec {
            let pad = dec - s.len() + 1;
            let mut padded = String::with_capacity(pad + s.len() + 2);
            for _ in 0..pad {
                padded.push('0');
            }
            padded.push_str(&s);
            s = padded;
        }
        let split = s.len() - dec;
        let mut out = String::with_capacity(s.len() + 1 + usize::from(neg));
        if neg {
            out.push('-');
        }
        out.push_str(&s[..split]);
        out.push('.');
        out.push_str(&s[split..]);
        out
    } else if neg {
        let mut out = String::with_capacity(s.len() + 1);
        out.push('-');
        out.push_str(&s);
        out
    } else {
        s
    }
}

/// Parses a strict canonical base-10 minor-unit wire string under `profile` (CPS-017 §2.1).
///
/// Enforces exact ASCII digits without whitespace, `+`, decimal points, exponents,
/// separators, leading zeros, or `"-0"`, fitting in `i64`. Every accepted string
/// roundtrips verbatim through [`format_minor_wire`].
///
/// ```
/// use circula_core::money::{
///     format_minor_wire, parse_minor_wire_profile, MinorWireError, MinorWireProfile,
/// };
///
/// assert_eq!(parse_minor_wire_profile("-500", MinorWireProfile::Signed), Ok(-500));
/// assert_eq!(parse_minor_wire_profile("0", MinorWireProfile::NonNegative), Ok(0));
/// assert_eq!(
///     parse_minor_wire_profile("0", MinorWireProfile::Positive),
///     Err(MinorWireError::ZeroNotAllowed)
/// );
/// assert_eq!(format_minor_wire(-500), "-500");
/// ```
pub fn parse_minor_wire_profile(
    input: &str,
    profile: MinorWireProfile,
) -> Result<i64, MinorWireError> {
    if input.is_empty() {
        return Err(MinorWireError::Empty);
    }
    if input.chars().any(char::is_whitespace) {
        return Err(MinorWireError::Whitespace);
    }
    let (negative, digits) = match input.strip_prefix('-') {
        Some(rest) => (true, rest),
        None => (false, input),
    };
    if digits.is_empty() || !all_ascii_digits(digits) {
        return Err(MinorWireError::InvalidSyntax);
    }
    if digits.len() > 1 && digits.starts_with('0') {
        return Err(MinorWireError::LeadingZero);
    }
    if negative && digits == "0" {
        return Err(MinorWireError::NegativeZero);
    }
    if digits.len() > 19 {
        return Err(MinorWireError::OutOfRange);
    }
    let value = input
        .parse::<i64>()
        .map_err(|_| MinorWireError::OutOfRange)?;
    match profile {
        MinorWireProfile::Signed => Ok(value),
        MinorWireProfile::NonNegative => {
            if value < 0 {
                Err(MinorWireError::NegativeNotAllowed)
            } else {
                Ok(value)
            }
        }
        MinorWireProfile::Positive => {
            if value < 0 {
                Err(MinorWireError::NegativeNotAllowed)
            } else if value == 0 {
                Err(MinorWireError::ZeroNotAllowed)
            } else {
                Ok(value)
            }
        }
    }
}

/// Parses an inbound request minor-unit wire string (`internal/api/decode.go`: `parseMinor`).
///
/// Uses [`MinorWireProfile::NonNegative`] when `allow_zero` is `true`, and
/// [`MinorWireProfile::Positive`] when `allow_zero` is `false`.
///
/// ```
/// use circula_core::money::{parse_minor_wire, MinorWireError};
///
/// assert_eq!(parse_minor_wire("1250", false), Ok(1250));
/// assert_eq!(parse_minor_wire("0", true), Ok(0));
/// assert_eq!(parse_minor_wire("01", true), Err(MinorWireError::LeadingZero));
/// ```
pub fn parse_minor_wire(input: &str, allow_zero: bool) -> Result<i64, MinorWireError> {
    let profile = if allow_zero {
        MinorWireProfile::NonNegative
    } else {
        MinorWireProfile::Positive
    };
    parse_minor_wire_profile(input, profile)
}

/// Parses an outbound signed minor-unit wire string (`i64::MIN..=i64::MAX`, CPS-017 §2.1).
///
/// ```
/// use circula_core::money::parse_minor_wire_signed;
///
/// assert_eq!(parse_minor_wire_signed("-9223372036854775808"), Ok(i64::MIN));
/// assert_eq!(parse_minor_wire_signed("0"), Ok(0));
/// ```
pub fn parse_minor_wire_signed(input: &str) -> Result<i64, MinorWireError> {
    parse_minor_wire_profile(input, MinorWireProfile::Signed)
}

/// Formats any signed 64-bit minor-unit value as a canonical base-10 wire string,
/// including `i64::MIN` (CPS-017 §2.1, matching Go `strconv.FormatInt(v, 10)`).
///
/// ```
/// use circula_core::money::format_minor_wire;
///
/// assert_eq!(format_minor_wire(0), "0");
/// assert_eq!(format_minor_wire(-500), "-500");
/// assert_eq!(format_minor_wire(i64::MIN), "-9223372036854775808");
/// ```
pub fn format_minor_wire(value: i64) -> String {
    format!("{value}")
}

/// Checked signed 64-bit addition returning `None` on overflow.
pub const fn add_checked(a: i64, b: i64) -> Option<i64> {
    a.checked_add(b)
}

/// Checked addition bounded to `[-MAX_BALANCE, MAX_BALANCE]` (A3-03).
///
/// Validates the resulting sum only (matching Go's `domain.AddBounded`).
pub const fn add_bounded(balance: i64, delta: i64) -> Option<i64> {
    match balance.checked_add(delta) {
        Some(next) if next >= -MAX_BALANCE && next <= MAX_BALANCE => Some(next),
        _ => None,
    }
}

/// Exact `i128` accumulation of a slice of `i64` values, clamped to `[i64::MIN, i64::MAX]`
/// only after all terms have been summed.
///
/// Matches `internal/store/sqlite_verify.go` (`sumSaturating`): intermediate prefix
/// overflows that later cancel out produce the exact mathematical sum rather than
/// saturating prematurely.
pub fn sum_saturating(values: &[i64]) -> i64 {
    let mut total: i128 = 0;
    for &v in values {
        total += i128::from(v);
    }
    if total > i128::from(i64::MAX) {
        i64::MAX
    } else if total < i128::from(i64::MIN) {
        i64::MIN
    } else {
        total as i64
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;
    use proptest::prelude::*;

    #[test]
    fn money_error_is_core_error() {
        let errors = [
            MoneyError::DecimalsOutOfRange,
            MoneyError::Required,
            MoneyError::NotANumber,
            MoneyError::TooManyDecimalPlaces,
            MoneyError::TooLarge,
        ];
        for e in errors {
            let dyn_err: &dyn core::error::Error = &e;
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn minor_wire_error_is_core_error_and_never_echoes_input() {
        const SECRET: &str = "secret-wire-7f3a";
        let err = parse_minor_wire(SECRET, true).unwrap_err();
        assert_eq!(err, MinorWireError::InvalidSyntax);
        let dyn_err: &dyn core::error::Error = &err;
        assert!(!dyn_err.to_string().contains(SECRET));
        assert!(!dyn_err.to_string().contains("without sign,"));
        assert!(dyn_err.source().is_none());
        assert_eq!(
            parse_minor_wire_signed("+1"),
            Err(MinorWireError::InvalidSyntax)
        );
    }

    #[test]
    fn parse_and_format_edge_cases() {
        assert_eq!(parse_amount("25.5", 2), Ok(2550));
        assert_eq!(parse_amount("\u{00a0}00.0000\u{2003}", 4), Ok(0));
        assert_eq!(parse_amount("922337203685477.5807", 4), Ok(i64::MAX));
        assert_eq!(
            parse_amount("922337203685477.5808", 4),
            Err(MoneyError::TooLarge)
        );
        assert_eq!(parse_amount("", 5), Err(MoneyError::DecimalsOutOfRange));
        assert_eq!(parse_amount(" \t", 2), Err(MoneyError::Required));
        assert_eq!(parse_amount("1.", 2), Err(MoneyError::NotANumber));
        assert_eq!(parse_amount(".1", 2), Err(MoneyError::NotANumber));
        assert_eq!(parse_amount("1..2", 2), Err(MoneyError::NotANumber));
        assert_eq!(
            parse_amount("1.000", 2),
            Err(MoneyError::TooManyDecimalPlaces)
        );
        assert_eq!(parse_amount("\u{0661}", 0), Err(MoneyError::NotANumber));
        assert_eq!(parse_amount("\u{001c}1", 0), Err(MoneyError::NotANumber));
        assert_eq!(parse_amount("-0", 0), Err(MoneyError::NotANumber));
        assert_eq!(parse_amount("+1", 0), Err(MoneyError::NotANumber));
        assert_eq!(parse_amount("1e2", 0), Err(MoneyError::NotANumber));

        // Very long leading zeros must still parse cleanly without overflow or huge allocations.
        let mut long_zeros = "0".repeat(5000);
        long_zeros.push('1');
        assert_eq!(parse_amount(&long_zeros, 2), Ok(100));
        assert_eq!(
            parse_amount(&"9".repeat(5000), 0),
            Err(MoneyError::TooLarge)
        );

        assert_eq!(format_amount(i64::MIN, 4), "-922337203685477.5808");
        assert_eq!(format_amount(i64::MIN, 0), "-9223372036854775808");
        assert_eq!(format_amount(-1, 2), "-0.01");
        assert_eq!(format_amount(0, 4), "0.0000");
        assert_eq!(format_amount(0, 0), "0");
    }

    #[test]
    fn go_unicode_whitespace_exact_set() {
        let mut count = 0usize;
        for cp in 0_u32..=0x10_FFFF {
            if let Some(c) = char::from_u32(cp) {
                if is_go_space(c) {
                    count += 1;
                    let s = format!("{c}42{c}");
                    assert_eq!(parse_amount(&s, 0), Ok(42));
                }
            }
        }
        // Go unicode.IsSpace / Unicode White_Space has exactly 25 code points.
        assert_eq!(count, 25);
        for non_space in [
            '\u{001C}', '\u{001D}', '\u{001E}', '\u{001F}', '\u{180E}', '\u{200B}', '\u{FEFF}',
        ] {
            let s = format!("{non_space}1");
            assert_eq!(parse_amount(&s, 0), Err(MoneyError::NotANumber));
        }
    }

    #[test]
    fn checked_bounded_and_sum_saturating() {
        assert_eq!(add_checked(i64::MAX, 1), None);
        assert_eq!(add_checked(i64::MIN, -1), None);
        assert_eq!(add_checked(i64::MIN, i64::MAX), Some(-1));

        assert_eq!(add_bounded(MAX_BALANCE - 1, 1), Some(MAX_BALANCE));
        assert_eq!(add_bounded(MAX_BALANCE, 1), None);
        assert_eq!(add_bounded(-MAX_BALANCE, -1), None);
        assert_eq!(add_bounded(i64::MAX, -i64::MAX), Some(0));

        // Intermediate overflow cancels back to zero.
        assert_eq!(
            sum_saturating(&[MAX_BALANCE, MAX_BALANCE, -MAX_BALANCE, -MAX_BALANCE]),
            0
        );
        assert_eq!(sum_saturating(&[i64::MAX, i64::MAX, -i64::MAX]), i64::MAX);
        assert_eq!(sum_saturating(&[i64::MAX, 1]), i64::MAX);
        assert_eq!(sum_saturating(&[i64::MIN, -1]), i64::MIN);
        assert_eq!(sum_saturating(&[]), 0);
    }

    proptest! {
        #[test]
        fn prop_format_parse_roundtrip_nonnegative(v in 0_i64..=i64::MAX, decimals in 0_u8..=MAX_DECIMALS) {
            let formatted = format_amount(v, decimals);
            let parsed = parse_amount(&formatted, decimals).expect("formatted nonnegative must parse");
            prop_assert_eq!(parsed, v);
        }

        #[test]
        fn prop_format_negative_has_minus_and_same_magnitude(v in i64::MIN..0_i64, decimals in 0_u8..=MAX_DECIMALS) {
            let formatted = format_amount(v, decimals);
            prop_assert!(formatted.starts_with('-'));
            if v > i64::MIN {
                let pos = format_amount(-v, decimals);
                prop_assert_eq!(&formatted[1..], pos.as_str());
                // Negative strings must always be rejected by parse_amount.
                prop_assert_eq!(parse_amount(&formatted, decimals), Err(MoneyError::NotANumber));
            }
        }

        #[test]
        fn prop_parse_trims_go_whitespace(v in 0_i64..=1_000_000_000_i64, decimals in 0_u8..=MAX_DECIMALS) {
            let formatted = format_amount(v, decimals);
            let padded = format!("\u{00a0}\t {formatted} \u{2003}\r\n");
            prop_assert_eq!(parse_amount(&padded, decimals), Ok(v));
        }

        #[test]
        fn prop_sum_saturating_order_independent(values in prop::collection::vec(any::<i64>(), 0..64)) {
            let fwd = sum_saturating(&values);
            let mut rev = values.clone();
            rev.reverse();
            prop_assert_eq!(fwd, sum_saturating(&rev));

            // Exact reference check in i128.
            let exact: i128 = values.iter().map(|&x| i128::from(x)).sum();
            let expected = exact.clamp(i128::from(i64::MIN), i128::from(i64::MAX)) as i64;
            prop_assert_eq!(fwd, expected);
        }

        #[test]
        fn prop_add_bounded_respects_bounds(a in any::<i64>(), b in any::<i64>()) {
            let exact = i128::from(a) + i128::from(b);
            let res = add_bounded(a, b);
            if exact >= i128::from(-MAX_BALANCE) && exact <= i128::from(MAX_BALANCE) {
                prop_assert_eq!(res, Some(exact as i64));
            } else {
                prop_assert_eq!(res, None);
            }
        }
    }
}
