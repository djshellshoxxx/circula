# Ledger Architecture Research — Stronger Integrity & Decentralized Mutual-Credit Evaluation

> [!CAUTION]
> **STATUS: RESEARCH / UNADOPTED EVALUATION ONLY**
> - This document is an **exploratory architectural research study**. **NO design evaluated here is approved, adopted, or scheduled to replace Circula's embedded SQLite ledger (`DEC-001`).**
> - Circula's production ledger remains single-binary, pure-Go SQLite (`WAL`, append-only triggers, `CheckLedger`, off-host `audit-anchor` v2, encrypted `CIRCBK1` backups with Manifest HMAC-v2) pinned at `41bee41549c3e4c70c66cb2b31e860d5ec72e07f`.
> - Nothing in this document authorizes schema rewrites, runtime dependencies, blockchain/cryptocurrency tokens (explicitly out of scope per `docs/specs/00-conventions.md` §3), or activation of unadopted PR #163 economic rules.
> - **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md)).

---

## 1. Research Motivation and Baseline Security Gap

Circula's current ledger architecture (`CPS-002`, `CPS-013`) provides strong **internal** accounting guarantees (`LED-1..LED-7`), local append-only enforcement (`audit_heads` + triggers), and off-host symmetric HMAC anchoring (`audit-anchor` v2). However, as documented in [`THREAT-MODEL-CRYPTO.md`](THREAT-MODEL-CRYPTO.md) (`TA-3`, `TA-5`, `TA-10`, `DEC-015`):

1. **Full Host Compromise / Silent Rewrite:** A malicious or compromised host operator with write access to the SQLite file can rewrite historical ledger rows, recompute the unkeyed SHA-256 audit chain from `seq = 1`, and reset `audit_heads` — passing local `VerifyLedger` unless verified against an independent off-host anchor.
2. **Symmetric Key Collusion:** `audit-anchor` v2 and Manifest HMAC-v2 use symmetric HMAC-SHA256. Any party possessing the verification key can also forge anchors; members cannot independently verify history without being trusted with the signing key.
3. **Split-View / Rollback Risk:** A single-host server could roll back to an older valid backup or present diverging views to different auditors unless checkpoints are monotonically witnessed externally.

The four architectural tiers below evaluate how stronger cryptographic integrity can be layered **without** violating Circula's core constraints: single self-hostable binary, minimal hardware (`1 vCPU / 1 GB RAM`, `DEC-006`), `LED-1..7` exact zero-sum mutual credit, and `SEC-018` ledger-preserving personal-data erasure.

---

## 2. Progressive Assurance Ladder (Visual Comparison)

```mermaid
flowchart LR
  T0["Tier 0 (Current Built): SQLite WAL + AuditHash + audit_heads + Off-Host HMAC Anchor v2"]
  T1["Tier 1 (Proposed Interface): Externally Signed Checkpoints (circula.checkpoint.v1 Ed25519)"]
  T2["Tier 2 (Research): Replicated Witness Verification (M-of-N Cosigning & Gossip)"]
  T3["Tier 3 (Research): Merkle / Transparency Logs (RFC 6962 / C2SP tlog Proofs)"]
  T4["Tier 4 (Research): Privacy-Preserving & Decentralized Mutual Credit"]

  T0 -->|"Eliminates symmetric key forgery; public verifiability"| T1
  T1 -->|"Eliminates single-signer equivocation & silent rollback"| T2
  T2 -->|"O(log N) inclusion & prefix consistency proofs for members"| T3
  T3 -->|"Removes single-operator custody / adds confidential balances"| T4
```

---

## 3. Architectural Evaluation of Candidate Designs

### 3.1 Tier 1 — Externally Signed Checkpoints (`circula.checkpoint.v1`)

- **Mechanism:** Periodically (e.g., alongside hourly backups or on sequence milestones), an external signer — separated from the database host (hardware security module, offline operator workstation, or minimal dedicated signing daemon) — verifies or ingests the latest `(db_id, scope_id, audit_seq, audit_hash, ledger_seq)` and emits an **Ed25519-signed** monotonic checkpoint chained via `prev_checkpoint_hash` (see draft interface in [`CPS-013`](CPS-013-audit-integrity.md) §6).
- **Security Gains:**
  - Any community member, auditor, or offline Rust SDK verifier holding only the **public key** can verify that a live database or export has not been rolled back or rewritten prior to the checkpoint.
  - Strictly preserves SQLite as the authoritative local store and requires **zero** schema changes to `entries` or `audit_events`.
  - Fully compatible with `SEC-018` erasure (checkpoints commit only to `audit_hash` digests, which never contain erased PII).
