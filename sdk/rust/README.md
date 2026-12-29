# Circula Rust SDK (`sdk/rust`)

The SDK implements selected Circula Protocol Specification (CPS) contracts in Rust. See the [integration inventory](../../docs/consolidation/COMPLETION-MATRIX.md) for interoperability evidence, unimplemented contracts and owner decisions.

## Workspace Crates

| Crate | CPS Coverage | `no_std` + `alloc` | Highlights |
|---|---|---|---|
| `circula-core` | CPS-001, CPS-002, CPS-003, CPS-004, CPS-011, CPS-012, CPS-014, CPS-015 | Yes | Dual control, dispute, export and network access preflights, `version` (`ProtocolVersion`, wire negotiation, capability flags), `money` (exact `i64` parsing/formatting, `add_checked`, `add_bounded`, `sum_saturating`), `state` (transaction/member/account/dispute state machines), `capacity` (effective limit, reservations, posting guards), `ledger` (deterministic in-memory mutual-credit `LedgerKernel` with `propose_transfer_guarded`/`ProposalGuards`, `accept_transfer_guarded`, keyed `decline_transfer_keyed`/`cancel_transfer_keyed`/`ExitTransferRequest`, atomic posting, LED-4 idempotency, partial/full reversals, `balance_at` and historical LED-5 debit witnesses checked by `verify_ledger`), and `snapshot` (CPS-002 §9.1 offline checks 1–5 via `verify_snapshot` over caller-supplied snapshot rows). |
| `circula-econ` | CPS-005, CPS-006, CPS-007, CPS-010 | Yes | SEC-026 signal preflight, `controller` (adaptive weight controller + byte-identical `econ.input.v2` SHA-256 `input_hash`), `reward` (exact `i128` floor calculation and `member -> category -> budget` cap precedence), `budget` (`reserve`, `settle`, `release`), and `activity` (2026-12-16 owner-directed activity weighting). |
| `circula-crypto` | CPS-013, OPS-017, SEC-028, CRYPTO-02 | Yes | `secret` (`ZeroizeOnDrop` & redacted `Debug` wrappers, constant-time equality via `subtle`), `audit` (canonical `0x1f`-delimited SHA-256 audit hashing and chain verification, including SA-13 `verify_audit_chain_with_options`), `manifest` (constant-time v2/v1 HMAC-SHA256 backup manifest MACs), `rollback` (rollback anchor MAC & freshness verification), `anchor` (`audit-anchor` v2/v1 canonical JSON HMAC-SHA256 signing & verification plus `verify_anchor_against_chains`), `backup` (`CIRCBK1` 36-byte header, HKDF-SHA256, chunked AES-256-GCM encryption/decryption/verification), `checkpoint` (domain-separated strict Ed25519 signing/verification, monotonic rollback detection, M-of-N quorum verification, and audit-chain cross-checks), and `replay` (domain-separated Go-parity idempotency fingerprinting across all `ServicePayload` variants). |
| `circula-verify` | CPS-002 (§9.1), CPS-013, OPS-017, SEC-028, Checkpoints | `std` lib + CLI | Offline verifier library and CLI supporting `verify-manifest`, `verify-backup` (`--manifest-key-file` / `--manifest-key-env`, `--rollback-anchor`), `verify-rollback-anchor`, `verify-anchor` (with optional `--chains`), `verify-checkpoint` (single + M-of-N quorum + rollback/equivocation + optional `--audit-chain` / `--ledger-seq`), `verify-audit-chain` (including SA-13 `--legacy-without-head`), `verify-snapshot` (CPS-002 §9.1 offline ledger snapshot), and `verify-export` (unpacked export packages), emitting deterministic JSON reports. |
| `circula-client` | CPS-017 (`/api/v1`) | `std` lib | Transport-agnostic typed `/api/v1` client SDK enforcing strict `i64` minor-unit wire strings, RFC 9457 `ProblemDetails` across all canonical error codes, `Idempotency-Key`, strong `If-Match` ETags, `Location`/`Deprecation`/`Sunset` headers on `ApiResult<T>`, cursor pagination with a page walker, E13 listing price filters (`min_price_minor`/`max_price_minor`), opt-in bounded retry, in-flight credential zeroization (`BearerToken`, `HttpRequest`, `RequestBuilder`, token/invitation responses), RFC 6901 pointer escaping, and a bounded loopback HTTP/1.1 transport. |
| `circula-sdk` | Facade over core, econ, crypto, optional verify & client | Yes (`default-features = false`) | Single-crate facade re-exporting `protocol` (`circula-core`), `econ` (`circula-econ`), `crypto` (`circula-crypto`), `prelude`, `SDK_VERSION`, `PROTOCOL_VERSION`, and `SUPPORTED_PROTOCOL_VERSIONS`, with opt-in `argon2`, `verify`, and `client` features. |
| `circula-wasm` | CPS-001..007, CPS-011, CPS-012, CPS-013, CPS-014, CPS-015, OPS-017, Checkpoints | `wasm32-unknown-unknown` (`cdylib` + `rlib`) | Pure JSON-in / JSON-out deterministic protocol evaluators (`src/eval.rs`, `#![forbid(unsafe_code)]`) including `export_preflight` (CPS-014), `network_access_preflight` (CPS-015), `verify_anchor_v2`, and `inspect_circbk1_header`, exported via a minimal, zero-host-import linear-memory C-ABI (`circula_alloc`, `circula_dealloc`, `circula_eval_json`, `circula_last_len` in `src/ffi.rs`) with a Node.js `WebAssembly.instantiate` runtime smoke test (`tests/wasm_node_smoke.mjs`). |
| `circula-conformance` | Shared core and audit cases | `std` CLI + test harness | Verifies `interface-contract.json` (`1.0.0` + all 90 pinned SHA-256 digests), `money-model.json`, `transaction-model.json`, `capacity-model.json`, `controller-vectors.json`, `controller-multicategory-vectors.json`, `reward-vectors.json`, `reward-boundary-vectors.json`, `budget-traces.json`, `audit-chain-vectors.json`, `activity-vectors.json`, `acceptance-vectors.json`, and `mutual-credit-vectors.json` (scenarios + ledger snapshots via `LedgerKernel`). Outputs machine-readable JSON on stdout and exits non-zero on any mismatch. |

