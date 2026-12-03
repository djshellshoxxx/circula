# Current native Mac acceptance

Attempt 3 is approved for complete native CLI/web race-package compilation and exactly five CLI plus fifteen web selected named passes on frozen EA9 source. No material evidence inconsistency remains. The appended attempt-3 review provides the current result; the two earlier failed-attempt records below are preserved historical evidence and are not relabeled.

---

# Independent native Mac artifact review

Current outcome: attempt 2 is a failed qualification caused by a QA build-info path expectation after a successful native CLI race-package compile. No native selected test ran and no web-package compile ran. The recorded preparation, native SDK/environment, module preparation and CLI compile evidence are sound; no full native Mac pass, product regression, main-green, formal PR approval or integration/publication approval is established.

Claim `fa33aa7f0dd6f9ccb8d4d2a3abbeb0c266664103`; released confirmation evidence parent `aedeb68c`. Existing Linux Go and browser qualification are prior independent evidence, not Mac runtime execution.

Reviewer work was limited to reading the frozen driver/workflow/static review and already produced original ZIP/log/provider/receipts, independently hashing artifacts and comparing extracted bytes, parsing JSON, checking exact source/command identities and the actual failure boundary. No Go command, build, test, browser, probe, installation, source mutation, native commit, remote polling or product action was executed. Only this report was written.

## Attempt 1 retained preparation failure

Run `47179212616`, job `144513437172`, QA `0fad8393e2226c4184583ae91b7fb01b98160946`, original artifact `15760443626`. Original ZIP is 10430 bytes, SHA-256 `985f45fe36cfba8bd741d0bb2aa80c6efc4c3decbd1b4159313d8513e25d0e7e`; original job log SHA-256 `25b95d611ea23e309c8028c01e8cf1a4ad6d02eacc8e38678ee606a1a6f5da37`. The reviewer independently verified CRC, all 21 extracted ZIP members and every summary inventory digest.

