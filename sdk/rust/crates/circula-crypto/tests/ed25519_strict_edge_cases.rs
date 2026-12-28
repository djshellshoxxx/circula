//! Strict Ed25519 public-key and signature edge-case tests (RFC 8032 / CPS-013 §6.3).
//!
//! Verifies rejection of:
//! - all 8 Ed25519 small-order torsion points (orders 1, 2, 4, 8),
//! - non-canonical negative zero encodings (`x = 0` with sign bit 1),
//! - non-canonical `y >= p` encodings (`p = 2^255 - 19`), and
//! - non-canonical `R` (`y >= p`, negative zero, torsion) and malleable `S >= L`
//!   in signature bytes through [`Ed25519PublicKey::from_bytes`] and
//!   [`Ed25519CheckpointVerifier::verify_checkpoint`].

use circula_crypto::checkpoint::{
    canonical_checkpoint_bytes, CheckpointError, CheckpointPayload, CheckpointSigner,
    CheckpointVerifier, Ed25519CheckpointSigner, Ed25519CheckpointVerifier, Ed25519PublicKey,
    SignedCheckpoint,
};
use circula_crypto::secret::SecretKey32;
use ed25519_dalek::VerifyingKey;
use sha2::{Digest, Sha512};

/// Ed25519 prime subgroup order `L = 2^252 + 27742317777372353535851937790883648493`
/// in little-endian byte order.
const ED25519_L: [u8; 32] = [
    0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58, 0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
    0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
];

/// All 8 compressed Edwards25519 small-order torsion points (orders 1, 2, 4, 8).
const ALL_8_TORSION_POINTS_HEX: [(&str, &str); 8] = [
    (
        "order-1 identity (0, 1)",
        "0100000000000000000000000000000000000000000000000000000000000000",
    ),
    (
        "order-2 (0, -1)",
        "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
    ),
    (
        "order-4 (+sqrt(-1), 0)",
        "0000000000000000000000000000000000000000000000000000000000000000",
    ),
    (
        "order-4 (-sqrt(-1), 0)",
        "0000000000000000000000000000000000000000000000000000000000000080",
    ),
    (
        "order-8 y1 sign=0",
        "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05",
    ),
    (
        "order-8 y1 sign=1",
        "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85",
    ),
    (
        "order-8 y2 sign=0",
        "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a",
    ),
    (
        "order-8 y2 sign=1",
        "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa",
    ),
];

fn decode_32(hex_str: &str) -> [u8; 32] {
    let mut out = [0u8; 32];
    hex::decode_to_slice(hex_str, &mut out).expect("valid 64-char hex");
    out
}

fn sample_payload() -> CheckpointPayload {
    CheckpointPayload {
        network_id: "net-ed25519-edge".to_string(),
        audit_seq: 42,
        audit_hash: "a".repeat(64),
        ledger_seq: 17,
        backup_seq: 3,
        created_at_ms: 1_765_886_400_000,
    }
}

/// Reduces a little-endian unsigned integer (`bytes`) modulo `ED25519_L` using
/// binary long division (test helper only).
fn reduce_le_mod_l(bytes: &[u8]) -> [u8; 32] {
    let mut rem = [0u8; 32];
    for &byte in bytes.iter().rev() {
        for bit in (0..8).rev() {
            // rem = (rem << 1) | bit_val
            let mut carry = (byte >> bit) & 1;
            for r in &mut rem {
                let next_carry = *r >> 7;
                *r = (*r << 1) | carry;
                carry = next_carry;
            }
            // If rem >= L (or carry == 1), subtract L.
            let ge_l = carry != 0 || cmp_le_32(&rem, &ED25519_L) != core::cmp::Ordering::Less;
            if ge_l {
                let mut borrow: i16 = 0;
                for i in 0..32 {
                    let diff = i16::from(rem[i]) - i16::from(ED25519_L[i]) - borrow;
                    if diff < 0 {
                        rem[i] = (diff + 256) as u8;
                        borrow = 1;
                    } else {
                        rem[i] = diff as u8;
                        borrow = 0;
                    }
                }
            }
        }
    }
    rem
}

