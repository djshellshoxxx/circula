# CPS-013 — Audit Hash Chain, Integrity Anchoring, Backup Authentication, and External Checkpoints

- **Status:** Authoritative normative specification for implemented audit/backup integrity (Sections 1–5) and `circula.checkpoint.v1` SDK wire interface (Section 6; Go runtime wiring pending; future multi-scope bundle reserved under `circula.checkpoint.bundle.v1`)
- **Protocol Version:** `1.0.0`
- **Pinned Source Baseline:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged in `98fefe5`)
- **Primary Pinned Blobs:**
  - `internal/integrity/check.go` — `a4496a9882ab43847dbc59a4d499f6a7b3dcd2ff`
  - `internal/domain/audit.go` — `4a38299574b6f455f1d98277a2417a89132cfe4d`
  - `internal/service/audit.go` — `508dcd5b2f6b3d8b351e2842afc63ef1895d87b2`
  - `internal/store/migrations/0002_hardening.sql` — `c1c65208f2f55a9dfcfc07333979bc2b1047a138`
  - `cmd/circula/snapshot.go` — `009f9f7e0ab3a12e9b997cf48e1f601178a6f6a2`
  - `cmd/circula/backupcrypt.go` — `02966d9471b37714e3ea392369aff7153438eba4`
  - `cmd/circula/auditanchor.go` — `600bb4e9ff14887539186cf1b5cb6b36569ac4b4`
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; see [`LICENSING.md`](../../LICENSING.md))

> [!IMPORTANT]
> **Authority Classification Boundary**
> 1. **Implemented Normative Protocol Rules (Sections 1–5):** Canonical `\x1f`-delimited audit hash framing, sorted `subject_ids`, `audit_heads` monotonic head tracking, off-host HMAC audit anchor v2 (`audit-anchor`), best-effort audit mirror (`auditMirror`), backup manifest HMAC-v2 (`circula-backup-v2\n`), SEC-028 synthetic plaintext opt-in, and `CIRCBK1` encrypted backup container (`aes-256-gcm-chunked-v1`).
> 2. **External Signed Checkpoint Interface (Section 6):** Single-scope asymmetric Ed25519 checkpoint wire format `circula.checkpoint.v1\n` (implemented normatively in the Rust SDK `circula-crypto` / `circula-wasm`; **not yet wired in Go** `cmd/circula`), plus a separate reserved tag `circula.checkpoint.bundle.v1\n` for any future multi-scope aggregated witness bundle.
> 3. **Approved 2026-12-16 Owner Directions Not Yet Built (Section 7):** 2-of-3 recovery authorization, automatic 60-minute backups, monthly recovery drills and 30/90/365-day abuse-signal retention classes.

---

## 1. Audit Event Data Model and Scopes

### 1.1 Scopes (`network_id`)

Circula maintains strictly independent, append-only, hash-chained audit logs per **scope**:
- **Network scope:** `network_id` is the 36-character UUIDv7 string of the network. Records all financial, membership, governance, dispute, policy, and administrative events for that network.
- **Platform scope:** `network_id` is the empty string `""`. Records pre-membership and platform-wide events (`person.registered`, `person.register_duplicate`, `person.password_changed`, `person.recovered`, `person.password_reset`, `person.login_unlocked`, `setup.secret_used`, `setup.secret_reset`, `sessions.revoked`, platform-side `admin_recovery.*` and `break_glass.*` events).

Every scope starts at `seq = 1` with `prev_hash = ""` and increments strictly by `+1` with no gaps (`UNIQUE (network_id, seq)`).

### 1.2 Audit Event Fields (`domain.AuditEvent`)

| # | Field | Type | Constraints / Semantics |
|---|---|---|---|
| 1 | `ID` | `string` | UUIDv7 identifier (36 chars) |
| 2 | `NetworkID` | `string` | `""` for platform scope, or network UUIDv7 |
| 3 | `Seq` | `int64` | Strictly monotonic sequence starting at `1` per `NetworkID` |
| 4 | `OccurredAt` | `int64` (UTC Unix ms) | Server clock instant truncated to UTC milliseconds (`OccurredAt.UnixMilli()`) |
| 5 | `ActorType` | `string` | One of: `member`, `network_administrator`, `dispute_reviewer`, `platform_operator`, `system`, `person` |
| 6 | `ActorID` | `string` | Member ID (network scope), Person ID (platform scope), operator label, or `""` (system) |
| 7 | `Action` | `string` | Dot-separated stable verb (e.g., `transaction.completed`, `policy.changed`, `ledger.verified`, `member.anonymised`, `database.restored`) |
| 8 | `TargetType` | `string` | Entity type (`transaction`, `member`, `account`, `dispute`, `network`, `person`, `policy`, `invitation`, `listing`, `token`, `export`, `report`, `activity_signal`, etc.) |
| 9 | `TargetID` | `string` | Target entity identifier |
| 10 | `RequestID` | `string` | Request correlation ID (or `""` for background jobs) |
| 11 | `IdemRef` | `string` | Non-reversible key reference: lowercase hex of first 8 bytes (16 hex chars) of `SHA-256(idempotency_key)`, or `""` when no idempotency key applies |
| 12 | `SummaryBefore` | `string` | Compact canonical JSON object (`encoding/json` sorted keys, no extra whitespace) of minimal non-PII prior fields, or `""` if empty |
| 13 | `SummaryAfter` | `string` | Compact canonical JSON object of minimal non-PII resulting fields, or `""` if empty |
| 14 | `Reason` | `string` | Administrative/governance reason string (`""` if absent). MUST NOT contain passwords, tokens, or personal data of erased subjects (`SEC-018`) |
| 15 | `SubjectIDs` | `[]string` | Member IDs whom the event concerns (stored in `audit_subjects`, used for member-scoped audit visibility `FR-082`). Deduplicated and sorted in ASCII lexicographical order before hashing |
| 16 | `PrevHash` | `string` | `""` for `Seq == 1`, otherwise the exact 64-char lowercase hex `Hash` of `Seq - 1` in the same scope |
| 17 | `Hash` | `string` | 64-char lowercase hex SHA-256 chain digest computed per Section 2 |

