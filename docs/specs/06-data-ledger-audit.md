# 06 Data, Ledger and Audit Requirements

Status: Draft v0.1 · Owner/role: Ledger and data lead · Last updated: 2026-10-24
Scope: Conceptual data entities, identifiers, relationships, idempotency, append-only ledger entries, audit event contents and access, reconstructable balances, retention expectations, migration principles. No database vendor is prescribed beyond DEC-001 (embedded SQLite default behind a storage interface).
Dependencies: [00-conventions.md](00-conventions.md) (glossary, LED-1..LED-7, DEC-001); [03-domain-model.md](03-domain-model.md) (domain definitions and rules); [05-architecture.md](05-architecture.md) (ARC-004..ARC-006, ARC-011, ARC-015); [07-api-contract.md](07-api-contract.md) (Idempotency-Key header); [09-security-privacy.md](09-security-privacy.md) (personal data minimisation, access); [12-quality-test-plan.md](12-quality-test-plan.md).
Open questions: see section 11.

Ledger rules (LED-1..LED-7) are defined once in [00-conventions.md](00-conventions.md) section 4. This document states the data-level requirements that enforce them and does not restate them as separate rules.

Reconciliation provenance for 2026-10-24: see [RESUME-2026-10-24.md](../audit/RESUME-2026-10-24.md). DAT-049 through DAT-051 below are target requirements, not claims of implementation. [Refreshed 2026-11-16: that sentence is stale for DAT-049 and DAT-051, which the table below marks built; DAT-033 and DAT-035 are also built. Matrix rows D1, L16, W6.]

---





## Build status (as built)

Snapshot: HEAD `925f637` (branch claude/circula-build). Statuses were first read at `31b1015` and re-checked at `925f637` (see TRACEABILITY.md). **built** = behaviour exists in code; **partial** = exists with the gaps stated, or the required verification was not run; **not built**; **deferred** = out of MVP by this spec or a recorded decision. Code paths and test names: [TRACEABILITY.md](../TRACEABILITY.md). Open owner decisions and resolved questions: [DECISIONS.md](../DECISIONS.md). Status is implementation status, not a compliance claim; no release gate has been run.

Summary (recounted 2026-12-03, reconciled 2026-12-09): built 50 (one marked unreviewed), partial 1.

