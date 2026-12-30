# Circula Privacy-Preserving Trust Architecture, Selective Disclosure, and Blinded Witness Specification

- **Status:** Normative specification for the portable stdlib-only Go library [`internal/disclosure/`](../../internal/disclosure/), Draft 2020-12 schema [`disclosure-bundle.schema.json`](disclosure-bundle.schema.json), and cross-language conformance vectors [`disclosure-vectors.json`](disclosure-vectors.json).
- **Protocol Versions:** `circula.disclosure.v1` (Selective Disclosure Bundles), `circula.witness.anchor.v1` (Blinded External Witness Checkpoints)
- **Baseline:** Pinned against `main` (`DEC-001` single-writer embedded SQLite ledger, `CPS-013`, `CPS-014`, `CPS-015`, `THREAT-MODEL-CRYPTO.md`, `LEDGER-RESEARCH.md`).
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md)).

> [!IMPORTANT]
> **Authority Boundary and Non-Claims**
> 1. **Preserves `DEC-001` and Runtime Stability:** This specification and `internal/disclosure/` do **not** alter Circula's embedded single-writer SQLite architecture, do **not** add any third-party Go module or blockchain dependency, and do **not** wire runtime HTTP or API routes. Optional member trade receipts/certificates (`FNET-203`) remain **future / unwired** pending explicit owner authorization.
> 2. **No Unconditional Anonymity Claim:** Selective disclosure, pairwise pseudonyms, and blinded witness IDs reduce correlation and data exposure across trust boundaries; they do **not** provide unconditional anonymity, client-side end-to-end encryption against a live host operator (`TA-5`), or traffic-analysis immunity.
> 3. **No Formal Audit Attestation:** Nothing in this document claims completion of the independent external security review required before hosted launch (`SEC-033`).

---

## 1. Separation of Public Verification Evidence from Private Transaction Data

Circula's privacy architecture partitions verifiable integrity state from sensitive community and member data across two explicit domains:

| Plane | Wire Format / Types | Permitted Data | Strictly Excluded Data |
|---|---|---|---|
| **Public Verification Evidence** | `PublicVerificationContext` (`circula.disclosure.v1`), `WitnessCheckpointSummary` (`circula.witness.anchor.v1`) | `protocol_version` / `schema_version`, 64-hex `network_commitment_id` / `blinded_scope_id`, monotonic `ledger_seq`, `audit_seq`, `backup_seq`, 64-hex `audit_hash`, 64-hex `state_root`, aggregate `conservation_verified` boolean, informational `created_at_ms` | Member names, raw UUIDv7 member/person/account IDs, raw network UUIDv7s or slugs, counterparty IDs, transaction notes, individual balances, dispute text, contact details, credentials, `request_id`, `idem_ref`, `activity_signals` |
| **Private Transaction & Member Data** | SQLite ledger (`entries`, `transactions`, `accounts`, `members`, `persons`, `disputes`) + holder-held field salts | Plaintext balances, amounts, counterparty references, free-text notes, membership attributes | Never sent to external witnesses (`TB7`) and never placed in `PublicVerificationContext`; selectively disclosed ONLY via salted commitments + RFC 6962 inclusion proofs under explicit authorization (`AuthorizeDisclosure`) |

```mermaid
flowchart LR
  subgraph Private["Private Host Domain (TB2 + TB3: Embedded SQLite)"]
    LEDGER["Authoritative SQLite Ledger (DEC-001)"]
    AUTHZ["AuthorizeDisclosure (Fail-Closed Policy)"]
    COMMIT["Salted Field Commitments + RFC 6962 FieldTree"]
    BLIND["BlindedScopeID (SHA-256 + 32B Salt)"]
  end

  subgraph Verifier["External Verifier Plane (TB7a)"]
    BUNDLE["DisclosureBundle (circula.disclosure.v1)"]
    VERIFY["VerifyBundle (Strict Ed25519 + Merkle Proof + Allowlist)"]
  end

  subgraph Witness["External Blinded Witness Plane (TB7b)"]
    SUMMARY["WitnessCheckpointSummary (circula.witness.anchor.v1)"]
    QUORUM["M-of-N WitnessCosigner Quorum"]
    ANCHOR["CheckpointAnchorStore (Append-Only, Non-Equivocating)"]
  end

  LEDGER --> AUTHZ
  AUTHZ -->|"Authorized minimal fields only"| COMMIT
  COMMIT -->|"Only disclosed subset + proofs"| BUNDLE
  BUNDLE --> VERIFY

  LEDGER -->|"Zero PII: seq + hashes + state_root only"| BLIND
  BLIND --> SUMMARY
  SUMMARY --> QUORUM
  QUORUM --> ANCHOR
  ANCHOR -.->|"Public rollback / equivocation check"| VERIFY
```

---

## 2. Compartmentalized Trust Boundaries (`TB1`–`TB7`) and Threat Assumptions (`TA-1`–`TA-11`)

Circula's runtime security model defines six trust boundaries in [`docs/security/trust-boundaries.md`](../security/trust-boundaries.md) and [`THREAT-MODEL-CRYPTO.md`](THREAT-MODEL-CRYPTO.md). This specification preserves `TB1`–`TB6` unchanged and introduces **`TB7`** for external blinded witnesses and third-party verifiers:

