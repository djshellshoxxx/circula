# circula-verify

Offline verifier library and CLI for Circula artifacts: backup manifests, encrypted `CIRCBK1` backups, audit anchors, Ed25519 checkpoints (single and M-of-N quorum), hash-chained audit logs and unpacked export packages. Reports are deterministic JSON.

## Protocol coverage

Implements CPS-013, OPS-017, SEC-028, checkpoint verification and export package schema 1.

## CLI commands

- `verify-manifest`
- `verify-backup`
- `verify-anchor`
- `verify-checkpoint` (single signer, M-of-N quorum, rollback and equivocation)
- `verify-audit-chain`
- `verify-export` (unpacked directory; file digests, row counts, reconciliation and audit links)

```bash
cargo run --locked -p circula-verify -- verify-backup --file snapshot.db.enc \
  --key-file encryption.key --manifest snapshot.db.enc.manifest.json \
  --manifest-key-file signing.key --rollback-anchor trusted/circula-rollback-anchor.json
```

## Dependency

```toml
[dependencies]
circula-verify = { path = "../circula/sdk/rust/crates/circula-verify" }
```

## Features

None. The crate uses `std`.

## Trust and safety

- `#![forbid(unsafe_code)]`.
- No `unwrap()` or `expect()` in library or CLI production paths.
- Secret key files must be mode `0600` on Unix. Group or other permissions are rejected.
- Secret material is held in `SecretBytes` and is never printed.
- Digest comparisons use constant-time equality.
- Rolling back both a backup pair and its anchor together defeats the rollback check. Keep the latest anchor separate.
- The CLI limits encrypted inputs to 512 MiB and export directories to 64 files and 256 MiB.
- Export manifests are unsigned. A passing export is self-consistent, not authenticated. Audit event content hashes are not recomputed.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
