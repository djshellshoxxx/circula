This prepared profile requires independent source review before its request may become OPEN. It has not been launched locally or published. No dependencies or browsers were installed for this preparation.

The baseline is the exact released timer2 `app.js` supplied in the old-final snapshot. The candidate is the adjacent `app.js`. `browser-request.json` pins both by SHA-256 and pins current-main's `e2e/package.json` and `e2e/package-lock.json`. Only the project's locked Playwright 1.63.0 driver is used; its configuration, global setup and test runner are never invoked.

The browser driver uses a stdlib loopback HTTP server and real A-to-B-to-history-back navigation. A's expiry is serialized as Unix seconds at controller start plus 180 seconds. Only `Date.now()` is replaced, reading a per-context localStorage clock. Real browser timers, native navigation, native pageshow/pagehide events and layout visibility remain in use. B moves the clock forward by 240 seconds, forward by 90 seconds, or backward from a visible warning at plus 90 seconds to the original clock. Each baseline/candidate/case has its own fresh browser context.

Qualification requires trusted native `pageshow.persisted === true`, a trusted persisted pagehide, the identical A document marker, retained unsent draft and focus, exact visible messages and controls, and only expected GET navigation/static requests. A reload, unsupported BFCache, admission error, deadline/resource abort, mismatch or incomplete evidence is NOTPASS. There is no synthetic pageshow dispatch, route/interception, Playwright fake clock, cache disabling, authentication request or application server.

Chromium's sandbox remains enabled. The only omitted default argument is Playwright's explicit `--disable-back-forward-cache`. Synthetic inline scripts use a fresh response nonce under CSP. The controller accepts an actual installed Chromium/Chrome ELF at known paths, checks its version, and never downloads a browser, retries a wrapper, changes sandbox configuration or falls back to another provider. It requires installed Node 22 or newer and records the actual version. Browser admission can therefore remain blocked on an ordinary host; that is not a passing result.

The stdlib Python controller captures complete stdout/stderr, driver results, per-case native events/DOM/request records, HTTP server requests, resource samples, hashes and a ZIP. It imposes a 180-second driver/210-second outer deadline and cleans the process group. Admission requires 1 GiB output-disk free space, 3.5 GiB host memory available and 1 GiB bounded-cgroup headroom; runtime aborts below 512 MiB output-disk free space, 2 GiB host memory or 1 GiB bounded-cgroup headroom. The process environment is limited to PATH, HOME, LANG and explicit browser settings; artifacts use umask 077. Evidence above 16 MiB is explicitly incomplete and NOTPASS.

Prepared hosted invocation, after review and opening the request:

```sh
PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix SOURCE/e2e ci --ignore-scripts --no-audit --no-fund
python3 -I browser-controller.py --source SOURCE --output NEW_EMPTY_EVIDENCE_DIRECTORY
```

These bounds prove only synthetic native browser restoration behavior for these exact JavaScript bytes and the recorded installed browser/version. They do not establish server expiry, authentication, Go behavior, device/platform coverage, full E2E or full UX-030 acceptance. The workflow is prepared only; publication and execution require the root task's review and authorization.
