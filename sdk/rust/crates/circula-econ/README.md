# circula-econ

Portable `no_std` + `alloc` exact-integer economics engine: adaptive weight controller, reward and budget arithmetic, SEC-026 signal preflight, and activity weighting.

## Protocol coverage

Implements CPS-005, CPS-006, CPS-007 and CPS-010.

## Modules

- `controller`: adaptive weight controller with exact EWMA, deadband, step cap, warmup and guardrails. Produces the byte-identical `econ.input.v2` SHA-256 `input_hash` (CPS-006).
- `reward`: exact `i128` floor reward calculation. Cap precedence is `member` -> `category` -> `budget` (CPS-007).
- `budget`: period incentive budget state machine (`reserve`, `settle`, `release`) (CPS-007).
- `signal`: SEC-026 velocity and reciprocal review prompts (CPS-010).
- `activity`: owner-directed activity weighting (CPS-005, 2026-12-16).

## Features

- `std` (default): enables `serde/std` and `sha2/std`.
- Build without `std` with `--no-default-features`. The crate then uses `alloc` only, and all error types (`ControllerError`, `RewardError`, `BudgetError`, `signal::Error`, `ActivityPolicyError`, and `ActivityError`) implement `core::error::Error` unconditionally (Rust 1.81+).

## Dependency

```toml
[dependencies]
circula-econ = { path = "../circula/sdk/rust/crates/circula-econ", default-features = false }
```

## Usage

```rust
use circula_econ::{compute_reward, Binding, Budget, RewardInput};

let reward = compute_reward(RewardInput {
    base: 1_000,
    weight_bp: 11_000,
    privacy_bp: 10_000,
    quality_bp: 10_000,
    member_remaining: 5_000,
    category_remaining: 5_000,
    budget_remaining: 800,
})
.expect("valid reward input");
assert_eq!(reward.uncapped, 1_100);
assert_eq!(reward.amount, 800);
assert_eq!(reward.binding, Binding::Budget);

let mut budget = Budget::new(1_000);
budget.reserve(reward.amount).expect("within budget");
budget.settle(reward.amount).expect("committed");
assert_eq!(budget.remaining(), 200);
```

## Trust and safety

- `#![forbid(unsafe_code)]`.
- No floating-point arithmetic anywhere in the crate.
- Economic policy values are inputs. The crate does not define them.

## Minimum Rust version

Rust 1.81.

## License

AGPL-3.0-only.
