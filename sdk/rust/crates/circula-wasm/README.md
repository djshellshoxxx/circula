# circula-wasm

Deterministic WebAssembly (`wasm32-unknown-unknown`) JSON evaluator for Circula protocol checks. Input and output are JSON. The module has no host imports.

## Protocol coverage

Implements CPS-001, CPS-002 §7.1 (service payload fingerprinting and audit key references) & §9.1 (offline ledger snapshot verification), CPS-003, CPS-004 (capacity & SQL outgoing reservations), CPS-005, CPS-006, CPS-007 (reward math & period budget transitions), CPS-010 (activity signal preflight), CPS-011, CPS-012, CPS-013 (audit chain with SA-13 legacy option, `verify_anchor_v2`, `verify_anchor_against_chains`, `verify_rollback_anchor`, Ed25519 / M-of-N quorum checkpoints, checkpoint-vs-audit-chain binding, and monotonic checkpoint progression), CPS-014, CPS-015, CPS-017 §1.1 (SemVer version negotiation), OPS-017 and OPS-019 (`inspect_circbk1_header`).

Not exposed: the CPS-002 in-memory ledger kernel, `circula.idem.v1` replay preimages, CPS-016 settlement atomicity and capability bitmask negotiation.

## Operations

| `op` | Protocol | Summary |
| --- | --- | --- |
| `parse_amount`, `format_amount`, `add_checked`, `add_bounded`, `sum_saturating` | CPS-001 | Exact signed 64-bit integer money parsing, formatting and checked/bounded/saturating arithmetic. |
| `service_payload_fingerprint`, `audit_key_ref`, `verify_snapshot` | CPS-002 §7.1, §9.1 | Go-compatible SHA-256 command payload fingerprinting (`ProposeInput`, `TxRef`, `ReverseInput`), non-reversible 16-hex audit key references and offline ledger snapshot verification (checks 1–5). |
| `next_tx_status`, `next_dispute_status`, `check_member_transition` | CPS-003 | Deterministic transaction, dispute and membership state transitions. |
| `evaluate_capacity`, `reserved_outgoing` | CPS-004 | Effective limit, posting capacity checks and SQL-parity `ReservedOutgoing` summation over joined snapshot rows. |
| `score_activity`, `controller_step` | CPS-005, CPS-006 | Activity weighting and adaptive controller step with `econ.input.v2` replay hashing. |
| `calculate_reward`, `budget_step` | CPS-007 | Exact floor reward calculation and period incentive budget transitions (`reserve`, `settle`, `release`). |
| `signal_preflight`, `dual_control_preflight`, `dispute_preflight`, `export_preflight`, `network_access_preflight` | CPS-010..015 | Read-only advisory preflight evaluations over trusted snapshot facts. |
| `audit_hash`, `verify_audit_chain`, `verify_manifest_v2`, `verify_checkpoint_ed25519`, `verify_checkpoint_quorum`, `verify_checkpoint_against_audit_chain`, `verify_quorum_checkpoint_against_audit_chain`, `verify_checkpoint_progression`, `verify_anchor_v2`, `verify_anchor_against_chains`, `verify_rollback_anchor`, `inspect_circbk1_header` | CPS-013, OPS-017, OPS-019 | Audit hashing/chain checks (with SA-13 `legacy_without_head`), v2 backup manifest HMAC, single & M-of-N Ed25519 checkpoints, checkpoint-vs-audit-chain binding, monotonic progression, audit-anchor v2 & anchor-vs-chain cross-checks, rollback-anchor v1 and `CIRCBK1` header inspection. |
| `negotiate_version` | CPS-017 §1.1 | Strict `MAJOR.MINOR.PATCH` SemVer parsing and wire-compatibility negotiation (SemVer only; no capability bitmask). |

## Preflight operations

`signal_preflight`, `dual_control_preflight`, `dispute_preflight`, `export_preflight` and `network_access_preflight` evaluate trusted facts and never write. A refusal is `ok: false` with the stable domain code in `error.code`, so a caller that checks only `ok` fails closed. Every fact is required and unknown fields are rejected.

- `signal_preflight` (CPS-010 / SEC-026) takes `network`, `now_ms`, `rule` (`enabled`, `threshold`, `window_ms`), `trigger` (`{"kind": "velocity", "member": ...}` or `{"kind": "reciprocal", "payer": {"member": ..., "account": ...}, "payee": {"member": ..., "account": ...}}`), `history` and `prior`. Member, account and network identifiers are redacted in `Debug` output and error responses.
- `export_preflight` (CPS-014) takes `operation` (`create` or `download`), `scope`, `facts` and, for `create` only, `format`, `snapshot` (`null` reuses `facts`), `hour_limit` and `prior_exports`. An allowed result carries `result`, `audited` and `projection`. A snapshot refusal after a committed admission sets `error.field` to `snapshot` and `error.detail` to `audited`. Both checks bind one fixed identity, so a principal change between them is refused.
- `network_access_preflight` (CPS-015) takes `scopes`, `must_change_password`, `binding` (`"any"` or `{"only": "<network id>"}`), `network`, `required` and `member`. An allowed result is `{"result": "continue"}`.

## Offline verification operations

