# circula-econ

Portable `no_std` + `alloc` exact-integer economics engine: adaptive weight controller, reward and budget arithmetic, SEC-026 signal preflight, and activity weighting.

## Protocol coverage

Implements CPS-005, CPS-006, CPS-007 and CPS-010.

## Modules

- `controller`: adaptive weight controller with exact EWMA, deadband, step cap, warmup and guardrails. Produces the byte-identical `econ.input.v2` SHA-256 `input_hash`.
- `reward`: exact `i128` floor reward calculation. Cap precedence is `member` -> `category` -> `budget`.
- `budget`: period incentive budget state machine (`reserve`, `settle`, `release`).
- `signal`: SEC-026 velocity and reciprocal review prompts.
- `activity`: owner-directed activity weighting (2026-12-16).

## Features

- `std` (default): enables `serde/std` and `sha2/std`.
- Build without `std` with `--no-default-features`.

## Dependency

```toml
[dependencies]
circula-econ = { path = "../circula/sdk/rust/crates/circula-econ", default-features = false }
```

## Trust and safety

- `#![forbid(unsafe_code)]`.
- No floating-point arithmetic anywhere in the crate.
- Economic policy values are inputs. The crate does not define them.

## Minimum Rust version

Rust 1.81.

## License

AGPL-3.0-only.
