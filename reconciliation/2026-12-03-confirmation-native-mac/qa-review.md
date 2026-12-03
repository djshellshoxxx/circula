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

## Native attempt 1: preparation failure and revised-QA review pending

The preceding exact-hash approval is preserved as the historical static approval for the first published proposal. Actual run `47179212616`, artifact `15760443626`, failed during source preparation. Original ZIP is 10,430 bytes, independently rehashed here as `985f45fe36cfba8bd741d0bb2aa80c6efc4c3decbd1b4159313d8513e25d0e7e`; the original job log hashes to `25b95d611ea23e309c8028c01e8cf1a4ad6d02eacc8e38678ee606a1a6f5da37`. Original files remain unchanged. Root collected and verified the artifact members; this reviewer read the extracted original receipts/logs and rehashed the original ZIP/log without rerunning the job.

Exact HEAD15733, base treeb0ab, clean status and complete 2,241-file baseline inventory passed. `private-index-read-tree` exited0. The next command, `git apply --index --check`, exited1 without timeout, reporting `does not match index` for the seven tracked patch paths. All three proposed new paths remained absent. The final source inventory is byte-for-byte represented by the same whole tree, per-file-manifest digest, module digests and real HEAD/config/index metadata as baseline. Every recorded process group was absent after cleanup; `private_tmp_removed=true`.

There is no prepared `source-before` receipt, driver SDK/native-Go-env verification, module preparation, compilation, binary result or selected test execution. `results` and `binaries` are empty. The setup-go action's installation/version output does not substitute for unexecuted driver build/native assertions. This is a preparation failure, not a product regression or native-test acceptance result.

The inventories rule out changed source content/modes as the recorded cause. The `--index` error after a newly read private index is consistent with metadata/stat bookkeeping; the exact lower-level cause is an inference, not independently reproduced here. A bounded QA-only repair can check/apply the patch against the private index with `--cached`, verify exact EA9, then separately check/apply against the already exact-hashed working tree and require its complete EA9 inventory and exact ten-path postimages. It must preserve real index/HEAD/config/module equality, all existing runtime and selection assertions, timeouts, process cleanup and failure evidence. No source/test assertion changes or unchanged retry is justified by this failure.

Revised driver and README approval is pending the writer's new frozen hashes. The preceding hashes approve only the historical first proposal; they do not approve unseen edits or relabel attempt1 as a pass.

## Revised preparation: final static approval after attempt 1

The pending revised review above is now complete. **No remaining implementation blocker was found for the changed QA-only proposal at these frozen hashes.** This approval permits only the same claimed isolated qualification objective; it is not a native runtime result, an unchanged retry, product integration authority or main acceptance.

| Revised frozen file | Bytes | SHA-256 |
| --- | ---: | --- |
| `native_mac_qa.py` | 25602 | `177a9aa75d74b74cd43f44abdbeebc5cab5e7d48ba6092ec019821ad08487730` |
| `README.md` | 13002 | `2cb1d6829a1355fa4dc3a3807dd936b8dd8a50a993026bcfdb5361fcfae6a186` |
| Unchanged workflow YAML | 2363 | `407f6d4459c6412e81252c7aa18b8023169fe0c40b40d40c0e1a54a094a532e2` |

The reviewer read the changed preparation code and independently reversed only its two `--index` to `--cached` substitutions and three inserted lines in memory. The reconstructed bytes hash exactly to the original approved `163124f22a667fb7ec8b200d92f82d65e984f1c603475438891400579ba570b0` driver. This independently proves that no other driver code, positive test selection, exact five/fifteen identity set, assertion, Go/compiler setting, source/postcompile guard, cleanup rule or deadline changed. This was a source-text/hash comparison, not execution of either QA driver or any Git apply/build/test command.

The revised order is sound: exact clean baseline inventory and HEAD/tree/status; cached check/apply in the private index; private write-tree must equal EA9; full baseline/real HEAD/config/index must still be unchanged; separate ordinary worktree check/apply; complete prepared source must equal EA9 with exactly the same ten changed paths and frozen modes/blobs/byte digests. All pre-module, precompile, postcompile-before-runtime and exit-integrity checks remain. The cached proof checks the index content without relying on working-tree stat freshness; the separately inventoried worktree supplies the content/mode equality needed for runtime. No error is ignored or converted into a pass.

The extra worktree commands each retain the existing ten-second Git-command bound and global budget. Stage execution remains serial and unchanged otherwise. Failure receipts and the bounded process-group/private-subtree cleanup remain intact. A new native attempt must still pass the actual preparation and all selected race tests before qualification can be reported.

The revised README accurately preserves attempt1's preparation failure, original artifact identity and lack of driver Go/build/test stages. It now explicitly acknowledges that the preceding setup-go action did perform installation/version/environment reporting; this distinction was checked against the original job log. Stat-cache causation remains labelled as inference. The revised writer-validation receipt, SHA256 `61769a86998632a5c91db16999049f5c0e7c6a60bf7e0d5d7186d580c9c2c291`, reports only syntax/static checks and no revised-driver execution. This reviewer read that receipt without rerunning the QA driver.

Patch, implementation manifest and YAML digests were independently rechecked unchanged. Original attempt1 bytes and historical review/approval sections remain preserved. The writer explicitly confirmed revised driver/YAML/README frozen with no further edits; final rehash matched the table. Publication must reject any mismatch. Only this review file was written by the reviewer; no new native execution, source mutation, build, browser, installation or publication occurred here.

