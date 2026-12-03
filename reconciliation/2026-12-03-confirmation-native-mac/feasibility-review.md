# Native macOS feasibility and source-selection review

Read-only feasibility review, recorded under separate native-Mac claim `fa33aa7f0dd6f9ccb8d4d2a3abbeb0c266664103`. This review does not approve a workflow implementation or report native execution. Only this review file was written.

## Source and uncovered objective

The bounded objective is useful: compile the COMPLETE `cmd/circula` and `internal/web` test packages with Go 1.26.11 and `-race` on native macOS Intel, then execute only the selected fixtures below, in one serial Go build lane.

Source is main `15733e653554c9d189a1055d4699c44a05ab1b01`, tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, plus the existing ten-path `complete-main-code.patch`: 31,483 bytes, SHA-256 `369c2923b0c416f03aaf27de1c4e50f46a9a0702d1b00c1e123e14d1a557d532`, yielding private prepared tree `ea9e4140380d13ebc1757984b7476627cd5a6990` (EA9). The patch is an exact composition input, not permission to stack earlier patches or replace unexpected preimages.

Existing EA9 web normal/race evidence is Linux. Earlier selected denylist evidence covers Linux and native Windows on its recorded private composition. Neither supplies native Mac acceptance for EA9. Actual-main Core `47109134789` recorded a cancelled Mac Intel job; cancellation near its job budget does not prove a hang, cancellation cause, or unfinished package pass. The native-Mac gap remains distinct and uncovered.

## Exact execution boundary

CLI anchored parent selection:

- `TestPasswordDenylistRefusesListedPasswords`
- `TestPasswordDenylistRejectsMalformedFile`
- `TestPasswordDenylistFailsClosed`

Expected outer CLI identity set: **3 parents plus 2 subtests = 5 named tests**. The first parent has `with_list` and `without_list` subtests. The fail-closed parent deliberately self-executes its own test binary using only `-test.run=^TestPasswordDenylistFailsClosed$`. Its captured child output is not an additional outer named-test result.

Web anchored parent selection:

- `TestLeaveConfirmationCorrectionHTTP`
- `TestTermsAcceptanceRetryPreservesSafeNext`
- `TestTermsAcceptanceStaleVersionPreservesState`
- `TestTermsAcceptanceRetryRejectsExternalNext`
- `TestTermsPagesCatalogue`
- `TestLeaveCataloguePreviewAndControls`
- `TestLeaveConfirmationCatalogueStates`
- `TestTermsRulesLeaveCatalogueEscapesMessages`

Expected web identity set: **8 parents plus 7 subtests = 15 named tests**. The catalogue-state parent contributes three subtests and the escaped-message parent contributes four. Require exact identity sets, successful binary/package exits, zero failures/skips and no race reports. Use explicit anchored unions; a broad prefix selection is unnecessary.

## Initialization and held-scope findings

Inspected the exact main-based checkout and frozen confirmation checkout, selected test bodies and relevant helpers/initializers. Neither complete package contains `TestMain` or a test-file `init`. Ten CLI `init` functions register command handlers/usage; nine web `init` functions register route callbacks and member-action labels. Those initializers do not invoke the registered commands/handlers, spawn subprocesses or start goroutines. Inspected package/test initializers contain registration data, regex compilation, embedded message-catalogue loading and template parsing; no automatic held-policy test execution was found.

Complete-package compilation necessarily includes other source. Ordinary web fixture construction registers existing routes, but the positive selection does not invoke held policy/recovery/signal/purge test parents or authorize their activation. This is an entry-point/selection review, not a blanket semantic review of imported or held implementations.

Clear all inherited Git selectors and `CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH` before fixture execution; reject an externally preset child-path selector before taking the compile snapshot. The selected fail-closed child must originate only from its test parent.

## Requirements for the proposed implementation

- Separate owned push-trigger receipt path; read-only contents permission; no cancellation of an active run; no product refs, source publication or browser/default-global-setup execution.
- Pin source SHA and existing reviewed checkout/setup-go/upload-artifact action SHAs. Disable checkout credential persistence. Guard patch bytes/digest, all preimages, exact ten changed paths and resulting EA9 tree before building.
- Assert actual native Darwin/amd64, exact Go 1.26.11, source GOMOD, CGO enabled and no cross-compilation override. Compile each complete package with `-race` and `-buildvcs=true`; retain binary digests and build information proving module/package, revision15733, modified=true, Darwin/amd64 and race=true.
- Bind compile Git operations explicitly to the source checkout; clear runtime Git selectors. Preserve source HEAD/tree, module files, original index and expected configuration/manifests before and after. Do not mutate source to make a check pass.
- Compile and execute serially. Cache reuse is compatible with this objective; direct test-binary execution with count=1 must not become a cached test-result claim. Record actual cache/toolchain inputs and failures separately from test outcomes.
- Use Python-owned subprocess groups with bounded deadlines and TERM-to-KILL cleanup of only those known groups; the fail-closed child inherits its parent's group. Do not assume GNU timeout or sha256sum on macOS. Reserve job time for final receipts and artifact upload after a failed/timed-out command.
- Preserve raw results and failure/timeout receipts; upload only public synthetic evidence. No browser, full-package test execution, held tests, product integration, all-project acceptance or resulting-main green claim follows from these selected tests.

No new Mac YAML/runner existed at feasibility-review time. Final implementation still requires independent read-only review. No native execution, build, tooling download, remote publication or runtime inference occurred in this review.
