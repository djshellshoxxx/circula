# Operator runbook

Short procedures for the common tasks. The details are in the linked documents.

## First start on a new host

1. Install the binary from a verified release (`sha256sum -c SHA256SUMS`).
2. Write a configuration file (see [configuration.md](configuration.md)) and check it:
   `circula serve -config /etc/circula/circula.json -check-config`.
3. Create the database: `circula migrate -config /etc/circula/circula.json`.
4. Create the first operator: `printf '%s\n' "$PASSWORD" | circula admin create-operator -config ... -login NAME`.
5. Start the service under your service manager, with `serve -config ...`.
6. Check `/healthz`, `/readyz`, and that `/metrics` is refused from outside the allowed range.
7. Take a first backup: `circula backup <backup-dir>`, and copy it off the host.

## Account session management

For owner self-service inventory, individual sign-out, keeping the current browser while ending other sign-ins, cursor behavior and migration handling, see [sessions.md](sessions.md). The account page is available at **Security → Manage active sessions**. The emergency operator command below remains separate.

## Daily checks

- `/readyz` returns ready.
- `circula_backup_last_success_timestamp_seconds` is less than 26 hours old.
- No critical alert is open.

## Ledger verification

```sh
circula verify-ledger -config /etc/circula/circula.json
```

Exit `0`: every selected network and the platform audit chain passed. Exit `3`: a network or platform audit check failed.
`-network` narrows the financial networks checked; the platform audit check still runs. Capture the output and follow SEC-030
([incident-response.md](incident-response.md)). Do not edit the database by hand.

`verify-ledger` and `admin create-operator` take the single-writer lock (`<database>.lock`) and refuse with "in use by
another circula process" while `serve` runs: stop the service first (CMD-02). Verification of a running service is done
by the read-only hourly job and explicit admin consistency checks in the UI and API. Only explicit admin checks record their runs.

## Audit anchor (RB-010)

