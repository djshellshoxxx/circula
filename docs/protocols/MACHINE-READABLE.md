# Machine-readable specification contract
Draft; no policy adoption. JSON models are intended to drive derived diagrams, not override existing approved specifications. Each model must carry a version, source revision and status. Use explicit IDs, typed edges, state transitions, decision predicates, exact integer arithmetic and stable error labels. Never execute arbitrary expression strings. Future executable expressions require a typed, bounded operator vocabulary.

## Validation layers
Strict UTF-8 JSON; reject duplicate keys, trailing data, nonfinite numbers, invalid Unicode and excessive resource usage before schema validation. JSON Schema 2020-12 validates structure; semantic validation must check unique IDs, graph endpoints, reachable states, terminal states, transition ambiguity, cross references, range and invariant consistency. No schema alone proves financial correctness. Reward amounts are canonical signed int64 decimal strings; expected amounts nonnegative. Factors use safe JSON integers in this draft fixture profile, not the full int64 invalid-input space. Controller version strings require uint64 range validation; other wide controller integers need a reviewed exact representation before general interchange.

## Coverage
Transaction state machine and settlement/controller/architecture graphs are initial recovered models. Graph condition labels are descriptive, not executable predicates. Coverage registry enumerates all 20 CPS volumes; missing models remain pending. Add sequence/message models, decision tables, typed expression trees, data relationships, authorization contracts, error catalogs, dependency graphs and invariant predicates where applicable. Generate Mermaid or Graphviz views from structured models; verify drift. No claims of complete model coverage.

## Evidence
Five existing controller SHA-256 fixtures independently recalculated with Python hashlib and big-endian struct encoding; all matched. Graph endpoint and terminal transition checks passed in authoring script. Reward schema signed range regex checked against eight boundary/lexical cases. Full JSON Schema validator execution, duplicate-key rejection tests, negative controls, Go adapter execution and independent review remain pending. No production code changed.

## Executed qualification checkpoint — 2026-12-14

CPS-EXEC-001 / CPS-EXEC-002 (bounded existing fixture slice). Tested source tree `8793eae379d517fa7577a5890f42c37ed8634b1f`; original head `64d483606da0c20b659f77f5e1c11301b470dfb7`. Frozen main recovery anchor unchanged. PR #167 remains draft. Main TODO, draft mission and open PR inventory reviewed; no conflicting claim found in available records. No changes outside docs/protocols.

The execution environment could not resolve raw.githubusercontent.com. Reconstructed the retrieved files locally and compared Git blob SHA-1 values against the connector's exact-commit file metadata: all ten executed input/code/schema blobs match the tested source tree. Python 3.13.5 and already-installed jsonschema 4.26.0; no dependency or runtime changes to Circula. From docs/protocols run:

```sh
python -m unittest discover -s conformance -v
python conformance/reference.py
python conformance/schema_qualification.py -v
```

The last command explicitly requires an offline environment with a trusted jsonschema 4.x installation; it is a separate qualification entry point, not part of the default unittest discovery or existing hosted CI. Missing dependency fails visibly.

Results: five original unit tests passed; eleven reward vectors evaluated and matched; transaction model semantic check passed. New schema qualification suite: seven test methods passed (74 parameterized subcases), covering three Draft 2020-12 metaschema checks, four existing JSON instances, graph/transition integrity and strict decoding. All three existing schemas validated their corresponding fixtures even before the fixes; fixture-only testing was insufficient. The new suite reproduced twelve failing subcases before correction: ten noncanonical 19-digit amount encodings with leading zeroes (input and expected fields), two source SHA strings with trailing newline. Corrected the amount pattern and both baseline patterns; all twelve previously failing subcases now pass. The negative transition cases use structurally valid input, unlike the original dangling-edge unit test, which also contains malformed fields. Neither economic rules nor fixture expected values changed.

Commit sequence: test `b566c6d193e7180291ebf35f54affecea6e622b4`; reward schema `bd7a2bebab882d93fc9f92b2cb61785636b7bea9`; transaction schema `88ae9bac5c45c814ea2546d7abe78c3c00c1e97a`; graph schema `8793eae379d517fa7577a5890f42c37ed8634b1f`. Hosted CI at the original head reported success; hosted CI at the tested tree was queued when inspected. Neither result proves independent Python conformance is a hosted gate.

