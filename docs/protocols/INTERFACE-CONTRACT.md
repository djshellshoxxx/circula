# Circula Team A ↔ Team B Shared Interface Contract

- **Contract Version:** `1.0.0` (semver: `MAJOR.MINOR.PATCH`)
- **Status:** Active cross-team boundary contract
- **Pinned Reference Baseline:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged in `98fefe5`)
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md))
- **Parties:**
  - **Team A — Protocol, Formal Conformance & Rust SDK:** Language-neutral CPS specifications, machine-readable schemas/vectors, differential conformance runners, threat model, and pure Rust SDK crates (`sdk/rust/`).
  - **Team B — Application Engineering:** Go production binary (`cmd/circula`), domain/service/store runtime (`internal/*`), SQLite migrations, server-rendered HTML UI, `/api/v1` HTTP adapter, operational tooling, and release packaging.

> [!IMPORTANT]
> **Non-Disruption Guarantee:** This contract strictly preserves Circula's existing Go single-binary runtime (`DEC-001`, `DEC-003`, cgo-free SQLite release targets) and existing `docs/specs/` authority. Team A crates and specifications MUST NOT break Team B's build, introduce `cgo`, alter runtime schema or policies silently, or promote unadopted PR #163 economic proposals.

---

## 1. Compartmentalization Principles and Change Governance

1. **Unidirectional Specification Authority:** Language-neutral protocol specifications (`CPS-002`, `CPS-013`, `CPS-017`) and pinned machine-readable vectors define the mathematical, structural, and cryptographic invariants shared across Go and Rust. Neither team silently diverges from the pinned baseline.
2. **Zero Circular Dependencies:** Team B's Go production binary MUST NOT depend on Rust FFI/cgo at compile time (preserving `DEC-001` / `DEC-003` five-target cgo-free builds). Team A's Rust crates MUST NOT link against Go runtime internals or SQLite driver quirks; they interoperate exclusively through pure data contracts, canonical byte encodings, JSON/CLI differential adapters, and `/api/v1`.
3. **Cross-Boundary Change Gate:** Any change to an interface in Section 3 requires:
   - Explicit semver bump of this contract (`PATCH` for clarifications/typos, `MINOR` for strictly additive non-breaking fields/codes/vectors, `MAJOR` for breaking wire or framing changes),
   - Updated conformance test vectors passing on **both** the Go reference implementation (Team B) and the Rust SDK implementation (Team A), and
   - Owner sign-off whenever a change affects product policy, monetary bounds, licence terms, or open decisions in [`docs/DECISIONS.md`](../DECISIONS.md).
4. **Status Separation:** Every contract surface carries an explicit maturity tag: **`NORMATIVE-IMPLEMENTED`** (live in Go baseline `41bee41`), **`PURE-UNWIRED`** (implemented in pure `internal/econ/`, not wired to service/API/store), or **`PROPOSED-INTERFACE`** (versioned specification target not yet built in Go).

---

## 2. Shared Dependency Graph

