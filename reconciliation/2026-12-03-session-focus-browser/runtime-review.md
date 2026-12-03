# Independent native runtime and original-artifact review

Verdict: **accept the bounded native Chromium UX-026 focus/draft qualification recorded by this run.** No blocking inconsistency was found in the original artifact, receipt, frozen callback/driver, or recorded acceptance conditions. This is a read-only artifact/source audit; no Go build, browser launch, npm command, test rerun, network request, repository edit, or remote mutation was performed for this review. Only this review file was written.

## Identity and archive integrity

Original artifact identity supplied by the coordinator: artifact `15781592250`, run `47221912659`, job `144666084099`, QA commit `9613a00885f6d5323e12ef26391424836cd7d7f7`; the coordinator reports all job steps successful. This review did not independently refresh provider status. The local `provider-pending.json` is an earlier, explicitly pending observation and must not be cited as the final run result.

Independently read the original ZIP, its complete receipt, all other member payloads, and the extracted copies. Recomputed archive size **220,181 bytes** and SHA-256 **`94477be963caed2b2b5bfed39daf3899294a1025567b2dcc706dc9b9261e228e`**. All **12** members pass ZIP CRC verification, match their extracted copy byte for byte, and match every byte count/hash in `native-original-manifest.json`. No extra member is present.

| Original member | Bytes | CRC32 | SHA-256 |
| --- | ---: | --- | --- |
| binary-sha256.txt | 81 | 3dbb481b | 44055a112d481fa8b5381c945358c1e2b952d38c0553011d034a200c2ff49523 |
| browser/process.log | 198 | ea8507d8 | 4898f886fd23354c5a115cae4f4b780ca789193d96bcdddc122ef0ac533fc655 |
| browser/receipt.json | 640242 | 511b4d40 | 7658aa89dd85b64b9860137913ea3399a37267beddbc08fcc52bf8041ba9734f |
| build-info.txt | 1346 | 344a89e4 | c8a8417e665584f0075d582a4ac1a422c97934385f261409840e0aea0804a7a2 |
| build.log | 0 | 00000000 | e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855 |
| chromium-executable-sha256.txt | 136 | 39e7111f | a1baf0ba943804823a5cf8d3f956b90c73930809e3456f956cd4e418bfef5d04 |
| chromium-executable-version.txt | 41 | 7c72935c | 2ad066640772a38a7acd9f2b40ddda00d0ca6f78ccba87be5c3126793b6517b0 |
| compose-proof.json | 916 | 6cc31763 | cc3e68efbfac459ab4c345d705b58103f2990cd26593ee68fdf44d9f04278ba9 |
| go-env.json | 141 | 63e769c7 | 92a5352f0502db39bbd248f120380ba779cbea6c2d193593357f293a956e571f |
| go-version.txt | 33 | 8ed2f416 | 3008ffc50874cac169bf0446997798346d244c5c1ff94af771a02191f465a4b1 |
| native-os.txt | 128 | 87aa2604 | ce12b5324c5c90c7758a282a1d26f9c2da6c3c298a6828ceee845584344eac62 |
| node-version.txt | 9 | e94ad627 | 17e666b140e321b57eec7d7066da9f774ad2457620dc275d6386b5224ab416ac |

## Complete receipts and source bindings

The outer receipt records `accepted=true`, `exit=0`, 7.249169507 seconds, unchanged source, known outer process group absent, and private temporary directory removed. Independently compared the complete `source_before` and `source_after` structures: they are equal, including **all 2,245 pathname/SHA-256 entries**, HEAD, actual index hash, and source Git configuration hash. Every file entry is a valid SHA-256. Additionally compared all 2,245 hashes with the current frozen local `compose-probe` files: zero missing files and zero mismatches.

