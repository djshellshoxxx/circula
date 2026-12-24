# circula-wasm

Deterministic WebAssembly (`wasm32-unknown-unknown`) JSON evaluator for Circula protocol checks. Input and output are JSON. The module has no host imports.

## Protocol coverage

Implements CPS-001, CPS-003, CPS-004, CPS-005, CPS-006, CPS-007 (reward math), CPS-011, CPS-012, CPS-013, CPS-014, CPS-015, OPS-017 and the checkpoint verifiers. Includes `verify_anchor_v2` and `inspect_circbk1_header`.

Not exposed: the CPS-002 ledger kernel, CPS-007 budget accounting, CPS-010 activity signals, CPS-016 settlement atomicity and CPS-017 version negotiation.

## Preflight operations

`dual_control_preflight`, `dispute_preflight`, `export_preflight` and `network_access_preflight` evaluate trusted facts and never write. A refusal is `ok: false` with the stable domain code in `error.code`, so a caller that checks only `ok` fails closed. Every fact is required and unknown fields are rejected.

- `export_preflight` (CPS-014) takes `operation` (`create` or `download`), `scope`, `facts` and, for `create` only, `format`, `snapshot` (`null` reuses `facts`), `hour_limit` and `prior_exports`. An allowed result carries `result`, `audited` and `projection`. A snapshot refusal after a committed admission sets `error.field` to `snapshot` and `error.detail` to `audited`. Both checks bind one fixed identity, so a principal change between them is refused.
- `network_access_preflight` (CPS-015) takes `scopes`, `must_change_password`, `binding` (`"any"` or `{"only": "<network id>"}`), `network`, `required` and `member`. An allowed result is `{"result": "continue"}`.

## Integer inputs

Signed and unsigned 64-bit integer fields accept a JSON integer or a canonical decimal string: digits only, an optional leading `-` for signed fields, no `+`, no leading zeros and no `-0`. `"+5"`, `"007"` and `"-0"` are rejected with `invalid_request`, matching the `signed` profile of `minor-unit-vectors.json`. Preflight monetary strings follow the same rule and must also be non-negative.

## Errors

A failure is `{"ok": false, "error": {"code": ..., "message": ...}}`. A request that does not parse or match an operation returns code `invalid_request` with a fixed message, plus a line and column for malformed JSON. The message never quotes the request, so a key or private text sent in the wrong field or type is not echoed into a host log. Messages for `unsupported_format`, `unknown_signer`, `signer_id_mismatch` and `duplicate_network` still quote the caller-supplied manifest format or signer and network identifiers.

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
- Pass HMAC keys as `key_hex` where you can. The module scrubs the key buffers it owns, but it does not promise that no copy remains in linear memory: a `key_utf8` containing JSON escape sequences is decoded through a parser buffer that is freed without scrubbing. Treat the page that hosts the module as able to read freed memory.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
