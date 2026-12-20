# PR #180 actual-main reconciliation

December 19, 2026 Pacific. The repository owner merged PR #180 at **81ffa5719d4e11e0767011a2fa6d9fcdab21e898**, with parents `3cd1b8867f91a1ccd04c6de137f24cd919dac09b` and `d7eb3de54b0c32775c912ffabd7638cb4ff603d6`. The actual merge tree is **3ebd7ad9f50d1cc3f41613931e4846b46fe3e4e3**, exactly equal to the reviewed head and its qualified synthetic merge. All ten product jobs on the PR head completed successfully; Mergify remained neutral. The merge occurred at 02:10:18 UTC on December 20 (December 19 Pacific). [PR](https://github.com/djshellshoxxx/circula/pull/180) · [Actual merge](https://github.com/djshellshoxxx/circula/commit/81ffa5719d4e11e0767011a2fa6d9fcdab21e898)

## Separate actual-main evidence

[Run 50568849873](https://github.com/djshellshoxxx/circula/actions/runs/50568849873) checks the actual main commit.

- [Windows job 156035814869](https://github.com/djshellshoxxx/circula/actions/runs/50568849873/job/156035814869) completed successfully. Its exact checkout and Go 1.26.12 windows/amd64 are recorded in the log. The full command `go test -count=1 -timeout=20m ./...` passed 23 packages, plus one package without tests. This is ordinary Windows testing, with runtime skips unenumerated by its nonverbose output.
- [Protocol job 156035814952](https://github.com/djshellshoxxx/circula/actions/runs/50568849873/job/156035814952) completed successfully at the same main SHA. Actual Go 1.26.12 linux/amd64, 11 Rust suites / 412 conformance vectors, 18 Node/WASM runtime checks and the final successful runner result were read from the complete log. The report describes 17 partial protocol volumes. This preserves the represented-rule bounds.
- [Linux race job 156035814927](https://github.com/djshellshoxxx/circula/actions/runs/50568849873/job/156035814927) passed with actual Go 1.26.12 linux/amd64. The complete log, recorder source and downloaded official artifact were independently reviewed. The exact clean main checkout recorded exit zero for `go test -json -count=1 -race -timeout 60m ./...`. Its 4,792 terminal events comprise 23 package passes, one package without tests, 4,760 test/subtest passes and eight test skips. These are event counts, not distinct test cases or 4,792 passes. [Hashes, skips and bounds](linux-verification.json).
- [macOS Intel job 156035814916](https://github.com/djshellshoxxx/circula/actions/runs/50568849873/job/156035814916) passed at the same main SHA with actual Go 1.26.12 darwin/amd64 and CGO enabled. `go test -race -count=1 -p 2 -timeout=75m ./...` passed 23 packages, plus one package without tests. The nonverbose log does not enumerate runtime test skips. The alternative generic test step was skipped by the OS condition; the actual macOS race step succeeded.
- The actual-main CI run completed successfully with all ten product jobs green, including static/security, browser, API, build, reproducibility and fuzz smoke. Separate Pages/WASM/scorecard checks also reported success. No workflow was rerun, cancelled or modified here. Formal PR review records were empty and protection access was forbidden; these job results do not resolve unknown protection configuration or substantive holds.
- The existing Pages workflow also reported a deployment for this main SHA outside this scope. No deployment was initiated here.

The complete decoded Windows and protocol logs were independently reviewed and retained with mode 0600 in `/workspace/scratch/95ea9c3691cf/circula-main180-20261219`. Their SHA-256 values are `90a1923b6585ac7266b9eea322c2e3568883365ab7374c1c5b412c00c4991228` (Windows, 22794 UTF-8 bytes) and `aed3364ac8736c5edda58b3da129095f73b52abbc36b006956a19ad7340600bf` (protocol, 128311 bytes). Linux and macOS complete logs and the official Linux result artifact were independently reviewed too. Linux log SHA-256 is `c56e4a11df8e42ae88547fc495a3710e5d4eeab915797751974cfea78e85a592` (25324 bytes); macOS is `340bf89e6ad48c308f66327b2562092979e963d308a8768322118228ed0b9eaf` (26788 bytes). All remain private, mode 0600. [Linux artifact and skip bounds](linux-verification.json) · [macOS receipt](macos-verification.json). No reruns or new CI jobs were triggered.

## Completed source preservation and residuals

PR #180 is merged. The fixture fixes and selected recovered tests are on main, so their original implementation and merge steps leave the active queue.

Independent comparison of PR #174 head `4ea52a2c4725e0053dac29c9a3858277a6d8da61` against this main finds it **partially preserved**:

- The DOM-025 transition audit test is preserved verbatim. The distinct administrator-notice specification gap remains.
- The FR-095 ledger golden test and all seven fixture asset blobs are preserved, with additional member coverage. Ledger JSON/CSV and member CSV use byte comparisons; member JSON uses semantic comparison.
- The single held-lock QA-011 posting/refusal/retry test is preserved verbatim. The seeded sustained hot-account retry scenario remains unique.
- QA-004 system exemption is covered by the current named tests, including absolute balance boundaries. Six old direct-clock migrations are superseded by the existing fixture clocks and the smaller baseline.
- Remaining original assertions include finer write-off privacy fields, some full-state refusal snapshots and member-specific limit audit details. Source tracing confirms the existing ordinary-member audit projection clears administrator identity and reason while retaining the allowed amount: that residual is an explicit regression-test gap, not a demonstrated privacy implementation defect. Positive approval and independent-decision audit controls largely have current equivalents. Preserve these distinctions when reconciling the old draft; no blanket redundant closure is justified.

[Preserving tests](https://github.com/djshellshoxxx/circula/tree/81ffa5719d4e11e0767011a2fa6d9fcdab21e898/internal/service) · [Original draft](https://github.com/djshellshoxxx/circula/pull/174)

## Redundant PR consolidation

[PR #178](https://github.com/djshellshoxxx/circula/pull/178) was closed unmerged, with its head and branch retained. An independent complete five-file comparison proved all intended work preserved on main; no remaining open PR depends on its branch. Exact-head CI is complete and formal review/inline-comment lists contain no outstanding source requests. A narrow status-only claim was recorded before closure; it does not assume product integration ownership. A second independent read verified the closed state, unchanged head, retained branch, preserving main and accurate evidence. [Full preservation proof](pr178-preservation.md).

## PR #167 incremental preservation

A fresh complete Git-tree comparison after the main merge finds 69 of its 90 changed paths identical, five absent and sixteen differing. The old reference filenames have current embedded evaluators; the additional coverage-schema difference reflects contract evolution. Unique fixed assertions, historical receipts and a decimal-string-int64 versus numeric-safe-integer portable-domain question remain. Keep the draft and source ownership intact. This is source preservation, without new runtime or cryptographic analysis. [Detailed comparison](pr167-preservation.md).

## Documentation correction aid

The [four-file patch](completed-coverage.patch) prepares a selective correction to authoritative specs, TODO and their generated traceability. It removes the stale DOM-025 audit-test absence and QA-011 held-lock-ledger absence, names the actual FR-095 golden tests, and updates the QA-041 baseline to 26 files / 73 direct uses. Notice semantics, seeded sustained contention, the remaining direct clocks, seed reporting and all partial statuses remain open.

The isolated commit is `055f4bad2e0cc29ef7f8ba407505d4b122a93031`, parent exact main81ffa, tree `0c717726069aabb629d2accbde93bd5c35f59524`. Patch SHA-256 is `d99cbb326b078fb60c1d737cc01bfc59e91a5598766735df8fab9e03a7741581`. It has no runtime source changes.

Go 1.26.12 and its official binary hash were verified, modules verified and checkout-local GOMOD/Git binding asserted. `make traceability` and `make traceability-check` succeeded with VCS stamping enabled. The generated inventory retained 531 IDs, zero unknown IDs and zero duplicates. The final patch was independently reviewed, including correction of an overbroad member-JSON byte-comparison description. An isolated index seeded from main applied the exact patch and reproduced the stated tree. The working tree is clean.

Only the recorded source/integration owner should apply the aid after reconciling newer documentation and verifying all preimages. No product ref or PR was published here. Preserve the isolated checkout, patch, index and existing caches. This aid updates source inventory, without new runtime acceptance claims.

## Coordination

Global integration remains assigned to `codex-autonomous-01a2318d-20261201` with `workers_finished=false`; #157 has no release and unpublished xSync work remains unreconciled. This owner's external merge does not release other work or transfer integration authority. The canonical coordinator remains separate from main. Keep source refs and all substantive policy/future activation holds.

Entry census covers 210 heads in pages 100 + 100 + 10 + 0. The prior handoff listed 15 PRs. At this run's live entry, 14 remained after the owner's external merge; the redundant closure of PR #178 reduced that to 13. The inherited 29 historical dispositions retain their uncertainty. This scope closed one redundant PR and added its preservation evidence to its description. It made zero product ref changes, merges, deployments or job triggers. The documentation aid remains prepared and all actual-main CI jobs have completed. Source work and held decisions remain unfinished; a successful protocol runner does not promote the 17 partial volumes to complete qualification.


## Current checkpoint and next action

The owned verification/consolidation task is released after all its reviewers finished. The global integration owner and other task records are unchanged. Final direct Actions inspection found zero active and zero queued runs; that observation is not evidence of foreign worker termination. Issue #157 still has two comments and no release.

The final census again covers 210 branch heads in pages 100 + 100 + 10 + 0, with no name additions/removals and only this coordinator advancing versus entry. Its inventory is an observation before the final release commit. Open PRs are 13, versus 14 at live entry. No new product branches or product-ref publication occurred here; the one own PR mutation is the evidence-backed closure of #178. The owner's external #180 merge is verified separately from our actions.

The source owner should reconcile the selective four-document aid against current preimages, then preserve the remaining #174 regression assertions and #167 portable contract/corpus assertions in current readers. Adoption and required candidate qualification remain separate. Keep all policy, privacy, future-module and ownership holds. Preserve original dirty checkout, new documentation checkout, all previous caches/source/native RAW, this run's private logs/artifact and historical evidence; no cleanup, lost-RAW reconstruction or status reruns.
