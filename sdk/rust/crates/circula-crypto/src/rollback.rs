//! Read-only verification of Go's signed backup rollback anchor v1.
//! The caller must supply a trusted, independently retained anchor. Replacing
//! both backup and anchor with older authentic copies cannot be detected here.
//!
//! # Examples
//!
//! ```
//! use circula_crypto::manifest::{parse_manifest_json, sign_manifest_v2};
//! use circula_crypto::rollback::{verify_anchored_manifest, RollbackError};
//! use circula_crypto::secret::SecretBytes;
//!
//! let signing_key = SecretBytes::new(b"test-rollback-signing-key");
//! let manifest_json = br#"{
//!     "format": 1,
//!     "created_at": "2026-12-20T00:00:00Z",
//!     "reason": "scheduled",
//!     "app_version": "0.1.0",
//!     "schema_version": 34,
//!     "file": "backup.db.enc",
//!     "bytes": 1024,
//!     "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
//!     "integrity_check": "ok",
//!     "ledger_verification": {"status": "ok", "networks": 1, "failing_networks": 0},
//!     "encrypted": true,
//!     "hmac_version": 2,
//!     "backup_seq": 5
//! }"#;
//! let mut manifest = parse_manifest_json(manifest_json).expect("manifest");
//! sign_manifest_v2(&mut manifest, &signing_key).expect("sign");
//!
//! // Malformed or unauthenticated anchors are rejected with RollbackError::InvalidAnchor.
//! assert_eq!(
//!     verify_anchored_manifest(&manifest, b"{}", &signing_key),
//!     Err(RollbackError::InvalidAnchor)
//! );
//! ```

use crate::go_json::to_go_json_vec;
use crate::manifest::{
    parse_utc_instant, verify_manifest_auth, BackupManifest, ManifestAuthStatus,
    ManifestHmacVersion, MANIFEST_FORMAT,
};
use crate::secret::{ct_eq_slices, SecretBytes};
use alloc::string::String;
use core::fmt;
use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use sha2::Sha256;

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct Anchor {
    version: i32,
    backup_seq: i64,
    created_at: String,
    schema_version: i32,
    backup_sha256: String,
    #[serde(skip_serializing)]
    hmac_sha256: String,
}

/// Signed backup freshness check failures.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RollbackError {
    /// A signed v2 manifest with valid metadata is required.
    InvalidManifest,
    /// The anchor is missing, malformed, oversized, or unauthenticated.
    InvalidAnchor,
    /// The candidate regresses in sequence or timestamp.
    Rollback,
    /// The same sequence binds different content, schema or timestamp.
    Equivocation,
}

impl fmt::Display for RollbackError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(match self {
            Self::InvalidManifest => "invalid or unauthenticated v2 backup manifest",
            Self::InvalidAnchor => "invalid or unauthenticated backup rollback anchor",
            Self::Rollback => "backup sequence or timestamp regressed",
            Self::Equivocation => "backup conflicts with the anchored sequence",
        })
    }
}

impl core::error::Error for RollbackError {}