| ID | Priority | Status | Note |
|---|---|---|---|
| DAT-001 | P0 | built | Identifiers are UUIDv7 text; Source: `internal/service/service.go:uuidV7.New`; `internal/service/id_generation_test.go:TestDefaultIDGeneratorPersistsCanonicalUUIDv7` asserts canonical lowercase UUIDv7 text, version and variant for a person created with the production default generator and read from persistence. This citation is not an all-entity or release qualification result |
| DAT-002 | P0 | built | IDs from injected generator; Source: `internal/domain/types.go:IDGen`, `internal/service/service.go:Service.id`; `internal/service/id_generation_test.go:TestInjectedIDGeneratorReachesPersistedPerson` asserts that a substituted generator supplies the returned and persisted person ID. This citation is not an assertion about every identifier or a release qualification result |
| DAT-003 | P0 | built | IDs carry no personal data; Source: `internal/service/service.go:uuidV7.New`; generated IDs take no member/network input; privacy of identifiers still needs inspection. No execution result is implied |
| DAT-004 | P1 | built | Invitation and session tokens random and stored hashed; Evidence: `TestLoginSessionLifecycle`, `TestInvitations` assert distinct session secrets and hashed session/invitation storage; internal/public identifier identity and token entropy remain source-inspection items. No execution result is implied |
| DAT-005 | P0 | built | Composite foreign keys with network id |
| DAT-006 | P0 | built | Entry references one transaction and one account in same network |
| DAT-007 | P0 | built | Two entries, equal and opposite, for trade, adjustment, reversal |
| DAT-008 | P0 | built | Integer amounts with CHECK constraints |
| DAT-009 | P0 | built | Network sum checked by verify; Evidence: `TestRandomisedLedgerInvariants`, `TestVerifyDetectsBalanceCorruptionAndBalanceAt` (zero-sum checks and deliberate balance corruption). Citations are not execution results |
| DAT-010 | P0 | built | Triggers block update and delete on append-only tables |
| DAT-011 | P0 | built | Enforcement tested via raw SQL |
| DAT-012 | P1 | built | Reconciled with DEC-040 (cumulative reversal cap): reversal transactions reference the original transaction (`original_tx_id`), and several partial reversals are permitted provided their cumulative reversed total never exceeds the original transaction amount (`CHECK (reversed_total <= amount)` in `internal/store/migrations/0001_init.sql`; `TestPartialReversalCumulativeCap`; ledger check `ReversalMismatches`). A uniqueness constraint forcing at most one reversal per original is not used under accepted deviation DEC-040. |
| DAT-013 | P1 | built | Adjustment reason required; counter-account is system account; Evidence: `TestAdjustments` (nonempty reason, authorization and paired adjustment entries). Citations are not execution results |
| DAT-014 | P0 | built | Posting writes status, entries, balances, audit in one transaction |
| DAT-015 | P0 | built | Limit check under write gate before posting; Evidence: `TestParallelAcceptsNeverBreachCreditLimit`, `TestAcceptRechecksLimit` (concurrent acceptance and current-limit recheck). Citations are not execution results |
| DAT-016 | P0 | built | ledger_seq per network; history ordered by it |
| DAT-017 | P0 | built | `TestRepositoryContractSQLite` and `TestRepositoryContractWrapped` run the `TimestampsAreUTCMillis` contract: a non-UTC timestamp with submillisecond precision is stored and read back equal to its UTC millisecond truncation, with the UTC location. This directly checks the repository conversion on a network creation timestamp; it is not an assertion over every timestamp column. Source citations only; no execution result is implied |
| DAT-018 | P0 | built | Available computed from balance, limit and proposed reservations; Evidence: `TestAvailableCreditTable`, `TestReservationAndRelease` (available-credit formula and reservation lifecycle). Citations are not execution results |
| DAT-019 | P0 | built | Cache changed only in posting; Evidence: `TestAcceptFaultInjectionLeavesNoTrace`, `TestReversalAndAdjustmentFaultInjectionLeavesNoTrace` (atomic cached balance rollback for posting failures; exclusive write ownership also needs static inspection). Citations are not execution results |
| DAT-020 | P0 | built | Verify checks per-account, per-transaction and network sums; Evidence: `TestVerifyDetectsBalanceCorruptionAndBalanceAt`, `TestVerifyDetectsTamperedEntry` (cache mismatch and tampered ledger detection). Citations are not execution results |
| DAT-021 | P1 | built | Sequence-based BalanceAt sums entries up to a sequence (service only); this is not a timestamp cutoff |
| DAT-022 | P0 | built | Reversal is new transaction; original unchanged |
| DAT-023 | P1 | built | Adjustment against system account with audit; Evidence: `TestAdjustments`, `TestAuditFailureRollsBackStateChange` (paired adjustment postings and atomic audit failure). Citations are not execution results |
| DAT-024 | P1 | partial | Status refresh 2026-12-03: reversals and adjustments that would breach the limit are refused (`TestReversalBlockedByLimit`, `TestAdjustments`); an upheld reversal waits in `posting_pending` until an administrator sets a time-limited limit override with a reason, then posts (`TestUpheldReversalBlockedThenOverride`). Remaining: there is no policy switch for a general administrative override, as the requirement's "unless the policy explicitly allows" clause implies. |
| DAT-025 | P0 | built | Idempotency record written in same unit; Evidence: `TestAcceptFaultInjectionLeavesNoTrace`, `TestIdempotentRetryReturnsOriginal` (posting failure rollback and exactly-once replay). Citations are not execution results |
| DAT-026 | P0 | built | Record key over network, person, operation and key; Evidence: `TestIdempotencyKeyRequiredAndScoped`, `TestIdempotentConcurrentPropose` (actor scope and concurrent duplicate proposal). Citations are not execution results |
| DAT-027 | P0 | built | Fingerprint of request; reuse refused |
| DAT-028 | P1 | built | Records expire after TTL (7 days) |
| DAT-029 | P0 | built | Audit in same unit as change; Evidence: `TestAppendOnlyThroughRawAccess`, `TestAuditFailureRollsBackStateChange` (append-only SQL triggers and atomic mutation/audit rollback). Citations are not execution results |
| DAT-030 | P1 | built | Per-network hash chain with head; unkeyed (DEC-044) |
| DAT-031 | P0 | built | Audit excludes secrets and tokens |
| DAT-032 | P1 | built | Audit export scope (FR-093) uses the ledger export format: `TestAuditExportUsesLedgerExportFormat` applies the same manifest, checksum, row-count, UTF-8 and CSV-dialect checks to the audit and ledger scopes in CSV and JSON, and checks the audit table encodes identically in the audit and full exports |
| DAT-033 | P0 | built | Member own-audit view in API (`GET /api/v1/audit-events`) and web (`my_audit.html`). Re-checked 2026-11-12 |
| DAT-034 | P0 | built | Admin audit read is itself audited |
| DAT-035 | P0 | built | Reviewer scope served by the same API route and web view (`h_audit_scoped.go`). Re-checked 2026-11-12; Evidence: `TestAuditVisibilityForMembers` (reviewer dispute-only audit visibility). Citations are not execution results |
| DAT-036 | P0 | built | No operator read path to audit; Evidence: `TestBreakGlassAuditRows`, `TestBreakGlassGrantAdminExpires` (audited temporary grants and expiry; absence of any alternate operator read path still needs inspection). Citations are not execution results |
| DAT-037 | P0 | built | CSV and JSON export with manifest and SHA-256 |
| DAT-038 | P0 | built | Ledger export includes transactions, status, accounts, entries, audit; Evidence: `TestLedgerExportCSV`, `TestFullExportJSON` (required exported tables and machine-readable data). Citations are not execution results |
| DAT-039 | P0 | built | Export manifest states ledger_seq of one snapshot; Evidence: `TestExportDuringConcurrentPostingsReconciles` (fixed-snapshot reconstruction while concurrent postings commit). Citations are not execution results |
| DAT-040 | P0 | built | Manifest checksums; `circula verify-export <zip|dir>` re-hashes and counts rows |
| DAT-041 | P1 | built | Versioned schema docs/api/export-schema.md and reference reader scripts/read-export.py |
| DAT-042 | P0 | built | Forward-only embedded migrations with recorded version |
| DAT-043 | P0 | built | Pre-migration backup before migration on non-empty database; Evidence: `TestPreMigrationSafeguardVerifiesBackup`, `TestPreMigrationSafeguardRefusesCorruptDatabase` (verified pre-migration backup and corrupt-database refusal). Citations are not execution results |
| DAT-044 | P0 | built | Post-migration verification gates serving; Evidence: `TestUpgradeFromMigration0001`, `TestQA026UpgradeWithFailedMigrationAndRollback` (upgrade verification and failed migration rollback). Citations are not execution results |
| DAT-045 | P1 | built | TestMigrationsExpandThenContract fails on DROP or RENAME unless the migration is a listed contract step |
| DAT-046 | P0 | built | Migrations do not change ledger rows (0002 backfills audit heads only) |
| DAT-047 | P0 | built | Golden v1 fixture, 10,000 transactions across 60 members, migrated to the current schema with the check passing (`internal/store/golden_migration_test.go`); no released schema exists yet, so v1 stands in. Re-checked 2026-11-12. Confirmed 2026-11-16 (matrix D1: golden v1 to v16 with 10,000 transactions) |
| DAT-048 | P1 | built | Each tagged release runs the 10,000-transaction schema-1 golden upgrade without the race detector in `.github/workflows/release.yml` and attaches `migration-timing.txt` to the release; `scripts/release-gate.sh` writes the same record to its evidence directory. Not yet exercised by a tagged release. Source refresh 2026-11-20: 162.441 seconds through schema 22 under race on one CPU. No downtime threshold is set (product decision). |
| DAT-049 | P0 | built | Scale stored atomically at creation and locked (`TestNetworkCreationStoresScaleAtomically`, `TestDecimalsLockedWhateverIsStored`, `TestDecimalsLockUnderConcurrentWrites`); legacy scale changes reported, not rewritten (`internal/service/decimals_legacy_test.go`). Re-checked 2026-11-12. Confirmed 2026-11-16 |
| DAT-050 | P1 | built (2026-10-28, unreviewed) | `entries.posted_at <= as_of` sum and high-water `ledger_seq` in one view transaction (`SumEntriesAsOf`, `Service.HistoricalBalance`); tests in `internal/service/histbal_test.go` |
| DAT-051 | P0 | built | `transactions.dispute_deadline_at` and `dispute_policy_version` set at completion; migration 0016 backfills from the version with the highest number among those with `effective_at <= completed_at`, else aborts (`dispute_deadline_backfill_needs_owner_mapping`) (2026-11-11) |