Actual `git apply --index --check` exited 1 after private-index read-tree, before any driver SDK/env verification, module preparation, compile or tests. Baseline and final source snapshots are equal at base tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`; all recorded owned process groups are absent and private temporary removal is true. Results/binaries are empty. Setup-go action installation/version/environment output occurred but does not imply later driver stages. Lower-level stat-cache causation is an inference, not an independently reproduced diagnosis. This original failure remains preserved; the subsequent cached-index/worktree separation was a changed QA implementation, not an unchanged retry.

## Attempt 2 provenance and integrity

Run `47181135115`, job `144520398714`, QA `e59ee3e23fddff813af205072f46af8ef0b3f3a6`, original artifact `15763650583`. Supplied provider metadata binds that run, branch, QA SHA, job and artifact digest. Its original `jobs` snapshot records qualification completed/failure and upload completed/success while the overall job was still in_progress during post-checkout cleanup. The subsequent preserved `jobs_final` receipt independently records the same job completed with conclusion failure, including post-checkout and complete-job steps. The earlier capture remains historical; current whole-job terminal failure is now supported. The original job log independently shows the exact QA ref, reader error, step exit 1, artifact ID/run URL and uploaded size.

| Attempt-2 evidence | Bytes | SHA-256 |
| --- | ---: | --- |
| `attempt2.zip` | 24308 | `5ed1e9fab6b89d15feda3cc2f7b49f73014abfbee03a297881f8175575e2338a` |
| `attempt2-original.log` | 39199 | `f579413b95fe991b8f25614b056738171c281f63b80ed0cd1f4282e8d0e366e1` |
| `attempt2-provider.json` (original and final job snapshots) | 5039 | `609568b87e7c50b25285e9a38d54e64b54d833d6a769b68374fc17bb0dba897a` |
| `attempt2/summary.json` | 27732 | `ea81c2f22e8602347e32a8e1c839213f7bd3bfd76821f779fbca32af81725255` |
| `attempt2/source-before.json` | 3263 | `f9a6df0be4764b6c9af5d01e5f4fb99f09d00ee864e794cf31c6a1f0d07f042b` |
| `attempt2/source-after.json` | 3263 | `f9a6df0be4764b6c9af5d01e5f4fb99f09d00ee864e794cf31c6a1f0d07f042b` |
| `attempt2/cli-build-info.stdout.log` | 1617 | `93e27872e883f69d1375042c998706cc8f165bdc735b51d0dbb1672b3d318875` |
| `attempt2/go-env.stdout.log` | 431 | `44c89f8d33fcafb300672d28d3e8e9e7f41074febf4adc55e9082ba54613a4c3` |

Independent CRC verification passes and all 52 original ZIP member payloads exactly match extracted files. All 51 non-summary inventory entries match recorded bytes/digests. Each of the 16 embedded command receipts equals its standalone receipt; all 32 stdout/stderr byte counts and SHA-256 values match. Artifact contains only 20 top-level JSON files and 32 top-level log files, with no binaries, private TMP/index, databases or JSONL runtime stream.

The reviewed published attempt-2 driver was 25602 bytes, SHA-256 `177a9aa75d74b74cd43f44abdbeebc5cab5e7d48ba6092ec019821ad08487730`; workflow 2363 bytes/SHA `407f6d4459c6412e81252c7aa18b8023169fe0c40b40d40c0e1a54a094a532e2`; README 13002 bytes/SHA `2cb1d6829a1355fa4dc3a3807dd936b8dd8a50a993026bcfdb5361fcfae6a186`. These independently matched the frozen static review before runtime artifact collection. The immutable complete patch remains 31483 bytes/SHA `369c2923b0c416f03aaf27de1c4e50f46a9a0702d1b00c1e123e14d1a557d532`, and implementation manifest SHA remains `6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79`.

## Actual native stages and source binding

The nine baseline/private-index/worktree preparation commands all exit 0. Private-index write-tree actually reports EA9. Baseline has 2241 files; prepared source has 2244. All ten frozen-path modes/blob hashes/byte sizes/SHA-256 records equal implementation.json. Prepared whole-entry-manifest SHA `5b056e2a0120c3431fb270172dc862c088d8f47389b475049c1bb115c1e6d427` independently equals the canonical manifest digest of the earlier fully inventoried, independently reviewed exact EA9 source. The hosted receipts retain a whole-tree/all-entry digest and ten detailed entries, not all 2244 entry records, so the reviewer did not independently reconstruct the hosted filesystem itself.

Source-before and source-after files are byte-identical: prepared tree `ea9e4140380d13ebc1757984b7476627cd5a6990`, whole-source manifest digest, all ten entries, real HEAD/config/index and go.mod/go.sum remain equal. Real Git metadata and module digests also equal baseline. Final HEAD is `15733e653554c9d189a1055d4699c44a05ab1b01`.

| Actual command stage | Exit | Wall seconds | Interpretation |
| --- | ---: | ---: | --- |
| SDK version | 0 | 0.024 | `go version go1.26.11 darwin/amd64` |
| Native Go environment | 0 | 0.090 | Native host/target, CGO and workspace verified |
| `go mod download` | 0 | 16.968 | Module preparation completed |
| `go mod verify` | 0 | 5.640 | Raw stdout: `all modules verified` |
| Complete CLI test-package race compile | 0 | 296.006 | Actual `go test -c -race -buildvcs=true -p=1 ... ./cmd/circula` |
| CLI `go version -m` | 0 | 0.062 | Command succeeded; subsequent QA reader rejected its output |
| CLI selected tests | not started | — | Zero named test execution |
| Web compile/build-info/selected tests | not started | — | No web-stage execution |

Driver platform is recorded as Darwin/x86_64, release 24.6.0. Actual Go env reports host and target darwin/amd64, Go1.26.11, CGO_ENABLED=1, CC clang, GOTOOLCHAIN local, GOWORK off and exact checkout GOMOD. Default proxy/checksum values are retained (`https://proxy.golang.org,direct`, `sum.golang.org`). HOME remains `/Users/runner`; task temporary paths are private. SDK SHA `3049d72218e19a5eb3efbdcf607acd8eb49650ade8a3a7a9ebf20e511193cd60` is a runner-recorded hash, not an independent outside-host SDK rehash.

