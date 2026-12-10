# Independent historical GREEN continuation runtime audit

Claim `3cfe039f6b7ee3f1bc11718a9c3fd0609994af4b`; reviewer `/root/auth_review`.

## Result and scope

The actual captured GREEN-only continuation succeeds and its source, provenance, execution, privacy, and cleanup receipts are consistent. No runtime-evidence blocker was found. This establishes focused native Linux/amd64 qualification of the exact historical 32-path composition at HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`, GREEN tree `157e3aa490f6139feca354d86cbb48b8203d4454`.

It does not qualify current main, practical, separately owned PR156 or its repairs, an exact published combination, the full web/project suite, browser/device behavior, another operating system, or formal/integration/policy approval. Complete web test-package compilation is distinct from running the full package suite. The twenty named results include parent/group records; normal and race run the same twenty names, not forty distinct cases.

This is an audit of actual receipts. The reviewer executed no Go command, native build/test, application test, or controller. Only read-only filesystem/JSON/hash/Git-object inspection and this report write were performed.

## Actual execution inventory

Launch-receipt.json records one invocation through the reviewed wrapper, exit zero, elapsed 48.684 seconds, matching empty stdout/stderr hashes, preserved HOME, cleared Git selectors, official SDK path, reused caches, and the separately reviewed capacity-record SHA `d7851edc480f83c8ca98c874510c84d85c07052ce26e8ac028d86c674f8103f4`. The capacity record and wrapper bytes still match their reviewed hashes.

`native-evidence/PUBLIC-native-summary.json` has `success:true`, `qualification_kind:green-only-continuation`, and exactly 48 uniquely labeled completed commands. Independently matched every command stdout/stderr length and SHA-256 to the corresponding captured bytes; for validated test captures, used the published JSONL and its empty stderr receipt. All 48 exits are zero, with `cleanup.absent:true`, no timeout, and no TERM/KILL cleanup needed.

| Actual command | Recorded seconds | Result |
|---|---:|---|
| GREEN owned gofmt | 0.009 | exit 0; stdout/stderr empty |
| Complete web normal compile | 16.928 | exit 0 |
| Selected normal tests | 0.315 | same exact 20 names, all pass |
| Complete web race compile | 21.294 | exit 0 |
| Selected race tests | 5.168 | same exact 20 names, all pass |
| Web vet | 1.582 | exit 0 |

The command list composes RED and snapshots it, then composes GREEN. It contains no RED binary compilation or RED test execution. The historical accepted RED remains a separate prior result: twenty named records, thirteen pass/seven expected fail, four declared safe assertion occurrences, followed historically by failed GREEN compilation. It was validated from bound bytes, not rerun or relabeled successful.

## Independent selected-test and privacy checks

Decoded both actual GREEN test2json captures. Each has exactly the manifest's twenty unique run names and matching named terminal events, all pass, zero fail/skip, exactly one package pass, and the expected `github.com/djshellshoxxx/circula/internal/web` package on every event. Actual final events exactly equal the stored summary and standalone result receipts. The normal/race name sets are identical and each is invoked with `-test.count=1` and the frozen two-parent pattern.

The selection covers active and restored listing creation; suspended/departed direct GET and stale POST including malformed price; preserved edit GET/stale edit behavior; and the active frozen-form case. Passing parent records are included in twenty; they are not additional leaf scenarios.

Independently checked every decoded output line against successful Go test framing: only expected `=== RUN`, `--- PASS`, and final `PASS` lines appear. No undeclared diagnostic, rendered body, hidden form/CSRF value, failure assertion, panic, fatal error, race warning, no-tests marker, or build-failed text appears. Test stderr is empty. This matches the inherited strict publication/privacy contract; unexpected private raw captures were not read.

The output directory contains exactly 105 ordinary nonsymlink files, all matching `PUBLIC-[A-Za-z0-9-]+.(json|jsonl|log)`. There is no private raw-test capture or binary in that public directory.

## SDK and binary provenance

Actual go-env binds Go1.26.11, Linux/amd64 native host/target, CGO_ENABLED=1, correct absolute historical-checkout GOMOD, empty GOFLAGS, GOWORK=off, GOTOOLCHAIN=local, sum.golang.org, and the reviewed reused caches. The summary reports HOME preserved and denylist marker absent. Original runtime environment strips ambient Git selectors; compilation explicitly supplies the actual full-clone Git directory/worktree and `-buildvcs=true`.

Both actual buildinfo captures show:

- Compiler `go1.26.11`, package `github.com/djshellshoxxx/circula/internal/web.test`.
- Module version `v0.0.0-20261203124737-15733e653554+dirty`.
- Linux/amd64, CGO1, `vcs=git`, exact revision `15733e653554c9d189a1055d4699c44a05ab1b01`, time `2026-12-03T12:47:37Z`, and `vcs.modified=true`.
- Race build explicitly contains `-race=true`; normal build has no race flag.

The driver records normal binary size 31,585,228 bytes/SHA-256 `b1e7e9be7dd67ac845a1e7b4f45b913c19fd2e3682eea66f3af9f19707baef2b`, and race binary size 46,264,247 bytes/SHA-256 `4a7abd0fc5791cbb9d92ed353010e87b67bfbed2bdb9de21674ab96aa9a50fa4`. These are receipts from hashing actual binaries during execution; this reviewer did not rehash deleted binaries or rerun them.

## Complete source, frozen inputs, and Git checks

All four actual GREEN source snapshots (before, normal-compiled, race-compiled, after) contain exactly 2,251 identical file records, including kind/mode/length/SHA-256, with exact GREEN tree above. Independently recomputed current complete source metadata/bytes and matched every record. Independently computed each current blob's Git object ID and matched all 2,251 entries in the complete GREEN Git tree. Historical main snapshot has 2,241 files and main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`; read-only Git comparison confirms exactly 32 changed/added paths from that main tree to GREEN.

