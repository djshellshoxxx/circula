# Automated policy governance

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement GOV-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Separate policy proposal, approval, activation and rollback. Policy record network, version, parent, canonical digest, effective_at, reward caps, controller bounds, eligibility rules, approval references. Existing roles and dual-control rules apply; no self-approval where required. Automatic controller can change weights only inside active approved policy, never budget, credit limits, issuance rules, permissions or cryptographic trust roots. Proposed emergency pause authorized and audited; resume requires normal approval. Historical reward events bind exact policy and controller run.
```mermaid
stateDiagram-v2
 [*] --> Draft
 Draft --> Reviewed
 Reviewed --> Approved
 Approved --> Active
 Active --> Superseded
 Active --> Paused
 Paused --> Active: Authorized resume
```
API propose/approve/activate/pause commands use expected version and idempotency. Rollback creates new version referencing prior parameters; no history deletion or retroactive repricing. Example budget increase 10000 to 15000 requires governance approval, weight 10000 to 10500 may be automatic. Tests: unauthorized change, stale approval, concurrent activation, pause race, historical replay, audit completeness. Rationale: feedback control is delegated authority, not governance replacement.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Policy control plane: governance sets guardrails, controller drives within them.

## Use case
Dual-control budget increase; automatic bounded weight adjustment; emergency pause.

## Integration flow
GOV → ECO/RWD/ABU/REF/PRV/verifier registry; QAE evidence.

## Developer do's and don'ts with rationale
Version policies and bind approvals to digest; never let controller change budget, credit limits or trust roots, because these exceed delegated authority.

## Constraints and limitations
Governance cannot guarantee wise policy; unresolved authority blocks activation.

## Failure modes and recovery
Stale approval rejects; concurrent activation CAS fails; rollback creates new version.

## Negative acceptance examples
Test unauthorized change, pause race, historical replay and rollback.