**Privacy & Immutability Rule (`DAT 7.3`, `SEC-018`, `SEC-019`):** Audit rows are NEVER modified or deleted, even during member erasure (`member.anonymised`). Therefore `SummaryBefore`, `SummaryAfter`, and `Reason` MUST NEVER embed passwords, session/API tokens, MFA seeds, recovery codes, or personal contact details.

---

## 2. Canonical Audit Event Hash Framing (`AuditHash`)

Matching `internal/integrity/check.go` (blob `a4496a9882ab43847dbc59a4d499f6a7b3dcd2ff`, lines 145–154) byte-for-byte:

### 2.1 Exact Byte Layout

1. Copy `e.SubjectIDs` into a new slice and sort it in ascending UTF-8 / ASCII byte order (`sort.Strings`). Join the elements with ASCII comma `0x2C` (`","`), producing `subjects_joined` (`""` if empty).
   - Note: `service.emit` deduplicates and drops empty strings via `dedupe()` before calling `AuditHash`; independent verifiers read `audit_subjects` ordered by `member_id` (primary key `(audit_id, member_id)` prevents duplicates) and still sort before joining.
2. Encode the **16 fields** below as UTF-8 bytes, separated by single ASCII Unit Separator bytes **`0x1F`** (`\x1f`), with **NO leading and NO trailing `0x1F`**:

| Field Index | Value Encoding |
|---|---|
| 0 | `e.PrevHash` (raw UTF-8; `""` for genesis `Seq == 1`) |
| 1 | `e.ID` (raw UTF-8) |
| 2 | `e.NetworkID` (raw UTF-8; `""` for platform scope) |
| 3 | Base-10 signed decimal ASCII of `e.Seq` (e.g., `"1"`) |
| 4 | Base-10 signed decimal ASCII of `e.OccurredAt.UnixMilli()` (UTC Unix milliseconds) |
| 5 | `string(e.ActorType)` (raw UTF-8) |
| 6 | `e.ActorID` (raw UTF-8) |
| 7 | `e.Action` (raw UTF-8) |
| 8 | `e.TargetType` (raw UTF-8) |
| 9 | `e.TargetID` (raw UTF-8) |
| 10 | `e.RequestID` (raw UTF-8) |
| 11 | `e.IdemRef` (raw UTF-8) |
| 12 | `e.SummaryBefore` (raw UTF-8) |
| 13 | `e.SummaryAfter` (raw UTF-8) |
| 14 | `e.Reason` (raw UTF-8) |
| 15 | `subjects_joined` (`strings.Join(sorted(e.SubjectIDs), ",")`) |

3. Compute `digest = SHA-256(frame)` and encode as 64 lowercase hexadecimal ASCII characters (`[0-9a-f]{64}`).

### 2.2 Framing Constraints and Security Properties

- **Delimiter Prohibition:** Because v1 `AuditHash` uses `0x1F` as an unescaped separator without length prefixing, producers MUST ensure no string field contains raw byte `0x1F`, and `SubjectIDs` MUST NOT contain `','` (`0x2C`, satisfied by UUIDv7). Control-character validation at input boundaries prevents injection; any future v2 audit framing SHOULD adopt explicit length-prefixed canonical framing (as used in `econ.input.v2`).
- **Cryptographic Scope (`DEC-044`):** `AuditHash` is an **unkeyed** SHA-256 chain. It detects accidental corruption, silent row modification, or partial deletion without recomputing subsequent hashes. It does **NOT** by itself stop an adversary with direct read-write access to the database file from rewriting the entire chain and `audit_heads`; defeating full-file rewrite requires off-host anchoring (Section 4) or externally signed witness checkpoints (Section 6).

### 2.3 Verified Byte-Exact Conformance Vector