## 1. Principles

1. **Entries are facts; balances are views.** Ledger entries are the record. Cached balances are a performance copy that MUST always equal the sum of entries (LED-3).
2. **Corrections are new facts.** Nothing is edited or deleted in the ledger. A mistake is corrected by a reversal or an adjustment (LED-2).
3. **One atomic unit per state change.** The status change, its ledger entries, cached balance updates, status history and audit event commit together or not at all (LED-4, LED-6).
4. **Minimal personal data.** Store what the domain needs. Other personal data is held only where a documented purpose exists (09).
5. **Network scoping everywhere.** Every network-scoped row carries a network id (ARC-007).

## 2. Identifiers

| Rule | Requirement |
|---|---|
| DAT-001 · P0 | Primary identifiers for all entities MUST be UUIDv7 in canonical 36-character lowercase text form (RFC 9562). |
| DAT-002 · P0 | Identifiers MUST be generated by the domain layer through an injected generator (ARC-021), not by the database default, so tests are deterministic. |
| DAT-003 · P0 | Identifiers MUST NOT encode personal data, network names, or sequence values that reveal membership counts. |
| DAT-004 · P1 | Identifiers exposed in URLs and APIs MUST be the same as internal identifiers, so that the API does not require a second mapping; if a non-guessable public token is needed for an invitation or export link, it MUST be a separate random value of at least 128 bits. |

