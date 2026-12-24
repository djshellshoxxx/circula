# circula-conformance

Machine-readable CPS conformance runner for the Circula Rust SDK. Verifies the normative vector files in `docs/protocols/` against `circula-core`, `circula-econ` and `circula-crypto`.

## Coverage

- `interface-contract.json`: version `1.0.0` and 90 pinned SHA-256 digests
- `money-model.json`, `transaction-model.json`, `capacity-model.json`
- `controller-vectors.json`, `controller-multicategory-vectors.json`
- `reward-vectors.json`, `reward-boundary-vectors.json`, `budget-traces.json`
- `audit-chain-vectors.json`, `activity-vectors.json`, `acceptance-vectors.json`
- `mutual-credit-vectors.json`
- `minor-unit-vectors.json`, `dispute-vectors.json`, `dual-control-vectors.json`
- `export-vectors.json`, `network-scope-vectors.json`, `signal-vectors.json`
- `settlement-compatibility-vectors.json`, `atomicity-vectors.json`

## Run

```sh
cargo run --locked -p circula-conformance -- --protocols-dir ../../docs/protocols
```

The binary writes JSON to stdout and exits non-zero on any mismatch.

## Dependency

Test-only use. Add it as a dev-dependency by path:

```toml
[dev-dependencies]
circula-conformance = { path = "../circula/sdk/rust/crates/circula-conformance" }
```

## Features

None. The crate uses `std`.

## Trust and safety

- `#![forbid(unsafe_code)]`.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
