# Adaptive economic controller

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement ECO-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Use a pure Go controller; no direct ledger access. Inputs are network-scoped daily aggregates: active members / eligible members, completed non-reversed trades / eligible proposals, activated referrals / mature referrals, 30-day retained members / cohort, traded minor units / mean positive balances (undefined when denominator zero), and confidential versus public completion rates. Suppress cohorts below 20 (proposed); missing observations freeze affected weights. Exclude rewards, adjustments, reversals and flagged artificial trades from volume. Use UTC closed windows and immutable input snapshots.
Policy: target and direction per metric, weight in basis points (5000–20000), gain in basis points, daily relative step cap 500 bp, deadband 200 bp, EWMA alpha 2/15, minimum seven complete days. These are simulation defaults. Use checked integer/rational arithmetic and deterministic rounding toward zero. No floating point in reward calculation. For each category use a governance-defined primary metric and guardrails, not a universal objective. Freeze increases when budget, dispute or abuse guardrails breach. Compare public/confidential cohorts using completion rates and minimum samples, not raw listing counts.
```text
for category in sorted(policy.categories):
  if missing_or_small_sample(category): continue
  error = direction * (target - observed)
  smoothed = (2*error + 13*previous_error)/15
  delta = clamp(gain*smoothed/10000, -weight*500/10000, weight*500/10000)
  if abs(smoothed)<deadband: delta=0
  if guardrail_breached: delta=min(delta,0)
  next = clamp(weight+delta, lower, upper)
persist candidate(snapshot_hash, policy_version, next)
```
Store controller_run(network, window_end, policy_version, input_hash, prior_run, candidate, status) unique per network/window/version. Scheduler catches up closed windows in order; never retroactively changes awarded rewards. Shadow mode records candidates only. Activation uses compare-and-swap on policy version; crash/retry returns same run. Emergency pause freezes increases and prevents new reward commitments.
```mermaid
flowchart TD
 A[Closed aggregate window] --> B{Sufficient data?}
 B -->|No| C[Freeze weight]
 B -->|Yes| D[Compute bounded candidate]
 D --> E{Guardrails pass?}
 E -->|No| F[Freeze increases]
 E -->|Yes| G[Shadow or approved activation]
```
Example: weight 10000, target 7000, observed 4000, gain 2000, smoothed error 3000 gives raw +600, capped +500 => 10500. Tests: replay identical snapshot; missing data; negative direction; overflow; concurrent scheduler; policy change during run; no reward posting from controller. Rationale: bounded feedback is inspectable and reversible; avoid opaque ML until causal evidence exists.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Thermostat for participation, not a central bank. Observes closed aggregate windows and adjusts prospective incentives.

## Use case
Declining trade completion raises weight gradually; rising disputes freeze increases.

## Integration flow
GOV bounds → SIM validation → ECO candidate → RWD active weight; MKT/REF supply outcomes.

## Developer do's and don'ts with rationale
Use deadbands, checked arithmetic and static baseline; never optimize raw signups or change balances, because feedback can amplify abuse. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Sparse cohorts, delayed data and correlation limit effectiveness; no growth guarantee.

## Failure modes and recovery
Missing data freezes weight; stale policy discards candidate; crash replays window; oscillation pauses controller.

## Negative acceptance examples
Alternate extreme observations for 365 days; assert bounds and pause race.

## Economic optimization dependency
Use [economic optimization](economic-optimization.md) to select candidate controller parameters offline. Never optimize live production rewards without governance-approved bounds, shadow evaluation and rollback.
