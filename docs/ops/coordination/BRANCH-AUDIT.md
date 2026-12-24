# Operational Branch & Pull Request Audit

Date: 2026-12-24 · Base: `main@fa291037c5cbb1d76d8f19ba80466a812760d45c` · Machine-readable twin: [ownership.json](ownership.json)

This audit inspects all currently open GitHub pull requests and historical operational remote branches against `main@fa291037` using read-only queries. **No remote branch or pull request was modified, closed, or deleted.**

## Classification taxonomy

| Classification | Meaning |
|---|---|
| `active-other-agent` | Actively owned by another agent instance or workstream; do not edit its owned files. |
| `merged-safe-to-prune` | Commit is an ancestor of `main` (`0` commits ahead); safe for owner to delete on `origin`. |
| `superseded` | Diverged historical branch whose functionality has already landed via newer PRs on `main`; do not merge. |
| `proposal-unadopted` | Exploratory or design proposal not approved by the owner; do not adopt or merge. |
| `held-owner-decision` | Intentionally held pending explicit owner sign-off; see resolution package. |
| `excluded-domain` | Outside operational swarm scope (Rust SDK, Dependabot dependency/CI bumps, or unadopted expansion specs). |

## Summary verdict

- **Open PRs audited:** 15 (`#163`, `#177`, `#188–#190`, `#194`, `#196`, `#198`, `#201–#207`).
- **Eligible unmerged operational branches for automatic consolidation:** **0**.
- **Remote heads on `origin`:** 230 total (most are historical merged/superseded branches from Oct–Dec 2026). All branch pruning requires explicit owner authorization.

## Active open pull requests

| PR | Branch | Head SHA | State / Mergeable | Classification | Notes & disposition |
|---|---|---|---|---|---|
| #207 | `nodata/wizardly-mendel-ucp0kv` | `866c7bef` | draft / MERGEABLE | `active-other-agent` | SDK swarm ownership manifest, handoff, and owner decision queue (`sdk/coordination/**`). Note: `#191–#193`, `#195`, `#197`, `#199`, and `#200` have since merged to `main`; the SDK instance may refresh its merged-PR metadata. |
| #206 | `claude/backup-status-unsigned` | `bd4204df` | draft / MERGEABLE | `active-other-agent` | Flags unsigned backups in `circula backup-status`. Owns `cmd/circula/backup_status.go`, `cmd/circula/ops_readiness_test.go`, `docs/ops/backup-restore.md` lines 148–160 (adds 1 line at line 154), and `docs/TRACEABILITY.md` line 5. Strictly respected by Swarms A, B, and C (zero merge conflicts). |
| #205 | `claude-web/sdk/ledger-spec-gaps` | `db80d9b6` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`). |
| #204 | `claude-web/sdk/wasm-hardening` | `471b6775` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`; originally stacked on `#197`, which is now merged to `main`). |
| #203 | `claude-web/sdk/snapshot-verifier` | `a8de9f2c` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`). |
| #202 | `claude-web/sdk/secrets-hygiene` | `85967272` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`). |
| #201 | `claude-web/sdk/cps013-pins` | `ed9fe983` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`). |
| #198 | `claude-web/sdk/go-json-differential` | `53626a65` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`). |
| #196 | `claude-web/sdk/portability-matrix` | `131372f8` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`). |
| #194 | `claude-web/sdk/kat-crypto` | `0c81b1c9` | draft / MERGEABLE | `excluded-domain` | Rust SDK swarm (`sdk/rust/**`). |
| #190 | `dependabot/github_actions/actions-9da9c21e66` | `3681b48b` | open / MERGEABLE | `excluded-domain` | Dependabot GitHub Actions updates (`.github/**`). |
| #189 | `dependabot/go_modules/modernc.org/libc-1.83.3` | `6b1c1652` | open / MERGEABLE | `excluded-domain` | Dependabot Go dependency bump (`go.mod`, `go.sum`). |
| #188 | `dependabot/go_modules/golang.org/x/crypto-0.62.0` | `40264247` | open / MERGEABLE | `excluded-domain` | Dependabot Go dependency bump (`go.mod`, `go.sum`). |
| #177 | `claude/held-owner-decisions-179749604827470` | `6500007d` | draft / CONFLICTING | `held-owner-decision` | Hourly backup default (`24h` -> `1h`). Conflicts on `docs/specs/11-deployment-operations.md` and `docs/TRACEABILITY.md`. See [PR-177-RESOLUTION.md](PR-177-RESOLUTION.md). |
| #163 | `docs/expanded-engineering-specifications` | `2198d298` | draft / CONFLICTING | `proposal-unadopted` | Unadopted engineering specifications for 19 expansion areas (`excluded-domain` for ops swarms). Do not adopt without owner approval. |

