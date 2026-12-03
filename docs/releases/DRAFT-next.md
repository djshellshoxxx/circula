# Circula (next) - DRAFT release notes, not a release

Draft text only. No tag or release has been created. Copy to `docs/releases/vX.Y.Z.md` when the owner chooses a version.

## Breaking changes
- Restore refuses a backup it cannot authenticate (no `backup-key`) unless `-allow-unsigned` is given.
- Backups are encrypted by default (SEC-028): `backup-require-encryption` defaults to `true`, and `serve`, `backup` and
  `migrate` refuse to run without `backup-encryption-key`. Opt out explicitly with `backup-require-encryption=false`.
  `auto` is a deprecated alias for `true`. Restoring a plaintext backup needs the opt-out on that command.
- Raw backup encryption keys use the explicit format `circula-backup-key-v1:<base64>`; any other value is a passphrase
  (Argon2id). Unprefixed keys from earlier releases still open their old backups.
- A `backup-encryption-key-file` inside `backup-dir` is refused.
- Secure deployments use `__Host-circula_session` and `__Host-cm_csrf`; people are signed out once after upgrade.
- Sign-in lock is capped at 15 minutes (no doubling to 24 h) and is keyed by login and client address.

## Schema changes
- See `docs/ops/upgrade.md`; take a backup first (the service does so before migrating a populated database).

## Configuration changes
- New: `db-synchronous` (`normal` default, `full` opt-in). Changed: `backup-require-encryption` (default `true`; `auto` means `true`),
  `backup-encryption-key` (raw keys carry `circula-backup-key-v1:`; secrets are trimmed before the length check; must
  differ from `backup-key` after normalisation; key file not inside `backup-dir`). The systemd unit loads the key as the
  credential `backup-encryption-key` from `/etc/circula/backup-encryption-key`; `deploy/compose.yaml` needs
  `CIRCULA_BACKUP_ENCRYPTION_KEY_HOST_FILE`.

## Security fixes
- SEC-028 backup encryption review: default-on encryption, explicit raw-key format (a base64-shaped passphrase is no
  longer mistaken for a raw key), restore staging file swept at start-up and removed on failure, key file kept out of
  `backup-dir`, cipher name checked on restore, encrypt writer reports its first error on a second close.
- SA2-10, 11, 13, 14, 15, 16, 17, 18, 19, 20 (see `docs/audit/SECURITY-AUDIT-2.md`), degenerate Argon2 parameter guard, accessibility fixes, third-round audit `docs/audit/SECURITY-AUDIT-3.md`.

## Required operator actions
- Create the backup encryption key before upgrading: `umask 077; circula keygen > /etc/circula/backup-encryption-key`,
  owned by the service user, with an escrow copy apart from the backups; or set `backup-require-encryption=false`.
- Set `backup-key-file` if scheduled backups run; set `trusted-proxies` behind a reverse proxy; use `circula unlock` to clear a lock.

## Open owner decisions
- SEC-011 scope (`docs/specs/addenda/SEC-011-owner-decision.md`), break-glass second approver, MFA lost-device path, recovery code strength.

## Verification
- govulncheck could not reach vuln.go.dev from the build sandbox: unverified locally; CI runs it.
