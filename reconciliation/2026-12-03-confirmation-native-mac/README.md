# Isolated native Mac confirmation QA proposal

This payload qualifies real **Darwin/amd64, Go 1.26.11, CGO=1** execution. Attempt 1 failed during QA source preparation. Attempt 2 passed source/SDK/module guards and compiled the complete native CLI race package, then stopped at an incorrect QA build-info path expectation before any selected test or web compilation. The current role-specific reader repair has not run on a Mac. Its record-based Python checks provide reader validation only; actual native CLI tests, web compilation/tests and overall Mac acceptance remain unestablished.

The coordinator claim is `fa33aa7f0dd6f9ccb8d4d2a3abbeb0c266664103` (`CORE-confirmation-native-mac-20261203`), owned by `circula-native-mac-confirmation-20261203-root`, with sole released confirmation parent `aedeb68c`. These references identify this isolated QA handoff, not product integration authority. Root independently reviews and publishes the proposal and observes the resulting job. The separate `confirmation_queue_review` review owns confirmation that complete package initialization does not activate held scope; this writer did not execute any package.

## Exact source binding

The workflow checks out clean product commit `15733e653554c9d189a1055d4699c44a05ab1b01` separately from the coordinator payload. The driver checks the actual HEAD and main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, rejects a dirty checkout, and verifies the complete source inventory. It proves the immutable patch against the private index with `git apply --cached --check`, applies it there with `git apply --cached`, and requires the resulting private tree to be exactly EA9. After confirming that the whole clean source and real HEAD/config/index still match the original inventory, it separately checks and applies the patch to the working tree with ordinary `git apply --check` and `git apply`. Neither working-tree command updates the real index. The complete prepared working tree and exact ten-path modes/blobs/digests are then checked before any Go command. The real source HEAD, configuration and index remain unchanged.

| Input or result | Exact binding |
| --- | --- |
| `complete-main-code.patch` | 31,483 bytes; SHA256 `369c2923b0c416f03aaf27de1c4e50f46a9a0702d1b00c1e123e14d1a557d532` |
| `implementation.json` | SHA256 `6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79` |
| Prepared private-index and complete working-source tree | `ea9e4140380d13ebc1757984b7476627cd5a6990` |
| Prepared delta | Exactly the manifest's ten paths, including their modes, blobs, bytes and SHA256 hashes |

The ten-path patch contains the already released three baseline test changes plus the seven confirmation paths. The frozen initial red run and corrected Linux evidence remain in the earlier confirmation handoff; this proposal does not alter them. The web name set below was taken from the frozen successful `native-go2` Linux JSONL result, not inferred from a count.

## First native attempt and bounded preparation repair

Attempt 1 was workflow run `47179212616`, job `144513437172`. The root-verified original artifact `15760443626` is 10,430 bytes with SHA256 `985f45fe36cfba8bd741d0bb2aa80c6efc4c3decbd1b4159313d8513e25d0e7e`; all 21 extracted members remain immutable in `evidence/attempt1`. The original frozen QA publication (`0fad`) and its approved driver SHA256 `163124f22a667fb7ec8b200d92f82d65e984f1c603475438891400579ba570b0` remain historical evidence.

The Darwin/x86_64 host guard ran. Actual source HEAD, baseline tree/status and whole-source inventory passed. Private `read-tree` passed, then `git apply --index --check` failed with `does not match index` for seven tracked files. Final source inventory equalled the original baseline; the owned process groups were absent and private temporary removal succeeded. The original summary records empty binaries and results. No driver Go SDK probe, driver Go environment command, module stage, compilation or test ran. The preceding setup-go action did perform installation/version/environment reporting; those setup outputs do not establish native compiler/test qualification. The driver attempt establishes neither a product assertion failure nor SDK/compiler readiness or a native acceptance pass.

The observed failure is a QA preparation mismatch despite exact baseline contents. A fresh private index's worktree stat metadata is a plausible low-level explanation, not an independently proven cause. The revision removes that dependency by separating the content/mode-checked cached-index proof from working-tree application. No source patch, old-blob/mode/tree guard, exact path set, test selector, expected name, test assertion, runtime cleanup rule or deadline is relaxed. Independent review must approve the revised bytes before another attempt; an unchanged rerun is not authorized by this handoff.

## Second native attempt and bounded reader repair

Attempt 2 was workflow run `47181135115`, job `144520398714`. Root verified the 24,308-byte original artifact `15763650583`, SHA256 `5ed1e9fab6b89d15feda3cc2f7b49f73014abfbee03a297881f8175575e2338a`, including all 52 members now retained immutably in `evidence/attempt2`. The first attempt and previous approved scripts remain historical evidence. The attempt-2 driver SHA256 was `177a9aa75d74b74cd43f44abdbeebc5cab5e7d48ba6092ec019821ad08487730`.

