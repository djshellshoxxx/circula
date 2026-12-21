# Circula integration inventory

Source baseline `58b6b7eb03266fae5a50a31c4d9204a86ff899b8` on main, 2026-12-20 UTC. The delta below tracks the integrated worktree. Historical source pins in individual models still identify their original evidence. [Product requirements](../TRACEABILITY.md), [owner decisions](../DECISIONS.md), [protocol authority](../protocols/TRACEABILITY.md) and [module digests](../protocols/interface-contract.json) remain authoritative. This inventory makes no release claim.

## Dependencies and ownership

- Protocol owns CPS contracts, schemas, synthetic cases and Python oracles. Money → capacity and lifecycle → acceptance → ledger reconciliation. Audit and durable retry records share the posting transaction.
- Rust owns portable kernels → cryptographic adapters → offline verification and WASM. The HTTP client depends on CPS-017 and the Go API contract. Only the service can authorize writes. The portable kernel has no persistence.
- Application owns Go service, operator commands, API, web and browser checks. Protocol changes require shared fixtures before integration. The application retains its existing ledger.
- Integration owns the [runner](../../scripts/run-protocol-conformance.sh), CI and generated traceability. Run from a clean checkout with `bash scripts/run-protocol-conformance.sh --with-rust`. A digest check covers file identity only. A passing fixture covers only the represented case.

## Protocol evidence

L1 means prose, L2 means registered machine artifacts, L3 means an executable rule, L4 means an independent implementation of the represented rule. Each row describes partial coverage. No complete volume has been independently qualified at all four levels. The L2 registry now lists artifacts for 17 of 20 volumes (85% presence, 0% fully qualified). No approved per-volume rule denominator exists.

| CPS | L1 | L2 | L3 and L4 evidence to run | Remaining boundary |
|---|---|---|---|---|
| 000 | Master draft | Contract and schema | Python and Rust digest checks | Compatibility and migration qualification |
| 001 | Money in 002 | Money model | Go, Python and Rust amount cases | Full portability qualification |
| 002 | Normative ledger | Mutual credit and acceptance | 34 acceptance steps across Python, Rust and SQLite Go, plus snapshots | Additional crash and concurrency schedules |
| 003 | Transition recovery | State model and graphs | Rust matrices and Python oracle | Full command authorization |
| 004 | Capacity recovery | Arithmetic model | Python, extracted SQL, Rust projection and Go boundaries | Full storage reachability |
| 005–007 | Mixed approved direction and draft economics | Activity, controller, reward and budget | Pure Go, Python and Rust arithmetic | No production activation |
| 008–009 | Draft | Pending | No cross-language qualification | Sponsorship and economic trust policy |
| 010 | SEC-026 | Signal window and key cases | 32 cases in Python, Rust and Go with SQLite | Wider abuse eligibility remains a proposal |
| 011 | SEC-011 | Dual control | 34 cases in Python, Rust, WASM and Go with SQLite | Recovery semantics and full pending lifecycle |
| 012 | Decision guards | Dispute decision schema and cases | 46 cases in Python, Rust, WASM and Go service tests | High-impact and elected reviewer semantics |
| 013 | Normative audit, proposed checkpoints | Audit chain | Go, Python and Rust audit vectors | Operational rollback and recovery qualification |
| 014 | Export privacy | Admission and disclosure | 43 cases in Python, Rust and Go | Full archive and erasure qualification |
| 015 | Network access | Scope and binding | 96 cases in Python, Rust and Go | MFA, revocation and lifecycle remain with host |
| 016 | Durable settlement | Failure schedule | Go SQLite rollback at 14 writes and commit, retry after reopen, schema 23 upgrade and historical witness checks. Rust ledger and WASM projection share the migration trace | Power loss and alternative storage qualification |
| 017 | Normative API | Minor-unit schema and cases | 35 cases × 3 profiles in Python, Go and Rust. 95 successful live operations | Additional input, authentication and version combinations |
| 018 | Draft | Pending | Experimental simulator | Discretionary simulation deferred |
| 019 | Conformance profile | 16 module rows | Python checks registered entry points against CI | Independent qualification |

The [conformance profile](../protocols/conformance-profile.json) identifies the implementation tests. The registry pins 90 files across 17 modules including the profile. The Rust CLI counts 324 rule cases and 90 digest checks separately by suite. Additional workspace tests exercise the newer guards.

## Implementation measures

