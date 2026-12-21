//! Entry point for the `circula-verify` offline verification CLI.

#![forbid(unsafe_code)]

use std::env;
use std::process::ExitCode;

use circula_verify::cli::{parse_args, run_command, USAGE};

fn main() -> ExitCode {
    let command = match parse_args(env::args().skip(1)) {
        Ok(cmd) => cmd,
        Err(msg) => {
            eprintln!("error: {msg}");
            return ExitCode::from(2);
        }
    };

    match run_command(command) {
        Ok(None) => {
            print!("{USAGE}");
            ExitCode::SUCCESS
        }
        Ok(Some(report)) => match serde_json::to_string_pretty(&report) {
            Ok(json) => {
                println!("{json}");
                if report.ok {
                    ExitCode::SUCCESS
                } else {
                    ExitCode::from(1)
                }
            }
            Err(err) => {
                eprintln!("error: failed to serialize verification report: {err}");
                ExitCode::from(2)
            }
        },
        Err(msg) => {
            eprintln!("error: {msg}");
            ExitCode::from(2)
        }
    }
}
