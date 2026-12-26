# Retention current-keeper tests and fixture upgrades

This is SOURCE-ONLY preparation on exact PR216 head `6e7c999b7c02ff4f3f85256b68235c8f923a921f`. The four test payloads map under `cmd/circula/`; three replace their baseline names and `zz_retention_current_keeper_test.go` is additive. No baseline source/cache, original safety regression, prior lock-repair payload, old qualification profile or product branch was changed by this worker.

## Existing tests preserved

All existing behavioral assertion blocks, test names, policy/count scenarios, future-byte preservation checks, symlink refusal, dry-run default, interrupted-restore gate, scheduled-job tiered-policy checks, rollback-anchor checks, and the exact `TestLockRefusesSecondHolder` body remain. Static inspection confirms all original assertion message literals remain (36 retention, 38 backup, 131 rollback occurrences); this is an aid to review, not a proof that tests pass or a substitute for diff review.

Fixture-only changes:

- `backup_retention_test.go`: planner-only structural fixtures remain unchanged. The CLI application test replaces three arbitrary payloads/claimed hashes and malformed `{"version":1}` anchor with real migrated SQLite snapshots and a valid unsigned rollback anchor. Construction runs oldest first, preserving timestamps/names and all original preview/application assertions. New helpers create a single verified SQLite template and checked unsigned copies for larger count fixtures.
- `backup_test.go`: `TestPruneKeepsDailyAndNewestPerMonth` supplies real plaintext/manifest copies for all 43 historical archive names from one seeded database/template. `TestBackupNamesPreserveSubsecondTimeAndLegacyRetention` supplies a real signed/encrypted newest keeper and passes its actual keys through `pruneBackupsWithPolicyAtConfig`; all naming/discovery/deletion assertions remain. `TestPruneKeepsFutureDatedBackupsOutOfCounts` keeps the original opaque future payload/manifest/anchor bytes and assertions unchanged, upgrades every past archive using one genuine template per subcase, and carries explicit synthetic-plaintext configuration to the config-aware API. Those future artifacts remain untrusted, excluded as recoverable keepers and protected from pruning. The legacy mixed encrypted/signed no-context refusal has separate coverage.
- `backup_rollback_test.go`: the final pruning call in `TestRollbackAnchorMonotonicSequenceAcrossSnapshots` now carries the already-used encryption/signing keys and same count policy/time to the config-aware API. All monotonicity, equivocation, restore refusal/override and anchor-preservation assertions remain unchanged.

## Added behavioral controls

The new test file uses actual migrated SQLite snapshots through existing production backup constructors. Its newest fixture must independently pass current checksum, authentication where configured, and deep verification before mutation/refusal setup. Refused application checks every original archive-directory file's bytes and presence and requires zero removed names.

Four top-level tests, with twelve designed subcases:

1. `TestRetentionCurrentKeeperRevalidatesAfterPlanning`: post-plan same-size payload corruption; a matching checksum/size but invalid SQLite payload; cancellation before application (requiring `context.Canceled`); a valid copied keeper redirected outside the backup directory; and a valid global rollback anchor tampered after planning. The unsigned anchor helper advances the anchor, persists the resulting manifest sequence, checks the anchor, and independently requires deep keeper verification before the tamper setup.
2. `TestRetentionCurrentKeeperRequiresConfiguredTrust`: wrong HMAC key even with synthetic opt-in; missing decryption key; and the legacy helper refusing to infer a signed/encrypted trust context.
3. `TestRetentionCurrentKeeperSignedEncryptedPositiveControl`: a genuine signed/encrypted current keeper permits the expected ordinary pruning of exactly the older archive. The kept payload/manifest and rollback artifacts remain byte-identical. Unconditional refusal cannot satisfy this test.
4. `TestRetentionCurrentKeeperRefusesDestructiveHardlinkAliases`: a pruned plaintext payload aliases the keeper payload, a pruned payload aliases the keeper manifest, a pruned WAL sidefile aliases the keeper payload; or a pruned WAL sidefile aliases a valid global rollback anchor. The latter starts with a mutually consistent unsigned anchor/manifest sequence and independent deep verification before planning; after linking, the anchor must still load validly before application. The keeper checksum/size still passes before application. Hardlink setup failures are fatal, not skips; the selected environment must genuinely support the control.

These controls call `applyRetentionPlanWithConfig(ctx, dir, plan, false, cfg)` and preserve the existing explicit internal `allowPruneLastHealthy=true` override outside this scope. The original `backup_safety_regression_test.go` is byte-identical and retains its original positive/negative assertions, including the legacy unsigned-plaintext pair.

## Bounds

No Go command, compiler, formatter, controller, test execution, dependency installation, database operation, product command, server, publication or deployment ran in this worker. Only Python standard-library file/diff/hash inspections were performed. Actual native results remain unknown until root qualification. No prior expected-RED or lock-only GREEN evidence is transferred to these changed sources.

Future execution creates only private synthetic fixtures. It includes real SQLite/service registration/network creation and in-process operator command dispatch in the preserved CLI tests; it is not a zero-database/account/application-code claim. It does not start a packaged binary, deployed server, browser, E2E/global setup or held feature. Default backup security and PR177/SEC026/GOV021/other policy holds remain unchanged. The tests do not prove an atomic reservation against arbitrary hostile concurrent filesystem changes or full-platform acceptance.

## Payload SHA-256

- `backup_retention_test.go`: `57c9ee33f34730fb194367d0d80b85a4b6df5390ab52fa526f66c827dc806773`
- `backup_test.go`: `b5a7024d2d511cdefa5ea7fac977655695b8748c9357a34ab6464c4e7f0e1ffd`
- `backup_rollback_test.go`: `b6261f56c059dbb35114417817cba4380c9f758454e6e1ef37e59da603174afd`
- `zz_retention_current_keeper_test.go`: `bc67951c16438ae94ef25f644bee5d3c77bfb7084b6d1227055e01632deb1ac3`
