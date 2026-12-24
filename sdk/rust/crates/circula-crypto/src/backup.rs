//! Portable `CIRCBK1` encrypted backup container (CPS-013, OPS-019, SEC-028).
//!
//! Wire format matches Go `cmd/circula/backupcrypt.go` byte-for-byte:
//! - `header  = magic "CIRCBK1" (7) | kdf (1) | chunk_size (4, BE) | salt (16) | nonce_prefix (8)`
//! - `chunk i = AES-256-GCM(key, nonce = prefix | i (4, BE), aad = header | i (8, BE) | final (1))`
//!
//! Zeroization is best effort. Heap buffers, the AES key schedule and Argon2
//! memory are scrubbed on drop. Not covered: stack and register copies, HKDF and
//! SHA-256 internal state, and the GHASH key on x86 and x86-64, where the
//! `polyval` 0.6 runtime-detected type does not scrub itself.

use crate::secret::{SecretBytes, SecretKey32};
use aes_gcm::aead::{Aead, KeyInit, Payload};
use aes_gcm::{Aes256Gcm, Nonce};
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use core::fmt;
use hkdf::Hkdf;
use sha2::{Digest, Sha256};
use zeroize::{ZeroizeOnDrop, Zeroizing};

/// Container magic prefix (`"CIRCBK1"`).
pub const BACKUP_MAGIC: &[u8; 7] = b"CIRCBK1";

/// Exact length in bytes of a `CIRCBK1` container header (`7 + 1 + 4 + 16 + 8`).
pub const BACKUP_HEADER_LEN: usize = 36;

/// Per-file KDF salt length in bytes.
pub const SALT_LEN: usize = 16;

/// Per-file AES-GCM nonce prefix length in bytes.
pub const NONCE_PREFIX_LEN: usize = 8;

/// AES-256-GCM authentication tag length in bytes.
pub const GCM_TAG_LEN: usize = 16;

/// Default plaintext chunk size in bytes (64 KiB).
pub const DEFAULT_CHUNK_SIZE: u32 = 65_536;

/// Maximum permitted plaintext chunk size in bytes (16 MiB).
pub const MAX_CHUNK_SIZE: u32 = 16 * 1024 * 1024;

/// KDF identifier for 32-byte base64-encoded random keys using HKDF-SHA256.
pub const KDF_HKDF: u8 = 1;

/// KDF identifier for passphrases using Argon2id (`t=3, m=65536 KiB, p=4`).
pub const KDF_ARGON2: u8 = 2;

/// HKDF-SHA256 domain separation info string matching Go `deriveBackupKeyContext`.
pub const HKDF_INFO: &[u8] = b"circula backup encryption v1";

/// Parsed `CIRCBK1` container header.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BackupHeader {
    /// Key derivation algorithm ([`KDF_HKDF`] or [`KDF_ARGON2`]).
    pub kdf: u8,
    /// Plaintext chunk size in bytes (`1..=MAX_CHUNK_SIZE`).
    pub chunk_size: u32,
    /// Per-file KDF salt.
    pub salt: [u8; SALT_LEN],
    /// Per-file 8-byte nonce prefix combined with big-endian chunk index.
    pub nonce_prefix: [u8; NONCE_PREFIX_LEN],
    /// Exact 36 raw header bytes bound into every chunk's AAD.
    pub raw: [u8; BACKUP_HEADER_LEN],
}

/// Errors returned when parsing, deriving keys for, encrypting, decrypting, or
/// verifying a `CIRCBK1` encrypted backup container.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum BackupError {
    /// Input does not begin with [`BACKUP_MAGIC`].
    NotEncrypted,
    /// Container header failed validation.
    InvalidHeader(String),
    /// Configured secret was empty after trimming surrounding whitespace.
    BlankSecret,
    /// Secret kind mismatch, wrong key, or chunk authentication failure.
    WrongKey,
    /// Container ended before a valid header or final chunk.
    Truncated,
    /// Container contained additional bytes after a valid final chunk.
    TrailingData,
    /// Chunk counter reached `u32::MAX`.
    ChunkOverflow,
    /// Header requested an unsupported or disabled KDF identifier.
    UnsupportedKdf(u8),
    /// Underlying cryptographic operation failed.
    CryptoError,
}

impl fmt::Display for BackupError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::NotEncrypted => f.write_str(
                "file is not an encrypted circula backup (missing CIRCBK1 header)",
            ),
            Self::InvalidHeader(msg) => write!(f, "encrypted backup header is corrupt: {msg}"),
            Self::BlankSecret => f.write_str(
                "backup-encryption-key is blank (only whitespace); configure a real key or passphrase",
            ),
            Self::WrongKey => f.write_str(
                "decryption failed: wrong backup-encryption-key, or the backup was altered",
            ),
            Self::Truncated => {
                f.write_str("encrypted backup is truncated (a final chunk is missing)")
            }
            Self::TrailingData => f.write_str(
                "encrypted backup has data after its final chunk (chunks appended or reordered)",
            ),
            Self::ChunkOverflow => f.write_str("backup too large for the chunk counter"),
            Self::UnsupportedKdf(kdf) => write!(f, "unsupported backup key derivation {kdf}"),
            Self::CryptoError => f.write_str("backup cryptographic operation failed"),
        }
    }
}

impl core::error::Error for BackupError {}

/// Classified backup encryption secret returned by [`parse_backup_secret`].
///
/// Every variant wraps [`SecretBytes`], which zeroizes its exact-sized heap
/// allocation on drop.
#[derive(Debug, PartialEq, Eq)]
pub enum BackupSecretKind {
    /// 32 random bytes decoded from base64 (used with [`KDF_HKDF`]).
    HkdfKey(SecretBytes),
    /// Raw UTF-8/byte passphrase after trimming whitespace (used with [`KDF_ARGON2`]).
    Passphrase(SecretBytes),
}

// Both variants wrap `SecretBytes`, which derives `Zeroize` + `ZeroizeOnDrop`.
impl ZeroizeOnDrop for BackupSecretKind {}

