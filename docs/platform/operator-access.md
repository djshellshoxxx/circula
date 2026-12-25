# Platform operator access policy

Version: 1.2-draft
Date: 2026-12-24
Status: draft for counsel review (RSK-027). Not in force until the platform operator publishes it with a launch date.
Specification: GOV-026, SEC-013 (decisions in [addenda/SEC-013.md](../specs/addenda/SEC-013.md)), DEC-014, DECISIONS §6.
Applies to hosted deployments only. Self-hosted operators write their own equivalents.

## In short

Platform staff cannot see your network's trades, balances, members' details or dispute text through any product screen.
In a few cases staff need to reach a network to repair something. They can do that only through a **break-glass
session**: a short, recorded, announced window. You are told when it opens and when it ends, and you can read the record.

## When staff may open a session

Only for one of these:

- **Incident:** something is broken or unsafe and staff must look at or stabilise a network to fix it.
- **Administrator request:** a network administrator asked for help staff can give only from the platform side, for
  example an administrator who lost access, or a limit change the network's own rules do not allow.
- **Legal process:** a court order or other legal duty requires it.

Convenience, curiosity and routine support are not reasons. Support staff do not look at network financial data for
support requests (GOV-027).

## What staff must do first

1. **Write down the reason.** It is recorded and shown to you.
2. **Name a second staff member.** A different person from the one opening the session, recorded on the session. The
   software records the name; it cannot prove that the second person really took part, so that is a duty of staff.
3. **Accept a time limit.** A session lasts at most 120 minutes (2 hours) and ends by itself. Staff can close it earlier.
   Longer work needs a new session, with a new reason, and you are told again. Repeated sessions beyond the rolling
   24-hour cap (default 3) or while an accountability report is overdue (>24 hours after close/expiry) require escalation
   by a distinct third operator.

## What you will see

- **An inbox notice when a session opens,** naming the operator, the second operator, the reason and the expiry, and
  **another when it closes or expires.** Every administrator of the network gets them. Ordinary members do not.
  Immediate delivery is the default. Notification may be deferred by at most 24 hours, or up to 72 hours only under a
  documented approved condition (such as legal hold or active incident containment); deferral beyond 72 hours is
  technically refused and every deferral is audited at platform scope.
- **Post-emergency accountability report and independent review.** Within 24 hours after a session closes or expires,
  staff must file an immutable accountability report summarising actions taken, data accessed, and remediation status.
  An independent operator (distinct from the opening operator, second operator, and report author) reviews it, and
  lasting network administrators may record an independent review as well.
- **The "Operator access" page** (administration menu, `/n/<name>/admin/break-glass`): every session with operator,
  second operator, status, times and reasons.
- **Audit entries** for opening, closing, expiry, deferred/delivered notices, accountability reports, independent
  reviews, abuse-guard blocks, and any role lent during the session. They cannot be changed or hidden.

## What break-glass access cannot do

A session lets staff read and stabilise. It does **not** let them, or anyone they lend the administrator role to,
move credit, take over an account or make lasting decisions in your network. Not possible under a session: creating
adjustments, setting a member's credit limit as a network administrator, reversing trades, resolving disputes,
issuing invitations, deciding memberships or join requests, resetting a member's password through the network's
screens, and approving or rejecting another administrator's dual-control request. Those need a normal, lasting
administrator or reviewer role. The full table is in the SEC-013 addendum (guarded paths).

What staff can do: read data needed for the repair, suspend or resume the network, post announcements, record
decisions that move nothing, verify the ledger, and, with a session, make the operator changes listed next.

## Operator commands and sessions

These need a live session of the affected network and are refused without one:

- `dual-control` (the approval threshold),
- `credit-limit` and `network-limits` (raising limits you asked for in writing),
- `reset-password`, `reset-mfa` and `unlock` **for a person who is an active administrator**. If that person
  administers several networks, a live session of **each** of them is needed. Staff reset or unlock ordinary members
  without a session; those actions are still audited.

These need no session but are always audited at platform level:

- `restore` (restoring a backup; this also invalidates old sign-in credentials) and
- `migrate` (upgrading the database).

Neither reads your network's data as a feature; they work on the whole database.

## Support

Support staff do not access network financial data for support requests unless break-glass applies (GOV-027).

## Changes

A material change is announced to network administrators at least 14 days before it takes effect (DEC-025).
