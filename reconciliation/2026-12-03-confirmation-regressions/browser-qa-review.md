# Independent browser QA and workflow source review

Outcome: approved for publication of these exact QA-only artifacts and execution of the bounded isolated confirmation workflow. No remaining source-review findings. This approval grants no product integration, product-reference update, held/future-feature execution or browser-runtime acceptance. Reviewer performed source inspection and hash/receipt comparisons only; no build, composition, test, browser, axe, dependency installation, native commit or remote mutation was executed by the reviewer. Only this report was written.

## Findings resolved before final freeze

The first driver revision could record `runnerGroupStillExists: true` after KILL without preventing acceptance. The final driver polls only its known owned negative process-group ID for up to five seconds after KILL, records that result, then asserts absence before source/cleanup verification can succeed. Failure sets the process failure code and keeps acceptance false. It performs no process discovery, `/proc` reads, environment/command-line inspection or foreign-process signals. Its receipt now uses `!!active` for whether a known group was signalled, so preflight failures without a started runner do not claim a group was addressed. The one-line receipt correction was independently verified as the only delta from reviewed driver SHA `2b01763e8751e5e9a597a5dc547e1c916ec67ee0ccc8a6120b76074951716a27`.

The documented boundary remains correct: Playwright can own detached Chromium processes, and independent absence of all such processes is not established by this driver. Playwright teardown and hosted-runner post-job cleanup provide the final orphan boundary. No broader cleanup claim is approved.

## Reviewed execution and evidence contracts

The workflow has one exact push branch and trigger path, no schedule/manual/PR trigger, read-only contents permissions, immutable SHA-pinned actions, QA checkout at the triggering github.sha, source checkout at immutable main `15733e653554c9d189a1055d4699c44a05ab1b01`, disabled persisted checkout credentials and no secret references or product-write commands. The job deadline is 60 minutes. Native build is bounded to 900 seconds, npm installation to 300, browser installation to 600, the external driver to 330, individual callbacks to 90, Playwright global execution to 240 and the driver's runner deadline to 270 plus bounded cleanup. Go comes from the unchanged exact go.mod version. Chromium is explicitly selected through pinned Playwright 1.63.0, with executable version and SHA receipts; the source system-browser helper is not used by the custom config.

Composition requires a clean exact-main checkout, exact frozen manifest and canonical patch hashes. A disposable object store/index validates preimages/absence, the preserved three-path baseline, exact seven/ten-path trees and strict reversals before writing the ten canonical source files in the separate fresh QA checkout. It verifies real index/HEAD unchanged and handles all three new untracked files through exact status union and private-tree reconstruction. The coordinator supplied actual compose-native-probe.json; its entries, prepared tree and frozen manifest SHA independently match the reviewed source manifest. This is inspection of the coordinator's execution receipt, not a reviewer-run composition or independent runtime reenactment.

The custom config selects only the two actual unchanged self-seeding confirmation source callbacks, one worker, no retries, one repetition and no global setup. The preloader verifies callback module bytes before native loading and decorates Playwright imports only from those exact two spec parents. Native newContext receives actual `{...options, bypassCSP:false}`. It records native browser version, module SHA/worker PID, native context creation, and limited pathname/method/status/resource-type/same-origin/CSP-header observations. It reads no request bodies, cookies, storage state, query strings or DOM. No callback code or assertion is changed; the only runtime tightening is explicit CSP enforcement.

Acceptance requires exactly the two expected file/title callbacks passing once with no skip, retry, flaky result, callback errors or runner/global errors. Exact callback module hashes and fixture decoration must bind to native-browser worker PIDs; all four admin/member contexts must be native with bypassCSP false. Both real confirmation routes must produce POST response sequence 422 then 303 with CSP headers. Actual app JS, CSS and footer SVG responses must be 200. Browser request/response paths must remain inside the explicit fresh-network/global-auth/static allowlist and have the expected origin; unexpected HTTP errors reject acceptance. A zero exit code alone cannot pass. Whole-source prepared tree, all ten entries, dependency/runtime stamps, exact modified/untracked union, real index bytes, HEAD and absent shared state are checked before and after execution. Any source, cleanup, diagnostic or private-removal failure keeps acceptance false.

