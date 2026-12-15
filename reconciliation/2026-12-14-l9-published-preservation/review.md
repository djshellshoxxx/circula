# Independent published L9 source-preservation review

Reviewer: `runtime_resume_review`. Read-only inspection and standard-library hashing of four complete supplied files; no Go, SQLite, fault-injection, native test, CI, or publication execution. This review writes only this local report. No source or Git ref was changed.

## Exact file preservation

The supplied copies at published head `69dc932c0f94a4c53c6416b717c76df876632d67` and main `29a2a2714bf426e642245fa445b905baaa4a36a9` are byte-for-byte equal for both paths. All bytes were read. Computed Git blob SHA1 values match the root's connector-reported values.

| Path under internal/service | Bytes | Git blob SHA1 | SHA256, identical at both heads |
| --- | ---: | --- | --- |
| sqlite_checkpoint_truncate_linux_test.go | 8,065 | ac5ce23d1d909ce9399cadc62b815c77f4999ddd | fd72f9d7cd967be782ee4559410ac2d8df1f522ae1068d9d44f4e7ad1eb1cb20 |
| sqlite_vfs_fault_linux_test.go | 3,091 | 564411a60308152534d1904277a37a304e2c584d | 7c7dc8b2bc572699fe80033b418b0d7c536628dfc6b95ff82c9fdcabd44184c0 |

Exact-head extraction provenance relies on the root's connector receipts. Hashing the supplied bytes alone does not independently establish their membership in remote commits.

## Intended assertions preserved in source

Both files are Linux-only. The single named test is `TestSQLiteCheckpointWALTruncateFailurePreservesCommittedTrade`; the second file supplies its VFS hook and contains no separately named test. The source comment maps this scenario to L9 / LED-4 / LED-6 / DAT-025.

The test sets up prior and target trades and runs the checkpoint scenario in a dedicated child process. Its intended assertions cover:

- A healthy prior WAL truncate forwards through the original VFS callback.
- The target trade commits posting, ledger sequence and entries, balances, history, idempotency, audit and notification effects, with posting observer and audit sink publication exactly once.
- The hook fails one matching WAL `ftruncate(fd, 0)` with EIO; the checkpoint must report `SQLITE_IOERR_TRUNCATE`. Matching uses WAL device/inode identity and zero length; nonmatching calls forward to the original callback. The hook verifies installation/restoration of the process-global callback and keeps its typed callback state reachable across an explicit GC.
- The failed truncate preserves the measured live committed state without republishing the trade. The child emits evidence and exits without normal last-close checkpointing.
- The parent checks WAL bytes after that exit, reopens and compares committed state, replays the original idempotency key without a new posting or audit sink call, performs a healthy truncating checkpoint, reopens again, and requires `integrity_check` to return `ok`.

These describe retained test assertions, not newly observed behavior or proof that their dependencies execute successfully. Other harness files, production code, toolchain behavior and platform coverage are outside this two-file comparison.

## Scope and disposition

**PASS for exact preservation of these two published source files.** No source-preservation defect was found within this comparison.

Root reports PR148 merged as `91905df494392680d8737fd53cf6c31423bc56c3` at `2026-12-01T15:30:08Z`, unchanged published branch head, and compare metadata showing zero behind / 160 ahead for main relative to that head. The large comparison's 300-file list is truncated; it cannot support an all-files preservation assertion. This reviewer did not perform a fresh remote metadata query.

This result does not establish a new runtime/CI pass, recover private raw evidence, certify all L9 work complete, or preserve the separately unpublished local xSync successor. It does not resolve the foreign `published_ci_pending` state, terminate a foreign worker, transfer GLOBAL/integration ownership, or authorize activation/merge. Those boundaries remain unchanged.
