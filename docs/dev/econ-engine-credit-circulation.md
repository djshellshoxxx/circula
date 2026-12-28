# Economic engine and credit circulation (draft)

Status: **draft, pure library only, not wired, not activated.**
Modules live in `internal/econ/{credit_policy,trust,circulation}.go`. Nothing in the
service, API, ledger, database or UI calls them. Existing `internal/econ` modules
(`arith.go`, `activity.go`, `controller.go`, `reward.go`, `budget.go`, `doc.go`,
`purity_test.go`) and protocol specifications remain untouched.

## Architectural & purity invariants

- **Pure package (`TestPackageStaysPure`):** zero floating point (`float32`,
  `float64`, float literals), zero `time`, zero `math/rand`, zero `os`/`net`/
  `database/sql`, zero project imports in non-test `.go` files.
- **Exact integer arithmetic (`LED-7`):** signed `int64` minor units and basis
  points (`BPScale = 10000`), arbitrary-precision (`math/big`) intermediates,
  truncation toward zero, overflow refused with `ErrOverflow`.
- **Deterministic replay:** identical inputs always yield identical outputs; no
  wall clock, global mutable state, or map-iteration order dependence.
- **Double-entry conservation (`LED-1`, `LED-5`):**
  - Negative-balance allowances bound mutual-credit capacity and never mint
    positive balances.
  - Peer guarantees deduct backing capacity from the guarantor's own capacity:
    `TotalPledgedAfterMinor + GuarantorNetCapacityMinor == guarantorCapacity`.
  - Membership grants return explicit opposing ledger legs (`SystemDebitMinor =
    -grantAmount`, `MemberCreditMinor = +grantAmount`, `ZeroSumOK == true`).
  - Circulation metrics verify exact `big.Int` conservation across all accounts
    including system accounts (`sum == 0`).

## 1. Membership probation, limits & optional guarantees (`credit_policy.go`)

Only the 2026-12-16 owner-approved direction from `docs/DECISIONS.md` §6 is
encoded as a named constructor:

- `Owner20261216ProbationPolicy(version, referenceTrade, graduatedLimit)`:
  - `InitialAllowanceNum / InitialAllowanceDen = 1 / 2` (`0.5 × reference trade`, truncated toward zero)
  - `ProbationDays = 30`
  - `OptionalGuaranteesEnabled = false`
  - Leaves `MaxMemberLimitMinor`, graduation counts, and guarantee caps unset
    (`0`), so `Validate()` fails until the owner supplies `MaxMemberLimitMinor`
    explicitly (and guarantee caps if guarantees are enabled).

### Formulas and bounds

- `ProbationPolicy.Validate()` enforces:
  - `Version != ""`, `1 <= ReferenceTradeMinor <= 2^50` (`MaxCreditPolicyAmount`, matching CPS-002 `MaxPolicyAmount`),
  - `1 <= InitialAllowanceDen <= MaxPolicyValue`, `0 <= InitialAllowanceNum <= MaxPolicyValue`,
  - `0 <= ProbationDays <= 3650`, `0 <= MinDistinctPartnersForGraduation <= MinCompletedTradesForGraduation <= 2^20`,
  - `floor(ReferenceTradeMinor * InitialAllowanceNum / InitialAllowanceDen) <= GraduatedLimitMinor <= MaxMemberLimitMinor <= 2^50`,
  - `0 <= MaxGuaranteeMultiplierBP <= 50000` (additive uplift cap in BP relative to base limit), `0 <= MaxGuarantorExposureBP <= 10000`,
  - when `OptionalGuaranteesEnabled == true`, both guarantee caps must be `>= 1`.
- `ComputeMemberLimit(policy, schedule, input)`:
  - `DefaultFlagged` or `Suspended`: returns `EffectiveLimitMinor = 0`, zero trust
    adjustment, zero guarantee applied; never expands capacity. Incoming credits
    remain permitted at the ledger layer per `LED-5`.
  - `AdminOverrideMinor != nil` (non-restricted accounts): bounded to
    `[0, MaxMemberLimitMinor]` (`CappedByHardMax = true` when clamped), no trust
    adjustment applied.
  - Probationary (`DaysSinceJoin < ProbationDays`, or below graduation trade or
    distinct-partner count): `limit = floor(ReferenceTradeMinor * Num / Den)`.
  - Graduated: starts at `GraduatedLimitMinor`. When `TrustLimitSchedule.Enabled`
    and `TrustHasEvidence == true`, adjusts linearly in exact integer math around
    `BaselineScoreBP` (up to `+MaxUpliftBP`, down to `-MaxReductionBP`), strictly
    clamped within `[MinLimitMinor, MaxMemberLimitMinor]`. When
    `TrustHasEvidence == false`, adjustment is `0` (zero penalty for privacy mode
    or thin history).
  - Optional guarantees: ignored unless `OptionalGuaranteesEnabled == true`;
    capped at `floor(limit * MaxGuaranteeMultiplierBP / 10000)` and by
    `MaxMemberLimitMinor`.