fn cmp_le_32(a: &[u8; 32], b: &[u8; 32]) -> core::cmp::Ordering {
    for i in (0..32).rev() {
        match a[i].cmp(&b[i]) {
            core::cmp::Ordering::Equal => continue,
            ord => return ord,
        }
    }
    core::cmp::Ordering::Equal
}

fn mul_le_32(a: &[u8; 32], b: &[u8; 32]) -> [u8; 64] {
    let mut out = [0u8; 64];
    for i in 0..32 {
        let mut carry: u16 = 0;
        for j in 0..32 {
            let prod = u16::from(a[i]) * u16::from(b[j]) + u16::from(out[i + j]) + carry;
            out[i + j] = (prod & 0xff) as u8;
            carry = prod >> 8;
        }
        out[i + 32] = out[i + 32].wrapping_add(carry as u8);
    }
    out
}

/// Crafts an algebraically satisfying Ed25519 signature `(r_bytes, S)` where
/// `S = (0 + H(r_bytes || A || M) * a) mod L` so `S*B == identity + k*A` holds
/// algebraically whenever `r_bytes` decompresses to the identity point.
fn craft_identity_r_signature(seed: &[u8; 32], r_bytes: [u8; 32], msg: &[u8]) -> [u8; 64] {
    let signer = Ed25519CheckpointSigner::from_seed(SecretKey32::from_bytes(*seed));
    let pub_bytes = *signer.public_key().as_bytes();

    // Clamp RFC 8032 scalar `a` from SHA-512(seed)[0..32].
    let expanded = Sha512::digest(seed);
    let mut a_scalar = [0u8; 32];
    a_scalar.copy_from_slice(&expanded[..32]);
    a_scalar[0] &= 248;
    a_scalar[31] &= 127;
    a_scalar[31] |= 64;

    // k = SHA-512(R || A || M) mod L
    let mut hasher = Sha512::new();
    hasher.update(r_bytes);
    hasher.update(pub_bytes);
    hasher.update(msg);
    let k_digest = hasher.finalize();
    let k_scalar = reduce_le_mod_l(&k_digest);
    let a_mod_l = reduce_le_mod_l(&a_scalar);
    let prod = mul_le_32(&k_scalar, &a_mod_l);
    let s_scalar = reduce_le_mod_l(&prod);

    let mut sig = [0u8; 64];
    sig[..32].copy_from_slice(&r_bytes);
    sig[32..].copy_from_slice(&s_scalar);
    sig
}

#[test]
fn all_8_ed25519_small_order_torsion_points_rejected_as_public_keys_and_r_components() {
    let seed = [0x42u8; 32];
    let signer =
        Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes(seed), "witness-1")
            .expect("signer");
    let verifier = Ed25519CheckpointVerifier::with_signer_id(signer.public_key(), "witness-1")
        .expect("verifier");
    let payload = sample_payload();
    let valid_signed = signer.sign_checkpoint(&payload).expect("valid sign");
    assert_eq!(verifier.verify_checkpoint(&valid_signed), Ok(()));

    let msg = canonical_checkpoint_bytes(&payload);
    let mut valid_sig = [0u8; 64];
    hex::decode_to_slice(&valid_signed.signature_hex, &mut valid_sig).unwrap();

    for (label, hex_pt) in ALL_8_TORSION_POINTS_HEX {
        let pt = decode_32(hex_pt);

        // Confirm raw curve decompression recognizes every one of the 8 as a valid (weak) curve point.
        let raw_vk = VerifyingKey::from_bytes(&pt)
            .unwrap_or_else(|_| panic!("{label} should decompress as a curve point"));
        assert!(raw_vk.is_weak(), "{label} must be weak/small-order");

        // Ed25519PublicKey::from_bytes and from_hex MUST reject all 8.
        assert_eq!(
            Ed25519PublicKey::from_bytes(pt),
            Err(CheckpointError::InvalidPublicKey),
            "from_bytes must reject {label}"
        );
        assert_eq!(
            Ed25519PublicKey::from_hex(hex_pt),
            Err(CheckpointError::InvalidPublicKey),
            "from_hex must reject {label}"
        );

        // Using any of the 8 torsion points as R in signature bytes MUST be rejected
        // (both with S = 0, with valid S, and with algebraically crafted S = k*a mod L).
        for s_variant in [
            [0u8; 32],
            valid_sig[32..].try_into().unwrap(),
            craft_identity_r_signature(&seed, pt, &msg)[32..]
                .try_into()
                .unwrap(),
        ] {
            let mut bad_sig = [0u8; 64];
            bad_sig[..32].copy_from_slice(&pt);
            bad_sig[32..].copy_from_slice(&s_variant);
            let forged = SignedCheckpoint {
                payload: payload.clone(),
                signer_id: "witness-1".to_string(),
                signature_hex: hex::encode(bad_sig),
            };
            assert_eq!(
                verifier.verify_checkpoint(&forged),
                Err(CheckpointError::InvalidSignature),
                "verify_checkpoint must reject torsion R ({label})"
            );
        }
    }
}

