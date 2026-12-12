# Independent exact-combination prelaunch review

Decision: APPROVED FOR ONE BOUNDED SELECTED NATIVE QUALIFICATION of the exact source, controller and input binding below. No material source, fixture, composition or controller finding remains. This is source/prelaunch approval only; it is not a native result, formal approval, integration approval or ownership transfer.

Task `CORE-auth-MFA-main-combination-20261212`; claim `a79c34bf2e2537af0e8e4a7448bad0286e591bb1`.

## Exact bindings

| Item | Binding |
|---|---|
| Baseline commit | `29a2a2714bf426e642245fa445b905baaa4a36a9` |
| Baseline tree | `82455a3e102d3271d7f1c85d8594437aaa5a4fe6` |
| Independently reconstructed combined tree | `afac9842d3cd48102d2b7cbfb5c1eb08b5a2a15c` |
| Controller SHA-256 | `8ba9b7cda3c53efb1bad193d05e8173f3b31f30eca8199a875ae1e42ab89b76c` |
| native-bindings.json SHA-256 | `b4457674c1d2e21d27467969b532cf0cf87c06248ca50728f9895362b48b582c` |
| combined.patch, 11280 bytes, SHA-256 | `c96d61476023cca4f8c4703b36038c85c68e2a6419ae5ddce2a167cd15426650` |
| proposal.json SHA-256 | `8abb9c50f7b3b30eced4d82a516381534bf0bc606d843abd3e8b4e97aca3cd87` |
| DESIGN.md SHA-256 | `12153f63982d89a6e31673c38fa731b794e5ed291132450a617ab59d96131042` |
| source-bindings.json SHA-256 | `4080fa5c9d059828c448e5c1a443450edae25628c18acb44cb0a353ccb9f618a` |
| freeze-manifest.json SHA-256 | `90ea85686c603ea4118ac7873a8814a1a46ffa1d84e7487186b49e58309d592f` |
| preflight.json SHA-256 | `850b3065aef3baf5492c1bffc3cf35ae99c35a029362d77df1ca081e3712567f` |

| Postimage | SHA-256 |
|---|---|
| internal/service/password.go | `63a0034d55686e7aad2b6c3f7353ac12b73b1c34a03212e88e7433a6c3dae2c3` |
| internal/service/recovery.go | `ee249631c33210277ce0070d9f018198ff747bd1e65855c433285b055b714d20` |
| internal/service/cir_fnd_03_auth_test.go | `4d0eb2f431ffbd23f9d60dac142a3b74495943707c25e988b8e00d9bd2c53212` |
| internal/service/cir_fnd_03_expiry_race_test.go | `1dc6130787973ea012cc98c71da3544e4435f5d56a65460dc8700762a28dac76` |
| internal/web/render.go | `2f4470c4c176f6a6155b8ed4e6f7fa296e15b1e14d52184a08317badaaf98f4b` |
| internal/web/mfa_departure_blocker_test.go | `3f9f4308e0af608937f459953f96b51b717ab38e89e070c6e4b410064d011bba` |

## Composition and source checks

Consulted CONTRIBUTING, conventions, HANDOFF, TODO and DECISIONS. Repository inventory has no AGENTS.md. Current authority and scope come from the parent task; dated historical merge/hold checkpoints do not expand this isolated review.

Read-only Git/object and byte verification checked every one of the 2274 baseline entries. Only the declared six paths differ, yielding 2276 source paths. Independently encoding the proposed Git blobs and nested trees produces the combined tree above. Every source-bindings entry matches the actual path, mode and Git blob; every supplied SHA-256 matches its source. All freeze-manifest payload lengths and hashes match. HEAD remains baseline, the clone is non-shallow, and no alternate object-store file exists. The composer's separate no-hardlink and isolated-index apply/reverse checks are recorded provenance, not rerun mutations by this reviewer.

All four auth postimages are byte-identical to the previously qualified current-main auth4 postimages. The auth test change is solely the 328-byte insertion at offsets [23992,24320); deleting it exactly reconstructs the current-main preimage. The 988-byte suspended break-glass grantee test remains byte-identical, with SHA-256 `0e7c38d9e5690bac145856eb2a741952f1e9888096d7271c70af3fdec25833c2`. Prior auth source/fixture findings and their closed audit are reused unchanged. The two production fixes remain upward modeled-work rounding and re-resolving the same explicitly selected session after lazy expiry; this composition does not resolve the separate Threads or actual wall-time TODO.

