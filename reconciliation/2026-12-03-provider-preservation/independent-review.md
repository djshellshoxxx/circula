# Independent provider and confirmation-preservation review

Reviewed December 3 UTC / December 2 Pacific. **Approved for bounded evidence preservation and the inspected seven-path markup proposal at the pinned bases. This is not integration readiness, formal PR151 approval or authority to publish/merge product changes.** Only this review file was written; no builds, Go/browser tests, product/index/ref/config mutations or new provider requests were performed by this reviewer.

## Original Linux artifacts

Both original ZIP sizes/SHA-256 values, CRCs and exact two entries were verified. Extracted JSON and Markdown match the original ZIP bytes. Terminal keys are unique; named and package outcomes remain separate.

| Artifact | Named pass / fail / skip | Package pass / fail / skip | Recorded clean checkout |
| --- | --- | --- | --- |
| PR149 artifact15685603951 | 3,527 / 0 / 6 | 16 / 0 / 2 | `d0877625aac3fb9bba99a3dcf7dd510dcd5f1e6e` |
| Historical PR151 artifact15695488399 | 3,763 / 0 / 6 | 17 / 0 / 2 | `965a250d977b56bf768e453fc6bade8ebef9ff6a` |

PR149 ZIP: 143,705 bytes, SHA-256 `7947266ab3ded3c4d7124268fad90174246159594e0dafae25b15893fa501958`. Source digest `4ac4c0e3dc8413d70662fd6a28f9a59b7196243e24da1250da2066e7e253417e`.

Historical PR151 ZIP: 148,941 bytes, SHA-256 `827818146615e8ea561c0bb5102f8dacbac65a56d8a06c3d11c0cf5245bc430d`. Source digest `aaea830fb5d0c09f165c02e2df25b148b86e800235851da25c7def388df165af`.

Both record `go test -json -count=1 -race -timeout 30m ./...`, `dirty=false`, exit zero. Both retain six named skips: foreign-owned backup-parent, backup-worklease child, restore-swap child, concurrent-load opt-in, login-timing opt-in and QA010 child. The separate package skips are `storetest` and `testutil`. PR151 adds `internal/pwlist`, so its package census is nineteen rather than eighteen. These are parent/subtest event counts, not summed distinct coverage across runs.

The root's retained provider commit objects bind d087 to PR149 source `9f4062b32abe9431a7361a67b468bd556f1e58bd`/tree `2603b728453591f78be8b1f455b4a362659db02a`, and 965a to historical PR151 source `0cb1a591381f04f1491bb45d0f212a3413b80533`/tree `b457efc96357ca13dd07b408f7912d5ee5851011`, with ordered main/source parents. These serialized bindings were reviewed; the complete source digests were not independently recomputed. Provider logs/platform results and live statuses were root-reviewed, not rerun by this reviewer. PR149's lint failure remains a failure. No artifact result transfers from149 to151, from0cb to later151 heads, or to actual main.

## Exact content composition

The original eleven-path patch SHA-256 is `54148c156d0f0e13b1cdf4326cde283cfb0541cc7cc93ff12cdc88b867389c8c`. Its scoped seven-path extraction is exact: 28,208 bytes, SHA-256 `67ce466978a605c9e2c6c4e0a4443383fd35c93faf4d74b6acc0f558a2ae2655`.

Independently checked the script, captured source data, existing disposable Git objects and resulting files. Both source-tree responses are nontruncated, with unique leaf paths; all reconstructed base modes/types/blob IDs match the captured complete trees. All four existing file contents match their base blobs; all seven proposed blobs match both preserved source files and native Git objects. Exactly the seven specified paths differ. All other leaf modes/blob IDs, including all documentation, remain identical. Reverse application restored the four temporary originals and removed the three new temporary files. The seven old path/mode states are identical across the two pinned bases.

| Frozen base | Base leaves | Proposed content tree | Proposed leaves |
| --- | --- | --- | --- |
| Historical0cb / `b457efc96357ca13dd07b408f7912d5ee5851011` | 2,187 | `5dfd9e344520488e7778f429849b591f1add3126` | 2,190 |
| Frozen1f69 / `2dd228e43ee4326ccdd8af1206f9cc1ed15d0335` | 2,199 | `f25e49f64c602fc87eeaf70f44a55bfe4c82e435` | 2,202 |

This is disposable content/index composition. The script populates and patches temporary files in a disposable repository; it is not a pure cached-only application or a complete source checkout. Unchanged blobs can remain unavailable locally under `--missing-ok`; their advertised identities are preserved, not semantically reviewed. No product worktree, commit or ref is changed. No runtime qualification follows from clean application.

## Narrow behavior review and required gates

Only two production templates change. Static inspection finds no actionable template behavior blocker: field names/values, unchecked consent, CSRF/hidden version/next fields, escaping and handlers remain intact. Fragment IDs move from wrappers onto the actual checkboxes; explicit labels and conditional invalid/error-description associations match those controls. Five test files add or strengthen refused-request state, CSRF, stale-version, balance/blocker and keyboard-correction coverage. Those are test intentions, not executed results on either proposed tree.

Before integration, the owning worker must:

1. Recheck its actual latest head and exact seven baseline modes/blobs. PR151 advanced again to `33f7c580a8886706c8ac3cc5e51579424f8e28a2` during review; neither frozen composition is a proof against that head. Refresh/recompose through the existing owner rather than applying stale assumptions or replacing concurrent work.
2. Reconcile current HANDOFF/TODO/QA prose and regenerate/check traceability at the actual composed candidate. Excluding four stale documentation edits preserves newer151 documents, but does not establish inventory freshness for the added citations. This check was not run.
3. Execute the real HTTP/race/browser regressions and required exact-head CI on that owned combination. Neither compilation nor a browser/Go run of the seven-path successor occurred in this lane. Existing151 helper/auth/policy changes and new test compatibility remain qualification gates.
4. Separately validate broad151 source, decision provenance and vulnerability-gate changes. Observed DEC006/GOV022 claims, ancestry preservation and successful historical Linux artifacts are not owner policy approvals or blanket security acceptance.

The final README/receipt appropriately separate historical artifacts, moving provider heads and unexecuted proposals. No whole-Core, current-main, cross-platform successor or manual/external acceptance is granted. Global integration/source ownership and the Windows-local L9 successor remain separately held; only the root's scoped evidence task may be released after durable preservation.
