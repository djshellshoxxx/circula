# Personal data inventory

Version: 1, 2026-11-04. Specifications: SEC-014 (data minimisation), SEC-017 (exports), SEC-018 (retention and erasure),
DAT section 9 ([06](../specs/06-data-ledger-audit.md#9-retention)). Derived from the migrations in
`internal/store/migrations/` (0001 to 0016).

This file is checked by `internal/store/pii_inventory_test.go`. The test migrates an empty database and fails when a
table column is classified neither under [Personal data columns](#personal-data-columns) nor under
[Other columns](#other-columns), when this file names a column that no longer exists, or when a personal-data row has an
empty cell. Adding a migration that adds a column therefore means adding a row here, in the same change.

Retention values are what the current build does. Where the specification gives a recommended default that the build
does not apply, the cell says so. Retention periods for personal data are an open decision (DEC-020, counsel review,
RSK-022): nothing here is a compliance claim.

## Forbidden data (SEC-014)

The product collects no national identity number, government identifier, bank account number, card data or date of
birth. `TestSchemaHasNoForbiddenPersonalData` fails if a column whose name suggests one of them is added. Free-text
fields can still receive such data if a person types it; their length is limited (FR-016 and the service validators)
and administrators are told not to write personal data into reasons ([erasure.md](../dev/erasure.md#the-audit-chain)).

## Terms used in the tables

- **Category**: `identifier` (names or sign-in identifiers that point at a person), `credential` (secret
  authentication material, stored only as a hash or sealed), `profile` (a setting the person chose), `free text`
  (anything a person typed, which may contain personal data), `activity` (when a person was last active), `governance
  marker` (a statement about a member made by the network).
- **Export**: the export packages of [07](../specs/07-api-contract.md) and DAT-037/038. "Network export" is the
  administrator export of the whole network; "self-export" is a member's export of their own data (SEC-017). Exports
  never contain credentials, password hashes, token hashes, MFA secrets or recovery material.
- **Erasure**: what the erasure of a departed member does (`AnonymiseMember`, `EraseMyData`, `circula erase-member`;
  see [docs/dev/erasure.md](../dev/erasure.md)). "Person erasure" means the person row is also anonymised, which happens
  only when the person has no other live membership and the request came from the person or the operator CLI. Closed
  networks are erased the same way after their read-only period (GOV-025). Backups taken earlier keep the old values
  until backup retention ends (SEC-028).

## Personal data columns

| Column | Category | Purpose | Retention | Export | Erasure |
|---|---|---|---|---|---|
| `persons.login` | identifier | Sign-in identifier (often an email address) | Until person erasure; no automatic period (DAT 9 recommends departure plus 90 days, DEC-020 open) | Not exported | Person erasure: replaced by `erased-<person id>` |
| `persons.password_hash` | credential | Verify the password (Argon2id hash) | Until changed or person erasure | Never | Person erasure: replaced by an unusable hash |
| `sessions.id` | credential | SHA-256 of the session cookie value | Purged when expired, idle past `session-idle`, or 24 hours after revocation | Never | Person erasure: all sessions revoked, then purged |
| `sessions.public_id` | identifier | Independent random noncredential selector for indexed owner-only session pages and revocation; not accepted for authentication | As `sessions.id`; immutable until the row is purged | Never in data exports; shown only in the owner's account session API, links and pagination positions | As `sessions.id` |
| `sessions.last_seen_at` | activity | Idle timeout; shown only to the owner in the active-session list | As `sessions.id` | Never in data exports; owner-only session API shows the timestamp | As `sessions.id` |
| `person_activity.last_seen_at` | activity | Inactivity rule (GOV-012): newest sign-in time copied from expiring sessions | Until the person row goes; no automatic period | Never | Not cleared by erasure (gap, see [Findings](#findings)) |
| `person_prefs.time_zone` | profile | Show times in the person's zone | Until changed | Not exported | Not cleared by erasure (gap, see [Findings](#findings)) |
| `person_mfa.secret` | credential | TOTP seed (SEC-007), sealed with AES-GCM when a secret key is configured | Until MFA is disabled or reset | Never | Person erasure: row deleted |
| `recovery_codes.code_hash` | credential | Single-use MFA recovery codes, salted SHA-256 | Until used, regenerated or MFA disabled | Never | Person erasure: deleted |
| `account_recovery_codes.code_hash` | credential | Single-use account recovery codes (SEC-008), salted SHA-256 | Until used or regenerated | Never | Person erasure: deleted |
| `mfa_challenges.id_hash` | credential | SHA-256 of the short-lived second-step login token | Expires in minutes; expired and used rows purged globally in bounded batches by `Purge`, at the person's next sign-in, on recovery and on MFA reset | Never | Person erasure: deleted |
| `api_tokens.name` | free text | Label the person gave the token | Until person erasure; revoked tokens stay as metadata (DAT 9 recommends 1 year) | Not exported | Person erasure: renamed `erased` |
| `api_tokens.token_hash` | credential | Verify a bearer API token; the value is shown once | Until revoked or expired; then kept as metadata | Never | Person erasure: token revoked |
| `api_tokens.last_used_at` | activity | Show when a token was last used | As `api_tokens.name` | Not exported | Kept (no longer linked to a login after person erasure) |
| `security_notices.detail` | free text | Security notice to the person (new device, MFA change; can name a token) | Acknowledged notices purged after 90 days (`NotificationRetentionDays`); unseen notices kept until acknowledged or person erasure | Not exported | Person erasure: deleted |
| `login_throttle.login` | identifier | Count failed sign-ins per typed login (SEC-006) | Deleted 24 hours after the lock or last failure | Never | Person erasure: rows for the login deleted |
| `invitations.token_hash` | credential | Verify an invitation link; not linked to a person until used | Until the network goes | Never | Kept (holds no personal data once used) |
| `members.display_name` | identifier | Name shown to other members (FR-016) | Until erasure; no automatic period (DAT 9 recommends departure plus 90 days, DEC-020 open) | Network export; self-export (own name, counterparties' names on own transactions) | Replaced by `Former member <id suffix>` |
| `members.default_flag` | governance marker | Network's "default" marker on a member (DOM-025) | Lifetime of the network | Network export | Kept (pseudonymous after erasure) |
| `listings.title` | free text | Offer or request title | Until the member edits or removes it, or erasure | Network export; self-export (own listings) | Replaced by `Erased listing` |
| `listings.description` | free text | Offer or request text | As `listings.title` | As `listings.title` | Emptied |
| `transactions.note` | free text | Memo of a trade, written by the proposer | Lifetime of the network | Network export; self-export (own transactions) | Emptied on transactions the member proposed |
| `transactions.reason` | free text | Mandatory reason of an adjustment or reversal, written by an administrator | Lifetime of the network | Network export; self-export (own transactions) | Kept: an administrator's record; reasons must not name people |
| `pending_adjustments.reason` | free text | Reason of a dual-control adjustment proposal | Lifetime of the network | Not exported | Kept: an administrator's record |
| `disputes.statement` | free text | The opener's statement | Lifetime of the network | Network export (not in self-export) | Emptied on disputes the member opened |
| `disputes.rationale` | free text | The reviewer's decision rationale | Lifetime of the network | Network export | Kept: the reviewer's record |
| `dispute_responses.body` | free text | The counterparty's response to a dispute | Lifetime of the network | Not exported | Emptied for responses the member wrote |
| `dispute_rereviews.reason` | free text | Reason for a re-review request | Lifetime of the network | Not exported | Emptied for requests the member made |
| `dispute_rereviews.rationale` | free text | Re-review decision rationale | Lifetime of the network | Not exported | Kept: the reviewer's record |
| `reports.note` | free text | Abuse report written by a member | Lifetime of the network | Not exported | Emptied for reports the member filed |
| `reports.handling_note` | free text | Administrator's handling note | Lifetime of the network | Not exported | Kept: an administrator's record |
| `activity_signals.resolution_reason` | free text | Reason a network administrator or dispute reviewer gave when resolving an activity signal (SEC-026, 500 characters) | Deleted 90 days after the signal is resolved by the purge job; the signal and its text are also deleted when a member it names is anonymised | Network export (`full` scope, administrators only); never in a self-export | Deleted with the signal; if the resolver is erased the text stays until the 90 days end (reasons must not name people) |
| `challenges.reason` | free text | A member's challenge of a governance decision (GOV-016) | Lifetime of the network | Not exported | Kept (gap, see [Findings](#findings)) |
| `challenges.rationale` | free text | Decision on the challenge | Lifetime of the network | Not exported | Kept: the decider's record |
| `notifications.body` | free text | Inbox text can contain display names and the closure reason | Read notifications deleted after 90 days; unread kept | Not exported | Emptied in the member's own inbox and in notices linked to their member record, trades, or disputes |
| `notifications.event_date` | free text | Event type and instant for dated inbox messages. Scheduled closures also retain the administrator's reason and read-only period. | Read notifications deleted after 90 days; unread kept | Not exported | Cleared in the same update as the body for the member's own inbox and notices linked to their member record, trades, or disputes |
| `announcements.title` | free text | Administrator announcement title | Lifetime of the network (append-only) | Not exported | Kept: an administrator's record |
| `announcements.body` | free text | Administrator announcement text | Lifetime of the network (append-only) | Not exported | Kept: an administrator's record |
| `network_terms.body` | free text | The network's published rules and terms (GOV-009) | Lifetime of the network (versioned) | Not exported | Kept: a published network record |
| `network_policies.reason` | free text | Reason of a policy change | Lifetime of the network (append-only) | Network export | Kept: an administrator's record |
| `network_policies.notice_reason` | free text | Reason for a shortened notice period | Lifetime of the network | Not exported | Kept: an administrator's record |
| `network_closures.reason` | free text | Reason of a network closure | Lifetime of the record | Not exported | Kept |
| `network_suspensions.reason` | free text | Reason of a suspension (GOV-023, GOV-024) | Until the suspension is lifted (row deleted; the audit log keeps the event) | Not exported | Kept while the suspension lasts |
| `network_suspensions.suspended_by` | identifier | Name the platform operator gave for a platform suspension | As `network_suspensions.reason` | Not exported | Not applicable: operator staff, not a member |
| `break_glass_sessions.operator_label` | identifier | Operator staff member who opened a break-glass session (SEC-013) | Lifetime of the network (append-only) | Not exported; the audit trail shows the access to the network's administrators | Not applicable: operator staff, not a member |
| `break_glass_sessions.reason` | free text | Documented reason of the break-glass access | Lifetime of the network (append-only) | Not exported; the audit trail shows the access to the network's administrators | Kept: an operator record |
| `break_glass_sessions.closed_reason` | free text | Why the session ended | As `break_glass_sessions.reason` | Not exported | Kept: an operator record |
| `break_glass_notifications.delay_condition` | free text | Documented condition code or reference justifying notification deferral beyond 24 hours (SEC-013, DECISIONS §6) | Lifetime of the network (append-only after delivery) | Not exported; surfaced in operator audit summaries | Kept: an operator accountability record |
| `break_glass_notifications.approved_by_second_operator` | identifier | Second operator staff member who approved the deferred notice | Lifetime of the network (append-only after delivery) | Not exported; visible in the audit trail | Not applicable: operator staff, not a member |
| `break_glass_reports.author_operator` | identifier | Operator staff member who authored the post-emergency accountability report | Lifetime of the network (append-only) | Not exported; shown in accountability views for network administrators | Not applicable: operator staff, not a member |
| `break_glass_reports.actions_summary` | free text | Post-emergency summary of operator actions taken during the session | Lifetime of the network (append-only) | Not exported; shown in accountability views for network administrators | Kept: an operator record; must not name members |
| `break_glass_reports.data_accessed_summary` | free text | Post-emergency summary of data classes accessed during the session | Lifetime of the network (append-only) | Not exported; shown in accountability views for network administrators | Kept: an operator record; must not name members |
| `break_glass_reports.follow_up_notes` | free text | Optional remediation follow-up notes for the break-glass session | Lifetime of the network (append-only) | Not exported; shown in accountability views for network administrators | Kept: an operator record; must not name members |
| `break_glass_reviews.reviewer_label` | identifier | Independent operator staff member who reviewed the completed session | Lifetime of the network (append-only) | Not exported; shown in accountability views for network administrators | Not applicable: operator staff, not a member |
| `break_glass_reviews.findings` | free text | Findings recorded during independent operator or network-admin review | Lifetime of the network (append-only) | Not exported; shown in accountability views for network administrators | Kept: an accountability review record; must not name members |
| `admin_recovery_requests.first_operator` | identifier | Operator staff member who gave the first approval of an administrator recovery request (GOV-021) | Lifetime of the network (append-only) | Not exported; the audit trail shows it to the network's administrators | Not applicable: operator staff, not a member |
| `admin_recovery_requests.first_reason` | free text | Documented reason of the first approval | As `admin_recovery_requests.first_operator` | Not exported; the audit trail shows it to the network's administrators | Kept: an operator record |
| `admin_recovery_requests.closed_by` | identifier | Operator staff member who applied (second approval) or refused the request; empty when the system closed it | As `admin_recovery_requests.first_operator` | Not exported; the audit trail shows it to the network's administrators | Not applicable: operator staff, not a member |
| `admin_recovery_requests.closed_reason` | free text | Documented reason of the second approval or refusal, or the fixed system reason | As `admin_recovery_requests.first_operator` | Not exported | Kept: an operator record |
| `admin_recovery_requests.second_operator` | identifier | Operator staff member who gave the second approval of an administrator recovery request (GOV-021) | As `admin_recovery_requests.first_operator` | Not exported; the audit trail shows it to the network's administrators | Not applicable: operator staff, not a member |
| `admin_recovery_requests.second_reason` | free text | Documented reason of the second approval | As `admin_recovery_requests.first_operator` | Not exported | Kept: an operator record |
| `operator_identities.label` | identifier | Label of a registered platform operator identity in the optional operator roster (DEC-014, SEC-013) | Lifetime of the instance (append-only; revoked rather than deleted) | Not exported | Not applicable: operator staff, not a member |
| `operator_identities.revoked_reason` | free text | Reason a platform operator identity was revoked | As `operator_identities.label` | Not exported | Kept: an operator record |
| `operator_auth_requests.reason` | free text | Documented reason for a multi-party operator authorization request | Lifetime of the instance (append-only) | Not exported | Kept: an operator record |
| `operator_auth_requests.proposed_by` | identifier | Operator staff member who proposed the authorization request | As `operator_auth_requests.reason` | Not exported | Not applicable: operator staff, not a member |
| `operator_auth_requests.consumed_by` | identifier | Operator staff member who consumed the approved authorization request | As `operator_auth_requests.reason` | Not exported | Not applicable: operator staff, not a member |
| `operator_auth_approvals.operator_label` | identifier | Operator staff member who approved or rejected an authorization request | Lifetime of the instance (append-only) | Not exported | Not applicable: operator staff, not a member |
| `operator_auth_approvals.operator_norm` | identifier | Case- and whitespace-normalized operator label enforcing distinct approvers | As `operator_auth_approvals.operator_label` | Not exported | Not applicable: operator staff, not a member |
| `operator_auth_approvals.reason` | free text | Reason recorded with an operator approval or rejection | As `operator_auth_approvals.operator_label` | Not exported | Kept: an operator record |
| `authority_delegations.reason` | free text | Administrator's documented reason for granting a scoped delegation | Lifetime of the network (append-only) | Not exported | Kept: an administrator's record; reasons must not name people |
| `authority_delegations.revoke_reason` | free text | Reason a delegation was revoked, renounced, or closed on expiry | As `authority_delegations.reason` | Not exported | Kept: an administrator's or system record |
| `policy_objections.reason` | free text | Member's objection to a pending scheduled policy change (GOV-006, GOV-016, up to 500 characters) | Lifetime of the network (append-only) | Not exported; member views show anonymized reason without objector ID | Kept: governance record (reasons must not name people; DEC-020 open) |
| `policy_objections.admin_response` | free text | Administrator's written governance response to a policy objection (up to 500 characters) | Lifetime of the network (append-only once set) | Not exported | Kept: an administrator's record |
| `governance_proposals.title` | free text | Title of a community governance proposal (up to 120 characters) | Lifetime of the network (append-only) | Not exported | Kept: governance record |
| `governance_proposals.body` | free text | Body text of a community governance proposal (up to 2000 characters) | Lifetime of the network (append-only) | Not exported | Kept: governance record |
| `governance_proposals.rationale` | free text | Author's rationale for a community governance proposal (up to 500 characters) | Lifetime of the network (append-only) | Not exported | Kept: governance record |
| `governance_proposals.review_notes` | free text | Reviewer's written notes on a governance proposal (up to 2000 characters) | Lifetime of the network | Not exported | Kept: a reviewer's record |
| `governance_proposals.decision_rationale` | free text | Administrator's written final disposition rationale (up to 2000 characters) | Lifetime of the network (append-only once set) | Not exported | Kept: an administrator's record |
| `governance_proposal_reviews.rationale` | free text | Independent reviewer's assessment rationale (up to 2000 characters) | Lifetime of the network (append-only) | Not exported | Kept: a reviewer's record |
| `governance_proposal_objections.reason` | free text | Member's objection during a proposal's 48-hour objection period (up to 500 characters) | Lifetime of the network (append-only) | Not exported; member views hide objector ID | Kept: governance record |
| `reviewer_recusals.reason` | free text | Optional reason for a reviewer's conflict-of-interest self-recusal (up to 500 characters) | Lifetime of the network (append-only) | Not exported | Kept: a reviewer's record |
| `reviewer_nominations.rationale` | free text | Nominator's rationale for nominating a community reviewer (up to 500 characters) | Lifetime of the network (append-only) | Not exported | Kept: governance record |
| `reviewer_nomination_objections.reason` | free text | Member's objection during a reviewer nomination's 48-hour objection period (up to 500 characters) | Lifetime of the network (append-only) | Not exported; member views hide objector ID | Kept: governance record |
| `audit_events.reason` | free text | Reason recorded with an audited action | Lifetime of the network; hash-chained, never changed | Network export | Kept: changing it would break the audit chain ([erasure.md](../dev/erasure.md#the-audit-chain)) |

## Other columns

These columns hold no personal data of their own: identifiers, references to members, persons, accounts and
transactions, statuses, amounts, hashes and timestamps. Ledger and audit records stay after erasure with the member
reference unchanged; once the member's name and login are erased the reference is pseudonymous (SEC-018, LED-2).
`audit_events.summary_before` and `summary_after` are structured values; the code never writes a name, login or contact
detail into them.

`admin_recovery_requests` (GOV-021) holds no member-written text: the requester is a member reference, kept after
erasure like the other member-linked rows (an erased member is departed, so an open request of theirs can no longer be
approved, and it expires). Members see a request through the live directory name, which erasure replaces.

`pending_adjustments.related_tx_id` and `transactions.related_tx_id` retain optional adjustment context for the
lifetime of the network, like the existing transaction reference columns. They hold only a transaction ID and remain
after erasure. The reference must identify a posted transaction in the same network involving the adjusted member;
it grants no additional access. Pending requests remain administrator-only and are not exported as a table. Posted
references appear in network exports and the adjusted member's own history/export, with the relation also retained
in append-only audit summaries. Standalone adjustments leave the reference empty.

`person_credential_recovery` (AUD4-F02, migration 0028) holds one timestamp per person: when their credential was last
recovered or reset by anyone. It is the only input to the 72-hour cooldown on dispute, challenge and re-review
decisions. It is not written by an ordinary self-service password change. It holds no identity data, so it stays
after erasure.

`credential_reset_log` (AUD4-F02 second layer, migration 0033) is an append-only log with one row per credential reset:
the person reset, the administrator who performed it (NULL for an operator or recovery-code reset), the kind and the
time. A decider whose credential was ever reset by an administrator who is a party to a case is refused on that case
permanently. It holds only person ids and a timestamp, so it stays after erasure.

`activity_signals` (SEC-026, migration 0027) holds automatic review prompts derived from the transactions table: a
signal kind, the member (or ordered pair of members) it names, a fixed time window, the threshold in force and the
observed count, and once resolved the resolver's member id, outcome and a short reason (listed under free text above).
Purpose: let the network's administrators and dispute reviewers review unusually many proposals by one member, or
repeated trading back and forth between two members; a signal never blocks or changes a trade. Visibility: only the
network's administrators and dispute reviewers, never a member the signal names (also not as an administrator or
reviewer), in the web interface, the API and notices. Retention: unresolved signals stay until resolved; resolved
signals are deleted 90 days after resolution, or when their counting window ends if that is later, by the purge job, which records one system audit event per run with a
count only. Export: not in a member's self-export (SEC-017); in the `full` administrators' export so that a formal
data-access request can be answered (a signal naming the exporting administrator is left out of their copy). Erasure:
anonymising a member deletes every signal naming them, open or resolved, in the same unit of work and counts them in the
erasure report. The audit events the feature writes (`activity_signal.raised`, `.resolved`, `.purged`) carry no member
subject and no free text, so they name no member.

| Table | Columns |
|---|---|
| `account_recovery_codes` | `id`, `person_id`, `created_at`, `used_at` |
| `admin_recovery_requests` | `id`, `network_id`, `requester_member_id`, `status`, `requested_at`, `expires_at`, `first_approved_at`, `second_approved_at`, `objection_ends_at`, `closed_at`, `role_assignment_id` |
| `admin_recovery_terms` | `id`, `network_id`, `request_id`, `member_id`, `role_assignment_id`, `applied_at`, `term_ends_at` |
| `accounts` | `id`, `network_id`, `member_id`, `is_system`, `balance`, `limit_override`, `limit_override_until` |
| `activity_signals` | `id`, `network_id`, `kind`, `member_id`, `other_member_id`, `period_start`, `window_ms`, `observed`, `threshold`, `raised_at`, `resolved_at`, `resolved_by`, `outcome` |
| `announcements` | `id`, `network_id`, `created_by`, `published_at`, `effective_at`, `deleted_at`, `deleted_by`, `supersedes_id` |
| `api_tokens` | `id`, `person_id`, `network_id`, `scopes`, `created_at`, `expires_at`, `revoked_at` |
| `audit_events` | `id`, `network_id`, `seq`, `occurred_at`, `actor_type`, `actor_id`, `action`, `target_type`, `target_id`, `request_id`, `idem_ref`, `summary_before`, `summary_after`, `prev_hash`, `hash` |
| `audit_heads` | `network_id`, `seq`, `hash` |
| `audit_subjects` | `audit_id`, `network_id`, `member_id` |
| `authority_delegations` | `id`, `network_id`, `grantee_member_id`, `granted_by_member_id`, `scope`, `granted_at`, `expires_at`, `revoked_at`, `revoked_by` |
| `break_glass_grants` | `id`, `session_id`, `network_id`, `member_id`, `role`, `granted_at` |
| `break_glass_notifications` | `id`, `session_id`, `network_id`, `event_kind`, `scheduled_for`, `delivered_at`, `created_at` |
| `break_glass_reports` | `id`, `session_id`, `network_id`, `remediation_status`, `submitted_at` |
| `break_glass_reviews` | `id`, `session_id`, `network_id`, `reviewer_type`, `reviewer_member_id`, `outcome`, `reviewed_at` |
| `break_glass_sessions` | `id`, `network_id`, `opened_at`, `expires_at`, `closed_at` |
| `challenges` | `id`, `network_id`, `member_id`, `kind`, `subject_id`, `involved_id`, `status`, `outcome`, `decided_by`, `created_at`, `decided_at` |
| `consistency_runs` | `id`, `network_id`, `started_at`, `finished_at`, `ok`, `findings`, `historical_limit_coverage` |
| `credential_reset_log` | `seq`, `person_id`, `performed_by`, `kind`, `reset_at` |
| `dispute_deadline_notices` | `network_id`, `dispute_id`, `kind`, `notified_at` |
| `dispute_events` | `id`, `network_id`, `dispute_id`, `actor_id`, `action`, `outcome`, `occurred_at` |
| `dispute_event_order` | `seq`, `event_id` |
| `dispute_rereviews` | `id`, `network_id`, `dispute_id`, `requested_by`, `requested_at`, `status`, `reviewer_id`, `outcome`, `reversal_amount`, `decided_at` |
| `dispute_responses` | `id`, `network_id`, `dispute_id`, `responder_id`, `submitted_at` |
| `disputes` | `id`, `network_id`, `tx_id`, `opened_by`, `category`, `status`, `outcome`, `reversal_amount`, `reviewer_id`, `opened_at`, `decided_at`, `policy_version` |
| `entries` | `id`, `network_id`, `tx_id`, `account_id`, `amount`, `ledger_seq`, `posted_at` |
| `posting_credit_checks` | `entry_id`, `network_id`, `legacy_unverified`, `checked_at`, `policy_version`, `balance_before`, `is_system`, `limit_override`, `limit_override_until`, `effective_limit` |
| `erasure_deferral_outcomes` | `deferral_id`, `outcome`, `done_at` |
| `erasure_deferrals` | `id`, `network_id`, `member_id`, `person_id`, `requested_at`, `reason_code`, `requested_by` |
| `erasure_deferral_supersessions` | `deferral_id`, `superseded_by`, `superseded_at` |
| `governance_proposal_objections` | `id`, `proposal_id`, `network_id`, `member_id`, `created_at` |
| `governance_proposal_reviews` | `id`, `proposal_id`, `network_id`, `reviewer_member_id`, `recommendation`, `conflict_attested`, `created_at` |
| `governance_proposals` | `id`, `network_id`, `author_member_id`, `category`, `status`, `adopted_policy_version`, `objection_ends_at`, `expires_at`, `created_at`, `updated_at`, `closed_at` |
| `idempotency_keys` | `network_id`, `actor_id`, `operation`, `key`, `fingerprint`, `result_ref`, `created_at`, `expires_at` |
| `invitations` | `id`, `network_id`, `created_by`, `created_at`, `expires_at`, `used_at`, `used_by`, `revoked_at` |
| `listings` | `id`, `network_id`, `member_id`, `type`, `price`, `status`, `created_at`, `updated_at` |
| `login_throttle` | `failures`, `locked_until` |
| `member_erasures` | `member_id`, `network_id`, `person_id`, `erased_at`, `person_erased` |
| `members` | `id`, `network_id`, `person_id`, `status`, `join_method`, `joined_at`, `departed_at` |
| `mfa_challenges` | `person_id`, `created_at`, `expires_at`, `used_at` |
| `network_closures` | `network_id`, `scheduled_by`, `scheduled_at`, `closing_at`, `notice_days`, `read_only_days`, `closed_at`, `final_export_version`, `final_ledger_seq`, `final_sha256`, `final_balance_total`, `final_entries_sum`, `erased_at` |
| `network_policies` | `network_id`, `version`, `policy_json`, `changed_by`, `effective_at`, `announced_at`, `notice_days` |
| `network_suspensions` | `network_id`, `kind`, `category`, `suspended_at` |
| `network_terms` | `network_id`, `version`, `published_by`, `published_at` |
| `networks` | `id`, `name`, `slug`, `status`, `ledger_seq`, `created_at` |
| `notifications` | `id`, `network_id`, `member_id`, `kind`, `title`, `link`, `dedupe_key`, `created_at`, `read_at` |
| `operator_auth_approvals` | `id`, `request_id`, `decision`, `decided_at` |
| `operator_auth_requests` | `id`, `network_id`, `operation`, `target_ref`, `params_hash`, `required_approvals`, `total_operators`, `single_operator_mode`, `status`, `created_at`, `expires_at`, `decided_at`, `consumed_at` |
| `operator_identities` | `id`, `status`, `registered_at`, `revoked_at` |
| `pending_adjustments` | `id`, `network_id`, `proposer_member_id`, `target_member_id`, `amount`, `direction`, `status`, `created_at`, `expires_at`, `decided_by`, `decided_at`, `tx_id`, `related_tx_id` |
| `person_activity` | `person_id` |
| `person_credential_recovery` | `person_id`, `recovered_at` |
| `person_mfa` | `person_id`, `enabled`, `last_step`, `created_at`, `enabled_at` |
| `person_prefs` | `person_id`, `updated_at` |
| `persons` | `id`, `created_at`, `must_change_password` |
| `policy_objections` | `id`, `network_id`, `policy_version`, `member_id`, `status`, `responded_by`, `responded_at`, `created_at`, `withdrawn_at` |
| `recovery_codes` | `person_id`, `used_at` |
| `reports` | `id`, `network_id`, `reporter_id`, `target_type`, `target_id`, `category`, `status`, `created_at`, `handled_by`, `handled_at`, `dispute_id` |
| `reviewer_nomination_objections` | `id`, `nomination_id`, `network_id`, `member_id`, `created_at` |
| `reviewer_nominations` | `id`, `network_id`, `nominee_member_id`, `nominator_member_id`, `status`, `objection_ends_at`, `responded_at`, `confirmed_by`, `confirmed_at`, `role_assignment_id`, `created_at` |
| `reviewer_recusals` | `id`, `network_id`, `member_id`, `target_type`, `target_id`, `created_at` |
| `role_assignments` | `id`, `network_id`, `member_id`, `role`, `granted_at`, `granted_by`, `revoked_at` |
| `schema_migrations` | `version`, `name`, `applied_at` |
| `security_notices` | `id`, `person_id`, `kind`, `created_at`, `seen_at` |
| `sessions` | `person_id`, `created_at`, `expires_at`, `revoked_at` |
| `terms_acceptances` | `network_id`, `member_id`, `version`, `accepted_at` |
| `transaction_status_events` | `id`, `network_id`, `tx_id`, `from_status`, `to_status`, `actor_id`, `request_id`, `occurred_at` |
| `transaction_status_event_order` | `seq`, `event_id` |
| `transactions` | `id`, `network_id`, `kind`, `status`, `payer_account_id`, `payee_account_id`, `amount`, `listing_id`, `original_tx_id`, `related_tx_id`, `created_by`, `accepted_by`, `reversed_total`, `proposed_at`, `expires_at`, `completed_at`, `ledger_seq`, `dispute_deadline_at`, `dispute_policy_version` |

## Outside the database

| Store | Personal data | Retention | Notes |
|---|---|---|---|
| Application logs | None by design: request ids, route templates, status, durations (SEC-020) | `log-retention`, default 90 days (SEC-021, DEC-019 open) | Written through `internal/logx`, which redacts credentials, masks email addresses and escapes control characters |
| Backups | Everything in the database at backup time | Backup retention (SEC-028, OPS-019) | Erasure does not reach earlier backups |
| Export artefacts | As listed in the Export column | Download expiry (SEC-017) | Formats in [07](../specs/07-api-contract.md) |
| Audit mirror file (`audit-mirror-file`) | As `audit_events` | Operator's file retention | Optional |

## Findings

Found while building this inventory; recorded for the owner, not changed here.

1. `person_prefs.time_zone` and `person_activity.last_seen_at` are not cleared by person erasure
   (`erasePersonIfUnused` in `internal/service/erasure.go`). Neither identifies the person on its own once the login is
   erased, but they stay linked to the person id.
2. `challenges.reason`, written by the member who opened a governance challenge, is not emptied by erasure, unlike the
   other member-written free text.
3. No retention period is applied automatically to member or person data (SEC-018 addendum, open point 5; DEC-020).
4. Counsel review is pending on whether data-access law requires `activity_signals` in the subject's own export (SEC-026). They are deliberately not in it: the owner decided on 2026-12-03 that a member named in a signal never sees it. The signals are in the administrators' `full` export, so a formal request can be answered.
