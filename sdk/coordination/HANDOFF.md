# SDK swarm handoff

Written by the SDK swarm session, 2026-12-24, and updated after the owner authorized merging the swarm PRs. Machine-readable twin: `ownership.json`. Open owner decisions: `OWNER-DECISIONS.md`.
This file changes no protocol text and touches no file held by the other Claude Code instance.

Base: `main` at `45a55ab6a9a20b5ea3d5286eef5f8e791deb34b6`. Baseline `cargo test --locked --workspace`: 236 passed, 0 failed.

## Scope and isolation

- Swarm scope: the Rust SDK under `sdk/rust` (core, econ, crypto, wasm, conformance, facade), its docs, examples, fixtures and build scripts.
- Held by the other instance (treated as occupied, never edited here): `sdk/rust/crates/circula-client/**`, `sdk/rust/crates/circula-verify/**`, `sdk/rust/README.md`, `docs/**`, `internal/**`, `cmd/**`, `site/**`, `e2e/**`, `scripts/**`, `.github/**`. Their PRs #191 (`claude/gifted-mayer-ofyjnw`), #192 and #193 (stacked on #191), were all merged before the swarm PRs.
- All swarm work was done on `claude-web/sdk/*` branches as draft PRs against `main` (#204 was stacked on #197 and retargeted to `main` after #197 merged). The swarm only force-pushed its own branches, to rewrite commit trailers (recorded in the PR bodies).
- Main moved during the run: the other instance merged #191, #192 and #193 before the swarm PRs. A trial merge of every swarm head onto that main was clean and passed the gate before any merge.
- Swarm C (consolidation) result: zero existing refs were eligible. #191 to #193 are active and mix app and SDK scope. Branch `docs/protocol-specification-formalization` (PR #167) is superseded and would regress `main`; the owner may retire it.

## Swarm PRs

Status as of the last update of this file. "Review" is the independent review verdict from the swarm run, not a human approval. The Codex review bot did not run on any of these PRs (its account hit its usage limit), so none had a Codex review. Each PR was merged with a merge commit once its CI was green, pinned to the head SHA that was tested.

| PR | Branch | What | Review | Status |
|---|---|---|---|---|
| #194 | `claude-web/sdk/kat-crypto` | RFC 8032, 4231, 5869, 9106 and AES-GCM known-answer tests (test file only) | approved | merged |
| #195 | `claude-web/sdk/sdk-facade` | new `circula-sdk` facade crate, 3 examples | approved after body fix | merged |
| #196 | `claude-web/sdk/portability-matrix` | `sdk/rust/scripts/portability-matrix.sh` (no_std, wasm32, i686, s390x, MSRV, duplicate-crate and determinism checks) | approved after script fix | merged |
| #197 | `claude-web/sdk/wasm-coverage` | wasm `export_preflight` (CPS-014) and `network_access_preflight` (CPS-015) | approved | merged |
| #198 | `claude-web/sdk/go-json-differential` | Rust versus Go canonical JSON differential, fixture and generator; defects pinned as `known_defect_*` | approved | merged |
| #199 | `claude-web/sdk/dedupe-core-crypto` | canonical JSON, constant-time compare and length-prefix framing consolidated in `circula-crypto` | approved after body fix | merged |
| #200 | `claude-web/sdk/error-surface` | `Display` and `core::error::Error` for core and econ error types | approved | merged |
| #201 | `claude-web/sdk/cps013-pins` | CPS-013 worked examples pinned as tests | approved | merged |
| #202 | `claude-web/sdk/secrets-hygiene` | scrub backup plaintext, AES key schedule and Argon2 memory | changes requested, addressed in PR | merged |
| #203 | `claude-web/sdk/snapshot-verifier` | offline `verify_snapshot` (CPS-002 section 9.1 checks 1 to 5) | changes requested, addressed (fail-closed bounds, tests); owner decisions D12 | merged |
| #204 | `claude-web/sdk/wasm-hardening` (base: #197 branch) | wasm error hygiene and canonical integer strings (spec-backed fields only) | approved on re-review; judgement calls in D13 | merged |
| #205 | `claude-web/sdk/ledger-spec-gaps` | ledger kernel spec gaps SA-01, 02, 03, 08, 10, 11 | changes requested, addressed in PR | merged |

## Merge order (authorized by the owner, D10)

1. Test-only and script-only PRs: #194, #201, #198, #196. They touch no shared source file.
2. Source refactors with shared files: #199, then #200.
3. Features: #205, #203, #197 then #204 (retarget #204 to `main` after #197 merges), #195.
4. #202 last, because it edits `Cargo.lock` as #195 does. If both change `Cargo.lock`, take either side, run `cargo check --workspace` without `--locked` so cargo re-adds only the missing edges, and confirm `git diff` shows no version or checksum change.

Merges followed the order above where order mattered (#197 before #204, #195 before #202) and otherwise went in as each PR's CI finished, since the PRs do not conflict. #196 was merged last: its first CI run failed on a Go timing test (`TestFR095WebExportDurationLimitAbortsCleanly`) that the other instance had already fixed on `main`, so `main` was merged into its branch and CI re-ran green. A trial merge of all 12 heads is recorded in `ownership.json` under `trial_merge`: no conflicts, 384 tests pass, and the CI gate commands (fmt, clippy, no_std check, licence check, protocol conformance with Rust) pass on the merged tree. The same gate was run again on `main` after the first eleven merges: 384 tests passed, 0 failed. #196 only adds a shell script, so it does not change that result.

## Handoffs to the other Claude Code instance (files they hold)

1. `sdk/rust/README.md`: add a `circula-sdk` row, mention the wasm CPS-014 and CPS-015 operations, and remove the CPS-002 claim the kernel now partly contradicts.
2. `site/app.js` lines 598 to 610: the "Anchor Verified" label on a missing MAC (D2). Also check `format_amount` demo behaviour against #204 (canonical money strings only).
3. `circula-client`: bearer tokens now look zeroize-on-drop on `main` (from #191). Not re-audited by this swarm. Check `Debug` output and the remaining SEC-07 to SEC-10 items.
4. `circula-verify`: the key-file read now wraps its bytes in a zeroizing buffer on `main` (from #191), not re-audited by this swarm. It also duplicates `validate_checkpoint_payload` and a hex constant-time compare that `circula-crypto` now offers (#199).
5. CI wiring (`.github`, `scripts`): add `cargo test --locked -p circula-crypto --features argon2` (the Argon2 Go-vector test does not run otherwise), and run `sdk/rust/scripts/portability-matrix.sh --install-targets --msrv` on a schedule.

## Handoffs to protocol owners (spec text, read-only for this swarm)

- Shared vectors are missing for: CPS-002 section 5.3 proposal gates, `tx.decline` and `tx.cancel` replay, and witness tampering on snapshots.
- CPS-002 administrator cancellation is specified (CPS-003-transition-recovery.md line 10, docs/specs/03-domain-model.md line 196) and implemented in Go. The kernel has no administrator role input, so it is deferred.
- Dispute reversal needs a dispute object the kernel does not model.
- `LegacyAuditWithoutHead` in the audit module (SA-13, CPS-013 line 149).
- Snapshot verifier unspecified parts: see D12.
- `circula-core` `lib.rs` re-exports for `ProposalGuards`, `ExitTransferRequest`, `DEFAULT_MAX_*` are not added (the file is shared with #203).
- `network_access::Refusal` and `CapacityError` have no `code()`.

## Unapproved or not implemented, on purpose

Reputation, Economic Trust Score, Sponsorship Credit, governance engine, hybrid recovery, any SQL, blockchain or consensus choice, the CPS-017 capability-negotiation operation (D4), the circula.idem.v1 helper (D5), checkpoint payload enforcement (D3), anchor fail-closed (D2).

## Work not started (candidates for the next round)

- Facade error taxonomy (blocked on D7), `#[non_exhaustive]` policy (D7), money and time newtypes, workspace lint table, SA-13 audit options, offline cross-checks of snapshots against the audit chain.
- Items blocked on D1 to D5 above.

## Qualification status

- Test policy followed: targeted functional tests, compile and type checks, regression tests, essential known-answer tests, conformance checks. No fuzzing, stress, or broad audit was run.
- Not verified: Rust 1.85 (declared MSRV), scrubbing on any target but x86-64, snapshot verifier against a real database, wasm in a browser (node smoke test only).
- Nothing here is production-ready.
