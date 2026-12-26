# PR 216 additive backup-safety regression aid

Repository: `djshellshoxxx/circula`  
Exact reviewed head: `6e7c999b7c02ff4f3f85256b68235c8f923a921f`  
Proposed destination: `cmd/circula/backup_safety_regression_test.go`

This file is an additive test aid for independent findings IR-216-1 and IR-216-2. It contains no production change. It calls the real retention planner, destructive retention applier, and lock probe. Its deliberately failing assertions describe desired safety, rather than asserting the current defects. No repository code, tests, compiler, formatter, probes, or dependency installer was executed while preparing it. Compilation and all runtime expectations below remain unqualified until the complete exact-head checkout is tested.

| Case | Source-based expectation at exact head | Desired assertion |
| --- | --- | --- |
| `TestBackupSafetyRetentionPreservesLastIntactArchive` | RED | With legacy `Daily: 1` retention, after newest payload corruption with its original successful manifest unchanged, the older intact payload and manifest survive application. |
| `TestBackupSafetyRetentionPrunesOlderWhenBothArchivesVerify` | Positive control, expected pass | When both archives actually verify, application removes only the older archive and preserves the newest bytes and manifest. |
| `TestBackupSafetyProbeLockHeldReadOnly/unlocked_preserves_bytes` | RED | An existing unlocked regular database lock remains byte-for-byte unchanged. |
| `TestBackupSafetyProbeLockHeldReadOnly/absent_does_not_create` | Positive control, expected pass | Missing lock returns unheld and remains absent. |
| `TestBackupSafetyProbeLockHeldReadOnly/held_is_detected_and_remains_held` | Positive control, expected pass | Held lock returns held, and the probe leaves its owner holding it. |

The retention safety test accepts either preservation by the plan or conservative refusal by the applier, provided both original older files survive unchanged. It checks survival even when application returns an error. The separate intact-pair controls require successful normal pruning, so universal refusal cannot satisfy the complete aid. The tests do not prescribe a particular revised `Healthy` field or warning text.

The fixture uses the exact-head `fastSeedVerifyDB` helper to create a migrated SQLite database containing synthetic application data and `testConfigFor` to opt that test into existing synthetic plaintext policy. `backupToWithAnchorAt` creates two actual database snapshots at fixed times, 48 hours and one hour before a fixed UTC evaluation time. Each fixture's genuine SHA-256 and size are checked independently using the standard library against the returned and on-disk manifest. Each snapshot must also pass real deep verification before retention is exercised. These are actual SQLite snapshots; no arbitrary payload is presented as a valid database. Both snapshots are unsigned under the existing explicit test opt-in, and the deep verifier is called with `AllowUnsigned: true`. The aid makes no claim to cover configured signing keys, manifest authentication, encrypted archives, or rollback-anchor behavior.

Only after both backups verify does the safety case flip one payload byte in the newest archive, preserve its length, and check that its checksum now differs from the original manifest while the original manifest bytes and historical `ok` flags remain unchanged. A changed manifest is a fatal fixture-setup failure before planning. This is post-creation storage damage, not a manufactured invalid manifest. Archive application and lock fixtures operate under `t.TempDir()` when the aid is eventually run. The real deep verifier separately uses `os.MkdirTemp`; its staging directories follow the controller's `TMPDIR` and require that controller's separate cleanup/scrubbing. The lock fixture uses binary sentinel content so PID rewriting cannot accidentally equal the original bytes. The lock tests avoid reading an actively held Windows lock; contention is tested through the production lock API instead. Platform behavior has not been run or qualified. The bounded aid covers legacy retention and the direct regular-lock probe; GFS, command-level dry-run flows, races, and separate work-directory lease paths are outside this file's coverage.

## Exact source bindings

- Existing same-package test helper `fastSeedVerifyDB(t *testing.T, dir string) string`: pinned `cmd/circula/backup_verify_test.go:19`.
- Existing same-package test helper `testConfigFor(db string) *Config`: freshly fetched exact-head `cmd/circula/backup_test.go:35`, Git blob `b52716142dca87fb9ebdb079354538afe67a3354`; root cached this source as `pinned-backup_test.go.txt`. Its explicit synthetic plaintext opt-in is confined to test configuration.
- `backupToWithAnchorAt(ctx context.Context, cfg *Config, dir, reason string, db *sql.DB, anchorPath string, now time.Time) (*Manifest, string, error)`: pinned `cmd/circula/serve.go:422`.
- `verifyOneBackupAt`, `backupVerifyOpts`, `backupVerifyEntry.OK`, and `backupVerifyEntry.DeepVerified`: pinned `cmd/circula/backup_verify.go`.
- `Manifest`, `readManifest`, and the actual snapshot verification path: pinned `cmd/circula/snapshot.go`.
- `retentionPolicy`, `planBackupRetention`, and `applyRetentionPlan`: pinned `cmd/circula/backup_retention.go`.
- `probeLockHeld`: pinned `cmd/circula/backup_verify.go:522`; `acquireLock`, `ErrLocked`, and `dbLock.Release`: pinned `lock.go`, `lock_unix.go`, and `lock_windows.go`.

The aid must be placed in the complete repository's `cmd/circula` package; the cached source subset is not a buildable standalone package. Direct production calls and same-package helper references supply compile-time bindings, but no compilation is claimed. There are no new external imports or dependencies.

## Qualification commands for an authorized complete checkout

First independently confirm that the checkout is at the exact head above, then add only this test file at its proposed destination. The following commands are instructions for later qualification, not executed results:

```sh
git rev-parse HEAD
go test ./cmd/circula -run '^TestBackupSafetyRetentionPreservesLastIntactArchive$' -count=1 -v
go test ./cmd/circula -run '^TestBackupSafetyRetentionPrunesOlderWhenBothArchivesVerify$' -count=1 -v
go test ./cmd/circula -run '^TestBackupSafetyProbeLockHeldReadOnly$' -count=1 -v
```

Record the exact commit, toolchain, OS, command, exit status, and unedited output for any subsequent hosted or local run. A compile or fixture-setup failure is not reproduction of a safety defect; first establish successful setup and the intended assertion failure. Runtime qualification, any broader tests, and remediation remain separate work. This aid changes no source ownership, production defaults, merge approval, or PR 177 HOLD decision.
