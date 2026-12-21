# CPS-017 — Interoperability, Versioning, Wire Encoding, and Error Catalog

- **Status:** Authoritative normative specification for implemented `/api/v1` wire rules and error catalog; Proposed extension profile for future capability negotiation (Section 4.2)
- **Protocol Version:** `1.0.0` (HTTP API major `/api/v1`)
- **Pinned Source Baseline:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged in `98fefe5`)
- **Primary Pinned Blobs:**
  - `internal/domain/errors.go` — `903ef95788048429c1a662a730971dbc7890cae3`
  - `internal/api/decode.go` — `c9d41a599203e60b5ef404a802cdd24e1167d245`
  - `internal/api/respond.go` — `03c0d21ac9b5cb2be744c3e399901261d1cc2b95`
  - `internal/api/routes.go` — `f464b1a161f1e6c02e85bb3cd3e4a50e704d1b0d`
  - `internal/api/idem.go` — `c7b6da4c4f087703a1dac6a590d077bf98a729ee`
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md))
- **Non-Federation Notice:** This specification governs client-server interoperability, offline verifiers, and cross-language SDK compatibility for single-deployment Circula networks. **No cross-deployment federation protocol is claimed or standardized here.**

---

## 1. Protocol Versioning and Semantic Compatibility Rules

### 1.1 HTTP API Versioning (`API-073` .. `API-078`)

- **Major Version Path Prefix:** `/api/v1` (mounts that strip `/api` and pass `/v1/...` are tolerated by `internal/api/api.go`). Any breaking change MUST increment the major version prefix (`/api/v2`).
- **Non-Breaking Changes Permitted Within a Major Version (`API-074`):**
  - Adding optional request fields (with backward-compatible default behavior when omitted).
  - Adding new response fields (clients MUST ignore unknown response fields).
  - Adding new endpoints or optional query parameters.
  - Adding new machine-readable error codes (clients MUST fall back to HTTP status handling for unknown `code` values).
  - Adding new enumeration values where clients are documented to handle unknown values gracefully.
- **Breaking Changes Requiring a New Major Version (`API-075`):**
  - Removing or renaming request/response fields or changing their JSON types or semantics.
  - Changing ledger invariants (`LED-1..7`), money encoding rules, idempotency semantics, or state-transition outcomes.
  - Removing enum values or tightening existing accepted input formats in a way that rejects previously valid requests.
- **Deprecation Lifecycle (`API-076`):** Deprecated endpoints MUST emit `Deprecation` (RFC 9745) and `Sunset` (RFC 8594) HTTP headers and follow governance notice periods (recommended >= 6 months for self-hosted deployments).
- **Machine-Readable Contract (`API-077`, `API-078`):** Published via OpenAPI 3.1 (`docs/api/openapi.yaml`). Note that route parity between `openapi.yaml` and `internal/api/routes.go` is validated by contract tests, not assumed automatically.

### 1.2 Registry of Versioned Domain & Wire Identifiers

Every cryptographic, replay, and wire artifact in Circula carries an explicit version or domain tag so parsers and verifiers fail closed on unknown formats:

| Artifact | Current Identifier / Tag | Status at `41bee41` | Backward-Read Support |
|---|---|---|---|
| HTTP JSON API | `/api/v1` | Implemented | N/A (first major) |
| Audit Event Hash Chain | Unversioned `\x1f` 16-field SHA-256 (`CPS-013` §2) | Implemented | `LegacyAuditWithoutHead` (pre-migration 0002) |
| Off-Host Audit Anchor | `"version": 2` (`cmd/circula/auditanchor.go`) | Implemented | `"version": 1` (network-only read/verify) |
| Backup Manifest Format | `"format": 1` | Implemented | Exact match required |
| Backup Manifest MAC | `"hmac_version": 2`, prefix `"circula-backup-v2\n"` | Implemented | `"hmac_version": 0` (omitted), prefix `"circula-backup-v1\n"` |
| Backup Encryption Container | Magic `"CIRCBK1"`, cipher `"aes-256-gcm-chunked-v1"`, HKDF info `"circula backup encryption v1"` | Implemented | Exact match required |
| CSRF Token Domain | `"circula-csrf-v2\x00"` (`internal/httpx/httpx.go`) | Implemented | Exact match required |
| MFA Seed Seal | `"v1:"` (AES-256-GCM, key domain `"circula-mfa-seal-v1\x00"`) | Implemented | `"raw:"` (unsealed base32) |
| Recovery Code Hash | `"circula/recovery/v1\x00"` (account) / `"circula-recovery-v1\x00"` (MFA) | Implemented | Exact match required |
| Econ Controller Input Hash | `"econ.input.v2"` (`internal/econ/controller.go`) | Pure / Unwired | N/A |
| External Signed Checkpoint | `"circula.checkpoint.v1"` (`CPS-013` §6) | Proposed Interface | N/A |

