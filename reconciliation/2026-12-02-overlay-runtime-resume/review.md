# Independent temporary-role self-removal correction review

Reviewed 2026-12-02 UTC. **Approved bounded production correction and regression: no actionable source blocker in the inspected fix.** This follows the earlier source finding and approved test/repair plan; it does not imply branch completion, product publication, hosted CI, actual-main or current race qualification.

## Genuine assertion-level red

Independently read `nonrace-red.jsonl` and `nonrace-red-result.json`. The actual test `TestConditionalSelfRemovalWithTemporaryRecoveryRole` reaches the normal self-removal request with its current explicit read ETag and fails with **HTTP 412, want 200**, problem code `precondition-failed`. The raw stream contains one named failure and one terminal API package failure; the root's native completion receipt records exit 1, 148.709 seconds including cold compilation. This is functional regression evidence, unlike the earlier ENOSPC, compiler-killed and executor-loss attempts. It is **non-race**.

Original red log: 2,570 bytes, SHA-256 `5bb0886d653f67df8fa3fb7b7597d534d2bc363f70182b8a0ad6f387262316ca`. Ten dependency-download stderr lines precede the JSON events; no assertion outcome was inferred from those lines. Test execution itself takes approximately 0.04 seconds and the package reports 0.050 seconds; the 148.709-second command duration is not test-body duration.

## Final source and compatibility

The production diff changes only the membership snapshot selected for revision comparison in `DepartMember`. Conditional self/voluntary removal obtains `revisionTarget` from `tx.GetMember(netID, target.ID)` and compares the expected revision against that persisted record. It uses the same existing write transaction after authorization and before any membership, ledger, proposal, role, notice or audit mutation. Lookup errors stop the unit.

The effective `target` and `p.member` remain unchanged for every existing status, last-administrator, independence, balance/settlement, role-cleanup and audit operation. Administrator removal already has a persisted target and gains no read. Empty-revision legacy service/web commands also gain no read or behavior change. The fix therefore resolves persisted-versus-effective-role snapshot identity without changing recovery policy, authorization or tenant boundaries, and without removing the stale-write check. It matches the previously reviewed plan exactly.

The regression remains the approved normal-route fixture: founder plus Bob supply two persistent active administrators; Alice receives supported temporary authority rather than a persisted administrator role; effective access is asserted; Alice's ordinary token reads the current stored ETag and submits a genuinely bodyless self-removal request. Its original key is reused for an exact-body replay with a replay marker and a single action-audit increment. No validation, authentication or precondition is skipped. Broader existing stale-edit, wildcard and ordinary self-removal regressions remain intact.

| Inspected path | Exact Git blob | SHA-256 |
| --- | --- | --- |
| `internal/service/departure.go` | `0b5b7d120b62c6c820b6ee4ddf354112be98e576` | `bf2a5be3ef1ac5e47a3cec39df7de42bcdc0af0903348d447a94c98b049b9d09` |
| `internal/api/member_revision_test.go` | `0025d0152b2440f3e560329572bcf912aee78441` | `315f21693694a6f4eea1896d41cc4685d2b70dbce9c678fec72ceea1677a2309` |

At the initial corrected-source inspection, native Git hashes and independently calculated blob hashes matched these worktree bytes. The previous uncorrected departure blob was `abc8cc3020965528e6a112222625d2313b5bdbba`. The later strengthened regression source and its separate full rerun are recorded below; the production correction is unchanged.

## Execution boundary at review

The corrected non-race combined API/contract run is root-owned and has now completed. Independent final readback of `nonrace-green.jsonl` records **499 named passes, zero failures/skips, and both terminal package passes**: API 19.804 seconds and contract 4.680 seconds, including the new regression. The preserved `nonrace-green-exit.txt` records zero. Final green stream: 419,950 bytes, SHA-256 `60c8948e2c29b6c81a9f782dea32c708cbc990712ad5b479da14598cd86b8389`; six dependency-download stderr lines are retained separately from the parsed JSON events. This supersedes the earlier partial observation of only the API package result. The earlier service build/capacity failures remain preserved historical limits; no current full-service/race, hosted, browser or native Windows/macOS qualification is inferred.

No tests or builds were executed by this reviewer. No product, Git ref/config or other worker's file was mutated; only this evidence-review note was written. Remote main/source state, global coordinator authority, the Windows-local successor and serialized publication/merge gates remain separately owned.

## Final stale-version control and exact-source rerun