MFA render preimage is exact blob `3855a78396d9c6380461d6c8cfb38c2bb1ae6c3f`; postimage is exact blob `6afac0c848b06157afe796ab669402c14b08d6b8`. The new test is exact blob `a6f149ce56efd3b24de8cb73c506e0651e8a273e`. Both postimages equal the supplied whole GitHub historical files byte for byte. They are historical source copies fetched from d6d0d547, not recovered lost-HOME originals.

The rendering change uses the existing service administrative capability carried by GetNetworkAccess through netH. A last-active-administrator blocker retains the members link when that capability exists and uses the existing authenticated MFA-enrolment route otherwise. lastAdminGuard only creates that blocker for an active administrator; dispute links, closure inclusion rules and unknown-text escaping retain their source behavior. No service authorization rule is changed by the rendering patch.

## MFA fixtures and scope

Reviewed `newWorld -> newWorldCfg -> testutil.NewEnvConfig`, browser login/get/post helpers, the existing blocker-link fixture, network access, lastAdminGuard and handler construction. Fixtures use a fresh SQLite file in t.TempDir, injected clock and cheap Argon parameters. HTTP servers are local httptest servers with cleanup. The MFA fixture closes its original server and creates the replacement on the same isolated database. Its service Config sets Clock, RequireMFAForAdmins=true and cheap Argon parameters. That required-admin-MFA setting is fixture-local.

The MFA test requires forbidden administrative access, a departure refusal with no leave form, the exact enrollment link, a reachable enrollment page and continued administrative refusal afterward. The existing blocker test covers capable-admin navigation, departure/closure trade links, unknown escaping and suspended-member read links. DefaultPolicy keeps ActivitySignalsEnabled false; the selected web fixtures never change it. The existing trade/dispute fixture performs ordinary isolated operations under that default. Neither selected web fixture installs SMTP, changes global step 12, adopts held policy or activates held modules. Handler initializers register routes; they do not start external services or activate signal policy. There is no web TestMain to override selection.

Existing shared login/mustContain helpers may emit response bodies on an unexpected failure. Those raw captures must remain private even though the normal successful stream is expected to contain standard test events only.

## Controller and execution boundary

The exact controller was read and syntax-parsed without executing it. Its changes from the prior reviewed auth harness preserve SDK/source/Git/protected-checkout controls and add the two web paths plus the exact two web tops. It verifies its own hash and the native input hash; all six source hashes and the exact nine service tops are bound. Four complete package binaries are compiled serially: service and web in normal mode, then service and web under race. Only the anchored service 9-top and web 2-top selections execute. Expected terminal counts are service 22 plus web 7, totaling 29 named results and 11 tops per mode. Names must be unique, every terminal must pass, package count must be one, stderr and race warnings must be absent, and normal/race named sets must agree.

The prior reviewed SDK binding/archive identity, complete 15066-file SDK scan, Go 1.26.12 pin, readonly modules, disabled workspace/GOENV/toolchain switching, empty GOFLAGS and bounded compilation controls remain in the controller. The reviewer did not repeat the closed SDK audit or inspect private environment values. Runtime excludes proxy and Git variables. Before/after source, HEAD, index/config and protected prior-economic-checkout guards remain enforced.

Every Go/Git child has a bounded timeout within the shared 900-second monotonic child-execution deadline; the initial SDK scan precedes that deadline. Timeout cleanup addresses only the owned process group, and success requires observed group absence. Each compile/vet bound is 240 seconds, and selected execution has both a 180-second test deadline and a 200-second controller bound. Temporary binaries are deleted, and success requires empty temporary/binary directories. No strict 900-second total-wall-clock claim is made.

All 30 planned raw stdout/stderr files are created exclusively with mode 0600 within a 0700 native directory; bounded Git failure captures have the same private mode. Private environment input and all raw captures remain excluded from public evidence. Receipt terminal records contain derived identities/status rather than Output/body fields. Public capsule review remains a later, separate task.

