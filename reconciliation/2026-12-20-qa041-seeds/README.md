# QA-041 Go seed reporting: source prepared, native qualification blocked

December 20, 2026 Pacific. New isolated source-only commit `d928134f58ed2a444bd46b7bf8240d2eb355aa30`, sole parent current main `182e85be48125684be6547b01c29f5e36cbe0f7f`, tree `3d85e41ad9c6015a95d5bd2ccd75275da97cbf24`. The [18-file patch](seed-reporting.patch) is30,766 bytes, SHA-256 `1c688cfcbfa06058a5ce15610e396dec356c53ef881fed77f4a2eafc8e6cbbd5`. **Prepared and independently source-reviewed; not formatted, compiled, tested, published to a product ref, merged or enabled.** The coordinator must never merge into main.

## Implemented source behavior

The existing QA-041 requirement says randomized tests must record their seeds; current TODO explicitly lists a missing static seed-report check. Fresh coordinator inspection found no active seed-reporting task. New `internal/testutil/testrand` is a lightweight standard-library-only subpackage, so its own checks can avoid linking the parent testutil/service/SQLite stack. No module dependency or production import was added.

- `New` logs the exact signed seed before constructing the same v1 `math/rand.New(NewSource(seed))` generator. `NewPCG` logs both exact unsigned seeds before constructing the same v2 PCG generator. Reporter accepts the Helper/Logf portion of testing.TB; type aliases preserve the standard generator pointer types.
- Fifteen existing test files,16 original constructor sites, now use those helpers. Seed constants, casts, worker offsets, PCG stream XOR, existing sequence lengths and assertions are preserved. `lpPCG` and `newLPRun` receive the current test reporter; QA-001 uses its existing `r.t`. The large-export fixture passes the test reporter through its Store/Tx wrappers. Concurrent schedules are not made deterministic by logging a seed.
- An AST guard walks repository Go test files, rejects direct `math/rand`/`math/rand/v2` imports including aliases/dot/blank/escaped spellings, checks module-root binding, and fails closed on source/read/walk errors. Existing testdata/node_modules/dot-directory exclusions are explicit. New unit sources cover seed text/report ordering, replay, two PCG seeds, historical standard-library stream values, detection and negative fixtures.

The guard enforces the direct-import boundary; it is not a proof that every conceivable randomness source or later reseeding is logged. Crypto randomness was deliberately untouched, along with all production code, policy, security/privacy boundaries, workloads and test assertions. QA-041 is not promoted to fully built, and cross-language/custom-RNG coverage remains outside this change.

## Independent source review and repairs

Writer owned only the three new subpackage files; root owned the15 old call-site files. Independent reviewer read all18 final files/diff, authoritative QA-041, CONTRIBUTING, conventions and the unchanged empty time.Now baseline. A blocking source defect was caught before execution: an export fixture receiver named `t` was passed instead of a testing reporter. Explicit reporter propagation now fixes it. A root textual search initially touched a randomness-name string map in `purity_test.go`; its exact original bytes were restored before commit, and it is absent from the final patch.

Reviewer found no remaining source defect within this review. All16 constructor seeds/families/streams and reporter lifetimes were checked by inspection; per-worker RNG ownership and joins remain. Historical output constants were independently compared with the installed Go1.26.12 SDK's `math/rand/regress_test.go` (seed0 Int63) and `math/rand/v2/pcg_test.go` (PCG1,2 Uint64). Those are source/data comparisons, not executed stream-equivalence evidence. `git diff --check` passed; final worktree is clean. [Source hashes](source-manifest.json), [rewrite inventory](callsite-rewrites.json).

## Admission refusal: zero native Go children

Workspace free space was below the1GiB broad-build admission floor (approximately247MiB at preparation); no prior artifacts were removed. A separate tmpfs output/cache plan was considered for lightweight standard-library-only checks. Before formatting or launching any Go child, the unchanged3.5GiB host floor failed: output free1,432,928,256 bytes, host available3,318,091,776 bytes versus required3,758,096,384. **Zero gofmt, Go, test or compiler children launched.** [Admission receipt](admission.json).

A later observation after source review showed workspace774,131,712 bytes, tmpfs1,399,226,368 bytes, host3,741,569,024 bytes. Host admission still failed and broad workspace compilation still lacked its floor; no retry was launched. Values are observations, not reservations. Python3.12.16 standard library was sufficient for source preparation. The SDK binary was hash-read against the retained pin, but this scope has no executed Go version/GOMOD/module/stamping readiness proof. No native controller or failed-test RAW is invented; the preparation assertion refusal is retained, not relabelled a product/test defect.

## Exact remaining qualification

1. Reconcile current source/preimages/ownership; do not apply over other workers. Format the18 files when admission permits.
2. With fresh SDK/runtime/module/GOMOD/Git directory-worktree-index binding and VCS stamping enabled, use fresh output/cache directories and unchanged resource floors. Avoid a cold SQLite build or broad compile on a constrained volume. No blind retry or lowered floor.
3. Run the new helper/AST detector's focused unit and normal/race checks, including historical stream and planted-import controls. Then compile the five changed existing package test sets (API, domain, econ, pwlist, service plus the new helper package) and run appropriate focused regressions. Source inspection is not compiler/runtime acceptance.
4. Regenerate shared traceability once from the intended full source combination, update accurate QA-041 status/docs, and qualify complete applicable candidate gates and independent reviews. No TRACE regeneration was attempted here. Existing seeded stress/property workloads were not run or enlarged by this scope.

Until these steps succeed, this is an unqualified prepared aid. It must not be adopted as a green candidate or treated as completed QA-041. No source PR was created, and no held E2E/global setup was triggered. The recorded source/integration owner retains product publication and integration.

## Repository status and handoff

Main remains182e85b; source #183 remains separately owned. Actual-main replacement CI run50606523417 is active: eight jobs reported success including Windows/static/protocol/browser; Linux and macOS remained active at inspection. These are API status observations only, not full log review or a green actual-main result. Older actual-main50598538103 and ce13850598128058 were externally cancelled, not passes; this scope did not cancel or rerun them. Earlier protocol/CPS-016 qualification remains closed within [its original bounds](https://github.com/djshellshoxxx/circula/blob/17a93498954ed1f4ddb2be999643f9752b271ac2/reconciliation/2026-12-20-cps016-review/README.md).

Open PRs13 to13. Full213-head census100+100+13+0, no names added/removed versus prior213 and only coordinator movement. Metadata does not resolve29 inherited historical dispositions. No new product branches/ref changes, PR mutations, closures, merges, CI triggers, activation or deployment. #181/#182 and local hygiene aid are already integrated; do not redo. #183 retains its source owner, export P2/all-audit assertion residual and shared TRACE composition requirements. #167/#174 unique work, #177 hold, #163 unapproved adoption and #83/#85/#107 provenance remain.

Global codex-autonomous-01a2318d-20261201 remains active/workers_finished=false; issue157 still has two comments/no release and unpublished xSync remains unreconciled. Prior protection403 remains unknown, not retried. Own release transfers no integration authority. Preserve all substantive SEC-026/GOV-021/reviewer/privacy/practical-mail/future-module holds. Core remains unfinished; the observed shared-host capacity limitation may change, so future work needs fresh admission rather than assuming exhaustion or readiness.

Preserve `/workspace/scratch/7b1543290b2c/circula-qa041-seeds-20261220`, including checkout, patch, admission/metadata/rewrite/source manifests and publication records, plus all previous source/cache/RAW roots. Writer and independent source reviewer finished; no worker is left writing this scope. No old artifacts were cleaned or lost RAW reconstructed.
