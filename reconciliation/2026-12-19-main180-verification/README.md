# PR #180 actual-main reconciliation

December 19, 2026 Pacific. The repository owner merged PR #180 at **81ffa5719d4e11e0767011a2fa6d9fcdab21e898**, with parents `3cd1b8867f91a1ccd04c6de137f24cd919dac09b` and `d7eb3de54b0c32775c912ffabd7638cb4ff603d6`. The actual merge tree is **3ebd7ad9f50d1cc3f41613931e4846b46fe3e4e3**, exactly equal to the reviewed head and its qualified synthetic merge. All ten product jobs on the PR head completed successfully; Mergify remained neutral. The merge occurred at 02:10:18 UTC on December 20 (December 19 Pacific). [PR](https://github.com/djshellshoxxx/circula/pull/180) · [Actual merge](https://github.com/djshellshoxxx/circula/commit/81ffa5719d4e11e0767011a2fa6d9fcdab21e898)

## Separate actual-main evidence

[Run 50568849873](https://github.com/djshellshoxxx/circula/actions/runs/50568849873) checks the actual main commit.

- [Windows job 156035814869](https://github.com/djshellshoxxx/circula/actions/runs/50568849873/job/156035814869) completed successfully. Its exact checkout and Go 1.26.12 windows/amd64 are recorded in the log. The full command `go test -count=1 -timeout=20m ./...` passed 23 packages, plus one package without tests. This is ordinary Windows testing, with runtime skips unenumerated by its nonverbose output.
- [Protocol job 156035814952](https://github.com/djshellshoxxx/circula/actions/runs/50568849873/job/156035814952) completed successfully at the same main SHA. Actual Go 1.26.12 linux/amd64, 11 Rust suites / 412 conformance vectors, 18 Node/WASM runtime checks and the final successful runner result were read from the complete log. The report describes 17 partial protocol volumes. This preserves the represented-rule bounds.
- Linux and macOS actual-main race jobs remain active at this checkpoint. They are not recorded as passes. Static/security, browser, API, build and reproducibility jobs have succeeded.
- The existing Pages workflow also reported a deployment for this main SHA outside this scope. No deployment was initiated here.

Both complete decoded Windows and protocol logs were independently reviewed and retained with mode 0600 in `/workspace/scratch/95ea9c3691cf/circula-main180-20261219`. Their SHA-256 values are `90a1923b6585ac7266b9eea322c2e3568883365ab7374c1c5b412c00c4991228` (Windows, 22794 UTF-8 bytes) and `aed3364ac8736c5edda58b3da129095f73b52abbc36b006956a19ad7340600bf` (protocol, 128311 bytes). No reruns or new CI jobs were triggered.

## Completed source preservation and residuals

PR #180 is merged. The fixture fixes and selected recovered tests are on main, so their original implementation and merge steps leave the active queue.

Independent comparison of PR #174 head `4ea52a2c4725e0053dac29c9a3858277a6d8da61` against this main finds it **partially preserved**:

- The DOM-025 transition audit test is preserved verbatim. The distinct administrator-notice specification gap remains.
- The FR-095 ledger golden test and all seven fixture asset blobs are preserved, with additional member coverage. Ledger JSON/CSV and member CSV use byte comparisons; member JSON uses semantic comparison.
- The single held-lock QA-011 posting/refusal/retry test is preserved verbatim. The seeded sustained hot-account retry scenario remains unique.
- QA-004 system exemption is covered by the current named tests, including absolute balance boundaries. Six old direct-clock migrations are superseded by the existing fixture clocks and the smaller baseline.
- Remaining original assertions include finer write-off privacy fields, some full-state refusal snapshots and member-specific limit audit details. Positive approval and independent-decision audit controls largely have current equivalents. Preserve these distinctions when reconciling the old draft; no blanket redundant closure is justified.

[Preserving tests](https://github.com/djshellshoxxx/circula/tree/81ffa5719d4e11e0767011a2fa6d9fcdab21e898/internal/service) · [Original draft](https://github.com/djshellshoxxx/circula/pull/174)

## Documentation correction aid

The [four-file patch](completed-coverage.patch) prepares a selective correction to authoritative specs, TODO and their generated traceability. It removes the stale DOM-025 audit-test absence and QA-011 held-lock-ledger absence, names the actual FR-095 golden tests, and updates the QA-041 baseline to 26 files / 73 direct uses. Notice semantics, seeded sustained contention, the remaining direct clocks, seed reporting and all partial statuses remain open.

The isolated commit is `055f4bad2e0cc29ef7f8ba407505d4b122a93031`, parent exact main81ffa, tree `0c717726069aabb629d2accbde93bd5c35f59524`. Patch SHA-256 is `d99cbb326b078fb60c1d737cc01bfc59e91a5598766735df8fab9e03a7741581`. It has no runtime source changes.

Go 1.26.12 and its official binary hash were verified, modules verified and checkout-local GOMOD/Git binding asserted. `make traceability` and `make traceability-check` succeeded with VCS stamping enabled. The generated inventory retained 531 IDs, zero unknown IDs and zero duplicates. The final patch was independently reviewed, including correction of an overbroad member-JSON byte-comparison description. An isolated index seeded from main applied the exact patch and reproduced the stated tree. The working tree is clean.

Only the recorded source/integration owner should apply the aid after reconciling newer documentation and verifying all preimages. No product ref or PR was published here. Preserve the isolated checkout, patch, index and existing caches. This aid updates source inventory, without new runtime acceptance claims.

## Coordination

Global integration remains assigned to `codex-autonomous-01a2318d-20261201` with `workers_finished=false`; #157 has no release and unpublished xSync work remains unreconciled. This owner's external merge does not release other work or transfer integration authority. The canonical coordinator remains separate from main. Keep source refs and all substantive policy/future activation holds.

Entry census covers 210 heads in pages 100 + 100 + 10 + 0. PR count decreased from 15 to 14 through the external merge. The inherited 29 historical dispositions retain their uncertainty. This scope made zero product ref changes, PR mutations, closures, merges, deployments or job triggers. The documentation aid remains prepared, while actual-main race verification continues.