Rationale: UUIDv7 is time-ordered, which helps index locality, and is widely supported. Ledger order is not derived from ids (see DAT-016).

**Alternative recorded:** ULID text (26 characters, Crockford base32) is equivalent for these purposes. Choice: UUIDv7 (open question OQ-DAT-01 only if the owner prefers ULID).

## 3. Entities

Each entity is listed with its owning context and key attributes. Types are conceptual.

| Entity | Context | Key attributes (conceptual) | Scope |
|---|---|---|---|
| Network | Governance | id, name, slug, status (active, suspended, closing, closed), created_at, currency name, decimals, closure record | Platform-level record; contains no member data; decimals are selected with initial monetary settings at creation and immutable afterwards |
| NetworkPolicy (versioned) | Governance | network id, version, policy values (see 00 section 5), effective_at, changed_by, change reason | Append-only versions |
| Member | Membership | id, network id, person id (or member-only identity), display name, status (invited, pending_approval, active, suspended, departed), joined_at, departed_at, directory visibility | One per person per network |
| Person (identity) | Identity | id, sign-in identifier, credential material (hashed), recovery method, created_at | Global to the platform instance; not network data |
| Role assignment | Identity/governance | network id, member id, role (network_administrator, dispute_reviewer), granted_at, granted_by, revoked_at | Append-only with revocation timestamp |
| Account | Ledger | id, network id, member id (or system), credit_limit_minor (>= 0), cached_balance_minor, updated_at | One per member per network, plus one system account per network |
| Listing | Market | id, network id, member id, kind (offer, request), title, description, status (active, paused, removed), created_at, updated_at | Versioned via audit, not overwritten history |
| Transaction | Ledger | id, network id, kind (trade, adjustment, reversal), status, payer account id, payee account id, amount_minor (> 0), currency decimals (from policy at creation), listing id (optional), description, reason (mandatory for adjustment), original transaction id (for reversal), proposed_at, expires_at, completed_at, dispute_deadline_at and dispute-window policy version (set at completion), idempotency key reference | Immutable identity and terms; mutable only through status transitions recorded in TransactionStatusEvent |
| TransactionStatusEvent | Ledger | id, transaction id, from status, to status, actor, occurred_at, request id | Append-only |
| LedgerEntry (posting) | Ledger | id, network id, transaction id, account id, signed_amount_minor (non-zero integer), ledger_seq, posted_at | Append-only (DAT-010) |
| Dispute | Disputes | id, network id, transaction id, raised_by (member), reason category, description, status (open, under_review, resolved, withdrawn), opened_at, immutable policy_version for response and re-review periods, decided_at | Status changes are events |
| DisputeEvent | Disputes | id, dispute id, actor, action, outcome (if any), occurred_at | Append-only |
| AuditEvent | Audit | see section 7 | Append-only |
| IdempotencyRecord | Platform | network id (or platform), actor id, operation, key, request fingerprint, response status, response reference, created_at, expires_at | Retained per section 9 |
| Invitation / JoinRequest | Membership | id, network id, token reference (hashed), status, created_by, expires_at | Token stored only as hash |
| ExportJob | Data export | id, network id, requested_by, scope (member or network), format, status, created_at, completed_at, artefact reference, checksum | Artefacts expire per section 9 |
| ConsistencyCheckRun | Ledger | id, network id, started_at, finished_at, result, findings summary | Append-only |
| Announcement | Governance | id, network id, title, body, published_at, effective_at, supersedes id | Append-only |
| ApiToken | Identity | id, person id, network id (or platform scope), name, token hash, scopes, created_at, last_used_at, expires_at, revoked_at | Token value shown once; only hash stored |
| Session | Identity | id (hashed), person id, created_at, last_seen_at, expires_at, revoked_at | Expires per 09 |

