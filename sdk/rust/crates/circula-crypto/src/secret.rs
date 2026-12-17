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

    /// Decodes a hexadecimal string into a [`SecretBytes`] container.
    pub fn from_hex(hex_str: &str) -> Result<Self, SecretKeyError> {
        if hex_str.len() % 2 != 0 {
            return Err(SecretKeyError::InvalidHex);
        }
        let mut buf = Zeroizing::new(alloc::vec![0u8; hex_str.len() / 2]);
        hex::decode_to_slice(hex_str, &mut buf).map_err(|_| SecretKeyError::InvalidHex)?;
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

    /// Decodes a 64-character hexadecimal string into a [`SecretKey32`].
    pub fn from_hex(hex_str: &str) -> Result<Self, SecretKeyError> {
        let mut buf = Zeroizing::new([0u8; Self::LEN]);
        match hex::decode_to_slice(hex_str, buf.as_mut_slice()) {
            Ok(()) => Ok(Self::from_array_mut(&mut buf)),
            Err(hex::FromHexError::InvalidStringLength) => {
                if hex_str.bytes().all(|b| b.is_ascii_hexdigit()) {
                    Err(SecretKeyError::InvalidLength {
                        expected: Self::LEN,
                        actual: hex_str.len() / 2,
                    })
                } else {
                    Err(SecretKeyError::InvalidHex)
                }
            }
            Err(_) => Err(SecretKeyError::InvalidHex),
        }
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
}
