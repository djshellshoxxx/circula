//! Offline cryptographic verification library for Circula artifacts.
//!
//! Verifies backup manifests, encrypted `CIRCBK1` backup containers, off-host
//! audit-chain anchors, Ed25519 single-signer and M-of-N quorum checkpoints,
//! and hash-chained audit event logs using [`circula_crypto`]. Also checks
//! unpacked export packages against their manifest.
//!
//! # Security Properties
//! - `#![forbid(unsafe_code)]` across the entire crate.
//! - Zero `unwrap()` or `expect()` calls in library or CLI production paths.
//! - Secret key material is wrapped in [`circula_crypto::secret::SecretBytes`]
//!   and is never echoed to stdout, stderr, or [`VerifyReport`] payloads.
//! - Digest comparisons use constant-time equality ([`ct_eq_slices`]).

#![forbid(unsafe_code)]
#![warn(missing_docs)]

pub mod cli;
mod export;
pub mod report;

use std::collections::BTreeSet;

use circula_crypto::anchor::{verify_anchor_json, AnchorAuthStatus};
use circula_crypto::audit::{verify_audit_chain, AuditEventRecord};
use circula_crypto::backup::{verify_backup, verify_backup_digest, verify_backup_digest_reader};
use circula_crypto::checkpoint::{
    verify_monotonic_progression, CheckpointPayload, CheckpointVerifier, Ed25519CheckpointVerifier,
    Ed25519PublicKey, Ed25519QuorumVerifier, MultiKeyCheckpointVerifier, QuorumCheckpoint,
    SignedCheckpoint,
};
use circula_crypto::manifest::{
    parse_manifest_json, verify_manifest_auth, ManifestAuthStatus, ManifestHmacVersion,
};
use circula_crypto::secret::{ct_eq_slices, SecretBytes};
use serde_json::json;
use sha2::{Digest, Sha256};

pub use export::verify_export_files;
pub use report::VerifyReport;

const KIND_MANIFEST: &str = "manifest";
const KIND_BACKUP: &str = "backup";
const KIND_ANCHOR: &str = "anchor";
const KIND_CHECKPOINT: &str = "checkpoint";
const KIND_AUDIT_CHAIN: &str = "audit-chain";

fn validate_checkpoint_payload(payload: &CheckpointPayload) -> Result<(), String> {
    if payload.audit_seq < 0 {
        return Err(format!(
            "checkpoint has negative audit_seq: {}",
            payload.audit_seq
        ));
    }
    if payload.ledger_seq < 0 {
        return Err(format!(
            "checkpoint has negative ledger_seq: {}",
            payload.ledger_seq
        ));
    }
    if payload.backup_seq < 0 {
        return Err(format!(
            "checkpoint has negative backup_seq: {}",
            payload.backup_seq
        ));
    }
    if (payload.audit_seq == 0) != payload.audit_hash.is_empty() {
        return Err("checkpoint audit_hash must be empty iff audit_seq == 0".to_string());
    }
    Ok(())
}

