# Cumulative security incentives

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement PRV-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Distinguish one-time setup rewards from activity multipliers. Server-verifiable MFA enrollment and challenge, passkey authentication if implemented, signed key possession, qualified encrypted trade/proof events may qualify. E2EE usage claims do not prove meaningful conversation; reward only associated legitimate completed trade, not message count. Tor/I2P rewards disabled pending NET qualification. Recovery setup cannot be verified by demanding secret material.
Proposed weights in basis points: key 500, MFA 1000, passkey 1500, encrypted trade communication 1500, FHE 2500, ZK 2500, recovery 1000 only if safe evidence exists. Authentication group takes max(MFA,passkey) to avoid double count; FHE/ZK may stack only for distinct approved properties. Cap total multiplier 20000. Stable one-time entitlement per member/rule, not key ID.
```text
eligible = verified_evidence_for_completed_activity()
bp = min(20000,10000 + sum(nonoverlapping_group_weights(eligible)))
award_via_RWD(event, bp)
```
Example MFA + key + FHE = 14000 bp; 1000 base => 1400 before other caps. Store evidence reference and policy version, not secrets or private message content. Revocation affects future eligibility, not legitimate historical awards. Tests: toggling MFA, key regeneration, replay, overlapping methods, unverified claims, budget cap. Rationale: reward actual protection without making privacy a surveillance mechanism.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Capped security incentive schedule; setup awards separate from activity multipliers.

## Use case
Member registers key once, enables MFA and completes eligible FHE trade; toggling MFA earns nothing new.

## Integration flow
KEY/auth/COM/FHE/ZKP evidence → ABU → ECO → RWD; UXE explains caps.

## Developer do's and don'ts with rationale
Group overlapping protections; never request secrets or pay per message. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Encryption does not prove meaningful activity or unique identity; device compatibility affects fairness.

## Failure modes and recovery
Missing evidence no bonus; duplicate returns prior entitlement; revocation stops future eligibility.

## Negative acceptance examples
Test MFA toggling, key churn, overlap, unsupported browser and budget exhaustion.
