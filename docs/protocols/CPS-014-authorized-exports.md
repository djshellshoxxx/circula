# CPS-014 — Authorized exports

Recovered service contract, version `0.1-draft`, source `07e89270a834386acccdd4c9766603370d94c1c0`. Scope covers FR-090–094, SA-11, SA2-17 and SEC-026. The [vectors](export-vectors.json), [schema](export-vector.schema.json) and [evaluator](conformance/test_export.py) model access decisions with successful storage operations.

## Authority on every check

Resolve all facts inside the current transaction for the same actor, network and requested scope. Never accept authority, subject, quota or conflict facts supplied by the requester. Propagate storage errors and release no data on failure.

1. Reject unknown scope and, for creation, any format other than `csv` or `json` with `validation-failed`.
2. Require read scope unless the trusted actor is the system (`forbidden`). Return `not-found` for a foreign token network or absent network. For a non-system caller, absent identity returns `unauthenticated` and missing network membership returns `not-found`.
3. For `mine`, require a member with retained history. Active, suspended and departed members qualify. Pending membership, completed erasure and system actors fail with `forbidden`.
4. For every network-wide scope, require the system or an active member with effective administrator authority and any required MFA enrollment. Trading availability is independent of read authorization.
5. For `audit` and `full`, refuse non-system viewers with any report conflict. Resolve each report subject in this network from the targeted member, listing owner or transaction counterparty opposite the reporter. A subject equal to the viewer or an unresolved subject blocks the entire export, including for closed reports. Steps 4–5 return `forbidden` without disclosing conflict details.

## Creation and download

Creation first checks authority in a write unit. For a non-system caller, count that member's `export.created` audit events in the network since the inclusive cutoff of now minus one hour. A count at or above the enabled limit returns `rate-limited` before audit. Commit one `export.created` event identifying network and scope. Recheck authority **before creating any file** in the same consistent read snapshot that supplies all rows and the manifest ledger sequence. If this check fails, the admission audit remains committed and no file is created.

| Scope | Permitted data |
|---|---|
| mine | Transactions involving the caller and only their own ledger entries |
| ledger | Accounts, transactions, transaction status events and entries |
| members | Members and role assignments |
| audit | Audit events |
| full | The three network-wide sets above plus listings, disputes, network policies and activity signals |

For non-system full exports omit activity signals naming the viewer as either member. Keep credentials, tokens and recovery material outside every projection. Use the existing column allowlists, neutralize spreadsheet formulas in CSV and publish only complete packages with manifest and checksums.

A retained download must bind the artifact to the requesting person and network. Reauthorize the artifact's recorded scope from live facts before delivery. This read-only check does not consume creation quota, append an export event or generate another projection.

## Fixture conventions and traceability

`facts` records the initial authority check. An optional `snapshot` replaces the facts for the second creation check while preserving actor identity. `admin` denotes effective authority after term and session checks. `network_visible` covers existence and token network scope. `mfa_missing` denotes unmet required enrollment. Counts default to zero. The normalized `hour_limit` uses zero for disabled enforcement. The service configuration maps zero to 30 and negative values to disabled. `audited` denotes a committed creation event. Projection `none` means no newly selected rows, including on an allowed download. Projection `network` uses only the requested scope.

See `internal/service/export.go` (authorization, quota and snapshot), `principal.go` (live authority), `export_write.go` (viewer selection), `internal/store/sqlite_notify.go` (report independence), `sqlite_export.go` (row and column allowlists), `sqlite_audit.go` (quota cutoff) and `internal/api/h_export.go` (artifact ownership).