## 4. Relationships and constraints

| Rule | Requirement |
|---|---|
| DAT-005 · P0 | Every network-scoped table MUST have a non-null network id and a foreign key (or equivalent constraint) that makes cross-network references impossible. |
| DAT-006 · P0 | A LedgerEntry MUST reference exactly one Transaction and exactly one Account, both in the same network. |
| DAT-007 · P0 | A Transaction of kind `trade`, `adjustment`, or `reversal` MUST have exactly two LedgerEntries with equal magnitude and opposite sign (LED-1). Account of the payer and the payee MUST differ. |
| DAT-008 · P0 | `amount_minor` MUST be an integer greater than zero. Signed amounts on entries MUST be non-zero integers (LED-7). Floating-point types MUST NOT be used for money at any layer. |
| DAT-009 · P0 | Account balances per network MUST sum to zero, including the system account (LED-1). |
| DAT-010 · P0 | LedgerEntry, TransactionStatusEvent, AuditEvent, DisputeEvent and ConsistencyCheckRun rows MUST NOT be updated or deleted by the application or by any administrative tool, except through the documented repair procedure in section 10, which itself writes audit events. Database permissions for the application role MUST NOT grant UPDATE or DELETE on these tables where the storage engine supports it. |
| DAT-011 · P0 | Enforcement of DAT-010 MUST be tested, including attempts through the repository layer and raw database access in the test environment. |
| DAT-012 · P1 | Reversal transactions MUST reference the original transaction; partial and multiple reversals are allowed provided their cumulative reversed total does not exceed the original transaction amount (enforced by `CHECK (reversed_total <= amount)` and service/ledger verification rather than a single-reversal uniqueness constraint, per accepted deviation DEC-040). |
| DAT-013 · P1 | Each adjustment MUST carry a non-empty reason (maximum length to be set in 03) and MUST reference the system account as its counter-account (00 section 3). |

## 5. Ledger and balances

### 5.1 Posting

| Rule | Requirement |
|---|---|
| DAT-014 · P0 | Posting a transaction (LED-4) MUST insert its status event, both ledger entries, update both cached balances, write the audit event, and set the status to `completed` within one storage transaction. Partial commits are forbidden. |
| DAT-015 · P0 | Before posting, the storage transaction MUST read the current cached balance of every affected non-system account and check the credit limit (LED-5). Concurrent postings on the same account MUST be serialised (ARC-006). |
| DAT-016 · P0 | Each committed posting batch receives a `ledger_seq` value from a per-network counter that is strictly increasing in commit order. Gaps caused by rolled-back attempts are permitted. Ordering of history MUST use `ledger_seq`, not `id` or wall-clock time. |
| DAT-017 · P0 | Times MUST be stored in UTC with at least millisecond precision. Display time zones are a UX concern (08). |

### 5.2 Balance semantics

Sign convention (from 00 glossary): a member's balance is the sum of its signed entries. A payer's entry is negative; a payee's entry is positive. Positive balance means the member has provided more value than it has received in this network. Negative balance means it has received more value than it has provided, within its credit limit.

