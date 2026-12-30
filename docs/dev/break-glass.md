# Operator break-glass (SEC-013)

Platform staff have no routine access to a network. When they must act (support, incident, repair), they open a
time-boxed break-glass session. The network's administrators can read the record. Decisions and open points:
[`docs/specs/addenda/SEC-013.md`](../specs/addenda/SEC-013.md).

Appointing a lasting administrator for a network that has none is not a break-glass action: it is the separate,
dual-approved, member-initiated process in [`docs/ops/admin-recovery.md`](../ops/admin-recovery.md) (GOV-021), which
uses no session or grant. Ordinary break-glass below is unchanged by it; its second approver remains open (DEC-014).

## Operator commands

All take the usual `-config`/`-database` flags and the single-writer lock, so stop `serve` first (like
`admin create-operator`).

```sh
circula break-glass open  -network SLUG -operator "Olga" -second-operator "Sam" -reason "ticket 42: lost admin" [-ttl 120m] [-notify-delay DUR] [-notify-delay-condition COND] [-escalation-operator NAME -escalation-reason TEXT]
circula break-glass list  -network SLUG
circula break-glass grant-admin -network SLUG -login member@example.org -reason "ticket 42" [-session ID] [-operator "Olga"]
circula break-glass close -session ID [-reason TEXT] [-operator "Olga"]
circula break-glass report -session ID -author "Olga" -actions TEXT -data-accessed TEXT -remediation resolved|monitoring|follow_up_required [-follow-up TEXT]
circula break-glass review -session ID -reviewer "Ravi" -outcome compliant|concerns_noted|escalation_required -findings TEXT
circula break-glass deliver-notices
```

* `-ttl` defaults to 120m and is capped at 120m: `-ttl 99h` opens a 120m session. Pre-existing historical rows keep
  their stored timestamps; a `BEFORE INSERT` trigger (`0035_emergency_accountability.sql`) enforces the 120-minute cap
  for all new sessions.
* `-second-operator` is required: the colleague who approved the session. It must differ from `-operator`. It is kept in
  the `break_glass.opened` audit payloads and shown by `list` (DEC-014 b).
* Every active administrator of the network gets an inbox notice when the session opens and when it closes or expires
  (operators, reason, times; DEC-014 c). `-notify-delay` defaults to `0` (immediate delivery); it may defer delivery up
  to 24h without a condition or up to 72h only with a documented `-notify-delay-condition`. Delays above 72h are refused.
  Deferred notices are delivered automatically by the expiry job (`serve.go`) or via `break-glass deliver-notices`.
* Post-emergency accountability: after a session closes or expires, submit one immutable report within 24h (`report`).
  An independent operator distinct from the session operator, second operator, and report author records a review
  (`review`); lasting active network administrators may also record independent reviews via
  `Service.RecordAdminBreakGlassReview`.
* Repeated abuse protection: opening a session is blocked and audited (`break_glass.abuse_blocked`) if the network has
  an overdue unreported session (>24h past close/expiry without a report), reaches the rolling 24h session cap
  (default 3), or is within a configured cooldown, unless a distinct third `-escalation-operator` supplies
  `-escalation-reason` (with a 2× hard ceiling in 24h that cannot be bypassed).
* `grant-admin` needs an open session of that network, an existing person who is an active member, and a reason. Pass
  `-session ID` when more than one live session exists for the network (omitting `-session` fails closed when ambiguous).
  The member holds the admin role until the session closes or expires, whichever is first. Nothing else is needed to take it away.
  The role reads and stabilises only (DEC-014 a): no adjustments, approvals, reversals, limit changes, dispute
  decisions, invitations, admissions, password resets, or reinstatement of suspended administrators/reviewers. The list is in the addendum ("Guarded paths").
* `reset-password`, `reset-mfa` and `unlock` for an administrator (active or suspended), plus `dual-control`, `credit-limit` and `network-limits` need an open session of
  the network (each administered network, for person-level credential commands). Each accepts `-session ID` (comma-separated `-session ID1,ID2` on person-level commands) and optional `-operator NAME` so audit rows record the bound session and operator identities.
* The reason is shown to the network's administrators. Do not put secrets or personal data in it.

## What gets written

| Action | Audit action | Where |
|---|---|---|
| open | `break_glass.opened` | platform scope and network scope |
| close | `break_glass.closed` | both |
| expiry noticed (next operator call or job) | `break_glass.expired` | both |
| grant-admin | `break_glass.role_granted` (subject = the member, so they see it in their own audit view) | both |
| notice deferred | `break_glass.notice_deferred` | platform scope |
| deferred notice delivered | `break_glass.notice_delivered` | both |
| accountability report submitted | `break_glass.report_submitted` | both |
| independent operator review | `break_glass.reviewed` | both |
| network admin independent review | `break_glass.admin_reviewed` | both |
| repeated abuse guard blocked open | `break_glass.abuse_blocked` | both |

Actor type is `platform_operator` (or `network_administrator` for `break_glass.admin_reviewed`); the operator label is in the event summary.

## For developers

* `Service.RequireBreakGlass(ctx, netID)` returns `forbidden` unless the network has a live session. **Every new operator
  command that reads or changes a network's data or rights must call it first** (for example a data repair). Inside a
  write unit use `operatorNetwork` (resolves the network, closes expired sessions, then checks). Do not add an operator
  path without it.
* A new value-moving or credential path for administrators must call `principal.requireLasting` and get a row in the
  addendum's guarded-path table.
* Operator methods take `domain.SystemActor(...)` and refuse any other actor (`requireSystem`).
* Role expiry lives in one place: `applyBreakGlassRoles`, called from `service.open` (`principal.go`). It adds the roles
  of grants whose session is live *now* to the in-memory member. Permanent roles (`role_assignments`) are unchanged, and
  `CountActiveAdmins` / last-administrator guards do not count break-glass admins.
* `Service.ExpireBreakGlass` and `Service.DeliverDueBreakGlassNotices` are called from the job runner's expiry job (`cmd/circula/serve.go`). Both are idempotent.
* Tables: `break_glass_sessions` (insert trigger: at most 120 m; update trigger: only a single close), `break_glass_grants` (append only),
  `break_glass_notifications` (no delete, delivered once, CHECK ≤ 24h default / ≤ 72h with condition), `break_glass_reports` (append only, UNIQUE per session), `break_glass_reviews` (append only).
* Adapters: CLI `cmd/circula/breakglass.go`; page `/n/{slug}/admin/break-glass` (`internal/web/h_breakglass.go`), read only.

## Not covered

The operator can still read the database file directly (TA-5). `restore` and `migrate` are not gated by decision but
write a platform audit event; `create-operator` and `revoke-sessions` are not gated (`reset-mfa` and `unlock` for an
administrator — active or suspended — are gated since decision 14). See the addendum for the list.
