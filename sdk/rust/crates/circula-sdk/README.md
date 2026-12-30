# circula-sdk

One crate to depend on for Circula application code. It re-exports the other SDK crates as modules (preserving original types unchanged) and provides the `#![no_std]` + `alloc` `offline` verification bundle that composes CPS-002 ledger snapshot invariants, CPS-013 audit chains, LED-6 settlement audit coupling, off-host HMAC anchors, and Ed25519 checkpoints into one structured report.

## Modules

| Module | Re-exports / Role | Needs |
|---|---|---|
| `circula_sdk::protocol` | `circula-core` (CPS-001..004, CPS-011, CPS-012, CPS-014, CPS-015): exact integer money, versioning, state machines, capacity checks, governance/access preflight guards, `LedgerKernel` | always on |
| `circula_sdk::econ` | `circula-econ` (CPS-005..007, CPS-010): controller, reward and budget math, signal preflight, activity weighting | always on |
| `circula_sdk::crypto` | `circula-crypto` (CPS-013 and related): audit chain, manifests, anchors, backups, checkpoints, rollback verification, replay fingerprints | always on |
| `circula_sdk::offline` | Unified `no_std` + `alloc` offline ledger + audit + LED-6 + anchor + checkpoint verification bundle (`verify_offline_bundle`, `GuaranteeLevel`) | always on |
| `circula_sdk::verify` | `circula-verify`: offline verifier library and report types | feature `verify` |
| `circula_sdk::client` | `circula-client` (CPS-017): typed `/api/v1` client | feature `client` |

Whole crates are re-exported, so new public items in those crates show up here without a change to this one. `circula_sdk::prelude` is a short list of the most used `protocol` items (money parse and format, `ProtocolVersion`, the ledger kernel and its request types, error types). Anything else stays behind its module path.

`circula_sdk::SDK_VERSION` is this crate's package version. `circula_sdk::PROTOCOL_VERSION` and `circula_sdk::SUPPORTED_PROTOCOL_VERSIONS` are read from `circula_core::version::CURRENT_PROTOCOL_VERSION`. Core defines no minimum supported version, so use `protocol::version::negotiate_version` to check a peer.

## Feature matrix

| Feature | Default | Effect |
|---|---|---|
| `std` | yes | Enables streaming `std::io::Read` backup verifiers in `circula-crypto` and forwards `std` to `serde`, `sha2`, `hex`, and `serde_json`. |
| `argon2` | no | Forwards to `circula-crypto/argon2` for passphrase-derived `CIRCBK1` backup containers. |
| `verify` | no | Adds `verify`. Implies `std`. |
| `client` | no | Adds `client`. Implies `std`. |

| Build | Modules / Capabilities | Verified Targets |
|---|---|---|
| default (`std`) | `protocol`, `econ`, `crypto`, `offline` + streaming backup verifiers | host |
| `--no-default-features` | `no_std` + `alloc` (`protocol`, `econ`, `crypto`, `offline`) | `wasm32-unknown-unknown`, `aarch64-unknown-linux-gnu`, `x86_64-pc-windows-gnu`, `aarch64-apple-darwin` |
| `--features argon2` | adds Argon2id passphrase KDF in `crypto::backup` | host |
| `--features verify` | adds `verify` (implies `std`) | host |
| `--features client` | adds `client` (implies `std`) | host |
| `--all-features` | `std`, `argon2`, `verify`, `client` | host |

## Dependency

For a sibling checkout named `circula`, add one line to your manifest.

```toml
[dependencies]
circula-sdk = { path = "../circula/sdk/rust/crates/circula-sdk" }
# With the offline verifier and the API client:
# circula-sdk = { path = "../circula/sdk/rust/crates/circula-sdk", features = ["verify", "client"] }
```

Keep the workspace manifests together, because the path crates resolve their dependencies through the workspace.

```rust
use circula_sdk::prelude::*;

assert_eq!(parse_amount("12.34", 2), Ok(1234));
assert_eq!(format_amount(1234, 2), "12.34");
```

## no_std

With `default-features = false` the crate is `#![no_std]` and uses `alloc` only. It exposes `protocol`, `econ`, `crypto`, and `offline`. Error types across `protocol` (including `LedgerError` and `snapshot::SnapshotError`), `econ`, and `crypto` implement `core::error::Error` unconditionally. Disabling `std` omits streaming `std::io::Read` backup verifiers and `std` crate back ends. `verify` and `client` require `std`, so enabling either turns `std` back on.

```toml
circula-sdk = { path = "../circula/sdk/rust/crates/circula-sdk", default-features = false }
```

## Examples

Run these from `sdk/rust`. They use synthetic data only and need `std`.

```sh
cargo run --locked -p circula-sdk --example audit_chain_verify
cargo run --locked -p circula-sdk --example checkpoint_quorum_rollback
cargo run --locked -p circula-sdk --example econ_controller_reward
cargo run --locked -p circula-sdk --example encrypted_backup_roundtrip
cargo run --locked -p circula-sdk --example ledger_transfer
cargo run --locked -p circula-sdk --example money_roundtrip
cargo run --locked -p circula-sdk --example preflight_guards
cargo run --locked -p circula-sdk --example snapshot_audit_bundle
```

- `audit_chain_verify`: builds a small audit chain, verifies it offline with `circula-crypto`, then shows the findings for an edited event and a truncated tail.
- `checkpoint_quorum_rollback`: signs and verifies 2-of-3 Ed25519 quorum checkpoints, checks monotonic progression, and demonstrates rollback and equivocation detection.
- `econ_controller_reward`: runs the adaptive controller step and `econ.input.v2` hash, checks reward cap precedence (`member -> category -> budget`), exercises `Budget` transitions, and scores member activity.
- `encrypted_backup_roundtrip`: encrypts a `CIRCBK1` HKDF backup container, inspects its header, verifies its digest, decrypts it, signs and verifies a v2 manifest, and runs `verify_anchored_manifest` rollback and equivocation checks.
- `ledger_transfer`: a mutual-credit propose and accept on `LedgerKernel`, idempotent replay, and ledger verification.
- `money_roundtrip`: exact `i64` minor-unit parsing and formatting, rejection codes and overflow-safe helpers.
- `preflight_guards`: exercises capacity, dual-control adjustment routing, dispute decision planning, export admission and snapshot reauthorization, network access preflight, and SEC-026 activity signal preflight.
- `snapshot_audit_bundle`: runs `offline::verify_offline_bundle` across all five `GuaranteeLevel` verdicts (`self_consistent_only`, `hmac_anchored`, `externally_checkpointed`, `quorum_attested`, and `failed`), including LED-6 settlement audit coupling and D2 unauthenticated-anchor non-promotion.

## Minimum Rust version

Rust 1.85, set through `rust-version`. This crate always depends on `circula-crypto`, and the locked graph pulls `zeroize` 1.9.2, which needs 1.85. Only `circula-core` and `circula-econ` on their own support 1.81, so depend on those directly if you need the older toolchain. The workspace test dependencies include `proptest`, which needs 1.88, but this crate does not use it. Use current stable for CI.

## Stability

Pre-1.0. Consume it as a path dependency from a checkout. No registry publication is assumed. The module names and feature names above are the facade contract. What each module contains follows the underlying crate, so check that crate's README for its own guarantees and for which CPS contracts it implements.

## Trust and safety

- `#![forbid(unsafe_code)]`.
- No custom cryptography or floating-point arithmetic lives here. `offline::verify_offline_bundle` composes `circula-core::snapshot::verify_snapshot` and `circula-crypto` verifiers unchanged.

## License

AGPL-3.0-only, the same as the repository.
