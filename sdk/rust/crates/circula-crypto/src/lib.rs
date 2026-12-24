//! Portable, `no_std` + `alloc` & `wasm32`-compatible cryptographic primitives
//! and integrity verifiers for Circula.
//!
//! # Security Properties
//! - `#![forbid(unsafe_code)]` across the entire crate.
//! - Built exclusively on audited RustCrypto and Dalek primitives (`sha2`,
//!   `hmac`, `subtle`, `zeroize`, `ed25519-dalek`).
//! - All secret containers ([`secret::SecretBytes`], [`secret::SecretKey32`],
//!   [`checkpoint::Ed25519CheckpointSigner`]) zeroize key material on drop
//!   (`ZeroizeOnDrop`) and redact [`core::fmt::Debug`] output (`[REDACTED]`).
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
//! - [`replay`]: Domain-separated canonical idempotency fingerprinting and
//!   constant-time payload-mismatch detection.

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
mod framing;
mod go_json;
pub mod manifest;
pub mod replay;
pub mod rollback;
pub mod secret;