| Boundary | Controlled Surface | Untrusted / External Party | Mandatory Privacy & Integrity Controls |
|---|---|---|---|
| **TB1 — HTTP Edge** | `internal/httpx`, `internal/api`, `internal/web` | Browsers, API clients, bots | TLS + HSTS (`SEC-022`), `__Host-` cookies, CSRF HMAC-v2, strict JSON decoding, rate limits, `credentials-in-query` block (`API-012`). |
| **TB2 — Service Authorization & Domain Core** | `internal/service`, `internal/domain`, `internal/disclosure` (library) | Normalized actor inputs, disclosure requests | Default-deny server-side authorization (`SEC-009`), live role/status/tenant resolution (`CPS-014`/`CPS-015`), `AuthorizeDisclosure` fail-closed policy, `LED-1..7` invariants. |
| **TB3 — Persistence & Local Integrity** | `internal/repository`, `internal/store`, SQLite WAL | Serialized write units & read views | Single-writer lockfile (`DEC-030`), `BEGIN IMMEDIATE`, `query_only=ON`, `trusted_schema(0)`, `secure_delete(1)`, append-only triggers, `CheckLedger`. |
| **TB4 — Host Filesystem, Backups & Secrets** | `cmd/circula` backups/anchors, `FileAnchorStore` | Storage custodians, untrusted file paths | `0600` permissions, `CIRCBK1` AES-256-GCM encrypted backups (`SEC-028`), Manifest HMAC-v2, `os.Lstat` + `O_NOFOLLOW` + `os.SameFile` symlink/FIFO rejection, bounded file reads. |
| **TB5 — Platform Operator (Hosted)** | `internal/service/breakglass.go`, `ops_read.go` | Hosted platform staff | No routine data routes (`SEC-013`), break-glass hard-capped at 4h, read/stabilise-only (`A3-F02`), **unconditionally refused** from issuing cryptographic disclosures (`denied_break_glass`). |
| **TB6 — Cross-Network Isolation** | Tenant-scoped queries, `ActorNetworkID == NetworkID` | Members/admins of foreign networks | Cross-tenant `404` indistinguishability (`SEC-015`, `API-017`), constant-time network ID matching, per-network blinded commitments (`BlindedScopeID`). |
| **TB7 — External Blinded Witnesses & Verifiers** | `DisclosureBundle`, `WitnessRecord`, `WitnessCosigner`, `CheckpointAnchorStore` | External verifiers, witness operators, public anchor stores | Zero PII/amounts/UUIDv7s in witness payloads; audience-scoped pairwise pseudonyms; salted field commitments + selective Merkle proofs; strict RFC 8032 Ed25519 verification; M-of-N witness quorum rejecting rollback and split-view equivocation. |

### 2.1 Explicit Threat Assumptions (`TA-1` .. `TA-11`)

Carried verbatim in scope from [`THREAT-MODEL-CRYPTO.md`](THREAT-MODEL-CRYPTO.md) §2:

- **`TA-1` (Tenant Distrust):** Networks are mutually distrusting tenants; disclosure proofs and witness checkpoints MUST NOT leak cross-network metadata.
- **`TA-2` (Untrusted Clients):** Clients and external verifiers are untrusted; every authorization decision (`AuthorizeDisclosure`) executes over server-resolved live facts, never requester-asserted claims.
- **`TA-3` (Host Compromise Limit):** Live runtime host/root compromise breaks confidentiality of active data; post-hoc tampering/rollback detection relies on key separation at `TB4` and `TB7`.
- **`TA-4` (Transport Security):** TLS protects confidentiality and integrity in transit (`SEC-022`).
- **`TA-5` (Hosted Operator Visibility):** A hosted operator with live host access can technically inspect database contents; Circula relies on access policy, break-glass confinement (`A3-F02`), audit logging, and notification (`SEC-013`, `DEC-014`), **not** client-side E2EE.
- **`TA-6` & `TA-7` (Real-World Claims & Collusion):** Cryptographic bundles prove ledger state and commitment inclusion; software cannot verify physical delivery of goods or prevent all collusive wash trading.
- **`TA-8` (CSPRNG Integrity):** Host OS entropy (`crypto/rand`) is assumed sound; entropy failures MUST fail closed.
- **`TA-9` (Key Separation):** External witness non-equivocation and rollback detection hold ONLY when witness signing keys and `CheckpointAnchorStore` copies are separated from the database host.
- **`TA-10` (Asymmetric Witness Trust):** Ed25519 signing separates witness signing authority from public verification, eliminating the symmetric-key forgery limit of `audit-anchor` v2.
- **`TA-11` (SQLite Durability):** External anchoring complements—and does not replace—host durability (`PRAGMA synchronous=FULL`, `DEC-075`).

---

## 3. Correlation & Metadata Resistance Mechanisms

### 3.1 Domain-Separated Salted Field Commitments (`CommitField`)

Ledger fields such as small trade amounts (`"100"`, `"2500"`), booleans (`"true"`), and statuses (`"completed"`) have very low entropy. Hashing raw field values would allow any verifier holding a Merkle tree root or sibling hash to brute-force omitted fields offline.

Every committed field MUST bind a mandatory **32-byte (256-bit) non-zero high-entropy salt** (`crypto/rand`) via length-prefixed SHA-256:

```text
CommitField(fieldName, value, salt) = hex(SHA-256(
    "circula.field.commit.v1\n"
 || U64_BE(len(fieldName)) || UTF8(fieldName)
 || U64_BE(len(value))     || UTF8(value)
 || U64_BE(len(salt))      || salt
))
```

- Salts shorter than 32 bytes, longer than 32 bytes, or all-zero (`0x00 * 32`) MUST be rejected fail-closed (`ErrInvalidSaltLength` / `ErrWeakSalt`).
- Distinct fields MUST use independent freshly generated 32-byte salts so revealing one field's salt never weakens any omitted field.
- Length prefixing (`U64_BE`) eliminates concatenation/boundary collision ambiguity without delimiter escaping.

### 3.2 RFC 6962-Style SHA-256 Merkle Selective Disclosure (`FieldTree`)

All committed fields of a record are sorted strictly ascending by UTF-8 field `name` (rejecting duplicates) and hashed into an RFC 6962 §2.1 binary Merkle tree:

- **Leaf hash:** `leafHash(commitBytes32) = SHA-256(0x00 || "circula.disclosure.leaf.v1\n" || commitBytes32)`
- **Internal node hash:** `nodeHash(left32, right32) = SHA-256(0x01 || left32 || right32)`
- **Tree split (`n > 1`):** `k = largest power of 2 strictly less than n`; `MTH(D[0:n]) = nodeHash(MTH(D[0:k]), MTH(D[k:n]))`.

