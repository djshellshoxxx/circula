# Goods and services marketplace

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement MKT-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Extend existing offer/request model after reconciliation; do not duplicate it. Listing fields: network, owner, type, category, description, unit_price_minor, quantity, remaining, version, expiry, visibility, fulfillment_kind. Order fields: listing_version, buyer, seller, quantity, total, reservation_expiry, state, transaction_id. Price and quantity immutable after reservation; checked multiplication. Existing transaction statuses remain authoritative; order state is separate.
```mermaid
stateDiagram-v2
 [*] --> Reserved
 Reserved --> Fulfillment
 Reserved --> Cancelled
 Reserved --> Expired
 Fulfillment --> Settled
 Fulfillment --> Disputed
 Disputed --> Settled
 Disputed --> Cancelled
```
Reserve inside store.Update: verify membership, listing version, stock, capacity using existing reservation mechanism; decrement available stock and create pending trade atomically. Settle only through existing consent and posting service; link transaction ID and order state atomically. Expiry releases stock and capacity once. Cancellation after settlement uses dispute/reversal, not state rewrite. API concepts POST listings, PATCH listings with If-Match, POST listings/{id}/orders, POST orders/{id}/confirm; idempotency keys on commands. Errors 409 stale/stock conflict, 422 invalid quantity, 403 unauthorized (404 for hidden cross-tenant objects). Example 3 items at 250 minor units => 750 total; two buyers competing for final item yield one reservation. Tests: concurrent reservation, stale price, overflow, expiration race, authorization, crash during settlement. Rationale: inventory and credit reservation must share transactional boundary.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Catalog, reservation and fulfillment coordinator; ledger remains authoritative.

## Use case
Baker lists five loaves at 200 units; buyer reserves two and confirms delivery.

## Integration flow
KEY authorization; COM/MAIL fulfillment; FHE matching; DSP disputes; RWD/REP settled events.

## Developer do's and don'ts with rationale
Check stock/capacity atomically and snapshot terms; never trust client totals or settle on listing creation. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Physical fulfillment not provable by software; partial fulfillment needs policy.

## Failure modes and recovery
Stock race one winner; stale price fresh consent; expiry releases once; payment failure safe retry.

## Negative acceptance examples
Test last-item race, stale price, cancellation versus confirmation and cross-network access.
