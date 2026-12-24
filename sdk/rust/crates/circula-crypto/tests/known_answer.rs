//! Known-answer tests (KATs) for the cryptographic primitives `circula-crypto` ships on.
//!
//! The vectors come from the published RFC and NIST documents cited above each one, so they
//! are independent of the Go parity vectors in the unit tests.
//!
//! What each set binds:
//! - Ed25519: key derivation and public key validation go through
//!   `circula_crypto::checkpoint`. Checkpoint messages carry a domain prefix and length
//!   framing, so raw-message signatures go through `ed25519-dalek` (`sign` and
//!   `verify_strict`, the calls the checkpoint module makes).
//! - HMAC-SHA256: `hmac` + `sha2`. Manifest and anchor MACs only accept structured input.
//! - HKDF-SHA256: `hkdf` + `sha2`. The backup KDF fixes `info` and the input lengths.
//! - AES-256-GCM: `aes-gcm`. The backup container fixes its own nonce and AAD layout.
//! - SHA-256: `sha2`. Audit hashes always join 16 fields with separators.
//! - Argon2id: `argon2`, feature `argon2` only. The backup KDF fixes cost parameters and takes
//!   no secret or associated data.

use aes_gcm::aead::{Aead, KeyInit, Payload};
use aes_gcm::{Aes256Gcm, Nonce};
use circula_crypto::checkpoint::{CheckpointError, Ed25519CheckpointSigner, Ed25519PublicKey};
use circula_crypto::secret::SecretKey32;
use ed25519_dalek::{Signature, Signer, SigningKey, VerifyingKey};
use hkdf::Hkdf;
use hmac::{Hmac, Mac};
use sha2::{Digest, Sha256};

fn unhex(s: &str) -> Vec<u8> {
    hex::decode(s).expect("vector is valid hex")
}

fn unhex_array<const N: usize>(s: &str) -> [u8; N] {
    unhex(s).try_into().expect("vector has the expected length")
}

struct Ed25519Vector {
    name: &'static str,
    secret_key: &'static str,
    public_key: &'static str,
    message: &'static str,
    signature: &'static str,
}

const ED25519_VECTORS: [Ed25519Vector; 3] = [
    // RFC 8032 section 7.1, TEST 1 (empty message)
    Ed25519Vector {
        name: "RFC 8032 7.1 TEST 1",
        secret_key: "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60",
        public_key: "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a",
        message: "",
        signature: concat!(
            "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e06522490155",
            "5fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b",
        ),
    },
    // RFC 8032 section 7.1, TEST 2
    Ed25519Vector {
        name: "RFC 8032 7.1 TEST 2",
        secret_key: "4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb",
        public_key: "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c",
        message: "72",
        signature: concat!(
            "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da",
            "085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00",
        ),
    },
    // RFC 8032 section 7.1, TEST 3
    Ed25519Vector {
        name: "RFC 8032 7.1 TEST 3",
        secret_key: "c5aa8df43f9f837bedb7442f31dcb7b166d38535076f094b85ce3a2e0b4458f7",
        public_key: "fc51cd8e6218a1a38da47ed00230f0580816ed13ba3303ac5deb911548908025",
        message: "af82",
        signature: concat!(
            "6291d657deec24024827e69c3abe01a30ce548a284743a445e3680d7db5ac3ac",
            "18ff9b538d16f290ae67f760984dc6594a7c15e9716ed28dc027beceea1ec40a",
        ),
    },
];

#[test]
fn ed25519_rfc8032_keys_through_checkpoint_api() {
    for v in &ED25519_VECTORS {
        let expected: [u8; 32] = unhex_array(v.public_key);
        let seed = SecretKey32::from_bytes(unhex_array(v.secret_key));
        let signer = Ed25519CheckpointSigner::from_seed(seed);
        assert_eq!(signer.public_key().as_bytes(), &expected, "{}", v.name);

        let parsed = Ed25519PublicKey::from_bytes(expected).expect(v.name);
        assert_eq!(parsed.to_hex(), v.public_key, "{}", v.name);
    }
}

#[test]
fn ed25519_rfc8032_signatures() {
    for v in &ED25519_VECTORS {
        let message = unhex(v.message);
        let signature: [u8; 64] = unhex_array(v.signature);

        let signing_key = SigningKey::from_bytes(&unhex_array(v.secret_key));
        assert_eq!(
            signing_key.sign(&message).to_bytes(),
            signature,
            "{}",
            v.name
        );

        let verifying_key = VerifyingKey::from_bytes(&unhex_array(v.public_key)).expect(v.name);
        let parsed = Signature::from_bytes(&signature);
        assert!(
            verifying_key.verify_strict(&message, &parsed).is_ok(),
            "{}",
            v.name
        );

        let mut other_message = message;
        other_message.push(0);
        assert!(
            verifying_key
                .verify_strict(&other_message, &parsed)
                .is_err(),
            "{}: altered message",
            v.name
        );
    }
}

