# Isolated bounded native Chromium acceptance

This adapter executes the source application's actual CommonJS Playwright callbacks against a real Go HTTP server and real Chromium. It is limited to seven explicit page/role entries in `unheld-pages.cjs`. It does not establish acceptance of the original broad page sweep.

Source main is pinned to `15733e653554c9d189a1055d4699c44a05ab1b01`; the prepared three-test-path candidate tree is `0377c533f1db4accae936554ff439d76a0f77edb`. Root-owned `compose.py` and `source-proof.json` describe composition. The driver independently checks HEAD, changed paths, exact reviewed Windows-test SHA256, exact expected CSP test bytes, and unchanged setup/helpers/lockfile before execution, then repeats the source proof after successful execution.

## Commands

Use a disposable Linux candidate checkout prepared by the root-owned composition script. Install JavaScript dependencies in its `e2e` directory with `npm ci` using the unchanged lockfile (`@playwright/test` 1.63.0; `axe-core` 4.13.0). Install Chromium with that pinned Playwright CLI or supply an existing native executable. Build the exact candidate's Go executable separately; this adapter never builds or installs dependencies.

```bash
node /workspace/scratch/95ea9c3691cf/csp-browser-unheld-20261203/run-browser-qa.cjs \
  --source /home/agent/circula-csp-browser-20261203/checkout \
  --binary /absolute/path/to/circula \
  --out /absolute/path/to/new/browser-results
```

An optional `--chromium /absolute/path/to/chrome` overrides browser discovery. The config is `playwright.qa.config.cjs`. Run from a clean shell with no inherited `NODE_OPTIONS`. Output directory must be new; the driver refuses an existing source `e2e/.state`. It runs all phases itself; do not invoke the standard Playwright config or source global setup.

## What runs

1. `positive`: prepared sweep and prepared session-extension callback, with no extra interception or page wrapper. Both must pass. Instrumentation independently requires an actual `POST /session/extend` HTTP 200.
2. `original-fetch500`: original immutable sweep callback, exact original source bytes loaded in memory. Only same-origin `/static/csp-qa-response-probe` is fulfilled with HTTP 500 and `text/plain`. After each real `page.goto` completes, an adapter wrapper waits for a native browser `fetch` of that probe and consumption of its response body before returning the original navigation response to the unchanged source callback. The expected original-callback pass tests a completed fetch HTTP 500 that produces a response without a transport failure.
3. `patched-fetch500`: prepared sweep callback with exactly the same native fetch control. It must fail its final `problems` equality assertion identifying `/static/csp-qa-response-probe HTTP 500`. A timeout, browser crash, unrelated assertion, setup failure, arbitrary exit, missing JSON report, CSP violation, foreign-origin request, or transport error is rejected.

All three phases are required for acceptance. Each negative phase requires eight HTTP 500 fetch responses, eight `requestfinished` events, eight consumed response bodies, and zero probe `requestfailed` events: one per seven bounded page entries plus the original callback's inline-script probe page. Public events record response status, resource type, transport completion, and body-read status. Real `/static/app.js`, `/static/style.css`, and `/static/cdl-mark.svg` responses must remain HTTP 200 in every phase.

The preloader records the exact selected callback file, variant, and SHA256 immediately before compiling the in-memory original sweep or delegating a prepared callback module load. The driver requires matching records for each selected callback in a PID that also records the native browser fixture. This distinguishes executed immutable original bytes from Playwright's diagnostic source snippets, which may display the prepared file currently on disk.

Source callbacks and assertions are unedited by the adapters. Their prepared source delta is exactly the reviewed two-file response guard patch. The session callback's existing near-expiry HTML fixture remains intact and retains the real response policy. Every callback context explicitly sets `bypassCSP: false`, and each callback's original inline-script denial assertion remains in force.

The Node preloader substitutes the explicit page list, a fixture extension observing native browser contexts, and (in the original phase) exact immutable original sweep module bytes. Only negative phases wrap `context.newPage` and `page.goto` to await the native fetch control. Only the single same-origin QA probe path is intercepted; application JavaScript, CSS, and the footer SVG use real HTTP responses. Every phase requires a real footer SVG HTTP 200 with SVG media type. The one additional QA path is explicitly allowed and is fulfilled locally by Playwright rather than a backend route. The source callbacks and their original CSP assertions remain unchanged.

## Minimal seed and boundaries