- `verify_audit_chain` accepts an optional `legacy_without_head` boolean (defaults to `false`, fail-closed). Setting `legacy_without_head: true` skips `audit_heads` comparison while still enforcing full per-event chain integrity, and is intended ONLY for pre-migration-0002 schema v1 databases lacking `audit_heads` (SA-13).
- `verify_snapshot` (CPS-002 §9.1 checks 1–5) delegates directly to `circula_core::snapshot::verify_snapshot` over `network_id`, `policies`, `accounts`, `transactions`, `entries` and `credit_checks`. Unknown fields and corrupt credit-evidence shapes fail closed with `invalid_request`; malformed row-set errors return fixed non-echoing messages.
- `verify_anchor_against_chains` (CPS-013 §4.1) parses and verifies the anchor via `verify_anchor_json` (reporting `auth_status` honestly and failing closed on `AnchorError`), scrubs decoded `key_hex` bytes, and cross-checks `live_db_id`, `platform_events` and `network_events` via `verify_anchor_against_chains`.
- `verify_checkpoint_quorum` (CPS-013 §6.3) validates all trusted Ed25519 keys and signer IDs upfront via `Ed25519QuorumVerifier::new`, verifies the M-of-N quorum, and enforces `validate_payload_invariants`.
- `verify_checkpoint_against_audit_chain` and `verify_quorum_checkpoint_against_audit_chain` (CPS-013 §6.4(4)) verify the single-signer Ed25519 signature or M-of-N quorum FIRST, then bind the checkpoint against `events`, optional `expected_head` and `live_ledger_seq`.
- `verify_checkpoint_progression` (CPS-013 §6.4(5)) enforces CPS-013 payload invariants, matching `network_id`, monotonic `audit_seq`/`ledger_seq`/`backup_seq` and constant-time non-equivocation between `previous` and `current` payloads. Callers MUST cryptographically authenticate both checkpoints before comparing their payloads.

## Integer inputs

A 64-bit integer field accepts a JSON integer or a decimal string. Where the protocol specifies a canonical string form, the string must be canonical: digits only, an optional leading `-` for signed fields, no `+`, no leading zeros and no `-0`. `"+5"`, `"007"` and `"-0"` are rejected with `invalid_request`. These fields have a specified canonical form:

- `format_amount.amount`, `add_checked.a`, `add_checked.b`, `add_bounded.balance`, `add_bounded.delta` and each element of `sum_saturating.values` (CPS-001 `money-model.json`; the CPS-017 section 2.1 `signed` profile in `minor-unit-vectors.json`).
- Every numeric `evaluate_capacity` input (`balance`, `payee_balance`, `default_limit`, `limit_override`, `expiry`, `now`, `reserved`, `amount`, `request_sum`) and `reserved_outgoing` `now_ms`, `rows[].expires_at_ms` and `rows[].amount` (CPS-004 `capacity-model.json`).
- `calculate_reward` `base`, `member_remaining`, `category_remaining` and `budget_remaining`, and `budget_step` `budget.{limit,committed,spent}` and `amount` (CPS-007 `reward-vectors.json` and `budget-traces.json`).
- `service_payload_fingerprint` `payload.Amount` (CPS-002 §7.1) and every `verify_snapshot` monetary field (`policies[].default_credit_limit`, `accounts[].balance`, `transactions[].amount`, `transactions[].reversed_total`, `entries[].amount`, `credit_checks[].evidence.{balance_before,effective_limit,limit_override.limit}`) (CPS-002 §9.1).
- The controller policy `version` and prior state `policy_version`, as unsigned values (CPS-006 `controller-vector.schema.json`).

Every other integer field has no specified string form: `decimals`, `weight_bp`, `privacy_bp`, `quality_bp`, the controller category `*_bp` fields, `signal_preflight` `now_ms`, `rule.window_ms`, `history[].age_ms` and `prior[].period_start_ms`, `verify_snapshot` non-monetary sequence/version/timestamp fields (`version`, `ledger_seq`, `posted_at`, `checked_at`, `policy_version`, `until`), the audit event and head `seq` and `occurred_at_ms`, and the checkpoint `audit_seq`, `ledger_seq`, `backup_seq`, `created_at_ms` and `live_ledger_seq`. The protocol gives them as JSON integers, and a string is parsed as it was before the canonical rule was added. Preflight monetary strings follow the canonical rule and must also be non-negative.

## Errors

A failure is `{"ok": false, "error": {"code": ..., "message": ...}}`. A request that does not parse or match an operation returns code `invalid_request` with a fixed message, plus a line and column for malformed JSON. The message never quotes the request, so a key or private text sent in the wrong field or type is not echoed into a host log. All offline verification operations in `src/eval/offline.rs` return only fixed non-echoing error messages; legacy messages for `unsupported_format`, `unknown_signer`, `signer_id_mismatch` and `duplicate_network` on earlier operations still quote the caller-supplied manifest format or signer and network identifiers.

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

- Evaluation logic in `src/eval.rs` and its submodules (`src/eval/preflight.rs`, `src/eval/offline.rs`) is `#![forbid(unsafe_code)]`.
- The only `unsafe` is the 4-function pointer bridge in `src/ffi.rs`. Each block has a `// SAFETY:` comment.
- Uses zero floating-point arithmetic in protocol evaluation.
- Pass HMAC keys as `key_hex` where you can. The module scrubs the key buffers it owns, but it does not promise that no copy remains in linear memory. In a scan of linear memory after one `verify_manifest_v2` call, a 2160-byte `key_utf8` containing JSON escape sequences left 1609 of its bytes in freed memory, while the same key sent without escapes or as `key_hex` left only a 48-byte tail. A 51-byte escaped key left no match, so the exposure depends on key length and allocator reuse. Treat the page that hosts the module as able to read freed memory.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
