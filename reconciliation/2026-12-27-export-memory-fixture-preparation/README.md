# Export memory fixture: isolated source repair preparation

Status: SOURCE AID ONLY — Go/native/format/compile/runtime UNEXECUTED. No product checkout/ref/PR/adoption, CI rerun, workflow/profile, activation, deployment, or source/integration authority transfer. Global source/integration owner remains ACTIVE/xSyncUNRECONCILED. All holds remain.

The latest existing actual-main CI run52093015560 remains failed on exact main92e00eb4d805d62d62c84956b86c43b3b71a4350. Historical original MacIntel race evidence identified TestExportStreamsWithBoundedMemory returning503 instead of201 after33.50seconds, with application duration_limit30033ms. This round freshly read status and source, not a new runtime reproduction or a diagnosis of underlying slowness. Private original request/log bodies are not republished.

## Prepared change

[fixture.patch](writer/fixture.patch) changes one test setup expression in internal/api/export_memory_test.go: use existing testutil.NewEnvConfig and set only cfg.ExportMaxDuration=2*time.Minute. It adds an explanatory comment. NewEnvWith already delegates to the same NewEnvConfig helper with nil config hook, so store wrapper, fake clock, deterministic IDs, cheap test password parameters, cleanup and service construction remain the same. No helper or production source is edited.

The budget is finite and fixture-local;120seconds is a proposed test budget, not measured sufficient on Macrace and not an approved product performance threshold. Production DefaultExportMaxDuration remains30seconds and other fixtures retain their settings. The150000-row fixture, deterministic synthetic data, peakHeap sampler, 201 response requirement, minimum archive-size premise, 200 download status, byte count, SHA256, buffered MemSink positive control and structural live-heap limits are unchanged byte-for-byte outside this setup hunk. Failure remains a failure; no skip/retry/assertion removal/negative duration or unlimited timeout.

The existing unchanged service TestFR095ExportDurationLimitFailsHonestly blocks until the configured10ms context deadline, then asserts ErrExportTimedOut, retryable CodeUnavailable, no manifest and duration_limit observability. The existing API TestFR095APIExportSizeAndDurationBounds/duration_limit separately asserts503/unavailable, Retry-After, exact minimal disclosure, no retained spool/export/bytes/running slot, and privacy-safe duration log. Source presence is not a fresh runtime pass. These tests must qualify together with the memory fixture.

## Preimages and composition

Main file blob2b6bb913b31c2141d50945a6f21fbcbceb68e4e9/SHA3771c80ff4896133e4fe5e929e6977745b4e7c59b2daa89d81ade58e9944d9e4. Prepared file blob40e47a3434f8cac7f29ca89defdaefebd817d190/SHA3a9a110fea8aa38b37ca8168c9e3a01b67046e67ac2f57ce3f5579cb347fcba2; patch SHAcbdf89083c8135484b9dc92d9484426c928226946044f23b3f04a864d5c277b6. Standard Git blob encoding is computed in Python, not a native Git checkout/build.

[composition-preimage.json](composition-preimage.json) binds the same old file bytes/mode/blob in main and prior selected tree711dadb7c09af8cb98a7990173c243b922cebc7c, using the retained original Mac artifact17981502358 full candidate map. No new combined tree or source adoption is produced. Applying this aid creates different content; old selected Linux/Windows/Mac711 acceptance does not qualify it. Actual owner must refresh all heads/preimages/newer work, compose once, and check/regenerate TRACE only as needed on the full intended source. Do not apply an old full tree onto main or stack alternatives.

[writer/preservation.json](writer/preservation.json) records exact inverse preservation and unexecuted acceptance requirements. Independent source/preservation review is recorded under reviewer/. Python3.12.16stdlib ready; no additional Python libraries needed. No local Go/SDK/Node/browser/wrapper/native probing/execution and no Actions runs/reruns/cancellation.

## Required acceptance before integration

Actual owner must run strict gofmt/compile with correct GOMOD/GitDir/WorkTree/Index and VCS stamping on the final intended source, then native MacIntelGo1.26.12CGO1 race memory test plus API/service bounds tests, with original logs/IDs/source/tree/environment preserved. The memory test must finish201 and retain all original size/digest/heap/buffer assertions; no inference from this source check. Full current required CI/native-platform/formal/protection checks and ordinary serialized expected-head guarded merge plus separate actual-main checks remain. This source aid is not a CI repair pass or a replacement for formal approval.

Prior completed platform scope remains frozen at [Mac711 checkpoint](https://github.com/djshellshoxxx/circula/blob/10f66eac489ba4fbe054f3c722b49d74d01f96ba/reconciliation/2026-12-27-backup216-main-combination-macos/README.md). No old closed profiles were edited or rerun. Scope here is the new isolated reconciliation namespace only; previous own writers were explicitly finished/released before claim, new namespace absent, and no active fixture-preparation record existed. Global ownership was not recovered or transferred.

Fresh census266metadata heads100+100+66+0 and35openPR+empty2; broad semantics incomplete/29inheriteduncertain. Final targeted refresh is not another full semantic census. Prior protection403UNKNOWN not retried; no formal approval or paid retry inferred. No own product branches/refs/PRchanges/closures/merges/activation/deploy. SEC026/GOV021/reviewer-recovery/audit-conflict/177defaults/15futuremodules/SDK-econ-governance-AG/CPS/practicalmail/privacy holds remain. Coreunfinished/UX047partial. Preserve all originals; public source/hash commitments are not lostRAW reconstruction.
