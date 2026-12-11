# Confidential marketplace computation

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement FHE-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Scope first release to optional encrypted matching or price comparison; ordinary ledger settlement still requires authorized clear amount. Do not claim confidential balances or anonymous shipping. Browser encrypts supported bounded integer fields under a reviewed FHE scheme; evaluator receives ciphertext and public evaluation keys, never decryption key. Select library only after license, security parameters, browser and resource qualification. No custom cryptography. Record scheme/version, parameter-set ID, key ID, ciphertext encoding, circuit ID, input bounds, expiry, network and operation binding. Reject unknown parameters, oversize inputs and invalid encodings before expensive work. FHE alone does not prove evaluator correctness or input validity: use qualified proof/verification mechanism or explicitly trusted evaluator with disclosed limitation; no automatic settlement from an unverified result.
```mermaid
sequenceDiagram
 participant C as Client
 participant S as Service
 participant E as Evaluator
 C->>S: Encrypted bounded input + authorization
 S->>E: Validated ciphertext job
 E-->>S: Encrypted result + evidence
 S-->>C: Result envelope
 C->>C: Verify and decrypt
 C->>S: Explicit ordinary trade authorization
```
API POST confidential-jobs returns 202/job ID; GET job returns queued/running/succeeded/failed/cancelled; cancel idempotent. Bind result to input digest and circuit version. Example encrypted buyer maximum 1200 and seller price 1000: authorized recipient learns comparison result, not necessarily other input. Limit repeated queries to reduce inference. Private descriptions use authenticated encryption instead. Separate public/confidential completed-trade metrics. Tests: known-answer vectors, malformed ciphertext, wrong key, replay, circuit overflow, cancellation, resource saturation, no plaintext fallback. Activation blocked pending scheme and trust-model review.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Computing through a locked box: arithmetic on ciphertext, not identity hiding or proof of honest evaluation.

## Use case
Buyer encrypts maximum price; approved evaluator returns comparison; ordinary settlement requires consent.

## Integration flow
KEY lifecycle → WRK evaluator → optional ZKP evidence → MKT → PRV.

## Developer do's and don'ts with rationale
Pin parameters and document decryption/output leakage; never invent crypto or silently downgrade. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Key ownership and multi-party computation need review; latency, ciphertext expansion and repeated-query inference limit utility.

## Failure modes and recovery
Unknown parameters reject; timeout fails without settlement; invalid evidence quarantines; lost key may be unrecoverable.

## Negative acceptance examples
Known-answer, wrong-key, wrong-circuit, repeated-query leakage and plaintext log checks.
