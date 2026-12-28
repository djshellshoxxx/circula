//! Minimal zero-dependency CLI argument parser and secret-file loader for
//! `circula-verify`.

use std::collections::BTreeMap;
use std::env;
use std::fs::{self, File};
use std::io::Read;
use std::path::{Path, PathBuf};

use circula_crypto::secret::SecretBytes;

const MAX_KEY_FILE_BYTES: u64 = 64 * 1024;
const MAX_JSON_FILE_BYTES: u64 = 16 * 1024 * 1024;
const MAX_BACKUP_FILE_BYTES: u64 = 512 * 1024 * 1024;
const MAX_EXPORT_BYTES: u64 = 256 * 1024 * 1024;
const MAX_EXPORT_FILES: usize = 64;

use crate::report::VerifyReport;
use crate::{
    verify_anchor_bytes, verify_anchored_backup_reader, verify_audit_chain_bytes,
    verify_backup_reader, verify_checkpoint_bytes, verify_export_files, verify_manifest_bytes,
    verify_signed_backup_reader,
};

/// Source of optional or required secret key material.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum KeySource {
    /// Read secret material from a file path (trailing `\r`/`\n` trimmed).
    File(PathBuf),
    /// Read secret material from an environment variable (trailing `\r`/`\n` trimmed).
    Env(String),
}

/// Parsed CLI command.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Command {
    /// Print CLI usage text and exit 0.
    Help,
    /// Verify a backup manifest JSON file.
    VerifyManifest {
        /// Path to the manifest JSON file.
        file: PathBuf,
        /// Optional HMAC key source.
        key: Option<KeySource>,
        /// Optional expected lowercase/uppercase hex SHA-256 of the backup file.
        expect_sha256: Option<String>,
    },
    /// Verify an encrypted `CIRCBK1` backup container.
    VerifyBackup {
        /// Path to the encrypted backup file.
        file: PathBuf,
        /// Required backup encryption secret source.
        key: KeySource,
    },
    /// Verify an encrypted container and its signed manifest together.
    VerifySignedBackup {
        /// Path to the encrypted container.
        file: PathBuf,
        /// Encryption secret source.
        key: KeySource,
        /// Path to the signed manifest.
        manifest: PathBuf,
        /// Separate manifest authentication key.
        manifest_key: KeySource,
        /// Optional independently retained signed rollback anchor.
        rollback_anchor: Option<PathBuf>,
    },
    /// Verify an audit-anchor JSON file.
    VerifyAnchor {
        /// Path to the audit-anchor JSON file.
        file: PathBuf,
        /// Optional HMAC key source.
        key: Option<KeySource>,
    },
    /// Verify a single-signer or M-of-N quorum checkpoint JSON file.
    VerifyCheckpoint {
        /// Path to the candidate checkpoint JSON file.
        file: PathBuf,
        /// Trusted Ed25519 public keys as 64-char hex strings.
        pubkeys: Vec<String>,
        /// Required quorum threshold M.
        threshold: usize,
        /// Optional path to a previous checkpoint JSON file for rollback/equivocation checks.
        prev: Option<PathBuf>,
    },
    /// Verify an unpacked export package directory.
    VerifyExport {
        /// Directory holding `manifest.json` and the files it lists.
        dir: PathBuf,
    },
    /// Verify an ordered audit event chain JSON array.
    VerifyAuditChain {
        /// Path to the audit events JSON file.
        file: PathBuf,
        /// Optional expected `audit_heads` sequence number.
        head_seq: Option<i64>,
        /// Optional expected `audit_heads` hash.
        head_hash: Option<String>,
    },
}

