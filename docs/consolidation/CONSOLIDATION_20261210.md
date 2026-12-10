# Consolidation Audit, 2026-12-10

Branch: `chore/cir-core-consolidation` (from `origin/main` at `c2032459e9a4ef5b7d3bf36f6cb2269004ce301d`).

## 1. Post-Dec-3 branch audit: `origin/docs/owner-brief-20261203b`

- **Remote ref:** `refs/remotes/origin/docs/owner-brief-20261203b` at `19179f2cd17f681d8f75b79ba1fede7a5fe08f83`
- **Merge base with `origin/main`:** `317092029dd9e2de09394a8c009ace28ec381f75` (ancestor of `origin/main`)
- **Commits ahead of `origin/main` (`git log --oneline origin/main..origin/docs/owner-brief-20261203b`):**
  - `af22022` `docs: owner decision brief (DEC-072, DEC-007, DEC-016, DEC-023) and branch triage delta`
  - `19179f2` `docs(triage): QA-042 family is superseded by renamed tests`
- **Diff against `origin/main` (`git diff origin/main...origin/docs/owner-brief-20261203b --stat`):**
  - `docs/consolidation/BRANCH_TRIAGE_DELTA_20261203b.md` | 277 insertions
  - `docs/consolidation/OWNER-DECISION-BRIEF-2026-12-03b.md` | 46 insertions
  - Total: 2 files changed, 323 insertions(+), 0 deletions(-)

### Verdict: Unique unmerged documentation content (not yet merged to `origin/main`)

Neither file is present on `origin/main`:

1. `docs/consolidation/OWNER-DECISION-BRIEF-2026-12-03b.md`: Records the second 2026-12-03 owner decision brief covering four still-open owner decisions (`DEC-072`, `DEC-007`, `DEC-016`, `DEC-023`). Unlike the first 2026-12-03 decision brief (whose seven accepted decisions are recorded in `docs/DECISIONS.md` Section 5), these four decisions remain open on `origin/main`, and this brief document has not been merged.
2. `docs/consolidation/BRANCH_TRIAGE_DELTA_20261203b.md`: Records a post-triage verification delta against `docs/consolidation/BRANCH_TRIAGE_20261203.md` auditing 180 branches against PR #151 (`3170920`) and PR #149 (`1967f18`), together with the `19179f2` follow-up mapping the `QA-042` branch family tests (`claude/quirky-babbage-y9fpmm`, etc.) to their superseding renamed tests on `745b40c` / `main`. Neither the delta table nor the QA-042 supersession mapping exists on `origin/main`.

No product code or tests differ between `origin/docs/owner-brief-20261203b` and `origin/main`. This audit leaves `origin/docs/owner-brief-20261203b` untouched on the remote for owner disposition.

## 2. Spec & documentation reconciliation (`chore/cir-core-consolidation`)

- `docs/specs/06-data-ledger-audit.md` (`DAT-012`): Aligned the stale one-reversal uniqueness requirement and status note with accepted deviation `DEC-040` and `DOM-020` (cumulative reversal cap `CHECK (reversed_total <= amount)` in `internal/store/migrations/0001_init.sql`, `internal/service/reversal.go:ReverseTransaction`, `TestPartialReversalCumulativeCap`, `internal/store/sqlite_verify.go:ReversalMismatches`). Moved `DAT-012` to `built`; updated summary count to `built 50 (one marked unreviewed), partial 1`.
- `docs/specs/02-personas-journeys.md` (`PER-014`): Replaced dead citation `E2E-04` with `Scenario QA-021` in `docs/specs/12-quality-test-plan.md` in both the acceptance criterion and the status note.
- `docs/specs/11-deployment-operations.md` (`OPS-023`): Refreshed the status note to record that pre-commit ledger and audit verification (`migrationFindings` and `refuseNewMigrationFindings` inside `BEGIN IMMEDIATE` in `internal/store/migrate.go` and `internal/store/migration_integrity.go`) is built and tested (`TestMigrationRejectsNewLedgerFindingsBeforeCommit`, `TestMigrationPreservesExistingFindingsWithoutAllowingNewOnes`, `TestMigrationBaselineReadFailurePreventsDDL`, `TestMigrationChecksNewAuditHeadsFromOriginalSchema`), alongside `preMigrationSafeguard`, rollback tests, `TestUpgradeFromEverySchemaVersion`, and `circula_migrations_total`. Moved `OPS-023` to `built`; updated summary count to `built 20, deferred 1, not built 0, partial 14`.
- `docs/TODO.md`: Updated the `OPS-023`, `DAT-012`, and `PER-014` refresh items while preserving open defects, `DOM-025`, and open owner choices unchanged.
- `docs/TRACEABILITY.md`: Regenerated via `make traceability`.