The pinned source setup module has safe top-level imports and declarations. Only its named `startInstance`, `helpers.register`, and `helpers.login` exports are invoked. Its exported main setup function is never called.

The minimal seed registers admin and Alice through real web forms, creates a network with open membership and a zero sign-up grant, joins Alice, and temporarily writes only the state needed by the actual callbacks under the isolated candidate's `e2e/.state`. It performs no invitations, trades, disputes, policy edits, signal configuration, or broad-page traversal. The seven entries are login, registration, Alice's password page, Alice's sessions page, Alice's time-zone page, and admin/Alice network home. Requests are checked against an explicit path allowlist; an unexpected path rejects the result. Recorded URLs retain pathname only; no query strings, tokens, cookies, browser state, or database contents are included in artifacts.

The seed has a 120-second bound, a 30-second browser-launch timeout, and 15-second browser operation timeouts. Each process phase has a 290-second deadline plus a 10-second termination window. Playwright's own global timeout is 250 seconds. Native child processes share an owned process group which is terminated on completion, failure, interruption, and timeout. The driver deletes only fixture state bearing its unique owner marker and removes its private server/database/report temporary tree. Its final success proof requires source state to match the pre-run proof and `e2e/.state` to be absent.

## Public outputs

`browser-qa-summary.json` contains exact callback hashes, Node/Playwright/Chromium versions, before/after source hashes, expected phase outcomes, actual callback counts, observed response status/methods, and the bounded request path matrix. Each phase retains a public `.json` Playwright report, `.log`, and `.jsonl` observation log, including on failure. Attachments and private artifact trees are excluded. Public diagnostic text replaces private working paths, ephemeral loopback ports, setup secrets, and cookie header lines.

Publish only the output directory's `*.json`, `*.jsonl`, and `*.log` files. Do not publish the source checkout, `e2e/.state`, server directories, databases, screenshots, traces, or Playwright output directories. A browser result is accepted only if `accepted` and `sourceAndCleanupVerified` are both true and all three expected runs are recorded.

At adapter preparation time, only JavaScript syntax checks were executed. No browser, server, build, ordinary test suite, or production operation was run by the adapter author. Independent execution and review are required before reporting acceptance.

Attempt3 stopped before any callback because the unchanged source browser helper selected `/usr/bin/chromium` and native launch exceeded30seconds. The accompanying D-Bus messages do not establish a cause. Installation of Playwright's browser does not prove that binary executed. The next controlled job explicitly resolves the pinned Playwright executable, verifies executable access, records its version/hash, and passes it through the existing `--chromium` argument to both seed and callback contexts. Source, seed, driver, callback assertions and timeouts stay unchanged; this is a changed executable selection, not an unchanged launch retry.

The first hosted attempt (`47155416256`) stopped during the minimal seed before any source callback ran: setup redirected through `/n/demo` (307) to the canonical `/n/demo/` (200), while the adapter expected the slashless pathname. The adapter correction changes only its two post-setup/post-join pathname equality targets to the exact canonical `/n/${slug}/`. Source callbacks, source assertions, the prepared three-path candidate, and the scope are unchanged. Chromium 153.0.8010.12 installed successfully; this was a fixture assertion failure. The corrected adapter has received syntax checks only and requires fresh independent review before another hosted execution.

The second hosted attempt also stopped before any source callback ran: the minimal seed looked for the invitation-flow button text `Join the network` on the open-membership join page. The source open-join template and English message catalogue specify `Join`. This adapter correction changes only that button-name literal to `Join`. The driver, source callbacks and assertions, prepared candidate, and bounded scope remain unchanged. A separate narrow HTTP seed-contract probe is planned before a third hosted attempt; this adapter revision has received syntax checks only.

Attempt4 used pinned native Chromium 153 and ran the actual original sweep callback once. That callback failed because JavaScript HTTP 500 also produced `net::ERR_ABORTED` on all seven bounded pages, which its existing transport-failure guard caught. The hypothesis that this script fixture would demonstrate a semantic miss was false in that browser. The original failed control and its evidence remain retained; neither the patched sensitivity callback nor either positive callback ran in that attempt. The changed hypothesis uses the explicit completed native fetch control described above, runs the positive callbacks first, and keeps the original source assertions intact. A failure of the new original-callback control remains a failure of the overall result. This revision changes only the preload, driver, documentation, and adapter hash manifest; the minimal seed, source candidate, and source test patch are unchanged. Only syntax checks were performed for this revision; independent review precedes any hosted execution.
