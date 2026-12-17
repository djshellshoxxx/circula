# CPS Source Traceability Inventory

- **Pinned Authoritative Source Commit:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged into workstream base `98fefe5`)
- **Legacy JSON Model Recovery Baseline:** `29a2a2714bf426e642245fa445b905baaa4a36a9` (retained in existing JSON fixtures and [`GENERATED-DIAGRAMS.md`](GENERATED-DIAGRAMS.md))
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md))

> [!NOTE]
> Root [`docs/TRACEABILITY.md`](../TRACEABILITY.md) (application-level generated traceability) remains untouched. No requirement is promoted to release-qualified solely by source pin or documentation inspection. Unadopted PR #163 economic rules remain explicitly separated from normative ledger rules.

---

## 1. CPS Volume Inventory & Authority Mapping

| CPS / Document | Existing Authority / Evidence | Pinned Source & Status |
|---|---|---|
| `CPS-000` | `docs/specs/README.md`, `docs/DECISIONS.md` (`0664ffa4...`) | Draft recovery; authority & licence reconciled to `AGPL-3.0-only` (DEC-004) |
| `CPS-001`–`004` / [`CPS-002-mutual-credit.md`](CPS-002-mutual-credit.md) | `LED-1..7`, `DOM-001..040`, `internal/domain/money.go`, `statemachine.go`, `types.go`, `policy.go`, `internal/service/posting.go`, `transactions.go`, `reversal.go`, `idempotency.go`, `verify.go`, `internal/store/sqlite_verify.go`, `sqlite_account.go` | **Normative spec written at `41bee41`**; storage failure qualification L9 and multi-language differential suite tracked in `INTERFACE-CONTRACT.md` |
| `CPS-005`–`007` (`internal/econ/`) | `internal/econ/controller.go`, `reward.go`, `budget.go`, post-PR #168 `activity.go` (`cabc1d53...`); `docs/DECISIONS.md` §6 | **Pure / unwired computational contracts only**; PR #163 not adopted; `activity.go` captures 2026-12-16 ordinal direction only with no approved numeric weights |
| `CPS-008`–`010` | `SEC-026`, `docs/DECISIONS.md` §5–§6, PR #163/#165 | Existing `SEC-026` signals built and separated from experimental reward eligibility; 30/90/365d retention data classes open (#5) |
| `CPS-011`–`012` | `GOV-021`, `AUD4-F02`, `SEC-011`, `SEC-013`, `DEC-013`, `DEC-014`, `internal/domain/admin_recovery.go`, `internal/service/recovery.go` | Partly built governance controls pinned below; 2026-12-16 open semantics #1–#4 remain open |
| `CPS-013` / [`CPS-013-audit-integrity.md`](CPS-013-audit-integrity.md) | `DAT-030`, `SA-09`, `RB-010`, `RB-012`, `OPS-019`, `SEC-028`, `internal/integrity/check.go` (`a4496a98...`), `credit_limits.go`, `cmd/circula/snapshot.go`, `backupcrypt.go`, `auditanchor.go`, `auditmirror.go` | **Normative spec written at `41bee41`** (§1–§5 implemented; §6 `circula.checkpoint.v1` proposed interface) |
| `CPS-014`–`016` / [`THREAT-MODEL-CRYPTO.md`](THREAT-MODEL-CRYPTO.md) | `SEC-001..034`, `SEC-018` (`erasure.go`, `erasure_deferred.go`), `internal/httpx/httpx.go`, `internal/service/password.go`, `totp.go` | **Security & crypto spec written at `41bee41`**; independent security audit (`SEC-033`) pending |
| `CPS-017` / [`CPS-017-interoperability-versioning.md`](CPS-017-interoperability-versioning.md) | `docs/specs/07-api-contract.md`, `docs/api/openapi.yaml`, `internal/domain/errors.go`, `internal/api/decode.go`, `respond.go`, `routes.go`, `idem.go`, `auth.go`, `cursor.go` | **Normative spec written at `41bee41`** (§4.2 additive capability profile proposed) |
| `CPS-018`–`019` | `internal/econ/sim/`, `docs/protocols/conformance/`, `MACHINE-READABLE.md` | Draft recovery; cross-language Rust/Go conformance suite scheduled in `INTERFACE-CONTRACT.md` M1–M2 |
| [`INTERFACE-CONTRACT.md`](INTERFACE-CONTRACT.md) | Team A (Protocol & Rust SDK) ↔ Team B (Go Runtime) boundary | **Active v1.0.0** pinned to `41bee41` |
| [`LEDGER-RESEARCH.md`](LEDGER-RESEARCH.md) | External checkpoints, witnesses, Merkle logs, decentralized alternatives | **RESEARCH / UNADOPTED ONLY** — no replacement of SQLite finalized |

