# Prepared macOS qualification for the confirmed link callers

This profile is prepared locally with `request.json` set to `PREPARED_NOT_OPEN` and `launch_authorized: false`. Its Python mock checks do not establish Go formatting, compilation, SDK readiness, or native execution. Root retains claim, publication, and launch authority. Native cold builds must wait for the Linux lane to become terminal.

The candidate is tree `942eb30bec25c5a236aaeb8d6af31b91702f837a`, containing 2,710 tracked paths and the same 17 payload files as the frozen Windows and Linux profiles. All ten modified-file preimages come from original source `6e7c999b7c02ff4f3f85256b68235c8f923a921f`, tree `5ab754376332c0ca38c0925766450594730c73a0`. This profile adds no production patch or policy change.

The native target is `macos-15-intel`, Darwin amd64, Go 1.26.12, CGO enabled. Normal and race executions each require this accounting:

| Observation | Required per mode |
| --- | ---: |
| Selected root PASS identities | 27 |
| Subtest PASS identities | 31 |
| Total test and subtest PASS identities | 58 |
| Package PASS terminal | 1 |
| Total terminals | 59 |
| Skips or failures | 0 |

The previous 26 roots and 31 subtests remain exact. The added original root, `TestZeroFileRefusesReplacedName`, retains its ordinary-file zeroing positive and replacement-refusal assertions. Native GoList must select `fileident_unix.go`, `fileident_link_other.go`, and the original hardening test file. The Windows helper, C4 Windows controls, and Windows direct-hardlink test remain present in the candidate tree and must be build ignored on Darwin.

The controller preserves the closed Mac V2 process-group runtime, EPERM failure behavior, complete RAW receipts, resource observations, source manifests, six SDK hashes, VCS stamping, module binding, readonly formatting, serialized SQLite warm build, normal/race oracle, and final integrity gates. The new adapters bind the source, 17 payload pins, ten original preimages, selection counts, Unix GoList files, and nested actual workflow location.

Capacity admission retains the native `/usr/bin/vm_stat` query and its free-plus-inactive page-count heuristic. Purgeable pages are excluded. The heuristic is neither immediate availability nor a reservation. Its two-second query timeout and post-capture size guard remain cooperative limits. Process-group cleanup cannot contain descendants that escape the group.

The workflow path is `.github/workflows/circula-backup216-singlelink-macos-native.yml`. Its exact launch message is `Qualify isolated PR216 confirmed link callers macOS 20261226`. The receipt prefix is `reconciliation/2026-12-26-backup216-singlelink-repair/macos-profile`; admission resolves the actual workflow from the receipt repository root.

The entire previous frozen Mac draft was copied byte for byte to `saved-macos-draft1` before this unpublished profile was revised. Linux run `52030912097` exposed a controller inventory-order mismatch before staging or Go tests: Git groups tracked and untracked paths, while the expected list sorts all paths together. This Mac draft had the same comparison. Its repair sorts the actual complete porcelain lines by pathname before strict equality with the unchanged expected list. Status columns, path spellings, duplicates, missing paths, and extra paths remain significant. The staged inventory comparison remains unchanged.

Preparation validation contains 33 author methods covering source/input/workflow mutations, Unix helper and Windows exclusion controls, original-positive-root oracle failures, vm_stat failures and thresholds, cleanup permission failures, and the inventory-order regression. A private real-Git fixture reproduces the retained Linux porcelain bytes exactly; it and the retained-RAW mock pass both inventory gates and stop at the next pinned-tree gate. This does not establish the actual candidate tree or native compilation. `git-fixture-evidence/` retains seven private Git command receipts and fourteen complete RAW streams. Controller runtime and Go/SDK/native controls were not launched. `writer-checks.py` records payload/preimage identities, frozen runtime functions, request pins, source-derived accounting, and draft preservation. Fresh independent prelaunch review remains required.

Selected platform qualification does not establish the full suite, packaged application behavior, E2E setup, production-data behavior, hostile-parent race safety, escaped-descendant containment, physical erasure, formal approval, source adoption, or held activation. The global source and integration owner remains active and unreconciled.
