# Current-main auth repair composition and qualification

Completed 2026-12-12. This is a **new main-based four-path proposal**, preserving the newer merged suspended-grantee regression. It supersedes the old PR156-based patch as an application aid for this baseline. The original [auth qualification](https://github.com/djshellshoxxx/circula/blob/72200276fd0ced9676140edb7bb74522ac5f8b2d/reconciliation/2026-12-10-cirfnd03-independent/README.md) remains historical evidence with its original bounds. No product ref, PR, merge or deployment was changed.

## Exact composition

Baseline main29a2a2714bf426e642245fa445b905baaa4a36a9/tree82455a3e102d3271d7f1c85d8594437aaa5a4fe6. Proposed tree **fbbfc690770d6913e4ced217f0976bc952c57ba7** was independently reconstructed with native Git, source-object review and GitHub create_tree. It is an unreferenced tree, not a published source commit.

[Complete current-main patch](main-composition.patch):7656 bytes,SHA25673aab74a8acace5a0f77634b0febd4a3d63192a43c52091e9d793df7d5e5fa8a. Full postimages are in the capsule and their public Git objects are bound by [proposal.json](proposal.json).

| Path | Proposed Git blob |
|---|---|
| internal/service/password.go | bb083c2546a23296a9d3cd1076857a68b643242c |
| internal/service/recovery.go | 8c76760e82cebdc0c9ef3bb8b58ef8fefef87843 |
| internal/service/cir_fnd_03_auth_test.go | d07ec4d1e3e4ff1dc0506cd37b35e9095fdd0e84 |
| internal/service/cir_fnd_03_expiry_race_test.go | 4ff2db84a764a6984204cbb9ba73ac0e06c92357 |

The two production hunks and expiry test match the historical repair exactly. The current-main auth test is newer than the old proposal: **only328 bytes/seven lines** are inserted at offset23992. Removing that insertion reconstructs the entire current-main preimage byte-for-byte. In particular, the newer suspended break-glass grantee regression remains identical (988 bytes,SHA2560e7c38d9e5690bac145856eb2a741952f1e9888096d7271c70af3fdec25833c2) and is included in current execution. No wholesale old-file overwrite occurred.

Behavior is unchanged from the reviewed repair: round a nonintegral Argon padding deficit upward within existing bounds; re-resolve the same explicitly chosen break-glass session after lazy expiry before credential authorization. There is no fallback to a different session, new recovery rule, role grant or economic default. The Argon remainder case models total work432 inside the existing384..448 bound, rather than368 below384. This is parameter-work acceptance, not wall-clock equality/constant-time privacy; broader Threads/parameter timing work remains separate.

## Current-combination native acceptance

Root executed a newly reviewed controller once, session24624, exit0. Current source/toolchain/dependency qualification was necessary because the main-based composition contains a newer regression and Go1.26.12/crypto0.60 context. **Historical meaningful RED was reused only as prior evidence for byte-identical production preimages; it was not rerun/reparsed or relabeled current-main RED. No old runtime pass was transferred.**

| Phase | Actual outcome |
|---|---|
| Complete service normal test binary | Compile exit0,14.697s |
| Selected nine top-level tests, normal | 22 named PASS, exit0,.878s |
| Complete service race test binary | Compile exit0,21.680s |
| Same selection, race | Same22 named PASS, exit0,21.043s |
| Owned formatting / service vet | Exit0,empty output; vet2.069s |

Each mode has **9 top-level tests+13 subtests**, with one passing package terminal. There are22 unique named identities across modes, not44 distinct tests. No skips, failures or race warnings. Selection covers both repaired behaviors, all six expiry command/session cases, the new grantee preservation regression, suspended administrator/reviewer restrictions, explicit-session/tenant isolation, ambiguous-session refusal, operator attribution and legacy-Argon controls. It excludes invitation idempotency, whose contract wording remains an owner follow-up.

The expiry fixture advances an injected clock after explicit prevalidation and delegates real Store/Tx/GovRepo operations to temporary SQLite. It checks refusal at the exact deadline, no temporary password returned, closure attempt reached, and unchanged complete rows in13 specifically sampled credential/session/throttle/notice/audit tables after rollback. This is not whole-database invariance, proof of persistent expiry closure on refusal, or an authorization-time freeze through commit.

Official Go1.26.12 Linux/amd64 CGO1, correct isolated GOMOD, default sumdb, unchanged go.mod/sum, GOWORKoff/GOENVoff/empty GOFLAGS and serial-p1/GOMAXPROCS2/GOMEMLIMIT1GiB/GOGC50 were used. Compile binds explicit Git selectors/-buildvcs=true; runtime clears Git/proxy selectors. Buildinfo identifies baseline29a/modifiedtrue and the correct normal/race setting. Both full service test binaries were deleted; recorded binary hashes are runner bindings, not later independent rehashes.

## Fixture and privacy limits

Reviewed fixtures use synthetic people, injected clock/IDs/cheap Argon and temporary SQLite. Some change dual-control thresholds/credit-limit settings as existing fixture behavior. **None enables or changes SEC-026 settings**, which stay default-off. Baseline web package initializers, imported by unselected service tests, register route closures and load embedded data; they do not create a server or activate signals. No standard e2e/global step12, SMTP adapter, deployed target or new policy adoption ran.

[Independent review](review.md) covers source/preservation, fixture callgraphs, exact prelaunch inputs, actual results and capsule bytes. It is not formal approval, integration authority or root's final Git publication-byte verification.

[Qualification capsule](qualification-evidence.tar.xz): **130744 bytes**, SHA256 **283745184bb30a1310fc1a332225db06a98a6e8d5a473b600d634164535641c0**,15 payloads+manifest16 safe unique regular members. Includes full four postimages, current patch, frozen preparation metadata/design, source map2275, native bindings/controller, nine receipts/result, preflight/tree and a reference to the already durable SDK hash manifest. No SDK bits/cache/database/index/test binaries/private environment values.

**All18 raw streams remain private mode0600 inside a0700 directory and are excluded from the capsule.** Their complete hashes, lengths and parsed terminal lists were independently checked locally. Public receipts are derived results; this is not durable raw-stream reparse evidence. The frozen proposal.json and DESIGN contain historical pre-execution plans/status, superseded only by the actual results here; proposed commands there are not claimed as executed.

SDK15066-file identities, complete source/HEAD/index/config, the prior econ checkout's existing changes, and empty owned TMP/binary directories were guarded. Nine child-group absence receipts are controller PID-namespace-bound; no global or cross-namespace worker-liveness claim. No full service/project suite, CLI/HTTP/browser/device/platform matrix, fuzz/stress campaign, formal or future published-combination acceptance is established.

## Ownership and next action

Own CORE-auth-main-composition-20261212 claimed at9134c04fd44a41b398c36388a9f69bb403844a28. Writers/reviewer/native commands ended before own release; foreign/global rawstate remains unchanged. Coordinator must never enter main.

Main29a and four PRs163/107/85/83 remain unchanged; zero own product branches/PRs/closures/merges/deletions. The prior196-head metadata census is reused, not a fresh all-branch semantic review;29 historical uncertainties remain. Latest actual-main CI48858266442 still has8success+macOS lost-communication failure/causeunknown. Local selected results do not clear that gate; no rerun or candidate-pass transfer.

Existing source/integration owner should apply this source-appropriate four-path proposal once after fresh ownership/base/head guards, preserve newer history, refresh actual inventory/statuses and qualify the exact published combination, formal/protection/native gates before ordinary serialized integration plus separate actual-main checks. Do not stack this over the older PR156-based patch. Global/foreground ownership, SEC026/GOV021/recovery/closure/fifteen future holds and UX047partial remain. Oracle/MFA/econ/mail work keeps its separate original scope. Whole Core unfinished.
