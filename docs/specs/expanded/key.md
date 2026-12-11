# Cryptographic identity and key lifecycle

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement KEY-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Separate authentication credentials, signing keys and encryption keys. Member/device key record: network, member, device ID, purpose, algorithm, public key, fingerprint, version, state, created/revoked times. Private keys stay client-side for E2EE; no server escrow by default. Registration requires authenticated session, step-up MFA where available, fresh single-use challenge bound to network/member/purpose/key digest and signature proof of possession. Rotation signed by old key or explicit recovery path; notify other devices and contacts of identity changes. Revocation blocks future use but preserves historical verification keys.
```mermaid
stateDiagram-v2
 [*] --> Pending
 Pending --> Active: Proof of possession
 Active --> Retired: Rotation
 Active --> Revoked: Compromise
 Pending --> Expired
```
Backup format versioned, authenticated encrypted with reviewed password KDF and AEAD; parameters chosen through review. Never upload recovery password or private key. Recovery of account does not imply recovery of message keys. API register challenge, register key, rotate, revoke, list public keys with authorization. Tests: challenge replay, wrong purpose, revoked key, lost device, interrupted rotation, backup corruption, malicious server key substitution warnings. Rationale: independent key roles limit compromise impact.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Separate locks for authentication, signing and encryption.

## Use case
Member adds device, revokes lost device; password reset cannot decrypt old messages.

## Integration flow
Authentication step-up → KEY → COM/MAIL/FHE/ZKP; PRV registration.

## Developer do's and don'ts with rationale
Separate purposes and encrypt backups; never upload private keys or silently replace peer keys, because compromise would defeat E2EE.

## Constraints and limitations
Lost keys may mean permanent loss; malicious server key substitution needs review.

## Failure modes and recovery
Expired challenge renews; lost old key explicit recovery and warning; corrupt backup fails safely.

## Negative acceptance examples
Test wrong-purpose signature, replay, interrupted rotation and missing backup.
