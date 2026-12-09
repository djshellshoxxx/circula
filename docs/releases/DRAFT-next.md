# Circula (next) - DRAFT release notes, not a release

Draft text only. No tag or release has been created. Copy to `docs/releases/vX.Y.Z.md` when the owner chooses a version.

## Breaking changes
- Restore refuses a backup it cannot authenticate (no `backup-key`) unless `-allow-unsigned` is given.
- Raw backup encryption keys use the explicit format `circula-backup-key-v1:<base64>`; any other value is a passphrase
  (Argon2id). Unprefixed keys from earlier releases still open their old backups.
- A `backup-encryption-key-file` inside `backup-dir` is refused.
- Secure deployments use `__Host-circula_session` and `__Host-cm_csrf`; people are signed out once after upgrade.
- Sign-in lock is capped at 15 minutes (no doubling to 24 h) and is keyed by login and client address.

## Schema changes
- See `docs/ops/upgrade.md`; take a backup first (the service does so before migrating a populated database).

## Configuration changes
- New: `db-synchronous` (`normal` default, `full` opt-in). Changed: `backup-require-encryption` (default `auto` enforces
  encryption whenever a key is configured [SA2-11] and preserves keyless plaintext backups with a warning pending the
  open owner choice; set `true` for fail-closed refusal without a key),
  `backup-encryption-key` (raw keys carry `circula-backup-key-v1:`; secrets are trimmed before the length check; must
  differ from `backup-key` after normalisation; key file not inside `backup-dir`). The systemd unit loads the key as the
  credential `backup-encryption-key` from `/etc/circula/backup-encryption-key`; `deploy/compose.yaml` needs
  `CIRCULA_BACKUP_ENCRYPTION_KEY_HOST_FILE`.

## Security fixes
- SEC-028 backup encryption review: explicit raw-key format (a base64-shaped passphrase is no longer mistaken for a raw
  key), restore staging file swept at start-up and removed on failure, key file kept out of `backup-dir`, cipher name
  checked on restore, encrypt writer reports its first error on a second close, explicit `backup-require-encryption=true`
  fail-closed enforcement across `serve`, `backup`, `migrate` and `restore`.
- SA2-10, 11, 13, 14, 15, 16, 17, 18, 19, 20 (see `docs/audit/SECURITY-AUDIT-2.md`), degenerate Argon2 parameter guard, accessibility fixes, third-round audit `docs/audit/SECURITY-AUDIT-3.md`.

## Required operator actions
- Recommended: create a backup encryption key (`umask 077; circula keygen > /etc/circula/backup-encryption-key`),
  owned by the service user, with an escrow copy apart from the backups (set `backup-require-encryption=true` for fail-closed enforcement).
- Set `backup-key-file` if scheduled backups run; set `trusted-proxies` behind a reverse proxy; use `circula unlock` to clear a lock.

## Open owner decisions
- SEC-011 scope (`docs/specs/addenda/SEC-011-owner-decision.md`), break-glass second approver, MFA lost-device path, recovery code strength.

## Verification
- govulncheck could not reach vuln.go.dev from the build sandbox: unverified locally; CI runs it.
