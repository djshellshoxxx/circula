# Circula Protocol & Compartmentalized Architecture Diagrams

- **Status:** Normative companion visual reference (non-generated; see [`GENERATED-DIAGRAMS.md`](GENERATED-DIAGRAMS.md) for JSON-derived diagrams verified byte-for-byte by [`conformance/diagram_qualification.py`](conformance/diagram_qualification.py))
- **Pinned Source Baseline:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged in `98fefe5`)
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md))

---

## 1. Compartmentalized System & Team Ownership Architecture

Shows the strict one-way boundary between **Team A** (language-neutral CPS specs, conformance vectors, pure Rust SDK) and **Team B** (cgo-free Go application runtime, SQLite store, HTML/API/CLI adapters) governed by [`INTERFACE-CONTRACT.md`](INTERFACE-CONTRACT.md).

```mermaid
flowchart TD
  subgraph Specs["Language-Neutral Protocol Authority (Team A)"]
    S_LED["CPS-002 Mutual-Credit Ledger"]
    S_AUD["CPS-013 Audit & Backup Integrity"]
    S_INT["CPS-017 Interop, Wire & Errors"]
    S_SEC["THREAT-MODEL-CRYPTO (TB1..TB4)"]
    S_CON["INTERFACE-CONTRACT v1.0.0"]
    S_VEC["JSON Schemas, Vectors & SMT-LIB"]
  end

  subgraph TeamA["Team A: Pure Rust SDK & Offline Verifiers (sdk/rust/)"]
    A_CORE["circula-core (money, state machines, capacity, errors)"]
    A_ECON["circula-econ (pure unwired controller, reward, budget, activity)"]
    A_AUD["circula-audit (AuditHash, audit-anchor v2, HMAC-v2, CIRCBK1)"]
    A_CHK["circula-checkpoint (circula.checkpoint.v1 Ed25519)"]
    A_CLI["circula-verify & /api/v1 Client SDK"]
  end

  subgraph TeamB["Team B: Production Go Binary (CGO_ENABLED=0)"]
    B_DOM["internal/domain"]
    B_INT["internal/integrity"]
    B_ECON["internal/econ (pure, unwired)"]
    B_REPO["internal/repository"]
    B_SVC["internal/service"]
    B_STORE["internal/store (pure-Go SQLite WAL)"]
    B_HTTP["internal/httpx, internal/api (/api/v1), internal/web"]
    B_CMD["cmd/circula (serve, backup, restore, audit-anchor, audit-mirror)"]
  end

  subgraph DiffTest["Cross-Language Differential Conformance"]
    DIFF["Differential Vector Harness (Go Oracle vs Python vs Rust)"]
  end

  S_LED --> S_CON
  S_AUD --> S_CON
  S_INT --> S_CON
  S_SEC --> S_CON

  S_CON --> A_CORE
  S_CON --> A_ECON
  S_CON --> A_AUD
  S_CON --> A_CHK
  A_CORE --> A_AUD
  A_AUD --> A_CHK
  A_CORE --> A_CLI
  A_AUD --> A_CLI
  A_CHK --> A_CLI

  S_CON --> B_DOM
  S_CON --> B_INT
  S_CON --> B_ECON
  B_DOM --> B_REPO
  B_DOM --> B_INT
  B_REPO --> B_INT
  B_DOM --> B_SVC
  B_REPO --> B_SVC
  B_INT --> B_SVC
  B_REPO --> B_STORE
  B_SVC --> B_HTTP
  B_SVC --> B_CMD
  B_STORE --> B_CMD
  B_HTTP --> B_CMD

  S_VEC --> DIFF
  A_CORE --> DIFF
  A_ECON --> DIFF
  A_AUD --> DIFF
  B_DOM --> DIFF
  B_INT --> DIFF
  B_ECON --> DIFF
  B_CMD --> DIFF
  A_CLI -.->|"HTTP /api/v1 (CPS-017)"| B_HTTP
```

---

## 2. Protocol-to-SDK Crate & Module Dependency Graph

Illustrates exact crate layering inside `sdk/rust/` and its parallel mapping to Go packages and CPS protocol modules (zero cyclic dependencies, `#![forbid(unsafe_code)]`, audited RustCrypto primitives only).

```mermaid
flowchart LR
  subgraph Primitives["Audited Rust Dependencies"]
    P_CRYPTO["sha2, hmac, hkdf, aes-gcm, argon2, ed25519-dalek"]
    P_SAFE["subtle (constant-time), zeroize (memory scrub), uuid (v7)"]
  end

  subgraph Crates["Team A Rust Workspace (sdk/rust/)"]
    C_CORE["circula-core (CPS-002, CPS-017)"]
    C_ECON["circula-econ (CPS-006, CPS-007, activity.go)"]
    C_AUDIT["circula-audit (CPS-013 S1-S5)"]
    C_CHK["circula-checkpoint (CPS-013 S6)"]
    C_CLIENT["circula-client (CPS-017 /api/v1)"]
    C_VERIFY["circula-verify CLI (offline verifier)"]
  end

  P_SAFE --> C_CORE
  P_CRYPTO --> C_ECON
  P_CRYPTO --> C_AUDIT
  P_SAFE --> C_AUDIT
  P_CRYPTO --> C_CHK
  P_SAFE --> C_CHK

  C_CORE --> C_AUDIT
  C_CORE --> C_CLIENT
  C_AUDIT --> C_CHK
  C_CORE --> C_VERIFY
  C_AUDIT --> C_VERIFY
  C_CHK --> C_VERIFY
```

