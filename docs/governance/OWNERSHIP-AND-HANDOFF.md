# Governance Ownership, Consolidation, and Handoff

Status: Round 2 consolidation complete (ready for owner review; not merged or pushed).

## 1. Baseline, PR Stack, and Exclusive File Ownership

- **SHA-pinned baseline**: `fa291037c5cbb1d76d8f19ba80466a812760d45c` (PR #195 merge on `main`).
- **PR stack (contiguous migrations `0035` -> `0036` -> `0037`)**:
  1. **Swarm A — PR `#214`** (`d1df9c0`, `b9a8255`, `26ccb86`, migration `0035_distributed_authority.sql`): configurable M-of-N / explicit single-operator authorization policy, operator roster, hash-bound multi-party operator auth requests, narrow revocable member delegations (`SEC-012`), and UX-021 field labels.
  2. **Swarm B — PR `#228`** (`26d3de4`, `56537f6`, `9d99b92`, `21290a1`, migration `0036_community_governance.sql`): GOV-006/GOV-016 policy-change objections, voluntary non-binding community governance proposals, reviewer nominations (48h objection window, voluntary consent, lasting-admin confirmation), conflict-of-interest self-recusal, unified privacy-safe governance history, GOV-021 active recovery term listing, and UX-021 field labels.
  3. **Swarm C — PR `#229`** (`72dc977`, `93ded8d`, `00a349c`, `7d7e338`, migration `0037_emergency_accountability.sql`): 120-minute break-glass session cap, bounded notification delays (<=24h; <=72h only with approved condition), post-emergency accountability reports (>24h overdue tracking), independent operator & lasting-admin reviews, suspension abuse guards, MFA cooldown alignment, and UX-021 field labels.
  4. **Swarm D — PR `#215`** (`7d47280`, `c66964d`, `6767ac7`): GOV-016 decision challenges web UI, initial governance hub, dual-control policy UI, accessibility/target-size fixes, and ARC-002 `service.Challenge` layering fix in `h_challenges.go`.
  5. **Round 2 Consolidation Branch** (`feat/gov-round2-ui-consolidation`, starting from merge `3c2110f`, with propagated A+B+C repair merge `ae6e77d` and D ARC-002 repair merge `873d98b`): wires all Round 1 governance services into accessible, no-JS, mobile-friendly web UIs, completes `route_authz.txt`, `sec004`, `sec014`, `e2e` axe coverage (84/84 templates), and this handoff document.

### Exclusive Ownership Manifest (Round 2)

Owned and modified in Round 2:
- `internal/service/network_access.go` (`BGAdmin`, `TempAdmin` flags on `NetworkAccess`)
- `internal/service/operator_auth.go` (`GetOperatorAuthDisclosure` read-only non-sensitive trust summary)
- `internal/web/session.go`, `internal/web/refusal.go`, `internal/web/h_gov.go`, `internal/web/h_admin.go`, `internal/web/h_admin2.go`, `internal/web/h_breakglass.go`, `internal/web/h_governance.go`
- `internal/web/h_governance_proposals.go`, `internal/web/h_governance_reviewers.go`, `internal/web/h_delegations.go`
- `internal/web/templates/rules.html`, `admin_policy.html`, `admin_break_glass.html`, `admin_members.html`, `admin_home.html`, `governance.html`, `governance_proposals.html`, `governance_proposal_detail.html`, `governance_reviewers.html`, `admin_delegations.html`
- `internal/web/messages/en.json`, `internal/web/messages/messages_test.go`
- `internal/web/sec004_get_readonly_test.go`, `internal/web/sec014_optional_fields_test.go`, `internal/web/governance_round2_ui_test.go`
- `internal/api/testdata/route_authz.txt`
- `e2e/pages.js`, `e2e/tests/a11y.spec.js`, `e2e/tests/a11y-governance.spec.js`
- `docs/governance/OWNERSHIP-AND-HANDOFF.md`, `docs/TRACEABILITY.md`

Explicitly excluded (untouched):
- `sdk/`, `internal/econ/`, `docs/protocols/`, `internal/protocolcheck/`
- `docs/api/openapi.yaml`, `internal/api/routes.go` (preserving `TestRustClientLive` 95-op SDK compatibility)
- Backup files, marketplace/listing/trade handlers and templates, `internal/service/audit.go`

---

## 2. Decision-to-Implementation Traceability Matrix

| Requirement / Decision | Migration(s) | Service(s) | CLI | Web Route(s) & Template(s) | Key Verification |
|---|---|---|---|---|---|
| **GOV-006 / GOV-016** Policy-change objections (notice period, privacy projection, withdraw, lasting-admin response) | `0036_community_governance.sql` | `internal/service/policy_objections.go` (`SubmitPolicyObjection`, `WithdrawPolicyObjection`, `RespondPolicyObjection`, `ListPolicyObjections`) | — | `GET /n/{slug}/policy` (`rules.html`), `POST /n/{slug}/policy/object`, `POST /n/{slug}/policy/objections/{id}/withdraw`, `GET /n/{slug}/admin/policy` (`admin_policy.html`), `POST /n/{slug}/admin/policy/objections/{id}/respond` | `TestPolicyObjectionsUIAndPrivacy`, `TestAdminPolicyStatesDecisionMethod` |
| **Community Governance Proposals** (voluntary, non-binding, 48h objection window, independent review) | `0036_community_governance.sql` | `internal/service/governance_proposals.go` | — | `GET/POST /n/{slug}/governance/proposals` (`governance_proposals.html`), `GET /n/{slug}/governance/proposals/{id}` (`governance_proposal_detail.html`), `POST .../review`, `.../open-objection`, `.../object`, `.../finalize`, `.../withdraw` | `TestGovernanceProposalsUIFullFlow` |
| **Reviewer Nominations & Self-Recusal** (voluntary consent, 48h objection stops confirmation, permanent immutable recusal, AUD4-F02 cooldown) | `0036_community_governance.sql` | `internal/service/reviewer_governance.go` (`NominateReviewer`, `RespondReviewerNomination`, `ObjectReviewerNomination`, `ConfirmReviewerNomination`, `RecordReviewerRecusal`, `ListReviewerRecusals`) | — | `GET /n/{slug}/governance/reviewers` (`governance_reviewers.html`), `POST .../nominate`, `.../nominations/{id}/respond`, `.../nominations/{id}/object`, `.../nominations/{id}/confirm`, `.../recuse` | `TestReviewerNominationsAndRecusalUI` |
| **GOV-021** Temporary 14-day recovery admin visibility & enforcement | `0030_admin_recovery_term.sql`, `0036_community_governance.sql` | `internal/service/admin_recovery_term.go` (`ListActiveRecoveryTerms`), `internal/service/network_access.go` (`TempAdmin`) | `cmd/circula/admin_recovery.go` | `GET /n/{slug}/admin/members` (`admin_members.html` badge), `GET /n/{slug}/admin/delegations`, `GET /n/{slug}/governance/reviewers` | `TestDelegationsUIAndGovernanceHub` |
| **SEC-010 / SEC-011 / AUD4-F02** Dual control, reviewer independence, 72h credential-recovery cooldown | `0031_credential_recovery_at.sql`, `0033_credential_recovery_resetter.sql` | `internal/service/principal.go`, `challenges.go`, `governance_proposals.go`, `reviewer_governance.go` | `cmd/circula/serve.go` | `GET /n/{slug}/admin/policy`, `GET /n/{slug}/governance`, `GET /n/{slug}/admin/challenges` | `TestAdminPolicyDualControlAndSelectErrors`, `TestGovernanceHubPageAndDisclosures` |
| **SEC-012** Delegated authority (5 narrow scopes, 1–30d cap, non-escalating, self-renunciation) | `0035_distributed_authority.sql` | `internal/service/delegation.go` (`GrantDelegation`, `RevokeDelegation`, `ListDelegations`, `ExpireDelegations`) | `cmd/circula/serve.go` (expiry job) | `GET/POST /n/{slug}/admin/delegations` (`admin_delegations.html`), `POST /n/{slug}/admin/delegations/{id}/revoke`, `POST /n/{slug}/delegations/{id}/renounce`, `GET /n/{slug}/governance` | `TestDelegationsUIAndGovernanceHub` |
| **SEC-013 / DEC-014** Multi-party operator auth (2-of-3 default, explicit 1-of-N disclosure), 120m break-glass cap, bounded notice delays, accountability report & reviews | `0035_distributed_authority.sql`, `0037_emergency_accountability.sql` | `internal/service/operator_auth.go` (`OperatorAuthStatus`, `GetOperatorAuthDisclosure`), `internal/service/breakglass.go`, `internal/service/breakglass_accountability.go` | `cmd/circula/operator_auth.go`, `cmd/circula/breakglass.go`, `cmd/circula/suspend.go` | `GET /n/{slug}/admin/break-glass` (`admin_break_glass.html`), `POST /n/{slug}/admin/break-glass/{id}/review`, `GET /n/{slug}/governance` | `TestBreakGlassAccountabilityAndAdminReviewUI` |
| **DECISIONS §5 & §6** Unified privacy-safe governance history & trust disclosure | `0035`–`0037` | `internal/service/governance_history.go` (`ListGovernanceHistory`), `operator_auth.go` | — | `GET /n/{slug}/governance` (`governance.html`) | `TestDelegationsUIAndGovernanceHub`, `TestGovernanceHubPageAndDisclosures` |

---

## 3. SDK & JSON API Handoff Contract (Deferred from `openapi.yaml` / `internal/api/routes.go`)

To preserve `TestRustClientLive` 95-operation compatibility while the SDK swarm owns `sdk/rust/`, the following `/api/v1/...` routes are **intentionally not yet added** to `docs/api/openapi.yaml` or `internal/api/routes.go`. When the API/SDK swarm schedules the next OpenAPI bump, mirror the existing service methods directly:

### Policy-Change Objections
- `GET /api/v1/network/policy/{version}/objections` -> `ListPolicyObjections` (member gets `PolicyObjectionSummary`: `{policy_version, total_count, recorded_count, withdrawn_count, objections:[{id?, status, reason, admin_response?, responded_at?, created_at, withdrawn_at?, mine}]}`; admin also gets full `objections[]` with `member_id`, `responded_by`).
- `POST /api/v1/network/policy/{version}/objections` -> `SubmitPolicyObjection` (body: `{reason}`, header `Idempotency-Key`; returns `PolicyObjection`).
- `DELETE /api/v1/network/policy/objections/{id}` -> `WithdrawPolicyObjection`.
- `POST /api/v1/admin/policy/objections/{id}/response` -> `RespondPolicyObjection` (body: `{response}`; lasting admin only).

### Community Governance Proposals
- `GET /api/v1/governance/proposals?status=&after=&limit=` -> `ListGovernanceProposals` (returns privacy-filtered `GovernanceProposalView[]`).
- `POST /api/v1/governance/proposals` -> `CreateGovernanceProposal` (body: `{category, title, body, rationale}`, `Idempotency-Key`).
- `GET /api/v1/governance/proposals/{id}` -> `GetGovernanceProposal` (`GovernanceProposalView`).
- `POST /api/v1/governance/proposals/{id}/reviews` -> `ReviewGovernanceProposal` (body: `{recommendation, rationale, conflict_attested, review_notes?}`; reviewer/lasting decider).
- `POST /api/v1/governance/proposals/{id}/objection-period` -> `OpenProposalObjectionPeriod` (lasting decider, requires >=1 review).
- `POST /api/v1/governance/proposals/{id}/objections` -> `ObjectGovernanceProposal` (body: `{reason}`; non-author active member).
- `POST /api/v1/governance/proposals/{id}/finalize` -> `FinalizeGovernanceProposal` (body: `{decision, rationale}`; lasting admin after 48h).
- `POST /api/v1/governance/proposals/{id}/adopt` -> `MarkProposalAdopted` (body: `{policy_version?, note}`; lasting admin).
- `POST /api/v1/governance/proposals/{id}/withdraw` -> `WithdrawGovernanceProposal` (author).

### Reviewer Nominations & Self-Recusals
- `GET /api/v1/governance/reviewers/nominations?after=&limit=` -> `ListReviewerNominations` (`ReviewerNominationView[]`).
- `POST /api/v1/governance/reviewers/nominations` -> `NominateReviewer` (body: `{nominee_member_id, rationale}`).
- `POST /api/v1/governance/reviewers/nominations/{id}/response` -> `RespondReviewerNomination` (body: `{accept: bool}`; nominee only).
- `POST /api/v1/governance/reviewers/nominations/{id}/objections` -> `ObjectReviewerNomination` (body: `{reason}`; active non-nominee/non-nominator).
- `POST /api/v1/governance/reviewers/nominations/{id}/confirm` -> `ConfirmReviewerNomination` (lasting full admin after 48h, refuses `bgAdmin`/`tempAdmin`/nominee/AUD4-F02 cooldown).
- `GET /api/v1/governance/reviewers/recusals?target_type=&target_id=` -> `ListReviewerRecusals` (admin sees all; reviewer sees own).
- `POST /api/v1/governance/reviewers/recusals` -> `RecordReviewerRecusal` (body: `{target_type, target_id, reason?}`; permanent append-only).

### Delegated Authority
- `GET /api/v1/admin/delegations?active_only=&after=&limit=` -> `ListDelegations` (admin sees all; member sees own).
- `POST /api/v1/admin/delegations` -> `GrantDelegation` (body: `{grantee_member_id, scope, reason, ttl_seconds?}`; lasting full admin, 1h..30d).
- `POST /api/v1/admin/delegations/{id}/revoke` -> `RevokeDelegation` (body: `{reason?}`; lasting full admin or self-renunciation by grantee).

### Emergency Accountability & Unified History
- `GET /api/v1/admin/break-glass/accountability?after=&limit=` -> `ListBreakGlassAccountability` (admin or `audit_observer` delegate).
- `POST /api/v1/admin/break-glass/{id}/reviews` -> `RecordAdminBreakGlassReview` (body: `{outcome, findings}`; lasting admin, completed sessions only).
- `GET /api/v1/governance/history?limit=` -> `ListGovernanceHistory` (`GovernanceHistoryEntry[]`, privacy-filtered for non-admins).
- `GET /api/v1/governance/operator-auth-disclosure` -> `GetOperatorAuthDisclosure` (`OperatorAuthStatusView`, non-sensitive trust disclosure only).

---

## 4. Cross-Instance Coordination Notes

- **`cmd/circula/extra_commands.go` (Ops CLI PR `#217`)**: Round 2 does not edit `cmd/circula/extra_commands.go`. When rebasing `#217` over the consolidated governance branch, register any new ops CLI subcommands alongside `cmd/circula/operator_auth.go` and `cmd/circula/breakglass.go` without weakening M-of-N approval checks or break-glass gates.
- **`internal/web/messages/en.json` and navigation (Member UX PR `#212`)**: All Round 2 message keys use dedicated prefixes (`rules.objections.*`, `admin.policy.objections.*`, `gov_proposals.*`, `gov_reviewers.*`, `admin.delegations.*`, `delegations.*`, `admin.break_glass.*`, `governance.*`) appended cleanly at the tail of `en.json` (plus the single in-place update to `admin.policy.decision_method`). Coordinate when rebasing `#212` so `en.json` merges cleanly and `TestEveryCatalogueEntryFormats` stays green.

---

## 5. Remaining Governance Weaknesses & Outstanding Owner Decisions

1. **Operator CLI local-DB root access (`TA-5`)**: Anyone with OS-level write access to the SQLite database file bypasses application-level M-of-N operator authorization, audit hash chains, and delegation rules.
2. **Cryptographic multi-party operator key signing (deferred `H01`/`H02`)**: Current M-of-N operator authorization enforces distinct registered operator labels in SQLite rather than cryptographic signatures over requests/approvals.
3. **Open Semantics #1–#5 (`docs/DECISIONS.md` §6)**:
   - #1 Hybrid recovery definition and what constitutes authenticated independent approval.
   - #2 Objection period eligibility confirmation (who may object during the 48-hour window).
   - #3 Whether a 14-day temporary recovery administrator may appoint permanent administrators (currently blocked in code).
   - #4 High-impact dispute threshold requiring two independent reviewers.
   - #5 SEC-026 retention data classes (30 / 90 / 365 days mapping).
4. **DEC-021** — Whether future versions add member voting or quorum thresholds (currently unilateral admin change with notice + recorded non-binding objections; no voting formulas).
5. **DEC-072** — Administrator vs reviewer-only dispute resolution authority.
6. **DEC-077** — Reviewer identity display policy to dispute parties (currently anonymized on member web views).
7. **Counsel review of break-glass legal-hold notice delay** — Confirm legal conditions justifying delaying administrator break-glass notices beyond 24h (up to the hard 72h cap).
