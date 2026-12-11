# Comprehensive QA/QC and functional qualification

Status: proposed engineering qualification extension; existing core specifications and release gates remain authoritative. Numerical thresholds are proposed and require calibration/approval.

## Purpose and scope
QA prevents defects through requirements, design and process review; QC detects defects in actual artifacts. Both apply to every expanded feature and existing ledger integration. Maintain a traceability matrix of requirement, risk, test, fixture, expected result, commit, environment, artifact and reviewer. No test count substitutes for coverage.
## Execution
1. Review requirements for ambiguity, measurable acceptance and negative cases; resolve conflicts with core specs.
2. Write failing regression or acceptance test before behavior change; implement minimum correction; refactor and rerun.
3. Run Go unit/table tests, real SQLite integration, API contract tests, authorization matrix, race tests, migration/restore, browser end-to-end, accessibility and manual exploratory QA.
4. Test release candidate on supported OS/architecture and browsers, including Chromium, Firefox and actual Tor Browser configurations; I2P where qualified. Verify no-JS core flow, 320px layout, keyboard, screen reader, 200% zoom.
5. Independently inspect evidence and rerun affected tests after repair.
## Feature coverage
ECO: bounds, missing metrics, replay, pause; RWD: conservation, caps, retries; SIM: determinism and oracle; ABU: false positives and rings; MKT: stock/capacity races; FHE/ZKP: known vectors, malformed input, binding; MAIL/COM: recipient and plaintext leakage; PRV/REF: duplicate eligibility; NET: origins and external requests; KEY: rotation/recovery; REP: sample and correction; GOV: approvals; DSP: remedy limits; UXE: consent/accessibility; WRK: resource isolation; QAE: evidence integrity.
## Example
Reserve final item from two sessions simultaneously; exactly one succeeds, other receives conflict, no extra reservation or posting. Repeat after process crash and restore.
## Do / don't / limits
DO test real service/store, boundary values, all roles and cross-tenant access; DON'T use mocks as sole integration evidence or silently skip unavailable browsers. Manual checks are necessary for usability and accessibility; tests do not establish legal compliance. Proposed gate: all mandatory cases pass, zero invariant violations, no unresolved critical/high findings. Record unavailable environments as blockers.
## Failure handling
Failing test opens reproducible defect with seed, inputs, expected/actual and affected revision; quarantine flaky test only with explicit blocker and owner, not a green release. Retest fix and adjacent behavior.
