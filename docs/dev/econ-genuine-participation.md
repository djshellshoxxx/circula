# Economic Participation & Anti-Manipulation (`internal/econ`) — Draft

Status: **draft, not wired, not activated.** New pure modules live in:

- `internal/econ/participation.go` (`participation_test.go`)
- `internal/econ/abuse.go` (`abuse_test.go`)
- `internal/econ/sim/participation_sim_test.go`

Nothing in the service, API, ledger, database, or UI calls these modules. Existing
`internal/econ/{arith,activity,controller,reward,budget,doc,purity_test}.go` and
`internal/econ/sim/sim.go` remain unchanged.

## 1. Design Goals & Non-Addictive Guarantees

The participation engine measures **genuine economic outcomes** rather than raw
engagement:

- Completed, settled trades above an explicit minimum value threshold
  (`MinTradeValueMinor`), excluding reversed, disputed, self, and unverified
  counterparty trades.
- Verified distinct counterparties and distinct traded items (delegated to
  `Score` in `internal/econ/activity.go`).
- Two-way circulation (`PurchaseCount > 0 && SaleCount > 0`) and a bounded
  `DiversityBP` (`0..10000`) combining unique partner breadth, unique item
  breadth, and buy/sell balance.
- Meaningful lifecycle milestones: `FirstTradeCompleted`, `Activated` (requires
  genuine settled trade with at least `MinDistinctPartnersForActivation >= 1`
  verified partners — signup or listings alone never activate), `Graduated`
  (requires `MinDistinctPartnersForGraduation >= 2`), and cooldown-gated
  `Reactivated` (`gap >= DormancyWindowDays` AND elapsed since last reactivation
  `>= ReactivationCooldownDays`).

No streaks, countdown timers, push-style compulsion loops, or raw engagement
vanity scores are modeled or encouraged.

## 2. Privacy & Authority Boundaries

- **Pure package rules (`TestPackageStaysPure`):** integer-only arithmetic
  (`int64` / `math/big`), truncation toward zero, overflow refusal (`ErrOverflow`),
  no floating point, no wall clock (`time`), no randomness, no I/O, and no
  project imports.
- **No invasive telemetry:** `SettledActivityRecord` and `TradeSample` use
  ledger-shaped attributes and monotonic integer day indices only. They never
  request IP addresses, device fingerprints, or private social graph data.
- **Identity separation:** `VerifiedDistinctPerson` is supplied explicitly by
  the caller; this package never adjudicates human identity (matching the
  activation prerequisite in `docs/dev/econ-activity-weighting.md`).
- **Cohort privacy floor:** `ComputeCohortParticipationMetrics(minCohort, reports)`
  suppresses all counts, rates, and mean diversity (`Suppressed: true`, all
  numeric fields `0`) whenever `minCohort < 1` or `len(reports) < minCohort`.
- **Minimal disclosure on abuse decisions:** `EligibilityDecision` separates
  `CoarseMemberReason` (`"qualified"`, `"under_review"`, `"ineligible"`) from
  `ReviewerCodes` (deterministic evidence codes reserved for authorized reviewer
  release). Members never receive other participants' graph details or ages.
- **No confiscation or silent bans:** ABU-001 outcomes only classify
  incentive/reward eligibility (`qualify`, `defer`, `deny`). Ordinary trade
  settlement proceeds normally and balances are never seized or frozen.

## 3. Policy Separation (No Invented Defaults)

Neither `ParticipationPolicy` nor `AbusePolicy` defines default production
values. Zero-value policies fail `Validate()`. Test fixtures in `*_test.go` are
synthetic examples only.

### `ParticipationPolicy` invariants

- `Activity.Validate()` passes.
- When `StrictAggregateListingCap == true`, enforces
  `MaxListingsCounted * ListingWeight < TradeWeight` (using `math/big`), ensuring
  no volume of listings can outscore a single genuine trade.
- `MinTradeValueMinor >= 1`, `MinDistinctPartnersForActivation >= 1`,
  `MinDistinctPartnersForGraduation >= max(2, MinDistinctPartnersForActivation)`.
- `DormancyWindowDays` and `ReactivationCooldownDays` in `[1, MaxParticipationWindowDays]`.
- `TargetPartnersForFullDiversity >= 1`, `TargetItemsForFullDiversity >= 1`,
  `MinCohort >= 1`.

### `AbusePolicy` & ABU-001 deterministic rule order

Evaluates `target` causally against deduplicated, valid, settled trades in
`(target.Day - RollingWindowDays, target.Day]` (future trades never alter past
decisions):

