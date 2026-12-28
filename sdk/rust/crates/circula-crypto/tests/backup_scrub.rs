//! Secret-scrubbing regressions for the `CIRCBK1` container, using safe code only.

use circula_crypto::backup::{
    decrypt_backup, decrypt_backup_zeroizing, encrypt_backup, parse_backup_header,
    parse_backup_secret, BackupError, BackupSecretKind, BACKUP_HEADER_LEN, BACKUP_MAGIC, KDF_HKDF,
    NONCE_PREFIX_LEN, SALT_LEN,
};
use circula_crypto::secret::SecretBytes;

const SECRET_B64: &[u8] = b"AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=";
// Fixed salt and prefix are for deterministic tests only.
const SALT: [u8; SALT_LEN] = [0x5a; SALT_LEN];
const PREFIX: [u8; NONCE_PREFIX_LEN] = [0xa5; NONCE_PREFIX_LEN];

/// The returned vector must be the buffer that was sized up front from the
/// container length. A buffer that grew chunk by chunk, or a trimmed copy of
/// one, is sized from the plaintext instead and falls below this bound, because
/// each of the 64 chunks carries a 16-byte tag.
#[test]
fn decrypt_returns_the_preallocated_buffer() {
    let plaintext = [0x42u8; 512];
    let container = encrypt_backup(&plaintext, SECRET_B64, 8, SALT, PREFIX).expect("encrypt");
    let decrypted = decrypt_backup(&container, SECRET_B64).expect("decrypt");
    assert_eq!(decrypted, plaintext);
    assert!(decrypted.capacity() >= container.len() - BACKUP_HEADER_LEN);
}

/// Compiles only while the `zeroize` feature of `aes` is enabled, which is what
/// makes the expanded AES-256 key schedule scrub itself on drop, and while
/// `BackupSecretKind` and `SecretBytes` implement `ZeroizeOnDrop`.
#[test]
fn aes_key_schedule_and_secret_kind_are_zeroize_on_drop() {
    fn assert_zeroize_on_drop<T: zeroize::ZeroizeOnDrop>() {}
    assert_zeroize_on_drop::<aes_gcm::aes::Aes256>();
    assert_zeroize_on_drop::<SecretBytes>();
    assert_zeroize_on_drop::<BackupSecretKind>();
}

#[test]
fn decrypt_backup_zeroizing_roundtrips_and_fails_fast_on_malformed_inputs() {
    for plaintext in [
        &b""[..],
        &b"12345678"[..],
        &b"circula backup zeroizing test!"[..],
    ] {
        let container = encrypt_backup(plaintext, SECRET_B64, 8, SALT, PREFIX).expect("encrypt");
        let zeroizing =
            decrypt_backup_zeroizing(&container, SECRET_B64).expect("decrypt_backup_zeroizing");
        assert_eq!(zeroizing.as_slice(), plaintext);
        assert!(zeroizing.capacity() >= container.len() - BACKUP_HEADER_LEN);
        assert_eq!(
            decrypt_backup(&container, SECRET_B64).expect("decrypt_backup"),
            plaintext
        );
    }

    // Malformed / invalid containers fail with unchanged error variants before plaintext allocation.
    let mut bad_magic = vec![0xABu8; 64 * 1024];
    bad_magic[..7].copy_from_slice(b"NOTBK01");
    assert_eq!(
        decrypt_backup(&bad_magic, SECRET_B64),
        Err(BackupError::NotEncrypted)
    );
    assert_eq!(
        decrypt_backup_zeroizing(&bad_magic, SECRET_B64),
        Err(BackupError::NotEncrypted)
    );

    let mut bad_kdf = vec![0u8; BACKUP_HEADER_LEN + 64];
    bad_kdf[..7].copy_from_slice(BACKUP_MAGIC);
    bad_kdf[7] = 99;
    bad_kdf[8..12].copy_from_slice(&8u32.to_be_bytes());
    assert_eq!(
        decrypt_backup(&bad_kdf, SECRET_B64),
        Err(BackupError::UnsupportedKdf(99))
    );
    assert_eq!(
        decrypt_backup_zeroizing(&bad_kdf, SECRET_B64),
        Err(BackupError::UnsupportedKdf(99))
    );

    let mut bad_chunk = vec![0u8; BACKUP_HEADER_LEN + 64];
    bad_chunk[..7].copy_from_slice(BACKUP_MAGIC);
    bad_chunk[7] = KDF_HKDF;
    bad_chunk[8..12].copy_from_slice(&0u32.to_be_bytes());
    assert!(matches!(
        decrypt_backup(&bad_chunk, SECRET_B64),
        Err(BackupError::InvalidHeader(_))
    ));
    assert!(matches!(
        decrypt_backup_zeroizing(&bad_chunk, SECRET_B64),
        Err(BackupError::InvalidHeader(_))
    ));

    // Header-only (empty body) returns Truncated.
    let valid_ct = encrypt_backup(b"hello", SECRET_B64, 8, SALT, PREFIX).expect("encrypt");
    let header_only = &valid_ct[..BACKUP_HEADER_LEN];
    assert_eq!(
        decrypt_backup(header_only, SECRET_B64),
        Err(BackupError::Truncated)
    );
    assert_eq!(
        decrypt_backup_zeroizing(header_only, SECRET_B64),
        Err(BackupError::Truncated)
    );

    // Blank secret and mismatched secret kind fail cleanly.
    assert_eq!(
        decrypt_backup(&valid_ct, b"  \t\r\n "),
        Err(BackupError::BlankSecret)
    );
    assert_eq!(
        decrypt_backup_zeroizing(&valid_ct, b"not-a-base64-key-passphrase"),
        Err(BackupError::WrongKey)
    );
}

