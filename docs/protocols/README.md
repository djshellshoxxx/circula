# Circula Protocol Specification (CPS)

- **Pinned Authoritative Source Baseline:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged in `98fefe5`)
- **Legacy JSON Model Recovery Baseline:** `29a2a2714bf426e642245fa445b905baaa4a36a9` (preserved verbatim in existing JSON schemas/vectors and byte-verified [`GENERATED-DIAGRAMS.md`](GENERATED-DIAGRAMS.md))
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; commercial dual licence terms unpublished — see [`LICENSING.md`](../../LICENSING.md))

**Purpose:** Preserve Circula's mutual-credit accounting, audit integrity, cryptographic verification, and HTTP wire interoperability as language-neutral specifications and independently testable contracts, enabling independent clients and the **Team A Rust SDK workstream** (`sdk/rust/`, governed by [`INTERFACE-CONTRACT.md`](INTERFACE-CONTRACT.md)) without inspecting Go source code.

**Authority Boundary:** Existing [`docs/specs/`](../specs/README.md) and [`docs/DECISIONS.md`](../DECISIONS.md) remain authoritative for product policy. Approved 2026-12-16 owner directions (with open semantics) and unadopted PR #163 / `internal/econ/` pure modules are explicitly separated from implemented normative rules. Nothing in this collection activates experimental economics or replaces the embedded SQLite ledger (`DEC-001`).

---

## Authoritative Specifications & Cross-Team Contracts