| Rule | Requirement |
|---|---|
| DAT-018 · P0 | `available_minor` for a payer MUST be computed as `cached_balance_minor + credit_limit_minor − reserved_outgoing_minor`, where reserved amounts are the sum of outgoing `proposed` and `accepted` transactions not yet completed, as defined in 00. |
| DAT-019 · P0 | Cached balances MUST be updated only inside a posting (DAT-014) or a documented repair (section 10). |
| DAT-020 · P0 | The consistency check (ARC-015) MUST verify, per network, that the sum of entries per account equals the cached balance, that per-transaction sums are zero, and that the network total is zero. |
| DAT-021 · P1 | Sequence-based balance history for an account MUST be reconstructable at any `ledger_seq` by summing entries with `ledger_seq` at or below the requested value. A test MUST verify this against the cached balance at the latest value. A sequence cutoff is not a substitute for a timestamp cutoff (DAT-050). |
| DAT-049 · P0 | Network creation MUST select and persist the decimal scale together with the complete initial monetary policy and account settings in one atomic storage unit; after creation the scale is immutable for the MVP. Any persisted listing price, proposal (including one later declined, cancelled, or expired), or posting uses that locked scale and never makes it mutable again. Existing networks with monetary settings MUST be treated as locked even when `ledger_seq` is zero. Persisted integers MUST NOT be converted or reinterpreted. A scale lock marker MAY be used but is not required if existing network state and values enforce the rule. Concurrent network creation/initialization and writes MUST NOT persist monetary values under mixed scales; partial initialization is forbidden. |
| DAT-050 · P1 | A historical account balance at instant `T` MUST be computed by summing every entry for that account with `posted_at <= T` from one consistent read snapshot. `posted_at` is stored at millisecond precision; the query instant MUST resolve to that precision without rounding or truncation. Both entries of a posting are visible atomically and share that posting's timestamp. Include all entries at an equal timestamp. Do not translate `T` to a greatest-`ledger_seq` prefix: posting timestamps are not guaranteed monotonic with sequence. The returned `ledger_seq` is the high-water sequence visible in the fixed read snapshot, even when later-timestamped entries at that sequence are excluded from the sum; it is a snapshot boundary, not a replay cursor or definition of the timestamp cutoff. For any cutoff, including one before `network.created_at`, sum actual entries satisfying the timestamp predicate; return zero and `has_postings_by_as_of: false` exactly when no entry for that account is included. Future cutoffs are refused. Tests cover equal timestamps, clock rollback/non-monotonic timestamps (including entries timestamped before network creation), no included entries, future cutoff rejection, and concurrent posting. |
| DAT-051 · P0 | At trade completion, the posting transaction MUST persist `dispute_deadline_at` and the policy version used to derive it, using the dispute-window policy effective at `completed_at`. The deadline is immutable thereafter. For legacy completed trades without this value, a forward-only migration MUST derive it from the latest policy version with `effective_at <= completed_at`, ordered deterministically by version. If that policy version cannot be identified unambiguously, the migration MUST stop before writes are served until the owner supplies a mapping; it MUST NOT use the current policy as a silent fallback. Built 2026-11-11 (migration `0016_dispute_deadline.sql`; tests `TestDisputeDeadlineBackfillUsesPolicyInForceAtCompletion`, `TestDisputeDeadlineBackfillStopsWithoutApplicablePolicy`). A version stored without `dispute_window_days` is read with the built-in 30-day default, as the code did at the time. |

### 5.3 Reversals and adjustments

| Rule | Requirement |
|---|---|
| DAT-022 · P0 | A reversal creates a new transaction of kind `reversal` with entries equal and opposite to the original's entries. The original and its entries MUST NOT change. |
| DAT-023 · P1 | An adjustment creates a new transaction of kind `adjustment` posting equal and opposite entries between the member account and the system account. The adjustment MUST be created by a network administrator with a reason, and MUST write an audit event (LED-6). |
| DAT-024 · P1 | A reversal or adjustment that would take a non-system account below its negative limit MUST be refused unless the policy explicitly allows administrative override, and any override MUST be recorded in the audit event with the reason (LED-5 and 03). |

Detailed reversal, cancellation, and dispute rules are in [03-domain-model.md](03-domain-model.md).

## 6. Idempotency

Requests that create or change ledger state MUST be idempotent (LED-4). The Idempotency-Key header and its HTTP behaviour are specified in [07-api-contract.md](07-api-contract.md) section 5. The storage requirements are:

| Rule | Requirement |
|---|---|
| DAT-025 · P0 | An IdempotencyRecord MUST be written in the same storage transaction as the state change it protects. A retry with the same key MUST return the original stored response without any second posting. |
| DAT-026 · P0 | The record key MUST be unique over (network id, actor id, operation, key). Concurrent duplicate requests MUST NOT both proceed (uniqueness constraint, not an application check alone). |
| DAT-027 · P0 | The record MUST store a fingerprint of the normalised request body. Reuse of a key with a different fingerprint MUST be rejected, not replayed. |
| DAT-028 · P1 | Idempotency records MUST expire after the retention period in section 9. An expired record means the key is free for reuse. |

### 6.1 Idempotency keys table

