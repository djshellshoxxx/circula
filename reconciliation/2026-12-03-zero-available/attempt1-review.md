# Attempt 1: independent native evidence review

Reviewed 2026-12-04 UTC. This is an artifact/receipt review; this reviewer ran no Go, formatter, browser, server, probe, or previous proof again, and changed no product or QA source.

## Outcome

The first hosted run establishes a genuine assertion-only RED against the old UI. It then correctly fails the formatting gate for the newly added regression test. It establishes no GREEN compile, GREEN test pass, race pass, vet pass, or overall qualification success. Retain the failure evidence and correct test whitespace without changing assertions or weakening the gate before a fresh qualification run.

## Provenance and original artifact

Read-only GitHub run and run-subresource responses independently confirm:

- Run [47232641650](https://github.com/djshellshoxxx/circula/actions/runs/47232641650), attempt 1, coordinator commit `8fe2bf5b00755080d53918f99dd68bd881c56961`, completed with conclusion `failure`.
- Job [144703444707](https://github.com/djshellshoxxx/circula/actions/runs/47232641650/job/144703444707), `zero-available-native`, failed its native qualification step; evidence upload succeeded.
- Artifact `15785234816`, `isolated-zero-available-native-evidence`, belongs to this run and head. Provider size is 485,621 bytes and digest is `sha256:fb7f866f03a2b26f92fa8238ae4c64a2f4009d77d7f684bb2f7f6bd99cef703a`.

The retained `attempt1-original.zip` independently matches that exact size/digest. ZIP CRC validation passes. All 71 members are unique, ordinary flat PUBLIC receipt names; every member's byte count/hash matches `attempt1-manifest.json` and its extracted `attempt1/` copy. No reconstruction or recompression is substituted for the original ZIP.

The QA manifest fetched at the actual coordinator commit pins the previously reviewed privacy-corrected adapter `97869b026b732b9602aa0e99371e8e9389e0a11d723697f73f3729aefcf1586e`, workflow `63462bd689ff10ea64906d53210c7224fc4475b39aed006f6408ada4f37a1758`, composer `a39446abc5d25afb5f929db2d9668ed3fa9235094100fba5dd153fa11099a034`, and source manifest `d3cbdb84444bb52eec6b32c984e6230a5bf235c57d3f6bfe9c00270d3e5877f3`. The native receipt records the same source-manifest hash.

## Actual compile and RED

The full `internal/web` test package compiled normally with exit 0 in 19.201 seconds. Build provenance records Go `go1.26.11`, native Linux/amd64, CGO enabled, package `github.com/djshellshoxxx/circula/internal/web.test`, exact VCS revision `15733e653554c9d189a1055d4699c44a05ab1b01`, and `vcs.modified=true`. The binary's recorded SHA-256 is `949edae9f7aaa6436d3f6f93d758e4d47096ed21fcb1c8b353d0e43773aa6be4`. This is compilation of the complete package, not execution of every existing test.

The exact focused regression ran through test2json with command exit 1 in 1.316 seconds. Independent inspection of the raw 10,140-byte JSONL stream (SHA-256 `91f7af197f0616a9a99ffa0223dec23fd9c15ee0a9ac3d22fd93f81ab6d8dbe6`) found all ten expected named run events, six passing nonzero subtests, exactly three failing zero subtests, and the expected failing parent/package:

| Subtest | Observed result |
|---|---|
| fresh-level-balance | PASS |
| positive-balance | PASS |
| negative-balance-with-credit | PASS |
| one-minor-unit-remaining | PASS |
| posted-to-limit | FAIL: expected missing wording |
| all-credit-reserved | FAIL: expected missing wording |
| posted-and-reserved-to-limit | FAIL: expected missing wording |
| reservation-with-credit-remaining | PASS |
| negative-available-after-limit-reduction | PASS |

Each failing zero subtest has exactly one assertion line at `zero_available_credit_test.go:91`: the expected visible wording is absent while the extracted value is `0.00 credits`. The marker appears exactly three times. No fixture, login, route, numeric-format, hidden/error-markup, account-invariance, panic, skip, race, or unrelated assertion failure appears. All 24 Output events consist only of normal RUN/PASS/FAIL framing, these three known assertion lines, and the package FAIL line. This supports `red_gate_passed=true` as an actual test outcome rather than a compile/setup failure relabeled RED.

## Source and composition boundaries

Main snapshot tree is `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`. RED composition reaches `bd0524e5b2f364294494482082cd87fbdc22776b` with the prior prepared base plus the new test. The before/after RED snapshots agree exactly in all 2,246 file entries, modes, sizes, SHA-256 values, Git status, and recorded real HEAD/index/config bytes/hashes. The frozen regression hash is `7ba333855e08489cbff68d9c42c1e1991c1d318de6c0a0bfdfac59b823a1b382`.

After the qualified RED, GREEN composition reaches the pinned `4d67abf804d2a7d6a217f378bc576b70976676ea`. Comparing RED and GREEN-before snapshots finds only the three intended production paths changed: `internal/web/format.go`, `internal/web/messages/en.json`, and `internal/web/templates/dashboard.html`. Their byte/hash values match the source-reviewed candidates; the test bytes/hash remain identical. Real HEAD/index/config hashes also agree at this boundary. These are sampled source boundaries, not a continuous monitor. There is no GREEN-after snapshot because execution stops at the next gate.

## Exact format failure and remaining work

`green-gofmt` runs `gofmt -l internal/web/format.go internal/web/zero_available_credit_test.go`. The formatter command itself exits 0, stderr is empty, and stdout is exactly the 43 bytes `internal/web/zero_available_credit_test.go` followed by newline. `format.go` is not listed. The adapter's literal-empty-output requirement therefore correctly fails with `owned Go sources are not gofmt clean`; summary success is false.

No GREEN compile/test, race compile/test, or vet command exists in the receipt. The recorded formatter command is read-only (`-l`), so no receipt claims that it repaired the source. The appropriate correction is formatter-only whitespace in the new test, followed by updated frozen test/patch/tree/QA hashes and a fresh serial native run with the same assertions and RED/GREEN gate. This review does not approve a new, unseen candidate or claim a local SDK/compiler is ready.

## Artifact privacy and cleanup

No PRIVATE capture, raw focused-test stdout/stderr file, database, or test binary is present among the 71 uploaded members. The focused command record exposes only byte counts/hashes plus `validated-focused-test-jsonl-published`; the published JSONL is the qualified expected RED above. Its Output events contain no rendered form, CSRF value, or session/body diagnostic. The concrete unexpected-login-output publication path identified during source review did not occur in this artifact.

All public command-stream byte counts and SHA-256 values were recalculated against the files and match their 32 command records. All 32 command records report process-group absence, with no timeout. The summary records inherited HOME/default cache/checksum settings, absent denylist test marker, and `private_runtime_removed=true`. These cleanup claims are receipt evidence at their recorded boundaries; no independent live runtime inspection is asserted.
