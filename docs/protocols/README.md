# Circula Protocol Specification (CPS)
Status: draft recovery collection; not normative until reconciled and approved.
Baseline: 29a2a2714bf426e642245fa445b905baaa4a36a9; additions of 2026-12-17 (CPS-005 activity weighting, CPS-013 audit hash chain) are pinned to origin/main 41bee41549c3e4c70c66cb2b31e860d5ec72e07f. Source references are recovery anchors, not evidence of current test execution.

Purpose: preserve language-neutral economic and accounting behavior independently of UI, database and deployment. Existing specs and owner decisions remain authoritative. No activation, licensing change or application refactor is authorized by this collection.

## Index
- [Master and portability contract](CPS-000-master.md)
- [Ledger, settlement and credit](CPS-001-004-ledger.md)
- [Adaptive incentives and rewards](CPS-005-010-economics.md)
- [Governance, integrity and recovery](CPS-011-017-integrity.md)
- [Simulation and conformance](CPS-018-019-conformance.md)
- [Initial portable vectors](reward-vectors.json)
- [Activity weighting vectors](activity-vectors.json) ([schema](activity-vector.schema.json)), draft, no approved weights
- [Audit hash-chain vectors](audit-hash-vectors.json) ([schema](audit-hash-vector.schema.json)), draft
- [Source inventory and gaps](TRACEABILITY.md)
- [Parallel mission](MISSION.md)

CPS numbers are document identifiers, not replacement requirement IDs. Split volumes only when justified. Each future normative clause must map to existing IDs or receive a reviewed noncolliding ID. Public repository: do not add undisclosed proprietary inventions or confidential material without owner disclosure approval. Existing code-derived material only; proposed policy is explicitly marked.

## Machine-readable models
- [Transaction state machine](transaction-model.json) and [schema](transaction-model.schema.json)
- [Workflow and architecture graphs](workflow-graphs.json) and [schema](workflow-graphs.schema.json)
- [Coverage registry](machine-readable-coverage.json)
- [Controller fixtures](controller-vectors.json)
- [Reward boundary fixtures](reward-boundary-vectors.json) and [schema](reward-vector.schema.json)
- [Machine-readable contract and qualification gaps](MACHINE-READABLE.md)
