# Shared join-terms correction — December 1, 2026

## Scope and source

This bounded Core continuation closes reproduced onboarding defects under
GOV-009 and UX-021/022/038/045. It starts from the independently reviewed,
published essential-validation candidate
`2f8189d2801ff34617bbd995e3185f0f5fdc9180` in
[PR #146](https://github.com/djshellshoxxx/circula/pull/146). That candidate is
kept unchanged while its final-head CI runs. The join correction owns separate
handler/template/test files and can qualify as a successor without replacing
the existing candidate or its history.

The [coordinator state](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json)
records the latest published successor, integration order, exact heads, CI and
actual-main outcomes. This checked-in document records source and local
acceptance; later hosted outcomes are recorded there and in the maintained PR
description without adding evidence-only commits to a candidate under test.

| Source | Identity |
|---|---|
| Frozen prerequisite | `2f8189d2801ff34617bbd995e3185f0f5fdc9180` |
| Reviewed production and HTTP tests | `fc11bb70b1bbacfa9def1a4117118e62294f1bec`, tree `795176aba8e3507e66992472a8e5c423160d5404` |
| Reviewed browser scenario | `7d5cb90ee240f278d217f51e7544abb74e68f01b` and correction `2a9099ffcf40a318d279f7b319f1b925e5391cbd` |
| Local source combination | `fc1f406cf3bb931d8cb1da6df5b06c9132366206`; all `internal` files exactly match the tested implementation |

## Reproduced problems and resulting behavior

The shared invitation/open/approval form placed `f-terms_version` on a plain
wrapper around a hidden input. A terms refusal linked the error summary to that
nonfocusable wrapper. The visible consent checkbox had no error association.
It also always rendered unchecked, dropping consent after an unrelated name
error even when the displayed terms had not changed.

The corrected form places the unique target on the checkbox, associates its
inline error through `aria-invalid` and `aria-describedby`, and uses the same
`has-error` wrapper styling as other fields. Existing labels and correction
wording remain intact.

Retaining consent is conditional. The submitted affirmation must be exactly
`1`, its submitted version must equal the currently displayed version, and
there must be no `terms_version` error. A fresh form, invalid or missing
affirmation, malformed or stale version, or rejected consent remains unchecked.
New terms require a fresh action even when a display-name error is encountered
before the service checks the terms version.

An additional invitation race was reproduced: the handler loaded terms before
redemption, then the service correctly refused an obsolete version after a
concurrent publication. The old response still displayed the obsolete body and
hidden version. The handler now reloads its display data after refusal and
before every error-rendering path, including the join-limit refusal. It reuses
the existing invitation lookup and its disclosure gate. Open/approval joining
already loaded its terms after a refused service call.

The production change is four insertions and three deletions across
`internal/web/h_auth.go` and `internal/web/templates/base.html`. Service, API,
policy, authorization, invitation-token, rate-limit and CSRF contracts retain
their existing implementation.

## Executed acceptance

All Go commands used Go 1.26.11, `GOMAXPROCS=2`, the race detector, uncached
execution, package parallelism two and the default vet gate. Package resolution
was checked against the isolated implementation worktree before execution.

| Check | Recorded result |
|---|---|
| Original source plus HTTP/template regressions across all three join modes | Expected failure, 5.703 seconds: missing checkbox target/ARIA and lost same-version consent |
| Original source plus publication-during-redemption regression | Expected failure, 1.664 seconds: obsolete body/version returned after refusal |
| New focused regressions after correction | Passed, 10.364 seconds; preceded the final wrapper class correction |
| Final exact-source acceptance selection, including existing join/security behavior | Passed, 32.425 seconds |
| Combined-source golangci-lint | Passed, zero issues |
| Traceability generation and check | Passed: 531 IDs, zero unknown IDs or duplicates; 13 built rows still lack a direct test citation |
| Browser syntax and discovery | Passed: one test in one file |
| Local browser runtime | Not executed; hosted execution remains required |

The final race selection is:

```sh
go test -race -count=1 -p=2 -timeout=5m ./internal/web \
  -run '^(TestJoinTerms(CorrectionHTTP|ConsentRetentionGuards)|TestJoinInvitationRefreshesTermsAfterRefusal|TestTermsPages|TestTermsPagesCatalogue|TestInvitationsAndApprovalJoin|TestJoinByInvitationLink|TestInvitationOnlyJoinHidesNetworkFromNonmembers|TestPublicJoinModesRemainAccessible|TestNetworkJoinLimitRefusalIsThrottledInWeb|TestJoinRateLimited|TestCSRFRejections)$'
```

These twelve selected top-level functions cover the new correction and nearby
existing behavior. The new HTTP tests verify invitation, open and approval
joining; escaped retained input; fresh and no-terms forms; invalid consent;
updated terms following both name and consent refusals; and the existing
anonymous form boundary. Refused joins preserve membership, acceptance, audit,
invitation-use and ledger-entry counts. Corrected success and same-person retry
leave exactly one membership and acceptance of version 2, with active or pending
status appropriate to the joining mode and one invitation use where applicable.
The successful retry assertions cover membership, acceptance and invitation-use
counts; the complete five-count equality check applies to refusals.

The concurrent-publication test uses a one-shot atomic store wrapper outside
the write transaction. It calls ordinary `PublishTerms` immediately before
redemption validates consent, so the failure follows the real handler and
service without adding a production test seam.

Saved baseline test sources, failing logs and passing logs are compressed in
[the evidence directory](evidence/join-terms-2026-12-01/). Their raw and archive
SHA-256 hashes, commands, source identities and limits are in
[receipt.json](evidence/join-terms-2026-12-01/receipt.json). Independent review
approved the exact implementation, its failure/acceptance binding and the final
browser scenario.

## Browser acceptance and remaining qualification

`e2e/tests/join-terms-correction.spec.js` creates an isolated instance through
existing helpers and uses normal registration, network setup and administrator
terms forms. Its open-join journey checks an unchecked refusal, summary focus,
Tab/Enter navigation to the checkbox, Space activation, same-version retention
after a name error, and stale-consent clearing after publication of version 2.
It explicitly requires the revised terms text to be visible and the old text to
be absent before acceptance. Successful retry must show version 2 accepted and
one visible directory membership before and after reload.

The pinned browser download previously returned HTTP 403, and the local system
launcher has no browser binary. Syntax/discovery results establish no runtime
browser pass. Final hosted CI must execute this new scenario and the existing
browser, axe and keyboard suite.

The complete 315-top-level/946-named-event web/messages race result recorded
for PR #146 belongs to its frozen source. This continuation has the bounded
local acceptance above and requires its own final-head CI. It also requires
ordinary integration and separate resulting-main Linux/Windows/macOS
qualification. Check live coordinator and PR records before repeating work or
treating a source checkpoint as the latest outcome.

UX-022/038/047 remain partially qualified across the whole application. L9
storage-fault boundaries, policy-held #83/#85/#86/#94/#107, all fifteen isolated
future modules, locale scope, manual accessibility, external security, licence
and release decisions keep their recorded gates. The standalone member terms
page is outside this bounded join-flow correction.

## Hosted browser failure and canonical-path repair

Hosted run [46635631738](https://github.com/djshellshoxxx/circula/actions/runs/46635631738)
passed its six non-browser applicable jobs. Its browser job failed on this new
scenario at line 33: setup successfully reached /n/terms-correction/, while
the assertion required the bare path. The registered dashboard route requires
the trailing slash. The later successful-join assertion contained the same
defect. Both now require the exact canonical path. All response-status, consent,
keyboard, terms-version and membership assertions remain intact.

An independent review approved the exact two-line repair. Node syntax, diff
whitespace, and all 26 browser-helper tests passed locally. The
[repair receipt](evidence/join-terms-2026-12-01/browser-canonical-path-repair.json)
binds the hosted failure and reviewed test blob. The original production
correction is unchanged by this repair. Local focused race/browser execution
and all checks on the corrected published head are separate pending gates;
the failed original run does not qualify the repaired candidate. Ordinary
integration and resulting-main native checks remain required.