Independently reviewed the five added lines against prior API test blob `0025d0152b2440f3e560329572bcf912aee78441`. The same effective-role fixture first sends a distinct ordinary request/key with the syntactically strong quoted ETag `"outdated-membership"`, requires HTTP 412 `precondition-failed`, and confirms no action audit increment. It then uses the original current read tag/key for successful departure and exactly-once replay. This is a meaningful endpoint negative control against accidentally bypassing the precondition; it does not independently add an intervening-write transaction race beyond the existing broader cases. **Added assertions approved; no source blocker.**

Final API-test blob: `f6371a739b3f438f2bb508ff119eacbc2d751b54`, 12,986 bytes, SHA-256 `ac046608f739dd3913fed9c41b69a62b4d83c59ffa3ca4cbb38aaa6dd389f62f`. Production departure remains exactly `0b5b7d120b62c6c820b6ee4ddf354112be98e576` / SHA-256 `bf2a5be3ef1ac5e47a3cec39df7de42bcdc0af0903348d447a94c98b049b9d09`.

The final exact-source **non-race** rerun is separate from the first 499-pass run on the older test blob. `final-nonrace-green.jsonl` is 419,685 bytes, SHA-256 `a64fc35881da7a60009907abc80e79b778391ae0277329ef87ba6021ee4c2e6c`. Every line parses as JSON; independent terminal-event counting confirms **499 named passes, zero failures/skips, two terminal package passes** (API 21.087 seconds; contract 4.229 seconds), including the strengthened recovery-role regression. `final-nonrace-green-exit.txt` records zero. The assertion additions are within the same test, so the unchanged named-event count is expected; the two complete runs must not be summed as additional distinct coverage.

This final readback supports the bounded correction on the strengthened test source. It adds no current race, full-service, hosted, browser/device, Windows/macOS or actual-main qualification. Cache export was not saved according to the root's capacity receipt; this review makes no durable-cache claim. Earlier resource failures remain preserved rather than relabeled as assertion failures or passes.

## Complete patch and current-main composition readback

**Bounded content-composition proof approved.** Independently inspected the existing native tree objects and verification index without running a merge, writing an index/ref or executing tests/builds.

- `complete-candidate.patch` equals the complete native binary diff from remote API baseline `005d7585750314887b972e33d85b017d43dc5f2a` to prepared tree `a62cc674452f8de96bd8d1c25522783a580340aa`: seven paths, 210 insertions/four deletions, 16,067 bytes, SHA-256 `738476c500b2e27b78633e99d537811bb35ae4864a2457790f0d51bbb1c1e134`. All seven final worktree blobs match that candidate tree. This complete patch supersedes the partial repair artifacts for application to baseline005d.
- `overlay-repair.patch` separately equals the native diff from regression tree `fc6d1ef9ee178522d0819bed551aa4f0a02e027b` to candidate tree `a62cc674`: exactly the API regression and departure correction, 1,934 bytes, SHA-256 `70a0f075d4986cee80dc45c1b9b4bd81cdcd654405aaf750ad9df9635a55fcd6`. It is not the complete patch for the remote baseline.
- Observed current-main object `c00bcb71084e609853132f874939711e6b8fca15` has tree `7f69e71ec49d936e31c9f9d438496d3ebb131e99` and descends from main base `91905df494392680d8737fd53cf6c31423bc56c3`. Its four changed paths are disjoint from the entire API candidate delta.
- Existing composed tree `fdfdf5dde9bf11d4b4944231f2e0519ff330727c` preserves all seven repair-path blobs and all four current-main style blobs exactly, as tabulated below. Further checking confirms **all thirty candidate paths changed since main91905**, including pre-existing API-branch work, retain their candidate blobs; the complete composition changes thirty-four paths since main91905. The eleven requested blob checks are therefore not a claim that the whole integration contains only eleven changed files.
- The composition verification index has no unresolved stages and the native composed diff passes whitespace/error checking. The initially refused reused-index attempt is not successful composition evidence; this readback qualifies only the existing final object and empty-conflict index state. It does not independently rerun the root's index-only merge command or inspect live remote liveness.

