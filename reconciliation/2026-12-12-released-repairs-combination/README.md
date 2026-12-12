# Released Core repairs: exact combined qualification

2026-12-12 Pacific. Isolated task `CORE-released-repairs-combination-20261212`, claimed at `bed39c56c261d07efc4e0fba20017c929afd6e38`, sole parent `943fd995499a42e8b68e8721ec3731c58d8b35e4`. This branch is coordination/evidence only and must never merge into main. Recorded foreign owners retain product integration authority.

## Outcome and application aid

The released [Argon/auth/MFA eight-path proposal](../2026-12-12-argon-shape-qualification/README.md), [oracle/documentation four-path proposal](../2026-12-11-pr166-oracle-repair/supplement-20261212/README.md) and [pure econ two-path proposal](../2026-12-12-econ-native-qualification/README.md) are now one exact isolated combination. Their twelve non-generated postimages are disjoint and byte-identical to the qualified released sources. Traceability was regenerated once from the combination; old generated documents were not stacked. There is no new feature, dependency, policy, default, route or migration beyond those preserved proposals.

| Source binding | Value |
|---|---|
| Baseline main | `29a2a2714bf426e642245fa445b905baaa4a36a9` |
| Baseline tree | `82455a3e102d3271d7f1c85d8594437aaa5a4fe6` |
| Exact combined thirteen-path tree | `6e67e8223d61a599d4d3a39b0bc610bf635d5d3c` |
| Complete main-based patch | 87,698 bytes; SHA256 `2a903277c659b5a273495f8e366b341023cdfcecbf76e2fc3839f3414e5cf723` |
| Complete source inventory | 2,278 files; thirteen changes, other2,265 match baseline Git blobs |

Native Git and GitHub unreferenced tree construction match exactly. Independent review reconstructs tree and patch bytes. There is no product source commit/ref or PR. The capsule contains full thirteen postimages and the patch. The existing source/integration owner should apply this **single combined patch once**, after fresh ownership/main/head guards and reconciliation with any newer work. Do not stack the included eight/four/two-path application aids or their older auth/MFA predecessors. A changed final composition requires regenerated traceability and affected qualification.

Preserved behavior includes strict same-session expiry re-resolution, reachable MFA enrolment while admin access stays gated, shape-aware Argon padding, exact invitation refusal/redaction oracles and descriptive SEC-005 coverage, and the pure econ hash-framing/warmup-bound corrections. Argon padding is a parameter work floor, **not constant time or timing-privacy acceptance**; incompatible legacy shapes can take longer. QA-040/DEC-023 timing distributions and the actual minimum-server benchmark remain pending. Econ remains pure/unwired; funding/caps/weights/targets/namespaces/activation and PR163 adoption remain owner decisions. No measured-adoption claim.

## Actual execution of this combination

Root ran the independently reviewed controller once, session `90451`, EXIT0. The thirteen-path source was frozen after generation and before package compilation. This is new execution of the exact combination, not inference from separately green slices. Historical RED/fault proofs remain closed and were not repeated.

Official Go1.26.12 Linux/amd64, CGO1, real `.git`, GOMOD bound to the new checkout, default sumdb and locked modules, GOWORK/GOENV off and empty GOFLAGS. Compile argv includes `-buildvcs=true -mod=readonly -p=1` with explicit GIT_DIR/GIT_WORK_TREE. GOMAXPROCS2/GOMEMLIMIT1GiB/GOGC50; runtime Git, HTTP proxy and CIRCULA selectors cleared. Private build transport values were neither printed nor included in artifacts.

| Package | Named passes per mode | Normal run | Race run | Runtime scope |
|---|---:|---:|---:|---|
| service |45|2.204s|50.975s|13 selected top-level tests |
| web |42|0.668s|7.599s|4 selected top-level tests |
| API |12|0.148s|2.686s|2 selected top-level tests |
| econ |27|0.187s|1.850s|unrestricted package, count1 |
| econ/sim |17|0.167s|1.661s|unrestricted package, count1 |

Each mode has **143 package-qualified named identities:61 top-level functions and82 subtests/seeds**.286 passing named execution outcomes across normal/race are not286 distinct tests. Same exact per-package named sets in both modes; zero unexpected failure, skip or race warning. Ten complete test-binary compilations and buildinfos bind Go1.26.12/revision29a/modified=true, five race builds. Compilation is not full service/web/API runtime-suite execution. Two fuzz seeds are ordinary seed executions, not a fuzz campaign; no new stress, benchmark or security-timing qualification.

Combined gofmt for eleven changed Go files passed empty; vet for all five packages passed empty3.083s. Generator/check passed1.667/1.249s. The matrix is citation inventory only: no `-evidence` or record-results path and no upgrade of “not recorded” cells. The SEC-005 descriptive note remains the released proposal, with exceptions and partial/timing limits preserved.

