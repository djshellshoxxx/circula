# Operational Swarm Coordination Handoff

Date: 2026-12-24 · Base: `main@fa291037c5cbb1d76d8f19ba80466a812760d45c`
Companion files: [ownership.json](ownership.json) · [BRANCH-AUDIT.md](BRANCH-AUDIT.md) · [PR-177-RESOLUTION.md](PR-177-RESOLUTION.md)

## 1. Swarm partition and strict boundaries

Operational hardening is partitioned into three isolated worktrees branched from `main@fa291037` with disjoint file ownership:

| Swarm | Branch | Focus | Exclusive file ownership |
|---|---|---|---|
| Swarm A | `ops/swarm-a-backup-dr` | Tiered backup retention & schedule-aligned stale-backup alerting | `cmd/circula/config.go`, `config_test.go`, `snapshot.go`, `commands.go`, `metrics.go`, `serve.go`, `docs/ops/alerts/circula.rules.yml`, `cmd/circula/alert_rules_test.go` |
| Swarm B | `ops/swarm-b-admin-cli` | Schema & admin CLI core | `cmd/circula/schema.go`, `internal/store/*`, `internal/service/*`, `internal/domain/*` |
| Swarm C | `ops/swarm-c-consolidation` | CLI help determinism, operational docs drift repair, branch audit, PR #177 readiness | `cmd/circula/main.go`, `admin_recovery.go`, `cli_help_test.go`, `docs/ops/README.md`, `docs/ops/backup-restore.md` (excluding lines 148–160), `docs/ops/configuration.md`, `docs/ops/runbook.md`, `docs/DECISIONS.md` (line 905 status cell only), `docs/ops/coordination/*` |

### Occupied & excluded boundaries (never edited by Swarms A–C)

- **PR #206 (`claude/backup-status-unsigned`, draft):** Owns `cmd/circula/backup_status.go`, `cmd/circula/ops_readiness_test.go`, `docs/ops/backup-restore.md` lines 148–160 (`### Checking backup health`, adds 1 line at line 154), and `docs/TRACEABILITY.md` line 5. Swarm C kept lines 148–160 of `docs/ops/backup-restore.md` and all of `docs/TRACEABILITY.md` untouched so PR #206 merges with zero conflicts.
- **PR #207 (`nodata/wizardly-mendel-ucp0kv`, draft) and SDK swarm PRs (`#194`, `#196`, `#198`, `#201–#205`):** Rust SDK domain (`sdk/**`, `sdk/coordination/**`). Completely disjoint from operational swarms.
- **Dependabot PRs (`#188–#190`):** `go.mod`, `go.sum`, `.github/**`.
- **PR #177 (`claude/held-owner-decisions-179749604827470`, draft):** Held pending owner decisions; never overridden.
- **PR #163 (`docs/expanded-engineering-specifications`, draft):** Unadopted expansion specs; excluded.
- **Excluded paths:** `sdk/**`, `internal/econ/**`, `site/**`, `docs/protocols/**`, `go.mod`, `go.sum`, `.github/**`.

## 2. What Swarm C completed in Wave 1

1. **CLI help determinism and hygiene:**
   - Sorted a copy of `extraUsage` alphabetically in `cmd/circula/main.go:usage` so `circula help` output is deterministic across files/platforms and never mutates `extraUsage`.
   - Fixed `admin create-operator` usage line in `cmd/circula/main.go` (`--login` -> `-login`).
   - Fixed stray leading indentation and double space on `admin-recovery refuse` usage line in `cmd/circula/admin_recovery.go`.
   - Added `cmd/circula/cli_help_test.go` covering help determinism, command completeness (every built-in and `extraCommands` key), flag/alignment hygiene, and `-h`/`--help` no-database safety across all top-level commands and subcommands.
2. **Operational documentation & runbook drift repair:**
   - `docs/ops/README.md`: repaired broken Markdown table before `onion-i2p.md`; linked `runbook.md`, `incident-response.md`, `sessions.md`, and `coordination/HANDOFF.md`; removed stale SA2-11 backup-rollback known gap.
   - `docs/ops/backup-restore.md`: documented `backup_seq` in manifest contents and replaced the stale Rollback paragraph (lines 213–220) with PR #175's implemented `backup_seq`, `circula-rollback-anchor.json`, equivocation/tampering/symlink fail-closed checks, and audited `-allow-rollback` override — leaving lines 148–160 untouched for PR #206.
   - `docs/ops/configuration.md`: documented existing settings `export-max-bytes` (`33554432`, 64 KiB–64 MiB) and `export-max-duration` (`30s`, 1s–10m) from PR #183 in both the Settings table and Export spool section; aligned `CIRCULA_BACKUP_ENCRYPTION_KEY` secret note with SEC-028; kept `backup-interval` default `24h` unchanged.
   - `docs/ops/runbook.md`: documented existing commands `erase-member`, `erasure process-deferred`, `verify-export`, and `import-network` (verified against source code and exit codes) while preserving all `TestIncidentProcedureDocumented` assertions.
   - `docs/DECISIONS.md`: refreshed only the Status cell in Section 6 Backups row (line 905) to record PR #175's signed rollback detection evidence while keeping hourly default, 2-of-3 recovery authorization, and monthly recovery drills marked pending owner decision.
