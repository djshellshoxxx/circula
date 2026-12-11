# Privacy-preserving reputation

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement REP-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Compute network-scoped reputation from eligible settled orders, confirmed fulfillment and resolved disputes; exclude rewards and administrative adjustments. Store versioned aggregates and source event IDs, not public transaction histories. One feedback per participant/order, no self feedback; reveal after both submit or window closes to reduce retaliation. Proposed score: Bayesian smoothed positive fraction (positive+2)/(eligible+4), with sample count and confidence indicator; no score when below minimum five eligible trades. Use integer basis points for display; thresholds governance-controlled. Do not penalize privacy mode or missing optional encryption.
Example 8 positive of 10 => 10/14 = 71.43%; label limited evidence where appropriate. API GET members/{id}/reputation returns authorized aggregate only; optional ZKP threshold proof uses pinned policy version. Appeals and corrected source events trigger recomputation, not ledger edits. Tests: duplicate feedback, collusion flags, reversal, cross-network lookup, low sample, privacy-mode parity, deterministic recompute. Rationale: uncertainty and sample size matter more than false precision.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Reliability summary with uncertainty, not social-credit score.

## Use case
Two trades insufficient evidence; resolved dispute corrects aggregate.

## Integration flow
MKT/DSP outcomes → ABU → REP; GOV rules; ZKP threshold; UXE.

## Developer do's and don'ts with rationale
One feedback per eligible party/order; never penalize privacy or publish full history, to reduce bias and disclosure.

## Constraints and limitations
Scores biased by participation and collusion; small samples unreliable.

## Failure modes and recovery
Missing source stale; duplicate rejects; reversal recomputes; appeal corrects source.

## Negative acceptance examples
Test low sample, privacy parity, duplicate feedback and deterministic recompute.
