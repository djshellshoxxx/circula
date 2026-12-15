# PR163 vulnerability-gate diagnosis and isolated repair aid

Newly accessible dedicated workflow-log tooling recovered job149936534150 from pull_request run48771507921 attempt1. The earlier generic fetch could not retrieve its detail; this is a changed access path, not an unchanged failing probe retry. The completed job's lint step passed. The failing step was govulncheck, reporting **3 called, 3 not-called, 0 waivers: FAIL** on Go1.26.11.

| Called finding reported by that scan | Reported fixed version |
| --- | --- |
| GO-2026-7037 | Go1.26.12 |
| GO-2026-7039 | Go1.26.12 |
| GO-2026-7052 | Go1.26.12 |

The run identifies PR head `67900e8a81454b74a8becabc88406aaab08da251`. Its checkout log shows the synthetic merge of that head into base0040d0334a0ce9e7868c4c3214ada044534936cb, and actual go1.26.11/linux-amd64. This is historical CI evidence in that merge context, not a fresh scanner run. No exploit or vulnerability reproduction was performed. Safe exact excerpts and step summaries are included; the full decoded log is private0600 and committed here only by its hash/length.

The exact PR go.mod requests1.26.11. Its workflow uses go-version-file:go.mod. Current main29a2a2714bf426e642245fa445b905baaa4a36a9 already requests1.26.12, and also updates x/crypto0.59.0 to0.60.0. Therefore the preferred integration path is for the existing owner to refresh PR163 normally from actual main, preserving newer code, dependencies and history, then qualify that exact combination. This record does not authorize adoption of PR163's draft economic designs or take its owner/integration authority.

## Minimal optional aid

toolchain.patch changes **only** the Go directive from1.26.11 to1.26.12. All dependency bytes remain unchanged, including x/crypto0.59.0. It is not a full-main refresh. Use it only if the owner needs the isolated toolchain repair before composition; never stack it after a main refresh or another equivalent upgrade.

Reviewable unreferenced source commit: [8aa77e3c18feaa93cbf1201652a3f3d995ab691a](https://github.com/djshellshoxxx/circula/commit/8aa77e3c18feaa93cbf1201652a3f3d995ab691a), sole parent67900e8a81454b74a8becabc88406aaab08da251, tree68968c444615424983226ce485a5fc7b739f1735. Exact changed path:go.mod; postimage blob a671b9d08a54b33ad9b06142f8308a622194c78a. Independent reconstruction of the complete base/new Merkle tree matched the API tree; full postimage readback, sole parent and exact path set verified. This work updated no ref to point to this proposal and made no PR/CI update. Do not merge this source commit into main: it has PR163 ancestry. It is an aid for the existing candidate owner, not feature adoption.

Before applying, reconcile actual ownership/newer candidate work and verify the intended exact head plus full go.mod preimage blob9ac11159d506ad71d611a1eefc1e15d066be2993. If either moved, compare/recompose rather than blindly applying. go.mod.before/after and the patch make the result concrete and reviewable.

Four controlled Git-only operations passed in an owned minimal fixture: init with empty template, apply --check, apply, and expected reapply --check exit1. The first three exited0; exact postimage and unchanged second-attempt bytes were verified. Five frozen input/controller hashes stayed unchanged. This fixture is not a full repository checkout, GOMOD/import binding, Go build, dependency verification, security scan or candidate CI qualification. No assertions, waivers or scanner policy were weakened.

The Git proof used explicit own GIT_DIR/GIT_WORK_TREE/GIT_INDEX_FILE, optional locks disabled, empty templates and no global/system config. Resource admission retained1GiB disk/3.5GiB host memory, sampled abort floors512MiB/2GiB and30s per command. Normal/exception paths kill a still-running process group and reap the child; process-group absence and cleanup on uncatchable/controller termination are not guaranteed. No hard memory limit is claimed. Observations are not future admission guarantees.

Independent source/prelaunch/actual review checks raw CI, workflow/source binding, the one-line repair and Git proof. Private full log and eight proof raw files are retained locally and excluded; local actual review is not durable raw reparse or formal approval. No Go/compiler/native vulnerability scan, hosted rerun, product-ref/PR change, merge, deployment or activation occurred. A new unreferenced source proposal and coordinator evidence were created.

The repair targets the reported old-standard-library cause; **no fresh govulncheck pass or whole-candidate acceptance is established**. The three non-called warnings remain governed by existing policy; they were not waived or relabelled as fixed. Required exact published combination checks, live vulnerability database evaluation, formal/protection/native/platform gates and separate resulting-main checks remain. Existing Core ownership, unpublished xSync work and policy/activation holds are unchanged.
