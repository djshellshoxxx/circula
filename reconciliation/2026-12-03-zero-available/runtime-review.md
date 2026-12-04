# PER013 final run: independent native and artifact review

Reviewed 2026-12-04 UTC. This reviewer inspected the existing native receipts, all original artifact payloads, frozen QA sources and source snapshots, and read-only GitHub provider responses. No Go command, formatter, test, build, browser, server, previous proof, or network mutation was run. Only this review file was written.

## Finding and claim boundary

The final hosted run provides a genuine assertion-only RED on the previous zero-credit display, followed by successful normal and race execution of the same frozen nine-case HTTP regression and its parent against the intended GREEN tree. All three complete `internal/web` test-package compilations succeed; the owned Go formatting gate and package vet succeed. The raw event streams independently support these outcomes rather than relying only on the summary booleans.

This qualifies the focused PER013 native Linux regression at the pinned composed source boundary. It does not establish execution of the full existing test suite, browser behavior, macOS or Windows qualification, a main-branch merge, global or held-owner reconciliation, or a formal project-wide completion claim. The full package is compiled before the focused test selection; the existing tests are not all executed.

The historical formatting failure remains accurately documented by `attempt1-review.md` and the retained first original ZIP. This review reuses that record without rerunning any old proof. Final success does not relabel the first attempt as a successful GREEN run.

## Provider identity and original artifact

Independent read-only provider responses confirm:

