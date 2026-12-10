# Independent PR158 runtime evidence and preservation review

Reviewed 2026-12-10 under isolated-review claim `67d7cca471d70fce067e6c4e0e1164870ed348fb`. Candidate production head: `d49f5af18daf7c5374bd9ddfdfe38e3538cadc3c`; comparison main: `c2032459e9a4ef5b7d3bf36f6cb2269004ce301d`. This reviewer read artifacts and independently recomputed hashes, Git blob classifications and file comparisons. No Go/native/application/browser test or product execution was performed by this reviewer. No product changes or remote publication occurred.

## Runtime outcome and framing

The evidence supports the narrow claimed expected regression. `native/summary.json` controller success means that its defensive expected-failure oracle completed; it does not mean the application test passed. Complete `internal/web` test-package compilation exited 0 in 27.074s. The only selected test path was `TestDepartureBlockerLinksHTTP/mfa_required_administrator`, with its parent run as normal Go subtest framing. The application test command exited 1 in 0.265s wall time. The package JSON elapsed is separately 0.177s.

`native/mfa-test.jsonl` parses as 12 JSON objects: one package start, two named run events, six output events, two named fail events and one package fail event. Exactly one fixed diagnostic appears: `MFA-gated administrator link does not lead to enrollment`. There are no skips, passing tests, unexpected named tests, panic or build failure. All output lines independently match the controller's fixed safe allowlist. No response body, credential, token, export content or fixture detail is in the persisted runtime stream. The stderr digest/length records empty output. All eight command stdout/stderr lengths and SHA-256 values match the retained artifacts (the private test stderr is empty).

The selected fixture first constructs the existing MFA-required administrator configuration, verifies that the members page is forbidden, renders the blocked leave page and checks/downloads its existing self-exports. It then parses the actual blocker notice list and fails specifically because the last-admin link is not the enrollment prerequisite. This corroborates the source-visible P2 reachability finding in `blocker-balance-review.md`, rather than showing an MFA bypass. Assertions after that fatal diagnostic—including following enrollment and the final membership assertion—did not execute. The other historical subtests and fallback test were not runtime-qualified by this run.

## Provenance, frozen source and cleanup

- Build-info output reports Go 1.26.11, linux/amd64, CGO enabled, VCS revision exactly the candidate head and `vcs.modified=true`. That modification is intentional: the probe compiles exact candidate production files plus one historical test addition. It is not a pristine PR158 test-suite result or a whole-suite result. `go-env.stdout` identifies the isolated probe module and `GOWORK=off`.
- Independently hashed all 2,247 probe files outside `.git`; current bytes exactly match `native/source.json`, the controller's pre-command snapshot. All 2,246 tracked candidate files also byte-match the clean source checkout. Both source and probe HEAD resolve to the exact candidate head. Source status is clean; probe status has only untracked `internal/web/departure_blocker_links_test.go`.
- The copied fixture exactly matches `probe-test.go.txt`, SHA-256 `28dfc91d64eba43dbeada11a22d1ff7b133be19f02925cf8e4a612457fa97e7a`. Compared with the historical fixture, changes are limited to `<ul>` to `<ul` parser compatibility, removing the unrelated fallback test and its now-unused `html/template` import. The selected MFA fixture and enrollment oracle are unchanged. The fallback removal is not evidence that fallback escaping passed.
- Current controller SHA-256 is `c518b108e18425b70c020159cb94c9bba964f60c2d4b8c6afbff4db1ad8eb279`. Its source captures unexpected test stdout/stderr privately, publishes runtime JSON only after exact framing/output checks, verifies source and selected real Git metadata after commands and again in `finally`, and owns bounded whole-process-group cleanup even if the leader already exited.
- The recorded four command groups each report absent. Current owned TMP is empty and an independent current process scan found no executable/test2json command matching the owned temporary probe path. The launch-time process IDs and pre-command HEAD/index/config byte hashes are not persisted; their historical equality/absence is therefore supported by the controller's explicit assertions and successful summary, not a separately reconstructed pre/post audit. Current source and test-byte preservation were independently verifiable as above.

No contradictory retained runtime evidence found. The controller's limited self-reported historical checks should retain that attribution when packaged.

## Historical content preservation

Independently validated every old/new/base blob and classification in `content-census.json`, using historical tree `157e3aa490f6139feca354d86cbb48b8203d4454` from the historical checkout and exact candidate/main objects from the source clone. All 32 entries match. The historical checkout's 32 changed/untracked paths exactly match the census, and their current bytes match the pinned historical tree blobs.

| Byte classification | Count | Meaning |
|---|---:|---|
| Identical postimage | 1 | app.js exact production bytes preserved |
| Different postimage, behavior review required | 11 | Different bytes; neither equivalence nor lost behavior follows automatically |
| Main postimage retained | 10 | Candidate retains current-main bytes for that path |
| Old added test absent by filename | 10 | Exact historical test file absent; does not establish absent behavior |

`preservation-review.md` correctly keeps these byte classifications separate from semantic disposition. Source comparisons corroborate the reported distinct slices: ReadOnly/guard behavior is broader in PR158; exactly-zero copy is retained with an explicit negative-available extension; disputed-blocker links use equivalent narrow mapping; the MFA last-admin prerequisite is missing; current-main denylist cleanup supersedes the old child-process workaround; explicit checkbox `for` associations, empty History proposal actions, filtered Directory clear action and two precision-hint changes are not in the candidate bytes. Existing implicit checkbox labels remain present, so absence of the explicit association hunk is not proof that the controls are unlabeled. New test files cover some behavior formerly covered by differently named old files, so filename absence must remain a preservation/evidence inventory rather than a feature-loss count.

The session warning source matches the old app.js exactly, while the browser fixtures differ: the candidate adds a timer-focus assertion, but retains main's pre-existing extension test. Historical CSP/browser proof does not transfer to this candidate. Unrelated native Windows/macOS CI claims in the preservation narrative were not independently requalified by this artifact review.

## Disposition

Artifacts are internally consistent for packaging as one isolated expected-failure probe and a 32-path preservation census. Preserve the P2 MFA blocker-link finding and focused source-review evidence limits. Do not describe this as a passing suite, combined-tree qualification, implementation completion, product approval, merge/release approval, or grounds to discard older preserved sources. PR158/issue157 remains with its active owner; no repair or held SEC-026/GOV-021/future activation is authorized by this review.