- Input fields:
  - `PrevHash`: `""`
  - `ID`: `"01950000-0000-7000-8000-000000000001"`
  - `NetworkID`: `"01950000-0000-7000-8000-000000000010"`
  - `Seq`: `1`
  - `OccurredAt`: `1765843200000` (`2025-12-16T00:00:00.000Z`)
  - `ActorType`: `"member"`
  - `ActorID`: `"01950000-0000-7000-8000-000000000101"`
  - `Action`: `"transaction.completed"`
  - `TargetType`: `"transaction"`
  - `TargetID`: `"01950000-0000-7000-8000-000000000201"`
  - `RequestID`: `"req-00000001"`
  - `IdemRef`: `"c684dd39a241cdbb"` (`hex(SHA-256("idem-key-001")[:8])`)
  - `SummaryBefore`: `'{"status":"proposed"}'`
  - `SummaryAfter`: `'{"amount":1000,"ledger_seq":1,"status":"completed"}'`
  - `Reason`: `""`
  - `SubjectIDs` (unsorted input): `["01950000-0000-7000-8000-000000000102", "01950000-0000-7000-8000-000000000101"]` -> sorted joined: `"01950000-0000-7000-8000-000000000101,01950000-0000-7000-8000-000000000102"`
- Expected `AuditHash` (SHA-256 lowercase hex):
  `34ce8d98fb38b81d527b745794a56576be2eaf77b4e23ce93961b1329117ce2c`

---

## 3. Chain Verification and `audit_heads` Truncation/Rollback Detection

### 3.1 Append-Only Database Guards (`0001_init.sql`, `0002_hardening.sql`)

In the reference SQLite store:
- `audit_events` and `audit_subjects` carry `BEFORE UPDATE` and `BEFORE DELETE` triggers calling `RAISE(ABORT, ...)`.
- `audit_heads(network_id TEXT PRIMARY KEY, seq INTEGER NOT NULL, hash TEXT NOT NULL)` records the newest `(seq, hash)` per scope in the **same atomic write unit** as `InsertAudit`:
  ```sql
  INSERT INTO audit_heads(network_id, seq, hash) VALUES (?, ?, ?)
  ON CONFLICT(network_id) DO UPDATE SET seq = excluded.seq, hash = excluded.hash
  ```
- `audit_heads` enforces two monotonic triggers:
  - `audit_heads_no_delete`: `BEFORE DELETE` -> `RAISE(ABORT, 'audit_heads are never deleted')`.
  - `audit_heads_only_advance`: `BEFORE UPDATE` `WHEN NEW.network_id <> OLD.network_id OR NEW.seq <= OLD.seq` -> `RAISE(ABORT, 'audit head can only advance')`.
- Every connection opens with `PRAGMA recursive_triggers(1)` so `INSERT OR REPLACE` cannot silently bypass `BEFORE DELETE` triggers on append-only tables or `audit_heads`.

### 3.2 Chain Verification Algorithm (`integrity.CheckAudit`)

Executed read-only (`Store.View`, `PRAGMA query_only=ON`) for a single scope `netID` (`""` for platform, UUIDv7 for network):

1. Initialize `after = 0`, `prev = ""`, `count = 0`.
2. Page through `ListAudit(netID, {AfterSeq: after, Limit: 500})` ordered strictly by `seq ASC`, with `SubjectIDs` attached.
3. For each event `e`:
   - Increment `count`.
   - Evaluate mutually exclusive checks (matching `switch` in `checkAudit`):
     - If `e.Seq != after + 1`: record finding `"audit sequence gap before <e.Seq>"`.
     - Else if `e.PrevHash != prev`: record finding `"audit event <e.Seq> breaks the hash chain"`.
     - Else if `AuditHash(e) != e.Hash`: record finding `"audit event <e.Seq> content does not match its hash"`.
   - Set `after = e.Seq`, `prev = e.Hash`.
4. Unless `LegacyAuditWithoutHead == true`, read `(hs, hh, found) = AuditHead(netID)`:
   - If `!found && after > 0`: record finding `"audit head record missing (chain ends at <after>)"`.
   - Else if `found && hs <= 0`: record finding `"recorded audit head has invalid sequence <hs>"`.
   - Else if `found && (hs != after || hh != prev)`: record finding `"audit chain ends at event <after> but the recorded head is <hs>: events were removed or the head was altered"`.
5. An empty scope (`after == 0`) with `!found` is valid.

---

## 4. Off-Host Audit Anchors (v2) and Best-Effort Audit Mirror

### 4.1 Off-Host Audit Anchor (`cmd/circula/auditanchor.go`, RB-010)

Because `audit_events` and `audit_heads` reside in the same database file, `circula audit-anchor write <path>` produces a small JSON checkpoint file intended to be copied off-host (and automatically written as `<backup>.anchor.json` beside scheduled backups when `audit-anchor-with-backups=true`).

- **Database Identity (`db_id`):**
  Query `SELECT id FROM audit_events ORDER BY occurred_at, network_id, seq LIMIT 1`.
  - If no audit event exists: `db_id = ""`.
  - Otherwise: `db_id = hex(SHA-256("circula-db-id:" || first_id)[:8])` (16 lowercase hex chars).
