-- 0028 / AUD4-F02: when a person's credential was last recovered or reset by
-- anyone (administrator reset, operator reset or recovery code). A decision
-- by that person is refused for 72 hours after this instant, whatever role
-- they hold now, so revoking and regranting a reviewer role cannot bypass
-- the cooldown. An ordinary self-service password change writes no row.
-- Additive only: a new table, no existing row changes. One row per person,
-- replaced at each recovery or reset. Milliseconds since the Unix epoch, as
-- the other timestamps here. It holds no identity data and stays after
-- erasure, so the cooldown still applies to an erased person id.
CREATE TABLE person_credential_recovery (
  person_id    TEXT PRIMARY KEY REFERENCES persons(id),
  recovered_at INTEGER NOT NULL CHECK (recovered_at > 0)
);
