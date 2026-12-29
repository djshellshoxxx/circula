# Circula current work

## 2026-12-24 Pacific: operator readiness (E17 preflight, E05 backup health, E01 configuration)

- [x] E17: `circula migrate -preflight` rehearses pending migrations on a private copy; the database is opened read-only (OPS-023, `TestMigratePreflight`).
- [x] E05: `circula backup-status` reports freshness and restore admission checks for the newest backup; operator CLI only, no web or API view (OPS-018, `TestBackupStatus`).
- [x] E01: `serve -check-config` and serve start-up validate TLS files and the audit mirror path before the database is opened (OPS-007, `TestCheckConfigRefusesUnloadableTLS`).
- [x] Stress and security testing of E17 (`migrate -preflight`), E05 (`backup-status`), and E01 (`serve -check-config`) completed in `cmd/circula/ops_readiness_stress_test.go` (`TestOpsReadinessMigratePreflightSecurityAndStress`, `TestOpsReadinessBackupStatusSecurityAndTamper`, `TestOpsReadinessCheckConfigSecurityBoundaries`), hardening symlink and audit-mirror writability refusals in `preflight.go`, `backup_status.go`, and `tls.go`.

## 2026-12-21 Pacific: onboarding checklist (E03) and policy change history (E09)
- [x] E03: dashboard "Get started" checklist, shown only while a step is open (active listing, a trade, recovery codes; terms always accepted); existing reads only. `TestE03OnboardingChecklist`.
- [x] E09: `/n/{slug}/admin/policy` lists the last 10 stored policy versions and the latest change as before/after rows (stored log, GET only; no changed-by column as the log stores none). `TestE09PolicyRecentChanges`.

## 2026-12-21 Pacific: admin network health page (E11 credit exposure, E16 capacity bands, E19 circulation)

- [x] `GET /n/{slug}/admin/health` (admin only, read-only): network sums of balances in credit and in debt with an exact offset check, members within 10% of / at their credit limit, active members by share of effective limit in use (under 50%, 50 to under 90, 90 or more, no limit; limits via `Account.EffectiveLimit`, thresholds are `service.Health*` constants), and completed-trade count, exact total, reversed part and distinct members for 7 and 30 days. Counts only, no names. One read-only aggregate `CirculationTotals`; no tables, migrations, ledger writes or JS. `TestAdminNetworkHealthAggregates`, `TestHealthUsedAtLeastExactEdges`, `TestCirculationTotalsWindowAndNetwork`, `TestAdminHealthPageAggregates`; SEC-004 inventory lists the new GET.

## 2026-12-21 Pacific: member privacy summary (E07) and account security summary (E12)

- [x] `GET /n/{slug}/privacy` (E07): viewer-only read of accepted terms version (`CurrentTerms`), links to own history export and erasure (erasure only once departed), static admin-visibility text. No deferral status shown: no member-facing service read exists. `TestE07PrivacyDashboard`.

- [x] `/account/security` (E12): summary block linking sessions, recovery codes (count from existing `MFAStatus`), MFA section and password. `TestE12SecurityCentreSummary`. SEC-004 inventory updated for the new GET route.
## 2026-12-21 Pacific: read-only dashboards (E10 dispute overview, E20 network picker summary)

- [x] E10: `/n/{slug}/admin/reports` opens with dispute counts by real status (open, under review, decided-not-posted, decided, withdrawn), decisions that ordered a reversal, and open cases past the response deadline / decision target (policy bound at opening). Counts only, no names; one read-only aggregate `DisputeCounts` (`TestDisputeCountsByStatusAndNetwork`, `TestAdminDisputeSummary`, `TestAdminDisputeOverviewOnReportQueue`).
- [x] E20: the network picker (`/`) shows the viewer's own role and exact balance per network when they belong to several (`TestNetworkPickerShowsOwnRoleAndBalance`). No tables, migrations, ledger writes or JS.

## 2026-12-21 Pacific: member read views (E13 listing price filter, E04 dashboard trade summary)

- [x] Listings page: inclusive lowest/highest price filter in minor units (`ListingFilter.MinPrice/MaxPrice`, read-only SQL clause, GET only); bad or inverted limits are explained and filter nothing; pager keeps canonical limits. No category/tag exists in the listing model, so none is offered. `TestListingPriceFilter`, `TestListingPriceFilterPagination`.
- [x] Dashboard: viewer-only count and total of trades received and paid in the last 30 days, net of reversals, from the existing member history read (bounded scan, partial-history note). No new tables, ledger writes or economic rules. `TestDashboardActivitySummary`.

## 2026-12-11 Pacific: proposed incentive engine, pure core and simulator (not wired)

