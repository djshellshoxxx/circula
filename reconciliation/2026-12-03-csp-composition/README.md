# Isolated session-extension CSP composition — December 3 Pacific

Prepared, not published to a product branch: the existing PR149 session-extension CSP fix and its regression files now have a reproducible four-path composition onto pinned PR151, with two browser response guards strengthened after independent review. This is a partial integration aid, not a substitute for merging and qualifying all newer149 work.

## Sources and behavior

- Main remained `c00bcb71084e609853132f874939711e6b8fca15`; no new main qualification.
- PR149 source `1967f180a09f095bcc3ddbaecfcb0d4a18ab0508`, canonical tree `f7b18076622176cd3231de3097cf6093ecae4843`.
- PR151 source `51a6a55a43b4dddfe313c20f8dbf441b59845d41`, canonical tree `669b8d62691c9fec25040699644bcdd3cc241812`, draft, base mainc00.
- Shared source base `9f4062b32abe9431a7361a67b468bd556f1e58bd`. PR151 remains71 ahead/10 behind current149; it does not contain the ten newer149 commits. The last extra151 commit since the previous receipt changes Argon calibration tooling/docs, not these four files.

The existing CSP uses `default-src 'none'` without `connect-src`; source-level policy analysis therefore predicts refusal of the page script's same-origin `fetch('/session/extend')`. PR149 already fixes this with `connect-src 'self'`. This proposal carries that exact header change and comment onto151 while preserving151's G120 bounded-form annotation. All middleware bytes from `const maxFormBodyBytes` onward remain exactly151; no handler, CSRF, auth, privacy, service/domain, recovery policy or external-origin permission change is introduced.

The initial three copied regression files were byte-identical to149. The final Go test remains exact149; the two browser files retain all original assertions and add response checks:

- `internal/web/csp_script_requests_test.go`: policy-helper controls and the embedded-script request-policy assertion.
- `e2e/tests/session-extend-csp.spec.js`: real-CSP context, forbidden-inline-script sensitivity control, warning/extension result and violation assertions.
- `e2e/tests/csp-sweep.spec.js`: real-CSP page sweep, foreign-resource/failed-local-load checks and required local footer-mark load.

The browser tests explicitly set `bypassCSP:false`. Their assertions are preserved rather than replaced by the wider suite's bypass. The shared `e2e/fixtures.js`, `e2e/pages.js`, `e2e/playwright.config.js` and shipped `internal/web/static/app.js` blobs are identical between the two pinned sources. This is a compatibility check, not evidence that the tests ran.

## Actual preparation and verification

Native `git merge-file -p PR151 BASE PR149` cleanly merged the middleware. The other three paths are absent on base/151 and were copied exactly from149. Source bytes were checked against advertised Git blob identities. A disposable Git index reconstructed the complete151 tree exactly, then changed only those four paths; all other151 path/mode/blob identities remain intact.

Final prepared content tree: `71eb0ab56f786921a1cf15f2f95e0f7069421716`. Patch:11610bytes, SHA256 `6425b1d12c84281be8d79072424f9febada52c46340a2f7825919b80a861dab4`. `git diff-tree --check` passed. Strict native patch forward checking/application reproduced all four prepared blobs; reverse checking/application restored the exact151 middleware and removed the three new files in the disposable repository. Both final browser files passed `node --check` under Node24.22.3. No assertions were weakened and no source commit/ref was created in the disposable repository. Initial composition treea65d/11116byte patch is retained as historical preparation, not the final candidate.

Independent review identified two coverage gaps: the original sweep's requestfailed listener misses ordinary HTTP404/500 asset responses, and the session test lacked an explicit successful extension POST response. The final sweep additionally records same-origin non-document responses with status>=400. The session test registers its exact same-origin `/session/extend` POST response wait before clicking, awaits both together and requires status200 before retaining all prior warning/violation assertions. `response-guards.patch` makes these two additions reproducible without changing production behavior.