## Build-info reader false positive and absent test framing

Raw CLI build-info contains the exact path `github.com/djshellshoxxx/circula/cmd/circula`. The attempt-2 reader requires that path with `.test` appended, so it raises `RuntimeError('cli binary build-info mismatch')`. Independent comparison confirms every other field required by that reader is present: Go1.26.11, race true, CGO1, Darwin/amd64, git VCS, exact revision15733 and modified true. The failure is therefore the QA path expectation after a successful build-info command; no compile error or product test assertion failure is shown.

The command label `cli-build-info` appears in completed_stages because its subprocess exited 0. That does not imply the reader accepted it. Validation fails before the driver records a binary hash or begins CLI runtime. Summary `results` and `binaries` are both empty, there is no cli-tests/web-tests command receipt, no JSONL stream, no web compile receipt and no named run/pass/fail event to audit. Exact selected intent remains three CLI parents/five names and eight web parents/fifteen names; actual attempt-2 named-test execution count is zero. Compiling the whole CLI test package does not establish execution of those selected tests or its full suite.

Every command receipt records its own PID equal to owned PGID, not timed out, group absent after cleanup and no required cleanup signals. Final cleanup records `private_tmp_removed=true`; guarded deletion follows source integrity checks and known-group absence. No independent universal process-absence claim is made. The private binary was removed and no binary hash receipt was produced before failure; its raw build info and successful compile are preserved, but retained-byte binary rehash is unavailable.

## Current qualification limit

Attempt 2 supports native preparation, module readiness and complete CLI race-package compilation only. It supplies no selected CLI/web test pass, web race compile, native production main execution, browser/npm/global setup, held SEC-026 signal/purge/recovery qualification, whole-Core green or formal integration approval. Prior Linux/browser acceptance remains unchanged and must not be counted as Mac runtime. A role-specific exact build-info path repair and any later native attempt require separately frozen static review and independent actual-artifact review; no future pass is approved or inferred here.


---

# Current independent attempt-3 review and approval

Outcome: approved as evidence of the bounded native Darwin/amd64 qualification: complete `cmd/circula` and `internal/web` test packages compile with race instrumentation, then exactly three CLI parents/two subtests and eight web parents/seven subtests pass once each. This establishes 20 selected named passes, zero failures/skips/race warnings, with the exact frozen source binding and cleanup below. It does not establish full CLI/web suites, whole-project or whole-Core green, native production main execution, formal PR approval, product publication/integration, or qualification of a future published candidate.

Reviewer work for this continuation used only already produced artifact/log/provider/static-review reads, independent CRC/digest/byte comparisons and JSON/JSONL analysis. No native runtime, Go command, build, test, browser, probe, installation, source write, remote poll or publication was performed. Only this report was updated.

## Original provenance and archive integrity

Actual run `47184029749`, job `144530858025`, QA commit `828bfe40e401f2efa61b1b14678e3d33f41e7066`, artifact `15764639867`. Supplied provider metadata binds the exact run/QA/job/artifact and records completed/success for the qualification, upload, post-job steps and overall job. The original job log contains the QA ref and exact artifact ID/run URL/size. This is independent analysis of supplied provider receipts, not a reviewer-performed provider query.

