# Historical content preservation review

Exact comparison: historical GREEN32 tree157e3aa490f6139feca354d86cbb48b8203d4454 versus PR158 head d49f5af18daf7c5374bd9ddfdfe38e3538cadc3c, basec2032459e9a4ef5b7d3bf36f6cb2269004ce301d.

The 32-path byte census has one identical postimage (app.js), eleven different postimages requiring behavior review, ten paths retaining current-main postimages, and ten old added tests absent by filename. These are byte classifications, not thirty-one missing features or proof of equivalence. Do not close old preserving sources or stack the cumulative32 patch on PR158.

Reviewed behavior groups:

- Session warning focus removal: app.js production bytes exactly match historical32. New Node assertion and independent Playwright test retain focus on History with CSP bypass false. Broader historical two-context focus fixture is not identical; prior browser proof stays bound to its source.
- Listing create and proposal early active-member refusal: equivalent intent with new broader ReadOnly rendering and additional edit/dispute/accept guards. PR158 changes inactive edit GET from prior404 to403 before lookup. This is an explicit new candidate behavior, not identical preservation of the old edit-GET oracle. New tests cannot replace all older scoped state/export assertions automatically. See independent read-only review.
- Zero available copy: new key/field/placement and <=0 predicate differ from historical ==0. Issue157/PR158 explicitly intend zero or negative; no normative prohibition was found. Preserve numeric amount, ordinary copy and existing precision hints separately; do not add a second redundant message entry.
- Disputed trade blocker links: equivalent strict UUID/current-network URL and escaped fallback; server service still controls authorization. Last-admin link is only partial preservation: MFA-required unenrolled admins need an authorized enrollment destination, as detailed in independent blocker review and isolated probe.
- Windows denylist handle cleanup: current main152 uses an explicitly closed denylist and service cleanup; historical child-process workaround is an alternative. Do not restore the older test over current cleanup. New-main actual native Windows/macOS CI already passed; historical workaround proof does not transfer.
- Terms/leave explicit label association and correction-flow regression tests are absent from PR158. Existing implicit labels may remain accessible, but the exact prior qualified correction fixture/explicit associations are not included; do not call the historical milestone globally integrated.
- Empty History active-only proposal links, filtered Directory Show everyone action/key, and gaps_per021 test remain absent. Directory role hiding is new and must be preserved when incorporating that old unique slice.
- Existing listing.price_hint_edit and setup.grant.hint still lack historical decimal-place copy. Money acceptance test is absent. Issue157 qualification workstream already lists UX023: hand these exact preserved source hunks/tests to that owner instead of reimplementing or wholesale overwriting en.json.
- Historical CSP sweep/hardening proof remains unique test content; PR158 retains main sweep bytes. Do not conflate its bounded completed-fetch500 negative with the new focus test or current CI browser suite.

This review did not run application/browser tests or qualify a combined tree. Exact path/blob data is in content-census.json; old aids/evidence remain linked from d396893. Current issue157 workers own implementation/consolidation; all proposed preservation should go through existing candidates with fresh guards, explicit intended combinations and required full published-combination gates. No policy hold or foreign task was changed.
