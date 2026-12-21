# circula-core

Portable `no_std` + `alloc` core of the Circula protocol: exact integer money, protocol versioning, transaction/member/account/dispute state machines, capacity checks, and a deterministic in-memory mutual-credit ledger kernel.

## Protocol coverage

Implements CPS-001, CPS-002, CPS-003, CPS-004, CPS-011, CPS-012, CPS-014 and CPS-015.

## Features

- `std` (default): enables `serde/std` and `sha2/std`.
- Build without `std` with `--no-default-features`. The crate then uses `alloc` only.

## Dependency

```toml
[dependencies]
circula-core = { path = "../circula/sdk/rust/crates/circula-core", default-features = false }
```

## Usage

```rust
use circula_core::parse_amount;

assert_eq!(parse_amount("12.34", 2), Ok(1234));
```

## Trust and safety

- `#![forbid(unsafe_code)]`.
- No floating-point types or operations in money, capacity or ledger calculations.
- The ledger kernel is in-memory only. It has no durable storage and no independent audit-chain verification. The caller supplies live authorization, audit and storage through an adapter.

## Minimum Rust version

Rust 1.81.

## License

AGPL-3.0-only.