| Operation (domain command) | Idempotency required | Key scope | Behaviour on retry |
|---|---|---|---|
| Propose transaction | Yes (MUST) | network, member actor | Returns original transaction |
| Accept transaction | Yes (MUST) | network, actor | Returns original posting result |
| Decline, cancel transaction | Yes (MUST) | network, actor | Returns original status event |
| Create dispute | Yes (MUST) | network, member | Returns original dispute |
| Create adjustment | Yes (MUST) | network, administrator | Returns original adjustment |
| Create reversal | Yes (MUST) | network, administrator or dispute reviewer | Returns original reversal |
| Create listing | Yes (SHOULD) | network, member | Returns original listing |
| Join network or accept invitation | Yes (MUST) | network or invitation, person | Returns original membership |
| Change policy | Yes (MUST) | network, administrator | Returns original policy version |
| Create export job | Yes (SHOULD) | network, requester | Returns original job |
| Create API token | Yes (SHOULD) | person | Returns original token id only; token value is not re-shown |
| Expiry sweep (background) | Not applicable; idempotent by construction (ARC-012) | Not applicable | Re-running changes nothing |

## 7. Audit events

### 7.1 Contents

Every state change (LED-6) MUST write one AuditEvent in the same storage transaction. Required fields:

| Field | Requirement |
|---|---|
| id | UUIDv7 (DAT-001) |
| network_id | Required, except for platform-level events (network provisioning) which use a platform scope marker |
| seq | Monotonic per network, assigned at commit |
| occurred_at | UTC timestamp, millisecond precision |
| actor_type | One of `member`, `network_administrator`, `dispute_reviewer`, `platform_operator`, `system` |
| actor_id | Id of the actor, or null for `system` |
| action | Stable verb identifier from a documented list (for example `transaction.proposed`, `transaction.completed`, `member.approved`, `policy.changed`, `dispute.opened`, `operator.access_granted`) |
| target_type, target_id | Entity type and id affected |
| request_id | Request identifier from the edge (ARC-022), or the job id for background work |
| idempotency reference | Key reference (hash) when the change came from an idempotent request |
| summary_before, summary_after | Minimal, non-personal snapshot of changed fields only (see 7.3) |
| reason | Required for adjustments, overrides, operator access, and policy changes |

### 7.2 Properties

| Rule | Requirement |
|---|---|
| DAT-029 · P0 | Audit events MUST be append-only (DAT-010) and MUST be written in the same storage transaction as the change they describe (LED-6). |
| DAT-030 · P1 | Each network's audit chain SHOULD be tamper-evident: each event stores a hash of its content and the previous event hash. This detects silent edits; it does not prevent a database administrator from rewriting the whole chain. The spec does not claim tamper-proofing. |
| DAT-031 · P0 | An audit event MUST NOT contain passwords, session identifiers, token values, invitation tokens, or full contact details. |
| DAT-032 · P1 | Audit events MUST be exportable in the same format as the ledger export (section 8). |

### 7.3 Summaries and minimisation

Audit summaries record which fields changed and their old and new values only where the value is a status, policy value, amount, or a non-personal identifier. Free text (listing descriptions, dispute narratives) MUST NOT be copied into audit summaries; the audit event stores the target id instead.

### 7.4 Access to audit history

| Rule | Requirement |
|---|---|
| DAT-033 · P0 | Members MAY see audit events that concern their own transactions and accounts, with actor identities reduced to a role or pseudonymous label where the policy requires. |
| DAT-034 · P0 | Network administrators MUST be able to read the network's full audit history. Access MUST itself be audited. |
| DAT-035 · P0 | Dispute reviewers MUST be able to read audit events that concern disputes they are assigned to. |
| DAT-036 · P0 | Platform operators MUST NOT read audit events except through the break-glass path in ARC-009, which is itself audited in the network. |

## 8. Export format

| Rule | Requirement |
|---|---|
| DAT-037 · P0 | Exports MUST use documented, open, machine-readable formats. The MVP format set is: CSV for tabular data (one file per table, UTF-8, RFC 4180 quoting, header row) and JSON for the full structured package, with a manifest listing files, row counts and SHA-256 checksums. |
| DAT-038 · P0 | Exports MUST include ledger entries, transactions, status history, accounts with cached balances at export time, listings, members (minimum fields), disputes and audit events within scope. |
| DAT-039 · P0 | An export MUST be taken from a consistent snapshot of one `ledger_seq` value and the manifest MUST state that value. |
| DAT-040 · P0 | A checksum mismatch or row count mismatch detected during verification MUST fail the export verification step. |
| DAT-041 · P1 | The export format MUST be documented in a versioned schema description, and a reference reader MUST read it without the application. |

## 9. Retention

Retention values are recommended defaults. Legal and jurisdiction-specific retention requirements are unresolved and for qualified counsel; this spec does not assert compliance (00 section 6).

