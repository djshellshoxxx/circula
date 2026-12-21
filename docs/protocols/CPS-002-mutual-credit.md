# CPS-002 — Mutual-Credit Ledger, Settlement, Capacity, and Reconciliation

- **Status:** Authoritative normative protocol specification (code-pinned)
- **Protocol Version:** `1.0.0`
- **Pinned Source Baseline:** `41bee41549c3e4c70c66cb2b31e860d5ec72e07f` (post-PR #168 `main`, merged in `98fefe5`)
- **Licence:** `AGPL-3.0-only` (DEC-004 adopted 2026-12-16; commercial dual licence terms unpublished, see [`LICENSING.md`](../../LICENSING.md))
- **Authoritative Precedence:** Existing specifications [`docs/specs/00-conventions.md`](../specs/00-conventions.md) through [`docs/specs/13-assumptions-risks-decisions.md`](../specs/13-assumptions-risks-decisions.md) and [`docs/DECISIONS.md`](../DECISIONS.md) govern product policy. This document specifies the exact language-neutral mutual-credit ledger rules so an independent team can implement a conformant Circula client, verifier, or SDK without inspecting Go source code.

> [!IMPORTANT]
> **Authority Classification Boundary**
> 1. **Normative Implemented Rules (Sections 1–9):** Derived directly from and pinned to `41bee41549c3e4c70c66cb2b31e860d5ec72e07f`. Every constant, state transition, arithmetic guard, SQL predicate, and failure code is verified against the reference implementation.
> 2. **Approved 2026-12-16 Owner Directions (Section 10.2):** Recorded owner directions not yet universally built or containing unresolved open semantics (listed verbatim from `docs/DECISIONS.md` Section 6). Implementers MUST NOT invent defaults for open semantics.
> 3. **Experimental / Unadopted Proposals (Section 10.3):** PR #163 adaptive economic rules and `internal/econ/` pure modules are NOT active ledger posting rules and are NOT promoted by this specification.

---

## 1. Platform-Wide Ledger Invariants (`LED-1` .. `LED-7`)

Every conformant Circula ledger implementation MUST enforce all seven invariants across every network (tenant). None of these invariants are configurable by network policy (`DOM-028`).

| ID | Normative Rule | Enforcement Layers in Reference Baseline |
|---|---|---|
| **LED-1** | **Zero-sum conservation.** Every posted transaction MUST produce exactly two ledger entries summing to `0` (`-amount` on payer, `+amount` on payee). Across every account in a network (including its single system account), both the sum of all cached account balances and the sum of all ledger entries MUST equal `0`. | `postTx` two-leg insert; DB trigger `tx_complete_needs_entries`; `VerifyLedger` checks `TxProblems` and `Totals` (`sumSaturating`). |
| **LED-2** | **Append-only entries.** Ledger entries (`entries`), status events (`transaction_status_events`), posting credit witnesses (`posting_credit_checks`), audit events (`audit_events`), and network policies (`network_policies`) MUST NEVER be updated or deleted. Corrections MUST be posted as new compensating transactions (`reversal` or `adjustment`). | DB `BEFORE UPDATE` / `BEFORE DELETE` `RAISE(ABORT)` triggers + `PRAGMA recursive_triggers(1)` (blocks `INSERT OR REPLACE` overwrite); `tx_terms_immutable` + `tx_no_delete`. |
| **LED-3** | **Balance derivability.** Every account's cached balance MUST equal the exact arithmetic sum of all posted entries for that account. | `AddBalance` called exclusively inside `postTx` in the same write unit as `InsertEntry`; `VerifyLedger` checks `BalanceMismatches`. |
| **LED-4** | **Atomic two-leg posting & idempotent retry.** Both posting legs, cached balance updates, transaction completion, status event, credit-check witness, required audit event, and durable idempotency record MUST commit or roll back atomically in one serialized write unit. Retrying a valid command with the same idempotency key and identical payload MUST return the original result without reposting. | Single serialized write unit (`BEGIN IMMEDIATE` + in-process write gate); `idempotent()` writes `idempotency_keys` in same unit; failures roll back and are not cached. |
| **LED-5** | **Credit-limit enforcement & over-limit incoming recovery.** A posting MUST NOT worsen a non-system account's balance below `-EffectiveLimit`. A debit MUST be refused if `balance - amount < -EffectiveLimit`, even if the account is already below a newly lowered limit. An incoming credit (`+amount`) that improves an already over-limit account MUST be permitted; it does NOT authorize any further debit while still at or below `-EffectiveLimit`. The network's system account has NO credit limit (`DOM-026`) but remains subject to the signed balance bound (`±2^62`). Capacity MUST be checked inside the same serialized write unit as posting. | `checkCapacity` inside `postTx` after fresh account read; immutable `posting_credit_checks` witness persisted with every negative entry; `checkHistoricalLimits` replays against immutable witnesses. |
| **LED-6** | **Atomic audit coupling.** Every ledger-affecting or governance state change MUST append its required hash-chained audit event in the exact same atomic write unit (see [`CPS-013-audit-integrity.md`](CPS-013-audit-integrity.md)). | Caller writes `s.audit(...)` inside the same `Store.Update` callback as `postTx` / `transition`. |
| **LED-7** | **Exact integer money.** All monetary amounts, limits, reservations, and balances MUST be represented as signed 64-bit integers (`int64`) in minor units. Trade, reversal, adjustment, and grant amounts MUST be strictly positive (`> 0`). Floating-point types MUST NOT be used anywhere in parsing, storage, arithmetic, or serialization of money. | `int64` minor units; DB `CHECK (amount > 0)` and `CHECK (amount <> 0)`; `ParseAmount`, `FormatAmount`, `AddChecked`, `AddBounded`. |

---

## 2. Monetary Representation and Checked Arithmetic

### 2.1 Integer Scale and Bounds

All monetary quantities are expressed in **minor units** (signed 64-bit two's-complement integer `int64`, range `[-9223372036854775808, 9223372036854775807]`). A network's currency defines an immutable decimal scale `decimals` in `[0, 4]` (`MaxDecimals = 4`, DEC-050).

| Constant | Exact Value | Purpose |
|---|---|---|
| `MaxDecimals` | `4` | Platform maximum decimal places (`0..4`; default `2`). Scale MUST NOT change after network creation (`DOM-031`). |
| `MaxPolicyAmount` | `2^50` (`1125899906842624`) | Upper bound on policy monetary caps (`default_credit_limit`, `max_tx_amount`, `signup_grant`, `dual_control_threshold`) and administrative adjustment amounts. |
| `MaxBalance` | `2^62` (`4611686018427387904`) | Hard symmetric bound `[-2^62, +2^62]` on every cached account balance, including the system account (`A3-03`, migration `0015_balance_bound.sql`). |
| `DefaultMaxTxAmount` | `100_000_000` (`1,000,000.00` at 2 decimals) | Default per-transaction cap for new networks (DEC-056). |

### 2.2 Checked Addition and Balance Bound

Implementations MUST provide exact overflow-checked 64-bit signed addition and balance-bounded addition:

- **`AddChecked(a: int64, b: int64) -> (int64, bool)`**
  - Returns `(0, false)` if `(b > 0 AND a > INT64_MAX - b)` OR `(b < 0 AND a < INT64_MIN - b)`.
  - Otherwise returns `(a + b, true)`.
- **`AddBounded(balance: int64, delta: int64) -> (int64, bool)`**
  - Evaluates `(next, ok) = AddChecked(balance, delta)`.
  - Returns `(0, false)` if `!ok` OR `next > 2^62` OR `next < -2^62`.
  - Otherwise returns `(next, true)`.

### 2.3 Human Decimal String Parsing and Formatting

For user-facing decimal inputs (distinct from JSON API minor-unit strings specified in [`CPS-017-interoperability-versioning.md`](CPS-017-interoperability-versioning.md)):

- **`ParseAmount(s: string, decimals: int) -> (int64, error)`**
  1. If `decimals < 0` or `decimals > 4`: fail with `validation-failed` (`field: "decimals"`, `detail: "out of range"`).
  2. Trim leading and trailing Unicode whitespace from `s`. If empty: fail with `validation-failed` (`field: "amount"`, `detail: "required"`).
  3. Split `s` on the first `.` into `(whole, frac, hasDot)`.
  4. If `whole == ""` OR `(hasDot AND frac == "")`: fail with `validation-failed` (`field: "amount"`, `detail: "not a number"`).
  5. Every byte of `whole` and `frac` MUST be an ASCII decimal digit `'0'..'9'`. Any sign (`+`, `-`), second `.`, exponent (`e`/`E`), separator, or whitespace fails with `validation-failed` (`field: "amount"`, `detail: "not a number"`).
  6. If `len(frac) > decimals`: fail with `validation-failed` (`field: "amount"`, `detail: "too many decimal places"`).
  7. Right-pad `frac` with `'0'` to length `decimals`. Concatenate `whole || frac` and strip all leading `'0'` bytes.
  8. If the stripped string is empty: return `(0, nil)`. (Zero parses cleanly; callers enforce `> 0` for financial commands.)
  9. If `len(digits) > 19` OR parsing as signed base-10 64-bit integer overflows `INT64_MAX`: fail with `validation-failed` (`field: "amount"`, `detail: "too large"`).
  10. Return `(value, nil)`.

- **`FormatAmount(v: int64, decimals: int) -> string`**
  1. Compute exact unsigned magnitude `u: uint64`: if `v < 0`, compute `u = uint64(-(v + 1)) + 1` (handles `INT64_MIN` without signed overflow); else `u = uint64(v)`.
  2. Render `u` in base-10 ASCII digits `s`.
  3. If `decimals > 0`:
     - If `len(s) <= decimals`, prepend `(decimals - len(s) + 1)` `'0'` characters.
     - Insert `.` immediately before the final `decimals` characters.
  4. If `v < 0`, prepend `'-'`.
  5. Return `s`.

### 2.4 Aggregate Summation Without Overflow

Because individual account balances are bounded by `±2^62`, a prefix sum across many accounts or entries MAY temporarily exceed `INT64_MAX` or `INT64_MIN` even when the final network sum cancels to `0` (`A3-03`). Verification and reconciliation MUST compute aggregate totals using arbitrary-precision integer arithmetic (or saturating fallback after exact `BigInt` accumulation, as in `sumSaturating` in `internal/store/sqlite_verify.go`):

- If the exact `BigInt` total fits in `int64`, return its exact `int64` value.
- If the exact `BigInt` total exceeds `INT64_MAX`, saturate to `INT64_MAX`; if below `INT64_MIN`, saturate to `INT64_MIN`. Thus any genuinely non-zero sum is guaranteed to be reported as a conservation mismatch rather than a driver/overflow crash.

---

## 3. Core Mutual-Credit Entity Model

### 3.1 Networks and Accounts

1. **Tenant Isolation (`ARC-007`, `DOM-001`):** Every entity (`Member`, `Account`, `Transaction`, `Entry`, `StatusEvent`, `Dispute`, `Listing`, `Policy`, `AuditEvent`, `PostingCreditCheck`) is strictly scoped by `network_id` (UUIDv7). No transaction, entry, balance, or credit limit crosses networks.
2. **Network Lifecycle (`NetworkStatus`):**
   - `setup` — created, not yet open for trade.
   - `active` — open for trading unless `len(Suspensions) > 0`, `AdminRequired == true`, closure prevents trading, or the network is frozen (`CodeNetworkFrozen` / HTTP 423) due to failed ledger verification.
   - `closed` — permanently closed; read and export remain available, no postings permitted.
3. **Accounts (`accounts`):**
   - Each network has **exactly one** system account (`is_system = true`, `member_id = ""` / `NULL`).
   - Each member who passes `pending` has **exactly one** member account (`is_system = false`, `member_id = member.ID`).
   - Every account starts at `balance = 0`.
   - Each account carries optional `limit_override: *int64` (`>= 0`, `NULL` means use network default) and optional `limit_override_until: *time.Time` (UTC milliseconds; `NULL` means non-expiring override).
   - Account operational state (`AccountState`) is derived strictly from `MemberStatus` (`DOM-004`):
     - `active` -> `active`
     - `suspended` -> `frozen`
     - `pending` | `departed` -> `closed`

### 3.2 Transaction Kinds (`TxKind`)

| Kind | Payer Account | Payee Account | Lifecycle Entry | Mandatory Reason | `original_tx_id` | Dispute Eligible |
|---|---|---|---|---|---|---|
| `trade` | Member A | Member B (`A != B`) | Created `proposed`; posted on counterparty `accept` | Optional (`note` <= 500 chars) | MUST be empty / `NULL` | Yes, while `completed` and `now <= dispute_deadline_at` |
| `reversal` | Original Payee | Original Payer | Inserted `proposed` and posted in same atomic unit | Required (`1..500` chars) | MUST reference original non-reversal tx | No (`DOM-019`, DEC-063) |
| `adjustment` | Member (debit) OR System (credit) | System (debit) OR Member (credit) | Inserted `proposed` and posted in same atomic unit (or pending dual-control request per SEC-011) | Required (`1..500` chars) | MUST be empty / `NULL` | No (DEC-063) |
| `grant` | System Account | Member Account | Inserted `proposed` and posted in same atomic unit on member activation (`signup_grant > 0`) | Required (`1..500` chars) | MUST be empty / `NULL` | No (DEC-063) |

**Immutable Transaction Terms (`tx_terms_immutable`):** Once inserted, `id`, `network_id`, `kind`, `payer_account_id`, `payee_account_id`, `amount`, `proposed_at`, `reason`, `original_tx_id`, `listing_id`, `created_by`, and `expires_at` MUST NEVER be modified. Only `status`, `accepted_by`, `reversed_total`, `completed_at`, `ledger_seq`, `dispute_deadline_at`, and `dispute_policy_version` may transition via authorized commands.

### 3.3 Network Policy Bounds (`internal/domain/policy.go`)

Network policies are append-only versioned records (`network_policies(network_id, version)`). Policy changes are prospective (`DOM-030`, `GOV-001`): proposal expiry binds at proposal creation (DEC-037); dispute deadline binds at trade completion (`DOM-017`); dispute response and re-review periods bind at dispute opening (`PolicyVersion`).

| Field | Range / Allowed Values | Default |
|---|---|---|
| `currency_name` | `1..40` bytes, non-empty | `"credit"` |
| `decimals` | `0..4` (immutable after creation) | `2` |
| `default_credit_limit` | `0..2^50` | `0` |
| `max_tx_amount` | `1..2^50` | `100_000_000` |
| `proposal_expiry_days` | `1..365` | `7` |
| `dispute_window_days` | `1..3650` | `30` |
| `response_period_days` | `0..90` (`0` = no wait) | `7` |
| `re_review_window_days` | `1..365` | `14` |
| `limit_warning_days` | `0..3650` (`0` = off) | `0` |
| `limit_warning_percent` | `1..100` | `80` |
| `join_mode` | `invite` \| `approval` \| `open` | `"invite"` |
| `departure_rule` | `retain` \| `settle-to-zero` | `"retain"` |
| `signup_grant` | `0..2^50` (`0` = disabled) | `0` |
| `dual_control_threshold` | `0..2^50` (`0` = disabled) | `0` |
| `inactivity_days` | `0` OR `30..3650` | `0` |
| `default_flag_blocks_payer` | boolean | `false` |
| `directory_visibility` | `"members-only"` only | `"members-only"` |

---

## 4. Authoritative State Machines

### 4.1 Transaction Status State Machine (`DOM-010`, `internal/domain/statemachine.go`)

Persisted statuses: `proposed`, `completed`, `declined`, `cancelled`, `expired`, `disputed`, `reversed`.
The conceptual status `accepted` is **transient** inside the atomic acceptance write unit and is **NEVER persisted** (DEC-036; DB `CHECK` constraint forbids `'accepted'`; API status filters reject `'accepted'`).

| Current Status | Command (`TxCommand`) | Next Status | Financial Effect | Terminal? |
|---|---|---|---|---|
| `proposed` | `accept` | `completed` | Atomic two-leg posting (`-amount`, `+amount`) | No |
| `proposed` | `decline` | `declined` | None; releases payer reservation (if `pay`) | **Yes** |
| `proposed` | `cancel` | `cancelled` | None; releases payer reservation (if `pay`) | **Yes** |
| `proposed` | `expire` | `expired` | None; releases payer reservation (if `pay`) | **Yes** |
| `completed` | `open_dispute` | `disputed` | None | No |
| `completed` | `reverse_partial` | `completed` | New `reversal` tx posted; `reversed_total += amt` (`< amount`); no status event written | No |
| `completed` | `reverse_full` | `reversed` | New `reversal` tx posted; `reversed_total == amount` | **Yes** |
| `disputed` | `close_dispute` | `completed` | None (dismissed, withdrawn, or resolved with partial reversal already applied) | No |
| `disputed` | `reverse_partial` | `disputed` | New `reversal` tx posted; `reversed_total += amt` (`< amount`); no status event written | No |
| `disputed` | `reverse_full` | `reversed` | New `reversal` tx posted; `reversed_total == amount` | **Yes** |

Any `(from, cmd)` pair not listed in the table above MUST fail with `invalid-transaction-state` (`CodeInvalidState`) and leave state unchanged. Every transition where `from != to` MUST append a row to `transaction_status_events` (`From`, `To`, `ActorID`, `RequestID`, `OccurredAt`).

### 4.2 Membership Lifecycle (`DOM-003`)

Allowed transitions (`CheckMemberTransition`):
- `pending` -> `active` | `departed`
- `active` -> `suspended` | `departed`
- `suspended` -> `active` | `departed`
- `departed` -> *(terminal; departed members cannot rejoin per DEC-038)*

### 4.3 Dispute Lifecycle (`DOM-018`, DEC-039)

| Current Status | Command (`DisputeCommand`) | Next Status | Meaning |
|---|---|---|---|
| `open` | `start_review` | `under_review` | Reviewer/admin begins review |
| `open` | `withdraw` | `withdrawn` | Opener withdraws before decision (terminal) |
| `open` | `resolve` | `resolved` | Decision posted or dismissed (terminal) |
| `open` | `block` | `posting_pending` | Upheld/partial reversal blocked by `LED-5` |
| `under_review` | `withdraw` | `withdrawn` | Opener withdraws before decision (terminal) |
| `under_review` | `resolve` | `resolved` | Decision posted or dismissed (terminal) |
| `under_review` | `block` | `posting_pending` | Upheld/partial reversal blocked by `LED-5` |
| `posting_pending` | `retry_post` | `resolved` | Reversal posted after limit override or balance recovery (terminal) |

---

## 5. Credit-Limit Capacity, Reservations, and Over-Limit Recovery

### 5.1 Effective Credit Limit (`DOM-007`)

Given network policy default credit limit `def >= 0`, account `a`, and server UTC instant `now` (truncated to milliseconds):

```text
if a.LimitOverride != nil AND (a.LimitOverrideExpires == nil OR now < *a.LimitOverrideExpires):
    EffectiveLimit = *a.LimitOverride
else:
    EffectiveLimit = def
```

**Boundary rule:** The time comparison is strict (`now < expires`). At `now == LimitOverrideExpires`, the override has expired and `def` is in force.

### 5.2 Outgoing Reservations and Incoming Pending Amounts (DEC-035, SA-08)

To preserve **consent before reservation**, unsolicited payment requests MUST NOT freeze the payer's available credit:

- **`ReservedOutgoing(N, A, now)`** — sum of `t.amount` across all rows in `transactions` joined with `accounts pa ON pa.id = t.payer_account_id` satisfying ALL six predicates:
  1. `t.network_id = N`
  2. `t.payer_account_id = A`
  3. `t.status = 'proposed'`
  4. `t.kind = 'trade'`
  5. `t.expires_at > now_ms` (strictly greater; null or equal expiry excluded)
  6. `t.created_by = pa.member_id` (only `pay` proposals created by the payer themselves)
  - Empty set sums to `0`.
- **`PendingIncoming(N, A, now)`** (`awaiting_from_others_minor`) — sum of `amount` where `network_id = N AND payee_account_id = A AND status = 'proposed' AND kind = 'trade' AND expires_at > now_ms`. Displayed separately; MUST NOT increase `Available`.

### 5.3 Proposal Capacity & Abuse Gates (`ProposeTransaction`)

Given authenticated active member `proposer` (who has accepted current network terms, `GOV-009`), active network `N`, direction `d`, positive `amount <= policy.MaxTxAmount`, active counterparty `cp != proposer`, and optional active listing matching counterparty and direction:

1. If `policy.DefaultFlagBlocksPayer == true` AND `payerMember.DefaultFlag == true`: fail with `forbidden`.
2. **Global open-proposal cap:** Count `n_open` live unexpired `proposed` trades created by `proposer` in `N`. If `MaxOpenProposalsPerMember > 0` (default `200`) and `n_open >= MaxOpenProposalsPerMember`: fail with `rate-limited`.
3. **Request-specific pair cap & exposure:** When proposer is the **payee** (`service.ProposerIsPaid` / API `"receive"`):
   - Count `(n_req, sum_req)` of live unexpired `proposed` request trades created by `proposer` with `payer = cp`.
   - If `MaxOpenRequestsPerPair > 0` (default `5`) and `n_req >= MaxOpenRequestsPerPair`: fail with `rate-limited`.
   - Required capacity `need = amount + sum_req`.
   - Otherwise (proposer is payer, `"pay"`): `need = amount`.
4. **Available credit check:**
   ```text
   limit = payer.EffectiveLimit(policy.DefaultCreditLimit, now)
   avail = payer.Balance + limit - ReservedOutgoing(N, payer.ID, now)
   if avail < need:
       display_avail = max(0, avail)
       fail with insufficient-available-credit ("payer has <FormatAmount(display_avail, decimals)> available")
   ```
   *(Note: `BalanceView.Available` returns the signed value `Balance + EffectiveLimit - ReservedOutgoing`, which may be negative after a limit reduction; error messages clamp displayed availability at `0`.)*
5. Set `ExpiresAt = now + policy.ProposalExpiryDays * 24h` (fixed permanently at creation, DEC-037). Insert `proposed` transaction, initial `StatusEvent` (`"" -> "proposed"`), counterparty notification, and `transaction.proposed` audit event in one write unit.

### 5.4 Hard Posting Capacity Check (`checkCapacity`, `LED-5`) and Over-Limit Incoming Recovery

At posting time (inside the serialized write unit of `postTx`), reservations are **NOT** subtracted because the proposal being posted is itself consuming capacity (or is a consented request / reversal / adjustment):

```text
function checkCapacity(net, payer, amount, now):
    if payer.IsSystem:
        return OK                       // DOM-026: system account has no credit limit
    limit = payer.EffectiveLimit(net.Policy.DefaultCreditLimit, now)
    (next, ok) = AddChecked(payer.Balance, -amount)
    if !ok:
        return Error(insufficient-available-credit, "amount overflows balance")
    if next < -limit:
        avail = max(0, payer.Balance + limit)
        return Error(insufficient-available-credit, "payer has " + FormatAmount(avail, decimals) + " available")
    return OK
```

**Over-Limit Incoming Recovery Rule:**
Suppose member A has `Balance = -150`, and an administrator lowers A's credit limit from `200` to `100` (`EffectiveLimit = 100`).
- A is now over-limit (`-150 < -100`). Lowering the limit MUST NOT alter existing balances.
- Any debit against A of `amount >= 1` produces `next = -150 - amount < -100`, so `checkCapacity` refuses with `insufficient-available-credit` (displayed available `0`).
- Any incoming credit to A (where B pays A `amount = 40`) runs `checkCapacity` on **B** (the payer), NOT on A (the payee). A's balance improves from `-150` to `-110`. A still cannot debit (`-110 < -100`). Once incoming credits bring A to `-90`, A can debit up to `10`.

---

## 6. Atomic Two-Leg Settlement Protocol (`postTx`)

### 6.1 Pre-Posting Guards on Trade Acceptance (`AcceptTransaction`)

Inside a single serialized write unit (`Store.Update`, `BEGIN IMMEDIATE`):
1. Resolve live `principal` (network, `ScopeWrite`, membership), reject frozen networks (`network-frozen` / 423), require active membership and verify network terms acceptance (`GOV-009`).
2. Enter durable `idempotent(netID, actor, "tx.accept", key, payload)` (Section 7).
3. Load transaction `t` where caller is a party (foreign or non-party returns indistinguishable `not-found`, `API-017`).
4. Verify `t.Kind == "trade"`; else `invalid-transaction-state`.
5. Verify `t.CreatedBy != caller.MemberID`; else `forbidden` (proposer cannot accept own proposal).
6. Verify `NextTxStatus(t.Status, "accept")` succeeds (`t.Status == "proposed"`); else `invalid-transaction-state`.
7. Verify network is `active`, not suspended and not `AdminRequired`. The earlier freeze check applies even on durable replay.
8. Verify `t.ExpiresAt == nil OR now < *t.ExpiresAt` (strict `<`; at `now == ExpiresAt`, proposal is expired); else `invalid-transaction-state` (`"proposal expired"`).
9. Re-fetch **both** `PayerMemberID` and `PayeeMemberID` live from storage:
   - Both MUST have `Status == "active"`; else `counterparty-not-active`.
   - If `policy.DefaultFlagBlocksPayer && payerMember.DefaultFlag`: fail with `forbidden` (`SVC-03`).
10. Set `t.AcceptedBy = caller.MemberID` and execute `postTx`.

### 6.2 Atomic Posting Sequence (`postTx`)

`postTx` executes the following steps strictly in order inside the caller's active serialized write unit. If ANY step returns an error, the entire write unit MUST roll back with zero persisted mutations (`LED-4`):

1. Read fresh `payer` and `payee` account records by `(net.ID, account_id)`.
2. Check symmetric balance bounds (`A3-03`, applies to system account too):
   - `AddBounded(payer.Balance, -t.Amount)` MUST succeed; else `validation-failed` (`"amount overflows payer balance"`).
   - `AddBounded(payee.Balance, +t.Amount)` MUST succeed; else `validation-failed` (`"amount overflows payee balance"`).
3. Execute `checkCapacity(net, payer, t.Amount, now)` (`LED-5`); else `insufficient-available-credit`.
4. Confirm `next = NextTxStatus(t.Status, "accept")` yields `completed`.
5. Allocate strictly monotonic per-network sequence `seq = NextLedgerSeq(net.ID)` (starts at `1`).
6. **Leg 1 (Debit Payer):**
   - Insert entry `{ID: id(), NetworkID: net.ID, TxID: t.ID, AccountID: payer.ID, Amount: -t.Amount, LedgerSeq: seq, PostedAt: now}`.
   - Because `Amount < 0`, insert immutable `PostingCreditCheck` witness:
     `{EntryID, NetworkID: net.ID, LegacyUnverified: false, CheckedAt: now, PolicyVersion: net.PolicyVersion, BalanceBefore: payer.Balance, IsSystem: payer.IsSystem, LimitOverride: payer.LimitOverride, LimitOverrideUntil: payer.LimitOverrideExpires, EffectiveLimit: payer.EffectiveLimit(net.Policy.DefaultCreditLimit, now)}`.
   - Update cached balance: `AddBalance(net.ID, payer.ID, -t.Amount)`.
7. **Leg 2 (Credit Payee):**
   - Insert entry `{ID: id(), NetworkID: net.ID, TxID: t.ID, AccountID: payee.ID, Amount: +t.Amount, LedgerSeq: seq, PostedAt: now}`.
   - Update cached balance: `AddBalance(net.ID, payee.ID, +t.Amount)`.
8. **Finalize Transaction & History:**
   - Set `t.Status = "completed"`, `t.CompletedAt = &now`, `t.LedgerSeq = seq`.
   - If `t.Kind == "trade"`: fix `t.DisputeDeadlineAt = now + net.Policy.DisputeWindowDays * 24h` and `t.DisputePolicyVersion = net.PolicyVersion` (`DOM-017`, `DAT-051`).
   - Persist `UpdateTransaction(t)` (DB trigger `tx_complete_needs_entries` re-verifies exactly 2 balanced entries matching payer/payee and amount).
   - Append `StatusEvent{From: "proposed", To: "completed", ActorID: actorMember, RequestID: requestID, OccurredAt: now}`.
9. **Caller Finalization (Same Write Unit):**
   - Append notification(s), hash-chained `AuditEvent` (`LED-6`), and durable `IdemRecord` (`LED-4`).
   - Commit the write unit. Only after `COMMIT` succeeds MAY the adapter return a `2xx` response (`API-068`).

### 6.3 Adjustments, Grants, Dual Control, and Departure Settlements

- **Administrative Adjustments (`KindAdjustment`):** Posted against the network's single system account (`AdjustCredit`: system -> member; `AdjustDebit`: member -> system). Mandatory reason (`1..500` chars). Self-adjustment forbidden (`DOM-037`). Break-glass administrators refused (`A3-F02`, `DEC-014`). Subject to `LED-5` when debiting a member. When `DualControlThreshold > 0` and the network has >= 2 active lasting administrators (`SEC-011`, `DEC-013`):
  - Single adjustments `> threshold` OR cumulative adjustments/reversals by the same admin over a rolling 24-hour window exceeding `1 * threshold` MUST fail safe with `approval-required` (HTTP 403) on direct `CreateAdjustment`, or record a `PendingAdjustment` (`7`-day TTL) requiring approval by a distinct administrator whose admin role was granted at least `NewAdminApprovalDelay` (default `24h`) prior.
- **Sign-Up Grants (`KindGrant`):** Default `0` (disabled, DEC-051). When enabled (`> 0`, capped by `MaxSignupGrant`), posts from system account to member account upon becoming `active`. Open-join mode requires explicit audited risk confirmation (`policy.open_grant_risk_confirmed`, `SEC-032`).
- **Departure (`DepartMember`, DEC-049):** Blocked (`409 blocked` with `blockers[]`) if member has an open dispute or is the last active administrator. Open proposals involving the departing member are cancelled. Under `retain` (default), residual balance stays on the closed account. Under `settle-to-zero`, a reasoned `KindAdjustment` zeroes the balance against the system account (subject to dual control if exceeding threshold).

---

## 7. Idempotency Contract (`LED-4`, DEC-066)

Circula implements **two complementary idempotency layers** that independent clients MUST understand:

### 7.1 Durable Service Idempotency Layer (`internal/service/idempotency.go`)

- **Key validation:** Required on all retryable ledger/governance commands; length `1..255` bytes (HTTP edge additionally enforces printable ASCII `0x20..0x7E`, rejecting violations with `400 invalid-header`). Missing key returns `idempotency-key-required` (HTTP 400).
- **Primary key scope:** `(network_id, actor_id, operation, key)`, where `actor_id` is `actor.PersonID` (or `"system"` for system actors) and `operation` is the command verb (e.g., `"tx.propose"`, `"tx.accept"`, `"tx.decline"`, `"tx.cancel"`, `"tx.reverse"`, `"dispute.resolve"`, `"adjustment.create"`).
- **Payload fingerprint:** Lowercase hex `SHA-256(json.Marshal(payload))` (excluding `IdempotencyKey` itself).
- **Audit reference (`IdemRef`):** First 8 bytes (16 lowercase hex chars) of `SHA-256(raw_key)` — non-reversible reference stored in `audit_events.idem_ref`.
- **TTL:** Default `7 days` (`IdempotencyTTL`). Expired records (`expires_at <= now`) are deleted on next reuse of the same key (`DAT-028`) and purged hourly in batches of 1,000 (`DEC-046`).
- **Semantics:**
  - If an unexpired record exists with **equal fingerprint**: return `load(result_ref)` immediately without re-executing `create()`, without writing entries or audit events.
  - If an unexpired record exists with **different fingerprint**: fail with `idempotency-key-reused` (HTTP 422) and zero side effects.
  - If `create()` fails: the entire write unit rolls back; **no idempotency record is saved**, so the key remains reusable (`API-025`, OQ-API-04 as-built choice).

### 7.2 HTTP API Replay Cache (`internal/api/idem.go`)

- In-memory per-process cache (`24h` TTL, max `10,000` global entries, max `1,000` per person) keyed by `person_id + "\x00" + key`.
- Request fingerprint: lowercase hex `SHA-256(METHOD + "\x00" + URL.Path + "\x00" + netID + "\x00" + compactJSON(body))`.
- Concurrent in-flight duplicate returns `409 idempotency-request-in-progress` with `Retry-After: 1`.
- Completed `2xx` replay re-authorizes the caller (`authorizeReplay`), returns identical HTTP status, body, and `Content-Type`/`Location`/`ETag` headers, plus `Idempotent-Replayed: true`.
- **Restart & uncertain-commit semantics:** Because the HTTP replay cache is in-memory, a retry after server restart bypasses the HTTP cache and hits the durable service layer (7-day TTL), which returns the original entity cleanly without duplicating postings (without the `Idempotent-Replayed: true` header; deviation D-04). Clients facing an uncertain network timeout MUST retry with the **exact same `Idempotency-Key` and body**, never generate a fresh key before reconciling via `GET /transactions`.

---

## 7.3 Service acceptance conformance traces

[Acceptance vectors](acceptance-vectors.json) and their [schema](acceptance-vector.schema.json) exercise §§6–7.1 at `3cd1b8867f91a1ccd04c6de137f24cd919dac09b` against the rules in `internal/service/{principal,transactions,idempotency,posting}.go`. The [Python evaluator](conformance/test_acceptance.py) models the observable outcome and commit order. These are service calls without an HTTP cache.

- Reset each scenario to one active network, three distinct active members A, B and C, write scope, accepted terms, zero balances and default limit 120 minor units. At trace time zero start with two existing trade proposals T then U with distinct proposal keys. The [Go service test](../../internal/service/cps_acceptance_test.go) creates proposals with ten-day policy expiry and advances its clock until exactly `expires_ms` milliseconds remain. Each transfers 60 minor units from A to B, with the given proposer and expiry. All names are symbolic references to valid IDs. Set A's effective limit to `limit` after both proposals. Only the trade acceptance commands below contribute to the expected posting list.
- Execute steps in order, including ties at the same millisecond. The first writer commits or rolls back before the next reads. Each command uses the scenario network and operation `tx.accept`. For these requests the fingerprint input is exactly UTF-8 `{"TxID":"<actual ID>"}`, substituting the valid record ID. The `missing` ID has no transaction. The default durable TTL is 604800000 ms and replay does not refresh it.
- Optional guards apply to that call only. `frozen` blocks writes at principal resolution. `inactive-actor` fails active membership. `suspended` pauses network trading. `inactive-counterparty` marks the other member inactive. `payer-blocked` enables the default flag restriction and flags A. `audit-failure` injects an error appending the completion audit event.
- `posted` commits one complete §6.2 unit. `replayed` loads the same transaction without another posting. `rolled-back` denotes the injected fault with zero committed effects. Other outcomes are exact domain error codes. Failure leaves the acceptance key reusable if previously free. `posted` at scenario level lists committed transaction IDs in sequence order. For n committed IDs, expect 2n entries, A and B balances −60n and +60n, and one debit witness, completion event and completion audit event per ID. No other trade may be completed.

---

## 8. Compensating Reversals (`DOM-019`, `DOM-020`, DEC-040, DEC-052)

1. **No Mutation of History:** Original entries are NEVER modified or deleted (`LED-2`). A reversal creates a new transaction with `kind = "reversal"`, `original_tx_id = orig.ID`, `payer_account_id = orig.PayeeAccountID`, `payee_account_id = orig.PayerAccountID`, and mandatory `reason`.
2. **Non-Reversibility of Reversals:** If `orig.Kind == "reversal"`, refusal with `invalid-transaction-state` (`"a reversal cannot be reversed"`).
3. **Eligible Original Statuses:**
   - Administrative direct reversal (`ReverseTransaction`): `orig.Status` MUST be `completed` (DEC-052); `disputed` transactions can only be reversed through dispute resolution. Administrator MUST NOT be a party (`DOM-037`) and MUST NOT act under break-glass (`A3-F02`).
   - Dispute resolution reversal (`ResolveDispute` / `RetryDisputePosting`): `orig.Status` is `disputed`.
4. **Cumulative Partial Reversal Cap (DEC-040):**
   - Multiple partial reversals may reference the same original transaction.
   - Let `remaining = orig.Amount - orig.ReversedTotal`.
   - Reversal `amount` MUST satisfy `1 <= amount <= remaining` (on admin API, `0` defaults to `remaining`).
   - Database enforces `CHECK (reversed_total >= 0 AND reversed_total <= amount)`.
   - After posting `rev`, `orig.ReversedTotal` increases by `amount`. If `orig.ReversedTotal == orig.Amount`, `orig.Status` transitions via `reverse_full` to terminal `reversed`; otherwise `reverse_partial` preserves `completed` or `disputed`.
5. **LED-5 on Reversals (`DOM-021`, DEC-039):**
   - Reversals debit `orig.PayeeAccountID` and are strictly subject to `checkCapacity` (`LED-5`).
   - Direct admin reversal refused by `LED-5` fails with `insufficient-available-credit` and rolls back cleanly.
   - Upheld or partially upheld dispute reversal refused by `LED-5` transitions the dispute to `posting_pending` (leaving the trade `disputed`, writing no entries, auditing `dispute.posting_pending`). An administrator resolves the block via a time-limited, reasoned `SetCreditLimit` override (or waiting for incoming credit recovery), followed by `RetryDisputePosting`.

---

## 9. Balance Reconciliation and Read-Only Verification

### 9.1 Read-Only Verification (`VerifyLedger`, `integrity.CheckLedger`)

Ledger verification MUST execute inside a single consistent read-only snapshot (`PRAGMA query_only=ON`, DEC-031, DEC-032) and MUST leave the database byte-for-byte unchanged. Recording a run (`RecordConsistencyRun` / `VerifyAndRecordLedger`) is a separate short write unit.

`CheckLedger(tx, netID, options)` runs six mandatory checks and accumulates human-readable findings (`OK == (len(Findings) == 0)`):

1. **Cached vs. Summed Balance (`LED-3` — `BalanceMismatches`):** For every account in `netID`, assert `account.balance == COALESCE(SUM(entries.amount), 0)`.
2. **Per-Transaction Entry Conservation (`LED-1`, `DAT-007` — `TxProblems`):**
   - For every transaction with `status IN ('completed', 'disputed', 'reversed')`: assert `COUNT(entries) == 2` AND `SUM(entries.amount) == 0`.
   - For every transaction with `status IN ('proposed', 'declined', 'cancelled', 'expired')`: assert `COUNT(entries) == 0`.
3. **Network Zero-Sum Totals (`LED-1`, `DAT-009` — `Totals`):** Using overflow-safe `sumSaturating`, assert `SUM(accounts.balance) == 0` AND `SUM(entries.amount) == 0` across all accounts (including the system account).
4. **Reversal Accounting Consistency (`DOM-020` — `ReversalMismatches`):** For every non-reversal transaction `o`, assert `o.reversed_total == COALESCE(SUM(r.amount), 0)` over all completed reversals `r` referencing `o.id`.
5. **Historical Credit-Limit Compliance (`LED-5` — `checkHistoricalLimits`, migration `0024`):**
   - Stream all entries per account in ledger order, reconstructing running `BigInt` balance `balance` -> `next = balance + entry.Amount`.
   - Non-debit entries (`Amount >= 0`): MUST have no attached `PostingCreditCheck` witness or legacy marker.
   - Legacy debit entries explicitly marked `legacy_unverified = 1` at migration `0024`: counted in `HistoricalLimitCoverage.LegacyUnverifiedDebits` (sets `Status = "partial"`, NOT a finding; current limits NEVER retroactively reinterpret legacy debits).
   - Forward debit entries (`Amount < 0`, `legacy_unverified = 0`): MUST have an immutable witness matching `(EntryID, NetworkID, CheckedAt.UnixMilli() == entry.PostedAt.UnixMilli(), IsSystem == account.IsSystem)`, referenced policy version MUST exist, recomputed `EffectiveLimit(policy.DefaultCreditLimit, CheckedAt)` MUST be `>= 0` and equal `witness.EffectiveLimit`, reconstructed `balance` MUST fit `int64` and equal `witness.BalanceBefore`, and for non-system accounts `next >= -EffectiveLimit`.
6. **Audit Hash Chain & Head Integrity (`LED-6`, `DAT-030`, `SA-09` — `checkAudit`):** Full specification in [`CPS-013-audit-integrity.md`](CPS-013-audit-integrity.md).

### 9.2 Point-in-Time Historical Balance (`BalanceAt`, `API-083`)

- By sequence (`BalanceAt(netID, seq)`): sums account entries with `ledger_seq <= seq` (or all entries if `seq <= 0`).
- By timestamp (`GET /api/v1/accounts/me?at=<RFC3339>`): normalizes `at` to UTC millisecond `as_of` (rejecting date-only, sub-millisecond, or future instants with `400 invalid-query`), sums entries with `posted_at <= as_of` inside one fixed read snapshot, and returns ONLY `as_of`, `balance_minor`, `direction`, `decimals`, snapshot high-water `ledger_seq`, and `has_postings_by_as_of`. MUST NOT project current credit limits, reservations, or availability onto historical timestamps.

### 9.3 Worked Numerical Examples (Decimals = 2; `100` minor units = `1.00`)

1. **Standard Trade & Capacity Boundary:**
   - Initial: `A.balance = 0`, `B.balance = 0`, `System.balance = 0`, `A.limit = 10000` (`100.00`). Sum = `0`.
   - A proposes `pay` `6000` to B -> `A.ReservedOutgoing = 6000`, `A.Available = 0 + 10000 - 6000 = 4000`.
   - B accepts -> `postTx` checks `0 - 6000 = -6000 >= -10000` (OK). Entries: `A: -6000`, `B: +6000` (`ledger_seq = 1`). Balances: `A = -6000`, `B = +6000`, `System = 0`. Sum = `0`.
   - A tries to pay B `4001` -> `-6000 - 4001 = -10001 < -10000` -> refused (`insufficient-available-credit`, available `"40.00"`).
2. **Limit Reduction & Over-Limit Incoming Recovery:**
   - Admin lowers A's limit override to `3000`. `A.balance` stays `-6000` (`Available = -6000 + 3000 - 0 = -3000`, displayed available on debit refusal `"0.00"`).
   - A attempts to pay B `1` -> refused (`-6001 < -3000`).
   - B proposes `pay` `2500` to A and A accepts -> `checkCapacity` checks B (`6000 - 2500 = 3500 >= -B.limit`, OK). Balances become `A = -3500`, `B = +3500`. A improved but is still over-limit (`-3500 < -3000`), so A still cannot debit.
   - B pays A another `1000` -> `A = -2500`, `B = +2500`. A may now debit up to `500`.
3. **Cumulative Partial + Full Reversal:**
   - Original completed trade `T1`: `Payer = A`, `Payee = B`, `Amount = 6000`, `ReversedTotal = 0`.
   - Admin posts partial reversal `R1` (`Amount = 2000`, `OriginalTxID = T1`): debits B `-2000`, credits A `+2000`. `T1.ReversedTotal = 2000`, `T1.Status` stays `completed`.
   - Admin posts remaining reversal `R2` (`Amount = 4000`, `OriginalTxID = T1`): debits B `-4000`, credits A `+4000`. `T1.ReversedTotal = 6000`, `T1.Status` becomes terminal `reversed`.
   - Attempt to reverse `T1` by `1` or reverse `R1` -> refused (`invalid-transaction-state`).

---

## 10. Normative Status Classification, Known Conflicts, and Open Directions

### 10.1 Known Spec-vs-Code Nuances & Deviations (Recorded, Not Silently Altered)

1. **Direction Enum Translation:** Service layer uses `ProposerPays = "pay"` / `ProposerIsPaid = "request"` (`internal/service/transactions.go`); HTTP API uses `"pay"` / `"receive"` (`internal/api/h_tx.go`, `dto.go`).
2. **Proposal Arithmetic Overflow Check:** `postTx` enforces `AddBounded` (`±2^62`) and `AddChecked`; `ProposeTransaction` computes `avail := balance + limit - reserved` and `need += sum` using unchecked `int64` arithmetic (safe within `MaxBalance = 2^62` and `MaxPolicyAmount = 2^50` in normal operation; independent verifiers should guard overflow explicitly). Revision `3024b47` supersedes this historical finding. Both balance views and proposals check the signed availability calculation. An unrepresentable projection fails with an internal error. If the required same-pair exposure exceeds signed 64-bit range, no representable availability covers it and the proposal fails with insufficient credit.
3. **Dual-Layer Idempotency Restart Behavior (DEC-066 / D-04):** HTTP replay cache (`Idempotent-Replayed: true`) is 24h in-memory; post-restart retries fall through to the 7-day SQLite service idempotency record without the replay header.
4. **Startup Verification Freeze Scope (DEC-076):** Runtime verification failure freezes only the affected network (`423 network-frozen`), whereas startup verification refuses to start the whole instance if any network fails.

### 10.2 Approved 2026-12-16 Owner Directions (Not Yet Built or Partly Built — `docs/DECISIONS.md` Section 6)

The following owner directions are recorded for future protocol revisions and MUST NOT be treated as active v1.0 ledger rules until implemented and qualified:

- **Membership (recorded, not yet built):** Initial negative-balance allowance `0.5 × reference trade`; `30`-day probation; optional guarantees disabled by default.
- **GOV-021 (partly built):** Hybrid community administrator recovery with authenticated independent approval; 48-hour objection period (`AdminRecoveryObjectionWindow`, built); 14-day temporary administrator appointment (`AdminRecoveryTermLength`, built).
- **Reviewer independence (partly built):** 72-hour credential recovery cooldown (`CredentialRecoveryCooldown`, built) + resetter conflict block (`AUD4-F02`, built); optional community-elected reviewers and two independent reviewers for high-impact disputes (not yet built).
- **Verbatim Open Semantics (`docs/DECISIONS.md` Section 6, lines 909–917):**
  1. *Hybrid recovery: what "hybrid" covers, and what the authenticated independent approval consists of.*
  2. *Objection period: who may object during the 48-hour period.*
  3. *Temporary administrator: whether a temporary administrator (14-day appointment) may appoint permanent administrators.*
  4. *High-impact dispute threshold: what makes a dispute high-impact, so that two independent reviewers are required.*
  5. *Retention data classes: which data classes take 30, 90 and 365 days.*

### 10.3 Experimental / Unadopted Proposals (Excluded from Normative Ledger)

- PR #163 adaptive incentive controller (`internal/econ/controller.go`), reward arithmetic (`internal/econ/reward.go`), budget model (`internal/econ/budget.go`), and 2026-12-16 activity weighting scorer (`internal/econ/activity.go`) are **pure, unwired modules**. None of them post ledger entries, alter credit limits, or define approved numeric weights.