All six source snapshots retain exact historical HEAD and identical real `.git/HEAD`, index, and config receipts. Recomputed current lengths/hashes of those three metadata files and matched the initial main snapshot. Composition/snapshot staging used private indexes, while the real metadata stayed unchanged. The source remains the intended dirty historical GREEN postimage after qualification.

Both frozen tests' actual hashes match the source manifest: `internal/web/readonly_listing_create_test.go` and `internal/web/listing_validation_catalog_test.go`. Summary QA before/after maps are equal and independently match all current fourteen original QA files. Recomputed the entire protected-before.json maps: controller four files, original QA fourteen files, and accepted historical evidence eighty-seven files all retain exact names and hashes. The controller-before map equals the current four-file source map. Historical summary/RED JSONL hashes remain the pinned originals; no accepted artifact was replaced.

The new summary's `source_manifest_sha256`, accepted RED summary/stream SHA values, capacity-record SHA, and controller map match the independently reviewed immutable bindings. Final-bindings.json reports the same 48-command/all-groups-absent, exact protected counts, unchanged inputs, no RED rerun, GREEN tree, and empty remaining temporary-directory list; those material properties were independently rederived above rather than accepted solely from that file.

## Cleanup and remaining limits

The summary reports `private_runtime_removed:true`. Independently checked both recorded normal/race binary paths and their containing private runtime directory: all absent. The owned root temporary base is empty. Every command's process-group receipt reports absent; these are the runner's checks in its execution environment, not a substituted host PID-namespace probe. No automatic retry or further native execution occurred in this reviewed attempt.

Historical compiler-kill cause remains unknown; this success does not establish that earlier kills were OOM, reserve resources, or guarantee future runs. Current-main/practical moved beyond the historical base; these exact historical results cannot be transferred to a different composition without fresh source/provenance guards and required qualification. Artifact packaging/release ownership require their separate review. No source/controller/QA/accepted-evidence change was made by this reviewer.