Weekly (or after each backup), copy the newest `<backup>.anchor.json` or run `circula audit-anchor write <file>` and keep the
file off the database host. To check for tampering with an older anchor: `circula audit-anchor verify <file>`. Exit `3` means
the live audit chain no longer contains the anchored head: treat as an integrity incident, preserve the database file and the
off-host backups, and restore a backup whose `verify` passes. After any restore, run `verify` against the latest anchor.
See [configuration.md](configuration.md#audit-anchors-rb-010).
Version 2 anchors include platform and network checkpoints. Legacy version 1 success is explicitly network-only and does
not establish platform audit coverage. Pair anchor checks with `verify-ledger` to validate the complete live chains.

## Maintenance mode

```sh
circula maintenance -config /etc/circula/circula.json -retry-after 600 on   # writes answer 503 within a second, reads keep working
circula maintenance -config /etc/circula/circula.json status
circula maintenance -config /etc/circula/circula.json off
```

Details in [upgrade.md](upgrade.md#maintenance-mode).

## A network is frozen

`circula_frozen_networks > 0` or a log line "network frozen": that network failed ledger verification. Its members can
read but not write (API `423 network-frozen`, web "Network read-only"). Other networks are unaffected. Stop `serve`, run
`circula verify-ledger -network <slug>`, capture the findings (SEC-030) and decide with the product architect. If you
restore a verified backup, the network is verified again at start and serves normally when it passes.

## Suspending a network (GOV-024)

Only for a legal order, a serious security incident, persistent abuse of the platform, or non-performance of a written
hosting agreement. Never for a reason about members' trades or balances.

    circula suspend start -network <slug> -category legal_order|security_incident|platform_abuse|hosting_agreement -reason "..." -operator "<your name>"
    circula suspend lift  -network <slug> -reason "..." -operator "<your name>"

Run with the service stopped (it takes the same lock as `break-glass`). Trading and posting stop; members keep read and
export access. Each network administrator gets an inbox notice, and the event (`network.platform_suspended`) is written
at platform scope and to the network's audit log, where its administrators can read it. The network's own administrators
cannot lift a platform suspension, and lifting it does not lift an administrator suspension. DEC-014 allows withholding
the notice where law prohibits it; this build always sends it.

## Break-glass sessions (SEC-013, DEC-014)

Open a session before any operator command that acts on one network's controls or an administrator's login. Two staff
are named: you and the colleague who approved the session. With `serve` stopped:

    circula break-glass open -network <slug> -operator "<your name>" -second-operator "<approver's name>" -reason "ticket 42: ..." [-ttl 2h]
    circula break-glass list -network <slug>
    circula break-glass close -session <id> -reason "done"

`-second-operator` is required and must name someone else. Every administrator of the network gets an inbox notice
naming both of you, the reason and the expiry, and another when the session is closed or expires (at most 4 h). DEC-014
allows withholding the notice where law prohibits it; this build always sends it. Details: [break-glass.md](../dev/break-glass.md).
The policy administrators are shown, including when a session may be opened, is [operator-access.md](../platform/operator-access.md).

These commands are refused without a live session of the network:

- `circula reset-password -login NAME -reason ...`, `circula reset-mfa -login NAME -reason ...` and
  `circula unlock -login NAME` when the person is an active administrator of any network: open a session in EACH
  network they administer first. Members who administer nothing need none.
- `circula dual-control -network <slug> -threshold-minor N -reason ...`.
- `circula credit-limit` and `circula network-limits` (next section).

`restore` and `migrate` need no session; each writes a platform audit event (`database.restore_credentials_invalidated`,
`database.migrated`).

## Operator limit raises and the dual-control threshold

When dual control is on (threshold set, two administrators), administrators cannot raise a member's credit limit, the
default credit limit or the sign-up grant by more than the threshold in one step (SEC-011 B.1). After the network's
administrators ask for such a raise in writing, open a break-glass session and run:

    circula credit-limit -network <slug> -login <member login> -limit-minor 500000 [-expires 2027-01-31T00:00:00Z] -reason "ticket 12: approved raise"
    circula network-limits -network <slug> [-default-limit-minor 600000] [-signup-grant-minor 5000] [-confirm-open-grant-risk] -reason "ticket 13"

Amounts are minor units (cents). `credit-limit` sets the member's override and tells the member. `network-limits` only
raises (lower the default through the network's own policy change, which carries the member notice period) and is
refused while a policy change is scheduled; `-confirm-open-grant-risk` is needed for a sign-up grant in open join mode.
Each change is audited as the platform operator in the platform and the network audit log. Close the session afterwards.

## A network has no administrator (GOV-021)

A member of the network asks for recovery in the product; two different operators then approve with
`circula admin-recovery approve`. The operator never starts it, never appoints alone and never changes balances. Procedure,
results and residual risk: [admin-recovery.md](admin-recovery.md).

## Restoring after a fault

See [backup-restore.md](backup-restore.md#restoring). Stop the service first. `restore` needs `backup-key` (and
`backup-encryption-key` for encrypted backups) in its configuration; without `backup-key` it refuses unless you pass
`-allow-unsigned` for a file you trust (SA2-11).

## Unlocking a locked-out person

Repeated wrong passwords lock a login for a while. To clear the lock before it expires, with `serve` stopped or running as
the command allows:

```sh
circula unlock -config /etc/circula/circula.json -login NAME
```

The command clears the throttle for that login only and is audited. It does not reset the password; use the recovery flow
for that. Confirm the person's identity out of band first. If the person is an active administrator of any network, a
live break-glass session of each such network is needed first (see above).

## Lost authenticator and recovery codes

After verifying the person out of band, with `serve` stopped:

```sh
circula reset-mfa -config /etc/circula/circula.json -login NAME -reason "ticket 42: lost phone and codes"
```

This removes the second factor, recovery codes and pending challenges, ends every session, notifies the person and writes an
audit event as the platform operator. The password is untouched: also run `circula reset-password` if it may be
compromised. For an active administrator of any network, open a break-glass session of each such network first.
`circula unlock` also clears the password-guess lock used by recovery-code and MFA setup.

A password reset by an administrator, by `circula reset-password` or by a recovery code starts a 72-hour cooldown: the
person cannot decide disputes, challenges, re-reviews or activity signals until it ends. A network administrator cannot reset a reviewer's
password; use `circula reset-password` for that. See [AUD4-F02](../specs/addenda/AUD4-F02.md).

## Signing everyone out (emergency revocation, SEC-027, OPS-010)

Use this after a suspected leak of session cookies, of the database file or of the web signing key, after a host
compromise, or as part of rotating the web signing key. Sessions are server-side rows: deleting or replacing the key file
alone does **not** end them, only this command does. With `serve` stopped (the command needs the database lock):

```sh
# every session of every person, and a fresh web signing key
circula revoke-sessions -config /etc/circula/circula.json -reason "incident 7: suspected cookie leak" -rotate-web-key

# only one person's sessions (for example a lost laptop)
circula revoke-sessions -config /etc/circula/circula.json -login NAME -reason "ticket 42: lost laptop"
```

- `-reason` is required (3 to 500 characters) and is recorded in the platform audit event `sessions.revoked` (platform
  operator), together with the number of sessions and the scope (`all` or `person`). No secret is printed or stored.
- `-rotate-web-key` also replaces `<state-dir>/circula-web.key` atomically (mode `0600`), so CSRF tokens, flash messages
  and session-start cookies issued before stop validating. It cannot be combined with `-login`.
- The ledger and every other record are not touched (tested: `TestRevokeAllSessions`, `TestRevokeSessionsCommand`).
  API tokens are separate credentials and stay valid; people revoke their own tokens, and a password reset
  (`circula reset-password`) revokes a person's tokens too.
- Start `serve` again. People sign in again; nothing else changes for them.

## Reverse proxy checklist

- Set `trusted-proxies` to the proxy address, or every client shares one rate-limit bucket (`serve` warns at start).
  IPv6 clients are limited per /64.
- Keep `cookie-secure=true`: cookies carry the `__Host-` prefix and plain-name cookies are ignored over HTTPS. A proxy must
  not rewrite or strip `Set-Cookie` attributes (`Secure`, no `Domain`, `Path=/`).
- Block `/metrics` at the proxy and set `metrics-token-file`.

## Releasing

Tag only a commit that is already on the default branch: the release workflow fails when the tag's commit is not an
ancestor of `origin/<default branch>` (SA2-19). Protect `v*` tags in the repository settings so only maintainers can
create them, and keep `docs/releases/<tag>.md` in the tagged commit.

## Upgrading

See [upgrade.md](upgrade.md).

## Adding an operator

```sh
printf '%s\n' "$PASSWORD" | circula admin create-operator -config /etc/circula/circula.json -login NAME
```

The command creates a person. It does not grant a network role. Network roles are assigned inside each network by its
administrators.

## Erasing a departed member and processing deferred erasures (SEC-018)

Erasure is irreversible and preserves the ledger and audit chains while clearing the departed member's personal fields
(see [erasure.md](../dev/erasure.md)). Stop `serve` first (both commands acquire `<database>.lock`):

```sh
# anonymise one departed member immediately (refused if in-flight transactions or open disputes exist)
circula erase-member -config /etc/circula/circula.json -network SLUG -member ID -reason "ticket 42: erasure request" -confirm

# re-check and run deferred erasures whose blocking dispute has closed (idempotent)
circula erasure process-deferred -config /etc/circula/circula.json -confirm
```

- Do not put personal data in `-reason` (audit events are append-only and hashed over `reason`).
- `-confirm` is required on both commands; without it the command exits with code `2` and changes nothing.
- `erase-member` prints cleared counts and whether the person record was erased (`exit 0`), or lists blockers on stderr
  (`exit 1`). `erasure process-deferred` prints `deferred erasures: N processed, M still blocked` (`exit 0`) and never
  runs automatically on dispute closure.

## Verifying an export package (DAT-040)

To verify any export `.zip` archive or unpacked directory against its `manifest.json` (schema version, file sizes,
SHA-256 checksums, CSV/JSON row counts, unsafe/duplicate member names, and unlisted extra files):

```sh
circula verify-export /path/to/export.zip
circula verify-export /path/to/unpacked-export-dir
```

`verify-export` is completely read-only and takes no `-config`, database, or lock, so it can run on any host or beside a
running `serve`. Exit `0`: `export ok: <N> file(s), scope <scope>, ledger_seq <seq>`. Exit `1`: unreadable package or
one or more `FAIL` lines reported. Exit `2`: wrong arguments.

## Importing a network export (GOV-022)

`circula import-network` verifies a `full` JSON export package (`.zip` archive or unpacked directory: manifest, SHA-256
checksums, ledger reconciliation, and audit hash chain) and atomically imports it into an empty target network in the
configured database:

```sh
# 1. dry-run verification (no database or lock required; safe while serve runs)
circula import-network -archive /path/to/full-export.zip -verify-only [-json]

# 2. stop serve, then import atomically into the target database
circula import-network -config /etc/circula/circula.json -archive /path/to/full-export.zip \
  [-network-slug SLUG] [-network-name "Display Name"] [-operator "<your name>"] [-json]
```

- `-archive` is required. `-network-slug` defaults to the slug derived from the export; `-network-name` defaults to the
  effective slug; `-operator` records platform audit attribution; `-json` prints structured JSON output.
- Verification always runs completely before any lock or database is touched. In import mode, the command acquires
  `<database>.lock` (stop `serve` first), commits all-or-nothing into an empty target network, and runs an independent
  read-only post-commit `VerifyLedger` check.
- Exit codes: `0` verified/imported and post-commit ledger check passed, `1` verification or import failure (database
  unchanged on pre-commit failure), `2` invalid flags/config, `3` post-commit ledger verification failed.

## Incident contacts and severity

The incident procedure is [incident-response.md](incident-response.md) (SEC-030): severity levels, roles, detection,
containment, evidence, notification, recovery and review. Its levels apply to incidents and support requests alike
(OPS-030):

- `critical`: ledger integrity or security at risk, or the instance down. Page the on-duty platform operator.
- `high`: one network cannot post, or a safeguard (backups, disk, throttling) is degraded.
- `normal`: other faults and support requests.

The response targets there are recommendations, not service levels, until the platform operator approves them
(DEC-022). Contacts and the people holding each role are recorded outside this repository. Each alert in
[monitoring.md](monitoring.md#alerts-ops-015) names its level.

## Restore credentials (2026-11-16)

A successful restore invalidates restored web sessions, API tokens and pending MFA login challenges,
and closes restored break-glass sessions before the staged database replaces the live file. Users
must sign in again and recreate integrations' API tokens. If invalidation or verification fails,
the existing database is left in place and restore reports failure. The original backup is unchanged.

Passwords, MFA enrollment/recovery secrets and memberships still return to the backup's state.
Reconcile changes made since that snapshot during the existing post-restore recovery procedure.
