# PR217 snapshot repair aid

This isolated derived file is based on cached PR217 head `3cf876c014c01e33fabee83490677ed7951fe46a`, `cmd/circula/db_check.go`. It is an unapplied repair aid, not a production or PR mutation.

## Scope and behavior

Only `snapshotReadOnlyForCheck` changes. The source prefix before that function and suffix beginning with `writeDBCheckText` are byte-identical to the cached source. No imports or other function bodies change.

The helper opens the source with `openReadOnly`, defers closing that connection, and calls `vacuumInto(ctx, ro, dest)`. Read-only open failure returns a contextual `%w` error directly because no snapshot attempt has written the destination. A failed `vacuumInto` attempt scrubs the destination through existing `secureRemoveDB(dest)` and returns an error retaining the original error through `%w` with operation context. Successful read-only `VACUUM INTO` still returns nil. The read-write `openRaw` fallback and unsynchronized raw database/WAL/SHM copy fallback are removed.

The existing internal caller creates a private temporary directory and supplies an absent destination distinct from the source. Destination cleanup relies on that inherited caller precondition. This helper is not a general arbitrary-source/destination API and does not establish a general non-alias guarantee.

## Content identities (SHA-256)

- Cached complete source: `fa43f3ace76faf58cfec9b3e80856f86282a40801f8cae63a9dd74b6c848c343` (13929 bytes).
- Derived complete `db_check.go`: `f57421f35ee47fd079e6b7697c00c7973b4e1fa029ab3280581c41b298bd14cd` (13195 bytes).
- Original function block, including its trailing newline: `229eaf6341582ece4edda981ff86bb1c1ba3bbe1cf0d5d6c2aaadf4f6b409f24` (1121 bytes).
- Derived function block, including its trailing newline: `31d05ed25a36950e897cb489d3b2cc562fdfedd5685f0193206e57f31ebbf25c` (387 bytes).
- Unchanged regression source `circula-snapshot217-regressions-20261225/snapshot_regression_test.go`: `96aae69bf11caa9c2f827c996f6b7e80964049554b679f2806f7295049689720` (5688 bytes).

## Recommended owner acceptance

Use the existing unchanged regression tests `TestOPS217SnapshotMissingSourceReadOnly` and `TestOPS217SnapshotExistingSourceControl` against the derived combination. The first checks that the missing source remains absent and the helper fails; the second checks a valid synthetic value and unchanged closed source bytes. Neither alone proves live WAL sidecar immutability or all failure cleanup behavior.

Existing `cmd/circula/db_check_test.go` contains these meaningful acceptance checks:

- `TestDBCheckHealthyAndVerifyLedgerWhileLocked`: exercises the successful snapshot-backed ledger check while the writer lock is held, verifies the main database file hash is unchanged, and checks the healthy JSON and text reports.
- `TestDBCheckDetectsLedgerFailureExit3`: exercises ledger verification on a snapshot containing a deliberately corrupted cached balance and checks the ledger-failure exit/report.
- `TestDBCheckErrorAndPendingMigrationCases`: checks flag/missing-database/interrupted-restore failures and that pending-schema verification skips without migration. This test's missing-database path is a command-level preflight; it does not directly replace the missing-source helper regression.

Before production adoption, the responsible owner should also qualify read-only open failure and failed/cancelled `VACUUM INTO` cleanup, and source/WAL/SHM preservation under the intended runtime combination. These are recommendations, not new tests or completed acceptance.

## Verification and bounds

Static byte comparison confirms that every byte outside the function is preserved. The cached source and pre-existing regression source were read only and remained unchanged. No Go execution, compilation, test, formatting command, dependency installation, publication, product commit/ref change, PR mutation, policy change, activation, or broader repair was performed for this aid. No runtime pass or current-main qualification is claimed.

## Function-only diff

```diff
--- PR217/snapshotReadOnlyForCheck
+++ derived/snapshotReadOnlyForCheck
@@ -1,35 +1,13 @@
 func snapshotReadOnlyForCheck(ctx context.Context, src, dest string) error {
-	// First attempt a read-only VACUUM INTO snapshot (reads WAL consistently
-	// without writing to src).
-	if ro, err := openReadOnly(src); err == nil {
-		vErr := vacuumInto(ctx, ro, dest)
-		_ = ro.Close()
-		if vErr == nil {
-			return nil
-		}
+	ro, err := openReadOnly(src)
+	if err != nil {
+		return fmt.Errorf("open snapshot source read-only: %w", err)
+	}
+	defer func() { _ = ro.Close() }()
+
+	if err := vacuumInto(ctx, ro, dest); err != nil {
 		secureRemoveDB(dest)
-	}
-	// Fallback: online VACUUM INTO via openRaw (consistent SQLite snapshot
-	// without taking <database>.lock, matching cmdBackup).
-	if raw, err := openRaw(src); err == nil {
-		vErr := vacuumInto(ctx, raw, dest)
-		_ = raw.Close()
-		if vErr == nil {
-			return nil
-		}
-		secureRemoveDB(dest)
-	}
-	// Final fallback for read-only filesystem/permissions (e.g. chmod 0400):
-	// copy database and WAL sidecars into the private temp dir.
-	if err := copyFileSync(src, dest); err != nil {
-		return fmt.Errorf("snapshot copy failed: %w", err)
-	}
-	for _, suf := range []string{"-wal", "-shm"} {
-		if _, err := os.Stat(src + suf); err == nil {
-			if err := copyFileSync(src+suf, dest+suf); err != nil {
-				return fmt.Errorf("snapshot copy %s failed: %w", suf, err)
-			}
-		}
+		return fmt.Errorf("snapshot read-only VACUUM INTO failed: %w", err)
 	}
 	return nil
 }
```
