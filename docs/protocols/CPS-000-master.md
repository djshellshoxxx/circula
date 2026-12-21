# CPS-000 — Master and portability contract
Version 0.1-draft. Recovery, not adoption.

## Authority
Existing docs/specs/00-conventions.md through 13-assumptions-risks-decisions.md, docs/DECISIONS.md and approved owner decisions control. A conflict is a review finding, not permission to silently change behavior. Record source revision, requirement ID, implementation, test and execution evidence separately. Draft expanded PR #163 is not adopted merely by reference.

## Profiles
Ledger: stateful accounting, authorization, audit and atomic persistence.
Economics: pure policy computation and reward arithmetic; no production activation implied.
Simulation: synthetic offline experiments, not evidence of real-world efficacy.
Integration: adapters provide authenticated identity, time, identifiers and storage without bypassing invariants.

## Portability contract
Use explicit typed inputs, outputs and errors. Pure calculations have no clock, network, storage or hidden global state. Inject necessary capabilities into stateful subsystems. Preserve atomic security boundaries; never expose posting legs as independent financial commands. Specify units, integer bounds, rounding, canonical ordering, serialization and failure semantics. Avoid requiring Go or SQLite in normative behavior. Use existing API first; no new SDK or language implementation without a justified mission.

## Lifecycle
Recovered -> reconciled -> reviewed -> owner-approved -> implementation-qualified -> independently conformant. These are distinct states. Version behavior changes explicitly; maintain migration and compatibility notes. Do not claim certification based on source citations or tests merely existing.

## Scope
No product rewrite, package moves, new runtime dependencies, feature activation, license changes or release changes. Preserve existing application and ongoing missions.