## Native attempt 2: completed CLI compilation, reader failure before tests

The preceding two approvals remain historical static-review records. Actual attempt2 artifact `15763650583` is 24,308 bytes, independently rehashed as `5ed1e9fab6b89d15feda3cc2f7b49f73014abfbee03a297881f8175575e2338a`. Root verified its 52 members; this reviewer inspected the original extracted stage/source receipts and raw build information without rerunning native commands.

The changed preparation succeeded: exact private and working EA9 tree, exact ten-path postimages, native Go1.26.11 Darwin/amd64, CGO1, GOWORKoff, exact source GOMOD, module download and module verification all passed. Complete `cmd/circula` race compilation exited0 in 296.006seconds without timeout. Its recorded `go version -m` subprocess also exited0, with raw stdout SHA256 `93e27872e883f69d1375042c998706cc8f165bdc735b51d0dbb1672b3d318875`.

The QA reader then rejected the CLI binary because it uniformly expected package plus `.test`. Actual raw CLI path is exactly `github.com/djshellshoxxx/circula/cmd/circula`, with no `.test`. All eight other existing Go/race/CGO/target/VCS requirements are present in that raw record. This is a reader expectation defect, not a compiler or product assertion failure. The original selected Linux CLI race capture also records the main-package path without `.test`; the prior actual Linux web race capture records `github.com/djshellshoxxx/circula/internal/web.test`. These recorded roles support a strict role-specific path expectation, not accepting both suffixes indiscriminately.

EA9 source-before/source-after receipts have the same 2,244-file manifest digest, whole tree, ten exact entries, real HEAD/config/index and module hashes. `prepared_source_unchanged=true` and `private_tmp_removed=true`; recorded owned process groups were absent. No CLI test, web compilation or web test ran. Results/binaries maps are empty because the reader failed before storing its binary receipt. The completed CLI compile stage is evidence of that stage only; it does not turn attempt2 into selected-test or whole-milestone acceptance.

A QA-only reader repair should require a single parsed path field equal to the exact role mapping: CLI main package without suffix; web package with `.test`. It must retain all other build-info requirements and exact source/selection/deadline/cleanup controls, and include recorded positive and wrong-path negative reader checks before another changed attempt. New frozen bytes and checks remain pending review below; attempt2 is not relabelled as a pass.

## Role-specific reader: final static approval after attempt 2

The pending reader review is complete. **No remaining implementation blocker was found at these frozen hashes.** This is approval of a changed QA reader for the same bounded native objective, not selected native-test acceptance or approval of an unchanged retry. Both prior approval tables and both original failed attempts remain historical records above.

| Frozen reader-repair file | Bytes | SHA-256 |
| --- | ---: | --- |
| `native_mac_qa.py` | 26373 | `47af9267afc839545b7906e9329f59c4264b0d1e8521fe213a844e728a265019` |
| `README.md` | 15571 | `daa04d99dba4663e8441144845091e92903bc3e346b8e6b57226cb85e07cd17a` |
| `writer-validation.json` | 8639 | `a79ede3fc718cb09a5753d81b5312191fbc44c508e988ca8e4fcb2dd57dfb6c8` |
| Unchanged workflow YAML | 2363 | `407f6d4459c6412e81252c7aa18b8023169fe0c40b40d40c0e1a54a094a532e2` |

The reader first validates the exact canonical role/package pair. It accepts exactly one correctly framed tab-separated `path` record with three fields and requires its complete value to equal the role-specific expectation. CLI requires the main-package path without `.test`; web requires its library test-package path with `.test`. Missing, duplicate, conflicting, malformed, wrong-module, sibling, prefix-extension and wrong-suffix records fail. Accepted path is recorded in binary metadata. This replaces the incorrect uniform path substring check with a stricter semantic path check; it does not accept either spelling interchangeably.

The reviewer independently extracted only the pure `require` and `parse_build_info_path` functions from the final Python AST and executed them against the actual attempt2 native CLI record and prior actual Linux web record: two positives passed. Seventeen independently constructed wrong-path/role/framing negatives were rejected, covering wrong modules, CLI library suffix, web missing test suffix, siblings, prefix extensions, trailing components, missing and duplicate records, conflicting duplicates, extra path fields, wrong package argument and unknown role. The Linux web input validates only its recorded path spelling and supplies no Darwin acceptance. No Qualification object, driver, Git apply, Go command, native binary, build or test suite was executed by these reader checks.

The reviewer also independently reversed only the helper/call/accepted-path metadata change and its separator whitespace in memory. The reconstructed bytes hash exactly to the previously approved `177a9aa75d74b74cd43f44abdbeebc5cab5e7d48ba6092ec019821ad08487730` driver. All eight other mandatory Go/race/CGO/native target/VCS checks remain byte-unchanged, as do source/preparation/postcompile integrity checks, positive five/fifteen case sets, test assertions, deadlines, process cleanup and artifact rules. Independent comparison of original attempt2 prepared before/after JSON receipts also passed.

The README and validation receipt accurately distinguish attempt2's successful complete native CLI race compilation from its reader rejection and unexecuted selected tests/web compilation. They preserve attempt1's preparation failure, original artifact identities and role-specific record-only checks. The writer confirmed all revised files frozen; final hashes were rechecked against this table. Only qa-review.md was written by this reviewer. Root must reject publication if any frozen digest differs, and observe actual future native results without relabelling either failed attempt or inferring unexecuted coverage.
