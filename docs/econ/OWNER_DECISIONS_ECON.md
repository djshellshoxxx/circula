# Owner Decisions Queue — Economic Engine, Trading, and Member Experience

Status: **consolidation draft — no unapproved feature is wired or activated.**
Baseline commit: `fa291037c5cbb1d76d8f19ba80466a812760d45c`
Consolidation branch: `feat/econ-trading-ux-consolidation`

This document consolidates every approved direction, unwired pure economic module, and unresolved owner decision across Swarms A–E. Nothing in `internal/econ/` beyond existing untouched files is wired into the service, API, ledger, database, or web UI, and no numeric production defaults have been invented.

---

## A. Approved & Built

| Area | Approved Direction / Scope | Location |
|---|---|---|
| Membership probation & guarantees | Initial negative-balance allowance `0.5 × reference trade`, `30`-day probation, optional peer guarantees disabled by default (`docs/DECISIONS.md`, 2026-12-16) | Encoded in `Owner20261216ProbationPolicy` (`internal/econ/credit_policy.go`) |
| Activity weighting ordinal direction | Listings `<` purchases `=` sales; unique counterparties & items rewarded; repeat pairs diminish (`docs/dev/econ-activity-weighting.md`, 2026-12-16) | Preserved untouched in `internal/econ/activity.go`; composed by `internal/econ/participation.go` |
| Sign-up grant default | Sign-up grants remain off (`0`) by default (`DEC-051`) | Enforced by `EvaluateMembershipGrant` (`grantAmount == 0` -> disabled) |
| Trading & marketplace workflows (Swarm C) | Listing detail view, quick pause/reactivate/archive with optimistic revision conflict handling, archive read-only notice, "My listings" status filtering & empty states, trade proposal credit capacity & listing context, over-capacity guidance, trade detail listing & dispute-window display, E03 `hasActiveListing()` bounded pagination fix, history `pageSize+1` pagination fix | `internal/web/h_listing_detail.go`, `internal/web/h_trades.go`, `internal/web/h_disputes.go`, `internal/web/h_home.go`, `internal/web/templates/*`, `internal/web/messages/en.json` |
| API listing price filter — E13 (Swarm C) | Query-parameter `min_price_minor` / `max_price_minor` filtering on listings API endpoint with OpenAPI schema and contract tests | `internal/api/h_listings.go`, `docs/api/openapi.yaml`, `internal/api/listing_price_filter_test.go`, `internal/contract/listing_price_filter_contract_test.go` |
| Member experience & accessibility (Swarm E) | Plain-language network rules summary (`/about`, `/rules`), dashboard personal limit & restriction `CardContext`, clearer past-network picker, expanded `/help` mutual-credit guide, `/privacy` visibility & control links, `/join` welcome copy, validation detail clarity, CSS/template accessibility refinements | `internal/web/h_member_ux.go`, `internal/web/h_auth.go`, `internal/web/h_gov.go`, `internal/web/h_home.go`, `internal/web/h_privacy.go`, `internal/web/refusal.go`, `internal/web/static/style.css`, `internal/web/templates/*`, `internal/web/messages/en.json` |

---

## B. Pure Unwired Configurable Engines Ready for Owner Parameters

All modules below live strictly inside `internal/econ/`, pass `TestPackageStaysPure` (exact `int64` / `math/big` integer arithmetic only; zero floats, `time`, `math/rand`, I/O, or project imports), define **no numeric production defaults**, and are **not wired** into runtime paths:

| Module | Spec / Draft | Purpose | Key Invariants |
|---|---|---|---|
| `credit_policy.go` | `docs/DECISIONS.md` §6, `docs/dev/econ-engine-credit-circulation.md` | Probation, graduated & trust-adjusted credit limits, optional peer guarantee pledges, zero-sum membership grants | `Initial <= Graduated <= MaxMemberLimitMinor`; default-flagged/suspended -> limit `0`; guarantees ignored when disabled; `TotalPledged + GuarantorNetCapacity == capacity` |
| `trust.go` | CPS-009 draft | Privacy-preserving Economic Trust Score with Bayesian smoothing | Weights sum to `10000`; `SponsorshipWeightBP < ReliabilityWeightBP`; strict `PrivacyModeUsed` parity; zero score when `EligibleTrades < MinEligibleTrades` |
| `circulation.go` | CPS-005 draft | Credit exposure, utilization, velocity, concentration HHI & decile shares | Exact `big.Int` zero-sum check; cohort suppression below `MinCohort`; `exposure = max(0, ReservedOutgoing - Balance)` |
| `sponsorship.go` | CPS-008 draft, `docs/dev/econ-sponsorship-credit.md` | Debt-only sponsorship credit, separation buckets, repeat decay, diversity & listing synergy | `SponsorDebitMinor == DebtRepaidMinor`; `RecipientBalanceAfter <= 0`; reciprocal/cyclic events zero points & uplift; no raw social graph stored |
| `promo_grant.go` | `docs/dev/econ-sponsorship-credit.md` | Budget-backed promotional grants with `DryRun`, `CommitPromoGrant`, `RollbackPromoGrant` | Strictly bounded by `econ.Budget`, `PerMemberCapMinor`, optional `DebtRepaymentOnly` (`CapDebt`) |
| `participation.go` | `docs/dev/econ-genuine-participation.md` | Genuine settled-trade participation, diversity, activation, graduation, cooldown-gated reactivation, cohort metrics | No streaks/countdowns/vanity engagement; dust/reversed/disputed/unverified trades excluded; cohort suppression below `MinCohort` |
| `abuse.go` | ABU-001 draft, `docs/dev/econ-genuine-participation.md` | Causal rolling-window artificial-activity detector (replay, self-trade, wash reciprocity, circular rings, dust bursts, listing spam, isolated newbie clusters) | Eligibility-only (`qualify` / `defer` / `deny`); never confiscates balances or bans members; coarse member reason separated from reviewer codes |
| `composite.go` | Cross-module consolidation | `EvaluateMemberEconomicStanding` composing participation, ABU-001 screening, sponsorship synergy, trust score & effective limit | Abuse-flagged & duplicate-`TxID` trades excluded from verified trades, listing synergy, trust score & graduation; strict privacy-mode parity; deterministic under input reordering |

Offline simulations proving end-to-end zero-sum ledger conservation (`sum == 0`, `net == 0`) live in:
- `internal/econ/sim/sponsorship_sim_test.go`
- `internal/econ/sim/participation_sim_test.go`
- `internal/econ/sim/integrated_econ_sim_test.go`

---

## C. Explicit Owner Decisions Required Before Activation

Every item below must be explicitly approved and recorded in `docs/DECISIONS.md` before wiring any module into service/API/DB/UI behind a default-off feature gate.

### 1. Credit Policy, Limits & Optional Guarantees (`credit_policy.go`)
- Production values for `ReferenceTradeMinor`, `GraduatedLimitMinor`, and `MaxMemberLimitMinor`.
- Graduation requirements: `MinCompletedTradesForGraduation` and `MinDistinctPartnersForGraduation` (or confirm time-only 30-day probation).
- Guarantee activation gate: confirm whether optional peer guarantees stay permanently off, or define the governance gate, `MaxGuaranteeMultiplierBP`, `MaxGuarantorExposureBP`, probation eligibility, and default-settlement order.
- `TrustLimitSchedule`: decide whether trust scores adjust credit limits at all; if enabled, specify `MinLimitMinor`, `BaselineScoreBP`, `MaxUpliftBP`, and `MaxReductionBP`.
- Membership grants: confirm `grantAmount == 0` stays disabled per `DEC-051`, or specify `maxNetworkGrant`, `maxPlatformGrant`, and funding source.

### 2. Economic Trust Score (`trust.go`, CPS-009 draft)
- `MinEligibleTrades` floor and confirmation of confidence-tier breakpoints (`1x`, `2x`, `4x` of `MinEligibleTrades`).
- Bayesian smoothing prior (`PriorPositive`, `PriorTotal`).
- Component weights (`ReliabilityWeightBP`, `BreadthWeightBP`, `StandingWeightBP`, `SponsorshipWeightBP`) and `MaxSponsorshipWeightBP`.
- `TargetDistinctPartners`, `MaxSponsorshipUpliftBP`, `DisputePenaltyBP`, `ReversalPenaltyBP`.
- Upstream identity/sybil prerequisites (verified distinct persons, minimum trade value, wash-trade exclusion).