Cached-index and separate working-tree preparation passed, including exact whole EA9, all ten paths and unchanged real HEAD/config/index. Driver checks confirmed native Go 1.26.11 Darwin/amd64, CGO=1 and GOWORK=off; module download and verification passed. Complete `./cmd/circula` compilation with `-race -buildvcs=true` exited zero in 296.006 seconds. Its actual `go version -m` output records path `github.com/djshellshoxxx/circula/cmd/circula`, with the required Go/race/CGO/native OS/architecture and HEAD15733/modified=true fields. This establishes native CLI race compiler readiness for this frozen source.

The QA reader wrongly expected the CLI path to end in `.test`. It rejected the valid main-package record before recording a binary summary or running any tests. The original `results` and `binaries` objects are empty; no CLI test or web compile/test stage ran. Final whole EA9/source metadata equality, owned-group absence and private cleanup passed. This is a reader failure, not a product/test assertion failure or overall Mac acceptance.

The reader repair parses exactly one tab-separated `path` field and enforces its role: CLI must equal `github.com/djshellshoxxx/circula/cmd/circula`; web must equal `github.com/djshellshoxxx/circula/internal/web.test`, as observed in the earlier Linux web build-info capture. It does not accept either spelling interchangeably, prefixes, sibling paths, wrong modules, missing/duplicate fields or malformed extra fields. All other mandatory native Go/race/CGO/VCS checks remain unchanged. Pure Python record-based checks use the immutable native CLI capture and earlier Linux web capture for path validation, with wrong-path negative cases; that Linux record is not used to claim native Darwin execution. No source, test selection, test assertion, deadline or other binding changes. Independent review must approve the repaired frozen reader before a changed third attempt.

## Native execution and limits

The driver rejects any host other than Darwin/x86_64 and verifies Go host and target Darwin/amd64, the exact Go version, CGO=1 and the exact checkout's `GOMOD`. `GOWORK=off` is explicitly set, recorded and asserted to exclude inherited workspace dependency resolution. It preserves inherited `HOME`, checksum/proxy defaults and cache settings. `setup-go` restores its normal cache keyed by the pinned source's `go.mod` and `go.sum`; normal module download/checksum verification may populate that cache. All task temporary files use the fresh private task directory, which has mode 0700. No SDK is downloaded by the driver.

One serial lane prepares/verifies modules, then compiles the **complete** `./cmd/circula` race test binary, runs the selected denylist parents, compiles the **complete** `./internal/web` race test binary, and runs the selected confirmation parents. Each compile uses `-c -race -buildvcs=true -p=1`, explicit `GIT_DIR`/`GIT_WORK_TREE`, `GOTOOLCHAIN=local`, `GOMAXPROCS=1`, `GOMEMLIMIT=256MiB` and `GOGC=10`. Actual binary build information must report Go 1.26.11, Darwin/amd64, CGO=1, race instrumentation, actual HEAD `15733…` and `vcs.modified=true`; each binary's SHA256 is recorded.

Each compile is bounded by 900 seconds; each selected run by 300 seconds with `-test.timeout=4m`. Module download is bounded by 300 seconds and verification by 120 seconds. An overall 3,000-second driver deadline caps the sum of command budgets; the workflow step has 52 minutes and the job 60 minutes, retaining time for failure evidence upload. No command is retried. No local test, build or driver execution formed part of preparing this payload.

All subprocesses use Python `Popen(start_new_session=True)`. Timeouts and leftover members trigger TERM, then KILL, exclusively for the process group created by that invocation. Cleanup records a final absence check. Command receipts and raw output are persisted before success/failure is evaluated. The driver neither inspects `/proc` nor scans foreign processes or their environments, and assumes no GNU `timeout` or `sha256sum` program.

An unexpected inherited nonempty `CIRCULA_TEST_DENYLIST_FAILS_CLOSED_PATH` is rejected before any source snapshot or test execution. Runtime invocations remove every inherited `GIT_*` selector and the child marker. The selected fail-closed parent therefore creates its own fixture and its intended direct-binary child. Test output is captured by `go tool test2json -t -p <actual-package>`; exact run/pass name Counters must each equal the expected set once, with a single package start/pass pair, no named failures/skips, and no race warning. The child's successful output stays inside the parent test; it must not be counted as a second named pass.

The driver checks complete prepared-source equality after module preparation and before each compile, and checks whole EA9 source, HEAD/config/index, `go.mod` and `go.sum` again on exit, including failure exits. Lightweight source receipts contain the complete source tree, a hash of the full per-file manifest, file count, exact ten-path entries and Git metadata; duplicative full source snapshots and binaries are not uploaded. After hashes and process cleanup receipts are saved, exit cleanup removes only the fresh owned private subtree, guarded by its path, original device/inode identity, mode and confirmed absence of owned process groups. Source and payload are excluded from that subtree. `private_tmp_removed` records success; cleanup failure fails qualification and preserves all top-level evidence.

## Exact selected names

CLI selector:

