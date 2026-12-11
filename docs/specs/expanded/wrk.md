# Cryptographic workload isolation

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement WRK-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Optional FHE/ZK workers behind bounded interface; preserve single-process SQLite writer and avoid holding DB transaction during crypto work. Job record network, owner, operation, input digest, policy version, state, deadline, attempt, result digest. Proposed initial limits: 2 concurrent jobs globally, 1 per member, queue 32, 60s deadline; benchmark before production. Input limits scheme-specific and approved. Admission checks authorization, size, rate, queue capacity; return 429/503 with retry guidance. Use context cancellation and bounded worker process where library cannot reliably cancel or isolate memory. No plaintext fallback.
```mermaid
flowchart TD
 A[Request] --> B{Admission checks}
 B -->|Reject| C[429 or 422]
 B -->|Accept| D[Bounded queue]
 D --> E[Isolated worker]
 E --> F{Verified result?}
 F -->|Yes| G[Persist result]
 F -->|No| H[Fail closed]
```
Crash recovery marks interrupted jobs retryable only if safe; stable job ID and input digest prevent duplicate effects. Metrics aggregate queue depth, latency, failures; no ciphertext or secrets in logs. Tests: oversized input, cancellation, queue flood, worker crash, timeout, concurrent ordinary trades, restart. Proposed performance gate ordinary trade p95 <= 1.2x baseline under crypto saturation on documented hardware. Rationale: optional crypto must not deny core service.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Circuit breaker and bounded queue protecting ordinary ledger traffic.

## Use case
FHE queue fills; new jobs get retry guidance while ordinary trades continue.

## Integration flow
FHE/ZKP → WRK → verified result → MKT/PRV; OPS metrics.

## Developer do's and don'ts with rationale
Limit before expensive parsing and avoid DB locks; never spawn unbounded workers or treat timeout as success, to prevent denial of service and invalid authorization.

## Constraints and limitations
Hardware and scheme determine limits; some libraries cannot cancel in-process.

## Failure modes and recovery
Queue full 429/503; crash interrupted; deadline fail closed; restart only safe jobs.

## Negative acceptance examples
Saturate queue and measure trade p95; kill worker, cancel, restart.
