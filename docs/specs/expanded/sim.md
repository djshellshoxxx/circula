# Economic simulation

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement SIM-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Implement offline Go command or test harness consuming versioned JSON scenario and seed. No production writes or real member data. Agents have credit limit, balance, trade propensity, inventory, retention and security adoption; events include join, trade proposal, settlement, dispute, referral, reward, policy evaluation. Use same pure controller and reward arithmetic as production; ledger model checks conservation after each event. Stable event ordering (time, sequence), seeded PRNG, deterministic output excluding wall-clock timing.
```text
for day in horizon:
 generate events(seed, population, day)
 for event in ordered_events: apply(event); assert_invariants()
 aggregate_closed_day()
 evaluate_controller()
 emit metrics and policy decisions
```
Scenario matrix: 100/1000/10000 members, 30/90/365 days, baseline fixed rewards vs adaptive with paired seeds; growth, decline, low liquidity, concentration, collusion, budget exhaustion, delayed disputes, missing metrics, privacy adoption shock. Run at least 20 seeds per selected release scenario; report median and tail outcomes, not cherry-picked successes. JSON output includes scenario hash, seed, commit, violations, gross rewards, completed trades, activation, retention, concentration, weight changes. Example: 100 members, 20% colluding, budget 10000 units/day; assert spending <=10000 and zero ledger violations. No production activation solely from simulation; require shadow evaluation and owner-approved targets. Tests: reproducibility, baseline equivalence when gain zero, cap enforcement, event ordering, deliberately broken invariant detection. Rationale: distinguish economic hypotheses from demonstrated outcomes.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Wind tunnel for economic policy using synthetic agents and paired seeds.

## Use case
Compare static and adaptive rewards under declining activity and collusion.

## Integration flow
ECO/RWD pure functions + ABU/MKT assumptions → SIM evidence → GOV/QAE.

## Developer do's and don'ts with rationale
Publish seeds, assumptions and adverse outcomes; never tune on final holdout or claim simulated gains prove real-world causation. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Simplified agents omit rare shocks and strategic behavior.

## Failure modes and recovery
Invalid scenario rejects; invariant violation fails with reproduction; timeout marks incomplete.

## Negative acceptance examples
Repeat seeds; inject broken accounting; test zero gain and holdout.

## Optimization extension
The [economic optimization specification](economic-optimization.md) defines candidate generation, paired seeds, Pareto objectives, scarcity, fairness, holdout validation and simulator self-tests. Its proposed parameters are experimental, not production policy.
