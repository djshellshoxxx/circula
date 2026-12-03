# Core provider and preservation checkpoint

December 2 Pacific / December 3 UTC. This is a read-only independent qualification lane, not ownership of PR151 or product integration authority. No product branch, PR state, merge or policy decision was changed.

## Current source and completed evidence

Main remains `c00bcb71084e609853132f874939711e6b8fca15`, tree `7f69e71ec49d936e31c9f9d438496d3ebb131e99`. Its original Core46855367811 failed four of nine jobs. Historical main91905/PR140–148 qualification is complete and must not be replayed or used to qualify current main.

| Source | Exact evidence | Result and boundary |
|---|---|---|
| PR149 `9f4062b32abe9431a7361a67b468bd556f1e58bd`, tree `2603b728453591f78be8b1f455b4a362659db02a` | [Core47025071519](https://github.com/djshellshoxxx/circula/actions/runs/47025071519), attempt1 | Eight jobs passed; lint/security failed. This is not an all-gates pass. |
| Same PR149 Linux | Original artifact15685603951, 143705bytes, SHA256 `7947266ab3ded3c4d7124268fad90174246159594e0dafae25b15893fa501958` | Clean synthetic `d0877625aac3fb9bba99a3dcf7dd510dcd5f1e6e`; uncached full race exit0, 3527 named passes, zero failures, six skips, 16 packages passed plus two with no tests. |
| Same PR149 macOS/Windows/browser | Original job logs143975971216/143975971265/143975971000 | macOS uncached full race and Windows uncached full nonrace each recorded16 packages passed plus two with no tests. Browser603 passed, including the two network/listing correction journeys. No Linux named-test counts are assigned to these other platforms. |
| Earlier PR151 `0cb1a591381f04f1491bb45d0f212a3413b80533`, tree `b457efc96357ca13dd07b408f7912d5ee5851011` | [Core47053261356](https://github.com/djshellshoxxx/circula/actions/runs/47053261356), attempt1 | Final observed state: Linux and API/load passed, five other applicable jobs cancelled; conditional native placeholder skipped. Earlier queued snapshots are superseded. |
| That earlier PR151 Linux only | Original artifact15695488399, 148941bytes, SHA256 `827818146615e8ea561c0bb5102f8dacbac65a56d8a06c3d11c0cf5245bc430d` | Clean synthetic `965a250d977b56bf768e453fc6bade8ebef9ff6a`; uncached full race exit0, 3763 named passes, zero failures, six skips, 17 packages passed plus two with no tests. Adds `internal/pwlist`. This is not current-head evidence. |

Both original ZIPs, entry CRCs, complete recorded results and byte digests were independently verified. GitHub commit objects bind each synthetic to the matching source tree and ordered main/source parents. Both record `go test -json -count=1 -race -timeout 30m ./...`, dirty=false and exit0. Recorder `source_digest` values and implementation were inspected; the full source digest was not independently recomputed. The six skips remain explicit, not passes.

The actual PR149 failure is gitleaks `generic-api-key` on the numeric CSRF fixture in `internal/web/form_decoding_test.go:32`. PR151 already replaces it with a descriptive test-only value without changing assertions. Its additional G120 comment documents an inspected existing `http.MaxBytesReader` boundary; G120 was not an observed PR149 job failure because gitleaks failed first. Do not duplicate either source edit.

## Concurrent PR151 advancement and frozen proof

During this review, the foreground worker advanced PR151 to `1f69e451c214fa888f3e2b2c5ec1e70bb2aab35e`, tree `2dd228e43ee4326ccdd8af1206f9cc1ed15d0335`. This became a frozen content-proof baseline below. [Core47061177592](https://github.com/djshellshoxxx/circula/actions/runs/47061177592) ultimately recorded release-target success, six other applicable jobs cancelled and the conditional native placeholder skipped.

It then advanced again to `33f7c580a8886706c8ac3cc5e51579424f8e28a2`, tree `f0bc1862751c046b7ad15ee77bc76fa0b115ef07`, still draft and separately owned, base mainc00. [Core47061964664](https://github.com/djshellshoxxx/circula/actions/runs/47061964664) was pending. The complete 1f69→33f7 compare has23 changed paths and no overlap with the seven confirmation paths, but includes additional password/recovery-related work outside this lane's review. No recovery-policy approval is inferred. The full prepared tree below remains bound to frozen1f69, not33f7. Refresh exact refs and decision/source ownership before publication; no earlier source results qualify the newest source.

Complete GitHub compares prove PR149 and PR150 `e473bb626cfe6991a3580e04b2d1f16445621508` are ancestors of earlier PR151; that PR151 is an ancestor of its newer head. Their work is preserved in history, but no PR was closed and no merge is authorized by this receipt. The foreground candidate includes broad changes beyond this lane's review. New DEC006/GOV022 decision claims and vulnerability-gate changes were observed, not independently accepted or qualified here. Preserve substantive holds and obtain applicable decision provenance and reviews.

## Unique prepared confirmation successor recovered

The released owner-request task preserved an eleven-path confirmation patch, SHA256 `54148c156d0f0e13b1cdf4326cde283cfb0541cc7cc93ff12cdc88b867389c8c`, against PR149. Its seven product/test paths are unchanged in both observed PR151 heads. The prepared leave/terms correction is therefore still absent, rather than superseded by PR151's other work.

`confirmation-product-only.patch` extracts those seven paths exactly (28208bytes; SHA256 `67ce466978a605c9e2c6c4e0a4443383fd35c93faf4d74b6acc0f558a2ae2655`). It moves confirmation fragment targets from surrounding wrappers to the actual unchecked checkboxes and retains the prepared state/blocker/version HTTP and keyboard browser regressions. It changes two production templates and five test files, preserving consent/service/domain policy and escaping. Four stale documentation edits from the original patch are deliberately excluded; reconcile HANDOFF/TODO/QA prose and regenerate traceability against the eventual candidate rather than replacing newer documents.

Native Git reconstructed each complete, nontruncated advertised source tree from all path/mode/blob entries, verified the four existing source blobs, applied the scoped patch strictly, checked exactly seven changes, and reversed it back to exact source contents. No commit or identity mutation was needed.

| Frozen base | Complete base entries | Prepared content tree |
|---|---:|---|
| Earlier PR151 tree `b457efc96357ca13dd07b408f7912d5ee5851011` | 2187 | `5dfd9e344520488e7778f429849b591f1add3126` |
| Frozen PR151 tree `2dd228e43ee4326ccdd8af1206f9cc1ed15d0335` | 2199 | `f25e49f64c602fc87eeaf70f44a55bfe4c82e435` |

All other paths, modes and blobs—including newer documentation—are preserved in each corresponding content tree. These are disposable content/index composition proofs: the patch applies to temporary files in a disposable Git repository, not a pure cached-only application or complete checked-out build. They are not runtime regressions or CI-qualified commits. Prior standalone template red/green and source reviews remain historical; genuine application HTTP/race/browser execution of this successor is still required. Do not replay old probes or apply the old full patch over newer docs.

## Coordination, census and next action

The global owner `codex-autonomous-01a2318d-20261201` remains recorded active/workers_finished=false; its Windows-local L9 work remains unreconciled. This invocation owns only `CORE-149-provider-151-preservation-20261203` and releases only that task after preservation. It does not infer liveness, recover another owner, modify151, merge the coordinator branch, or bypass unknown main protection (the earlier protection403 remains unknown).

The paginated metadata refresh covers182 heads (100+82):178 exact tips unchanged from the preserved180-head branding receipt, two changed (coordinator/API), two new (PR150/PR151), none removed. Eight open PRs before/after:149/150/151 plus held83/85/86/94/107. This invocation created zero product branches/PRs/merges. Prior29 historical semantic dispositions and unavailable old-anchor uncertainty are retained; no new semantic certification or future/policy source inspection is claimed.

Next, the recorded coordinator should reconcile the foreground151 worker and local L9/source ownership; refresh actual main/head/CI and use151's existing combined history rather than a duplicate refresh branch. The foreground owner can apply this seven-path proposal once after rechecking exact base blobs, reconcile documents/generated inventory and qualify the actual final combination. Preserve149/150 refs; close them as redundant only after fresh preservation/dependency/requirements checks and recorded successor disposition. Obtain required current-head CI, applicable reviews/decision provenance/protections and ordinary serialized merge, then qualify actual main/native platforms separately. Continue useful nonconflicting work while queues run.

Local original `circula` remains at `fdb29140fc200d402de74d61cdc5d449362e4ac4` with seven unrelated dirty paths, untouched. Previous private worktrees/SDK are absent in this executor; no local Go, browser or cold SQLite retry was performed. UX047/L9 remain partial; manual/device/external/locale and policy/future holds remain.

`receipt.json`, `independent-review.md`, the scoped patch and full original evidence archive accompany this checkpoint. Original Windows log CRLF and ZIP bytes are preserved.
