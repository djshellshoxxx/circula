//! Structured verification reports emitted by `circula-verify`.

use serde::{Deserialize, Serialize};
use serde_json::Value;

/// Deterministic verification report returned by every verifier function and
/// emitted as JSON by the `circula-verify` CLI.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct VerifyReport {
    /// `true` iff verification succeeded with zero integrity findings.
    pub ok: bool,
    /// Verifier category (for example `"manifest"`, `"backup"`, `"anchor"`,
    /// `"checkpoint"`, `"audit-chain"`).
    pub kind: String,
    /// Structured verification metadata (never contains secret key material).
    pub details: Value,
    /// Human-readable integrity or parse/verification findings.
    pub findings: Vec<String>,
}

impl VerifyReport {
    /// Constructs a passing [`VerifyReport`] with empty findings.
    pub fn pass(kind: impl Into<String>, details: Value) -> Self {
        Self {
            ok: true,
            kind: kind.into(),
            details,
            findings: Vec::new(),
        }
    }

    /// Constructs a failing [`VerifyReport`] with the provided findings.
    pub fn fail(kind: impl Into<String>, details: Value, findings: Vec<String>) -> Self {
        Self {
            ok: false,
            kind: kind.into(),
            details,
            findings,
        }
    }

    /// Constructs a failing [`VerifyReport`] with a single finding message.
    pub fn fail_one(kind: impl Into<String>, details: Value, finding: impl Into<String>) -> Self {
        Self::fail(kind, details, vec![finding.into()])
    }
}