- Run [47234288622](https://github.com/djshellshoxxx/circula/actions/runs/47234288622), coordinator commit `c584c1e818cbde6e1681b012242c082fabc5ae1e`, completed with conclusion `success`. This is workflow run number 2 and provider run-attempt 1; the local name `attempt2` denotes the second qualification run, not a provider rerun attempt.
- Job [144709153744](https://github.com/djshellshoxxx/circula/actions/runs/47234288622/job/144709153744), `zero-available-native`, and every returned step, including qualification and artifact upload, completed successfully.
- Artifact `15789010784`, `isolated-zero-available-native-evidence`, belongs to that exact run and coordinator head. The provider records 612,068 bytes, unexpired, with digest `sha256:f0c3cde65cb67466c9f4a182eb7ad32c82f051a88630651f3365f53714cba8b9`.

The retained `attempt2-original.zip` matches that exact byte count and SHA-256. ZIP CRC validation passes for all 98 members. Every member is a unique, flat ordinary PUBLIC receipt name; no directory, symlink, PRIVATE capture, database, or executable payload is present. All 98 payload byte counts and SHA-256 values match `attempt2-manifest.json`, and every payload is byte-identical to its extracted `attempt2/` copy. The original ZIP was not reconstructed or recompressed for this audit.

The QA manifest and source manifest fetched at the actual coordinator head are byte-identical to the local frozen copies. All nine files pinned by the QA manifest match their recorded sizes/hashes. Relevant hashes are adapter `1c8a6144c7d9fe91e3a9e8fac71a7f35008466859057752b3bc23ca9478cdc30`, composer `a39446abc5d25afb5f929db2d9668ed3fa9235094100fba5dd153fa11099a034`, source manifest `0f4556352dcafc472eeacdc3412601f5be84d3124fd9ac860385fbd9bb8e3c86`, and workflow `63462bd689ff10ea64906d53210c7224fc4475b39aed006f6408ada4f37a1758`. The actual `.github/workflows/circula-isolated-zero-available-qa.yml` fetched at that head is also byte-identical to the pinned workflow copy. Its source checkout is pinned to canonical commit `15733e653554c9d189a1055d4699c44a05ab1b01`, separately from the QA coordinator checkout.

## Native execution and binary provenance

The receipts show Go `go1.26.11`, Linux/amd64 host and target, CGO enabled, `GOTOOLCHAIN=local`, empty `GOFLAGS`, `GOWORK=off`, and module `/home/runner/work/circula/circula/source/go.mod`. Host and target OS/architecture agree. Default cache locations and `sum.golang.org` remain recorded.

All three recorded binary build-info streams identify package `github.com/djshellshoxxx/circula/internal/web.test`, module `github.com/djshellshoxxx/circula`, VCS revision `15733e653554c9d189a1055d4699c44a05ab1b01`, and `vcs.modified=true`, as expected for composed source over the canonical commit. Only the race build contains `-race=true`; each contains `CGO_ENABLED=1`, `GOARCH=amd64`, and `GOOS=linux`. The binaries are intentionally absent from the public ZIP, so their hashes below are adapter-recorded fingerprints, not independent rehashes of uploaded executables.

| Binary | Bytes | Recorded SHA-256 |
|---|---:|---|
| RED normal | 31,228,642 | `949edae9f7aaa6436d3f6f93d758e4d47096ed21fcb1c8b353d0e43773aa6be4` |
| GREEN normal | 31,228,650 | `ce1e6eceed4add66d3b9c87b80ee023af4a177a76b1cdc299e230ad5b550ec83` |
| GREEN race | 45,774,898 | `6727ca4ca2c2f61b518232e3eab9e303180e52092da9aa15632a5fe2e116613a` |

| Command | Exit | Recorded wall seconds |
|---|---:|---:|
| RED complete package compile | 0 | 15.550 |
| RED focused regression | 1 | 1.518 |
| GREEN owned GoFmt gate | 0 | 0.227 |
| GREEN complete package compile | 0 | 4.275 |
| GREEN focused regression | 0 | 1.168 |
| GREEN complete package race compile | 0 | 65.866 |
| GREEN focused race regression | 0 | 14.547 |
| GREEN package vet | 0 | 8.233 |

Compilation uses `go test -c -buildvcs=true -p 1`, with `-race` on the race build, for `./internal/web`. Execution uses `go tool test2json` and exact pattern `^TestZeroAvailableCreditHTTP$`, `-test.count=1`, and timeouts of three minutes normally/five minutes with race, from the package directory. The read-only formatting command is `gofmt -l internal/web/format.go internal/web/zero_available_credit_test.go`; its stdout and stderr are literally empty. `go vet -p 1 ./internal/web` also exits 0 with empty stdout/stderr.

## Independent raw test stream assessment

Every nonblank JSONL line decodes as a package-framed event for the intended package. Each stream has exactly the ordered parent plus nine named run events, each named final result exactly once, and one expected package final. The saved per-test receipt and native summary copies match the independently parsed events.

| Case | RED | GREEN normal | GREEN race |
|---|---|---|---|
| fresh-level-balance | PASS | PASS | PASS |
| positive-balance | PASS | PASS | PASS |
| negative-balance-with-credit | PASS | PASS | PASS |
| one-minor-unit-remaining | PASS | PASS | PASS |
| posted-to-limit | FAIL: missing wording | PASS | PASS |
| all-credit-reserved | FAIL: missing wording | PASS | PASS |
| posted-and-reserved-to-limit | FAIL: missing wording | PASS | PASS |
| reservation-with-credit-remaining | PASS | PASS | PASS |
| negative-available-after-limit-reduction | PASS | PASS | PASS |
| Parent | FAIL | PASS | PASS |

RED has 46 total events: one package start, ten named runs, six named passes, four named failures, one package failure, and 24 Output events. Each of the three zero-credit failures has exactly the single expected assertion at `zero_available_credit_test.go:91`, reporting missing visible wording `No credit available right now.` while the extracted value is `0.00 credits`. No fixture/setup error, unrelated assertion, skip, panic, timeout, build failure, race warning, or no-tests marker appears. The three assertion lines plus ordinary RUN/PASS/FAIL framing account for all Output events. Therefore the RED is a behavioral assertion failure and legitimately permits GREEN composition.

Each GREEN stream has 43 total events: one package start, ten named runs, ten named passes, one package pass, and 21 ordinary Output events. Neither has any failing/skipped named case, RED marker, unexpected diagnostic, or race warning. The race result applies to this focused execution only.

| Published stream | Bytes | Recalculated SHA-256 |
|---|---:|---|
| RED normal | 10,139 | `414e7a6264c238cb0978ea1b6c486cd1678c31a60b66a599271f54f779c88f79` |
| GREEN normal | 9,161 | `bf5f183fb3d3745a16a959e11eb5e967640865468245365c176ef2374ca6528d` |
| GREEN race | 9,167 | `116b7fc7e79d2fd68a3f7f3f1312375c32d5e59343a72c48858f1c4269f561c1` |

## Exact source and composition boundaries

All five snapshots report the same real canonical HEAD and identical HEAD/index/config byte counts and hashes. The initial main snapshot contains 2,241 file entries; each composed snapshot contains 2,246. RED-before and RED-after are identical in every file kind, permission mode, size, SHA-256, Git status and metadata receipt. GREEN-before and GREEN-after likewise agree exactly. These are sampled execution boundaries rather than a continuous monitor.

| Boundary | Complete source tree |
|---|---|
| Main | `b0ab3d2a7c74dd771083ae2f57dffbf47e959028` |
| RED before and after | `92f28b851f1db9d6f4b8e1c38fc251ec7105bd69` |
| GREEN before and after | `f1eed0594aae933660876dd8f1b7d1182169a5a4` |

The frozen test is 5,321 bytes with SHA-256 `198f31ba51509e8b818a57b905d27d0682fd78eca74b788f0a029eb7d32714ed` in every composed snapshot and in the final local regression input. Comparing the RED and GREEN file maps finds exactly three changed production paths: `internal/web/format.go`, `internal/web/messages/en.json`, and `internal/web/templates/dashboard.html`. Their final sizes/hashes exactly match the source-reviewed `green/` candidate files and `source-proof.json`. The local `source/` production preimages match RED, as intended; the `green/` candidates match GREEN.

Both composition receipts agree with the frozen manifest's stage, source HEAD, old/new trees, unchanged real Git metadata, test hash and selected patch hashes. Source inspection confirms the composer uses an alternate index for strict forward/reverse tree checks and checks the actual composed tree after application. The adapter forbids reaching GREEN composition before the qualified named assertion RED. The real Git metadata comparison covers ordinary `.git/HEAD`, `.git/index`, and `.git/config`; alternate-index tree commands do not substitute for the real-index preservation check.

## Privacy, environment and cleanup

All 45 command records have process-group absence recorded, with no timeout, TERM, or KILL required. All 84 published command stdout/stderr payload counts and hashes were recalculated and match their records. The three focused command records publish no private capture path; their six stdout/stderr byte-count/hash fields match the qualified published JSONL streams and empty stderr.

Source inspection confirms the child environment inherits HOME and normal Go cache/checksum settings, strips ambient `GIT_` selectors, rejects the denylist test marker if preset, and uses a private runtime directory and restrictive umask for unvalidated test streams. The final receipt says `home_preserved=true`, `denylist_test_marker_absent=true`, `git_selectors_removed=[]` (none were present), `real_index_config_head_unchanged=true`, and `private_runtime_removed=true`. These cleanup/environment assertions are recorded runtime evidence; this reviewer makes no independent live-process or deleted-directory inspection claim.

Raw focused-test captures are written privately before validation. Unexpected test outcomes expose only a generic failure message plus hashes and byte counts, and the private runtime is removed in the final cleanup path. The public JSONL write occurs after expected names, outcomes, package framing, assertions and runtime-marker checks. In the actual final artifact, independent inspection of all three published streams finds only expected test framing and the three qualified RED assertion lines; there is no rendered form, CSRF value, session/body diagnostic, unrelated application output, private raw stdout/stderr file, database or binary. This supports privacy for the observed artifact without asserting that every hypothetical passing-test diagnostic is prevented by an output allowlist.

No blocking native/artifact finding remains for this focused PER013 run. Provider success, exact source receipts and raw outcomes agree. Publication, retirement of the owned workflow and release of the owned task remain the parent coordinator's responsibility and are outside this review's mutation scope.
