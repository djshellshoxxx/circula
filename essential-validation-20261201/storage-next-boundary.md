# Remaining L9 storage-failure qualification — December 1, 2026

## Finding

Recommended next bounded engineering slice: qualify failure of the final WAL truncate during `PRAGMA wal_checkpoint(TRUNCATE)`, after a trade has fully committed and its pages have been backfilled into the database.

This is a missing failure-mode qualification. This read-only audit established no new production correctness defect and ran no tests or fault experiments. A production change should follow a reproduced defect, if the proposed regression exposes one.

Inspected local `68285e446b49b2bfe56e1be93d4c4fc7ed1867f7`, whose tree exactly matches published PR #147 head `3aa3be06500277e7130cb537bd3f093306069bb0`: `536823955e48d9628d66af9430a80665abf913d6`. The implementation worktree remained clean. Finish the frozen #147 candidate's qualification/integration before opening overlapping work.

## Existing boundaries

| Boundary | Current repository evidence | Limit |
|---|---|---|
| Posting-operation errors | [atomicity_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/service/atomicity_test.go) | Returned repository-method errors during the posting unit. |
| Process termination | [qa010_crash_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/service/qa010_crash_test.go) | Restart consistency; separate from physical device or power-loss failure. |
| SQLite allocation exhaustion | [sqlite_full_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/service/sqlite_full_test.go) | Actual engine SQLITE_FULL late in a transaction. |
| Partial WAL write before a complete commit frame | [sqlite_ioerr_linux_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/service/sqlite_ioerr_linux_test.go) | Actual child-process file-size-limit failure yields SQLITE_IOERR_WRITE; this fixture has a definite original-state outcome. |
| Database-file write during checkpoint | [sqlite_checkpoint_linux_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/service/sqlite_checkpoint_linux_test.go) | Actual SQLITE_IOERR_WRITE after commit; committed-state preservation, restart, replay and checkpoint recovery are checked. |
| Lost acknowledgment after COMMIT | [commit_ack_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/store/commit_ack_test.go) | Already tests pre-COMMIT rejection and error after real successful COMMIT, cleanup/connection handling, durable state and same-key recovery. This is a driver-boundary model. |
| Late row-read failure | [member_read_failure_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/store/member_read_failure_test.go) and [recovery_internal_test.go](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/internal/store/recovery_internal_test.go) | Incomplete member/migration reads, error propagation, rollback and recovery at the driver-row boundary. |

Generic acknowledgment-loss or late-member-read wrappers would repeat existing coverage. Actual SQLite reads, sync failures, checkpoint truncation and physical device/power-loss behavior remain distinct gaps.

## Current dependency inspection

[go.mod](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/go.mod) pins modernc.org/sqlite v1.63.0 and modernc.org/libc v1.80.1. The installed pinned primary source was inspected; the older storage note's v1.60.1 inspection is historical.

In `_walCheckpoint`, the relevant successful path synchronizes the WAL, copies eligible pages into the database, truncates/synchronizes the database, records backfill, resets the WAL-index header for TRUNCATE mode, and then attempts to truncate the WAL to zero. The last operation is a distinct failure boundary after the shared-memory reset. Its expected persistent outcome is the complete already committed financial unit.

Relevant module sources:

- `modernc.org/sqlite@v1.63.0/lib/sqlite_g_000000000003fd6b.go`: `_walCheckpoint`, `_unixGetSystemCall`, `_unixSetSystemCall`.
- `modernc.org/sqlite@v1.63.0/lib/sqlite_g_0000000000007f80.go`: `_robust_ftruncate` dispatches through the native VFS system-call table; `_unixTruncate` maps failure to SQLITE_IOERR_TRUNCATE.
- `modernc.org/sqlite@v1.63.0/lib/sqlite.go`: native VFS access and its system-call callback fields.
- `modernc.org/sqlite@v1.63.0/lib/sqlite_g_000000000003fffc.go`: `_full_fsync` calls libc.Xfsync or libc.Xfdatasync directly.

The coordinator's adjacent source-hash manifest identifies the exact inspected files. This inspection proposes a hook; it does not establish a working callback harness.

## Proposed acceptance

Suggested name: `TestSQLiteCheckpointTruncateFailurePreservesCommittedTrade`.

1. Reuse the existing committed-trade checkpoint fixture in a dedicated Linux child process. Pin one production-store connection, disable automatic checkpointing, retain an earlier completed trade, and commit the target trade with a fixed idempotency key.
2. Snapshot entries, balances, status history, ledger sequence, audit chain/head, notifications and idempotency result using the existing raw SQL boundary helpers. Confirm one posting observation and audit-sink event.
3. First prove the callback bridge and lifetime in a small feasibility check. Preserve the native VFS ftruncate callback and forward every call except an armed, one-shot request for the actual WAL descriptor at length zero. Record the reached descriptor/operation, return an appropriate errno, then restore the callback. The process-global table requires child isolation and no parallel fixture.
4. Execute `PRAGMA wal_checkpoint(TRUNCATE)` and require extended SQLITE_IOERR_TRUNCATE from the real driver. BUSY, a fabricated repository error, or an unfired hook must fail acceptance.
5. After restoring the hook, require the complete committed SQL state, intact ledger/audit verification and no additional posting/sink effect. Preserve database/WAL files before normal shutdown. Database bytes may legitimately change during backfill, and shared-memory bytes may change during header reset; byte-for-byte equality is inappropriate for those files at this boundary.
6. Exit without closing SQLite, reopen normally, and require the same committed state. Retry the original idempotency key and require the original result with no extra entries, ledger sequence, audit rows or notifications.
7. Complete a healthy checkpoint, require an empty WAL, reopen again, and require the same committed snapshot, integrity_check=ok and passing ledger/audit verification.

A passing result would qualify an injected writable-VFS truncate failure and its real SQLite recovery path. It would not establish observed hardware failure, power-loss durability or platform-wide coverage.

## Following priorities

| Order | Boundary | Additional requirement |
|---|---|---|
| 1 | Final WAL truncate during checkpoint | The smallest distinct addition above, with a definite committed-state expectation. |
| 2 | WAL-sync and database-sync failures during checkpoint | Distinct operation targeting and evidence for each sync location. |
| 3 | FULL-synchronous commit failure after a complete commit frame | Accept only original or fully committed restart states; prove same-key convergence without duplicate posting. |
| Separate | Actual SQLite database/WAL read failure | Prove the real read was reached and failed; driver Rows.Next injection does not establish this. |

A naive xSetSystemCall("fsync") replacement would not exercise this pinned implementation's direct `_full_fsync` path. A sync-specific VFS or isolated syscall mechanism needs its own verified hook and operation counter.

## Documentation and scope

The [storage qualification record](https://github.com/djshellshoxxx/circula/blob/3aa3be06500277e7130cb537bd3f093306069bb0/docs/qa/sqlite-storage-failure-qualification.md) correctly keeps broader read/fsync/truncate and uncertain-commit qualification open. Append current dependency inspection and new results while preserving historical receipts; also enumerate the already existing driver acknowledgment/read tests.

Keep the next slice tied to LED-4, LED-6, DAT-025 and restart consistency. Preserve append-only ledger/audit behavior, production synchronous defaults, dependency pins, migrations and transaction semantics. Do not close L9 from one injected failure, and do not repeat the already qualified partial WAL-write or checkpoint database-write tests.