| Data | Default retention (recommended) | Notes |
|---|---|---|
| Ledger entries, transactions, status events | Lifetime of the network, then retained in its closure export per 10 | Required for balance reconstruction (LED-3); not deleted by member departure |
| Audit events | Lifetime of the network | Minimal content (7.3) |
| Disputes and dispute events | Lifetime of the network, or as counsel determines | Ties to dispute window (00 section 5) |
| Member personal fields | Until departure plus a configured period (default 90 days, product decision) | Display names may be pseudonymised on departure while keeping ledger references |
| Sessions | Expire after 30 days idle (default, see 09) | Revoked on password change |
| API tokens | Until revoked or expired; revoked tokens kept as metadata for 1 year (default) | Token value never stored |
| IdempotencyRecord | 24 hours minimum; 7 days recommended default | Must exceed the longest retry window of supported clients |
| Export artefacts | Deleted 7 days after creation (default) | Checksum kept in ExportJob |
| Backups | Per 11 (product decision) | Deleted backups must not restore data that departed members asked to be erased, unless the ledger requires it; see OQ-DAT-03 |
| Consistency check runs | Lifetime of the network | Small records |

## 10. Migrations and repairs

### 10.1 Migration principles

| Rule | Requirement |
|---|---|
| DAT-042 · P0 | Schema migrations MUST be forward-only, versioned, and applied in order with a recorded version. Each migration MUST be idempotent under a retried run (or refuse to start if partially applied). |
| DAT-043 · P0 | Before any migration on a non-empty database, a backup MUST be taken and verified. |
| DAT-044 · P0 | After every migration, the consistency check (ARC-015, DAT-020) MUST pass before the application serves writes. |
| DAT-045 · P1 | Schema changes SHOULD follow expand-then-contract: add new structures, backfill, switch reads, then remove old structures in a later release. |
| DAT-046 · P0 | Migrations MUST NOT modify rows of append-only tables, except a migration that only adds nullable columns with a documented default meaning, which MUST be recorded in the migration notes and tested. |
| DAT-047 · P0 | Each release MUST be tested with a migration from the previous released schema, using a fixture with at least 10,000 transactions across at least 50 accounts, with the consistency check passing afterwards. |
| DAT-048 · P1 | Migration duration on the fixture MUST be recorded per release so operators can estimate downtime (threshold set by product decision). |

### 10.2 Repair procedure

Ledger repair is a last resort. It MUST:

1. Be requested with a reason and an identified finding from the consistency check or an incident record.
2. Prefer a compensating reversal or adjustment over direct data change. A direct data change is allowed only to restore a cached balance to the sum of entries (DAT-019), or in an incident with approval from two people, one of them a network administrator (or platform operator with the network administrator's consent) and one independent reviewer.
3. Write audit events describing the before and after values, with actor, reason and incident reference, and run the consistency check again.

The repair procedure is specified in detail in [11-deployment-operations.md](11-deployment-operations.md).

## 11. Open questions

- **OQ-DAT-01 (resolved as built).** Question moved to [DECISIONS.md](../DECISIONS.md): see DEC-062.
- **OQ-DAT-02 (decision needed):** Whether members may see the actor identity on audit events concerning their transactions (DAT-033). Recommended default: role or pseudonymous label only. Raised by the build: DEC-078 in [DECISIONS.md](../DECISIONS.md).
- **OQ-DAT-03 (decision needed, counsel):** How backups and ledger retention interact with deletion requests of departed members. Affects section 9 and DAT-033. No compliance is asserted.
- **OQ-DAT-04 (resolved as built).** Question moved to [DECISIONS.md](../DECISIONS.md): see DEC-044.
- **OQ-DAT-05 (resolved as built).** Question moved to [DECISIONS.md](../DECISIONS.md): see DEC-054.
- **OQ-DAT-06 (resolved as built).** Question moved to [DECISIONS.md](../DECISIONS.md): see DEC-050.

Cross-references: domain rules [03-domain-model.md](03-domain-model.md); architecture [05-architecture.md](05-architecture.md); API [07-api-contract.md](07-api-contract.md); security [09-security-privacy.md](09-security-privacy.md); governance [10-governance-operations.md](10-governance-operations.md); operations [11-deployment-operations.md](11-deployment-operations.md); test plan [12-quality-test-plan.md](12-quality-test-plan.md); decisions [13-assumptions-risks-decisions.md](13-assumptions-risks-decisions.md).
