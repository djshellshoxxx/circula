# Independent CPS-006 controller qualification on Go 1.26.12

The existing ignored controller adapter and two maintained harnesses passed independent native qualification on 2026-12-14, using required Go 1.26.12 in the unchanged full repository module at PR167 head `1eceb816c987e1153cd57fcfd77213e271726682`, tree `f0bcf00ab1bcb1ffd4ac8b57997d667a9b3dd85f`. Actual main remained `29a2a2714bf426e642245fa445b905baaa4a36a9`.

The CPS owner retains the implementation and PR. This work adds bounded required-toolchain evidence; it changes no source, policy, adoption setting, application wiring, PR or CI configuration. The frozen controller uses main's `econ.input.v2` behavior, not the separately prepared, unmerged Core domain-v3 repair.

## Executed profiles

| Existing profile | Result per normal/race binary |
| --- | --- |
| Persistent four-category fixtures | 3 fixed vectors + 72 prior-map permutations |
| Category projections across those 75 candidates | 300 |
| Semantic refusal controls | 4 |
| Expected-output mutation controls | 4 detected |
| Generated differential profile | 1,010 accepted, 6 rejected; includes 1,000 generated requests, seed 167006 |

These are separate profile counts per binary, not distinct named Go tests or an aggregate of other CPS/Core qualification. The four output controls change expected candidates, not the Go implementation. Fixed permutations are bounded to the four-category fixture. Generated cases also exercise Unicode ordering, map ordering and uint64 versions, within the maintained safe-JSON-integer interchange profile. This is not full int64 interchange, all category volumes, all architectures or exhaustive input-space proof.

The controller and all 12 controlled child commands exited zero: Go/module binding, import binding, host `cc --version`, two explicit builds, two build-info reads, fixed and differential harnesses for each binary, and explicit adapter vet. Both binaries were hashed immediately after building and remained unchanged through their profiles and final verification. Source assertions and fixtures were unchanged; no cases were excluded.

## Binding and race evidence

The `//go:build ignore` adapter was explicitly built/vetted by filename with `-buildvcs=true`, actual Go 1.26.12, explicit own `GIT_DIR`/`GIT_WORK_TREE`/`GOROOT`, local toolchain, offline proxy, read-only module inputs and Linux amd64 CGO enabled. GOMOD and `internal/econ` import directory were bound to the full pinned checkout. Build information confirms `-race=true` for the race binary. Named-file binaries omit VCS revision/dirty fields despite enabled stamping; this does not establish VCS-stamped binary acceptance. Source and binary hashes preserve the observed binding. The host `cc` version check does not independently establish the Go build's C compiler provenance.

| Binary | SHA256 |
| --- | --- |
| Normal | `6ba2604daf9b84712d2f97cf3dce59bfcaace18cd29811fca3d735c2c228a85c` |
| Race | `16700d168f14fbb7f544bf0decb156c41afacb140d8b45d34bab8450c7a14903` |

This controller explicitly sets `GORACE=halt_on_error=1 exitcode=66`. Both harnesses inherit it into native subprocesses and use `check=True`, so detected races fail the exercised profile. The harnesses capture native stderr internally without archiving it. Empty outer stderr alone is not an absence-of-native-diagnostics proof. These serial requests do not establish concurrent stress coverage. The related [budget record](../2026-12-14-cps-budget-traces-go12612/README.md) is clarified in this publication: its earlier inherited GORACE value was not recorded, and this new explicit policy does not apply retroactively. No closed budget execution was repeated.

## Preservation, controls and review

All 2,335 tracked source files, 15,066 SDK files, own HEAD/index/clean status and original checkout HEAD/index/status/seven dirty-file hashes matched before/after and independent current readback. Selected 16 source bindings include Git blob SHA1, SHA256 and byte counts. The measured original baseline is preserved; this is not a pre-first-status, all-original-clean-files or whole-host invariance claim. Owned compiler caches remain mutable and retained. [Fresh toolchain provenance](../2026-12-14-fresh-git-sdk-resume/README.md) is separate from runtime acceptance.

Admission requires 1 GiB free disk and 3.5 GiB host available memory before each controlled child. One-second samples abort below 512 MiB disk or 2 GiB host memory. Build/vet deadline 600 seconds, harness 180 seconds; no abort occurred. Minimum observations: 5,943,709,696 bytes disk and 4,975,472,640 bytes host memory. These are snapshots, not future readiness. Shared host/cgroup visibility is limited; Go memory limit is soft, full scans/syscalls are not interruptible wall-clock bounds, and process-group absence is limited to the visible namespace. Uncatchable controller loss, the small spawn/assignment interval and repeated signals remain limitations.

Independent prelaunch and actual review verified exact controller bytes, 12 receipts/24 private raw files, results, build information, binary/source/SDK/current guard hashes and the budget evidence clarification. Private raw/full manifests are retained locally with restrictive permissions and excluded here. Actual local review is not durable raw reparse or formal approval.

No full-project/full-CPS suite, reward-adapter qualification, all-platform/browser/device coverage, CI wiring, security audit, mechanized proof, policy adoption, activation or release acceptance follows. Main/integration ownership and held boundaries remain unchanged. See [the current checkpoint](checkpoint.md) for remaining ownership and qualification gates.
