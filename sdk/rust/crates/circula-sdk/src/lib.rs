//! Single documented entry point to the Circula Rust SDK for application developers.
//!
//! `circula-sdk` re-exports whole workspace crates under stable module names
//! (preserving original types unchanged) and adds the `#![no_std]` + `alloc`
//! [`offline`] verification bundle orchestrator that composes
//! [`protocol::snapshot`] and [`crypto`] verifiers into one structured report.
//!
//! # Modules
//!
//! | Module | Crate / Role | Availability |
//! |---|---|---|
//! | [`protocol`] | `circula-core` (CPS-001..004, CPS-011, CPS-012, CPS-014, CPS-015: money, state machines, capacity, ledger kernel, versioning, preflight guards) | always |
//! | [`econ`] | `circula-econ` (CPS-005..007, CPS-010: controller, rewards, budget, signal preflight, activity weighting) | always |
//! | [`crypto`] | `circula-crypto` (CPS-013: audit chain, manifests, anchors, backups, checkpoints, rollback verification, replay fingerprints) | always |
//! | [`offline`] | Unified `no_std` + `alloc` offline ledger + audit + LED-6 + anchor + checkpoint verification bundle | always |
//! | `verify` | `circula-verify` (offline verifier library and report types) | feature `verify` |
//! | `client` | `circula-client` (typed `/api/v1` client, CPS-017) | feature `client` |
//!
//! The [`prelude`] is a short list of the most used items from [`protocol`].
//! Everything else stays behind its module path.
//!
//! # Features
//!
//! | Feature | Default | Effect |
//! |---|---|---|
//! | `std` | yes | Enables streaming `std::io::Read` backup verifiers in `circula-crypto` and forwards `std` to `serde`, `sha2`, `hex`, and `serde_json`. |
//! | `argon2` | no | Forwards to `circula-crypto/argon2` (passphrase-derived `CIRCBK1` backup containers). |
//! | `verify` | no | Adds the `verify` module. Implies `std`. |
//! | `client` | no | Adds the `client` module. Implies `std`. |
//!
//! With `default-features = false` the crate is `#![no_std]` + `alloc` and exposes
//! [`protocol`], [`econ`], [`crypto`], and [`offline`]. Error types across [`protocol`]
//! (including [`protocol::LedgerError`] and [`protocol::snapshot::SnapshotError`]),
//! [`econ`], and [`crypto`] implement [`core::error::Error`] unconditionally.
//!
//! Verified feature and target combinations include default (`std`),
//! `--no-default-features` (`wasm32-unknown-unknown`, `aarch64-unknown-linux-gnu`,
//! `x86_64-pc-windows-gnu`, `aarch64-apple-darwin`), `--features argon2`,
//! `--features verify`, `--features client`, and `--all-features`.
//!
//! # Versions
//!
//! [`SDK_VERSION`] is this crate's package version. [`PROTOCOL_VERSION`] and
//! [`SUPPORTED_PROTOCOL_VERSIONS`] are read from
//! [`protocol::version::CURRENT_PROTOCOL_VERSION`]. Core defines no minimum
//! supported version, so compare a peer with
//! [`protocol::version::negotiate_version`].
//!
//! ```
//! use circula_sdk::{protocol::version::negotiate_version, PROTOCOL_VERSION};
//!
//! let peer = PROTOCOL_VERSION;
//! assert_eq!(negotiate_version(PROTOCOL_VERSION, peer), Ok(PROTOCOL_VERSION));
//! ```
//!
//! # Example: exact money
//!
//! ```
//! use circula_sdk::prelude::*;
//!
//! let minor_units = parse_amount("12.34", 2).unwrap();
//! assert_eq!(minor_units, 1234);
//! assert_eq!(format_amount(minor_units, 2), "12.34");
//! assert_eq!(parse_amount("12.345", 2), Err(MoneyError::TooManyDecimalPlaces));
//! ```
//!
//! # Example: mutual-credit transfer
//!
//! ```
//! use circula_sdk::prelude::*;
//!
//! let config = LedgerConfig {
//!     default_credit_limit: 10_000,
//!     decimals: 2,
//!     max_tx_amount: None,
//! };
//! let mut kernel = LedgerKernel::new(config).unwrap();
//! kernel.create_account("alice", false, AccountState::Active).unwrap();
//! kernel.create_account("bob", false, AccountState::Active).unwrap();
//!
//! let proposed = kernel
//!     .propose_transfer(ProposeTransferRequest {
//!         proposer_account_id: "alice".into(),
//!         payer_account_id: "alice".into(),
//!         payee_account_id: "bob".into(),
//!         amount: 2_550,
//!         idempotency_key: "propose-1".into(),
//!         now: 1,
//!         expires_at: None,
//!         note: None,
//!     })
//!     .unwrap();
//!
//! // `accept_transfer` assumes external authorization and audit coupling, so a
//! // production adapter uses `protocol::LedgerKernel::accept_transfer_guarded`.
//! kernel
//!     .accept_transfer(AcceptTransferRequest {
//!         tx_id: proposed.id,
//!         actor_account_id: "bob".into(),
//!         idempotency_key: "accept-1".into(),
//!         now: 2,
//!     })
//!     .unwrap();
//!
//! assert_eq!(kernel.account("alice").unwrap().balance, -2_550);
//! assert_eq!(kernel.account("bob").unwrap().balance, 2_550);
//! assert!(kernel.verify_ledger().ok);
//! ```
//!
//! # Runnable Examples
//!
//! Offline runnable examples live in `examples/` (`cargo run --locked -p circula-sdk --example <name>`):
//!
//! - `money_roundtrip`: exact `i64` minor-unit parsing, formatting, and overflow-safe arithmetic (CPS-001).
//! - `ledger_transfer`: mutual-credit propose/accept, idempotent replay, and ledger verification (CPS-002).
//! - `audit_chain_verify`: hash-chained audit verification, tamper detection, and truncation checks (CPS-013).
//! - `encrypted_backup_roundtrip`: HKDF `CIRCBK1` backup encryption, header inspection, digest verification, v2 manifest authentication, and rollback anchor checks (CPS-013 / OPS-017 / OPS-019).
//! - `checkpoint_quorum_rollback`: 2-of-3 Ed25519 quorum checkpoint signing, monotonic progression, and rollback/equivocation detection.
//! - `econ_controller_reward`: adaptive controller step and `econ.input.v2` hash, reward cap precedence, budget transitions, and activity scoring (CPS-005..007).
//! - `preflight_guards`: capacity, dual-control routing, dispute decisions, export admission, network access, and SEC-026 signal preflight guards (CPS-004, CPS-010..012, CPS-014, CPS-015).
//! - `snapshot_audit_bundle`: unified offline verification bundle escalating from self-consistent snapshot + audit + LED-6 to HMAC anchor, single Ed25519 checkpoint, and 2-of-3 quorum attestation (CPS-002 / CPS-013).
//!
//! # Stability
//!
//! This crate is pre-1.0 and is consumed as a source (path) dependency from a
//! checkout. No registry publication is assumed. Module names and feature names
//! are the facade contract. The content of each re-exported module follows the
//! underlying crate.