- `ValidateGuaranteePledge(guarantorCapacity, existingPledges, pledgeAmount, policy)`:
  - Refuses when guarantees are disabled, inputs are invalid, `existingPledges >
    guarantorCapacity`, or `existingPledges + pledgeAmount >
    floor(guarantorCapacity * MaxGuarantorExposureBP / 10000)`.
  - Guarantees `TotalPledgedAfterMinor + GuarantorNetCapacityMinor == guarantorCapacity`.
- `EvaluateMembershipGrant(grantAmount, maxNetworkGrant, maxPlatformGrant, budget)`:
  - Pure check (does not mutate `budget`); checks `budget.Valid()`, treats
    `grantAmount == 0` as disabled (`BindingCap = "disabled"`), then checks
    network cap, platform cap, and `budget.Remaining()`.

## 2. Economic Trust Score (`trust.go`, CPS-009 draft)

`TrustPolicy` defines **no defaults**. `Validate()` enforces:

- `Version != ""`, `1 <= MinEligibleTrades <= 2^30`, `1 <= PriorTotal <= 2^20`, `0 <= PriorPositive <= PriorTotal`,
- `ReliabilityWeightBP >= 1`, all component weights `>= 0`, sum equals `10000`,
- `0 <= MaxSponsorshipWeightBP < 10000`, `SponsorshipWeightBP <= MaxSponsorshipWeightBP`,
  and `SponsorshipWeightBP < ReliabilityWeightBP` (sponsorship can never dominate
  or equal genuine trade reliability),
- `1 <= TargetDistinctPartners <= 2^30`, `0 <= MaxSponsorshipUpliftBP, DisputePenaltyBP, ReversalPenaltyBP <= 10000`.

### Privacy & scoring rules

- `TrustSignals` accepts privacy-preserving aggregates only—never raw
  counterparty IDs or social graphs. `PrivacyModeUsed` is never read in scoring
  arithmetic or branching (strict privacy-mode parity).
- When `EligibleTrades < MinEligibleTrades`, `SufficientEvidence = false`,
  `ConfidenceTier = "insufficient"`, and `ScoreBP` plus all components are `0`
  (no false precision on thin samples).
- Components (each `[0, 10000]`):
  - `ReliabilityBP = floor((PositiveOutcomes + PriorPositive) * 10000 / (EligibleTrades + PriorTotal))`
  - `BreadthBP = floor(min(DistinctPartners, TargetDistinctPartners) * 10000 / TargetDistinctPartners)`
  - `StandingBP = 0` if `DefaultFlagged`, else `max(0, 10000 - DisputesUpheldAgainst * DisputePenaltyBP - ReversedTrades * ReversalPenaltyBP)` (computed in `big.Int`)
  - `SponsorshipBP = min(SponsorshipContributionBP, MaxSponsorshipUpliftBP)`
- Composite:
  - `ScoreBP = floor((ReliabilityBP*W_r + BreadthBP*W_b + StandingBP*W_s + SponsorshipBP*W_sp) / 10000)`
- Monotonic non-decreasing in positive settled trades and distinct partners;
  monotonic non-increasing in upheld disputes and reversals; bounded `[0, 10000]`.
- Confidence tiers (descriptive, relative to `MinEligibleTrades`):
  `< min -> "insufficient"`, `< 2*min -> "low"`, `< 4*min -> "moderate"`, `>= 4*min -> "high"`.

## 3. Credit exposure, utilization & circulation metrics (`circulation.go`, CPS-005 draft)

`CirculationPolicy` defines **no defaults**. `Validate()` enforces:

- `Version != ""`, `MinCohort >= 1`,
- `1 <= HighUtilizationBP < CriticalUtilizationBP <= 10000`,
- `1 <= TargetVelocityBP <= 1000000`.

### Formulas & suppression

- `ZeroSumOK`: exact `big.Int` check that `sum(all account balances incl. system) == 0`.
  Reported even when cohort metrics are suppressed (structural ledger invariant).
- Cohort suppression: when `summary.EligibleMembers < MinCohort` or non-system
  account count `< MinCohort`, sets `Suppressed = true`, `VelocityDefined = false`,
  `UtilizationStatus = "suppressed"`, and zeroes all cohort-exposing metrics
  (totals, utilization, velocity, participation, two-way balance, deciles, HHI,
  near/at-limit counts).
- Posted debt magnitude `TotalDebtUtilizedMinor = -TotalNegativeMinor` (non-system
  negative balances). `TotalPositiveMinor + TotalNegativeMinor + SystemBalanceMinor == 0`
  whenever `ZeroSumOK == true`.
