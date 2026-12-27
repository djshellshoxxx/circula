# Read-only changed-heads review

Finished. No takeover, source/PR mutation, execution or integration approval.

| Candidate | Exact head | Changed paths | Unique intent |
|---|---|---|---|
| PR235, open draft | 08b2aafad1da3efe09db253c35e725cff39bd5b0 | internal/web/f2_test.go; internal/web/h_admin_f2.go; internal/web/templates/admin_reverse_review.html | Review adjustment/grant reversals with one system-account side without looking up an absent member balance; retain actual-member audited reads. |
| PR236, open draft | 6dd62cba3f5f21da4d8e6c526bc6a6112242ce9a | internal/netimport/import.go; internal/netimport/netimport_test.go; internal/netimport/types.go | Refuse importing active lifecycle restrictions the importer cannot preserve, before target DB acquisition/write; no lifecycle-state rehydration. |

Both are sole-parent children of actual main92e00eb4d805d62d62c84956b86c43b3b71a4350, ahead1/behind0. Their six changed paths are mutually distinct and disjoint from the frozen33 backup payload paths. This is path metadata, not a composed/native merge qualification. All comments, review submissions and inline review comments were empty at the initial API snapshot. Existing PR ownership and global integration ownership remain unchanged.

Final exact-head metadata for each PR: seven successful check runs, one Linux test job in progress, one native-matrix placeholder skipped and one Mergify neutral. Legacy combined status remains pending with zero contexts. API success is not runtime evidence, a full CI pass or merge authorization.

Scanner branch advanced from b5c60f153fa025c952193e3aaf496e7367919947 to its sole child70a858adea3fc14808c55290fc0cf5f7bfa7dc47. Only .duetscan.json changed: all19 prior advisory bodies remain, with five additions. PR236 is a bounded response to the new lifecycle-import advisory. Imported-login recovery design, MFA throttling and PR232-specific import-ledger consistency remain separate owner scopes; scanner suggestions confer no implementation or held-feature authority.

The new backup-status advisory duet-716eee7257 is preserved verbatim in report.json with source links. Narrow inspection confirms an asymmetry: status explicitly rejects only newer manifest schemas, while restore rejects a temporary database copy with pending migrations. The frozen711 combination keeps backup_status.go exactly main and retains the older-schema refusal/hint in its commands.go payload. An otherwise acceptable authenticated older-schema backup can therefore pass the visible status checks while restore refuses its copy if migration is pending. This is source-derived conditional behavior; no actual backup or runtime fixture was exercised.

The documented contract scopes backup-status to freshness and the first restore checks and explicitly says it does not decrypt or replace a restore drill. No explicit requirement was found in this narrow inspection that it prove complete installed-binary restore eligibility. An older-schema warning is a concrete readiness improvement to evaluate, not an established runtime regression or automatic change to current62-ID qualification. The scanner's broader claim that no encrypted-migration route exists was not independently established. Root may evaluate a separate idle follow-up only after the existing native scope finishes/releases, without assuming source/integration transfer.

46 read-only API calls and144 metadata/source assertions passed. report.json contains complete API and decoded-source pins, per-check metadata, scanner findings, scope/ownership concerns and limits. All heads were refreshed unchanged after source retrieval. No local Go/SDK/Node/browser/wrapper, tests, activation, product refs, PR edits/comments/closures or source changes occurred. Root remains sole publisher.
