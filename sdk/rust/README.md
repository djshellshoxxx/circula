# Circula Rust SDK (`sdk/rust`)

Portable, deterministic, zero-floating-point Rust implementation of the Circula Protocol Specification (CPS), byte-for-byte compatible with the reference Go implementation and every machine-readable conformance vector under `docs/protocols/`.

## Workspace Crates

| Crate | CPS Coverage | `no_std` + `alloc` | Highlights |
|---|---|---|---|
| `circula-core` | CPS-001, CPS-002, CPS-003, CPS-004 | Yes | `version` (`ProtocolVersion`, wire negotiation, capability flags), `money` (exact `i64` parsing/formatting, `add_checked`, `add_bounded`, `sum_saturating`), `state` (transaction/member/account/dispute state machines), `capacity` (effective limit, reservations, posting guards), and `ledger` (deterministic in-memory mutual-credit `LedgerKernel` with guarded acceptance, atomic posting, LED-4 idempotency, partial/full reversals, `balance_at` and historical LED-5 debit witnesses checked by `verify_ledger`). |
| `circula-econ` | CPS-005, CPS-006, CPS-007 | Yes | `controller` (adaptive weight controller + byte-identical `econ.input.v2` SHA-256 `input_hash`), `reward` (exact `i128` floor calculation and `member -> category -> budget` cap precedence), `budget` (`reserve`, `settle`, `release`), and `activity` (2026-12-16 owner-directed activity weighting). |
| `circula-crypto` | CPS-013, OPS-017, SEC-028, CRYPTO-02 | Yes | `secret` (`ZeroizeOnDrop` & redacted `Debug` wrappers, constant-time equality via `subtle`), `audit` (canonical `0x1f`-delimited SHA-256 audit hashing and chain verification), `manifest` (constant-time v2/v1 HMAC-SHA256 backup manifest MACs), `anchor` (`audit-anchor` v2/v1 canonical JSON HMAC-SHA256 signing & verification), `backup` (`CIRCBK1` 36-byte header, HKDF-SHA256, chunked AES-256-GCM encryption/decryption/verification), `checkpoint` (domain-separated strict Ed25519 signing/verification, monotonic rollback detection, M-of-N quorum verification), and `replay` (domain-separated idempotency fingerprinting). |
| `circula-verify` | CPS-013, OPS-017, SEC-028, Checkpoints | `std` lib + CLI | Offline verifier library and zero-dependency CLI supporting `verify-manifest`, `verify-backup`, `verify-anchor`, `verify-checkpoint` (single + M-of-N quorum + rollback/equivocation), and `verify-audit-chain`, emitting deterministic JSON reports. |
| `circula-client` | CPS-017 (`/api/v1`) | `std` lib | Transport-agnostic typed `/api/v1` client SDK enforcing strict `i64` minor-unit wire strings, RFC 9457 `ProblemDetails` across all canonical error codes, `Idempotency-Key`, strong `If-Match` ETags, cursor pagination, `BearerToken` zeroization, RFC 6901 pointer escaping, and a bounded loopback HTTP/1.1 transport. |
| `circula-wasm` | CPS-001..007, CPS-013, OPS-017, Checkpoints | `wasm32-unknown-unknown` (`cdylib` + `rlib`) | Pure JSON-in / JSON-out deterministic protocol evaluators (`src/eval.rs`, `#![forbid(unsafe_code)]`) including `verify_anchor_v2` and `inspect_circbk1_header`, exported via a minimal, zero-host-import linear-memory C-ABI (`circula_alloc`, `circula_dealloc`, `circula_eval_json`, `circula_last_len` in `src/ffi.rs`) with a Node.js `WebAssembly.instantiate` runtime smoke test (`tests/wasm_node_smoke.mjs`). |
| `circula-conformance` | All normative `docs/protocols/*.json` suites | `std` CLI + test harness | Verifies `interface-contract.json` (`1.0.0` + all 70 pinned SHA-256 digests), `money-model.json`, `transaction-model.json`, `capacity-model.json`, `controller-vectors.json`, `controller-multicategory-vectors.json`, `reward-vectors.json`, `reward-boundary-vectors.json`, `budget-traces.json`, `audit-chain-vectors.json`, `activity-vectors.json`, `acceptance-vectors.json`, and `mutual-credit-vectors.json` (scenarios + ledger snapshots via `LedgerKernel`). Outputs machine-readable JSON on stdout and exits non-zero on any mismatch. |

## Design & Security Guarantees

