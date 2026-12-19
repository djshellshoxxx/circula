# Tor and I2P compatibility

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement NET-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Support operator-configured onion/I2P endpoints through trusted local reverse proxy; preserve existing HTTPS/secure-cookie requirements unless a reviewed onion-specific configuration is approved. Do not trust arbitrary forwarded headers. Core server-rendered flows work without JS; optional crypto features may require JS and must clearly disclose incompatibility. No external fonts, CDN, trackers or automatic clearnet fallback. Configure canonical base URL and origin checks per endpoint; isolate sessions as required. Never log raw network addresses beyond existing justified security policy; reconcile rate limiting for shared proxies without weakening login-wide caps.
Flow: browser -> privacy network -> local proxy -> Go service -> SQLite. Test with actual Tor Browser security settings and I2P client where supported, capture outbound requests, verify CSRF/cookies, login, trade, logout, recovery and optional-feature failure. Endpoint access is not proof of unique user or anonymous behavior; rewards remain disabled until independently reviewed eligibility design. Example JS disabled: ordinary trade works, FHE button explains unavailable. Rationale: transport privacy is distinct from application metadata and identity.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Transport privacy compatibility, not application anonymity.

## Use case
Tor Browser with JS disabled completes ordinary trade; FHE explicitly unavailable.

## Integration flow
Trusted proxy → Go service; KEY/COM/FHE/ZKP optional; PRV network rewards disabled.

## Developer do's and don'ts with rationale
Test real clients and origins; never trust arbitrary forwarded headers or force clearnet fallback. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Service knows account metadata; latency and security settings limit features.

## Failure modes and recovery
Proxy outage no fallback; JS unavailable ordinary flow; invalid origin rejects.

## Negative acceptance examples
Capture requests, test cookies, CSRF, login/recovery and no external assets.
