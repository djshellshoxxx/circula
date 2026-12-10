# Independent final capsule review

Review claim: `b10533f9a8b27c21bfaa5db7a7a4e9bf5e13c394`; no integration authority.

## Result

No artifact blocker found. The two capsules preserve the approved four-path proposal, historical interruptions, original RED, successful focused native receipts, and bounded handoff without adding SDK/cache/binary/database/private-capture payloads. This review is external to the immutable capsules. It does not authorize modifying separately owned PR156, releasing a foreign/global task, merging, activating policy/modules, or claiming formal/current-main/full-suite qualification.

## Archive and manifest verification

| Capsule | Bytes | SHA-256 | Payload + manifest |
|---|---:|---|---:|
| code-evidence.tar.gz | 83,173 | `eac8bdec01d6faf5c96e5d2c94475a1e865edea481368698c1f6b990a7b828f8` | 35 + 1 = 36 |
| native-evidence.tar.gz | 336,665 | `de00c390d0ed6fbc18c6a6fbb695bdf54bd50b0c42c4f33d3879692b0b8140d5` | 39 + 1 = 40 |

Independently matched outer lengths/hashes/counts to `/home/agent/circula-dec10/components.json`. That file is beside the capsule directory, as specified by `build-capsules.py`; it is not an archive member.

All 76 members are regular files, with unique safe relative names, no absolute path, `..` traversal, backslash, symlink, hardlink, or special-file entry. Each archive's manifest contains exactly its payload name set. Recomputed all 74 payload lengths and SHA-256 values and matched every manifest entry. Compared every payload byte to its corresponding local approved source/evidence/launcher/review/document/metadata file; all match. No extraction or archive modification was needed.

All payloads decode as text. Inventory/content checks found no SDK distribution, module/build cache, `.git` objects or credentials, executable/test binary, SQLite/database file, packet capture, private-key block, GitHub-token pattern, or OpenAI-key pattern. Native streams are the audited synthetic tests/buildinfo/command receipts; source maps contain names and digests, not database contents. Public GitHub PR metadata has repository `private:false` flags and no credential-named values. No private session/raw-state capture is included. These are content/inventory checks of this exact payload, not a claim of a universal secret scanner.

## Patch and complete-tree binding

The included `evidence/repair.patch` is exactly 7,392 bytes with SHA-256 `c992da0109c524333b6dacd5278fbc30ed2a29cdbdd299ce28b6e860e2139a2c`. Its four paths are exactly:

- internal/service/password.go
- internal/service/recovery.go
- internal/service/cir_fnd_03_auth_test.go
- internal/service/cir_fnd_03_expiry_race_test.go

Independently parsed and applied every unified-diff hunk in Python memory to read-only baseline HEAD blobs, checking all context/deletion lines and hunk counts. All four resulting postimages equal the capsule's source bytes and frozen qualification files. No Git index, checkout, or source was changed, and no application test was executed.

`proposal.json` and `tree-binding.json` agree on base `3dee91a30f430ebc8b550fc234e3bcef2285da5d`, GREEN tree `e3082e4a1b1977ece1a0ab693f67245f50b932db`, and the same four proposal paths. The tree-binding proof records RED tree `76ef86481ffd6e8fc091110f007faf2c20335238` and preservation of the real HEAD/index.

Independently inspected the complete Git trees using read-only object queries, recomputed the two root tree object IDs, and computed every GREEN blob object ID directly from current file bytes. The complete GREEN tree's 2,248 paths bind exactly to frozen qualification source, not just the four packaged postimages. Base has 2,247 paths; base-to-GREEN changes exactly the four proposal paths. RED and GREEN have identical path sets and differ only in password.go/recovery.go; those RED production blobs equal baseline HEAD. All other RED/GREEN blobs, including both regression tests, match.

The real qualification HEAD/index hashes still match preflight (`369d6121…` and `57e098a1…` respectively); original read-only checkout remains clean. The archive's claim that root previously performed strict native Git reverse/forward application is preserved as its receipt; this reviewer independently establishes baseline-to-postimage correctness through the memory-only hunk check and full object binding above.

## Scope and ownership handoff

Read the exact packaged README.md and HANDOFF.md. They identify the proposal as isolated, unapplied, unmerged, unenabled, and undeployed; retain separate ownership of PR156/global integration; and require existing source/integration owner reconciliation, fresh exact-source guards, published-combination checks, formal/protection gates, and ordinary qualified integration. They distinguish actual focused native Linux results from current main/PR CI, practical's larger composition, historical failures, unrelated stale listing preparation, and unresolved owner/policy/module holds. They explicitly avoid turning modeled Argon work into a timing/privacy claim or 13 sampled tables into whole-database invariance.

The exact native payload still includes the original meaningful RED, the JSON-reader interruption's original failed summary, the unstamped worktree provenance rejection, successful stamped normal/race and preservation receipts, and separate prelaunch syntax explanation. Capsule snapshots are explicitly subordinate to later standalone handoff/state; the final artifact review is intentionally external, avoiding recursive capsule mutation.

`release-plan.json` proposes changing only `CORE-CIRFND03-independent-review-20261210`, owner `circula-dec10-independent-root`, claim `b10533f9a8b27c21bfaa5db7a7a4e9bf5e13c394`, to released/workers_finished=true. Its scope/acceptance/result/next fields remain limited to this independent lane, with no product refs/PR mutation or integration authority. It explicitly states foreign-byte preservation. This review verifies the plan's scope only; it does not perform release or establish an external state mutation. README/HANDOFF retain the global ACTIVE/workers_finished=false and task-enabled/schedule-unchanged constraints.

Review actions were filesystem/archive reads, Python standard-library validation, local Git object/status reads, and writing only this external review. No Go/native/application test, source/runner edit, archive rebuild, remote mutation, or publication was performed.
