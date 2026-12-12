# Argon parameter-shape padding: isolated repair and qualification

2026-12-12 Pacific. Claim `CORE-Argon-shape-padding-20261212`, published as sole child `0c002b53ec10024567b9ce0b91cfe46048520922` of `c88f5726f3b2e6b7108c0819a7d2778ee4022805`. This record is coordination evidence, never a product merge source. Existing recorded owners retain product integration authority.

## Accepted behavior in the isolated proposal

The open PR156 follow-up in current `docs/TODO.md` is implemented at the parameter-selection seam. Wrong-password verification uses a partial Time pass only when raw memory, Threads, KeyLen and SaltLen match the configured target. Otherwise it runs a full target pass even when stored memory × time equals or exceeds the target model. Existing padding-salt bounds of 8..64 bytes remain; unusual configured salt lengths retain that exception to the phrase “full target.” Same-shape equal/higher Time adds no pass. Correct-password rehashing, admission, cancellation, defaults and authority remain unchanged.

This is a bounded work-floor correction. It does **not** establish uniform elapsed time. Incompatible hashes can now take longer because verification is followed by one full target pass. QA-040/DEC-023 timing acceptance and the owner's actual minimum-server benchmark remain pending; the TODO is not declared complete. There is no new numerical security threshold or default.

The proposal preserves the qualified auth/MFA work from [the six-path predecessor](../2026-12-12-auth-mfa-combination/README.md), including the current main suspended-grantee regression, strict expiry re-resolution and reachable MFA enrolment link without admin capability. Its old fractional-deficit arithmetic is superseded by the shape rule. The four other predecessor postimages are byte-identical; the existing auth-test changes use exact workload totals plus independent exact parameter traces, not relaxed ranges.

## Exact source and composition

Baseline main: `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`.

| Bound artifact | Identity |
|---|---|
| Qualified runtime seven-path tree | `3fc9de73ce5461df9cfc6b20a74cff9738b8326f` |
| Seven-path main patch | 24,345 bytes; SHA256 `6439e7722129219acc0c28f87c8d8023f2fc90e0941b9b82d12c620c95e41315` |
| Final eight-path tree, with generated traceability | `953ff90f05dafaefad1e07a5ba95c326a81ee6a1` |
| Preferred complete main-based patch | 62,427 bytes; SHA256 `ccee140e38edbae461cf4ba194856775b8ce177ca99ff0f120e782b4b8e7f6b7` |
| Incremental shape patch against predecessor six | 14,521 bytes; SHA256 `d19ec6adb993f18eba11e16b7717fbb2f01e1a0c1fb0ebd28ee96f6bdaacc505` |

Both trees match native Git calculations and independent GitHub unreferenced tree objects. Neither has a source commit or product ref. All 2,277 source files are hash-bound. The eight-path composition changes only generated `docs/TRACEABILITY.md` relative to the runtime seven; all 2,276 other files match. The document was generated and freshness-checked separately. This is not a claim that a new whole eight-path runtime suite ran.

`composition8.json` and the capsule contain exact paths, full postimages, source maps and the complete patch. Apply the preferred eight-path patch **once**, only after fresh ownership/main/head guards. Do not stack the predecessor six-path patch and this complete patch. When composing the separate oracle or econ proposals, regenerate traceability once from that final composition rather than stacking generated-document postimages.

## Actual native evidence

Root executed the reviewed controller once, session `55467`, EXIT 0. Official Go1.26.12 Linux/amd64, CGO1, full real `.git`, correct GOMOD, default sumdb, unchanged locked modules, GOWORK/GOENV off, empty GOFLAGS, explicit compile GIT_DIR/GIT_WORK_TREE and `-buildvcs=true -p=1`. GOMAXPROCS2, GOMEMLIMIT1GiB, GOGC50; runtime Git and HTTP proxy selectors cleared. The allowlisted private build environment was not printed or archived.

| Phase | Actual result |
|---|---|
| Meaningful RED, predecessor six plus new tests | Full service binary compile 16.074s; run 1.162s, exit1. Exactly 23 named terminals: 15 expected failures, including two failing parents and 13 failing leaves; eight passes. |
| GREEN normal service | Full binary compile 14.872s; selected 45 named passes, run1.935s. |
| GREEN normal web | Full binary compile9.172s; selected seven named passes, run0.485s. |
| GREEN race service | Full binary compile21.914s; same45 named passes, run65.683s. |
| GREEN race web | Full binary compile48.951s; same seven named passes, run18.900s. |
| Formatting and vet | EXIT0, empty stdout/stderr; gofmt0.036s, service/web vet15.513s. |

Each GREEN mode has **52 unique named identities**, 15 top-level functions and 37 subtests. Across the two modes there are 104 passing named execution outcomes, not 104 distinct tests. Zero unexpected failures, skips or race diagnostics. Full package binary compilation is not full package runtime-suite execution. These command durations are not per-login timing distributions or hardware calibration.

