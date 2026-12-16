# Addendum AUD4-F02: reviewer independence from credential resets

Status: implemented on `haiku/b1-reviewer-independence`. Migration `0028_credential_recovery_at.sql` (new table
`person_credential_recovery`). Spec text is unchanged: DOM-038 (reviewer independence), SEC-008 (recovery codes),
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

## Residual risk: revoke, reset, regrant (owner decision needed)

Rule 1 checks the reviewer role at the time of the reset. An administrator can therefore revoke a reviewer's role, reset
the person (the administrator receives the temporary password), regrant the role, and wait. The cooldown then refuses
decisions for 72 hours from the reset, but it does not refuse them afterwards. After the cooldown the administrator can
sign in as the reviewer and decide. The cooldown delays this path; it does not close it.

Refusing the regrant during the cooldown only moves the same delay. Closing the path fully needs a rule that has not been
approved, for example refusing administrator resets of anyone who has ever held the reviewer role in the network. Until
the owner decides, this residual risk is accepted, and the audit trail of the reset and the regrant is the detection.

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

## Open points

- The reviewer reset guard checks only the current role. The revoke-reset-regrant path is delayed by the cooldown, not
  closed (see the residual risk above).
- `ReplayLastingDecider` (idempotent replay) returns a stored response and makes no new decision, so it does not check
  the cooldown.
