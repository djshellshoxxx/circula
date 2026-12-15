# Independent CPS-007 budget qualification on Go 1.26.12

On 2026-12-14, the existing budget adapter and two maintained qualification harnesses passed independent native execution on the repository-required Go 1.26.12 toolchain. The unchanged, clean full checkout was pinned to PR167 head `1eceb816c987e1153cd57fcfd77213e271726682`, tree `f0bcf00ab1bcb1ffd4ac8b57997d667a9b3dd85f`, based on actual main `29a2a2714bf426e642245fa445b905baaa4a36a9`.

This adds required-toolchain evidence for this budget slice. It does not transfer the CPS owner's earlier Go 1.23.2 temporary-module results to the whole current PR. The CPS owner retains implementation and PR167; no application source, PR, workflow, policy or activation setting changed.

## Executed checks

| Maintained profile | Normal binary | Race binary |
| --- | --- | --- |
| Fixed serial traces | 6 traces, 22 steps | 6 traces, 22 steps |
| Trace negative controls | 10 detected | 10 detected |
| Arithmetic model comparisons | 12,288 small + 12,288 boundary + 6,000 seeded generated = 30,576 matches | Same profile, 30,576 matches |
| Reference-model mutation controls | 5 detected | 5 detected |

These are per-binary profile counts, not distinct named Go tests or a fresh aggregate of other CPS/Core results. The five model controls mutate the reference decision table, not the Go implementation. Fixed traces carry state between steps; the arithmetic profile checks single transitions against the model. Invalid-prestate Release behavior is recovered source behavior, not approval to change economics.

Two controllers exited zero. All 12 controlled child commands exited zero: Go/module and import binding, host `cc --version`, two explicit adapter builds, two build-info reads, two trace runs, explicit adapter vet, and two model runs. Supplemental model execution reused the exact previously reviewed binaries and performed no additional builds. Outer harness stderr was empty. Both harnesses capture nested native stderr internally without forwarding or archiving it; the budget controllers inherited `GORACE` without recording its effective value. This evidence therefore does not establish absence of native race diagnostics. Actual race instrumentation, observed successful process exits and comparison results remain established. These serial cases do not establish concurrent stress coverage or exhaust the int64 domain.

## Source and binary binding

The adapter has `//go:build ignore`, so it was built and vetted explicitly by filename. It imported `internal/econ` from the pinned full checkout under its unchanged `go.mod`; no reduced temporary module was used. Commands set explicit `GOROOT`, `GIT_DIR`, `GIT_WORK_TREE`, local toolchain, offline module proxy, read-only module inputs and `-buildvcs=true`. Build information reports actual Go 1.26.12, linux/amd64, CGO enabled and `-race=true` for the race binary.

Both named-file binaries omit VCS revision/dirty fields despite enabled stamping. This is recorded as a qualification limit, not a stamped-binary pass. Exact source/import binding, whole-checkout hashes and binary hashes provide the observed provenance. The host `cc` version check does not independently establish the Go build's C compiler provenance.

| Binary | SHA256 |
| --- | --- |
| Normal | `49e78a6904b0bdd524695fc92ca48632588eb8bb3ba53f6a2e659aed981c998f` |
| Race | `fd1d0d8d9552576998de51414b59b624a66a671c3cee1ffd1d96da21eff50e22` |

All 2,335 tracked source files and 15,066 SDK files matched before/after and independent current readback. Own HEAD/index/clean status, original checkout HEAD/index/status/seven dirty-file hashes, and reused binary guards passed. This preserves the measured original baseline, not a pre-first-status or whole-host invariance claim. SDK/module/cache preparation is recorded in the [fresh setup evidence](../2026-12-14-fresh-git-sdk-resume/README.md); owned mutable compiler caches remain retained.

## Execution bounds and review

Before each controlled child: at least 1 GiB free disk and 3.5 GiB host available memory. One-second samples abort below 512 MiB disk or 2 GiB host memory. Build/vet deadline 600 seconds, trace 120 seconds, model 180 seconds; no abort occurred. Minimum observed across commands: 5,932,371,968 bytes disk and 6,427,086,848 bytes host available memory. These observations are not future admission guarantees. Shared host/cgroup visibility is limited, Go memory limit is soft, full scans/syscalls are not interruptible wall-clock bounds, and process-group absence is limited to the visible namespace. Uncatchable controller loss, the small spawn/assignment interval and repeated signals remain limitations.

Independent prelaunch and actual-output review checked controller bytes, 24 private raw files and their receipt hashes/sizes, results, build information, binary hashes, source/SDK/current guard readbacks and original dirty-work preservation. Raw files and full private manifests are retained locally with restrictive permissions and excluded here. This is actual local review, not durable raw reparse or formal approval. Public receipts preserve command/output hashes; controllers and selected Git blob/source hashes are included.

No full-project/full-CPS suite, all-adapter qualification, CI wiring, native Windows/macOS, browser/device, security audit, mechanized proof, protocol adoption, activation or release acceptance is established. Agent review does not replace formal approval. Main and foreign integration ownership remain unchanged. Further integration requires the recorded owner, exact published combination and its required gates.
