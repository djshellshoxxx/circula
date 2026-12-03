# Independent native-Mac QA implementation review

Status: **final static review approved for the bounded claimed QA proposal at the exact hashes below; no remaining implementation blocker found**. Only this review file is written by this reviewer. No native execution, compilation, browser, Go command, installation or publication was performed. This approval is not a native acceptance result or product integration authority.

Claim: `fa33aa7f0dd6f9ccb8d4d2a3abbeb0c266664103`. Source objective and limits are recorded in `feasibility-review.md`.

## Draft identities reviewed

| File | SHA-256 |
| --- | --- |
| `native_mac_qa.py` | `7e3f7cf52d67ac0c41ffdc26c7ad02a728999f3ccb12fbd19c8956ad3e485a7a` |
| `circula-isolated-confirmation-mac-qa.yml` | `168e6516fdb3af1848cac71745099e3f47c28517adb59c3ee62dabe7bd81aa4e` |

These draft hashes are not final approval bindings.

## Findings corrected before final approval

1. Add the coordinator branch constraint to the path-specific push trigger. The draft path-only filter also permits the matching receipt path on another branch.
2. Reject an inherited nonempty `CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH` before source snapshots, in addition to removing it from execution environments.
3. Force, record and assert `GOWORK=off`. An exact GOMOD path alone does not exclude an inherited workspace affecting dependency resolution.
4. Confirm the root-requested guarded removal of only the fresh owned mode0700 private subtree after process cleanup, binary hashing and source checks, retaining top-level evidence on success or failure. The reviewed YAML already lists only top-level JSON/JSONL/log globs; retain that whitelist and never upload the private subtree.

Independently reread the repaired Python, YAML and complete README. All four findings are resolved. The workflow now requires `automation/circula-coordinator` and the exact owned receipt path. The marker guard runs before `source_checks_started`, and finalization avoids source snapshots when that early guard rejects execution. GOWORK is forced off, recorded, requested from go env and asserted. The fresh private work directory is mode0700; cleanup verifies its exact output/private path, original device/inode, mode, source/payload exclusion and absence of every known subprocess group before removing only that subtree. Cleanup failure fails qualification and preserves top-level evidence. Upload remains limited to the three top-level JSON/JSONL/log patterns; it does not include private binaries, index, build temporaries or SQLite fixtures.

## Sound draft controls

The draft pins main15733 and the immutable complete patch/implementation manifest; uses a private Git index; verifies clean baseline, base tree, exact EA9 prepared tree, exact ten changed paths, frozen modes/blobs/byte digests and unchanged real HEAD/config/index/module files. Independent inventory compares full source contents before and after.

It requires native Darwin/x86_64 and exact Go1.26.11, source GOMOD, native Go host/target and CGO enabled. Both complete package binaries are compiled serially with race and buildvcs enabled. Each binary's recorded build information must identify its package, Go version, race setting, Darwin/amd64, revision15733 and modified=true; binary bytes/digests are retained as receipts rather than artifacts.

Execution uses explicit anchored parent unions and direct test binaries with count1. Exact counters require the same three CLI parents/two subtests (five named cases) and eight confirmation parents/seven subtests (fifteen named cases), each exactly once, with zero failures/skips/race warnings, all event package identities correct and package start/pass framing. The CLI fail-closed child's captured output is not counted as additional outer tests. Failure paths retain raw logs and command receipts; framing audit can reject malformed or unexpected output.

Every subprocess starts in its own session. Cleanup examines and signals only the group whose ID is that Popen's PID, with bounded TERM-to-KILL escalation and an absence assertion. Timeout receipts, process IDs, cleanup signals, exit codes and output byte digests are recorded. No broad process-name matching is used.

The runner has a 3000-second global budget inside a 52-minute step and 60-minute job. Module preparation maxima total420seconds; two compile maxima total1800seconds; test maxima total600seconds, plus small probes/Git operations. The global cap bounds their aggregate and process cleanup. The nominal job reserve is shared by checkout/setup and finalization/upload, not ten minutes of guaranteed upload alone. Platform delay/outage or external cancellation is not proven away by static review.

Reviewed action versions are immutable SHAs; both checkouts disable credential persistence; workflow permissions are contents-read; concurrency does not cancel an active run. No browser/npm/default global setup is invoked. Complete-package compilation is distinct from execution of all tests. The earlier initialization review found no TestMain or test-file init; command/route registrations do not invoke held tests. No held-feature activation, product ref mutation, publication, main-green assertion or native runtime success follows from this design review.

## Final exact-hash approval

| Reviewed final file | Bytes | SHA-256 |
| --- | ---: | --- |
| `native_mac_qa.py` | 25349 | `163124f22a667fb7ec8b200d92f82d65e984f1c603475438891400579ba570b0` |
| `circula-isolated-confirmation-mac-qa.yml` | 2363 | `407f6d4459c6412e81252c7aa18b8023169fe0c40b40d40c0e1a54a094a532e2` |
| `README.md` | 10453 | `1f46028fb226ce9ff81a4b96ee610aab2fed365baebbbd8b0b043ab7175b4e98` |

Input digests independently rechecked: complete-main-code.patch remains `369c2923b0c416f03aaf27de1c4e50f46a9a0702d1b00c1e123e14d1a557d532`; implementation.json remains `6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79`. These match the driver's immutable guards.

The writer's validation receipt reports Python AST parsing/in-memory compilation and preinstalled PyYAML BaseLoader mapping checks, with no native/build/test execution. This reviewer read that receipt and independently inspected the final source/configuration; the reviewer did not rerun those checks. Source initialization/held-selection conclusions remain those of feasibility-review.md, with no new runtime inference.

The last driver delta adds a complete prepared-source equality check immediately after each successful compile, before binary build-info inspection or test execution. This check is sound and prevents a source/module mutation during compilation from reaching runtime. The reviewer reread the driver after that delta and rehashed all three files; the writer then explicitly confirmed this exact driver hash frozen with no further implementation writes. The superseded intermediate `3c9898d8` driver is not an approval binding.

The final README accurately presents a proposal, records exact source/selection/deadline/cleanup/evidence scope and instructs observation of actual native job receipts. Approval binds only these final frozen hashes; publication must reject a mismatch. Any subsequent implementation change requires a new review binding. Native success, actual completed stage counts and source/process integrity must still be established by the resulting native job, not this review.