- **Anchor v2 JSON Schema (`version: 2`):**
  ```json
  {
    "version": 2,
    "created_at": "2026-12-16T12:00:00Z",
    "db_id": "0123456789abcdef",
    "networks": [
      {"network_id": "<uuid>", "slug": "<slug>", "seq": 42, "hash": "<64-hex>"}
    ],
    "platform": {"seq": 10, "hash": "<64-hex>"},
    "mac": "<64-hex>"
  }
  ```
  - `networks` is ordered by `network_id ASC` (`ORDER BY n.id`).
  - `platform` is REQUIRED in v2 (explicit empty scope encoded as `{"seq":0,"hash":""}`) and MUST be omitted in legacy v1.
  - Non-empty v2 checkpoints (`platform.seq > 0` or any `network.seq > 0`) MUST have non-empty `db_id`.
- **HMAC Authentication (`anchorMAC`):**
  When `audit-anchor-key` (`audit-anchor-key-file` / `CIRCULA_AUDIT_ANCHOR_KEY`) is configured:
  1. Set `a.MAC = ""` (omitted via `omitempty`).
  2. Serialize compact JSON in exact Go struct field order: `version`, `created_at`, `db_id`, `networks`, optional `platform`.
  3. Compute lowercase hex `HMAC-SHA256(key, json_bytes)`.
  4. Verify in constant time (`hmac.Equal`). If a key is configured and `mac` is missing or mismatches, verification MUST fail.
- **Verification Semantics (`verifyAnchor`):**
  1. Strict JSON decoding (`DisallowUnknownFields`, no trailing tokens).
  2. Validate version (`1` or `2`), checkpoint validity (`seq == 0 && hash == ""` OR `seq > 0 && valid_64_hex(hash)`), no duplicate `network_id`, and MAC policy.
  3. Verify live `anchorDBID(db) == a.DBID` (except empty v2 anchor with `a.DBID == ""`).
  4. For every anchored network and for `platform` (if `seq > 0`): query `SELECT hash FROM audit_events WHERE network_id = ? AND seq = ?`. Missing row detects tail truncation or scope deletion; differing hash detects historical rewrite at or before `seq`. Legitimate post-anchor growth (`live_max_seq > anchored_seq` with identical hash at `anchored_seq`) passes.

### 4.2 Best-Effort Audit Mirror (`cmd/circula/auditmirror.go`, RB-012)

Post-commit bounded FIFO (`256` records, max `16 KiB` per record) writing newline-delimited JSON metadata lines containing ONLY: `network_id`, `seq`, `id`, `occurred_at` (RFC 3339 nano UTC), `actor_type`, `actor_id`, `action`, `target_type`, `target_id`, `request_id`, `prev_hash`, `hash`.
- **Intentional Privacy Exclusion:** `summary_before`, `summary_after`, `reason`, and `subject_ids` are deliberately excluded so `SEC-018` personal-data erasure is not defeated by an append-only external mirror.
- **Best-Effort Semantics:** Queue overflow, oversize, I/O failure, or shutdown drain timeout (`2s`) drops lines and increments observability counters; it never blocks or rolls back the committed SQLite transaction.

---

## 5. Backup Integrity, Encryption, and Manifest HMAC-v2

### 5.1 Backup Manifest Schema (`cmd/circula/snapshot.go`, `format: 1`)

Every backup file (`circula-<YYYYMMDDTHHMMSS.nnnnnnnnnZ>.db.enc` or synthetic `.db`) is accompanied by `<backup>.manifest.json`:

| Field Order | JSON Key | Type | `omitempty`? | Description |
|---|---|---|---|---|
| 1 | `format` | `int` | No | Always `1` |
| 2 | `created_at` | `string` (RFC 3339 UTC) | No | Snapshot timestamp (truncated to seconds on write; subsecond preserved on verify) |
| 3 | `reason` | `string` | No | Snapshot trigger (`scheduled`, `manual`, `pre-migration`, etc.) |
| 4 | `app_version` | `string` | No | Binary version string |
| 5 | `schema_version` | `int` | No | Applied SQLite migration number (e.g. `34`) |
| 6 | `file` | `string` | **No** | Basename of backup file. **Cleared to `""` (serialized as `"file":""`) before computing HMAC-v2!** |
| 7 | `bytes` | `int64` | No | Byte length of the on-disk backup file (ciphertext if encrypted) |
| 8 | `sha256` | `string` | No | 64-char lowercase hex SHA-256 of on-disk backup file |
| 9 | `integrity_check` | `string` | No | SQLite `PRAGMA integrity_check` result (`"ok"`) |
| 10 | `ledger_verification` | `object` (`LedgerSummary`) | No | Fields in order: `status` (`ok`\|`failed`\|`not-run`), `networks` (`int`), `failing_networks` (`int`), `reason` (`string`, omitempty), `platform_audit` (`string`, omitempty), `historical_limit_coverage` (`object`, omitempty: `status`, `checked_debits`, `system_debits`, `legacy_unverified_debits`, `unverifiable_debits`) |
| 11 | `encrypted` | `bool` | No | `true` for encrypted `CIRCBK1` container, `false` for plaintext |
| 12 | `cipher` | `string` | Yes | `"aes-256-gcm-chunked-v1"` when encrypted |
| 13 | `plaintext_bytes` | `int64` | Yes | Unencrypted SQLite snapshot byte size when encrypted |
| 14 | `plaintext_sha256` | `string` | Yes | 64-char lowercase hex SHA-256 of verified plaintext snapshot when encrypted |
| 15 | `hmac_version` | `int` | Yes | `2` for HMAC-v2; omitted (`0`) for legacy v1 |
| 16 | `hmac_sha256` | `string` | Yes | 64-char lowercase hex HMAC-SHA-256. **Cleared to `""` (omitted) before computing HMAC-v2!** |
| 17 | `plaintext` | `bool` | Yes | `true` when written unencrypted under SEC-028 synthetic opt-in (omitted when `false`) |
| 18 | `purpose` | `string` | Yes | `"synthetic-dev-test"` when `plaintext == true` (omitted otherwise) |
| 19 | `backup_seq` | `int64` | Yes | Nonnegative sequence. Omit zero to preserve historical manifest bytes. HMAC-v2 authenticates this field when present. |

