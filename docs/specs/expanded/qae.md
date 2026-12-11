# Extended qualification and release gates

Status: engineering design proposal; P2 extension, not an MVP scope change. Requirement QAE-001 (proposed new namespace; reconcile against existing IDs before adoption). Normative baseline: [00](../00-conventions.md), [architecture](../05-architecture.md), [ledger](../06-data-ledger-audit.md), [security](../09-security-privacy.md). Existing rules prevail on conflict. API paths and schema names below are design contracts to reconcile with existing implementation, not claims of deployed endpoints.

Maintain requirement-to-test matrix with ID, implementation path, test name, commit, environment, result and artifact. Status: pass, fail, skipped, unavailable, not run; only pass with evidence qualifies. Run existing make check plus targeted Go unit/race, SQLite integration, browser and privacy-network tests, fuzz, stress, simulation and independent review. Test migration from supported prior schema, backup/restore, interrupted writes and rollback of feature flags. Feature flags default off for unqualified optional features; core release scope unchanged.
Release gates: zero LED-1..7 violations; no unresolved critical/high security findings; all mandatory acceptance tests pass on release candidate; no cross-network leaks; no duplicate rewards; no unauthorized budget changes; no silent plaintext fallback; documented crypto parameters and independent review; accessibility evidence; operational runbook. Example evidence record {requirement:"RWD-001",commit:"<sha>",test:"TestConcurrentBudget",result:"pass",artifact:"<CI URL>"}; placeholders are schema examples, never evidence. Fuzz corpus retained with seeds; stress report includes hardware, duration, concurrency and errors. Independent reviewer verifies tests exercise real implementation, not mocks alone. Rerun affected gates after changes; final candidate integration tests mandatory. Rationale: green CI alone does not prove feature readiness.

## Delivery and evidence
Implement behind a disabled-by-default feature gate where applicable. Reconcile existing code and decisions, add migrations only where needed, implement service and authorization before UI, add tests for each acceptance case, independently review and update traceability. Record unresolved policy decisions; do not enable production behavior before approval and qualification. No cross-network data access; audit state changes atomically; preserve existing ledger invariants and idempotency.

## Feature definition and mental model
Evidence system, not test-count scoreboard.

## Use case
Unit tests pass but Tor unavailable: optional feature unqualified; ledger regression blocks release.

## Integration flow
All specs → traceability/CI/review → QAE → GOV activation.

## Developer do's and don'ts with rationale
Pin commit/environment and retain seeds; never weaken assertions or substitute mocks for required integration, because evidence must match actual behavior.

## Constraints and limitations
Tests cannot prove absence of bugs; external review may remain necessary.

## Failure modes and recovery
Flake investigate; missing artifact unverified; changed revision rerun; critical finding blocks.

## Negative acceptance examples
Inject failed invariant; audit skips; verify evidence links and restore prior schema.

## Mandatory extended qualification references
Apply [QA/QC](qa-methodology.md), [fuzz/stress](fuzz-stress.md), [security/red/blue audits](security-audits.md), [bug audit](bug-audit.md) and, for economic behavior, [simulation optimization](economic-optimization.md). Record applicability, evidence and blockers for each feature. No unverified test may be counted as a pass.
