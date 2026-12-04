# Independent first-attempt failure review

2026-12-04 UTC. Task `CORE-readonly-listing-create-20261203`, claim `25bf24aaef549863d00a43e7d873da1a3d8996d9`. **Attempt 1 did not reach semantic RED and supplies no test result. A materially changed, compile-only resource mitigation is reasonable for one separately reviewed retry; the cause and its resolution are unproved.** No source, QA, native, Go, control, browser or remote operation was performed by this reviewer. Only review reports were written.

## Observed failure and limits

Read all recorded command receipts, verified every public command stdout/stderr byte length and SHA-256, and inspected the 152-byte compile stderr. `PUBLIC-native-summary.json` SHA-256 is `f46d7517605baf0879fb2d0d6139a317b960617fcfa47548b8fa40e7965f65b2`. Compile stderr SHA-256 is `3a6eba024b5a2554aec1fbb7982fd31ae30303d4ba339d69bb9f523060423586`.

There are exactly 16 recorded commands. The first fifteen succeed; the last is complete web-package `go test -c -buildvcs=true -p 1 ... ./internal/web`, exit 1 after 73.911 seconds. The stderr identifies the web-package compiler and ends `compile: signal: killed`. No command has a timeout flag; the compile deadline was 900 seconds. The receipt does not identify who sent the killing signal or establish an OOM event. No parser, assertion, package-type error or test failure is reported.

The supplied postfailure capacity receipt contains `/proc/meminfo` with MemAvailable 1246244 kB (about 1.19 GiB), MemTotal 10206444 kB and zero swap. This is a postfailure sample, not compile peak usage or the compiler's effective cgroup budget. `/proc/self/cgroup` reports `0::/`; no cgroup limit/events or kernel OOM record is supplied. Low available memory makes resource pressure plausible, but **OOM is not proved**. The additional roughly 1.1 GiB sample mentioned by root was not present in this specific receipt when inspected.

## Execution boundary and cleanup

The successful RED composer receipt and source snapshot bind `b891ea4fed375f87c08261724b6ae14932540b80`. No command executes a test binary or `test2json`; no `tests`, `red_gate_passed`, binaries provenance, GREEN command, race command or vet command exists in the final summary. Thus the driver stopped before semantic RED; GREEN correctly remained unreachable. Expected failure names in the summary are configuration, not observations.

Independently compared all 2251 current checkout files, modes, lengths and hashes to `PUBLIC-source-red-before.json`: exact equality. Current real `.git/HEAD`, index and config match the main/red-before metadata snapshots. The frozen regression and catalogue therefore remain the reviewed RED sources. All 13 current original QA files exactly match both the driver's `qa_before` and `evidence/final-qa-snapshot.json`. The driver did not reach its normal end-of-run QA/source checks, so these independent postfailure checks supply that verification without inventing a successful terminal receipt.

Every recorded owned process group reports absent, with neither TERM nor KILL cleanup required. The private runtime path from the compile argv no longer exists, agreeing with `private_runtime_removed=true`. No focused-test private capture was created because no focused test ran. Public artifacts contain command outputs and source/manifest evidence only; no test stream was published.

## Bounded recovery recommendation

Preserve this failed attempt and original QA unchanged. A fresh full-object clone at the same committed main and the same exact source/test manifests can support one new serial qualification attempt. Limit changes to the compilation subprocess environment: `GOMAXPROCS=1`, `GOMEMLIMIT=384MiB`, `GOGC=50`, while preserving the runtime defaults, `-p 1`, source pins, tests, assertions, semantic RED gate, build provenance, privacy and deadlines. These settings target compiler concurrency and Go allocation/collection behavior; they do not provide a hard whole-process RSS cap or guarantee successful compilation.

The retry must start from main, establish the same RED, and earn the complete exact 20-name semantic RED before GREEN becomes reachable. Preserve original caches/checksum/native provenance behavior. Bind the changed driver and new report in a fresh package manifest/snapshot before invocation. Do not describe the first attempt as an application failure, a validated RED, or an OOM diagnosis. If the changed attempt also fails or times out, report that evidence and reassess capacity instead of weakening assertions or repeating an unchanged attempt.
