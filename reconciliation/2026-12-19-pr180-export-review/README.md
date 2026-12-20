# PR #180 export preflight review

December 19, 2026 Pacific. Source head [d7eb3de54b0c32775c912ffabd7638cb4ff603d6](https://github.com/djshellshoxxx/circula/commit/d7eb3de54b0c32775c912ffabd7638cb4ff603d6), tree `3ebd7ad9f50d1cc3f41613931e4846b46fe3e4e3`, base/main `3cd1b8867f91a1ccd04c6de137f24cd919dac09b`. This is a focused independent source review and reconciliation of existing hosted evidence.

## Review result

No actionable discrepancy was found within the reviewed export contract. Two independent review axes and the primary source inspection examined the following.

| Axis | Reviewed relation |
| --- | --- |
| Go authority and snapshots | Scope/format validation order; authenticated identity, network and membership; active administrator/MFA; retained mine access after suspension or departure; erasure refusal; quota before admission audit; committed admission followed by reauthorization in the same row snapshot. |
| Privacy and rows | Report conflicts fail closed; tenant and mine projections; exclusion of the viewer in either signal-member role; retained artifact ownership, network and live scope checks. |
| Rust preflight | Trusted authority facts, identity binding between admission and snapshot, scope-specific table allowlists and projections match the Go service and CPS-014. |
| Rust client | Separate create/status/download requests; validated IDs; response scope/format; completion status, ZIP content type, byte budget/count and digest checks match the existing API. |
| Shared fixtures | All 43 export vectors align by source inspection. Additional Rust tests cover changed identities and signal projection. Existing tests cover representative client refusal branches. |

Primary files were `docs/protocols/CPS-014-authorized-exports.md`, `export-vector.schema.json`, `export-vectors.json`, `conformance/test_export.py`, `sdk/rust/crates/circula-core/src/export.rs`, its vector tests, `sdk/rust/crates/circula-client/src/client/exports.rs`, `internal/service/export.go` and `cps_export_test.go`. The Go review also followed principal/network access, export writers, SQLite projections/report independence and the API artifact handler. The underlying Go export implementation is unchanged in this PR.

This review inspected source and existing test assertions. It did not execute new product tests, modify code, exercise every input branch or supply a formal GitHub approval. Trusted facts must still come from the authenticated adapter and current transaction. A portable preflight does not perform storage, streaming or artifact authorization for its caller.

[Protocol](https://github.com/djshellshoxxx/circula/blob/d7eb3de54b0c32775c912ffabd7638cb4ff603d6/docs/protocols/CPS-014-authorized-exports.md) · [Rust evaluator](https://github.com/djshellshoxxx/circula/blob/d7eb3de54b0c32775c912ffabd7638cb4ff603d6/sdk/rust/crates/circula-core/src/export.rs) · [Go implementation](https://github.com/djshellshoxxx/circula/blob/d7eb3de54b0c32775c912ffabd7638cb4ff603d6/internal/service/export.go) · [Client](https://github.com/djshellshoxxx/circula/blob/d7eb3de54b0c32775c912ffabd7638cb4ff603d6/sdk/rust/crates/circula-client/src/client/exports.rs)

## Existing CI verified

The [Windows job](https://github.com/djshellshoxxx/circula/actions/runs/50563355765/job/156018791287) and [protocol job](https://github.com/djshellshoxxx/circula/actions/runs/50563355765/job/156018791188) both checked out synthetic merge `2ca6ddc6c1ebaca62e7c141db42380028c20bbe8`. Git object API readbacks show its two parents are the exact main and PR head above. Its tree equals the head tree `3ebd7ad9f50d1cc3f41613931e4846b46fe3e4e3`. This establishes the tested combination independently of cached mergeability.

| Receipt | Actual observed evidence |
| --- | --- |
| Windows | Go 1.26.12, windows/amd64. `go test -count=1 -timeout=20m ./...` completed successfully with 23 package success summaries and one no-test package. The full nonverbose log does not enumerate runtime skips. The macOS race step is conditionally skipped in this Windows job. |
| Protocol and Rust SDK | Actual Go 1.26.12 linux/amd64. The isolated Python setup, Rust targets/components, formatting, clippy/no_std and cross-language/WASM gate steps succeeded. The conformance executable reported 11 suites and 412 vectors. The Node/WASM result reported 18 checks and a 912096-byte module. The runner completed all protocol suites. Exact Python, Rust and Node version strings are absent from this log. |
| Other checks at final inspection | Browser, static/security gate, API smoke, build targets, reproducibility and fuzz-smoke checks succeeded. Linux and macOS tests remained active. Mergify was neutral. These are existing provider results; this scope launched no jobs. |

The primary agent and an independent reviewer read the actual Windows and protocol logs. Raw decoded text is retained privately with mode 0600 under `/workspace/scratch/95ea9c3691cf/circula-export-review-20261219`. Windows log is 23468 UTF-8 bytes, SHA-256 `05ac281fc9c1af2897ce7277ae32ed4623e691e17adb5de0c6d4f5ddcade326d`. Protocol log is 129102 bytes, SHA-256 `728727aaf5332d3544fa53d516c4da89223d005137785ee0223c1d9ca7f13c2b`. These hash commitments preserve local review provenance and do not replace the logs.

## Coordination and next action

The global record still assigns integration to `codex-autonomous-01a2318d-20261201`, with `workers_finished=false`; issue #157 has the same two comments and no release. Unpublished xSync work remains unreconciled. Protection access returned 403. GitHub formal review records were empty. A bot summary reports completed code/security review for this head, which must be assessed under the actual protection rules.

The recorded owner should reconcile ownership and source, let the existing required jobs finish, resolve remaining formal/protection requirements and use ordinary serialized integration only after the exact candidate is qualified. Then verify actual main separately. Preserve all substantive policy and future activation holds. The previous immutable ba38 Windows profile remains closed within its original bounds. The three fixture repairs are already present in this candidate, so avoid duplicate application.

[Inventory](inventory.json) covers 210 heads in pages 100 + 100 + 10 + 0, with no added or removed names against the prior census and only the expected coordinator/source head advances. The inherited 29 historical dispositions retain their uncertainty. PR count stayed at 15. Product branches, PR updates, merges, closures, activation, deployment, test reruns and review triggers were all zero in this scope.