| Attempt-3 artifact | Bytes | SHA-256 |
| --- | ---: | --- |
| Original `attempt3.zip` | 31952 | `a2012b92a059e4e58d4536cd47dbc529b50c04432690f7206f46375d7c29e471` |
| Original `attempt3-original.log` | 37562 | `9798c5679168800da1e37f52526326b79c189a485f7f4b095d0d4bebfce2c14a` |
| `attempt3-provider.json` | 3068 | `8faeed100aa8f0c27cf99d0ed5b1f921389451bfc6df7e4ae3d6d4381ff92989` |
| `attempt3/summary.json` | 42409 | `9a0dfaebfa0ec53e5333f88e3fd2b29fbc6989006e93066c76127fef5a950e8b` |
| `attempt3/cli-tests.jsonl` | 4499 | `7fad1ee1812b3bc12fa551be8a0c79977b09fbeb428620722b48ac9df8d1cc21` |
| `attempt3/web-tests.jsonl` | 13011 | `622453404ceb39a6f055197536d6f2df1043a4e8c4eedfcd36905f650181adaf` |
| Prepared source-before and identical source-after | 3263 each | `0a32554ddf508b99218083717003877b6dd49ea250cd59dadc3a8da72b8b525b` |

Original ZIP CRC verification passes. All 64 archive members exactly match their extracted payloads, and all 63 non-summary inventory digests/byte sizes match. All 20 embedded command receipts equal their standalone JSON receipts and all 40 command stdout/stderr digests/byte sizes match. Uploaded payloads are exactly 24 top-level JSON files, 38 top-level logs and two JSONL files; no private binary, TMP/index or database is included.

The role-specific repaired driver independently rehashes to `47af9267afc839545b7906e9329f59c4264b0d1e8521fe213a844e728a265019`, matching the separate final static approval. The static report currently hashes to `a2c89ae47f43602a7084b8dab7adce023a838ba9a74f415917f3cac49d155fc5` (19688 bytes). Its role-specific reader changes and recorded positive/wrong-path negative checks are separately attributed static evidence; this runtime review does not reenact those checks. The workflow/immutable source patch/manifest remain those reviewed previously.

## Native execution and binary binding

Actual platform is Darwin/x86_64 release 24.6.0, exact Go1.26.11 darwin/amd64. Raw Go env confirms native host and target darwin/amd64, CGO1, clang, GOTOOLCHAIN local, GOWORK off, exact source-checkout GOMOD, normal proxy/checksum defaults and caches outside source/payload. Inherited HOME remains `/Users/runner`; inherited Git selectors and fail-closed-child marker are excluded from runtime. SDK SHA `3049d72218e19a5eb3efbdcf607acd8eb49650ade8a3a7a9ebf20e511193cd60` is runner-recorded, not an outside-host independent executable rehash.

Module download and verification actually exit 0 (15.372 and 5.498 wall seconds). All 20 recorded subprocesses exit 0 without timeout; recorded own PID equals own PGID, every known group is absent after cleanup and no cleanup signals were needed. Qualification duration is 498.142 seconds within the recorded 3000-second budget.

| Native stage | Exit | Recorded wall seconds |
| --- | ---: | ---: |
| Complete CLI `-race -buildvcs=true` test-package compile | 0 | 352.875 |
| Selected CLI test-binary execution through test2json | 0 | 49.583 |
| Complete web `-race -buildvcs=true` test-package compile | 0 | 35.314 |
| Selected web test-binary execution through test2json | 0 | 30.080 |

Both raw build-info records independently contain Go1.26.11, `-race=true`, CGO1, GOOS darwin, GOARCH amd64, git VCS, exact revision `15733e653554c9d189a1055d4699c44a05ab1b01` and modified true. Each contains exactly one complete role-appropriate path field: CLI `github.com/djshellshoxxx/circula/cmd/circula`; web `github.com/djshellshoxxx/circula/internal/web.test`.

| Runner-recorded ephemeral binary | Bytes | SHA-256 |
| --- | ---: | --- |
| CLI race test binary | 45698256 | `82e13e159a8261aea6b1601f6feacd313a7605718a8ce47a104bb355fc47a84a` |
| Web race test binary | 46132320 | `4d11096f71f337c8e2e2e02e50b98ff52c56c69ed80d599bd6290364831f0a12` |