## Using the crates from a checkout

Keep the workspace manifests together. A downstream project can depend on one crate by relative path. For a sibling checkout named `circula`, add this to its manifest.

```toml
[dependencies]
circula-core = { path = "../circula/sdk/rust/crates/circula-core", default-features = false }
```

```rust
use circula_core::parse_amount;

assert_eq!(parse_amount("12.34", 2), Ok(1234));
```

The locked core and econ libraries support Rust 1.81. The other crates depend on `zeroize` 1.9.2 directly or transitively and require Rust 1.85. The workspace test dependencies include `proptest` requiring 1.88. Use current stable for CI. These are source dependencies. No registry publication is assumed.

From `sdk/rust`, check the locked production dependencies with the corresponding toolchains.

```sh
cargo +1.81.0 check --locked --no-default-features -p circula-core -p circula-econ
cargo +1.85.1 check --locked --workspace
```

## Design & Security Guarantees

- **Strict memory safety**: `#![forbid(unsafe_code)]` and `#![warn(missing_docs)]` enforced across `circula-core`, `circula-econ`, `circula-crypto`, `circula-verify`, `circula-client`, `circula-sdk`, `circula-conformance`, and all protocol evaluation logic in `circula-wasm::eval`. Only the 4-function linear-memory pointer bridge in `circula-wasm::ffi` uses `unsafe`, with explicit `// SAFETY:` invariants on every block.
- **`#![no_std]` + `alloc` portability**: `circula-core`, `circula-econ`, `circula-crypto`, and `circula-sdk` compile cleanly with `--no-default-features`.
- **WebAssembly (`wasm32-unknown-unknown`)**: `circula-wasm` builds as a self-contained `cdylib` requiring zero external host imports and is verified directly in Node.js via `WebAssembly.instantiate`.
- **Exact integer arithmetic**: zero floating-point types or operations in any financial, capacity, or economic calculation.
- **Constant-time & zeroizing cryptography**: secret containers zeroize on drop and redact `Debug`; MAC/digest comparisons use `subtle::ConstantTimeEq`; Ed25519 signatures use `ed25519-dalek` strict verification (`verify_strict`).

### API client boundaries

The typed client covers all 95 operations in [OpenAPI](../../docs/api/openapi.yaml). The [live contract example](crates/circula-client/examples/live_contract.rs) runs against an isolated Go handler with synthetic credentials. Use a TLS transport in production. Session-only operations require a caller-provided transport that supplies the session cookie and CSRF token. The SDK does not persist credentials or establish a browser session.