/// Help text displayed for `--help` / `-h`.
pub const USAGE: &str = "\
Usage:
  circula-verify verify-manifest --file <path> [--key-file <path> | --key-env <VAR>] [--expect-sha256 <hex>]
  circula-verify verify-backup --file <path> (--key-file <path> | --key-env <VAR>) [--manifest <path> --manifest-key-file <path> [--rollback-anchor <path>]]
  circula-verify verify-anchor --file <path> [--key-file <path> | --key-env <VAR>]
  circula-verify verify-checkpoint --file <path> --pubkey <hex> [--pubkey <hex> ...] [--threshold <N>] [--prev <path>]
  circula-verify verify-audit-chain --file <path> [--head-seq <N>] [--head-hash <hex>]
  circula-verify verify-export --dir <unpacked export directory>
  circula-verify --help | -h

Exit codes:
  0  verification succeeded
  1  verification failed
  2  CLI usage or I/O error
";

/// Parses command-line arguments (excluding `argv[0]`).
pub fn parse_args<I, S>(args: I) -> Result<Command, String>
where
    I: IntoIterator<Item = S>,
    S: Into<String>,
{
    let raw: Vec<String> = args.into_iter().map(Into::into).collect();
    if raw.is_empty() {
        return Err("missing subcommand; run with --help for usage".to_string());
    }

    let first = raw[0].as_str();
    if first == "--help" || first == "-h" || first == "help" {
        return Ok(Command::Help);
    }

    let rest = &raw[1..];
    match first {
        "verify-manifest" => parse_verify_manifest(rest),
        "verify-backup" => parse_verify_backup(rest),
        "verify-anchor" => parse_verify_anchor(rest),
        "verify-checkpoint" => parse_verify_checkpoint(rest),
        "verify-audit-chain" => parse_verify_audit_chain(rest),
        "verify-export" => parse_verify_export(rest),
        other => Err(format!(
            "unknown subcommand '{other}'; run with --help for usage"
        )),
    }
}

fn next_value(args: &[String], idx: &mut usize, flag: &str) -> Result<String, String> {
    *idx += 1;
    args.get(*idx)
        .cloned()
        .ok_or_else(|| format!("missing value for {flag}"))
}

fn set_key_source(slot: &mut Option<KeySource>, source: KeySource) -> Result<(), String> {
    if slot.is_some() {
        return Err("specify only one of --key-file or --key-env".to_string());
    }
    *slot = Some(source);
    Ok(())
}

fn set_once<T>(slot: &mut Option<T>, value: T, flag: &str) -> Result<(), String> {
    if slot.is_some() {
        return Err(format!("duplicate flag {flag}"));
    }
    *slot = Some(value);
    Ok(())
}

fn parse_verify_manifest(args: &[String]) -> Result<Command, String> {
    let mut file: Option<PathBuf> = None;
    let mut key: Option<KeySource> = None;
    let mut expect_sha256: Option<String> = None;
    let mut i = 0;

    while i < args.len() {
        match args[i].as_str() {
            "--help" | "-h" => return Ok(Command::Help),
            "--file" => {
                let v = next_value(args, &mut i, "--file")?;
                set_once(&mut file, PathBuf::from(v), "--file")?;
            }
            "--key-file" => {
                let v = next_value(args, &mut i, "--key-file")?;
                set_key_source(&mut key, KeySource::File(PathBuf::from(v)))?;
            }
            "--key-env" => {
                let v = next_value(args, &mut i, "--key-env")?;
                set_key_source(&mut key, KeySource::Env(v))?;
            }
            "--expect-sha256" => {
                let v = next_value(args, &mut i, "--expect-sha256")?;
                set_once(&mut expect_sha256, v, "--expect-sha256")?;
            }
            other => return Err(format!("unknown flag '{other}' for verify-manifest")),
        }
        i += 1;
    }

    let file = file.ok_or_else(|| "verify-manifest requires --file <path>".to_string())?;
    Ok(Command::VerifyManifest {
        file,
        key,
        expect_sha256,
    })
}

