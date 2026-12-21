# circula-wasm

Deterministic WebAssembly (`wasm32-unknown-unknown`) JSON evaluator for Circula protocol checks. Input and output are JSON. The module has no host imports.

## Protocol coverage

Implements CPS-001 through CPS-007, CPS-011, CPS-012, CPS-013, OPS-017 and the checkpoint verifiers. Includes `verify_anchor_v2` and `inspect_circbk1_header`.

## Exports

Linear-memory C-ABI in `src/ffi.rs`:

- `circula_alloc`
- `circula_dealloc`
- `circula_eval_json`
- `circula_last_len`

## Build

```sh
cargo build --locked --release --target wasm32-unknown-unknown -p circula-wasm
node crates/circula-wasm/tests/wasm_node_smoke.mjs
```

## Dependency

```toml
[dependencies]
circula-wasm = { path = "../circula/sdk/rust/crates/circula-wasm" }
```

## Features

None.

## Trust and safety

- Evaluation logic in `src/eval.rs` is `#![forbid(unsafe_code)]`.
- The only `unsafe` is the 4-function pointer bridge in `src/ffi.rs`. Each block has a `// SAFETY:` comment.
- Uses zero floating-point arithmetic in protocol evaluation.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
