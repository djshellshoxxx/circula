# API baseline fault proof and SEC-005 documentation supplement

Completed 2026-12-12. This supplements the [original isolated two-file qualification](../README.md), preserving its historical bounds. The proposal remains isolated: no product commit/ref, PR, merge, CI trigger, deployment or activation occurred.

## Coherent source proposal

Baseline main `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`.
The existing qualified two-Go-file proposal tree `0a6080f642483e5d403ead69ba5d1f23df007307` is unchanged.
Adding the two documentation postimages yields **`e33649c8846837ccd7820f3f3be80de938937731`**, identically reconstructed with native Git and GitHub create_tree. This is an unreferenced tree, not an executed/published source commit.

[Complete four-path patch](combined.patch) (29270 bytes, SHA256 `541a2c9a1f3934a0f0c857697d735147eba2b54cd38e42cc8f6853c2c321505d`) and [source bindings](source-bindings.json) are the integration proposal. Complete documentation postimages are inside the evidence capsule. The two Go postimages remain at the original record's source paths.

| Path | Git blob |
|---|---|
| internal/web/sec005_invitation_uniform_test.go | cebe93c84bd2a5c4415e7d0ec046a226bc786b8e |
| internal/api/sec005_invitation_uniform_test.go | 0df65cf14dddb8aad228abb20dff3496f4ca6890 |
| docs/specs/09-security-privacy.md | f0688c9669e3d5768057c19e9784e7f26b8a5e94 |
| docs/TRACEABILITY.md | ace215f8daec71b7ee9d7101b5ee5650fa2a9a4f |

All2274 tracked files were bound: exactly four paths differ from baseline; other2270 match. All2272 non-documentation files match the previously qualified GREEN source. Healthy47 normal/race checks were **not repeated**. Reuse applies to unchanged code; this new four-path tree has not received full published-combination qualification.

## New normal-only API oracle sensitivity proof

The previous record truthfully stated no faithful API omitted-baseline RED had yet run. This new controlled experiment closes that specific evidence gap.

Separate old/new API test variants receive identical response-only fault insertions. After the real in-process handler returns, exactly one expected redacted unknown-baseline problem instance is changed to contain the fixed synthetic fixture token. Strict JSON/cardinality guards and one marker require one injection per variant. The production handler, service, headers and all other requests are unchanged. The web file remains baseline for this experiment. **Fault-injection variants in the capsule must never be integrated into product source.**

| Actual command phase | Outcome |
|---|---|
| Old full API binary compile | exit0,14.991s |
| Old oracle under injected fault | exit0,0.342s; six named PASS plus package PASS: expected false green |
| Corrected full API binary compile | exit0,4.861s |
| Corrected oracle under same fault | exit1,0.163s; only parent fails at repaired raw-echo assertion, five state subtests PASS, package FAIL |

Both runs have exactly one mutation marker, empty stderr and no extra diagnostics. This proves oracle sensitivity under an injected fault, not an observed production leak or healthy acceptance. No race-fault claim.

The independently prelaunch-reviewed controller ran once with official Go1.26.12 Linux/amd64 CGO1, correct isolated GOMOD, explicit Git compile selectors/-buildvcs=true, default sumdb/locked modules, GOWORKoff/GOENVoff/empty GOFLAGS and serial -p1/GOMAXPROCS2/GOMEMLIMIT1GiB/GOGC50. Runtime cleared Git and transport-proxy selectors. Buildinfo identifies revision29a/modifiedtrue/normal. Fixtures use temporary SQLite, cheap test Argon, synthetic people/default signals off and an in-process recorder. No setup endpoint/SEC026/global step12/policy change/trades/SMTP/deployed target or held activation ran.

Initial preparation calls aborted before dispatch without an approval-review reason; the writer stopped before Go. Root subsequently repaired two source/control guards, removed the public private-environment hash, and obtained exact-hash independent prelaunch approval before native execution. These are not compiler failures or a retry of the separate historical screened mail preparation.

Eight public receipts and sixteen private mode0600 stream hashes were independently checked locally. Private captures are excluded and are not durable raw-reparse evidence. Binary hashes are runner bindings; deleted binaries were not later independently rehashed. Eight process-group absence receipts are controller PID-namespace-bound, not global/cross-namespace liveness. Source2274/protected2295/Git guards passed; clone restored pristine, TMP empty, binaries absent. The previous healthy47 normal/race proof retains its own bounds.

## Documentation alignment

Only SEC-005's descriptive invitation coverage clause changes. It scopes the six-state outsider fixture, normalized responses/selected headers/zero memberships, exact caller-supplied form-action/local-next-link exceptions, raw API body checking including unknown baseline before masking, and the malformed fixture exception. Normative text, other status clauses, partial status, Argon history and timing pending QA-040/DEC-023 are byte-preserved. These are test exceptions, not new permission to disclose credentials.

Actual Go generator and freshness commands exit0. Projection reports531 IDs,14 built without test citation,0 unknown IDs,0 duplicates,895/906 resolving legacy citations. Inherited gaps and not-recorded execution cells remain. Only HEAD metadata and SEC-005 note/helper citations change in the generated inventory. The writer's grouped diff-check evidence was initially overstated; root corrected the handoff and captured a separate diff-check exit0/empty-output receipt. No application tests ran in the documentation lane.

## Durable evidence and review

[Evidence capsule](evidence.tar.xz): **202884 bytes**, SHA256 **bae64ec3e2b9b28594eee2a7142f934892118cf90e60e9fd0bb665f45b25e6aa**. Twenty-two complete payloads plus manifest,23 safe regular members; exact full-byte/local-original and manifest checks. Includes final controller/bindings/fault variants/receipts/result/pre-hardening hashes/design and documentation postimages/results/generator receipts/outputs/handoff/tree/diff-check receipt. No private environment values, private captures, SDK/cache/DB/Git index/binaries. [Capsule bindings](capsule-bindings.json) list payload sizes/hashes.

[Independent review](reviews.md) approves bounded source, native results and documentation; it is not formal approval or final publication-byte verification. Final Git parent/tree/file/readback/ref/state verification is performed by root.

## Coordination and next action

Own API qualification claimed at cd55aff76c0aee982cf88c507b35f5702e9082a7; documentation claimed at e5e467cdb8d883e89b1b7c06d64a7f1778e5a849. All assigned workers/reviewers/native commands ended before own release. Foreign/global raw state remains untouched. Coordinator must never merge into main.

Fresh main29a and four open PRs163/107/85/83 remain unchanged. Census covered196 metadata heads (100+96+0), not a new all-branch semantic census;29 historical dispositions/unavailable anchors remain uncertain. Zero own product branches/PRs/closures/merges/deletions. Latest actual-main CI48858266442 remains failed:8success,macOS runner lost communication/rootcause unknown. No rerun; local API sensitivity does not clear native platform or actual-main gates.

Existing source/qualification owner should apply this coherent four-path proposal once after fresh ownership/base/head guards, preserving newer tests/history, and qualify its exact published combination, protections/formal approvals and native platforms before ordinary serialized integration plus separate actual-main checks. Auth/MFA/mail corrections and source ownership retain their prior checkpoints; no closed-proof repeats or screened mail retry. Global owner remains ACTIVE/workers_finished=false; foreground source/L9/Windows/qualification unreconciled. SEC026/GOV021/recovery/closure discrepancy/fifteen future activation holds and UX047partial remain; econ/sim unwired, PR163 unadopted. Whole Core unfinished.
