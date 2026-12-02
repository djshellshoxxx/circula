# Independent unique-service-delta acceptance review

Reviewed against main `91905df494392680d8737fd53cf6c31423bc56c3` and exact prepared tree `25a2e8b99a24ca4903400ada9d93dd288edf1d33`. Scope: the five requested service paths, their existing transaction/authorization dependencies, API-026/027/API-059 and membership-revision regressions. This is source inspection, not reviewer-executed Go tests, whole-branch completion or integration authority.

**One actionable compatibility blocker remains.** The atomic-write design otherwise preserves the inspected transaction, authorization and tenant boundaries.

## Blocker: unchanged self-departure revision rejects an effective-role principal

`DepartMember` initializes the voluntary target from `p.member`. `s.open` obtained that principal through `openAny`, which calls `applyBreakGlassRoles` and appends live temporary roles to the principal's member copy. The new `checkMemberRevision(target, ExpectedRevision)` therefore hashes effective roles for voluntary self-departure.

Conversely, `GetMember` reads and returns a separate `tx.GetMember` record, and `AdminGetMember` does the same. These detail-read records contain persisted role assignments, not the principal's temporary-role overlay. `MemberRevision` includes all role values. Consequently, an ordinary active member with a live temporary administrator grant can read their current stored membership, send that exact unchanged ETag to the supported self-`remove` alias, and receive `ErrMemberChanged`/HTTP 412 solely because the write compares an overlaid principal to a persisted snapshot. Reading again cannot resolve the mismatch while the grant remains live. A wildcard avoids the revision comparison and masks the defect.

This is a source-confirmed comparison mismatch; runtime reproduction has not been executed by this reviewer. It is not a request to change break-glass policy. Compare the conditional self-removal revision against the **persisted membership snapshot inside the same write transaction**, while preserving the effective principal used for authorization and the existing departure/governance guards. Do not add an external read/transaction or discard the precondition.

Required bounded regression: use an active ordinary member with a live temporary administrator grant, preserve **two persistent active administrators** so the pre-existing last-administrator guard does not obscure this case, read the self membership after the grant, then post the ordinary self-removal alias with its explicit current ETag and normal idempotency/auth headers. Demonstrate the false precondition failure before the correction and normal departure/replay after it. Retain existing stale-revision, wildcard, tenant, last-admin and administrator-other-member reason coverage. No owner-policy decision is needed to make snapshot identity consistent.

## Inspected invariants and existing coverage

- Approve/deny, suspend/reinstate and removal compare the loaded revision inside `s.update`, before any status/audit/grant/settlement mutation. `SQLite.Update` uses one `BEGIN IMMEDIATE` transaction, and the repository contract rolls back the whole unit on error. Returned memberships are reread within that write unit; no split post-write read was introduced.
- Authorization and network-scoped lookups precede revision comparison. The new admin read uses current read scope and administrator checks; write methods keep current write scope/admin/self/lasting-access rules. Every target lookup uses both network and member ID. Foreign IDs do not become unscoped lookups.
- `DecideJoinRequest`, `SuspendMember` and `RestoreMember` preserve existing unconditional signatures by passing an empty expected revision. `DepartInput.ExpectedRevision` is excluded from JSON. The identifier HTTP fixture intentionally supplies `If-Match: *` so it still reaches identifier validation; it is not version-conflict evidence.
- `MemberRevision` clones/sorts roles and hashes a JSON-delimited, network/member-bound snapshot, avoiding ambiguous concatenation or mutation of the input role slice. Persistent membership roles are loaded in deterministic role order. The issue above is the selection of the self-departure snapshot, not the hash encoding.
- Existing HTTP regressions cover all five missing headers, stale/weak/list ETags, exactly-once action replay, explicit versus wildcard intervening default-flag edits, and intervening status changes before write. Those are real service/SQLite interleavings, not merely mocked return values. They do not cover a current persisted read versus an effective-role principal. Direct service coverage of the new conditional entry points and new admin-read authorization matrix could be strengthened independently; no additional source flaw was established there.

## Exact inspected blobs

