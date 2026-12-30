# SDK swarm handoff

Updated by SDK swarm Round 3 consolidation, 2026-12-30 (retargeted onto `main@2eca58e`). Machine-readable twin: `ownership.json`. Open owner decisions: `OWNER-DECISIONS.md`.
This file changes no protocol text and touches no file held by other Claude Code instances.

Current `main`: `2eca58ed9909488b7e67b04e70c5207dba95ca86` (all 12 Round 1 SDK PRs `#194–#205`, `#206`, `#207`, and Round 2 PRs `#220`, `#222`, `#223` merged). Integrated 9-PR trial-merge `cargo test --locked --workspace`: **554 passed, 0 failed** (up from 236 baseline at `45a55ab6`), **`portability-matrix.sh --msrv`: 17 pass, 0 fail, 0 skip** (including real Rust `1.81.0` and `1.85.0` MSRV checks).

## Scope and isolation

- Swarm scope: the Rust SDK crates `circula-core` (excluding `src/lib.rs` & `tests/reexports.rs` held by `#237`), `circula-econ`, `circula-crypto` (excluding `src/replay.rs` & `tests/replay_payloads.rs` held by `#237`), `circula-wasm`, `circula-conformance`, `circula-sdk`, `sdk/rust/scripts/**`, `sdk/coordination/**`, and `sdk/rust/Cargo.toml`.
- Held by other instances (treated as occupied, never edited here):
  - `#237` (`sdk/verify-client-crypto-completion`): `circula-client/**`, `circula-verify/**`, `sdk/rust/README.md`, `sdk/rust/Cargo.lock`, `circula-core/{src/lib.rs,tests/reexports.rs}`, `circula-crypto/{src/replay.rs,tests/replay_payloads.rs}`.
  - `#238` (`sdk/site-verifier-and-ci-gates`): `site/**`, `.github/**`, `scripts/**`.
  - `#232` (`proto/protocol-integrity-consolidation`): `docs/protocols/**`, `internal/statecommit/**`, `internal/verifyevidence/**`, `internal/disclosure/**`, `cmd/circula-verify-proto/**` (0 `sdk/` files).
  - App PRs `#208–#218`, `#228–#230`, `#233–#236`, `#239–#241`: Go app, web, ops, docs (0 `sdk/` files).
- Integration fix caught in Round 3: `#226` (`sdk/wasm-expanded-ops`) originally had an exhaustive `match &mut service_payload` in `circula-wasm/src/eval.rs:1981`, which would have broken `main` with `E0004` once `#237` added 16 variants to `ServicePayload`. Fixed in `#226` (`b035961`) so `#226` and `#237` compile cleanly in either merge order with zero warnings.
- Nothing was merged without explicit owner authorization (D10).

## SDK PR Status

### Merged into `main` (`2eca58e`)

| PR | Branch | Merge SHA | What |
|---|---|---|---|
| `#194–#205` | `claude-web/sdk/*` | `8cd0c44`..`92e00eb` | All 12 Round 1 SDK PRs |
| `#206` | `claude/backup-status-unsigned` | `010fbdf` | App backup-status unsigned flag |
| `#207` | `nodata/wizardly-mendel-ucp0kv` | `ec82266` | Round 1 SDK coordination manifest |
| `#220` | `sdk/crypto-sa13-crosschecks-ct` | `42e7a10` | SA-13, CT hex/MAC hardening, anchor/checkpoint cross-checks, Ed25519 torsion tests |
| `#222` | `sdk/repair-203-snapshot-nostd` | `91d44d7` | Unconditional `core::error::Error` for `SnapshotError` + snapshot proptests |
| `#223` | `sdk/repair-202-backup-hardening` | `e652671` | Fail-fast backup header check, CT base64, zeroize hardening, Argon2 container tests |

### Open Draft SDK PRs (Round 2 + Round 3 + External `#237`)

All draft, zero pairwise conflicts, verified together on `main@2eca58e`.

| PR | Branch | Base | What | Status / Notes |
|---|---|---|---|---|
| `#219` | `sdk/core-wire-codes-conformance` | `main` | CPS-017 wire minor-unit codec, spec `.code()` helpers, `pending_incoming_sql`, econ hardening, 8 remaining conformance suites (19 suites / 852 vectors) | 8/8 CI green, review fixes (`d3b3cad`) |
| `#221` | `sdk/portability-dx-examples-lints` | `main` | packaging readiness, per-crate lints (0 warnings on rustc 1.100), `[profile.wasm-release]`, 4 offline examples, `argon2` facade test, 25-check Node WASM smoke | 8/8 CI green, review fixes (`c2fd583`) |
| `#224` | `sdk/repair-205-ledger-hardening` | `main` | `CreditProjectionOverflow` mapping, exact `i128` reservations, 500-char bounds, `pending_incoming`, `balance_at_time` (`u64` high-water), proptests | 8/8 CI green, review fixes (`c54d054`); D7 |
| `#225` | `sdk/repair-196-portability-matrix` | `main` | upgraded `portability-matrix.sh`: `circula-sdk`, `argon2`, ARM64/Windows/macOS, MSRV 1.81/1.85, reproducible WASM SHA-256, Node smoke | 8/8 CI green, review fixes (`ada6feb`); 17/17 pass |
| `#226` | `sdk/wasm-expanded-ops` | `main` | redact `verify_anchor_v2` error + 7 spec-backed WASM ops (8 op tags) + `#237` `ServicePayload` forward-compat fix (`b035961`) | Review fixes (`3e465c8`, `b035961`); D13 |
| `#237` | `sdk/verify-client-crypto-completion` | `main` | *(external track)* `circula-verify` offline commands, `circula-client` zeroization/headers/filters, `replay.rs` parity, `core/lib.rs` re-exports, `sdk/rust/README.md` | 8/8 CI green, verified compatible with all SDK PRs |
| `#242` | `sdk/crypto-statecommit-merkle` | `main` | `circula-crypto::{merkle, commitment}`: RFC 6962 SHA-256 Merkle proofs, canonical `StateCommitment`, `LedgerTransition` chain, Ed25519 state checkpoints with Go `internal/statecommit` parity + 28 `checkpoint-v1` vectors | 159 crypto tests, Go `go1.26.12` bit-for-bit parity, MSRV 1.85.0; D3 |
| `#243` | `sdk/offline-verification-bundle` | `#221` | `circula-sdk::offline`: `no_std` unified CPS-002 §9.1 + LED-6 + CPS-013 §4.1/§6.4(4) bundle + `snapshot_audit_bundle` example | 31/31 `--all-features`, 26/26 `--no-default-features`, MSRV 1.85.0; D2/D3/D12 |
| `#244` | `sdk/wasm-offline-verifiers` | `#226` | `circula-wasm`: `verify_snapshot`, SA-13 `verify_audit_chain`, `verify_anchor_against_chains`, `verify_checkpoint_quorum`, `verify_*_against_audit_chain`, `verify_checkpoint_progression` | 57/57 wasm tests, MSRV 1.85.0, Node WASM runtime; D2/D3/D12/D13 |
| `#227` | `sdk/coordination-round2-refresh` | `main` | this refreshed coordination manifest, handoff, and owner decision queue | retargeted to `main`, zero conflicts |

