# Export package schema, version 1

Specification: DAT-037 to DAT-041. **Schema version: 1.** `schema_version` in `manifest.json` (and in the JSON document
header) is this number. A change that renames, removes or re-types a field raises it; adding a column at the end of a
table does not, but is listed in the change log below. The test `TestExportSchemaDocMatches` fails when this document
and the code disagree.

## Package layout

An export is a `.zip` (or an unpacked directory) holding:

| File | Content |
|---|---|
| `manifest.json` | the manifest, below |
| `<table>.csv` | CSV format: one file per table |
| `<scope>.json` | JSON format: one structured document holding all tables of the scope |

CSV rules: UTF-8, RFC 4180 quoting, one header row, `\n` or `\r\n` line ends. Text cells that start with `=`, `+`, `-`,
`@`, tab or carriage return get a leading apostrophe so a spreadsheet will not run them (SEC-017); plain numbers are
never altered. Empty cell means null. Times are RFC 3339 UTC. Money columns are integers in the minor unit of the
network currency; each also has a `<column>_formatted` twin as a decimal string using the manifest's `decimals`.

## manifest.json

| Field | Type | Meaning |
|---|---|---|
| `schema_version` | integer | this document's version (1) |
| `network_id` | string | the network exported |
| `scope` | string | `mine`, `ledger`, `members`, `audit` or `full` |
| `format` | string | `csv` or `json` |
| `decimals` | integer | decimals of the network currency, for the `_formatted` twins |
| `ledger_seq` | integer | the one ledger sequence every file was read at (DAT-039) |
| `generated_at` | string | RFC 3339 UTC |
| `files` | array | per file: `name`, `rows` (data rows, header excluded), `bytes`, `sha256` (hex) |
| `reconciliation` | object | reconciliation summary (GOV-022), below. Present for the scopes that hold entries (`mine`, `ledger`, `full`); absent for `members` and `audit` |

For the JSON format `rows` is the total number of table rows in the document. Verification (DAT-040) recomputes `bytes`,
`sha256` and `rows` for every listed file; any mismatch fails.

## Final closure checkpoints

The closure checkpoint version is separate from this package's `schema_version`. The network API exposes it as
`closure.final_export.version`; the verification response uses `checkpoint_version`.

- **Checkpoint version 1** hashes the JSON `ledger` package using export schema 1, with `generated_at` fixed to the
  persisted closure `closed_at` in UTC. The closure digest is SHA-256 of one line per manifest file in manifest order:
  `name<TAB>rows<TAB>sha256<LF>`. Per-file hashes cover every serialized byte. Checkpoint creation and verification stream
  through the ordinary export writer to a discard sink; they retain the manifest and running reconciliation totals,
  not the serialized ledger. Authorization, export quota and auditing still apply. The reconciliation summary and
  ledger sequence are read from the same snapshot as the hashed rows.
- **Version 0** identifies an existing unversioned checkpoint. Older writers included their current generation time
  in the hashed JSON but did not save that exact time. `closed_at` cannot reconstruct it: completion and export are
  separate operations, and an export may have been retried later. These hashes remain unchanged. Online verification
  returns `409 invalid-transaction-state` with a legacy-checkpoint explanation, rather than reporting a mismatch or
  claiming verification. An unsupported version likewise returns 409. A retained original export package can still
  be checked against its own manifest with the reference reader and against the stored closure digest.

Ordinary downloads continue to report the actual generation time. Their bytes may therefore differ from a closure
checkpoint even when the underlying ledger is unchanged. Elapsed time and process restart alone do not change a
version 1 checkpoint. Actual changes to covered data change its digest; after personal-data erasure a difference may
be expected. Future changes to exported bytes must retain the version 1 checkpoint representation or introduce a new
checkpoint version with its own verifier. No upgrade silently replaces a historical checksum.

## Reconciliation summary

Schema 1 does not contain the historical credit-limit witnesses introduced by database migration 0024. Its
reconciliation verifies the exported entry/balance relationships described below; it does not establish the effective
credit limit of each past debit. Historical-limit verification, including explicit legacy-unverified coverage, is
available against the live database or a restored SQLite backup. The schema-1 projections and closure checkpoint
version-1 bytes remain unchanged by this additional database evidence.

`reconciliation` lets a recipient check the exported entries against the balances without the application (GOV-022,
QA-030). Every value is read at the manifest's `ledger_seq`, from the same snapshot as the files. Amounts are integers in
minor units.

| Field | Type | Meaning |
|---|---|---|
| `reconciliation.entries` | integer | number of exported `entries` rows |
| `reconciliation.entry_sum` | integer | sum of `amount` over those rows. `0` for `ledger` and `full` in a sound ledger |
| `reconciliation.balance_total` | integer | `ledger`, `full`: sum of `balance` over every account of the network (`0` in a sound ledger). `mine`: the caller's own balance, which equals `entry_sum` |
| `reconciliation.accounts` | object | `ledger` and `full` only; absent for `mine`. A fingerprint of the per-account balances |
| `reconciliation.accounts.nonzero` | integer | number of accounts whose balance is not zero |
| `reconciliation.accounts.sha256` | string | hex SHA-256 of one line `<account_id>,<balance>\n` per account whose balance is not zero, in byte order of `account_id` |

