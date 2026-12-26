# OPS-217 complete composed repair aid

This isolated, unapplied repair aid is pinned to PR217 head `3cf876c014c01e33fabee83490677ed7951fe46a`, tree `7568f5f2631451a041a934134a05055b2e80024e`. The complete candidate consists of six repository paths: four production files and two additive test files. The source owner's PR and cached source are unchanged.

| Payload | Repository destination | Composition |
| --- | --- | --- |
| `db_check.go` | `cmd/circula/db_check.go` | Prior snapshot repair, retained verbatim |
| `diag_report.go` | `cmd/circula/diag_report.go` | Prior diagnostic privacy repair, retained verbatim |
| `snapshot_regression_test.go` | `cmd/circula/zz_snapshot217_regression_test.go` | Prior regression overlay, retained verbatim |
| `diag_privacy_regression_test.go` | `cmd/circula/zz_diag_privacy_regression_test.go` | Prior regression overlay, retained verbatim |
| `refusal.go` | `internal/web/refusal.go` | Two field labels and two contextual corrections added |
| `en.json` | `internal/web/messages/en.json` | Four catalogue entries added |

## Preserved production repairs and tests

The snapshot repair confines `snapshotReadOnlyForCheck` to `openReadOnly` plus `vacuumInto`, closes the read-only handle, returns contextual errors, and scrubs a failed snapshot destination with the existing `secureRemoveDB`. The existing caller's private, absent destination precondition remains applicable. Its surrounding source remains unchanged from the pinned source.

The diagnostic repair adds the existing `sanitizePathsInString` treatment to each nested `sto.Backups.Items[i].ManifestError`, using the unchanged `sensitivePaths` list. It retains malformed-JSON and unsupported-format diagnostic categories, inventory names, and the configured-secret fail-closed gate. Its surrounding source remains unchanged from the pinned source.

Both additive regression files are identical to the prior composed aid, including every test name, fixture, assertion, and configured-secret refusal check. The original `internal/web/ux021_refusal_test.go` is not edited or replaced: its existing field-coverage guard and assertions are preserved verbatim. No new web test is necessary for the two missing labels because that guard already discovers the service fields and checks their labels and corrections; the existing catalogue format checks remain applicable.

## New label and correction additions

`OperatorExport` can return `domain.Invalid("network", "required")` and `domain.Invalid("sink", "required")`. Those service field identifiers remain unchanged. `fieldLabels` now names them through `messages.Text("validation.label.network")` and `messages.Text("validation.label.sink")`. The existing `choiceFixes` map supplies contextual guidance through the same catalogue architecture.

| Catalogue key | English text |
| --- | --- |
| `validation.label.network` | Network |
| `validation.label.sink` | Export destination |
| `validation.choice.network` | Choose the network to export and try again. |
| `validation.choice.sink` | Choose where to save the export and try again. |

A missing network therefore receives `Network: required. Choose the network to export and try again.` A missing sink receives `Export destination: required. Choose where to save the export and try again.` No service business rule, export scope, authentication check, authorization check, permission, break-glass session requirement, policy, or export destination behavior changes. `internal/service/operator_export.go` is read-only reference material and is not part of the replacement payload.

Only four map entries are added to `refusal.go`. Only the four listed catalogue keys are added to `en.json`; all existing catalogue entries, values, formatting, and relative order are preserved. No refusal implementation, fallback behavior, machine-choice pattern, or existing assertion changes.

## Static verification and execution bounds

Byte comparisons confirm that all four prior payloads are retained verbatim from `circula-ops217-combined-repair-20261226`. Removing exactly the newly added entries restores the cached `refusal.go` and `en.json` bytes exactly. JSON parsing confirms four new keys only, identical values for every pre-existing key, and identical order among all pre-existing keys. The newly added strings have no format placeholders.

This writer performed source inspection and standard-library byte/JSON checks only. No Go command, native compilation or test, formatter, dependency installation, source PR edit, commit, deployment, or publication was performed. Static checks are not native test pass evidence. Runtime acceptance for the complete six-path candidate must exercise the original field-coverage guard and catalogue checks along with the preserved snapshot, diagnostic privacy, and configured-secret refusal regressions.

## Payload SHA-256 identities

| Payload | SHA-256 |
| --- | --- |
| `db_check.go` | `f57421f35ee47fd079e6b7697c00c7973b4e1fa029ab3280581c41b298bd14cd` |
| `diag_report.go` | `8498bd963d95337525611e9245bc0252bf4e7c66b72eb70fd71392ef5699b801` |
| `snapshot_regression_test.go` | `96aae69bf11caa9c2f827c996f6b7e80964049554b679f2806f7295049689720` |
| `diag_privacy_regression_test.go` | `e80f58889182c535b7124258701a1aa40b3c2f664d05771cb5b92e05e596156a` |
| `refusal.go` | `8d60b3608aafb9cba84e55e1fbb44d9d58709d507a17c46fcd22cd46ebe22b1e` |
| `en.json` | `c2d34fe2831f34c305bf67f8603dfbf42e44bc33eb2dc5eaf7417c2474de4d3f` |

The cached label baselines have SHA-256 `9a1085155f66be410b4b60173b4ca3d74f467eaa22c5efd7c94e1e210c31198e` (`refusal.go`) and `a36c5d3dccfb00c6c83c7d49079295e52f6339991973ef45f6b9456d6007e80f` (`en.json`). The read-only service and guard references have SHA-256 `60a426b8e30358c25288a49bbe32cb48738afc445367524630a7544df306a34a` (`operator_export.go`) and `b465916a526382353e9b2db95cfc713a80f8b9f2d2b69cc432cd0f9840d6b97c` (`ux021_refusal_test.go`).

V1run51931077253/job160560013590/artifact17905032762 FAILED_SOURCE_HYGIENE, notpass:11commands0 thenstrictgofmtoutputguardrejectsrefusal.go. NoGo tests/candidatecommit. V1ZIP/log/RAW/inputs/v1-executed snapshots preserved. V2changesONLYtwochoiceFixesalignmentspaces; controller/workflow/testscopes/guardsunchanged. Newsourcequalification NOTActionsrerun.
