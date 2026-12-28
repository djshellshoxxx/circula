# Operational Swarm Coordination Handoff

Date: 2026-12-24 · Branch base: `main@fa291037c5cbb1d76d8f19ba80466a812760d45c` · Trial-merge base: `origin/main@3ad8ff2db73f197b8e7e474d9a00635d1dd10e34`
Companion files: [ownership.json](ownership.json) · [BRANCH-AUDIT.md](BRANCH-AUDIT.md) · [PR-177-RESOLUTION.md](PR-177-RESOLUTION.md)

## 1. Swarm partition, commit SHAs, and strict boundaries

Operational hardening is partitioned into three isolated worktrees branched from `main@fa291037` with disjoint file ownership:

| Swarm | Branch | Verified Commit SHA | Focus | Exclusive file ownership |
|---|---|---|---|---|
| Swarm A | `ops/swarm-a-backup-dr` | `6e7c999b7c02ff4f3f85256b68235c8f923a921f` | Tiered GFS retention, `backup-prune`, `backup-verify`, `restore -dry-run`, `recovery-check`, schedule-aligned backup stale metrics & alert rule | `cmd/circula/{config,config_test,snapshot,commands,metrics,serve,alert_rules_test}.go`, `cmd/circula/{backup_retention,backup_verify,restore_recovery}{,_test}.go`, `cmd/circula/backup_schedule_metrics_test.go`, `docs/ops/alerts/circula.rules.yml` |
| Swarm B | `ops/swarm-b-admin-cli` | `3cf876c014c01e33fabee83490677ed7951fe46a` | Read-only SQLite health primitives (`InspectDBHealth`) and 7 operator utilities (`doctor`, `db-check`, `config-tool`, `storage-report`, `account-status`, `diag-report`, `export`) | `cmd/circula/{schema,doctor,db_check,config_tool,storage_report,account_admin,diag_report,cli_export,fsstats_*}.go` (+ `*_test.go`), `internal/store/inspect_ops*.go`, `internal/service/operator_{account,export}*.go`, `internal/domain/audit_breakglass.go` |
| Swarm C | `ops/swarm-c-consolidation` | Wave 1 `0e41d435` + Wave 2 docs finalization | CLI help determinism & hygiene, Wave 1 + Wave 2 operational docs sync, branch audit, PR #177 readiness | `cmd/circula/{main,admin_recovery,cli_help_test}.go`, `docs/ops/{README,backup-restore (excl. L148–160),configuration,monitoring,runbook}.md`, `docs/DECISIONS.md` (line 905 status cell only), `docs/ops/coordination/*` |

### Occupied & excluded boundaries (never edited by Swarms A–C)

- **PR #206 (`claude/backup-status-unsigned`, draft, `bd4204df`):** Owns `cmd/circula/backup_status.go`, `cmd/circula/ops_readiness_test.go`, `docs/ops/backup-restore.md` lines 148–160 (`### Checking backup health`, adds 1 line at line 154), and `docs/TRACEABILITY.md` line 5. Swarm C kept lines 148–160 of `docs/ops/backup-restore.md` and all of `docs/TRACEABILITY.md` untouched so PR #206 merges with zero conflicts.
- **PR #207 (`nodata/wizardly-mendel-ucp0kv`, draft) and SDK swarm PRs (`#194`, `#196`, `#198`, `#201–#205`):** Rust SDK domain (`sdk/**`, `sdk/coordination/**`). Completely disjoint from operational swarms.
- **Dependabot PRs (`#188–#190`):** `go.mod`, `go.sum`, `.github/**`.
- **PR #177 (`claude/held-owner-decisions-179749604827470`, draft):** Held pending owner decisions; `backup-interval` default remains `24h`.
- **PR #163 (`docs/expanded-engineering-specifications`, draft):** Unadopted expansion specs; excluded.
- **Excluded paths:** `sdk/**`, `internal/econ/**`, `site/**`, `docs/protocols/**`, `go.mod`, `go.sum`, `.github/**`.

## 2. Wave 2 trial-merge verification result

