# End-to-end encrypted messaging

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement COM-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Use a maintained reviewed protocol supporting authenticated asynchronous messaging and forward secrecy where feasible; select implementation after compatibility/license review. Do not construct a new ratchet. Scope first release to one-to-one conversations within network. Envelope: protocol version, conversation ID, sender/recipient device IDs, message ID, ciphertext, bounded attachment reference, protocol header, created/expiry. Server authorizes membership and routing, stores ciphertext, never decrypts. Client verifies peer keys and warns on change; no silent plaintext fallback. Multi-device support must explicitly encrypt for authorized devices and handle revocation.
```mermaid
sequenceDiagram
 participant A as Sender
 participant S as Relay
 participant B as Recipient
 A->>S: Authenticated ciphertext envelope
 S-->>A: Stored acknowledgement
 B->>S: Fetch authorized envelopes
 S-->>B: Ciphertext
 B->>B: Authenticate and decrypt
```
API POST messages idempotent by sender/message ID, GET cursor-paged inbox, POST delivery acknowledgement. Distinguish stored, delivered, read (optional). Attachments encrypted client-side, size capped; no server plaintext scanning claim. Metadata timing/size/participants remain visible to relay; document retention. Tests: tamper, replay, out-of-order delivery, revoked device, key change, wrong recipient, ciphertext-only DB inspection, attachment limits. Rationale: transport TLS alone is not E2EE.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Ciphertext relay, not metadata anonymity.

## Use case
Buyer and seller discuss service; changed peer key requires verification.

## Integration flow
KEY device keys → COM relay → MAIL/MKT; PRV qualified trade only.

## Developer do's and don'ts with rationale
Use reviewed protocol, cap attachments; never invent ratchet, log plaintext or downgrade, because content confidentiality depends on endpoint keys.

## Constraints and limitations
Endpoint compromise exposes content; relay sees metadata; offline delivery and key loss matter.

## Failure modes and recovery
Tamper rejects locally; offline bounded queue; revoked device blocks future delivery; duplicate deduplicates.

## Negative acceptance examples
Test replay, out-of-order, wrong recipient, key change and ciphertext-only database.