#[test]
fn ct_base64_matches_go_std_rawstd_url_rawurl_and_rejects_invalid() {
    // 32-byte key whose base64 contains both + (62) and / (63) in Std, and - / _ in URL:
    // bytes: [0xfb, 0xff, 0xbf, 0x00, 0x01, ..., 0x1d]
    // First 3 bytes 0xfb 0xff 0xbf -> sextets 62, 63, 62, 63 -> "+/+/" (Std) / "-_-_" (URL).
    let mut want = [0u8; 32];
    want[0] = 0xfb;
    want[1] = 0xff;
    want[2] = 0xbf;
    for (idx, b) in want[3..].iter_mut().enumerate() {
        *b = idx as u8;
    }

    // Encode with standard and URL alphabets (both padded and unpadded).
    fn encode_32(bytes: &[u8; 32], url_safe: bool, pad: bool) -> Vec<u8> {
        const STD: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
        const URL: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
        let alpha = if url_safe { URL } else { STD };
        let mut out = Vec::with_capacity(44);
        let mut i = 0;
        while i < 30 {
            let v = (u32::from(bytes[i]) << 16)
                | (u32::from(bytes[i + 1]) << 8)
                | u32::from(bytes[i + 2]);
            out.push(alpha[((v >> 18) & 0x3f) as usize]);
            out.push(alpha[((v >> 12) & 0x3f) as usize]);
            out.push(alpha[((v >> 6) & 0x3f) as usize]);
            out.push(alpha[(v & 0x3f) as usize]);
            i += 3;
        }
        let v = (u32::from(bytes[30]) << 16) | (u32::from(bytes[31]) << 8);
        out.push(alpha[((v >> 18) & 0x3f) as usize]);
        out.push(alpha[((v >> 12) & 0x3f) as usize]);
        out.push(alpha[((v >> 6) & 0x3f) as usize]);
        if pad {
            out.push(b'=');
        }
        out
    }

    let std_padded = encode_32(&want, false, true);
    let raw_std = encode_32(&want, false, false);
    let url_padded = encode_32(&want, true, true);
    let raw_url = encode_32(&want, true, false);
    assert!(std_padded.starts_with(b"+/+/"));
    assert!(url_padded.starts_with(b"-_-_"));

    // Embedded \r\n and surrounding whitespace must be accepted like Go encoding/base64.
    let mut wrapped = b" \t".to_vec();
    wrapped.extend_from_slice(&url_padded[..20]);
    wrapped.extend_from_slice(b"\r\n");
    wrapped.extend_from_slice(&url_padded[20..]);
    wrapped.extend_from_slice(b"\n ");

    for encoded in [&std_padded, &raw_std, &url_padded, &raw_url, &wrapped] {
        match parse_backup_secret(encoded).expect("valid 32-byte base64 key") {
            BackupSecretKind::HkdfKey(k) => assert_eq!(k.expose_secret(), &want),
            BackupSecretKind::Passphrase(_) => panic!("expected HkdfKey"),
        }
    }

    // Mixed Std + URL characters must NOT decode as HKDF key (falls back to Passphrase).
    let mut mixed = std_padded.clone();
    mixed[0] = b'-'; // '-' alongside '/'
    assert!(matches!(
        parse_backup_secret(&mixed),
        Ok(BackupSecretKind::Passphrase(_))
    ));

    // Invalid character, interior '=', double '==', short (42), long (45) must fall back to Passphrase.
    let mut bad_char = std_padded.clone();
    bad_char[10] = b'!';
    let mut interior_pad = raw_std.clone();
    interior_pad[20] = b'=';
    let mut double_pad = std_padded.clone();
    double_pad[42] = b'=';
    let short_42 = &raw_std[..42];
    let mut long_45 = std_padded.clone();
    long_45.push(b'A');

    for invalid in [
        bad_char.as_slice(),
        interior_pad.as_slice(),
        double_pad.as_slice(),
        short_42,
        long_45.as_slice(),
    ] {
        assert!(matches!(
            parse_backup_secret(invalid),
            Ok(BackupSecretKind::Passphrase(_))
        ));
    }

    assert_eq!(
        parse_backup_secret(b" \r\n\t "),
        Err(BackupError::BlankSecret)
    );
    let hdr =
        parse_backup_header(&encrypt_backup(b"ok", &std_padded, 8, SALT, PREFIX).expect("encrypt"))
            .expect("header");
    assert_eq!(hdr.kdf, KDF_HKDF);
}