fn trim_ascii_whitespace(mut bytes: &[u8]) -> &[u8] {
    while let Some(&first) = bytes.first() {
        if matches!(first, b' ' | b'\t' | b'\n' | b'\r' | 0x0b | 0x0c) {
            bytes = &bytes[1..];
        } else {
            break;
        }
    }
    while let Some(&last) = bytes.last() {
        if matches!(last, b' ' | b'\t' | b'\n' | b'\r' | 0x0b | 0x0c) {
            bytes = &bytes[..bytes.len() - 1];
        } else {
            break;
        }
    }
    bytes
}

/// Returns `-1` (all bits set) iff `lo <= x <= hi`, and `0` otherwise, using
/// branchless arithmetic without overflow for all `x`, `lo`, `hi` in `0..=255`.
#[inline]
fn ct_in_range(x: i16, lo: u8, hi: u8) -> i16 {
    (((i16::from(lo) - 1) - x) & (x - (i16::from(hi) + 1))) >> 15
}

/// Branchless constant-time base64 sextet decoder.
///
/// Returns `(value, valid_mask)` where `value` is in `0..=63` for valid
/// alphabet bytes (and `0` otherwise), and `valid_mask` is `0xFF` iff `b` is
/// in the selected alphabet (`0x00` otherwise).
fn decode_b64_val(b: u8, url_safe: bool) -> (u8, u8) {
    let x = i16::from(b);
    let is_upper = ct_in_range(x, b'A', b'Z');
    let is_lower = ct_in_range(x, b'a', b'z');
    let is_digit = ct_in_range(x, b'0', b'9');
    let (ch62, ch63) = if url_safe { (b'-', b'_') } else { (b'+', b'/') };
    let is_62 = ct_in_range(x, ch62, ch62);
    let is_63 = ct_in_range(x, ch63, ch63);

    let val = (is_upper & (x - i16::from(b'A')))
        | (is_lower & (x - i16::from(b'a') + 26))
        | (is_digit & (x - i16::from(b'0') + 52))
        | (is_62 & 62)
        | (is_63 & 63);
    let valid = is_upper | is_lower | is_digit | is_62 | is_63;
    ((val & valid) as u8, valid as u8)
}

/// Decodes a 32-byte key in any of Go's four base64 encodings (`Std`, `RawStd`,
/// `URL`, `RawURL`), ignoring embedded `\r` and `\n` characters like Go
/// `encoding/base64`.
fn decode_base64_key32(trimmed: &[u8]) -> Option<Zeroizing<[u8; 32]>> {
    let mut cleaned = Zeroizing::new(Vec::with_capacity(trimmed.len().min(48)));
    for &b in trimmed {
        if b == b'\r' || b == b'\n' {
            continue;
        }
        cleaned.push(b);
        if cleaned.len() > 44 {
            return None;
        }
    }
    let data = match cleaned.as_slice() {
        [body @ .., b'='] if body.len() == 43 => body,
        body if body.len() == 43 => body,
        _ => return None,
    };
    let std_decoded = decode_43_chars(data, false);
    let url_decoded = decode_43_chars(data, true);
    std_decoded.or(url_decoded)
}

fn decode_43_chars(data: &[u8], url_safe: bool) -> Option<Zeroizing<[u8; 32]>> {
    if data.len() != 43 {
        return None;
    }
    let mut out = Zeroizing::new([0u8; 32]);
    let mut all_valid = 0xFFu8;
    let mut o = 0usize;
    let mut i = 0usize;
    while i < 40 {
        let (b0, v0) = decode_b64_val(data[i], url_safe);
        let (b1, v1) = decode_b64_val(data[i + 1], url_safe);
        let (b2, v2) = decode_b64_val(data[i + 2], url_safe);
        let (b3, v3) = decode_b64_val(data[i + 3], url_safe);
        all_valid &= v0 & v1 & v2 & v3;
        let v =
            (u32::from(b0) << 18) | (u32::from(b1) << 12) | (u32::from(b2) << 6) | u32::from(b3);
        out[o] = (v >> 16) as u8;
        out[o + 1] = (v >> 8) as u8;
        out[o + 2] = v as u8;
        o += 3;
        i += 4;
    }
    let (b0, v0) = decode_b64_val(data[40], url_safe);
    let (b1, v1) = decode_b64_val(data[41], url_safe);
    let (b2, v2) = decode_b64_val(data[42], url_safe);
    all_valid &= v0 & v1 & v2;
    let v = (u32::from(b0) << 18) | (u32::from(b1) << 12) | (u32::from(b2) << 6);
    out[30] = (v >> 16) as u8;
    out[31] = (v >> 8) as u8;

    if all_valid == 0xFF {
        Some(out)
    } else {
        None
    }
}

/// Parses and validates a 36-byte `CIRCBK1` container header.
pub fn parse_backup_header(bytes: &[u8]) -> Result<BackupHeader, BackupError> {
    if bytes.len() < BACKUP_HEADER_LEN {
        if bytes.starts_with(BACKUP_MAGIC) {
            return Err(BackupError::Truncated);
        }
        return Err(BackupError::NotEncrypted);
    }
    if &bytes[..BACKUP_MAGIC.len()] != BACKUP_MAGIC {
        return Err(BackupError::NotEncrypted);
    }
    let kdf = bytes[BACKUP_MAGIC.len()];
    if kdf != KDF_HKDF && kdf != KDF_ARGON2 {
        return Err(BackupError::UnsupportedKdf(kdf));
    }
    let chunk_size = u32::from_be_bytes([bytes[8], bytes[9], bytes[10], bytes[11]]);
    if chunk_size == 0 || chunk_size > MAX_CHUNK_SIZE {
        return Err(BackupError::InvalidHeader(
            "chunk size out of range".to_string(),
        ));
    }
    let mut salt = [0u8; SALT_LEN];
    salt.copy_from_slice(&bytes[12..12 + SALT_LEN]);
    let mut nonce_prefix = [0u8; NONCE_PREFIX_LEN];
    nonce_prefix.copy_from_slice(&bytes[12 + SALT_LEN..BACKUP_HEADER_LEN]);
    let mut raw = [0u8; BACKUP_HEADER_LEN];
    raw.copy_from_slice(&bytes[..BACKUP_HEADER_LEN]);
    Ok(BackupHeader {
        kdf,
        chunk_size,
        salt,
        nonce_prefix,
        raw,
    })
}