Properties:
1. **Second-preimage and odd-leaf safety:** Separate `0x00`/`0x01` domain tags prevent leaf/internal node confusion, and RFC 6962 power-of-two splitting avoids odd-leaf duplication malleability.
2. **Selective disclosure:** A holder commits an entire trade record (e.g., `amount`, `status`, `counterparty_id`, `note`, `trade_ref`, `ledger_seq`) into `FieldsRoot`, then selectively discloses ONLY `amount` and `status` with their `FieldInclusionProof`s (`leaf_index`, `total_leaves`, `audit_path`). Omitted fields (`counterparty_id`, `note`) remain computationally hidden behind their 256-bit salted commitments.
3. **Canonical index verification:** `VerifyBundle` enforces strictly sorted unique field names, identical `total_leaves` across disclosed fields, strictly increasing `leaf_index` matching sorted name order, and exact `audit_path` length consumption.

### 3.3 Pairwise Audience-Scoped Pseudonyms (`DeriveScopedPseudonym`)

Exposing raw UUIDv7 member or account IDs across verifiers enables trivial cross-context tracking and leaks creation timestamps embedded in UUIDv7's 48-bit millisecond prefix.

Circula derives **audience-scoped pairwise pseudonyms** using `HMAC-SHA256` with a network-held secret `scopeKey` (`len >= 32`, non-zero):

```text
DeriveScopedPseudonym(scopeKey, networkID, audience, subjectID) = hex(HMAC-SHA256(
    scopeKey,
    "circula.pseudonym.v1\n"
 || U64_BE(len(networkID)) || UTF8(networkID)
 || U64_BE(len(audience))  || UTF8(audience)
 || U64_BE(len(subjectID)) || UTF8(subjectID)
))
```

- Presenting a `balance_attestation` to `auditor-alpha.example.test` and a `single_trade_proof` to `cooperative-beta.example.test` yields two cryptographically unlinkable 64-hex identifiers for the same member.
- `scopeKey` MUST NEVER be stored in SQLite tables, audit events, backups manifests, logs, or disclosure bundles (`SEC-027`, `DEC-057`).

### 3.4 Blinded Witness Scope Identifiers (`BlindedScopeID`)

External witnesses (`TB7b`) do not need to know a community's internal `network_id` (UUIDv7), slug, name, or member count to monitor monotonic audit/ledger progression:

```text
BlindedScopeID(networkID, scopeSalt) = hex(SHA-256(
    "circula.witness.scope.v1\n"
 || U64_BE(len(scopeSalt)) || scopeSalt
 || U64_BE(len(networkID)) || UTF8(networkID)
))
```

Where `len(scopeSalt) == 32` (non-zero). Communities may also use distinct `scopeSalt` values for independent witness rosters to prevent cross-witness correlation.

### 3.5 Strict Data Minimization: Global Denylist, Purpose Allowlists, and Audit-Mirror Alignment

Consistent with Circula's metadata-only `auditMirror` exclusion (`CPS-013` §4.2, excluding `summary_before`, `summary_after`, `reason`, and `subject_ids` so `SEC-018` erasure is not defeated by append-only mirrors), `circula.disclosure.v1` enforces **two nested fail-closed layers** in BOTH Go (`internal/disclosure/`) and Draft 2020-12 JSON Schema (`disclosure-bundle.schema.json`):

1. **Unconditional Global Forbidden-Field Denylist (12 fields — always rejected, case-insensitive):**
   `password_hash`, `mfa_secret`, `recovery_code`, `session_token`, `api_token`, `email`, `phone`, `ip_address`, `request_id`, `idem_ref`, `activity_signals`, `raw_person_id`.
2. **Purpose-Specific Minimal Allowlists:**

| `DisclosurePurpose` | Permitted Field Names (Strict Allowlist) | Privacy Boundary |
|---|---|---|
| `balance_attestation` | `pseudonym`, `balance`, `effective_limit`, `ledger_seq`, `as_of_ms` | Pairwise pseudonym only; zero counterparty or transaction details. |
| `single_trade_proof` | `trade_ref`, `pseudonym`, `counterparty_pseudonym`, `amount`, `unit_code`, `status`, `ledger_seq`, `completed_at_ms` | Holder may omit any subset (e.g., reveal only `amount` and `status`); raw `counterparty_id` and `note` are NOT allowlisted and stay hidden behind `FieldsRoot`. |
| `audit_inclusion_proof` | `audit_seq`, `audit_hash`, `prev_hash`, `action`, `target_type`, `occurred_at_ms`, `subject_pseudonym` | Mirrors `auditMirror` PII exclusion: no `reason`, no free-text summaries, no `request_id` or `idem_ref`. |
| `conservation_proof` | `network_commitment_id`, `ledger_seq`, `account_count`, `entry_count`, `net_sum_zero`, `limits_verified`, `audit_chain_verified`, `as_of_ms` | Strictly aggregate flags and counts; **zero** member IDs, pseudonyms, or individual balances. |
| `authorized_compliance_minimal` | `pseudonym`, `trade_ref`, `amount`, `unit_code`, `status`, `ledger_seq`, `completed_at_ms`, `audit_seq`, `audit_hash`, `action`, `occurred_at_ms`, `balance`, `effective_limit` | Minimal structured audit/ledger fields under admin MFA + conflict + dual-control governance; still excludes all PII, notes, IPs, credentials, and `activity_signals`. |

### 3.6 Cryptographic Authentication & Strict Ed25519 Hardening

Both `DisclosureBundle` (`"circula.disclosure.v1\n"`) and `WitnessCheckpointSummary` (`"circula.witness.anchor.v1\n"`) use **domain-separated, length-prefixed canonical binary preimages** (zero JSON serializer drift across languages) signed with RFC 8032 **Ed25519** (`crypto/ed25519` stdlib only).

Because Go's `edwards25519.Point.SetBytes` accepts non-canonical `y >= 2^255 - 19`, `x = 0` with sign bit set, and small-order torsion points, `internal/disclosure` enforces strict pre-verification hardening on **both** public keys `A` and signature `R` components:
1. Reject non-canonical field coordinates `y >= 2^255 - 19` (preventing `y + p` key/quorum aliasing).
2. Reject all eight Curve25519 small-order torsion points (orders 1, 2, 4, 8) and both non-canonical `x = 0, sign = 1` encodings.
3. Verify Edwards25519 curve membership at key registration time (`ValidateEd25519PublicKey`).
4. Reject malleable signature scalars `S >= L` (explicit check alongside stdlib `SetCanonicalBytes`).
5. Require strict lowercase hex encoding (`64` hex for digests/salts/keys, `128` hex for signatures) and constant-time equality (`crypto/subtle.ConstantTimeCompare`) on every digest, scope, audience, issuer, and commitment comparison.
6. Support `Close()` key scrubbing via Go's built-in `clear()` and redacted `String()` methods (`[REDACTED]`).

