//! Encrypted `CIRCBK1` backup roundtrip, v2 manifest authentication, and rollback
//! anchor verification (CPS-013 / OPS-017 / OPS-019).
//!
//! Run from `sdk/rust`: `cargo run --locked -p circula-sdk --example encrypted_backup_roundtrip`.
//! All inputs, keys, and rollback anchors are synthetic and computed offline.

use circula_sdk::crypto::backup::{
    decrypt_backup_zeroizing, encrypt_backup, parse_backup_header, verify_backup_digest,
    verify_backup_digest_reader, BackupError, KDF_HKDF,
};
use circula_sdk::crypto::manifest::{
    sign_manifest_v2, verify_manifest_auth, BackupManifest, LedgerSummary, ManifestAuthStatus,
    ManifestError, ManifestHmacVersion, MANIFEST_FORMAT,
};
use circula_sdk::crypto::rollback::{verify_anchored_manifest, RollbackError};
use circula_sdk::crypto::secret::SecretBytes;
use circula_sdk::SDK_VERSION;

fn hex_lower(bytes: &[u8]) -> String {
    const HEX: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(bytes.len() * 2);
    for &b in bytes {
        out.push(HEX[(b >> 4) as usize] as char);
        out.push(HEX[(b & 0x0f) as usize] as char);
    }
    out
}

/// Encodes 32 synthetic bytes as standard 44-character base64 for HKDF key classification.
fn encode_base64_32(input: &[u8; 32]) -> String {
    const TABLE: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::with_capacity(44);
    let mut i = 0;
    while i < 30 {
        let v =
            (u32::from(input[i]) << 16) | (u32::from(input[i + 1]) << 8) | u32::from(input[i + 2]);
        out.push(TABLE[((v >> 18) & 0x3f) as usize] as char);
        out.push(TABLE[((v >> 12) & 0x3f) as usize] as char);
        out.push(TABLE[((v >> 6) & 0x3f) as usize] as char);
        out.push(TABLE[(v & 0x3f) as usize] as char);
        i += 3;
    }
    let v = (u32::from(input[30]) << 16) | (u32::from(input[31]) << 8);
    out.push(TABLE[((v >> 18) & 0x3f) as usize] as char);
    out.push(TABLE[((v >> 12) & 0x3f) as usize] as char);
    out.push(TABLE[((v >> 6) & 0x3f) as usize] as char);
    out.push('=');
    out
}

/// Minimal FIPS 180-4 SHA-256 used only to synthesize a matching off-host
/// `circula-rollback-anchor-v1` fixture in this standalone offline example.
fn demo_sha256(msg: &[u8]) -> [u8; 32] {
    const K: [u32; 64] = [
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4,
        0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe,
        0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f,
        0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7,
        0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc,
        0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
        0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116,
        0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
        0xc67178f2,
    ];
    let mut h: [u32; 8] = [
        0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab,
        0x5be0cd19,
    ];
    let bit_len = (msg.len() as u64) * 8;
    let mut padded = Vec::with_capacity((msg.len() + 9).div_ceil(64) * 64);
    padded.extend_from_slice(msg);
    padded.push(0x80);
    while padded.len() % 64 != 56 {
        padded.push(0);
    }
    padded.extend_from_slice(&bit_len.to_be_bytes());

    for chunk in padded.chunks_exact(64) {
        let mut w = [0u32; 64];
        for i in 0..16 {
            w[i] = u32::from_be_bytes([
                chunk[4 * i],
                chunk[4 * i + 1],
                chunk[4 * i + 2],
                chunk[4 * i + 3],
            ]);
        }
        for i in 16..64 {
            let s0 = w[i - 15].rotate_right(7) ^ w[i - 15].rotate_right(18) ^ (w[i - 15] >> 3);
            let s1 = w[i - 2].rotate_right(17) ^ w[i - 2].rotate_right(19) ^ (w[i - 2] >> 10);
            w[i] = w[i - 16]
                .wrapping_add(s0)
                .wrapping_add(w[i - 7])
                .wrapping_add(s1);
        }
        let [mut a, mut b, mut c, mut d, mut e, mut f, mut g, mut hh] = h;
        for i in 0..64 {
            let s1 = e.rotate_right(6) ^ e.rotate_right(11) ^ e.rotate_right(25);
            let ch = (e & f) ^ ((!e) & g);
            let t1 = hh
                .wrapping_add(s1)
                .wrapping_add(ch)
                .wrapping_add(K[i])
                .wrapping_add(w[i]);
            let s0 = a.rotate_right(2) ^ a.rotate_right(13) ^ a.rotate_right(22);
            let maj = (a & b) ^ (a & c) ^ (b & c);
            let t2 = s0.wrapping_add(maj);
            hh = g;
            g = f;
            f = e;
            e = d.wrapping_add(t1);
            d = c;
            c = b;
            b = a;
            a = t1.wrapping_add(t2);
        }
        for (slot, delta) in h.iter_mut().zip([a, b, c, d, e, f, g, hh]) {
            *slot = slot.wrapping_add(delta);
        }
    }
    let mut out = [0u8; 32];
    for (i, word) in h.iter().enumerate() {
        out[4 * i..4 * i + 4].copy_from_slice(&word.to_be_bytes());
    }
    out
}

