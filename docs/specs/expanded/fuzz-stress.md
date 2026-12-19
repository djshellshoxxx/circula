# Fuzz, property, stress and resilience qualification

Status: proposed engineering qualification extension; existing core specifications and release gates remain authoritative. Numerical thresholds are proposed and require calibration/approval.

## Fuzz design
Use native Go fuzz targets for API decoders, amount arithmetic, policy parser, listing transitions, reward event IDs, proof/ciphertext envelope parsers, key metadata and backup import. Seed valid minimum/maximum inputs, malformed UTF-8, duplicate JSON keys, truncated records, overflow, wrong network and replay. Assert no panic, unbounded allocation, unauthorized mutation or ledger invariant failure. For cryptographic libraries use published vectors and bounded parser fuzzing; do not claim random bytes establish cryptographic soundness.
Example commands (adapt target names to repository): go test -race ./...; go test ./internal/... -run TestLedger; go test ./path -fuzz=FuzzRewardEnvelope -fuzztime=10m. Persist minimized failing corpus and regression test. Proposed PR budget 60 seconds per affected target, nightly 10 minutes, release 60 minutes for critical targets; report actual executions/time, not assumed coverage.
## Property and model testing
Generate sequences of propose/accept/cancel/expire/reverse/reward/restore and compare with independent reference model. Assert LED-1..7, unique rewards, budget bounds, no cross-network state, inventory nonnegative, legal transitions and idempotency after every event.
## Stress matrix
On documented hardware use 1/10/50/100 concurrent clients, mixed reads/writes, 1/10/100 networks, hot-account contention, last-item races, reward-budget contention, crypto queue saturation, backup during writes, disk-full and restart. Ramp 5 min, steady 30 min, burst 5 min, recovery 10 min; release soak 24h proposed. Record throughput, p50/p95/p99 latency, errors, memory, CPU, SQLite busy time, queue depth and invariant verification. Compare baseline on same hardware; proposed ordinary trade p95 <=1.2x baseline under crypto saturation, zero unauthorized effects, no unbounded memory growth. Calibrate capacity targets before activation.
## Failure injection
Kill process before/after commit; interrupt migration; corrupt backup copy; simulate timeout, cancellation, clock skew, storage quota and worker death. Restore isolated snapshot and verify ledger and idempotency. Never fault-inject production.
## Do / don't
DO use synthetic data, bounded resources, reproducible seeds and independent oracles. DON'T stress shared production or equate high throughput with correctness. Stop on invariant violation, runaway resource use or unsafe environment. A finite run cannot prove absence of races or defects.
