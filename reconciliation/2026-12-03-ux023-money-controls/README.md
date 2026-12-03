# UX-023 money controls and accepted-format hints

December 3, 2026. Setup/listing acceptance and a two-value English hint repair. The sign-up grant hint now points to the decimal places selected above; the listing edit-price hint now names the network's precision. Parsing, integer money, authorization, policy, defaults, message keys/schema, placeholders, plurals and locale parameters are unchanged.

| Existing English key | Final visible hint |
|---|---|
| `setup.grant.hint` | Credits given to each new member. Amount in credits, using the decimal places chosen above. Use 0 for none. |
| `listing.price_hint_edit` | Amount in credits, up to the network's decimal places. Empty removes the price. |

Exact two-value masks and reverse-byte proofs preserve every other English JSON byte, key and order. Baseline source/archive and original dirty `rules.quantity` remain untouched.

## Actual red and green evidence

After strengthening only the two expected hint strings, the real normal web compilation passed in 29.069s. The selected run then failed in 1.323s: eight named cases, listing/create PASS, seven named FAIL, zero skips. Sixteen assertion messages identified only the two missing associated hints (12 setup-grant, four listing-edit). This was an actual rendering mismatch, not a missing environment or an inferred failure. The test file stayed identical when the two production strings were subsequently repaired; RED had no race/vet run.

Final private source tree: `d2d5d7299845c5de23ba5bf8202d91949d82a0e0`, based on main `15733e653554c9d189a1055d4699c44a05ab1b01`. Actual Go 1.26.11 Linux/amd64, CGO=1 results:

| GREEN stage | Actual result |
|---|---|
| Complete web normal compilation | exit 0; 22.592s |
| Two selected parents and six subtests | eight named PASS, zero FAIL/SKIP; 1.168s |
| Complete web race compilation | exit 0; 46.906s |
| The same eight cases under race | eight PASS, zero FAIL/SKIP/race warnings; 12.011s |
| `go vet ./internal/web` | exit 0; 2.131s |

The selected parents are `TestSetupMoneyControlAcceptanceHTTP` and `TestListingMoneyControlAcceptanceHTTP`. Setup covers selected precisions 0/1/2/4; listing create/edit use the existing two-decimal network. These are eight unique named cases repeated in two modes, not sixteen unique tests or the complete web suite. Assertions inspect each actual control's ID/name/type/value, decimal inputmode, required/optional state and exact associated label/hint/error references. Real refusals retain escaped text, state the allowed precision and preserve nonvolatile storage; valid corrections store exact integer minor units. Empty optional prices remain distinct from refused numeric zero.

Snapshot comparisons exclude `sessions`, `api_tokens`, `person_activity` and SQLite internal tables, as documented by the helper. They do not establish byte-identical whole-database invariance. No browser/mobile keyboard, manual accessibility, native Windows/Mac, full Core, formal or actual-main qualification is inferred.

All 11 GREEN command receipts exited 0 without timeout and recorded their owned process group absent. Source and real Git metadata/manifests remain unchanged across native execution. Build/binary/environment receipts, raw JSONL and full source manifests are retained. Compile Git selectors bind the checkout; runtime Git selectors and the denylist child marker are cleared. Offline warm caches preserve HOME and default checksum verification. [Source review](source-review.md) and [runtime review](runtime-review.md) are separate scoped reviews; the final archive audit remains external to avoid self-reference.

## One source checkpoint and reusable evidence

`hint-fix.patch` is the two-file delta from accepted tree `05979b5ea81739e8be403203536f5a12fa2a7ac0` to the final tree. `complete-main-code.patch` consolidates all 12 source paths from main to that final tree and supersedes the earlier eleven-path aid. Apply the current combined aid ONCE after fresh exact guards and ownership reconciliation; do not stack old combined aids or replace newer work blindly. Practical English differs from main; only these two old values match. Its owner must merge guarded hunks and preserve unrelated bytes, never overwrite the whole English file.

The [accepted baseline component](baseline-evidence.tar.gz) is a sibling file in the same published checkpoint, not embedded again here: 485406 bytes, SHA256 `340f8893e8dc00bc9429a6158cedead602b34f78ec1611018b728c10b04533f4`, Git blob `00b6944a544278bc246add836b07e819bab09171`. Its approved 55 payloads plus manifest remain bound to the earlier tree. This bundle records its identity/final review without duplicating archive/source snapshots. Reuse the [completed confirmation/CSP/Windows/Mac checkpoint](https://github.com/djshellshoxxx/circula/blob/1e9d10b70bf6248e509a0d5389f00e7c910e1117/reconciliation/2026-12-03-confirmation-native-mac/README.md); those results do not become executions on this new tree.

External `TRACEABILITY.preview.md` remains current for GREEN inputs (check exit 0); committed inventory remains stale (baseline exit 1). This citation artifact does not adopt statuses or pass full CI. Regenerate/reconcile actual-candidate inventory.

Main/practical metadata remains 188 heads/three open held PRs; global owner ACTIVE/workers_finished=false, source ownership/provenance and all 15 integration/activation holds remain unresolved. Private results do not relabel main Core's Windows failure/Mac cancellation green. No product branches/PRs/merges, hosted release, deployment, global browser setup or held-signal activation occurred. Root alone publishes the combined evidence and releases this owned record; fresh candidate composition, policy reconciliation, full published-combination CI/protection/formal gates, ordinary serialized integration and separate resulting-main qualification remain necessary.
