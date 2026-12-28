//! Zeroizing secret containers and constant-time comparison helpers.

use alloc::boxed::Box;
use alloc::vec::Vec;
use core::fmt;
use subtle::{Choice, ConstantTimeEq};
use zeroize::{Zeroize, ZeroizeOnDrop, Zeroizing};

/// Errors returned when constructing secret key containers.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum SecretKeyError {
    /// Input byte length did not match the required key length.
    InvalidLength {
        /// Expected byte length.
        expected: usize,
        /// Actual byte length supplied.
        actual: usize,
    },
    /// Input string was not valid hexadecimal.
    InvalidHex,
}

impl fmt::Display for SecretKeyError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidLength { expected, actual } => {
                write!(
                    f,
                    "invalid secret key length: expected {expected} bytes, got {actual}"
                )
            }
            Self::InvalidHex => f.write_str("invalid hexadecimal encoding for secret"),
        }
    }
}

impl core::error::Error for SecretKeyError {}

/// Variable-length secret byte container that zeroizes its heap buffer on drop
/// and redacts [`fmt::Debug`] output.
///
/// Stores an exact-sized `Box<[u8]>` so there is no unzeroed spare-capacity tail
/// on the heap.
#[derive(Zeroize, ZeroizeOnDrop)]
pub struct SecretBytes {
    inner: Box<[u8]>,
}

impl SecretBytes {
    /// Copies `bytes` into an exact-sized, zeroizing heap allocation.
    pub fn new(bytes: impl AsRef<[u8]>) -> Self {
        Self {
            inner: Box::<[u8]>::from(bytes.as_ref()),
        }
    }

    /// Takes ownership of `vec`, zeroizing any spare-capacity source buffer if
    /// reallocation is required to shrink to an exact-sized slice.
    pub fn from_vec(mut vec: Vec<u8>) -> Self {
        if vec.len() == vec.capacity() {
            Self {
                inner: vec.into_boxed_slice(),
            }
        } else {
            let inner = Box::<[u8]>::from(vec.as_slice());
            vec.zeroize();
            Self { inner }
        }
    }

    /// Decodes a hexadecimal string into a [`SecretBytes`] container in
    /// constant time over the input characters (no lookup tables or early exit
    /// on invalid nibbles).
    pub fn from_hex(hex_str: &str) -> Result<Self, SecretKeyError> {
        let bytes = hex_str.as_bytes();
        if bytes.len() % 2 != 0 {
            return Err(SecretKeyError::InvalidHex);
        }
        let mut buf = Zeroizing::new(alloc::vec![0u8; bytes.len() / 2]);
        if !ct_decode_hex_slice(bytes, &mut buf) {
            return Err(SecretKeyError::InvalidHex);
        }
        Ok(Self::from_vec(core::mem::take(&mut *buf)))
    }

    /// Explicitly exposes the underlying secret byte slice.
    pub fn expose_secret(&self) -> &[u8] {
        &self.inner
    }

    /// Returns the length in bytes of the contained secret.
    pub fn len(&self) -> usize {
        self.inner.len()
    }

    /// Returns `true` when the contained secret is empty.
    pub fn is_empty(&self) -> bool {
        self.inner.is_empty()
    }

    /// Compares two secrets in constant time.
    pub fn ct_eq(&self, other: &Self) -> Choice {
        self.inner.as_ref().ct_eq(other.inner.as_ref())
    }

    /// Compares this secret against a raw byte slice in constant time.
    pub fn ct_eq_bytes(&self, other: &[u8]) -> Choice {
        self.inner.as_ref().ct_eq(other)
    }

    /// Explicitly creates a new [`SecretBytes`] copy with its own zeroize-on-drop lifecycle.
    pub fn clone_secret(&self) -> Self {
        Self::new(&self.inner)
    }
}

impl fmt::Debug for SecretBytes {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SecretBytes([REDACTED])")
    }
}

impl ConstantTimeEq for SecretBytes {
    fn ct_eq(&self, other: &Self) -> Choice {
        SecretBytes::ct_eq(self, other)
    }
}

impl PartialEq for SecretBytes {
    fn eq(&self, other: &Self) -> bool {
        bool::from(self.ct_eq(other))
    }
}

impl Eq for SecretBytes {}

/// Fixed-size 32-byte secret key container that zeroizes on drop and redacts
/// [`fmt::Debug`] output.
#[derive(Zeroize, ZeroizeOnDrop)]
pub struct SecretKey32 {
    inner: [u8; Self::LEN],
}

impl SecretKey32 {
    /// Exact byte length of a [`SecretKey32`].
    pub const LEN: usize = 32;

