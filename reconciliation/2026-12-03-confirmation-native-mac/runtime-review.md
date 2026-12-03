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