- **Limitations:**
  - A single signer who colludes with the host operator can still sign two conflicting checkpoints (split-view equivocation).
  - Does not provide `O(log N)` inclusion proofs for a single member's trade without reading the audit chain between checkpoints.
- **Fit with Circula:** **Highest near-term alignment** with the 2026-12-16 owner direction ("signed rollback detection", "2-of-3 recovery authorization") and `DEC-001` simplicity. Remains **unadopted in Go runtime** until explicitly approved.

### 3.2 Tier 2 — Replicated Witness Verification (M-of-N Threshold Cosigning)

- **Mechanism:** Multiple independent witnesses (e.g., community stewards, peer self-hosted Circula instances, or lightweight stateless witness nodes inspired by C2SP witness cosigning) verify prefix consistency against the previous checkpoint they observed for a given `db_id`, refuse any rollback or conflicting hash at an existing `seq`, and attach independent Ed25519 cosignatures. Clients require an `M-of-N` quorum (e.g., `2-of-3` or `3-of-5`) before accepting a checkpoint.
- **Security Gains:**
  - Defeats both single-operator rewrite AND single-witness collusion/compromise.
  - Detects split-view equivocation whenever a client or auditor compares checkpoints across any two honest witnesses.
  - Fits community governance naturally: elected community reviewers or sister mutual-credit networks can operate low-cost witness daemons without seeing member balances or PII (witnesses only see `(db_id, scope_id, audit_seq, audit_hash, ledger_seq)`).
- **Limitations & Risks:**
  - Requires witness liveness / availability management and key-rotation governance (if `> N - M` witnesses go offline permanently, quorum stalls until governance rotates the witness roster).
  - Introduces network outbound calls or asynchronous pull transport between the Circula host and witnesses (must remain non-blocking so witness outage does not freeze legitimate local trades unless operator policy requires hard quorum).
- **Fit with Circula:** Strong medium-term complement to Tier 1 once external checkpoint signing is validated; requires explicit governance rules for witness enrollment, key rotation, and quorum-loss recovery.

### 3.3 Tier 3 — Append-Only Merkle / Transparency Logs (RFC 6962 / C2SP tlog)

- **Mechanism:** Replace or supplement the linear SHA-256 hash chain (`AuditHash`) with a binary Merkle hash tree (append-only transparency log, as used in Certificate Transparency / Sigsum / Go Checksum Database). Each leaf is `SHA-256(0x00 || canonical_audit_event)` and internal nodes are `SHA-256(0x01 || left || right)`. Checkpoints sign the Merkle Tree Head (`tree_size`, `root_hash`).
- **Security Gains:**
  - **`O(log N)` Consistency Proofs:** A witness or mobile client can mathematically verify that tree size `N2` is a strict append-only extension of tree size `N1` without downloading intermediate audit events (impossible with a linear hash chain, which requires `O(N2 - N1)` linear traversal).
  - **`O(log N)` Member Inclusion Proofs:** A member can receive a compact cryptographic receipt proving their specific trade or dispute outcome was included in the witnessed network log, without exposing any other member's audit events (`VIS-010`, `SEC-015`).
  - **Erasure Compatibility:** Because Circula audit summaries already exclude erasable PII (`SEC-018`), Merkle leaves over audit metadata remain permanently valid after `AnonymiseMember`.
- **Limitations & Risks:**
  - Higher implementation complexity (tile storage, consistency proof generation/verification, strict serialization).
  - Inclusion in the audit log proves *event ordering*, not *global ledger zero-sum conservation (`LED-1`)* or *credit-limit enforcement (`LED-5`)* — full conservation still requires auditing entries (or coupling to state-root commitments / ZK proofs in Tier 4).
- **Fit with Circula:** Promising post-MVP integrity upgrade if networks grow to millions of audit events where linear verification becomes slow or members demand lightweight receipts. **Not required** for current single-community scale; **unadopted**.

### 3.4 Tier 4 — Privacy-Preserving & Decentralized Mutual-Credit Alternatives

Several decentralized and cryptographic mutual-credit architectures exist in research and open-source ecosystems. Each introduces fundamental trade-offs against Circula's design assumptions:

