# circula-crypto

Portable `no_std` + `alloc` cryptographic primitives for Circula: secret wrappers, audit-chain hashing, backup manifest MACs, `audit-anchor` signing, `CIRCBK1` encrypted backups, Ed25519 checkpoints with M-of-N quorum, and replay fingerprints.

## Protocol coverage

Implements CPS-013, OPS-017, SEC-028 and CRYPTO-02.

## Modules

- `secret`: `ZeroizeOnDrop` wrappers with redacted `Debug`, constant-time equality, and branchless constant-time ASCII hex decoding.
- `audit`: canonical `0x1f`-delimited SHA-256 audit hashing, fail-closed chain verification, and SA-13 pre-migration-0002 `AuditVerifyOptions` (`verify_audit_chain_with_options`).
- `manifest`: v2/v1 HMAC-SHA256 backup manifest MACs with atomic `sign_manifest_v2` and raw-byte constant-time verification.
- `anchor`: `audit-anchor` v2 (and v1 verify-only) canonical JSON HMAC-SHA256, `anchor_db_id_from_events`, and cross-artifact `verify_anchor_against_chains` (CPS-013 §4.1).
- `backup`: `CIRCBK1` container with HKDF-SHA256 and chunked AES-256-GCM.
- `checkpoint`: domain-separated strict Ed25519 signing, rollback detection, M-of-N quorum, and cross-artifact audit-chain verification (`verify_payload_against_audit_chain`, `verify_checkpoint_against_audit_chain`, `verify_quorum_checkpoint_against_audit_chain`, CPS-013 §6.4(4)).
- `replay`: domain-separated idempotency fingerprinting and Go service command payload fingerprints.
- `rollback`: read-only verification of Go's signed backup rollback anchor v1 (`circula-rollback-anchor-v1\n`) against authenticated v2 manifests (`verify_anchored_manifest`).

## Cross-artifact verification & SA-13

- **SA-13 (`AuditVerifyOptions`)**: `verify_audit_chain` always fails closed when a non-empty chain lacks a matching `audit_heads` record. Use `verify_audit_chain_with_options` with `AuditVerifyOptions { legacy_audit_without_head: true }` *only* for pre-migration-0002 (schema v1) databases lacking `audit_heads`; full per-event chain checks remain active.
- **Anchor vs. live audit chains (`verify_anchor_against_chains`)**: authenticate the anchor's HMAC first via `verify_anchor` / `verify_anchor_json`, derive the live DB identity via `anchor_db_id_from_events`, then verify database identity, scope homogeneity, per-event chain integrity, and anchored sequence/hash bindings across platform and network scopes (allowing post-anchor growth).
- **Checkpoint vs. live audit chain (`verify_checkpoint_against_audit_chain` / `verify_quorum_checkpoint_against_audit_chain`)**: enforces Ed25519 signature or M-of-N quorum authentication *first* (CPS-013 §6.4(1)), then validates payload invariants, scope homogeneity, fail-closed `audit_heads` chain verification, `live_ledger_seq >= payload.ledger_seq`, and exact hash equality at `payload.audit_seq`.

## Features

- `std` (default): enables `sha2/std`, `hex/std`, `serde/std` and `serde_json/std`.
- `argon2`: optional. Required for passphrase-derived backup containers.

## Dependency

```toml
[dependencies]
circula-crypto = { path = "../circula/sdk/rust/crates/circula-crypto", default-features = false }
```

Enable `argon2` only if passphrase-derived containers are needed.

## Trust and safety

- `#![forbid(unsafe_code)]`.
- Built on RustCrypto and Dalek primitives: `sha2`, `hmac`, `subtle`, `zeroize`, `ed25519-dalek`.
- Secret containers zeroize on drop and redact `Debug` output as `[REDACTED]`.
- Secret hex decoding is branchless and table-free; MAC, digest, and fingerprint comparisons use `subtle::ConstantTimeEq` on raw bytes.
- Ed25519 uses canonical public key validation and `verify_strict`.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
