# Frozen confirmation candidate: bounded browser QA adapters

These are QA-only adapters for immutable main HEAD
`15733e653554c9d189a1055d4699c44a05ab1b01`. They do not modify product
callbacks, templates, helpers, the real Git index, HEAD, dependencies, or remote state.
Composition intentionally materializes the reviewed ten-path candidate in a fresh
QA checkout. The scripts are not a deployment or integration action.

## Composition

Put these adapters, the frozen `implementation.json`, and the three canonical
patches in one QA directory. Patch filenames are exact:

| Patch | Bytes | SHA-256 |
| --- | ---: | --- |
| windows-repair.patch | 1493 | 04d227e90ca224047e80465fa55544ff15eacb061f0785c57e998c7c879915f5 |
| csp-response-guards.patch | 1657 | 90b4ed1e9861b3c4f83a4f093a8747de79b90e01da1d40d1bb4132ea415f3377 |
| confirmation-only.patch | 28222 | 5cbf5267aa756917d10cc2abcbfc586e9e2f07c9653359ffa0ff9ed8d30cdf08 |

Frozen final prepared tree: `ea9e4140380d13ebc1757984b7476627cd5a6990`.
Frozen `implementation.json` SHA-256:
`6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79`.
This freeze includes the approved two-callsite Go catalogue fixture mask repair;
both browser callback files and both templates retain their original frozen hashes.

Use an entirely clean exact-main checkout; output proof must be new and outside
that checkout. This example assumes existing absolute paths:

```sh
python3 "$QA/compose-confirmation.py" \
  --source "$CANDIDATE" \
  --patch-dir "$QA" \
  --out-proof "$EVIDENCE/compose-proof.json"
```

The helper verifies canonical patch byte counts and hashes and the frozen
implementation manifest hash. A disposable index and object directory apply the
two old patches once, verify baseline tree
`0377c533f1db4accae936554ff439d76a0f77edb`, verify every seven-path preimage or
absence and preserved three-path postimage, and apply the new patch. It verifies
the exact ten-path tree, modes, Git blobs, SHA-256 hashes and lengths. Strict cached
reverse applies restore baseline, then immutable main tree
`b0ab3d2a7c74dd771083ae2f57dffbf47e959028`.

Only after those checks does composition write the ten canonical files. It proves
that materialized source reproduces the final tree and that HEAD and the real
index bytes remain unchanged. Three files are new and remain untracked in the
real index: the two browser specs and `internal/web/leave_confirmation_test.go`.
The exact changed-path proof therefore combines status including untracked paths,
whole-tree reconstruction, and disk mode/blob/hash checks; `git diff` alone is
insufficient. Source status checks suppress optional Git index locking/refreshes.

## Authorized native execution

The controlling workflow must independently check out exact main, compose the
candidate, use Go `1.26.11`, build the real application from that candidate, record
the Go version/build metadata and binary SHA, run `npm ci` against the unchanged
`e2e/package-lock.json`, and provide the pinned Playwright `1.63.0` Chromium
executable explicitly. The driver does not install dependencies, download browsers,
build binaries, select a system browser, or prove how a supplied binary was built.
Those bindings belong to the controlling workflow evidence.

With a new public output directory and all paths absolute:

```sh
node "$QA/run-confirmation-qa.cjs" \
  --source "$CANDIDATE" \
  --binary "$APP_BINARY" \
  --out "$EVIDENCE/browser" \
  --chromium "$PINNED_CHROME"
```

The driver refuses existing `e2e/.state`, existing output, changed real index,
incorrect source tree, unexpected changed/untracked files, altered source
dependency/Go stamps, wrong Playwright version, and inherited `NODE_OPTIONS`.
Its preflight and final fingerprint verify the complete prepared tree plus every
ten-path mode/blob/bytes/hash entry, runtime/dependency stamps, HEAD, index bytes,
exact changed/untracked union, and absent shared state. Source or cleanup failures
keep acceptance false even when callbacks passed.

Only these exact source files and test names are accepted:

| Source file | SHA-256 | Test name |
| --- | --- | --- |
| e2e/tests/leave-confirm-correction.spec.js | a516aa0160001ff77f18f6a46d7019ad3470a57718f0c563f41dc0e5b3646750 | departure confirmation error supports keyboard correction and preserves export access |
| e2e/tests/terms-confirm-correction.spec.js | 09ca0c4604542d6b8bf49a623219a47734c6355a7f8b3eda7ee73972ac22febb | terms acceptance error supports keyboard correction and retains its safe destination |

The config selects only those two tests, one worker, no retries, one repetition,
90 seconds per test and a 240 second global timeout. The external driver sends
TERM at 270 seconds and KILL after ten seconds if necessary. No default/shared
`globalSetup` is configured or invoked. Importing `global-setup.js` solely supplies
its unchanged `startInstance` and helper exports; neither the broad default
function nor shared seed is called. Each original callback creates its own fresh
native instance, administrator/member pair, open membership and zero sign-up
grant. Terms are published only after the member joins.

