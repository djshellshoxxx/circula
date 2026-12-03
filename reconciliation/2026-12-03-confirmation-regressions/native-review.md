# Independent native Go evidence review

Outcome: approved as evidence of the bounded native Go qualification below. No material evidence inconsistency or remaining finding identified. This approval concerns the recorded execution and its binding, not full-project qualification, browser acceptance, integration, or publication. Claim reference: `CORE-confirmation-regressions-20261203`.

The reviewer independently read the actual command/driver records, raw stdout/stderr, all three test JSONL streams, before/after source snapshots, source repair, manifest, patch, and build-info records. The reviewer rehashed the retained SDK and all three retained test binaries and checked raw artifact hashes. Review used only Python and read-only Git/file inspection; no Go execution, test, build, browser, source mutation, native commit, remote execution, or product mutation occurred. Only this report was written.

## Frozen-source and artifact binding

Current HEAD is `15733e653554c9d189a1055d4699c44a05ab1b01`; repaired source tree is `ea9e4140380d13ebc1757984b7476627cd5a6990`. Independent Git-tree reconstruction from the 2,244 recorded entry modes/blob hashes reproduces that exact tree. Current source membership, all current entry bytes/sizes/modes, `.git/HEAD`, config, index, go.mod and go.sum independently match the second execution snapshot. Its before/after snapshot files are byte-identical. All ten manifest entries match, including the three preserved paths. Initial execution snapshots are also byte-identical and independently reconstruct initial tree `74b2e574e69e4e61e2afecd93beba683931a99ee`.

| Artifact | Independently checked bytes | SHA-256 |
| --- | ---: | --- |
| `implementation.json` | 14219 | `6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79` |
| `confirmation-only.patch` | 28222 | `5cbf5267aa756917d10cc2abcbfc586e9e2f07c9653359ffa0ff9ed8d30cdf08` |
| `native-go-summary.json` | 22872 | `8912460579439a777583d3559364805546435c0dce156d2cc8c64d83411b1fcf` |
| `native-go2-summary.json` | 34416 | `3a4a6c6215f541f8a3cc178aa10c5b671f1ceb32e4623bcf7f7728f809fabad9` |
| Initial `web-normal.test` | 31195550 | `6c350883781c62fb258dd18a6ebf262fe27770b20af13a52ab79513405f7203f` |
| Final `web2-normal.test` | 31195190 | `94a6741e0d8b0afa9121b0e00f58e02a910a7f3fb6ea5255b4016f9f5ad5f284` |
| Final `web2-race.test` | 45716004 | `78dcf2b1a555a6696972056f135c8553d0bca51f2945c84f750f04aa9a52da98` |

All 16 initial and 29 second-run artifact inventory entries match their recorded sizes/digests; every command stdout/stderr digest matches. In particular all 12 original raw log/JSONL files match the historical inventory and second-run preservation map. Raw first-failure evidence was retained.

## Actual first failure and narrow repair

The initial run actually compiled the complete `internal/web` test package in normal mode only (24.104 seconds; exit 0). The selected runtime exited 1 after 2.572 seconds. Its valid 70-event JSONL begins with package start and ends with package fail: eight selected parents ran; six passed, two failed; all seven subtests passed; zero skips. Thus there are 13 named passes and two named failures, plus a package-level failure event. Race compilation/execution and vet were never started in this first attempt.

The two failed parents are `TestTermsPagesCatalogue` and `TestLeaveCataloguePreviewAndControls`. Actual assertion output is only “catalogue interpolation corrupted”: one terms occurrence and six unblocked departure combinations. Independent source inspection supports the documented cause. The unchanged catalogue author fixtures contain literal `%!`; newly introduced confirmation structural checks passed the entire rendered body into unchanged `wantAll`, whose global `%!` guard rejects that deliberately authored text. This attribution is source reasoning correlated with the actual failure logs, not an independently executed diagnostic experiment or evidence of a product defect.

