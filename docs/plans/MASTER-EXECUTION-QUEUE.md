# Circula Master Execution Queue

**Updated:** 2026-12-09  
**Coordinator Baseline:** `main@15733e653554c9d189a1055d4699c44a05ab1b01`  
**Serialization Rules:** Single integration coordinator; isolated Git worktrees under `/home/antigravity/circula-worktrees/`; serialize migrations (`0028`..`0031` on `practical-thompson`, next available is `0032`) and shared files (`docs/TRACEABILITY.md`, `HANDOFF.md`, `docs/TODO.md`, `internal/api/routes.go`, `internal/api/testdata/route_authz.txt`).

---

## Dependency-Ordered Execution Queue

### Milestone 1 — Restore Green `main` (P0, Immediate)
- [x] **M1.1** Create worktree `pr152` on existing branch `claude/zen-tesla-g195ur`.
- [x] **M1.2** Fix `newService` / `runServe` `pwlist.List` handle leak across `serve.go`, `commands.go`, `restore_security.go`, `snapshot.go`, `password_denylist_test.go`; remove duplicate `SetSignalFailureHandler`; regenerate `docs/TRACEABILITY.md`.
- [ ] **M1.3** Complete local `golangci-lint`, `gitleaks`, `licenses`, `govulncheck`, and independent code review on PR #152.
- [ ] **M1.4** Push to `claude/zen-tesla-g195ur`, label `ci:cross-platform`, wait for 9/9 hosted CI pass (including `windows-2022` and `macos-15-intel`), merge PR #152 with expected-head guard, and verify resulting `main`.

### Milestone 2 — Core Consolidation Base on `nodata/practical-thompson-wl9snv` (P0)
- [x] **M2.1** Create worktree `consolidation` on `nodata/practical-thompson-wl9snv` (`de2887a2`).
- [x] **M2.2** Apply reviewed coordinator UI/UX patches (UX-026, PER-013, PER-016, PER-017, UX-023, PER-001/FR-021 readonly trade/listing guards, CSP sweep, confirmation tests — excluding `password_denylist_test.go`).
- [ ] **M2.3** Merge PR #152 commit(s) into `consolidation` (clean history, no lost fixes).
- [ ] **M2.4** **Policy Preservation (SEC-028):** Restore `backup-require-encryption` default to `"auto"` (allowing plaintext backups when no key is configured, preserving the owner choice) while retaining all M1/L1/L2/L3/L5/I2/I3 crypto & key-handling hardening; update `backup_default_on_test.go`, `docs/specs/addenda/OPS-019-SEC-028.md`, and ops docs accordingly.

### Milestone 3 — Wave 1 Parallel Core Hardening & Defect Remediation (P0/P1)
*(Independent worktrees branched from Milestone 2 base; migrations serialized: `0032_erasure_deferrals.sql` owned exclusively by Worker B.)*