---

## 2. Wire Encoding Rules

### 2.1 Signed 64-Bit Integer Money Strings (`API-004`, `LED-7`)

Floating-point numbers MUST NEVER be used for monetary values on the wire (JavaScript `Number` loses integer precision beyond `2^53 - 1`, whereas Circula supports signed `int64` balances up to `±2^62`).

- **Outbound (Server -> Client) Monetary Fields:**
  - Encoded as JSON strings containing canonical base-10 signed integers in minor units (`strconv.FormatInt(v, 10)`): e.g., `"0"`, `"1250"`, `"-500"`, `"-9223372036854775808"`.
  - No leading zeros (except `"0"`), no `+` sign, no decimal point, no grouping separators, no whitespace.
  - Wire field names carry the `_minor` suffix (`amount_minor`, `balance_minor`, `credit_limit_minor`, `reserved_minor`, `available_minor`, `awaiting_from_others_minor`, `reversed_total_minor`, `reversal_amount_minor`, `price_minor`, `max_tx_amount_minor`, `default_credit_limit_minor`, `signup_grant_minor`, `dual_control_threshold_minor`).
  - Every balance view (`GET /accounts/me`, `GET /accounts/me?at=...`) MUST include `decimals` (`0..4`) and derived `direction` (`API-007`):
    - `balance > 0` -> `"in_credit"`
    - `balance < 0` -> `"in_debt"`
    - `balance == 0` -> `"zero"`
- **Inbound (Client -> Server) Monetary Fields (`parseMinor` in `internal/api/decode.go`):**
  1. MUST be a JSON string (JSON numbers are rejected at strict decode with `400 invalid-body`).
  2. MUST be non-empty and at most `19` ASCII characters.
  3. Every byte MUST be an ASCII digit `'0'..'9'`. Signs (`+`, `-`), decimal points (`.`), exponents (`e`/`E`), spaces, and commas MUST be rejected (`422 validation-failed`, field code `"invalid-amount"`).
  4. Leading zeros MUST be rejected (`len(s) > 1 && s[0] == '0'` -> `"leading zeros are not allowed"`).
  5. Value MUST fit signed 64-bit integer (`<= 9223372036854775807`).
  6. Unless the field explicitly permits zero (`allowZero = true`, e.g., `default_credit_limit_minor`, `signup_grant_minor`, `dual_control_threshold_minor`, `credit_limit_minor`), `"0"` MUST be rejected (`"must be greater than zero"`).
  7. Nullable fields (e.g., `price_minor` on `PATCH /listings/{id}`, `credit_limit_minor` on `PUT /admin/accounts/{id}/credit-limit`) explicitly accept JSON `null` to clear the value.

The [minor-unit vectors](minor-unit-vectors.json) and [case schema](minor-unit-vector.schema.json) cover the scalar codec at `fd3440271db47d93d50c4647bfc5641190751481` (Go `internal/api/decode.go`, functions `minor` and `parseMinor`). Decode each case’s `json` as one JSON value. Apply the grammar to the decoded string, so an escaped ASCII digit is equivalent to its literal form. The three booleans give the expected acceptance result for each profile.

| Profile | Accepted string |
|---|---|
| `signed` | Canonical response integer from −2⁶³ through 2⁶³−1. Zero has the sole spelling `"0"`. |
| `nonnegative` | Request integer from 0 through 2⁶³−1 when the field permits zero. |
| `positive` | Request integer from 1 through 2⁶³−1. |

