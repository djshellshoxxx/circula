//! Constant-time HMAC-SHA256 generation and verification for Circula backup
//! manifests (OPS-017 / SEC-028 / CRYPTO-02).
//!
//! Wire formats match Go `cmd/circula/snapshot.go` (`Manifest`, `manifestMAC`,
//! `checkManifestAuth`, `readManifest`).

use crate::go_json::to_go_json_vec;
use crate::secret::{ct_decode_hex_slice, ct_eq_slices, SecretBytes};
use alloc::format;
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use core::fmt;
use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use sha2::Sha256;
use zeroize::Zeroizing;

type HmacSha256 = Hmac<Sha256>;

/// Supported backup manifest layout format (`manifestFormat` in Go).
pub const MANIFEST_FORMAT: i32 = 1;

/// Historical pre-versioning manifest HMAC version (`0`, omitted in JSON).
pub const MANIFEST_HMAC_VERSION_LEGACY: i32 = 0;

/// Current canonical-JSON manifest HMAC version (`manifestHMACVersion = 2`).
pub const MANIFEST_HMAC_VERSION_V2: i32 = 2;

/// Domain separation prefix for legacy v1 backup manifest MACs.
pub const MANIFEST_DOMAIN_V1: &[u8] = b"circula-backup-v1\n";

/// Domain separation prefix for v2 canonical JSON backup manifest MACs.
pub const MANIFEST_DOMAIN_V2: &[u8] = b"circula-backup-v2\n";

/// Allowed purpose label for synthetic development/testing plaintext backups (SEC-028).
pub const SYNTHETIC_PLAINTEXT_PURPOSE: &str = "synthetic-dev-test";

fn is_zero_i64(v: &i64) -> bool {
    *v == 0
}

fn is_zero_i32(v: &i32) -> bool {
    *v == 0
}

fn is_false(v: &bool) -> bool {
    !*v
}

/// Historical credit-limit evidence coverage recorded in [`LedgerSummary`].
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct HistoricalLimitCoverage {
    /// Coverage status (`"complete"`, `"partial"`, etc.).
    pub status: String,
    /// Number of debits backed by a posting credit check.
    pub checked_debits: i64,
    /// Number of system-account debits.
    pub system_debits: i64,
    /// Number of legacy pre-migration debits without witness rows.
    pub legacy_unverified_debits: i64,
    /// Number of debits that could not be verified.
    pub unverifiable_debits: i64,
}

/// Network-ledger and platform-audit summary recorded inside [`BackupManifest`].
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct LedgerSummary {
    /// Overall ledger verification status (`"ok"`, `"failed"`, or `"not-run"`).
    pub status: String,
    /// Total networks verified.
    pub networks: i64,
    /// Count of networks that failed verification.
    pub failing_networks: i64,
    /// Optional reason (for example `"older schema"`).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub reason: String,
    /// Platform audit verification status (absent in historical manifests).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub platform_audit: String,
    /// Optional historical credit-limit verification coverage.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub historical_limit_coverage: Option<HistoricalLimitCoverage>,
}

/// Backup manifest structure matching Go `cmd/circula/snapshot.go` `Manifest`.
///
/// Field declaration order matches Go's struct layout verbatim so canonical v2
/// JSON serialization produces byte-identical MAC preimages.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct BackupManifest {
    /// Manifest format version (must equal [`MANIFEST_FORMAT`]).
    pub format: i32,
    /// RFC3339 / RFC3339Nano timestamp at which the backup was taken.
    pub created_at: String,
    /// Operator or scheduler reason for the backup.
    pub reason: String,
    /// Application version string.
    pub app_version: String,
    /// Applied SQLite schema migration version.
    pub schema_version: i32,
    /// Backup filename (excluded from v2 MAC so renamed files still verify).
    pub file: String,
    /// On-disk size of the backup file in bytes.
    pub bytes: i64,
    /// Hex SHA-256 of the on-disk backup file.
    pub sha256: String,
    /// SQLite integrity check outcome.
    pub integrity_check: String,
    /// Ledger and platform audit verification summary.
    pub ledger_verification: LedgerSummary,
    /// Whether the backup file is an encrypted container (OPS-019).
    pub encrypted: bool,
    /// Encryption cipher identifier (omitted when empty).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cipher: String,
    /// Plaintext database size in bytes (omitted when 0).
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    pub plaintext_bytes: i64,
    /// Plaintext database hex SHA-256 (omitted when empty).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub plaintext_sha256: String,
    /// Manifest HMAC scheme version (`0` legacy v1, `2` canonical JSON v2).
    #[serde(default, skip_serializing_if = "is_zero_i32")]
    pub hmac_version: i32,
    /// Hex HMAC-SHA256 tag over the manifest.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub hmac_sha256: String,
    /// Marks a backup written without encryption under SEC-028 opt-in.
    #[serde(default, skip_serializing_if = "is_false")]
    pub plaintext: bool,
    /// Restricted purpose for plaintext backups (for example [`SYNTHETIC_PLAINTEXT_PURPOSE`]).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub purpose: String,
    /// Monotonic rollback sequence covered by v2 when nonzero (Go BackupSeq).
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    pub backup_seq: i64,
}