/// Verifies a backup manifest JSON document (v2 or legacy v1 HMAC-SHA256) and
/// optionally compares its recorded `sha256` against `expected_sha256`.
///
/// - When `key` is `Some(bytes)`, missing or invalid MACs fail verification.
/// - When `key` is `None`, the manifest is parsed and reported cleanly as
///   `"unauthenticated"` (unsupported `hmac_version` values are still rejected).
pub fn verify_manifest_bytes(
    manifest_json: &[u8],
    key: Option<&[u8]>,
    expected_sha256: Option<&str>,
) -> VerifyReport {
    let manifest = match parse_manifest_json(manifest_json) {
        Ok(m) => m,
        Err(err) => {
            return VerifyReport::fail_one(KIND_MANIFEST, json!({}), err.to_string());
        }
    };

    let secret_key = key.map(SecretBytes::new);
    let mut findings = Vec::new();
    let mut auth_label = "error";
    let mut hmac_version_label: Option<&'static str> = None;

    match verify_manifest_auth(&manifest, secret_key.as_ref()) {
        Ok(ManifestAuthStatus::Authenticated { version }) => {
            auth_label = "authenticated";
            hmac_version_label = Some(match version {
                ManifestHmacVersion::LegacyV1 => "v1",
                ManifestHmacVersion::V2 => "v2",
            });
        }
        Ok(ManifestAuthStatus::Unauthenticated) => {
            auth_label = "unauthenticated";
        }
        Err(err) => {
            findings.push(err.to_string());
        }
    }

    let mut sha256_checked = false;
    let mut sha256_match: Option<bool> = None;
    if let Some(expected) = expected_sha256 {
        sha256_checked = true;
        let expected_norm = expected.trim().to_ascii_lowercase();
        let actual_norm = manifest.sha256.trim().to_ascii_lowercase();
        let matched = !expected_norm.is_empty()
            && ct_eq_slices(actual_norm.as_bytes(), expected_norm.as_bytes());
        sha256_match = Some(matched);
        if !matched {
            findings.push(format!(
                "manifest sha256 mismatch: expected {}, got {}",
                expected_norm, actual_norm
            ));
        }
    }

    let details = json!({
        "format": manifest.format,
        "created_at": manifest.created_at,
        "schema_version": manifest.schema_version,
        "bytes": manifest.bytes,
        "sha256": manifest.sha256,
        "encrypted": manifest.encrypted,
        "plaintext": manifest.plaintext,
        "hmac_version": hmac_version_label,
        "auth": auth_label,
        "sha256_checked": sha256_checked,
        "sha256_match": sha256_match,
    });

    if findings.is_empty() {
        VerifyReport::pass(KIND_MANIFEST, details)
    } else {
        VerifyReport::fail(KIND_MANIFEST, details, findings)
    }
}

/// Verifies an encrypted `CIRCBK1` backup container by decrypting and
/// authenticating every chunk and validating framing/final-chunk invariants.
///
/// The `secret` bytes are never included in the returned [`VerifyReport`].
pub fn verify_backup_bytes(container: &[u8], secret: &[u8]) -> VerifyReport {
    match verify_backup(container, secret) {
        Ok((header, chunk_count, plaintext_len)) => VerifyReport::pass(
            KIND_BACKUP,
            json!({
                "kdf": header.kdf,
                "chunk_size": header.chunk_size,
                "chunk_count": chunk_count,
                "plaintext_len": plaintext_len,
            }),
        ),
        Err(err) => VerifyReport::fail_one(KIND_BACKUP, json!({}), err.to_string()),
    }
}

/// Streaming equivalent of [`verify_backup_bytes`] that authenticates every
/// chunk tag and framing byte using O(`chunk_size`) memory.
///
/// The `secret` bytes are never included in the returned [`VerifyReport`].
pub fn verify_backup_reader<R: std::io::Read>(reader: R, secret: &[u8]) -> VerifyReport {
    match circula_crypto::backup::verify_backup_reader(reader, secret) {
        Ok((header, chunk_count, plaintext_len)) => VerifyReport::pass(
            KIND_BACKUP,
            json!({
                "kdf": header.kdf,
                "chunk_size": header.chunk_size,
                "chunk_count": chunk_count,
                "plaintext_len": plaintext_len,
            }),
        ),
        Err(err) => VerifyReport::fail_one(KIND_BACKUP, json!({}), err.to_string()),
    }
}

/// Verify a signed encrypted snapshot pair against Go snapshot.go. Authenticate
/// the manifest and check ciphertext before decrypting, then verify every AEAD
/// tag and both plaintext commitments. File names remain renameable.
/// A pass does not establish freshness or validate SQLite or ledger contents.
/// Compare the authenticated v2 sequence against an independent rollback anchor.
pub fn verify_signed_backup_bytes(
    manifest_json: &[u8],
    container: &[u8],
    signing_key: &[u8],
    encryption_secret: &[u8],
) -> VerifyReport {
    verify_backup_pair(
        manifest_json,
        container,
        signing_key,
        encryption_secret,
        None,
    )
}

/// Verify the signed encrypted pair and enforce the signed v1 rollback anchor
/// using the same signing key. Keep the anchor independently of the backup.
pub fn verify_anchored_backup_bytes(
    manifest_json: &[u8],
    container: &[u8],
    signing_key: &[u8],
    encryption_secret: &[u8],
    rollback_anchor: &[u8],
) -> VerifyReport {
    verify_backup_pair(
        manifest_json,
        container,
        signing_key,
        encryption_secret,
        Some(rollback_anchor),
    )
}

