# CPS-003 supplement — transaction lifecycle recovery
Draft; source docs/specs/03-domain-model.md at 29a2a2714bf426e642245fa445b905baaa4a36a9. Specification-derived, not runtime verification.

| From | Command | To | Posting |
|---|---|---|---|
| none | propose | proposed | none; reserve capacity |
| proposed | accept by nonproposer | completed | atomic debit and credit |
| proposed | decline by nonproposer | declined | none; release reservation |
| proposed | withdraw by proposer | cancelled | none |
| proposed | authorized departure/admin cancellation | cancelled | none |
| proposed | system expiry | expired | none |
| completed | timely dispute by party | disputed | none |
| completed | full authorized reversal | reversed | compensating transaction |
| disputed | dismissal/withdrawal/partial resolution | completed | partial compensation if applicable |
| disputed | full upheld reversal | reversed | compensating transaction |

Accepted is a conceptual intermediate, not a separately committed settlement. Completed is not terminal. Declined, cancelled, expired and reversed are terminal in this model. Reversal cannot itself be reversed; cumulative compensation cannot exceed original amount. Authorization and current capacity must be checked inside the relevant transaction. No implied permission to bypass existing service.

Next: reconcile actual domain transition implementation and service-specific restrictions; verify partial reversal, reservation release, expiry boundary, actor conflicts, retry and rollback. Produce portable stateful vectors only after reconciliation.
