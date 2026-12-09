# Per-network export and import (GOV-022)

This guide covers moving a single Circula network cleanly from one instance into a newly provisioned empty instance using the `full` export scope (`FR-094`) and `circula import-network` (`GOV-022` Option A). For full-instance disaster recovery (preserving all networks, platform audit history, and existing credentials), see [backup-restore.md](backup-restore.md).

## Exporting a network

1. Generate a `full` export package in either `json` (`full.json` + `manifest.json`) or `csv` (`*.csv` + `manifest.json`) format as a network administrator via the API (`POST /api/v1/exports` with `{"scope":"full","format":"json"}` or `"csv"`) or `Service.Export(..., ExportFull, ...)`.
2. Verify the package integrity before transport using `circula verify-export <archive.zip>` (`cmd/circula/verify_export.go`).
3. Keep the exported ZIP archive protected in transit and storage: although exports never include passwords, sessions, API tokens, MFA secrets, or recovery codes, `full` exports contain active member display names, listings, transaction notes, disputes, and policy objections.

## Importing into a clean instance (Option A)

`circula import-network` accepts only an empty target database (zero networks, persons, members, accounts, transactions, or non-migration audit rows). Identity-merging into an already populated instance is intentionally unsupported.

1. Stop any running `circula serve` process targeting the destination database, and ensure the destination database is initialized at the current schema version:
   ```sh
   circula migrate -database /var/lib/circula/circula.db
   ```
2. Run `circula import-network` against the verified `full` export ZIP archive:
   ```sh
   circula import-network -database /var/lib/circula/circula.db -file /path/to/full-export.zip
   ```
   The command acquires `<database>.lock`, enforces archive size/count bounds (`32 MiB` compressed, `64 MiB` total uncompressed, `500,000` rows, zero traversal entries), validates `manifest.json` SHA-256 digests and row counts, verifies zero-sum conservation, per-account balances, reconciliation digests, historical credit-limit checks, and the full audit hash chain in one transaction, appends a `network.imported` audit event naming the source manifest SHA-256, and rolls back completely if any check fails.
3. Verify ledger and audit integrity offline after import:
   ```sh
   circula verify-ledger -database /var/lib/circula/circula.db
   ```

## Post-import credential reset

`ExportFull` intentionally excludes authentication credentials and secrets. After import:

- Every non-erased imported member receives a locked placeholder person record (`login = imported-<member_id>`, non-usable `!imported` hash, `must_change_password = 1`, zero MFA enrollments, zero active sessions, zero recovery codes, zero API tokens).
- Previously erased/anonymised members (`member.anonymised`) keep their anonymised `Former member ...` display names, `member_erasures` records, `!erased` placeholder locks, and zero PII.
- Before imported members can sign in on the destination instance, an operator or administrator must reset their login/credentials (for example via operator/admin password reset tooling) and members must change their temporary password and re-enrol MFA.