Source: draft [PR #163](https://github.com/djshellshoxxx/circula/pull/163) (`docs/specs/expanded`, unadopted; its own text says to review namespaces and defaults before adoption). Nothing below is activated, called by a service, API or page, or backed by a migration.

- [x] `internal/econ`: bounded weight controller (EWMA 2/15, deadband 200 bp, 500 bp step cap, seven-window warmup, cohort floor 20, guardrail and pause only hold or lower, replay-safe input hash), reward floor with member/category/budget caps over exact big-integer products, in-memory budget invariant. Purity test bans floats, clock, randomness, I/O and project imports. 12 controller/reward/budget mutants were each killed by a test; `FuzzStep` added to the CI fuzz job.
- [x] `internal/econ/sim`: offline, seeded, counter-based generator, so paired runs share one random world; ledger model checked after every posting; strict JSON scenario loader; injected-fault tests prove the checks can fail. Finding: a calendar pair window let circular rings earn again at every window boundary; the rolling window is pinned by `TestRingsDoNotEarnAgainWhenTheWindowTurns`. The ABU rules in the sim (two counterparties, three rewarded trades per pair per rolling 30 days) are candidates to put in the spec, not approved values.
- [x] Independent review of the above found nine defects (rewards-share overflow at the money limit, a config field that acted like a bool, trailing-data and size-limit gaps, a step cap that truncated to zero for tiny weights, a hash that ignored policy content, two tests that could not fail, a fault that could silently not fire); all fixed with tests and re-mutation-checked.
- [ ] Owner: adopt or amend the expanded specs (PR #163), settle namespaces (ECO, RWD, SIM, ABU) against existing IDs, and decide funding, caps, targets and the activation gate. Until then no behaviour may be enabled.
- [ ] After adoption: reward service and store (`reward_event`, `budget`, `controller_run` tables, atomic with the posting and the audit), shadow-mode scheduler, abuse eligibility with reviewer release, `/rewards/me` read API, the scenario matrix of the SIM design (100/1000/10000 members, 20 seeds, adverse cases), concurrent final-budget-unit and crash-between-writes tests against the real store.

## 2026-12-11 Pacific: PR #156 independent-review follow-ups (low)

- [x] Reinstating a suspended member who holds administrator authority only through a live break-glass grant now needs lasting authority (reviewer finding; `TestCIRFND03BreakGlassCannotReinstateSuspendedBreakGlassGrantee`).
- [x] `equalizeArgonParams` (`internal/service/password.go`) counts cost as memory x time and ignores Threads, so a legacy hash with another thread count can keep a wall-time difference from the unknown-login dummy pass. Fixed in PR #175 (`internal/service/password.go`, `internal/service/password_equalize_test.go`): only subtracts time when Threads, KeyLen, and MemoryKiB match; otherwise runs a full target-parameter pass.
- [ ] Invitation double-submit (`internal/service/join.go`): when the first response is lost, the duplicate path returns 409 and the first invitation stays valid with a token nobody holds. Say so in the message or revoke on duplicate (owner UX choice).

## 2026-12-03 Pacific: PR #151 consolidation, audit and Core features

[Audit record](audit/AUDIT-2026-12-03.md) · [branch triage](consolidation/BRANCH_TRIAGE_20261203.md)

- [x] Integrate PR #149 and PR #150; repair #149's gitleaks and golangci-lint G120 failures.
- [x] Triage every remote branch; merge the eight UX-047 evidence-only branches; leave held and future-module work.
- [x] DAT-048: record golden migration duration per release (release workflow asset, release-gate evidence).
- [x] SEC-002: optional offline breached-password list, fail-closed lookups, fuzz target.
- [x] Fix audit findings (self-erasure step-up, idempotency eviction, pager escaping, Argon2 bounds, backup move, web defaults).
- [x] Fuzz all targets, add five targets and a hotspot stress test; no production defect found.
- [x] Local QA: full Go suite (17 packages), race on `pwlist`, `api`, `web`, `httpx`, `store` (563 s), `cmd/circula` (353 s) and `service` (1032 s, with a 45-minute timeout; the default 10 minutes is too short locally) with no data race, CI-pinned golangci-lint v2.15.0, gitleaks v8.28.0, govulncheck, hygiene, traceability, live breached-password smoke, full Playwright suite (600 passed; the one failure, an ambiguous self-erasure password label, fixed and `security.spec.js` re-run 9/9).
- [x] OPS-009 built: secret-canary scan of database, WAL, backups, manifests and anchors; config-file secret refusal names the key without its value.
- [x] ARC-010 (still partial): [trust-boundary checklist](security/trust-boundaries.md) with a citation test; TB1/TB2 fuzz targets assert no state change for refused input and a clean ledger after accepted commands; gaps listed in the checklist.
- [x] SEC-029/OPS-035: `scripts/test-gosum-tamper.sh` and `scripts/test-scan-release.sh` in the CI lint job. SEC-021 documented in 11 and built. DAT-032 built. UX-028 empty-state guard test and propose-form empty notice. Stale UX/VIS status notes refreshed.
- [x] SEC-026 was built in this session by mistake and reverted before merge (`2e7fc93`) while policy-held (#86/#94). Superseded: the owner lifted the hold on 2026-12-03 and it was ported from #94 (see below).
- [ ] Qualify the final #151 head on all nine hosted jobs, merge normally and verify resulting main.
- [x] Owner decisions of 2026-12-03 ([DECISIONS section 5](DECISIONS.md#5-owner-decisions-of-2026-12-03)): DEC-014/A3-F02 break-glass scope, API-067a token revocation, SEC-011 options C/A.1/B.1, DEC-006 (Argon2id t=6, offline list), SEC-029 called-vulnerability gate with waivers, GOV-022 amended (backup/restore; import before hosted launch). All built and tested locally.
- [x] SEC-026 built after the owner lifted the hold: ported from #94 (`c156eb8`) with the owner's rules (default off, admin-tuned thresholds, hidden from named members, admin `full` export only, 90-day retention after resolution and after the counting window ends, erasure deletes). #86/#94 remain open for the owner to close.
- [ ] Counsel: break-glass notice "where legally permitted" (DEC-014); whether SEC-026 signals belong in the subject's own export.
- [x] DEC-006 re-hash on sign-in built (`3534898`); `scripts/argon2calibrate` added for the server benchmark (`51a6a55`).
- [ ] DEC-006: the owner runs `argon2calibrate` on the actual one-vCPU, 1 GB server before release and reports the recommendation.
- [x] Break-glass follow-ups: second operator on the administrators' operator access page; `reset-mfa`/`unlock` for administrators need a live session; [operator access policy](platform/operator-access.md) drafted.
- [ ] Before a hosted launch: technical two-person enforcement for break-glass; the owner adopts the operator access policy.
- [x] GOV-022 per-network import before a hosted launch or any public no-lock-in claim (built in PR #175: `internal/netimport/`, `cmd/circula/import_network.go`, `cmd/circula/import_network_test.go`).
- [ ] Test gaps found by the 2026-12-03 status-note refresh — completed items from PR #175 and `aa89ca0`:
  - [x] SEC-019 seeded-canary scan of audit storage and views (`internal/service/sec019_audit_canary_test.go`, PR #175).
  - [x] QA-016 audit-event count and zero ledger change for every refused approval (`internal/service/qa016_qa022_gov018_per002_test.go`, PR #175).
  - [x] QA-022 member notice before a limit reduction takes effect (`internal/service/qa016_qa022_gov018_per002_test.go`, PR #175).
  - [x] SEC-005 unknown-invitation and used-token messages identical (`internal/service/invitation_uniform_test.go`, `sec005_invitation_uniform_test.go`).
  - [x] PER-021 next-action wording for each named empty state (`internal/web/per021_empty_states_test.go`, PR #175).
  - [x] GOV-018 write-off visible in the change log (`internal/service/qa016_qa022_gov018_per002_test.go`, PR #175).
  - [x] PER-002 audit event for a refused reviewer-conflict decision (`internal/service/qa016_qa022_gov018_per002_test.go`, PR #175).
  - [x] DOM-036/DOM-038 audit event of an administrator reversal and of a dispute decision (`internal/service/audit_actor_test.go`).
  - [x] UX-023 inputmode on listing price and setup amounts (done 2026-12-11).
  - [x] ARC-022 end-to-end log scan for member e-mail addresses and named-member amounts (`internal/web/arc022_log_pii_test.go`, PR #175).
  - [x] FR-095 byte-for-byte export fixture (`internal/service/fr095_export_determinism_test.go`, `aa89ca0`).
  - [x] OPS-014 backup timestamp, database/WAL size, uptime and schema-version metric series (`cmd/circula/ops014_metrics_series_test.go`, `aa89ca0`; `cmd/circula/ops014_metrics_migrate_test.go`, PR #175).
  - [x] OPS-010 backup-key rotation (`cmd/circula/ops010_key_rotation_test.go`, `aa89ca0`).
  - [x] OPS-026 `check-release-notes.sh` (`scripts/test-check-release-notes.sh` in CI).
  - [x] SEC-004 browser cross-origin refusal (`internal/web/security_test.go`, `internal/web/hardening_test.go`), web GET read-only inventory (`internal/web/sec004_get_readonly_test.go`), and API GET read-only inventory (`internal/api/sec004_api_get_readonly_test.go`, PR #175).
  - [x] SEC-014 optional fields marked optional (`internal/web/sec014_optional_fields_test.go`, PR #175).
  - [x] QA-004 system-account exemption named (`internal/service/qa004_system_exemption_test.go`, `aa89ca0`).
  - [x] QA-011 ledger-posting contention (`internal/service/qa011_contention_test.go`, `aa89ca0`).
  - [x] QA-043 `cmd/` and script tests scanned, planted-address self-test in CI.
  - [x] UX-027 guard against silently disabled controls (`internal/web/ux027_disabled_controls_test.go`, PR #175).
  - [x] DOM-025 audit events for setting/clearing default flag (`TestDOM025DefaultFlagSetAndClearWriteAuditEvents`) and spec statement reconciled to the implemented member percentage-threshold weekly warning; QA-020 e2e exact-limit trade + 1-minor-unit-over refusal (`e2e/tests/credit-limit.spec.js`, `internal/api/trade_test.go`); OPS-004 synthetic staging refresh PII scan (`cmd/circula/ops004_staging_refresh_pii_test.go`); OPS-024 whole upgrade sequence (`cmd/circula/ops024_upgrade_test.go`); OPS-010 backup HMAC `backup-key` rotation (`TestOPS010BackupHMACKeyRotation`); VIS-001 multi-line scan (`internal/web/vis001_copy_guard_test.go`); QA-041 all 41 baseline files migrated off direct `time.Now` (`internal/testutil/testdata/time_now_baseline.txt` is now empty).
  - [x] FR-095 bounded export size/duration completion (`export-max-bytes`/`export-max-duration`, pre-spool CPS-014 authz, `getExport` re-authz, minimal disclosure, Prometheus/log operator status; `fr095_bounds_test.go`, `fr095_export_bounds_test.go`, `fr095_export_config_metrics_test.go`), ARC-016 graceful shutdown posting completion/rollback (`cmd/circula/grace.go`, `serve.go`, `internal/store/sqlite.go`, `arc016_shutdown_posting_test.go`, `arc016_commit_cancel_test.go`), and unique PR #174 GOV-018/QA-022/QA-016/PER-002 audit projection donor assertions (`internal/service/pr174_donor_audit_projection_test.go`). Remaining unique #174 assertions ported 2026-12-21: QA-011 seeded sustained hot-account contention (`TestQA011SustainedContentionOnHotAccount`) and QA-022 default-limit reduction change-log/notice boundary (`TestQA022LimitReductionNoticeReachesMemberBeforeItTakesEffect`); the rest of #174 (QA-004, DOM-025, FR-095 golden, QA-041 baseline) is already on the tree. FR-095 remains partial until product sets OQ-FR-3 thresholds; ARC-016 posting completion/rollback is focused-tested only (broad qualification deferred).
  - [x] QA-041 seed-report static check (`internal/testutil/seed_report_test.go:TestQA041RandomisedTestsReportSeed`, empty baseline; `TestQA041SeedDetectorSeesPlantedViolations`); seeded service tests now log their seed (`internal/service/ledger_property_test.go`, `ledger_prop_test.go`, `qa001_sequences_test.go`, `export_reconcile_test.go`, `loadtest_test.go`, `stress_hotspot_test.go`, `stress_test.go`, `qa007_oversubscription_test.go`).
  - [ ] Still open: owner/counsel/manual/external gates (incl. OQ-FR-3 product export thresholds and DEC-016 RPO/RTO).
- [x] Small product defects found by the refresh: SEC-018 erasure blocked by an open dispute is now recorded as deferred (`internal/service/erasure_deferred.go`, `internal/service/sec018_erasure_deferral_test.go`, `aa89ca0`); UX-026 no-unprompted-focus warning, PER-016 blocker links, and PER-013 `balance.no_credit_available` wording (PR #158); OPS-023 pre-commit verification (`internal/store/migrate.go`, `migration_integrity.go`) plus explicit `circula migrate` structured logging/metric emission and `QA-027` (`cmd/circula/ops014_metrics_migrate_test.go`, PR #175).
- [x] Spec corrections aligned: DOM-025 reconciled to member percentage-threshold weekly warning on 2026-12-20. (DAT-012, DEC-040, API-056, PER-012 -> QA-018, and PER-014 -> QA-021 aligned on 2026-12-10.) Owner choices remain open: SEC-028 plaintext backups when no key is configured; SEC-032/DEC-011 open self-joins receive a grant after confirmation.
- [ ] Confirm the first hosted CI run of the SEC-029 gate steps.

## 2026-12-02 Pacific: recovered core and form corrections

[PR #149](https://github.com/djshellshoxxx/circula/pull/149) reuses the existing
`codex/complete-api-features` branch. The [source and qualification record](qa/core-recovery-and-form-corrections-2026-12-02.md)
distinguishes recovered work, new corrections, completed checks and unavailable
local runtime evidence. The live task `CORE-owner-request-20261202-fe4ccc` in the
[coordinator](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json)
owns this candidate and records subsequent published-head/main results.

- [x] Recover the unique API branch and all released API, branding, browser-reader and export-fixture repairs; reproduce the exact saved combined tree.
- [x] Independently review membership preconditions, persisted-role comparison, optional-body contract, Git-root isolation, and the CDL privacy/accessibility repair.
- [x] Correct operation-specific network form errors, immutable listing-kind redisplay, and malformed closure notice input; add HTTP and browser regressions and independently review the source.
- [x] Preserve the stopped native build attempts as unexecuted tests, and complete available Python/Node/static/traceability checks.
- [x] Repair shared POST decoding before implicit CSRF parsing can drop malformed fields; add raw-form no-side-effect regressions and independently review the final source.
- [ ] Complete all applicable final-head hosted gates and normal serialized integration; verify resulting main separately.

This is a source checkpoint. Do not repeat the recovered implementation or claim
the earlier candidate's checks qualify a later head. The separately owned L9
sync successor is unchanged; #83/#85/#86/#94/#107, all fifteen future modules,
manual/external review, licence and release decisions retain their existing holds.

## 2026-12-01 Pacific: L9 final WAL truncate qualification (in progress)

The bounded next storage slice targets a failed final WAL truncate after an
already committed trade. This is missing failure-mode qualification; no new
production defect is established. L9 remains PARTIAL.

- [x] Recover the existing committed-trade checkpoint fixture; its source branch is already an ancestor of current main.
- [x] Independently inspect pinned SQLite 1.63.0/libc 1.80.1 callback ABI, error mapping, checkpoint ordering and restoration requirements.
- [x] Prove an isolated, one-shot native VFS hook reaches the actual WAL descriptor at length zero and produces real SQLITE_IOERR_TRUNCATE.
- [x] Verify committed nonvolatile SQL state, WAL preservation, restart, same-key replay, healthy checkpoint and second-reopen integrity/ledger/audit invariants.
- [x] Complete harness sensitivity, focused normal/race and repeated qualification; independently audit the exact tested files.
- [ ] Publish and integrate only after final-head checks pass; record resulting-main qualification separately.

Owner: the [live coordinator](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json).
Source base: 28caef7b0db59a3133df044cb4b3ce21cc296bc9. The original checkout's
README/demo work is preserved in a separate checkout.


## 2026-12-01 Pacific: shared join-terms correction

[Source, acceptance and remaining gates](qa/join-terms-correction-2026-12-01.md).
Published heads, integration order and later CI outcomes are maintained in the
[live coordinator](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json).

- [x] Reproduce missing checkbox targeting and discarded same-version consent in invitation, open and approval joining.
- [x] Correct checkbox targeting/ARIA and retain only affirmative, same-version consent without a terms error.
- [x] Reproduce publication during invitation redemption and reload current terms after refusal.
- [x] Verify refusal side effects, exact version-2 acceptance, membership status, retry, invitation privacy, joining limits and CSRF with the final bounded race selection.
- [x] Independently review the exact implementation and browser scenario; preserve both failing baselines and passing evidence.
- [x] Integrate prerequisite #146 at e6ebcbe8 after its seven applicable source checks passed; track resulting-main native checks separately.
- [x] Diagnose the hosted browser failure from the job log and independently review both exact canonical dashboard-path corrections.
- [x] Execute the corrected browser scenario in passing final-head CI run 46651062079.
- [x] Qualify repaired head 4bc1e94 with all seven applicable checks and normally merge at 28caef7; verify exact resulting tree and source ancestry.
- [x] Verify resulting main28caef7 in run46657537073: all nine jobs passed on attempt1, including native Linux/Windows/macOS.

These open items describe the checked-in source checkpoint; consult the live
record before treating them as unfinished. The prior full web/messages race
result applies to frozen #146, while this successor has its own bounded local
acceptance. UX-022/038/047 and the broader release gates remain partially qualified.

## 2026-12-01 Pacific: source checkpoint for essential validation

[Acceptance and current-state analysis](qa/essential-validation-2026-12-01.md).
Live completion/ownership is maintained in the
[coordinator record](https://github.com/djshellshoxxx/circula/blob/automation/circula-coordinator/state.json).

- [x] Refresh actual main, both non-held PRs and the released coordinator; preserve existing work.
- [x] Independently review and normally merge #145 after seven applicable source CI passes; verify its exact resulting tree/ancestry.
- [x] Compose existing #146 with main, retaining all catalogue additions and original source history.
- [x] Reproduce and correct the stale announcement replacement selector's missing correction/error associations; verify safe retry and unchanged request protections.
- [x] Complete the exact title-control catalogue detail and verify actual HTTP routing with a distinct temporary catalogue marker.
- [x] Add policy-routing fault-detection checks and a browser scenario for stale replacement, error navigation and retry; obtain independent source review.
- [ ] Qualify the final published #146 head with all applicable CI jobs, including the new browser scenario, and integrate normally when eligible.
- [ ] Verify actual-main qualification and record the final outcome/next unclaimed Core task in the coordinator.

The final two checkboxes describe this checked-in source checkpoint; consult the
linked live record before treating them as unfinished. UX-047 is still partial;
policy holds and future-module holds are unchanged.

## 2026-11-29 UTC: shared-page display zone and announcement validation

[Acceptance, exact source identities and execution evidence](qa/UX047-followup-integration-2026-11-29.md).

- [x] Compose the independently reviewed four-file display-zone correction
  `2c1b5a6208d86d80ef98ba4847479bacbc8fa2bf` on maintenance candidate
  `1128db8a8c7b321c1ebf3d2e4ec1835f6ef2084e` with a normal merge preserving
  both parents. Preserve the reviewed implementation and test blobs exactly.
- [x] Retain the three genuine failing-baseline HTTP regressions and their
  corrected passes, plus 23 affected web and four message race-test passes.
- [x] Normally merge independently reviewed announcement source `1e30dc6` while
  retaining its five exact implementation/test blobs. The Message error label
  is form-scoped; the exact known body-length detail uses the catalogue. Preserve
  Terms text, escaped values, original field identifiers and service/API rules.
- [x] Qualify the new combination with bounded affected HTTP race tests against
  SQLite 1.63.0; regenerate and check deterministic requirement traceability.
- [x] Integrate combined #140 directly to `main` at
  `a6a8231947bcc90ea28914a282067678df7b2a88`. Its tree exactly matches qualified
  `1128db8`; all seven applicable candidate jobs passed and all original
  #140/#141/#142/#143 heads are preserved. No intermediate #143 merge is needed.
- [x] Merge that actual-main history into this follow-up without changing its
  source tree. Both original source parents remain preserved.
- [x] Record the coordinator's verification that every original/final
  #140/#141/#142/#143 source commit is preserved in main. Their current provider
  dispositions remain the coordinator's record; branch-name retention is not claimed.
- [ ] Finish actual-main Linux/macOS race qualification in
  [run 46241577603](https://github.com/djshellshoxxx/circula/actions/runs/46241577603).
  Seven of nine jobs have passed, including native Windows and browser checks.
- [ ] Publish this follow-up to `main`, verify all
  applicable final-head checks, then normally merge and record actual-main
  qualification. Never merge it into a feature base.

The coordinator owns publication and integration under the owner's
existing authorization. Earlier generic STOP, merge-permission and ownership
checkpoints are historical where superseded here. Browser execution was not
performed for this follow-up; local focused results do not qualify every suite.
UX-047 remains partial. Held #83/#85/#86/#94/#107, SEC-026/GOV-021 choices, all
fifteen future modules, and licence/locale/manual/external/release/deployment
decisions retain their gates.

## 2026-11-28 Pacific: consolidated UX-047 integration (#142 / #143, historical source checkpoint)

[Combined source review and local checks](qa/UX047-combined-integration-2026-11-28.md).

- [x] Verify #144 merged at `fc34afbe96da80d4b03690e83037bc01ba4d619f` and
  [actual-main run 46139205212](https://github.com/djshellshoxxx/circula/actions/runs/46139205212)
  passed all nine applicable jobs on attempt 1. Its product and qualification work is complete.
- [x] Compose the existing #142 inbox wording and #143 session-expiry changes with
  that main, preserving both source heads and resolving only overlapping handoff text.
- [ ] Qualify the final combined candidate at its exact source/tree with independent
  review and every applicable CI job; do not substitute either original source pass.
- [ ] Normally merge the qualified existing PR under the owner's current authorization,
  verify both source heads in main, reconcile their PRs and verify actual-main checks.
- [x] Complete the proven shared title-length catalogue gap with exact field/detail
  matching and real listing create/edit HTTP regressions. Focused race checks and
  independent source review passed; unknown text, escaping, English and service/API
  behavior are preserved. Final combined hosted qualification remains pending above.

The integration coordinator owns the combined #143 workstream and shared handoff
files. Earlier generic merge-permission/ownership checkpoints below are historical.
UX-047 remains partial; five policy-held PRs, fifteen isolated future modules, and
locale/manual/external/licence/release/deployment decisions retain their gates.

## 2026-11-27 Pacific: session-warning expiry presentation (UX-047 / UX-024)

The bounded current slice on `fix/ux047-session-expiry-text-20261127` starts from
`3faeed76c41467a75b09bc75e7185a98a92f8219`. Session warnings now consume
catalogue-formatted server expiry text where viewer context is available;
the extension route explicitly loads the saved display zone. Numeric expiry,
timers, authentication and CSRF retain their contracts. Nil-viewer pages retain
an explicit UTC fallback; broader selected-zone wiring remains an assessment.

The [source qualification](qa/UX047-session-warning-2026-11-27.md) records two failing Node regressions,
26 passing corrected helper tests and the added native Go regressions.
Go/compiler/browser execution is unavailable locally; exact-head CI is required.
Keep this slice active until native gates are verified. #142 is independently
qualified but remains draft under its separate owner merge-authorization gate.
Do not duplicate its owned inbox work or any completed #130–#139 slice.
UX-047 remains partial; locale/manual/external/policy and future-module gates stay open.

## 2026-11-26 Pacific: platform-suspension inbox wording

UX-047 remains partial. The current bounded continuation is
`fix/ux047-platform-notice-categories-20261126`, from `main@3faeed76`.
It presents the four known platform-suspension categories through the existing
English catalogue while preserving reasons, stored history and API responses.
The [source qualification](qa/UX047-platform-notices-2026-11-26.md) records the
regression, local race/build checks and independent review. Complete the
resulting PR's current-head gates before seeking owner merge authorization.
Do not repeat #130–#139 or change the five policy-held PRs or future modules.

## 2026-11-23 Pacific: unit-suffix continuation (#133, historical)

The completed #130 precision and #131/#132 quantity/native qualification slices
are not repeated. Starting main is `9cb4cc0250db487d6fd4760227ce906c4ea5f58f`,
qualified by Core run 45259862932 (all nine jobs, attempt 1). Its final evidence
is on preserved commit `547d24b62a6b23ab2c8d9851e23d4a4e152182f8`.

The single active partial feature remains UX-047. [Draft #133](https://github.com/djshellshoxxx/circula/pull/133),
`codex/ux047-unit-suffix-20261123`, externalizes only the existing English
currency-unit suffix. Exact fixed-point singular selection, existing-s handling,
amounts, names and contextual escaping remain unchanged; no new morphology or
locale policy is selected. Native regression-only source
`3d3e7e059e2a694709f99d7414322870db69814b`, run 45272197441, job 138034623179,
failed the new catalogue contract with `unknown UI message: unit.plural`.
The full race step did not run after that focused failure.

The corrected source requires focused and full exact-head CI, independent diff
review and separate actual-main qualification before completion. Read the
[current acceptance/traceability record](qa/UX047-unit-suffix-2026-11-23.md)
and #133's maintained PR description before acting. If #133 is incomplete,
finish this same slice; once merged and fully qualified, do not repeat it and
use a fresh investigator for another bounded UX-047 gap. UX-047 is not complete.
Held policy PRs, SEC-026/GOV-021 decisions and all fifteen future modules remain
untouched. No release/deployment/licence or history changes are authorized.

## Previous source checkpoint (historical)

Updated 2026-11-23 Pacific from freshly verified `main@d3c5ce67a252a9111e98729c7b967ecb9cc7cdc8`. UX-047 remains the single active partial feature. Its rules-log correction #131 passed all seven PR jobs and merged; actual-main Windows then reached Go's implicit ten-minute package alarm. The bounded native qualification source checkpoint is [#132](https://github.com/djshellshoxxx/circula/pull/132), source `089c3a196d436e8c3fb4c71d8949e57529b0382a`, with every test retained and an explicit twenty-minute package budget inside the unchanged thirty-minute job. This checked-in pre-CI source checkpoint makes no subsequent passing-result claim. If its maintained provider record remains incomplete, finish the same slice; once merged and qualified, do not repeat it and use a fresh UX-047 investigator. Read the [failure/acceptance note](qa/UX047-native-windows-qualification-2026-11-23.md) and maintained [integration handoff](https://github.com/djshellshoxxx/circula/pull/131#issuecomment-7109225318) before further work. Completed setup/quantity patches, held policy work and all fifteen future modules remain untouched.

## 2026-11-18 integration checkpoint (historical)

The following records preserve the comprehensive audit's original state. Their pending PR and qualification statements are superseded by the current continuation above. The [execution report](audits/CONSOLIDATION_FINAL_REPORT.md) and [earlier execution archive](audit/consolidation-2026-11-17/README.md) remain historical evidence.

- [PR #90](https://github.com/djshellshoxxx/circula/pull/90) preserves source #82, #87, #88, #78 and #89, plus new reviewed repairs and completed source slices. Its final current-head gates are required; it is not a main-branch pass merely because those sources passed. PR #84 was already in the starting main.
- Six requested reports and the 107-ref [branch matrix](audits/BRANCH_CONSOLIDATION_MATRIX.md) record every starting branch disposition. No original refs were deleted or force-pushed.
- [Future-module qualification](audits/FUTURE_MODULE_QUALIFICATION.md): all 15 default race/vet suites and all five explicit SQLite-tagged whole-module race suites passed. PWA Node tests passed 22/22; this environment's browser attempt was blocked before assertions. These results qualify zero production integrations.
- #83 remains an incomplete recovery-policy mechanism. #85 retains its operator-authority gate; its browser fixture is repaired separately in [#91](https://github.com/djshellshoxxx/circula/pull/91). #86 is recovered independently, default off, with visible policy settings and clock/layout fixes; subject-visibility policy and runtime qualification remain.
- Core source repairs cover exact aggregate sums, durable dispute policy binding, recovery proof locks, password HTTP throttling, old-policy defaults and setup precision. Account-session management and setup/join catalogue completion have their own review/test evidence. See [feature status](audits/FEATURE_COMPLETION_STATUS.md); whole-spec and release completeness are not claimed.

## Earlier completed consolidation evidence

- PR #61 merged as `7e97504c` after all seven jobs passed at `cf5abf5c` in [CI run 43952719310](https://github.com/djshellshoxxx/circula/actions/runs/43952719310).

- PR #60 merged after all seven PR jobs passed at `96059bb4` in [CI run 43942206927](https://github.com/djshellshoxxx/circula/actions/runs/43942206927).

- PR #59 merged as `672cddbcc397136b845012836e1190c9c6a89b63` after all seven PR jobs passed at `12175ec348d5234c27e1c72dc8df96a091cd111c`; see [CI run 43930580504](https://github.com/djshellshoxxx/circula/actions/runs/43930580504).

- [PR #56](https://github.com/djshellshoxxx/circula/pull/56) merged core completion after seven passing CI jobs.
- [PR #57](https://github.com/djshellshoxxx/circula/pull/57) merged native-platform fixes and real WAL-write recovery qualification after all nine CI jobs passed, including 579 browser checks.
- [QA-001 execution evidence](qa/QA001-2026-11-16.md): 100,000 distinct sequences and 2,800,700 generated operations passed with no failures, gaps or overlaps.
- Fourteen superseded PRs were closed after verifying their heads are ancestors of main; #55 was automatically marked merged. All branches remain preserved.
- Historical reports remain evidence of their recorded revisions; current remediations and
  qualification limits are in the core audit record.

## Completed engineering in this consolidation

- PER-022 financial-page snapshot timestamps are present without JavaScript; offline or restored-history notices preserve the earlier time and never clear merely because connectivity returns.

- FR-067 stale-proposal attention link and paginated administrator queue, with matching count/age/expiry predicates, authorization and neutral party wording.
- Real Linux checkpoint database-write failure preserves an already committed trade and WAL through restart, idempotent replay, successful checkpoint retry and reopen.

- Optional adjustment links, including dual-control approval, immutable metadata, visible history and
  API/export support; migration 0018 preserves existing export bytes when no links exist.
- Driver-neutral repository contracts with old-store aliases; 43 paired MVP HTML/API operations and
  six explicitly API-only lifecycle/token operations have ledger/audit equivalence coverage.
- Atomic policy revisions, bounded operator-configurable authentication throttles, audited operator
  provisioning and rendered reversal balance reads, and read-only scheduled ledger verification.
- Record UUID validation across HTML/JSON/filter inputs after authorization; strict raw and unknown
  API query validation; required password-change navigation and suspended/departed read links.
- Complete reversal audit targets and independence checks beyond 500 reversals; recovery-throttle
  erasure; structured timestamp markup and destructive migration guards.
- Real SQLite disk-full and Linux WAL-commit write-failure rollback/retry/reopen tests, with explicit
  qualification limits. QA-042 records test layers and real dated per-test outcomes separately from
  deterministic requirement citations.
- QA-001 isolated seed replay, strict disjoint ranges, complete failure fixtures and an explicit manual
  long-run workflow. The full 100,000-sequence non-race run passed on the recorded source; thresholds remain unconfirmed.
- Restore interruption guards and recovery instructions, HMAC-v2 authenticated backup summaries with legacy compatibility,
  complete reversal histories beyond 500 entries, live temporary-proposer approval, and invitation-only join privacy.
- Freeze-safe bounded proposal/adjustment expiry, governance cursor pagination, and signed confirmation
  flows for re-review decisions and adjustment approval.
- Effective administrator read/navigation authorization, scoped-token confinement, exact JSON field names,
  private decoder errors and cookie-free public assets.
- Atomic credit-limit conditional updates, pending-policy-preserving operator edits and login normalization.
- Credential invalidation before restore swap; original closure-export checksum compatibility across migration 0017.
- Integrated the beta follow-up and documentation upkeep. The preserved WIP slices are already in the beta history.
- Export disk spooling, capacity reservations, active expiry, download pinning/revocation and shutdown cleanup
  (`internal/api/export_*test.go`); erasure invalidates affected member and administrator archives.
- Current authorization on cached API responses (`internal/api/replay_*test.go`).
- Immutable history insertion ordering and migration guards (`internal/store/event_order_test.go`,
  `migrate_version_test.go`); no dependence on wall-clock ordering.
- Rapid backup naming, old-name retention and scheduling under clock skew (`cmd/circula/backup_test.go`,
  `jobs_regress_test.go`).
- Independent reconciliation reader (`scripts/test_read_export.py`, actual generated member archives
  in `internal/service/export_schema_test.go`).
- Logout error handling, Unicode throttle cleanup, precise notification erasure, and retryable closure
  final exports (the named regression tests in `internal/web`, `internal/store`, `internal/service`).
- Same-network visibility and equal password-hash work; timestamp-based historical balances are implemented.
- QA-019 decline/expiry through API and HTML forms; optional listing labels; traceability generation/check in CI.
- CI avoids duplicate branch/PR runs; native platforms run on main/nightly/dispatch and opted-in PRs.
  Container evidence is recorded in `docs/ops/container-verification-2026-11-12.md`.

## PR consolidation follow-ups (2026-11-18)

- FNET-204 #67/#80 is combined and repaired on an isolated candidate: signed cursors, expiry/rotation and actor/filter binding are implemented; nil-codec and conflicting-duplicate regressions pass. Key custody, TTL, mute semantics, persistent joins and current-core/provider qualification still gate adoption. See [module evidence](audits/FUTURE_MODULE_QUALIFICATION.md).
- NEW-01 and E-02 are completed by #72 and #71: private leased staging in `cmd/circula/backup_work.go`, exclusive `O_EXCL` copies and untrusted SQLite schema connections. Administrator-notice pagination, threshold validation, security documentation and deterministic erasure coverage are complete (#73–#76); browser freshness assertions handle clock boundaries (#77). The dated [security dispositions](audit/consolidation-2026-11-17/SECURITY-DISPOSITIONS.md) preserve the earlier checkpoint.
- Owner decisions from the archived spec drafts are listed in `docs/archive/specs-historical/README.md`;
  candidate QA backlog there: race matrix R1–R18 and cross-parameter policy rules R1–R13 (from PR #2).
- `future/module-catalog-20261116` has stale per-branch SHAs; refresh it on that branch if it is kept.

## Remaining specification and qualification work

- SEC-026 is implemented on an isolated repaired branch with no automatic trade blocking. It is default off and independent of GOV-021; current-head qualification, subject visibility, threshold authority and retention decisions remain. Existing login/join throttles are not this feature.
- UX-047 remains partial. The English catalogue covers the successive flows documented in [UI messages](dev/MESSAGES.md); the current bounded corrections and exact qualification are recorded in the [follow-up acceptance note](qa/UX047-followup-integration-2026-11-29.md). Further work should start from the integrated source and a bounded gap investigation rather than the historical missing-flow lists. Whole-UI completion is not claimed; translation and locale scope require product confirmation.
- GOV-021 administrator-unavailable recovery is built as its own member-initiated, dual-approved process (`docs/ops/admin-recovery.md`, `docs/audit/consolidation-completion-2026-11/GOV-021.md`), separate from ordinary break-glass, whose second-approver scope stays open (DEC-014, A3-F02). Owner gate (see the design record): SEC-013 addendum decision 7 names the temporary break-glass grant as the only operator rights-changing action while recovery creates a permanent role; typed operator labels do not authenticate two staff; whether a waiting or objection period precedes the second approval; the 7-day expiry value.

- Confirm QA-001 release budgets/thresholds (DEC-023) and reference-hardware performance criteria.
  The 100,000-sequence execution itself is complete; it does not approve a release gate.
- QA-042 remaining inspection/manual/external citations and full acceptance-criterion qualification.
  Source/test mappings and matching dated execution evidence do not prove untested criteria.
- L9 read/fsync/truncate, other device/write failures, checkpoint sync/truncate and uncertain commit outcomes
  beyond the covered disk-full and pre-commit-marker WAL write failure; see the storage qualification note.
- SEC-014/018 retention choices for time zone, last activity and challenge reasons remain documented questions.
- Refresh historical spec status tables only against specific implementation and test evidence.
- First tagged release and deployment qualification; release thresholds and supported pilot jurisdictions.

## Owner and external gates

- Choose the project licence; confirm outstanding policy decisions in `docs/DECISIONS.md` and relevant addenda.
  Several descriptions there predate built mechanisms: MFA, recovery, dual control, break-glass, grants,
  role-specific session lifetimes, policy notices and objections exist. A stale decision row is not a missing feature.
- Break-glass scope (A3-F02 / DEC-014), reviewer-versus-administrator decisions (DEC-072), locale scope (UX-047),
  operator dual-control exceptions (ARC-008), member-limit notice timing (A3-F18), support commitments and
  notice defaults require owner policy confirmation where records remain unresolved.
- Manual screen-reader qualification (UX-056 / QA-035) and independent security review (SEC-033).
- Hosted wiki publishing remains separate from the versioned `docs/wiki` source.

Do not mark the entire specification complete from the 45-row beta feature matrix. Do not treat automated
accessibility checks or AI-assisted security review as completion of the manual/external gates.
