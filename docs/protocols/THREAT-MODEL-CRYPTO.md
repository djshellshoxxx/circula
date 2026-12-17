# Circula Compartmentalized Security Architecture, Threat Model, and Cryptographic Requirements

- **Status:** Authoritative protocol security & cryptographic reference (defensive extension of [`docs/specs/09-security-privacy.md`](../specs/09-security-privacy.md))
- **Version:** `1.0.0`
- **Pinned Source Baseline:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged in `98fefe5`)
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md))
- **Scope:** Trust boundaries `TB1..TB4`, explicit trust assumptions, defensive threat analysis (replay, rollback, unauthorized DB modification, authorization, privacy minimization), approved audited cryptographic primitives, and constant-time / memory-zeroization requirements across both Team B (Go runtime) and Team A (Rust SDK).
- **Attestation Disclaimer:** This document does NOT claim formal certification, anonymity, or completion of the independent external security review required prior to hosted launch (`SEC-033`).

---

## 1. Compartmentalized Security Architecture and Trust Boundaries (`TB1` .. `TB4`)

Circula enforces defense-in-depth across four explicit trust boundaries. Every crossing validates inputs fail-closed, never relies on client-asserted privilege or financial state, and preserves tenant (`network_id`) isolation.

```mermaid
flowchart LR
  subgraph Untrusted["Untrusted Zone"]
    CLIENT["Browser / API Client / Malicious Actor"]
    PROXY["Reverse Proxy (optional, trusted-proxies CIDR)"]
  end

  subgraph Edge["TB1: HTTP Edge & Transport Boundary"]
    TLS["TLS + HSTS + Security Headers"]
    RL["IP & Principal Rate Limiter + Body Cap (64 KiB API / 1 MiB Web)"]
    AUTHN["Session Cookie (__Host-) / Bearer cir_ / CSRF (HMAC-v2)"]
    DECODE["Strict JSON Decoder + Credential-in-Query Gate"]
  end

  subgraph Core["TB2: Service Authorization & Domain Core"]
    AUTHZ["Live RBAC, Tenant Scope, Dual-Control, Break-Glass & AUD4-F02 Cooldown"]
    DOMAIN["Pure Domain Invariants (LED-1..7, Checked i64, State Machines)"]
    IDEM["Durable Idempotency & Posting Engine (postTx)"]
  end

  subgraph Storage["TB3: Persistence & Local Integrity Boundary"]
    GATE["Process Lock + Write Gate + BEGIN IMMEDIATE / query_only Views"]
    SQLITE["SQLite WAL + Append-Only Triggers + recursive_triggers + secure_delete"]
    AUDIT["SHA-256 Audit Chain + audit_heads + posting_credit_checks"]
  end

  subgraph OffHost["TB4: Off-Host Custody, Backups & External Witness"]
    BKUP["CIRCBK1 AES-256-GCM Backups + Manifest HMAC-v2 (SEC-028)"]
    ANCHOR["Off-Host audit-anchor v2 (HMAC) / auditMirror (Metadata JSONL)"]
    WITNESS["Proposed External Witness (circula.checkpoint.v1 Ed25519)"]
    SECRETS["Secret Files / Env Only (Never DB, Flags, or Logs)"]
  end

  CLIENT --> PROXY
  PROXY --> TLS
  TLS --> RL
  RL --> AUTHN
  AUTHN --> DECODE
  DECODE --> AUTHZ
  AUTHZ --> DOMAIN
  DOMAIN --> IDEM
  IDEM --> GATE
  GATE --> SQLITE
  SQLITE --> AUDIT
  SQLITE --> BKUP
  AUDIT --> ANCHOR
  AUDIT -.->|"Proposed v1"| WITNESS
  SECRETS -.->|"Key Injection"| AUTHN
  SECRETS -.->|"Key Injection"| BKUP
  SECRETS -.->|"Key Injection"| ANCHOR
```

### 1.1 Boundary Definitions

