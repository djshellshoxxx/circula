# MFA departure blocker: bounded native qualification

The unchanged two-path repair prepared at [d6d0d547](https://github.com/djshellshoxxx/circula/blob/d6d0d54795d66ec6279e222a13a6154475123101/reconciliation/2026-12-10-main-mfa-repair-prep/README.md) now passes focused native HTTP acceptance on Linux. This is an isolated proposal, not a product-ref publication, PR, merge, deployment, full-suite pass or formal approval.

## Behavior and exact source

An administrator whose administrative capability is denied by required MFA receives the existing reachable /account/security/mfa/enrol next action from the last-administrator departure blocker. Administrators with effective capability retain /n/<slug>/admin/members. The HTTP regression follows the actual rendered link to the password-prompt enrolment page and confirms admin-members remains forbidden afterward. It does not perform enrolment, grant capability or change MFA, departure, service, schema, routes, policy or ledger rules.

Baseline real HEAD 34d84068dde5e1b831eddbf4f52243cbcb4f46f2, tree ab788a6f2799d77767ccaa3b65004a6bf3c84ea5. Native private-index strict composition:
- RED base plus the new test: 0cc64d606314d0165cfda023865871e9b10a63da.
- GREEN exact reviewed render.go plus same test: d27534119fbcdc5fd7c3a051aebe009d03dcf0ec.
- Original source proposal 41fb40a1719ed0d9289236dc06d33be0bf5fcd44, sole parent baseline34d, has that GREEN content tree. No new product ref was created.

Frozen render.go 14283B SHA256 2f4470c4c176f6a6155b8ed4e6f7fa296e15b1e14d52184a08317badaaf98f4b; test1933B SHA256 3f9f4308e0af608937f459953f96b51b717ab38e89e070c6e4b410064d011bba. Complete postimages and patch remain durable in source preparation; this attempt changed neither.

## Actual execution

One local controller session68736 exited0. NEW controller e66fd37776ab91b6363c5db7ce41c9778c5e9e07ce8a664c8bc0490e1ee55dbf was independently reviewed before native execution. Nine synthetic Python parser controls passed; these are controller controls, not application tests. Prelaunch review repaired owned capture directory, strict vet streams and inherited Go configuration before any Go build.

Official Go1.26.11 Linux/amd64 CGO1, tool SHA95499375c24b610cdc9e3684cec920174ec4c4f3f66d35b4332107f0f7d3d27d, official tar SHA9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec. Full non-shallow real.git clone, correct GOMOD, GOWORKoff, isolated HOME/default checksum database, locked modules downloaded successfully. One serial build lane with GOMAXPROCS2/GOMEMLIMIT1GiB/GOGC50, -p1; runtime768MiB. Explicit compile Git selectors and -buildvcs=true; runtime Git/denylist selectors cleared, GOENVoff/GOFLAGSempty. Buildinfo checks bind compiler version/revision/modified source; binary hashes are runner-child bindings only. Binaries were deleted and not uploaded or rehashed outside the host.

| Phase | Complete web compile | Selected HTTP run | Result |
|---|---:|---:|---|
| RED normal | 71.469851s | 1.194711s | 7 named:6 pass,1 expected fail |
| GREEN normal | 5.539176s | 0.466644s | same7 pass,0 fail/skip |
| GREEN race | 92.245411s | 5.906804s | same7 pass,0 fail/skip/race warnings |

RED failed only TestDepartureAdminBlockerMFAEnrolment at the fixed assertion “MFA-gated administrator link does not lead to enrollment”. Existing blocker-link top and five subtests passed. These are seven named records (two top-level plus five subtests), not fourteen unique tests across normal/race. Exact anchored selection: ^(TestDepartureAdminBlockerMFAEnrolment|TestDepartureAndClosureBlockersRenderAsLinks)$.

Owned gofmt exit0/empty streams0.089846s and internal/web vet exit0/empty streams13.187924s. Complete normal/race compilation is not complete-suite execution. All2247 GREEN source files, original2246 baseline inventory, frozen2, SDK tool, controller and real HEAD/index/config checked within phases and final; full maps and metadata receipts preserved. Controller same-namespace final checks report twenty owned process groups absent; reviewer verified receipt/list binding, not cross-namespace liveness. Private TMP empty and binaries removed. Public command records retain hashes/byte counts, not raw test-response output. Private unlinked captures were parsed by the strict exact-name/terminal/fixed-assertion allowlist then deleted; the capsule does not claim durable raw streams or independent later raw reparsing.

## Changed capacity and earlier failure

Replacement host reported about8GiB available memory and4.39GB free HOME before launch, versus prior~1.5GiB available. This observation/review permitted one changed-capacity attempt; it is not a hardware guarantee. Cgroup memory limits/events remained unavailable. Official SDK and modules were installed fresh; prior HOME SDK/controller/original captures were absent. Initial checkout was issued before clone completion and failed to read baseline tree; after clone completed, pristine full-object checkout succeeded. This was orchestration before Go, not a semantic RED.

The [b66d7b02 failure checkpoint](https://github.com/djshellshoxxx/circula/blob/b66d7b0254d17881457e3c6689ad6cf93f095bcd/reconciliation/2026-12-10-main-mfa-native/README.md) remains historical: first RED compiler killed before any test, cause unproven; host offline before full archive. Original controller/raw files remain lost, not reconstructed as originals. This newly written/reviewed controller and new actual runtime evidence do not retroactively fill that archive gap. The old PR158 P2 reproduction was not rerun.

## Integration and limits

Main remains34d at end refresh. Actual-main run48541919611 has eight successful jobs and macOS still in progress at the qualification-phase snapshot, not an all-green resulting-main claim. External merges153/158/159 and149/150/151/152 are done; their historical failures are not relabeled. Six open PRs160/156/154/107/85/83 unchanged;193 heads paginated100+93+empty third page. Metadata only, not a refreshed semantic census;29 historical dispositions/unavailable anchors remain uncertain.

Global coordinator owner remains active/workers_finished=false; foreground issue157 source/L9/qualification owner and separately owned PR160/156 remain untouched. Only this owned recovery task is released after artifact preservation. No product branches/PRs/closures/merges/workflows/triggers/ref deletions. Original dirty workspace not edited. Protection remains UNKNOWN from prior403. SEC026/GOV021/recovery/closure-policy/fifteen future-module activation holds, UX047 partial and manual/device/external/platform/full-suite/security/formal gates remain. No held setup/test or standard e2e globalsetupstep12 ran.

Next: existing source/integration owner rechecks actual baseline, ownership and decision provenance, applies this unique qualified two-path repair once into the appropriate existing candidate preserving newer history, qualifies its actual published combination including required formal/protection/native/browser/security gates, integrates ordinarily when qualified, then separately verifies actual main. Do not repeat this completed focused qualification for status, stack old32-path aids, overwrite unrelated EN/h_gov content, infer global ownership release or seek generic merge reapproval. Keep engineering enabled with its schedule unchanged; whole Core/integration remains incomplete.

## Preserved components and review

Preparation: preparation-evidence.tar.gz26168B SHA256 2cc8d65f6c103558c174bc135242cf083c45f80daf7f0c8a15e71cae599110c2,10payload+manifest11. Runtime: native-evidence.tar.xz108524B SHA256 fb64ae5308bf50569cdd609e561c6c9289d54675d6a573b8da69a5cf4bb8b3a3,12payload+manifest13. All22payloads and both complete manifests independently verified regular/safe/unique/fullbytes/hash/current-original exact, no overlapping payload paths. The XZ exactly preserves all original local gzip members; only XZ is published, not duplicate gzip. No private raw streams, SDK/cache/database/index/binary included. Independent final review3491B SHA25649e6821828bb2f960bbdb94da38c2676193e441bb4d20de9e82467da0aaf839e approves bounded results/artifacts, not formal or merge approval. In-capsule preparation pending flags remain historical pre-execution statements; this standalone result and actual owned release supersede them.
