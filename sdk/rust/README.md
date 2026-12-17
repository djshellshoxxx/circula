# Circula Rust SDK (`sdk/rust`)

Portable, `#![no_std]` (`alloc`), `#![forbid(unsafe_code)]`, zero-floating-point Rust implementation of the Circula protocol core and economics engine, byte-for-byte compatible with the reference Go implementation and CPS conformance vectors under `docs/protocols/`.

## Workspace Crates

| Crate | CPS Coverage | Highlights |
|---|---|---|
| `circula-core` | CPS-001, CPS-002, CPS-003, CPS-004 | `version` (`ProtocolVersion`, wire negotiation, capability flags), `money` (exact `i64` parsing/formatting, `add_checked`, `add_bounded`, `sum_saturating`), `state` (transaction/member/account/dispute state machines), `capacity` (effective limit, reservations, posting guards), and `ledger` (deterministic in-memory mutual-credit `LedgerKernel` with atomic posting, LED-4 idempotency, partial/full reversals, and `verify_ledger`). |
| `circula-econ` | CPS-006, CPS-007, 2026-12-16 Activity Weighting | `controller` (adaptive weight controller + byte-identical `econ.input.v2` SHA-256 `input_hash`), `reward` (exact `i128` floor calculation and `member -> category -> budget` cap precedence), `budget` (`reserve`, `settle`, `release`), and `activity` (ordinal activity weighting). |

## Design Guarantees

- **`#![forbid(unsafe_code)]`** and **`#![warn(missing_docs)]`** enforced on every crate.
- **`#![no_std]` + `alloc`** supported when default `std` feature is disabled (`--no-default-features`).
- **WASM ready**: compiles cleanly for `wasm32-unknown-unknown`.
- **Exact integer arithmetic**: zero floating-point types or operations in any financial or economic calculation.
- **Audited, minimal runtime dependencies**: only `serde` and `sha2` (MIT / Apache-2.0).

## Verification Commands

Run inside `sdk/rust`:

```bash
cargo fmt --all -- --check
cargo clippy --workspace --all-targets -- -D warnings
cargo test --workspace
cargo check -p circula-core --no-default-features
cargo check -p circula-econ --no-default-features
cargo check --workspace --target wasm32-unknown-unknown
```