| Boundary | Controlled Surface | Untrusted Inputs Crossing In | Mandatory Security Controls |
|---|---|---|---|
| **TB1 — Network & HTTP Edge** | `internal/httpx`, `internal/api`, `internal/web` | Raw TCP/TLS requests, `X-Forwarded-*` headers, cookies, Bearer tokens, JSON/form bodies, query params, cursors | `trusted-proxies` CIDR allowlist (`DEC-043`); HTTPS & HSTS (`SEC-022`); `__Host-` Secure/HttpOnly/SameSite cookies (`DEC-033`); HMAC-SHA256 CSRF bound to session (`circula-csrf-v2\x00`); IP & principal fixed-window rate limits; 64 KiB API body cap; `credentials-in-query` block (`API-012`); strict JSON decoder (no duplicate keys, no unknown fields, exact case `A2-01`); HMAC-signed opaque cursors (`<=4096B`). |
| **TB2 — Service Authorization & Domain Core** | `internal/service`, `internal/domain`, `internal/integrity`, `internal/passwordwork` | Normalized `domain.Actor` + typed command DTOs | Default-deny server-side authorization (`SEC-009`); live DB membership/role/status resolution on every call; cross-tenant `404` indistinguishability (`API-017`); `MustChangePassword` write block; `cookieOnly` enforcement for sensitive routes; `SEC-011` dual control & 24h rolling cap; `SEC-013`/`A3-F02` break-glass read/stabilise-only boundary; `AUD4-F02` 72h credential-recovery cooldown & resetter-party conflict refusal; `GOV-021` 48h objection & 14-day temporary admin bounds; `LED-1..7` checked math & state machines; bounded Argon2id concurrency admission (`passwordwork`, max 2 concurrent ops = 128 MiB peak). |
| **TB3 — Persistence & Local Integrity** | `internal/repository`, `internal/store`, SQLite WAL | Serialized `Store.Update` write units and `Store.View` read snapshots | Cross-process OS lockfile (`DEC-030`); in-process channel write gate + `BEGIN IMMEDIATE`; `Store.View` enforces `PRAGMA query_only=ON` (`DEC-032`); `PRAGMA trusted_schema(0)` (`E-02`); `PRAGMA foreign_keys(1)`; `PRAGMA recursive_triggers(1)`; `PRAGMA secure_delete(1)` (`RB-003`); append-only triggers on `entries`, `audit_events`, `audit_subjects`, `audit_heads`, `posting_credit_checks`, `transaction_status_events`, `dispute_events`, `consistency_runs`, `network_policies`; `±2^62` balance bound triggers (`0015`); `CheckLedger` verification + per-network write freeze (`423 network-frozen`). |
| **TB4 — Off-Host Custody, Backups & External Witness** | `cmd/circula/snapshot.go`, `backupcrypt.go`, `auditanchor.go`, `auditmirror.go`, Team A `circula-audit` & `circula-checkpoint` | Live DB snapshots, backup media (potentially tampered by storage custodian), external checkpoint files, operator secrets | `0600` private files & leased private staging dirs (`AUD4-D02`); `CIRCBK1` chunked AES-256-GCM encryption + verify-by-decrypt before atomic rename; SEC-028 plaintext refusal except explicit `"synthetic-dev-test"` opt-in; Manifest HMAC-v2 (`circula-backup-v2\n`); off-host `audit-anchor` v2 (HMAC-SHA256) & metadata-only `auditMirror`; proposed `circula.checkpoint.v1` Ed25519 witness separation; secrets loaded solely from env or `*-file` paths (`DEC-057`, verified by `secret_canary_test.go`). |

---

## 2. Explicit Trust Assumptions

Carried verbatim in spirit from `09-security-privacy.md` (`TA-1..TA-7`) and extended for cryptographic boundaries (`TA-8..TA-11`):

