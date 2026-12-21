# CPS-004 capacity: reservation projection recovery

Status: recovered partial contract; executable synthetic SQL evidence, not approved new policy. Baseline `29a2a2714bf426e642245fa445b905baaa4a36a9`. Existing specifications remain authoritative. No runtime, schema, economic policy or architecture changes.

## Typed contract and arithmetic

Amounts and balances are signed int64 minor units; the approved policy amount maximum in internal/domain/policy.go is 2^50, and cached balance magnitude is bounded by 2^62. Limit magnitudes are nonnegative. A limit override is optional; its expiry is optional. EffectiveLimit chooses the override if present and (expiry absent or now strictly before expiry), otherwise the default. At expiry equality the default is in force. The system payer is exempt from the hard credit limit, but not the separate balance bounds. No new default is specified here.

For network N, payer account A, member M and server time t (SQL timestamp in milliseconds), the recovered reservation projection is:

R = sum(amount for rows where network=N AND payer=A AND status=proposed AND kind=trade AND expiry>t AND creator=M).

SQL joins payer account by ID to obtain M. Empty sum is zero. Null expiry does not satisfy the strict comparison. SQL or scan errors propagate; the query has no arbitrary-precision fallback. Incoming requests by the other party reserve nothing. This distinction is explicit in current source; the older DOM-012/DAT-018 wording about reservation on successful proposals and transient accepted status requires reconciliation rather than silent normative amendment.

The current displayed availability is B + L - R (may be negative); pending incoming amounts do not add to it. Proposal arithmetic compares availability with amount for a pay proposal, or amount plus same-pair live request sum for a request; request count and overall proposal count gates are additional. Acceptance uses current balance and current effective limit, **without** subtracting reservations. For positive amount x, member payer requires B-x >= -L, after separate payer and payee bounded addition guards in postTx. These are recovered arithmetic components only; identity, lifecycle, policy, rate limits, storage errors and authorization are not replaced by this projection.

| Predicate in recovered SQL | Include only when |
|---|---|
| Network | Same network |
| Payer | Same payer account |
| Status | proposed |
| Kind | trade |
| Expiry | Strictly later than t |
| Creator | Payer's member |

Invariants for the bounded synthetic profile: an excluded row cannot increase R; a qualifying row contributes its amount; R is zero on the empty set; expiry equality is excluded; requests from another member do not reserve; other networks and payers do not contribute. Exact summation is asserted only for representable fixture totals.

## Source traceability

| Source at baseline | Blob SHA | Relevant contract |
|---|---|---|
| internal/store/sqlite_account.go | 9dba57afde0209a8f10a20757aa90c4fb9d2da43 | ReservedOutgoing, PendingIncoming |
| internal/domain/types.go | f4a5e6559ca3546f4f9c4772ccf2debb3e9d9f4d | Account.EffectiveLimit |
| internal/domain/policy.go | 1ecc85839de9dbc447405ab54d5174ed0a896a2e | MaxPolicyAmount |
| internal/domain/money.go | c7bed73265fce64bcb47cd27d5e9ea5bb0833329 | MaxBalance, AddBounded |
| internal/service/accounts.go | dcf1fb329c1c77491a7405bc1c8ac58ffa2473d6 | balanceView |
| internal/service/transactions.go | a12649452aa843d9e664594b981c88bd738e6c57 | proposal arithmetic |
| internal/service/posting.go | 7b053ae72012cd320f8551082d65da7b079f1ad6 | checkCapacity, postTx |
| docs/specs/03-domain-model.md | 256c55369e704dceec14771c4f0ffddfdabd9b73 | DOM-007/008/012/014/032 |
| docs/specs/06-data-ledger-audit.md | bc07123780f6ef48f33ad49703218a6df3c4bb19 | DAT-018 |

## Executed checkpoint, 2026-12-15

Run from a pinned checkout with Python and jsonschema installed: `python docs/protocols/conformance/reservation_qualification.py`.

Actual local Python 3.13.5, jsonschema 4.26.0, SQLite 3.46.1: full source file reconstructed and Git blob matched; source mutation rejected; exact extracted SQL and Python oracle matched 15 fixed and 2,000 seeded generated fixtures. Six single-predicate SQL mutations detected; six invalid fixture values rejected (including bool and integral float). Draft 2020-12 embedded row schema checked. An earlier explicit extracted-only invocation passed the same bounded corpus, but is not counted as additional independent coverage. Runner blob b2253bcbdab5582a3a7d08994bb582bab2cbbe5b. All fixture identifiers synthetic.

