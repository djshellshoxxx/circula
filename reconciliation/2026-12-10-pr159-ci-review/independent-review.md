# Independent read-only PR159 CI review

Review date: 2026-12-10 UTC. This is source and existing-evidence review, not runtime verification or formal approval. No Go, browser, application, or native product execution; no dependency download, build, test rerun, source/remote mutation, or held SEC026/future activation was performed. The source checkout remained clean during inspection. This report is outside that checkout.

## Scope and lineage

The controlling work claim supplied for this review is `34709f139bb3957f137596554347c28be75e25cd`. Separately owned issue157 foreground/dependency workers remain ACTIVE. This review confers no integration or product-reference authority.

| Object | Exact value |
|---|---|
| Reviewed PR159 HEAD | `05f8a334bb4de6dd4ea027750e099d1cf2267efa` |
| HEAD parent, PR153 | `ce8d3c9998d6c1c2afd856f265cfb4406def96da` |
| PR153 parent / supplied base | `c2032459e9a4ef5b7d3bf36f6cb2269004ce301d` |
| HEAD Git tree | `adf4383f136871f0afdab3ed173e597668a0583d` |
| PR153 Git tree | `ce78ee24ce238cada77a56ae5ce9821d79cddd46` |
| HEAD and PR153 go.mod blob | `9ac11159d506ad71d611a1eefc1e15d066be2993` |
| HEAD and PR153 go.sum blob | `d24ea52f4559a64ade11b75d142e9c74171922c9` |
| HEAD legal dependency inventory blob | `b4e664bf2504925da44c5e2cd091afd13ffdb17f` |
| PR153 legal dependency inventory blob | `dc354a3a28d4aa41a546a68a69ae96eb13a3695d` |

Git parent metadata, name-status diff, full parent-to-HEAD diff, and matching module-file object IDs establish that PR159 is one commit directly on PR153 and changes only `docs/legal/DEPENDENCIES.md`: the existing `modernc.org/sqlite` BSD-3-Clause row moves from v1.63.0 to v1.64.0. All other tracked paths, including workflow, recorder, application source, `go.mod`, and `go.sum`, are unchanged from PR153. Relative to the supplied base, the changed paths are exactly that inventory plus `go.mod` and `go.sum`. PR153 already contains the sqlite v1.64.0 change and reclassifies unchanged libc v1.80.1 from indirect to direct. Therefore PR159 preserves PR153's module contents exactly; it does not independently introduce the dependency change.

## Existing Linux failure evidence

The supplied private job log identifies Linux job `149078126192` in run `48525238627`. Only derived findings are recorded here; raw log, credentials, and environment material are excluded.

The race command in `.github/workflows/ci.yml:108` records `go test -json -count=1 -race -timeout 30m ./...` through the traceability wrapper. The Linux job has a separate 45-minute outer timeout (`ci.yml:90`). The observed failure is the Go test alarm at the service package's 30-minute budget, not exhaustion of the outer job budget: `internal/service` terminates after 1800.164 seconds and the child Go test exits nonzero.

At the alarm, `TestSEC026DisabledPolicyRaisesNothing` had been running for approximately one second. Its stack points to `signals_test.go:213`, the initial `newWorld` call, through `trades_test.go:25`, `testutil.NewEnvConfig`, `store.openAt`, and `SQLite.migrateTo`. The source at `internal/store/migrate.go:147` executes a migration's SQL. The sampled test goroutine is runnable in modernc SQLite v1.64.0 parser/select-resolution/preparation work. The disabled-policy signal assertions in `signals_test.go:221` onward had not been reached in that stack.

**Classification:** observed cumulative service-package deadline exhaustion, with the named test interrupted during fresh database setup. This evidence does not establish a disabled-policy assertion regression or that this one-second test hung for 30 minutes. A runnable SQLite stack is only a sample: it does not prove sustained forward progress, quantify migration cost across earlier tests, exclude other slow paths, or identify SQLite v1.64.0 as the cause. Dependency-related performance, runner contention, and other causes remain unresolved.

The private log also records successful post-failure generation of the traceability report and successful upload of two evidence files. The uploaded artifact is `test-evidence-ubuntu-24.04`, artifact `16400413556`, archive SHA-256 `6da8360de58b7071444b3f3c62bfd99f086846580d18c924d62454ba04d180c1`. The parent reviewer subsequently recovered the original archive and supplied its two extracted files for independent parsing.

The recovered JSON records version 1, clean initial state, exact command `go test -json -count=1 -race -timeout 30m ./...`, exit code 1, and source digest `4283a4bb1d728db7e9cb6bb077c3701097069b895cd1ece0b387297d2a78c552`. Independently counted terminal events are:

| Scope | Pass | Skip | Fail | Total |
|---|---:|---:|---:|---:|
| All packages | 3707 | 8 | 1 | 3716 |
| Service package | 977 | 3 | 1 | 981 |