---

## 4. Explicit Authorization Matrix for Sensitive Disclosures (`AuthorizeDisclosure`)

`AuthorizeDisclosure(req DisclosureAuthzRequest) AuthorizationDecision` enforces default-deny, fail-closed evaluation over server-resolved facts (`TA-2`) before any bundle may be signed.

### 4.1 Role, Status, and Governance Matrix

| Purpose | Permitted Roles | Permitted Membership Status | Tenant Isolation (`CPS-015`) | Subject Consent | Break-Glass (`A3-F02`) | MFA | Conflict Exclusion (`CPS-014`) | Dual Control |
|---|---|---|---|---|---|---|---|---|
| `balance_attestation` | `member`, `network_administrator`, `dispute_reviewer` | `active`, `departed` (non-erased) | `ActorNetworkID == NetworkID` | **Required** (`ActorMemberID == SubjectMemberID` AND `SubjectConsent == true`) | **DENIED** | Optional | Self-only | N/A |
| `single_trade_proof` | `member`, `network_administrator`, `dispute_reviewer` | `active`, `departed` (non-erased) | `ActorNetworkID == NetworkID` | **Required** (`ActorMemberID == SubjectMemberID` AND `SubjectConsent == true`) | **DENIED** | Optional | Self-only | N/A |
| `audit_inclusion_proof` | `member`, `network_administrator`, `dispute_reviewer` | `active`, `departed` (non-erased) | `ActorNetworkID == NetworkID` | **Required** (`ActorMemberID == SubjectMemberID` AND `SubjectConsent == true`) | **DENIED** | Optional | Self-only | N/A |
| `conservation_proof` | `member`, `network_administrator`, `dispute_reviewer` | `active` ONLY | `ActorNetworkID == NetworkID` | Not required (zero private fields) | **DENIED** | Optional | N/A | N/A |
| `authorized_compliance_minimal` | `network_administrator` ONLY | `active` ONLY | `ActorNetworkID == NetworkID` | Governance-authorized (bounded non-empty `Reason <= 500` runes) | **DENIED** | **Required** (`MFACompliant == true`) | **Required** (`ConflictWithSubject == false` AND `ActorMemberID != SubjectMemberID`) | **Required on multi-admin networks** (`SecondaryApproverID` distinct from actor & subject AND `SecondaryApproverTenured == true`) |

Unconditionally rejected across ALL purposes:
- Unauthenticated or `anonymous` callers -> `denied_unauthenticated`.
- Break-glass sessions (`ActorIsBreakGlass == true`) -> `denied_break_glass` (`A3-F02`, even if MFA and dual approval flags are set).
- `platform_operator` and `system` actors -> `denied_unauthorized_scope` (`SEC-013`).
- `pending`, `suspended`, `erased`, `nonmember`, or unknown statuses, or `ActorMustChangePassword == true` -> `denied_unauthorized_scope` (`CPS-014` / `CPS-015`).
- Invalid/expired/future windows (`IssuedAtMs <= 0`, `ExpiresAtMs <= IssuedAtMs`, `NowMs < IssuedAtMs`, `NowMs > ExpiresAtMs`) or missing/short replay nonce (`len < 16` or invalid characters) -> `denied_invalid_window`.
- Any field on the global denylist -> `denied_forbidden_field`.
- Unknown purpose, empty `RequestedFields`, or any field outside the purpose allowlist -> `denied_purpose_mismatch`.

### 4.2 Minimal-Disclosure Denial Codes

Denial responses return ONLY a coarse machine-readable `DenialCode` (`denied_unauthenticated`, `denied_break_glass`, `denied_unauthorized_scope`, `denied_consent_required`, `denied_mfa_required`, `denied_conflict_of_interest`, `denied_dual_approval_required`, `denied_invalid_window`, `denied_forbidden_field`, `denied_purpose_mismatch`) and an empty `AllowedFields` slice—never echoing secrets, conflict case IDs, or cross-tenant existence signals.

---

## 5. Blockchain-Agnostic External Anchoring, Witnessing, Transparency Logs & Consensus Evaluation

This section evaluates external trust-anchoring architectures without coupling Circula to any blockchain, token, or third-party cloud service, extending [`LEDGER-RESEARCH.md`](LEDGER-RESEARCH.md).

### 5.1 Comparative Architectural Evaluation

