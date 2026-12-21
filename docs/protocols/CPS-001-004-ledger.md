# CPS-001–004 — Mathematics, mutual credit, transactions and capacity
Version 0.1-draft; recovered from LED-1..7 and domain/service source.

## Arithmetic
Amounts use signed 64-bit integer minor units; trade amount positive. Decimal precision 0..4. Parsing rejects signs, exponents, excess fractional digits and overflow. Cached balance magnitude bounded by 2^62. Aggregate verification must avoid intermediate overflow. No floating point for money.

## Invariants
LED-1: transaction entry sum and network balance sum equal zero.
LED-2: entries append-only; corrections are compensating transactions.
LED-3: cached balances equal sums of entries.
LED-4: both posting legs atomic; identical valid retry returns original result.
LED-5: non-system debit cannot worsen balance below negative effective limit; incoming credits improving an over-limit account allowed. System account exempt from credit limit, not balance bounds.
LED-6: state-changing commands and required audit events commit together.
LED-7: integer money.

## Settlement transition
Given authorized acceptance of a valid proposed trade, within one serialized write unit:
1. Resolve network, parties, current policy and current accounts; recheck authorization and state.
2. Validate positive amount and both resulting balance bounds; check payer effective limit.
3. Allocate ledger sequence; insert equal opposite entries and posting-credit evidence; update cached balances.
4. Mark completed, record status event and fix dispute deadline using policy in force.
5. Caller records required audit and idempotency record in same unit; commit or roll back all effects.
A reversal is a new compensating transaction, not mutation of original entries. Refusal leaves financial state unchanged. Uncertain commit requires reconciliation and retry semantics, not blind reposting.

## Worked example
A=0, B=0, A limit=100, amount=100 -> A=-100, B=100, sum=0. A further debit of 1 is refused. Incoming credit of 1 improves A to -99. Example assumes valid authority and no other policy restrictions.

## Qualification gaps
Full lifecycle transition table, error precedence, exact canonical idempotency encoding, expiry and uncertain-commit vectors require source reconciliation. Storage failure qualification L9 remains open. Sources: docs/specs/00-conventions.md, 03-domain-model.md, 06-data-ledger-audit.md; internal/domain/money.go, internal/service/posting.go; docs/plans/circula-completion-matrix.md.