- **TA-1 (Tenant Distrust):** Networks are mutually distrusting tenants; zero information may cross network boundaries.
- **TA-2 (Untrusted Clients):** Browsers, mobile apps, and API clients are untrusted; every authorization and invariant check executes server-side.
- **TA-3 (Host Compromise Limit):** The live application does not guarantee confidentiality or write prevention against an adversary with root/filesystem write access to the live host while running. Detectability against post-hoc DB tampering depends on off-host separation at **TB4**.
- **TA-4 (Transport Security):** TLS is terminated by Circula or an operator-configured trusted reverse proxy; Circula refuses plain HTTP on non-loopback addresses unless explicitly overridden (`SEC-022`).
- **TA-5 (Hosted Operator Visibility):** In hosted deployments, a platform operator with host access can technically inspect stored data; access is constrained by break-glass policy, read/stabilise-only code guards (`A3-F02`), audit logging, and administrator notifications (`SEC-013`, `DEC-014`), NOT client-side end-to-end encryption.
- **TA-6 & TA-7 (Real-World Claims & Collusion):** Software cannot verify off-ledger delivery of goods or eliminate all wash-trading collusion; disputes (`DOM-017..021`), abuse reports (`SEC-025`), and opt-in activity signals (`SEC-026`) provide governance visibility without compromising ledger conservation.
- **TA-8 (CSPRNG Integrity):** Host OS cryptographic entropy (`crypto/rand` in Go; `getrandom` / OS CSPRNG in Rust) is assumed uncompromised; entropy failures MUST fail closed (never fall back to deterministic or time-seeded PRNGs).
- **TA-9 (Key Separation at TB4):** Off-host verification guarantees hold ONLY when `backup-key`, `backup-encryption-key`, `audit-anchor-key`, and future `circula.checkpoint.v1` signing keys are stored separately from the database host and backup storage media.
- **TA-10 (Symmetric vs. Asymmetric Witness Trust):** `audit-anchor` v2 and Manifest HMAC-v2 use symmetric HMAC-SHA256; anyone holding the verification key can also forge anchors/manifests. Publicly verifiable non-repudiation requires asymmetric signing (`circula.checkpoint.v1` Ed25519, Section 6 of `CPS-013`).
- **TA-11 (SQLite Durability Mode):** Default `PRAGMA synchronous=NORMAL` prevents DB corruption on crash but can lose the most recent un-fsynced transactions (including their audit events) on sudden power loss; `synchronous=FULL` (`DEC-075`) is required for power-loss durability of every committed ACK.

---

## 3. Defensive Threat Analysis by Security Objective

### 3.1 Replay Protection (`T-05`, `T-06`, `T-07`)

| Attack Vector | Threat | Active Defensive Controls | Residual Risk |
|---|---|---|---|
| Duplicate financial HTTP command (network retry or attacker replay) | Double debit/credit posting (`T-06`) | Dual-layer idempotency (`CPS-002` §7): 24h in-memory API cache (fingerprint over `METHOD\|\0\|PATH\|\0\|netID\|\0\|compactJSON`) + 7-day durable SQLite `idempotency_keys` written in the exact same atomic unit as `postTx` (`LED-4`). Key reuse with altered payload rejected (`422 idempotency-key-reused`). In-flight duplicate returns `409 idempotency-request-in-progress`. | After 7-day TTL expiry, re-submitting `tx.accept` still fails via state machine (`completed` -> `409 invalid-transaction-state`), whereas `tx.propose` after 7 days creates a new proposal (normal business semantics). |
| Concurrent acceptance race on one account | Bypass `LED-5` credit limit (`T-05`) | Serialized single-writer lockfile (`DEC-030`) + in-process channel write gate + SQLite `BEGIN IMMEDIATE` + fresh account read and `checkCapacity` inside `postTx`. | Low in single-node SQLite; multi-node/PostgreSQL future adapter MUST provide equivalent per-account serializable locking. |
| Cross-site request replay from browser | Unauthorized trade or admin action (`T-07`) | Double-submit HMAC-SHA256 CSRF token (`circula-csrf-v2\x00` bound to session token), `__Host-` `SameSite=Lax` `HttpOnly` `Secure` cookies, Origin/Sec-Fetch-Site verification in web adapter, POST-only logout, strict read-only `GET` route inventory (`SEC-004`). | Low. |
| TOTP code, recovery code, or invitation replay | Account takeover or duplicate membership (`T-01`, `T-02`) | TOTP `AdvanceMFAStep` monotonically records `LastStep` so any step `<= LastStep` is permanently rejected (`totp.go`); recovery codes and invitations are single-use consumed atomically in a write unit; MFA challenges are deleted on password change/recovery (`SA2-13`). | Low. |
| Stale update race (policy, listing, credit limit, member status) | Lost update / TOCTOU overwrite | Strong quoted `ETag` + mandatory `If-Match` (`428` / `412`), re-verified inside the write transaction (`API-026`, `API-027`). | Low. |
| Economic controller window replay *(pure/unwired)* | Non-deterministic weight drift | Length-prefixed canonical `InputHash` (`econ.input.v2`, `CPS-006`). | Production scheduler (if ever adopted) must also enforce strict window progression. |

