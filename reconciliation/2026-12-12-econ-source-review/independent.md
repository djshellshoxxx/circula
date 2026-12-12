# Independent economic-core source review

Commit `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`.

Reviewed every production/test file under `internal/econ` and `internal/econ/sim`, including shipped scenario. Read CONTRIBUTING/conventions, applicable HANDOFF/TODO incentive entries, and scanned DECISIONS. Full pinned blobs and SHA-256/Git identities are in `source-bindings.json`; long historical documents are archived fully although only applicable sections were assessed. Expanded specs are absent from pinned main; PR #163 remains unadopted. No Go, compiler, application, CI, remote mutation or source edit was performed. Unrelated dirty files were not used or changed.

## ECON-IR-01 — P2: hash encoding permits distinct valid policies to share an input hash

Location: `internal/econ/controller.go`, InputHash category loop and following breached-name sequence (approximately lines 342–373); Policy.Validate ID checks (84). Call path: Step validates inputs, calls InputHash, then emits one change per category. IDs permit arbitrary nonempty bytes and breached names have no character restriction. There is no category count or terminator before the breached-name trailer. A category record can be reinterpreted as that trailer. This is an encoding ambiguity, not a cryptographic SHA-256 collision.

Concrete synthetic counterexample, derived from source:

1. Both policies use version 1 and tuning StepCapBP=500, DeadbandBP=0, AlphaNum=1, AlphaDen=1, MinWindows=1, MinCohort=1. Both snapshots have WindowEnd="d", no observations, and pause false. States are their respective NewState results.
2. P has category C: ID `"\x00"`, target 0, direction RaiseBelowTarget, gain 0, bounds [20,20], no guardrails.
3. Q has identical C followed by D: ID `"\x00\x00"`, target 655360 (`10 << 16`), direction RaiseBelowTarget (1), gain 88, bounds [20,20], no guardrails. IDs are ascending, all validation bounds are satisfied, and initial weights are 20.
4. Q has no breached signals. P has exactly two true breached keys: K1 = nine NUL bytes followed by byte 1 (10 bytes); K2 = concatenation of eleven big-endian int64 words `[20,20,0,20,0,0,0,0,0,0,0]` (88 bytes). K1 and K2 are distinct and K1 sorts first.

After the common header and C record, Q emits:

`put(2) | two NUL ID bytes | put(655360) | put(1) | put(88) | K2`

P emits:

`put(2) | put(10) | K1 | put(88) | K2`

These are byte-identical: the two NUL bytes plus the first six target bytes equal put(10); the last two target bytes plus put(1) equal K1. K2 in Q comprises lower, upper, guardrail count, weight, previous error, HasPrev, windows, observation presence/value/cohort, and final zero breached-name count. Both policies and both missing-observation Steps are accepted under 64-bit validation, yet candidates have different category counts (one versus two changes) and identical InputHash. This contradicts the source's same-hash/same-run statement and policy-content binding.

Root independently executed a Python serialization MODEL and reported equal 329-byte streams, SHA-256 `5a524bf4d9bb7b7dcedc6702d6187b21a6086e2f95606f6863ba99e36d9a6c4e`. I read `/workspace/scratch/95ea9c3691cf/econ-review-20261212/hash-model.py` and independently checked its field ordering, widths, sorting, policy/state acceptance and counterexample against pinned source. I did not execute that model or Go; the Python result is supporting model evidence, not native/product reproduction.

Suggested correction: prefix the category sequence with its count and bump the hash format/domain version; regress this distinct-category-count ambiguity. Current content-mutation tests retain category count. This package is unwired; ordinary printable IDs do not exercise the example. No live exploitation or activation claim is made.

## ECON-IR-02 — P3: accepted warmup can exceed the counter ceiling

Location: `internal/econ/controller.go`, Validate tuning checks and Step Windows increment/warmup comparison. Validation accepts every positive int MinWindows, while Step saturates Windows at `int(^uint32(0)>>1)` = 2147483647.

Source counterexample on a 64-bit target: any otherwise valid policy with MinWindows=2147483648 validates and NewState succeeds. Qualifying observations cannot raise Windows above 2147483647, so it remains below MinWindows forever and every observation stays ReasonWarmup. A short boundary illustration starts an accepted state at Windows=2147483647; one qualifying Step already shows the permanent freeze. This is architecture-bound: that MinWindows cannot be represented by a 32-bit int. Default seven-window tuning is unaffected.

Suggested correction: reject MinWindows above the intentional counter ceiling or align that ceiling with accepted tuning. Existing warmup tests use 1/default 7 and fuzz state clamps Windows to 0..100. This is configuration validation, not a recommendation for policy values.

## Remaining assessment and limits

No further concrete correctness finding was established for reward arithmetic, valid-budget transitions, validated-scenario ledger safety, rolling pair history, deterministic PRNG usage, scenario loading or wide top-decile arithmetic. Exact products, bounded moves and budget preservation from valid state are supported by inspection; no test passes are claimed.

Trade-based participation, two-counterparty maturity, all-completed-trade pair history, iteration order, honest-only churn and daily immediate settlement are model choices. Pair history counts completed trades even when rewards are deferred; tests explicitly expect continuous daily rings never to earn again. Changing that requires a modeling/spec decision. Budget.Release lacks Settle's invalid-state guard, but no invariant break from valid state was found. PrevErrorBP lacks range validation, but no reachable valid-state failure was established and arithmetic overflow fails closed.

The purity guard is selective source coverage, not a general proof. Replay tests cover equal inputs, not persisted scheduling/deduplication. Funding, caps, targets, adoption, activation, real-store atomicity and scheduler qualification remain separate HOLD gates. This review authorizes none of them.
