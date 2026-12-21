# CPS-011 adjustment dual control

This bounded decision profile recovers [DEC-013](../DECISIONS.md) and [SEC-011 D1, D6 and D10–D13](../specs/addenda/SEC-011.md) at `07e89270a834386acccdd4c9766603370d94c1c0`. It covers the economic gate before posting or proposing an administrator adjustment. Approval independence, pending expiry, departure settlement and dispute resolution have separate rules.

## Inputs and scope

The service MUST resolve the current policy, active administrator count and posting history within one serialized write unit. The [vectors](dual-control-vectors.json) use synthetic, already authorized member administrators and at least one active administrator. An operator case represents an authorized system command under break-glass. Clients cannot supply these facts as proof of authority.

Amounts are positive decimal strings in minor units up to 2^50. The network threshold T has the same bound and may be zero. For an adjustment reversal use the valid amount after resolving a full reversal to the remaining balance. For a raise use the positive difference from the effective member limit, default limit or signup grant in force, including an increase caused by removing an override. A decrease or unchanged value bypasses this gate.

## Decision order

1. Zero disables the gate. A positive T with a single remaining administrator **still** requires a second administrator for an adjustment above T. In that case a direct call returns `approval-required` and the request path returns `invalid-transaction-state`. No pending item is created.
2. The rolling cap, adjustment reversal and limit-raise rules apply only with T positive and at least two active administrators. Otherwise the remaining commands pass.
3. For a raise, a single step greater than T returns `approval-required` for a member administrator. A platform operator uses the audited `credit-limit` or `network-limits` workflow. Smaller steps do not accumulate. Operator authorization remains mandatory.
4. For adjustments and adjustment reversals, an amount above T crosses the gate immediately. Otherwise sum the qualifying history below and cross the gate when the sum exceeds T minus the amount. Equality passes.
5. Crossing the gate returns `approval-required` for `direct` and `reverse`. A large reversal requires a separately requested opposite adjustment with the audit reason linking the original. A `request` crossing the gate returns `pending`, meaning an audited request with no posting. All other cases return `pass`, which permits further service checks. No result alone authorizes a ledger mutation.

## Rolling history

Use the same network and posting administrator, with completion strictly later than server time minus 24 hours. The nonnegative `age_ms` in this profile is elapsed milliseconds since posting. Exactly 86,400,000 ms is outside the window. The SQL lower bound does not prescribe handling of clock regressions in this profile.

Count absolute amounts of direct credits, direct debits and reversals whose original transaction is an adjustment. Reversals count against the reversing administrator even if the original adjustment required two administrators. Never net amounts. Exclude trades, trade reversals and adjustments posted through a pending approval. Propagate storage and signed 64-bit aggregation errors and abort the write. Missing `same_network` and `same_admin` mean true in the fixtures. Missing `operator` means false.

The [schema](dual-control-vector.schema.json) constrains the fixture shape. The [evaluator](conformance/test_dual_control.py) checks monetary bounds and results. Source evidence comes from [adjustments](../../internal/service/adjustments.go), [running totals](../../internal/service/dualcontrol_totals.go), [SQLite history selection](../../internal/store/sqlite_pending_adjustment.go) and [service tests](../../internal/service/dualcontrol_totals_test.go).