fn parse_verify_backup(args: &[String]) -> Result<Command, String> {
    let mut manifest = None;
    let mut manifest_key = None;
    let mut rollback_anchor = None;
    let mut file: Option<PathBuf> = None;
    let mut key: Option<KeySource> = None;
    let mut i = 0;

    while i < args.len() {
        match args[i].as_str() {
            "--help" | "-h" => return Ok(Command::Help),
            "--file" => {
                let v = next_value(args, &mut i, "--file")?;
                set_once(&mut file, PathBuf::from(v), "--file")?;
            }
            "--key-file" => {
                let v = next_value(args, &mut i, "--key-file")?;
                set_key_source(&mut key, KeySource::File(PathBuf::from(v)))?;
            }
            "--key-env" => {
                let v = next_value(args, &mut i, "--key-env")?;
                set_key_source(&mut key, KeySource::Env(v))?;
            }
            "--manifest" => {
                let v = next_value(args, &mut i, "--manifest")?;
                set_once(&mut manifest, PathBuf::from(v), "--manifest")?;
            }
            "--rollback-anchor" => {
                let v = next_value(args, &mut i, "--rollback-anchor")?;
                set_once(&mut rollback_anchor, PathBuf::from(v), "--rollback-anchor")?;
            }
            "--manifest-key-file" => {
                let v = next_value(args, &mut i, "--manifest-key-file")?;
                set_once(
                    &mut manifest_key,
                    KeySource::File(PathBuf::from(v)),
                    "--manifest-key-file",
                )?;
            }
            other => return Err(format!("unknown flag '{other}' for verify-backup")),
        }
        i += 1;
    }

    let file = file.ok_or_else(|| "verify-backup requires --file <path>".to_string())?;
    let key = key
        .ok_or_else(|| "verify-backup requires --key-file <path> or --key-env <VAR>".to_string())?;
    match (manifest, manifest_key) {
        (None, None) if rollback_anchor.is_none() => Ok(Command::VerifyBackup { file, key }),
        (Some(manifest), Some(manifest_key)) => Ok(Command::VerifySignedBackup {
            file,
            key,
            manifest,
            manifest_key,
            rollback_anchor,
        }),
        _ => Err("verify-backup requires --manifest and --manifest-key-file together".into()),
    }
}

fn parse_verify_anchor(args: &[String]) -> Result<Command, String> {
    let mut file: Option<PathBuf> = None;
    let mut key: Option<KeySource> = None;
    let mut i = 0;

    while i < args.len() {
        match args[i].as_str() {
            "--help" | "-h" => return Ok(Command::Help),
            "--file" => {
                let v = next_value(args, &mut i, "--file")?;
                set_once(&mut file, PathBuf::from(v), "--file")?;
            }
            "--key-file" => {
                let v = next_value(args, &mut i, "--key-file")?;
                set_key_source(&mut key, KeySource::File(PathBuf::from(v)))?;
            }
            "--key-env" => {
                let v = next_value(args, &mut i, "--key-env")?;
                set_key_source(&mut key, KeySource::Env(v))?;
            }
            other => return Err(format!("unknown flag '{other}' for verify-anchor")),
        }
        i += 1;
    }

    let file = file.ok_or_else(|| "verify-anchor requires --file <path>".to_string())?;
    Ok(Command::VerifyAnchor { file, key })
}