/// Minimal RFC 2104 HMAC-SHA256 for synthesizing the demo rollback anchor JSON.
fn demo_hmac_sha256(key: &[u8], msg: &[u8]) -> [u8; 32] {
    let mut k_block = [0u8; 64];
    if key.len() > 64 {
        let hashed = demo_sha256(key);
        k_block[..32].copy_from_slice(&hashed);
    } else {
        k_block[..key.len()].copy_from_slice(key);
    }
    let mut inner = Vec::with_capacity(64 + msg.len());
    let mut outer = Vec::with_capacity(96);
    for b in k_block {
        inner.push(b ^ 0x36);
        outer.push(b ^ 0x5c);
    }
    inner.extend_from_slice(msg);
    let inner_hash = demo_sha256(&inner);
    outer.extend_from_slice(&inner_hash);
    demo_sha256(&outer)
}

/// Synthesizes a Go-compatible `circula-rollback-anchor-v1` JSON document matching `manifest`.
fn synthesize_demo_rollback_anchor(manifest: &BackupManifest, auth_bytes: &[u8]) -> String {
    let body = format!(
        r#"{{"version":1,"backup_seq":{},"created_at":"{}","schema_version":{},"backup_sha256":"{}"}}"#,
        manifest.backup_seq, manifest.created_at, manifest.schema_version, manifest.sha256
    );
    let mut preimage = Vec::from(b"circula-rollback-anchor-v1\n".as_slice());
    preimage.extend_from_slice(body.as_bytes());
    let tag = hex_lower(&demo_hmac_sha256(auth_bytes, &preimage));
    format!(
        r#"{{"version":1,"backup_seq":{},"created_at":"{}","schema_version":{},"backup_sha256":"{}","hmac_sha256":"{}"}}"#,
        manifest.backup_seq, manifest.created_at, manifest.schema_version, manifest.sha256, tag
    )
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    // 1. Encrypt a synthetic backup payload into a two-chunk CIRCBK1 HKDF container.
    let raw_material: [u8; 32] =
        core::array::from_fn(|i| (i as u8).wrapping_mul(11).wrapping_add(3));
    let hkdf_secret = encode_base64_32(&raw_material);
    let plaintext =
        b"synthetic circula sqlite snapshot fixture for offline CIRCBK1 chunked AEAD verification";
    // DEMO ONLY: never reuse a static salt or nonce prefix in production; generate
    // fresh cryptographic randomness per backup file (reusing a salt + nonce prefix
    // under the same key breaks AES-GCM confidentiality and integrity).
    let salt = [0x10u8; 16];
    let nonce_prefix = [0x20u8; 8];

    let container = encrypt_backup(plaintext, hkdf_secret.as_bytes(), 64, salt, nonce_prefix)?;
    println!(
        "encrypted CIRCBK1 container: plaintext={}B ciphertext={}B",
        plaintext.len(),
        container.len()
    );

    // 2. Inspect the 36-byte CIRCBK1 container header without decrypting.
    let header = parse_backup_header(&container)?;
    assert_eq!(header.kdf, KDF_HKDF);
    assert_eq!(header.chunk_size, 64);
    println!(
        "inspected header: kdf={} (hkdf-sha256) chunk_size={} salt={}",
        header.kdf,
        header.chunk_size,
        hex_lower(&header.salt)
    );

    // 3. Authenticate every chunk and compute plaintext/ciphertext SHA-256 digests.
    let (verified_len, pt_sha256) = verify_backup_digest(&container, hkdf_secret.as_bytes())?;
    let (_, chunk_count, stream_pt_len, stream_pt_sha256, ct_len, ct_sha256) =
        verify_backup_digest_reader(container.as_slice(), hkdf_secret.as_bytes())?;
    assert_eq!(verified_len, plaintext.len() as u64);
    assert_eq!(stream_pt_len, verified_len);
    assert_eq!(stream_pt_sha256, pt_sha256);
    assert_eq!(ct_len, container.len() as u64);
    println!(
        "verified digests: chunks={} plaintext_sha256={} ciphertext_sha256={}",
        chunk_count,
        hex_lower(&pt_sha256),
        hex_lower(&ct_sha256)
    );

    // 4. Decrypt into a zeroizing buffer and verify roundtrip fidelity plus ciphertext tamper rejection.
    let recovered = decrypt_backup_zeroizing(&container, hkdf_secret.as_bytes())?;
    assert_eq!(recovered.as_slice(), plaintext);

    let mut tampered_ct = container.clone();
    let last = tampered_ct.len() - 1;
    tampered_ct[last] ^= 0x01;
    assert_eq!(
        decrypt_backup_zeroizing(&tampered_ct, hkdf_secret.as_bytes()),
        Err(BackupError::WrongKey)
    );
    println!("decrypted roundtrip ok; tampered ciphertext rejected");

    // 5. Sign a v2 backup manifest and verify constant-time HMAC authentication.
    let auth_label = ["demo", "backup", "manifest", "auth", "fixture"].join("-");
    let auth_key = SecretBytes::new(auth_label.as_bytes());
    let mut manifest = BackupManifest {
        format: MANIFEST_FORMAT,
        created_at: "2026-12-20T00:00:00Z".into(),
        reason: "scheduled".into(),
        app_version: SDK_VERSION.into(),
        schema_version: 23,
        file: "net-1-backup-001.db.enc".into(),
        bytes: ct_len as i64,
        sha256: hex_lower(&ct_sha256),
        integrity_check: "ok".into(),
        ledger_verification: LedgerSummary {
            status: "ok".into(),
            networks: 1,
            failing_networks: 0,
            platform_audit: "ok".into(),
            ..LedgerSummary::default()
        },
        encrypted: true,
        cipher: "AES-256-GCM".into(),
        plaintext_bytes: verified_len as i64,
        plaintext_sha256: hex_lower(&pt_sha256),
        backup_seq: 1,
        ..BackupManifest::default()
    };
    let mac_hex = sign_manifest_v2(&mut manifest, &auth_key)?;
    let status = verify_manifest_auth(&manifest, Some(&auth_key))?;
    assert_eq!(
        status,
        ManifestAuthStatus::Authenticated {
            version: ManifestHmacVersion::V2
        }
    );
    println!(
        "signed v2 manifest verified: mac_prefix={}...",
        &mac_hex[..16]
    );

    // Filename changes do not invalidate v2 MACs, while byte-count edits do.
    manifest.file = "archived-copy.db.enc".into();
    assert!(verify_manifest_auth(&manifest, Some(&auth_key)).is_ok());
    let mut altered_manifest = manifest.clone();
    altered_manifest.bytes += 1;
    assert_eq!(
        verify_manifest_auth(&altered_manifest, Some(&auth_key)),
        Err(ManifestError::InvalidSignature)
    );

    // 6. Verify manifest freshness against an independently retained rollback anchor.
    let anchor_json = synthesize_demo_rollback_anchor(&manifest, auth_key.expose_secret());
    verify_anchored_manifest(&manifest, anchor_json.as_bytes(), &auth_key)?;
    println!("anchor check (backup_seq=1): accepted");

    let mut next_manifest = manifest.clone();
    next_manifest.backup_seq = 2;
    next_manifest.created_at = "2026-12-21T00:00:00Z".into();
    sign_manifest_v2(&mut next_manifest, &auth_key)?;
    verify_anchored_manifest(&next_manifest, anchor_json.as_bytes(), &auth_key)?;
    println!("anchor check (backup_seq=2): accepted");

    let mut regressed = manifest.clone();
    regressed.backup_seq = 0;
    sign_manifest_v2(&mut regressed, &auth_key)?;
    assert_eq!(
        verify_anchored_manifest(&regressed, anchor_json.as_bytes(), &auth_key),
        Err(RollbackError::Rollback)
    );
    println!(
        "anchor check (backup_seq=0): rejected ({})",
        RollbackError::Rollback
    );

    let mut equivocated = manifest.clone();
    equivocated.sha256 = "00".repeat(32);
    sign_manifest_v2(&mut equivocated, &auth_key)?;
    assert_eq!(
        verify_anchored_manifest(&equivocated, anchor_json.as_bytes(), &auth_key),
        Err(RollbackError::Equivocation)
    );
    println!(
        "anchor check (conflicting sha256 at seq=1): rejected ({})",
        RollbackError::Equivocation
    );

    println!("encrypted backup roundtrip ok");
    Ok(())
}
