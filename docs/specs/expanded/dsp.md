# Disputes and settlement recovery

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement DSP-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Extend existing dispute service; do not create conflicting transaction statuses. Marketplace case links order, original transaction, claimant, reason, evidence references, reviewer, deadline, state and resolution. Evidence access restricted to parties and authorized reviewer; E2EE evidence selectively disclosed by participant. State open -> review -> resolved -> appealed/closed; appeal rules follow approved network policy. Settlement correction uses existing reversal/adjustment commands with authorization and capacity checks. Never delete original postings.
```text
store.Update:
 verify reviewer role and expected case version
 if resolution already applied: return original
 validate remedy against original transaction and prior remedies
 invoke authorized ledger correction
 record resolution, linked posting and audit atomically
```
Example settled 1000-unit order, approved 400-unit partial remedy only if existing policy supports partial adjustments; otherwise use authorized full reversal or escalate. Cumulative remedies cannot exceed eligible amount. API open case, submit evidence, resolve, appeal; idempotent commands. Tests: duplicate refund, concurrent appeal, insufficient capacity, unauthorized evidence, deadline boundary, restore and replay. Rationale: recovery preserves immutable accounting and due process.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.
