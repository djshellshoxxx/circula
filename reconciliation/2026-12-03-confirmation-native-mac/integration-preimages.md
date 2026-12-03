# Consolidated ten-path integration preimages

All ten exact preimage metadata checks match on the observed existing practical ref: seven mode/type/full-blob matches and three required absences. There are no unresolved path preimages. This is metadata applicability evidence only, not permission to integrate or qualification of a larger combined candidate.

Fresh connected GitHub GET observations ran 2026-12-03 19:08:40 UTC through 2026-12-03 19:09:13 UTC. Both refs were re-read after their immutable tree metadata and remained unchanged. Tree IDs below came from the canonical Git commit objects' tree fields; commit IDs were not treated as tree IDs.

| Ref | Fresh commit SHA | Canonical commit.tree SHA |
| --- | --- | --- |
| `main` | `15733e653554c9d189a1055d4699c44a05ab1b01` | `b0ab3d2a7c74dd771083ae2f57dffbf47e959028` |
| `nodata/practical-thompson-wl9snv` | `de2887a21769e83e6aa9fbca98e9deb8a8c3d831` | `aea33657413e3b23878afc7ae3a3a5ca282900b6` |

GitHub recursive tree metadata explicitly returned truncated:false for both trees (main:2375 entries; practical:2426 entries). Only the exact ten requested path records were selected, persisted and compared. Complete tree coverage establishes all three new-path absences; no broader implementation content was read.

Consolidated patch: complete-main-code.patch, 31483 bytes, SHA-256 `369c2923b0c416f03aaf27de1c4e50f46a9a0702d1b00c1e123e14d1a557d532`. Patch bytes/hash and all ten diff-header old-index prefixes/modes were independently checked against exact local immutable-main tree metadata, which matches fresh canonical GitHub main metadata. The patch's existing main-only result tree is `ea9e4140380d13ebc1757984b7476627cd5a6990`; it is not the result tree of applying to practical.

| Path | Main preimage mode/type/blob | Practical mode/type/blob | Result |
| --- | --- | --- | --- |
| `cmd/circula/password_denylist_test.go` | `100644` / `blob` / `27118d62013a710689dd8b3289c03a78e758b2e7` | `100644` / `blob` / `27118d62013a710689dd8b3289c03a78e758b2e7` | Exact match |
| `e2e/tests/csp-sweep.spec.js` | `100644` / `blob` / `e56a8e153b462b83fad47767703d5f78f579336d` | `100644` / `blob` / `e56a8e153b462b83fad47767703d5f78f579336d` | Exact match |
| `e2e/tests/leave-confirm-correction.spec.js` | absent | absent | Exact match |
| `e2e/tests/session-extend-csp.spec.js` | `100644` / `blob` / `a73f358ba99a6e95b6c6cca8e250af05e1109b6b` | `100644` / `blob` / `a73f358ba99a6e95b6c6cca8e250af05e1109b6b` | Exact match |
| `e2e/tests/terms-confirm-correction.spec.js` | absent | absent | Exact match |
| `internal/web/leave_confirmation_test.go` | absent | absent | Exact match |
| `internal/web/templates/leave.html` | `100644` / `blob` / `ac3478541ca6ff0f295d6087701ae454f95180df` | `100644` / `blob` / `ac3478541ca6ff0f295d6087701ae454f95180df` | Exact match |
| `internal/web/templates/terms.html` | `100644` / `blob` / `bf06f2e9665f17cae73fa37d5ffe837579028ff5` | `100644` / `blob` / `bf06f2e9665f17cae73fa37d5ffe837579028ff5` | Exact match |
| `internal/web/terms_next_test.go` | `100644` / `blob` / `a78dbf7e7126af11133438599ac4285edd2824b3` | `100644` / `blob` / `a78dbf7e7126af11133438599ac4285edd2824b3` | Exact match |
| `internal/web/terms_rules_leave_catalog_test.go` | `100644` / `blob` / `f95c44fad96ceddeb962f8d1042a1ca1b11c4500` | `100644` / `blob` / `f95c44fad96ceddeb962f8d1042a1ca1b11c4500` | Exact match |

No patch was applied; no source, real/private index, state, ref, branch, workflow or PR was changed. No runtime/build/test/CI execution occurred, and no larger practical prepared tree was built. Held implementation was neither semantically inspected nor activated. Existing separately recorded ownership and integration authority remain independent of this check.

The exact intended ref and strict preimages must be refreshed again when its owner performs integration. Any different mode, type, blob or required absence means stop, preserve that change and report unresolved; no overwrite or semantic-equivalence substitution is authorized. Apply the single consolidated ten-path patch once, without stacking older Windows/CSP/confirmation patches. The generated traceability document is separate and must be regenerated on the actual larger candidate.

Full selected metadata, exact GET URLs, timestamps, patch binding, coverage and limits are in integration-preimages.json. No metadata coverage gap was found within the ten-path scope; larger-tree combination and runtime qualification remain unperformed.

