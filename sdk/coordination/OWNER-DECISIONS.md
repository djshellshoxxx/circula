# SDK owner decision queue

Status of this file: proposal, originally written by the SDK swarm session on 2026-12-24 and refreshed in Round 3 (retargeted onto `main@2eca58e`). It changes no protocol text.
Nothing here is resolved in code. Where a decision is open, the SDK keeps the behaviour the Go reference implementation shows, or declines to implement, and says so in the PR concerned.

Current `main`: `2eca58ed9909488b7e67b04e70c5207dba95ca86` (original Round 1 base: `45a55ab6a9a20b5ea3d5286eef5f8e791deb34b6`). PR numbers refer to `djshellshoxxx/circula`.

## How to read the status words

| Word | Meaning here |
|---|---|
| approved | Written in a normative spec under `docs/protocols/`, which this swarm treats as the contract. Whether the owner has formally approved each volume is itself decision D8. |
| merged | Merged into `main`. |
| implemented | Code exists on a draft PR branch. |
| verified | A named check passed (tests, conformance script, CI job). The check is named next to the claim. |
| proposed | Text or API shape suggested by this swarm or by a draft spec. Not binding. |
| unresolved | Needs an owner decision. The SDK does not guess. |

## Decisions

### D1. Canonical JSON: control-character escapes and Go version

- Evidence: PR #198 (merged on `main` as `845e0cd`) pins 13 probes as `known_defect_*`. Rust emits the six-character escapes for backspace and form feed (backslash, `u0008` and `u000c`). Go 1.22 and later emits the short escapes (backslash `b`, backslash `f`). Go 1.21 and earlier matched Rust. Go 1.27 with the default JSON v2 behaviour also changes how invalid UTF-8 is handled.
- Spec: CPS-013 line 240 says "per Go `encoding/json` default" with no Go version.
- Why open: changing Rust breaks verification of anchors already signed with the old bytes. Keeping Rust leaves a mismatch with the toolchain `go.mod` selects (1.26.12).
- Options: (a) pin the spec to the old escapes and pin the Go toolchain behaviour; (b) pin to the new escapes and add a legacy verification path; (c) forbid control characters in signed payloads.
- Needed from owner: choose one, and say whether previously signed anchors must still verify.
- SDK state: Rust unchanged. The differential test fails loudly if either side moves.

### D2. Anchor with key supplied but MAC missing

