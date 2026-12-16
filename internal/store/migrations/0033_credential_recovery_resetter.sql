-- 0033 / AUD4-F02, second layer: who performed each credential reset. The
-- cooldown in person_credential_recovery (0031) only delays a decision; this
-- append-only log lets a decision be refused on a case forever when the
-- decider's credential was ever reset by an administrator who is a party to
-- that case. One row per reset, never updated or deleted. performed_by is the
-- administrator for kind 'admin' and NULL for 'operator' (platform CLI) and
-- 'recovery_code' (self-service), so those create no party link. It holds only
-- person ids and a timestamp, and stays after erasure, like the cooldown row.
CREATE TABLE credential_reset_log (
  seq          INTEGER PRIMARY KEY AUTOINCREMENT,
  person_id    TEXT NOT NULL REFERENCES persons(id),
  performed_by TEXT REFERENCES persons(id),
  kind         TEXT NOT NULL CHECK (kind IN ('admin', 'operator', 'recovery_code')),
  reset_at     INTEGER NOT NULL CHECK (reset_at > 0),
  CHECK ((kind = 'admin') = (performed_by IS NOT NULL))
);
CREATE INDEX credential_reset_log_person ON credential_reset_log(person_id);
CREATE TRIGGER credential_reset_log_no_update BEFORE UPDATE ON credential_reset_log
BEGIN SELECT RAISE(ABORT, 'credential_reset_log is append-only'); END;
CREATE TRIGGER credential_reset_log_no_delete BEFORE DELETE ON credential_reset_log
BEGIN SELECT RAISE(ABORT, 'credential_reset_log is append-only'); END;