| Path | Prepared Git blob |
| --- | --- |
| `internal/service/member_revision.go` | `54c54dfd410f1f4feab76f0520bf8408defced54` |
| `internal/service/join.go` | `55fd8bcca38989c5c1f50d832696e18e02f7ae34` |
| `internal/service/membership.go` | `80e910f652ce8009fd92f2a5978bdbee39b5b001` |
| `internal/service/departure.go` | `abc8cc3020965528e6a112222625d2313b5bdbba` |
| `internal/service/identifier_http_test.go` | `609d90fb57527f36b5991803e172f0eba90765d2` |

Each native worktree blob hash was independently matched to prepared tree `25a2e8b9`. The service runtime is root-owned; no full-service race success is inferred from partial events or a later relocation compile failure. Product/source authority, current remote/coordinator liveness, hosted gates, actual-main qualification and the active Windows-local successor remain separate. No product, Git ref/config or other worker's file was changed; only this review note was written.

## Isolated regression and proposed repair follow-up

Reviewed the new `TestConditionalSelfRemovalWithTemporaryRecoveryRole` at API test blob `0025d0152b2440f3e560329572bcf912aee78441`, while departure source remains the uncorrected blob `abc8cc3020965528e6a112222625d2313b5bdbba`. **Fixture and proposed repair plan approved for bounded red/green qualification; the blocker is not yet closed.**

The fixture creates the existing ordinary Alice/Bob memberships, grants Bob a persistent administrator role in addition to the founder, and grants Alice only the supported temporary administrator authority. `GrantBreakGlassAdmin` itself refuses an already-persisted administrator; the successful grant plus `GetNetworkAccess.CanAdmin` assertion therefore establishes the intended persisted/effective-role distinction. The injected clock is not advanced through the minute-long grant. System authority is used only for supported fixture setup. The actual read/removal/replay use Alice's ordinary API token and routing, a nonempty explicit read ETag, genuinely absent request body, and a single explicit idempotency key. Assertions require a departed response, identical replay body, the replay marker and a single action-audit increment. No request validation or authorization check is bypassed. Keeping two persistent active administrators isolates this revision failure from the existing last-administrator guard.

The proposed repair keeps `target` and `p.member` unchanged for every existing authorization, departure guard, role cleanup, settlement and audit operation. It obtains a separate persisted `revisionTarget` with `tx.GetMember(netID, target.ID)` **only for conditional voluntary/self removal**, then compares that record with the expected revision inside the existing write transaction. Administrator removal already uses a persisted target; empty-revision legacy commands gain no read or behavior change. Lookup failure must return normally without mutation. This addresses the identified snapshot mismatch without changing temporary-role policy or weakening atomicity/tenant scope.

The root must still capture a genuine pre-fix API assertion failure (expected 200 versus actual false 412), apply the repair, and qualify the actual corrected source. Compilation/resource/session failures are not functional red evidence. No runtime pass or source-blocker closure is inferred from this test/plan review. Optional replay-ETag equality in this new test would strengthen its local assertion; the existing broader replay cases already check that property, so its omission does not block the targeted regression.

## Final runtime-capacity boundary and preserved continuation

Read the preserved original logs and `execution-limits.json`. The first full-service attempt contains build failures from exhausted `/tmp` capacity and a package build-failure outcome (native exit receipt 1), with **no named test events**. The relocated service log contains only compiler-killed build records; its final native exit is unavailable following executor key/transport loss. The targeted API regression log contains dependency-download messages only, with **no runtime events or final exit receipt**. Neither an assertion-level functional red nor a complete service/API pass was established. No further heavy retry is justified in this environment during this checkpoint.

The final regression-only patch is one API-test path, 38 insertions, SHA-256 `1e956cc13af07016b7ee80bc1548d41051562cf0e729729b208c44aa131b85b0`, independently matched to the preserved patch. API test blob remains `0025d0152b2440f3e560329572bcf912aee78441`; production departure blob remains the **uncorrected** `abc8cc3020965528e6a112222625d2313b5bdbba`. The proposed same-transaction snapshot repair has not been applied. Preserve this incomplete source finding, approved fixture/plan and failed-capacity diagnostics for a fresh sufficiently provisioned execution. Retain global/source ownership serialization and the Windows-local successor; no remote publication, branch completion or authority transfer follows from this local review.
