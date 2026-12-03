# UX-026 session-warning focus correction

December 3, 2026. Prepared correction: session warnings reveal their existing live alert without moving keyboard focus away from the current control. The production change deletes only `box.focus()` from the warning's `show()` callback. Warning/expiry timing, message text, login return path, draft retention, extension POST/CSRF behavior, and intentional error-summary/flash focus after submission remain unchanged. The existing alert role and controls are preserved.

Normative UX-026 in `docs/specs/08-ux-accessibility.md` requires asynchronous announcements without unsolicited focus movement. Its current status explicitly identifies this defect. Main15733 and practicalde288 have byte-identical app.js containing the old focus call. No policy decision or new interaction contract is introduced.

## Actual execution

Node24.22.3 executed the complete production app.js through the existing `scripts/test_app_messages.cjs` VM harness. The harness tracks `document.activeElement` and calls to focus, with synthetic DOM, timers and fetch. This is executable script-boundary evidence, **not native browser, real HTTP, screen-reader or full UX-026 acceptance**.

| Phase | Actual result |
|---|---|
| Strengthened tests, original script | exit1;20tests16PASS4FAIL0SKIP |
| Same immutable tests, single-line production deletion | exit0;20tests20PASS0FAIL/SKIP |
| Syntax checks of both final files | both exit0 |

The four original failures are focus mismatches for delayed warning, immediate extendable warning, immediate fixed warning, and successful extension/rescheduling. This is actual assertion RED, not an environment/fixture/compiler failure. Raw output and command/hash receipts are retained. Final tests assert focus preservation through warning/expiry/rescheduling and preserve all existing timing/message/request/draft/navigation assertions. Separate checks retain initial error-summary/flash focus and error-summary precedence. The old test's expectation that timer-driven focus was correct is intentionally reversed to match normative UX-026; it is not silently removed. Tests are byte-identical between RED and GREEN; every other production app.js byte is unchanged. Inputs remain unchanged during both runs.

Manual focus after hiding a focused warning control, browser keyboard order and screen-reader announcement behavior have not been newly qualified. No global browser setup, held-signal activation, Go build/tests, SDK download or native platform execution occurred in this task. Earlier focused Go/Chrome/native results retain their original trees and do not qualify this changed app.js.

## Source and integration

Final prepared tree: `ebb6efd520d43aa0224870eb000a921f0b7c6974`, over prior12path tree `d2d5d7299845c5de23ba5bf8202d91949d82a0e0`. Private-index reconstruction proves only app.js and test_app_messages.cjs differ from that base; all12 prior paths are preserved. This source folder contains only the two files, not a supported full application checkout.

`focus-only.patch` is9695bytes SHA256 `a4c1b9ec3a7857e0e4bf9e10a374a5f57293b63c73eeb625067dc10adc73bd6a`. The consolidated `complete-main-code.patch` is53206bytes SHA256 `f307a42b25b1a8509981cbe5790b7d2cecc84a40665e77e5dda0183332af6f12`, mainb0ab to final14paths; it supersedes old10/11/12path combined aids. Both strict private-index forward/reverse checks and diff whitespace checks passed. Apply ONE guarded composition through the existing source owner, preserving newer changes/history. Do not stack older overlapping aids. Practical's English catalogue differs overall; retain the previous exact-key/hunk warning and never replace its whole catalogue.

Prior source/tests, native proof and authority bounds: [UX023 checkpoint](https://github.com/djshellshoxxx/circula/blob/aaaebc35a994346de1da1597c6ac908fb4f2dd62/reconciliation/2026-12-03-ux023-money-controls/README.md), linking completed confirmation/CSP/Windows/Mac evidence. Reuse unchanged proof; do not rerun those milestones. Committed traceability is still stale; no new generated inventory or full CI pass is claimed here. Actual final candidate needs fresh generation, inventory/HANDOFF/TODO reconciliation and qualification.

## Ownership and next action

Only task CORE-UX026-session-warning-focus-20261203 is owned by this lane; its isolated work is preserved before explicit release. Canonical coordination branch never merges main. Global owner codex-autonomous-01a2318d-20261201 remains recorded active/workers_finished=false; source/foreground/Windows-localL9 ownership and claimed later decision provenance remain unreconciled. No age-based takeover or inherited integration authority. SEC026/GOV021/recovery limits and15future activation/integration holds remain.

Fresh metadata:188heads over100+88 pages,187unchanged versus prior stored census, only coordinator advanced; no names added/removed. This is metadata, not a new semantic review of all heads.29inherited semantic dispositions/unavailable anchors remain uncertain. Three open held PRs83/85/107; no product branches/PRs/merges by this lane. Main remains15733e653554c9d189a1055d4699c44a05ab1b01, practicalde2887a21769e83e6aa9fbca98e9deb8a8c3d831. Actual-main Core47109134789 remains7success/WindowsFAIL/MacCANCELLED. Protection403 remains unknown. Earlier149/150/151 integrations and86/94closures are complete; do not repeat them.

Next: recorded integration/source coordinator reconciles ownership/provenance, composes the current14path aid once into the existing candidate with fresh preimages, generates actual inventory and obtains all required published-combination Go/race/security/browser/native/formal/protection gates. Merge normally under serialization, then qualify actual main separately. This bounded fix does not complete all Core/UX026/UX047/L9/manual/external gates. Continue another concrete unheld gap when available; do not invent status busywork or repeat finished tests.