---

## 2. Exact Pinned Source Blob Inventory (`41bee41549c3e4c70c66cb2b31e860d5ec72e07f`)

Every blob SHA below was verified directly via `git ls-tree -r 41bee41549c3e4c70c66cb2b31e860d5ec72e07f`.

### 2.1 Domain, Ledger, Integrity, and Service Core

| File Path | Git Blob SHA | Normative Contract / Requirement Scope |
|---|---|---|
| `internal/domain/money.go` | `c7bed73265fce64bcb47cd27d5e9ea5bb0833329` | `LED-7`, `MaxDecimals=4`, `MaxBalance=2^62`, `ParseAmount`, `FormatAmount`, `AddChecked`, `AddBounded` (`CPS-002`) |
| `internal/domain/statemachine.go` | `53593dee606606d2d0f1d3b0db77519a85e87531` | `DOM-003/004/010/018`, `NextTxStatus`, `CheckMemberTransition`, `AccountStateFor`, `NextDisputeStatus` (`CPS-002`) |
| `internal/domain/types.go` | `f4a5e6559ca3546f4f9c4772ccf2debb3e9d9f4d` | `Account.EffectiveLimit`, `Transaction.IsPosted`, `Network`, `Entry`, `StatusEvent` (`CPS-002`) |
| `internal/domain/policy.go` | `1ecc85839de9dbc447405ab54d5174ed0a896a2e` | `DOM-029`, `DEC-050`, `DEC-056`, `MaxPolicyAmount=2^50`, `DefaultPolicy`, `Policy.Validate` (`CPS-002`) |
| `internal/domain/errors.go` | `903ef95788048429c1a662a730971dbc7890cae3` | Core `domain.Code` catalog, `Error`, `FieldError`, `IsRetryable` (`CPS-017`) |
| `internal/domain/audit.go` | `4a38299574b6f455f1d98277a2417a89132cfe4d` | `ActorType`, `AuditEvent`, `Actor`, core `Act*` verbs, `ScopeRead`/`ScopeWrite` (`CPS-013`) |
| `internal/integrity/check.go` | `a4496a9882ab43847dbc59a4d499f6a7b3dcd2ff` | `CheckLedger`, `CheckAudit`, `\x1f`-delimited `AuditHash`, sorted `SubjectIDs`, `audit_heads` (`CPS-002`, `CPS-013`) |
| `internal/integrity/credit_limits.go` | `7753f26d835e942e55e763ca151860d59df0b53b` | `LED-5` historical credit-limit verification against immutable `posting_credit_checks` (`CPS-002`) |
| `internal/service/posting.go` | `7b053ae72012cd320f8551082d65da7b079f1ad6` | `checkCapacity`, atomic two-leg `postTx`, `PostingCreditCheck` witness insert, `disputeDeadline` (`CPS-002`) |
| `internal/service/transactions.go` | `a12649452aa843d9e664594b981c88bd738e6c57` | `ProposeTransaction`, `AcceptTransaction`, `DeclineTransaction`, `CancelTransaction`, `ExpireProposals` (`CPS-002`) |
| `internal/service/reversal.go` | `90931259b59d8aa0d31c71879130537bfc2f6f5b` | `ReverseTransaction`, cumulative `reversed_total`, `DOM-019/020`, `DEC-040`, `DEC-052` (`CPS-002`) |
| `internal/service/idempotency.go` | `1a59b9e39528c9edd41cd2818565568386739d4d` | `LED-4`, `requireKey`, SHA-256 `fingerprint`, 16-hex `keyRef`, durable `idempotent()` (`CPS-002`) |
| `internal/service/verify.go` | `adeeb8dc52aa225d2fe95bbd0bf3525272b39855` | Read-only `VerifyLedger`, `VerifyPlatformAudit`, `RecordConsistencyRun`, `DEC-031` (`CPS-002`, `CPS-013`) |
| `internal/service/audit.go` | `508dcd5b2f6b3d8b351e2842afc63ef1895d87b2` | `emit`, `summarize`, `dedupe`, `AuditHash` delegation (`CPS-013`) |
| `internal/store/sqlite_verify.go` | `5049513fc8eb943ab861a6fcfe06fbb75f3bdad1` | `BalanceMismatches`, `TxProblems`, `Totals` (`sumSaturating` BigInt fallback), `ReversalMismatches` (`CPS-002`) |
| `internal/store/sqlite_audit.go` | `66dbacbd39247f903231750badf410a28f5d05b5` | `InsertAudit`, atomic `audit_heads` upsert, `loadSubjects` sorted by `member_id`, `idempotency_keys` (`CPS-013`) |
| `internal/store/sqlite_account.go` | `9dba57afde0209a8f10a20757aa90c4fb9d2da43` | `ReservedOutgoing` (payer-created only), `PendingIncoming`, `AddBalance` (`CPS-002`, `CPS-004`) |