    /// Wraps a 32-byte array as a zeroizing secret key.
    pub fn from_bytes(bytes: [u8; Self::LEN]) -> Self {
        Self { inner: bytes }
    }

    /// Copies `bytes` into a new [`SecretKey32`] and immediately zeroizes `bytes`.
    pub fn from_array_mut(bytes: &mut [u8; Self::LEN]) -> Self {
        let inner = *bytes;
        bytes.zeroize();
        Self { inner }
    }

    /// Copies a 32-byte slice into a [`SecretKey32`], rejecting any other length.
    pub fn from_slice(slice: &[u8]) -> Result<Self, SecretKeyError> {
        if slice.len() != Self::LEN {
            return Err(SecretKeyError::InvalidLength {
                expected: Self::LEN,
                actual: slice.len(),
            });
        }
        let mut inner = [0u8; Self::LEN];
        inner.copy_from_slice(slice);
        Ok(Self { inner })
    }

    /// Decodes a 64-character hexadecimal string into a [`SecretKey32`] in
    /// constant time over the input characters (no lookup tables or early exit
    /// on invalid nibbles).
    pub fn from_hex(hex_str: &str) -> Result<Self, SecretKeyError> {
        let bytes = hex_str.as_bytes();
        if bytes.len() % 2 != 0 {
            return Err(SecretKeyError::InvalidHex);
        }
        if bytes.len() != Self::LEN * 2 {
            return if ct_is_valid_hex(bytes) {
                Err(SecretKeyError::InvalidLength {
                    expected: Self::LEN,
                    actual: bytes.len() / 2,
                })
            } else {
                Err(SecretKeyError::InvalidHex)
            };
        }
        let mut buf = Zeroizing::new([0u8; Self::LEN]);
        if !ct_decode_hex_slice(bytes, buf.as_mut_slice()) {
            return Err(SecretKeyError::InvalidHex);
        }
        Ok(Self::from_array_mut(&mut buf))
    }

    /// Explicitly exposes the underlying 32-byte key array.
    pub fn expose_secret(&self) -> &[u8; Self::LEN] {
        &self.inner
    }

    /// Compares two 32-byte keys in constant time.
    pub fn ct_eq(&self, other: &Self) -> Choice {
        self.inner.ct_eq(&other.inner)
    }

    /// Explicitly creates a new [`SecretKey32`] copy with its own zeroize-on-drop lifecycle.
    pub fn clone_secret(&self) -> Self {
        Self { inner: self.inner }
    }
}

impl fmt::Debug for SecretKey32 {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("SecretKey32([REDACTED])")
    }
}

impl ConstantTimeEq for SecretKey32 {
    fn ct_eq(&self, other: &Self) -> Choice {
        SecretKey32::ct_eq(self, other)
    }
}

impl PartialEq for SecretKey32 {
    fn eq(&self, other: &Self) -> bool {
        bool::from(self.ct_eq(other))
    }
}

impl Eq for SecretKey32 {}

/// Compares two byte slices in constant time using [`subtle::ConstantTimeEq`].
pub fn ct_eq_slices(a: &[u8], b: &[u8]) -> bool {
    bool::from(a.ct_eq(b))
}

/// Branchless constant-time range predicate for `b in lo..=hi`.
///
/// Returns `0xFF` when `lo <= b <= hi`, or `0x00` otherwise, using only signed
/// 16-bit arithmetic and sign-bit broadcast (no branches, no lookup tables).
#[inline(always)]
fn ct_in_range(b: u8, lo: u8, hi: u8) -> u8 {
    let x = i16::from(b);
    let ge_lo = i16::from(lo) - 1 - x; // < 0 iff x >= lo
    let le_hi = x - (i16::from(hi) + 1); // < 0 iff x <= hi
    ((ge_lo & le_hi) >> 15) as u8
}

/// Branchless constant-time ASCII hex nibble decoder (`0-9`, `a-f`, `A-F`).
///
/// Returns `(nibble_0_to_15, valid_mask)` where `valid_mask` is `0xFF` for
/// valid ASCII hex bytes and `0x00` (with `nibble == 0`) otherwise.
#[inline(always)]
fn ct_decode_hex_nibble(b: u8) -> (u8, u8) {
    let is_digit = ct_in_range(b, b'0', b'9');
    let is_lower = ct_in_range(b, b'a', b'f');
    let is_upper = ct_in_range(b, b'A', b'F');

    let valid = is_digit | is_lower | is_upper;
    let val = (is_digit & b.wrapping_sub(b'0'))
        | (is_lower & b.wrapping_sub(b'a' - 10))
        | (is_upper & b.wrapping_sub(b'A' - 10));
    (val, valid)
}

