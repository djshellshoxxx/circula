# Conditional self-removal: reproduced, corrected and locally qualified

December 2, 2026 Pacific. **Prepared source correction, not a product ref publication or merge.** This supersedes the incomplete functional-red gate in the earlier [service handoff](../2026-12-02-api-service-qualification/README.md). Integration remains separately owned and required CI remains open.

The unmerged API candidate compared a persisted membership ETag against an effective principal whose roles include temporary recovery grants. A member with an unchanged stored membership and live temporary administrator access therefore received false412 on the self-removal alias. The genuine native non-race regression reproduced that exact HTTP412/want200 failure (exit1). Only then was production code changed.

`DepartMember` now rereads the persisted self membership **inside the same existing write transaction**, and only when a conditional self-removal supplies an expected revision. That record is used only for the revision comparison. The effective principal/target still drives every existing authorization, last-admin, blocker, role-cleanup and audit path. Administrator-other-member and empty-precondition legacy behavior remain unchanged. No recovery-policy decision, protocol bypass, ledger/storage migration or privacy change.

The final regression retains two persistent administrators, uses ordinary Alice credentials with a live temporary grant, verifies that a stale strong ETag is rejected without an audit write, then proves current-tag departure and exactly-once replay. The additional stale control was added after the original functional red. Existing assertions remain intact.

## Actual native proof

| Scope | Result |
| --- | --- |
| Genuine pre-fix API regression, non-race | Exit1; one failed parent/package, exact false412. |
| Final complete API + contract packages, non-race | Exit0; **499 named passes, zero failures/skips**. API21.087s; contract4.229s. |
| Complete service package, non-race | Exit0; **1,287 named passes, zero failures, three explicit skips**,87.257s. Skips: opt-in sign-in timing, opt-in load, and QA010 child-process helper. |
| Focused race using actual helpers_test.go + member_revision_test.go | Exit0; **37 named passes, zero failures/skips**, command-line-arguments package41.645s. Real production API/service/SQLite imports; reduced test-file compilation scope. This is not a full API/service/project race pass. |
| Affected API/contract/service vet; changed-file formatting/diff; matrix freshness | Passed. Empty vet/build logs alone are not exit witnesses; native tool completions and marker files supply the exits. |
| Native cmd/circula build | Exit0; Go1.26.11 Linux/amd64, correct module; VCS stamping enabled at localb800 with modified=true. Binary checksum/stamp recorded; binary is not inside the archive. |
| Independent review | Exact source, genuine red, final test/green, service/race results, binary metadata and content composition approved with no bounded blockers. Reviewer inspected evidence and did not rerun tests. |

Original JSONL, command/exit receipts, source hashes and review are in evidence.tar.gz and receipt.json. Earlier failed/running-at-loss service/race attempts remain historical diagnostics, not successful runs. Prior499/498 counts from other source revisions are not substituted for the final proof above.

## Consolidated source and composition

Use **complete-candidate.patch ONCE** against remote API source `005d7585750314887b972e33d85b017d43dc5f2a`: seven repair paths,210insertions/4deletions, result tree `a62cc674452f8de96bd8d1c25522783a580340aa`. It includes the earlier bodyless/schema correction, regression/citation, Git-root isolation repair, and this self-removal correction; do not also stack the superseded half-patches. `overlay-repair.patch` is the smaller two-path delta against regression-only treefc6d, for review rather than duplicate application.

Native forward/reverse patch checks and exact tree checks pass. Read-only fetch obtained current main `c00bcb71084e609853132f874939711e6b8fca15` without updating FETCH_HEAD, tags or branch refs. Fresh temporary **index-only** three-way composition over main91905 produced `fdfdf5dde9bf11d4b4944231f2e0519ff330727c`. All30 candidate-delta blobs (including original API work), all seven repair blobs and all four current-main branding blobs are preserved;34total changed paths versus91905. This is **content preservation only**: no merge commit, tested composed checkout or CI pass is claimed. A reused-index verification attempt refused overwrite; the fresh index-only check succeeded without touching the worktree.

## Execution capacity, ownership and next action

This run reclaimed only its own reproducible SDK download archive and three old binaries, recording their sizes/hashes first. Extracted SDK, code, raw evidence and unrelated dirty work remain. The removed SDK archive matched its official saved checksum; it is no longer retained locally. Non-race runtime plus warm valid build caches made execution possible after prior ENOSPC/compiler/executor failures. A146,656,295-byte cache export exceeded the workspace safety reserve and was **not** copied there; no durable cache guarantee. Do not blindly repeat the earlier failed heavy commands.

Canonical global owner is still recorded active and its Windows-local same-L9 successor remains unreconciled. Only own additive runtime-resume task is released; no integration takeover. Mainc00 and API005d product refs remain unchanged by this run; mainCI46855367811 is still queued on the last fresh read, not green. Two metadata pages enumerate180heads; five open policy PRs remain83/85/86/94/107, with no new remote branches/PRs/product merges. Prior29 historical dispositions/old-anchor uncertainty are reused; no future/policy source inspection or activation.

Next recorded coordinator: reconcile source/local ownership, refresh actual refs, preserve original API commits and current-main work, apply the consolidated patch in the EXISTING candidate, qualify the actual combination with all applicable source CI/reviews/protections, ordinarily merge with serialization, then verify actual-main/native platforms. Current-main CI, full-project/full-service race, browser/platform/manual/external and bounded fuzz/load/reproducibility/packaging gates are not closed by this local proof. Routine merge authorization exists; no generic owner reapproval is requested. Prior unknown local Git identity still needs reconciliation before native commits. Keep coordinator branch out of main and preserve all substantive holds.
