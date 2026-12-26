# PR217 diagnostic privacy regression overlay

This additive `package main` test file targets PR217 head `3cf876c014c01e33fabee83490677ed7951fe46a`, tree `7568f5f2631451a041a934134a05055b2e80024e`. Place the overlay in that checkout's `cmd/circula` package for qualification. Source inspection used the pinned cached files under `circula-ops217-review-20261225/source`; this document makes no claim that the tests have run.

The two privacy negatives create a recognized backup name with `backupFileName`, a regular synthetic payload, and an existing sidecar manifest below the distinctive `ops217-private-parent-canary/operator-home/backups` directory. The malformed case uses `{"format":`; the unsupported case uses `{"format":-217}`. Both call the real `buildDiagReport`, which calls `runStorageReport` and `inspectBackupInventory`, then call `emitDiagReport` for stdout JSON and an actual new output file. They do not inject a report structure, initialize a database, use existing database helpers, run a server, or consult process configuration.

The intentionally missing database takes the supported bounded diagnostic path. Tests require that missing-database diagnostic, a readable one-item inventory, the existing manifest flag, the correct manifest error category, valid emitted JSON, identical stdout/file JSON, and private output permissions on non-Windows systems. Both output routes finish before privacy checks run. This prevents an earlier unrelated failure from masquerading as the expected privacy regression. The marker is plain ASCII and detects the distinctive private prefix even if a platform JSON-escapes path separators.

The positive gate control obtains its report through the same inventory/build path. It configures the recognized backup basename as `SetupSecret`, ensuring a real inventory field contains a configured secret without report mutation. Both emit routes must return the configured-secret category, echo no secret, write no stdout, and leave the output target absent.

| Top-level test | Expected exact-head terminal result | Required evidence |
| --- | --- | --- |
| `TestOPS217DiagMalformedManifestPrivacyStdoutAndFile` | RED only at privacy assertions | `OPS217_SETUP_AND_EMISSION_OK case=malformed-json destinations=stdout,file diagnostic-retained=true`, followed by `OPS217_PRIVACY_LEAK case=malformed-json destination=stdout private parent marker retained` and the corresponding `destination=file` marker |
| `TestOPS217DiagUnsupportedManifestPrivacyStdoutAndFile` | RED only at privacy assertions | `OPS217_SETUP_AND_EMISSION_OK case=unsupported-format destinations=stdout,file diagnostic-retained=true`, followed by `OPS217_PRIVACY_LEAK case=unsupported-format destination=stdout private parent marker retained` and the corresponding `destination=file` marker |
| `TestOPS217DiagConfiguredSecretGateBeforeStdoutAndFile` | GREEN | `OPS217_GATE_OK configured-secret blocked before stdout and file creation` |

Any `OPS217_SETUP_FAILURE`, `OPS217_DIAGNOSTIC_LOST`, `OPS217_EMISSION_FAILURE`, `OPS217_GATE_SETUP_FAILURE`, or `OPS217_GATE_FAILURE` means qualification failed before the intended conclusion; do not report that as the expected privacy-only RED. An unexpected `destination=acknowledgement` privacy failure is also separate from the expected nested JSON leak and requires investigation. A repaired head should turn both privacy tests GREEN while retaining the setup/emission markers and the GREEN gate control.

Suggested bounded qualification after copying this file into the exact-head package:

```sh
go test ./cmd/circula -run '^TestOPS217Diag(MalformedManifestPrivacyStdoutAndFile|UnsupportedManifestPrivacyStdoutAndFile|ConfiguredSecretGateBeforeStdoutAndFile)$' -count=1 -v
```

The writer did not execute tests, run a formatter, install dependencies, modify cached source, change Git refs, or change PR state. Root and an independent reviewer must verify exact checkout provenance, formatting/compilation, and observed terminal results. These tests concern diagnostic bundle privacy only; they do not qualify database snapshot consistency, other platforms, PR216 composition, account/export/governance behavior, or activation/default policy changes.
