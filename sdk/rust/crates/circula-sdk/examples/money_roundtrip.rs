//! Exact integer money parsing and formatting (CPS-001).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example money_roundtrip`.
//! Amounts are `i64` minor units. No floating point is involved at any step.

use circula_sdk::prelude::*;
use circula_sdk::protocol::money::{add_bounded, add_checked, sum_saturating, MAX_BALANCE};

fn main() {
    // Two decimal places: "12.34" is 1234 minor units, and formatting round-trips.
    let decimals = 2;
    let minor = parse_amount("12.34", decimals).expect("valid amount");
    assert_eq!(minor, 1234);
    assert_eq!(format_amount(minor, decimals), "12.34");
    println!("parse_amount(\"12.34\", 2) = {minor}");

    // A short fraction is right-padded, a whole number gains a zero fraction.
    assert_eq!(parse_amount("7.5", decimals), Ok(750));
    assert_eq!(format_amount(750, decimals), "7.50");
    assert_eq!(format_amount(5, decimals), "0.05");
    assert_eq!(format_amount(-1234, decimals), "-12.34");

    // Rejections carry stable codes. Too many decimals, signs and exponents all fail.
    for input in ["12.345", "-1", "+1", "1e3", "", "1.", ".5"] {
        let err: MoneyError = parse_amount(input, decimals).expect_err("must be rejected");
        println!("{input:>8?} -> {err} ({})", err.code());
    }

    // Values past i64::MAX are rejected, never wrapped.
    assert_eq!(
        parse_amount("92233720368547758.08", decimals),
        Err(MoneyError::TooLarge)
    );
    assert_eq!(
        format_amount(i64::MIN, 0),
        "-9223372036854775808",
        "i64::MIN formats without overflow"
    );

    // Overflow-safe arithmetic helpers.
    assert_eq!(add_checked(i64::MAX, 1), None);
    assert_eq!(add_bounded(MAX_BALANCE, 1), None);
    assert_eq!(add_bounded(100, -250), Some(-150));
    // Terms are summed exactly and clamped only at the end.
    assert_eq!(sum_saturating(&[i64::MAX, 1, -1]), i64::MAX);
    assert_eq!(
        sum_saturating(&[i64::MAX, i64::MAX, i64::MIN]),
        i64::MAX - 1
    );

    println!("money round trip ok");
}