### 3.2 Rollback and Truncation Detection (`T-04`, `T-17`, `SA-09`)

| Attack Vector | Active Defensive Controls | Known Limitation & Planned Mitigation |
|---|---|---|
| SQL tail deletion of newest `audit_events` | `audit_heads` table updated in same write unit as `InsertAudit`; triggers `audit_heads_no_delete`, `audit_heads_only_advance`, `audit_no_delete` + `PRAGMA recursive_triggers(1)`; `CheckAudit` verifies exact head match. | Bypassable if attacker has direct SQLite file write access and disables/drops triggers offline. |
| Full database rollback to an older valid backup or offline full-chain rewrite | Off-host `circula audit-anchor verify` compares live `db_id` and `(seq, hash)` for every network and platform scope against an HMAC-authenticated off-host anchor (`auditanchor.go`); restore verifies backup manifest HMAC-v2 (`circula-backup-v2\n`) and embedded `CheckLedger`. | Symmetric HMAC keys (`audit-anchor-key`, `backup-key`) cannot distinguish verifier from signer. **Mitigation:** `circula.checkpoint.v1` Ed25519 external witness checkpoints (`CPS-013` §6) + 2026-12-16 owner direction for signed rollback detection & 2-of-3 recovery authorization. |
| Backup downgrade or header/chunk tampering | Manifest HMAC-v2 covers `hmac_version`, `encrypted`, `cipher`, `plaintext`, `purpose`, `schema_version`, `ledger_verification`, `bytes`, `sha256`; domain prefix `circula-backup-v2\n` blocks downgrade to v1; `CIRCBK1` binds 36-byte header, `u64(idx)`, and `final` byte into every AES-256-GCM chunk AAD. | Requires operator to configure `backup-key` and keep keys off the backup storage medium. |

### 3.3 Unauthorized Database Modification Detection (`T-04`)

- **Six-Point Read-Only Integrity Check (`integrity.CheckLedger`):** Detects cached balance drift (`LED-3`), unbalanced or orphaned entries (`LED-1`), non-zero network totals (`LED-1` with arbitrary-precision `sumSaturating`), inconsistent `reversed_total` (`DOM-020`), violated historical credit limits against immutable `posting_credit_checks` witnesses (`LED-5`, `0024`), and broken/gapped/truncated audit chains (`LED-6`).
- **SQLite Untrusted Schema Protection:** `PRAGMA trusted_schema(0)` prevents malicious triggers/views injected into a tampered `.db` file from executing unsafe SQL functions during verification or restore (`E-02`).
- **Audit Framing Hardening Observation (`CPS-013` §2.2):** Current v1 `AuditHash` uses unescaped `0x1F` delimiters. While application validation blocks control characters in structured inputs, any future v2 audit hash format SHOULD migrate to explicit length-prefixed framing (matching `econ.input.v2` and `circula.checkpoint.v1`) to eliminate framing ambiguity by construction.
- **Containment on Failure:** Runtime verification failure freezes writes for the affected network (`423 network-frozen`, `OPS-033`); startup failure refuses to serve the instance (`DEC-076` open).

### 3.4 Authorization Boundaries (`T-08`, `T-10`, `T-15`, `T-16`, `T-17`)