Fixtures are synthetic, use temporary SQLite/cheap Argon/local HTTP or in-process recorders, and preserve SEC026 default off. Existing fixtures establish synthetic break-glass authority and may set ordinary dual-control/credit limits or RequireMFAForAdmins; no deployed-user authority change or actual MFA enrolment. No standard e2e/globalsetup step12, SMTP, deployed target, policy activation or future-module registration ran. Baseline imports register existing web route closures without enabling signals.

## Review, provenance and privacy

Controller SHA256 `bba5dc08e0a8b95ea4252f62ca882c731209570b17efeed246c56adee10e8a78`; pre-generation source bindings `c321513eab92a945151abdbea2db9a9ff0c33608fcf9d8297c326f29489320ae`; selections `6a0b15fc58b686c653d3b83c833b41992eb7ae1beadf6e26ea86edba2ae46790`; protected inventory `e9fda3884d92eeb5febe7dc10952bb17ffab999181ae1dd28b898bfb588d4624`.

The initial writer performed read-only discovery, then explicitly paused/released scope without mutations; root created/froze the checkout. Prelaunch review added missing combined format/vet, removed an unsupported literal build-info flag assertion while retaining actual stamped compile argv/revision/dirty/race checks, and removed a helper-only sentinel from the mixed runtime. No rejected harness version ran. Collaboration interruption/wait calls aborted before dispatch without a reason; no automatic-approval rejection or test failure is inferred.

The unrelated original checkout remains HEADfdb2914 with the same seven dirty files and nothing staged. Its index hash differed from an older snapshot before work; source bytes matched. Root did not reset, restore or stage it. Fresh protection guards were explicitly reviewed without inferring why the index hash changed. All eight protected worktrees/15,980 source files and24 Git metadata hashes stayed unchanged during qualification. Full SDK15,066-file guards and source/HEAD/index/config guards passed. The protected full inventory stays local-only; the SDK hash manifest is referenced from the already durable econ capsule, not republished as SDK bits.

Thirty-five recorded child-group absence checks apply only to the controller PID namespace, not global/cross-namespace liveness. Binaries were deleted and temporary/binary directories empty; binary hashes are runner bindings, not later independent binary rehashes. The shared2,400s child-execution deadline does not interrupt filesystem hashing and is not a strict whole-wallclock deadline.

Independent review covers prelaunch, actual private-capture hash/length/decoded sets, source/SDK/protected preservation, generated-document limits, full tree/patch and capsule. A preliminary broad metadata read encountered the old private environment file; values were not retained in deliverables or used for review, and subsequent reads were restricted. Root's public-payload check confirms configured HTTP transport values are absent. Agent review is bounded technical review, not formal approval or product integration authority. Root separately verifies final Git publication bytes/ref.

Receipt-only [capsule](qualification.tar.xz):303,952 bytes, SHA256 `94e121006db11b6e27f0ddd60d58d4847f041f2d15f12d7f08d545543b704e44`,26 payloads plus manifest27. Contains full post13/patch/maps/bindings/controllers/35 receipts/results/cleanup/dependency references. **All70 raw captures remain private0600 in native0700 and are excluded**. Local raw hash/length/result review is not durable-raw or later-reparse evidence. No private environment/proxy values, databases, SDK bits/cache, index, test binaries or unrelated full protected inventory is archived.

## Live integration state and next action

Main29a and open PRs163/107/85/83 remain unchanged: four before/four after; no product branches, PRs, closures, merges, deletions or CI triggers by this work.196 heads were paginated100+96+0; no additions/removals, only the coordinator changed against the preserved census. This is metadata coverage, not a new all-branch semantic census.29 inherited historical dispositions/unavailable anchors remain uncertain. Already merged external PRs remain completed.

Actual-main CI48858266442 still reports failure. Prior bounded evidence remains eight successful jobs and Mac150241869850 lost runner communication, cause unknown; no rerun, timeout/OOM/product-defect inference or pass transfer. Prior same-head scorecard success is not CI. This Linux selected-suite proof does not clear Mac/full-project/CLI/browser/device/security-timing/formal/protection or a future published candidate.

The global owner `codex-autonomous-01a2318d-20261201` remains ACTIVE/workers_finished=false; issue157M9/foreground/source/L9/Windows/qualification ownership is unreconciled. This invocation's completion does not release it. Protection remains unknown after prior403. SEC026/GOV021/recovery/closure decisions, fifteen future-module integration/activation holds and UX047 partial status remain. Optional mail finding and screened preparation remain under their separate owner/original bounds; no mail retry occurred. Historical compiler-kill/archive gaps and unavailable originals are not relabeled by this success.

Next: recorded source/integration owner reconciles current work and applies the single guarded13-path candidate in the appropriate existing destination, qualifies the exact published head/combination and required formal/protection/platform gates, merges normally under serialization, then verifies actual main separately. Only this isolated task is released after preserving its evidence. Core is unfinished; keep the task enabled and schedule unchanged.