A full trial merge of `origin/main@3ad8ff2` + Swarm A (`6e7c999b`) + Swarm B (`3cf876c0`) + Swarm C + PR #206 (`bd4204df`) completed with **zero code or documentation conflicts** (only generated `docs/TRACEABILITY.md` is regenerated after merging) and passed **all** verification gates:

- `fmt-check`
- `vet`
- `traceability-check`
- `hygiene`
- `licenses`
- `actions-check`
- Unit and integration tests
- Cross-platform builds
- CLI help determinism and `-h`/`--help` no-DB suite

## 3. What Swarm C completed (Waves 1 & 2)

### Wave 1 (`0e41d435`)
1. **CLI help determinism and hygiene:** Sorted a copy of `extraUsage` alphabetically in `cmd/circula/main.go:usage`, fixed `--login` -> `-login` on `admin create-operator`, fixed stray indentation on `admin-recovery refuse`, and added `cmd/circula/cli_help_test.go`.
2. **Wave 1 doc drift repair:** Repaired `docs/ops/README.md` table/links and removed stale SA2-11 rollback gap; documented PR #175 `backup_seq`, `circula-rollback-anchor.json`, and `-allow-rollback` in `docs/ops/backup-restore.md` (outside lines 148–160); documented PR #183 `export-max-bytes` and `export-max-duration` in `docs/ops/configuration.md`; documented `erase-member`, `erasure process-deferred`, `verify-export`, and `import-network` in `docs/ops/runbook.md`; refreshed `docs/DECISIONS.md` line 905 for PR #175 rollback detection.
3. **Coordination & audit packages:** Authored `ownership.json`, `BRANCH-AUDIT.md`, `PR-177-RESOLUTION.md`, and `HANDOFF.md`.

### Wave 2 finalization
1. **`docs/ops/configuration.md`:** Documented `backup-retain-hourly` (default `0`, `0..8760`) and `backup-retain-weekly` (default `0`, `0..520`), clearly distinguishing legacy count-based retention (`0`/`0` default) from calendar-tiered GFS retention (`pre-restore` snapshots do not displace regular slots), keeping `backup-interval: "24h"`, `backup-retain-daily: 30`, and `backup-retain-monthly: 12` unchanged.
2. **`docs/ops/backup-restore.md` (strictly outside lines 148–160):** Documented tiered GFS retention and `circula backup-prune`, `circula backup-verify` (single-file deep default vs `-all` shallow default + off-host `audit-anchor verify` caveat), `circula restore -dry-run`, `circula recovery-check [-cleanup-stale-work] [-json]`, and linked `scripts/restore-drill-full.sh` with env-var / rollback-anchor guidance for `scripts/restore-drill.sh`.
3. **`docs/ops/monitoring.md`:** Added `circula_backup_interval_seconds` and `circula_backup_stale_threshold_seconds` to the Metrics table and updated `CirculaBackupStale` with the schedule-aligned formula (`interval + min(2h, max(15m, interval))`, `0` silences when disabled; `26h` for `24h` default, `2h` for `1h`).
4. **`docs/ops/runbook.md`:** Added operator reference for all 11 Swarm A & B utilities (`backup-prune`, `backup-verify`, `restore -dry-run`, `recovery-check`, `doctor`, `db-check`, `config-tool`, `storage-report`, `account-status`, `diag-report`, `export`) with exact flags, exit codes, break-glass / dual-scope audit / inbox-notice requirements, FR-095 bounds, and the explicit local SQLite audit trust-model notice (`audit-anchor verify` RB-010 / `audit-mirror` RB-012).
5. **`docs/DECISIONS.md` (line 905 only):** Added Swarm A's tiered retention and schedule-aligned backup stale alert controls to Section 6 Backups status while keeping `backup-interval=24h` default, 2-of-3 recovery authorization, and monthly recovery drills marked pending owner decision.

## 4. Merge order

