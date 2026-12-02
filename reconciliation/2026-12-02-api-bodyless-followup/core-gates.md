# Prepared API repair: broader native gates and fixture isolation

December 1 Pacific / December 2 UTC. Addendum to [the prepared repair](README.md), not a product publication or merge. Remote main91905 and API source005d remain unchanged; recorded integration ownership is not recovered from age. The prior 498-pass API/contract race proof is reused, not rerun.

Actual native checks on the unchanged prepared tree `b18733a1a1e4c33990f7e392ef83d54527e6f236`:

- Whole-core `go vet ./...`: exit0,10.018s.
- Whole-tree `make fmt-check`: exit0.
- Repository hygiene, including four migration-scanner unit tests: exit0.
- Workflow action-pin/permissions script: exit0.
- Initial `go test -p=1 -race -count=1 -json -timeout=5m ./scripts/traceability ./scripts/sbom`: exit1. SBOM passed seven named tests; traceability had22passes/3failures.

The tooling failures exposed an execution-environment mistake: exported GIT_DIR/GIT_WORK_TREE, needed for the outer build binding, were inherited by temporary-fixture Git commands. Their commands operated on the prepared worktree, creating detached local commit `b800dd1516185c08351d1d1fc30bf9ab1a4d7f22` (sole parent005d, exact prepared treeb187) and changing shared local Git identity to `Traceability Test` / `traceability@example.invalid`. No remote ref or product content changed. The local commit is preserved; no reset/history rewrite occurred. The prior local identity was not captured and no global identity is configured, so a restoration value must not be invented. **Do not create native commits using this fixture identity; reconcile the repository identity first.** Connected GitHub object publication does not use it.

Environment repair preserved all assertions/source. Compile the race test binary with explicit correct repository bindings, then execute fixtures without repository overrides:

```sh
# Verified SDK on PATH; same GOMAXPROCS=2 GOMEMLIMIT=768MiB GOGC=30.
go test -c -race -o /workspace/scratch/95ea9c3691cf/bodyless-core-gates-20261202/traceability.test ./scripts/traceability
env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE -u GIT_COMMON_DIR go tool test2json -t -p github.com/djshellshoxxx/circula/scripts/traceability /workspace/scratch/95ea9c3691cf/bodyless-core-gates-20261202/traceability.test -test.v=test2json -test.count=1 -test.timeout=5m
```

Compilation exit0; correctly framed runtime exit0,25namedpasses/0failures/0skips, package6.934s. A first env-cleared runtime also exited0, but ordinary `-test.v` allowed an intentional nested fixture failure to appear as a raw TestFail event despite package success; its original log is retained. The final `-test.v=test2json` run uses Go's framing to distinguish that output. Do not flatten the first log into a zero-failure count. No product fix is inferred from these environment/encoding corrections.

The full original logs, command/exit receipt and independent review accompany this report in the core-gates archive. Local worktree is now clean at preserved fixture commitb800/treeb187, rather than four dirty files over005d. The earlier patch still applies exactly to remote005d and its source tree is unchanged. Original unrelated dirty UI files and detached documentation proposal are untouched.

Only additive isolated verification task `API-prepared-core-gates-20261202` was claimed/released. Global owner/other records and five policy-held PRs remain unchanged. No new remote branches, PRs, readiness mutations or product merges. Full project runtime, golangci-lint/govulncheck, hosted exact-candidate gates, native Windows/macOS/browser/manual acceptance and actual-main qualification remain unclaimed. No future-module source inspected/executed. Next recorded coordinator must reconcile source/local ownership, apply the already prepared repair through the existing candidate and qualify the actual published combination. Preserve the earlier full census/historical uncertainty; this addendum refreshes only main/API/coordinator/open-PR metadata, not all180heads again.