### 5.2 Manifest HMAC-v2 Canonical Framing (`circula-backup-v2\n`)

Matching `manifestMAC` in `cmd/circula/snapshot.go` (lines 103–128) byte-for-byte:

1. **HMAC-v2 (`m.HMACVersion == 2`):**
   - Clone `m` as `payload`.
   - Set `payload.HMAC = ""` (omitted from JSON due to `omitempty`).
   - Set `payload.File = ""` (**included** in JSON as `"file":""` because `file` has NO `omitempty` tag — this allows renaming a backup file without invalidating its signature).
   - Normalize `payload.CreatedAt = payload.CreatedAt.UTC()` (Go `time.Time` marshals as RFC 3339 nano UTC without trailing fractional zeros, e.g., `"2026-12-16T12:00:00Z"`).
   - Marshal `payload` as compact UTF-8 JSON preserving exact Go struct field order (table above) and `omitempty` rules (no spaces, HTML-escaped `<`, `>`, `&` per Go `encoding/json` default).
   - Compute:
     ```text
     tag = lowercase_hex(HMAC-SHA256(key, "circula-backup-v2\n" || json_bytes))
     ```
2. **Legacy HMAC-v1 (`m.HMACVersion == 0`, verification-only for historical backups):**
   - Base lines:
     ```text
     circula-backup-v1\nformat=<Format>\ncreated=<CreatedAt.UTC.RFC3339>\nschema=<SchemaVersion>\nbytes=<Bytes>\nsha256=<SHA256>\n
     ```
   - If `m.Encrypted == true`, append:
     ```text
     encrypted=true\ncipher=<Cipher>\nplain_bytes=<PlaintextBytes>\nplain_sha256=<PlaintextSHA256>\n
     ```
   - Compute lowercase hex `HMAC-SHA256(key, lines)`.
   - Domain separation (`circula-backup-v2\n` vs `circula-backup-v1\n`) ensures stripping `hmac_version` from a v2 manifest cannot validate as v1.
3. **Any `hmac_version` other than `0` or `2`** MUST be rejected (`unsupported manifest HMAC version`).
4. **Verification Policy (`checkManifestAuth`):**
   - If `backup-key` is configured (`len(key) > 0`): missing `hmac_sha256` MUST be refused; decoded tag bytes MUST match computed HMAC bytes via constant-time `hmac.Equal`.
   - If `backup-key` is empty: returns `(authenticated = false, err = nil)`; caller MUST warn that the backup is unauthenticated.

**Verified HMAC-v2 Conformance Vector:**
- `key` = UTF-8 bytes `"test-backup-signing-key-32-bytes"`
- Canonical JSON payload (`644` bytes):
  `{"format":1,"created_at":"2026-12-16T12:00:00Z","reason":"scheduled","app_version":"0.1.0","schema_version":34,"file":"","bytes":4096,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","integrity_check":"ok","ledger_verification":{"status":"ok","networks":1,"failing_networks":0,"platform_audit":"ok","historical_limit_coverage":{"status":"complete","checked_debits":2,"system_debits":0,"legacy_unverified_debits":0,"unverifiable_debits":0}},"encrypted":true,"cipher":"aes-256-gcm-chunked-v1","plaintext_bytes":4000,"plaintext_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","hmac_version":2}`
- Expected `hmac_sha256`:
  `31e92b1c3f718ff20e180a07eec06044441280c156a3717b5d9c0c665e192f5c`

### 5.3 Plaintext Backup Refusal Policy (`SEC-028`, Owner Direction 2026-12-16)

