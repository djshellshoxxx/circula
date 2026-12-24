# PR #177 Resolution-Readiness Package

Date: 2026-12-24 · Target PR: `#177` (`claude/held-owner-decisions-179749604827470`, head `6500007d5104ba4fc2eac5a93a4e9b5903239244`) · Base analyzed: `main@fa291037c5cbb1d76d8f19ba80466a812760d45c`

**Status: HELD pending explicit owner decisions.** Do not un-hold, force-push, or merge PR #177 until the owner answers the three questions in [Owner decisions required](#owner-decisions-required) below.

## 1. Current state of PR #177

- **Title:** `HOLD (owner decision): hourly backup default needs a retention decision`
- **State:** Draft, `mergeable: CONFLICTING`, `mergeStateStatus: DIRTY` (`6` commits ahead, `33` commits behind `main@fa291037`).
- **Effective scope (after 2026-12-21 revert `c336970c` of `6f65ca42`):** changes the `backup-interval` default from `24h` to `1h` across 8 files:
  - `cmd/circula/config.go` (`backup-interval` default `24h` -> `1h`)
  - `cmd/circula/config_test.go` (`TestBackupIntervalDefaultsToOneHour`)
  - `docs/specs/11-deployment-operations.md` (`OPS-018` requirement text: `default daily` -> `default every 60 minutes`)
  - `docs/ops/configuration.md` (`backup-interval` table row and example config)
  - `docs/ops/backup-restore.md` (scheduled backup default interval prose)
  - `docs/ops/rpo-rto.md` (RPO 1h / 24h description)
  - `docs/DECISIONS.md` (Section 6 Backups row status text)
  - `docs/TRACEABILITY.md` (regenerated matrix)

Note: commit `6f65ca42` (aggregate listing cap in `internal/econ/activity.go`) was already reverted in `c336970c` because the protocol conformance suite pins `internal/econ/activity.go` and that rule is not owner-approved.

## 2. Exact merge conflicts against `main@fa291037`

Verified directly via three-way `git merge-tree` between `main@fa291037` and `6500007d`:

1. **`docs/specs/11-deployment-operations.md` (lines 218–221, `OPS-018`):**
   - **Root cause:** PR #192 (`914a14f`, `claude/app-ops-readiness`) inserted the `- Backup health (E05, 2026-12-24): ...` bullet directly below the `- Requirement:` line under `**OPS-018**` (and also added E01/E17 notes elsewhere in the file). PR #177 edits that adjacent `- Requirement:` line (`default daily` -> `default every 60 minutes`).
   - **Clean resolution:** Keep BOTH the PR #192 E05 backup-health line and (once owner-approved) the updated `OPS-018` requirement line.

2. **`docs/TRACEABILITY.md` (header line 5 and `OPS-018` row):**
   - **Root cause:** PR #192 (`914a14f`) added `cmd/circula/backup_status.go (cmdBackupStatus)` to the `OPS-018` code citations and updated the matrix header, colliding with PR #177's regenerated `OPS-018` row (which added `cmd/circula/config_test.go:TestBackupIntervalDefaultsToOneHour`).
   - **Clean resolution:** Never hand-merge `docs/TRACEABILITY.md`; regenerate it cleanly with `make traceability && make traceability-check`.

### Secondary touchpoints after Operational Swarms A & C land

