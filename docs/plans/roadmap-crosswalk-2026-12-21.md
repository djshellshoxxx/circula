# Roadmap crosswalk 2026-12-21

Sources: `docs/plans/future-feature-roadmap-2026-12-18.md` (77 IDs); PR #163 branch `docs/specs/expanded` (19 unadopted specs in `docs/specs/expanded/`: abu, com, dsp, eco, economic-optimization, fhe, gov, key, mail, mkt, net, prv, ref, rep, rwd, sim, uxe, wrk, zkp). Qualification specs (bug-audit, fuzz-stress, qa-methodology, qae, security-audits) map to no roadmap ID and are excluded from the table.
Evidence = spec file name or heading, or main path/route. `unclear` = no evidence found. `none` = no spec or code found for the ID.
Status: roadmap gives no implementation status. Easy items: `PARTIAL` = main has code or route for part; `OPEN` = Easy, no evidence. Medium and above: `HOLD` per roadmap. No item marked IMPLEMENTED (no evidence of full acceptance).

## 1. Crosswalk

| ID | Title | #163 spec | main has | status |
|---|---|---|---|---|
| E01 | Configuration validation | none | `circula serve -check-config` (cmd/circula/serve.go, config.go); no standalone command | PARTIAL |
| E02 | Service health diagnostics | none | /healthz, /readyz (cmd/circula/ops_http.go); no operator diagnostics view | PARTIAL |
| E08 | Community health dashboard | none | /n/{slug}/admin/health (internal/web/h_health.go, internal/service/health.go), /metrics | PARTIAL |
| E03 | Guided onboarding | none | dashboard checklist `onboarding()` (internal/web/h_home.go), /join/{token} | PARTIAL |
| E04, E19 | Personal economic dashboard; circulation dashboard | rwd.md | /n/{slug}/history, /inbox; internal/repository/circulation.go | PARTIAL |
| E05 | Backup health dashboard | none | `circula backup-status` (cmd/circula/backup_status.go, ops_readiness_test.go, ops_readiness_stress_test.go); operator CLI only, no web/API view | PARTIAL |
| E06 | Emergency read-only controls | none | maintenance mode: writes refused, reads allowed (cmd/circula/maintenance.go, serve.go) | PARTIAL |
| E07 | Personal privacy dashboard | uxe.md | /n/{slug}/privacy, /account/security | PARTIAL |
| E09 | Policy history and comparison | gov.md | /n/{slug}/policy, /n/{slug}/admin/policy | PARTIAL |
| E10 | Dispute dashboard | dsp.md | /n/{slug}/disputes, /disputes/{id}/reports | PARTIAL |
| E11 | Credit exposure dashboard | none | circula-core capacity.rs, ledger.rs; internal/repository/credit_limits.go | PARTIAL |
| E12 | Account security centre | none | /account/security, /account/sessions, /account/security/mfa/enrol | PARTIAL |
| E13, E21 | Marketplace search; wanted listings | mkt.md, uxe.md | /n/{slug}/listings, /directory (saved search: none) | PARTIAL |
| E14, E15 | Membership; inactive-member management | none | /n/{slug}/admin/members/{id}/{action}, /admin/inactive | PARTIAL |
| E16 | Capacity monitoring | none | circula-core capacity.rs; h_health.go | PARTIAL |
| E17 | Migration preflight | none | `circula migrate -preflight` (cmd/circula/preflight.go, ops_readiness_test.go, ops_readiness_stress_test.go); read-only copy rehearsal | PARTIAL |
| E18 | Authorized personal export | none | /n/{slug}/erase-my-data, /admin/exports; circula-core export.rs; circula-client exports.rs | PARTIAL |
| E20 | Multi-network dashboard | none | /n/{slug}/admin/network; circula-core network_access.rs | PARTIAL |
| M01, MH07 | Ledger verification; personal ledger verification | none | circula-core ledger.rs; internal/netimport verify.go | HOLD |
| M02 | Circula Verify | none | circula-verify lib + cli.rs | HOLD |
| M03, H05 | Policy editor; portable governance engine | gov.md | /n/{slug}/admin/policy only | HOLD |
| M04, M13 | Policy simulator; Circula Simulate | economic-optimization.md, sim.md | internal/econ/sim/sim.go (unwired); circula-econ controller.rs | HOLD |
| M05 | Circula Doctor | none | unclear | HOLD |
| M06 | Administrative approval queue | none | /n/{slug}/admin/adjustments/pending, /admin/proposals/stale | HOLD |
| M07, M08 | Recovery drills; backup console | none | internal/service/restore_credentials.go; circula-crypto backup.rs | HOLD |
| M09 | Dispute evidence and appeals | dsp.md | /n/{slug}/disputes/{id}/reports | HOLD |
| M10, M12, M15 | Install wizard; Circula Operator; signed updates | none | unclear | HOLD |
| M11 | Circula Admin | none | about 25 /n/{slug}/admin/* routes (internal/web) | HOLD |
| M14 | Circula Migrate | none | internal/netimport import.go (atomic import) | HOLD |
| M16, M17 | Diagnostic exports; aggregate reports | none | /n/{slug}/admin/reports; circulation.go aggregates | HOLD |
| M18, MH19, MH20 | Trade proposals; partial trades; recurring trades | none | /n/{slug}/trades; internal/web/h_trades.go | HOLD |
| M19, VH01 | Personal reputation dashboard; reputation engine | rep.md | unclear | HOLD |
| M20 | Economic incentive dashboard | rwd.md, prv.md | circula-econ reward.rs, budget.rs; internal/econ/reward.go (unwired) | HOLD |
| M21 | Sponsorship management | none | unclear | HOLD |
| M22 | Reviewer conflict detection | none | internal/web/h_dualcontrol.go (conflict check, keyword) | HOLD |
| M23, MH11, VH02 | Security incident; fraud/manipulation dashboards | abu.md | unclear | HOLD |
| M24 | Saved-search notifications | none | unclear | HOLD |
| MH01 | Portable crypto audit framework | none | circula-crypto audit.rs, checkpoint.rs, anchor.rs | HOLD |
| MH02, MH03 | Encrypted backup SDK; Recover utility | none | circula-crypto backup.rs (CIRCBK1); circula-verify | HOLD |
| MH04, MH05 | Circula Audit; signed checkpoints | none | /n/{slug}/audit; cmd/circula auditanchor.go; checkpoint.rs | HOLD |
| MH06, H07 | Signed admin actions; privileged-op verification | none | circula-core dual_control.rs | HOLD |
| MH08 | Independent account recovery | none | internal/service admin_recovery.go; /n/{slug}/admin-recovery | HOLD |
| MH09 | Guided audited repair | none | circula-crypto rollback.rs | HOLD |
| MH10, H08 | Key rotation; Circula Keys | key.md | circula-crypto secret.rs | HOLD |
| MH12 | Delegated permissions | none | unclear | HOLD |
| MH13, MH14 | Crypto receipts; Circula Receipts | none | unclear | HOLD |
| MH15 | Hardware security keys | none | unclear | HOLD |
| MH16, MH17 | Verified community and instance migration | none | internal/netimport (GOV-022 verify and import) | HOLD |
| MH18 | Tor and I2P utility | net.md | unclear | HOLD |
| H01, H02 | Threshold SDK; distributed operator authorization | none | circula-verify quorum; circula-core dual_control.rs | HOLD |
| H03 | Distributed key recovery | key.md | unclear | HOLD |
| H04 | Compromise recovery workflow | none | unclear | HOLD |
| H06 | Administrator succession | none | internal/service admin_recovery_term.go (weak) | HOLD |
| H09 | Community voting | gov.md | unclear | HOLD |
| H10 | End-to-end encrypted messaging | com.md | unclear | HOLD |

## 2. Overlaps

- M01/MH07 vs netimport `VerifyArchive` (Go) vs circula-core `ledger.rs`: ledger reconciliation in two languages; keep one contract.
- M02 vs circula-verify crate and CLI: extend existing CLI, no new binary.
- MH02/MH03 vs circula-crypto `backup.rs` vs cmd/circula `backupcrypt.go`: one CIRCBK1 format, byte-compatible.
- MH01/MH04/MH05 vs circula-crypto audit/checkpoint/anchor vs cmd/circula `auditanchor.go`.
- M04/M13 vs internal/econ/sim vs circula-econ `controller.rs`; sim.md and economic-optimization.md both specify simulation.
- M20 vs rwd.md vs prv.md: reward and incentive specs overlap.
- H01/H02/MH06 vs circula-verify quorum vs circula-core `dual_control.rs`: threshold logic in two crates.
- M03/H05 vs gov.md vs /admin/policy: policy authority overlaps governance engine.
- M16/E18 vs /admin/exports vs erase-my-data: one minimized export path.
- VH01/M19 vs rep.md; MH10/H08 vs key.md; E13/M18 vs mkt.md, uxe.md: spec and roadmap duplicates.

## 3. Activation check

- All non-Easy items remain HOLD. #163 stays unadopted. internal/econ stays unwired: only docs/protocols/conformance adapters and internal/protocolcheck test import it. Nothing here activates a feature.
- Activation-like #163 sentences, gated not activated: gov.md:5 "Automatic controller can change weights only inside active approved policy"; gov.md:16 "weight 10000 to 10500 may be automatic" (future controller behavior, owner review needed); eco.md:18 "Activation uses compare-and-swap" (gate design); fhe.md:18 and zkp.md:12 block activation pending review.
- Restrictive: economic-optimization.md:23 "never auto-activate production policy"; sim.md:14 "No production activation solely from simulation".
