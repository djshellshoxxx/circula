//! Minimal zero-dependency CLI argument parser and secret-file loader for
//! `circula-verify`.

use std::env;
use std::fs;
use std::path::PathBuf;

use circula_crypto::secret::SecretBytes;

use crate::report::VerifyReport;
use crate::{
    verify_anchor_bytes, verify_audit_chain_bytes, verify_backup_bytes, verify_checkpoint_bytes,
    verify_manifest_bytes,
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
  circula-verify verify-backup --file <path> (--key-file <path> | --key-env <VAR>)
  circula-verify verify-anchor --file <path> [--key-file <path> | --key-env <VAR>]
  circula-verify verify-checkpoint --file <path> --pubkey <hex> [--pubkey <hex> ...] [--threshold <N>] [--prev <path>]
  circula-verify verify-audit-chain --file <path> [--head-seq <N>] [--head-hash <hex>]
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
            other => return Err(format!("unknown flag '{other}' for verify-backup")),
        }
        i += 1;
    }

    let file = file.ok_or_else(|| "verify-backup requires --file <path>".to_string())?;
    let key = key
        .ok_or_else(|| "verify-backup requires --key-file <path> or --key-env <VAR>".to_string())?;
    Ok(Command::VerifyBackup { file, key })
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

/// Loads secret bytes from a file path or environment variable, stripping
/// trailing `\r`/`\n` line endings and wrapping in a zeroizing [`SecretBytes`].
///
/// Secret contents are never included in returned error messages.
pub fn load_secret(source: &KeySource) -> Result<SecretBytes, String> {
    let raw = match source {
        KeySource::File(path) => fs::read(path)
            .map_err(|e| format!("failed to read key file '{}': {e}", path.display()))?,
        KeySource::Env(var) => env::var(var)
            .map(String::into_bytes)
            .map_err(|_| format!("environment variable '{var}' is not set or not valid UTF-8"))?,
    };
    let trimmed = trim_trailing_newlines(raw);
    Ok(SecretBytes::from_vec(trimmed))
}

fn read_input_file(path: &PathBuf, label: &str) -> Result<Vec<u8>, String> {
    fs::read(path).map_err(|e| format!("failed to read {label} '{}': {e}", path.display()))
}

/// Executes a parsed [`Command`].
///
/// Returns `Ok(None)` for `--help`, `Ok(Some(report))` when verification ran,
/// or `Err(message)` on I/O or secret-loading errors.
pub fn run_command(command: Command) -> Result<Option<VerifyReport>, String> {
    match command {
        Command::Help => Ok(None),
        Command::VerifyManifest {
            file,
            key,
            expect_sha256,
        } => {
            let bytes = read_input_file(&file, "manifest file")?;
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
        Command::VerifyBackup { file, key } => {
            let bytes = read_input_file(&file, "backup file")?;
            let secret = load_secret(&key)?;
            let report = verify_backup_bytes(&bytes, secret.expose_secret());
            Ok(Some(report))
        }
        Command::VerifyAnchor { file, key } => {
            let bytes = read_input_file(&file, "anchor file")?;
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
            let bytes = read_input_file(&file, "checkpoint file")?;
            let prev_bytes = match prev {
                Some(ref p) => Some(read_input_file(p, "previous checkpoint file")?),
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
            let bytes = read_input_file(&file, "audit chain file")?;
            let report = verify_audit_chain_bytes(&bytes, head_seq, head_hash.as_deref());
            Ok(Some(report))
        }
    }
}
