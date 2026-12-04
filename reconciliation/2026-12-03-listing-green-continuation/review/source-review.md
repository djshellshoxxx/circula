# Independent source review: GREEN continuation preparation

Verdict: **PASS for source-only preparation**, with no remaining blocking findings in the reviewed candidate. This review does not qualify GREEN, native capacity, the full suite, current main, practical/formal approval, integration or publication. The prior native result remains accepted RED followed by failed GREEN compilation; its overall success is false.

Scope: continuation preparation under claim `56d3249e459b8f012c0c2872ae95c32cb795b002`, reviewed at `/home/agent/circula-green-resume-20261203`. The reviewer inspected source and immutable historical evidence, ran Python controls, and created review receipts only. No Go command, native build/test, gofmt, race check, vet, browser, workflow or remote operation ran. Neither the original nor specialized `NativeCheck.execute()` was called during review.

## Exact reviewed candidate

| File under `source/` | SHA-256 |
| --- | --- |
| `green-continuation.py` | `e7a991732d5380adbf14c582c8f276aa84f456a34720ac7b631ad7d454fd26ea` |
| `test_green_continuation.py` | `5f6e678cdc7a3c6797d015645668b2e8daadd8c1ebb815a876243e6e731eb57c` |
| `README.md` | `b789e9e05f6e225d51bcba5be55ca6c96d6e85e54604f510e31c86a9fec8139e` |
| `manifest.json` | `dfeb219da96169b8477bfa264217cc3a7bd02904fde92b9f9bfd55378e57dbbc` |

The controller manifest binds the other three files; this external review binds the manifest itself. Before/after review snapshots match byte-for-byte for all four controller files, all fourteen original attempt2 QA files and all eighty-seven recovered native-evidence files, including their manifests. The original QA manifest's thirteen declared members and native manifest's eighty-six declared members were independently checked against their byte counts and SHA-256 values.

## Historical RED and dependency binding

The controller first pins the historical summary to `bed43949d456789a9db2c8f3e3926f08d3d73a7fcedb1ebdde39c420c5170eeb` and RED stream to `c39ebfaf7e3122bc00eb9bd4920dd5c986c914c29d6b2b3adf8c4c8caeb4f00e`. The summary binds the complete fourteen-file QA set. The driver is additionally pinned to `22019898cba11f5220d6d35e3a623c8b81f7ea6d9d88fa33c8d0ebc70d40dbb4`, and the source manifest to `7d7489577e326a5d671036e5deed8488d0e9e680693e3444e3b5e380894e8c10`.

The original parser revalidates captured historical bytes: exactly twenty named results, thirteen passes, seven expected failures and four exact safe assertion occurrences. It rejects missing/duplicate/unknown cases, skipped or wrong outcomes, incorrect assertions, runtime failure markers and undeclared diagnostics. Its publication calls use an in-memory discard sink. Historical verification creates no TMP files and launches no process. The receipt, all command capture hashes, source/Git snapshots, composer proofs, native SDK and binary provenance are also checked. The pinned summary must retain `red_gate_passed=true`, `success=false`, successful private-runtime cleanup and the original GREEN compile failure.

The original driver executes from already verified in-memory bytes. Its composer dependencies are copied from the same captured fourteen-file set into the original private runtime before inherited initialization. This intentionally adds a small `__init__` specialization alongside `execute`; it prevents the subprocess composer from rereading mutable external QA. An independent control changed a copied external `compose.py` after pinning and confirmed that private initialization still used the original pinned bytes, without executing the composer. Supplied original QA and controller bytes are checked again before future success.

## Future native path and preserved guards

Default entry validates historical bindings and reports `native_executed=false` and `green_qualified=false`. Native-only arguments without the explicit execution flag, and an incomplete explicit execution request, are refused before dispatch. Complete native mode additionally requires a separately supplied SHA-bound capacity record and evidence, bound to the current host, resolved source, exact HEAD/GREEN tree/SDK, accepted RED summary and controller hash, with current bounded timestamps. These are declared audit inputs. Checking them does not measure hardware adequacy, authenticate a reviewer, or establish new owner authorization. No capacity approval record was supplied or created by this preparation.

Static review confirms pristine complete main is checked before composition; accepted historical RED binding has already completed before entering native mode. The future sequence composes RED, snapshots the exact RED tree and frozen tests, then composes GREEN. It performs no RED compilation or test execution. GREEN retains formatting, complete package normal compilation/build provenance, twenty exact normal passes, complete race compilation/build provenance, twenty exact race passes, vet, full source preservation, real Git metadata checks and both frozen regression source hashes. Exact target identities remain HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`, main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, RED tree `b891ea4fed375f87c08261724b6ae14932540b80`, GREEN tree `157e3aa490f6139feca354d86cbb48b8203d4454`.

All thirteen original methods other than initialization and execution are inherited by object identity. This includes the complete compile/test/source/command implementations. SDK checks retain Linux/native architecture, Go 1.26.11, CGO, exact module, workspace-off and empty GOFLAGS requirements, with explicit local-toolchain and checksum-database checks. Normal/race builds retain full package compilation, VCS metadata validation and source snapshots. The original `main()` is invoked unchanged, preserving private capture, exact allowlisted test publication, hash-only unexpected output, safe diagnostic coordinates, process-group termination, command deadlines, the global alarm, signal handling, umask, runtime identity verification/removal and final public artifact allowlist.

Output is checked for overlap with source, original QA, historical evidence, controller source, capacity record and capacity evidence before original `main()` can create it. TMP selection inspects the configured path without `gettempdir()` write probes, rejects protected descendants and pins the chosen base around original `main()`. The inherited composer and native commands then use private runtime TMP. A late controller change after native cleanup now clears the public success flag and returns failure.

## Independent validation and resolved findings

The reviewer launched the twelve supplied Python test methods once, with an owned `review/tmp` base. Exit was **0**; elapsed wall time was **0.366047 seconds**. The command receipt and both capture files were created before launch. Exact argv, timestamps, TMPDIR override, exit, byte counts and output hashes are recorded in `python-controls-command.json`; stdout is empty and `python-controls-stderr.log` contains twelve passing test names and `OK`. Its SHA-256 is `211df1a7884e9659970520ddfee2fd9ea12eb6b1a44f34e992c8872e730f2102`. Test controls deny subprocess launch and use bound historical bytes or isolated modified copies.

Seven additional independent checks passed: default entry under process/TMP-operation denial; missing-flag/incomplete-execution refusals; protected output/TMP refusals without probes; complete inherited-method identity; private dependency bytes despite a changed external copied fixture; static full stage order; and complete protected-input preservation. See `review-controls.py`, `independent-controls-report.json`, `inputs-before.json` and `inputs-after.json`.

Three review findings were corrected before the final candidate: historical validation previously used TMP before path checks; a sequence test previously simulated successful native execution; and a late controller check could have left a success-true summary after wrapper failure. Final source uses in-memory historical parsing and probe-free native TMP selection, static order/inheritance controls without `execute()`, and explicit summary invalidation on post-cleanup controller drift. The reviewed controls exercise those corrections. No remaining source-preparation blocker was found. Actual native behavior and adequate changed capacity remain unobserved and unqualified.