#[test]
fn non_canonical_negative_zero_rejected_as_public_key_and_signature_r() {
    let seed = [0x51u8; 32];
    let signer =
        Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes(seed), "witness-neg0")
            .expect("signer");
    let verifier = signer.verifier();
    let payload = sample_payload();
    let msg = canonical_checkpoint_bytes(&payload);

    // [1, 0, ..., 0, 0x80]: y = 1, x = 0 with sign bit = 1 (non-canonical negative zero).
    let mut neg_zero_identity = [0u8; 32];
    neg_zero_identity[0] = 1;
    neg_zero_identity[31] = 0x80;

    // [0xec, 0xff, ..., 0xff, 0xff]: y = p - 1, x = 0 with sign bit = 1.
    let mut neg_zero_order2 = [0xffu8; 32];
    neg_zero_order2[0] = 0xec;

    for (label, bad_pt) in [
        (
            "negative zero identity [1, 0, ..., 0x80]",
            neg_zero_identity,
        ),
        ("negative zero order-2 (0, p-1) sign=1", neg_zero_order2),
    ] {
        assert_eq!(
            Ed25519PublicKey::from_bytes(bad_pt),
            Err(CheckpointError::InvalidPublicKey),
            "from_bytes must reject {label}"
        );
        assert_eq!(
            Ed25519PublicKey::from_hex(&hex::encode(bad_pt)),
            Err(CheckpointError::InvalidPublicKey),
            "from_hex must reject {label}"
        );

        let crafted = craft_identity_r_signature(&seed, bad_pt, &msg);
        let forged = SignedCheckpoint {
            payload: payload.clone(),
            signer_id: "witness-neg0".to_string(),
            signature_hex: hex::encode(crafted),
        };
        assert_eq!(
            verifier.verify_checkpoint(&forged),
            Err(CheckpointError::InvalidSignature),
            "verify_checkpoint must reject {label} as signature R"
        );
    }
}

