# Branch triage, 2026-12-03

Base: `nodata/clever-gates-bw8h37` at `73e9f89` (main `c00bcb7` + PR #149 + PR #150). Method: for every commit that
`git cherry` reports as not in the base, `git format-patch` then `git apply --check` in reverse (already present) and
forward (new) on a scratch worktree; conflicting commits are compared blob-by-blob. Doc and evidence paths are reported
but do not make a branch code-unique.

Result: no remaining non-held branch carries product code that main lacks. Three commits flagged as code-unique were
checked by hand and are superseded (listed below). Eight UX-047 evidence branches that only add `docs/qa` records were
merged into this branch with their history. Future-module and policy-held branches (#83/#85/#86/#94/#107) are left
untouched on their branches.

115 branches with commits not in the base. Open PRs at triage: #149 and #150 (integrated here), and the held drafts.

| Branch | Last commit | Verdict | Hold | Action |
|---|---|---|---|---|
| `audit/ux047-validation-boundary-20261128` | 2026-11-28 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `audit/ux047-role-provider-20261128` | 2026-11-28 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `audit/ux047-session-warning-provider-20261127` | 2026-11-27 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `audit/ux047-platform-notices-qualification-20261127` | 2026-11-27 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `audit/ux047-independent-wiring-20261127` | 2026-11-27 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `audit/ux047-unit-suffix-evidence-20261123` | 2026-11-23 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `audit/ux047-title-qualification-20261123` | 2026-11-23 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `audit/ux047-rule-quantities-evidence-20261123` | 2026-11-23 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `master/recover-recurring-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/recover-messaging-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/recover-federation-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/recover-analytics-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/notification-transport-tests-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `master/messaging-windows-private-storage-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `master/fux106-retention-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fux-106-onboarding-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fux-105-messaging-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fux-104-notifications-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fux-102-qr-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-209-federation-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-208-governance-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-207-recurring-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-206-areas-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-205-analytics-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-204-feed-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-203-receipts-20261116` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/ux047-setup-precision-evidence-20261120` | 2026-11-20 | DOCS-ONLY-UNIQUE | - | merged into this branch (docs/qa evidence) |
| `audit/future-feed-cursors-20261119` | 2026-11-20 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/core127-final-evidence-20261120` | 2026-11-20 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `repair/fux104-final-ci-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `repair/fux101-final-ci-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `repair/fnet204-qualifier-evidence-digest-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `repair/fnet204-feed-golden-scanner-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `repair/fnet204-feed-final-ci-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/recover-receipts-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/recover-governance-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/recover-areas-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/fux102-camera-lifecycle-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/fnet209-utf8-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `master/fnet207-recurring-remote-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `integration/core-ui-completion-20261119` | 2026-11-19 | CODE-UNIQUE | - | none: code superseded on main (e1ea0852c8: main has its own admin reset catalogue (admin.reset.*)) |
| `integration/core-recovery-20261119` | 2026-11-19 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `integration/core-completion-audits-20261119` | 2026-11-19 | CODE-UNIQUE | - | none: code superseded on main (e1ea0852c8: main has its own admin reset catalogue (admin.reset.*)) |
| `integration/comprehensive-audit-20261119` | 2026-11-19 | CODE-UNIQUE | - | none: code superseded on main (e1ea0852c8: main has its own admin reset catalogue (admin.reset.*)) |
| `integration/circula-master-consolidation-20261119` | 2026-11-19 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `future/fux-101-pwa-20261116` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `fix/fnet207-ci-proven-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `feature/fnet-204-completion-parallel` | 2026-11-19 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `feature/core-catalogue-continuation-20261119` | 2026-11-19 | CODE-UNIQUE | - | none: code superseded on main (e1ea0852c8: main has its own admin reset catalogue (admin.reset.*)) |
| `codex/api036-qualification-20261119` | 2026-11-19 | CODE-UNIQUE | - | none: code superseded on main (e1ea0852c8: main has its own admin reset catalogue (admin.reset.*)) |
| `codex/api036-completion-20261119` | 2026-11-19 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/gov-021-admin-recovery` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/sec026-independent-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/gov021-fixture-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/gov021-final-core-refresh-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/future-pwa-browser-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/future-notifications-bounded-core-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/future-notifications-binding-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `audit/federation-readme-20261119` | 2026-11-19 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `claude/sec-026-abuse-signals` | 2026-11-18 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `claude/fnet-204-signed-cursors` | 2026-11-18 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `claude/aud4-f02-reviewer-reset-policy` | 2026-11-18 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fux-103-discovery-20261116` | 2026-11-17 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `future/fnet-202-favorites-20261116` | 2026-11-17 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `dependabot/go_modules/golang.org/x/text-0.44.0` | 2026-11-17 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/compassionate-cannon-txdlz1` | 2026-11-17 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `future/module-catalog-20261116` | 2026-11-16 | DOCS-ONLY-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `future/fnet-201-matching-20261116` | 2026-11-16 | CODE-UNIQUE | HOLD | kept on branch: policy/future-module hold |
| `codex/dashboard-amounts-meter-20261116` | 2026-11-16 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/feed-signed-cursors-20261116` | 2026-11-16 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `chatgpt/favorites-owner-scoped-collection-20261116` | 2026-11-16 | CODE-UNIQUE | HOLD (future module code) | kept on branch: policy/future-module hold |
| `claude/quirky-babbage-y9fpmm` | 2026-11-15 | CODE-UNIQUE | - | none: code superseded on main (763cbbf901: internal/logx redacting log already on main) |
| `chatgpt/circula-security-audit-20261115` | 2026-11-15 | CODE-UNIQUE | - | none: code superseded on main (763cbbf901: internal/logx redacting log already on main) |
| `chatgpt/circula-secure-json-write-20261115` | 2026-11-15 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/circula-mfa-decider-20261115` | 2026-11-15 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/circula-ledger-auth-guard-20261115` | 2026-11-15 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/circula-erasure-notification-20261115` | 2026-11-15 | MERGED | - | none: already in main |
| `chatgpt/circula-departure-pagination-20261115` | 2026-11-15 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/lucid-archimedes-upisa8` | 2026-11-14 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `claude/kind-einstein-v5ycss` | 2026-11-14 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `claude/cool-ramanujan-n2peag` | 2026-11-14 | CODE-UNIQUE | - | none: code superseded on main (763cbbf901: internal/logx redacting log already on main) |
| `chatgpt/consolidation-delta-qualification-20261114` | 2026-11-14 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `chatgpt/circula-qa042-traceability-audit-20261114` | 2026-11-14 | CODE-UNIQUE | - | none: code superseded on main (763cbbf901: internal/logx redacting log already on main) |
| `haiku/circula-consolidation` | 2026-11-11 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/relaxed-hopper-8q4vhq` | 2026-11-11 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/happy-noether-444cum` | 2026-11-11 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/gracious-ptolemy-dscc7v` | 2026-11-11 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/circula-completeness` | 2026-11-11 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/circula-consolidation-review-20261111` | 2026-11-11 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `planning/future-cli-specs-20261110` | 2026-11-10 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `chatgpt/zero-codex/terms-return-20261110-b` | 2026-11-10 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/zero-codex/decidable-expiry-20261110-a` | 2026-11-10 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/zero-codex/cookie-policy-adapter-20261110-b` | 2026-11-10 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/zero-codex/ci-macos15-retirement-20261110` | 2026-11-10 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/zero-codex/ci-macos-race-budget-20261110` | 2026-11-10 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/zero-codex/audit-20261110-a` | 2026-11-10 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `chatgpt/zero-codex-continuation-spec-20261109` | 2026-11-09 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `codex/circula-responsive-qa` | 2026-11-02 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `codex/circula-noscript-qa` | 2026-11-02 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `codex/circula-staging-refresh-docs` | 2026-11-01 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `codex/circula-integration-plan-20261030` | 2026-10-31 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `codex/circula-resume-20261024` | 2026-10-30 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `codex/circula-consolidate-20261030` | 2026-10-30 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/vibrant-brahmagupta-3uofnj` | 2026-10-30 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `claude/awesome-darwin-y6eaiz` | 2026-10-30 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `codex/circula-support-boundaries-20261028` | 2026-10-28 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `checkpoint/circula-handoff-20261025` | 2026-10-28 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `work/spec-completion` | 2026-10-22 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `docs/readme-and-wiki` | 2026-10-21 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `claude/sweet-turing-m3ftja` | 2026-10-21 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/circula-security-features` | 2026-10-21 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/circula-finish` | 2026-10-21 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `claude/circula-build` | 2026-10-21 | CODE-UNIQUE | - | none: code superseded on main (every differing path rewritten on main later) |
| `docs/foundational-specifications` | 2026-10-20 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
| `docs/foundational-spec-shells` | 2026-10-20 | DOCS-ONLY-UNIQUE | - | not merged: historical records or HANDOFF/TODO/spec edits superseded by later checkpoints |
