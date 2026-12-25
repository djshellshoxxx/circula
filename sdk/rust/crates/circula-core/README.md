# circula-core

Portable `no_std` + `alloc` core of the Circula protocol: exact integer money, protocol versioning, transaction/member/account/dispute state machines, capacity checks, governance/access preflight guards, and a deterministic in-memory mutual-credit ledger kernel.

## Protocol coverage

Implements CPS-001, CPS-002, CPS-003, CPS-004, CPS-011, CPS-012, CPS-014 and CPS-015.

## Modules

- `money`: exact `i64` minor-unit parsing, formatting, and overflow-safe arithmetic (CPS-001).
- `ledger`: deterministic in-memory mutual-credit ledger kernel and invariant verification (CPS-002).
- `state`: transaction, dispute, and member/account state machines (CPS-003).
- `capacity`: effective credit limit, reservation projection, and posting guard checks (CPS-004).
- `version`: semantic protocol version parsing and peer capability negotiation.
- `dual_control`: adjustment routing and approver independence preflight guards (CPS-011).
- `dispute`: dispute resolution and re-review decision guards (CPS-012).
- `export`: service-layer export admission, snapshot reauthorization, and row projections (CPS-014).
- `network_access`: scope, credential-binding, and tenant-visibility preflight (CPS-015).

## Features

- `std` (default): enables `serde/std` and `sha2/std`, and provides `std::error::Error` for `LedgerError`.
- Build without `std` with `--no-default-features`. The crate then uses `alloc` only; protocol error types (`MoneyError`, `VersionError`, `StateError`, `CapacityError`, `dual_control::InvalidAmount`, `dispute::DecisionError`, `export::ExportError`, and `network_access::Refusal`) implement `core::error::Error` unconditionally (Rust 1.81+).

## Dependency

```toml
[dependencies]
circula-core = { path = "../circula/sdk/rust/crates/circula-core", default-features = false }
```

## Usage

```rust
use circula_core::{format_amount, parse_amount};

let minor = parse_amount("12.34", 2).expect("valid amount");
assert_eq!(minor, 1234);
assert_eq!(format_amount(minor, 2), "12.34");
```

## Trust and safety

- `#![forbid(unsafe_code)]`.
- No floating-point types or operations in money, capacity or ledger calculations.
- The ledger kernel is in-memory only. It has no durable storage and no independent audit-chain verification. The caller supplies live authorization, audit and storage through an adapter.

## Minimum Rust version

Rust 1.81.

## License

AGPL-3.0-only.
