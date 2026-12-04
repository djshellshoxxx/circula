# PER-016 departure blocker links — independent hosted artifact review

**Approved: both subsequently discovered hosted runs establish the same bounded focused native Linux qualification. No unresolved actionable artifact/runtime finding.** I independently checked the two original ZIPs, all extracted public evidence, source snapshots, command receipts, and test streams. I did not rerun Go/tests, query or mutate remote state, inspect private runtime captures, or rehash ephemeral binaries.

## Corrected execution status

The coordinator's later provider discovery identifies successful run `47242012280`, job `144735089072`, QA head `03880…` (created 2026-12-04 01:16:39Z, updated 01:21:16Z), and successful run `47242253279`, job `144737296733`, QA head `fa084…` (created 01:18:08Z, updated 01:25:14Z). This review verifies the actual downloaded evidence under those run/artifact identities; it does not independently repeat the provider metadata query.

These actual executions supersede any interpretation that the earlier empty run queries and workflow GET 404 established that no hosted run would occur. Those earlier observations remain historical facts only; their cause is unproven. Retirement of the owned coordinator workflow did not prevent execution from the earlier push events. `runtime-review.md` remains an unchanged historical review of the separate successful local run; its no-hosted-run context must now be read with this correction.

| Run | Artifact | Original ZIP bytes | Original ZIP SHA-256 |
|---|---|---:|---|
| 47242012280 | 15792120848 | 976,512 | `a115eb964fea118e2fc4f41d4c0774d2282519e1027837e8113d49fcb00e9966` |
| 47242253279 | 15791673868 | 976,716 | `27d55343ec38eb92bc185d20fc3097de500258c33214fccdbffbe6d94334da12` |

I recomputed those original ZIP identities. Each ZIP has exactly 137 unique ordinary top-level PUBLIC members, matching its recorded manifest. Every member's CRC32, byte length, SHA-256, and extracted bytes agree independently. The manifests record provider-digest agreement; I verified their byte bindings to the downloaded ZIPs. There are no binary artifacts in either bundle.

## Actual test and command evidence

Both runs execute exactly the same twenty manifest names, once per phase: eight parents and twelve subtests. These are repetitions of the same focused selection, not additional unique tests. In each run, RED has 15 named PASS and exactly five named FAIL: disputed-trade, last-administrator, MFA-required-administrator, stale-preview, and their parent. The four leaves emit exactly one `departure blocker link is missing` assertion each. Consent/CSRF, fallback, and existing selected regressions pass. GREEN normal and race each have 20 PASS, zero FAIL/SKIP, and no race warning or runtime/incomplete-test marker.

I independently parsed all six JSONL streams and checked exact named run/final counters, expected outcomes, one correct package final per stream, permitted framing/fields/names, and safe output. Only Go framing and the exact four RED assertion diagnostics appear. All six streams match their result receipt, summary, and command byte/hash bindings. All 120 separate public stdout/stderr logs per run match their recorded lengths and hashes.

| Run | Phase | Complete-package compile wall time | Focused command wall time | Focused package elapsed |
|---|---|---:|---:|---:|
| 47242012280 | RED normal | 20.416 s | 1.970 s | 1.245 s |
| 47242012280 | GREEN normal | 3.573 s | 1.318 s | 1.280 s |
| 47242012280 | GREEN race | 60.262 s | 15.452 s | 15.371 s |
| 47242253279 | RED normal | 22.714 s | 2.520 s | 1.926 s |
| 47242253279 | GREEN normal | 5.027 s | 2.020 s | 1.930 s |
| 47242253279 | GREEN race | 82.806 s | 21.366 s | 21.258 s |

Each summary contains 63 commands with 63 unique owned process groups, all reported absent after cleanup. The only nonzero command is the expected RED test, exit 1; all compiles and GREEN tests exit 0. Gofmt is empty and exits 0. Web vet is empty and exits 0, taking 7.081 s and 10.440 s respectively. Both summaries record terminal private-runtime removal.