1. **Hard denies (`deny` / `"ineligible"`):**
   - `duplicate_or_replay` (`DuplicateOrReplayed` flag or conflicting same-`TxID` window entry)
   - `self_trade` (`Payer == Payee`)
   - `reversed_or_disputed`
   - `below_min_value` (`AmountMinor < minTradeMinor`)
2. **Explainable defers (`defer` / `"under_review"`):**
   - `insufficient_maturity` (either endpoint age `< MinAccountAgeDays`, or payee distinct counterparties `< MinDistinctCounterparties`, matching `internal/econ/sim/sim.go`)
   - `pair_limit_exceeded` (unordered pair count in rolling window `> MaxPairTradesPerWindow`)
   - `wash_trade_reciprocity` (reverse-direction trade within `WashAmountToleranceBP`; records `MatchedRingSize = 2`)
   - `circular_ring` (shortest directed cycle of length `3..MaxCycleLength` via deterministic sorted-neighbor BFS where every edge matches `target.AmountMinor` within `WashAmountToleranceBP`)
   - `dust_split_burst` (same payer sending `> MaxDustSplitTradesPerDay` trades on `target.Day` inside `[minTradeMinor, 2*minTradeMinor]`)
   - `listing_spam_only` (`memberListingCount >= ListingSpamMinListings` with zero prior settled trades for payee in the active window)
   - `sybil_cluster_isolation` (connected component of `>= 2` newbie accounts with latest age `<= CohortMaxAgeDays` and `>= 2` touching trades where internal trade share `>= MaxInternalClusterRatioBP`)
3. Otherwise **`qualify` / `"qualified"`**.

## 4. Verification Summary

- `internal/econ/participation_test.go`: policy validation, strict aggregate listing
  cap, exclusion precedence, signup/listing non-activation, lifecycle milestones,
  reactivation cooldown farming resistance, `DiversityBP` monotonicity, day-order
  determinism, overflow boundaries, and cohort suppression.
- `internal/econ/abuse_test.go`: policy validation, all hard denies, honest
  qualification and window deduplication, wash reciprocity tolerance boundaries,
  pair limits, 3- and 5-member circular rings (plus horizon and non-conserved
  negative tests), dust-split bursts, listing spam, Sybil closed newbie clusters
  vs honest newcomers, causal replay safety, and `MaxInt64` overflow checks.
- `internal/econ/sim/participation_sim_test.go`: seeded end-to-end simulation
  confirming honest diverse members achieve high `DiversityBP` and qualify,
  adversarial patterns are flagged without harming honest neighbors or ledger
  conservation (`sum == 0`, `net == 0`), and cooldown caps reactivation farming.

## 5. Unresolved Owner Decisions

1. **Numeric policy values:** Owner must supply and record all fields of
   `ActivityPolicy`, `ParticipationPolicy`, and `AbusePolicy` (including
   `MinTradeValueMinor`, `DormancyWindowDays`, `ReactivationCooldownDays`,
   `MinCohort`, `RollingWindowDays`, `MinAccountAgeDays`,
   `MaxPairTradesPerWindow`, `WashAmountToleranceBP`, `MaxCycleLength`,
   `MaxDustSplitTradesPerDay`, `ListingSpamMinListings`,
   `MaxInternalClusterRatioBP`, and `CohortMaxAgeDays`).
2. **Aggregate listing cap:** Decide whether production policy sets
   `StrictAggregateListingCap = true` (`MaxListingsCounted * ListingWeight < TradeWeight`)
   or leaves it relaxed (matching the open item in `docs/dev/econ-activity-weighting.md`).
3. **`DiversityBP` component weighting:** Current equal `1/3` combination of
   partner breadth, item breadth, and two-way buy/sell balance is provisional;
   confirm or replace with explicit owner weights.
4. **Dust-split band multiplier:** Current near-minimum band is fixed at
   `[minTradeMinor, 2*minTradeMinor]`; decide whether to parameterize the
   multiplier in `AbusePolicy`.
5. **Maturity and listing-spam subject symmetry:** Current implementation checks
   distinct counterparties and prior settled trades on `target.Payee` (matching
   `internal/econ/sim/sim.go`); confirm whether both `Payer` and `Payee` should
   be checked when rewards accrue to both sides.
6. **Reviewer release workflow & data-access posture:** Specify who may view
   `ReviewerCodes`, retention classes for deferred eligibility decisions,
   appeal/release SLA, and counsel review of subject data-access exports (mirroring
   the pending `SEC-026` decision in `docs/DECISIONS.md`).
7. **Feature gate & integration:** Keep unwired and off by default until all
   decisions above and the `docs/dev/econ-activity-weighting.md` activation gate
   are signed off.
