# Argon shape padding independent review

Claim: `CORE-Argon-shape-padding-20261212` at `0c002b53ec10024567b9ce0b91cfe46048520922`.

Source base: `29a2a2714bf426e642245fa445b905baaa4a36a9`, with the root-described qualified auth4+MFA2 overlay. Read-only review; no Go/compiler/application/test execution, private environment access, or remote mutation by this reviewer.

## Initial design advice

The proposed rule is justified by the source and `docs/TODO.md:16`: subtract time only when every other relevant parameter matches; otherwise do one complete target-shaped pass, including stored rows whose modeled memory × time is equal to or greater than the target. An early modeled-work return would preserve the reported defect.

The shape check must include memory, threads, key length, and salt length. The returned padding time is positive: target time minus stored time only in the lower-time matching-shape case, otherwise full target time. Equal/higher-time matching shapes remain unpadded. Do not claim that an observation of these parameters proves wall-clock equality.

### Salt normalization edge

Existing padding clamps salt length to 8..64. Stored PHCs accept 0..64 bytes, including an empty salt; `Service.New` defaults only an entirely zero Argon config and does not validate individual nonzero-config fields. Comparing the stored salt length against a normalized target would treat a hash written under a programmatic target with SaltLen<8 as a different shape, even when its raw configured parameters and time match the current configuration. Root/writer selected raw all-other-parameter equality before normalization, with the existing 8..64 clamp applied only to emitted padding. This preserves same-shape equal/higher-time behavior for atypical configurations. Default production SaltLen16 and ordinary fixture SaltLen8 are unchanged.

### Argon memory semantics

The pinned `golang.org/x/crypto v0.60.0` implementation initializes the hash with the supplied memory, then allocates memory rounded down to a multiple of 4 × threads and raised to at least 8 × threads. Thus raw memory × time does not establish comparable execution across memory/thread shapes. Exact raw memory/thread matching is conservative; treating two distinct raw memories that happen to round to the same allocation as different shapes only adds bounded work. No new memory normalization is required for this scoped correction.

### Call paths, admission, and context

`LoginStep` acquires admission before identity-dependent credential reads and holds one ticket through `verifyLoginPassword`. Unknown, malformed, and unusable-PHC paths each evaluate the configured dummy hash. A usable stored hash is verified first; success returns before padding and follows existing compare-and-swap rehash behavior. Only wrong-password sign-in reaches `equalizeArgonParams`. Password change, MFA, recovery proof, and other protected operations call `verifyPassword` directly, so this helper change does not modify their proof semantics.

The additional evaluation uses the same ticket and runs sequentially. `Ticket.Run` checks context before work, after work, and before callback execution; the service boundary checks again after its observation hook. Cancellation between verification and padding prevents the next primitive; in-flight Argon2 remains synchronous and retains capacity until return. No new admission or cancellation mechanism is needed.

Accepted stored PHCs remain bounded at memory256MiB, time16, threads16, keylen1..64, saltlen0..64. This change does not create a byte budget: a full target pass follows the historical verification sequentially, and total admitted operation latency can increase for cross-shape hashes. It must not be described as a new fixed 128MiB process ceiling.

### Specification limits

SEC-005 requires uniform status/body and non-material timing differences; its median timing threshold remains pending QA-040/DEC-023. `docs/dev/argon2-benchmark.md` also requires actual minimum-server calibration before release. Observer assertions establish the padding selection and call parameters, not those pending timing/release decisions. SEC-026 and held policies are outside this review and untouched.

Initial disposition: no concrete runtime/callpath blocker in the proposed design. Final source/tests and frozen RED/GREEN evidence are not yet reviewed.

## Writer source/test review (before freeze)

The edited helper implements the intended raw shape comparison before salt clamping, retains the preexisting zero-essential target guard, removes all memory × time ranking/deficit arithmetic, and returns either a positive same-shape time delta or a full target pass. It leaves correct-password and unusable-PHC control flow unchanged.

The new tests use exact ordered parameter traces for thread and memory differences at lower/equal/higher modeled work, key and salt-length differences, same-shape lower/equal/higher time, and the unknown-login reference. They verify wrong-proof non-effects with storedHash/countRows helper bindings from the same external test package. A correct cross-shape proof observes exactly verification plus target rehash, and replaces the hash successfully.

The cancellation test enters its callback synchronously within Ticket.Run, attempts a nonblocking competing Acquire under capacity1, and cancels before the padding Argon primitive. It requires context.Canceled and ErrUnavailable, the exact observation trace, no credential/session/challenge effects, and subsequent capacity reacquisition. This tests both reuse and release without a goroutine leak or timing assumption.

