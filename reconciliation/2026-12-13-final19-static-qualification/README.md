# Final19 static qualification — 2026-12-13

The prepared final19 source now passes the eight static and pinned-tool checks below. This is new execution on the exact combined source, with independent prelaunch and actual-output review. It is not a product-source publication, merge, release, deployment, full runtime acceptance or formal approval. UX-047 remains partial.

| Check | Actual result |
| --- | --- |
| Whole-project Go formatting | PASS; empty gofmt output |
| Action pins and permissions | PASS |
| Hygiene | PASS, including four lexical parser unit tests; no SQLite migration runtime claim |
| Module verification | PASS; all modules verified after the full module cache copy |
| Whole-project go vet | PASS; focused follow-up 132.941s, empty diagnostics |
| Gitleaks v8.28.0 configured directory scan | PASS; zero findings, 73.502s |
| Golangci-lint v2.15.0 | PASS; zero issues, 274.635s |
| Govulncheck v1.1.4 + repository policy evaluator | PASS; zero called findings, zero uncalled findings, zero waivers; scanner 49.087s + evaluator 0.308s |

All results bind baseline main `29a2a2714bf426e642245fa445b905baaa4a36a9`, exact source tree `ce870720d97f9cce7f9b83082bac952b60766010`, 2,281 source paths and the official Go 1.26.12 SDK 15,066-file manifest. Native Git independently reproduced that exact tree. Go commands used explicit owned GIT_DIR/GIT_WORK_TREE, VCS stamping, correct GOMOD, GOWORK/GOENV off, read-only modules, GOPROXY off, default sumdb and controlled p=1/GOMAXPROCS=2/GOGC=50. No original source, Git index, SDK or shared caches were changed by the controllers.

The [result summary](result-summary.json), [independent review](final-independent-review.json), [capsule summary](capsule-summary.json) and [public evidence capsule](static-attempts-capsule.tar.xz) preserve exact controller/input pins, commands, exits, derived results and limitations. The coordination branch must never merge into main.

## Reuse the source aid once

