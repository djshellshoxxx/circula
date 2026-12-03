# Operator break-glass (SEC-013)

Platform staff have no routine access to a network. When they must act (support, incident, repair), they open a
time-boxed break-glass session, and a second registered operator confirms it with their own password before it gives
any access (DEC-014 two-person rule). The network's administrators can read the record. Decisions and open points:
[`docs/specs/addenda/SEC-013.md`](../specs/addenda/SEC-013.md) (decisions 15 to 21 for the two-person rule).

## Operator commands

All take the usual `-config`/`-database` flags and the single-writer lock, so stop `serve` first (like
`admin create-operator`).

```sh
# once per operator: the first alone, the second with the first as sponsor, later ones with two sponsors
circula break-glass operator add -name "Olga"
circula break-glass operator add -name "Sam" -sponsor "Olga"
circula break-glass operator add -name "Kim" -sponsor "Olga" -second-sponsor "Sam"
circula break-glass operator disable -name "Kim" -by "Olga" -reason "left the team"
circula break-glass operator list

# Olga, in her own shell session
circula break-glass open  -network SLUG -operator "Olga" -second-operator "Sam" -reason "ticket 42: lost admin" [-ttl 2h]
# Sam, in his own shell session, with the code Olga gives him by phone or chat
circula break-glass confirm -session ID -operator "Sam"
circula break-glass list  -network SLUG
circula break-glass grant-admin -network SLUG -login member@example.org -reason "ticket 42"
circula break-glass close -session ID [-reason TEXT]
```

* Secrets never go on the command line. Each command reads them from stdin, one per line, or from the environment:
  `CIRCULA_BREAK_GLASS_PASSWORD` (your own password: the new operator's for `operator add`, the `-by` operator's for
  `operator disable`), `CIRCULA_BREAK_GLASS_CODE` (the confirmation code, `confirm` only, after the password),
  `CIRCULA_BREAK_GLASS_SPONSOR_PASSWORD` and `CIRCULA_BREAK_GLASS_SECOND_SPONSOR_PASSWORD` (`operator add`).
  Operator passwords follow the person rules (length, common list, not containing the name). They cannot be changed:
  disable the operator and enrol a new name. Operators are not person accounts and have no web sign-in.
* `open` authenticates `-operator` and needs `-second-operator` to be another active registered operator. It prints the
  session id and a one-time confirmation code. The session is **pending** and grants nothing: every gated command
  refuses exactly as without a session. Give the code to the second operator only.
* `confirm` must be run by the named second operator, with their own password and the code, within 15 minutes of
  opening (never after the expiry). The opener cannot confirm, another operator cannot, a code from another session does
  not match, and a session confirms once. Each refusal is audited with a reason code. An unconfirmed session ends at
  its deadline as `not confirmed`.
* `-ttl` defaults to 4h and is capped at 4h, counted from opening: `-ttl 99h` opens a 4 h session.
* Every active administrator of the network gets an inbox notice when the session is requested, when it is confirmed
  and when it closes, expires or ends unconfirmed (operators, reason, times; DEC-014 c).
* `grant-admin` needs a live (confirmed) session of that network, an existing person who is an active member, and a
  reason. The member holds the admin role until the session closes or expires, whichever is first. Nothing else is needed to take it away.
  The role reads and stabilises only (DEC-014 a): no adjustments, approvals, reversals, limit changes, dispute
  decisions, invitations, admissions or password resets. The list is in the addendum ("Guarded paths").
* `reset-password`, `reset-mfa` and `unlock` for an administrator, `dual-control`, `credit-limit` and
  `network-limits` need a live (confirmed) session of the network (each administered network, for the person commands).
* The reason is shown to the network's administrators. Do not put secrets or personal data in it.

## What gets written

| Action | Audit action | Where |
|---|---|---|
| open (pending) | `break_glass.opened` (status, both operators and their ids, confirm-by, expiry) | platform scope and network scope |
| open refused (authentication, unknown, disabled or identical second operator) | `break_glass.open_refused` | both (platform only if the network is unknown) |
| confirm | `break_glass.confirmed` | both |
| confirm refused | `break_glass.confirm_refused` (reason code, operator ids) | both (platform only if the session is unknown) |
| not confirmed in time (next operator call or job) | `break_glass.unconfirmed` | both |
| close | `break_glass.closed` | both |
| expiry noticed (next operator call or job) | `break_glass.expired` | both |
| grant-admin | `break_glass.role_granted` (subject = the member, so they see it in their own audit view) | both |
| operator add, disable, refused | `platform_operator.enrolled`, `.disabled`, `.refused` | platform scope |

Actor type is `platform_operator`; the operator label is in the event summary. No password, code or unmatched name is
ever written: refusals carry a reason code and the ids of registered operators only.

## For developers

* `Service.RequireBreakGlass(ctx, netID)` returns `forbidden` unless the network has a live session: open, unexpired
  and confirmed (`LiveBreakGlass` is the one query every gate reads). **Every new operator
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
* Tables: `break_glass_sessions` (CHECK: at most 4 h; trigger: only a single close), `break_glass_grants` (append only),
  and since migration 0030 `platform_operators` (only active to disabled, once), `break_glass_requests` (immutable:
  opener, named confirmer, confirm-by, session-bound SHA-256 of the code) and `break_glass_confirmations` (immutable;
  primary key = session, so one confirmation; a trigger admits only the named operator, before the deadline, on an open
  session).
* Adapters: CLI `cmd/circula/breakglass.go`; page `/n/{slug}/admin/break-glass` (`internal/web/h_breakglass.go`), read only.

## Not covered

The operator can still read or write the database file directly (TA-5); the two-person rule binds the command path,
not someone with root on the host. `restore` and `migrate` are not gated by decision but write a platform audit event;
`admin create-operator` (a person account, not a platform operator) and `revoke-sessions` are not gated. See the
addendum for the list.
