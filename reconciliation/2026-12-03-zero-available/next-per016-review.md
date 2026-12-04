# PER-016 departure blocker links — bounded read-only review

Reviewed 2026-12-03. Main: `15733e653554c9d189a1055d4699c44a05ab1b01`. Separately owned practical work: `de2887a21769e83e6aa9fbca98e9deb8a8c3d831`. No product changes, runtime requests, tests, probes, remote mutations, held-route adoption or activation were performed. This report is a next-queue candidate, not an implementation or a claim that PER-016 is complete.

## Concrete gap and specification provenance

The gap exists in both pinned heads: the leave preview renders a disputed transaction identifier and the last-administrator blocker as ordinary list text. The member cannot follow either blocker from that list.

Instructions and authoritative specifications were read before implementation evidence: `CONTRIBUTING.md`, `docs/specs/README.md`, `00-conventions.md`, then the relevant current PER/DOM/FR/UX documents. Historical status rows were treated as evidence labels, not normative authority. In particular:

- `docs/specs/02-personas-journeys.md:175-181`, PER-016, Accessible states: “Blockers are listed as text links to the items, not only as counts.”
- `docs/specs/04-functional-requirements.md:176-181`, FR-014, Acceptance: the refusal “lists each blocker as a link to the item.” FR-015 at 183-187 applies the same blocker/departure rules to administrative offboarding.
- `docs/specs/03-domain-model.md:315-321`, DOM-024, allows pending proposals to be auto-cancelled, with audit records. The current implementation uses that option. This review does not propose turning proposals into blockers, despite PER-016's more general error-state wording.

PER-016's links criterion is unchanged in practical. FR-014/FR-015's full spec file is byte-identical in the two heads. Main's refreshed PER-016 status row independently identifies the same plain-text gap, but the claim here rests on the requirement and code, not that row.

## Evidence and duplicate-work check

All paths below were read through GitHub at the exact commits. Paths were located using the recovered main metadata; no replacement checkout, Go environment, or prior bounded source-aid review was recreated.

| Evidence | Main behavior | Practical comparison |
|---|---|---|
| `internal/service/departure.go:308-324` | `departBlockers` appends `disputed transaction ` plus the transaction ID, and `last active administrator`. | Identical blob `0b5b7d120b62c6c820b6ee4ddf354112be98e576`. |
| `internal/service/departure.go:327-360` | `DepartPreview.Blockers` is `[]string`; preview is read-only. | Same identical blob. |
| `internal/web/h_gov.go:231-246` | `leaveRender` obtains preview and assigns `p.D = pv`; no link view data. | Entire leave handler tail, from `leaveForm` through `leavePost`, is identical, although whole-file blob differs for other work. |
| `internal/web/templates/leave.html:3-6` | `<ul>{{range .D.Blockers}}<li>{{.}}</li>{{end}}</ul>` provides no anchors. | Identical blob `ac3478541ca6ff0f295d6087701ae454f95180df`. |
| `internal/web/messages/en.json` | `leave.resolve` tells the member to request a dispute decision or make another member administrator, without blocker links. | All `leave.*` entries are identical; whole-file blob differs. |
| `internal/web/terms_rules_leave_catalog_test.go` | Template test verifies escaped blocker text and suppression of the leave form; does not require blocker anchors. | Identical blob `f95c44fad96ceddeb962f8d1042a1ca1b11c4500`. |
| `internal/web/gov_h1_test.go:110-144` | `TestLeavePages` checks last-admin text, blocked form suppression, confirmation, and proposal cancellation. | Identical blob `b1f08658768d9095190dc7ad2a32091fea58bdb1`. |
| `internal/web/gov010_leave_export_test.go` | `TestLeaveOffersSelfExport` exercises CSV/JSON downloads before departure, blocked export offer, and export after departure. | Identical blob `bbc048d2e6bd9569a0558b28b795aca0cadd8854`. |
| `internal/web/messages/terms_rules_leave_test.go` | Existing message/escaping/identifier tests. | Identical blob `b6fac070e691f1d22c34d1f8b05f99e4c3d3a7db`. |

Thus the larger practical head does **not** already fix this gap. This conclusion is bounded to the exact files and commits above, not a review or ownership claim over its other work.

## Minimal safe design for a later authorized patch

