# Independent review of UX-026 session warning focus fix

Disposition: no blocking finding in the two-file change. The production fix is minimal, the test changes retain the existing behavioral checks except the necessary reversal of the conflicting focus expectation, and the supplied RED/GREEN evidence identifies the removed focus call as the cause of the observed failures.

## Reviewed scope and source identity

Reviewed frozen files under `/home/agent/circula-session-focus-20261203/source` against the matching files in `/home/agent/circula-ux023-20261203/hint-checkout` and prepared tree `d2d5d7299845c5de23ba5bf8202d91949d82a0e0`. Reviewed the complete test source, source diff, original app snapshot, phase-one test snapshot, raw RED/GREEN logs, receipts, proof generator text, source proof, and patch bytes. This reviewer did not rerun application code, Node tests, browsers, global setup, patch application, or the proof generator.

Independently read Git objects and verified that final tree `ebb6efd520d43aa0224870eb000a921f0b7c6974` differs from the prepared tree at exactly `internal/web/static/app.js` and `scripts/test_app_messages.cjs`. This establishes preservation of all prior prepared-tree paths outside those two files. The resulting complete diff from main `b0ab3d2a7c74dd771083ae2f57dffbf47e959028` has the recorded 14 paths; this review does not requalify the earlier 12-path work.

Verified both final-tree file blobs match the frozen local source bytes and the proof-recorded blob identities. Verified the focus-only and complete patches exactly match Git diffs for their stated base/final tree pairs and match their recorded SHA-256 hashes. The coordinator proof records strict forward/reverse private-index application; this reviewer inspected that procedure and its receipt without rerunning it.

## Production behavior

The sole production delta removes `box.focus();` from `show()` at original `internal/web/static/app.js:113`. No other production byte changes. `show()` still updates the supplied message, extension availability, return URL, visibility and expiry timer; `schedule()` still supports timer-triggered and already-near-expiry warnings. Extension POST, CSRF header, same-origin credentials, success/failure handling, dismissal and expiry handling remain unchanged. The initial error-summary/flash focus logic at lines 1-6 remains unchanged.

This directly addresses UX-026 at `docs/specs/08-ux-accessibility.md:196`, which forbids asynchronous focus movement without user action and allows focus after a submitted form. The status row at line 51 explicitly identifies this timer-focus defect. The existing template alert role and native controls remain unchanged. No focus restoration, timer redesign, template change or unrelated semantic adjustment is introduced.

## Test assertions and limitations

The test harness still loads and executes the real production `app.js` from disk. It now records focus calls and `document.activeElement` using synthetic elements, initially with the draft active. Tests check both active-element identity and absence of programmatic focus calls. These are meaningful checks for this code defect; the original production call demonstrably trips them.

All pre-existing test bodies and substantive assertions remain present. The one changed pre-existing expectation is `session-warning.focused` from true to false, required by UX-026. Existing warning text, two-minute lead, extension availability, return URL, dismissal, expiry, draft retention, fetch method/credentials/CSRF, timer replacement, failure handling, server-formatted expiry and loading behavior assertions are preserved. New checks cover delayed warning, immediate extendable warning, fixed warning, expiry and successful extension/rescheduling. A new test preserves intentional initial error-summary focus, flash focus, and summary priority when both exist.

The suite simulates clicking controls by dispatching their callbacks; it does not model actual pointer/keyboard focus, Tab order, focus loss when a focused control is hidden, rendered visibility, live-region accessibility-tree updates, native DOM event semantics, HTTP or CSP. Its synthetic `focused` field is a historical flag, while `document.activeElement` supplies the current-focus assertion. The new initial-summary/flash test demonstrates script intent rather than proving a preceding native form submission. The unchanged production code and existing browser correction coverage support preservation of manual and post-submit semantics, but this run supplies no new browser proof of them.

## RED/GREEN evidence

Independently recalculated SHA-256 hashes of both raw stdout/stderr logs, original app snapshot, phase-one test snapshot and final source, and matched them to the supplied receipts/proof.

| Evidence | RED | GREEN |
| --- | --- | --- |
| Command | `node --test scripts/test_app_messages.cjs` | Same command |
| Node | v24.22.3 | v24.22.3 |
| Result | exit 1; 20 tests, 16 pass, 4 fail, 0 skipped | exit 0; 20 tests, 20 pass, 0 fail, 0 skipped |
| app.js SHA-256 | `82020b74ba76e657af6a7c65616eb09e912fe52e167fb599874e7cdfa275be4d` | `8b3b297e4977067ed6bfcf5c37cf6884f84274e3e7747ef1f67976027ce56da3` |
| Test SHA-256 | `743f99bce2887e0203725e32c99c4a6e1fc90d275908adb5d7f82f13d2f9aa98` | Identical |
| Before/after source | Both files unchanged during execution | Both files unchanged during execution |

The original app snapshot matches both the RED receipt and the prepared-tree app bytes. The phase-one test snapshot matches the RED receipt, GREEN receipt and final test bytes. The final app differs from the original by exactly the removed focus call. The four RED failures are focus-only assertion failures: the delayed-warning historical focus flag, immediate-warning active element, fixed-warning active element, and successful-extension active element. Because execution stops at each first failure, later assertions in those RED cases are not claimed as executed; the GREEN run reaches and passes them. Raw stderr is empty in both phases. The earlier coordinator wrapper/argument-length errors are orchestration errors, not product test RED evidence.

This is Node VM evidence with synthetic DOM, timers and fetch, not native browser, real HTTP/CSP or screen-reader evidence. UX-026 must not be represented as fully accessibility-qualified on this basis; screen-reader qualification remains open. No publication or integration was performed by this reviewer.