```text
^(TestPasswordDenylistRefusesListedPasswords|TestPasswordDenylistRejectsMalformedFile|TestPasswordDenylistFailsClosed)$
```

| CLI expected name | Kind |
| --- | --- |
| `TestPasswordDenylistRefusesListedPasswords` | Parent |
| `TestPasswordDenylistRefusesListedPasswords/with_list` | Subtest |
| `TestPasswordDenylistRefusesListedPasswords/without_list` | Subtest |
| `TestPasswordDenylistRejectsMalformedFile` | Parent |
| `TestPasswordDenylistFailsClosed` | Parent |

Web selector:

```text
^(TestLeaveConfirmationCorrectionHTTP|TestTermsAcceptanceRetryPreservesSafeNext|TestTermsAcceptanceStaleVersionPreservesState|TestTermsAcceptanceRetryRejectsExternalNext|TestTermsPagesCatalogue|TestLeaveCataloguePreviewAndControls|TestLeaveConfirmationCatalogueStates|TestTermsRulesLeaveCatalogueEscapesMessages)$
```

| Web expected name | Kind |
| --- | --- |
| `TestLeaveConfirmationCorrectionHTTP` | Parent |
| `TestTermsAcceptanceRetryPreservesSafeNext` | Parent |
| `TestTermsAcceptanceStaleVersionPreservesState` | Parent |
| `TestTermsAcceptanceRetryRejectsExternalNext` | Parent |
| `TestTermsPagesCatalogue` | Parent |
| `TestLeaveCataloguePreviewAndControls` | Parent |
| `TestLeaveConfirmationCatalogueStates` | Parent |
| `TestLeaveConfirmationCatalogueStates/fresh` | Subtest |
| `TestLeaveConfirmationCatalogueStates/unchecked_refusal` | Subtest |
| `TestLeaveConfirmationCatalogueStates/unrelated_refusal_keeps_explicit_confirmation_semantics` | Subtest |
| `TestTermsRulesLeaveCatalogueEscapesMessages` | Parent |
| `TestTermsRulesLeaveCatalogueEscapesMessages/terms` | Subtest |
| `TestTermsRulesLeaveCatalogueEscapesMessages/admin_terms` | Subtest |
| `TestTermsRulesLeaveCatalogueEscapesMessages/rules` | Subtest |
| `TestTermsRulesLeaveCatalogueEscapesMessages/leave` | Subtest |

Complete package compilation is distinct from selected test execution. This job makes no full-suite, native production-main execution, original thirteen-HTTP-proof rerun, browser, npm/global setup, axe/CSP or held SEC-026 signal/purge/recovery qualification claim. It neither commits source changes nor publishes product refs.

## Proposed publication layout

Root may publish these files after independent review:

| Local proposal | Repository path |
| --- | --- |
| `native_mac_qa.py` | `reconciliation/2026-12-03-confirmation-native-mac/native_mac_qa.py` |
| `complete-main-code.patch` | `reconciliation/2026-12-03-confirmation-native-mac/complete-main-code.patch` |
| `implementation.json` | `reconciliation/2026-12-03-confirmation-native-mac/implementation.json` |
| `README.md` | `reconciliation/2026-12-03-confirmation-native-mac/README.md` |
| `circula-isolated-confirmation-mac-qa.yml` | `.github/workflows/circula-isolated-confirmation-mac-qa.yml` |

The workflow responds only to a push on `automation/circula-coordinator` changing `reconciliation/2026-12-03-confirmation-native-mac/trigger.json`; root owns that trigger. It reads the coordinator payload sparsely at the triggering commit and checks out the product source separately at the immutable main commit. Its token has only `contents: read`; checkout credentials are not persisted. Checkout, setup-go and upload-artifact use the exact pinned action commits supplied for this handoff. It runs on `macos-15-intel`, serializes only this QA workflow's own concurrency group with cancellation disabled, and does not inspect or cancel other workers. GitHub queue metadata was inconsistent when reviewed; no claim that every other worker is idle is made.

The artifact upload step uses `if: always()`. It collects `summary.json`, all command receipts, JSONL and stdout/stderr logs, and source binding receipts, including any failure/timeout outputs produced before a stage stops. Private build binaries, the temporary index and temporary build directories remain outside the uploaded patterns. Artifact names include run ID and attempt. Initialization failures before evidence can be created remain visible in the job's step log; setup failures cannot produce a native qualification pass.

Expected native invocation after publication:

```bash
python3 qa/reconciliation/2026-12-03-confirmation-native-mac/native_mac_qa.py \
  --source source \
  --payload qa/reconciliation/2026-12-03-confirmation-native-mac \
  --output "$RUNNER_TEMP/circula-confirmation-native-mac-evidence"
```

Root's observation must use the actual job conclusion and uploaded stage receipts, exact names, race-warning result, process-group absence flags, source binding and binary hashes. A partially completed or failed job is reported with its actual completed stages.