- Backups MUST be encrypted by default (`backup-require-encryption=true`).
- If `backup-encryption-key` is absent, `snapshotWith` MUST refuse unless BOTH `backup-require-encryption=false` AND `backup-allow-plaintext-synthetic=true` are explicitly configured, in which case the manifest MUST record `"plaintext": true, "purpose": "synthetic-dev-test"`.
- Restoring an unencrypted legacy backup while `backup-encryption-key` is configured MUST be refused unless `-allow-plaintext-legacy-restore` is passed, and that opt-in MUST be recorded in the restore audit trail.

### 5.4 Encrypted Backup Container Format (`CIRCBK1`, `cmd/circula/backupcrypt.go`)

- **Cipher identifier:** `"aes-256-gcm-chunked-v1"`
- **36-Byte Header:**
  `magic ("CIRCBK1", 7 bytes) || kdf (1 byte) || chunk_size (uint32 big-endian, default 65536, max 16777216) || salt (16 random bytes) || nonce_prefix (8 random bytes)`
- **Key Classification & Derivation:**
  - Trim whitespace from secret; reject empty/blank secret.
  - If secret decodes under standard/raw/URL base64 to **exactly 32 bytes**: `kdf = 1` -> `HKDF-SHA256(ikm = 32-byte key, salt = header.salt, info = "circula backup encryption v1", len = 32)`.
  - Otherwise (passphrase): `kdf = 2` -> `Argon2id(password = trimmed_utf8, salt = header.salt, time = 3, memory = 65536 KiB, threads = 4, keyLen = 32)` gated through the process `passwordwork` limiter.
- **Chunk Framing (`idx = 0, 1, ..., N-1`, `uint32`, fails before `0xFFFFFFFF`):**
  - Every non-final chunk contains exactly `chunk_size` plaintext bytes (`final = 0`); final chunk contains `0..chunk_size` plaintext bytes (`final = 1`).
  - `nonce (12 bytes) = nonce_prefix (8 bytes) || big_endian_uint32(idx)`
  - `AAD (45 bytes) = header (36 bytes) || big_endian_uint64(idx) || final_byte (0x00 or 0x01)`
  - `ciphertext = AES-256-GCM.Seal(key, nonce, plaintext_chunk, AAD)` (includes 16-byte GCM tag).
  - Sticky write error guard: once a chunk write fails, the writer refuses further writes/close so a chunk index is NEVER re-sealed with a different AAD under the same nonce.
  - Decryption MUST reject missing final chunk (truncation), trailing bytes after final chunk (appended/reordered chunks), wrong KDF kind, or tag verification failure.

---

### 5.5 Signed backup rollback anchor

This section recovers the Go implementation at `3cd1b8867f91a1ccd04c6de137f24cd919dac09b` in `cmd/circula/backup_rollback.go` and `snapshot.go`. It supplements the earlier baseline. The operator holds a symmetric signing key. Section 6 defines a separate external witness mechanism.

1. A signed `circula-rollback-anchor.json` contains, in order, `version` (1), `backup_seq` (positive signed 64-bit integer), `created_at` (RFC 3339 timestamp with up to nanosecond precision), `schema_version` (nonnegative integer), `backup_sha256` (on-disk backup digest) and `hmac_sha256`. Limit the file to 65,536 bytes. Refuse symlinks, non-regular files, unknown fields and trailing data.
2. Authenticate the UTF-8 bytes of `circula-rollback-anchor-v1` followed by a single LF and the compact JSON object in that field order with the MAC field omitted. Use the backup signing key and HMAC-SHA-256. The timestamp string is signed as recorded. Compare instants in UTC.
3. Verify the manifest and backup independently. Verify the authenticated on-disk size and digest, then authenticate every encrypted chunk including the final marker and verify the decrypted length and digest. Legacy manifest v1 does not bind a sequence. Never infer authenticated freshness from an unsigned sequence.
4. Check each applicable anchor in the configured backup directory and beside the candidate. Deduplicate identical paths. At equal sequence, any change in digest, schema version or creation instant is equivocation and MUST fail even with a rollback override. By default, reject a lower sequence or earlier instant. An explicit operator override can allow those two regressions only after the other checks pass.
5. Without a trusted prior anchor, integrity checks alone cannot establish freshness. Restoring both an old anchor and its matching snapshot defeats local history comparison. Preserve an independent trusted copy. Database integrity and ledger reconciliation remain required for restore.

The paired fixtures in `sdk/rust/crates/circula-crypto/tests/rollback-{anchor,manifest}.json` exercise these comparisons in `cmd/circula/rust_rollback_parity_test.go`.

## 6. External Signed Checkpoint Interface: `circula.checkpoint.v1` *(Normative SDK Wire Format; Not Yet Wired in Go Runtime)*

> [!NOTE]
> **Status:** The single-scope `circula.checkpoint.v1` wire format, strict Ed25519 verification, M-of-N threshold quorum verification, and monotonic rollback/equivocation rules below are implemented normatively in `sdk/rust/crates/circula-crypto/src/checkpoint.rs` (and exposed in `circula-wasm`), satisfying the 2026-12-16 owner direction for **signed rollback detection** and eliminating the symmetric-key limitation of `audit-anchor` v2. Go runtime (`cmd/circula`) integration remains pending. Any future multi-scope aggregated witness bundle MUST use the separate domain tag `circula.checkpoint.bundle.v1\n` (Section 6.5).