- [ ] **W1-B (Worker B — Auth, Authz, Break-Glass & SEC-018 Deferred Erasure)** [Model: `pro`]
  - Owned files: `internal/service/{breakglass*.go,principal.go,recovery.go,mfa.go,auth.go,throttle.go,erasure.go,export.go,challenges.go}`, `internal/api/{route.go,route_inventory_test.go}`, `internal/web/session.go`, `cmd/circula/breakglass.go`, `internal/store/migrations/0032_erasure_deferrals.sql`, `internal/store/sqlite_erasure.go`, `internal/store/sqlite_breakglass.go`, `internal/repository/*erasure*`.
  - Tasks:
    1. Remediate `AZ-HIGH-1` (`MustChangePassword` API read + export bypass), `AZ-MED-1` (`MemberPending` 200 on web admin/POST), `AZ-MED-2` (`NetworkScope`/`MustChangePassword` in `mfaActor`/`ChangePasswordWith`/`RecoveryCodesRemaining`), `AZ-LOW-1` (`cookieOnly` ordering & `ListChallengesPage`).
    2. Remediate `BG-HIGH-1` (disabling operator closes active/pending break-glass sessions & audits/notifies), `BG-HIGH-2` (guard active operator count >= 2), `BG-HIGH-3` (`requireBreakGlassForAdmin` covers suspended admins AND `RoleReviewer`; audit `OperatorSetMailAddress`/`Clear`; check `erase-member`/`suspend` auth), `BG-MED-1` (sub-ms TTL), `BG-MED-2` (`cleanLabel` Unicode Cf/EqualFold/tabwriter escaping), `BG-MED-3` (`-password-file`/`-code-file` 0600 + TTY echo off), `BG-MED-4` (confirm attempt cap), `BG-LOW-1/2` (`bgReviewer`, closeExpired loop, before-status).
    3. Implement **SEC-018** deferred erasure on open dispute (`0032_erasure_deferrals.sql`, append-only no-PII record + `member.erasure_deferred` audit + cleared on completed erasure).
    4. Expand **D02** `TestAuthorizationMatrix` and `TestRouteAuthorizationMatrix` (real UUIDs, positive admin tests, all actor classes incl. anonymous, pending, suspended, departed, reviewer, admin, bgAdmin, System/operator, read/write/network-scoped tokens, `MustChangePassword`, `mfaMissing`, CLI & background jobs).
    5. Verify **D01** `scripts/argon2calibrate` & reproducible 1-vCPU/1GB benchmark procedure in `docs/dev/argon2-benchmark.md`.
    6. Write **D03** policy-held decision & remediation document (`docs/consolidation/RECOVERY-POLICY-DECISIONS-2026-12-09.md` covering GOV-021 #85/#107 & AUD4-F02 #83).

- [ ] **W1-C (Worker C — Storage L9, Backup Rollback SA2-11 & Migration Safety OPS-023)** [Model: `pro`]
  - Owned files: `internal/store/{migration_integrity.go,migration_integrity_test.go}`, `internal/service/sqlite_*_test.go`, `cmd/circula/{snapshot.go,commands.go,backup_sequence*.go,config.go (sequence-file only)}`, `docs/qa/sqlite-storage-failure-qualification.md`, `docs/ops/backup-restore.md`.
  - Tasks:
    1. **OPS-023**: Add `PRAGMA foreign_key_check` into `migrationFindings`, prove transactional rollback on introduced ledger/audit/FK finding, test interrupted migration, unsupported schema version, repeated migration, and verify failed check blocks normal serving.
    2. **L9 SQLite Failure Modes**: Add real SQLite VFS fault-injection tests for checkpoint `xSync` (`SQLITE_IOERR_FSYNC`), `xRead` (`SQLITE_IOERR_READ`), process kill / interrupted commit recovery, file permission failure, and concurrent readers/writers under fault; prove ledger/audit/idempotency integrity after every recovery.
    3. **SA2-11 Backup Rollback**: Add monotonic `sequence` field to authenticated manifests (backward-compatible with legacy manifests) + optional external witness file (`backup-sequence-file` / `-sequence-file` stored outside `backup-dir`) that detects authentic older-backup rollback; explicitly document trust boundary (rollback detection requires independently retained latest-state evidence).

- [ ] **W1-G (Worker G — Phase I Ops Features, Phase J Test Gaps & Spec Reconciliation)** [Model: `flash`/`inherit`]
  - Owned files: `cmd/circula/{extra_commands.go,metrics.go,ops_http.go,serve.go,ops_test.go,upgrade_test.go,backup_rotation_test.go,onion_test.go}`, `internal/service/{gaps_*_test.go,qa004_*_test.go,qa011_*_test.go}`, `internal/web/{ux023_*_test.go,ux027_*_test.go,sec014_*_test.go,sec004_*_test.go}`, `scripts/{check-hygiene.sh,test_check_release_notes.sh,test_qa041_clock.go}`, `docs/specs/{02,03,06,11,13}-*.md`.
  - Tasks:
    1. **Phase I Ops**: `-password-file` / `CIRCULA_OPERATOR_PASSWORD_FILE` (0600) for `admin create-operator`; runtime `slog.LevelVar` reload on SIGHUP (Unix) + test; disk-capacity metrics (`circula_disk_used_bytes`, `circula_disk_avail_bytes`, `circula_disk_used_ratio` via `Statfs` Unix + stub Windows); bounded `export-timeout` exemption for streaming exports; Tor/I2P proxy/origin/cookie/redirect/zero-external-asset tests (without weakening HTTPS).
    2. **Phase J Second-Pass Test Gaps**: Close all 17 remaining items in `docs/TODO.md`: `DOM-036/038`, `UX-023`, `ARC-016`, `ARC-022`, `FR-095`, `OPS-014`, `OPS-010`, `OPS-004`, `OPS-024`, `OPS-026`, `SEC-004`, `SEC-014`, `QA-004`, `QA-011`, `QA-041`, `QA-043`, `UX-027`.
    3. **Spec Contradictions**: Reconcile `DAT-012` (to `DEC-040`), `PER-014` (to `QA-021`), `DOM-025` (to approved member-warning behavior), and sync stale `13` rows for `DEC-006/013/014` with `DECISIONS.md` §5.

### Milestone 4 — Wave 2 GOV-022 Per-Network Import & Phase H Canary Sweep (P1)
- [ ] **W2-E (Worker E — GOV-022 Per-Network Import & API Audit)** [Model: `pro`]
  - Implement Option A `Service.ImportNetwork` + CLI `circula import-network` (empty DB only, single all-or-nothing transaction, strict size/count caps, manifest SHA-256 + reconciliation + audit-chain + `VerifyLedger` verification, locked `!imported` member credentials, audited `network.imported` event, zero identity-merging semantics).
  - Full test suite: JSON/CSV round-trip exact financial values, schema versions, duplicate/non-empty rejection, malformed/tampered archives, resource exhaustion, cross-network isolation, interrupted import rollback, privacy/erasure, byte-for-byte export compatibility, `FuzzImportNetwork`.
- [ ] **W2-H (Phase H Full Synthetic Canary Sweep)**
  - Seed unique synthetic canaries (password, session token, API token, recovery code, MFA secret, PII email/name) and scan DB, WAL, audit events, logs, HTTP responses, browser storage, metrics, backup manifests, export archives, and error responses.

### Milestone 5 — Whole-Project Independent Audits (Phases L, M, N)
- [ ] **Phase L — Independent Code Audit** (`docs/audit/MASTER-CODE-AUDIT.md`): Fresh reviewer (`pro`) + `gofmt`, `go vet`, `golangci-lint`, `staticcheck`, `-race`.
- [ ] **Phase M — Independent Bug Audit** (`docs/audit/MASTER-BUG-AUDIT.md`): Separate reviewer (`pro`) + stateful model-based testing across trade/dispute/adjustment/membership/erasure/backup/migration lifecycles.
- [ ] **Phase N — Independent Security Audit** (`docs/audit/MASTER-SECURITY-AUDIT.md`): Fresh security reviewer (`pro`) + `govulncheck`, `gosec`, `gitleaks`, OWASP ASVS/API/CWE review across auth/crypto, authz/ledger, web/API, storage/privacy, supply chain.

### Milestone 6 — Fuzzing, Stress/Soak, Full QA/QC, CI/CD & Final Remediation (Phases O, P, Q, R, S)
- [ ] **Phase O — Comprehensive Fuzz Testing**: Run all 32 existing fuzz targets + new targets (`FuzzImportNetwork`, `FuzzClientIP`, unauthenticated web routes, cookie-session API, pagination, idempotency, audit verification, backup sequence/manifest); record duration, iterations, corpus, crashes.
- [ ] **Phase P — Stress, Soak & Fresh 100,000-Sequence QA-001**: Execute hotspot/concurrent trades, auth bursts, concurrent disputes/approvals, backup under load, shutdown under load, soak test, and full **100,000-sequence QA-001** run on the final code; record throughput, p50/p95/p99, RAM, goroutines, FDs, WAL growth.
- [ ] **Phase Q — Full QA/QC Qualification** (`docs/qa/MASTER-QUALIFICATION-REPORT.md`): Full `go test -race ./...`, full Playwright browser suite (Chromium + Firefox/WebKit/mobile where installable), real Docker image build & non-root startup smoke, clean-environment install & backup/restore drill.
- [ ] **Phase R — CI/CD & Release Integrity**: Audit `.github/workflows/*`, expand CI fuzz smoke & align `release.yml`, run `make release-local` for all 5 targets + verify `SHA256SUMS` + CycloneDX SBOMs (no public tag/release while `DEC-004` licence open).
- [ ] **Phase S — Final Remediation, Re-Audit & Integration**: Remediate every confirmed actionable finding from L/M/N/O/P/Q, rerun affected suites, independent re-audit, regenerate `docs/TRACEABILITY.md`, update `MASTER-COMPLETION-LEDGER.md` & `HANDOFF.md`, publish PR(s), pass exact-head hosted CI (incl. `ci:cross-platform`), merge cleanly with expected-head guard, verify resulting `main` CI.