/// Authenticate the manifest and the supplied anchor and enforce
/// CheckRestoreRollback's no-override policy. This only checks metadata.
/// Callers must independently verify the actual encrypted backup bytes.
pub fn verify_anchored_manifest(
    manifest: &BackupManifest,
    anchor_json: &[u8],
    signing_key: &SecretBytes,
) -> Result<(), RollbackError> {
    use RollbackError::*;
    if manifest.format != MANIFEST_FORMAT
        || manifest.sha256.trim().is_empty()
        || manifest.sha256.trim() != manifest.sha256
        || !matches!(
            verify_manifest_auth(manifest, Some(signing_key)),
            Ok(ManifestAuthStatus::Authenticated {
                version: ManifestHmacVersion::V2
            })
        )
    {
        return Err(InvalidManifest);
    }
    let candidate = parse_utc_instant(&manifest.created_at).map_err(|_| InvalidManifest)?;
    if candidate == (-62_135_596_800, 0) {
        // Go time.Time{} (0001-01-01T00:00:00Z)
        return Err(InvalidManifest);
    }
    if anchor_json.len() > 64 * 1024
        || anchor_json.iter().find(|b| !b.is_ascii_whitespace()) != Some(&b'{')
    {
        return Err(InvalidAnchor);
    }
    let anchor: Anchor = serde_json::from_slice(anchor_json).map_err(|_| InvalidAnchor)?;
    if anchor.version != 1
        || anchor.backup_seq <= 0
        || anchor.schema_version < 0
        || anchor.backup_sha256.trim().is_empty()
        || anchor.backup_sha256.trim() != anchor.backup_sha256
    {
        return Err(InvalidAnchor);
    }
    let anchored = parse_utc_instant(&anchor.created_at).map_err(|_| InvalidAnchor)?;
    let payload = to_go_json_vec(&anchor).map_err(|_| InvalidAnchor)?;
    let tag = hex::decode(&anchor.hmac_sha256).map_err(|_| InvalidAnchor)?;
    let mut mac =
        Hmac::<Sha256>::new_from_slice(signing_key.expose_secret()).map_err(|_| InvalidAnchor)?;
    mac.update(b"circula-rollback-anchor-v1\n");
    mac.update(&payload);
    mac.verify_slice(&tag).map_err(|_| InvalidAnchor)?;

    if manifest.backup_seq == anchor.backup_seq
        && (!ct_eq_slices(manifest.sha256.as_bytes(), anchor.backup_sha256.as_bytes())
            || manifest.schema_version != anchor.schema_version
            || candidate != anchored)
    {
        return Err(Equivocation);
    }
    if manifest.backup_seq < anchor.backup_seq || candidate < anchored {
        return Err(Rollback);
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::manifest::{parse_manifest_json, sign_manifest_v2};

    #[test]
    fn go_anchors_enforce_time_sequence_and_equivocation() {
        use RollbackError::*;
        let anchor = include_bytes!("../tests/rollback-anchor.json");
        let key = SecretBytes::new(b"rollback-parity-fixture");
        let candidate =
            parse_manifest_json(include_bytes!("../tests/rollback-manifest.json")).unwrap();
        assert_eq!(verify_anchored_manifest(&candidate, anchor, &key), Ok(()));
        let mut invalid = candidate.clone();
        invalid.backup_seq += 1;
        assert_eq!(
            verify_anchored_manifest(&invalid, anchor, &key),
            Err(InvalidManifest)
        );
        let mut forged: serde_json::Value = serde_json::from_slice(anchor).unwrap();
        forged["backup_seq"] = 1.into();
        let forged = serde_json::to_vec(&forged).unwrap();
        for bytes in [forged.as_slice(), b"{}", &anchor[..anchor.len() - 2]] {
            assert_eq!(
                verify_anchored_manifest(&candidate, bytes, &key),
                Err(InvalidAnchor)
            );
        }

        let check = |mut m: BackupManifest| {
            sign_manifest_v2(&mut m, &key).unwrap();
            verify_anchored_manifest(&m, anchor, &key)
        };
        let mut changed = candidate.clone();
        changed.backup_seq -= 1;
        assert_eq!(check(changed), Err(Rollback));
        changed = candidate.clone();
        changed.sha256 = "11".repeat(32);
        assert_eq!(check(changed), Err(Equivocation));
        changed = candidate.clone();
        changed.schema_version += 1;
        assert_eq!(check(changed.clone()), Err(Equivocation));
        changed.backup_seq += 1;
        assert_eq!(check(changed.clone()), Ok(()));
        changed.created_at = "2026-12-18T23:59:59.123456788Z".into();
        assert_eq!(check(changed), Err(Rollback));

        let mut same = candidate;
        same.created_at = "2026-12-19T00:59:59.123456789+01:00".into();
        assert_eq!(check(same.clone()), Ok(()));
        same.created_at = "2026-12-18T23:59:59.12345679Z".into();
        assert_eq!(check(same), Err(Equivocation));
    }

    #[test]
    fn rollback_error_derives_clone_and_copy() {
        fn assert_copy_clone<T: Copy + Clone>() {}
        assert_copy_clone::<RollbackError>();
        let err = RollbackError::Equivocation;
        let copied = err;
        let cloned = err;
        assert_eq!(copied, cloned);
    }
}
