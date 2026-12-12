# Actual-main native CI provider review

2026-12-12 Pacific. Independent reviewer `/root/main_provider_review`. Public GitHub reads and the owned review file only; no source changes, application/compiler/native test execution, browser, SMTP, private environment access, remote mutation or CI trigger by this reviewer.

## Decision and exact evidence

Accept the bounded claim that [scheduled CI run49007612124](https://github.com/djshellshoxxx/circula/actions/runs/49007612124), attempt1, completed successfully on actual main `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`. Independent fresh API reads verified the run's event `schedule`, terminal status `completed`/conclusion `success`, all nine job conclusions `success`, and the current main ref still at that same commit. There are no skipped, cancelled or pending jobs in this run. This is a new scheduled run, not a rerun attempt of the earlier failed run.

Independent commit and file reads bind the workflow to `.github/workflows/ci.yml` blob `b906011bda3e706ea1b3f0558cf2686af20f52f2`. Its non-PR native matrix applies to scheduled runs. The nine successful jobs are reproducibility/smoke, target build, Playwright e2e, Linux test, Windows test, Mac test, fuzz smoke, lint/security, and API contract/load smoke. Action-level platform conditionals are not omitted test-job qualification: the Windows-only test step correctly skips on Mac, the Mac-only race step correctly skips on Windows, and failure screenshot upload correctly skips on successful e2e.

| Evidence | Independently verified result |
|---|---|
| [Mac job150738802908](https://github.com/djshellshoxxx/circula/actions/runs/49007612124/job/150738802908) | `go test -race -count=1 -p 2 -timeout=45m ./...`; race step succeeded18:52:18Z, whole job completed18:52:25Z. Complete fetched log23995 characters has21 package `ok` lines and one `internal/storetest [no test files]`, no package FAIL, panic or race-warning marker. |
| [Windows job150738802906](https://github.com/djshellshoxxx/circula/actions/runs/49007612124/job/150738802906) | `go test -count=1 -timeout=20m ./...`; successful normal tests, not race. Complete fetched log24229 characters has21 package `ok` lines and one no-test-files package, no package FAIL or panic marker. |
| [Linux job150738802899](https://github.com/djshellshoxxx/circula/actions/runs/49007612124/job/150738802899) | The full race command and recording step succeeded. Complete fetched log25407 characters says traceability recorded4035 **terminal results**; this does not establish4035 test passes, a unique-test count, or the pass/skip breakdown. The two direct `ok` lines in this log belong to the preceding selected catalogue command, not all full-suite package summaries. |
| [E2e job150738802868](https://github.com/djshellshoxxx/circula/actions/runs/49007612124/job/150738802868) | Complete fetched log131311 characters reports608 passed(7.1m), and e2e job/step success. This is hosted Chromium/Playwright configuration coverage, not every browser/device/manual accessibility acceptance. |

The workflow keeps the full Linux race suite and complete Mac race/Windows normal package suites; no test selector reduces those commands. macOS has a60-minute job budget and45-minute per-package timeout; the successful race step's elapsed wall time covers multiple packages and may exceed45 minutes in aggregate. That observation does not establish the cause of any old failure. The Mac log includes service1810.176s, store967.775s and web888.673s package durations; these are test-package durations, not production latency or performance calibration.

## Scope limits and disposition

This newly observed terminal result closes the prior **pending Mac/current-main CI outcome** for this exact unchanged main commit. It does not relabel historical run48858266442: a fresh metadata read still reports that separate attempt1 scheduled run as completed/failure on29a. Its previously bounded runner-lost-communication evidence and unknown cause remain historical; no root-cause repair, timeout/OOM/assertion/deadlock conclusion or recovered old logs is established by this pass.

No test-evidence archive was downloaded or parsed. Named test pass/skip counts inside the Linux traceability artifact remain unqualified here. Package-level successful terminal logs do not prove zero internal test skips; a no-test-files package is explicitly disclosed. The complete fetched logs were read for the stated counts/markers, but this review does not claim durable archival or later-reparse proof for those logs. Fuzz/load jobs are their configured bounded smoke workloads, not exhaustive fuzz/stress or adopted reference-hardware thresholds. Build/repro/smoke success is not a release or deployment.

The current main tree is82455, whereas the released thirteen-path proposal has tree `6e67e8223d61a599d4d3a39b0bc610bf635d5d3c`. These new green jobs do not qualify that unpublished proposal or any future combined/published head. Its separate source/runtime/static/fuzz records retain their bounds; no pass is transferred by analogy.

This is provider evidence and engineering review, not formal approval, readable protection configuration, integration ownership recovery, licence/release/deployment authority or project completion. Global/foreground owners, policy/future-module activation holds, UX047 partial state, privacy/Argon timing and actual minimum-server calibration remain unaffected. Root must independently verify final evidence publication bytes/parent/tree/ref and change only its own coordination record before releasing its isolated review scope.

No substantive new source defect was established in this bounded provider review. All assigned reviewer work ended after writing this record.

## Proposed public artifact review

The reviewer subsequently read the complete root README and parsed the complete `main-provider-20261212/provider.json`. All selected run identity/status/time fields and every selected job/step field exactly match the independently fetched provider records. Mac and Windows package paths/durations were independently reparsed from the complete fetched logs and exactly match both JSON arrays and character counts. Historical metadata now explicitly records old run48858266442 as event schedule/attempt1/failure, consistent with the independent read. The README labels18:52:37Z as metadata updated time, not an invented completion timestamp.

The README and JSON accurately separate whole-job success from conditional-step skips, terminal results from test-pass counts, Windows normal from Mac/Linux race, raw-provider reads from durable archival, historical failure cause from the new pass, and actual-main tree82455 from unpublished repair tree6e67. Policy holds, source ownership, formal/protection/manual/timing and release/deployment limits remain explicit. The selected JSON contains no raw log or private environment values; no raw-output or test-artifact archive is claimed. Bounded artifact wording is accepted. Final remote full-byte/path/parent/tree/ref verification remains root's responsibility. Reviewer work has ended.
