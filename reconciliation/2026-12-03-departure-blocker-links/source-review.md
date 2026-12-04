# PER-016 departure blocker links — independent final source review

**Disposition: approved for the bounded isolated native qualification. No unresolved actionable source finding in the frozen four-file draft.** This is source review, not execution, formal PR approval, integration authority, or published-combination qualification.

Reviewed main `15733e653554c9d189a1055d4699c44a05ab1b01` and prior prepared tree `f1eed0594aae933660876dd8f1b7d1182169a5a4`. Root's private proposed GREEN tree is `5cf4bc82b20b2785723073fb4378f7f7f9a12001`; this review inspected the corresponding four source postimages, the prior17 catalogue blob through the local Git object repo, and the source manifest. Whole-tree proof remains root's separately recorded evidence.

## Frozen source bindings

| Path | SHA-256 |
|---|---|
| internal/web/h_gov.go | f3567939dd3f2d27641ea0a34222b980149079ad4f4bf9cf45a527b00d7ff87c |
| internal/web/templates/leave.html | 04c25490559a9f71e083f30df4626eca61c007817a70c29c0415fa3bc63c2e32 |
| internal/web/departure_blocker_links_test.go | eea53786202e8839ef3af2148ed9124f495760b51e309518076a7378195518c0 |
| internal/web/terms_rules_leave_catalog_test.go | 0be78cc9ab5451b227193542129193cea81989f48bd07c41205034815e61ad8b |

## Production assessment

The adapter embeds the unchanged `*service.DepartPreview` in `leaveData`, adds `BlockerRows`, and decorates the existing program-authored blocker strings. The original `.D.Blockers` still controls refusal and form suppression. Every row retains original text. Unrecognized/malformed text gets no guessed URL and is rendered through ordinary `html/template` escaping.

The disputed-transaction mapping uses the exact prefix and `domain.ValidRecordID` before appending to the resolved network's fixed trade route. That validator requires the full 36-character UUID spelling and excludes route delimiters, schemes, queries, fragments, and HTML delimiters. The destination retains existing service tenant and party authorization; no extra lookup, identifier disclosure, route registration, or service rule was added.

The last-active-admin destination is the existing active-member list. It is a practical next action for the non-item blocker: that page exposes the other member's existing grant-admin confirmation link. The mapper does not choose a person or issue a mutation.

The design review's MFA reachability finding is repaired narrowly: an active effective administrator with `!c.isAdmin()` links to the existing auth-only enrollment page. In the inspected `GetNetworkAccess` / `principal.requireAdmin` flow, after successful read access and active/admin-role checks the remaining capability refusal is the MFA-enrollment gate. Short-circuit evaluation protects nil membership. Administrator guards remain unchanged. Temporary-role lasting-action restrictions remain unchanged and were not activated or tested.

`leavePost` and service departure code are byte-unchanged. GET, unchecked-confirmation rerender, and transactional stale-blocker conflict all use the same adapter rendering path. Export forms, hidden CSRF fields, explicit checkbox label-for from the prior17 aid, consent semantics, role/ledger rules, and prior app/catalogue behavior are retained. No message/default/locale/schema/dependency changes.

## Tests and retained assertions

The new HTTP test compiles against the RED baseline because it calls existing helpers/APIs only. It follows the actual blocker anchor found within the rendered notice list rather than accepting an incidental navigation link. It checks a completed trade with a real open dispute, ordinary last-admin handoff navigation, MFA enrollment while the protected list remains 403, stale-preview transactional refusal, proposal and sampled-balance retention, exports in both formats, unchanged active membership, and missing-consent/CSRF refusals.

The supported MFA fixture creates the ordinary stored role first, then rebuilds the service over the same store with the existing MFA setting enabled. Cheap Argon parameters and clock match the existing fixture; no prior MFA state needs preservation. Random default record IDs in this replacement service avoid resetting the deterministic fixture ID sequence. The browser starts after server replacement, and test cleanup retains the store/server lifecycle.

A review finding corrected a draft expectation of 403 for a non-party trade URL to the existing privacy-preserving 404 behavior (`GetTransaction` returns NotFound; web.fail maps404). This happened before any Go execution and is not a product/test RED. No assertion was weakened: the final test now asserts the actual documented private-not-found contract.

The catalogue file was compared directly with its prior17 Git blob. Its only edits are a test-owned anonymous structural wrapper supplying escaped unlinked rows, plus an additional escaped list-item assertion. Every existing assertion, fixture, and the two prior complete-known-fixture masks remain unchanged.

The fallback regression intentionally tests template rendering with test-owned rows. It proves visible escaped/unlinked rendering for hostile and malformed strings; it does not independently execute the production mapper on synthetic service output. Production recognition/UUID validation is source-reviewed. The HTTP test executes recognized real-service mappings. Do not overstate this as exhaustive mapper fuzzing or runtime cross-tenant proof: the non-party case is same-network; fixed network construction and existing GetTransaction boundaries support the cross-tenant source assessment.

## Qualification selection and limits

The source manifest selects eight parents and twenty named executions: new five-subcase HTTP test, new fallback parent, and six existing leave/export/confirmation/catalogue parents. The four link-dependent leaves should produce only the exact missing-anchor marker on RED; their parent also fails. The consent/CSRF and fallback controls should remain passing. GREEN must execute the same names with no skip/failure/race warning. These are expected outcomes only until native receipts establish them.

Recommended existing tests are precisely the manifest selection: TestLeavePages, TestLeaveOffersSelfExport, TestLeaveConfirmationCorrectionHTTP, TestLeaveCataloguePreviewAndControls, TestLeaveConfirmationCatalogueStates, and TestTermsRulesLeaveCatalogueEscapesMessages. Prior unrelated milestones need no repeat for status; actual larger integration still needs all required gates.

This approval covers the isolated presentation correction and focused regressions. It does not qualify administrative offboarding as a whole, every blocker type/future service format, actual browser/assistive technology, all services, full project, native platforms, main, or formal approval.

## Integration preservation note

The existing practical head has a different whole `h_gov.go` blob even though its leave tail was previously compared identical. The new nineteen-path aid therefore introduces another whole-file exception beside the English catalogue. The source owner must apply only the reviewed leave-tail hunk after fresh exact preimage checks and preserve unrelated practical bytes. Never replace practical h_gov.go or en.json wholesale. Ownership, qualified published composition, inventory/handoffs, formal/protection gates, and resulting-main evidence remain separate.
