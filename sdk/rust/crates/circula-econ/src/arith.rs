//! Exact integer arithmetic helpers shared across `circula-econ` modules.
//!
//! Matches `internal/econ/arith.go` with zero floating-point operations.

/// One unit (`1.0`) in basis points (`10_000`).
pub const BP_SCALE: i64 = 10_000;

/// Exact `(a * b) / c` truncated toward zero, returning `None` on division by zero
/// or when the quotient does not fit in `i64`.
///
/// Since `|a * b| <= 2^126 < i128::MAX`, the intermediate `i128` product never overflows.
pub(crate) fn mul_div_trunc(a: i64, b: i64, c: i64) -> Option<i64> {
    if c == 0 {
        return None;
    }
    let prod = i128::from(a) * i128::from(b);
    let q = prod / i128::from(c);
    i64::try_from(q).ok()
}

/// Checked signed 64-bit addition returning `None` on overflow.
pub(crate) const fn add_checked(a: i64, b: i64) -> Option<i64> {
    a.checked_add(b)
}
