# Activity-qualified referrals

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement REF-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Use opaque random invitation token scoped to network, hashed at rest, expiry and usage limit. Bind referrer once at membership creation; no self-referral or retroactive reassignment without audited correction. Referral state registered -> qualifying -> mature -> rewarded/denied; separate milestone rows unique(referral, milestone). Proposed shares 20/30/50 percent for first eligible settled trade, sustained activity with distinct counterparties, 30-day retention. Registration pays zero. Hold until reversal/dispute window or approved maturity; use ABU checks and RWD atomic posting.
```text
on closed eligibility window:
 for referral in pending:
   for milestone in ordered_milestones:
     if qualified and not previously_awarded:
       award via RWD with stable milestone event ID
```
Example total 500 minor units: 100,150,250; inactive signup earns 0. No multi-level commissions. API POST invitations, GET referrals/me with aggregate status, no disclosure of invitee private trades. Tests: self referral, expired token, duplicate signup, circular trades, reversed qualifying event, concurrent milestone evaluation, privacy. Rationale: reward sustained economic participation, not recruitment volume.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Staged subsidy for active members, not recruitment commission.

## Use case
Inactive signup pays zero; qualified trade and retention earn staged awards.

## Integration flow
Membership invitation → MKT activity → ABU → ECO/RWD; GOV policy.

## Developer do's and don'ts with rationale
Hash tokens and stable milestone IDs; never reward signup alone or disclose invitee trades, to prevent farming and privacy leakage.

## Constraints and limitations
Activity not proof of unique identity; attribution disputes possible.

## Failure modes and recovery
Expired token no attribution; reversed trade defers/corrects; duplicate returns original.

## Negative acceptance examples
Test self-referral, token reuse, concurrent milestone, reversal and privacy.
