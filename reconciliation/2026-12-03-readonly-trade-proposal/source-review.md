# Independent frozen source review

Reviewed recovered source on 2026-12-04 UTC. **Approved for root's bounded native RED/GREEN qualification; no blocking source finding.** This is source approval of the exact six-file patch below, not a build, test, race, browser, full-practical, main, release or integration approval. I performed no Go/build/test/browser/remote operations and changed only this report. Claim `0ebbd3e8eb7b7a57ae2adde913e2c4b7f3f5c6ec` remains limited to its isolated owned scope; global integration and foreign/held work remain untouched.

## Exact artifact and recovery binding

Read `review/design-review.md`, CONTRIBUTING, conventions, PER-001/PER-021, source manifest/report/recovery provenance, baseline proof, all six postimages, five reference preimages and the relevant actual request, service, export and fixture source. Recomputed SHA-256, byte lengths and Git blob IDs against every manifest postimage; all agree. In-memory strict application of the patch to the five reference preimages (plus the new file) reproduces all six postimages exactly. The source directory contains exactly the six owned paths.

Patch: **16,599 bytes**, SHA-256 `b0a5dd8dc09a93b369d702490b8c740e9fd903fe9724b4b8dd2c4af4b5905ae3`, matching the pre-loss anchor. Current recovered manifest SHA-256 is `ad3456892da827608809b7768b81e508731cc009680a5a8e4db3a9d3d4699774`; report SHA-256 is `703fda110dd75f25b559086aca56bd42b01e10874f10df1a22e5a397c8630589`. Their original independent hash anchors were not retained; regenerated metadata and reconstructed design prose must not be described as independently byte-exact original reports.

| Owned postimage | SHA-256 |
|---|---|
| `internal/web/h_trades.go` | `37d46f7e00e2cc1987cf3ee51c4ae75f895a1d73696625a69fd75794eec6f91a` |
| `internal/web/h_home.go` | `95313e63c49143062a4126827a795448be524bc6baa84c43868c55fa66546207` |
| `internal/web/templates/trades.html` | `416846f9e56805052ce83f984be238bfe47efd5164b87347cafe3da1fb23c0a8` |
| `internal/web/templates/history.html` | `06bca24a5e9bf376da7eff051997280742c8a80041c08c7c2f4076b289b08b0b` |
| `internal/web/trade_catalog_test.go` | `e8a6889b98cda9dfe99b7dddd48f63eb6214b97a995eb2303b5d64e268a96e72` |
| `internal/web/readonly_trade_proposal_test.go` | `b099a597ea0cc797a74c1e1909fe1c25efb400ee06722843858a76e60d2c6aac` |

Both frozen test copies independently match the corresponding source bytes/hashes and have mode 0444. No test weakening is present: the existing catalogue change only wraps its original data in anonymous structs with `MembershipActive: true`; embedded baseline structs let it compile before the new production fields exist. All old fixture values, assertions and escaping checks remain verbatim.

## Baseline and preservation

Read recovered `evidence/baseline-proof.json`. Independently inspected real Git objects: pristine main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, prior23 `2b624ae9d31b2fe9b9551af53db4a8f28afebfbf`, prepared26 `14903ba9043d7a650a1591624c580de4c15119a9`. There are exactly 23 prior changed paths. Every prior23 non-message blob is identical in prepared26; the only prior message-file difference is the exact additional `directory.show_all` cell, whose removal reproduces every original byte. The other prepared additions are recovered practical History, Directory and `gaps_per021_test.go`. Every local reference file matches its prepared26 Git object, and the checkout status was empty when checked.

The two existing practical History proposal links are preserved and individually membership-gated; Directory, its exact show-all key and the existing named-empty-state HTTP test are dependencies, not reimplemented by this patch. The larger practical tree remains unqualified here.

## Production behavior

`MembershipActive` comes from current request-resolved `c.isActive()` in Trades and History, gating one Trades link and both History empty-state links. It makes only a membership presentation claim. No network status, suspended/frozen network policy, administrator-required policy, service/domain, API, route, dependency or lifecycle behavior was broadened.

GET and POST proposal handlers return existing `domain.ErrForbidden` before their own query/form/back/validation/review work when membership is inactive. Shared middleware still validates Origin, parses and bounds POST bodies, and validates session-bound CSRF before handlers. `netH` re-resolves current membership; pending interception and nonmember handling are unchanged. Existing forbidden mapping gives 403. Service `ProposeTransaction` still independently requires active membership before idempotency/mutation. Own Trades/History reads and export paths are unchanged; exit, decline and withdrawal code is untouched. Active/restored controls retain counterparties, proposal form/review options and existing solo-member guidance.

## Regression logic and predicted RED

The actual-HTTP fixture uses the unchanged real server/world/browser and one Alice login through active → suspended → restored → departed. Bob and Founder are real active counterparties; the active GET asserts exactly their two options plus the placeholder. A successful real review supplies cached CSRF/idempotency values and confirm/back controls before any transition. Explicit Origin equals the test server origin; retained tokens remain session-bound because these membership transitions do not rotate that browser session. The test therefore isolates membership refusal from missing-CSRF or cross-origin refusal. Active/restored forms are positive controls.

Baseline prediction agrees with actual source: inactive GET is 200; stale back returns 200; stale review/confirm fail `activeOther` because inactive callers cannot read Bob through `GetMember`, rendering 422 with the proposal form. Directory refusal becomes false no-counterparty guidance. These are not baseline POST 403s or ledger mutations. Four independent fixed-marker predicates per inactive proposal leaf inspect status, form/action absence, false no-counterparty notice absence and forbidden directory-advice absence. Together with four link-count errors, this predicts exactly 12 failing leaves and 36 marker errors; this remains a prediction until root executes it.

State samples occur after each legitimate transition, then surround reads/refusals: both party balances, payer-created unexpired reservations, party transaction counts, network transactions/entries/status events/audit/notifications and ledger sequence. Sessions/activity are intentionally excluded; sequential sampled equality is not whole-database or concurrent-snapshot invariance. Export is separately exercised afterward, checking real ZIP contents, valid own-scope JSON and empty own records; its expected single audit increment agrees with `Export`'s one `ActExport` call. The export is not mislabeled as an unaudited read/refusal.

All newly introduced diagnostics are fixed constants without response bodies, tokens, raw errors or member identifiers. No raw-UUID-absence authorization oracle was added. Existing exceptional fixture logging remains outside this patch and must stay privately captured during root qualification.

Approval is bound to the exact frozen artifact above. Root retains responsibility for canonical complete-source composition and unchanged-test native RED, GREEN normal/race, formatting and web-vet evidence before any completion/publication claim.