/// Branchless constant-time lowercase-only ASCII hex nibble decoder (`0-9`, `a-f`).
///
/// Returns `(nibble_0_to_15, valid_mask)` where `valid_mask` is `0xFF` for
/// valid lowercase ASCII hex bytes and `0x00` (with `nibble == 0`) otherwise.
#[inline(always)]
fn ct_decode_hex_lower_nibble(b: u8) -> (u8, u8) {
    let is_digit = ct_in_range(b, b'0', b'9');
    let is_lower = ct_in_range(b, b'a', b'f');

    let valid = is_digit | is_lower;
    let val = (is_digit & b.wrapping_sub(b'0')) | (is_lower & b.wrapping_sub(b'a' - 10));
    (val, valid)
}

/// Decodes ASCII hexadecimal bytes (`0-9`, `a-f`, `A-F`) into `out` in constant
/// time over the input byte values (no early exit on invalid characters, no
/// lookup tables). Length is treated as public.
pub(crate) fn ct_decode_hex_slice(hex_bytes: &[u8], out: &mut [u8]) -> bool {
    if hex_bytes.len() != out.len().saturating_mul(2) {
        return false;
    }
    let mut valid_mask = 0xFFu8;
    for (dst, pair) in out.iter_mut().zip(hex_bytes.chunks_exact(2)) {
        let (hi, hi_ok) = ct_decode_hex_nibble(pair[0]);
        let (lo, lo_ok) = ct_decode_hex_nibble(pair[1]);
        valid_mask &= hi_ok & lo_ok;
        *dst = (hi << 4) | lo;
    }
    bool::from(Choice::from(valid_mask & 1))
}

/// Decodes lowercase-only ASCII hexadecimal bytes (`0-9`, `a-f`) into `out` in
/// constant time over the input byte values (no early exit on invalid
/// characters, no lookup tables). Length is treated as public.
pub(crate) fn ct_decode_hex_lower_slice(hex_bytes: &[u8], out: &mut [u8]) -> bool {
    if hex_bytes.len() != out.len().saturating_mul(2) {
        return false;
    }
    let mut valid_mask = 0xFFu8;
    for (dst, pair) in out.iter_mut().zip(hex_bytes.chunks_exact(2)) {
        let (hi, hi_ok) = ct_decode_hex_lower_nibble(pair[0]);
        let (lo, lo_ok) = ct_decode_hex_lower_nibble(pair[1]);
        valid_mask &= hi_ok & lo_ok;
        *dst = (hi << 4) | lo;
    }
    bool::from(Choice::from(valid_mask & 1))
}