/// Authenticated HMAC version verified on a backup manifest.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ManifestHmacVersion {
    /// Legacy v1 line-delimited format (`hmac_version == 0`).
    LegacyV1,
    /// Current v2 domain-separated canonical JSON format (`hmac_version == 2`).
    V2,
}

/// Result of [`verify_manifest_auth`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ManifestAuthStatus {
    /// No authentication key was supplied (`None`); manifest was not MAC-checked.
    Unauthenticated,
    /// Manifest HMAC-SHA256 verified in constant time under the supplied key.
    Authenticated {
        /// Which HMAC scheme version authenticated the manifest.
        version: ManifestHmacVersion,
    },
}

/// Errors produced while parsing, signing, or authenticating a backup manifest.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ManifestError {
    /// Manifest JSON could not be deserialized or serialized.
    InvalidJson(String),
    /// Manifest `format` field is not [`MANIFEST_FORMAT`].
    UnsupportedFormat(i32),
    /// Manifest `hmac_version` is neither `0` (legacy v1) nor `2` (v2).
    UnsupportedHmacVersion(i32),
    /// Manifest `created_at` is not a valid RFC3339/RFC3339Nano timestamp.
    InvalidTimestamp,
    /// Caller supplied an empty authentication key.
    EmptyKey,
    /// A backup authentication key was configured, but `hmac_sha256` is empty.
    MissingSignature,
    /// Manifest HMAC-SHA256 tag is malformed or failed constant-time verification.
    InvalidSignature,
}

impl fmt::Display for ManifestError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidJson(msg) => write!(f, "invalid manifest JSON: {msg}"),
            Self::UnsupportedFormat(v) => write!(f, "unsupported manifest format {v}"),
            Self::UnsupportedHmacVersion(v) => write!(f, "unsupported manifest HMAC version {v}"),
            Self::InvalidTimestamp => f.write_str("invalid RFC3339 manifest created_at timestamp"),
            Self::EmptyKey => f.write_str("backup manifest HMAC key must not be empty"),
            Self::MissingSignature => f.write_str(
                "backup-key is configured but the manifest is not signed; refusing an unauthenticated backup",
            ),
            Self::InvalidSignature => f.write_str(
                "manifest signature does not verify under the configured backup-key (wrong key, or the backup was altered)",
            ),
        }
    }
}

impl core::error::Error for ManifestError {}

fn parse_hmac_version(version: i32) -> Result<ManifestHmacVersion, ManifestError> {
    match version {
        MANIFEST_HMAC_VERSION_LEGACY => Ok(ManifestHmacVersion::LegacyV1),
        MANIFEST_HMAC_VERSION_V2 => Ok(ManifestHmacVersion::V2),
        other => Err(ManifestError::UnsupportedHmacVersion(other)),
    }
}

fn is_leap_year(year: i64) -> bool {
    (year % 4 == 0 && year % 100 != 0) || (year % 400 == 0)
}

fn days_in_month(year: i64, month: u32) -> u32 {
    match month {
        1 | 3 | 5 | 7 | 8 | 10 | 12 => 31,
        4 | 6 | 9 | 11 => 30,
        2 if is_leap_year(year) => 29,
        2 => 28,
        _ => 0,
    }
}

fn days_from_civil(year: i64, month: u32, day: u32) -> i64 {
    let y = if month <= 2 { year - 1 } else { year };
    let era = y.div_euclid(400);
    let yoe = y.rem_euclid(400) as u64;
    let m = month as u64;
    let d = day as u64;
    let doy = (153 * (if m > 2 { m - 3 } else { m + 9 }) + 2) / 5 + d - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    era * 146_097 + (doe as i64) - 719_468
}

fn civil_from_days(z: i64) -> (i64, u32, u32) {
    let z = z + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z.rem_euclid(146_097) as u64;
    let yoe = (doe - doe / 1_460 + doe / 36_524 - doe / 146_096) / 365;
    let y = (yoe as i64) + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    let year = if m <= 2 { y + 1 } else { y };
    (year, m as u32, d as u32)
}

fn parse_ascii_u32(bytes: &[u8]) -> Result<u32, ManifestError> {
    if bytes.is_empty() {
        return Err(ManifestError::InvalidTimestamp);
    }
    let mut acc: u32 = 0;
    for &b in bytes {
        if !b.is_ascii_digit() {
            return Err(ManifestError::InvalidTimestamp);
        }
        acc = acc
            .checked_mul(10)
            .and_then(|v| v.checked_add(u32::from(b - b'0')))
            .ok_or(ManifestError::InvalidTimestamp)?;
    }
    Ok(acc)
}