| Run | RED JSONL SHA-256 | GREEN normal JSONL SHA-256 | GREEN race JSONL SHA-256 |
|---|---|---|---|
| 47242012280 | `4b160c539d352d4c7fde5d99d8049f1ef9075d16e36ae08377ede418fed292eb` | `e0d6ba3ebf9a4f4f9d32da5fc7338a2993b45fad755ee628a92a5c0a315f75f6` | `e27a806b4b16b461220fcdd85b1ef2e1cccc6ac1b9d2af9874aaad1d8fcb9faf` |
| 47242253279 | `d4af153e9cee49d0b2887fbe925e476c757c3370a2c59d030b233b5ab939f8a5` | `2333f2d0c5932f742a2a53622b9cf1886cbce7ec868b019a1589fadf25ea0241` | `3fad155acabea4e5f6b41ff45309e8a28b160cbdb65fdf7fd6c10d998e488c5d` |

Summary SHA-256 values are `99052c5a5a9a0696749f0e9a9b6e1dd7c026c621c984e8f504a6c3b792cc93bb` and `1892090594fb36752fb7a329559282cdf026f20e980419222c624c8ef7a6d3ac` respectively.

## Provenance and immutable guards

All six complete-package compiles use `go test -c -buildvcs=true -p 1 … ./internal/web`; only race compiles add `-race`. All six build-info outputs identify Go `1.26.11`, the web test package, Linux/amd64, CGO 1, `vcs=git`, revision `15733e653554c9d189a1055d4699c44a05ab1b01`, and `vcs.modified=true`. Only the two race binaries have `-race=true`. Go env confirms native host/target Linux amd64, exact owned source `go.mod`, `GOWORK=off`, empty GOFLAGS, `GOTOOLCHAIN=local`, and default `GOSUMDB=sum.golang.org`. The runners report AWS kernel `7.0.0-1018-aws` and Azure kernel `7.0.0-1020-azure`, respectively. HOME preservation and absent denylist marker are recorded; inherited Git-selector lists are empty.

In each run, every RED before/compiled/after map has the same 2,247 entries and tree `ac6733b59a8c86a6dbced4eae348e2554de94deb`. Every GREEN before/normal-compiled/race-compiled/after map has the same 2,247 entries and tree `5cf4bc82b20b2785723073fb4378f7f7f9a12001`. All snapshots retain pinned real HEAD and main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`; real HEAD/index/config byte/hash maps remain identical within each run. The RED-to-GREEN map delta is exactly `internal/web/h_gov.go` and `internal/web/templates/leave.html`.

Both frozen test postimage hashes match the manifest in every RED/GREEN snapshot: departure test `eea53786202e8839ef3af2148ed9124f495760b51e309518076a7378195518c0` and catalogue test `0be78cc9ab5451b227193542129193cea81989f48bd07c41205034815e61ad8b`. Both runs bind source-manifest `ab1db8b940ae30499c23d69d45855e877013e472d8f98655e176d2e842f345cc` and driver `f76b288ea86e61809b0dd25c015fd25e84320b6171405b2f4fcfc69746354744`.

The first run's fifteen-file QA before/after maps are identical; the second run's sixteen-file maps are identical and match current QA bytes. Across those QA snapshots only the QA manifest, trigger receipt, and addition of the final QA review differ. The first historical QA manifest/trigger therefore correctly differ from current bytes; this is not in-run mutation. All other first-run QA files match current bytes. The reviewed driver enforces private mode-0700 runtime identity/mode before cleanup and publishes focused raw streams only after strict acceptance. Actual successful receipts report private runtime removal and all group absence; this review did not probe the private runtime. Binary hashes remain child-recorded provenance rather than independent post-cleanup binary verification.

## Scope retained

These are two actual hosted focused normal/race qualifications in addition to the separate local qualification. They establish complete web-package compilation and execution of the selected twenty names. They do not establish full-suite, whole-project, broader platform matrix, browser/assistive-technology, practical `8fafd…` composition, current-main, resulting-main, formal/protection, product-ref, PR, or merge qualification. Global owner/foreground/L9 reconciliation and holds remain separate.

Fallback hostile/malformed rendering uses test-owned rows; production synthetic mapper guarding remains source-reviewed. The non-party HTTP case executes a same-network privacy-preserving 404, not cross-network runtime execution. Duplicate successful runs do not broaden those evidence limits.
