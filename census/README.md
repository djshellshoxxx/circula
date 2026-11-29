# Circula incremental branch receipt

Snapshot: 2026-11-29T07:38:41.971918+00:00. Repository: `djshellshoxxx/circula`.

Main: `fc34afbe96da80d4b03690e83037bc01ba4d619f`.

All 177 advertised branch heads are present and classified. This receipt found no unclassified newly introduced core implementation beyond the active integration candidates. It reuses unchanged historical dispositions; it does not claim project completion or requalify every historic branch.

| Disposition | Branches | Basis |
|---|---:|---|
| Exact ancestors of main | 82 | Direct commit ancestry, including main itself |
| Preserved in active PR candidates | 4 | #142 is an ancestor of #143; #141 is an ancestor of #140; both candidate heads included |
| Future-only HOLD | 44 | Existing hold classification; all 15 original module streams remain present |
| Policy/interface HOLD | 7 | Existing substantive holds unchanged |
| Historical disposition reused | 29 | Exact same branch tips as the 148-head Nov 20 census |
| Evidence/documentation only | 10 | New heads change only documentation/evidence paths |
| Coordinator metadata | 1 | Only PROTOCOL.md and state.json |
| Total | 177 | No current branch head left unclassified |

## Active source preservation

| PR | Exact head | Relationship |
|---|---|---|
| #143 | `aed9ee9d834e6e3a478e989199f5334178d7a316` | Contains #142 head `78e254f4f1b8283c124274e0a6a1ba2b82959a0f` |
| #140 | `97ddc61c932af288356b44464c68e226fa1c9d4e` | Contains #141 head `26777cb73460d44bf3c40981e04b0d688368b2e2` |

Root owns qualification and merge decisions. This receipt adds no CI or runtime claim.

## Incremental scope and remaining uncertainty

Compared with the existing 148-head census: 133 tips are unchanged, 15 advanced by ancestry, and 29 branch names are new. No historic names disappeared. Of the 15 advanced historical tips, 13 are future-held and 2 are now exact main ancestors. Held future source was neither reviewed nor executed.

The 29 reused historical dispositions comprise 23 recovered/superseded, 3 prior exact-no-op, 2 core-peer documentary/test alternatives, and 1 patch-equivalent history. Their unchanged SHAs are recorded individually in classification.json. They are not newly certified as semantically equivalent by this pass.

The historical report references local-only candidate `025ad9d3b23abd29c99dbe3ea376ff1622844313`, whose object is unavailable. Its ancestry is recorded as unknown. Published parent `d6843366dc06d723f8d9efe07242997c858a6b3f` is available and an exact main ancestor. Replaying the historical equivalence/no-op proofs would require recovering that candidate or reconstructing its original tree; it is not needed to classify today's unchanged tips.

Evidence-only branches contain archived reports rather than current product changes. Preserve their references and selectively carry useful evidence; do not wholesale merge stale HANDOFF/TODO/spec snapshots. The coordinator branch is retained for coordination rather than product integration.

## Held policy/interface branches

| Branch | Exact head |
|---|---|
| `audit/gov021-final-core-refresh-20261119` | `b8cb63bfc6d2a969d972f55937cdc2070d5eba34` |
| `audit/gov021-fixture-20261119` | `d922d4f880059f939aeca40cbcb77c60201ff0c7` |
| `audit/sec026-independent-20261119` | `45b596f12876e3f91c30b996457f7096e1fffe24` |
| `claude/aud4-f02-reviewer-reset-policy` | `af54887aa0cd63ba080e2944aa52a5b759b008ca` |
| `claude/gov-021-admin-recovery` | `0d480a5b348f3d385df0dc9c9a3e43a0b03a8332` |
| `claude/sec-026-abuse-signals` | `4d349c4d03bfb81760d471a2a7ef4ac4338d9c45` |
| `planning/future-cli-specs-20261110` | `8e2372c064258fb8c53554ae8f6b81957932e885` |

## Files and reuse

- remote-snapshot.json: exact remote names and SHAs from git ls-remote --heads origin.
- classification.json: complete 177-row record, counts, ancestry relationships, historical dispositions, and limits.
- Existing reference: docs/consolidation/evidence/branch-refresh-20261120.json; companion docs/consolidation/BRANCH_REFRESH_20261120.md.

No remote write, branch deletion, history rewrite, new audit branch, or new PR was performed. Persist useful receipt data in the existing coordinator state; future iterations can compare only changed/new tips against this snapshot.
