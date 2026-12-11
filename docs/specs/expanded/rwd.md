# Reward accounting and budget

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement RWD-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Use existing system account as counterparty through authorized adjustment posting, subject to explicit incentive sub-budget; do not add an independent balance or bypass LED-1..7. System account unlimited credit capacity is NOT unlimited incentive authority. Policy must specify authorized funding, maximum outstanding commitments and period caps; disabled until approved. Store reward_event(network,id,member,source_kind,source_id,rule_version,amount,state,posting_id), unique(network,member,source_kind,source_id,rule_id); budget(network,period,limit,committed,spent,version). Rule identity remains stable across versions. All money int64 minor units; intermediate products checked with wide integer arithmetic.
```text
store.Update:
 authorize event and network
 if event exists: return original result
 verify settled source and eligibility
 amount = floor(base * weight_bp * privacy_bp * quality_bp / 10000^3)
 amount = min(amount, member_remaining, category_remaining, budget_remaining)
 if amount <= 0: record denied; return
 reserve budget; post equal debit/credit through service
 record reward and audit; convert reservation to spent
```
Example base 1000, weight 11000, privacy 12500, quality 8000 => 1100 minor units, capped to 700 if budget remaining 700. Reversals use authorized compensating entries, never mutate postings; if debit would violate member credit limit, record reviewable outstanding recovery, do not force debit. Budget spent is gross unless governance explicitly permits recycling. API concept GET /api/v1/networks/{id}/rewards/me returns event state and reason; internal award command not publicly callable. Errors: budget_exhausted, source_ineligible, policy_stale, overflow. Tests: concurrent final budget unit, retry after crash, cross-network source, policy replay, reversed trade, restore, sum zero. Rationale: separate authorization from accounting capacity.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Authorized transfer from system account, not free money; pending eligibility is not spendable.

## Use case
700-unit award debits system and credits member; two concurrent awards compete for remaining budget.

## Integration flow
PRV/REF/MKT events → ABU → ECO weight → RWD → ledger; DSP corrections.

## Developer do's and don'ts with rationale
Use atomic budget/posting/audit and stable IDs; never edit balance cache, use floats or reset entitlement on policy change. These boundaries preserve the stated trust and correctness guarantees; deviations require documented review.

## Constraints and limitations
Conservation does not ensure sustainability; budget can deny valid award; reversal may exceed capacity.

## Failure modes and recovery
Crash before commit rolls back; retry after commit returns original; overflow rejects; recovery debit exceeding limit defers.

## Negative acceptance examples
Inject failures between writes; restore and replay; test final budget unit race.
