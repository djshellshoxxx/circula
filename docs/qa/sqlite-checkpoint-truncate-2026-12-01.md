# Final WAL truncate failure qualification

## Source and scope

This bounded L9 / LED-4 / LED-6 / DAT-025 continuation starts at main 28caef7b0db59a3133df044cb4b3ce21cc296bc9. PR #147 was independently reviewed, qualified by all seven source jobs and merged normally; its resulting-main run 46657537073 passed all nine jobs on attempt 1.

The new test uses the production store and service on Linux/amd64 with Go 1.26.11, SQLite 1.63.0 and libc 1.80.1. A dedicated child installs a named static callback in SQLite's Unix VFS syscall table. An unarmed real checkpoint proves forwarding and callback lifetime before the target trade commits. The armed callback returns one EIO only for a zero-length truncate of the fixture WAL's device/inode. SQLite itself returns extended SQLITE_IOERR_TRUNCATE (1546). The exact original callback is restored and read back before state checks.

This is deterministic injected writable-VFS failure before the underlying syscall, not observed device malfunction or power-loss evidence. Production transaction behavior, migrations, dependency versions and synchronous defaults are unchanged.

## Invariants and sensitivity

The test verifies both completed trades, balanced entries, balance caches, status/sequence, audit chain/head, notices, the committed idempotency record and exactly one posting/sink publication. Complete nonvolatile SQL state is preserved live, after abrupt child exit and reopen, and after original-key replay. The shared snapshot intentionally excludes sessions, API tokens and person activity. WAL bytes are hashed before reopening; database and SHM bytes may legitimately change during backfill.

A healthy checkpoint must return (0,0,0) and leave an empty WAL. A second reopen must preserve the committed snapshot and pass ledger/network-audit verification and integrity_check. Reopen may legitimately clean up earlier; the test imposes no nonempty-WAL precondition after reopening.

The unarmed and wrong-inode controls both failed for the intended reason: the real checkpoint succeeded without the required injected failure. These are harness sensitivity witnesses, not product defects. Original, mutant and final sources and logs are archived in [the receipt](evidence/sqlite-truncate-2026-12-01/receipt.json).

## Verified local checkpoint

- Final affected selection: four top-level storage tests repeated three times, 12 top-level plus nine subtest pass events, no failures or skips; package time 71.155 seconds.
- Final truncate test with GC-trace stderr noise passed in 3.091 seconds.
- Focused final race run passed in 14.586 seconds with no race/checkptr findings. The first build exhausted the small VM memory before tests; a successful retry used a 768MiB Go memory limit, GOGC30 and the same race instrumentation. Both outcomes are archived.
- Independent exact-source security and bug review found no actionable findings.
- Qualification generation exposed a CRLF parser bug in frozen legacy TSV rows. One-line newline normalization and LF/CRLF resolver regression preserve strict missing-target checks. Full tooling tests, vet and formatting passed; inventory generation/freshness passed with 531 IDs, 13 built requirements without test citations, zero unknown/duplicate IDs and 895/906 legacy citations resolving.

Local normal, repeated, diagnostic and focused race qualification passed on the final source. Final published-head CI remains pending at this source checkpoint. Later outcomes and integration identities belong in the [live coordinator](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json); earlier or focused passes do not qualify a later source tree.

L9 remains PARTIAL: read/fsync, other write/truncate/device errors, checkpoint sync, uncertain-commit and power-loss qualification remain open. Existing held policy, future-module, manual/external, locale, licence and release gates remain in force.
