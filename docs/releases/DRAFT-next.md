# Circula (next) - DRAFT release notes, not a release

Draft text only. No tag or release has been created. Copy to `docs/releases/vX.Y.Z.md` when the owner chooses a version.

## Breaking changes
- Restore refuses a backup it cannot authenticate (no `backup-key`) unless `-allow-unsigned` is given.
- `backup-require-encryption` now defaults to `true`. Without a `backup-encryption-key` the configuration does not load, so
  `serve` and every other command refuse to start (SEC-028, owner decision 2026-12-16).
- Backups are no longer written in plaintext by default. Plaintext requires `backup-require-encryption=false` and
  `backup-allow-plaintext-synthetic=true`, for synthetic development and testing data only.
- `restore` refuses a plaintext backup while a key is configured, unless `-allow-plaintext-legacy-restore` is given.
- Secure deployments use `__Host-circula_session` and `__Host-cm_csrf`; people are signed out once after upgrade.
- Sign-in lock is capped at 15 minutes (no doubling to 24 h) and is keyed by login and client address.

## Schema changes
- See `docs/ops/upgrade.md`; take a backup first (the service does so before migrating a populated database).

## Configuration changes
- New: `db-synchronous` (`normal` default, `full` opt-in), `backup-allow-plaintext-synthetic` (default `false`).
  Changed: `backup-require-encryption` (default `true`; keyless configuration fails to load). New restore flag
  `-allow-plaintext-legacy-restore`.

## Security fixes
- SA2-10, 11, 13, 14, 15, 16, 17, 18, 19, 20 (see `docs/audit/SECURITY-AUDIT-2.md`), degenerate Argon2 parameter guard, accessibility fixes, third-round audit `docs/audit/SECURITY-AUDIT-3.md`.

## Required operator actions
- **Configure `backup-encryption-key-file` (or `backup-encryption-key`) before upgrading, or the server will not start.** Create
  the key with `circula keygen`, store it 0600 on the host that takes backups, apart from the backup storage, and keep it for
  as long as old backups are kept (see `docs/ops/backup-restore.md`).
- `backup-allow-plaintext-synthetic=true` (with `backup-require-encryption=false`) is for development and test databases
  holding synthetic data only. Never set it on a deployment with member data.
- To restore an old plaintext backup while a key is configured, run `restore -allow-plaintext-legacy-restore`; the warning and
  the restore record show it was used. Re-take the backup with the key afterwards.
- Set `backup-key-file` if scheduled backups run; set `trusted-proxies` behind a reverse proxy; use `circula unlock` to clear a lock.

## Open owner decisions
- SEC-011 scope (`docs/specs/addenda/SEC-011-owner-decision.md`), break-glass second approver, MFA lost-device path, recovery code strength.

## Verification
- govulncheck could not reach vuln.go.dev from the build sandbox: unverified locally; CI runs it.