| Architecture | Privacy Against External Party | Rollback & Equivocation Detection | Operational Footprint (`1 vCPU / 1 GB RAM`, `DEC-006`) | `SEC-018` Erasure Compatibility | Ledger / Consensus Lock-In | Circula Fit |
|---|---|---|---|---|---|---|
| **1. Off-Host Symmetric HMAC Anchor v2** *(Built)* | High (only `db_id`, `network_id`, `seq`, `hash`) | Detects host rollback vs off-host copy; **cannot** prevent verifier/signer forgery (`TA-10`) | Minimal (local file copy) | Full | None (`DEC-001` preserved) | Built baseline; symmetric limitation remains (`DEC-015`). |
| **2. Blinded External Witness Cosigning (`circula.witness.anchor.v1`, M-of-N Quorum)** *(Library built in `internal/disclosure/witness.go`)* | **Highest** (`BlindedScopeID` hides even network UUIDv7/slug; zero PII/amounts) | **Publicly verifiable** M-of-N Ed25519 quorum defeats single-host + single-witness collusion, rollback, and split-view equivocation | Minimal (tiny ~500-byte JSONL records; `WitnessCosigner` & `CheckpointAnchorStore` interfaces) | **Full** (commits only to opaque hashes/roots) | **None** (`DEC-001` preserved; provider-independent) | **Recommended next assurance step** once owner approves runtime wiring (`DEC-015`). |
| **3. Append-Only Transparency Logs (RFC 6962 / C2SP tlog)** | High when logging blinded checkpoint summaries or metadata-only audit leaves | Adds `O(log N)` mathematical append-only consistency proofs + `O(log N)` member inclusion proofs | Low–Moderate (tile storage + witness gossip) | Full if leaves exclude PII (matching `auditMirror`) | None (`DEC-001` preserved) | Strong future complement when single-community logs grow large; `FieldTree` already uses RFC 6962 hashing. |
| **4. Commitment-Only Public Blockchain Timestamping** *(Optional `CheckpointAnchorStore` adapter, NOT bundled)* | High ONLY if anchoring `BlindedScopeID` + root hash (NEVER raw PII or trade data) | High timestamp immutability, **but** introduces fee volatility, RPC availability, chain-reorg handling, and external dependency | Moderate + ongoing transaction fees | Full for blinded commitments ONLY; **catastrophic** if PII ever touches chain | Medium–High if mandated; **zero** if strictly optional behind `CheckpointAnchorStore` | **Must NEVER be required**; incompatible with grassroots self-hosting & fee-free mutual credit (`00-conventions.md` §3). |
| **5. Multi-Node BFT / Hybrid Consensus Replicated Ledger** | Low–Medium unless paired with heavy encryption/ZK | Eliminates single-operator write control at cost of `3f + 1` nodes | **Incompatible** with single self-hostable binary & low-resource communities | Hard across replicated Byzantine peers | **High — replaces `DEC-001`** | **Rejected** for core single-community Circula; conflicts with `DEC-001` and `DEC-006`. |
| **6. Confidential / Zero-Knowledge Mutual Credit** | Eliminates host operator amount visibility (`TA-5`) | Strong mathematical conservation & limit proofs | **Incompatible** with `1 vCPU / 1 GB RAM` and no-JS HTML UI (`DEC-002`) | Hard; complicates human dispute resolution (`DOM-018`) & dual-control adjustments (`SEC-011`) | Very High (proving system + circuit governance) | **Research only / unadopted** (`LEDGER-RESEARCH.md` §3.4). |

### 5.2 Why Circula Preserves `DEC-001` and Avoids Blockchain/Consensus Lock-In

1. **Synchronous Exact Accounting (`LED-1..LED-7`):** Embedded SQLite with cross-process lockfile (`DEC-030`), `BEGIN IMMEDIATE`, and append-only triggers gives single-community mutual credit exact synchronous zero-sum conservation and strict `LED-5` credit-limit enforcement without distributed consensus latency, partition splits, or transaction fees.
2. **Grassroots Self-Hostability (`DEC-001`, `DEC-002`, `DEC-006`):** Community mutual-credit networks must run on a single `1 vCPU / 1 GB RAM` server with zero mandatory JavaScript, zero cryptocurrency tokens, and zero external SaaS or blockchain RPC subscriptions.
3. **Provider-Independent Interfaces (`WitnessCosigner`, `CheckpointAnchorStore`):** By isolating external integrity behind narrow stdlib Go interfaces and blinded summaries (`BlindedScopeID`), a deployment can start with a local hardened `FileAnchorStore` (`0600`, symlink-safe, append-only), upgrade to peer-community steward cosigners (e.g., 2-of-3 Ed25519 witnesses), or plug in a C2SP transparency log—all without changing a single SQLite table, ledger invariant, or Go module dependency!

---

## 6. Protocol-Level Privacy Guarantees vs. Documented Residual Limitations

Circula makes **explicit, falsifiable engineering claims** and refuses to overstate privacy guarantees.

### 6.1 Summary Matrix

| Property | Protocol-Level Guarantee (`internal/disclosure/`) | Documented Residual Limitation |
|---|---|---|
| **Selective field hiding** | Omitted committed fields are protected by 256-bit salted domain-separated SHA-256 commitments (`CommitField`) and RFC 6962 inclusion proofs (`FieldTree`). Verifiers cannot brute-force low-entropy amounts/statuses from `FieldsRoot` or sibling hashes. | Verifiers learn `TotalLeaves` and `LeafIndex` of disclosed fields (revealing total committed field count and alphabetical position) plus whatever plaintext fields are intentionally disclosed. |
| **Cross-verifier unlinkability** | Distinct audiences receive HMAC-SHA256 pairwise pseudonyms (`DeriveScopedPseudonym`) unlinkable without `scopeKey`. | **Out-of-band verifier collusion:** If two colluding verifiers compare exact unique trade amounts, timestamps (`as_of_ms`/`completed_at_ms`), or `ledger_seq`, they may still correlate records statistically. |
| **External witness blindness** | External witnesses receive only `WitnessCheckpointSummary` with `BlindedScopeID` (32-byte salted SHA-256) and zero PII, amounts, member IDs, or internal UUIDv7s. | Witness operators observe checkpoint publication cadence (`created_at_ms`), network IP of the publisher (unless routed over privacy transport), and rate of `audit_seq`/`ledger_seq` growth (coarse activity volume). |
| **Forbidden PII & correlation exclusion** | 12 globally forbidden fields (`password_hash`, `mfa_secret`, `recovery_code`, `session_token`, `api_token`, `email`, `phone`, `ip_address`, `request_id`, `idem_ref`, `activity_signals`, `raw_person_id`) are fail-closed rejected by `CommitField`, `AuthorizeDisclosure`, `SignBundle`, `VerifyBundle`, and `disclosure-bundle.schema.json`. | Does not inspect arbitrary free-text values inside allowlisted fields if a caller improperly stuffs PII into a non-PII field; callers must map only structured ledger/pseudonym fields. |
| **Authorization & governance confinement** | `AuthorizeDisclosure` enforces tenant isolation, subject consent, unconditional break-glass exclusion (`A3-F02`), MFA, conflict exclusion (`CPS-014`), and multi-admin dual control. | Authorization relies on honest server-resolved live facts (`TA-2`) and does not stop a compromised live host root user (`TA-3`) from bypassing the application binary. |
| **Rollback & equivocation detection** | M-of-N strict Ed25519 witness quorums (`QuorumWitnessCoordinator`) + append-only `CheckpointAnchorStore` reject signature malleability, torsion keys, key aliasing, sequence rollback, and conflicting `audit_hash`/`state_root` equivocation. | Holds ONLY while `< M` witnesses collude with the database host and at least one honest anchor copy is retained off-host (`TA-9`). |

