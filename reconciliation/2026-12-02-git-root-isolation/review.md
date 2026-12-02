# Explicit Git-root environment isolation review

Baseline: local preserved `b800dd1516185c08351d1d1fc30bf9ab1a4d7f22` in the isolated
`circula-api-bodyless-20261202` worktree. Scope: `scripts/traceability/evidence.go`
and new `scripts/traceability/git_environment_test.go` only. No API/service/storage
or shared refs changed by this repair or by this reviewer.

**No actionable source blocker found in the bounded tooling repair.** Reviewed
implementation blob `5a2c35c0c1850b4201aa1b8539b13d3b1fb957a4` and regression blob
`4b81cf840d15b8d2dd3d8e8b33686c38482d963d`.

## Correctness, portability and safety

The defect is real: setting a subprocess directory does not override inherited
Git repository selectors. Fixture operations can therefore stage or configure the
wrong repository. The repair uses Git's own supported repository-local environment
inventory instead of a guessed selector list, removes those names case-insensitively,
and supplies an explicit environment to the target Git command. It preserves
unrelated environment such as PATH, HOME and global Git controls. The explicit
nonnil environment avoids falling back to full inheritance if filtering leaves
no entries. It avoids shell interpolation and changes no process-global variables.
A failure obtaining the inventory returns before the requested potentially
mutating command, so the repair fails closed.

The inventory command is read-only and its output is repository-independent; it
need not resolve the intended repository before learning which selectors to
remove. Native inventory inspection returned GIT_DIR, GIT_WORK_TREE, GIT_COMMON_DIR,
GIT_INDEX_FILE, object/alternate selectors and repository-local config overrides,
matching the intended narrow boundary. Git then discovers the repository from the
explicit directory, including linked-worktree pointer files. Case folding is
appropriate for Windows environment-name matching and conservatively removes
case variants on Unix. Git availability is already a requirement of this helper.
Two Git processes per helper call is a small bounded overhead and avoids stale
cached environment decisions. No new dependency or loader architecture is added.

The repair sanitizes the helper's Git children only. It does not clear the caller's
explicit GIT_DIR/GIT_WORK_TREE binding, disable VCS stamping or change the existing
Go subprocess environment. Full Go-worktree binding/metadata remains a separate
caller responsibility and is not claimed solved by this helper.

## Regression and observed evidence

The regression safely creates both target and decoy as temporary repositories.
Fixture commands clear inherited Git selectors; only the gitOutput calls receive
explicit decoy selector values. The test requires the target tracked path and
identity and byte-for-byte unchanged decoy configuration/index. Staging an extra
decoy untracked file ensures the index assertion detects redirected writes.
No real checkout is used as the negative-control decoy. Existing test helpers are
reused without function-name collision or parallel environment mutation.

The initial red JSONL was independently inspected: 2,423 bytes, SHA256
`78817ebf03420944184b06b3a7865438a747fd70c614f329d02de73cf4222d25`.
It contains the regression and package failure and explicit empty-target-index,
decoy-config-changed and decoy-index-changed diagnostics. The target-identity
assertion was added afterward; its failure is not retroactively attributed to
this original red run.

The inspected green JSONL was 31,444 bytes, SHA256
`5ad7c8e2484f3fea9ed52e389f58f71ee748c6d954ab573783b2d7155a8ce334`.
It contains terminal passes for the traceability and SBOM packages and the new
regression, with no terminal fail/skip events. A minor final implementation change
allocates cmd.Env explicitly before filtering; root must bind the final exact
source to its execution receipt rather than infer that this earlier log covers a
later edit. Source review approves that defensive allocation.

Whitespace check was clean. No reviewer builds/tests, product edits, index/ref
mutations or remote writes were performed. This is bounded source/evidence review,
not product publication, global integration-owner transfer, hosted CI, current-main
qualification or merge authority. Preserve the prior wrong-repository incident and
its reconciliation separately; this repair does not erase historical provenance.

## Final exact-source run and preparation receipt

The root completed a fresh compiled/race test binary from the final reviewed
`5a2c35c0` source and executed it with disposable decoy repository bindings. The
independently inspected `final-bound-decoy.jsonl` is 25,232 bytes, SHA256
`49b02d82472ebb34d7b0cd0eb164eaddd7c10b70c4a40a7b7ee65bc95e678037`.
It has 26 named passes, zero failures/skips, and a terminal traceability-package
pass, including the new explicit-root regression and all existing evidence tests.
This exact-final run supersedes the earlier provenance caveat for the minor
explicit-empty-environment allocation. The earlier two-package green remains
historical evidence for its original source only.

The actual `decoy-receipt.json` is 734 bytes, SHA256
`ca3943ff7d74ab2eb438fbe30d4011c68702d7c718db7e8f5835ac927b65d22c`.
It records compile_exit=0, runtime_exit=0 and the framed test2json invocation.
Both decoy config and index SHA256s are exactly equal before/after; unchanged=true.
The root supplies the binary's exact-source compile provenance; the reviewer
inspected complete terminal framing and the receipt without rerunning execution.

Final matrix freshness log says docs/TRACEABILITY.md is up to date (49 bytes,
SHA256 `e97f9ec7fb6cd29883fc7d281fe86ca51e737dbb739ebf99d5391858a823d72f`).
Whole-core vet exit 0 is a root tool receipt; its empty standard log is not by
itself independent exit-status proof.

Final candidate tree `25a2e8b99a24ca4903400ada9d93dd288edf1d33` contains exactly
both reviewed final blobs. Its complete native binary diff from local preserved
`b800dd1516185c08351d1d1fc30bf9ab1a4d7f22` matches repair.patch byte-for-byte:
3,873 bytes, SHA256
`e1d6598f044983b9fdc9ec79361c79f49f7a5c82968c93cea9d56a9e14c3c73b`,
two files, 93 insertions, zero deletions. No API or other source changes are present
in this tooling patch. Final whitespace check is clean.

**Final bounded source/evidence approval: no actionable blocker.** This remains
isolated preparation for the owning coordinator, without product publication,
merge authority or hosted/current-main/native-platform qualification. No builds,
tests, product/index/ref mutations or remote writes were performed by this reviewer.