```mermaid
flowchart TD
  subgraph SpecLayer["Shared Protocol Specifications & Vectors (Team A Owned)"]
    CPS002["CPS-002 Mutual-Credit Ledger"]
    CPS013["CPS-013 Audit & Backup Integrity"]
    CPS017["CPS-017 Interop, Wire & Errors"]
    SCHEMAS["JSON Schemas, SMT-LIB & Vectors"]
    CONTRACT["INTERFACE-CONTRACT v1.0.0"]
    THREAT["THREAT-MODEL-CRYPTO"]
  end

  subgraph TeamA["Team A: Pure Rust SDK & Verifiers (sdk/rust/)"]
    RCORE["circula-core (money, state machines, capacity, errors)"]
    RECON["circula-econ (pure controller, reward, budget, activity)"]
    RAUDIT["circula-crypto (AuditHash, audit-anchor, backup HMAC-v2, CIRCBK1)"]
    RCHK["circula-crypto::checkpoint (circula.checkpoint.v1 Ed25519)"]
    RCLI["circula-verify / client SDK (offline verifier & /api/v1 client)"]
  end

  subgraph TeamB["Team B: Production Go Application (internal/, cmd/)"]
    GDOM["internal/domain (money, statemachine, audit, errors, policy)"]
    GINT["internal/integrity (CheckLedger, AuditHash, historical limits)"]
    GECON["internal/econ (pure unwired controller, reward, budget, activity)"]
    GREPO["internal/repository (driver-neutral contracts)"]
    GSVC["internal/service (posting, transactions, reversal, idempotency, auth)"]
    GSTORE["internal/store (pure-Go SQLite WAL + triggers + migrations)"]
    GAPI["internal/api & internal/web (/api/v1, HTML, httpx)"]
    GCMD["cmd/circula (serve, backup, restore, audit-anchor, audit-mirror)"]
  end

  subgraph Conformance["Cross-Language Differential Conformance"]
    HARNESS["Conformance Runners & Go/Rust Differential Suite"]
  end

  CPS002 --> CONTRACT
  CPS013 --> CONTRACT
  CPS017 --> CONTRACT
  THREAT --> CONTRACT
  SCHEMAS --> HARNESS

  CONTRACT --> RCORE
  CONTRACT --> RECON
  CONTRACT --> RAUDIT
  CONTRACT --> RCHK
  RCORE --> RAUDIT
  RAUDIT --> RCHK
  RCORE --> RCLI
  RAUDIT --> RCLI
  RCHK --> RCLI

  CONTRACT --> GDOM
  CONTRACT --> GINT
  CONTRACT --> GECON
  GDOM --> GREPO
  GDOM --> GINT
  GREPO --> GINT
  GDOM --> GSVC
  GREPO --> GSVC
  GINT --> GSVC
  GREPO --> GSTORE
  GSVC --> GAPI
  GSVC --> GCMD
  GSTORE --> GCMD
  GAPI --> GCMD

  RCORE --> HARNESS
  RECON --> HARNESS
  RAUDIT --> HARNESS
  GDOM --> HARNESS
  GINT --> HARNESS
  GECON --> HARNESS
  GCMD --> HARNESS
  RCLI -.->|"HTTP /api/v1 (CPS-017)"| GAPI
```

*(Additional compartmentalization, trust-boundary, and sequence diagrams are maintained in [`ARCHITECTURE-DIAGRAMS.md`](ARCHITECTURE-DIAGRAMS.md). Auto-generated JSON model views remain byte-pinned in [`GENERATED-DIAGRAMS.md`](GENERATED-DIAGRAMS.md).)*

---

## 3. Exact Cross-Team Technical Contracts (v1.0.0)

### 3.1 Domain & Mutual-Credit Ledger Contract (`NORMATIVE-IMPLEMENTED` — [`CPS-002`](CPS-002-mutual-credit.md))

| Primitive / Surface | Exact Type / Signature Contract | Pinned Go Reference | Rust SDK Target |
|---|---|---|---|
| Monetary scalar | Signed `int64` (`i64`) minor units; zero floating point (`LED-7`) | `internal/domain/money.go` | `circula_core::money::MinorUnits` |
| Platform bounds | `MaxDecimals = 4`, `MaxPolicyAmount = 1<<50`, `MaxBalance = 1<<62` | `money.go`, `policy.go` | `circula_core::money::consts` |
| Checked arithmetic | `AddChecked(a, b) -> Option<i64>`, `AddBounded(bal, delta) -> Option<i64>` within `±2^62` | `money.go:88-102` | `checked_add`, `bounded_add` |
| Human decimal parse/format | `ParseAmount(s, decimals)` (no signs/exponents/excess frac, trims WS, accepts `"0"`), `FormatAmount(v, decimals)` (safe for `i64::MIN`) | `money.go:16-79` | `parse_amount`, `format_amount` |
| Wire minor-unit string | Canonical unsigned base-10 string `^[1-9][0-9]*$` (or `"0"` if `allowZero`), max 19 chars, fits `i64`; outbound signed `FormatInt(v, 10)` | `internal/api/decode.go:143-170` | `parse_minor_wire`, `format_minor_wire` |
| Transaction state machine | 8 statuses (`proposed`, transient `accepted`, `completed`, `declined`, `cancelled`, `expired`, `disputed`, `reversed`), 8 commands, exact `txTransitions` table | `internal/domain/statemachine.go:10-73` | `TxStatus`, `TxCommand`, `next_tx_status` |
| Member & account state | 4 member statuses (`pending`, `active`, `suspended`, `departed`), `AccountStateFor` (`active`/`frozen`/`closed`) | `statemachine.go:75-114` | `MemberStatus`, `AccountState` |
| Dispute state machine | 5 statuses (`open`, `under_review`, `posting_pending`, `resolved`, `withdrawn`), 3 outcomes, 5 commands | `statemachine.go:117-181` | `DisputeStatus`, `DisputeCommand`, `next_dispute_status` |
| Capacity & effective limit | `EffectiveLimit(def, override, expires, now)` (strict `now < expires`), `checkCapacity` (system exempt from limit, not `±2^62`), `ReservedOutgoing` (`created_by == payer.member_id`) | `types.go:137-142`, `posting.go:15-33`, `sqlite_account.go:73-80` | `effective_limit`, `check_capacity`, `available_credit` |
| Canonical error codes | All 19 `domain.Code` values + HTTP status mapping & RFC 9457 URN `urn:circula:problem:<code>` | `errors.go`, `terms.go`, `audit_dualcontrol.go`, `audit_recovery.go`, `audit_mfa.go`, `api/respond.go` | `ErrorCode`, `ProblemDetails` |