### 2.2 Post-PR #168 Governance, Security, Erasure, Backups, and Pure Economics

| File Path | Git Blob SHA | Requirement / Post-PR #168 Scope |
|---|---|---|
| `internal/econ/activity.go` | `cabc1d53d19bcd2ea2055f7ed1768558a9cb6e6d` | **Post-PR #168 pure activity weighting** (2026-12-16 ordinal direction; NOT wired; no defaults; `INTERFACE-CONTRACT` §3.2) |
| `internal/econ/controller.go` | `71e5c6640a94c1d88ad536ce3935429320ba2e51` | Pure unwired adaptive controller + `econ.input.v2` `InputHash` (`CPS-006`) |
| `internal/econ/reward.go` | `f1ca93a2a346428c99cc15a6a097c88237787496` | Pure unwired reward arithmetic (`CPS-007`) |
| `internal/econ/budget.go` | `f9c78ed278a5c6020458e1e612639cef8783c058` | Pure unwired in-memory incentive budget (`CPS-007`) |
| `internal/domain/admin_recovery.go` | `2e0dd23c575f1183e65bab4c5bf83cda3c5cce80` | **GOV-021** community admin recovery: 48h `AdminRecoveryObjectionWindow`, 14d `AdminRecoveryTermLength`, dual operator distinctness (`SameOperator`) |
| `internal/service/recovery.go` | `5d0f006b7e60163808c2e352aafda962e247c777` | **AUD4-F02** reviewer independence: 72h `CredentialRecoveryCooldown`, resetter-party conflict refusal, admin-cannot-reset-reviewer/admin guard |
| `internal/service/erasure.go` | `e95ba25e6fea073366f3c5d49b261210e340ba36` | **SEC-018** ledger-preserving irreversible pseudonymisation (`AnonymiseMember`, `EraseMyData`) |
| `internal/domain/erasure_deferred.go` | `285f631e09bdf80f9bb5ab6ae392dcc7488cdf90` | **SEC-018** deferred erasure records & supersession on live disputes (`DeferralOpenDispute`, `ActErasureDeferralSuperseded`) |
| `cmd/circula/snapshot.go` | `009f9f7e0ab3a12e9b997cf48e1f601178a6f6a2` | **SEC-028 / OPS-019** Manifest HMAC-v2 (`circula-backup-v2\n`), fail-fast plaintext refusal & `"synthetic-dev-test"` opt-in (`CPS-013`) |
| `cmd/circula/backupcrypt.go` | `02966d9471b37714e3ea392369aff7153438eba4` | **SEC-028 / OPS-019** `CIRCBK1` chunked AES-256-GCM container + HKDF-SHA256 / Argon2id KDF (`CPS-013`, `THREAT-MODEL-CRYPTO`) |
| `cmd/circula/auditanchor.go` | `600bb4e9ff14887539186cf1b5cb6b36569ac4b4` | **RB-010** off-host `audit-anchor` v2 HMAC-SHA256 checkpoints & `anchorDBID` (`CPS-013`) |
| `internal/httpx/httpx.go` | `12db7efe6dfe839d8cd8c1ef5c91678312898973` | **DEC-033 / DEC-043 / SEC-004** `__Host-` cookies, `circula-csrf-v2\x00`, `trusted-proxies`, IPv6 `/64` rate key (`THREAT-MODEL-CRYPTO`) |
| `internal/service/password.go` | `1e7dbdedc8f636e735d1d0f069933300590b795b` | **SEC-001 / SEC-005 / DEC-006** Argon2id (`64 MiB, t=6, p=2`), `equalizeArgonParams` padding, PHC bounds (`THREAT-MODEL-CRYPTO`) |
| `internal/service/totp.go` | `73ead72ad07d93e8754fb8970e88be1673994cda` | **SEC-007** constant-time RFC 6238 TOTP (`LastStep` replay guard), AES-256-GCM seed sealing (`v1:`), recovery code hashing (`THREAT-MODEL-CRYPTO`) |
| `internal/api/decode.go` | `c9d41a599203e60b5ef404a802cdd24e1167d245` | `API-003/004/005`, strict JSON decode, `parseMinor`, `If-Match` (`CPS-017`) |
| `internal/api/respond.go` | `03c0d21ac9b5cb2be744c3e399901261d1cc2b95` | RFC 9457 `problem+json`, `codeStatus`, `titles`, `fieldNames` JSON pointers (`CPS-017`) |
| `internal/api/routes.go` | `f464b1a161f1e6c02e85bb3cd3e4a50e704d1b0d` | Complete `/api/v1` route registry & `cookieOnly` / `idem` flags (`CPS-017`) |
| `internal/api/idem.go` | `c7b6da4c4f087703a1dac6a590d077bf98a729ee` | HTTP in-memory replay cache (24h, 10k max, 1k/person, `Idempotent-Replayed`) (`CPS-002`, `CPS-017`) |
| `docs/DECISIONS.md` | `0664ffa45f021e936beb1f545b4a623c9412e93e` | `DEC-004` (`AGPL-3.0-only`), Section 5 (2026-12-03), Section 6 (2026-12-16 directions & open semantics #1–#5) |

### 2.3 Key Schema Migrations Pinned at `41bee41549c3e4c70c66cb2b31e860d5ec72e07f`

| Migration | Git Blob SHA | Enforced Protocol Invariant |
|---|---|---|
| `0001_init.sql` | `eac54d8dd17f82efd1016a6ad847130c8061584e` | Append-only triggers (`LED-2`), `tx_terms_immutable`, `tx_status_flow`, `tx_complete_needs_entries`, `entries_only_for_open_tx` |
| `0002_hardening.sql` | `c1c65208f2f55a9dfcfc07333979bc2b1047a138` | `audit_heads` table + `audit_heads_no_delete` / `audit_heads_only_advance` triggers (`SA-09`) |
| `0015_balance_bound.sql` | `fc01aefa8704588cd1252fa7a978cf9977de4c0e` | DB triggers enforcing `±2^62` (`±4611686018427387904`) cached balance bound (`A3-03`) |
| `0024_historical_credit_limits.sql` | `008a719498be3cec4e2c42a68dbdb2dae753dd9f` | Immutable `posting_credit_checks` witness table & legacy adoption boundary (`LED-5`) |
| `0028` / `0029` / `0030_admin_recovery*.sql` | `523b45ad...` / `2e78453f...` / `0c08c440...` | `GOV-021` requests, 48h objection window, 14-day recovery term tracking |
| `0031` / `0033_credential_recovery*.sql` | `b5f547b1...` / `6e33ad3d...` | `AUD4-F02` 72h recovery timestamp & `credential_reset_log` resetter-party backfill |
| `0032` / `0034_erasure_deferral*.sql` | `9de71465...` / `e1d3ca3a...` | `SEC-018` append-only deferred erasure records and supersession outcomes |

---

## 3. Recorded Spec-vs-Code Conflicts & Open Gaps (Not Silently Altered)

1. **Trade Direction Vocabulary (`CPS-002` / `CPS-017`):** `internal/service/transactions.go` uses `"pay"` / `"request"`, whereas `internal/api/h_tx.go` and `dto.go` accept/emit `"pay"` / `"receive"` (rejecting `"request"` with 422).
2. **`AuditHash` Unescaped Delimiter (`CPS-013` §2.2):** `internal/integrity/check.go` separates 16 fields with raw `0x1F` without length prefixing; future v2 audit framing should adopt length-prefixed encoding matching `econ.input.v2` / `circula.checkpoint.v1`.
3. **Manifest HMAC-v2 Non-Omitted Empty `"file":""` (`CPS-013` §5.2):** `cmd/circula/snapshot.go` clears `payload.File = ""` without `omitempty`, so independent verifiers MUST serialize `"file":""` in slot 6 while omitting `hmac_sha256`.
4. **Proposal Capacity Unchecked Addition (`CPS-002` §10.1):** `ProposeTransaction` (`transactions.go:160`) computes `balance + limit - reserved` and `need += sum` with plain `int64` arithmetic, whereas `postTx` enforces `AddBounded` (`±2^62`) and `AddChecked`.
5. **Unmapped Domain Code & Unemitted Spec Code (`CPS-017` §3.1):** `domain.CodeMFARequired` (`"mfa-required"`) has no HTTP status mapping in `internal/api/respond.go` (no `/api/v1` MFA routes yet); `"member-has-open-balance"` is reserved in `07-api-contract.md` and `titles` but never emitted (`409 blocked` is emitted instead, D-06).
6. **Stale Historical Note in `07-api-contract.md` (`API-054`):** `DisputeDeadlineAt` IS persisted on `transactions` (`0016_dispute_deadline.sql`, `posting.go:91-94`), superseding the historical `d39bfef` note.
7. **Activity Weighting Aggregate Cap (`internal/econ/activity.go`, `DECISIONS.md` §6):** `ActivityPolicy.Validate()` enforces `ListingWeight < TradeWeight` per listing, NOT the aggregate cap `MaxListingsCounted * ListingWeight < TradeWeight`.
8. **Startup vs. Runtime Freeze Scope (`DEC-076`):** Runtime verification failure freezes only the affected network (`423 network-frozen`), whereas startup verification refuses to serve the entire instance if any network fails.
9. **Legacy JSON Baseline Offset:** Machine-readable JSON files (`transaction-model.json`, `workflow-graphs.json`, `GENERATED-DIAGRAMS.md`) remain pinned to `29a2a2714bf426e642245fa445b905baaa4a36a9` and are intentionally untouched here so existing byte-pinned conformance runners pass cleanly.
