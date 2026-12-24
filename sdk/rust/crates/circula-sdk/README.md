# circula-sdk

One crate to depend on for Circula application code. It re-exports the other SDK crates as modules and adds no protocol behaviour of its own, so every type is the same type you would get from the underlying crate.

## Modules

| Module | Re-exports | Needs |
|---|---|---|
| `circula_sdk::protocol` | `circula-core`: exact integer money, versioning, state machines, capacity checks, `LedgerKernel` | always on |
| `circula_sdk::econ` | `circula-econ`: controller, reward and budget math, signal preflight, activity weighting | always on |
| `circula_sdk::crypto` | `circula-crypto`: audit chain, manifests, anchors, backups, checkpoints, replay fingerprints | always on |
| `circula_sdk::verify` | `circula-verify`: offline verifier library and report types | feature `verify` |
| `circula_sdk::client` | `circula-client`: typed `/api/v1` client | feature `client` |

Whole crates are re-exported, so new public items in those crates show up here without a change to this one. `circula_sdk::prelude` is a short list of the most used `protocol` items (money parse and format, `ProtocolVersion`, the ledger kernel and its request types, error types). Anything else stays behind its module path.

`circula_sdk::SDK_VERSION` is this crate's package version. `circula_sdk::PROTOCOL_VERSION` and `circula_sdk::SUPPORTED_PROTOCOL_VERSIONS` are read from `circula_core::version::CURRENT_PROTOCOL_VERSION`. Core defines no minimum supported version, so use `protocol::version::negotiate_version` to check a peer.

## Feature matrix

| Feature | Default | Effect |
|---|---|---|
| `std` | yes | Forwards `std` to core, econ and crypto. Adds `std::error::Error` impls. |
| `argon2` | no | Forwards to `circula-crypto/argon2` for passphrase-derived backup containers. |
| `verify` | no | Adds `verify`. Implies `std`. |
| `client` | no | Adds `client`. Implies `std`. |

| Build | Modules |
|---|---|
| default | `protocol`, `econ`, `crypto` |
| `--no-default-features` | `protocol`, `econ`, `crypto` |
| `--features verify` | adds `verify` |
| `--features client` | adds `client` |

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

With `default-features = false` the crate is `#![no_std]` and uses `alloc` only. It then exposes `protocol`, `econ` and `crypto`. `verify` and `client` need `std`, so enabling either one turns `std` back on. Without `std` the error types do not implement `std::error::Error`.

```toml
circula-sdk = { path = "../circula/sdk/rust/crates/circula-sdk", default-features = false }
```

## Examples

Run these from `sdk/rust`. They use synthetic data only and need `std`.

```sh
cargo run --locked -p circula-sdk --example audit_chain_verify
cargo run --locked -p circula-sdk --example ledger_transfer
cargo run --locked -p circula-sdk --example money_roundtrip
```

- `audit_chain_verify`: builds a small audit chain, verifies it offline with `circula-crypto`, then shows the findings for an edited event and a truncated tail.
- `ledger_transfer`: a mutual-credit propose and accept on `LedgerKernel`, idempotent replay, and ledger verification.
- `money_roundtrip`: exact `i64` minor-unit parsing and formatting, rejection codes and overflow-safe helpers.

## Minimum Rust version

Rust 1.85, set through `rust-version`. This crate always depends on `circula-crypto`, and the locked graph pulls `zeroize` 1.9.2, which needs 1.85. Only `circula-core` and `circula-econ` on their own support 1.81, so depend on those directly if you need the older toolchain. The workspace test dependencies include `proptest`, which needs 1.88, but this crate does not use it. Use current stable for CI. The declared minimum has not been exercised against an older toolchain for this crate.

## Stability

Pre-1.0. Consume it as a path dependency from a checkout. No registry publication is assumed. The module names and feature names above are the facade contract. What each module contains follows the underlying crate, so check that crate's README for its own guarantees and for which CPS contracts it implements.

## Trust and safety

- `#![forbid(unsafe_code)]`.
- No cryptography or arithmetic lives here. Everything delegates to the re-exported crates.

## License

AGPL-3.0-only, the same as the repository.
