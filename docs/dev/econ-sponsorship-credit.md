# Economic incentives: sponsorship credit and promotional grants (draft)

Status: **draft, not wired, not activated.**

- Sponsorship Credit engine (CPS-008): [`internal/econ/sponsorship.go`](../../internal/econ/sponsorship.go)
- Funded Promotional Grants: [`internal/econ/promo_grant.go`](../../internal/econ/promo_grant.go)
- Unit tests: [`internal/econ/sponsorship_test.go`](../../internal/econ/sponsorship_test.go), [`internal/econ/promo_grant_test.go`](../../internal/econ/promo_grant_test.go)
- Offline simulations: [`internal/econ/sim/sponsorship_sim_test.go`](../../internal/econ/sim/sponsorship_sim_test.go)

Nothing in the service, API, ledger, database, or UI calls these modules yet. Both modules are pure (`TestPackageStaysPure`): exact `int64` / `math/big` integer arithmetic only, truncation toward zero, checked sums returning `ErrOverflow`, no floats, no wall clock, no randomness, no I/O, and no project imports.

## No invented production policy

Neither `SponsorshipPolicy` nor `PromoGrantPolicy` defines default numeric values. Every parameter must be supplied explicitly by the owner and pass `Validate()`. Test fixtures in `*_test.go` and `sponsorship_sim_test.go` are synthetic test data only and are not approved policy.

## Double-entry accounting and donation-only debt repayment

- **Zero artificial credit creation:** Sponsorship credits are strictly funded from a sponsor's available balance (`AmountMinor <= SponsorAvailableMinor`). Exceeding the sponsor's available balance denies the entire event with `ReasonInsufficientSponsorBalance`.
- **Donation-only debt repayment:** Sponsorship can only reduce a recipient's negative balance toward zero:
  - `EligibleDebtMinor = max(0, -RecipientBalanceBeforeMinor)` (guarding `math.MinInt64` with `ErrOverflow`).
  - If `EligibleDebtMinor == 0`, the event is denied with `ReasonNoEligibleDebt`.
  - Otherwise `DebtRepaidMinor = min(AmountMinor, EligibleDebtMinor)` and `ExcessRejectedMinor = AmountMinor - DebtRepaidMinor`.
  - `RecipientBalanceAfter = RecipientBalanceBeforeMinor + DebtRepaidMinor <= 0` whenever allowed.
- **Double-entry invariant:** `SponsorDebitMinor == DebtRepaidMinor` (the sponsor is never debited for rejected excess), keeping the ledger sum invariant at `0` on every posting.

## Privacy-preserving separation buckets

- No raw social graph edges are accepted, stored, or returned.
- Callers supply only a coarse `DegreeBucket`: `DegreeSelf` (always rejected with `ReasonSelfSponsorship`), `DegreeHop1`, `DegreeHop2`, `DegreeHop3Plus`, or `DegreeAnonymousPool`.
- `Validate()` enforces monotonic distance weighting:
  `0 < Hop1 <= Hop2 <= Hop3Plus <= AnonymousPool <= MaxFactorBP`.
- Cycle detection operates strictly on opaque caller-supplied IDs inside the closed window and outputs only coarse boolean flags (`ReciprocalDetected`, `CycleDetected`) and coarse reason codes (`ReasonReciprocalPair`, `ReasonCyclicRing`) without exposing paths or counterparty identities.

## Anti-reciprocity, ring defenses, diversity, and listing synergy

