# Zero-knowledge verification

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement ZKP-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Use versioned verifier registry keyed by proof system, circuit ID and verification-key digest. First candidate: proof of possession of a valid network credential satisfying an eligibility predicate, with one-time nullifier for a specific reward epoch. Issuer trust, credential revocation, setup assumptions and public input leakage must be documented before choosing scheme. Public inputs include network domain, operation, policy version, epoch, challenge or transaction digest, nullifier and verifier version. Never accept arbitrary user-supplied verification keys.
```text
validate envelope size and registry entry
check network, operation, epoch, challenge and expiry
verify proof against pinned key and canonical public inputs
store.Update: recheck policy and consume nullifier atomically with action
```
API POST proofs/verify for authorized operation; do not expose a reusable boolean authorization token. Example proof for reward epoch 12 cannot authorize epoch 13 or another network. Range proofs require binding to same committed amount and settlement authorization; no confidential ledger activation until conservation design approved. Tests: forged proof, wrong key, replay race, malformed encoding, expired credential, revoked issuer, cross-network substitution, resource exhaustion. Rationale: prove narrow statements, not identity or truth beyond circuit assumptions.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Narrow mathematical proof, not universal certificate of trust.

## Use case
Member proves credential eligibility; scoped nullifier prevents repeat epoch claim.

## Integration flow
KEY issuer + GOV verifier registry → WRK verification → atomic PRV/RWD action.

## Developer do's and don'ts with rationale
Bind network, operation, epoch and policy; never accept arbitrary keys or generic proof authorization. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Circuit correctness, issuer trust, public inputs and revocation matter; nullifiers may link activity.

## Failure modes and recovery
Malformed rejects cheaply; unknown circuit fails closed; duplicate nullifier rejects; outage blocks protected action.

## Negative acceptance examples
Test public-input substitution, concurrent nullifiers, wrong network and stale policy.