/// Classifies `secret` after trimming surrounding whitespace into either a
/// 32-byte base64 HKDF key or a passphrase, matching Go `parseBackupSecret`.
pub fn parse_backup_secret(secret: &[u8]) -> Result<BackupSecretKind, BackupError> {
    let trimmed = match core::str::from_utf8(secret) {
        Ok(s) => s.trim().as_bytes(),
        Err(_) => trim_ascii_whitespace(secret),
    };
    if trimmed.is_empty() {
        return Err(BackupError::BlankSecret);
    }
    if let Some(decoded) = decode_base64_key32(trimmed) {
        return Ok(BackupSecretKind::HkdfKey(SecretBytes::new(
            decoded.as_slice(),
        )));
    }
    Ok(BackupSecretKind::Passphrase(SecretBytes::new(trimmed)))
}

/// Derives the per-file AES-256 key from a 32-byte random key and 16-byte salt
/// using HKDF-SHA256 with [`HKDF_INFO`].
pub fn derive_backup_key_hkdf(
    ikm: &[u8; 32],
    salt: &[u8; SALT_LEN],
) -> Result<SecretKey32, BackupError> {
    let hk = Hkdf::<Sha256>::new(Some(salt), ikm);
    let mut okm = Zeroizing::new([0u8; SecretKey32::LEN]);
    hk.expand(HKDF_INFO, okm.as_mut_slice())
        .map_err(|_| BackupError::CryptoError)?;
    Ok(SecretKey32::from_array_mut(&mut okm))
}

#[cfg(feature = "argon2")]
fn derive_backup_key_argon2(
    passphrase: &[u8],
    salt: &[u8; SALT_LEN],
) -> Result<SecretKey32, BackupError> {
    let params = argon2::Params::new(65_536, 3, 4, Some(SecretKey32::LEN))
        .map_err(|_| BackupError::CryptoError)?;
    // `hash_password_into` frees its working memory unscrubbed, and the final
    // blocks are enough to recompute the key without the passphrase.
    let mut memory = Zeroizing::new(alloc::vec![argon2::Block::new(); params.block_count()]);
    let hasher = argon2::Argon2::new(argon2::Algorithm::Argon2id, argon2::Version::V0x13, params);
    let mut okm = Zeroizing::new([0u8; SecretKey32::LEN]);
    hasher
        .hash_password_into_with_memory(passphrase, salt, okm.as_mut_slice(), memory.as_mut_slice())
        .map_err(|_| BackupError::CryptoError)?;
    Ok(SecretKey32::from_array_mut(&mut okm))
}

fn derive_backup_key_from_kind(
    kind: BackupSecretKind,
    header: &BackupHeader,
) -> Result<SecretKey32, BackupError> {
    match (kind, header.kdf) {
        (BackupSecretKind::HkdfKey(ikm), KDF_HKDF) => {
            let mut arr = Zeroizing::new([0u8; SecretKey32::LEN]);
            if ikm.len() != SecretKey32::LEN {
                return Err(BackupError::WrongKey);
            }
            arr.copy_from_slice(ikm.expose_secret());
            derive_backup_key_hkdf(&arr, &header.salt)
        }
        (BackupSecretKind::Passphrase(pw), KDF_ARGON2) => {
            #[cfg(feature = "argon2")]
            {
                derive_backup_key_argon2(pw.expose_secret(), &header.salt)
            }
            #[cfg(not(feature = "argon2"))]
            {
                let _ = pw;
                Err(BackupError::UnsupportedKdf(KDF_ARGON2))
            }
        }
        (_, KDF_HKDF) | (_, KDF_ARGON2) => Err(BackupError::WrongKey),
        (_, other) => Err(BackupError::UnsupportedKdf(other)),
    }
}

/// Derives the AES-256 key for `header` from `secret`, rejecting secret-kind
/// mismatches with [`BackupError::WrongKey`].
///
/// Passphrase derivation ([`KDF_ARGON2`]) requires the optional `argon2`
/// crate feature; otherwise [`BackupError::UnsupportedKdf`] is returned.
pub fn derive_backup_key(secret: &[u8], header: &BackupHeader) -> Result<SecretKey32, BackupError> {
    let kind = parse_backup_secret(secret)?;
    derive_backup_key_from_kind(kind, header)
}

/// Builds the 12-byte AES-GCM nonce `prefix || idx_be32`.
pub fn chunk_nonce(prefix: &[u8; NONCE_PREFIX_LEN], idx: u32) -> [u8; 12] {
    let mut nonce = [0u8; 12];
    nonce[..NONCE_PREFIX_LEN].copy_from_slice(prefix);
    nonce[NONCE_PREFIX_LEN..].copy_from_slice(&idx.to_be_bytes());
    nonce
}

/// Builds the 45-byte AES-GCM AAD `header || idx_be64 || final_byte`.
pub fn chunk_aad(header: &[u8; BACKUP_HEADER_LEN], idx: u32, is_final: bool) -> [u8; 45] {
    let mut aad = [0u8; 45];
    aad[..BACKUP_HEADER_LEN].copy_from_slice(header);
    aad[BACKUP_HEADER_LEN..BACKUP_HEADER_LEN + 8].copy_from_slice(&(idx as u64).to_be_bytes());
    aad[44] = u8::from(is_final);
    aad
}

fn build_header(
    kdf: u8,
    chunk_size: u32,
    salt: [u8; SALT_LEN],
    nonce_prefix: [u8; NONCE_PREFIX_LEN],
) -> BackupHeader {
    let mut raw = [0u8; BACKUP_HEADER_LEN];
    raw[..BACKUP_MAGIC.len()].copy_from_slice(BACKUP_MAGIC);
    raw[BACKUP_MAGIC.len()] = kdf;
    raw[8..12].copy_from_slice(&chunk_size.to_be_bytes());
    raw[12..12 + SALT_LEN].copy_from_slice(&salt);
    raw[12 + SALT_LEN..BACKUP_HEADER_LEN].copy_from_slice(&nonce_prefix);
    BackupHeader {
        kdf,
        chunk_size,
        salt,
        nonce_prefix,
        raw,
    }
}