/// Streaming equivalent of [`verify_signed_backup_bytes`]. Authenticates the
/// manifest before reading from `reader`, then computes ciphertext SHA-256 +
/// length, AEAD decryption, and plaintext SHA-256 + length in a single pass.
pub fn verify_signed_backup_reader<R: std::io::Read>(
    manifest_json: &[u8],
    reader: R,
    signing_key: &[u8],
    encryption_secret: &[u8],
) -> VerifyReport {
    verify_backup_pair_reader(manifest_json, reader, signing_key, encryption_secret, None)
}

/// Streaming equivalent of [`verify_anchored_backup_bytes`]. Authenticates the
/// manifest and rollback anchor before reading from `reader`, then verifies
/// ciphertext and plaintext commitments and all AEAD chunk tags in one pass.
pub fn verify_anchored_backup_reader<R: std::io::Read>(
    manifest_json: &[u8],
    reader: R,
    signing_key: &[u8],
    encryption_secret: &[u8],
    rollback_anchor: &[u8],
) -> VerifyReport {
    verify_backup_pair_reader(
        manifest_json,
        reader,
        signing_key,
        encryption_secret,
        Some(rollback_anchor),
    )
}

fn authenticate_backup_manifest(
    manifest_json: &[u8],
    signing_key: &[u8],
    rollback_anchor: Option<&[u8]>,
) -> Result<
    (
        circula_crypto::manifest::BackupManifest,
        ManifestHmacVersion,
    ),
    String,
> {
    if manifest_json.len() > 1 << 20 {
        return Err("manifest exceeds 1 MiB".to_string());
    }
    let Ok(manifest) = parse_manifest_json(manifest_json) else {
        return Err("invalid backup manifest".to_string());
    };
    let key = SecretBytes::new(signing_key);
    let version = if let Some(anchor) = rollback_anchor {
        if let Err(err) =
            circula_crypto::rollback::verify_anchored_manifest(&manifest, anchor, &key)
        {
            return Err(err.to_string());
        }
        ManifestHmacVersion::V2
    } else {
        let Ok(ManifestAuthStatus::Authenticated { version }) =
            verify_manifest_auth(&manifest, Some(&key))
        else {
            return Err("backup manifest authentication failed".to_string());
        };
        version
    };
    if !manifest.encrypted
        || manifest.plaintext
        || !manifest.purpose.is_empty()
        || manifest.cipher != "aes-256-gcm-chunked-v1"
    {
        return Err("expected encrypted CIRCBK1 manifest".to_string());
    }
    Ok((manifest, version))
}

fn verify_backup_pair(
    manifest_json: &[u8],
    container: &[u8],
    signing_key: &[u8],
    encryption_secret: &[u8],
    rollback_anchor: Option<&[u8]>,
) -> VerifyReport {
    const KIND: &str = "signed-backup";
    let fail = |finding: &str| VerifyReport::fail_one(KIND, json!({}), finding);
    let (manifest, version) =
        match authenticate_backup_manifest(manifest_json, signing_key, rollback_anchor) {
            Ok(pair) => pair,
            Err(msg) => return fail(&msg),
        };
    if usize::try_from(manifest.bytes) != Ok(container.len())
        || !ct_eq_slices(
            hex::encode(Sha256::digest(container)).as_bytes(),
            manifest.sha256.as_bytes(),
        )
    {
        return fail("ciphertext length or SHA-256 mismatch");
    }
    let (len, digest) = match verify_backup_digest(container, encryption_secret) {
        Ok(results) => results,
        Err(err) => return fail(&err.to_string()),
    };
    if u64::try_from(manifest.plaintext_bytes) != Ok(len)
        || !ct_eq_slices(
            hex::encode(digest).as_bytes(),
            manifest.plaintext_sha256.as_bytes(),
        )
    {
        return fail("plaintext length or SHA-256 mismatch");
    }
    VerifyReport::pass(
        KIND,
        json!({
            "hmac_version": if version == ManifestHmacVersion::V2 { "v2" } else { "v1" },
            "backup_seq": manifest.backup_seq,
            "rollback_checked": rollback_anchor.is_some(),
            "bytes": container.len(),
            "plaintext_bytes": len,
        }),
    )
}