Diagnostics preserve assertion errors, stacks and source locations while redacting known synthetic password/setup-secret values, authorization/cookie header lines, query strings, private execution paths, token-keyed values and long opaque values. Report attachments are removed recursively; truncated reports retain a redacted fallback. Only derived JSON/JSONL/log/text receipts are uploaded. Private databases, browser profiles, shared state, screenshots, traces, videos and error attachments are excluded. Private TMP/XDG paths are owned and removed; inherited HOME is preserved. The summary/evidence clearly discloses that diagnostics are derived rather than raw byte identities.

The two callbacks contain no axe invocation. Approved future runtime claims are limited to those exact native UI/keyboard correction journeys under bypassCSP false and the recorded response-header/asset observations. No full CSP audit, inline-probe result, axe result, broad accessibility certification, manual-review result or held/future code execution may be inferred.

## Exact final approval identity

| Reviewed file | Bytes | SHA-256 |
| --- | ---: | --- |
| `compose-confirmation.py` | 8611 | `99a406324738418696bd2bd1bb090caf7e6f9edc31f4517ea2a0a5a7ce16ee79` |
| `confirmation-preload.cjs` | 3888 | `82490f01adc052b9f81b6c923584d667cca5205a3d1e80e7cd925f5193d5752b` |
| `confirmation.playwright.config.cjs` | 1137 | `8bcefb8df4703b4cc7f3966628cd1a4da00c6d334de29a1926c5909f79b4f1a1` |
| `run-confirmation-qa.cjs` | 21971 | `fdb9192751c8e541d17d1c316dcd98af60ae7d978aebf7f8bd85fc1c0714086a` |
| `README-browser-qa.md` | 10263 | `4526d06ab696a9b95ec542bb1350c1c9c2ac07ef23af7f0ded2c00f542ef8ddb` |
| `browser-adapter-sha256.txt` | 459 | `991629edadc022f6e7e9e06602ae3326de58f37b3e53831274efb2538cf6e1a0` |
| `circula-isolated-confirmation-qa.yml` | 3694 | `83342e8d497143a1a0d8111d6a41d95a12d30c080bf8dc259e709a3187b4687a` |
| `implementation.json` | 14219 | `6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79` |
| `confirmation-only.patch` | 28222 | `5cbf5267aa756917d10cc2abcbfc586e9e2f07c9653359ffa0ff9ed8d30cdf08` |
| `windows-repair.patch` | 1493 | `04d227e90ca224047e80465fa55544ff15eacb061f0785c57e998c7c879915f5` |
| `csp-response-guards.patch` | 1657 | `90b4ed1e9861b3c4f83a4f093a8747de79b90e01da1d40d1bb4132ea415f3377` |
| `compose-native-probe.json` | 4228 | `422398fac52519540c2b3f20616b1b0e4c761d0e9f4ed5cbc0319a7084c62c9c` |

Source prepared tree: `ea9e4140380d13ebc1757984b7476627cd5a6990`. Source seven-path patch SHA: `5cbf5267aa756917d10cc2abcbfc586e9e2f07c9653359ffa0ff9ed8d30cdf08`. Frozen implementation SHA: `6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79`. All five adapter-file hashes independently match browser-adapter-sha256.txt. Workflow and canonical patches/receipt were separately hashed as shown. Source-review.md and implementation.json were not changed by this QA review.


## Attempt 1 launch failure and changed-path next-attempt approval

Current static approval is renewed for the final short-private-root driver and probe-gated workflow listed below. The earlier driver/workflow identities above are historical. Approval covers one bounded changed-environment native attempt after the hosted pathname probe passes. It does not establish probe success, browser acceptance, product/test assertion RED, or permission for unchanged repeated retries.

The separate independent runtime report browser-review.md classifies actual attempt 1 as infrastructure browser launch failure. It reviewed original ZIP 13822 bytes, SHA-256 `fb165b849a57294d735c5c3d4f025e7f5f92269df3789bc668ae9e1a2bce093c`, all ten members and original job log. Both selected results failed in browser fixture launch with explicit Chromium `Socket path too long` and SIGABRT, before callback UI assertions. Its event review found eight module/export events and zero native contexts or page requests/responses. This QA source reviewer read that independent report; it did not independently reenact the run or re-review the raw ZIP. Attempt 1 remains rejected infrastructure evidence, with no native keyboard/UI journey or CSP execution acceptance inferred.