At `f1fc24a4`, [TestRustClientLive](../../internal/api/rust_client_live_test.go) observed a successful response for **95/95** OpenAPI method and path pairs. The previous temporary trace measured 55 live at `0126583`. The mandatory check now compares the production Go mux templates with [OpenAPI](../api/openapi.yaml) and fails on missing successes. It excludes mocks, setup, independent Go checks and health. The Rust example uses synthetic credentials, the built-in HTTP transport on loopback and a caller-supplied curl transport over verified TLS for the session workflow. After reopening three SQLite databases, the test compares table snapshots and verifies the four network ledgers and audit chains plus platform audit chains.

The live workflows include credit reservations, dispute reversal retry after restoring capacity, role changes, closure, departure, cookie-only calls and authorized downloads. Operation coverage does not qualify every response, combination of permissions, archive projection, external deployment, TLS implementation or network failure. Operator approvals remain in Go. The recovery fixture makes no appointment.

The [settlement trace](../protocols/settlement-compatibility-vectors.json) starts with a synthetic schema 23 debit and a reserved proposal. Go migrates forward, checks that the legacy debit stays explicitly unverified, enforces current write scope and retry identity, posts the second debit with a witness and replays after restart without republishing audit. Rust replays both postings from genesis. WASM evaluates supplied balances, capacity and transitions. Only Go tests persistence. No claim covers every historical schema, downgrade, physical power failure or replacement store.

The local locked workspace at `f1fc24a4` passed 236 Rust tests. Counts exclude the separate live Go harness and WASM runtime. They measure the selected tests, with no release qualification.

| Crate | Tests passed | Pass rate |
|---|---|---|
| core | 45/45 | 100% |
| econ | 27/27 | 100% |
| crypto | 64/64 | 100% |
| verify | 11/11 | 100% |
| client | 60/60 | 100% |
| wasm | 15/15 | 100% |
| conformance | 14/14 | 100% |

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
| 090–095 | Exports | 5/6 (83.3%), FR-095 stays partial: ledger and member golden fixtures, configurable per-export size/duration bounds (`export-max-bytes` 32 MiB, `export-max-duration` 30 s) with pre-spool authorization and operator metrics are implemented and focused-tested (PR #183); formal hosted size and duration thresholds remain a product decision (OQ-FR-3) and full-suite qualification is deferred |

## PR reconciliation before #180

No open standalone issues were returned. The 14 open PR heads were reviewed by scope. Existing drafts remain subordinate to owner decisions.

| PR and head | Integration decision |
|---|---|
| #167 4a1e58a8, #178 ccd8428c | Main already has protocol and cross-platform work. Keep the active audit-chain and activity suites instead of parallel draft formats. Repair remaining Windows handle lifetime separately. |
| #174 4ea52a2c | Recover unique regression cases, retain main's existing equivalents. |
| #83 af54887a, #85 0d480a5b, #107 b8cb63bf, #177 145e6cec | Preserve holds and superseding main implementations. No recovery-policy or economic activation. |
| #163 67900e8a, #179 4fa5f908 | Expansion and future roadmap drafts remain separate. |
| #169 92d8271d, #170 c36d2744, #171 f2c2c061, #172 e508d11a, #173 437350b9 | Independent dependency updates. Keep locked versions for this comparison. |

## Post-merge reconciliation

The `58b6b7eb` inventory contained 12 open PRs, zero open standalone issues and no open PR review threads. #167 at `4a1e58a8` retains supplemental draft activity and audit evidence. Keep the integrated suites and their independent qualification limits. #174 at `4ea52a2c` already has its relevant password behavior and regression cases represented on main. No wholesale donor merge is needed.

The [application handoff](https://github.com/djshellshoxxx/circula/tree/af675cccfa9d9f21c006dfceb8cb715ac63ce495/reconciliation/2026-12-19-main58-hygiene) identified the OPS-004 fixture issue. The integrated [app PR #181](https://github.com/djshellshoxxx/circula/pull/181) at `2405cbd7` constructs the original three examples at runtime while keeping QA-043 active. The shared CPS-016 fixture is registered once for the service, SDK and WASM checks. The coordinator branch stays separate.

Remaining work includes rollback evidence and machine models for unregistered volumes. Owner decisions in section 6 still govern independent recovery approval, objectors, temporary appointment powers, high-impact dispute thresholds and signal retention classes. Keep commercial terms unpublished and retain AGPL-3.0-only defaults.
