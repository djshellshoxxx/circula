# Private physical fulfillment

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement MAIL-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Shipping instructions are end-to-end encrypted to the authorized seller device; service stores ciphertext, recipient key ID, order ID, expiry and delivery status only. Carrier and seller may see address; no anonymity guarantee. Do not put addresses in public listing, analytics, audit payloads or notification previews. Use messaging protocol from COM, not bespoke encryption. Require explicit buyer consent to recipient and purpose before sending. State: awaiting_details -> details_shared -> dispatched -> delivered/ disputed; cancellation revokes future access where possible but cannot retract already decrypted data. Default proposed ciphertext retention 30 days after final resolution, subject to legal/retention decision; backups follow documented expiry limitations.
API concept POST orders/{id}/delivery-envelope with bounded ciphertext, GET authorized envelope, POST dispatch/confirm. Example buyer shares encrypted delivery address after reservation; seller confirms dispatch without publishing tracking number. Tracking reference optional and encrypted. Tests: wrong seller, changed key, expired envelope, cross-tenant request, log scan, dispute disclosure consent, backup restore. Rationale: minimize platform exposure while acknowledging physical delivery trust boundaries.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Private delivery envelope, not anonymous postal service.

## Use case
Buyer encrypts address to seller after reservation; service order needs no address.

## Integration flow
MKT order authorization → KEY/COM envelope → seller; DSP selective disclosure.

## Developer do's and don'ts with rationale
Confirm recipient and minimize retention; never put address in audit or promise anonymous delivery. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Carrier labels, customs, recipient copies and backups may reveal information.

## Failure modes and recovery
Changed key requires verified re-encryption; expired envelope fresh consent; dispute selective evidence.

## Negative acceptance examples
Test revoked device, wrong order, expiry, log scan and restore.