---

## 3. Atomic Two-Leg Mutual-Credit Settlement Sequence (`CPS-002`, `LED-1..7`)

Shows exact execution order across the HTTP adapter, durable service idempotency, serialized SQLite write unit, `postTx`, immutable credit-limit witness, and atomic audit chain head advancement.

```mermaid
sequenceDiagram
  autonumber
  participant Client as Client (Browser / API / Rust SDK)
  participant Edge as TB1 HTTP API (/api/v1 + idemStore)
  participant Svc as TB2 Service (AcceptTransaction + postTx)
  participant DB as TB3 SQLite (Write Gate + BEGIN IMMEDIATE)

  Client->>Edge: POST /api/v1/transactions/{id}/accept (Idempotency-Key, X-Network)
  Edge->>Edge: Auth, CSRF if cookie, rate limit, strict JSON, check in-memory idemStore
  Edge->>Svc: AcceptTransaction(ctx, actor, netID, TxRef)
  Svc->>DB: Acquire write gate + BEGIN IMMEDIATE
  Svc->>DB: Resolve live member, roles, network active/unfrozen, terms (GOV-009)
  Svc->>DB: Check durable idempotency_keys (network, actor, tx.accept, key)
  alt Unexpired key with matching fingerprint
    DB-->>Svc: Return stored result_ref (no posting)
    Svc->>DB: ROLLBACK / end read
    Svc-->>Edge: Original Transaction
    Edge-->>Client: 200 OK (replayed)
  else Unexpired key with mismatched fingerprint
    Svc->>DB: ROLLBACK
    Svc-->>Edge: ErrKeyReused
    Edge-->>Client: 422 idempotency-key-reused
  else Fresh execution
    Svc->>DB: Load tx, verify non-proposer, status=proposed, now < expires_at, parties active
    Svc->>DB: Read fresh payer & payee accounts, check AddBounded (+-2^62) & checkCapacity (LED-5)
    alt Any check fails (expired, inactive, limit exceeded, overflow)
      Svc->>DB: ROLLBACK (zero mutations, key NOT saved)
      Svc-->>Edge: Typed domain.Error
      Edge-->>Client: 403 / 409 / 422 / 423 RFC 9457 Problem
    else All guards pass
      Svc->>DB: Allocate NextLedgerSeq, insert debit (-amt) + posting_credit_checks witness + AddBalance
      Svc->>DB: Insert credit (+amt) + AddBalance, update tx completed + dispute_deadline_at
      Svc->>DB: Insert StatusEvent, Notification, AuditEvent (AuditHash) + advance audit_heads
      Svc->>DB: Insert durable idempotency_keys (7-day TTL) + COMMIT
      Svc-->>Edge: Completed Transaction + BalanceView
      Edge->>Edge: Cache 200 response in 24h in-memory idemStore
      Edge-->>Client: 200 OK (status=completed, posted_ledger_seq, account)
    end
  end
```

---

## 4. Offline Verification, Backup Integrity, and External Checkpoint Trust Flow (`CPS-013`, `TB3` -> `TB4`)

Shows how read-only verification (`CheckLedger`), encrypted backup verification (`CIRCBK1` + Manifest HMAC-v2), off-host `audit-anchor` v2, and proposed `circula.checkpoint.v1` Ed25519 checkpoints detect tampering and rollback independently of the live host.

```mermaid
flowchart TD
  LIVE["Live SQLite DB (WAL + triggers)"]
  VIEW["Read-Only Snapshot (PRAGMA query_only=ON)"]
  CHECK["integrity.CheckLedger (LED-1..7 + historical credit witnesses + CheckAudit + audit_heads)"]

  VAC["VACUUM INTO Private Staging (0700 leased dir)"]
  ENC["CIRCBK1 AES-256-GCM Chunked Container (verify-by-decrypt)"]
  MAN["Manifest JSON + HMAC-v2 (circula-backup-v2 prefix, file cleared)"]
  ANC["Off-Host audit-anchor v2 (db_id + networks + platform + HMAC-SHA256)"]
  MIR["Append-Only auditMirror JSONL (metadata only, no PII summaries)"]
  CHK["Proposed circula.checkpoint.v1 (length-prefixed preimage + Ed25519 M-of-N signatures)"]
  OFFV["Independent Offline Verifier (Go CLI or Team A Rust circula-verify)"]

  LIVE --> VIEW
  VIEW --> CHECK
  LIVE --> VAC
  VAC --> CHECK
  VAC --> ENC
  ENC --> MAN
  LIVE --> ANC
  LIVE -.->|"Post-commit FIFO"| MIR
  LIVE -.->|"Proposed external witness"| CHK

  ENC --> OFFV
  MAN --> OFFV
  ANC --> OFFV
  CHK -.->|"Public keys (no signing secret)"| OFFV
  OFFV --> RES["Verified Conservation, Audit Continuity & Rollback Freedom (or Fail-Closed Findings)"]
```