- Evidence: `circula-crypto` returns `Ok(MissingMac)`. CPS-013 line 188 says verification MUST fail. `site/app.js` lines 598 to 610 label that outcome "Anchor Verified" (addressed on external PR #238).
- Needed from owner: confirm fail-closed. Note: PR #243 (`circula-sdk::offline`) and PR #244 (`circula-wasm`) preserve `MissingMac` honestly and never promote `MissingMac` / `Unauthenticated` anchors to `GuaranteeLevel::HmacAnchored` (and fail closed when `require_authenticated_mac == true`).

### D3. Checkpoint payload validation, CPS-013 section 6.2 versus 6.4

- The two sections disagree on `audit_hash` hex form and platform `ledger_seq` 0. CPS-017 line 51 lists `checkpoint.v1` as proposed, not normative.
- Needed from owner: pick the rule and say whether `checkpoint.v1` (and `circula.state.checkpoint.v1` in PR #232 / PR #242) is normative.
- SDK state: PR #220 (merged), PR #243, and PR #244 reuse existing `validate_payload_invariants` unchanged; PR #242 adds `circula-crypto::{merkle, commitment}` matching Go `internal/statecommit` byte-for-byte without changing `checkpoint.rs`.

### D4. Capability negotiation, CPS-017 section 4.2

- Spec uses string identifiers. `core::version` uses `u64` bit flags. The wasm capability-negotiation operation was therefore not implemented (PR #226 exposes SemVer-only `negotiate_version` and rejects unknown `capabilities` fields).
- Needed from owner: which representation is normative.

### D5. `circula.idem.v1` and error-code count

- `circula.idem.v1` is neither registered nor deprecated. INTERFACE-CONTRACT 3.1 names and the 19 versus 20 error-code count disagree with the code.
- Needed from owner: register or deprecate, and fix the count.

### D6. Smaller spec ambiguities

- CPS-012: whether INITIAL upheld remaining is 0.
- CPS-013 section 2.2: raw `0x1F` byte, whether a verifier must reject it.
- CPS-013 genesis frame begins with one `0x1F` (spec nit).

### D7. Error API policy

- Open: `source()` chains, `#[non_exhaustive]` on public enums, the wasm error-code vocabulary (`site/wasm-loader.js` depends on it), an SDK-local `ErrorClass`.
- PRs #200, #205, #220, #222 (all merged) and open PRs #219, #224 add `Display`, unconditional `core::error::Error`, and spec-backed `.code()` methods without `#[non_exhaustive]` or `source()` chains. Existing `Display` wording for `InvalidAmount`, `Refusal`, and econ `signal::Error` was preserved verbatim and still needs sign-off.
- Blocks: facade error taxonomy work (WP3, finding H8).

### D8. Which spec volumes are owner-approved

- INTERFACE-CONTRACT modules are all "recovered, not approved". CPS volumes carry draft or adopted markers that are not uniform.
- Needed from owner: list the approved volumes. The swarm then re-labels the status words above.

### D9. Unapproved domains, never implemented

Reputation, Economic Trust Score, Sponsorship Credit (CPS-008 and CPS-009 drafts), the governance engine (PR #163, not adopted), hybrid recovery, and anything that fixes a database engine, blockchain or consensus choice. Revisit only after approval.

### D10. Merge authorization

All 12 Round 1 SDK PRs (`#194–#205`), `#206`, `#207`, and 3 Round 2 PRs (`#220`, `#222`, `#223`) have been merged by the owner into `main` (`2eca58e`). Open Round 2 PRs (`#219`, `#221`, `#224`, `#225`, `#226`, `#227`), Round 3 PRs (`#242`, `#243`, `#244`), and external SDK PRs (`#237`, `#238`) remain draft and unmerged pending owner authorization (see `HANDOFF.md` merge order).

### D11. Direct `aes`, `ghash` and `polyval` dependency lines (PR #202 + #223, merged)

- PR #202 (`8f6cfcf`) and PR #223 (`e652671`) are merged on `main`.
- Upstream caveat remains: the GHASH key is not scrubbed on x86 and x86-64 (no `Drop` on the runtime-detected type) or on aarch64 (the `pmull` backend has the zeroize impl commented out as a TODO in polyval 0.6.2, checked in source). Needs an upstream fix.

### D12. Snapshot verifier scope (PR #203 + #222, merged; exposed in #243/#244)

- CPS-002 section 9.1 checks 1 to 5 are implemented and merged on `main`. The spec is silent on: the upper bound for a per-account credit-limit override and effective limit (Go and the Rust kernel use 2^50), policy version less than or equal to 0, posting legs, `ledger_seq` continuity, the plus or minus 2^62 balance bound, reversal checks, and what to do when a referenced account or transaction row is missing.
- Differences from Go found by reading: a missing account is a Go finding but a `SnapshotError` here; entries with a missing transaction and reversals with a missing original are not reported by Go but are a `SnapshotError` here; a persisted accepted transaction is always a `SnapshotError` here, while Go reports it only if it has entries; totals beyond `i64` are exact here, while Go saturates or fails on SQL `SUM` overflow (PR #232 adds Go `big.Int` fallback and 11 witness-tampering vectors).
- Needed from owner: write these into CPS-002 section 9.1 or leave them as verifier extras.

### D13. Wasm canonical integer strings (PR #204 merged; #226/#244 open)

- Only money strings (CPS-017 section 2.1, minor-unit signed profile) and the controller `u64` version string have a specified canonical form. Other integer fields are specified as JSON integers.
- PR #204 (merged as `012a3fd`) and open PRs #226 / #244 enforce canonical form on the specified fields only. Whether other fields should also reject strings such as "+5" or "007" is a spec question.
- Judgement calls retained: `now` and `expiry` stay canonical (CPS-004 `capacity-model.json` gives every `evaluate_capacity` input as a canonical decimal string); `sum_saturating.values` is treated as money under CPS-017 section 2.1 although `money-model.json` is silent on the spelling of aggregate sums.

## Deferred qualification (not done, by policy)

Fuzzing, stress and soak tests, broad audits, mutation testing beyond the targeted passes recorded in the PRs, measurement of scrubbing on any target but x86-64, a snapshot-verifier comparison against a real database, native linking/tests on macOS and Windows runners, and wasm execution in a real browser. *(Updated Round 3: Rust 1.81.0 core/econ and Rust 1.85.0 full 8-crate workspace MSRV builds are now verified passing in `portability-matrix.sh --msrv`.)* None of this work is production-ready until the remaining items are done.