## Historical operational remote branches

All ahead/behind counts are measured directly against `main@fa291037` via `compare/main...<branch>`.

| Branch | Head SHA | Ahead / Behind `main` | Last commit date | Classification | Evidence & recommended disposition |
|---|---|---|---|---|---|
| `claude/app-ops-readiness` | `60e3422b` | `0` / `16` | merged 2026-12-24 | `merged-safe-to-prune` | Merged to `main` as PR #192 (`914a14f`, E01/E05/E17). Owner may delete remote ref. |
| `claude/backup-path-hardening` | `09ef8a5a` | `0` / `751` | merged | `merged-safe-to-prune` | Ancestor of `main`. Owner may delete remote ref. |
| `integration/backup-private-staging-20261117` | `faed4906` | `0` / `761` | merged | `merged-safe-to-prune` | Ancestor of `main`. Owner may delete remote ref. |
| `claude/circula-pr-consolidation-q6q18n` | `163fe159` | `0` / `779` | merged | `merged-safe-to-prune` | Ancestor of `main`. Owner may delete remote ref. |
| `claude/circula-consolidation-audit-0sydm1` | `0e5296a7` | `0` / `729` | merged | `merged-safe-to-prune` | Ancestor of `main`. Owner may delete remote ref. |
| `feat/sec-028-backup-encryption-default` | `f476451b` | `2` / `442` | 2026-12-03 | `superseded` | Superseded by PR #168 (`41bee41`), which implemented `backup-require-encryption=true` default, synthetic opt-in, and `-allow-plaintext-legacy-restore`. Do not merge; owner may archive or delete. |
| `claude/gov-021-admin-recovery` | `0d480a5b` | `10` / `754` | 2026-11-19 | `superseded` | Superseded by PR #168 (`41bee41`), which implemented GOV-021 48-hour objection period, 14-day temporary appointment, and dual-operator CLI. Do not merge; owner may archive or delete. |
| `planning/future-cli-specs-20261110` | `8e2372c0` | `1` / `1205` | 2026-11-11 | `proposal-unadopted` | Proposal-only future CLI specification (`docs: propose future command-line interface specification`). Unadopted; do not merge. |
| `haiku/circula-consolidation` | `6fbfa13f` | `16` / `926` | 2026-11-11 | `superseded` | Historical Nov 2026 WIP consolidation slice (`Merge H02a WIP slices...`). Superseded by subsequent `main` consolidation merges. Do not merge; owner may archive or delete. |

## Recently merged operational & adjacent PRs (context for `main@fa291037`)

| PR | Branch | Merge SHA | Merged (UTC) | Relevance |
|---|---|---|---|---|
| #195 | `claude-web/sdk/sdk-facade` | `fa291037` | 2026-12-24 12:35 | Current `main` base HEAD. |
| #197, #199, #200 | `claude-web/sdk/*` | `c6956c0`, `8cd0c44`, `32480d1` | 2026-12-24 12:35 | SDK swarm PRs already landed on `main`. |
| #193 | `claude/sdk-open-items` | `14270ae` | 2026-12-24 11:01 | SDK export verification and retry helpers. |
| #192 | `claude/app-ops-readiness` | `914a14f` | 2026-12-24 11:01 | Added `migrate -preflight`, `backup-status`, earlier config checks; introduced PR #177's conflict in `11-deployment-operations.md` and `TRACEABILITY.md`. |
| #191 | `claude/gifted-mayer-ofyjnw` | `4d596d7` | 2026-12-24 11:01 | Rust client hardening and app test gaps. |
| #183 | `feat/fr095-arc016-pr174-completion` | `cd7bbc4` | 2026-12-21 09:08 | Added `export-max-bytes`, `export-max-duration`, ARC-016 graceful shutdown posting, and export metrics. |
| #175 | `feat/team-b-app-security-import-ux` | `76a72cf` | 2026-12-17 10:12 | Added signed rollback detection (`cmd/circula/backup_rollback.go`, `backup_seq`, `-allow-rollback`) and `circula import-network` (GOV-022). |
| #168 | `nodata/elegant-planck-e43fum` | `41bee41` | 2026-12-17 06:54 | Implemented 2026-12-16 owner direction items (SEC-028 plaintext refusal, GOV-021 objection/term, reviewer cooldown, AGPL-3.0 licence). |