- **Default Deny & Tenant Isolation (`SEC-009`, `SEC-015`, `API-017`):** Every service command resolves live membership, status, and roles inside the DB transaction. Foreign-network objects, hidden objects, and malformed UUIDs return indistinguishable `404 not-found`.
- **Privilege Separation & Anti-Self-Dealing (`SEC-010`, `SEC-011`):** Admins cannot adjust or reverse their own transactions; dispute deciders cannot decide disputes they opened or were party to; last active admin cannot be removed/departed; dual control (`SEC-011`, `DEC-013`) requires a second distinct admin (holding admin role >= `24h`, `A3-01`) for adjustments above threshold or 24h rolling cap; large limit/grant raises require break-glass operator command (`B.1`).
- **Break-Glass Containment (`SEC-013`, `DEC-014`, `A3-F02`):** Break-glass sessions are hard-capped at `4 hours`, require a named second operator, notify all network administrators on open/close, and are **hard-refused on every value-moving and credential path** (read & stabilise only).
- **Reviewer Independence (`AUD4-F02`, 2026-12-16):** 72-hour mandatory `CredentialRecoveryCooldown` blocks a person from deciding disputes/challenges/re-reviews/signals after ANY password recovery or reset (keyed on `person_id` so revoke+regrant cannot bypass it); admins cannot reset an admin or reviewer password; a reviewer whose password was reset by a dispute party is blocked (`requireNoResetByParty`).
- **Community Admin Recovery (`GOV-021`, 2026-12-16):** Requires member initiation on an admin-less network (`AdminRequired`), dual distinct operator approval, `48-hour` member objection window, and `14-day` temporary term during which the appointee cannot grant/revoke admin roles.
- **Credential Hygiene Boundaries:** `cookieOnly` routes (`/tokens` create, `/me/password`, `/me/sessions*`, `/admin-recovery/requests`) refuse Bearer API tokens (`API-011`). Forced password change (`MustChangePassword`) blocks all `ScopeWrite` operations until `ChangePassword` succeeds (`403 password-change-required`).

### 3.5 Privacy Minimization and Erasure Integrity (`T-11`, `T-12`, `SEC-014` .. `SEC-020`)

- **Schema PII Inventory Guard:** `TestPersonalDataInventoryCoversSchema` and `TestSchemaHasNoForbiddenPersonalData` (`internal/store/pii_inventory_test.go`) verify that every schema column is inventoried and no forbidden PII columns are silently added.
- **No Secrets in Logs, Metrics, Audit, or DB (`SEC-020`, `SEC-027`):** `internal/logx` redacts credentials and escapes control characters; Prometheus metrics use route templates only (`DEC-068`); `secret_canary_test.go` proves none of the six service secrets appear in the DB, backups, or anchors.
- **Ledger-Preserving Irreversible Erasure (`SEC-018`, `internal/service/erasure.go`):** Anonymises departed member's display name (`"Former member <last8>"`), listings, transaction notes, dispute statements, and SEC-026 activity signals, and anonymises `persons` (`"erased-<id>"`, `"!erased"` hash) when no non-departed memberships remain — while leaving `accounts`, `entries`, `transactions` amounts/statuses, and `audit_events` hashes intact so `VerifyLedger` continues passing. Live disputes defer erasure (`0032_erasure_deferrals.sql`, `0034_erasure_deferral_supersede.sql`).
- **Known Privacy Residual Risks:** Live SQLite `-wal` frames can retain pre-erasure text until WAL checkpoint/overwrite (main DB is zeroed by `PRAGMA secure_delete(1)`), and pre-erasure encrypted backups retain historical data until backup retention expires (`DEC-020` open).

---

## 4. Approved Audited Cryptographic Primitives

Hand-rolled cryptography, unauthenticated encryption modes (CBC/CTR/ECB without AEAD), MD5, and SHA-1 (outside the single RFC 6238 TOTP interoperability exception below) are **STRICTLY FORBIDDEN** across both Go and Rust codebases.

