//! CLI runner for the Circula Rust SDK protocol conformance suite.
//!
//! Usage:
//! `circula-conformance --protocols-dir <path>`

#![forbid(unsafe_code)]
#![warn(missing_docs)]

use std::env;
use std::path::PathBuf;
use std::process::ExitCode;

use circula_conformance::run_all_suites;
use serde_json::json;

fn parse_args() -> Result<PathBuf, String> {
    let mut args = env::args().skip(1);
    let mut protocols_dir: Option<PathBuf> = None;

    while let Some(arg) = args.next() {
        match arg.as_str() {
            "--protocols-dir" => {
                let value = args
                    .next()
                    .ok_or_else(|| "missing value after --protocols-dir".to_string())?;
                protocols_dir = Some(PathBuf::from(value));
            }
            s if s.starts_with("--protocols-dir=") => {
                let value = &s["--protocols-dir=".len()..];
                if value.is_empty() {
                    return Err("empty value for --protocols-dir=".to_string());
                }
                protocols_dir = Some(PathBuf::from(value));
            }
            "-h" | "--help" => {
                return Err("usage: circula-conformance --protocols-dir <path>".to_string());
            }
            other => {
                return Err(format!(
                    "unexpected argument {other:?}; usage: circula-conformance --protocols-dir <path>"
                ));
            }
        }
    }

    protocols_dir.ok_or_else(|| {
        "missing required --protocols-dir <path>; usage: circula-conformance --protocols-dir <path>"
            .to_string()
    })
}

fn main() -> ExitCode {
    let protocols_dir = match parse_args() {
        Ok(dir) => dir,
        Err(msg) => {
            eprintln!("{msg}");
            return ExitCode::from(2);
        }
    };

    match run_all_suites(&protocols_dir) {
        Ok(report) => match serde_json::to_string(&report) {
            Ok(out) => {
                println!("{out}");
                ExitCode::SUCCESS
            }
            Err(e) => {
                eprintln!(
                    "{}",
                    json!({ "status": "error", "message": format!("serialization failed: {e}") })
                );
                ExitCode::FAILURE
            }
        },
        Err(err) => {
            eprintln!(
                "{}",
                json!({
                    "status": "error",
                    "suite": err.suite,
                    "message": err.message,
                })
            );
            ExitCode::FAILURE
        }
    }
}