- **Eligibility gates:** Rejects self-sponsorship (`DegreeSelf` or `Sponsor == Recipient`), non-positive amounts, insufficient sponsor balance, disallowed probation (`AllowProbationarySponsor`, `AllowProbationaryRecipient`), insufficient sponsor settled trades (`MinSponsorSettledTrades`), and insufficient account age (`MinSponsorAccountDays`).
- **History poisoning resistance:** Only valid, eligible debt-repaying history events contribute to the directed window graph, pair counts, and sponsor volume totals; invalid/unfunded/self/zero-debt attempts cannot taint an honest sponsor.
- **Reciprocal pairs and rings:** For non-pool events, checks direct reciprocal edge `Recipient -> Sponsor` (cycle length 2) and deterministic shortest-path BFS from `Recipient` to `Sponsor` up to `MaxCycleLength - 1` hops (catching rings of length 3..`MaxCycleLength`). Both `EvaluateSponsorship` and closed-window `ScoreSponsorWindow` zero out `WeightedCreditPoints` and `TrustUpliftBP` for reciprocal and cyclic events.
- **Anonymous pool mode (`DegreeAnonymousPool`):** Immune to targeted reciprocity, cycles, and pair caps because the sponsor cannot target a confederate. All anonymous-pool donations collapse into at most one non-targeted bucket in `DistinctRecipients` so distinct opaque pool tokens cannot spoof recipient diversity when mixed with targeted donations. Anonymous-pool-only sponsorships satisfy non-concentration while remaining capped by `MaxTrustUpliftBP`.
- **Repeat-pair decay and cap:** Targeted repeated sponsorships to the same recipient decay by `RepeatPairDecayNum / RepeatPairDecayDen` (truncated toward zero) per prior window sponsorship and earn zero points once `priorPairCount >= MaxPairSponsorshipsPerWindow`.
- **Diversity and concentration:** Clean (non-reciprocal, non-cyclic, non-capped) targeted activity must meet `DistinctRecipients >= MinDistinctRecipients` and `MaxRecipientShareBP <= MaxSingleRecipientShareBP` (computed over total clean accepted volume). Otherwise `WeightedCreditPoints` and `TrustUpliftBP` are zero. Because tainted ring edges are excluded from clean diversity, adding a single decoy honest recipient cannot bypass `MinDistinctRecipients >= 2`.
- **Bounded listing-participation synergy (`ScoreSponsorWindow`):** Optional synergy from `ScoreBreakdown` requires `WeightedCreditPoints > 0`, `BaseTrustUpliftBP > 0`, `Trades > 0`, `TradePoints > 0`, and `ListingPoints > 0`. It computes:
  - `maxSynergy = floor(BaseTrustUpliftBP * ListingParticipationWeightBP / 10000)` (strictly below `BaseTrustUpliftBP` because `ListingParticipationWeightBP < BPScale`),
  - `ListingSynergyBP = floor(maxSynergy * min(ListingPoints, TradePoints) / TradePoints)`,
  - `TrustUpliftBP = min(BaseTrustUpliftBP + ListingSynergyBP, MaxTrustUpliftBP)`.
  Listings alone never yield synergy, spamming listings beyond `TradePoints` yields no extra synergy, and listings cannot bypass diversity or anti-collusion gates.

## Funded promotional grants

- Funded strictly from an explicit `econ.Budget` (`CampaignDebitMinor == MemberCreditMinor == GrantedMinor`).
- `EvaluatePromoGrant` validates `PromoGrantPolicy`, non-nil valid `Budget`, request bounds, milestone gates (`MinCompletedTrades`, `MinDistinctPartners`), probation (`AllowProbationary`), `PerMemberCapMinor` minus `MemberAlreadyGrantedMinor`, remaining budget, and optional `DebtRepaymentOnly` cap (`CapDebt`).
- Supports `DryRun` previews without mutating `Budget`. When not dry-run and allowed, reserves `GrantedMinor` via `Budget.Reserve`.
- `CommitPromoGrant` and `RollbackPromoGrant` wrap `Budget.Settle` and `Budget.Release` respectively (nil-checked).

## Unresolved owner decisions

Before wiring or activating any part of this draft:

1. **Degree weights:** Exact basis-point values for `Hop1`, `Hop2`, `Hop3Plus`, and `AnonymousPool`.
2. **Cycle depth:** Exact `MaxCycleLength` (e.g. 2..6; implementation safety cap is `MaxSponsorshipCycleLengthCap = 12`).
3. **Diversity and decay thresholds:** Exact `MinDistinctRecipients`, `MaxSingleRecipientShareBP`, `RepeatPairDecayNum`/`RepeatPairDecayDen`, and `MaxPairSponsorshipsPerWindow`.
4. **Diversity coupling:** Whether `Validate()` should enforce `MaxSingleRecipientShareBP >= ceil(BPScale / MinDistinctRecipients)` (currently uncoupled).
5. **Probation and sponsor maturity:** Values for `AllowProbationarySponsor`, `AllowProbationaryRecipient`, `MinSponsorSettledTrades`, and `MinSponsorAccountDays`.
6. **Trust uplift scale and cap:** Values for `PointsPerTrustBP`, `MaxTrustUpliftBP`, and `ListingParticipationWeightBP`, plus how `TrustUpliftBP` integrates into the Economic Trust Score (CPS-009).
7. **Anonymous-pool trust policy:** Whether anonymous-pool-only sponsorships should earn trust uplift directly or require a minimum donation count/volume.
8. **Taint scope:** Current draft taints only reciprocal/cyclic edges (and excludes them from clean diversity); decide whether any reciprocal or cyclic edge should instead zero the sponsor's entire window.
9. **Promotional grant funding and governance:** Real funding source for campaign budgets, dual-control/authorization flow, `PerMemberCapMinor`, milestone gates, `DebtRepaymentOnly`, and `AllowProbationary`.
10. **Regulatory and privacy review:** DPIA assessment for trust-score/credit-limit profiling (`LEG-Q-26`) and retention window alignment before storing sponsorship history.
11. **Production guarantees:** Atomic ledger + budget + audit persistence, idempotency keys, crash recovery, and a feature gate disabled by default.
