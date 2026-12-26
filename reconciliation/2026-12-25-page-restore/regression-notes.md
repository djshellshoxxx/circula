# UX-030 page restoration regression

Claim: CORE-UX030-page-restore-20261225 (ce91416…).

The starting sources are the released timer2 `app.js` and prior 21-test suite from `circula-currentmain-preservation-20261225/source/old-final`. The original source files and their histories remain unchanged. This directory contains source artifacts only; it does not publish, change refs, alter Go code, or update traceability documents.

The session scheduler cancels both existing timers, compares the absolute expiry to the current clock, ends expired sessions synchronously, shows a warning within the two-minute lead, and hides a stale warning while rearming a capped future schedule. A `pageshow` listener invokes this recheck only for persisted history restores. The existing capped-timer deadline recheck remains in place. There are no new automatic requests, navigation, authentication, server, default, or policy changes.

The general harness now retains all window listeners for each event, so history freshness and session restoration can both run. Its explicit `jumpClock(ms)` advances or reverses the clock without delivering timers, modeling a frozen document. The loading harness remains unchanged. All prior test bodies and assertions are retained byte for byte.

The four appended cases are:

1. `persisted pageshow immediately shows the warning after a frozen page enters the warning window`
2. `persisted pageshow immediately ends a session restored beyond its absolute expiry`
3. `persisted pageshow hides a stale warning after a clock reversal and cancels its old expiry timer`
4. `nonpersisted pageshow leaves session warning state and timer identities unchanged`

Expected qualification: the exact updated test file against the released timer2 script yields the original 21 passing cases, three new negative cases failing, and the nonpersisted positive case passing (22 pass, 3 fail). Against the candidate script, all 25 cases should pass. The writer did not run Node, a browser, or Go; these are expected outcomes for independent qualification.

Keep the test file at `scripts/test_app_messages.cjs` and the chosen script at `internal/web/static/app.js` in a qualification directory so the unchanged source-loading path resolves correctly.
