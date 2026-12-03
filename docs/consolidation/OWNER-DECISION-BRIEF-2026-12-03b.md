# Owner decision brief, 2026-12-03 (second)

Four open decisions. Nothing here is built until the owner answers. Each row gives the current behaviour, the options,
a recommendation and what the answer unblocks. Sources: [13-assumptions-risks-decisions](../specs/13-assumptions-risks-decisions.md),
[rpo-rto](../ops/rpo-rto.md), [12-quality-test-plan](../specs/12-quality-test-plan.md).

## DEC-072: who may decide a dispute

- Now: an administrator without the reviewer role can decide a dispute (LIGHT-QA BUG-3). Parties and conflicted
  people are already refused (DOM-038, PER-003).
- Options: (a) reviewer role only; an administrator may also hold the reviewer role. (b) keep today's behaviour.
  (c) administrators only when the network has no eligible reviewer (GOV-032 no-eligible-reviewer case).
- Recommendation: (a), with (c) as the fallback so a network with no eligible reviewer is not stuck: the
  administrator decision is then audited and shown to members as "decided without a reviewer".
- Unblocks: PER-003 and DOM-038 to built; about one service check, one audit field and tests (small).

## DEC-007: mandatory second factor for privileged roles

- Now: TOTP and recovery codes are built (SEC-007). `require-mfa-admins` is a platform-wide setting, default off.
- Options: (a) mandatory for network administrators and platform operators, optional for others (spec default).
  (b) also mandatory for reviewers. (c) optional for everyone. (d) a per-network policy field so each network chooses.
- Recommendation: (a) as the hosted default (turn `require-mfa-admins` on for hosted, keep it a setting for
  self-hosted), plus (b) once UX-053 (QR enrolment) lands, because reviewers decide money-moving disputes. Defer (d):
  per-network policy needs policy versioning and the GOV-006 notice path.
- Unblocks: SEC-007 to built for the chosen scope; hosted-launch checklist item.

## DEC-016: RPO and RTO confirmation

- Now: proposed defaults are documented and measured by drills, not confirmed: hosted RPO 1 h, RTO 4 h, at least one
  off-host copy; self-hosted RPO 24 h (daily), RTO 4 h, off-host copy recommended.
- Options: confirm as written; or set other numbers (a tighter hosted RPO needs a shorter `backup-interval` and a
  faster off-host copy job).
- Recommendation: confirm as written. Encrypted off-host copies depend on SEC-028 (backup encryption at rest), which
  is on the build list.
- Unblocks: ARC-016 and OPS-034 status, hosted-launch gate.

## DEC-023: release thresholds

- Now: QA-001 runs 250 sequences per CI run (50 under the race detector) and a manual 100,000-sequence workflow;
  QA-007 runs 100 interleavings; QA-040 performance thresholds are not set.
- Options: confirm the QA defaults (QA-001: 100,000 sequences on merge and release; QA-007: 100 interleavings;
  QA-008: as built) and choose QA-040 numbers; or set others.
- Recommendation: confirm QA-001/007/008 as written. For QA-040 measure first: run the load smoke on the reference
  one-vCPU, 1 GB server (same box as the DEC-006 `argon2calibrate` run) and set thresholds at the measured p95 plus
  50 % headroom. The owner confirms the resulting numbers.
- Unblocks: QA-040 from not built to buildable; release-candidate gate.
