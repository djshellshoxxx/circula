# PR158 read-only membership and rendering source review

Reviewed exact head `d49f5af18daf7c5374bd9ddfdfe38e3538cadc3c` against main `c2032459e9a4ef5b7d3bf36f6cb2269004ce301d` on 2026-12-10. Source checkout was clean at that head before and after inspection. Canonical isolated-review claim: `67d7cca471d70fce067e6c4e0e1164870ed348fb`.

## Result

No concrete introduced correctness, privacy, tenant-boundary, or stale-form authorization defect found in the assigned changes. This is a source-review result, not runtime qualification, formal approval, or integration authority. The existing PR158 owner retains implementation ownership of issue157.

## Reviewed behavior and policy preservation

- `h_home.go:355-366,420-445`, `h_trades.go:112-122,137-141`, and `h_disputes.go:161-178` refuse non-active memberships before form population, amount/price parsing, review/back branches, or object reads. An already-open form submitted after suspension/departure is rejected on the next request. Pending memberships still stop in the existing `netH` pending page; absent memberships still receive the existing network not-found response.
- `h_trade_act.go:87-98` blocks accept-form GETs only. The unchanged command path at `111-129` still calls the service directly, preserving atomic membership/authorization/state/idempotency checks and permitted suspended-member decline/cancel exits. `AcceptTransaction` still requires active membership before replay and validates current network and both parties within its write unit. A service forbidden error goes to page-level 403 rather than redisplaying an acceptance form (`refusal.go:237` switch; `render.go:383-405`).
- `myListing` retains the server-resolved network and authenticated actor, preserves ownership concealment as not-found, and now propagates service errors instead of collapsing every error to not-found (`h_home.go:409-417`). It does not weaken `GetListing` or `UpdateListing` authorization. The service still independently requires active membership and restricts other-network identifiers.
- `page.ReadOnly` is computed from the request's authoritative membership, not a submitted field (`render.go:247`). Dashboard, trade list, directory, profile, and listing templates consistently hide active-only proposal/create/edit/report affordances. This does not widen the existing listing/directory service read policy: inactive users are still refused by those services. The trade detail's existing membership-aware accept/dispute flags remain intact.
- The added guards are adapter presentation gates; service policy remains authoritative and unchanged, consistent with CONTRIBUTING and ARC-002/ARC-003. No storage import, direct write, network-policy bypass, money calculation, authorization grant, SEC-026 activation, GOV-021 activation, or future route activation is introduced by this assigned delta.
- `BlockerLinks` only constructs current-network paths for an exact known blocker prefix plus `ValidRecordID`, or the exact last-admin text when requested (`render.go:74-91`). The returned text and URL are ordinary strings passed through `html/template`, including unknown blocker text. Destination access remains governed by existing service authorization. Departure parties can read their disputed trades; active administrators can read closure-blocking trades. No cross-network lookup is added.

## Test source assessment

`TestReadOnlyMembershipBlocksProposalsAndListingCreation` is meaningful adapter acceptance coverage: it seeds real trades/listings, reuses a signed-in session across membership transitions, asserts readable history routes, checks forbidden form GETs, sends malformed/review/confirm POSTs, and compares an independent raw-SQL snapshot before and after the refusal group. `Snapshot` covers ledger, audit count, and nonvolatile tables; this is stronger than checking only a returned 403. The suspended accept POST is covered via the unchanged service-backed command path. Restoration controls demonstrate that active create forms return.

`TestDepartureAndClosureBlockersRenderAsLinks` verifies actual rendered destinations for a party and administrator, a suspended party's link, and escaping/non-linking of unknown or invalid text.

Nonblocking coverage limitations, not demonstrated defects:

1. The inactive directory/listings loop accepts either 200 or 403 (`readonly_membership_test.go:100-112`). It therefore would not catch a future privacy regression that exposes inactive users to the directory/listing data. Current service source requires active membership; pinning the expected refusal would better preserve FR-020/FR-025.
2. The test uses a freshly loaded inactive home page as POST token source (`:161`), so it verifies a stale session/membership transition but does not literally retain and resubmit each pre-suspension review form with its original idempotency key. Current source rejects before those values matter.
3. The new test checks decline GET but does not execute suspended decline/cancel or dispute-response exits, does not exercise read-only profile rendering, and does not add foreign-network/missing-ID parity cases. Those are useful focused regressions if this area changes; no new bypass was found by source tracing.

## Method and limits

Read CONTRIBUTING, conventions, relevant PER/FR/DOM requirements, changed handlers/templates/tests, request-context resolution, service principals, listing reads/writes, transaction reads/acceptance, dispute opening, refusal/error mapping, browser test helpers, and raw-SQL snapshot implementation. Only read-only shell/source inspection was used. No Go, browser, native, or application test was run; no application was started; no source/ref mutation or publication occurred. No assertion here implies tests passed on this head. Runtime and formal gate evidence must be supplied by the authorized owning workstream.
