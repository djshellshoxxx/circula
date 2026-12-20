# Circula integration inventory

Source baseline `3cd1b8867f91a1ccd04c6de137f24cd919dac09b` on main, 2026-12-20 UTC. The delta below tracks the integrated worktree. Historical source pins in individual models still identify their original evidence. [Product requirements](../TRACEABILITY.md), [owner decisions](../DECISIONS.md), [protocol authority](../protocols/TRACEABILITY.md) and [module digests](../protocols/interface-contract.json) remain authoritative. This inventory makes no release claim.

## Dependencies and ownership

- Protocol owns CPS contracts, schemas, synthetic cases and Python oracles. Money → capacity and lifecycle → acceptance → ledger reconciliation. Audit and durable retry records share the posting transaction.
- Rust owns portable kernels → cryptographic adapters → offline verification and WASM. The HTTP client depends on CPS-017 and the Go API contract. Only the service can authorize writes. The portable kernel has no persistence.
- Application owns Go service, operator commands, API, web and browser checks. Protocol changes require shared fixtures before integration. The application retains its existing ledger.
- Integration owns the [runner](../../scripts/run-protocol-conformance.sh), CI and generated traceability. Run from a clean checkout with `bash scripts/run-protocol-conformance.sh --with-rust`. A digest check covers file identity only. A passing fixture covers only the represented case.

## Protocol evidence

L1 means prose, L2 means registered machine artifacts, L3 means an executable rule, L4 means an independent implementation of the represented rule. Each row describes partial coverage. No complete volume has been independently qualified at all four levels. The L2 registry now lists artifacts for 11 of 20 volumes (55% presence, 0% fully qualified). No approved per-volume rule denominator exists.

| CPS | L1 | L2 | L3 and L4 evidence to run | Remaining boundary |
|---|---|---|---|---|
| 000 | Master draft | Contract and schema | Python and Rust digest checks | Compatibility and migration qualification |
| 001 | Money in 002 | Money model | Go, Python and Rust amount cases | Full portability qualification |
| 002 | Normative ledger | Mutual credit and acceptance | 34 acceptance steps across Python, Rust and SQLite Go, plus snapshots | Durable adapter, crash and concurrency qualification |
| 003 | Transition recovery | State model and graphs | Rust matrices and Python oracle | Full command authorization |
| 004 | Capacity recovery | Arithmetic model | Python, extracted SQL, Rust projection and Go boundaries | Full storage reachability |
| 005–007 | Mixed approved direction and draft economics | Activity, controller, reward and budget | Pure Go, Python and Rust arithmetic | No production activation |
| 008–010 | Draft | Pending | No cross-language qualification | Sponsorship, participation and incentive policy |
| 011 | Draft | Pending | Go governance | Recovery semantics |
| 012 | Decision guards | Dispute decision schema and cases | Python and Rust preflight, Go service tests | High-impact and elected reviewer semantics |
| 013 | Normative audit, proposed checkpoints | Audit chain | Go, Python and Rust audit vectors | Operational rollback and recovery qualification |
| 014–016 | Security and storage boundaries | Pending | Go authorization and restore tests, Rust backup primitives | Export, identity and durable recovery contracts |
| 017 | Normative API | Minor-unit schema and cases | 35 cases × 3 profiles in Python, Go and Rust | Remaining live paths and version migration |
| 018–019 | Draft | Pending | Conformance harness implemented | Independent qualification and deferred simulation |

## Implementation measures

The Rust workspace has seven crates. The client has typed methods covering 95 of 95 distinct OpenAPI method and path pairs. At `0126583`, a temporary instrumented copy of the Rust request builder counted the paths emitted by the client tests and the live Go handler example. Matching HTTP methods and templated paths gave 85 in mock tests and 55 live (57.9%), with 95 in the union. Health is outside that denominator. This measures operation reach, not every input, authentication mode or response. The ongoing CI gate runs the tests without request tracing. For the other crates no approved feature denominator exists. Use per-crate passing test counts at the exact revision, never a percentage of source files. Core covers accounting and transitions, econ covers unwired arithmetic, crypto covers audit, backup and signatures, verify covers offline checks, WASM exposes selected evaluators and conformance checks the shared cases. None has release qualification.

The generated application matrix contains 65 FR rows. Counting only status beginning with “built” and a test citation yields 64/65 (98.5%) with recorded implementation evidence. This excludes requirements outside FR, including authentication and recovery security gates. It does not measure test passes or end-to-end readiness.

| FR range | Feature | Recorded built with test citation |
|---|---|---|
| 001–006 | Networks | 6/6 |
| 010–017 | Membership | 8/8 |
| 020–025 | Discovery and listings | 6/6 |
| 030–038 | Trading | 9/9 |
| 050–054 | Balance and history | 5/5 |
| 060–069 | Administration | 10/10 |
| 070–078 | Disputes | 9/9 |
| 080–085 | Audit | 6/6 |
| 090–095 | Exports | 5/6 (83.3%), FR-095 partial |

## PR reconciliation at baseline

No open standalone issues were returned. The 14 open PR heads were reviewed by scope. Existing drafts remain subordinate to owner decisions.

| PR and head | Integration decision |
|---|---|
| #167 4a1e58a8, #178 ccd8428c | Main already has protocol and cross-platform work. Keep the active audit-chain and activity suites instead of parallel draft formats. Repair remaining Windows handle lifetime separately. |
| #174 4ea52a2c | Recover unique regression cases, retain main's existing equivalents. |
| #83 af54887a, #85 0d480a5b, #107 b8cb63bf, #177 145e6cec | Preserve holds and superseding main implementations. No recovery-policy or economic activation. |
| #163 67900e8a, #179 4fa5f908 | Expansion and future roadmap drafts remain separate. |
| #169 92d8271d, #170 c36d2744, #171 f2c2c061, #172 e508d11a, #173 437350b9 | Independent dependency updates. Keep locked versions for this comparison. |

Next dependencies are broader live interoperability, durable settlement and rollback evidence, and machine models for unregistered volumes. Owner decisions in section 6 still govern independent recovery approval, objectors, temporary appointment powers, high-impact dispute thresholds and signal retention classes. Keep commercial terms unpublished and retain AGPL-3.0-only defaults.
