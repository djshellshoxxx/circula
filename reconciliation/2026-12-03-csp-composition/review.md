# Independent scoped CSP composition review

Reviewed December 3 Pacific. **Approved the pinned content-preservation proof and narrow CSP source correction. No static production compatibility blocker was established in these four paths. This is not runtime, full149 integration, broad151 security/policy approval or product publication authority.** Only this review file was written. No Go/browser tests, builds, cold SQLite work, product/ref/config mutations or held-source review were performed.

## Exact source and native proof

- PR149 source `1967f180a09f095bcc3ddbaecfcb0d4a18ab0508`, canonical tree `f7b18076622176cd3231de3097cf6093ecae4843`.
- Frozen PR151 source `51a6a55a43b4dddfe313c20f8dbf441b59845d41`, canonical tree `669b8d62691c9fec25040699644bcdd3cc241812`.
- Prepared content tree `a65dcded875349ce2660aa806c30eff28641d54d`.
- Four-path patch: 11,116 bytes, SHA-256 `b66451f8b7e91c277a0c38055804efb762847389956922d8a21a0ea4295af001`.

Independently checked the nontruncated source metadata, fetched source contents, native disposable repository objects, prepared files and exact native patch. The reconstructed151 base contains 2,212 leaf entries; the prepared tree has 2,215. Exactly the middleware and three specified new regression paths differ. Every other151 mode/type/blob identity is preserved. The three regression blobs are byte-identical to149:

| Path | Prepared Git blob |
| --- | --- |
| `internal/web/middleware.go` | `5b0ad06f35c42ed2bb00188665f53805a0b8d52e` |
| `internal/web/csp_script_requests_test.go` | `414b3294c5d7e6c1e2a26f1acaa03c0d0a35388e` |
| `e2e/tests/csp-sweep.spec.js` | `e56a8e153b462b83fad47767703d5f78f579336d` |
| `e2e/tests/session-extend-csp.spec.js` | `a73f358ba99a6e95b6c6cca8e250af05e1109b6b` |

Read-only `git merge-file -p` independently reproduced the exact saved middleware output with exit zero. Every middleware byte from `const maxFormBodyBytes` onward equals frozen151, including its G120 annotation and actual body boundary. Shared fixture/page/config/app.js blob equality between the pinned sources was also verified. These are source compatibility checks, not executed tests. The root's separate forward/reverse patch-verification receipt is consistent with the inspected inputs and prepared objects; I did not rerun the mutating composition/application scripts.

## CSP and test assessment

The production change adds only `connect-src 'self'` and its explanation. With the existing `default-src 'none'`, omitting that directive denies the shipped script's same-origin fetch requests through fallback. Explicit self connections restore that intended capability while retaining default denial, same-origin script/style/image restrictions, form action, base URI and framing restrictions. No wildcard, foreign origin, inline/eval permission, handler, CSRF, service/domain or governance-policy change is introduced. Preserving the existing G120 comment is content preservation, not a new blanket waiver approval.

The copied Go test has useful default-fallback, explicit-denial, foreign-origin and source controls, plus inspection of the embedded scripts. Its helper recognizes the limited policy shape being tested; it is not a general CSP parser or full security-policy assessment.

Both copied browser tests explicitly disable CSP bypass and include a forbidden-inline-script sensitivity control. The session test preserves the real response headers while adjusting rendered warning timing. The sweep observes violations/foreign requests and requires a successful local mark response. Assertions are preserved from149, but remain **unexecuted on this composition**.

Two bounded assertion-coverage points should be addressed or explicitly limited during owner qualification:

1. The sweep's `requestfailed` listener does not reject ordinary HTTP404/500 asset responses; its response listener checks success only for the mark. It therefore does not establish that every local script/style resource returned a successful HTTP status. Add appropriate same-origin non-document response-status assertions before claiming that stronger coverage.
2. The session test asserts UI settlement, no recorded CSP violation and a hidden warning, but does not explicitly require a successful POST `/session/extend` response. Observing that response would distinguish real extension from a future erroneous UI-only dismissal. The artificially enabled warning must still use a genuinely server-extendable session when executed.

These are test-strengthening/qualification concerns, not demonstrated production failures or reasons to weaken assertions. No functional red/green is inferred from static inspection.

## Preparation history and current-head boundary