The inner `before` and `after` structures are completely equal. Their fourteen-path bytes/modes/hashes and eight dependency/helper stamps agree with the corresponding outer full-file map. The driver enforces exact HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`, main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, prepared whole tree `ebb6efd520d43aa0224870eb000a921f0b7c6974`, exact fourteen changed/untracked paths, unchanged real index, no staged delta, and absent shared `e2e/.state`. Whole-tree calculation uses its own Git index/object directory. The outer controller also checks the prepared tree and full file/config/index map. These checks establish the recorded before/after boundaries, rather than a continuous filesystem monitor or an audit of the entire Git object database.

All nine frozen QA payload hashes match `qa/manifest.json`. The runtime receipt binds driver SHA-256 `d540fd504366cae2ef03eee34d82b5e03d00617e7ca5c217282ae5e043848257` and callback SHA-256 `141ff199674114d14acd2305477fd1f7b06f19fe8ca1bfcbcc5a18acf2bd5ebd`; the callback-module event repeats the latter exactly once. The composed patch identity is `f307a42b25b1a8509981cbe5790b7d2cecc84a40665e77e5dda0183332af6f12` in both the frozen QA manifest and original composition proof.

Runtime binary SHA-256 is `d8f96a78f6509a96bec027eb9c1b0a35a0b3464e1a2f66b48f335beae1a7275b` in the binary hash member, inner/outer receipts, and inner snapshots. The build workflow composes the frozen tree before building the real application with `-buildvcs=true`; recorded build metadata identifies Go **1.26.11**, Linux/amd64, **CGO_ENABLED=1**, the exact main VCS revision, and `vcs.modified=true`, as expected for the composed candidate. `build.log` is empty. The binary itself is not an archive member, so this is a recorded workflow/build/hash binding, not an independent rebuild or executable remeasurement by this audit.

Chrome executable SHA-256 `8c599d43aec53f2460a31ae2f4af6bd863f8258b34ff519564bc5d4726bfaa1e` agrees across the executable-hash member and receipts/snapshots. Explicit executable output, driver version, and native browser event all agree on **153.0.8010.12**. The frozen driver requires Playwright **1.63.0**, records that version, and verifies unchanged dependency/helper files, including the lockfile. Recorded Node is **v22.23.5** and native OS is Linux x86_64.

## Raw safe events and actual acceptance

Recomputed the embedded exact UTF-8 `rawSafeEventsJSONL`: **43,598 bytes**, **188 events**, trailing newline, SHA-256 **`4c7383621236f338625fae4208701ff701bac67121a3ff3f1ee8248184be44fb`**. This agrees with the inner fields and derived `process.log`. The process log is labeled redacted/derived rather than raw. Reconstructed inner result serialization also matches its published summary SHA-256 `8cfea2414431473c881c89f37cbdbb8273a186fb28580a0fe8a6b6a6d42411f6`.

All events were parsed and checked, including request/response fields and milestone outcomes. Counts are 78 request, 83 response, eight milestone, three each case-start/context/document-overlay/served-script/case-complete, and one each callback-module/browser/expected-focus-assertion-failure/all-cases-complete. There is **no failure event**, no receipt failure/finalization/evidence/removal error, no recorded page error, no HTTP response at or above 400, no timeout, and no interruption. The inner child exits code 0 with null signal.

| Case, exactly once | Observed qualification |
| --- | --- |
| original-control-delayed | Warning actually crossed; retained draft; warning DIV became active. Exactly one `UX026_WARNING_MUST_KEEP_EDITABLE_FOCUS` strict assertion failure is narrowly qualified by `AssertionError`, `ERR_ASSERTION`, actual false, expected true, and active ID `session-warning`. Case records passed=false, qualifiedRed=true, pageErrors=0. |
| candidate-delayed | Actual textarea remains active when delayed warning appears. Callback checks retained selection/draft/URL, types a real `!` into the textarea, advances to client expiry, and verifies focus/draft/URL, ended message, alert role, hidden extension, and login return path. Passed=true, qualifiedRed=false. |
| candidate-fixed | Immediate fixed warning initially preserves BODY/default focus. Callback then focuses/fills the textarea and checks real typing and client expiry preservation. Passed=true, qualifiedRed=false. Initial page-load preservation is a default-focus assertion, not a pre-app focused-editable assertion. |

The all-cases event records exactly two passes and one qualified negative. No retry or additional callback is recorded. The historical control is original **app.js** over the same candidate server/template journey, not an entire original application deployment. Independently read historical app.js from the pinned main Git object: 6,794 bytes, SHA-256 `82020b74ba76e657af6a7c65616eb09e912fe52e167fb599874e7cdfa275be4d`, byte-identical to `qa/original-app.js`. Inserting the single deleted `box.focus()` line into candidate bytes reproduces it exactly. Each tested app asset is fetched from real candidate HTTP with native SHA-256 `8b3b297e4977067ed6bfcf5c37cf6884f84274e3e7747ef1f67976027ce56da3`; only the control delivers the historical hash. Candidate cases deliver the native candidate hash unchanged.

## Fixture, traffic, overlays, and cleanup boundaries

Source inspection confirms direct native Playwright API usage, explicit browser executable, and three serial fresh instances/databases/contexts. Importing unchanged `global-setup.js` only exposes `startInstance` and registration/login/submit helpers; the exported default setup, broad shared seed, shared state, test-runner configuration, and held-route journeys are not invoked. Browser contexts set `bypassCSP=false`, block service workers, and reject downloads. Real account, sign-in, and setup forms create the synthetic founder/network; the listing textarea is actual application DOM and is never submitted.

The browser dispatcher permits GETs only within the same origin and this exact pathname set: `/`, `/register`, `/login`, `/setup`, `/favicon.ico`, `/static/app.js`, `/static/style.css`, `/static/cdl-mark.svg`, `/n/ux026-focus`, `/n/ux026-focus/`, `/n/ux026-focus/listings/new`. POST is limited to `/register`, `/login`, `/setup`; resource types are also checked. All 78 dispatched request records are allowed and same-origin. All 83 response records are same-origin and within that pathname allowlist, including ordinary redirects. The request/response counts are not asserted to be one-to-one. The helper's separate native HTTP `/healthz` readiness fetch sits outside the browser event stream. No recorded browser route activates held/future/session-extension/listing-publication routes.

Exactly one document overlay and one tested-script event occur per case. The document overlay fetches the real listing GET, requires HTTP 200 and CSP, then replaces exactly one `data-expires` and one `data-extendable` attribute, preserving the response/header basis. Only browser clock/time is installed, paused, and advanced; server time, server session/auth expiry, database session state, and cookie expiry are not advanced. The preserved server expiry presentation text is checked literally; this does not qualify synthetic expiry time formatting. All recorded responses carry the expected application CSP; no CSP bypass is enabled. This supports the tested journey under the preserved policy, not a comprehensive CSP security audit.

The inner cleanup records owned child PGID **3372** absent, private inner temporary directory removed, and explicitly `independentAllBrowserProcessAbsenceProved=false`. Callback cleanup closes each context and instance, then closes the browser. The driver enforces 240-second child deadline, TERM/10-second grace/KILL and five-second bounded owned-group absence checks; the outer controller provides its own enclosing process session, 300-second communication bound, cleanup, and private-root removal. Both inner and outer cleanup conditions are true in this run. Independent global absence of detached browser processes is not proved; Playwright teardown and hosted-job cleanup remain the stated orphan boundary.

Event schema inspection found only scoped path/method/status/resource/CSP, synthetic case identifiers, hashes, PIDs, and bounded milestone fields. No request/response bodies, credentials, cookies, authorization, storage state, full DOM, query strings, arbitrary error stack, database, profile, screenshot, trace, video, or raw process log is included in the archive.

## Publication-safe conclusion

The original artifact supports a successful, once-only **native Chrome 153 / Playwright 1.63 / real Go HTTP** differential focus-and-draft qualification for the frozen composed tree, with two candidate passes, the exact original-script focus regression as the single qualified negative, unchanged recorded source boundaries, and successful owned cleanup. It does **not** establish backend session expiry, real wall-clock expiry, session extension behavior, full CSP audit, screen-reader/manual acceptance, a full test suite, other browser engines, all UX-026 requirements, formal acceptance, merged/main qualification, or integration authority. Root alone owns publication and any acceptance-state change.