### 3.2 Pure Economics Contract (`PURE-UNWIRED` — NOT Active Ledger Policy)

> [!WARNING]
> Every module in `internal/econ/` is **pure, side-effect-free, and NOT wired** into any Circula service, API, or storage path. Team A's Rust port (`circula-econ`) MUST match Go arithmetic bit-for-bit for cross-language replay and simulation verification, while keeping **no production activation** and **no invented default weights**.

| Module | Exact Normative Contract | Pinned Go Reference | Status |
|---|---|---|---|
| Adaptive controller | `Step(Policy, State, Snapshot) -> Result<Candidate>` + `InputHash` (`econ.input.v2` length-prefixed SHA-256); exact truncation-toward-zero EWMA, deadband, warmup, cohort floor, step cap, guardrail/pause increase block, `Oscillating(deltas, maxFlips)` | `internal/econ/controller.go` (`71e5c664...`), `CPS-006` | `PURE-UNWIRED` (PR #163 draft, unadopted) |
| Reward arithmetic | `ComputeReward(RewardInput) -> Result<RewardResult>`: `floor(Base*WeightBP*PrivacyBP*QualityBP / 10000^3)` via arbitrary-precision `BigInt`/`u128` wide math, overflow check before caps, cap precedence `member -> category -> budget`, `MaxFactorBP = 50000` | `internal/econ/reward.go` (`f1ca93a2...`), `CPS-007` | `PURE-UNWIRED` (PR #163 draft, unadopted) |
| Incentive budget | `Budget{Limit, Committed, Spent}`: `Valid()`, `Remaining()`, `Reserve(n)`, `Settle(n)`, `Release(n)`; gross spent invariant `0 <= Committed, Spent` and `Committed + Spent <= Limit` | `internal/econ/budget.go` (`f9c78ed2...`) | `PURE-UNWIRED` (PR #163 draft, unadopted) |
| Activity weighting | `Score(ActivityPolicy, member, events) -> Result<ScoreBreakdown>`: `MaxPolicyValue = 2^31-1`, `MaxRepeatsCap = 2^20`, `MaxListingsCap = 2^20`, no defaults; listings `<` trade weight, unique counterparty & item bonuses (items from trades only), repeat decay `mulDivTrunc(last, num, den)` capped at `MaxRepeatsCounted`, self-trades rejected, all events validated | `internal/econ/activity.go` (`cabc1d53...`) | `PURE-UNWIRED` (2026-12-16 direction only; no numeric weights approved; open aggregate listing cap note in DECISIONS §6) |

### 3.3 Audit, Integrity, and Cryptographic Contract ([`CPS-013`](CPS-013-audit-integrity.md) & [`THREAT-MODEL-CRYPTO`](THREAT-MODEL-CRYPTO.md))

| Mechanism | Exact Framing / Primitive Contract | Pinned Go Reference | Status |
|---|---|---|---|
| `AuditHash` | 16 fields separated by `0x1F` (`\x1f`), `SubjectIDs` sorted ascending & comma-joined, `OccurredAt.UnixMilli()`, SHA-256 lowercase 64-hex | `internal/integrity/check.go` (`a4496a98...`) | `NORMATIVE-IMPLEMENTED` |
| `CheckAudit` & `audit_heads` | Contiguous `seq` starting at `1`, `PrevHash` match, `AuditHash` match, head `(seq, hash)` exact match | `check.go`, `0002_hardening.sql` | `NORMATIVE-IMPLEMENTED` |
| Historical credit-limit verification | Replay entries per account with `BigInt` running balance against immutable `posting_credit_checks` witness and historical `network_policies` version | `internal/integrity/credit_limits.go` (`7753f26d...`) | `NORMATIVE-IMPLEMENTED` |
| Off-host Audit Anchor v2 | JSON `version: 2`, `db_id = hex(SHA-256("circula-db-id:" + first_id)[:8])`, `networks[]` + `platform`, constant-time HMAC-SHA256 over compact JSON with `mac` omitted | `cmd/circula/auditanchor.go` (`600bb4e9...`) | `NORMATIVE-IMPLEMENTED` |
| Backup Manifest HMAC-v2 | `HMAC-SHA256(key, "circula-backup-v2\n" || compact_struct_json)` with `hmac_sha256` omitted and `"file":""` present; constant-time compare; legacy v1 verify-only; SEC-028 plaintext refusal / `"synthetic-dev-test"` | `cmd/circula/snapshot.go` (`009f9f7e...`) | `NORMATIVE-IMPLEMENTED` |
| Encrypted Backup Container | `CIRCBK1` 36-byte header, HKDF-SHA256 (`"circula backup encryption v1"`) or Argon2id (`t=3, m=64MiB, p=4`), AES-256-GCM chunked (`nonce = prefix || u32be(idx)`, `AAD = header || u64be(idx) || final`) | `cmd/circula/backupcrypt.go` (`02966d94...`) | `NORMATIVE-IMPLEMENTED` |
| External Signed Checkpoint | `circula.checkpoint.v1` length-prefixed canonical preimage + Ed25519 single/threshold signatures + monotonic rollback/equivocation verifier | `CPS-013` §6 | `PROPOSED-INTERFACE` |

### 3.4 Transport & HTTP Wire Contract (`NORMATIVE-IMPLEMENTED` — [`CPS-017`](CPS-017-interoperability-versioning.md))

- Base path `/api/v1`, strict JSON decoding (`application/json`, `application/merge-patch+json`, duplicate-key & unknown-field rejection, case-sensitive field names, 64 KiB cap).
- Authentication: `Authorization: Bearer cir_...` OR `__Host-circula_session` / `circula_session` cookie + `X-CSRF-Token` (`circula-csrf-v2\x00`), `X-Network` tenant header.
- Concurrency & Retry: `Idempotency-Key` (`1..255` printable ASCII), `Idempotent-Replayed: true`, strong `ETag` + `If-Match`, opaque HMAC-signed cursor pagination (`next_cursor`), RFC 9457 `application/problem+json`.

---

## 4. Team Ownership Matrix

| Area / Path | Owner Team | Consumer Team | Stability Guarantee | Change Gate |
|---|---|---|---|---|
| `docs/protocols/CPS-*.md`, `INTERFACE-CONTRACT.md`, `THREAT-MODEL-CRYPTO.md`, `LEDGER-RESEARCH.md`, `ARCHITECTURE-DIAGRAMS.md` | **Team A** | Team B, External Clients | Semver per contract | Review against pinned Go baseline + owner sign-off for policy changes |
| `docs/protocols/*.json`, `*.schema.json`, `*.smt2`, `docs/protocols/conformance/*`, `GENERATED-DIAGRAMS.md` | **Team A** | Team B, CI Conformance | Byte-verified schemas & deterministic regeneration | All conformance Python/Node/Go/Rust runners MUST pass |
| `sdk/rust/` (Rust crates, Cargo workspace, Rust CLI verifiers & client) | **Team A** | External integrators, Team B QA/ops | Semver crate API, `AGPL-3.0-only`, zero unsafe crypto | `cargo test`, `clippy`, differential vector parity with Go |
| `docs/specs/*`, `docs/DECISIONS.md`, `docs/TRACEABILITY.md`, `LICENSING.md` | **Product Owner / Team B** | Team A (read-only authority) | Authoritative product specs | Owner decision / Team B traceability generator |
| `internal/domain/`, `internal/integrity/`, `internal/econ/` | **Team B** | Team A (reference oracle) | Breaking changes require Contract major bump | Go CI (`go test -race`, `vet`, `golangci-lint`, `govulncheck`) + Team A vector parity |
| `internal/repository/`, `internal/service/`, `internal/store/`, `internal/api/`, `internal/web/`, `internal/httpx/`, `cmd/circula/` | **Team B** | External API clients, Operators | `/api/v1` backward compatibility (`API-073..078`); forward-only migrations | Full Team B CI + release packaging (`DEC-003`) |

---

## 5. Compatibility Adapter Rules

1. **Process-Boundary Conformance First (No cgo in Go Binary):** Cross-language differential testing between Team A (Rust) and Team B (Go) MUST operate via standalone JSON/stdin-stdout adapter binaries or shared fixture files. Team B's `cmd/circula` binary remains 100% pure Go (`CGO_ENABLED=0`, `DEC-001`, `DEC-003`).
2. **Offline Verification Interoperability:** Team A's Rust verifier crates MUST read the exact file formats produced by Team B's `cmd/circula` (`*.db` SQLite read-only snapshots, `*.db.enc` `CIRCBK1` containers, `*.manifest.json`, `*.anchor.json`, and ZIP exports) without requiring any modification to Team B's on-disk schema.
3. **Vocabulary Adapters:** Any Rust HTTP client targeting `/api/v1` MUST apply the exact wire translations in `CPS-017` §5 (`"pay"`/`"receive"`, RFC 6901 field pointer names, signed decimal strings for `_minor`, `X-Network`, `Idempotency-Key`, `If-Match`).
4. **Future FFI / WASM Boundary (Optional, Unscheduled):** If a future owner decision authorizes embedding Rust verification or client code into browser/mobile/native consumers via WebAssembly or C-ABI FFI, all boundary crossings MUST use explicit versioned structs/byte buffers (zero shared heap ownership, explicit error codes, memory zeroization of key material across the boundary).
5. **Fallback & Rollback Safety:** Every Team A milestone is strictly additive. If any Rust SDK release is rolled back or disabled, Team B's Go server, SQLite database, backups, and `/api/v1` clients continue operating with zero regression.

---

## 6. Progressive Migration Milestones

| Milestone | Scope | Team A Deliverable | Team B Deliverable / Dependency | Exit Gate |
|---|---|---|---|---|
| **M0 — Spec Freeze & Boundary Contract** | Pin post-PR #168 baseline `41bee41`, publish normative `CPS-002`, `CPS-013`, `CPS-017`, `INTERFACE-CONTRACT`, `THREAT-MODEL-CRYPTO`, `LEDGER-RESEARCH`, updated `TRACEABILITY.md` | Complete normative specs & diagrams; zero Go/JSON regressions | Maintain `main` stability & `docs/DECISIONS.md` | `diagram_qualification.py` passes; zero spec-vs-code untracked conflicts |
| **M1 — Pure Rust Core & Differential Parity** | Implement `circula-core`, `circula-econ`, `circula-crypto` in `sdk/rust/` (zero `unsafe`, audited RustCrypto crates, `zeroize`, `subtle`) | Rust workspace + JSON differential test runner matching Go vectors (`money`, `capacity`, `statemachine`, `controller`, `reward`, `budget`, `activity`, `AuditHash`, `manifestMAC`, `CIRCBK1`) | Existing Go baseline as differential oracle (no Go refactor required) | 100% pass across Go + Python + Rust conformance suites |
| **M2 — Offline Verifier & Signed Checkpoint (`circula.checkpoint.v1`)** | Standalone Rust CLI verifying SQLite snapshots, backup `CIRCBK1` + HMAC-v2 manifests, `audit-anchor` v2, and Ed25519 `circula.checkpoint.v1` witness checkpoints | `circula-crypto::checkpoint` module + `circula-verify` CLI + positive/negative rollback/equivocation test vectors | Optional read-only integration or sidecar invocation after owner review | Independent verification of real Team B backup/snapshot fixtures; rollback/tamper negative tests pass |
| **M3 — Typed `/api/v1` Client SDK** | Ergonomic, type-safe Rust `/api/v1` client enforcing `CPS-017` checklist (strict `i64` money, idempotency, ETag, cursor pagination, RFC 9457 error typing) | `circula-client` crate + contract integration tests against live Go `circula serve` | Stable `/api/v1` contract + OpenAPI 3.1 parity | End-to-end contract suite passing against Team B server |
| **M4 — Governed Runtime Adoption *(Owner-Gated)*** | Optional wiring of `circula.checkpoint.v1` into `cmd/circula` backup/restore workflows or adoption of resolved 2026-12-16 owner directions (membership probation, 2-of-3 operator auth, 60m backups, signed rollback detection) | Protocol v1.1 / v2.0 spec amendments + updated conformance vectors | Go service/CLI implementation after explicit owner approval of open semantics | Owner sign-off, independent security audit (`SEC-033`), full release gate |
