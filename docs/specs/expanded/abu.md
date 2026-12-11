# Incentive abuse and Sybil resistance

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement ABU-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Threat model: one actor controls many accounts, colluding members trade circularly, replayed events, repeated key enrollment, fabricated fulfillment, compromised administrator. No claim of unique human identity from cryptography. Use network-scoped eligibility, age/maturity windows, distinct settled counterparties, gross reward caps, minimum meaningful trade value, reversal checks and review. Do not collect device fingerprints or infer anonymity-network identity. Proposed referral maturity 30 days, minimum two distinct counterparties; thresholds configurable and simulated.
Data: eligibility_decision(network,event,rule_version,reason_code,status,expires_at); restricted review_case with minimal evidence, access audit and retention policy. Risk flags defer reward, not ordinary balance confiscation. Rules deterministic and explainable; no secret irreversible sanctions.
```text
if duplicate or reversed or self_trade: deny
if insufficient_maturity or suspicious_reciprocity: defer
if cap_exhausted: deny
else: qualify subject to atomic budget check
```
Example: A and B exchange same 100 units repeatedly; reciprocal concentration flags defer reward even though trades may be legitimate. Reviewer can release deferred reward once, with reason and authorization. API returns coarse reason to member, detailed evidence only to authorized reviewer. Tests: rings of 2/5/20 accounts, replay, concurrent awards, false-positive appeal, cross-network isolation, data erasure. Rationale: economic limits contain losses even when Sybil detection fails.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Loss-limiting eligibility filter, not identity oracle.

## Use case
Legitimate neighbors trade repeatedly and trigger review; ordinary trades remain available.

## Integration flow
MKT/REF/PRV evidence → ABU → RWD cap; GOV policy and appeal.

## Developer do's and don'ts with rationale
Use explainable rules and appeal; never fingerprint, confiscate balances on risk score or publish private relationship graphs. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Sybil detection imperfect; false positives and collusion remain.

## Failure modes and recovery
Missing evidence defers; duplicate denies; reviewer unavailable retains pending; compromised admin pauses awards.

## Negative acceptance examples
Test legitimate reciprocal trades and adversarial rings; measure false positives.
