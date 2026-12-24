//! Secret-scrubbing regressions for the `CIRCBK1` container, using safe code only.

use circula_crypto::backup::{
    decrypt_backup, encrypt_backup, BACKUP_HEADER_LEN, NONCE_PREFIX_LEN, SALT_LEN,
};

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
/// makes the expanded AES-256 key schedule scrub itself on drop.
#[test]
fn aes_key_schedule_is_zeroize_on_drop() {
    fn assert_zeroize_on_drop<T: zeroize::ZeroizeOnDrop>() {}
    assert_zeroize_on_drop::<aes_gcm::aes::Aes256>();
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
