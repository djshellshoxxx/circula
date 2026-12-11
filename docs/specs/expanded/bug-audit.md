# Detailed defect audit and regression management

Status: proposed engineering qualification extension; existing core specifications and release gates remain authoritative. Numerical thresholds are proposed and require calibration/approval.

## Method
Review changed and adjacent code by subsystem: domain invariants, state transitions, integer arithmetic, nil/empty inputs, errors, concurrency, cancellation, time boundaries, retries, transaction scope, cache consistency, migrations, serialization, API compatibility, accessibility and documentation. Use go vet, race detector, existing lint and vulnerability checks, targeted coverage and manual review. Compare implementation to authoritative specs; distinguish actual defect from missing requirement.
## Defect record
ID, severity, affected requirement, revision, reproduction, expected/actual, impact, root cause, proposed fix, regression test, reviewer and closure evidence. States suspected -> reproduced -> fixed -> verified -> closed; rejected with reason. No closure from code change alone.
## Example
Reward event recorded outside posting transaction: crash causes duplicate on retry. Reproduce with injected failure, move event and posting into same atomic unit, verify both crash boundaries and concurrent retry.
## Priorities
Critical: unauthorized credit, tenant leak, irreversible loss; high: reproducible settlement/recovery failure, security bypass; medium: bounded functional defect; low: cosmetic/documentation. Severity is impact-based, not number of occurrences.
## Do / don't / constraints
DO preserve failing fixture, test root cause and related paths, independently review high-risk fixes. DON'T suppress errors, weaken assertions, catch panics as normal success, or refactor unrelated modules during urgent repair. Coverage is a diagnostic, not proof. Unreproduced findings remain suspected; unavailable environment remains unverified.
## Gate
No unresolved critical/high defects in affected release scope; all fixed defects have regression evidence; known lower risks documented and accepted by authorized owner.