The harness uses synthetic SQLite tables, one fixed observation instant and small bounded batches, not production migrations/driver or full transaction authorization. Schema validates Python objects, not a strict JSON wire decoder. Exact source pin applies to the SQL file only; other sources above were read for reconciliation. No native Go, independent review, full-module storage or concurrency result claimed for this new runner. The source-pinned full-file profile is the default; extracted-only is explicit and weaker.

Previous direct SUM qualification at a5a60b40 is independently replayed per [coordinator report](https://github.com/djshellshoxxx/circula/blob/9f575f14b81e45b056925c9d2151605670be2765/reconciliation/2026-12-15-cps-direct-sum-independent/README.md): 3,015 comparisons, five overflow controls, two cancellation observations; this is not production-schema qualification.

Next: portable standalone JSON contracts/schema and vectors for effective limit, proposal/reservation and posting guards; strict wire and native Go adapter; production schema and error-path reachability for aggregation. Do not mark CPS-004 complete or expand normative policy.

## Portable arithmetic checkpoint, 2026-12-15

`capacity-model.json` and `capacity-model.schema.json` define the recovered bounded arithmetic profile as typed positional vectors with canonical decimal strings (avoids precision loss in JavaScript). Timestamp ticks are synthetic ordered instants, not a wire timestamp format. Null override or expiry means absent. The effective limit is selected using strict time comparison; available = balance + limit - reserved; need = amount + same-pair request sum for requests, otherwise amount. Proposal output is only the arithmetic predicate available >= need, not a complete service authorization. Posting output is the first failing arithmetic guard in payer bound, payee bound, non-system credit order; system bypasses only the last guard. Posting does not subtract reservations. Limits and amounts are bounded by the profile, both balances by +/-2^62, and the amount is positive. Unrepresentable available/need are rejected by the harness as out of profile, not asserted to be rejected by production Go. No new economic policy or runtime behavior is specified.

Run `python docs/protocols/conformance/capacity_qualification.py` from the draft checkout (Python and jsonschema required; no new application dependencies). Actual local Python 3.13.5 and jsonschema 4.26.0: schema definition and model passed; 14 fixed expected-output vectors passed; 2,000 seeded generated cases satisfied algebraically rearranged predicates; 14 negative controls passed (five strict wire, four schema, four semantic range/profile, one type-sensitive result mutation). Generated checks are not independent differential execution; no fresh Go, production storage, full authorization or independent reviewer claim. Model strict decoder rejects duplicate keys, all JSON numeric tokens, non-finite tokens and invalid UTF-8. Schema itself is loaded with the standard JSON parser. Source identifiers were reconciled against six baseline connector reads, not automatically rehashed by the runner. Full-file checkout failed DNS. No policy activation.

Locally executed Git blob IDs: model d53389f0e4feb776b95cfa27fe241f080d331449; schema 8313ecf2464e34bf42f921866727269bb8a18698; runner b30dd3fac877aa096c5edf289db536431d595c74. Published blobs matched before ref update.

Independent reservation SQL replay is complete within its existing bounded profile: [coordinator report](https://github.com/djshellshoxxx/circula/blob/bf32134245d3b1ad668ce941144956d978faf643/reconciliation/2026-12-15-cps-reservation-independent/README.md) records 2,015 positive comparisons, six predicate mutations, six invalid fixtures and source refusal. This does not qualify new capacity vectors. The preceding PR head 106203c7 had [ordinary e2e setup failure](https://github.com/djshellshoxxx/circula/actions/runs/49613634442/job/152789441541): external Ubuntu Microsoft feed HTTP 403 before browser tests. No workflow changes or rerun here.

Registry now records CPS-004 as partial (five of twenty partial, zero fully qualified). Next: native source-bound Go capacity adapter and independent replay, explicit arithmetic overflow boundary observations (including request-sum and availability), formal invariants and diagram model; then CPS-002 mutual-credit vectors and production-schema error propagation. The previous approved specifications remain authoritative.
