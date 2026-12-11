# Expanded engineering specifications

Owner-requested design extension. Existing core specifications and LED-1..7 remain authoritative. No implementation or release qualification is claimed. Proposed new requirement namespaces require collision checks before adoption. All numerical defaults are simulation candidates.

| Proposal ID | Design | Requirement |
|---|---|---|
| CIR-ECO-01 | [Adaptive controller](eco.md) | ECO-001 |
| CIR-ECO-02 | [Reward accounting](rwd.md) | RWD-001 |
| CIR-ECO-03 | [Simulation](sim.md) | SIM-001 |
| CIR-SEC-01 | [Abuse resistance](abu.md) | ABU-001 |
| CIR-MKT-01 | [Marketplace](mkt.md) | MKT-001 |
| CIR-MKT-02 | [FHE](fhe.md) | FHE-001 |
| CIR-MKT-03 | [Physical fulfillment](mail.md) | MAIL-001 |
| CIR-PRV-01 | [Privacy incentives](prv.md) | PRV-001 |
| CIR-PRV-02 | [ZK](zkp.md) | ZKP-001 |
| CIR-PRV-03 | [Tor/I2P](net.md) | NET-001 |
| CIR-REF-01 | [Referrals](ref.md) | REF-001 |
| CIR-ID-01 | [Key lifecycle](key.md) | KEY-001 |
| CIR-COM-01 | [Messaging](com.md) | COM-001 |
| CIR-REP-01 | [Reputation](rep.md) | REP-001 |
| CIR-GOV-01 | [Governance](gov.md) | GOV-001 |
| CIR-DSP-01 | [Disputes](dsp.md) | DSP-001 |
| CIR-UX-01 | [UX](uxe.md) | UXE-001 |
| CIR-OPS-01 | [Workload isolation](wrk.md) | WRK-001 |
| CIR-QA-01 | [Qualification](qae.md) | QAE-001 |

## Dependencies and architecture

```mermaid
flowchart TD
 GOV[Governance] --> ECO[Adaptive controller]
 SIM[Simulation] --> ECO
 ECO --> RWD[Reward service]
 ABU[Abuse checks] --> RWD
 REF[Referrals] --> RWD
 PRV[Privacy incentives] --> RWD
 MKT[Marketplace] --> LED[Existing transaction service]
 RWD --> LED
 DSP[Disputes] --> LED
 KEY[Key lifecycle] --> COM[Encrypted messaging]
 COM --> MAIL[Private fulfillment]
 KEY --> FHE[Confidential matching]
 KEY --> ZKP[Proof verification]
 WRK[Bounded workers] --> FHE
 WRK --> ZKP
 LED --> DB[SQLite ledger]
```

## Implementation sequence
1. Reconcile current specs, decisions, active PRs and namespaces; preserve existing ownership.
2. Governance, reward accounting, abuse controls and simulation; then shadow controller.
3. Marketplace and disputes; independently key lifecycle and messaging.
4. Referrals, privacy incentives, reputation, private fulfillment and network compatibility.
5. Crypto workload isolation, reviewed FHE and ZK adapters; integrate UX continuously.
6. Independent qualification and explicit activation decisions.

## Open decisions
Funding and caps; production controller targets; cryptographic library, trust and licensing choices; privacy-network reward eligibility; retention and legal review; confidential settlement (out of initial FHE scope). Do not activate unresolved behavior. Existing future-only features remain outside MVP unless separately authorized.

## Integrated end-to-end example
A new member accepts a referral invitation, registers a signing key and enables MFA. Registration records eligibility but pays no referral reward. The member browses an offer, optionally uses a qualified confidential matching job, explicitly consents to the ordinary credit amount, and reserves inventory. If physical delivery is required, encrypted instructions are sent to the verified seller device. Fulfillment confirmation triggers the existing transaction service; only committed settlement events feed reputation, referral and reward eligibility. The reward service checks abuse, active policy and budget before posting an authorized double entry. Closed-window aggregate outcomes feed the adaptive controller, which proposes bounded future weights. A dispute can correct the transaction and derived eligibility without rewriting ledger history.

```mermaid
sequenceDiagram
 participant U as Member
 participant M as Marketplace
 participant C as Optional crypto
 participant L as Ledger
 participant R as Rewards
 participant E as Economic controller
 U->>M: Browse and reserve
 opt Confidential matching
 M->>C: Authorized bounded job
 C-->>M: Verified result or failure
 end
 U->>M: Explicit consent and fulfillment
 M->>L: Atomic settlement
 L-->>R: Committed event
 R->>R: Eligibility and budget checks
 R->>L: Authorized reward posting
 L-->>E: Closed aggregate outcomes
 E->>R: Future bounded policy weight
```

## Cross-feature failure containment
| Failure | Required containment |
|---|---|
| Optional crypto unavailable | Ordinary trades remain available; no silent downgrade |
| Reward budget exhausted | Trade settlement remains valid; no unauthorized reward |
| Controller data missing | Freeze affected weights; existing ledger unaffected |
| Delivery disputed | Authorized case review; immutable original postings |
| Lost encryption key | Explain recovery limits; never bypass encryption |
| Qualification missing | Keep affected optional feature disabled |
| Tenant mismatch | Deny access before disclosure or mutation |

Every design document now includes feature definition, use case, integration flow, developer do's/don'ts, constraints, failure recovery and negative acceptance examples. These supplement the initial algorithms and contracts; they do not establish implementation status. Review all proposed defaults and namespace changes against the authoritative core specs.

## Extended qualification suite
- [QA/QC methodology](qa-methodology.md)
- [Fuzz, property, stress and resilience](fuzz-stress.md)
- [Security, red-team and blue-team audits](security-audits.md)
- [Bug audit and regression management](bug-audit.md)
- [Economic simulation and optimization](economic-optimization.md)

All feature implementations must use the applicable qualification protocols. Economic optimization is offline and advisory; governance controls activation. Participation, access to essentials and equitable value are objectives, not guarantees of poverty elimination.