fn verify_backup_pair_reader<R: std::io::Read>(
    manifest_json: &[u8],
    reader: R,
    signing_key: &[u8],
    encryption_secret: &[u8],
    rollback_anchor: Option<&[u8]>,
) -> VerifyReport {
    const KIND: &str = "signed-backup";
    let fail = |finding: &str| VerifyReport::fail_one(KIND, json!({}), finding);
    let (manifest, version) =
        match authenticate_backup_manifest(manifest_json, signing_key, rollback_anchor) {
            Ok(pair) => pair,
            Err(msg) => return fail(&msg),
        };
    let Ok(expected_ct_len) = u64::try_from(manifest.bytes) else {
        return fail("ciphertext length or SHA-256 mismatch");
    };
    let bounded = reader.take(expected_ct_len.saturating_add(1));
    let (_, _, pt_len, pt_digest, ct_len, ct_digest) =
        match verify_backup_digest_reader(bounded, encryption_secret) {
            Ok(results) => results,
            Err(err) => return fail(&err.to_string()),
        };
    if ct_len != expected_ct_len
        || !ct_eq_slices(
            hex::encode(ct_digest).as_bytes(),
            manifest.sha256.as_bytes(),
        )
    {
        return fail("ciphertext length or SHA-256 mismatch");
    }
    if u64::try_from(manifest.plaintext_bytes) != Ok(pt_len)
        || !ct_eq_slices(
            hex::encode(pt_digest).as_bytes(),
            manifest.plaintext_sha256.as_bytes(),
        )
    {
        return fail("plaintext length or SHA-256 mismatch");
    }
    VerifyReport::pass(
        KIND,
        json!({
            "hmac_version": if version == ManifestHmacVersion::V2 { "v2" } else { "v1" },
            "backup_seq": manifest.backup_seq,
            "rollback_checked": rollback_anchor.is_some(),
            "bytes": ct_len,
            "plaintext_bytes": pt_len,
        }),
    )
}

/// Verifies an off-host audit-chain anchor JSON file (v1 or v2) and its
/// optional HMAC-SHA256 tag.
pub fn verify_anchor_bytes(anchor_json: &[u8], key: Option<&[u8]>) -> VerifyReport {
    let (anchor, status) = match verify_anchor_json(anchor_json, key) {
        Ok(res) => res,
        Err(err) => {
            return VerifyReport::fail_one(KIND_ANCHOR, json!({}), err.to_string());
        }
    };

    let mut findings = Vec::new();
    let auth_label = match status {
        AnchorAuthStatus::Verified => "verified",
        AnchorAuthStatus::Unauthenticated => "unauthenticated",
        AnchorAuthStatus::MissingMac => {
            findings
                .push("anchor carries no MAC while a verification key was provided".to_string());
            "missing_mac"
        }
        AnchorAuthStatus::KeyMissingForMac => {
            findings.push(
                "anchor carries a MAC but no verification key was provided, so it is unauthenticated"
                    .to_string(),
            );
            "key_missing_for_mac"
        }
    };

    let platform_seq = anchor.platform.as_ref().map(|p| p.seq);
    let details = json!({
        "version": anchor.version,
        "created_at": anchor.created_at,
        "db_id": anchor.db_id,
        "network_count": anchor.networks.len(),
        "has_platform": anchor.platform.is_some(),
        "platform_seq": platform_seq,
        "auth": auth_label,
    });

    if findings.is_empty() {
        VerifyReport::pass(KIND_ANCHOR, details)
    } else {
        VerifyReport::fail(KIND_ANCHOR, details, findings)
    }
}

fn parse_pubkey_entry(entry: &str) -> Result<(Option<String>, Ed25519PublicKey), String> {
    let trimmed = entry.trim();
    if let Some((signer_id, hex_str)) = trimmed.split_once('=') {
        if signer_id.is_empty() {
            return Err("checkpoint pubkey entry has empty signer_id".to_string());
        }
        let pk = Ed25519PublicKey::from_hex(hex_str.trim())
            .map_err(|err| format!("invalid Ed25519 public key for signer '{signer_id}': {err}"))?;
        Ok((Some(signer_id.to_string()), pk))
    } else {
        let pk = Ed25519PublicKey::from_hex(trimmed)
            .map_err(|err| format!("invalid Ed25519 public key: {err}"))?;
        Ok((None, pk))
    }
}

