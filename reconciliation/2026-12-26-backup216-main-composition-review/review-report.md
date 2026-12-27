# Independent source composition review

Status: APPROVED_SOURCE_METADATA_ASSESSMENT_ONLY. This approves the bounded assessment and its stated limitations, not source adoption, merge readiness, functional compatibility, formal approval, or qualification of a combined product.

Reviewed the recorded protocol and claim first. Global source/integration ownership remains active, with workers unfinished; this reviewer has no adoption or integration authority. Only new `review-*` files in this task root were written. Python standard library was sufficient. Git use was limited to read-only `ls-tree`, `cat-file --batch-check`, and `merge-file -p --diff3`, with no lazy fetch. No Go, Node, SDK, browser, profile, format, compile, runtime, CI, formal, or protection execution occurred.

Pinned inputs are main `92e00eb4d805d62d62c84956b86c43b3b71a4350`, PR216 head `6e7c999b7c02ff4f3f85256b68235c8f923a921f`, actual comparison merge base `fa291037c5cbb1d76d8f19ba80466a812760d45c`, and unadopted candidate tree `801bffd8d25ba35a7e30454c21bdae743f8e6476`. Saved compare metadata reports diverged, head one ahead and 43 behind. The PR's displayed base `3ad8ff2db73f197b8e7e474d9a00635d1dd10e34` is independently consistent with the saved inventory; it is not substituted for the actual merge base.

| Reproduced property | Result |
| --- | --- |
| Complete, untruncated base API metadata | 2,696 blob leaves, 179 nested trees; reconstructed root `02d1b8845e4f4468284e7d0faaf03b05d0f5a6a8` |
| Complete, untruncated main API metadata | 2,711 blob leaves, 182 nested trees; reconstructed root `4257381893b828d1a0e14989bb2c81bd3ca9cfcd` |
| Candidate JSON and NUL native leafmap | Exact equality, 2,714 blob leaves, 179 nested trees; reconstructed root `801bffd8d25ba35a7e30454c21bdae743f8e6476` |
| Nested API tree hashes | All independently reconstructed and equal to recorded nested tree identities |
| Candidate versus actual base | 34 changed leaves: 16 modified, 18 added, no deletion |
| Main versus actual base | 29 changed leaves: 14 modified, 15 added, no deletion |
| Shared changed path | Only `docs/TRACEABILITY.md` |
| Other candidate changes | All 33 have exact main/base mode, type and blob equality, including absence for additions |
| Path structure | No duplicate metadata paths or leaf/prefix collision in any map or their union; all leaves ordinary blobs |
| Preservation math | 28 main-only changed leaves preserved; all 2,695 main leaves outside the candidate delta stay exact |
| Partial union with main TRACE retained | 2,729 leaves; independently reconstructed root `479486432b510561974c956a48d0ef79783bdd3a` matches the root's native proof |
| Native maps | Main, candidate and partial union match their independently constructed maps exactly |

The actual-base tree object is absent in the sparse native store: `ls-tree` returned exit 128, `fatal: not a tree object`. It was not imported or fetched. Its saved complete API leafmap and every nested tree hash still reconstruct the expected base root. Sparse blob coverage is explicitly limited: among 2,695 distinct blob identities across the three maps, 33 are present and 2,662 are missing. This is not a full checkout or full content import witness. The partial union retains main TRACE intentionally; it is not a final product merge tree.

Each exact retained TRACE body was independently hashed as a Git blob and matches its map: base `930a66572a4b4623be45b510329e2bc7964ee911`, main `a17cc1660840c8a16b7cbe5ac7cec20511698079`, candidate `a65b228659335db93a2d9468d586ec5ef050e7ec`. Repeating the saved native merge command reproduced its output byte for byte, exit 1 and empty stderr. Its single conflict region contains only the three alternative generated `Input: git HEAD` lines (main `14270aee`, base `8236f48e`, candidate `fa29103`). Other text merges without conflict markers. This does not establish generator freshness. The source/integration owner must regenerate and check TRACE once on the complete intended combination.

The frozen historical provenance witness binds source tree `5ab754376332c0ca38c0925766450594730c73a0` (2,703 paths) plus the recorded 22 payloads (11 modified, 11 added, 11 original preimages) to candidate `801b` (2,714 paths), retaining its sparse metadata limits. Its 59 saved command stream hashes match the no-suffix `.stdout`/`.stderr` files. The same-index `.stdout.raw` files follow a different retained order and are not interchangeable with that command list; the separate 118-stream current RAW inventory was checked as its expressly limited inventory, not reconstructed original command metadata. No historical commands or profiles were reexecuted or requalified. This nuance does not alter the current candidate leafmap/Merkle proof.

The current README's source identity, change-set, text-merge, preservation and limitation statements agree with the independent reproduction. The private input manifest's ten file sizes and SHA256 identities match current local inputs. Saved census metadata contains 264 unique branch names, pages 100/100/64/0 and 33 PR head/base records, pages 33/0. The saved delta records only coordinator movement and unchanged PR head/base identities. These are documentary consistency checks, not independent fresh API access or semantic classification of all branches. Prior qualification, environment versions, holds, protection status, and schedule state retain the root's documented provenance and original limits.

The root applied the suggested wording clarification, `No product source/ref/PR change`, which now agrees with the explicitly recorded coordinator movement. The current README has no source-math or scope blocker. Source disjointness does not qualify combined behavior; adoption, correct aid application, owner policy, full intended combination checks, normal guarded integration and actual-main qualification remain outside this review.

Reviewer harness attempts were corrected without changing product inputs: an initial assertion assumed the base tree existed natively; a conflict-region line count expected nine instead of seven; a historical stream check initially selected the differently ordered `.raw` suffix. The final scripts pass with these limitations and exact stream distinctions represented. Source inputs and all prior roots/RAW were preserved.

Reproduction: `python review-compose.py` reconstructs leafmaps, nested Git tree hashes, deltas, matrix and preservation math; `python review-native.py` repeats those checks and the bounded native metadata/text checks. Their final results and command RAW are retained locally. No original commit ancestry, full source content binding, full combined qualification, merge readiness, adoption, ownership transfer, or formal approval is claimed.
