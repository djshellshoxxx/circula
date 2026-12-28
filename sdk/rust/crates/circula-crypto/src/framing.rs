//! Length-prefixed framing shared by the crate's domain-separated preimages
//! (checkpoint signing bytes and idempotency fingerprints).
//!
//! Each field is encoded as `len_be64(bytes)` || `bytes`, so adjacent fields
//! cannot be shifted across a boundary without changing the encoding.

use alloc::vec::Vec;
use sha2::{Digest, Sha256};

/// Appends `len_be64(bytes)` || `bytes` to `buf`.
pub(crate) fn push_len_prefixed(buf: &mut Vec<u8>, bytes: &[u8]) {
    buf.extend_from_slice(&(bytes.len() as u64).to_be_bytes());
    buf.extend_from_slice(bytes);
}

/// Feeds `len_be64(bytes)` || `bytes` into `hasher`; byte-for-byte the same
/// framing as [`push_len_prefixed`] without materializing the preimage.
pub(crate) fn update_len_prefixed(hasher: &mut Sha256, bytes: &[u8]) {
    hasher.update((bytes.len() as u64).to_be_bytes());
    hasher.update(bytes);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn push_and_update_frame_identically() {
        let fields: [&[u8]; 4] = [b"", b"a", b"\x00\x01", &[0xAB; 300]];
        let mut buf = Vec::new();
        let mut hasher = Sha256::new();
        for field in fields {
            push_len_prefixed(&mut buf, field);
            update_len_prefixed(&mut hasher, field);
        }
        assert_eq!(&buf[..8], &0u64.to_be_bytes());
        assert_eq!(&buf[8..16], &1u64.to_be_bytes());
        assert_eq!(&buf[16..17], b"a");
        let want: [u8; 32] = Sha256::digest(&buf).into();
        let got: [u8; 32] = hasher.finalize().into();
        assert_eq!(got, want);
    }
}