### 6.1 Objective

Unlike `audit-anchor` v2 (which relies on a symmetric HMAC key shared between writer and verifier), `circula.checkpoint.v1` separates **signing** (external witness or offline hardware/KMS key) from **verification** (any member, auditor, or offline SDK client holding the pinned public key(s)), providing publicly verifiable detection of:
1. Full-database or per-network rollback to an earlier snapshot (`audit_seq`, `ledger_seq`, or `backup_seq` regression),
2. Silent audit-tail truncation or history rewrite, and
3. Split-view equivocation (two conflicting `audit_hash` digests attested at the same `(network_id, audit_seq)`).

### 6.2 Canonical Single-Scope Checkpoint Payload (`CheckpointPayload`)

```json
{
  "network_id": "01950000-0000-7000-8000-000000000010",
  "audit_seq": 42,
  "audit_hash": "<64-hex>",
  "ledger_seq": 17,
  "backup_seq": 12,
  "created_at_ms": 1765886400000
}
```

| Field | Type | Semantics / Invariants |
|---|---|---|
| `network_id` | `string` | Network UUIDv7, or `""` for platform-level scope |
| `audit_seq` | `int64` | Audit chain head sequence number (`>= 0`) |
| `audit_hash` | `string` | Audit chain head hash (`""` iff `audit_seq == 0`; non-empty 64-char lowercase hex when `audit_seq > 0`) |
| `ledger_seq` | `int64` | Ledger sequence number (`>= 0`; `0` for platform scope) |
| `backup_seq` | `int64` | Monotonic backup / checkpoint sequence number (`>= 0`) |
| `created_at_ms` | `int64` | Wall-clock creation timestamp in Unix milliseconds (informational; sequence numbers govern monotonicity to tolerate minor clock skew) |

**Canonical Binary Signing Preimage (`canonical_checkpoint_bytes`):**
Matching `sdk/rust/crates/circula-crypto/src/checkpoint.rs` byte-for-byte, avoiding JSON serializer drift across languages:
1. Raw domain separation prefix (22 raw UTF-8 bytes, **NOT** length-prefixed):
   `CHECKPOINT_DOMAIN_V1 = "circula.checkpoint.v1\n"`
2. Concatenated length-prefixed variable fields and fixed 8-byte big-endian signed integers:
   ```text
   canonical_checkpoint_bytes(payload) =
       "circula.checkpoint.v1\n"
     || U64_BE(len(network_id)) || UTF8(network_id)
     || I64_BE(audit_seq)
     || U64_BE(len(audit_hash)) || UTF8(audit_hash)
     || I64_BE(ledger_seq)
     || I64_BE(backup_seq)
     || I64_BE(created_at_ms)
   ```
   Where `U64_BE(n)` is the 8-byte big-endian unsigned byte length and `I64_BE(x)` is the 8-byte big-endian two's-complement signed 64-bit integer.

### 6.3 Envelopes, Strict Ed25519 Verification, and M-of-N Threshold Quorums

**Single-Signer Envelope (`SignedCheckpoint`):**
```json
{
  "payload": {
    "network_id": "01950000-0000-7000-8000-000000000010",
    "audit_seq": 42,
    "audit_hash": "<64-hex>",
    "ledger_seq": 17,
    "backup_seq": 12,
    "created_at_ms": 1765886400000
  },
  "signer_id": "witness-example-01",
  "signature_hex": "<128-hex 64-byte Ed25519 signature over canonical_checkpoint_bytes>"
}
```

**Multi-Signer Threshold Quorum Envelope (`QuorumCheckpoint`):**
```json
{
  "payload": { "...CheckpointPayload..." },
  "attestations": [
    {
      "signer_id": "witness-example-01",
      "signature_hex": "<128-hex 64-byte Ed25519 signature>"
    },
    {
      "signer_id": "witness-example-02",
      "signature_hex": "<128-hex 64-byte Ed25519 signature>"
    }
  ]
}
```

- **Approved Signature Primitive:** Pure `Ed25519` (RFC 8032) over `canonical_checkpoint_bytes(payload)`, encoded as 128-character hexadecimal (`signature_hex`, 64 raw signature bytes).
- **Strict Canonical Public Key Validation (`Ed25519PublicKey::from_bytes`):** Verifiers MUST reject any 32-byte public key that:
  1. fails Edwards curve decompression,
  2. is a weak / small-order torsion point (`is_weak()`), or
  3. uses a non-canonical RFC 8032 encoding with `y >= 2^255 - 19` (enforced by re-compressing the decoded Edwards point and requiring byte-for-byte equality with the input 32 bytes, preventing `y + p` public-key aliasing).