| Purpose | Approved Algorithm & Parameters | Go Implementation (`41bee41`) | Approved Rust SDK Crate (`sdk/rust/`) |
|---|---|---|---|
| Cryptographic hashing (audit chain, token hashes, idempotency fingerprints, DB ID, checksums) | **SHA-256** (FIPS 180-4) | `crypto/sha256` (Go stdlib) | `sha2` (RustCrypto) |
| Message authentication (backup manifest HMAC-v2, audit anchor, CSRF, pagination cursors) | **HMAC-SHA256** (RFC 2104) | `crypto/hmac` + `crypto/sha256` | `hmac` + `sha2` (RustCrypto) |
| Key derivation from high-entropy secrets (backup 32B key, future subkeys) | **HKDF-SHA256** (RFC 5869) | `crypto/hkdf` (Go stdlib) | `hkdf` + `sha2` (RustCrypto) |
| Password hashing & passphrase KDF | **Argon2id** (RFC 9106): Login `64 MiB, t=6, p=2, 16B salt, 32B tag` (DEC-006/065, PHC format); Backup passphrase `64 MiB, t=3, p=4, 16B salt, 32B key` (`backupcrypt.go`) | `golang.org/x/crypto/argon2` | `argon2` (RustCrypto) |
| Authenticated encryption at rest (backups `CIRCBK1`, sealed MFA seeds) | **AES-256-GCM** (NIST SP 800-38D), 96-bit unique nonce, 128-bit tag, explicit AAD binding | `crypto/aes` + `crypto/cipher` | `aes-gcm` (RustCrypto) |
| Asymmetric checkpoint signing *(proposed `circula.checkpoint.v1`)* | **Ed25519** (RFC 8032, strict canonical verification rejecting small-order/malleable signatures) | *(Not yet in Go; stdlib `crypto/ed25519` when adopted)* | `ed25519-dalek` (`verify_strict`) |
| Authenticator-app TOTP *(strictly scoped)* | **RFC 6238 / RFC 4226 HOTP-SHA1** (6 digits, 30s period, ±1 skew, 160-bit seed) — allowed ONLY for authenticator-app interoperability; HMAC-SHA1 is not collision-sensitive | `internal/service/totp.go` (`crypto/hmac` + `crypto/sha1`) | *(Not required in core SDK; if added, restrict solely to RFC 6238)* |
| Randomness / Token & Nonce generation | OS **CSPRNG** (`>= 128` bits sessions, `256` bits API tokens & encryption keys, `128` bits salts, `96` bits GCM nonces / `64` bits prefix + `32` bits monotonic counter) | `crypto/rand` | `getrandom` / `rand_core::OsRng` |
| Time-ordered entity identifiers | **UUIDv7** (RFC 9562) | `github.com/google/uuid` | `uuid` (`v7` feature) |
| Constant-time equality & memory scrubbing | Constant-time byte comparison + explicit zeroization on drop | `crypto/subtle`, `hmac.Equal` | `subtle`, `zeroize` (`Zeroizing<T>`) |

---

## 5. Constant-Time Execution and Memory Zeroization Requirements

### 5.1 Constant-Time Verification Rules

Implementations in **both Go and Rust** MUST enforce constant-time comparison (`crypto/subtle.ConstantTimeCompare` / `hmac.Equal` in Go; `subtle::ConstantTimeEq` / `hmac::Mac::verify_slice` in Rust) on EVERY secret-dependent comparison:
1. Password hash verification (`verifyPassword`, `verifyLoginPassword`).
2. Setup secret comparison (`secretEqual` in `internal/web/h_auth.go`).
3. CSRF token comparison (`CSRF.Valid` in `internal/httpx/httpx.go`).
4. Pagination cursor MAC comparison (`openCursor` in `internal/api/cursor.go`).
5. Backup manifest HMAC-v2 & v1 comparison (`checkManifestAuth` in `cmd/circula/snapshot.go`).
6. Off-host audit anchor MAC comparison (`verifyAnchor` in `cmd/circula/auditanchor.go`).
7. TOTP candidate step verification (`matchTOTP` evaluates all three steps `now-1..now+1` without early exit).