/// Return exact UTC seconds and nanoseconds for rollback comparisons.
pub(crate) fn parse_utc_instant(input: &str) -> Result<(i64, u32), ManifestError> {
    let b = input.as_bytes();
    if b.len() < 20
        || b[4] != b'-'
        || b[7] != b'-'
        || b[10] != b'T'
        || b[13] != b':'
        || b[16] != b':'
    {
        return Err(ManifestError::InvalidTimestamp);
    }
    let year = i64::from(parse_ascii_u32(&b[0..4])?);
    let month = parse_ascii_u32(&b[5..7])?;
    let day = parse_ascii_u32(&b[8..10])?;
    let hour = parse_ascii_u32(&b[11..13])?;
    let minute = parse_ascii_u32(&b[14..16])?;
    let second = parse_ascii_u32(&b[17..19])?;

    if !(1..=12).contains(&month)
        || day == 0
        || day > days_in_month(year, month)
        || hour > 23
        || minute > 59
        || second > 59
    {
        return Err(ManifestError::InvalidTimestamp);
    }

    let mut pos = 19;
    let nanos: u32 = if pos < b.len() && b[pos] == b'.' {
        pos += 1;
        let start = pos;
        while pos < b.len() && b[pos].is_ascii_digit() {
            pos += 1;
        }
        let digit_count = pos - start;
        if digit_count == 0 || digit_count > 9 {
            return Err(ManifestError::InvalidTimestamp);
        }
        let raw = parse_ascii_u32(&b[start..pos])?;
        raw * 10u32.pow((9 - digit_count) as u32)
    } else {
        0
    };

    let tz = &b[pos..];
    let offset_secs: i64 = if tz == b"Z" {
        0
    } else if tz.len() == 6 && (tz[0] == b'+' || tz[0] == b'-') && tz[3] == b':' {
        let oh = parse_ascii_u32(&tz[1..3])?;
        let om = parse_ascii_u32(&tz[4..6])?;
        if oh > 23 || om > 59 {
            return Err(ManifestError::InvalidTimestamp);
        }
        let mag = i64::from(oh) * 3_600 + i64::from(om) * 60;
        if tz[0] == b'+' {
            mag
        } else {
            -mag
        }
    } else {
        return Err(ManifestError::InvalidTimestamp);
    };

    let local_days = days_from_civil(year, month, day);
    let local_secs_of_day = i64::from(hour) * 3_600 + i64::from(minute) * 60 + i64::from(second);
    let utc_total_secs = local_days * 86_400 + local_secs_of_day - offset_secs;

    Ok((utc_total_secs, nanos))
}

/// Parses an RFC3339 / RFC3339Nano timestamp and returns `(utc_rfc3339_nano, utc_rfc3339_sec)`
/// matching Go's `time.Time.UTC().MarshalJSON()` and `time.Time.UTC().Format(time.RFC3339)`.
fn canonicalize_rfc3339_utc(input: &str) -> Result<(String, String), ManifestError> {
    let (utc_total_secs, nanos) = parse_utc_instant(input)?;
    let utc_days = utc_total_secs.div_euclid(86_400);
    let utc_sec_of_day = utc_total_secs.rem_euclid(86_400) as u32;
    let (uy, um, ud) = civil_from_days(utc_days);
    if !(0..=9999).contains(&uy) {
        return Err(ManifestError::InvalidTimestamp);
    }
    let uh = utc_sec_of_day / 3_600;
    let umi = (utc_sec_of_day % 3_600) / 60;
    let us = utc_sec_of_day % 60;

    let sec_str = format!("{uy:04}-{um:02}-{ud:02}T{uh:02}:{umi:02}:{us:02}Z");
    let nano_str = if nanos == 0 {
        sec_str.clone()
    } else {
        let full_frac = format!("{nanos:09}");
        let trimmed = full_frac.trim_end_matches('0');
        format!("{uy:04}-{um:02}-{ud:02}T{uh:02}:{umi:02}:{us:02}.{trimmed}Z")
    };
    Ok((nano_str, sec_str))
}

fn compute_manifest_mac_raw(
    manifest: &BackupManifest,
    key: &SecretBytes,
) -> Result<(ManifestHmacVersion, Zeroizing<[u8; 32]>), ManifestError> {
    if key.is_empty() {
        return Err(ManifestError::EmptyKey);
    }
    let version = parse_hmac_version(manifest.hmac_version)?;
    let mut mac =
        HmacSha256::new_from_slice(key.expose_secret()).map_err(|_| ManifestError::EmptyKey)?;

    match version {
        ManifestHmacVersion::V2 => {
            let canonical = canonical_manifest_v2_payload(manifest)?;
            mac.update(MANIFEST_DOMAIN_V2);
            mac.update(&canonical);
        }
        ManifestHmacVersion::LegacyV1 => {
            let (_, created_sec) = canonicalize_rfc3339_utc(&manifest.created_at)?;
            mac.update(MANIFEST_DOMAIN_V1);
            let header = format!(
                "format={}\ncreated={}\nschema={}\nbytes={}\nsha256={}\n",
                manifest.format,
                created_sec,
                manifest.schema_version,
                manifest.bytes,
                manifest.sha256
            );
            mac.update(header.as_bytes());
            if manifest.encrypted {
                let enc = format!(
                    "encrypted=true\ncipher={}\nplain_bytes={}\nplain_sha256={}\n",
                    manifest.cipher, manifest.plaintext_bytes, manifest.plaintext_sha256
                );
                mac.update(enc.as_bytes());
            }
        }
    }

    let out = Zeroizing::new(<[u8; 32]>::from(mac.finalize().into_bytes()));
    Ok((version, out))
}