`confirmation-preload.cjs` observes each selected module's actual SHA before its
native module load and restricts fixture decoration to `@playwright/test` imports
whose parent filename equals either exact spec. CLI, configuration and helper
imports receive unchanged Playwright exports. A worker-scoped browser proxy calls
native `browser.newContext({...options, bypassCSP:false})`, logs the actual flag
after native context creation, and records native `browser.version()`.
All original source callbacks and assertions execute unchanged. Acceptance binds
both exact-module SHA events to native-browser worker PIDs and requires four
native contexts with explicit `bypassCSP:false`.

Context listeners observe only pathname, method, status, resource type, same-origin
boolean, and CSP/CSP-report-only response header values. They never read request
bodies, cookies, other response headers, query strings, storage state, or DOM.
The explicit request/response allowlist contains global register/login/setup/root,
the actual three static assets and favicon, and only the two exact slugs with
join, home, leave, export, history, admin/terms, terms and directory suffixes.
Requests outside the allowlist reject the run. There is no navigation, routing,
injection, fetch, inline-script probe, extra HTTP request or source assertion
relaxation added by the adapters. The unchanged `startInstance` readiness helper
still performs its own native `/healthz` readiness requests; those are not browser
context events. No policy, recovery or signal route is activated by this setup.

Acceptance requires exactly the two named/file-bound callbacks passing once,
without skip, retry, flaky result or runner error; native POST response sequences
`422,303` on each actual confirmation route; CSP headers on those responses; real
app JS/CSS/footer SVG HTTP 200 responses; and no other observed HTTP error.
These observations supplement, and never substitute for, the original assertions.

## Cleanup and evidence boundaries

The runner starts in its own process group. It and its workers receive a short,
owned `/tmp/cf-` temporary root created with `mkdtemp`, mode 0700, with private
TMPDIR and XDG directories; inherited HOME is preserved. A preflight bounds the
observed Chromium `tmp/org.chromium.Chromium.XXXXXX/SingletonSocket` path shape
to a conservative 80-byte QA budget. This prevents the overlong singleton socket
path seen when the private root was nested under the hosted checkout evidence
directory. Public outputs retain their explicit `--out` location. Fresh-instance
databases, browser profiles, test output and raw logs/reports stay inside that
root. Original callback `finally` blocks close contexts and stop instances. The
driver sends TERM/KILL only to its known runner process group on success, failure,
timeout or handled SIGINT/SIGTERM. After at most ten seconds of TERM grace, it
sends KILL and polls only that known negative process group ID for at most five
seconds. The known runner group must be absent before source/cleanup verification
or acceptance can succeed. It then removes its owned private root. It does
not scan `/proc`, read process environments/command lines, touch another worker,
or remove any source `.state` directory. Unexpected `.state` causes rejection.

Playwright may own a detached Chromium group. Independent absence of every native
browser process is not proved by this driver; Playwright teardown and the hosted
runner's post-job cleanup provide that final orphan boundary. The summary states
that limit explicitly and records whether the known runner group still exists.

Public files are `browser-qa-summary.json`, `browser-events.jsonl`, a derived
`browser-report.json`, and a derived `browser-process.log`. Errors retain assertion
messages, type, source file/line, stack and snippets to diagnose a rejected run.
Report attachments are removed recursively. Diagnostics redact known synthetic
password/setup-secret values, cookie/authorization header lines, URL queries,
private execution paths, token-keyed values and long opaque values. A malformed
or truncated report gets a redacted `browser-report-truncated.log` fallback.
These diagnostics are derived and redacted, never claimed as raw byte identities.
Exact source/callback/module hashes are preserved in separate summary/events.
No database, cookie file, profile, screenshot, video, trace or error attachment is
published. Owned private output is deleted on success and failure.

These two tests invoke no axe scans. A successful run supports only the actual
two unchanged native UI/keyboard confirmation journeys under explicit
`bypassCSP:false`. It is not a full CSP audit, inline-probe run, manual review,
whole-product accessibility certification, or execution of held/future code.

## Adapter preparation checks

Preparation is limited to source inspection and Python/Node syntax checks.
Completed checks: Python `ast.parse` for `compose-confirmation.py` (without writing
bytecode), and `node --check` for the preloader, config, and browser driver; all
four passed. No composition or native driver invocation was performed here.
No build, test, browser run, browser download, shared setup, native commit or
remote mutation is performed while preparing these adapters. The final
`browser-adapter-sha256.txt` freezes the five implementation/document files.
Execution results, if later authorized, must be reported from the separate native
workflow evidence and cannot be inferred from syntax checks.