An actual Node sensitivity test executes the registered E2E callbacks using synthetic browser interfaces. With the original149 callbacks, both200 controls passed but both500 scenarios wrongly passed their callbacks, giving two missing-expected-rejection assertion failures (exit1). The strengthened callbacks passed all four sensitivity scenarios (exit0). This is callback/assertion-boundary red/green, not Playwright, real HTTP, a rendered browser or application acceptance. An earlier harness attempt had a cross-VM array-equality error; it was corrected before the meaningful red, and its separate log is retained rather than counted as product evidence.

An initial preparation guard stopped before composition because the Git tree endpoint response echoed the requested commit SHA instead of the canonical tree SHA. Separate Git commit-object reads supplied the canonical trees above; the corrected index reconstruction matched exactly. The subsequent syntax commands in that initial shell found no not-yet-created files. These were preparation failures, not functional regression reds; the corrected syntax commands each exited0. The failed `/usr/bin/chromium --version` check confirmed its wrapper has no `/usr/lib/chromium/chromium`; no browser launched or download retried. The preparation-history note remains in the archive.

No application Go compilation, HTTP test, browser runtime, application functional red/green, full repository merge or CI qualification was executed in this lane. `/usr/bin/go` is not the supported SDK (`go version` reports an unknown option); the prior official SDK/private worktrees are absent. The full source digest was not recomputed. This composition does not qualify the prepared tree, merge current149 or satisfy all acceptance gates.

## Ownership and next action

Only `CORE-isolated-csp-composition-20261203` was claimed. The global integration owner remains recorded active/workers_finished=false; its Windows-local L9 source remains unreconciled. Other foreground workers own/move149/151. No takeover, product ref/PR update, merge, held policy/future source inspection or activation occurred. The original dirty checkout's seven paths remain untouched.

The recorded coordinator should reconcile foreground/global/L9 ownership and refresh both heads before publication. Prefer the complete ordinary149→151 history-preserving integration, resolving the already recorded ten overlaps, rather than publishing this partial patch immediately before a known complete composition. Use this patch as a verified middleware/test resolution aid only after fresh old-blob/absence guards; do not double-apply it after merging149. If the source has moved, reconstruct and qualify the actual combination. Reconcile the separate confirmation-label/five-regression follow-up and regenerate docs/traceability against the real final candidate.

Run actual web/HTTP and both new real-CSP browser regressions, required full exact-head CI/reviews/protections/platform gates, then ordinary serialized merge and separate actual-main qualification. Applicable substantive policy decisions require their own evidence; this lane supplies none. Existing [divergence findings](https://github.com/djshellshoxxx/circula/blob/a7508a59575a3bb4e21914c7a010d3d7345158e7/reconciliation/2026-12-03-divergent-forms/README.md) and [older provider evidence](https://github.com/djshellshoxxx/circula/blob/d854e8c1bd0f6258fb40b590bcfc1a15695d1fe0/reconciliation/2026-12-03-provider-preservation/README.md) retain their pinned scopes; do not rerun or transfer older successes to new heads.

Final source refresh observed PR151 advance again to `002046205283e205feb10cfd537c795d13d5e780`, still draft/base mainc00. The prepared tree remains pinned to51a6, not this newer source. Refresh/recompose through the foreground owner before use; no earlier results qualify the newer head. PR149 Core47067666346 still had all nine jobs queued; frozen151 Core47076728072 finished with seven applicable jobs cancelled and the native placeholder skipped. These are transient, unqualified states. Metadata refresh covers182 heads in pages100+82; exact delta/census accompanies this record. Eight open PRs remain, including held83/85/86/94/107. Zero own new product branches/PRs/merges. Historical29 semantic dispositions and unavailable old-anchor uncertainty remain reused, not re-proven. UX047/L9, six skips, manual/device/external/locale and bounded fuzz/load/repro limits remain partial; no whole-Core completion is claimed.