The initial guard failure occurred before composition because a tree endpoint response echoed a requested commit identifier. Correct canonical tree IDs and native reconstruction now agree. The later missing-file syntax commands and missing Chromium binary were downstream preparation/environment errors, not functional regression reds. Successful subsequent Node syntax checks, as reported in the preparation record, establish syntax only. No supported local Go SDK or launched browser run is supplied here.

This proof is frozen to51a/a65d. The root subsequently observed151 advancing to `002046205283e205feb10cfd537c795d13d5e780`; no current002 tree or runtime qualification is granted. Lack of overlap in the four paths does not replace complete rebase/composition and behavior checks. Refresh exact heads and source/absence guards through the recorded owners, prefer complete history-preserving149 integration, reconcile remaining overlaps and confirmation tests, regenerate inventory/docs and run required exact-head HTTP/Go/race/browser/security/platform gates. This partial patch cannot substitute for the ten newer149 commits or their reviews.

Global/source/L9 ownership, substantive decisions, all future-module holds and actual-main qualification remain separate. No branch, CI, policy or whole-Core completion is approved by this review.

## Final response-guard follow-up

**Approved the final bounded delta. Both coverage findings above are addressed in source; the preceding a65d proof and original browser blob table are historical initial-composition results, not the final candidate.** The final frozen51a prepared tree is `71eb0ab56f786921a1cf15f2f95e0f7069421716`; its four-path patch is 11,610 bytes, SHA-256 `6425b1d12c84281be8d79072424f9febada52c46340a2f7825919b80a861dab4`.

Independently rechecked the exact native final diff, patch length/hash, all four prepared file/native blob identities and complete leaf-entry comparison. Exactly the original four paths differ from frozen151, with all other modes/blobs preserved. Middleware and Go regression blobs remain unchanged from the initial proof. Final browser blobs are `3cc9bf26f76330d052a88f592356a5879b6589c6` (sweep) and `954c4f3633d074c90ff73aaeb7c37a4ebb216243` (session extension). The inspected `response-guards.patch` adds the same two focused changes before final indexing; no original assertion is removed.

The sweep now records same-origin non-document responses with HTTP status at least400 in its existing failure collection. The session test registers an exact same-origin `/session/extend` POST response wait before clicking, awaits both operations together and requires HTTP200 before retaining the existing warning and CSP assertions. This closes the two identified HTTP-status/UI-only false-green paths at the assertion level. No production source beyond the previously reviewed CSP change is altered. Actual server session extendability and browser behavior remain qualification gates.

Inspected the actual callback harness and all three supplied logs. The corrected baseline log records two positive200 passes and two missing-expected-rejection failures for500; the final log records four passing sensitivity scenarios. The initial cross-realm-array equality failure is separately retained and is not a valid regression red. The final harness normalizes arrays across VM realms, exercises the registered callbacks, emits a local mark200 plus script response for the sweep, and supplies an extension response matching the session predicate. Its paired200 controls reduce the unrelated-assertion false-green risk. It still uses synthetic, immediately resolving browser interfaces and recognizes any AssertionError as the expected500 rejection: it does not validate real browser scheduling, request dispatch, navigation, CSP enforcement, response provenance or application state. These logs support the stated callback/assertion sensitivity only; I did not rerun the harness or syntax checks, and no actual HTTP/Go/browser acceptance is inferred.

The final receipt, checks and README consistently separate these synthetic checks, syntax-only results, preparation failures and unexecuted application gates. Native forward/reverse results are recorded by the root, not newly rerun by this reviewer. No remaining static blocker was found in this final delta. Latest002, complete149 integration, held decisions, source/global/L9 ownership and required exact-head/actual-main qualification remain outside this approval. Only this review file was written.

### Final harness binding clarification

The root subsequently tightened the same synthetic harness: `--original` now reads the immutable pinned149 callback strings directly from `input.json`, and each expected500 rejection must be an AssertionError whose message contains500. Inspected that final source, `guards-red-final-harness.log` (two200 passes, two missing-rejection failures) and updated `guards-green.log` (four passes). This supersedes the earlier generic-AssertionError limitation and makes baseline invocation reproducible without replacing prepared files. The synthetic scheduling/browser/application limitations remain. Product tree71eb and patch6425 are unchanged; the bounded source/evidence approval above stands. No new execution was performed by this reviewer.