Preflight binds the exact input hash and reports 8415088640 disk bytes free, MemAvailable 8195552 kB and no swap. Cgroup limits are unavailable, so those are observations rather than a container-limit guarantee. Serial builds, -p=1, GOMAXPROCS=2 and GOMEMLIMIT=1GiB constrain the intended workload.

At final prelaunch review native/ is absent. This reviewer ran no Go, gofmt, compiler, native runtime, historical RED/status rerun or private-environment read. Prior current-main auth pass 97099a and old34d MFA pass 039ee remain bounded historical provenance and do not transfer as combined passes. Meaningful RED is reused within its source bounds, without repetition. The parent may now execute this one exact qualification and return its results for independent review. Any source/controller/input-binding change invalidates this approval. Existing global/source integration owners retain ownership; no product refs, PRs, CI, formal approval or global takeover is authorized here.

## Independent result review

Decision: ACCEPTED FOR THE EXACT ISOLATED SELECTED COMBINED QUALIFICATION. Parent reports one execution of the approved controller/input in session 99307, exit 0, with no running sessions remaining. This reviewer independently decoded the resulting raw streams locally, without printing their contents or executing Go/native commands.

Result JSON SHA-256 is `f68de020cc123ea3ae01a091f2da4640b36a1fe55dba392d4fc274f3f02a987c`; receipts JSON SHA-256 is `f26c44c597e3a5d5f40b3c9d9ea2ed3a6e3d2dc5355121f07424461635a2c7f3`.

| Executed phase | Exit | Controller seconds | Independent observation |
|---|---:|---:|---|
| Module/Go context | 0 | 0.006 | Exact bound module, Go 1.26.12, workspace off, sumdb and CGO context |
| Normal full service binary compile | 0 | 17.586 | Empty stdout/stderr |
| Normal selected service runtime | 0 | 1.304 | Exact 22 named PASS, 9 tops; package PASS |
| Normal full web binary compile | 0 | 9.761 | Empty stdout/stderr |
| Normal selected web runtime | 0 | 0.518 | Exact 7 named PASS, 2 tops; package PASS |
| Race full service binary compile | 0 | 21.378 | Empty stdout/stderr |
| Race selected service runtime | 0 | 21.697 | Same exact 22 named PASS; package PASS |
| Race full web binary compile | 0 | 12.974 | Empty stdout/stderr |
| Race selected web runtime | 0 | 5.791 | Same exact 7 named PASS; package PASS |
| Formatting | 0 | 0.011 | Empty stdout/stderr |
| Service/web vet | 0 | 2.475 | Empty stdout/stderr |

The result contains 29 named passes per mode: 11 top-level tests and 18 subtests. There are 29 unique names across the two modes, with 58 successful named terminal events in total. Each mode has exactly the bound service nine tops and web two tops. Source-derived leaf sets match independently: both suspended privileged-role cases, all five modeled Argon cases including the small remainder, all six command/binding expiry cases, and all five existing blocker-link subtests. The preserved suspended break-glass grantee top and new MFA enrollment top pass in both modes. The latter executes the already-reviewed forbidden-before, reachable-enrollment, forbidden-after assertions. No assertion was weakened or source edited for this result.

All four raw test streams parse as JSON and contain only expected start/run/output/pass events, the correct package, unique exact named terminals and one package terminal. Named run sets also equal the expected named terminal sets. Every terminal is PASS and equals its receipt terminal record. Normal/race sets agree separately for service and web. No FAIL, SKIP, pause/continuation, stderr, race warning or nonstandard test/body output exists. Decoded Output fields are limited to standard Go RUN/PASS names and durations. This successful local classification does not approve publishing any raw capture.

All 30 raw stdout/stderr files independently match their receipt lengths and SHA-256 hashes and have mode 0600; native/ has mode 0700. All 15 command receipts report exit 0, no timeout, no cleanup kill and observed owned-process-group absence. Four build-info records independently specify Go 1.26.12, revision `29a2a2714bf426e642245fa445b905baaa4a36a9`, vcs.modified=true, Linux/amd64 and CGO enabled. Race instrumentation appears only in the two race records. Temporary binaries have been deleted, so their saved SHA-256 values are receipt bindings rather than independently rehashable surviving binaries.

