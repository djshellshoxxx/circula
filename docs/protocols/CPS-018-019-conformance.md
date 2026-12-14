# CPS-018–019 — Simulation and conformance
Version 0.1-draft.

Simulation is synthetic, deterministic for identical scenarios, and shares pure controller/reward arithmetic. Current model includes honest and colluding agents, churn, pair eligibility and ledger checks. Do not equate simulated activity with real-world efficacy. Compare fixed/adaptive policies using paired seeds; report assumptions, adverse cases, budget, retention, concentration and invariant failures. Planned matrix: 100/1000/10000 members, 20 seeds; not executed here. Add sensitivity and alternative behavioral models before economic claims.

## Vector format (initial reward profile)
JSON object with protocol, version, vectors. Each vector has id, input, expected. Monetary int64 fields encoded as decimal strings; factors integer basis points. Expected success includes uncapped, amount and binding (empty string means none); expected failure includes error (input or overflow). These are proposed interchange labels, not existing API error codes. Reject malformed schema and out-of-range integers before evaluation. No claim that an adapter exists yet.

## Acceptance
Recover expected outputs from normative rules and independent calculations, not solely implementation output. Include normal, boundary, invalid, overflow, replay, cap ties and fault cases. Run existing Go implementation against vectors, then independent evaluator; compare exact values and errors. Record source SHA, vector version, runtime, command, seed, counts and failures. Test harness must detect deliberate defects. Stateful profiles additionally require authorization, concurrent posting, crash and restore tests. Never infer current passes from historical logs.

Initial vectors are hand-derived from source and existing tests; no runner or execution evidence included. Next: schema, independent evaluator, controller vectors, ledger state sequences and CI integration under separate reviewed implementation work.
