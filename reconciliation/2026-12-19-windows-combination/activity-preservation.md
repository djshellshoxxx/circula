# Activity corpus preservation map

Pinned source review from PR #167 `4a1e58a8a421b297892bc59306d70876bfe79b16` to main `3cd1b8867f91a1ccd04c6de137f24cd919dac09b`. This maps source assertions and records potential porting work for the existing protocol owner.

The 48 old rows contain 25 validation and 23 scoring cases. Main has 24 rows, an `input` envelope and a breakdown/error output contract. The Rust reader requires exactly 24. All 48 old rows need translation to the current format. Ten validation rows directly map to fixed main negative cases. Fifteen lack a direct validation-only counterpart; many underlying rules appear in model logic or package tests.

| Old validation group | Current disposition |
| --- | --- |
| Empty version, negative listing, trade over maximum, listing equal/above trade, zero counterparty/item bonuses, invalid numerator 0/equal denominator, zero listing cap | Ten corresponding fixed negative rows in main. |
| Valid fixture | Covered by current scoring requests. |
| All-minimum and all-maximum policies | Preserve explicit shared boundary cases. Existing Go/Rust package boundary coverage has differing breadth. |
| Informational aggregate listing predicate false | Preserve adoption boundary; this is outside current output fields and is not an enforced policy rule. |
| Listing above maximum, zero trade, bonuses above maximum, denominator zero/above maximum, repeat count below zero/above cap, listing cap above maximum | No exact fixed counterparts. Validation logic remains represented; retain selected explicit portable boundary cases. |
| First violation among multiple bad fields and trade-range before listing/trade ordering | Preserve explicit fixed precedence cases. |

| Old scoring group | Current disposition |
| --- | --- |
| Empty events, worked example, listing cap | Direct fixed counterparts. |
| Zero repeat cap and minimum policy | Main covers zero weights/repeats together; retain the exact minimum-policy case if needed. |
| Half and 9/10 decay examples | Main covers iterative truncation and cap semantics with different inputs. |
| Self trades and ignored events | Shared fixed cases retain behavior. |
| Listing earns no item bonus before a trade of the same item | Main Unicode fixture retains this sequence. |
| Case and NFC/NFD identities | Main fixed corpus retains NFC/NFD distinction; explicit case and simultaneous distinct-counterparty assertions merit preservation. |
| Independent counterparties and shared item across counterparties | Main package/generated coverage retains semantics; preserve explicit fixed shared-corpus cases. |
| Listings outscore repeated trades and repeated same item | Preserve owner-decision examples and the informational predicate separately from activation. |
| Listing with counterparty, trade without counterparty, unknown kind, malformed ignored event, empty scored member | Direct fixed negative counterparts. |
| Empty event member | Package tests retain rejection; direct fixed corpus case absent. |
| Empty item | Main covers an ignored member's empty item; preserve the scored-member variant if useful. |
| Invalid policy before malformed event | Implementation order is represented; preserve a simultaneous-failure shared fixture. |

Main's independent activity evaluator is embedded in `activity_qualification.py`. The missing historical `activity_reference.py` filename does not establish evaluator loss. Preserve caller event order, raw identifiers, aggregate counts after caps and separate owner adoption for numeric policies, scorer wiring and score-to-reward integration.

No tests, implementation, schema adoption or source-owner takeover were performed in this review.

[Old corpus](https://github.com/djshellshoxxx/circula/blob/4a1e58a8a421b297892bc59306d70876bfe79b16/docs/protocols/activity-vectors.json) · [Main corpus](https://github.com/djshellshoxxx/circula/blob/3cd1b8867f91a1ccd04c6de137f24cd919dac09b/docs/protocols/activity-vectors.json) · [Main Go tests](https://github.com/djshellshoxxx/circula/blob/3cd1b8867f91a1ccd04c6de137f24cd919dac09b/internal/econ/activity_test.go) · [Rust tests](https://github.com/djshellshoxxx/circula/blob/3cd1b8867f91a1ccd04c6de137f24cd919dac09b/sdk/rust/crates/circula-econ/src/activity.rs)