After execution this reviewer independently verified the exact SDK manifest hash, all 15066 SDK file hashes and the exact manifest file set. Controller and input binding hashes remain approved. Every baseline source entry with the six bound replacements matches, all 2276 source-map entries match actual source, and every frozen manifest payload remains exact. HEAD and baseline tree are unchanged; the real index has no staged delta; the two intended added tests are the only untracked files. TMP and bins are empty. Current index SHA-256 is `173c02d6921478d4d7726b3ee1471853430d0207b7f6f96bde663ae3806d1cbe`; config SHA-256 is `6f08ab20ac97f0d1a4ff58c63556a8fc6a10cff91b70324f3f946b19c14691b6`.

The controller's complete result attests its before/after HEAD/index/config and protected prior-economic-checkout guards, including all 2274 protected baseline paths and its extra regression fixture, completed. The reviewer can read those protected paths and fixture but does not possess a separate pre-execution snapshot of the controller's in-memory index/config/protected-file captures; their unchanged-before/after claim therefore rests on the reviewed guard and successful completion. No private environment values were read or emitted.

This is new actual combined-source qualification within the reviewed selected scope. It is not a full service/web runtime suite, another-platform pass, current-main RED, actual wall-time timing-equivalence result, formal approval or integration approval. Historical RED and prior separate passes retain their historical provenance without reruns or transfer. Existing global/source integration owners retain ownership, and all 30 raw captures must remain private and excluded from public evidence.

## Exact public capsule and privacy review

Decision: APPROVED FOR THE EXACT RECEIPT-ONLY PUBLIC CAPSULE, WITH ALL RAW CAPTURES EXCLUDED. This approval does not authorize publishing synthetic or successful RAW streams. Public evidence contains receipt hashes and derived terminal records; it provides no later independent raw-reparse guarantee.

`combination-evidence.tar.xz` is exactly 137112 bytes, SHA-256 `e682eea7f0a7cbeaa626ad5e884f83471fbf304d80efea9deb70ffca50da88ea`. Independent whole-file, member allowlist, manifest and byte-for-byte local-original verification passed. It contains exactly 18 payloads plus manifest.json, all unique normalized safe relative paths and regular files. No symlink, hardlink, device, absolute-path or traversal member exists.

The exact payload set is six postimages; combined.patch; frozen proposal.json and DESIGN.md; native-bindings.json; preflight.json; green-source-map.json; native-tree-binding.json; dependencies.json; preservation/composition-proof.json; native/receipts.json; native/result.json; and the exact approved controller as qualify.py. Every payload's size/hash matches the archive manifest and its local original. capsule.json's manifest agrees with the archive manifest. This review.md remains outside the archive.

All 2276 GREEN source-map paths independently match actual source byte lengths and SHA-256 hashes and exactly equal the frozen source inventory. native-tree-binding identifies the independently reconstructed combined tree `afac9842d3cd48102d2b7cbfb5c1eb08b5a2a15c`, the exact baseline, six paths, 29 named/11 top-level passes per mode, 15 receipts and 30 private raw streams. Parent separately reports native Git reconstruction of that same tree with its temporary index removed. This report does not infer a product ref or source commit from that calculation.

dependencies.json references the historical SDK-manifest archive, manifest SHA-256 `068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a` and archive SHA-256 `2c054b07c203e502452501112c43dc051816752a1abda8d3ebd7371008cbf92e`; the manifest matches the exact local manifest independently checked with the complete SDK file set. Historical auth/MFA source records are references only. No historical archive was refetched or historical test rerun for this review.

The exact member allowlist excludes every one of the 30 raw captures, private environment input, databases, SDK binaries, caches, Git/index data and native test binaries. Receipt object keys are limited to command/source identities, hashes, byte counts, bounded-execution observations and derived successful terminal metadata. Terminal objects have no Output/body fields. Published source constants are the previously reviewed fixture data. No private environment values or raw response bodies were read from the private environment input or emitted by this reviewer. Frozen source-preparation documents retain their original NOT_RUN wording; actual selected execution is established by the separate result, receipts and result-review section above.

Existing global/source integration owners retain responsibility for product integration and formal gates. The exact capsule approval does not approve PR/CI/ref changes, policy adoption, held activation, SMTP, global step 12, release or deployment.