Independent exact-delta comparison of final driver `7872407d0ed7a9466a71c5c26d6934d025e1ed92b55eaf0cca994a7dc2161cc7` against previously approved `fdb9192751c8e541d17d1c316dcd98af60ae7d978aebf7f8bd85fc1c0714086a` proves that the entire change is replacement of the output-directory-derived private root with `fs.mkdtempSync('/tmp/cf-')`, plus a conservative <=80-byte preflight on the observed Chromium singleton socket path shape. Mode 0700, private TMP/XDG subdirectories, inherited HOME, public redaction/deletion, frozen source/callback hashes, assertions, deadlines, native bypassCSP false and known-group cleanup are unchanged. The other three executable adapters are unchanged; all five adapter manifest hashes match current file bytes. Source prepared tree EA9, implementation manifest, patches and Go evidence remain unchanged.

The root's local AF_UNIX experiment was unavailable: socket construction itself raised EPERM before either bind. Its retained receipt correctly sets accepted false and records no old- or new-path bind. It establishes neither old-path semantic failure nor short-path success. No unchanged local retry or approval escalation is included.

The added pure-stdlib hosted probe creates only its owned mode-0700 `/tmp/cf-` tree, constructs one long owned socket pathname with the old observed shape's byte count and one short owned pathname <=80 bytes, attempts the two AF_UNIX binds, closes handles, and removes the owned tree. Acceptance requires the long case specifically to fail with a path-too-long error, the short case to bind successfully, and owned cleanup to complete. Any socket-creation permission error, wrong failure, positive bind failure or cleanup error produces accepted false/nonzero. No browser/app request, token/cookie/environment read, `/proc` access or foreign-path operation is added. The probe tests this pathname/environment property only and cannot substitute for native browser assertions.

The workflow's sole change from prior approved SHA `83342e8d497143a1a0d8111d6a41d95a12d30c080bf8dc259e709a3187b4687a` is the exact probe invocation first in the actual browser step. Existing `set -euo pipefail` makes a probe nonzero exit stop that step before Chrome launch. All branch/path triggers, action/source pins, permissions, budgets and upload scope remain unchanged. A hosted probe receipt and subsequent native result remain pending and require independent runtime review before acceptance.

| Current file or reviewed receipt | Bytes | SHA-256 |
| --- | ---: | --- |
| `run-confirmation-qa.cjs` | 22124 | `7872407d0ed7a9466a71c5c26d6934d025e1ed92b55eaf0cca994a7dc2161cc7` |
| `README-browser-qa.md` | 10637 | `70e629b3174b4e7067330adc9f412e52b054b0cabd04c93429e2200c7216e6d4` |
| `browser-adapter-sha256.txt` | 459 | `a2465205103d59d5aee0ff726c22e2dfbe70f272cb91304ed7cf4160eb913b4e` |
| `unix-socket-path-probe.py` | 2370 | `238db342d2478fc3a41ce91940caea1a7827e1526bdfa700b3f4f7f1c6d6538c` |
| `unix-socket-path-probe-local-unavailable.json` | 451 | `7c617369c85a84672a352b57e5be79fd555548b7847c54fa6203d6aa1bc536b6` |
| `circula-isolated-confirmation-qa.yml` | 3835 | `e70971e3387d04a6b507d4b1f754edca5b7b2770217b94699ab9f9486414f726` |
| `browser-review.md` | 7629 | `7e304b296ba518db0b3f9c56e2d8df8e2d82e1fc2cbd60f9467942045a56fa56` |

Reviewer work for this continuation was limited to reading source and existing review/receipt files, exact in-memory delta comparisons and hash verification, and appending this report. No AF_UNIX/socket operation, Python probe execution, syntax/test/build/browser run or remote mutation was performed by this reviewer. source-review.md and implementation.json remain untouched.