**Anti-Enumeration Timing Equalization (`SEC-005`):**
- Unknown logins, erased logins (`"!erased"`), and malformed logins MUST execute a full Argon2id evaluation against `dummyHash` (`DefaultArgon2Params`).
- Wrong passwords against lower-cost legacy Argon2id hashes MUST execute bounded padding work (`equalizeArgonParams`) inside the same `passwordwork` admission ticket so legacy accounts do not answer measurably faster than non-existent accounts.
- Token lookups (`sessions`, `api_tokens`, `invitations`, `recovery_codes`) hash the high-entropy bearer secret with SHA-256 before database index lookup, avoiding timing leakage over plaintext tokens.

### 5.2 Memory Zeroization and Disk Scrubbing Rules

- **Rust SDK (`sdk/rust/`) — Mandatory Requirements:**
  - Every struct or buffer holding secret keys (`BackupEncryptionKey`, `BackupSigningKey`, `AnchorKey`, Ed25519 `SigningKey`, derived AES-256 keys, raw passphrases, decrypted plaintext backup chunks during verification) MUST wrap key material in `zeroize::Zeroizing<T>` or derive `Zeroize` + `ZeroizeOnDrop`.
  - Secret types MUST implement a redacted `Debug` impl (never printing key bytes) and MUST NOT implement `Serialize` / `Display` for raw private key bytes.
  - Compile-time lints (`#![forbid(unsafe_code)]` in protocol/verification crates) MUST be enforced; rely strictly on audited crate zeroization barriers (`zeroize`) so compiler dead-store elimination cannot strip scrubbing.
  - **Upstream `hmac 0.12` / `sha2 0.10` Stack-State Caveat:** While all Circula secret wrappers (`SecretBytes`, `SecretKey32`, `RedactedSecretString`, `Ed25519CheckpointSigner`) and finalized MAC/digest outputs scrub key material via `zeroize::ZeroizeOnDrop` / `Zeroizing<T>`, the current upstream `hmac 0.12` and `sha2 0.10` crates do not guarantee zeroization of internal HMAC pad state (`ipad`/`opad`) or SHA-256 compression-function stack words after `Hmac<Sha256>::finalize()`. This residual transient stack-state exposure is tracked under `TA-3` (live host memory access) and will be eliminated when migrating to the RustCrypto `digest 0.11` / `hmac 0.13` / `sha2 0.11` release line with crate-level `zeroize` enabled.
- **Go Runtime (`cmd/circula`, `internal/*`) — Current Controls & Residual Caveat:**
  - Go's garbage collector and immutable `string` semantics prevent strict guaranteed RAM zeroization of all transient copies; this is a documented residual risk under `TA-3` (host memory access).
  - Mitigations enforced in Go: secrets are read from `0600` files or env vars only (`DEC-057`), redacted in effective config and logs (`logx`, `secret_canary_test.go`), temporary plaintext backup files live in owner-only `0700` leased staging dirs and are overwritten before unlink (`secureRemoveDB`), and SQLite runs with `PRAGMA secure_delete(1)` (`RB-003`).

---

## 6. Residual Risks and Open Security Owner Decisions

The following risks remain explicitly open and tracked in [`docs/DECISIONS.md`](../DECISIONS.md):

1. **Hosted Operator Access & Key Custody (`TA-3`, `TA-5`, `DEC-014`):** Moving from symmetric `audit-anchor` v2 to externally hosted asymmetric `circula.checkpoint.v1` witnesses is required before claiming tamper-evident rollback detection against a compromised database host.
2. **Independent Security Audit (`SEC-033`):** `SECURITY-AUDIT-3` was AI-assisted; an independent professional cryptographic and penetration review is required prior to hosted launch.
3. **Open Policy Decisions:** Role-specific session timeouts (`DEC-005`), mandatory MFA for privileged roles (`DEC-007`), per-network DB isolation in hosted mode (`DEC-008`), verified recovery channel (`DEC-009`), keyed vs external audit anchoring (`DEC-015`), hosted RPO/RTO (`DEC-016`), personal-data & backup retention periods (`DEC-020`), `synchronous=FULL` durability setting (`DEC-075`), startup verification freeze scope (`DEC-076`), and 2026-12-16 open semantics #1–#5.