| Paradigm | Representative Approach | Core Properties | Major Trade-Offs vs. Circula (`DEC-001`, `LED-1..7`, `SEC-018`) |
|---|---|---|---|
| **Federated Clearing / Bilateral Trustlines** | Inter-community clearing gateways (e.g., Ripple-style credit paths, Trustlines, Sarafu / Credit Commons clearing protocol) | Communities keep local SQLite ledgers and settle cross-community obligations through bilateral gateway accounts with explicit inter-network credit limits (`LED-1` preserved locally and globally). | Introduces routing complexity, cascading counterparty default risk across communities, and cross-network dispute jurisdiction questions. **Most compatible** future path if cross-community federation is ever requested by the owner. |
| **Agent-Centric Hash Chains** | Holochain / mutual-credit source chains with countersigned bilateral entries and DHT gossip validation | Eliminates central server custody entirely; both parties countersign each trade onto their own append-only chains. | Weak global consistency under network partition (vulnerable to double-spend / credit-limit bypass `LED-5` during splits unless synchronous global locking or heavy witness coordination is added); high mobile/web UX friction; hard `SEC-018` erasure across replicated DHT peers. |
| **Confidential / Zero-Knowledge Mutual Credit** | Pedersen commitments for balances + Bulletproofs / zk-SNARKs proving `sum(entries) == 0` (`LED-1`) and `balance - amount >= -limit` (`LED-5`) without revealing plaintext amounts to the host | Eliminates hosted operator visibility (`TA-5`) into individual member balances and trade sizes while remaining mathematically verifiable. | Dramatic CPU/RAM overhead (incompatible with `1 vCPU / 1 GB RAM` target and progressive-enhancement no-JS HTML `DEC-002`); complicates human dispute resolution (`DOM-018`), administrative adjustments (`DOM-022`), dual-control thresholds (`SEC-011`), and regulatory/governance oversight (`DEC-073`). |
| **Byzantine Fault-Tolerant Replicated Ledger** | Multi-node BFT consensus (e.g., Raft/CometBFT) replicating every posting | Eliminates single-node availability and single-operator write control. | Requires `3f + 1` independently operated nodes, continuous internet quorum, high operational cost for grassroots communities, and directly conflicts with `DEC-001` (single self-hostable binary). |

---

## 4. Comparative Matrix Against Circula Constraints

| Criterion | Tier 0 (Built SQLite + HMAC Anchor) | Tier 1 (`circula.checkpoint.v1` Ed25519) | Tier 2 (M-of-N Witnesses) | Tier 3 (Merkle tlog) | Tier 4a (Federated Clearing) | Tier 4b (ZK / Agent-Centric) |
|---|---|---|---|---|---|---|
| Single binary / `1 vCPU, 1 GB RAM` (`DEC-001`, `DEC-006`) | **Yes** | **Yes** | **Yes** (lightweight witness) | **Yes** (modest tile storage) | Partial (gateway ops) | **No** |
| Preserves no-JS HTML UI (`DEC-002`) | **Yes** | **Yes** | **Yes** | **Yes** | **Yes** | **No** (client keys/proving) |
| Publicly verifiable rollback detection | No (symmetric key) | **Yes** (single key) | **Yes** (quorum) | **Yes** (`O(log N)`) | Per-community | Yes (model-dependent) |
| Defeats host + single-key collusion | No | No | **Yes** | **Yes** (with witnesses) | Partial | **Yes** |
| Compatible with `SEC-018` erasure | **Yes** | **Yes** | **Yes** | **Yes** (metadata leaves) | Per-community | **Hard / Conflicts** |
| Enforces strict `LED-5` credit limits synchronously | **Yes** | **Yes** | **Yes** | **Yes** | Local only; federated bounded | Hard under partition |
| Adoption Status | **Built (`41bee41`)** | **Proposed Interface** | **Research / Unadopted** | **Research / Unadopted** | **Research / Unadopted** | **Research / Unadopted** |

---

## 5. Summary of Non-Binding Research Conclusions

1. **Keep SQLite as the Authoritative Community Ledger:** Nothing in this evaluation justifies replacing SQLite (`DEC-001`) for single-community mutual credit. Embedded SQLite with WAL, append-only triggers, `BEGIN IMMEDIATE`, and `CheckLedger` delivers exact synchronous `LED-1..LED-7` enforcement at minimal operational cost.
2. **Highest-Value Incremental Hardening:** Layering **Tier 1 (`circula.checkpoint.v1` Ed25519 checkpoints)** and optionally **Tier 2 (lightweight M-of-N witness cosigning)** *on top of* the existing SQLite audit chain directly closes Circula's largest cryptographic residual risk (`TA-10` symmetric key forgery & rollback detection) without altering ledger semantics, HTML UX, or `SEC-018` erasure.
3. **Explicit Governance Gate:** Any progression from research to implementation (including Tier 1 Go runtime integration, Tier 2 witnesses, Tier 3 Merkle logs, or Tier 4a Credit-Commons-style federation) MUST follow an explicit owner decision recorded in [`docs/DECISIONS.md`](../DECISIONS.md), a dedicated security review (`SEC-033`), and formal conformance vectors.