### 6.2 Explicit Residual Privacy Surfaces (`TA-3`, `TA-5`, `PRIV-01`..`PRIV-05`, `DEC-020`)

1. **Hosted Operator Visibility (`TA-5`):** A hosted platform operator with live OS/database access can technically read stored member balances, trade counterparties, and notes. Mitigated operationally via break-glass policy, read/stabilise-only code guards (`A3-F02`), audit logging, and administrator notification (`SEC-013`, `DEC-014`)—not cryptographic hiding from the host.
2. **Live Host Memory & Go GC Semantics (`TA-3`):** `BundleSigner.Close()` and `Ed25519WitnessCosigner.Close()` explicitly zeroize their private key buffers using `clear()`. However, Go's garbage collector and stdlib internal slices/caches may retain transient memory copies until reclaimed; this is an acknowledged runtime limitation under `TA-3`.
3. **Graph, Timing, and Traffic Metadata Correlation:** Even after `SEC-018` member erasure (`AnonymiseMember` keeps ledger entries intact so zero-sum `LED-1` conservation holds), the immutable transaction graph (amounts, timestamps, pair frequency between surviving accounts) and HTTP/network traffic timing remain potentially correlatable by an adversary with auxiliary knowledge.
4. **Tracked Residual Personal-Data Surfaces (`PRIV-01` .. `PRIV-05`):**
   - **`PRIV-01`:** `person_activity.last_seen_at` and `person_prefs.time_zone` remain pending owner retention policy.
   - **`PRIV-02`:** Dispute/challenge free-text narratives remain pending owner retention/erasure policy.
   - **`PRIV-03` (`A3-F07`):** SQLite `-wal` frames can retain pre-erasure display-name bytes after a `PASSIVE` checkpoint until overwritten or truncated; logical erasure is not forensic disk erasure.
   - **`PRIV-04` (`DEC-020`):** Encrypted historical backups (`CIRCBK1`) retain pre-erasure database snapshots until the backup retention window expires (`DEC-020` remains an open owner decision).
   - **`PRIV-05`:** Immutable append-only `audit_events.reason` strings are never rewritten post-commit and remain subject to retention/governance hygiene.
5. **Open Governance & Release Gates:** Runtime wiring of `circula.disclosure.v1` or `circula.witness.anchor.v1`, mandatory admin MFA policy (`DEC-007`), break-glass notification deadlines (`DEC-014`), keyed vs external audit anchoring (`DEC-015`), backup/personal-data retention periods (`DEC-020`), independent external security audit (`SEC-033`), and optional trade receipts (`FNET-203`) all remain explicitly gated on owner decisions in [`docs/DECISIONS.md`](../DECISIONS.md).

---

## 7. Conformance Artifacts and Verification

| Artifact | Purpose | Verification Command |
|---|---|---|
| [`internal/disclosure/`](../../internal/disclosure/) | Stdlib-only Go implementation of commitments, RFC 6962 proofs, pairwise pseudonyms, `AuthorizeDisclosure`, strict Ed25519 `DisclosureBundle`, and blinded M-of-N witness abstractions | `go test -race -count=1 -v ./internal/disclosure/...` |
| [`docs/protocols/disclosure-bundle.schema.json`](disclosure-bundle.schema.json) | Draft 2020-12 JSON Schema enforcing `circula.disclosure.v1` structure, hex formats, denylist, and purpose allowlists | Validated by `test_disclosure.py` (`Draft202012Validator.check_schema`) |
| [`docs/protocols/disclosure-vectors.json`](disclosure-vectors.json) | Deterministic cross-language conformance vectors (valid bundles, pairwise unlinkability, negative controls, authorization matrix, blinded witness quorum) | Byte-exact verified by `TestDisclosureVectorsByteExactConformance` (Go) and `test_disclosure.py` (Python) |
| [`docs/protocols/conformance/test_disclosure.py`](conformance/test_disclosure.py) | Independent Python unittest conformance suite auto-discovered by `scripts/run-protocol-conformance.sh` | `python3 -B -m unittest discover -s docs/protocols/conformance -p 'test_disclosure.py' -v` |

---

## 10. Blinded Witness Gossip & Portable Cryptographic Equivocation Proofs

To detect split-view attacks and state rollbacks across independent external witnesses (`TB7b`) without blockchain dependencies, global consensus, or revealing network UUIDv7s, Circula defines a provider-independent blinded witness gossip protocol (`circula.witness.gossip.v1`) and portable third-party-verifiable equivocation proofs (`circula.witness.equivocation.v1`), implemented in [`internal/disclosure/gossip.go`](../../internal/disclosure/gossip.go) and formalized in [`witness-gossip-v1.schema.json`](witness-gossip-v1.schema.json).

### 10.1 Domain Separation and Canonical Binary Preimage

Gossip observations use the dedicated raw domain separation tag **`"circula.witness.gossip.v1\n"`** (`DomainWitnessGossipV1`), which is strictly disjoint from `"circula.witness.anchor.v1\n"`, `"circula.witness.scope.v1\n"`, `"circula.checkpoint.v1\n"`, `"circula.state.checkpoint.v1\n"`, and `"circula.disclosure.v1\n"`.

`CanonicalGossipObservationBytes(obs)` encodes every authenticated field with length-prefixed binary framing (`U64_BE(len) || bytes`, `I64_BE` for timestamps and sequence counters) over strictly ascending unique `record.attestations`:

```text
"circula.witness.gossip.v1\n"
 || lp(schema_version)                 // "circula.witness.gossip.v1"
 || lp(peer_witness_id)
 || I64_BE(observed_at_ms)
 || lp(record.summary.schema_version)  // "circula.witness.anchor.v1"
 || lp(record.summary.blinded_scope_id)
 || I64_BE(record.summary.audit_seq)
 || lp(record.summary.audit_hash)
 || I64_BE(record.summary.ledger_seq)
 || I64_BE(record.summary.backup_seq)
 || lp(record.summary.state_root)
 || I64_BE(record.summary.created_at_ms)
 || U64_BE(len(record.attestations))
 || [lp(att.witness_id) || lp(att.signature_hex) for att in sorted record.attestations]
```

