# CPS-010 activity signals

This draft recovers only the [SEC-026](../specs/09-security-privacy.md) rules adopted in the [owner decisions](../DECISIONS.md) and implemented at `07e89270a834386acccdd4c9766603370d94c1c0`. A signal prompts human review. It cannot block or change a trade, establish wrongdoing or determine reward eligibility. [Expanded abuse eligibility](CPS-005-010-economics.md) remains separate.

## Evaluation

Signals ship off. Use the network policy at the triggering event. Administrators can configure each threshold from 1 through 1,000. The [domain implementation](../../internal/domain/signals.go) bounds the velocity window to 1–10,080 whole minutes and the reciprocal window to 1–365 whole 24-hour days. The [fixtures](signal-vectors.json) exercise these bounds without prescribing settings.

For either rule, use server time in Unix milliseconds. Count same-network trades with the relevant timestamp strictly after `now - window` and at or before `now`, including the triggering event. Exclude adjustment and reversal rows. The [queries](../../internal/store/sqlite_signals.go) apply no current-state filter.

* After a proposal, count trades created by the proposer, using proposal time regardless of which side proposed or whether the trade completed.
* After a trade completes, count completed trades between its two accounts, using completion time. Sum both directions. A reciprocal signal requires at least one trade in each direction.

Raise a signal only when enabled, eligible and strictly above the configured threshold, subject to the uniqueness check below. Equality produces no signal.

## Recording once per period

The count slides with each event. Deduplication uses fixed periods aligned to the Unix epoch. Compute the UTC period start as `floor(now_ms / window_ms) * window_ms`, rounding down even before the epoch. A boundary instant starts a new period.

The [database](../../internal/store/migrations/0027_activity_signals.sql) enforces uniqueness by network, kind, member, other member and period start. Velocity uses the proposer and a null second member. Reciprocal uses member IDs in ascending lexical order. A matching row suppresses a repeat even after resolution. Threshold and window length do not participate in the key. Insert atomically and ignore duplicate keys.

The [service](../../internal/service/signals.go) evaluates in a savepoint within the trade command. Failure rolls back the signal work and leaves the trade unaffected. Only same-network administrators and dispute reviewers outside the named parties receive review notices. Authorization, resolution, retention and erasure remain service responsibilities.

## Conformance inputs

The [schema](signal-vector.schema.json) describes synthetic projections for [independent evaluation](conformance/test_signal.py). Network N is current and X is unrelated. Each party label identifies a member and its corresponding account. The history already includes any triggering row. Each row contributes at most once. Its signed `age_ms` is now minus proposal time for velocity or now minus completion time for reciprocal, where incomplete rows have no relevant completion time. Negative ages denote future events. Prior keys use canonical member order and encode absent members as empty strings.

The expected raw count, normalized members and period start are diagnostic values even when the service would skip evaluation or find a one-way pattern. Only `raised` denotes a new signal. These diagnostics confer no access to member activity.
