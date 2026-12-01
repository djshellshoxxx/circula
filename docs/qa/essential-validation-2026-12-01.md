# Essential validation completion — December 1, 2026 Pacific

## Current-state analysis and scope

The run began at main `a6a8231947bcc90ea28914a282067678df7b2a88`.
Its [actual-main qualification](https://github.com/djshellshoxxx/circula/actions/runs/46241577603)
passed all nine applicable jobs, including native Windows and macOS. The older
handoffs calling those checks pending were historical checkpoints.

The core ledger, trading, account-security, backup/recovery and administration
workflows already exist. The immediately actionable unfinished work was two
unintegrated Core validation/UI PRs plus a confirmed catalogue gap. The earlier
beta matrix's assertion that every row was complete contradicted its own
partial L9 storage-fault row; its estimate is corrected rather than converted
into a new unsupported completion percentage.

| Area | Verified disposition in this continuation |
| --- | --- |
| Shared-page time zones and announcement body labels, #145 | Independently reviewed; seven applicable source jobs passed in [run 46243443314](https://github.com/djshellshoxxx/circula/actions/runs/46243443314); normally merged as `765c11455408b383853c72b697bc4de29f5c874c`. Resulting tree exactly equals source tree `390aa7b58e4d1151d2385d11c2ffd0b0e20b34da`. |
| Policy bound-detail catalogue, #146 | Original head `8d4dfb3a49e93aa78da889d890eee08c11bb13b6` independently reviewed and preserved. Its [seven-job source pass](https://github.com/djshellshoxxx/circula/actions/runs/46609535833) is not qualification of the expanded candidate. |
| Announcement title-control detail | Exact mapping implemented and independently reviewed; genuine missing-key and real HTTP catalogue-routing failures recorded before correction. |
| Deleted announcement replacement | Reproduced a missing/unlinked correction field; implemented visible selector, inline error/ARIA association and matching field label. |
| Whole UX-047 / whole specification | Remains partial. These bounded fixes do not supply remaining locale, storage-fault, manual or external acceptance. |

Final published-head, merge and actual-main outcomes belong to
[PR #146](https://github.com/djshellshoxxx/circula/pull/146) and the
[guarded coordinator record](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json).
The new main after #145 has its separate [run 46626471967](https://github.com/djshellshoxxx/circula/actions/runs/46626471967).
Source passes never stand in for a different combined or actual-main tree.

## Changes and acceptance

### Stale replacement correction: UX-021, UX-022, API-064

An administrator can load an announcement as a replacement target while another
tab subsequently deletes it. The service correctly rejects that stale target.
Previously, the form hid its replacement selector when no current announcements
remained, although the error summary linked to that selector. Even with another
option present, the selector had no inline error or ARIA error association.

The correction retains the existing selector when its field has an error, links
the inline error to it, and uses the same label in the summary and visible form.
Only current options and None are shown. The domain rejection and all request
protections remain intact.

`TestAnnouncementReplacementRemovedBeforeSubmit` covers zero/one remaining live
choice, retained escaped title/body/schedule, no new announcement or publication
audit event on refusal, and successful correction to None.
`TestAnnouncementReplacementValidationPreservesContracts` covers a valid option
retained after another field fails, CSRF and administrator restrictions,
successful replacement and identical idempotent replay, and the existing
generic refusal for an already superseded record.

The original HTTP regression failed at #145 source in 9.637 seconds; the same
regression passed after correction in 9.416 seconds. The expanded race selection
passed in 16.963 seconds. Independent review approved source
`42b75076a2a0ba37e2f38903911e3d446b8f9b25`; its three source/test files were
preserved in local integration commit `fbb6391`.

### Announcement title-control detail: UX-047

Only the exact `title` / `must not contain control characters` pair maps to
`validation.detail.announcement_title_control`. The known title-length and
announcement-body mappings stay intact. No validation or API error changes.

`TestAnnouncementTitleControlsCatalogueHTTP` submits interior newline, NUL,
DEL and U+0085 controls through the real HTTP handler. It checks the 422,
summary/inline association, escaped retained text, absent publication rows/events
and an accepted ordinary Unicode title. Separate controls retain unrelated
fields, near matches and the listing-specific invisible-character wording.

Missing-key tests failed before the catalogue addition. Because the final English
equals the original literal detail, a temporary distinct catalogue value was
also used to test actual routing. All four HTTP cases failed without the mapping
and passed with it. The original English catalogue was restored in a `finally`
block before ordinary-source qualification and commit. The temporary marker is
absent from the product catalogue. Ordinary-source targeted race tests then
passed for both web and messages packages (28 named test/subtest pass events,
zero failures/skips). Local product commit: `995fb62`.

### Policy catalogue composition and routing

The three-way composition preserved every #145 catalogue entry and all twelve
#146 additions; the final catalogue contains 1,499 entries. Captured numeric
bounds remain exact strings, without new parsing, overflow or locale-grouping
behavior. `refusal.go` retains choice handling, exact constraints, scoped policy
dispatch and the form-specific label helper.

`TestPolicyBoundDetailRoutingUsesCatalogueAndPreservesLiterals` temporarily
copies/restores one argument-free rule and redirects it to distinct existing
catalogue text. Ten subtests prove policy dispatch and literal fallback for
unrelated/unknown/inexact fields and prefixed/suffixed/newline/changed details.
Go overlay mutations outside the product tree proved the regression fails both
when dispatch is removed and when field scoping is removed. The focused race
selection passed in 1.192 seconds. Reviewed test source `850e474` is preserved
as local integration `39477cc`.

### Browser acceptance

`e2e/tests/announcement-replacement.spec.js` adds a two-tab browser scenario:
create/select/delete a target, receive 422, reach the visible correction select
through the error-summary link using Tab/Enter and pointer activation, retain
literal unsafe-looking text, choose None, and publish exactly once after reload.
It cleans up its own records and preserves the shared fixture announcement.
The zero-live-option case is separately covered by HTTP tests.

Independent source review approved `52db0cfd45e20c72f736f111956dfb0904a31f55`
(local integration `dc578f2`). Syntax and Playwright discovery passed; one new
test was discovered. **Those checks did not execute a browser.** The pinned
Chromium download returned HTTP 403 and the system launcher has no installed
binary. Final combined-head hosted browser execution remains a required gate;
manual screen-reader acceptance is a separate release requirement.

## Local tooling and verification

Go 1.26.11, golangci-lint 2.15.0 and govulncheck 1.1.4 match repository pins.
Go/linter downloads were checked against publisher SHA-256 values. Module and
E2E dependency installation succeeded without manifest changes. Python's required
YAML/JSON Schema libraries were already installed.

The source checkpoint has passing focused race checks, full `go vet ./...`,
final affected-package vet, golangci-lint (zero issues), and govulncheck (no
vulnerabilities reported by that scan). The production command builds successfully.
Node helper tests passed 26; Python
export-reader tests 49, QA runner tests 4, threshold tests 8, and hygiene tests 4
passed. Action pin/permission and whitespace checks passed. Requirement
traceability was regenerated from the combined source: 531 IDs, zero unknown
or duplicate IDs, with 13 built requirements still lacking a direct test citation.
Those 13 are not silently marked accepted.

The complete web/messages race suite is recorded separately from the focused
checks; consult the [source evidence receipt](evidence/essential-validation-2026-12-01/receipt.json)
and final coordinator result.
All required final-head CI jobs, including full repository race, contract/load,
fuzz, target builds, reproducibility and browser acceptance, remain prerequisites
to integration. Subsequent actual-main native qualification is distinct.

## Remaining essential work and continuation

- Finish the final #146 qualification/integration and actual-main checks before
  opening another overlapping validation branch.
- UX-047 remains partial; verify the next unclaimed reachable application-authored
  message gap against current handlers before adding catalogue mappings.
- L9 still needs broader read/fsync/truncate, checkpoint and uncertain-commit
  storage-fault qualification. Existing WAL/disk-full results cover their named
  boundaries only; see [the storage qualification record](sqlite-storage-failure-qualification.md).
- Preserve policy-held #83/#85/#86/#94/#107. Reviewer recovery independence,
  operator authority/dual approval and activity-signal visibility/retention need
  their recorded substantive decisions.
- Keep all fifteen future modules isolated/HOLD; manual accessibility, external
  security review, licence and release decisions retain their existing gates.

Next worker: claim only explicitly released coordinator state with a guarded
observed-parent update; refresh main and #146's actual head/CI/reviews; complete
the existing candidate if still open, or verify its already-completed integration.
Do not redo #145, policy-bound externalization, title-control routing, stale
replacement correction or their completed acceptance. Select one genuinely
unclaimed Core gap only after reconciling this record with current source.
