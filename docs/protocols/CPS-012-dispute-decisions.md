# CPS-012 — Dispute decisions and reviewer independence

Recovered partial contract, version `0.1-draft`, baseline `7ace3f1fa39778db3a3cd224fd7818edd74bf954`.
This covers fresh initial decisions and decisions on requested re-reviews under DOM-018, DOM-038, FR-076, DEC-014 and AUD4-F02. The [vectors](dispute-vectors.json), [schema](dispute-vector.schema.json) and [independent evaluator](conformance/test_dispute.py) exercise the guards before posting. They confer no authority. Reviewer elections and additional reviewer thresholds remain outside this contract.

## Inputs and authority

Resolve all facts from a consistent, network-scoped snapshot inside the serialized command. Never accept role or conflict assertions from a client. Authenticate, require write scope and check the network freeze first. Fail closed on missing evidence or a failed history lookup. In the following order apply these tests.

1. Refuse with `forbidden` for missing required administrator MFA, inactive membership, or absence of both lasting reviewer and administrator authority. A break-glass administrator alone cannot decide. An independently held reviewer role still qualifies.
2. Refuse with `forbidden` until the person's latest credential reset or recovery plus 259200000 milliseconds. Equality ends the cooldown. Changing roles cannot shorten it.
3. Apply [CPS-002 §7.1](CPS-002-mutual-credit.md) using `dispute.resolve` or `dispute.rereview.decide`. A replay returns the referenced decision. The remaining rules concern fresh commands.
4. Load the network's dispute and original transaction. A missing or invalid dispute ID returns `not-found`. Re-review requires a still-requested re-review, otherwise return `invalid-transaction-state`.
5. Refuse with `forbidden` if the decider is a party, creator, acceptor or author of **any** reversal of that transaction. Search the complete history by original transaction and actor before limiting results. The opener is a party and cannot decide. Re-review also excludes the original reviewer.
6. For every administrator who ever reset this person's credential, inspect their memberships in this network. Apply the transaction conflicts and opener exclusion to each. For re-review also exclude the requester and original reviewer. Any conflict returns `forbidden` even after cooldown. Never return these identities to a caller as part of the refusal.

## Response and amount

Require rationale nonempty after trimming Unicode White_Space and at most 2000 Unicode scalar values **before** trimming. Invalid text returns `validation-failed`.

On initial resolution compute the response deadline using the immutable policy version bound at dispute opening. A missing policy is an internal error. A submitted response or a time at or after the deadline satisfies the gate without a waiver. Otherwise require an explicit waiver or return `invalid-transaction-state`. Its trimmed reason must contain 1–500 scalar values or return `validation-failed`. Audit a waiver only when relied upon.

Let R be the original amount minus all posted reversals. Money uses signed 64-bit minor units. Any outcome or input amount outside the following table returns `validation-failed`.

| Command | Outcome | Input | Reversal |
|---|---|---|---|
| Resolve | dismissed | 0 | 0 |
| Re-review | confirmed | 0 | 0 |
| Either | upheld | 0 or R | R |
| Either | partially_upheld | 1 through R inclusive | input |

An initial decision requires an open or under-review dispute. Re-review with R = 0 and upheld outcome fails with `invalid-transaction-state`. Re-review with a positive reversal requires a network open for posting and no other live dispute on this trade. Failure returns `invalid-transaction-state` and preserves the request. Confirmation alone does not post.

## Commit boundary

Use [CPS-002 §8](CPS-002-mutual-credit.md) for compensating transactions and credit checks. An initial reversal blocked by credit limits records the decision as `posting_pending`, leaves the trade disputed and writes no entries. A retry must independently authorize the actor and use the recorded amount. A failed re-review reversal rolls back the decision. Commit any reversal, history, notification, decision, required audits including a separate reversal audit, and retry record together. A refusal commits no changes.

## Fixture conventions

Each independent case assumes valid identifiers, scope, an unfrozen network, ready dispute state, fresh key and complete lookup results. The outcome `allowed` predicts reversal amount and whether waiver evidence is required. It stops before settlement. For synthetic inputs only, omitted booleans are false, omitted conflict arrays empty, absent recovery means no reset time on record, and absent rationale means `ok`. The roles array represents effective grants, with `admin` excluding break-glass-only authority. Conflict arrays represent the union of applicable conflicts for the decider and reset performers separately. `response_due_ms` is deadline minus current time, default zero. A supplied `waive_reason` sets the waiver flag. `network_inactive` covers failed trading availability checks, independent of the freeze check.

Source mapping at the pinned baseline in `internal/service/` includes `principal.go` (role checks), `recovery.go` (cooldown and reset performers), `disputes.go` (independence), `disputes_deadlines.go` (policy binding), `disputes_decide.go` (resolve and retry), `disputes_response.go` (re-review), `dispute_reversal_audit.go` (reversal audit) and `validate.go` (text bounds). See also `internal/domain/statemachine.go` for status transitions.
