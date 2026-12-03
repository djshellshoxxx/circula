# 10 Governance and Network Operations

Status: Draft v0.1 · Owner/role: Product architect (legal items pending counsel review) · Last updated: 2026-10-24 · Scope: rules a network administrator can configure, how changes are announced and recorded, membership lifecycle, administrator succession, disputes, challenges and appeals, negative-balance recovery, suspension, closure, data export, and the platform operator's commitments for the MVP · Dependencies: [00](00-conventions.md) (glossary, LED invariants, configurable policy defaults), [03](03-domain-model.md), [06](06-data-ledger-audit.md), [07](07-api-contract.md), [09](09-security-privacy.md), [11](11-deployment-operations.md), [12](12-quality-test-plan.md), [13](13-assumptions-risks-decisions.md) · Open questions: section 10

Normative terms follow [00 section 1](00-conventions.md#1-normative-terms). Glossary terms (Network, Member, Account, Balance, Credit limit, Transaction, Posting, Adjustment, Reversal, Dispute, Audit event, System account) have the meanings in [00 section 3](00-conventions.md#3-glossary-authoritative) and are not redefined here.

This document separates two things. **Software enforcement** is behaviour the product guarantees by code and tests. **Governance policy** is behaviour the network agrees to through its rules, which the software records but cannot fully enforce, for example whether a described good was actually delivered. Each rule in this document is labelled with one of three classes:

- **Platform invariant**: not configurable; enforced by software (LED-1..LED-7 and the requirements that implement them).
- **Configurable policy**: set by the network administrator within bounds; enforced by software once set; recorded as a policy change.
- **Governance practice**: a rule the network agrees to and the software supports with records and workflow, but cannot decide on the merits.

The product does not decide whether credits have value, whether members will accept them, or whether any network's rules are lawful. These are outside this document and are listed for counsel in [13](13-assumptions-risks-decisions.md).

---





## Historical implementation snapshot (not a current release attestation)

This table records a historical audit snapshot at `925f637` on `claude/circula-build`; it is not re-derived for the current checkpoint and must not be read as current implementation status or a release approval. Current checkpoint status and remaining gates are tracked in [RESUME-2026-10-24](../audit/RESUME-2026-10-24.md). **built**, **partial**, **not built**, and **deferred** below retain the meanings assigned in that historical snapshot. Detailed historical paths and test names are in [TRACEABILITY.md](../TRACEABILITY.md); owner decisions remain in [DECISIONS.md](../DECISIONS.md). No release gate is claimed here.

Summary (recounted 2026-12-03): built 23, not built 1, partial 3.

| ID | Priority | Status | Note |
|---|---|---|---|
| GOV-001 | P0 | partial | Status refresh 2026-12-03: A proposal keeps its stored expiry after a policy change (`TestPolicyChanges`), acceptance rechecks the then-current limit (`TestAcceptRechecksLimit`), and dispute timelines are bound to the policy version in force at opening (`TestDisputeTimelinesFixedAtOpen`, `TestDisputeTimelinesSurviveEqualOrReversedPolicyClocks`, migration 0019). Remaining: the last criterion (each creation-time or action-time policy names its rule and has a regression test) is not inventoried for every policy, and no test named for it shows posted terms unchanged after a later policy change |
| GOV-002 | P0 | built | Changes audited with before and after; member-visible change log at /n/{slug}/policy and GET /network/policy-log |
| GOV-003 | P0 | built | Adverse changes wait 14 days by default (notice_days up to 90); a shorter notice needs a reason shown in the change log; members get an inbox notice; a scheduled change can be cancelled |
| GOV-004 | P0 | built | Decimals locked from network creation, also before the first transaction and for changes scheduled with notice; regression and concurrency tests |
| GOV-005 | P1 | built | Bounds with boundary tests |
| GOV-006 | P1 | built | Status refresh 2026-12-03: Unilateral administrator change with notice (GOV-003, `TestPolicyNoticePeriod`), recording (GOV-002) and the refusal of a non-administrator (`TestPolicyChanges`) were already built. The member objection right is now built: `TestPolicyObjectionRecordedAndNeverBlocks`, `TestPolicyObjectionRefusals`, `TestPolicyObjectionRefusedForWithdrawnChange`, `TestPolicyObjectionExportAndErasure` (service), `TestPolicyObjectionStore` (migration 0029), `TestPolicyObjectionAPI`, `TestPolicyObjectionPages`. The administrator policy page states the decision method (asserted in `TestPolicyObjectionPages`; the wording is a UX review item for [08](08-ux-accessibility.md)). An objection is recorded, shown to administrators with a count, audited and never blocks the change |
| GOV-007 | P0 | built | Corrective actions are transactions; property tests |
| GOV-008 | P0 | built | Invite, approval, open modes; audit per decision |
| GOV-009 | P0 | built | Append-only terms versions; acceptance recorded at join and re-required before proposing or accepting a trade after an update; reading and leaving stay open |
| GOV-010 | P0 | built | Blockers, retain and settle rules built; counterparties of cancelled proposals are notified; the leave page offers the CSV/JSON self-export before the leave form, also when blocked (test) |
| GOV-011 | P0 | built | Status refresh 2026-12-03: Removal needs a reason from the documented list (`TestRemovalReasonsAreTheDocumentedList`, `TestRemovalWithoutListedReasonRefused`), notifies the member and writes an audit event (`TestRemovalNoticeAndAudit`), and is refused for a conflicted administrator (`TestRemovalByConflictedAdminRefused`); the member can challenge it to a non-involved decider (`TestChallengeRemovalAndLimit`, GOV-016); freeze and cancellation follow GOV-010 |
| GOV-012 | P1 | built | Optional inactivity rule (policy inactivity_days): flags, notifies, lists for administrators; never removes |
| GOV-013 | P0 | built | Window and party rule; dispute keeps entries unchanged |
| GOV-014 | P0 | built | Statement and decision with reasons; response deadline and 14-day decision target shown to parties; a missed deadline decides nothing and reviewers are reminded once |
| GOV-015 | P0 | built | Reversal and adjustment are new transactions; originals unchanged |
| GOV-016 | P0 | built | Challenges to removal, credit-limit and listing decisions (non-involved decider, reasons, audit, notice); dispute appeal is the one re-review with its own period; objections to announced policy changes are recorded, shown to administrators and audited, and never block the change (GOV-006, `TestPolicyObjectionAPI`) |
| GOV-017 | P1 | built | No dispute upload route; Inspection targets: `internal/api/routes.go`, `internal/web/web.go`, `internal/web/h_disputes.go` and dispute input types; absence of an upload capability is not established by a dedicated test. No execution result is implied |
| GOV-018 | P0 | partial | Status refresh 2026-12-03: trades continue within limits (`TestAcceptRechecksLimit`, `TestLimitReductionDoesNotPost`). A write-off is a dedicated adjustment request (`Service.WriteOff`, migration 0028, SEC-011 D14): with two or more administrators it always needs a second one, also with the threshold off (`TestWriteOffNeedsSecondAdministratorAlways`); refused without a reason, for a member not in debt or above the debt, and re-checked at approval (`TestWriteOffRefusals`, `TestWriteOffRevalidatedAtApproval`); with one administrator it posts alone and the audit event and the member's change log say so (`TestWriteOffSingleAdministratorVisibleInChangeLog`); member notice, API (`TestWriteOffAPI`) and web form (`TestWriteOffWebForm`). Remaining: the departure settle-to-zero of a negative balance (DOM-024) still posts without a second administrator below the threshold (addenda/SEC-011.md Gaps); a departed member's residual debt cannot be written off (the target must be active or suspended); counsel review of write-offs (RSK-010) is open |
| GOV-019 | P0 | built | Limit reduction posts nothing; increases refused |
| GOV-020 | P0 | built | Last-admin guard; a network with no active administrator is read-only (administrator required) and visible to members |
| GOV-021 | P0 | not built | Platform-assisted recovery not built |
| GOV-022 | P0 | built | Member, network and full exports built; reconciliation summary in manifest. Scope amended by the owner on 2026-12-03: moving to another deployment is by instance backup and restore (`TestQA028BackupUnderLoadAndRestore` restores into a clean instance and verifies the ledger); a per-network import of the full export is deferred to before a hosted launch or any public no-lock-in claim (DEC-061) |
| GOV-023 | P0 | built | Administrator suspension overlay: postings, acceptances and joins refused; reads and exports kept; members notified; audited |
| GOV-024 | P0 | built | Operator command with mandatory category; administrators notified; audit visible to the network |
| GOV-025 | P0 | built | Closing date with 30-day minimum notice, freeze at the date, proposals cancelled, 90-day read and export period, final export checksum, erasure through AnonymiseMember afterwards |
| GOV-026 | P1 | partial | Status refresh 2026-12-03: Terms, privacy information, operator access policy, suspension categories and incident notification practice exist in docs/platform, each with a Version and Date line that `scripts/check-hygiene.sh` enforces in CI; all are drafts for counsel review and not in force (RSK-027). Remaining: counsel review, publication with a launch date, and a test that a material change is announced to network administrators in advance (none located) |
| GOV-027 | P1 | built | Status refresh 2026-12-03: The support boundary is documented in 11 (GOV-027 paragraph after OPS-031) and linked from the administrator overview to `/help#support-boundaries`, which states it (`TestAdminHomeLinksToSupportBoundaries`, `TestHelpDocumentsSupportBoundaries`). Access to network data stays governed by SEC-013 break-glass, which is partial; licence, support commitments and approved contact channels (SEC-031) are separate decisions |

## 1. Roles and responsibilities

| Role | Governance responsibility | Limits |
|---|---|---|
| Network administrator | Sets configurable policies, approves members (per join mode), appoints dispute reviewers, initiates adjustments and write-offs, publishes notices | Cannot change a posted transaction; cannot approve own value-moving action (SEC-010); subject to dual control (SEC-011) |
| Dispute reviewer | Decides disputes in its network | Cannot decide a case where it is a party or conflicted; cannot change policy |
| Member | Proposes, accepts and declines trades; raises disputes and challenges; exports own data | Cannot change network rules |
| Platform operator | Runs the software, publishes platform policy and notices, handles support and incidents | Does not decide network disputes or rules except to enforce platform suspension (section 9); no routine data access (SEC-013) |

## 2. Configurable network policies

Each policy below has a class, a default, and a change rule. The default for each value that is a recommendation rather than a settled decision refers to the DEC entry in [13](13-assumptions-risks-decisions.md).

| Policy | Class | Default | Change rule |
|---|---|---|---|
| Default credit limit for new members | Configurable | 0 (per [00 section 5](00-conventions.md#5-configurable-network-policies-defaults)) | Prospective only (GOV-001) |
| Per-member credit limit override | Configurable | None | Prospective; notice required (GOV-003) |
| Maximum transaction amount | Configurable | Set by administrator; no network-wide default | Prospective |
| Proposal expiry | Configurable | 7 days | Prospective; applies to proposals created after change |
| Decimals (minor-unit scale) | Configurable at creation | 2 | Initial scale and monetary settings are committed atomically at network creation; decimals are locked for the network's lifetime (GOV-004) |
| Member directory visibility | Configurable | Members-only | Prospective; notice required |
| Join mode | Configurable | Invite | Prospective; see section 4 |
| Dispute window | Configurable | 30 days after completion | Prospective; shortening requires notice (GOV-003) |
| Departure rule | Configurable | See section 4 and DEC-010 | Prospective; notice required |
| Sign-up grant | Configurable | 0 (DEC-011) | Prospective; approval rules in SEC-032 |
| Dispute timelines | Configurable within bounds | DEC-012 | Prospective |
| Adjustment approval threshold | Configurable | DEC-013 | Prospective; itself a value-related change requiring dual control |

**GOV-001** · P0 · Prospective, policy-specific effect
- Requirement: A policy change MUST use the effective-time rule defined for that policy; this requirement does not impose a blanket snapshot of every policy at proposal creation or acceptance. A proposal's expiry MUST be fixed from the policy in force when the proposal is created, per [DEC-037](../DECISIONS.md#dec-037--proposal-expiry-fixed-when-the-proposal-is-created). At acceptance, the product MUST recheck current authorization, membership/lifecycle restrictions, and posting capacity under the rules then in force. Once posted, transaction terms and ledger entries MUST NOT be rewritten by later policy changes; statuses and decisions may advance only through their defined workflows.
- Rationale: Network rules evolve prospectively, while the proposal's stated deadline and the meaning of a posted ledger entry must remain stable.
- Acceptance criteria:
  - A proposal created before a proposal-expiry change retains its stored expiry (test; DEC-037).
  - Acceptance after a member is suspended or a relevant authorization changes is refused according to the then-current lifecycle and authorization rules (test).
  - Acceptance rechecks the then-current available posting capacity; it does not rely on capacity observed when the proposal was created (test).
  - Changing a policy after posting does not rewrite the posted transaction terms or ledger entries (test).
  - Each policy with creation-time or action-time semantics identifies that rule in its own requirement and has a regression test; recording a policy version is metadata and does not imply a blanket policy snapshot.
- Implementation note (2026-11-18, audit AUD4-F03): dispute timelines (section 2, "Prospective") are read from the policy version in force when the dispute was opened, through the exact-version repository read `GetPolicyVersion`; `OpenDispute` binds the version atomically using `PolicyInForceAt` at opening. A later change to `response_period_days` or `re_review_window_days`, shorter or longer, applies only to disputes opened after it takes effect; the rule is stated in FR-076 and FR-078. Tests: `TestDisputeTimelinesFixedAtOpen`, `TestDisputeTimelineChangesApplyToLaterDisputes`, `TestScheduledDisputeTimelineChangeWaitsForItsDate`, `TestDisputePageReReviewDeadlineFixedAtOpen`, `TestPolicyInForceAtReadsLegacyVersionsWithDefaults` and the `PolicyInForceAt` repository contract. The durable binding is enforced by migration `0019_dispute_policy_binding.sql` and `TestDisputeTimelinesSurviveEqualOrReversedPolicyClocks`. Legacy disputes retain their pre-upgrade timestamp interpretation; ambiguous pre-upgrade clock history cannot prove the originally observed version and needs operator evidence review (see the AUD4-F03 audit record).

**GOV-002** · P0 · Recording policy changes
- Requirement: Every policy change MUST be recorded as an audit event (SEC-012) with the actor, the previous and new value, the effective time and an optional reason, and MUST be shown to members in a readable change log within the network.
- Rationale: Members must be able to see what rules applied when (T-16).
- Acceptance criteria:
  - Changing each configurable policy in section 2 produces exactly one audit event with before and after values (test).
  - The change log lists the change and its effective time for members (test).
  - A policy change that fails validation produces no audit event and no value change (test).

**GOV-003** · P0 · Notice before adverse changes
- Requirement: Changes that reduce a member's available credit, shorten a dispute window, change the departure rule, change directory visibility to a less restrictive setting, or change the join mode to a more open setting MUST be announced to affected members before they take effect. The minimum notice period is set by DEC-025 (recommended default: 14 days). An administrator MAY set a shorter period only with a recorded reason, which MUST be shown in the change log.
- Rationale: Surprise changes to credit positions harm members and undermine trust.
- Acceptance criteria:
  - An adverse change with a notice period of 13 days is refused under a 14-day rule (test).
  - Affected members receive a notice when the change is announced (test).
  - A shortened notice requires a reason and appears in the change log (test).

**GOV-004** · P0 · Decimal scale lock
- Requirement: Network creation MUST atomically persist the initial minor-unit scale (decimals) and all initial monetary policy and account settings. Completion of network creation permanently locks decimals for that network in the MVP. Any later persisted monetary amount or transaction proposal in any status is denominated using that immutable scale and likewise implies the network is locked; this includes listing prices created after network creation. No network may change decimals after creation, and no role may perform an in-place scale conversion. Existing networks with persisted monetary configuration MUST be treated as locked. Network creation MUST serialize scale selection and persistence of all initial monetary settings as one atomic operation so no value can be committed under an ambiguous scale. No separate lock marker or migration is required by this specification.
- Rationale: Changing scale reinterprets stored integer amounts and can change the meaning of balances, proposals, limits, account values, or prices (LED-7). Persisting the scale and its monetary settings atomically makes the unit unambiguous from the network's first committed state.
- Acceptance criteria:
  - Creating a network with its initial scale and monetary settings persists them atomically; a failed creation leaves no partial network or monetary values (test).
  - Every successfully created network refuses a subsequent decimals change, including before its first transaction (test).
  - A network that already has persisted monetary configuration is treated as locked, regardless of whether any transaction has completed; proposals in proposed, completed, declined, cancelled, expired, disputed, or reversed state do not unlock it (regression test).
  - Concurrent network creation and monetary-setting persistence cannot commit any amount without its scale (concurrency test).
- Current checkpoint gap (2026-10-24): the historical implementation note describes locking only after the first completed transaction. The atomic creation boundary and permanent lock above are required corrections, not verified as implemented; regression and concurrency tests are required before marking GOV-004 built.
- Implementation note (2026-11-04, audit A1-02/A1-11): `UpdatePolicy` refuses every decimals change after creation, at once or with notice. Tests: `TestDecimalsFixedFromCreation`, `TestDecimalsLockedWhateverIsStored`, `TestNetworkCreationStoresScaleAtomically`, `TestDecimalsLockUnderConcurrentWrites`, `TestScheduledDecimalChangeCannotReinterpretPostings`, `TestPolicyChanges`. Residual: a scale change that an earlier build already stored with a future effective time is not neutralised when it comes into force.

**GOV-005** · P1 · Policy validation bounds
- Requirement: The product MUST enforce bounds on each configurable policy so that it cannot be set to a value that breaks platform invariants. Examples: credit limits MUST be zero or positive; expiry MUST be at least one hour and at most a platform-defined maximum; maximum transaction amount MUST be a positive integer in minor units.
- Rationale: Invalid policy values can silently disable controls.
- Acceptance criteria:
  - Negative credit limit is refused (test).
  - Expiry below the minimum is refused (test).
  - Each bound has a test that sets the boundary value and the value just outside it (test; see [12](12-quality-test-plan.md)).

**GOV-006** · P1 · Policy decision method
- Requirement: For the MVP, a network administrator MAY change configurable policies unilaterally, subject to GOV-003 notice, GOV-002 recording, and the member objection right in GOV-016. The product MUST NOT implement member voting in the MVP. Member voting is a deferred capability (section 11). The decision method is recorded in DEC-021.
- Rationale: A single administrator is the simplest workable method for small networks; voting needs its own specification.
- Acceptance criteria:
  - A non-administrator cannot change any configurable policy (authorization test).
  - The administrator interface states the current decision method to the administrator (UX check, [08](08-ux-accessibility.md)).
  - Objection right (GOV-016): an active or suspended member can object to an announced policy change while its notice period runs, that is from the announcement up to but not including its effective instant. The objection is a free-text reason of 1 to 2000 characters (trimmed; control characters refused), one per member per policy version. It is refused for a version already in force, a withdrawn (cancelled) version, an unknown version, a second objection by the same member to the same version, and for a pending, departed or non-member caller (test).
  - An objection never stops or delays the change: the version takes effect at its announced instant whatever the number of objections (test). The network's written rules cannot make an objection blocking in the MVP; that would need the voting capability deferred in section 11.
  - Administrators receive an inbox notice for each objection (not for the objector) and the audit log has one `policy.objection_recorded` event per objection; the notice and the audit event carry no objection text (test).
  - Administrators see, for each pending policy version, the number of objections and each objection with its member and time; a member sees only their own objection (test, API contract test, web test).
  - Member erasure empties the objection text and keeps the record, and the member's own export lists their objections (test).

## 3. Platform invariants that governance cannot override

The following are not configurable by any network and are restated only as governance boundaries. Their authoritative definitions are in [00 section 4](00-conventions.md#4-platform-wide-invariants-not-configurable).

- A completed transaction has two equal and opposite postings (LED-1).
- Entries are never edited or deleted; corrections are new transactions (LED-2).
- Balances are sums of entries (LED-3).
- Both sides post atomically and retries do not duplicate (LED-4).
- No non-system account may go below its credit limit at posting time (LED-5). A network may only lower a limit prospectively; it cannot force an existing negative balance to be reversed by software. Recovery is governed by section 7.
- Every state change writes an audit event (LED-6).
- Money is integer minor units (LED-7).

**GOV-007** · P0 · No governance override of ledger invariants
- Requirement: No administrator, reviewer or platform operator action MAY post an entry that violates LED-1 through LED-7. Any corrective action MUST be a new transaction of kind adjustment or reversal.
- Rationale: The mutual-credit ledger is the product's core integrity guarantee.
- Acceptance criteria:
  - The adjustment and reversal flows reject a request that would create an unbalanced transaction (test).
  - Property tests in [12](12-quality-test-plan.md) pass after random sequences of administrative actions (test).

## 4. Membership lifecycle

**GOV-008** · P0 · Join modes
- Requirement: A network MUST operate in exactly one join mode: invite (an existing member or administrator issues an invitation), approval (an applicant requests membership and an administrator approves or declines), or open (anyone can join, subject to the network's onboarding terms). The default is invite. Every membership decision MUST record the actor and the time as an audit event.
- Rationale: Join mode is the first defence against Sybil accounts (T-18).
- Acceptance criteria:
  - Under invite mode, a join without a valid invitation is refused (test).
  - Under approval mode, an applicant is not a member until approved (test).
  - Every join decision produces one audit event (test).
  - Open mode with a sign-up grant follows SEC-032 (test).

**GOV-009** · P0 · Onboarding
- Requirement: On joining, a member MUST accept the network's current rules and onboarding terms, which MUST be shown and recorded with the version accepted. A member whose accepted version is outdated MUST see the new terms before creating a proposal (not before reading history or leaving).
- Rationale: Members need to be bound only by rules they have seen.
- Acceptance criteria:
  - A new member cannot complete joining without accepting the displayed terms version (test).
  - After a terms update, a member is prompted before creating a proposal (end-to-end test).
  - Reading balances and history is allowed before accepting updated terms (test).

**GOV-010** · P0 · Voluntary departure
- Requirement: A member MUST be able to leave a network, subject to the departure preconditions in [03](03-domain-model.md) DOM-024: no `disputed` transaction in which the member is a party, no pending dispute posting, and no `proposed` transaction involving the member unless it is first resolved, declined, cancelled or expired. Where a blocker exists, departure is refused and the blockers are listed to the member. Open proposals MAY be cancelled automatically by the departure process, with the cancellation recorded and each counterparty notified. On departure the account is frozen for new proposals and acceptances, the member keeps read-only access to their own history and export, and the member MUST be offered a self-export (SEC-017) before departure completes. The account and its entries MUST remain in the ledger (LED-2).
- Rationale: Departure must not destroy the network's ledger, must not strand open disputes, and must not leave counterparties with orphaned proposals.
- Acceptance criteria:
  - Departure with an open dispute in which the member is a party is refused and lists the blocker (test).
  - A departed member cannot create or accept a proposal (test).
  - Automatic cancellation of open proposals records an audit event and notifies each counterparty (test).
  - The departing member's entries and balances are unchanged by departure (test).
  - The member is offered a self-export before departure completes (test).

**GOV-011** · P0 · Removal by administrator
- Requirement: An administrator MAY remove a member only for a reason recorded from a documented list (for example: breach of network rules, confirmed fraud, prolonged non-response to a dispute) and MUST notify the member. The removal MUST be subject to a challenge right under section 6. Removal MUST follow the same freeze and cancellation rules as GOV-010. A removal for fraud or breach MUST NOT be decided by the same administrator who is the counterparty in the matter (SEC-010).
- Rationale: Removal is the most severe membership action and is open to misuse (T-16).
- Acceptance criteria:
  - Removal without a reason from the list is refused (test).
  - Removal produces a notice to the member and an audit event (test).
  - Removal of a member by a conflicted administrator is refused (test).

**GOV-012** · P1 · Inactivity
- Requirement: A network MAY define an inactivity rule (for example, no login and no trade for a set period). The product MUST NOT remove a member for inactivity automatically. An inactivity rule MAY only produce a notice and a flagged list for an administrator to decide (recommended default: no inactivity rule).
- Rationale: Automatic removal would lose balances and create disputes without human judgement.
- Acceptance criteria:
  - An inactive member is flagged and notified and remains a member after the rule runs (test with injected clock).

## 5. Transactions, disputes and reversals

**GOV-013** · P0 · Dispute window and eligibility
- Requirement: A dispute MAY be raised on a completed transaction only by one of its two parties, within the dispute window (default 30 days after completion, DEC-012). A dispute MUST NOT change the status or entries of the transaction on its own; the transaction status moves to `disputed` as defined in [03](03-domain-model.md). A dispute after the window is refused, except that an administrator MAY open a case on a documented fraud finding under GOV-011, with the reason recorded.
- Rationale: Bounded windows give finality. Disputes without a window reopen settled trades indefinitely.
- Acceptance criteria:
  - A non-party cannot raise a dispute (authorization test).
  - A dispute raised one day after the window closes is refused (test with injected clock).
  - A dispute raised within the window sets the transaction to `disputed` and leaves all entries unchanged (test).

**GOV-014** · P0 · Dispute process
- Requirement: The dispute process MUST include: a statement from the complainant with a required reason category and free text within a length limit; a response from the other party within the response period (recommended 7 days, DEC-012); a decision by an authorized dispute reviewer who is not a party or conflicted (SEC-010); a written decision with reasons; and an outcome that is one of: no change, reversal, adjustment, or partial remedy recorded as a reversal or adjustment of the agreed amount. The decision target is recommended at 14 days from the response deadline (DEC-012). A missed response deadline MUST NOT by itself decide the case in favour of the complainant without reviewer assessment.
- Rationale: A fair process is needed for trust. Automatic outcomes on silence would be easy to abuse.
- Acceptance criteria:
  - Each step's state and deadline is visible to parties (test; [08](08-ux-accessibility.md)).
  - A decision cannot be recorded without written reasons (test).
  - A missed response deadline leaves the case open for reviewer assessment (test with injected clock).
  - Each outcome creates the corresponding ledger change through a reversal or adjustment with a reference to the dispute, and never edits the original transaction (test; LED-2).

**GOV-015** · P0 · Reversals and adjustments
- Requirement: A reversal MUST reference the original transaction, MUST be a new transaction of kind reversal, and MUST post entries equal and opposite to the original's entries. An adjustment MUST carry a mandatory reason, MUST post equal and opposite entries against the network's system account (00 glossary), and MUST be approved as required by SEC-011. Neither may alter an existing transaction.
- Rationale: Traceability of corrections is a core requirement (LED-2).
- Acceptance criteria:
  - A reversal of a completed transaction restores both balances to their values before the original, through new entries (test).
  - An adjustment without a reason is refused (test).
  - After reversal or adjustment the original transaction and its entries are byte-for-byte unchanged in storage (test; see [12](12-quality-test-plan.md)).

**GOV-016** · P0 · Challenges and appeals
- Requirement: A member MUST be able to challenge the following: a membership removal, a dispute outcome, a credit-limit reduction applied to the member, and a listing removal. A member MAY also object to a policy change during its notice period (GOV-006). An objection is recorded and shown to the administrator, and it does not by itself stop the change unless the network's written rules say so. A challenge MUST be decided by an authorized person who was not involved in the original decision. A dispute outcome MAY be appealed once, within the appeal period (recommended 14 days, DEC-012), to a reviewer or administrator not involved in the first decision. Each decision MUST include reasons, and the outcome MUST be recorded as an audit event. Objections to policy changes (GOV-006) are recorded in the same way.
- Rationale: Members need a route to contest decisions that affect their balances or membership.
- Acceptance criteria:
  - A challenge by a member against their own removal is accepted for review and assigned to a non-involved reviewer (test).
  - An appeal after the appeal period is refused (test with injected clock).
  - An appeal decided by the original reviewer is refused (authorization test).
  - Every challenge and appeal decision produces an audit event and a member notice (test).

**GOV-017** · P1 · Dispute evidence
- Requirement: For the MVP, dispute evidence is limited to text entered in the case and references to the transaction and its audit events. Uploading files is out of scope and deferred (section 11), because it introduces storage and content-safety requirements not yet specified.
- Rationale: Keeps the MVP minimal and avoids unspecified file handling (see [09](09-security-privacy.md) SEC-023/SEC-024).
- Acceptance criteria:
  - No dispute route accepts a file upload (route inventory test).

## 6. Negative-balance and credit-limit events

**GOV-018** · P0 · Recovery of negative balances
- Requirement: A member whose balance is below zero MUST be able to restore it by completing trades with others in the network, which the product MUST NOT block as long as the trades are within their own limits. The product MUST NOT treat a negative balance as a default automatically. A negative balance that a network considers unrecoverable MAY be written off only by an adjustment that has a reason, requires approval under SEC-011, and is shown in the change log. The product MUST NOT initiate collection outside the network.
- Rationale: Natural recovery is the core mutual-credit mechanism. Write-off must be visible and not hidden. Collection is a legal question for counsel.
- Acceptance criteria:
  - A trade that increases a negative member's balance but keeps it within the credit limit is accepted (test).
  - A trade that increases the balance of a member already below their limit (possible only after GOV-019) is accepted and does not worsen the position (test).
  - A write-off without a reason or approval is refused (test).
  - A write-off appears in the change log and the member's history (test).
  - In a network with two or more active administrators a write-off is always a request that a second administrator approves, whatever the dual-control threshold (also when it is off). Nothing is posted before approval; the proposer, the member concerned and a not-yet-independent administrator cannot approve (test).
  - In a network with one active administrator the write-off is posted by that administrator (DEC-013, single-administrator rule). The audit event says it had no second approver, and the members' change log shows that (test).
  - A write-off applies only to a member whose balance is below zero, credits at most that debt and never moves the balance above zero; both are checked again at approval. The ledger stays zero-sum and the original transactions are unchanged (test).
  - The member gets a notice naming the write-off, and an audit event of its own records the request, the approver and the amount (test).

**GOV-019** · P0 · Reduction of credit limit below current negative balance
- Requirement: When a credit limit is reduced below a member's current negative balance, the existing balance MUST remain unchanged. The member MUST be prevented from any new posting that increases the negative position, and MUST still be allowed a posting that improves it, including an incoming credit that leaves the balance below the newly reduced limit. Ordinary posting checks still apply to both parties: the trade MUST satisfy current authorization, lifecycle, amount, and capacity rules, and MUST NOT worsen another account beyond its permitted limit. The member MUST be notified under GOV-003.
- Rationale: Software must not silently take value or force reversals. Preventing a new debit that worsens an over-limit position while allowing an incoming credit that improves it follows LED-5 ([00 section 4](00-conventions.md#4-platform-wide-invariants-not-configurable)).
- Acceptance criteria:
  - After reducing a limit below the balance, an outgoing posting that worsens the negative position is refused, while an otherwise valid incoming credit that improves the position is accepted even if the resulting balance remains below the reduced limit (test).
  - Existing entries are unchanged (test).

## 7. Administrator succession and continuity

**GOV-020** · P0 · Administrator continuity
- Requirement: Every active network MUST have at least one active administrator at all times (SEC-010). Networks SHOULD have at least two administrators before they accept a sign-up grant or enter open join mode. The product MUST provide a documented succession process: an existing administrator appoints a successor; an administrator may step down only after a successor is active or the network is suspended; and if no administrator is active, the recovery process in GOV-021 applies.
- Rationale: Networks with no administrator cannot approve members, disputes or adjustments.
- Acceptance criteria:
  - Stepping down as the last administrator is refused (test).
  - Appointing a successor produces an audit event and a notice (test).
  - A network with no active administrator enters a read-only "administrator required" state, visible to members, and no value-moving action is allowed (test).

**GOV-021** · P0 · Recovery when no administrator is available
- Requirement: If no administrator can act, the platform operator MAY assist recovery only through a documented, dual-approved, audited process (SEC-013 break-glass) that verifies the requester's identity against the network's recorded members and notifies all members of the network. The platform operator MUST NOT appoint an administrator on its own authority and MUST NOT change balances as part of recovery.
- Rationale: Platform-led recovery is a high-risk path (T-17) and must be narrowly bounded.
- Acceptance criteria:
  - An appointment without second approval is refused (test).
  - Recovery actions produce audit events visible to the network (test).
  - No recovery action changes a balance or entry (test).

## 8. Network data export and portability

**GOV-022** · P0 · Export contents and portability
- Requirement: The product MUST support: (a) a member self-export of the member's own profile, balances history and transactions in which they are a party, (b) a network export for the network's administrators containing members, configuration, policy change log, transactions, entries, disputes and audit events for that network, and (c) a full network export of all of the network's records. Moving a deployment to another server of the same product is by instance backup and restore ([11](11-deployment-operations.md)); this moves the whole instance with every network on it. *Amended 2026-12-03 by owner decision:* a per-network import of the full export (moving one network out of a multi-network instance) is deferred and MUST be built before a hosted launch or any public no-lock-in claim; it MUST accept only an empty target, apply all-or-nothing, check the manifest hashes, the zero-sum reconciliation and the audit chain, and be fuzz-tested as untrusted input. Imported members set a new password through recovery or an invitation, because exports exclude credentials (SEC-017). Exports MUST be machine-readable in a documented format defined in [07](07-api-contract.md) and MUST include a reconciliation summary: the sum of all entries and the balance totals. Exports MUST follow SEC-017.
- Rationale: Data exportability is an architectural quality (see [05](05-architecture.md)) and protects members from lock-in.
- Acceptance criteria:
  - A backup restored into a clean instance verifies its ledger and keeps every network's events (test: `TestQA028BackupUnderLoadAndRestore`).
  - Deferred with the import (hosted-launch gate): a full network export re-imported into a clean instance (migration test) yields equal balances and entries, verified by the reconciliation summary (QA-025; [12](12-quality-test-plan.md)).
  - The reconciliation summary shows a sum of zero for all entries (test: `TestExportReconciliationSummary`).
  - A member self-export contains no other member's personal data (test: `TestMemberExportIsScoped`).

## 9. Service suspension and closure

**GOV-023** · P0 · Network suspension by an administrator
- Requirement: An administrator MAY suspend trading in a network. A suspended network MUST NOT accept new proposals, acceptances or postings, but members MUST still be able to read balances, history and their own export. The reason and time of suspension MUST be recorded, and members MUST be notified.
- Rationale: Networks need a way to pause during a dispute or security review without losing access to records.
- Acceptance criteria:
  - A suspended network refuses new postings (test).
  - Balance and history reads succeed for members during suspension (test).
  - Resumption is recorded as an audit event (test).

**GOV-024** · P0 · Platform suspension
- Requirement: The platform operator MAY suspend a network only for documented reasons in one of these categories: a legal order, a serious security incident, persistent abuse of the platform, or non-performance of a written hosting agreement (for hosted deployments). Platform suspension MUST notify the network's administrators within the period set by DEC-014 unless legally prohibited, MUST preserve member read and export access as in GOV-023, and MUST be recorded as an audit event visible to the network. The platform operator MUST NOT suspend a network for a reason related to its members' trades or balances.
- Rationale: Platform power must be bounded and visible (T-17). Trade-related suspension would make the operator a party to network decisions.
- Acceptance criteria:
  - A platform suspension without a category is refused (test).
  - The affected administrators receive a notice (test).
  - Members retain read and export access during platform suspension (test).

**GOV-025** · P0 · Network closure
- Requirement: A network closure MUST proceed in these steps: (a) announce a closure date with at least the notice period in DEC-025 (recommended default: 30 days for closure), (b) freeze new proposals and postings at the closure date, (c) cancel open proposals with notices, (d) keep read and export access for a period (recommended default: 90 days, DEC-020), (e) produce a final export with a reconciliation summary and a checksum, and (f) apply retention and erasure rules (SEC-018) after the period. Closure MUST be recorded as an audit event.
- Rationale: Orderly closure protects members' balance records and their right to take them.
- Acceptance criteria:
  - A closure cannot take effect with less notice than the configured minimum (test).
  - After closure the network refuses postings and keeps read and export access during the period (test).
  - The final export contains a checksum that matches the recomputed value (test).

## 10. Platform operator commitments

**GOV-026** · P1 · Published platform policies
- Requirement: For hosted deployments, the platform operator MUST publish: its terms, its privacy information for operators' data processing, its operator access policy (SEC-013), its service suspension categories (GOV-024), and its incident notification practice (SEC-030). Each MUST be dated and versioned, and material changes MUST be announced to network administrators before taking effect (period DEC-025). Self-hosted operators are responsible for their own equivalents.
- Rationale: Hosted members and administrators need to know the platform's own rules, distinct from network rules.
- Acceptance criteria:
  - Each listed document exists, is dated and versioned before hosted launch (release gate).
  - A material change to a platform policy is announced in advance in a test environment notice flow (test).

**GOV-027** · P1 · Support boundaries
- Requirement: The support responsibilities for each deployment MUST be documented: network administrators support members on network rules and trades; the platform operator supports software, deployment and platform policy. Support staff MUST NOT access network financial data for support requests unless SEC-013 break-glass applies.
- Rationale: Clear boundaries prevent support from becoming a back door to data.
- Acceptance criteria:
  - The support boundary is documented in [11](11-deployment-operations.md) and linked from the administrator interface (documentation and UX check).

## 11. Deferred governance capabilities (not in MVP)

The following are explicitly deferred. Each would need its own specification before implementation: member voting on policy, delegated or federated governance across networks, dispute evidence uploads, automated inactivity removal, public transparency reports, and multi-administrator committees beyond the dual control in SEC-011.

## 12. Open questions

1. Decision method for policy changes (DEC-021): unilateral administrator with notice, or a member vote in some form. The MVP recommendation is unilateral with notice and objection rights.
2. Departure settlement rule (DEC-010): whether residual positive balances stay recorded, whether residual negative balances remain recorded as debt until written off, and whether a network may close with unsettled balances. Legal review is required (RSK entries).
3. Notice periods (DEC-025) for adverse changes and for closure.
4. Dispute timelines (DEC-012) and whether a response deadline has a default outcome.
5. Adjustment approval threshold and dual-control scope (DEC-013).
6. Whether platform suspension categories need an appeal path beyond notice.
7. Retention of closed-network data (DEC-020); counsel review.
8. Who may be a dispute reviewer when a network has only one member besides the administrator.
9. Whether the platform operator must perform any function that a network administrator cannot perform for a network with no administrator (section 7, GOV-021).