These counts include package events and subtests, so they are not a count of unique top-level tests or a complete-suite pass. The sole failure is the service package event; the interrupted disabled-policy test has no terminal event. Recent service tests and subtests passed through `11:28:05.819304868Z`, followed by the package failure event at `11:28:07.188073672Z`. This strengthens the cumulative-budget classification and shows recent test completion, without measuring the interrupted migration's cost or excluding an underlying performance regression. The artifact stores terminal timestamps, not elapsed durations or the full start/output stream; it cannot alone apportion the whole 30 minutes among tests.

Artifact HEAD is CI merge `793c4a842621b9d32b6e08434bca4ba7699d9c93`, not the candidate branch HEAD. The recovered Markdown report agrees with this HEAD, digest, command, clean state, and nonzero exit code. Independently inspected saved GitHub Git-commit API payloads in `ci-merge-binding.json` identify the CI merge parents, in order, as supplied base `c2032459e9a4ef5b7d3bf36f6cb2269004ce301d` and candidate `05f8a334bb4de6dd4ea027750e099d1cf2267efa`. Both payloads identify tree `adf4383f136871f0afdab3ed173e597668a0583d`, matching the locally inspected candidate tree. This establishes identical Git tree content while preserving distinct execution and branch commit identities. Do not relabel the artifact as a direct execution of branch HEAD; the content-equivalence conclusion remains tied to the preserved tree proof.

## Artifact privacy and integrity review

The original ZIP independently hashes to the archive SHA-256 above, has no CRC failure, and contains exactly `traceability-results.json` and `TRACEABILITY-results.md`. Both members exactly match the supplied extracted files. Their SHA-256 values are respectively `c690e44097521934a717832a479f0e155ce4a3bb5ef2b2b21d5a2652a5be1324` and `73d9860c35fd966380423fa72574370c9b362fcc828e16c55c92056e328b9fe7`.

The JSON contains provenance and terminal event fields only: event keys are `Time`, `Action`, `Package`, and `Test`; no raw `Output` or environment fields are present. The Markdown consists of the expected provenance, repository requirement/citation projection, status summaries, and terminal-result projection. It contains no HTTP URLs or email addresses. Inspection of its structure and targeted scans of both members found no private-key blocks, GitHub credentials, bearer credentials, JWTs, or signed-download query strings. The fixed `safe-log-excerpt.txt` was also inspected and contains only command, timeout/test identity, repository stack locations, package duration, and nonzero-exit evidence. No privacy blocker was identified for including that sanitized receipt and the unchanged original two-member ZIP in the authorized review deliverable. This is a scoped content review, not a guarantee that arbitrary repository prose can never contain sensitive material; it supplies no publication or integration authority. Exclude the raw private job log, ephemeral download response/URL, and unrelated private captures.

## Recorder and workflow review

`scripts/traceability/evidence.go:166` onward owns JSON and uncached count flags, captures exact command, HEAD, initial dirty state, source digest, exit code, and terminal pass/fail/skip events. It checks source digest and HEAD again before writing. A child test failure writes available terminal evidence and then returns an error (`evidence.go:230`), preserving the failed CI state.

`writeFailureOutput` (`evidence.go:343`) prints failed-package/test diagnostics and output from tests left unfinished when their package fails. Therefore the named test appearing in the job log is a diagnostic selection, not evidence that it consumed the full package budget. The recorder suppresses successful-test JSON in the job log; the runtime JSON artifact is needed to assess completed tests and elapsed distribution.

`ci.yml:109–125` uses always-run report and upload steps. Evidence loading rejects mismatched HEAD/source digest (`evidence.go:259–283`); exact test event matching leaves absent terminal results unrecorded. The deterministic committed inventory and an execution report have distinct roles. Neither a citation nor a partial set of passing events establishes that an entire requirement passed.

## Qualified remediation acceptance

It is reasonable to investigate package concurrency, repeated fresh-schema migration cost, bounded timeout headroom, and workload-preserving sharding as CI reliability/performance hypotheses. The existing macOS race path already limits package concurrency (`ci.yml:154`); that is source precedent, not evidence that the same setting fixes Linux. A timeout increase alone can provide diagnostic headroom but does not establish the underlying cause or product correctness. A runnable SQLite sample is insufficient grounds to change production migration semantics or weaken the disabled-policy test.

Any eventual remediation should preserve the full intended test workload and race detector, keep a finite package limit and outer-job headroom, retain provenance-bound failure artifacts, and leave held SEC026/future work unactivated. Acceptance requires authorized execution evidence for the exact candidate HEAD, terminal results covering the intended workload, and enough package/test timing to show that the new budget or scheduling addresses the observed deadline rather than merely postponing it. A dependency performance claim additionally needs a controlled comparison; this review supplies none.

On the evidence inspected, PR159's incremental legal-row correction is consistent with its inherited module state. The failed Linux run remains failed and incomplete; this source-only review does not supply a green CI claim, runtime approval, merge approval, or issue157 ownership transition.