#[test]
fn non_canonical_y_ge_p_rejected_as_public_key_and_signature_r() {
    let seed = [0x63u8; 32];
    let signer =
        Ed25519CheckpointSigner::from_seed_with_id(SecretKey32::from_bytes(seed), "witness-yp")
            .expect("signer");
    let verifier = signer.verifier();
    let payload = sample_payload();
    let msg = canonical_checkpoint_bytes(&payload);

    // 1. y = p = 2^255 - 19 (aliases y = 0) and y = p + 1 (aliases y = 1 identity!).
    let mut y_eq_p = [0xffu8; 32];
    y_eq_p[0] = 0xed;
    y_eq_p[31] = 0x7f;

    let mut y_eq_p_sign1 = y_eq_p;
    y_eq_p_sign1[31] = 0xff;

    let mut y_eq_p_plus_1 = [0xffu8; 32];
    y_eq_p_plus_1[0] = 0xee;
    y_eq_p_plus_1[31] = 0x7f;

    let mut y_eq_p_plus_1_sign1 = y_eq_p_plus_1;
    y_eq_p_plus_1_sign1[31] = 0xff;

    // 2. Non-weak curve point with canonical y < 19, shifted by +p (both sign bits).
    let mut non_weak_y_plus_p = None;
    for y in 2u8..19u8 {
        let mut canon = [0u8; 32];
        canon[0] = y;
        if let Ok(vk) = VerifyingKey::from_bytes(&canon) {
            if !vk.is_weak() && vk.to_edwards().compress().to_bytes() == canon {
                let mut shifted = [0xffu8; 32];
                shifted[0] = 0xed + y;
                shifted[31] = 0x7f;
                let mut shifted_sign1 = shifted;
                shifted_sign1[31] = 0xff;
                non_weak_y_plus_p = Some((canon, shifted, shifted_sign1));
                break;
            }
        }
    }
    let (canon_pt, shifted_s0, shifted_s1) =
        non_weak_y_plus_p.expect("expected valid non-weak point with y < 19");

    // Sanity check: canonical point is accepted by Ed25519PublicKey::from_bytes.
    assert!(Ed25519PublicKey::from_bytes(canon_pt).is_ok());

    for (label, bad_r) in [
        ("y = p, sign = 0", y_eq_p),
        ("y = p, sign = 1", y_eq_p_sign1),
        (
            "y = p + 1 (non-canonical identity), sign = 0",
            y_eq_p_plus_1,
        ),
        ("y = p + 1, sign = 1", y_eq_p_plus_1_sign1),
        ("non-weak y + p, sign = 0", shifted_s0),
        ("non-weak y + p, sign = 1", shifted_s1),
    ] {
        assert_eq!(
            Ed25519PublicKey::from_bytes(bad_r),
            Err(CheckpointError::InvalidPublicKey),
            "from_bytes must reject non-canonical {label}"
        );

        // Craft S = (k * a) mod L — for y = p + 1, decompress(bad_r) == identity, so
        // S*B == decompress(bad_r) + k*A holds algebraically with canonical S < L!
        // verify_strict MUST still reject because R is non-canonical (and weak).
        let crafted = craft_identity_r_signature(&seed, bad_r, &msg);
        let forged = SignedCheckpoint {
            payload: payload.clone(),
            signer_id: "witness-yp".to_string(),
            signature_hex: hex::encode(crafted),
        };
        assert_eq!(
            verifier.verify_checkpoint(&forged),
            Err(CheckpointError::InvalidSignature),
            "verify_checkpoint must reject non-canonical R ({label})"
        );
    }

    // 3. Malleable S >= L (exact S = L and S + L) MUST also be rejected.
    let valid_signed = signer.sign_checkpoint(&payload).unwrap();
    let mut raw = [0u8; 64];
    hex::decode_to_slice(&valid_signed.signature_hex, &mut raw).unwrap();

    // S = L
    let mut s_eq_l = raw;
    s_eq_l[32..].copy_from_slice(&ED25519_L);
    let cp_s_eq_l = SignedCheckpoint {
        payload: payload.clone(),
        signer_id: "witness-yp".to_string(),
        signature_hex: hex::encode(s_eq_l),
    };
    assert_eq!(
        verifier.verify_checkpoint(&cp_s_eq_l),
        Err(CheckpointError::InvalidSignature)
    );

    // S = valid_S + L
    let mut s_plus_l = raw;
    let mut carry: u16 = 0;
    for i in 0..32 {
        let sum = u16::from(s_plus_l[32 + i]) + u16::from(ED25519_L[i]) + carry;
        s_plus_l[32 + i] = (sum & 0xff) as u8;
        carry = sum >> 8;
    }
    assert_eq!(carry, 0);
    let cp_s_plus_l = SignedCheckpoint {
        payload,
        signer_id: "witness-yp".to_string(),
        signature_hex: hex::encode(s_plus_l),
    };
    assert_eq!(
        verifier.verify_checkpoint(&cp_s_plus_l),
        Err(CheckpointError::InvalidSignature)
    );
}
