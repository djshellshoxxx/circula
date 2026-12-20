# Administrative audit projection preservation

December 19, 2026 Pacific. **One complete seven-file aid** now combines two focused application regressions from [PR #174](https://github.com/djshellshoxxx/circula/pull/174), related coverage corrections and regenerated traceability. Main remains `81ffa5719d4e11e0767011a2fa6d9fcdab21e898`. The application behavior already exists; these are preserved regression assertions and accurate source inventory, with no demonstrated product privacy defect or policy change.

## Final candidate

Local commit **669d0396afa33e9010bfa667568c8ba0b7bbae87**, tree **14f1f46ef6cba14efce832cd8583bf2db19f864a**. History preserves the GOV-only commit 8f351dec, related QA commit 944a85be and document composition 9bedd3e4 before the final refusal-control repair.

[Complete patch](complete-audit-preservation.patch): **74,162 UTF-8 bytes**, SHA-256 `d04850b5fbb1f9a9487c5ebc12766bb2751a547d4976d6243faabf4b9c6b275d`. Exact seven-path preimages/postimages and limits are in [final verification](final-verification.json). An isolated index seeded from main81ffa applied this exact patch and reproduced the final tree. Checkout remains clean.

| Slice | Preserved behavior |
| --- | --- |
| GOV-018 write-off | Missing reason changes no aggregate ledger/transaction/audit state. Pending approval posts nothing. Independent approval produces the same administrator/member event, retains exact amount and member credit entry, and withholds administrator identity/reason/private metadata from the member. VerifyLedger succeeds. |
| QA-022 per-member limit | 5000→1000 takes effect immediately under the existing implementation, with −3000 unchanged. Exactly one fixed-text notice excludes private details. Member audit shows exact before/after limits and only safe fields, corresponding to the populated administrator event. Additional debit is refused; aggregate ledger state and VerifyLedger remain valid. |
| Documentation | The prior tested aid's three authoritative postimages correct DOM-025, FR-095, QA-011 and QA-041 inventory. The GOV-018 stale test-gap row is corrected. Shared traceability was regenerated once for the complete source combination. Partial statuses and remaining notice/contention/clock/seed gaps remain. |

Both new tests use the existing temporary SQLite store, production service/migrations, fixture clock/IDs and unchanged cheap test-only Argon setup. This is not an authentication-floor, arbitrary-tenant, timing, stress or concurrent-workload qualification. The member views are checked against nonempty administrator actor, reason, hashes, subject and request fields. IdemRef starts empty in these operations, so that particular assertion does not exercise redaction of a populated value.

The final write-off refusal checks retain the original helper's aggregate balances, entry count/sum, transaction count and audit count. These assertions and VerifyLedger do not prove exhaustive bytewise row immutability. Preserve the remaining unique #174 assertions; this is not blanket equivalence or redundant-closure evidence for that PR.

GOV-018 and QA-022 remain **partial**. Below-threshold/default dual-control limitations and the per-member notice-before-effect gap are not resolved by tests. No substantive decision or held activation is inferred.

## Exact combined qualification

Actual **Go 1.26.12 linux/amd64**, verified pinned SDK binary, modules and compiler; explicit GOMOD/GIT_DIR/GIT_WORK_TREE/GIT_INDEX_FILE, enabled VCS stamping and offline module lookup. Python 3.12.16 used the standard library, with no new installation. Existing valid caches were reused and native builds serialized.

The [final controller](final-qualification.py) ran six Go commands, all exit zero. Each of normal and race modes ran these **three named tests**:

- TestGOV018WriteOffAppearsInChangeLogAndMemberHistory
- TestGOV018_WriteOffVisibleInAuditAndHistory
- TestQA022MemberLimitReductionNoticeAndChangeLogEntry

Every named test has actual RUN/PASS records. This is three tests per mode, not six distinct cases or a full suite. Service vet passed. A separate CLI build passed; metadata reports the exact final commit, Go 1.26.12, CGO enabled and vcs.modified=false. Race used explicit halt-on-error / exit code 66. [Receipts](final-receipts.json) · [Result](final-result.json).

Independent review inspected final source/specs/controller and all 12 actual RAW streams, recomputed every receipt hash and all 2,634 manifest hashes. All six stderr streams were empty. Guards cover 2,628 tracked source files and six SDK tool files, not the full SDK or host. No formal GitHub approval is implied.

Traceability generation/check passed: 531 IDs, 14 built without test citation, zero unknown/duplicate IDs, 895 of 906 legacy citations resolving. This is source inventory, not an acceptance count. Formatting and diff checks passed. The earlier document postimages were independently matched, including the unchanged 26-file/73-use clock baseline.

The final profile completed in **50.876 seconds**. Observed minimum free storage was 5,310,906,368 bytes and host available memory 7,102,087,168 bytes. Admission floors: 1 GiB output / 3.5 GiB host; monitored abort floors: 512 MiB / 2 GiB at 0.2 seconds. Child/root polling deadlines: 240/600 seconds; Go soft memory limit 700 MiB, parallelism two. No abort or unchanged failed retry occurred. Resource/process-group controls are cooperative, scans/helper syscalls are not externally wall bounded, and there is no hard memory/output cap. Observations are not reservations or future readiness.

Go performed its normal temporary-fixture cleanup; database files were not archived. All source, controllers, RAW, binaries, cache references and indices remain preserved. No prior-artifact/cache cleanup or lost-RAW reconstruction occurred.

## Composition and adoption

Use the **complete seven-file aid once** on an owner-reconciled current candidate. Do not stack it with the earlier GOV-only, four-file or prior four-document aids: their generated traceability postimages are alternatives. Their original commits and qualification bounds remain preserved in history and local root / combined directories; the stronger refusal assertions belong to the final profile.

**Do not apply directly to historical #174.** Its original file already defines both restored function names. Its source owner must reconcile duplicate definitions and preserve other unique cases during refresh. If selecting components into newer work, compose authoritative source/spec changes and regenerate traceability once. Full final-candidate CI/native-platform/formal qualification and product adoption remain pending with that owner; no product ref was published here.

Preserve `/workspace/scratch/95ea9c3691cf/circula-gov018-20261219`, including checkout, original source copy, all three profile output roots, complete patch, binaries, private RAW/manifests, caches and isolated indices. Do not rerun completed profiles for status. The earlier GOV-only proof remains at [4e0c61bd](https://github.com/djshellshoxxx/circula/blob/4e0c61bd36dd8db6666ac15fd8f9f2d38a0cecc1/reconciliation/2026-12-19-gov018-preservation/verification.json), with its original narrower assertions.

## Coordination

Only this owned record and reconciliation prefix changed remotely. Main and all 13 open PR heads remain unchanged: **13→13 PRs**, zero product branches/ref changes, PR mutations, merges, CI triggers, activations or deployments. [Census](inventory.json): 210 heads, pages 100 + 100 + 10 + 0, no name changes and only expected coordinator advance. The 29 inherited historical dispositions remain uncertain.

The owned scope is released after writer/reviewer completion. Global integration remains assigned to codex-autonomous-01a2318d-20261201, active with workers_finished=false. Issue #157 still has two comments and no release; unpublished xSync remains unreconciled. Quiet CI is not worker termination. Prior protection access was forbidden and remains unknown; it was not retried here. All policy/privacy/future-module/source-owner holds remain.

The [actual-main CI proof and #178 closure](https://github.com/djshellshoxxx/circula/blob/2216cfe1c6217d43e14cd8378d23b8184d18f2a8/reconciliation/2026-12-19-main180-verification/README.md) are already complete and retain their bounds. Do not reapply adopted fixture repairs, reclose #178 or transfer that main qualification to this changed candidate. Next is recorded-owner adoption of the complete aid and reconciliation of the remaining #174/#167 work.
