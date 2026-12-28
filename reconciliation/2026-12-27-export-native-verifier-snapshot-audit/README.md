# Export native verifier snapshot audit

An isolated audit found and prepared a repair for a future evidence-review command failure. **Native launch remains held.** The original incomplete verifier remains private and untouched; its worker is still UNRECONCILED. This audit neither recovers that ownership nor approves the launch envelope.

The source checkpoint is [fc6c794](https://github.com/djshellshoxxx/circula/blob/fc6c794748311b783661d5269f095494166a056d/reconciliation/2026-12-27-export-memory-native-profile/README.md). Claim `03093ed1e6c33e204fefd52ae295e9642f853dea` owns only this new snapshot-audit namespace. The canonical coordination branch must never merge into main.

## Concrete finding and repair aid

`Verifier.verify()` returns `PASS_PASSIVE_ORIGINAL_EXPORT_MEMORY_MAC_RACE`, while `run_review.py` tests the historical `PASS_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE` label. If a future original capture passed every verifier gate, its report would say PASS but the command would exit 1. No native success or capture has occurred in this profile.

[repair/entrypoint.patch](repair/entrypoint.patch) changes one status literal against original SHA-256 `0a1dee6af44d5521e88857c481c183cea8b4c60c11406bccde5133e6263c720f`. The private candidate is `1be4df635912373c767f55adc333592ac8f52d50bc04f829c291a5f978d352dd`. Its inverse exactly restores the original; AST comparison permits only that literal replacement. This is a tested **UNADOPTED repair aid**, awaiting independent review and reconciliation by the original owner.

## Executed preparation and limits

Python 3.12.16 standard library was ready; no extra libraries were required. A separate snapshot captured all 20 original passive-review files plus 124 mandatory writer pins and the prepared request/refreeze. Pre-copy, post-copy and post-audit hashes matched. Boundary hashes do not establish continuous monitoring, worker termination or storage continuity.

The untouched snapshot's 16 guarded preparation methods passed: zero errors, failures, skips or forbidden actions; writer pins unchanged. A new seven-method source-AST contract suite failed exactly its consumer/producer comparison on the original and passed all seven methods on the repair. The repeated original/repair modes are the same seven methods. They inspect source AST and partial synthetic fixtures; they do not execute the review entrypoint, captured controller, Go, SDK, binaries or native tests, and create no native-success artifact. Original failing and passing attempts, snapshots, stdout and stderr are retained privately.

The 16 existing methods cover partial evidence rejection, exact library selection, malformed/split diagnostics, module/buildinfo records, MachO bounds, source-tree derivation, RAW receipts, capacity observations, nested-cache manifest coverage and toy ZIP integrity. Their PASS is preparation evidence, not native qualification or evidence authenticity. The repair and this publication have no new independent review or formal approval. No usage-limited worker was retried.

## Current state and next action

The request remains PREPARED_NOT_OPEN, launch_authorized=false, independent_review_sha256=null. The actual new workflow remains unregistered. All 124 source pins, prior profile bytes, source composition `5ee0e0a3a4e7401863c0a3fbb004b0ded4fa1e84`, main `92e00eb4d805d62d62c84956b86c43b3b71a4350`, PR #216 head `6e7c999b7c02ff4f3f85256b68235c8f923a921f` and displayed base `3ad8ff2db73f197b8e7e474d9a00635d1dd10e34` are unchanged.

Before launch, the actual owner must reconcile the interrupted passive preparation, review/adopt this repair against the exact or newer preimage, complete independent launch-envelope/passive-verifier preparation review, and refresh the whole-state/source/124-pin/admission guards. No launch, workflow registration, native acceptance or source/integration ownership is inferred from this audit. Actual original run/launch/OPEN/review identities do not yet exist; the frozen passive contract still rejects missing bindings. Do not populate them with guesses or treat an unbound/queued/result-only capture as qualification.

The latest actual-main CI run 52093015560 remains completed FAILURE, attempt 1. The historical Mac export memory fixture reached the application's default duration limit; the prepared 120-second per-export fixture budget remains unqualified by native execution. Prior selected 711 platform evidence does not qualify the changed 5ee source.

## Consolidation and preservation

The incremental branch metadata census covered 266 heads in pages 100+100+66+0, including heads without PRs. Open PRs stayed 35→35, with an empty second page. No branch names or PR heads/bases changed; only the coordination head advanced. Broader semantic coverage remains incomplete, including 29 inherited uncertain dispositions; this audit does not freshly prove them. No own product branches, product refs, PR mutations, closures, merges, activation or deployment occurred.

Original incomplete verifier files and full local snapshots remain private. The public subset contains the new patch, regression source, concise reports and metadata, not those private original bodies or captured logs. All accessible prior evidence/source/RAW/SDK/cache/drafts/indices remain preserved. Public source/hash commitments do not reconstruct missing older RAW.

The global integration owner remains ACTIVE/workers_finished=false/xSyncUNRECONCILED. This scope does not transfer that authority. SEC-026, GOV-021/reviewer-recovery/audit-conflict, fifteen future modules and all other owner/privacy/activation holds remain. UX-047 and the core remain unfinished; task enablement and schedule are unchanged.

A later [capacity-observation duration audit](observation-duration/README.md) reproduced eleven invalid-duration acceptances and prepared a separate one-line validation repair. It also remains unadopted pending independent review; the original verifier and held launch are unchanged.

Both repairs now passed a separate [combined preparation check](combined-repair/README.md): 16 existing plus seven status and seven duration methods. This remains unadopted, without independent repair/envelope review or native qualification.