- **Strict memory safety**: `#![forbid(unsafe_code)]` and `#![warn(missing_docs)]` enforced across `circula-core`, `circula-econ`, `circula-crypto`, `circula-verify`, `circula-client`, `circula-conformance`, and all protocol evaluation logic in `circula-wasm::eval`. Only the 4-function linear-memory pointer bridge in `circula-wasm::ffi` uses `unsafe`, with explicit `// SAFETY:` invariants on every block.
- **`#![no_std]` + `alloc` portability**: `circula-core`, `circula-econ`, and `circula-crypto` compile cleanly with `--no-default-features` (Rust MSRV `1.81`).
- **WebAssembly (`wasm32-unknown-unknown`)**: `circula-wasm` builds as a self-contained `cdylib` requiring zero external host imports and is verified directly in Node.js via `WebAssembly.instantiate`.
- **Exact integer arithmetic**: zero floating-point types or operations in any financial, capacity, or economic calculation.
- **Constant-time & zeroizing cryptography**: secret containers zeroize on drop and redact `Debug`; MAC/digest comparisons use `subtle::ConstantTimeEq`; Ed25519 signatures use `ed25519-dalek` strict verification (`verify_strict`).

### Ledger adapter responsibilities

Each `LedgerKernel` represents one network with one immutable policy. Use `with_idempotency_ttl(config, 604_800_000)` for the seven-day service window with trusted millisecond timestamps. The default constructor keeps keys indefinitely. Acceptance fingerprints use the CPS-002 JSON TxID payload. Proposal and reversal fingerprints are local to the kernel. Use `circula_crypto::replay::ServicePayload::fingerprint` for Go service records and scope them separately by network, actor, operation and key. For joined store rows use `reserved_outgoing_sql`, which excludes null expiries. Kernel proposals without expiry remain live indefinitely. The adapter must bind authenticated member identities to accounts and restrict member trades to non-system accounts. System transfers in the vectors exercise low-level capacity rules.

Supply live membership, scope, terms and network checks from a trusted adapter to `accept_transfer_guarded`. Stage its audit callback and ledger changes in one serialized write unit. Discard the staged kernel on storage failure. The low-level `accept_transfer` assumes external authorization and audit coupling. The kernel has no durable storage, legacy debit importer or independent audit chain verification.

### Signed encrypted backups

Verify the manifest, encrypted file, and an independently retained signed Go rollback anchor together. Supply the encryption secret and the backup signing key in separate files. On Unix, set both files to mode `0600`. The verifier rejects any group or other permissions on secret files.

```bash
cargo run --locked -p circula-verify -- verify-backup --file snapshot.db.enc \
  --key-file encryption.key --manifest snapshot.db.enc.manifest.json \
  --manifest-key-file signing.key --rollback-anchor trusted/circula-rollback-anchor.json
```

`verify_signed_backup_bytes` checks the signed manifest, cipher, both lengths and SHA-256 digests, and every CIRCBK1 chunk tag. It accepts legacy v1 manifests only with zero sequence. `verify_anchored_backup_bytes` additionally requires v2, authenticates the anchor and rejects earlier timestamps, lower sequences and conflicting snapshots at one sequence. There is no override. Protect the latest anchor separately because rolling back both files and their anchor together defeats this comparison. Without `--rollback-anchor`, the signed-pair report records `rollback_checked: false`. Omitting both manifest options retains container-only verification.

This check reads no database rows and performs no restore. SQLite integrity, ledger revalidation and recovery authorization remain separate. The CLI limits encrypted inputs to 512 MiB. Passphrase-derived containers require the `circula-crypto/argon2` feature.

## License & Audited Dependency Policy

- **Product license**: `AGPL-3.0-only` (matching the repository root `LICENSE` and `LICENSING.md`).
- **Audited runtime dependencies**: workspace runtime crates depend exclusively on minimal, audited crates (`serde`, `serde_json`, `sha2`, `hmac`, `hex`, `subtle`, `zeroize`, `ed25519-dalek`) whose entire runtime dependency closure uses only allowlisted licenses (`MIT`, `Apache-2.0`, `BSD-3-Clause`, matching `docs/legal/license-allowlist.txt`).
- **Build-time proc-macro dependency note**: the compile-time proc-macro helper `unicode-ident` (pulled transitively by `syn` for `serde_derive` / `zeroize_derive`) carries `(MIT OR Apache-2.0) AND Unicode-3.0`. It runs strictly at build time during macro expansion and contributes zero bytes to compiled runtime libraries or WebAssembly artifacts; noted here for transparent owner/license review (`docs/legal/license-allowlist.txt` is unchanged).

## Verification & Conformance Commands

Run inside `sdk/rust`:

```bash
cargo fmt --all -- --check
cargo clippy --locked --workspace --all-targets -- -D warnings
cargo test --locked --workspace
cargo check --locked -p circula-core -p circula-econ -p circula-crypto --no-default-features
cargo run --locked -p circula-conformance -- --protocols-dir ../../docs/protocols
cargo build --locked --release --target wasm32-unknown-unknown -p circula-wasm
node crates/circula-wasm/tests/wasm_node_smoke.mjs
```

Or run the full cross-language (Python + Node.js + Go + Rust + WASM) conformance runner from the repository root:

```bash
bash scripts/run-protocol-conformance.sh --with-rust
```