Next: CPS-EXEC-003 independent controller evaluation and canonical replay hash verification, plus schemas for controller vectors and coverage registry (no schemas yet for these two assets). Then Go adapter against pinned source, mutation and stress testing, source reconciliation and expanded model coverage. Full schema coverage, Go conformance, independent review, formal proofs, and release qualification remain open. The explicit schema test suite is separate from reference.py's deliberately conservative "schema_validation": "not_run" output; that runner itself does not invoke schema validation.

## CPS-EXEC-003 — controller replay checkpoint (2026-12-14)

Bounded independent Python replay of the existing, unadopted controller candidate. Frozen source `29a2a2714bf426e642245fa445b905baaa4a36a9`; controller.go blob `71e5c6640a94c1d88ad536ce3935429320ba2e51` (also matched main when inspected), arith.go blob `bba67ca416d59693d0d5795cfbe0375ca6fe613f`. Reviewed the current coordinator state blob `64c98366766f499e03c9c7b6635425bc13f0ae82` (73 task entries), open PR inventory and draft discussion; no overlapping CPS claim identified. The separate application coordinator and PR #163 retain ownership. No new economic policy or implementation activation.

Tests-first local import failure (missing controller module), then 11 controller unit tests passed. All five original fixtures matched complete expected change, next memory and canonical SHA-256 hash. Fixed-seed 606: 5,000 generated single-category cases, two replays per case, input immutability, relative step cap, bounds, pause and small-cohort invariants checked. Four isolated local code mutations each detected by a targeted test (negative floor instead of truncation, ignored pause, ignored observation presence bit, omitted weight clamp). Restored exact source and reran all 11 tests successfully. These are generated invariant checks and targeted mutation controls, not coverage of all state space or independent reviewer approval.

Exact test source commit `be4c6df03ebbdce39a9dc244736ac97ffc798fdc`; test commit `b082d82b707d34971675cceefd87771cdfa34cbd`. Direct raw GitHub download failed DNS; reconstructed original files from connector content and verified all four executed blob hashes against the exact test source revision:
- controller.py: b6ae219c5cc3561f26e0731d4b1de83ecf525db2
- test_controller.py: 1d673ec5d677114d47196522d883e86bcd85ced4
- reference.py: dec7e6adef6c8bb1dcb41269c087943a75749dc8
- controller-vectors.json: 625a4b2adc6ec19b46e7a581f76cafd883b6024a

Python 3.13.5; from docs/protocols: `python -B -m unittest discover -s conformance -p test_controller.py -v` (equivalent to the executed `python -B -m unittest test_controller -v` from conformance); `python conformance/controller.py` yields five matches. No new dependency. Prior checkpoint head de7c246 hosted CI succeeded; the new head is not yet qualified by hosted CI and no full application suite was rerun here.

