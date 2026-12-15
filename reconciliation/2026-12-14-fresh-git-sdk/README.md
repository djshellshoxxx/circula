# Fresh Git/SDK preparation — blocked admission, 2026-12-14 Pacific

This run repaired a per-process Git trust configuration and prepared a reviewed setup controller. The setup itself did NOT pass. No checkout, SDK download, module preparation, build or product test occurred.

## Verified access change

A bounded default-trust Git ls-remote probe exited128 with a self-signed-certificate-chain error. A materially changed probe used the CURRENT process SSL_CERT_FILE certificate bundle as per-process GIT_SSL_CAINFO, first accepted by ssl.create_default_context. Git HTTPS verification remained enabled; no global config, token discovery, direct fallback or stale private environment read. That probe exited0/empty stderr and returned main29a2a2714bf426e642245fa445b905baaa4a36a9. Configuration values were not printed or persisted. This verifies that one access attempt, not permanent network/credential readiness.

## Actual setup result

Reviewed prepare.py SHA256 8845ed97c3b9e072d3924856c6f11557eee49b67ba00a83bc247675bb37c5cde, 6,897 bytes. Independent prelaunch review caught the official tar root-directory name normalization case and root fixed it BEFORE execution; this was a source review/synthetic stdlib check, not SDK execution.

Root observed controller exit1 at the FIRST run('clone')->admit assertion, before Popen. Zero controller children started; raw directory empty, no receipts, checkout or SDK. No archive/manifest HTTP request or extraction occurred. No unchanged retry or reduced floor was used.

Admission requires at least1GiB disk AND3.5GiB host MemAvailable. The exact rejected resource sample was not retained, so the precise failing value is unproven. AFTER failure, disk free9,241,858,048B and host MemAvailable1,648,631,808B were observed. Those are later shared-host snapshots, not the rejected sample. Resource admission blocked setup; this is not a Go/compiler/product defect. Cause/duration/recovery of host pressure is unknown; no claim of permanent Core exhaustion.

Original checkout fdb29140fc200d402de74d61cdc5d449362e4ac4 HEAD, measured index/status and seven dirty-file hashes matched before/after; guards.json is true. This is a measured baseline after earlier metadata reads, not a pre-first-status/whole-clean-tree/whole-host proof. Full original manifests remain local, currently0600/excluded. Controller/source directories and evidence retained, no cleanup.

The controller's intended official Go1.26.12 archive download, hash checks, safe extraction, actual go version/GOMOD and source binding are UNEXECUTED. Do not treat code discovery/prelaunch review as readiness. No SDK/source/dependency/module/runtime/VCS-stamped product acceptance established. Future setup needs fresh owned scope, resource headroom and a NEW output directory/controller plan (raw.mkdir intentionally rejects reuse); preserve this failure. Improve rejection-receipt capture before another attempt. Native guards remain unchanged. Shared-host/cgroup-unknown/sampling/scanning/process-namespace/uncatchable-loss limitations apply to the plan, not evidence of process cleanup for children that never started.

## Coordination

Owned CORE-fresh-git-sdk-binding-20261214 claim3f079278fb23e7f24b038d0bee6c352965d95cc8(parent723a1e44c5e254865f9e9951a44ddb488ca85a8c). Only owned task/evidence is published/released; coordinator never merges into main. No product/source/CPS branch mutation, PR/comment, CI trigger, merge, deployment or activation.

Main29a and older PR163/107/85/83 unchanged. Separatelyowned draft167 now47820239edaa94a0418e03a3a6ae90ac0de3ed59: NEWbudget model/schema/adapter/harness/registry changes (7delta paths), independently owned and not executed here. Owner-reported Go1.23.2 temporary-module budget differential remains its original bounded evidence, not requiredGo1.26.12 repo proof. Release invalid-prestate asymmetry is documented source recovery, not authorization to change policy. Existing CPS owner retains all implementation; no takeover. Five open PRs/197metadataheads100+97+0, no productbranches/PRs/closures/merges created here; no all-branch semantic audit. Active-CI status query failed this inventory, queued returned0; active status UNKNOWN, no inferred passes or foreign-worker termination.

GLOBAL codex-autonomous-01a2318d-20261201 ACTIVE/workers_finished=false/issue157same2comments/no ownership release. All substantive holds and source ownership remain. Earlier diagram qualification at723a1e44 and preparedCore24 at814b82ed stay CLOSED/originalbounds; not rerun/transferred. Coreunfinished, no generic merge-permission request. Review.md records the independent bounded review.