/// Encrypts `plaintext` into a `CIRCBK1` container using the caller-supplied
/// random `salt` and `nonce_prefix`.
///
/// Passing `chunk_size == 0` selects [`DEFAULT_CHUNK_SIZE`]. Values exceeding
/// [`MAX_CHUNK_SIZE`] are rejected with [`BackupError::InvalidHeader`].
///
/// # Security
///
/// `salt` and `nonce_prefix` must both be fresh output of a cryptographically
/// secure random generator on every call, as Go `newEncryptWriter` does. This
/// function cannot detect reuse. Repeating both under the same `secret` reuses
/// AES-GCM nonces under one key, which reveals the XOR of the plaintexts and
/// allows forged containers. Never hardcode, derive or retry with old values.
pub fn encrypt_backup(
    plaintext: &[u8],
    secret: &[u8],
    chunk_size: u32,
    salt: [u8; SALT_LEN],
    nonce_prefix: [u8; NONCE_PREFIX_LEN],
) -> Result<Vec<u8>, BackupError> {
    let effective_chunk = if chunk_size == 0 {
        DEFAULT_CHUNK_SIZE
    } else {
        chunk_size
    };
    if effective_chunk > MAX_CHUNK_SIZE {
        return Err(BackupError::InvalidHeader(
            "chunk size out of range".to_string(),
        ));
    }
    let kind = parse_backup_secret(secret)?;
    let kdf = match &kind {
        BackupSecretKind::HkdfKey(_) => KDF_HKDF,
        BackupSecretKind::Passphrase(_) => KDF_ARGON2,
    };
    let header = build_header(kdf, effective_chunk, salt, nonce_prefix);
    // Consumes and zeroizes `kind` before expanding the cipher or looping over chunks.
    let key = derive_backup_key_from_kind(kind, &header)?;
    let cipher =
        Aes256Gcm::new_from_slice(key.expose_secret()).map_err(|_| BackupError::CryptoError)?;
    drop(key);

    let chunk_size_usize = effective_chunk as usize;
    let total_chunks = if plaintext.is_empty() {
        1usize
    } else {
        ((plaintext.len() - 1) / chunk_size_usize) + 1
    };
    // Matches Go's guard rejecting chunk index u32::MAX.
    if u32::try_from(total_chunks).is_err() {
        return Err(BackupError::ChunkOverflow);
    }

    let mut out = Vec::with_capacity(
        BACKUP_HEADER_LEN
            .saturating_add(plaintext.len())
            .saturating_add(total_chunks.saturating_mul(GCM_TAG_LEN)),
    );
    out.extend_from_slice(&header.raw);
    for idx in 0..total_chunks {
        let start = idx * chunk_size_usize;
        let end = plaintext.len().min(start + chunk_size_usize);
        let is_final = idx + 1 == total_chunks;
        let idx_u32 = idx as u32;
        let nonce_bytes = chunk_nonce(&header.nonce_prefix, idx_u32);
        let nonce = Nonce::from_slice(&nonce_bytes);
        let aad = chunk_aad(&header.raw, idx_u32, is_final);
        let ct = cipher
            .encrypt(
                nonce,
                Payload {
                    msg: &plaintext[start..end],
                    aad: &aad,
                },
            )
            .map_err(|_| BackupError::CryptoError)?;
        out.extend_from_slice(&ct);
    }
    Ok(out)
}

fn process_backup_body(
    header: BackupHeader,
    key: SecretKey32,
    body: &[u8],
    mut on_chunk: impl FnMut(&[u8]),
) -> Result<(BackupHeader, u64, u64), BackupError> {
    let cipher =
        Aes256Gcm::new_from_slice(key.expose_secret()).map_err(|_| BackupError::CryptoError)?;
    drop(key);

    let max_ct = (header.chunk_size as usize)
        .checked_add(GCM_TAG_LEN)
        .ok_or_else(|| BackupError::InvalidHeader("chunk size overflow".to_string()))?;

    let mut offset = 0usize;
    let mut idx: u32 = 0;
    let mut chunk_count: u64 = 0;
    let mut plaintext_len: u64 = 0;

    loop {
        if idx == u32::MAX {
            return Err(BackupError::ChunkOverflow);
        }
        let rem = body.len() - offset;
        let take = rem.min(max_ct);
        let ct = &body[offset..offset + take];
        let is_final = offset + take == body.len();
        if ct.len() < GCM_TAG_LEN {
            return Err(BackupError::Truncated);
        }
        let nonce_bytes = chunk_nonce(&header.nonce_prefix, idx);
        let nonce = Nonce::from_slice(&nonce_bytes);
        let aad = chunk_aad(&header.raw, idx, is_final);
        let pt = match cipher.decrypt(nonce, Payload { msg: ct, aad: &aad }) {
            Ok(bytes) => Zeroizing::new(bytes),
            Err(_) => {
                let alt_aad = chunk_aad(&header.raw, idx, !is_final);
                let alt_ok = cipher
                    .decrypt(
                        nonce,
                        Payload {
                            msg: ct,
                            aad: &alt_aad,
                        },
                    )
                    .map(Zeroizing::new)
                    .is_ok();
                if alt_ok {
                    if is_final {
                        return Err(BackupError::Truncated);
                    }
                    return Err(BackupError::TrailingData);
                }
                return Err(BackupError::WrongKey);
            }
        };
        plaintext_len = plaintext_len
            .checked_add(pt.len() as u64)
            .ok_or(BackupError::ChunkOverflow)?;
        chunk_count = chunk_count
            .checked_add(1)
            .ok_or(BackupError::ChunkOverflow)?;
        on_chunk(&pt);
        offset += take;
        idx += 1;
        if is_final {
            break;
        }
    }

    Ok((header, chunk_count, plaintext_len))
}

fn process_backup_chunks(
    container: &[u8],
    secret: &[u8],
    on_chunk: impl FnMut(&[u8]),
) -> Result<(BackupHeader, u64, u64), BackupError> {
    let header = parse_backup_header(container)?;
    let body = &container[BACKUP_HEADER_LEN..];
    if body.is_empty() {
        return Err(BackupError::Truncated);
    }
    let key = derive_backup_key(secret, &header)?;
    process_backup_body(header, key, body, on_chunk)
}

/// Allocates the plaintext buffer for `container` at an upper bound of the
/// plaintext size, so appending chunks never reallocates and never frees an
/// unscrubbed partial copy.
fn plaintext_buffer(container: &[u8]) -> Zeroizing<Vec<u8>> {
    Zeroizing::new(Vec::with_capacity(
        container.len().saturating_sub(BACKUP_HEADER_LEN),
    ))
}

