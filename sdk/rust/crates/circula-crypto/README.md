# circula-crypto

Portable `no_std` + `alloc` cryptographic primitives for Circula: secret wrappers, audit-chain hashing, backup manifest MACs, `audit-anchor` signing, `CIRCBK1` encrypted backups, Ed25519 checkpoints with M-of-N quorum, and replay fingerprints.

## Protocol coverage

Implements CPS-013, OPS-017, SEC-028 and CRYPTO-02.

## Modules

- `secret`: `ZeroizeOnDrop` wrappers with redacted `Debug`, and constant-time equality.
- `audit`: canonical `0x1f`-delimited SHA-256 audit hashing and chain verification.
- `manifest`: v2/v1 HMAC-SHA256 backup manifest MACs.
- `anchor`: `audit-anchor` v2 (and v1 verify-only) canonical JSON HMAC-SHA256.
- `backup`: `CIRCBK1` container with HKDF-SHA256 and chunked AES-256-GCM.
- `checkpoint`: domain-separated strict Ed25519 signing, rollback detection and M-of-N quorum.
- `replay`: domain-separated idempotency fingerprinting.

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
- MAC, digest and fingerprint comparisons use `subtle::ConstantTimeEq`.
- Ed25519 uses `verify_strict`.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