Profile limits: canonical uint64 version strings, safe JSON integers for other input fields, explicit present fields (not Go's permissive decoding defaults), strict UTF-8, exact intermediate arithmetic. Go platform-dependent int range and complete signed int64 invalid-input/overflow coverage are not represented. Existing vector envelope only expresses one category per expected change; replay internally supports more, but multicategory and Unicode ordering are not qualified by these tests. The hash intentionally ignores valid unknown observations and false breach entries; true unknown breach names are encoded. This preserves recovered behavior, not a decision that this is an authorization digest. No scheduler or window progression semantics proved. Candidate results do not change any real rewards.

Next: CPS-EXEC-003 remaining controller JSON Schema and coverage registry schema, byte-level multicategory/Unicode/uint64 fixtures, then CPS-EXEC-004 Go adapter differential qualification on exact frozen source. Go 1.23.2 is present locally, but the repository specifies a newer toolchain and no Go execution is claimed. Preserve all original expected values and production scope.

## CPS-EXEC-002 / CPS-EXEC-003 — remaining existing schema coverage (2026-12-14)

Bounded structural qualification now covers the two previously unschematized assets: [controller vectors](controller-vector.schema.json) and [coverage inventory](machine-readable-coverage.schema.json). The latter describes the existing 20-volume registry; it does not certify completeness. The controller profile is intentionally single-category, matching its existing singular expected change field. Existing policy, fixture results and application behavior remain unchanged.

Source and ownership: main `29a2a2714bf426e642245fa445b905baaa4a36a9`; initial draft head `273d48f39114774061e0da3686acbc0b303df4fc`; coordinator state blob `64c98366766f499e03c9c7b6635425bc13f0ae82`. Inspected current main TODO, coordinator records, open PR inventory and draft discussion; no overlapping CPS ownership claim identified. Previous head's hosted ci workflow completed successfully; this does not establish execution of the new offline suite.

Local execution: Python 3.13.5, existing jsonschema 4.26.0, no new dependency. Direct GitHub git access failed DNS; reconstructed two fixture files and the shared strict JSON reader, verifying exact Git blob hashes `625a4b2adc6ec19b46e7a581f76cafd883b6024a`, `0459bfc29810e96394133b0a3db2beef241b8928`, and `dec7e6adef6c8bb1dcb41269c087943a75749dc8`. Test-first run failed with five missing-schema errors. Added two schemas; both metaschemas and existing fixtures validated, all five test methods passed (37 parameterized subcases plus other assertions). Separate local deterministic check compared uint64 decimal-string schema validity with integer bounds for 11,001 samples (1,001 adjacent to 2^64, 10,000 seeded random values). Zero mismatches. Two targeted local schema mutations (replace uint64 regex with unbounded decimal digits; remove registry status/available constraint) triggered five and one failed assertions respectively. Restored the original files and all five tests passed again. The sampling and mutation harnesses were ad hoc local checks, not new persistent test cases.

Reproduce the persistent tests from docs/protocols with trusted jsonschema 4.x installed:
```sh
python conformance/extended_schema_qualification.py -v
```
The suite is deliberately explicit, outside default unittest discovery, preserving the existing no-extra-dependency reference runner. Exact tested source head `24d0c88eed5490c9bd7a0a190ff746914695e0cc`: test blob `b77125547cdc7050b0831b040f95aa3c658449b0`, controller schema blob `12df268ad7e43cdbe209ef5a3ffa0b0c005ca0ba`, registry schema blob `a4afc2f3d74fe5acacbcf22a7bf6bd153240ee3e`. All three published blobs match the locally tested bytes.

Limits: schema validation is not economic replay or authorization. Stale policy versions, category key equality, byte-length/order, dependent numeric ranges and expected-result comparisons still require the existing semantic evaluator. JSON decoding must precede schema evaluation. The coverage registry semantic check enforces exactly one of each CPS-000 through CPS-019; its asset allowlist is the recovered current inventory and must be reviewed/expanded as assets are added. Neither existence on an arbitrary filesystem nor correctness of an asset's claimed coverage follows from schema validation. No new private data or undisclosed designs are included.

Next: multicategory and UTF-8 ordering replay vectors, then Go/Python differential adapter. Native Go remains blocked locally by Go 1.23.2 versus the repository's newer required toolchain and GitHub DNS failure. Hosted conformance execution, cross-validator portability, wider integer coverage, independent review and complete volume coverage remain unqualified. No production, policy, ledger architecture, integration or automation changes.

## CPS-EXEC-004 — first cross-language controller execution (2026-12-14)

Bounded differential qualification of the existing unadopted CPS-006 controller. Main recovery anchor remains 29a2a2714bf426e642245fa445b905baaa4a36a9. Initial draft head 37a5684a2cf243a3a321bad9780bf0a5bbf57112 was open, draft, 37 commits ahead and zero behind main; hosted ci reported success. Reviewed main TODO, coordinator state blob 64c98366766f499e03c9c7b6635425bc13f0ae82, draft MISSION.md, open PR inventory and empty draft discussion. This round takes only the disjoint CPS-EXEC-004 documentation/conformance slice; no application or integration ownership is assumed. PR #163 remains unadopted.

Actual local execution: direct git download still failed DNS, and the available toolchain is Go 1.23.2 linux/amd64 rather than the repository's required 1.26.12. To unblock a narrowly scoped test, reconstructed the two dependency-free Go source files and three Python/fixture files in an isolated temporary module with the same module path and an explicitly reduced Go version declaration; no repository go.mod or production source changes. Verified exact Git blob hashes before attribution:
- internal/econ/controller.go: 71e5c6640a94c1d88ad536ce3935429320ba2e51
- internal/econ/arith.go: bba67ca416d59693d0d5795cfbe0375ca6fe613f
- conformance/controller.py: b6ae219c5cc3561f26e0731d4b1de83ecf525db2
- conformance/reference.py: dec7e6adef6c8bb1dcb41269c087943a75749dc8
- controller-vectors.json: 625a4b2adc6ec19b46e7a581f76cafd883b6024a

New offline adapter (fbbe922ff821dc8e38a212e20193dd2680227cd4, blob 3c89bc27e0862858030e0f97805fc30202be96d0) calls actual recovered Go Step; build tag ignore keeps it out of ordinary package discovery. Differential harness (e6cef2d2b2235f198e90275329542891734cd76a, blob e6ffec01ebdd75b3bfd98caa65323495963400d2) compares complete candidate fields, ordered changes, next memory and digest, with exact uint64 conversion. Both published blobs match executed bytes. Results: 1,010 successful comparisons (five original fixtures independently qualified before comparison, four explicit multicategory version-boundary cases, one map-order permutation, and 1,000 fixed-seed generated six-category cases); six invalid semantic cases rejected by both, with exact expected Go error strings. Seed 167006. Unicode composed/decomposed IDs, BMP versus supplementary-plane ordering, 64-byte ID acceptance and 68-byte rejection, both directions, signed safe-profile errors, map ordering, missing observations, guardrails, pause, warmup, saturation and uint64 versions included. One local Go mutation reversed the true-breach-name sort; harness failed at unicode-version-0 with exit 1. Restored source blob and reran original adapter successfully (1,010/6). No production fix was necessary in this slice.

Reproduce from a repository checkout using its declared toolchain:
```sh
go build -o /tmp/cps-controller-adapter docs/protocols/conformance/controller_adapter.go
python -B docs/protocols/conformance/controller_differential.py /tmp/cps-controller-adapter
```

The adapter is an offline trusted synthetic test utility, not a strict external JSON parser, API, authorization mechanism, or activation command. The existing portable fixture profile is not widened: only the explicit version fields cross the Go wire as full uint64 numbers, via Python's exact integers; the adapter's internal wire format is not a public protocol contract. Generated windows above int32 max require 64-bit Go int; 32-bit portability remains unqualified. No hosted differential execution, full module build, reward Go adapter, independent reviewer approval, full signed int64 overflow coverage, persistent multicategory fixture envelope/schema, or formal proof is claimed. Local evidence is for the isolated two-file Go source slice only, not application release qualification.

Next: Go reward adapter, full signed-boundary/overflow cases and multicategory portable fixture schema; then typed executable mathematics and decision tables. Keep the existing application, governance, privacy and ledger architecture unchanged.

## CPS-EXEC-004 — reward cross-language execution (2026-12-14)

Scope: existing unadopted CPS-007 pure reward calculation only. Frozen main `29a2a2714bf426e642245fa445b905baaa4a36a9`; initial draft head `5dabb3f9b05cabf1f7c94e268150f1f0c059f916` open/draft, 40 ahead and zero behind main. Hosted ci at that exact initial head reported completed/success. Inspected main TODO, MISSION.md, draft discussion, PR #163, coordinator state blob `64c98366766f499e03c9c7b6635425bc13f0ae82` and worker ownership; no conflicting CPS task found in those records. Open-PR search returned an empty list despite direct PR retrieval, so it is not evidence of an exhaustive inventory. Rechecked head and coordinator before publication. No activation or integration ownership assumed.

Direct git access still failed DNS. Reconstructed five source/fixture files locally and verified their Git blob hashes against the exact starting draft commit:
- internal/econ/reward.go: `f1ca93a2a346428c99cc15a6a097c88237787496`
- internal/econ/arith.go: `bba67ca416d59693d0d5795cfbe0375ca6fe613f`
- conformance/reference.py: `dec7e6adef6c8bb1dcb41269c087943a75749dc8`
- reward-vectors.json: `3f83500ae692134517f1e59901650e82f613f8d7`
- reward-boundary-vectors.json: `807f8ad71058ed710c9443952177000edd85c8fd`

Go 1.23.2 linux/amd64, isolated temporary module using the repository module path; no production go.mod edits. Existing Python reference evaluator unchanged. New offline adapter `a281b13612a6b27885417df5346695baac6c2b46` (blob `4115cf7f2a02706648f13fd416626ca4f5caab80`) and differential harness `344665f767856ee4dc1f9fd4e827d1f4f3ea5f1c` (blob `cf54621cdc6aeb09f90abc80bcae9db18ebda992`) were locally executed and published with matching blob hashes.

Results: 2,103/2,103 portable-profile comparisons matched (11 original fixtures, 42 signed base/cap combinations, 30 factor-boundary cases, 20 exact overflow-neighbor cases, 2,000 fixed-seed generated cases; seed 167007). Both success outputs and stable input/overflow errors compared exactly. A further 18 Go-only cases with factors outside the portable safe JSON integer range were correctly rejected. One local mutation changed strict cap comparison from < to <=; the tie fixture detected the changed binding reason (expected member, got budget), exit 1. Restored and verified the original Go source hash. Isolated go vet passed; rebuilt with -race and reran all 2,121 cases successfully. Race instrumentation is not concurrent stress qualification.

Reproduce in an actual checkout with its declared toolchain:
```sh
go build -o /tmp/cps-reward-adapter docs/protocols/conformance/reward_adapter.go
python -B docs/protocols/conformance/reward_differential.py /tmp/cps-reward-adapter
```

Limits: offline synthetic trusted-input adapter, not a hardened public JSON endpoint; the existing portable factor encoding is not widened. No exhaustive int64 proof, production reward integration, full application build, independent reviewer sign-off or required Go 1.26.12 execution is claimed. Hosted conformance execution is not established by preceding CI success. Both controller and reward differential milestones now have bounded local execution evidence. Next: persistent multicategory controller fixture envelope/schema, typed mathematical expressions and executable decision tables, wider source reconciliation and formal invariant checks. No change to production, policy, or ledger architecture.

## CPS-EXEC-004 — persistent multicategory replay fixtures (2026-12-14)

The separate [multicategory fixture profile](controller-multicategory.schema.json) and [fixed synthetic vectors](controller-multicategory-vectors.json) preserve the existing single-category fixture and its schema unchanged. Four UTF-8 ordered category IDs (composed/decomposed, BMP and supplementary-plane), uint64 maximum version, simultaneous increase/decrease, category guardrail, pause, low cohort and missing observation. Three expected candidates were derived by explicit arithmetic and their SHA-256 digests constructed independently using Python struct big-endian packing; they were then compared against the unchanged replay implementation. No economic policy is adopted.

Reproduce offline with trusted Python jsonschema 4.x and referencing installed:
```sh
python -B docs/protocols/conformance/multicategory_qualification.py -v
```
Both schema metaschemas checked; local registry resolves the synthetic .invalid identifier to the existing local schema, without network access. JSON Schema handles structure; strict JSON and replay handle duplicate keys, ordered category IDs, UTF-8 byte-length, cross-field constraints and exact expected results. Tests: 5/5 methods passed, 3 fixed vectors plus 3 map-order replays, 5 structural negatives, 9 semantic negatives and 4 malformed JSON inputs. Exact reconstructed source blobs: controller.py b6ae219c5cc3561f26e0731d4b1de83ecf525db2; reference.py dec7e6adef6c8bb1dcb41269c087943a75749dc8; controller-vector.schema.json 12df268ad7e43cdbe209ef5a3ffa0b0c005ca0ba. New locally tested blobs: schema 70458957ebf3e9137eb2b1853c297e76b1ae0425; vectors 398c61c4442743c8591e283bb76ff75c27bc9ae8; qualification 540a81e4540f54eef89b86f73e35f87cb262f805.

Starting head 852280bc9836ddc548e996533639574f01982ea8; main 29a2a2714bf426e642245fa445b905baaa4a36a9; initial hosted ci completed/success (run 49321485603), not evidence of new-suite execution. Open PR inventory, draft discussion, MISSION.md, main TODO and coordinator state blob 64c98366766f499e03c9c7b6635425bc13f0ae82 inspected; no overlapping CPS ownership identified. Direct git DNS failure persists. This round did not execute the new fixed vectors against Go, run the full app suite or obtain independent review. The fixed fixture profile is not an activation or public API contract. Next: register the new assets in the coverage inventory/allowlist, execute them against the existing Go adapter, and advance CPS-MODEL-001 typed exact mathematics and CPS-MODEL-002 decision tables. No production or policy changes.

## CPS-MODEL-001 — first executable reward mathematical model (2026-12-14)

Recovered existing unadopted CPS-007 arithmetic only, pinned to main 29a2a2714bf426e642245fa445b905baaa4a36a9: internal/econ/reward.go blob f1ca93a2a346428c99cc15a6a097c88237787496 and arith.go blob bba67ca416d59693d0d5795cfbe0375ca6fe613f. The typed JSON expression tree defines exact uncapped and capped amounts, input ranges and pre-cap overflow handling. Binding reason remains in the earlier reference evaluator; a decision table is pending. No policy adoption. The interpreter uses a finite integer-only vocabulary, backward references, depth/node limits and bounded intermediate integers, not arbitrary source expressions. Schema and strict JSON decoding must precede semantic validation; offline qualification only, not a hardened untrusted API. The coverage inventory now includes the existing multicategory artifacts and missing schema references plus the new math assets; three of twenty volumes have partial machine models, none is certified complete.

Executed Python 3.13.5 with installed jsonschema 4.26.0: eight test methods passed; eleven original vectors matched their amount/error projection and the unchanged Python reward reference matched their full outputs. 3,000 deterministic generated cases (seed 167701) matched a separate Fraction arithmetic oracle, including zero, invalid ranges, maximum signed integers and cap/overflow boundaries. Six structural negatives, six semantic negatives, three arithmetic/resource negatives, two registry negatives, three intentionally mutated model controls (divisor, budget, overflow range) and input-order permutation passed. These are bounded synthetic comparisons, not a formal proof or independent review. Exact reconstructed reference and fixture hashes: dec7e6adef6c8bb1dcb41269c087943a75749dc8, 3f83500ae692134517f1e59901650e82f613f8d7, 807f8ad71058ed710c9443952177000edd85c8fd. Original coverage registry and schema were also reconstructed with matching blobs 0459bfc29810e96394133b0a3db2beef241b8928 and a4afc2f3d74fe5acacbcf22a7bf6bd153240ee3e. New locally tested blobs: exact-math.schema.json cfcbdc4868507f6b6bac1581bf451c6a8ca9e83c; reward-math.json 4eef87255f3558deabfbda37750167205ad0ef12; machine-readable-coverage.json 5b529974b0fcd88d2a83a6208407ae92f6bb3152; machine-readable-coverage.schema.json 35961bbca4adc2b9cd778ea567fe3a46da4a8050; conformance/exact_math.py 6cc7114b87f5673c0caa3a2a1f484a24bb17f323; conformance/math_qualification.py 01471cf9f9739d6b7ff8d200b41cbf305e3c8fba.

Reproduce from checkout with trusted jsonschema 4.x:
```sh
python -B docs/protocols/conformance/math_qualification.py -v
```

Starting head 1709c428c8b3c9200918a0819b22e450e4b907be, main unchanged, hosted ci at starting head completed/success; no evidence that it executes the new offline suite. Main TODO, draft MISSION.md, open PR list and discussion, and coordinator branch 814b82edced2f9950c7c5f8b8864f675bde128ab state blob 64c98366766f499e03c9c7b6635425bc13f0ae82 reviewed; no CPS overlap found. Git clone DNS still unavailable. No new native Go run this round; fixed multicategory fixtures still need Go replay. Next: qualify binding precedence as a decision table, controller exact expressions (including signed truncation), execute persistent multicategory Go vectors, and derive diagrams. Independent review and all-volume reconciliation remain pending. No production or architecture changes.

## CPS-MODEL-002 — recovered reward cap decision table (2026-12-14)

The [unique-hit decision table](reward-binding.json) captures existing strict cap precedence in internal/econ/reward.go (main 29a2a2714bf426e642245fa445b905baaa4a36a9, blob f1ca93a2a346428c99cc15a6a097c88237787496). It applies only after successful uncapped computation and overflow validation. Negative allowances normalize to zero. On ties the earliest minimum wins in uncapped/member/category/budget order. The four rows encode the condition that every earlier operand is strictly greater and every later operand is greater than or equal to the selected operand. Therefore a finite nonempty set of these four integers has exactly one earliest minimum; the rows are disjoint and collectively exhaustive on the stated domain. This is a paper argument, not a mechanized proof. No economic policy adopted.

Python 3.13.5, jsonschema 4.26.0: 6/6 methods passed, including 1,715 order/boundary combinations, 3,000 seeded random cases, 96 row-order replays, four schema negatives, four invalid-domain cases and three schema-valid mutations detected. Reference evaluator reconstructed with exact blob dec7e6adef6c8bb1dcb41269c087943a75749dc8. Tested blobs: table bd725b55bcc1d1b641e91bf5456a5bd9f16cb977; schema d48a77b2fcc4ac3af60d63052c8ef8939effaa0c; harness 7a095f121037001c7ce4b8d73375759b65b38fad. Schema validation precedes evaluation. Arbitrary schema-valid tables are not guaranteed correct; semantic qualification is required. This is offline tooling, not a public endpoint or an integrated full reward interpreter.

Reproduce with trusted jsonschema 4.x:
```sh
python -B docs/protocols/conformance/binding_qualification.py -v
```

Starting draft head 527bb0c04d8557af89e8f78bdb24c3245e49db39; main unchanged. Hosted CI run 49347778843 completed/success at starting head, not evidence of this new suite. Direct PR list, MISSION, main TODO and coordinator state blob 64c98366766f499e03c9c7b6635425bc13f0ae82 (73 tasks, no overlapping CPS entries) inspected. Coverage inventory updated without claiming complete volumes. No native Go replay or independent reviewer sign-off in this slice. Next: combined exact-math/table replay, controller math (signed truncation), persistent multicategory Go replay, generated diagrams. No production or architecture changes.

## CPS-MODEL-001/002 — integrated reward-model replay (2026-12-14)

The existing recovered integer expression model and unique-hit cap decision table now compose into a full offline CPS-007 result (uncapped amount, capped amount, binding, or typed input/overflow error). Wire validation precedes arithmetic; model provenance must agree; overflow must precede cap selection; the independent amount computations must agree. This is conformance tooling for the unadopted reward core, not production integration or a new economic rule.

Reproduce from checkout using trusted Python jsonschema 4.x:
```sh
python -B docs/protocols/conformance/binding_qualification.py -v
python -B docs/protocols/conformance/reward_model_qualification.py -v
```

Executed Python 3.13.5 with jsonschema 4.26.0: existing binding suite 6/6 methods passed; new composition suite 7/7 methods passed, with 11 fixed vectors (both envelopes validated against the recovered schema), 5,250 Cartesian boundary cases, 5,000 seeded generated cases (seed 167703), two explicit overflow/zero-factor checks, 11 malformed wire inputs rejected, three inconsistent-model controls rejected and one coherent wrong-divisor mutation detected by the separate reference oracle despite internal amount agreement. 10,263 baseline full-result comparisons; no claim of exhaustive proof, cryptographic authentication of models or independent human review. The three metaschemas were checked. The evaluator's model schema validation is a prerequisite, not a public untrusted-input API.

Direct GitHub checkout failed on DNS resolution. All ten reconstructed inputs were verified against Git blob hashes at starting head: reference.py dec7e6adef6c8bb1dcb41269c087943a75749dc8; exact_math.py 6cc7114b87f5673c0caa3a2a1f484a24bb17f323; binding_qualification.py 7a095f121037001c7ce4b8d73375759b65b38fad; reward-math.json 4eef87255f3558deabfbda37750167205ad0ef12; reward-binding.json bd725b55bcc1d1b641e91bf5456a5bd9f16cb977; exact-math.schema.json cfcbdc4868507f6b6bac1581bf451c6a8ca9e83c; reward-binding.schema.json d48a77b2fcc4ac3af60d63052c8ef8939effaa0c; reward-vector.schema.json 50530797df270442f64c5005439a9b58a60dc20c; reward-vectors.json 3f83500ae692134517f1e59901650e82f613f8d7; reward-boundary-vectors.json 807f8ad71058ed710c9443952177000edd85c8fd. New tested and uploaded blob: reward_model_qualification.py f298305ba616ceba55130c2f1d49d9d0dbb737a4.

Starting PR #167 head ced80642c31ed57d931eaa5658e80b044d90b8a5; main 29a2a2714bf426e642245fa445b905baaa4a36a9. Starting hosted CI run 49359654460 completed/success, not evidence of execution of this new suite. Direct open PR inventory (five), MISSION.md, main docs/TODO.md and coordinator state (branch head 814b82edced2f9950c7c5f8b8864f675bde128ab, state blob 64c98366766f499e03c9c7b6635425bc13f0ae82, 73 tasks and explicit worker ownership) inspected; no overlapping CPS ownership identified. No changes to production, policy, coordinator, or ledger architecture. No new Go execution this round. Next: controller exact expressions with signed truncation, fixed multicategory native Go replay, deterministic diagram generation, mechanized proof and wider volume reconciliation.

## CPS-MODEL-001 — staged controller integer arithmetic (2026-12-14)

Recovered four arithmetic stages from main 29a2a2714bf426e642245fa445b905baaa4a36a9, controller.go blob 71e5c6640a94c1d88ad536ce3935429320ba2e51, arith.go blob bba67ca416d59693d0d5795cfbe0375ca6fe613f. [controller-math.json](controller-math.json) expresses raw error, EWMA (checked products and sum, truncation toward zero), movement (exact wide product before quotient, checked result and relative cap), and final bound/delta. The stages are called only on applicable branches; decision gating remains in the qualification projection, not yet a declarative decision table. Inputs are prevalidated signed integers; this is not full controller validation, canonical hash generation, or activation logic. The existing reward expression profile is unchanged.

Executed the same JavaScript evaluator and qualification functions in an isolated V8 runtime using BigInt, with five original plus three persistent multicategory fixtures read at starting head 214bbf4289f2fab08246805729c8e6c7d20fce18 (fixture blobs 625a4b2adc6ec19b46e7a581f76cafd883b6024a, 398c61c4442743c8591e283bb76ff75c27bc9ae8): 8 fixed vectors, 17 category-level full change and next-memory projections, 4000 generated scalar stage comparisons against a separate magnitude-quotient/clamp oracle (seed 167704), 2 explicit signed/wide-product cases, 5 invalid-domain/overflow controls and 4 deliberately corrupted arithmetic models detected. Reproduce with Node.js: `node docs/protocols/conformance/controller_math_qualification.mjs`. No native Go replay, JSON Schema validation of this new model, strict wire decoding, independent review or full controller proof is claimed. The offline runner uses trusted repository JSON and rejects unknown expression operators/fields; a strict schema and coverage-registry entry remain next. Direct Git DNS failed; starting CI run 49372247142 completed/success, not evidence of this slice. Main TODO, draft PR discussion, open PR search and coordinator state (73 task records, blob 64c98366766f499e03c9c7b6635425bc13f0ae82) inspected; no overlapping CPS task found. No runtime or policy changes.


## CPS-MODEL-001 — controller arithmetic structural preflight (2026-12-14)

Added controller-math.schema.json (Draft 2020-12) for the existing four-stage recovered CPS-006 profile. It fixes the stage/input/definition inventory and order, rejects unknown fields, requires canonical hash syntax and decimal string literals, and restricts expressions to binary arithmetic or typed leaves. The separate offline preflight checks ordered variable scope, signed int64 literal range, depth and node count. This checks structure and model well-formedness, not formula correctness or source authentication. The model itself is unchanged; the coverage registry now includes the model and schema under CPS-006, still partial (3/20 partial, 0/20 complete).

Executed with Python 3.13.5 and jsonschema 4.26.0: five test methods passed, 17 structural negative cases, six schema-valid semantic negatives, six strict JSON negatives, two registry negatives rejected; both metaschemas and the unchanged model validated. Reproduce: python -B docs/protocols/conformance/controller_math_schema_qualification.py -v. The standalone JS arithmetic runner is unchanged and is not automatically gated by this preflight; run preflight separately first. No new Go replay or arithmetic execution, independent review, or mechanized proof this round.

Git checkout failed DNS; reconstructed and verified existing model blob 34975284c7e8caaa05528e807351b4d7875d2e00, reference.py dec7e6adef6c8bb1dcb41269c087943a75749dc8, prior registry 04e4addba758509fb0de78b8efafe6a6a4d14e81 and schema 6102bb75c09d5f888bf318993186bdfab4be6a4d. Locally tested new blobs: controller-math.schema.json 904b674710e3cc5d64a2746174b7ccb91c14408b; machine-readable-coverage.json 6acbce2d9e2eeee79a3babfd5a1380db506d4569; machine-readable-coverage.schema.json 2ab9f7daf5395702550ac489af413fc551772a2d; conformance/controller_math_schema_qualification.py c893d7c5c244437e19625750e6ac8878a4c58b64.

Starting head 0d04e3198cfed8ddc38ce2b9ca1e3f7901ad6664, main 29a2a2714bf426e642245fa445b905baaa4a36a9. Prior CI run 49383857514 completed/success (not evidence of this suite). Reviewed PR status/discussion, open PR search, MISSION, main TODO and coordinator state (73 tasks, blob 64c98366766f499e03c9c7b6635425bc13f0ae82); no CPS overlap identified. Next: integrate strict preflight with standalone runner qualification, recover controller guardrail decisions and replay persistent vectors against Go. No production or policy changes.
