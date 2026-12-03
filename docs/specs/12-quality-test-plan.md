# 12 Quality Strategy and Test Plan

Status: Draft v0.1 · Owner/role: Quality lead (test engineering) with Product architect · Last updated: 2026-10-24 · Scope: test layers, required coverage for ledger invariants, concurrency, retries, authorization, disputes, migrations, accessibility, backup and restore, and export correctness; scenario end-to-end tests; quality gates; traceability for the MVP · Dependencies: [00](00-conventions.md) (LED-1..LED-7), [03](03-domain-model.md), [06](06-data-ledger-audit.md), [07](07-api-contract.md), [08](08-ux-accessibility.md), [09](09-security-privacy.md), [10](10-governance-operations.md), [11](11-deployment-operations.md), [13](13-assumptions-risks-decisions.md) · Open questions: section 10

Normative terms follow [00 section 1](00-conventions.md#1-normative-terms). Test requirements use the prefix `QA`. Requirements from other documents are verified here by reference; this document does not restate them, it maps tests to their IDs.

**Core principle.** A passing test suite does not prove legal, tax or financial correctness of a network's rules, accessibility conformance beyond the checks actually run, or fitness of any deployment. Each claim in a release note MUST be backed by a recorded test or check run against the stated build. A check that was not performed MUST be recorded as not performed.

---





## Historical build status snapshot

The table records the historical implementation snapshot at HEAD `925f637` on branch `claude/circula-build`; it is not an assessment of the current branch. Statuses were first read at `31b1015` and re-checked at `925f637` (see [TRACEABILITY.md](../TRACEABILITY.md)). **built** means behaviour exists in that snapshot; **partial** means behaviour exists with the stated gaps, or required verification was not run; **not built** and **deferred** retain their meanings in that snapshot. Code paths and test names are in [TRACEABILITY.md](../TRACEABILITY.md). Current checkpoint evidence and limitations are in [RESUME-2026-10-24](../audit/RESUME-2026-10-24.md). Neither this snapshot nor the current checkpoint is a compliance claim or release attestation.

Selected notes labelled **Source refresh 2026-11-19** describe current mechanisms and supersede earlier absence claims. Historical status labels and summary counts are unchanged; source/test citations do not assert a current passing run. See [the focused source review](../audit/consolidation-completion-2026-11/SPEC-STATUS-REFRESH.md).

Summary (recounted 2026-12-03): built 20, deferred 1, not built 1, partial 22.

| ID | Priority | Status | Note |
|---|---|---|---|
| QA-001 | P0 | partial | Status refresh 2026-12-03: `TestQA001InvariantSequences` checks the operation sequences and saves failure seeds and fixtures (default 250 sequences, 50 under race; passes at this head); `.github/workflows/qa001-manual.yml` runs `scripts/run_qa001.py` with a default workload of 100,000 and uploads evidence, and 100,000 non-race sequences passed on 2026-11-16 (docs/qa/QA001-2026-11-16.md). Remaining: the manual workflow is not an approved merge or release gate, and DEC-023 run sizes are unconfirmed (docs/qa/THRESHOLDS.md) |
| QA-002 | P0 | built | Cached balance agreement checked after random operations |
| QA-003 | P0 | built | Two-entry and zero-sum checks |
| QA-004 | P0 | partial | Status refresh 2026-12-03: `TestQA004LimitBoundary` runs limits of 0, 1 and 1,000,000.00: exactly on the limit is accepted, one minor unit beyond is refused, a zero limit refuses any outgoing amount, and the ledger verifies; `TestLimitReductionDoesNotPost` covers reduction below the balance (GOV-019) and `TestAcceptRechecksLimit` a limit lowered before acceptance. Remaining: no test asserts the system-account exemption of LED-5 by name |
| QA-005 | P0 | built | No float types; overflow refused |
| QA-006 | P0 | built | Fault injection at accept and audit failure |
| QA-007 | P0 | built | `TestQA007OversubscriptionInterleavings`: 100 seeded over-subscribed interleavings, observed balance never below limit, serial-order and exact-count checks |
| QA-008 | P0 | built | [Refreshed 2026-11-16; was "not built".] Test present: `internal/service/disjoint_test.go:19` (`TestQA008DisjointConcurrentTrades`) and `internal/service/stress_test.go:49`. Not re-run in this refresh |
| QA-009 | P0 | built | Retry, reuse and expiry tests |
| QA-010 | P0 | built | `TestQA010CrashDuringPosting`: child process killed at each write step of accept and adjustment, before and after commit; restart yields original or committed state, verification passes, retry posts once |
| QA-011 | P0 | partial | Status refresh 2026-12-03: `TestBusyDatabaseIsRetryable` (store write) and `TestBusyDatabaseIs503AndRetrySucceeds` (API write while another connection holds the write lock: retryable 503, nothing stored, the same Idempotency-Key succeeds after release) cover the busy path. Remaining: both use a held lock on a throttle row or listing write, not a ledger posting, and no seeded sustained-contention scenario of concurrent postings asserts retryable timeouts and no partial state |
| QA-012 | P0 | built | Authorisation matrix test |
| QA-013 | P0 | built | Status refresh 2026-12-03: every dispute transition is tested and every invalid one refused (`TestDisputeStateMachineExhaustive`, `internal/domain/statemachine_test.go`); window and party rules (`TestOpenDisputeWindowAndNoPostings`, `TestOpenDisputeRules`), response (`TestRespondToDispute`), response deadline and reminder (`TestDisputeDeadlinesAndReminders`), deadlines across daylight-saving and year boundaries in UTC (`TestDisputeDeadlinesAcrossDSTAndYearBoundary`, `TestDisputeRaiseWindowAcrossDSTAndYearBoundary`), reviewer recusal and mandatory rationale (`TestDisputeDecisionAuthorization`), and re-review within and outside its period (`TestReReviewWindow`, `TestReReviewHappyPath`). Originals stay unchanged (QA-014) |
| QA-014 | P0 | built | Originals unchanged after reversal |
| QA-015 | P0 | partial | Status refresh 2026-12-03: Policy bounds, member lifecycle transitions, notice periods and prospective dispute timelines have tests (`TestPolicyBounds`, `TestMemberTransitionsExhaustive`, `TestPolicyNoticePeriod`, `TestDisputeTimelinesSurviveEqualOrReversedPolicyClocks`). Notice periods are now also proved with an injected clock: a change is never in force before its notice ends, every active member is told once with the effective instant, and the boundary is the effective instant itself (`TestQA015NoticePeriodBoundaryAndReach`); the policy objection right (GOV-006) has its tests. Remaining: platform-assisted recovery (GOV-021) is not built, GOV-001 is partial, and no traceability check maps one test to each listed rule |
| QA-016 | P0 | built | Status refresh 2026-12-03: self-approval, target-administrator, non-administrator, already-decided, newly appointed administrator and wrong-network refusals each leave the ledger (transactions, entries, sum, balances) and the whole database, audit trail included, unchanged and write no audit event, as DOM-010 requires of a refused attempt (`TestQA016RefusedApprovalsLeaveLedgerAndAuditUnchanged`); an attempt on an expired request, or the expiry job, closes it with exactly one expiry audit event and no posting (`TestQA016ExpiredAttemptClosesWithOneAuditEvent`, `TestDualControlExpiry`); last-administrator refusal (`TestQA016LastAdministratorRefusalLeavesStateUnchanged`, `TestDepartureBlockersAndAdminOffboarding`); conflicted-reviewer refusal (`TestPER002ConflictedDecisionRefusedWithoutAuditEvent`, `TestDisputeDecisionAuthorization`) |
| QA-017 | P0 | partial | Status refresh 2026-12-03: invitation join and versioned terms acceptance are tested at service and HTTP level (`TestTermsGovernance`, `TestTermsPages`, `TestInvitationsAndApprovalJoin`). Remaining: the scenario's browser runs with and without scripting and its JSON API run in a release run are not recorded |
| QA-018 | P0 | partial | Status refresh 2026-12-03: `TestFullTradeFlow` (API) and `TestLoginTradeFlow` (web) cover propose, accept, completion and replay; `e2e/tests/keyboard.spec.js` and `zz-noscript.spec.js` drive proposal, acceptance, balance and history in Chromium with and without scripting (the e2e suite passed 605/605 locally at 5f28289 on 2026-12-03). Remaining: no single scenario starts from a listing and asserts both entries, equal and opposite balances, history for both parties and the audit event in the browser; hosted CI has not run the e2e job |
| QA-019 | P0 | partial | Status refresh 2026-12-03: `TestQA019DeclineAndExpiryScenario` (service), `TestQA019DeclineAndExpiryAPI` and `TestQA019DeclineAndExpiryPages` (real API and HTML form requests, injected-clock expiry) check no entries, unchanged balances, terminal states and once-only notices; `zz-noscript.spec.js` covers a decline without scripting in a browser. Remaining: no real-browser run of expiry and none of decline with scripting enabled |
| QA-020 | P0 | built | Limit boundary at service level (`TestAvailableCreditTable` at-limit case, `TestAcceptRechecksLimit`), in the API (`TestCreditLimitBoundaryOverAPI`: exact-limit trade completes, one unit further refused with `insufficient-available-credit`, balance, reservation and transaction list unchanged) and in the browser (`e2e/tests/limits.spec.js`) |
| QA-021 | P0 | partial | Status refresh 2026-12-03: dispute and reversal are tested with party notices (`TestNotificationsDisputeFlow`). Remaining: the scenario's browser runs with and without scripting and its JSON API run in a release run are not recorded |
| QA-022 | P0 | partial | Status refresh 2026-12-03: limit reduction posts nothing and refuses new increases (`TestLimitReductionDoesNotPost`); the affected member gets a fixed-text inbox notice (`TestAdminActionsNotifyMember`). A reduction of the network default limit is announced at once and takes effect only after the notice period, tested with the injected clock (`TestQA022DefaultLimitReductionNoticeBeforeEffect`, GOV-003). A per-member limit reduction takes effect at once and the inbox notice is created at the same instant, not before (`TestQA022MemberLimitReductionNoticeAndEffect`). Remaining gap: no notice period for per-member reductions, so the scenario's notice before effect is met only for the default limit; the browser and API runs are not recorded |
| QA-023 | P0 | partial | Status refresh 2026-12-03: departure cancels open proposals with counterparty notice (`TestDeparturePreviewAndNotices`), offers self-export (`TestLeaveOffersSelfExport`) and the leave pages are tested (`TestLeavePages`). Remaining: the scenario's browser runs with and without scripting and its JSON API run in a release run are not recorded |
| QA-024 | P0 | built | `TestQA028BackupUnderLoadAndRestore`: backup during trades, instance destroyed and restored; verification passes, balances equal replay of backed-up trades, `database.restored` event per network |
| QA-025 | P0 | deferred | Import of exported data is deferred (04 section 10); owner decision 2026-12-03 makes it a hosted-launch gate. Until then, moving a deployment is by backup and restore, covered by QA-028 |
| QA-026 | P0 | built | `TestQA026UpgradeWithFailedMigrationAndRollback`: migration 0016 fails on seeded data from v15 and v14; pre-upgrade backup verified, prior schema kept, rollback restores pre-upgrade state (previous-binary restore emulated) |
| QA-027 | P0 | partial | Status refresh 2026-12-03: `TestUpgradeFromEverySchemaVersion` migrates a database built at every earlier schema version with a seeded ledger, checks integrity, and a second open changes nothing; `TestGoldenMigrationV1With10000Transactions` migrates and verifies a 10,000-transaction fixture and logs the times. Remaining: the fixtures are generated from migration prefixes, not a stored database per released version (no release exists); the time threshold awaits DEC-023 |
| QA-028 | P0 | built | Backup under concurrent load restored into a clean instance with every prior posting, checksum and verification; corrupted backup refused and postings frozen until verification passes; restore duration logged |
| QA-029 | P0 | built | [Refreshed 2026-11-16; was "not built".] Restore drill test `cmd/circula/restore_drill_test.go:14`; matrix D3 records an online backup of a live instance restored and verified 2026-11-11. The readiness report it cites was not located in this refresh (UNVERIFIED path); Evidence: `TestRestoreDrillScript` (actual drill script success/failure log assertions; historical deployment drill records remain separately qualified). Citations are not execution results |
| QA-030 | P0 | built | Reconciliation recomputed independently by the tests over a seeded corpus (ledger, full, each member's own; CSV and JSON) and during concurrent postings: `TestExportReconcilesAcrossCorpus`, `TestExportDuringConcurrentPostingsReconciles` |
| QA-031 | P0 | built | Member scope and canary checks in export tests |
| QA-032 | P0 | built | Formula neutralisation test |
| QA-033 | P0 | partial | Status refresh 2026-12-03: The CI Playwright job runs `e2e/tests/a11y.spec.js` (axe-core WCAG 2.0/2.1 A/AA and 2.2 AA tags, light and dark schemes, page-template coverage check) and `a11y-governance.spec.js`; the specs disable no rules, so no exceptions exist to record. The local e2e run passed 605/605 at 5f28289 on 2026-12-03. Remaining: hosted CI has not run; full state coverage of every page in 08 is not established; automation covers only testable rules, and manual review (QA-035) is separate |
| QA-034 | P0 | partial | Status refresh 2026-12-03: Six scripting-disabled keyboard journeys in `e2e/tests/zz-noscript.spec.js` cover sign-in, proposal, acceptance, decline, balance and history, registration and invitation acceptance with return path, dispute opening and response, and validation links; `noscript-focus.spec.js` probes visible focus on the core entry screens at two viewports; `keyboard.spec.js` covers keyboard-only flows with scripting (e2e passed 605/605 locally at 5f28289 on 2026-12-03). Remaining: hosted CI has not run, and the manual sample of focus visibility at every step is not recorded |
| QA-035 | P0 | not built | Status refresh 2026-12-03: No manual screen-reader review is recorded. Only an automated proxy exists (`e2e/tests/aria.spec.js`, ARIA snapshots of core pages), which docs/qa/SCREEN-READER.md says cannot close this requirement; its run record is empty. A named tester must run the script with the required screen reader and browser pairs |
| QA-036 | P0 | partial | Status refresh 2026-12-03: balance direction and accessible text are asserted (`TestBalanceCatalogueMessages`), as are transaction direction and pending and completed states (`TestTransactionCatalogueRows`) and the dashboard balance region (`e2e/tests/aria.spec.js`). Contrast of every colour token in both schemes is computed by `e2e/tests/contrast.spec.js` (in `make e2e` and the CI `e2e` job). Remaining: no single balance display matrix enumerates every state including available credit, and a hosted CI e2e result for the current head is not recorded |
| QA-037 | P0 | partial | Status refresh 2026-12-03: `.github/workflows/ci.yml` defines each listed check: gofmt, vet, golangci-lint, the race suite including the authorization matrices (`TestAuthorizationMatrix`, `TestRouteAuthorizationMatrix`), the gitleaks secret scan, the govulncheck gate (SEC-029), the migration static check (`scripts/check_migrations.py` through `scripts/check-hygiene.sh`), fuzz smoke, contract and e2e. Remaining: no hosted run has completed on this branch, so no CI record shows the checks passing on a change commit |
| QA-038 | P0 | partial | Status refresh 2026-12-03: the CI `e2e` job runs the Playwright suite (axe, keyboard, no-script, contrast); QA-017 to QA-026 are covered by Go service, HTTP and API tests, not as browser scenarios. Remaining: the browser scenario set, a CI record on the merged commit and a list of skipped scenarios are not recorded |
| QA-039 | P0 | partial | Status refresh 2026-12-03: `scripts/release-gate.sh` (`make release-gate`) runs fmt, vet, race, lint, contract, golden migration, e2e, load, vuln, pins, hygiene, restore drill, defects and threshold checks and writes an evidence file; manual items print as MANUAL and never auto-pass (docs/qa/RELEASE-GATE.md); `scripts/check-release-notes.sh` checks the release record. Remaining: no complete gate evidence (no manual accessibility or screen-reader record, no SEC-033 independent review, no per-target smoke runs, no performance results on recorded reference hardware, DEC-023 unconfirmed) and no release record. The owner's sign-off on every release (DECISIONS section 5) names the approver and is not evidence for any of these |
| QA-040 | P0 | partial | Status refresh 2026-12-03: The threshold table is in docs/qa/THRESHOLDS.md and `scripts/check_thresholds.py` (tested by `scripts/test_check_thresholds.py`, run in CI) lets the release gate report any unconfirmed value as blocking; the absolute thresholds hold. Remaining: DEC-023 is open, so every non-absolute value is UNCONFIRMED and the release record cannot yet list decision references |
| QA-041 | P0 | partial | Status refresh 2026-12-03: Time-dependent tests use injected clocks and `TestQA001InvariantSequences` logs its start seed for reproduction. Remaining: no static check forbids direct `time.Now()` in tests (about 40 test files call it) and no test shows that every randomised test reports its seed |
| QA-042 | P0 | partial | Status refresh 2026-12-03: `make traceability` generates the citation inventory (`docs/TRACEABILITY.md`) with source and test identifiers and layer, and `make traceability-check` (CI lint job) rejects a stale inventory. `-record-results` captures actual uncached Go test events with UTC time, HEAD and source fingerprint, and `-evidence` renders a runtime report only when provenance matches (`TestGenerateIsDeterministicAndFlags`, `TestTerminalEventsRejectMalformedAndRepeatedResults`, `TestEvidenceRecorderUsesActualResultsAndRejectsStaleTree`, `TestEvidenceRecorderRejectsSourceChangeDuringRun`). Remaining: the matrix's last-result column reads `not recorded` because no recorded run is committed; citation-only and inspection-only rows stay unqualified; regeneration per release is a release check |
| QA-043 | P0 | partial | Status refresh 2026-12-03: Fixtures are synthetic, and `scripts/check-hygiene.sh` (CI lint job; passes at this head) scans e2e scripts, `internal/**/*_test.go`, `internal/testutil` and `docs/qa` for e-mail addresses outside reserved domains and phone-number patterns. Remaining: the scan does not cover `cmd/` tests, `scripts/` or other fixture directories, checks only e-mail and phone patterns, and has no test that it reports a planted address |
| QA-044 | P0 | partial | Status refresh 2026-12-03: The retention process is defined in `docs/qa/EVIDENCE.md`: versioned gate, drill, traceability and external-review records linked from release notes and kept for the supported lifetime plus the proposed year; CI artifacts expire after 7 or 14 days and must be archived into that record. `scripts/check-release-notes.sh` requires an Evidence section linking `docs/qa/evidence/<version>/` and fails if the directory is missing. Remaining: DEC-023 confirmation, and no release record exists yet, so no release links its evidence |

## 1. Test layers

| Layer | Purpose | Runs in | Tooling |
|---|---|---|---|
| L0 Static checks | Formatting, vet and lint, static security analysis, secret scan, dependency scan, static checks on migrations | Every change | To be chosen by engineering; recorded in [13](13-assumptions-risks-decisions.md) if changed |
| L1 Unit | Domain rules as pure functions: policy validation, state transitions, money arithmetic | Every change | Standard test runner for the language |
| L2 Property and invariant | Random sequences of domain operations, invariant checks after every step | Every change (short), merge and release (long) | Property-based testing library |
| L3 Storage integration | Real embedded database, transactions, migrations, idempotency records, audit atomicity | Every change | Real database file in temporary directories |
| L4 Concurrency | Concurrent postings, retries and lock contention on the real storage | Merge and release | Multi-client harness with injected delays |
| L5 API contract | Versioned JSON endpoints, error format, pagination, idempotency, compatibility against the contract in [07](07-api-contract.md) | Every change | Contract tests generated from or checked against the contract |
| L6 Interface integration | Server-rendered flows with scripting disabled, form handling, CSRF, headers | Every change | HTTP-level tests |
| L7 Authorization matrix | Every route against every role and membership state | Every change | Table-driven test generated from the route inventory |
| L8 Security tests | Session, cookie, rate-limit, logging, export and secret scans; dependency checks | Every change (subset); merge and release (full) | Mixed |
| L9 Accessibility | Automated checks, keyboard-only flows, screen reader checks | Merge (automated); release (manual) | Automated checker plus manual protocol |
| L10 Browser end-to-end | Scenario tests (section 5) in real browsers | Merge and release | Browser automation |
| L11 Backup, restore and migration | Backup during load, restore, verification, migration from every released schema | Merge (subset); release (full) | Scripted drills on fixture data |
| L12 Export correctness | Reconciliation of exports against ledger and balances; isolation; neutralisation | Every change (unit and integration); release (full) | Automated comparison |
| L13 Packaging and smoke | Build for each DEC-003 target, checksum, start, health, one posting | Merge (build); release (run) | CI runners per platform where available |
| L14 Exploratory and review | Structured manual exploration, code review of ledger and security paths | Before release | Session charters recorded |
| L15 Performance and soak | Measured throughput, latency and long-run stability on reference hardware | Release candidate | Load harness; results recorded with hardware |

---

## 2. Ledger invariant tests

**QA-001** · P0 · Invariant property tests
- Requirement: The test suite MUST include property-based tests that generate random sequences of domain operations (create network, add member, change policy, propose, accept, decline, cancel, expire, complete, reverse, adjust, suspend, depart) across at least two networks, and check LED-1, LED-2, LED-3, LED-5, LED-7 and GOV-007 after every operation.
- Rationale: Invariants must hold for sequences no one wrote by hand.
- Acceptance criteria:
  - The short run used on every change executes a fixed number of sequences (recommended default: 1,000 sequences of at most 50 operations; recorded per CI configuration).
  - The long run used on merge and release executes at least 100,000 sequences (recommended default; DEC-023 pending).
  - Any failing sequence is saved as a reproducible seed and fixture file, and the failure is reported with the seed.
  - Zero invariant violations across the release run.

**QA-002** · P0 · Balance derivation and cache agreement
- Requirement: Tests MUST verify that every cached balance equals the sum of entries for its account after each operation in QA-001 and after each concurrency scenario in section 3 (LED-3).
- Rationale: Cached balances are a performance optimisation that must never diverge.
- Acceptance criteria:
  - Zero mismatches in the release run (test).
  - A deliberately corrupted cache value in a seeded test is detected by the verification operation (OPS-016; negative test).

**QA-003** · P0 · Equal and opposite postings
- Requirement: Tests MUST confirm that every completed transaction has exactly two entries, with equal magnitude and opposite sign, on two different accounts, and that every reversal and adjustment has the same property (LED-1; [06](06-data-ledger-audit.md)).
- Rationale: The core mutual-credit property.
- Acceptance criteria:
  - No completed transaction in any property run has other than two entries (test).
  - No transaction in any run has entries that sum to a non-zero value (test).
  - A negative test that attempts to post a single-sided entry is refused (test).

**QA-004** · P0 · Credit limit boundary tests
- Requirement: Tests MUST cover the credit-limit boundary: a posting that lands exactly on the negative limit is accepted; one minor unit beyond is refused; a zero limit refuses any negative balance; a limit reduction below current balance follows GOV-019; and the system account is exempt as LED-5 states.
- Rationale: Off-by-one errors in credit limits are a primary money-handling defect class (LED-7).
- Acceptance criteria:
  - Each listed case has a named test with its expected result (test).
  - The boundary tests run for limits of zero, one minor unit, and a large value (test).

**QA-005** · P0 · Integer money handling
- Requirement: Tests MUST confirm that no money value is represented as a floating-point type in the domain, storage, API or export code paths, and that inputs with fractional minor units or decimal separators in the wrong format are rejected (LED-7; SEC-024).
- Rationale: Floating-point rounding is a silent error source.
- Acceptance criteria:
  - A static check finds no floating-point type used for money (static check, L0).
  - Amounts with a fractional part beyond the configured scale are rejected (test).
  - Arithmetic overflow near the maximum integer value is refused without wrapping (test).

**QA-006** · P0 · Audit atomicity
- Requirement: Tests MUST confirm LED-6: for every state-changing operation, a fault injected after the business write and before commit leaves neither the business change nor the audit event; a successful operation leaves exactly one audit event of the expected type.
- Rationale: Audit gaps are repudiation risks (T-08, T-09).
- Acceptance criteria:
  - Fault injection at each step boundary of the posting path yields zero partial states (test; at least one injection per step).
  - Each state-changing route produces exactly one audit event (test; L7 matrix extension).

---

## 3. Concurrency, retries and idempotency

**QA-007** · P0 · Concurrent postings against one account
- Requirement: Tests MUST drive many concurrent postings against the same account and the same network, including the case where the sum of requested amounts exceeds the available credit, and verify that no account goes below its credit limit (LED-5), that no posting is lost or double-applied, and that the set of successful postings is consistent with some serial order.
- Rationale: Serialised per-account checks are the only protection against over-limit postings under concurrency (T-05).
- Acceptance criteria:
  - Over-subscription scenario: with N concurrent requests whose total exceeds the limit, the final balance is never below the negative limit at any observed point (test).
  - The number of successful postings equals the number that fit in the available credit (test).
  - Final balances equal the sum of accepted postings (QA-002).
  - Scenario repeated for at least 100 random interleavings per CI configuration (test).

**QA-008** · P0 · Concurrent postings across accounts
- Requirement: Tests MUST confirm that concurrent trades among disjoint pairs of members in the same network neither deadlock nor serialise unnecessarily beyond the write-lock behaviour in OPS-012, and that the network-wide invariant (sum of balances is zero) holds.
- Rationale: Deadlocks would freeze a network.
- Acceptance criteria:
  - A run with 100 concurrent disjoint trades completes within a timeout recorded per DEC-023 and produces zero deadlocks (test).
  - The network sum of balances is zero after the run (test).

**QA-009** · P0 · Idempotent retries
- Requirement: Tests MUST confirm LED-4 for retried requests: the same idempotency key and identical payload return the original result and create no new entries, transactions or audit events; the same key with a different payload is refused with a conflict error; and a retry after a timeout whose original committed returns the committed result.
- Rationale: Network retries are routine; duplicate postings are a severe error (T-06).
- Acceptance criteria:
  - Ten identical retries produce exactly one transaction and one pair of entries (test).
  - A different payload with the same key is refused and leaves no change (test).
  - A retry after a simulated timeout returns the original status (test).
  - Each command accepts the key for at least 24 hours (API-020), replays return the original result with the replay header (API-022), and key reuse with a different body returns the conflict response (API-023) (test).
  - After the key retention period in [06](06-data-ledger-audit.md) section 9 expires, the key is free for reuse as DAT-028 states (test with injected clock).

**QA-010** · P0 · Crash and restart during posting
- Requirement: Tests MUST interrupt a posting process at injected points and restart it; the result after restart MUST be either the fully committed state or the original state, with no partial entries (LED-4; OPS-033).
- Rationale: Crash consistency is the foundation of the atomicity claim.
- Acceptance criteria:
  - Injection at each step boundary, followed by restart, produces one of the two valid states (test).
  - The verification operation passes after each restart (test).

**QA-011** · P1 · Lock contention behaviour
- Requirement: Tests MUST confirm that under sustained contention a posting that cannot acquire the write lock within the timeout returns a retryable error and leaves no partial state (OPS-012).
- Rationale: Predictable failure under load is needed for clients to retry safely.
- Acceptance criteria:
  - Under a seeded contention scenario, timeouts are returned as retryable and no partial state is found (test).

---

## 4. Authorization, disputes and governance

**QA-012** · P0 · Authorization matrix
- Requirement: The authorization matrix test MUST cover every route (interface and API) for each role (anonymous, member, departed member, suspended-network member, network administrator, dispute reviewer, platform operator without break-glass, platform operator with break-glass) and for principals of another network. Expected results MUST be stored in a reviewed table, and a mismatch MUST fail the build (SEC-009, SEC-010, SEC-013, SEC-015).
- Rationale: Authorization failures are the most probable disclosure and elevation defects (T-10, T-15).
- Acceptance criteria:
  - The route inventory equals the authorization table: a route missing from the table fails the build (test).
  - Zero unexpected allows across the matrix (test).
  - Every deny response for an object of another network is indistinguishable from a not-found response (test).

**QA-013** · P0 · Dispute lifecycle
- Requirement: Tests MUST cover the dispute state machine in [10](10-governance-operations.md) (GOV-013, GOV-014, GOV-016): raising within and outside the window; the response deadline with and without response; reviewer recusal; decision with and without reasons; reversal and adjustment outcomes; appeal within and outside the period; and that the transaction status moves to `disputed` and back as [03](03-domain-model.md) defines.
- Rationale: Disputes change money and must be deterministic.
- Acceptance criteria:
  - Each transition in the state machine has at least one test, and each invalid transition is refused with a test (test).
  - A dispute outcome never edits the original transaction (test; QA-014).
  - Deadlines are tested with an injected clock across daylight-saving and year boundaries in UTC (test).

**QA-014** · P0 · Reversal and adjustment non-destructiveness
- Requirement: Tests MUST confirm that after any reversal, adjustment, dispute outcome or write-off, the original transaction and its entries are unchanged in storage, and that the balances equal the sum of the original and corrective entries (LED-2; GOV-015).
- Rationale: Traceability of corrections is required for dispute evidence.
- Acceptance criteria:
  - A before and after comparison of stored original records shows no difference (test).
  - Balances match the sum of all entries (QA-002).

**QA-015** · P0 · Governance rules
- Requirement: Tests MUST cover the configurable policies in [10](10-governance-operations.md) section 2, including bounds (GOV-005), prospective-only application (GOV-001), notice rules (GOV-003), decimal lock (GOV-004), membership lifecycle (GOV-008 to GOV-012), and administrator continuity (GOV-020, GOV-021).
- Rationale: Governance rules are product behaviour, and changes to them must be provable.
- Acceptance criteria:
  - One test per rule in the listed requirements (traceability check).
  - Boundary values for each bound are tested at the boundary and one step beyond (test).

**QA-016** · P0 · Dual control and conflicts
- Requirement: Tests MUST cover SEC-010 and SEC-011: self-approval refused; conflicted reviewer refused; last-administrator removal refused; approval expiry closes the request with an audit event and no posting.
- Rationale: These are the principal administrative misuse controls (T-16).
- Acceptance criteria:
  - Each refusal has a test that asserts zero ledger change and one audit event for the refused attempt, where the policy requires one (test).

**Activity-signal thresholds (SEC-026)**

[09](09-security-privacy.md) SEC-026 makes its signal thresholds network-configurable and refers here for them. The owner
decided on 2026-12-03 that signals ship **off**: `activity_signals_enabled` is false for every network, new or existing,
until its administrators switch it on. The four thresholds below hold the starting values the policy form shows; they
have no effect while signals are off. Administrators change each value within the bounds on the admin policy form or
`PATCH /api/v1/admin/policy`. Every change is a new policy version, audited as `policy.changed` and shown in the members'
change log (GOV-002), and the other administrators and reviewers are told.

| Policy field | Starting value | Bounds | Meaning |
|---|---|---|---|
| `activity_signals_enabled` | false (off) | true or false | Raise activity signals at all |
| `velocity_signal_proposals` | 20 | 1 to 1,000 | A velocity signal is raised when one member creates more than this many trade proposals in one window |
| `velocity_signal_window_minutes` | 60 | 1 to 10,080 (one week) | Length of the velocity window |
| `reciprocal_signal_trades` | 10 | 1 to 1,000 | A reciprocal signal is raised when two members complete more than this many trades with each other, with at least one in each direction, in one window |
| `reciprocal_signal_window_days` | 30 | 1 to 365 | Length of the reciprocal window |

Counts slide with the triggering event (proposals in the window before the latest one, completed trades in the window
before the latest completion). Deduplication uses consecutive fixed periods of the window length counted from the Unix
epoch in UTC, so at most one signal is recorded per network, kind, member (or pair) and period. "Exceeded" means
strictly above the threshold: a count equal to it raises nothing. Resolved signals are deleted 90 days after
resolution; unresolved signals stay until resolved. Tests: `internal/domain/signals_test.go`,
`internal/service/signals_test.go`, `internal/service/signals_lifecycle_test.go`,
`internal/store/activity_signals_test.go`, `internal/api/signals_test.go`, `internal/web/signals_test.go`,
`cmd/circula/jobs_limits_test.go`.

---

## 5. Scenario end-to-end acceptance tests

**QA-017 to QA-026** · P0 · Scenario acceptance set
- Requirement: The following scenarios are the minimal acceptance set for the MVP. Every scenario is P0. Each covers a core journey defined for the MVP and MUST pass with the key assertions shown. A scenario that is skipped MUST be recorded with a reason (QA-038).
- Rationale: End-to-end journeys catch integration defects that layer tests miss, and they map to the core journeys in the MVP specification.
- Acceptance criteria: each row's key assertions hold in the release run. Each scenario runs in a real browser with scripting disabled for the core steps and with scripting enabled for the same steps, and each also runs against the JSON API where the step is available there.

| ID | Scenario | Key assertions |
|---|---|---|
| QA-017 | Invite-based join: an administrator invites a member; the member accepts the terms and sets up an account | Member appears in the directory only for members of the network; terms version recorded (GOV-008, GOV-009) |
| QA-018 | Trade: a member lists an offer; a second member proposes a trade; the offerer accepts; the trade completes | Two entries sum to zero; both balances change by equal and opposite amounts; history shows both parties; audit event exists (LED-1, LED-6) |
| QA-019 | Decline and expiry: a proposal is declined; another expires after the configured period | No entries; statuses `declined` and `expired`; notices sent (OPS-028) |
| QA-020 | Credit limit boundary: a member trades up to exactly the limit, then one unit further | Exact-limit trade accepted; one-unit-further refused with a clear message; balance unchanged after refusal (LED-5) |
| QA-021 | Dispute and reversal: a completed trade is disputed; the reviewer upholds; a reversal posts | Original unchanged; reversal equal and opposite; both parties notified; decision reasons visible to parties (GOV-014, GOV-015) |
| QA-022 | Administrator policy change: an administrator reduces a credit limit | Change log entry; notice to member before effect; existing negative balance unchanged; new increases refused (GOV-002, GOV-003, GOV-019) |
| QA-023 | Departure: a member leaves a network with an open proposal | Open proposal cancelled with counterparty notice; member frozen; self-export offered; balance unchanged (GOV-010) |
| QA-024 | Backup and restore: a backup is taken during trades, the instance is destroyed, and the backup restored | Verification passes; balances equal pre-backup values; restore audit event present (OPS-017, OPS-020) |
| QA-025 | Network export and re-import: a network is exported with a reconciliation summary and imported into a clean instance | Reconciliation sums to zero; balances and entries equal (GOV-022, SEC-017) |
| QA-026 | Upgrade with rollback: an instance is upgraded through a migration that is then forced to fail, and rolled back | Pre-upgrade backup taken; failed migration leaves the prior schema; rollback restores the pre-upgrade state (OPS-022 to OPS-024) |

---

## 6. Migrations, backup and restore

**QA-027** · P0 · Migration from every released schema
- Requirement: Each released schema version MUST have a fixture database, and the test suite MUST migrate each fixture to the current head and run the verification operation before and after (OPS-022, OPS-023).
- Rationale: Migrations are the most likely path to silent data damage.
- Acceptance criteria:
  - Every fixture migrates to head with zero invariant failures (test).
  - Running the migration again changes nothing (test).
  - A fixture with more than 10,000 entries migrates within a time recorded per DEC-023 (performance test).

**QA-028** · P0 · Backup under load and restore
- Requirement: Tests MUST take a backup during concurrent postings, restore it into a clean instance, and verify integrity, the verification operation, the manifest checksum and that all committed postings before the backup time exist (OPS-017, OPS-020).
- Rationale: Backups are tested by restoring, not by existence.
- Acceptance criteria:
  - Restore completes with zero integrity errors (test).
  - Verification passes; posting refuses until verification passes on a seeded corrupted backup (test).
  - Restore duration is recorded (performance record, DEC-016).

**QA-029** · P0 · Restore drill evidence
- Requirement: Each release that changes storage or migrations MUST have a recorded restore drill (OPS-021), and the release gate MUST check for the drill record.
- Rationale: The drill is the evidence that the recovery procedure works.
- Acceptance criteria:
  - The drill record names the backup, duration and outcome (release check).

---

## 7. Export correctness

**QA-030** · P0 · Export reconciliation
- Requirement: Tests MUST confirm that each export type in GOV-022 contains entries whose sum is zero per transaction and whose per-account sums equal the balances at the export snapshot time, and that the reconciliation summary is recomputed independently by the test (L12).
- Rationale: An export that does not reconcile is not usable for disputes or migration.
- Acceptance criteria:
  - Zero reconciliation differences across the property corpus (test).
  - An export taken during concurrent postings reconciles to its own snapshot time (test).

**QA-031** · P0 · Export isolation and secrecy
- Requirement: Tests MUST confirm SEC-015 and SEC-017 for every export: no record of another network; no credential, token or hash; a member self-export contains only transactions in which the member is a party.
- Rationale: Export is a high-volume disclosure path (T-12).
- Acceptance criteria:
  - Canary scans of export files find zero matches (test).
  - Two-network dataset export has zero foreign identifiers (test).

**QA-032** · P0 · Spreadsheet-safe export
- Requirement: Tests MUST confirm that any cell beginning with a character that spreadsheet software can treat as a formula is neutralised in CSV exports (SEC-017).
- Rationale: Member-entered text (listing titles, dispute narratives) can contain formulas.
- Acceptance criteria:
  - A seeded set of formula-like values (for example leading equals, plus, minus, at-sign, tab and carriage-return characters) is written neutralised (test).

---

## 8. Accessibility and interface

**QA-033** · P0 · Automated accessibility checks
- Requirement: Every interface page and state listed in [08](08-ux-accessibility.md) MUST be checked by an automated accessibility checker in the merge gate, with zero violations at the conformance level set in DEC-024 (recommended: WCAG 2.2 level AA) for the rules the tool can test.
- Rationale: Automated checks catch regressions cheaply; they do not prove conformance (see QA-035).
- Acceptance criteria:
  - Zero automated violations at the chosen level on each listed page and state (test).
  - Each accepted exception is recorded with a reason and an expiry date (documentation check).

**QA-034** · P0 · Keyboard and scripting-disabled operation
- Requirement: Core flows (registration, invitation acceptance, trade proposal, acceptance, decline, balance and history view, dispute raise) MUST be completable using the keyboard only and with scripting disabled (SEC-023; [08](08-ux-accessibility.md)).
- Rationale: The product requires progressive enhancement, not script dependence.
- Acceptance criteria:
  - Each flow completes in the browser test with keyboard input only (test).
  - Each flow completes with scripting disabled (test).
  - Focus is visible at every step (test; automated plus manual sample).

**QA-035** · P0 · Manual accessibility review before release
- Requirement: Before each release, the core flows MUST be reviewed manually with at least one screen reader on each major platform that the release claims to support, and the review record MUST list the screen reader and browser combinations used. The supported combinations are defined in [08](08-ux-accessibility.md) and DEC-024.
- Rationale: Automated tools cannot test many accessibility requirements.
- Acceptance criteria:
  - The review record lists each combination and the outcome for each core flow (release check).
  - No open accessibility defect of the highest severity class at release (release check).

**QA-036** · P0 · Balance direction and status presentation
- Requirement: Tests MUST confirm that balance direction, negative balance, available credit, pending and completed transaction states are presented with text as well as colour, and that the same meaning is conveyed to assistive technology (UX requirements in [08](08-ux-accessibility.md)).
- Rationale: Balance direction errors are a practical harm (member misreads a debt).
- Acceptance criteria:
  - For each state in the balance display matrix, the rendered text and accessible name are asserted (test).
  - A contrast check passes for each state colour in both light and dark presentations (automated check).

---

## 9. Quality gates

Gates define the evidence required before a change moves forward. A failed gate MUST block the move, and a gate MUST NOT be waived by reducing a threshold in this document.

**QA-037** · P0 · Change gate (every merge request)
- Requirement: Every change MUST pass L0, L1, the short L2 run, L3, L5, L6, the L7 authorization matrix, the secret and dependency scans in L8, and the static checks on migrations.
- Acceptance criteria:
  - All listed checks pass on the change commit, with the results recorded in the change record (CI record).

**QA-038** · P0 · Integration gate (branch merged to the release line)
- Requirement: Merged work MUST pass the change gate and, in addition, L4 concurrency, the full L2 run at the recommended long-run size, L9 automated accessibility, L10 scenario tests QA-017 to QA-026, L11 subset (migration from the latest fixture and a backup-restore run), L12 export tests, and L13 build for each DEC-003 target.
- Acceptance criteria:
  - All checks pass on the merged commit (CI record).
  - Any scenario test that is skipped is listed in the change record with a reason.

**QA-039** · P0 · Release gate
- Requirement: A release candidate MUST pass the integration gate and, in addition: full migration fixtures (QA-027), restore drill record (QA-029), manual accessibility review (QA-035), L14 exploratory session records, L15 performance results on recorded reference hardware, L13 run smoke tests on each DEC-003 target or a documented reason for each target not run, SEC-033 independent security review record, OPS-026 release notes, and checksum and bill of materials (OPS-035).
- Acceptance criteria:
  - Each item exists and is linked from the release record (release check).
  - Zero open P0 defects that fail a P0 requirement in [09](09-security-privacy.md), [10](10-governance-operations.md), [11](11-deployment-operations.md) or this document (release check).
  - Zero failing ledger invariant tests (QA-001, QA-002, QA-003).

**QA-040** · P0 · Quality thresholds
- Requirement: The following thresholds apply. Values marked "pending DEC-023" are recommended defaults that the product owner MUST confirm or change through a recorded decision before the release gate; the gate MUST NOT pass with an unconfirmed value.
  - Ledger invariant failures in any run: zero (absolute).
  - Authorization matrix mismatches: zero (absolute).
  - Tests of P0 requirements failing: zero (absolute).
  - Branch coverage of the posting, balance and credit-limit code: recommended at least 90 percent, pending DEC-023. Coverage is a signal; it does not replace QA-001 to QA-007.
  - Latency and throughput: targets are set on recorded reference hardware, pending DEC-023. No latency figure is claimed until measured.
  - Login response time difference for existing and non-existing accounts: threshold set in SEC-005, pending DEC-023.
- Acceptance criteria:
  - The release record lists each threshold, its value, and its decision reference (documentation check).

**QA-041** · P1 · Test determinism
- Requirement: Tests that depend on time MUST use an injected clock. Tests that depend on randomness MUST record their seed. Tests MUST NOT depend on external network services.
- Rationale: Flaky tests hide real defects and are often ignored.
- Acceptance criteria:
  - No test calls the system clock directly outside the clock adapter (static check).
  - A failing randomised test reports its seed and reproduces with it (test).

## 10. Traceability and evidence

**QA-042** · P0 · Traceability matrix
- Requirement: A traceability matrix MUST map every P0 and P1 requirement in [03](03-domain-model.md) to [11](11-deployment-operations.md) and this document to at least one automated test, documented inspection or drill. Each matrix row MUST name the test identifier, layer, and last result with its date and build.
- Rationale: Verification evidence is required; requirements without tests are assumed to be unverified.
- Acceptance criteria:
  - Every P0 requirement has at least one row (documentation check).
  - No row points to a test that does not exist (cross-check).
  - The matrix is regenerated or reviewed for each release (release check).

**QA-043** · P1 · Test data
- Requirement: Test fixtures MUST be synthetic. Fixtures derived from any real data MUST be anonymised under [09](09-security-privacy.md) SEC-014 and MUST NOT be committed unless the anonymisation has been reviewed.
- Rationale: Test repositories are widely copied.
- Acceptance criteria:
  - A scan of fixture files finds no real personal-data pattern (automated scan).

**QA-044** · P1 · Evidence retention
- Requirement: Test reports, gate records, drill records and the traceability matrix MUST be kept with each release for at least the release's supported lifetime, recommended to be one year after release end-of-support.
- Rationale: Evidence is needed for audits and incident reviews.
- Acceptance criteria:
  - Each release record links to its evidence (release check).

**QA-045** · P0 · Monetary scale, pending proposals and limit boundaries
- Requirement: Tests MUST prove that network creation fixes the meaning of stored monetary configuration, that acceptance re-checks the current effective limit after a limit change while a proposal is pending (DOM-014), and that LED-5 behaves correctly at and beyond the limit boundary.
- Rationale: A scale reinterpretation or stale capacity check can change the meaning or safety of a committed amount.
- Acceptance criteria:
  - After network creation, any change to the decimal scale is refused, including on an otherwise empty network; initial limits and maximum amounts retain their original unit meaning. A policy update that keeps the same decimal scale remains allowed (test).
  - Creation atomically stores the chosen decimal scale and monetary settings; a failed scale-change attempt leaves all settings unchanged (test). Concurrent updates that preserve the scale do not alter the unit meaning of stored amounts (test).
  - If the effective limit changes while a proposal is pending, acceptance is refused without postings when it would worsen an account's below-limit position; the proposal remains pending and retryable if the policy later permits it (test).
  - An incoming posting that partially improves an already below-limit balance is allowed, while a later debit that would worsen that position is refused with no entries or balance change (test).
  - A reversal cannot exceed the original transaction's remaining reversible amount; a refused excess reversal leaves the original, entries and balances unchanged (test).

**QA-046** · P1 · Historical balance uses an inclusive timestamp cutoff
- Requirement: Tests MUST verify FR-054 against entry `posted_at` timestamps in one read snapshot; ledger sequence is trace metadata and MUST NOT substitute for the timestamp filter or split equal-timestamp entries.
- Rationale: A historical balance must represent the requested instant even when multiple postings share a timestamp or the clock moves backward.
- Acceptance criteria:
  - Entries exactly at the requested instant are included as a complete timestamp tie set; an entry after the instant is excluded (test).
  - With a clock rollback that gives a higher-sequence entry an earlier `posted_at` than a lower-sequence entry, inclusion follows the timestamp cutoff rather than a maximum-sequence prefix (test).
  - Pending proposals do not affect the result; a reversal or adjustment affects it only at or after its own posting timestamp (test).
  - A posting timestamped before network creation after a clock rollback is still included when it satisfies the cutoff; return zero only when no account entries in the snapshot satisfy `posted_at <= as_of` (test).

---

## 11. Open questions

1. Concrete values for QA-001 run sizes, QA-007 interleavings and coverage threshold (DEC-023).
2. Choice of property-based testing library, browser automation and accessibility checker (recorded in [13](13-assumptions-risks-decisions.md) when selected). Resolved as built: standard Go testing, in-house randomised tests (DEC-071).
3. Accessibility conformance level and supported screen reader and browser combinations (DEC-024).
4. Vulnerability threshold for dependency scans (SEC-029). Resolved by owner decision 2026-12-03: severity is not used. A vulnerability in code the module actually calls (a govulncheck symbol-level finding) fails CI. A vulnerability only in a required module or imported package that is not called prints a warning and does not fail. A no-fix-yet called finding may be waived in `.github/vuln-waivers.json` (vulnerability ID `GO-YYYY-NNNN`, reason, expiry date `YYYY-MM-DD`): an unexpired waiver passes with a printed notice, an expired or malformed waiver fails CI, and waivers are reviewed at each release. Built in `scripts/check_govulncheck.py` and tested by `scripts/test-govulncheck-gate.sh`.
5. Reference hardware for performance claims (DEC-023).
6. Independent security review scope, provider and timing (SEC-033).
7. Whether scenario tests QA-017 to QA-026 must also run on each supported platform or only on the primary platform.