#![no_std]
#![forbid(unsafe_code)]
#![warn(missing_docs)]

extern crate alloc;

pub mod offline;

/// Re-export of the whole `circula-core` crate: exact integer money, protocol
/// versioning, state machines, capacity checks and the in-memory mutual-credit
/// ledger kernel (CPS-001..004, CPS-011, CPS-012, CPS-014, CPS-015).
pub use circula_core as protocol;

/// Re-export of the whole `circula-econ` crate: adaptive controller, reward and
/// budget math, signal preflight and activity weighting (CPS-005..007, CPS-010).
pub use circula_econ as econ;

/// Re-export of the whole `circula-crypto` crate: secret wrappers, audit-chain
/// hashing, backup manifests and containers, anchors, checkpoints and replay
/// fingerprints (CPS-013 and related).
pub use circula_crypto as crypto;

/// Re-export of the whole `circula-verify` crate: offline verifier library.
#[cfg(feature = "verify")]
pub use circula_verify as verify;

/// Re-export of the whole `circula-client` crate: typed, transport-agnostic
/// `/api/v1` client (CPS-017).
#[cfg(feature = "client")]
pub use circula_client as client;

use circula_core::version::{ProtocolVersion, CURRENT_PROTOCOL_VERSION};

/// Package version of this SDK crate (`CARGO_PKG_VERSION`).
pub const SDK_VERSION: &str = env!("CARGO_PKG_VERSION");

/// Wire protocol version implemented by this SDK, read from
/// [`protocol::version::CURRENT_PROTOCOL_VERSION`].
pub const PROTOCOL_VERSION: ProtocolVersion = CURRENT_PROTOCOL_VERSION;

