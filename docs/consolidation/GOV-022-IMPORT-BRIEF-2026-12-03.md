# GOV-022 per-network import: owner brief (2026-12-03)

Status: **waiting for the owner's go-ahead; not built.** GOV-022 in
[10](../specs/10-governance-operations.md) defers the import to the hosted-launch gate (owner decision of
2026-12-03, [DECISIONS section 5](../DECISIONS.md#5-owner-decisions-of-2026-12-03)). Today a deployment moves by
instance backup and restore (`TestQA028BackupUnderLoadAndRestore`).

## What exists

- `full` export scope (`internal/service/export.go`, FR-094): JSON manifest plus CSV parts, reconciliation summary
  (`TestExportReconciliationSummary`), schema and fuzz tests. Credentials, tokens and recovery codes are excluded.
- Ledger verification and the audit hash chain are already checkable offline (`verify-ledger`, `internal/integrity`).

## Options

| Option | What it is | Effort | Risk |
|---|---|---|---|
| A. Import into a clean instance | `circula import-network -file X` on an empty database only | L, about 1,000 lines plus tests | Lowest: no identity or id collisions |
| B. Import into a running instance | Target network id absent; members may already exist on the instance | L+, about 1,500 lines | Identity merging, id collisions, partial-state handling |
| C. Keep backup and restore only | No import; drop any public no-lock-in claim | none | Lock-in claim cannot be made |

## Recommendation: A now, B only if hosted multi-network moves need it

Design to build when approved:

1. Parse the untrusted file with size and count limits. Verify the manifest (format version, hash of every part,
   no missing or extra part) before any write.
2. One transaction: insert members, configuration, policy log, transactions, entries, disputes and audit events.
   Check zero sum, every cached balance equals its entries and the exported balances, counts equal the manifest,
   and the audit chain re-verifies. Any failure rolls back and leaves the database unchanged.
3. Credentials are not in the export, so imported members get no password. An administrator sends reset or
   invitation links after import, and members must enrol a second factor again.
4. Append one audited `network.imported` event that names the source manifest hash.
5. Tests: round trip equals source, each tamper class is refused (manifest hash, missing or extra part, reordered or
   broken audit chain, non-zero sum, balance mismatch, duplicate ids, oversized input), a non-empty target is refused,
   a failure injected mid-import leaves no change, and a `FuzzImport` target is added to the CI fuzz smoke.

## Decisions needed

1. Build the import now, or keep it as the hosted-launch gate (current decision)?
2. Option A or B?
3. Do members need to reset their credentials after import (recommended, because the export holds no credentials)?