Use the existing [final19 application aid and runtime qualification](https://github.com/djshellshoxxx/circula/blob/158b75d6e7ee9818055aaf7571238967cf54e824/reconciliation/2026-12-12-released-repairs-combination/ux047-erasure-preparation-20261212/combined-qualification-20261212/README.md). Its 19-path patch is 122,729B, SHA256 `7f12515e94f449e7e56849f332e16f76dfaf9644374bd6ec55299d03ac7353d6`; source capsule 300,624B, SHA256 `daa9f46b9651b0b2211a47235328b7134a5c24609dc8257f48b105dce2d449bb`. Apply it once on an eligible existing candidate while preserving newer history/tests. Do not stack old13/8/4/2 application aids, or merge this coordination branch. This record introduces no duplicate application patch or new product source.

The earlier final19 runtime proof remains closed: 565 package-qualified unique cases per normal/race mode, 1,130 PASS outcomes, full messages/econ/sim and selected service/web/API runtime. Those are reused results, not new executions here. Empty-ledger fixtures do not prove populated-ledger or whole-database invariance; successful erasure, MFA enrollment, deployed privacy grants, SMTP, manual devices and held SEC-026 setup are outside that proof. TRACE is an inventory, not test results; it was not regenerated this round.

## Attempts and repairs kept distinct

| Phase | Observed outcome |
| --- | --- |
| Initial alternate filesystem | Shared host memory crossed the 1.25 GiB copy guard before any child. Source/Git/SDK preservation passed; zero native gate passes. |
| Admission2 | Correct pre-copy rejection: 4,645,003,264B available versus 4,731,174,912B reserved. No new root, copies or children. |
| Empty-cache3 | Copied 41,373 module-cache files / 1,026,661,691 logical bytes (1,182,486,528 rounded budget); no old Go cache seed. Seven commands passed: three binding commands and four checks. Cold vet hit its 600s child deadline after 600.292s, was killed/reaped, and emitted no diagnostics. INCOMPLETE, not a compiler crash or diagnosed OOM. |
| Focused vet | Reused measured partial cache 2,348 files/189,837,346B and a 1 GiB Go soft limit with stronger host floors. Vet exited0/132.941s; complete preservation checks passed. No cause or timing guarantee inferred from the improvement. |
| Configured secret scan | Independent source-only 2,281-path copy; explicit unchanged config; redacted private report outside the source. Exit0 and empty 3-byte JSON array; scanner reported approximately 37,835,143 bytes scanned. |
| Serial cached tools | Lint, default-live-DB source/symbol scan and original policy evaluator all exited0; complete preservation checks passed. |

Independent review repaired three controller defects before their first dispatch: exception-path child-group cleanup, fsync/exact manifest readbacks before deleting partial copies, and owned-Git final preservation against a validated tree baseline. Full-cap projection admission was added after source/SDK validation and before copies. No running controller was modified, native timeout hidden, assertion weakened, source policy/waiver changed, or failed attempt relabeled as a pass.

There are 16 root child receipts: 15 successful commands and one controlled cold-vet timeout. These are command outcomes, not 16 distinct tests. The four parser tests are the only newly executed unit-test cases here; prior Go runtime/RED/race/TRACE/fuzz proofs were not repeated.

## Tool and database provenance

The recovered cached ELF binaries were pinned by full SHA256, matching cache data IDs and embedded module versions/checksums consistent with the existing module ZIP hashes and prior qualified tools:

- Gitleaks v8.28.0: `58a1a319c8b199c1f274830a22a756fc4e530ebc95f462ac6b9cdd258aa7de2f`.
- Golangci-lint v2.15.0: `1d9554ca0e0f8c61e15d9a4fdd555cc78e2ff2e87ffc5ec65f5026bb74e6f9d7`.
- Govulncheck v1.1.4: `9f4874086090128a76eeded8d8f22a5d25628d190de58bad741f3dbf939f9940`.

This is recovered-cache provenance, not release attestation or an independently reproducible build. The previous ten Gitleaks exception controls were reused because the config and check-script hashes match; they were not freshly rerun. The new secret scan covers the configured directory scope, not Git history, untracked private data or all security properties. Source .golangci.yml, vuln-waivers and evaluator policies were unchanged.

Govulncheck used its default `https://vuln.go.dev` database, protocolv1.0.0, Go 1.26.12, source/symbol mode. Actual DB metadata reported last modification `2026-12-11T21:51:05Z`. The fresh 705,942B native JSON stream (SHA256 `2fae0b691c051e4752e856eff4ffd8c41ff4bcecd1770354fd956cf9ace1b351`) was immediately hash-bound to the unchanged repository evaluator through its supported --input option, with default waivers and actual UTC date. Independent review decoded config=1/SBOM=1/progress=2/OSV-metadata=236/finding=0/error=0; 236 metadata entries are not 236 application vulnerabilities. Current process proxy/CA configuration was forwarded only to this scanner, without printing/saving values, reading the stale private environment file, TLS bypass, DB override, manual direct fallback or transport retries. This is time-bound default-database evidence, not a full nested DB snapshot or security audit.

## Preservation and execution limits

Filesystem floors stayed at 1 GiB before children / 512 MiB continuously. Early plans added 2 GiB host admission / 1.25 GiB monitored abort; the focused vet and serial-tool phases strengthened these to 3.5 GiB / 2 GiB. Go memory limits were soft runtime settings, not hard guarantees. Host MemAvailable is shared, cgroup limits were unavailable, and separate tmpfs space is not a physical-memory guarantee. No mount, swap or protection setting was changed. Input/source/SDK scans can block; some did not poll capacity/deadline guards. Focused vet had a 1200s monitored aggregate, serial tools 1800s; full usable child time and complete final preservation were not guaranteed by preparation, and passes required actual completed checks.

Applicable pre/post guards checked original and owned source/Git, SDK 15,066, original and owned module inputs, directory identities and tool binary hashes. Caches legitimately changed and were inventoried before/after. The initial aborted module copy had not saved its complete input manifest; no retrospective full-module preservation claim is made for it. Only its exact fresh partial duplicate module copy (7,666 files/248,652,415B) and empty cache were removed after independently reviewed, flushed/fsynced and readback-verified private inventories. Original valid caches/source/evidence and the qualified owned checkout, modules, warmed caches, temporary artifacts and all private RAW remain preserved.

Raw child output, native vulnerability JSON and full private module/cache inventories are excluded from the public capsule. The capsule contains derived counts/hashes and reviewed receipts; local actual-output review is not a promise of later durable RAW reparsing. PID/process-group absence refers only to owned groups in the observed namespace, not global worker termination. Future executions require fresh scope, source/SDK/Git/cache/capacity checks; do not blindly retry saved controllers. Reuse closed evidence for unchanged code.

Full source-cache copying also included tooling dependencies outside the repository's 18 Go.mod requirements. A future local file-proxy alternative was reviewed only as a design: default sumdb may still contact HTTPS, 18 requirements / 39 checksum-listed modules do not establish complete closure, and go mod verify skips entirely absent downloads. That unexecuted design is not dispatch approval and may not weaken checksum/TLS policy. Reusing the preserved qualified module/build caches avoids another full copy when valid.

## Reconciliation and next action

Refreshed 196 branch heads through 100+96+0 metadata pages: no names added/removed, only this run's expected coordination advance. This is not a new all-branch semantic proof. One historical branch received a fresh independent current-source review: `chatgpt/circula-departure-pagination-20261115` at 8abff32c1b4a30507497d1e43dc4f88d0c7e6eab remains divergent, but its complete cancellation function matches main (1,466B after separator trim, SHA256 de6df2d1d309ec5ee223d79d5bee5da23bb220ed1a8f1e399e80287c8820cecd). The 501-proposal regression retains all assertions with corrected fixture setup. Its intended two-file repair is currently source-covered/superseded; entire production files differ and no runtime or historical-disposition event is re-proven. The source ref is preserved. All 29 inherited historical dispositions/unavailable anchors retain their original uncertainty.

Main 29a and PR163/107/85/83 heads/bases/timestamps remain unchanged. Open PR count 4→4; zero new product branches, product commits/refs, PR closures, merges, CI dispatches, deployments or activations were requested. Direct status-filtered Actions queries returned 0 in_progress and 0 queued (page100, total_count=0); issue157 still has two existing comments, last updated 2026-12-10T12:07:09Z. None of this releases foreign ownership or proves workers ended.

GLOBAL codex-autonomous-01a2318d-20261201 remains ACTIVE/workers_finished=false, with source/integration handoffs unreconciled. This run releases only its owned CORE-final19-static-20261213 record after preserving evidence. The recorded source/integration owner must reconcile newer work and policy holds, apply the 19 aid once to an appropriate existing candidate, qualify its actual published combined head, obtain required formal/protection/platform/browser/runtime evidence, then perform an ordinary serialized guarded merge and separate actual-main checks. Main 29a's previously closed all-nine provider CI remains scoped to 29a.

SEC-026, GOV-021, reviewer-recovery provenance, FR-068/GOV-025 closure policy, fifteen future-module integration/activation holds, UX047/manual-device/external-locale acceptance, Argon QA040/DEC023 distributions/minimum-server benchmarking, bounded fuzz coverage and economic adoption/policy decisions remain substantive. Preserve QR/QA/SEC028/bodyless successors, default-off fixtures and separately owned mail work; no standard e2e/globalsetup step12 was run. Prior 13 remains an eligible qualified aid and new UX must not gate otherwise eligible repairs. Core remains unfinished; resource limits and unclear ownership are not a claim of Core exhaustion.