| Document | Scope | Classification | Pinned Baseline |
|---|---|---|---|
| [CPS-002 — Mutual-Credit Ledger](CPS-002-mutual-credit.md) | `LED-1..7`, integer money & bounds, state machines, atomic two-leg settlement (`postTx`), reservations & over-limit recovery, idempotency, compensating reversals, reconciliation | **Normative (Implemented)** + recorded 2026-12-16 directions | `41bee41` |
| [CPS-013 — Audit & Backup Integrity](CPS-013-audit-integrity.md) | `\x1f`-delimited SHA-256 `AuditHash`, sorted `subject_ids`, `audit_heads`, off-host `audit-anchor` v2, `auditMirror`, Backup Manifest HMAC-v2 (`circula-backup-v2\n`), `CIRCBK1` AES-256-GCM, and proposed `circula.checkpoint.v1` | **Normative (Implemented §1–§5)** / **Proposed Interface (§6)** | `41bee41` |
| [CPS-017 — Interoperability & Versioning](CPS-017-interoperability-versioning.md) | `/api/v1` semver rules, signed `int64` minor-unit wire strings, strict JSON decoding, complete RFC 9457 error code catalog, capability discovery, adapter rules, independent client checklist | **Normative (Implemented)** / **Proposed Extension (§4.2)** | `41bee41` |
| [Shared Interface Contract v1.0](INTERFACE-CONTRACT.md) | Team A (Protocol & Rust SDK) ↔ Team B (Go Application Engineering) boundary contracts, ownership matrix, Mermaid dependency graph, adapter rules, milestones M0–M4 | **Active Cross-Team Contract v1.0.0** | `41bee41` |
| [Threat Model & Crypto Requirements](THREAT-MODEL-CRYPTO.md) | Trust boundaries `TB1..TB4`, explicit trust assumptions, defensive threat analysis (replay, rollback, DB tampering, authz, privacy), approved Go/Rust primitives, constant-time & zeroization rules | **Normative Security Reference** | `41bee41` |
| [Protocol & Architecture Diagrams](ARCHITECTURE-DIAGRAMS.md) | Hand-authored Mermaid diagrams: Team A/B compartmentalization, Rust crate dependency graph, atomic settlement sequence, offline verification flow | **Normative Companion Diagrams** | `41bee41` |
| [Source Traceability & Conflicts](TRACEABILITY.md) | Pinned source commit `41bee41549c3e4c70c66cb2b31e860d5ec72e07f`, exact Git blob SHAs (including post-PR #168 `activity.go`, `GOV-021`, `AUD4-F02`, `SEC-028`, `SEC-018`), and recorded spec-vs-code conflicts | **Source Inventory** | `41bee41` |
| [Ledger Architecture Research](LEDGER-RESEARCH.md) | Comparative evaluation of externally signed checkpoints, M-of-N witnesses, Merkle/transparency logs, and decentralized/ZK mutual-credit alternatives | **RESEARCH / UNADOPTED ONLY** | `41bee41` |

---

## Team A Rust SDK Workstream

The **Team A Protocol & Rust SDK** workstream (`sdk/rust/`, governed by [`INTERFACE-CONTRACT.md`](INTERFACE-CONTRACT.md)) builds pure, `#![forbid(unsafe_code)]`, `AGPL-3.0-only` Rust crates implementing the normative contracts above (`circula-core`, `circula-econ`, `circula-audit`, `circula-checkpoint`, and offline verification / `/api/v1` client tooling) with cross-language differential conformance against Team B's Go baseline (`CGO_ENABLED=0` preserved).

---

## Draft Recovery Collection & Supplements

CPS numbers are document identifiers, not replacement requirement IDs. Every normative clause maps to existing IDs in `docs/specs/` or receives a reviewed non-colliding ID.

- [Master and portability contract](CPS-000-master.md) *(draft recovery)*
- [Ledger, settlement and credit summary](CPS-001-004-ledger.md) *(draft recovery; superseded in detail by [CPS-002](CPS-002-mutual-credit.md))*
- [Transaction lifecycle recovery](CPS-003-transition-recovery.md) *(draft recovery)*
- [Reservation & capacity recovery](CPS-004-reservation-recovery.md) *(draft recovery with executed SQL/capacity checkpoints)*
- [Adaptive incentives and rewards](CPS-005-010-economics.md) *(draft recovery — pure/unwired, PR #163 not adopted)*
- [Canonical controller replay](CPS-006-canonical-replay.md) *(draft recovery — `econ.input.v2`, pure/unwired)*
- [Dispute decisions and reviewer independence](CPS-012-dispute-decisions.md) (recovered partial contract)
- [Governance, integrity and recovery summary](CPS-011-017-integrity.md) *(draft recovery; audit/wire expanded in [CPS-013](CPS-013-audit-integrity.md) and [CPS-017](CPS-017-interoperability-versioning.md))*
- [Simulation and conformance](CPS-018-019-conformance.md) *(draft recovery)*
- [Parallel mission](MISSION.md)

## Machine-Readable Models, Formal Invariants & Generated Diagrams

- [Money model](money-model.json), [schema](money-model.schema.json), and [SMT-LIB invariants](money-invariants.smt2)
- [Transaction state machine](transaction-model.json) and [schema](transaction-model.schema.json)
- [Capacity model](capacity-model.json) and [schema](capacity-model.schema.json)
- [Workflow and architecture graphs](workflow-graphs.json) and [schema](workflow-graphs.schema.json)
- [Generated diagram views](GENERATED-DIAGRAMS.md) *(derived byte-for-byte from JSON models; verified by [`conformance/diagram_qualification.py`](conformance/diagram_qualification.py))*
- [Coverage registry](machine-readable-coverage.json) and [schema](machine-readable-coverage.schema.json)
- [Controller fixtures](controller-vectors.json), [multicategory fixtures](controller-multicategory-vectors.json), [math](controller-math.json), [decisions](controller-decisions.json), and [SMT-LIB invariants](controller-invariants.smt2)
- [Reward fixtures](reward-vectors.json), [boundary fixtures](reward-boundary-vectors.json), [schema](reward-vector.schema.json), [math](reward-math.json), [binding](reward-binding.json), and [SMT-LIB invariants](reward-invariants.smt2)
- [Budget model](budget-model.json), [traces](budget-traces.json), and [SMT-LIB invariants](budget-invariants.smt2)
- [Machine-readable contract and qualification gaps](MACHINE-READABLE.md)
