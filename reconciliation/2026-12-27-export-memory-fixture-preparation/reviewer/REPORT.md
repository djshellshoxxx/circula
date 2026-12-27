# Independent source review — FINISHED

No blocking maintainability or correctness finding was identified in the narrowly scoped fixture patch. This is an agent source review, not formal approval, a native pass, source adoption, or authority to integrate. Only the new `reviewer/` directory was written by this reviewer.

The existing `NewEnvWith` helper delegates to `NewEnvConfig(t, wrap, nil)`. The proposed call preserves the exact store wrapper and uses the existing modifier hook before `service.New`, setting only `ExportMaxDuration` to positive, finite `2 * time.Minute`. The existing imports already include `service` and `time`; no helper or production implementation is added. The production default remains `30 * time.Second` with zero-only defaulting. The bounds implementation still applies its configured context deadline.

The two-minute value is a proposed, arbitrary, unmeasured fixture budget. Its sufficiency on MacIntel race instrumentation has not been established. It is a per-export service bound, not a total test-runtime bound: the test creates an API export and separately creates its buffered control. The historical failure supplied to this review establishes a duration refusal, not the cause of underlying slowness. Increasing this fixture budget does not establish a performance diagnosis or remove the need for native qualification.

`validate.py` independently checked all six supplied source preimages against their origin path/ref and standard Git blob encoding. It strictly applied the single-file, single-hunk patch, matched the writer candidate byte-for-byte, and reversed it to the exact original bytes. Deliberately altered preimage, deletion context, and hunk counts were all rejected. The only permitted change is the exact existing fixture setup expression plus its explanatory comment; all bytes before and after it are identical. This protects every original assertion, the 150,000 synthetic rows, the deterministic data generator, sampler, digest writer, 201 creation requirement, archive-size premise, 200 download requirement, byte/digest comparisons, buffered positive control, and structural heap limits. Explicit protected-region hashes and assertion lines are retained in `results/attempt-001.json`.

The unchanged service duration-refusal test still blocks until its configured 10ms context deadline and checks retryable unavailability, timeout identity, no manifest, and duration-limit observability. The unchanged API duration-refusal subtest still checks 503/unavailable, Retry-After, spool/export/byte/slot cleanup, and privacy-safe logging. The source checks establish preservation and presence, not runtime success.

`validate_metadata.py` preserved the reviewed README, composition metadata, and writer preservation metadata. Their hashes and source-only, unmeasured-budget, and no-acceptance-transfer language are consistent with the independent results. `validate_composition.py` then resolved the metadata check's initially pending historical-map cross-check: the retained original Mac candidate manifest hashes to `12aa342d17b4d24893c2b7c7e24cd4bdbfbc55b0de711e91cabf892dd895281e`, and its full old path entry exactly matches the supplied main preimage, including mode `100644`. This demonstrates preimage compatibility only; it produces no combined tree and transfers no prior native qualification.

All three guarded validation attempts exited successfully; their original scripts, source snapshots, result JSON, stdout, and empty stderr files are retained. The guard bytes were copied exactly from the prior Mac read-only review guard and embedded before review imports. No subprocess, fork, process exec/spawn, shell action, socket, ctypes loading, or signal delivery was used inside the validators; no forbidden action was observed. Only Python standard-library source handling was needed, so no packages were installed.

Go formatting, Go parsing/compilation, native execution, SDK/Node/browser execution, native wrappers, and local native probing were not performed. Required acceptance remains with the actual owner on the final intended composition: formatting/compilation and native MacIntel CGO1 race memory behavior, the existing API/service bounds tests, and all applicable current CI/platform/formal checks. Global source/integration ownership remains ACTIVE/xSyncUNRECONCILED; prior closed profiles remain immutable. This reviewer makes no remote writes.

| Material | Exact hash |
| --- | --- |
| Main source SHA-256 | `3771c80ff4896133e4fe5e929e6977745b4e7c59b2daa89d81ade58e9944d9e4` |
| Main Git blob | `2b6bb913b31c2141d50945a6f21fbcbceb68e4e9` |
| Candidate SHA-256 | `3a9a110fea8aa38b37ca8168c9e3a01b67046e67ac2f57ce3f5579cb347fcba2` |
| Candidate Git blob | `40e47a3434f8cac7f29ca89defdaefebd817d190` |
| Patch SHA-256 | `cbdf89083c8135484b9dc92d9484426c928226946044f23b3f04a864d5c277b6` |
| Reviewed README SHA-256 | `912d06cb6327e90274355dadd900dca87fa450a122c8f7319e9cd30b75a46729` |
| Reviewed composition SHA-256 | `eac03b07b4fe636d5cbec13f4e080a326812edc9c4347d4da79452640f348982` |

The reviewed main baseline is `92e00eb4d805d62d62c84956b86c43b3b71a4350`. The complete reviewer file inventory is recorded in `MANIFEST.sha256.json`.
