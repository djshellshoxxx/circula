# Independent prelaunch review

Decision: APPROVED FOR THE SINGLE BOUNDED SELECTED NATIVE QUALIFICATION described below. No blocking source, fixture, or controller finding remains in the reviewed bytes. This is source/prelaunch review only, not a native result, formal/integration approval, ownership transfer, or authorization to alter production refs, PRs, CI, policy, SMTP, or held SEC-026 activation.

Claim: `CORE-auth-main-composition-20261212`, claim ID `9134c04fd44a41b398c36388a9f69bb403844a28`.

## Exact reviewed bindings

| Item | Binding |
|---|---|
| Baseline commit | `29a2a2714bf426e642245fa445b905baaa4a36a9` |
| Baseline tree | `82455a3e102d3271d7f1c85d8594437aaa5a4fe6` |
| Proposed tree, independently reconstructed from Git object encodings | `fbbfc690770d6913e4ced217f0976bc952c57ba7` |
| Controller SHA-256 | `c115fe8f1daa901be992163c566e3dca766b9aff96c0c41ea97ef83b19bc4f91` |
| Native bindings SHA-256 | `dcc897be0548631b40da66ed7151b954558411ba976ac49d4f6e8d4fd2509f0a` |
| Main composition patch, 7656 bytes, SHA-256 | `73aab74a8acace5a0f77634b0febd4a3d63192a43c52091e9d793df7d5e5fa8a` |
| Proposal JSON SHA-256 | `55ffdcf76177e15cbf8ada4dc8ce959b15137e17f734bf10e9b0c898292bfa78` |
| Historical repair patch, 7392 bytes, SHA-256 | `c992da0109c524333b6dacd5278fbc30ed2a29cdbdd299ce28b6e860e2139a2c` |
| Existing SDK manifest SHA-256 | `068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a` |
| Go binary SHA-256 | `1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f` |

| Postimage | SHA-256 |
|---|---|
| `internal/service/password.go` | `63a0034d55686e7aad2b6c3f7353ac12b73b1c34a03212e88e7433a6c3dae2c3` |
| `internal/service/recovery.go` | `ee249631c33210277ce0070d9f018198ff747bd1e65855c433285b055b714d20` |
| `internal/service/cir_fnd_03_auth_test.go` | `4d0eb2f431ffbd23f9d60dac142a3b74495943707c25e988b8e00d9bd2c53212` |
| `internal/service/cir_fnd_03_expiry_race_test.go` | `1dc6130787973ea012cc98c71da3544e4435f5d56a65460dc8700762a28dac76` |

## Independent source and preservation checks

Read-only Git/object and byte checks verified all 2274 baseline paths, the four postimages, the sole new untracked expiry test, and the resulting 2275 source paths. Every tracked path outside the three changed tracked files is byte-identical to baseline. HEAD remains baseline, the checkout is non-shallow, and no alternate object store is configured. The writer additionally records no shared object-file inodes; this review did not rerun that inode scan.

The auth test preimage is current-main blob `58a1fe9c3c0398ab567355615bedabc6c9892918`. Its only change is the seven-line, 328-byte insertion at postimage offsets `[23992,24320)`. Deleting those bytes exactly reconstructs the complete current-main preimage, including every other test and comment. The existing suspended break-glass grantee test is 988 bytes, SHA-256 `0e7c38d9e5690bac145856eb2a741952f1e9888096d7271c70af3fdec25833c2`, and is byte-identical. Preservation fragments agree with this construction.

Production scope is exactly two historical hunks: use ceiling division for a nonzero Argon2 padding remainder, and resolve the chosen explicit break-glass session again after lazy expiry at the authorization boundary. The resolver checks the same chosen ID, network, closure and strict pre-expiry time; it cannot silently substitute another live session. Production preimage blobs match the historical patch's `1e7dbdedc8f636e735d1d0f069933300590b795b` and `4324859860923407d92ba2ee480321537cd104b8`; production postimages and the new expiry fixture match the historical repair blob identities.

## Fixture callgraph and execution scope

The exact nine top-level names in native-bindings.json equal all CIRFND03 top-level auth tests except `TestCIRFND03InvitationIdempotencyEdgeCases`, plus the new expiry boundary test. The preserved grantee test is included. The controller hardcodes that exact set and the exact four source paths; the anchored run expression is derived from that bound set.

Reviewed helpers include `bgCarol → newDC → newWorld → tu.NewEnv → NewEnvWith → NewEnvConfig`, `enrol/totpAt`, `codesFor`, `oldHash/setHash`, `openBG`, and `authorityTableRows`. Every selected fixture uses a fresh SQLite file under `t.TempDir`, closes it with test cleanup, and injects its clock, IDs and cheap Argon parameters. Config hooks only set Argon parameters and the isolated password-work limiter. No selected fixture installs a network or SMTP adapter.