fn check_backup_seq(manifest: &BackupManifest) -> Result<(), ManifestError> {
    if manifest.backup_seq < 0 {
        return Err(ManifestError::InvalidJson(
            "negative backup_seq".to_string(),
        ));
    }
    Ok(())
}

/// Parses and validates a JSON backup manifest matching Go `readManifest`.
pub fn parse_manifest_json(json_bytes: &[u8]) -> Result<BackupManifest, ManifestError> {
    if json_bytes.iter().find(|b| !b.is_ascii_whitespace()) != Some(&b'{') {
        return Err(ManifestError::InvalidJson(
            "expected a JSON object".to_string(),
        ));
    }
    let manifest: BackupManifest = serde_json::from_slice(json_bytes)
        .map_err(|e| ManifestError::InvalidJson(e.to_string()))?;
    if manifest.format != MANIFEST_FORMAT {
        return Err(ManifestError::UnsupportedFormat(manifest.format));
    }
    parse_hmac_version(manifest.hmac_version)?;
    check_backup_seq(&manifest)?;
    canonicalize_rfc3339_utc(&manifest.created_at)?;
    Ok(manifest)
}

/// Serializes the canonical v2 JSON payload (without the domain prefix) matching
/// Go's `manifestMAC` v2 `json.Marshal(payload)` byte-for-byte.
pub fn canonical_manifest_v2_payload(manifest: &BackupManifest) -> Result<Vec<u8>, ManifestError> {
    check_backup_seq(manifest)?;
    let (created_nano_utc, _) = canonicalize_rfc3339_utc(&manifest.created_at)?;
    let mut payload = manifest.clone();
    payload.hmac_sha256.clear();
    payload.file.clear();
    payload.created_at = created_nano_utc;
    to_go_json_vec(&payload).map_err(|e| ManifestError::InvalidJson(e.to_string()))
}

/// Computes the lowercase hex HMAC-SHA256 for `manifest` under `manifest.hmac_version`.
pub fn compute_manifest_mac(
    manifest: &BackupManifest,
    key: &SecretBytes,
) -> Result<String, ManifestError> {
    let (_, raw_tag) = compute_manifest_mac_raw(manifest, key)?;
    Ok(hex::encode(raw_tag.as_slice()))
}

/// Signs `manifest` in place using v2 canonical JSON HMAC-SHA256 (`hmac_version = 2`).
///
/// Atomic on error: `manifest` is only mutated after validation and MAC
/// computation succeed.
pub fn sign_manifest_v2(
    manifest: &mut BackupManifest,
    key: &SecretBytes,
) -> Result<String, ManifestError> {
    if key.is_empty() {
        return Err(ManifestError::EmptyKey);
    }
    let mut candidate = manifest.clone();
    candidate.hmac_version = MANIFEST_HMAC_VERSION_V2;
    let mac_hex = compute_manifest_mac(&candidate, key)?;
    manifest.hmac_version = MANIFEST_HMAC_VERSION_V2;
    manifest.hmac_sha256 = mac_hex.clone();
    Ok(mac_hex)
}