fn parse_verify_checkpoint(args: &[String]) -> Result<Command, String> {
    let mut file: Option<PathBuf> = None;
    let mut pubkeys: Vec<String> = Vec::new();
    let mut threshold: Option<usize> = None;
    let mut prev: Option<PathBuf> = None;
    let mut i = 0;

    while i < args.len() {
        match args[i].as_str() {
            "--help" | "-h" => return Ok(Command::Help),
            "--file" => {
                let v = next_value(args, &mut i, "--file")?;
                set_once(&mut file, PathBuf::from(v), "--file")?;
            }
            "--pubkey" => {
                let v = next_value(args, &mut i, "--pubkey")?;
                pubkeys.push(v);
            }
            "--threshold" => {
                let v = next_value(args, &mut i, "--threshold")?;
                let parsed = v.parse::<usize>().map_err(|_| {
                    format!("invalid --threshold value '{v}': expected positive integer")
                })?;
                set_once(&mut threshold, parsed, "--threshold")?;
            }
            "--prev" => {
                let v = next_value(args, &mut i, "--prev")?;
                set_once(&mut prev, PathBuf::from(v), "--prev")?;
            }
            other => return Err(format!("unknown flag '{other}' for verify-checkpoint")),
        }
        i += 1;
    }

    let file = file.ok_or_else(|| "verify-checkpoint requires --file <path>".to_string())?;
    if pubkeys.is_empty() {
        return Err("verify-checkpoint requires at least one --pubkey <hex>".to_string());
    }
    let threshold = threshold.unwrap_or(1);
    if threshold == 0 {
        return Err("--threshold must be at least 1".to_string());
    }
    Ok(Command::VerifyCheckpoint {
        file,
        pubkeys,
        threshold,
        prev,
    })
}

fn parse_verify_audit_chain(args: &[String]) -> Result<Command, String> {
    let mut file: Option<PathBuf> = None;
    let mut head_seq: Option<i64> = None;
    let mut head_hash: Option<String> = None;
    let mut i = 0;

    while i < args.len() {
        match args[i].as_str() {
            "--help" | "-h" => return Ok(Command::Help),
            "--file" => {
                let v = next_value(args, &mut i, "--file")?;
                set_once(&mut file, PathBuf::from(v), "--file")?;
            }
            "--head-seq" => {
                let v = next_value(args, &mut i, "--head-seq")?;
                let parsed = v
                    .parse::<i64>()
                    .map_err(|_| format!("invalid --head-seq value '{v}': expected integer"))?;
                set_once(&mut head_seq, parsed, "--head-seq")?;
            }
            "--head-hash" => {
                let v = next_value(args, &mut i, "--head-hash")?;
                set_once(&mut head_hash, v, "--head-hash")?;
            }
            other => return Err(format!("unknown flag '{other}' for verify-audit-chain")),
        }
        i += 1;
    }

    let file = file.ok_or_else(|| "verify-audit-chain requires --file <path>".to_string())?;
    if head_seq.is_some() != head_hash.is_some() {
        return Err("verify-audit-chain requires --head-seq and --head-hash together".to_string());
    }
    Ok(Command::VerifyAuditChain {
        file,
        head_seq,
        head_hash,
    })
}

fn parse_verify_export(args: &[String]) -> Result<Command, String> {
    let mut dir: Option<PathBuf> = None;
    let mut i = 0;

    while i < args.len() {
        match args[i].as_str() {
            "--help" | "-h" => return Ok(Command::Help),
            "--dir" => {
                let v = next_value(args, &mut i, "--dir")?;
                set_once(&mut dir, PathBuf::from(v), "--dir")?;
            }
            other => return Err(format!("unknown flag '{other}' for verify-export")),
        }
        i += 1;
    }

    let dir = dir.ok_or_else(|| "verify-export requires --dir <path>".to_string())?;
    Ok(Command::VerifyExport { dir })
}

/// Reads every member of an export directory within the file and byte budgets.
/// Symlinks and non-regular members are refused.
fn read_export_dir(dir: &Path) -> Result<BTreeMap<String, Vec<u8>>, String> {
    let fail = |e: std::io::Error| format!("failed to read export '{}': {e}", dir.display());
    let mut files = BTreeMap::new();
    let mut remaining = MAX_EXPORT_BYTES;
    for entry in fs::read_dir(dir).map_err(fail)? {
        let entry = entry.map_err(fail)?;
        if files.len() == MAX_EXPORT_FILES {
            return Err(format!("export holds more than {MAX_EXPORT_FILES} files"));
        }
        let name = entry
            .file_name()
            .into_string()
            .map_err(|_| "export file name is not UTF-8".to_string())?;
        let data = read_bounded_regular_file(&entry.path(), remaining, "export file", false)?;
        remaining -= data.len() as u64;
        files.insert(name, data);
    }
    Ok(files)
}