#[cfg(test)]
fn decrypt_backup_into(
    container: &[u8],
    secret: &[u8],
    plaintext: &mut Vec<u8>,
) -> Result<(), BackupError> {
    process_backup_chunks(container, secret, |chunk| {
        plaintext.extend_from_slice(chunk);
    })?;
    Ok(())
}

/// Authenticates and decrypts a complete `CIRCBK1` container into a zeroizing
/// plaintext buffer.
///
/// Validates the header, non-empty body, and derived key before allocating the
/// plaintext buffer. Partial plaintext is scrubbed on error, and the returned
/// [`Zeroizing`] wrapper scrubs the plaintext buffer on drop.
pub fn decrypt_backup_zeroizing(
    container: &[u8],
    secret: &[u8],
) -> Result<Zeroizing<Vec<u8>>, BackupError> {
    let header = parse_backup_header(container)?;
    let body = &container[BACKUP_HEADER_LEN..];
    if body.is_empty() {
        return Err(BackupError::Truncated);
    }
    let key = derive_backup_key(secret, &header)?;
    let mut plaintext = plaintext_buffer(container);
    process_backup_body(header, key, body, |chunk| {
        plaintext.extend_from_slice(chunk);
    })?;
    Ok(plaintext)
}

/// Authenticates and decrypts a complete `CIRCBK1` container into plaintext.
///
/// Partial plaintext is zeroized when an error is returned. On success the
/// caller owns the only accumulated copy and must scrub it, for example by
/// wrapping it in [`zeroize::Zeroizing`] (or using [`decrypt_backup_zeroizing`]).
/// Its capacity can exceed its length; growing it reallocates and can leave an
/// unscrubbed copy behind.
pub fn decrypt_backup(container: &[u8], secret: &[u8]) -> Result<Vec<u8>, BackupError> {
    let mut plaintext = decrypt_backup_zeroizing(container, secret)?;
    Ok(core::mem::take(&mut *plaintext))
}

/// Authenticates every chunk tag and framing byte of a `CIRCBK1` container
/// without retaining plaintext in memory.
///
/// Returns `(header, chunk_count, plaintext_len)`.
pub fn verify_backup(
    container: &[u8],
    secret: &[u8],
) -> Result<(BackupHeader, u64, u64), BackupError> {
    process_backup_chunks(container, secret, |_| {})
}

/// Authenticate every chunk and return the exact plaintext length and SHA-256.
/// Uses the same zeroizing per-chunk buffers as [`verify_backup`]. No plaintext
/// or intermediate digest is returned on authentication or framing failure.
pub fn verify_backup_digest(
    container: &[u8],
    secret: &[u8],
) -> Result<(u64, [u8; 32]), BackupError> {
    let mut digest = Sha256::new();
    let (_, _, length) = process_backup_chunks(container, secret, |chunk| digest.update(chunk))?;
    Ok((length, digest.finalize().into()))
}

#[cfg(feature = "std")]
fn read_full<R: std::io::Read>(reader: &mut R, buf: &mut [u8]) -> Result<usize, BackupError> {
    let mut filled = 0usize;
    while filled < buf.len() {
        match reader.read(&mut buf[filled..]) {
            Ok(0) => break,
            Ok(n) => filled += n,
            Err(e) if e.kind() == std::io::ErrorKind::Interrupted => continue,
            Err(_) => return Err(BackupError::CryptoError),
        }
    }
    Ok(filled)
}

#[cfg(feature = "std")]
fn process_backup_reader<R: std::io::Read>(
    mut reader: R,
    secret: &[u8],
    mut on_ct: impl FnMut(&[u8]),
    mut on_pt: impl FnMut(&[u8]),
) -> Result<(BackupHeader, u64, u64, u64), BackupError> {
    let mut header_buf = [0u8; BACKUP_HEADER_LEN];
    let header_len = read_full(&mut reader, &mut header_buf)?;
    let header = parse_backup_header(&header_buf[..header_len])?;
    let key = derive_backup_key(secret, &header)?;
    let cipher =
        Aes256Gcm::new_from_slice(key.expose_secret()).map_err(|_| BackupError::CryptoError)?;
    drop(key);

    let max_ct = (header.chunk_size as usize)
        .checked_add(GCM_TAG_LEN)
        .ok_or_else(|| BackupError::InvalidHeader("chunk size overflow".to_string()))?;

    on_ct(&header.raw);
    let mut ciphertext_len: u64 = BACKUP_HEADER_LEN as u64;
    let mut ct_buf = alloc::vec![0u8; max_ct];
    let mut pending: Option<u8> = None;
    let mut idx: u32 = 0;
    let mut chunk_count: u64 = 0;
    let mut plaintext_len: u64 = 0;

    loop {
        if idx == u32::MAX {
            return Err(BackupError::ChunkOverflow);
        }
        let start = if let Some(b) = pending.take() {
            ct_buf[0] = b;
            1
        } else {
            0
        };
        let n = start + read_full(&mut reader, &mut ct_buf[start..max_ct])?;
        if n == 0 {
            return Err(BackupError::Truncated);
        }
        let is_final = if n < max_ct {
            true
        } else {
            let mut next = [0u8; 1];
            let peek = read_full(&mut reader, &mut next)?;
            if peek == 0 {
                true
            } else {
                pending = Some(next[0]);
                false
            }
        };
        let ct = &ct_buf[..n];
        if ct.len() < GCM_TAG_LEN {
            return Err(BackupError::Truncated);
        }
        let nonce_bytes = chunk_nonce(&header.nonce_prefix, idx);
        let nonce = Nonce::from_slice(&nonce_bytes);
        let aad = chunk_aad(&header.raw, idx, is_final);
        let pt = match cipher.decrypt(nonce, Payload { msg: ct, aad: &aad }) {
            Ok(bytes) => Zeroizing::new(bytes),
            Err(_) => {
                let alt_aad = chunk_aad(&header.raw, idx, !is_final);
                let alt_ok = cipher
                    .decrypt(
                        nonce,
                        Payload {
                            msg: ct,
                            aad: &alt_aad,
                        },
                    )
                    .map(Zeroizing::new)
                    .is_ok();
                if alt_ok {
                    if is_final {
                        return Err(BackupError::Truncated);
                    }
                    return Err(BackupError::TrailingData);
                }
                return Err(BackupError::WrongKey);
            }
        };
        ciphertext_len = ciphertext_len
            .checked_add(ct.len() as u64)
            .ok_or(BackupError::ChunkOverflow)?;
        plaintext_len = plaintext_len
            .checked_add(pt.len() as u64)
            .ok_or(BackupError::ChunkOverflow)?;
        chunk_count = chunk_count
            .checked_add(1)
            .ok_or(BackupError::ChunkOverflow)?;
        on_ct(ct);
        on_pt(&pt);
        idx += 1;
        if is_final {
            break;
        }
    }

    Ok((header, chunk_count, plaintext_len, ciphertext_len))
}

