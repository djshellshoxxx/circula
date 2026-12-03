# Independent browser evidence review

Current outcome: attempt 1 is correctly classified as a browser-environment launch failure, with no browser journey acceptance. No source/product regression is established by these results. Changed-path repair and a subsequent native browser attempt remain unreviewed/pending in this report. Claim reference: `CORE-confirmation-regressions-20261203`.

The reviewer used only read-only Python/file analysis of the original ZIP, every extracted member, original job log, JSON report, event stream, summary, compose proof, and hash/build-info files. No browser, build, tests, source/remote mutation, native commit or product action was performed. Only this report was written. Separate static adapter review and the existing native Go review retain their own scopes.

## Original attempt identity and integrity

Coordinator identifies run `47170214088`, job `144481178160`, QA commit `060f6f64cc794b3464f392c9b09993f91bb7f905`, artifact `15758062136`. The original job log independently contains the exact QA ref/fetch, artifact ID, run artifact download URL, 13822-byte uploaded size, and browser-step exit 1. Job ID is coordinator provenance; it is not present inside the supplied original job log and was not independently queried by this reviewer.

Original retained ZIP `browser-attempt1.zip`: 13822 bytes, SHA-256 `fb165b849a57294d735c5c3d4f025e7f5f92269df3789bc668ae9e1a2bce093c`. Independent ZIP CRC verification passes. All ten ZIP member bytes exactly match their corresponding extracted files. The original job log has SHA-256 `fd29d08d55ac419c329892b08e2ef7690e8ad93adb8577aaf7aa73c7451ede31`.

| Original ZIP member | Bytes | SHA-256 |
| --- | ---: | --- |
| `browser/browser-events.jsonl` | 1124 | `c93f573f6335a1eea11d0f59fca718d9be0f0217f0a47f13f15887d2cde7d129` |
| `browser/browser-process.log` | 19331 | `51468f4bd4222e7a70a25d35cd8f858e17306b0f66fb09d5ab6a910ff3b8f898` |
| `binary-sha256.txt` | 81 | `f938053b251cfa6e72f50b1afd642a4a3a3357c17a775866d20341ccd59aa517` |
| `browser/browser-qa-summary.json` | 10095 | `a92f168557e5159042d9a228391865fe1a06fab0466352dedd6abd11434ae155` |
| `browser/browser-report.json` | 59893 | `e355ea9b14b55db951f4db78756d49b83099c6310d6aadd1f7bbdff0ffca7354` |
| `build-info.txt` | 1346 | `c8a8417e665584f0075d582a4ac1a422c97934385f261409840e0aea0804a7a2` |
| `build.log` | 0 | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |
| `chromium-executable-sha256.txt` | 136 | `a1baf0ba943804823a5cf8d3f956b90c73930809e3456f956cd4e418bfef5d04` |
| `chromium-executable-version.txt` | 41 | `2ad066640772a38a7acd9f2b40ddda00d0ca6f78ccba87be5c3126793b6517b0` |
| `compose-proof.json` | 4228 | `cca14c964b9a0a3c7fc7a3d5eafe6e846dda01783ef7c7450a6e916a2d362a5c` |

The compose proof and browser summary bind source HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`, prepared tree `ea9e4140380d13ebc1757984b7476627cd5a6990`, and implementation SHA-256 `6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79`. All ten entry records independently equal current implementation.json. Summary source-before and source-after objects are exactly equal, including real-index hash, source/runtime dependency stamps, and absent fixture state.

Recorded main executable SHA-256 is `d2c8e705c85c54d9746a9c31e7d58abac8f1db1edcb9c768adfe237ea60d8199`; its build-info record reports Go 1.26.11, Linux/amd64, actual source revision above and `vcs.modified=true`. Recorded pinned Chrome SHA-256 is `8c599d43aec53f2460a31ae2f4af6bd863f8258b34ff519564bc5d4726bfaa1e`, version Google Chrome for Testing 153.0.8010.12. Node is v22.23.5 and Playwright 1.63.0. These hosted executable identities are supported by recorded hash files/build info; those executables were not included in the ZIP and were not independently rehashed locally by this reviewer.

## Actual report, event stream and failure boundary

The Playwright report selects exactly leave-confirm-correction.spec.js and terms-confirm-correction.spec.js, one worker, one repetition, zero retries, 90-second test timeout and 240-second global timeout; global setup and teardown are null. The enclosing driver records a 270-second deadline and 10-second kill grace. Report stats are zero expected, zero skipped, two unexpected, zero flaky, approximately 1.626 seconds total. Both tests have exactly one failed result with retry 0 and no attachments.

| Selected browser test | Actual result |
| --- | --- |
| departure confirmation error supports keyboard correction and preserves export access | Browser fixture launch failed before callback UI assertions |
| terms acceptance error supports keyboard correction and retains its safe destination | Browser fixture launch failed before callback UI assertions |

Both actual errors begin `Error: browserType.launch: Target page, context or browser has been closed`. In both, Chromium emits `FATAL:chrome/browser/process_singleton_posix.cc:313` with `Socket path too long: PRIVATE_TEMP/tmp/org.chromium.Chromium.<suffix>/SingletonSocket`, receives signal 6, and exits with `signal=SIGABRT`. This is direct launch-error evidence; no product UI assertion failure is shown. The report's selected specs being failed must not be converted into a source/product RED claim.

The valid event stream contains eight events: four callback-module loads and four adapter-export events across coordinator and worker processes. Module event hashes equal the two frozen callback file hashes. There are no callback execution, browser context, page-response, or UI-body evidence events. Consequently no keyboard correction journey, successful submit, native context setting, effective CSP, or page-body acceptance can be claimed from attempt 1. The summary's `nativeContextsBypassCSP: false` is a configured intent in its scope object; a context was not successfully created, so it is not demonstrated native context execution evidence here. Axe, CSP audit, inline probe, manual review and extra HTTP/browser probes are correctly not claimed.

The driver correctly records `accepted=false`, runner exit `{code:1, signal:null}`, and its final refusal assertion that both selected callbacks must pass. It reports `sourceAndCleanupVerified=true` and `privateTemporaryRemoved=true`. Cleanup records TERM/KILL sent to the known runner group and that group no longer existing, while explicitly retaining `independentAllBrowserProcessAbsenceProved=false` and the Playwright/hosted-job orphan boundary. The reviewer accepts this bounded cleanup claim, not a universal process-absence assertion. Source preservation and cleanup do not convert the failed browser run into acceptance.

## Changed-path next attempt boundary

Coordinator proposes a short private root under `/tmp/cf-...` with mode 0700 while retaining private TMP/XDG directories, inherited HOME, exact source callbacks/assertions, deadlines and cleanup behavior. This is a targeted response to the actual Unix-domain socket pathname error. Exact script approval belongs to the separate static adapter reviewer; this report does not approve an unseen final script revision. Any separately recorded AF_UNIX bind-path probe would qualify only that pathname/environment property and cannot count as native browser proof. A changed-path native browser result must be reviewed separately before claiming browser acceptance.

Completed native Go normal/race selected passes and web vet remain unchanged and were not rerun by this reviewer. Attempt 1 and any path probe do not establish whole-Core green, whole-project/platform qualification, formal PR approval, source publication, or integration approval.
