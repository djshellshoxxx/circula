# Bounded UX-026 native-browser acceptance design

Prepared QA only. Root owns task claim, composition, native execution and
publication. No runtime pass is claimed by preparing or syntax-checking files.

## Frozen source

Immutable main HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`, main tree
`b0ab3d2a7c74dd771083ae2f57dffbf47e959028`; composed fourteen-path tree
`ebb6efd520d43aa0224870eb000a921f0b7c6974`. Candidate app.js SHA-256:
`8b3b297e4977067ed6bfcf5c37cf6884f84274e3e7747ef1f67976027ce56da3`.
Historical original app.js SHA-256:
`82020b74ba76e657af6a7c65616eb09e912fe52e167fb599874e7cdfa275be4d`.

No product files are added or changed. run-focus.cjs and focus-case.cjs live
outside source. Driver binds exact whole composed tree through private Git
index/object directory and unchanged real index, fourteen-path status/bytes/modes,
HEAD, dependency/helper stamps and absent shared .state, before and after.
Root controller additionally binds all source files and source config.

Root builds real Go HTTP binary and records Go/build/binary metadata; driver
does not build/install/download or prove binary provenance beyond its SHA.

## Native execution and route boundary

Direct Playwright1.63.0 Chromium API, no Playwright test runner/config, shared
fixtures or default globalSetup. Absolute source import of global-setup.js only
uses unchanged safe startInstance and helpers exports. Exact helper/lockfile
hashes checked. Explicit supplied Chrome153 executable, --version and native
browser.version agreement, headless native launch. Every context explicitly
creates bypassCSP:false, blocks service workers and accepts no downloads.

Three serial callbacks, fresh real instance/database/context each. Each creates
one synthetic founder and one zero-grant open network through actual account,
login and setup forms. No shared seed/state. Browser dispatcher checks same
loopback origin, pathname, method and resource type before any route.fetch or
native continue. Outside requests abort and reject acceptance. Only GET assets,
root/login/register/setup/exact network home and exact
`/n/ux026-focus/listings/new`; POST only register/login/setup. No listing publish,
membership departure, extension POST, policy, recovery, SEC026, held/future paths.
Helper's native /healthz readiness fetch is separate from browser traffic.

Real listing description textarea #f-description is the draft; never manufactured
or submitted. Founder leave form was unsuitable because the final administrator
is blocked from departure. No pre-app focus scaffolding: actual template loads
app.js deferred before DOMContentLoaded.

| Case | Native journey and overlay | Required outcome |
| --- | --- | --- |
| Original delayed control | Same callback as delayed positive, single original app.js substitution over hash-verified candidate HTTP200 response; client expiry +180s, extendable=true | Fixture ready, warning initially hidden, actual textarea focused/draft retained; +60s warning visible and activeElement=session-warning. Exact UX026_WARNING_MUST_KEEP_EDITABLE_FOCUS strict AssertionError actual=false/expected=true. Arbitrary fixture/browser/timeout failure cannot count as RED. |
| Candidate delayed | Candidate app.js exact built HTTP200 bytes; same client expiry overlay | +60s warning retains textarea focus/draft/selection/URL. Real keyboard ! lands in textarea. +120s expiry retains focus/draft/URL, ended message, alert role and login return path; extension hidden. |
| Candidate immediate fixed | Client expiry +30s, extendable=false; candidate app.js unchanged | Immediate warning visible while activeElement remains BODY/default, extension hidden. Then focus/fill textarea and type !; +30s expiry retains editable focus/draft/URL, ended message/alert/login path. This checks default focus at initial load, not preexisting editable focus before deferred app.js. |

Install Playwright browser clock, pause it, then runFor bounded intervals; server
time/authentication expiry stays unchanged. Exact listing GET response fetched
from real HTTP, HTTP200/CSP verified, then exactly one data-expires and one
data-extendable attribute replaced. Exactly one overlay per case. Preserve other
HTML/headers/status, server messages/expiry presentation literally; synthetic
expiry does not qualify time formatting. No app instrumentation or pre-app focus
patch. Candidate app response is unchanged. Original hash is derived by inserting
only known deleted box.focus() line and checked against historical SHA. Every case
requires actual app.js/CSS/footer SVG HTTP200, no unexpected HTTP or page error.
No inline CSP probe, axe scan or screen-reader assertion.

## Driver and controller contract

`CIRCULA_BIN=ABS node run-focus.cjs --source ABS --chromium ABS --out NEW_JSON_ABS`

Optional explicit --binary overrides CIRCULA_BIN. Root controller supplies native
binary and captures JSON. Driver creates short /tmp/uf- root mode0700, private
TMP/TMPDIR/TEMP and XDG dirs; inherited HOME preserved. Chromium SingletonSocket
shape bounded to80bytes. Synchronous failures after root acquisition remove it;
asynchronous work has finally cleanup. Known detached child PGID only:240s
deadline, TERM/10s grace/KILL,5s bounded absence check. Callback finally closes
context/stops instance; child finally closes browser. Root controller owns its
separate enclosing session/deadline. No foreign scanning/shared-state removal.
Known group absence does not independently prove all detached browsers absent;
Playwright teardown/host cleanup remains orphan boundary.

## Safe receipts and acceptance

Exact raw-safe structured JSONL contains scoped path/method/status/resource/CSP,
synthetic case IDs, module/app hashes, PIDs, native browser version and whitelisted
scalar milestones/focus IDs. No bodies, cookies, credentials, storage, URL queries,
full DOM or arbitrary error stacks. Result embeds exact JSONL UTF-8 bytes/hash so
outer controller retains raw identity after private cleanup. Separate driver,
callback/source/runtime/binary/browser hashes. Native raw stdout/stderr stays
private/deleted; no raw report/DB/profile/screenshot/trace/video published. Failure
records safe code/type, known stage and only callback source line/column extracted
from stack. Driver first assertion line excludes helper messages/stacks/logs.

Acceptance requires qualified original-script RED, both candidate cases passing
once, browser/version/context/script bindings, exact overlay counts, unchanged
source/runtime/QA/binary, known process group absent and private root removed.
Root controller source/cleanup checks must pass. Published summary/derived
controller diagnostics have their own hashes/labels.

Supports these Chromium focus/draft/expiry journeys only; does not complete all
UX026, manual/screen-reader checks, broad browser/native/formal/main qualification
or integration authority.