fn trim_trailing_newlines(mut bytes: Vec<u8>) -> Vec<u8> {
    while let Some(&last) = bytes.last() {
        if last == b'\n' || last == b'\r' {
            bytes.pop();
        } else {
            break;
        }
    }
    bytes
}

fn open_bounded_regular_file(
    path: &Path,
    max_bytes: u64,
    label: &str,
    is_secret: bool,
) -> Result<(File, u64), String> {
    let link_meta = fs::symlink_metadata(path)
        .map_err(|e| format!("failed to stat {label} '{}': {e}", path.display()))?;
    if link_meta.file_type().is_symlink() {
        return Err(format!(
            "refusing to read {label} '{}': symlinks are not permitted",
            path.display()
        ));
    }
    if !link_meta.is_file() {
        return Err(format!(
            "refusing to read {label} '{}': not a regular file",
            path.display()
        ));
    }

    let file = File::open(path)
        .map_err(|e| format!("failed to read {label} '{}': {e}", path.display()))?;
    let meta = file
        .metadata()
        .map_err(|e| format!("failed to inspect {label} '{}': {e}", path.display()))?;
    if !meta.is_file() {
        return Err(format!(
            "refusing to read {label} '{}': not a regular file",
            path.display()
        ));
    }
    if meta.len() > max_bytes {
        return Err(format!(
            "{label} '{}' exceeds maximum size of {max_bytes} bytes",
            path.display()
        ));
    }

    #[cfg(unix)]
    {
        use std::os::unix::fs::MetadataExt;
        if link_meta.dev() != meta.dev() || link_meta.ino() != meta.ino() {
            return Err(format!("{label} changed while opening"));
        }
        if is_secret && meta.mode() & 0o077 != 0 {
            return Err("key file permits group or other access. Set mode 0600".to_string());
        }
    }
    #[cfg(not(unix))]
    let _ = is_secret;

    Ok((file, meta.len()))
}

fn read_bounded_regular_file(
    path: &Path,
    max_bytes: u64,
    label: &str,
    is_secret: bool,
) -> Result<Vec<u8>, String> {
    let (file, _) = open_bounded_regular_file(path, max_bytes, label, is_secret)?;
    let mut buf = Vec::new();
    let read_res = file.take(max_bytes.saturating_add(1)).read_to_end(&mut buf);
    if let Err(e) = read_res {
        if is_secret {
            drop(SecretBytes::from_vec(buf));
        }
        return Err(format!("failed to read {label} '{}': {e}", path.display()));
    }
    if buf.len() as u64 > max_bytes {
        if is_secret {
            drop(SecretBytes::from_vec(buf));
        }
        return Err(format!(
            "{label} '{}' exceeds maximum size of {max_bytes} bytes",
            path.display()
        ));
    }
    Ok(buf)
}

/// Loads secret bytes from a file path or environment variable, stripping
/// trailing `\r`/`\n` line endings and wrapping in a zeroizing [`SecretBytes`].
///
/// Key files must be regular files (no symlinks, FIFOs, devices, or directories)
/// no larger than 64 KiB. On Unix, group and other permissions must be zero.
/// Secret contents are never included in returned error
/// messages.
pub fn load_secret(source: &KeySource) -> Result<SecretBytes, String> {
    let raw = match source {
        KeySource::File(path) => {
            read_bounded_regular_file(path, MAX_KEY_FILE_BYTES, "key file", true)?
        }
        KeySource::Env(var) => env::var(var)
            .map(String::into_bytes)
            .map_err(|_| format!("environment variable '{var}' is not set or not valid UTF-8"))?,
    };
    let trimmed = trim_trailing_newlines(raw);
    Ok(SecretBytes::from_vec(trimmed))
}

