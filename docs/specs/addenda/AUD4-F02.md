# Addendum AUD4-F02: reviewer independence from credential resets

Status: implemented. Layer 1 (cooldown): migration `0031_credential_recovery_at.sql` (table
`person_credential_recovery`). Layer 2 (party independence, narrowed; not closed): migration
`0033_credential_recovery_resetter.sql` (append-only table `credential_reset_log`, backfilled from the platform audit events). Spec text is unchanged: DOM-038 (reviewer independence), SEC-008 (recovery codes),
SA2-01 (network administrators reset only accounts that exist in their network alone).
Finding: AUD4-F02, held PR #83. Owner direction 2026-12-16: layered reviewer independence with a 72-hour credential
recovery cooldown.

## The problem

A network administrator who is a party to a dispute could reset a reviewer's password with
`AdminResetPassword`, sign in as the reviewer and decide their own dispute. A second route: revoke the reviewer role,
reset the person (the reset guard checks only the current role), then regrant the role.

## Rules

| # | Rule |
|---|---|
| 1 | A network administrator may not reset the password of a person who holds the reviewer role in that network. Only the platform operator (`OperatorResetPassword`, `circula reset-password`) may. The refusal is the same `Forbidden` error as an administrator target. Ordinary members stay resettable by administrators. |
| 2 | Any recovery or reset of a person's credential starts a cooldown of `CredentialRecoveryCooldown` = 72 hours (`internal/service/recovery.go`). The cooldown covers administrator resets, operator resets and recovery-code resets (`RecoverPassword`). |
| 3 | While the cooldown runs, that person is refused, with `Forbidden`, when deciding: `ResolveDispute`, `DecideReReview`, `DecideChallenge`, `RetryDisputePosting` and `ResolveActivitySignal` (closing an activity signal removes it from the open queue). The refusal reads the person's own record (`person_credential_recovery`), not the role grant, so revoking and regranting a role does not restart or end it early. |
| 4 | The cooldown ends exactly 72 hours after the recovery (refused at 71h59m, allowed at 72h). |
| 5 | An ordinary self-service password change (`ChangePassword`, knowing the old password) writes no cooldown. |
| 6 | The timestamp is recorded in the same write unit as the credential change, and is kept after erasure (it holds no identity data). |
| 7 | Layer 2. Every reset is appended to `credential_reset_log` with the administrator who performed it. An administrator reset records that administrator; an operator reset (`circula reset-password`) and a recovery-code reset record no performer. The log is append-only (triggers refuse update and delete). |
| 8 | Layer 2. A decider whose credential was ever reset by an administrator who is conflicted on the case is refused on that case with `Forbidden`, permanently, whatever their role history and whatever the time since the reset. "Conflicted" means the same as for the decision itself: a party to the transaction, a reversal author, the dispute opener, the challenger or involved member, the signal's members, and for a re-review also the requester and the original decider. The check matches the administrator to their membership in the case's network. It applies to `ResolveDispute`, `RetryDisputePosting`, `DecideReReview`, `DecideChallenge` and `ResolveActivitySignal`. |

## Residual risk: revoke, reset, regrant (narrowed by layer 2, not closed)

Rule 1 checks the reviewer role at the time of the reset, so an administrator could revoke a reviewer's role, reset the
person, regrant the role and decide after the cooldown. Layer 2 (rules 7 and 8) narrows this: the administrator who
performed the reset is recorded, and a decider whose credential that administrator reset is refused on every case where
that administrator is a party, permanently. A reset by an administrator who is not a party to a case does not refuse the
decider on that case. The operator and recovery-code paths create no party link, so they do not refuse anyone under
layer 2.