/// RFC 8032 section 5.1.7 step 1: S must be in `0 <= S < L`, so `S + L` is invalid.
#[test]
fn ed25519_rejects_non_canonical_s() {
    // L = 2^252 + 27742317777372353535851937790883648493 (RFC 8032 section 5.1), little-endian.
    let mut group_order = [0u8; 32];
    group_order[..16]
        .copy_from_slice(&27_742_317_777_372_353_535_851_937_790_883_648_493u128.to_le_bytes());
    group_order[31] = 0x10;

    for v in &ED25519_VECTORS {
        let mut signature: [u8; 64] = unhex_array(v.signature);
        let mut carry = 0u16;
        for (s, l) in signature[32..].iter_mut().zip(group_order) {
            let sum = u16::from(*s) + u16::from(l) + carry;
            *s = sum.to_le_bytes()[0];
            carry = sum >> 8;
        }
        assert_eq!(carry, 0, "S + L fits in 256 bits");

        let verifying_key = VerifyingKey::from_bytes(&unhex_array(v.public_key)).expect(v.name);
        let signature = Signature::from_bytes(&signature);
        assert!(
            verifying_key
                .verify_strict(&unhex(v.message), &signature)
                .is_err(),
            "{}: S + L",
            v.name
        );
    }
}

/// RFC 8032 section 5.1.3 step 1: decoding fails when the y-coordinate is `>= p`.
#[test]
fn ed25519_rejects_non_canonical_public_key_y() {
    // y = 3 is on the curve and not of small order.
    let mut canonical = [0u8; 32];
    canonical[0] = 3;
    assert!(Ed25519PublicKey::from_bytes(canonical).is_ok());

    // The same point encoded as y + p, with p = 2^255 - 19 (RFC 8032 section 5.1).
    let mut non_canonical = [0xffu8; 32];
    non_canonical[0] = 0xed + 3;
    non_canonical[31] = 0x7f;
    assert_eq!(
        Ed25519PublicKey::from_bytes(non_canonical),
        Err(CheckpointError::InvalidPublicKey)
    );
}

#[test]
fn hmac_sha256_rfc4231() {
    // (name, key, data, HMAC-SHA-256)
    let vectors = [
        // RFC 4231 section 4.2, Test Case 1
        (
            "RFC 4231 4.2",
            "0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b",
            "4869205468657265",
            "b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7",
        ),
        // RFC 4231 section 4.3, Test Case 2 (key shorter than the HMAC output)
        (
            "RFC 4231 4.3",
            "4a656665",
            "7768617420646f2079612077616e7420666f72206e6f7468696e673f",
            "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843",
        ),
        // RFC 4231 section 4.4, Test Case 3 (key and data together longer than one block)
        (
            "RFC 4231 4.4",
            "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
            concat!(
                "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
                "dddddddddddddddddddddddddddddddddddd",
            ),
            "773ea91e36800e46854db8ebd09181a72959098b3ef8c122d9635514ced565fe",
        ),
        // RFC 4231 section 4.5, Test Case 4
        (
            "RFC 4231 4.5",
            "0102030405060708090a0b0c0d0e0f10111213141516171819",
            concat!(
                "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd",
                "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd",
            ),
            "82558a389a443c0ea4cc819899f2083a85f0faa3e578f8077a2e3ff46729665b",
        ),
        // RFC 4231 section 4.7, Test Case 6 (key longer than one block, so it is hashed first)
        (
            "RFC 4231 4.7",
            concat!(
                "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
                "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
                "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
                "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
                "aaaaaa",
            ),
            concat!(
                "54657374205573696e67204c6172676572205468616e20426c6f636b2d53697a",
                "65204b6579202d2048617368204b6579204669727374",
            ),
            "60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54",
        ),
    ];
    for (name, key, data, expected) in vectors {
        let mut mac = <Hmac<Sha256> as Mac>::new_from_slice(&unhex(key)).expect(name);
        mac.update(&unhex(data));
        assert_eq!(hex::encode(mac.finalize().into_bytes()), expected, "{name}");
    }
}

