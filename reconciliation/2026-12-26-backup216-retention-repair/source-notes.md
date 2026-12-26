# PR216 current-retained-backup safety gate

This isolated source repair is pinned to PR216 head `6e7c999b7c02ff4f3f85256b68235c8f923a921f`. Only `backup_retention.go` and `serve.go` are production replacement payloads from this writer. The prior COMPLETE5 payloads, cached `source/` files, original regression assertions, source-owner branch and every older native profile remain unchanged.

## API and wiring

- Existing `applyRetentionPlan(dir, plan, allowPruneLastHealthy)` remains a legacy wrapper using a background context and no inferred key context.
- New `applyRetentionPlanWithConfig(ctx, dir, plan, allowPruneLastHealthy, cfg)` carries caller configuration and cancellation into verification.
- Existing `pruneBackupsWithPolicyAt(dir, policy, now)` remains a legacy wrapper.
- New `pruneBackupsWithPolicyAtConfig(ctx, cfg, policy, now)` requires nonnil configuration and is used by the scheduled job. A nil configuration returns an explicit error, not a panic or an implicit legacy policy.
- The operator `backup-prune -apply` route passes its resolved context/configuration to `applyRetentionPlanWithConfig`. Both production routes use `allowPruneLastHealthy=false`.

The original explicit internal `allowPruneLastHealthy=true` override remains available and bypasses both last-healthy checks. It has no new CLI flag, is not selected by either production route, and is outside the normal safety guarantee. An empty destructive set remains a no-op without requiring a keeper or keys.

## Safety boundary

For normal false-override application, every destructive path is preflighted before deletion, including the plaintext WAL/SHM files actually overwritten by `secureRemoveDB`. Paths are canonical direct children with coherent `File`/`Path` values; symlinks and nonregular destructive artifacts are refused. The historical count guard is retained, but its `HealthyTotal` and `HealthyKept` counters never establish current recoverability.

At least one retained, currently recoverable, non-pre-restore, past backup must pass a separate gate before the destructive loop. Eligibility uses the original plan past/non-pre-restore constraints, a fresh `listBackups` recognized-filename/time map, and the current manifest's file, reason and nonzero/nonfuture creation time. A forged/stale plan cannot substitute an unrecognized or future-named in-directory file as the keeper. Tier selection, planner output/counts/GFS, policy defaults and the PR177 HOLD are unchanged; planner health flags remain manifest-recorded metadata rather than a claim of freshly executed deep verification.

The gate captures regular payload/manifest identity and digest/size plus optional per-backup audit-anchor and global rollback-anchor identity, digest/size or absence. It uses the existing `verifyOneBackupAt` with deep verification, checksum/size, schema, encryption policy, manifest authentication, rollback admission and current ledger/platform-audit checks. The backup's age is excluded from this preservation decision because an old intact archive remains safer than deleting the last recoverable archive. No rollback or legacy-plaintext override is enabled. Missing/bad HMAC under a configured key is never waived, and an existing signature without its signing key is refused even in synthetic mode.

Unsigned acceptance is limited to the existing explicitly configured synthetic plaintext mode: `BackupAllowPlaintextSynthetic=true`, encryption not required, no encryption key and no signing key. Signed/encrypted production archives require their existing key context. The nil-configuration legacy wrapper cannot infer such keys or policy: it conservatively refuses any regular participating archive set with signed, encrypted or unreadable manifest context, including prune participants, and otherwise verifies only unsigned plaintext deeply. This deliberately may refuse legacy pruning rather than guessing missing security context. Configured production mode skips invalid kept candidates and can use a valid retained alternative.

After potentially long deep verification, a shallow verification reuses the exact configuration/options except `Deep=false`, freshly rechecking authentication and rollback policy. The captured artifacts are then rechecked for identity, hash/size, optional-anchor appearance/disappearance and cancellation immediately before deletion. Every destructive artifact is checked for path collisions or observable inode aliases with the keeper payload/manifest/anchor and global rollback anchor. This protects against overwriting a retained artifact through a different hardlinked plaintext/WAL/SHM path.

These checks are point-in-time observations under the existing private backup-directory assumption. They do not make filesystem deletion transactional or reserve an arbitrarily mutable hierarchy against a hostile concurrent writer. There is no blanket atomic race, hostile-parent, timestamp or cross-platform runtime guarantee. Existing deletion/removal-error reporting behavior remains unchanged and is not newly reproduced or repaired here.

## Fixture and verification requirements

The original safety regressions remain verbatim. The corrupt-newest case may conservatively refuse before removing the intact older payload; the intact-pair positive control must still prune the older archive. Existing planner unit fixtures may remain structural metadata fixtures because selection behavior is unchanged. The CLI apply fixture must use actual recoverable SQLite bytes/current matching manifest metadata and a structurally valid rollback anchor; its previous arbitrary payload and `{"version":1}` anchor cannot satisfy a real current-recoverability gate. All existing behavioral assertions must be preserved. The scheduled job now passes its actual key/encryption policy, and its newly produced genuine backup may be the valid keeper even if older structural fixtures are invalid.

This writer inspected source and used Python standard-library byte/diff/hash checks only. No Go, compiler, formatter, controller, test, installation, packaged application/server, deployment or publication ran. Native normal/race regression, configured HMAC/encryption/rollback/deep/cancellation/alias tests, platform checks, full intended combination, shared TRACE, formal/protection gates and source-owner adoption remain pending. No source or integration authority is transferred.

## Frozen payload identities

- `backup_retention.go`: SHA-256 `092db4a646268564105ae0460cf787faa08b74819bf634ca0d7961c46fad893d`
- `serve.go`: SHA-256 `94bc9beb66ab3d27145992fcf5570cc7af7d3f5955c7a18ac8bebddf6800c4ba`
