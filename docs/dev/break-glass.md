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
circula break-glass open  -network SLUG -operator "Olga" -second-operator "Sam" -reason "ticket 42: lost admin" [-ttl 2h]
circula break-glass list  -network SLUG
circula break-glass grant-admin -network SLUG -login member@example.org -reason "ticket 42" [-session ID] [-operator "Olga"]
circula break-glass close -session ID [-reason TEXT] [-operator "Olga"]
```

* `-ttl` defaults to 4h and is capped at 4h: `-ttl 99h` opens a 4 h session.
* `-second-operator` is required: the colleague who approved the session. It must differ from `-operator`. It is kept in
  the `break_glass.opened` audit payloads and shown by `list` (DEC-014 b).
* Every active administrator of the network gets an inbox notice when the session opens and when it closes or expires
  (operators, reason, times; DEC-014 c).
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

Actor type is `platform_operator`; the operator label is in the event summary.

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
* `Service.ExpireBreakGlass` is called from the job runner's expiry job (`cmd/circula/serve.go`). It is idempotent.
* Tables: `break_glass_sessions` (CHECK: at most 4 h; trigger: only a single close), `break_glass_grants` (append only).
* Adapters: CLI `cmd/circula/breakglass.go`; page `/n/{slug}/admin/break-glass` (`internal/web/h_breakglass.go`), read only.

## Not covered

The operator can still read the database file directly (TA-5). `restore` and `migrate` are not gated by decision but
write a platform audit event; `create-operator` and `revoke-sessions` are not gated (`reset-mfa` and `unlock` for an
administrator — active or suspended — are gated since decision 14). See the addendum for the list.