To check a `ledger` or `full` package: sum `entries.amount` per `account_id`, drop the zero sums, write the lines as
above in byte order of `account_id` and compare the SHA-256 with `accounts.sha256`; then compare the line count with
`accounts.nonzero`, the row count and amount sum with `entries` and `entry_sum`, and the `accounts.balance` column with
the per-account sums. The field was added without raising `schema_version`, since readers that do not know it can ignore
it (see the change log).

## JSON document

```json
{"schema_version":1,"network_id":"...","scope":"full","decimals":2,"ledger_seq":42,"generated_at":"...",
 "tables":{"members":[{"id":"...","display_name":"..."}],"entries":[...]}}
```

Each table is an array of objects whose keys are the column names below, in that order. Null is `null`.

## Tables and scopes

| Scope | Tables |
|---|---|
| `mine` | transactions, entries, policy_objections (the caller's own) |
| `ledger` | accounts, transactions, transaction_status_events, entries |
| `members` | members, role_assignments |
| `audit` | audit_events |
| `full` | members, role_assignments, accounts, listings, transactions, transaction_status_events, entries, disputes, network_policies, audit_events, activity_signals, policy_objections |

## Columns

Each heading is the table name; the line after it is the exact column list in file order. Credentials, tokens and
recovery material are never exported.

### members
`id,display_name,status,join_method,default_flag,joined_at,departed_at,limit_override,limit_override_formatted,limit_override_until`

### role_assignments
`id,member_id,role,granted_at,granted_by,revoked_at`

### accounts
`id,member_id,is_system,balance,balance_formatted,limit_override,limit_override_formatted,limit_override_until`

### listings
`id,member_id,type,title,description,price,price_formatted,status,created_at,updated_at`

### transactions
`id,kind,status,payer_account_id,payee_account_id,amount,amount_formatted,listing_id,note,reason,original_tx_id,created_by,accepted_by,reversed_total,reversed_total_formatted,proposed_at,expires_at,completed_at,ledger_seq`

When the exported scope contains an adjustment linked to an earlier posted transaction, a final optional column
`related_tx_id` is appended to `transactions` (including the member projection). Unlinked rows contain an empty string.
This is adjustment context only: `original_tx_id` remains exclusive to reversals. The adjusted member must be a party
to the related transaction. When the scope has no such links, the exact original columns and bytes above are retained,
including existing closure checksums. Readers should resolve optional columns by name. JSON carries the same optional
field only when the column is present for that scope. Existing records and audit events are never rewritten.

### transaction_status_events
`id,tx_id,from_status,to_status,actor_id,request_id,occurred_at`

### entries
`id,tx_id,account_id,amount,amount_formatted,ledger_seq,posted_at`

### disputes
`id,tx_id,opened_by,category,statement,status,outcome,reversal_amount,reversal_amount_formatted,reviewer_id,rationale,opened_at,decided_at`

### network_policies
`version,policy_json,changed_by,reason,effective_at`

### audit_events
`id,seq,occurred_at,actor_type,actor_id,action,target_type,target_id,request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash`

### activity_signals
`id,kind,member_id,other_member_id,period_start,window_ms,observed,threshold,raised_at,resolved_at,resolved_by,outcome,resolution_reason`

SEC-026 review prompts about unusual activity, for answering a formal data-access request. Only the `full` scope
(network administrators) carries this table; the member scope never does, because signals are not shown to the members
they name. A signal that names the exporting administrator is left out of that administrator's export. `kind` is
`velocity` or `reciprocal`; `other_member_id` is empty for velocity. `period_start`, `raised_at` and `resolved_at` are
milliseconds since the Unix epoch (`resolved_at` is null while the signal is open) and `window_ms` is the window length.
`outcome` is `no-action` or `action-taken` and `resolution_reason` the text the resolver wrote; both are empty while
open. Resolved signals are deleted 90 days after resolution (or when their counting window ends, if later) and signals naming an anonymised member are deleted, so the
table holds the signals still retained at the export's `ledger_seq`.

### policy_objections
`id,policy_version,member_id,reason,created_at`

GOV-006 objections to announced policy changes. The `mine` scope lists only the caller's own and has no `member_id`
column (`id,policy_version,reason,created_at`); the `full` scope lists every member's. `created_at` is milliseconds since
the Unix epoch. `reason` is the member's text and is empty once the member is anonymised.

## Reference reader

`scripts/read-export.py` is a reference reader. It needs only Python 3 and its standard library, not Circula. It reads a
`.zip` or a directory, verifies size, SHA-256 and row count of every file against the manifest and prints a summary.
Exit status 0 means the package is intact.

```sh
python3 scripts/read-export.py full-export.zip
```

The product's own `circula verify-export` performs the same integrity check.

## Change log

| Version | Change |
|---|---|
| 1 | first documented version |
| 1 | manifest field `reconciliation` added (optional object; additive, so the version is unchanged) |
| 1 | optional trailing transaction field `related_tx_id`, present only in scopes containing linked adjustments; existing no-link exports remain byte-for-byte unchanged |
| 1 | scopes `mine` and `full` gain the table `policy_objections` (additive, so the version is unchanged) |
| 1 | scope `full` gains the table `activity_signals` (additive, so the version is unchanged); the member scope and the other scopes are unchanged |
