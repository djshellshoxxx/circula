# GOV-018 write-off audit projection preservation

December 19, 2026 Pacific. Main remains `81ffa5719d4e11e0767011a2fa6d9fcdab21e898`. This isolated aid preserves finer assertions from [PR #174](https://github.com/djshellshoxxx/circula/pull/174) head `4ea52a2c4725e0053dac29c9a3858277a6d8da61` against the current application. It changes one regression file, one directly related specification row and generated traceability. No product behavior change or demonstrated privacy defect is claimed.

## Accepted behavior

The new named regression exercises the actual service and SQLite fixture:

- A missing reason is refused without ledger or audit-count changes. A valid pending write-off leaves the negative balance and ledger unchanged, with no posted adjustment in the member's audit view.
- Independent approval posts the credit. The administrator sees the amount, direction, approver and reason, with populated hash/subject/request metadata as nonempty controls.
- The ordinary member sees the same event ID, sequence and transaction, retaining exact integer amount and completed status. Administrator identity, reason, private metadata and other summary keys are withheld.
- The member's ledger contains the credit adjustment and VerifyLedger succeeds.

The fixture uses the existing temporary SQLite store, production migrations/service methods, a deterministic clock/IDs and the existing cheap test-only Argon configuration. It is not an authentication-floor benchmark, arbitrary tenant test or concurrency workload. The approval event has no nonempty IdemRef, so its empty-field assertion does not independently exercise redaction of a populated IdemRef.

The original broader main write-off test remains unchanged. The new test preserves the old PR's unique audit-view assertions, with stronger exact JSON values, same-event comparison and nonvacuous privacy fields. The GOV-018 spec remains **partial**; default and below-threshold dual-control limitations and owner choices remain open. No policy or activation changed.

## Source and execution

Local commit **8f351dec17720d5f2fcd99a17960158b7afeefec**, sole parent exact main81ffa, tree **a3206937ffba9631df4b32404c237d38d1532c1c**. The [three-file patch](gov018-preservation.patch) is 23,015 UTF-8 bytes, SHA-256 `ccc379e3eaff2776bc96691921c031d4a6da1a56b1f77120b612b74f2424217e`. [Preimages/postimages and evidence bounds](verification.json).

Go 1.26.12 linux/amd64 binary hash, compiler, modules and explicit checkout-local GOMOD/Git binding were verified. Stamping stayed enabled. Python 3.12.16 used only the standard library; no installation was required. Traceability generation and check passed: 531 IDs, 14 built without test citation, zero unknown/duplicate IDs, 895 of 906 legacy citations resolving. This is source inventory, not a project acceptance count.

The [bounded controller](qualification.py) completed six Go commands, all exit zero. Each of normal and race modes ran these two named tests with actual RUN/PASS lines:

- TestGOV018WriteOffAppearsInChangeLogAndMemberHistory
- TestGOV018_WriteOffVisibleInAuditAndHistory

Service vet passed. A separate CLI build passed and its build metadata names the exact candidate revision with vcs.modified=false. Race used explicit halt-on-error / exit code 66. These are two tests per mode, not four distinct cases or a full-suite qualification. [Receipts](receipts.json) · [Result](result.json).

All 12 actual stdout/stderr files were retained private with mode 0600; all six stderr streams were empty. Independent review read every stream, recomputed receipt and all 2,633 manifest hashes, and reviewed the source/spec and final controller. Source guards cover 2,627 tracked files and six SDK tool files, not the full SDK or whole host. No formal GitHub approval is implied.

The profile completed in 51.113 seconds, with observed minima of 6,604,218,368 bytes free output storage and 7,105,843,200 bytes host available memory. Admission floors were 1 GiB output / 3.5 GiB host; monitored abort floors 512 MiB / 2 GiB at 0.2 seconds. Go memory was a 700 MiB soft limit, parallelism two; child/root polling deadlines 240/600 seconds. No abort, rejection, retry, installation or cleanup occurred. These observations are not reservations or future readiness. Output/memory are not hard capped; process-group cleanup and polling are cooperative, and scans/helper syscalls are not externally wall bounded.

Before execution, review caught and fixed missing exact initial-HEAD and final post-child HEAD guards. The final controller also explicitly binds GOTMPDIR. No failed native run or weakened assertion preceded the successful profile. Some discovery commands used incorrect guessed filenames; they were corrected by locating the actual source/spec files.

## Adoption and composition

The exact patch was applied to an isolated index seeded from main81ffa; it reproduced the candidate tree. The working checkout remains clean. This is a tested local commit and a coordinator-preserved aid, not a product ref or PR update.

**Do not apply this patch directly to historical PR #174:** its original file already defines the restored function name. Its source owner must refresh/reconcile the candidate, preserve other unique assertions and avoid duplicate test definitions before adoption.

The prior [four-document aid](https://github.com/djshellshoxxx/circula/blob/2216cfe1c6217d43e14cd8378d23b8184d18f2a8/reconciliation/2026-12-19-main180-verification/completed-coverage.patch) shares generated docs/TRACEABILITY.md. If adopting both, compose the authoritative source/spec corrections and regenerate traceability once; do not stack the alternative generated postimages. Qualify the intended combined candidate through its owner and enforced gates. This profile supplies no full candidate CI/native-platform/formal acceptance.

Preserve `/workspace/scratch/95ea9c3691cf/circula-gov018-20261219`, its checkout, original-source copy, patch, controller, binary, cache references, private RAW/manifest and isolated index. Preserve all previous source/cache/RAW and the original dirty checkout. Do not rerun this closed profile for status.

## Coordination and queue

The owned isolated scope is released with writer and reviewer finished. Global integration remains assigned to codex-autonomous-01a2318d-20261201, active with workers_finished=false. Issue #157 provides no release and unpublished xSync remains unreconciled. Protection access was previously forbidden and remains unknown; this scope did not retry it or assume integration authority. All substantive policy, privacy, future-module and source-owner holds remain.

Main and the 13 open PR heads remain unchanged; no PR changes, new product branches, source-ref publication, merges, CI triggers, activation or deployment occurred here. The branch census covered 210 heads in pages 100 + 100 + 10 + 0: no name changes, only expected coordinator movement. Metadata does not freshly resolve the 29 inherited historical dispositions. Quiet CI is not worker termination. [Inventory](inventory.json).

The completed main81ffa CI proof and #178 closure remain closed in the [prior checkpoint](https://github.com/djshellshoxxx/circula/blob/2216cfe1c6217d43e14cd8378d23b8184d18f2a8/reconciliation/2026-12-19-main180-verification/README.md). Do not reapply adopted fixture repairs, reclose #178 or transfer that main qualification to changed candidates. Next is source-owner adoption/composition of this focused aid and remaining #174/#167 assertions, with existing ownership and holds preserved.