| Preserved path | Exact composed Git blob |
| --- | --- |
| `docs/TRACEABILITY.md` | `07a4588992e14e3ddc3eb95aa0db0f1c517b2de2` |
| `docs/api/openapi.yaml` | `b5b11490fabcd9e7298aea904e30c1974df108ca` |
| `internal/api/member_revision_test.go` | `f6371a739b3f438f2bb508ff119eacbc2d751b54` |
| `internal/contract/contract_test.go` | `fe6d907ca005fdc18cd4db1248d4e7061a3db4b1` |
| `internal/service/departure.go` | `0b5b7d120b62c6c820b6ee4ddf354112be98e576` |
| `scripts/traceability/evidence.go` | `5a2c35c0c1850b4201aa1b8539b13d3b1fb957a4` |
| `scripts/traceability/git_environment_test.go` | `4b81cf840d15b8d2dd3d8e8b33686c38482d963d` |
| `README.md` | `1aee0d2c734206ae1ec03242a9ac28f246e855a1` |
| `internal/web/static/cdl-mark.svg` | `8b2dc2e2ae48bd667cf089bf8bd3155d8588dcdf` |
| `internal/web/static/style.css` | `90a799bbc06b4aed0225b61c397a341afb7013fe` |
| `internal/web/templates/base.html` | `2b4db064c09cc481b16ac9b6774d74ad97e591c8` |

This is content preservation, **not composition CI, a tested merge commit or a full-service terminal outcome**. The candidate's prior affected-package non-race proof does not qualify current-main or the composed tree. No hosted/current-main pass, global owner transfer, new retained binary/SDK archive or successful durable cache export is asserted. Source publication and any eventual execution/integration remain coordinator-owned.

## Additional completed native proof on unchanged candidate source

Independently parsed the completed original logs and read their zero exit markers. Rechecked all seven candidate worktree blobs against tree `a62cc674452f8de96bd8d1c25522783a580340aa`; they remain exact. `internal/api/helpers_test.go` also remains byte-identical to remote API baseline005d. No source edit intervened in this review.

- **Full service package, non-race:** `nonrace-service.jsonl`, 1,160,364 bytes, SHA-256 `52f675b80ea2a8237f7130efb492825209ccf8d08ee54e9315d00b177d33877f`. It records 1,287 named passes, three named skips, zero failures, and a terminal `internal/service` package pass in 87.257 seconds. Both JSON parsing and terminal-event counting are complete, not partial. The three skips remain `TestLoginTimingStatistical` (requires `CIRCULA_TIMING_TEST=1`), `TestLoadConcurrentTrades` (requires `CIRCULA_LOAD=1`), and `TestQA010CrashChild` (child helper of `TestQA010CrashDuringPosting`). They are not counted as passes or inferred opt-in qualification. The native exit marker records zero. This supersedes earlier full-service-pending statements **for non-race qualification only**; the preceding failed race/capacity attempts remain historical failures.
- **Focused membership race:** `focused-race.jsonl`, 31,247 bytes, SHA-256 `f5fb448786c7e3eb82e16580e556a5f1fadbc38926991517a006533859f5f3e3`. It records 37 named parent/subtest passes, zero failures/skips, one terminal `command-line-arguments` package pass in 41.645 seconds and a zero exit marker. All seven membership regression parent functions have explicit pass events, including the strengthened temporary-role case, explicit/wildcard intervening edits, status-change races, replay and ordinary self-departure controls. The named-file compilation uses the actual unchanged helpers and reviewed membership test file with the real production API/service/SQLite imports. This is a **focused race run**, not the whole API package, service package or project race suite; receipt commands must preserve that named-file scope.
- **Native binary metadata:** the now-completed `build-exit.txt` records zero; empty `build.log` alone is not an exit witness. Independently read the metadata and hashed the actual executable at review time: 26,141,724 bytes, SHA-256 `5676b5e480b2359bd182a20da479f491e6f45beff85259a58a3319edbf33f291`, matching `build-sha256.txt`. `build-stamp.txt` identifies Go 1.26.11, the expected Circula command/module, Linux amd64, enabled Git stamping, local fixture revision `b800dd1516185c08351d1d1fc30bf9ab1a4d7f22` and `vcs.modified=true`. That correctly describes the local fixture HEAD plus uncommitted prepared edits; it is not a new candidate commit or exact-clean-head build claim. This observation does not promise permanent executable retention, archive a binary, or create a release.

**Bounded source and native evidence review approved; no actionable blocker in this correction.** Whole-project runtime, full API/service race, composed-tree execution, required hosted gates, actual-main/platform/browser/manual/external acceptance and serialized product publication remain separately open. The unsaved cache export and reclaimed earlier reproducible files are not promoted into durable artifacts. Reviewer performed only source/log/metadata reads and this note update, with no builds, tests or product/ref/config mutations.
