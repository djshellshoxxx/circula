# Administrator recovery (GOV-021)

Use this when a network has **no active administrator** (GOV-020: the network is read-only, "administrator required")
and one of its members has asked to be appointed. It is the only way the platform operator takes part in appointing an
administrator, and it is deliberately narrow (T-17):

- The operator **cannot start** it. A recorded, active member of the network must ask, signed in to the product
  (web page *Administrator recovery*, or `POST /api/v1/admin-recovery/requests` with a browser session). The member is
  the nominee; nobody can be nominated by someone else.
- The operator **cannot appoint on its own authority**. A request needs **two approvals by two different operators**,
  then a **48-hour objection period** in which any other active member can stop it, then **finalisation by a third
  operator**. One person must not give more than one of these steps (see [Residual risk](#residual-risk)).
- The operator **cannot change balances**. Finalising a request creates one **temporary 14-day administrator role
  assignment** (recorded in `admin_recovery_terms`) and nothing else: no entry, transaction, balance, credit limit or policy changes.
- **Every current member** (active and suspended) is told at each step by an inbox notice, and every step is written to
  the network's audit log and at platform scope.

This process is separate from break-glass ([docs/dev/break-glass.md](../dev/break-glass.md)). It neither needs nor opens
a break-glass session, and `break-glass grant-admin` remains temporary and does not end the administrator-required
state. Do not use break-glass to appoint a lasting administrator.

## The steps, in order

| # | Step | Who | Effect |
|---|---|---|---|
| 1 | Ask | the member (web or session API) | request `requested`; members notified |
| 2 | First approval | operator A (CLI `approve`) | request `approved`; nothing else changes |
| 3 | Second approval | operator B, a different name (CLI `approve`) | request `objection_period` for 48 hours; members notified that an objection stops the procedure |
| 4a | Objection | any active member other than the requester (web or session API `objection`) | request `objected`, ends for good; members notified; nobody appointed |
| 4b | Finalisation | operator C, a name different from A and B (CLI `finalize`), only after the 48 hours | request `applied`; the member becomes an administrator; members notified |

If nobody objects and nobody finalises, the request expires **7 days after the objection period ends**.

## Before you approve

1. List the open requests. Listing reads member data, so it is operator access (SEC-013): it needs your name and a
   documented reason, and it is audited as `admin_recovery.listed` at platform scope and in every network whose
   requests it showed, with the shown requesters as subjects. The network's administrators read the event with your
   name and reason; members see on the recovery page that a platform operator viewed the requests.

       circula admin-recovery list -config /etc/circula/circula.json -operator "<your name>" -reason "ticket 42: review"
       circula admin-recovery list ... -network <slug> -all          # history of one network
       circula admin-recovery list ... -limit 50 -after <last id>    # next page (printed after a full page)

   Columns, and why each is shown (nothing else is read: no login, contact detail or balance):

   | Column | Why |
   |---|---|
   | `ID`, `NETWORK` | the arguments of `approve`, `refuse` and `finalize` |
   | `STATUS`, `EXPIRES` | whether and until when the request can be decided. `approved` means the next approval opens the objection period; `objection_period` means it can be objected to, or finalised after its window |
   | `NO ADMIN` | `false` means approval or finalisation will be refused: the network has an active administrator |
   | `ELIGIBLE` | `false` means approval or finalisation will be refused: the requester is no longer an active member (or lacks a required second factor) |
   | `REQUESTER`, `NAME` | to match the request to the person's out-of-band confirmation (ticket) |
   | `MEMBER SINCE` | a date only; a membership opened just before the request (for example in an open network) is the main takeover signal |
      | `FIRST APPROVAL` | the first approver's name and time: the second approver must be someone else |
   | `OBJECTION ENDS` | when the 48-hour objection period ends; finalisation is possible only after this time |
2. Check that `NO ADMIN` and `ELIGIBLE` are `true`. The service checks both again at each step and refuses otherwise; a
   member who was suspended, left or was erased can no longer be appointed.
3. Confirm the request out of band through the support channel your organisation uses for the network (for example a
   ticket raised by the member). The product has already matched the signed-in account against the network's recorded
   membership; it does not hold contact details.
4. Write a reason that names the ticket, not the person. The reason is shown to the network's administrators and
   stays in the hash-chained audit log forever. Do not put personal data or secrets in it.

## Approving, refusing and finalising

Run with `serve` stopped (the command takes the single-writer lock, like `break-glass`).

    circula admin-recovery approve -network <slug> -request <id> -operator "<your name>" -reason "ticket 42: confirmed"

- **First operator**: prints `first approval of request ... recorded by ...`. Nothing else changes. Tell the second
  operator.
- **Second operator** (a different person, a different `-operator` name): runs the same command with their own name and
  reason. It prints `second approval of request ... recorded by ...; objection period open until <time>`. Nobody is
  appointed yet. Members are told that they may object within 48 hours and that an objection stops the procedure.
- The same `-operator` name twice (case and spacing are ignored) is refused with `forbidden`.

**Objection period.** For 48 hours after the second approval, any active member of the network other than the requester
may object, once, on the *Administrator recovery* page or with `POST /api/v1/admin-recovery/requests/{id}/objection`
(session only). An objection ends the request as `objected`: the procedure stops for good, nobody is appointed, and the
members are told in neutral words that an objection stopped it. The objector is recorded in the audit log at network and
platform scope; members do not see who objected. The requester cannot object to their own request, and a non-member
cannot object at all.

**Finalising.** After the objection period has ended, a **third** operator finalises the request:

    circula admin-recovery finalize -network <slug> -request <id> -operator "<your name>" -reason "ticket 42: no objection"

It applies the request only if all of these hold, checked in the same transaction as the appointment:

- the 48 hours have passed (before that it is refused and nothing changes);
- no objection was made (the request is still in `objection_period`);
- the requester is still an active member (and has a second factor when that is required);
- the network still has **no** active administrator (if one has appeared meanwhile, the request is refused and stays open
  until it expires or is refused);
- your name differs from both the first and the second approver.

It prints `request ... applied: member ... is now an administrator`. Other open requests of that network are closed as
`superseded`.

To refuse (any operator, at any open stage, including the first approver):

    circula admin-recovery refuse -network <slug> -request <id> -operator "<your name>" -reason "ticket 42: withdrawn"

| Result | Meaning |
|---|---|
| `not-found` | No request with that id in that network (a request id of another network is not found too) |
| `invalid-transaction-state` | The request is already applied, objected, refused, expired or superseded; the objection period has not ended (finalise) or has ended (objection refused); or the network has an active administrator again; or the requester is no longer an active member (or lacks a second factor when `require-mfa-admins` is on). Refuse the request in that case |
| `forbidden` | The second approval used the first approver's name, or the finalising operator used the name of either approver |
| `validation-failed` | Missing or too long `-operator` or `-reason` |

Exit codes: 0 success, 1 refused or failed, 2 usage.

## Expiry

A request is open for **7 days** from the member's ask (provisional value, `domain.AdminRecoveryTTL`) until its second
approval. A request in its objection period is not bound by that limit: it expires **7 days after the objection period
ends** (`domain.AdminRecoveryFinalizeWindow`) if no operator finalises it. The job runner of `serve` closes expired
requests, audits `admin_recovery.expired` and notifies the members; an approval, objection or finalisation attempt on an
expired request does the same and is refused. The member may ask again.

## Temporary appointment (14 days)

An appointment made by finalisation is **temporary**: the role ends **14 days** after it is applied
(`domain.AdminRecoveryTermLength`; the term is recorded once in `admin_recovery_terms`, and its end is exactly 14 days
after the applied time). The term is never extended or shortened.

- **While the term runs**, the appointee has the ordinary administrator powers, but may **not grant or revoke the
  administrator role**, to themselves or to anyone else, and may **not remove, suspend or reinstate an administrator**
  (refused as forbidden, nothing changes). Reviewer roles stay open to them. This stops a temporary appointment from turning into permanent authority. Making an administrator
  permanent needs an approved process that the owner has not yet specified.
- **When the term has ended**, the role stops counting as administrator at once, based on the clock: the network is
  again *administrator required*, and a new request can be made (by anyone eligible, including the former appointee).
- **Revocation.** The background job runner in `serve` (`jobRunner.expire` in `cmd/circula/serve.go`) runs term expiry
  automatically on its schedule, so revocation and its audit event do not wait for manual intervention. Operators can
  also trigger it explicitly on demand:

  ```
  circula admin-recovery expire
  ```

  Both paths call `ExpireAdminRecoveryTerms`: it revokes the role assignment of every appointment whose term has ended,
  audits each as `admin_recovery.term_ended` (network and platform scope, actor type system) and tells every current
  member. It is **idempotent**: a second run revokes nothing. It never touches a lasting administrator role, including
  one the same member holds. It takes no `-operator` or `-reason`, because the term end is a clock fact, like the
  expiry job.

Until an ended term is revoked by `jobRunner.expire` or the CLI command, the role row is still listed in the member
directory as held, but it confers no authority: authorization checks (including dual-control approval of a pending
adjustment) and `ListActiveRecoveryTerms` stop counting it from the exact moment the 14-day term ends.

## What is recorded

| Step | Audit action | Scope | Actor type |
|---|---|---|---|
| Member asks | `admin_recovery.requested` | network | member |
| First approval | `admin_recovery.approved` | platform and network | platform_operator |
| Second approval (objection period opens) | `admin_recovery.objection_period` | platform and network | platform_operator |
| Objection | `admin_recovery.objected` (objector identity in the audit record only) | platform and network | member |
| Finalisation | `admin_recovery.applied`, plus `role.granted` for the member | platform and network (`role.granted`: network) | platform_operator |
| Refusal | `admin_recovery.refused` | platform and network | platform_operator |
| Term ended, role revoked (`expire`) | `admin_recovery.term_ended` | platform and network | system |
| Expiry | `admin_recovery.expired` | platform and network | system |
| Other open request closed | `admin_recovery.superseded` | platform and network | system |
| Operator lists requests | `admin_recovery.listed` (reason, operator name, counts; subjects: the requesters shown) | platform, and each network shown | platform_operator |

Members see these steps on the *Administrator recovery* page and through `GET /api/v1/admin-recovery/events` without
operator names, reasons or the objector's identity; the appointed administrator sees the full events in the audit log.
Table: `admin_recovery_requests` (append-only, one transition per step, enforced by triggers; migration 0029 added the
objection period by rebuilding the table, and kept every existing row). Table: `admin_recovery_terms` (migration 0030,
append-only; one row per applied appointment, with its end time).

## Residual risk

- **Operator identity is a typed label.** The build has no stored operator accounts: `admin create-operator` creates an
  ordinary person, and operator commands take a free-text `-operator` name, as break-glass and platform suspension do.
  The service and the schema refuse the same name twice, but they cannot tell whether two different names were typed
  by one person. Dual approval and finalisation therefore depend on your organisation's procedure: named staff, each
  running their own command, with the ticket recording each name. The member notices and the audit log make every step
  visible to the network.
- **Database access bypasses everything.** Whoever can write the SQLite file can change rows directly (TA-5). The
  triggers stop accidental or partial edits (an applied request needs a different label from each approver and the
  member's own admin role row), not a determined operator with file access.
- **The objection period is a delay, not a veto by the network's administrators.** The network has no administrator
  during it, so the members' objection is the only check besides the operators' own procedure. Members who do not
  read their inbox cannot object.