fn verify_single_checkpoint(
    candidate: &SignedCheckpoint,
    prev_bytes: Option<&[u8]>,
    explicit_id: Option<&str>,
    pk: Ed25519PublicKey,
) -> VerifyReport {
    let verifier = match explicit_id {
        Some(id) => match Ed25519CheckpointVerifier::with_signer_id(pk, id) {
            Ok(v) => v,
            Err(err) => return VerifyReport::fail_one(KIND_CHECKPOINT, json!({}), err.to_string()),
        },
        None => Ed25519CheckpointVerifier::any_signer_id(pk),
    };

    let mut rollback_checked = false;
    if let Some(prev_raw) = prev_bytes {
        rollback_checked = true;
        let prev: SignedCheckpoint = match serde_json::from_slice(prev_raw) {
            Ok(p) => p,
            Err(err) => {
                return VerifyReport::fail_one(
                    KIND_CHECKPOINT,
                    json!({ "mode": "single", "rollback_checked": true }),
                    format!("invalid previous checkpoint JSON: {err}"),
                );
            }
        };
        if let Err(err) = verify_monotonic_progression(&prev, candidate, &verifier) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "single",
                    "signer_id": candidate.signer_id,
                    "network_id": candidate.payload.network_id,
                    "audit_seq": candidate.payload.audit_seq,
                    "ledger_seq": candidate.payload.ledger_seq,
                    "backup_seq": candidate.payload.backup_seq,
                    "rollback_checked": true,
                }),
                err.to_string(),
            );
        }
    } else {
        if let Err(err) = verifier.verify_checkpoint(candidate) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "single",
                    "signer_id": candidate.signer_id,
                    "rollback_checked": false,
                }),
                err.to_string(),
            );
        }
        if let Err(err) = validate_checkpoint_payload(&candidate.payload) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "single",
                    "signer_id": candidate.signer_id,
                    "rollback_checked": false,
                }),
                err,
            );
        }
    }

    VerifyReport::pass(
        KIND_CHECKPOINT,
        json!({
            "mode": "single",
            "signer_id": candidate.signer_id,
            "network_id": candidate.payload.network_id,
            "audit_seq": candidate.payload.audit_seq,
            "audit_hash": candidate.payload.audit_hash,
            "ledger_seq": candidate.payload.ledger_seq,
            "backup_seq": candidate.payload.backup_seq,
            "rollback_checked": rollback_checked,
        }),
    )
}

fn verify_multikey_single_checkpoint(
    candidate: &SignedCheckpoint,
    prev_bytes: Option<&[u8]>,
    entries: &[(Option<String>, Ed25519PublicKey)],
) -> VerifyReport {
    let mut keyring = MultiKeyCheckpointVerifier::new();
    for (explicit_id, pk) in entries {
        let id = explicit_id.clone().unwrap_or_else(|| pk.to_hex());
        if let Err(err) = keyring.try_insert(id, *pk) {
            return VerifyReport::fail_one(KIND_CHECKPOINT, json!({}), err.to_string());
        }
    }

    let mut rollback_checked = false;
    if let Some(prev_raw) = prev_bytes {
        rollback_checked = true;
        let prev: SignedCheckpoint = match serde_json::from_slice(prev_raw) {
            Ok(p) => p,
            Err(err) => {
                return VerifyReport::fail_one(
                    KIND_CHECKPOINT,
                    json!({ "mode": "multi-key-single", "rollback_checked": true }),
                    format!("invalid previous checkpoint JSON: {err}"),
                );
            }
        };
        if let Err(err) = verify_monotonic_progression(&prev, candidate, &keyring) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "multi-key-single",
                    "signer_id": candidate.signer_id,
                    "rollback_checked": true,
                }),
                err.to_string(),
            );
        }
    } else {
        if let Err(err) = keyring.verify_checkpoint(candidate) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "multi-key-single",
                    "signer_id": candidate.signer_id,
                    "rollback_checked": false,
                }),
                err.to_string(),
            );
        }
        if let Err(err) = validate_checkpoint_payload(&candidate.payload) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "multi-key-single",
                    "signer_id": candidate.signer_id,
                    "rollback_checked": false,
                }),
                err,
            );
        }
    }

    VerifyReport::pass(
        KIND_CHECKPOINT,
        json!({
            "mode": "multi-key-single",
            "signer_id": candidate.signer_id,
            "network_id": candidate.payload.network_id,
            "audit_seq": candidate.payload.audit_seq,
            "audit_hash": candidate.payload.audit_hash,
            "ledger_seq": candidate.payload.ledger_seq,
            "backup_seq": candidate.payload.backup_seq,
            "rollback_checked": rollback_checked,
        }),
    )
}