/// Streaming equivalent of [`verify_backup`] that authenticates every chunk
/// tag and framing byte using O(`chunk_size`) memory and zeroizing plaintext
/// buffers.
///
/// Returns `(header, chunk_count, plaintext_len)`.
#[cfg(feature = "std")]
pub fn verify_backup_reader<R: std::io::Read>(
    reader: R,
    secret: &[u8],
) -> Result<(BackupHeader, u64, u64), BackupError> {
    let (header, chunk_count, plaintext_len, _) =
        process_backup_reader(reader, secret, |_| {}, |_| {})?;
    Ok((header, chunk_count, plaintext_len))
}

/// Streaming single-pass verification returning both plaintext and ciphertext
/// lengths and SHA-256 digests using O(`chunk_size`) memory and zeroizing
/// plaintext buffers. No plaintext or intermediate digest is returned on
/// authentication or framing failure.
///
/// Returns `(header, chunk_count, plaintext_len, plaintext_sha256, ciphertext_len, ciphertext_sha256)`.
#[cfg(feature = "std")]
#[allow(clippy::type_complexity)] // Keep the flat tuple return signature expected by callers.
pub fn verify_backup_digest_reader<R: std::io::Read>(
    reader: R,
    secret: &[u8],
) -> Result<(BackupHeader, u64, u64, [u8; 32], u64, [u8; 32]), BackupError> {
    let mut pt_digest = Sha256::new();
    let mut ct_digest = Sha256::new();
    let (header, chunk_count, plaintext_len, ciphertext_len) = process_backup_reader(
        reader,
        secret,
        |ct| ct_digest.update(ct),
        |pt| pt_digest.update(pt),
    )?;
    Ok((
        header,
        chunk_count,
        plaintext_len,
        pt_digest.finalize().into(),
        ciphertext_len,
        ct_digest.finalize().into(),
    ))
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec;

    const SECRET_B64: &str = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=";
    const SALT: [u8; SALT_LEN] = [
        0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e,
        0x1f,
    ];
    const PREFIX: [u8; NONCE_PREFIX_LEN] = [0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08];
    const CT_EMPTY_HEX: &str =
        "43495243424b310100000008101112131415161718191a1b1c1d1e1f0102030405060708ce74a5e910a9108e14192409c36ca975";
    const CT_EXACT_HEX: &str =
        "43495243424b310100000008101112131415161718191a1b1c1d1e1f0102030405060708c77a07be6a1a2de7ad8442827cf34f5534afb2f42d80ffd5";
    const CT_MULTI_HEX: &str =
        "43495243424b310100000008101112131415161718191a1b1c1d1e1f01020304050607089e2d58e6300c79b61c33c8fd6f311c370fe2485df11fbc994ed0a140234c2348e7f6a10b2945d68c4a13b0c967bfd763483de4cac5fc15e37b45cfaab5b8b41ce396db05e027a3beab03316a31a3cae8a565b211f2a9d8a7157a81";

    #[test]
    fn layout_and_hkdf_match_go_vectors() {
        assert_eq!(BACKUP_HEADER_LEN, 36);
        assert_eq!(
            chunk_nonce(&PREFIX, 0x0a0b0c0d),
            [1, 2, 3, 4, 5, 6, 7, 8, 0x0a, 0x0b, 0x0c, 0x0d]
        );
        let hdr = [0xAA; BACKUP_HEADER_LEN];
        let aad0 = chunk_aad(&hdr, 5, false);
        let aad1 = chunk_aad(&hdr, 5, true);
        assert_eq!(&aad0[..BACKUP_HEADER_LEN], &hdr);
        assert_eq!(&aad0[BACKUP_HEADER_LEN..44], &5u64.to_be_bytes());
        assert_eq!(aad0[44], 0);
        assert_eq!(aad1[44], 1);

        let mut ikm = [0u8; 32];
        for (i, b) in ikm.iter_mut().enumerate() {
            *b = (i + 1) as u8;
        }
        let key = derive_backup_key_hkdf(&ikm, &SALT).expect("hkdf");
        assert_eq!(
            hex::encode(key.expose_secret()),
            "1d1841085ef88fb007d605931677d8346ddced6732d6032355c96c8948a10f7a"
        );
    }

    #[test]
    fn base64_secret_variants_and_blank_secret() {
        let mut expected = [0u8; 32];
        for (i, b) in expected.iter_mut().enumerate() {
            *b = (i + 1) as u8;
        }
        let variants = [
            "  AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=\n",
            "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA",
            "AQIDBAUGBwgJCgsMDQ4P\r\nEBESExQVFhcYGRobHB0eHyA=",
        ];
        for v in variants {
            match parse_backup_secret(v.as_bytes()).expect("parse") {
                BackupSecretKind::HkdfKey(k) => assert_eq!(k.expose_secret(), &expected),
                BackupSecretKind::Passphrase(_) => panic!("expected HKDF key for {v}"),
            }
        }
        // URL-safe variant containing '-' and '_'
        let url_key = b"_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-8=";
        assert!(matches!(
            parse_backup_secret(url_key),
            Ok(BackupSecretKind::HkdfKey(_))
        ));
        let raw_url_key = b"_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-_-8";
        assert!(matches!(
            parse_backup_secret(raw_url_key),
            Ok(BackupSecretKind::HkdfKey(_))
        ));

        assert_eq!(
            parse_backup_secret(b"   \t\r\n "),
            Err(BackupError::BlankSecret)
        );
        assert!(matches!(
            parse_backup_secret(b"a long passphrase, not base64"),
            Ok(BackupSecretKind::Passphrase(_))
        ));
    }

    #[test]
    fn encrypt_decrypt_verify_match_go_vectors() {
        let cases: [(&[u8], &str, u64); 3] = [
            (b"", CT_EMPTY_HEX, 1),
            (b"12345678", CT_EXACT_HEX, 1),
            (b"hello circula backup world!", CT_MULTI_HEX, 4),
        ];
        for (pt, want_hex, want_chunks) in cases {
            let ct = encrypt_backup(pt, SECRET_B64.as_bytes(), 8, SALT, PREFIX).expect("encrypt");
            assert_eq!(hex::encode(&ct), want_hex);

            let decrypted = decrypt_backup(&ct, SECRET_B64.as_bytes()).expect("decrypt");
            assert_eq!(decrypted, pt);

            let (hdr, chunks, len) = verify_backup(&ct, SECRET_B64.as_bytes()).expect("verify");
            assert_eq!(hdr.kdf, KDF_HKDF);
            assert_eq!(hdr.chunk_size, 8);
            assert_eq!(hdr.salt, SALT);
            assert_eq!(hdr.nonce_prefix, PREFIX);
            assert_eq!(chunks, want_chunks);
            assert_eq!(len, pt.len() as u64);
        }
    }

    #[test]
    fn decryption_never_reallocates_the_plaintext_buffer() {
        let pt = [0x42u8; 512];
        let ct = encrypt_backup(&pt, SECRET_B64.as_bytes(), 8, SALT, PREFIX).expect("encrypt");
        let mut tampered = ct.clone();
        *tampered.last_mut().expect("non-empty") ^= 1;
        let mut trailing = ct.clone();
        trailing.push(0x99);
        let short_tail = &ct[..ct.len() - (8 + 1)];

        let cases: [(&[u8], Result<(), BackupError>, usize); 4] = [
            (&ct, Ok(()), 512),
            (&tampered, Err(BackupError::WrongKey), 504),
            (&trailing, Err(BackupError::TrailingData), 504),
            (short_tail, Err(BackupError::Truncated), 504),
        ];
        for (container, want, want_len) in cases {
            let mut buf = plaintext_buffer(container);
            let (ptr, capacity) = (buf.as_ptr(), buf.capacity());
            assert_eq!(
                decrypt_backup_into(container, SECRET_B64.as_bytes(), &mut buf),
                want
            );
            assert_eq!(buf.len(), want_len);
            assert_eq!((buf.as_ptr(), buf.capacity()), (ptr, capacity));
        }
        assert_eq!(plaintext_buffer(b"CIRCBK1").capacity(), 0);
    }

    #[test]
    fn tamper_truncation_trailing_and_wrong_key_detected() {
        let ct = encrypt_backup(
            b"hello circula backup world!",
            SECRET_B64.as_bytes(),
            8,
            SALT,
            PREFIX,
        )
        .expect("encrypt");

        // Bit flip in header and ciphertext
        let mut bad_hdr = ct.clone();
        bad_hdr[12] ^= 1;
        assert_eq!(
            decrypt_backup(&bad_hdr, SECRET_B64.as_bytes()),
            Err(BackupError::WrongKey)
        );
        let mut bad_ct = ct.clone();
        let last = bad_ct.len() - 1;
        bad_ct[last] ^= 1;
        assert_eq!(
            verify_backup(&bad_ct, SECRET_B64.as_bytes()),
            Err(BackupError::WrongKey)
        );

        // Truncated at chunk boundary (drop final chunk: 3 bytes + 16-byte tag)
        let truncated_chunk = &ct[..ct.len() - (3 + GCM_TAG_LEN)];
        assert_eq!(
            decrypt_backup(truncated_chunk, SECRET_B64.as_bytes()),
            Err(BackupError::Truncated)
        );

        // Trailing byte after an exact-chunk-size final chunk
        let exact = hex::decode(CT_EXACT_HEX).expect("decode");
        let mut trailing = exact.clone();
        trailing.push(0x99);
        assert_eq!(
            decrypt_backup(&trailing, SECRET_B64.as_bytes()),
            Err(BackupError::TrailingData)
        );

        // Secret-kind mismatch (passphrase against HKDF container)
        assert_eq!(
            decrypt_backup(&ct, b"not-a-base64-key-passphrase"),
            Err(BackupError::WrongKey)
        );

        // Different valid 32-byte key
        let wrong_b64 = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=";
        assert_eq!(
            decrypt_backup(&ct, wrong_b64.as_bytes()),
            Err(BackupError::WrongKey)
        );

        // Missing magic, truncated header, invalid chunk size, unknown kdf
        assert_eq!(
            parse_backup_header(b"NOTABACKUP"),
            Err(BackupError::NotEncrypted)
        );
        assert_eq!(
            parse_backup_header(b"CIRCBK1abc"),
            Err(BackupError::Truncated)
        );
        let mut bad_kdf = vec![0u8; BACKUP_HEADER_LEN];
        bad_kdf[..7].copy_from_slice(BACKUP_MAGIC);
        bad_kdf[7] = 9;
        assert_eq!(
            parse_backup_header(&bad_kdf),
            Err(BackupError::UnsupportedKdf(9))
        );
        let mut zero_chunk = vec![0u8; BACKUP_HEADER_LEN];
        zero_chunk[..7].copy_from_slice(BACKUP_MAGIC);
        zero_chunk[7] = KDF_HKDF;
        assert!(matches!(
            parse_backup_header(&zero_chunk),
            Err(BackupError::InvalidHeader(_))
        ));
    }

    #[test]
    fn default_chunk_size_and_argon2_feature_gate() {
        let ct = encrypt_backup(b"small", SECRET_B64.as_bytes(), 0, SALT, PREFIX).expect("encrypt");
        let hdr = parse_backup_header(&ct).expect("header");
        assert_eq!(hdr.chunk_size, DEFAULT_CHUNK_SIZE);

        let mut argon_hdr = hdr;
        argon_hdr.kdf = KDF_ARGON2;
        #[cfg(not(feature = "argon2"))]
        assert_eq!(
            derive_backup_key(b"a long passphrase, not base64", &argon_hdr),
            Err(BackupError::UnsupportedKdf(KDF_ARGON2))
        );
        #[cfg(feature = "argon2")]
        {
            let k1 =
                derive_backup_key(b"a long passphrase, not base64", &argon_hdr).expect("argon2 k1");
            let k2 =
                derive_backup_key(b"a long passphrase, not base64", &argon_hdr).expect("argon2 k2");
            assert_eq!(k1, k2);
        }
    }

    #[cfg(feature = "std")]
    #[test]
    fn streaming_matches_in_memory_and_handles_short_reads() {
        struct ShortReader<'a> {
            data: &'a [u8],
            pos: usize,
            step: usize,
            interrupted: bool,
        }
        impl std::io::Read for ShortReader<'_> {
            fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
                if !self.interrupted {
                    self.interrupted = true;
                    return Err(std::io::Error::from(std::io::ErrorKind::Interrupted));
                }
                if self.pos >= self.data.len() {
                    return Ok(0);
                }
                let take = buf.len().min(self.step).min(self.data.len() - self.pos);
                buf[..take].copy_from_slice(&self.data[self.pos..self.pos + take]);
                self.pos += take;
                Ok(take)
            }
        }
        struct FailingReader;
        impl std::io::Read for FailingReader {
            fn read(&mut self, _buf: &mut [u8]) -> std::io::Result<usize> {
                Err(std::io::Error::other("disk error"))
            }
        }

        let cases: [(&[u8], &str); 3] = [
            (b"", CT_EMPTY_HEX),
            (b"12345678", CT_EXACT_HEX),
            (b"hello circula backup world!", CT_MULTI_HEX),
        ];
        for (pt, ct_hex) in cases {
            let ct = hex::decode(ct_hex).expect("decode");
            let mem_hdr = verify_backup(&ct, SECRET_B64.as_bytes()).expect("mem verify");
            let (mem_pt_len, mem_pt_sha) =
                verify_backup_digest(&ct, SECRET_B64.as_bytes()).expect("mem digest");
            let want_ct_sha: [u8; 32] = Sha256::digest(&ct).into();

            for step in [1usize, 3, ct.len()] {
                let r1 = ShortReader {
                    data: &ct,
                    pos: 0,
                    step,
                    interrupted: false,
                };
                assert_eq!(
                    verify_backup_reader(r1, SECRET_B64.as_bytes()).expect("stream verify"),
                    mem_hdr
                );

                let r2 = ShortReader {
                    data: &ct,
                    pos: 0,
                    step,
                    interrupted: false,
                };
                let (hdr, chunks, pt_len, pt_sha, ct_len, ct_sha) =
                    verify_backup_digest_reader(r2, SECRET_B64.as_bytes()).expect("stream digest");
                assert_eq!((hdr, chunks, pt_len), mem_hdr);
                assert_eq!(pt_len, mem_pt_len);
                assert_eq!(pt_sha, mem_pt_sha);
                assert_eq!(pt_len, pt.len() as u64);
                assert_eq!(ct_len, ct.len() as u64);
                assert_eq!(ct_sha, want_ct_sha);
            }
        }

        // Error cases match in-memory results
        let multi = hex::decode(CT_MULTI_HEX).expect("decode");
        let exact = hex::decode(CT_EXACT_HEX).expect("decode");
        let mut tampered = multi.clone();
        *tampered.last_mut().expect("non-empty") ^= 1;
        let mut trailing = exact.clone();
        trailing.push(0x99);
        let dropped_final = multi[..multi.len() - (3 + GCM_TAG_LEN)].to_vec();
        let truncated_body = multi[..BACKUP_HEADER_LEN].to_vec();
        let truncated_hdr = multi[..12].to_vec();
        let truncated_tag = multi[..BACKUP_HEADER_LEN + 4].to_vec();
        let wrong_b64 = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=";

        let err_cases: [(&[u8], &[u8], BackupError); 7] = [
            (
                &truncated_hdr,
                SECRET_B64.as_bytes(),
                BackupError::Truncated,
            ),
            (
                &truncated_body,
                SECRET_B64.as_bytes(),
                BackupError::Truncated,
            ),
            (
                &truncated_tag,
                SECRET_B64.as_bytes(),
                BackupError::Truncated,
            ),
            (
                &dropped_final,
                SECRET_B64.as_bytes(),
                BackupError::Truncated,
            ),
            (&trailing, SECRET_B64.as_bytes(), BackupError::TrailingData),
            (&tampered, SECRET_B64.as_bytes(), BackupError::WrongKey),
            (&multi, wrong_b64.as_bytes(), BackupError::WrongKey),
        ];
        for (data, secret, want) in err_cases {
            assert_eq!(verify_backup(data, secret), Err(want.clone()));
            assert_eq!(
                verify_backup_reader(std::io::Cursor::new(data), secret),
                Err(want.clone())
            );
            assert_eq!(
                verify_backup_digest_reader(std::io::Cursor::new(data), secret),
                Err(want)
            );
        }

        // Underlying IO error maps to CryptoError
        assert_eq!(
            verify_backup_reader(FailingReader, SECRET_B64.as_bytes()),
            Err(BackupError::CryptoError)
        );
    }

    #[test]
    fn ct_base64_sextet_decoder_matches_reference_for_all_256_bytes() {
        for url_safe in [false, true] {
            for b in 0u8..=255 {
                let want = match b {
                    b'A'..=b'Z' => Some(b - b'A'),
                    b'a'..=b'z' => Some(b - b'a' + 26),
                    b'0'..=b'9' => Some(b - b'0' + 52),
                    b'+' if !url_safe => Some(62),
                    b'/' if !url_safe => Some(63),
                    b'-' if url_safe => Some(62),
                    b'_' if url_safe => Some(63),
                    _ => None,
                };
                let (val, valid) = decode_b64_val(b, url_safe);
                match want {
                    Some(expected) => {
                        assert_eq!(valid, 0xFF, "byte {b:#04x} url_safe={url_safe}");
                        assert_eq!(val, expected, "byte {b:#04x} url_safe={url_safe}");
                    }
                    None => {
                        assert_eq!(valid, 0x00, "byte {b:#04x} url_safe={url_safe}");
                        assert_eq!(val, 0, "byte {b:#04x} url_safe={url_safe}");
                    }
                }
            }
        }
    }
}