These binary size/digest receipts were produced on the native runner before private cleanup. Binaries were intentionally deleted and are not in the archive, so this reviewer does not claim a retained-byte/outside-host binary rehash.

## Independently parsed exact selected results

Both execution commands use the exact anchored parent union, direct race test binary, `-test.count=1`, `-test.v=test2json` and four-minute test timeout. An independent reviewer-defined exact name list was compared against raw event Counters, not only the summary's expected list. Every name runs and passes exactly once; no extra named test appears. All events identify the correct package; package framing is exactly start then pass, with no package failure or skip. Neither JSONL nor stderr contains a race-warning marker; both runtime stderr files are empty.

| Package | Raw JSON events | Parent passes | Subtest passes | Total named passes | Fail/skip |
| --- | ---: | ---: | ---: | ---: | ---: |
| CLI | 23 | 3 | 2 | 5 | 0/0 |
| Web | 63 | 8 | 7 | 15 | 0/0 |

CLI exact parents are `TestPasswordDenylistRefusesListedPasswords`, `TestPasswordDenylistRejectsMalformedFile`, and `TestPasswordDenylistFailsClosed`; its only subtests are `with_list` and `without_list` under the first parent. Captured fail-closed child behavior does not create additional outer named tests.

Web exact parents are `TestLeaveConfirmationCorrectionHTTP`, `TestTermsAcceptanceRetryPreservesSafeNext`, `TestTermsAcceptanceStaleVersionPreservesState`, `TestTermsAcceptanceRetryRejectsExternalNext`, `TestTermsPagesCatalogue`, `TestLeaveCataloguePreviewAndControls`, `TestLeaveConfirmationCatalogueStates`, and `TestTermsRulesLeaveCatalogueEscapesMessages`. Only subtests are `fresh`, `unchecked_refusal`, `unrelated_refusal_keeps_explicit_confirmation_semantics` under catalogue states, and `terms`, `admin_terms`, `rules`, `leave` under escaping messages. Package-level pass events are excluded from the 20 named-pass total. Complete-package compilation is distinct from this selected execution.

## Source preservation, cleanup and qualification boundary

Native private-index/worktree preparation produces exact EA9 from exact main HEAD15733 with the unchanged complete patch and frozen ten postimages. Baseline is 2241 files; prepared source is 2244. Every ten-path mode/blob/size/SHA record independently matches implementation.json. Prepared all-entry-manifest digest independently equals the canonical digest of the previously fully inventoried, independently reviewed exact EA9 source. Hosted artifacts retain whole-source tree/manifest digest plus detailed ten-path records, not every hosted source byte; independent review does not claim reconstruction of the remote filesystem.

Prepared source-before and source-after files are byte-identical. HEAD/config/real-index and go.mod/go.sum remain equal to baseline and after execution. The real index digest for this fresh checkout is `f1e19741da03b3bac242ed099ad5a53cd7d04224a19d88fa6993678c5f37df92`; no cross-checkout equality is required. Final HEAD remains15733, prepared tree remains `ea9e4140380d13ebc1757984b7476627cd5a6990`, `prepared_source_unchanged=true`, and guarded private subtree removal is true after every known own process group is absent. No broader universal process absence is inferred.

The first preparation failure and second reader failure remain recorded above and in their original ZIP/logs; neither is relabeled as a test pass. This third attempt follows separately reviewed QA-only repairs and supplies the first completed bounded native Mac selected-test result. Earlier Linux Go/browser evidence remains separate and was not rerun here. No full suite, native production-main run, browser/npm/default global setup, held SEC-026 signal/purge/recovery test execution, formal PR approval, actual-main Mac result, product-reference mutation/merge/publication or future published-candidate acceptance is claimed.