fn verify_quorum(
    candidate: &QuorumCheckpoint,
    prev_bytes: Option<&[u8]>,
    entries: &[(Option<String>, Ed25519PublicKey)],
    threshold: usize,
) -> VerifyReport {
    let trusted: Vec<(String, Ed25519PublicKey)> = entries
        .iter()
        .map(|(explicit_id, pk)| {
            let id = explicit_id.clone().unwrap_or_else(|| pk.to_hex());
            (id, *pk)
        })
        .collect();

    let quorum = match Ed25519QuorumVerifier::new(trusted, threshold) {
        Ok(q) => q,
        Err(err) => {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({ "mode": "quorum", "threshold": threshold }),
                err.to_string(),
            );
        }
    };

    let mut rollback_checked = false;
    if let Some(prev_raw) = prev_bytes {
        rollback_checked = true;
        let prev: QuorumCheckpoint = match serde_json::from_slice(prev_raw) {
            Ok(p) => p,
            Err(err) => {
                return VerifyReport::fail_one(
                    KIND_CHECKPOINT,
                    json!({ "mode": "quorum", "threshold": threshold, "rollback_checked": true }),
                    format!("invalid previous quorum checkpoint JSON: {err}"),
                );
            }
        };
        if let Err(err) = quorum.verify_monotonic_progression(&prev, candidate) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "quorum",
                    "threshold": threshold,
                    "total_trusted": entries.len(),
                    "network_id": candidate.payload.network_id,
                    "audit_seq": candidate.payload.audit_seq,
                    "ledger_seq": candidate.payload.ledger_seq,
                    "backup_seq": candidate.payload.backup_seq,
                    "rollback_checked": true,
                }),
                err.to_string(),
            );
        }
    }

    let verification = match quorum.verify(candidate) {
        Ok(v) => v,
        Err(err) => {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "quorum",
                    "threshold": threshold,
                    "total_trusted": entries.len(),
                    "rollback_checked": rollback_checked,
                }),
                err.to_string(),
            );
        }
    };

    if !rollback_checked {
        if let Err(err) = validate_checkpoint_payload(&candidate.payload) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({
                    "mode": "quorum",
                    "threshold": verification.threshold,
                    "total_trusted": verification.total_trusted,
                    "rollback_checked": false,
                }),
                err,
            );
        }
    }

    VerifyReport::pass(
        KIND_CHECKPOINT,
        json!({
            "mode": "quorum",
            "verified_signers": verification.verified_signers,
            "threshold": verification.threshold,
            "total_trusted": verification.total_trusted,
            "network_id": candidate.payload.network_id,
            "audit_seq": candidate.payload.audit_seq,
            "audit_hash": candidate.payload.audit_hash,
            "ledger_seq": candidate.payload.ledger_seq,
            "backup_seq": candidate.payload.backup_seq,
            "rollback_checked": rollback_checked,
        }),
    )
}

