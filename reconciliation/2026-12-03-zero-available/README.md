# PER-013: zero available credit is an ordinary visible state

December3,2026 Pacific. Prepared dashboard correction adds “No credit available right now.” only for exact integer-zero available credit, alongside the unchanged formatted numeric amount. It is ordinary text, not an error. Positive, one-minor-unit, negative, debt and reservation semantics remain unchanged. No service/domain/money/auth/ledger/policy/default or locale behavior changes.

Current prepared tree: `f1eed0594aae933660876dd8f1b7d1182169a5a4`. Exactly three presentation files change over the preserved prior14path candidate, plus one new HTTP test: balanceCard.NoCredit reads raw Available==0; dashboard retains its numeric strong element and conditionally appends a normal span; English adds ONE key dashboard.no_credit. Every preexisting catalogue entry, including the prior two amount-format hints, is retained. No whole-catalogue replacement is appropriate for the separately owned practical candidate.

## Actual native qualification

[Final run47234288622](https://github.com/djshellshoxxx/circula/actions/runs/47234288622), job144709153744, readonly QA `c584c1e818cbde6e1681b012242c082fabc5ae1e` completed SUCCESS. Linux/amd64 Go1.26.11 CGO1/GOWORKoff, correct GOMOD, HOME/default checksum database preserved, explicit compilation Git binding/-buildvcs=true and cleared runtime selectors. Complete internal/web package compilation preceded execution of ONLY TestZeroAvailableCreditHTTP and its nine cases.

| Stage | Actual result |
|---|---|
| RED normal compile/run | compile0/15.550s; testexit1/1.518s; six subcases PASS, three exact missing-copy assertions FAIL plus parent FAIL; zero skips |
| GREEN formatting | gofmt exit0, empty output; no source rewriting |
| GREEN normal compile/run | compile0/4.275s; ten named PASS0FAIL/SKIP;1.168s |
| GREEN race compile/run | compile0/65.866s; same ten named PASS0FAIL/SKIP/race warnings;14.547s |
| Complete web vet | exit0/8.233s |

The ten named results are one parent plus nine subcases, repeated in two GREEN modes; not twenty unique tests or the full package test suite. Fixtures cover positive balance, debt with credit remaining, one unit remaining, reservation with remaining credit, negative available after a fixture limit reduction, and three ways to reach exactly zero (postings, reservations, both). Fixed expected integer values and exact displayed amounts are checked. Dashboard HTTP GET preserves sampled Balance/ReservedOutgoing/Available fields; not wholeDB/audit byte invariance. Rendered-markup visibility guards do not replace computed browser/screen-reader/manual acceptance. Whole PER-013, especially history keyboard reach, remains partial.

RED tree92f28b851f1db9d6f4b8e1c38fc251ec7105bd69 and GREENf1eed retain the SAME5321-byte test SHA198f31ba51509e8b818a57b905d27d0682fd78eca74b788f0a029eb7d32714ed. GREEN composition is unreachable until complete expected RED validation. All2246 source entries, real HEAD/index/config and test hashes stayed exact within each stage; only the three intended production paths change between RED/GREEN. All45 owned command groups absent/private runtime removed. Binaries are runner-recorded bindings, not uploaded/outside-host executable rehashes: normalce1e6eceed4add66d3b9c87b80ee023af4a177a76b1cdc299e230ad5b550ec83; race6727ca4ca2c2f61b518232e3eab9e303180e52092da9aa15632a5fe2e116613a. No full suite/browser/Mac/Windows/current-main/formal qualification is inferred.

## Preserved first failure and repair

[Attempt1 run47232641650](https://github.com/djshellshoxxx/circula/actions/runs/47232641650), job144703444707/QA8fe2bf5b00755080d53918f99dd68bd881c56961, genuinely compiled normal web in19.201s and produced the same expected missing-copy RED (six passes/four named failures including parent;1.316s). It then applied the staged fix but correctly failed the formatter gate: gofmt exit0 with only the new test filename on stdout. NO GREEN compile/tests/race/vet occurred in that attempt; it is not relabeled as a pass.

Pinned Go1.26.11 formatter was extracted from a66999944-byte SDK archive matching prior verified official SHA9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec. Only go/bin/gofmt extracted (SHAcae643e8d7891e50a4088102d84e157010d789b5292b89e87be488ccbcc0f2e5); no local compiler/SDK/cache readiness inferred. The repair removes exactly eight ASCII spaces around two raw-string concatenation operators. All assertion/fixture logic and every quoted/raw literal are identical; the strict formatter gate remains. Old test7ba333 and all first-attempt records are retained. Earlier URL/test-name/hash-order drafts were corrected BEFORE any Go execution, not product REDs. Initial metadata-only write-tree missing-blob and local formatter diagnostic/token-guard history are explicitly recorded; no source/test evidence was silently discarded.

## Privacy, integrity and components

Static review caught a concrete existing login-helper failure path that could print a rendered form/CSRF into test output. BEFORE native execution, QA was corrected to keep focused raw streams private until full expected-outcome validation. Unexpected failures publish fixed diagnostics and hash/byte counts only; qualified RED/GREEN JSONL is exact raw data. The actual artifacts contain no private captures, DB/session/cookie files, secrets, profiles, binaries or toolchain. No observed disclosure is claimed.

Two original ZIP components are preserved separately to avoid duplicating large native snapshots in the small code/evidence capsule:

| Component | Bytes | SHA256 | Members |
|---|---:|---|---:|
| attempt1-original.zip (artifact15785234816) |485621|fb7f866f03a2b26f92fa8238ae4c64a2f4009d77d7f684bb2f7f6bd99cef703a|71|
| attempt2-original.zip (artifact15789010784) |612068|f0c3cde65cb67466c9f4a182eb7ad32c82f051a88630651f3365f53714cba8b9|98|

Both match provider digests, CRCs and extracted payload hashes. Component manifests plus code/evidence capsule bind all source, reports and raw artifacts. Independent source/attempt1/runtime/final reviews are scoped evidence audits, not formal PR approval. The standard e2e globalSetup/shared seed/held signal activation never ran. No browser or unrelated policy/recovery/future tests ran.

## Integration and remaining work

ONE current complete-main-code.patch60879bytes SHA13960b3b404fec6f14afc3e9b7c3a3921b609b188e58826264086b5c14fea0d7 consolidates17paths mainb0ab→f1eed and supersedes old10/11/12/14path aids. Strict native private-index forward/reverse content checks passed; local unchanged blobs use canonical metadata/missing-ok and are NOT a full source checkout. The HOSTED composer instead used a full checkout with strict full-tree checks. Apply ONE guarded aid ONCE through the existing source owner after fresh preimage checks, preserve history/newer work. Current pinned main/practical metadata has11exact preimages/five new absences/ONE English wholeblob exception. The new key is absent in practical; two older hint-key compatibilities remain inherited from unchanged pinned blobs. Merge only those three catalogue-key changes, never overwrite practical's unrelated rules.quantity or other content.

Actual candidate inventory/HANDOFF/TODO still require fresh generation/reconciliation, alongside required exact PUBLISHED-combination full Go/race/security/browser/native/formal/protection gates, ordinary serialized qualified merge and separate resulting-main qualification. Source/global/L9 ownership and disputed later decision provenance remain unreconciled; no generic merge reapproval is required. Main15733/practicalde288 unchanged; original main Core47109134789 remains7success/WindowsFAIL/MacCANCELLED. Protection403 UNKNOWN; coordinator NEVER merges main. Three held open PRs83/85/107,188heads100+88,29historical semantic dispositions/unavailable anchors not freshly re-proven; zero own new product branches/PRs/merges. SEC026/GOV021/recovery limits and15future activation/integration holds remain. Only this task/workflow are released/retired after preservation.

Prior [native focus/confirmation/CSP/Windows/Mac/money-control checkpoint](https://github.com/djshellshoxxx/circula/blob/71c8f346065a7171d148132f64a571246e440f9b/reconciliation/2026-12-03-session-focus-browser/README.md) retains original source bindings; do not transfer or rerun that proof for status. A separate read-only PER-016 blocker-link review identifies a real future gap but contains NO implementation/runtime claim.

Original workspaceHEADfdb29140fc200d402de74d61cdc5d449362e4ac4+seven unrelated dirty paths preserved. All new work HOME. Current partial object/source folders are not supported app checkouts; only the formatter is installed locally, old SDK/caches/checkouts lost in prior host replacement. Revalidate source/module/Git/SDK/cache/disk before new execution. WholeCore/UX047/L9/manual/external gates remain partial; do not invent busywork or claim exhaustion.