3. **Coordination & audit packages:**
   - Created `ownership.json`, `BRANCH-AUDIT.md`, `PR-177-RESOLUTION.md`, and this `HANDOFF.md`.

## 3. Cross-instance notes

- **To PR #206 (`claude/backup-status-unsigned`) owner:** Zero file or hunk conflicts with Swarms A, B, or C. Your 1-line addition in `docs/ops/backup-restore.md` (line 154) and your `cmd/circula/backup_status.go` / `cmd/circula/ops_readiness_test.go` edits are completely untouched.
- **To PR #207 (`nodata/wizardly-mendel-ucp0kv`) SDK swarm owner:** Since `sdk/coordination/ownership.json` was generated against `45a55ab6`, PRs `#191`, `#192`, `#193`, `#195`, `#197`, `#199`, and `#200` have merged onto `main` (`fa291037`). You may want to refresh the `merged` flags and retarget `#204` against `main` if not already done.

## 4. Merge order and Wave 2 refresh checklist

### Wave 1 (mutually independent, conflict-free)
PR #206, `ops/swarm-a-backup-dr`, `ops/swarm-b-admin-cli`, and `ops/swarm-c-consolidation` can merge in any order with zero file/hunk conflicts.

### Wave 2 (after PR #206, Swarm A, and Swarm B land on `main`)
1. **Document Swarm A additions:** Add `backup-retain-hourly`, `backup-retain-weekly`, tiered calendar-day retention semantics, `circula_backup_stale_threshold_seconds`, and the dynamic `CirculaBackupStale` expression to `docs/ops/configuration.md`, `docs/ops/backup-restore.md`, `docs/ops/monitoring.md`, and `docs/ops/runbook.md`.
2. **Document Swarm B additions:** Update `docs/ops/runbook.md` / `docs/ops/upgrade.md` for any new schema checks, flags, or operator flows introduced by Swarm B.
3. **Regenerate traceability once on merged `main`:** Run `make traceability && make traceability-check` in a single post-merge commit so `docs/TRACEABILITY.md` updates its HEAD SHA and citations cleanly once.
4. **Restore-drill script & doc follow-ups (observed during read-only inspection):**
   - `scripts/restore-drill.sh`: relies on `CIRCULA_CONFIG`, `CIRCULA_BACKUP_KEY*`, and `CIRCULA_BACKUP_ENCRYPTION_KEY*` from the caller's environment (accepts no `-allow-unsigned` or `-allow-rollback` CLI flags), so drills against a directory holding `circula-rollback-anchor.json` must pass the newest backup. Consider documenting these env-var requirements in `docs/ops/backup-restore.md` and the script header.
   - `scripts/restore-drill-full.sh`: not yet linked from `docs/ops/backup-restore.md` (only from `docs/ops/rpo-rto.md` and `Makefile`); when run with `-s SOURCE_DB`, its Usage header (lines 5–8) omits that `CIRCULA_BACKUP_KEY*` and `CIRCULA_BACKUP_ENCRYPTION_KEY*` must be set in the environment; line 40 uses `date +%s.%N`, which is GNU-specific (on BSD/macOS `%N` is literal `N` and `awk` yields `0.000`).
5. **Optional CLI `-h` exit-code polish (non-blocking):** Currently `verify-export -h`, `admin-recovery -h`, `break-glass -h`, and `suspend -h` exit with `exitUsage` (`2`) without opening any DB (whereas `<subcmd> -h` and flag-based commands exit `exitOK` (`0`)). Aligning top-level `-h`/`--help` on subcommand routers to print usage and exit `0` can be done in a small follow-up if desired.

## 5. Pending owner decision queue

None of the items below were settled or implemented by operational swarms:

1. **PR #177 / `DEC-059` / `DEC-016`:** Approve or decline changing `backup-interval` default from `24h` to `1h` (hosted + self-hosted vs. hosted-only) and choose default tiered retention counts (`backup-retain-hourly`, `backup-retain-daily`, `backup-retain-weekly`, `backup-retain-monthly`). See [PR-177-RESOLUTION.md](PR-177-RESOLUTION.md).
2. **2026-12-16 brief remaining backup & operator-auth items:** 2-of-3 recovery authorization, 2-of-3 operator authorization, and monthly recovery drills (`docs/DECISIONS.md` Section 6).
3. **`DEC-020`:** Personal-data and closed-network retention periods (pending counsel review).
4. **`DEC-022`:** Support response targets / external SLA commitments.
5. **PR #163:** Disposition of the 19 unadopted expansion specifications.
6. **Remote branch cleanup:** Authorize pruning of the `merged-safe-to-prune` and `superseded` branches cataloged in [BRANCH-AUDIT.md](BRANCH-AUDIT.md).