fn ct_is_valid_hex(hex_bytes: &[u8]) -> bool {
    let mut valid_mask = 0xFFu8;
    for &b in hex_bytes {
        let (_, ok) = ct_decode_hex_nibble(b);
        valid_mask &= ok;
    }
    bool::from(Choice::from(valid_mask & 1))
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::format;
    use alloc::vec;

    #[test]
    fn secret_bytes_debug_is_redacted() {
        let s = SecretBytes::new(b"super-secret-backup-key-9999");
        let rendered = format!("{s:?}");
        assert_eq!(rendered, "SecretBytes([REDACTED])");
        assert!(!rendered.contains("super-secret"));
    }

    #[test]
    fn secret_key32_debug_is_redacted() {
        let k = SecretKey32::from_bytes([0xAB; 32]);
        let rendered = format!("{k:?}");
        assert_eq!(rendered, "SecretKey32([REDACTED])");
        assert!(!rendered.contains("171"));
        assert!(!rendered.contains("ab"));
    }

    #[test]
    fn secret_bytes_expose_len_and_ct_eq() {
        let a = SecretBytes::new(b"token-alpha");
        let b = SecretBytes::new(b"token-alpha");
        let c = SecretBytes::new(b"token-beta!");
        let short = SecretBytes::new(b"tok");

        assert_eq!(a.expose_secret(), b"token-alpha");
        assert_eq!(a.len(), 11);
        assert!(!a.is_empty());
        assert!(SecretBytes::new([]).is_empty());

        assert!(bool::from(a.ct_eq(&b)));
        assert!(bool::from(a.ct_eq_bytes(b"token-alpha")));
        assert!(!bool::from(a.ct_eq(&c)));
        assert!(!bool::from(a.ct_eq(&short)));
        assert_eq!(a, b);
        assert_ne!(a, c);
        assert_eq!(a.clone_secret(), a);
    }

    #[test]
    fn secret_bytes_from_vec_handles_exact_and_excess_capacity() {
        let exact = vec![0x11, 0x22, 0x33];
        let s_exact = SecretBytes::from_vec(exact);
        assert_eq!(s_exact.expose_secret(), &[0x11, 0x22, 0x33]);

        let mut with_spare = Vec::with_capacity(64);
        with_spare.extend_from_slice(&[0x44, 0x55, 0x66, 0x77]);
        let s_spare = SecretBytes::from_vec(with_spare);
        assert_eq!(s_spare.expose_secret(), &[0x44, 0x55, 0x66, 0x77]);
    }

    #[test]
    fn secret_bytes_from_hex_and_errors() {
        let s = SecretBytes::from_hex("deadbeef").expect("valid hex");
        assert_eq!(s.expose_secret(), &[0xde, 0xad, 0xbe, 0xef]);
        assert_eq!(
            SecretBytes::from_hex("not-hex!"),
            Err(SecretKeyError::InvalidHex)
        );
        assert_eq!(
            SecretBytes::from_hex("abc"),
            Err(SecretKeyError::InvalidHex)
        );
    }

    #[test]
    fn secret_key32_constructors_zeroize_source_and_validate_length() {
        let mut raw = [0x5A; 32];
        let key = SecretKey32::from_array_mut(&mut raw);
        assert_eq!(raw, [0u8; 32], "source array must be zeroized immediately");
        assert_eq!(key.expose_secret(), &[0x5A; 32]);

        let from_slice = SecretKey32::from_slice(&[0x5A; 32]).expect("32-byte slice");
        assert!(bool::from(key.ct_eq(&from_slice)));
        assert_eq!(key, from_slice);

        let wrong_len = SecretKey32::from_slice(&[0x5A; 31]);
        assert_eq!(
            wrong_len,
            Err(SecretKeyError::InvalidLength {
                expected: 32,
                actual: 31
            })
        );

        let hex_64 = "5a".repeat(32);
        let from_hex = SecretKey32::from_hex(&hex_64).expect("64-char hex");
        assert_eq!(from_hex, key);

        assert_eq!(
            SecretKey32::from_hex("5a".repeat(16).as_str()),
            Err(SecretKeyError::InvalidLength {
                expected: 32,
                actual: 16
            })
        );
        assert_eq!(
            SecretKey32::from_hex("zz".repeat(32).as_str()),
            Err(SecretKeyError::InvalidHex)
        );
        // Partial decode failure (first 31 bytes valid hex, last byte invalid) must fail cleanly
        let partial_bad = alloc::format!("{}zz", "5a".repeat(31));
        assert_eq!(
            SecretKey32::from_hex(&partial_bad),
            Err(SecretKeyError::InvalidHex)
        );
        assert_eq!(
            SecretKey32::from_hex("zz".repeat(16).as_str()),
            Err(SecretKeyError::InvalidHex)
        );
        assert_eq!(
            SecretKey32::from_hex("5a5"),
            Err(SecretKeyError::InvalidHex)
        );
        assert_eq!(
            SecretBytes::from_hex("deadbezz"),
            Err(SecretKeyError::InvalidHex)
        );
    }

    #[test]
    fn secret_containers_zeroize_explicitly() {
        let mut sb = SecretBytes::new(b"wipe-me-now");
        sb.zeroize();
        assert!(sb.expose_secret().iter().all(|&b| b == 0));

        let mut sk = SecretKey32::from_bytes([0xFF; 32]);
        sk.zeroize();
        assert_eq!(sk.expose_secret(), &[0u8; 32]);
    }

    #[test]
    fn ct_eq_slices_matches_and_rejects() {
        assert!(ct_eq_slices(b"digest-1234", b"digest-1234"));
        assert!(!ct_eq_slices(b"digest-1234", b"digest-1235"));
        assert!(!ct_eq_slices(b"digest-1234", b"digest-123"));
    }

    #[test]
    fn secret_types_implement_zeroize_and_zeroize_on_drop() {
        fn assert_zeroize_traits<T: Zeroize + ZeroizeOnDrop>() {}
        assert_zeroize_traits::<SecretBytes>();
        assert_zeroize_traits::<SecretKey32>();
    }

    #[test]
    fn ct_decode_hex_nibble_matches_spec_for_all_256_bytes() {
        for b in 0u8..=255u8 {
            let expected_any = match b {
                b'0'..=b'9' => Some(b - b'0'),
                b'a'..=b'f' => Some(b - b'a' + 10),
                b'A'..=b'F' => Some(b - b'A' + 10),
                _ => None,
            };
            let (val, valid) = ct_decode_hex_nibble(b);
            match expected_any {
                Some(n) => {
                    assert_eq!(valid, 0xFF, "byte 0x{b:02x} should be valid hex");
                    assert_eq!(val, n, "byte 0x{b:02x} nibble mismatch");
                }
                None => {
                    assert_eq!(valid, 0x00, "byte 0x{b:02x} should be invalid hex");
                    assert_eq!(val, 0, "byte 0x{b:02x} invalid nibble should mask to 0");
                }
            }

            let expected_lower = match b {
                b'0'..=b'9' => Some(b - b'0'),
                b'a'..=b'f' => Some(b - b'a' + 10),
                _ => None,
            };
            let (lval, lvalid) = ct_decode_hex_lower_nibble(b);
            match expected_lower {
                Some(n) => {
                    assert_eq!(lvalid, 0xFF, "byte 0x{b:02x} should be valid lowercase hex");
                    assert_eq!(lval, n, "byte 0x{b:02x} lowercase nibble mismatch");
                }
                None => {
                    assert_eq!(
                        lvalid, 0x00,
                        "byte 0x{b:02x} should be invalid lowercase hex"
                    );
                    assert_eq!(
                        lval, 0,
                        "byte 0x{b:02x} invalid lowercase nibble should mask to 0"
                    );
                }
            }
        }
    }

    #[test]
    fn ct_hex_decoding_handles_case_boundaries_and_rejects_invalid_inputs() {
        // All 16 hex nibbles in both lowercase and uppercase.
        let lower = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
        let upper = "0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF";
        let mixed = "0123456789aBcDeF0123456789AbCdEf0123456789aBcDeF0123456789AbCdEf";
        let want: [u8; 32] = [
            0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab,
            0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67,
            0x89, 0xab, 0xcd, 0xef,
        ];

        for input in [lower, upper, mixed] {
            let sb = SecretBytes::from_hex(input).expect("valid hex SecretBytes");
            assert_eq!(sb.expose_secret(), &want);
            let sk = SecretKey32::from_hex(input).expect("valid hex SecretKey32");
            assert_eq!(sk.expose_secret(), &want);
        }

        // Empty input: SecretBytes allows empty; SecretKey32 returns InvalidLength { 32, 0 }.
        assert_eq!(
            SecretBytes::from_hex("").unwrap().expose_secret(),
            &[] as &[u8]
        );
        assert_eq!(
            SecretKey32::from_hex(""),
            Err(SecretKeyError::InvalidLength {
                expected: 32,
                actual: 0,
            })
        );

        // Too long valid hex -> InvalidLength for SecretKey32.
        assert_eq!(
            SecretKey32::from_hex(&"ab".repeat(33)),
            Err(SecretKeyError::InvalidLength {
                expected: 32,
                actual: 33,
            })
        );

        // Adjacent non-hex ASCII boundary characters ('/', ':', '@', 'G', '`', 'g') rejected.
        for bad_ch in ['/', ':', '@', 'G', '`', 'g', ' ', '\0', '\n'] {
            let mut s = lower.as_bytes().to_vec();
            s[0] = bad_ch as u8;
            let bad_start = core::str::from_utf8(&s).unwrap();
            assert_eq!(
                SecretKey32::from_hex(bad_start),
                Err(SecretKeyError::InvalidHex)
            );
            assert_eq!(
                SecretBytes::from_hex(bad_start),
                Err(SecretKeyError::InvalidHex)
            );

            let mut s_end = lower.as_bytes().to_vec();
            s_end[63] = bad_ch as u8;
            let bad_end = core::str::from_utf8(&s_end).unwrap();
            assert_eq!(
                SecretKey32::from_hex(bad_end),
                Err(SecretKeyError::InvalidHex)
            );
            assert_eq!(
                SecretBytes::from_hex(bad_end),
                Err(SecretKeyError::InvalidHex)
            );
        }

        // Lowercase-only decoder rejects uppercase and wrong lengths.
        let mut out = [0u8; 32];
        assert!(ct_decode_hex_lower_slice(lower.as_bytes(), &mut out));
        assert_eq!(out, want);
        assert!(!ct_decode_hex_lower_slice(upper.as_bytes(), &mut out));
        assert!(!ct_decode_hex_lower_slice(mixed.as_bytes(), &mut out));
        assert!(!ct_decode_hex_lower_slice(
            &lower.as_bytes()[..62],
            &mut out
        ));
    }
}
