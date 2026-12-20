# Dependency composition source review

Source-only review complete; no dependency adoption, product ref, PR change, CI trigger or integration authority. Coordinator must never merge into main.

Pinned actual main `182e85be48125684be6547b01c29f5e36cbe0f7f` and unchanged PR heads: #170 `c36d2744202163f387240d8f55cef2c18f33a3ee`, #172 `e508d11a9e9bd31b26934a0341e8699442a3805e`, #173 `437350b9be3064133d5b5d438b590e2f5b67de4a`. Each API comparison reports common base `29a2a2714bf426e642245fa445b905baaa4a36a9`. All fifteen complete manifest/checksum/catalogue files are API-blob-bound and independently byte/hash reviewed; see [source-manifest](source-manifest.json). Main manifest and checksum bytes equal that base. This is not whole-branch semantic preservation proof.

The intended manifest edits are disjoint:

| Source | Module | Before | Intended |
|---|---|---|---|
| #170 | golang.org/x/crypto | v0.60.0 | v0.61.0 |
| #170 | golang.org/x/sys | v0.50.0 | v0.51.0 |
| #170 | golang.org/x/text | v0.44.0 | v0.45.0 |
| #172 | modernc.org/libc | v1.80.1 | v1.83.2 |
| #172 | modernc.org/memory | v1.12.1 | v1.13.2 |
| #173 | github.com/getkin/kin-openapi | v0.153.0 | v0.154.0 |

Native `git merge-file -p current base source` cleanly composes each source file individually with main (nine exits0). However, all six sequential three-PR snapshot orderings encounter textual conflicts in go.mod, go.sum and the catalogue; [composition](composition.json) and [individual diagnostics](merge-diagnostics.json) retain exact outcomes/output hashes. Adjacent edited hunks conflict despite distinct intended keys. These conflicted outputs are **diagnostics, not candidates**. They do not establish GitHub's current mergeability or the exact native commit merge tree.

Exact native commit retrieval was attempted once into a fresh separate `/home/agent/circula-dependency-graph-20261220/objects`, preserving existing source/refs. It exited128: the configured remote rejected the requested #173 SHA with `not our ref`. That is an unavailable local transport anchor, not proof that the GitHub source does not exist. Private stdout/stderr retained; no unchanged retry. Connected GitHub full-file reads succeeded. No surrogate commit history or native merge-tree qualification is claimed.

[Comparison/action map](comparison.json): base/main checksum file has78 lines. Applying the three supplied base-relative set deltas yields74 lines:48 untouched lines plus26 additions, with30 old lines removed. #170 adds/removes10/10, #172 10/10, #173 6/10. No changed checksum for the same module/version key and no cross-source conflicting edited keys was found. Preserve both archive and /go.mod rows. This supplied-text intent is **not** Go module resolution, tidy output, checksum authenticity, vulnerability or licence acceptance. Do not blindly concatenate or use this diagnostic set as an approved lockfile.

Current main's catalogue intro records adopted dual licensing; all three older source catalogues still say the product licence is undecided. An ordinary three-way merge preserves the newer intro; wholesale file copying would regress it. Preserve main's prose and regenerate the catalogue with the maintained script **after** resolving the actual combined Go graph. #173's lack of a kin-openapi catalogue row is not itself a missing update: this catalogue covers modules linked into the product binary, not every direct/test/tool requirement. New module-version licence files were not inspected in this scope; the PR catalogue rows are existing source claims, not newly verified licence compatibility.

Owner next action: choose the intended existing dependency candidate, compose all six manifest bumps and full checksum intent once, resolve adjacent hunks deliberately, run Go resolution/tidy/verification with the pinned runtime, regenerate licence inventory once preserving main's intro, then qualify exact combined source under current workflows/protocol/native/formal/protection gates. Separately green old-base PR checks cannot qualify that combination. Keep #169 closed/source retained under its prior complete preservation proof in #170; reopen/reconcile only if #170 drops that intent. #171 is disjoint workflow work, outside this review.

[Metadata](metadata.json) records each PR's sole Mergify queue-control comment and zero formal reviews; comments are advisory, not locks/approval. [Inventory](inventory.json):213 heads, full pages100+100+13+0, no names added/removed; only coordinator movement since preceding inventory.13 PRs before/after;29 inherited historical dispositions remain uncertain. Global owner remains active/workers_finished=false; issue157 two comments/no release, xSync unreconciled. Prior protection403 remains unknown/not retried. Quiet CI does not prove worker termination.

Python3.12.16 stdlib and bounded native Git only; no installation needed. No Go/module downloads/build/tests/Rust/Node/browser execution or readiness claim. Source-only Git conflict exits1 are expected diagnostics, not failed product tests. No closed qualification reruns, cleanup of prior artifacts, E2E, held activation or deployment. Preserve this root, its private fetch logs and separate fresh object directory, plus every prior source/cache/RAW root. The complete24-file QA041/timer aid remains unchanged at [the previous checkpoint](https://github.com/djshellshoxxx/circula/blob/5f779af4dfd57666a90ffbd33d72998d72bcc9f3/reconciliation/2026-12-20-composed-delivery/README.md); do not stack its superseded aids. Core unfinished; task stays enabled with unchanged schedule.
