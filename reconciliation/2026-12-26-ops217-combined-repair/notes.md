# OPS-217 combined repair notes

This isolated combined repair aid is based on PR217 head `3cf876c014c01e33fabee83490677ed7951fe46a`, tree `7568f5f2631451a041a934134a05055b2e80024e`. The complete composed candidate contains two production files: `cmd/circula/db_check.go`, carrying the prior repair verbatim, and `cmd/circula/diag_report.go`, carrying the newly authored three-line fix below. It also contains two new test files, `snapshot_regression_test.go` and `diag_privacy_regression_test.go`, each retained verbatim from its prior overlay. The source owner's PR and cached source are not modified.

## Production change

The newly authored production fix is a three-line loop in `buildDiagReport`, immediately after `sto.Backups.Error` sanitization; the composed candidate also retains the prior `db_check.go` repair verbatim. The loop sanitizes each nested `sto.Backups.Items[i].ManifestError` with the existing `sanitizePathsInString` helper and the unchanged `sensitivePaths` list.

`storage_report.go` copies `readManifest` errors into `backupInventoryItem.ManifestError`. `snapshot.go` embeds the manifest path in malformed-JSON and unsupported-format errors. The loop applies the same established path-summary treatment already used for other diagnostic error fields before either output destination is serialized.

All source bytes outside those two production repairs and the two additive test overlays are preserved relative to the pinned PR217 source. Within `diag_report.go`, every byte outside the newly inserted three-line loop is preserved. That loop changes no imports, schema fields, inventory behavior, configured paths, secret lists, patterns, defaults, diagnostic categories, emission behavior, or redaction-gate logic. The existing malformed-JSON `not valid JSON` and unsupported-format `unsupported format -217` diagnostics remain available; only matching configured path text is replaced with the existing basename summary. Backup item names remain unchanged, preserving the configured-secret regression's real inventory canary and the fail-closed gate's opportunity to reject it.

## Regression and validation bounds

Both prior overlays, `snapshot_regression_test.go` and `diag_privacy_regression_test.go`, are retained byte for byte, without rewriting their assertions, fixtures, or test names. The SHA-256 of `diag_privacy_regression_test.go` is `e80f58889182c535b7124258701a1aa40b3c2f664d05771cb5b92e05e596156a`.

That overlay covers malformed and unsupported manifest diagnostics through the real inventory, report construction, stdout output, and file output paths; it also checks the configured-secret refusal before stdout and file creation. The intended repaired result is that both privacy regression tests pass for stdout and file while retaining their diagnostic categories, and that the configured-secret gate test continues to pass. Those outcomes require native execution evidence; source inspection alone is not a passing test result.

Validation performed for this repair: inspected the report builder, inventory struct and error assignment, manifest error construction, and the unchanged regression overlay; verified the exact base Git blob; checked the unified diff and byte-preserving reverse comparison. No Go command, dependency installation, native test, publication, PR edit, or deployment was performed by the repair writer.

## Source identity

The exact cached base `diag_report.go` has Git blob `f0d4b24bc4b645cb374161ac7f4bbf674f4b97ca` and SHA-256 `c7864ac431171780575d4e8e1e49a2c7421c0ee1d936d12608901e15181fc326`.
