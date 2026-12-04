# Read-only next-candidate review: inactive listing forms

2026-12-04 UTC. **One concrete PER-001 presentation/HTTP gap exists in listing creation; listing editing is already gated.** This is a read-only source finding, not a new claim or authorization to implement. No code, Go, tests, browser work or remote mutation was performed. Only this report was written. Root decides whether to claim a next correction after preserving the current proposal work.

## Exact source comparison

Compared current main-plus31 application tree `7c898c4131deb486b6374ac14bb32b41dfdae8fc` through the checkout object database with original practical commit `de2887a21769e83e6aa9fbca98e9deb8a8c3d831`, tree `aea33657413e3b23878afc7ae3a3a5ca282900b6`, through `consolidation/object-repo`. Listing handler source from `listingForm` onward is byte-identical between them. The current `h_home.go` blob differs because the already-reviewed History membership flag was added earlier in that file; it did not fix listing creation.

| Relevant path | Current31 blob | Original practical blob |
|---|---|---|
| `internal/web/h_home.go` | `c2e7ef702284caa2a9100f08f6b06fa0e199bf5b` | `cc238faff6759aa5caeff0636d2e24a3c200a32a` |
| `internal/web/session.go` | `6ec43dac6094d92dee1bcac3d0a3591dab094803` | same |
| `internal/web/middleware.go` | `5b0ad06f35c42ed2bb00188665f53805a0b8d52e` | same |
| `internal/web/templates/listing_form.html` | `e78ef54b91b9d552f5b738b5413664ff6f385c15` | same |
| `internal/web/templates/listing_edit.html` | `05b3d90ece566e74687c68bfcfa4a9596a91feb6` | same |
| `internal/service/listings.go` | `8d4d587e15b5288b09e94d5f6ef68b57d84a90c8` | same |
| `internal/service/reads.go` | `8150f02ecf3170b59762b624a43fbbe67c4858ab` | same |
| `internal/web/navigation_access_test.go` | `e2d2dff9365f690ea73186047bfd6a372e5eab25` | same |
| `internal/web/listing_edit_type_test.go` | `4e3b91485071b28fac7e9dcaba7d3698dc318a40` | same |
| `internal/web/listing_validation_catalog_test.go` | `1e72850fc139a7f6612133e43ded450048bcc256` | same |

## Finding and existing protection

PER-001 acceptance in `docs/specs/02-personas-journeys.md` says: “No member-role action is available to a non-member, a suspended member, or a departed member, except viewing their own history and exporting their own data”. FR-021 explicitly permits an **active** member to create an offer/request. Existing service authorization already implements that boundary; this finding concerns a forbidden form still being presented.

`GET /n/{slug}/listings/new` uses `netH(listingForm)`. `netH` authenticates and refreshes current membership, intercepts pending membership, and passes suspended/departed memberships through. `listingForm` immediately renders 200 with the complete Publish form, offer/request selectors, title/description/price inputs, CSRF and idempotency values. It performs no `c.isActive()` check or listing-service read. Thus an inactive member who opens a saved/direct URL gets an actionable-looking form even though navigation correctly hides Listings.

`POST /listings/new` has no early membership check either. With a valid stale session/CSRF and malformed nonempty price, `listingCreate` renders the form with 422 before calling `CreateListing`. With a well-formed price or an omitted optional price, it calls `CreateListing`, whose unchanged `requireActive` runs before idempotency/mutation. `formFail` does not translate forbidden into field validation; it falls through to the existing 403 response. **A valid create command is already refused; no listing creation, authorization bypass or ledger mutation is alleged.**

Editing is not an additional gap: GET edit calls `myListing`, then service `GetListing`, which requires active membership even for an owner's listing. Its refusal becomes nil and the web handler renders 404, without an edit form. Stale POST edit calls `GetListing` first and maps its forbidden error to 403 before form parsing/price redisplay in the handler. `UpdateListing` independently requires active membership. Do not add an edit guard merely to standardize its existing 404/403 behavior.

The list route already calls `ListListings`, which requires active membership, so inactive `/listings` is 403. No inactive listing-list action leak or new template gating is established. Own-history/export exceptions do not authorize own-listing browsing/editing; service `GetListing` deliberately denies those reads.

## Existing coverage and smallest next acceptance

`TestNavigationMatchesCurrentReadableSections` covers one browser through active/suspended/restored/departed, asserting inactive `/listings` is 403 and hidden in navigation. It does not request `/listings/new` or edit. `TestAuthorizationMatrix/create-listing` already expects forbidden for suspended/departed service callers. `TestListingTitleValidationCatalogueHTTP`, `TestListingEditRefusalKeepsStoredType`, marketplace catalogue and money-control tests preserve active forms, field errors, entered text, immutable stored kind and escaping. Practical `TestListingsInboxAndAdminEmptyStatesOfferNextAction` already covers the active listing empty-state publish link. None of the inspected listing tests covers inactive creation GET or its malformed-price stale-form redisplay. This is not a missing-backend-authorization claim.

If root claims this correction, the smallest production change is existing membership refusal at the start of **listingForm and listingCreate only**, after unchanged shared middleware. No service/domain/API/routes/messages/template rewrite is needed. Preserve current frozen-network behavior: `TestFrozenNetworkVisibility` deliberately allows active-member GET `/listings/new` with a read-only banner. Membership eligibility must not become broad network-policy gating.

A small real-HTTP regression should retain one logged-in browser and an active valid create form through active → suspended → restored → departed. Active/restored must retain offer/request form controls and valid CSRF/idempotency fields. Inactive direct GET must return existing 403 without Publish form/action. Submit cached-form POST twice for each inactive state: well-formed values (already-refused positive control) and a malformed-price value (currently redisplays 422); both should return the same membership refusal without form. Keep edit GET404 and stale POST403 as preservation checks if included, rather than new failing behavior. Existing history/export and navigation tests can supply their established positive controls without copying them wholesale.

Take deterministic listing-row/count, audit, transaction/entry and balance/reservation baselines **after** legitimate membership changes, then compare across reads/refusals. Preserve normal CSRF/Origin validation with the real cached session and explicit same-origin request; fixed bodyless assertion messages should identify membership/form outcomes. Baseline source predicts inactive create GET200 and malformed-price POST422, valid create POST403, edit GET404 and edit POST403. No native experiment was run here, so runtime RED/GREEN counts or status observations are not claimed.

Preserve the current31 tree and original practical unique listing tests/templates, QR/QA/SEC-028/bodyless work, prior23 dependencies and held/future source. The proposal patch already qualified by root does not require modification for this next candidate.
