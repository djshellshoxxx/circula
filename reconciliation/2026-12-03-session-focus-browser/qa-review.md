# Independent review of bounded native focus QA

Decision: APPROVED FOR THE DESCRIBED BOUNDED EXECUTION ONLY. No blocking issue remains in the frozen preparation reviewed here. This is a static QA/security/correctness review, not a runtime pass, UX026 completion, integration approval, formal gate, or full CORE qualification. Root retains publication and execution ownership.

Reviewed December 3, 2026. Review actions were local, read-only inspection and hashing, plus writing this report. I did not execute the candidate, Go/npm/browser tools, composition, prior proofs, network requests, or product mutations.

## Frozen identity

`qa/manifest.json` SHA-256 is `17ed06987539fea834de78342b7e0f113d943b28a66db297d7cf2caf75d33d0b`. All nine listed file byte counts and SHA-256 values were independently checked against local files:

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| DESIGN.md | 6873 | f9bb5ab5d316a3fa791b7848e90793cb4c339cd4d54985b6d2faf6578db75d31 |
| README.md | 4572 | 652e4ddba76cb9f97eff05ed2e478aa28faa8ebb55ff2f58cf5f17b7dede0f42 |
| complete-main-code.patch | 53206 | f307a42b25b1a8509981cbe5790b7d2cecc84a40665e77e5dda0183332af6f12 |
| compose.py | 2127 | ac4e03c7fa6ea63916cbfada5d8e32b7a514b9a886bf007956b2b32c1a9d295a |
| controller.py | 4743 | 38e5f14e2706e47c520b41d1ddd510718273b1ab8a630a8db2afa9e8118421c7 |
| focus-case.cjs | 14963 | 141ff199674114d14acd2305477fd1f7b06f19fe8ca1bfcbcc5a18acf2bd5ebd |
| original-app.js | 6794 | 82020b74ba76e657af6a7c65616eb09e912fe52e167fb599874e7cdfa275be4d |
| run-focus.cjs | 14215 | d540fd504366cae2ef03eee34d82b5e03d00617e7ca5c217282ae5e043848257 |
| workflow.yml | 4039 | 5abcd107cfe13c1849a83573f7797fa84fbed5ac9f5662375bb4656505579ca9 |

These inputs pin main HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`, main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, prepared fourteen-path tree `ebb6efd520d43aa0224870eb000a921f0b7c6974`, and candidate app.js `8b3b297e4977067ed6bfcf5c37cf6884f84274e3e7747ef1f67976027ce56da3`.

## Review findings

- Composition rejects optimized Python, removes inherited Git overrides, binds Git cwd/source explicitly, requires clean pinned main, verifies complete patch bytes/hash, proves forward/reverse private-index trees and exact composed tree, and preserves real HEAD/index. The root-reported earlier composition failure and corrected probe are separate preparation evidence; this review does not rerun or replace them.
- Controller and native driver bind source before/after, including exact prepared tree, fourteen changed/untracked paths, actual index bytes, dependency/helper stamps, app bytes and absent shared `.state`. Workflow pins Go 1.26.11, disables workspace/toolchain substitution, builds the actual Go HTTP app with VCS metadata, and records OS/Go/build/binary identity. Native driver binds supplied executable SHA, Playwright 1.63.0, Chrome153 executable version and actual browser version agreement. Runtime records must still demonstrate these checks passed.
- The callback imports only unchanged `startInstance` and safe helpers. Local inspection of those exports confirms fresh loopback instance/database and `/healthz` readiness. Importing the module does not call default globalSetup. No shared seed, fixture activation, SEC026, policy/recovery/held/future route, listing publish, membership departure or extension POST is selected.
- Three serial callbacks use fresh instances and explicit `bypassCSP:false` contexts. A single dispatcher checks origin, pathname, method and resource type before continuing or fetching. Exact document/asset overlay fetches forbid redirects. Unexpected response origin/path, HTTP errors, page errors or traffic reject the run.
- Client clock changes are bounded and disclosed. Only the two exact expiry/extendable HTML attributes are overlaid; real document HTTP200/CSP and candidate app HTTP200/hash are required. Server messages, alert role, login return path, draft, selection, keyboard input and expiry behavior are asserted without relaxing the focus regression assertion. Extension testing is intentionally absent.
- Original control restores only the known `box.focus()` line and verifies historical script hash. It must pass fixture, initial hidden warning, real textarea focus/draft and visible warning prerequisites, then fail the exact strict boolean focus assertion with actual active element `session-warning`. Browser/fixture/timeout or arbitrary assertion failures cannot qualify as RED. Both candidate callbacks must pass once; no retries or skips are introduced.
- Immediate fixed case accurately claims default BODY focus at first load, followed by editable textarea focus/draft through expiry. It does not claim preexisting editable focus before deferred app.js. The listing form replaces the unsuitable last-administrator leave form, with the reason and resulting scope documented.
- Owned short private roots/directories use mode0700, raw native logs/events use private files, HOME is inherited, and browser singleton socket length is bounded. Known native child PGID has 240s deadline, TERM/10s grace/KILL and 5s absence check. Enclosing controller has 300s deadline and 35s TERM grace; workflow gives it 400s. Protected setup/finally paths remove owned roots. No foreign process scan or shared-state removal appears.
- Safe events expose only scoped scalar/path/CSP/hash/milestone fields. Raw process logs and native database/profile/storage artifacts remain private and are removed. Public controller diagnostics are explicitly redacted-derived with their own UTF-8 byte count/SHA. Workflow artifact paths exclude databases, profiles, cookies, binary and raw native logs.
- Workflow has `contents:read`, pinned action SHAs, bounded dependency/build/native steps, immutable source checkout and QA push-commit checkout, and no production deployment or main mutation.

Review feedback was resolved before freeze: Git cwd/environment binding, routing-priority/resource enforcement, fetch redirect refusal, protected private-root cleanup, aligned nested termination grace, accurate form/fixed-focus scope, and derived diagnostic identity.

## Runtime evidence boundary

Approval permits only this frozen isolated qualification attempt. Acceptance still requires original workflow/build/browser receipts, one qualified semantic original-script RED, both candidate GREEN callbacks, unchanged source/runtime/QA identities, and successful owned cleanup. Queued/running/failed status cannot count as passing. Known PGID absence does not independently establish absence of every detached Chromium process; Playwright teardown and hosted job cleanup remain the stated orphan boundary. Server authentication expiry, screen-reader/manual checks, full UX026, broad platform qualification, full CORE, formal gates and resulting-main acceptance remain outside this report.