fn read_input_file(path: &Path, label: &str, max_bytes: u64) -> Result<Vec<u8>, String> {
    read_bounded_regular_file(path, max_bytes, label, false)
}

/// Executes a parsed [`Command`].
///
/// Returns `Ok(None)` for `--help`, `Ok(Some(report))` when verification ran,
/// or `Err(message)` on I/O or secret-loading errors.
pub fn run_command(command: Command) -> Result<Option<VerifyReport>, String> {
    match command {
        Command::Help => Ok(None),
        Command::VerifyExport { dir } => Ok(Some(verify_export_files(&read_export_dir(&dir)?))),
        Command::VerifyManifest {
            file,
            key,
            expect_sha256,
        } => {
            let bytes = read_input_file(&file, "manifest file", MAX_JSON_FILE_BYTES)?;
            let secret = match key {
                Some(ref src) => Some(load_secret(src)?),
                None => None,
            };
            let report = verify_manifest_bytes(
                &bytes,
                secret.as_ref().map(SecretBytes::expose_secret),
                expect_sha256.as_deref(),
            );
            Ok(Some(report))
        }
        Command::VerifySignedBackup {
            file,
            key,
            manifest,
            manifest_key,
            rollback_anchor,
        } => {
            let metadata = read_input_file(&manifest, "manifest file", 1 << 20)?;
            let signing = load_secret(&manifest_key)?;
            let encryption = load_secret(&key)?;
            let anchor = match rollback_anchor {
                Some(path) => Some(read_input_file(&path, "rollback anchor", 64 * 1024)?),
                None => None,
            };
            let (backup_file, _) =
                open_bounded_regular_file(&file, MAX_BACKUP_FILE_BYTES, "backup file", false)?;
            let reader = backup_file.take(MAX_BACKUP_FILE_BYTES.saturating_add(1));
            if let Some(anchor) = anchor {
                return Ok(Some(verify_anchored_backup_reader(
                    &metadata,
                    reader,
                    signing.expose_secret(),
                    encryption.expose_secret(),
                    &anchor,
                )));
            }
            Ok(Some(verify_signed_backup_reader(
                &metadata,
                reader,
                signing.expose_secret(),
                encryption.expose_secret(),
            )))
        }
        Command::VerifyBackup { file, key } => {
            let secret = load_secret(&key)?;
            let (backup_file, _) =
                open_bounded_regular_file(&file, MAX_BACKUP_FILE_BYTES, "backup file", false)?;
            let reader = backup_file.take(MAX_BACKUP_FILE_BYTES.saturating_add(1));
            let report = verify_backup_reader(reader, secret.expose_secret());
            Ok(Some(report))
        }
        Command::VerifyAnchor { file, key } => {
            let bytes = read_input_file(&file, "anchor file", MAX_JSON_FILE_BYTES)?;
            let secret = match key {
                Some(ref src) => Some(load_secret(src)?),
                None => None,
            };
            let report =
                verify_anchor_bytes(&bytes, secret.as_ref().map(SecretBytes::expose_secret));
            Ok(Some(report))
        }
        Command::VerifyCheckpoint {
            file,
            pubkeys,
            threshold,
            prev,
        } => {
            let bytes = read_input_file(&file, "checkpoint file", MAX_JSON_FILE_BYTES)?;
            let prev_bytes = match prev {
                Some(ref p) => Some(read_input_file(
                    p,
                    "previous checkpoint file",
                    MAX_JSON_FILE_BYTES,
                )?),
                None => None,
            };
            let report =
                verify_checkpoint_bytes(&bytes, &pubkeys, threshold, prev_bytes.as_deref());
            Ok(Some(report))
        }
        Command::VerifyAuditChain {
            file,
            head_seq,
            head_hash,
        } => {
            let bytes = read_input_file(&file, "audit chain file", MAX_JSON_FILE_BYTES)?;
            let report = verify_audit_chain_bytes(&bytes, head_seq, head_hash.as_deref());
            Ok(Some(report))
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;
    use std::sync::atomic::{AtomicU64, Ordering};

    static TEMP_SEQ: AtomicU64 = AtomicU64::new(0);

    fn make_temp_dir(prefix: &str) -> PathBuf {
        let id = TEMP_SEQ.fetch_add(1, Ordering::Relaxed);
        let dir = env::temp_dir().join(format!(
            "circula-verify-cli-{prefix}-{}-{id}",
            std::process::id()
        ));
        fs::create_dir_all(&dir).expect("create temp dir");
        dir
    }

    fn write_test_key(path: &Path, bytes: &[u8]) {
        let mut options = fs::OpenOptions::new();
        options.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            options.mode(0o600);
        }
        let mut f = options.open(path).expect("create test key");
        f.write_all(bytes).expect("write test key");
    }

    #[test]
    fn bounded_reader_accepts_regular_file_and_rejects_oversized_and_directory() {
        let dir = make_temp_dir("bounds");

        // Regular file within cap succeeds.
        let ok_path = dir.join("small.txt");
        write_test_key(&ok_path, b"secret-value\r\n");

        let loaded = load_secret(&KeySource::File(ok_path.clone())).expect("load valid key");
        assert_eq!(loaded.expose_secret(), b"secret-value");

        // Oversized file fails cleanly for read_bounded_regular_file and load_secret.
        let big_key_path = dir.join("big.key");
        let big_bytes = vec![b'k'; (MAX_KEY_FILE_BYTES as usize) + 1];
        write_test_key(&big_key_path, &big_bytes);
        let key_err = load_secret(&KeySource::File(big_key_path)).expect_err("must reject big key");
        assert!(key_err.contains("exceeds maximum size"), "got: {key_err}");

        let exact_cap = read_bounded_regular_file(&ok_path, 14, "test file", false)
            .expect("exact cap should pass");
        assert_eq!(exact_cap.len(), 14);
        let over_cap = read_bounded_regular_file(&ok_path, 13, "test file", false)
            .expect_err("one byte over cap must fail");
        assert!(over_cap.contains("exceeds maximum size"), "got: {over_cap}");

        // Directories are rejected as non-regular files.
        let dir_err =
            read_bounded_regular_file(&dir, MAX_JSON_FILE_BYTES, "dir", false).expect_err("dir");
        assert!(dir_err.contains("not a regular file"), "got: {dir_err}");

        let _ = fs::remove_dir_all(&dir);
    }

    #[cfg(unix)]
    #[test]
    fn bounded_reader_rejects_symlinks_and_non_regular_devices() {
        let dir = make_temp_dir("unix");
        let target = dir.join("target.txt");
        write_test_key(&target, b"hello");
        use std::os::unix::fs::PermissionsExt;
        for mode in [0o640, 0o602] {
            fs::set_permissions(&target, fs::Permissions::from_mode(mode)).expect("set mode");
            let err = load_secret(&KeySource::File(target.clone())).expect_err("refuse shared key");
            assert!(err.contains("0600"));
            assert!(!err.contains("hello"));
            assert!(read_input_file(&target, "public input", 100).is_ok());
        }
        fs::set_permissions(&target, fs::Permissions::from_mode(0o600)).expect("set mode");

        let link = dir.join("link.txt");
        std::os::unix::fs::symlink(&target, &link).expect("create symlink");
        let sym_err = load_secret(&KeySource::File(link)).expect_err("symlink must be rejected");
        assert!(
            sym_err.contains("symlinks are not permitted"),
            "got: {sym_err}"
        );

        let dev_null = Path::new("/dev/null");
        if dev_null.exists() {
            let dev_err = read_bounded_regular_file(dev_null, MAX_KEY_FILE_BYTES, "device", true)
                .expect_err("/dev/null must be rejected");
            assert!(dev_err.contains("not a regular file"), "got: {dev_err}");
        }

        let _ = fs::remove_dir_all(&dir);
    }
}