## Suggested merge order (needs owner authorization, D10)

1. **Zero-decision base-`main` PRs (any order):** `#219`, `#225`, `#221` → `#243`, `#237`.
2. **Ledger, Crypto & WASM PRs (per D3/D7/D12/D13):** `#224`, `#242`, `#226` → `#244` (note `#226` includes `b035961` so `#226` and `#237` merge cleanly in either order).
3. **Site/CI PR (`#238`)** after its lint job is green on that instance's branch.
4. **Coordination docs (`#227`)** last.

Integrated trial merge of all 9 open SDK code PRs (`#219`, `#221`, `#224`, `#225`, `#226`, `#237`, `#242`, `#243`, `#244`) onto `main@2eca58e` had **zero conflicts** and passed `cargo fmt`, `cargo clippy --all-targets -D warnings`, `cargo test --locked --workspace` (**554 passed, 0 failed**), `RUSTDOCFLAGS="-D warnings" cargo doc` (**0 warnings**), `circula-conformance` (**19 suites / 852 vectors**), `portability-matrix.sh --msrv` (**17 pass / 0 fail / 0 skip**, incl. real Rust `1.81.0` & `1.85.0` MSRV, 7 cross targets, reproducible WASM `sha256=c72b5055280b6ad66c456421cdb66f2cbdcdc16f572c74dfc52c1da2d1f933aa`), `wasm-release` (`948,597 B`) + `wasm_node_smoke.mjs` (**25/25**), `rust-licenses.py` (`86` crates), `check-hygiene.sh --qa043-only`, `gitleaks` (`0` leaks), `TestRustClientLive` (**95/95**), `TestRustSignedBackupLive` (**8/8**), `TestRustServiceFingerprints`, and `TestRustRollbackParity`.

## Handoffs to other instances / protocol owners

- **External `#237` (`sdk/verify-client-crypto-completion`):** Already covers `sdk/rust/README.md`, `circula-client` header/body zeroization, `circula-verify` checkpoint deduplication + offline snapshot/rollback/chain commands, `circula-crypto::replay` full Go parity, and `circula-core/src/lib.rs` re-exports.
- **External `#238` (`sdk/site-verifier-and-ci-gates`):** Covers `site/app.js` MAC status (D2), browser quorum verifier, and CI wiring (`circula-sdk --no-default-features`, `circula-crypto --features argon2`). Its `vet, gofmt, golangci-lint, govulncheck` job currently fails and belongs to that instance.
- **Protocol owners (`#232`):** Once `#232` merges, `circula-conformance` can promote the 20 additive SHA-256 pins and execute `checkpoint-v1-vectors.json` (already pinned inline in `#242`), `mutual-credit-extended-vectors.json`, and `disclosure-vectors.json` directly from `docs/protocols/`. Note: `DISC-13` (`terms_accepted` before `payer_blocked`) was verified already aligned in `circula-core::ledger::propose_transfer_guarded`.
- **Optional next-round privacy module:** `circula-crypto::disclosure` (`circula.disclosure.v1` / `circula.witness.anchor.v1`, salted field commitments + selective Merkle disclosure + audience-scoped pseudonyms + blinded witnesses) can follow once `#242` (`circula-crypto::merkle`) lands.

## Qualification status

- Verified on live toolchains: `rustc 1.100.0`, **MSRV `1.81.0` (`circula-core`, `circula-econ`)**, **MSRV `1.85.0` (full 8-crate workspace + `no_std`)**, 7 compilation targets, reproducible WASM SHA-256, Go `go1.26.12` bit-for-bit `statecommit` parity, live Go-Rust client & backup interop, and `-O2`/`-Oz` x86-64 asm constant-time inspection.
- Remaining deferred qualification: fuzzing, stress and soak, broad external security audit, scrubbing off x86-64, snapshot verifier against a live SQLite database, WASM in a real browser, and native linking/tests on macOS and Windows runners.
- Nothing here is production-ready until deferred qualification and open owner decisions (D1–D13) are completed.
