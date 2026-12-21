# CPS-016 — Settlement atomicity and durable retry

Recovered draft 0.1 at `07e89270a834386acccdd4c9766603370d94c1c0`. This profile covers ordinary trade acceptance under [CPS-002](CPS-002-mutual-credit.md). It adds no economic rules.

Start with two active members, zero posted balances and one unexpired payer proposal for 60 minor units. The credit limit covers the transfer. The payee accepts with a fresh retry key. Hold time, actor, network, operation, key and transaction fixed throughout the trace.

1. For each logical write in [the vector](atomicity-vectors.json), fail the unit after that effect and before commit. Also fail commit itself after all effects have succeeded. Every failed attempt must return an error, leave the proposal, reservation and all durable settlement state unchanged, and publish no audit event. No ledger sequence or retry key is consumed.
2. Reopen durable state. Retry without the fault. Commit one completion at sequence 1, two opposite entries, balances of −60 and +60, historical credit evidence, status history, notification, one audit event with both party links and the chain head, and one retry record. Publish the audit event only after commit.
3. Reopen again and repeat the acceptance within the retry lifetime. Return the same completed transaction and sequence. Durable state remains identical and no second event is published. The ledger must reconcile.

The failure points describe logical effects. Adapters may group writes differently and must demonstrate equivalent external outcomes. Optional activity signals are outside this profile. A clean reopen exercises persisted state. Power loss, torn writes and recovery from corrupted storage require separate evidence.

Source anchors at the revision above are `internal/service/{transactions,posting,idempotency}.go`, `internal/store/{sqlite,sqlite_audit}.go` and LED-4/LED-6. The Go mirror `TestCPSSettlementAtomicity` uses SQLite after-write faults, a deferred commit constraint, and the nonvolatile row projections in `internal/testutil/boundary.go`. The [schema](atomicity-vector.schema.json) requires all fourteen failure points.