From the repository root, run `CIRCULA_RUST_CLIENT_LIVE=1 go test -count=1 -v ./internal/api -run '^TestRustClientLive$'`. This requires Go, Cargo and curl with TLS support. The harness records only successful method and route templates and checks them against OpenAPI. The test-only session transport trusts the loopback server certificate. The service supplies the authenticated test session and CSRF token through stdin. No external deployment or login is needed. SQLite restart checks cover the ledger and audit chains after the calls.

Specify the network and supply an idempotency key for retryable writes. Preserve the same key and payload on retry. For conditional updates, use the strong ETag from the current resource. An adjustment can return a pending request requiring a different administrator. Treat only the posted result as a posting. `ApiResult<T>` also surfaces response `location`, `deprecation`, and `sunset` headers (`API-048`, `API-056`, `API-076`), and `ListingFilter` accepts optional non-negative `min_price_minor` / `max_price_minor` bounds. `HttpRequest` and `RequestBuilder` zeroize in-flight headers and request targets on drop, and token/invitation creation endpoints zeroize raw response bodies immediately after deserialization.

`pages` and `collect_all` follow `next_cursor` for any listing call, including filtered ones. They continue past short and empty pages, stop on a repeated cursor and, for `collect_all`, fail rather than truncate when the page budget runs out.

Nothing retries unless you wrap a call in `RetryPolicy::run`. Create the idempotency key and body outside the closure so every attempt is identical. The default retries only retryable problem responses and honors `Retry-After` up to 60 seconds. A longer wait returns the error. Set `retry_uncertain` to also retry transport failures and `internal-error`, only for reads and keyed writes.

Export creation requires an explicit scope and format. Fetch metadata separately, then pass the job and byte budget to `download_export`. The client uses the configured server, checks length, type and SHA-256 before releasing bytes, and clears the archive buffer on drop. Configure a transport limit too. The built-in loopback transport limits successful downloads during receipt to the smaller of the job length and its configured response limit (4 MiB by default). A custom transport should override `Transport::send_with_success_limit` for the same behavior. The default checks after buffering. The Go service rechecks permission on download, including after an administrator role is revoked.

### Ledger adapter responsibilities

Each `LedgerKernel` represents one network with one immutable policy. Use `with_idempotency_ttl(config, 604_800_000)` for the seven-day service window with trusted millisecond timestamps. The default constructor keeps keys indefinitely. Acceptance (`tx.accept`) and keyed exit (`tx.decline`, `tx.cancel` via `decline_transfer_keyed` / `cancel_transfer_keyed`, using an empty reason) fingerprints match the Go service JSON payloads; proposal and reversal fingerprints in the kernel are local to the kernel. Use `circula_crypto::replay::ServicePayload::fingerprint` for Go service idempotency records across all service operations (including non-empty exit reasons) and scope them separately by network, actor, operation and key. For joined store rows use `reserved_outgoing_sql`, which excludes null expiries. Kernel proposals without expiry remain live indefinitely. The adapter must bind authenticated member identities to accounts and restrict member trades to non-system accounts. System transfers in the vectors exercise low-level capacity rules.

Supply live membership, scope, terms, freeze, block, and open-proposal cap facts from a trusted adapter to `propose_transfer_guarded` (`ProposalGuards`) and `accept_transfer_guarded`. Stage the acceptance audit callback and ledger changes in one serialized write unit, and discard the staged kernel on storage failure. The low-level `propose_transfer`, `accept_transfer`, and unkeyed `decline_transfer`/`cancel_transfer` assume external authorization and audit coupling. For fresh dispute decisions, `circula_core::dispute::plan_decision` evaluates trusted reviewer and case facts before any posting; the service still enforces live authorization, audit and settlement. `LedgerKernel` itself has no durable storage, SQLite reader, or live audit-chain writer: for offline CPS-002 §9.1 verification (checks 1–5, including legacy `posting_credit_checks` markers) over caller-supplied snapshot rows, use `circula_core::snapshot::verify_snapshot` (or `circula-verify verify-snapshot`), and pair it with `circula-crypto` / `circula-verify` for check 6 (audit chain + head) and checkpoint cross-checks.

### Signed encrypted backups & offline verification

Verify the manifest, encrypted file, and an independently retained signed Go rollback anchor together. Supply the encryption secret and the backup signing key in separate files (or via `--key-env` / `--manifest-key-env`). On Unix, set secret files to mode `0600`; the verifier rejects any group or other permissions on secret files.

```bash
cargo run --locked -p circula-verify -- verify-backup --file snapshot.db.enc \
  --key-file encryption.key --manifest snapshot.db.enc.manifest.json \
  --manifest-key-file signing.key --rollback-anchor trusted/circula-rollback-anchor.json
```

