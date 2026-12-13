# Dashboard amount and debt-meter source preservation

2026-12-13 Pacific. This is a current-source comparison, not new runtime qualification.

The intended repair from [`codex/dashboard-amounts-meter-20261116`](https://github.com/djshellshoxxx/circula/tree/d53196cc6907f27222661246a7767bb0aa123a76) is covered/superseded in current main [`29a2a2714bf426e642245fa445b905baaa4a36a9`](https://github.com/djshellshoxxx/circula/tree/29a2a2714bf426e642245fa445b905baaa4a36a9). The branch is divergent with one branch-only commit and a complete three-path delta from merge base `bf33325d4ac77e979aa534f9c51281314b4f96ce`. Full source bodies were compared, preserving newer main work.

| Intended repair | Current main source |
|---|---|
| Inflect limit, reserved, available and awaiting amounts separately | Each uses its own minor-unit value through `amount`; main externalises the same two-string composition through `balance.amount` (`%[1]s %[2]s`). |
| Cap debt meter before multiplication | Exact 241-byte guarded clamp block retained, SHA-256 `627f748f3c81bc64da83d1709ac06acfe08dbb1b3f3d82610b03108381245bdd`. This is preservation of the scoped repair, not proof for every possible int64 input. |
| Render already-inflected card values | All four template fields retain this behavior without shared `Card.Unit`; main additionally has zero-available messaging and catalogued meter percentage. |
| Regression assertions | All four original amount strings and the same large-negative-balance/limit fixture retained. The original meter value assertion is strengthened to include ARIA label and percentage text. Main adds exact large-amount/percent-bearing-unit and 37% catalogue assertions. |

Published `source-evidence.json` (local `public-source-evidence.json`) records seven immutable Git blob identities, complete-body byte counts/SHA-256 and source URLs: the six branch/main blobs plus current English catalogue. Root and independent reviewer recomputed Git blob SHA-1 from full bodies. The six full fetched bodies are preserved in local `source-evidence.json`; the seventh full body is in local `catalogue-source.json`. See `result.json` and `independent-review.json` for comparisons and review bounds.

No product changes or new Go/runtime/browser/HTTP/device tests ran. Full production/test files differ; this is not whole-file equivalence, a full-int64 arithmetic proof, a security audit, a historical disposition event proof or recovery of unavailable anchors. Preserve the source ref; no PR closure or deletion is justified or performed by this review.

Live reconciliation: main and four PRs 163/107/85/83 unchanged; issue157 has the same two comments and no ownership release. Branch metadata paginated 100+96+0=196. This round did not independently reconstruct the preceding 196-head name/head snapshot for a complete delta comparison; earlier unchanged-name findings remain historical. This metadata does not establish all-branch semantic coverage. All 29 inherited historical disposition events remain uncertain; this is the third narrow current-source preservation review after departure pagination and secure JSON writing. Direct status-filtered Actions queries reported zero in-progress and zero queued runs (first page100,total_count0); this does not prove foreign workers ended.

Native admission remained unavailable at the inspected snapshot: host MemAvailable 3,540,340,736 bytes below the unchanged 3.5GiB pre-child floor (3,758,096,384 bytes); root free 1,379,332,096 bytes and RAM filesystem free 3,151,097,856 bytes. No compiler, runtime controller or browser launched, no guards lowered, no caches/source/private evidence cleaned. Capacity snapshots are transient, not a product defect or permanent exhaustion claim. Prior final19 eight static/tool gates and 565 tests per normal/race mode remain closed within their original bounds and were not rerun.

Only the owned coordination record and this evidence are published. Global integration/source ownership remains foreign active with workers_finished=false; policy and fifteen future-module holds remain. No product branches, PRs, closures, merges, CI dispatches, activations or deployments. Open PR count 4 before and 4 after. The recorded integration owner must reconcile work and qualify the exact published candidate before ordinary serialized integration; this review conveys no integration authority.
