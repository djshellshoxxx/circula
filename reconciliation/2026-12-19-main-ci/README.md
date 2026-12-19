# Main CI and consolidation checkpoint

December 19, 2026 Pacific. Product baseline [3cd1b8867f91a1ccd04c6de137f24cd919dac09b](https://github.com/djshellshoxxx/circula/commit/3cd1b8867f91a1ccd04c6de137f24cd919dac09b) has tree `15ed5485d2253bb02998d03bfde3d94041744df7`. The isolated fixture repair is commit `4c56c5a83293bba321395b1256a6ed0cdc248b14`, tree `cb08b6159524fd03ed37cf423c2419de37230699`. The [patch](rollback-fixture.patch) is intended for the recorded integration owner's current candidate after checking the preimage. It is not on a product ref.

## Main CI blockers

| Gate | Exact-main evidence | Closure |
| --- | --- | --- |
| Native Windows | The same test fails in the push and scheduled runs. The pre-restore backup succeeds. The source database rename fails with a Windows sharing violation. The test owns a raw SQLite pool used by the seed snapshot and deferred until test return. The CLI closes its own inspection and backup connections before the rename. [Push job](https://github.com/djshellshoxxx/circula/actions/runs/50451422356/job/155680402811) · [Scheduled job](https://github.com/djshellshoxxx/circula/actions/runs/50468872037/job/155725086610) | Use the small fixture fix on the exact owned candidate, then run the focused test and the required native Windows suite. |
| Secret scan | Gitleaks v8.28.0 finishes its configuration controls, then flags `generic-api-key` at `cmd/circula/crypto_parity_real_test.go:17` and `internal/protocolcheck/crypto_parity_test.go:23`. The two test constants decode to the same 32 bytes and match fixture material in the Rust backup tests. The literal values are omitted. The later gofmt, vet, golangci-lint and govulncheck steps are skipped. [Push job](https://github.com/djshellshoxxx/circula/actions/runs/50451422356/job/155680402462) · [Scheduled job](https://github.com/djshellshoxxx/circula/actions/runs/50468872037/job/155725086770) | Preserve parity bytes and scanner coverage. Reconcile shared fixture representation with its owner and run the unchanged secret scan and later static gates. |

The fixture closes its pool immediately after `snapshotWith` returns, before checking the snapshot and close errors or invoking either CLI path. This preserves all existing assertions for sequence advancement, default refusal, explicit restore and equivocation. It changes one test file and no product or workflow behavior. The review independently inspected the source, the two baseline Windows logs and the actual Linux results. Formal review and patched native Windows execution remain pending.

## Executed locally

Fresh, isolated full source checkout on Linux amd64. Go 1.26.12 archive and binary matched the prior official checksums. `go mod download` and `go mod verify` passed. The workspace used its own module and build caches, `GOWORK=off`, `GOENV=off`, `GOTOOLCHAIN=local`, explicit `GIT_DIR` and `GIT_WORK_TREE`, and a verified checkout-local `GOMOD`. Execution used `GOPROXY=off`, `GOFLAGS='-buildvcs=true -p=2'`, `GOMAXPROCS=2` and `GORACE='halt_on_error=1 exitcode=66'`.

| Command or check | Result |
| --- | --- |
| `go test -count=1 -timeout=80s -v -run '^TestRollback(ExplicitDestFileAndUnsignedRestore\|ProtectionCLI\|BackupSchedulerIntegration)$' ./cmd/circula` | Exit 0. Exactly one test ran and passed, `TestRollbackExplicitDestFileAndUnsignedRestore`. |
| Same filter with `-race` and `-timeout=100s` | Exit 0. The same single test passed. |
| `go build -o <round>/circula ./cmd/circula` and `go version -m <round>/circula` | Both exit 0. The separate CLI build has the exact candidate VCS revision and `vcs.modified=false`. |
| `gofmt -l`, `git diff --check`, `git show --check` | Clean. |
| Apply patch to isolated index seeded from the baseline | `git apply --cached --check` and `git apply --cached` passed. `git write-tree` produced the exact candidate tree. |

The local commands were serialized. Admission floors were 1 GiB available workspace and 3.5 GiB host available memory. Sampling at 0.2 seconds used 512 MiB and 2 GiB abort floors during live children. The observed minimum was 14,664,110,080 workspace bytes and 8,531,038,208 host available bytes. This is targeted Linux execution and a separate build. Full-project, native Windows, browser, static security and formal acceptance on the repaired combination remain open. No standard E2E setup ran locally.

Patch SHA-256 `4290b7fff2def117036764587b295e8922c15e64764f82936b21e9a7f34b8ae0`. Private original command logs, the independently inspected test and build receipts, the clean source checkout, the SDK and the build caches remain under `/workspace/scratch/95ea9c3691cf/circula-ci-20261219.H7vhsg`. The original working checkout was left alone.

## Consolidation

- [#168](https://github.com/djshellshoxxx/circula/pull/168), [#175](https://github.com/djshellshoxxx/circula/pull/175) and [#176](https://github.com/djshellshoxxx/circula/pull/176) are already merged at `41bee41`, `76a72cf` and `0389e5b`. Scope includes owner-direction slices, app fixes and the current protocol/SDK conformance work. The Dec 15 proof profiles and integration package remain historical and require selective reconciliation on current main. [Prior checkpoint](https://github.com/djshellshoxxx/circula/blob/98def7f62e457145141584b7f5ec386b3bddd7a2/reconciliation/2026-12-15-cps-capacity-independent/README.md)
- [#178](https://github.com/djshellshoxxx/circula/pull/178) head `ccd8428c4c05ba37ad11fbe2a3059791fb9e111c` is preserved in actual main across its five changed paths. Three blob/mode pairs match exactly. The rollback test file is an exact prefix of the main copy, which adds the failing test above. Each original handoff line is preserved in order, with 31 lines added on main. A native three-tree merge calculation with the recorded base reports a conflict in HANDOFF.md. No open PR uses #178's head branch as its base. Its historical Code Review job failed to complete and supplies no formal approval. This is a redundant-closure candidate for the recorded coordinator after refreshing head and dependents. No closure or merge was made here.
- [#167](https://github.com/djshellshoxxx/circula/pull/167) head `4a1e58a8a421b297892bc59306d70876bfe79b16` diverges from main. Of 90 paths changed relative to its recorded base, 70 have equal blobs and modes, 15 differ and 5 are absent. The absent paths include the CPS-005 activity schema and reference and the CPS-013 audit hash schema, fixture and reference. The source owner should reconcile those semantics against the merged conformance implementation. Keep the PR open.
- #174 has overlapping work and unresolved uniqueness. #177 remains held. #179 is a draft roadmap. The five dependency PRs still need current-base qualification. #163 adoption and the older #107, #85 and #83 dispositions require provenance and ownership reconciliation.

The [branch census](inventory.json) covers all 209 observed heads in pages of 100, 100, 9 and 0. Against the Dec 15 inventory, it records 12 added names, no removed names and three changed existing heads. The coordinator SHA represents the pre-claim census. This is branch metadata coverage with targeted preservation proofs, not independent verification of all 29 inherited historical dispositions or their unavailable anchors. Open PRs stayed at 14. No product branch, PR update, closure, merge, CI trigger, activation or deployment was made this round.

## Handoff

The global integration record still says active and `workers_finished=false`. [Issue #157](https://github.com/djshellshoxxx/circula/issues/157) contains no owner release and the unpublished xSync work remains unreconciled. Main branch protection could not be read through the connector. Ownership and native qualification prevent ordinary integration now. Preserve current scopes and holds, including future-module activation, SEC-026 activation, unresolved policy provenance, the separate practical-mail work and #163 adoption. The recorded integration owner can use the exact test patch once, qualify it on native Windows, address the independent secret-scan blocker, and formally qualify the combined candidate before a serialized merge and separate actual-main checks.