/// Verifies a single-signer or M-of-N threshold quorum checkpoint JSON document,
/// with optional rollback and equivocation checking against `prev_checkpoint_json`.
///
/// Each element of `pubkeys_hex` is either a 64-char hex Ed25519 public key or
/// `signer_id=<64-char hex>` when explicit signer ID binding is desired.
pub fn verify_checkpoint_bytes(
    checkpoint_json: &[u8],
    pubkeys_hex: &[String],
    threshold: usize,
    prev_checkpoint_json: Option<&[u8]>,
) -> VerifyReport {
    if pubkeys_hex.is_empty() {
        return VerifyReport::fail_one(
            KIND_CHECKPOINT,
            json!({}),
            "at least one Ed25519 public key is required",
        );
    }
    if threshold == 0 || threshold > pubkeys_hex.len() {
        return VerifyReport::fail_one(
            KIND_CHECKPOINT,
            json!({ "threshold": threshold, "total_trusted": pubkeys_hex.len() }),
            format!(
                "invalid quorum threshold {threshold} for {} trusted signers",
                pubkeys_hex.len()
            ),
        );
    }

    let mut entries = Vec::with_capacity(pubkeys_hex.len());
    let mut seen_keys = BTreeSet::new();
    for raw in pubkeys_hex {
        let (id, pk) = match parse_pubkey_entry(raw) {
            Ok(pair) => pair,
            Err(err) => return VerifyReport::fail_one(KIND_CHECKPOINT, json!({}), err),
        };
        if !seen_keys.insert(*pk.as_bytes()) {
            return VerifyReport::fail_one(
                KIND_CHECKPOINT,
                json!({}),
                "duplicate Ed25519 public key in trusted signer set",
            );
        }
        entries.push((id, pk));
    }

    if entries.len() == 1 && threshold == 1 {
        if let Ok(single) = serde_json::from_slice::<SignedCheckpoint>(checkpoint_json) {
            let (ref explicit_id, pk) = entries[0];
            return verify_single_checkpoint(
                &single,
                prev_checkpoint_json,
                explicit_id.as_deref(),
                pk,
            );
        }
        if let Ok(quorum) = serde_json::from_slice::<QuorumCheckpoint>(checkpoint_json) {
            return verify_quorum(&quorum, prev_checkpoint_json, &entries, threshold);
        }
        return VerifyReport::fail_one(
            KIND_CHECKPOINT,
            json!({}),
            "invalid checkpoint JSON: expected SignedCheckpoint or QuorumCheckpoint",
        );
    }

    if let Ok(quorum) = serde_json::from_slice::<QuorumCheckpoint>(checkpoint_json) {
        return verify_quorum(&quorum, prev_checkpoint_json, &entries, threshold);
    }

    if threshold == 1 {
        if let Ok(single) = serde_json::from_slice::<SignedCheckpoint>(checkpoint_json) {
            return verify_multikey_single_checkpoint(&single, prev_checkpoint_json, &entries);
        }
    }

    VerifyReport::fail_one(
        KIND_CHECKPOINT,
        json!({ "threshold": threshold, "total_trusted": entries.len() }),
        "invalid checkpoint JSON for quorum verification",
    )
}

/// Verifies an ordered JSON array of [`AuditEventRecord`] entries against the
/// CPS-013 hash-chain specification and optional recorded `audit_heads` state.
pub fn verify_audit_chain_bytes(
    events_json: &[u8],
    expected_head_seq: Option<i64>,
    expected_head_hash: Option<&str>,
) -> VerifyReport {
    let events: Vec<AuditEventRecord> = match serde_json::from_slice(events_json) {
        Ok(e) => e,
        Err(err) => {
            return VerifyReport::fail_one(
                KIND_AUDIT_CHAIN,
                json!({}),
                format!("invalid audit events JSON: {err}"),
            );
        }
    };

    let expected_head = match (expected_head_seq, expected_head_hash) {
        (Some(seq), Some(hash)) => Some((seq, hash)),
        (None, None) => None,
        _ => {
            return VerifyReport::fail_one(
                KIND_AUDIT_CHAIN,
                json!({}),
                "expected_head_seq and expected_head_hash must both be provided or both omitted",
            );
        }
    };

    let report = verify_audit_chain(&events, expected_head);
    let details = json!({
        "events_checked": report.events_checked,
        "last_seq": report.last_seq,
        "last_hash": report.last_hash,
    });

    if report.is_valid() {
        VerifyReport::pass(KIND_AUDIT_CHAIN, details)
    } else {
        let findings = report.findings.iter().map(ToString::to_string).collect();
        VerifyReport::fail(KIND_AUDIT_CHAIN, details, findings)
    }
}