For accepted values, exact base-10 re-encoding MUST reproduce the decoded string. Field-specific null handling occurs before this check. Policy caps and balance bounds apply separately. The [independent evaluator](conformance/test_minor_units.py) checks the three profiles using integer arithmetic.

### 2.2 Strict JSON Request Decoding (`API-003`, `API-070`)

Every JSON request body MUST satisfy ALL rules in `internal/api/decode.go` and `internal/api/canonical_fields.go`:
- **Media Type:**
  - `POST`, `PUT`, `DELETE` with non-empty body: `Content-Type: application/json` (optional `charset=utf-8`, case-insensitive). Any other media type or charset returns `415 unsupported-media-type`.
  - `PATCH` with non-empty body: `Content-Type: application/merge-patch+json` (RFC 7396, optional `charset=utf-8`). Otherwise `415 unsupported-media-type`.
- **Body Size Limit (`API-037`, `DEC-079`):** Default API maximum `65,536` bytes (`64 KiB`). Exceeding the limit fails before parsing with `413 payload-too-large`. (Note: edge server `max-body-bytes` defaults to `1 MiB` for web forms; DEC-079 remains open.)
- **Strict Structural Validation:**
  1. **Duplicate object keys** anywhere in the JSON tree (including nested objects and maps) MUST be rejected (`400 invalid-body`).
  2. **Case-sensitive exact field matching (`A2-01`):** Field names MUST match the declared lowercase `snake_case` wire names byte-for-byte; Go's case-insensitive fallback is explicitly blocked by `checkCanonicalFields`.
  3. **Unknown fields** (including any client-supplied `balance`, `ledger_seq`, `entries`, or `audit_events` per `API-070`) MUST be rejected (`400 invalid-body`).
  4. **Trailing tokens** after the root JSON value MUST be rejected (`400 invalid-body`).
  5. Required-body endpoints reject empty or whitespace-only bodies (`400 invalid-body`).

### 2.3 Timestamps, Identifiers, Headers, Pagination, and Concurrency

- **Timestamps (`API-005`):**
  - Output format: RFC 3339 UTC with millisecond precision and trailing `Z` (`YYYY-MM-DDTHH:MM:SS.sssZ`).
  - Historical query `GET /accounts/me?at=...` (`API-083`): accepts RFC 3339 date-time with explicit `Z` or numeric offset (percent-encoded `+` in URLs) and at most millisecond fractional precision; rejects date-only, sub-millisecond, malformed, or future instants with `400 invalid-query`; normalizes to UTC milliseconds (`as_of`).
- **Identifiers (`ValidRecordID`, `DEC-062`):**
  - All newly generated entity IDs are UUIDv7 text (`36` ASCII characters: `8-4-4-4-12` lowercase hex separated by `-`).
  - Path `{id}` parameters validate strict 36-char hyphenated hex format before any service/store lookup; malformed IDs return `404 not-found` (`SEC-024`, `API-017`). Legacy UUIDv4 job IDs remain accepted.