- **Zero PII / Zero Network UUIDv7:** Gossip envelopes carry ONLY `BlindedScopeID` (64 lowercase hex), sequence numbers, cryptographic roots/digests, and strict RFC 8032 Ed25519 signatures. Raw `network_id` values are rejected by both the Go validator and `witness-gossip-v1.schema.json` (`additionalProperties: false`).
- **Fail-Closed Verification-First (`ReconcileWitnessGossip`):** Before comparing any pair of observations, `ReconcileWitnessGossip` validates the witness roster (rejecting invalid thresholds, small-order/non-canonical public keys, and duplicate public keys across distinct witness IDs) and strictly verifies **every** observation's `gossip_signature_hex` AND its underlying M-of-N `WitnessRecord` quorum. Any single forged gossip signature or under-quorum record aborts reconciliation fail-closed.

### 10.2 Portable Third-Party-Verifiable Equivocation Proofs (`circula.witness.equivocation.v1`)

When two quorum-verified observations sharing the same `blinded_scope_id` provably contradict each other, `ReconcileWitnessGossip` constructs a deterministic, self-contained `EquivocationProof` (`record_a`, `record_b`, `kind`, `blinded_scope_id`, `detected_at_ms`) that any independent verifier holding only the pinned witness public keys can verify offline via `VerifyEquivocationProof`:

| Equivocation `kind` | Provable Contradiction Predicate (over two M-of-N quorum-verified records sharing `blinded_scope_id`) | Security Meaning |
|---|---|---|
| `audit_hash_equivocation` | `A.audit_seq == B.audit_seq` AND `A.audit_hash != B.audit_hash` (constant-time comparison) | Split-view audit history rewrite at identical sequence number. |
| `state_root_equivocation` | `A.audit_seq == B.audit_seq` AND `A.ledger_seq == B.ledger_seq` AND `A.state_root != B.state_root` | Divergent committed ledger state (accounts/entries/commitments) at identical `(audit_seq, ledger_seq)`. |
| `rollback_regression` | Vector-clock counter inversion (`!(A <= B)` AND `!(B <= A)` componentwise across `(audit_seq, ledger_seq, backup_seq)`), **or** strictly later signed `created_at_ms` paired with any strictly regressed sequence counter | Provable history fork or host rollback to an earlier state; honest earlier-vs-later historical checkpoints never false-positive. |

**False-Accusation Rejection:** `VerifyEquivocationProof` independently verifies BOTH `record_a` and `record_b` M-of-N witness quorums, verifies matching `blinded_scope_id`, and enforces the exact contradiction predicate for `kind`. Submitting two monotonically consistent quorum-signed records or under-quorum records fails closed (`ErrNoEquivocationContradiction` / `ErrInsufficientQuorum`), preventing forged equivocation accusations.

### 10.3 Gossip Protocol Residual Limitations and Conformance Artifacts

- **Threshold & Connectivity Assumptions:** Detection holds while fewer than `M` witnesses collude with a malicious host (`TA-9`) and at least one gossip path eventually exchanges observations between peers that witnessed divergent views. Gossip does not replace host durability (`TA-11`) or prevent a live host compromise (`TA-3`, `TA-5`).
- **Conformance Artifacts:**
  - [`docs/protocols/witness-gossip-v1.schema.json`](witness-gossip-v1.schema.json) — Draft 2020-12 strict schema (`oneOf` observation / equivocation proof, `additionalProperties: false`).
  - [`docs/protocols/witness-gossip-v1-vectors.json`](witness-gossip-v1-vectors.json) — Deterministic cross-language vectors (consistent 2-of-3 reconciliation, `audit_hash_equivocation`, `state_root_equivocation`, `rollback_regression`, false-accusation negative control, forged gossip signature, and under-quorum negative control).
  - [`docs/protocols/conformance/test_witness_gossip.py`](conformance/test_witness_gossip.py) — Independent Python conformance suite validating Draft 2020-12 schema, `strict_json`, canonical binary SHA-256 preimages, contradiction predicates, and negative schema controls.

---

## 11. Executable Trust-Boundary Compartment Policy & Pre-Release Correlation Audit

To turn Circula's trust-boundary tables (`TB2`–`TB7`) and privacy invariants into executable fail-closed checks—and to bridge `internal/statecommit` ledger commitments cleanly into selective `internal/disclosure` proofs—Circula provides three library modules inside [`internal/disclosure/`](../../internal/disclosure/) with zero third-party Go dependencies, preserving `DEC-001` (embedded SQLite single-writer) and keeping `FNET-203` future/unwired.

### 11.1 Executable Compartment Crossing Policy (`ValidateBoundaryCrossing`)

[`internal/disclosure/compartment.go`](../../internal/disclosure/compartment.go) defines five enforceable `TrustBoundary` compartments inspected recursively across nested maps and slices (case- and whitespace-normalized, bounded recursion depth `32`, fail-closed on unknown boundaries or empty payloads):

