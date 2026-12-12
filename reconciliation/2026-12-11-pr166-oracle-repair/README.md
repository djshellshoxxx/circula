# PR166 test-oracle repair — isolated source and native qualification

The two test-oracle corrections are implemented in an isolated two-file proposal and qualified on Linux. Existing source/integration ownership is retained. No product branch/ref, PR, closure, merge, workflow trigger, release, deployment or feature activation was performed.

Baseline: main29a2a2714bf426e642245fa445b905baaa4a36a9 / tree82455a3e102d3271d7f1c85d8594437aaa5a4fe6. Proposed source tree: **0a6080f642483e5d403ead69ba5d1f23df007307**. All2274 tracked source entries and executable modes were checked against baseline Git blobs plus exactly two approved postimages. Independent review reconstructed the same tree; GitHub tree-object creation from baseline plus those two files returned the same hash. That unreferenced source tree is not a commit or product ref. Actual test binary buildinfo identifies revision29a with modified=true, not execution of a published proposal commit.

## Changes

- [Web test postimage](source/internal/web/sec005_invitation_uniform_test.go): inspect lexical HTML context and exempt only the exact join form action or local login/register next-link attribute. Visible URL text, comments, other attributes and offsite targets remain checked. Source review caught synthetic and namespaced closing-tag edge cases before Go execution; both were repaired and controls added. This is a conservative checker for generated test pages, not a general HTML security validator.
- [API test postimage](source/internal/api/sec005_invitation_uniform_test.go): check every raw response, including the unknown-token baseline, inside accept before body normalization. Keep the existing malformed-caller-text exception.
- [Complete patch](proposal.patch) and [bindings](proposal.json) preserve exact pinned preimages/postimages. No new dependencies or production handler/service/domain/policy/migration/ledger changes. Apply through the existing qualification/source owner after fresh baseline guards; do not replace unrelated newer work or create a competing candidate.

## Actual qualification

Two independently reviewed controllers ran serially against a full real.git checkout, official Go1.26.12 Linux/amd64, CGO1, correct GOMOD, GOWORKoff, GOENVoff, empty GOFLAGS, default sumdb and locked modules. Compile used -p1, GOMAXPROCS2, GOMEMLIMIT1GiB, GOGC50 and explicit Git bindings with -buildvcs=true. Runtime cleared Git selectors; the flow phase also cleared transport proxy selectors. The denylist sentinel is only a marker, not a barrier against newWorld; exact selectors and fixture review establish scope.

| Evidence | Actual outcome |
|---|---|
| Old web helper + new visible-URL control | Full web test binary compiled; expected RED: exactly one leaf and its parent FAIL with fixed false-versus-true assertion |
| Corrected helper controls | Same31 web +6 API named pass records in normal and race modes |
| Existing invitation refusal flows | Same4 web +6 API named pass records in normal and race modes |
| Owned formatting / web+API vet | Exit0, empty output |
| Source/Git/cleanup | Full2274-source guards, frozen2 and tracked/untracked inventory guards, unchanged HEAD/index/config within each phase; TMPempty, all nine binaries removed |

GREEN totals **47 unique named terminal records per mode:4 parent tests +43 subtests**, not94 distinct tests. The RED parent/leaf are included in that GREEN set. Normal/race named sets match exactly; no unexpected failure, skip or race warning. All nine complete web/API test-binary builds passed with recorded Go/revision/modified/race bindings. Binary hashes are runner-recorded bindings: deleted binaries were not later independently rehashed.

The old-web-helper RED ran only the visible-URL leaf, not every old-helper control. API predicate controls and actual flow compatibility passed, but **no faithful API omitted-baseline RED was executed**; baseline call placement also has source-review evidence. This remains the historical result of that execution. The [2026-12-12 supplement](supplement-20261212/README.md) adds a separately reviewed normal-only paired API fault proof: old oracle falsely passes, corrected oracle detects the same once-only synthetic baseline echo. Do not transfer these results to full-suite, CLI, browser/device, manual accessibility, security/timing benchmark, Windows/macOS, formal review, current actual-main or future published-combination acceptance.

The actual web flow uses temporary loopback httptest HTTP; the API flow uses an in-process recorder. Reviewed fixtures use temporary SQLite and baseline schema migrations, cheap test Argon, synthetic people/networks, signals explicitly default off and no policy change. No setup endpoint, SEC026 policy activation/global step12, trades, SMTP or third-party target was selected. This does not adopt disputed policy provenance.

## Execution and evidence bounds

The discovered /usr/bin/go was not a Go compiler. Official Go metadata and the downloaded67114759-byte SDK archive were verified against SHA256625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f. Initial module download failed because the sanitized environment omitted configured proxy transport; restoring those existing transport settings produced exit0, empty stderr and unchanged lockfiles. TLS and sumdb were not weakened. Neither discovery nor that preparation failure was a compiler/application assertion failure. Current local readiness is bounded to the compiled web/API packages and selected checks, not full project/CLI/browser/all-module verification.

[Native evidence](native-evidence.tar.xz):101888 bytes, SHA256f5500c3d8c2fae55365ac222322d1efa01f111ea987d5820775f5dece7bf26d8;13 payloads plus manifest,14 safe regular members. Complete archive/payload bytes and manifest hashes independently reviewed. Contains exact controllers, receipts, full BASE/GREEN source maps, result/preparation/tree bindings and a fixed synthetic RED excerpt. No SDK/cache/DB/Git index/binary/environment values/private captures. Private64 raw streams were independently hash-checked locally but are not durably archived or later-reparse evidence. Thirty-two owned process-group absence receipts are controller PID-namespace-bound booleans; no persisted PID reconstruction, global worker liveness or independent cross-namespace proof is claimed.

[Review record](reviews.md) distinguishes source, prelaunch-controller, actual result and local archive reviews from formal approval and final Git publication readback. [Writer design](DESIGN.md) is the historical prelaunch source-preparation record; its no-runtime/pending statements are superseded only by the bounded actual results above.

## Coordination and next action

Own CORE-PR166-isolated-oracle-repair-prep-20261211 claimed at2cf887765eba2d01ff81b62b0218b2b7b97518aa; all writers/reviewers/native commands ended before release. Only this own record is updated; foreign/global rawstate is preserved. Coordinator must never enter main.

Final refreshed main and four open PRs163/107/85/83 are unchanged. Census metadata covered196 heads,100+96+0 pages; no full semantic recensus or resolution of29 historical uncertain dispositions/unavailable anchors. Zero own product branches/PRs/closures/merges/deletions. Source proposal does not clear the main macOS hosted-runner communication failure or transfer earlier green checks.

The [2026-12-12 supplement](supplement-20261212/README.md) provides the coherent four-path proposal with descriptive SEC005 wording and regenerated inventory. Existing source/integration owner should apply that combined patch once in its current candidate after fresh guards and qualify the exact published combination. Preserved auth/MFA corrections and optional-mail ownership remain as in the [previous checkpoint](https://github.com/djshellshoxxx/circula/blob/0cba141c7a3f656e956bb86c35b256c99a1f6104/reconciliation/2026-12-11-pr166-source-review/README.md), without repeating their closed proofs. Global owner remains ACTIVE/workers_finished=false; foreground source/L9/Windows/qualification work is unreconciled. No age/invocation takeover or inherited integration authority. Protections remain unknown from prior403. SEC026/GOV021/recovery/closure discrepancy/fifteen future holds and UX047partial remain. Econ/sim stays unwired; PR163 remains unadopted. Whole Core/integration unfinished; continuation unchanged.
