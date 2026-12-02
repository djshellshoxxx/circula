# Independent PR148 actual-main qualification review

Reviewed 2026-12-01 Pacific / 2026-12-02 UTC through fresh connected GitHub
provider reads. This reviewer read the canonical coordinator PROTOCOL.md and
state.json first. Root's independent reconciliation task is active; the recorded
integration owner and local sync successor were not taken over. No GitHub,
product, claim, rerun, merge or release mutation was made by this reviewer.

## Exact source preservation

GitHub reports PR148 merged at `91905df494392680d8737fd53cf6c31423bc56c3`.
Its parents are prior main `28caef7b0db59a3133df044cb4b3ce21cc296bc9` and
source `69dc932c0f94a4c53c6416b717c76df876632d67`. Source and resulting-main
tree both equal `e63636ece6a3c63782aeba5f468d3d9bc7680a98`.

Source Core46674312058 is a pull_request run on the exact source, attempt1,
completed success. Seven applicable jobs succeeded; the conditional native
placeholder skipped as configured.

## Original push run, not the newer nightly

Actual-main **46679833367**, event **push**, exact main SHA above, attempt1,
completed success. All nine applicable jobs succeeded:
lint/vet/gofmt/govulncheck; Linux race; fuzz smoke; API/load; Windows;
reproducible build; release-target builds; macOS Intel race; browser.

The later successful run46743442967 is an event=schedule run on the same SHA.
It was identified separately and is not the basis for this original-main claim.

Original main Linux artifact15508805376 was downloaded and verified:
141449 bytes; SHA256
`fe7aff527a48d32724ba7bf0a4c4f82f07bea764037c2bfd59f26d9ac71990d2`.
Its original JSON record binds clean HEAD91905df (dirty=false), exit0, command
`go test -json -count=1 -race -timeout 30m ./...`.
It records **3399 named passes, six explicit skips, zero failures; 16 passing
packages plus two no-test packages**. Both real service parents
`TestSQLiteCheckpointWALTruncateFailurePreservesCommittedTrade` and
`TestSQLiteCheckpointWriteFailurePreservesCommittedTrade` passed.
The original ZIP is preserved locally at
`dec2-independent-provider/main-linux.zip`.

The original push Windows log executes
`go test -count=1 -timeout=20m ./...` and shows 16 passing packages plus two
no-test packages. The original macOS Intel log executes
`go test -race -count=1 -p 2 -timeout=45m ./...` and likewise shows 16 passing
packages plus two no-test packages. The browser log records **600 passed**.
These are provider execution records, not locally rerun tests.

## Conclusion and limits

PR148's ordinary integration and its original resulting-main native qualification
are complete. Canonical source checkpoints still saying those gates are pending
are stale. This reviewer does not own the integration task and has not edited
its record; root may preserve this independent receipt in its owned reconciliation
lane and propose stale-document corrections.

L9 remains PARTIAL: this deterministic writable-VFS final-truncate qualification
does not establish generic read/fsync/device/power-loss or uncertain-commit
durability. The separately owned local sync successor is not qualified by these
results. Six explicit skips, Windows non-race, bounded fuzz/load/repro/packaging,
manual screen-reader, formal external review, locale and substantive owner
decisions remain separate limits. No future module or held policy source was
inspected, executed or accepted.