/// Enforces backup manifest authentication matching Go `checkManifestAuth`.
///
/// - Always rejects unsupported `hmac_version` values (anything other than `0` or `2`).
/// - With `key = None`, returns [`ManifestAuthStatus::Unauthenticated`].
/// - With `key = Some(k)`, requires a non-empty key, a non-empty `hmac_sha256`,
///   and a constant-time HMAC-SHA256 match against raw MAC bytes.
pub fn verify_manifest_auth(
    manifest: &BackupManifest,
    key: Option<&SecretBytes>,
) -> Result<ManifestAuthStatus, ManifestError> {
    let version = parse_hmac_version(manifest.hmac_version)?;
    check_backup_seq(manifest)?;
    let Some(key) = key else {
        return Ok(ManifestAuthStatus::Unauthenticated);
    };
    if key.is_empty() {
        return Err(ManifestError::EmptyKey);
    }
    // Legacy MACs do not cover a rollback sequence.
    if version == ManifestHmacVersion::LegacyV1 && manifest.backup_seq != 0 {
        return Err(ManifestError::InvalidSignature);
    }
    if manifest.hmac_sha256.is_empty() {
        return Err(ManifestError::MissingSignature);
    }
    let mut want = [0u8; 32];
    if manifest.hmac_sha256.len() != 64
        || !ct_decode_hex_slice(manifest.hmac_sha256.as_bytes(), &mut want)
    {
        return Err(ManifestError::InvalidSignature);
    }
    let (_, expected) = compute_manifest_mac_raw(manifest, key)?;
    if !ct_eq_slices(&want, expected.as_slice()) {
        return Err(ManifestError::InvalidSignature);
    }
    Ok(ManifestAuthStatus::Authenticated { version })
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    fn test_key() -> SecretBytes {
        // Matches manifestVersionKey in cmd/circula/manifest_signature_version_test.go
        SecretBytes::new(b"manifest-version-regression-key-0123456789")
    }

    fn fixture() -> BackupManifest {
        // Matches manifestVersionFixture() in cmd/circula/manifest_signature_version_test.go
        BackupManifest {
            format: 1,
            created_at: "2026-01-02T03:04:05Z".to_string(),
            reason: "manual".to_string(),
            app_version: "v1.0".to_string(),
            schema_version: 16,
            file: "snapshot.db".to_string(),
            bytes: 123,
            sha256: "abcdef".to_string(),
            integrity_check: "ok".to_string(),
            ledger_verification: LedgerSummary {
                status: "not-run".to_string(),
                networks: 2,
                failing_networks: 0,
                reason: "older schema".to_string(),
                platform_audit: String::new(),
                historical_limit_coverage: None,
            },
            encrypted: false,
            cipher: String::new(),
            plaintext_bytes: 0,
            plaintext_sha256: String::new(),
            hmac_version: 0,
            hmac_sha256: String::new(),
            plaintext: false,
            purpose: String::new(),
            backup_seq: 0,
        }
    }

    #[test]
    fn legacy_v1_vectors_match_go_fixed_vectors() {
        let key = test_key();
        // Pinned verbatim from cmd/circula/manifest_signature_version_test.go
        let cases = [
            (
                false,
                "fdf59c2c7af1465dddbfeaf04db37335ba78ea7dec2a486673bc9f5c15829a5b",
            ),
            (
                true,
                "9d081a1bcc5c6d07b0a20d4e79362e281916e1247820fb7e4f18f737cf8864ba",
            ),
        ];

        for (encrypted, want_mac) in cases {
            let mut m = fixture();
            m.encrypted = encrypted;
            if encrypted {
                m.cipher = "AES-256-GCM".to_string();
                m.plaintext_bytes = 100;
                m.plaintext_sha256 = "012345".to_string();
            }
            let got = compute_manifest_mac(&m, &key).expect("v1 MAC");
            assert_eq!(got, want_mac, "encrypted={encrypted}");

            m.hmac_sha256 = want_mac.to_string();
            assert_eq!(
                verify_manifest_auth(&m, Some(&key)),
                Ok(ManifestAuthStatus::Authenticated {
                    version: ManifestHmacVersion::LegacyV1
                })
            );

            // Promoting a legacy v1 signature to v2 MUST fail
            m.hmac_version = MANIFEST_HMAC_VERSION_V2;
            assert_eq!(
                verify_manifest_auth(&m, Some(&key)),
                Err(ManifestError::InvalidSignature)
            );
        }
    }

    #[test]
    fn canonical_v2_payload_matches_go_historical_vectors() {
        // Exact canonical JSON from cmd/circula/platform_audit_test.go
        let expected_legacy_v2 = r#"{"format":1,"created_at":"2026-01-02T03:04:05Z","reason":"manual","app_version":"v1.0","schema_version":16,"file":"","bytes":123,"sha256":"abcdef","integrity_check":"ok","ledger_verification":{"status":"not-run","networks":2,"failing_networks":0,"reason":"older schema"},"encrypted":false,"hmac_version":2}"#;

        let mut m = fixture();
        m.hmac_version = MANIFEST_HMAC_VERSION_V2;
        let payload = canonical_manifest_v2_payload(&m).expect("v2 canonical JSON");
        assert_eq!(core::str::from_utf8(&payload).unwrap(), expected_legacy_v2);

        // Exact canonical JSON from cmd/circula/historical_coverage_test.go (encrypted)
        let expected_enc_v2 = r#"{"format":1,"created_at":"2026-01-02T03:04:05Z","reason":"manual","app_version":"v1.0","schema_version":23,"file":"","bytes":123,"sha256":"abcdef","integrity_check":"ok","ledger_verification":{"status":"ok","networks":2,"failing_networks":0,"platform_audit":"ok"},"encrypted":true,"cipher":"AES-256-GCM","plaintext_bytes":100,"plaintext_sha256":"012345","hmac_version":2}"#;

        let mut parsed = parse_manifest_json(expected_enc_v2.as_bytes()).expect("parse v2");
        let payload2 = canonical_manifest_v2_payload(&parsed).expect("enc canonical JSON");
        assert_eq!(core::str::from_utf8(&payload2).unwrap(), expected_enc_v2);

        let key = test_key();
        sign_manifest_v2(&mut parsed, &key).expect("sign");
        assert_eq!(
            verify_manifest_auth(&parsed, Some(&key)),
            Ok(ManifestAuthStatus::Authenticated {
                version: ManifestHmacVersion::V2
            })
        );
    }

    #[test]
    fn v2_signature_covers_all_fields_and_survives_file_rename() {
        let key = test_key();
        for encrypted in [false, true] {
            let mut m = fixture();
            m.encrypted = encrypted;
            if encrypted {
                m.cipher = "AES-256-GCM".to_string();
                m.plaintext_bytes = 100;
                m.plaintext_sha256 = "012345".to_string();
            } else {
                m.plaintext = true;
                m.purpose = SYNTHETIC_PLAINTEXT_PURPOSE.to_string();
            }
            m.ledger_verification.platform_audit = "ok".to_string();
            m.ledger_verification.historical_limit_coverage = Some(HistoricalLimitCoverage {
                status: "partial".to_string(),
                checked_debits: 1,
                system_debits: 2,
                legacy_unverified_debits: 3,
                unverifiable_debits: 4,
            });
            sign_manifest_v2(&mut m, &key).expect("sign v2");
            assert_eq!(
                verify_manifest_auth(&m, Some(&key)),
                Ok(ManifestAuthStatus::Authenticated {
                    version: ManifestHmacVersion::V2
                })
            );

            // Renaming the backup file MUST still verify
            let mut renamed = m.clone();
            renamed.file = "renamed-backup.db".to_string();
            assert_eq!(
                verify_manifest_auth(&renamed, Some(&key)),
                Ok(ManifestAuthStatus::Authenticated {
                    version: ManifestHmacVersion::V2
                })
            );

            // Mutating every single attested field MUST fail verification
            type ManifestMutation = (&'static str, fn(&mut BackupManifest));
            let mutations: [ManifestMutation; 23] = [
                ("format", |m| m.format += 1),
                ("fractional time", |m| {
                    m.created_at = "2026-01-02T03:04:05.000000001Z".to_string()
                }),
                ("reason", |m| m.reason.push_str("\nforged")),
                ("app_version", |m| m.app_version = "v2.0".to_string()),
                ("schema_version", |m| m.schema_version += 1),
                ("bytes", |m| m.bytes += 1),
                ("sha256", |m| m.sha256 = "000000".to_string()),
                ("integrity_check", |m| {
                    m.integrity_check = "failed".to_string()
                }),
                ("ledger status", |m| {
                    m.ledger_verification.status = "ok".to_string()
                }),
                ("ledger networks", |m| m.ledger_verification.networks += 1),
                ("ledger failing", |m| {
                    m.ledger_verification.failing_networks += 1
                }),
                ("ledger reason", |m| {
                    m.ledger_verification.reason = "altered".to_string()
                }),
                ("platform_audit", |m| {
                    m.ledger_verification.platform_audit = "failed".to_string()
                }),
                ("coverage status", |m| {
                    m.ledger_verification
                        .historical_limit_coverage
                        .as_mut()
                        .unwrap()
                        .status = "complete".to_string()
                }),
                ("coverage checked", |m| {
                    m.ledger_verification
                        .historical_limit_coverage
                        .as_mut()
                        .unwrap()
                        .checked_debits += 1
                }),
                ("coverage omitted", |m| {
                    m.ledger_verification.historical_limit_coverage = None
                }),
                ("encrypted", |m| m.encrypted = !m.encrypted),
                ("cipher", |m| m.cipher = "other".to_string()),
                ("plaintext_bytes", |m| m.plaintext_bytes += 1),
                ("plaintext_sha256", |m| {
                    m.plaintext_sha256 = "changed".to_string()
                }),
                ("plaintext flag", |m| m.plaintext = !m.plaintext),
                ("purpose", |m| m.purpose = "other-purpose".to_string()),
                ("mac byte flip", |m| {
                    let first = if m.hmac_sha256.starts_with('0') {
                        "1"
                    } else {
                        "0"
                    };
                    m.hmac_sha256.replace_range(0..1, first);
                }),
            ];

            for (name, mutate) in mutations {
                let mut tampered = m.clone();
                mutate(&mut tampered);
                assert_eq!(
                    verify_manifest_auth(&tampered, Some(&key)),
                    Err(ManifestError::InvalidSignature),
                    "encrypted={encrypted}: tampering {name} must fail"
                );
            }
        }
    }

    #[test]
    fn v2_downgrade_unknown_version_stripped_hmac_and_wrong_key_are_refused() {
        let key = test_key();
        let mut m = fixture();
        sign_manifest_v2(&mut m, &key).expect("sign");

        // Downgrading hmac_version to 0 (legacy v1) MUST fail because domain prefixes differ
        let mut downgraded = m.clone();
        downgraded.hmac_version = MANIFEST_HMAC_VERSION_LEGACY;
        assert_eq!(
            verify_manifest_auth(&downgraded, Some(&key)),
            Err(ManifestError::InvalidSignature)
        );

        // Unknown versions (-1, 1, 3) MUST be refused both with and without key, and on parse
        for bad_ver in [-1, 1, 3] {
            let mut bad = m.clone();
            bad.hmac_version = bad_ver;
            assert_eq!(
                verify_manifest_auth(&bad, Some(&key)),
                Err(ManifestError::UnsupportedHmacVersion(bad_ver))
            );
            assert_eq!(
                verify_manifest_auth(&bad, None),
                Err(ManifestError::UnsupportedHmacVersion(bad_ver))
            );
            let raw = serde_json::to_vec(&bad).unwrap();
            assert_eq!(
                parse_manifest_json(&raw),
                Err(ManifestError::UnsupportedHmacVersion(bad_ver))
            );
        }

        // Stripped HMAC when key is present MUST fail
        let mut stripped = m.clone();
        stripped.hmac_sha256.clear();
        assert_eq!(
            verify_manifest_auth(&stripped, Some(&key)),
            Err(ManifestError::MissingSignature)
        );

        // Without key (None), returns Unauthenticated
        assert_eq!(
            verify_manifest_auth(&stripped, None),
            Ok(ManifestAuthStatus::Unauthenticated)
        );

        // Empty key wrapped in Some() is refused
        assert_eq!(
            verify_manifest_auth(&m, Some(&SecretBytes::new([]))),
            Err(ManifestError::EmptyKey)
        );

        // Wrong key is refused
        let wrong_key = SecretBytes::new(b"wrong-backup-key-0123456789");
        assert_eq!(
            verify_manifest_auth(&m, Some(&wrong_key)),
            Err(ManifestError::InvalidSignature)
        );

        // Non-hex signature is refused
        let mut bad_hex = m.clone();
        bad_hex.hmac_sha256 = "zzzz".to_string();
        assert_eq!(
            verify_manifest_auth(&bad_hex, Some(&key)),
            Err(ManifestError::InvalidSignature)
        );
    }

    #[test]
    fn canonical_timestamp_normalization_and_go_html_escaping() {
        // Non-UTC offset + trailing fractional zeros normalize to Go UTC RFC3339Nano
        let mut m = fixture();
        m.hmac_version = MANIFEST_HMAC_VERSION_V2;
        m.created_at = "2026-01-02T05:04:05.123000+02:00".to_string();
        m.reason = "pre <v2 & post>\u{2028}line\u{2029}para".to_string();

        let payload = canonical_manifest_v2_payload(&m).expect("canonical v2");
        let json_str = core::str::from_utf8(&payload).unwrap();
        assert!(
            json_str.contains(r#""created_at":"2026-01-02T03:04:05.123Z""#),
            "got: {json_str}"
        );
        assert!(
            json_str.contains(r#""reason":"pre \u003cv2 \u0026 post\u003e\u2028line\u2029para""#),
            "got: {json_str}"
        );

        // Legacy v1 drops fractional seconds and normalizes offset to UTC
        let mut legacy = fixture();
        legacy.created_at = "2026-01-02T05:04:05.987654321+02:00".to_string();
        assert_eq!(
            compute_manifest_mac(&legacy, &test_key()).expect("v1 MAC"),
            "fdf59c2c7af1465dddbfeaf04db37335ba78ea7dec2a486673bc9f5c15829a5b"
        );

        // Invalid timestamps are rejected
        for bad_ts in [
            "",
            "2026-02-29T00:00:00Z", // 2026 is not a leap year
            "2026-13-01T00:00:00Z",
            "2026-01-01T24:00:00Z",
            "2026-01-01T00:00:00.Z",
            "2026-01-01T00:00:00.1234567890Z", // 10 fractional digits
            "not-a-timestamp",
        ] {
            let mut bad = fixture();
            bad.hmac_version = MANIFEST_HMAC_VERSION_V2;
            bad.created_at = bad_ts.to_string();
            assert_eq!(
                canonical_manifest_v2_payload(&bad),
                Err(ManifestError::InvalidTimestamp),
                "expected InvalidTimestamp for {bad_ts:?}"
            );
        }
    }

    #[test]
    fn parse_manifest_json_rejects_unsupported_format() {
        let mut m = fixture();
        m.format = 99;
        let raw = serde_json::to_vec(&m).unwrap();
        assert_eq!(
            parse_manifest_json(&raw),
            Err(ManifestError::UnsupportedFormat(99))
        );
    }

    #[test]
    fn parse_manifest_json_rejects_invalid_created_at_without_key() {
        for bad_ts in ["", "not-a-timestamp", "2026-02-29T00:00:00Z"] {
            let mut m = fixture();
            m.hmac_version = MANIFEST_HMAC_VERSION_LEGACY;
            m.hmac_sha256.clear();
            m.created_at = bad_ts.to_string();
            let raw = serde_json::to_vec(&m).unwrap();
            assert_eq!(
                parse_manifest_json(&raw),
                Err(ManifestError::InvalidTimestamp),
                "parse_manifest_json must reject invalid created_at {bad_ts:?} even without a key"
            );
        }
    }

    #[test]
    fn leap_year_year_bounds_sec028_fields_and_uppercase_hex_verification() {
        // Leap day crossing midnight into March 1 UTC
        let mut leap = fixture();
        leap.hmac_version = MANIFEST_HMAC_VERSION_V2;
        leap.created_at = "2024-02-29T23:30:00.000000000-02:00".to_string();
        let leap_json = canonical_manifest_v2_payload(&leap).expect("leap day");
        assert!(
            core::str::from_utf8(&leap_json)
                .unwrap()
                .contains(r#""created_at":"2024-03-01T01:30:00Z""#),
            "all-zero fractional nanos must be stripped and leap day converted to UTC"
        );

        // Year out-of-range after UTC offset adjustment must fail like Go time.MarshalJSON
        for oob in [
            "0000-01-01T01:00:00+02:00",
            "9999-12-31T23:00:00-02:00",
            "1900-02-29T00:00:00Z",
        ] {
            let mut m = fixture();
            m.hmac_version = MANIFEST_HMAC_VERSION_V2;
            m.created_at = oob.to_string();
            assert_eq!(
                canonical_manifest_v2_payload(&m),
                Err(ManifestError::InvalidTimestamp),
                "expected InvalidTimestamp for {oob}"
            );
        }

        // SEC-028 plaintext fields appear iff set, and uppercase hex MAC still verifies
        let key = test_key();
        let mut synth = fixture();
        synth.plaintext = true;
        synth.purpose = SYNTHETIC_PLAINTEXT_PURPOSE.to_string();
        let mac = sign_manifest_v2(&mut synth, &key).expect("sign synthetic");
        let canon = canonical_manifest_v2_payload(&synth).unwrap();
        let canon_str = core::str::from_utf8(&canon).unwrap();
        assert!(canon_str.contains(r#""plaintext":true,"purpose":"synthetic-dev-test""#));

        synth.hmac_sha256 = mac.to_ascii_uppercase();
        assert_eq!(
            verify_manifest_auth(&synth, Some(&key)),
            Ok(ManifestAuthStatus::Authenticated {
                version: ManifestHmacVersion::V2
            })
        );
    }

    #[test]
    fn canonical_manifest_v2_escapes_bs_and_ff_like_go() {
        let mut m = fixture();
        m.hmac_version = MANIFEST_HMAC_VERSION_V2;
        m.reason = "r\x08s\x0ct\\bu\\f".to_string();
        let canon = canonical_manifest_v2_payload(&m).expect("canonical");
        let canon_str = core::str::from_utf8(&canon).expect("utf8");
        assert!(
            canon_str.contains(r#""reason":"r\u0008s\u000ct\\bu\\f""#),
            "got: {canon_str}"
        );

        m.reason = "x\x08y\x0cz".to_string();
        let ctrl = canonical_manifest_v2_payload(&m).expect("canonical ctrl");
        let ctrl_str = core::str::from_utf8(&ctrl).expect("utf8");
        assert!(
            ctrl_str.contains(r#""reason":"x\u0008y\u000cz""#),
            "got: {ctrl_str}"
        );
        assert!(!ctrl_str.contains(r#"\b"#));
        assert!(!ctrl_str.contains(r#"\f"#));
    }

    #[test]
    fn sign_manifest_v2_is_atomic_on_error() {
        let key = test_key();

        // Empty key leaves manifest untouched.
        let mut m_empty_key = fixture();
        m_empty_key.hmac_version = MANIFEST_HMAC_VERSION_LEGACY;
        m_empty_key.hmac_sha256 = "existing-mac".to_string();
        let before = m_empty_key.clone();
        assert_eq!(
            sign_manifest_v2(&mut m_empty_key, &SecretBytes::new([])),
            Err(ManifestError::EmptyKey)
        );
        assert_eq!(m_empty_key, before);

        // Invalid created_at must NOT mutate hmac_version or hmac_sha256.
        let mut m_bad_ts = fixture();
        m_bad_ts.hmac_version = MANIFEST_HMAC_VERSION_LEGACY;
        m_bad_ts.hmac_sha256 = "existing-mac".to_string();
        m_bad_ts.created_at = "not-a-timestamp".to_string();
        let before_ts = m_bad_ts.clone();
        assert_eq!(
            sign_manifest_v2(&mut m_bad_ts, &key),
            Err(ManifestError::InvalidTimestamp)
        );
        assert_eq!(m_bad_ts, before_ts);

        // Negative backup_seq must NOT mutate hmac_version or hmac_sha256.
        let mut m_neg_seq = fixture();
        m_neg_seq.hmac_version = MANIFEST_HMAC_VERSION_LEGACY;
        m_neg_seq.hmac_sha256 = "existing-mac".to_string();
        m_neg_seq.backup_seq = -1;
        let before_seq = m_neg_seq.clone();
        assert!(matches!(
            sign_manifest_v2(&mut m_neg_seq, &key),
            Err(ManifestError::InvalidJson(_))
        ));
        assert_eq!(m_neg_seq, before_seq);
    }

    #[test]
    fn verify_manifest_auth_rejects_short_long_and_malformed_hex() {
        let key = test_key();
        let mut v2 = fixture();
        let mac = sign_manifest_v2(&mut v2, &key).expect("sign v2");

        for bad in [
            mac[..62].to_string(),
            format!("{mac}00"),
            mac[..63].to_string(),
            "g".repeat(64),
        ] {
            let mut m = v2.clone();
            m.hmac_sha256 = bad;
            assert_eq!(
                verify_manifest_auth(&m, Some(&key)),
                Err(ManifestError::InvalidSignature)
            );
        }
    }
}
