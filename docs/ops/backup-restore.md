# Backup and restore

Specifications: OPS-017 to OPS-021, OPS-034. Backups are produced by SQLite's online snapshot (`VACUUM INTO`), which reads a
consistent view while the service keeps posting. Copying the live database file is not a supported backup.

## What a backup contains

Each backup is two files:

- `circula-<UTC time>.db`: the snapshot. Its name encodes the UTC time to the second.
- `circula-<UTC time>.db.manifest.json`: the manifest. It records:
  - `created_at` (UTC), `reason` (`scheduled`, `manual`, `pre-migration`, `pre-restore`)
  - `app_version`, `schema_version`
  - `bytes` and `sha256` of the `.db` file
  - `integrity_check` (`ok` when SQLite's integrity check passed)
  - `ledger_verification`: overall `status` (`ok`, `failed`, or `not-run`), network counts, `platform_audit` with its own
    status, and the reason when not run. Platform failure affects the overall status without increasing network counts.
    Historical manifests omit `platform_audit`; absence makes no platform coverage claim. Their existing signatures remain valid.
  - `ledger_verification.historical_limit_coverage`, when recorded: `status` (`complete` or `partial`) and counts of
    `checked_debits`, `system_debits`, `legacy_unverified_debits`, and `unverifiable_debits`, summed across financial
    networks. Platform audit is excluded. An omitted object means unknown/not recorded, including older manifests;
    their exact canonical payloads and existing signatures remain valid.
  - `encrypted`, `cipher`, `plaintext_bytes`, `plaintext_sha256`: present on encrypted backups (see below). `bytes` and
    `sha256` then describe the ciphertext file on disk
  - `hmac_sha256`: present when `backup-key` is configured (see below). It also covers the encryption fields
  - `backup_seq`: monotonic positive backup sequence number stamped when rollback tracking is active (omitted on older
    manifests so historical signatures remain valid; covered by HMAC v2)

Each snapshot is verified before it is named: it must pass the integrity check and, when its schema matches this binary,
the ledger verification. A backup is written under a `.partial` name first and renamed only after every check passed.
A backup whose ledger verification failed is still kept, because it is evidence. Its manifest says `failed`.

Historical credit-limit coverage describes the evidence available, separately from whether the check passed. Debits
that predate evidence collection are explicitly unverified; they make coverage partial without making an otherwise
valid ledger fail. Complete coverage can still contain an invariant failure, reported by the existing ledger status.
Missing evidence for a later debit is both a finding and partial coverage. If any network's coverage is unknown, the
aggregate is omitted instead of treating that network as fully checked. `verify-ledger`, check results and backup
output show coverage separately from success or failure.

SQLite snapshots retain the posting witnesses and saved-check coverage. Portable export schema 1 retains its existing
reconciliation format and does not include these historical-limit witnesses; use the live database or a restored
SQLite backup for the full historical credit-limit check. New signed backup manifests authenticate every coverage
field using the existing version 2 payload; the historical version 1 signature payload remains unchanged.

The backup is the exact snapshot of the source (CMD-01). Network and platform verification are read-only and run on a
throw-away copy of the snapshot; the digest of the snapshot is taken before the checks and
compared after them, and a backup that changed is discarded. Backup files and manifests are created 0600 and
`backup-dir` is 0700 (SA-06).

## Encryption at rest (OPS-019, SEC-028)

Set `backup-encryption-key` (env or `backup-encryption-key-file`) and every backup (manual, scheduled, `pre-migration`,
`pre-restore`) is written encrypted as `circula-<UTC time>.db.enc` with its manifest.

**Without a key the server will not start.** The configuration fails to load, so `serve` and every other command that
reads the configuration refuse, and the error names both options below. This is the default
(`backup-require-encryption=true`, SEC-028, owner decision 2026-12-16). Plaintext is permitted only for synthetic
development and testing data, and only when both of these are set:

- `backup-require-encryption=false` (a bare `false` is a configuration error), and
- `backup-allow-plaintext-synthetic=true`.

A key always wins: with a key configured every backup is encrypted, whatever the opt-in says. A plaintext backup prints a
warning on stderr and its manifest records `"plaintext": true` and `"purpose": "synthetic-dev-test"`. Do not use plaintext
for member data.

With a key configured, `restore` refuses a plaintext backup (SA2-11). To recover an old plaintext backup while a key is
configured, pass `-allow-plaintext-legacy-restore` to `restore` only. The restore prints a warning and its restore record
in the backup directory is marked `"plaintext_legacy_restore": true`. Without the flag the restore is refused, and the
error names the flag. Without a key, loading the configuration needs the synthetic opt-in above, and an old plaintext
backup then restores with a warning.

Generate a key and store it on the host that takes and restores backups, apart from the backup storage:

```sh
umask 077
circula keygen > /etc/circula/backup-encryption-key     # 32 random bytes, base64
export CIRCULA_BACKUP_ENCRYPTION_KEY_FILE=/etc/circula/backup-encryption-key
```

Also keep a copy of the key in your password manager or escrow: **a backup cannot be restored without its key, and there
is no recovery**. Key and backups must live in separate places (SEC-028). Any passphrase of 16 or more characters is also
accepted and is stretched with Argon2id (64 MiB, per file salt); the random key is stronger and is the recommendation.
`backup-encryption-key` must differ from `backup-key`.

Format. AES-256-GCM over 64 KiB chunks (standard library only). The file starts with the header `CIRCBK1`, the key
derivation id, the chunk size, a random 16-byte salt and an 8-byte nonce prefix. The key is HKDF-SHA-256 of the random key
and the salt (or Argon2id of a passphrase). Each chunk uses nonce = prefix and a counter, and authenticates the header,
its index and a final-chunk flag as additional data. A flipped bit, reordered, duplicated, dropped or appended chunks, a
truncation (also exactly at a chunk boundary) and a wrong key all fail with a clear error, and no plaintext is released
as a database.

How a backup is made. `VACUUM INTO` writes the plaintext snapshot into a private `0700` work directory
(`.circula-bk-*`) next to the destination. The integrity check and ledger verification run there. When a key is set,
the snapshot is encrypted inside the same work directory, decrypted again and compared with the verified plaintext,
and only then renamed to the destination. The work directory holds a process lease, is overwritten and removed on
success and on every failure. If the process is killed, the next backup into a private destination directory removes
unleased work directories older than an hour. Cleanup re-checks the work directory's identity before removing it and
re-checks each file's identity on the open handle before overwriting it.

On Linux, macOS and other Unix systems, also:
- cleanup never follows a final symlink (`O_NOFOLLOW`) or overwrites a file that has another hard link;
- the destination directory must be owned by the service user or root;
- a destination that other users can write is refused unless it is sticky (such as `/tmp`);
- work directories are swept only from a directory owned by the service user with no group or other write
  permission.

Only the destination directory itself is checked. Its parent directories must not be writable by other users.

On Windows these owner, mode and link-count checks do not exist. Protection there relies on the directory's NTFS
ACLs, so keep `backup-dir` and manual destinations in a directory only the service account can modify.

Overwriting is best effort on copy-on-write file systems and SSDs: keep the host disk encrypted too.

Restore decrypts transparently when the key is configured (`CIRCULA_BACKUP_ENCRYPTION_KEY` or
`backup-encryption-key-file`). `restore` refuses, before changing anything: an encrypted backup with no key, a wrong key,
a modified or truncated file, a manifest that disagrees with the file about being encrypted, and (with
`backup-require-encryption`, which is `true` by default) any plaintext backup while a key is set, unless
`-allow-plaintext-legacy-restore` is given (see above). A plaintext backup restored under the synthetic opt-in prints a
warning.

Key rotation. Set the new key, take a new backup, and keep the old key for as long as old backups are kept. Old backups
open only under the key that wrote them. To re-encrypt an old backup: restore it into a scratch database with the old
key, then `circula backup` under the new key.

## Taking a backup

Manual, to a file or into a directory:

```sh
circula backup /var/backups/circula            # writes a timestamped file into the directory
circula backup /var/backups/circula/before-change.db
```

The command exits with code `3` when the snapshot's ledger verification failed. The backup itself is still written.

Scheduled: `serve` takes a backup every `backup-interval` (default 24 hours) into `backup-dir` and then applies retention.
Retention keeps the newest `backup-retain-daily` backups (default 30) and, for each of the newest
`backup-retain-monthly` months (default 12), the newest backup of that month. Pruned backups are removed with their
manifests. When backups are pruned, the scheduled job writes an INFO record, `expired backups removed`, with their
`count`; it does not log the names of the pruned files.

Backups whose names are dated after the current time are kept, fill no retention slot and do not delay scheduling.
At each scheduling evaluation, their presence produces a separate WARN record with their count, the newest such
file's base name, its name timestamp and the current time in UTC (OPS-033). That warning describes retained future-dated
backups, not files removed by pruning.

Before any migration of an existing database, a backup is taken with reason `pre-migration`.

### Checking backup health

`circula backup-status [-max-age D]` reports on the newest backup in `backup-dir` without opening the database or
changing anything: when it was taken and why, the integrity and ledger results recorded at that time, and whether it
passes the checks `restore` runs first (checksum, manifest signature, rollback anchor, encryption policy). Run it with
the same configuration as `serve` so that the keys are available. `pre-restore` backups are skipped.
Without a `backup-key` the status is never healthy, because `restore` then needs `-allow-unsigned`.

The newest backup is stale when it is older than `-max-age` (default: `backup-interval` plus 2 hours). Exit codes: `0`
healthy, `1` attention needed (none, stale, unreadable or failing a check), `3` the ledger check failed when the backup
was taken. Unlike the `CirculaBackupStale` alert it also sees backups taken with `circula backup` into `backup-dir`.
It does not decrypt the backup, and it does not replace a restore drill (OPS-021).

## Verifying a backup

`circula backup-verify` verifies backup integrity, manifest signatures, rollback anchors, encryption policy, schema
compatibility, and recoverability without modifying any file or opening the live database:

```sh
# deep verification of one backup file (default: decrypts to a private temp copy and runs SQLite + ledger checks)
circula backup-verify -config /etc/circula/circula.json /var/backups/circula/circula-20261020T030000Z.db.enc

# shallow inventory verification of every backup and incomplete artifact in backup-dir (add -deep to decrypt & verify all)
circula backup-verify -config /etc/circula/circula.json -all [-deep] [-max-age D] [-json]
```

Flags: `-all` (verify every backup and scan `backup-dir` for incomplete artifacts), `-deep` (decrypt and run SQLite
integrity and ledger/audit-chain checks; defaults to `true` for a single file and `false` for `-all`), `-max-age D`
(freshness threshold; default derived from `backup-interval`, or `26h` when scheduled backups are disabled),
`-allow-unsigned`, `-allow-plaintext-legacy-restore`, `-allow-rollback` (same fail-closed rules as `restore`: tampered
or equivocating rollback anchors and invalid signatures under a configured key always fail), and `-json`. Exit codes:
`0` ok, `1` verification/freshness/policy failure, `2` usage/config error, `3` ledger or audit-chain verification failed.
Local checks confirm backup file, manifest, and internal chain integrity only — proving absence of host-level compromise
still requires off-host `circula audit-anchor verify` (RB-010).

You can also verify a plaintext copy manually:

```sh
sha256sum -c <(printf '%s  %s\n' "$(jq -r .sha256 circula-X.db.manifest.json)" circula-X.db)
circula verify-ledger -database /path/to/a/copy.db
```

`restore` checks the checksum and the size against the manifest before it changes anything.

## Tiered retention and pruning

When both `backup-retain-hourly` (`0`) and `backup-retain-weekly` (`0`) are disabled (the default), retention keeps the
historical count-based newest `backup-retain-daily` (default `30`) backups plus the newest backup per month for
`backup-retain-monthly` (default `12`) months. Setting either `backup-retain-hourly` (`0..8760`, newest backup per
distinct UTC hour) or `backup-retain-weekly` (`0..520`, newest backup per distinct ISO week) above `0` activates
calendar-tiered GFS retention across UTC hours, distinct UTC calendar days (`backup-retain-daily`), ISO weeks, and UTC
months; in tiered mode `pre-restore` snapshots do not displace regular hourly/daily/weekly/monthly slots.

To preview or apply retention manually against `backup-dir`:

```sh
# dry-run preview (default; modifies nothing)
circula backup-prune -config /etc/circula/circula.json [-keep-hourly N] [-keep-daily N] [-keep-weekly N] [-keep-monthly N] [-json]

# delete backups selected for pruning
circula backup-prune -config /etc/circula/circula.json -apply [-json]
```

Safety guards built into `backup-prune`: dry-run by default (deletes only with `-apply`), **last-healthy safeguard**
(promotes and keeps at least one healthy backup so pruning never leaves zero restorable snapshots), symlink refusal,
best-effort overwrite of pruned plaintext backups before unlinking, and an **interrupted-restore gate** that refuses to
prune while `<database>.restore-in-progress` or `.pre-restore-swap*` remnants exist. Exit codes: `0` ok, `1` failure or
safety refusal, `2` usage/config error.

## Restoring

Restores go into a stopped instance or a new instance, never over a running one (OPS-020). To rehearse and check restore
readiness without touching the target database directory or taking a `pre-restore` backup, pass `-dry-run`:

```sh
circula restore -dry-run -config /etc/circula/circula.json [-overwrite] /var/backups/circula/circula-20261020T030000Z.db.enc
```

`-dry-run` validates the manifest, encryption policy, signature, rollback anchor, schema compatibility, target
readiness, and embedded SQLite/ledger integrity non-destructively (exits `0` ready, `1` blocker found, `2` usage/config
error, `3` ledger check failed).

To perform the actual restore:

```sh
systemctl stop circula                         # or stop the process
circula restore -database /var/lib/circula/circula.db /var/backups/circula/circula-20261020T030000Z.db
```

What `restore` does, in order:

1. Reads the manifest and checks the file's SHA-256 and size. It refuses a backup whose schema is newer than the binary.
2. Takes the single-writer lock. It refuses if `serve` is running.
   With `backup-key` configured it also requires a valid manifest signature. Without `backup-key` it refuses unless
   `-allow-unsigned` is given (below).
3. If the database exists, it refuses unless `-overwrite` is given. With `-overwrite`, it first writes a `pre-restore`
   backup of the current database. If that backup fails, nothing changes.
4. Copies the backup to a temporary file, checks SQLite's integrity, and refuses a backup that needs migration.
5. Verifies the ledger and every network's audit hash chain inside the backup itself, on a throw-away copy (SA-07).
   A backup that fails exits with code `3` and the current database is not touched.
6. Moves the current database aside, moves the verified copy into place, opens it and checks the journal mode and
   foreign keys. If any step fails the previous database is put back unchanged (CMD-08); otherwise the old files are
   deleted. A copy of the old data stays in the `pre-restore` backup from step 3.
7. Prints the backup time, states that data written after it may be missing and must be reconciled from other sources,
   and writes `restore-<time>.json` to `backup-dir`.

## Authenticity and the backup key

Threat (SA-07). The manifest sits next to the backup and holds the checksum, so it protects against corruption, not
against a person who can write to the backup storage. Such a person can edit a backup (for example replace a password
hash with their own), recompute the checksum, and have the restore install it. Ledger and audit-chain verification
catch edits to balances, entries and audit rows, but not edits to accounts, password hashes, sessions or tokens.

Restore policy (SA2-11). A backup that cannot be authenticated is refused by default. `restore` accepts a backup when
the manifest signature verifies under the configured `backup-key`. If no `backup-key` is configured it stops with an
error that names the flag `-allow-unsigned`; pass it only for a file you made yourself and kept in storage nobody else
can write to (for example a restore drill on your own host, or an old backup from before the key existed). A configured
key is never bypassed: an unsigned or wrongly signed manifest is refused even with `-allow-unsigned`. Together with
`backup-require-encryption` (`true` by default) this closes the forgery path where an attacker
with write access to the backup directory substitutes a plaintext database and a matching manifest. `serve` logs a
warning at start when scheduled backups run without `backup-key`.

Rollback (replay of an older, genuine backup). When `backup-key` is configured (or when a rollback anchor already exists
in the destination directory), manual, scheduled and `pre-migration` backups stamp a monotonic `backup_seq` into the
signed manifest and atomically advance `circula-rollback-anchor.json` (`0600`, signed with an HMAC-SHA-256 under
`backup-key` with domain separation `circula-rollback-anchor-v1\n`, binding `backup_seq`, `created_at`, `schema_version`
and `backup_sha256`). `pre-restore` backups do not advance the anchor. Before taking a `pre-restore` backup or changing
the database, `restore` verifies the rollback anchor in both the configured `backup-dir` (defeating sidecar-directory
bypasses where an older backup is copied into another directory) and the sidecar directory beside the backup file when
distinct. Restoring a backup with a lower `backup_seq` or earlier `created_at` than the anchor is refused by default;
for a deliberate rollback, pass `-allow-rollback`, which prints a warning and records `"allow_rollback": true` in
`restore-<time>.json`. Equivocation (a different digest, schema version or timestamp claiming the anchored `backup_seq`),
tampered or wrong-key anchors, unsigned anchors when `backup-key` is configured, signed anchors when no `backup-key` is
configured, symlinks (including dangling symlinks) and malformed or oversized anchor files always fail closed and cannot
be overridden with `-allow-rollback` or `-allow-unsigned`. Legacy backup directories with no `circula-rollback-anchor.json`
remain restorable for backward compatibility. Because local backup storage can still be modified by a host compromise,
copy `circula-rollback-anchor.json` off-host alongside your backups, verify the printed `created_at` and restore record
(`restore-<time>.json`) against your off-host copies, and after restoring any backup older than expected make everyone
change their password and re-check roles.

Control. Set `CIRCULA_BACKUP_KEY` (or `backup-key-file`), a secret kept outside the backup location, on the host that
takes and restores backups. Then every manifest carries an HMAC-SHA-256 over its format, time, schema version, size and
digest, and `restore` refuses a manifest that is unsigned or whose signature does not verify under the key. Without the
key, `restore` refuses unless `-allow-unsigned` is given; with it, `restore` still verifies the ledger and audit chains,
but prints a warning that the backup is not authenticated: restore only files you trust. Rotate the key by taking a new backup under the new key; old backups verify only under the
key that signed them, so keep old keys with the old backups. After restoring any backup you did not make yourself, make
everyone change their password; a password change revokes the person's sessions.

A failing ledger or audit chain is never overridden: fix the cause or restore an earlier backup (SEC-030).

Then start the service again:

```sh
circula serve
curl -s http://127.0.0.1:8080/readyz
```

## Restore drills (OPS-021)

Run a drill before each release that changes storage or migrations, once a quarter for hosted deployments, and once a
year for self-hosted deployments. Use a separate host or a separate directory:

1. Pick the newest backup with `ledger_verification.status` of `ok`.
2. `circula restore -database /tmp/drill/circula.db <backup>` and time the command. Use the same `backup-key` and
   `backup-encryption-key` as production; `-allow-unsigned` is only for a drill without the key.
3. Record the date, backup file name, duration, and the ledger result in the drill log.
4. Start `circula serve` against the drilled copy with a different `listen` port. Check `/readyz`.

`scripts/restore-drill.sh <backup> [drill-log]` runs steps 2 and 3 in a scratch directory: it restores, runs
`verify-ledger` on the copy, times both and appends one JSON line (date, backup, restore result, ledger result,
seconds) to the drill log (default `restore-drills.jsonl`). Set `CIRCULA_BIN` to the binary under test; the script
inherits `CIRCULA_CONFIG`, `CIRCULA_BACKUP_KEY*` and `CIRCULA_BACKUP_ENCRYPTION_KEY*` from the environment and runs
standard `restore` rollback-anchor checks (so point it at the newest healthy backup). For an end-to-end backup, restore
and verification drill that emits a release-gate JSON record under `docs/qa/evidence/`, run
`scripts/restore-drill-full.sh [-s SOURCE_DB] [-o RECORD_DIR]` (or `make restore-drill`; with `-s SOURCE_DB`, export the
production backup key environment variables first). Keep the log with the release evidence. Checklist per drill:

- [ ] backup chosen has `ledger_verification.status` ok and, if configured, a valid signature
- [ ] script exit status 0; log line has `"restore":"ok"` and `"ledger":"ok"`
- [ ] restore time is inside the RTO recorded for this deployment
- [ ] `database.restored` event present in the restored copy's audit log
- [ ] `circula serve` on the copy answers `/readyz`
- [ ] log line copied off-host with the backup

A failed drill blocks the release until the cause is recorded and fixed.

## Audit anchors beside backups (RB-010)

Each scheduled backup also writes `<backup>.anchor.json` with platform and network audit checkpoints (see
[configuration.md](configuration.md#audit-anchors-rb-010)). The file is not encrypted and holds no personal data, only hashes,
sequence numbers and network ids and slugs. After a restore, run `circula audit-anchor verify` with the newest anchor you
kept off-host.

## Off-host copies

Copy each backup and its manifest off the host, and copy the restore record too. Restrict who can read the copies to the
operator roles that need them. Hosted deployments keep one copy outside the primary failure domain (OPS-019). With
`backup-encryption-key` set the copies are encrypted; never store the key beside them. Without it, the copy location must
itself be encrypted.

## Interrupted restore recovery

To inspect the database directory and `backup-dir` for interrupted restore markers, swap remnants, orphan staging files,
incomplete backups, orphan manifests, rollback anchor health, and stale `.circula-bk-*` work directories, run:

```sh
circula recovery-check -config /etc/circula/circula.json [-cleanup-stale-work] [-json]
```

`recovery-check` is read-only by default (exits `0` clean, `1` artifacts/issues found, `2` usage/config error) and
**never** deletes `.restore-in-progress` markers or `.pre-restore-swap*` files. Passing `-cleanup-stale-work` sweeps
stale unleased `.circula-bk-*` work directories inside private parent directories **only** when no interrupted restore
is present.

A restore writes `<database>.restore-in-progress` before moving the existing database or its WAL files.
The marker is flushed to disk; directory renames are synced on Unix. Windows uses file flushing and
retains the same process-crash guard, but the directory-sync helper is a no-op there: power-loss
persistence remains dependent on the operating system and filesystem.

The marker remains until the replacement has passed checks and the saved files have been cleaned up,
or until a failed replacement has completely rolled back. `serve`, `migrate`, backup and operator
commands refuse to open a database with this marker. They also refuse legacy
`<database>.pre-restore-swap`, `-wal`, `-shm` or `-journal` remnants from older builds. A corrupt or empty
marker still blocks startup. This avoids silently creating an empty database after interruption
between renames. An interrupted restore is not automatically completed or rolled back on startup.

Recovery procedure:

1. Keep Circula stopped. Copy the complete database directory to a separate protected recovery
   directory before changing anything. Preserve the configured database, its `-wal`, `-shm` and
   `-journal`, the `.restore-partial` file and its sidecars, every `.pre-restore-swap` file and sidecar,
   and the marker. The marker records the absolute target, staging and saved-file paths; preserve
   files at those paths too if they are outside the database directory. Keep the original source
   backup, its manifest and the pre-restore backup.
2. Choose the intended recovery point explicitly. The pre-restore backup represents the previous
   instance; the requested source backup represents the requested rollback. Do not infer the choice
   from whichever filename exists. Do not attach an arbitrary WAL to either database: interruption
   can leave the original main file under the saved name while its WAL still has the original name.
3. Restore the selected authenticated backup into a **new, unused database path**. Use the matching
   binary/schema and configured signing/encryption keys. For example, with a configured backup key:

   ```sh
   circula restore -config /etc/circula/circula.json -database /var/lib/circula-recovery/recovered.db /protected/selected-backup.db
   circula verify-ledger -config /etc/circula/circula.json -database /var/lib/circula-recovery/recovered.db
   ```

   Create the recovery directory with owner-only access first. Do not use `-overwrite` on the
   interrupted database. Successful restore invalidates the copied bearer credentials as described
   above; verify the expected network/member/ledger state against the selected recovery point.
4. Point the stopped service's database setting at the verified recovered path, then start it and
   check readiness and the expected network state. Retain the quarantined original files and marker
   until the incident review and backup-retention process permit their removal. Restoring into a new
   path does not require deleting the original marker.

If no usable backup is available, retain all evidence and reconstruct a coherent SQLite database/WAL
set on **copies**, then verify the result before replacing the configured path. Never delete the marker
merely to make startup proceed, and never start against a missing/empty database after a failed restore.

## Backup signature versions

New signed backups use `hmac_version: 2`. The signature covers integrity/ledger verification summaries
and all other manifest attestation fields; the filename remains renameable. This binary still verifies
historical manifests with no HMAC version field. Use the current or a compatible newer binary to verify
new signatures: older binaries cannot authenticate HMAC-v2 manifests. Restore still verifies database
contents independently of the recorded summaries.