- `AggregateUtilizationBP = floor(TotalDebtUtilizedMinor * 10000 / TotalCreditCapacityMinor)`
  when `TotalCreditCapacityMinor > 0`; when `TotalCreditCapacityMinor == 0`, it
  is `10000` (`BPScale`) if `TotalDebtUtilizedMinor > 0` (matching the per-account
  `EffectiveLimit == 0` at-limit rule so `UtilizationStatus` deterministically
  reports `"critical"`), or `0` if `TotalDebtUtilizedMinor == 0` (`"normal"`).
  `UtilizationStatus` is `"normal"`, `"high"` (`>= HighUtilizationBP`), or
  `"critical"` (`>= CriticalUtilizationBP`).
- `VelocityBP = floor(CompletedTradeVolume * 10000 / TotalPositiveMinor)`;
  `VelocityDefined = false` when suppressed or `TotalPositiveMinor <= 0`.
  For multi-snapshot windows, a future caller can supply window-averaged positive
  supply once that schema is adopted.
- `ParticipationRateBP = floor(ActiveTradingMembers * 10000 / EligibleMembers)`.
- `TwoWayBalanceBP = floor(TwoWayTradingMembers * 10000 / ActiveTradingMembers)`.
- `TopDecileDebtShareBP` / `TopDecileCreditShareBP`: share held by top
  `ceil(nonSystemCount / 10)` accounts sorted descending.
- `ConcentrationHHI = floor(10000 * sum(pos_i^2) / TotalPositiveMinor^2)` in `big.Int`
  (bounded `[0, 10000]`).
- `NearLimitCount` / `AtLimitCount` (mutually exclusive): use exact
  `exposure = max(0, ReservedOutgoing - Balance)` in `big.Int` to match `LED-5`.
  `AtLimitCount` counts `exposure > 0 && EffectiveLimit == 0` or
  `exposure >= EffectiveLimit`; `NearLimitCount` counts remaining accounts with
  `exposure * 10000 >= EffectiveLimit * HighUtilizationBP`.

## Unresolved owner decisions

None of the parameters below are chosen or defaulted by this code; each requires
an explicit owner decision recorded in `docs/DECISIONS.md` before wiring or
activation behind a default-off feature gate:

1. **Membership & probation (`credit_policy.go`):**
   - Production values for `ReferenceTradeMinor`, `GraduatedLimitMinor`, and `MaxMemberLimitMinor`.
   - `MinCompletedTradesForGraduation` and `MinDistinctPartnersForGraduation` (or whether probation is time-only).
   - **Guarantee activation gate:** whether optional peer guarantees remain off permanently or under what governance gate they may be enabled; if enabled, values for `MaxGuaranteeMultiplierBP` and `MaxGuarantorExposureBP`, whether guarantees may apply during probation, and default-handling/settlement order when a guaranteed member defaults.
   - **Trust limit multipliers (`TrustLimitSchedule`):** whether trust scores affect credit limits at all, and if so `MinLimitMinor`, `BaselineScoreBP`, `MaxUpliftBP`, and `MaxReductionBP`.
   - **Membership grant caps:** whether sign-up grants remain `0` (disabled per DEC-051), and if enabled, `maxNetworkGrant`, `maxPlatformGrant`, and funding budget source.
2. **Economic Trust Score (`trust.go`):**
   - `MinEligibleTrades` floor (and confirmation of `"low"` / `"moderate"` / `"high"` breakpoints currently set at `1x`, `2x`, `4x` of `MinEligibleTrades`).
   - Bayesian smoothing prior (`PriorPositive`, `PriorTotal`).
   - Component weights (`ReliabilityWeightBP`, `BreadthWeightBP`, `StandingWeightBP`, `SponsorshipWeightBP`) and `MaxSponsorshipWeightBP`.
   - `TargetDistinctPartners`, `MaxSponsorshipUpliftBP`, `DisputePenaltyBP`, `ReversalPenaltyBP`.
   - Anti-collusion/sybil verification prerequisites outside this pure scorer (verified distinct persons, minimum trade value, wash-trade exclusion).
3. **Circulation metrics (`circulation.go`):**
   - `MinCohort` suppression floor (draft controller uses `20`, not yet owner-approved for CPS-005).
   - `HighUtilizationBP`, `CriticalUtilizationBP`, and `TargetVelocityBP`.
   - Whether `VelocityBP` uses end-of-window positive supply (current pure single-snapshot API) or a time-weighted window-mean positive supply.
   - Exact upstream exclusion rules for artificial/flagged/wash trades, rewards, reversals, and adjustments when constructing `WindowTradeSummary`.
4. **Activation & ledger integration:**
   - Default-off feature gates, atomic posting/budget/audit coupling (`LED-4`, `LED-6`), replay-safe event sourcing, and CPS-005/008/009 conformance vector adoption.
