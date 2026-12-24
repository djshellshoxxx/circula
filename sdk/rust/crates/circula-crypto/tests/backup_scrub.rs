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