/// Protocol versions this SDK implements. It holds exactly
/// [`protocol::version::CURRENT_PROTOCOL_VERSION`] because core defines no other
/// supported version. Use [`protocol::version::negotiate_version`] to check
/// compatibility with a peer.
pub const SUPPORTED_PROTOCOL_VERSIONS: &[ProtocolVersion] = &[CURRENT_PROTOCOL_VERSION];

/// Most used items, re-exported unchanged from [`protocol`].
///
/// ```
/// use circula_sdk::prelude::*;
///
/// assert_eq!(format_amount(5, 2), "0.05");
/// assert_eq!(ProtocolVersion::parse("1.0.0"), Ok(ProtocolVersion::new(1, 0, 0)));
/// ```
pub mod prelude {
    pub use circula_core::{
        format_amount, parse_amount, AcceptTransferRequest, AccountState, LedgerConfig,
        LedgerError, LedgerKernel, MoneyError, ProposeTransferRequest, ProtocolVersion,
        ReverseTransferRequest, Transaction, VersionError,
    };
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sdk_version_is_dotted_numeric_prefix() {
        let mut parts = SDK_VERSION.split('.');
        for _ in 0..2 {
            let part = parts.next().unwrap();
            assert!(!part.is_empty() && part.bytes().all(|b| b.is_ascii_digit()));
        }
        assert!(parts.next().is_some());
    }

    #[test]
    fn protocol_version_is_core_current_version() {
        assert_eq!(
            PROTOCOL_VERSION,
            protocol::version::CURRENT_PROTOCOL_VERSION
        );
        assert_eq!(SUPPORTED_PROTOCOL_VERSIONS, &[PROTOCOL_VERSION]);
        for supported in SUPPORTED_PROTOCOL_VERSIONS {
            assert!(PROTOCOL_VERSION.is_wire_compatible(supported));
        }
    }

    #[test]
    fn prelude_items_are_the_core_items() {
        use core::any::TypeId;
        assert_eq!(
            TypeId::of::<prelude::LedgerKernel>(),
            TypeId::of::<protocol::ledger::LedgerKernel>()
        );
        assert_eq!(
            TypeId::of::<prelude::ProtocolVersion>(),
            TypeId::of::<protocol::version::ProtocolVersion>()
        );
        assert_eq!(
            TypeId::of::<prelude::MoneyError>(),
            TypeId::of::<protocol::money::MoneyError>()
        );
        assert_eq!(
            TypeId::of::<prelude::LedgerError>(),
            TypeId::of::<protocol::ledger::LedgerError>()
        );
        assert_eq!(
            TypeId::of::<prelude::VersionError>(),
            TypeId::of::<protocol::version::VersionError>()
        );
        assert_eq!(
            prelude::parse_amount("1.5", 1),
            protocol::money::parse_amount("1.5", 1)
        );
    }

    #[test]
    fn econ_and_crypto_modules_are_whole_crates() {
        assert_eq!(econ::BP_SCALE, circula_econ::BP_SCALE);
        let record = crypto::audit::AuditEventRecord::default();
        assert_eq!(crypto::audit::audit_hash(&record).len(), 64);
        assert_eq!(
            crypto::audit::audit_hash(&record),
            circula_crypto::audit::audit_hash(&record)
        );
    }

    #[test]
    fn offline_module_verifies_empty_bundle_in_no_std() {
        let snapshot = protocol::snapshot::LedgerSnapshot {
            network_id: "net-nostd-01",
            policies: &[],
            accounts: &[],
            transactions: &[],
            entries: &[],
            credit_checks: &[],
        };
        let report = offline::verify_offline_bundle(&offline::OfflineBundleInput {
            snapshot: &snapshot,
            audit_events: &[],
            expected_audit_head: None,
            audit_options: crypto::audit::AuditVerifyOptions::default(),
            verify_led6_settlement_audit: true,
            anchor: None,
            checkpoint: None,
        });
        assert!(report.ok);
        assert_eq!(
            report.guarantee_level,
            offline::GuaranteeLevel::SelfConsistentOnly
        );
        assert_eq!(report.observed_ledger_seq, 0);
    }

    #[cfg(feature = "verify")]
    #[test]
    fn verify_module_is_reachable() {
        let report = verify::verify_audit_chain_bytes(b"[]", None, None);
        assert!(report.ok);
        assert_eq!(report.kind, "audit-chain");
    }

    #[cfg(feature = "client")]
    #[test]
    fn client_module_is_reachable() {
        assert_eq!(client::API_V1_PREFIX, "/api/v1");
    }
}
