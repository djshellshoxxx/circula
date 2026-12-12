# Actual-main hosted qualification: all nine jobs passed

2026-12-12 Pacific. Scope CORE-main-native-provider-20261212, initial claim a2a346804f85ebb3fdc7ecc40321ae913dc78d7d. This isolated record preserves new provider evidence; it does not take over product integration. The coordination branch must never merge into main.

## New terminal result

[CI run49007612124](https://github.com/djshellshoxxx/circula/actions/runs/49007612124), attempt1/event schedule, reports completed SUCCESS (metadata updated18:52:37Z) on actual main `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`. All nine applicable jobs completed success: Linux race, native Mac race, native Windows normal tests, browser, lint/security, fuzz smoke, API contract/load smoke, five-target cross-build and reproducibility/local deploy smoke. This run began externally at18:04:06Z; this scope did not trigger, rerun or cancel CI.

The former current-main Mac-pending qualification gap is resolved for this exact commit by the new terminal pass. Earlier run48858266442 remains a failed historical attempt with previously recorded runner-lost-communication and unknown underlying cause. A later green run neither diagnoses nor repairs that cause and does not prove non-flakiness.

| Evidence | Actual bounded result |
|---|---|
| Mac job150738802908 | Success; full race command `go test -race -count=1 -p 2 -timeout=45m ./...`;21 package ok lines and one package with no test files |
| Windows job150738802906 | Success; full normal command `go test -count=1 -timeout=20m ./...`;21 package ok lines and one package with no test files; not Windows race acceptance |
| Linux job150738802899 | Success; traceability recorder ran full race command and reported4,035 terminal results; uploaded artifact not fetched/parsed, so this is not4,035 claimed passes or zero test skips |
| Browser job150738802868 |608 passed in the hosted Chromium Playwright suite; not manual screen-reader, physical-device, locale, Firefox/WebKit or adoption acceptance |
| Other five jobs | Success from exact-run job/step metadata; scope and small load/fuzz bounds remain those of the source workflow |

Workflow blob `b906011bda3e706ea1b3f0558cf2686af20f52f2` is bound to the main source. Its schedule context enables both native jobs. No whole applicable job is skipped. Step-level alternate-platform branches and failure-only uploads are normally skipped; these are not test passes. Nonverbose native logs do not enumerate named test skips. The Mac race command step ran18:05:19Z–18:52:18Z; aggregate step time is not evidence that any package exceeded its45m bound. Service package output reports1810.176s. No timeout, OOM or performance conclusion is inferred from these durations.

[provider.json](provider.json) preserves selected run/job/step metadata, parsed package summaries, commands, counts and limitations. Raw logs were read from the provider, not executed locally or durably archived here. No test artifact, raw/named result dataset, built binary, secret, database, private environment/proxy value or SDK was published. Summary provenance is directly linked to its exact provider run/jobs; this is not an archive of every executed assertion.

## What remains separate

This is actual-main CI qualification, not a release/deployment or comprehensive privacy/security/formal compliance sign-off. No application code changed. The [unpublished thirteen-path repair proposal](../../2026-12-12-released-repairs-combination/README.md), tree6e67e8223d61a599d4d3a39b0bc610bf635d5d3c, is a different tree. Its bounded selected normal/race/static/fuzz receipts remain valid within their own recorded source/context limits; this green main run does not qualify that unpublished combination, any future published head, or its full runtime/platform gates.

Global codex-autonomous-01a2318d-20261201 remains ACTIVE/workers_finished=false; foreground/source/L9/Windows/integration ownership remains unreconciled. An actual-main green run does not release another worker or grant integration authority. Protection remains unknown after prior403; engineering review is not required formal approval. No protections or assertions were weakened.

SEC026/GOV021/recovery/closure decisions, fifteen future-module activation/integration holds, UX047partial, manual/device/locale checks, QA040/DEC023 timing distributions and minimum-server calibration remain separate. This scope ran no local test/application/Go/compiler/browser, setup/globalstep12, SMTP or deployed target and changed no activation/default. The externally scheduled baseline workflow is observed evidence, not an authorization to start held setup. Econ stays pure/unwired, PR163unadopted; no funding/caps/weights/targets or adoption metrics approved/measured. Mail remains separately owned, unfixed and outside the preferred13.

Main and four open PRs163/107/85/83 are unchanged, four before/four after. No product branch, PR, closure, merge, deletion, release or CI trigger was created. The196-head paginated metadata inventory is not all-branch semantic qualification;29 inherited historical dispositions/unavailable anchors remain uncertain. Completed external integrations remain completed; no closed source/native/static/fuzz proof was rerun.

Next: the recorded source/integration owner reconciles ownership and newer source, applies the preferred single13-path patch once in an appropriate existing candidate, refreshes inventory/HANDOFF/TODO, qualifies that exact published combination and applicable gates/reviews/protections, merges normally under serialization and verifies resulting main separately. Current-main Mac qualification is no longer an active pending item for29a; future candidate native qualification remains required. Preserve source refs and policy holds. Core remains unfinished.
