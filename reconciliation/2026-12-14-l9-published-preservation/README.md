# Published L9 source preservation and ownership reconciliation

Current review against main `29a2a2714bf426e642245fa445b905baaa4a36a9` establishes that the published PR148 slice is already integrated. GitHub reports PR148 merged on 2026-12-01 at 15:30:08Z with merge commit `91905df494392680d8737fd53cf6c31423bc56c3`; its retained source branch still points to `69dc932c0f94a4c53c6416b717c76df876632d67`. The compare API reports that published head as an ancestor of current main (behind0/ahead160).

The large compare returns 300 files and is not complete file-diff evidence. This review instead retrieved all bytes of the two specific test/helper files from both exact heads. Both pairs are identical, including Git blob SHA1 and SHA256. The original published test behavior is therefore retained at source level, rather than inferred from ancestry or ahead counts alone.

| Retained path | Bytes | Git blob SHA1 |
| --- | --- | --- |
| internal/service/sqlite_checkpoint_truncate_linux_test.go | 8065 | ac5ce23d1d909ce9399cadc62b815c77f4999ddd |
| internal/service/sqlite_vfs_fault_linux_test.go | 3091 | 564411a60308152534d1904277a37a304e2c584d |

The active integration queue should no longer treat PR148 as awaiting its original merge. The foreign coordinator record still says published_ci_pending; this review preserves that record unchanged because only its owner may update/release it. The new owned reconciliation record documents the narrower corrected queue status.

## What remains before ownership recovery

| Item | Evidence and next requirement |
| --- | --- |
| Published truncate slice | Already merged; exact two-file source preserved. Retain source ref/evidence; no duplicate implementation, merge or PR closure. |
| Separately recorded local xSync successor | Foreign record names unpublished Windows-worktree files sqlite_checkpoint_sync_linux_test.go and sqlite_vfs_sync_fault_linux_test.go. Their current bytes, location, publication and ownership are not established by this review. Preserve/reconcile that work with its owner; do not take it over or declare it lost/completed. |
| Foreign run/workers | GLOBAL still active/workers_finished=false. Local reviewer completion, issue closure, elapsed time and CI status do not establish external worker termination. A verifiable owner release or termination plus complete work reconciliation is required before claiming integration. |
| Other issue157 lanes | WT4 -> WT1 -> WT3 was the last published sequence. Existing historical completed merges must be removed incrementally from the active queue; that sequence is not a blanket release of all source owners. |
| Exact candidate gates | Core prepared24 remains a separate proposal; current candidate combination, formal approvals, protection configuration, CI and native/platform gates require actual qualification before merge. Source preservation here supplies none of those runtime gates. |

The source reviewer independently checked four full exports, Git blob/SHA256/byte identity and the intended test/helper structure. No Go build/test, fault reproduction, compiler, CI trigger, source edit, product-ref/PR/merge mutation, deployment or activation occurred. No new native pass is claimed; historical merge metadata is distinct from current source proof and from historical runtime evidence. This does not freshly prove the inherited 29 historical disposition events or unavailable anchors.

Source files and review evidence are retained in local l9-published-preservation-20261214. Original worktrees/caches/raw evidence were not cleaned or overwritten. No whole-host or original-dirty-file before/after byte audit is claimed in this source-only round. Root's final native-work resource snapshot was not an admission guarantee; no costly native child was launched.

Existing Core/CPS ownership and policy/activation holds remain. See the [current formal-model review](../2026-12-14-cps-smt-independent/README.md), [Core checkpoint](../2026-12-14-cps-controller-go12612/checkpoint.md) and the [authoritative prepared24 record](https://github.com/djshellshoxxx/circula/blob/814b82edced2f9950c7c5f8b8864f675bde128ab/reconciliation/2026-12-13-trade-listing-correction/README.md) for bounded prior evidence. Agent review is not formal merge approval.
