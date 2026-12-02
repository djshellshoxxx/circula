# API-059 bodyless-removal contract repair — isolated, tested, awaiting serialized publication

December 1 Pacific / execution evidence December 2 UTC. This is a prepared implementation and native Linux qualification receipt, **not a product publication, PR or merge**.

## Current checkpoint

The private worktree is based exactly on unique unPR'd `codex/complete-api-features` source `005d7585750314887b972e33d85b017d43dc5f2a`. Product main remains `91905df494392680d8737fd53cf6c31423bc56c3`. The corrected local tree is `b18733a1a1e4c33990f7e392ef83d54527e6f236`; no candidate commit is claimed. The complete four-file [prepared patch](prepared-repair.patch) applies to that baseline and passes forward/reverse cached-application and exact-blob checks.

The existing removeMember description/handler accepts an absent body for the caller's own voluntary departure, but OpenAPI declared its request body required. The one-line schema correction makes that body optional. Supplied-body validation, authorization, revision preconditions, idempotency and other-member reason requirements remain in place; no handler/service/domain/storage behavior changed.

The two new regressions issue genuinely empty HTTP bodies, unlike typed nil-map fixtures that serialize JSON `null`. Actual API/service/SQLite checks cover bodyless self-departure, replay with the original key/tag, one audit increment, and administrator other-member refusal with `/reason_code`, unchanged stored active status and unchanged audit count. The real OpenAPI harness validates the bodyless initial request and replay. Existing reason-body, all-operation contract and administrator reason tests are retained. The fourth path is generated traceability: only the input-base header and new API-059 contract-test citation changed.

## Native execution and review

All commands and source/blob hashes are in [receipt.json](receipt.json); original logs, patch, independent reviews, SDK receipt, census refresh and replayable packaging script are in [evidence.tar.gz](evidence.tar.gz). The archive is 50,762 bytes, SHA256 `805f7bd9c9897dd2bfe7ece207d61ffee7150ae0779d4c16b27f05bc15ff5887`; all 18 payloads plus the manifest were verified. Its final independent evidence review is preserved separately alongside this report.

| Check | Actual result |
| --- | --- |
| Regression-only native API + contract | Exit 1 as intended: API test passed; contract test failed on both initial/replay missing required body. Local regression-only tree `b1a36f20bcb77764c06ce640f269ffe87b7808e6`. |
| Corrected focused native API + contract | Exit 0; five named tests passed, zero failures/skips, including the full existing all-operation OpenAPI scenario. |
| Entire API + contract packages, `-race -count=1 -p=1` | Exit 0; **498 named parent/subtest passes, zero failures/skips**, two passing packages. API 406.456 seconds; contract 43.657 seconds. |
| Affected-package `go vet` | Exit 0. Empty normal log alone is not treated as an exit witness; native tool completion supplied the exit. |
| `go build -p=1 ./cmd/circula` | Exit 0; real executable metadata has correct module, Go 1.26.11, `vcs.revision=005d7585750314887b972e33d85b017d43dc5f2a`, `vcs.modified=true`. No disabled stamping. |
| Formatting, diff, generated matrix | Both changed Go files gofmt-clean; diff clean. Initial matrix check failed for the added citation; regeneration and final freshness check passed. |
| Independent native reviewer | Approved exact source/tests/generated citation and inspected original red/green/full-race logs, stamp, final patch/tree; no actionable blockers. Reviewer did not rerun tests. |

Runtime was prepared successfully before execution: official Go 1.26.11 Linux/amd64 archive, 66,999,944 bytes, SHA256 `9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec`, checked against release metadata. `/usr/bin/go` is GNU Go; all Go commands used the absolute SDK path. GOMOD and explicit GIT_DIR/GIT_WORK_TREE binding were verified. Cold SQLite builds were serialized; later checks reused valid caches. There were no new compile-killed retries.

Original full-race JSONL: 419,099 bytes, SHA256 `f6097a37a1265333ad07b8b1034857aa456104b3b05e8a2ffe12a1fe059190e3`. Final prepared patch: 8,733 bytes, SHA256 `a218076cff5a93ce71e0841f62802a8eb3b893fd395519ac7303314b7914198f`, four paths, 63 insertions/3 deletions. A first temporary-index packaging attempt produced a bad deletion-only patch; verification caught it, it was regenerated, and the worktree/product refs were unaffected. The corrected artifact alone is offered for application.

## Coordination, census and next action

Global integration owner `codex-autonomous-01a2318d-20261201` remains recorded active with `workers_finished=false`. Its unpublished Windows-local same-L9 successor has not been reconciled. This run claimed only `API-bodyless-contract-isolated-20261202` on the canonical coordinator branch, adding required derived traceability to its own scope. It takes no product/integration authority and must release only that task after durable publication. No source branch, readiness flag, PR or main ref was mutated. Original dirty UI work and the prior detached documentation proposal are preserved.

Two paginated head pages (100 + 80) cover 180 heads: compared with the [prior receipt](../2026-12-02-main-qualification.md), 179 exact heads are unchanged; only this run's existing coordinator ref advanced. No new/removed branch names. Open PRs remain five before/after: held #83/#85/#86/#94/#107. Zero new remote branches, PRs or product merges. Four previously new feature heads remain recorded as integrated, the API branch remains unique and unintegrated. Twenty-nine historical semantic dispositions are reused, not re-proven; unavailable old-anchor uncertainty persists. Future/policy source was not inspected. PR140–148 source/main completion is inherited from the prior independent receipt and is not repeated or used to qualify this candidate. L9 remains partial.

**Next serialized coordinator:** read fresh canonical PROTOCOL/state and current owner/workers; reconcile the API branch's source ownership before publication. If it remains exactly `005d758`, apply the prepared patch to the existing candidate, preserving its three original commits and other workers. If source/base changes, adapt and requalify the actual combination. Obtain all required exact-head hosted gates/reviews, obey protections and normal serialized merge rules, then verify actual-main/native checks separately. Do not create a duplicate refresh branch or merge the coordinator branch. The previous one-line-only proposal is superseded by this four-file tested repair.

This local Linux API/contract run is not full-project, hosted, Windows/macOS, browser/device or manual-screen-reader qualification. No deployment/release, licence decision, destructive migration, future activation, or held-policy decision occurred. Existing main's six skips and bounded fuzz/load/reproducibility/packaging, locale/manual/external limits remain historical limits, not new results. Routine merge authorization is already present; pending work is ownership reconciliation and exact-candidate qualification, not generic owner reapproval.

Continue the existing enabled engineering automation. Preserve its schedule and substantive holds. Resume this prepared API candidate through the recorded coordinator, or independent nonconflicting work if that ownership cannot yet be reconciled; do not infer that Core is complete.
