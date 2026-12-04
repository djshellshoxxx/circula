# PER-016 departure blocker links — independent native evidence review

**Approved: the completed receipts establish the bounded local Linux normal/race focused qualification. No unresolved actionable finding.** This review read the public evidence and frozen QA/source contracts, independently parsed the published streams, and recomputed evidence hashes. It did not execute Go, tests, a browser, or remote actions, inspect private captures, or rehash ephemeral binaries outside the child.

## Actual outcomes

The controller receipt records session `53258` ending with exit `0` and empty stdout. `PUBLIC-native-summary.json` reports success and hashes to `ccf3884aad97bd93bcbdd40928b5334968c5a49f874be9cdc07518c6b49aafd0`.

| Phase | Complete web-package compile | Focused command wall time | Named outcomes | Package elapsed / final time UTC |
|---|---:|---:|---|---|
| RED normal | 72.064 s, exit 0 | 2.180 s, exit 1 | 15 PASS, 5 FAIL | 1.714 s / 2026-12-04 01:14:53.057427126 |
| GREEN normal | 5.545 s, exit 0 | 1.873 s, exit 0 | 20 PASS | 1.788 s / 2026-12-04 01:15:02.262729270 |
| GREEN race | 76.829 s, exit 0 | 18.105 s, exit 0 | 20 PASS | 18.004 s / 2026-12-04 01:16:37.775651448 |

Each stream has exactly the manifest's twenty named runs and finals, once each: eight parents and twelve subtests. RED contains exactly four `departure blocker link is missing` assertions, one in each of disputed-trade, last-administrator, MFA-required-administrator, and stale-preview leaves, plus their parent's failure rollup. The consent/CSRF leaf, fallback control, and existing selected regressions pass. GREEN executes the identical names normally and under race with zero FAIL or SKIP and no race warning, incomplete-test, panic, or unexpected diagnostic output. Each stream has exactly one matching package final.

I independently matched the JSONL bytes, result receipts, summary entries, and command byte/hash receipts. Published output consists only of Go framing and the four exact declared RED diagnostics. The streams contain 87, 83, and 83 events respectively. All 120 separately published command stdout/stderr logs match their recorded byte lengths and SHA-256 values. The 63 commands have 63 distinct owned process groups; all cleanup receipts report absence, and the only nonzero command is the required RED test. Gofmt is empty with exit 0; web vet is empty with exit 0 in 10.673 s.

| Public test stream | SHA-256 |
|---|---|
| RED normal | `58bde43ff64f531d40107b6c633c1c3536e221adf77d47e0a4e2bb56373ea8ad` |
| GREEN normal | `95a8b19cf83e4e4d7f1dcdbc3ba3953bc50c8412118652dfbfa1f58f232e2771` |
| GREEN race | `809969ca44e555ca9286d2fa5cab3de0a6590aebc32c39258516bcebdc959512` |

## Source, toolchain, and containment

The actual command receipts compile `./internal/web` with `go test -c -buildvcs=true -p 1`, adding `-race` only for the race binary. Focused execution uses `go tool test2json`, the exact anchored manifest parent selection, count 1, and bounded test deadlines. Compilation covers the complete web package; execution covers the selected tests.

The runtime SDK and all three binary build-info receipts show Go `1.26.11`, native Linux/amd64, CGO `1`, Git VCS revision `15733e653554c9d189a1055d4699c44a05ab1b01`, and `vcs.modified=true`. Only the race binary has `-race=true`. Go env records matching host/target OS and architecture, the owned checkout's `go.mod`, `GOWORK=off`, empty GOFLAGS, `GOTOOLCHAIN=local`, and `GOSUMDB=sum.golang.org`. The driver preserves inherited HOME, clears inherited Git selectors (the actual removed selector was GIT_PAGER), and keeps the denylist child marker absent. Its deliberate checked Git selectors for compilation do not alter real metadata.

All source snapshots retain real HEAD and main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`. The RED before/compiled/after maps each contain 2,247 identical source entries and bind tree `ac6733b59a8c86a6dbced4eae348e2554de94deb`. GREEN before/normal-compiled/race-compiled/after maps likewise contain 2,247 identical entries and bind tree `5cf4bc82b20b2785723073fb4378f7f7f9a12001`. The real HEAD/index/config byte/hash records are identical in every snapshot, including main. Comparing the RED-after and GREEN-before entry maps yields exactly `internal/web/h_gov.go` and `internal/web/templates/leave.html`.

Both frozen test hashes remain exact in every RED/GREEN snapshot: departure test `eea53786202e8839ef3af2148ed9124f495760b51e309518076a7378195518c0`; catalogue test `0be78cc9ab5451b227193542129193cea81989f48bd07c41205034815e61ad8b`. All sixteen QA files match the before/after maps and current bytes, including driver `f76b288ea86e61809b0dd25c015fd25e84320b6171405b2f4fcfc69746354744` and manifest `ab1db8b940ae30499c23d69d45855e877013e472d8f98655e176d2e842f345cc`.

The checked driver creates a private mode-0700 runtime, withholds unvalidated test captures, publishes raw streams only after strict acceptance, validates runtime identity/mode before deletion, and records terminal removal. The successful summary records `private_runtime_removed=true`; every owned command group's absence is recorded. I did not probe that private runtime. The ephemeral binary hashes are child-recorded provenance only; binaries were not part of this public-evidence review or uploaded artifacts. The SDK installation receipt separately records a 66,999,944-byte archive, SHA-256 `9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec`, and 16,715 extracted members; actual subsequent compiler execution is established by the native command/build receipts.

## Boundaries retained

This is actual local native Linux evidence, with no claim of a hosted CI job, formal approval, other platform, whole-project suite, browser/assistive-technology result, integration composition, or resulting-main qualification. The prior hosted snapshots had no observed runs; a workflow GET 404 does not establish its cause. Coordinator retirement, global ownership reconciliation, L9/foreground status, holds, product refs, PRs, merges, and publication authority remain separate from this runtime disposition.

The fallback test proves escaped/unlinked rendering with test-owned rows; production synthetic-input mapper guarding remains source-reviewed. The HTTP non-party privacy assertion exercises a same-network 404, not runtime cross-network execution. The focused normal/race evidence does not expand those limits. The reviewed adapter/source assessment and existing service authorization boundaries remain the basis for claims beyond the executed cases.