Exact old/new tree diff and source snapshot comparison identify only `internal/web/terms_rules_leave_catalog_test.go` as changed. Its entire repair is two helper-call body-argument substitutions, each with one explanatory comment: `strings.ReplaceAll(body, template.HTMLEscapeString(unsafe), "[authored fixture]")`. This masks the complete known escaped fixture only. The author fixtures, original-body content/escaping assertions, helpers, global corruption guard, templates, and other source remain unchanged relative to the initial frozen tree. The unchanged remaining document still reaches the global guard, so an unrelated `%!s(MISSING)` elsewhere remains detectable by source reasoning. The reviewer did not execute a negative control.

Historical first-run environment is recorded accurately: task-specific HOME and `GOSUMDB=off` were used. These were execution-environment deviations, later corrected, and are not relabeled as the corrected environment. Initial summary scope was explicitly corrected before publication from generic normal/race wording to actual normal-only work; raw logs and command metadata remain consistent with that correction.

## Actual repaired-source qualification

The recorded SDK is the existing Go 1.26.11 Linux/amd64 binary. Its independently checked SHA-256 is `95499375c24b610cdc9e3684cec920174ec4c4f3f66d35b4332107f0f7d3d27d`. Actual `go env` reports checkout go.mod, linux/amd64, CGO enabled, `GOTOOLCHAIN=local`, `GOPROXY=off`, and `GOSUMDB=sum.golang.org`. HOME is `/home/agent`. Driver inspection confirms compile-time explicit checkout `GIT_DIR`/`GIT_WORK_TREE`, `-buildvcs=true`, and removal of inherited Git selectors for runtime. Recorded build info reports the actual HEAD above with `vcs.modified=true`; race build info additionally records `-race=true`.

| Stage | Actual exit | Recorded wall seconds |
| --- | ---: | ---: |
| Complete `internal/web` normal test-package compile | 0 | 15.724 |
| Selected normal runtime | 0 | 3.042 |
| Complete `internal/web` race test-package compile | 0 | 37.225 |
| Selected race runtime | 0 | 13.587 |
| `go vet -p=1 ./internal/web` | 0 | 2.730 |

Both runtime commands use the same exact eight-parent anchored pattern, `-test.count=1`, and four-minute test timeout. Both raw streams contain 63 valid JSON events, start with package start, finish with package pass, and use only the expected package. Each has exactly 15 named run events and 15 corresponding named passes, eight parents and seven subtests; zero named/package failures or skips. The extra package pass event is not counted as a named test. Normal and race run the same 15 named tests, not 30 unique tests. The independently parsed run/pass/fail/skip name sequences exactly match both summaries.

| Selected parent | Subtests executed in each mode |
| --- | --- |
| `TestLeaveConfirmationCorrectionHTTP` | none |
| `TestTermsAcceptanceRetryPreservesSafeNext` | none |
| `TestTermsAcceptanceStaleVersionPreservesState` | none |
| `TestTermsAcceptanceRetryRejectsExternalNext` | none |
| `TestTermsPagesCatalogue` | none |
| `TestLeaveCataloguePreviewAndControls` | none |
| `TestLeaveConfirmationCatalogueStates` | `fresh`; `unchecked_refusal`; `unrelated_refusal_keeps_explicit_confirmation_semantics` |
| `TestTermsRulesLeaveCatalogueEscapesMessages` | `terms`; `admin_terms`; `rules`; `leave` |

Optional `go mod verify` actually exited 1 before compilation; stderr is `go: github.com/getkin/kin-openapi@v0.153.0: module lookup disabled by GOPROXY=off`. The original preflight error and driver termination are preserved. A separately recorded continuation rechecked unchanged source and then performed each compile/runtime/vet stage once, without retrying module verification or the unchanged first failure. Successful web package compilation with downloads disabled supports readiness of that package's cached dependency set. It does not support all-module integrity/readiness; `all_module_integrity_verification_passed` correctly remains false. No SDK/module download was requested by the recorded commands.

The final summary correctly states complete normal/race package compilation, restricted selected execution, successful web vet, and unavailable offline all-module verification. It does not claim full web test execution, held SEC-026 signal/purge/recovery test execution, original thirteen HTTP proof rerun, browser execution, CLI/main/platform qualification, native commits, product publication, or formal PR approval. These exclusions remain outside this review. No browser result was available or reviewed here.
