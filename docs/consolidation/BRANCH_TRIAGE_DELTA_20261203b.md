# Branch triage delta, 2026-12-03 (vs BRANCH_TRIAGE_20261203.md)

Candidate main = union of `origin/nodata/clever-gates-bw8h37` (A, head 3170920, PR #151) and `origin/codex/complete-api-features` (B, head 1967f18, PR #149). `git merge-tree` A+B conflicts (release.yml, TRACEABILITY.md, form_decoding_test.go), so no single temp ref; containment checked per ref and per file.

Triage base was `73e9f89`; A has moved by 83 commits (`git rev-list --count 73e9f89..A`, 260 files changed). Triage recorded no head shas, so "head moved" is judged by tip date only: no triage row changed date.

## Counts

- contained: 66
- superseded: 40
- unique-complete: 1
- unique-incomplete: 17
- held: 52
- dependabot: 3
- coordination: 1
- total branches incl. coordinator: 180

## Table

| branch | head | class | evidence |
|---|---|---|---|
| `claude/quirky-babbage-y9fpmm` | af69702 | unique-complete | 9 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 3 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md, finish-features-and-consolidate-prs-2026-11-14.md) [triage: CODE-UNIQUE] |
| `audit/core127-final-evidence-20261120` | 8f936b6 | unique-incomplete | 139 docs/tooling paths absent on A (e.g. CORE_POSTMERGE_CONTINUATION_20261120.md, FINALIZATION_CONTINUATION_20261120.md, LOADING_AND_EVIDENCE_CONTINUATION_20261120.md) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-title-qualification-20261123` | e8292b2 | unique-incomplete | 2 docs/tooling paths absent on A (e.g. UX047-title-qualification-2026-11-23.md, UX047-title-evidence-2026-11-23.tar.gz) [triage: DOCS-ONLY-UNIQUE] |
| `chatgpt/circula-qa042-traceability-audit-20261114` | fe832fa | unique-incomplete | 7 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 2 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md) [triage: CODE-UNIQUE] |
| `chatgpt/circula-security-audit-20261115` | 36a8033 | unique-incomplete | 7 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 3 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, CHATGPT_FREE_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md) [triage: CODE-UNIQUE] |
| `chatgpt/consolidation-delta-qualification-20261114` | 8f74287 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. CONSOLIDATION-DELTA-2026-11-14.md) [triage: DOCS-ONLY-UNIQUE] |
| `chatgpt/zero-codex-continuation-spec-20261109` | 3d9c561 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. CHATGPT_ZERO_CODEX_CONTINUATION.md) [triage: DOCS-ONLY-UNIQUE] |
| `claude/circula-completeness` | fcd9fc5 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. HANDOFF.md) [triage: CODE-UNIQUE] |
| `claude/cool-ramanujan-n2peag` | c033cfa | unique-incomplete | 7 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 2 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md) [triage: CODE-UNIQUE] |
| `claude/kind-einstein-v5ycss` | 3bfb2f7 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. continue-specs-cheap.md) [triage: DOCS-ONLY-UNIQUE] |
| `claude/lucid-archimedes-upisa8` | d2c1c60 | unique-incomplete | 10 docs/tooling paths absent on A (e.g. 01-product-vision-scope.md, 02-personas-roles-journeys.md, 03-domain-model-rules.md) [triage: DOCS-ONLY-UNIQUE] |
| `claude/relaxed-hopper-8q4vhq` | 2da1a29 | unique-incomplete | 1 product files absent on A: check_specs.py; 12 docs/tooling paths absent on A (e.g. 01-product-vision-and-scope.md, 02-personas-roles-and-journeys.md, 03-domain-model-and-mutual-credit-rules.md) [triage: CODE-UNIQUE] |
| `claude/sweet-turing-m3ftja` | 01b6e5c | unique-incomplete | 2 product files absent on A: check-specs.py, gen-traceability.py; 30 docs/tooling paths absent on A (e.g. 0000-template.md, 0001-record-architecture-decisions.md, README.md) [triage: CODE-UNIQUE] |
| `codex/circula-integration-plan-20261030` | 127943b | unique-incomplete | 1 docs/tooling paths absent on A (e.g. next-milestone-circula.md) [triage: DOCS-ONLY-UNIQUE] |
| `docs/foundational-spec-shells` | d96f2e7 | unique-incomplete | 15 docs/tooling paths absent on A (e.g. 00-conventions-and-document-control.md, 01-product-vision-and-scope.md, 02-personas-roles-and-user-journeys.md) [triage: DOCS-ONLY-UNIQUE] |
| `docs/foundational-specifications` | 22e9202 | unique-incomplete | 28 docs/tooling paths absent on A (e.g. business-model-options.md, crypto-and-crypto-libertarian-design.md, disruptive-future-ideas.md) [triage: DOCS-ONLY-UNIQUE] |
| `integration/circula-master-consolidation-20261119` | bcdc569 | unique-incomplete | 102 docs/tooling paths absent on A (e.g. ANALYTICS_QUALIFICATION.json, ARCHIVE_FEATURE_STATUS.md, ARCHIVE_MODULE_QUALIFICATION.json) [triage: CODE-UNIQUE] |
| `planning/future-cli-specs-20261110` | 8e2372c | unique-incomplete | 1 docs/tooling paths absent on A (e.g. future-cli-spec.md) [triage: DOCS-ONLY-UNIQUE] |
| `dependabot/github_actions/actions-107d95b005` | e473bb6 | dependabot |  [not in triage] |
| `dependabot/go_modules/github.com/getkin/kin-openapi-0.153.0` | 3fa76cd | dependabot |  [not in triage] |
| `dependabot/go_modules/golang.org/x/text-0.44.0` | 4a6ea9a | dependabot |  [triage: CODE-UNIQUE] |
| `audit/federation-readme-20261119` | d555544 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `audit/future-feed-cursors-20261119` | 5f46b0c | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `audit/future-notifications-binding-20261119` | 9c794a5 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `audit/future-notifications-bounded-core-20261119` | 3bdef17 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `audit/future-pwa-browser-20261119` | 0b2bb7a | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `audit/gov021-final-core-refresh-20261119` | b8cb63b | held | PR #107; policy/hold, not acted on [triage: CODE-UNIQUE] |
| `audit/gov021-fixture-20261119` | d922d4f | held | PR branch of held #107 (GOV-021); policy/hold, not acted on [triage: CODE-UNIQUE] |
| `chatgpt/favorites-owner-scoped-collection-20261116` | 372a8f9 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `chatgpt/feed-signed-cursors-20261116` | 7a528c6 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `claude/aud4-f02-reviewer-reset-policy` | af54887 | held | PR #83; policy/hold, not acted on [triage: CODE-UNIQUE] |
| `claude/fnet-204-signed-cursors` | 0952c94 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `claude/gov-021-admin-recovery` | 0d480a5 | held | PR #85; policy/hold, not acted on [triage: CODE-UNIQUE] |
| `feature/fnet-204-completion-parallel` | a8aecfe | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `fix/fnet207-ci-proven-20261119` | ccf30e6 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-201-matching-20261116` | 1285029 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-202-favorites-20261116` | efc9d69 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-203-receipts-20261116` | 5200c5b | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-204-feed-20261116` | 1081074 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-205-analytics-20261116` | 64f1fef | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-206-areas-20261116` | 6aac35e | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-207-recurring-20261116` | 89c6aeb | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-208-governance-20261116` | 5eac085 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fnet-209-federation-20261116` | 0aeb5a1 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fux-101-pwa-20261116` | 3415fe2 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fux-102-qr-20261116` | 6028dae | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fux-103-discovery-20261116` | 34d0f88 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fux-104-notifications-20261116` | 54a41b1 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fux-105-messaging-20261116` | 54d3af5 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/fux-106-onboarding-20261116` | 4c3ce1d | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `future/module-catalog-20261116` | dfa4779 | held | future-module hold (triage HOLD) [triage: DOCS-ONLY-UNIQUE] |
| `master/fnet207-recurring-remote-20261119` | 9bf260d | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/fnet209-utf8-20261119` | 059b0e4 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/fux102-camera-lifecycle-20261119` | a91bb5f | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/fux106-retention-20261119` | 20e6c84 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/messaging-windows-private-storage-20261119` | ef4a119 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/notification-transport-tests-20261119` | 66b23f8 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/recover-analytics-20261119` | 0b67eb4 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/recover-areas-20261119` | 52cf9c3 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/recover-federation-20261119` | d00b5ca | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/recover-governance-20261119` | 711833c | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/recover-messaging-20261119` | d232d65 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/recover-receipts-20261119` | 6186416 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `master/recover-recurring-20261119` | 18741aa | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `repair/core127-e2e-observer-20261120` | 11739c7 | held | future-module hold (triage HOLD) [not in triage] |
| `repair/core127-loading-regression-syntax-20261120` | bea5de2 | held | future-module hold (triage HOLD) [not in triage] |
| `repair/core127-sync-loading-20261120` | e5f7664 | held | future-module hold (triage HOLD) [not in triage] |
| `repair/core99-currenthead-ci-20261119` | cb5920d | held | future-module hold (triage HOLD) [not in triage] |
| `repair/fnet204-feed-final-ci-20261119` | 80c7694 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `repair/fnet204-feed-golden-scanner-20261119` | 80c7694 | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `repair/fnet204-qualifier-evidence-digest-20261119` | 6c49dbc | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `repair/fux101-final-ci-20261119` | aab3bfd | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `repair/fux104-final-ci-20261119` | 409a00b | held | future-module hold (triage HOLD) [triage: CODE-UNIQUE] |
| `audit/sec026-independent-20261119` | 45b596f | superseded | PR #94 superseded-by-#151 port (SEC-026 on A: c156eb8 ported from 45b596f) [triage: CODE-UNIQUE] |
| `chatgpt/circula-consolidation-review-20261111` | 02f9f0a | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/circula-departure-pagination-20261115` | 8abff32 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/circula-erasure-notification-20261115` | 26b5716 | superseded | same fix on A (sqlite_erasure.go RedactNotificationNames) [triage: MERGED] |
| `chatgpt/circula-ledger-auth-guard-20261115` | 29e46e5 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/circula-mfa-decider-20261115` | 4ffb5c7 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/circula-secure-json-write-20261115` | e02085a | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/zero-codex/audit-20261110-a` | 2e72934 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/zero-codex/ci-macos-race-budget-20261110` | 2078bf0 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/zero-codex/ci-macos15-retirement-20261110` | 1760551 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/zero-codex/cookie-policy-adapter-20261110-b` | 7e84810 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/zero-codex/decidable-expiry-20261110-a` | b61a8e7 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `chatgpt/zero-codex/terms-return-20261110-b` | 7620d7f | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `checkpoint/circula-handoff-20261025` | 3d0080a | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `claude/awesome-darwin-y6eaiz` | 827e651 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `claude/circula-build` | fc48844 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `claude/circula-finish` | d350474 | superseded | 0008_balance_bound.sql ported as A 0015_balance_bound.sql [triage: CODE-UNIQUE] |
| `claude/circula-security-features` | f8278a0 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `claude/compassionate-cannon-txdlz1` | 047e92e | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `claude/gracious-ptolemy-dscc7v` | 1d16598 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `claude/happy-noether-444cum` | 34ccb81 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `claude/sec-026-abuse-signals` | 4d349c4 | superseded | PR #86 superseded-by-#151 port (SEC-026 on A: c156eb8 ported from 45b596f) [triage: CODE-UNIQUE] |
| `claude/vibrant-brahmagupta-3uofnj` | 33b200e | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: DOCS-ONLY-UNIQUE] |
| `codex/api036-completion-20261119` | f7ac6d2 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/api036-qualification-20261119` | 45356ca | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/circula-consolidate-20261030` | 7643fb6 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/circula-noscript-qa` | ba57512 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/circula-responsive-qa` | 04e1198 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/circula-resume-20261024` | f4bfe6b | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/circula-staging-refresh-docs` | 9c0bc50 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/circula-support-boundaries-20261028` | 837d51b | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `codex/dashboard-amounts-meter-20261116` | d53196c | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `docs/readme-and-wiki` | db78264 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: DOCS-ONLY-UNIQUE] |
| `feature/core-catalogue-continuation-20261119` | 5db3efc | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `haiku/circula-consolidation` | 6fbfa13 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `integration/comprehensive-audit-20261119` | 839e869 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `integration/core-completion-audits-20261119` | 22c767a | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `integration/core-recovery-20261119` | f29ebb0 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: DOCS-ONLY-UNIQUE] |
| `integration/core-ui-completion-20261119` | 7462138 | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `work/spec-completion` | d39bfef | superseded | no product file absent on A/B; touched paths rewritten on A (triage method); docs/prompt files only absent [triage: CODE-UNIQUE] |
| `audit/read-only-security-20261119` | 896d69f | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `audit/ux047-independent-wiring-20261127` | 513ce1f | contained | ancestor of A/B/main (ahead=1) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-platform-notices-qualification-20261127` | fdb476e | contained | ancestor of A/B/main (ahead=1) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-role-provider-20261128` | ca11837 | contained | ancestor of A/B/main (ahead=2) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-rule-quantities-evidence-20261123` | 547d24b | contained | ancestor of A/B/main (ahead=1) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-session-warning-provider-20261127` | 6c2b653 | contained | ancestor of A/B/main (ahead=1) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-setup-precision-evidence-20261120` | 048b519 | contained | ancestor of A/B/main (ahead=1) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-unit-suffix-evidence-20261123` | bf2f18a | contained | ancestor of A/B/main (ahead=1) [triage: DOCS-ONLY-UNIQUE] |
| `audit/ux047-validation-boundary-20261128` | 3d719ac | contained | ancestor of A/B/main (ahead=1) [triage: DOCS-ONLY-UNIQUE] |
| `chatgpt/circula-expiry-starvation-20261115` | 2eacf77 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `chatgpt/zero-codex/docs-20261110-a` | a376a4e | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `chatgpt/zero-codex/qualify-pr19-20261110-a` | 63b033d | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/aud4-auth-fixes` | 82dc18e | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/aud4-f03-dispute-timelines` | b627574 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/backup-path-hardening` | 09ef8a5 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/charming-gauss-19fbfa` | 8b4c8ba | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/circula-beta-completion-1npjw6` | bffcede | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/circula-consolidation-audit-0sydm1` | 0e5296a | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/circula-pr-consolidation-q6q18n` | 163fe15 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/cool-gauss-vdxlod` | 64fa4f6 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/epic-bell-q86pcj` | 2f8189d | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/happy-babbage-dcumwz` | dc97f7d | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/laughing-volta-o03zyg` | 3faeed7 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/quirky-einstein-l9ni8m` | 4a8db9e | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/sharp-archimedes-tu76rh` | eb4bb08 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `claude/ux-047-auth-catalogue` | dd3e82e | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/api036-cursor-hardening-20261119` | 94fcd01 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-checkpoint-recovery-20261116` | 12175ec | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-common-ui-catalog-20261116` | a112c97 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-core-checkpoint-20261116` | 15375a8 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-core-completion-20261116` | e3c60a6 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-evidence-20261116` | f6ea321 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-financial-messages-20261116` | cf5abf5 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-message-catalogs-20261116` | 96059bb | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/circula-qualification-20261116` | dc89212 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/sqlite-checkpoint-truncate-20261201` | 69dc932 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/ux047-rule-quantities-20261123` | a2b4229 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/ux047-setup-precision-20261120` | 81f6bf5 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/ux047-unit-suffix-20261123` | 9806095 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `codex/ux047-windows-qualification-20261123` | ae4f369 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `consolidation/http-persistence-regressions-20261116` | 050798c | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `consolidation/recover-future-specifications` | 3a776e6 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `docs/fnet-203-optional-trade-receipts` | 3d6ed55 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `docs/future-usability-network-specs-20261111` | f4a051c | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/catalogue-page-titles` | 73c5afb | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/dashboard-amount-messages` | fa696eb | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/dated-notification-bodies` | efea7f9 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/join-terms-correction-20261201` | 4bc1e94 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/member-display-time-zones` | 8054319 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/ux047-platform-notice-categories-20261126` | 78e254f | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/ux047-semantic-member-roles-20261128` | 9f7d98d | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/ux047-session-expiry-text-20261127` | aed9ee9 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `fix/ux047-shared-page-validation-20261129` | 62c6848 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/admin-grant-notice-pagination-20261117` | cb25b41 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/backup-private-staging-20261117` | faed490 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/browser-parity-clock-20261117` | 2f6b3e4 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/consolidation-execution-record-20261118` | 7324435 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/core-consolidation-20261119` | 9674b1a | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/erasure-fixture-stability-20261117` | fc31dc9 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/release-threshold-check-20261117` | ec98cab | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/store-untrusted-schema-20261117` | b1cd8f3 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/throttle-documentation-20261117` | 83de536 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/unique-core-completion-20261120` | 3ef43ac | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `integration/ux047-notifications-20261124` | 8326f38 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `nodata/doc-sweep-20261118` | 866adc8 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `nodata/trusting-hypatia-msei7j` | c00bcb7 | contained | ancestor of A/B/main (ahead=0) [not in triage] |
| `automation/circula-coordinator` | 1c6d560 | coordination | coordination record, not product (skipped per scope) [not in triage] |

## Unique branches (complete / incomplete), with what is missing

| branch | head | class | missing on A and B | last commit subject |
|---|---|---|---|---|
| `claude/quirky-babbage-y9fpmm` | af69702 | unique-complete | 9 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 3 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md, finish-features-and-consolidate-prs-2026-11-14.md) | QA-042: regenerate traceability matrix from specs and tests; drift check in hygiene |
| `audit/core127-final-evidence-20261120` | 8f936b6 | unique-incomplete | 139 docs/tooling paths absent on A (e.g. CORE_POSTMERGE_CONTINUATION_20261120.md, FINALIZATION_CONTINUATION_20261120.md, LOADING_AND_EVIDENCE_CONTINUATION_20261120.md) | docs: complete Core post-merge qualification and historical reconciliation |
| `audit/ux047-title-qualification-20261123` | e8292b2 | unique-incomplete | 2 docs/tooling paths absent on A (e.g. UX047-title-qualification-2026-11-23.md, UX047-title-evidence-2026-11-23.tar.gz) | docs: qualify shared-shell titles on source and native main |
| `chatgpt/circula-qa042-traceability-audit-20261114` | fe832fa | unique-incomplete | 7 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 2 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md) | docs(qa042): record scope, tests and remaining traceability work |
| `chatgpt/circula-security-audit-20261115` | 36a8033 | unique-incomplete | 7 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 3 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, CHATGPT_FREE_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md) | docs(security): record privacy and erasure audit findings |
| `chatgpt/consolidation-delta-qualification-20261114` | 8f74287 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. CONSOLIDATION-DELTA-2026-11-14.md) | docs: qualify unique Circula consolidation deltas against PR 33 |
| `chatgpt/zero-codex-continuation-spec-20261109` | 3d9c561 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. CHATGPT_ZERO_CODEX_CONTINUATION.md) | docs: define isolated ChatGPT zero-Codex continuation lane |
| `claude/circula-completeness` | fcd9fc5 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. HANDOFF.md) | docs: handoff, remaining work and completion plan |
| `claude/cool-ramanujan-n2peag` | c033cfa | unique-incomplete | 7 product files absent on A: br04_erasure_exports_test.go, export_budget_test.go, br05_timing_test.go, qa001_runsize_test.go, qa007_interleavings_test.go; 2 docs/tooling paths absent on A (e.g. QA042_TRACEABILITY_AUDIT_HANDOFF.md, continue-beta-completion-2026-11-14.md) | docs: record QA-042 drift audit integration |
| `claude/kind-einstein-v5ycss` | 3bfb2f7 | unique-incomplete | 1 docs/tooling paths absent on A (e.g. continue-specs-cheap.md) | Add low-cost continuation prompt for foundational specs |
| `claude/lucid-archimedes-upisa8` | d2c1c60 | unique-incomplete | 10 docs/tooling paths absent on A (e.g. 01-product-vision-scope.md, 02-personas-roles-journeys.md, 03-domain-model-rules.md) | docs(specs): review fixes - remove stale refs, link 11 to 09 |
| `claude/relaxed-hopper-8q4vhq` | 2da1a29 | unique-incomplete | 1 product files absent on A: check_specs.py; 12 docs/tooling paths absent on A (e.g. 01-product-vision-and-scope.md, 02-personas-roles-and-journeys.md, 03-domain-model-and-mutual-credit-rules.md) | Add specification checker script and document how to run it |
| `claude/sweet-turing-m3ftja` | 01b6e5c | unique-incomplete | 2 product files absent on A: check-specs.py, gen-traceability.py; 30 docs/tooling paths absent on A (e.g. 0000-template.md, 0001-record-architecture-decisions.md, README.md) | Close QA coverage gaps in doc 12; regenerate traceability |
| `codex/circula-integration-plan-20261030` | 127943b | unique-incomplete | 1 docs/tooling paths absent on A (e.g. next-milestone-circula.md) | docs: record validated consolidation and bounded runtime handoff |
| `docs/foundational-spec-shells` | d96f2e7 | unique-incomplete | 15 docs/tooling paths absent on A (e.g. 00-conventions-and-document-control.md, 01-product-vision-and-scope.md, 02-personas-roles-and-user-journeys.md) | docs: add foundational spec shells |
| `docs/foundational-specifications` | 22e9202 | unique-incomplete | 28 docs/tooling paths absent on A (e.g. business-model-options.md, crypto-and-crypto-libertarian-design.md, disruptive-future-ideas.md) | Add polycentric crypto-libertarian future ideas |
| `integration/circula-master-consolidation-20261119` | bcdc569 | unique-incomplete | 102 docs/tooling paths absent on A (e.g. ANALYTICS_QUALIFICATION.json, ARCHIVE_FEATURE_STATUS.md, ARCHIVE_MODULE_QUALIFICATION.json) | docs: preserve complete consolidation inventory and qualification evidence |
| `planning/future-cli-specs-20261110` | 8e2372c | unique-incomplete | 1 docs/tooling paths absent on A (e.g. future-cli-spec.md) | docs: propose future command-line interface specification |

## Open PRs (REST GET, 2026-12-03)

| PR | head | class | note |
|---|---|---|---|
| #151 | nodata/clever-gates-bw8h37 (3170920) | candidate A | integrates #149/#150 per triage; not merged |
| #149 | codex/complete-api-features (1967f18) | candidate B | still OPEN (triage said integrated) |
| #150 | dependabot/github_actions/actions-107d95b005 (e473bb6) | dependabot | commit is ancestor of A |
| #83, #85, #107 | held | held | not acted on |
| #86 | claude/sec-026-abuse-signals (4d349c4) | superseded-by-#151 port | SEC-026 on A: c156eb8 "ported from #94", abuse/signal files present (e.g. internal/domain/signals.go, migrations/0027_activity_signals.sql) |
| #94 | audit/sec026-independent-20261119 (45b596f) | superseded-by-#151 port | same as #86 |

## Dependabot CI (check-runs on e473bb6, PR #150)

- success 5, neutral 1 (Mergify Merge Queue), skipped 1 (`test (${{ matrix.os }})`), failure 2: `e2e (Playwright, axe, keyboard)`, `test (ubuntu-24.04)`.
- Bump: github/codeql-action/upload-sarif 4.39.4 -> 4.39.5. Content already on A, so PR is redundant; close candidate, not acted on.
- Closed history: #46-#50, #140, #141 closed. `dependabot/go_modules/golang.org/x/text-0.44.0` (PR #48 closed) and `kin-openapi-0.153.0` (PR #47 closed) branches remain; x/text is superseded (rewritten on A), kin-openapi contained in main.

## Surprises

- QA-042 family (`chatgpt/circula-qa042-traceability-audit-20261114`, `chatgpt/circula-security-audit-20261115`, `claude/cool-ramanujan-n2peag`, `claude/quirky-babbage-y9fpmm`) carries test files absent from A and B (`internal/api/br04_erasure_exports_test.go`, `internal/api/export_budget_test.go`, `internal/service/br05_timing_test.go`, `qa001_runsize_test.go`, `qa007_interleavings_test.go`). Triage called these "superseded"; that verdict is not supported by the file check. Needs owner review.
- `chatgpt/circula-erasure-notification-20261115` (26b5716): fix is on A (sqlite_erasure.go RedactNotificationNames no longer uses name substring). Superseded, confirmed.
- `claude/circula-finish` migration 0008_balance_bound is ported to A as 0015_balance_bound.sql (number changed). Superseded by port.
- Triage open-PR list (#149, #150) does not match: #149 still open; #150 is now a dependabot PR.
- Many branches commit a binary named `circula` at repo root (checkpoint/*, claude/circula-*, codex/circula-*, work/spec-completion); ignored as noise.

## Evidence commands

- `git fetch origin`; `git for-each-ref refs/remotes/origin`; `git show origin/nodata/clever-gates-bw8h37:docs/consolidation/BRANCH_TRIAGE_20261203.md`
- `git merge-tree --write-tree A B` (conflicts, exit 1)
- `git cherry`-equivalent: per commit `git merge-base --is-ancestor` on A/B and `git patch-id --stable` against `git log -p --no-merges origin/main..{A,B}` (0 patch-id matches anywhere)
- per branch: `git merge-base r origin/main`, `git diff --name-status mb r`, `git ls-tree -r`, blob equality vs A/B (present / untouched / rewritten)
- temp index only (no worktree, no real index): `GIT_INDEX_FILE=<scratch> git read-tree A`, `git apply --cached --check` (forward/reverse)
- SEC-026: `git grep` abuse/signal names on A, `git log --grep=SEC-026 A`
- `gh api repos/djshellshoxxx/circula/pulls?state=open|all`, `pulls/{83,85,86,94,107,149,150,151}`, `commits/e473bb6/check-runs`

## Correction after test-level check (2026-12-03)

The QA-042 family is **superseded**, not unique: every test is covered on 745b40c under another name, or its premise
was removed by design.

| Old test (claude/quirky-babbage-y9fpmm) | Covered by on 745b40c |
|---|---|
| TestBR04_ErasureDropsNetworkWideExports | TestErasureDropsNetworkExports (internal/api/export_spool_test.go) |
| TestExportInFlightBytesAreBounded | TestExportRefusedLeavesNoSpool, TestParallelExportWritesStayWithinCap, TestParallelLargeExportsStayBounded |
| TestExportMemoryFallbackIsBoundedAndLogged | Premise removed: no memory fallback; export fails closed (TestExportRefusedWithoutSpoolDir, BR-06) |
| TestExportDirOption | TestExportSpoolDirSetting (cmd/circula), spool tests using Options.ExportSpoolDir |
| TestBR05EnumerationTimingIsComparable | TestLoginRefusalsDoEqualWork, TestRecoveryRefusalsDoEqualWork, TestLoginTimingStatistical (CIRCULA_TIMING_TEST=1) |
| TestQA001LongRun | TestQA001InvariantSequences with CIRCULA_QA001_* settings |
| TestQA007OverSubscriptionInterleavings | TestQA007OversubscriptionInterleavings (CIRCULA_QA007_ROUNDS) |

The traceability tooling on those branches is replaced by `make traceability`. No branch outside the holds carries
product code or tests that the integration candidate lacks.