Salt fixtures exercise zero and short salt deltas, equal/higher-time short-salt no-padding behavior, different raw salt lengths, and an oversized target salt clamped64 for emitted padding. The SaltLen65 fixture's startup dummy hash is not parseable as a stored PHC; it then replaces the known person's stored hash with acceptable salt8. The test deliberately asserts only known-user padding behavior and must not support a claim that unknown-login work with invalid oversized configuration is usable or uniform.

Existing legacy edge-case modeled totals were tightened to min=max stored work plus full target work: 448 for32×2+64×6; 624 for48×5+64×6; and1152 for128×6+64×6. This is a stronger exact modeled check, not a widened permissive range. The new exact trace test independently checks the actual padding parameters, avoiding reliance on the model.

No concrete source/test blocker found. Compilation, runtime behavior, and frozen payload identity remain for root's qualification.

## Controller draft review

Read-only review of `/workspace/scratch/95ea9c3691cf/argon-shape-controller-20261212.py` found no safety blocker. It validates frozen postimage hashes and the prior overlay, swaps only the two intended differing source files for meaningful RED, restores GREEN through nested finally blocks, preserves the seven protected prior worktrees, binds SDK/source/Git identity, captures private stdout/stderr, bounds and cleans child process groups, removes runtime Git/proxy selectors, and deletes test binaries. Expected exact RED named failures prevent compilation failure or unrelated failures from masquerading as regression evidence. Full service/web package compilation precedes the selected normal/race test execution; format/vet also remain root-only.

Draft discrepancies were reported to the controller author: there are four new top-level tests including CorrectPasswordTrace, and the old rounding subtest is now different_memory_uses_full_target. The author reports both corrected. Final controller/binding hashes and execution receipts are not yet reviewed.

## Frozen prelaunch review

Approved root-only launch of controller SHA256 `35e6e95cd2eb1ad33c0d2c2b123f20371432c50b886bc3ea4c4823ddd03980f7`, input bindings `5ad5081abb3e2def9cc9a92c5d0af5edf611b3e8fd1a8d888a985fcc24eb2c4f`, and protected bindings `7c9633ff91762714aef66646d42f825dc59855be731990d4d891ebfb32dde150`.

The prior controller draft SHA `4bea05a094f330b5daa9e7fc4587287ba2bb57ae1bc49f189eb9b61324e917bb` had a prelaunch schema blocker: it compared binding.baseline to a commit string while the new binding.baseline was a six-path SHA map. This was found before dispatch and fixed to assert head identity, baseline keyset, and equality to the six RED-map entries. The corrected controller was reread, including each consumed binding key.

Read-only hashing confirms all seven frozen GREEN and RED paths, all six baseline/prior-overlay identities, checkout GREEN identity, an identical new test file for RED/GREEN, and exactly two differing paths between RED/GREEN: password.go and its existing expectation test. Incremental patch SHA256 `d19ec6adb993f18eba11e16b7717fbb2f01e1a0c1fb0ebd28ee96f6bdaacc505` matches the stated freeze.

The source-derived expectations are23 new named terminal events,15 expected RED failure events (13 failing leaves including the standalone cancellation test), and23 GREEN passes. Existing selected coverage is22 service plus7 web named events, producing52 named events per GREEN mode with15 top-level tests. No remaining concrete source/test/controller blocker found. Execution receipts remain pending; this approval does not claim executed tests, timing acceptance, privacy completion, or a release gate.

## Traceability follow-up prelaunch review

Root identified that new SEC-005/DEC-006 test citations and QA-040/DEC-023 production comments can make docs/TRACEABILITY.md stale. Reviewed scripts/traceability/main.go, scan.go, evidence.go and README plus Makefile/CI freshness wiring. Approved a separate bounded root-only serial generator run after the current controller finishes: Go run with buildvcs=true, mod=readonly, p=1; only ./scripts/traceability; explicit checkout Git context and root; head29a2a27; output to an owned absolute artifact; old-document check and fresh-artifact check.

Without evidence/record-results flags, readEvidence returns nil immediately, so the generator does not invoke its evidence Git or Go-test subprocesses. Main reads spec/decision/legacy/source inputs and writes only the selected output; check reads the output, adopts its recorded head, regenerates and compares bytes without writing. scanTree excludes docs and hidden directories, uses os.Root reads, scans only regular supported source files, and binds Go comment citations to declarations. Generated output is deterministic for tree/head and preserves source spec statuses. It is citation inventory, not executed-test evidence.

Any generated docs/TRACEABILITY.md addition is an eighth proposal path and must receive its own source/hash/freshness qualification; it does not retroactively expand the seven-file native source binding or establish an eight-file runtime test claim.