#[test]
fn hkdf_sha256_rfc5869() {
    // (name, IKM, salt, info, PRK, OKM)
    let vectors = [
        // RFC 5869 appendix A.1, Test Case 1
        (
            "RFC 5869 A.1",
            "0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b",
            "000102030405060708090a0b0c",
            "f0f1f2f3f4f5f6f7f8f9",
            "077709362c2e32df0ddc3f0dc47bba6390b6c73bb50f9c3122ec844ad7c2b3e5",
            concat!(
                "3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf",
                "34007208d5b887185865",
            ),
        ),
        // RFC 5869 appendix A.2, Test Case 2 (longer inputs and outputs)
        (
            "RFC 5869 A.2",
            concat!(
                "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
                "202122232425262728292a2b2c2d2e2f303132333435363738393a3b3c3d3e3f",
                "404142434445464748494a4b4c4d4e4f",
            ),
            concat!(
                "606162636465666768696a6b6c6d6e6f707172737475767778797a7b7c7d7e7f",
                "808182838485868788898a8b8c8d8e8f909192939495969798999a9b9c9d9e9f",
                "a0a1a2a3a4a5a6a7a8a9aaabacadaeaf",
            ),
            concat!(
                "b0b1b2b3b4b5b6b7b8b9babbbcbdbebfc0c1c2c3c4c5c6c7c8c9cacbcccdcecf",
                "d0d1d2d3d4d5d6d7d8d9dadbdcdddedfe0e1e2e3e4e5e6e7e8e9eaebecedeeef",
                "f0f1f2f3f4f5f6f7f8f9fafbfcfdfeff",
            ),
            "06a6b88c5853361a06104c9ceb35b45cef760014904671014a193f40c15fc244",
            concat!(
                "b11e398dc80327a1c8e7f78c596a49344f012eda2d4efad8a050cc4c19afa97c",
                "59045a99cac7827271cb41c65e590e09da3275600c2f09b8367793a9aca3db71",
                "cc30c58179ec3e87c14c01d5c1f3434f1d87",
            ),
        ),
        // RFC 5869 appendix A.3, Test Case 3 (zero-length salt and info)
        (
            "RFC 5869 A.3",
            "0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b",
            "",
            "",
            "19ef24a32c717b167f33a91d6f648bdf96596776afdb6377ac434c1c293ccb04",
            concat!(
                "8da4e775a563c18f715f802a063c5a31b8a11f5c5ee1879ec3454e5f3c738d2d",
                "9d201395faa4b61a96c8",
            ),
        ),
    ];
    for (name, ikm, salt, info, prk, okm) in vectors {
        let (actual_prk, hkdf) = Hkdf::<Sha256>::extract(Some(&unhex(salt)), &unhex(ikm));
        assert_eq!(hex::encode(actual_prk), prk, "{name}: PRK");

        let mut actual_okm = vec![0u8; okm.len() / 2];
        hkdf.expand(&unhex(info), &mut actual_okm).expect(name);
        assert_eq!(hex::encode(actual_okm), okm, "{name}: OKM");
    }
}

