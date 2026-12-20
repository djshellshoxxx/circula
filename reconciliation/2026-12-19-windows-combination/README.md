# Native Windows fixture combination

December 19, 2026 Pacific. Exact product baseline `3cd1b8867f91a1ccd04c6de137f24cd919dac09b`. Prepared combined tree `ba38a2dee17d420fd3c2b008bea0bc14f686feb5`. Prior [Linux qualification and parity patch](../2026-12-19-parity-fixture/README.md) and [rollback patch and census](../2026-12-19-main-ci/README.md) keep their original bounds.

[Native Windows job 156012525377](https://github.com/djshellshoxxx/circula/actions/runs/50561376709/job/156012525377) completed successfully for the exact combined tree. Go reported `go1.26.12 windows/amd64`. The runner-local candidate was `788f40086d2334a7da80f244cc9817dc0687100a`.

- Five focused top-level tests and 18 subtests passed, including the formerly failing explicit unsigned rollback restore.
- `go test -count=1 -timeout=20m ./...` passed with 23 package success summaries and one package reporting no test files. The suite ran from 00:50:07 to 01:04:37 UTC on December 20 (December 19 Pacific).
- The separate native CLI build reported the exact runner-local VCS revision and `vcs.modified=false`. Both final Git tree and clean-status guards passed.
- The native environment had CGO enabled. The full nonverbose command does not enumerate runtime skips. Platform exclusions and existing Windows skip guards retain their bounds. This covers the stated Go commands; full race, standalone CPS runners, Rust, browser, other platforms and formal gates have their own evidence.

Independent review read the actual 55,257-byte decoded log, SHA-256 `f97a9026a2427584b7dc3eff048b7d2978454877761b41239f6269c83399c08c`, retained privately with mode 0600. See [verification.json](verification.json).

The dedicated workflow uses only the coordinator branch and one owned request path, read-only permissions, pinned checkout/setup actions, disabled credential persistence, an exact main checkout and the exact triggering coordinator SHA for its receipts. It verifies both patch SHA-256 values, applies each once and checks the full Git tree before native tests. The runner uses Go 1.26.12 with VCS stamping enabled and explicit Git/module binding. A local runner commit records the resulting tree. Existing product workflows and refs are unchanged. No E2E setup, deployment or policy activation occurred.

The preparation history is preserved:

| Run | Observed result |
| --- | --- |
| [50560611199](https://github.com/djshellshoxxx/circula/actions/runs/50560611199) | Clean-baseline guard failed after checkout materialization. No dirty paths were logged. Tests skipped. |
| [50560921318](https://github.com/djshellshoxxx/circula/actions/runs/50560921318) | The added diagnostic line contained a quoting error caused by JavaScript replacement-string substitution. PowerShell rejected it before preparation commands. Tests skipped. |
| [50561129844](https://github.com/djshellshoxxx/circula/actions/runs/50561129844) | Corrected diagnostics reported 776 modified paths, followed by empty content and index diffs. The guard retained the earlier dirty status snapshot and stopped before tests. |

Independent review accepted the revised preparation using `checkout-index --index` to refresh Git stat metadata, strict content and index diff checks, and a fresh clean-status capture. Patch, baseline, exact-tree and final cleanliness assertions stayed enforced. The small local synthetic Git exercise checked content preservation by the metadata refresh. It supplied no Windows test evidence. Exact source/workflow review and resulting native receipts were independently inspected.

Full decoded preparation logs remain private under `/workspace/scratch/95ea9c3691cf/circula-native-20261219`. Original Linux sources, patches, caches and test logs remain preserved in their existing roots. All preparation failures retain their failed status.

## PR #167 source preservation

Independent source inspection compared `4a1e58a8a421b297892bc59306d70876bfe79b16` with exact main. The old activity corpus has 48 rows (validation plus scoring); main has 24 rows and a different request/result envelope. The Rust runner explicitly requires 24 rows. Current main has embedded independent evaluators in its activity and audit qualification scripts. Those facts refine the prior five-missing-path inventory.

The source owner should map the useful assertions into the current shared corpus, schema and native readers together. The [activity preservation map](activity-preservation.md) records concrete overlap and boundary cases. Preserve policy bound and first-error cases, validation before member filtering, caller event order, raw identity semantics, listing followed by trade of the same item, per-counterparty interleaving, and counts retained across capped repeats. Retain the informational status of the aggregate listing predicate and the separate owner decisions for numeric policy adoption and scorer wiring.

The audit corpus also differs in integer representation. The older corpus carries decimal-string int64 sequence examples while the current audit schema limits numeric values to JavaScript-safe integers. The conformance owner should resolve that portable input-domain boundary before copying vectors. This is source inventory and functional interoperability review; no additional protocol tests or security proof were executed here.

[Old activity corpus](https://github.com/djshellshoxxx/circula/blob/4a1e58a8a421b297892bc59306d70876bfe79b16/docs/protocols/activity-vectors.json) · [Main activity corpus](https://github.com/djshellshoxxx/circula/blob/3cd1b8867f91a1ccd04c6de137f24cd919dac09b/docs/protocols/activity-vectors.json) · [Main Go qualification](https://github.com/djshellshoxxx/circula/blob/3cd1b8867f91a1ccd04c6de137f24cd919dac09b/docs/protocols/conformance/activity_qualification.py) · [Rust corpus reader](https://github.com/djshellshoxxx/circula/blob/3cd1b8867f91a1ccd04c6de137f24cd919dac09b/sdk/rust/crates/circula-conformance/src/lib.rs)

## Ownership and integration

Global integration remains assigned to `codex-autonomous-01a2318d-20261201`, with `workers_finished=false`; issue #157 still provides no release and unpublished xSync work remains unreconciled. Protection configuration is inaccessible through this connection. Native results apply to the immutable tree and platform actually executed. The recorded owner must reconcile its intended candidate, formal reviews and remaining required gates before serialized guarded integration and separate actual-main checks. The new [draft #180](https://github.com/djshellshoxxx/circula/pull/180) at `07e89270a834386acccdd4c9766603370d94c1c0` already contains semantic equivalents of all three fixture repairs. Independent source comparison preserved its implementation. Avoid duplicate patch application. The Windows result above remains tied to tree `ba38a2de`; #180's 116-file candidate requires its own exact-head gates. Its statics, protocol/Rust, browser, build, reproducibility and API checks passed at inspection; Linux and native platform jobs remained active, and formal reviews were empty. No acceptance transfers from those running checks.

The entry branch metadata covered all 209 heads in pages 100 + 100 + 9 + 0, with the expected pre-run coordinator advance against the saved census. See [the final inventory](inventory.json) for concurrent new work. The inherited 29 historical dispositions retain their uncertainty. Open PRs increased from 14 to 15 through externally published draft #180. The final census covered 210 heads (100 + 100 + 10 + 0), adding only its branch plus expected coordinator advances. Main stayed at the exact baseline.  Product branches, PRs, merges, closures and activation had zero mutations in this scope. Preserve #167, #174 unique work, #177 and all future/policy holds.

## Follow-up during final refresh

PR #180 advanced to `7e09ab30ee756045ea9d25778eadcf82a50bcda0` and now spans 167 changed files. The complete 65-path compare from `07e89270` contains no edits to the three fixture files; direct current blob readbacks confirmed them unchanged. The earlier head's native and Linux jobs were cancelled on supersession. Latest-head checks were active, with only API smoke successful at inspection. Preserve the repaired implementations and continue qualification at the new head. The immutable Windows proof above retains its exact scope.