| `TrustBoundary` | Strict Allowlist | Explicitly Blocked Keys (Fail-Closed) | Governing Spec |
|---|---|---|---|
| `TB2ToTB4AuditMirror` | 12 flat metadata keys (`network_id`, `seq`, `id`, `occurred_at`, `actor_type`, `actor_id`, `action`, `target_type`, `target_id`, `request_id`, `prev_hash`, `hash`) | `summary_before`, `summary_after`, `reason`, `subject_ids`, `idem_ref`, `balance`, `amount`, `note`, `display_name`, `handle`, all global secret/PII keys, and any nested map keys | `CPS-013` §4.2, `SEC-018` |
| `TB2ToTB4AuditAnchor` | Top-level (`version`, `created_at`, `db_id`, `networks`, `platform`, `mac`), `networks[]` (`network_id`, `slug`, `seq`, `hash`), `platform` (`seq`, `hash`) | `summary_before`, `summary_after`, `reason`, `subject_ids`, `member_id`, `account_id`, `actor_id`, `target_id`, `amount`, `balance`, `note`, `request_id`, `idem_ref`, all global secret/PII keys | `CPS-013` §4.1, `RB-010` |
| `TB2ToTB7BlindedWitness` | Top-level (`schema_version`, `blinded_scope_id`, `audit_seq`, `audit_hash`, `ledger_seq`, `backup_seq`, `state_root`, `created_at_ms`, `attestations`), `attestations[]` (`witness_id`, `signature_hex`) | Raw `network_id`, `slug`, `member_id`, `account_id`, `amount`, `balance`, `reason`, `summary_before`, `summary_after`, `subject_ids`, `note`, `request_id`, `idem_ref`, all global secret/PII keys | `PRIVACY-TRUST-ARCHITECTURE.md` §1, §3.4, §10 |
| `TB2ToMemberAuditView` | Member-scrubbed event metadata (`id`, `network_id`, `seq`, `occurred_at`, `actor_type`, `actor_id`, `action`, `target_type`, `target_id`, `reason`, `summary_before`, `summary_after`); inside `summary_before`/`summary_after` (both map and JSON string): ONLY `memberSafeKeys` (`status`, `amount`, `outcome`, `transaction_status`, `original_status`, `reversed_total`, `effective_limit`) | `prev_hash`, `hash`, `subject_ids`, `request_id`, `idem_ref`, non-allowlisted summary keys, unstructured free-text summary strings, all global secret/PII keys | `internal/service/audit_read.go`, `DAT-033`, `SEC-019`, `FR-082` |
| `TB2ToExternalVerifier` | `DisclosureBundle`, `SelectiveEntryProof`, `SelectiveBalanceProof`, `PublicConservationBundle`, and purpose-allowlist keys; `network_id` permitted **only** when blinded/committed as 64 lowercase hex | All 12 `globalForbiddenFields` (`password_hash`, `mfa_secret`, `recovery_code`, `session_token`, `api_token`, `email`, `phone`, `ip_address`, `request_id`, `idem_ref`, `activity_signals`, `raw_person_id`), raw `network_id`, `slug`, `member_id`, `account_id`, `counterparty_id`, `note`, `reason`, `summary_before`, `summary_after`, `subject_ids` (including inside `disclosed_fields[].name`) | `circula.disclosure.v1` (§3.5) |

### 11.2 Pre-Release Batch Correlation Risk Audit (`AnalyzeCorrelationRisk`)

Before releasing a batch of `DisclosureBundle` artifacts across verifiers, `AnalyzeCorrelationRisk(bundles)` scans for five concrete metadata and cryptographic correlation hazards:

| Risk Code | Severity | Detection Condition | Privacy Impact |
|---|---|---|---|
| `risk_salt_reuse` | `critical` | Identical `salt_hex` appears on two or more disclosed fields (within one bundle or across bundles) | Compromises 256-bit commitment hiding and enables cross-field/cross-bundle linkage. |
| `risk_nonce_reuse` | `high` | Identical replay `nonce` appears on two or more bundles | Enables replay correlation and links separate disclosures. |
| `risk_cross_audience_pseudonym` | `critical` | Identical `pseudonym`, `counterparty_pseudonym`, or `subject_pseudonym` value disclosed to two or more distinct `audience`s | Defeats pairwise unlinkability across colluding verifiers. |
| `risk_timestamp_correlation` | `warning` | Identical exact millisecond `issued_at_ms` shared across two or more distinct `audience`s | Enables statistical timing correlation; callers should apply coarse time bucketing. |
| `risk_raw_uuid_leak` | `high` (blinded/pseudonym fields) / `warning` (other fields) | RFC 9562 UUIDv7 pattern matched inside any disclosed field value | Leaks raw internal member/transaction identifiers and their embedded 48-bit creation timestamp. |

### 11.3 Selective Ledger & Zero-PII Public Conservation Bridge (`ledger_proof.go`)

[`internal/disclosure/ledger_proof.go`](../../internal/disclosure/ledger_proof.go) bridges `internal/statecommit` (`StateCommitment`, `SignedStateCheckpoint`, `QuorumStateCheckpoint`, RFC 6962 `InclusionProof`) with `internal/disclosure`:

1. **`BuildSelectiveEntryDisclosure` / `VerifySelectiveEntryDisclosure` (`SelectiveEntryProof`):** Enforces `AuthorizeDisclosure` fail-closed (`PurposeSingleTradeProof`), computes the canonical `StateCommitment` and RFC 6962 `EntryInclusionProof` inside `EntriesRoot`, binds a selective `DisclosureBundle` (carrying only authorized allowlisted fields and pairwise pseudonyms) to `PublicVerificationContext.StateRoot == checkpoint.CommitmentHash`, and verifies the external `QuorumStateCheckpoint` or `SignedStateCheckpoint` signature **first**, then `VerifyBundle`, then constant-time root/commitment binding and `VerifyInclusionProofAgainst(EntryCount, EntriesRoot)`. Zero unrelated accounts, balances, counterparty raw IDs, notes, or entries appear in the serialized proof.
2. **`BuildSelectiveBalanceDisclosure` / `VerifySelectiveBalanceDisclosure` (`SelectiveBalanceProof`):** Same verification-first pattern for `PurposeBalanceAttestation` proving account inclusion in `StateCommitment.AccountsRoot` while hiding all other accounts and the member's raw UUIDv7.
3. **`BuildPublicConservationBundle` / `VerifyPublicConservationBundle` (`PublicConservationBundle`, `circula.conservation.public.v1`):** Exposes ONLY `(PublicVerificationContext, AccountsRoot, EntriesRoot, AuditRoot, AccountCount, EntryCount, NetBalanceSum=0, NetEntrySum=0, QuorumStateCheckpoint)` so an independent third party can verify witness quorum authenticity and exact zero-sum ledger conservation with zero access to private member or transaction data.

**Residual Limitations:** Selective inclusion proofs reveal `tree_size` (`EntryCount` or `AccountCount`) and the leaf's sorted `leaf_index` inside the committed Merkle tree, and `StateCheckpointPayload.Context` retains the deployment's `DomainContext` signed by checkpoint witnesses. Full hiding of `leaf_index`, `tree_size`, or host-side plaintext balances from a live host operator (`TA-3`, `TA-5`) remains outside this non-ZK, stdlib-only layer.