/// "GCM spec" is McGrew and Viega, "The Galois/Counter Mode of Operation (GCM)", appendix B.
/// "NIST example" is the GCM-AES256 part of the NIST AES_GCM example values for SP 800-38D.
#[test]
fn aes_256_gcm_known_answers() {
    // (name, key, IV, AAD, plaintext, ciphertext, tag)
    let vectors = [
        // GCM spec, Test Case 13 (empty plaintext)
        (
            "GCM spec 13",
            "0000000000000000000000000000000000000000000000000000000000000000",
            "000000000000000000000000",
            "",
            "",
            "",
            "530f8afbc74536b9a963b4f1c4cb738b",
        ),
        // GCM spec, Test Case 14 (one zero block)
        (
            "GCM spec 14",
            "0000000000000000000000000000000000000000000000000000000000000000",
            "000000000000000000000000",
            "",
            "00000000000000000000000000000000",
            "cea7403d4d606b6e074ec5d3baf39d18",
            "d0d1c8a799996bf0265b98b5d48ab919",
        ),
        // GCM spec, Test Case 15; identical to NIST example GCM-AES256 #2
        (
            "GCM spec 15",
            "feffe9928665731c6d6a8f9467308308feffe9928665731c6d6a8f9467308308",
            "cafebabefacedbaddecaf888",
            "",
            concat!(
                "d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a72",
                "1c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b391aafd255",
            ),
            concat!(
                "522dc1f099567d07f47f37a32a84427d643a8cdcbfe5c0c97598a2bd2555d1aa",
                "8cb08e48590dbb3da7b08b1056828838c5f61e6393ba7a0abcc9f662898015ad",
            ),
            "b094dac5d93471bdec1a502270e3cc6c",
        ),
        // GCM spec, Test Case 16 (AAD and a partial final block)
        (
            "GCM spec 16",
            "feffe9928665731c6d6a8f9467308308feffe9928665731c6d6a8f9467308308",
            "cafebabefacedbaddecaf888",
            "feedfacedeadbeeffeedfacedeadbeefabaddad2",
            concat!(
                "d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a72",
                "1c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b39",
            ),
            concat!(
                "522dc1f099567d07f47f37a32a84427d643a8cdcbfe5c0c97598a2bd2555d1aa",
                "8cb08e48590dbb3da7b08b1056828838c5f61e6393ba7a0abcc9f662",
            ),
            "76fc6ece0f4e1768cddf8853bb2d551b",
        ),
        // NIST example GCM-AES256 #5 (AAD and a partial final block)
        (
            "NIST GCM-AES256 example 5",
            "feffe9928665731c6d6a8f9467308308feffe9928665731c6d6a8f9467308308",
            "cafebabefacedbaddecaf888",
            "3ad77bb40d7a3660a89ecaf32466ef97f5d3d585",
            concat!(
                "d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a72",
                "1c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b39",
            ),
            concat!(
                "522dc1f099567d07f47f37a32a84427d643a8cdcbfe5c0c97598a2bd2555d1aa",
                "8cb08e48590dbb3da7b08b1056828838c5f61e6393ba7a0abcc9f662",
            ),
            "e097195f4532da895fb917a5a55c6aa0",
        ),
    ];
    for (name, key, iv, aad, plaintext, ciphertext, tag) in vectors {
        let cipher = Aes256Gcm::new_from_slice(&unhex(key)).expect(name);
        let iv: [u8; 12] = unhex_array(iv);
        let nonce = Nonce::from_slice(&iv);
        let (aad, plaintext) = (unhex(aad), unhex(plaintext));

        let sealed = cipher
            .encrypt(
                nonce,
                Payload {
                    msg: &plaintext,
                    aad: &aad,
                },
            )
            .expect(name);
        assert_eq!(hex::encode(&sealed), format!("{ciphertext}{tag}"), "{name}");

        let opened = cipher.decrypt(
            nonce,
            Payload {
                msg: &sealed,
                aad: &aad,
            },
        );
        assert_eq!(opened, Ok(plaintext), "{name}");

        let mut forged = sealed;
        *forged.last_mut().expect("tag is present") ^= 1;
        let rejected = cipher.decrypt(
            nonce,
            Payload {
                msg: &forged,
                aad: &aad,
            },
        );
        assert!(rejected.is_err(), "{name}: altered tag");
    }
}

/// SHA-256 is specified in FIPS 180-4 section 6.2, which leaves example values to separate
/// NIST files: the SHA256 example document and the CAVP SHA byte test vectors.
#[test]
fn sha256_known_answers() {
    let vectors = [
        // NIST CAVP SHA256ShortMsg.rsp, Len = 0
        (
            "",
            "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
        ),
        // NIST SHA256 example document, One Block Message Sample
        (
            "abc",
            "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
        ),
        // NIST SHA256 example document, Two Block Message Sample (448-bit message)
        (
            "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq",
            "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1",
        ),
    ];
    for (message, expected) in vectors {
        assert_eq!(
            hex::encode(Sha256::digest(message)),
            expected,
            "{message:?}"
        );
    }
}

/// RFC 9106 section 5.3: Argon2id v19, 32 KiB, 3 passes, 4 lanes, 32-byte tag.
#[cfg(feature = "argon2")]
#[test]
fn argon2id_rfc9106() {
    use argon2::{Algorithm, Argon2, AssociatedData, ParamsBuilder, Version};

    let password = unhex("0101010101010101010101010101010101010101010101010101010101010101");
    let salt = unhex("02020202020202020202020202020202");
    let secret = unhex("0303030303030303");
    let associated_data = unhex("040404040404040404040404");
    let expected = "0d640df58d78766c08c037a34a8b53c9d01ef0452d75b65eb52520e96b01e659";

    let params = ParamsBuilder::new()
        .m_cost(32)
        .t_cost(3)
        .p_cost(4)
        .data(AssociatedData::new(&associated_data).expect("associated data fits"))
        .output_len(32)
        .build()
        .expect("RFC 9106 parameters are valid");
    let mut tag = [0u8; 32];
    Argon2::new_with_secret(&secret, Algorithm::Argon2id, Version::V0x13, params)
        .expect("secret fits")
        .hash_password_into(&password, &salt, &mut tag)
        .expect("RFC 9106 inputs are valid");
    assert_eq!(hex::encode(tag), expected);
}