Keep the existing service blocker list and departure transaction unchanged. Add a web view model that embeds the preview and adds display rows `{Text, Href}`. Render ordinary escaped text/anchors through `html/template`; never construct trusted HTML or take URLs from blocker text.

Map only recognized existing blocker formats:

1. `disputed transaction <id>`: accept the exact prefix and a `domain.ValidRecordID` identifier; build the same-network read-only URL `/n/{slug}/trades/{id}`. `internal/web/h_trades.go:17,269-274` already registers the route and delegates authorization to `GetTransaction`. Linking the transaction avoids inventing a dispute identifier unavailable in this preview.
2. Exact `last active administrator`: offer a same-network link to `/admin/members?status=active`, where existing role-management links let an administrator select another active member. `h_admin.go:17,97-113,131-160` and `templates/admin_members.html:21` show these existing controls. This blocker has no distinct item ID. Treat this destination as a concrete design choice requiring a reachability test, not an already accepted interpretation that a generic list satisfies every possible reading of “to the item.” Do not preselect another member or execute a role change.
3. Unknown/malformed strings: preserve escaped text with no link. Never drop a blocker or invent a target. The current two recognized strings receive links; fallback exists for safe forward compatibility and must not be used to claim unknown blocker types meet the criterion.

This mapping is presentation of service output; it must not decide whether departure is allowed. Continue using the original preview blocker list for leave-form suppression. Avoid API schema changes or parsing changes to the service error contract. New member-facing fixed labels belong in the message catalogue. If string coupling is unacceptable during implementation review, use explicit typed preview metadata in a separately scoped service change rather than broadening this patch silently.

Retain the existing routes and service calls for GET preview, confirmation-error rerender and conflict rerender. The leave POST still calls `DepartMember`, which recalculates blockers within its write transaction (`departure.go:91-103`); stale previews cannot bypass the guard. Preserve proposal cancellation/audit/notices, retain/settle-to-zero behavior, posting gates and settlement dual control. Preserve the original last-admin guard (`membership.go:87-100`), export form ordering and availability, hidden CSRF fields and POST methods. Links only navigate to existing read routes; no new role mutation or automatic dispute resolution belongs here.

## Genuine acceptance work for that later patch

These checks were **not run**. No Go SDK/caches are available in this replacement environment. Existing tests cited above were read, not reported as passing.

- Add an HTTP test that creates a real completed trade and open dispute through existing service test fixtures. As a party, GET leave, locate the named blocker anchor by parsed DOM/link text, assert its exact same-network trade URL, follow it, and assert the correct trade is displayed. Assert the blocked page omits the departure form while keeping both self-export formats. A string-contains test alone cannot prove the URL works.
- In the last-active-admin fixture, GET leave and follow the actual blocker-management anchor. Assert the active-members page is reachable under the same session and provides the existing role controls. Departure must remain refused. If this destination cannot be reached under an already-supported nonstandard principal, retain authorization and resolve the navigation design; do not extend roles or held routes.
- Exercise stale-preview conflict: fetch an unblocked leave form, introduce a real dispute, then submit the original form with valid CSRF and confirmation. Assert conflict, newly linked blocker, unchanged membership/proposal state, and available export. Also test the missing-confirmation rerender if the view-model change touches that path.
- Extend template/catalogue tests for escaped labels, exact literal IDs, Unicode/metacharacters, and unknown or malformed strings. Parse the DOM and assert no external/`javascript:` links, no unexpected anchors, and no rendered markup from message or blocker text. Valid links must be built from fixed same-network routes and validated identifiers.
- Use existing CSRF coverage or a focused missing-token POST assertion to establish that leave still cannot mutate without CSRF. Retain and run `TestLeavePages`, `TestLeaveOffersSelfExport`, `TestDeparturePreviewAndNotices`, the settlement gate tests in `departure_test.go`, and the >500-proposal cancellation regression. Additional service rules need not be reimplemented or mirrored in web tests.
- Run the appropriate focused packages and the repository-required checks when an implementation environment is available. Passing the above establishes only the blocker-link correction and preserved sampled rules, not whole-PER-016 completion, all offboarding accessibility, or release readiness.

The status row cites `TestDepartureBlockersAndAdminOffboarding`; its definition was not recovered in this bounded review, so it is not asserted as inspected test evidence. The source review also does not assess completeness/pagination of all blocker kinds; those are separate questions and must not be folded into this presentation fix.
