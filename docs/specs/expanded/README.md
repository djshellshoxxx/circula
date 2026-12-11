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