1. **Step 1 — Mutually independent & conflict-free (merge in any order):**
   - PR #206 (`claude/backup-status-unsigned`, `bd4204df`)
   - PR #216 — Swarm A (`ops/swarm-a-backup-dr`, `6e7c999b`)
   - PR #217 — Swarm B (`ops/swarm-b-admin-cli`, `3cf876c0`)
   - *(Each touches generated `docs/TRACEABILITY.md`; regenerate via `make traceability && make traceability-check` after merging if needed.)*
2. **Step 2 — Merge AFTER PR #216 and PR #217:**
   - PR #218 — Swarm C (`ops/swarm-c-consolidation`) — has zero file/hunk conflicts with PR #206, PR #214, PR #216, or PR #217, and logically depends on PR #216 and PR #217 because Wave 2 updated `configuration.md`, `backup-restore.md`, `monitoring.md`, `runbook.md`, and `DECISIONS.md` to document their settings, metrics, alerts, and CLI utilities.
3. **Step 3 — Owner-gated:**
   - PR #177 (`claude/held-owner-decisions-179749604827470`) — un-hold and rebase only after explicit owner sign-off on [PR-177-RESOLUTION.md](PR-177-RESOLUTION.md).

## 5. Cross-instance notes & minor follow-ups

- **PR #206 (`claude/backup-status-unsigned`):** Zero file or hunk conflicts verified via `git merge-tree --write-tree` against PR #218 (`docs/ops/backup-restore.md` lines 148–160, `cmd/circula/backup_status.go`, `cmd/circula/ops_readiness_test.go`, and `docs/TRACEABILITY.md` are untouched).
- **PR #207 (`nodata/wizardly-mendel-ucp0kv`):** SDK swarm PRs `#191–#193`, `#195`, `#197`, `#198`, `#199`, `#200`, `#201` have landed on `main` (`3ad8ff2`); the SDK instance can refresh its merged-PR flags if desired.
- **Concurrent PRs `#208–#215` (opened during execution):**
  - `#208–#213` (econ engine, trading workflows, member UX) and `#215` (governance UI): zero file overlap with `#216–#218` outside auto-generated `docs/TRACEABILITY.md`.
  - `#214` (`feat/gov-a-distributed-authority`): verified via `git merge-tree --write-tree` that `cmd/circula/{config,config_test,serve}.go` auto-merge with **zero code conflicts** against PR #216 (`ops/swarm-a-backup-dr`) and zero conflicts against PR #217 and PR #218 (only auto-generated `docs/TRACEABILITY.md` refreshes on merge).
- **Minor non-blocking follow-ups (outside Wave 2 scope):**
  - `scripts/restore-drill-full.sh` line 40 uses GNU-specific `date +%s.%N` (yields `0.000` on BSD/macOS where `%N` is literal `N`) and its Usage header (lines 5–8) can note required key env vars when `-s SOURCE_DB` is given.
  - Top-level `-h`/`--help` on `verify-export`, `admin-recovery`, `break-glass`, and `suspend` currently exits `2` (`exitUsage`) without opening a DB (whereas subcommand `-h` and flag-based commands exit `0`).

## 6. Pending owner decision queue

None of the items below were settled or implemented by operational swarms:

1. **PR #177 / `DEC-059` / `DEC-016`:** Approve or decline changing `backup-interval` default from `24h` to `1h` (hosted + self-hosted vs. hosted-only) and choose default tiered retention counts (`backup-retain-hourly`, `backup-retain-daily`, `backup-retain-weekly`, `backup-retain-monthly`). See [PR-177-RESOLUTION.md](PR-177-RESOLUTION.md).
2. **2026-12-16 brief remaining backup & operator-auth items:** 2-of-3 recovery authorization, 2-of-3 operator authorization, and monthly recovery drills (`docs/DECISIONS.md` Section 6).
3. **`DEC-020`:** Personal-data and closed-network retention periods (pending counsel review).
4. **`DEC-022`:** Support response targets / external SLA commitments.
5. **PR #163:** Disposition of the 19 unadopted expansion specifications.
6. **Remote branch cleanup:** Authorize pruning of the `merged-safe-to-prune` and `superseded` branches cataloged in [BRANCH-AUDIT.md](BRANCH-AUDIT.md).
