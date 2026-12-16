# Economic incentive: activity weighting (draft)

Status: **draft, not wired, not activated.** The code is in `internal/econ/activity.go`.
Nothing in the service, API, ledger, database or UI calls it.

## Approved direction (owner, 2026-12-16)

This is the relative direction only:

- Listings carry **lower** weight than purchases and sales.
- Purchases and sales carry the **same medium** weight.
- Trading with an **additional unique counterparty** increases the score.
- **Unique people** (counterparties) and **unique items** get greater emphasis.
- **Repeated activity with the same counterparty** shows diminishing returns.

The goal is to reward genuine, active participation rather than raw counts.

## Parameters are owner-supplied

No numeric weight has been approved. The package defines **no default policy**.
`ActivityPolicy` has no defaults, and the test fixtures in `activity_test.go` are
not policy. `ActivityPolicy.Validate` checks only:

- the ordinal rules: `0 <= ListingWeight < TradeWeight`, `NewCounterpartyBonus > 0`,
  `UniqueItemBonus > 0`, `0 < RepeatDecayNum < RepeatDecayDen`, a non-empty `Version`,
  and `MaxListingsCounted >= 1` (zero is invalid, so the owner must state the bound);
- implementation safety bounds (`MaxPolicyValue = 2^31-1`, `MaxRepeatsCap = 2^20`,
  `MaxListingsCap = 2^20`), which keep int64 sums from overflowing. These are not policy.

Violations return a `*PolicyError` that matches `ErrActivityPolicy` under `errors.Is`.

## Scoring rules (as implemented)

- Units are integer points. Arithmetic is integer only, with truncation toward zero
  and checked int64 sums that return `ErrOverflow`.
- Events are processed in the order the caller gives. The caller must sort by time.
- `Score(policy, member, events)` scores one member. Events for other members are
  ignored and counted in `IgnoredEvents`.
- Every event is validated, including ignored ones. Malformed events return
  `ErrInvalidEvent`.
- Self-trades (counterparty equals member) score zero and are counted in
  `SelfTradesRejected`.
- A listing scores `ListingWeight`. A purchase or sale scores `TradeWeight` before
  decay.
- The first trade with a counterparty adds `NewCounterpartyBonus`.
- A repeat trade with the same counterparty scores the previous repeat's points times
  `RepeatDecayNum / RepeatDecayDen`, truncated. Repeats numbered above
  `MaxRepeatsCounted` score zero.
- The first accepted purchase or sale involving an item adds `UniqueItemBonus`.
  **Listings never earn the item bonus and do not add to `UniqueItems`.** Decision
  recorded 2026-12-16 in response to review: before this change, listings counted
  for items, so 10 distinct listings with no trades scored as much as trading.
- Listings are capped per scoring window. Only the first `MaxListingsCounted` listings
  score `ListingWeight`; later listings score zero and are reported in
  `CappedListings`. Listing points are therefore at most `MaxListingsCounted * ListingWeight`.
  The cap value is owner-supplied.
- The cap bounds listing points, but it does not make listings score below trades in
  every case. Repeat trades with one counterparty and item are themselves bounded
  (decay, then `MaxRepeatsCounted`), so a fixture with `ListingWeight` 5, `TradeWeight` 6,
  `NewCounterpartyBonus` 7, `UniqueItemBonus` 50, `MaxRepeatsCounted` 0 and
  `MaxListingsCounted` 20 scores 20 listings at 100 and 20 same-counterparty, same-item
  trades at 63. Listings can outscore repeated trades for large N. Keeping
  `MaxListingsCounted * ListingWeight < TradeWeight` would prevent this, but it is a
  further constraint that the owner has not approved. It is an open decision (see below).
- `Total = ListingPoints + TradePoints + CounterpartyBonus + ItemBonus`. The
  `ScoreBreakdown` reports each component.

## Tests

- `TestActivityPolicyValidateOrdinals` covers the ordinal and bound rules.
- Property tests run over a deterministic grid of valid fixture policies:
  one listing is below one trade, three new counterparties beat three repeats with
  one counterparty, three new items beat one item repeated, and the repeat
  contribution is strictly below the first trade and never increases.
- `TestListingsBeyondCapScoreZero` and `TestListingCapBoundsPointsAcrossGrid` check that
  listing points are `min(n, cap) * ListingWeight` and that the excess is reported.
- `TestOverflowUnreachableWithinValidateBounds` asserts by arithmetic that `ErrOverflow`
  needs more than about 1.4e9 events under Validate bounds. It does not drive `Score` to
  the error, because that needs more events than a test can hold.
- Regression tests for the review findings: `TestListingsDoNotEarnItemBonus` (listings
  earn no item bonus) and `TestDistinctListingsScoreBelowDistinctTrades` (N distinct
  listings score below N distinct trades for every fixture policy).
- `FuzzScore` checks the breakdown identities for arbitrary policies and events.
- `TestPackageStaysPure` still enforces no floats, clock, randomness, I/O or project
  imports in non-test files.

## Activation gate (required before any use)

1. The owner supplies every `ActivityPolicy` value and records the decision in the
   decision log. This document does not record one.
2. The score is not used for rewards until the reward path is specified and reviewed.
   It stays behind a feature gate that is off by default.
3. Events are sourced from the ledger in a replay-safe, time-ordered way.
4. The weighting is reviewed against the ECO/RWD/SIM specifications in
   `docs/specs/expanded`, including caps and the budget model in `internal/econ`.
5. **Sybil and wash-trade resistance is a prerequisite.** The scorer does not defend
   against this. It treats each distinct `Counterparty` string as a new counterparty,
   with no identity check or normalisation. A member can create fresh counterparty
   identities and trade with them, or trade back and forth with one account, to collect
   `TradeWeight + NewCounterpartyBonus + UniqueItemBonus` per pair. Before activation,
   all three of these must be specified, implemented outside this scorer, and reviewed:
   - counterparties are counted only from verified distinct persons, supplied by the
     caller (the scorer never decides identity);
   - a minimum trade value, so that a trade below it does not count as a trade or
     earn bonuses;
   - a reviewer release: a named reviewer signs off on the sybil and wash-trade controls
     before the score is used for anything.
   Until then the score must not be used for rewards.
6. Listing-volume decision: the owner supplies `MaxListingsCounted`. The owner also
   decides whether to add the constraint `MaxListingsCounted * ListingWeight < TradeWeight`,
   which would make one trade outweigh all capped listings (see "The cap bounds listing
   points, but..."). Record the decision with the owner-supplied policy.
