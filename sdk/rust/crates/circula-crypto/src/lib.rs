//! Portable, `no_std` + `alloc` & `wasm32`-compatible cryptographic primitives
//! and integrity verifiers for Circula.
//!
//! # Security Properties
//! - `#![forbid(unsafe_code)]` across the entire crate.
//! - Built exclusively on audited RustCrypto and Dalek primitives (`sha2`,
//!   `hmac`, `subtle`, `zeroize`, `ed25519-dalek`).
//! - All secret containers ([`secret::SecretBytes`], [`secret::SecretKey32`],
//!   [`checkpoint::Ed25519CheckpointSigner`], [`commitment::Ed25519StateCheckpointSigner`])
//!   zeroize key material on drop (`ZeroizeOnDrop`) and redact [`core::fmt::Debug`]
//!   output (`[REDACTED]`).
//! - All MAC, digest, and fingerprint comparisons use [`subtle::ConstantTimeEq`].
//!
//! # Modules
//! - [`secret`]: Zeroizing secret wrappers and constant-time comparison helpers.
//! - [`anchor`]: Off-host CPS-013 `audit-anchor` v2 (and v1 verify-only) canonical
//!   JSON validation and HMAC-SHA256 verification, byte-identical to Go
//!   `cmd/circula/auditanchor.go`.
//! - [`audit`]: Hash-chained audit hashing and chain verification (CPS-013),
//!   byte-identical to Go `internal/integrity/check.go`.
//! - [`backup`]: Portable `CIRCBK1` chunked AES-256-GCM encrypted backup
//!   container (CPS-013 / OPS-019 / SEC-028), byte-identical to Go
//!   `cmd/circula/backupcrypt.go`.
//! - [`manifest`]: Constant-time v2/v1 HMAC-SHA256 backup manifest generation
//!   and authentication (OPS-017 / SEC-028 / CRYPTO-02), byte-identical to Go
//!   `cmd/circula/snapshot.go`.
//! - [`checkpoint`]: Domain-separated Ed25519 checkpoint signing, strict
//!   verification, monotonic rollback/equivocation detection, and M-of-N
//!   threshold quorum verification.
//! - [`merkle`]: RFC 6962 SHA-256 Merkle trees, inclusion proofs, and
//!   append-only consistency proofs, byte-identical to Go
//!   `internal/statecommit/merkle.go`.
//! - [`commitment`]: Canonical cryptographic state commitments (`i128` exact
//!   zero-sum conservation), authenticated ledger transition chains, and
//!   state-bound Ed25519 single-signer & M-of-N quorum checkpoints,
//!   byte-identical to Go `internal/statecommit/{canonical,commitment,checkpoint}.go`.
//! - [`replay`]: Domain-separated canonical idempotency fingerprinting and
//!   constant-time payload-mismatch detection.
//! - [`rollback`]: Read-only verification of Go's signed backup rollback anchor
//!   v1 (`circula-rollback-anchor-v1\n`) against authenticated v2 manifests.
//!
//! # Examples
//!
//! Hash and verify an audit chain (including SA-13 legacy pre-migration-0002
//! verification) and cross-check an Ed25519 checkpoint against it:
//!
//! ```
//! use circula_crypto::audit::{audit_hash, verify_audit_chain, AuditEventRecord};
//! use circula_crypto::checkpoint::{
//!     CheckpointPayload, CheckpointSigner, Ed25519CheckpointSigner,
//! };
//! use circula_crypto::secret::SecretKey32;
//! use circula_crypto::{
//!     verify_audit_chain_with_options, verify_checkpoint_against_audit_chain,
//!     AuditVerifyOptions,
//! };
//!
//! let mut ev = AuditEventRecord {
//!     id: "ev-1".into(),
//!     network_id: "net-1".into(),
//!     seq: 1,
//!     occurred_at_ms: 1_700_000_000_000,
//!     actor_type: "member".into(),
//!     action: "transaction.completed".into(),
//!     ..Default::default()
//! };
//! ev.hash = audit_hash(&ev);
//!
//! // Standard fail-closed verification requires a matching audit head.
//! let rep = verify_audit_chain(&[ev.clone()], Some((1, &ev.hash)));
//! assert!(rep.is_valid());
//!
//! // SA-13 legacy mode (ONLY for pre-migration-0002 schema v1 databases).
//! let legacy = verify_audit_chain_with_options(
//!     &[ev.clone()],
//!     None,
//!     AuditVerifyOptions {
//!         legacy_audit_without_head: true,
//!     },
//! );
//! assert!(legacy.is_valid());
//!
//! // Cross-check a signed Ed25519 checkpoint against the live chain.
//! let signer = Ed25519CheckpointSigner::from_seed_with_id(
//!     SecretKey32::from_bytes([0x11; 32]),
//!     "witness-1",
//! )
//! .expect("signer");
//! let payload = CheckpointPayload {
//!     network_id: "net-1".into(),
//!     audit_seq: 1,
//!     audit_hash: ev.hash.clone(),
//!     ledger_seq: 1,
//!     backup_seq: 1,
//!     created_at_ms: 1_700_000_000_000,
//! };
//! let signed = signer.sign_checkpoint(&payload).expect("sign");
//! let checked = verify_checkpoint_against_audit_chain(
//!     &signed,
//!     &signer.verifier(),
//!     &[ev.clone()],
//!     Some((1, &ev.hash)),
//!     1,
//! )
//! .expect("checkpoint cross-check");
//! assert!(checked.is_valid());
//! ```

#![no_std]
#![forbid(unsafe_code)]
#![warn(missing_docs)]

extern crate alloc;
#[cfg(feature = "std")]
extern crate std;

pub mod anchor;
pub mod audit;
pub mod backup;
pub mod checkpoint;
pub mod commitment;
mod framing;
mod go_json;
pub mod manifest;
pub mod merkle;
pub mod replay;
pub mod rollback;
pub mod secret;

pub use anchor::{
    anchor_db_id_from_events, verify_anchor_against_chains, AnchorChainFinding, AnchorChainReport,
};
pub use audit::{verify_audit_chain_with_options, AuditVerifyOptions};
pub use checkpoint::{
    verify_checkpoint_against_audit_chain, verify_payload_against_audit_chain,
    verify_quorum_checkpoint_against_audit_chain, CheckpointChainError,
};