- **Required & Standard HTTP Headers:**
  - `Authorization: Bearer <cir_...>` — non-browser API token authentication (`API-009`). Takes precedence over cookies; a malformed or invalid `Authorization` header returns `401` even if a session cookie is also present.
  - `Cookie: __Host-circula_session=<tok>` (HTTPS / `cookie-secure=true`) or `circula_session=<tok>` (non-TLS dev) — browser session auth (`API-008`, `DEC-033`).
  - `X-CSRF-Token` — required on cookie-authenticated unsafe methods (`POST`, `PUT`, `PATCH`, `DELETE`), echoed on every cookie-authenticated response (`API-014`). Token-authenticated requests are exempt.
  - `X-Network` — network UUIDv7 or slug (`internal/api/auth.go`). Optional if caller belongs to exactly 1 network; required if caller belongs to multiple networks (`400 network-required` if omitted). Foreign or unknown network returns `404 not-found` (`API-017`).
  - `Idempotency-Key` — `1..255` printable ASCII (`0x20..0x7E`), required on all ledger/membership/dispute write commands (`API-020`, `API-021`). Replayed in-memory responses emit `Idempotent-Replayed: true`.
  - `ETag` & `If-Match` — strong quoted ETags required on mutable resources (`PATCH /admin/policy`, `PATCH /listings/{id}`, `PUT /admin/accounts/{id}/credit-limit`, and member actions `approve`/`deny`/`suspend`/`reinstate`/`remove`; `API-026`, `API-027`). Missing `If-Match` -> `428 precondition-required`; mismatched -> `412 precondition-failed`.
  - `X-Request-Id` — client-supplied if matching `^[A-Za-z0-9._-]{8,64}$`, otherwise server generates 32 lowercase hex chars; echoed in response header and RFC 9457 `request_id`.
  - **Security Response Headers (every `/api/v1` response):** `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `Cross-Origin-Resource-Policy: same-origin`, plus `Strict-Transport-Security: max-age=31536000; includeSubDomains` over HTTPS.
  - **Credentials in Query String (`API-012`):** Any query parameter named `token`, `access_token`, `api_key`, `apikey`, `session`, `session_id`, `sessionid`, `sid`, `authorization`, `password`, `secret`, `csrf`, `csrf_token`, OR any query value prefixed with `cir_` or `inv_`, is rejected immediately with `400 credentials-in-query`.
- **Cursor Pagination (`API-034`, `API-035`, `internal/api/cursor.go`):**
  - Query parameters: `limit` (`1..100`, default `25`), `cursor` (opaque HMAC-SHA256-signed token `<base64url(json)>.<base64url(mac)>`, max `4096` bytes, bound to `path|netID|personID|filters`). Unknown query parameters return `400 invalid-query`.
  - Response envelope: `{"data": [...], "next_cursor": "<string>" | null}`.
  - **Short-Page Rule:** Filtered scans cap work at `20` batches of `100` rows. A response MAY contain fewer than `limit` items (even `0`) while `next_cursor != null`. Clients MUST continue paging until `next_cursor === null`.

---

## 3. Canonical Error Code Catalog (RFC 9457)

Every `/api/v1` error response MUST use `Content-Type: application/problem+json; charset=utf-8` with body:

```json
{
  "type": "urn:circula:problem:<code>",
  "title": "<short stable English title>",
  "status": 422,
  "detail": "<human-readable English detail without secrets or stack traces>",
  "instance": "<redacted request URL path>",
  "code": "<code>",
  "request_id": "<X-Request-Id>",
  "errors": [{"pointer": "/amount_minor", "code": "invalid-amount", "detail": "..."}],
  "blockers": ["..."],
  "current_status": "completed"
}
```

(`errors`, `blockers`, and `current_status` are omitted when empty.)

### 3.1 Complete Machine-Readable Error Code Table (`internal/domain/errors.go` + `internal/api/respond.go`)

| `code` | HTTP Status | Domain Symbol | Retryable Unchanged? | Extra Fields / Headers | Normative Meaning |
|---|---|---|---|---|---|
| `invalid-body` | `400` | *(API adapter)* | No | — | Malformed JSON, duplicate key, unknown/non-canonical field, trailing tokens, wrong type, empty required body |
| `invalid-query` | `400` | *(API adapter)* | No | — | Unknown/malformed query param, invalid `limit`, `status`, `role`, or `at` instant |
| `invalid-cursor` | `400` | *(API adapter)* | No | — | Tampered, expired-key, oversized (>4096B), non-canonical base64url, or filter-mismatched cursor |
| `credentials-in-query` | `400` | *(API adapter)* | No | — | Credential parameter name or `cir_`/`inv_` value sent in query string (`API-012`) |
| `idempotency-key-required` | `400` | `CodeKeyRequired` | No (add key) | — | Required `Idempotency-Key` header absent |
| `invalid-header` | `400` | *(API adapter)* | No | — | Malformed header (e.g., `Idempotency-Key` not 1..255 printable ASCII) |
| `network-required` | `400` | *(API adapter)* | No (add header) | — | Caller belongs to multiple networks and omitted `X-Network` |
| `unauthenticated` | `401` | `CodeUnauthenticated` | No | `WWW-Authenticate: Bearer realm="circula"` | Missing, invalid, expired, or revoked credentials |
| `forbidden` | `403` | `CodeForbidden` | No | — | Authenticated caller lacks role, scope, active status, session-only auth (`cookieOnly`), or conflicts with target |
| `csrf-invalid` | `403` | *(API adapter)* | No (refresh CSRF) | — | Missing or mismatched `X-CSRF-Token` on cookie-authenticated unsafe request |
| `approval-required` | `403` | `CodeApprovalRequired` | No (use dual-control) | — | Value-moving admin action exceeds `dual_control_threshold` or 24h rolling cap (`SEC-011`) |
| `password-change-required` | `403` | `CodePasswordChangeRequired` | No (change password) | — | Forced password change pending after admin/operator reset (`SEC-008`); all writes blocked |
| `not-found` | `404` | `CodeNotFound` | No | — | Resource absent, malformed UUID, hidden by visibility rules, or in another network (`API-017`) |
| `method-not-allowed` | `405` | *(API adapter)* | No | `Allow` header | Route exists for other HTTP method(s) |
| `invalid-transaction-state` | `409` | `CodeInvalidState` | No | `current_status` (on trade actions & admin reversal) | Command illegal for entity's current state, expired proposal, or non-reversible reversal |
| `idempotency-request-in-progress` | `409` | *(API adapter)* | **Yes (after wait)** | `Retry-After: 1` | Another request with identical key & fingerprint is currently executing |
| `conflict` | `409` | `CodeConflict` | No | — | Unique constraint or state conflict |
| `blocked` | `409` | `CodeBlocked` | No | `blockers[]` | Departure, removal, or closure blocked by open dispute or last active administrator |
| `terms-acceptance-required` | `409` | `CodeTermsRequired` | No (accept terms) | — | Member has not accepted current network terms (`GOV-009`) |
| `member-has-open-balance` | `409` | *(Reserved only)* | No | — | **Reserved in spec/titles, NOT emitted as built** (D-06; `blocked` is emitted instead) |
| `precondition-failed` | `412` | *(API adapter)* | No (re-fetch ETag) | — | `If-Match` does not match current resource revision (`API-027`) |
| `payload-too-large` | `413` | *(API adapter)* | No | — | Request body exceeds `MaxBodyBytes` (default 64 KiB) |
| `unsupported-media-type` | `415` | *(API adapter)* | No | — | Missing/wrong `Content-Type` (`application/json` or `application/merge-patch+json`) |
| `validation-failed` | `422` | `CodeValidation` | No | `errors[]` (`pointer`, `code`, `detail`) | Field validation failure or balance overflow (`±2^62`) |
| `insufficient-available-credit` | `422` | `CodeInsufficientCredit` | No | — | Payer available credit or hard `LED-5` credit limit exceeded |
| `amount-exceeds-policy` | `422` | `CodeAmountExceeds` | No | — | Trade amount exceeds `policy.max_tx_amount` |
| `counterparty-not-active` | `422` | `CodeCounterpartyInact` | No | — | Payer or payee membership is not `active` |
| `idempotency-key-reused` | `422` | `CodeKeyReused` | No (new key) | — | Same `Idempotency-Key` reused with a different request fingerprint |
| `network-frozen` | `423` | `CodeNetworkFrozen` | No (operator action) | — | Network ledger failed verification; read-only until resolved (`OPS-033`) |
| `precondition-required` | `428` | *(API adapter)* | No (send `If-Match`) | — | Required `If-Match` header missing (`API-027`) |
| `rate-limited` | `429` | `CodeRateLimited` | **Yes (after `Retry-After`)** | `Retry-After` (seconds, e.g., `60` or `3600`) | Rate limit, open-proposal cap, or export quota exceeded |
| `internal-error` | `500` | `CodeInternal` | Safe only with `Idempotency-Key` | — | Opaque unexpected server error; cause logged with `request_id` (`API-032`) |
| `not-implemented` | `501` | *(API adapter)* | No | — | Unimplemented optional capability (e.g., token scope `admin`, dispute outcome `adjustment`) |
| `unavailable` | `503` | `CodeUnavailable` | **Yes (`IsRetryable == true`)** | `Retry-After` (`5` or `60`) | Transient lock contention (`SQLITE_BUSY`/`SQLITE_LOCKED`) or bounded resource exhaustion; zero state written (`DEC-048`) |
| `mfa-required` | *(Domain only)* | `CodeMFARequired` | No | — | **Domain/service code only** (`internal/domain/audit_mfa.go`); NOT mapped in HTTP API `codeStatus` because `/api/v1` has no MFA sign-in routes yet (`SEC-007`) |

### 3.2 Service-to-API Validation Pointer Renames (`internal/api/respond.go`)

Adapters mapping service `domain.FieldError` values to RFC 6901 JSON Pointers MUST apply this exact translation table (all other field names map directly to `"/" + field`):

| Service Field | API Wire Pointer | Service Field | API Wire Pointer |
|---|---|---|---|
| `amount` | `/amount_minor` | `default_credit_limit` | `/default_credit_limit_minor` |
| `counterparty_id` | `/counterparty_member_id` | `max_tx_amount` | `/max_tx_amount_minor` |
| `note` | `/description` | `signup_grant` | `/signup_grant_minor` |
| `price` | `/price_minor` | `dual_control_threshold` | `/dual_control_threshold_minor` |
| `type` | `/kind` | `limit` | `/credit_limit_minor` |
| `rationale` | `/reason` | `tx_id` | `/transaction_id` |

---

## 4. Capability Negotiation and Feature Discovery

### 4.1 Implemented v1 Discovery Surface

Independent clients discover deployment and network capabilities dynamically before issuing commands:
1. **`GET /api/v1/me`** (no `X-Network` required): returns authenticated `person_id` and all visible `memberships[]` (with `network_id`, `member_id`, `status`, `roles[]`). Clients use this to determine whether `X-Network` is required.
2. **`GET /api/v1/network`**: returns live network parameters (`decimals`, `currency_name`, `join_mode`, `max_tx_amount_minor`, `default_credit_limit_minor`, `proposal_expiry_days`, `dispute_window_days`, `policy_version`) plus live operational gates (`status`, `suspended`, `suspensions[]`, `admin_required`, `closure`, `read_only`, `frozen_since`). Clients MUST treat `read_only == true`, `suspended == true`, `admin_required == true`, or `status != "active"` as non-writable states.
3. **Explicit Optional Capability Signaling (`501 not-implemented`):** Optional spec extensions not built by a server return `501 not-implemented` rather than silently succeeding or dropping fields (currently: token scope `admin`, dispute outcome `adjustment`).

### 4.2 Proposed Additive Capability Negotiation Profile *(PROPOSED — NOT YET BUILT)*

To enable forward-compatible SDKs and future optional capabilities (e.g., `circula.checkpoint.v1`, MFA API routes, or v1.x extensions) without breaking strict v1 clients (`API-074`):
- Servers MAY include an optional additive `capabilities` object in `GET /api/v1/network` (or a future `GET /api/v1/capabilities` endpoint) listing stable feature identifiers and supported protocol versions (e.g., `["circula.api.v1", "circula.audit.v1", "circula.backup.v2"]`).
- Clients MUST ignore unknown capability identifiers and MUST NOT send extension request fields unless the server advertises the corresponding capability (because strict decoding `API-003` rejects unknown request fields with `400 invalid-body`).
- Clients MAY identify themselves via standard `User-Agent` (e.g., `circula-rust-sdk/0.1.0`); servers MUST NOT gate security invariants on `User-Agent`.

---

## 5. Compatibility Adapter Rules

Any adapter translating between an external protocol surface (HTTP API, CLI, Rust SDK client, FFI/WASM bridge, or future transport) and the Circula domain/service rules MUST obey these invariants:

1. **Single Authority Boundary (`ARC-002`, `API-001`):** Adapters MUST NEVER compute authoritative balances, construct raw ledger entries, assign `ledger_seq`, mutate account balances directly, or bypass service-layer authorization/terms/limit/audit checks.
2. **Exact Translation of Divergent Vocabularies:**
   - Trade proposal direction: API wire `"pay"` <-> Service `ProposerPays ("pay")`; API wire `"receive"` <-> Service `ProposerIsPaid ("request")`.
   - Dispute resolve outcomes: API accepts `no_action`/`dismissed` -> `OutcomeDismissed`, `reversal`/`upheld` -> `OutcomeUpheld`, `partially_upheld` -> `OutcomePartiallyUpheld`.
3. **Tenant & Existence Indistinguishability (`API-017`):** Foreign-network IDs, non-party transactions, unauthorized listings/members, and syntactically invalid UUIDs MUST all collapse to identical `404 not-found` responses.
4. **No Secret Leakage (`SEC-020`, `API-012`, `API-032`):** Never echo raw bearer tokens, cookies, passwords, or invitation tokens in logs, URLs, or problem `instance`/`detail` strings (`service.RedactSecrets`).
5. **Fail-Closed Strict Input Parsing:** Reject duplicate JSON keys, unknown request fields, non-canonical casing, trailing tokens, and malformed query parameters before invoking any write command.
6. **Commit-Before-Ack (`API-068`):** Never emit a `2xx` response until the underlying storage transaction has durably committed.

---

## 6. Independent Client Implementation Checklist

An independent client team building against `/api/v1` (without reading Go source code) SHOULD verify every item below:

- [ ] **Transport & Auth:** Enforce HTTPS in production; support `Authorization: Bearer cir_...` (never in query strings) or cookie + `X-CSRF-Token` flow; never send `admin` token scope unless server supports it.
- [ ] **Network Routing:** Call `GET /api/v1/me` on startup; attach `X-Network: <network_id>` on every network-scoped call; handle `400 network-required`.
- [ ] **Exact Integer Money:** Represent all `_minor` fields as signed 64-bit integers (`i64` / `BigInt`); serialize inbound amounts as canonical unsigned base-10 strings (`^[1-9][0-9]*$` or `"0"` where permitted); format for display using `decimals` from `GET /api/v1/network` and render `direction` (`in_credit` / `in_debt` / `zero`) without float math.
- [ ] **Strict JSON & Forward Compatibility:** Emit exact lowercase `snake_case` keys with no duplicates or unknown fields; send `application/json; charset=utf-8` on `POST`/`PUT`/`DELETE` and `application/merge-patch+json; charset=utf-8` on `PATCH`; ignore unknown fields in server responses.
- [ ] **Idempotent Writes & Crash Recovery:** Generate a fresh UUIDv7 / >=128-bit printable ASCII `Idempotency-Key` per logical intent; persist key + body locally before sending; on network timeout, `503 unavailable`, `409 idempotency-request-in-progress`, or `500 internal-error`, retry with the **exact same key and body** respecting `Retry-After` (backoff); NEVER reuse a key with a modified payload (`422 idempotency-key-reused`).
- [ ] **Optimistic Concurrency:** Capture strong `ETag` from `GET` responses and send `If-Match` on `PATCH /admin/policy`, `PATCH /listings/{id}`, `PUT /admin/accounts/{id}/credit-limit`, and admin member actions; handle `412` by re-reading and reconciling.
- [ ] **Pagination:** Send `limit` (`1..100`) and opaque `cursor` verbatim; never inspect or modify cursors; keep fetching while `next_cursor != null` even if `data.length < limit`.
- [ ] **RFC 9457 Error Dispatch:** Branch strictly on `code` (never parse `detail`); log `request_id` for diagnostics; handle `423 network-frozen`, `403 approval-required`, `403 password-change-required`, `409 terms-acceptance-required`, `409 blocked` (`blockers[]`), `409 invalid-transaction-state` (`current_status`), `429 rate-limited`, and `503 unavailable`.
- [ ] **Offline Audit & Export Verification (Optional SDK Profile):** Verify export ZIP SHA-256 digests (`API-065`), audit chain hashes (`CPS-013` §2), off-host anchors (`CPS-013` §4), backup manifests (`CPS-013` §5), and signed checkpoints (`CPS-013` §6).
