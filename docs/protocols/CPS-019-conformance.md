# CPS-019 — Conformance evidence

The [profile](conformance-profile.json) records the checks selected for each module in the [interface contract](interface-contract.json), excluding this index itself. The [schema](conformance-profile.schema.json) requires explicit Python, Node, Go and Rust evidence fields. A row describes a bounded claim. An empty array means no direct entry point recorded for that language or no separate vector file. A model may contain its own cases.

## Reading and maintaining the profile

Python, Node and vector paths are relative to this directory. Go and Rust use repository-relative test paths followed by `#` and a test function name. The profile names representative implementation tests and all module conformance scripts registered in the contract. It leaves adapter builds, WASM smoke checks and live client workflows to the [runner](../../scripts/run-protocol-conformance.sh).

Run `bash scripts/run-protocol-conformance.sh --with-rust` from the repository root as in the [CI job](../../.github/workflows/ci.yml). The [profile check](conformance/test_profile.py) compares module IDs, volumes, vectors and scripts against the contract, checks that named tests still exist, and checks the runner's discovery and invocation lines. It runs during Python discovery. It cannot establish that a test exercises every rule, that no test is skipped, or that a particular revision passed CI.

When a module changes, update its row, registry, pinned digests and runner together. Record the tested revision, command, toolchain versions, cases, skips and failures in the execution record. Treat missing evidence as unverified. Keep experimental economic checks separate from adopted behavior.

## Independent implementation evidence

Derive expected results from the applicable specification and independent calculations. Execute the same admitted inputs in each implementation and compare exact results, error codes and durable effects within the stated boundary. Include negative controls that fail on incorrect outcomes. Document any omitted cases, trusted inputs and adapter substitutions. Arithmetic agreement alone cannot establish authorization, persistence, restart safety or production readiness. For example, CPS-016 exercises interrupted SQLite settlement in Go. A Rust storage adapter would need its own evidence for those effects.