`domain.DefaultPolicy` sets activity signals false. `newDC → setThreshold → UpdatePolicy` changes only DualControlThreshold; selected operator policy setters adjust dual-control/credit limits. None changes SEC-026 settings. The second network's omitted policy also resolves to DefaultPolicy. Thus the review does not claim that no PolicyChange call occurs: it verifies that no selected path changes SEC-026 configuration or activates it.

The new fixture advances only the injected clock, once after explicit GetBreakGlass prevalidation. Store/Tx/GovRepo operations delegate to real SQLite. For each reset-password/reset-mfa/unlock command it tests explicit-session and sole-session refusal at exact expiry, checks the explicit boundary was reached where relevant, checks expiry closure was attempted, and compares complete rows of 13 credential/session/throttle/notice/audit tables before and after rollback. Temporary-password refusal is also checked.

The whole service test binary is compiled, while only the exact nine tops execute. There is no service-test TestMain or init. Existing unselected identifier HTTP tests import internal/web, whose production initializers register route closures, including signal routes, and load embedded messages/templates; these do not create a server or activate SEC-026. SQLite initialization registers a deterministic scalar function and passwordwork initialization allocates its limiter. Existing unrelated test functions are compiled but are outside the runtime selection.

## Controller, privacy, resource and parser checks

The controller's Python syntax was parsed without executing it. Both input/controller hashes are checked before native work. It pins the Go binary, Go 1.26.12 context, SDK manifest/archive identity and all 15066 manifest files before and after execution; this review verified manifest and Go-binary hashes but leaves the full SDK scan to the controller. GOWORK/GOENV/GOFLAGS/toolchain controls, readonly modules, package working directory, source bytes, HEAD, Git index/config, protected prior checkout source bytes and its extra regression fixture are guarded. Runtime removes proxy and Git variables; environment test selectors are not allowlisted. Private environment contents were not read during this review.

Each Go/Git child has an explicit timeout bounded by a shared 900-second monotonic child-execution deadline. Each uses its own process group, timeout handling kills only that owned group, and success requires observed group absence. Compile/vet bounds are 240 seconds; runtime uses both a 180-second test deadline and a 200-second controller bound. The initial SDK scan precedes this child-execution deadline; no claim of a strict 900-second total wall-clock deadline is made.

Normal and race modes are serial and freshly compiled with baseline VCS identity and modified-tree markers checked. test2json parsing requires zero exit/stderr, one successful package terminal, successful unique named terminals, the exact nine top-level set, the added rounding case, and all six expiry cases. Both modes must report the same named set. Formatting and vet cover the reviewed four paths/service package as appropriate. Temporary binaries are deleted, and success requires empty temporary/binary directories. Expected static selection is 22 named terminals per mode; results still require independent review after execution.

Raw stdout/stderr, including bounded Git failure captures after correction, are created exclusively with mode 0600 inside a 0700 native directory. The private transport/environment input and raw captures must stay excluded from public archives. Receipts expose hashes, sizes, arguments and terminal records rather than environment values. The initial loose binding/deadline and Git-failure-file mode concerns were resolved in the exact controller hash above.

Fresh preflight reports 9073938432 disk bytes free and MemAvailable 8195536 kB with no swap; cgroup limits are unavailable, so those values are observations rather than a container-limit guarantee. Serial compilation, `-p=1`, GOMAXPROCS 2 and GOMEMLIMIT 1GiB bound the intended qualification workload.

No Go command, native compile, runtime test, historical rerun, or private environment-value inspection was performed by this reviewer. Historical RED session 85069 (13 named, 6 FAIL/7 PASS) is explicitly reused provenance supplied by the parent, not reparsed, repeated, or represented as current-main RED. No historical pass transfers to this composition. Existing global/source integration owners remain responsible; the parent controls execution and publication. Any source/controller/binding change invalidates this exact-byte prelaunch approval.

## Independent result review

Decision: ACCEPTED FOR THE REVIEWED ISOLATED SELECTED QUALIFICATION. Parent reports the exact approved controller ran once in session 24624 and exited 0. This review independently decoded its resulting raw streams locally and checked their receipt bindings; no Go/native command or test rerun was performed by the reviewer.

Result JSON SHA-256: `080a9157e24150be6427721bef8b95e26a06b06ec7a92a20069be69cd3e2560e`. Receipts JSON SHA-256: `895e305c275de5ab269d5f0cafa259715fbc1c3164ba659884495718bc87a046`.

| Executed phase | Exit | Controller seconds | Observed result |
|---|---:|---:|---|
| Go/module context | 0 | 0.004 | Exact expected Go 1.26.12/module/workspace/sumdb/CGO context |
| Normal complete service binary compile | 0 | 14.697 | Empty stdout/stderr |
| Normal build metadata | 0 | 0.003 | Expected baseline revision, modified tree, CGO enabled |
| Normal selected runtime | 0 | 0.878 | 22 named PASS, 9 top-level; one package PASS |
| Race complete service binary compile | 0 | 21.680 | Empty stdout/stderr |
| Race build metadata | 0 | 0.005 | Same source revision, modified tree, CGO enabled, race enabled |
| Race selected runtime | 0 | 21.043 | Same exact 22 named PASS, 9 top-level; one package PASS |
| Formatting | 0 | 0.012 | Empty stdout/stderr |
| Service-package vet | 0 | 2.069 | Empty stdout/stderr |

