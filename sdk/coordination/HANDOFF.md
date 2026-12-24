# SDK swarm handoff

Updated by SDK swarm Round 2 consolidation, 2026-12-24 (stacked on PR #207). Machine-readable twin: `ownership.json`. Open owner decisions: `OWNER-DECISIONS.md`.
This file changes no protocol text and touches no file held by the other Claude Code instance.

Current `main`: `7b3b9438e09aa181e4ca8b2dab512c6200fa756d` (PRs `#191–#195`, `#197–#201` merged). Integrated trial-merge `cargo test --locked --workspace`: **477 passed, 0 failed** (up from 236 baseline at `45a55ab6`).

## Scope and isolation

- Swarm scope: the Rust SDK under `sdk/rust` (core, econ, crypto, wasm, conformance, sdk facade), its crate docs, examples, fixtures, coordination docs and SDK build scripts.
- Held by the other instance (treated as occupied, never edited here): `sdk/rust/crates/circula-client/**`, `sdk/rust/crates/circula-verify/**`, `sdk/rust/README.md`, `docs/**`, `internal/**`, `cmd/**`, `site/**`, `e2e/**`, `scripts/**`, `.github/**`. PRs `#191–#193` have merged; active non-SDK PRs `#206` and `#208–#215` touch zero `sdk/` files.
- Round 2 work sits on `sdk/*` draft PR branches (`#219–#226`). Stacked follow-ups (`#222–#226`) target their parent draft PR branches so in-flight CI on `#196`, `#202`, `#203`, `#204`, `#205`, and `#207` is not cancelled. Nothing was merged without explicit owner authorization.
- Consolidation check: zero other remote branches hold unmerged Rust SDK work. `docs/protocol-specification-formalization` (PR `#167`) remains superseded.

## SDK PR Status

### Merged into `main` (`7b3b9438`)

| PR | Branch | Merge SHA | What |
|---|---|---|---|
| `#199` | `claude-web/sdk/dedupe-core-crypto` | `8cd0c44` | canonical JSON, ct compare, length-prefix framing consolidated in `circula-crypto` |
| `#200` | `claude-web/sdk/error-surface` | `32480d1` | `Display` and `core::error::Error` for core and econ error types |
| `#197` | `claude-web/sdk/wasm-coverage` | `c6956c0` | wasm `export_preflight` (CPS-014) and `network_access_preflight` (CPS-015) |
| `#195` | `claude-web/sdk/sdk-facade` | `fa29103` | `circula-sdk` facade crate and initial 3 examples |
| `#198` | `claude-web/sdk/go-json-differential` | `845e0cd` | Rust vs Go canonical JSON differential (`known_defect_*` pins D1) |
| `#201` | `claude-web/sdk/cps013-pins` | `3ad8ff2` | CPS-013 worked examples pinned as tests |
| `#194` | `claude-web/sdk/kat-crypto` | `7b3b943` | RFC 8032, 4231, 5869, 9106 and AES-GCM known-answer tests |

### Open Draft PRs (Round 1 + Round 2)

All draft, zero pairwise conflicts, zero merges without authorization (D10).

| PR | Branch | Base | What | Decisions |
|---|---|---|---|---|
| `#196` | `claude-web/sdk/portability-matrix` | `main` | initial `sdk/rust/scripts/portability-matrix.sh` | — |
| `#225` | `sdk/repair-196-portability-matrix` | `#196` | upgrade script: `circula-sdk`, `argon2`, ARM64/Windows/macOS, MSRV 1.85, reproducible WASM SHA-256, Node smoke | — |
| `#205` | `claude-web/sdk/ledger-spec-gaps` | `main` | ledger kernel spec gaps SA-01, 02, 03, 08, 10, 11 | D7 |
| `#224` | `sdk/repair-205-ledger-hardening` | `#205` | `CreditProjectionOverflow` mapping, exact `i128` reservation projection, 500-char bounds, `pending_incoming`, `balance_at_time`, proptests | D7 |
| `#203` | `claude-web/sdk/snapshot-verifier` | `main` | offline `verify_snapshot` (CPS-002 §9.1 checks 1–5) | D12 |
| `#222` | `sdk/repair-203-snapshot-nostd` | `#203` | fix E4 regression (`core::error::Error` without `std`) + permutation and `LedgerKernel` differential proptests | D12 |
| `#204` | `claude-web/sdk/wasm-hardening` | `main` | wasm error hygiene and canonical integer strings (retargeted to `main` after `#197`) | D13, D7 |
| `#226` | `sdk/wasm-expanded-ops` | `#204` | redact `verify_anchor_v2` JSON error + expose 7 spec-backed WASM operations (8 op tags) | D13 |
| `#202` | `claude-web/sdk/secrets-hygiene` | `main` | scrub backup plaintext, AES key schedule, Argon2 working memory | D11 |
| `#223` | `sdk/repair-202-backup-hardening` | `#202` | fail-fast header validation before alloc, 32-bit `u32::try_from`, single-parse `encrypt_backup`, `ZeroizeOnDrop`, CT base64, `decrypt_backup_zeroizing`, full Argon2 container tests | D11 |
| `#219` | `sdk/core-wire-codes-conformance` | `main` | CPS-017 wire minor-unit codec, spec `.code()` helpers, `pending_incoming_sql`, econ hardening, 8 remaining conformance suites (19 suites / 852 vectors) | — |
| `#220` | `sdk/crypto-sa13-crosschecks-ct` | `main` | SA-13 `LegacyAuditWithoutHead`, CT hex & zeroized MAC checks (verified in `-O2`/`-Oz` asm), anchor & checkpoint cross-artifact verification, Ed25519 torsion tests | — |
| `#221` | `sdk/portability-dx-examples-lints` | `main` | packaging readiness, per-crate lints (0 warnings on rustc 1.100), `[profile.wasm-release]` (-36.7%), 4 new offline examples, `argon2` facade test, 25-check Node WASM smoke | — |
| `#207` | `nodata/wizardly-mendel-ucp0kv` | `main` | initial SDK coordination manifest, handoff, and owner decision queue | D1–D13 |

## Suggested merge order (needs owner authorization, D10)

1. **Zero-decision base-`main` PRs (can merge in any order):** `#196` → `#225`, `#219`, `#220`, `#221`.
2. **Core & WASM stacks (after D7/D12/D13 review):**
   - `#205` → `#224`
   - `#203` → `#222` (merge `#222` immediately after `#203` so `SnapshotError` keeps unconditional `core::error::Error`)
   - `#204` → `#226`
3. **Secrets / lockfile stack (after D11 review):** `#202` → `#223` (clean 3-way merge over `Cargo.lock`, zero conflicts).
4. **Coordination docs last:** `#207` → this refresh PR.

Integrated trial merge of all remaining open PRs (`#196`, `#202–#205`, `#219–#226`) onto `main` (`3ad8ff2` + `#194` = `7b3b9438`) had **zero conflicts** and passed `cargo fmt`, `cargo clippy --all-targets -D warnings`, `cargo test --locked --workspace` (**477 passed, 0 failed**), `RUSTDOCFLAGS="-D warnings" cargo doc`, `cargo package`, `circula-conformance` (**19 suites / 852 vectors**), `portability-matrix.sh` (**15 pass / 0 fail**, 7 cross targets, reproducible WASM SHA-256), `wasm_node_smoke.mjs` (**25/25**), `rust-licenses.py`, `check-hygiene.sh`, `gitleaks` (0 leaks), `TestRustClientLive` (**95/95**), `TestRustSignedBackupLive` (**8/8**), `TestRustServiceFingerprints`, and `TestRustRollbackParity`.

## Handoffs to the other Claude Code instance (files they hold)

1. `sdk/rust/README.md`: add a `circula-sdk` row, mention `circula-core::snapshot` (once `#203` merges), `circula-core::money` wire codec (`#219`), SA-13 & cross-artifact crypto checks (`#220`), expanded WASM operations (`#197`/`#226`), and remove the stale CPS-002 claim the kernel now implements.
2. `site/app.js` lines 598 to 610: the "Anchor Verified" label on a missing MAC (D2). Also check `format_amount` demo behaviour against `#204` (canonical money strings only).
3. `circula-client`: `BearerToken` (`types.rs:450–479`) already derives `Zeroize, ZeroizeOnDrop` and redacts `Debug`; remaining SEC-07..10 work is auditing request/transport header copies.
4. `circula-verify`: `lib.rs:35` already uses `circula_crypto::secret::ct_eq_slices`; remaining items are scrubbing the key-file read buffer in `cli.rs:531–542` (SEC-11) and deduplicating `validate_checkpoint_payload` (`lib.rs:48`) against `circula_crypto::checkpoint::validate_payload_invariants`.
5. CI wiring (`.github`, `scripts`): add `-p circula-sdk` to the `no_std` check in `.github/workflows/ci.yml:327`, add `cargo test --locked -p circula-crypto --features argon2`, and optionally run `sdk/rust/scripts/portability-matrix.sh --install-targets --msrv` on a schedule.

## Handoffs to protocol owners (spec text, read-only for this swarm)

- Shared vectors are missing for: CPS-002 §5.3 proposal gates, `tx.decline` and `tx.cancel` replay, and witness tampering on snapshots.
- CPS-002 administrator cancellation is specified (`CPS-003-transition-recovery.md:10`, `docs/specs/03-domain-model.md:196`) and implemented in Go; kernel lacks an administrator role input.
- Dispute reversal needs a dispute object the kernel does not model.
- Snapshot verifier unspecified parts: see D12.
- Post-merge cleanup once `#203` and `#205` both land on `main`: re-export `#205`'s `ProposalGuards`, `ExitTransferRequest`, `DEFAULT_MAX_OPEN_*` and `#203`'s `snapshot::*` from `circula-core/src/lib.rs`, remove dead `#[cfg(feature = "std")] extern crate std;` in `circula-core/src/lib.rs`, and wire an offline CPS-002 §9.1 (checks 1–6) + LED-6 + anchor/checkpoint bundle helper in `circula-sdk`.

## Unapproved or not implemented, on purpose

Reputation, Economic Trust Score, Sponsorship Credit, governance engine, hybrid recovery, any SQL, blockchain or consensus choice, the CPS-017 capability-negotiation operation (D4), the `circula.idem.v1` helper (D5), checkpoint payload enforcement (D3), anchor fail-closed (D2).

## Qualification status

- Test policy followed: targeted functional tests, compile and cross-target checks, property tests, regression tests, known-answer tests, conformance suites, live Go-Rust interop, and reproducible WASM build check. No fuzzing, stress, or broad audit was run.
- Not verified: Rust 1.81 / 1.85 MSRV toolchains, scrubbing off x86-64, snapshot verifier against a real database, wasm in a real browser (Node.js smoke only), native linking/tests on macOS and Windows runners.
- Nothing here is production-ready until deferred qualification and open owner decisions (D1–D13) are completed.