## Independent completed native result review

Root reported the sole native controller process exited0. Independently parsed all18 receipts and their private actual stdout/stderr captures. Every capture's bytes, SHA256 and mode0600 match its receipt. All five full service/web package binary compiles passed; actual buildinfo captures independently confirm Go1.26.12, source revision29a2a2714bf426e642245fa445b905baaa4a36a9, vcs.modified=true and intended race modes. Format and vet passed with empty output.

The actual RED stream has exactly23 named terminals and the frozen15 expected failure events. Its13 failing leaves emit the intended Argon parameter-trace or canceled-padding diagnostic, rather than compile, panic, timeout, or setup failures. GREEN has45 service and7 web named passes in both normal and race modes,15 top-level tests per mode, identical normal/race name sets, and all23 new named events passing. Actual raw terminals equal the structured receipt terminals. No skips, race report, timeout or group-cleanup kill occurred; all owned groups were reported absent.

Independent final filesystem verification confirms all seven GREEN source hashes and the complete checkout inventory:2274 tracked base paths plus3 added test paths,2277 files exactly equal to BASE plus the frozen GREEN map. All seven protected prior worktrees'13703 source files and recorded Git metadata hashes remain unchanged. The entire pinned SDK's15066 file inventory and hashes still match. Temporary directories and test-binary directory are empty.

Disposition: no concrete source/test/runtime blocker remains for this scoped proposal. This is selected-suite evidence with full package compilation, not a whole-repository suite, timing/performance/privacy acceptance or release gate. The full protected unrelated inventory and private raw authentication outputs should remain local-only.

The actual traceability controller was reread and approved at SHA256 `0860fa07b1ffdc95fff72d04d553e056defb6cb672b8908f0086d04bcafd797e`, with frozen bindings and Go-binary identity, initial seven-map equality, fresh owned output absence, and original-document/Git/source preservation checks. Traceability execution/output and any final capsule remain to review.

## Final traceability/composition/capsule review

Root reported trace-controller exit0. Independent actual receipt review verifies old-check's expected exit1 and stale-document diagnostic, successful generation and fresh check, all output lengths/hashes, private mode0600 and absent child groups. The generated document is324562 bytes at SHA256 `243af10e844b51f8241fae34bf7acc6f4260172f43f23d8a9e48fb6011a1ca41`. Its seven changed lines comprise the base-head header and six citation cells: PER-016 and FR-014 gain the existing overlay's MFA departure test, SEC-005 and DEC-006 gain the new Argon trace test, and QA-040 and DEC-023 gain the production timing-limit comment citation. No status, requirement text, threshold or normative decision changes. The generator retains531 IDs,14 built-without-test citations,0 unknown IDs,0 duplicates and895/906 resolved legacy citations. The original checkout document and seven runtime source files remain unchanged.

All2277 source-map8 records independently match their actual file bytes, lengths, SHA256 and Git blob IDs. Reconstructed Git tree bytes independently produce runtime-seven tree `3fc9de73ce5461df9cfc6b20a74cff9738b8326f` and final-eight tree `953ff90f05dafaefad1e07a5ba95c326a81ee6a1`; all2276 non-TRACEABILITY files are identical between those trees. Against BASE, the final tree differs at exactly the eight declared proposal paths. A pure read-only unified-patch application reproduces all eight final target byte streams from BASE. Combined patch length62427 and SHA256 `ccee140e38edbae461cf4ba194856775b8ce177ca99ff0f120e782b4b8e7f6b7` match. No native suite was rerun or claimed for the whole eight-path composition; native-seven proof and separately generated-document freshness are composed explicitly.

Final receipt-only capsule:252640 bytes, SHA256 `68b9a331b6b8f867fa97d73220070475e2acb357b904b7cd8b7f4ada921559ee`. Every one of its31 payload members matches its manifest length/hash and complete local original bytes. All32 archive entries including manifest are unique, safe relative regular-file paths with mode0644; no links or traversal. It includes seven RED/eight GREEN postimages, patches/maps/proofs/controllers,18 native plus3 trace receipts/results, design and dependency references. Actual stdout/stderr, environment, SDK binaries/cache, databases, Git index, test binaries and the unrelated protected full inventory are excluded.

Final disposition: no concrete source, test, runtime, generated-document, composition or capsule blocker found. Review is complete. This root invocation owns isolated evidence publication only; the recorded foreign source/integration owners retain product integration authority. This report is scoped technical review, not formal release approval. QA-040/DEC-023 timing acceptance and actual minimum-server measurements remain pending; SEC-026/default-off/held policies are untouched.