Resets made before migration 0033 are covered by its backfill. The backfill reads the platform-scope
`person.password_reset` audit events, which every administrator reset writes in the same unit of work as the credential
change (since SEC-008, commit b4a2a948) with the administrator's person id as actor and the reset person as target. Every
operator reset writes the same action with actor type `operator`. Those rows are append-only (`audit_no_update`,
`audit_no_delete`), so the backfill is reliable for resets that were recorded. Backfilled rows: `kind = 'admin'` with the
administrator's person id for person actors, and `kind = 'operator'` with NULL for operator and system actors. Rows whose
administrator or target person no longer exists in `persons` are skipped, because they cannot satisfy the foreign key and
the performer check. Their party link is not recoverable.

Accepted residual, still open: a reset whose audit event was never written, or whose administrator no longer exists, has no
party link and does not refuse the decider under layer 2.

Still accepted: an administrator who is not a party to a case can reset a plain member who is later regranted the
reviewer role, and that reviewer may then decide that case. The audit trail of the reset and the regrant is the
detection. The owner decision on whether to refuse any administrator reset of a person who has ever held the reviewer
role remains open (see below).

## Not in scope (owner decision needed)

- Two independent reviewers for high-impact disputes. No "high-impact" threshold has been approved.
- Community-elected reviewers.

## Tests

- `TestAdminCannotResetReviewerPassword` (`internal/service/aud4_f02_test.go`): administrator reset of a reviewer is
  refused; an ordinary member is still reset.
- `internal/service/credential_cooldown_test.go`:
  - `TestCredentialCooldownBoundary`: reset, then decision refused at 71h59m and allowed at 72h.
  - `TestRevokeResetRegrantCannotDecide`: revoke the reviewer role, reset, regrant, decide: refused.
  - `TestRecoveryCodeStartsCooldown`: recovery code, decision one hour later: refused.
  - `TestSelfPasswordChangeDoesNotStartCooldown`: self change, decision one hour later: allowed.
- `internal/service/credential_cooldown_paths_test.go`: `TestDisputeCredentialCooldownAcrossDecisionPaths` runs each of
  `ResolveDispute`, `DecideReReview`, `DecideChallenge`, `RetryDisputePosting` and `ResolveActivitySignal` through the
  same recovery-code reset, refused at 71h59m and allowed at 72h.
- `internal/service/credential_resetter_independence_test.go` (layer 2):
  - `TestPartyResetterBlocksDecisionAfterCooldown`: the administrator is a party to the case, resets the subject, the
    subject is regranted the reviewer role and decides 72h later. Refused on `ResolveDispute`, `DecideReReview`,
    `DecideChallenge` and `ResolveActivitySignal`.
  - `TestResetterNotPartyDoesNotBlockDecision`: the same reviewer decides a case in which the resetting administrator is
    not a party, 72h after the reset. Allowed.
  - `TestOperatorAndRecoveryResetCreateNoPartyLink`: an operator reset and a recovery-code reset of the reviewer, with
    the administrator a party to the case. Allowed 72h later.
- `internal/store/report_context_migration_test.go` seeds a v24 fixture with an administrator reset, an operator reset, a
  network-scope member reset and an unrelated recovery event. After the upgrade `credential_reset_log` holds exactly the
  two platform resets (admin with performer, operator with NULL), in sequence order. The test fails without the backfill.
  `person_credential_recovery` is asserted empty after the upgrade.

## Open points

- The reviewer reset guard checks only the current role. Layer 2 refuses the decider on a case where the resetting
  administrator is a party. It does not stop a non-party administrator from resetting and regranting a reviewer.
- `ReplayLastingDecider` (idempotent replay) returns a stored response and makes no new decision, so it checks neither
  the cooldown nor the party link. This is out of scope by design: the decision was checked when it was first made, and
  a replay must not re-run guards against a response that already exists.
- `AdminResetPassword` attributes the reset to `p.actor.PersonID` everywhere (the credential log, the self-reset check and
  the platform audit event). A non-System actor with no person id is refused with `Forbidden` before any change. This is
  defense in depth: `openAny` already refuses such an actor with `Unauthenticated` before the reset runs.
