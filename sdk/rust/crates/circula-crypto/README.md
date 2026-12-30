# circula-crypto

Portable `no_std` + `alloc` cryptographic primitives for Circula: secret wrappers, audit-chain hashing, backup manifest MACs, `audit-anchor` signing, `CIRCBK1` encrypted backups, Ed25519 checkpoints with M-of-N quorum, RFC 6962 SHA-256 Merkle proofs, canonical state commitments, and replay fingerprints.

## Protocol coverage

Implements CPS-013, OPS-017, SEC-028 and CRYPTO-02, plus byte-for-byte parity with Go `internal/statecommit`.

## Modules

- `secret`: `ZeroizeOnDrop` wrappers with redacted `Debug`, constant-time equality, and branchless constant-time ASCII hex decoding.
- `audit`: canonical `0x1f`-delimited SHA-256 audit hashing, fail-closed chain verification, and SA-13 pre-migration-0002 `AuditVerifyOptions` (`verify_audit_chain_with_options`).
- `manifest`: v2/v1 HMAC-SHA256 backup manifest MACs with atomic `sign_manifest_v2` and raw-byte constant-time verification.
- `anchor`: `audit-anchor` v2 (and v1 verify-only) canonical JSON HMAC-SHA256, `anchor_db_id_from_events`, and cross-artifact `verify_anchor_against_chains` (CPS-013 §4.1).
- `backup`: `CIRCBK1` container with HKDF-SHA256 and chunked AES-256-GCM.
- `checkpoint`: domain-separated strict Ed25519 signing, rollback detection, M-of-N quorum, and cross-artifact audit-chain verification (`verify_payload_against_audit_chain`, `verify_checkpoint_against_audit_chain`, `verify_quorum_checkpoint_against_audit_chain`, CPS-013 §6.4(4)).
- `merkle`: RFC 6962 SHA-256 Merkle trees (`merkle_root`, `hash_merkle_leaf`, `hash_merkle_node`, `EMPTY_MERKLE_ROOT`), inclusion proofs (`compute_inclusion_proof`, `verify_inclusion_proof`, `verify_inclusion_proof_against`), and append-only consistency proofs (`compute_consistency_proof`, `verify_consistency_proof`, `verify_consistency_proof_against`) with constant-time root comparisons.
- `commitment`: canonical `StateCommitment` derivation and verification with exact `i128` zero-sum conservation (`compute_state_commitment`, `verify_state_commitment`), hash-chained `LedgerTransition` verification (`compute_transition_hash`, `verify_transition`, `verify_transition_chain`), and state-bound Ed25519 single-signer & M-of-N quorum checkpoints (`sign_state_checkpoint`, `verify_state_checkpoint`, `sign_quorum_state_checkpoint`, `verify_quorum_state_checkpoint`, `verify_state_checkpoint_progression`, `verify_snapshot_against_state_checkpoint`).
- `replay`: domain-separated idempotency fingerprinting and Go service command payload fingerprints.
- `rollback`: read-only verification of Go's signed backup rollback anchor v1 (`circula-rollback-anchor-v1\n`) against authenticated v2 manifests (`verify_anchored_manifest`).

## Cross-artifact verification, state commitments & SA-13

- **SA-13 (`AuditVerifyOptions`)**: `verify_audit_chain` always fails closed when a non-empty chain lacks a matching `audit_heads` record. Use `verify_audit_chain_with_options` with `AuditVerifyOptions { legacy_audit_without_head: true }` *only* for pre-migration-0002 (schema v1) databases lacking `audit_heads`; full per-event chain checks remain active.
- **Anchor vs. live audit chains (`verify_anchor_against_chains`)**: authenticate the anchor's HMAC first via `verify_anchor` / `verify_anchor_json`, derive the live DB identity via `anchor_db_id_from_events`, then verify database identity, scope homogeneity, per-event chain integrity, and anchored sequence/hash bindings across platform and network scopes (allowing post-anchor growth).
- **Checkpoint vs. live audit chain (`verify_checkpoint_against_audit_chain` / `verify_quorum_checkpoint_against_audit_chain`)**: enforces Ed25519 signature or M-of-N quorum authentication *first* (CPS-013 §6.4(1)), then validates payload invariants, scope homogeneity, fail-closed `audit_heads` chain verification, `live_ledger_seq >= payload.ledger_seq`, and exact hash equality at `payload.audit_seq`.
- **State commitments & RFC 6962 Merkle proofs (`merkle` / `commitment`)**: binds `DomainContext` (`protocol_version`, `instance_id`, `network_id`), contiguous sequences, exact `i128` zero-sum conservation (`±2^62` account bounds), and domain-separated account/entry/audit Merkle roots under `circula.state.commitment.v1\n`, `circula.ledger.transition.v1\n`, and `circula.state.checkpoint.v1\n` with strict RFC 8032 Ed25519 single-signer and M-of-N quorum verification.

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
