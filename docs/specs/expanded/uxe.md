# Integrated marketplace and privacy UX

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement UXE-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Extend server-rendered UI with progressive enhancement. Navigation: dashboard, offers/requests, orders, rewards, messages, security, governance (role gated). Dashboard distinguishes balance, credit limit, reserved outgoing, available credit and pending rewards; never present pending rewards as spendable. Marketplace labels public vs confidential and explains exactly which fields and actors can see data. Before confirmation show amount, counterparty disclosure, fulfillment, reward eligibility estimate and irreversible consequences. No mandatory JS for ordinary trade; crypto-dependent actions show explicit unavailable state. Avoid dark patterns rewarding privacy settings users cannot safely use.
Example flow: browse -> select -> review price and privacy -> reserve -> fulfill -> confirm -> receipt/dispute. On stale listing show updated price and require fresh consent. Error pages preserve safe input, not secrets. WCAG 2.2 AA target: semantic labels, keyboard focus, contrast, status announcements, no color-only state, responsive 320 CSS px. Tests: keyboard-only, screen reader manual checks, zoom 200%, mobile viewport, no-JS, error recovery, privacy copy review. Rationale: existing server-rendered architecture is the baseline, not a SPA rewrite.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Interface over service contracts, not business-rule authority.

## Use case
Mobile buyer reviews amount and privacy, reserves, confirms; no-JS ordinary trade works.

## Integration flow
MKT/RWD/KEY/COM/PRV/REP/DSP/GOV → UXE; QAE verifies.

## Developer do's and don'ts with rationale
Show exact amounts and limitations; never present pending rewards as spendable or trust client validation alone, to avoid misleading consent.

## Constraints and limitations
Browser capabilities vary; accessibility requires manual evidence.

## Failure modes and recovery
Stale listing fresh review; interruption recover by idempotency; crypto unavailable no downgrade.

## Negative acceptance examples
Test 320px, 200% zoom, keyboard, screen reader, no-JS and duplicate submit.