`verify_signed_backup_bytes` checks the signed manifest, cipher, both lengths and SHA-256 digests, and every CIRCBK1 chunk tag. It accepts legacy v1 manifests only with zero sequence. `verify_anchored_backup_bytes` additionally requires v2, authenticates the anchor and rejects earlier timestamps, lower sequences and conflicting snapshots at one sequence. There is no override. Protect the latest anchor separately because rolling back both files and their anchor together defeats this comparison. Without `--rollback-anchor`, the signed-pair report records `rollback_checked: false`. Omitting both manifest options retains container-only verification.

This check reads no database rows and performs no restore. SQLite integrity, ledger revalidation and recovery authorization remain separate. The CLI limits encrypted inputs to 512 MiB. Passphrase-derived containers require the `circula-crypto/argon2` feature.

Additional offline verifiers in `circula-verify`:

- `verify-rollback-anchor --file <anchor.json> (--key-file <path> | --key-env <VAR>) [--manifest <manifest.json>]` — authenticates a standalone rollback anchor MAC and, when `--manifest` is given, enforces v2 manifest freshness against it (CPS-013).
- `verify-snapshot --file <snapshot.json>` — runs CPS-002 §9.1 offline ledger checks 1–5 over a JSON network snapshot (`circula_core::snapshot::verify_snapshot`, bounded at 64 MiB; check 6 and checkpoint cross-checks remain separate).
- `verify-audit-chain --file <events.json> ([--head-seq <N> --head-hash <hex>] | [--legacy-without-head])` — verifies canonical audit-chain links and head state, with explicit SA-13 `--legacy-without-head` opt-in when no head is pinned.
- `verify-anchor --file <anchor.json> [--key-file <path> | --key-env <VAR>] [--chains <json-file>]` — verifies an audit anchor MAC and optionally cross-checks every anchored scope head against supplied audit-event arrays.
- `verify-checkpoint --file <cp.json> --pubkey <hex> [--pubkey <hex> ...] [--threshold <N>] [--prev <prev.json>] [--audit-chain <events.json> --ledger-seq <N> [--expected-head-seq <N> --expected-head-hash <hex>]]` — verifies single or M-of-N quorum checkpoints, rollback/equivocation against `--prev`, and optional audit-chain head consistency.

### Export packages

`download_export` returns a ZIP. Unzip it into an empty directory, then check it without the server.

```bash
cargo run --locked -p circula-verify -- verify-export --dir export/
```

This checks each file against `manifest.json` (size, SHA-256, row count), recomputes the reconciliation summary when present, and checks audit sequence and `prev_hash` links. It does not recompute audit event content hashes, because exports omit audit subjects. The manifest is unsigned, so a pass shows the package is self-consistent and says nothing about who wrote it. The CLI reads at most 64 files and 256 MiB, and does not open ZIP files. See the [export schema](../../docs/api/export-schema.md).

## License & Audited Dependency Policy

- **Product license**: `AGPL-3.0-only` (matching the repository root `LICENSE` and `LICENSING.md`).
- Review the exact locked dependency graph with `cargo tree --locked -e normal` against [the licence allowlist](../../docs/legal/license-allowlist.txt). This includes the existing AES-GCM, HKDF and optional Argon2 dependencies.
- **Build-time proc-macro dependency note**: the compile-time proc-macro helper `unicode-ident` (pulled transitively by `syn` for `serde_derive` / `zeroize_derive`) carries `(MIT OR Apache-2.0) AND Unicode-3.0`. It runs strictly at build time during macro expansion and contributes zero bytes to compiled runtime libraries or WebAssembly artifacts; noted here for transparent owner/license review (`docs/legal/license-allowlist.txt` is unchanged).

## Verification & Conformance Commands

Run inside `sdk/rust`:

```bash
cargo fmt --all -- --check
cargo clippy --locked --workspace --all-targets -- -D warnings
cargo test --locked --workspace
cargo test --locked -p circula-crypto --features argon2
cargo test --locked -p circula-sdk --all-features
cargo check --locked -p circula-core -p circula-econ -p circula-crypto -p circula-sdk --no-default-features
cargo run --locked -p circula-conformance -- --protocols-dir ../../docs/protocols
cargo build --locked --release --target wasm32-unknown-unknown -p circula-wasm
node crates/circula-wasm/tests/wasm_node_smoke.mjs
```

Or run the full cross-language (Python + Node.js + Go + Rust + WASM) conformance runner from the repository root:

```bash
bash scripts/run-protocol-conformance.sh --with-rust
```
