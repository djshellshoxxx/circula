# CPS source recovery inventory
Baseline 29a2a2714bf426e642245fa445b905baaa4a36a9; selected sources previously inspected, not exhaustive frozen-tree verification.

| CPS | Existing authority/evidence | Status / next |
|---|---|---|
| 000 | docs/specs/README.md; docs/DECISIONS.md | Reconcile authority and IDs |
| 001–004 | LED-1..7; docs/specs/03-domain-model.md; internal/domain/money.go; internal/service/posting.go | Draft recovery; L9 qualification open |
| 005 | PR #163; internal/econ/activity.go and activity_test.go; docs/dev/econ-activity-weighting.md; docs/DECISIONS.md section 6 | Activity weighting recovered 2026-12-17 (draft; vectors, independent evaluator, Go adapter; no approved weights; aggregate listing cap rule open). Circulation metrics still to inventory |
| 006 | internal/econ/controller.go; controller_test.go | Draft; canonical hash vectors pending |
| 007 | internal/econ/reward.go; reward_test.go; budget.go | Draft; initial vectors, no execution |
| 008–009 | owner decisions and expanded proposals | Recover exact sponsorship/trust definitions |
| 010 | SEC-026; PRs #163/#165 | Separate existing signals from experimental reward rules |
| 011–012 | docs/specs/10-governance-operations.md | Reconcile current authority and state transitions |
| 013–016 | docs/specs/06-data-ledger-audit.md; 09-security-privacy.md; docs/dev/SERVICE.md; internal/integrity/check.go; internal/service/audit.go; internal/domain/audit.go | Audit hash-chain framing and verification recovered 2026-12-17 (CPS-013 draft; vectors, evaluator, Go adapter). Storage, privacy and anchor contracts pending |
| 017 | docs/specs/07-api-contract.md; docs/api/openapi.yaml | Map external integration surface |
| 018 | internal/econ/sim/sim.go | Recover scenario semantics; matrix pending |
| 019 | docs/specs/12-quality-test-plan.md; docs/TRACEABILITY.md | Independent runner and evidence pending |

No requirement is promoted to qualified by this inventory. Existing generated traceability remains untouched. Record conflicts, exact source SHA, code/test symbol and execution evidence in subsequent review. No novelty or patentability claims.

Additions of 2026-12-17 are pinned to origin/main 41bee41549c3e4c70c66cb2b31e860d5ec72e07f (branch merged with it); earlier rows keep baseline 29a2a2714bf426e642245fa445b905baaa4a36a9. Root docs/TRACEABILITY.md was not regenerated; make traceability-check reported it up to date.