Once Wave 1 (`ops/swarm-a-backup-dr`, `ops/swarm-b-admin-cli`, `ops/swarm-c-consolidation`, and PR #206) lands on `main`, two additional lines will need a straightforward reconciliation when applying PR #177:

- **`docs/DECISIONS.md` line 905 (Section 6 Backups row):** Swarm C updated the status text to accurately reflect that signed rollback detection (`cmd/circula/backup_rollback.go`) was built in PR #175. Preserve both the PR #168 plaintext evidence and the PR #175 rollback-detection evidence when marking the 60-minute schedule built.
- **`cmd/circula/config.go` and `cmd/circula/config_test.go`:** Swarm A adds tiered retention settings (`backup-retain-hourly`, `backup-retain-weekly`) adjacent to `backup-interval` / `backup-retain-daily`. Apply the owner-approved defaults on top of Swarm A's setting definitions.

## 3. How Swarm A removes PR #177's two technical blockers

PR #177's body flagged two real operational regressions that would occur if `backup-interval` were switched from `24h` to `1h` without preparatory work. Swarm A (`ops/swarm-a-backup-dr`) resolves **both** technical blockers while preserving all currently approved defaults (`backup-interval=24h`, `backup-retain-daily=30`, `backup-retain-monthly=12`):

1. **Retention collapse blocker (30 days -> 30 hours):**
   - *Before Swarm A:* `backup-retain-daily=30` kept the newest 30 backup files regardless of cadence, so hourly backups pruned everything older than 30 hours (except monthly anchor copies), or forced raising the count to 720 (24× disk usage).
   - *Swarm A resolution:* Adds tiered retention (`backup-retain-hourly`, `backup-retain-weekly`, and calendar-day semantics for `backup-retain-daily` in tiered mode) with backward-compatible defaults (`backup-retain-hourly=0`, `backup-retain-weekly=0`). Operators — and a future hourly default — can retain e.g. 48 hourly + 30 daily + optional weekly + 12 monthly backups without multiplying disk usage by 24×.

2. **Stale-backup alert blind spot (26 missed hourly backups):**
   - *Before Swarm A:* `CirculaBackupStale` in `docs/ops/alerts/circula.rules.yml` hardcoded `26 * 3600` (26 hours), which fits a 24-hour schedule (`interval + 2h`) but allows 26 missed backups before alerting under a 1-hour schedule.
   - *Swarm A resolution:* Exports a schedule-aligned `circula_backup_stale_threshold_seconds` gauge and updates `CirculaBackupStale` to compare against that threshold dynamically, so changing `backup-interval` automatically keeps stale-backup alerting aligned with the configured cadence.

## 4. Owner decisions required

Even with both technical blockers resolved by Swarm A, **three explicit owner decisions** are required before un-holding and merging PR #177:

1. **Hosted vs. self-hosted default scope (`DEC-059`, `DEC-016`, `docs/ops/rpo-rto.md`):**
   - Confirm whether `backup-interval` default changes from `24h` to `1h` for **both** self-hosted and hosted deployments (matching the single-default convention in `DEC-059` and the 2026-12-16 brief), OR whether self-hosted retains `24h` while hosted deployments override to `1h` in hosted configuration.
2. **Default tiered retention counts when hourly backups become the default:**
   - Confirm the approved default values for `backup-retain-hourly`, `backup-retain-daily`, `backup-retain-weekly`, and `backup-retain-monthly` under an hourly default (for example: `backup-retain-hourly=48`, `backup-retain-daily=30`, `backup-retain-weekly=0` or `8`, `backup-retain-monthly=12`).
3. **Decoupling of remaining 2026-12-16 backup parameters:**
   - Confirm that **2-of-3 recovery authorization** and **monthly recovery drills** (`docs/DECISIONS.md` Section 6 Backups row) ship in separate PRs and do not block PR #177 once questions 1 and 2 are answered.

## 5. Step-by-step resolution procedure (after owner approval)

1. **Ensure Wave 1 is on `main`:** Confirm PR #206, Swarm A (`ops/swarm-a-backup-dr`), Swarm B (`ops/swarm-b-admin-cli`), and Swarm C (`ops/swarm-c-consolidation`) are merged into `main`.
2. **Start from clean `main` (preferred over merging stale history):** Check out a clean commit on `claude/held-owner-decisions-179749604827470` rebased/reset onto updated `main` (dropping the reverted `6f65ca42` + `c336970c` commits from the diff).
3. **Apply approved defaults in code & tests:**
   - Update `backup-interval` default to `1h` and set the owner-approved tiered retention defaults (`backup-retain-hourly`, `backup-retain-daily`, `backup-retain-weekly`, `backup-retain-monthly`) in `cmd/circula/config.go`.
   - Update `cmd/circula/config_test.go` (`TestDefaultsAndDerivedBackupDir` and add `TestBackupIntervalDefaultsToOneHour` + tiered default assertions).
4. **Update operational & specification documents:**
   - `docs/specs/11-deployment-operations.md`: update `OPS-018` requirement text (preserving the PR #192 E05 `circula backup-status` bullet verbatim) and recommended retention defaults.
   - `docs/ops/configuration.md`, `docs/ops/backup-restore.md`, `docs/ops/rpo-rto.md`, `docs/ops/monitoring.md`: update defaults and examples to match the approved cadence and retention tiers.
   - `docs/DECISIONS.md`: update `DEC-059` / `DEC-016` notes as directed by the owner, and update Section 6 Backups row (line 905) to mark the 60-minute schedule built while keeping PR #168 plaintext and PR #175 rollback detection evidence intact and leaving 2-of-3 recovery authorization and monthly recovery drills accurately marked open unless separately completed.
5. **Regenerate traceability:**
   ```sh
   make traceability && make traceability-check
   ```
6. **Run verification gates:**
   ```sh
   gofmt -l .
   go vet ./...
   go test -count=1 ./cmd/circula ./scripts/traceability ./internal/testutil
   scripts/check-hygiene.sh
   python3 -m unittest discover -s scripts -p 'test_licence_docs.py'
   ```
7. **Un-hold and merge:** Update PR #177 title/body to record the owner's answers to questions 1–3, mark ready for review, wait for hosted CI, and merge.
