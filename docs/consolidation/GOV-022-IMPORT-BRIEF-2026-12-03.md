# GOV-022 per-network import: design & implementation brief

Status: **Option A implemented and qualified** (`Service.ImportNetwork`, `circula import-network`, `FuzzImportNetwork`). Option B (multi-network identity-merging import into a populated instance) remains deliberately unbuilt and out of scope unless explicitly approved later.

GOV-022 in [10](../specs/10-governance-operations.md) covers exporting and importing a single network without platform lock-in. Instance-wide disaster recovery uses encrypted backup and restore ([backup-restore.md](../ops/backup-restore.md)); per-network clean migration uses `ExportFull` plus Option A `import-network` ([import-export.md](../ops/import-export.md)).

## Implemented architecture (Option A: clean empty target only)

- **Service & Repository contract:**
  - `internal/repository/import_iface.go` (`ImportRepo`, `ImportBundle`) and `internal/store/import.go` (`IsDatabaseEmpty`, `ImportNetwork`).
  - `internal/service/import.go` (`ActNetworkImported`, `ImportResult`, `Service.ImportNetwork`).
  - `cmd/circula/import.go` (`circula import-network -file <archive.zip> [-database ...]`).
- **Authorization & Target Precondition:**
  - `ImportNetwork` requires `actor.System` (refuses all non-system actors with `domain.Forbidden`).
  - Refuses any non-empty target database with `domain.InvalidState` if any row exists in `networks`, `persons`, `members`, `accounts`, `transactions`, or non-migration `audit_events` rows (leaving existing data untouched).
- **Untrusted Archive & Manifest Verification:**
  - Accepts both `FormatJSON` (`full.json`) and `FormatCSV` (`*.csv`) `ExportFull` (`schema_version == 1`) ZIP archives.
  - Enforces strict resource bounds before touching the database: max compressed archive size (`32 MiB`), max total uncompressed bytes (`64 MiB`), max single file size (`64 MiB`), max manifest size (`1 MiB`), max archive entry count (`32`), and max row count (`500,000`).
  - Rejects path traversal / zip-slip (`..`, `/`, `\`, leading `.`, control characters, symlinks, directories), duplicate entry names, missing or extra unexpected archive entries, unsupported schema versions/scopes/formats, and manifest SHA-256 / byte-size / row-count mismatches.
  - Parses JSON strictly (disallowing unknown fields and floating-point values in `int64` columns), decodes CSV strictly (exact base-10 integers, exact un-neutralisation of spreadsheet formula-neutralised text cells), and rejects any cross-network `network_id` or foreign entity references.
- **Single All-or-Nothing Transaction & In-Tx Verification:**
  - Inserts `networks`, `network_policies`, locked placeholder `persons` (`!imported` or `!erased`, `must_change_password = 1`, zero sessions/MFA/tokens/recovery codes), `members`, `member_erasures` (preserving anonymised members with zero PII), `role_assignments`, `accounts`, `listings`, topologically ordered `transactions` (+ balanced `entries` + reconstructed `posting_credit_checks` witnesses + `dispute_deadline_at`/`dispute_policy_version`), `transaction_status_events`, `disputes` (bound to historical `policy_version`), `activity_signals`, `policy_objections`, and `audit_events` (reconstructing `audit_subjects` verified against `AuditHash`, preserving `seq`, `prev_hash`, `hash`, and `audit_heads`).
  - Recomputes and verifies zero-sum conservation (`SUM(entries.amount) == 0`), per-account balance equality (`accounts.balance == SUM(entries)`), `manifest.reconciliation` (`Entries`, `EntrySum`, `BalanceTotal`, `Accounts.NonZero`, `Accounts.SHA256`), `integrity.CheckLedger`, and `integrity.CheckAudit` inside the transaction prior to commit; any finding aborts and rolls back completely.
  - Appends one audited `network.imported` (`ActNetworkImported`) event naming `network_id`, source `manifest_sha256`, `ledger_seq`, and `format` (zero PII), then re-verifies `integrity.CheckAudit` before commit.
- **Credential Lockout After Import:**
  - Because `ExportFull` deliberately omits passwords, sessions, API tokens, MFA secrets, and recovery codes, imported members cannot authenticate after import until an administrator or operator resets or re-invites them (`reset-password` / `AdminResetPassword` / `OperatorResetPassword`), after which members set a new password and re-enrol MFA.

## Qualification suite

- `internal/service/import_test.go`: full JSON & CSV round-trip verification (`VerifyLedger`, re-export reconciliation parity, formula-trigger string round-trip), financial boundaries (`decimals` 0 and 4, large `int64` minor units), authorization (`actor.System` only), non-empty & duplicate target refusals, tamper/malformed/zip-slip/zip-bomb/cross-network/audit/balance rejections, mid-transaction fault rollback, locked credentials, and SEC-018 erasure preservation.
- `internal/service/import_fuzz_test.go`: `FuzzImportNetwork` seeded with valid JSON/CSV export ZIPs and corrupted inputs, asserting bounded execution, zero panics, atomic empty-DB rollback on error, and passing `VerifyLedger` on accept.
- `cmd/circula/import_test.go`: CLI tests covering `circula import-network` happy path (JSON & CSV), `verify-ledger`, non-empty DB refusal, stray arguments, missing flags/files, and single-writer lock contention.