Both modes contain exactly the nine selected top-level tests and every expected leaf: two suspended privileged-role reinstatement cases, five modeled Argon edge cases, and six expiry command/binding cases. The preserved suspended break-glass grantee top passes in both modes. The new small-remainder leaf and every reset-password/reset-mfa/unlock × explicit-session/sole-session leaf pass. The named sets are identical with no duplicates or omitted/extra names. There are no FAIL, SKIP, pause/continuation actions, stderr, race warnings, or nonstandard test messages. All decoded Output fields are standard Go RUN/PASS names and durations; JSON metadata is limited to timestamps, package/test identities, actions and elapsed times.

All 18 raw files independently match their receipt byte lengths and SHA-256 values and have mode 0600; their parent directory is 0700. Every one of the nine command receipts reports no timeout, no cleanup kill and observed owned-process-group absence. Normal binary SHA-256 is `efccbd1c60404001f46d4ece701e59d42fa1b8335405d4f9da06b18802d4cff9`; race binary SHA-256 is `af77e8bf9a1870f30c1d6d714edcda7ced779ba72f724e99e3d712f521a69e5f`. The deleted binaries cannot be rehashed now; these are receipt bindings, while the captured build metadata was independently parsed. Both metadata records specify Go 1.26.12, the exact baseline revision, `vcs.modified=true`, Linux/amd64, CGO enabled and the expected dirty module pseudo-version; race instrumentation appears only in the race record.

After execution this reviewer independently verified all 15066 SDK file hashes and the exact manifest file set, unchanged controller/bindings hashes, all 2274 baseline-path source bytes with the bound postimages substituted, the new expiry file, and the expected worktree status. All 2275 entries of the GREEN source map match local source lengths/hashes, and all 11 fixture/call-path bindings match. TMP and binary directories are empty. The controller's complete result attests its before/after source, HEAD/index/config, protected prior checkout and extra regression fixture guards completed; this reviewer did not possess an independent earlier snapshot of the controller's in-memory index/config/prior-checkout captures. Parent reports no sessions remain running.

The evidence establishes this selected current-source qualification only. It does not establish a current-main RED, full service runtime suite, other native platforms, actual wall-time Argon timing equivalence, formal/integration approval, or a transferred historical runtime pass. Historical RED remains reused provenance and was not rerun or reparsed. Source/proposal DESIGN records remain frozen preparation documents; the result/receipts and this section describe actual execution.

## Capsule and privacy review

Decision: APPROVED FOR THE EXACT RECEIPT-ONLY PUBLIC CAPSULE, WITH ALL RAW CAPTURES EXCLUDED. Parent explicitly retained the private-raw boundary even after successful local raw classification. No public synthetic-RAW archive is approved. The public capsule provides receipt hashes and derived terminal records; it does not provide durable raw streams or a later independent raw-reparse guarantee.

`qualification-evidence.tar.xz` is 130744 bytes, SHA-256 `283745184bb30a1310fc1a332225db06a98a6e8d5a473b600d634164535641c0`. Independent whole-file verification, manifest verification and byte comparison against every local original passed. The archive has exactly 15 allowlisted payloads plus manifest.json: four postimages, main-composition.patch, frozen proposal.json, DESIGN.md, native-bindings.json, preflight.json, green-source-map.json, native-tree-binding.json, dependencies.json, native/receipts.json, native/result.json and the exact controller as qualify.py. All 16 members are unique regular files with safe normalized relative paths; no symlink, hardlink, device, absolute path or traversal member exists.

Every payload's length/hash equals the manifest and its local original. The full GREEN map contains exactly 2275 verified source bindings, and native-tree-binding identifies `fbbfc690770d6913e4ced217f0976bc952c57ba7`, consistent with the independently reconstructed source tree. Parent additionally reports the same unreferenced GitHub tree identity; no product ref or source commit is inferred from that report. dependencies.json references the already-preserved exact SDK manifest in the prior economic qualification archive, including manifest SHA-256 `068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a` and archive SHA-256 `2c054b07c203e502452501112c43dc051816752a1abda8d3ebd7371008cbf92e`; this review checked the local exact manifest/SDK rather than refetching that historical archive.

The exact member allowlist excludes all 18 raw captures, private environment input, databases, SDK binaries, caches, Git index and native binaries. Public metadata contains command/source identities, hashes, sizes, derived test terminals and nonsecret resource observations; it does not include private environment values or credential outputs. Source fixtures retain their already-reviewed synthetic constants. No private environment values were read or emitted during this review. Existing global/source integration owners retain ownership; the parent's scope remains isolated qualification and evidence publication.