- **Strict Signature Verification (`verify_strict`):** Verifiers MUST enforce strict RFC 8032 / ZIP-215-hardened verification rejecting malleable signatures (`S >= L`) and small-order `R` components.
- **M-of-N Threshold Quorum Policy (`Ed25519QuorumVerifier` / `verify_quorum_checkpoint`):**
  - Trusted quorum configuration requires non-empty unique `signer_id` values, strictly distinct canonical Ed25519 public keys across all trusted signers (rejecting key aliasing under multiple `signer_id`s), and threshold `1 <= M <= N`.
  - Verification MUST reject duplicate `signer_id` entries in `attestations`, unknown signers, ANY invalid attestation signature (no silent skipping of forged signatures even when `M` other signatures pass), and fewer than `M` verified unique attestations.

### 6.4 Monotonic Progression, Rollback & Equivocation Verification

Given a verified previous checkpoint `C_prev`, candidate checkpoint `C_new` (single-signer `SignedCheckpoint` or M-of-N `QuorumCheckpoint`), and optional read-only database snapshot `DB`:
1. **Cryptographic Authentication First:** Verify signatures (or M-of-N threshold quorums) on BOTH `C_prev` and `C_new` before trusting any payload fields.
2. **Payload Invariants:** For both `C_prev.payload` and `C_new.payload`:
   - Assert `audit_seq >= 0`, `ledger_seq >= 0`, `backup_seq >= 0`.
   - Assert `(audit_seq == 0) == audit_hash.is_empty()`.
3. **Monotonicity & Non-Equivocation (`verify_monotonic_progression`):**
   - Assert `C_new.network_id == C_prev.network_id`.
   - Assert `C_new.audit_seq >= C_prev.audit_seq`, `C_new.ledger_seq >= C_prev.ledger_seq`, and `C_new.backup_seq >= C_prev.backup_seq`.
   - If `C_new.audit_seq == C_prev.audit_seq`, assert `C_new.audit_hash == C_prev.audit_hash` using constant-time byte comparison (`ct_eq_slices`); otherwise raise an **equivocation alert**.
   - `created_at_ms` is informational and does not trigger false rollback alerts on minor wall-clock skew.
4. **Live Database Cross-Check (when verifying a `DB` snapshot):**
   - Run full `CheckLedger` / `CheckAudit` for `C_new.network_id` (`LED-1..7` + `audit_heads`).
   - If `C_new.audit_seq > 0`: confirm `DB` contains `(network_id, audit_seq)` with exact matching `audit_hash`, live audit head `>= C_new.audit_seq`, and live `network.ledger_seq >= C_new.ledger_seq`.

### 6.5 Future Proposed Extension: Multi-Scope Aggregated Witness Bundle (`circula.checkpoint.bundle.v1\n`)

If a future milestone requires a single witness signature covering an entire multi-tenant SQLite database (`db_id`, `checkpoint_seq`, `prev_checkpoint_hash`, and an ascending-`scope_id`-sorted `scopes[]` array), that bundle format MUST use the distinct raw domain separation tag **`"circula.checkpoint.bundle.v1\n"`** so multi-scope bundles are cryptographically domain-separated from single-scope `"circula.checkpoint.v1\n"` checkpoints and cannot be cross-replayed. Multi-scope witness bundles are **not yet implemented** in either Go or Rust.

---

## 7. Status Summary & Open 2026-12-16 Directions

| Mechanism | Status | Notes / Open Owner Decisions |
|---|---|---|
| `AuditHash` (`\x1f` SHA-256 chain) | **Implemented (Go & Rust SDK)** | `DEC-044` (owner confirmation pending on keyed vs unkeyed chain `DEC-015`). |
| `audit_heads` + monotonic triggers | **Implemented** | Enforced by migration `0002_hardening.sql` + `recursive_triggers(1)`. |
| `audit-anchor` v2 (HMAC-SHA256) | **Implemented** | Symmetric operator key; written beside scheduled backups when enabled. |
| `auditMirror` JSONL stream | **Implemented** | Best-effort metadata-only mirror; excludes PII summaries/reasons/subjects. |
| Backup Manifest HMAC-v2 + `CIRCBK1` | **Implemented (Go; Manifest v2 in Rust SDK)** | Includes SEC-028 plaintext refusal & synthetic opt-in (verified 2026-12-16). |
| `circula.checkpoint.v1` (single-scope Ed25519 + M-of-N quorum) | **Implemented in Rust SDK (`circula-crypto`, `circula-wasm`); Go runtime pending** | Normative single-scope wire format in Section 6.2–6.4. |
| `circula.checkpoint.bundle.v1` (multi-scope aggregated bundle) | **Proposed Extension (Not Yet Implemented)** | Distinct domain tag reserved in Section 6.5. |
| Signed backup rollback detection | Implemented in Go | Section 5.5 covers the symmetric backup anchor. |
| 2-of-3 recovery auth, 60-min backups, monthly drills | **Recorded Direction (2026-12-16)** | Not yet built in Go runtime (`docs/DECISIONS.md` Section 6). |
| SEC-026 abuse-signal 30/90/365d retention | **Recorded Direction (2026-12-16)** | Open semantics #5: data classes taking 30, 90, and 365 days not yet confirmed. |