The 23 new named results cover exact ordered stored/padding parameters across Threads, memory, key length and salt length; same-shape time controls; unknown-login reference; correct-password rehashing; admission/cancellation; and salt bounds. Selected existing auth22 and web7 compatibility results retain the predecessor authority, tenant, expiry and MFA-link checks. All fixtures are synthetic, fresh temporary SQLite and local httptest/in-process calls with cheap Argon parameters. No actual MFA enrolment, deployed-user capability grant, SMTP or deployed target. Selected existing fixtures establish synthetic break-glass authority and may set ordinary dual-control/credit limits or RequireMFAForAdmins; **SEC026 stays default off**. Baseline imports register web route closures; no standard e2e/globalsetup step12 or held activation ran.

The controller's initial schema mismatch was caught and corrected before dispatch. Only final controller SHA256 `35e6e95cd2eb1ad33c0d2c2b123f20371432c50b886bc3ea4c4823ddd03980f7` ran, with input bindings `5ad5081abb3e2def9cc9a92c5d0af5edf611b3e8fd1a8d888a985fcc24eb2c4f`. Five buildinfos identify Go1.26.12, revision29a and modified=true; two are race builds. Binaries were deleted; their hashes are runner bindings, not later independent binary rehashes. Eighteen recorded child-group absence checks apply only to the controller's PID namespace. No global/cross-namespace liveness claim.

Full SDK15,066-file, source, HEAD/index/config, and seven protected prior-worktree/13,703-file guards passed. The protected inventory remains local-only. Native tmp and binary directories were empty. The 1,200s shared child deadline starts before SDK scanning, but filesystem scans themselves are not interruptible subprocesses, so it is not a strict total wall-clock bound.

## Generated documentation and independent review

After native exit, root ran a separately reviewed generator controller once, session `78946`, EXIT0. Old committed-doc freshness failed as expected; generation and new freshness check passed. Output: 531 IDs, 14 built without test citations, zero unknown IDs/duplicates, 895 of906 legacy citations resolving. Existing gaps and “not recorded” evidence cells remain; no normative/spec-status edit or adopted timing threshold. Generated document324,562 bytes, SHA256 `243af10e844b51f8241fae34bf7acc6f4260172f43f23d8a9e48fb6011a1ca41`. Original checkout doc and seven runtime postimages stayed unchanged.

Independent review checked source/design, final harness before launch, actual raw hashes/decoded terminal sets and RED diagnostics, full SDK/source/prior-worktree guards, composition and capsule. Agent review is bounded engineering review, **not formal approval, platform qualification, integration approval or final publication-byte approval**. Root verifies final publication bytes and ref separately.

Receipt-only [capsule](qualification.tar.xz):252,640 bytes, SHA256 `68b9a331b6b8f867fa97d73220070475e2acb357b904b7cd8b7f4ada921559ee`, 31 payloads plus one manifest, safe unique regular members. Includes full RED/GREEN sources, patches/maps, controllers,18 native and three generator receipts/results and durable SDK-manifest dependency reference. All36 auth raw captures and six generator raw captures remain private0600 in0700 directories and are excluded. They were hash/length/decoded-result checked locally; they are **not durable raw or later reparse evidence**. No private environment/proxy values, database, SDK bits/cache, index, binaries or unrelated full protected inventory is archived.

## Reconciliation and next action

Main29a, open PRs163/107/85/83 and their heads stayed unchanged: four before/four after. No product branches, PRs, closures, merges or deletions by this run.196 branch heads were paginated100+96+0; against the preserved census, zero added/removed and only coordinator changed. This is metadata coverage, not a fresh semantic census. The29 inherited historical dispositions/unavailable anchors remain uncertain. Completed external merges and closures remain completed.

Latest actual-main CI48858266442 still reports failure; prior recorded evidence is eight successful jobs and Mac150241869850 runner-lost-communication failure, root cause unknown. No rerun or pass transfer. This Linux selected-suite proof does not clear Mac, whole-project/CLI/browser/device/security-timing/formal/protection or any future published combination.

Global `codex-autonomous-01a2318d-20261201` remains ACTIVE/workers_finished=false. Foreground issue157M9/source/L9/Windows/qualification ownership is unreconciled; our finished isolated workers do not release it. Protection remains unknown after prior403. SEC026/GOV021/recovery/closure policy decisions, fifteen future-module activation/integration holds and UX047 partial status remain. Econ/sim stays unwired and PR163 unadopted. Oracle/econ qualification and optional-mail source-finding bounds remain at their linked predecessor records; no screened mail retry occurred.

Existing recorded source/integration owner should compose eligible work once into the appropriate existing candidate, preserving newer history, qualify the exact published combination and all applicable formal/protection/native gates, then merge ordinarily under serialization and check actual main separately. This isolated scope is complete and released after preservation; no global takeover or Core-completion claim. Keep the automation enabled and schedule unchanged.