/// Expected key produced by Go `argon2.IDKey(pass, salt, 3, 64*1024, 4, 32)`
/// from `golang.org/x/crypto/argon2`, the call in `cmd/circula/backupcrypt.go`.
#[cfg(feature = "argon2")]
#[test]
fn argon2_key_matches_go_with_caller_owned_memory() {
    use circula_crypto::backup::{derive_backup_key, BackupHeader, KDF_ARGON2};

    let header = BackupHeader {
        kdf: KDF_ARGON2,
        chunk_size: 8,
        salt: [7; SALT_LEN],
        nonce_prefix: PREFIX,
        raw: [0; BACKUP_HEADER_LEN],
    };
    let key = derive_backup_key(b"a long passphrase, not base64", &header).expect("derive");
    assert_eq!(
        hex::encode(key.expose_secret()),
        "f861b8ab222ab51f3170c46e3a9d73668a0bb75243f5c2c665c56473801295c6"
    );
}

/// End-to-end `KDF_ARGON2` `CIRCBK1` container lifecycle: encrypt, header inspection,
/// in-memory and streaming verification/digest, zeroizing decrypt, and rejection of
/// tampering, truncation, trailing data, and wrong secrets.
#[cfg(feature = "argon2")]
#[test]
fn argon2_container_full_roundtrip_and_rejection() {
    use circula_crypto::backup::{verify_backup, verify_backup_digest, GCM_TAG_LEN, KDF_ARGON2};
    use sha2::{Digest, Sha256};

    let pass = b"correct horse battery staple";
    let plaintext = b"circula argon2 container payload!";
    let container = encrypt_backup(plaintext, pass, 16, SALT, PREFIX).expect("argon2 encrypt");

    // Header inspection (`parse_backup_header`)
    let hdr = parse_backup_header(&container).expect("parse header");
    assert_eq!(hdr.kdf, KDF_ARGON2);
    assert_eq!(hdr.chunk_size, 16);
    assert_eq!(hdr.salt, SALT);
    assert_eq!(hdr.nonce_prefix, PREFIX);

    // In-memory verification and digest
    let (v_hdr, chunks, pt_len) = verify_backup(&container, pass).expect("verify_backup");
    assert_eq!(v_hdr, hdr);
    assert_eq!(chunks, 3);
    assert_eq!(pt_len, plaintext.len() as u64);

    let want_pt_sha: [u8; 32] = Sha256::digest(plaintext).into();
    let (d_len, d_sha) = verify_backup_digest(&container, pass).expect("verify_backup_digest");
    assert_eq!(d_len, plaintext.len() as u64);
    assert_eq!(d_sha, want_pt_sha);

    // Streaming reader verification and digest (under std)
    #[cfg(feature = "std")]
    {
        use circula_crypto::backup::{verify_backup_digest_reader, verify_backup_reader};

        let (r_hdr, r_chunks, r_len) = verify_backup_reader(std::io::Cursor::new(&container), pass)
            .expect("verify_backup_reader");
        assert_eq!((r_hdr, r_chunks, r_len), (hdr.clone(), chunks, pt_len));

        let want_ct_sha: [u8; 32] = Sha256::digest(&container).into();
        let (dr_hdr, dr_chunks, dr_pt_len, dr_pt_sha, dr_ct_len, dr_ct_sha) =
            verify_backup_digest_reader(std::io::Cursor::new(&container), pass)
                .expect("verify_backup_digest_reader");
        assert_eq!(dr_hdr, hdr);
        assert_eq!(dr_chunks, chunks);
        assert_eq!(dr_pt_len, pt_len);
        assert_eq!(dr_pt_sha, want_pt_sha);
        assert_eq!(dr_ct_len, container.len() as u64);
        assert_eq!(dr_ct_sha, want_ct_sha);
    }

    // Zeroizing decryption roundtrip
    let decrypted = decrypt_backup_zeroizing(&container, pass).expect("decrypt_backup_zeroizing");
    assert_eq!(decrypted.as_slice(), plaintext);

    // Tampered ciphertext rejected
    let mut tampered = container.clone();
    *tampered.last_mut().expect("non-empty") ^= 1;
    assert_eq!(
        decrypt_backup_zeroizing(&tampered, pass),
        Err(BackupError::WrongKey)
    );

    // Truncated at chunk boundary (drop final 1-byte chunk + 16-byte tag) rejected
    let truncated = &container[..container.len() - (1 + GCM_TAG_LEN)];
    assert_eq!(
        decrypt_backup_zeroizing(truncated, pass),
        Err(BackupError::Truncated)
    );

    // Trailing byte after exact-chunk-size final chunk rejected
    let exact_ct = encrypt_backup(b"0123456789abcdef", pass, 16, SALT, PREFIX).expect("encrypt");
    let mut trailing = exact_ct.clone();
    trailing.push(0x42);
    assert_eq!(
        decrypt_backup_zeroizing(&trailing, pass),
        Err(BackupError::TrailingData)
    );

    // Secret-kind mismatch (32-byte HKDF key against Argon2 container) fails fast without running Argon2
    assert_eq!(
        decrypt_backup_zeroizing(&container, SECRET_B64),
        Err(BackupError::WrongKey)
    );
}
