# circula-verify

Offline verifier library and CLI for Circula artifacts: backup manifests, encrypted `CIRCBK1` backups, audit anchors, Ed25519 checkpoints (single and M-of-N quorum) and hash-chained audit logs. Reports are deterministic JSON.

## Protocol coverage

Implements CPS-013, OPS-017, SEC-028 and checkpoint verification.

## CLI commands

- `verify-manifest`
- `verify-backup`
- `verify-anchor`
- `verify-checkpoint` (single signer, M-of-N quorum, rollback and equivocation)
- `verify-audit-chain`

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
- The CLI limits encrypted inputs to 512 MiB.

## Minimum Rust version

Rust 1.85.

## License

AGPL-3.0-only.