### 3. Circulation Metrics (`circulation.go`, CPS-005 draft)
- `MinCohort` suppression floor (controller draft uses `20`, not yet approved for CPS-005).
- `HighUtilizationBP`, `CriticalUtilizationBP`, and `TargetVelocityBP`.
- Snapshot supply basis for `VelocityBP` (end-of-window positive supply vs. time-weighted window average).
- Upstream exclusion rules for flagged/artificial trades, rewards, reversals, and adjustments in `WindowTradeSummary`.

### 4. Sponsorship Credit & Promotional Grants (`sponsorship.go`, `promo_grant.go`, CPS-008 draft)
- Degree separation weights (`Hop1`, `Hop2`, `Hop3Plus`, `AnonymousPool`).
- `MaxCycleLength` (safety cap `12`).
- Diversity and decay thresholds: `MinDistinctRecipients`, `MaxSingleRecipientShareBP`, `RepeatPairDecayNum`/`RepeatPairDecayDen`, `MaxPairSponsorshipsPerWindow`.
- Whether `Validate()` should enforce `MaxSingleRecipientShareBP >= ceil(BPScale / MinDistinctRecipients)`.
- Probation & maturity gates: `AllowProbationarySponsor`, `AllowProbationaryRecipient`, `MinSponsorSettledTrades`, `MinSponsorAccountDays`.
- Trust uplift scale/caps: `PointsPerTrustBP`, `MaxTrustUpliftBP`, `ListingParticipationWeightBP`.
- Anonymous-pool policy: whether pool-only donations earn uplift directly or require a minimum count/volume.
- Taint scope: per-edge taint (current draft) vs. zeroing the sponsor's entire window on any reciprocal/cyclic edge.
- Promotional grant funding sources, dual-control authorization, `PerMemberCapMinor`, milestone gates, `DebtRepaymentOnly`, and `AllowProbationary`.

### 5. Genuine Participation & ABU-001 (`participation.go`, `abuse.go`)
- All numeric parameters for `ActivityPolicy`, `ParticipationPolicy`, and `AbusePolicy`.
- `StrictAggregateListingCap`: whether `MaxListingsCounted * ListingWeight < TradeWeight` is required in production.
- `DiversityBP` weighting (current equal `1/3` split of partner breadth, item breadth, and buy/sell balance is provisional).
- Dust-split near-minimum band multiplier (currently fixed at `[minTradeMinor, 2*minTradeMinor]`).
- Maturity/listing-spam symmetry (currently evaluated on `target.Payee`, matching `internal/econ/sim/sim.go`).
- Reviewer release workflow: authorized roles for `ReviewerCodes`, retention classes, appeal/release SLA, and counsel review of subject data-access exports (mirroring pending `SEC-026`).

### 6. Legal, Privacy, Governance & Release Gates
- **DPIA (`LEG-Q-26`)**: Data Protection Impact Assessment for trust-score and credit-limit profiling, plus retention-window alignment before persisting sponsorship history or abuse-review records.
- **Default-off feature gates**: Atomic ledger + budget + audit persistence (`LED-4`, `LED-6`), idempotency keys, crash recovery, and CPS-005/008/009 conformance vector adoption.
- **PR #163 namespace reconciliation**: Reconcile unadopted draft specs on PR #163 (`docs/specs/expanded/`) before publishing overlapping economic/reputation/abuse spec IDs or protocol contracts (see `docs/plans/roadmap-crosswalk-2026-12-21.md`).
- **PR publication & merge authorization**: Explicit owner review and merge approval for each swarm PR (`swarm-a`..`swarm-e`) and the consolidation branch (`feat/econ-trading-ux-consolidation`).
- **Swarm C & E follow-ups**: Confirm whether any future `en.json` additions should enforce section-grouped insertion conventions (Swarm C's 37 keys were relocated alongside existing `listing.*`/`trade.*` sections in `3fc8432`, eliminating the merge conflict with Swarm E).
